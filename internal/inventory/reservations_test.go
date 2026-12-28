package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ipam/internal/adguard"
	"ipam/internal/kea"
	"ipam/internal/store"
)

func (e *testEnv) seed(rs ...kea.Reservation) {
	e.kea.mu.Lock()
	defer e.kea.mu.Unlock()
	for _, r := range rs {
		e.kea.reservations[r.SubnetID] = append(e.kea.reservations[r.SubnetID], r)
	}
}

func (e *testEnv) reservation(subnetID int64, hw string) *kea.Reservation {
	r, _ := e.kea.GetReservation(ctx, subnetID, hw)
	return r
}

func activeLease(ip, hw, hostname string) kea.Lease {
	return kea.Lease{IPAddress: ip, HWAddress: hw, Hostname: hostname, SubnetID: 1, CLTT: testNow.Add(-time.Minute).Unix(), ValidLft: 3600}
}

func TestCreateReservationHappyPath(t *testing.T) {
	e := newTestEnv(t)
	res, err := e.svc.CreateReservation(ctx, ReservationInput{
		SubnetID: 1, HWAddress: "AA-BB-CC-DD-EE-01", IPAddress: "192.168.1.50", Hostname: "laptop", DNSName: " Laptop.LAN ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.DNSError != "" || res.Reservation.HWAddress != "aa:bb:cc:dd:ee:01" || res.Reservation.DNSName != "laptop.lan" {
		t.Fatalf("result: %+v / %+v", res, res.Reservation)
	}
	if r := e.reservation(1, "aa:bb:cc:dd:ee:01"); r == nil || r.IPAddress != "192.168.1.50" || r.Hostname != "laptop" {
		t.Fatalf("not in Kea: %+v", r)
	}
	calls := e.kea.callList()
	iGet, iAdd, iWrite := slices.Index(calls, "ConfigGet"), slices.Index(calls, "AddReservation"), slices.Index(calls, "ConfigWrite")
	if !(iGet >= 0 && iGet < iAdd && iAdd < iWrite) {
		t.Fatalf("order must be backup, add, config-write: %v", calls)
	}
	if !e.dns.has("laptop.lan", "192.168.1.50") {
		t.Fatal("rewrite not created")
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); l == nil || l.DNSName != "laptop.lan" || l.IP != "192.168.1.50" {
		t.Fatalf("link: %+v", l)
	}
	if entries, _ := os.ReadDir(e.backupDir); len(entries) != 1 {
		t.Fatalf("want 1 backup, got %d", len(entries))
	}
	got := strings.Join(e.changeActions(t), " ")
	if !containsAll(got, "kea.backup:ok", "kea.reservation-add:ok", "kea.config-write:ok", "adguard.rewrite-add:ok") {
		t.Fatalf("change log: %s", got)
	}
}

func TestCreateValidation(t *testing.T) {
	cases := map[string]ReservationInput{
		"bad mac":        {SubnetID: 1, HWAddress: "nope", IPAddress: "192.168.1.50"},
		"bad ip":         {SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1"},
		"outside":        {SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "10.0.0.5"},
		"network":        {SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.0"},
		"broadcast":      {SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.255"},
		"unknown subnet": {SubnetID: 9, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"},
		"hostname space": {SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50", Hostname: "my laptop"},
		"bad dns":        {SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50", DNSName: "bad name.lan"},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			e := newTestEnv(t)
			_, err := e.svc.CreateReservation(ctx, in)
			wantErr[*ValidationError](t, err)
			if slices.Contains(e.kea.callList(), "AddReservation") {
				t.Fatal("Kea must not be changed when validation fails")
			}
		})
	}
}

// Review focus 3.
func TestCreateDuplicateMACInOtherFormat(t *testing.T) {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.40"})
	_, err := e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "AABB.CCDD.EE01", IPAddress: "192.168.1.50"})
	if ve := wantErr[*ValidationError](t, err); !containsAll(ve.Msg, "already has a reservation", "192.168.1.40") {
		t.Fatalf("message: %s", ve.Msg)
	}
}

func TestCreateDuplicateIP(t *testing.T) {
	e := newTestEnv(t)
	e.seed(
		kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:02", IPAddress: "192.168.1.50"},
		kea.Reservation{SubnetID: 1, ClientID: "01aabbcc000009", IPAddress: "192.168.1.30"},
	)
	_, err := e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	if ve := wantErr[*ValidationError](t, err); !containsAll(ve.Msg, "already reserved", "aa:bb:cc:dd:ee:02") {
		t.Fatalf("message: %s", ve.Msg)
	}
	_, err = e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.30"})
	if ve := wantErr[*ValidationError](t, err); !containsAll(ve.Msg, "01aabbcc000009") {
		t.Fatalf("message: %s", ve.Msg)
	}
}

func TestCreateWarningsNeedConfirmation(t *testing.T) {
	e := newTestEnv(t)
	e.kea.leases = []kea.Lease{activeLease("192.168.1.150", "aa:bb:cc:00:01:50", "laptop")}
	in := ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.150"}
	_, err := e.svc.CreateReservation(ctx, in)
	ce := wantErr[*ConfirmError](t, err)
	if len(ce.Warnings) != 2 || !strings.Contains(ce.Warnings[0], "leased to aa:bb:cc:00:01:50") || !strings.Contains(ce.Warnings[1], "dynamic pool") {
		t.Fatalf("warnings: %q", ce.Warnings)
	}
	if e.reservation(1, "aa:bb:cc:dd:ee:01") != nil {
		t.Fatal("nothing may change before confirmation")
	}
	in.Confirm = true
	if _, err := e.svc.CreateReservation(ctx, in); err != nil {
		t.Fatalf("confirmed create: %v", err)
	}
}

func TestConvertOwnLeaseOnlyWarnsAboutPool(t *testing.T) {
	e := newTestEnv(t)
	e.kea.leases = []kea.Lease{activeLease("192.168.1.150", "aa:bb:cc:00:01:50", "laptop")}
	_, err := e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:00:01:50", IPAddress: "192.168.1.150"})
	ce := wantErr[*ConfirmError](t, err)
	if len(ce.Warnings) != 1 || !strings.Contains(ce.Warnings[0], "dynamic pool") {
		t.Fatalf("the device's own lease must not warn: %q", ce.Warnings)
	}
}

func TestCreateConfigWriteFailureRollsBack(t *testing.T) {
	e := newTestEnv(t)
	e.kea.fail["ConfigWrite"] = errors.New("permission denied")
	_, err := e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50", DNSName: "x.lan"})
	se := wantErr[*StepError](t, err)
	if se.Step != "save Kea config" || !strings.Contains(se.Error(), "undone") {
		t.Fatalf("step error: %v", se)
	}
	if e.reservation(1, "aa:bb:cc:dd:ee:01") != nil {
		t.Fatal("reservation must be removed from Kea's memory again")
	}
	if len(e.dns.rewrites) != 0 {
		t.Fatal("DNS must not be touched after a failed config-write")
	}
	if !strings.Contains(strings.Join(e.changeActions(t), " "), "kea.rollback:ok") {
		t.Fatalf("rollback not logged: %v", e.changeActions(t))
	}
}

func TestCreateDNSFailureKeepsReservation(t *testing.T) {
	e := newTestEnv(t)
	e.dns.fail["AddRewrite"] = errors.New("adguard down")
	res, err := e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50", DNSName: "laptop.lan"})
	if err != nil {
		t.Fatalf("a DNS failure is not a failed create: %v", err)
	}
	if !strings.Contains(res.DNSError, "adguard down") || res.Reservation.DNSName != "" {
		t.Fatalf("result: %+v", res)
	}
	if e.reservation(1, "aa:bb:cc:dd:ee:01") == nil {
		t.Fatal("reservation must stay")
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); l != nil {
		t.Fatal("no link without a rewrite")
	}
	// Retry DNS later.
	delete(e.dns.fail, "AddRewrite")
	res, err = e.svc.AttachDNS(ctx, 1, "AA:BB:CC:DD:EE:01", "laptop.lan")
	if err != nil || res.Reservation.DNSName != "laptop.lan" || !e.dns.has("laptop.lan", "192.168.1.50") {
		t.Fatalf("retry: %+v, %v", res, err)
	}
}

// Review focus 4: AdGuard would accept a second identical rewrite; the app reuses the existing one.
func TestAttachReusesIdenticalRewrite(t *testing.T) {
	e := newTestEnv(t)
	e.dns.rewrites = []adguard.Rewrite{{Domain: "laptop.lan", Answer: "192.168.1.50"}}
	if _, err := e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50", DNSName: "laptop.lan"}); err != nil {
		t.Fatal(err)
	}
	if len(e.dns.rewrites) != 1 {
		t.Fatalf("duplicate rewrite added: %+v", e.dns.rewrites)
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); l == nil {
		t.Fatal("link must still be recorded")
	}
}

func TestAttachDNSErrors(t *testing.T) {
	e := newTestEnv(t)
	if _, err := e.svc.AttachDNS(ctx, 1, "aa:bb:cc:dd:ee:99", "x.lan"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "old.lan"})
	e.dns.rewrites = []adguard.Rewrite{{Domain: "old.lan", Answer: "192.168.1.50"}}
	_, err := e.svc.AttachDNS(ctx, 1, "aa:bb:cc:dd:ee:01", "new.lan")
	wantErr[*ValidationError](t, err)
}

// Review focus 1.
func TestUpdateKeepsExtraKeaFields(t *testing.T) {
	e := newTestEnv(t)
	var r kea.Reservation
	json.Unmarshal([]byte(`{"subnet-id":1,"hw-address":"aa:bb:cc:dd:ee:01","ip-address":"192.168.1.50","hostname":"nas","option-data":[{"name":"domain-name-servers","data":"192.168.1.53"}]}`), &r)
	e.seed(r)
	res, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{
		ExpectedIPAddress: "192.168.1.50", ExpectedHostname: "nas", IPAddress: "192.168.1.51", Hostname: "nas",
	})
	if err != nil || res.Reservation.IPAddress != "192.168.1.51" {
		t.Fatalf("update: %+v, %v", res, err)
	}
	b, _ := json.Marshal(e.reservation(1, "aa:bb:cc:dd:ee:01"))
	if !containsAll(string(b), `"ip-address":"192.168.1.51"`, `"option-data"`, "192.168.1.53") {
		t.Fatalf("extra fields lost: %s", b)
	}
	if !slices.Contains(e.kea.callList(), "ConfigWrite") {
		t.Fatal("config-write missing")
	}
}

func TestUpdateConflict(t *testing.T) {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.52", Hostname: "nas"})
	_, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{ExpectedIPAddress: "192.168.1.50", ExpectedHostname: "nas", IPAddress: "192.168.1.51"})
	wantErr[*ConflictError](t, err)
	if slices.Contains(e.kea.callList(), "UpdateReservation") {
		t.Fatal("must not update after a conflict")
	}
	if _, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:99", ReservationUpdate{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestUpdateMovesLinkedDNS(t *testing.T) {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50", Hostname: "nas"})
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"})
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	res, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{
		ExpectedIPAddress: "192.168.1.50", ExpectedHostname: "nas", IPAddress: "192.168.1.51", Hostname: "nas", UpdateDNS: true,
	})
	if err != nil || res.DNSError != "" || res.Reservation.DNSName != "nas.lan" {
		t.Fatalf("update: %+v, %v", res, err)
	}
	if !e.dns.has("nas.lan", "192.168.1.51") || e.dns.has("nas.lan", "192.168.1.50") {
		t.Fatalf("rewrite not moved: %+v", e.dns.rewrites)
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); l.IP != "192.168.1.51" {
		t.Fatalf("link not moved: %+v", l)
	}
}

func TestUpdateWithoutReservationUpdateCommand(t *testing.T) {
	e := newTestEnv(t)
	e.kea.noUpdate = true
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	if _, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{ExpectedIPAddress: "192.168.1.50", IPAddress: "192.168.1.51"}); err != nil {
		t.Fatal(err)
	}
	if r := e.reservation(1, "aa:bb:cc:dd:ee:01"); r.IPAddress != "192.168.1.51" {
		t.Fatalf("not updated via delete+add: %+v", r)
	}
}

func TestUpdateConfigWriteFailureRestores(t *testing.T) {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	e.kea.fail["ConfigWrite"] = errors.New("disk full")
	_, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{ExpectedIPAddress: "192.168.1.50", IPAddress: "192.168.1.51"})
	if se := wantErr[*StepError](t, err); se.Step != "save Kea config" {
		t.Fatalf("step: %s", se.Step)
	}
	if r := e.reservation(1, "aa:bb:cc:dd:ee:01"); r.IPAddress != "192.168.1.50" {
		t.Fatalf("old reservation not restored: %+v", r)
	}
}

func setupLinked(t *testing.T) *testEnv {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"})
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	return e
}

func TestDeleteWithDNS(t *testing.T) {
	e := setupLinked(t)
	res, err := e.svc.DeleteReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationDelete{ExpectedIPAddress: "192.168.1.50", DeleteDNS: true})
	if err != nil || res.DNSError != "" {
		t.Fatalf("delete: %+v, %v", res, err)
	}
	l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01")
	if e.reservation(1, "aa:bb:cc:dd:ee:01") != nil || len(e.dns.rewrites) != 0 || l != nil {
		t.Fatalf("leftovers: rewrites=%+v link=%+v", e.dns.rewrites, l)
	}
}

func TestDeleteKeepsRewriteWhenNotAsked(t *testing.T) {
	e := setupLinked(t)
	if _, err := e.svc.DeleteReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationDelete{ExpectedIPAddress: "192.168.1.50"}); err != nil {
		t.Fatal(err)
	}
	l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01")
	if !e.dns.has("nas.lan", "192.168.1.50") || l != nil {
		t.Fatalf("rewrite must stay, link must go: rewrites=%+v link=%+v", e.dns.rewrites, l)
	}
}

func TestDeleteDNSFailureKeepsLink(t *testing.T) {
	e := setupLinked(t)
	e.dns.fail["DeleteRewrite"] = errors.New("adguard down")
	res, err := e.svc.DeleteReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationDelete{ExpectedIPAddress: "192.168.1.50", DeleteDNS: true})
	if err != nil || !strings.Contains(res.DNSError, "adguard down") {
		t.Fatalf("delete: %+v, %v", res, err)
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); l == nil {
		t.Fatal("link must stay so the name shows up as needing attention")
	}
}

func TestDeleteErrors(t *testing.T) {
	e := setupLinked(t)
	if _, err := e.svc.DeleteReservation(ctx, 1, "aa:bb:cc:dd:ee:99", ReservationDelete{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	_, err := e.svc.DeleteReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationDelete{ExpectedIPAddress: "192.168.1.99"})
	wantErr[*ConflictError](t, err)
	e.kea.fail["ConfigWrite"] = errors.New("disk full")
	_, err = e.svc.DeleteReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationDelete{ExpectedIPAddress: "192.168.1.50"})
	wantErr[*StepError](t, err)
	if e.reservation(1, "aa:bb:cc:dd:ee:01") == nil {
		t.Fatal("reservation must be re-added after a failed config-write")
	}
}

// Review focus 2: non-MAC reservations are listed read-only.
func TestListReservations(t *testing.T) {
	e := newTestEnv(t)
	e.seed(
		kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:02", IPAddress: "192.168.1.60"},
		kea.Reservation{SubnetID: 1, ClientID: "01aabbcc000009", IPAddress: "192.168.1.30", Hostname: "printer"},
		kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"},
	)
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"})
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:02", IP: "192.168.1.60", DNSName: "gone.lan"})
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	list, err := e.svc.ListReservations(ctx)
	if err != nil || len(list.Reservations) != 3 {
		t.Fatalf("got %+v, %v", list, err)
	}
	r := list.Reservations
	if r[0].IPAddress != "192.168.1.30" || r[1].IPAddress != "192.168.1.50" || r[2].IPAddress != "192.168.1.60" {
		t.Fatalf("not sorted by IP: %+v", r)
	}
	if !r[0].ReadOnly || r[0].IdentifierType != "client-id" || r[0].Identifier != "01aabbcc000009" {
		t.Fatalf("client-id reservation: %+v", r[0])
	}
	if r[1].ReadOnly || r[1].DNSName != "nas.lan" || r[1].DNSLinkBroken {
		t.Fatalf("linked reservation: %+v", r[1])
	}
	if r[2].DNSName != "gone.lan" || !r[2].DNSLinkBroken {
		t.Fatalf("broken link: %+v", r[2])
	}
	e.dns.fail["ListRewrites"] = errors.New("adguard down")
	list, err = e.svc.ListReservations(ctx)
	if err != nil || list.DNSError == "" || list.Reservations[2].DNSLinkBroken {
		t.Fatalf("with AdGuard down links are unknown, not broken: %+v, %v", list, err)
	}
	e.kea.fail["Subnets"] = errors.New("connection refused")
	_, err = e.svc.ListReservations(ctx)
	wantErr[*UnavailableError](t, err)
}

func TestListLeases(t *testing.T) {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:00:01:51", IPAddress: "192.168.1.20"})
	expired := activeLease("192.168.1.152", "aa:bb:cc:00:01:52", "old")
	expired.ValidLft = 10
	e.kea.leases = []kea.Lease{
		activeLease("192.168.1.151", "AA:BB:CC:00:01:51", "Living Room TV"),
		activeLease("192.168.1.150", "aa:bb:cc:00:01:50", "laptop"),
		expired,
	}
	leases, err := e.svc.ListLeases(ctx)
	if err != nil || len(leases) != 2 {
		t.Fatalf("got %+v, %v", leases, err)
	}
	if leases[0].IPAddress != "192.168.1.150" || leases[0].Reserved || leases[0].SuggestedDNSName != "laptop.lan" {
		t.Fatalf("lease 0: %+v", leases[0])
	}
	if !leases[1].Reserved || leases[1].HWAddress != "aa:bb:cc:00:01:51" || leases[1].SuggestedDNSName != "living-room-tv.lan" {
		t.Fatalf("lease 1: %+v", leases[1])
	}
}

func TestCreateRollbackSurvivesClientDisconnect(t *testing.T) {
	e := newTestEnv(t)
	cctx, cancel := context.WithCancel(ctx)
	e.kea.hook["AddReservation"] = cancel // client goes away right after the in-memory change
	e.kea.fail["ConfigWrite"] = errors.New("disk full")
	_, err := e.svc.CreateReservation(cctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	se := wantErr[*StepError](t, err)
	if !strings.Contains(se.Error(), "undone") || strings.Contains(se.Error(), "canceled") {
		t.Fatalf("rollback must have worked: %v", se)
	}
	if e.reservation(1, "aa:bb:cc:dd:ee:01") != nil {
		t.Fatal("Kea memory not restored")
	}
	if !strings.Contains(strings.Join(e.changeActions(t), " "), "kea.rollback:ok") {
		t.Fatalf("rollback not logged: %v", e.changeActions(t))
	}
}

func TestCreateCompletesAfterClientDisconnect(t *testing.T) {
	e := newTestEnv(t)
	cctx, cancel := context.WithCancel(ctx)
	e.kea.hook["AddReservation"] = cancel
	if _, err := e.svc.CreateReservation(cctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(e.kea.callList(), "ConfigWrite") {
		t.Fatal("config-write must still run")
	}
}

func TestAttachDNSConcurrentCreatesOneRewrite(t *testing.T) {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.svc.AttachDNS(ctx, 1, "aa:bb:cc:dd:ee:01", "nas.lan")
		}()
	}
	wg.Wait()
	if len(e.dns.rewrites) != 1 {
		t.Fatalf("want exactly one rewrite: %+v", e.dns.rewrites)
	}
}

func TestDeleteLinkStoreFailureStillSucceeds(t *testing.T) {
	e := setupLinked(t)
	e.kea.hook["ConfigWrite"] = func() { e.st.Close() }
	res, err := e.svc.DeleteReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationDelete{ExpectedIPAddress: "192.168.1.50", DeleteDNS: true})
	if err != nil || res.DNSError == "" {
		t.Fatalf("Kea was changed and saved, so this is a success with a warning: %+v, %v", res, err)
	}
}

func TestUpdateLinkStoreFailureStillSucceeds(t *testing.T) {
	e := setupLinked(t)
	e.kea.hook["ConfigWrite"] = func() { e.st.Close() }
	res, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{ExpectedIPAddress: "192.168.1.50", IPAddress: "192.168.1.51", UpdateDNS: true})
	if err != nil || res.DNSError == "" || res.Reservation == nil {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestDeleteAlreadyGoneDoesNotResurrectOnWriteFailure(t *testing.T) {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	e.kea.hook["DeleteReservation"] = func() { e.kea.reservations[1] = nil } // removed by someone else meanwhile
	e.kea.fail["ConfigWrite"] = errors.New("disk full")
	_, err := e.svc.DeleteReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationDelete{ExpectedIPAddress: "192.168.1.50"})
	wantErr[*StepError](t, err)
	if e.reservation(1, "aa:bb:cc:dd:ee:01") != nil {
		t.Fatal("undo must not re-add a reservation this call did not remove")
	}
}

func TestBackupFailureAbortsBeforeAnyChange(t *testing.T) {
	e := newTestEnv(t)
	e.kea.fail["ConfigGet"] = errors.New("kea down")
	_, err := e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	if se := wantErr[*StepError](t, err); se.Step != "back up Kea config" {
		t.Fatalf("step: %s", se.Step)
	}
	calls := e.kea.callList()
	if slices.Contains(calls, "AddReservation") || slices.Contains(calls, "ConfigWrite") {
		t.Fatalf("nothing may change after a failed backup: %v", calls)
	}
}

func TestUpdateFallbackAddFailureRestoresOld(t *testing.T) {
	e := newTestEnv(t)
	e.kea.noUpdate = true
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	e.kea.fail["AddReservation"] = errors.New("boom")
	e.kea.hook["AddReservation"] = func() { // fail only the first add; the restore must work
		if len(e.kea.calls) > 0 && countOf(e.kea.calls, "AddReservation") >= 1 {
			delete(e.kea.fail, "AddReservation")
		}
	}
	_, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{ExpectedIPAddress: "192.168.1.50", IPAddress: "192.168.1.51"})
	wantErr[*StepError](t, err)
	if r := e.reservation(1, "aa:bb:cc:dd:ee:01"); r == nil || r.IPAddress != "192.168.1.50" {
		t.Fatalf("old reservation not restored: %+v", r)
	}
}

func countOf(s []string, v string) int {
	n := 0
	for _, x := range s {
		if x == v {
			n++
		}
	}
	return n
}

func TestUpdateHostnameOnlyWithStaleLinkLeavesDNS(t *testing.T) {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.51", Hostname: "nas"})
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"}) // stale: user earlier chose not to move
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	res, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{
		ExpectedIPAddress: "192.168.1.51", ExpectedHostname: "nas", IPAddress: "192.168.1.51", Hostname: "nas2", UpdateDNS: true,
	})
	if err != nil || res.DNSError != "" {
		t.Fatalf("update: %+v, %v", res, err)
	}
	if !e.dns.has("nas.lan", "192.168.1.50") || len(e.dns.rewrites) != 1 || slices.Contains(e.dns.calls, "UpdateRewrite") {
		t.Fatalf("AdGuard must be untouched: %+v calls %v", e.dns.rewrites, e.dns.calls)
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); l.IP != "192.168.1.50" {
		t.Fatalf("link must stay: %+v", l)
	}
}

func TestUpdateMoveWithExistingTargetDeletesOld(t *testing.T) {
	e := setupLinked(t)
	e.dns.rewrites = append(e.dns.rewrites, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.51"})
	res, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{ExpectedIPAddress: "192.168.1.50", IPAddress: "192.168.1.51", UpdateDNS: true})
	if err != nil || res.DNSError != "" {
		t.Fatalf("update: %+v, %v", res, err)
	}
	if len(e.dns.rewrites) != 1 || !e.dns.has("nas.lan", "192.168.1.51") {
		t.Fatalf("want exactly nas.lan->.51: %+v", e.dns.rewrites)
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); l.IP != "192.168.1.51" {
		t.Fatalf("link not moved: %+v", l)
	}
}

func TestUpdateMoveKeepsDisabledFlag(t *testing.T) {
	e := setupLinked(t)
	off := false
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50", Enabled: &off}}
	if _, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{ExpectedIPAddress: "192.168.1.50", IPAddress: "192.168.1.51", UpdateDNS: true}); err != nil {
		t.Fatal(err)
	}
	if len(e.dns.rewrites) != 1 || e.dns.rewrites[0].Enabled == nil || *e.dns.rewrites[0].Enabled {
		t.Fatalf("enabled flag lost: %+v", e.dns.rewrites)
	}
}

func TestConfigWriteTransportFailureWarnsKeaMayHaveWritten(t *testing.T) {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	e.kea.fail["ConfigWrite"] = errors.New("context deadline exceeded")
	_, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{ExpectedIPAddress: "192.168.1.50", IPAddress: "192.168.1.51"})
	if err == nil || !strings.Contains(err.Error(), "may still have written") {
		t.Fatalf("got %v", err)
	}
	e.kea.fail["ConfigWrite"] = &kea.Error{Command: "config-write", Result: 1, Text: "bad"}
	_, err = e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{ExpectedIPAddress: "192.168.1.50", IPAddress: "192.168.1.51"})
	if err == nil || strings.Contains(err.Error(), "may still have written") || !strings.Contains(err.Error(), "undone") {
		t.Fatalf("result=1 wording must stay: %v", err)
	}
}
