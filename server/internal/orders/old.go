package orders

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/core"
	"aftersales/internal/db"
	"aftersales/internal/stock"
)

// Old is a part taken out of the machine. Every part put in needs one, or a
// reason why there is none, before the order goes to inspection.
type Old struct {
	ID       int64  `json:"id"`
	Number   string `json:"number"`
	PartID   int64  `json:"part_id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	Quantity int    `json:"quantity"`
	Status   string `json:"status"`
	Note     string `json:"note"`
}

func oldOf(ctx context.Context, tx pgx.Tx, orderID int64) ([]Old, error) {
	rows, err := tx.Query(ctx, `select o.id, o.number, p.id, p.code, p.name, p.name_en, o.quantity, o.status, o.note
		from old_parts o join parts p on p.id = o.part_id where o.order_id = $1 and o.status <> 'void' order by o.id`, orderID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Old])
}

func inRepair(o *Order) (string, error) {
	if o.Status != "repair" {
		return "", core.Conflict("not_allowed_now")
	}
	return "order.repair", nil
}

// AddOld registers removed parts: handed to the center (judge), kept by the
// customer, or absent.
func (s *Service) AddOld(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		Version  int    `json:"version"`
		PartID   int64  `json:"part_id"`
		Quantity int    `json:"quantity"`
		Status   string `json:"status"`
		Note     string `json:"note"`
	}](r)
	if err != nil {
		return nil, err
	}
	in.Note = strings.TrimSpace(in.Note)
	switch {
	case in.Quantity <= 0 || in.Quantity > stock.MaxQuantity:
		return nil, core.Invalid("invalid", "quantity")
	case !slices.Contains([]string{"judge", "customer", "absent"}, in.Status):
		return nil, core.Invalid("invalid", "status")
	case in.Status == "absent" && in.Note == "":
		return nil, core.Invalid("required", "note")
	}
	return nil, s.change(r, in.Version, inRepair, func(ctx context.Context, tx pgx.Tx, a *core.Actor, o *Order) error {
		used, err := partsOf(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		old, err := oldOf(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		open := 0
		for _, p := range used {
			if p.PartID == in.PartID {
				open += p.Quantity
			}
		}
		for _, x := range old {
			if x.PartID == in.PartID {
				open -= x.Quantity
			}
		}
		if in.Quantity > open {
			return core.Invalid("more_than_used", "quantity")
		}
		n, err := db.Next(ctx, tx, "old-part")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `insert into old_parts (number, org_id, order_id, part_id, quantity, status, note, created_by) values ($1,$2,$3,$4,$5,$6,$7,$8)`,
			fmt.Sprintf("J-%06d", n), o.OrgID, o.ID, in.PartID, in.Quantity, in.Status, in.Note, a.UserID); err != nil {
			return err
		}
		return bump(ctx, tx, o.ID)
	})
}

// VoidOld takes back a registration made by mistake, as long as nobody has
// decided what happens to the part.
func (s *Service) VoidOld(r *http.Request) (any, error) {
	oldID, err := core.PathID(r, "old")
	if err != nil {
		return nil, err
	}
	in, err := core.Body[struct {
		Version int `json:"version"`
	}](r)
	if err != nil {
		return nil, err
	}
	return nil, s.change(r, in.Version, inRepair, func(ctx context.Context, tx pgx.Tx, a *core.Actor, o *Order) error {
		tag, err := tx.Exec(ctx, `update old_parts set status = 'void', updated_at = now() where id = $1 and order_id = $2 and status in ('judge','customer','absent')`, oldID, o.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return core.Conflict("not_allowed_now")
		}
		if err := db.Audit(ctx, tx, a, "old_part.void", fmt.Sprintf("old_part:%d", oldID), nil, nil); err != nil {
			return err
		}
		return bump(ctx, tx, o.ID)
	})
}

func bump(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, `update work_orders set version = version + 1 where id = $1`, id)
	return err
}
