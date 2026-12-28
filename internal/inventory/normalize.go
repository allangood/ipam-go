package inventory

import (
	"net"
	"net/netip"
	"strings"
)

// NormalizeMAC accepts the usual MAC formats and returns lower-case colon form.
func NormalizeMAC(s string) (string, error) {
	hw, err := net.ParseMAC(strings.TrimSpace(s))
	if err != nil || len(hw) != 6 {
		return "", invalid("invalid MAC address %q: use a form like aa:bb:cc:dd:ee:ff", s)
	}
	return hw.String(), nil
}

func ParseIPv4(s string) (netip.Addr, error) {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil || !a.Is4() {
		return netip.Addr{}, invalid("invalid IPv4 address %q", s)
	}
	return a, nil
}

// SuggestDNSName turns a DHCP hostname into a DNS name: the first label,
// lower-cased, other characters replaced by '-', plus the domain. Returns "" if nothing usable is left.
func SuggestDNSName(hostname, domain string) string {
	h := strings.ToLower(strings.TrimSpace(hostname))
	if i := strings.IndexByte(h, '.'); i >= 0 {
		h = h[:i]
	}
	var b strings.Builder
	for _, r := range h {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	label := strings.Trim(b.String(), "-")
	if len(label) > 63 {
		label = strings.TrimRight(label[:63], "-")
	}
	if label == "" {
		return ""
	}
	if domain == "" {
		return label
	}
	return label + "." + domain
}

// ValidateDNSName checks a lower-case DNS name. A leading "*." wildcard is allowed.
func ValidateDNSName(name string) error {
	if name == "" {
		return invalid("DNS name is empty")
	}
	if len(name) > 253 {
		return invalid("DNS name is longer than 253 characters")
	}
	labels := strings.Split(name, ".")
	for i, l := range labels {
		if l == "*" && i == 0 && len(labels) > 1 {
			continue
		}
		if l == "" || len(l) > 63 {
			return invalid("DNS name %q has an empty or too long part", name)
		}
		for _, r := range l {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return invalid("DNS name %q may only contain a-z, 0-9, '-', '_' and '.'", name)
			}
		}
		if l[0] == '-' || l[len(l)-1] == '-' {
			return invalid("parts of DNS name %q must not start or end with '-'", name)
		}
	}
	return nil
}
