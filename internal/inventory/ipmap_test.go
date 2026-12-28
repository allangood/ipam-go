package inventory

import (
	"errors"
	"strings"
	"testing"
	"time"

	"ipam/internal/adguard"
	"ipam/internal/kea"
)

func TestClassifyOrder(t *testing.T) {
	cases := []struct {
		reserved, leased, alive, seen bool
		want                          IPStatus
	}{
		{true, true, true, true, StatusReserved},
		{false, true, true, true, StatusDHCP},
		{false, false, true, true, StatusFixed},
		{false, false, false, true, StatusOffline},
		{false, false, false, false, StatusFree},
	}
	for _, c := range cases {
		if got := classify(c.reserved, c.leased, c.alive, c.seen); got != c.want {
			t.Errorf("classify(%v,%v,%v,%v) = %s, want %s", c.reserved, c.leased, c.alive, c.seen, got, c.want)
		}
	}
}

// setupMap builds 192.168.1.0/29 (hosts .1–.6):
// .1 reserved, .2 active lease, .3 replies (fixed), .4 replied before (offline), .5 expired lease (free), .6 label only (free).
func setupMap(t *testing.T) (*testEnv, int64) {
	t.Helper()
	e := newTestEnv(t)
	e.kea.subnets = append(e.kea.subnets, kea.Subnet{ID: 7, CIDR: "192.168.1.0/29"})
	e.kea.reservations[7] = []kea.Reservation{{SubnetID: 7, HWAddress: "aa:bb:cc:00:00:01", IPAddress: "192.168.1.1", Hostname: "router"}}
	cltt := testNow.Add(-time.Hour).Unix()
	e.kea.leases = []kea.Lease{
		{IPAddress: "192.168.1.2", HWAddress: "aa:bb:cc:00:00:02", Hostname: "laptop", SubnetID: 7, CLTT: cltt, ValidLft: 7200},
		{IPAddress: "192.168.1.5", HWAddress: "aa:bb:cc:00:00:05", SubnetID: 7, CLTT: cltt, ValidLft: 60},
		{IPAddress: "10.0.0.9", HWAddress: "aa:bb:cc:00:00:09", SubnetID: 3, CLTT: cltt, ValidLft: 7200},
	}
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.3"}, {Domain: "files.lan", Answer: "192.168.1.3"}}
	sub, err := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/29", KeaSubnetID: ptr(int64(7))})
	if err != nil {
		t.Fatal(err)
	}
	t1 := testNow.Add(-10 * time.Minute)
	e.st.RecordScan(ctx, sub.ID, t1, map[string]float64{"192.168.1.3": 1, "192.168.1.4": 2})
	e.st.RecordScan(ctx, sub.ID, testNow, map[string]float64{"192.168.1.3": 1.5})
	e.st.SetHostNote(ctx, "192.168.1.6", sub.ID, "spare", "for the printer")
	return e, sub.ID
}

func entryMap(m IPMap) map[string]IPEntry {
	out := map[string]IPEntry{}
	for _, e := range m.Entries {
		out[e.IP] = e
	}
	return out
}

func TestIPMapStatuses(t *testing.T) {
	e, id := setupMap(t)
	m, err := e.svc.IPMap(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Entries) != 6 || m.Truncated || m.KeaError != "" || m.DNSError != "" {
		t.Fatalf("map: %d entries, truncated=%v kea=%q dns=%q", len(m.Entries), m.Truncated, m.KeaError, m.DNSError)
	}
	if m.Entries[0].IP != "192.168.1.1" || m.Entries[5].IP != "192.168.1.6" {
		t.Fatalf("entries not in address order: %s … %s", m.Entries[0].IP, m.Entries[5].IP)
	}
	by := entryMap(m)
	want := map[string]IPStatus{
		"192.168.1.1": StatusReserved, "192.168.1.2": StatusDHCP, "192.168.1.3": StatusFixed,
		"192.168.1.4": StatusOffline, "192.168.1.5": StatusFree, "192.168.1.6": StatusFree,
	}
	for ip, st := range want {
		if by[ip].Status != st {
			t.Errorf("%s: status %s, want %s", ip, by[ip].Status, st)
		}
	}
	if r := by["192.168.1.1"]; r.MAC != "aa:bb:cc:00:00:01" || r.Hostname != "router" {
		t.Errorf("reserved entry: %+v", r)
	}
	if d := by["192.168.1.2"]; d.MAC != "aa:bb:cc:00:00:02" || d.Hostname != "laptop" || d.LeaseExpires == nil {
		t.Errorf("dhcp entry: %+v", d)
	}
	if f := by["192.168.1.3"]; !f.Alive || *f.RTTMs != 1.5 || strings.Join(f.DNSNames, ",") != "nas.lan,files.lan" {
		t.Errorf("fixed entry: %+v", f)
	}
	if o := by["192.168.1.4"]; o.Alive || o.LastSeen == nil {
		t.Errorf("offline entry: %+v", o)
	}
	if s := by["192.168.1.6"]; s.Label != "spare" || s.Note != "for the printer" {
		t.Errorf("label entry: %+v", s)
	}
}

func TestIPMapKeaDown(t *testing.T) {
	e, id := setupMap(t)
	e.kea.fail["Reservations"] = errors.New("connection refused")
	m, err := e.svc.IPMap(ctx, id)
	if err != nil {
		t.Fatalf("IPMap must not fail when Kea is down: %v", err)
	}
	by := entryMap(m)
	if !strings.Contains(m.KeaError, "connection refused") || by["192.168.1.1"].Status != StatusFree ||
		by["192.168.1.2"].Status != StatusFree || by["192.168.1.3"].Status != StatusFixed {
		t.Fatalf("kea=%q statuses: %s %s %s", m.KeaError, by["192.168.1.1"].Status, by["192.168.1.2"].Status, by["192.168.1.3"].Status)
	}
}

// Review focus 5: the subnet's Kea ID no longer exists in Kea.
func TestIPMapKeaSubnetRemoved(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.5.0/24", KeaSubnetID: ptr(int64(77))})
	m, err := e.svc.IPMap(ctx, sub.ID)
	if err != nil {
		t.Fatalf("IPMap must not fail: %v", err)
	}
	if !strings.Contains(m.KeaError, "not configured") || len(m.Entries) != 254 {
		t.Fatalf("kea=%q entries=%d", m.KeaError, len(m.Entries))
	}
}

// Review focus 5: a subnet larger than /22 lists only addresses the app knows about.
func TestIPMapLargeSubnetIsTruncated(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "10.0.0.0/16"})
	e.st.SetHostNote(ctx, "10.0.5.5", sub.ID, "x", "")
	e.dns.rewrites = []adguard.Rewrite{{Domain: "far.lan", Answer: "10.0.9.9"}, {Domain: "other.lan", Answer: "172.16.0.1"}}
	m, err := e.svc.IPMap(ctx, sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Truncated || len(m.Entries) != 2 || m.Entries[0].IP != "10.0.5.5" || m.Entries[1].IP != "10.0.9.9" {
		t.Fatalf("truncated=%v entries=%+v", m.Truncated, m.Entries)
	}
}

func TestIPMapDNSDown(t *testing.T) {
	e, id := setupMap(t)
	e.dns.fail["ListRewrites"] = errors.New("timeout")
	m, err := e.svc.IPMap(ctx, id)
	if err != nil || !strings.Contains(m.DNSError, "timeout") {
		t.Fatalf("dns=%q err=%v", m.DNSError, err)
	}
}

func TestIPMapNotFound(t *testing.T) {
	e := newTestEnv(t)
	if _, err := e.svc.IPMap(ctx, 42); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}
