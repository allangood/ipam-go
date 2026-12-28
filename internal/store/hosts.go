package store

import (
	"context"
	"database/sql"
	"time"
)

type Host struct {
	IP        string     `json:"ip"`
	SubnetID  int64      `json:"subnetId"`
	FirstSeen *time.Time `json:"firstSeen"`
	LastSeen  *time.Time `json:"lastSeen"`
	LastRTTMs *float64   `json:"lastRttMs"`
	Alive     bool       `json:"alive"`
	Label     string     `json:"label"`
	Note      string     `json:"note"`
}

func (s *Store) ListHosts(ctx context.Context, subnetID int64) ([]Host, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT ip, subnet_id, first_seen, last_seen, last_rtt_ms, alive, label, note FROM hosts WHERE subnet_id = ?`, subnetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hosts := []Host{}
	for rows.Next() {
		var h Host
		var first, last sql.NullInt64
		var rtt sql.NullFloat64
		var alive int
		if err := rows.Scan(&h.IP, &h.SubnetID, &first, &last, &rtt, &alive, &h.Label, &h.Note); err != nil {
			return nil, err
		}
		h.FirstSeen, h.LastSeen, h.Alive = timePtr(first), timePtr(last), alive != 0
		if rtt.Valid {
			v := rtt.Float64
			h.LastRTTMs = &v
		}
		hosts = append(hosts, h)
	}
	return hosts, rows.Err()
}

// RecordScan stores one finished scan: IPs in alive (ip → round trip in ms) are marked alive, every other host of the subnet is marked not alive.
func (s *Store) RecordScan(ctx context.Context, subnetID int64, at time.Time, alive map[string]float64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE hosts SET alive = 0 WHERE subnet_id = ?`, subnetID); err != nil {
		return err
	}
	for ip, rtt := range alive {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO hosts (ip, subnet_id, first_seen, last_seen, last_rtt_ms, alive) VALUES (?, ?, ?, ?, ?, 1)
			 ON CONFLICT(ip) DO UPDATE SET
			   subnet_id = excluded.subnet_id,
			   first_seen = COALESCE(hosts.first_seen, excluded.first_seen),
			   last_seen = excluded.last_seen,
			   last_rtt_ms = excluded.last_rtt_ms,
			   alive = 1`,
			ip, subnetID, at.Unix(), at.Unix(), rtt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetHostNote sets the label and note of an IP, creating the row if needed. Scan data is untouched.
func (s *Store) SetHostNote(ctx context.Context, ip string, subnetID int64, label, note string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO hosts (ip, subnet_id, label, note) VALUES (?, ?, ?, ?)
		 ON CONFLICT(ip) DO UPDATE SET label = excluded.label, note = excluded.note`,
		ip, subnetID, label, note)
	return err
}
