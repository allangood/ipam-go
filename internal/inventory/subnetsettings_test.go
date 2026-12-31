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
