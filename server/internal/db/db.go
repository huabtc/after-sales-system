// Package db opens the database, applies migrations and runs work under the
// caller's row-level security scope.
package db

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"aftersales/internal/core"
)

//go:embed migrations/*.sql
var files embed.FS

type DB struct{ Pool *pgxpool.Pool }

func Open(ctx context.Context, url string) (*DB, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &DB{pool}, nil
}

const migrateLock = 7261001

// Migrate applies each new migration in its own transaction. The lock keeps two
// servers that start together from applying the same file.
func (d *DB) Migrate(ctx context.Context) error {
	entries, err := files.ReadDir("migrations")
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, e := range entries {
		body, err := files.ReadFile("migrations/" + e.Name())
		if err != nil {
			return err
		}
		err = pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock($1)`, migrateLock); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `create table if not exists schema_migrations (name text primary key, applied_at timestamptz not null default now())`); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `insert into schema_migrations (name) values ($1) on conflict do nothing`, e.Name())
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			_, err = tx.Exec(ctx, string(body))
			return err
		})
		if err != nil {
			return fmt.Errorf("migration %s: %w", e.Name(), err)
		}
	}
	return nil
}

// As runs fn in one transaction that sees only what the actor may reach with the
// given permission. All business data must be read and written through it.
func (d *DB) As(ctx context.Context, a *core.Actor, permission string, fn func(pgx.Tx) error) error {
	if !a.Can(permission) {
		return core.Forbidden
	}
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		if err := Scope(ctx, tx, a, permission); err != nil {
			return err
		}
		return fn(tx)
	})
}

// Scope points an open transaction at the actor's reach for another permission.
func Scope(ctx context.Context, tx pgx.Tx, a *core.Actor, permission string) error {
	full, own := a.Roots(permission)
	maker := ""
	if a.MakerID != nil {
		maker = fmt.Sprint(*a.MakerID)
	}
	_, err := tx.Exec(ctx, `select set_config('role', 'aftersales_app', true),
		set_config('app.user_id', $1, true),
		set_config('app.maker_id', $2, true),
		set_config('app.org_ids', (select coalesce(array_agg(id), '{}')::text from org_units where path && $3::bigint[]), true),
		set_config('app.own_org_ids', (select coalesce(array_agg(id), '{}')::text from org_units where path && $4::bigint[]), true)`,
		fmt.Sprint(a.UserID), maker, full, own)
	return err
}

// Next returns the next number of a named sequence.
func Next(ctx context.Context, tx pgx.Tx, name string) (n int64, err error) {
	err = tx.QueryRow(ctx, `insert into counters values ($1, 1) on conflict (name) do update set value = counters.value + 1 returning value`, name).Scan(&n)
	return
}

// Audit records who changed what. Values must not hold secrets.
func Audit(ctx context.Context, tx pgx.Tx, a *core.Actor, action, target string, before, after any) error {
	b, err := json.Marshal([]any{before, after})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into audit_log (user_id, action, target, before, after) values ($1,$2,$3,nullif($4::jsonb->0, 'null'),nullif($4::jsonb->1, 'null'))`, a.UserID, action, target, b)
	return err
}
