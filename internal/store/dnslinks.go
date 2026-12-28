package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// DNSLink records that a Kea reservation (subnet + MAC) owns an AdGuard rewrite (name → IP).
type DNSLink struct {
	ID          int64     `json:"id"`
	KeaSubnetID int64     `json:"keaSubnetId"`
	HWAddress   string    `json:"hwAddress"`
	IP          string    `json:"ip"`
	DNSName     string    `json:"dnsName"`
	CreatedAt   time.Time `json:"createdAt"`
}

const dnsLinkCols = "id, kea_subnet_id, hw_address, ip, dns_name, created_at"

func scanDNSLink(r rowScanner) (DNSLink, error) {
	var l DNSLink
	var created int64
	if err := r.Scan(&l.ID, &l.KeaSubnetID, &l.HWAddress, &l.IP, &l.DNSName, &created); err != nil {
		return DNSLink{}, err
	}
	l.CreatedAt = time.Unix(created, 0).UTC()
	return l, nil
}

func (s *Store) ListDNSLinks(ctx context.Context) ([]DNSLink, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+dnsLinkCols+" FROM dns_links ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	links := []DNSLink{}
	for rows.Next() {
		l, err := scanDNSLink(rows)
		if err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}

// GetDNSLink returns the link of a reservation, or nil if it has none.
func (s *Store) GetDNSLink(ctx context.Context, keaSubnetID int64, hw string) (*DNSLink, error) {
	l, err := scanDNSLink(s.db.QueryRowContext(ctx,
		"SELECT "+dnsLinkCols+" FROM dns_links WHERE kea_subnet_id = ? AND hw_address = ?", keaSubnetID, hw))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

func (s *Store) UpsertDNSLink(ctx context.Context, l DNSLink) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO dns_links (kea_subnet_id, hw_address, ip, dns_name, created_at) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(kea_subnet_id, hw_address) DO UPDATE SET ip = excluded.ip, dns_name = excluded.dns_name`,
		l.KeaSubnetID, l.HWAddress, l.IP, l.DNSName, time.Now().Unix())
	return err
}

func (s *Store) DeleteDNSLink(ctx context.Context, keaSubnetID int64, hw string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM dns_links WHERE kea_subnet_id = ? AND hw_address = ?`, keaSubnetID, hw)
	return err
}

func (s *Store) DeleteDNSLinkByID(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM dns_links WHERE id = ?`, id)
	return affected(res, err)
}
