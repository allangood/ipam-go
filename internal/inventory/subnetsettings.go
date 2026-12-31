package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"ipam/internal/kea"
)

const maxListedLeases = 10

func inPools(pools []kea.Pool, a netip.Addr) bool {
	return slices.ContainsFunc(pools, func(p kea.Pool) bool { return p.Contains(a) })
}

// gatewayProblems describes what is unusual about the gateway that clients of this subnet get.
func (d *subnetDoc) gatewayProblems() ([]string, error) {
	prefix, err := d.prefix()
	if err != nil {
		return nil, err
	}
	pools, err := d.pools()
	if err != nil {
		return nil, err
	}
	o := d.option(optGateway)
	values := o.Value
	if !o.Custom {
		values = o.Inherited
	}
	if len(values) == 0 {
		return []string{"This subnet has no gateway. Devices may lose access to other networks."}, nil
	}
	var out []string
	for _, v := range values {
		ip, err := netip.ParseAddr(v)
		if err != nil {
			continue
		}
		if !prefix.Contains(ip) {
			out = append(out, fmt.Sprintf("Gateway %s is outside subnet %s. Devices may lose access to other networks.", ip, prefix))
		} else if inPools(pools, ip) {
			out = append(out, fmt.Sprintf("Gateway %s is inside a pool. Kea could give its address to another device.", ip))
		}
	}
	return out, nil
}

// leaseWarning lists active leases that were inside the old pools and are outside the new ones.
func (s *Service) leaseWarning(ctx context.Context, id int64, old, new []kea.Pool) (string, error) {
	leases, err := s.kea.Leases(ctx)
	if err != nil {
		return "", &StepError{Step: "read Kea leases", Err: err}
	}
	reservations, err := s.kea.Reservations(ctx, id)
	if err != nil {
		return "", &StepError{Step: "read Kea reservations", Err: err}
	}
	reserved := map[string]bool{}
	for _, r := range reservations {
		reserved[r.IPAddress] = true
	}
	now := s.now()
	var lost []kea.Lease
	for _, l := range leases {
		ip, err := netip.ParseAddr(l.IPAddress)
		if err != nil || l.SubnetID != id || !l.Active(now) || reserved[l.IPAddress] || !inPools(old, ip) || inPools(new, ip) {
			continue
		}
		lost = append(lost, l)
	}
	if len(lost) == 0 {
		return "", nil
	}
	slices.SortFunc(lost, func(a, b kea.Lease) int { return compareIP(a.IPAddress, b.IPAddress) })
	var names []string
	for _, l := range lost[:min(len(lost), maxListedLeases)] {
		host := l.Hostname
		if host == "" {
			host = "no hostname"
		}
		names = append(names, fmt.Sprintf("%s (%s, %s)", l.IPAddress, normalizedOrRaw(l.HWAddress), host))
	}
	more := ""
	if n := len(lost) - len(names); n > 0 {
		more = fmt.Sprintf(", and %d more", n)
	}
	noun, who := "active leases are", "these devices"
	if len(lost) == 1 {
		noun, who = "active lease is", "this device"
	}
	return fmt.Sprintf("%d %s outside the new pools, so %s may have to change address: %s%s.",
		len(lost), noun, who, strings.Join(names, ", "), more), nil
}

func (s *Service) subnetWarnings(ctx context.Context, id int64, old, new *subnetDoc) ([]string, error) {
	var out []string
	oldPools, err := old.pools()
	if err != nil {
		return nil, err
	}
	newPools, err := new.pools()
	if err != nil {
		return nil, err
	}
	if !slices.Equal(oldPools, newPools) {
		w, err := s.leaseWarning(ctx, id, oldPools, newPools)
		if err != nil {
			return nil, err
		}
		if w != "" {
			out = append(out, w)
		}
		if len(newPools) == 0 {
			out = append(out, "This removes the last pool. Devices without a reservation will not get an address.")
		}
	}
	before, err := old.gatewayProblems()
	if err != nil {
		return nil, err
	}
	after, err := new.gatewayProblems()
	if err != nil {
		return nil, err
	}
	for _, p := range after {
		if !slices.Contains(before, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// sendSubnet runs subnet4-update. If Kea didn't answer, the change may have been applied, so the old subnet is sent back.
func (s *Service) sendSubnet(ctx context.Context, target string, old, new json.RawMessage) error {
	err := s.kea.SubnetUpdate(ctx, new)
	s.logChange(ctx, "kea.subnet-update", target, map[string]any{"old": old, "new": new}, err)
	if err == nil {
		return nil
	}
	var refused *kea.Error
	if errors.As(err, &refused) || errors.Is(err, kea.ErrNotFound) {
		return &StepError{Step: "update subnet", Err: err}
	}
	rbErr := s.kea.SubnetUpdate(ctx, old)
	s.logChange(ctx, "kea.rollback", target, nil, rbErr)
	if rbErr != nil {
		return &StepError{Step: "update subnet", Err: fmt.Errorf("%w; restoring the old settings also failed: %v. Check the subnet in Kea", err, rbErr)}
	}
	return &StepError{Step: "update subnet", Err: fmt.Errorf("%w (the old settings were restored)", err)}
}

// UpdateSubnetSettings: validate, back up, subnet4-update, config-write (undo on failure).
func (s *Service) UpdateSubnetSettings(ctx context.Context, id int64, in SubnetSettingsInput) (SubnetSettings, error) {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	old, err := s.readSubnetDoc(ctx, id)
	if err != nil {
		return SubnetSettings{}, err
	}
	cur, err := old.settings()
	if err != nil {
		return SubnetSettings{}, err
	}
	if cur.Fingerprint != in.ExpectedFingerprint {
		return SubnetSettings{}, &ConflictError{Msg: "the subnet was changed outside this form since you loaded it; reload and try again"}
	}
	if !cur.Editable {
		return SubnetSettings{}, invalid(`Kea has not loaded the subnet commands; add { "library": "%s" } to hooks-libraries in kea-dhcp4.conf and restart Kea`, cur.HookPath)
	}
	new, err := old.apply(in)
	if err != nil {
		return SubnetSettings{}, err
	}
	oldRaw, err := keaJSON(old.subnet)
	if err != nil {
		return SubnetSettings{}, err
	}
	newRaw, err := keaJSON(new.subnet)
	if err != nil {
		return SubnetSettings{}, err
	}
	if bytes.Equal(oldRaw, newRaw) {
		return cur, nil
	}
	warnings, err := s.subnetWarnings(ctx, id, old, new)
	if err != nil {
		return SubnetSettings{}, err
	}
	if len(warnings) > 0 && !in.Confirm {
		return SubnetSettings{}, &ConfirmError{Warnings: warnings}
	}
	ctx = context.WithoutCancel(ctx) // finish and, if needed, undo even if the client disconnects
	target := fmt.Sprintf("subnet %d / %s", id, cur.CIDR)
	if err := s.backup(ctx, target); err != nil {
		return SubnetSettings{}, err
	}
	if err := s.sendSubnet(ctx, target, oldRaw, newRaw); err != nil {
		return SubnetSettings{}, err
	}
	if err := s.configWrite(ctx, target, func() error { return s.kea.SubnetUpdate(ctx, oldRaw) }); err != nil {
		return SubnetSettings{}, err
	}
	if saved, err := s.SubnetSettings(ctx, id); err == nil {
		return saved, nil
	}
	return new.settings() // saved, but Kea could not be read again
}

func (s *Service) readSubnetDoc(ctx context.Context, id int64) (*subnetDoc, error) {
	cfg, err := s.kea.ConfigGet(ctx)
	if err != nil {
		return nil, unavailable("Kea", err)
	}
	return parseSubnetDoc(cfg, id)
}

// SubnetSettings reads the editable DHCP settings of one Kea subnet.
func (s *Service) SubnetSettings(ctx context.Context, id int64) (SubnetSettings, error) {
	d, err := s.readSubnetDoc(ctx, id)
	if err != nil {
		return SubnetSettings{}, err
	}
	return d.settings()
}
