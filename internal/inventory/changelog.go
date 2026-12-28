package inventory

import (
	"context"
	"encoding/json"
	"log/slog"

	"ipam/internal/store"
)

// logChange records one step sent to Kea or AdGuard. It never fails the caller.
func (s *Service) logChange(ctx context.Context, action, target string, details any, err error) {
	c := store.Change{Time: s.now(), Action: action, Target: target, Result: "ok"}
	if details != nil {
		if b, mErr := json.Marshal(details); mErr == nil {
			c.Details = b
		}
	}
	if err != nil {
		c.Result = "error"
		c.Message = err.Error()
	}
	if lerr := s.st.AddChange(context.WithoutCancel(ctx), c); lerr != nil {
		slog.Error("writing change log", "err", lerr)
	}
}

func (s *Service) ListChanges(ctx context.Context, limit, offset int) ([]store.Change, int, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	return s.st.ListChanges(ctx, limit, offset)
}
