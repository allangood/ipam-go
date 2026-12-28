// Package scanner finds which addresses of an IPv4 subnet answer ping.
package scanner

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// MinPrefixBits is the largest subnet that can be scanned: /22 = 1024 addresses.
const MinPrefixBits = 22

var ErrTooLarge = errors.New("subnet too large to scan: the maximum is /22 (1024 addresses)")

// ErrSetup marks a ping error that would hit every host (the pinger or its socket could
// not be created). A Pinger wraps such errors with it; Sweep then aborts at once.
var ErrSetup = errors.New("ping setup failed")

// Pinger sends one echo request. ok=false with err=nil means no reply. Any other err is
// a failure for this host only (counted as no reply), unless it wraps ErrSetup, which
// aborts the sweep.
type Pinger interface {
	Ping(ctx context.Context, ip netip.Addr, timeout time.Duration) (rtt time.Duration, ok bool, err error)
}

type Result struct {
	IP  netip.Addr
	RTT time.Duration
}

type Scanner struct {
	pinger      Pinger
	Concurrency int
	Timeout     time.Duration
	Retries     int
}

func New(p Pinger) *Scanner {
	return &Scanner{pinger: p, Concurrency: 64, Timeout: time.Second, Retries: 1}
}

// Addresses lists the host addresses of an IPv4 prefix. Network and broadcast
// addresses are left out for /30 and larger. Callers must limit the prefix size.
func Addresses(p netip.Prefix) []netip.Addr {
	p = p.Masked()
	n := 1 << (32 - p.Bits())
	out := make([]netip.Addr, 0, n)
	a := p.Addr()
	for i := 0; i < n; i++ {
		out = append(out, a)
		a = a.Next()
	}
	if p.Bits() <= 30 {
		out = out[1 : len(out)-1]
	}
	return out
}

// LastAddr returns the highest address of an IPv4 prefix (the broadcast address for /30 and larger).
func LastAddr(p netip.Prefix) netip.Addr {
	b := p.Masked().Addr().As4()
	host := uint32(1)<<(32-p.Bits()) - 1
	v := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	v |= host
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
}

// Sweep pings every host address of p and returns those that replied, sorted by IP.
func (s *Scanner) Sweep(ctx context.Context, p netip.Prefix) ([]Result, error) {
	if !p.Addr().Is4() {
		return nil, errors.New("only IPv4 subnets can be scanned")
	}
	if p.Bits() < MinPrefixBits {
		return nil, ErrTooLarge
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		mu       sync.Mutex
		results  []Result
		firstErr error // first setup error, or first per-host error
		setupErr bool
		errCount int
		wg       sync.WaitGroup
	)
	sem := make(chan struct{}, max(1, s.Concurrency))
	addrs := Addresses(p)
	for _, a := range addrs {
		if wctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(a netip.Addr) {
			defer wg.Done()
			defer func() { <-sem }()
			for attempt := 0; attempt <= s.Retries && wctx.Err() == nil; attempt++ {
				rtt, ok, err := s.pinger.Ping(wctx, a, s.Timeout)
				if err != nil {
					mu.Lock()
					if firstErr == nil || (errors.Is(err, ErrSetup) && !setupErr) {
						firstErr = err
					}
					if errors.Is(err, ErrSetup) {
						setupErr = true
						cancel()
					}
					errCount++
					mu.Unlock()
					return // this host counts as no reply
				}
				if ok {
					mu.Lock()
					results = append(results, Result{IP: a, RTT: rtt})
					mu.Unlock()
					return
				}
			}
		}(a)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if firstErr != nil && (setupErr || (errCount == len(addrs) && len(addrs) > 0)) {
		return nil, fmt.Errorf("ping: %w", firstErr) // systematic failure: do not report every host as offline
	}
	slices.SortFunc(results, func(x, y Result) int { return x.IP.Compare(y.IP) })
	return results, nil
}
