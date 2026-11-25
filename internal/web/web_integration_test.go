//go:build integration

package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/clicks"
	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/config"
	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/store"
	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/testdb"
)

type harness struct {
	t   *testing.T
	app *fiber.App
	st  *store.Store
	rec *clicks.Recorder
}

func newHarness(t *testing.T, schema string, mutate func(*config.Config)) *harness {
	st := testdb.Fresh(t, schema)
	cfg, err := config.Load(func(k string) (string, bool) {
		return map[string]string{"DATABASE_URL": "unused", "BASE_URL": "https://sho.rt"}[k], k == "DATABASE_URL" || k == "BASE_URL"
	})
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(&cfg)
	}
	rec := clicks.New(st, testdb.Quiet, 64, 16)
	t.Cleanup(func() { _ = rec.Close(context.Background()) })
	app, err := New(Deps{Config: cfg, Store: st, Clicks: rec, Log: testdb.Quiet})
	if err != nil {
		t.Fatal(err)
	}
	return &harness{t: t, app: app, st: st, rec: rec}
}

func (h *harness) do(req *http.Request) (*http.Response, string) {
	h.t.Helper()
	if req.Host == "" || req.Host == "example.com" {
		req.Host = "sho.rt"
	}
	resp, err := h.app.Test(req, 5000)
	if err != nil {
		h.t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

func (h *harness) jsonReq(method, path, body string, headers ...string) (*http.Response, map[string]any) {
	h.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, raw := h.do(req)
	var out map[string]any
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return resp, out
}

func TestHealth(t *testing.T) {
	h := newHarness(t, "it_web_health", nil)
	resp, body := h.do(httptest.NewRequest("GET", "/health", nil))
	if resp.StatusCode != 200 || !strings.Contains(body, `"db":"ok"`) || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("health %d %s", resp.StatusCode, body)
	}

	// A closed pool makes the check fail with 503.
	pool := testdb.Pool(t, "it_web_health")
	pool.Close()
	app, err := New(Deps{Config: config.Config{BrandName: "x", BrandPrimary: "#000000", RateLimitPerMinute: 5}, Store: &store.Store{Pool: pool}, Clicks: h.rec, Log: testdb.Quiet})
	if err != nil {
		t.Fatal(err)
	}
	r, _ := app.Test(httptest.NewRequest("GET", "/health", nil))
	b, _ := io.ReadAll(r.Body)
	if r.StatusCode != 503 || !strings.Contains(string(b), `"db":"error"`) {
		t.Fatalf("closed pool: %d %s", r.StatusCode, b)
	}
}

func TestAPIFlow(t *testing.T) {
	h := newHarness(t, "it_web_api", nil)
	resp, created := h.jsonReq("POST", "/api/links", `{"url":"https://example.com/page?a=1","alias":"Launch"}`)
	if resp.StatusCode != 201 {
		t.Fatalf("create %d %v", resp.StatusCode, created)
	}
	token, _ := created["editToken"].(string)
	if created["shortUrl"] != "https://sho.rt/Launch" || len(token) != 64 || created["qrUrl"] != "https://sho.rt/links/Launch/qr.png" {
		t.Fatalf("create response %v", created)
	}

	// Redirect records a click asynchronously.
	req := httptest.NewRequest("GET", "/Launch", nil)
	req.Header.Set("Referer", "https://www.github.com/MSNS-DEV")
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0")
	req.Header.Set("CF-IPCountry", "nl")
	r, _ := h.do(req)
	if r.StatusCode != 302 || r.Header.Get("Location") != "https://example.com/page?a=1" {
		t.Fatalf("redirect %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	waitFor(t, func() bool { return h.rec.Written() >= 1 })

	_, stats := h.jsonReq("GET", "/api/links/Launch", "")
	if stats["totalClicks"].(float64) != 1 {
		t.Fatalf("stats %v", stats)
	}
	ref := stats["topReferrers"].([]any)[0].(map[string]any)
	br := stats["browsers"].([]any)[0].(map[string]any)
	co := stats["countries"].([]any)[0].(map[string]any)
	if ref["key"] != "github.com" || br["key"] != "Firefox" || co["key"] != "NL" || len(stats["daily"].([]any)) != 14 {
		t.Fatalf("breakdowns %v %v %v", ref, br, co)
	}

	// QR code is a PNG.
	r, body := h.do(httptest.NewRequest("GET", "/links/Launch/qr.png", nil))
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/png" || !strings.HasPrefix(body, "\x89PNG") {
		t.Fatalf("qr %d %s", r.StatusCode, r.Header.Get("Content-Type"))
	}

	// Management needs the right token.
	if r, _ := h.jsonReq("PATCH", "/api/links/Launch", `{"disabled":true}`); r.StatusCode != 401 {
		t.Fatalf("no token: %d", r.StatusCode)
	}
	if r, _ := h.jsonReq("PATCH", "/api/links/Launch", `{"disabled":true}`, "X-Edit-Token", strings.Repeat("0", 64)); r.StatusCode != 403 {
		t.Fatalf("bad token: %d", r.StatusCode)
	}
	if r, _ := h.jsonReq("PATCH", "/api/links/Launch", `{}`, "X-Edit-Token", token); r.StatusCode != 422 {
		t.Fatalf("missing field: %d", r.StatusCode)
	}
	if r, out := h.jsonReq("PATCH", "/api/links/Launch", `{"disabled":true}`, "X-Edit-Token", token); r.StatusCode != 200 || out["disabled"] != true {
		t.Fatalf("disable: %d %v", r.StatusCode, out)
	}
	if r, body := h.do(httptest.NewRequest("GET", "/Launch", nil)); r.StatusCode != 410 || !strings.Contains(body, "Link disabled") {
		t.Fatalf("disabled redirect: %d", r.StatusCode)
	}
	if r, _ := h.jsonReq("PATCH", "/api/links/Launch", `{"disabled":false}`, "X-Edit-Token", token); r.StatusCode != 200 {
		t.Fatalf("enable: %d", r.StatusCode)
	}
	if r, _ := h.jsonReq("DELETE", "/api/links/Launch", "", "X-Edit-Token", token); r.StatusCode != 204 {
		t.Fatalf("delete: %d", r.StatusCode)
	}
	if r, _ := h.do(httptest.NewRequest("GET", "/Launch", nil)); r.StatusCode != 404 {
		t.Fatalf("after delete: %d", r.StatusCode)
	}
	if r, out := h.jsonReq("GET", "/api/links/Launch", ""); r.StatusCode != 404 || out["error"] == nil {
		t.Fatalf("api after delete: %d %v", r.StatusCode, out)
	}
}

func TestAPIValidation(t *testing.T) {
	h := newHarness(t, "it_web_validation", nil)
	cases := []struct {
		body   string
		status int
		field  string
	}{
		{`{"url":"ftp://example.com"}`, 422, "url"},
		{`{"url":"https://sho.rt/loop"}`, 422, "url"},
		{`{"url":"https://example.com","alias":"api"}`, 422, "alias"},
		{`{"url":"https://example.com","alias":"a b"}`, 422, "alias"},
		{`{"url":`, 400, ""},
	}
	for _, c := range cases {
		r, out := h.jsonReq("POST", "/api/links", c.body)
		if r.StatusCode != c.status || (c.field != "" && out["field"] != c.field) {
			t.Errorf("%s: %d %v", c.body, r.StatusCode, out)
		}
	}
	if r, _ := h.jsonReq("POST", "/api/links", `{"url":"https://example.com","alias":"dupe"}`); r.StatusCode != 201 {
		t.Fatal("first alias")
	}
	if r, out := h.jsonReq("POST", "/api/links", `{"url":"https://example.com","alias":"DUPE"}`); r.StatusCode != 409 || out["field"] != "alias" {
		t.Fatalf("duplicate alias: %d %v", r.StatusCode, out)
	}
	req := httptest.NewRequest("POST", "/api/links", strings.NewReader("url=https://example.com"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if r, _ := h.do(req); r.StatusCode != 415 {
		t.Fatalf("form body on JSON API: %d", r.StatusCode)
	}
	// Generated codes.
	r, out := h.jsonReq("POST", "/api/links", `{"url":"https://example.com/generated"}`)
	if r.StatusCode != 201 || len(out["code"].(string)) != 7 {
		t.Fatalf("generated: %d %v", r.StatusCode, out)
	}
}

func form(path string, v url.Values) *http.Request {
	req := httptest.NewRequest("POST", path, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func TestHTMLFlow(t *testing.T) {
	h := newHarness(t, "it_web_html", nil)
	r, body := h.do(httptest.NewRequest("GET", "/", nil))
	if r.StatusCode != 200 || !strings.Contains(body, "Shorten a link") || !strings.Contains(body, "--brand-primary:#06b6d4") {
		t.Fatalf("home %d", r.StatusCode)
	}
	csp := r.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "frame-ancestors 'none'") || r.Header.Get("X-Content-Type-Options") != "nosniff" || r.Header.Get("Referrer-Policy") == "" {
		t.Fatalf("security headers missing: %v", r.Header)
	}

	r, body = h.do(form("/links", url.Values{"url": {"not a url"}}))
	if r.StatusCode != 422 || !strings.Contains(body, `aria-invalid="true"`) || !strings.Contains(body, "url-error") {
		t.Fatalf("invalid form %d", r.StatusCode)
	}

	r, body = h.do(form("/links", url.Values{"url": {"https://example.com/html"}, "alias": {"html-flow"}}))
	if r.StatusCode != 201 || !strings.Contains(body, "https://sho.rt/html-flow") || !strings.Contains(body, "/links/html-flow/qr.png") {
		t.Fatalf("create form %d", r.StatusCode)
	}
	token := between(body, `id="edit-token" type="text" readonly value="`, `"`)
	if len(token) != 64 {
		t.Fatalf("token not rendered: %q", token)
	}

	r, body = h.do(httptest.NewRequest("GET", "/links/html-flow", nil))
	if r.StatusCode != 200 || !strings.Contains(body, "Clicks per day") || strings.Count(body, `class="bar"`) != 14 {
		t.Fatalf("stats page %d", r.StatusCode)
	}

	r, body = h.do(form("/links/html-flow/manage", url.Values{"action": {"disable"}, "token": {"wrong"}}))
	if r.StatusCode != 403 || !strings.Contains(body, "does not match") {
		t.Fatalf("wrong token %d", r.StatusCode)
	}
	r, _ = h.do(form("/links/html-flow/manage", url.Values{"action": {"disable"}, "token": {token}}))
	if r.StatusCode != 303 || r.Header.Get("Location") != "/links/html-flow?updated=disabled" {
		t.Fatalf("disable %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	_, body = h.do(httptest.NewRequest("GET", "/links/html-flow?updated=disabled", nil))
	if !strings.Contains(body, "The link is disabled") || !strings.Contains(body, "Enable link") {
		t.Fatal("disabled notice missing")
	}
	r, body = h.do(form("/links/html-flow/manage", url.Values{"action": {"delete"}, "token": {token}}))
	if r.StatusCode != 200 || !strings.Contains(body, "Link deleted") {
		t.Fatalf("delete %d", r.StatusCode)
	}
	if r, _ := h.do(httptest.NewRequest("GET", "/links/html-flow", nil)); r.StatusCode != 404 {
		t.Fatalf("stats after delete %d", r.StatusCode)
	}
	if r, _ := h.do(httptest.NewRequest("GET", "/static/app.css", nil)); r.StatusCode != 200 {
		t.Fatalf("static %d", r.StatusCode)
	}
	if r, _ := h.do(httptest.NewRequest("GET", "/no/such/page", nil)); r.StatusCode != 404 {
		t.Fatalf("unknown page %d", r.StatusCode)
	}
}

func TestRateLimit(t *testing.T) {
	h := newHarness(t, "it_web_ratelimit", func(c *config.Config) { c.RateLimitPerMinute = 3 })
	for i := 0; i < 3; i++ {
		if r, _ := h.jsonReq("POST", "/api/links", `{"url":"https://example.com/`+string(rune('a'+i))+`"}`); r.StatusCode != 201 {
			t.Fatalf("request %d: %d", i, r.StatusCode)
		}
	}
	r, out := h.jsonReq("POST", "/api/links", `{"url":"https://example.com/z"}`)
	if r.StatusCode != 429 || out["error"] == nil {
		t.Fatalf("4th request: %d %v", r.StatusCode, out)
	}
	// Reads are not limited.
	if r, _ := h.do(httptest.NewRequest("GET", "/", nil)); r.StatusCode != 200 {
		t.Fatalf("home after limit: %d", r.StatusCode)
	}
}

func TestDerivedOriginAndOwnHostBlock(t *testing.T) {
	h := newHarness(t, "it_web_origin", func(c *config.Config) { c.BaseURL = "" })
	req := httptest.NewRequest("POST", "/api/links", bytes.NewBufferString(`{"url":"https://example.com"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Host = "links.example.net"
	r, body := h.do(req)
	if r.StatusCode != 201 || !strings.Contains(body, `"shortUrl":"http://links.example.net/`) {
		t.Fatalf("derived origin: %d %s", r.StatusCode, body)
	}
	req = httptest.NewRequest("POST", "/api/links", bytes.NewBufferString(`{"url":"https://links.example.net/x"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Host = "links.example.net"
	if r, _ := h.do(req); r.StatusCode != 422 {
		t.Fatalf("own host not blocked: %d", r.StatusCode)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func between(s, start, end string) string {
	i := strings.Index(s, start)
	if i < 0 {
		return ""
	}
	s = s[i+len(start):]
	j := strings.Index(s, end)
	if j < 0 {
		return ""
	}
	return s[:j]
}
