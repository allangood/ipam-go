// Package inventory holds the app's business logic: it merges scan, Kea and
// AdGuard data and runs multi-step changes with rollback.
package inventory

import (
	"context"
	"encoding/json"
	"net/netip"
	"sync"
	"time"

	"ipam/internal/adguard"
	"ipam/internal/kea"
	"ipam/internal/scanner"
	"ipam/internal/store"
)

type Kea interface {
	Leases(ctx context.Context) ([]kea.Lease, error)
	Reservations(ctx context.Context, subnetID int64) ([]kea.Reservation, error)
	GetReservation(ctx context.Context, subnetID int64, hw string) (*kea.Reservation, error)
	AddReservation(ctx context.Context, r kea.Reservation) error
	UpdateReservation(ctx context.Context, r kea.Reservation) error
	DeleteReservation(ctx context.Context, subnetID int64, hw string) error
	ConfigGet(ctx context.Context) (json.RawMessage, error)
	ConfigWrite(ctx context.Context) error
	SubnetUpdate(ctx context.Context, subnet json.RawMessage) error
	Subnets(ctx context.Context) ([]kea.Subnet, error)
	Version(ctx context.Context) (string, error)
}

type DNS interface {
	Status(ctx context.Context) (string, error)
	ListRewrites(ctx context.Context) ([]adguard.Rewrite, error)
	AddRewrite(ctx context.Context, r adguard.Rewrite) error
	DeleteRewrite(ctx context.Context, r adguard.Rewrite) error
	UpdateRewrite(ctx context.Context, old, new adguard.Rewrite) error
	ListClients(ctx context.Context) ([]adguard.PersistentClient, error)
	AddClient(ctx context.Context, c adguard.PersistentClient) error
	UpdateClient(ctx context.Context, oldName string, c adguard.PersistentClient) error
}

type Sweeper interface {
	Sweep(ctx context.Context, p netip.Prefix) ([]scanner.Result, error)
}

type Options struct {
	Store        *store.Store
	Kea          Kea
	DNS          DNS
	Sweeper      Sweeper // nil when pings cannot be sent
	ScannerError string  // why Sweeper is nil
	Domain       string  // DNS suffix for suggested names, e.g. "lan"
	BackupDir    string
	BackupKeep   int
	Now          func() time.Time
}

type Service struct {
	st         *store.Store
	kea        Kea
	dns        DNS
	sweeper    Sweeper
	scannerErr string
	domain     string
	backupDir  string
	backupKeep int
	now        func() time.Time

	keaMu  sync.Mutex // serializes Kea write sequences: each ends with config-write of the whole config
	scanMu sync.Mutex
	scans  map[int64]*scanCall // running scans by subnet ID
}

// scanCall lets concurrent requests for the same subnet share one running scan.
type scanCall struct {
	done    chan struct{}
	waiters int // callers that joined this scan; guarded by Service.scanMu
	run     store.ScanRun
	err     error
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.BackupKeep < 1 {
		o.BackupKeep = 20
	}
	return &Service{
		st: o.Store, kea: o.Kea, dns: o.DNS, sweeper: o.Sweeper, scannerErr: o.ScannerError,
		domain: o.Domain, backupDir: o.BackupDir, backupKeep: o.BackupKeep, now: o.Now,
		scans: map[int64]*scanCall{},
	}
}

func (s *Service) Domain() string { return s.domain }
