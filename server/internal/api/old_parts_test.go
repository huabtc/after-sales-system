package api

import (
	"fmt"
	"testing"
)

func TestOldPartsAndScrap(t *testing.T) {
	w := setup(t)
	tech := w.user("tech", "technician", "ca", 0)
	w.user("keeper", "warehouse", "ca", 0)
	w.user("boss", "center_manager", "ca", 0)
	w.user("other", "center_manager", "tx", 0)
	admin, keeper, boss, other, c := w.as("admin"), w.as("keeper"), w.as("boss"), w.as("other"), w.as("tech")
	fuse, glue := w.part("FUSE", "part", w.pid["ALPHA"]), w.part("GLUE", "consumable")
	ca := w.org["ca"]
	for _, p := range []int64{fuse, glue} {
		keeper.do("POST", "/api/stock/receive", m{"org_id": ca, "part_id": p, "quantity": 10}, 204, nil)
	}

	var o numbered
	admin.do("POST", "/api/orders", w.order("ALPHA", "ca", "onsite", "SN-1", w.today()), 200, &o)
	admin.assign(o.ID, tech, 204)
	c.act(o.ID, "advance", nil, 204)
	c.record(o.ID, "ALPHA", 204)
	c.photo(o.ID, "before", 200)
	c.photo(o.ID, "after", 200)
	path := fmt.Sprintf("/api/orders/%d", o.ID)
	send := func(sub string, in m, want int) string {
		t.Helper()
		in["version"] = admin.open(o.ID).Order.Version
		return c.do("POST", path+sub, in, want, nil)
	}
	use := func(part int64, n, want int) string {
		t.Helper()
		return send("/parts", m{"part_id": part, "org_id": ca, "condition": "new", "quantity": n}, want)
	}
	old := func(n int, status, note string, want int) string {
		t.Helper()
		return send("/old-parts", m{"part_id": fuse, "quantity": n, "status": status, "note": note}, want)
	}
	use(glue, 1, 204) // consumables leave nothing behind
	use(fuse, 4, 204)
	if e := c.act(o.ID, "advance", nil, 409); e != "needs_old_parts" {
		t.Error(e)
	}
	old(1, "scrapped", "", 422)
	old(1, "absent", "", 422)
	old(1, "absent", "was missing", 204)
	if e := old(4, "judge", "", 422); e != "more_than_used" {
		t.Error(e)
	}
	old(2, "judge", "", 204)
	if e := c.act(o.ID, "advance", nil, 409); e != "needs_old_parts" {
		t.Error(e)
	}
	old(1, "judge", "", 204)
	if e := use(fuse, -1, 409); e != "old_part_first" {
		t.Error(e)
	}
	var detail struct {
		Old []struct {
			ID       int64
			Quantity int
		} `json:"old_parts"`
	}
	c.do("GET", path, nil, 200, &detail)
	if len(detail.Old) != 3 {
		t.Fatalf("old parts: %+v", detail.Old)
	}
	send(fmt.Sprintf("/old-parts/%d/void", detail.Old[0].ID), m{}, 204)
	use(fuse, -1, 204)
	c.act(o.ID, "advance", nil, 204)
	old(1, "judge", "", 409)

	// The keeper decides; refurbished parts are counted apart from new ones.
	two, one := detail.Old[1].ID, detail.Old[2].ID
	decide := func(c *client, id int64, from, action, note string, want int) string {
		t.Helper()
		return c.do("POST", fmt.Sprintf("/api/old-parts/%d/actions", id), m{"from": from, "action": action, "note": note}, want, nil)
	}
	decide(c, two, "judge", "refurb", "", 403)
	decide(other, two, "judge", "refurb", "", 404)
	decide(keeper, two, "judge", "stock", "", 409)
	decide(keeper, two, "judge", "refurb", "", 204)
	if e := decide(keeper, two, "judge", "supplier", "", 409); e != "stale" {
		t.Error(e)
	}
	decide(keeper, two, "refurb", "stock", "", 204)
	var list struct {
		Items []struct {
			Condition string
			Quantity  int
		}
	}
	keeper.do("GET", fmt.Sprintf("/api/stock?org_id=%d&q=FUSE", ca), nil, 200, &list)
	if len(list.Items) != 2 || list.Items[0].Quantity != 7 || list.Items[1].Condition != "refurb" || list.Items[1].Quantity != 2 {
		t.Errorf("stock: %+v", list.Items)
	}
	keeper.do("PUT", "/api/stock/minimum", m{"org_id": ca, "part_id": fuse, "minimum": 9}, 204, nil)
	low := func(want int) {
		t.Helper()
		var out struct{ Total int }
		if keeper.do("GET", "/api/stock?low=1", nil, 200, &out); out.Total != want {
			t.Errorf("low: %d, want %d", out.Total, want)
		}
	}
	low(0) // 7 new and 2 refurbished

	type scrap struct {
		ID     int64
		Status string
		Mine   bool
	}
	last := func(c *client) scrap {
		t.Helper()
		var out struct{ Items []scrap }
		c.do("GET", "/api/scraps", nil, 200, &out)
		if len(out.Items) == 0 {
			return scrap{}
		}
		return out.Items[0]
	}
	review := func(c *client, id int64, status, note string, want int) string {
		t.Helper()
		return c.do("POST", fmt.Sprintf("/api/scraps/%d/review", id), m{"status": status, "note": note}, want, nil)
	}
	decide(keeper, one, "judge", "scrap", "", 422)
	decide(keeper, one, "judge", "scrap", "burnt", 204)
	if s := last(other); s.ID != 0 {
		t.Error("another center sees scrap")
	}
	review(boss, last(boss).ID, "rejected", "try again", 204)
	decide(keeper, one, "judge", "scrap", "really burnt", 204) // back to a decision, then asked again
	review(boss, last(boss).ID, "approved", "", 204)
	if e := decide(keeper, one, "scrapped", "refurb", "", 409); e != "not_allowed_now" {
		t.Error(e)
	}

	// Stock leaves only when somebody else approves.
	ask := func(c *client, n int, want int) string {
		t.Helper()
		return c.do("POST", "/api/scraps", m{"org_id": ca, "source": "stock", "part_id": fuse, "condition": "new", "quantity": n, "reason": "damp", "loss": 500}, want, nil)
	}
	ask(c, 1, 403)
	if e := ask(boss, 8, 409); e != "not_enough_stock" {
		t.Error(e)
	}
	ask(boss, 3, 200)
	id := last(boss).ID
	if e := review(boss, id, "approved", "", 409); e != "own_scrap" {
		t.Error(e)
	}
	review(keeper, id, "approved", "", 403)
	if n := keeper.quantity("ca", "FUSE"); n != 7 {
		t.Errorf("before approval: %d", n)
	}
	keeper.do("POST", fmt.Sprintf("/api/scraps/%d/dispose", id), m{"note": "x"}, 409, nil)
	review(admin, id, "approved", "", 204)
	review(admin, id, "approved", "", 409)
	if n := keeper.quantity("ca", "FUSE"); n != 4 {
		t.Errorf("after approval: %d", n)
	}
	low(1)
	keeper.do("POST", fmt.Sprintf("/api/scraps/%d/dispose", id), m{"note": "recycler"}, 204, nil)

	keeper.do("POST", "/api/scraps", m{"org_id": ca, "source": "product", "order_number": "US-999999", "reason": "beyond repair"}, 422, nil)
	keeper.do("POST", "/api/scraps", m{"org_id": ca, "source": "product", "order_number": o.Number, "reason": "beyond repair"}, 200, nil)
	if s := last(keeper); !s.Mine || s.Status != "requested" {
		t.Errorf("product scrap: %+v", s)
	}
	w.sums()
}
