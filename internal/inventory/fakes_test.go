package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ipam/internal/adguard"
	"ipam/internal/kea"
	"ipam/internal/scanner"
	"ipam/internal/store"
)

var ctx = context.Background()

var testNow = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

// fakeKea behaves like Kea for the commands the app uses. fail[method] makes that method return the error.
type fakeKea struct {
	mu           sync.Mutex
	subnets      []kea.Subnet
	reservations map[int64][]kea.Reservation
	leases       []kea.Lease
	fail         map[string]error
	noUpdate     bool
	calls        []string
	config       string
	sentSubnets  []string          // raw subnet4-update bodies
	hook         map[string]func() // runs inside the named call, before it acts (lock held)
}

func newFakeKea() *fakeKea {
	return &fakeKea{
		subnets: []kea.Subnet{{ID: 1, CIDR: "192.168.1.0/24", Pools: []kea.Pool{
			{Start: netip.MustParseAddr("192.168.1.100"), End: netip.MustParseAddr("192.168.1.200")},
		}}},
		reservations: map[int64][]kea.Reservation{1: {}},
		fail:         map[string]error{},
		hook:         map[string]func(){},
		config:       `{"Dhcp4":{"subnet4":[]},"hash":"x"}`,
	}
}

func (f *fakeKea) record(name string) error {
	f.calls = append(f.calls, name)
	err := f.fail[name]
	if h := f.hook[name]; h != nil {
		h()
	}
	return err
}

// live fails like a real HTTP client does once the caller's context is cancelled.
func live(ctx context.Context) error { return ctx.Err() }

func (f *fakeKea) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *fakeKea) find(subnetID int64, hw string) int {
	for i, r := range f.reservations[subnetID] {
		if r.HWAddress == hw {
			return i
		}
	}
	return -1
}

func (f *fakeKea) Version(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("Version"); err != nil {
		return "", err
	}
	return "3.2.1", nil
}

func (f *fakeKea) Leases(context.Context) ([]kea.Lease, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("Leases"); err != nil {
		return nil, err
	}
	return slices.Clone(f.leases), nil
}

func (f *fakeKea) Subnets(context.Context) ([]kea.Subnet, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("Subnets"); err != nil {
		return nil, err
	}
	return slices.Clone(f.subnets), nil
}

func (f *fakeKea) Reservations(_ context.Context, subnetID int64) ([]kea.Reservation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("Reservations"); err != nil {
		return nil, err
	}
	rs, ok := f.reservations[subnetID]
	if !ok {
		return nil, &kea.Error{Command: "reservation-get-all", Result: 1,
			Text: fmt.Sprintf("IPv4 subnet with ID of '%d' is not configured", subnetID)}
	}
	return slices.Clone(rs), nil
}

func (f *fakeKea) GetReservation(_ context.Context, subnetID int64, hw string) (*kea.Reservation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("GetReservation"); err != nil {
		return nil, err
	}
	i := f.find(subnetID, hw)
	if i < 0 {
		return nil, nil
	}
	r := f.reservations[subnetID][i]
	return &r, nil
}

func (f *fakeKea) AddReservation(ctx context.Context, r kea.Reservation) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := live(ctx); err != nil {
		return err
	}
	if err := f.record("AddReservation"); err != nil {
		return err
	}
	if f.find(r.SubnetID, r.HWAddress) >= 0 {
		return &kea.Error{Command: "reservation-add", Result: 1, Text: "host has already been added"}
	}
	f.reservations[r.SubnetID] = append(f.reservations[r.SubnetID], r)
	return nil
}

func (f *fakeKea) UpdateReservation(ctx context.Context, r kea.Reservation) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := live(ctx); err != nil {
		return err
	}
	if err := f.record("UpdateReservation"); err != nil {
		return err
	}
	if f.noUpdate {
		return &kea.Error{Command: "reservation-update", Result: 2, Text: "'reservation-update' command not supported."}
	}
	i := f.find(r.SubnetID, r.HWAddress)
	if i < 0 {
		return &kea.Error{Command: "reservation-update", Result: 1, Text: "host not found"}
	}
	f.reservations[r.SubnetID][i] = r
	return nil
}

func (f *fakeKea) DeleteReservation(ctx context.Context, subnetID int64, hw string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := live(ctx); err != nil {
		return err
	}
	if err := f.record("DeleteReservation"); err != nil {
		return err
	}
	i := f.find(subnetID, hw)
	if i < 0 {
		return kea.ErrNotFound
	}
	f.reservations[subnetID] = slices.Delete(f.reservations[subnetID], i, i+1)
	return nil
}

func (f *fakeKea) ConfigGet(context.Context) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ConfigGet"); err != nil {
		return nil, err
	}
	return json.RawMessage(f.config), nil
}

func (f *fakeKea) ConfigWrite(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := live(ctx); err != nil {
		return err
	}
	return f.record("ConfigWrite")
}

func decodeNumbers(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	return d.Decode(v)
}

// SubnetUpdate replaces the subnet in config. Like Kea, it refuses reservations and keeps the existing ones.
func (f *fakeKea) SubnetUpdate(ctx context.Context, subnet json.RawMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := live(ctx); err != nil {
		return err
	}
	f.sentSubnets = append(f.sentSubnets, string(subnet))
	if err := f.record("SubnetUpdate"); err != nil {
		return err
	}
	var in, cfg map[string]any
	if err := decodeNumbers(subnet, &in); err != nil {
		return err
	}
	if _, ok := in["reservations"]; ok {
		return &kea.Error{Command: "subnet4-update", Result: 1, Text: "must not specify host reservations with 'subnet4-update'."}
	}
	if err := decodeNumbers([]byte(f.config), &cfg); err != nil {
		return err
	}
	dhcp := cfg["Dhcp4"].(map[string]any)
	lists := []any{dhcp["subnet4"]}
	if nets, ok := dhcp["shared-networks"].([]any); ok {
		for _, n := range nets {
			lists = append(lists, n.(map[string]any)["subnet4"])
		}
	}
	for _, l := range lists {
		subs, _ := l.([]any)
		for i, s := range subs {
			old := s.(map[string]any)
			if fmt.Sprint(old["id"]) != fmt.Sprint(in["id"]) {
				continue
			}
			if rs, ok := old["reservations"]; ok {
				in["reservations"] = rs
			}
			subs[i] = in
			b, err := json.Marshal(cfg)
			f.config = string(b)
			return err
		}
	}
	return kea.ErrNotFound
}

// fakeDNS behaves like AdGuard Home: it accepts duplicates and ignores deletes of missing rewrites.
type fakeDNS struct {
	mu       sync.Mutex
	rewrites []adguard.Rewrite
	clients  []adguard.PersistentClient
	fail     map[string]error
	calls    []string
	hook     func() // runs after UpdateRewrite/DeleteRewrite
}

func (f *fakeDNS) record(name string) error {
	f.calls = append(f.calls, name)
	if f.hook != nil && (name == "UpdateRewrite" || name == "DeleteRewrite") {
		defer f.hook()
	}
	return f.fail[name]
}

func (f *fakeDNS) Status(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("Status"); err != nil {
		return "", err
	}
	return "v1.0.3", nil
}

func (f *fakeDNS) ListRewrites(context.Context) ([]adguard.Rewrite, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ListRewrites"); err != nil {
		return nil, err
	}
	return slices.Clone(f.rewrites), nil
}

func (f *fakeDNS) AddRewrite(_ context.Context, r adguard.Rewrite) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("AddRewrite"); err != nil {
		return err
	}
	f.rewrites = append(f.rewrites, adguard.Rewrite{Domain: r.Domain, Answer: r.Answer})
	return nil
}

func (f *fakeDNS) DeleteRewrite(_ context.Context, r adguard.Rewrite) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("DeleteRewrite"); err != nil {
		return err
	}
	for i, e := range f.rewrites {
		if e.Domain == r.Domain && e.Answer == r.Answer {
			f.rewrites = slices.Delete(f.rewrites, i, i+1)
			break
		}
	}
	return nil
}

func (f *fakeDNS) UpdateRewrite(_ context.Context, old, new adguard.Rewrite) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("UpdateRewrite"); err != nil {
		return err
	}
	for i, e := range f.rewrites {
		if e.Domain == old.Domain && e.Answer == old.Answer {
			f.rewrites[i] = adguard.Rewrite{Domain: new.Domain, Answer: new.Answer, Enabled: new.Enabled}
			return nil
		}
	}
	return errors.New("rewrite not found")
}

func (f *fakeDNS) ListClients(context.Context) ([]adguard.PersistentClient, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ListClients"); err != nil {
		return nil, err
	}
	return slices.Clone(f.clients), nil
}

// AddClient and UpdateClient refuse a name another client already has, like AdGuard.
func (f *fakeDNS) AddClient(_ context.Context, c adguard.PersistentClient) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("AddClient"); err != nil {
		return err
	}
	for _, e := range f.clients {
		if e.Name == c.Name {
			return errors.New("client already exists")
		}
	}
	f.clients = append(f.clients, c)
	return nil
}

func (f *fakeDNS) UpdateClient(_ context.Context, oldName string, c adguard.PersistentClient) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("UpdateClient"); err != nil {
		return err
	}
	at := -1
	for i, e := range f.clients {
		if e.Name == c.Name && e.Name != oldName {
			return errors.New("client already exists")
		}
		if e.Name == oldName {
			at = i
		}
	}
	if at < 0 {
		return errors.New("client not found")
	}
	f.clients[at] = c
	return nil
}

func (f *fakeDNS) has(domain, answer string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.rewrites {
		if e.Domain == domain && e.Answer == answer {
			return true
		}
	}
	return false
}

// fakeSweeper returns results inside the swept prefix. If gate is set, Sweep waits for it to close.
type fakeSweeper struct {
	mu      sync.Mutex
	results []scanner.Result
	err     error
	calls   int
	gate    chan struct{}
}

func (f *fakeSweeper) Sweep(_ context.Context, p netip.Prefix) ([]scanner.Result, error) {
	f.mu.Lock()
	f.calls++
	gate, results, err := f.gate, f.results, f.err
	f.mu.Unlock()
	if gate != nil {
		<-gate
	}
	if err != nil {
		return nil, err
	}
	var out []scanner.Result
	for _, r := range results {
		if p.Contains(r.IP) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeSweeper) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type testEnv struct {
	svc       *Service
	kea       *fakeKea
	dns       *fakeDNS
	sweep     *fakeSweeper
	st        *store.Store
	backupDir string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := &testEnv{
		kea:       newFakeKea(),
		dns:       &fakeDNS{fail: map[string]error{}},
		sweep:     &fakeSweeper{},
		st:        st,
		backupDir: filepath.Join(t.TempDir(), "kea-backups"),
	}
	e.svc = New(Options{
		Store: st, Kea: e.kea, DNS: e.dns, Sweeper: e.sweep,
		Domain: "lan", BackupDir: e.backupDir, BackupKeep: 3,
		Now: func() time.Time { return testNow },
	})
	return e
}

func (e *testEnv) changeActions(t *testing.T) []string {
	t.Helper()
	cs, _, err := e.st.ListChanges(ctx, store.ChangeQuery{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i := len(cs) - 1; i >= 0; i-- { // oldest first
		out = append(out, cs[i].Action+":"+cs[i].Result)
	}
	return out
}

func wantErr[T error](t *testing.T, err error) T {
	t.Helper()
	var target T
	if !errors.As(err, &target) {
		t.Fatalf("want %T, got %T: %v", target, err, err)
	}
	return target
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

func ptr[T any](v T) *T { return &v }
