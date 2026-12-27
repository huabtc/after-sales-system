package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"testing"
)

type parcel struct {
	ID       int64
	Number   *string
	Tracking string
	Status   string
	Version  int
	Items    []struct {
		ID           int64
		Serial       string
		Blocked      string
		Problems     []string
		ReturnNumber *string `json:"return_number"`
	}
	Claims  []struct{ ID int64 }
	Photos  []int64
	Actions []string
}

type scanned struct {
	State, Code, Number string
	Print               bool
	Parcel              *parcel
}

// device is a scanning station: it sends its token and keeps no cookies.
type device struct {
	*world
	token string
}

func (d *device) do(method, path string, in any, want int, out any) string {
	d.t.Helper()
	body, _ := json.Marshal(in)
	req, _ := http.NewRequest(method, d.url+path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+d.token)
	res, err := http.DefaultClient.Do(req)
	d.must(err)
	defer res.Body.Close()
	var b bytes.Buffer
	b.ReadFrom(res.Body)
	if res.StatusCode != want {
		d.t.Fatalf("%s %s = %d %s, want %d", method, path, res.StatusCode, &b, want)
	}
	if out != nil {
		d.must(json.Unmarshal(b.Bytes(), out))
	}
	var e struct{ Code string }
	json.Unmarshal(b.Bytes(), &e)
	return e.Code
}

func (d *device) scan(codes ...string) (s scanned) {
	d.t.Helper()
	d.do("POST", "/api/station/scan", m{"codes": codes}, 200, &s)
	return
}

func (w *world) station(org string) *device {
	w.t.Helper()
	w.user("keeper-"+org, "warehouse", org, 0)
	var out struct{ Token string }
	w.as("admin").do("POST", "/api/stations", m{"org_id": w.org[org], "name": "dock", "login": "keeper-" + org}, 200, &out)
	return &device{w, out.Token}
}

func (c *client) parcels(query string) (out struct {
	Total int
	Items []parcel
}) {
	c.t.Helper()
	c.do("GET", "/api/parcels?"+query, nil, 200, &out)
	return
}

func (w *world) forecast(c *client, product, org, serial, tracking string) (n numbered) {
	w.t.Helper()
	c.do("POST", "/api/returns", m{"org_id": w.org[org], "product_id": w.pid[product], "reason": "fault", "resolution": "replace", "serial": serial, "tracking": tracking}, 200, &n)
	return
}

func (w *world) returnStatus(c *client, number string) string {
	w.t.Helper()
	var list struct {
		Items []struct{ Number, Status string }
	}
	c.do("GET", "/api/returns?q="+number, nil, 200, &list)
	if len(list.Items) != 1 {
		w.t.Fatalf("%s: %d returns", number, len(list.Items))
	}
	return list.Items[0].Status
}

const (
	ups1, ups2, ups3 = "1Z999AA10123456784", "1Z999AA10123456785", "1Z999AA10123456786"
)

func TestForecastParcelIsReceived(t *testing.T) {
	w := setup(t)
	w.user("a", "maker_returns", "", w.pid["ALPHA-maker"])
	admin, a, st := w.as("admin"), w.as("a"), w.station("ca")
	x := w.forecast(a, "ALPHA", "ca", "SN-1", "1z 999 aa1 01 2345 6784")

	s := st.scan("42094107", ups1) // a UPS label also carries its ZIP code
	if s.State != "waiting" || s.Print || s.Parcel.Number != nil || len(s.Parcel.Items) != 1 || s.Parcel.Items[0].Serial != "SN-1" {
		t.Fatalf("scan = %+v", s)
	}
	check := func(want int, item m) string {
		item["id"] = s.Parcel.Items[0].ID
		return st.do("POST", fmt.Sprintf("/api/station/parcels/%d/check", s.Parcel.ID), m{"version": s.Parcel.Version, "items": []m{item}}, want, nil)
	}
	if code := check(409, m{"serial": "SN-1"}); code != "return_not_approved" {
		t.Errorf("got %s", code)
	}
	admin.do("POST", fmt.Sprintf("/api/returns/%d/actions", x.ID), m{"action": "approve", "version": 1}, 204, nil)
	if got := w.returnStatus(a, x.Number); got != "transit" {
		t.Errorf("approved with a tracking number = %s", got)
	}
	if code := check(422, m{}); code != "required" {
		t.Errorf("no serial read: %s", code)
	}
	check(200, m{"serial": "sn-1"})
	if got := w.returnStatus(a, x.Number); got != "received" {
		t.Errorf("return = %s", got)
	}
	check(409, m{"serial": "SN-1"})
	if s := st.scan(ups1); s.State != "received" || s.Print {
		t.Errorf("second scan = %+v", s)
	}
}

func TestOneBoxWithSeveralReturnsAndAnOrder(t *testing.T) {
	w := setup(t)
	admin, st := w.as("admin"), w.station("ca")
	w.user("chief", "country_manager", "us", 0)
	chief := w.as("chief")
	var r [2]numbered
	for i := range r {
		r[i] = w.forecast(admin, "ALPHA", "ca", fmt.Sprint("SN-", i), ups1)
		chief.do("POST", fmt.Sprintf("/api/returns/%d/actions", r[i].ID), m{"action": "approve", "version": 1}, 204, nil)
	}
	in, o := w.order("ALPHA", "ca", "mail", "SN-9", w.today()), numbered{}
	in["tracking"] = ups1
	admin.do("POST", "/api/orders", in, 200, &o)
	s := st.scan(ups1)
	if len(s.Parcel.Items) != 3 {
		t.Fatalf("items = %+v", s.Parcel.Items)
	}
	it := s.Parcel.Items
	var out struct{ Status string }
	// The first is another machine, the second is missing, the order is as forecast.
	st.do("POST", fmt.Sprintf("/api/station/parcels/%d/check", s.Parcel.ID), m{"version": s.Parcel.Version, "extra": "a cable", "items": []m{
		{"id": it[0].ID, "serial": "SN-X"}, {"id": it[1].ID, "problems": []string{"missing"}}, {"id": it[2].ID, "serial": "SN-9"}}}, 200, &out)
	if out.Status != "problem" {
		t.Errorf("status = %s", out.Status)
	}
	if v := admin.open(o.ID); v.Order.Status != "received" {
		t.Errorf("order = %s", v.Order.Status)
	}
	p := chief.parcels("status=problem").Items[0]
	if fmt.Sprint(p.Items[0].Problems, p.Items[1].Problems, p.Items[2].Problems) != "[wrong_serial] [missing] []" {
		t.Errorf("problems = %+v", p.Items)
	}
	resolve := func(first, second string, want int) {
		t.Helper()
		chief.do("POST", fmt.Sprintf("/api/parcels/%d/resolve", p.ID), m{"version": p.Version, "note": "called the maker", "items": m{fmt.Sprint(it[0].ID): first, fmt.Sprint(it[1].ID): second}}, want, nil)
	}
	w.as("keeper-ca").do("POST", fmt.Sprintf("/api/parcels/%d/resolve", p.ID), m{"version": p.Version, "note": "x"}, 403, nil)
	resolve("accept", "accept", 422) // what is missing cannot be accepted
	if got := w.returnStatus(chief, r[0].Number); got != "transit" {
		t.Errorf("a refused decision still changed the return to %s", got)
	}
	resolve("accept", "wait", 204)
	if a, b := w.returnStatus(chief, r[0].Number), w.returnStatus(chief, r[1].Number); a != "received" || b != "transit" {
		t.Errorf("returns = %s %s", a, b)
	}
	// The missing one comes later in a box of its own.
	late := st.scan(ups2)
	admin.do("POST", fmt.Sprintf("/api/parcels/%d/link", late.Parcel.ID), m{"version": late.Parcel.Version, "number": r[1].Number}, 204, nil)
	if s := st.scan(ups2); s.State != "waiting" || len(s.Parcel.Items) != 1 {
		t.Errorf("late box = %+v", s)
	}
}

func TestUnknownParcelIsClaimed(t *testing.T) {
	w := setup(t)
	w.user("a", "maker_returns", "", w.pid["ALPHA-maker"])
	w.user("b", "maker_returns", "", w.pid["BETA-maker"])
	w.user("bv", "maker_view", "", w.pid["BETA-maker"])
	admin, a, b, bv, st, tx := w.as("admin"), w.as("a"), w.as("b"), w.as("bv"), w.station("ca"), w.station("tx")

	s := st.scan(ups1)
	if s.State != "unclaimed" || !s.Print || s.Parcel.Number == nil || *s.Parcel.Number != "EX-000001" {
		t.Fatalf("scan = %+v", s)
	}
	if again := st.scan(ups1); !again.Print || again.Parcel.ID != s.Parcel.ID {
		t.Errorf("the label did not print, so it must be asked for again: %+v", again)
	}
	st.do("POST", fmt.Sprintf("/api/station/parcels/%d/printed", s.Parcel.ID), nil, 204, nil)
	if st.scan(ups1).Print {
		t.Error("the label prints twice")
	}
	tx.do("POST", fmt.Sprintf("/api/station/parcels/%d/printed", s.Parcel.ID), nil, 404, nil) // another center

	path := fmt.Sprintf("/api/parcels/%d", s.Parcel.ID)
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	part, _ := mw.CreateFormFile("file", "box.png")
	png.Encode(part, image.NewGray(image.Rect(0, 0, 9, 9)))
	mw.Close()
	if status, body := admin.raw("POST", path+"/photos", mw.FormDataContentType(), form.Bytes()); status != 204 {
		t.Fatalf("photo = %d %s", status, body)
	}

	// Every maker finds it; only an account that may add returns can claim.
	for _, c := range []*client{a, b, bv} {
		list := c.parcels("status=unclaimed&q=ex-000001")
		if list.Total != 1 || list.Items[0].Tracking != ups1 || len(list.Items[0].Photos) != 1 {
			t.Fatalf("a maker sees %+v", list)
		}
		if status, _ := c.raw("GET", fmt.Sprintf("/api/parcel-photos/%d", list.Items[0].Photos[0]), "", nil); status != 200 {
			t.Errorf("photo = %d", status)
		}
	}
	beta := w.forecast(b, "BETA", "ca", "", "")
	bv.do("POST", path+"/claims", m{"number": beta.Number}, 403, nil)
	a.do("POST", path+"/claims", m{"number": beta.Number}, 422, nil) // another maker's return
	b.do("POST", path+"/claims", m{"number": beta.Number}, 204, nil)
	if code := b.do("POST", path+"/claims", m{"number": beta.Number}, 409, nil); code != "already_claimed" {
		t.Errorf("got %s", code)
	}
	// Adding a return with the tracking number is a claim, not proof.
	alpha := w.forecast(a, "ALPHA", "ca", "SN-7", ups1)
	if s := st.scan(ups1); s.State != "unclaimed" {
		t.Errorf("a maker took a parcel without a decision: %+v", s)
	}
	if n := len(a.parcels("").Items[0].Claims); n != 1 {
		t.Errorf("a maker sees %d claims, want its own", n)
	}
	for _, c := range []*client{a, b} {
		for action, in := range map[string]m{"link": {}, "void": {"note": "x"}, "reprint": {}, "check": {}, "resolve": {"note": "x"}} {
			c.do("POST", path+"/"+action, in, 403, nil)
		}
	}
	p := admin.parcels("status=unclaimed").Items[0]
	if len(p.Claims) != 2 {
		t.Fatalf("claims = %+v", p.Claims)
	}
	admin.do("POST", fmt.Sprintf("%s/claims/%d", path, p.Claims[0].ID), m{"version": p.Version, "accept": false}, 422, nil)
	admin.do("POST", fmt.Sprintf("%s/claims/%d", path, p.Claims[1].ID), m{"version": p.Version, "accept": true}, 204, nil)
	if n := b.parcels("").Total; n != 0 {
		t.Error("the other maker still sees a parcel that is not theirs")
	}
	if status, _ := b.raw("GET", fmt.Sprintf("/api/parcel-photos/%d", p.Photos[0]), "", nil); status != 404 {
		t.Errorf("its photo = %d", status)
	}
	if list := a.parcels(""); list.Total != 1 || *list.Items[0].Items[0].ReturnNumber != alpha.Number {
		t.Errorf("the owner sees %+v", list)
	}
	if s := st.scan(ups1); s.State != "waiting" {
		t.Errorf("claimed parcel = %s", s.State)
	}
}

func TestScanCases(t *testing.T) {
	w := setup(t)
	admin, st, tx := w.as("admin"), w.station("ca"), w.station("tx")
	if s := st.scan("EX-000001", "42094107", "https://example.com"); s.State != "ignored" {
		t.Errorf("no tracking number = %+v", s)
	}
	// An unknown format is asked about before a label prints.
	if s := st.scan("773012345678901"); s.State != "unsure" || s.Parcel != nil {
		t.Errorf("unknown format = %+v", s)
	}
	var sure scanned
	st.do("POST", "/api/station/scan", m{"codes": []string{"773012345678901"}, "confirmed": true}, 200, &sure)
	if sure.State != "unclaimed" {
		t.Errorf("confirmed = %+v", sure)
	}
	// The box went to the wrong center.
	w.forecast(admin, "ALPHA", "tx", "SN-1", ups1)
	if s := st.scan(ups1); s.State != "forward" || s.Print {
		t.Errorf("wrong center = %+v", s)
	}
	if s := tx.scan(ups1); s.State != "waiting" {
		t.Errorf("right center = %+v", s)
	}
	// Staff add the forecast after the box came.
	st.scan(ups2)
	w.forecast(admin, "ALPHA", "ca", "SN-2", ups2)
	if s := st.scan(ups2); s.State != "waiting" {
		t.Errorf("late forecast = %+v", s)
	}
	// Two cameras see the same box at once.
	var wg sync.WaitGroup
	ids := make([]int64, 6)
	for i := range ids {
		wg.Add(1)
		go func() { defer wg.Done(); ids[i] = st.scan(ups3).Parcel.ID }()
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("one box stored as %v", ids)
		}
	}
	// A wrong scan is taken back, and the box can be scanned again.
	path := fmt.Sprintf("/api/parcels/%d/void", ids[0])
	admin.do("POST", path, m{"version": 1, "note": ""}, 422, nil)
	admin.do("POST", path, m{"version": 1, "note": "test"}, 204, nil)
	if s := st.scan(ups3); s.Parcel.ID == ids[0] || s.State != "unclaimed" {
		t.Errorf("after void = %+v", s)
	}
	// The device token opens nothing else, and stops with its person or by hand.
	st.do("GET", "/api/orders", nil, 401, nil)
	(&device{w, "x"}).do("GET", "/api/station", nil, 401, nil)
	admin.do("GET", "/api/station", nil, 401, nil)
	w.exec(`update users set active = false where login = 'keeper-ca'`)
	st.do("GET", "/api/station", nil, 401, nil)
	var list []struct{ ID int64 }
	status, body := admin.raw("GET", "/api/stations", "", nil)
	if w.must(json.Unmarshal(body, &list)); status != 200 || strings.Contains(string(body), "token") {
		t.Errorf("stations = %s", body)
	}
	for _, x := range list {
		admin.do("PUT", fmt.Sprintf("/api/stations/%d", x.ID), m{"active": false}, 204, nil)
	}
	tx.do("GET", "/api/station", nil, 401, nil)
	w.as("keeper-tx").do("GET", "/api/stations", nil, 403, nil)
}
