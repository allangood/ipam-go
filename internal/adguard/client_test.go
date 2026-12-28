package adguard

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

type call struct {
	Method, Path, Body string
}

func fakeAdGuard(t *testing.T, handle func(c call) (int, string)) (*Client, *[]call) {
	t.Helper()
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "admin" || p != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		b, _ := io.ReadAll(r.Body)
		c := call{r.Method, r.URL.Path, string(b)}
		calls = append(calls, c)
		status, body := handle(c)
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL+"/", "admin", "secret", 2*time.Second), &calls
}

func TestStatus(t *testing.T) {
	c, calls := fakeAdGuard(t, func(call) (int, string) { return 200, `{"version":"v1.0.3","running":true}` })
	v, err := c.Status(ctx)
	if err != nil || v != "v1.0.3" {
		t.Fatalf("got %q, %v", v, err)
	}
	if (*calls)[0].Path != "/control/status" {
		t.Fatalf("path %s", (*calls)[0].Path)
	}
}

func TestAuthFailure(t *testing.T) {
	c, _ := fakeAdGuard(t, func(call) (int, string) { return 200, "" })
	c.pass = "wrong"
	_, err := c.Status(ctx)
	if err == nil || !strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("want auth error, got %v", err)
	}
}

func TestListRewrites(t *testing.T) {
	c, _ := fakeAdGuard(t, func(call) (int, string) {
		return 200, `[{"domain":"nas.lan","answer":"10.89.0.20","enabled":true},{"domain":"*.dev.lan","answer":"proxy.lan"}]`
	})
	rws, err := c.ListRewrites(ctx)
	if err != nil || len(rws) != 2 || rws[0].Domain != "nas.lan" || rws[0].Enabled == nil || !*rws[0].Enabled || rws[1].Enabled != nil {
		t.Fatalf("got %+v, %v", rws, err)
	}
	c2, _ := fakeAdGuard(t, func(call) (int, string) { return 200, `null` })
	rws, err = c2.ListRewrites(ctx)
	if err != nil || rws == nil || len(rws) != 0 {
		t.Fatalf("null list: got %#v, %v", rws, err)
	}
}

func TestAddAndDelete(t *testing.T) {
	c, calls := fakeAdGuard(t, func(call) (int, string) { return 200, "" })
	if err := c.AddRewrite(ctx, Rewrite{Domain: "nas.lan", Answer: "10.89.0.20"}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteRewrite(ctx, Rewrite{Domain: "nas.lan", Answer: "10.89.0.20"}); err != nil {
		t.Fatal(err)
	}
	got := *calls
	if got[0].Method != "POST" || got[0].Path != "/control/rewrite/add" || got[0].Body != `{"domain":"nas.lan","answer":"10.89.0.20"}` {
		t.Fatalf("add: %+v", got[0])
	}
	if got[1].Method != "POST" || got[1].Path != "/control/rewrite/delete" {
		t.Fatalf("delete: %+v", got[1])
	}
}

func TestUpdate(t *testing.T) {
	c, calls := fakeAdGuard(t, func(call) (int, string) { return 200, "" })
	err := c.UpdateRewrite(ctx, Rewrite{Domain: "nas.lan", Answer: "10.89.0.20"}, Rewrite{Domain: "nas.lan", Answer: "10.89.0.21"})
	if err != nil {
		t.Fatal(err)
	}
	var body struct{ Target, Update Rewrite }
	json.Unmarshal([]byte((*calls)[0].Body), &body)
	if (*calls)[0].Method != "PUT" || (*calls)[0].Path != "/control/rewrite/update" || body.Target.Answer != "10.89.0.20" || body.Update.Answer != "10.89.0.21" {
		t.Fatalf("update: %+v", (*calls)[0])
	}
}

func TestUpdateFallsBackToDeleteAdd(t *testing.T) {
	c, calls := fakeAdGuard(t, func(c call) (int, string) {
		if c.Path == "/control/rewrite/update" {
			return 404, "not found"
		}
		return 200, ""
	})
	err := c.UpdateRewrite(ctx, Rewrite{Domain: "nas.lan", Answer: "10.89.0.20"}, Rewrite{Domain: "nas.lan", Answer: "10.89.0.21"})
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{}
	for _, cl := range *calls {
		paths = append(paths, cl.Path)
	}
	if strings.Join(paths, ",") != "/control/rewrite/update,/control/rewrite/delete,/control/rewrite/add" {
		t.Fatalf("calls: %v", paths)
	}
}

func TestUpdateFallbackRestoresOldOnAddFailure(t *testing.T) {
	adds := 0
	c, calls := fakeAdGuard(t, func(c call) (int, string) {
		switch c.Path {
		case "/control/rewrite/update":
			return 405, ""
		case "/control/rewrite/add":
			adds++
			if adds == 1 {
				return 400, "bad answer"
			}
		}
		return 200, ""
	})
	err := c.UpdateRewrite(ctx, Rewrite{Domain: "nas.lan", Answer: "10.89.0.20"}, Rewrite{Domain: "nas.lan", Answer: "bad answer"})
	if err == nil {
		t.Fatal("expected error")
	}
	last := (*calls)[len(*calls)-1]
	if last.Path != "/control/rewrite/add" || !strings.Contains(last.Body, "10.89.0.20") {
		t.Fatalf("old rewrite not restored: %+v", last)
	}
}

func TestHTTPErrorIncludesBody(t *testing.T) {
	c, _ := fakeAdGuard(t, func(call) (int, string) { return 400, "invalid domain" })
	err := c.AddRewrite(ctx, Rewrite{Domain: "bad domain", Answer: "1.2.3.4"})
	if err == nil || !strings.Contains(err.Error(), "invalid domain") || !strings.Contains(err.Error(), "400") {
		t.Fatalf("got %v", err)
	}
}
