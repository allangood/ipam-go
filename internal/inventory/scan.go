package inventory

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"time"

	"ipam/internal/scanner"
	"ipam/internal/store"
)

// ScanSubnet pings a subnet and records the result. A second call while a scan of
// the same subnet is running waits for it and returns the same run.
func (s *Service) ScanSubnet(ctx context.Context, subnetID int64, trigger string) (store.ScanRun, error) {
	sub, err := s.st.GetSubnet(ctx, subnetID)
	if errors.Is(err, store.ErrNotFound) {
		return store.ScanRun{}, ErrNotFound
	}
	if err != nil {
		return store.ScanRun{}, err
	}
	if s.sweeper == nil {
		return store.ScanRun{}, &UnavailableError{Msg: "scanning is unavailable: " + s.scannerErr}
	}
	prefix, err := netip.ParsePrefix(sub.CIDR)
	if err != nil {
		return store.ScanRun{}, err
	}
	if prefix.Bits() < scanner.MinPrefixBits {
		return store.ScanRun{}, invalid("%s: %v", sub.CIDR, scanner.ErrTooLarge)
	}

	s.scanMu.Lock()
	if c, running := s.scans[subnetID]; running {
		s.scanMu.Unlock()
		select {
		case <-c.done:
			return c.run, c.err
		case <-ctx.Done():
			return store.ScanRun{}, ctx.Err()
		}
	}
	c := &scanCall{done: make(chan struct{})}
	s.scans[subnetID] = c
	s.scanMu.Unlock()

	c.run, c.err = s.runScan(sub, prefix, trigger)

	s.scanMu.Lock()
	delete(s.scans, subnetID)
	s.scanMu.Unlock()
	close(c.done)
	return c.run, c.err
}

// runScan uses its own context so a closed browser tab doesn't abort a scan others may be waiting on.
func (s *Service) runScan(sub store.Subnet, prefix netip.Prefix, trigger string) (store.ScanRun, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	id, err := s.st.StartScanRun(ctx, sub.ID, trigger, s.now())
	if err != nil {
		return store.ScanRun{}, err
	}
	results, sweepErr := s.sweeper.Sweep(ctx, prefix)
	finished := s.now()
	if sweepErr != nil {
		// Leave host state alone: a failed sweep says nothing about which hosts are up.
		if err := s.st.FinishScanRun(ctx, id, finished, 0, sweepErr.Error()); err != nil {
			return store.ScanRun{}, err
		}
		run, err := s.st.GetScanRun(ctx, id)
		if err != nil {
			return store.ScanRun{}, err
		}
		return run, &StepError{Step: "scan " + sub.CIDR, Err: sweepErr}
	}
	alive := make(map[string]float64, len(results))
	for _, r := range results {
		alive[r.IP.String()] = float64(r.RTT.Microseconds()) / 1000
	}
	if err := s.st.RecordScan(ctx, sub.ID, finished, alive); err != nil {
		return store.ScanRun{}, err
	}
	if err := s.st.FinishScanRun(ctx, id, finished, len(alive), ""); err != nil {
		return store.ScanRun{}, err
	}
	return s.st.GetScanRun(ctx, id)
}

// RunScheduler scans every subnet with scanning on, now and then every interval, until ctx is done.
func (s *Service) RunScheduler(ctx context.Context, interval time.Duration) {
	if interval <= 0 || s.sweeper == nil {
		return
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		s.scanAll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) scanAll(ctx context.Context) {
	subs, err := s.st.ListSubnets(ctx)
	if err != nil {
		slog.Error("scheduled scan: list subnets", "err", err)
		return
	}
	for _, sub := range subs {
		if !sub.ScanEnabled {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		if _, err := s.ScanSubnet(ctx, sub.ID, "scheduled"); err != nil {
			slog.Warn("scheduled scan failed", "subnet", sub.CIDR, "err", err)
		}
	}
}
