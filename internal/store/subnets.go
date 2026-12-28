package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Subnet struct {
	ID          int64     `json:"id"`
	CIDR        string    `json:"cidr"`
	Name        string    `json:"name"`
	KeaSubnetID *int64    `json:"keaSubnetId"`
	ScanEnabled bool      `json:"scanEnabled"`
	CreatedAt   time.Time `json:"createdAt"`
}

const subnetCols = "id, cidr, name, kea_subnet_id, scan_enabled, created_at"

func scanSubnet(r rowScanner) (Subnet, error) {
	var sub Subnet
	var kea sql.NullInt64
	var scan int
	var created int64
	if err := r.Scan(&sub.ID, &sub.CIDR, &sub.Name, &kea, &scan, &created); err != nil {
		return Subnet{}, err
	}
	if kea.Valid {
		v := kea.Int64
		sub.KeaSubnetID = &v
	}
	sub.ScanEnabled = scan != 0
	sub.CreatedAt = time.Unix(created, 0).UTC()
	return sub, nil
}

func (s *Store) CreateSubnet(ctx context.Context, sub Subnet) (Subnet, error) {
	sub.CreatedAt = time.Now().UTC().Truncate(time.Second)
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO subnets (cidr, name, kea_subnet_id, scan_enabled, created_at) VALUES (?, ?, ?, ?, ?)`,
		sub.CIDR, sub.Name, nullInt(sub.KeaSubnetID), boolInt(sub.ScanEnabled), sub.CreatedAt.Unix())
	if isUnique(err) {
		return Subnet{}, ErrDuplicate
	}
	if err != nil {
		return Subnet{}, err
	}
	sub.ID, err = res.LastInsertId()
	return sub, err
}

func (s *Store) GetSubnet(ctx context.Context, id int64) (Subnet, error) {
	sub, err := scanSubnet(s.db.QueryRowContext(ctx, "SELECT "+subnetCols+" FROM subnets WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Subnet{}, ErrNotFound
	}
	return sub, err
}

func (s *Store) ListSubnets(ctx context.Context) ([]Subnet, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+subnetCols+" FROM subnets ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	subs := []Subnet{}
	for rows.Next() {
		sub, err := scanSubnet(rows)
		if err != nil {
			return nil, err
		}
		subs = append(subs, sub)
	}
	return subs, rows.Err()
}

// UpdateSubnet changes name, Kea subnet ID and the scan flag. The CIDR never changes.
func (s *Store) UpdateSubnet(ctx context.Context, sub Subnet) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE subnets SET name = ?, kea_subnet_id = ?, scan_enabled = ? WHERE id = ?`,
		sub.Name, nullInt(sub.KeaSubnetID), boolInt(sub.ScanEnabled), sub.ID)
	return affected(res, err)
}

func (s *Store) DeleteSubnet(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM subnets WHERE id = ?`, id)
	return affected(res, err)
}
