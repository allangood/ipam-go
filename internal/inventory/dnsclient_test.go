package inventory

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"ipam/internal/adguard"
)

func clientEnv(t *testing.T) *testEnv {
	e := newTestEnv(t)
	e.dns.rewrites = []adguard.Rewrite{
		{Domain: "nas.lan", Answer: "192.168.1.50"},
		{Domain: "printer.example.com", Answer: "192.168.1.60"},
		{Domain: "proxy.lan", Answer: "nas.lan"},
		{Domain: "*.dev.lan", Answer: "192.168.1.70"},
	}
	return e
}

func TestSyncDNSClientCreates(t *testing.T) {
	e := clientEnv(t)
	res, err := e.svc.SyncDNSClient(ctx, adguard.Rewrite{Domain: "NAS.lan", Answer: "192.168.1.50"})
	if err != nil || res.Action != "created" || res.Name != "nas" {
		t.Fatalf("got %+v, %v", res, err)
	}
	c := e.dns.clients[0]
	if c.Name != "nas" || !slices.Equal(c.IDs, []string{"192.168.1.50"}) || string(c.Raw["use_global_settings"]) != "true" {
		t.Fatalf("client %+v", c)
	}
	if got := e.changeActions(t); !slices.Contains(got, "adguard.client-add:ok") {
		t.Fatalf("change log %v", got)
	}
	// Names outside the configured domain are kept whole.
	res, err = e.svc.SyncDNSClient(ctx, adguard.Rewrite{Domain: "printer.example.com", Answer: "192.168.1.60"})
	if err != nil || res.Name != "printer.example.com" {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestSyncDNSClientRenamesByIPAndKeepsSettings(t *testing.T) {
	e := clientEnv(t)
	e.dns.clients = []adguard.PersistentClient{{
		Name: "old-name", IDs: []string{"aa:bb:cc:dd:ee:ff", "192.168.1.50"},
		Raw: map[string]json.RawMessage{"use_global_settings": json.RawMessage("false"), "upstreams": json.RawMessage(`["1.1.1.1"]`)},
	}}
	res, err := e.svc.SyncDNSClient(ctx, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.50"})
	if err != nil || res.Action != "updated" || res.Name != "nas" {
		t.Fatalf("got %+v, %v", res, err)
	}
	c := e.dns.clients[0]
	if c.Name != "nas" || len(c.IDs) != 2 || string(c.Raw["use_global_settings"]) != "false" || string(c.Raw["upstreams"]) != `["1.1.1.1"]` {
		t.Fatalf("client %+v", c)
	}
	if got := e.changeActions(t); !slices.Contains(got, "adguard.client-update:ok") {
		t.Fatalf("change log %v", got)
	}
}

func TestSyncDNSClientAddsIPToClientWithSameName(t *testing.T) {
	e := clientEnv(t)
	e.dns.clients = []adguard.PersistentClient{{Name: "nas", IDs: []string{"aa:bb:cc:dd:ee:ff"}}}
	res, err := e.svc.SyncDNSClient(ctx, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.50"})
	if err != nil || res.Action != "updated" {
		t.Fatalf("got %+v, %v", res, err)
	}
	if ids := e.dns.clients[0].IDs; !slices.Equal(ids, []string{"aa:bb:cc:dd:ee:ff", "192.168.1.50"}) {
		t.Fatalf("ids %v", ids)
	}
}

func TestSyncDNSClientAlreadyInSync(t *testing.T) {
	e := clientEnv(t)
	e.dns.clients = []adguard.PersistentClient{{Name: "nas", IDs: []string{"192.168.1.50"}}}
	res, err := e.svc.SyncDNSClient(ctx, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.50"})
	if err != nil || res.Action != "unchanged" {
		t.Fatalf("got %+v, %v", res, err)
	}
	if slices.Contains(e.dns.calls, "UpdateClient") || slices.Contains(e.dns.calls, "AddClient") {
		t.Fatalf("calls %v", e.dns.calls)
	}
}

func TestSyncDNSClientNameClash(t *testing.T) {
	e := clientEnv(t)
	e.dns.clients = []adguard.PersistentClient{
		{Name: "laptop", IDs: []string{"192.168.1.50"}},
		{Name: "nas", IDs: []string{"192.168.1.99"}},
	}
	_, err := e.svc.SyncDNSClient(ctx, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.50"})
	wantErr[*ValidationError](t, err)
	if slices.Contains(e.dns.calls, "UpdateClient") {
		t.Fatal("client was changed")
	}
}

func TestSyncDNSClientRejects(t *testing.T) {
	e := clientEnv(t)
	_, err := e.svc.SyncDNSClient(ctx, adguard.Rewrite{Domain: "gone.lan", Answer: "192.168.1.1"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing rewrite: %v", err)
	}
	_, err = e.svc.SyncDNSClient(ctx, adguard.Rewrite{Domain: "proxy.lan", Answer: "nas.lan"})
	wantErr[*ValidationError](t, err)
	_, err = e.svc.SyncDNSClient(ctx, adguard.Rewrite{Domain: "*.dev.lan", Answer: "192.168.1.70"})
	wantErr[*ValidationError](t, err)
	if len(e.dns.clients) != 0 {
		t.Fatal("client was created")
	}
}

func TestSyncDNSClientFailures(t *testing.T) {
	e := clientEnv(t)
	e.dns.fail["ListClients"] = errors.New("down")
	_, err := e.svc.SyncDNSClient(ctx, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.50"})
	wantErr[*UnavailableError](t, err)

	delete(e.dns.fail, "ListClients")
	e.dns.fail["AddClient"] = errors.New("boom")
	_, err = e.svc.SyncDNSClient(ctx, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.50"})
	wantErr[*StepError](t, err)
	if got := e.changeActions(t); !slices.Contains(got, "adguard.client-add:error") {
		t.Fatalf("change log %v", got)
	}
}

// A client found by name has a stale IP: the stale IP is replaced, other identifiers stay.
func TestSyncDNSClientReplacesStaleIP(t *testing.T) {
	e := clientEnv(t)
	e.dns.clients = []adguard.PersistentClient{{Name: "nas", IDs: []string{"aa:bb:cc:dd:ee:ff", "192.168.1.40", "fd00::40", "10.0.0.0/8"}}}
	res, err := e.svc.SyncDNSClient(ctx, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.50"})
	if err != nil || res.Action != "updated" {
		t.Fatalf("got %+v, %v", res, err)
	}
	want := []string{"aa:bb:cc:dd:ee:ff", "192.168.1.50", "fd00::40", "10.0.0.0/8"}
	if ids := e.dns.clients[0].IDs; !slices.Equal(ids, want) {
		t.Fatalf("ids %v, want %v", ids, want)
	}
}

// Two rewrites for one name share one client: syncing one keeps the other's IP.
func TestSyncDNSClientKeepsIPsOfSameName(t *testing.T) {
	e := clientEnv(t)
	e.dns.rewrites = append(e.dns.rewrites, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.51"})
	e.dns.clients = []adguard.PersistentClient{{Name: "nas", IDs: []string{"192.168.1.50", "192.168.1.40"}}}
	if _, err := e.svc.SyncDNSClient(ctx, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.51"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"192.168.1.50", "192.168.1.51"}
	if ids := e.dns.clients[0].IDs; !slices.Equal(ids, want) {
		t.Fatalf("ids %v, want %v", ids, want)
	}
}
