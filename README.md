<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/logo-dark.svg">
    <img src="docs/images/logo.svg" alt="ipam-go" width="400">
  </picture>
</p>

# ipam-go

[![CI](https://github.com/allangood/ipam-go/actions/workflows/ci.yml/badge.svg)](https://github.com/allangood/ipam-go/actions/workflows/ci.yml)
[![Publish Docker image](https://github.com/allangood/ipam-go/actions/workflows/docker-publish.yml/badge.svg)](https://github.com/allangood/ipam-go/actions/workflows/docker-publish.yml)

A small IP address manager for a homelab. It brings together **ISC Kea** (DHCPv4), **AdGuard Home** (DNS) and a **ping scan**, so every address on your network is in one place: what is reserved, what is leased, what answers, and which name points to it.

One Go binary serves the API and the web app, with a single admin login. It runs as one small container (about 25 MB).

## Features

- **IP Map**: every address of a subnet, from a ping scan plus Kea's leases and reservations and AdGuard's DNS names. Each one shows as *reserved*, *DHCP*, *fixed*, *offline* or *free*. Filter, search, add a label or a note, and "Convert to reserved" in one click.
- **DHCP**: Kea's leases and reservations. Create, edit and delete reservations. Changes go into Kea's memory and are saved to `kea-dhcp4.conf` with `config-write`. A backup is taken first, and if saving fails, the change is undone.
- **DNS**: AdGuard Home DNS rewrites. List, add, edit and delete them. A reservation can carry a DNS name (one is suggested from the hostname). When the reservation moves or is deleted, the app asks whether to move or delete the name too. Exact duplicates are refused. **Sync client** on a row creates or updates the AdGuard client (Settings → Clients) for that name and IP. A new client follows AdGuard's global settings; an existing one keeps all its settings and only gets the name or IP.
- **Subnets**: import them from Kea, or add your own. **Edit** changes the name, the Kea link and background scans, and for a Kea subnet also its pools, gateway, DNS servers, domain name and lease time.
- **Change log**: every change the app made, newest first.

Safety: the app warns before a reservation lands inside a DHCP pool or on an address that is in use, and asks you to confirm. Reservations it can't safely edit (client-id, DUID and similar) are shown read-only. Extra settings on a reservation, such as `option-data`, are kept when it is edited.

## How it works

```
             browser
                │  HTTP, session cookie
        ┌───────▼────────┐
        │    ipam-go     │  SQLite in /data: subnets, scan results,
        │  (one binary)  │  notes, DNS links, change log, Kea backups
        └──┬─────────┬───┘
 Basic Auth│         │Basic Auth           ICMP ping
  ┌────────▼───┐ ┌───▼───────────┐   ┌──────────────────┐
  │ Kea DHCPv4 │ │ AdGuard Home  │   │ your LAN subnets │
  │ control API│ │ /control/...  │   └──────────────────┘
  └────────────┘ └───────────────┘
```

Kea remains the source of truth for leases and reservations, and AdGuard for DNS rewrites. The app's own database only holds what neither of them knows: scan results, labels and notes, which DNS name belongs to which reservation, and the change log.

## Quick start

1. Prepare Kea (see [Kea prerequisites](#kea-prerequisites)). AdGuard Home only needs its admin login.
2. Create the configuration:
   ```sh
   cp ipam.env.example ipam.env   # then edit it: addresses, passwords, admin login
   ```
3. Start it, with either the published image or a local build:

   **Published image** (GitHub Container Registry, built by CI from `main` and from version tags):
   ```yaml
   # docker-compose.yml
   services:
     ipam:
       image: ghcr.io/allangood/ipam-go:latest   # or a version, e.g. :1.0
       restart: unless-stopped
       ports: ["8080:8080"]
       env_file: ipam.env
       volumes: ["./data:/data"]
       cap_add: [NET_RAW]   # ICMP ping for the IP scan
   ```
   ```sh
   docker compose up -d
   ```

   **Build it yourself** with the `docker-compose.yml` in this repository:
   ```sh
   docker compose up -d --build   # Podman: podman-compose up -d --build
   ```
4. Open `http://<host>:8080`, sign in with `IPAM_ADMIN_USER` / `IPAM_ADMIN_PASSWORD`, and go to **Subnets → Import from Kea**.

The status dots in the header show whether Kea, AdGuard and the scanner are reachable.

## Configuration

All settings are environment variables, usually from `ipam.env`. That file is git-ignored because it holds passwords.

| Variable | Default | |
|---|---|---|
| `IPAM_LISTEN` | `:8080` | address and port to listen on |
| `IPAM_DATA_DIR` | `/data` | SQLite database and Kea config backups |
| `IPAM_ADMIN_USER`, `IPAM_ADMIN_PASSWORD` | required | the app's login |
| `KEA_URL`, `KEA_USER`, `KEA_PASSWORD` | required | Kea control socket and its Basic Auth. `KEA_URL` must not contain `user:pass@`: the app refuses it, so put the credentials in `KEA_USER` / `KEA_PASSWORD` |
| `KEA_SERVICE` | empty | set to `dhcp4` only when going through `kea-ctrl-agent` |
| `ADGUARD_URL`, `ADGUARD_USER`, `ADGUARD_PASSWORD` | required | AdGuard Home web address and login. Same rule: no `user:pass@` in the URL |
| `DNS_DOMAIN` | `lan` | suggested DNS names are `<hostname>.<domain>` |
| `SCAN_INTERVAL` | `5m` | background scans; minimum `30s`, or `0` to turn them off |
| `KEA_BACKUP_KEEP` | `20` | Kea config backups kept in `/data/kea-backups`; minimum `1`. Files are written `0600`, because Kea's config can contain database passwords |

### Ping and container privileges

The container needs `NET_RAW` to ping (already set in the compose file). The image runs as root with only `NET_RAW` added, because file capabilities on a non-root binary are unreliable under rootless Podman. If raw sockets aren't available, the app falls back to unprivileged ICMP. That works when the host's `net.ipv4.ping_group_range` includes the container's group, and is what rootless Podman usually ends up using. Scans go out through the container's normal network, so no host networking is needed. Subnets larger than /22 are not scanned.

### Security

- Passwords for Kea and AdGuard are never logged or returned by the API.
- Only a SHA-256 hash of each session token is stored. Sign-in attempts are rate-limited, and cookies are `SameSite=Strict`.
- The connection to Kea and AdGuard is plain HTTP with Basic Auth. The app itself serves plain HTTP too, so it is meant for a trusted home network. Put a reverse proxy with TLS in front of it if it has to cross anything else.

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
2. **Hooks** for lease, reservation and subnet commands (paths are those of ISC's packages and images; check yours):
   ```json
   "hooks-libraries": [
     { "library": "/usr/lib/kea/hooks/libdhcp_lease_cmds.so" },
     { "library": "/usr/lib/kea/hooks/libdhcp_host_cmds.so" },
     { "library": "/usr/lib/kea/hooks/libdhcp_subnet_cmds.so" }
   ]
   ```
   `libdhcp_subnet_cmds.so` is only needed to edit subnet settings. Without it, those settings are read-only and the rest of the app works. On Debian and Ubuntu packages the directory is usually `/usr/lib/x86_64-linux-gnu/kea/hooks/`.
3. **Reservations live in the config file.** The app adds reservations to Kea's memory and then runs `config-write`, which rewrites `kea-dhcp4.conf` itself. So:
   - the Kea process must be allowed to write its config file, and the directory it is in;
   - Kea only writes inside its config directory, which is fine, since the app always writes the file Kea loaded;
   - when `config-write` rewrites the file, comments and your formatting are lost, and any `<?include ?>` is expanded. Keep your hand-made copy for reference.
4. Restart Kea and check from the IPAM host:
   `curl -s -u ipam:a-long-password -H 'Content-Type: application/json' -d '{"command":"version-get"}' http://<kea-host>:8000/`

Reservations identified by something other than a MAC address (client-id, DUID, circuit-id, flex-id) are shown but read-only in the app. Any other settings on a reservation, such as `option-data`, are kept when the app edits it.

**Optional: limit the API user.** If you have ISC's RBAC hook (`libdhcp_rbac.so`, a subscriber hook), you can allow only the commands this app uses: `version-get`, `lease4-get-all`, `reservation-get-all`, `reservation-get`, `reservation-add`, `reservation-update`, `reservation-del`, `subnet4-update`, `config-get`, `config-write`.

## AdGuard Home prerequisites

None beyond an admin login: the app uses AdGuard's web API (`/control/rewrite/*` and `/control/clients*`) with the same username and password as the web UI. AdGuard itself accepts the same name pointing to the same address twice, but the app refuses exact duplicates.

## Development

Needs Go 1.26 or newer (`go.mod` sets the minimum; the image builds with Go 1.27), Node 24, and Docker or Podman. The frontend is React 19 with Mantine, TanStack Query and Vite (versions in `web/package.json`). `web/package-lock.json` is committed and the image build uses `npm ci`.

```sh
make dev-up            # Kea 3.2 on 127.0.0.1:18000 and AdGuard on 127.0.0.1:13000, with sample data
                       # Podman: make COMPOSE=podman-compose dev-up
make web               # build the frontend once (the Go binary embeds web/dist)
make run-dev           # the app on http://127.0.0.1:8080 (admin / admin)
cd web && npm run dev  # optional: Vite with hot reload on :5173, proxying /api to :8080
make test              # Go and frontend tests
make dev-down
```

`make dev-up` keeps an existing `dev/run/kea/kea-dhcp4.conf`. If yours is older than the subnet settings feature, add the `libdhcp_subnet_cmds.so` line from `dev/kea/kea-dhcp4.conf` by hand and restart the containers.

The passwords in `dev/` (`dev/ipam.env`, `dev/kea/ipam.pass`) only work against these local test containers. Don't reuse them.

No `make`? The targets are short, so read the `Makefile` and run the commands by hand. The Go race detector needs gcc. Without gcc, run the tests in a container:
`podman run --rm -v "$PWD":/src:Z -w /src docker.io/library/golang:1.27 sh -c 'go test -race ./internal/...'`

### Project layout

```
cmd/ipam/            main: configuration, wiring, HTTP server, shutdown
internal/config/     environment variables and their checks
internal/kea/        Kea control API client (leases, reservations, config-write)
internal/adguard/    AdGuard Home rewrite and client API client
internal/scanner/    ICMP ping sweeps
internal/inventory/  the logic: IP map, reservations with rollback, DNS links, scans
internal/store/      SQLite database and migrations
internal/auth/       admin login, sessions, rate limit
internal/api/        HTTP handlers and JSON errors
web/                 React app (embedded into the binary from web/dist)
dev/                 local Kea and AdGuard containers with sample data
docs/superpowers/    design spec and implementation plan
```

## CI and releases

GitHub Actions runs two workflows:

- **CI** (`.github/workflows/ci.yml`), on every pull request and push to `main`. It covers `gofmt`, `go vet`, Go tests with the race detector and a Go build, then the frontend tests, type check and production build.
- **Publish Docker image** (`.github/workflows/docker-publish.yml`) builds the image and pushes it to the GitHub Container Registry as `ghcr.io/allangood/ipam-go`:

  | Trigger | Tags |
  |---|---|
  | push to `main` | `latest`, `main`, `sha-<commit>` |
  | tag `v1.2.3` | `1.2.3`, `1.2`, `sha-<commit>` |

  It logs in with the workflow's own `GITHUB_TOKEN`, so there are no secrets to set up. New packages on GitHub start private: to pull without logging in, make the package public under the package's Package settings → Change visibility. Otherwise run `docker login ghcr.io` first, using a personal access token with `read:packages`.

To release, create and push a version tag: `git tag v1.0.0 && git push origin v1.0.0`.

Dependabot (`.github/dependabot.yml`) opens weekly update PRs for Go modules, npm packages, base images and GitHub Actions.
