package parcels

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/core"
	"aftersales/internal/db"
	"aftersales/internal/tracking"
)

type station struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	OrgID  int64  `json:"org_id"`
	Org    string `json:"org"`
	OrgEn  string `json:"org_en"`
	Person string `json:"person"` // answers for what is received here
}

type stationKey struct{}

// What a station may do, at most: it also needs the person behind it to hold the permission.
var stationPermissions = []string{"return.read", "return.receive", "order.receive"}

// Require lets a scanning station in by its token. It acts for the person who
// answers for it, at its own center only.
func (s *Service) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st, a, err := s.signIn(r)
		if err != nil {
			core.WriteError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(core.WithActor(r.Context(), a), stationKey{}, st)))
	})
}

func (s *Service) signIn(r *http.Request) (*station, *core.Actor, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return nil, nil, core.Unauthorized
	}
	sum := sha256.Sum256([]byte(token))
	st, a := &station{}, &core.Actor{}
	var held []string
	err := s.DB.Pool.QueryRow(r.Context(), `update stations t set last_seen = now() from org_units o, users u
		where t.token_hash = $1 and t.active and o.id = t.org_id and u.id = t.user_id and u.active and u.maker_id is null
		returning t.id, t.name, o.id, o.name, o.name_en, u.id, u.login, u.name,
			array(select distinct p.permission from user_roles ur join role_permissions p on p.role_id = ur.role_id where ur.user_id = u.id and ur.org_id = any (o.path) and p.permission = any ($2))`,
		sum[:], stationPermissions).Scan(&st.ID, &st.Name, &st.OrgID, &st.Org, &st.OrgEn, &a.UserID, &a.Login, &a.Name, &held)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, core.Unauthorized
	}
	if err != nil {
		return nil, nil, err
	}
	st.Person = a.Name
	a.Grants = []core.Grant{{OrgID: &st.OrgID, Role: "station", Permissions: held}}
	return st, a, nil
}

func stationFrom(ctx context.Context) *station { return ctx.Value(stationKey{}).(*station) }

func (s *Service) Station(r *http.Request) (any, error) { return stationFrom(r.Context()), nil }

// Scanned tells the station what to do with the box in front of it.
type Scanned struct {
	// waiting: open and check. unclaimed: label it and put it aside. forward: send
	// it on. received, problem, closed: dealt with before. already: its return was
	// received without a scan. unsure: ask whether the code is a tracking number.
	// ignored: no tracking number in sight.
	State  string  `json:"state"`
	Code   string  `json:"code"`
	Number string  `json:"number"` // of the return or order, for already
	Print  bool    `json:"print"`  // the label is still to be printed
	Parcel *Parcel `json:"parcel"`
}

const forecasts = `with keys as (select $1::text[] as k),
	taken as (select return_id, order_id from parcel_items where resolution is distinct from 'wait')
	select x.id, null::bigint, x.org_id, x.maker_id from return_requests x left join work_orders o on o.id = x.order_id, keys
		where x.status in ('requested','approved','transit') and not exists (select 1 from taken t where t.return_id = x.id)
		and ((x.tracking <> '' and track_key(x.tracking) = any (k)) or (o.status = 'transit' and o.inbound_tracking <> '' and track_key(o.inbound_tracking) = any (k)))
	union all
	select null, o.id, o.org_id, o.maker_id from work_orders o, keys
		where o.mode = 'mail' and o.status = 'transit' and o.inbound_tracking <> '' and track_key(o.inbound_tracking) = any (k)
		and not exists (select 1 from return_requests x where x.order_id = o.id) and not exists (select 1 from taken t where t.order_id = o.id)`

type forecast struct {
	ReturnID, OrderID *int64
	OrgID, MakerID    int64
}

func find(ctx context.Context, tx pgx.Tx, number string) ([]forecast, error) {
	rows, err := tx.Query(ctx, forecasts, []string{tracking.Key(number)})
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[forecast])
}

// Scan takes every barcode in sight and finds the parcel or its forecast. Scanning
// a parcel again never creates a second record.
func (s *Service) Scan(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		Codes     []string `json:"codes"`
		Confirmed bool     `json:"confirmed"` // a person says this is the tracking number
	}](r)
	if err != nil {
		return nil, err
	}
	if len(in.Codes) > 50 {
		return nil, core.Invalid("invalid", "codes")
	}
	codes := tracking.ReadAll(in.Codes)
	if in.Confirmed && len(codes) == 0 && len(in.Codes) == 1 {
		if k := tracking.Key(in.Codes[0]); len(k) >= 6 && len(k) <= 40 {
			codes = []tracking.Code{{Number: k}}
		}
	}
	if len(codes) == 0 {
		return Scanned{State: "ignored"}, nil
	}
	ctx, a, st := r.Context(), core.ActorFrom(r.Context()), stationFrom(r.Context())
	if !a.Can("return.receive") {
		return nil, core.Forbidden
	}
	var out Scanned
	err = pgx.BeginFunc(ctx, s.DB.Pool, func(tx pgx.Tx) error {
		// One scan at a time per center, so the same box is never stored twice.
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('scan:' || $1::bigint, 0))`, st.OrgID); err != nil {
			return err
		}
		// Look in every center first, because boxes do go to the wrong one. Only the
		// name of the right center is told.
		type hit struct {
			code tracking.Code
			to   int64
		}
		var other *hit
		for _, c := range codes {
			all, err := find(ctx, tx, c.Number)
			if err != nil {
				return err
			}
			if len(all) > 0 && !slices.ContainsFunc(all, func(f forecast) bool { return f.OrgID == st.OrgID }) && other == nil {
				other = &hit{c, all[0].OrgID}
			}
		}
		if err := db.Scope(ctx, tx, a, "return.receive"); err != nil {
			return err
		}
		show := func(code string, id int64) error {
			p, err := one(ctx, tx, a, id)
			if err != nil {
				return err
			}
			out = Scanned{State: p.Status, Code: code, Parcel: p, Print: p.Status == "unclaimed" && !p.Printed}
			return nil
		}
		add := func(c tracking.Code, status string, number *string, forward *int64) (id int64, err error) {
			err = tx.QueryRow(ctx, `insert into parcels (number, org_id, tracking, carrier, status, forward_org_id, station_id) values ($1,$2,$3,$4,$5,$6,$7) returning id`,
				number, st.OrgID, c.Number, c.Carrier, status, forward, st.ID).Scan(&id)
			if err == nil {
				err = audit(ctx, tx, a, "scan", id, map[string]any{"station": st.ID, "tracking": c.Number, "status": status})
			}
			return
		}
		for _, c := range codes {
			// Carriers use numbers again after some months.
			var id int64
			err := tx.QueryRow(ctx, `select id from parcels where org_id = $1 and tracking = $2 and status not in ('void','forward')
				and (status in ('unclaimed','waiting','problem') or arrived_at > now() - interval '90 days') order by id desc limit 1`, st.OrgID, c.Number).Scan(&id)
			if err == nil {
				return show(c.Number, id)
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			list, err := find(ctx, tx, c.Number)
			if err != nil {
				return err
			}
			list = slices.DeleteFunc(list, func(f forecast) bool { return f.OrgID != st.OrgID })
			if len(list) == 0 {
				continue
			}
			if id, err = add(c, "waiting", nil, nil); err != nil {
				return err
			}
			for _, f := range list {
				if _, err := tx.Exec(ctx, `insert into parcel_items (parcel_id, org_id, maker_id, return_id, order_id) values ($1,$2,$3,$4,$5)`, id, st.OrgID, f.MakerID, f.ReturnID, f.OrderID); err != nil {
					return err
				}
			}
			return show(c.Number, id)
		}
		if other != nil {
			var id int64
			err := tx.QueryRow(ctx, `select id from parcels where org_id = $1 and tracking = $2 and status = 'forward' and forward_org_id = $3 order by id desc limit 1`, st.OrgID, other.code.Number, other.to).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				id, err = add(other.code, "forward", nil, &other.to)
			}
			if err != nil {
				return err
			}
			return show(other.code.Number, id)
		}
		for _, c := range codes {
			var number string
			err := tx.QueryRow(ctx, `select number from return_requests where org_id = $1 and tracking <> '' and track_key(tracking) = $2 and status in ('received','closed')
				union all select number from work_orders where org_id = $1 and inbound_tracking <> '' and track_key(inbound_tracking) = $2 and status not in ('transit','cancelled')
				limit 1`, st.OrgID, tracking.Key(c.Number)).Scan(&number)
			if err == nil {
				out = Scanned{State: "already", Code: c.Number, Number: number}
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		// Nobody announced it. A number in an unknown format could be any barcode on
		// the box, so a person confirms it before a label is printed.
		c := codes[0]
		if c.Carrier == "" && !in.Confirmed {
			out = Scanned{State: "unsure", Code: c.Number}
			return nil
		}
		n, err := db.Next(ctx, tx, "parcel")
		if err != nil {
			return err
		}
		number := fmt.Sprintf("EX-%06d", n)
		id, err := add(c, "unclaimed", &number, nil)
		if err != nil {
			return err
		}
		return show(c.Number, id)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Printed records that the label came out of the printer.
func (s *Service) Printed(r *http.Request) (any, error) {
	id, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	return nil, s.DB.As(ctx, core.ActorFrom(ctx), "return.receive", func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update parcels set label_printed_at = now() where id = $1 and number is not null`, id)
		if err == nil && tag.RowsAffected() == 0 {
			return core.NotFound
		}
		return err
	})
}

type stationRow struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	OrgName  string     `json:"org_name"`
	Person   string     `json:"person"`
	Active   bool       `json:"active"`
	LastSeen *time.Time `json:"last_seen"`
}

func (s *Service) Stations(r *http.Request) (any, error) {
	ctx := r.Context()
	out := []stationRow{}
	err := s.DB.As(ctx, core.ActorFrom(ctx), "user.manage", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select t.id, t.name, o.name, u.name, t.active, t.last_seen from stations t join org_units o on o.id = t.org_id join users u on u.id = t.user_id order by t.active desc, o.name, t.name`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[stationRow])
		return err
	})
	return out, err
}

// AddStation returns the token once; only its hash is stored.
func (s *Service) AddStation(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		OrgID int64  `json:"org_id"`
		Name  string `json:"name"`
		Login string `json:"login"` // of the person who answers for it
	}](r)
	if err != nil {
		return nil, err
	}
	if in.Name = strings.TrimSpace(in.Name); in.Name == "" {
		return nil, core.Invalid("required", "name")
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	out := struct {
		ID    int64  `json:"id"`
		Token string `json:"token"`
	}{Token: rand.Text()}
	sum := sha256.Sum256([]byte(out.Token))
	err = s.DB.As(ctx, a, "user.manage", func(tx pgx.Tx) error {
		var path []int64
		err := tx.QueryRow(ctx, `select path from org_units where id = $1 and kind = 'center' and active`, in.OrgID).Scan(&path)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!a.Covers(path, "user.manage") || !a.Covers(path, "return.receive"))) {
			return core.Invalid("invalid", "org_id")
		}
		if err != nil {
			return err
		}
		var userID int64
		err = tx.QueryRow(ctx, `select u.id from users u where u.login = lower(btrim($1)) and u.active and u.maker_id is null
			and exists (select 1 from user_roles ur join role_permissions p on p.role_id = ur.role_id where ur.user_id = u.id and ur.org_id = any ($2) and p.permission = 'return.receive')`, in.Login, path).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Invalid("cannot_receive", "login")
		}
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `insert into stations (org_id, name, user_id, token_hash) values ($1,$2,$3,$4) returning id`, in.OrgID, in.Name, userID, sum[:]).Scan(&out.ID); err != nil {
			return err
		}
		return db.Audit(ctx, tx, a, "station.create", fmt.Sprintf("station:%d", out.ID), nil, in)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// SetStation switches a station on or off. A lost device is switched off here.
func (s *Service) SetStation(r *http.Request) (any, error) {
	id, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	in, err := core.Body[struct {
		Active bool `json:"active"`
	}](r)
	if err != nil {
		return nil, err
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	return nil, s.DB.As(ctx, a, "user.manage", func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update stations set active = $2 where id = $1`, id, in.Active)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return core.NotFound
		}
		return db.Audit(ctx, tx, a, "station.update", fmt.Sprintf("station:%d", id), nil, in)
	})
}
