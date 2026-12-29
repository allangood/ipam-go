package inventory

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ipam/internal/kea"
	"ipam/internal/store"
)

func TestBackupsArePrunedToKeep(t *testing.T) {
	e := newTestEnv(t)
	n := 0
	e.svc.now = func() time.Time { n++; return testNow.Add(time.Duration(n) * time.Second) }
	for i := 0; i < 5; i++ {
		if err := e.svc.backupKeaConfig(ctx); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(e.backupDir)
	if len(entries) != 3 {
		t.Fatalf("want 3 backups, got %d", len(entries))
	}
	newest := testNow.Add(5*time.Second).UTC().Format("20060102T150405.000000000Z") + ".json"
	b, err := os.ReadFile(filepath.Join(e.backupDir, newest))
	if err != nil || string(b) != e.kea.config {
		t.Fatalf("newest backup %s: %q, %v", newest, b, err)
	}
	if fi, _ := os.Stat(filepath.Join(e.backupDir, newest)); fi.Mode().Perm() != 0o600 {
		t.Fatalf("backup mode %v, want 0600 (config-get can contain passwords)", fi.Mode().Perm())
	}
}

func TestBackupFailsWhenKeaFails(t *testing.T) {
	e := newTestEnv(t)
	e.kea.fail["ConfigGet"] = errors.New("connection refused")
	if err := e.svc.backupKeaConfig(ctx); err == nil {
		t.Fatal("expected error")
	}
}

func TestStatus(t *testing.T) {
	e := newTestEnv(t)
	st := e.svc.Status(ctx)
	if !st.Kea.OK || st.Kea.Detail != "Kea 3.2.1" || !st.AdGuard.OK || !st.Scanner.OK {
		t.Fatalf("all should be ok: %+v", st)
	}
	e.kea.fail["Version"] = errors.New("connection refused")
	noScan := New(Options{Store: e.st, Kea: e.kea, DNS: e.dns, Sweeper: nil, ScannerError: "no NET_RAW capability"})
	st = noScan.Status(ctx)
	if st.Kea.OK || st.Kea.Detail != "connection refused" || st.Scanner.OK || st.Scanner.Detail != "no NET_RAW capability" {
		t.Fatalf("failures not reported: %+v", st)
	}
}

func TestCreateSubnetValidation(t *testing.T) {
	e := newTestEnv(t)
	sub, err := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: " 192.168.1.0/24 ", Name: " LAN ", ScanEnabled: true})
	if err != nil || sub.CIDR != "192.168.1.0/24" || sub.Name != "LAN" {
		t.Fatalf("got %+v, %v", sub, err)
	}
	for _, in := range []SubnetInput{
		{CIDR: "192.168.1.0"}, {CIDR: "fd00::/64"}, {CIDR: "10.0.0.0/21", ScanEnabled: true}, {CIDR: "192.168.1.0/24"},
	} {
		_, err := e.svc.CreateSubnet(ctx, in)
		wantErr[*ValidationError](t, err)
	}
	_, err = e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.2.5/24"})
	if ve := wantErr[*ValidationError](t, err); !containsAll(ve.Msg, "did you mean 192.168.2.0/24") {
		t.Fatalf("message: %s", ve.Msg)
	}
	if _, err := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "10.0.0.0/16"}); err != nil {
		t.Fatalf("a big subnet without scanning must be allowed: %v", err)
	}
}

func TestUpdateAndDeleteSubnet(t *testing.T) {
	e := newTestEnv(t)
	big, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "10.0.0.0/16"})
	_, err := e.svc.UpdateSubnet(ctx, big.ID, SubnetInput{ScanEnabled: true})
	wantErr[*ValidationError](t, err)
	got, err := e.svc.UpdateSubnet(ctx, big.ID, SubnetInput{CIDR: "1.2.3.0/24", Name: "Big", KeaSubnetID: ptr(int64(4))})
	if err != nil || got.CIDR != "10.0.0.0/16" || got.Name != "Big" || *got.KeaSubnetID != 4 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := e.svc.UpdateSubnet(ctx, 999, SubnetInput{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := e.svc.DeleteSubnet(ctx, big.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteSubnet(ctx, big.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestImportKeaSubnets(t *testing.T) {
	e := newTestEnv(t)
	e.kea.subnets = append(e.kea.subnets, kea.Subnet{ID: 2, CIDR: "10.0.0.0/16"})
	if _, err := e.st.CreateSubnet(ctx, store.Subnet{CIDR: "192.168.1.0/24", Name: "Mine"}); err != nil {
		t.Fatal(err)
	}
	subs, err := e.svc.ImportKeaSubnets(ctx)
	if err != nil || len(subs) != 2 {
		t.Fatalf("got %+v, %v", subs, err)
	}
	if subs[0].Name != "Mine" || subs[0].KeaSubnetID == nil || *subs[0].KeaSubnetID != 1 {
		t.Fatalf("existing subnet not linked: %+v", subs[0])
	}
	if subs[1].CIDR != "10.0.0.0/16" || *subs[1].KeaSubnetID != 2 || subs[1].ScanEnabled {
		t.Fatalf("new subnet wrong (a /16 must not have scanning on): %+v", subs[1])
	}
	if again, _ := e.svc.ImportKeaSubnets(ctx); len(again) != 2 {
		t.Fatalf("second import duplicated subnets: %+v", again)
	}
	e.kea.fail["Subnets"] = errors.New("connection refused")
	_, err = e.svc.ImportKeaSubnets(ctx)
	wantErr[*UnavailableError](t, err)
}

func TestSetHostNote(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	if err := e.svc.SetHostNote(ctx, "192.168.1.7", " nas ", " closet "); err != nil {
		t.Fatal(err)
	}
	hosts, _ := e.st.ListHosts(ctx, sub.ID)
	if len(hosts) != 1 || hosts[0].Label != "nas" || hosts[0].Note != "closet" {
		t.Fatalf("hosts: %+v", hosts)
	}
	wantErr[*ValidationError](t, e.svc.SetHostNote(ctx, "10.9.9.9", "x", ""))
	wantErr[*ValidationError](t, e.svc.SetHostNote(ctx, "not-an-ip", "x", ""))
}

func TestListChangesClampsLimit(t *testing.T) {
	e := newTestEnv(t)
	for i := 0; i < 3; i++ {
		e.svc.logChange(ctx, "test.action", "t", map[string]int{"i": i}, nil)
	}
	e.svc.logChange(ctx, "test.fail", "t", nil, errors.New("boom"))
	cs, total, err := e.svc.ListChanges(ctx, store.ChangeQuery{Offset: -5})
	if err != nil || total != 4 || len(cs) != 4 || cs[0].Result != "error" || cs[0].Message != "boom" || !cs[0].Time.Equal(testNow) {
		t.Fatalf("got %+v total=%d err=%v", cs, total, err)
	}
}

func TestListChangesRejectsBadFilters(t *testing.T) {
	e := newTestEnv(t)
	_, _, err := e.svc.ListChanges(ctx, store.ChangeQuery{Result: "maybe"})
	wantErr[*ValidationError](t, err)
	_, _, err = e.svc.ListChanges(ctx, store.ChangeQuery{Sort: "message"})
	wantErr[*ValidationError](t, err)
	e.svc.logChange(ctx, "test.fail", "t", nil, errors.New("boom"))
	cs, total, err := e.svc.ListChanges(ctx, store.ChangeQuery{Search: "  BOOM ", Result: "error"})
	if err != nil || total != 1 || len(cs) != 1 {
		t.Fatalf("got %+v total=%d err=%v", cs, total, err)
	}
}
