package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

type stockRow struct {
	PartID            int64 `json:"part_id"`
	Code              string
	Quantity, Minimum int
}

func (c *client) quantity(org, code string) int {
	c.t.Helper()
	var out struct{ Items []stockRow }
	c.do("GET", fmt.Sprintf("/api/stock?org_id=%d&q=%s", c.org[org], code), nil, 200, &out)
	if len(out.Items) == 0 {
		return 0
	}
	return out.Items[0].Quantity
}

func (w *world) part(code, kind string, products ...int64) int64 {
	w.t.Helper()
	var out struct{ ID int64 }
	if products == nil {
		products = []int64{}
	}
	w.as("admin").do("POST", "/api/parts", m{"code": code, "name": "name " + code, "kind": kind, "unit": "pc", "active": true, "products": products}, 200, &out)
	return out.ID
}

func TestStock(t *testing.T) {
	w := setup(t)
	w.user("keeper", "warehouse", "ca", 0)
	w.user("boss", "center_manager", "ca", 0)
	w.user("other", "center_manager", "tx", 0)
	w.user("maker", "maker_view", "", w.pid["ALPHA-maker"])
	keeper, boss, other, maker := w.as("keeper"), w.as("boss"), w.as("other"), w.as("maker")
	fuse, glue := w.part("FUSE", "part", w.pid["ALPHA"], w.pid["BETA"]), w.part("GLUE", "consumable")
	ca := w.org["ca"]

	keeper.do("POST", "/api/parts", m{"code": "X", "name": "x", "kind": "part", "unit": "pc"}, 403, nil)
	keeper.do("POST", "/api/stock/receive", m{"org_id": ca, "part_id": fuse, "quantity": 10, "unit_cost": 250, "supplier": "S"}, 204, nil)
	keeper.do("POST", "/api/stock/receive", m{"org_id": ca, "part_id": glue, "quantity": 5}, 204, nil)
	keeper.do("POST", "/api/stock/receive", m{"org_id": ca, "part_id": fuse, "quantity": -1}, 422, nil)
	keeper.do("POST", "/api/stock/receive", m{"org_id": w.org["tx"], "part_id": fuse, "quantity": 1}, 422, nil)
	keeper.do("POST", "/api/stock/receive", m{"org_id": w.org["us"], "part_id": fuse, "quantity": 1}, 422, nil) // not a place

	// Another center and makers see nothing of it.
	if n := other.quantity("ca", "FUSE"); n != 0 {
		t.Errorf("another center sees %d", n)
	}
	var moves struct{ Total int }
	if other.do("GET", "/api/stock/moves", nil, 200, &moves); moves.Total != 0 {
		t.Error("another center sees moves")
	}
	for _, path := range []string{"/api/stock", "/api/parts", "/api/stock/moves", "/api/stock/counts"} {
		maker.do("GET", path, nil, 403, nil)
	}

	// Consumables are handed out; parts only leave through orders.
	keeper.do("POST", "/api/stock/issue", m{"org_id": ca, "part_id": glue, "quantity": 2, "note": "team 1"}, 204, nil)
	if c := keeper.do("POST", "/api/stock/issue", m{"org_id": ca, "part_id": glue, "quantity": 4, "note": "team 1"}, 409, nil); c != "not_enough_stock" {
		t.Error(c)
	}
	if c := keeper.do("POST", "/api/stock/issue", m{"org_id": ca, "part_id": fuse, "quantity": 1, "note": "team 1"}, 409, nil); c != "not_consumable" {
		t.Error(c)
	}

	// A count changes stock only once somebody else accepts it, by its difference.
	count := func(c *client, n int) (id int64) {
		var out struct{ ID int64 }
		c.do("POST", "/api/stock/counts", m{"org_id": ca, "lines": []m{{"part_id": fuse, "condition": "new", "counted": n}}}, 200, &out)
		return out.ID
	}
	id := count(boss, 8)
	if c := keeper.do("POST", "/api/stock/counts", m{"org_id": ca, "lines": []m{{"part_id": fuse, "condition": "new", "counted": 1}}}, 409, nil); c != "count_waiting" {
		t.Error(c)
	}
	review := fmt.Sprintf("/api/stock/counts/%d/review", id)
	if c := boss.do("POST", review, m{"status": "approved"}, 409, nil); c != "own_count" {
		t.Error(c)
	}
	keeper.do("POST", review, m{"status": "approved"}, 403, nil)
	other.do("POST", review, m{"status": "approved"}, 404, nil)
	keeper.do("POST", "/api/stock/receive", m{"org_id": ca, "part_id": fuse, "quantity": 3}, 204, nil)
	if n := boss.quantity("ca", "FUSE"); n != 13 {
		t.Errorf("before review: %d", n)
	}
	w.as("admin").do("POST", review, m{"status": "approved"}, 204, nil)
	w.as("admin").do("POST", review, m{"status": "approved"}, 409, nil)
	if n := boss.quantity("ca", "FUSE"); n != 11 {
		t.Errorf("after review: %d, want 11", n)
	}
	w.sums()
}

// sums checks that every quantity is the sum of its moves.
func (w *world) sums() {
	w.t.Helper()
	var bad int
	w.must(w.d.Pool.QueryRow(w.t.Context(), `select count(*) from stock s where quantity <> (select coalesce(sum(quantity), 0) from stock_moves m where m.org_id = s.org_id and m.part_id = s.part_id and m.condition = s.condition)`).Scan(&bad))
	if bad != 0 {
		w.t.Errorf("%d quantities differ from their moves", bad)
	}
}

func TestPartsOnOrders(t *testing.T) {
	w := setup(t)
	tech := w.user("tech", "technician", "ca", 0)
	w.user("tech2", "technician", "ca", 0)
	w.user("mine", "maker_view", "", w.pid["ALPHA-maker"])
	w.user("theirs", "maker_view", "", w.pid["BETA-maker"])
	admin := w.as("admin")
	fuse, odd := w.part("FUSE", "part", w.pid["ALPHA"]), w.part("ODD", "part")
	for org, part := range map[string]int64{"ca": fuse, "tx": fuse} {
		admin.do("POST", "/api/stock/receive", m{"org_id": w.org[org], "part_id": part, "quantity": 3, "unit_cost": 999}, 204, nil)
	}
	admin.do("POST", "/api/stock/receive", m{"org_id": w.org["ca"], "part_id": odd, "quantity": 1}, 204, nil)

	var o numbered
	admin.do("POST", "/api/orders", w.order("ALPHA", "ca", "onsite", "SN-1", w.today()), 200, &o)
	path := fmt.Sprintf("/api/orders/%d", o.ID)
	admin.do("PUT", path+"/technician", m{"version": 1, "technician_id": tech}, 204, nil)
	c := w.as("tech")
	use := func(c *client, org string, part int64, n, want int) string {
		t.Helper()
		return c.do("POST", path+"/parts", m{"version": admin.open(o.ID).Order.Version, "org_id": w.org[org], "part_id": part, "condition": "new", "quantity": n}, want, nil)
	}
	use(c, "ca", fuse, 1, 409) // not in repair yet
	c.do("POST", path+"/actions", m{"action": "advance", "version": 2}, 204, nil)

	var found []struct {
		Code string
		Fits bool
	}
	c.do("GET", path+"/available", nil, 200, &found)
	if len(found) != 2 || !found[0].Fits || found[1].Fits {
		t.Errorf("available: %+v", found)
	}
	w.as("tech2").do("GET", path+"/available", nil, 404, nil)
	use(c, "ca", fuse, 2, 204)
	use(c, "tx", fuse, 1, 422) // another center's stock
	if e := use(c, "ca", fuse, 2, 409); e != "not_enough_stock" {
		t.Error(e)
	}
	use(c, "ca", fuse, -1, 204)
	if e := use(c, "ca", fuse, -2, 422); e != "more_than_used" {
		t.Error(e)
	}
	if n := admin.quantity("ca", "FUSE"); n != 2 {
		t.Errorf("left %d, want 2", n)
	}
	w.as("theirs").do("GET", path, nil, 404, nil)
	_, body := w.as("mine").raw("GET", path, "", nil)
	var seen struct {
		Parts []struct {
			Code     string
			Quantity int
		}
	}
	w.must(json.Unmarshal(body, &seen))
	if len(seen.Parts) != 1 || seen.Parts[0].Code != "FUSE" || seen.Parts[0].Quantity != 1 {
		t.Errorf("maker sees parts %+v", seen.Parts)
	}
	if strings.Contains(string(body), "999") {
		t.Error("maker sees our cost")
	}
	w.sums()
}

func workbook(t *testing.T, rows ...[]any) []byte {
	f := excelize.NewFile()
	defer f.Close()
	for i, row := range rows {
		if err := f.SetSheetRow("Sheet1", fmt.Sprintf("A%d", i+1), &row); err != nil {
			t.Fatal(err)
		}
	}
	b, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type imported struct {
	Rows     int
	Saved    bool
	Problems []struct {
		Line        int
		Field, Code string
	}
}

func (c *client) send(kind string, org int64, save bool, file []byte, want int) (out imported) {
	c.t.Helper()
	var b bytes.Buffer
	f := multipart.NewWriter(&b)
	f.WriteField("org_id", fmt.Sprint(org))
	if save {
		f.WriteField("save", "1")
	}
	part, _ := f.CreateFormFile("file", "x.xlsx")
	part.Write(file)
	f.Close()
	status, body := c.raw("POST", "/api/imports/"+kind, f.FormDataContentType(), b.Bytes())
	if status != want {
		c.t.Fatalf("import %s = %d %s, want %d", kind, status, body, want)
	}
	if status == 200 {
		c.must(json.Unmarshal(body, &out))
	}
	return
}

func TestImport(t *testing.T) {
	w := setup(t)
	w.user("boss", "center_manager", "ca", 0)
	w.user("keeper", "warehouse", "ca", 0)
	admin, boss, ca := w.as("admin"), w.as("boss"), w.org["ca"]
	expect := func(got imported, saved bool, problems ...string) {
		t.Helper()
		list := []string{}
		for _, p := range got.Problems {
			list = append(list, fmt.Sprintf("%d %s %s", p.Line, p.Field, p.Code))
		}
		if got.Saved != saved || strings.Join(list, "; ") != strings.Join(problems, "; ") {
			t.Errorf("saved %v, problems %q; want %v %q", got.Saved, list, saved, problems)
		}
	}

	parts := []any{"名称", "Part code", "单位", "适用产品代码", "类别"}
	good := workbook(t, parts, []any{"保险丝", "p-1", "个", "alpha， BETA"}, []any{}, []any{"胶水", "P-2", "瓶", "", "耗料"})
	boss.send("parts", 0, true, good, 403)
	admin.send("parts", 0, true, []byte("not a workbook"), 422)
	expect(admin.send("parts", 0, true, workbook(t, []any{"名称"}, []any{"x"}), 200), false, "1 code column_missing", "1 unit column_missing")
	expect(admin.send("parts", 0, true, workbook(t, parts, []any{"a", "P-1", "个"}, []any{"b", "P-1", "个"}, []any{"c", "P-3", "", ""}, []any{"d", "P-4", "个", "NOPE"}), 200),
		false, "4 unit required", "3 code repeated", "5 products unknown")
	expect(admin.send("parts", 0, false, good, 200), false)
	var list struct {
		Total int
		Items []struct{ Products []int64 }
	}
	if admin.do("GET", "/api/parts", nil, 200, &list); list.Total != 0 {
		t.Error("a check or a file with problems saved parts")
	}
	expect(admin.send("parts", 0, true, good, 200), true)
	expect(admin.send("parts", 0, true, good, 200), true) // updates the same parts
	if admin.do("GET", "/api/parts", nil, 200, &list); list.Total != 2 || len(list.Items[0].Products) != 2 {
		t.Errorf("parts: %+v", list)
	}

	opening := workbook(t, []any{"Part code / x", "实盘数量", "最低库存"}, []any{"P-1", 12, 5}, []any{"p-2", "0", ""})
	w.as("keeper").send("stock", ca, true, opening, 403)
	boss.send("stock", w.org["tx"], true, opening, 422)
	expect(boss.send("stock", ca, true, workbook(t, []any{"配件编号", "实盘数量"}, []any{"P-1", 1.5}, []any{"P-9", 1}), 200), false, "2 quantity invalid", "3 code unknown")
	expect(boss.send("stock", ca, true, opening, 200), true)
	expect(boss.send("stock", ca, true, opening, 200), false, "2 code stock_exists", "3 code stock_exists")
	if n := boss.quantity("ca", "P-1"); n != 12 {
		t.Errorf("opening stock %d", n)
	}
	w.sums()

	head := []any{"产品代码", "序列号", "购买日期", "购买订单号", "客户姓名", "电话"}
	devices := workbook(t, head, []any{"ALPHA", "SN-7", 46174, "", "Customer A", 5550100200}, []any{"BETA", "", "2026-6-1", "PO-1", "Customer B", "555-0101"})
	expect(boss.send("devices", ca, true, workbook(t, head, []any{"ALPHA", "", "2026-06-01", "", "A", "1"}, []any{"BETA", "S", "2026-06-01", "", "A", "1"},
		[]any{"ALPHA", "S", "06/01/2026", "", "A", "1"}, []any{"ALPHA", "S", "2126-06-01", "", "A", "1"}, []any{"ALPHA", "S", "2026-06-01", "", "A", "1.23E+15"}), 200),
		false, "6 phone number_rounded", "2 serial required", "3 serial must_be_empty", "4 purchase_date bad_date", "5 purchase_date future_date")
	expect(boss.send("devices", ca, true, devices, 200), true)
	expect(boss.send("devices", ca, true, devices, 200), false, "2 serial already_there", "3 serial already_there")
	var known []struct {
		Serial string
		Bought string `json:"purchase_date"`
	}
	boss.do("GET", "/api/devices?q=5550100200", nil, 200, &known)
	if len(known) != 1 || known[0].Serial != "SN-7" || known[0].Bought != "2026-06-01" {
		t.Errorf("devices: %+v", known)
	}

	// The template must be accepted by the import itself.
	for _, kind := range []string{"parts", "stock", "devices"} {
		status, file := admin.raw("GET", "/api/imports/"+kind+"/template", "", nil)
		if status != 200 {
			t.Fatal(kind, status)
		}
		admin.send(kind, ca, false, file, 422) // no rows, but every column is found
	}
}
