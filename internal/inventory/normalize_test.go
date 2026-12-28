package inventory

import (
	"strings"
	"testing"
)

// Review focus 3: MACs typed in other formats normalize to one form.
func TestNormalizeMAC(t *testing.T) {
	for _, in := range []string{"aa:bb:cc:dd:ee:ff", "AA:BB:CC:DD:EE:FF", "aa-bb-cc-dd-ee-ff", "aabb.ccdd.eeff", " AA-bb-CC-dd-EE-ff "} {
		got, err := NormalizeMAC(in)
		if err != nil || got != "aa:bb:cc:dd:ee:ff" {
			t.Errorf("NormalizeMAC(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "aa:bb:cc", "zz:bb:cc:dd:ee:ff", "00:00:00:00:fe:80:00:00:00:00:00:00:02:00:5e:10:00:00:00:01"} {
		_, err := NormalizeMAC(bad)
		wantErr[*ValidationError](t, err)
	}
}

func TestParseIPv4(t *testing.T) {
	if a, err := ParseIPv4(" 192.168.1.5 "); err != nil || a.String() != "192.168.1.5" {
		t.Fatalf("got %v, %v", a, err)
	}
	for _, bad := range []string{"", "fd00::1", "300.1.1.1", "192.168.1"} {
		_, err := ParseIPv4(bad)
		wantErr[*ValidationError](t, err)
	}
}

func TestSuggestDNSName(t *testing.T) {
	cases := []struct{ host, domain, want string }{
		{"laptop", "lan", "laptop.lan"},
		{"Living Room TV", "lan", "living-room-tv.lan"},
		{"host.example.com", "lan", "host.lan"},
		{"", "lan", ""},
		{"--", "lan", ""},
		{"ÄBC", "lan", "bc.lan"},
		{"laptop", "", "laptop"},
		{strings.Repeat("a", 70), "lan", strings.Repeat("a", 63) + ".lan"},
	}
	for _, c := range cases {
		if got := SuggestDNSName(c.host, c.domain); got != c.want {
			t.Errorf("SuggestDNSName(%q, %q) = %q, want %q", c.host, c.domain, got, c.want)
		}
	}
}

func TestValidateDNSName(t *testing.T) {
	for _, ok := range []string{"nas.lan", "*.dev.lan", "my_host.lan", "a", "x-1.home.arpa"} {
		if err := ValidateDNSName(ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "bad name.lan", "-x.lan", "x-.lan", "x..lan", "a.*.lan", "*", strings.Repeat("a", 64) + ".lan", "UPPER.lan"} {
		if err := ValidateDNSName(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
