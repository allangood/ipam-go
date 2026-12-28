package inventory

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"ipam/internal/kea"
	"ipam/internal/scanner"
	"ipam/internal/store"
)

type SubnetInput struct {
	CIDR        string `json:"cidr"`
	Name        string `json:"name"`
	KeaSubnetID *int64 `json:"keaSubnetId"`
	ScanEnabled bool   `json:"scanEnabled"`
}

func (s *Service) ListSubnets(ctx context.Context) ([]store.Subnet, error) {
	return s.st.ListSubnets(ctx)
}

func parseSubnetCIDR(cidr string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(strings.TrimSpace(cidr))
	if err != nil || !p.Addr().Is4() {
		return netip.Prefix{}, invalid("%q is not an IPv4 subnet like 192.168.1.0/24", cidr)
	}
	if p != p.Masked() {
		return netip.Prefix{}, invalid("%s is not a network address; did you mean %s?", p, p.Masked())
	}
	return p, nil
}

func checkScan(p netip.Prefix, scan bool) error {
	if scan && p.Bits() < scanner.MinPrefixBits {
		return invalid("%s is larger than /%d, so it cannot be scanned", p, scanner.MinPrefixBits)
	}
	return nil
}

func (s *Service) CreateSubnet(ctx context.Context, in SubnetInput) (store.Subnet, error) {
	p, err := parseSubnetCIDR(in.CIDR)
	if err != nil {
		return store.Subnet{}, err
	}
	if err := checkScan(p, in.ScanEnabled); err != nil {
		return store.Subnet{}, err
	}
	sub, err := s.st.CreateSubnet(ctx, store.Subnet{
		CIDR: p.String(), Name: strings.TrimSpace(in.Name), KeaSubnetID: in.KeaSubnetID, ScanEnabled: in.ScanEnabled,
	})
	if errors.Is(err, store.ErrDuplicate) {
		return store.Subnet{}, invalid("subnet %s already exists", p)
	}
	return sub, err
}

// UpdateSubnet changes name, Kea link and scanning. The CIDR cannot change; in.CIDR is ignored.
func (s *Service) UpdateSubnet(ctx context.Context, id int64, in SubnetInput) (store.Subnet, error) {
	sub, err := s.st.GetSubnet(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return store.Subnet{}, ErrNotFound
	}
	if err != nil {
		return store.Subnet{}, err
	}
	p, err := netip.ParsePrefix(sub.CIDR)
	if err != nil {
		return store.Subnet{}, err
	}
	if err := checkScan(p, in.ScanEnabled); err != nil {
		return store.Subnet{}, err
	}
	sub.Name, sub.KeaSubnetID, sub.ScanEnabled = strings.TrimSpace(in.Name), in.KeaSubnetID, in.ScanEnabled
	if err := s.st.UpdateSubnet(ctx, sub); err != nil {
		return store.Subnet{}, err
	}
	return sub, nil
}

func (s *Service) DeleteSubnet(ctx context.Context, id int64) error {
	if err := s.st.DeleteSubnet(ctx, id); errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	} else {
		return err
	}
}

func (s *Service) KeaSubnets(ctx context.Context) ([]kea.Subnet, error) {
	subs, err := s.kea.Subnets(ctx)
	if err != nil {
		return nil, unavailable("Kea", err)
	}
	return subs, nil
}

// ImportKeaSubnets adds Kea's subnets that the app doesn't know yet and links existing ones by CIDR.
func (s *Service) ImportKeaSubnets(ctx context.Context) ([]store.Subnet, error) {
	ks, err := s.kea.Subnets(ctx)
	if err != nil {
		return nil, unavailable("Kea", err)
	}
	existing, err := s.st.ListSubnets(ctx)
	if err != nil {
		return nil, err
	}
	byCIDR := map[string]store.Subnet{}
	for _, sub := range existing {
		byCIDR[sub.CIDR] = sub
	}
	for _, k := range ks {
		p, err := netip.ParsePrefix(k.CIDR)
		if err != nil || !p.Addr().Is4() {
			continue
		}
		cidr := p.Masked().String()
		id := k.ID
		if ex, ok := byCIDR[cidr]; ok {
			if ex.KeaSubnetID == nil || *ex.KeaSubnetID != id {
				ex.KeaSubnetID = &id
				if err := s.st.UpdateSubnet(ctx, ex); err != nil {
					return nil, err
				}
			}
			continue
		}
		created, err := s.st.CreateSubnet(ctx, store.Subnet{
			CIDR: cidr, Name: fmt.Sprintf("Kea subnet %d", id), KeaSubnetID: &id,
			ScanEnabled: p.Masked().Bits() >= scanner.MinPrefixBits,
		})
		if err != nil {
			return nil, err
		}
		byCIDR[cidr] = created
	}
	return s.st.ListSubnets(ctx)
}

// SetHostNote stores a label and note for an IP inside one of the app's subnets.
func (s *Service) SetHostNote(ctx context.Context, ipStr, label, note string) error {
	ip, err := ParseIPv4(ipStr)
	if err != nil {
		return err
	}
	subs, err := s.st.ListSubnets(ctx)
	if err != nil {
		return err
	}
	for _, sub := range subs {
		if p, err := netip.ParsePrefix(sub.CIDR); err == nil && p.Contains(ip) {
			return s.st.SetHostNote(ctx, ip.String(), sub.ID, strings.TrimSpace(label), strings.TrimSpace(note))
		}
	}
	return invalid("%s is not inside any subnet; add the subnet first", ip)
}
