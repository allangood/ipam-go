package scanner

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakePinger struct {
	mu       sync.Mutex
	alive    map[string]bool
	failOnce map[string]bool // first attempt gets no reply, second succeeds
	attempts map[string]int
	err      error
	inFlight atomic.Int32
	maxSeen  atomic.Int32
}

func (f *fakePinger) Ping(ctx context.Context, ip netip.Addr, timeout time.Duration) (time.Duration, bool, error) {
	n := f.inFlight.Add(1)
	defer f.inFlight.Add(-1)
	for {
		m := f.maxSeen.Load()
		if n <= m || f.maxSeen.CompareAndSwap(m, n) {
			break
		}
	}
	time.Sleep(time.Millisecond)
	if f.err != nil {
		return 0, false, f.err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.attempts == nil {
		f.attempts = map[string]int{}
	}
	f.attempts[ip.String()]++
	if f.failOnce[ip.String()] && f.attempts[ip.String()] == 1 {
		return 0, false, nil
	}
	if f.alive[ip.String()] {
		return 2 * time.Millisecond, true, nil
	}
	return 0, false, nil
}

func TestAddresses(t *testing.T) {
	a := Addresses(netip.MustParsePrefix("192.168.1.0/24"))
	if len(a) != 254 || a[0].String() != "192.168.1.1" || a[253].String() != "192.168.1.254" {
		t.Fatalf("/24: len %d first %v last %v", len(a), a[0], a[len(a)-1])
	}
	if a := Addresses(netip.MustParsePrefix("192.168.1.77/24")); a[0].String() != "192.168.1.1" {
		t.Fatalf("unmasked prefix not normalized: %v", a[0])
	}
	if a := Addresses(netip.MustParsePrefix("10.0.0.0/31")); len(a) != 2 {
		t.Fatalf("/31: %v", a)
	}
	if a := Addresses(netip.MustParsePrefix("10.0.0.5/32")); len(a) != 1 || a[0].String() != "10.0.0.5" {
		t.Fatalf("/32: %v", a)
	}
	if a := Addresses(netip.MustParsePrefix("10.0.0.0/30")); len(a) != 2 || a[0].String() != "10.0.0.1" {
		t.Fatalf("/30: %v", a)
	}
	if LastAddr(netip.MustParsePrefix("10.0.0.0/22")).String() != "10.0.3.255" {
		t.Fatal("LastAddr wrong")
	}
	if LastAddr(netip.MustParsePrefix("10.0.0.0/31")).String() != "10.0.0.1" {
		t.Fatal("LastAddr /31 wrong")
	}
	if LastAddr(netip.MustParsePrefix("10.0.0.5/32")).String() != "10.0.0.5" {
		t.Fatal("LastAddr /32 wrong")
	}
}

func TestSweepFindsAliveHostsSorted(t *testing.T) {
	p := &fakePinger{alive: map[string]bool{"192.168.1.20": true, "192.168.1.3": true}}
	res, err := New(p).Sweep(context.Background(), netip.MustParsePrefix("192.168.1.0/24"))
	if err != nil || len(res) != 2 {
		t.Fatalf("got %+v, %v", res, err)
	}
	if res[0].IP.String() != "192.168.1.3" || res[1].IP.String() != "192.168.1.20" || res[0].RTT != 2*time.Millisecond {
		t.Fatalf("not sorted or wrong: %+v", res)
	}
}

func TestSweepRetries(t *testing.T) {
	p := &fakePinger{alive: map[string]bool{"10.0.0.2": true}, failOnce: map[string]bool{"10.0.0.2": true}}
	res, err := New(p).Sweep(context.Background(), netip.MustParsePrefix("10.0.0.0/29"))
	if err != nil || len(res) != 1 {
		t.Fatalf("retry did not find host: %+v, %v", res, err)
	}
	if p.attempts["10.0.0.3"] != 2 {
		t.Fatalf("dead host should get 1 retry (2 attempts), got %d", p.attempts["10.0.0.3"])
	}
}

func TestSweepConcurrencyLimit(t *testing.T) {
	p := &fakePinger{}
	s := New(p)
	s.Concurrency = 8
	if _, err := s.Sweep(context.Background(), netip.MustParsePrefix("10.0.0.0/24")); err != nil {
		t.Fatal(err)
	}
	if m := p.maxSeen.Load(); m > 8 || m < 2 {
		t.Fatalf("max in flight %d, want 2..8", m)
	}
}

func TestSweepRejectsLargeAndIPv6(t *testing.T) {
	s := New(&fakePinger{})
	if _, err := s.Sweep(context.Background(), netip.MustParsePrefix("10.0.0.0/21")); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("want ErrTooLarge, got %v", err)
	}
	if _, err := s.Sweep(context.Background(), netip.MustParsePrefix("fd00::/120")); err == nil {
		t.Fatal("IPv6 must be rejected")
	}
}

func TestSweepAllHostsErrorFailsRun(t *testing.T) {
	p := &fakePinger{err: errors.New("send: network is unreachable")}
	if _, err := New(p).Sweep(context.Background(), netip.MustParsePrefix("10.0.0.0/29")); err == nil {
		t.Fatal("expected error when every host errored")
	}
}

func TestSweepSetupErrorAborts(t *testing.T) {
	p := &fakePinger{err: fmt.Errorf("%w: socket: operation not permitted", ErrSetup)}
	if _, err := New(p).Sweep(context.Background(), netip.MustParsePrefix("10.0.0.0/24")); !errors.Is(err, ErrSetup) {
		t.Fatalf("want ErrSetup, got %v", err)
	}
}

func TestSweepCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New(&fakePinger{}).Sweep(ctx, netip.MustParsePrefix("10.0.0.0/24")); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}

type errAtPinger struct {
	failIP     string
	aliveIP    string
	errored    atomic.Bool
	afterError atomic.Int32
}

func (e *errAtPinger) Ping(ctx context.Context, ip netip.Addr, timeout time.Duration) (time.Duration, bool, error) {
	if e.errored.Load() {
		e.afterError.Add(1)
	}
	time.Sleep(time.Millisecond)
	if ip.String() == e.failIP {
		e.errored.Store(true)
		return 0, false, errors.New("send: operation not permitted")
	}
	return 0, ip.String() == e.aliveIP, nil
}

func TestSweepOneHostErrorStillCompletes(t *testing.T) {
	p := &errAtPinger{failIP: "10.0.0.2", aliveIP: "10.0.0.3"}
	res, err := New(p).Sweep(context.Background(), netip.MustParsePrefix("10.0.0.0/29"))
	if err != nil {
		t.Fatalf("one failing host must not abort the sweep: %v", err)
	}
	if len(res) != 1 || res[0].IP.String() != "10.0.0.3" {
		t.Fatalf("want only 10.0.0.3 alive, got %+v", res)
	}
}
