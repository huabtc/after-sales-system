package orders

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/core"
	"aftersales/internal/db"
	"aftersales/internal/sheet"
)

var DeviceColumns = []sheet.Column{
	{Field: "product_id", Zh: "产品代码", En: "Product code", Required: true, Example: "ROBOT", Hint: "见“厂家和产品” / See Makers and products"},
	{Field: "serial", Zh: "序列号", En: "Serial number", Example: "SN-0001", Hint: "没有出厂序列号的产品留空，系统会生成内部编号 / Leave empty for products without one"},
	{Field: "purchase_date", Zh: "购买日期", En: "Purchase date", Required: true, Example: "2026-06-01", Hint: "年-月-日 / Year-month-day"},
	{Field: "purchase_order", Zh: "购买订单号", En: "Purchase order", Example: "PO-1001"},
	{Field: "person", Zh: "客户姓名", En: "Customer name", Required: true, Example: "示例客户"},
	{Field: "phone", Zh: "电话", En: "Phone", Required: true, Example: "+1 555 010 0101", Hint: "请把单元格设为文本 / Format the cell as text"},
	{Field: "email", Zh: "邮箱", En: "Email", Example: "name@example.com"},
	{Field: "address", Zh: "地址", En: "Address", Example: "1 Sample Street"},
}

// ImportDevices registers customers and their machines at one center.
func ImportDevices(d *db.DB) func(*http.Request) (any, error) {
	return sheet.Import(d, "data.import", DeviceColumns, func(ctx context.Context, tx pgx.Tx, r *http.Request) (func(sheet.Row) error, error) {
		a := core.ActorFrom(ctx)
		orgID, _ := strconv.ParseInt(r.FormValue("org_id"), 10, 64)
		var ok bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from org_units where id = $1 and active and kind in ('center','partner') and id = any (app_orgs()))`, orgID).Scan(&ok); err != nil {
			return nil, err
		}
		if !ok {
			return nil, core.Invalid("invalid", "org_id")
		}
		tomorrow := time.Now().UTC().AddDate(0, 0, 1)
		return func(row sheet.Row) error {
			bought, err := row.Date("purchase_date")
			if err != nil {
				return err
			}
			if bought.After(tomorrow) {
				return core.Invalid("future_date", "purchase_date")
			}
			var productID, makerID int64
			var code string
			var hasSerial bool
			err = tx.QueryRow(ctx, `select id, maker_id, code, has_serial from products where code = upper($1) and active`, row.Get("product_id")).Scan(&productID, &makerID, &code, &hasSerial)
			if errors.Is(err, pgx.ErrNoRows) {
				return core.Invalid("unknown", "product_id")
			}
			if err != nil {
				return err
			}
			in := createInput{OrgID: orgID, ProductID: productID, Serial: row.Get("serial"), PurchaseOrder: row.Get("purchase_order")}
			if hasSerial != (in.Serial != "") {
				return core.Invalid(map[bool]string{true: "required", false: "must_be_empty"}[hasSerial], "serial")
			}
			customer := Customer{Name: row.Get("person"), Phone: row.Get("phone"), Email: row.Get("email"), Address: row.Get("address")}
			customerID, err := findCustomer(ctx, tx, orgID, &customer)
			if err != nil {
				return err
			}
			// Importing the same file twice must not create the machines twice.
			var known bool
			err = tx.QueryRow(ctx, `select exists (select 1 from devices where product_id = $1 and
				case when $2 <> '' then upper(serial) = upper($2) else customer_id = $3 and purchase_date = $4 and purchase_order = $5 end)`,
				productID, in.Serial, customerID, bought, in.PurchaseOrder).Scan(&known)
			if err != nil {
				return err
			}
			if known {
				return core.Invalid("already_there", "serial")
			}
			_, err = findDevice(ctx, tx, a, &in, customerID, makerID, strings.ToUpper(code), hasSerial, bought)
			var e *core.Error
			if errors.As(err, &e) && e.Field == "" {
				return core.Invalid(e.Code, "serial")
			}
			return err
		}, nil
	})
}
