// Command ipam runs the homelab IPAM web app.
package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"ipam/internal/adguard"
	"ipam/internal/api"
	"ipam/internal/auth"
	"ipam/internal/config"
	"ipam/internal/inventory"
	"ipam/internal/kea"
	"ipam/internal/scanner"
	"ipam/internal/store"
	"ipam/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return err
	}
	st, err := store.Open(filepath.Join(cfg.DataDir, "ipam.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var sweeper inventory.Sweeper
	scannerErr := ""
	if p, mode, err := scanner.Detect(ctx); err != nil {
		scannerErr = err.Error()
		slog.Warn("scanning disabled", "reason", scannerErr)
	} else {
		sweeper = scanner.New(p)
		slog.Info("ping available", "mode", mode)
	}

	inv := inventory.New(inventory.Options{
		Store:        st,
		Kea:          kea.New(cfg.KeaURL, cfg.KeaUser, cfg.KeaPassword, cfg.KeaService, 5*time.Second),
		DNS:          adguard.New(cfg.AdGuardURL, cfg.AdGuardUser, cfg.AdGuardPassword, 5*time.Second),
		Sweeper:      sweeper,
		ScannerError: scannerErr,
		Domain:       cfg.DNSDomain,
		BackupDir:    filepath.Join(cfg.DataDir, "kea-backups"),
		BackupKeep:   cfg.KeaBackupKeep,
	})
	a, err := auth.New(st, cfg.AdminUser, cfg.AdminPassword)
	if err != nil {
		return err
	}
	static, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return err
	}

	go inv.RunScheduler(ctx, cfg.ScanInterval)
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				if err := st.PurgeExpiredSessions(ctx, now); err != nil {
					slog.Warn("purging sessions", "err", err)
				}
			}
		}
	}()

	srv := &http.Server{Addr: cfg.Listen, Handler: api.New(inv, a, static), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()
	slog.Info("listening", "addr", cfg.Listen, "kea", cfg.KeaURL, "adguard", cfg.AdGuardURL)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
