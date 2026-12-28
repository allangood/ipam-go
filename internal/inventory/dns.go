package inventory

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"ipam/internal/adguard"
	"ipam/internal/store"
)

type RewriteView struct {
	Domain  string         `json:"domain"`
	Answer  string         `json:"answer"`
	Enabled *bool          `json:"enabled,omitempty"`
	Link    *store.DNSLink `json:"link,omitempty"`
}

type DNSList struct {
	Rewrites    []RewriteView   `json:"rewrites"`
	BrokenLinks []store.DNSLink `json:"brokenLinks"` // links whose rewrite no longer exists in AdGuard
}

type RewriteInput struct {
	Domain  string `json:"domain"`
	Answer  string `json:"answer"`
	Confirm bool   `json:"confirm"`
}

func sameRewrite(a, b adguard.Rewrite) bool {
	return rewriteKey(a.Domain, a.Answer) == rewriteKey(b.Domain, b.Answer)
}

func (s *Service) ListDNS(ctx context.Context) (DNSList, error) {
	rws, err := s.dns.ListRewrites(ctx)
	if err != nil {
		return DNSList{}, unavailable("AdGuard", err)
	}
	links, err := s.st.ListDNSLinks(ctx)
	if err != nil {
		return DNSList{}, err
	}
	byKey := make(map[string]store.DNSLink, len(links))
	for _, l := range links {
		byKey[rewriteKey(l.DNSName, l.IP)] = l
	}
	used := map[int64]bool{}
	out := DNSList{Rewrites: make([]RewriteView, 0, len(rws)), BrokenLinks: []store.DNSLink{}}
	for _, rw := range rws {
		v := RewriteView{Domain: rw.Domain, Answer: rw.Answer, Enabled: rw.Enabled}
		if l, ok := byKey[rewriteKey(rw.Domain, rw.Answer)]; ok {
			v.Link = &l
			used[l.ID] = true
		}
		out.Rewrites = append(out.Rewrites, v)
	}
	for _, l := range links {
		if !used[l.ID] {
			out.BrokenLinks = append(out.BrokenLinks, l)
		}
	}
	slices.SortFunc(out.Rewrites, func(a, b RewriteView) int {
		if c := strings.Compare(a.Domain, b.Domain); c != 0 {
			return c
		}
		return compareIP(a.Answer, b.Answer)
	})
	return out, nil
}

// checkRewrite validates input against the existing rewrites. skip is the rewrite being edited.
func (s *Service) checkRewrite(ctx context.Context, in RewriteInput, existing []adguard.Rewrite, skip *adguard.Rewrite) (adguard.Rewrite, []string, error) {
	domain := strings.ToLower(strings.TrimSpace(in.Domain))
	if err := ValidateDNSName(domain); err != nil {
		return adguard.Rewrite{}, nil, err
	}
	answer := strings.TrimSpace(in.Answer)
	if answer == "" || strings.ContainsAny(answer, " \t") {
		return adguard.Rewrite{}, nil, invalid("the answer must be an IP address or a host name, without spaces")
	}
	var warnings []string
	for _, e := range existing {
		if skip != nil && sameRewrite(e, *skip) {
			continue
		}
		if sameRewrite(e, adguard.Rewrite{Domain: domain, Answer: answer}) {
			return adguard.Rewrite{}, nil, invalid("%s → %s already exists", domain, answer)
		}
		if strings.EqualFold(e.Domain, domain) {
			warnings = append(warnings, fmt.Sprintf("%s already points to %s; AdGuard will return both answers.", domain, e.Answer))
		}
	}
	if ip, err := netip.ParseAddr(answer); err == nil && ip.Is4() {
		subs, err := s.st.ListSubnets(ctx)
		if err != nil {
			return adguard.Rewrite{}, nil, err
		}
		inside := false
		for _, sub := range subs {
			if p, err := netip.ParsePrefix(sub.CIDR); err == nil && p.Contains(ip) {
				inside = true
				break
			}
		}
		if !inside {
			warnings = append(warnings, fmt.Sprintf("%s is not inside any subnet known to this app.", ip))
		}
	}
	return adguard.Rewrite{Domain: domain, Answer: answer}, warnings, nil
}

func (s *Service) findRewrite(ctx context.Context, want adguard.Rewrite) ([]adguard.Rewrite, *adguard.Rewrite, error) {
	existing, err := s.dns.ListRewrites(ctx)
	if err != nil {
		return nil, nil, unavailable("AdGuard", err)
	}
	for i := range existing {
		if sameRewrite(existing[i], want) {
			return existing, &existing[i], nil
		}
	}
	return existing, nil, nil
}

func (s *Service) linkFor(ctx context.Context, rw adguard.Rewrite) (*store.DNSLink, error) {
	links, err := s.st.ListDNSLinks(ctx)
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		if rewriteKey(l.DNSName, l.IP) == rewriteKey(rw.Domain, rw.Answer) {
			return &l, nil
		}
	}
	return nil, nil
}

func (s *Service) CreateDNS(ctx context.Context, in RewriteInput) (RewriteView, error) {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	existing, err := s.dns.ListRewrites(ctx)
	if err != nil {
		return RewriteView{}, unavailable("AdGuard", err)
	}
	rw, warnings, err := s.checkRewrite(ctx, in, existing, nil)
	if err != nil {
		return RewriteView{}, err
	}
	if len(warnings) > 0 && !in.Confirm {
		return RewriteView{}, &ConfirmError{Warnings: warnings}
	}
	ctx = context.WithoutCancel(ctx) // finish even if the client disconnects
	err = s.dns.AddRewrite(ctx, rw)
	s.logChange(ctx, "adguard.rewrite-add", rw.Domain, rw, err)
	if err != nil {
		return RewriteView{}, &StepError{Step: "add DNS rewrite", Err: err}
	}
	return RewriteView{Domain: rw.Domain, Answer: rw.Answer}, nil
}

// UpdateDNS replaces old with the new domain/answer, keeps AdGuard's enabled flag, and moves a linked reservation's link along.
func (s *Service) UpdateDNS(ctx context.Context, old adguard.Rewrite, in RewriteInput) (RewriteView, error) {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	existing, current, err := s.findRewrite(ctx, old)
	if err != nil {
		return RewriteView{}, err
	}
	if current == nil {
		return RewriteView{}, ErrNotFound
	}
	rw, warnings, err := s.checkRewrite(ctx, in, existing, current)
	if err != nil {
		return RewriteView{}, err
	}
	if len(warnings) > 0 && !in.Confirm {
		return RewriteView{}, &ConfirmError{Warnings: warnings}
	}
	rw.Enabled = current.Enabled
	link, err := s.linkFor(ctx, *current)
	if err != nil {
		return RewriteView{}, err
	}
	ctx = context.WithoutCancel(ctx)
	err = s.dns.UpdateRewrite(ctx, *current, rw)
	s.logChange(ctx, "adguard.rewrite-update", current.Domain, map[string]any{"old": current, "new": rw}, err)
	if err != nil {
		return RewriteView{}, &StepError{Step: "update DNS rewrite", Err: err}
	}
	v := RewriteView{Domain: rw.Domain, Answer: rw.Answer, Enabled: rw.Enabled}
	if link != nil {
		link.DNSName, link.IP = rw.Domain, rw.Answer
		if err := s.st.UpsertDNSLink(ctx, *link); err != nil {
			return v, &StepError{Step: "save DNS link", Err: fmt.Errorf("the DNS rewrite was changed in AdGuard, but saving its link failed: %w", err)}
		}
		v.Link = link
	}
	return v, nil
}

func (s *Service) DeleteDNS(ctx context.Context, r adguard.Rewrite) error {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	_, current, err := s.findRewrite(ctx, r)
	if err != nil {
		return err
	}
	if current == nil {
		return ErrNotFound
	}
	link, err := s.linkFor(ctx, *current)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	err = s.dns.DeleteRewrite(ctx, *current)
	s.logChange(ctx, "adguard.rewrite-delete", current.Domain, current, err)
	if err != nil {
		return &StepError{Step: "delete DNS rewrite", Err: err}
	}
	if link != nil {
		if err := s.st.DeleteDNSLinkByID(ctx, link.ID); err != nil {
			return &StepError{Step: "remove DNS link", Err: fmt.Errorf("the DNS rewrite was deleted in AdGuard, but removing its link failed: %w", err)}
		}
	}
	return nil
}

// ForgetDNSLink drops a link without touching AdGuard (the "forget" action for broken links).
func (s *Service) ForgetDNSLink(ctx context.Context, id int64) error {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	ctx = context.WithoutCancel(ctx)
	if err := s.st.DeleteDNSLinkByID(ctx, id); errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	} else {
		return err
	}
}
