package inventory

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// backupKeaConfig saves Kea's running config (config-get) before a config-write, keeping the newest backupKeep files.
func (s *Service) backupKeaConfig(ctx context.Context) error {
	cfg, err := s.kea.ConfigGet(ctx)
	if err != nil {
		return fmt.Errorf("read running config: %w", err)
	}
	if err := os.MkdirAll(s.backupDir, 0o750); err != nil {
		return err
	}
	name := s.now().UTC().Format("20060102T150405.000000000Z") + ".json"
	if err := os.WriteFile(filepath.Join(s.backupDir, name), cfg, 0o600); err != nil {
		return err
	}
	entries, err := os.ReadDir(s.backupDir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names) // timestamp names sort oldest first
	for len(names) > s.backupKeep {
		if err := os.Remove(filepath.Join(s.backupDir, names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}
