package inventory

import (
	"context"
	"net/netip"
	"slices"
	"strings"

	"ipam/internal/adguard"
)

// ClientSyncResult says what SyncDNSClient did: "created", "updated" or "unchanged".
type ClientSyncResult struct {
	Action string `json:"action"`
	Name   string `json:"name"`
}

// clientName drops the configured DNS domain: nas.lan becomes nas. Other names are kept whole.
func (s *Service) clientName(domain string) string {
	d := strings.ToLower(domain)
	if s.domain != "" {
		if n, ok := strings.CutSuffix(d, "."+strings.ToLower(s.domain)); ok && n != "" {
			return n
		}
	}
	return d
}

func hasIP(c adguard.PersistentClient, ip netip.Addr) bool {
	return slices.ContainsFunc(c.IDs, func(id string) bool {
		a, err := netip.ParseAddr(id)
		return err == nil && a == ip
	})
}

// SyncDNSClient creates or updates the AdGuard client for a rewrite. A client that has the IP is renamed;
// otherwise the IP replaces the stale IPs of a client with the same name; otherwise a new client that follows
// the global settings is created. Every other field of an existing client is kept.
func (s *Service) SyncDNSClient(ctx context.Context, r adguard.Rewrite) (ClientSyncResult, error) {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	rewrites, current, err := s.findRewrite(ctx, r)
	if err != nil {
		return ClientSyncResult{}, err
	}
	if current == nil {
		return ClientSyncResult{}, ErrNotFound
	}
	if strings.HasPrefix(current.Domain, "*") {
		return ClientSyncResult{}, invalid("%s is a wildcard name; only single host names can become AdGuard clients", current.Domain)
	}
	ip, err := netip.ParseAddr(current.Answer)
	if err != nil {
		return ClientSyncResult{}, invalid("%s points to %s, not an IP address; only rewrites to an IP can become AdGuard clients", current.Domain, current.Answer)
	}
	ip = ip.Unmap()
	name := s.clientName(current.Domain)

	clients, err := s.dns.ListClients(ctx)
	if err != nil {
		return ClientSyncResult{}, unavailable("AdGuard", err)
	}
	byIP, byName := -1, -1
	for i, c := range clients {
		if byIP < 0 && hasIP(c, ip) {
			byIP = i
		}
		if byName < 0 && strings.EqualFold(c.Name, name) {
			byName = i
		}
	}

	res := ClientSyncResult{Name: name}
	ctx = context.WithoutCancel(ctx) // finish even if the client disconnects
	switch {
	case byIP >= 0:
		old := clients[byIP]
		if strings.EqualFold(old.Name, name) {
			res.Action = "unchanged"
			res.Name = old.Name
			return res, nil
		}
		if byName >= 0 {
			return ClientSyncResult{}, invalid("AdGuard client %q has %s, but client %q already uses that name; rename or remove one of them in AdGuard first", old.Name, ip, clients[byName].Name)
		}
		upd := old
		upd.Name = name
		return s.updateClient(ctx, old, upd, res)
	case byName >= 0:
		old := clients[byName]
		upd := old
		upd.IDs = replaceStaleIPs(old.IDs, ip, keepIPs(rewrites, current.Domain))
		res.Name = old.Name
		return s.updateClient(ctx, old, upd, res)
	default:
		c := adguard.NewPersistentClient(name, ip.String())
		err := s.dns.AddClient(ctx, c)
		s.logChange(ctx, "adguard.client-add", name, map[string]any{"name": name, "ids": c.IDs}, err)
		if err != nil {
			return ClientSyncResult{}, &StepError{Step: "add AdGuard client", Err: err}
		}
		res.Action = "created"
		return res, nil
	}
}

func (s *Service) updateClient(ctx context.Context, old, upd adguard.PersistentClient, res ClientSyncResult) (ClientSyncResult, error) {
	err := s.dns.UpdateClient(ctx, old.Name, upd)
	s.logChange(ctx, "adguard.client-update", old.Name, map[string]any{
		"old": map[string]any{"name": old.Name, "ids": old.IDs},
		"new": map[string]any{"name": upd.Name, "ids": upd.IDs},
	}, err)
	if err != nil {
		return ClientSyncResult{}, &StepError{Step: "update AdGuard client", Err: err}
	}
	res.Action = "updated"
	return res, nil
}

// keepIPs returns the IPs that rewrites for domain point to. They belong to the same host and stay on its client.
func keepIPs(rewrites []adguard.Rewrite, domain string) map[netip.Addr]bool {
	keep := map[netip.Addr]bool{}
	for _, rw := range rewrites {
		if a, err := netip.ParseAddr(rw.Answer); err == nil && strings.EqualFold(rw.Domain, domain) {
			keep[a.Unmap()] = true
		}
	}
	return keep
}

// replaceStaleIPs puts ip in place of the IPs of the same family that are not in keep.
// Other identifiers (MACs, CIDRs, ClientIDs, IPs of the other family) stay where they are.
func replaceStaleIPs(ids []string, ip netip.Addr, keep map[netip.Addr]bool) []string {
	out := make([]string, 0, len(ids)+1)
	placed := false
	for _, id := range ids {
		a, err := netip.ParseAddr(id)
		if err != nil || a.Unmap().Is4() != ip.Is4() || keep[a.Unmap()] && a.Unmap() != ip {
			out = append(out, id)
			continue
		}
		if !placed { // the first stale IP's slot gets the new IP
			out = append(out, ip.String())
			placed = true
		}
	}
	if !placed {
		out = append(out, ip.String())
	}
	return out
}
