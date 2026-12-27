package stock

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/core"
	"aftersales/internal/db"
	"aftersales/internal/sheet"
)

var PartColumns = []sheet.Column{
	{Field: "code", Zh: "配件编号", En: "Part code", Required: true, Example: "P-0001", Hint: "字母、数字和 . _ / -。编号已存在时更新该配件 / An existing code is updated"},
	{Field: "name", Zh: "名称", En: "Name", Required: true, Example: "温度传感器"},
	{Field: "name_en", Zh: "英文名称", En: "English name", Example: "Temperature sensor"},
	{Field: "part_kind", Zh: "类别", En: "Type", Example: "配件", Hint: "配件或耗料，留空算配件 / Part or Consumable, empty means Part"},
	{Field: "unit", Zh: "单位", En: "Unit", Required: true, Example: "个"},
	{Field: "products", Zh: "适用产品代码", En: "Fits product codes", Example: "ROBOT, FAN", Hint: "多个用逗号分开 / Separate with commas"},
}

var kinds = map[string]string{"": "part", "配件": "part", "part": "part", "耗料": "consumable", "consumable": "consumable"}

func ImportParts(d *db.DB) func(*http.Request) (any, error) {
	return sheet.Import(d, "part.manage", PartColumns, func(ctx context.Context, tx pgx.Tx, r *http.Request) (func(sheet.Row) error, error) {
		a, products, seen := core.ActorFrom(ctx), map[string]int64{}, map[string]bool{}
		rows, err := tx.Query(ctx, `select code, id from products`)
		if err != nil {
			return nil, err
		}
		var code string
		var id int64
		if _, err := pgx.ForEachRow(rows, []any{&code, &id}, func() error { products[code] = id; return nil }); err != nil {
			return nil, err
		}
		return func(row sheet.Row) error {
			p := Part{Code: row.Get("code"), Name: row.Get("name"), NameEn: row.Get("name_en"), Unit: row.Get("unit"), Kind: kinds[strings.ToLower(row.Get("part_kind"))], Active: true, Products: []int64{}}
			if err := p.check(); err != nil {
				return err
			}
			if seen[p.Code] {
				return core.Invalid("repeated", "code")
			}
			seen[p.Code] = true
			used := map[int64]bool{}
			for _, c := range strings.FieldsFunc(row.Get("products"), func(c rune) bool { return strings.ContainsRune(",，;；、", c) }) {
				id, ok := products[strings.ToUpper(strings.TrimSpace(c))]
				if !ok {
					return core.Invalid("unknown", "products")
				}
				if !used[id] {
					used[id] = true
					p.Products = append(p.Products, id)
				}
			}
			err := tx.QueryRow(ctx, `select id from parts where code = $1`, p.Code).Scan(&p.ID)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			return p.save(ctx, tx, a)
		}, nil
	})
}

var StockColumns = []sheet.Column{
	{Field: "code", Zh: "配件编号", En: "Part code", Required: true, Example: "P-0001", Hint: "要先导入或新增这个配件 / The part must exist"},
	{Field: "quantity", Zh: "实盘数量", En: "Counted quantity", Required: true, Example: "25", Hint: "以实地盘点为准 / From a physical count"},
	{Field: "minimum", Zh: "最低库存", En: "Minimum", Example: "5", Hint: "低于这个数量时提醒 / Warn below this"},
}

// ImportOpening sets the first quantities of a place, taken from a physical count.
func ImportOpening(d *db.DB) func(*http.Request) (any, error) {
	return sheet.Import(d, "data.import", StockColumns, func(ctx context.Context, tx pgx.Tx, r *http.Request) (func(sheet.Row) error, error) {
		a := core.ActorFrom(ctx)
		orgID, _ := strconv.ParseInt(r.FormValue("org_id"), 10, 64)
		if _, err := place(ctx, tx, orgID); err != nil {
			return nil, err
		}
		return func(row sheet.Row) error {
			quantity, err := row.Int("quantity")
			if err != nil {
				return err
			}
			minimum, err := row.Int("minimum")
			if err != nil {
				return err
			}
			if minimum == nil {
				minimum = new(int)
			}
			var id int64
			err = tx.QueryRow(ctx, `select id from parts where code = upper($1) and active`, row.Get("code")).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				return core.Invalid("unknown", "code")
			}
			if err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `insert into stock (org_id, part_id, minimum) values ($1,$2,$3) on conflict do nothing`, orgID, id, *minimum)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return core.Invalid("stock_exists", "code")
			}
			if *quantity == 0 {
				return nil
			}
			return Apply(ctx, tx, a, Move{OrgID: orgID, PartID: id, Kind: "opening", Quantity: *quantity})
		}, nil
	})
}
