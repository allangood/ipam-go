// Package config reads the app's settings from environment variables.
package config

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Listen, DataDir, AdminUser, AdminPassword string
	KeaURL, KeaUser, KeaPassword, KeaService  string
	AdGuardURL, AdGuardUser, AdGuardPassword  string
	DNSDomain                                 string
	ScanInterval                              time.Duration
	KeaBackupKeep                             int
}

// Load reads the configuration. getenv is os.Getenv in production.
func Load(getenv func(string) string) (Config, error) {
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	c := Config{
		Listen:          get("IPAM_LISTEN", ":8080"),
		DataDir:         get("IPAM_DATA_DIR", "/data"),
		AdminUser:       get("IPAM_ADMIN_USER", ""),
		AdminPassword:   getenv("IPAM_ADMIN_PASSWORD"),
		KeaURL:          get("KEA_URL", ""),
		KeaUser:         get("KEA_USER", ""),
		KeaPassword:     getenv("KEA_PASSWORD"),
		KeaService:      get("KEA_SERVICE", ""),
		AdGuardURL:      get("ADGUARD_URL", ""),
		AdGuardUser:     get("ADGUARD_USER", ""),
		AdGuardPassword: getenv("ADGUARD_PASSWORD"),
		DNSDomain:       strings.Trim(get("DNS_DOMAIN", "lan"), "."),
	}

	var missing []string
	for _, r := range []struct{ name, val string }{
		{"IPAM_ADMIN_USER", c.AdminUser}, {"IPAM_ADMIN_PASSWORD", c.AdminPassword},
		{"KEA_URL", c.KeaURL}, {"KEA_USER", c.KeaUser}, {"KEA_PASSWORD", c.KeaPassword},
		{"ADGUARD_URL", c.AdGuardURL}, {"ADGUARD_USER", c.AdGuardUser}, {"ADGUARD_PASSWORD", c.AdGuardPassword},
	} {
		if r.val == "" {
			missing = append(missing, r.name)
		}
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}

	for _, u := range []struct{ name, val string }{{"KEA_URL", c.KeaURL}, {"ADGUARD_URL", c.AdGuardURL}} {
		p, err := url.Parse(u.val)
		if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
			return Config{}, fmt.Errorf("%s must be a URL like http://192.168.1.10:8000", u.name)
		}
		if p.User != nil {
			return Config{}, fmt.Errorf("%s must not contain a username or password (use the separate user and password variables)", u.name)
		}
	}
	if c.KeaService != "" && c.KeaService != "dhcp4" {
		return Config{}, fmt.Errorf("KEA_SERVICE must be empty or \"dhcp4\", got %q", c.KeaService)
	}

	interval, err := time.ParseDuration(get("SCAN_INTERVAL", "5m"))
	if err != nil || interval < 0 {
		return Config{}, fmt.Errorf("SCAN_INTERVAL must be a duration like 5m, or 0 to turn scanning off")
	}
	if interval > 0 && interval < 30*time.Second {
		return Config{}, fmt.Errorf("SCAN_INTERVAL must be at least 30s (or 0)")
	}
	c.ScanInterval = interval

	keep, err := strconv.Atoi(get("KEA_BACKUP_KEEP", "20"))
	if err != nil || keep < 1 {
		return Config{}, fmt.Errorf("KEA_BACKUP_KEEP must be a whole number of at least 1")
	}
	c.KeaBackupKeep = keep
	return c, nil
}
