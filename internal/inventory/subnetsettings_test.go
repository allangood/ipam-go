package inventory

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"ipam/internal/kea"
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

func countCalls(e *testEnv, name string) int {
	n := 0
	for _, c := range e.kea.callList() {
		if c == name {
			n++
		}
	}
	return n
}

func shrink(in *SubnetSettingsInput) {
	in.Pools = []PoolSetting{{in.Pools[0].Key, "192.168.1.100", "192.168.1.150"}}
}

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
	if len(w) != 1 || !containsAll(w[0], "11 active leases are outside the new pools, so these devices may", "192.168.1.160 (aa:bb:cc:00:01:a0, laptop)", "and 1 more") {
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
		"no gateway":      {func(in *SubnetSettingsInput) { in.Gateway = OptionInput{} }, "no gateway"},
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

// Kea writes each non-ASCII byte as \u00XX. Sending anything else back garbles the text.
func TestUpdateSubnetSettingsKeepsNonASCIIText(t *testing.T) {
	e := settingsEnv(t)
	e.kea.config = strings.Replace(settingsConfig, `"note":"keep"`, `"note":"Caf\u00c3\u00a9"`, 1)
	e.kea.fail["ConfigWrite"] = &kea.Error{Command: "config-write", Result: 1, Text: "permission denied"}
	_, err := save(t, e, shrink)
	wantErr[*StepError](t, err)
	if len(e.kea.sentSubnets) != 2 {
		t.Fatalf("want the change and its undo, got %q", e.kea.sentSubnets)
	}
	for _, sent := range e.kea.sentSubnets {
		if !strings.Contains(sent, `"note":"Caf\u00c3\u00a9"`) {
			t.Errorf("sent %s", sent)
		}
	}
}
