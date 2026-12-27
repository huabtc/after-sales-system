package stock

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/core"
	"aftersales/internal/db"
)

type Part struct {
	ID       int64   `json:"id"`
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	NameEn   string  `json:"name_en"`
	Kind     string  `json:"kind"`
	Unit     string  `json:"unit"`
	Active   bool    `json:"active"`
	Products []int64 `json:"products"` // the products it fits
}

const selectPart = `select p.id, p.code, p.name, p.name_en, p.kind, p.unit, p.active,
	array(select product_id from part_products f where f.part_id = p.id order by product_id)`

func (s *Service) Parts(r *http.Request) (any, error) {
	ctx := r.Context()
	var out core.Page[Part]
	err := s.DB.As(ctx, core.ActorFrom(ctx), "stock.read", func(tx pgx.Tx) (err error) {
		out, err = page[Part](ctx, tx, r, selectPart, `from parts p where `+matches+` and (@kind = '' or p.kind = @kind) and (not @active or p.active)
			and (@product = '' or exists (select 1 from part_products f where f.part_id = p.id and f.product_id::text = @product))`, ` order by p.code`, filters(r))
		return
	})
	return out, err
}

var partCode = regexp.MustCompile(`^[A-Z0-9._/-]{1,40}$`)

func (p *Part) check() error {
	p.Code, p.Name, p.NameEn, p.Unit = strings.ToUpper(strings.TrimSpace(p.Code)), strings.TrimSpace(p.Name), strings.TrimSpace(p.NameEn), strings.TrimSpace(p.Unit)
	switch {
	case !partCode.MatchString(p.Code):
		return core.Invalid("invalid", "code")
	case p.Name == "":
		return core.Invalid("required", "name")
	case p.Kind != "part" && p.Kind != "consumable":
		return core.Invalid("invalid", "part_kind")
	case p.Unit == "":
		return core.Invalid("required", "unit")
	}
	return nil
}

// save writes a checked part, new when its ID is 0.
func (p *Part) save(ctx context.Context, tx pgx.Tx, a *core.Actor) error {
	action, args := "part.create", []any{p.Code, p.Name, p.NameEn, p.Kind, p.Unit, p.Active}
	sql := `insert into parts (code, name, name_en, kind, unit, active) values ($1,$2,$3,$4,$5,$6) returning id`
	var before any
	if p.ID != 0 {
		action, args = "part.update", append(args, p.ID)
		sql = `update parts set code=$1, name=$2, name_en=$3, kind=$4, unit=$5, active=$6 where id=$7 returning id`
		if err := tx.QueryRow(ctx, `select to_jsonb(p) || jsonb_build_object('products', array(select product_id from part_products where part_id = p.id order by product_id)) from parts p where id = $1 for update`, p.ID).Scan(&before); err != nil {
			return err
		}
	}
	if err := tx.QueryRow(ctx, sql, args...).Scan(&p.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from part_products where part_id = $1`, p.ID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `insert into part_products (part_id, product_id) select $1, id from products where id = any ($2)`, p.ID, p.Products)
	if err != nil {
		return err
	}
	if int(tag.RowsAffected()) != len(p.Products) {
		return core.Invalid("invalid", "products")
	}
	return db.Audit(ctx, tx, a, action, fmt.Sprintf("part:%d", p.ID), before, p)
}

func (s *Service) SavePart(r *http.Request) (any, error) {
	in, err := core.Body[Part](r)
	if err != nil {
		return nil, err
	}
	in.ID = 0
	if r.PathValue("id") != "" {
		if in.ID, err = core.PathID(r, "id"); err != nil {
			return nil, err
		}
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	if err := s.DB.As(ctx, a, "part.manage", func(tx pgx.Tx) error { return in.save(ctx, tx, a) }); err != nil {
		return nil, err
	}
	return map[string]int64{"id": in.ID}, nil
}
