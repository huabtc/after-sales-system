// Package returns handles return requests from staff and makers.
package returns

import (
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
	"aftersales/internal/tracking"
)

type Service struct{ DB *db.DB }

type Return struct {
	ID           int64     `json:"id"`
	Number       string    `json:"number"`
	OrgID        int64     `json:"org_id"`
	OrgName      string    `json:"org_name"`
	ProductID    int64     `json:"product_id"`
	MakerID      int64     `json:"maker_id"`
	OrderID      *int64    `json:"order_id"`
	OrderNumber  *string   `json:"order_number"`
	Serial       string    `json:"serial"`
	Reason       string    `json:"reason"`
	Resolution   string    `json:"resolution"`
	Description  string    `json:"description"`
	Tracking     string    `json:"tracking"`
	Status       string    `json:"status"`
	DecisionNote string    `json:"decision_note"`
	Version      int       `json:"version"`
	ByMaker      bool      `json:"by_maker"`
	CreatedAt    time.Time `json:"created_at"`
	Actions      []string  `json:"actions"`
}

type step struct{ from, to, permission string }

var steps = map[string]step{
	"approve": {"requested", "approved", "return.approve"},
	"reject":  {"requested", "rejected", "return.approve"},
	"ship":    {"approved", "transit", "return.create"},
	"receive": {"transit", "received", "return.receive"},
	"close":   {"received", "closed", "return.approve"},
}

var actionOrder = []string{"approve", "reject", "ship", "receive", "close"}

func (s *Service) List(r *http.Request) (any, error) {
	ctx, a, q := r.Context(), core.ActorFrom(r.Context()), r.URL.Query()
	out := core.Page[Return]{Items: []Return{}}
	const from = ` from return_requests x join org_units u on u.id = x.org_id join users c on c.id = x.created_by left join work_orders o on o.id = x.order_id
		where ($1 = '' or x.status = $1) and ($2 = '' or strpos(lower(x.number || ' ' || x.serial || ' ' || x.tracking || ' ' || coalesce(o.number, '')), lower($2)) > 0)`
	args := []any{q.Get("status"), strings.TrimSpace(q.Get("q"))}
	err := s.DB.As(ctx, a, "return.read", func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `select count(*)`+from, args...).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `select x.id, x.number, x.org_id, u.name, x.product_id, x.maker_id, x.order_id, o.number, x.serial, x.reason, x.resolution, x.description,
			x.tracking, x.status, x.decision_note, x.version, c.maker_id is not null, x.created_at, u.path`+from+fmt.Sprintf(` order by x.id desc limit %d offset %d`, core.PageSize, core.Offset(r)), args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (x Return, err error) {
			var path []int64
			err = row.Scan(&x.ID, &x.Number, &x.OrgID, &x.OrgName, &x.ProductID, &x.MakerID, &x.OrderID, &x.OrderNumber, &x.Serial, &x.Reason, &x.Resolution, &x.Description,
				&x.Tracking, &x.Status, &x.DecisionNote, &x.Version, &x.ByMaker, &x.CreatedAt, &path)
			x.Actions = []string{}
			for _, name := range actionOrder {
				if st := steps[name]; st.from == x.Status && a.Covers(path, st.permission) && (x.OrderID == nil || !byOrder(name)) {
					x.Actions = append(x.Actions, name)
				}
			}
			return
		})
		return err
	})
	return out, err
}

// byOrder: once a repair order is linked, receiving and closing follow the order.
func byOrder(action string) bool { return action == "receive" || action == "close" }

type center struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
}

// Centers lists where a return can be sent. Makers get names only, not the tree.
func (s *Service) Centers(r *http.Request) (any, error) {
	a := core.ActorFrom(r.Context())
	if !a.Can("return.create") {
		return nil, core.Forbidden
	}
	roots, _ := a.Roots("return.create")
	rows, err := s.DB.Pool.Query(r.Context(), `select id, name, name_en from org_units u where kind = 'center' and ($1 or path && $2::bigint[])
		and not exists (select 1 from org_units p where p.id = any (u.path) and not p.active) order by name`, a.MakerID != nil, roots)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[center])
}

func (s *Service) Create(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		OrgID       int64  `json:"org_id"`
		ProductID   int64  `json:"product_id"`
		OrderNumber string `json:"order_number"`
		Serial      string `json:"serial"`
		Reason      string `json:"reason"`
		Resolution  string `json:"resolution"`
		Description string `json:"description"`
		Tracking    string `json:"tracking"` // when the sender already has it, so the parcel is recognized on arrival
	}](r)
	if err != nil {
		return nil, err
	}
	for _, p := range []*string{&in.OrderNumber, &in.Serial, &in.Description} {
		*p = strings.TrimSpace(*p)
	}
	in.Tracking = tracking.Clean(in.Tracking)
	switch {
	case !slices.Contains([]string{"fault", "quality", "transit_damage", "unwanted"}, in.Reason):
		return nil, core.Invalid("invalid", "reason")
	case !slices.Contains([]string{"repair", "replace", "to_maker"}, in.Resolution):
		return nil, core.Invalid("invalid", "resolution")
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	out := struct {
		ID     int64  `json:"id"`
		Number string `json:"number"`
	}{}
	err = s.DB.As(ctx, a, "return.create", func(tx pgx.Tx) error {
		var path []int64
		err := tx.QueryRow(ctx, `select path from org_units u where id = $1 and kind = 'center' and not exists (select 1 from org_units p where p.id = any (u.path) and not p.active)`, in.OrgID).Scan(&path)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && a.MakerID == nil && !a.Covers(path, "return.create")) {
			return core.Invalid("invalid", "org_id")
		}
		if err != nil {
			return err
		}
		// Row-level security shows a maker only its own products and orders, so a
		// product or order of another maker looks the same as one that does not exist.
		var makerID int64
		err = tx.QueryRow(ctx, `select maker_id from products where id = $1 and active`, in.ProductID).Scan(&makerID)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Invalid("invalid", "product_id")
		}
		if err != nil {
			return err
		}
		var orderID *int64
		if in.OrderNumber != "" {
			err := tx.QueryRow(ctx, `select id from work_orders where number = upper($1) and product_id = $2 and org_id = $3`, in.OrderNumber, in.ProductID, in.OrgID).Scan(&orderID)
			if errors.Is(err, pgx.ErrNoRows) {
				return core.Invalid("order_not_found", "order_number")
			}
			if err != nil {
				return err
			}
		}
		n, err := db.Next(ctx, tx, "return")
		if err != nil {
			return err
		}
		out.Number = fmt.Sprintf("RMA-%06d", n)
		err = tx.QueryRow(ctx, `insert into return_requests (number, org_id, product_id, maker_id, order_id, serial, reason, resolution, description, tracking, created_by)
			values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) returning id`, out.Number, in.OrgID, in.ProductID, makerID, orderID, in.Serial, in.Reason, in.Resolution, in.Description, in.Tracking, a.UserID).Scan(&out.ID)
		if err != nil {
			return err
		}
		return arrivals.Link(ctx, tx, a, arrivals.Forecast{ReturnID: &out.ID, OrgID: in.OrgID, MakerID: makerID, Tracking: in.Tracking})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) Act(r *http.Request) (any, error) {
	id, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	in, err := core.Body[struct {
		Action   string `json:"action"`
		Version  int    `json:"version"`
		Note     string `json:"note"`
		Tracking string `json:"tracking"`
	}](r)
	if err != nil {
		return nil, err
	}
	in.Note, in.Tracking = strings.TrimSpace(in.Note), tracking.Clean(in.Tracking)
	st, ok := steps[in.Action]
	switch {
	case !ok:
		return nil, core.Invalid("invalid", "action")
	case in.Action == "reject" && in.Note == "":
		return nil, core.Invalid("required", "note")
	case in.Action == "ship" && in.Tracking == "":
		return nil, core.Invalid("required", "tracking")
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	if a.MakerID != nil {
		return nil, core.Forbidden
	}
	return nil, s.DB.As(ctx, a, st.permission, func(tx pgx.Tx) error {
		var status string
		var version int
		var orderID *int64
		var by int64
		f := arrivals.Forecast{ReturnID: &id, Tracking: in.Tracking}
		var known string
		if err := tx.QueryRow(ctx, `select status, version, order_id, created_by, org_id, maker_id, tracking from return_requests where id = $1 for update`, id).Scan(&status, &version, &orderID, &by, &f.OrgID, &f.MakerID, &known); err != nil {
			return err
		}
		switch {
		case version != in.Version:
			return core.Stale
		case status != st.from || (orderID != nil && byOrder(in.Action)):
			return core.Conflict("not_allowed_now")
		case st.from == "requested" && by == a.UserID:
			return core.Conflict("own_request") // nobody approves their own request
		}
		if in.Action == "approve" && known != "" {
			st.to = "transit" // it was sent before we agreed
		}
		_, err := tx.Exec(ctx, `update return_requests set status = $2, version = version + 1,
			decision_note = case when $5 then $3 else decision_note end,
			tracking = case when $6 then $4 else tracking end where id = $1`, id, st.to, in.Note, in.Tracking, st.from == "requested", in.Action == "ship")
		if err != nil {
			return err
		}
		if in.Action == "ship" {
			if err := arrivals.Link(ctx, tx, a, f); err != nil {
				return err
			}
		}
		return db.Audit(ctx, tx, a, "return."+in.Action, fmt.Sprintf("return:%d", id), status, st.to)
	})
}
