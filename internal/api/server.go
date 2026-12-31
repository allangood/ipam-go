// Package api exposes the inventory over a JSON HTTP API and serves the frontend.
package api

import (
	"io/fs"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"ipam/internal/auth"
	"ipam/internal/inventory"
)

type Server struct {
	inv  *inventory.Service
	auth *auth.Auth
}

func New(inv *inventory.Service, a *auth.Auth, static fs.FS) http.Handler {
	s := &Server{inv: inv, auth: a}
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Route("/api", func(r chi.Router) {
		r.Use(jsonOnly)
		r.Post("/login", s.login)
		r.Post("/logout", s.logout)
		r.Group(func(r chi.Router) {
			r.Use(a.Middleware)
			r.Get("/me", s.me)
			r.Get("/status", s.status)
			r.Get("/subnets", s.listSubnets)
			r.Post("/subnets", s.createSubnet)
			r.Post("/subnets/import-kea", s.importSubnets)
			r.Put("/subnets/{id}", s.updateSubnet)
			r.Delete("/subnets/{id}", s.deleteSubnet)
			r.Get("/subnets/{id}/ipmap", s.ipMap)
			r.Post("/subnets/{id}/scan", s.scan)
			r.Get("/kea/subnets", s.keaSubnets)
			r.Get("/kea/subnets/{id}/settings", s.subnetSettings)
			r.Put("/kea/subnets/{id}/settings", s.updateSubnetSettings)
			r.Put("/hosts/{ip}", s.setHostNote)
			r.Get("/leases", s.leases)
			r.Get("/reservations", s.listReservations)
			r.Post("/reservations", s.createReservation)
			r.Put("/reservations/{subnetId}/{mac}", s.updateReservation)
			r.Delete("/reservations/{subnetId}/{mac}", s.deleteReservation)
			r.Post("/reservations/{subnetId}/{mac}/dns", s.attachDNS)
			r.Get("/dns", s.listDNS)
			r.Post("/dns", s.createDNS)
			r.Put("/dns", s.updateDNS)
			r.Delete("/dns", s.deleteDNS)
			r.Post("/dns/client", s.syncDNSClient)
			r.Delete("/dns/links/{id}", s.forgetLink)
			r.Get("/changelog", s.changelog)
		})
		r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusMethodNotAllowed, errorBody{Error: "method not allowed"})
		})
		r.NotFound(func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusNotFound, errorBody{Error: "no such API endpoint"})
		})
	})
	r.Handle("/*", spaHandler(static))
	return r
}

// jsonOnly rejects writes that aren't JSON. Together with the SameSite=Strict cookie this blocks cross-site form posts.
func jsonOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
				writeJSON(w, http.StatusUnsupportedMediaType, errorBody{Error: "requests must be JSON (Content-Type: application/json)"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
