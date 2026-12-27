package stock

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/core"
	"aftersales/internal/db"
)

type OldPart struct {
	ID          int64     `json:"id"`
	Number      string    `json:"number"`
	OrgName     string    `json:"org_name"`
	OrderID     int64     `json:"order_id"`
	OrderNumber string    `json:"order_number"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	NameEn      string    `json:"name_en"`
	Unit        string    `json:"unit"`
	Quantity    int       `json:"quantity"`
	Status      string    `json:"status"`
	Note        string    `json:"note"`
	CreatedAt   time.Time `json:"created_at"`
	Actions     []string  `json:"actions"`
}

// oldSteps: which decision is possible from which status, and where it leads.
var oldSteps = []struct{ action, from, to string }{
	{"refurb", "judge", "refurb"},
	{"supplier", "judge", "supplier"},
	{"stock", "refurb", "stocked"},
	{"claimed", "supplier", "claimed"},
	{"scrap", "judge", "scrap"},
	{"scrap", "refurb", "scrap"},
}

const oldOpen = `('judge','refurb','supplier')`

func (s *Service) OldParts(r *http.Request) (any, error) {
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	args := filters(r)
	args["status"] = r.URL.Query().Get("status")
	var out core.Page[OldPart]
	err := s.DB.As(ctx, a, "stock.manage", func(tx pgx.Tx) (err error) {
		out, err = page[OldPart](ctx, tx, r, `select o.id, o.number, u.name, o.order_id, w.number, p.code, p.name, p.name_en, p.unit, o.quantity, o.status, o.note, o.created_at, '{}'::text[]`,
			`from old_parts o join parts p on p.id = o.part_id join org_units u on u.id = o.org_id join work_orders w on w.id = o.order_id
			where o.status <> 'void' and `+inOrg+` and (@status = '' or o.status = @status or (@status = 'open' and o.status in `+oldOpen+`))
			and (`+matches+` or strpos(lower(w.number || ' ' || o.number), lower(@q)) > 0)`, ` order by o.id desc`, args)
		return
	})
	for i := range out.Items {
		for _, st := range oldSteps {
			if st.from == out.Items[i].Status {
				out.Items[i].Actions = append(out.Items[i].Actions, st.action)
			}
		}
	}
	return out, err
}

// DecideOld moves a removed part on: refurbish, send to the supplier, stock it
// again or ask to scrap it.
func (s *Service) DecideOld(r *http.Request) (any, error) {
	id, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	in, err := core.Body[struct {
		Action string `json:"action"`
		From   string `json:"from"` // the status the caller saw
		Note   string `json:"note"`
	}](r)
	if err != nil {
		return nil, err
	}
	if in.Note = strings.TrimSpace(in.Note); in.Action == "scrap" && in.Note == "" {
		return nil, core.Invalid("required", "note")
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	return nil, s.DB.As(ctx, a, "stock.manage", func(tx pgx.Tx) error {
		var orgID, orderID, partID int64
		var quantity int
		var status string
		if err := tx.QueryRow(ctx, `select org_id, order_id, part_id, quantity, status from old_parts where id = $1 for update`, id).Scan(&orgID, &orderID, &partID, &quantity, &status); err != nil {
			return err
		}
		if status != in.From {
			return core.Stale
		}
		to := ""
		for _, st := range oldSteps {
			if st.action == in.Action && st.from == status {
				to = st.to
			}
		}
		if to == "" {
			return core.Conflict("not_allowed_now")
		}
		if _, err := tx.Exec(ctx, `update old_parts set status = $2, note = coalesce(nullif($3, ''), note), updated_at = now() where id = $1`, id, to, in.Note); err != nil {
			return err
		}
		switch in.Action {
		case "stock":
			if err := Apply(ctx, tx, a, Move{OrgID: orgID, PartID: partID, Condition: "refurb", Kind: "refurb", Quantity: quantity, OldPartID: &id}); err != nil {
				return err
			}
		case "scrap":
			if _, err := addScrap(ctx, tx, a, Scrap{Source: "old_part", Quantity: quantity, Reason: in.Note}, orgID, &partID, &id, &orderID, nil); err != nil {
				return err
			}
		}
		return db.Audit(ctx, tx, a, "old_part."+in.Action, fmt.Sprintf("old_part:%d", id), status, to)
	})
}

type Scrap struct {
	ID          int64     `json:"id"`
	Number      string    `json:"number"`
	OrgName     string    `json:"org_name"`
	Source      string    `json:"source"`
	Code        *string   `json:"code"`
	Name        string    `json:"name"`
	NameEn      string    `json:"name_en"`
	Serial      *string   `json:"serial"`
	Condition   *string   `json:"condition"`
	Quantity    int       `json:"quantity"`
	OrderID     *int64    `json:"order_id"`
	OrderNumber *string   `json:"order_number"`
	Reason      string    `json:"reason"`
	Loss        *int64    `json:"loss"`
	Currency    *string   `json:"currency"`
	Status      string    `json:"status"`
	ReviewNote  string    `json:"review_note"`
	Disposal    string    `json:"disposal"`
	CreatedBy   string    `json:"created_by"`
	Reviewer    *string   `json:"reviewer"`
	Mine        bool      `json:"mine"`
	CreatedAt   time.Time `json:"created_at"`
	Photos      []int64   `json:"photos"`
}

func (s *Service) Scraps(r *http.Request) (any, error) {
	ctx := r.Context()
	args := filters(r)
	args["status"] = r.URL.Query().Get("status")
	var out core.Page[Scrap]
	err := s.DB.As(ctx, core.ActorFrom(ctx), "stock.manage", func(tx pgx.Tx) (err error) {
		out, err = page[Scrap](ctx, tx, r, `select x.id, x.number, u.name, x.source, p.code, coalesce(p.name, d.name), coalesce(p.name_en, d.name_en), v.serial, x.condition, x.quantity,
			x.order_id, w.number, x.reason, x.loss, x.currency, x.status, x.review_note, x.disposal, c.name, k.name, x.created_by = app_user(), x.created_at,
			array(select f.id from scrap_photos f where f.scrap_id = x.id order by f.id)`,
			`from scraps x join org_units u on u.id = x.org_id join users c on c.id = x.created_by left join users k on k.id = x.reviewed_by
			left join parts p on p.id = x.part_id left join work_orders w on w.id = x.order_id
			left join devices v on x.source = 'product' and v.id = w.device_id left join products d on d.id = v.product_id
			where `+inOrg+` and (@status = '' or x.status = @status) and (@q = '' or strpos(lower(concat_ws(' ', x.number, p.code, p.name, p.name_en, w.number, v.serial)), lower(@q)) > 0)`,
			` order by x.id desc`, args)
		return
	})
	return out, err
}

func addScrap(ctx context.Context, tx pgx.Tx, a *core.Actor, x Scrap, orgID int64, partID, oldID, orderID *int64, currency *string) (id int64, err error) {
	n, err := db.Next(ctx, tx, "scrap")
	if err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, `insert into scraps (number, org_id, source, part_id, condition, old_part_id, order_id, quantity, reason, loss, currency, created_by)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) returning id`,
		fmt.Sprintf("SC-%06d", n), orgID, x.Source, partID, x.Condition, oldID, orderID, x.Quantity, x.Reason, x.Loss, currency, a.UserID).Scan(&id)
	return
}

// CreateScrap asks to scrap stock, or a product that cannot be repaired.
// Removed parts are scrapped from their own page. Nothing leaves stock yet.
func (s *Service) CreateScrap(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		OrgID       int64  `json:"org_id"`
		Source      string `json:"source"`
		PartID      int64  `json:"part_id"`
		Condition   string `json:"condition"`
		Quantity    int    `json:"quantity"`
		OrderNumber string `json:"order_number"`
		Reason      string `json:"reason"`
		Loss        *int64 `json:"loss"`
	}](r)
	if err != nil {
		return nil, err
	}
	x := Scrap{Source: in.Source, Quantity: in.Quantity, Reason: strings.TrimSpace(in.Reason), Loss: in.Loss}
	switch {
	case in.Source != "stock" && in.Source != "product":
		return nil, core.Invalid("invalid", "source")
	case x.Reason == "":
		return nil, core.Invalid("required", "scrap_reason")
	case in.Loss != nil && *in.Loss < 0:
		return nil, core.Invalid("invalid", "loss")
	case in.Source == "stock" && (in.Quantity <= 0 || in.Quantity > MaxQuantity):
		return nil, core.Invalid("invalid", "quantity")
	case in.Source == "stock" && !KnownCondition(in.Condition):
		return nil, core.Invalid("invalid", "condition")
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	var id int64
	err = s.DB.As(ctx, a, "stock.manage", func(tx pgx.Tx) error {
		currency, err := place(ctx, tx, in.OrgID)
		if err != nil {
			return err
		}
		if in.Loss == nil {
			currency = nil
		} else if currency == nil {
			return core.Conflict("no_currency")
		}
		if in.Source == "stock" {
			var have int
			err := tx.QueryRow(ctx, `select quantity from stock where org_id = $1 and part_id = $2 and condition = $3`, in.OrgID, in.PartID, in.Condition).Scan(&have)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if have < in.Quantity {
				return core.Conflict("not_enough_stock")
			}
			x.Condition = &in.Condition
			id, err = addScrap(ctx, tx, a, x, in.OrgID, &in.PartID, nil, nil, currency)
			return err
		}
		var orderID int64
		err = tx.QueryRow(ctx, `select id from work_orders where org_id = $1 and number = upper($2)`, in.OrgID, strings.TrimSpace(in.OrderNumber)).Scan(&orderID)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Invalid("order_not_here", "order_number")
		}
		if err != nil {
			return err
		}
		x.Quantity = 1
		id, err = addScrap(ctx, tx, a, x, in.OrgID, nil, nil, &orderID, currency)
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]int64{"id": id}, nil
}

// ReviewScrap approves or rejects a request made by somebody else. Approval
// takes the parts out of stock.
func (s *Service) ReviewScrap(r *http.Request) (any, error) {
	id, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	in, err := core.Body[struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}](r)
	if err != nil {
		return nil, err
	}
	if in.Note = strings.TrimSpace(in.Note); !slices.Contains([]string{"approved", "rejected"}, in.Status) {
		return nil, core.Invalid("invalid", "status")
	}
	if in.Status == "rejected" && in.Note == "" {
		return nil, core.Invalid("required", "note")
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	return nil, s.DB.As(ctx, a, "stock.approve", func(tx pgx.Tx) error {
		var orgID, author int64
		var partID, oldID *int64
		var condition *string
		var quantity int
		var source, status string
		if err := tx.QueryRow(ctx, `select org_id, created_by, part_id, old_part_id, condition, quantity, source, status from scraps where id = $1 for update`, id).
			Scan(&orgID, &author, &partID, &oldID, &condition, &quantity, &source, &status); err != nil {
			return err
		}
		if status != "requested" {
			return core.Stale
		}
		if author == a.UserID {
			return core.Conflict("own_scrap")
		}
		if _, err := tx.Exec(ctx, `update scraps set status = $2, review_note = $3, reviewed_by = $4, reviewed_at = now() where id = $1`, id, in.Status, in.Note, a.UserID); err != nil {
			return err
		}
		if source == "old_part" {
			_, err := tx.Exec(ctx, `update old_parts set status = $2, updated_at = now() where id = $1`, *oldID, map[string]string{"approved": "scrapped", "rejected": "judge"}[in.Status])
			return err
		}
		if source == "stock" && in.Status == "approved" {
			return Apply(ctx, tx, a, Move{OrgID: orgID, PartID: *partID, Condition: *condition, Kind: "scrap", Quantity: -quantity, ScrapID: &id})
		}
		return nil
	})
}

// Dispose records what physically happened to approved scrap.
func (s *Service) Dispose(r *http.Request) (any, error) {
	id, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	in, err := core.Body[struct {
		Note string `json:"note"`
	}](r)
	if err != nil {
		return nil, err
	}
	if in.Note = strings.TrimSpace(in.Note); in.Note == "" {
		return nil, core.Invalid("required", "disposal")
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	return nil, s.DB.As(ctx, a, "stock.manage", func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update scraps set status = 'disposed', disposal = $2, disposed_by = $3, disposed_at = now() where id = $1 and status = 'approved'`, id, in.Note, a.UserID)
		if err == nil && tag.RowsAffected() == 0 {
			err = core.Stale
		}
		return err
	})
}
