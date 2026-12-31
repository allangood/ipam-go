# Kea Subnet Settings Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Edit a Kea subnet's pools, gateway, DNS servers, domain name and lease time from the app.

**Architecture:** `inventory` reads the subnet from `config-get` as generic JSON, edits a copy and sends it with `subnet4-update`, inside the existing backup, `config-write` and undo sequence. Two thin API routes expose it. A modal on the Subnets page edits it.

**Tech Stack:** Go 1.26, chi, React 19, Mantine 9, TanStack Query 5, Vitest, Kea 3.2.1 with `libdhcp_subnet_cmds.so`.

**Spec:** `docs/superpowers/specs/2026-12-31-kea-subnet-settings-design.md`

## Global Constraints

- Never send `reservations` in `subnet4-update`: Kea refuses it.
- Keep every subnet, pool and option field the app does not manage.
- No database changes. Kea stays the source of truth.
- All business logic goes in `internal/inventory`; handlers only decode, call and encode.
- Lease time: 60 seconds to 365 days (31536000 seconds).
- Do not tell the user that a device keeps, or loses, its address after a pool shrinks.
- User-facing messages are short plain sentences that say what to do next.
- Before each commit: `gofmt -l cmd internal web/embed.go` prints nothing and `go vet ./...` passes. For web changes, `cd web && npm test -- --run && npm run build` passes.
- Commits use Conventional Commits and end with the session's attribution lines.
- Do not touch `dev/run/` (local state) or the real Kea server.

## Review Focus

1. **Background refetch while the form is open:** the form must keep the fingerprint it was opened with, or a save could silently overwrite someone else's change. (Task 7)
2. **A new or resized pool that includes the network or broadcast address:** refuse it; leave an existing one alone. (Task 3)
3. **Kea stops answering just after a successful save:** report success, not an error. (Task 4)
4. **Pools and options in other valid formats** (`a - b`, CIDR, `1.1.1.1,8.8.8.8`): opening and saving without edits must write nothing. (Task 3)
5. **Merging two pools** (grow one over the other's old range and remove the other): must work. (Task 3)

## Files

| File | Responsibility |
|---|---|
| `internal/kea/commands.go`, `subnets.go` | `SubnetUpdate` command; exported `ParsePool` |
| `internal/inventory/subnetdoc.go` (new) | Pure JSON work: find a subnet, describe it, build the changed copy |
| `internal/inventory/subnetsettings.go` (new) | Service methods: warnings and the save sequence |
| `internal/api/handlers.go`, `server.go` | Two routes |
| `web/src/lib/subnetSettings.ts` (new) | Form state, checks and request building |
| `web/src/components/SubnetSettingsForm.tsx` (new) | The form |
| `web/src/components/SubnetSettingsModal.tsx` (new) | Loads settings, shows the form, handles reload |

One addition to the spec: `GET` also returns `hookPath`, so the read-only form can show the exact line to add. Kea's hook directory differs between the Docker image and Debian packages.

---

### Task 1: Kea client command

**Files:**
- Modify: `internal/kea/commands.go`, `internal/kea/subnets.go`, `internal/inventory/service.go`
- Modify: `internal/inventory/fakes_test.go`, `internal/api/server_test.go`
- Test: `internal/kea/client_test.go`

**Interfaces:**
- Produces: `func (c *Client) SubnetUpdate(ctx context.Context, subnet json.RawMessage) error`; `func ParsePool(s string) (Pool, error)`; `SubnetUpdate` in the `inventory.Kea` interface; a `fakeKea` that applies it to `config`; `stubKea.config`.

- [ ] **Step 1: Write the failing test** in `internal/kea/client_test.go` (add missing imports)

```go
func TestSubnetUpdate(t *testing.T) {
	reply := `[{"result":0,"text":"IPv4 subnet updated"}]`
	var got struct {
		Command   string `json:"command"`
		Arguments struct {
			Subnet4 []map[string]any `json:"subnet4"`
		} `json:"arguments"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		w.Write([]byte(reply))
	}))
	defer srv.Close()
	c := New(srv.URL, "u", "p", "", time.Second)
	if err := c.SubnetUpdate(context.Background(), json.RawMessage(`{"id":1,"subnet":"10.0.0.0/24"}`)); err != nil {
		t.Fatal(err)
	}
	if got.Command != "subnet4-update" || len(got.Arguments.Subnet4) != 1 || got.Arguments.Subnet4[0]["subnet"] != "10.0.0.0/24" {
		t.Fatalf("sent %+v", got)
	}
	reply = `[{"result":3,"text":"no such subnet"}]`
	if err := c.SubnetUpdate(context.Background(), json.RawMessage(`{"id":9}`)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}
```

- [ ] **Step 2: Run it**

Run: `go test ./internal/kea -run TestSubnetUpdate`
Expected: FAIL, `c.SubnetUpdate undefined`

- [ ] **Step 3: Implement**

In `internal/kea/commands.go`:

```go
// SubnetUpdate replaces one subnet in Kea's memory. It needs the subnet_cmds hook.
// The subnet must not contain reservations: Kea refuses them here and keeps its own.
func (c *Client) SubnetUpdate(ctx context.Context, subnet json.RawMessage) error {
	r, err := c.call(ctx, "subnet4-update", map[string]any{"subnet4": []json.RawMessage{subnet}})
	if err != nil {
		return err
	}
	if r.Result == ResultEmpty {
		return fmt.Errorf("kea subnet4-update: %s: %w", r.Text, ErrNotFound)
	}
	return nil
}
```

In `internal/kea/subnets.go` rename `parsePool` to `ParsePool` (definition, comment and caller). In the `Kea` interface in `inventory/service.go`, after `ConfigWrite`:

```go
	SubnetUpdate(ctx context.Context, subnet json.RawMessage) error
```

In `internal/inventory/fakes_test.go` (import `bytes`):

```go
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
```

In `internal/api/server_test.go`, change the stub:

```go
type stubKea struct{ gotHW, config string }

func (k *stubKea) ConfigGet(context.Context) (json.RawMessage, error) {
	if k.config != "" {
		return json.RawMessage(k.config), nil
	}
	return json.RawMessage(`{}`), nil
}
func (k *stubKea) SubnetUpdate(context.Context, json.RawMessage) error { return nil }
```

- [ ] **Step 4: Run all Go tests**

Run: `go vet ./... && go test ./internal/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal && git commit -m "feat: add Kea subnet4-update to the client"
```

---

### Task 2: Read a subnet's settings

**Files:**
- Create: `internal/inventory/subnetdoc.go`, `internal/inventory/subnetsettings.go`
- Test: `internal/inventory/subnetsettings_test.go`

**Interfaces:**
- Consumes: `kea.ParsePool`, `kea.Pool`, `unavailable`, `ErrNotFound`
- Produces: the types below; `parseSubnetDoc(cfg json.RawMessage, id int64) (*subnetDoc, error)`; methods `settings() (SubnetSettings, error)`, `pools() ([]kea.Pool, error)`, `prefix() (netip.Prefix, error)`, `defaults() leaseTimes`, `option(optionDef) OptionSetting`; `(s *Service) SubnetSettings(ctx, id) (SubnetSettings, error)`

- [ ] **Step 1: Write the failing tests**

```go
package inventory

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

const settingsConfig = `{"Dhcp4":{
 "valid-lifetime":7200,
 "option-data":[{"code":6,"name":"domain-name-servers","space":"dhcp4","csv-format":true,"data":"1.1.1.1"}],
 "hooks-libraries":[{"library":"/usr/lib/kea/hooks/libdhcp_subnet_cmds.so"}],
 "subnet4":[{"id":1,"subnet":"192.168.1.0/24",
  "pools":[{"pool":"192.168.1.100-192.168.1.200","option-data":[{"code":42,"name":"ntp-servers","space":"dhcp4","data":"192.168.1.5"}]}],
  "option-data":[{"code":3,"name":"routers","space":"dhcp4","csv-format":true,"always-send":true,"data":"192.168.1.1"}],
  "valid-lifetime":3600,"min-valid-lifetime":3600,"max-valid-lifetime":3600,
  "user-context":{"note":"keep"},
  "reservations":[{"hw-address":"aa:bb:cc:00:00:01","ip-address":"192.168.1.10"}]}],
 "shared-networks":[{"name":"x","valid-lifetime":1800,
  "option-data":[{"code":15,"name":"domain-name","space":"dhcp4","data":"net.lan"}],
  "subnet4":[{"id":3,"subnet":"10.0.3.0/24","pools":[{"pool":"10.0.3.128/25"}],"option-data":[],
   "valid-lifetime":3600,"min-valid-lifetime":600,"max-valid-lifetime":7200}]}]}}`

func settingsEnv(t *testing.T) *testEnv {
	t.Helper()
	e := newTestEnv(t)
	e.kea.config = settingsConfig
	return e
}

func getSettings(t *testing.T, e *testEnv, id int64) SubnetSettings {
	t.Helper()
	s, err := e.svc.SubnetSettings(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSubnetSettingsRead(t *testing.T) {
	e := settingsEnv(t)
	s := getSettings(t, e, 1)
	if s.CIDR != "192.168.1.0/24" || !s.Editable || s.Fingerprint == "" {
		t.Fatalf("%+v", s)
	}
	if want := []PoolSetting{{Key: "192.168.1.100-192.168.1.200", Start: "192.168.1.100", End: "192.168.1.200"}}; !reflect.DeepEqual(s.Pools, want) {
		t.Fatalf("pools %+v", s.Pools)
	}
	if !s.Gateway.Custom || !reflect.DeepEqual(s.Gateway.Value, []string{"192.168.1.1"}) {
		t.Fatalf("gateway %+v", s.Gateway)
	}
	if s.DNSServers.Custom || !reflect.DeepEqual(s.DNSServers.Inherited, []string{"1.1.1.1"}) {
		t.Fatalf("dns %+v", s.DNSServers)
	}
	if want := (LeaseTimeSetting{Value: 3600, Min: 3600, Max: 3600, Default: 7200}); s.LeaseTime != want {
		t.Fatalf("lease %+v", s.LeaseTime)
	}
	if b, _ := json.Marshal(s); strings.Contains(string(b), "null") {
		t.Fatalf("lists must not be null: %s", b)
	}
}

func TestSubnetSettingsSharedNetworkDefaults(t *testing.T) {
	s := getSettings(t, settingsEnv(t), 3)
	if s.LeaseTime.Default != 1800 || !reflect.DeepEqual(s.DomainName.Inherited, []string{"net.lan"}) ||
		!reflect.DeepEqual(s.DNSServers.Inherited, []string{"1.1.1.1"}) || s.Pools[0].End != "10.0.3.255" {
		t.Fatalf("%+v", s)
	}
}

func TestSubnetSettingsFingerprint(t *testing.T) {
	e := settingsEnv(t)
	before := getSettings(t, e, 1).Fingerprint
	e.kea.config = strings.Replace(settingsConfig, `"ip-address":"192.168.1.10"`, `"ip-address":"192.168.1.11"`, 1)
	if getSettings(t, e, 1).Fingerprint != before {
		t.Fatal("a reservation change must not change the fingerprint")
	}
	e.kea.config = strings.Replace(settingsConfig, `"note":"keep"`, `"note":"new"`, 1)
	if getSettings(t, e, 1).Fingerprint == before {
		t.Fatal("a subnet change must change the fingerprint")
	}
}

func TestSubnetSettingsLockedHookAndMissing(t *testing.T) {
	for _, repl := range []string{
		`"csv-format":false,"always-send":true`,
		`"client-classes":["phones"],"always-send":true`,
	} {
		e := settingsEnv(t)
		e.kea.config = strings.Replace(settingsConfig, `"csv-format":true,"always-send":true`, repl, 1)
		if !getSettings(t, e, 1).Gateway.Locked {
			t.Errorf("%s: gateway should be locked", repl)
		}
	}
	e := settingsEnv(t)
	e.kea.config = strings.Replace(settingsConfig, "libdhcp_subnet_cmds.so", "libdhcp_host_cmds.so", 1)
	if s := getSettings(t, e, 1); s.Editable || s.HookPath != "/usr/lib/kea/hooks/libdhcp_subnet_cmds.so" {
		t.Fatalf("%+v", s)
	}
	if _, err := e.svc.SubnetSettings(ctx, 99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	e.kea.fail["ConfigGet"] = errors.New("down")
	_, err := e.svc.SubnetSettings(ctx, 1)
	wantErr[*UnavailableError](t, err)
}
```

- [ ] **Step 2: Run them**

Run: `go test ./internal/inventory -run TestSubnetSettings`
Expected: FAIL, `undefined: SubnetSettings`

- [ ] **Step 3: Create `internal/inventory/subnetdoc.go`**

```go
package inventory

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"path"
	"strconv"
	"strings"

	"ipam/internal/kea"
)

const (
	subnetCmdsHook   = "libdhcp_subnet_cmds.so"
	defaultHookDir   = "/usr/lib/kea/hooks"
	keaDefaultLease  = 7200
	minLeaseSeconds  = 60
	maxLeaseSeconds  = 365 * 24 * 3600
	dhcp4OptionSpace = "dhcp4"
)

type PoolSetting struct {
	Key   string `json:"key"` // the pool as Kea has it; empty for a new pool
	Start string `json:"start"`
	End   string `json:"end"`
}

type OptionSetting struct {
	Custom    bool     `json:"custom"`
	Value     []string `json:"value"`
	Inherited []string `json:"inherited"`
	Locked    bool     `json:"locked"` // set in a way the app cannot edit safely
}

type LeaseTimeSetting struct {
	Value   int64 `json:"value"`
	Min     int64 `json:"min"`
	Max     int64 `json:"max"`
	Default int64 `json:"default"`
}

type SubnetSettings struct {
	ID          int64            `json:"id"`
	CIDR        string           `json:"cidr"`
	Fingerprint string           `json:"fingerprint"`
	Editable    bool             `json:"editable"`
	HookPath    string           `json:"hookPath"`
	Pools       []PoolSetting    `json:"pools"`
	Gateway     OptionSetting    `json:"gateway"`
	DNSServers  OptionSetting    `json:"dnsServers"`
	DomainName  OptionSetting    `json:"domainName"`
	LeaseTime   LeaseTimeSetting `json:"leaseTime"`
}

type jsonObj = map[string]any

// subnetDoc is one subnet as generic JSON, so fields the app doesn't know are kept.
type subnetDoc struct {
	subnet  jsonObj // without reservations
	network jsonObj // the shared network it is in, or nil
	global  jsonObj // the Dhcp4 object
}

type leaseTimes struct{ value, min, max int64 }

type optionDef struct {
	code        int64
	name, label string
}

var (
	optGateway    = optionDef{3, "routers", "gateway"}
	optDNSServers = optionDef{6, "domain-name-servers", "DNS servers"}
	optDomainName = optionDef{15, "domain-name", "domain name"}
)

func decodeJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber() // keep numbers exactly as Kea sent them
	return d.Decode(v)
}

func objList(v any) []jsonObj {
	items, _ := v.([]any)
	out := make([]jsonObj, 0, len(items))
	for _, i := range items {
		if o, ok := i.(jsonObj); ok {
			out = append(out, o)
		}
	}
	return out
}

func toAnyList(objs []jsonObj) []any {
	out := make([]any, len(objs))
	for i, o := range objs {
		out[i] = o
	}
	return out
}

func strOf(v any) string { s, _ := v.(string); return s }

func intOf(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return i, err == nil
}

func numberOf(i int64) json.Number { return json.Number(strconv.FormatInt(i, 10)) }

func parseSubnetDoc(cfg json.RawMessage, id int64) (*subnetDoc, error) {
	var doc struct {
		Dhcp4 jsonObj `json:"Dhcp4"`
	}
	if err := decodeJSON(cfg, &doc); err != nil {
		return nil, fmt.Errorf("decode Kea config: %w", err)
	}
	find := func(parent jsonObj) jsonObj {
		for _, s := range objList(parent["subnet4"]) {
			if n, ok := intOf(s["id"]); ok && n == id {
				delete(s, "reservations")
				return s
			}
		}
		return nil
	}
	if s := find(doc.Dhcp4); s != nil {
		return &subnetDoc{subnet: s, global: doc.Dhcp4}, nil
	}
	for _, n := range objList(doc.Dhcp4["shared-networks"]) {
		if s := find(n); s != nil {
			return &subnetDoc{subnet: s, network: n, global: doc.Dhcp4}, nil
		}
	}
	return nil, ErrNotFound
}

// hook reports whether subnet_cmds is loaded, and the path to load it from.
func (d *subnetDoc) hook() (bool, string) {
	dir := defaultHookDir
	for _, h := range objList(d.global["hooks-libraries"]) {
		lib := strOf(h["library"])
		if path.Base(lib) == subnetCmdsHook {
			return true, lib
		}
		if strings.Contains(lib, "/") {
			dir = path.Dir(lib)
		}
	}
	return false, path.Join(dir, subnetCmdsHook)
}

func (d *subnetDoc) prefix() (netip.Prefix, error) {
	p, err := netip.ParsePrefix(strOf(d.subnet["subnet"]))
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("Kea sent a bad subnet %q", strOf(d.subnet["subnet"]))
	}
	return p.Masked(), nil
}

func (d *subnetDoc) pools() ([]kea.Pool, error) {
	out := []kea.Pool{}
	for _, p := range objList(d.subnet["pools"]) {
		pool, err := kea.ParsePool(strOf(p["pool"]))
		if err != nil {
			return nil, err
		}
		out = append(out, pool)
	}
	return out, nil
}

func (o optionDef) matches(e jsonObj) bool {
	if sp := strOf(e["space"]); sp != "" && sp != dhcp4OptionSpace {
		return false
	}
	if c, ok := intOf(e["code"]); ok {
		return c == o.code
	}
	return strOf(e["name"]) == o.name
}

func (o optionDef) entries(parent jsonObj) []jsonObj {
	var out []jsonObj
	for _, e := range objList(parent["option-data"]) {
		if o.matches(e) {
			out = append(out, e)
		}
	}
	return out
}

func (o optionDef) values(entries []jsonObj) []string {
	out := []string{}
	for _, e := range entries {
		data := strOf(e["data"])
		if o == optDomainName {
			out = append(out, data)
			continue
		}
		for v := range strings.SplitSeq(data, ",") {
			if v = strings.TrimSpace(v); v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

func optionLocked(entries []jsonObj) bool {
	if len(entries) > 1 {
		return true
	}
	for _, e := range entries {
		if csv, ok := e["csv-format"].(bool); ok && !csv {
			return true
		}
		if classes, _ := e["client-classes"].([]any); len(classes) > 0 {
			return true
		}
	}
	return false
}

func (d *subnetDoc) option(o optionDef) OptionSetting {
	own := o.entries(d.subnet)
	up := o.entries(d.network)
	if len(up) == 0 {
		up = o.entries(d.global)
	}
	return OptionSetting{Custom: len(own) > 0, Value: o.values(own), Inherited: o.values(up), Locked: optionLocked(own)}
}

// leaseTimesOf reads lease times. Kea omits a minimum or maximum that is not set.
func leaseTimesOf(o jsonObj) (leaseTimes, bool) {
	v, ok := intOf(o["valid-lifetime"])
	if !ok {
		return leaseTimes{}, false
	}
	t := leaseTimes{value: v, min: v, max: v}
	if n, ok := intOf(o["min-valid-lifetime"]); ok {
		t.min = n
	}
	if n, ok := intOf(o["max-valid-lifetime"]); ok {
		t.max = n
	}
	return t, true
}

func (d *subnetDoc) defaults() leaseTimes {
	if t, ok := leaseTimesOf(d.network); ok {
		return t
	}
	if t, ok := leaseTimesOf(d.global); ok {
		return t
	}
	return leaseTimes{keaDefaultLease, keaDefaultLease, keaDefaultLease}
}

func (d *subnetDoc) lease() leaseTimes {
	if t, ok := leaseTimesOf(d.subnet); ok {
		return t
	}
	return d.defaults()
}

func (d *subnetDoc) settings() (SubnetSettings, error) {
	id, _ := intOf(d.subnet["id"])
	raw, err := json.Marshal(d.subnet) // map keys are sorted, so this is canonical
	if err != nil {
		return SubnetSettings{}, err
	}
	sum := sha256.Sum256(raw)
	editable, hookPath := d.hook()
	lease := d.lease()
	s := SubnetSettings{
		ID: id, CIDR: strOf(d.subnet["subnet"]), Fingerprint: hex.EncodeToString(sum[:]),
		Editable: editable, HookPath: hookPath, Pools: []PoolSetting{},
		Gateway: d.option(optGateway), DNSServers: d.option(optDNSServers), DomainName: d.option(optDomainName),
		LeaseTime: LeaseTimeSetting{Value: lease.value, Min: lease.min, Max: lease.max, Default: d.defaults().value},
	}
	pools, err := d.pools()
	if err != nil {
		return SubnetSettings{}, err
	}
	for i, o := range objList(d.subnet["pools"]) {
		s.Pools = append(s.Pools, PoolSetting{Key: strOf(o["pool"]), Start: pools[i].Start.String(), End: pools[i].End.String()})
	}
	return s, nil
}
```

Create `internal/inventory/subnetsettings.go`:

```go
package inventory

import "context"

func (s *Service) readSubnetDoc(ctx context.Context, id int64) (*subnetDoc, error) {
	cfg, err := s.kea.ConfigGet(ctx)
	if err != nil {
		return nil, unavailable("Kea", err)
	}
	return parseSubnetDoc(cfg, id)
}

// SubnetSettings reads the editable DHCP settings of one Kea subnet.
func (s *Service) SubnetSettings(ctx context.Context, id int64) (SubnetSettings, error) {
	d, err := s.readSubnetDoc(ctx, id)
	if err != nil {
		return SubnetSettings{}, err
	}
	return d.settings()
}
```

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/inventory`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/inventory && git commit -m "feat: read Kea subnet settings"
```

---

### Task 3: Build and validate the changed subnet

**Files:**
- Modify: `internal/inventory/subnetdoc.go`
- Test: `internal/inventory/subnetdoc_test.go` (new)

**Interfaces:**
- Consumes: everything from Task 2; `ParseIPv4`, `ValidateDNSName`, `invalid`, `scanner.LastAddr`
- Produces: `OptionInput{Custom bool; Value []string}`; `SubnetSettingsInput` (fields below); `(d *subnetDoc) apply(in SubnetSettingsInput) (*subnetDoc, error)`, which never changes `d`; test helper `inputFrom(SubnetSettings) SubnetSettingsInput`

- [ ] **Step 1: Write the failing tests**

```go
package inventory

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// inputFrom is what the form sends when the user changes nothing.
func inputFrom(s SubnetSettings) SubnetSettingsInput {
	return SubnetSettingsInput{
		ExpectedFingerprint: s.Fingerprint, Pools: s.Pools,
		Gateway:    OptionInput{s.Gateway.Custom, s.Gateway.Value},
		DNSServers: OptionInput{s.DNSServers.Custom, s.DNSServers.Value},
		DomainName: OptionInput{s.DomainName.Custom, s.DomainName.Value},
		LeaseTime:  s.LeaseTime.Value,
	}
}

func applyTo(t *testing.T, cfg string, id int64, edit func(*SubnetSettingsInput)) (old, new *subnetDoc, err error) {
	t.Helper()
	d, err := parseSubnetDoc(json.RawMessage(cfg), id)
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.settings()
	if err != nil {
		t.Fatal(err)
	}
	in := inputFrom(s)
	edit(&in)
	new, err = d.apply(in)
	return d, new, err
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestApplyWithoutEditsChangesNothing(t *testing.T) {
	odd := strings.NewReplacer(
		"192.168.1.100-192.168.1.200", "192.168.1.100 - 192.168.1.200",
		`"data":"192.168.1.1"`, `"data":"192.168.1.1,192.168.1.2"`,
	).Replace(settingsConfig)
	raw := strings.Replace(settingsConfig, `"csv-format":true,"always-send":true`, `"csv-format":false,"always-send":true`, 1)
	for _, c := range []struct {
		cfg string
		id  int64
	}{{settingsConfig, 1}, {settingsConfig, 3}, {odd, 1}, {raw, 1}} {
		old, new, err := applyTo(t, c.cfg, c.id, func(*SubnetSettingsInput) {})
		if err != nil {
			t.Fatal(err)
		}
		if a, b := mustJSON(t, old.subnet), mustJSON(t, new.subnet); a != b {
			t.Errorf("changed:\n%s\n%s", a, b)
		}
	}
}

func TestApplyEditsKeepOtherFields(t *testing.T) {
	old, new, err := applyTo(t, settingsConfig, 1, func(in *SubnetSettingsInput) {
		in.Pools = []PoolSetting{
			{Key: "192.168.1.100-192.168.1.200", Start: "192.168.1.100", End: "192.168.1.150"},
			{Start: "192.168.1.210", End: "192.168.1.220"},
		}
		in.Gateway.Value = []string{"192.168.1.254"}
		in.DNSServers = OptionInput{true, []string{"192.168.1.53", " 1.1.1.1 "}}
		in.DomainName = OptionInput{true, []string{"LAN"}}
		in.LeaseTime = 600
	})
	if err != nil {
		t.Fatal(err)
	}
	got := mustJSON(t, new.subnet)
	if !containsAll(got, `"pool":"192.168.1.100-192.168.1.150"`, `"ntp-servers"`, `"pool":"192.168.1.210-192.168.1.220"`,
		`"data":"192.168.1.254"`, `"always-send":true`, `"data":"192.168.1.53, 1.1.1.1"`, `"data":"lan"`, `"note":"keep"`,
		`"valid-lifetime":600`, `"min-valid-lifetime":600`, `"max-valid-lifetime":600`) {
		t.Fatalf("got %s", got)
	}
	if strings.Contains(mustJSON(t, old.subnet), "192.168.1.254") {
		t.Fatal("apply changed the original")
	}
}

func TestApplyInheritAndDefaultLease(t *testing.T) {
	_, new, err := applyTo(t, settingsConfig, 1, func(in *SubnetSettingsInput) {
		in.Gateway = OptionInput{}
		in.UseDefaultLeaseTime = true
	})
	if err != nil {
		t.Fatal(err)
	}
	if new.option(optGateway).Custom || new.lease() != (leaseTimes{7200, 7200, 7200}) {
		t.Fatalf("got %s", mustJSON(t, new.subnet))
	}
}

func TestApplyKeepsDifferentLeaseLimits(t *testing.T) {
	_, new, err := applyTo(t, settingsConfig, 3, func(in *SubnetSettingsInput) { in.LeaseTime = 900 })
	if err != nil || new.lease() != (leaseTimes{900, 600, 7200}) {
		t.Fatalf("%v %+v", err, new)
	}
}

func TestApplyMergesPools(t *testing.T) {
	two := strings.Replace(settingsConfig, `"pools":[{"pool":"192.168.1.100-192.168.1.200"`,
		`"pools":[{"pool":"192.168.1.50-192.168.1.60"},{"pool":"192.168.1.100-192.168.1.200"`, 1)
	_, new, err := applyTo(t, two, 1, func(in *SubnetSettingsInput) {
		in.Pools = []PoolSetting{{Key: "192.168.1.50-192.168.1.60", Start: "192.168.1.50", End: "192.168.1.200"}}
	})
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := new.settings(); !reflect.DeepEqual(s.Pools, []PoolSetting{{"192.168.1.50-192.168.1.200", "192.168.1.50", "192.168.1.200"}}) {
		t.Fatalf("%+v", s.Pools)
	}
}

func TestApplyValidation(t *testing.T) {
	pools := func(p ...PoolSetting) func(*SubnetSettingsInput) {
		return func(in *SubnetSettingsInput) { in.Pools = p }
	}
	key := "192.168.1.100-192.168.1.200"
	cases := map[string]struct {
		id   int64
		edit func(*SubnetSettingsInput)
		want string
	}{
		"not an IP":         {1, pools(PoolSetting{Start: "x", End: "192.168.1.9"}), "invalid IPv4"},
		"outside":           {1, pools(PoolSetting{Start: "192.168.2.1", End: "192.168.2.9"}), "outside"},
		"reversed":          {1, pools(PoolSetting{Start: "192.168.1.9", End: "192.168.1.1"}), "after its end"},
		"overlap":           {1, pools(PoolSetting{Start: "192.168.1.1", End: "192.168.1.9"}, PoolSetting{Start: "192.168.1.9", End: "192.168.1.20"}), "overlap"},
		"network address":   {1, pools(PoolSetting{Start: "192.168.1.0", End: "192.168.1.9"}), "network or broadcast"},
		"broadcast address": {1, pools(PoolSetting{Start: "192.168.1.250", End: "192.168.1.255"}), "network or broadcast"},
		"unknown key":       {1, pools(PoolSetting{Key: "nope", Start: "192.168.1.1", End: "192.168.1.9"}), "reload"},
		"repeated key":      {1, pools(PoolSetting{key, "192.168.1.1", "192.168.1.9"}, PoolSetting{key, "192.168.1.20", "192.168.1.30"}), "reload"},
		"empty gateway":     {1, func(in *SubnetSettingsInput) { in.Gateway = OptionInput{Custom: true} }, "gateway"},
		"bad DNS":           {1, func(in *SubnetSettingsInput) { in.DNSServers = OptionInput{true, []string{"dns.lan"}} }, "invalid IPv4"},
		"empty domain":      {1, func(in *SubnetSettingsInput) { in.DomainName = OptionInput{true, []string{""}} }, "domain name"},
		"wildcard domain":   {1, func(in *SubnetSettingsInput) { in.DomainName = OptionInput{true, []string{"*.lan"}} }, "domain name"},
		"lease too short":   {1, func(in *SubnetSettingsInput) { in.LeaseTime = 59 }, "between"},
		"lease too long":    {1, func(in *SubnetSettingsInput) { in.LeaseTime = maxLeaseSeconds + 1 }, "between"},
		"lease over limit":  {3, func(in *SubnetSettingsInput) { in.LeaseTime = 7201 }, "between"},
	}
	for name, c := range cases {
		_, _, err := applyTo(t, settingsConfig, c.id, c.edit)
		if ve := wantErr[*ValidationError](t, err); !strings.Contains(ve.Msg, c.want) {
			t.Errorf("%s: %q lacks %q", name, ve.Msg, c.want)
		}
	}
	locked := strings.Replace(settingsConfig, `"csv-format":true,"always-send":true`, `"csv-format":false,"always-send":true`, 1)
	_, _, err := applyTo(t, locked, 1, func(in *SubnetSettingsInput) { in.Gateway = OptionInput{} })
	wantErr[*ValidationError](t, err)
}
```

- [ ] **Step 2: Run them**

Run: `go test ./internal/inventory -run TestApply`
Expected: FAIL, `undefined: SubnetSettingsInput`

- [ ] **Step 3: Implement** in `subnetdoc.go` (add imports `slices`, `ipam/internal/scanner`)

```go
type OptionInput struct {
	Custom bool     `json:"custom"`
	Value  []string `json:"value"`
}

type SubnetSettingsInput struct {
	ExpectedFingerprint string        `json:"expectedFingerprint"`
	Pools               []PoolSetting `json:"pools"`
	Gateway             OptionInput   `json:"gateway"`
	DNSServers          OptionInput   `json:"dnsServers"`
	DomainName          OptionInput   `json:"domainName"`
	LeaseTime           int64         `json:"leaseTime"`
	UseDefaultLeaseTime bool          `json:"useDefaultLeaseTime"`
	Confirm             bool          `json:"confirm"`
}

// apply validates in and returns a changed copy. Parts the user didn't change stay exactly as Kea had them.
func (d *subnetDoc) apply(in SubnetSettingsInput) (*subnetDoc, error) {
	raw, err := json.Marshal(d.subnet)
	if err != nil {
		return nil, err
	}
	n := &subnetDoc{network: d.network, global: d.global}
	if err := decodeJSON(raw, &n.subnet); err != nil {
		return nil, err
	}
	if err := n.applyPools(in.Pools); err != nil {
		return nil, err
	}
	for _, o := range []struct {
		def optionDef
		in  OptionInput
	}{{optGateway, in.Gateway}, {optDNSServers, in.DNSServers}, {optDomainName, in.DomainName}} {
		if err := n.applyOption(o.def, o.in); err != nil {
			return nil, err
		}
	}
	return n, n.applyLease(in)
}

func (d *subnetDoc) applyPools(in []PoolSetting) error {
	prefix, err := d.prefix()
	if err != nil {
		return err
	}
	byKey := map[string]jsonObj{}
	for _, p := range objList(d.subnet["pools"]) {
		byKey[strOf(p["pool"])] = p
	}
	ranges := make([]kea.Pool, 0, len(in))
	objs := make([]jsonObj, 0, len(in))
	for _, p := range in {
		var r kea.Pool
		if r.Start, err = ParseIPv4(p.Start); err != nil {
			return err
		}
		if r.End, err = ParseIPv4(p.End); err != nil {
			return err
		}
		if !prefix.Contains(r.Start) || !prefix.Contains(r.End) {
			return invalid("pool %s-%s is outside subnet %s", r.Start, r.End, prefix)
		}
		if r.End.Less(r.Start) {
			return invalid("the start of pool %s-%s is after its end", r.Start, r.End)
		}
		obj, changed := jsonObj{}, true
		if p.Key != "" {
			old, ok := byKey[p.Key]
			if !ok {
				return invalid("pool %q is unknown or listed twice; reload and try again", p.Key)
			}
			delete(byKey, p.Key)
			was, err := kea.ParsePool(p.Key)
			if err != nil {
				return err
			}
			obj, changed = old, was != r
		}
		if changed {
			if prefix.Bits() <= 30 && (r.Start == prefix.Addr() || r.End == scanner.LastAddr(prefix)) {
				return invalid("pool %s-%s includes the network or broadcast address of %s", r.Start, r.End, prefix)
			}
			obj["pool"] = r.Start.String() + "-" + r.End.String()
		}
		ranges = append(ranges, r)
		objs = append(objs, obj)
	}
	sorted := slices.Clone(ranges)
	slices.SortFunc(sorted, func(a, b kea.Pool) int { return a.Start.Compare(b.Start) })
	for i := 1; i < len(sorted); i++ {
		if a, b := sorted[i-1], sorted[i]; !a.End.Less(b.Start) {
			return invalid("pools %s-%s and %s-%s overlap", a.Start, a.End, b.Start, b.End)
		}
	}
	d.subnet["pools"] = toAnyList(objs)
	return nil
}

func (o optionDef) clean(in []string) (string, error) {
	var vals []string
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" {
			vals = append(vals, v)
		}
	}
	if len(vals) == 0 {
		return "", invalid("enter a value for the %s, or use the inherited one", o.label)
	}
	if o == optDomainName {
		name := strings.ToLower(vals[0])
		if len(vals) > 1 || strings.HasPrefix(name, "*") {
			return "", invalid("the domain name must be one name like lan or home.arpa")
		}
		return name, ValidateDNSName(name)
	}
	for i, v := range vals {
		ip, err := ParseIPv4(v)
		if err != nil {
			return "", err
		}
		vals[i] = ip.String()
	}
	return strings.Join(vals, ", "), nil
}

func (d *subnetDoc) applyOption(o optionDef, in OptionInput) error {
	cur := d.option(o)
	if in.Custom == cur.Custom && (!in.Custom || slices.Equal(in.Value, cur.Value)) {
		return nil
	}
	if cur.Locked {
		return invalid("the %s of this subnet is set in a way this app cannot edit; change it in kea-dhcp4.conf", o.label)
	}
	all := objList(d.subnet["option-data"])
	if !in.Custom {
		d.subnet["option-data"] = toAnyList(slices.DeleteFunc(all, o.matches))
		return nil
	}
	data, err := o.clean(in.Value)
	if err != nil {
		return err
	}
	if cur.Custom {
		o.entries(d.subnet)[0]["data"] = data
		return nil
	}
	d.subnet["option-data"] = toAnyList(append(all, jsonObj{
		"code": numberOf(o.code), "name": o.name, "space": dhcp4OptionSpace, "data": data,
	}))
	return nil
}

func (d *subnetDoc) applyLease(in SubnetSettingsInput) error {
	cur, next := d.lease(), leaseTimes{}
	switch {
	case in.UseDefaultLeaseTime:
		next = d.defaults()
	case in.LeaseTime == cur.value:
		return nil
	case in.LeaseTime < minLeaseSeconds || in.LeaseTime > maxLeaseSeconds:
		return invalid("the lease time must be between 60 seconds and 365 days")
	case cur.min == cur.value && cur.max == cur.value:
		next = leaseTimes{in.LeaseTime, in.LeaseTime, in.LeaseTime}
	case in.LeaseTime < cur.min || in.LeaseTime > cur.max:
		return invalid("the lease time must be between this subnet's limits, %d and %d seconds", cur.min, cur.max)
	default:
		next = leaseTimes{in.LeaseTime, cur.min, cur.max}
	}
	if next == cur {
		return nil
	}
	d.subnet["valid-lifetime"] = numberOf(next.value)
	d.subnet["min-valid-lifetime"] = numberOf(next.min)
	d.subnet["max-valid-lifetime"] = numberOf(next.max)
	return nil
}
```

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/inventory`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/inventory && git commit -m "feat: validate and build Kea subnet changes"
```

---

### Task 4: Save with warnings, backup and rollback

**Files:**
- Modify: `internal/inventory/subnetsettings.go`
- Test: `internal/inventory/subnetsettings_test.go`

**Interfaces:**
- Consumes: `apply`, `SubnetUpdate`, `s.backup`, `s.configWrite`, `s.logChange`, `s.keaMu`
- Produces: `(s *Service) UpdateSubnetSettings(ctx context.Context, id int64, in SubnetSettingsInput) (SubnetSettings, error)`

- [ ] **Step 1: Write the failing tests** (add imports `fmt`, `slices`, `ipam/internal/kea`)

```go
func countCalls(e *testEnv, name string) int {
	n := 0
	for _, c := range e.kea.callList() {
		if c == name {
			n++
		}
	}
	return n
}

func shrink(in *SubnetSettingsInput) { in.Pools = []PoolSetting{{in.Pools[0].Key, "192.168.1.100", "192.168.1.150"}} }

func save(t *testing.T, e *testEnv, edit func(*SubnetSettingsInput)) (SubnetSettings, error) {
	t.Helper()
	in := inputFrom(getSettings(t, e, 1))
	edit(&in)
	return e.svc.UpdateSubnetSettings(ctx, 1, in)
}

func TestUpdateSubnetSettingsSaves(t *testing.T) {
	e := settingsEnv(t)
	s, err := save(t, e, shrink)
	if err != nil {
		t.Fatal(err)
	}
	if s.Pools[0].End != "192.168.1.150" {
		t.Fatalf("%+v", s)
	}
	if !containsAll(e.kea.config, "192.168.1.100-192.168.1.150", "aa:bb:cc:00:00:01", `"note":"keep"`) {
		t.Fatalf("config %s", e.kea.config)
	}
	if got := e.changeActions(t); !slices.Equal(got, []string{"kea.backup:ok", "kea.subnet-update:ok", "kea.config-write:ok"}) {
		t.Fatalf("log %v", got)
	}
}

func TestUpdateSubnetSettingsNoChange(t *testing.T) {
	e := settingsEnv(t)
	if _, err := save(t, e, func(*SubnetSettingsInput) {}); err != nil {
		t.Fatal(err)
	}
	if countCalls(e, "SubnetUpdate")+countCalls(e, "ConfigWrite") != 0 || len(e.changeActions(t)) != 0 {
		t.Fatal("nothing should be written")
	}
}

func TestUpdateSubnetSettingsConflictAndHook(t *testing.T) {
	e := settingsEnv(t)
	_, err := save(t, e, func(in *SubnetSettingsInput) { shrink(in); in.ExpectedFingerprint = "old" })
	wantErr[*ConflictError](t, err)
	e.kea.config = strings.Replace(settingsConfig, "libdhcp_subnet_cmds.so", "libdhcp_host_cmds.so", 1)
	_, err = save(t, e, shrink)
	if ve := wantErr[*ValidationError](t, err); !strings.Contains(ve.Msg, "/usr/lib/kea/hooks/libdhcp_subnet_cmds.so") {
		t.Fatal(ve.Msg)
	}
	if countCalls(e, "SubnetUpdate") != 0 {
		t.Fatal("Kea was changed")
	}
}

func leaseAt(last int, subnet int64) kea.Lease {
	return kea.Lease{IPAddress: fmt.Sprintf("192.168.1.%d", last), HWAddress: fmt.Sprintf("aa:bb:cc:00:01:%02x", last),
		Hostname: "laptop", SubnetID: subnet, ValidLft: 3600, CLTT: testNow.Unix()}
}

func TestUpdateSubnetSettingsLeaseWarning(t *testing.T) {
	e := settingsEnv(t)
	expired := leaseAt(199, 1)
	expired.CLTT -= 7200
	e.kea.leases = []kea.Lease{leaseAt(120, 1), leaseAt(20, 1), leaseAt(198, 2), expired, leaseAt(180, 1)}
	for i := 160; i < 171; i++ {
		e.kea.leases = append(e.kea.leases, leaseAt(i, 1))
	}
	e.kea.reservations[1] = []kea.Reservation{{SubnetID: 1, HWAddress: "aa:bb:cc:00:01:b4", IPAddress: "192.168.1.180"}}
	_, err := save(t, e, shrink)
	w := wantErr[*ConfirmError](t, err).Warnings
	if len(w) != 1 || !containsAll(w[0], "11 active leases", "192.168.1.160 (aa:bb:cc:00:01:a0, laptop)", "and 1 more") {
		t.Fatalf("%q", w)
	}
	for _, ip := range []string{"192.168.1.120", "192.168.1.20 ", "192.168.1.198", "192.168.1.199", "192.168.1.180"} {
		if strings.Contains(w[0], ip) {
			t.Errorf("%s should not be listed: %s", ip, w[0])
		}
	}
	if countCalls(e, "SubnetUpdate") != 0 {
		t.Fatal("changed before confirmation")
	}
	if _, err := save(t, e, func(in *SubnetSettingsInput) { shrink(in); in.Confirm = true }); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateSubnetSettingsOtherWarnings(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(*SubnetSettingsInput)
		want string
	}{
		"last pool":       {func(in *SubnetSettingsInput) { in.Pools = nil }, "last pool"},
		"gateway outside": {func(in *SubnetSettingsInput) { in.Gateway.Value = []string{"10.0.0.1"} }, "outside"},
		"gateway in pool": {func(in *SubnetSettingsInput) { in.Gateway.Value = []string{"192.168.1.150"} }, "inside a pool"},
	} {
		_, err := save(t, settingsEnv(t), c.edit)
		if w := wantErr[*ConfirmError](t, err).Warnings; len(w) != 1 || !strings.Contains(w[0], c.want) {
			t.Errorf("%s: %q", name, w)
		}
	}
	// A gateway problem that was already there is not repeated for an unrelated change.
	e := settingsEnv(t)
	e.kea.config = strings.Replace(settingsConfig, `"data":"192.168.1.1"`, `"data":"10.0.0.1"`, 1)
	if _, err := save(t, e, func(in *SubnetSettingsInput) { in.LeaseTime = 600 }); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateSubnetSettingsFailures(t *testing.T) {
	start := func() (*testEnv, string) {
		e := settingsEnv(t)
		return e, getSettings(t, e, 1).Fingerprint
	}
	// Kea refuses the change: nothing to undo.
	e, fp := start()
	e.kea.fail["SubnetUpdate"] = &kea.Error{Command: "subnet4-update", Result: 1, Text: "refused"}
	_, err := save(t, e, shrink)
	if se := wantErr[*StepError](t, err); se.Step != "update subnet" || countCalls(e, "SubnetUpdate") != 1 || countCalls(e, "ConfigWrite") != 0 {
		t.Fatalf("%v %v", se, e.kea.callList())
	}
	// No answer: Kea may have applied it, so the old subnet is sent back.
	e, fp = start()
	e.kea.fail["SubnetUpdate"] = errors.New("timeout")
	e.kea.hook["SubnetUpdate"] = func() { delete(e.kea.fail, "SubnetUpdate") }
	_, err = save(t, e, shrink)
	if se := wantErr[*StepError](t, err); !strings.Contains(se.Error(), "old settings were restored") || countCalls(e, "SubnetUpdate") != 2 {
		t.Fatalf("%v", err)
	}
	if getSettings(t, e, 1).Fingerprint != fp {
		t.Fatal("not restored")
	}
	// config-write fails: undone in memory.
	e, fp = start()
	e.kea.fail["ConfigWrite"] = &kea.Error{Command: "config-write", Result: 1, Text: "permission denied"}
	_, err = save(t, e, shrink)
	wantErr[*StepError](t, err)
	if getSettings(t, e, 1).Fingerprint != fp {
		t.Fatal("not undone")
	}
	if got := e.changeActions(t); !slices.Contains(got, "kea.rollback:ok") {
		t.Fatalf("log %v", got)
	}
	// Kea stops answering after the save: still a success.
	e, _ = start()
	e.kea.hook["ConfigWrite"] = func() { e.kea.fail["ConfigGet"] = errors.New("down") }
	if s, err := save(t, e, shrink); err != nil || s.Pools[0].End != "192.168.1.150" {
		t.Fatalf("%v %+v", err, s)
	}
}
```

- [ ] **Step 2: Run them**

Run: `go test ./internal/inventory -run TestUpdateSubnetSettings`
Expected: FAIL, `UpdateSubnetSettings undefined`

- [ ] **Step 3: Implement** in `subnetsettings.go`

```go
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"ipam/internal/kea"
)

const maxListedLeases = 10

func inPools(pools []kea.Pool, a netip.Addr) bool {
	return slices.ContainsFunc(pools, func(p kea.Pool) bool { return p.Contains(a) })
}

// gatewayProblems describes what is unusual about the gateway that clients of this subnet get.
func (d *subnetDoc) gatewayProblems() ([]string, error) {
	prefix, err := d.prefix()
	if err != nil {
		return nil, err
	}
	pools, err := d.pools()
	if err != nil {
		return nil, err
	}
	o := d.option(optGateway)
	values := o.Value
	if !o.Custom {
		values = o.Inherited
	}
	var out []string
	for _, v := range values {
		ip, err := netip.ParseAddr(v)
		if err != nil {
			continue
		}
		if !prefix.Contains(ip) {
			out = append(out, fmt.Sprintf("Gateway %s is outside subnet %s. Devices may lose access to other networks.", ip, prefix))
		} else if inPools(pools, ip) {
			out = append(out, fmt.Sprintf("Gateway %s is inside a pool. Kea could give its address to another device.", ip))
		}
	}
	return out, nil
}

// leaseWarning lists active leases that were inside the old pools and are outside the new ones.
func (s *Service) leaseWarning(ctx context.Context, id int64, old, new []kea.Pool) (string, error) {
	leases, err := s.kea.Leases(ctx)
	if err != nil {
		return "", &StepError{Step: "read Kea leases", Err: err}
	}
	reservations, err := s.kea.Reservations(ctx, id)
	if err != nil {
		return "", &StepError{Step: "read Kea reservations", Err: err}
	}
	reserved := map[string]bool{}
	for _, r := range reservations {
		reserved[r.IPAddress] = true
	}
	now := s.now()
	var lost []kea.Lease
	for _, l := range leases {
		ip, err := netip.ParseAddr(l.IPAddress)
		if err != nil || l.SubnetID != id || !l.Active(now) || reserved[l.IPAddress] || !inPools(old, ip) || inPools(new, ip) {
			continue
		}
		lost = append(lost, l)
	}
	if len(lost) == 0 {
		return "", nil
	}
	slices.SortFunc(lost, func(a, b kea.Lease) int { return compareIP(a.IPAddress, b.IPAddress) })
	var names []string
	for _, l := range lost[:min(len(lost), maxListedLeases)] {
		host := l.Hostname
		if host == "" {
			host = "no hostname"
		}
		names = append(names, fmt.Sprintf("%s (%s, %s)", l.IPAddress, normalizedOrRaw(l.HWAddress), host))
	}
	more := ""
	if n := len(lost) - len(names); n > 0 {
		more = fmt.Sprintf(", and %d more", n)
	}
	noun := "active leases are"
	if len(lost) == 1 {
		noun = "active lease is"
	}
	return fmt.Sprintf("%d %s outside the new pools, so the device may have to change address: %s%s.",
		len(lost), noun, strings.Join(names, ", "), more), nil
}

func (s *Service) subnetWarnings(ctx context.Context, id int64, old, new *subnetDoc) ([]string, error) {
	var out []string
	oldPools, err := old.pools()
	if err != nil {
		return nil, err
	}
	newPools, err := new.pools()
	if err != nil {
		return nil, err
	}
	if !slices.Equal(oldPools, newPools) {
		w, err := s.leaseWarning(ctx, id, oldPools, newPools)
		if err != nil {
			return nil, err
		}
		if w != "" {
			out = append(out, w)
		}
		if len(newPools) == 0 {
			out = append(out, "This removes the last pool. Devices without a reservation will not get an address.")
		}
	}
	before, err := old.gatewayProblems()
	if err != nil {
		return nil, err
	}
	after, err := new.gatewayProblems()
	if err != nil {
		return nil, err
	}
	for _, p := range after {
		if !slices.Contains(before, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// sendSubnet runs subnet4-update. If Kea didn't answer, the change may have been applied, so the old subnet is sent back.
func (s *Service) sendSubnet(ctx context.Context, target string, old, new json.RawMessage) error {
	err := s.kea.SubnetUpdate(ctx, new)
	s.logChange(ctx, "kea.subnet-update", target, map[string]any{"old": old, "new": new}, err)
	if err == nil {
		return nil
	}
	var refused *kea.Error
	if errors.As(err, &refused) || errors.Is(err, kea.ErrNotFound) {
		return &StepError{Step: "update subnet", Err: err}
	}
	rbErr := s.kea.SubnetUpdate(ctx, old)
	s.logChange(ctx, "kea.rollback", target, nil, rbErr)
	if rbErr != nil {
		return &StepError{Step: "update subnet", Err: fmt.Errorf("%w; restoring the old settings also failed: %v. Check the subnet in Kea", err, rbErr)}
	}
	return &StepError{Step: "update subnet", Err: fmt.Errorf("%w (the old settings were restored)", err)}
}

// UpdateSubnetSettings: validate, back up, subnet4-update, config-write (undo on failure).
func (s *Service) UpdateSubnetSettings(ctx context.Context, id int64, in SubnetSettingsInput) (SubnetSettings, error) {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	old, err := s.readSubnetDoc(ctx, id)
	if err != nil {
		return SubnetSettings{}, err
	}
	cur, err := old.settings()
	if err != nil {
		return SubnetSettings{}, err
	}
	if cur.Fingerprint != in.ExpectedFingerprint {
		return SubnetSettings{}, &ConflictError{Msg: "the subnet was changed outside this form since you loaded it; reload and try again"}
	}
	if !cur.Editable {
		return SubnetSettings{}, invalid(`Kea has not loaded the subnet commands; add { "library": "%s" } to hooks-libraries in kea-dhcp4.conf and restart Kea`, cur.HookPath)
	}
	new, err := old.apply(in)
	if err != nil {
		return SubnetSettings{}, err
	}
	oldRaw, err := json.Marshal(old.subnet)
	if err != nil {
		return SubnetSettings{}, err
	}
	newRaw, err := json.Marshal(new.subnet)
	if err != nil {
		return SubnetSettings{}, err
	}
	if bytes.Equal(oldRaw, newRaw) {
		return cur, nil
	}
	warnings, err := s.subnetWarnings(ctx, id, old, new)
	if err != nil {
		return SubnetSettings{}, err
	}
	if len(warnings) > 0 && !in.Confirm {
		return SubnetSettings{}, &ConfirmError{Warnings: warnings}
	}
	ctx = context.WithoutCancel(ctx) // finish and, if needed, undo even if the client disconnects
	target := fmt.Sprintf("subnet %d / %s", id, cur.CIDR)
	if err := s.backup(ctx, target); err != nil {
		return SubnetSettings{}, err
	}
	if err := s.sendSubnet(ctx, target, oldRaw, newRaw); err != nil {
		return SubnetSettings{}, err
	}
	if err := s.configWrite(ctx, target, func() error { return s.kea.SubnetUpdate(ctx, oldRaw) }); err != nil {
		return SubnetSettings{}, err
	}
	if saved, err := s.SubnetSettings(ctx, id); err == nil {
		return saved, nil
	}
	return new.settings() // saved, but Kea could not be read again
}
```

- [ ] **Step 4: Run the tests**

Run: `go test -race ./internal/inventory`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/inventory && git commit -m "feat: save Kea subnet settings with backup and rollback"
```

---

### Task 5: API routes

**Files:**
- Modify: `internal/api/server.go`, `internal/api/handlers.go`
- Test: `internal/api/server_test.go`

**Interfaces:**
- Consumes: `SubnetSettings`, `UpdateSubnetSettings`, `SubnetSettingsInput`, `stubKea.config`
- Produces: `GET` and `PUT /api/kea/subnets/{id}/settings`

- [ ] **Step 1: Write the failing test**

```go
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
```

- [ ] **Step 2: Run it**

Run: `go test ./internal/api -run TestSubnetSettingsRoutes`
Expected: FAIL, `no session: 404`

- [ ] **Step 3: Implement.** After the `/kea/subnets` route in `server.go`:

```go
			r.Get("/kea/subnets/{id}/settings", s.subnetSettings)
			r.Put("/kea/subnets/{id}/settings", s.updateSubnetSettings)
```

After `keaSubnets` in `handlers.go`:

```go
func (s *Server) subnetSettings(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	res, err := s.inv.SubnetSettings(r.Context(), id)
	respond(w, res, err)
}

func (s *Server) updateSubnetSettings(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var in inventory.SubnetSettingsInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.inv.UpdateSubnetSettings(r.Context(), id, in)
	respond(w, res, err)
}
```

- [ ] **Step 4: Run all Go checks**

Run: `gofmt -l cmd internal web/embed.go; go vet ./... && go test -race ./...`
Expected: no gofmt output, PASS

- [ ] **Step 5: Commit**

```bash
git add internal/api && git commit -m "feat: add API for Kea subnet settings"
```

---

### Task 6: Frontend types and form logic

**Files:**
- Modify: `web/src/api/types.ts`, `web/src/api/hooks.ts`
- Create: `web/src/lib/subnetSettings.ts`
- Test: `web/src/lib/subnetSettings.test.ts`

**Interfaces:**
- Produces: types `SubnetSettings`, `PoolSetting`, `OptionSetting`; `useSubnetSettings(id: number)`; `toForm(s)`, `toInput(form, s, confirm)`, `checkForm(form)`, `splitSeconds(n)`, `formatSeconds(n)`, and types `SettingsForm`, `PoolRow`, `OptionState`, `TimeUnit`

- [ ] **Step 1: Write the failing test**

```ts
import type { SubnetSettings } from "../api/types";
import { checkForm, formatSeconds, splitSeconds, toForm, toInput } from "./subnetSettings";

const settings: SubnetSettings = {
  id: 1, cidr: "192.168.1.0/24", fingerprint: "fp", editable: true, hookPath: "/h/libdhcp_subnet_cmds.so",
  pools: [{ key: "192.168.1.100-192.168.1.200", start: "192.168.1.100", end: "192.168.1.200" }],
  gateway: { custom: true, value: ["192.168.1.1"], inherited: [], locked: false },
  dnsServers: { custom: false, value: [], inherited: ["1.1.1.1"], locked: false },
  domainName: { custom: false, value: [], inherited: [], locked: false },
  leaseTime: { value: 3600, min: 3600, max: 3600, default: 7200 },
};

test("splitSeconds picks the largest exact unit", () => {
  expect(splitSeconds(86400)).toEqual({ amount: 1, unit: "days" });
  expect(splitSeconds(7200)).toEqual({ amount: 2, unit: "hours" });
  expect(splitSeconds(5400)).toEqual({ amount: 90, unit: "minutes" });
  expect(splitSeconds(4000)).toEqual({ amount: 4000, unit: "seconds" });
  expect(formatSeconds(3600)).toBe("1 hour");
  expect(formatSeconds(7200)).toBe("2 hours");
});

test("an untouched form sends back what was loaded", () => {
  expect(toInput(toForm(settings), settings, false)).toEqual({
    expectedFingerprint: "fp",
    pools: settings.pools,
    gateway: { custom: true, value: ["192.168.1.1"] },
    dnsServers: { custom: false, value: [] },
    domainName: { custom: false, value: [] },
    leaseTime: 3600,
    useDefaultLeaseTime: false,
    confirm: false,
  });
});

test("lists are split and trimmed, and the lease unit is applied", () => {
  const f = toForm(settings);
  const input = toInput(
    { ...f, dnsServers: { custom: true, text: "192.168.1.53, 1.1.1.1," }, domainName: { custom: true, text: " lan " }, leaseAmount: "2", leaseUnit: "days" },
    settings,
    true,
  );
  expect(input.dnsServers).toEqual({ custom: true, value: ["192.168.1.53", "1.1.1.1"] });
  expect(input.domainName).toEqual({ custom: true, value: ["lan"] });
  expect(input.leaseTime).toBe(172800);
  expect(input.confirm).toBe(true);
});

test("a locked option is sent back exactly as loaded", () => {
  const locked = { ...settings, gateway: { custom: true, value: ["C0A80101", "x"], inherited: [], locked: true } };
  expect(toInput(toForm(locked), locked, false).gateway).toEqual({ custom: true, value: ["C0A80101", "x"] });
});

test("checkForm finds incomplete input", () => {
  const f = toForm(settings);
  expect(checkForm(f)).toBeNull();
  expect(checkForm({ ...f, pools: [{ id: 9, key: "", start: "192.168.1.1", end: "" }] })).toMatch(/start and an end/);
  expect(checkForm({ ...f, leaseAmount: "1.5" })).toMatch(/whole number/);
  expect(checkForm({ ...f, leaseAmount: "", useDefaultLease: true })).toBeNull();
  expect(checkForm({ ...f, dnsServers: { custom: true, text: " " } })).toMatch(/DNS servers/);
});
```

- [ ] **Step 2: Run it**

Run: `cd web && npm test -- --run src/lib/subnetSettings.test.ts`
Expected: FAIL, cannot resolve `./subnetSettings`

- [ ] **Step 3: Implement**

`web/src/api/types.ts`, after `KeaSubnet`:

```ts
export interface PoolSetting { key: string; start: string; end: string }
export interface OptionSetting { custom: boolean; value: string[]; inherited: string[]; locked: boolean }
export interface SubnetSettings {
  id: number; cidr: string; fingerprint: string; editable: boolean; hookPath: string; pools: PoolSetting[];
  gateway: OptionSetting; dnsServers: OptionSetting; domainName: OptionSetting;
  leaseTime: { value: number; min: number; max: number; default: number };
}
```

`web/src/api/hooks.ts` (import the type; add to `qk`: `subnetSettings: (id: number) => ["subnet-settings", id] as const,`):

```ts
// Loaded once per opened form: a background refetch must not replace what the user is editing.
export const useSubnetSettings = (id: number) =>
  useQuery({
    queryKey: qk.subnetSettings(id),
    queryFn: () => api<SubnetSettings>("GET", `/kea/subnets/${id}/settings`),
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
```

`web/src/lib/subnetSettings.ts`:

```ts
import type { OptionSetting, PoolSetting, SubnetSettings } from "../api/types";

export type TimeUnit = "seconds" | "minutes" | "hours" | "days";
export const UNIT_SECONDS: Record<TimeUnit, number> = { seconds: 1, minutes: 60, hours: 3600, days: 86400 };

export interface PoolRow extends PoolSetting { id: number }
export interface OptionState { custom: boolean; text: string }
export interface SettingsForm {
  pools: PoolRow[];
  gateway: OptionState;
  dnsServers: OptionState;
  domainName: OptionState;
  leaseAmount: string;
  leaseUnit: TimeUnit;
  useDefaultLease: boolean;
}
export interface OptionInput { custom: boolean; value: string[] }
export interface SubnetSettingsInput {
  expectedFingerprint: string;
  pools: PoolSetting[];
  gateway: OptionInput;
  dnsServers: OptionInput;
  domainName: OptionInput;
  leaseTime: number;
  useDefaultLeaseTime: boolean;
  confirm: boolean;
}

export function splitSeconds(total: number): { amount: number; unit: TimeUnit } {
  for (const unit of ["days", "hours", "minutes"] as const) {
    if (total > 0 && total % UNIT_SECONDS[unit] === 0) return { amount: total / UNIT_SECONDS[unit], unit };
  }
  return { amount: total, unit: "seconds" };
}

export function formatSeconds(total: number): string {
  const { amount, unit } = splitSeconds(total);
  return `${amount} ${amount === 1 ? unit.slice(0, -1) : unit}`;
}

const optionState = (o: OptionSetting): OptionState => ({ custom: o.custom, text: o.value.join(", ") });

export function toForm(s: SubnetSettings): SettingsForm {
  const lease = splitSeconds(s.leaseTime.value);
  return {
    pools: s.pools.map((p, id) => ({ id, ...p })),
    gateway: optionState(s.gateway),
    dnsServers: optionState(s.dnsServers),
    domainName: optionState(s.domainName),
    leaseAmount: String(lease.amount),
    leaseUnit: lease.unit,
    useDefaultLease: false,
  };
}

const splitList = (text: string) => text.split(",").map((v) => v.trim()).filter(Boolean);

function optionInput(state: OptionState, loaded: OptionSetting, split: (t: string) => string[]): OptionInput {
  if (loaded.locked) return { custom: loaded.custom, value: loaded.value };
  return { custom: state.custom, value: state.custom ? split(state.text) : [] };
}

export function toInput(f: SettingsForm, s: SubnetSettings, confirm: boolean): SubnetSettingsInput {
  return {
    expectedFingerprint: s.fingerprint,
    pools: f.pools.map(({ key, start, end }) => ({ key, start: start.trim(), end: end.trim() })),
    gateway: optionInput(f.gateway, s.gateway, splitList),
    dnsServers: optionInput(f.dnsServers, s.dnsServers, splitList),
    domainName: optionInput(f.domainName, s.domainName, (t) => [t.trim()]),
    leaseTime: f.useDefaultLease ? s.leaseTime.value : Number(f.leaseAmount) * UNIT_SECONDS[f.leaseUnit],
    useDefaultLeaseTime: f.useDefaultLease,
    confirm,
  };
}

// Catches incomplete input. The server checks everything else.
export function checkForm(f: SettingsForm): string | null {
  if (f.pools.some((p) => !p.start.trim() || !p.end.trim())) return "Every pool needs a start and an end address.";
  const options: [string, OptionState][] = [["gateway", f.gateway], ["DNS servers", f.dnsServers], ["domain name", f.domainName]];
  for (const [label, o] of options) {
    if (o.custom && !o.text.trim()) return `Enter a value for the ${label}, or use the inherited one.`;
  }
  if (!f.useDefaultLease && !/^[1-9]\d*$/.test(f.leaseAmount.trim())) return "The lease time must be a whole number.";
  return null;
}
```

- [ ] **Step 4: Run the test and type check**

Run: `cd web && npm test -- --run src/lib/subnetSettings.test.ts && npx tsc --noEmit`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add web/src && git commit -m "feat(web): add subnet settings form logic"
```

---

### Task 7: Form, modal and Subnets page button

**Files:**
- Create: `web/src/components/SubnetSettingsForm.tsx`, `web/src/components/SubnetSettingsModal.tsx`
- Modify: `web/src/pages/SubnetsPage.tsx`
- Test: `web/src/components/SubnetSettingsModal.test.tsx`

**Interfaces:**
- Consumes: everything from Task 6; `withConfirm`, `Ask`, `notifyOk`, `describeError`, `ApiError`
- Produces: `<SubnetSettingsForm settings onDone onCancel onReload ask? />`, `<SubnetSettingsModal keaSubnetId onClose ask? />`

- [ ] **Step 1: Write the failing tests**

```tsx
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { SubnetSettings } from "../api/types";
import { renderWithProviders } from "../test/render";
import { SubnetSettingsModal } from "./SubnetSettingsModal";

const settings: SubnetSettings = {
  id: 1, cidr: "192.168.1.0/24", fingerprint: "fp1", editable: true, hookPath: "/h/libdhcp_subnet_cmds.so",
  pools: [{ key: "192.168.1.100-192.168.1.200", start: "192.168.1.100", end: "192.168.1.200" }],
  gateway: { custom: true, value: ["192.168.1.1"], inherited: [], locked: false },
  dnsServers: { custom: false, value: [], inherited: ["1.1.1.1"], locked: false },
  domainName: { custom: false, value: [], inherited: [], locked: false },
  leaseTime: { value: 3600, min: 3600, max: 3600, default: 7200 },
};

type Call = { url: string; method: string; body: any };

function mockFetch(responses: { status: number; body: unknown }[]): Call[] {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init: RequestInit) => {
      calls.push({ url, method: init.method ?? "GET", body: init.body ? JSON.parse(init.body as string) : undefined });
      const r = responses.shift() ?? { status: 500, body: { error: "unexpected request" } };
      return new Response(JSON.stringify(r.body), { status: r.status });
    }),
  );
  return calls;
}
const puts = (calls: Call[]) => calls.filter((c) => c.method === "PUT");

afterEach(() => vi.unstubAllGlobals());

test("resizes a pool, overrides DNS and saves after confirmation", async () => {
  const calls = mockFetch([
    { status: 200, body: settings },
    { status: 422, body: { error: "confirmation required", warnings: ["1 active lease"] } },
    { status: 200, body: settings },
  ]);
  const onClose = vi.fn();
  const ask = vi.fn(() => true);
  renderWithProviders(<SubnetSettingsModal keaSubnetId={1} onClose={onClose} ask={ask} />);
  const end = await screen.findByLabelText("Pool 1 end");
  await userEvent.clear(end);
  await userEvent.type(end, "192.168.1.150");
  await userEvent.click(screen.getByLabelText("Custom DNS servers"));
  expect(screen.getByLabelText("DNS servers")).toHaveValue("1.1.1.1");
  await userEvent.type(screen.getByLabelText("DNS servers"), ", 9.9.9.9");
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(ask).toHaveBeenCalledWith(["1 active lease"]);
  const sent = puts(calls);
  expect(sent.map((c) => c.body.confirm)).toEqual([false, true]);
  expect(sent[0].url).toBe("/api/kea/subnets/1/settings");
  expect(sent[0].body).toMatchObject({
    expectedFingerprint: "fp1",
    pools: [{ key: "192.168.1.100-192.168.1.200", start: "192.168.1.100", end: "192.168.1.150" }],
    dnsServers: { custom: true, value: ["1.1.1.1", "9.9.9.9"] },
  });
});

test("adds and removes pools and uses the default lease time", async () => {
  const calls = mockFetch([{ status: 200, body: settings }, { status: 200, body: settings }]);
  const onClose = vi.fn();
  renderWithProviders(<SubnetSettingsModal keaSubnetId={1} onClose={onClose} />);
  await userEvent.click(await screen.findByRole("button", { name: "Add pool" }));
  await userEvent.click(screen.getByRole("button", { name: "Remove pool 1" }));
  await userEvent.type(screen.getByLabelText("Pool 1 start"), "192.168.1.20");
  await userEvent.type(screen.getByLabelText("Pool 1 end"), "192.168.1.30");
  await userEvent.click(screen.getByRole("button", { name: "Use server default" }));
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(puts(calls)[0].body).toMatchObject({
    pools: [{ key: "", start: "192.168.1.20", end: "192.168.1.30" }],
    useDefaultLeaseTime: true,
  });
});

test("without the hook the form is read-only and shows the line to add", async () => {
  mockFetch([{ status: 200, body: { ...settings, editable: false } }]);
  renderWithProviders(<SubnetSettingsModal keaSubnetId={1} onClose={() => {}} />);
  expect(await screen.findByText(/"library": "\/h\/libdhcp_subnet_cmds.so"/)).toBeInTheDocument();
  expect(screen.getByLabelText("Pool 1 end")).toBeDisabled();
  expect(screen.queryByRole("button", { name: "Save" })).not.toBeInTheDocument();
});

test("a locked option cannot be edited", async () => {
  mockFetch([{ status: 200, body: { ...settings, gateway: { ...settings.gateway, locked: true } } }]);
  renderWithProviders(<SubnetSettingsModal keaSubnetId={1} onClose={() => {}} />);
  expect(await screen.findByLabelText("Gateway")).toBeDisabled();
  expect(screen.getByLabelText("Custom gateway")).toBeDisabled();
});

test("a conflict keeps the input and the old fingerprint until the user reloads", async () => {
  const conflict = { status: 409, body: { error: "the subnet was changed" } };
  const calls = mockFetch([
    { status: 200, body: settings },
    conflict,
    conflict,
    { status: 200, body: { ...settings, fingerprint: "fp2", gateway: { ...settings.gateway, value: ["192.168.1.2"] } } },
    { status: 200, body: settings },
  ]);
  const onClose = vi.fn();
  renderWithProviders(<SubnetSettingsModal keaSubnetId={1} onClose={onClose} />);
  const gw = await screen.findByLabelText("Gateway");
  await userEvent.clear(gw);
  await userEvent.type(gw, "192.168.1.9");
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  expect(await screen.findByText("the subnet was changed")).toBeInTheDocument();
  window.dispatchEvent(new Event("visibilitychange")); // what makes TanStack Query refetch on focus
  expect(screen.getByLabelText("Gateway")).toHaveValue("192.168.1.9");
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(puts(calls)).toHaveLength(2));
  expect(puts(calls)[1].body.expectedFingerprint).toBe("fp1");
  await userEvent.click(await screen.findByRole("button", { name: "Reload current settings" }));
  await waitFor(() => expect(screen.getByLabelText("Gateway")).toHaveValue("192.168.1.2"));
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(puts(calls)[2].body.expectedFingerprint).toBe("fp2");
});
```

- [ ] **Step 2: Run them**

Run: `cd web && npm test -- --run src/components/SubnetSettingsModal.test.tsx`
Expected: FAIL, cannot resolve `./SubnetSettingsModal`

- [ ] **Step 3: Create `SubnetSettingsForm.tsx`**

```tsx
import { useState, type FormEvent } from "react";
import { Alert, Button, Code, Group, Select, Stack, Switch, Text, TextInput, Title } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, ApiError, describeError } from "../api/client";
import type { OptionSetting, SubnetSettings } from "../api/types";
import { withConfirm, type Ask } from "../lib/confirm";
import { notifyOk } from "../lib/notify";
import { checkForm, formatSeconds, splitSeconds, toForm, toInput, type OptionState, type PoolRow, type TimeUnit } from "../lib/subnetSettings";

interface Props {
  settings: SubnetSettings;
  onDone: () => void;
  onCancel: () => void;
  onReload: () => void;
  ask?: Ask;
}

interface OptionFieldProps {
  label: string;
  customLabel: string;
  hint?: string;
  loaded: OptionSetting;
  state: OptionState;
  disabled: boolean;
  onChange: (s: OptionState) => void;
}

function OptionField({ label, customLabel, hint, loaded, state, disabled, onChange }: OptionFieldProps) {
  const inherited = loaded.inherited.join(", ");
  const off = disabled || loaded.locked;
  return (
    <Stack gap={4}>
      <Switch
        label={customLabel}
        checked={state.custom}
        disabled={off}
        onChange={(e) => onChange({ custom: e.currentTarget.checked, text: state.text || inherited })}
      />
      {state.custom ? (
        <TextInput
          label={label}
          description={loaded.locked ? "Set in a way this app cannot edit. Change it in kea-dhcp4.conf." : hint}
          value={state.text}
          disabled={off}
          onChange={(e) => onChange({ custom: true, text: e.currentTarget.value })}
        />
      ) : (
        <Text size="sm" c="dimmed">{label}: {inherited ? `${inherited} (inherited)` : "not set"}</Text>
      )}
    </Stack>
  );
}

export function SubnetSettingsForm({ settings, onDone, onCancel, onReload, ask }: Props) {
  const qc = useQueryClient();
  const [form, setForm] = useState(() => toForm(settings));
  const [error, setError] = useState<string | null>(null);
  const [conflict, setConflict] = useState(false);
  const [busy, setBusy] = useState(false);
  const readOnly = !settings.editable;
  const { min, max, default: serverDefault } = settings.leaseTime;

  const change = (part: Partial<typeof form>) => setForm((f) => ({ ...f, ...part }));
  const changePool = (id: number, part: Partial<PoolRow>) =>
    setForm((f) => ({ ...f, pools: f.pools.map((p) => (p.id === id ? { ...p, ...part } : p)) }));
  const addPool = () =>
    setForm((f) => ({ ...f, pools: [...f.pools, { id: Math.max(-1, ...f.pools.map((p) => p.id)) + 1, key: "", start: "", end: "" }] }));

  function useDefaultLease() {
    const d = splitSeconds(serverDefault);
    change({ leaseAmount: String(d.amount), leaseUnit: d.unit, useDefaultLease: true });
  }

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const problem = checkForm(form);
    setError(problem);
    setConflict(false);
    if (problem) return;
    setBusy(true);
    try {
      const saved = await withConfirm(
        (confirm) => api<SubnetSettings>("PUT", `/kea/subnets/${settings.id}/settings`, toInput(form, settings, confirm)),
        ask,
      );
      if (!saved) return; // the user declined the warnings
      notifyOk(`DHCP settings of ${settings.cidr} saved`);
      onDone();
      await qc.invalidateQueries();
    } catch (err) {
      setError(describeError(err));
      setConflict(err instanceof ApiError && err.status === 409);
    } finally {
      setBusy(false);
    }
  }

  return (
    <form onSubmit={submit}>
      <Stack>
        <Text size="sm">Kea subnet <Code>{settings.cidr}</Code> (id {settings.id})</Text>
        {readOnly && (
          <Alert color="yellow" title="Read-only">
            Kea has not loaded the subnet commands. Add this line to hooks-libraries in kea-dhcp4.conf and restart Kea:
            <Code block>{`{ "library": "${settings.hookPath}" }`}</Code>
          </Alert>
        )}
        <Title order={5}>Pools</Title>
        {form.pools.length === 0 && <Text size="sm" c="dimmed">No pools. Only devices with a reservation get an address.</Text>}
        {form.pools.map((p, i) => (
          <Group key={p.id} align="flex-end" wrap="nowrap">
            <TextInput flex={1} label={`Pool ${i + 1} start`} value={p.start} disabled={readOnly} onChange={(e) => changePool(p.id, { start: e.currentTarget.value })} />
            <TextInput flex={1} label={`Pool ${i + 1} end`} value={p.end} disabled={readOnly} onChange={(e) => changePool(p.id, { end: e.currentTarget.value })} />
            {!readOnly && (
              <Button color="red" variant="light" aria-label={`Remove pool ${i + 1}`} onClick={() => change({ pools: form.pools.filter((x) => x.id !== p.id) })}>
                Remove
              </Button>
            )}
          </Group>
        ))}
        {!readOnly && <Group><Button size="xs" variant="default" onClick={addPool}>Add pool</Button></Group>}
        <Title order={5}>Options</Title>
        <OptionField label="Gateway" customLabel="Custom gateway" loaded={settings.gateway} state={form.gateway} disabled={readOnly} onChange={(gateway) => change({ gateway })} />
        <OptionField label="DNS servers" customLabel="Custom DNS servers" hint="Separate addresses with commas." loaded={settings.dnsServers} state={form.dnsServers} disabled={readOnly} onChange={(dnsServers) => change({ dnsServers })} />
        <OptionField label="Domain name" customLabel="Custom domain name" loaded={settings.domainName} state={form.domainName} disabled={readOnly} onChange={(domainName) => change({ domainName })} />
        <Title order={5}>Lease time</Title>
        <Group align="flex-end" wrap="nowrap">
          <TextInput
            flex={1}
            label="Lease time"
            inputMode="numeric"
            value={form.leaseAmount}
            disabled={readOnly}
            onChange={(e) => change({ leaseAmount: e.currentTarget.value, useDefaultLease: false })}
          />
          <Select
            flex={1}
            aria-label="Lease time unit"
            data={["seconds", "minutes", "hours", "days"]}
            value={form.leaseUnit}
            disabled={readOnly}
            allowDeselect={false}
            onChange={(v) => change({ leaseUnit: (v ?? "seconds") as TimeUnit, useDefaultLease: false })}
          />
        </Group>
        <Text size="sm" c="dimmed">
          Server default: {formatSeconds(serverDefault)}.
          {min !== max && ` This subnet allows ${formatSeconds(min)} to ${formatSeconds(max)}.`}
          {" "}Using the default copies it to this subnet. Later changes to the default will not follow.
        </Text>
        {!readOnly && <Group><Button size="xs" variant="default" onClick={useDefaultLease}>Use server default</Button></Group>}
        {error && (
          <Alert color="red">
            <Text size="sm">{error}</Text>
            {conflict && <Button mt="xs" size="xs" variant="light" onClick={onReload}>Reload current settings</Button>}
          </Alert>
        )}
        <Group justify="flex-end">
          <Button variant="default" onClick={onCancel}>{readOnly ? "Close" : "Cancel"}</Button>
          {!readOnly && <Button type="submit" loading={busy}>Save</Button>}
        </Group>
      </Stack>
    </form>
  );
}
```

Name the default-lease handler `applyDefaultLease` if a linter reads `useDefaultLease()` as a hook.

- [ ] **Step 4: Create `SubnetSettingsModal.tsx`**

```tsx
import { useState } from "react";
import { Alert, Loader, Modal } from "@mantine/core";
import { useMediaQuery } from "@mantine/hooks";
import { describeError } from "../api/client";
import { useSubnetSettings } from "../api/hooks";
import type { Ask } from "../lib/confirm";
import { SubnetSettingsForm } from "./SubnetSettingsForm";

interface Props {
  keaSubnetId: number;
  onClose: () => void;
  ask?: Ask;
}

export function SubnetSettingsModal({ keaSubnetId, onClose, ask }: Props) {
  const phone = useMediaQuery("(max-width: 48em)");
  const q = useSubnetSettings(keaSubnetId);
  const [version, setVersion] = useState(0); // a new key gives the form fresh state after a reload

  async function reload() {
    const r = await q.refetch();
    if (r.isSuccess) setVersion((v) => v + 1);
  }

  return (
    <Modal opened onClose={onClose} title="DHCP settings" size="lg" fullScreen={phone}>
      {q.isPending && <Loader />}
      {q.isError && <Alert color="red">{describeError(q.error)}</Alert>}
      {q.data && <SubnetSettingsForm key={version} settings={q.data} onDone={onClose} onCancel={onClose} onReload={() => void reload()} ask={ask} />}
    </Modal>
  );
}
```

- [ ] **Step 5: Add the button** in `SubnetsPage.tsx`. Import the modal, add state, a first button in each row's button group, and the modal before the closing `</Stack>`:

```tsx
import { SubnetSettingsModal } from "../components/SubnetSettingsModal";

  const [settingsFor, setSettingsFor] = useState<number | null>(null);

                      {s.keaSubnetId !== null && (
                        <Button size="xs" variant="default" onClick={() => setSettingsFor(s.keaSubnetId)}>DHCP settings</Button>
                      )}

      {settingsFor !== null && <SubnetSettingsModal keaSubnetId={settingsFor} onClose={() => setSettingsFor(null)} />}
```

Change the table's `minWidth` from 560 to 680 so the extra button fits.

- [ ] **Step 6: Run all web checks**

Run: `cd web && npm test -- --run && npm run build`
Expected: PASS

- [ ] **Step 7: Commit**

```bash
git add web/src && git commit -m "feat(web): edit Kea subnet settings"
```

---

### Task 8: Dev config, docs and end-to-end check

**Files:**
- Modify: `dev/kea/kea-dhcp4.conf`, `README.md`, `CLAUDE.md`

- [ ] **Step 1: Load the hook in the dev config.** Make `hooks-libraries` in `dev/kea/kea-dhcp4.conf`:

```json
    "hooks-libraries": [
      { "library": "/usr/lib/kea/hooks/libdhcp_lease_cmds.so" },
      { "library": "/usr/lib/kea/hooks/libdhcp_host_cmds.so" },
      { "library": "/usr/lib/kea/hooks/libdhcp_subnet_cmds.so" }
    ],
```

- [ ] **Step 2: Update `README.md`.** Replace the Subnets feature line:

```markdown
- **Subnets**: import them from Kea, or add your own. Turn background scans on or off for each one. **DHCP settings** edits a Kea subnet's pools, gateway, DNS servers, domain name and lease time.
```

In "Kea prerequisites", add `libdhcp_subnet_cmds.so` to the `hooks-libraries` example, followed by:

```markdown
   `libdhcp_subnet_cmds.so` is only needed to edit subnet settings. Without it, those settings are read-only and the rest of the app works. On Debian and Ubuntu packages the directory is usually `/usr/lib/x86_64-linux-gnu/kea/hooks/`.
```

In the development section, note that an existing `dev/run/kea/kea-dhcp4.conf` is not overwritten by `make dev-up`, so the hook line must be added there by hand.

- [ ] **Step 3: Update `CLAUDE.md`.** After the "Kea write sequence" section:

```markdown
### Subnet settings (`inventory/subnetdoc.go`, `inventory/subnetsettings.go`)
`subnetDoc` holds one subnet from `config-get` as generic JSON, so unknown fields survive. `apply` returns a changed copy and leaves untouched parts exactly as Kea had them. Never send `reservations` in `subnet4-update`: Kea refuses it and keeps the existing ones. The fingerprint (SHA-256 of the subnet without reservations) is the optimistic check. If `subnet4-update` gets no answer, the old subnet is sent back.
```

- [ ] **Step 4: Test end to end** on a separate container and data directory, leaving `dev/run` alone. `$S` is a new empty scratch directory.

```bash
cp -r dev/kea "$S/etc" && mkdir "$S/data" && chmod -R a+rwX "$S/etc"
docker run -d --name ipam-e2e-kea --cap-add NET_RAW --cap-add NET_BIND_SERVICE -p 127.0.0.1:18999:8000 \
  -v "$S/etc:/etc/kea" docker.cloudsmith.io/isc/docker/kea-dhcp4:3.2.1
KEA_URL=http://127.0.0.1:18999/ ./dev/seed.sh
make web
( set -a; . ./dev/ipam.env; KEA_URL=http://127.0.0.1:18999/ IPAM_LISTEN=127.0.0.1:18080 IPAM_DATA_DIR="$S/data"; go run ./cmd/ipam )
```

In a browser at `http://127.0.0.1:18080` (admin/admin; AdGuard shows as unreachable, which is expected):

1. Subnets → Import from Kea → DHCP settings on `10.89.0.0/24`.
2. Set the pool end to `10.89.0.120`. Expect a warning listing `.150`, `.151` and `.152`. Confirm it.
3. Set a gateway, two DNS servers, a domain name and a lease time. Save, reopen, and check the values.
4. Set the options back to inherited and use the default lease time. Save and reopen.
5. Try an overlapping pool. Expect a clear error and no change.
6. Check the layout at phone width.

Then check the file Kea wrote:

```bash
python3 -c "import json,sys; s=json.load(open(sys.argv[1]))['Dhcp4']['subnet4'][0]; print(s['pools'], s['option-data'], s['valid-lifetime'], len(s['reservations']))" "$S/etc/kea-dhcp4.conf"
```

Expected: the new pool and values, and `2` reservations.

- [ ] **Step 5: Clean up.** Stop the app you started, then `docker rm -f ipam-e2e-kea`.

- [ ] **Step 6: Run every check**

Run: `gofmt -l cmd internal web/embed.go; go vet ./... && go test -race ./... && (cd web && npm test -- --run && npm run build)`
Expected: no gofmt output, PASS

- [ ] **Step 7: Commit**

```bash
git add dev/kea README.md CLAUDE.md && git commit -m "docs: document Kea subnet settings"
```
