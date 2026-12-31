package api

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"

	"ipam/internal/adguard"
	"ipam/internal/auth"
	"ipam/internal/inventory"
	"ipam/internal/store"
)

func pathParam(r *http.Request, name string) string {
	v := chi.URLParam(r, name)
	if u, err := url.PathUnescape(v); err == nil {
		return u
	}
	return v
}

func idParam(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	if err != nil {
		return 0, &inventory.ValidationError{Msg: "invalid " + name}
	}
	return id, nil
}

// respond writes v as JSON, or the error.
func respond(w http.ResponseWriter, v any, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	token, exp, err := s.auth.Login(r.Context(), in.Username, in.Password, ip)
	switch {
	case errors.Is(err, auth.ErrRateLimited):
		writeJSON(w, http.StatusTooManyRequests, errorBody{Error: err.Error()})
		return
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeJSON(w, http.StatusUnauthorized, errorBody{Error: err.Error()})
		return
	case err != nil:
		writeError(w, err)
		return
	}
	auth.SetCookie(w, token, exp)
	writeJSON(w, http.StatusOK, map[string]string{"user": s.auth.User()})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.CookieName); err == nil {
		s.auth.Logout(r.Context(), c.Value)
	}
	auth.ClearCookie(w)
	writeJSON(w, http.StatusOK, okResp)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"user": s.auth.User(), "dnsDomain": s.inv.Domain()})
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.inv.Status(r.Context()))
}

func (s *Server) listSubnets(w http.ResponseWriter, r *http.Request) {
	subs, err := s.inv.ListSubnets(r.Context())
	respond(w, subs, err)
}

func (s *Server) createSubnet(w http.ResponseWriter, r *http.Request) {
	var in inventory.SubnetInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	sub, err := s.inv.CreateSubnet(r.Context(), in)
	respond(w, sub, err)
}

func (s *Server) importSubnets(w http.ResponseWriter, r *http.Request) {
	subs, err := s.inv.ImportKeaSubnets(r.Context())
	respond(w, subs, err)
}

func (s *Server) updateSubnet(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var in inventory.SubnetInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	sub, err := s.inv.UpdateSubnet(r.Context(), id, in)
	respond(w, sub, err)
}

func (s *Server) deleteSubnet(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	respond(w, okResp, s.inv.DeleteSubnet(r.Context(), id))
}

func (s *Server) ipMap(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	m, err := s.inv.IPMap(r.Context(), id)
	respond(w, m, err)
}

func (s *Server) scan(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	run, err := s.inv.ScanSubnet(r.Context(), id, "manual")
	respond(w, run, err)
}

func (s *Server) keaSubnets(w http.ResponseWriter, r *http.Request) {
	subs, err := s.inv.KeaSubnets(r.Context())
	respond(w, subs, err)
}

func (s *Server) subnetSettings(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	res, err := s.inv.SubnetSettings(r.Context(), id)
	respond(w, res, err)
}

func (s *Server) updateSubnetSettings(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var in inventory.SubnetSettingsInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.inv.UpdateSubnetSettings(r.Context(), id, in)
	respond(w, res, err)
}

func (s *Server) setHostNote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Label string `json:"label"`
		Note  string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	respond(w, okResp, s.inv.SetHostNote(r.Context(), pathParam(r, "ip"), in.Label, in.Note))
}

func (s *Server) leases(w http.ResponseWriter, r *http.Request) {
	ls, err := s.inv.ListLeases(r.Context())
	respond(w, ls, err)
}

func (s *Server) listReservations(w http.ResponseWriter, r *http.Request) {
	list, err := s.inv.ListReservations(r.Context())
	respond(w, list, err)
}

func (s *Server) createReservation(w http.ResponseWriter, r *http.Request) {
	var in inventory.ReservationInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.inv.CreateReservation(r.Context(), in)
	respond(w, res, err)
}

func (s *Server) updateReservation(w http.ResponseWriter, r *http.Request) {
	subnetID, err := idParam(r, "subnetId")
	if err != nil {
		writeError(w, err)
		return
	}
	var in inventory.ReservationUpdate
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.inv.UpdateReservation(r.Context(), subnetID, pathParam(r, "mac"), in)
	respond(w, res, err)
}

func (s *Server) deleteReservation(w http.ResponseWriter, r *http.Request) {
	subnetID, err := idParam(r, "subnetId")
	if err != nil {
		writeError(w, err)
		return
	}
	var in inventory.ReservationDelete
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.inv.DeleteReservation(r.Context(), subnetID, pathParam(r, "mac"), in)
	respond(w, res, err)
}

func (s *Server) attachDNS(w http.ResponseWriter, r *http.Request) {
	subnetID, err := idParam(r, "subnetId")
	if err != nil {
		writeError(w, err)
		return
	}
	var in struct {
		DNSName string `json:"dnsName"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.inv.AttachDNS(r.Context(), subnetID, pathParam(r, "mac"), in.DNSName)
	respond(w, res, err)
}

func (s *Server) listDNS(w http.ResponseWriter, r *http.Request) {
	list, err := s.inv.ListDNS(r.Context())
	respond(w, list, err)
}

func (s *Server) createDNS(w http.ResponseWriter, r *http.Request) {
	var in inventory.RewriteInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	v, err := s.inv.CreateDNS(r.Context(), in)
	respond(w, v, err)
}

func (s *Server) updateDNS(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Old adguard.Rewrite        `json:"old"`
		New inventory.RewriteInput `json:"new"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	v, err := s.inv.UpdateDNS(r.Context(), in.Old, in.New)
	respond(w, v, err)
}

func (s *Server) deleteDNS(w http.ResponseWriter, r *http.Request) {
	var in adguard.Rewrite
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	respond(w, okResp, s.inv.DeleteDNS(r.Context(), in))
}

func (s *Server) syncDNSClient(w http.ResponseWriter, r *http.Request) {
	var in adguard.Rewrite
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.inv.SyncDNSClient(r.Context(), in)
	respond(w, res, err)
}

func (s *Server) forgetLink(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	respond(w, okResp, s.inv.ForgetDNSLink(r.Context(), id))
}

func (s *Server) changelog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	changes, total, err := s.inv.ListChanges(r.Context(), store.ChangeQuery{
		Limit: limit, Offset: offset,
		Search: q.Get("q"), Result: q.Get("result"),
		Sort: q.Get("sort"), Asc: q.Get("order") == "asc",
	})
	respond(w, map[string]any{"changes": changes, "total": total}, err)
}
