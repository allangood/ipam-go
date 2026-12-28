package inventory

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	"ipam/internal/kea"
	"ipam/internal/scanner"
)

type checkedReservation struct {
	hw       string
	ip       netip.Addr
	hostname string
	dnsName  string
}

func findKeaSubnet(subs []kea.Subnet, id int64) (kea.Subnet, bool) {
	for _, s := range subs {
		if s.ID == id {
			return s, true
		}
	}
	return kea.Subnet{}, false
}

func normalizedOrRaw(mac string) string {
	if n, err := NormalizeMAC(mac); err == nil {
		return n
	}
	return mac
}

// validateReservation checks input against Kea's current state. Errors block the
// change; warnings need the user's confirmation. editing=true skips the
// "MAC already reserved" check, because the MAC is the reservation being edited.
func (s *Service) validateReservation(ctx context.Context, in ReservationInput, editing bool) (checkedReservation, []string, error) {
	var c checkedReservation
	var err error
	if c.hw, err = NormalizeMAC(in.HWAddress); err != nil {
		return c, nil, err
	}
	if c.ip, err = ParseIPv4(in.IPAddress); err != nil {
		return c, nil, err
	}
	c.hostname = strings.TrimSpace(in.Hostname)
	if strings.ContainsAny(c.hostname, " \t\n") {
		return c, nil, invalid("hostname %q must not contain spaces", c.hostname)
	}
	c.dnsName = strings.ToLower(strings.TrimSpace(in.DNSName))
	if c.dnsName != "" {
		if err := ValidateDNSName(c.dnsName); err != nil {
			return c, nil, err
		}
	}

	subs, err := s.kea.Subnets(ctx)
	if err != nil {
		return c, nil, &StepError{Step: "read Kea subnets", Err: err}
	}
	sub, ok := findKeaSubnet(subs, in.SubnetID)
	if !ok {
		return c, nil, invalid("Kea has no subnet with ID %d", in.SubnetID)
	}
	prefix, err := netip.ParsePrefix(sub.CIDR)
	if err != nil {
		return c, nil, fmt.Errorf("Kea subnet %d has a bad CIDR %q", sub.ID, sub.CIDR)
	}
	prefix = prefix.Masked()
	if !prefix.Contains(c.ip) {
		return c, nil, invalid("%s is outside subnet %s", c.ip, prefix)
	}
	if prefix.Bits() <= 30 && (c.ip == prefix.Addr() || c.ip == scanner.LastAddr(prefix)) {
		return c, nil, invalid("%s is the network or broadcast address of %s", c.ip, prefix)
	}

	existing, err := s.kea.Reservations(ctx, sub.ID)
	if err != nil {
		return c, nil, &StepError{Step: "read Kea reservations", Err: err}
	}
	for _, r := range existing {
		rhw := ""
		if r.HWAddress != "" {
			rhw = normalizedOrRaw(r.HWAddress)
		}
		if !editing && rhw == c.hw {
			return c, nil, invalid("%s already has a reservation in this subnet (%s)", c.hw, r.IPAddress)
		}
		if r.IPAddress == c.ip.String() && rhw != c.hw {
			owner := rhw
			if owner == "" {
				_, owner = r.Identifier()
			}
			return c, nil, invalid("%s is already reserved for %s", c.ip, owner)
		}
	}

	var warnings []string
	leases, err := s.kea.Leases(ctx)
	if err != nil {
		return c, nil, &StepError{Step: "read Kea leases", Err: err}
	}
	now := s.now()
	for _, l := range leases {
		if l.IPAddress != c.ip.String() || !l.Active(now) || normalizedOrRaw(l.HWAddress) == c.hw {
			continue
		}
		host := l.Hostname
		if host == "" {
			host = "no hostname"
		}
		warnings = append(warnings, fmt.Sprintf("%s is currently leased to %s (%s). That device keeps the address until its lease ends.",
			c.ip, normalizedOrRaw(l.HWAddress), host))
	}
	for _, p := range sub.Pools {
		if p.Contains(c.ip) {
			warnings = append(warnings, fmt.Sprintf("%s is inside the dynamic pool %s-%s. That works, but an address outside the pool is cleaner.",
				c.ip, p.Start, p.End))
		}
	}
	if c.dnsName != "" {
		if rws, err := s.dns.ListRewrites(ctx); err == nil {
			for _, rw := range rws {
				if strings.EqualFold(rw.Domain, c.dnsName) && rw.Answer != c.ip.String() {
					warnings = append(warnings, fmt.Sprintf("DNS name %s already points to %s; AdGuard will return both addresses.", c.dnsName, rw.Answer))
				}
			}
		}
	}
	return c, warnings, nil
}
