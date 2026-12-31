package kea

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

type request struct {
	Command   string          `json:"command"`
	Service   []string        `json:"service"`
	Arguments json.RawMessage `json:"arguments"`
}

// fakeKea answers every request with reply(req). It records requests and checks auth and content type.
func fakeKea(t *testing.T, service string, reply func(req request) (int, string)) (*Client, *[]request) {
	t.Helper()
	var got []request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "ipam" || pass != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{ "result": 401, "text": "Unauthorized" }`)
			return
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("content type %q", r.Header.Get("Content-Type"))
		}
		var req request
		json.NewDecoder(r.Body).Decode(&req)
		got = append(got, req)
		status, body := reply(req)
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL+"/", "ipam", "secret", service, 2*time.Second), &got
}

func ok(body string) func(request) (int, string) {
	return func(request) (int, string) { return 200, body }
}

func TestVersionArrayResponse(t *testing.T) {
	c, reqs := fakeKea(t, "", ok(`[ { "arguments": { "extended": "x" }, "result": 0, "text": "3.2.1" } ]`))
	v, err := c.Version(ctx)
	if err != nil || v != "3.2.1" {
		t.Fatalf("got %q, %v", v, err)
	}
	if (*reqs)[0].Command != "version-get" || (*reqs)[0].Service != nil {
		t.Fatalf("request: %+v", (*reqs)[0])
	}
}

func TestObjectResponseAndService(t *testing.T) {
	c, reqs := fakeKea(t, "dhcp4", ok(`{ "result": 0, "text": "2.6.3" }`))
	if v, err := c.Version(ctx); err != nil || v != "2.6.3" {
		t.Fatalf("got %q, %v", v, err)
	}
	if s := (*reqs)[0].Service; len(s) != 1 || s[0] != "dhcp4" {
		t.Fatalf("service not sent: %+v", s)
	}
}

func TestAuthFailure(t *testing.T) {
	c, _ := fakeKea(t, "", ok(`[]`))
	c.pass = "wrong"
	_, err := c.Version(ctx)
	if err == nil || !strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("want auth error, got %v", err)
	}
}

func TestResultErrors(t *testing.T) {
	c, _ := fakeKea(t, "", ok(`[ { "result": 2, "text": "'reservation-update' command not supported." } ]`))
	err := c.UpdateReservation(ctx, Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:ff"})
	var ke *Error
	if !errors.As(err, &ke) || ke.Result != ResultUnsupported || !IsUnsupported(err) {
		t.Fatalf("want unsupported *Error, got %v", err)
	}
	c2, _ := fakeKea(t, "", ok(`[ { "result": 1, "text": "IPv4 subnet with ID of '77' is not configured" } ]`))
	_, err = c2.Reservations(ctx, 77)
	if !errors.As(err, &ke) || ke.Result != ResultError || IsUnsupported(err) || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("want error result 1, got %v", err)
	}
}

func TestLeases(t *testing.T) {
	c, _ := fakeKea(t, "", ok(`[ { "arguments": { "leases": [ { "cltt": 1798491922, "hostname": "laptop", "hw-address": "aa:bb:cc:00:00:03", "ip-address": "10.89.0.150", "state": 0, "subnet-id": 1, "valid-lft": 7200 } ] }, "result": 0, "text": "1 IPv4 lease(s) found." } ]`))
	leases, err := c.Leases(ctx)
	if err != nil || len(leases) != 1 {
		t.Fatalf("got %+v, %v", leases, err)
	}
	l := leases[0]
	if l.IPAddress != "10.89.0.150" || l.HWAddress != "aa:bb:cc:00:00:03" || l.SubnetID != 1 || l.Hostname != "laptop" {
		t.Fatalf("decoded wrong: %+v", l)
	}
	exp := time.Unix(1798491922+7200, 0).UTC()
	if !l.Expires().Equal(exp) || !l.Active(exp.Add(-time.Second)) || l.Active(exp) {
		t.Fatalf("expiry wrong: %v", l.Expires())
	}
	if (Lease{State: 1, CLTT: 1798491922, ValidLft: 7200}).Active(exp.Add(-time.Hour)) {
		t.Fatal("declined lease (state 1) must not be active")
	}
}

func TestLeasesEmpty(t *testing.T) {
	c, _ := fakeKea(t, "", ok(`[ { "result": 3, "text": "0 IPv4 lease(s) found." } ]`))
	leases, err := c.Leases(ctx)
	if err != nil || len(leases) != 0 {
		t.Fatalf("got %+v, %v", leases, err)
	}
}

func TestReservationsAndIdentifiers(t *testing.T) {
	c, reqs := fakeKea(t, "", ok(`[ { "arguments": { "hosts": [
		{ "boot-file-name": "", "client-classes": [ ], "hostname": "nas", "hw-address": "aa:bb:cc:00:00:01", "ip-address": "10.89.0.10", "option-data": [ { "name": "domain-name-servers", "data": "10.89.0.53" } ], "subnet-id": 1 },
		{ "client-id": "01aabbcc000009", "ip-address": "10.89.0.30", "hostname": "printer", "subnet-id": 1 } ] }, "result": 0, "text": "2 IPv4 host(s) found." } ]`))
	rs, err := c.Reservations(ctx, 1)
	if err != nil || len(rs) != 2 {
		t.Fatalf("got %+v, %v", rs, err)
	}
	if string((*reqs)[0].Arguments) != `{"subnet-id":1}` {
		t.Fatalf("arguments: %s", (*reqs)[0].Arguments)
	}
	if typ, v := rs[0].Identifier(); typ != "hw-address" || v != "aa:bb:cc:00:00:01" {
		t.Fatalf("identifier 0: %s %s", typ, v)
	}
	if typ, v := rs[1].Identifier(); typ != "client-id" || v != "01aabbcc000009" || rs[1].HWAddress != "" {
		t.Fatalf("identifier 1: %s %s", typ, v)
	}
}

// Review focus 1: fields the app doesn't manage must survive a get → update round trip.
func TestReservationRoundTripKeepsExtraFields(t *testing.T) {
	var r Reservation
	in := `{ "boot-file-name": "", "client-classes": [ "voip" ], "hostname": "nas", "hw-address": "aa:bb:cc:00:00:01", "ip-address": "10.89.0.10", "option-data": [ { "name": "domain-name-servers", "data": "10.89.0.53" } ], "subnet-id": 1 }`
	if err := json.Unmarshal([]byte(in), &r); err != nil {
		t.Fatal(err)
	}
	r.IPAddress = "10.89.0.15"
	r.Hostname = ""
	out, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.Unmarshal(out, &m)
	if m["ip-address"] != "10.89.0.15" || m["hostname"] != "" || m["hw-address"] != "aa:bb:cc:00:00:01" || m["subnet-id"] != float64(1) {
		t.Fatalf("known fields wrong: %s", out)
	}
	if _, ok := m["option-data"]; !ok {
		t.Fatalf("option-data lost: %s", out)
	}
	if cc, _ := m["client-classes"].([]any); len(cc) != 1 || cc[0] != "voip" {
		t.Fatalf("client-classes lost: %s", out)
	}
}

func TestGetReservation(t *testing.T) {
	c, reqs := fakeKea(t, "", ok(`[ { "arguments": { "hostname": "new2", "hw-address": "aa:bb:cc:00:00:02", "ip-address": "10.89.0.12", "subnet-id": 1 }, "result": 0, "text": "Host found." } ]`))
	r, err := c.GetReservation(ctx, 1, "aa:bb:cc:00:00:02")
	if err != nil || r == nil || r.IPAddress != "10.89.0.12" {
		t.Fatalf("got %+v, %v", r, err)
	}
	var args map[string]any
	json.Unmarshal((*reqs)[0].Arguments, &args)
	if args["identifier-type"] != "hw-address" || args["identifier"] != "aa:bb:cc:00:00:02" || args["subnet-id"] != float64(1) {
		t.Fatalf("args: %v", args)
	}
	c2, _ := fakeKea(t, "", ok(`[ { "result": 3, "text": "Host not found." } ]`))
	r, err = c2.GetReservation(ctx, 1, "aa:bb:cc:00:00:99")
	if err != nil || r != nil {
		t.Fatalf("missing: want nil, nil; got %+v, %v", r, err)
	}
}

func TestAddUpdateDeleteSendMemoryTarget(t *testing.T) {
	c, reqs := fakeKea(t, "", ok(`[ { "result": 0, "text": "Host added." } ]`))
	r := Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:00:00:02", IPAddress: "10.89.0.11", Hostname: "new"}
	if err := c.AddReservation(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := c.UpdateReservation(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteReservation(ctx, 1, "aa:bb:cc:00:00:02"); err != nil {
		t.Fatal(err)
	}
	want := []string{"reservation-add", "reservation-update", "reservation-del"}
	for i, req := range *reqs {
		var args map[string]any
		json.Unmarshal(req.Arguments, &args)
		if req.Command != want[i] || args["operation-target"] != "memory" {
			t.Fatalf("request %d: %s %s", i, req.Command, req.Arguments)
		}
	}
	var add struct {
		Reservation map[string]any `json:"reservation"`
	}
	json.Unmarshal((*reqs)[0].Arguments, &add)
	if add.Reservation["ip-address"] != "10.89.0.11" || add.Reservation["hostname"] != "new" {
		t.Fatalf("reservation body: %v", add.Reservation)
	}
}

func TestDeleteMissing(t *testing.T) {
	c, _ := fakeKea(t, "", ok(`[ { "result": 3, "text": "Host not deleted (not found)." } ]`))
	if err := c.DeleteReservation(ctx, 1, "aa:bb:cc:00:00:99"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestConfigWriteAndGet(t *testing.T) {
	c, reqs := fakeKea(t, "", func(req request) (int, string) {
		if req.Command == "config-get" {
			return 200, `[ { "arguments": { "Dhcp4": { "subnet4": [] }, "hash": "abc" }, "result": 0 } ]`
		}
		return 200, `[ { "arguments": { "filename": "/etc/kea/kea-dhcp4.conf", "size": 4433 }, "result": 0, "text": "Configuration written" } ]`
	})
	if err := c.ConfigWrite(ctx); err != nil {
		t.Fatal(err)
	}
	if (*reqs)[0].Arguments != nil {
		t.Fatalf("config-write must not send a filename: %s", (*reqs)[0].Arguments)
	}
	cfg, err := c.ConfigGet(ctx)
	if err != nil || !strings.Contains(string(cfg), `"Dhcp4"`) {
		t.Fatalf("config-get: %s, %v", cfg, err)
	}
}

func TestSubnets(t *testing.T) {
	c, _ := fakeKea(t, "", ok(`[ { "arguments": { "Dhcp4": {
		"subnet4": [
			{ "id": 1, "subnet": "10.89.0.0/24", "pools": [ { "pool": "10.89.0.100-10.89.0.200" }, { "pool": "10.89.0.210 - 10.89.0.220" } ] },
			{ "id": 2, "subnet": "10.89.1.0/24" } ],
		"shared-networks": [ { "name": "x", "subnet4": [ { "id": 3, "subnet": "10.89.2.0/24", "pools": [ { "pool": "10.89.2.128/25" }, { "pool": "10.90.0.0/16" } ] } ] } ] } }, "result": 0 } ]`))
	subs, err := c.Subnets(ctx)
	if err != nil || len(subs) != 3 {
		t.Fatalf("got %+v, %v", subs, err)
	}
	if subs[0].ID != 1 || subs[0].CIDR != "10.89.0.0/24" || len(subs[0].Pools) != 2 {
		t.Fatalf("subnet 1: %+v", subs[0])
	}
	p := subs[0].Pools[1]
	if p.Start.String() != "10.89.0.210" || p.End.String() != "10.89.0.220" {
		t.Fatalf("spaced pool: %+v", p)
	}
	cidrPool := subs[2].Pools[0]
	if cidrPool.Start.String() != "10.89.2.128" || cidrPool.End.String() != "10.89.2.255" {
		t.Fatalf("cidr pool: %+v", cidrPool)
	}
	big := subs[2].Pools[1]
	if big.Start.String() != "10.90.0.0" || big.End.String() != "10.90.255.255" {
		t.Fatalf("/16 pool: %+v", big)
	}
	if !cidrPool.Contains(netip.MustParseAddr("10.89.2.200")) || cidrPool.Contains(netip.MustParseAddr("10.89.2.1")) {
		t.Fatal("Contains wrong")
	}
}

func TestTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	defer srv.Close()
	c := New(srv.URL, "ipam", "secret", "", 50*time.Millisecond)
	if _, err := c.Version(ctx); err == nil {
		t.Fatal("expected timeout error")
	}
}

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
