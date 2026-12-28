package inventory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"ipam/internal/adguard"
	"ipam/internal/kea"
	"ipam/internal/store"
)

type ReservationView struct {
	SubnetID       int64  `json:"subnetId"`
	HWAddress      string `json:"hwAddress"`
	IPAddress      string `json:"ipAddress"`
	Hostname       string `json:"hostname"`
	IdentifierType string `json:"identifierType"`
	Identifier     string `json:"identifier"`
	ReadOnly       bool   `json:"readOnly"` // identified by something other than a MAC: not editable here
	DNSName        string `json:"dnsName"`
	DNSLinkBroken  bool   `json:"dnsLinkBroken"`
}

type ReservationList struct {
	Reservations []ReservationView `json:"reservations"`
	DNSError     string            `json:"dnsError,omitempty"`
}

type LeaseView struct {
	IPAddress        string    `json:"ipAddress"`
	HWAddress        string    `json:"hwAddress"`
	Hostname         string    `json:"hostname"`
	SubnetID         int64     `json:"subnetId"`
	Expires          time.Time `json:"expires"`
	Reserved         bool      `json:"reserved"`
	SuggestedDNSName string    `json:"suggestedDnsName"`
}

type ReservationInput struct {
	SubnetID  int64  `json:"subnetId"`
	HWAddress string `json:"hwAddress"`
	IPAddress string `json:"ipAddress"`
	Hostname  string `json:"hostname"`
	DNSName   string `json:"dnsName"`
	Confirm   bool   `json:"confirm"`
}

type ReservationUpdate struct {
	ExpectedIPAddress string `json:"expectedIpAddress"`
	ExpectedHostname  string `json:"expectedHostname"`
	IPAddress         string `json:"ipAddress"`
	Hostname          string `json:"hostname"`
	UpdateDNS         bool   `json:"updateDns"`
	Confirm           bool   `json:"confirm"`
}

type ReservationDelete struct {
	ExpectedIPAddress string `json:"expectedIpAddress"`
	DeleteDNS         bool   `json:"deleteDns"`
}

type MutationResult struct {
	Reservation *ReservationView `json:"reservation,omitempty"`
	DNSError    string           `json:"dnsError,omitempty"`
}

func linkKey(subnetID int64, hw string) string { return fmt.Sprintf("%d|%s", subnetID, hw) }

func rewriteKey(domain, answer string) string { return strings.ToLower(domain) + "|" + answer }

func compareIP(a, b string) int {
	x, errX := netip.ParseAddr(a)
	y, errY := netip.ParseAddr(b)
	if errX != nil || errY != nil {
		return strings.Compare(a, b)
	}
	return x.Compare(y)
}

func viewOf(r kea.Reservation) ReservationView {
	typ, id := r.Identifier()
	v := ReservationView{
		SubnetID: r.SubnetID, IPAddress: r.IPAddress, Hostname: r.Hostname,
		IdentifierType: typ, Identifier: id, ReadOnly: typ != "hw-address",
	}
	if r.HWAddress != "" {
		v.HWAddress = normalizedOrRaw(r.HWAddress)
		v.Identifier = v.HWAddress
	}
	return v
}

func (s *Service) rewriteSet(ctx context.Context) (map[string]bool, error) {
	rws, err := s.dns.ListRewrites(ctx)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(rws))
	for _, rw := range rws {
		set[rewriteKey(rw.Domain, rw.Answer)] = true
	}
	return set, nil
}

// ListReservations lists every reservation of every Kea subnet with its linked DNS name.
func (s *Service) ListReservations(ctx context.Context) (ReservationList, error) {
	subs, err := s.kea.Subnets(ctx)
	if err != nil {
		return ReservationList{}, unavailable("Kea", err)
	}
	links, err := s.st.ListDNSLinks(ctx)
	if err != nil {
		return ReservationList{}, err
	}
	byKey := make(map[string]store.DNSLink, len(links))
	for _, l := range links {
		byKey[linkKey(l.KeaSubnetID, l.HWAddress)] = l
	}
	out := ReservationList{Reservations: []ReservationView{}}
	rwSet, dnsErr := s.rewriteSet(ctx)
	if dnsErr != nil {
		out.DNSError = dnsErr.Error()
	}
	for _, sub := range subs {
		rs, err := s.kea.Reservations(ctx, sub.ID)
		if err != nil {
			return ReservationList{}, unavailable("Kea", err)
		}
		for _, r := range rs {
			v := viewOf(r)
			if l, ok := byKey[linkKey(v.SubnetID, v.HWAddress)]; ok && !v.ReadOnly {
				v.DNSName = l.DNSName
				v.DNSLinkBroken = dnsErr == nil && !rwSet[rewriteKey(l.DNSName, l.IP)]
			}
			out.Reservations = append(out.Reservations, v)
		}
	}
	slices.SortFunc(out.Reservations, func(a, b ReservationView) int {
		if c := cmp.Compare(a.SubnetID, b.SubnetID); c != 0 {
			return c
		}
		return compareIP(a.IPAddress, b.IPAddress)
	})
	return out, nil
}

// ListLeases lists active leases, marking those whose device or address already has a reservation.
func (s *Service) ListLeases(ctx context.Context) ([]LeaseView, error) {
	leases, err := s.kea.Leases(ctx)
	if err != nil {
		return nil, unavailable("Kea", err)
	}
	now := s.now()
	reserved := map[string]bool{}
	fetched := map[int64]bool{}
	out := []LeaseView{}
	for _, l := range leases {
		if !l.Active(now) {
			continue
		}
		if !fetched[l.SubnetID] {
			fetched[l.SubnetID] = true
			rs, err := s.kea.Reservations(ctx, l.SubnetID)
			if err != nil {
				return nil, unavailable("Kea", err)
			}
			for _, r := range rs {
				if r.HWAddress != "" {
					reserved[linkKey(l.SubnetID, normalizedOrRaw(r.HWAddress))] = true
				}
				if r.IPAddress != "" {
					reserved[linkKey(l.SubnetID, r.IPAddress)] = true
				}
			}
		}
		hw := normalizedOrRaw(l.HWAddress)
		out = append(out, LeaseView{
			IPAddress: l.IPAddress, HWAddress: hw, Hostname: l.Hostname, SubnetID: l.SubnetID, Expires: l.Expires(),
			Reserved:         reserved[linkKey(l.SubnetID, hw)] || reserved[linkKey(l.SubnetID, l.IPAddress)],
			SuggestedDNSName: SuggestDNSName(l.Hostname, s.domain),
		})
	}
	slices.SortFunc(out, func(a, b LeaseView) int { return compareIP(a.IPAddress, b.IPAddress) })
	return out, nil
}

func withRollback(err, rbErr error) error {
	if rbErr == nil {
		var ke *kea.Error
		if !errors.As(err, &ke) || ke.Result != 1 {
			// timeout or transport error: Kea may have completed the write
			return fmt.Errorf("%w (the change was undone in Kea's memory, but Kea may still have written the change: check kea-dhcp4.conf)", err)
		}
		return fmt.Errorf("%w (the change was undone in Kea's memory)", err)
	}
	return fmt.Errorf("%w; undoing the change also failed: %v. Kea's memory and its config file now differ: check Kea", err, rbErr)
}

func (s *Service) backup(ctx context.Context, target string) error {
	err := s.backupKeaConfig(ctx)
	s.logChange(ctx, "kea.backup", target, nil, err)
	if err != nil {
		return &StepError{Step: "back up Kea config", Err: err}
	}
	return nil
}

// configWrite saves Kea's config; on failure it runs undo and reports both results.
func (s *Service) configWrite(ctx context.Context, target string, undo func() error) error {
	err := s.kea.ConfigWrite(ctx)
	s.logChange(ctx, "kea.config-write", target, nil, err)
	if err == nil {
		return nil
	}
	rbErr := undo()
	s.logChange(ctx, "kea.rollback", target, nil, rbErr)
	return &StepError{Step: "save Kea config", Err: withRollback(err, rbErr)}
}

// CreateReservation: validate, back up, reservation-add, config-write (undo on failure), then optional DNS.
func (s *Service) CreateReservation(ctx context.Context, in ReservationInput) (MutationResult, error) {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	c, warnings, err := s.validateReservation(ctx, in, false)
	if err != nil {
		return MutationResult{}, err
	}
	if len(warnings) > 0 && !in.Confirm {
		return MutationResult{}, &ConfirmError{Warnings: warnings}
	}
	ctx = context.WithoutCancel(ctx) // finish and, if needed, undo even if the client disconnects
	target := fmt.Sprintf("subnet %d / %s", in.SubnetID, c.hw)
	r := kea.Reservation{SubnetID: in.SubnetID, HWAddress: c.hw, IPAddress: c.ip.String(), Hostname: c.hostname}
	if err := s.backup(ctx, target); err != nil {
		return MutationResult{}, err
	}
	err = s.kea.AddReservation(ctx, r)
	s.logChange(ctx, "kea.reservation-add", target, r, err)
	if err != nil {
		return MutationResult{}, &StepError{Step: "add reservation", Err: err}
	}
	if err := s.configWrite(ctx, target, func() error { return s.kea.DeleteReservation(ctx, r.SubnetID, r.HWAddress) }); err != nil {
		return MutationResult{}, err
	}
	v := viewOf(r)
	res := MutationResult{Reservation: &v}
	if c.dnsName != "" {
		if err := s.attachDNS(ctx, r, c.dnsName); err != nil {
			res.DNSError = err.Error()
		} else {
			v.DNSName = c.dnsName
		}
	}
	return res, nil
}

// attachDNS creates the rewrite name → reservation IP (reusing an identical existing one) and records the link.
func (s *Service) attachDNS(ctx context.Context, r kea.Reservation, name string) error {
	rw := adguard.Rewrite{Domain: name, Answer: r.IPAddress}
	existing, err := s.dns.ListRewrites(ctx)
	if err != nil {
		s.logChange(ctx, "adguard.rewrite-add", name, rw, err)
		return err
	}
	exists := false
	for _, e := range existing {
		if rewriteKey(e.Domain, e.Answer) == rewriteKey(name, r.IPAddress) {
			exists = true
			break
		}
	}
	if !exists {
		err := s.dns.AddRewrite(ctx, rw)
		s.logChange(ctx, "adguard.rewrite-add", name, rw, err)
		if err != nil {
			return err
		}
	}
	return s.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: r.SubnetID, HWAddress: r.HWAddress, IP: r.IPAddress, DNSName: name})
}

// AttachDNS gives an existing reservation a DNS name: used for "Retry DNS", adding a name later, and recreating a broken link.
func (s *Service) AttachDNS(ctx context.Context, subnetID int64, hwIn, nameIn string) (MutationResult, error) {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	ctx = context.WithoutCancel(ctx)
	hw, err := NormalizeMAC(hwIn)
	if err != nil {
		return MutationResult{}, err
	}
	name := strings.ToLower(strings.TrimSpace(nameIn))
	if err := ValidateDNSName(name); err != nil {
		return MutationResult{}, err
	}
	r, err := s.kea.GetReservation(ctx, subnetID, hw)
	if err != nil {
		return MutationResult{}, unavailable("Kea", err)
	}
	if r == nil {
		return MutationResult{}, ErrNotFound
	}
	link, err := s.st.GetDNSLink(ctx, subnetID, hw)
	if err != nil {
		return MutationResult{}, err
	}
	if link != nil && link.DNSName != name {
		rwSet, err := s.rewriteSet(ctx)
		if err != nil {
			return MutationResult{}, unavailable("AdGuard", err)
		}
		if rwSet[rewriteKey(link.DNSName, link.IP)] {
			return MutationResult{}, invalid("this reservation already has the DNS name %s; change or delete it on the DNS page first", link.DNSName)
		}
	}
	if err := s.attachDNS(ctx, *r, name); err != nil {
		return MutationResult{}, &StepError{Step: "add DNS name", Err: err}
	}
	v := viewOf(*r)
	v.DNSName = name
	return MutationResult{Reservation: &v}, nil
}

// replaceReservation uses reservation-update, or delete+add on Kea versions without it.
func (s *Service) replaceReservation(ctx context.Context, old, new kea.Reservation) error {
	err := s.kea.UpdateReservation(ctx, new)
	if !kea.IsUnsupported(err) {
		return err
	}
	if err := s.kea.DeleteReservation(ctx, old.SubnetID, old.HWAddress); err != nil {
		return err
	}
	if err := s.kea.AddReservation(ctx, new); err != nil {
		if rerr := s.kea.AddReservation(ctx, old); rerr != nil {
			return fmt.Errorf("%w (restoring the old reservation also failed: %v)", err, rerr)
		}
		return err
	}
	return nil
}

// currentReservation re-reads a reservation and checks it still has the IP (and hostname) the user loaded.
func (s *Service) currentReservation(ctx context.Context, subnetID int64, hw, wantIP string, wantHost *string) (*kea.Reservation, error) {
	cur, err := s.kea.GetReservation(ctx, subnetID, hw)
	if err != nil {
		return nil, &StepError{Step: "read reservation", Err: err}
	}
	if cur == nil {
		return nil, ErrNotFound
	}
	if cur.IPAddress != wantIP || (wantHost != nil && cur.Hostname != *wantHost) {
		return nil, &ConflictError{Msg: "the reservation was changed outside this app since you loaded it; reload and try again"}
	}
	return cur, nil
}

// UpdateReservation changes IP and hostname. MAC and subnet identify the reservation and cannot change.
func (s *Service) UpdateReservation(ctx context.Context, subnetID int64, hwIn string, u ReservationUpdate) (MutationResult, error) {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	hw, err := NormalizeMAC(hwIn)
	if err != nil {
		return MutationResult{}, err
	}
	cur, err := s.currentReservation(ctx, subnetID, hw, u.ExpectedIPAddress, &u.ExpectedHostname)
	if err != nil {
		return MutationResult{}, err
	}
	c, warnings, err := s.validateReservation(ctx, ReservationInput{SubnetID: subnetID, HWAddress: hw, IPAddress: u.IPAddress, Hostname: u.Hostname}, true)
	if err != nil {
		return MutationResult{}, err
	}
	if len(warnings) > 0 && !u.Confirm {
		return MutationResult{}, &ConfirmError{Warnings: warnings}
	}
	ctx = context.WithoutCancel(ctx)
	target := fmt.Sprintf("subnet %d / %s", subnetID, hw)
	old := *cur
	updated := *cur // keeps option-data and other fields
	updated.IPAddress, updated.Hostname = c.ip.String(), c.hostname
	if err := s.backup(ctx, target); err != nil {
		return MutationResult{}, err
	}
	err = s.replaceReservation(ctx, old, updated)
	s.logChange(ctx, "kea.reservation-update", target, map[string]any{"old": old, "new": updated}, err)
	if err != nil {
		return MutationResult{}, &StepError{Step: "update reservation", Err: err}
	}
	if err := s.configWrite(ctx, target, func() error { return s.replaceReservation(ctx, updated, old) }); err != nil {
		return MutationResult{}, err
	}
	v := viewOf(updated)
	res := MutationResult{Reservation: &v}
	link, err := s.st.GetDNSLink(ctx, subnetID, hw)
	if err != nil {
		res.DNSError = fmt.Sprintf("the reservation was updated, but its DNS link could not be read: %v", err)
		return res, nil
	}
	if link != nil {
		v.DNSName = link.DNSName
		// Only move the rewrite when this request changes the IP: a stale link from an earlier
		// "don't move" edit must not make a hostname-only edit move the DNS name.
		if u.UpdateDNS && cur.IPAddress != updated.IPAddress && link.IP != updated.IPAddress {
			if err := s.moveRewrite(ctx, link, updated.IPAddress); err != nil {
				res.DNSError = err.Error()
			}
		}
	}
	return res, nil
}

// moveRewrite points a linked name at newIP. If name->newIP already exists the old rewrite is
// deleted instead (AdGuard would accept an exact duplicate). The AdGuard enabled flag is kept.
func (s *Service) moveRewrite(ctx context.Context, link *store.DNSLink, newIP string) error {
	oldRW := adguard.Rewrite{Domain: link.DNSName, Answer: link.IP}
	newRW := adguard.Rewrite{Domain: link.DNSName, Answer: newIP}
	existing, err := s.dns.ListRewrites(ctx)
	if err != nil {
		return unavailable("AdGuard", err)
	}
	var cur *adguard.Rewrite
	dup := false
	for i := range existing {
		switch {
		case sameRewrite(existing[i], newRW):
			dup = true
		case sameRewrite(existing[i], oldRW) && cur == nil:
			cur = &existing[i]
		}
	}
	if cur != nil {
		oldRW = *cur
		newRW.Enabled = cur.Enabled
	}
	if dup {
		err = s.dns.DeleteRewrite(ctx, oldRW)
		s.logChange(ctx, "adguard.rewrite-delete", link.DNSName, map[string]any{"old": oldRW, "reason": "target rewrite already exists"}, err)
	} else {
		err = s.dns.UpdateRewrite(ctx, oldRW, newRW)
		s.logChange(ctx, "adguard.rewrite-update", link.DNSName, map[string]any{"old": oldRW, "new": newRW}, err)
	}
	if err != nil {
		return err
	}
	link.IP = newIP
	if err := s.st.UpsertDNSLink(ctx, *link); err != nil {
		return fmt.Errorf("the DNS name was moved, but saving its link failed: %v", err)
	}
	return nil
}

// DeleteReservation removes a reservation and, if asked, its linked DNS name.
func (s *Service) DeleteReservation(ctx context.Context, subnetID int64, hwIn string, d ReservationDelete) (MutationResult, error) {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	hw, err := NormalizeMAC(hwIn)
	if err != nil {
		return MutationResult{}, err
	}
	cur, err := s.currentReservation(ctx, subnetID, hw, d.ExpectedIPAddress, nil)
	if err != nil {
		return MutationResult{}, err
	}
	ctx = context.WithoutCancel(ctx)
	target := fmt.Sprintf("subnet %d / %s", subnetID, hw)
	if err := s.backup(ctx, target); err != nil {
		return MutationResult{}, err
	}
	err = s.kea.DeleteReservation(ctx, subnetID, hw)
	s.logChange(ctx, "kea.reservation-del", target, cur, err)
	if err != nil && !errors.Is(err, kea.ErrNotFound) {
		return MutationResult{}, &StepError{Step: "delete reservation", Err: err}
	}
	alreadyGone := errors.Is(err, kea.ErrNotFound)
	undo := func() error { return s.kea.AddReservation(ctx, *cur) }
	if alreadyGone {
		undo = func() error { return nil } // nothing was removed by us: do not resurrect it
	}
	if err := s.configWrite(ctx, target, undo); err != nil {
		return MutationResult{}, err
	}
	res := MutationResult{}
	link, err := s.st.GetDNSLink(ctx, subnetID, hw)
	if err != nil {
		res.DNSError = fmt.Sprintf("the reservation was deleted, but its DNS link could not be read: %v", err)
		return res, nil
	}
	if link == nil {
		return res, nil
	}
	if d.DeleteDNS {
		rw := adguard.Rewrite{Domain: link.DNSName, Answer: link.IP}
		err := s.dns.DeleteRewrite(ctx, rw)
		s.logChange(ctx, "adguard.rewrite-delete", link.DNSName, rw, err)
		if err != nil {
			res.DNSError = fmt.Sprintf("the reservation was deleted, but DNS name %s could not be deleted: %v. Delete it on the DNS page.", link.DNSName, err)
			return res, nil // keep the link so the name still shows as linked
		}
	}
	if err := s.st.DeleteDNSLink(ctx, subnetID, hw); err != nil {
		res.DNSError = fmt.Sprintf("the reservation was deleted, but removing its DNS link failed: %v", err)
	}
	return res, nil
}
