// Package orders runs repair orders from intake to close, with the fault and
// repair record that later becomes a repair case.
package orders

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/arrivals"
	"aftersales/internal/core"
	"aftersales/internal/db"
	"aftersales/internal/stock"
	"aftersales/internal/tracking"
)

type Service struct{ DB *db.DB }

type Customer struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Email   string `json:"email"`
	Address string `json:"address"`
}

type Order struct {
	ID               int64      `json:"id"`
	Number           string     `json:"number"`
	OrgID            int64      `json:"org_id"`
	OrgName          string     `json:"org_name"`
	ProductID        int64      `json:"product_id"`
	MakerID          int64      `json:"maker_id"`
	Serial           string     `json:"serial"`
	PurchaseDate     string     `json:"purchase_date"`
	PurchaseOrder    string     `json:"purchase_order"`
	Mode             string     `json:"mode"`
	Cover            string     `json:"cover"`
	WarrantyUntil    string     `json:"warranty_until"`
	Status           string     `json:"status"`
	Outcome          *string    `json:"outcome"`
	Fault            string     `json:"fault"`
	TechnicianID     *int64     `json:"technician_id"`
	Technician       *string    `json:"technician"`
	QuoteAmount      *int64     `json:"quote_amount"`
	QuoteCurrency    *string    `json:"quote_currency"`
	QuoteAccepted    bool       `json:"quote_accepted"`
	InboundTracking  string     `json:"inbound_tracking"`
	OutboundTracking string     `json:"outbound_tracking"`
	Version          int        `json:"version"`
	CreatedAt        time.Time  `json:"created_at"`
	ClosedAt         *time.Time `json:"closed_at"`
	Customer         *Customer  `json:"customer"` // null for makers
}

const selectOrder = `select o.id, o.number, o.org_id, u.name, o.product_id, o.maker_id, d.serial, d.purchase_date::text, d.purchase_order,
	o.mode, o.cover, o.warranty_until::text, o.status, o.outcome, o.fault, o.technician_id, t.name,
	o.quote_amount, o.quote_currency, o.quote_accepted_at is not null, o.inbound_tracking, o.outbound_tracking, o.version, o.created_at, o.closed_at,
	case when c.id is null then null else jsonb_build_object('id', c.id, 'name', c.name, 'phone', c.phone, 'email', c.email, 'address', c.address) end
	from work_orders o join org_units u on u.id = o.org_id join devices d on d.id = o.device_id
	left join users t on t.id = o.technician_id left join customers c on c.id = o.customer_id `

// forActor removes what a maker must not see. Row-level security already hides
// the customer; the price agreed with the customer is ours too.
func forActor(a *core.Actor, o *Order) {
	if a.MakerID != nil {
		o.QuoteAmount, o.QuoteCurrency, o.Customer = nil, nil, nil
	}
}

func get(ctx context.Context, tx pgx.Tx, id int64) (*Order, error) {
	rows, err := tx.Query(ctx, selectOrder+`where o.id = $1`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToAddrOfStructByPos[Order])
}

var statuses = []string{"new", "assigned", "transit", "received", "quote", "repair", "qc", "ready", "shipped", "done", "cancelled"}

func (s *Service) List(r *http.Request) (any, error) {
	ctx, a, q := r.Context(), core.ActorFrom(r.Context()), r.URL.Query()
	where, args := []string{"true"}, []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(args))))
	}
	if v := q.Get("status"); v == "open" {
		where = append(where, "o.closed_at is null")
	} else if slices.Contains(statuses, v) {
		add("o.status = ?", v)
	}
	if v := q.Get("product_id"); v != "" {
		add("o.product_id::text = ?", v)
	}
	if v := q.Get("org_id"); v != "" {
		add("o.org_id in (select id from org_units where path @> array[(select id from org_units where id::text = ?)])", v)
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		// Makers cannot search by customer: c is hidden from them by row-level security.
		add(`(strpos(lower(o.number), lower(?)) > 0 or strpos(lower(d.serial), lower(?)) > 0 or strpos(lower(d.purchase_order), lower(?)) > 0
			or strpos(lower(o.inbound_tracking), lower(?)) > 0 or strpos(lower(o.outbound_tracking), lower(?)) > 0
			or strpos(lower(c.name), lower(?)) > 0 or strpos(c.phone, ?) > 0)`, v)
	}
	cond := "where " + strings.Join(where, " and ")
	out := core.Page[Order]{Items: []Order{}}
	err := s.DB.As(ctx, a, "order.read", func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `select count(*) from work_orders o join devices d on d.id = o.device_id left join customers c on c.id = o.customer_id `+cond, args...).Scan(&out.Total)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, selectOrder+cond+fmt.Sprintf(` order by o.id desc limit %d offset %d`, core.PageSize, core.Offset(r)), args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Order])
		return err
	})
	for i := range out.Items {
		forActor(a, &out.Items[i])
	}
	return out, err
}

type Event struct {
	At     time.Time `json:"at"`
	User   *string   `json:"user"`
	Action string    `json:"action"`
	From   *string   `json:"from"`
	To     *string   `json:"to"`
	Note   string    `json:"note"`
}

type Photo struct {
	ID         int64     `json:"id"`
	Stage      string    `json:"stage"`
	Caption    string    `json:"caption"`
	UploadedAt time.Time `json:"uploaded_at"`
}

type detail struct {
	Order   *Order   `json:"order"`
	Record  *Record  `json:"record"`
	Parts   []Part   `json:"parts"`
	Old     []Old    `json:"old_parts"`
	Photos  []Photo  `json:"photos"`
	Events  []Event  `json:"events"`
	Actions []string `json:"actions"` // what the caller may do now
	NextTo  string   `json:"next_to"`
	Blocked string   `json:"blocked"` // why "advance" is not possible yet
	Return  *string  `json:"return_number"`
}

func (s *Service) Get(r *http.Request) (any, error) {
	id, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	d := detail{Actions: []string{}}
	err = s.DB.As(ctx, a, "order.read", func(tx pgx.Tx) error {
		if d.Order, err = get(ctx, tx, id); err != nil {
			return err
		}
		if d.Record, err = getRecord(ctx, tx, id); err != nil {
			return err
		}
		if d.Parts, err = partsOf(ctx, tx, id); err != nil {
			return err
		}
		if d.Old, err = oldOf(ctx, tx, id); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `select id, stage, caption, uploaded_at from photos where order_id = $1 order by id`, id)
		if err != nil {
			return err
		}
		if d.Photos, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Photo]); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `select e.at, u.name, e.action, e.from_status, e.to_status, e.note from order_events e join users u on u.id = e.user_id where e.order_id = $1 order by e.id`, id)
		if err != nil {
			return err
		}
		if d.Events, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Event]); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `select number from return_requests where order_id = $1`, id).Scan(&d.Return)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if a.MakerID != nil {
			for i := range d.Events {
				d.Events[i].User, d.Events[i].Note = nil, "" // staff names and internal notes
			}
			return nil
		}
		return s.actions(ctx, tx, a, &d)
	})
	if err != nil {
		return nil, err
	}
	forActor(a, d.Order)
	return d, nil
}

// reaches reports whether the actor may use a permission on this order. It
// leaves the transaction scoped to that permission.
func reaches(ctx context.Context, tx pgx.Tx, a *core.Actor, permission string, id int64) (ok bool, err error) {
	if !a.Can(permission) || a.MakerID != nil {
		return false, nil
	}
	if err = db.Scope(ctx, tx, a, permission); err != nil {
		return false, err
	}
	err = tx.QueryRow(ctx, `select exists (select 1 from work_orders where id = $1)`, id).Scan(&ok)
	return ok, err
}

func (s *Service) actions(ctx context.Context, tx pgx.Tx, a *core.Actor, d *detail) error {
	o := d.Order
	offer := func(action, permission string) error {
		ok, err := reaches(ctx, tx, a, permission, o.ID)
		if ok {
			d.Actions = append(d.Actions, action)
		}
		return err
	}
	for _, action := range []string{"advance", "decline", "fail_qc", "cancel"} {
		st, err := resolve(o, action, "-")
		var e *core.Error
		if errors.As(err, &e) {
			if action == "advance" {
				d.Blocked = e.Code
			}
			continue
		}
		if err := offer(action, st.permission); err != nil {
			return err
		}
		if action == "advance" {
			d.NextTo = st.to
		}
	}
	if o.Status == "repair" {
		if missing, err := recordGap(ctx, tx, a, o.ID); err != nil {
			return err
		} else if missing != "" {
			d.Blocked = missing
		}
	}
	if canAssign(o) {
		if err := offer("assign", "order.assign"); err != nil {
			return err
		}
	}
	if o.Status == "quote" {
		if err := offer("set_quote", "order.quote"); err != nil {
			return err
		}
	}
	if o.Status == "repair" {
		if err := offer("parts", "order.repair"); err != nil {
			return err
		}
	}
	if canRecord(o) {
		return offer("record", "order.repair")
	}
	return nil
}

func canAssign(o *Order) bool {
	return slices.Contains([]string{"new", "assigned", "transit", "received", "quote", "repair"}, o.Status)
}

func canRecord(o *Order) bool {
	return slices.Contains([]string{"assigned", "received", "quote", "repair"}, o.Status)
}

func event(ctx context.Context, tx pgx.Tx, a *core.Actor, id int64, action string, from, to *string, note string) error {
	_, err := tx.Exec(ctx, `insert into order_events (order_id, user_id, action, from_status, to_status, note) values ($1,$2,$3,$4,$5,$6)`, id, a.UserID, action, from, to, strings.TrimSpace(note))
	return err
}

// digits returns the digits of a phone number, or "" when q holds letters and so
// is not one.
func digits(q string) string {
	var b strings.Builder
	for _, c := range q {
		switch {
		case c >= '0' && c <= '9':
			b.WriteRune(c)
		case !strings.ContainsRune("+-.() ", c):
			return ""
		}
	}
	return b.String()
}

// Lookup finds a known device by serial or internal ID, or by the last digits
// (four or more) of the customer's phone, however the number was written.
func (s *Service) Lookup(r *http.Request) (any, error) {
	type found struct {
		ProductID     int64     `json:"product_id"`
		Serial        string    `json:"serial"`
		PurchaseDate  string    `json:"purchase_date"`
		PurchaseOrder string    `json:"purchase_order"`
		Customer      *Customer `json:"customer"`
		Repairs       int       `json:"repairs"`
	}
	out := []found{}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) < 4 {
		return nil, core.Invalid("too_short", "q")
	}
	ctx := r.Context()
	err := s.DB.As(ctx, core.ActorFrom(ctx), "order.create", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select d.product_id, d.serial, d.purchase_date::text, d.purchase_order,
			jsonb_build_object('id', c.id, 'name', c.name, 'phone', c.phone, 'email', c.email, 'address', c.address),
			(select count(*) from work_orders w where w.device_id = d.id)
			from devices d join customers c on c.id = d.customer_id
			where upper(d.serial) = upper($1)
				or (length($2) >= 4 and right(regexp_replace(c.phone, '\D', '', 'g'), length($2)) = $2)
			order by d.id desc limit 20`, q, digits(q))
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[found])
		return err
	})
	return out, err
}

type createInput struct {
	OrgID         int64    `json:"org_id"`
	ProductID     int64    `json:"product_id"`
	Serial        string   `json:"serial"` // empty for a product without one, until it has an internal ID
	PurchaseDate  string   `json:"purchase_date"`
	PurchaseOrder string   `json:"purchase_order"`
	Mode          string   `json:"mode"`
	Fault         string   `json:"fault"`
	Tracking      string   `json:"tracking"`
	Customer      Customer `json:"customer"`
	ReturnID      *int64   `json:"return_id"`
}

type numbered struct {
	ID     int64  `json:"id"`
	Number string `json:"number"`
}

func (s *Service) Create(r *http.Request) (any, error) {
	in, err := core.Body[createInput](r)
	if err != nil {
		return nil, err
	}
	c := &in.Customer
	for _, p := range []*string{&in.Serial, &in.PurchaseOrder, &in.Fault, &in.Tracking, &c.Name, &c.Phone, &c.Email, &c.Address} {
		*p = strings.TrimSpace(*p)
	}
	in.Tracking = tracking.Clean(in.Tracking)
	bought, dateErr := time.Parse(time.DateOnly, in.PurchaseDate)
	switch {
	case in.Mode != "onsite" && in.Mode != "mail":
		return nil, core.Invalid("invalid", "mode")
	case in.Fault == "":
		return nil, core.Invalid("required", "fault")
	case c.Name == "":
		return nil, core.Invalid("required", "customer.name")
	case c.Phone == "":
		return nil, core.Invalid("required", "customer.phone")
	case in.Mode == "onsite" && c.Address == "":
		return nil, core.Invalid("required", "customer.address")
	case dateErr != nil:
		return nil, core.Invalid("required", "purchase_date")
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	var out numbered
	err = s.DB.As(ctx, a, "order.create", func(tx pgx.Tx) error {
		var path []int64
		var kind string
		var country, zone *string
		var active bool
		err := tx.QueryRow(ctx, `select u.path, u.kind,
			(select country from org_units where id = any (u.path) and country is not null order by cardinality(path) desc limit 1),
			(select timezone from org_units where id = any (u.path) and timezone is not null order by cardinality(path) desc limit 1),
			not exists (select 1 from org_units where id = any (u.path) and not active)
			from org_units u where u.id = $1 for share`, in.OrgID).Scan(&path, &kind, &country, &zone, &active)
		switch {
		case errors.Is(err, pgx.ErrNoRows) || (err == nil && (!a.Covers(path, "order.create") || !active || (kind != "center" && kind != "partner"))):
			return core.Invalid("invalid", "org_id")
		case err != nil:
			return err
		case country == nil || zone == nil:
			return core.Invalid("org_country_missing", "org_id")
		}
		loc, err := time.LoadLocation(*zone)
		if err != nil {
			return err
		}
		today, _ := time.Parse(time.DateOnly, time.Now().In(loc).Format(time.DateOnly))
		if bought.After(today) {
			return core.Invalid("future_date", "purchase_date")
		}

		var makerID int64
		var code string
		var hasSerial bool
		var months int
		err = tx.QueryRow(ctx, `select maker_id, code, has_serial, warranty_months from products where id = $1 and active`, in.ProductID).Scan(&makerID, &code, &hasSerial, &months)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Invalid("invalid", "product_id")
		}
		if err != nil {
			return err
		}
		if hasSerial && in.Serial == "" {
			return core.Invalid("required", "serial")
		}

		customerID, err := findCustomer(ctx, tx, in.OrgID, c)
		if err != nil {
			return err
		}
		deviceID, err := findDevice(ctx, tx, a, &in, customerID, makerID, code, hasSerial, bought)
		if err != nil {
			return err
		}

		end := warrantyEnd(bought, months)
		cover, status := "warranty", "new"
		if end.Before(today) {
			cover = "paid"
		}
		if in.Mode == "mail" {
			status = "transit"
		}
		n, err := db.Next(ctx, tx, "order-"+*country)
		if err != nil {
			return err
		}
		out.Number = fmt.Sprintf("%s-%06d", *country, n)
		err = tx.QueryRow(ctx, `insert into work_orders (number, org_id, org_path, customer_id, device_id, product_id, maker_id, mode, cover, warranty_until, status, fault, inbound_tracking, created_by)
			values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) on conflict (device_id) where closed_at is null do nothing returning id`,
			out.Number, in.OrgID, path, customerID, deviceID, in.ProductID, makerID, in.Mode, cover, end, status, in.Fault, in.Tracking, a.UserID).Scan(&out.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Conflict("device_has_open_order")
		}
		if err != nil {
			return err
		}
		if err := event(ctx, tx, a, out.ID, "create", nil, &status, ""); err != nil {
			return err
		}
		if in.ReturnID == nil {
			if in.Mode != "mail" {
				return nil
			}
			return arrivals.Link(ctx, tx, a, arrivals.Forecast{OrderID: &out.ID, OrgID: in.OrgID, MakerID: makerID, Tracking: in.Tracking})
		}
		tag, err := tx.Exec(ctx, `update return_requests set order_id = $2, version = version + 1
			where id = $1 and order_id is null and org_id = $3 and product_id = $4 and status in ('approved','transit')`, *in.ReturnID, out.ID, in.OrgID, in.ProductID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return core.Conflict("return_not_linkable")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// findCustomer reuses a customer of the same center with the same name and phone.
func findCustomer(ctx context.Context, tx pgx.Tx, orgID int64, c *Customer) (id int64, err error) {
	err = tx.QueryRow(ctx, `update customers set email = coalesce(nullif($4, ''), email), address = coalesce(nullif($5, ''), address)
		where id = (select id from customers where org_id = $1 and phone = $2 and name = $3 order by id limit 1) returning id`, orgID, c.Phone, c.Name, c.Email, c.Address).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `insert into customers (org_id, phone, name, email, address) values ($1,$2,$3,$4,$5) returning id`, orgID, c.Phone, c.Name, c.Email, c.Address).Scan(&id)
	}
	return
}

// findDevice returns the known device with this serial, or registers a new one.
// Products without a serial get an internal ID to print and stick on the unit.
func findDevice(ctx context.Context, tx pgx.Tx, a *core.Actor, in *createInput, customerID, makerID int64, code string, hasSerial bool, bought time.Time) (id int64, err error) {
	if in.Serial != "" {
		var before map[string]any
		err = tx.QueryRow(ctx, `select id, to_jsonb(d) from devices d where product_id = $1 and upper(serial) = upper($2) for update`, in.ProductID, in.Serial).Scan(&id, &before)
		if err == nil {
			tag, err := tx.Exec(ctx, `update devices set customer_id = $2, purchase_date = $3, purchase_order = $4
				where id = $1 and (customer_id, purchase_date, purchase_order) is distinct from ($2::bigint, $3::date, $4::text)`, id, customerID, bought, in.PurchaseOrder)
			if err != nil || tag.RowsAffected() == 0 {
				return id, err
			}
			// The purchase date decides the warranty, so changes to it are kept.
			return id, db.Audit(ctx, tx, a, "device.update", fmt.Sprintf("device:%d", id), before,
				map[string]any{"customer_id": customerID, "purchase_date": in.PurchaseDate, "purchase_order": in.PurchaseOrder})
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
		if !hasSerial {
			return 0, core.Invalid("unknown_internal_id", "serial")
		}
	} else {
		n, err := db.Next(ctx, tx, "device-"+code)
		if err != nil {
			return 0, err
		}
		in.Serial = fmt.Sprintf("ID-%s-%06d", code, n)
	}
	err = tx.QueryRow(ctx, `insert into devices (org_id, customer_id, product_id, maker_id, serial, purchase_date, purchase_order)
		values ($1,$2,$3,$4,$5,$6,$7) on conflict (product_id, serial) do nothing returning id`,
		in.OrgID, customerID, in.ProductID, makerID, in.Serial, bought, in.PurchaseOrder).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, core.Conflict("device_elsewhere") // registered at a center the caller cannot see
	}
	return
}

// change locks an order the actor may act on and checks the client saw its latest version.
func (s *Service) change(r *http.Request, version int, permission func(*Order) (string, error), fn func(context.Context, pgx.Tx, *core.Actor, *Order) error) error {
	id, err := core.PathID(r, "id")
	if err != nil {
		return err
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	if a.MakerID != nil {
		return core.Forbidden
	}
	return s.DB.As(ctx, a, "order.read", func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select 1 from work_orders where id = $1 for update`, id); err != nil {
			return err
		}
		o, err := get(ctx, tx, id)
		if err != nil {
			return err
		}
		if o.Version != version {
			return core.Stale
		}
		p, err := permission(o)
		if err != nil {
			return err
		}
		ok, err := reaches(ctx, tx, a, p, id)
		if err != nil {
			return err
		}
		if !ok {
			return core.Forbidden
		}
		return fn(ctx, tx, a, o)
	})
}

// Act moves the order: advance, decline, fail_qc or cancel.
func (s *Service) Act(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		Action   string `json:"action"`
		Version  int    `json:"version"`
		Note     string `json:"note"`
		Tracking string `json:"tracking"`
	}](r)
	if err != nil {
		return nil, err
	}
	in.Tracking = strings.TrimSpace(in.Tracking)
	var st step
	return nil, s.change(r, in.Version, func(o *Order) (_ string, err error) {
		st, err = resolve(o, in.Action, in.Note)
		return st.permission, err
	}, func(ctx context.Context, tx pgx.Tx, a *core.Actor, o *Order) error {
		if o.Status == "qc" && o.TechnicianID != nil && *o.TechnicianID == a.UserID {
			return core.Conflict("own_work") // nobody inspects their own repair
		}
		if o.Status == "repair" {
			gap, err := recordGap(ctx, tx, a, o.ID)
			if err != nil {
				return err
			}
			if gap != "" {
				return core.Conflict(gap)
			}
		}
		if st.to == "shipped" && in.Tracking == "" {
			return core.Invalid("required", "tracking")
		}
		outcome := o.Outcome
		set := func(v string) { outcome = &v }
		switch {
		case in.Action == "decline":
			set("declined")
		case in.Action == "cancel":
			set("cancelled")
		case o.Status == "qc" && in.Action == "advance":
			set("repaired")
		}
		_, err := tx.Exec(ctx, `update work_orders set status = $2, outcome = $3, version = version + 1,
			quote_accepted_at = case when status = 'quote' and $2 = 'repair' then now() else quote_accepted_at end,
			outbound_tracking = case when $2 = 'shipped' then $4 else outbound_tracking end,
			closed_at = case when $2 in ('done','cancelled') then now() end where id = $1`, o.ID, st.to, outcome, in.Tracking)
		if err != nil {
			return err
		}
		if err := event(ctx, tx, a, o.ID, in.Action, &o.Status, &st.to, in.Note); err != nil {
			return err
		}
		switch st.to {
		case "received":
			_, err = tx.Exec(ctx, `update return_requests set status = 'received', version = version + 1 where order_id = $1 and status in ('approved','transit')`, o.ID)
		case "done":
			if *outcome == "repaired" {
				if _, err := tx.Exec(ctx, `insert into repair_cases (order_id) values ($1)`, o.ID); err != nil {
					return err
				}
			}
			_, err = tx.Exec(ctx, `update return_requests set status = 'closed', version = version + 1 where order_id = $1`, o.ID)
		case "cancelled":
			_, err = tx.Exec(ctx, `update return_requests set order_id = null, version = version + 1 where order_id = $1`, o.ID)
		}
		return err
	})
}

// Receive marks a mail-in order as arrived, for a parcel that was checked. It
// changes nothing when the order is already past that step.
func Receive(ctx context.Context, tx pgx.Tx, a *core.Actor, id int64, note string) error {
	ok, err := reaches(ctx, tx, a, "order.receive", id)
	if err != nil {
		return err
	}
	if !ok {
		return core.Forbidden
	}
	tag, err := tx.Exec(ctx, `update work_orders set status = 'received', version = version + 1 where id = $1 and status = 'transit'`, id)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	from, to := "transit", "received"
	if err := event(ctx, tx, a, id, "advance", &from, &to, note); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `update return_requests set status = 'received', version = version + 1 where order_id = $1 and status in ('approved','transit')`, id)
	return err
}

func (s *Service) SetQuote(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		Version int   `json:"version"`
		Amount  int64 `json:"amount"`
	}](r)
	if err != nil {
		return nil, err
	}
	if in.Amount <= 0 {
		return nil, core.Invalid("invalid", "amount")
	}
	return nil, s.change(r, in.Version, func(o *Order) (string, error) {
		if o.Status != "quote" {
			return "", core.Conflict("not_allowed_now")
		}
		return "order.quote", nil
	}, func(ctx context.Context, tx pgx.Tx, a *core.Actor, o *Order) error {
		currency, ok := core.Currency(strings.Split(o.Number, "-")[0])
		if !ok {
			return core.Conflict("no_currency")
		}
		if _, err := tx.Exec(ctx, `update work_orders set quote_amount = $2, quote_currency = $3, version = version + 1 where id = $1`, o.ID, in.Amount, currency); err != nil {
			return err
		}
		return event(ctx, tx, a, o.ID, "set_quote", nil, nil, fmt.Sprintf("%d %s", in.Amount, currency))
	})
}

type person struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Open int    `json:"open"` // orders they already have in hand
}

const technicians = `select u.id, u.name, 0 from users u where u.active and u.maker_id is null and exists (
	select 1 from user_roles ur join role_permissions p on p.role_id = ur.role_id
	where ur.user_id = u.id and p.permission in ('order.repair:own', 'order.repair') and ur.org_id = any ((select path from org_units where id = $1)::bigint[]))`

func (s *Service) Technicians(r *http.Request) (any, error) {
	id, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	out := []person{}
	err = s.DB.As(ctx, core.ActorFrom(ctx), "order.assign", func(tx pgx.Tx) error {
		o, err := get(ctx, tx, id)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, technicians+` order by u.name`, o.OrgID)
		if err != nil {
			return err
		}
		if out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[person]); err != nil {
			return err
		}
		for i := range out {
			if err := tx.QueryRow(ctx, `select count(*) from work_orders where technician_id = $1 and closed_at is null`, out[i].ID).Scan(&out[i].Open); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

func (s *Service) Assign(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		Version      int   `json:"version"`
		TechnicianID int64 `json:"technician_id"`
	}](r)
	if err != nil {
		return nil, err
	}
	return nil, s.change(r, in.Version, func(o *Order) (string, error) {
		if !canAssign(o) {
			return "", core.Conflict("not_allowed_now")
		}
		return "order.assign", nil
	}, func(ctx context.Context, tx pgx.Tx, a *core.Actor, o *Order) error {
		var p person
		err := tx.QueryRow(ctx, technicians+` and u.id = $2`, o.OrgID, in.TechnicianID).Scan(&p.ID, &p.Name, &p.Open)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Invalid("invalid", "technician_id")
		}
		if err != nil {
			return err
		}
		to := o.Status
		if to == "new" {
			to = "assigned"
		}
		if _, err := tx.Exec(ctx, `update work_orders set technician_id = $2, status = $3, version = version + 1 where id = $1`, o.ID, p.ID, to); err != nil {
			return err
		}
		return event(ctx, tx, a, o.ID, "assign", &o.Status, &to, p.Name)
	})
}

// Summary counts open orders by status, and returns waiting for a decision.
func (s *Service) Summary(r *http.Request) (any, error) {
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	out := struct {
		Orders  map[string]int `json:"orders"`
		Returns int            `json:"returns"`
		Cases   int            `json:"cases"`
		Low     int            `json:"low"`       // parts below their minimum
		Counts  int            `json:"counts"`    // stock counts waiting for review
		Old     int            `json:"old_parts"` // removed parts waiting for a decision
		Scraps  int            `json:"scraps"`    // scrap requests waiting for review
		Parcels int            `json:"parcels"`   // parcels nobody forecast, or that differ from the forecast
	}{Orders: map[string]int{}}
	err := s.DB.As(ctx, a, "order.read", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select status, count(*) from work_orders where closed_at is null group by status`)
		if err != nil {
			return err
		}
		var status string
		var n int
		if _, err := pgx.ForEachRow(rows, []any{&status, &n}, func() error { out.Orders[status] = n; return nil }); err != nil {
			return err
		}
		if a.Can("return.read") {
			if err := db.Scope(ctx, tx, a, "return.read"); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `select (select count(*) from return_requests where status = 'requested'), (select count(*) from parcels where status in ('unclaimed','problem'))`).Scan(&out.Returns, &out.Parcels); err != nil {
				return err
			}
		}
		if a.Can("stock.manage") {
			if err := db.Scope(ctx, tx, a, "stock.manage"); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `select (select count(*) from stock s where `+stock.Low+`), (select count(*) from stock_counts where status = 'review'),
				(select count(*) from old_parts where status in ('judge','refurb','supplier')), (select count(*) from scraps where status = 'requested')`).Scan(&out.Low, &out.Counts, &out.Old, &out.Scraps); err != nil {
				return err
			}
		}
		if !a.Can("case.review") {
			return nil
		}
		if err := db.Scope(ctx, tx, a, "case.review"); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `select count(*) from repair_cases where status = 'review'`).Scan(&out.Cases)
	})
	return out, err
}
