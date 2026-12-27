// Package stock keeps parts and consumables, and how many each center or
// warehouse has. Quantities change only through moves, which are never edited.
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

type Service struct{ DB *db.DB }

const MaxQuantity = 1_000_000

// Move is one change in stock. A negative quantity takes from stock.
type Move struct {
	OrgID     int64
	PartID    int64
	Condition string // "new" when empty
	Kind      string
	Quantity  int
	OrderID   *int64
	CountID   *int64
	OldPartID *int64
	ScrapID   *int64
	UnitCost  *int64
	Currency  *string
	Supplier  string
	Note      string
}

// KnownCondition reports whether c names one of the two kinds of stock kept
// for each part.
func KnownCondition(c string) bool { return c == "new" || c == "refurb" }

// Apply changes the quantity and records why. The transaction must be scoped to
// a permission that reaches the place.
func Apply(ctx context.Context, tx pgx.Tx, a *core.Actor, m Move) error {
	if m.Condition == "" {
		m.Condition = "new"
	}
	var balance int
	var err error
	if m.Quantity < 0 {
		err = tx.QueryRow(ctx, `update stock set quantity = quantity + $3 where org_id = $1 and part_id = $2 and condition = $4 and quantity + $3 >= 0 returning quantity`, m.OrgID, m.PartID, m.Quantity, m.Condition).Scan(&balance)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Conflict("not_enough_stock")
		}
	} else {
		err = tx.QueryRow(ctx, `insert into stock (org_id, part_id, quantity, condition) values ($1,$2,$3,$4)
			on conflict (org_id, part_id, condition) do update set quantity = stock.quantity + excluded.quantity returning quantity`, m.OrgID, m.PartID, m.Quantity, m.Condition).Scan(&balance)
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into stock_moves (org_id, part_id, kind, quantity, balance, order_id, count_id, unit_cost, currency, supplier, note, user_id, condition, old_part_id, scrap_id)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`, m.OrgID, m.PartID, m.Kind, m.Quantity, balance, m.OrderID, m.CountID, m.UnitCost, m.Currency, m.Supplier, m.Note, a.UserID, m.Condition, m.OldPartID, m.ScrapID)
	return err
}

// place checks that the scoped actor may keep stock at the unit, and returns
// the currency used there.
func place(ctx context.Context, tx pgx.Tx, orgID int64) (*string, error) {
	var country *string
	err := tx.QueryRow(ctx, `select (select country from org_units where id = any (u.path) and country is not null order by cardinality(path) desc limit 1)
		from org_units u where id = $1 and active and kind in ('center','warehouse','partner') and id = any (app_orgs())`, orgID).Scan(&country)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, core.Invalid("invalid", "org_id")
	}
	if err != nil || country == nil {
		return nil, err
	}
	if c, ok := core.Currency(*country); ok {
		return &c, nil
	}
	return nil, nil
}

type Place struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	NameEn   string  `json:"name_en"`
	Kind     string  `json:"kind"`
	Currency *string `json:"currency"`
}

// Places lists where the caller may keep stock.
func (s *Service) Places(r *http.Request) (any, error) {
	ctx := r.Context()
	out := []Place{}
	err := s.DB.As(ctx, core.ActorFrom(ctx), "stock.manage", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select u.id, u.name, u.name_en, u.kind,
			(select country from org_units where id = any (u.path) and country is not null order by cardinality(path) desc limit 1)
			from org_units u where active and kind in ('center','warehouse','partner') and id = any (app_orgs()) order by u.name, u.id`)
		if err != nil {
			return err
		}
		if out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Place]); err != nil {
			return err
		}
		for i := range out {
			country := out[i].Currency // read as a country above
			out[i].Currency = nil
			if country != nil {
				if c, ok := core.Currency(*country); ok {
					out[i].Currency = &c
				}
			}
		}
		return nil
	})
	return out, err
}

type Item struct {
	OrgID     int64  `json:"org_id"`
	OrgName   string `json:"org_name"`
	PartID    int64  `json:"part_id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	Kind      string `json:"kind"`
	Unit      string `json:"unit"`
	Condition string `json:"condition"`
	Quantity  int    `json:"quantity"`
	Minimum   int    `json:"minimum"`
	Low       bool   `json:"low"`
}

// Low holds for the row of new parts when new and refurbished together are
// fewer than the minimum.
const Low = `(s.condition = 'new' and s.minimum > (select sum(quantity) from stock x where x.org_id = s.org_id and x.part_id = s.part_id))`

const matches = `(strpos(lower(p.code), lower(@q)) > 0 or strpos(lower(p.name), lower(@q)) > 0 or strpos(lower(p.name_en), lower(@q)) > 0)`
const inOrg = `(@org = '' or u.path @> array[(select id from org_units where id::text = @org)])`

func filters(r *http.Request) pgx.NamedArgs {
	q := r.URL.Query()
	return pgx.NamedArgs{"q": strings.TrimSpace(q.Get("q")), "org": q.Get("org_id"), "low": q.Get("low") == "1", "part": q.Get("part_id"), "kind": q.Get("kind"), "product": q.Get("product_id"), "active": q.Get("active") == "1"}
}

// page counts and reads one page of a list.
func page[T any](ctx context.Context, tx pgx.Tx, r *http.Request, columns, from, order string, args pgx.NamedArgs) (out core.Page[T], err error) {
	if err = tx.QueryRow(ctx, `select count(*) `+from, args).Scan(&out.Total); err != nil {
		return
	}
	rows, err := tx.Query(ctx, columns+" "+from+order+fmt.Sprintf(` limit %d offset %d`, core.PageSize, core.Offset(r)), args)
	if err != nil {
		return
	}
	out.Items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	return
}

func (s *Service) List(r *http.Request) (any, error) {
	ctx := r.Context()
	var out core.Page[Item]
	err := s.DB.As(ctx, core.ActorFrom(ctx), "stock.read", func(tx pgx.Tx) (err error) {
		out, err = page[Item](ctx, tx, r, `select u.id, u.name, p.id, p.code, p.name, p.name_en, p.kind, p.unit, s.condition, s.quantity, s.minimum, `+Low,
			`from stock s join parts p on p.id = s.part_id join org_units u on u.id = s.org_id
			where `+inOrg+` and `+matches+` and (not @low or `+Low+`)`, ` order by p.code, u.name, u.id, s.condition`, filters(r))
		return
	})
	return out, err
}

type Entry struct {
	ID        int64     `json:"id"`
	At        time.Time `json:"at"`
	Kind      string    `json:"kind"`
	OrgName   string    `json:"org_name"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	NameEn    string    `json:"name_en"`
	Condition string    `json:"condition"`
	Quantity  int       `json:"quantity"`
	Balance   int       `json:"balance"`
	OrderID   *int64    `json:"order_id"`
	Ref       *string   `json:"reference"` // number of the order or count
	UnitCost  *int64    `json:"unit_cost"`
	Currency  *string   `json:"currency"`
	Supplier  string    `json:"supplier"`
	Note      string    `json:"note"`
	User      string    `json:"user"`
}

func (s *Service) Moves(r *http.Request) (any, error) {
	ctx := r.Context()
	var out core.Page[Entry]
	err := s.DB.As(ctx, core.ActorFrom(ctx), "stock.read", func(tx pgx.Tx) (err error) {
		out, err = page[Entry](ctx, tx, r, `select m.id, m.at, m.kind, u.name, p.code, p.name, p.name_en, m.condition, m.quantity, m.balance, m.order_id,
			coalesce((select number from work_orders where id = m.order_id), (select number from stock_counts where id = m.count_id), (select number from old_parts where id = m.old_part_id), (select number from scraps where id = m.scrap_id)), m.unit_cost, m.currency, m.supplier, m.note, w.name`,
			`from stock_moves m join parts p on p.id = m.part_id join org_units u on u.id = m.org_id join users w on w.id = m.user_id
			where `+inOrg+` and `+matches+` and (@part = '' or p.id::text = @part) and (@kind = '' or m.kind = @kind)`, ` order by m.id desc`, filters(r))
		return
	})
	return out, err
}

func (s *Service) SetMinimum(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		OrgID   int64 `json:"org_id"`
		PartID  int64 `json:"part_id"`
		Minimum int   `json:"minimum"`
	}](r)
	if err != nil {
		return nil, err
	}
	if in.Minimum < 0 || in.Minimum > MaxQuantity {
		return nil, core.Invalid("invalid", "minimum")
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	return nil, s.DB.As(ctx, a, "stock.manage", func(tx pgx.Tx) error {
		var before int
		if err := tx.QueryRow(ctx, `select minimum from stock where org_id = $1 and part_id = $2 and condition = 'new' for update`, in.OrgID, in.PartID).Scan(&before); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update stock set minimum = $3 where org_id = $1 and part_id = $2 and condition = 'new'`, in.OrgID, in.PartID, in.Minimum); err != nil {
			return err
		}
		return db.Audit(ctx, tx, a, "stock.minimum", fmt.Sprintf("org:%d part:%d", in.OrgID, in.PartID), before, in.Minimum)
	})
}

// activePart returns the kind of a part that can still be stocked.
func activePart(ctx context.Context, tx pgx.Tx, id int64) (kind string, err error) {
	err = tx.QueryRow(ctx, `select kind from parts where id = $1 and active`, id).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		err = core.Invalid("invalid", "part_id")
	}
	return
}

// Receive adds a delivery to stock.
func (s *Service) Receive(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		OrgID    int64  `json:"org_id"`
		PartID   int64  `json:"part_id"`
		Quantity int    `json:"quantity"`
		UnitCost *int64 `json:"unit_cost"`
		Supplier string `json:"supplier"`
		Note     string `json:"note"`
	}](r)
	if err != nil {
		return nil, err
	}
	if in.Quantity <= 0 || in.Quantity > MaxQuantity {
		return nil, core.Invalid("invalid", "quantity")
	}
	if in.UnitCost != nil && *in.UnitCost < 0 {
		return nil, core.Invalid("invalid", "unit_cost")
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	return nil, s.DB.As(ctx, a, "stock.manage", func(tx pgx.Tx) error {
		currency, err := place(ctx, tx, in.OrgID)
		if err != nil {
			return err
		}
		if _, err := activePart(ctx, tx, in.PartID); err != nil {
			return err
		}
		if in.UnitCost == nil {
			currency = nil
		} else if currency == nil {
			return core.Conflict("no_currency")
		}
		return Apply(ctx, tx, a, Move{OrgID: in.OrgID, PartID: in.PartID, Kind: "receive", Quantity: in.Quantity, UnitCost: in.UnitCost, Currency: currency, Supplier: strings.TrimSpace(in.Supplier), Note: strings.TrimSpace(in.Note)})
	})
}

// Issue hands consumables to a team. Parts leave stock only through an order.
func (s *Service) Issue(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		OrgID    int64  `json:"org_id"`
		PartID   int64  `json:"part_id"`
		Quantity int    `json:"quantity"`
		Note     string `json:"note"` // who takes them and what for
	}](r)
	if err != nil {
		return nil, err
	}
	if in.Quantity <= 0 || in.Quantity > MaxQuantity {
		return nil, core.Invalid("invalid", "quantity")
	}
	if in.Note = strings.TrimSpace(in.Note); in.Note == "" {
		return nil, core.Invalid("required", "note")
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	return nil, s.DB.As(ctx, a, "stock.manage", func(tx pgx.Tx) error {
		if _, err := place(ctx, tx, in.OrgID); err != nil {
			return err
		}
		kind, err := activePart(ctx, tx, in.PartID)
		if err != nil {
			return err
		}
		if kind != "consumable" {
			return core.Conflict("not_consumable")
		}
		return Apply(ctx, tx, a, Move{OrgID: in.OrgID, PartID: in.PartID, Kind: "issue", Quantity: -in.Quantity, Note: in.Note})
	})
}

type CountLine struct {
	PartID    int64  `json:"part_id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	Condition string `json:"condition"`
	Recorded  int    `json:"recorded"`
	Counted   int    `json:"counted"`
}

type Count struct {
	ID        int64       `json:"id"`
	Number    string      `json:"number"`
	OrgName   string      `json:"org_name"`
	Status    string      `json:"status"`
	Note      string      `json:"note"`
	CreatedBy string      `json:"created_by"`
	CreatedAt time.Time   `json:"created_at"`
	Reviewer  *string     `json:"reviewer"`
	Mine      bool        `json:"mine"`
	Lines     []CountLine `json:"lines"`
}

func (s *Service) Counts(r *http.Request) (any, error) {
	ctx := r.Context()
	var out core.Page[Count]
	err := s.DB.As(ctx, core.ActorFrom(ctx), "stock.read", func(tx pgx.Tx) (err error) {
		out, err = page[Count](ctx, tx, r, `select c.id, c.number, u.name, c.status, c.note, w.name, c.created_at, v.name, c.created_by = app_user(),
			(select jsonb_agg(jsonb_build_object('part_id', p.id, 'code', p.code, 'name', p.name, 'name_en', p.name_en, 'condition', l.condition, 'recorded', l.recorded, 'counted', l.counted) order by p.code, l.condition) from stock_count_lines l join parts p on p.id = l.part_id where l.count_id = c.id)`,
			`from stock_counts c join org_units u on u.id = c.org_id join users w on w.id = c.created_by left join users v on v.id = c.reviewed_by where `+inOrg, ` order by c.id desc`, filters(r))
		return
	})
	return out, err
}

// CreateCount sends counted quantities for review. Stock stays as it is until then.
func (s *Service) CreateCount(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		OrgID int64 `json:"org_id"`
		Lines []struct {
			PartID    int64  `json:"part_id"`
			Condition string `json:"condition"`
			Counted   int    `json:"counted"`
		} `json:"lines"`
	}](r)
	if err != nil {
		return nil, err
	}
	if len(in.Lines) == 0 {
		return nil, core.Invalid("required", "counted")
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	var out struct {
		ID     int64  `json:"id"`
		Number string `json:"number"`
	}
	err = s.DB.As(ctx, a, "stock.manage", func(tx pgx.Tx) error {
		if _, err := place(ctx, tx, in.OrgID); err != nil {
			return err
		}
		n, err := db.Next(ctx, tx, "stock-count")
		if err != nil {
			return err
		}
		out.Number = fmt.Sprintf("K-%06d", n)
		err = tx.QueryRow(ctx, `insert into stock_counts (number, org_id, created_by) values ($1,$2,$3) on conflict (org_id) where status = 'review' do nothing returning id`, out.Number, in.OrgID, a.UserID).Scan(&out.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Conflict("count_waiting")
		}
		if err != nil {
			return err
		}
		for _, l := range in.Lines {
			if l.Counted < 0 || l.Counted > MaxQuantity {
				return core.Invalid("invalid", "counted")
			}
			if !KnownCondition(l.Condition) {
				return core.Invalid("invalid", "condition")
			}
			if _, err := activePart(ctx, tx, l.PartID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into stock_count_lines (count_id, part_id, recorded, counted, condition)
				values ($1, $2, coalesce((select quantity from stock where org_id = $3 and part_id = $2 and condition = $5), 0), $4, $5)`, out.ID, l.PartID, in.OrgID, l.Counted, l.Condition); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ReviewCount accepts or rejects a count. Accepting applies each difference, so
// parts used since the count was sent stay deducted.
func (s *Service) ReviewCount(r *http.Request) (any, error) {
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
		var status string
		if err := tx.QueryRow(ctx, `select org_id, created_by, status from stock_counts where id = $1 for update`, id).Scan(&orgID, &author, &status); err != nil {
			return err
		}
		if status != "review" {
			return core.Conflict("stale")
		}
		if author == a.UserID {
			return core.Conflict("own_count")
		}
		if _, err := tx.Exec(ctx, `update stock_counts set status = $2, note = $3, reviewed_by = $4, reviewed_at = now() where id = $1`, id, in.Status, in.Note, a.UserID); err != nil {
			return err
		}
		if in.Status == "rejected" {
			return nil
		}
		rows, err := tx.Query(ctx, `select part_id, condition, counted - recorded from stock_count_lines where count_id = $1 and counted <> recorded order by part_id, condition`, id)
		if err != nil {
			return err
		}
		type diff struct {
			Part      int64
			Condition string
			Quantity  int
		}
		diffs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[diff])
		if err != nil {
			return err
		}
		for _, d := range diffs {
			if err := Apply(ctx, tx, a, Move{OrgID: orgID, PartID: d.Part, Condition: d.Condition, Kind: "count", Quantity: d.Quantity, CountID: &id}); err != nil {
				return err
			}
		}
		return nil
	})
}
