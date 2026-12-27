package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/auth"
	"aftersales/internal/db"
	"aftersales/internal/photos"
)

// These tests run the whole server against a real database, because access
// between makers and centers is enforced there.

const password = "correct horse battery"

type world struct {
	t   *testing.T
	d   *db.DB
	url string
	org map[string]int64 // hq, us, ca, tx, cn, sz
	pid map[string]int64 // product by code
}

func setup(t *testing.T) *world {
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	t.Parallel()
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "create database "+name); err != nil {
		t.Fatal(err)
	}
	i := strings.LastIndex(base, "/")
	d, err := db.Open(ctx, base[:i+1]+name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		d.Pool.Close()
		admin.Exec(ctx, "drop database "+name)
		admin.Close(ctx)
	})
	for range 2 { // the second run must change nothing
		if err := d.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(New(Config{DB: d, Store: photos.Dir(t.TempDir()), Key: make([]byte, 32)}))
	t.Cleanup(srv.Close)
	w := &world{t, d, srv.URL, map[string]int64{}, map[string]int64{}}

	var hq int64
	w.must(d.Pool.QueryRow(ctx, `insert into org_units (kind, name) values ('hq','HQ') returning id`).Scan(&hq))
	w.exec(`update org_units set path = array[id]`)
	w.org["hq"] = hq
	w.user("admin", "hq_admin", "hq", 0)
	a := w.as("admin")
	unit := func(key, parent, kind, country, zone string) {
		var out struct{ ID int64 }
		a.do("POST", "/api/orgs", m{"parent_id": w.org[parent], "kind": kind, "name": key, "country": country, "timezone": zone}, 200, &out)
		w.org[key] = out.ID
	}
	unit("us", "hq", "country", "US", "America/Los_Angeles")
	unit("ca", "us", "center", "", "")
	unit("tx", "us", "center", "", "America/Chicago")
	unit("cn", "hq", "country", "CN", "Asia/Shanghai")
	unit("sz", "cn", "center", "", "")
	for i, code := range []string{"ALPHA", "BETA"} {
		var mk, p, f struct{ ID int64 }
		a.do("POST", "/api/makers", m{"name": "maker " + code, "active": true}, 200, &mk)
		a.do("POST", "/api/products", m{"maker_id": mk.ID, "code": code, "name": code, "default_mode": "mail", "has_serial": i == 0, "warranty_months": 12, "active": true}, 200, &p)
		a.do("POST", "/api/fault-codes", m{"product_id": p.ID, "code": "F-1", "name": "fault", "active": true}, 200, &f)
		w.pid[code], w.pid[code+"-maker"], w.pid[code+"-fault"] = p.ID, mk.ID, f.ID
	}
	return w
}

type m = map[string]any

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	_, err := w.d.Pool.Exec(context.Background(), sql, args...)
	w.must(err)
}

var hash = auth.HashPassword(password)

func (w *world) user(login, role, org string, maker int64) int64 {
	w.t.Helper()
	var id int64
	w.must(w.d.Pool.QueryRow(context.Background(), `insert into users (login, name, password_hash, must_change_password, maker_id) values ($1,'name of ' || $1,$2,false,nullif($3::bigint,0)) returning id`, login, hash, maker).Scan(&id))
	w.exec(`insert into user_roles (user_id, role_id, org_id) select $1, id, nullif($3::bigint,0) from roles where code = $2`, id, role, w.org[org])
	return id
}

type client struct {
	*world
	http *http.Client
}

func (w *world) as(login string) *client {
	w.t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &client{w, &http.Client{Jar: jar}}
	c.do("POST", "/api/login", m{"login": login, "password": password}, 204, nil)
	return c
}

func (c *client) raw(method, path, mime string, body []byte) (int, []byte) {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.url+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", mime)
	res, err := c.http.Do(req)
	c.must(err)
	defer res.Body.Close()
	var b bytes.Buffer
	b.ReadFrom(res.Body)
	return res.StatusCode, b.Bytes()
}

// do sends JSON, checks the status and returns the error code, if any.
func (c *client) do(method, path string, in any, want int, out any) string {
	c.t.Helper()
	body, _ := json.Marshal(in)
	status, b := c.raw(method, path, "application/json", body)
	if status != want {
		c.t.Fatalf("%s %s = %d %s, want %d", method, path, status, b, want)
	}
	if out != nil {
		c.must(json.Unmarshal(b, out))
	}
	var e struct{ Code string }
	if status >= 400 {
		json.Unmarshal(b, &e)
	}
	return e.Code
}

type numbered struct {
	ID     int64
	Number string
}

func (w *world) today() string {
	loc, _ := time.LoadLocation("America/Los_Angeles")
	return time.Now().In(loc).Format(time.DateOnly)
}

func (w *world) order(product, org, mode, serial, bought string) m {
	return m{"org_id": w.org[org], "product_id": w.pid[product], "mode": mode, "serial": serial, "purchase_date": bought, "fault": "broken",
		"customer": m{"name": "Private Person", "phone": "555-0100", "address": "1 Secret Street"}}
}

type view struct {
	Order struct {
		Status, Cover, Serial, Number string
		Version                       int
		Outcome                       *string
		QuoteAmount                   *int64  `json:"quote_amount"`
		QuoteCurrency                 *string `json:"quote_currency"`
	}
	Actions []string
	Blocked string
	Photos  []struct{ ID int64 }
}

func (c *client) open(id int64) (v view) {
	c.t.Helper()
	c.do("GET", fmt.Sprintf("/api/orders/%d", id), nil, 200, &v)
	return
}

func (c *client) act(id int64, action string, extra m, want int) string {
	c.t.Helper()
	in := m{"action": action, "version": c.open(id).Order.Version}
	for k, v := range extra {
		in[k] = v
	}
	return c.do("POST", fmt.Sprintf("/api/orders/%d/actions", id), in, want, nil)
}

func (c *client) photo(id int64, stage string, want int) int64 {
	c.t.Helper()
	img := image.NewGray(image.Rect(0, 0, 9, 9))
	img.Set(int(id%9), len(stage), color.White)
	var p, b bytes.Buffer
	png.Encode(&p, img)
	f := multipart.NewWriter(&b)
	f.WriteField("stage", stage)
	part, _ := f.CreateFormFile("file", "x.png")
	part.Write(p.Bytes())
	f.Close()
	status, body := c.raw("POST", fmt.Sprintf("/api/orders/%d/photos", id), f.FormDataContentType(), b.Bytes())
	if status != want {
		c.t.Fatalf("photo = %d %s, want %d", status, body, want)
	}
	var out struct{ ID int64 }
	json.Unmarshal(body, &out)
	return out.ID
}

func (c *client) assign(id, tech int64, want int) {
	c.t.Helper()
	c.do("PUT", fmt.Sprintf("/api/orders/%d/technician", id), m{"version": c.open(id).Order.Version, "technician_id": tech}, want, nil)
}

func (c *client) record(id int64, product string, want int) {
	c.t.Helper()
	c.do("PUT", fmt.Sprintf("/api/orders/%d/record", id), m{"version": c.open(id).Order.Version, "fault_code_id": c.pid[product+"-fault"], "cause": "worn", "action": "replaced"}, want, nil)
}

func TestMailRepair(t *testing.T) {
	w := setup(t)
	tech := w.user("tech", "technician", "ca", 0)
	w.user("cs", "service", "us", 0)
	w.user("store", "warehouse", "ca", 0)
	w.user("boss", "center_manager", "ca", 0)
	w.user("maker", "maker_view", "", w.pid["ALPHA-maker"])
	cs, store, boss, tc := w.as("cs"), w.as("store"), w.as("boss"), w.as("tech")

	var o numbered
	cs.do("POST", "/api/orders", w.order("ALPHA", "ca", "mail", "SN-1", "2020-01-01"), 200, &o)
	if o.Number != "US-000001" {
		t.Errorf("number = %s", o.Number)
	}
	if code := cs.do("POST", "/api/orders", w.order("ALPHA", "ca", "mail", "sn-1", "2020-01-01"), 409, nil); code != "device_has_open_order" {
		t.Errorf("second open order: %s", code)
	}
	cs.act(o.ID, "advance", nil, 403)
	store.act(o.ID, "advance", nil, 204)
	tc.do("GET", fmt.Sprintf("/api/orders/%d", o.ID), nil, 404, nil) // not theirs yet
	boss.assign(o.ID, tech, 204)
	tc.act(o.ID, "advance", nil, 204)
	if v := tc.open(o.ID); v.Order.Status != "quote" || v.Order.Cover != "paid" {
		t.Fatalf("out of warranty: %+v", v.Order)
	}
	if code := cs.act(o.ID, "advance", nil, 409); code != "needs_quote" {
		t.Errorf("no amount: %s", code)
	}
	cs.do("PUT", fmt.Sprintf("/api/orders/%d/quote", o.ID), m{"version": cs.open(o.ID).Order.Version, "amount": 26000}, 204, nil)
	stale := cs.open(o.ID).Order.Version
	cs.act(o.ID, "advance", nil, 204)
	if code := cs.do("POST", fmt.Sprintf("/api/orders/%d/actions", o.ID), m{"action": "advance", "version": stale}, 409, nil); code != "stale" {
		t.Errorf("old version: %s", code)
	}

	// The record and both photos are required before inspection.
	if code := tc.act(o.ID, "advance", nil, 409); code != "needs_record" {
		t.Errorf("got %s", code)
	}
	tc.record(o.ID, "BETA", 422) // a fault code of another product
	tc.record(o.ID, "ALPHA", 204)
	pic := tc.photo(o.ID, "before", 200)
	if again := tc.photo(o.ID, "before", 200); again != pic {
		t.Error("the same photo was stored twice")
	}
	if code := tc.act(o.ID, "advance", nil, 409); code != "needs_after_photo" {
		t.Errorf("got %s", code)
	}
	tc.photo(o.ID, "after", 200)
	tc.act(o.ID, "advance", nil, 204)
	tc.record(o.ID, "ALPHA", 409)
	tc.photo(o.ID, "after", 409)
	tc.act(o.ID, "advance", nil, 403)
	boss.act(o.ID, "fail_qc", nil, 422)
	boss.act(o.ID, "fail_qc", m{"note": "still noisy"}, 204)
	tc.act(o.ID, "advance", nil, 204)
	boss.act(o.ID, "advance", nil, 204)
	if code := store.act(o.ID, "advance", nil, 422); code != "required" {
		t.Errorf("shipping without a tracking number: %s", code)
	}
	store.act(o.ID, "advance", m{"tracking": "1Z999"}, 204)
	store.act(o.ID, "advance", nil, 204)
	if v := boss.open(o.ID); v.Order.Status != "done" || *v.Order.Outcome != "repaired" || len(v.Actions) != 0 {
		t.Errorf("finished: %+v", v)
	}

	var cases struct {
		Items []struct {
			Status string
			Photos []struct{ ID int64 }
		}
	}
	boss.do("GET", "/api/cases", nil, 200, &cases)
	if len(cases.Items) != 1 || cases.Items[0].Status != "review" || len(cases.Items[0].Photos) != 2 {
		t.Fatalf("cases = %+v", cases)
	}
	tc.do("POST", fmt.Sprintf("/api/cases/%d/review", o.ID), m{"status": "approved"}, 403, nil)
	w.as("maker").do("POST", fmt.Sprintf("/api/cases/%d/review", o.ID), m{"status": "approved"}, 403, nil)
	boss.do("POST", fmt.Sprintf("/api/cases/%d/review", o.ID), m{"status": "approved"}, 204, nil)
	// A closed device can come back, and is recognised.
	var back numbered
	cs.do("POST", "/api/orders", w.order("ALPHA", "ca", "mail", "SN-1", w.today()), 200, &back)
	if v := cs.open(back.ID); v.Order.Cover != "warranty" {
		t.Errorf("cover = %s", v.Order.Cover)
	}
}

func TestInspectorCannotBeRepairer(t *testing.T) {
	w := setup(t)
	id := w.user("boss", "center_manager", "sz", 0)
	w.user("chief", "country_manager", "cn", 0)
	boss := w.as("boss")
	var o numbered
	boss.do("POST", "/api/orders", w.order("BETA", "sz", "onsite", "", w.today()), 200, &o)
	if v := boss.open(o.ID); v.Order.Serial != "ID-BETA-000001" || !strings.HasPrefix(o.Number, "CN-") {
		t.Errorf("internal ID %s, number %s", v.Order.Serial, o.Number)
	}
	boss.assign(o.ID, id, 204)
	boss.act(o.ID, "advance", nil, 204)
	boss.record(o.ID, "BETA", 204)
	boss.photo(o.ID, "before", 200)
	boss.photo(o.ID, "after", 200)
	boss.act(o.ID, "advance", nil, 204)
	if code := boss.act(o.ID, "advance", nil, 409); code != "own_work" {
		t.Errorf("got %s", code)
	}
	w.as("chief").act(o.ID, "advance", nil, 204)
}

func TestMakersSeeOnlyTheirOwn(t *testing.T) {
	w := setup(t)
	tech := w.user("tech", "technician", "ca", 0)
	w.user("a", "maker_returns", "", w.pid["ALPHA-maker"])
	w.user("b", "maker_view", "", w.pid["BETA-maker"])
	admin, a, b, tc := w.as("admin"), w.as("a"), w.as("b"), w.as("tech")
	ids, pics := map[string]numbered{}, map[string]int64{}
	for _, p := range []string{"ALPHA", "BETA"} {
		serial := map[string]string{"ALPHA": "SN-ALPHA", "BETA": ""}[p]
		var o numbered
		admin.do("POST", "/api/orders", w.order(p, "ca", "mail", serial, "2020-01-01"), 200, &o)
		admin.act(o.ID, "advance", nil, 204)
		admin.assign(o.ID, tech, 204)
		tc.act(o.ID, "advance", nil, 204)
		admin.do("PUT", fmt.Sprintf("/api/orders/%d/quote", o.ID), m{"version": admin.open(o.ID).Order.Version, "amount": 98765}, 204, nil)
		tc.record(o.ID, p, 204)
		pics[p] = tc.photo(o.ID, "before", 200)
		ids[p] = o
	}
	var ra, rb numbered
	ret := func(p string) m {
		return m{"org_id": w.org["ca"], "product_id": w.pid[p], "reason": "fault", "resolution": "repair"}
	}
	a.do("POST", "/api/returns", ret("ALPHA"), 200, &ra)
	admin.do("POST", "/api/returns", ret("BETA"), 200, &rb)

	// Whatever one maker opens, nothing about the other maker, the customer,
	// the price or our staff may appear.
	for _, c := range []struct {
		who    *client
		other  string
		hidden []string
	}{{a, "BETA", []string{"BETA", rb.Number, ids["BETA"].Number}}, {b, "ALPHA", []string{"ALPHA", ra.Number, ids["ALPHA"].Number}}} {
		mine := map[string]string{"BETA": "ALPHA", "ALPHA": "BETA"}[c.other]
		for _, path := range []string{"/api/catalog", "/api/orders", "/api/orders?q=" + c.other, "/api/orders?q=Private", "/api/orders?q=555-0100", "/api/returns", "/api/cases", "/api/summary",
			fmt.Sprintf("/api/orders/%d", ids[mine].ID)} {
			status, body := c.who.raw("GET", path, "", nil)
			if status != 200 {
				t.Errorf("%s = %d", path, status)
			}
			for _, s := range append(c.hidden, "Private Person", "555-0100", "Secret Street", "98765", "name of admin") {
				if strings.Contains(string(body), s) {
					t.Errorf("%s shows %q to another maker: %s", path, s, body)
				}
			}
		}
		c.who.do("GET", fmt.Sprintf("/api/orders/%d", ids[c.other].ID), nil, 404, nil)
		c.who.do("GET", fmt.Sprintf("/api/photos/%d", pics[c.other]), nil, 404, nil)
		if status, _ := c.who.raw("GET", fmt.Sprintf("/api/photos/%d", pics[mine]), "", nil); status != 200 {
			t.Errorf("own photo = %d", status)
		}
		var found struct{ Total int }
		c.who.do("GET", "/api/orders?q=Private", nil, 200, &found)
		if found.Total != 0 {
			t.Error("a maker can search by customer name")
		}
		// Nothing but adding a return is open to makers.
		for _, path := range []string{"/api/orgs", "/api/users", "/api/roles", "/api/devices?q=555-0100"} {
			c.who.do("GET", path, nil, 403, nil)
		}
		c.who.do("POST", fmt.Sprintf("/api/orders/%d/actions", ids[mine].ID), m{"action": "advance", "version": 1}, 403, nil)
		c.who.do("PUT", fmt.Sprintf("/api/orders/%d/record", ids[mine].ID), m{"version": 1}, 403, nil)
		c.who.do("POST", "/api/orders", w.order(mine, "ca", "mail", "X-1", w.today()), 403, nil)
		c.who.photo(ids[mine].ID, "after", 403)
	}

	b.do("POST", "/api/returns", ret("BETA"), 403, nil) // view only
	b.do("GET", "/api/returns/centers", nil, 403, nil)
	if code := a.do("POST", "/api/returns", ret("BETA"), 422, nil); code != "invalid" {
		t.Errorf("return for another maker's product: %s", code)
	}
	in := ret("ALPHA")
	in["order_number"] = ids["BETA"].Number
	if code := a.do("POST", "/api/returns", in, 422, nil); code != "order_not_found" {
		t.Errorf("return linked to another maker's order: %s", code)
	}
	a.do("POST", fmt.Sprintf("/api/returns/%d/actions", ra.ID), m{"action": "approve", "version": 1}, 403, nil)
}

// The database itself must refuse, even if a query forgets its conditions.
func TestRowLevelSecurity(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	var o numbered
	w.as("admin").do("POST", "/api/orders", w.order("ALPHA", "ca", "mail", "SN-9", "2020-01-01"), 200, &o)
	for q, want := range map[string]int{"555 0100": 1, "0100": 1, "sn-9": 1, "0101": 0, "SN-0100": 0} {
		var found []struct{ Serial string }
		w.as("admin").do("GET", "/api/devices?q="+url.QueryEscape(q), nil, 200, &found)
		if len(found) != want {
			t.Errorf("lookup %q found %d devices, want %d", q, len(found), want)
		}
	}
	tables := []string{"makers", "products", "fault_codes", "customers", "devices", "work_orders", "order_events"}
	count := func(maker, orgs, table string) (n int) {
		w.must(pgx.BeginFunc(ctx, w.d.Pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `select set_config('role','aftersales_app',true), set_config('app.user_id', $3, true), set_config('app.maker_id', $1, true), set_config('app.org_ids', $2, true)`,
				maker, orgs, map[bool]string{true: "", false: "1"}[maker == "" && orgs == ""]); err != nil {
				return err
			}
			return tx.QueryRow(ctx, "select count(*) from "+table).Scan(&n)
		}))
		return
	}
	for _, table := range tables {
		if n := count("", "", table); n != 0 {
			t.Errorf("%s shows %d rows without a scope", table, n)
		}
	}
	beta := fmt.Sprint(w.pid["BETA-maker"])
	for _, table := range []string{"customers", "devices", "work_orders", "order_events"} {
		if n := count(beta, "", table); n != 0 {
			t.Errorf("%s shows %d rows to another maker", table, n)
		}
	}
	if n := count("", fmt.Sprintf("{%d}", w.org["tx"]), "work_orders"); n != 0 {
		t.Error("another center sees the order")
	}
	if n := count("", fmt.Sprintf("{%d}", w.org["ca"]), "work_orders"); n != 1 {
		t.Error("the center does not see its order")
	}
}

func TestOrganizationTree(t *testing.T) {
	w := setup(t)
	w.user("us", "country_manager", "us", 0)
	w.user("ca", "center_manager", "ca", 0)
	admin, us := w.as("admin"), w.as("us")
	parent := w.org["ca"]
	for i := range 12 { // no fixed number of levels
		var out struct {
			ID   int64
			Path []int64
		}
		us.do("POST", "/api/orgs", m{"parent_id": parent, "kind": "team", "name": fmt.Sprint("level ", i)}, 200, &out)
		if len(out.Path) != i+4 {
			t.Fatalf("path = %v", out.Path)
		}
		parent = out.ID
	}
	us.do("POST", "/api/orgs", m{"parent_id": w.org["cn"], "kind": "team", "name": "x"}, 404, nil)
	move := func(c *client, id, to int64, want int) string {
		return c.do("POST", fmt.Sprintf("/api/orgs/%d/move", id), m{"parent_id": to}, want, nil)
	}
	if code := move(admin, w.org["us"], parent, 409); code != "move_into_self" {
		t.Errorf("got %s", code)
	}
	move(us, w.org["ca"], w.org["cn"], 404)
	move(us, w.org["us"], w.org["ca"], 403)

	var o numbered
	admin.do("POST", "/api/orders", w.order("ALPHA", "ca", "mail", "SN-1", "2020-01-01"), 200, &o)
	off := m{"kind": "center", "name": "ca", "active": false}
	admin.do("PUT", fmt.Sprintf("/api/orgs/%d", w.org["ca"]), off, 409, nil)
	move(admin, w.org["ca"], w.org["cn"], 204)
	us.do("GET", fmt.Sprintf("/api/orders/%d", o.ID), nil, 404, nil) // access follows the tree
	w.as("ca").open(o.ID)
	var past, wrong bool
	w.must(w.d.Pool.QueryRow(context.Background(), `select $1 = any (org_path) from work_orders`, w.org["us"]).Scan(&past))
	w.must(w.d.Pool.QueryRow(context.Background(), `select exists (select 1 from org_units c join org_units p on p.id = c.parent_id where c.path <> p.path || c.id)`).Scan(&wrong))
	if !past || wrong {
		t.Errorf("history kept: %v, broken paths: %v", past, wrong)
	}
}

func TestAccounts(t *testing.T) {
	w := setup(t)
	w.user("us", "country_manager", "us", 0)
	other := w.user("cn", "country_manager", "cn", 0)
	admin, us := w.as("admin"), w.as("us")
	var roles []struct {
		ID   int64
		Code string
	}
	us.do("GET", "/api/roles", nil, 200, &roles)
	role := map[string]int64{}
	for _, r := range roles {
		role[r.Code] = r.ID
	}
	acc := func(login, r, org string) m {
		return m{"login": login, "name": login, "active": true, "assignments": []m{{"role_id": role[r], "org_id": w.org[org]}}}
	}
	us.do("POST", "/api/users", acc("x", "technician", "sz"), 403, nil) // another country
	us.do("POST", "/api/users", acc("x", "hq_admin", "us"), 403, nil)   // more than they hold
	us.do("PUT", fmt.Sprintf("/api/users/%d", other), acc("cn", "technician", "ca"), 403, nil)
	us.do("POST", fmt.Sprintf("/api/users/%d/password", other), nil, 403, nil)
	bad := acc("x", "maker_view", "hq")
	admin.do("POST", "/api/users", bad, 422, nil) // a staff account with a maker role
	bad["maker_id"] = w.pid["ALPHA-maker"]
	admin.do("POST", "/api/users", bad, 422, nil)
	bad["assignments"] = []m{{"role_id": role["maker_view"]}}
	us.do("POST", "/api/users", bad, 403, nil)
	admin.do("POST", "/api/users", bad, 200, nil)

	var made struct {
		ID       int64
		Password string
	}
	us.do("POST", "/api/users", acc("New.Tech", "technician", "ca"), 200, &made)
	us.do("POST", "/api/users", acc("new.tech", "technician", "ca"), 409, nil)
	jar, _ := cookiejar.New(nil)
	c := &client{w, &http.Client{Jar: jar}}
	c.do("GET", "/api/orders", nil, 401, nil)
	c.do("POST", "/api/login", m{"login": "new.tech", "password": made.Password}, 204, nil)
	if code := c.do("GET", "/api/orders", nil, 403, nil); code != "password_change_required" {
		t.Errorf("got %s", code)
	}
	c.do("POST", "/api/me/password", m{"current": made.Password, "new": "short"}, 422, nil)
	c.do("POST", "/api/me/password", m{"current": made.Password, "new": password}, 204, nil)
	c.do("GET", "/api/orders", nil, 200, nil)
	off := acc("new.tech", "technician", "ca")
	off["active"] = false
	us.do("PUT", fmt.Sprintf("/api/users/%d", made.ID), off, 204, nil)
	c.do("GET", "/api/orders", nil, 401, nil) // signed out at once

	for range 8 {
		c.do("POST", "/api/login", m{"login": "cn", "password": "wrong"}, 401, nil)
	}
	c.do("POST", "/api/login", m{"login": "cn", "password": password}, 401, nil) // locked for a while
}

func TestReturnBecomesRepair(t *testing.T) {
	w := setup(t)
	w.user("a", "maker_returns", "", w.pid["ALPHA-maker"])
	admin, a := w.as("admin"), w.as("a")
	var x, o numbered
	a.do("POST", "/api/returns", m{"org_id": w.org["tx"], "product_id": w.pid["ALPHA"], "reason": "fault", "resolution": "repair", "serial": "SN-5"}, 200, &x)
	act := func(action string, version int, extra m, want int) string {
		in := m{"action": action, "version": version}
		for k, v := range extra {
			in[k] = v
		}
		return admin.do("POST", fmt.Sprintf("/api/returns/%d/actions", x.ID), in, want, nil)
	}
	in := w.order("ALPHA", "tx", "mail", "SN-5", w.today())
	in["return_id"] = x.ID
	admin.do("POST", "/api/orders", in, 409, nil) // not approved yet
	act("approve", 1, nil, 204)
	act("approve", 1, nil, 409)
	admin.do("POST", "/api/orders", in, 200, &o)
	act("ship", 3, m{"tracking": "1Z1"}, 204)
	act("receive", 4, nil, 409) // follows the order now
	admin.act(o.ID, "advance", nil, 204)
	var list struct {
		Items []struct {
			Status      string
			OrderNumber string `json:"order_number"`
		}
	}
	a.do("GET", "/api/returns", nil, 200, &list)
	if list.Items[0].Status != "received" || list.Items[0].OrderNumber != o.Number {
		t.Errorf("return = %+v", list.Items[0])
	}
	var own numbered
	admin.do("POST", "/api/returns", m{"org_id": w.org["tx"], "product_id": w.pid["ALPHA"], "reason": "fault", "resolution": "repair"}, 200, &own)
	if code := admin.do("POST", fmt.Sprintf("/api/returns/%d/actions", own.ID), m{"action": "approve", "version": 1}, 409, nil); code != "own_request" {
		t.Errorf("got %s", code)
	}
}
