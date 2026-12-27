package orders

import (
	"context"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/core"
	"aftersales/internal/stock"
)

// Part is a part used on an order and where it came from.
type Part struct {
	OrderID   int64  `json:"order_id"`
	PartID    int64  `json:"part_id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	Unit      string `json:"unit"`
	OrgID     int64  `json:"org_id"`
	OrgName   string `json:"org_name"`
	Condition string `json:"condition"`
	Quantity  int    `json:"quantity"`
	Kind      string `json:"kind"`
}

const usedParts = `select m.order_id, p.id as part_id, p.code, p.name, p.name_en, p.unit, m.org_id, s.name as org_name, m.condition, -sum(m.quantity)::int as quantity, p.kind
	from stock_moves m join parts p on p.id = m.part_id join org_units s on s.id = m.org_id
	where m.order_id is not null group by m.order_id, p.id, m.org_id, s.name, m.condition having sum(m.quantity) <> 0`

func partsOf(ctx context.Context, tx pgx.Tx, orderID int64) ([]Part, error) {
	rows, err := tx.Query(ctx, `select * from (`+usedParts+`) u where order_id = $1 order by code, org_name, condition`, orderID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Part])
}

// near limits stock to the order's center and the warehouses below it.
const near = `s.org_id in (select id from org_units where path @> array[$1::bigint] and active)`

// Available searches the parts in stock near the order, those that fit the product first.
func (s *Service) Available(r *http.Request) (any, error) {
	id, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	type found struct {
		PartID    int64  `json:"part_id"`
		Code      string `json:"code"`
		Name      string `json:"name"`
		NameEn    string `json:"name_en"`
		Unit      string `json:"unit"`
		OrgID     int64  `json:"org_id"`
		OrgName   string `json:"org_name"`
		Condition string `json:"condition"`
		Quantity  int    `json:"quantity"`
		Fits      bool   `json:"fits"`
	}
	out := []found{}
	ctx := r.Context()
	err = s.DB.As(ctx, core.ActorFrom(ctx), "order.repair", func(tx pgx.Tx) error {
		o, err := get(ctx, tx, id)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `select p.id, p.code, p.name, p.name_en, p.unit, u.id, u.name, s.condition, s.quantity,
			(p.kind = 'consumable' or exists (select 1 from part_products f where f.part_id = p.id and f.product_id = $2)) as fits
			from stock s join parts p on p.id = s.part_id join org_units u on u.id = s.org_id
			where s.quantity > 0 and p.active and `+near+` and (strpos(lower(p.code), lower($3)) > 0 or strpos(lower(p.name), lower($3)) > 0 or strpos(lower(p.name_en), lower($3)) > 0)
			order by fits desc, p.kind desc, p.code, u.name, s.condition limit 20`, o.OrgID, o.ProductID, strings.TrimSpace(r.URL.Query().Get("q")))
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[found])
		return err
	})
	return out, err
}

// UsePart takes parts from stock for the order, or with a negative quantity
// puts unused ones back where they came from.
func (s *Service) UsePart(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		Version   int    `json:"version"`
		PartID    int64  `json:"part_id"`
		OrgID     int64  `json:"org_id"`
		Condition string `json:"condition"`
		Quantity  int    `json:"quantity"`
	}](r)
	if err != nil {
		return nil, err
	}
	if in.Quantity == 0 || in.Quantity > stock.MaxQuantity || in.Quantity < -stock.MaxQuantity {
		return nil, core.Invalid("invalid", "quantity")
	}
	if !stock.KnownCondition(in.Condition) {
		return nil, core.Invalid("invalid", "condition")
	}
	return nil, s.change(r, in.Version, func(o *Order) (string, error) {
		if o.Status != "repair" {
			return "", core.Conflict("not_allowed_now")
		}
		return "order.repair", nil
	}, func(ctx context.Context, tx pgx.Tx, a *core.Actor, o *Order) error {
		m := stock.Move{OrgID: in.OrgID, PartID: in.PartID, Condition: in.Condition, Kind: "use", Quantity: -in.Quantity, OrderID: &o.ID}
		if in.Quantity > 0 {
			var ok bool
			if err := tx.QueryRow(ctx, `select exists (select 1 from stock s join parts p on p.id = s.part_id where `+near+` and s.org_id = $2 and p.id = $3 and p.active)`, o.OrgID, in.OrgID, in.PartID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return core.Invalid("invalid", "part_id")
			}
		} else {
			m.Kind = "unuse"
			used, err := partsOf(ctx, tx, o.ID)
			if err != nil {
				return err
			}
			taken, left := 0, in.Quantity // left: how many stay on the order from anywhere
			for _, p := range used {
				if p.PartID == in.PartID {
					left += p.Quantity
				}
				if p.PartID == in.PartID && p.OrgID == in.OrgID && p.Condition == in.Condition {
					taken = p.Quantity
				}
			}
			if -in.Quantity > taken {
				return core.Invalid("more_than_used", "quantity")
			}
			old, err := oldOf(ctx, tx, o.ID)
			if err != nil {
				return err
			}
			for _, x := range old {
				if x.PartID == in.PartID {
					left -= x.Quantity
				}
			}
			if left < 0 {
				return core.Conflict("old_part_first") // its old part would be left without a replacement
			}
		}
		if err := stock.Apply(ctx, tx, a, m); err != nil {
			return err
		}
		return bump(ctx, tx, o.ID)
	})
}
