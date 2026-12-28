package store

import (
	"context"
	"encoding/json"
	"time"
)

type Change struct {
	ID      int64           `json:"id"`
	Time    time.Time       `json:"time"`
	Action  string          `json:"action"`
	Target  string          `json:"target"`
	Details json.RawMessage `json:"details"`
	Result  string          `json:"result"` // "ok" or "error"
	Message string          `json:"message"`
}

func (s *Store) AddChange(ctx context.Context, c Change) error {
	if c.Time.IsZero() {
		c.Time = time.Now()
	}
	if len(c.Details) == 0 {
		c.Details = json.RawMessage("{}")
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO change_log (time, action, target, details, result, message) VALUES (?, ?, ?, ?, ?, ?)`,
		c.Time.Unix(), c.Action, c.Target, string(c.Details), c.Result, c.Message)
	return err
}

// ListChanges returns one page of the change log, newest first, and the total number of entries.
func (s *Store) ListChanges(ctx context.Context, limit, offset int) ([]Change, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM change_log`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, time, action, target, details, result, message FROM change_log ORDER BY id DESC LIMIT ? OFFSET ?`,
		limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	changes := []Change{}
	for rows.Next() {
		var c Change
		var ts int64
		var details string
		if err := rows.Scan(&c.ID, &ts, &c.Action, &c.Target, &details, &c.Result, &c.Message); err != nil {
			return nil, 0, err
		}
		c.Time = time.Unix(ts, 0).UTC()
		c.Details = json.RawMessage(details)
		changes = append(changes, c)
	}
	return changes, total, rows.Err()
}
