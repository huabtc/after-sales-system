// Package parcels handles boxes that arrive at a center: finding their
// forecast, checking what is inside, and claims on boxes nobody announced.
package parcels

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
	"aftersales/internal/orders"
	"aftersales/internal/tracking"
)

type Service struct{ DB *db.DB }

type Item struct {
	ID           int64    `json:"id"`
	ProductID    int64    `json:"product_id"`
	Product      string   `json:"product"`
	ProductEn    string   `json:"product_en"`
	Maker        string   `json:"maker"`
	Serial       string   `json:"serial"` // empty when there is nothing to compare
	ReturnNumber *string  `json:"return_number"`
	OrderID      *int64   `json:"order_id"`
	OrderNumber  *string  `json:"order_number"`
	Description  string   `json:"description"`
	Blocked      string   `json:"blocked"`  // why it cannot be received yet
	Problems     []string `json:"problems"` // null until checked
	FoundSerial  string   `json:"found_serial"`
	Note         string   `json:"note"`
	Resolution   *string  `json:"resolution"`
	parcelID     int64
	returnID     *int64
}

type Claim struct {
	ID           int64     `json:"id"`
	Maker        string    `json:"maker"`
	ReturnNumber string    `json:"return_number"`
	ProductID    int64     `json:"product_id"`
	Serial       string    `json:"serial"`
	Description  string    `json:"description"`
	Note         string    `json:"note"`
	Status       string    `json:"status"`
	Answer       string    `json:"answer"`
	CreatedAt    time.Time `json:"created_at"`
}

type Parcel struct {
	ID        int64     `json:"id"`
	Number    *string   `json:"number"`
	OrgID     int64     `json:"org_id"`
	OrgName   string    `json:"org_name"`
	Tracking  string    `json:"tracking"`
	Carrier   string    `json:"carrier"`
	Status    string    `json:"status"`
	ForwardTo *string   `json:"forward_to"`
	Extra     string    `json:"extra"`
	Note      string    `json:"note"`
	Station   *string   `json:"station"`
	Printed   bool      `json:"printed"`
	Version   int       `json:"version"`
	ArrivedAt time.Time `json:"arrived_at"`
	Items     []Item    `json:"items"`
	Claims    []Claim   `json:"claims"`
	Photos    []int64   `json:"photos"`
	Actions   []string  `json:"actions"`
	path      []int64
}

const selectParcel = `select x.id, x.number, x.org_id, u.name, x.tracking, x.carrier, x.status, f.name, x.extra, x.note, s.name, x.label_printed_at is not null, x.version, x.arrived_at, u.path
	from parcels x join org_units u on u.id = x.org_id left join org_units f on f.id = x.forward_org_id left join stations s on s.id = x.station_id`

func collect(ctx context.Context, tx pgx.Tx, a *core.Actor, tail string, args ...any) ([]Parcel, error) {
	rows, err := tx.Query(ctx, selectParcel+tail, args...)
	if err != nil {
		return nil, err
	}
	at := map[int64]int{}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (x Parcel, err error) {
		err = row.Scan(&x.ID, &x.Number, &x.OrgID, &x.OrgName, &x.Tracking, &x.Carrier, &x.Status, &x.ForwardTo, &x.Extra, &x.Note, &x.Station, &x.Printed, &x.Version, &x.ArrivedAt, &x.path)
		x.Items, x.Claims, x.Photos, x.Actions = []Item{}, []Claim{}, []int64{}, actions(a, &x)
		if a.MakerID != nil { // a box can hold goods of several makers
			x.Extra, x.Note, x.Station = "", "", nil
		}
		return
	})
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for i := range list {
		at[list[i].ID] = i
		ids = append(ids, list[i].ID)
	}
	items, err := itemsOf(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		p := &list[at[it.parcelID]]
		p.Items = append(p.Items, it)
	}
	rows, err = tx.Query(ctx, `select c.parcel_id, c.id, m.name, x.number, x.product_id, x.serial, x.description, c.note, c.status, c.answer, c.created_at
		from parcel_claims c join makers m on m.id = c.maker_id join return_requests x on x.id = c.return_id where c.parcel_id = any ($1) order by c.id`, ids)
	if err != nil {
		return nil, err
	}
	var id int64
	var c Claim
	if _, err := pgx.ForEachRow(rows, []any{&id, &c.ID, &c.Maker, &c.ReturnNumber, &c.ProductID, &c.Serial, &c.Description, &c.Note, &c.Status, &c.Answer, &c.CreatedAt}, func() error {
		list[at[id]].Claims = append(list[at[id]].Claims, c)
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `select parcel_id, id from parcel_photos where parcel_id = any ($1) order by id`, ids)
	if err != nil {
		return nil, err
	}
	var photo int64
	_, err = pgx.ForEachRow(rows, []any{&id, &photo}, func() error {
		list[at[id]].Photos = append(list[at[id]].Photos, photo)
		return nil
	})
	return list, err
}

func itemsOf(ctx context.Context, tx pgx.Tx, parcels []int64) ([]Item, error) {
	rows, err := tx.Query(ctx, `select i.parcel_id, i.id, p.id, p.name, p.name_en, m.name,
		case when p.has_serial then coalesce(nullif(x.serial, ''), d.serial, '') else '' end,
		i.return_id, x.number, o.id, o.number, coalesce(nullif(x.description, ''), o.fault, ''),
		case when x.status = 'requested' then 'return_not_approved'
			when x.status = 'rejected' or o.status = 'cancelled' then 'not_allowed_now' else '' end,
		i.problems, i.found_serial, i.note, i.resolution
		from parcel_items i left join return_requests x on x.id = i.return_id
		left join work_orders o on o.id = coalesce(i.order_id, x.order_id) left join devices d on d.id = o.device_id
		join products p on p.id = coalesce(x.product_id, o.product_id) join makers m on m.id = i.maker_id
		where i.parcel_id = any ($1) order by i.id`, parcels)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (it Item, err error) {
		err = row.Scan(&it.parcelID, &it.ID, &it.ProductID, &it.Product, &it.ProductEn, &it.Maker, &it.Serial, &it.returnID, &it.ReturnNumber, &it.OrderID, &it.OrderNumber,
			&it.Description, &it.Blocked, &it.Problems, &it.FoundSerial, &it.Note, &it.Resolution)
		return
	})
}

// actions lists what this person may do with the parcel now.
func actions(a *core.Actor, x *Parcel) []string {
	out := []string{}
	if a.MakerID != nil {
		if x.Status == "unclaimed" && a.Can("return.create") {
			out = append(out, "claim")
		}
		return out
	}
	if a.Covers(x.path, "return.receive") {
		switch x.Status {
		case "unclaimed":
			out = append(out, "link", "reprint", "photo", "void")
		case "waiting":
			out = append(out, "check", "photo", "void")
		case "problem":
			out = append(out, "photo")
		case "forward":
			out = append(out, "void")
		}
	}
	if x.Status == "problem" && a.Covers(x.path, "return.approve") {
		out = append(out, "resolve")
	}
	return out
}

func (s *Service) List(r *http.Request) (any, error) {
	ctx, a, q := r.Context(), core.ActorFrom(r.Context()), r.URL.Query()
	out := core.Page[Parcel]{Items: []Parcel{}}
	const where = ` where ($1 = '' or x.status = $1 or ($1 = 'open' and x.status in ('unclaimed','waiting','problem')))
		and ($2 = '' or strpos(lower(coalesce(x.number, '') || ' ' || x.tracking), lower($2)) > 0 or ($3 <> '' and strpos(track_key(x.tracking), $3) > 0)
			or exists (select 1 from parcel_items i left join return_requests n on n.id = i.return_id left join work_orders o on o.id = coalesce(i.order_id, n.order_id)
				where i.parcel_id = x.id and strpos(lower(coalesce(n.number, '') || ' ' || coalesce(o.number, '') || ' ' || coalesce(n.serial, '')), lower($2)) > 0))`
	text := strings.TrimSpace(q.Get("q"))
	key := ""
	if c := tracking.Read(text); len(c) > 0 { // a barcode scanned into the search box
		key = c[0].Number
	}
	args := []any{q.Get("status"), text, key}
	err := s.DB.As(ctx, a, "return.read", func(tx pgx.Tx) (err error) {
		if err := tx.QueryRow(ctx, `select count(*) from parcels x`+where, args...).Scan(&out.Total); err != nil {
			return err
		}
		out.Items, err = collect(ctx, tx, a, where+fmt.Sprintf(` order by x.id desc limit %d offset %d`, core.PageSize, core.Offset(r)), args...)
		return err
	})
	return out, err
}

func one(ctx context.Context, tx pgx.Tx, a *core.Actor, id int64) (*Parcel, error) {
	list, err := collect(ctx, tx, a, ` where x.id = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, core.NotFound
	}
	return &list[0], nil
}

// change locks a parcel, checks the caller may do this now and saw its latest version.
func (s *Service) change(r *http.Request, action, permission string, version int, fn func(context.Context, pgx.Tx, *core.Actor, *Parcel) error) error {
	id, err := core.PathID(r, "id")
	if err != nil {
		return err
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	if a.MakerID != nil {
		return core.Forbidden
	}
	return s.DB.As(ctx, a, permission, func(tx pgx.Tx) error {
		if err := arrivals.Lock(ctx, tx, id); err != nil {
			return err
		}
		p, err := one(ctx, tx, a, id)
		if err != nil {
			return err
		}
		if p.Version != version {
			return core.Stale
		}
		if !slices.Contains(p.Actions, action) {
			return core.Conflict("not_allowed_now")
		}
		if err := fn(ctx, tx, a, p); err != nil {
			return err
		}
		if err := db.Scope(ctx, tx, a, permission); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `update parcels set version = version + 1 where id = $1 and version = $2`, id, version)
		return err
	})
}

func audit(ctx context.Context, tx pgx.Tx, a *core.Actor, action string, id int64, detail any) error {
	return db.Audit(ctx, tx, a, "parcel."+action, fmt.Sprintf("parcel:%d", id), nil, detail)
}

// Link attaches the forecast staff found for an unclaimed parcel, by return or order number.
func (s *Service) Link(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		Version int    `json:"version"`
		Number  string `json:"number"`
	}](r)
	if err != nil {
		return nil, err
	}
	return nil, s.change(r, "link", "return.receive", in.Version, func(ctx context.Context, tx pgx.Tx, a *core.Actor, p *Parcel) error {
		number := strings.ToUpper(strings.TrimSpace(in.Number))
		var id int64
		err := tx.QueryRow(ctx, `select id from return_requests where org_id = $1 and (number = $2 or order_id = (select id from work_orders where number = $2))`, p.OrgID, number).Scan(&id)
		if err == nil {
			return attachReturn(ctx, tx, a, p, id)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		f := arrivals.Forecast{OrderID: &id, OrgID: p.OrgID}
		err = tx.QueryRow(ctx, `update work_orders set inbound_tracking = $3, version = version + 1 where org_id = $1 and number = $2 and mode = 'mail' and status = 'transit' returning id, maker_id`, p.OrgID, number, p.Tracking).Scan(&id, &f.MakerID)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Invalid("no_such_forecast", "forecast")
		}
		if err != nil {
			return err
		}
		return linked(arrivals.Attach(ctx, tx, a, p.ID, f))
	})
}

func attachReturn(ctx context.Context, tx pgx.Tx, a *core.Actor, p *Parcel, returnID int64) error {
	f := arrivals.Forecast{ReturnID: &returnID, OrgID: p.OrgID}
	err := tx.QueryRow(ctx, `update return_requests set tracking = $3, version = version + 1, status = case when status = 'approved' then 'transit' else status end
		where id = $1 and org_id = $2 and status in ('requested','approved','transit') returning maker_id`, returnID, p.OrgID, p.Tracking).Scan(&f.MakerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return core.Invalid("no_such_forecast", "forecast")
	}
	if err != nil {
		return err
	}
	return linked(arrivals.Attach(ctx, tx, a, p.ID, f))
}

// linked names the problem when the forecast already belongs to another parcel.
func linked(err error) error {
	var e interface{ SQLState() string }
	if errors.As(err, &e) && e.SQLState() == "23505" {
		return core.Conflict("in_other_parcel")
	}
	return err
}

// Claim is how a maker says an unclaimed parcel is theirs. They name the return
// it belongs to; without one, they add a return with this tracking number, which
// makes the claim.
func (s *Service) Claim(r *http.Request) (any, error) {
	id, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	in, err := core.Body[struct {
		Number string `json:"number"`
		Note   string `json:"note"`
	}](r)
	if err != nil {
		return nil, err
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	if a.MakerID == nil {
		return nil, core.Forbidden
	}
	return nil, s.DB.As(ctx, a, "return.create", func(tx pgx.Tx) error {
		if err := arrivals.Lock(ctx, tx, id); err != nil {
			return err
		}
		p, err := one(ctx, tx, a, id)
		if err != nil {
			return err
		}
		if !slices.Contains(p.Actions, "claim") {
			return core.Conflict("not_allowed_now")
		}
		var returnID int64
		err = tx.QueryRow(ctx, `select id from return_requests where number = $1 and org_id = $2 and status in ('requested','approved','transit')`, strings.ToUpper(strings.TrimSpace(in.Number)), p.OrgID).Scan(&returnID)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Invalid("no_such_forecast", "forecast")
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into parcel_claims (parcel_id, org_id, maker_id, return_id, note, created_by) values ($1,$2,$3,$4,$5,$6)`, id, p.OrgID, *a.MakerID, returnID, strings.TrimSpace(in.Note), a.UserID)
		if err := linked(err); err != nil {
			if e, ok := err.(*core.Error); ok && e.Code == "in_other_parcel" {
				return core.Conflict("already_claimed")
			}
			return err
		}
		return audit(ctx, tx, a, "claim", id, in)
	})
}

// Decide accepts or rejects a claim. Accepting it rejects all others.
func (s *Service) Decide(r *http.Request) (any, error) {
	claimID, err := core.PathID(r, "claim")
	if err != nil {
		return nil, err
	}
	in, err := core.Body[struct {
		Version int    `json:"version"`
		Accept  bool   `json:"accept"`
		Note    string `json:"note"`
	}](r)
	if err != nil {
		return nil, err
	}
	in.Note = strings.TrimSpace(in.Note)
	if !in.Accept && in.Note == "" {
		return nil, core.Invalid("required", "note")
	}
	return nil, s.change(r, "link", "return.receive", in.Version, func(ctx context.Context, tx pgx.Tx, a *core.Actor, p *Parcel) error {
		var returnID int64
		status := map[bool]string{true: "accepted", false: "rejected"}[in.Accept]
		if err := tx.QueryRow(ctx, `update parcel_claims set status = $3, answer = $4, decided_by = $5, decided_at = now() where id = $1 and parcel_id = $2 and status = 'pending' returning return_id`,
			claimID, p.ID, status, in.Note, a.UserID).Scan(&returnID); err != nil {
			return err
		}
		if err := audit(ctx, tx, a, "claim_"+status, p.ID, map[string]any{"claim": claimID, "note": in.Note}); err != nil || !in.Accept {
			return err
		}
		return attachReturn(ctx, tx, a, p, returnID)
	})
}

type checked struct {
	ID       int64    `json:"id"`
	Problems []string `json:"problems"` // empty when it is as forecast
	Serial   string   `json:"serial"`   // read from the product
	Note     string   `json:"note"`
}

type checkInput struct {
	Version int       `json:"version"`
	Items   []checked `json:"items"`
	Extra   string    `json:"extra"`
}

var problems = []string{"missing", "wrong_product", "wrong_serial", "damaged", "incomplete", "other"}

// Check records what was in the box. Items as forecast are received at once;
// anything else is registered as a problem for a manager to decide.
func (s *Service) Check(r *http.Request) (any, error) {
	in, err := core.Body[checkInput](r)
	if err != nil {
		return nil, err
	}
	out := struct {
		Status string `json:"status"`
	}{"received"}
	err = s.change(r, "check", "return.receive", in.Version, func(ctx context.Context, tx pgx.Tx, a *core.Actor, p *Parcel) error {
		if len(in.Items) != len(p.Items) {
			return core.Invalid("invalid", "items")
		}
		in.Extra = strings.TrimSpace(in.Extra)
		if in.Extra != "" {
			out.Status = "problem"
		}
		for _, it := range p.Items {
			i := slices.IndexFunc(in.Items, func(x checked) bool { return x.ID == it.ID })
			if i < 0 {
				return core.Invalid("invalid", "items")
			}
			got := in.Items[i]
			got.Serial, got.Note = strings.TrimSpace(got.Serial), strings.TrimSpace(got.Note)
			found := []string{}
			for _, x := range got.Problems {
				if !slices.Contains(problems, x) {
					return core.Invalid("invalid", "problems")
				}
				if x != "wrong_serial" && !slices.Contains(found, x) { // decided below, not by the caller
					found = append(found, x)
				}
			}
			absent := slices.Contains(found, "missing") || slices.Contains(found, "wrong_product")
			switch {
			case slices.Contains(found, "other") && got.Note == "":
				return core.Invalid("required", "note")
			case it.Serial == "" || absent || strings.EqualFold(got.Serial, it.Serial):
			case got.Serial == "" && len(found) == 0:
				return core.Invalid("required", "serial")
			case got.Serial != "":
				found = append(found, "wrong_serial")
			}
			if len(found) > 0 {
				out.Status = "problem"
			} else if err := receive(ctx, tx, a, p, &it, got.Serial); err != nil {
				return err
			}
			if err := db.Scope(ctx, tx, a, "return.receive"); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `update parcel_items set problems = $2, found_serial = $3, note = $4, checked_by = $5, checked_at = now() where id = $1`, it.ID, found, got.Serial, got.Note, a.UserID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `update parcels set status = $2, extra = $3 where id = $1`, p.ID, out.Status, in.Extra); err != nil {
			return err
		}
		return audit(ctx, tx, a, "check", p.ID, in)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// receive marks the forecast behind an item as arrived.
func receive(ctx context.Context, tx pgx.Tx, a *core.Actor, p *Parcel, it *Item, serial string) error {
	if it.Blocked != "" {
		return core.Conflict(it.Blocked)
	}
	if it.returnID != nil && it.Serial == "" && serial != "" {
		if _, err := tx.Exec(ctx, `update return_requests set serial = $2 where id = $1 and serial = ''`, *it.returnID, serial); err != nil {
			return err
		}
	}
	if it.OrderID != nil {
		return orders.Receive(ctx, tx, a, *it.OrderID, p.Tracking)
	}
	_, err := tx.Exec(ctx, `update return_requests set status = 'received', version = version + 1 where id = $1 and status in ('approved','transit')`, *it.returnID)
	return err
}

// Resolve closes a parcel with problems, deciding each item that differs:
// accept it as it is, refuse it, or keep waiting because it was not in this box.
func (s *Service) Resolve(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		Version int              `json:"version"`
		Note    string           `json:"note"`
		Items   map[int64]string `json:"items"`
	}](r)
	if err != nil {
		return nil, err
	}
	in.Note = strings.TrimSpace(in.Note)
	if in.Note == "" {
		return nil, core.Invalid("required", "note")
	}
	return nil, s.change(r, "resolve", "return.approve", in.Version, func(ctx context.Context, tx pgx.Tx, a *core.Actor, p *Parcel) error {
		for _, it := range p.Items {
			if len(it.Problems) == 0 {
				continue
			}
			missing, to := slices.Contains(it.Problems, "missing"), in.Items[it.ID]
			switch {
			case to == "accept" && !missing:
				if err := receive(ctx, tx, a, p, &it, ""); err != nil {
					return err
				}
			case to == "wait" && missing:
			case to == "refuse":
				// An order stays open: staff talk to the customer and cancel it themselves.
				if it.returnID != nil && it.OrderID == nil {
					if _, err := tx.Exec(ctx, `update return_requests set status = 'rejected', decision_note = $2, version = version + 1 where id = $1 and status in ('requested','approved','transit')`, *it.returnID, in.Note); err != nil {
						return err
					}
				}
			default:
				return core.Invalid("required", "resolution")
			}
			if err := db.Scope(ctx, tx, a, "return.approve"); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `update parcel_items set resolution = $2 where id = $1`, it.ID, to); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `update parcels set status = 'closed', note = $2 where id = $1`, p.ID, in.Note); err != nil {
			return err
		}
		return audit(ctx, tx, a, "resolve", p.ID, in)
	})
}

// Void takes back a parcel that was scanned by mistake.
func (s *Service) Void(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		Version int    `json:"version"`
		Note    string `json:"note"`
	}](r)
	if err != nil {
		return nil, err
	}
	if in.Note = strings.TrimSpace(in.Note); in.Note == "" {
		return nil, core.Invalid("required", "note")
	}
	return nil, s.change(r, "void", "return.receive", in.Version, func(ctx context.Context, tx pgx.Tx, a *core.Actor, p *Parcel) error {
		if _, err := tx.Exec(ctx, `delete from parcel_items where parcel_id = $1`, p.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update parcel_claims set status = 'rejected', answer = $2, decided_by = $3, decided_at = now() where parcel_id = $1 and status = 'pending'`, p.ID, in.Note, a.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update parcels set status = 'void', forward_org_id = null, note = $2 where id = $1`, p.ID, in.Note); err != nil {
			return err
		}
		return audit(ctx, tx, a, "void", p.ID, map[string]any{"note": in.Note, "items": p.Items})
	})
}

// Reprint makes the station print the label again the next time it scans the parcel.
func (s *Service) Reprint(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		Version int `json:"version"`
	}](r)
	if err != nil {
		return nil, err
	}
	return nil, s.change(r, "reprint", "return.receive", in.Version, func(ctx context.Context, tx pgx.Tx, a *core.Actor, p *Parcel) error {
		_, err := tx.Exec(ctx, `update parcels set label_printed_at = null where id = $1`, p.ID)
		return err
	})
}
