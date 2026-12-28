# Homelab IPAM Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a single-container homelab IPAM web app that scans IPv4 subnets by ping, manages Kea DHCPv4 reservations (config-file storage plus `config-write`), and manages AdGuard Home DNS rewrites linked to those reservations.

**Architecture:** One Go binary serves a REST API under `/api` and an embedded React app at `/`. Small client packages talk to Kea and AdGuard over HTTP with Basic Auth. A pinger package sweeps subnets. An `inventory` package holds all business logic (merging data, multi-step changes with rollback). SQLite stores only what Kea and AdGuard don't: subnets, scan state, notes, DNS links, change log, sessions.

**Tech Stack:** Go (chi, modernc.org/sqlite, pro-bing, x/crypto/bcrypt), React + TypeScript + Vite, Mantine, TanStack Query, react-router, Vitest + Testing Library, Docker/Podman.

**Spec:** `docs/superpowers/specs/2026-12-28-homelab-ipam-design.md`

## Global Constraints

- Go module path: `ipam`. `go.mod` floor: `go 1.25`. Toolchain: latest Go from go.dev (go1.27.5 at plan time), installed at `$HOME/.local/go`. **Every shell step that runs `go` starts with `export PATH="$HOME/.local/go/bin:$PATH"`.**
- Node 24 + npm (already installed). Frontend lives in `web/`.
- IPv4 only. Scanning refuses prefixes shorter than /22 (more than 1024 addresses). Ping: 64 concurrent, 1-second timeout, 1 retry. Network and broadcast addresses are skipped (for /30 and larger).
- Kea: ≥ 2.6 with `libdhcp_lease_cmds.so` and `libdhcp_host_cmds.so`. Dev/test image `docker.cloudsmith.io/isc/docker/kea-dhcp4:3.2.1`. Reservation writes always send `"operation-target": "memory"` and are followed by `config-write`. Kea 3.x refuses a plain-text `user`/`password` in `authentication.clients`; use `user-file`/`password-file`.
- AdGuard Home: dev/test image `docker.io/adguard/adguardhome:v1.0.3`.
- Kea and AdGuard HTTP timeouts: 5 seconds.
- Kea config backups: `<IPAM_DATA_DIR>/kea-backups/<UTC timestamp>.json`, newest `KEA_BACKUP_KEEP` (default 20) kept.
- Session cookie `ipam_session`: HttpOnly, SameSite=Strict, 7-day expiry; only the SHA-256 of the token is stored. 5 failed logins per minute per client IP → refused until the window clears.
- Every `/api` request with method POST, PUT, PATCH or DELETE must have `Content-Type: application/json` (else 415). The frontend always sends a JSON body (`{}` if nothing else) on those methods.
- API error body: `{"error": "...", "detail": "...", "step": "...", "warnings": [...]}` (empty fields omitted).
- Kea and AdGuard credentials are never logged and never returned by the API.
- Environment variables (exact names, defaults): `IPAM_LISTEN` (`:8080`), `IPAM_DATA_DIR` (`/data`), `IPAM_ADMIN_USER` (required), `IPAM_ADMIN_PASSWORD` (required), `KEA_URL` (required), `KEA_USER` (required), `KEA_PASSWORD` (required), `KEA_SERVICE` (empty or `dhcp4`), `ADGUARD_URL` (required), `ADGUARD_USER` (required), `ADGUARD_PASSWORD` (required), `DNS_DOMAIN` (`lan`), `SCAN_INTERVAL` (`5m`, `0` = off), `KEA_BACKUP_KEEP` (`20`).
- Every commit message ends with these two lines:
  ```
  Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
  Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
  ```

### Facts verified against the real services (2026-12-28)

These came from running the Kea 3.2.1 and AdGuard Home v1.0.3 images. Tests and code below depend on them.

- Kea's HTTP listener (inside `kea-dhcp4`) answers with a **JSON array** of one response object, e.g. `[ { "result": 0, "text": "...", "arguments": {...} } ]`.
- Wrong Kea credentials → HTTP 401 with body `{ "result": 401, "text": "Unauthorized" }`.
- Kea result codes seen: 0 ok; 1 error (e.g. duplicate host, `IPv4 subnet with ID of '77' is not configured`); 2 unknown command (`'nope-cmd' command not supported.`); 3 not found / empty (`Host not found.`, `Host not deleted (not found).`).
- `reservation-get` returns extra default fields (`boot-file-name`, `client-classes`, `next-server`, `option-data`, `server-hostname`). Sending the whole object back in `reservation-update` with a changed IP works and keeps `option-data`.
- `reservation-add` accepts `"hostname": ""`.
- `config-get` pools look like `"10.89.0.100-10.89.0.200"` (no spaces). Also accept `"a - b"` and CIDR pools.
- `config-write` with a filename outside Kea's config directory fails with result 1.
- `lease4-get-all` leases contain `ip-address`, `hw-address`, `hostname`, `subnet-id`, `cltt`, `valid-lft`, `state`.
- AdGuard `/control/rewrite/list` returns `[{"domain":"nas.lan","answer":"10.89.0.20","enabled":true}]`.
- AdGuard **accepts exact duplicate rewrites** (same domain and answer twice) and `rewrite/delete` of a non-existent rewrite returns 200. The app must check for duplicates itself.
- AdGuard `PUT /control/rewrite/update` with `{"target": {...}, "update": {...}}` works; target matches without the `enabled` field.
- AdGuard first-run setup: `POST /control/install/configure` with `{"web":{"ip":"0.0.0.0","port":3000},"dns":{"ip":"0.0.0.0","port":53},"username":"admin","password":"devpassword"}`.

## Review Focus

1. **Editing a reservation that has extra Kea settings** (`option-data`, `client-classes`): the app changes only IP and hostname; the other settings must survive. Pinned in Task 4 (round-trip test) and Task 9 (update test).
2. **Reservations identified by `client-id`, `duid` or another non-MAC identifier**: listed, marked read-only, never edited or deleted by the app. Pinned in Task 4 (Identifier test) and Task 9 (list test); UI disables actions in Task 16 (DHCP page).
3. **MAC addresses typed as `AA-BB-CC-DD-EE-FF`, upper case, or Cisco `aabb.ccdd.eeff`**: normalized to `aa:bb:cc:dd:ee:ff` before comparing or sending, so duplicates are still caught. Pinned in Task 7 (NormalizeMAC test) and Task 9 (duplicate-MAC test).
4. **AdGuard accepting exact duplicate rewrites**: the app refuses to create an exact duplicate, and linking a reservation to a name that already has an identical rewrite reuses it instead of adding a second copy. Pinned in Task 9 (attach reuse test) and Task 10 (duplicate test).
5. **IP Map for a subnet larger than /22, or whose linked Kea subnet was removed from Kea**: the page still loads, showing only known addresses (no 65,536 rows) or a Kea error banner, never a 500. Pinned in Task 8.

---

## File Structure

```
/workdir/kea
├── Makefile                          build/test/dev shortcuts
├── .gitignore
├── go.mod / go.sum
├── cmd/ipam/main.go                  wiring, startup, shutdown
├── internal/
│   ├── config/config.go              env parsing + validation
│   ├── store/                        SQLite (one file per table group)
│   │   ├── store.go migrate.go subnets.go hosts.go scanruns.go
│   │   ├── dnslinks.go changelog.go sessions.go
│   │   └── store_test.go
│   ├── kea/                          Kea command client
│   │   ├── client.go types.go commands.go subnets.go
│   │   └── client_test.go
│   ├── adguard/                      AdGuard Home client
│   │   ├── client.go
│   │   └── client_test.go
│   ├── scanner/                      ping sweep
│   │   ├── scanner.go probing.go
│   │   └── scanner_test.go
│   ├── inventory/                    business logic
│   │   ├── service.go errors.go normalize.go changelog.go backup.go
│   │   ├── status.go subnets.go ipmap.go scan.go
│   │   ├── reservations.go validate.go dns.go
│   │   └── fakes_test.go + one _test.go per area
│   ├── auth/auth.go (+ auth_test.go)
│   └── api/                          HTTP handlers
│       ├── server.go errors.go handlers.go spa.go
│       └── server_test.go
├── web/
│   ├── embed.go                      go:embed all:dist
│   ├── package.json tsconfig.json vite.config.ts index.html
│   └── src/
│       ├── main.tsx App.tsx
│       ├── api/client.ts types.ts hooks.ts
│       ├── lib/status.ts dns.ts confirm.ts notify.ts format.ts (+ tests)
│       ├── components/Layout.tsx StatusDots.tsx StatusBadge.tsx IPTable.tsx
│       │   HostPanel.tsx ReservationForm.tsx RewriteForm.tsx (+ tests)
│       ├── pages/LoginPage.tsx IPMapPage.tsx DhcpPage.tsx DnsPage.tsx
│       │   SubnetsPage.tsx ChangeLogPage.tsx
│       └── test/setup.ts render.tsx
├── dev/
│   ├── kea/kea-dhcp4.conf ipam.user ipam.pass   dev Kea template
│   ├── adguard-init.sh seed.sh ipam.env
├── docker-compose.dev.yml
├── Dockerfile .dockerignore docker-compose.yml ipam.env.example README.md
```

One deviation from the spec, noted here so reviewers don't flag it: the spec's `POST /api/reservations/{subnetId}/{mac}/retry-dns` is implemented as `POST /api/reservations/{subnetId}/{mac}/dns` with body `{"dnsName": "..."}`. The same endpoint covers "Retry DNS", "add a DNS name later" and "recreate a broken link". Kea's `reservation-update` support is detected by trying it and falling back on result 2, rather than calling `list-commands` at startup; the behavior the spec asks for is the same.

---
### Task 1: Toolchain, repository skeleton and dev environment

Installs Go, creates the module, and brings up real Kea and AdGuard containers for manual testing. The deliverable is verified with `curl`, since there is no Go code yet.

**Files:**
- Create: `.gitignore`, `Makefile`, `go.mod`
- Create: `docker-compose.dev.yml`
- Create: `dev/kea/kea-dhcp4.conf`, `dev/kea/ipam.user`, `dev/kea/ipam.pass`
- Create: `dev/adguard-init.sh`, `dev/seed.sh`, `dev/ipam.env`

**Interfaces:**
- Produces: `make test-go`, `make test-web`, `make dev-up`, `make dev-down`, `make run-dev`. Dev Kea at `http://127.0.0.1:18000/` (user `ipam`, password `devpass`), dev AdGuard at `http://127.0.0.1:13000` (user `admin`, password `devpassword`). Kea subnets: id 1 `10.89.0.0/24` (pool `10.89.0.100-10.89.0.200`), id 2 `10.89.1.0/24`.

- [ ] **Step 1: Install Go if missing**

```bash
if ! [ -x "$HOME/.local/go/bin/go" ]; then
  GOVER=$(curl -fsSL 'https://go.dev/VERSION?m=text' | head -1)
  curl -fsSL "https://go.dev/dl/${GOVER}.linux-amd64.tar.gz" -o /tmp/claude-1000/s/619447731215/scratchpad/go.tgz
  mkdir -p "$HOME/.local"
  tar -C "$HOME/.local" -xzf /tmp/claude-1000/s/619447731215/scratchpad/go.tgz
fi
export PATH="$HOME/.local/go/bin:$PATH"
go version
```
Expected: `go version go1.27.x linux/amd64` (or newer).

- [ ] **Step 2: Create module, .gitignore and Makefile**

```bash
cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go mod init ipam && go mod edit -go=1.25
```

`.gitignore`:
```gitignore
/bin/
/dev/run/
/web/node_modules/
/web/dist/
*.db
*.db-shm
*.db-wal
```

`Makefile` (recipe lines start with a TAB):
```make
COMPOSE ?= docker compose
export PATH := $(HOME)/.local/go/bin:$(PATH)

.PHONY: test test-go test-web web build dev-up dev-down run-dev

test: test-go test-web

test-go:
	go test ./internal/...

test-web:
	cd web && npm test -- --run

web:
	cd web && npm ci && npm run build

build: web
	CGO_ENABLED=0 go build -trimpath -o bin/ipam ./cmd/ipam

dev-up:
	mkdir -p dev/run/kea dev/run/data
	[ -f dev/run/kea/kea-dhcp4.conf ] || cp dev/kea/* dev/run/kea/
	$(COMPOSE) -f docker-compose.dev.yml up -d
	./dev/adguard-init.sh
	./dev/seed.sh

dev-down:
	$(COMPOSE) -f docker-compose.dev.yml down

run-dev:
	set -a && . ./dev/ipam.env && set +a && go run ./cmd/ipam
```
On a machine with Podman instead of Docker: `make COMPOSE=podman-compose dev-up`.

- [ ] **Step 3: Dev Kea config**

`dev/kea/ipam.user` contains exactly `ipam` (no newline): `printf 'ipam' > dev/kea/ipam.user`
`dev/kea/ipam.pass` contains exactly `devpass` (no newline): `printf 'devpass' > dev/kea/ipam.pass`

`dev/kea/kea-dhcp4.conf`:
```json
{
  "Dhcp4": {
    "interfaces-config": { "interfaces": [ "*" ] },
    "control-sockets": [
      {
        "socket-type": "http",
        "socket-address": "0.0.0.0",
        "socket-port": 8000,
        "authentication": {
          "type": "basic",
          "realm": "kea",
          "clients": [ { "user-file": "/etc/kea/ipam.user", "password-file": "/etc/kea/ipam.pass" } ]
        }
      }
    ],
    "lease-database": { "type": "memfile", "persist": false },
    "hooks-libraries": [
      { "library": "/usr/lib/kea/hooks/libdhcp_lease_cmds.so" },
      { "library": "/usr/lib/kea/hooks/libdhcp_host_cmds.so" }
    ],
    "subnet4": [
      {
        "id": 1,
        "subnet": "10.89.0.0/24",
        "pools": [ { "pool": "10.89.0.100 - 10.89.0.200" } ],
        "reservations": [
          {
            "hw-address": "aa:bb:cc:00:00:01",
            "ip-address": "10.89.0.10",
            "hostname": "nas",
            "option-data": [ { "name": "domain-name-servers", "data": "10.89.0.53" } ]
          },
          { "client-id": "01:aa:bb:cc:00:00:09", "ip-address": "10.89.0.30", "hostname": "printer" }
        ]
      },
      { "id": 2, "subnet": "10.89.1.0/24" }
    ]
  }
}
```

- [ ] **Step 4: Dev compose file and scripts**

`docker-compose.dev.yml`:
```yaml
services:
  kea:
    image: docker.cloudsmith.io/isc/docker/kea-dhcp4:3.2.1
    cap_add: [NET_RAW, NET_BIND_SERVICE]
    ports: ["127.0.0.1:18000:8000"]
    volumes: ["./dev/run/kea:/etc/kea"]
  adguard:
    image: docker.io/adguard/adguardhome:v1.0.3
    ports: ["127.0.0.1:13000:3000"]
```

`dev/adguard-init.sh`:
```bash
#!/usr/bin/env bash
# First-time setup of the dev AdGuard Home container (admin / devpassword). Safe to run again.
set -euo pipefail
URL=${ADGUARD_URL:-http://127.0.0.1:13000}
for _ in $(seq 1 30); do curl -s -o /dev/null "$URL/" && break; sleep 1; done
if curl -fs -u admin:devpassword "$URL/control/status" >/dev/null; then
  echo "AdGuard already set up"; exit 0
fi
curl -fsS -H 'Content-Type: application/json' "$URL/control/install/configure" \
  -d '{"web":{"ip":"0.0.0.0","port":3000},"dns":{"ip":"0.0.0.0","port":53},"username":"admin","password":"devpassword"}'
echo "AdGuard set up"
```

`dev/seed.sh`:
```bash
#!/usr/bin/env bash
# Adds a few test leases to the dev Kea (leases are in memory only, so run after every start).
set -euo pipefail
URL=${KEA_URL:-http://127.0.0.1:18000/}
k() { curl -fsS -u ipam:devpass -H 'Content-Type: application/json' "$URL" -d "$1"; echo; }
for _ in $(seq 1 30); do k '{"command":"version-get"}' >/dev/null 2>&1 && break; sleep 1; done
k '{"command":"lease4-add","arguments":{"ip-address":"10.89.0.150","hw-address":"aa:bb:cc:00:01:50","hostname":"laptop"}}'
k '{"command":"lease4-add","arguments":{"ip-address":"10.89.0.151","hw-address":"aa:bb:cc:00:01:51","hostname":"Living Room TV"}}'
k '{"command":"lease4-add","arguments":{"ip-address":"10.89.0.152","hw-address":"aa:bb:cc:00:01:52"}}'
```

`dev/ipam.env`:
```
IPAM_LISTEN=127.0.0.1:8080
IPAM_DATA_DIR=./dev/run/data
IPAM_ADMIN_USER=admin
IPAM_ADMIN_PASSWORD=admin
KEA_URL=http://127.0.0.1:18000/
KEA_USER=ipam
KEA_PASSWORD=devpass
ADGUARD_URL=http://127.0.0.1:13000
ADGUARD_USER=admin
ADGUARD_PASSWORD=devpassword
DNS_DOMAIN=lan
SCAN_INTERVAL=0
```

```bash
chmod +x dev/adguard-init.sh dev/seed.sh
```

- [ ] **Step 5: Bring the dev environment up and verify it**

```bash
cd /workdir/kea && make COMPOSE=podman-compose dev-up
curl -s -u ipam:devpass -H 'Content-Type: application/json' http://127.0.0.1:18000/ -d '{"command":"reservation-get-all","arguments":{"subnet-id":1}}'
curl -s -u ipam:devpass -H 'Content-Type: application/json' http://127.0.0.1:18000/ -d '{"command":"lease4-get-all"}'
curl -s -u admin:devpassword http://127.0.0.1:13000/control/rewrite/list
```
Expected: the first command lists 2 hosts (`nas` with `option-data`, and `printer` with `client-id`); the second lists 3 leases; the third prints `[]` (or `null`). If Kea isn't answering, check `podman logs` on the kea container: a `NOT SECURE` error means a plain `user`/`password` slipped into the config.

- [ ] **Step 6: Commit**

```bash
git add .gitignore Makefile go.mod docker-compose.dev.yml dev/
git commit -F- <<'EOF'
chore: add Go module, Makefile and dev Kea/AdGuard environment

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---

### Task 2: Configuration from environment variables

**Files:**
- Create: `internal/config/config.go`
- Test: `internal/config/config_test.go`

**Interfaces:**
- Produces:
  ```go
  type Config struct {
      Listen, DataDir, AdminUser, AdminPassword string
      KeaURL, KeaUser, KeaPassword, KeaService  string
      AdGuardURL, AdGuardUser, AdGuardPassword  string
      DNSDomain     string
      ScanInterval  time.Duration
      KeaBackupKeep int
  }
  func Load(getenv func(string) string) (Config, error)
  ```

- [ ] **Step 1: Write the failing tests**

`internal/config/config_test.go`:
```go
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
```

- [ ] **Step 2: Run the tests to see them fail**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/config/`
Expected: FAIL, `undefined: Load`.

- [ ] **Step 3: Implement**

`internal/config/config.go`:
```go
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
			return Config{}, fmt.Errorf("%s must be a URL like http://192.168.1.10:8000, got %q", u.name, u.val)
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
```

- [ ] **Step 4: Run the tests to see them pass**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/config/`
Expected: `ok  	ipam/internal/config`

- [ ] **Step 5: Commit**

```bash
git add internal/config
git commit -F- <<'EOF'
feat(config): load and validate settings from environment

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---

### Task 3: SQLite store

**Files:**
- Create: `internal/store/store.go`, `migrate.go`, `subnets.go`, `hosts.go`, `scanruns.go`, `dnslinks.go`, `changelog.go`, `sessions.go`
- Test: `internal/store/store_test.go`

**Interfaces:**
- Produces (package `store`):
  ```go
  var ErrNotFound, ErrDuplicate error
  type Store struct{ /* unexported */ }
  func Open(path string) (*Store, error)
  func (s *Store) Close() error

  type Subnet struct { ID int64; CIDR, Name string; KeaSubnetID *int64; ScanEnabled bool; CreatedAt time.Time }   // json: id cidr name keaSubnetId scanEnabled createdAt
  func (s *Store) CreateSubnet(ctx, Subnet) (Subnet, error)       // ErrDuplicate on same CIDR
  func (s *Store) GetSubnet(ctx, id int64) (Subnet, error)        // ErrNotFound
  func (s *Store) ListSubnets(ctx) ([]Subnet, error)              // never nil
  func (s *Store) UpdateSubnet(ctx, Subnet) error                 // name, kea id, scan flag; CIDR unchanged; ErrNotFound
  func (s *Store) DeleteSubnet(ctx, id int64) error               // cascades hosts + scan runs; ErrNotFound

  type Host struct { IP string; SubnetID int64; FirstSeen, LastSeen *time.Time; LastRTTMs *float64; Alive bool; Label, Note string } // json: ip subnetId firstSeen lastSeen lastRttMs alive label note
  func (s *Store) ListHosts(ctx, subnetID int64) ([]Host, error)
  func (s *Store) RecordScan(ctx, subnetID int64, at time.Time, alive map[string]float64) error  // ip → rtt ms
  func (s *Store) SetHostNote(ctx, ip string, subnetID int64, label, note string) error

  type ScanRun struct { ID, SubnetID int64; StartedAt time.Time; FinishedAt *time.Time; AliveCount int; Trigger, Error string } // json: id subnetId startedAt finishedAt aliveCount trigger error
  func (s *Store) StartScanRun(ctx, subnetID int64, trigger string, at time.Time) (int64, error)
  func (s *Store) FinishScanRun(ctx, id int64, at time.Time, aliveCount int, errMsg string) error
  func (s *Store) GetScanRun(ctx, id int64) (ScanRun, error)
  func (s *Store) LastScanRun(ctx, subnetID int64) (*ScanRun, error)   // nil, nil when none

  type DNSLink struct { ID, KeaSubnetID int64; HWAddress, IP, DNSName string; CreatedAt time.Time } // json: id keaSubnetId hwAddress ip dnsName createdAt
  func (s *Store) ListDNSLinks(ctx) ([]DNSLink, error)
  func (s *Store) GetDNSLink(ctx, keaSubnetID int64, hw string) (*DNSLink, error)  // nil, nil when none
  func (s *Store) UpsertDNSLink(ctx, DNSLink) error   // keyed by (kea subnet, hw)
  func (s *Store) DeleteDNSLink(ctx, keaSubnetID int64, hw string) error  // no error if missing
  func (s *Store) DeleteDNSLinkByID(ctx, id int64) error                  // ErrNotFound

  type Change struct { ID int64; Time time.Time; Action, Target string; Details json.RawMessage; Result, Message string } // json: id time action target details result message
  func (s *Store) AddChange(ctx, Change) error
  func (s *Store) ListChanges(ctx, limit, offset int) ([]Change, int, error)  // newest first, total count

  func (s *Store) CreateSession(ctx, tokenHash string, expires time.Time) error
  func (s *Store) SessionValid(ctx, tokenHash string, now time.Time) (bool, error)
  func (s *Store) DeleteSession(ctx, tokenHash string) error
  func (s *Store) PurgeExpiredSessions(ctx, now time.Time) error
  ```
  (`ctx` is `context.Context` throughout.)

- [ ] **Step 1: Add the SQLite driver**

```bash
cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go get modernc.org/sqlite
```

- [ ] **Step 2: Write the failing tests**

`internal/store/store_test.go`:
```go
package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func ptr[T any](v T) *T { return &v }

var ctx = context.Background()

func TestReopenKeepsDataAndSkipsMigrations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateSubnet(ctx, Subnet{CIDR: "192.168.1.0/24"}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	st2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st2.Close()
	subs, err := st2.ListSubnets(ctx)
	if err != nil || len(subs) != 1 {
		t.Fatalf("got %v, %v", subs, err)
	}
}

func TestSubnetCRUD(t *testing.T) {
	st := newTestStore(t)
	sub, err := st.CreateSubnet(ctx, Subnet{CIDR: "192.168.1.0/24", Name: "LAN", KeaSubnetID: ptr(int64(1)), ScanEnabled: true})
	if err != nil || sub.ID == 0 {
		t.Fatalf("create: %+v, %v", sub, err)
	}
	if _, err := st.CreateSubnet(ctx, Subnet{CIDR: "192.168.1.0/24"}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("want ErrDuplicate, got %v", err)
	}
	got, err := st.GetSubnet(ctx, sub.ID)
	if err != nil || got.Name != "LAN" || got.KeaSubnetID == nil || *got.KeaSubnetID != 1 || !got.ScanEnabled {
		t.Fatalf("get: %+v, %v", got, err)
	}
	got.Name, got.KeaSubnetID, got.ScanEnabled = "Home", nil, false
	if err := st.UpdateSubnet(ctx, got); err != nil {
		t.Fatal(err)
	}
	got2, _ := st.GetSubnet(ctx, sub.ID)
	if got2.Name != "Home" || got2.KeaSubnetID != nil || got2.ScanEnabled {
		t.Fatalf("update not applied: %+v", got2)
	}
	if err := st.DeleteSubnet(ctx, sub.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSubnet(ctx, sub.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := st.DeleteSubnet(ctx, sub.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound on second delete, got %v", err)
	}
	if err := st.UpdateSubnet(ctx, got); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound on update, got %v", err)
	}
}

func TestRecordScan(t *testing.T) {
	st := newTestStore(t)
	sub, _ := st.CreateSubnet(ctx, Subnet{CIDR: "192.168.1.0/24"})
	t1 := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(5 * time.Minute)
	if err := st.RecordScan(ctx, sub.ID, t1, map[string]float64{"192.168.1.10": 1.5, "192.168.1.11": 2}); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordScan(ctx, sub.ID, t2, map[string]float64{"192.168.1.10": 3}); err != nil {
		t.Fatal(err)
	}
	hosts, err := st.ListHosts(ctx, sub.ID)
	if err != nil || len(hosts) != 2 {
		t.Fatalf("hosts: %+v, %v", hosts, err)
	}
	by := map[string]Host{}
	for _, h := range hosts {
		by[h.IP] = h
	}
	h10, h11 := by["192.168.1.10"], by["192.168.1.11"]
	if !h10.Alive || !h10.FirstSeen.Equal(t1) || !h10.LastSeen.Equal(t2) || *h10.LastRTTMs != 3 {
		t.Errorf("host .10 wrong: %+v", h10)
	}
	if h11.Alive || !h11.LastSeen.Equal(t1) {
		t.Errorf("host .11 should be offline, last seen t1: %+v", h11)
	}
}

func TestSetHostNote(t *testing.T) {
	st := newTestStore(t)
	sub, _ := st.CreateSubnet(ctx, Subnet{CIDR: "192.168.1.0/24"})
	t1 := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	st.RecordScan(ctx, sub.ID, t1, map[string]float64{"192.168.1.10": 1})
	if err := st.SetHostNote(ctx, "192.168.1.10", sub.ID, "nas", "in the closet"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetHostNote(ctx, "192.168.1.99", sub.ID, "spare", ""); err != nil {
		t.Fatal(err)
	}
	hosts, _ := st.ListHosts(ctx, sub.ID)
	by := map[string]Host{}
	for _, h := range hosts {
		by[h.IP] = h
	}
	if h := by["192.168.1.10"]; !h.Alive || !h.FirstSeen.Equal(t1) || h.Label != "nas" || h.Note != "in the closet" {
		t.Errorf("note overwrote scan data: %+v", h)
	}
	if h := by["192.168.1.99"]; h.Label != "spare" || h.LastSeen != nil || h.Alive {
		t.Errorf("new labeled host wrong: %+v", h)
	}
}

func TestDeleteSubnetRemovesHostsAndRuns(t *testing.T) {
	st := newTestStore(t)
	sub, _ := st.CreateSubnet(ctx, Subnet{CIDR: "192.168.1.0/24"})
	st.RecordScan(ctx, sub.ID, time.Now(), map[string]float64{"192.168.1.10": 1})
	st.StartScanRun(ctx, sub.ID, "manual", time.Now())
	if err := st.DeleteSubnet(ctx, sub.ID); err != nil {
		t.Fatal(err)
	}
	hosts, _ := st.ListHosts(ctx, sub.ID)
	run, _ := st.LastScanRun(ctx, sub.ID)
	if len(hosts) != 0 || run != nil {
		t.Fatalf("cascade failed: hosts=%v run=%v", hosts, run)
	}
}

func TestScanRuns(t *testing.T) {
	st := newTestStore(t)
	sub, _ := st.CreateSubnet(ctx, Subnet{CIDR: "192.168.1.0/24"})
	if run, err := st.LastScanRun(ctx, sub.ID); run != nil || err != nil {
		t.Fatalf("want nil, nil; got %v, %v", run, err)
	}
	t1 := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	id, err := st.StartScanRun(ctx, sub.ID, "manual", t1)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.FinishScanRun(ctx, id, t1.Add(3*time.Second), 7, ""); err != nil {
		t.Fatal(err)
	}
	run, err := st.GetScanRun(ctx, id)
	if err != nil || run.AliveCount != 7 || run.Trigger != "manual" || run.FinishedAt == nil || !run.StartedAt.Equal(t1) {
		t.Fatalf("run: %+v, %v", run, err)
	}
	id2, _ := st.StartScanRun(ctx, sub.ID, "scheduled", t1.Add(time.Minute))
	st.FinishScanRun(ctx, id2, t1.Add(time.Minute), 0, "boom")
	last, _ := st.LastScanRun(ctx, sub.ID)
	if last.ID != id2 || last.Error != "boom" {
		t.Fatalf("last: %+v", last)
	}
}

func TestDNSLinks(t *testing.T) {
	st := newTestStore(t)
	l := DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:ff", IP: "192.168.1.50", DNSName: "laptop.lan"}
	if err := st.UpsertDNSLink(ctx, l); err != nil {
		t.Fatal(err)
	}
	l.IP = "192.168.1.51"
	if err := st.UpsertDNSLink(ctx, l); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:ff")
	if err != nil || got == nil || got.IP != "192.168.1.51" || got.DNSName != "laptop.lan" {
		t.Fatalf("get: %+v, %v", got, err)
	}
	all, _ := st.ListDNSLinks(ctx)
	if len(all) != 1 {
		t.Fatalf("want 1 link, got %d", len(all))
	}
	if err := st.DeleteDNSLink(ctx, 1, "aa:bb:cc:dd:ee:ff"); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:ff"); got != nil {
		t.Fatalf("still there: %+v", got)
	}
	if err := st.DeleteDNSLink(ctx, 1, "aa:bb:cc:dd:ee:ff"); err != nil {
		t.Fatalf("deleting a missing link must not fail: %v", err)
	}
	st.UpsertDNSLink(ctx, l)
	all, _ = st.ListDNSLinks(ctx)
	if err := st.DeleteDNSLinkByID(ctx, all[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteDNSLinkByID(ctx, all[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestChangeLog(t *testing.T) {
	st := newTestStore(t)
	for i, a := range []string{"one", "two", "three"} {
		if err := st.AddChange(ctx, Change{Time: time.Unix(int64(1000+i), 0), Action: a, Target: "t", Result: "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	page, total, err := st.ListChanges(ctx, 2, 0)
	if err != nil || total != 3 || len(page) != 2 || page[0].Action != "three" || string(page[0].Details) != "{}" {
		t.Fatalf("page 1: %+v total=%d err=%v", page, total, err)
	}
	page2, _, _ := st.ListChanges(ctx, 2, 2)
	if len(page2) != 1 || page2[0].Action != "one" {
		t.Fatalf("page 2: %+v", page2)
	}
}

func TestSessions(t *testing.T) {
	st := newTestStore(t)
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	if err := st.CreateSession(ctx, "h1", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if ok, _ := st.SessionValid(ctx, "h1", now); !ok {
		t.Fatal("should be valid")
	}
	if ok, _ := st.SessionValid(ctx, "h1", now.Add(2*time.Hour)); ok {
		t.Fatal("should be expired")
	}
	if ok, _ := st.SessionValid(ctx, "nope", now); ok {
		t.Fatal("unknown token valid")
	}
	st.DeleteSession(ctx, "h1")
	if ok, _ := st.SessionValid(ctx, "h1", now); ok {
		t.Fatal("deleted session still valid")
	}
	st.CreateSession(ctx, "h2", now.Add(-time.Minute))
	if err := st.PurgeExpiredSessions(ctx, now); err != nil {
		t.Fatal(err)
	}
}
```

- [ ] **Step 3: Run the tests to see them fail**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/store/`
Expected: FAIL, `undefined: Open` (and others).

- [ ] **Step 4: Implement**

`internal/store/store.go`:
```go
// Package store keeps the app's own data in SQLite: only what Kea and AdGuard don't store.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrDuplicate = errors.New("already exists")
)

type Store struct{ db *sql.DB }

// Open opens (or creates) the database file and applies pending migrations.
func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; plenty for a single-admin app and avoids SQLITE_BUSY
	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate %s: %w", path, err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

type rowScanner interface{ Scan(dest ...any) error }

func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func timePtr(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := time.Unix(v.Int64, 0).UTC()
	return &t
}

// nullInt converts an optional int64 to a value the driver stores as NULL or INTEGER.
func nullInt(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
```

`internal/store/migrate.go`:
```go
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
```

`internal/store/subnets.go`:
```go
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
```

`internal/store/hosts.go`:
```go
package store

import (
	"context"
	"database/sql"
	"time"
)

type Host struct {
	IP        string     `json:"ip"`
	SubnetID  int64      `json:"subnetId"`
	FirstSeen *time.Time `json:"firstSeen"`
	LastSeen  *time.Time `json:"lastSeen"`
	LastRTTMs *float64   `json:"lastRttMs"`
	Alive     bool       `json:"alive"`
	Label     string     `json:"label"`
	Note      string     `json:"note"`
}

func (s *Store) ListHosts(ctx context.Context, subnetID int64) ([]Host, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT ip, subnet_id, first_seen, last_seen, last_rtt_ms, alive, label, note FROM hosts WHERE subnet_id = ?`, subnetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hosts := []Host{}
	for rows.Next() {
		var h Host
		var first, last sql.NullInt64
		var rtt sql.NullFloat64
		var alive int
		if err := rows.Scan(&h.IP, &h.SubnetID, &first, &last, &rtt, &alive, &h.Label, &h.Note); err != nil {
			return nil, err
		}
		h.FirstSeen, h.LastSeen, h.Alive = timePtr(first), timePtr(last), alive != 0
		if rtt.Valid {
			v := rtt.Float64
			h.LastRTTMs = &v
		}
		hosts = append(hosts, h)
	}
	return hosts, rows.Err()
}

// RecordScan stores one finished scan: IPs in alive (ip → round trip in ms) are marked alive, every other host of the subnet is marked not alive.
func (s *Store) RecordScan(ctx context.Context, subnetID int64, at time.Time, alive map[string]float64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE hosts SET alive = 0 WHERE subnet_id = ?`, subnetID); err != nil {
		return err
	}
	for ip, rtt := range alive {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO hosts (ip, subnet_id, first_seen, last_seen, last_rtt_ms, alive) VALUES (?, ?, ?, ?, ?, 1)
			 ON CONFLICT(ip) DO UPDATE SET
			   subnet_id = excluded.subnet_id,
			   first_seen = COALESCE(hosts.first_seen, excluded.first_seen),
			   last_seen = excluded.last_seen,
			   last_rtt_ms = excluded.last_rtt_ms,
			   alive = 1`,
			ip, subnetID, at.Unix(), at.Unix(), rtt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetHostNote sets the label and note of an IP, creating the row if needed. Scan data is untouched.
func (s *Store) SetHostNote(ctx context.Context, ip string, subnetID int64, label, note string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO hosts (ip, subnet_id, label, note) VALUES (?, ?, ?, ?)
		 ON CONFLICT(ip) DO UPDATE SET label = excluded.label, note = excluded.note`,
		ip, subnetID, label, note)
	return err
}
```

`internal/store/scanruns.go`:
```go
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
```

`internal/store/dnslinks.go`:
```go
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
```

`internal/store/changelog.go`:
```go
package store

import (
	"context"
	"encoding/json"
	"time"
)

type Change struct {
	ID      int64           `json:"id"`
	Time    time.Time       `json:"time"`
	Action  string          `json:"action"`
	Target  string          `json:"target"`
	Details json.RawMessage `json:"details"`
	Result  string          `json:"result"` // "ok" or "error"
	Message string          `json:"message"`
}

func (s *Store) AddChange(ctx context.Context, c Change) error {
	if c.Time.IsZero() {
		c.Time = time.Now()
	}
	if len(c.Details) == 0 {
		c.Details = json.RawMessage("{}")
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO change_log (time, action, target, details, result, message) VALUES (?, ?, ?, ?, ?, ?)`,
		c.Time.Unix(), c.Action, c.Target, string(c.Details), c.Result, c.Message)
	return err
}

// ListChanges returns one page of the change log, newest first, and the total number of entries.
func (s *Store) ListChanges(ctx context.Context, limit, offset int) ([]Change, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM change_log`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, time, action, target, details, result, message FROM change_log ORDER BY id DESC LIMIT ? OFFSET ?`,
		limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	changes := []Change{}
	for rows.Next() {
		var c Change
		var ts int64
		var details string
		if err := rows.Scan(&c.ID, &ts, &c.Action, &c.Target, &details, &c.Result, &c.Message); err != nil {
			return nil, 0, err
		}
		c.Time = time.Unix(ts, 0).UTC()
		c.Details = json.RawMessage(details)
		changes = append(changes, c)
	}
	return changes, total, rows.Err()
}
```

`internal/store/sessions.go`:
```go
package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

func (s *Store) CreateSession(ctx context.Context, tokenHash string, expires time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, expires_at) VALUES (?, ?)`, tokenHash, expires.Unix())
	return err
}

func (s *Store) SessionValid(ctx context.Context, tokenHash string, now time.Time) (bool, error) {
	var expires int64
	err := s.db.QueryRowContext(ctx, `SELECT expires_at FROM sessions WHERE token_hash = ?`, tokenHash).Scan(&expires)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return now.Unix() < expires, nil
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) PurgeExpiredSessions(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.Unix())
	return err
}
```

- [ ] **Step 5: Run the tests to see them pass**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/store/`
Expected: `ok  	ipam/internal/store`

- [ ] **Step 6: Commit**

```bash
git add go.mod go.sum internal/store
git commit -F- <<'EOF'
feat(store): SQLite schema and data access

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---
### Task 4: Kea API client

**Files:**
- Create: `internal/kea/client.go`, `internal/kea/types.go`, `internal/kea/commands.go`, `internal/kea/subnets.go`
- Test: `internal/kea/client_test.go`

**Interfaces:**
- Produces (package `kea`):
  ```go
  const ResultSuccess, ResultError, ResultUnsupported, ResultEmpty = 0, 1, 2, 3
  var ErrNotFound error
  type Error struct { Command string; Result int; Text string }   // *Error for results 1 and 2
  func IsUnsupported(err error) bool

  type Client struct{ /* unexported */ }
  func New(url, user, pass, service string, timeout time.Duration) *Client

  type Lease struct { IPAddress, HWAddress, Hostname string; SubnetID, ValidLft, CLTT int64; State int }
  func (l Lease) Expires() time.Time
  func (l Lease) Active(now time.Time) bool

  type Reservation struct { SubnetID int64; HWAddress, ClientID, DUID, CircuitID, FlexID, IPAddress, Hostname string /* + unexported extra fields */ }
  func (r Reservation) Identifier() (typ, value string)

  type Pool struct { Start, End netip.Addr }       // json: start end
  func (p Pool) Contains(a netip.Addr) bool
  type Subnet struct { ID int64; CIDR string; Pools []Pool }   // json: id cidr pools

  func (c *Client) Version(ctx) (string, error)
  func (c *Client) Leases(ctx) ([]Lease, error)
  func (c *Client) Reservations(ctx, subnetID int64) ([]Reservation, error)
  func (c *Client) GetReservation(ctx, subnetID int64, hw string) (*Reservation, error)  // nil, nil if missing
  func (c *Client) AddReservation(ctx, r Reservation) error        // operation-target memory
  func (c *Client) UpdateReservation(ctx, r Reservation) error     // operation-target memory
  func (c *Client) DeleteReservation(ctx, subnetID int64, hw string) error  // ErrNotFound if missing
  func (c *Client) ConfigGet(ctx) (json.RawMessage, error)
  func (c *Client) ConfigWrite(ctx) error
  func (c *Client) Subnets(ctx) ([]Subnet, error)
  ```

- [ ] **Step 1: Write the failing tests**

`internal/kea/client_test.go`:
```go
package kea

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

type request struct {
	Command   string          `json:"command"`
	Service   []string        `json:"service"`
	Arguments json.RawMessage `json:"arguments"`
}

// fakeKea answers every request with reply(req). It records requests and checks auth and content type.
func fakeKea(t *testing.T, service string, reply func(req request) (int, string)) (*Client, *[]request) {
	t.Helper()
	var got []request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "ipam" || pass != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{ "result": 401, "text": "Unauthorized" }`)
			return
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("content type %q", r.Header.Get("Content-Type"))
		}
		var req request
		json.NewDecoder(r.Body).Decode(&req)
		got = append(got, req)
		status, body := reply(req)
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL+"/", "ipam", "secret", service, 2*time.Second), &got
}

func ok(body string) func(request) (int, string) {
	return func(request) (int, string) { return 200, body }
}

func TestVersionArrayResponse(t *testing.T) {
	c, reqs := fakeKea(t, "", ok(`[ { "arguments": { "extended": "x" }, "result": 0, "text": "3.2.1" } ]`))
	v, err := c.Version(ctx)
	if err != nil || v != "3.2.1" {
		t.Fatalf("got %q, %v", v, err)
	}
	if (*reqs)[0].Command != "version-get" || (*reqs)[0].Service != nil {
		t.Fatalf("request: %+v", (*reqs)[0])
	}
}

func TestObjectResponseAndService(t *testing.T) {
	c, reqs := fakeKea(t, "dhcp4", ok(`{ "result": 0, "text": "2.6.3" }`))
	if v, err := c.Version(ctx); err != nil || v != "2.6.3" {
		t.Fatalf("got %q, %v", v, err)
	}
	if s := (*reqs)[0].Service; len(s) != 1 || s[0] != "dhcp4" {
		t.Fatalf("service not sent: %+v", s)
	}
}

func TestAuthFailure(t *testing.T) {
	c, _ := fakeKea(t, "", ok(`[]`))
	c.pass = "wrong"
	_, err := c.Version(ctx)
	if err == nil || !strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("want auth error, got %v", err)
	}
}

func TestResultErrors(t *testing.T) {
	c, _ := fakeKea(t, "", ok(`[ { "result": 2, "text": "'reservation-update' command not supported." } ]`))
	err := c.UpdateReservation(ctx, Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:ff"})
	var ke *Error
	if !errors.As(err, &ke) || ke.Result != ResultUnsupported || !IsUnsupported(err) {
		t.Fatalf("want unsupported *Error, got %v", err)
	}
	c2, _ := fakeKea(t, "", ok(`[ { "result": 1, "text": "IPv4 subnet with ID of '77' is not configured" } ]`))
	_, err = c2.Reservations(ctx, 77)
	if !errors.As(err, &ke) || ke.Result != ResultError || IsUnsupported(err) || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("want error result 1, got %v", err)
	}
}

func TestLeases(t *testing.T) {
	c, _ := fakeKea(t, "", ok(`[ { "arguments": { "leases": [ { "cltt": 1798491922, "hostname": "laptop", "hw-address": "aa:bb:cc:00:00:03", "ip-address": "10.89.0.150", "state": 0, "subnet-id": 1, "valid-lft": 7200 } ] }, "result": 0, "text": "1 IPv4 lease(s) found." } ]`))
	leases, err := c.Leases(ctx)
	if err != nil || len(leases) != 1 {
		t.Fatalf("got %+v, %v", leases, err)
	}
	l := leases[0]
	if l.IPAddress != "10.89.0.150" || l.HWAddress != "aa:bb:cc:00:00:03" || l.SubnetID != 1 || l.Hostname != "laptop" {
		t.Fatalf("decoded wrong: %+v", l)
	}
	exp := time.Unix(1798491922+7200, 0).UTC()
	if !l.Expires().Equal(exp) || !l.Active(exp.Add(-time.Second)) || l.Active(exp) {
		t.Fatalf("expiry wrong: %v", l.Expires())
	}
	if (Lease{State: 1, CLTT: 1798491922, ValidLft: 7200}).Active(exp.Add(-time.Hour)) {
		t.Fatal("declined lease (state 1) must not be active")
	}
}

func TestLeasesEmpty(t *testing.T) {
	c, _ := fakeKea(t, "", ok(`[ { "result": 3, "text": "0 IPv4 lease(s) found." } ]`))
	leases, err := c.Leases(ctx)
	if err != nil || len(leases) != 0 {
		t.Fatalf("got %+v, %v", leases, err)
	}
}

func TestReservationsAndIdentifiers(t *testing.T) {
	c, reqs := fakeKea(t, "", ok(`[ { "arguments": { "hosts": [
		{ "boot-file-name": "", "client-classes": [ ], "hostname": "nas", "hw-address": "aa:bb:cc:00:00:01", "ip-address": "10.89.0.10", "option-data": [ { "name": "domain-name-servers", "data": "10.89.0.53" } ], "subnet-id": 1 },
		{ "client-id": "01aabbcc000009", "ip-address": "10.89.0.30", "hostname": "printer", "subnet-id": 1 } ] }, "result": 0, "text": "2 IPv4 host(s) found." } ]`))
	rs, err := c.Reservations(ctx, 1)
	if err != nil || len(rs) != 2 {
		t.Fatalf("got %+v, %v", rs, err)
	}
	if string((*reqs)[0].Arguments) != `{"subnet-id":1}` {
		t.Fatalf("arguments: %s", (*reqs)[0].Arguments)
	}
	if typ, v := rs[0].Identifier(); typ != "hw-address" || v != "aa:bb:cc:00:00:01" {
		t.Fatalf("identifier 0: %s %s", typ, v)
	}
	if typ, v := rs[1].Identifier(); typ != "client-id" || v != "01aabbcc000009" || rs[1].HWAddress != "" {
		t.Fatalf("identifier 1: %s %s", typ, v)
	}
}

// Review focus 1: fields the app doesn't manage must survive a get → update round trip.
func TestReservationRoundTripKeepsExtraFields(t *testing.T) {
	var r Reservation
	in := `{ "boot-file-name": "", "client-classes": [ "voip" ], "hostname": "nas", "hw-address": "aa:bb:cc:00:00:01", "ip-address": "10.89.0.10", "option-data": [ { "name": "domain-name-servers", "data": "10.89.0.53" } ], "subnet-id": 1 }`
	if err := json.Unmarshal([]byte(in), &r); err != nil {
		t.Fatal(err)
	}
	r.IPAddress = "10.89.0.15"
	r.Hostname = ""
	out, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.Unmarshal(out, &m)
	if m["ip-address"] != "10.89.0.15" || m["hostname"] != "" || m["hw-address"] != "aa:bb:cc:00:00:01" || m["subnet-id"] != float64(1) {
		t.Fatalf("known fields wrong: %s", out)
	}
	if _, ok := m["option-data"]; !ok {
		t.Fatalf("option-data lost: %s", out)
	}
	if cc, _ := m["client-classes"].([]any); len(cc) != 1 || cc[0] != "voip" {
		t.Fatalf("client-classes lost: %s", out)
	}
}

func TestGetReservation(t *testing.T) {
	c, reqs := fakeKea(t, "", ok(`[ { "arguments": { "hostname": "new2", "hw-address": "aa:bb:cc:00:00:02", "ip-address": "10.89.0.12", "subnet-id": 1 }, "result": 0, "text": "Host found." } ]`))
	r, err := c.GetReservation(ctx, 1, "aa:bb:cc:00:00:02")
	if err != nil || r == nil || r.IPAddress != "10.89.0.12" {
		t.Fatalf("got %+v, %v", r, err)
	}
	var args map[string]any
	json.Unmarshal((*reqs)[0].Arguments, &args)
	if args["identifier-type"] != "hw-address" || args["identifier"] != "aa:bb:cc:00:00:02" || args["subnet-id"] != float64(1) {
		t.Fatalf("args: %v", args)
	}
	c2, _ := fakeKea(t, "", ok(`[ { "result": 3, "text": "Host not found." } ]`))
	r, err = c2.GetReservation(ctx, 1, "aa:bb:cc:00:00:99")
	if err != nil || r != nil {
		t.Fatalf("missing: want nil, nil; got %+v, %v", r, err)
	}
}

func TestAddUpdateDeleteSendMemoryTarget(t *testing.T) {
	c, reqs := fakeKea(t, "", ok(`[ { "result": 0, "text": "Host added." } ]`))
	r := Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:00:00:02", IPAddress: "10.89.0.11", Hostname: "new"}
	if err := c.AddReservation(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := c.UpdateReservation(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteReservation(ctx, 1, "aa:bb:cc:00:00:02"); err != nil {
		t.Fatal(err)
	}
	want := []string{"reservation-add", "reservation-update", "reservation-del"}
	for i, req := range *reqs {
		var args map[string]any
		json.Unmarshal(req.Arguments, &args)
		if req.Command != want[i] || args["operation-target"] != "memory" {
			t.Fatalf("request %d: %s %s", i, req.Command, req.Arguments)
		}
	}
	var add struct {
		Reservation map[string]any `json:"reservation"`
	}
	json.Unmarshal((*reqs)[0].Arguments, &add)
	if add.Reservation["ip-address"] != "10.89.0.11" || add.Reservation["hostname"] != "new" {
		t.Fatalf("reservation body: %v", add.Reservation)
	}
}

func TestDeleteMissing(t *testing.T) {
	c, _ := fakeKea(t, "", ok(`[ { "result": 3, "text": "Host not deleted (not found)." } ]`))
	if err := c.DeleteReservation(ctx, 1, "aa:bb:cc:00:00:99"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestConfigWriteAndGet(t *testing.T) {
	c, reqs := fakeKea(t, "", func(req request) (int, string) {
		if req.Command == "config-get" {
			return 200, `[ { "arguments": { "Dhcp4": { "subnet4": [] }, "hash": "abc" }, "result": 0 } ]`
		}
		return 200, `[ { "arguments": { "filename": "/etc/kea/kea-dhcp4.conf", "size": 4433 }, "result": 0, "text": "Configuration written" } ]`
	})
	if err := c.ConfigWrite(ctx); err != nil {
		t.Fatal(err)
	}
	if (*reqs)[0].Arguments != nil {
		t.Fatalf("config-write must not send a filename: %s", (*reqs)[0].Arguments)
	}
	cfg, err := c.ConfigGet(ctx)
	if err != nil || !strings.Contains(string(cfg), `"Dhcp4"`) {
		t.Fatalf("config-get: %s, %v", cfg, err)
	}
}

func TestSubnets(t *testing.T) {
	c, _ := fakeKea(t, "", ok(`[ { "arguments": { "Dhcp4": {
		"subnet4": [
			{ "id": 1, "subnet": "10.89.0.0/24", "pools": [ { "pool": "10.89.0.100-10.89.0.200" }, { "pool": "10.89.0.210 - 10.89.0.220" } ] },
			{ "id": 2, "subnet": "10.89.1.0/24" } ],
		"shared-networks": [ { "name": "x", "subnet4": [ { "id": 3, "subnet": "10.89.2.0/24", "pools": [ { "pool": "10.89.2.128/25" } ] } ] } ] } }, "result": 0 } ]`))
	subs, err := c.Subnets(ctx)
	if err != nil || len(subs) != 3 {
		t.Fatalf("got %+v, %v", subs, err)
	}
	if subs[0].ID != 1 || subs[0].CIDR != "10.89.0.0/24" || len(subs[0].Pools) != 2 {
		t.Fatalf("subnet 1: %+v", subs[0])
	}
	p := subs[0].Pools[1]
	if p.Start.String() != "10.89.0.210" || p.End.String() != "10.89.0.220" {
		t.Fatalf("spaced pool: %+v", p)
	}
	cidrPool := subs[2].Pools[0]
	if cidrPool.Start.String() != "10.89.2.128" || cidrPool.End.String() != "10.89.2.255" {
		t.Fatalf("cidr pool: %+v", cidrPool)
	}
	if !cidrPool.Contains(netip.MustParseAddr("10.89.2.200")) || cidrPool.Contains(netip.MustParseAddr("10.89.2.1")) {
		t.Fatal("Contains wrong")
	}
}

func TestTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	defer srv.Close()
	c := New(srv.URL, "ipam", "secret", "", 50*time.Millisecond)
	if _, err := c.Version(ctx); err == nil {
		t.Fatal("expected timeout error")
	}
}
```

- [ ] **Step 2: Run the tests to see them fail**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/kea/`
Expected: FAIL, `undefined: New` (and others).

- [ ] **Step 3: Implement**

`internal/kea/client.go`:
```go
// Package kea is a small client for the Kea DHCPv4 control API over HTTP.
package kea

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	ResultSuccess     = 0
	ResultError       = 1
	ResultUnsupported = 2
	ResultEmpty       = 3
)

var ErrNotFound = errors.New("kea: not found")

// Error is a Kea response with result 1 (error) or 2 (command not supported).
type Error struct {
	Command string
	Result  int
	Text    string
}

func (e *Error) Error() string {
	return fmt.Sprintf("kea %s: %s (result %d)", e.Command, e.Text, e.Result)
}

func IsUnsupported(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Result == ResultUnsupported
}

type Client struct {
	url, user, pass, service string
	http                     *http.Client
}

// New creates a client. service is "" when talking to kea-dhcp4's own HTTP listener, or "dhcp4" for kea-ctrl-agent.
func New(url, user, pass, service string, timeout time.Duration) *Client {
	return &Client{url: url, user: user, pass: pass, service: service, http: &http.Client{Timeout: timeout}}
}

type response struct {
	Result    int             `json:"result"`
	Text      string          `json:"text"`
	Arguments json.RawMessage `json:"arguments"`
}

// call sends one command. Results 0 and 3 return the response; other results return *Error.
func (c *Client) call(ctx context.Context, command string, args any) (*response, error) {
	req := map[string]any{"command": command}
	if args != nil {
		req["arguments"] = args
	}
	if c.service != "" {
		req["service"] = []string{c.service}
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.SetBasicAuth(c.user, c.pass)
	resp, err := c.http.Do(hreq)
	if err != nil {
		return nil, fmt.Errorf("kea %s: %w", command, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("kea %s: read response: %w", command, err)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("kea %s: authentication failed (check KEA_USER and KEA_PASSWORD)", command)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kea %s: HTTP %d: %s", command, resp.StatusCode, snippet(raw))
	}
	r, err := decodeResponse(raw)
	if err != nil {
		return nil, fmt.Errorf("kea %s: %w", command, err)
	}
	if r.Result != ResultSuccess && r.Result != ResultEmpty {
		return nil, &Error{Command: command, Result: r.Result, Text: r.Text}
	}
	return r, nil
}

// decodeResponse accepts the array form Kea's HTTP listeners send, and a single object.
func decodeResponse(raw []byte) (*response, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '[' {
		var arr []response
		if err := json.Unmarshal(raw, &arr); err != nil {
			return nil, fmt.Errorf("decode response: %w", err)
		}
		if len(arr) == 0 {
			return nil, errors.New("empty response")
		}
		return &arr[0], nil
	}
	var r response
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &r, nil
}

func snippet(b []byte) string {
	s := string(bytes.TrimSpace(b))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}
```

`internal/kea/types.go`:
```go
package kea

import (
	"encoding/json"
	"time"
)

type Lease struct {
	IPAddress string `json:"ip-address"`
	HWAddress string `json:"hw-address"`
	Hostname  string `json:"hostname"`
	SubnetID  int64  `json:"subnet-id"`
	ValidLft  int64  `json:"valid-lft"`
	CLTT      int64  `json:"cltt"`
	State     int    `json:"state"`
}

func (l Lease) Expires() time.Time { return time.Unix(l.CLTT+l.ValidLft, 0).UTC() }

// Active reports whether the lease is in the default state (0) and not yet expired.
func (l Lease) Active(now time.Time) bool { return l.State == 0 && l.Expires().After(now) }

// Reservation is one Kea host reservation. Fields the app doesn't manage
// (option-data, client-classes, next-server, ...) are kept in extra so that an
// update sends them back unchanged.
type Reservation struct {
	SubnetID  int64
	HWAddress string
	ClientID  string
	DUID      string
	CircuitID string
	FlexID    string
	IPAddress string
	Hostname  string
	extra     map[string]json.RawMessage
}

var reservationKeys = []string{"subnet-id", "hw-address", "client-id", "duid", "circuit-id", "flex-id", "ip-address", "hostname"}

func (r *Reservation) UnmarshalJSON(b []byte) error {
	var known struct {
		SubnetID  int64  `json:"subnet-id"`
		HWAddress string `json:"hw-address"`
		ClientID  string `json:"client-id"`
		DUID      string `json:"duid"`
		CircuitID string `json:"circuit-id"`
		FlexID    string `json:"flex-id"`
		IPAddress string `json:"ip-address"`
		Hostname  string `json:"hostname"`
	}
	if err := json.Unmarshal(b, &known); err != nil {
		return err
	}
	var extra map[string]json.RawMessage
	if err := json.Unmarshal(b, &extra); err != nil {
		return err
	}
	for _, k := range reservationKeys {
		delete(extra, k)
	}
	*r = Reservation{
		SubnetID: known.SubnetID, HWAddress: known.HWAddress, ClientID: known.ClientID, DUID: known.DUID,
		CircuitID: known.CircuitID, FlexID: known.FlexID, IPAddress: known.IPAddress, Hostname: known.Hostname,
		extra: extra,
	}
	return nil
}

func (r Reservation) MarshalJSON() ([]byte, error) {
	m := make(map[string]any, len(r.extra)+8)
	for k, v := range r.extra {
		m[k] = v
	}
	m["subnet-id"] = r.SubnetID
	for k, v := range map[string]string{
		"hw-address": r.HWAddress, "client-id": r.ClientID, "duid": r.DUID,
		"circuit-id": r.CircuitID, "flex-id": r.FlexID, "ip-address": r.IPAddress,
	} {
		if v != "" {
			m[k] = v
		}
	}
	m["hostname"] = r.Hostname
	return json.Marshal(m)
}

// Identifier returns the identifier Kea matches this reservation by.
func (r Reservation) Identifier() (typ, value string) {
	switch {
	case r.HWAddress != "":
		return "hw-address", r.HWAddress
	case r.ClientID != "":
		return "client-id", r.ClientID
	case r.DUID != "":
		return "duid", r.DUID
	case r.CircuitID != "":
		return "circuit-id", r.CircuitID
	case r.FlexID != "":
		return "flex-id", r.FlexID
	}
	return "", ""
}
```

`internal/kea/commands.go`:
```go
package kea

import (
	"context"
	"encoding/json"
	"fmt"
)

func (c *Client) Version(ctx context.Context) (string, error) {
	r, err := c.call(ctx, "version-get", nil)
	if err != nil {
		return "", err
	}
	return r.Text, nil
}

func (c *Client) Leases(ctx context.Context) ([]Lease, error) {
	r, err := c.call(ctx, "lease4-get-all", nil)
	if err != nil {
		return nil, err
	}
	if r.Result == ResultEmpty {
		return []Lease{}, nil
	}
	var a struct {
		Leases []Lease `json:"leases"`
	}
	if err := json.Unmarshal(r.Arguments, &a); err != nil {
		return nil, fmt.Errorf("kea lease4-get-all: decode: %w", err)
	}
	return a.Leases, nil
}

func (c *Client) Reservations(ctx context.Context, subnetID int64) ([]Reservation, error) {
	r, err := c.call(ctx, "reservation-get-all", map[string]any{"subnet-id": subnetID})
	if err != nil {
		return nil, err
	}
	if r.Result == ResultEmpty {
		return []Reservation{}, nil
	}
	var a struct {
		Hosts []Reservation `json:"hosts"`
	}
	if err := json.Unmarshal(r.Arguments, &a); err != nil {
		return nil, fmt.Errorf("kea reservation-get-all: decode: %w", err)
	}
	return a.Hosts, nil
}

func hostKey(subnetID int64, hw string) map[string]any {
	return map[string]any{"subnet-id": subnetID, "identifier-type": "hw-address", "identifier": hw}
}

// GetReservation returns the reservation for a MAC address, or nil if there is none.
func (c *Client) GetReservation(ctx context.Context, subnetID int64, hw string) (*Reservation, error) {
	r, err := c.call(ctx, "reservation-get", hostKey(subnetID, hw))
	if err != nil {
		return nil, err
	}
	if r.Result == ResultEmpty {
		return nil, nil
	}
	var res Reservation
	if err := json.Unmarshal(r.Arguments, &res); err != nil {
		return nil, fmt.Errorf("kea reservation-get: decode: %w", err)
	}
	return &res, nil
}

func (c *Client) AddReservation(ctx context.Context, res Reservation) error {
	_, err := c.call(ctx, "reservation-add", map[string]any{"reservation": res, "operation-target": "memory"})
	return err
}

func (c *Client) UpdateReservation(ctx context.Context, res Reservation) error {
	_, err := c.call(ctx, "reservation-update", map[string]any{"reservation": res, "operation-target": "memory"})
	return err
}

func (c *Client) DeleteReservation(ctx context.Context, subnetID int64, hw string) error {
	args := hostKey(subnetID, hw)
	args["operation-target"] = "memory"
	r, err := c.call(ctx, "reservation-del", args)
	if err != nil {
		return err
	}
	if r.Result == ResultEmpty {
		return fmt.Errorf("reservation %s in subnet %d: %w", hw, subnetID, ErrNotFound)
	}
	return nil
}

func (c *Client) ConfigGet(ctx context.Context) (json.RawMessage, error) {
	r, err := c.call(ctx, "config-get", nil)
	if err != nil {
		return nil, err
	}
	return r.Arguments, nil
}

// ConfigWrite saves Kea's running configuration to the file it was started with.
func (c *Client) ConfigWrite(ctx context.Context) error {
	_, err := c.call(ctx, "config-write", nil)
	return err
}
```

`internal/kea/subnets.go`:
```go
package kea

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
)

type Pool struct {
	Start netip.Addr `json:"start"`
	End   netip.Addr `json:"end"`
}

func (p Pool) Contains(a netip.Addr) bool { return p.Start.Compare(a) <= 0 && a.Compare(p.End) <= 0 }

type Subnet struct {
	ID    int64  `json:"id"`
	CIDR  string `json:"cidr"`
	Pools []Pool `json:"pools"`
}

// Subnets lists Kea's IPv4 subnets (including those inside shared networks) from config-get.
func (c *Client) Subnets(ctx context.Context) ([]Subnet, error) {
	cfg, err := c.ConfigGet(ctx)
	if err != nil {
		return nil, err
	}
	return parseSubnets(cfg)
}

type rawSubnet struct {
	ID     int64  `json:"id"`
	Subnet string `json:"subnet"`
	Pools  []struct {
		Pool string `json:"pool"`
	} `json:"pools"`
}

func parseSubnets(cfg json.RawMessage) ([]Subnet, error) {
	var doc struct {
		Dhcp4 struct {
			Subnet4        []rawSubnet `json:"subnet4"`
			SharedNetworks []struct {
				Subnet4 []rawSubnet `json:"subnet4"`
			} `json:"shared-networks"`
		} `json:"Dhcp4"`
	}
	if err := json.Unmarshal(cfg, &doc); err != nil {
		return nil, fmt.Errorf("kea config-get: decode subnets: %w", err)
	}
	raws := doc.Dhcp4.Subnet4
	for _, sn := range doc.Dhcp4.SharedNetworks {
		raws = append(raws, sn.Subnet4...)
	}
	subs := make([]Subnet, 0, len(raws))
	for _, r := range raws {
		s := Subnet{ID: r.ID, CIDR: r.Subnet, Pools: []Pool{}}
		for _, p := range r.Pools {
			pool, err := parsePool(p.Pool)
			if err != nil {
				return nil, fmt.Errorf("kea subnet %d: %w", r.ID, err)
			}
			s.Pools = append(s.Pools, pool)
		}
		subs = append(subs, s)
	}
	return subs, nil
}

// parsePool accepts "a-b", "a - b" and CIDR notation.
func parsePool(s string) (Pool, error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return Pool{}, fmt.Errorf("bad pool %q: %w", s, err)
		}
		p = p.Masked()
		start := p.Addr()
		end := start
		for i := 0; i < (1<<(32-p.Bits()))-1; i++ {
			end = end.Next()
		}
		return Pool{Start: start, End: end}, nil
	}
	a, b, found := strings.Cut(s, "-")
	if !found {
		return Pool{}, fmt.Errorf("bad pool %q", s)
	}
	start, err1 := netip.ParseAddr(strings.TrimSpace(a))
	end, err2 := netip.ParseAddr(strings.TrimSpace(b))
	if err1 != nil || err2 != nil {
		return Pool{}, fmt.Errorf("bad pool %q", s)
	}
	return Pool{Start: start, End: end}, nil
}
```

- [ ] **Step 4: Run the tests to see them pass**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/kea/`
Expected: `ok  	ipam/internal/kea`

- [ ] **Step 5: Commit**

```bash
git add internal/kea
git commit -F- <<'EOF'
feat(kea): control API client for leases, reservations and config

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---

### Task 5: AdGuard Home API client

**Files:**
- Create: `internal/adguard/client.go`
- Test: `internal/adguard/client_test.go`

**Interfaces:**
- Produces (package `adguard`):
  ```go
  type Rewrite struct { Domain, Answer string; Enabled *bool }   // json: domain answer enabled(omitempty)
  type HTTPError struct { Op string; Status int; Body string }
  type Client struct{ /* unexported */ }
  func New(baseURL, user, pass string, timeout time.Duration) *Client
  func (c *Client) Status(ctx) (string, error)                 // returns version
  func (c *Client) ListRewrites(ctx) ([]Rewrite, error)        // never nil
  func (c *Client) AddRewrite(ctx, r Rewrite) error
  func (c *Client) DeleteRewrite(ctx, r Rewrite) error
  func (c *Client) UpdateRewrite(ctx, old, new Rewrite) error  // falls back to delete+add on HTTP 404/405
  ```

- [ ] **Step 1: Write the failing tests**

`internal/adguard/client_test.go`:
```go
package adguard

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

type call struct {
	Method, Path, Body string
}

func fakeAdGuard(t *testing.T, handle func(c call) (int, string)) (*Client, *[]call) {
	t.Helper()
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "admin" || p != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		b, _ := io.ReadAll(r.Body)
		c := call{r.Method, r.URL.Path, string(b)}
		calls = append(calls, c)
		status, body := handle(c)
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL+"/", "admin", "secret", 2*time.Second), &calls
}

func TestStatus(t *testing.T) {
	c, calls := fakeAdGuard(t, func(call) (int, string) { return 200, `{"version":"v1.0.3","running":true}` })
	v, err := c.Status(ctx)
	if err != nil || v != "v1.0.3" {
		t.Fatalf("got %q, %v", v, err)
	}
	if (*calls)[0].Path != "/control/status" {
		t.Fatalf("path %s", (*calls)[0].Path)
	}
}

func TestAuthFailure(t *testing.T) {
	c, _ := fakeAdGuard(t, func(call) (int, string) { return 200, "" })
	c.pass = "wrong"
	_, err := c.Status(ctx)
	if err == nil || !strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("want auth error, got %v", err)
	}
}

func TestListRewrites(t *testing.T) {
	c, _ := fakeAdGuard(t, func(call) (int, string) {
		return 200, `[{"domain":"nas.lan","answer":"10.89.0.20","enabled":true},{"domain":"*.dev.lan","answer":"proxy.lan"}]`
	})
	rws, err := c.ListRewrites(ctx)
	if err != nil || len(rws) != 2 || rws[0].Domain != "nas.lan" || rws[0].Enabled == nil || !*rws[0].Enabled || rws[1].Enabled != nil {
		t.Fatalf("got %+v, %v", rws, err)
	}
	c2, _ := fakeAdGuard(t, func(call) (int, string) { return 200, `null` })
	rws, err = c2.ListRewrites(ctx)
	if err != nil || rws == nil || len(rws) != 0 {
		t.Fatalf("null list: got %#v, %v", rws, err)
	}
}

func TestAddAndDelete(t *testing.T) {
	c, calls := fakeAdGuard(t, func(call) (int, string) { return 200, "" })
	if err := c.AddRewrite(ctx, Rewrite{Domain: "nas.lan", Answer: "10.89.0.20"}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteRewrite(ctx, Rewrite{Domain: "nas.lan", Answer: "10.89.0.20"}); err != nil {
		t.Fatal(err)
	}
	got := *calls
	if got[0].Method != "POST" || got[0].Path != "/control/rewrite/add" || got[0].Body != `{"domain":"nas.lan","answer":"10.89.0.20"}` {
		t.Fatalf("add: %+v", got[0])
	}
	if got[1].Method != "POST" || got[1].Path != "/control/rewrite/delete" {
		t.Fatalf("delete: %+v", got[1])
	}
}

func TestUpdate(t *testing.T) {
	c, calls := fakeAdGuard(t, func(call) (int, string) { return 200, "" })
	err := c.UpdateRewrite(ctx, Rewrite{Domain: "nas.lan", Answer: "10.89.0.20"}, Rewrite{Domain: "nas.lan", Answer: "10.89.0.21"})
	if err != nil {
		t.Fatal(err)
	}
	var body struct{ Target, Update Rewrite }
	json.Unmarshal([]byte((*calls)[0].Body), &body)
	if (*calls)[0].Method != "PUT" || (*calls)[0].Path != "/control/rewrite/update" || body.Target.Answer != "10.89.0.20" || body.Update.Answer != "10.89.0.21" {
		t.Fatalf("update: %+v", (*calls)[0])
	}
}

func TestUpdateFallsBackToDeleteAdd(t *testing.T) {
	c, calls := fakeAdGuard(t, func(c call) (int, string) {
		if c.Path == "/control/rewrite/update" {
			return 404, "not found"
		}
		return 200, ""
	})
	err := c.UpdateRewrite(ctx, Rewrite{Domain: "nas.lan", Answer: "10.89.0.20"}, Rewrite{Domain: "nas.lan", Answer: "10.89.0.21"})
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{}
	for _, cl := range *calls {
		paths = append(paths, cl.Path)
	}
	if strings.Join(paths, ",") != "/control/rewrite/update,/control/rewrite/delete,/control/rewrite/add" {
		t.Fatalf("calls: %v", paths)
	}
}

func TestUpdateFallbackRestoresOldOnAddFailure(t *testing.T) {
	adds := 0
	c, calls := fakeAdGuard(t, func(c call) (int, string) {
		switch c.Path {
		case "/control/rewrite/update":
			return 405, ""
		case "/control/rewrite/add":
			adds++
			if adds == 1 {
				return 400, "bad answer"
			}
		}
		return 200, ""
	})
	err := c.UpdateRewrite(ctx, Rewrite{Domain: "nas.lan", Answer: "10.89.0.20"}, Rewrite{Domain: "nas.lan", Answer: "bad answer"})
	if err == nil {
		t.Fatal("expected error")
	}
	last := (*calls)[len(*calls)-1]
	if last.Path != "/control/rewrite/add" || !strings.Contains(last.Body, "10.89.0.20") {
		t.Fatalf("old rewrite not restored: %+v", last)
	}
}

func TestHTTPErrorIncludesBody(t *testing.T) {
	c, _ := fakeAdGuard(t, func(call) (int, string) { return 400, "invalid domain" })
	err := c.AddRewrite(ctx, Rewrite{Domain: "bad domain", Answer: "1.2.3.4"})
	if err == nil || !strings.Contains(err.Error(), "invalid domain") || !strings.Contains(err.Error(), "400") {
		t.Fatalf("got %v", err)
	}
}
```

- [ ] **Step 2: Run the tests to see them fail**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/adguard/`
Expected: FAIL, `undefined: New`.

- [ ] **Step 3: Implement**

`internal/adguard/client.go`:
```go
// Package adguard is a small client for the AdGuard Home DNS rewrite API.
package adguard

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Rewrite struct {
	Domain  string `json:"domain"`
	Answer  string `json:"answer"`
	Enabled *bool  `json:"enabled,omitempty"`
}

type HTTPError struct {
	Op     string
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("adguard %s: HTTP %d", e.Op, e.Status)
	}
	return fmt.Sprintf("adguard %s: HTTP %d: %s", e.Op, e.Status, e.Body)
}

type Client struct {
	base, user, pass string
	http             *http.Client
}

func New(baseURL, user, pass string, timeout time.Duration) *Client {
	return &Client{base: strings.TrimRight(baseURL, "/"), user: user, pass: pass, http: &http.Client{Timeout: timeout}}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.SetBasicAuth(c.user, c.pass)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("adguard %s: %w", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("adguard %s: read response: %w", path, err)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("adguard %s: authentication failed (check ADGUARD_USER and ADGUARD_PASSWORD)", path)
	}
	if resp.StatusCode/100 != 2 {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
		return &HTTPError{Op: path, Status: resp.StatusCode, Body: msg}
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("adguard %s: decode: %w", path, err)
		}
	}
	return nil
}

func (c *Client) Status(ctx context.Context) (string, error) {
	var s struct {
		Version string `json:"version"`
	}
	if err := c.do(ctx, http.MethodGet, "/control/status", nil, &s); err != nil {
		return "", err
	}
	return s.Version, nil
}

func (c *Client) ListRewrites(ctx context.Context) ([]Rewrite, error) {
	var rws []Rewrite
	if err := c.do(ctx, http.MethodGet, "/control/rewrite/list", nil, &rws); err != nil {
		return nil, err
	}
	if rws == nil {
		rws = []Rewrite{}
	}
	return rws, nil
}

func (c *Client) AddRewrite(ctx context.Context, r Rewrite) error {
	return c.do(ctx, http.MethodPost, "/control/rewrite/add", r, nil)
}

func (c *Client) DeleteRewrite(ctx context.Context, r Rewrite) error {
	return c.do(ctx, http.MethodPost, "/control/rewrite/delete", r, nil)
}

// UpdateRewrite replaces old with new. Older AdGuard versions have no update endpoint; then it deletes old and adds new, restoring old if the add fails.
func (c *Client) UpdateRewrite(ctx context.Context, old, new Rewrite) error {
	err := c.do(ctx, http.MethodPut, "/control/rewrite/update", map[string]Rewrite{"target": old, "update": new}, nil)
	var he *HTTPError
	if !errors.As(err, &he) || (he.Status != http.StatusNotFound && he.Status != http.StatusMethodNotAllowed) {
		return err
	}
	if err := c.DeleteRewrite(ctx, old); err != nil {
		return err
	}
	if err := c.AddRewrite(ctx, new); err != nil {
		if rerr := c.AddRewrite(ctx, old); rerr != nil {
			return fmt.Errorf("%w (restoring the old rewrite also failed: %v)", err, rerr)
		}
		return err
	}
	return nil
}
```

- [ ] **Step 4: Run the tests to see them pass**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/adguard/`
Expected: `ok  	ipam/internal/adguard`

- [ ] **Step 5: Commit**

```bash
git add internal/adguard
git commit -F- <<'EOF'
feat(adguard): DNS rewrite API client

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---

### Task 6: Ping scanner

**Files:**
- Create: `internal/scanner/scanner.go`, `internal/scanner/probing.go`
- Test: `internal/scanner/scanner_test.go`

**Interfaces:**
- Produces (package `scanner`):
  ```go
  const MinPrefixBits = 22
  var ErrTooLarge error
  type Pinger interface { Ping(ctx context.Context, ip netip.Addr, timeout time.Duration) (rtt time.Duration, ok bool, err error) }
  type Result struct { IP netip.Addr; RTT time.Duration }
  type Scanner struct { Concurrency int; Timeout time.Duration; Retries int /* + pinger */ }
  func New(p Pinger) *Scanner                     // 64, 1s, 1
  func Addresses(p netip.Prefix) []netip.Addr     // callers must limit size
  func LastAddr(p netip.Prefix) netip.Addr
  func (s *Scanner) Sweep(ctx, p netip.Prefix) ([]Result, error)  // sorted by IP
  type ProBingPinger struct{ /* privileged bool */ }
  func Detect(ctx context.Context) (Pinger, string, error)   // pinger, "privileged"/"unprivileged", error with fix hint
  ```
  `Ping` semantics: `ok=false, err=nil` means no reply; `err != nil` means the ping could not be sent (permissions, sockets) and aborts the sweep.

- [ ] **Step 1: Add pro-bing**

```bash
cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go get github.com/prometheus-community/pro-bing
```

- [ ] **Step 2: Write the failing tests**

`internal/scanner/scanner_test.go`:
```go
package scanner

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakePinger struct {
	mu       sync.Mutex
	alive    map[string]bool
	failOnce map[string]bool // first attempt gets no reply, second succeeds
	attempts map[string]int
	err      error
	inFlight atomic.Int32
	maxSeen  atomic.Int32
}

func (f *fakePinger) Ping(ctx context.Context, ip netip.Addr, timeout time.Duration) (time.Duration, bool, error) {
	n := f.inFlight.Add(1)
	defer f.inFlight.Add(-1)
	for {
		m := f.maxSeen.Load()
		if n <= m || f.maxSeen.CompareAndSwap(m, n) {
			break
		}
	}
	time.Sleep(time.Millisecond)
	if f.err != nil {
		return 0, false, f.err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.attempts == nil {
		f.attempts = map[string]int{}
	}
	f.attempts[ip.String()]++
	if f.failOnce[ip.String()] && f.attempts[ip.String()] == 1 {
		return 0, false, nil
	}
	if f.alive[ip.String()] {
		return 2 * time.Millisecond, true, nil
	}
	return 0, false, nil
}

func TestAddresses(t *testing.T) {
	a := Addresses(netip.MustParsePrefix("192.168.1.0/24"))
	if len(a) != 254 || a[0].String() != "192.168.1.1" || a[253].String() != "192.168.1.254" {
		t.Fatalf("/24: len %d first %v last %v", len(a), a[0], a[len(a)-1])
	}
	if a := Addresses(netip.MustParsePrefix("192.168.1.77/24")); a[0].String() != "192.168.1.1" {
		t.Fatalf("unmasked prefix not normalized: %v", a[0])
	}
	if a := Addresses(netip.MustParsePrefix("10.0.0.0/31")); len(a) != 2 {
		t.Fatalf("/31: %v", a)
	}
	if a := Addresses(netip.MustParsePrefix("10.0.0.5/32")); len(a) != 1 || a[0].String() != "10.0.0.5" {
		t.Fatalf("/32: %v", a)
	}
	if a := Addresses(netip.MustParsePrefix("10.0.0.0/30")); len(a) != 2 || a[0].String() != "10.0.0.1" {
		t.Fatalf("/30: %v", a)
	}
	if LastAddr(netip.MustParsePrefix("10.0.0.0/22")).String() != "10.0.3.255" {
		t.Fatal("LastAddr wrong")
	}
}

func TestSweepFindsAliveHostsSorted(t *testing.T) {
	p := &fakePinger{alive: map[string]bool{"192.168.1.20": true, "192.168.1.3": true}}
	res, err := New(p).Sweep(context.Background(), netip.MustParsePrefix("192.168.1.0/24"))
	if err != nil || len(res) != 2 {
		t.Fatalf("got %+v, %v", res, err)
	}
	if res[0].IP.String() != "192.168.1.3" || res[1].IP.String() != "192.168.1.20" || res[0].RTT != 2*time.Millisecond {
		t.Fatalf("not sorted or wrong: %+v", res)
	}
}

func TestSweepRetries(t *testing.T) {
	p := &fakePinger{alive: map[string]bool{"10.0.0.2": true}, failOnce: map[string]bool{"10.0.0.2": true}}
	res, err := New(p).Sweep(context.Background(), netip.MustParsePrefix("10.0.0.0/29"))
	if err != nil || len(res) != 1 {
		t.Fatalf("retry did not find host: %+v, %v", res, err)
	}
	if p.attempts["10.0.0.3"] != 2 {
		t.Fatalf("dead host should get 1 retry (2 attempts), got %d", p.attempts["10.0.0.3"])
	}
}

func TestSweepConcurrencyLimit(t *testing.T) {
	p := &fakePinger{}
	s := New(p)
	s.Concurrency = 8
	if _, err := s.Sweep(context.Background(), netip.MustParsePrefix("10.0.0.0/24")); err != nil {
		t.Fatal(err)
	}
	if m := p.maxSeen.Load(); m > 8 || m < 2 {
		t.Fatalf("max in flight %d, want 2..8", m)
	}
}

func TestSweepRejectsLargeAndIPv6(t *testing.T) {
	s := New(&fakePinger{})
	if _, err := s.Sweep(context.Background(), netip.MustParsePrefix("10.0.0.0/21")); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("want ErrTooLarge, got %v", err)
	}
	if _, err := s.Sweep(context.Background(), netip.MustParsePrefix("fd00::/120")); err == nil {
		t.Fatal("IPv6 must be rejected")
	}
}

func TestSweepPingErrorAbortsScan(t *testing.T) {
	p := &fakePinger{err: errors.New("socket: operation not permitted")}
	if _, err := New(p).Sweep(context.Background(), netip.MustParsePrefix("10.0.0.0/29")); err == nil {
		t.Fatal("expected error")
	}
}

func TestSweepCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New(&fakePinger{}).Sweep(ctx, netip.MustParsePrefix("10.0.0.0/24")); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}
```

- [ ] **Step 3: Run the tests to see them fail**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/scanner/`
Expected: FAIL, `undefined: Addresses` (and others).

- [ ] **Step 4: Implement**

`internal/scanner/scanner.go`:
```go
// Package scanner finds which addresses of an IPv4 subnet answer ping.
package scanner

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// MinPrefixBits is the largest subnet that can be scanned: /22 = 1024 addresses.
const MinPrefixBits = 22

var ErrTooLarge = errors.New("subnet too large to scan: the maximum is /22 (1024 addresses)")

// Pinger sends one echo request. ok=false with err=nil means no reply. err means
// the ping could not be sent at all, which aborts the sweep.
type Pinger interface {
	Ping(ctx context.Context, ip netip.Addr, timeout time.Duration) (rtt time.Duration, ok bool, err error)
}

type Result struct {
	IP  netip.Addr
	RTT time.Duration
}

type Scanner struct {
	pinger      Pinger
	Concurrency int
	Timeout     time.Duration
	Retries     int
}

func New(p Pinger) *Scanner {
	return &Scanner{pinger: p, Concurrency: 64, Timeout: time.Second, Retries: 1}
}

// Addresses lists the host addresses of an IPv4 prefix. Network and broadcast
// addresses are left out for /30 and larger. Callers must limit the prefix size.
func Addresses(p netip.Prefix) []netip.Addr {
	p = p.Masked()
	n := 1 << (32 - p.Bits())
	out := make([]netip.Addr, 0, n)
	a := p.Addr()
	for i := 0; i < n; i++ {
		out = append(out, a)
		a = a.Next()
	}
	if p.Bits() <= 30 {
		out = out[1 : len(out)-1]
	}
	return out
}

// LastAddr returns the highest address of an IPv4 prefix (the broadcast address for /30 and larger).
func LastAddr(p netip.Prefix) netip.Addr {
	b := p.Masked().Addr().As4()
	host := uint32(1)<<(32-p.Bits()) - 1
	v := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	v |= host
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
}

// Sweep pings every host address of p and returns those that replied, sorted by IP.
func (s *Scanner) Sweep(ctx context.Context, p netip.Prefix) ([]Result, error) {
	if !p.Addr().Is4() {
		return nil, errors.New("only IPv4 subnets can be scanned")
	}
	if p.Bits() < MinPrefixBits {
		return nil, ErrTooLarge
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var (
		mu       sync.Mutex
		results  []Result
		firstErr error
		wg       sync.WaitGroup
	)
	sem := make(chan struct{}, max(1, s.Concurrency))
	for _, a := range Addresses(p) {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(a netip.Addr) {
			defer wg.Done()
			defer func() { <-sem }()
			for attempt := 0; attempt <= s.Retries; attempt++ {
				rtt, ok, err := s.pinger.Ping(ctx, a, s.Timeout)
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					return
				}
				if ok {
					mu.Lock()
					results = append(results, Result{IP: a, RTT: rtt})
					mu.Unlock()
					return
				}
			}
		}(a)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if firstErr != nil {
		return nil, fmt.Errorf("ping: %w", firstErr)
	}
	slices.SortFunc(results, func(x, y Result) int { return x.IP.Compare(y.IP) })
	return results, nil
}
```

`internal/scanner/probing.go`:
```go
package scanner

import (
	"context"
	"errors"
	"net/netip"
	"time"

	probing "github.com/prometheus-community/pro-bing"
)

// ProBingPinger sends real ICMP echo requests. Privileged mode needs the NET_RAW
// capability; unprivileged mode needs net.ipv4.ping_group_range to include our group.
type ProBingPinger struct{ privileged bool }

func (p ProBingPinger) Ping(ctx context.Context, ip netip.Addr, timeout time.Duration) (time.Duration, bool, error) {
	pg, err := probing.NewPinger(ip.String())
	if err != nil {
		return 0, false, err
	}
	pg.SetPrivileged(p.privileged)
	pg.Count = 1
	pg.Timeout = timeout
	if err := pg.RunWithContext(ctx); err != nil {
		if ctx.Err() != nil {
			return 0, false, ctx.Err()
		}
		return 0, false, err
	}
	st := pg.Statistics()
	if st.PacketsRecv == 0 {
		return 0, false, nil
	}
	return st.AvgRtt, true, nil
}

// Detect finds a working way to ping by pinging 127.0.0.1, preferring privileged ICMP.
func Detect(ctx context.Context) (Pinger, string, error) {
	lo := netip.MustParseAddr("127.0.0.1")
	for _, priv := range []bool{true, false} {
		p := ProBingPinger{privileged: priv}
		if _, ok, err := p.Ping(ctx, lo, 2*time.Second); err == nil && ok {
			if priv {
				return p, "privileged", nil
			}
			return p, "unprivileged", nil
		}
	}
	return nil, "", errors.New("cannot send ICMP pings: add the NET_RAW capability to the container (cap_add: [NET_RAW]) " +
		"or allow unprivileged ping with sysctl net.ipv4.ping_group_range=\"0 2147483647\"")
}
```

- [ ] **Step 5: Run the tests to see them pass**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test -race ./internal/scanner/`
Expected: `ok  	ipam/internal/scanner`

- [ ] **Step 6: Check real pinging works on this machine (manual, not a unit test)**

```bash
cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && mkdir -p /tmp/claude-1000/s/619447731215/scratchpad/pingcheck && cat > /tmp/claude-1000/s/619447731215/scratchpad/pingcheck/main_test.go <<'EOF'
package pingcheck

import (
	"context"
	"testing"

	"ipam/internal/scanner"
)

func TestDetect(t *testing.T) {
	_, mode, err := scanner.Detect(context.Background())
	t.Logf("mode=%q err=%v", mode, err)
}
EOF
cp -r /tmp/claude-1000/s/619447731215/scratchpad/pingcheck ./internal/pingcheck && go test -v ./internal/pingcheck/ ; rm -rf ./internal/pingcheck
```
Expected: a log line with `mode="privileged"` or `mode="unprivileged"`. If both fail, note it: the app will still run, with scanning disabled and an explanation in the UI. The container image sets this up properly (Task 17).

- [ ] **Step 7: Commit**

```bash
git add go.mod go.sum internal/scanner
git commit -F- <<'EOF'
feat(scanner): concurrent ping sweep with retries and permission detection

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---
### Task 7: Inventory foundation (service, errors, normalization, change log, backups, status, subnets)

**Files:**
- Create: `internal/inventory/service.go`, `errors.go`, `normalize.go`, `changelog.go`, `backup.go`, `status.go`, `subnets.go`
- Test: `internal/inventory/fakes_test.go`, `normalize_test.go`, `foundation_test.go`

**Interfaces:**
- Consumes: `store.*` (Task 3), `kea.*` (Task 4), `adguard.Rewrite` (Task 5), `scanner.Result`, `scanner.MinPrefixBits` (Task 6).
- Produces (package `inventory`):
  ```go
  type Kea interface {
      Leases(ctx) ([]kea.Lease, error)
      Reservations(ctx, subnetID int64) ([]kea.Reservation, error)
      GetReservation(ctx, subnetID int64, hw string) (*kea.Reservation, error)
      AddReservation(ctx, r kea.Reservation) error
      UpdateReservation(ctx, r kea.Reservation) error
      DeleteReservation(ctx, subnetID int64, hw string) error
      ConfigGet(ctx) (json.RawMessage, error)
      ConfigWrite(ctx) error
      Subnets(ctx) ([]kea.Subnet, error)
      Version(ctx) (string, error)
  }
  type DNS interface {
      Status(ctx) (string, error)
      ListRewrites(ctx) ([]adguard.Rewrite, error)
      AddRewrite(ctx, r adguard.Rewrite) error
      DeleteRewrite(ctx, r adguard.Rewrite) error
      UpdateRewrite(ctx, old, new adguard.Rewrite) error
  }
  type Sweeper interface { Sweep(ctx, p netip.Prefix) ([]scanner.Result, error) }
  type Options struct { Store *store.Store; Kea Kea; DNS DNS; Sweeper Sweeper; ScannerError, Domain, BackupDir string; BackupKeep int; Now func() time.Time }
  type Service struct{ /* unexported */ }
  func New(o Options) *Service
  func (s *Service) Domain() string

  var ErrNotFound error
  type ValidationError struct{ Msg string }      // → HTTP 400
  type ConflictError struct{ Msg string }        // → 409
  type ConfirmError struct{ Warnings []string }  // → 422
  type StepError struct{ Step string; Err error } // → 502
  type UnavailableError struct{ Msg string }     // → 503

  func NormalizeMAC(s string) (string, error)
  func ParseIPv4(s string) (netip.Addr, error)
  func SuggestDNSName(hostname, domain string) string
  func ValidateDNSName(name string) error

  func (s *Service) ListChanges(ctx, limit, offset int) ([]store.Change, int, error)
  type ComponentStatus struct { OK bool; Detail string }            // json: ok detail
  type Status struct { Kea, AdGuard, Scanner ComponentStatus }      // json: kea adguard scanner
  func (s *Service) Status(ctx) Status

  type SubnetInput struct { CIDR, Name string; KeaSubnetID *int64; ScanEnabled bool }  // json: cidr name keaSubnetId scanEnabled
  func (s *Service) ListSubnets(ctx) ([]store.Subnet, error)
  func (s *Service) CreateSubnet(ctx, in SubnetInput) (store.Subnet, error)
  func (s *Service) UpdateSubnet(ctx, id int64, in SubnetInput) (store.Subnet, error)   // CIDR ignored
  func (s *Service) DeleteSubnet(ctx, id int64) error
  func (s *Service) KeaSubnets(ctx) ([]kea.Subnet, error)
  func (s *Service) ImportKeaSubnets(ctx) ([]store.Subnet, error)
  func (s *Service) SetHostNote(ctx, ip, label, note string) error
  ```
  Unexported helpers later tasks use: `s.logChange(ctx, action, target string, details any, err error)`, `s.backupKeaConfig(ctx) error`, `invalid(format, args...) error`, `unavailable(service string, err error) error`, `scanCall` type, `s.keaMu`, `s.scanMu`, `s.scans`.

- [ ] **Step 1: Write the test fakes**

`internal/inventory/fakes_test.go` (used by every inventory test in Tasks 7–10):
```go
package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ipam/internal/adguard"
	"ipam/internal/kea"
	"ipam/internal/scanner"
	"ipam/internal/store"
)

var ctx = context.Background()

var testNow = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

// fakeKea behaves like Kea for the commands the app uses. fail[method] makes that method return the error.
type fakeKea struct {
	mu           sync.Mutex
	subnets      []kea.Subnet
	reservations map[int64][]kea.Reservation
	leases       []kea.Lease
	fail         map[string]error
	noUpdate     bool
	calls        []string
	config       string
}

func newFakeKea() *fakeKea {
	return &fakeKea{
		subnets: []kea.Subnet{{ID: 1, CIDR: "192.168.1.0/24", Pools: []kea.Pool{
			{Start: netip.MustParseAddr("192.168.1.100"), End: netip.MustParseAddr("192.168.1.200")},
		}}},
		reservations: map[int64][]kea.Reservation{1: {}},
		fail:         map[string]error{},
		config:       `{"Dhcp4":{"subnet4":[]},"hash":"x"}`,
	}
}

func (f *fakeKea) record(name string) error {
	f.calls = append(f.calls, name)
	return f.fail[name]
}

func (f *fakeKea) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *fakeKea) find(subnetID int64, hw string) int {
	for i, r := range f.reservations[subnetID] {
		if r.HWAddress == hw {
			return i
		}
	}
	return -1
}

func (f *fakeKea) Version(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("Version"); err != nil {
		return "", err
	}
	return "3.2.1", nil
}

func (f *fakeKea) Leases(context.Context) ([]kea.Lease, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("Leases"); err != nil {
		return nil, err
	}
	return slices.Clone(f.leases), nil
}

func (f *fakeKea) Subnets(context.Context) ([]kea.Subnet, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("Subnets"); err != nil {
		return nil, err
	}
	return slices.Clone(f.subnets), nil
}

func (f *fakeKea) Reservations(_ context.Context, subnetID int64) ([]kea.Reservation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("Reservations"); err != nil {
		return nil, err
	}
	rs, ok := f.reservations[subnetID]
	if !ok {
		return nil, &kea.Error{Command: "reservation-get-all", Result: 1,
			Text: fmt.Sprintf("IPv4 subnet with ID of '%d' is not configured", subnetID)}
	}
	return slices.Clone(rs), nil
}

func (f *fakeKea) GetReservation(_ context.Context, subnetID int64, hw string) (*kea.Reservation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("GetReservation"); err != nil {
		return nil, err
	}
	i := f.find(subnetID, hw)
	if i < 0 {
		return nil, nil
	}
	r := f.reservations[subnetID][i]
	return &r, nil
}

func (f *fakeKea) AddReservation(_ context.Context, r kea.Reservation) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("AddReservation"); err != nil {
		return err
	}
	if f.find(r.SubnetID, r.HWAddress) >= 0 {
		return &kea.Error{Command: "reservation-add", Result: 1, Text: "host has already been added"}
	}
	f.reservations[r.SubnetID] = append(f.reservations[r.SubnetID], r)
	return nil
}

func (f *fakeKea) UpdateReservation(_ context.Context, r kea.Reservation) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("UpdateReservation"); err != nil {
		return err
	}
	if f.noUpdate {
		return &kea.Error{Command: "reservation-update", Result: 2, Text: "'reservation-update' command not supported."}
	}
	i := f.find(r.SubnetID, r.HWAddress)
	if i < 0 {
		return &kea.Error{Command: "reservation-update", Result: 1, Text: "host not found"}
	}
	f.reservations[r.SubnetID][i] = r
	return nil
}

func (f *fakeKea) DeleteReservation(_ context.Context, subnetID int64, hw string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("DeleteReservation"); err != nil {
		return err
	}
	i := f.find(subnetID, hw)
	if i < 0 {
		return kea.ErrNotFound
	}
	f.reservations[subnetID] = slices.Delete(f.reservations[subnetID], i, i+1)
	return nil
}

func (f *fakeKea) ConfigGet(context.Context) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ConfigGet"); err != nil {
		return nil, err
	}
	return json.RawMessage(f.config), nil
}

func (f *fakeKea) ConfigWrite(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.record("ConfigWrite")
}

// fakeDNS behaves like AdGuard Home: it accepts duplicates and ignores deletes of missing rewrites.
type fakeDNS struct {
	mu       sync.Mutex
	rewrites []adguard.Rewrite
	fail     map[string]error
	calls    []string
}

func (f *fakeDNS) record(name string) error {
	f.calls = append(f.calls, name)
	return f.fail[name]
}

func (f *fakeDNS) Status(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("Status"); err != nil {
		return "", err
	}
	return "v1.0.3", nil
}

func (f *fakeDNS) ListRewrites(context.Context) ([]adguard.Rewrite, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ListRewrites"); err != nil {
		return nil, err
	}
	return slices.Clone(f.rewrites), nil
}

func (f *fakeDNS) AddRewrite(_ context.Context, r adguard.Rewrite) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("AddRewrite"); err != nil {
		return err
	}
	f.rewrites = append(f.rewrites, adguard.Rewrite{Domain: r.Domain, Answer: r.Answer})
	return nil
}

func (f *fakeDNS) DeleteRewrite(_ context.Context, r adguard.Rewrite) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("DeleteRewrite"); err != nil {
		return err
	}
	for i, e := range f.rewrites {
		if e.Domain == r.Domain && e.Answer == r.Answer {
			f.rewrites = slices.Delete(f.rewrites, i, i+1)
			break
		}
	}
	return nil
}

func (f *fakeDNS) UpdateRewrite(_ context.Context, old, new adguard.Rewrite) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("UpdateRewrite"); err != nil {
		return err
	}
	for i, e := range f.rewrites {
		if e.Domain == old.Domain && e.Answer == old.Answer {
			f.rewrites[i] = adguard.Rewrite{Domain: new.Domain, Answer: new.Answer, Enabled: new.Enabled}
			return nil
		}
	}
	return errors.New("rewrite not found")
}

func (f *fakeDNS) has(domain, answer string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.rewrites {
		if e.Domain == domain && e.Answer == answer {
			return true
		}
	}
	return false
}

// fakeSweeper returns results inside the swept prefix. If gate is set, Sweep waits for it to close.
type fakeSweeper struct {
	mu      sync.Mutex
	results []scanner.Result
	err     error
	calls   int
	gate    chan struct{}
}

func (f *fakeSweeper) Sweep(_ context.Context, p netip.Prefix) ([]scanner.Result, error) {
	f.mu.Lock()
	f.calls++
	gate, results, err := f.gate, f.results, f.err
	f.mu.Unlock()
	if gate != nil {
		<-gate
	}
	if err != nil {
		return nil, err
	}
	var out []scanner.Result
	for _, r := range results {
		if p.Contains(r.IP) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeSweeper) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type testEnv struct {
	svc       *Service
	kea       *fakeKea
	dns       *fakeDNS
	sweep     *fakeSweeper
	st        *store.Store
	backupDir string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := &testEnv{
		kea:       newFakeKea(),
		dns:       &fakeDNS{fail: map[string]error{}},
		sweep:     &fakeSweeper{},
		st:        st,
		backupDir: filepath.Join(t.TempDir(), "kea-backups"),
	}
	e.svc = New(Options{
		Store: st, Kea: e.kea, DNS: e.dns, Sweeper: e.sweep,
		Domain: "lan", BackupDir: e.backupDir, BackupKeep: 3,
		Now: func() time.Time { return testNow },
	})
	return e
}

func (e *testEnv) changeActions(t *testing.T) []string {
	t.Helper()
	cs, _, err := e.st.ListChanges(ctx, 200, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i := len(cs) - 1; i >= 0; i-- { // oldest first
		out = append(out, cs[i].Action+":"+cs[i].Result)
	}
	return out
}

func wantErr[T error](t *testing.T, err error) T {
	t.Helper()
	var target T
	if !errors.As(err, &target) {
		t.Fatalf("want %T, got %T: %v", target, err, err)
	}
	return target
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

func ptr[T any](v T) *T { return &v }
```

- [ ] **Step 2: Write the failing tests**

`internal/inventory/normalize_test.go`:
```go
package inventory

import (
	"strings"
	"testing"
)

// Review focus 3: MACs typed in other formats normalize to one form.
func TestNormalizeMAC(t *testing.T) {
	for _, in := range []string{"aa:bb:cc:dd:ee:ff", "AA:BB:CC:DD:EE:FF", "aa-bb-cc-dd-ee-ff", "aabb.ccdd.eeff", " AA-bb-CC-dd-EE-ff "} {
		got, err := NormalizeMAC(in)
		if err != nil || got != "aa:bb:cc:dd:ee:ff" {
			t.Errorf("NormalizeMAC(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "aa:bb:cc", "zz:bb:cc:dd:ee:ff", "00:00:00:00:fe:80:00:00:00:00:00:00:02:00:5e:10:00:00:00:01"} {
		_, err := NormalizeMAC(bad)
		wantErr[*ValidationError](t, err)
	}
}

func TestParseIPv4(t *testing.T) {
	if a, err := ParseIPv4(" 192.168.1.5 "); err != nil || a.String() != "192.168.1.5" {
		t.Fatalf("got %v, %v", a, err)
	}
	for _, bad := range []string{"", "fd00::1", "300.1.1.1", "192.168.1"} {
		_, err := ParseIPv4(bad)
		wantErr[*ValidationError](t, err)
	}
}

func TestSuggestDNSName(t *testing.T) {
	cases := []struct{ host, domain, want string }{
		{"laptop", "lan", "laptop.lan"},
		{"Living Room TV", "lan", "living-room-tv.lan"},
		{"host.example.com", "lan", "host.lan"},
		{"", "lan", ""},
		{"--", "lan", ""},
		{"ÄBC", "lan", "bc.lan"},
		{"laptop", "", "laptop"},
		{strings.Repeat("a", 70), "lan", strings.Repeat("a", 63) + ".lan"},
	}
	for _, c := range cases {
		if got := SuggestDNSName(c.host, c.domain); got != c.want {
			t.Errorf("SuggestDNSName(%q, %q) = %q, want %q", c.host, c.domain, got, c.want)
		}
	}
}

func TestValidateDNSName(t *testing.T) {
	for _, ok := range []string{"nas.lan", "*.dev.lan", "my_host.lan", "a", "x-1.home.arpa"} {
		if err := ValidateDNSName(ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "bad name.lan", "-x.lan", "x-.lan", "x..lan", "a.*.lan", "*", strings.Repeat("a", 64) + ".lan", "UPPER.lan"} {
		if err := ValidateDNSName(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
```

`internal/inventory/foundation_test.go`:
```go
package inventory

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ipam/internal/kea"
	"ipam/internal/store"
)

func TestBackupsArePrunedToKeep(t *testing.T) {
	e := newTestEnv(t)
	n := 0
	e.svc.now = func() time.Time { n++; return testNow.Add(time.Duration(n) * time.Second) }
	for i := 0; i < 5; i++ {
		if err := e.svc.backupKeaConfig(ctx); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(e.backupDir)
	if len(entries) != 3 {
		t.Fatalf("want 3 backups, got %d", len(entries))
	}
	newest := testNow.Add(5 * time.Second).UTC().Format("20060102T150405.000000000Z") + ".json"
	b, err := os.ReadFile(filepath.Join(e.backupDir, newest))
	if err != nil || string(b) != e.kea.config {
		t.Fatalf("newest backup %s: %q, %v", newest, b, err)
	}
}

func TestBackupFailsWhenKeaFails(t *testing.T) {
	e := newTestEnv(t)
	e.kea.fail["ConfigGet"] = errors.New("connection refused")
	if err := e.svc.backupKeaConfig(ctx); err == nil {
		t.Fatal("expected error")
	}
}

func TestStatus(t *testing.T) {
	e := newTestEnv(t)
	st := e.svc.Status(ctx)
	if !st.Kea.OK || st.Kea.Detail != "Kea 3.2.1" || !st.AdGuard.OK || !st.Scanner.OK {
		t.Fatalf("all should be ok: %+v", st)
	}
	e.kea.fail["Version"] = errors.New("connection refused")
	noScan := New(Options{Store: e.st, Kea: e.kea, DNS: e.dns, Sweeper: nil, ScannerError: "no NET_RAW capability"})
	st = noScan.Status(ctx)
	if st.Kea.OK || st.Kea.Detail != "connection refused" || st.Scanner.OK || st.Scanner.Detail != "no NET_RAW capability" {
		t.Fatalf("failures not reported: %+v", st)
	}
}

func TestCreateSubnetValidation(t *testing.T) {
	e := newTestEnv(t)
	sub, err := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: " 192.168.1.0/24 ", Name: " LAN ", ScanEnabled: true})
	if err != nil || sub.CIDR != "192.168.1.0/24" || sub.Name != "LAN" {
		t.Fatalf("got %+v, %v", sub, err)
	}
	for _, in := range []SubnetInput{
		{CIDR: "192.168.1.0"}, {CIDR: "fd00::/64"}, {CIDR: "10.0.0.0/21", ScanEnabled: true}, {CIDR: "192.168.1.0/24"},
	} {
		_, err := e.svc.CreateSubnet(ctx, in)
		wantErr[*ValidationError](t, err)
	}
	_, err = e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.2.5/24"})
	if ve := wantErr[*ValidationError](t, err); !containsAll(ve.Msg, "did you mean 192.168.2.0/24") {
		t.Fatalf("message: %s", ve.Msg)
	}
	if _, err := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "10.0.0.0/16"}); err != nil {
		t.Fatalf("a big subnet without scanning must be allowed: %v", err)
	}
}

func TestUpdateAndDeleteSubnet(t *testing.T) {
	e := newTestEnv(t)
	big, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "10.0.0.0/16"})
	_, err := e.svc.UpdateSubnet(ctx, big.ID, SubnetInput{ScanEnabled: true})
	wantErr[*ValidationError](t, err)
	got, err := e.svc.UpdateSubnet(ctx, big.ID, SubnetInput{CIDR: "1.2.3.0/24", Name: "Big", KeaSubnetID: ptr(int64(4))})
	if err != nil || got.CIDR != "10.0.0.0/16" || got.Name != "Big" || *got.KeaSubnetID != 4 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := e.svc.UpdateSubnet(ctx, 999, SubnetInput{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := e.svc.DeleteSubnet(ctx, big.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteSubnet(ctx, big.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestImportKeaSubnets(t *testing.T) {
	e := newTestEnv(t)
	e.kea.subnets = append(e.kea.subnets, kea.Subnet{ID: 2, CIDR: "10.0.0.0/16"})
	if _, err := e.st.CreateSubnet(ctx, store.Subnet{CIDR: "192.168.1.0/24", Name: "Mine"}); err != nil {
		t.Fatal(err)
	}
	subs, err := e.svc.ImportKeaSubnets(ctx)
	if err != nil || len(subs) != 2 {
		t.Fatalf("got %+v, %v", subs, err)
	}
	if subs[0].Name != "Mine" || subs[0].KeaSubnetID == nil || *subs[0].KeaSubnetID != 1 {
		t.Fatalf("existing subnet not linked: %+v", subs[0])
	}
	if subs[1].CIDR != "10.0.0.0/16" || *subs[1].KeaSubnetID != 2 || subs[1].ScanEnabled {
		t.Fatalf("new subnet wrong (a /16 must not have scanning on): %+v", subs[1])
	}
	if again, _ := e.svc.ImportKeaSubnets(ctx); len(again) != 2 {
		t.Fatalf("second import duplicated subnets: %+v", again)
	}
	e.kea.fail["Subnets"] = errors.New("connection refused")
	_, err = e.svc.ImportKeaSubnets(ctx)
	wantErr[*UnavailableError](t, err)
}

func TestSetHostNote(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	if err := e.svc.SetHostNote(ctx, "192.168.1.7", " nas ", " closet "); err != nil {
		t.Fatal(err)
	}
	hosts, _ := e.st.ListHosts(ctx, sub.ID)
	if len(hosts) != 1 || hosts[0].Label != "nas" || hosts[0].Note != "closet" {
		t.Fatalf("hosts: %+v", hosts)
	}
	wantErr[*ValidationError](t, e.svc.SetHostNote(ctx, "10.9.9.9", "x", ""))
	wantErr[*ValidationError](t, e.svc.SetHostNote(ctx, "not-an-ip", "x", ""))
}

func TestListChangesClampsLimit(t *testing.T) {
	e := newTestEnv(t)
	for i := 0; i < 3; i++ {
		e.svc.logChange(ctx, "test.action", "t", map[string]int{"i": i}, nil)
	}
	e.svc.logChange(ctx, "test.fail", "t", nil, errors.New("boom"))
	cs, total, err := e.svc.ListChanges(ctx, 0, -5)
	if err != nil || total != 4 || len(cs) != 4 || cs[0].Result != "error" || cs[0].Message != "boom" || !cs[0].Time.Equal(testNow) {
		t.Fatalf("got %+v total=%d err=%v", cs, total, err)
	}
}
```

- [ ] **Step 3: Run the tests to see them fail**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/inventory/`
Expected: FAIL, `undefined: New`, `undefined: Options` (and others).

- [ ] **Step 4: Implement**

`internal/inventory/service.go`:
```go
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
	Subnets(ctx context.Context) ([]kea.Subnet, error)
	Version(ctx context.Context) (string, error)
}

type DNS interface {
	Status(ctx context.Context) (string, error)
	ListRewrites(ctx context.Context) ([]adguard.Rewrite, error)
	AddRewrite(ctx context.Context, r adguard.Rewrite) error
	DeleteRewrite(ctx context.Context, r adguard.Rewrite) error
	UpdateRewrite(ctx context.Context, old, new adguard.Rewrite) error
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
	done chan struct{}
	run  store.ScanRun
	err  error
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
```

`internal/inventory/errors.go`:
```go
package inventory

import (
	"errors"
	"fmt"
	"strings"
)

var ErrNotFound = errors.New("not found")

// ValidationError: the request is wrong; nothing was changed.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalid(format string, a ...any) error { return &ValidationError{Msg: fmt.Sprintf(format, a...)} }

// ConflictError: the data changed outside the app since the user loaded it.
type ConflictError struct{ Msg string }

func (e *ConflictError) Error() string { return e.Msg }

// ConfirmError: the request is allowed but has warnings; resend with confirm=true.
type ConfirmError struct{ Warnings []string }

func (e *ConfirmError) Error() string { return "confirmation required: " + strings.Join(e.Warnings, "; ") }

// StepError: one step of a change failed. Step names it for the user.
type StepError struct {
	Step string
	Err  error
}

func (e *StepError) Error() string { return e.Step + " failed: " + e.Err.Error() }
func (e *StepError) Unwrap() error { return e.Err }

// UnavailableError: Kea, AdGuard or the scanner could not be used.
type UnavailableError struct{ Msg string }

func (e *UnavailableError) Error() string { return e.Msg }

func unavailable(service string, err error) error {
	return &UnavailableError{Msg: fmt.Sprintf("%s request failed: %v", service, err)}
}
```

`internal/inventory/normalize.go`:
```go
package inventory

import (
	"net"
	"net/netip"
	"strings"
)

// NormalizeMAC accepts the usual MAC formats and returns lower-case colon form.
func NormalizeMAC(s string) (string, error) {
	hw, err := net.ParseMAC(strings.TrimSpace(s))
	if err != nil || len(hw) != 6 {
		return "", invalid("invalid MAC address %q: use a form like aa:bb:cc:dd:ee:ff", s)
	}
	return hw.String(), nil
}

func ParseIPv4(s string) (netip.Addr, error) {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil || !a.Is4() {
		return netip.Addr{}, invalid("invalid IPv4 address %q", s)
	}
	return a, nil
}

// SuggestDNSName turns a DHCP hostname into a DNS name: the first label,
// lower-cased, other characters replaced by '-', plus the domain. Returns "" if nothing usable is left.
func SuggestDNSName(hostname, domain string) string {
	h := strings.ToLower(strings.TrimSpace(hostname))
	if i := strings.IndexByte(h, '.'); i >= 0 {
		h = h[:i]
	}
	var b strings.Builder
	for _, r := range h {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	label := strings.Trim(b.String(), "-")
	if len(label) > 63 {
		label = strings.TrimRight(label[:63], "-")
	}
	if label == "" {
		return ""
	}
	if domain == "" {
		return label
	}
	return label + "." + domain
}

// ValidateDNSName checks a lower-case DNS name. A leading "*." wildcard is allowed.
func ValidateDNSName(name string) error {
	if name == "" {
		return invalid("DNS name is empty")
	}
	if len(name) > 253 {
		return invalid("DNS name is longer than 253 characters")
	}
	labels := strings.Split(name, ".")
	for i, l := range labels {
		if l == "*" && i == 0 && len(labels) > 1 {
			continue
		}
		if l == "" || len(l) > 63 {
			return invalid("DNS name %q has an empty or too long part", name)
		}
		for _, r := range l {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return invalid("DNS name %q may only contain a-z, 0-9, '-', '_' and '.'", name)
			}
		}
		if l[0] == '-' || l[len(l)-1] == '-' {
			return invalid("parts of DNS name %q must not start or end with '-'", name)
		}
	}
	return nil
}
```

`internal/inventory/changelog.go`:
```go
package inventory

import (
	"context"
	"encoding/json"
	"log/slog"

	"ipam/internal/store"
)

// logChange records one step sent to Kea or AdGuard. It never fails the caller.
func (s *Service) logChange(ctx context.Context, action, target string, details any, err error) {
	c := store.Change{Time: s.now(), Action: action, Target: target, Result: "ok"}
	if details != nil {
		if b, mErr := json.Marshal(details); mErr == nil {
			c.Details = b
		}
	}
	if err != nil {
		c.Result = "error"
		c.Message = err.Error()
	}
	if lerr := s.st.AddChange(context.WithoutCancel(ctx), c); lerr != nil {
		slog.Error("writing change log", "err", lerr)
	}
}

func (s *Service) ListChanges(ctx context.Context, limit, offset int) ([]store.Change, int, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	return s.st.ListChanges(ctx, limit, offset)
}
```

`internal/inventory/backup.go`:
```go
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
	if err := os.WriteFile(filepath.Join(s.backupDir, name), cfg, 0o640); err != nil {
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
```

`internal/inventory/status.go`:
```go
package inventory

import (
	"context"
	"sync"
)

type ComponentStatus struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

type Status struct {
	Kea     ComponentStatus `json:"kea"`
	AdGuard ComponentStatus `json:"adguard"`
	Scanner ComponentStatus `json:"scanner"`
}

// Status checks Kea and AdGuard in parallel and reports whether scanning is possible.
func (s *Service) Status(ctx context.Context) Status {
	var st Status
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if v, err := s.kea.Version(ctx); err != nil {
			st.Kea = ComponentStatus{Detail: err.Error()}
		} else {
			st.Kea = ComponentStatus{OK: true, Detail: "Kea " + v}
		}
	}()
	go func() {
		defer wg.Done()
		if v, err := s.dns.Status(ctx); err != nil {
			st.AdGuard = ComponentStatus{Detail: err.Error()}
		} else {
			st.AdGuard = ComponentStatus{OK: true, Detail: "AdGuard Home " + v}
		}
	}()
	wg.Wait()
	if s.sweeper != nil {
		st.Scanner = ComponentStatus{OK: true, Detail: "ready"}
	} else {
		st.Scanner = ComponentStatus{Detail: s.scannerErr}
	}
	return st
}
```

`internal/inventory/subnets.go`:
```go
package inventory

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"ipam/internal/kea"
	"ipam/internal/scanner"
	"ipam/internal/store"
)

type SubnetInput struct {
	CIDR        string `json:"cidr"`
	Name        string `json:"name"`
	KeaSubnetID *int64 `json:"keaSubnetId"`
	ScanEnabled bool   `json:"scanEnabled"`
}

func (s *Service) ListSubnets(ctx context.Context) ([]store.Subnet, error) { return s.st.ListSubnets(ctx) }

func parseSubnetCIDR(cidr string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(strings.TrimSpace(cidr))
	if err != nil || !p.Addr().Is4() {
		return netip.Prefix{}, invalid("%q is not an IPv4 subnet like 192.168.1.0/24", cidr)
	}
	if p != p.Masked() {
		return netip.Prefix{}, invalid("%s is not a network address; did you mean %s?", p, p.Masked())
	}
	return p, nil
}

func checkScan(p netip.Prefix, scan bool) error {
	if scan && p.Bits() < scanner.MinPrefixBits {
		return invalid("%s is larger than /%d, so it cannot be scanned", p, scanner.MinPrefixBits)
	}
	return nil
}

func (s *Service) CreateSubnet(ctx context.Context, in SubnetInput) (store.Subnet, error) {
	p, err := parseSubnetCIDR(in.CIDR)
	if err != nil {
		return store.Subnet{}, err
	}
	if err := checkScan(p, in.ScanEnabled); err != nil {
		return store.Subnet{}, err
	}
	sub, err := s.st.CreateSubnet(ctx, store.Subnet{
		CIDR: p.String(), Name: strings.TrimSpace(in.Name), KeaSubnetID: in.KeaSubnetID, ScanEnabled: in.ScanEnabled,
	})
	if errors.Is(err, store.ErrDuplicate) {
		return store.Subnet{}, invalid("subnet %s already exists", p)
	}
	return sub, err
}

// UpdateSubnet changes name, Kea link and scanning. The CIDR cannot change; in.CIDR is ignored.
func (s *Service) UpdateSubnet(ctx context.Context, id int64, in SubnetInput) (store.Subnet, error) {
	sub, err := s.st.GetSubnet(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return store.Subnet{}, ErrNotFound
	}
	if err != nil {
		return store.Subnet{}, err
	}
	p, err := netip.ParsePrefix(sub.CIDR)
	if err != nil {
		return store.Subnet{}, err
	}
	if err := checkScan(p, in.ScanEnabled); err != nil {
		return store.Subnet{}, err
	}
	sub.Name, sub.KeaSubnetID, sub.ScanEnabled = strings.TrimSpace(in.Name), in.KeaSubnetID, in.ScanEnabled
	if err := s.st.UpdateSubnet(ctx, sub); err != nil {
		return store.Subnet{}, err
	}
	return sub, nil
}

func (s *Service) DeleteSubnet(ctx context.Context, id int64) error {
	if err := s.st.DeleteSubnet(ctx, id); errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	} else {
		return err
	}
}

func (s *Service) KeaSubnets(ctx context.Context) ([]kea.Subnet, error) {
	subs, err := s.kea.Subnets(ctx)
	if err != nil {
		return nil, unavailable("Kea", err)
	}
	return subs, nil
}

// ImportKeaSubnets adds Kea's subnets that the app doesn't know yet and links existing ones by CIDR.
func (s *Service) ImportKeaSubnets(ctx context.Context) ([]store.Subnet, error) {
	ks, err := s.kea.Subnets(ctx)
	if err != nil {
		return nil, unavailable("Kea", err)
	}
	existing, err := s.st.ListSubnets(ctx)
	if err != nil {
		return nil, err
	}
	byCIDR := map[string]store.Subnet{}
	for _, sub := range existing {
		byCIDR[sub.CIDR] = sub
	}
	for _, k := range ks {
		p, err := netip.ParsePrefix(k.CIDR)
		if err != nil || !p.Addr().Is4() {
			continue
		}
		cidr := p.Masked().String()
		id := k.ID
		if ex, ok := byCIDR[cidr]; ok {
			if ex.KeaSubnetID == nil || *ex.KeaSubnetID != id {
				ex.KeaSubnetID = &id
				if err := s.st.UpdateSubnet(ctx, ex); err != nil {
					return nil, err
				}
			}
			continue
		}
		created, err := s.st.CreateSubnet(ctx, store.Subnet{
			CIDR: cidr, Name: fmt.Sprintf("Kea subnet %d", id), KeaSubnetID: &id,
			ScanEnabled: p.Masked().Bits() >= scanner.MinPrefixBits,
		})
		if err != nil {
			return nil, err
		}
		byCIDR[cidr] = created
	}
	return s.st.ListSubnets(ctx)
}

// SetHostNote stores a label and note for an IP inside one of the app's subnets.
func (s *Service) SetHostNote(ctx context.Context, ipStr, label, note string) error {
	ip, err := ParseIPv4(ipStr)
	if err != nil {
		return err
	}
	subs, err := s.st.ListSubnets(ctx)
	if err != nil {
		return err
	}
	for _, sub := range subs {
		if p, err := netip.ParsePrefix(sub.CIDR); err == nil && p.Contains(ip) {
			return s.st.SetHostNote(ctx, ip.String(), sub.ID, strings.TrimSpace(label), strings.TrimSpace(note))
		}
	}
	return invalid("%s is not inside any subnet; add the subnet first", ip)
}
```

- [ ] **Step 5: Run the tests to see them pass**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go vet ./internal/inventory/ && go test -race ./internal/inventory/`
Expected: `ok  	ipam/internal/inventory`. `go vet` may warn that some fake helpers are unused until Tasks 8–10 — unused functions are not vet errors, so it should be clean.

- [ ] **Step 6: Commit**

```bash
git add internal/inventory
git commit -F- <<'EOF'
feat(inventory): service core, validation helpers, subnets, backups, status

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---
### Task 8: IP Map and scanning

**Files:**
- Create: `internal/inventory/ipmap.go`, `internal/inventory/scan.go`
- Test: `internal/inventory/ipmap_test.go`, `internal/inventory/scan_test.go`

**Interfaces:**
- Consumes: Task 7 (`Service`, fakes, `ErrNotFound`, `invalid`, `UnavailableError`, `StepError`, `scanCall`), `scanner.Addresses`, `scanner.MinPrefixBits`, `scanner.ErrTooLarge`.
- Produces:
  ```go
  type Status string  // "reserved" | "dhcp" | "fixed" | "offline" | "free"
  const StatusReserved, StatusDHCP, StatusFixed, StatusOffline, StatusFree Status
  type IPEntry struct { IP string; Status Status; Alive bool; RTTMs *float64; MAC, Hostname string; DNSNames []string;
                        FirstSeen, LastSeen, LeaseExpires *time.Time; Label, Note string }
      // json: ip status alive rttMs mac hostname dnsNames firstSeen lastSeen leaseExpires label note
  type IPMap struct { Subnet store.Subnet; Entries []IPEntry; LastScan *store.ScanRun; KeaError, DNSError string; Truncated bool }
      // json: subnet entries lastScan keaError(omitempty) dnsError(omitempty) truncated
  func (s *Service) IPMap(ctx, subnetID int64) (IPMap, error)
  func (s *Service) ScanSubnet(ctx, subnetID int64, trigger string) (store.ScanRun, error)  // trigger "manual" | "scheduled"
  func (s *Service) RunScheduler(ctx context.Context, interval time.Duration)              // blocks until ctx is done
  ```

- [ ] **Step 1: Write the failing tests**

`internal/inventory/ipmap_test.go`:
```go
package inventory

import (
	"errors"
	"strings"
	"testing"
	"time"

	"ipam/internal/adguard"
	"ipam/internal/kea"
)

func TestClassifyOrder(t *testing.T) {
	cases := []struct {
		reserved, leased, alive, seen bool
		want                          Status
	}{
		{true, true, true, true, StatusReserved},
		{false, true, true, true, StatusDHCP},
		{false, false, true, true, StatusFixed},
		{false, false, false, true, StatusOffline},
		{false, false, false, false, StatusFree},
	}
	for _, c := range cases {
		if got := classify(c.reserved, c.leased, c.alive, c.seen); got != c.want {
			t.Errorf("classify(%v,%v,%v,%v) = %s, want %s", c.reserved, c.leased, c.alive, c.seen, got, c.want)
		}
	}
}

// setupMap builds 192.168.1.0/29 (hosts .1–.6):
// .1 reserved, .2 active lease, .3 replies (fixed), .4 replied before (offline), .5 expired lease (free), .6 label only (free).
func setupMap(t *testing.T) (*testEnv, int64) {
	t.Helper()
	e := newTestEnv(t)
	e.kea.subnets = append(e.kea.subnets, kea.Subnet{ID: 7, CIDR: "192.168.1.0/29"})
	e.kea.reservations[7] = []kea.Reservation{{SubnetID: 7, HWAddress: "aa:bb:cc:00:00:01", IPAddress: "192.168.1.1", Hostname: "router"}}
	cltt := testNow.Add(-time.Hour).Unix()
	e.kea.leases = []kea.Lease{
		{IPAddress: "192.168.1.2", HWAddress: "aa:bb:cc:00:00:02", Hostname: "laptop", SubnetID: 7, CLTT: cltt, ValidLft: 7200},
		{IPAddress: "192.168.1.5", HWAddress: "aa:bb:cc:00:00:05", SubnetID: 7, CLTT: cltt, ValidLft: 60},
		{IPAddress: "10.0.0.9", HWAddress: "aa:bb:cc:00:00:09", SubnetID: 3, CLTT: cltt, ValidLft: 7200},
	}
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.3"}, {Domain: "files.lan", Answer: "192.168.1.3"}}
	sub, err := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/29", KeaSubnetID: ptr(int64(7))})
	if err != nil {
		t.Fatal(err)
	}
	t1 := testNow.Add(-10 * time.Minute)
	e.st.RecordScan(ctx, sub.ID, t1, map[string]float64{"192.168.1.3": 1, "192.168.1.4": 2})
	e.st.RecordScan(ctx, sub.ID, testNow, map[string]float64{"192.168.1.3": 1.5})
	e.st.SetHostNote(ctx, "192.168.1.6", sub.ID, "spare", "for the printer")
	return e, sub.ID
}

func entryMap(m IPMap) map[string]IPEntry {
	out := map[string]IPEntry{}
	for _, e := range m.Entries {
		out[e.IP] = e
	}
	return out
}

func TestIPMapStatuses(t *testing.T) {
	e, id := setupMap(t)
	m, err := e.svc.IPMap(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Entries) != 6 || m.Truncated || m.KeaError != "" || m.DNSError != "" {
		t.Fatalf("map: %d entries, truncated=%v kea=%q dns=%q", len(m.Entries), m.Truncated, m.KeaError, m.DNSError)
	}
	if m.Entries[0].IP != "192.168.1.1" || m.Entries[5].IP != "192.168.1.6" {
		t.Fatalf("entries not in address order: %s … %s", m.Entries[0].IP, m.Entries[5].IP)
	}
	by := entryMap(m)
	want := map[string]Status{
		"192.168.1.1": StatusReserved, "192.168.1.2": StatusDHCP, "192.168.1.3": StatusFixed,
		"192.168.1.4": StatusOffline, "192.168.1.5": StatusFree, "192.168.1.6": StatusFree,
	}
	for ip, st := range want {
		if by[ip].Status != st {
			t.Errorf("%s: status %s, want %s", ip, by[ip].Status, st)
		}
	}
	if r := by["192.168.1.1"]; r.MAC != "aa:bb:cc:00:00:01" || r.Hostname != "router" {
		t.Errorf("reserved entry: %+v", r)
	}
	if d := by["192.168.1.2"]; d.MAC != "aa:bb:cc:00:00:02" || d.Hostname != "laptop" || d.LeaseExpires == nil {
		t.Errorf("dhcp entry: %+v", d)
	}
	if f := by["192.168.1.3"]; !f.Alive || *f.RTTMs != 1.5 || strings.Join(f.DNSNames, ",") != "nas.lan,files.lan" {
		t.Errorf("fixed entry: %+v", f)
	}
	if o := by["192.168.1.4"]; o.Alive || o.LastSeen == nil {
		t.Errorf("offline entry: %+v", o)
	}
	if s := by["192.168.1.6"]; s.Label != "spare" || s.Note != "for the printer" {
		t.Errorf("label entry: %+v", s)
	}
}

func TestIPMapKeaDown(t *testing.T) {
	e, id := setupMap(t)
	e.kea.fail["Reservations"] = errors.New("connection refused")
	m, err := e.svc.IPMap(ctx, id)
	if err != nil {
		t.Fatalf("IPMap must not fail when Kea is down: %v", err)
	}
	by := entryMap(m)
	if !strings.Contains(m.KeaError, "connection refused") || by["192.168.1.1"].Status != StatusFree ||
		by["192.168.1.2"].Status != StatusFree || by["192.168.1.3"].Status != StatusFixed {
		t.Fatalf("kea=%q statuses: %s %s %s", m.KeaError, by["192.168.1.1"].Status, by["192.168.1.2"].Status, by["192.168.1.3"].Status)
	}
}

// Review focus 5: the subnet's Kea ID no longer exists in Kea.
func TestIPMapKeaSubnetRemoved(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.5.0/24", KeaSubnetID: ptr(int64(77))})
	m, err := e.svc.IPMap(ctx, sub.ID)
	if err != nil {
		t.Fatalf("IPMap must not fail: %v", err)
	}
	if !strings.Contains(m.KeaError, "not configured") || len(m.Entries) != 254 {
		t.Fatalf("kea=%q entries=%d", m.KeaError, len(m.Entries))
	}
}

// Review focus 5: a subnet larger than /22 lists only addresses the app knows about.
func TestIPMapLargeSubnetIsTruncated(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "10.0.0.0/16"})
	e.st.SetHostNote(ctx, "10.0.5.5", sub.ID, "x", "")
	e.dns.rewrites = []adguard.Rewrite{{Domain: "far.lan", Answer: "10.0.9.9"}, {Domain: "other.lan", Answer: "172.16.0.1"}}
	m, err := e.svc.IPMap(ctx, sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Truncated || len(m.Entries) != 2 || m.Entries[0].IP != "10.0.5.5" || m.Entries[1].IP != "10.0.9.9" {
		t.Fatalf("truncated=%v entries=%+v", m.Truncated, m.Entries)
	}
}

func TestIPMapDNSDown(t *testing.T) {
	e, id := setupMap(t)
	e.dns.fail["ListRewrites"] = errors.New("timeout")
	m, err := e.svc.IPMap(ctx, id)
	if err != nil || !strings.Contains(m.DNSError, "timeout") {
		t.Fatalf("dns=%q err=%v", m.DNSError, err)
	}
}

func TestIPMapNotFound(t *testing.T) {
	e := newTestEnv(t)
	if _, err := e.svc.IPMap(ctx, 42); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}
```

`internal/inventory/scan_test.go`:
```go
package inventory

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"ipam/internal/scanner"
)

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestScanRecordsResults(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24", ScanEnabled: true})
	e.sweep.results = []scanner.Result{
		{IP: netip.MustParseAddr("192.168.1.3"), RTT: 1500 * time.Microsecond},
		{IP: netip.MustParseAddr("10.9.9.9"), RTT: time.Millisecond}, // outside the subnet: ignored by the fake
	}
	run, err := e.svc.ScanSubnet(ctx, sub.ID, "manual")
	if err != nil || run.AliveCount != 1 || run.Trigger != "manual" || run.FinishedAt == nil || run.Error != "" {
		t.Fatalf("run: %+v, %v", run, err)
	}
	hosts, _ := e.st.ListHosts(ctx, sub.ID)
	if len(hosts) != 1 || hosts[0].IP != "192.168.1.3" || !hosts[0].Alive || *hosts[0].LastRTTMs != 1.5 {
		t.Fatalf("hosts: %+v", hosts)
	}
}

func TestConcurrentScansShareOneSweep(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	e.sweep.gate = make(chan struct{})
	var wg sync.WaitGroup
	ids := make([]int64, 2)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			run, err := e.svc.ScanSubnet(ctx, sub.ID, "manual")
			if err != nil {
				t.Errorf("scan %d: %v", i, err)
			}
			ids[i] = run.ID
		}(i)
	}
	waitFor(t, func() bool { return e.sweep.callCount() == 1 })
	time.Sleep(20 * time.Millisecond) // give the second caller time to join
	close(e.sweep.gate)
	wg.Wait()
	if e.sweep.callCount() != 1 || ids[0] != ids[1] || ids[0] == 0 {
		t.Fatalf("calls=%d ids=%v", e.sweep.callCount(), ids)
	}
}

func TestScanErrorKeepsHostState(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	e.sweep.results = []scanner.Result{{IP: netip.MustParseAddr("192.168.1.3"), RTT: time.Millisecond}}
	e.svc.ScanSubnet(ctx, sub.ID, "manual")
	e.sweep.err = errors.New("socket: operation not permitted")
	run, err := e.svc.ScanSubnet(ctx, sub.ID, "manual")
	wantErr[*StepError](t, err)
	if !strings.Contains(run.Error, "not permitted") {
		t.Fatalf("run error not recorded: %+v", run)
	}
	hosts, _ := e.st.ListHosts(ctx, sub.ID)
	if !hosts[0].Alive {
		t.Fatal("a failed scan must not mark hosts offline")
	}
}

func TestScanUnavailableAndTooLarge(t *testing.T) {
	e := newTestEnv(t)
	sub, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	noScan := New(Options{Store: e.st, Kea: e.kea, DNS: e.dns, ScannerError: "no NET_RAW capability"})
	_, err := noScan.ScanSubnet(ctx, sub.ID, "manual")
	if ue := wantErr[*UnavailableError](t, err); !strings.Contains(ue.Msg, "no NET_RAW") {
		t.Fatalf("message: %s", ue.Msg)
	}
	big, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "10.0.0.0/21"})
	_, err = e.svc.ScanSubnet(ctx, big.ID, "manual")
	wantErr[*ValidationError](t, err)
	if _, err := e.svc.ScanSubnet(ctx, 999, "manual"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestSchedulerScansEnabledSubnetsOnly(t *testing.T) {
	e := newTestEnv(t)
	on, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24", ScanEnabled: true})
	off, _ := e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.2.0/24"})
	cctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { e.svc.RunScheduler(cctx, time.Hour); close(done) }()
	waitFor(t, func() bool { run, _ := e.st.LastScanRun(ctx, on.ID); return run != nil && run.FinishedAt != nil })
	cancel()
	<-done
	run, _ := e.st.LastScanRun(ctx, on.ID)
	none, _ := e.st.LastScanRun(ctx, off.ID)
	if run.Trigger != "scheduled" || none != nil {
		t.Fatalf("on=%+v off=%+v", run, none)
	}
}
```

- [ ] **Step 2: Run the tests to see them fail**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/inventory/`
Expected: FAIL, `undefined: classify`, `undefined: Status` … (`Status` the type is new; the `Status` method from Task 7 lives on `*Service`, so there is no clash).

- [ ] **Step 3: Implement**

`internal/inventory/ipmap.go`:
```go
package inventory

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"

	"ipam/internal/kea"
	"ipam/internal/scanner"
	"ipam/internal/store"
)

type Status string

const (
	StatusReserved Status = "reserved"
	StatusDHCP     Status = "dhcp"
	StatusFixed    Status = "fixed"
	StatusOffline  Status = "offline"
	StatusFree     Status = "free"
)

type IPEntry struct {
	IP           string     `json:"ip"`
	Status       Status     `json:"status"`
	Alive        bool       `json:"alive"`
	RTTMs        *float64   `json:"rttMs"`
	MAC          string     `json:"mac"`
	Hostname     string     `json:"hostname"`
	DNSNames     []string   `json:"dnsNames"`
	FirstSeen    *time.Time `json:"firstSeen"`
	LastSeen     *time.Time `json:"lastSeen"`
	LeaseExpires *time.Time `json:"leaseExpires"`
	Label        string     `json:"label"`
	Note         string     `json:"note"`
}

type IPMap struct {
	Subnet    store.Subnet   `json:"subnet"`
	Entries   []IPEntry      `json:"entries"`
	LastScan  *store.ScanRun `json:"lastScan"`
	KeaError  string         `json:"keaError,omitempty"`
	DNSError  string         `json:"dnsError,omitempty"`
	Truncated bool           `json:"truncated"` // only known addresses listed: subnet larger than /22
}

// classify applies the status rules of the spec (section 5.1) in order.
func classify(reserved, leased, alive, seenBefore bool) Status {
	switch {
	case reserved:
		return StatusReserved
	case leased:
		return StatusDHCP
	case alive:
		return StatusFixed
	case seenBefore:
		return StatusOffline
	}
	return StatusFree
}

// IPMap merges scan data, Kea reservations and leases, and AdGuard names for one subnet.
// Kea or AdGuard failures are reported in KeaError/DNSError instead of failing the call.
func (s *Service) IPMap(ctx context.Context, subnetID int64) (IPMap, error) {
	sub, err := s.st.GetSubnet(ctx, subnetID)
	if errors.Is(err, store.ErrNotFound) {
		return IPMap{}, ErrNotFound
	}
	if err != nil {
		return IPMap{}, err
	}
	prefix, err := netip.ParsePrefix(sub.CIDR)
	if err != nil {
		return IPMap{}, err
	}
	m := IPMap{Subnet: sub, Entries: []IPEntry{}}
	if m.LastScan, err = s.st.LastScanRun(ctx, sub.ID); err != nil {
		return IPMap{}, err
	}
	hostList, err := s.st.ListHosts(ctx, sub.ID)
	if err != nil {
		return IPMap{}, err
	}
	hosts := make(map[string]store.Host, len(hostList))
	for _, h := range hostList {
		hosts[h.IP] = h
	}

	reservations := map[string]kea.Reservation{}
	leases := map[string]kea.Lease{}
	if sub.KeaSubnetID != nil {
		rs, err := s.kea.Reservations(ctx, *sub.KeaSubnetID)
		if err != nil {
			m.KeaError = err.Error()
		}
		for _, r := range rs {
			if r.IPAddress != "" {
				reservations[r.IPAddress] = r
			}
		}
	}
	if m.KeaError == "" {
		ls, err := s.kea.Leases(ctx)
		if err != nil {
			m.KeaError = err.Error()
		}
		now := s.now()
		for _, l := range ls {
			if ip, perr := netip.ParseAddr(l.IPAddress); perr == nil && prefix.Contains(ip) && l.Active(now) {
				leases[l.IPAddress] = l
			}
		}
	}
	dnsNames := map[string][]string{}
	if rws, err := s.dns.ListRewrites(ctx); err != nil {
		m.DNSError = err.Error()
	} else {
		for _, rw := range rws {
			dnsNames[rw.Answer] = append(dnsNames[rw.Answer], rw.Domain)
		}
	}

	var addrs []netip.Addr
	if prefix.Bits() >= scanner.MinPrefixBits {
		addrs = scanner.Addresses(prefix)
	} else {
		m.Truncated = true
		seen := map[netip.Addr]bool{}
		add := func(ip string) {
			if a, err := netip.ParseAddr(ip); err == nil && prefix.Contains(a) {
				seen[a] = true
			}
		}
		for ip := range hosts {
			add(ip)
		}
		for ip := range reservations {
			add(ip)
		}
		for ip := range leases {
			add(ip)
		}
		for ip := range dnsNames {
			add(ip)
		}
		for a := range seen {
			addrs = append(addrs, a)
		}
		slices.SortFunc(addrs, func(a, b netip.Addr) int { return a.Compare(b) })
	}

	for _, a := range addrs {
		ip := a.String()
		h, hasHost := hosts[ip]
		r, reserved := reservations[ip]
		l, leased := leases[ip]
		e := IPEntry{IP: ip, Alive: hasHost && h.Alive, DNSNames: dnsNames[ip]}
		if hasHost {
			e.RTTMs, e.FirstSeen, e.LastSeen, e.Label, e.Note = h.LastRTTMs, h.FirstSeen, h.LastSeen, h.Label, h.Note
		}
		if leased {
			exp := l.Expires()
			e.MAC, e.Hostname, e.LeaseExpires = l.HWAddress, l.Hostname, &exp
		}
		if reserved {
			if r.HWAddress != "" {
				e.MAC = r.HWAddress
			}
			if r.Hostname != "" {
				e.Hostname = r.Hostname
			}
		}
		e.Status = classify(reserved, leased, e.Alive, hasHost && h.LastSeen != nil)
		m.Entries = append(m.Entries, e)
	}
	return m, nil
}
```

`internal/inventory/scan.go`:
```go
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
```

- [ ] **Step 4: Run the tests to see them pass**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test -race ./internal/inventory/`
Expected: `ok  	ipam/internal/inventory`

- [ ] **Step 5: Commit**

```bash
git add internal/inventory
git commit -F- <<'EOF'
feat(inventory): IP map status merge, subnet scans and scheduler

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---
### Task 9: Reservations and leases (multi-step changes with rollback)

**Files:**
- Create: `internal/inventory/validate.go`, `internal/inventory/reservations.go`
- Test: `internal/inventory/reservations_test.go`

**Interfaces:**
- Consumes: Task 7 (`Service`, errors, `NormalizeMAC`, `ParseIPv4`, `ValidateDNSName`, `SuggestDNSName`, `logChange`, `backupKeaConfig`, `keaMu`), `scanner.LastAddr`, `kea.IsUnsupported`.
- Produces:
  ```go
  type ReservationView struct { SubnetID int64; HWAddress, IPAddress, Hostname, IdentifierType, Identifier string; ReadOnly bool; DNSName string; DNSLinkBroken bool }
      // json: subnetId hwAddress ipAddress hostname identifierType identifier readOnly dnsName dnsLinkBroken
  type ReservationList struct { Reservations []ReservationView; DNSError string }   // json: reservations dnsError(omitempty)
  type LeaseView struct { IPAddress, HWAddress, Hostname string; SubnetID int64; Expires time.Time; Reserved bool; SuggestedDNSName string }
      // json: ipAddress hwAddress hostname subnetId expires reserved suggestedDnsName
  type ReservationInput struct { SubnetID int64; HWAddress, IPAddress, Hostname, DNSName string; Confirm bool }
      // json: subnetId hwAddress ipAddress hostname dnsName confirm
  type ReservationUpdate struct { ExpectedIPAddress, ExpectedHostname, IPAddress, Hostname string; UpdateDNS, Confirm bool }
      // json: expectedIpAddress expectedHostname ipAddress hostname updateDns confirm
  type ReservationDelete struct { ExpectedIPAddress string; DeleteDNS bool }        // json: expectedIpAddress deleteDns
  type MutationResult struct { Reservation *ReservationView; DNSError string }      // json: reservation(omitempty) dnsError(omitempty)

  func (s *Service) ListReservations(ctx) (ReservationList, error)
  func (s *Service) ListLeases(ctx) ([]LeaseView, error)
  func (s *Service) CreateReservation(ctx, in ReservationInput) (MutationResult, error)
  func (s *Service) UpdateReservation(ctx, subnetID int64, hw string, u ReservationUpdate) (MutationResult, error)
  func (s *Service) DeleteReservation(ctx, subnetID int64, hw string, d ReservationDelete) (MutationResult, error)
  func (s *Service) AttachDNS(ctx, subnetID int64, hw, name string) (MutationResult, error)   // retry / add later / recreate broken
  ```
  Unexported helpers Task 10 uses: `rewriteKey(domain, answer string) string`.

- [ ] **Step 1: Write the failing tests**

`internal/inventory/reservations_test.go`:
```go
package inventory

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"ipam/internal/adguard"
	"ipam/internal/kea"
	"ipam/internal/store"
)

func (e *testEnv) seed(rs ...kea.Reservation) {
	e.kea.mu.Lock()
	defer e.kea.mu.Unlock()
	for _, r := range rs {
		e.kea.reservations[r.SubnetID] = append(e.kea.reservations[r.SubnetID], r)
	}
}

func (e *testEnv) reservation(subnetID int64, hw string) *kea.Reservation {
	r, _ := e.kea.GetReservation(ctx, subnetID, hw)
	return r
}

func activeLease(ip, hw, hostname string) kea.Lease {
	return kea.Lease{IPAddress: ip, HWAddress: hw, Hostname: hostname, SubnetID: 1, CLTT: testNow.Add(-time.Minute).Unix(), ValidLft: 3600}
}

func TestCreateReservationHappyPath(t *testing.T) {
	e := newTestEnv(t)
	res, err := e.svc.CreateReservation(ctx, ReservationInput{
		SubnetID: 1, HWAddress: "AA-BB-CC-DD-EE-01", IPAddress: "192.168.1.50", Hostname: "laptop", DNSName: " Laptop.LAN ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.DNSError != "" || res.Reservation.HWAddress != "aa:bb:cc:dd:ee:01" || res.Reservation.DNSName != "laptop.lan" {
		t.Fatalf("result: %+v / %+v", res, res.Reservation)
	}
	if r := e.reservation(1, "aa:bb:cc:dd:ee:01"); r == nil || r.IPAddress != "192.168.1.50" || r.Hostname != "laptop" {
		t.Fatalf("not in Kea: %+v", r)
	}
	calls := e.kea.callList()
	iGet, iAdd, iWrite := slices.Index(calls, "ConfigGet"), slices.Index(calls, "AddReservation"), slices.Index(calls, "ConfigWrite")
	if !(iGet >= 0 && iGet < iAdd && iAdd < iWrite) {
		t.Fatalf("order must be backup, add, config-write: %v", calls)
	}
	if !e.dns.has("laptop.lan", "192.168.1.50") {
		t.Fatal("rewrite not created")
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); l == nil || l.DNSName != "laptop.lan" || l.IP != "192.168.1.50" {
		t.Fatalf("link: %+v", l)
	}
	if entries, _ := os.ReadDir(e.backupDir); len(entries) != 1 {
		t.Fatalf("want 1 backup, got %d", len(entries))
	}
	got := strings.Join(e.changeActions(t), " ")
	if !containsAll(got, "kea.backup:ok", "kea.reservation-add:ok", "kea.config-write:ok", "adguard.rewrite-add:ok") {
		t.Fatalf("change log: %s", got)
	}
}

func TestCreateValidation(t *testing.T) {
	cases := map[string]ReservationInput{
		"bad mac":        {SubnetID: 1, HWAddress: "nope", IPAddress: "192.168.1.50"},
		"bad ip":         {SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1"},
		"outside":        {SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "10.0.0.5"},
		"network":        {SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.0"},
		"broadcast":      {SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.255"},
		"unknown subnet": {SubnetID: 9, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"},
		"hostname space": {SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50", Hostname: "my laptop"},
		"bad dns":        {SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50", DNSName: "bad name.lan"},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			e := newTestEnv(t)
			_, err := e.svc.CreateReservation(ctx, in)
			wantErr[*ValidationError](t, err)
			if slices.Contains(e.kea.callList(), "AddReservation") {
				t.Fatal("Kea must not be changed when validation fails")
			}
		})
	}
}

// Review focus 3.
func TestCreateDuplicateMACInOtherFormat(t *testing.T) {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.40"})
	_, err := e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "AABB.CCDD.EE01", IPAddress: "192.168.1.50"})
	if ve := wantErr[*ValidationError](t, err); !containsAll(ve.Msg, "already has a reservation", "192.168.1.40") {
		t.Fatalf("message: %s", ve.Msg)
	}
}

func TestCreateDuplicateIP(t *testing.T) {
	e := newTestEnv(t)
	e.seed(
		kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:02", IPAddress: "192.168.1.50"},
		kea.Reservation{SubnetID: 1, ClientID: "01aabbcc000009", IPAddress: "192.168.1.30"},
	)
	_, err := e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	if ve := wantErr[*ValidationError](t, err); !containsAll(ve.Msg, "already reserved", "aa:bb:cc:dd:ee:02") {
		t.Fatalf("message: %s", ve.Msg)
	}
	_, err = e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.30"})
	if ve := wantErr[*ValidationError](t, err); !containsAll(ve.Msg, "01aabbcc000009") {
		t.Fatalf("message: %s", ve.Msg)
	}
}

func TestCreateWarningsNeedConfirmation(t *testing.T) {
	e := newTestEnv(t)
	e.kea.leases = []kea.Lease{activeLease("192.168.1.150", "aa:bb:cc:00:01:50", "laptop")}
	in := ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.150"}
	_, err := e.svc.CreateReservation(ctx, in)
	ce := wantErr[*ConfirmError](t, err)
	if len(ce.Warnings) != 2 || !strings.Contains(ce.Warnings[0], "leased to aa:bb:cc:00:01:50") || !strings.Contains(ce.Warnings[1], "dynamic pool") {
		t.Fatalf("warnings: %q", ce.Warnings)
	}
	if e.reservation(1, "aa:bb:cc:dd:ee:01") != nil {
		t.Fatal("nothing may change before confirmation")
	}
	in.Confirm = true
	if _, err := e.svc.CreateReservation(ctx, in); err != nil {
		t.Fatalf("confirmed create: %v", err)
	}
}

func TestConvertOwnLeaseOnlyWarnsAboutPool(t *testing.T) {
	e := newTestEnv(t)
	e.kea.leases = []kea.Lease{activeLease("192.168.1.150", "aa:bb:cc:00:01:50", "laptop")}
	_, err := e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:00:01:50", IPAddress: "192.168.1.150"})
	ce := wantErr[*ConfirmError](t, err)
	if len(ce.Warnings) != 1 || !strings.Contains(ce.Warnings[0], "dynamic pool") {
		t.Fatalf("the device's own lease must not warn: %q", ce.Warnings)
	}
}

func TestCreateConfigWriteFailureRollsBack(t *testing.T) {
	e := newTestEnv(t)
	e.kea.fail["ConfigWrite"] = errors.New("permission denied")
	_, err := e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50", DNSName: "x.lan"})
	se := wantErr[*StepError](t, err)
	if se.Step != "save Kea config" || !strings.Contains(se.Error(), "undone") {
		t.Fatalf("step error: %v", se)
	}
	if e.reservation(1, "aa:bb:cc:dd:ee:01") != nil {
		t.Fatal("reservation must be removed from Kea's memory again")
	}
	if len(e.dns.rewrites) != 0 {
		t.Fatal("DNS must not be touched after a failed config-write")
	}
	if !strings.Contains(strings.Join(e.changeActions(t), " "), "kea.rollback:ok") {
		t.Fatalf("rollback not logged: %v", e.changeActions(t))
	}
}

func TestCreateDNSFailureKeepsReservation(t *testing.T) {
	e := newTestEnv(t)
	e.dns.fail["AddRewrite"] = errors.New("adguard down")
	res, err := e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50", DNSName: "laptop.lan"})
	if err != nil {
		t.Fatalf("a DNS failure is not a failed create: %v", err)
	}
	if !strings.Contains(res.DNSError, "adguard down") || res.Reservation.DNSName != "" {
		t.Fatalf("result: %+v", res)
	}
	if e.reservation(1, "aa:bb:cc:dd:ee:01") == nil {
		t.Fatal("reservation must stay")
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); l != nil {
		t.Fatal("no link without a rewrite")
	}
	// Retry DNS later.
	delete(e.dns.fail, "AddRewrite")
	res, err = e.svc.AttachDNS(ctx, 1, "AA:BB:CC:DD:EE:01", "laptop.lan")
	if err != nil || res.Reservation.DNSName != "laptop.lan" || !e.dns.has("laptop.lan", "192.168.1.50") {
		t.Fatalf("retry: %+v, %v", res, err)
	}
}

// Review focus 4: AdGuard would accept a second identical rewrite; the app reuses the existing one.
func TestAttachReusesIdenticalRewrite(t *testing.T) {
	e := newTestEnv(t)
	e.dns.rewrites = []adguard.Rewrite{{Domain: "laptop.lan", Answer: "192.168.1.50"}}
	if _, err := e.svc.CreateReservation(ctx, ReservationInput{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50", DNSName: "laptop.lan"}); err != nil {
		t.Fatal(err)
	}
	if len(e.dns.rewrites) != 1 {
		t.Fatalf("duplicate rewrite added: %+v", e.dns.rewrites)
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); l == nil {
		t.Fatal("link must still be recorded")
	}
}

func TestAttachDNSErrors(t *testing.T) {
	e := newTestEnv(t)
	if _, err := e.svc.AttachDNS(ctx, 1, "aa:bb:cc:dd:ee:99", "x.lan"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "old.lan"})
	e.dns.rewrites = []adguard.Rewrite{{Domain: "old.lan", Answer: "192.168.1.50"}}
	_, err := e.svc.AttachDNS(ctx, 1, "aa:bb:cc:dd:ee:01", "new.lan")
	wantErr[*ValidationError](t, err)
}

// Review focus 1.
func TestUpdateKeepsExtraKeaFields(t *testing.T) {
	e := newTestEnv(t)
	var r kea.Reservation
	json.Unmarshal([]byte(`{"subnet-id":1,"hw-address":"aa:bb:cc:dd:ee:01","ip-address":"192.168.1.50","hostname":"nas","option-data":[{"name":"domain-name-servers","data":"192.168.1.53"}]}`), &r)
	e.seed(r)
	res, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{
		ExpectedIPAddress: "192.168.1.50", ExpectedHostname: "nas", IPAddress: "192.168.1.51", Hostname: "nas",
	})
	if err != nil || res.Reservation.IPAddress != "192.168.1.51" {
		t.Fatalf("update: %+v, %v", res, err)
	}
	b, _ := json.Marshal(e.reservation(1, "aa:bb:cc:dd:ee:01"))
	if !containsAll(string(b), `"ip-address":"192.168.1.51"`, `"option-data"`, "192.168.1.53") {
		t.Fatalf("extra fields lost: %s", b)
	}
	if !slices.Contains(e.kea.callList(), "ConfigWrite") {
		t.Fatal("config-write missing")
	}
}

func TestUpdateConflict(t *testing.T) {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.52", Hostname: "nas"})
	_, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{ExpectedIPAddress: "192.168.1.50", ExpectedHostname: "nas", IPAddress: "192.168.1.51"})
	wantErr[*ConflictError](t, err)
	if slices.Contains(e.kea.callList(), "UpdateReservation") {
		t.Fatal("must not update after a conflict")
	}
	if _, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:99", ReservationUpdate{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestUpdateMovesLinkedDNS(t *testing.T) {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50", Hostname: "nas"})
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"})
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	res, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{
		ExpectedIPAddress: "192.168.1.50", ExpectedHostname: "nas", IPAddress: "192.168.1.51", Hostname: "nas", UpdateDNS: true,
	})
	if err != nil || res.DNSError != "" || res.Reservation.DNSName != "nas.lan" {
		t.Fatalf("update: %+v, %v", res, err)
	}
	if !e.dns.has("nas.lan", "192.168.1.51") || e.dns.has("nas.lan", "192.168.1.50") {
		t.Fatalf("rewrite not moved: %+v", e.dns.rewrites)
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); l.IP != "192.168.1.51" {
		t.Fatalf("link not moved: %+v", l)
	}
}

func TestUpdateWithoutReservationUpdateCommand(t *testing.T) {
	e := newTestEnv(t)
	e.kea.noUpdate = true
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	if _, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{ExpectedIPAddress: "192.168.1.50", IPAddress: "192.168.1.51"}); err != nil {
		t.Fatal(err)
	}
	if r := e.reservation(1, "aa:bb:cc:dd:ee:01"); r.IPAddress != "192.168.1.51" {
		t.Fatalf("not updated via delete+add: %+v", r)
	}
}

func TestUpdateConfigWriteFailureRestores(t *testing.T) {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	e.kea.fail["ConfigWrite"] = errors.New("disk full")
	_, err := e.svc.UpdateReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationUpdate{ExpectedIPAddress: "192.168.1.50", IPAddress: "192.168.1.51"})
	if se := wantErr[*StepError](t, err); se.Step != "save Kea config" {
		t.Fatalf("step: %s", se.Step)
	}
	if r := e.reservation(1, "aa:bb:cc:dd:ee:01"); r.IPAddress != "192.168.1.50" {
		t.Fatalf("old reservation not restored: %+v", r)
	}
}

func setupLinked(t *testing.T) *testEnv {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"})
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"})
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	return e
}

func TestDeleteWithDNS(t *testing.T) {
	e := setupLinked(t)
	res, err := e.svc.DeleteReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationDelete{ExpectedIPAddress: "192.168.1.50", DeleteDNS: true})
	if err != nil || res.DNSError != "" {
		t.Fatalf("delete: %+v, %v", res, err)
	}
	l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01")
	if e.reservation(1, "aa:bb:cc:dd:ee:01") != nil || len(e.dns.rewrites) != 0 || l != nil {
		t.Fatalf("leftovers: rewrites=%+v link=%+v", e.dns.rewrites, l)
	}
}

func TestDeleteKeepsRewriteWhenNotAsked(t *testing.T) {
	e := setupLinked(t)
	if _, err := e.svc.DeleteReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationDelete{ExpectedIPAddress: "192.168.1.50"}); err != nil {
		t.Fatal(err)
	}
	l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01")
	if !e.dns.has("nas.lan", "192.168.1.50") || l != nil {
		t.Fatalf("rewrite must stay, link must go: rewrites=%+v link=%+v", e.dns.rewrites, l)
	}
}

func TestDeleteDNSFailureKeepsLink(t *testing.T) {
	e := setupLinked(t)
	e.dns.fail["DeleteRewrite"] = errors.New("adguard down")
	res, err := e.svc.DeleteReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationDelete{ExpectedIPAddress: "192.168.1.50", DeleteDNS: true})
	if err != nil || !strings.Contains(res.DNSError, "adguard down") {
		t.Fatalf("delete: %+v, %v", res, err)
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); l == nil {
		t.Fatal("link must stay so the name shows up as needing attention")
	}
}

func TestDeleteErrors(t *testing.T) {
	e := setupLinked(t)
	if _, err := e.svc.DeleteReservation(ctx, 1, "aa:bb:cc:dd:ee:99", ReservationDelete{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	_, err := e.svc.DeleteReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationDelete{ExpectedIPAddress: "192.168.1.99"})
	wantErr[*ConflictError](t, err)
	e.kea.fail["ConfigWrite"] = errors.New("disk full")
	_, err = e.svc.DeleteReservation(ctx, 1, "aa:bb:cc:dd:ee:01", ReservationDelete{ExpectedIPAddress: "192.168.1.50"})
	wantErr[*StepError](t, err)
	if e.reservation(1, "aa:bb:cc:dd:ee:01") == nil {
		t.Fatal("reservation must be re-added after a failed config-write")
	}
}

// Review focus 2: non-MAC reservations are listed read-only.
func TestListReservations(t *testing.T) {
	e := newTestEnv(t)
	e.seed(
		kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:02", IPAddress: "192.168.1.60"},
		kea.Reservation{SubnetID: 1, ClientID: "01aabbcc000009", IPAddress: "192.168.1.30", Hostname: "printer"},
		kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IPAddress: "192.168.1.50"},
	)
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"})
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:02", IP: "192.168.1.60", DNSName: "gone.lan"})
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	list, err := e.svc.ListReservations(ctx)
	if err != nil || len(list.Reservations) != 3 {
		t.Fatalf("got %+v, %v", list, err)
	}
	r := list.Reservations
	if r[0].IPAddress != "192.168.1.30" || r[1].IPAddress != "192.168.1.50" || r[2].IPAddress != "192.168.1.60" {
		t.Fatalf("not sorted by IP: %+v", r)
	}
	if !r[0].ReadOnly || r[0].IdentifierType != "client-id" || r[0].Identifier != "01aabbcc000009" {
		t.Fatalf("client-id reservation: %+v", r[0])
	}
	if r[1].ReadOnly || r[1].DNSName != "nas.lan" || r[1].DNSLinkBroken {
		t.Fatalf("linked reservation: %+v", r[1])
	}
	if r[2].DNSName != "gone.lan" || !r[2].DNSLinkBroken {
		t.Fatalf("broken link: %+v", r[2])
	}
	e.dns.fail["ListRewrites"] = errors.New("adguard down")
	list, err = e.svc.ListReservations(ctx)
	if err != nil || list.DNSError == "" || list.Reservations[2].DNSLinkBroken {
		t.Fatalf("with AdGuard down links are unknown, not broken: %+v, %v", list, err)
	}
	e.kea.fail["Subnets"] = errors.New("connection refused")
	_, err = e.svc.ListReservations(ctx)
	wantErr[*UnavailableError](t, err)
}

func TestListLeases(t *testing.T) {
	e := newTestEnv(t)
	e.seed(kea.Reservation{SubnetID: 1, HWAddress: "aa:bb:cc:00:01:51", IPAddress: "192.168.1.20"})
	expired := activeLease("192.168.1.152", "aa:bb:cc:00:01:52", "old")
	expired.ValidLft = 10
	e.kea.leases = []kea.Lease{
		activeLease("192.168.1.151", "AA:BB:CC:00:01:51", "Living Room TV"),
		activeLease("192.168.1.150", "aa:bb:cc:00:01:50", "laptop"),
		expired,
	}
	leases, err := e.svc.ListLeases(ctx)
	if err != nil || len(leases) != 2 {
		t.Fatalf("got %+v, %v", leases, err)
	}
	if leases[0].IPAddress != "192.168.1.150" || leases[0].Reserved || leases[0].SuggestedDNSName != "laptop.lan" {
		t.Fatalf("lease 0: %+v", leases[0])
	}
	if !leases[1].Reserved || leases[1].HWAddress != "aa:bb:cc:00:01:51" || leases[1].SuggestedDNSName != "living-room-tv.lan" {
		t.Fatalf("lease 1: %+v", leases[1])
	}
}
```

- [ ] **Step 2: Run the tests to see them fail**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/inventory/`
Expected: FAIL, `undefined: ReservationInput` (and others).

- [ ] **Step 3: Implement validation**

`internal/inventory/validate.go`:
```go
package inventory

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	"ipam/internal/kea"
	"ipam/internal/scanner"
)

type checkedReservation struct {
	hw       string
	ip       netip.Addr
	hostname string
	dnsName  string
}

func findKeaSubnet(subs []kea.Subnet, id int64) (kea.Subnet, bool) {
	for _, s := range subs {
		if s.ID == id {
			return s, true
		}
	}
	return kea.Subnet{}, false
}

func normalizedOrRaw(mac string) string {
	if n, err := NormalizeMAC(mac); err == nil {
		return n
	}
	return mac
}

// validateReservation checks input against Kea's current state. Errors block the
// change; warnings need the user's confirmation. editing=true skips the
// "MAC already reserved" check, because the MAC is the reservation being edited.
func (s *Service) validateReservation(ctx context.Context, in ReservationInput, editing bool) (checkedReservation, []string, error) {
	var c checkedReservation
	var err error
	if c.hw, err = NormalizeMAC(in.HWAddress); err != nil {
		return c, nil, err
	}
	if c.ip, err = ParseIPv4(in.IPAddress); err != nil {
		return c, nil, err
	}
	c.hostname = strings.TrimSpace(in.Hostname)
	if strings.ContainsAny(c.hostname, " \t\n") {
		return c, nil, invalid("hostname %q must not contain spaces", c.hostname)
	}
	c.dnsName = strings.ToLower(strings.TrimSpace(in.DNSName))
	if c.dnsName != "" {
		if err := ValidateDNSName(c.dnsName); err != nil {
			return c, nil, err
		}
	}

	subs, err := s.kea.Subnets(ctx)
	if err != nil {
		return c, nil, &StepError{Step: "read Kea subnets", Err: err}
	}
	sub, ok := findKeaSubnet(subs, in.SubnetID)
	if !ok {
		return c, nil, invalid("Kea has no subnet with ID %d", in.SubnetID)
	}
	prefix, err := netip.ParsePrefix(sub.CIDR)
	if err != nil {
		return c, nil, fmt.Errorf("Kea subnet %d has a bad CIDR %q", sub.ID, sub.CIDR)
	}
	prefix = prefix.Masked()
	if !prefix.Contains(c.ip) {
		return c, nil, invalid("%s is outside subnet %s", c.ip, prefix)
	}
	if prefix.Bits() <= 30 && (c.ip == prefix.Addr() || c.ip == scanner.LastAddr(prefix)) {
		return c, nil, invalid("%s is the network or broadcast address of %s", c.ip, prefix)
	}

	existing, err := s.kea.Reservations(ctx, sub.ID)
	if err != nil {
		return c, nil, &StepError{Step: "read Kea reservations", Err: err}
	}
	for _, r := range existing {
		rhw := ""
		if r.HWAddress != "" {
			rhw = normalizedOrRaw(r.HWAddress)
		}
		if !editing && rhw == c.hw {
			return c, nil, invalid("%s already has a reservation in this subnet (%s)", c.hw, r.IPAddress)
		}
		if r.IPAddress == c.ip.String() && rhw != c.hw {
			owner := rhw
			if owner == "" {
				_, owner = r.Identifier()
			}
			return c, nil, invalid("%s is already reserved for %s", c.ip, owner)
		}
	}

	var warnings []string
	leases, err := s.kea.Leases(ctx)
	if err != nil {
		return c, nil, &StepError{Step: "read Kea leases", Err: err}
	}
	now := s.now()
	for _, l := range leases {
		if l.IPAddress != c.ip.String() || !l.Active(now) || normalizedOrRaw(l.HWAddress) == c.hw {
			continue
		}
		host := l.Hostname
		if host == "" {
			host = "no hostname"
		}
		warnings = append(warnings, fmt.Sprintf("%s is currently leased to %s (%s). That device keeps the address until its lease ends.",
			c.ip, normalizedOrRaw(l.HWAddress), host))
	}
	for _, p := range sub.Pools {
		if p.Contains(c.ip) {
			warnings = append(warnings, fmt.Sprintf("%s is inside the dynamic pool %s-%s. That works, but an address outside the pool is cleaner.",
				c.ip, p.Start, p.End))
		}
	}
	if c.dnsName != "" {
		if rws, err := s.dns.ListRewrites(ctx); err == nil {
			for _, rw := range rws {
				if strings.EqualFold(rw.Domain, c.dnsName) && rw.Answer != c.ip.String() {
					warnings = append(warnings, fmt.Sprintf("DNS name %s already points to %s; AdGuard will return both addresses.", c.dnsName, rw.Answer))
				}
			}
		}
	}
	return c, warnings, nil
}
```

- [ ] **Step 4: Implement reservations and leases**

`internal/inventory/reservations.go`:
```go
package inventory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"ipam/internal/adguard"
	"ipam/internal/kea"
	"ipam/internal/store"
)

type ReservationView struct {
	SubnetID       int64  `json:"subnetId"`
	HWAddress      string `json:"hwAddress"`
	IPAddress      string `json:"ipAddress"`
	Hostname       string `json:"hostname"`
	IdentifierType string `json:"identifierType"`
	Identifier     string `json:"identifier"`
	ReadOnly       bool   `json:"readOnly"` // identified by something other than a MAC: not editable here
	DNSName        string `json:"dnsName"`
	DNSLinkBroken  bool   `json:"dnsLinkBroken"`
}

type ReservationList struct {
	Reservations []ReservationView `json:"reservations"`
	DNSError     string            `json:"dnsError,omitempty"`
}

type LeaseView struct {
	IPAddress        string    `json:"ipAddress"`
	HWAddress        string    `json:"hwAddress"`
	Hostname         string    `json:"hostname"`
	SubnetID         int64     `json:"subnetId"`
	Expires          time.Time `json:"expires"`
	Reserved         bool      `json:"reserved"`
	SuggestedDNSName string    `json:"suggestedDnsName"`
}

type ReservationInput struct {
	SubnetID  int64  `json:"subnetId"`
	HWAddress string `json:"hwAddress"`
	IPAddress string `json:"ipAddress"`
	Hostname  string `json:"hostname"`
	DNSName   string `json:"dnsName"`
	Confirm   bool   `json:"confirm"`
}

type ReservationUpdate struct {
	ExpectedIPAddress string `json:"expectedIpAddress"`
	ExpectedHostname  string `json:"expectedHostname"`
	IPAddress         string `json:"ipAddress"`
	Hostname          string `json:"hostname"`
	UpdateDNS         bool   `json:"updateDns"`
	Confirm           bool   `json:"confirm"`
}

type ReservationDelete struct {
	ExpectedIPAddress string `json:"expectedIpAddress"`
	DeleteDNS         bool   `json:"deleteDns"`
}

type MutationResult struct {
	Reservation *ReservationView `json:"reservation,omitempty"`
	DNSError    string           `json:"dnsError,omitempty"`
}

func linkKey(subnetID int64, hw string) string { return fmt.Sprintf("%d|%s", subnetID, hw) }

func rewriteKey(domain, answer string) string { return strings.ToLower(domain) + "|" + answer }

func compareIP(a, b string) int {
	x, errX := netip.ParseAddr(a)
	y, errY := netip.ParseAddr(b)
	if errX != nil || errY != nil {
		return strings.Compare(a, b)
	}
	return x.Compare(y)
}

func viewOf(r kea.Reservation) ReservationView {
	typ, id := r.Identifier()
	v := ReservationView{
		SubnetID: r.SubnetID, IPAddress: r.IPAddress, Hostname: r.Hostname,
		IdentifierType: typ, Identifier: id, ReadOnly: typ != "hw-address",
	}
	if r.HWAddress != "" {
		v.HWAddress = normalizedOrRaw(r.HWAddress)
		v.Identifier = v.HWAddress
	}
	return v
}

func (s *Service) rewriteSet(ctx context.Context) (map[string]bool, error) {
	rws, err := s.dns.ListRewrites(ctx)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(rws))
	for _, rw := range rws {
		set[rewriteKey(rw.Domain, rw.Answer)] = true
	}
	return set, nil
}

// ListReservations lists every reservation of every Kea subnet with its linked DNS name.
func (s *Service) ListReservations(ctx context.Context) (ReservationList, error) {
	subs, err := s.kea.Subnets(ctx)
	if err != nil {
		return ReservationList{}, unavailable("Kea", err)
	}
	links, err := s.st.ListDNSLinks(ctx)
	if err != nil {
		return ReservationList{}, err
	}
	byKey := make(map[string]store.DNSLink, len(links))
	for _, l := range links {
		byKey[linkKey(l.KeaSubnetID, l.HWAddress)] = l
	}
	out := ReservationList{Reservations: []ReservationView{}}
	rwSet, dnsErr := s.rewriteSet(ctx)
	if dnsErr != nil {
		out.DNSError = dnsErr.Error()
	}
	for _, sub := range subs {
		rs, err := s.kea.Reservations(ctx, sub.ID)
		if err != nil {
			return ReservationList{}, unavailable("Kea", err)
		}
		for _, r := range rs {
			v := viewOf(r)
			if l, ok := byKey[linkKey(v.SubnetID, v.HWAddress)]; ok && !v.ReadOnly {
				v.DNSName = l.DNSName
				v.DNSLinkBroken = dnsErr == nil && !rwSet[rewriteKey(l.DNSName, l.IP)]
			}
			out.Reservations = append(out.Reservations, v)
		}
	}
	slices.SortFunc(out.Reservations, func(a, b ReservationView) int {
		if c := cmp.Compare(a.SubnetID, b.SubnetID); c != 0 {
			return c
		}
		return compareIP(a.IPAddress, b.IPAddress)
	})
	return out, nil
}

// ListLeases lists active leases, marking those whose device or address already has a reservation.
func (s *Service) ListLeases(ctx context.Context) ([]LeaseView, error) {
	leases, err := s.kea.Leases(ctx)
	if err != nil {
		return nil, unavailable("Kea", err)
	}
	now := s.now()
	reserved := map[string]bool{}
	fetched := map[int64]bool{}
	out := []LeaseView{}
	for _, l := range leases {
		if !l.Active(now) {
			continue
		}
		if !fetched[l.SubnetID] {
			fetched[l.SubnetID] = true
			rs, err := s.kea.Reservations(ctx, l.SubnetID)
			if err != nil {
				return nil, unavailable("Kea", err)
			}
			for _, r := range rs {
				if r.HWAddress != "" {
					reserved[linkKey(l.SubnetID, normalizedOrRaw(r.HWAddress))] = true
				}
				if r.IPAddress != "" {
					reserved[linkKey(l.SubnetID, r.IPAddress)] = true
				}
			}
		}
		hw := normalizedOrRaw(l.HWAddress)
		out = append(out, LeaseView{
			IPAddress: l.IPAddress, HWAddress: hw, Hostname: l.Hostname, SubnetID: l.SubnetID, Expires: l.Expires(),
			Reserved:         reserved[linkKey(l.SubnetID, hw)] || reserved[linkKey(l.SubnetID, l.IPAddress)],
			SuggestedDNSName: SuggestDNSName(l.Hostname, s.domain),
		})
	}
	slices.SortFunc(out, func(a, b LeaseView) int { return compareIP(a.IPAddress, b.IPAddress) })
	return out, nil
}

func withRollback(err, rbErr error) error {
	if rbErr == nil {
		return fmt.Errorf("%w (the change was undone in Kea's memory)", err)
	}
	return fmt.Errorf("%w; undoing the change also failed: %v. Kea's memory and its config file now differ: check Kea", err, rbErr)
}

func (s *Service) backup(ctx context.Context, target string) error {
	err := s.backupKeaConfig(ctx)
	s.logChange(ctx, "kea.backup", target, nil, err)
	if err != nil {
		return &StepError{Step: "back up Kea config", Err: err}
	}
	return nil
}

// configWrite saves Kea's config; on failure it runs undo and reports both results.
func (s *Service) configWrite(ctx context.Context, target string, undo func() error) error {
	err := s.kea.ConfigWrite(ctx)
	s.logChange(ctx, "kea.config-write", target, nil, err)
	if err == nil {
		return nil
	}
	rbErr := undo()
	s.logChange(ctx, "kea.rollback", target, nil, rbErr)
	return &StepError{Step: "save Kea config", Err: withRollback(err, rbErr)}
}

// CreateReservation: validate, back up, reservation-add, config-write (undo on failure), then optional DNS.
func (s *Service) CreateReservation(ctx context.Context, in ReservationInput) (MutationResult, error) {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	c, warnings, err := s.validateReservation(ctx, in, false)
	if err != nil {
		return MutationResult{}, err
	}
	if len(warnings) > 0 && !in.Confirm {
		return MutationResult{}, &ConfirmError{Warnings: warnings}
	}
	target := fmt.Sprintf("subnet %d / %s", in.SubnetID, c.hw)
	r := kea.Reservation{SubnetID: in.SubnetID, HWAddress: c.hw, IPAddress: c.ip.String(), Hostname: c.hostname}
	if err := s.backup(ctx, target); err != nil {
		return MutationResult{}, err
	}
	err = s.kea.AddReservation(ctx, r)
	s.logChange(ctx, "kea.reservation-add", target, r, err)
	if err != nil {
		return MutationResult{}, &StepError{Step: "add reservation", Err: err}
	}
	if err := s.configWrite(ctx, target, func() error { return s.kea.DeleteReservation(ctx, r.SubnetID, r.HWAddress) }); err != nil {
		return MutationResult{}, err
	}
	v := viewOf(r)
	res := MutationResult{Reservation: &v}
	if c.dnsName != "" {
		if err := s.attachDNS(ctx, r, c.dnsName); err != nil {
			res.DNSError = err.Error()
		} else {
			v.DNSName = c.dnsName
		}
	}
	return res, nil
}

// attachDNS creates the rewrite name → reservation IP (reusing an identical existing one) and records the link.
func (s *Service) attachDNS(ctx context.Context, r kea.Reservation, name string) error {
	rw := adguard.Rewrite{Domain: name, Answer: r.IPAddress}
	existing, err := s.dns.ListRewrites(ctx)
	if err != nil {
		s.logChange(ctx, "adguard.rewrite-add", name, rw, err)
		return err
	}
	exists := false
	for _, e := range existing {
		if rewriteKey(e.Domain, e.Answer) == rewriteKey(name, r.IPAddress) {
			exists = true
			break
		}
	}
	if !exists {
		err := s.dns.AddRewrite(ctx, rw)
		s.logChange(ctx, "adguard.rewrite-add", name, rw, err)
		if err != nil {
			return err
		}
	}
	return s.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: r.SubnetID, HWAddress: r.HWAddress, IP: r.IPAddress, DNSName: name})
}

// AttachDNS gives an existing reservation a DNS name: used for "Retry DNS", adding a name later, and recreating a broken link.
func (s *Service) AttachDNS(ctx context.Context, subnetID int64, hwIn, nameIn string) (MutationResult, error) {
	hw, err := NormalizeMAC(hwIn)
	if err != nil {
		return MutationResult{}, err
	}
	name := strings.ToLower(strings.TrimSpace(nameIn))
	if err := ValidateDNSName(name); err != nil {
		return MutationResult{}, err
	}
	r, err := s.kea.GetReservation(ctx, subnetID, hw)
	if err != nil {
		return MutationResult{}, unavailable("Kea", err)
	}
	if r == nil {
		return MutationResult{}, ErrNotFound
	}
	link, err := s.st.GetDNSLink(ctx, subnetID, hw)
	if err != nil {
		return MutationResult{}, err
	}
	if link != nil && link.DNSName != name {
		rwSet, err := s.rewriteSet(ctx)
		if err != nil {
			return MutationResult{}, unavailable("AdGuard", err)
		}
		if rwSet[rewriteKey(link.DNSName, link.IP)] {
			return MutationResult{}, invalid("this reservation already has the DNS name %s; change or delete it on the DNS page first", link.DNSName)
		}
	}
	if err := s.attachDNS(ctx, *r, name); err != nil {
		return MutationResult{}, &StepError{Step: "add DNS name", Err: err}
	}
	v := viewOf(*r)
	v.DNSName = name
	return MutationResult{Reservation: &v}, nil
}

// replaceReservation uses reservation-update, or delete+add on Kea versions without it.
func (s *Service) replaceReservation(ctx context.Context, old, new kea.Reservation) error {
	err := s.kea.UpdateReservation(ctx, new)
	if !kea.IsUnsupported(err) {
		return err
	}
	if err := s.kea.DeleteReservation(ctx, old.SubnetID, old.HWAddress); err != nil {
		return err
	}
	if err := s.kea.AddReservation(ctx, new); err != nil {
		if rerr := s.kea.AddReservation(ctx, old); rerr != nil {
			return fmt.Errorf("%w (restoring the old reservation also failed: %v)", err, rerr)
		}
		return err
	}
	return nil
}

// currentReservation re-reads a reservation and checks it still has the IP (and hostname) the user loaded.
func (s *Service) currentReservation(ctx context.Context, subnetID int64, hw, wantIP string, wantHost *string) (*kea.Reservation, error) {
	cur, err := s.kea.GetReservation(ctx, subnetID, hw)
	if err != nil {
		return nil, &StepError{Step: "read reservation", Err: err}
	}
	if cur == nil {
		return nil, ErrNotFound
	}
	if cur.IPAddress != wantIP || (wantHost != nil && cur.Hostname != *wantHost) {
		return nil, &ConflictError{Msg: "the reservation was changed outside this app since you loaded it; reload and try again"}
	}
	return cur, nil
}

// UpdateReservation changes IP and hostname. MAC and subnet identify the reservation and cannot change.
func (s *Service) UpdateReservation(ctx context.Context, subnetID int64, hwIn string, u ReservationUpdate) (MutationResult, error) {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	hw, err := NormalizeMAC(hwIn)
	if err != nil {
		return MutationResult{}, err
	}
	cur, err := s.currentReservation(ctx, subnetID, hw, u.ExpectedIPAddress, &u.ExpectedHostname)
	if err != nil {
		return MutationResult{}, err
	}
	c, warnings, err := s.validateReservation(ctx, ReservationInput{SubnetID: subnetID, HWAddress: hw, IPAddress: u.IPAddress, Hostname: u.Hostname}, true)
	if err != nil {
		return MutationResult{}, err
	}
	if len(warnings) > 0 && !u.Confirm {
		return MutationResult{}, &ConfirmError{Warnings: warnings}
	}
	target := fmt.Sprintf("subnet %d / %s", subnetID, hw)
	old := *cur
	updated := *cur // keeps option-data and other fields
	updated.IPAddress, updated.Hostname = c.ip.String(), c.hostname
	if err := s.backup(ctx, target); err != nil {
		return MutationResult{}, err
	}
	err = s.replaceReservation(ctx, old, updated)
	s.logChange(ctx, "kea.reservation-update", target, map[string]any{"old": old, "new": updated}, err)
	if err != nil {
		return MutationResult{}, &StepError{Step: "update reservation", Err: err}
	}
	if err := s.configWrite(ctx, target, func() error { return s.replaceReservation(ctx, updated, old) }); err != nil {
		return MutationResult{}, err
	}
	v := viewOf(updated)
	res := MutationResult{Reservation: &v}
	link, err := s.st.GetDNSLink(ctx, subnetID, hw)
	if err != nil {
		return res, err
	}
	if link != nil {
		v.DNSName = link.DNSName
		if u.UpdateDNS && link.IP != updated.IPAddress {
			oldRW := adguard.Rewrite{Domain: link.DNSName, Answer: link.IP}
			newRW := adguard.Rewrite{Domain: link.DNSName, Answer: updated.IPAddress}
			err := s.dns.UpdateRewrite(ctx, oldRW, newRW)
			s.logChange(ctx, "adguard.rewrite-update", link.DNSName, map[string]any{"old": oldRW, "new": newRW}, err)
			if err != nil {
				res.DNSError = err.Error()
			} else {
				link.IP = updated.IPAddress
				if err := s.st.UpsertDNSLink(ctx, *link); err != nil {
					return res, err
				}
			}
		}
	}
	return res, nil
}

// DeleteReservation removes a reservation and, if asked, its linked DNS name.
func (s *Service) DeleteReservation(ctx context.Context, subnetID int64, hwIn string, d ReservationDelete) (MutationResult, error) {
	s.keaMu.Lock()
	defer s.keaMu.Unlock()
	hw, err := NormalizeMAC(hwIn)
	if err != nil {
		return MutationResult{}, err
	}
	cur, err := s.currentReservation(ctx, subnetID, hw, d.ExpectedIPAddress, nil)
	if err != nil {
		return MutationResult{}, err
	}
	target := fmt.Sprintf("subnet %d / %s", subnetID, hw)
	if err := s.backup(ctx, target); err != nil {
		return MutationResult{}, err
	}
	err = s.kea.DeleteReservation(ctx, subnetID, hw)
	s.logChange(ctx, "kea.reservation-del", target, cur, err)
	if err != nil && !errors.Is(err, kea.ErrNotFound) {
		return MutationResult{}, &StepError{Step: "delete reservation", Err: err}
	}
	if err := s.configWrite(ctx, target, func() error { return s.kea.AddReservation(ctx, *cur) }); err != nil {
		return MutationResult{}, err
	}
	res := MutationResult{}
	link, err := s.st.GetDNSLink(ctx, subnetID, hw)
	if err != nil || link == nil {
		return res, err
	}
	if d.DeleteDNS {
		rw := adguard.Rewrite{Domain: link.DNSName, Answer: link.IP}
		err := s.dns.DeleteRewrite(ctx, rw)
		s.logChange(ctx, "adguard.rewrite-delete", link.DNSName, rw, err)
		if err != nil {
			res.DNSError = fmt.Sprintf("the reservation was deleted, but DNS name %s could not be deleted: %v. Delete it on the DNS page.", link.DNSName, err)
			return res, nil // keep the link so the name still shows as linked
		}
	}
	return res, s.st.DeleteDNSLink(ctx, subnetID, hw)
}
```

- [ ] **Step 5: Run the tests to see them pass**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test -race ./internal/inventory/`
Expected: `ok  	ipam/internal/inventory`

- [ ] **Step 6: Commit**

```bash
git add internal/inventory
git commit -F- <<'EOF'
feat(inventory): reservations and leases with config-write rollback and DNS links

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---
### Task 10: DNS rewrites

**Files:**
- Create: `internal/inventory/dns.go`
- Test: `internal/inventory/dns_test.go`

**Interfaces:**
- Consumes: Task 7 errors/helpers, Task 9 `rewriteKey`.
- Produces:
  ```go
  type RewriteView struct { Domain, Answer string; Enabled *bool; Link *store.DNSLink }   // json: domain answer enabled(omitempty) link(omitempty)
  type DNSList struct { Rewrites []RewriteView; BrokenLinks []store.DNSLink }           // json: rewrites brokenLinks (never null)
  type RewriteInput struct { Domain, Answer string; Confirm bool }                       // json: domain answer confirm
  func (s *Service) ListDNS(ctx) (DNSList, error)
  func (s *Service) CreateDNS(ctx, in RewriteInput) (RewriteView, error)
  func (s *Service) UpdateDNS(ctx, old adguard.Rewrite, in RewriteInput) (RewriteView, error)
  func (s *Service) DeleteDNS(ctx, r adguard.Rewrite) error
  func (s *Service) ForgetDNSLink(ctx, id int64) error
  ```

- [ ] **Step 1: Write the failing tests**

`internal/inventory/dns_test.go`:
```go
package inventory

import (
	"errors"
	"strings"
	"testing"

	"ipam/internal/adguard"
	"ipam/internal/store"
)

func TestListDNS(t *testing.T) {
	e := newTestEnv(t)
	e.dns.rewrites = []adguard.Rewrite{{Domain: "router.lan", Answer: "192.168.1.1"}, {Domain: "nas.lan", Answer: "192.168.1.50", Enabled: ptr(true)}}
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"})
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:02", IP: "192.168.1.60", DNSName: "gone.lan"})
	list, err := e.svc.ListDNS(ctx)
	if err != nil || len(list.Rewrites) != 2 || len(list.BrokenLinks) != 1 {
		t.Fatalf("got %+v, %v", list, err)
	}
	if list.Rewrites[0].Domain != "nas.lan" || list.Rewrites[0].Link == nil || list.Rewrites[0].Link.HWAddress != "aa:bb:cc:dd:ee:01" {
		t.Fatalf("linked rewrite (sorted first): %+v", list.Rewrites[0])
	}
	if list.Rewrites[1].Link != nil || list.BrokenLinks[0].DNSName != "gone.lan" {
		t.Fatalf("unlinked/broken: %+v %+v", list.Rewrites[1], list.BrokenLinks)
	}
	e.dns.fail["ListRewrites"] = errors.New("down")
	_, err = e.svc.ListDNS(ctx)
	wantErr[*UnavailableError](t, err)
}

func TestCreateDNS(t *testing.T) {
	e := newTestEnv(t)
	e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	v, err := e.svc.CreateDNS(ctx, RewriteInput{Domain: " NAS.lan ", Answer: " 192.168.1.50 "})
	if err != nil || v.Domain != "nas.lan" || v.Answer != "192.168.1.50" || !e.dns.has("nas.lan", "192.168.1.50") {
		t.Fatalf("got %+v, %v", v, err)
	}
	if !strings.Contains(strings.Join(e.changeActions(t), " "), "adguard.rewrite-add:ok") {
		t.Fatal("change not logged")
	}
}

// Review focus 4: AdGuard accepts exact duplicates; the app refuses them.
func TestCreateDNSRejectsExactDuplicate(t *testing.T) {
	e := newTestEnv(t)
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	_, err := e.svc.CreateDNS(ctx, RewriteInput{Domain: "NAS.lan", Answer: "192.168.1.50", Confirm: true})
	wantErr[*ValidationError](t, err)
	if len(e.dns.rewrites) != 1 {
		t.Fatal("duplicate was added")
	}
}

func TestCreateDNSWarnings(t *testing.T) {
	e := newTestEnv(t)
	e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	_, err := e.svc.CreateDNS(ctx, RewriteInput{Domain: "nas.lan", Answer: "192.168.1.51"})
	if ce := wantErr[*ConfirmError](t, err); !strings.Contains(ce.Warnings[0], "already points to 192.168.1.50") {
		t.Fatalf("warnings: %q", ce.Warnings)
	}
	_, err = e.svc.CreateDNS(ctx, RewriteInput{Domain: "far.lan", Answer: "10.9.9.9"})
	if ce := wantErr[*ConfirmError](t, err); !strings.Contains(ce.Warnings[0], "not inside any subnet") {
		t.Fatalf("warnings: %q", ce.Warnings)
	}
	if _, err := e.svc.CreateDNS(ctx, RewriteInput{Domain: "far.lan", Answer: "10.9.9.9", Confirm: true}); err != nil {
		t.Fatalf("confirmed: %v", err)
	}
	if _, err := e.svc.CreateDNS(ctx, RewriteInput{Domain: "*.dev.lan", Answer: "proxy.lan"}); err != nil {
		t.Fatalf("wildcard with host-name answer must be allowed without warnings: %v", err)
	}
	for _, bad := range []RewriteInput{{Domain: "bad name", Answer: "1.2.3.4"}, {Domain: "x.lan", Answer: ""}, {Domain: "x.lan", Answer: "a b"}} {
		_, err := e.svc.CreateDNS(ctx, bad)
		wantErr[*ValidationError](t, err)
	}
}

func TestUpdateLinkedDNS(t *testing.T) {
	e := newTestEnv(t)
	e.svc.CreateSubnet(ctx, SubnetInput{CIDR: "192.168.1.0/24"})
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50", Enabled: ptr(false)}}
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"})
	v, err := e.svc.UpdateDNS(ctx, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.50"}, RewriteInput{Domain: "files.lan", Answer: "192.168.1.51"})
	if err != nil || v.Link == nil || v.Link.DNSName != "files.lan" || v.Link.IP != "192.168.1.51" {
		t.Fatalf("got %+v, %v", v, err)
	}
	if e.dns.rewrites[0].Domain != "files.lan" || e.dns.rewrites[0].Enabled == nil || *e.dns.rewrites[0].Enabled {
		t.Fatalf("rewrite: %+v (enabled flag must be kept)", e.dns.rewrites[0])
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); l.DNSName != "files.lan" || l.IP != "192.168.1.51" {
		t.Fatalf("link: %+v", l)
	}
	// Editing without changing anything is not a duplicate of itself.
	if _, err := e.svc.UpdateDNS(ctx, adguard.Rewrite{Domain: "files.lan", Answer: "192.168.1.51"}, RewriteInput{Domain: "files.lan", Answer: "192.168.1.51"}); err != nil {
		t.Fatalf("no-op edit: %v", err)
	}
	if _, err := e.svc.UpdateDNS(ctx, adguard.Rewrite{Domain: "missing.lan", Answer: "1.2.3.4"}, RewriteInput{Domain: "x.lan", Answer: "1.2.3.4"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestDeleteDNS(t *testing.T) {
	e := newTestEnv(t)
	e.dns.rewrites = []adguard.Rewrite{{Domain: "nas.lan", Answer: "192.168.1.50"}}
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:01", IP: "192.168.1.50", DNSName: "nas.lan"})
	if err := e.svc.DeleteDNS(ctx, adguard.Rewrite{Domain: "NAS.lan", Answer: "192.168.1.50"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := e.st.GetDNSLink(ctx, 1, "aa:bb:cc:dd:ee:01"); len(e.dns.rewrites) != 0 || l != nil {
		t.Fatalf("rewrites=%+v link=%+v", e.dns.rewrites, l)
	}
	if err := e.svc.DeleteDNS(ctx, adguard.Rewrite{Domain: "nas.lan", Answer: "192.168.1.50"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestForgetDNSLink(t *testing.T) {
	e := newTestEnv(t)
	e.st.UpsertDNSLink(ctx, store.DNSLink{KeaSubnetID: 1, HWAddress: "aa:bb:cc:dd:ee:02", IP: "192.168.1.60", DNSName: "gone.lan"})
	links, _ := e.st.ListDNSLinks(ctx)
	if err := e.svc.ForgetDNSLink(ctx, links[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ForgetDNSLink(ctx, links[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}
```

- [ ] **Step 2: Run the tests to see them fail**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/inventory/`
Expected: FAIL, `undefined: RewriteInput` (and others).

- [ ] **Step 3: Implement**

`internal/inventory/dns.go`:
```go
package inventory

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"ipam/internal/adguard"
	"ipam/internal/store"
)

type RewriteView struct {
	Domain  string         `json:"domain"`
	Answer  string         `json:"answer"`
	Enabled *bool          `json:"enabled,omitempty"`
	Link    *store.DNSLink `json:"link,omitempty"`
}

type DNSList struct {
	Rewrites    []RewriteView   `json:"rewrites"`
	BrokenLinks []store.DNSLink `json:"brokenLinks"` // links whose rewrite no longer exists in AdGuard
}

type RewriteInput struct {
	Domain  string `json:"domain"`
	Answer  string `json:"answer"`
	Confirm bool   `json:"confirm"`
}

func sameRewrite(a, b adguard.Rewrite) bool { return rewriteKey(a.Domain, a.Answer) == rewriteKey(b.Domain, b.Answer) }

func (s *Service) ListDNS(ctx context.Context) (DNSList, error) {
	rws, err := s.dns.ListRewrites(ctx)
	if err != nil {
		return DNSList{}, unavailable("AdGuard", err)
	}
	links, err := s.st.ListDNSLinks(ctx)
	if err != nil {
		return DNSList{}, err
	}
	byKey := make(map[string]store.DNSLink, len(links))
	for _, l := range links {
		byKey[rewriteKey(l.DNSName, l.IP)] = l
	}
	used := map[int64]bool{}
	out := DNSList{Rewrites: make([]RewriteView, 0, len(rws)), BrokenLinks: []store.DNSLink{}}
	for _, rw := range rws {
		v := RewriteView{Domain: rw.Domain, Answer: rw.Answer, Enabled: rw.Enabled}
		if l, ok := byKey[rewriteKey(rw.Domain, rw.Answer)]; ok {
			v.Link = &l
			used[l.ID] = true
		}
		out.Rewrites = append(out.Rewrites, v)
	}
	for _, l := range links {
		if !used[l.ID] {
			out.BrokenLinks = append(out.BrokenLinks, l)
		}
	}
	slices.SortFunc(out.Rewrites, func(a, b RewriteView) int {
		if c := strings.Compare(a.Domain, b.Domain); c != 0 {
			return c
		}
		return compareIP(a.Answer, b.Answer)
	})
	return out, nil
}

// checkRewrite validates input against the existing rewrites. skip is the rewrite being edited.
func (s *Service) checkRewrite(ctx context.Context, in RewriteInput, existing []adguard.Rewrite, skip *adguard.Rewrite) (adguard.Rewrite, []string, error) {
	domain := strings.ToLower(strings.TrimSpace(in.Domain))
	if err := ValidateDNSName(domain); err != nil {
		return adguard.Rewrite{}, nil, err
	}
	answer := strings.TrimSpace(in.Answer)
	if answer == "" || strings.ContainsAny(answer, " \t") {
		return adguard.Rewrite{}, nil, invalid("the answer must be an IP address or a host name, without spaces")
	}
	var warnings []string
	for _, e := range existing {
		if skip != nil && sameRewrite(e, *skip) {
			continue
		}
		if sameRewrite(e, adguard.Rewrite{Domain: domain, Answer: answer}) {
			return adguard.Rewrite{}, nil, invalid("%s → %s already exists", domain, answer)
		}
		if strings.EqualFold(e.Domain, domain) {
			warnings = append(warnings, fmt.Sprintf("%s already points to %s; AdGuard will return both answers.", domain, e.Answer))
		}
	}
	if ip, err := netip.ParseAddr(answer); err == nil && ip.Is4() {
		subs, err := s.st.ListSubnets(ctx)
		if err != nil {
			return adguard.Rewrite{}, nil, err
		}
		inside := false
		for _, sub := range subs {
			if p, err := netip.ParsePrefix(sub.CIDR); err == nil && p.Contains(ip) {
				inside = true
				break
			}
		}
		if !inside {
			warnings = append(warnings, fmt.Sprintf("%s is not inside any subnet known to this app.", ip))
		}
	}
	return adguard.Rewrite{Domain: domain, Answer: answer}, warnings, nil
}

func (s *Service) findRewrite(ctx context.Context, want adguard.Rewrite) ([]adguard.Rewrite, *adguard.Rewrite, error) {
	existing, err := s.dns.ListRewrites(ctx)
	if err != nil {
		return nil, nil, unavailable("AdGuard", err)
	}
	for i := range existing {
		if sameRewrite(existing[i], want) {
			return existing, &existing[i], nil
		}
	}
	return existing, nil, nil
}

func (s *Service) linkFor(ctx context.Context, rw adguard.Rewrite) (*store.DNSLink, error) {
	links, err := s.st.ListDNSLinks(ctx)
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		if rewriteKey(l.DNSName, l.IP) == rewriteKey(rw.Domain, rw.Answer) {
			return &l, nil
		}
	}
	return nil, nil
}

func (s *Service) CreateDNS(ctx context.Context, in RewriteInput) (RewriteView, error) {
	existing, err := s.dns.ListRewrites(ctx)
	if err != nil {
		return RewriteView{}, unavailable("AdGuard", err)
	}
	rw, warnings, err := s.checkRewrite(ctx, in, existing, nil)
	if err != nil {
		return RewriteView{}, err
	}
	if len(warnings) > 0 && !in.Confirm {
		return RewriteView{}, &ConfirmError{Warnings: warnings}
	}
	err = s.dns.AddRewrite(ctx, rw)
	s.logChange(ctx, "adguard.rewrite-add", rw.Domain, rw, err)
	if err != nil {
		return RewriteView{}, &StepError{Step: "add DNS rewrite", Err: err}
	}
	return RewriteView{Domain: rw.Domain, Answer: rw.Answer}, nil
}

// UpdateDNS replaces old with the new domain/answer, keeps AdGuard's enabled flag, and moves a linked reservation's link along.
func (s *Service) UpdateDNS(ctx context.Context, old adguard.Rewrite, in RewriteInput) (RewriteView, error) {
	existing, current, err := s.findRewrite(ctx, old)
	if err != nil {
		return RewriteView{}, err
	}
	if current == nil {
		return RewriteView{}, ErrNotFound
	}
	rw, warnings, err := s.checkRewrite(ctx, in, existing, current)
	if err != nil {
		return RewriteView{}, err
	}
	if len(warnings) > 0 && !in.Confirm {
		return RewriteView{}, &ConfirmError{Warnings: warnings}
	}
	rw.Enabled = current.Enabled
	link, err := s.linkFor(ctx, *current)
	if err != nil {
		return RewriteView{}, err
	}
	err = s.dns.UpdateRewrite(ctx, *current, rw)
	s.logChange(ctx, "adguard.rewrite-update", current.Domain, map[string]any{"old": current, "new": rw}, err)
	if err != nil {
		return RewriteView{}, &StepError{Step: "update DNS rewrite", Err: err}
	}
	v := RewriteView{Domain: rw.Domain, Answer: rw.Answer, Enabled: rw.Enabled}
	if link != nil {
		link.DNSName, link.IP = rw.Domain, rw.Answer
		if err := s.st.UpsertDNSLink(ctx, *link); err != nil {
			return v, err
		}
		v.Link = link
	}
	return v, nil
}

func (s *Service) DeleteDNS(ctx context.Context, r adguard.Rewrite) error {
	_, current, err := s.findRewrite(ctx, r)
	if err != nil {
		return err
	}
	if current == nil {
		return ErrNotFound
	}
	link, err := s.linkFor(ctx, *current)
	if err != nil {
		return err
	}
	err = s.dns.DeleteRewrite(ctx, *current)
	s.logChange(ctx, "adguard.rewrite-delete", current.Domain, current, err)
	if err != nil {
		return &StepError{Step: "delete DNS rewrite", Err: err}
	}
	if link != nil {
		return s.st.DeleteDNSLinkByID(ctx, link.ID)
	}
	return nil
}

// ForgetDNSLink drops a link without touching AdGuard (the "forget" action for broken links).
func (s *Service) ForgetDNSLink(ctx context.Context, id int64) error {
	if err := s.st.DeleteDNSLinkByID(ctx, id); errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	} else {
		return err
	}
}
```

- [ ] **Step 4: Run the tests to see them pass**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go vet ./internal/... && go test -race ./internal/...`
Expected: every package `ok`.

- [ ] **Step 5: Commit**

```bash
git add internal/inventory
git commit -F- <<'EOF'
feat(inventory): DNS rewrite management with duplicate checks and link tracking

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---

### Task 11: Admin login and sessions

**Files:**
- Create: `internal/auth/auth.go`
- Test: `internal/auth/auth_test.go`

**Interfaces:**
- Consumes: `store.Store` session methods (Task 3).
- Produces (package `auth`):
  ```go
  const CookieName = "ipam_session"
  var ErrInvalidCredentials, ErrRateLimited error
  type Auth struct{ /* unexported */ }
  func New(st *store.Store, user, password string) (*Auth, error)
  func (a *Auth) User() string
  func (a *Auth) Login(ctx, user, pass, clientIP string) (token string, expires time.Time, err error)
  func (a *Auth) Logout(ctx, token string) error
  func (a *Auth) Valid(ctx, token string) bool
  func (a *Auth) Middleware(next http.Handler) http.Handler     // 401 {"error":"not signed in"}
  func SetCookie(w http.ResponseWriter, token string, expires time.Time)
  func ClearCookie(w http.ResponseWriter)
  ```

- [ ] **Step 1: Add bcrypt**

```bash
cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go get golang.org/x/crypto/bcrypt
```

- [ ] **Step 2: Write the failing tests**

`internal/auth/auth_test.go`:
```go
package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"ipam/internal/store"
)

var ctx = context.Background()

func newAuth(t *testing.T) (*Auth, *time.Time) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a, err := New(st, "admin", "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	return a, &now
}

func TestLoginAndSession(t *testing.T) {
	a, now := newAuth(t)
	token, exp, err := a.Login(ctx, "admin", "s3cret", "10.0.0.2")
	if err != nil || len(token) < 40 || !exp.Equal(now.Add(7*24*time.Hour)) {
		t.Fatalf("login: %q %v %v", token, exp, err)
	}
	if !a.Valid(ctx, token) || a.Valid(ctx, token+"x") || a.Valid(ctx, "") {
		t.Fatal("validity wrong")
	}
	*now = now.Add(7*24*time.Hour + time.Second)
	if a.Valid(ctx, token) {
		t.Fatal("session must expire after 7 days")
	}
}

func TestLogout(t *testing.T) {
	a, _ := newAuth(t)
	token, _, _ := a.Login(ctx, "admin", "s3cret", "10.0.0.2")
	if err := a.Logout(ctx, token); err != nil {
		t.Fatal(err)
	}
	if a.Valid(ctx, token) {
		t.Fatal("logged-out session still valid")
	}
}

func TestWrongCredentials(t *testing.T) {
	a, _ := newAuth(t)
	if _, _, err := a.Login(ctx, "admin", "nope", "10.0.0.2"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, _, err := a.Login(ctx, "root", "s3cret", "10.0.0.2"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong user: %v", err)
	}
}

func TestRateLimit(t *testing.T) {
	a, now := newAuth(t)
	for i := 0; i < 5; i++ {
		a.Login(ctx, "admin", "nope", "10.0.0.2")
	}
	if _, _, err := a.Login(ctx, "admin", "s3cret", "10.0.0.2"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("6th attempt must be refused even with the right password: %v", err)
	}
	if _, _, err := a.Login(ctx, "admin", "s3cret", "10.0.0.3"); err != nil {
		t.Fatalf("other clients are not affected: %v", err)
	}
	*now = now.Add(61 * time.Second)
	if _, _, err := a.Login(ctx, "admin", "s3cret", "10.0.0.2"); err != nil {
		t.Fatalf("after a minute the client may try again: %v", err)
	}
}

func TestMiddleware(t *testing.T) {
	a, _ := newAuth(t)
	h := a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/x", nil))
	if rec.Code != 401 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("no cookie: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	token, exp, _ := a.Login(ctx, "admin", "s3cret", "10.0.0.2")
	set := httptest.NewRecorder()
	SetCookie(set, token, exp)
	c := set.Result().Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Name != CookieName || c.Path != "/" {
		t.Fatalf("cookie attributes: %+v", c)
	}
	req := httptest.NewRequest("GET", "/api/x", nil)
	req.AddCookie(c)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 204 {
		t.Fatalf("with cookie: %d", rec.Code)
	}
}
```

- [ ] **Step 3: Run the tests to see them fail**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/auth/`
Expected: FAIL, `undefined: New`.

- [ ] **Step 4: Implement**

`internal/auth/auth.go`:
```go
// Package auth handles the single admin login and its sessions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"ipam/internal/store"
)

const CookieName = "ipam_session"

const (
	sessionTTL  = 7 * 24 * time.Hour
	maxFailures = 5
	failWindow  = time.Minute
)

var (
	ErrInvalidCredentials = errors.New("wrong username or password")
	ErrRateLimited        = errors.New("too many failed sign-ins; wait a minute and try again")
)

type Auth struct {
	st   *store.Store
	user string
	hash []byte
	now  func() time.Time

	mu       sync.Mutex
	failures map[string][]time.Time // client IP → recent failed attempts
}

// New hashes the admin password once; it is only kept in memory as a bcrypt hash.
func New(st *store.Store, user, password string) (*Auth, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return &Auth{st: st, user: user, hash: hash, now: time.Now, failures: map[string][]time.Time{}}, nil
}

func (a *Auth) User() string { return a.user }

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// recentFailures drops attempts older than the window and returns how many remain.
func (a *Auth) recentFailures(ip string, now time.Time) int {
	kept := a.failures[ip][:0]
	for _, t := range a.failures[ip] {
		if now.Sub(t) < failWindow {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(a.failures, ip)
	} else {
		a.failures[ip] = kept
	}
	return len(kept)
}

func (a *Auth) Login(ctx context.Context, user, pass, clientIP string) (string, time.Time, error) {
	now := a.now()
	a.mu.Lock()
	if a.recentFailures(clientIP, now) >= maxFailures {
		a.mu.Unlock()
		return "", time.Time{}, ErrRateLimited
	}
	a.mu.Unlock()

	userOK := subtle.ConstantTimeCompare([]byte(user), []byte(a.user)) == 1
	passOK := bcrypt.CompareHashAndPassword(a.hash, []byte(pass)) == nil
	if !userOK || !passOK {
		a.mu.Lock()
		a.failures[clientIP] = append(a.failures[clientIP], now)
		a.mu.Unlock()
		return "", time.Time{}, ErrInvalidCredentials
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	expires := now.Add(sessionTTL)
	if err := a.st.CreateSession(ctx, hashToken(token), expires); err != nil {
		return "", time.Time{}, err
	}
	return token, expires, nil
}

func (a *Auth) Logout(ctx context.Context, token string) error {
	return a.st.DeleteSession(ctx, hashToken(token))
}

func (a *Auth) Valid(ctx context.Context, token string) bool {
	if token == "" {
		return false
	}
	ok, err := a.st.SessionValid(ctx, hashToken(token), a.now())
	if err != nil {
		slog.Error("checking session", "err", err)
		return false
	}
	return ok
}

func (a *Auth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil || !a.Valid(r.Context(), c.Value) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"not signed in"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func SetCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: token, Path: "/", Expires: expires,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}

func ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}
```

- [ ] **Step 5: Run the tests to see them pass**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test -race ./internal/auth/`
Expected: `ok  	ipam/internal/auth`

- [ ] **Step 6: Commit**

```bash
git add go.mod go.sum internal/auth
git commit -F- <<'EOF'
feat(auth): admin login, hashed session tokens, login rate limit

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---
### Task 12: REST API, embedded frontend and main

**Files:**
- Create: `internal/api/server.go`, `internal/api/errors.go`, `internal/api/handlers.go`, `internal/api/spa.go`
- Create: `web/embed.go`, `cmd/ipam/main.go`
- Test: `internal/api/server_test.go`

**Interfaces:**
- Consumes: everything in `inventory` (Tasks 7–10), `auth` (Task 11), `config` (Task 2), `kea.New`, `adguard.New`, `scanner.New`, `scanner.Detect`.
- Produces: `func api.New(inv *inventory.Service, a *auth.Auth, static fs.FS) http.Handler`; `var web.Dist embed.FS` (contents of `web/dist`); the HTTP API below, which the frontend (Tasks 13–16) calls.

| Method & path | Body | Response |
|---|---|---|
| `POST /api/login` | `{username, password}` | `{user}` + cookie; 401 / 429 |
| `POST /api/logout` | `{}` | `{ok: true}` |
| `GET /api/me` | | `{user, dnsDomain}` |
| `GET /api/status` | | `inventory.Status` |
| `GET /api/subnets` | | `store.Subnet[]` |
| `POST /api/subnets` | `SubnetInput` | `store.Subnet` |
| `POST /api/subnets/import-kea` | `{}` | `store.Subnet[]` |
| `PUT /api/subnets/{id}` | `SubnetInput` | `store.Subnet` |
| `DELETE /api/subnets/{id}` | `{}` | `{ok: true}` |
| `GET /api/subnets/{id}/ipmap` | | `IPMap` |
| `POST /api/subnets/{id}/scan` | `{}` | `store.ScanRun` |
| `GET /api/kea/subnets` | | `kea.Subnet[]` |
| `PUT /api/hosts/{ip}` | `{label, note}` | `{ok: true}` |
| `GET /api/leases` | | `LeaseView[]` |
| `GET /api/reservations` | | `ReservationList` |
| `POST /api/reservations` | `ReservationInput` | `MutationResult` |
| `PUT /api/reservations/{subnetId}/{mac}` | `ReservationUpdate` | `MutationResult` |
| `DELETE /api/reservations/{subnetId}/{mac}` | `ReservationDelete` | `MutationResult` |
| `POST /api/reservations/{subnetId}/{mac}/dns` | `{dnsName}` | `MutationResult` |
| `GET /api/dns` | | `DNSList` |
| `POST /api/dns` | `RewriteInput` | `RewriteView` |
| `PUT /api/dns` | `{old: {domain, answer}, new: RewriteInput}` | `RewriteView` |
| `DELETE /api/dns` | `{domain, answer}` | `{ok: true}` |
| `DELETE /api/dns/links/{id}` | `{}` | `{ok: true}` |
| `GET /api/changelog?limit=50&offset=0` | | `{changes: Change[], total}` |

Error mapping: `ValidationError` → 400 `{error}`; `ConflictError` → 409; `ErrNotFound` → 404; `ConfirmError` → 422 `{error: "confirmation required", warnings}`; `StepError` → 502 `{error: "<step> failed", detail, step}`; `UnavailableError` → 503; anything else → 500 `{error: "internal error", detail}`. Path parameters (`mac`, `ip`) are URL-unescaped, since the frontend encodes `:` as `%3A`.

- [ ] **Step 1: Add chi**

```bash
cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go get github.com/go-chi/chi/v5
```

- [ ] **Step 2: Write the failing tests**

`internal/api/server_test.go`:
```go
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"ipam/internal/adguard"
	"ipam/internal/auth"
	"ipam/internal/inventory"
	"ipam/internal/kea"
	"ipam/internal/store"
)

type stubKea struct{ gotHW string }

func (k *stubKea) Leases(context.Context) ([]kea.Lease, error)                   { return nil, nil }
func (k *stubKea) Reservations(context.Context, int64) ([]kea.Reservation, error) { return nil, nil }
func (k *stubKea) GetReservation(_ context.Context, _ int64, hw string) (*kea.Reservation, error) {
	k.gotHW = hw
	return nil, nil
}
func (k *stubKea) AddReservation(context.Context, kea.Reservation) error    { return nil }
func (k *stubKea) UpdateReservation(context.Context, kea.Reservation) error { return nil }
func (k *stubKea) DeleteReservation(context.Context, int64, string) error   { return nil }
func (k *stubKea) ConfigGet(context.Context) (json.RawMessage, error)       { return json.RawMessage(`{}`), nil }
func (k *stubKea) ConfigWrite(context.Context) error                        { return nil }
func (k *stubKea) Subnets(context.Context) ([]kea.Subnet, error)            { return nil, nil }
func (k *stubKea) Version(context.Context) (string, error)                  { return "3.2.1", nil }

type stubDNS struct{}

func (stubDNS) Status(context.Context) (string, error)                        { return "v1.0.3", nil }
func (stubDNS) ListRewrites(context.Context) ([]adguard.Rewrite, error)        { return nil, nil }
func (stubDNS) AddRewrite(context.Context, adguard.Rewrite) error              { return nil }
func (stubDNS) DeleteRewrite(context.Context, adguard.Rewrite) error           { return nil }
func (stubDNS) UpdateRewrite(context.Context, adguard.Rewrite, adguard.Rewrite) error { return nil }

type testServer struct {
	h   http.Handler
	kea *stubKea
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	k := &stubKea{}
	inv := inventory.New(inventory.Options{Store: st, Kea: k, DNS: stubDNS{}, ScannerError: "test", Domain: "lan", BackupDir: t.TempDir()})
	a, err := auth.New(st, "admin", "pw")
	if err != nil {
		t.Fatal(err)
	}
	static := fstest.MapFS{
		"index.html":    {Data: []byte("<html>app</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	return &testServer{h: New(inv, a, static), kea: k}
}

func (ts *testServer) do(t *testing.T, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, req)
	return rec
}

func (ts *testServer) login(t *testing.T) *http.Cookie {
	t.Helper()
	rec := ts.do(t, "POST", "/api/login", `{"username":"admin","password":"pw"}`, nil)
	if rec.Code != 200 {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func TestLoginFlow(t *testing.T) {
	ts := newTestServer(t)
	if rec := ts.do(t, "POST", "/api/login", `{"username":"admin","password":"wrong"}`, nil); rec.Code != 401 {
		t.Fatalf("wrong password: %d", rec.Code)
	}
	if rec := ts.do(t, "GET", "/api/me", "", nil); rec.Code != 401 {
		t.Fatalf("no cookie: %d", rec.Code)
	}
	c := ts.login(t)
	rec := ts.do(t, "GET", "/api/me", "", c)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"dnsDomain":"lan"`) || !strings.Contains(rec.Body.String(), `"user":"admin"`) {
		t.Fatalf("me: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, "POST", "/api/logout", `{}`, c); rec.Code != 200 {
		t.Fatalf("logout: %d", rec.Code)
	}
	if rec := ts.do(t, "GET", "/api/me", "", c); rec.Code != 401 {
		t.Fatalf("after logout: %d", rec.Code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	ts := newTestServer(t)
	for i := 0; i < 5; i++ {
		ts.do(t, "POST", "/api/login", `{"username":"admin","password":"wrong"}`, nil)
	}
	if rec := ts.do(t, "POST", "/api/login", `{"username":"admin","password":"pw"}`, nil); rec.Code != 429 {
		t.Fatalf("want 429, got %d", rec.Code)
	}
}

func TestWritesMustBeJSON(t *testing.T) {
	ts := newTestServer(t)
	c := ts.login(t)
	req := httptest.NewRequest("POST", "/api/login", strings.NewReader("username=admin"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, req)
	if rec.Code != 415 {
		t.Fatalf("form post: %d", rec.Code)
	}
	if rec := ts.do(t, "DELETE", "/api/subnets/1", "", c); rec.Code != 415 {
		t.Fatalf("delete without JSON content type: %d", rec.Code)
	}
}

func TestSubnetValidationIs400(t *testing.T) {
	ts := newTestServer(t)
	c := ts.login(t)
	rec := ts.do(t, "POST", "/api/subnets", `{"cidr":"192.168.1.5/24"}`, c)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "did you mean 192.168.1.0/24") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, "POST", "/api/subnets", `{"cidr":`, c); rec.Code != 400 {
		t.Fatalf("broken JSON: %d", rec.Code)
	}
	rec = ts.do(t, "POST", "/api/subnets", `{"cidr":"192.168.1.0/24","name":"LAN"}`, c)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"cidr":"192.168.1.0/24"`) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, "GET", "/api/subnets/abc/ipmap", "", c); rec.Code != 400 {
		t.Fatalf("bad id: %d", rec.Code)
	}
}

func TestMACPathParamIsUnescaped(t *testing.T) {
	ts := newTestServer(t)
	c := ts.login(t)
	rec := ts.do(t, "PUT", "/api/reservations/1/aa%3Abb%3Acc%3Add%3Aee%3Aff", `{"expectedIpAddress":"192.168.1.5","ipAddress":"192.168.1.6"}`, c)
	if rec.Code != 404 || ts.kea.gotHW != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("got %d, Kea saw %q", rec.Code, ts.kea.gotHW)
	}
}

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		err    error
		status int
		want   []string
	}{
		{&inventory.ValidationError{Msg: "bad mac"}, 400, []string{`"error":"bad mac"`}},
		{&inventory.ConflictError{Msg: "changed"}, 409, []string{`"error":"changed"`}},
		{inventory.ErrNotFound, 404, []string{`"error":"not found"`}},
		{&inventory.ConfirmError{Warnings: []string{"in pool"}}, 422, []string{`"warnings":["in pool"]`, "confirmation required"}},
		{&inventory.StepError{Step: "save Kea config", Err: errors.New("disk full")}, 502, []string{`"step":"save Kea config"`, `"detail":"disk full"`, `"error":"save Kea config failed"`}},
		{&inventory.UnavailableError{Msg: "Kea request failed"}, 503, []string{`"error":"Kea request failed"`}},
		{errors.New("boom"), 500, []string{`"error":"internal error"`, `"detail":"boom"`}},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		writeError(rec, c.err)
		if rec.Code != c.status {
			t.Errorf("%v: status %d, want %d", c.err, rec.Code, c.status)
		}
		for _, w := range c.want {
			if !strings.Contains(rec.Body.String(), w) {
				t.Errorf("%v: body %s lacks %s", c.err, rec.Body, w)
			}
		}
	}
}

func TestSPAAndUnknownAPI(t *testing.T) {
	ts := newTestServer(t)
	if rec := ts.do(t, "GET", "/dhcp", "", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "app") {
		t.Fatalf("client route: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, "GET", "/assets/app.js", "", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "console.log") {
		t.Fatalf("asset: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, "GET", "/api/nope", "", nil); rec.Code != 404 || !strings.Contains(rec.Body.String(), "no such API endpoint") {
		t.Fatalf("unknown API path: %d %s", rec.Code, rec.Body)
	}
}

func TestScanUnavailableIs503(t *testing.T) {
	ts := newTestServer(t)
	c := ts.login(t)
	ts.do(t, "POST", "/api/subnets", `{"cidr":"192.168.1.0/24"}`, c)
	rec := ts.do(t, "POST", "/api/subnets/1/scan", `{}`, c)
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), "scanning is unavailable") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}
```

- [ ] **Step 3: Run the tests to see them fail**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/api/`
Expected: FAIL, `undefined: New`, `undefined: writeError`.

- [ ] **Step 4: Implement the API**

`internal/api/errors.go`:
```go
package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"ipam/internal/inventory"
)

type errorBody struct {
	Error    string   `json:"error"`
	Detail   string   `json:"detail,omitempty"`
	Step     string   `json:"step,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("writing response", "err", err)
	}
}

var okResp = map[string]bool{"ok": true}

func writeError(w http.ResponseWriter, err error) {
	var (
		ve *inventory.ValidationError
		ce *inventory.ConflictError
		cf *inventory.ConfirmError
		se *inventory.StepError
		ue *inventory.UnavailableError
	)
	switch {
	case errors.As(err, &cf):
		writeJSON(w, http.StatusUnprocessableEntity, errorBody{Error: "confirmation required", Warnings: cf.Warnings})
	case errors.As(err, &ve):
		writeJSON(w, http.StatusBadRequest, errorBody{Error: ve.Msg})
	case errors.As(err, &ce):
		writeJSON(w, http.StatusConflict, errorBody{Error: ce.Msg})
	case errors.Is(err, inventory.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody{Error: "not found"})
	case errors.As(err, &se):
		writeJSON(w, http.StatusBadGateway, errorBody{Error: se.Step + " failed", Detail: se.Err.Error(), Step: se.Step})
	case errors.As(err, &ue):
		writeJSON(w, http.StatusServiceUnavailable, errorBody{Error: ue.Msg})
	default:
		slog.Error("request failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: "internal error", Detail: err.Error()})
	}
}

// decode reads a JSON body of at most 1 MiB. An empty body leaves v unchanged.
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v)
	if err != nil && !errors.Is(err, io.EOF) {
		return &inventory.ValidationError{Msg: "invalid JSON body: " + err.Error()}
	}
	return nil
}
```

`internal/api/server.go`:
```go
// Package api exposes the inventory over a JSON HTTP API and serves the frontend.
package api

import (
	"io/fs"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"ipam/internal/auth"
	"ipam/internal/inventory"
)

type Server struct {
	inv  *inventory.Service
	auth *auth.Auth
}

func New(inv *inventory.Service, a *auth.Auth, static fs.FS) http.Handler {
	s := &Server{inv: inv, auth: a}
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Route("/api", func(r chi.Router) {
		r.Use(jsonOnly)
		r.Post("/login", s.login)
		r.Post("/logout", s.logout)
		r.Group(func(r chi.Router) {
			r.Use(a.Middleware)
			r.Get("/me", s.me)
			r.Get("/status", s.status)
			r.Get("/subnets", s.listSubnets)
			r.Post("/subnets", s.createSubnet)
			r.Post("/subnets/import-kea", s.importSubnets)
			r.Put("/subnets/{id}", s.updateSubnet)
			r.Delete("/subnets/{id}", s.deleteSubnet)
			r.Get("/subnets/{id}/ipmap", s.ipMap)
			r.Post("/subnets/{id}/scan", s.scan)
			r.Get("/kea/subnets", s.keaSubnets)
			r.Put("/hosts/{ip}", s.setHostNote)
			r.Get("/leases", s.leases)
			r.Get("/reservations", s.listReservations)
			r.Post("/reservations", s.createReservation)
			r.Put("/reservations/{subnetId}/{mac}", s.updateReservation)
			r.Delete("/reservations/{subnetId}/{mac}", s.deleteReservation)
			r.Post("/reservations/{subnetId}/{mac}/dns", s.attachDNS)
			r.Get("/dns", s.listDNS)
			r.Post("/dns", s.createDNS)
			r.Put("/dns", s.updateDNS)
			r.Delete("/dns", s.deleteDNS)
			r.Delete("/dns/links/{id}", s.forgetLink)
			r.Get("/changelog", s.changelog)
		})
		r.NotFound(func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusNotFound, errorBody{Error: "no such API endpoint"})
		})
	})
	r.Handle("/*", spaHandler(static))
	return r
}

// jsonOnly rejects writes that aren't JSON. Together with the SameSite=Strict cookie this blocks cross-site form posts.
func jsonOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
				writeJSON(w, http.StatusUnsupportedMediaType, errorBody{Error: "requests must be JSON (Content-Type: application/json)"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
```

`internal/api/handlers.go`:
```go
package api

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"

	"ipam/internal/adguard"
	"ipam/internal/auth"
	"ipam/internal/inventory"
)

func pathParam(r *http.Request, name string) string {
	v := chi.URLParam(r, name)
	if u, err := url.PathUnescape(v); err == nil {
		return u
	}
	return v
}

func idParam(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	if err != nil {
		return 0, &inventory.ValidationError{Msg: "invalid " + name}
	}
	return id, nil
}

// respond writes v as JSON, or the error.
func respond(w http.ResponseWriter, v any, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	token, exp, err := s.auth.Login(r.Context(), in.Username, in.Password, ip)
	switch {
	case errors.Is(err, auth.ErrRateLimited):
		writeJSON(w, http.StatusTooManyRequests, errorBody{Error: err.Error()})
		return
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeJSON(w, http.StatusUnauthorized, errorBody{Error: err.Error()})
		return
	case err != nil:
		writeError(w, err)
		return
	}
	auth.SetCookie(w, token, exp)
	writeJSON(w, http.StatusOK, map[string]string{"user": s.auth.User()})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.CookieName); err == nil {
		s.auth.Logout(r.Context(), c.Value)
	}
	auth.ClearCookie(w)
	writeJSON(w, http.StatusOK, okResp)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"user": s.auth.User(), "dnsDomain": s.inv.Domain()})
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.inv.Status(r.Context()))
}

func (s *Server) listSubnets(w http.ResponseWriter, r *http.Request) {
	subs, err := s.inv.ListSubnets(r.Context())
	respond(w, subs, err)
}

func (s *Server) createSubnet(w http.ResponseWriter, r *http.Request) {
	var in inventory.SubnetInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	sub, err := s.inv.CreateSubnet(r.Context(), in)
	respond(w, sub, err)
}

func (s *Server) importSubnets(w http.ResponseWriter, r *http.Request) {
	subs, err := s.inv.ImportKeaSubnets(r.Context())
	respond(w, subs, err)
}

func (s *Server) updateSubnet(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var in inventory.SubnetInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	sub, err := s.inv.UpdateSubnet(r.Context(), id, in)
	respond(w, sub, err)
}

func (s *Server) deleteSubnet(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	respond(w, okResp, s.inv.DeleteSubnet(r.Context(), id))
}

func (s *Server) ipMap(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	m, err := s.inv.IPMap(r.Context(), id)
	respond(w, m, err)
}

func (s *Server) scan(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	run, err := s.inv.ScanSubnet(r.Context(), id, "manual")
	respond(w, run, err)
}

func (s *Server) keaSubnets(w http.ResponseWriter, r *http.Request) {
	subs, err := s.inv.KeaSubnets(r.Context())
	respond(w, subs, err)
}

func (s *Server) setHostNote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Label string `json:"label"`
		Note  string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	respond(w, okResp, s.inv.SetHostNote(r.Context(), pathParam(r, "ip"), in.Label, in.Note))
}

func (s *Server) leases(w http.ResponseWriter, r *http.Request) {
	ls, err := s.inv.ListLeases(r.Context())
	respond(w, ls, err)
}

func (s *Server) listReservations(w http.ResponseWriter, r *http.Request) {
	list, err := s.inv.ListReservations(r.Context())
	respond(w, list, err)
}

func (s *Server) createReservation(w http.ResponseWriter, r *http.Request) {
	var in inventory.ReservationInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.inv.CreateReservation(r.Context(), in)
	respond(w, res, err)
}

func (s *Server) updateReservation(w http.ResponseWriter, r *http.Request) {
	subnetID, err := idParam(r, "subnetId")
	if err != nil {
		writeError(w, err)
		return
	}
	var in inventory.ReservationUpdate
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.inv.UpdateReservation(r.Context(), subnetID, pathParam(r, "mac"), in)
	respond(w, res, err)
}

func (s *Server) deleteReservation(w http.ResponseWriter, r *http.Request) {
	subnetID, err := idParam(r, "subnetId")
	if err != nil {
		writeError(w, err)
		return
	}
	var in inventory.ReservationDelete
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.inv.DeleteReservation(r.Context(), subnetID, pathParam(r, "mac"), in)
	respond(w, res, err)
}

func (s *Server) attachDNS(w http.ResponseWriter, r *http.Request) {
	subnetID, err := idParam(r, "subnetId")
	if err != nil {
		writeError(w, err)
		return
	}
	var in struct {
		DNSName string `json:"dnsName"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.inv.AttachDNS(r.Context(), subnetID, pathParam(r, "mac"), in.DNSName)
	respond(w, res, err)
}

func (s *Server) listDNS(w http.ResponseWriter, r *http.Request) {
	list, err := s.inv.ListDNS(r.Context())
	respond(w, list, err)
}

func (s *Server) createDNS(w http.ResponseWriter, r *http.Request) {
	var in inventory.RewriteInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	v, err := s.inv.CreateDNS(r.Context(), in)
	respond(w, v, err)
}

func (s *Server) updateDNS(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Old adguard.Rewrite        `json:"old"`
		New inventory.RewriteInput `json:"new"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	v, err := s.inv.UpdateDNS(r.Context(), in.Old, in.New)
	respond(w, v, err)
}

func (s *Server) deleteDNS(w http.ResponseWriter, r *http.Request) {
	var in adguard.Rewrite
	if err := decode(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	respond(w, okResp, s.inv.DeleteDNS(r.Context(), in))
}

func (s *Server) forgetLink(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	respond(w, okResp, s.inv.ForgetDNSLink(r.Context(), id))
}

func (s *Server) changelog(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	changes, total, err := s.inv.ListChanges(r.Context(), limit, offset)
	respond(w, map[string]any{"changes": changes, "total": total}, err)
}
```

`internal/api/spa.go`:
```go
package api

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// spaHandler serves the built frontend. Unknown paths get index.html so client-side routes (/dhcp, /dns…) work on reload.
func spaHandler(static fs.FS) http.Handler {
	files := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p != "" {
			if _, err := fs.Stat(static, p); err != nil {
				r = r.Clone(r.Context())
				r.URL.Path = "/"
			}
		}
		files.ServeHTTP(w, r)
	})
}
```

- [ ] **Step 5: Run the API tests to see them pass**

Run: `cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go test ./internal/api/`
Expected: `ok  	ipam/internal/api`

- [ ] **Step 6: Embed package and main**

`web/embed.go`:
```go
// Package web holds the built frontend (web/dist), embedded into the binary.
// Build it first with `cd web && npm run build` (the Dockerfile does this).
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
```

`cmd/ipam/main.go`:
```go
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
```

- [ ] **Step 7: Build with a placeholder frontend and smoke-test against the dev environment**

```bash
cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH"
mkdir -p web/dist && [ -f web/dist/index.html ] || printf '<!doctype html><title>IPAM</title><p>Frontend not built yet.</p>' > web/dist/index.html
go vet ./... && go build -o bin/ipam ./cmd/ipam
make COMPOSE=podman-compose dev-up
env $(grep -v "^#" dev/ipam.env | xargs) ./bin/ipam > /tmp/claude-1000/s/619447731215/scratchpad/ipam.log 2>&1 &
PID=$!
sleep 2
J='-H Content-Type:application/json'
C=/tmp/claude-1000/s/619447731215/scratchpad/cookies.txt
curl -s -c $C $J http://127.0.0.1:8080/api/login -d '{"username":"admin","password":"admin"}'; echo
curl -s -b $C http://127.0.0.1:8080/api/status; echo
curl -s -b $C http://127.0.0.1:8080/api/reservations; echo
curl -s -b $C http://127.0.0.1:8080/api/leases; echo
curl -s -b $C $J -X POST http://127.0.0.1:8080/api/reservations -d '{"subnetId":1,"hwAddress":"aa:bb:cc:00:01:52","ipAddress":"10.89.0.60","hostname":"tv","dnsName":"tv.lan"}'; echo
grep -c '"10.89.0.60"' dev/run/kea/kea-dhcp4.conf
curl -s -u admin:devpassword http://127.0.0.1:13000/control/rewrite/list; echo
kill $PID
```
Expected:
- login prints `{"user":"admin"}`.
- status shows `"kea":{"ok":true,"detail":"Kea 3.2.1"}` and `"adguard":{"ok":true,...}`. The scanner may be ok or not, depending on this machine's ping permissions.
- reservations lists `nas` (with `"readOnly":false`) and `printer` (with `"readOnly":true`, `"identifierType":"client-id"`).
- leases lists 3 leases. `Living Room TV` has `"suggestedDnsName":"living-room-tv.lan"`.
- the POST returns a `reservation` with `"dnsName":"tv.lan"` and no `dnsError`.
- `grep -c` prints `1`: `config-write` saved the reservation to the file.
- the rewrite list contains `tv.lan` → `10.89.0.60`.

Also check that the `nas` reservation still has its `option-data` in `dev/run/kea/kea-dhcp4.conf` after the write: `grep -A8 '"nas"' dev/run/kea/kea-dhcp4.conf | grep -c domain-name-servers` → `1`.

- [ ] **Step 8: Commit**

```bash
git add go.mod go.sum internal/api web/embed.go cmd/ipam
git commit -F- <<'EOF'
feat(api): REST API, embedded SPA serving and main wiring

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---
### Task 13: Frontend scaffold, API client, sign-in and layout

**Files:**
- Create: `web/package.json`, `web/tsconfig.json`, `web/vite.config.ts`, `web/index.html`
- Create: `web/src/main.tsx`, `web/src/App.tsx`
- Create: `web/src/api/types.ts`, `web/src/api/client.ts`, `web/src/api/hooks.ts`
- Create: `web/src/lib/status.ts`, `web/src/lib/dns.ts`, `web/src/lib/confirm.ts`, `web/src/lib/notify.ts`, `web/src/lib/format.ts`
- Create: `web/src/components/Layout.tsx`, `web/src/components/StatusDots.tsx`, `web/src/components/StatusBadge.tsx`
- Create: `web/src/pages/LoginPage.tsx`, plus placeholder pages `IPMapPage.tsx`, `DhcpPage.tsx`, `DnsPage.tsx`, `SubnetsPage.tsx`, `ChangeLogPage.tsx` (replaced in Tasks 14–16)
- Create: `web/src/test/setup.ts`, `web/src/test/render.tsx`
- Test: `web/src/lib/status.test.ts`, `web/src/lib/dns.test.ts`, `web/src/lib/confirm.test.ts`, `web/src/api/client.test.ts`

**Interfaces:**
- Consumes: the HTTP API from Task 12.
- Produces (used by Tasks 14–16):
  ```ts
  // api/client.ts
  class ApiError extends Error { status: number; detail?: string; step?: string; warnings?: string[] }
  function api<T>(method: "GET" | "POST" | "PUT" | "DELETE", path: string, body?: unknown): Promise<T>   // path without /api; non-GET always sends JSON ({} by default)
  function describeError(e: unknown): string
  // api/hooks.ts
  const qk: {...}; useMe, useStatus, useSubnets, useKeaSubnets, useIPMap(id), useLeases, useReservations, useDNS, useChanges(page)
  // lib
  STATUSES, statusLabel, statusColor, filterEntries(entries, statuses, search), countByStatus(entries)   // lib/status.ts
  suggestDnsName(hostname, domain)                                                                    // lib/dns.ts (same rules as Go SuggestDNSName)
  type Ask; askWithWindowConfirm; withConfirm<T>(send: (confirm: boolean) => Promise<T>, ask?): Promise<T | undefined>  // lib/confirm.ts
  notifyOk(msg), notifyError(e, title?), notifyWarn(title, msg)                                        // lib/notify.ts
  formatTime(iso: string | null | undefined): string                                                  // lib/format.ts
  StatusBadge({status})                                                                               // components
  renderWithProviders(ui)                                                                             // test/render.tsx
  ```

- [ ] **Step 1: Project files**

`web/package.json`:
```json
{
  "name": "ipam-web",
  "private": true,
  "type": "module",
  "scripts": {
    "dev": "vite",
    "build": "tsc --noEmit && vite build",
    "test": "vitest"
  }
}
```

```bash
cd /workdir/kea/web
npm install react react-dom react-router @mantine/core @mantine/hooks @mantine/notifications @tanstack/react-query
npm install -D vite @vitejs/plugin-react typescript @types/react @types/react-dom vitest jsdom @testing-library/react @testing-library/jest-dom @testing-library/user-event
```

`web/tsconfig.json`:
```json
{
  "compilerOptions": {
    "target": "ES2022",
    "lib": ["ES2022", "DOM", "DOM.Iterable"],
    "module": "ESNext",
    "moduleResolution": "bundler",
    "jsx": "react-jsx",
    "strict": true,
    "noEmit": true,
    "skipLibCheck": true,
    "isolatedModules": true,
    "types": ["vitest/globals"]
  },
  "include": ["src", "vite.config.ts"]
}
```

`web/vite.config.ts`:
```ts
import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";

export default defineConfig({
  plugins: [react()],
  server: { proxy: { "/api": "http://127.0.0.1:8080" } },
  build: { outDir: "dist", emptyOutDir: true },
  test: { environment: "jsdom", globals: true, setupFiles: ["./src/test/setup.ts"] },
});
```

`web/index.html`:
```html
<!doctype html>
<html lang="en">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0" />
    <title>Homelab IPAM</title>
  </head>
  <body>
    <div id="root"></div>
    <script type="module" src="/src/main.tsx"></script>
  </body>
</html>
```

`web/src/test/setup.ts`:
```ts
import "@testing-library/jest-dom/vitest";

// Mantine needs these browser APIs, which jsdom lacks.
Object.defineProperty(window, "matchMedia", {
  writable: true,
  value: (query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false,
  }),
});
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
(window as unknown as { ResizeObserver: unknown }).ResizeObserver = ResizeObserverStub;
```

`web/src/test/render.tsx`:
```tsx
import type { ReactElement } from "react";
import { render } from "@testing-library/react";
import { MantineProvider } from "@mantine/core";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

export function renderWithProviders(ui: ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <MantineProvider>
      <QueryClientProvider client={qc}>{ui}</QueryClientProvider>
    </MantineProvider>,
  );
}
```

- [ ] **Step 2: Write the failing tests**

`web/src/lib/status.test.ts`:
```ts
import { countByStatus, filterEntries, statusLabel } from "./status";
import type { IPEntry } from "../api/types";

const entry = (ip: string, status: IPEntry["status"], extra: Partial<IPEntry> = {}): IPEntry => ({
  ip, status, alive: false, rttMs: null, mac: "", hostname: "", dnsNames: null,
  firstSeen: null, lastSeen: null, leaseExpires: null, label: "", note: "", ...extra,
});

const entries = [
  entry("192.168.1.1", "reserved", { hostname: "router" }),
  entry("192.168.1.2", "dhcp", { mac: "aa:bb:cc:00:00:02" }),
  entry("192.168.1.3", "fixed", { dnsNames: ["nas.lan"] }),
  entry("192.168.1.4", "free", { note: "Spare for printer" }),
];

test("no filter returns everything", () => {
  expect(filterEntries(entries, [], "")).toHaveLength(4);
});

test("filters by status", () => {
  expect(filterEntries(entries, ["dhcp", "fixed"], "").map((e) => e.ip)).toEqual(["192.168.1.2", "192.168.1.3"]);
});

test("search looks at ip, mac, hostname, dns names, label and note, case-insensitive", () => {
  expect(filterEntries(entries, [], "ROUTER").map((e) => e.ip)).toEqual(["192.168.1.1"]);
  expect(filterEntries(entries, [], "00:02").map((e) => e.ip)).toEqual(["192.168.1.2"]);
  expect(filterEntries(entries, [], "nas.lan").map((e) => e.ip)).toEqual(["192.168.1.3"]);
  expect(filterEntries(entries, [], "printer").map((e) => e.ip)).toEqual(["192.168.1.4"]);
  expect(filterEntries(entries, ["dhcp"], "router")).toHaveLength(0);
});

test("counts and labels", () => {
  expect(countByStatus(entries)).toEqual({ reserved: 1, dhcp: 1, fixed: 1, offline: 0, free: 1 });
  expect(statusLabel.dhcp).toBe("DHCP");
});
```

`web/src/lib/dns.test.ts`:
```ts
import { suggestDnsName } from "./dns";

// Same cases as TestSuggestDNSName in Go, so both sides suggest the same names.
test.each([
  ["laptop", "lan", "laptop.lan"],
  ["Living Room TV", "lan", "living-room-tv.lan"],
  ["host.example.com", "lan", "host.lan"],
  ["", "lan", ""],
  ["--", "lan", ""],
  ["ÄBC", "lan", "bc.lan"],
  ["laptop", "", "laptop"],
  ["a".repeat(70), "lan", "a".repeat(63) + ".lan"],
])("suggestDnsName(%j, %j) = %j", (host, domain, want) => {
  expect(suggestDnsName(host, domain)).toBe(want);
});
```

`web/src/lib/confirm.test.ts`:
```ts
import { withConfirm } from "./confirm";
import { ApiError } from "../api/client";

test("returns the result when there are no warnings", async () => {
  const send = vi.fn(async (_confirm: boolean) => "done");
  await expect(withConfirm(send, () => true)).resolves.toBe("done");
  expect(send).toHaveBeenCalledTimes(1);
  expect(send).toHaveBeenCalledWith(false);
});

test("asks on 422 warnings and resends with confirm=true", async () => {
  const send = vi.fn(async (confirm: boolean) => {
    if (!confirm) throw new ApiError(422, "confirmation required", undefined, undefined, ["in pool"]);
    return "done";
  });
  const ask = vi.fn(() => true);
  await expect(withConfirm(send, ask)).resolves.toBe("done");
  expect(ask).toHaveBeenCalledWith(["in pool"]);
  expect(send).toHaveBeenLastCalledWith(true);
});

test("returns undefined when the user declines", async () => {
  const send = vi.fn(async () => {
    throw new ApiError(422, "confirmation required", undefined, undefined, ["in pool"]);
  });
  await expect(withConfirm(send, () => false)).resolves.toBeUndefined();
  expect(send).toHaveBeenCalledTimes(1);
});

test("other errors are rethrown", async () => {
  const send = vi.fn(async () => {
    throw new ApiError(400, "bad MAC");
  });
  await expect(withConfirm(send, () => true)).rejects.toThrow("bad MAC");
});
```

`web/src/api/client.test.ts`:
```ts
import { api, ApiError, describeError } from "./client";

afterEach(() => vi.unstubAllGlobals());

function stubFetch(status: number, body: string) {
  const fn = vi.fn(async (_url: string, _init?: RequestInit) => new Response(body, { status }));
  vi.stubGlobal("fetch", fn);
  return fn;
}

test("GET sends no body; JSON is parsed", async () => {
  const fn = stubFetch(200, '{"user":"admin"}');
  await expect(api("GET", "/me")).resolves.toEqual({ user: "admin" });
  expect(fn.mock.calls[0][0]).toBe("/api/me");
  expect(fn.mock.calls[0][1]?.body).toBeUndefined();
});

test("writes always send a JSON body", async () => {
  const fn = stubFetch(200, '{"ok":true}');
  await api("DELETE", "/subnets/1");
  const init = fn.mock.calls[0][1]!;
  expect(init.body).toBe("{}");
  expect((init.headers as Record<string, string>)["Content-Type"]).toBe("application/json");
});

test("error bodies become ApiError", async () => {
  stubFetch(502, '{"error":"save Kea config failed","detail":"disk full","step":"save Kea config"}');
  const err = await api("POST", "/reservations", {}).catch((e) => e);
  expect(err).toBeInstanceOf(ApiError);
  expect(err.status).toBe(502);
  expect(err.step).toBe("save Kea config");
  expect(describeError(err)).toBe("save Kea config failed: disk full");
});

test("401 on a normal endpoint signals sign-out; on /me it does not", async () => {
  const listener = vi.fn();
  window.addEventListener("ipam:unauthorized", listener);
  stubFetch(401, '{"error":"not signed in"}');
  await api("GET", "/subnets").catch(() => {});
  await api("GET", "/me").catch(() => {});
  window.removeEventListener("ipam:unauthorized", listener);
  expect(listener).toHaveBeenCalledTimes(1);
});
```

- [ ] **Step 3: Run the tests to see them fail**

Run: `cd /workdir/kea/web && npm test -- --run`
Expected: FAIL, cannot resolve `./status`, `./dns`, `./confirm`, `./client`.

- [ ] **Step 4: API types, client and hooks**

`web/src/api/types.ts`:
```ts
export type Status = "reserved" | "dhcp" | "fixed" | "offline" | "free";

export interface Me { user: string; dnsDomain: string }
export interface ComponentStatus { ok: boolean; detail: string }
export interface AppStatus { kea: ComponentStatus; adguard: ComponentStatus; scanner: ComponentStatus }

export interface Subnet { id: number; cidr: string; name: string; keaSubnetId: number | null; scanEnabled: boolean; createdAt: string }
export interface KeaPool { start: string; end: string }
export interface KeaSubnet { id: number; cidr: string; pools: KeaPool[] }
export interface ScanRun { id: number; subnetId: number; startedAt: string; finishedAt: string | null; aliveCount: number; trigger: string; error: string }

export interface IPEntry {
  ip: string; status: Status; alive: boolean; rttMs: number | null; mac: string; hostname: string;
  dnsNames: string[] | null; firstSeen: string | null; lastSeen: string | null; leaseExpires: string | null;
  label: string; note: string;
}
export interface IPMap { subnet: Subnet; entries: IPEntry[]; lastScan: ScanRun | null; keaError?: string; dnsError?: string; truncated: boolean }

export interface Lease { ipAddress: string; hwAddress: string; hostname: string; subnetId: number; expires: string; reserved: boolean; suggestedDnsName: string }
export interface Reservation {
  subnetId: number; hwAddress: string; ipAddress: string; hostname: string; identifierType: string; identifier: string;
  readOnly: boolean; dnsName: string; dnsLinkBroken: boolean;
}
export interface ReservationList { reservations: Reservation[]; dnsError?: string }
export interface MutationResult { reservation?: Reservation; dnsError?: string }

export interface Rewrite { domain: string; answer: string; enabled?: boolean }
export interface DNSLink { id: number; keaSubnetId: number; hwAddress: string; ip: string; dnsName: string; createdAt: string }
export interface RewriteView extends Rewrite { link?: DNSLink }
export interface DNSList { rewrites: RewriteView[]; brokenLinks: DNSLink[] }

export interface Change { id: number; time: string; action: string; target: string; details: unknown; result: "ok" | "error"; message: string }
export interface ChangePage { changes: Change[]; total: number }
```

`web/src/api/client.ts`:
```ts
export class ApiError extends Error {
  status: number;
  detail?: string;
  step?: string;
  warnings?: string[];
  constructor(status: number, message: string, detail?: string, step?: string, warnings?: string[]) {
    super(message);
    this.status = status;
    this.detail = detail;
    this.step = step;
    this.warnings = warnings;
  }
}

// A 401 from these means "not signed in yet", not "session expired".
const NO_SIGNOUT_EVENT = new Set(["/login", "/me", "/logout"]);

export async function api<T>(method: "GET" | "POST" | "PUT" | "DELETE", path: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method, credentials: "same-origin" };
  if (method !== "GET") {
    init.headers = { "Content-Type": "application/json" };
    init.body = JSON.stringify(body ?? {});
  }
  const res = await fetch(`/api${path}`, init);
  const text = await res.text();
  let data: { error?: string; detail?: string; step?: string; warnings?: string[] } | undefined;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { error: text };
    }
  }
  if (!res.ok) {
    if (res.status === 401 && !NO_SIGNOUT_EVENT.has(path)) {
      window.dispatchEvent(new Event("ipam:unauthorized"));
    }
    throw new ApiError(res.status, data?.error ?? res.statusText, data?.detail, data?.step, data?.warnings);
  }
  return data as T;
}

export function describeError(e: unknown): string {
  if (e instanceof ApiError) return e.detail ? `${e.message}: ${e.detail}` : e.message;
  return e instanceof Error ? e.message : String(e);
}
```

`web/src/api/hooks.ts`:
```ts
import { useQuery } from "@tanstack/react-query";
import { api } from "./client";
import type { AppStatus, ChangePage, DNSList, IPMap, KeaSubnet, Lease, Me, ReservationList, Subnet } from "./types";

export const PAGE_SIZE = 50;

export const qk = {
  me: ["me"] as const,
  status: ["status"] as const,
  subnets: ["subnets"] as const,
  keaSubnets: ["kea-subnets"] as const,
  ipmap: (id: number) => ["ipmap", id] as const,
  leases: ["leases"] as const,
  reservations: ["reservations"] as const,
  dns: ["dns"] as const,
  changes: (page: number) => ["changes", page] as const,
};

export const useMe = () => useQuery({ queryKey: qk.me, queryFn: () => api<Me>("GET", "/me"), retry: false });
export const useStatus = () =>
  useQuery({ queryKey: qk.status, queryFn: () => api<AppStatus>("GET", "/status"), refetchInterval: 30_000 });
export const useSubnets = () => useQuery({ queryKey: qk.subnets, queryFn: () => api<Subnet[]>("GET", "/subnets") });
export const useKeaSubnets = () =>
  useQuery({ queryKey: qk.keaSubnets, queryFn: () => api<KeaSubnet[]>("GET", "/kea/subnets") });
export const useIPMap = (id: number | null) =>
  useQuery({ queryKey: qk.ipmap(id ?? 0), queryFn: () => api<IPMap>("GET", `/subnets/${id}/ipmap`), enabled: id !== null });
export const useLeases = () => useQuery({ queryKey: qk.leases, queryFn: () => api<Lease[]>("GET", "/leases") });
export const useReservations = () =>
  useQuery({ queryKey: qk.reservations, queryFn: () => api<ReservationList>("GET", "/reservations") });
export const useDNS = () => useQuery({ queryKey: qk.dns, queryFn: () => api<DNSList>("GET", "/dns") });
export const useChanges = (page: number) =>
  useQuery({
    queryKey: qk.changes(page),
    queryFn: () => api<ChangePage>("GET", `/changelog?limit=${PAGE_SIZE}&offset=${(page - 1) * PAGE_SIZE}`),
  });
```

- [ ] **Step 5: Small libraries**

`web/src/lib/status.ts`:
```ts
import type { IPEntry, Status } from "../api/types";

export const STATUSES: Status[] = ["reserved", "dhcp", "fixed", "offline", "free"];

export const statusLabel: Record<Status, string> = {
  reserved: "Reserved", dhcp: "DHCP", fixed: "Fixed", offline: "Offline", free: "Free",
};

export const statusColor: Record<Status, string> = {
  reserved: "violet", dhcp: "blue", fixed: "orange", offline: "red", free: "gray",
};

export function filterEntries(entries: IPEntry[], statuses: Status[], search: string): IPEntry[] {
  const q = search.trim().toLowerCase();
  return entries.filter(
    (e) =>
      (statuses.length === 0 || statuses.includes(e.status)) &&
      (!q || [e.ip, e.mac, e.hostname, e.label, e.note, ...(e.dnsNames ?? [])].some((v) => v.toLowerCase().includes(q))),
  );
}

export function countByStatus(entries: IPEntry[]): Record<Status, number> {
  const counts: Record<Status, number> = { reserved: 0, dhcp: 0, fixed: 0, offline: 0, free: 0 };
  for (const e of entries) counts[e.status]++;
  return counts;
}
```

`web/src/lib/dns.ts`:
```ts
// Mirrors SuggestDNSName in internal/inventory/normalize.go.
export function suggestDnsName(hostname: string, domain: string): string {
  let h = hostname.trim().toLowerCase();
  const dot = h.indexOf(".");
  if (dot >= 0) h = h.slice(0, dot);
  let label = "";
  for (const ch of h) label += /[a-z0-9-]/.test(ch) ? ch : "-";
  label = label.replace(/^-+|-+$/g, "");
  if (label.length > 63) label = label.slice(0, 63).replace(/-+$/, "");
  if (!label) return "";
  return domain ? `${label}.${domain}` : label;
}
```

`web/src/lib/confirm.ts`:
```ts
import { ApiError } from "../api/client";

export type Ask = (warnings: string[]) => boolean | Promise<boolean>;

export const askWithWindowConfirm: Ask = (warnings) => window.confirm(`${warnings.join("\n\n")}\n\nContinue anyway?`);

// Sends a change. If the server answers 422 with warnings, asks the user and resends with confirm=true.
// Resolves to undefined when the user declines.
export async function withConfirm<T>(send: (confirm: boolean) => Promise<T>, ask: Ask = askWithWindowConfirm): Promise<T | undefined> {
  try {
    return await send(false);
  } catch (e) {
    if (e instanceof ApiError && e.status === 422 && e.warnings?.length) {
      if (await ask(e.warnings)) return await send(true);
      return undefined;
    }
    throw e;
  }
}
```

`web/src/lib/notify.ts`:
```ts
import { notifications } from "@mantine/notifications";
import { describeError } from "../api/client";

export const notifyOk = (message: string) => notifications.show({ color: "teal", message });
export const notifyError = (e: unknown, title?: string) =>
  notifications.show({ color: "red", title, message: describeError(e), autoClose: 10_000 });
export const notifyWarn = (title: string, message: string) =>
  notifications.show({ color: "yellow", title, message, autoClose: false });
```

`web/src/lib/format.ts`:
```ts
export function formatTime(iso: string | null | undefined): string {
  if (!iso) return "—";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "—" : d.toLocaleString();
}
```

- [ ] **Step 6: Run the tests to see them pass**

Run: `cd /workdir/kea/web && npm test -- --run`
Expected: 4 test files, all tests passed.

- [ ] **Step 7: App shell, sign-in, layout and placeholder pages**

`web/src/components/StatusBadge.tsx`:
```tsx
import { Badge } from "@mantine/core";
import type { Status } from "../api/types";
import { statusColor, statusLabel } from "../lib/status";

export function StatusBadge({ status }: { status: Status }) {
  return (
    <Badge color={statusColor[status]} variant="light">
      {statusLabel[status]}
    </Badge>
  );
}
```

`web/src/components/StatusDots.tsx`:
```tsx
import { ColorSwatch, Group, Text, Tooltip } from "@mantine/core";
import { useStatus } from "../api/hooks";
import type { ComponentStatus } from "../api/types";

export function StatusDots() {
  const { data } = useStatus();
  const items: [string, ComponentStatus | undefined][] = [
    ["Kea", data?.kea],
    ["AdGuard", data?.adguard],
    ["Scanner", data?.scanner],
  ];
  return (
    <Group gap="md">
      {items.map(([name, s]) => (
        <Tooltip key={name} label={s?.detail || "checking…"} multiline maw={360}>
          <Group gap={4}>
            <ColorSwatch size={10} color={!s ? "gray" : s.ok ? "teal" : "red"} />
            <Text size="sm">{name}</Text>
          </Group>
        </Tooltip>
      ))}
    </Group>
  );
}
```

`web/src/components/Layout.tsx`:
```tsx
import type { ReactNode } from "react";
import { AppShell, Button, Group, NavLink, Text, Title } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { NavLink as RouterNavLink, useLocation } from "react-router";
import { api } from "../api/client";
import { qk } from "../api/hooks";
import { StatusDots } from "./StatusDots";

const LINKS: [string, string][] = [
  ["/ipmap", "IP Map"],
  ["/dhcp", "DHCP"],
  ["/dns", "DNS"],
  ["/subnets", "Subnets"],
  ["/changelog", "Change log"],
];

export function Layout({ user, children }: { user: string; children: ReactNode }) {
  const qc = useQueryClient();
  const { pathname } = useLocation();
  async function signOut() {
    await api("POST", "/logout").catch(() => {});
    await qc.resetQueries({ queryKey: qk.me });
  }
  return (
    <AppShell header={{ height: 56 }} navbar={{ width: 200, breakpoint: "sm" }} padding="md">
      <AppShell.Header>
        <Group h="100%" px="md" justify="space-between">
          <Title order={4}>Homelab IPAM</Title>
          <Group>
            <StatusDots />
            <Text size="sm" c="dimmed">{user}</Text>
            <Button size="xs" variant="default" onClick={signOut}>Sign out</Button>
          </Group>
        </Group>
      </AppShell.Header>
      <AppShell.Navbar p="xs">
        {LINKS.map(([to, label]) => (
          <NavLink key={to} component={RouterNavLink} to={to} label={label} active={pathname.startsWith(to)} />
        ))}
      </AppShell.Navbar>
      <AppShell.Main>{children}</AppShell.Main>
    </AppShell>
  );
}
```

`web/src/pages/LoginPage.tsx`:
```tsx
import { useState, type FormEvent } from "react";
import { Alert, Button, Center, Paper, PasswordInput, Stack, TextInput, Title } from "@mantine/core";
import { api, describeError } from "../api/client";

export function LoginPage({ onLogin }: { onLogin: () => void }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      await api("POST", "/login", { username, password });
      onLogin();
    } catch (err) {
      setError(describeError(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Center h="100vh">
      <Paper withBorder p="xl" w={360}>
        <form onSubmit={submit}>
          <Stack>
            <Title order={3}>Sign in to IPAM</Title>
            <TextInput label="Username" value={username} onChange={(e) => setUsername(e.currentTarget.value)} autoComplete="username" required />
            <PasswordInput label="Password" value={password} onChange={(e) => setPassword(e.currentTarget.value)} autoComplete="current-password" required />
            {error && <Alert color="red">{error}</Alert>}
            <Button type="submit" loading={busy}>Sign in</Button>
          </Stack>
        </form>
      </Paper>
    </Center>
  );
}
```

Placeholder pages (each replaced in Tasks 14–16), e.g. `web/src/pages/IPMapPage.tsx`:
```tsx
export function IPMapPage(_props: { domain: string }) {
  return <p>IP Map</p>;
}
```
Create the same shape for `DhcpPage` (`_props: { domain: string }`, text "DHCP"), `DnsPage` (no props, "DNS"), `SubnetsPage` (no props, "Subnets"), `ChangeLogPage` (no props, "Change log").

`web/src/App.tsx`:
```tsx
import { useEffect } from "react";
import { Center, Loader } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { Navigate, Route, Routes } from "react-router";
import { qk, useMe } from "./api/hooks";
import { Layout } from "./components/Layout";
import { ChangeLogPage } from "./pages/ChangeLogPage";
import { DhcpPage } from "./pages/DhcpPage";
import { DnsPage } from "./pages/DnsPage";
import { IPMapPage } from "./pages/IPMapPage";
import { LoginPage } from "./pages/LoginPage";
import { SubnetsPage } from "./pages/SubnetsPage";

export function App() {
  const qc = useQueryClient();
  const me = useMe();

  useEffect(() => {
    const onUnauthorized = () => void qc.resetQueries({ queryKey: qk.me });
    window.addEventListener("ipam:unauthorized", onUnauthorized);
    return () => window.removeEventListener("ipam:unauthorized", onUnauthorized);
  }, [qc]);

  if (me.isPending) {
    return (
      <Center h="100vh">
        <Loader />
      </Center>
    );
  }
  if (me.isError || !me.data) return <LoginPage onLogin={() => void qc.invalidateQueries()} />;

  const domain = me.data.dnsDomain;
  return (
    <Layout user={me.data.user}>
      <Routes>
        <Route path="/" element={<Navigate to="/ipmap" replace />} />
        <Route path="/ipmap" element={<IPMapPage domain={domain} />} />
        <Route path="/dhcp" element={<DhcpPage domain={domain} />} />
        <Route path="/dns" element={<DnsPage />} />
        <Route path="/subnets" element={<SubnetsPage />} />
        <Route path="/changelog" element={<ChangeLogPage />} />
        <Route path="*" element={<Navigate to="/ipmap" replace />} />
      </Routes>
    </Layout>
  );
}
```

`web/src/main.tsx`:
```tsx
import "@mantine/core/styles.css";
import "@mantine/notifications/styles.css";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { MantineProvider } from "@mantine/core";
import { Notifications } from "@mantine/notifications";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { BrowserRouter } from "react-router";
import { App } from "./App";

const queryClient = new QueryClient({ defaultOptions: { queries: { retry: 1, refetchOnWindowFocus: false } } });

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <MantineProvider defaultColorScheme="auto">
      <Notifications position="top-right" />
      <QueryClientProvider client={queryClient}>
        <BrowserRouter>
          <App />
        </BrowserRouter>
      </QueryClientProvider>
    </MantineProvider>
  </StrictMode>,
);
```

- [ ] **Step 8: Type-check, build, and try it in a browser**

```bash
cd /workdir/kea/web && npm test -- --run && npm run build
cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go build -o bin/ipam ./cmd/ipam
```
Expected: tests pass, `vite build` writes `web/dist/index.html` and `web/dist/assets/*`, and the Go build succeeds (it now embeds the real frontend). With the dev environment up (`make COMPOSE=podman-compose dev-up`) and `make run-dev` running, open `http://127.0.0.1:8080`: the sign-in page appears; signing in as `admin` / `admin` shows the layout with three status dots (Kea and AdGuard green); "Sign out" returns to the sign-in page.

- [ ] **Step 9: Commit**

```bash
cd /workdir/kea
git add web/package.json web/package-lock.json web/tsconfig.json web/vite.config.ts web/index.html web/src
git commit -F- <<'EOF'
feat(web): React scaffold, API client, sign-in and app layout

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---
### Task 14: Reservation and DNS forms

**Files:**
- Create: `web/src/components/ReservationForm.tsx`, `web/src/components/RewriteForm.tsx`
- Test: `web/src/components/ReservationForm.test.tsx`, `web/src/components/RewriteForm.test.tsx`

**Interfaces:**
- Consumes: Task 13 (`api`, `describeError`, `withConfirm`, `Ask`, `suggestDnsName`, `notifyOk`, `notifyWarn`, types, `renderWithProviders`).
- Produces (used by Tasks 15–16):
  ```ts
  interface ReservationInitial { subnetId?: number; hwAddress?: string; ipAddress?: string; hostname?: string; dnsName?: string }
  function ReservationForm(props: {
    keaSubnets: KeaSubnet[]; domain: string; initial?: ReservationInitial;
    edit?: Reservation;                        // edit mode: MAC and subnet fixed, PUT instead of POST
    onDone: (r: MutationResult) => void; onCancel: () => void; ask?: Ask;
  }): JSX.Element
  function RewriteForm(props: {
    old?: RewriteView; defaultAnswer?: string;  // old set: edit mode (PUT)
    onDone: () => void; onCancel: () => void; ask?: Ask; confirmLinked?: (message: string) => boolean;
  }): JSX.Element
  ```
  Both invalidate all queries after a successful change. A hostname taken from a lease (`initial.hostname`) is turned into a valid hostname label (`"Living Room TV"` → `"living-room-tv"`), because Kea and the backend reject hostnames with spaces.

- [ ] **Step 1: Write the failing tests**

`web/src/components/ReservationForm.test.tsx`:
```tsx
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test/render";
import { ReservationForm } from "./ReservationForm";
import type { KeaSubnet, Reservation } from "../api/types";

const subnets: KeaSubnet[] = [{ id: 1, cidr: "192.168.1.0/24", pools: [] }];

type Call = { url: string; method: string; body: unknown };

function mockFetch(responses: { status: number; body: unknown }[]): Call[] {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init: RequestInit) => {
      calls.push({ url, method: init.method ?? "GET", body: init.body ? JSON.parse(init.body as string) : undefined });
      const r = responses.shift() ?? { status: 500, body: { error: "unexpected request" } };
      return new Response(JSON.stringify(r.body), { status: r.status });
    }),
  );
  return calls;
}

afterEach(() => vi.unstubAllGlobals());

const fromLease = {
  subnetId: 1,
  hwAddress: "aa:bb:cc:00:01:51",
  ipAddress: "192.168.1.151",
  hostname: "Living Room TV",
};

test("convert from a lease: prefilled, hostname cleaned, DNS name suggested, POSTs the reservation", async () => {
  const calls = mockFetch([{ status: 200, body: { reservation: { ipAddress: "192.168.1.151" } } }]);
  const onDone = vi.fn();
  renderWithProviders(<ReservationForm keaSubnets={subnets} domain="lan" initial={fromLease} onDone={onDone} onCancel={() => {}} />);
  expect(screen.getByLabelText(/MAC address/)).toHaveValue("aa:bb:cc:00:01:51");
  expect(screen.getByLabelText(/Hostname/)).toHaveValue("living-room-tv");
  expect(screen.getByLabelText(/DNS name/)).toHaveValue("living-room-tv.lan");
  await userEvent.click(screen.getByRole("button", { name: "Reserve" }));
  await waitFor(() => expect(onDone).toHaveBeenCalled());
  expect(calls).toHaveLength(1);
  expect(calls[0]).toEqual({
    url: "/api/reservations",
    method: "POST",
    body: { subnetId: 1, hwAddress: "aa:bb:cc:00:01:51", ipAddress: "192.168.1.151", hostname: "living-room-tv", dnsName: "living-room-tv.lan", confirm: false },
  });
});

test("typing a hostname updates the suggested DNS name until the DNS name is edited", async () => {
  mockFetch([]);
  renderWithProviders(<ReservationForm keaSubnets={subnets} domain="lan" initial={{ subnetId: 1 }} onDone={() => {}} onCancel={() => {}} />);
  await userEvent.type(screen.getByLabelText(/Hostname/), "nas");
  expect(screen.getByLabelText(/DNS name/)).toHaveValue("nas.lan");
  await userEvent.clear(screen.getByLabelText(/DNS name/));
  await userEvent.type(screen.getByLabelText(/DNS name/), "files.lan");
  await userEvent.type(screen.getByLabelText(/Hostname/), "2");
  expect(screen.getByLabelText(/DNS name/)).toHaveValue("files.lan");
});

test("warnings are confirmed and the request is resent with confirm=true", async () => {
  const calls = mockFetch([
    { status: 422, body: { error: "confirmation required", warnings: ["192.168.1.151 is inside the dynamic pool"] } },
    { status: 200, body: { reservation: {} } },
  ]);
  const ask = vi.fn(() => true);
  const onDone = vi.fn();
  renderWithProviders(<ReservationForm keaSubnets={subnets} domain="lan" initial={fromLease} onDone={onDone} onCancel={() => {}} ask={ask} />);
  await userEvent.click(screen.getByRole("button", { name: "Reserve" }));
  await waitFor(() => expect(onDone).toHaveBeenCalled());
  expect(ask).toHaveBeenCalledWith(["192.168.1.151 is inside the dynamic pool"]);
  expect((calls[1].body as { confirm: boolean }).confirm).toBe(true);
});

test("declining the warnings sends nothing more and keeps the form open", async () => {
  const calls = mockFetch([{ status: 422, body: { error: "confirmation required", warnings: ["in pool"] } }]);
  const onDone = vi.fn();
  renderWithProviders(<ReservationForm keaSubnets={subnets} domain="lan" initial={fromLease} onDone={onDone} onCancel={() => {}} ask={() => false} />);
  await userEvent.click(screen.getByRole("button", { name: "Reserve" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "Reserve" })).toBeEnabled());
  expect(calls).toHaveLength(1);
  expect(onDone).not.toHaveBeenCalled();
});

test("server errors are shown in the form", async () => {
  mockFetch([{ status: 502, body: { error: "save Kea config failed", detail: "permission denied", step: "save Kea config" } }]);
  renderWithProviders(<ReservationForm keaSubnets={subnets} domain="lan" initial={fromLease} onDone={() => {}} onCancel={() => {}} />);
  await userEvent.click(screen.getByRole("button", { name: "Reserve" }));
  expect(await screen.findByText("save Kea config failed: permission denied")).toBeInTheDocument();
});

test("edit mode: MAC fixed, PUT with expected values, offers to move the DNS name", async () => {
  const calls = mockFetch([{ status: 200, body: { reservation: {} } }]);
  const edit: Reservation = {
    subnetId: 1, hwAddress: "aa:bb:cc:dd:ee:01", ipAddress: "192.168.1.50", hostname: "nas",
    identifierType: "hw-address", identifier: "aa:bb:cc:dd:ee:01", readOnly: false, dnsName: "nas.lan", dnsLinkBroken: false,
  };
  const onDone = vi.fn();
  renderWithProviders(<ReservationForm keaSubnets={subnets} domain="lan" edit={edit} onDone={onDone} onCancel={() => {}} />);
  expect(screen.getByLabelText(/MAC address/)).toBeDisabled();
  expect(screen.queryByLabelText(/Also point/)).not.toBeInTheDocument();
  await userEvent.clear(screen.getByLabelText(/IP address/));
  await userEvent.type(screen.getByLabelText(/IP address/), "192.168.1.51");
  expect(screen.getByLabelText(/Also point nas.lan/)).toBeChecked();
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onDone).toHaveBeenCalled());
  expect(calls[0].url).toBe("/api/reservations/1/aa%3Abb%3Acc%3Add%3Aee%3A01");
  expect(calls[0].method).toBe("PUT");
  expect(calls[0].body).toEqual({
    expectedIpAddress: "192.168.1.50", expectedHostname: "nas", ipAddress: "192.168.1.51", hostname: "nas", updateDns: true, confirm: false,
  });
});
```

`web/src/components/RewriteForm.test.tsx`:
```tsx
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test/render";
import { RewriteForm } from "./RewriteForm";
import type { RewriteView } from "../api/types";

type Call = { url: string; method: string; body: unknown };

function mockFetch(responses: { status: number; body: unknown }[]): Call[] {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init: RequestInit) => {
      calls.push({ url, method: init.method ?? "GET", body: init.body ? JSON.parse(init.body as string) : undefined });
      const r = responses.shift() ?? { status: 500, body: { error: "unexpected request" } };
      return new Response(JSON.stringify(r.body), { status: r.status });
    }),
  );
  return calls;
}

afterEach(() => vi.unstubAllGlobals());

test("create: POSTs domain and answer", async () => {
  const calls = mockFetch([{ status: 200, body: { domain: "nas.lan", answer: "192.168.1.50" } }]);
  const onDone = vi.fn();
  renderWithProviders(<RewriteForm defaultAnswer="192.168.1.50" onDone={onDone} onCancel={() => {}} />);
  expect(screen.getByLabelText(/Answer/)).toHaveValue("192.168.1.50");
  await userEvent.type(screen.getByLabelText(/Domain/), "nas.lan");
  await userEvent.click(screen.getByRole("button", { name: "Add" }));
  await waitFor(() => expect(onDone).toHaveBeenCalled());
  expect(calls[0]).toEqual({ url: "/api/dns", method: "POST", body: { domain: "nas.lan", answer: "192.168.1.50", confirm: false } });
});

test("a duplicate is shown as an error", async () => {
  mockFetch([{ status: 400, body: { error: "nas.lan → 192.168.1.50 already exists" } }]);
  renderWithProviders(<RewriteForm defaultAnswer="192.168.1.50" onDone={() => {}} onCancel={() => {}} />);
  await userEvent.type(screen.getByLabelText(/Domain/), "nas.lan");
  await userEvent.click(screen.getByRole("button", { name: "Add" }));
  expect(await screen.findByText("nas.lan → 192.168.1.50 already exists")).toBeInTheDocument();
});

const linked: RewriteView = {
  domain: "nas.lan",
  answer: "192.168.1.50",
  link: { id: 3, keaSubnetId: 1, hwAddress: "aa:bb:cc:dd:ee:01", ip: "192.168.1.50", dnsName: "nas.lan", createdAt: "" },
};

test("editing a linked name asks first, then PUTs old and new", async () => {
  const calls = mockFetch([{ status: 200, body: {} }]);
  const confirmLinked = vi.fn(() => true);
  const onDone = vi.fn();
  renderWithProviders(<RewriteForm old={linked} onDone={onDone} onCancel={() => {}} confirmLinked={confirmLinked} />);
  await userEvent.clear(screen.getByLabelText(/Answer/));
  await userEvent.type(screen.getByLabelText(/Answer/), "192.168.1.51");
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onDone).toHaveBeenCalled());
  expect(confirmLinked.mock.calls[0][0]).toContain("aa:bb:cc:dd:ee:01");
  expect(calls[0]).toEqual({
    url: "/api/dns",
    method: "PUT",
    body: { old: { domain: "nas.lan", answer: "192.168.1.50" }, new: { domain: "nas.lan", answer: "192.168.1.51", confirm: false } },
  });
});

test("declining the linked-name question sends nothing", async () => {
  const calls = mockFetch([]);
  renderWithProviders(<RewriteForm old={linked} onDone={() => {}} onCancel={() => {}} confirmLinked={() => false} />);
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  expect(calls).toHaveLength(0);
});
```

- [ ] **Step 2: Run the tests to see them fail**

Run: `cd /workdir/kea/web && npm test -- --run src/components`
Expected: FAIL, cannot resolve `./ReservationForm` and `./RewriteForm`.

- [ ] **Step 3: Implement**

`web/src/components/ReservationForm.tsx`:
```tsx
import { useEffect, useState, type FormEvent } from "react";
import { Alert, Button, Checkbox, Group, Select, Stack, TextInput } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import type { KeaSubnet, MutationResult, Reservation } from "../api/types";
import { withConfirm, type Ask } from "../lib/confirm";
import { suggestDnsName } from "../lib/dns";
import { notifyOk, notifyWarn } from "../lib/notify";

export interface ReservationInitial {
  subnetId?: number;
  hwAddress?: string;
  ipAddress?: string;
  hostname?: string;
  dnsName?: string;
}

interface Props {
  keaSubnets: KeaSubnet[];
  domain: string;
  initial?: ReservationInitial;
  edit?: Reservation;
  onDone: (r: MutationResult) => void;
  onCancel: () => void;
  ask?: Ask;
}

export function ReservationForm({ keaSubnets, domain, initial, edit, onDone, onCancel, ask }: Props) {
  const qc = useQueryClient();
  const firstSubnet = edit?.subnetId ?? initial?.subnetId ?? keaSubnets[0]?.id;
  const [subnetId, setSubnetId] = useState<string | null>(firstSubnet !== undefined ? String(firstSubnet) : null);
  const [hw, setHw] = useState(edit?.hwAddress ?? initial?.hwAddress ?? "");
  const [ip, setIp] = useState(edit?.ipAddress ?? initial?.ipAddress ?? "");
  const [hostname, setHostname] = useState(edit ? edit.hostname : suggestDnsName(initial?.hostname ?? "", ""));
  const [dnsName, setDnsName] = useState(initial?.dnsName ?? suggestDnsName(initial?.hostname ?? "", domain));
  const [dnsTouched, setDnsTouched] = useState(false);
  const [updateDns, setUpdateDns] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (subnetId === null && keaSubnets.length > 0) setSubnetId(String(keaSubnets[0].id));
  }, [keaSubnets, subnetId]);

  function onHostnameChange(v: string) {
    setHostname(v);
    if (!edit && !dnsTouched) setDnsName(suggestDnsName(v, domain));
  }

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      const result = await withConfirm<MutationResult>(
        (confirm) =>
          edit
            ? api("PUT", `/reservations/${edit.subnetId}/${encodeURIComponent(edit.hwAddress)}`, {
                expectedIpAddress: edit.ipAddress,
                expectedHostname: edit.hostname,
                ipAddress: ip.trim(),
                hostname: hostname.trim(),
                updateDns,
                confirm,
              })
            : api("POST", "/reservations", {
                subnetId: Number(subnetId),
                hwAddress: hw.trim(),
                ipAddress: ip.trim(),
                hostname: hostname.trim(),
                dnsName: dnsName.trim(),
                confirm,
              }),
        ask,
      );
      if (!result) return; // the user declined the warnings
      await qc.invalidateQueries();
      if (result.dnsError) notifyWarn("Reservation saved, but the DNS name failed", result.dnsError);
      else notifyOk(edit ? "Reservation updated" : "Reservation created");
      onDone(result);
    } catch (err) {
      setError(describeError(err));
    } finally {
      setBusy(false);
    }
  }

  const ipChanged = edit !== undefined && ip.trim() !== edit.ipAddress;
  return (
    <form onSubmit={submit}>
      <Stack>
        <Select
          label="Kea subnet"
          data={keaSubnets.map((s) => ({ value: String(s.id), label: `${s.cidr} (id ${s.id})` }))}
          value={subnetId}
          onChange={setSubnetId}
          disabled={!!edit}
          allowDeselect={false}
          required
        />
        <TextInput label="MAC address" placeholder="aa:bb:cc:dd:ee:ff" value={hw} onChange={(e) => setHw(e.currentTarget.value)} disabled={!!edit} required />
        <TextInput label="IP address" value={ip} onChange={(e) => setIp(e.currentTarget.value)} required />
        <TextInput label="Hostname" value={hostname} onChange={(e) => onHostnameChange(e.currentTarget.value)} />
        {!edit && (
          <TextInput
            label="DNS name"
            description="Created in AdGuard. Leave empty for no DNS name."
            value={dnsName}
            onChange={(e) => {
              setDnsTouched(true);
              setDnsName(e.currentTarget.value);
            }}
          />
        )}
        {edit?.dnsName && ipChanged && (
          <Checkbox
            label={`Also point ${edit.dnsName} to the new address`}
            checked={updateDns}
            onChange={(e) => setUpdateDns(e.currentTarget.checked)}
          />
        )}
        {error && <Alert color="red">{error}</Alert>}
        <Group justify="flex-end">
          <Button variant="default" onClick={onCancel}>Cancel</Button>
          <Button type="submit" loading={busy}>{edit ? "Save" : "Reserve"}</Button>
        </Group>
      </Stack>
    </form>
  );
}
```

`web/src/components/RewriteForm.tsx`:
```tsx
import { useState, type FormEvent } from "react";
import { Alert, Button, Group, Stack, TextInput } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import type { RewriteView } from "../api/types";
import { withConfirm, type Ask } from "../lib/confirm";
import { notifyOk } from "../lib/notify";

interface Props {
  old?: RewriteView;
  defaultAnswer?: string;
  onDone: () => void;
  onCancel: () => void;
  ask?: Ask;
  confirmLinked?: (message: string) => boolean;
}

export function RewriteForm({ old, defaultAnswer, onDone, onCancel, ask, confirmLinked = (m) => window.confirm(m) }: Props) {
  const qc = useQueryClient();
  const [domain, setDomain] = useState(old?.domain ?? "");
  const [answer, setAnswer] = useState(old?.answer ?? defaultAnswer ?? "");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (old?.link && !confirmLinked(
      `${old.domain} belongs to the reservation for ${old.link.hwAddress} (Kea subnet ${old.link.keaSubnetId}). Change it anyway?`,
    )) {
      return;
    }
    setError(null);
    setBusy(true);
    try {
      const result = await withConfirm(
        (confirm) =>
          old
            ? api("PUT", "/dns", { old: { domain: old.domain, answer: old.answer }, new: { domain: domain.trim(), answer: answer.trim(), confirm } })
            : api("POST", "/dns", { domain: domain.trim(), answer: answer.trim(), confirm }),
        ask,
      );
      if (result === undefined) return;
      await qc.invalidateQueries();
      notifyOk(old ? "DNS name updated" : "DNS name added");
      onDone();
    } catch (err) {
      setError(describeError(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <form onSubmit={submit}>
      <Stack>
        <TextInput label="Domain" placeholder="nas.lan or *.dev.lan" value={domain} onChange={(e) => setDomain(e.currentTarget.value)} required />
        <TextInput label="Answer" description="An IP address, or a host name for CNAME-style rewrites" value={answer} onChange={(e) => setAnswer(e.currentTarget.value)} required />
        {error && <Alert color="red">{error}</Alert>}
        <Group justify="flex-end">
          <Button variant="default" onClick={onCancel}>Cancel</Button>
          <Button type="submit" loading={busy}>{old ? "Save" : "Add"}</Button>
        </Group>
      </Stack>
    </form>
  );
}
```

- [ ] **Step 4: Run the tests to see them pass**

Run: `cd /workdir/kea/web && npm test -- --run && npx tsc --noEmit`
Expected: all test files pass; no type errors.

- [ ] **Step 5: Commit**

```bash
cd /workdir/kea
git add web/src/components
git commit -F- <<'EOF'
feat(web): reservation and DNS forms with warning confirmation

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---
### Task 15: IP Map page

**Files:**
- Create: `web/src/components/IPTable.tsx`, `web/src/components/HostPanel.tsx`
- Modify: `web/src/pages/IPMapPage.tsx` (replace the placeholder)
- Test: `web/src/components/IPTable.test.tsx`

**Interfaces:**
- Consumes: Task 13 (`useSubnets`, `useIPMap`, `useKeaSubnets`, `filterEntries`, `countByStatus`, `STATUSES`, `statusLabel`, `StatusBadge`, `formatTime`, notify helpers), Task 14 (`ReservationForm`, `RewriteForm`).
- Produces: `IPTable({ entries, onSelect })`, `HostPanel({ entry, subnet, domain, onClose })`, `IPMapPage({ domain })`.

- [ ] **Step 1: Write the failing test**

`web/src/components/IPTable.test.tsx`:
```tsx
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test/render";
import { IPTable } from "./IPTable";
import type { IPEntry } from "../api/types";

const entry = (ip: string, status: IPEntry["status"], extra: Partial<IPEntry> = {}): IPEntry => ({
  ip, status, alive: false, rttMs: null, mac: "", hostname: "", dnsNames: null,
  firstSeen: null, lastSeen: null, leaseExpires: null, label: "", note: "", ...extra,
});

test("shows one row per address with its status, ping and names", async () => {
  const onSelect = vi.fn();
  const entries = [
    entry("192.168.1.1", "reserved", { mac: "aa:bb:cc:00:00:01", hostname: "router" }),
    entry("192.168.1.3", "fixed", { alive: true, rttMs: 1.5, dnsNames: ["nas.lan", "files.lan"] }),
    entry("192.168.1.4", "offline", { rttMs: 2 }),
  ];
  renderWithProviders(<IPTable entries={entries} onSelect={onSelect} />);
  expect(screen.getByText("Reserved")).toBeInTheDocument();
  expect(screen.getByText("Fixed")).toBeInTheDocument();
  expect(screen.getByText("Offline")).toBeInTheDocument();
  expect(screen.getByText("1.5 ms")).toBeInTheDocument();
  expect(screen.queryByText("2.0 ms")).not.toBeInTheDocument(); // offline hosts show no ping
  expect(screen.getByText("nas.lan, files.lan")).toBeInTheDocument();
  await userEvent.click(screen.getByText("router"));
  expect(onSelect).toHaveBeenCalledWith(entries[0]);
});

test("empty list shows a message", () => {
  renderWithProviders(<IPTable entries={[]} onSelect={() => {}} />);
  expect(screen.getByText("No addresses match.")).toBeInTheDocument();
});
```

- [ ] **Step 2: Run the test to see it fail**

Run: `cd /workdir/kea/web && npm test -- --run src/components/IPTable.test.tsx`
Expected: FAIL, cannot resolve `./IPTable`.

- [ ] **Step 3: Implement**

`web/src/components/IPTable.tsx`:
```tsx
import { Code, Table, Text } from "@mantine/core";
import type { IPEntry } from "../api/types";
import { formatTime } from "../lib/format";
import { StatusBadge } from "./StatusBadge";

export function IPTable({ entries, onSelect }: { entries: IPEntry[]; onSelect: (e: IPEntry) => void }) {
  if (entries.length === 0) return <Text c="dimmed">No addresses match.</Text>;
  return (
    <Table striped highlightOnHover>
      <Table.Thead>
        <Table.Tr>
          <Table.Th>IP</Table.Th>
          <Table.Th>Status</Table.Th>
          <Table.Th>Ping</Table.Th>
          <Table.Th>MAC</Table.Th>
          <Table.Th>Hostname</Table.Th>
          <Table.Th>DNS names</Table.Th>
          <Table.Th>Last seen</Table.Th>
          <Table.Th>Label</Table.Th>
        </Table.Tr>
      </Table.Thead>
      <Table.Tbody>
        {entries.map((e) => (
          <Table.Tr key={e.ip} onClick={() => onSelect(e)} style={{ cursor: "pointer" }}>
            <Table.Td><Code>{e.ip}</Code></Table.Td>
            <Table.Td><StatusBadge status={e.status} /></Table.Td>
            <Table.Td>{e.alive && e.rttMs !== null ? `${e.rttMs.toFixed(1)} ms` : "—"}</Table.Td>
            <Table.Td>{e.mac || "—"}</Table.Td>
            <Table.Td>{e.hostname || "—"}</Table.Td>
            <Table.Td>{(e.dnsNames ?? []).join(", ") || "—"}</Table.Td>
            <Table.Td>{formatTime(e.lastSeen)}</Table.Td>
            <Table.Td>{e.label}</Table.Td>
          </Table.Tr>
        ))}
      </Table.Tbody>
    </Table>
  );
}
```

`web/src/components/HostPanel.tsx`:
```tsx
import { useEffect, useState } from "react";
import { Alert, Button, Drawer, Group, Modal, Stack, Text, TextInput, Textarea } from "@mantine/core";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "../api/client";
import { useKeaSubnets } from "../api/hooks";
import type { IPEntry, Subnet } from "../api/types";
import { formatTime } from "../lib/format";
import { notifyError, notifyOk } from "../lib/notify";
import { ReservationForm } from "./ReservationForm";
import { RewriteForm } from "./RewriteForm";
import { StatusBadge } from "./StatusBadge";

function Detail({ label, value }: { label: string; value: string }) {
  return (
    <Group justify="space-between" wrap="nowrap">
      <Text size="sm" c="dimmed">{label}</Text>
      <Text size="sm" ta="right">{value || "—"}</Text>
    </Group>
  );
}

interface Props {
  entry: IPEntry | null;
  subnet: Subnet;
  domain: string;
  onClose: () => void;
}

export function HostPanel({ entry, subnet, domain, onClose }: Props) {
  const qc = useQueryClient();
  const keaSubnets = useKeaSubnets();
  const [reserveOpen, setReserveOpen] = useState(false);
  const [dnsOpen, setDnsOpen] = useState(false);
  const [label, setLabel] = useState("");
  const [note, setNote] = useState("");

  useEffect(() => {
    setLabel(entry?.label ?? "");
    setNote(entry?.note ?? "");
  }, [entry?.ip, entry?.label, entry?.note]);

  const saveNote = useMutation({
    mutationFn: (ip: string) => api("PUT", `/hosts/${encodeURIComponent(ip)}`, { label, note }),
    onSuccess: () => {
      void qc.invalidateQueries();
      notifyOk("Label and note saved");
    },
    onError: (e) => notifyError(e),
  });

  if (!entry) return null;
  return (
    <Drawer opened onClose={onClose} position="right" size="md" title={<Text fw={600}>{entry.ip}</Text>}>
      <Stack>
        <Group>
          <StatusBadge status={entry.status} />
          {entry.alive && entry.rttMs !== null && <Text size="sm">{entry.rttMs.toFixed(1)} ms</Text>}
        </Group>
        <Detail label="MAC" value={entry.mac} />
        <Detail label="Hostname" value={entry.hostname} />
        <Detail label="DNS names" value={(entry.dnsNames ?? []).join(", ")} />
        <Detail label="First seen" value={entry.firstSeen ? formatTime(entry.firstSeen) : ""} />
        <Detail label="Last seen" value={entry.lastSeen ? formatTime(entry.lastSeen) : ""} />
        <Detail label="Lease expires" value={entry.leaseExpires ? formatTime(entry.leaseExpires) : ""} />

        {entry.status !== "reserved" &&
          (subnet.keaSubnetId === null ? (
            <Alert color="gray">Link this subnet to a Kea subnet on the Subnets page to make reservations here.</Alert>
          ) : (
            <Button onClick={() => setReserveOpen(true)}>
              {entry.status === "dhcp" ? "Convert to reserved" : "Add reservation"}
            </Button>
          ))}
        <Button variant="light" onClick={() => setDnsOpen(true)}>Add DNS name</Button>

        <TextInput label="Label" value={label} onChange={(e) => setLabel(e.currentTarget.value)} />
        <Textarea label="Note" autosize minRows={2} value={note} onChange={(e) => setNote(e.currentTarget.value)} />
        <Button variant="default" loading={saveNote.isPending} onClick={() => saveNote.mutate(entry.ip)}>
          Save label and note
        </Button>
      </Stack>

      <Modal opened={reserveOpen} onClose={() => setReserveOpen(false)} title={entry.status === "dhcp" ? "Convert to reserved" : "Add reservation"}>
        <ReservationForm
          keaSubnets={keaSubnets.data ?? []}
          domain={domain}
          initial={{ subnetId: subnet.keaSubnetId ?? undefined, hwAddress: entry.mac, ipAddress: entry.ip, hostname: entry.hostname }}
          onDone={() => setReserveOpen(false)}
          onCancel={() => setReserveOpen(false)}
        />
      </Modal>
      <Modal opened={dnsOpen} onClose={() => setDnsOpen(false)} title="Add DNS name">
        <RewriteForm defaultAnswer={entry.ip} onDone={() => setDnsOpen(false)} onCancel={() => setDnsOpen(false)} />
      </Modal>
    </Drawer>
  );
}
```

`web/src/pages/IPMapPage.tsx` (replaces the placeholder):
```tsx
import { useEffect, useState } from "react";
import { Alert, Anchor, Button, Chip, Group, Loader, Select, Stack, Text, TextInput } from "@mantine/core";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router";
import { api, describeError } from "../api/client";
import { useIPMap, useSubnets } from "../api/hooks";
import type { ScanRun, Status } from "../api/types";
import { HostPanel } from "../components/HostPanel";
import { IPTable } from "../components/IPTable";
import { formatTime } from "../lib/format";
import { notifyError, notifyOk } from "../lib/notify";
import { countByStatus, filterEntries, STATUSES, statusLabel } from "../lib/status";

export function IPMapPage({ domain }: { domain: string }) {
  const qc = useQueryClient();
  const subnets = useSubnets();
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const [statuses, setStatuses] = useState<string[]>([]);
  const [search, setSearch] = useState("");
  const [selectedIp, setSelectedIp] = useState<string | null>(null);
  const map = useIPMap(selectedId);

  useEffect(() => {
    if (selectedId === null && subnets.data && subnets.data.length > 0) setSelectedId(subnets.data[0].id);
  }, [subnets.data, selectedId]);

  const scan = useMutation({
    mutationFn: (id: number) => api<ScanRun>("POST", `/subnets/${id}/scan`),
    onSuccess: (run) => {
      void qc.invalidateQueries();
      notifyOk(`Scan finished: ${run.aliveCount} addresses answered`);
    },
    onError: (e) => notifyError(e, "Scan failed"),
  });

  if (subnets.isPending) return <Loader />;
  if (subnets.isError) return <Alert color="red">{describeError(subnets.error)}</Alert>;
  if (subnets.data.length === 0) {
    return (
      <Alert>
        No subnets yet. Add one, or import them from Kea, on the{" "}
        <Anchor component={Link} to="/subnets">Subnets</Anchor> page.
      </Alert>
    );
  }

  const m = map.data;
  const entries = m ? filterEntries(m.entries, statuses as Status[], search) : [];
  const counts = m ? countByStatus(m.entries) : null;
  const selected = m?.entries.find((e) => e.ip === selectedIp) ?? null;
  const last = m?.lastScan;

  return (
    <Stack>
      <Group justify="space-between">
        <Group>
          <Select
            w={300}
            data={subnets.data.map((s) => ({ value: String(s.id), label: s.name ? `${s.name} (${s.cidr})` : s.cidr }))}
            value={selectedId !== null ? String(selectedId) : null}
            onChange={(v) => {
              if (v) {
                setSelectedId(Number(v));
                setSelectedIp(null);
              }
            }}
            allowDeselect={false}
          />
          <Button onClick={() => selectedId !== null && scan.mutate(selectedId)} loading={scan.isPending}>
            Scan now
          </Button>
        </Group>
        <Text size="sm" c="dimmed">
          {last
            ? `Last scan ${formatTime(last.finishedAt ?? last.startedAt)}: ${last.error ? `failed (${last.error})` : `${last.aliveCount} answered`}`
            : "Never scanned"}
        </Text>
      </Group>
      {m?.keaError && <Alert color="orange" title="Kea data unavailable">{m.keaError}</Alert>}
      {m?.dnsError && <Alert color="orange" title="AdGuard data unavailable">{m.dnsError}</Alert>}
      {m?.truncated && <Alert color="blue">This subnet is larger than /22, so only addresses the app knows about are listed.</Alert>}
      <Group>
        <Chip.Group multiple value={statuses} onChange={setStatuses}>
          <Group gap="xs">
            {STATUSES.map((s) => (
              <Chip key={s} value={s} size="sm">
                {statusLabel[s]}
                {counts ? ` (${counts[s]})` : ""}
              </Chip>
            ))}
          </Group>
        </Chip.Group>
        <TextInput w={300} placeholder="Search IP, MAC, name, note…" value={search} onChange={(e) => setSearch(e.currentTarget.value)} />
      </Group>
      {map.isError ? (
        <Alert color="red">{describeError(map.error)}</Alert>
      ) : !m ? (
        <Loader />
      ) : (
        <IPTable entries={entries} onSelect={(e) => setSelectedIp(e.ip)} />
      )}
      {m && <HostPanel entry={selected} subnet={m.subnet} domain={domain} onClose={() => setSelectedIp(null)} />}
    </Stack>
  );
}
```

- [ ] **Step 4: Run tests, type-check and build**

Run: `cd /workdir/kea/web && npm test -- --run && npm run build`
Expected: all tests pass; build succeeds.

- [ ] **Step 5: Try it against the dev environment**

With `make COMPOSE=podman-compose dev-up` done and `make run-dev` running (rebuild first: `go build ./cmd/ipam` picks up the new `web/dist`), open `http://127.0.0.1:8080`:
1. Subnets page is still a placeholder, so add a subnet through the API: `curl -s -b /tmp/claude-1000/s/619447731215/scratchpad/cookies.txt -H 'Content-Type: application/json' http://127.0.0.1:8080/api/subnets/import-kea -d '{}'` (log in with curl first, as in Task 12).
2. IP Map shows `10.89.0.0/24` with `.10` Reserved (nas), `.150`–`.152` DHCP; status chips show counts.
3. Click `.151` → the side panel offers "Convert to reserved"; the form shows hostname `living-room-tv` and DNS name `living-room-tv.lan`; submitting shows the pool warning (a browser confirm); after confirming, `.151` becomes Reserved and shows `living-room-tv.lan`.

- [ ] **Step 6: Commit**

```bash
cd /workdir/kea
git add web/src
git commit -F- <<'EOF'
feat(web): IP map page with filters, host panel, convert to reserved

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---

### Task 16: DHCP, DNS, Subnets and Change log pages

**Files:**
- Modify (replace placeholders): `web/src/pages/DhcpPage.tsx`, `web/src/pages/DnsPage.tsx`, `web/src/pages/SubnetsPage.tsx`, `web/src/pages/ChangeLogPage.tsx`

**Interfaces:**
- Consumes: Tasks 13–14 (hooks, `api`, notify helpers, `ReservationForm`, `RewriteForm`, `suggestDnsName`, `formatTime`, `PAGE_SIZE`).
- Produces: `DhcpPage({ domain })`, `DnsPage()`, `SubnetsPage()`, `ChangeLogPage()`.

These pages are thin: tables over hooks plus buttons that call the API. The tested logic lives in the forms (Task 14) and the backend. Each page is checked by type-checking, building and the manual walkthrough in Step 5.

- [ ] **Step 1: DHCP page**

`web/src/pages/DhcpPage.tsx`:
```tsx
import { useState } from "react";
import { Alert, Badge, Button, Code, Group, Loader, Modal, Table, Tabs, Text, Tooltip } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import { useKeaSubnets, useLeases, useReservations } from "../api/hooks";
import type { Lease, MutationResult, Reservation } from "../api/types";
import { ReservationForm } from "../components/ReservationForm";
import { suggestDnsName } from "../lib/dns";
import { formatTime } from "../lib/format";
import { notifyError, notifyOk, notifyWarn } from "../lib/notify";

export function DhcpPage({ domain }: { domain: string }) {
  return (
    <Tabs defaultValue="leases" keepMounted={false}>
      <Tabs.List>
        <Tabs.Tab value="leases">Leases</Tabs.Tab>
        <Tabs.Tab value="reservations">Reservations</Tabs.Tab>
      </Tabs.List>
      <Tabs.Panel value="leases" pt="md"><LeasesTab domain={domain} /></Tabs.Panel>
      <Tabs.Panel value="reservations" pt="md"><ReservationsTab domain={domain} /></Tabs.Panel>
    </Tabs>
  );
}

function LeasesTab({ domain }: { domain: string }) {
  const leases = useLeases();
  const keaSubnets = useKeaSubnets();
  const [convert, setConvert] = useState<Lease | null>(null);

  if (leases.isPending) return <Loader />;
  if (leases.isError) return <Alert color="red">{describeError(leases.error)}</Alert>;
  if (leases.data.length === 0) return <Text c="dimmed">No active leases.</Text>;
  return (
    <>
      <Table striped highlightOnHover>
        <Table.Thead>
          <Table.Tr>
            <Table.Th>IP</Table.Th><Table.Th>MAC</Table.Th><Table.Th>Hostname</Table.Th>
            <Table.Th>Subnet</Table.Th><Table.Th>Expires</Table.Th><Table.Th />
          </Table.Tr>
        </Table.Thead>
        <Table.Tbody>
          {leases.data.map((l) => (
            <Table.Tr key={`${l.subnetId}-${l.ipAddress}`}>
              <Table.Td><Code>{l.ipAddress}</Code></Table.Td>
              <Table.Td>{l.hwAddress}</Table.Td>
              <Table.Td>{l.hostname || "—"}</Table.Td>
              <Table.Td>{l.subnetId}</Table.Td>
              <Table.Td>{formatTime(l.expires)}</Table.Td>
              <Table.Td>
                {l.reserved ? (
                  <Badge color="violet" variant="light">Reserved</Badge>
                ) : (
                  <Button size="xs" onClick={() => setConvert(l)}>Convert to reserved</Button>
                )}
              </Table.Td>
            </Table.Tr>
          ))}
        </Table.Tbody>
      </Table>
      <Modal opened={convert !== null} onClose={() => setConvert(null)} title="Convert to reserved">
        {convert && (
          <ReservationForm
            keaSubnets={keaSubnets.data ?? []}
            domain={domain}
            initial={{
              subnetId: convert.subnetId, hwAddress: convert.hwAddress, ipAddress: convert.ipAddress,
              hostname: convert.hostname, dnsName: convert.suggestedDnsName,
            }}
            onDone={() => setConvert(null)}
            onCancel={() => setConvert(null)}
          />
        )}
      </Modal>
    </>
  );
}

function ReservationsTab({ domain }: { domain: string }) {
  const qc = useQueryClient();
  const list = useReservations();
  const keaSubnets = useKeaSubnets();
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<Reservation | null>(null);

  async function remove(r: Reservation) {
    if (!window.confirm(`Delete the reservation ${r.ipAddress} for ${r.hwAddress}?`)) return;
    const deleteDns = !!r.dnsName && window.confirm(`Also delete the DNS name ${r.dnsName}?`);
    try {
      const res = await api<MutationResult>("DELETE", `/reservations/${r.subnetId}/${encodeURIComponent(r.hwAddress)}`, {
        expectedIpAddress: r.ipAddress,
        deleteDns,
      });
      await qc.invalidateQueries();
      if (res.dnsError) notifyWarn("Reservation deleted, but the DNS name was not", res.dnsError);
      else notifyOk("Reservation deleted");
    } catch (e) {
      notifyError(e, "Delete failed");
    }
  }

  async function attachDns(r: Reservation) {
    const name = window.prompt("DNS name for this reservation", r.dnsName || suggestDnsName(r.hostname, domain));
    if (!name) return;
    try {
      await api("POST", `/reservations/${r.subnetId}/${encodeURIComponent(r.hwAddress)}/dns`, { dnsName: name });
      await qc.invalidateQueries();
      notifyOk(`DNS name ${name} added`);
    } catch (e) {
      notifyError(e, "Adding the DNS name failed");
    }
  }

  if (list.isPending) return <Loader />;
  if (list.isError) return <Alert color="red">{describeError(list.error)}</Alert>;
  return (
    <>
      <Group justify="space-between" mb="md">
        {list.data.dnsError ? (
          <Alert color="orange" title="AdGuard unreachable">DNS links can't be checked right now: {list.data.dnsError}</Alert>
        ) : (
          <span />
        )}
        <Button onClick={() => setAdding(true)}>Add reservation</Button>
      </Group>
      <Table striped highlightOnHover>
        <Table.Thead>
          <Table.Tr>
            <Table.Th>Subnet</Table.Th><Table.Th>Identifier</Table.Th><Table.Th>IP</Table.Th>
            <Table.Th>Hostname</Table.Th><Table.Th>DNS name</Table.Th><Table.Th />
          </Table.Tr>
        </Table.Thead>
        <Table.Tbody>
          {list.data.reservations.map((r) => (
            <Table.Tr key={`${r.subnetId}-${r.identifierType}-${r.identifier}`}>
              <Table.Td>{r.subnetId}</Table.Td>
              <Table.Td>{r.readOnly ? `${r.identifierType} ${r.identifier}` : r.hwAddress}</Table.Td>
              <Table.Td><Code>{r.ipAddress}</Code></Table.Td>
              <Table.Td>{r.hostname || "—"}</Table.Td>
              <Table.Td>
                <Group gap="xs">
                  {r.dnsName || "—"}
                  {r.dnsLinkBroken && <Badge color="red" variant="light">missing in AdGuard</Badge>}
                </Group>
              </Table.Td>
              <Table.Td>
                {r.readOnly ? (
                  <Tooltip label={`Identified by ${r.identifierType}, not a MAC address: change it in Kea directly`}>
                    <Text size="xs" c="dimmed">read-only</Text>
                  </Tooltip>
                ) : (
                  <Group gap="xs" justify="flex-end" wrap="nowrap">
                    {(!r.dnsName || r.dnsLinkBroken) && (
                      <Button size="xs" variant="light" onClick={() => attachDns(r)}>
                        {r.dnsLinkBroken ? "Recreate DNS" : "Add DNS"}
                      </Button>
                    )}
                    <Button size="xs" variant="default" onClick={() => setEditing(r)}>Edit</Button>
                    <Button size="xs" color="red" variant="light" onClick={() => remove(r)}>Delete</Button>
                  </Group>
                )}
              </Table.Td>
            </Table.Tr>
          ))}
        </Table.Tbody>
      </Table>
      <Modal opened={adding} onClose={() => setAdding(false)} title="Add reservation">
        <ReservationForm keaSubnets={keaSubnets.data ?? []} domain={domain} onDone={() => setAdding(false)} onCancel={() => setAdding(false)} />
      </Modal>
      <Modal opened={editing !== null} onClose={() => setEditing(null)} title="Edit reservation">
        {editing && (
          <ReservationForm keaSubnets={keaSubnets.data ?? []} domain={domain} edit={editing} onDone={() => setEditing(null)} onCancel={() => setEditing(null)} />
        )}
      </Modal>
    </>
  );
}
```

- [ ] **Step 2: DNS page**

`web/src/pages/DnsPage.tsx`:
```tsx
import { useState } from "react";
import { Alert, Badge, Button, Code, Group, Loader, Modal, Stack, Table, Text, Title, Tooltip } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import { useDNS } from "../api/hooks";
import type { DNSLink, RewriteView } from "../api/types";
import { RewriteForm } from "../components/RewriteForm";
import { notifyError, notifyOk } from "../lib/notify";

export function DnsPage() {
  const qc = useQueryClient();
  const dns = useDNS();
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<RewriteView | null>(null);

  async function run(action: () => Promise<unknown>, done: string, failed: string) {
    try {
      await action();
      await qc.invalidateQueries();
      notifyOk(done);
    } catch (e) {
      notifyError(e, failed);
    }
  }

  function remove(rw: RewriteView) {
    const msg = rw.link
      ? `${rw.domain} belongs to the reservation for ${rw.link.hwAddress}. Delete it anyway?`
      : `Delete ${rw.domain} → ${rw.answer}?`;
    if (!window.confirm(msg)) return;
    void run(() => api("DELETE", "/dns", { domain: rw.domain, answer: rw.answer }), "DNS name deleted", "Delete failed");
  }

  const recreate = (l: DNSLink) =>
    run(
      () => api("POST", `/reservations/${l.keaSubnetId}/${encodeURIComponent(l.hwAddress)}/dns`, { dnsName: l.dnsName }),
      `${l.dnsName} recreated`,
      "Recreating failed",
    );
  const forget = (l: DNSLink) => run(() => api("DELETE", `/dns/links/${l.id}`), "Link forgotten", "Forgetting failed");

  if (dns.isPending) return <Loader />;
  if (dns.isError) return <Alert color="red">{describeError(dns.error)}</Alert>;
  return (
    <Stack>
      <Group justify="space-between">
        <Title order={3}>DNS names (AdGuard rewrites)</Title>
        <Button onClick={() => setAdding(true)}>Add DNS name</Button>
      </Group>
      {dns.data.brokenLinks.length > 0 && (
        <Alert color="orange" title="Linked names missing in AdGuard">
          <Stack gap="xs">
            {dns.data.brokenLinks.map((l) => (
              <Group key={l.id} justify="space-between">
                <Text size="sm">
                  {l.dnsName} → {l.ip} (reservation {l.hwAddress}, subnet {l.keaSubnetId})
                </Text>
                <Group gap="xs">
                  <Button size="xs" onClick={() => recreate(l)}>Recreate</Button>
                  <Button size="xs" variant="default" onClick={() => forget(l)}>Forget</Button>
                </Group>
              </Group>
            ))}
          </Stack>
        </Alert>
      )}
      <Table striped highlightOnHover>
        <Table.Thead>
          <Table.Tr>
            <Table.Th>Domain</Table.Th><Table.Th>Answer</Table.Th><Table.Th>Linked to</Table.Th><Table.Th />
          </Table.Tr>
        </Table.Thead>
        <Table.Tbody>
          {dns.data.rewrites.map((rw) => (
            <Table.Tr key={`${rw.domain}|${rw.answer}`}>
              <Table.Td>
                <Group gap="xs">
                  {rw.domain}
                  {rw.enabled === false && <Badge color="gray" variant="light">disabled in AdGuard</Badge>}
                </Group>
              </Table.Td>
              <Table.Td><Code>{rw.answer}</Code></Table.Td>
              <Table.Td>
                {rw.link ? (
                  <Tooltip label={`Kea subnet ${rw.link.keaSubnetId}`}>
                    <Badge variant="light">reservation {rw.link.hwAddress}</Badge>
                  </Tooltip>
                ) : (
                  "—"
                )}
              </Table.Td>
              <Table.Td>
                <Group gap="xs" justify="flex-end" wrap="nowrap">
                  <Button size="xs" variant="default" onClick={() => setEditing(rw)}>Edit</Button>
                  <Button size="xs" color="red" variant="light" onClick={() => remove(rw)}>Delete</Button>
                </Group>
              </Table.Td>
            </Table.Tr>
          ))}
        </Table.Tbody>
      </Table>
      <Modal opened={adding} onClose={() => setAdding(false)} title="Add DNS name">
        <RewriteForm onDone={() => setAdding(false)} onCancel={() => setAdding(false)} />
      </Modal>
      <Modal opened={editing !== null} onClose={() => setEditing(null)} title="Edit DNS name">
        {editing && <RewriteForm old={editing} onDone={() => setEditing(null)} onCancel={() => setEditing(null)} />}
      </Modal>
    </Stack>
  );
}
```

- [ ] **Step 3: Subnets page**

`web/src/pages/SubnetsPage.tsx`:
```tsx
import { useState, type FormEvent } from "react";
import { Alert, Button, Code, Group, Loader, Paper, Select, Stack, Switch, Table, TextInput, Title } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import { useKeaSubnets, useSubnets } from "../api/hooks";
import type { Subnet } from "../api/types";
import { notifyError, notifyOk } from "../lib/notify";

export function SubnetsPage() {
  const qc = useQueryClient();
  const subnets = useSubnets();
  const keaSubnets = useKeaSubnets();
  const [cidr, setCidr] = useState("");
  const [name, setName] = useState("");
  const [keaId, setKeaId] = useState<string | null>(null);
  const [scan, setScan] = useState(true);
  const [error, setError] = useState<string | null>(null);

  async function run(action: () => Promise<unknown>, done: string, failed: string) {
    try {
      await action();
      await qc.invalidateQueries();
      notifyOk(done);
      return true;
    } catch (e) {
      notifyError(e, failed);
      return false;
    }
  }

  async function add(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setError(null);
    try {
      await api("POST", "/subnets", { cidr, name, keaSubnetId: keaId ? Number(keaId) : null, scanEnabled: scan });
      await qc.invalidateQueries();
      notifyOk(`Subnet ${cidr} added`);
      setCidr("");
      setName("");
      setKeaId(null);
    } catch (err) {
      setError(describeError(err));
    }
  }

  const update = (s: Subnet, change: Partial<Pick<Subnet, "name" | "scanEnabled">>) =>
    run(
      () => api("PUT", `/subnets/${s.id}`, { name: s.name, keaSubnetId: s.keaSubnetId, scanEnabled: s.scanEnabled, ...change }),
      "Subnet updated",
      "Update failed",
    );

  function rename(s: Subnet) {
    const n = window.prompt("Name for this subnet", s.name);
    if (n !== null) void update(s, { name: n });
  }

  function remove(s: Subnet) {
    if (!window.confirm(`Remove ${s.cidr} from the app? Its scan history and notes are deleted. Kea and AdGuard are not changed.`)) return;
    void run(() => api("DELETE", `/subnets/${s.id}`), "Subnet removed", "Remove failed");
  }

  if (subnets.isPending) return <Loader />;
  if (subnets.isError) return <Alert color="red">{describeError(subnets.error)}</Alert>;
  return (
    <Stack>
      <Group justify="space-between">
        <Title order={3}>Subnets</Title>
        <Button variant="light" onClick={() => run(() => api("POST", "/subnets/import-kea"), "Imported subnets from Kea", "Import failed")}>
          Import from Kea
        </Button>
      </Group>
      <Table striped>
        <Table.Thead>
          <Table.Tr>
            <Table.Th>CIDR</Table.Th><Table.Th>Name</Table.Th><Table.Th>Kea subnet</Table.Th><Table.Th>Scan</Table.Th><Table.Th />
          </Table.Tr>
        </Table.Thead>
        <Table.Tbody>
          {subnets.data.map((s) => (
            <Table.Tr key={s.id}>
              <Table.Td><Code>{s.cidr}</Code></Table.Td>
              <Table.Td>{s.name || "—"}</Table.Td>
              <Table.Td>{s.keaSubnetId ?? "—"}</Table.Td>
              <Table.Td>
                <Switch checked={s.scanEnabled} onChange={(e) => void update(s, { scanEnabled: e.currentTarget.checked })} />
              </Table.Td>
              <Table.Td>
                <Group gap="xs" justify="flex-end" wrap="nowrap">
                  <Button size="xs" variant="default" onClick={() => rename(s)}>Rename</Button>
                  <Button size="xs" color="red" variant="light" onClick={() => remove(s)}>Remove</Button>
                </Group>
              </Table.Td>
            </Table.Tr>
          ))}
        </Table.Tbody>
      </Table>
      <Paper withBorder p="md" maw={480}>
        <form onSubmit={add}>
          <Stack>
            <Title order={5}>Add a subnet</Title>
            <TextInput label="CIDR" placeholder="192.168.1.0/24" value={cidr} onChange={(e) => setCidr(e.currentTarget.value)} required />
            <TextInput label="Name" value={name} onChange={(e) => setName(e.currentTarget.value)} />
            <Select
              label="Kea subnet"
              description={keaSubnets.isError ? "Kea is unreachable" : "Needed to show and make reservations"}
              data={(keaSubnets.data ?? []).map((k) => ({ value: String(k.id), label: `${k.cidr} (id ${k.id})` }))}
              value={keaId}
              onChange={setKeaId}
              disabled={keaSubnets.isError}
              clearable
            />
            <Switch label="Scan this subnet (up to /22)" checked={scan} onChange={(e) => setScan(e.currentTarget.checked)} />
            {error && <Alert color="red">{error}</Alert>}
            <Button type="submit">Add subnet</Button>
          </Stack>
        </form>
      </Paper>
    </Stack>
  );
}
```

- [ ] **Step 4: Change log page**

`web/src/pages/ChangeLogPage.tsx`:
```tsx
import { useState } from "react";
import { Alert, Badge, Code, Group, Loader, Pagination, Stack, Table, Text, Title, Tooltip } from "@mantine/core";
import { describeError } from "../api/client";
import { PAGE_SIZE, useChanges } from "../api/hooks";
import { formatTime } from "../lib/format";

export function ChangeLogPage() {
  const [page, setPage] = useState(1);
  const changes = useChanges(page);

  if (changes.isPending) return <Loader />;
  if (changes.isError) return <Alert color="red">{describeError(changes.error)}</Alert>;
  const pages = Math.max(1, Math.ceil(changes.data.total / PAGE_SIZE));
  return (
    <Stack>
      <Title order={3}>Change log</Title>
      {changes.data.changes.length === 0 ? (
        <Text c="dimmed">No changes yet.</Text>
      ) : (
        <Table striped>
          <Table.Thead>
            <Table.Tr>
              <Table.Th>Time</Table.Th><Table.Th>Action</Table.Th><Table.Th>Target</Table.Th><Table.Th>Result</Table.Th><Table.Th>Message</Table.Th>
            </Table.Tr>
          </Table.Thead>
          <Table.Tbody>
            {changes.data.changes.map((c) => (
              <Table.Tr key={c.id}>
                <Table.Td>{formatTime(c.time)}</Table.Td>
                <Table.Td>
                  <Tooltip label={<Code block>{JSON.stringify(c.details, null, 2)}</Code>} multiline maw={480}>
                    <Text size="sm" style={{ cursor: "help" }}>{c.action}</Text>
                  </Tooltip>
                </Table.Td>
                <Table.Td>{c.target}</Table.Td>
                <Table.Td>
                  <Badge color={c.result === "ok" ? "teal" : "red"} variant="light">{c.result}</Badge>
                </Table.Td>
                <Table.Td>{c.message}</Table.Td>
              </Table.Tr>
            ))}
          </Table.Tbody>
        </Table>
      )}
      <Group justify="center">
        <Pagination total={pages} value={page} onChange={setPage} />
      </Group>
    </Stack>
  );
}
```

- [ ] **Step 5: Test, build and walk through every page**

```bash
cd /workdir/kea/web && npm test -- --run && npm run build
cd /workdir/kea && export PATH="$HOME/.local/go/bin:$PATH" && go build -o bin/ipam ./cmd/ipam
```
Then, with the dev environment up (reset it first for a clean start: `make COMPOSE=podman-compose dev-down && rm -rf dev/run && make COMPOSE=podman-compose dev-up`) and `make run-dev` running, in the browser:
1. **Subnets:** "Import from Kea" adds `10.89.0.0/24` and `10.89.1.0/24` with Kea IDs 1 and 2. Adding `192.168.1.5/24` shows "did you mean 192.168.1.0/24?". Toggling Scan and Rename work.
2. **DHCP → Leases:** 3 leases. "Convert to reserved" on `.150` asks to confirm the pool warning, then creates the reservation and `laptop.lan`; do the same for `.151`, which creates `living-room-tv.lan`. Both leases now show "Reserved".
3. **DHCP → Reservations:** `printer` shows "read-only" (client-id). Edit `laptop` to `10.89.0.70` with "Also point laptop.lan" checked → saved. Delete it, answering yes to "Also delete the DNS name".
4. **DNS:** add `router.lan → 10.89.0.1`; adding it again shows "already exists". Edit it to `10.89.0.2`. Delete a linked name directly in AdGuard, without going through the app (`curl -s -u admin:devpassword http://127.0.0.1:13000/control/rewrite/delete -H 'Content-Type: application/json' -d '{"domain":"living-room-tv.lan","answer":"10.89.0.151"}'`): the DNS page shows it under "Linked names missing in AdGuard", and "Recreate" brings it back.
5. **Change log:** lists every step above, newest first, with errors in red.
6. Check the Kea file kept the `nas` reservation's `option-data`: `grep -c domain-name-servers dev/run/kea/kea-dhcp4.conf` → `1`.

- [ ] **Step 6: Commit**

```bash
cd /workdir/kea
git add web/src/pages
git commit -F- <<'EOF'
feat(web): DHCP, DNS, subnets and change log pages

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```

---
### Task 17: Container image, production compose file, README and end-to-end check

**Files:**
- Create: `Dockerfile`, `.dockerignore`, `docker-compose.yml`, `ipam.env.example`, `README.md`
- Modify: `.gitignore` (add `/ipam.env` and `/data/`)

**Interfaces:**
- Consumes: everything. The image runs `cmd/ipam` with the embedded `web/dist`.
- Produces: an image that listens on `:8080`, keeps its state in `/data`, and needs `NET_RAW` for ping.

Design note: the runtime image runs as root, with only `NET_RAW` added in compose. File capabilities (`setcap cap_net_raw+ep`) on a non-root binary don't work reliably under rootless Podman, and the scanner already falls back to unprivileged ICMP when raw sockets are refused (Task 6). Everything else in the container is the one static binary.

- [ ] **Step 1: Dockerfile and .dockerignore**

`.dockerignore`:
```
.git
bin
data
dev/run
web/node_modules
web/dist
ipam.env
```

`Dockerfile`:
```dockerfile
# 1. Build the React app.
FROM docker.io/library/node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# 2. Build the Go binary with the app embedded.
FROM docker.io/library/golang:1.27-alpine AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/embed.go web/
COPY --from=web /src/web/dist web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ipam ./cmd/ipam

# 3. Runtime.
FROM docker.io/library/alpine:3
RUN apk add --no-cache ca-certificates tzdata
COPY --from=go /out/ipam /usr/local/bin/ipam
ENV IPAM_LISTEN=:8080 IPAM_DATA_DIR=/data
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/ipam"]
```

- [ ] **Step 2: Production compose file and env example**

`ipam.env.example`:
```sh
# Copy to ipam.env and fill in. ipam.env is git-ignored: it holds passwords.
IPAM_ADMIN_USER=admin
IPAM_ADMIN_PASSWORD=change-me

# Kea 3.x: the HTTP control socket of kea-dhcp4 itself. Leave KEA_SERVICE empty.
# Older setups going through kea-ctrl-agent: use the agent's URL and set KEA_SERVICE=dhcp4.
KEA_URL=http://192.168.1.10:8000/
KEA_USER=ipam
KEA_PASSWORD=change-me
KEA_SERVICE=

ADGUARD_URL=http://192.168.1.11:3000
ADGUARD_USER=admin
ADGUARD_PASSWORD=change-me

DNS_DOMAIN=lan
SCAN_INTERVAL=5m
KEA_BACKUP_KEEP=20
```

`docker-compose.yml`:
```yaml
services:
  ipam:
    build: .
    image: homelab-ipam:latest
    restart: unless-stopped
    ports: ["8080:8080"]
    env_file: ipam.env
    volumes: ["./data:/data"]
    cap_add: [NET_RAW]   # ICMP ping for the IP scan
```

Append to `.gitignore`:
```gitignore
/ipam.env
/data/
```

- [ ] **Step 3: README**

`README.md`:
````markdown
# Homelab IPAM

A small IP address manager for a homelab:

- **IP Map**: every address of a subnet, from a ping scan plus Kea's leases and reservations and AdGuard's DNS names, shown as reserved, DHCP, fixed, offline or free.
- **DHCP**: Kea leases and reservations. Create, edit and delete reservations, or "Convert to reserved" from a lease. Changes are saved to `kea-dhcp4.conf` with `config-write`.
- **DNS**: AdGuard Home DNS rewrites. List, add, edit and delete them. A reservation can carry a DNS name, kept in step with it.

One Go binary serves the API and the web app, with one admin login. The app's own state (subnets, scan results, notes, change log) lives in SQLite under `/data`.

## Run it

```sh
cp ipam.env.example ipam.env   # then edit it
docker compose up -d --build   # Podman: podman-compose up -d --build
```

Open `http://<host>:8080` and sign in with `IPAM_ADMIN_USER` / `IPAM_ADMIN_PASSWORD`. Then go to **Subnets → Import from Kea**.

| Variable | Default | |
|---|---|---|
| `IPAM_LISTEN` | `:8080` | |
| `IPAM_DATA_DIR` | `/data` | SQLite database and Kea config backups |
| `IPAM_ADMIN_USER`, `IPAM_ADMIN_PASSWORD` | required | the app's login |
| `KEA_URL`, `KEA_USER`, `KEA_PASSWORD` | required | Kea control socket and its Basic Auth |
| `KEA_SERVICE` | empty | `dhcp4` only when going through `kea-ctrl-agent` |
| `ADGUARD_URL`, `ADGUARD_USER`, `ADGUARD_PASSWORD` | required | AdGuard Home web address and login |
| `DNS_DOMAIN` | `lan` | suggested DNS names are `<hostname>.<domain>` |
| `SCAN_INTERVAL` | `5m` | background scans; `0` turns them off |
| `KEA_BACKUP_KEEP` | `20` | Kea config backups kept in `/data/kea-backups` |

The container needs `NET_RAW` (already in `docker-compose.yml`) to ping. Without it the app tries unprivileged ping, which works when the host's `net.ipv4.ping_group_range` includes the container's group. The status dots in the header tell you if neither works. Scans reach your LAN through the container's normal outbound network, so no host networking is needed. Subnets larger than /22 are not scanned.

The connection to Kea and AdGuard is plain HTTP with Basic Auth: meant for a trusted home network.

## Kea prerequisites

Before the first run, **back up your Kea config by hand**: `cp /etc/kea/kea-dhcp4.conf /etc/kea/kea-dhcp4.conf.orig`. The app also saves a copy (from `config-get`) to `/data/kea-backups` before each change, but a backup of your own is the safe start.

Then, in `kea-dhcp4.conf` (Kea 3.x):

1. **HTTP control socket with Basic Auth.** Kea refuses a plain `user`/`password` in the config ("NOT SECURE"). Put them in files:
   ```json
   "control-sockets": [
     {
       "socket-type": "http",
       "socket-address": "0.0.0.0",
       "socket-port": 8000,
       "authentication": {
         "type": "basic",
         "realm": "kea",
         "clients": [ { "user-file": "/etc/kea/ipam.user", "password-file": "/etc/kea/ipam.pass" } ]
       }
     }
   ]
   ```
   Create the files without a trailing newline and keep them private:
   `printf 'ipam' > /etc/kea/ipam.user; printf 'a-long-password' > /etc/kea/ipam.pass; chmod 600 /etc/kea/ipam.*`
   Then `KEA_URL=http://<kea-host>:8000/`. On older setups that use `kea-ctrl-agent`, configure Basic Auth there instead and set `KEA_SERVICE=dhcp4`.
2. **Hooks** for lease and reservation commands (paths are those of ISC's packages and images; check yours):
   ```json
   "hooks-libraries": [
     { "library": "/usr/lib/kea/hooks/libdhcp_lease_cmds.so" },
     { "library": "/usr/lib/kea/hooks/libdhcp_host_cmds.so" }
   ]
   ```
3. **Reservations live in the config file.** The app adds reservations to Kea's memory and then runs `config-write`, which rewrites `kea-dhcp4.conf` itself. So:
   - the Kea process must be allowed to write its config file, and the directory it is in;
   - Kea only writes inside its config directory, which is fine, since the app always writes the file Kea loaded;
   - when `config-write` rewrites the file, comments and your formatting are lost, and any `<?include ?>` is expanded. Keep your hand-made copy for reference.
4. Restart Kea and check from the IPAM host:
   `curl -s -u ipam:a-long-password -H 'Content-Type: application/json' -d '{"command":"version-get"}' http://<kea-host>:8000/`

Reservations identified by something other than a MAC address (client-id, DUID, circuit-id, flex-id) are shown but read-only in the app. Any other settings on a reservation, such as `option-data`, are kept when the app edits it.

**Optional: limit the API user.** If you have ISC's RBAC hook (`libdhcp_rbac.so`, a subscriber hook), you can allow only the commands this app uses: `version-get`, `lease4-get-all`, `reservation-get-all`, `reservation-get`, `reservation-add`, `reservation-update`, `reservation-del`, `config-get`, `config-write`.

## AdGuard Home prerequisites

None beyond an admin login: the app uses AdGuard's web API (`/control/rewrite/*`) with the same username and password as the web UI. AdGuard itself accepts the same name and answer twice, but the app refuses exact duplicates.

## Development

Needs Go (see `go.mod`), Node 24, and Docker or Podman.

```sh
make dev-up            # Kea 3.2 on 127.0.0.1:18000, AdGuard on 127.0.0.1:13000, with sample data
                       # Podman: make COMPOSE=podman-compose dev-up
make web               # build the frontend once (the Go binary embeds web/dist)
make run-dev           # the app on http://127.0.0.1:8080 (admin / admin)
cd web && npm run dev  # optional: Vite with hot reload on :5173, proxying /api to :8080
make test              # Go and frontend tests
make dev-down
```
````

- [ ] **Step 4: Build the image**

```bash
cd /workdir/kea
podman build -t homelab-ipam:dev .
podman image inspect homelab-ipam:dev --format '{{.Size}}'
```
Expected: the build succeeds and the image is small (roughly 30 MB). If `npm ci` fails, `web/package-lock.json` is missing from the commit (Task 13).

- [ ] **Step 5: End-to-end check of the image against the dev environment**

The container uses host networking here only so it can reach the dev services bound to `127.0.0.1`. Production uses the compose file above.

```bash
cd /workdir/kea
make COMPOSE=podman-compose dev-down; rm -rf dev/run; make COMPOSE=podman-compose dev-up
mkdir -p /tmp/claude-1000/s/619447731215/scratchpad/e2e-data
podman run -d --name ipam-e2e --network host --cap-add NET_RAW \
  --env-file dev/ipam.env -e IPAM_DATA_DIR=/data -e IPAM_LISTEN=127.0.0.1:8080 \
  -v /tmp/claude-1000/s/619447731215/scratchpad/e2e-data:/data:Z homelab-ipam:dev
sleep 2 && podman logs ipam-e2e
C=/tmp/claude-1000/s/619447731215/scratchpad/e2e-cookies.txt
curl -s -c $C -H 'Content-Type: application/json' -d '{"username":"admin","password":"admin"}' http://127.0.0.1:8080/api/login
curl -s -b $C http://127.0.0.1:8080/api/status
curl -s -b $C -H 'Content-Type: application/json' -d '{}' http://127.0.0.1:8080/api/subnets/import-kea
curl -s -b $C -H 'Content-Type: application/json' -d '{}' http://127.0.0.1:8080/api/subnets/1/scan
curl -s -b $C -H 'Content-Type: application/json' \
  -d '{"subnetId":1,"hwAddress":"AA-BB-CC-00-01-52","ipAddress":"10.89.0.40","hostname":"camera","dnsName":"camera.lan"}' \
  http://127.0.0.1:8080/api/reservations
grep -c '"camera"' dev/run/kea/kea-dhcp4.conf
grep -c domain-name-servers dev/run/kea/kea-dhcp4.conf
curl -s -u admin:devpassword http://127.0.0.1:13000/control/rewrite/list
ls /tmp/claude-1000/s/619447731215/scratchpad/e2e-data/kea-backups
```
Expected:
- The logs show startup with the scanner mode (privileged), and no passwords.
- `/api/status` reports all three components ok.
- The import returns 2 subnets, and the scan returns a `ScanRun` with no error. Nothing answers on the fake 10.89.x networks, so `aliveCount` is 0.
- The reservation is created with MAC `aa:bb:cc:00:01:52`, normalized from the dashed upper-case form, and has no `dnsError`.
- `camera` appears once in the Kea file, and the `nas` reservation's `option-data` is still there (count 1).
- AdGuard lists `camera.lan → 10.89.0.40`.
- One backup file exists.

Also open `http://127.0.0.1:8080` in a browser, check that the IP Map shows `.40` as Reserved with `camera.lan`, and that a page reload on `/dhcp` still serves the app (SPA fallback).

Clean up (only what this step started):
```bash
podman rm -f ipam-e2e
rm -rf /tmp/claude-1000/s/619447731215/scratchpad/e2e-data /tmp/claude-1000/s/619447731215/scratchpad/e2e-cookies.txt
make COMPOSE=podman-compose dev-down
```

- [ ] **Step 6: Run every test one last time**

Run: `cd /workdir/kea && make test && go vet ./...`
Expected: all Go and frontend tests pass; `go vet` prints nothing.

- [ ] **Step 7: Commit**

```bash
cd /workdir/kea
git add Dockerfile .dockerignore docker-compose.yml ipam.env.example README.md .gitignore
git commit -F- <<'EOF'
feat: container image, compose file and README

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01Wog4YcajVbDHcvTFtk3kAD
EOF
```
