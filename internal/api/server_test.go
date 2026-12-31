package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"ipam/internal/adguard"
	"ipam/internal/auth"
	"ipam/internal/inventory"
	"ipam/internal/kea"
	"ipam/internal/store"
)

type stubKea struct{ gotHW, config string }

func (k *stubKea) Leases(context.Context) ([]kea.Lease, error)                    { return nil, nil }
func (k *stubKea) Reservations(context.Context, int64) ([]kea.Reservation, error) { return nil, nil }
func (k *stubKea) GetReservation(_ context.Context, _ int64, hw string) (*kea.Reservation, error) {
	k.gotHW = hw
	return nil, nil
}
func (k *stubKea) AddReservation(context.Context, kea.Reservation) error    { return nil }
func (k *stubKea) UpdateReservation(context.Context, kea.Reservation) error { return nil }
func (k *stubKea) DeleteReservation(context.Context, int64, string) error   { return nil }
func (k *stubKea) ConfigGet(context.Context) (json.RawMessage, error) {
	if k.config != "" {
		return json.RawMessage(k.config), nil
	}
	return json.RawMessage(`{}`), nil
}
func (k *stubKea) SubnetUpdate(context.Context, json.RawMessage) error { return nil }
func (k *stubKea) ConfigWrite(context.Context) error                   { return nil }
func (k *stubKea) Subnets(context.Context) ([]kea.Subnet, error)       { return nil, nil }
func (k *stubKea) Version(context.Context) (string, error)             { return "3.2.1", nil }

type stubDNS struct{}

func (stubDNS) Status(context.Context) (string, error)                                { return "v1.0.3", nil }
func (stubDNS) ListRewrites(context.Context) ([]adguard.Rewrite, error)               { return nil, nil }
func (stubDNS) AddRewrite(context.Context, adguard.Rewrite) error                     { return nil }
func (stubDNS) DeleteRewrite(context.Context, adguard.Rewrite) error                  { return nil }
func (stubDNS) UpdateRewrite(context.Context, adguard.Rewrite, adguard.Rewrite) error { return nil }
func (stubDNS) ListClients(context.Context) ([]adguard.PersistentClient, error)       { return nil, nil }
func (stubDNS) AddClient(context.Context, adguard.PersistentClient) error             { return nil }
func (stubDNS) UpdateClient(context.Context, string, adguard.PersistentClient) error  { return nil }

type testServer struct {
	h   http.Handler
	kea *stubKea
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	k := &stubKea{}
	inv := inventory.New(inventory.Options{Store: st, Kea: k, DNS: stubDNS{}, ScannerError: "test", Domain: "lan", BackupDir: t.TempDir()})
	a, err := auth.New(st, "admin", "pw")
	if err != nil {
		t.Fatal(err)
	}
	static := fstest.MapFS{
		"index.html":    {Data: []byte("<html>app</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	return &testServer{h: New(inv, a, static), kea: k}
}

func (ts *testServer) do(t *testing.T, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, req)
	return rec
}

func (ts *testServer) login(t *testing.T) *http.Cookie {
	t.Helper()
	rec := ts.do(t, "POST", "/api/login", `{"username":"admin","password":"pw"}`, nil)
	if rec.Code != 200 {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func TestLoginFlow(t *testing.T) {
	ts := newTestServer(t)
	if rec := ts.do(t, "POST", "/api/login", `{"username":"admin","password":"wrong"}`, nil); rec.Code != 401 {
		t.Fatalf("wrong password: %d", rec.Code)
	}
	if rec := ts.do(t, "GET", "/api/me", "", nil); rec.Code != 401 {
		t.Fatalf("no cookie: %d", rec.Code)
	}
	c := ts.login(t)
	rec := ts.do(t, "GET", "/api/me", "", c)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"dnsDomain":"lan"`) || !strings.Contains(rec.Body.String(), `"user":"admin"`) {
		t.Fatalf("me: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, "POST", "/api/logout", `{}`, c); rec.Code != 200 {
		t.Fatalf("logout: %d", rec.Code)
	}
	if rec := ts.do(t, "GET", "/api/me", "", c); rec.Code != 401 {
		t.Fatalf("after logout: %d", rec.Code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	ts := newTestServer(t)
	for i := 0; i < 5; i++ {
		ts.do(t, "POST", "/api/login", `{"username":"admin","password":"wrong"}`, nil)
	}
	if rec := ts.do(t, "POST", "/api/login", `{"username":"admin","password":"pw"}`, nil); rec.Code != 429 {
		t.Fatalf("want 429, got %d", rec.Code)
	}
}

func TestWritesMustBeJSON(t *testing.T) {
	ts := newTestServer(t)
	c := ts.login(t)
	req := httptest.NewRequest("POST", "/api/login", strings.NewReader("username=admin"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, req)
	if rec.Code != 415 {
		t.Fatalf("form post: %d", rec.Code)
	}
	if rec := ts.do(t, "DELETE", "/api/subnets/1", "", c); rec.Code != 415 {
		t.Fatalf("delete without JSON content type: %d", rec.Code)
	}
}

func TestSubnetValidationIs400(t *testing.T) {
	ts := newTestServer(t)
	c := ts.login(t)
	rec := ts.do(t, "POST", "/api/subnets", `{"cidr":"192.168.1.5/24"}`, c)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "did you mean 192.168.1.0/24") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, "POST", "/api/subnets", `{"cidr":`, c); rec.Code != 400 {
		t.Fatalf("broken JSON: %d", rec.Code)
	}
	rec = ts.do(t, "POST", "/api/subnets", `{"cidr":"192.168.1.0/24","name":"LAN"}`, c)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"cidr":"192.168.1.0/24"`) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, "GET", "/api/subnets/abc/ipmap", "", c); rec.Code != 400 {
		t.Fatalf("bad id: %d", rec.Code)
	}
}

func TestMACPathParamIsUnescaped(t *testing.T) {
	ts := newTestServer(t)
	c := ts.login(t)
	rec := ts.do(t, "PUT", "/api/reservations/1/aa%3Abb%3Acc%3Add%3Aee%3Aff", `{"expectedIpAddress":"192.168.1.5","ipAddress":"192.168.1.6"}`, c)
	if rec.Code != 404 || ts.kea.gotHW != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("got %d, Kea saw %q", rec.Code, ts.kea.gotHW)
	}
}

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		err    error
		status int
		want   []string
	}{
		{&inventory.ValidationError{Msg: "bad mac"}, 400, []string{`"error":"bad mac"`}},
		{&inventory.ConflictError{Msg: "changed"}, 409, []string{`"error":"changed"`}},
		{inventory.ErrNotFound, 404, []string{`"error":"not found"`}},
		{&inventory.ConfirmError{Warnings: []string{"in pool"}}, 422, []string{`"warnings":["in pool"]`, "confirmation required"}},
		{&inventory.StepError{Step: "save Kea config", Err: errors.New("disk full")}, 502, []string{`"step":"save Kea config"`, `"detail":"disk full"`, `"error":"save Kea config failed"`}},
		{&inventory.UnavailableError{Msg: "Kea request failed"}, 503, []string{`"error":"Kea request failed"`}},
		{errors.New("boom"), 500, []string{`"error":"internal error"`, `"detail":"boom"`}},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		writeError(rec, c.err)
		if rec.Code != c.status {
			t.Errorf("%v: status %d, want %d", c.err, rec.Code, c.status)
		}
		for _, w := range c.want {
			if !strings.Contains(rec.Body.String(), w) {
				t.Errorf("%v: body %s lacks %s", c.err, rec.Body, w)
			}
		}
	}
}

func TestSPAAndUnknownAPI(t *testing.T) {
	ts := newTestServer(t)
	if rec := ts.do(t, "GET", "/dhcp", "", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "app") {
		t.Fatalf("client route: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, "GET", "/assets/app.js", "", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "console.log") {
		t.Fatalf("asset: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, "GET", "/api/nope", "", nil); rec.Code != 404 || !strings.Contains(rec.Body.String(), "no such API endpoint") {
		t.Fatalf("unknown API path: %d %s", rec.Code, rec.Body)
	}
}

func TestScanUnavailableIs503(t *testing.T) {
	ts := newTestServer(t)
	c := ts.login(t)
	ts.do(t, "POST", "/api/subnets", `{"cidr":"192.168.1.0/24"}`, c)
	rec := ts.do(t, "POST", "/api/subnets/1/scan", `{}`, c)
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), "scanning is unavailable") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestNoDirectoryListingAndMethodNotAllowed(t *testing.T) {
	ts := newTestServer(t)
	for _, p := range []string{"/assets/", "/assets", "/index.html", "/"} {
		rec := ts.do(t, "GET", p, "", nil)
		if rec.Code != 200 || rec.Body.String() != "<html>app</html>" {
			t.Errorf("%s: %d %q", p, rec.Code, rec.Body)
		}
	}
	if rec := ts.do(t, "GET", "/assets/app.js", "", nil); rec.Body.String() != "console.log(1)" {
		t.Errorf("asset: %q", rec.Body)
	}
	rec := ts.do(t, "PATCH", "/api/login", `{}`, nil)
	if rec.Code != 405 || !strings.Contains(rec.Body.String(), `"error":"method not allowed"`) {
		t.Errorf("405: %d %s", rec.Code, rec.Body)
	}
}

func TestSyncDNSClientRoute(t *testing.T) {
	ts := newTestServer(t)
	c := ts.login(t)
	// The stub has no rewrites, so the route answers 404 after decoding the body.
	if rec := ts.do(t, "POST", "/api/dns/client", `{"domain":"nas.lan","answer":"192.168.1.50"}`, c); rec.Code != 404 {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, "POST", "/api/dns/client", `{"domain":`, c); rec.Code != 400 {
		t.Fatalf("broken JSON: %d", rec.Code)
	}
}

func TestChangelogQueryParams(t *testing.T) {
	ts := newTestServer(t)
	c := ts.login(t)
	rec := ts.do(t, "GET", "/api/changelog?q=x&result=error&sort=action&order=asc", "", c)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"total":0`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, "GET", "/api/changelog?sort=details", "", c); rec.Code != 400 {
		t.Fatalf("bad sort: %d %s", rec.Code, rec.Body)
	}
}

func TestSubnetSettingsRoutes(t *testing.T) {
	ts := newTestServer(t)
	const path = "/api/kea/subnets/1/settings"
	if rec := ts.do(t, "GET", path, "", nil); rec.Code != 401 {
		t.Fatalf("no session: %d", rec.Code)
	}
	c := ts.login(t)
	if rec := ts.do(t, "GET", path, "", c); rec.Code != 404 {
		t.Fatalf("unknown subnet: %d", rec.Code)
	}
	ts.kea.config = `{"Dhcp4":{"valid-lifetime":7200,"subnet4":[{"id":1,"subnet":"10.0.0.0/24","pools":[]}]}}`
	rec := ts.do(t, "GET", path, "", c)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"cidr":"10.0.0.0/24"`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, "PUT", path, `{"expectedFingerprint":"old"}`, c); rec.Code != 409 {
		t.Fatalf("conflict: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, "PUT", path, `{"pools":`, c); rec.Code != 400 {
		t.Fatalf("broken JSON: %d", rec.Code)
	}
	if rec := ts.do(t, "GET", "/api/kea/subnets/abc/settings", "", c); rec.Code != 400 {
		t.Fatalf("bad id: %d", rec.Code)
	}
}
