// Package catalog holds makers, products and fault codes.
package catalog

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/core"
	"aftersales/internal/db"
)

type Service struct{ DB *db.DB }

type Maker struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	Active bool   `json:"active"`
}

type Product struct {
	ID             int64  `json:"id"`
	MakerID        int64  `json:"maker_id"`
	Code           string `json:"code"`
	Name           string `json:"name"`
	NameEn         string `json:"name_en"`
	DefaultMode    string `json:"default_mode"`
	HasSerial      bool   `json:"has_serial"`
	WarrantyMonths int    `json:"warranty_months"`
	Active         bool   `json:"active"`
}

type FaultCode struct {
	ID        int64  `json:"id"`
	ProductID int64  `json:"product_id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	Active    bool   `json:"active"`
}

type all struct {
	Makers     []Maker     `json:"makers"`
	Products   []Product   `json:"products"`
	FaultCodes []FaultCode `json:"fault_codes"`
}

func collect[T any](tx pgx.Tx, r *http.Request, sql string) ([]T, error) {
	rows, err := tx.Query(r.Context(), sql)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}

// Get returns the whole catalog, which is small. Makers get only their own.
func (s *Service) Get(r *http.Request) (any, error) {
	var out all
	err := s.DB.As(r.Context(), core.ActorFrom(r.Context()), "order.read", func(tx pgx.Tx) (err error) {
		if out.Makers, err = collect[Maker](tx, r, `select id, name, name_en, active from makers order by name`); err != nil {
			return
		}
		if out.Products, err = collect[Product](tx, r, `select id, maker_id, code, name, name_en, default_mode, has_serial, warranty_months, active from products order by name`); err != nil {
			return
		}
		out.FaultCodes, err = collect[FaultCode](tx, r, `select id, product_id, code, name, name_en, active from fault_codes order by product_id, code`)
		return
	})
	return out, err
}

type savedID struct {
	ID int64 `json:"id"`
}

type change struct {
	permission, kind string
	id               int64 // 0 to insert
	insert, update   string
	args             []any
	after            any
}

func (s *Service) save(r *http.Request, c change) (any, error) {
	ctx, a := r.Context(), core.ActorFrom(r.Context())
	id := c.id
	err := s.DB.As(ctx, a, c.permission, func(tx pgx.Tx) error {
		sql, action, args := c.insert, c.kind+".create", c.args
		var before any
		if id != 0 {
			sql, action, args = c.update, c.kind+".update", append(args, id)
			// c.kind is one of three constants in this file, never user input.
			if err := tx.QueryRow(ctx, `select to_jsonb(t) from `+c.kind+`s t where id = $1 for update`, id).Scan(&before); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			return err
		}
		return db.Audit(ctx, tx, a, action, fmt.Sprintf("%s:%d", c.kind, id), before, c.after)
	})
	if err != nil {
		return nil, err
	}
	return savedID{id}, nil
}

func optionalID(r *http.Request) (int64, error) {
	if r.PathValue("id") == "" {
		return 0, nil
	}
	return core.PathID(r, "id")
}

func (s *Service) SaveMaker(r *http.Request) (any, error) {
	id, err := optionalID(r)
	if err != nil {
		return nil, err
	}
	in, err := core.Body[Maker](r)
	if err != nil {
		return nil, err
	}
	if in.Name = strings.TrimSpace(in.Name); in.Name == "" {
		return nil, core.Invalid("required", "name")
	}
	return s.save(r, change{"maker.manage", "maker", id,
		`insert into makers (name, name_en, active) values ($1,$2,$3) returning id`,
		`update makers set name=$1, name_en=$2, active=$3 where id=$4 returning id`,
		[]any{in.Name, strings.TrimSpace(in.NameEn), in.Active}, in})
}

var productCode = regexp.MustCompile(`^[A-Z0-9-]{2,20}$`)

func (s *Service) SaveProduct(r *http.Request) (any, error) {
	id, err := optionalID(r)
	if err != nil {
		return nil, err
	}
	in, err := core.Body[Product](r)
	if err != nil {
		return nil, err
	}
	in.Name, in.Code = strings.TrimSpace(in.Name), strings.ToUpper(strings.TrimSpace(in.Code))
	switch {
	case in.Name == "":
		return nil, core.Invalid("required", "name")
	case !productCode.MatchString(in.Code):
		return nil, core.Invalid("invalid", "code")
	case in.DefaultMode != "onsite" && in.DefaultMode != "mail":
		return nil, core.Invalid("invalid", "default_mode")
	case in.WarrantyMonths < 0 || in.WarrantyMonths > 120:
		return nil, core.Invalid("invalid", "warranty_months")
	case in.MakerID == 0:
		return nil, core.Invalid("required", "maker_id")
	}
	// The maker of an existing product never changes: records already belong to it.
	return s.save(r, change{"catalog.manage", "product", id,
		`insert into products (maker_id, code, name, name_en, default_mode, has_serial, warranty_months, active) values ($1,$2,$3,$4,$5,$6,$7,$8) returning id`,
		`update products set code=$2, name=$3, name_en=$4, default_mode=$5, has_serial=$6, warranty_months=$7, active=$8 where id=$9 and maker_id=$1 returning id`,
		[]any{in.MakerID, in.Code, in.Name, strings.TrimSpace(in.NameEn), in.DefaultMode, in.HasSerial, in.WarrantyMonths, in.Active}, in})
}

func (s *Service) SaveFaultCode(r *http.Request) (any, error) {
	id, err := optionalID(r)
	if err != nil {
		return nil, err
	}
	in, err := core.Body[FaultCode](r)
	if err != nil {
		return nil, err
	}
	in.Name, in.Code = strings.TrimSpace(in.Name), strings.ToUpper(strings.TrimSpace(in.Code))
	switch {
	case in.Name == "":
		return nil, core.Invalid("required", "name")
	case in.Code == "":
		return nil, core.Invalid("required", "code")
	case in.ProductID == 0:
		return nil, core.Invalid("required", "product_id")
	}
	return s.save(r, change{"catalog.manage", "fault_code", id,
		`insert into fault_codes (product_id, code, name, name_en, active) values ($1,$2,$3,$4,$5) returning id`,
		`update fault_codes set code=$2, name=$3, name_en=$4, active=$5 where id=$6 and product_id=$1 returning id`,
		[]any{in.ProductID, in.Code, in.Name, strings.TrimSpace(in.NameEn), in.Active}, in})
}
