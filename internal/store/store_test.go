package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func ptr[T any](v T) *T { return &v }

var ctx = context.Background()

func TestReopenKeepsDataAndSkipsMigrations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateSubnet(ctx, Subnet{CIDR: "192.168.1.0/24"}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	st2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st2.Close()
	subs, err := st2.ListSubnets(ctx)
	if err != nil || len(subs) != 1 || subs[0].CIDR != "192.168.1.0/24" {
		t.Fatalf("got %v, %v", subs, err)
	}
	var version int
	if err := st2.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != len(migrations) {
		t.Fatalf("user_version = %d, want %d", version, len(migrations))
	}
}

func TestSubnetCRUD(t *testing.T) {
	st := newTestStore(t)
	sub, err := st.CreateSubnet(ctx, Subnet{CIDR: "192.168.1.0/24", Name: "LAN", KeaSubnetID: ptr(int64(1)), ScanEnabled: true})
	if err != nil || sub.ID == 0 {
		t.Fatalf("create: %+v, %v", sub, err)
	}
	if _, err := st.CreateSubnet(ctx, Subnet{CIDR: "192.168.1.0/24"}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("want ErrDuplicate, got %v", err)
	}
	got, err := st.GetSubnet(ctx, sub.ID)
	if err != nil || got.Name != "LAN" || got.KeaSubnetID == nil || *got.KeaSubnetID != 1 || !got.ScanEnabled {
		t.Fatalf("get: %+v, %v", got, err)
	}
	got.Name, got.KeaSubnetID, got.ScanEnabled = "Home", nil, false
	if err := st.UpdateSubnet(ctx, got); err != nil {
		t.Fatal(err)
	}
	got2, _ := st.GetSubnet(ctx, sub.ID)
	if got2.Name != "Home" || got2.KeaSubnetID != nil || got2.ScanEnabled {
		t.Fatalf("update not applied: %+v", got2)
	}
	if err := st.DeleteSubnet(ctx, sub.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSubnet(ctx, sub.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := st.DeleteSubnet(ctx, sub.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound on second delete, got %v", err)
	}
	if err := st.UpdateSubnet(ctx, got); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound on update, got %v", err)
	}
}

func TestRecordScan(t *testing.T) {
	st := newTestStore(t)
	sub, _ := st.CreateSubnet(ctx, Subnet{CIDR: "192.168.1.0/24"})
	t1 := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(5 * time.Minute)
	if err := st.RecordScan(ctx, sub.ID, t1, map[string]float64{"192.168.1.10": 1.5, "192.168.1.11": 2}); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordScan(ctx, sub.ID, t2, map[string]float64{"192.168.1.10": 3}); err != nil {
		t.Fatal(err)
	}
	hosts, err := st.ListHosts(ctx, sub.ID)
	if err != nil || len(hosts) != 2 {
		t.Fatalf("hosts: %+v, %v", hosts, err)
	}
	by := map[string]Host{}
	for _, h := range hosts {
		by[h.IP] = h
	}
	h10, h11 := by["192.168.1.10"], by["192.168.1.11"]
	if !h10.Alive || !h10.FirstSeen.Equal(t1) || !h10.LastSeen.Equal(t2) || *h10.LastRTTMs != 3 {
		t.Errorf("host .10 wrong: %+v", h10)
	}
	if h11.Alive || !h11.LastSeen.Equal(t1) {
		t.Errorf("host .11 should be offline, last seen t1: %+v", h11)
	}
}

func TestSetHostNote(t *testing.T) {
	st := newTestStore(t)
	sub, _ := st.CreateSubnet(ctx, Subnet{CIDR: "192.168.1.0/24"})
	t1 := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	if err := st.RecordScan(ctx, sub.ID, t1, map[string]float64{"192.168.1.10": 1}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetHostNote(ctx, "192.168.1.10", sub.ID, "nas", "in the closet"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetHostNote(ctx, "192.168.1.99", sub.ID, "spare", ""); err != nil {
		t.Fatal(err)
	}
	hosts, _ := st.ListHosts(ctx, sub.ID)
	by := map[string]Host{}
	for _, h := range hosts {
		by[h.IP] = h
	}
	if h := by["192.168.1.10"]; !h.Alive || !h.FirstSeen.Equal(t1) || h.Label != "nas" || h.Note != "in the closet" {
		t.Errorf("note overwrote scan data: %+v", h)
	}
	if h := by["192.168.1.99"]; h.Label != "spare" || h.LastSeen != nil || h.Alive {
		t.Errorf("new labeled host wrong: %+v", h)
	}
}

func TestDeleteSubnetRemovesHostsAndRuns(t *testing.T) {
	st := newTestStore(t)
	sub, _ := st.CreateSubnet(ctx, Subnet{CIDR: "192.168.1.0/24"})
	if err := st.RecordScan(ctx, sub.ID, time.Now(), map[string]float64{"192.168.1.10": 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.StartScanRun(ctx, sub.ID, "manual", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteSubnet(ctx, sub.ID); err != nil {
		t.Fatal(err)
	}
	hosts, _ := st.ListHosts(ctx, sub.ID)
	run, _ := st.LastScanRun(ctx, sub.ID)
	if len(hosts) != 0 || run != nil {
		t.Fatalf("cascade failed: hosts=%v run=%v", hosts, run)
	}
}

func TestScanRuns(t *testing.T) {
	st := newTestStore(t)
	sub, _ := st.CreateSubnet(ctx, Subnet{CIDR: "192.168.1.0/24"})
	if run, err := st.LastScanRun(ctx, sub.ID); run != nil || err != nil {
		t.Fatalf("want nil, nil; got %v, %v", run, err)
	}
	t1 := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	id, err := st.StartScanRun(ctx, sub.ID, "manual", t1)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.FinishScanRun(ctx, id, t1.Add(3*time.Second), 7, ""); err != nil {
		t.Fatal(err)
	}
	run, err := st.GetScanRun(ctx, id)
	if err != nil || run.AliveCount != 7 || run.Trigger != "manual" || run.FinishedAt == nil || !run.StartedAt.Equal(t1) {
		t.Fatalf("run: %+v, %v", run, err)
	}
	id2, err := st.StartScanRun(ctx, sub.ID, "scheduled", t1.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.FinishScanRun(ctx, id2, t1.Add(time.Minute), 0, "boom"); err != nil {
		t.Fatal(err)
	}
	last, _ := st.LastScanRun(ctx, sub.ID)
	if last.ID != id2 || last.Error != "boom" {
		t.Fatalf("last: %+v", last)
	}
}

func TestDNSLinks(t *testing.T) {
	st := newTestStore(t)
	l := DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:ff", IP: "192.168.1.50", DNSName: "laptop.lan"}
	if err := st.UpsertDNSLink(ctx, l); err != nil {
		t.Fatal(err)
	}
	l.IP = "192.168.1.51"
	if err := st.UpsertDNSLink(ctx, l); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:ff")
	if err != nil || got == nil || got.IP != "192.168.1.51" || got.DNSName != "laptop.lan" {
		t.Fatalf("get: %+v, %v", got, err)
	}
	all, _ := st.ListDNSLinks(ctx)
	if len(all) != 1 {
		t.Fatalf("want 1 link, got %d", len(all))
	}
	if err := st.DeleteDNSLink(ctx, 1, "aa:bb:cc:dd:ee:ff"); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:ff"); got != nil {
		t.Fatalf("still there: %+v", got)
	}
	if err := st.DeleteDNSLink(ctx, 1, "aa:bb:cc:dd:ee:ff"); err != nil {
		t.Fatalf("deleting a missing link must not fail: %v", err)
	}
	if err := st.UpsertDNSLink(ctx, l); err != nil {
		t.Fatal(err)
	}
	all, _ = st.ListDNSLinks(ctx)
	if err := st.DeleteDNSLinkByID(ctx, all[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteDNSLinkByID(ctx, all[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestChangeLog(t *testing.T) {
	st := newTestStore(t)
	for i, a := range []string{"one", "two", "three"} {
		if err := st.AddChange(ctx, Change{Time: time.Unix(int64(1000+i), 0), Action: a, Target: "t", Result: "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	page, total, err := st.ListChanges(ctx, ChangeQuery{Limit: 2})
	if err != nil || total != 3 || len(page) != 2 || page[0].Action != "three" || string(page[0].Details) != "{}" {
		t.Fatalf("page 1: %+v total=%d err=%v", page, total, err)
	}
	page2, _, _ := st.ListChanges(ctx, ChangeQuery{Limit: 2, Offset: 2})
	if len(page2) != 1 || page2[0].Action != "one" {
		t.Fatalf("page 2: %+v", page2)
	}
}

func TestChangeLogFilterAndSort(t *testing.T) {
	st := newTestStore(t)
	for i, c := range []Change{
		{Action: "reservation.add", Target: "aa:bb", Result: "ok", Details: json.RawMessage(`{"ip":"10.0.0.5"}`)},
		{Action: "dns.add", Target: "nas.lan", Result: "error", Message: "AdGuard said 100% NO"},
		{Action: "Config.Write", Target: "kea", Result: "ok"},
	} {
		c.Time = time.Unix(int64(1000+i), 0)
		if err := st.AddChange(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	actions := func(q ChangeQuery) ([]string, int) {
		t.Helper()
		if q.Limit == 0 {
			q.Limit = 10
		}
		cs, total, err := st.ListChanges(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range cs {
			out = append(out, c.Action)
		}
		return out, total
	}
	cases := []struct {
		q     ChangeQuery
		want  string
		total int
	}{
		{ChangeQuery{}, "Config.Write dns.add reservation.add", 3},
		{ChangeQuery{Asc: true}, "reservation.add dns.add Config.Write", 3},
		{ChangeQuery{Sort: "action", Asc: true}, "Config.Write dns.add reservation.add", 3},
		{ChangeQuery{Search: "10.0.0.5"}, "reservation.add", 1}, // details
		{ChangeQuery{Search: "NAS"}, "dns.add", 1},              // target, case ignored
		{ChangeQuery{Search: "100%"}, "dns.add", 1},             // message, % is literal
		{ChangeQuery{Search: "%"}, "dns.add", 1},
		{ChangeQuery{Search: "_"}, "", 0},
		{ChangeQuery{Result: "ok"}, "Config.Write reservation.add", 2},
		{ChangeQuery{Result: "ok", Search: "kea"}, "Config.Write", 1},
		{ChangeQuery{Limit: 1, Offset: 1}, "dns.add", 3},
	}
	for _, c := range cases {
		got, total := actions(c.q)
		if strings.Join(got, " ") != c.want || total != c.total {
			t.Errorf("%+v: got %v total=%d, want %q total=%d", c.q, got, total, c.want, c.total)
		}
	}
	if ValidChangeSort("id; DROP TABLE change_log") || !ValidChangeSort("") || !ValidChangeSort("target") {
		t.Fatal("ValidChangeSort")
	}
}

func TestSessions(t *testing.T) {
	st := newTestStore(t)
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	if err := st.CreateSession(ctx, "h1", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if ok, _ := st.SessionValid(ctx, "h1", now); !ok {
		t.Fatal("should be valid")
	}
	if ok, _ := st.SessionValid(ctx, "h1", now.Add(2*time.Hour)); ok {
		t.Fatal("should be expired")
	}
	if ok, _ := st.SessionValid(ctx, "nope", now); ok {
		t.Fatal("unknown token valid")
	}
	st.DeleteSession(ctx, "h1")
	if ok, _ := st.SessionValid(ctx, "h1", now); ok {
		t.Fatal("deleted session still valid")
	}
	if err := st.CreateSession(ctx, "h2", now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, "h3", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	count := func(hash string) int {
		var n int
		if err := st.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sessions WHERE token_hash = ?", hash).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count("h2") != 1 {
		t.Fatal("expired session should exist before purge")
	}
	if err := st.PurgeExpiredSessions(ctx, now); err != nil {
		t.Fatal(err)
	}
	if count("h2") != 0 {
		t.Fatal("expired session not purged")
	}
	if count("h3") != 1 {
		t.Fatal("valid session was purged")
	}
}
