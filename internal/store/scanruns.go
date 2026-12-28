package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type ScanRun struct {
	ID         int64      `json:"id"`
	SubnetID   int64      `json:"subnetId"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	AliveCount int        `json:"aliveCount"`
	Trigger    string     `json:"trigger"`
	Error      string     `json:"error"`
}

const scanRunCols = "id, subnet_id, started_at, finished_at, alive_count, trigger_type, error"

func scanScanRun(r rowScanner) (ScanRun, error) {
	var run ScanRun
	var started int64
	var finished sql.NullInt64
	if err := r.Scan(&run.ID, &run.SubnetID, &started, &finished, &run.AliveCount, &run.Trigger, &run.Error); err != nil {
		return ScanRun{}, err
	}
	run.StartedAt = time.Unix(started, 0).UTC()
	run.FinishedAt = timePtr(finished)
	return run, nil
}

func (s *Store) StartScanRun(ctx context.Context, subnetID int64, trigger string, at time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO scan_runs (subnet_id, started_at, trigger_type) VALUES (?, ?, ?)`, subnetID, at.Unix(), trigger)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) FinishScanRun(ctx context.Context, id int64, at time.Time, aliveCount int, errMsg string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE scan_runs SET finished_at = ?, alive_count = ?, error = ? WHERE id = ?`, at.Unix(), aliveCount, errMsg, id)
	return affected(res, err)
}

func (s *Store) GetScanRun(ctx context.Context, id int64) (ScanRun, error) {
	run, err := scanScanRun(s.db.QueryRowContext(ctx, "SELECT "+scanRunCols+" FROM scan_runs WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return ScanRun{}, ErrNotFound
	}
	return run, err
}

// LastScanRun returns the newest run of a subnet, or nil if it was never scanned.
func (s *Store) LastScanRun(ctx context.Context, subnetID int64) (*ScanRun, error) {
	run, err := scanScanRun(s.db.QueryRowContext(ctx,
		"SELECT "+scanRunCols+" FROM scan_runs WHERE subnet_id = ? ORDER BY id DESC LIMIT 1", subnetID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &run, nil
}
