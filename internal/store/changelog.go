package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// likeEscaper escapes LIKE wildcards so a search matches them literally (with ESCAPE '\').
var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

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

// ChangeQuery selects one page of the change log.
type ChangeQuery struct {
	Limit, Offset int
	Search        string // matched against action, target, message and details, case ignored
	Result        string // "", "ok" or "error"
	Sort          string // a key of changeSortColumns; "" sorts by time
	Asc           bool
}

// changeSortColumns maps the sort keys the API accepts to SQL. Never put user input in ORDER BY directly.
var changeSortColumns = map[string]string{
	"":       "time",
	"time":   "time",
	"action": "action COLLATE NOCASE",
	"target": "target COLLATE NOCASE",
	"result": "result",
}

// ValidChangeSort reports whether key is a sort key ListChanges accepts.
func ValidChangeSort(key string) bool {
	_, ok := changeSortColumns[key]
	return ok
}

// ListChanges returns one page of the change log and the number of entries that match q.
// Without a sort key it lists newest first.
func (s *Store) ListChanges(ctx context.Context, q ChangeQuery) ([]Change, int, error) {
	col, ok := changeSortColumns[q.Sort]
	if !ok {
		col = "time"
	}
	dir := "DESC"
	if q.Asc {
		dir = "ASC"
	}
	var where []string
	var args []any
	if q.Search != "" {
		like := "%" + likeEscaper.Replace(strings.ToLower(q.Search)) + "%"
		where = append(where, `(LOWER(action) LIKE ? ESCAPE '\' OR LOWER(target) LIKE ? ESCAPE '\' OR LOWER(message) LIKE ? ESCAPE '\' OR LOWER(details) LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like, like)
	}
	if q.Result != "" {
		where = append(where, "result = ?")
		args = append(args, q.Result)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM change_log`+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, time, action, target, details, result, message FROM change_log`+cond+
			` ORDER BY `+col+` `+dir+`, id `+dir+` LIMIT ? OFFSET ?`,
		append(args, q.Limit, q.Offset)...)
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
