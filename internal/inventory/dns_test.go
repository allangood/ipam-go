package inventory

import (
	"errors"
	"strings"
	"testing"

	"ipam/internal/adguard"
	"ipam/internal/store"
)

func TestListDNS(t *testing.T) {
	e := newTestEnv(t)
	e.dns.rewrites = []adguard.Rewrite{{Domain: "router.lan", Answer: "192.168.1.1"}, {Domain: "nas.lan", Answer: "192.168.1.50", Enabled: ptr(true)}}
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"})
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:02", IP: "192.168.1.60", DNSName: "gone.lan"})
	list, err := e.svc.ListDNS(ctx)
	if err != nil || len(list.Rewrites) != 2 || len(list.BrokenLinks) != 1 {
		t.Fatalf("got %+v, %v", list, err)
	}
	if list.Rewrites[0].Domain != "nas.lan" || list.Rewrites[0].Link == nil || list.Rewrites[0].Link.HWAddress != "aa:bb:cc:dd:ee:01" {
		t.Fatalf("linked rewrite (sorted first): %+v", list.Rewrites[0])
	}
	if list.Rewrites[1].Link != nil || list.BrokenLinks[0].DNSName != "gone.lan" {
		t.Fatalf("unlinked/broken: %+v %+v", list.Rewrites[1], list.BrokenLinks)
	}
	e.dns.fail["ListRewrites"] = errors.New("down")
	_, err = e.svc.ListDNS(ctx)
	wantErr[*UnavailableError](t, err)
}

func TestCreateDNS(t *testing.T) {
	e := newTestEnv(t)
	e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	v, err := e.svc.CreateDNS(ctx, RewriteInput{Domain: " NAS.lan ", Answer: " 192.168.1.50 "})
	if err != nil || v.Domain != "nas.lan" || v.Answer != "192.168.1.50" || !e.dns.has("nas.lan", "192.168.1.50") {
		t.Fatalf("got %+v, %v", v, err)
	}
	if !strings.Contains(strings.Join(e.changeActions(t), " "), "adguard.rewrite-add:ok") {
		t.Fatal("change not logged")
	}
}

// Review focus 4: AdGuard accepts exact duplicates; the app refuses them.
func TestCreateDNSRejectsExactDuplicate(t *testing.T) {
	e := newTestEnv(t)
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	_, err := e.svc.CreateDNS(ctx, RewriteInput{Domain: "NAS.lan", Answer: "192.168.1.50", Confirm: true})
	wantErr[*ValidationError](t, err)
	if len(e.dns.rewrites) != 1 {
		t.Fatal("duplicate was added")
	}
}

func TestCreateDNSWarnings(t *testing.T) {
	e := newTestEnv(t)
	e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	_, err := e.svc.CreateDNS(ctx, RewriteInput{Domain: "nas.lan", Answer: "192.168.1.51"})
	if ce := wantErr[*ConfirmError](t, err); !strings.Contains(ce.Warnings[0], "already points to 192.168.1.50") {
		t.Fatalf("warnings: %q", ce.Warnings)
	}
	_, err = e.svc.CreateDNS(ctx, RewriteInput{Domain: "far.lan", Answer: "10.9.9.9"})
	if ce := wantErr[*ConfirmError](t, err); !strings.Contains(ce.Warnings[0], "not inside any subnet") {
		t.Fatalf("warnings: %q", ce.Warnings)
	}
	if _, err := e.svc.CreateDNS(ctx, RewriteInput{Domain: "far.lan", Answer: "10.9.9.9", Confirm: true}); err != nil {
		t.Fatalf("confirmed: %v", err)
	}
	if _, err := e.svc.CreateDNS(ctx, RewriteInput{Domain: "*.dev.lan", Answer: "proxy.lan"}); err != nil {
		t.Fatalf("wildcard with host-name answer must be allowed without warnings: %v", err)
	}
	for _, bad := range []RewriteInput{{Domain: "bad name", Answer: "1.2.3.4"}, {Domain: "x.lan", Answer: ""}, {Domain: "x.lan", Answer: "a b"}} {
		_, err := e.svc.CreateDNS(ctx, bad)
		wantErr[*ValidationError](t, err)
		if bad.Domain == "x.lan" && !strings.HasPrefix(err.Error(), `"Points to" must be`) { // the form's label
			t.Errorf("answer %q: message = %q", bad.Answer, err)
		}
	}
}

func TestUpdateLinkedDNS(t *testing.T) {
	e := newTestEnv(t)
	e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50", Enabled: ptr(false)}}
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"})
	v, err := e.svc.UpdateDNS(ctx, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.50"}, RewriteInput{Domain: "files.lan", Answer: "192.168.1.51"})
	if err != nil || v.Link == nil || v.Link.DNSName != "files.lan" || v.Link.IP != "192.168.1.51" {
		t.Fatalf("got %+v, %v", v, err)
	}
	if e.dns.rewrites[0].Domain != "files.lan" || e.dns.rewrites[0].Enabled == nil || *e.dns.rewrites[0].Enabled {
		t.Fatalf("rewrite: %+v (enabled flag must be kept)", e.dns.rewrites[0])
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); l.DNSName != "files.lan" || l.IP != "192.168.1.51" {
		t.Fatalf("link: %+v", l)
	}
	// Editing without changing anything is not a duplicate of itself.
	if _, err := e.svc.UpdateDNS(ctx, adguard.Rewrite{Domain: "files.lan", Answer: "192.168.1.51"}, RewriteInput{Domain: "files.lan", Answer: "192.168.1.51"}); err != nil {
		t.Fatalf("no-op edit: %v", err)
	}
	if _, err := e.svc.UpdateDNS(ctx, adguard.Rewrite{Domain: "missing.lan", Answer: "1.2.3.4"}, RewriteInput{Domain: "x.lan", Answer: "1.2.3.4"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestDeleteDNS(t *testing.T) {
	e := newTestEnv(t)
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"})
	if err := e.svc.DeleteDNS(ctx, adguard.Rewrite{Domain: "NAS.lan", Answer: "192.168.1.50"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); len(e.dns.rewrites) != 0 || l != nil {
		t.Fatalf("rewrites=%+v link=%+v", e.dns.rewrites, l)
	}
	if err := e.svc.DeleteDNS(ctx, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.50"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestForgetDNSLink(t *testing.T) {
	e := newTestEnv(t)
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:02", IP: "192.168.1.60", DNSName: "gone.lan"})
	links, _ := e.st.ListDNSLinks(ctx)
	if err := e.svc.ForgetDNSLink(ctx, links[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ForgetDNSLink(ctx, links[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestUpdateDNSLinkSaveFailureNamesStep(t *testing.T) {
	e := newTestEnv(t)
	e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"})
	e.dns.hook = func() { e.st.Close() } // AdGuard call done, then the link store breaks
	_, err := e.svc.UpdateDNS(ctx, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.50"}, RewriteInput{Domain: "nas.lan", Answer: "192.168.1.51"})
	if se := wantErr[*StepError](t, err); se.Step != "save DNS link" || !strings.Contains(se.Error(), "changed in AdGuard") {
		t.Fatalf("got %v", err)
	}
}

func TestDeleteDNSLinkRemoveFailureNamesStep(t *testing.T) {
	e := newTestEnv(t)
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"})
	e.dns.hook = func() { e.st.Close() }
	err := e.svc.DeleteDNS(ctx, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.50"})
	if se := wantErr[*StepError](t, err); se.Step != "remove DNS link" {
		t.Fatalf("got %v", err)
	}
}
