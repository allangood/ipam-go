package store

import (
	"context"
	"fmt"
)

// migrations are applied in order; PRAGMA user_version records how many ran. Never edit a released entry: append a new one.
var migrations = []string{
	`CREATE TABLE subnets (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		cidr TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL DEFAULT '',
		kea_subnet_id INTEGER,
		scan_enabled INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE hosts (
		ip TEXT PRIMARY KEY,
		subnet_id INTEGER NOT NULL REFERENCES subnets(id) ON DELETE CASCADE,
		first_seen INTEGER,
		last_seen INTEGER,
		last_rtt_ms REAL,
		alive INTEGER NOT NULL DEFAULT 0,
		label TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX hosts_subnet ON hosts(subnet_id);
	CREATE TABLE scan_runs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		subnet_id INTEGER NOT NULL REFERENCES subnets(id) ON DELETE CASCADE,
		started_at INTEGER NOT NULL,
		finished_at INTEGER,
		alive_count INTEGER NOT NULL DEFAULT 0,
		trigger_type TEXT NOT NULL,
		error TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX scan_runs_subnet ON scan_runs(subnet_id, id);
	CREATE TABLE dns_links (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		kea_subnet_id INTEGER NOT NULL,
		hw_address TEXT NOT NULL,
		ip TEXT NOT NULL,
		dns_name TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		UNIQUE (kea_subnet_id, hw_address)
	);
	CREATE TABLE change_log (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		time INTEGER NOT NULL,
		action TEXT NOT NULL,
		target TEXT NOT NULL,
		details TEXT NOT NULL DEFAULT '{}',
		result TEXT NOT NULL,
		message TEXT NOT NULL DEFAULT ''
	);
	CREATE TABLE sessions (
		token_hash TEXT PRIMARY KEY,
		expires_at INTEGER NOT NULL
	);`,
}

func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
