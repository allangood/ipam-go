package scanner

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"

	probing "github.com/prometheus-community/pro-bing"
)

// ProBingPinger sends real ICMP echo requests. Privileged mode needs the NET_RAW
// capability; unprivileged mode needs net.ipv4.ping_group_range to include our group.
type ProBingPinger struct{ privileged bool }

func (p ProBingPinger) Ping(ctx context.Context, ip netip.Addr, timeout time.Duration) (time.Duration, bool, error) {
	pg, err := probing.NewPinger(ip.String())
	if err != nil {
		return 0, false, fmt.Errorf("%w: %v", ErrSetup, err)
	}
	pg.SetPrivileged(p.privileged)
	pg.Count = 1
	pg.Timeout = timeout
	if err := pg.RunWithContext(ctx); err != nil {
		if ctx.Err() != nil {
			return 0, false, ctx.Err()
		}
		var oe *net.OpError
		if errors.As(err, &oe) && oe.Op == "listen" {
			return 0, false, fmt.Errorf("%w: %v", ErrSetup, err) // socket creation fails for every host
		}
		return 0, false, err
	}
	st := pg.Statistics()
	if st.PacketsRecv == 0 {
		return 0, false, nil
	}
	return st.AvgRtt, true, nil
}

// Detect finds a working way to ping by pinging 127.0.0.1, preferring privileged ICMP.
func Detect(ctx context.Context) (Pinger, string, error) {
	lo := netip.MustParseAddr("127.0.0.1")
	for _, priv := range []bool{true, false} {
		p := ProBingPinger{privileged: priv}
		if _, ok, err := p.Ping(ctx, lo, 2*time.Second); err == nil && ok {
			if priv {
				return p, "privileged", nil
			}
			return p, "unprivileged", nil
		}
	}
	return nil, "", errors.New("cannot send ICMP pings: add the NET_RAW capability to the container (cap_add: [NET_RAW]) " +
		"or allow unprivileged ping with sysctl net.ipv4.ping_group_range=\"0 2147483647\"")
}
