package inventory

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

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

// ListChanges returns one page of the change log. Search, result and sort come from the user.
func (s *Service) ListChanges(ctx context.Context, q store.ChangeQuery) ([]store.Change, int, error) {
	if q.Limit < 1 || q.Limit > 200 {
		q.Limit = 50
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	q.Search = strings.TrimSpace(q.Search)
	if q.Result != "" && q.Result != "ok" && q.Result != "error" {
		return nil, 0, invalid("result must be ok or error")
	}
	if !store.ValidChangeSort(q.Sort) {
		return nil, 0, invalid("sort must be time, action, target or result")
	}
	return s.st.ListChanges(ctx, q)
}
