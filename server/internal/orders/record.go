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

	"aftersales/internal/core"
	"aftersales/internal/db"
)

// Record is what was wrong and what was done. Together with the photos it is
// the data kept for fault analysis later on.
type Record struct {
	MachineCode string    `json:"machine_code"`
	FaultCodeID *int64    `json:"fault_code_id"`
	Checks      string    `json:"checks"`
	Cause       string    `json:"cause"`
	Action      string    `json:"action"`
	Minutes     *int      `json:"minutes"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func getRecord(ctx context.Context, tx pgx.Tx, id int64) (*Record, error) {
	rows, err := tx.Query(ctx, `select machine_code, fault_code_id, checks, cause, action, minutes, updated_at from repair_records where order_id = $1`, id)
	if err != nil {
		return nil, err
	}
	rec, err := pgx.CollectExactlyOneRow(rows, pgx.RowToAddrOfStructByPos[Record])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return rec, err
}

// recordGap names what is still missing before inspection, or returns "".
func recordGap(ctx context.Context, tx pgx.Tx, a *core.Actor, id int64) (string, error) {
	if err := db.Scope(ctx, tx, a, "order.read"); err != nil {
		return "", err
	}
	var record, before, after, old bool
	err := tx.QueryRow(ctx, `select
		exists (select 1 from repair_records where order_id = $1 and fault_code_id is not null and cause <> '' and action <> ''),
		exists (select 1 from photos where order_id = $1 and stage = 'before'),
		exists (select 1 from photos where order_id = $1 and stage = 'after'),
		not exists (select 1 from (`+usedParts+`) u where u.order_id = $1 and u.kind = 'part' group by u.part_id
			having sum(u.quantity) > coalesce((select sum(quantity) from old_parts where order_id = $1 and part_id = u.part_id and status <> 'void'), 0))`, id).Scan(&record, &before, &after, &old)
	switch {
	case err != nil:
		return "", err
	case !record:
		return "needs_record", nil
	case !before:
		return "needs_before_photo", nil
	case !after:
		return "needs_after_photo", nil
	case !old:
		return "needs_old_parts", nil
	}
	return "", nil
}

func (s *Service) SaveRecord(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		Version     int    `json:"version"`
		MachineCode string `json:"machine_code"`
		FaultCodeID *int64 `json:"fault_code_id"`
		Checks      string `json:"checks"`
		Cause       string `json:"cause"`
		Action      string `json:"action"`
		Minutes     *int   `json:"minutes"`
	}](r)
	if err != nil {
		return nil, err
	}
	for _, p := range []*string{&in.MachineCode, &in.Checks, &in.Cause, &in.Action} {
		*p = strings.TrimSpace(*p)
	}
	if in.Minutes != nil && (*in.Minutes <= 0 || *in.Minutes > 100_000) {
		return nil, core.Invalid("invalid", "minutes")
	}
	return nil, s.change(r, in.Version, func(o *Order) (string, error) {
		if !canRecord(o) {
			return "", core.Conflict("not_allowed_now")
		}
		return "order.repair", nil
	}, func(ctx context.Context, tx pgx.Tx, a *core.Actor, o *Order) error {
		if in.FaultCodeID != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `select exists (select 1 from fault_codes where id = $1 and product_id = $2)`, *in.FaultCodeID, o.ProductID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return core.Invalid("invalid", "fault_code_id")
			}
		}
		_, err := tx.Exec(ctx, `insert into repair_records (order_id, product_id, machine_code, fault_code_id, checks, cause, action, minutes, updated_by)
			values ($1,$2,$3,$4,$5,$6,$7,$8,$9) on conflict (order_id) do update set machine_code = excluded.machine_code, fault_code_id = excluded.fault_code_id,
			checks = excluded.checks, cause = excluded.cause, action = excluded.action, minutes = excluded.minutes, updated_by = excluded.updated_by, updated_at = now()`,
			o.ID, o.ProductID, in.MachineCode, in.FaultCodeID, in.Checks, in.Cause, in.Action, in.Minutes, a.UserID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `insert into repair_record_versions (order_id, user_id, data) values ($1,$2,$3)`, o.ID, a.UserID, in); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `update work_orders set version = version + 1 where id = $1`, o.ID)
		return err
	})
}

// Case is a finished repair, without the customer.
type Case struct {
	OrderID     int64      `json:"order_id"`
	Number      string     `json:"number"`
	ProductID   int64      `json:"product_id"`
	Status      string     `json:"status"`
	Note        string     `json:"note"`
	Fault       string     `json:"fault"`
	MachineCode string     `json:"machine_code"`
	FaultCodeID *int64     `json:"fault_code_id"`
	Checks      string     `json:"checks"`
	Cause       string     `json:"cause"`
	Action      string     `json:"action"`
	Minutes     *int       `json:"minutes"`
	ClosedAt    *time.Time `json:"closed_at"`
	Parts       []Part     `json:"parts"`
	Photos      []Photo    `json:"photos"`
}

var caseStatuses = []string{"review", "approved", "excluded"}

func (s *Service) Cases(r *http.Request) (any, error) {
	ctx, a, q := r.Context(), core.ActorFrom(r.Context()), r.URL.Query()
	status := q.Get("status")
	if status != "" && !slices.Contains(caseStatuses, status) {
		return nil, core.Invalid("invalid", "status")
	}
	out := core.Page[Case]{Items: []Case{}}
	const from = ` from repair_cases c join work_orders o on o.id = c.order_id join repair_records rr on rr.order_id = o.id
		where ($1 = '' or c.status = $1) and ($2 = '' or o.product_id::text = $2)`
	err := s.DB.As(ctx, a, "order.read", func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `select count(*)`+from, status, q.Get("product_id")).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `select o.id, o.number, o.product_id, c.status, c.note, o.fault, rr.machine_code, rr.fault_code_id, rr.checks, rr.cause, rr.action, rr.minutes, o.closed_at,
			coalesce((select jsonb_agg(to_jsonb(u)) from (`+usedParts+`) u where u.order_id = o.id), '[]'),
			coalesce((select jsonb_agg(jsonb_build_object('id', p.id, 'stage', p.stage, 'caption', p.caption, 'uploaded_at', p.uploaded_at) order by p.id) from photos p where p.order_id = o.id), '[]')`+
			from+fmt.Sprintf(` order by o.closed_at desc, o.id desc limit %d offset %d`, core.PageSize, core.Offset(r)), status, q.Get("product_id"))
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Case])
		return err
	})
	if a.MakerID != nil {
		for i := range out.Items {
			out.Items[i].Note = ""
		}
	}
	return out, err
}

// ReviewCase decides whether a case may be used to train AI later.
func (s *Service) ReviewCase(r *http.Request) (any, error) {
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
	if in.Note = strings.TrimSpace(in.Note); !slices.Contains(caseStatuses, in.Status) {
		return nil, core.Invalid("invalid", "status")
	}
	if in.Status == "excluded" && in.Note == "" {
		return nil, core.Invalid("required", "note")
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	return nil, s.DB.As(ctx, a, "case.review", func(tx pgx.Tx) error {
		var before string
		if err := tx.QueryRow(ctx, `select status from repair_cases where order_id = $1 for update`, id).Scan(&before); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update repair_cases set status = $2, note = $3, reviewed_by = $4, reviewed_at = now() where order_id = $1`, id, in.Status, in.Note, a.UserID); err != nil {
			return err
		}
		return db.Audit(ctx, tx, a, "case.review", fmt.Sprintf("order:%d", id), before, in)
	})
}
