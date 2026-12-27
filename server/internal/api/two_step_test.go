package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"aftersales/internal/photos"
)

// code does what an authenticator app does, for the given number of steps from now.
func code(t *testing.T, key string, ahead int64) string {
	t.Helper()
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(key)
	if err != nil {
		t.Fatal(err)
	}
	h := hmac.New(sha1.New, secret)
	binary.Write(h, binary.BigEndian, time.Now().Unix()/30+ahead)
	sum := h.Sum(nil)
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[sum[19]&15:])&0x7fffffff)%1_000_000)
}

func (c *client) login(name, code string, want int) string {
	c.t.Helper()
	return c.do("POST", "/api/login", m{"login": name, "password": password, "code": code}, want, nil)
}

func (c *client) link(current string) (key string, recovery []string) {
	c.t.Helper()
	var start struct{ Key, URI string }
	c.do("POST", "/api/me/two-step", m{"password": password, "code": current}, 200, &start)
	if e := c.do("POST", "/api/me/two-step/confirm", m{"code": "000"}, 422, nil); e != "bad_code" {
		c.t.Fatalf("wrong code gave %q", e)
	}
	var done struct {
		Codes []string `json:"recovery_codes"`
	}
	// The previous step, so that the current code is still unused at sign-in.
	c.do("POST", "/api/me/two-step/confirm", m{"code": code(c.t, start.Key, -1)}, 200, &done)
	if len(done.Codes) != 10 {
		c.t.Fatalf("got %d recovery codes", len(done.Codes))
	}
	return start.Key, done.Codes
}

func TestTwoStepSignIn(t *testing.T) {
	w := setup(t)
	id := w.user("tech", "technician", "ca", 0)
	c, elsewhere := w.as("tech"), w.as("tech")
	if e := c.do("POST", "/api/me/two-step", m{"password": "wrong"}, 422, nil); e != "wrong_password" {
		t.Fatalf("wrong password gave %q", e)
	}
	key, recovery := c.link("")
	c.do("GET", "/api/me", nil, 200, nil)
	elsewhere.do("GET", "/api/me", nil, 401, nil)

	if e := elsewhere.login("tech", "", 401); e != "code_required" {
		t.Fatalf("no code gave %q", e)
	}
	now := code(t, key, 0)
	elsewhere.login("tech", now, 204)
	if e := elsewhere.login("tech", now, 401); e != "bad_code" {
		t.Fatalf("a code worked twice: %q", e)
	}
	elsewhere.login("tech", recovery[0], 204)
	if e := elsewhere.login("tech", recovery[0], 401); e != "bad_code" {
		t.Fatalf("a recovery code worked twice: %q", e)
	}

	// Moving to a new phone needs a code from the old one, and replaces every recovery code.
	if e := c.do("POST", "/api/me/two-step", m{"password": password}, 422, nil); e != "bad_code" {
		t.Fatalf("replaced without a code: %q", e)
	}
	key, fresh := c.link(recovery[1])
	elsewhere.login("tech", recovery[2], 401)
	elsewhere.login("tech", fresh[0], 204)

	// Knowing the password does not let anybody keep guessing codes.
	for range 8 {
		elsewhere.login("tech", "123", 401)
		elsewhere.login("tech", "", 401)
	}
	if e := elsewhere.login("tech", code(t, key, 0), 401); e != "bad_login" {
		t.Fatalf("not locked after eight wrong codes: %q", e)
	}
	w.exec(`update users set locked_until = null where id = $1`, id)

	// A manager can clear it, but not for an account outside their reach.
	w.user("texas", "center_manager", "tx", 0)
	w.user("boss", "center_manager", "ca", 0)
	path := fmt.Sprintf("/api/users/%d/two-step/reset", id)
	w.as("texas").do("POST", path, nil, 403, nil)
	w.as("boss").do("POST", path, nil, 204, nil)
	elsewhere.do("GET", "/api/me", nil, 401, nil)
	elsewhere.login("tech", "", 204)

	var plain bool
	w.must(w.d.Pool.QueryRow(context.Background(), `select exists (select 1 from audit_log where before::text like '%'||$1||'%' or after::text like '%'||$1||'%')`, key).Scan(&plain))
	if plain {
		t.Fatal("the secret is in the audit log")
	}
}

func TestStaffMustLinkAnApp(t *testing.T) {
	w := setup(t)
	w.user("maker", "maker_view", "", w.pid["ALPHA-maker"])
	srv := httptest.NewServer(New(Config{DB: w.d, Store: photos.Dir(t.TempDir()), Key: make([]byte, 32), RequireTwoStep: true}))
	t.Cleanup(srv.Close)
	w.url = srv.URL
	a := w.as("admin")
	if e := a.do("GET", "/api/orders", nil, 403, nil); e != "two_step_required" {
		t.Fatalf("got %q", e)
	}
	a.link("")
	a.do("GET", "/api/orders", nil, 200, nil)
	w.as("maker").do("GET", "/api/orders", nil, 200, nil)
}

func TestAppsUseAToken(t *testing.T) {
	w := setup(t)
	id := w.user("tech", "technician", "ca", 0)
	c := &client{w, &http.Client{}}
	var out struct{ Token string }
	c.do("POST", "/api/login", m{"login": "tech", "password": password, "app": true}, 200, &out)
	get := func() int {
		req, _ := http.NewRequest("GET", w.url+"/api/me", nil)
		req.Header.Set("Authorization", "Bearer "+out.Token)
		res, err := c.http.Do(req)
		w.must(err)
		res.Body.Close()
		if len(res.Cookies()) > 0 {
			t.Fatal("an app got a cookie")
		}
		return res.StatusCode
	}
	if got := get(); got != 200 {
		t.Fatalf("token gave %d", got)
	}
	var days float64
	w.must(w.d.Pool.QueryRow(context.Background(), `select extract(epoch from expires_at - now()) / 86400 from sessions where user_id = $1`, id).Scan(&days))
	if days < 29 || days > 30 {
		t.Fatalf("lasts %v days", days)
	}
	w.exec(`update users set active = false where id = $1`, id)
	if got := get(); got != 401 {
		t.Fatalf("a disabled account got %d", got)
	}
}
