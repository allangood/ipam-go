package config

import (
	"strings"
	"testing"
	"time"
)

func env(overrides map[string]string) func(string) string {
	base := map[string]string{
		"IPAM_ADMIN_USER":     "admin",
		"IPAM_ADMIN_PASSWORD": "secret",
		"KEA_URL":             "http://192.168.1.10:8000/",
		"KEA_USER":            "ipam",
		"KEA_PASSWORD":        "keapass",
		"ADGUARD_URL":         "http://192.168.1.11:3000",
		"ADGUARD_USER":        "admin",
		"ADGUARD_PASSWORD":    "agpass",
	}
	for k, v := range overrides {
		base[k] = v
	}
	return func(k string) string { return base[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Listen != ":8080" || c.DataDir != "/data" || c.DNSDomain != "lan" ||
		c.ScanInterval != 5*time.Minute || c.KeaBackupKeep != 20 || c.KeaService != "" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.KeaPassword != "keapass" || c.AdGuardPassword != "agpass" || c.AdminPassword != "secret" {
		t.Fatalf("credentials not loaded: %+v", c)
	}
}

func TestLoadMissingRequired(t *testing.T) {
	_, err := Load(env(map[string]string{"KEA_URL": "", "ADGUARD_PASSWORD": ""}))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, name := range []string{"KEA_URL", "ADGUARD_PASSWORD"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not name %s", err, name)
		}
	}
}

func TestLoadValidation(t *testing.T) {
	cases := map[string]map[string]string{
		"bad kea url":       {"KEA_URL": "192.168.1.10:8000"},
		"bad adguard url":   {"ADGUARD_URL": "ftp://x"},
		"bad service":       {"KEA_SERVICE": "dhcp6"},
		"bad interval":      {"SCAN_INTERVAL": "often"},
		"too short":         {"SCAN_INTERVAL": "5s"},
		"negative interval": {"SCAN_INTERVAL": "-1m"},
		"bad keep":          {"KEA_BACKUP_KEEP": "0"},
	}
	for name, o := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(env(o)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestLoadOverrides(t *testing.T) {
	c, err := Load(env(map[string]string{
		"SCAN_INTERVAL": "0", "KEA_SERVICE": "dhcp4", "DNS_DOMAIN": ".home.arpa.", "KEA_BACKUP_KEEP": "5",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.ScanInterval != 0 || c.KeaService != "dhcp4" || c.DNSDomain != "home.arpa" || c.KeaBackupKeep != 5 {
		t.Fatalf("overrides not applied: %+v", c)
	}
}

func TestURLErrorsDoNotEchoValues(t *testing.T) {
	_, err := Load(env(map[string]string{"KEA_URL": "http://ipam:hunter2@192.168.1.10:8000"}))
	if err == nil || !strings.Contains(err.Error(), "KEA_URL") || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("userinfo URL: %v", err)
	}
	_, err = Load(env(map[string]string{"ADGUARD_URL": "ftp://secretvalue"}))
	if err == nil || !strings.Contains(err.Error(), "ADGUARD_URL") || strings.Contains(err.Error(), "secretvalue") {
		t.Fatalf("bad URL: %v", err)
	}
}
