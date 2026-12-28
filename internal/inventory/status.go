package inventory

import (
	"context"
	"sync"
)

type ComponentStatus struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

type Status struct {
	Kea     ComponentStatus `json:"kea"`
	AdGuard ComponentStatus `json:"adguard"`
	Scanner ComponentStatus `json:"scanner"`
}

// Status checks Kea and AdGuard in parallel and reports whether scanning is possible.
func (s *Service) Status(ctx context.Context) Status {
	var st Status
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if v, err := s.kea.Version(ctx); err != nil {
			st.Kea = ComponentStatus{Detail: err.Error()}
		} else {
			st.Kea = ComponentStatus{OK: true, Detail: "Kea " + v}
		}
	}()
	go func() {
		defer wg.Done()
		if v, err := s.dns.Status(ctx); err != nil {
			st.AdGuard = ComponentStatus{Detail: err.Error()}
		} else {
			st.AdGuard = ComponentStatus{OK: true, Detail: "AdGuard Home " + v}
		}
	}()
	wg.Wait()
	if s.sweeper != nil {
		st.Scanner = ComponentStatus{OK: true, Detail: "ready"}
	} else {
		st.Scanner = ComponentStatus{Detail: s.scannerErr}
	}
	return st
}
