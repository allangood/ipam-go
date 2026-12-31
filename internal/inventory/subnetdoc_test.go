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
