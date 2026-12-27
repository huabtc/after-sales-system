// Package users manages staff and maker accounts and the roles they hold.
package users

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/auth"
	"aftersales/internal/core"
	"aftersales/internal/db"
)

type Service struct{ DB *db.DB }

type Role struct {
	ID          int64    `json:"id"`
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	NameEn      string   `json:"name_en"`
	Kind        string   `json:"kind"`
	Permissions []string `json:"permissions"`
}

func canManage(a *core.Actor) bool { return a.Can("user.manage") || a.Can("maker.manage") }

func (s *Service) Roles(r *http.Request) (any, error) {
	if !canManage(core.ActorFrom(r.Context())) {
		return nil, core.Forbidden
	}
	rows, err := s.DB.Pool.Query(r.Context(), `select r.id, r.code, r.name, r.name_en, r.kind, array_agg(p.permission order by p.permission)
		from roles r join role_permissions p on p.role_id = r.id group by r.id order by r.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Role])
}

type Assignment struct {
	RoleID int64  `json:"role_id"`
	OrgID  *int64 `json:"org_id"`
}

type User struct {
	ID          int64        `json:"id"`
	Login       string       `json:"login"`
	Name        string       `json:"name"`
	MakerID     *int64       `json:"maker_id"`
	Active      bool         `json:"active"`
	TwoStep     bool         `json:"two_step"`
	Assignments []Assignment `json:"assignments"`
}

const selectUser = `select u.id, u.login, u.name, u.maker_id, u.active, u.totp_secret is not null,
	coalesce((select jsonb_agg(jsonb_build_object('role_id', role_id, 'org_id', org_id) order by role_id, org_id) from user_roles where user_id = u.id), '[]')
	from users u `

func (s *Service) List(r *http.Request) (any, error) {
	a := core.ActorFrom(r.Context())
	if !canManage(a) {
		return nil, core.Forbidden
	}
	roots, _ := a.Roots("user.manage")
	rows, err := s.DB.Pool.Query(r.Context(), selectUser+`where (u.maker_id is not null and $1)
		or exists (select 1 from user_roles ur join org_units o on o.id = ur.org_id where ur.user_id = u.id and o.path && $2::bigint[])
		order by u.active desc, u.name, u.id`, a.Can("maker.manage"), roots)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[User])
}

type input struct {
	Login       string       `json:"login"`
	Name        string       `json:"name"`
	MakerID     *int64       `json:"maker_id"`
	Active      bool         `json:"active"`
	Assignments []Assignment `json:"assignments"`
}

func (in *input) check() error {
	in.Login, in.Name = strings.ToLower(strings.TrimSpace(in.Login)), strings.TrimSpace(in.Name)
	switch {
	case in.Login == "" || strings.ContainsAny(in.Login, " \t"):
		return core.Invalid("invalid", "login")
	case in.Name == "":
		return core.Invalid("required", "name")
	case len(in.Assignments) == 0:
		return core.Invalid("required", "assignments")
	}
	return nil
}

// allowed checks that the actor may hand out, or take away, every one of these
// roles. Nobody can grant a permission they do not hold at that organization.
func allowed(ctx context.Context, tx pgx.Tx, a *core.Actor, makerID *int64, list []Assignment) error {
	if makerID != nil && !a.Can("maker.manage") {
		return core.Forbidden
	}
	for _, as := range list {
		var kind string
		var perms []string
		err := tx.QueryRow(ctx, `select r.kind, array_agg(p.permission) from roles r join role_permissions p on p.role_id = r.id where r.id = $1 group by r.id`, as.RoleID).Scan(&kind, &perms)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		isMaker := kind == "maker"
		if err != nil || isMaker != (makerID != nil) || isMaker != (as.OrgID == nil) {
			return core.Invalid("invalid", "assignments")
		}
		if isMaker {
			continue
		}
		var path []int64
		if err := tx.QueryRow(ctx, `select path from org_units where id = $1`, *as.OrgID).Scan(&path); err != nil {
			return err
		}
		for _, p := range append(perms, "user.manage") {
			if !a.Covers(path, strings.TrimSuffix(p, ":own")) {
				return core.Forbidden
			}
		}
	}
	return nil
}

func (s *Service) manage(ctx context.Context, fn func(pgx.Tx, *core.Actor) error) error {
	a := core.ActorFrom(ctx)
	permission := "user.manage"
	if !a.Can(permission) {
		permission = "maker.manage"
	}
	return s.DB.As(ctx, a, permission, func(tx pgx.Tx) error { return fn(tx, a) })
}

// lock loads an account the actor may change.
func lock(ctx context.Context, tx pgx.Tx, a *core.Actor, id int64) (*User, error) {
	rows, err := tx.Query(ctx, selectUser+`where u.id = $1 for update of u`, id)
	if err != nil {
		return nil, err
	}
	u, err := pgx.CollectExactlyOneRow(rows, pgx.RowToAddrOfStructByPos[User])
	if err != nil {
		return nil, err
	}
	if u.ID == a.UserID {
		return nil, core.Conflict("own_account")
	}
	return u, allowed(ctx, tx, a, u.MakerID, u.Assignments)
}

func setRoles(ctx context.Context, tx pgx.Tx, id int64, list []Assignment) error {
	if _, err := tx.Exec(ctx, `delete from user_roles where user_id = $1`, id); err != nil {
		return err
	}
	for _, as := range list {
		if _, err := tx.Exec(ctx, `insert into user_roles (user_id, role_id, org_id) values ($1,$2,$3) on conflict do nothing`, id, as.RoleID, as.OrgID); err != nil {
			return err
		}
	}
	return nil
}

func target(id int64) string { return fmt.Sprintf("user:%d", id) }

type credentials struct {
	ID       int64  `json:"id"`
	Password string `json:"password"` // shown once, and must be changed at first sign-in
}

func newPassword() string { return rand.Text()[:16] }

func (s *Service) Create(r *http.Request) (any, error) {
	in, err := core.Body[input](r)
	if err != nil {
		return nil, err
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	ctx := r.Context()
	out := credentials{Password: newPassword()}
	err = s.manage(ctx, func(tx pgx.Tx, a *core.Actor) error {
		if err := allowed(ctx, tx, a, in.MakerID, in.Assignments); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `insert into users (login, name, maker_id, active, password_hash) values ($1,$2,$3,$4,$5) returning id`,
			in.Login, in.Name, in.MakerID, in.Active, auth.HashPassword(out.Password)).Scan(&out.ID)
		if err != nil {
			return err
		}
		if err := setRoles(ctx, tx, out.ID, in.Assignments); err != nil {
			return err
		}
		return db.Audit(ctx, tx, a, "user.create", target(out.ID), nil, in)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Update changes everything but the maker an account belongs to.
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
	return nil, s.manage(ctx, func(tx pgx.Tx, a *core.Actor) error {
		u, err := lock(ctx, tx, a, id)
		if err != nil {
			return err
		}
		in.MakerID = u.MakerID
		if err := allowed(ctx, tx, a, u.MakerID, in.Assignments); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update users set login=$2, name=$3, active=$4 where id=$1`, id, in.Login, in.Name, in.Active); err != nil {
			return err
		}
		if err := setRoles(ctx, tx, id, in.Assignments); err != nil {
			return err
		}
		if !in.Active {
			if _, err := tx.Exec(ctx, `delete from sessions where user_id = $1`, id); err != nil {
				return err
			}
		}
		return db.Audit(ctx, tx, a, "user.update", target(id), u, in)
	})
}

func (s *Service) ResetPassword(r *http.Request) (any, error) {
	id, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	out := credentials{ID: id, Password: newPassword()}
	err = s.manage(ctx, func(tx pgx.Tx, a *core.Actor) error {
		if _, err := lock(ctx, tx, a, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update users set password_hash=$2, must_change_password=true, failed_logins=0, locked_until=null where id=$1`, id, auth.HashPassword(out.Password)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from sessions where user_id = $1`, id); err != nil {
			return err
		}
		return db.Audit(ctx, tx, a, "user.reset_password", target(id), nil, nil)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ResetTwoStep lets somebody without their phone and recovery codes link a new one.
func (s *Service) ResetTwoStep(r *http.Request) (any, error) {
	id, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	return nil, s.manage(ctx, func(tx pgx.Tx, a *core.Actor) error {
		if _, err := lock(ctx, tx, a, id); err != nil {
			return err
		}
		if err := auth.ClearTwoStep(ctx, tx, id); err != nil {
			return err
		}
		return db.Audit(ctx, tx, a, "user.reset_two_step", target(id), nil, nil)
	})
}
