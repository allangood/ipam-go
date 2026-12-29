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
// otherwise a client with the same name gets the IP; otherwise a new client that follows the global settings is created.
// Every other field of an existing client is kept.
func (s *Service) SyncDNSClient(ctx context.Context, r adguard.Rewrite) (ClientSyncResult, error) {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	_, current, err := s.findRewrite(ctx, r)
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
		upd.IDs = append(slices.Clone(old.IDs), ip.String())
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
