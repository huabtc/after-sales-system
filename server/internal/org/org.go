// Package org manages the organization tree, which has no depth limit.
package org

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/core"
	"aftersales/internal/db"
)

type Service struct{ DB *db.DB }

type Unit struct {
	ID       int64   `json:"id"`
	ParentID *int64  `json:"parent_id"`
	Path     []int64 `json:"path"`
	Kind     string  `json:"kind"`
	Name     string  `json:"name"`
	NameEn   string  `json:"name_en"`
	Country  *string `json:"country"`
	Timezone *string `json:"timezone"`
	Active   bool    `json:"active"`
}

const columns = `id, parent_id, path, kind, name, name_en, country, timezone, active`

// treeLock serializes changes to the tree, so two moves cannot form a loop.
const treeLock = 7261002

var kinds = []string{"hq", "region", "country", "center", "warehouse", "team", "partner"}
var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

// List returns the units below the caller's organizations. With ?for=, only
// those where the caller holds that permission.
func (s *Service) List(r *http.Request) (any, error) {
	a := core.ActorFrom(r.Context())
	if a.MakerID != nil {
		return nil, core.Forbidden
	}
	roots := []int64{}
	if p := r.URL.Query().Get("for"); p != "" {
		roots, _ = a.Roots(p)
	} else {
		for _, g := range a.Grants {
			roots = append(roots, *g.OrgID)
		}
	}
	rows, err := s.DB.Pool.Query(r.Context(), `select `+columns+` from org_units where path && $1::bigint[] order by cardinality(path), name`, roots)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Unit])
}

type input struct {
	ParentID int64   `json:"parent_id"`
	Kind     string  `json:"kind"`
	Name     string  `json:"name"`
	NameEn   string  `json:"name_en"`
	Country  *string `json:"country"`
	Timezone *string `json:"timezone"`
	Active   bool    `json:"active"`
}

func (in *input) check() error {
	in.Name, in.NameEn = strings.TrimSpace(in.Name), strings.TrimSpace(in.NameEn)
	if in.Name == "" {
		return core.Invalid("required", "name")
	}
	if !slices.Contains(kinds, in.Kind) {
		return core.Invalid("invalid", "kind")
	}
	if in.Country != nil && *in.Country == "" {
		in.Country = nil
	}
	if in.Country != nil && !countryCode.MatchString(*in.Country) {
		return core.Invalid("invalid", "country")
	}
	if in.Timezone != nil && *in.Timezone == "" {
		in.Timezone = nil
	}
	if in.Timezone != nil {
		if _, err := time.LoadLocation(*in.Timezone); err != nil || *in.Timezone == "Local" {
			return core.Invalid("invalid", "timezone")
		}
	}
	return nil
}

// change runs fn with the tree locked, for callers holding org.manage somewhere.
func (s *Service) change(ctx context.Context, fn func(pgx.Tx, *core.Actor) error) error {
	a := core.ActorFrom(ctx)
	return s.DB.As(ctx, a, "org.manage", func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock($1)`, treeLock); err != nil {
			return err
		}
		return fn(tx, a)
	})
}

// managed loads a unit the actor may manage. Others look as if they do not exist.
func managed(ctx context.Context, tx pgx.Tx, a *core.Actor, id int64) (*Unit, error) {
	rows, err := tx.Query(ctx, `select `+columns+` from org_units where id = $1`, id)
	if err != nil {
		return nil, err
	}
	u, err := pgx.CollectExactlyOneRow(rows, pgx.RowToAddrOfStructByPos[Unit])
	if err != nil {
		return nil, err
	}
	if !a.Covers(u.Path, "org.manage") {
		return nil, core.NotFound
	}
	return u, nil
}

func target(id int64) string { return fmt.Sprintf("org:%d", id) }

func (s *Service) Create(r *http.Request) (any, error) {
	in, err := core.Body[input](r)
	if err != nil {
		return nil, err
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	ctx := r.Context()
	var out *Unit
	err = s.change(ctx, func(tx pgx.Tx, a *core.Actor) error {
		parent, err := managed(ctx, tx, a, in.ParentID)
		if err != nil {
			return err
		}
		if !parent.Active {
			return core.Conflict("parent_inactive")
		}
		var id int64
		err = tx.QueryRow(ctx, `insert into org_units (parent_id, kind, name, name_en, country, timezone) values ($1,$2,$3,$4,$5,$6) returning id`,
			parent.ID, in.Kind, in.Name, in.NameEn, in.Country, in.Timezone).Scan(&id)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `update org_units set path = $2::bigint[] || id where id = $1 returning `+columns, id, parent.Path)
		if err != nil {
			return err
		}
		if out, err = pgx.CollectExactlyOneRow(rows, pgx.RowToAddrOfStructByPos[Unit]); err != nil {
			return err
		}
		return db.Audit(ctx, tx, a, "org.create", target(id), nil, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) Update(r *http.Request) (any, error) {
	id, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	in, err := core.Body[input](r)
	if err != nil {
		return nil, err
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	ctx := r.Context()
	return nil, s.change(ctx, func(tx pgx.Tx, a *core.Actor) error {
		u, err := managed(ctx, tx, a, id)
		if err != nil {
			return err
		}
		if u.Active != in.Active {
			if err := checkActive(ctx, tx, u, in.Active); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `update org_units set kind=$2, name=$3, name_en=$4, country=$5, timezone=$6, active=$7 where id=$1`,
			id, in.Kind, in.Name, in.NameEn, in.Country, in.Timezone, in.Active)
		if err != nil {
			return err
		}
		return db.Audit(ctx, tx, a, "org.update", target(id), u, in)
	})
}

func checkActive(ctx context.Context, tx pgx.Tx, u *Unit, activate bool) error {
	if u.ParentID == nil {
		return core.Conflict("root_fixed")
	}
	var parentActive, children, open, stock bool
	err := tx.QueryRow(ctx, `select (select active from org_units where id = $2),
		exists (select 1 from org_units where parent_id = $1 and active),
		exists (select 1 from work_orders where org_id = $1 and closed_at is null),
		exists (select 1 from stock where org_id = $1 and quantity > 0)`, u.ID, *u.ParentID).Scan(&parentActive, &children, &open, &stock)
	switch {
	case err != nil:
		return err
	case activate && !parentActive:
		return core.Conflict("parent_inactive")
	case !activate && children:
		return core.Conflict("has_active_children")
	case !activate && open:
		return core.Conflict("has_open_orders")
	case !activate && stock:
		return core.Conflict("has_stock")
	}
	return nil
}

// Move hangs a unit, with everything below it, under another parent. Orders keep
// the tree they were opened under in org_path.
func (s *Service) Move(r *http.Request) (any, error) {
	id, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	in, err := core.Body[struct {
		ParentID int64 `json:"parent_id"`
	}](r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	return nil, s.change(ctx, func(tx pgx.Tx, a *core.Actor) error {
		u, err := managed(ctx, tx, a, id)
		if err != nil {
			return err
		}
		if u.ParentID == nil {
			return core.Conflict("root_fixed")
		}
		// Moving also takes the unit away from its present parent.
		if _, err := managed(ctx, tx, a, *u.ParentID); err != nil {
			return core.Forbidden
		}
		parent, err := managed(ctx, tx, a, in.ParentID)
		if err != nil {
			return err
		}
		if slices.Contains(parent.Path, id) {
			return core.Conflict("move_into_self")
		}
		if u.Active && !parent.Active {
			return core.Conflict("parent_inactive")
		}
		if _, err := tx.Exec(ctx, `update org_units set parent_id = $2 where id = $1`, id, parent.ID); err != nil {
			return err
		}
		// Replace the part of each path above the moved unit.
		if _, err := tx.Exec(ctx, `update org_units set path = $2::bigint[] || path[$3:] where path @> array[$1::bigint]`, id, parent.Path, len(u.Path)); err != nil {
			return err
		}
		return db.Audit(ctx, tx, a, "org.move", target(id), map[string]any{"parent_id": u.ParentID}, map[string]any{"parent_id": parent.ID})
	})
}
