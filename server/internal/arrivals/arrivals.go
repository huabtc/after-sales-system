// Package arrivals connects a new forecast to a parcel that arrived before it.
package arrivals

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/core"
	"aftersales/internal/db"
	"aftersales/internal/tracking"
)

// Lock serializes work on one parcel. Makers cannot lock its row, because they
// may not change it.
func Lock(ctx context.Context, tx pgx.Tx, parcelID int64) error {
	_, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('parcel:' || $1::bigint, 0))`, parcelID)
	return err
}

// Forecast is a return, or a mail-in order without one, and the parcel it is expected in.
type Forecast struct {
	ReturnID, OrderID *int64
	OrgID, MakerID    int64
	Tracking          string
}

// Link looks for an unclaimed parcel with the tracking number of a new forecast.
// Staff entries are linked at once. Every maker can see the numbers of unclaimed
// parcels, so an entry by a maker only becomes a claim for staff to decide.
func Link(ctx context.Context, tx pgx.Tx, a *core.Actor, f Forecast) error {
	key := tracking.Key(f.Tracking)
	if key == "" {
		return nil
	}
	var id int64
	find := func() error {
		return tx.QueryRow(ctx, `select id from parcels where org_id = $1 and status = 'unclaimed' and track_key(tracking) = $2`, f.OrgID, key).Scan(&id)
	}
	err := find()
	if err == nil {
		if err = Lock(ctx, tx, id); err == nil {
			err = find() // it may have been taken while we waited
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if a.MakerID != nil {
		_, err = tx.Exec(ctx, `insert into parcel_claims (parcel_id, org_id, maker_id, return_id, created_by) values ($1,$2,$3,$4,$5) on conflict (parcel_id, maker_id) where status = 'pending' do nothing`,
			id, f.OrgID, f.MakerID, f.ReturnID, a.UserID)
		return err
	}
	return Attach(ctx, tx, a, id, f)
}

// Attach puts a forecast into an unclaimed parcel, which then waits to be opened.
func Attach(ctx context.Context, tx pgx.Tx, a *core.Actor, parcelID int64, f Forecast) error {
	if _, err := tx.Exec(ctx, `insert into parcel_items (parcel_id, org_id, maker_id, return_id, order_id) values ($1,$2,$3,$4,$5)`,
		parcelID, f.OrgID, f.MakerID, f.ReturnID, f.OrderID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update parcels set status = 'waiting', version = version + 1 where id = $1`, parcelID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update parcel_claims set status = 'rejected', decided_by = $2, decided_at = now() where parcel_id = $1 and status = 'pending'`, parcelID, a.UserID); err != nil {
		return err
	}
	return db.Audit(ctx, tx, a, "parcel.link", fmt.Sprintf("parcel:%d", parcelID), nil, map[string]any{"return_id": f.ReturnID, "order_id": f.OrderID})
}
