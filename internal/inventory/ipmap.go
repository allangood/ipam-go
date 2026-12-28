package inventory

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"

	"ipam/internal/kea"
	"ipam/internal/scanner"
	"ipam/internal/store"
)

// IPStatus is the brief's "Status" type; renamed because Task 7 already exports the Status struct.
type IPStatus string

const (
	StatusReserved IPStatus = "reserved"
	StatusDHCP     IPStatus = "dhcp"
	StatusFixed    IPStatus = "fixed"
	StatusOffline  IPStatus = "offline"
	StatusFree     IPStatus = "free"
)

type IPEntry struct {
	IP           string     `json:"ip"`
	Status       IPStatus   `json:"status"`
	Alive        bool       `json:"alive"`
	RTTMs        *float64   `json:"rttMs"`
	MAC          string     `json:"mac"`
	Hostname     string     `json:"hostname"`
	DNSNames     []string   `json:"dnsNames"`
	FirstSeen    *time.Time `json:"firstSeen"`
	LastSeen     *time.Time `json:"lastSeen"`
	LeaseExpires *time.Time `json:"leaseExpires"`
	Label        string     `json:"label"`
	Note         string     `json:"note"`
}

type IPMap struct {
	Subnet    store.Subnet   `json:"subnet"`
	Entries   []IPEntry      `json:"entries"`
	LastScan  *store.ScanRun `json:"lastScan"`
	KeaError  string         `json:"keaError,omitempty"`
	DNSError  string         `json:"dnsError,omitempty"`
	Truncated bool           `json:"truncated"` // only known addresses listed: subnet larger than /22
}

// classify applies the status rules of the spec (section 5.1) in order.
func classify(reserved, leased, alive, seenBefore bool) IPStatus {
	switch {
	case reserved:
		return StatusReserved
	case leased:
		return StatusDHCP
	case alive:
		return StatusFixed
	case seenBefore:
		return StatusOffline
	}
	return StatusFree
}

// IPMap merges scan data, Kea reservations and leases, and AdGuard names for one subnet.
// Kea or AdGuard failures are reported in KeaError/DNSError instead of failing the call.
func (s *Service) IPMap(ctx context.Context, subnetID int64) (IPMap, error) {
	sub, err := s.st.GetSubnet(ctx, subnetID)
	if errors.Is(err, store.ErrNotFound) {
		return IPMap{}, ErrNotFound
	}
	if err != nil {
		return IPMap{}, err
	}
	prefix, err := netip.ParsePrefix(sub.CIDR)
	if err != nil {
		return IPMap{}, err
	}
	m := IPMap{Subnet: sub, Entries: []IPEntry{}}
	if m.LastScan, err = s.st.LastScanRun(ctx, sub.ID); err != nil {
		return IPMap{}, err
	}
	hostList, err := s.st.ListHosts(ctx, sub.ID)
	if err != nil {
		return IPMap{}, err
	}
	hosts := make(map[string]store.Host, len(hostList))
	for _, h := range hostList {
		hosts[h.IP] = h
	}

	reservations := map[string]kea.Reservation{}
	leases := map[string]kea.Lease{}
	if sub.KeaSubnetID != nil {
		rs, err := s.kea.Reservations(ctx, *sub.KeaSubnetID)
		if err != nil {
			m.KeaError = err.Error()
		}
		for _, r := range rs {
			if r.IPAddress != "" {
				reservations[r.IPAddress] = r
			}
		}
	}
	if m.KeaError == "" {
		ls, err := s.kea.Leases(ctx)
		if err != nil {
			m.KeaError = err.Error()
		}
		now := s.now()
		for _, l := range ls {
			if ip, perr := netip.ParseAddr(l.IPAddress); perr == nil && prefix.Contains(ip) && l.Active(now) {
				leases[l.IPAddress] = l
			}
		}
	}
	dnsNames := map[string][]string{}
	if rws, err := s.dns.ListRewrites(ctx); err != nil {
		m.DNSError = err.Error()
	} else {
		for _, rw := range rws {
			dnsNames[rw.Answer] = append(dnsNames[rw.Answer], rw.Domain)
		}
	}

	var addrs []netip.Addr
	if prefix.Bits() >= scanner.MinPrefixBits {
		addrs = scanner.Addresses(prefix)
	} else {
		m.Truncated = true
		seen := map[netip.Addr]bool{}
		add := func(ip string) {
			if a, err := netip.ParseAddr(ip); err == nil && prefix.Contains(a) {
				seen[a] = true
			}
		}
		for ip := range hosts {
			add(ip)
		}
		for ip := range reservations {
			add(ip)
		}
		for ip := range leases {
			add(ip)
		}
		for ip := range dnsNames {
			add(ip)
		}
		for a := range seen {
			addrs = append(addrs, a)
		}
		slices.SortFunc(addrs, func(a, b netip.Addr) int { return a.Compare(b) })
	}

	for _, a := range addrs {
		ip := a.String()
		h, hasHost := hosts[ip]
		r, reserved := reservations[ip]
		l, leased := leases[ip]
		e := IPEntry{IP: ip, Alive: hasHost && h.Alive, DNSNames: dnsNames[ip]}
		if hasHost {
			e.RTTMs, e.FirstSeen, e.LastSeen, e.Label, e.Note = h.LastRTTMs, h.FirstSeen, h.LastSeen, h.Label, h.Note
		}
		if leased {
			exp := l.Expires()
			e.MAC, e.Hostname, e.LeaseExpires = l.HWAddress, l.Hostname, &exp
		}
		if reserved {
			if r.HWAddress != "" {
				e.MAC = r.HWAddress
			}
			if r.Hostname != "" {
				e.Hostname = r.Hostname
			}
		}
		e.Status = classify(reserved, leased, e.Alive, hasHost && h.LastSeen != nil)
		m.Entries = append(m.Entries, e)
	}
	return m, nil
}
