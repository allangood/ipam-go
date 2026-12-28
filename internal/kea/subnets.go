package kea

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
)

type Pool struct {
	Start netip.Addr `json:"start"`
	End   netip.Addr `json:"end"`
}

func (p Pool) Contains(a netip.Addr) bool { return p.Start.Compare(a) <= 0 && a.Compare(p.End) <= 0 }

type Subnet struct {
	ID    int64  `json:"id"`
	CIDR  string `json:"cidr"`
	Pools []Pool `json:"pools"`
}

// Subnets lists Kea's IPv4 subnets (including those inside shared networks) from config-get.
func (c *Client) Subnets(ctx context.Context) ([]Subnet, error) {
	cfg, err := c.ConfigGet(ctx)
	if err != nil {
		return nil, err
	}
	return parseSubnets(cfg)
}

type rawSubnet struct {
	ID     int64  `json:"id"`
	Subnet string `json:"subnet"`
	Pools  []struct {
		Pool string `json:"pool"`
	} `json:"pools"`
}

func parseSubnets(cfg json.RawMessage) ([]Subnet, error) {
	var doc struct {
		Dhcp4 struct {
			Subnet4        []rawSubnet `json:"subnet4"`
			SharedNetworks []struct {
				Subnet4 []rawSubnet `json:"subnet4"`
			} `json:"shared-networks"`
		} `json:"Dhcp4"`
	}
	if err := json.Unmarshal(cfg, &doc); err != nil {
		return nil, fmt.Errorf("kea config-get: decode subnets: %w", err)
	}
	raws := doc.Dhcp4.Subnet4
	for _, sn := range doc.Dhcp4.SharedNetworks {
		raws = append(raws, sn.Subnet4...)
	}
	subs := make([]Subnet, 0, len(raws))
	for _, r := range raws {
		s := Subnet{ID: r.ID, CIDR: r.Subnet, Pools: []Pool{}}
		for _, p := range r.Pools {
			pool, err := parsePool(p.Pool)
			if err != nil {
				return nil, fmt.Errorf("kea subnet %d: %w", r.ID, err)
			}
			s.Pools = append(s.Pools, pool)
		}
		subs = append(subs, s)
	}
	return subs, nil
}

// parsePool accepts "a-b", "a - b" and CIDR notation.
func parsePool(s string) (Pool, error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return Pool{}, fmt.Errorf("bad pool %q: %w", s, err)
		}
		p = p.Masked()
		start := p.Addr()
		b := start.As4()
		v := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
		v |= uint32(1)<<(32-p.Bits()) - 1
		end := netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
		return Pool{Start: start, End: end}, nil
	}
	a, b, found := strings.Cut(s, "-")
	if !found {
		return Pool{}, fmt.Errorf("bad pool %q", s)
	}
	start, err1 := netip.ParseAddr(strings.TrimSpace(a))
	end, err2 := netip.ParseAddr(strings.TrimSpace(b))
	if err1 != nil || err2 != nil {
		return Pool{}, fmt.Errorf("bad pool %q", s)
	}
	return Pool{Start: start, End: end}, nil
}
