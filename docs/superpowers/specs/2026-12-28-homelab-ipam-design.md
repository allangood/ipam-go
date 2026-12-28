# Homelab IPAM — Design Spec

Date: 2026-12-28
Status: Draft, awaiting review

## 1. Purpose and scope

A small IP address management (IPAM) web app for a homelab, used by a single
admin. It runs in a Docker container on its own machine, on the same LAN as the
DHCP and DNS servers, and manages them through their HTTP APIs.

- **DHCP:** ISC Kea DHCPv4 (HTTP control API, Basic Auth, no TLS).
- **DNS:** AdGuard Home (HTTP API, Basic Auth, no TLS).
- **IPv4 only.**

### Version 1 features

1. **IP scan:** ping sweep of configured subnets, showing every address and
   whether it is DHCP, reserved, fixed, offline or free.
2. **DHCP (Kea):** list leases; list, add, edit and delete reservations;
   "convert lease to reservation".
3. **DNS (AdGuard):** list, add, edit and delete DNS rewrites, linked to
   reservations where relevant.

### Out of scope for version 1

IPv6; multiple users or roles; ARP/MAC discovery; reverse DNS, MAC vendor
lookup and port checks; per-scan history and graphs; managing any Kea or
AdGuard setting other than reservations and rewrites; TLS.

## 2. Key decisions

| Topic | Decision |
|---|---|
| Users | Homelab, one admin |
| Backend | Go, single binary |
| Frontend | React + TypeScript + Vite SPA, embedded in the Go binary (`go:embed`) |
| UI library | Mantine (tables, forms, modals) + TanStack Query |
| Router | `chi` |
| Database | SQLite via `modernc.org/sqlite` (pure Go, no CGO) |
| Ping | `pro-bing` |
| Data ownership | The app stores only what Kea and AdGuard don't. Leases, reservations and rewrites are always read live. |
| Kea reservation storage | In `kea-dhcp4.conf`: changes go to Kea's memory (`operation-target: memory`), then `config-write` |
| Scan method | ICMP ping only (no ARP), on a schedule and on demand |
| Reservation ↔ DNS | Linked, with a suggested name; the user confirms every linked change |
| App login | One admin, credentials from environment variables, session cookie |
| Deployment | One container, one port, one `/data` volume |

## 3. Architecture

```
┌──────────── Docker container: ipam ─────────────┐
│  Go binary                                       │
│  ├─ HTTP server (:8080)                          │
│  │   ├─ /            → React app (embedded)      │
│  │   └─ /api/...     → REST API (needs session)  │
│  ├─ auth      – admin login, session cookies     │
│  ├─ kea       – Kea API client                   │──HTTP+Basic──▶ Kea
│  ├─ adguard   – AdGuard API client               │──HTTP+Basic──▶ AdGuard Home
│  ├─ scanner   – ping sweep (timer + on demand)   │──ICMP────────▶ LAN
│  ├─ inventory – merges scan + Kea + AdGuard data │
│  └─ store     – SQLite                           │
└──────────────── /data volume ────────────────────┘
```

### Packages

- **`internal/config`**: reads and validates environment variables.
- **`internal/kea`**: Kea command client. Operations: `version-get`,
  `list-commands`, `lease4-get-all`,
  `reservation-get-all`, `reservation-get`, `reservation-add`,
  `reservation-update`, `reservation-del`, `config-get`, `config-write`.
  - Adds `"service": ["dhcp4"]` when `KEA_SERVICE` is set (kea-ctrl-agent).
  - Uses `reservation-update` if Kea supports it (checked at startup with
    `version-get` / `list-commands`); otherwise delete then add.
  - Maps Kea result codes: 0 = ok, 1 = error, 2 = unsupported,
    3 = empty / not found (returned as an empty result, not an error).
  - Knows nothing about the rest of the app.
- **`internal/adguard`**: AdGuard Home client. Operations: `GET /control/status`,
  `GET /control/rewrite/list`, `POST /control/rewrite/add`,
  `POST /control/rewrite/delete`, `PUT /control/rewrite/update`. If update is
  unsupported (older AdGuard), it deletes then adds.
- **`internal/scanner`**: pings every address in a subnet with limited
  concurrency and returns which IPs replied and their round-trip time. It does
  not touch the database.
- **`internal/store`**: all SQLite access; migrations embedded and run at
  startup.
- **`internal/inventory`**: core logic. Merges scan, Kea and AdGuard data into
  one view per IP, and runs multi-step actions (Section 6). Depends on
  interfaces for Kea, AdGuard, scanner and store, so it can be tested with
  fakes.
- **`internal/auth`**: login, password check, sessions, login rate limiting.
- **`internal/api`**: thin HTTP handlers over `inventory` and `auth`; serves the
  embedded frontend.
- **`cmd/ipam`**: wiring and startup.

### Configuration (environment variables)

| Variable | Required | Default | Meaning |
|---|---|---|---|
| `IPAM_LISTEN` | no | `:8080` | HTTP listen address |
| `IPAM_DATA_DIR` | no | `/data` | Database and Kea backups |
| `IPAM_ADMIN_USER` | yes | | Admin username |
| `IPAM_ADMIN_PASSWORD` | yes | | Admin password (hashed in memory at startup) |
| `KEA_URL` | yes | | e.g. `http://192.168.1.10:8000` |
| `KEA_USER`, `KEA_PASSWORD` | yes | | Kea Basic Auth |
| `KEA_SERVICE` | no | empty | Set to `dhcp4` when talking to kea-ctrl-agent |
| `ADGUARD_URL` | yes | | e.g. `http://192.168.1.11:3000` |
| `ADGUARD_USER`, `ADGUARD_PASSWORD` | yes | | AdGuard Basic Auth |
| `DNS_DOMAIN` | no | `lan` | Suffix for suggested DNS names |
| `SCAN_INTERVAL` | no | `5m` | Background scan interval; `0` turns it off |
| `KEA_BACKUP_KEEP` | no | `20` | Number of Kea config backups kept |

The app refuses to start if a required variable is missing.

## 4. Data model (SQLite)

The database holds only data that Kea and AdGuard don't.

| Table | Columns | Purpose |
|---|---|---|
| `subnets` | id, cidr (unique), name, kea_subnet_id (nullable), scan_enabled, created_at | Ranges to scan and display; `kea_subnet_id` links to Kea |
| `hosts` | ip (unique), subnet_id, first_seen, last_seen, last_rtt_ms, alive, label, note | Latest state per IP that has ever replied or been labeled |
| `scan_runs` | id, subnet_id, started_at, finished_at, alive_count, trigger (`scheduled`/`manual`), error | Last scan time and outcome |
| `dns_links` | id, kea_subnet_id, hw_address, ip, dns_name, created_at | Links a reservation (subnet + MAC) to the DNS rewrite it created |
| `change_log` | id, time, action, target, details (JSON), result (`ok`/`error`), message | History of every change sent to Kea or AdGuard |
| `sessions` | token_hash, expires_at | Login sessions |

- The admin password is never stored in the database.
- Subnets can be created by hand or imported from Kea. The import reads
  `subnet4` (id, subnet, pools) from `config-get`, so the `subnet_cmds` hook
  is not needed.
- A subnet larger than /22 can be stored but cannot have scanning turned on.
- A `dns_links` row whose rewrite no longer exists in AdGuard shows as
  "link broken", with actions "recreate DNS name" or "forget link". Nothing is
  repaired silently.

## 5. Features and screens

Pages: **IP Map**, **DHCP** (Leases / Reservations tabs), **DNS**, **Subnets**,
**Change Log**, **Login**. A header shows status dots for Kea, AdGuard and the
scanner.

### 5.1 IP scan and IP Map

- **Scanning**
  - Background scan every `SCAN_INTERVAL` for each subnet with scanning on,
    plus a "Scan now" button per subnet.
  - Up to 64 pings at once, 1-second timeout, 1 retry.
  - One scan per subnet at a time; "Scan now" during a scan returns the
    running scan.
  - Network and broadcast addresses are skipped.
  - Each scan updates `hosts` (first_seen, last_seen, rtt, alive) and writes a
    `scan_runs` row.
- **IP Map** lists every address in the selected subnet. Status rules, applied
  in this order:
  1. **Reserved**: a Kea reservation exists for the IP.
  2. **DHCP**: an active Kea lease exists for the IP.
  3. **Fixed**: replied to the last scan, but no reservation or lease.
  4. **Offline**: has a `hosts` row but did not reply to the last scan.
  5. **Free**: none of the above.
- Columns: IP, status, ping (ms), MAC and hostname (from Kea), DNS names
  (AdGuard rewrites whose answer is the IP), last seen, label/note.
- Filter by status, text search.
- Clicking a row opens a side panel with details and actions: convert to
  reserved (DHCP rows), add reservation (Fixed/Free rows), add DNS name, edit
  label and note.

### 5.2 DHCP (Kea)

- **Leases tab:** IP, MAC, hostname, subnet, expiry, "Reserved" badge.
  "Convert to reserved" opens the reservation form filled in from the lease,
  with suggested DNS name `<hostname>.<DNS_DOMAIN>` (empty if no hostname).
- **Reservations tab:** subnet, MAC, IP, hostname, linked DNS name; add, edit,
  delete.
- **Reservation form:** subnet, MAC (`hw-address`), IP, hostname, optional DNS
  name.
- **Validation before calling Kea:**
  - Blocks: invalid MAC or IP; IP outside the subnet; IP already reserved in
    the subnet; MAC already reserved in the subnet; subnet has no
    `kea_subnet_id`.
  - Warns but allows: IP currently leased to a different MAC; IP inside a
    dynamic pool.
- Reservations are identified by MAC only (`hw-address`).

### 5.3 DNS (AdGuard)

- Lists all rewrites (domain, answer) and marks linked ones with their
  reservation.
- Add, edit, delete. Editing or deleting a linked rewrite shows the linked
  reservation and asks for confirmation; the link is updated or removed.
- Warns but allows: the domain already exists; an IPv4 answer outside every
  known subnet.
- Wildcard domains and non-IPv4 answers (CNAME-style) are listed and editable
  as plain text, without IPv4 validation.

### 5.4 Linked reservation and DNS actions

- Creating or converting a reservation offers a DNS name (editable, can be
  cleared).
- Changing a reservation's IP offers to update its linked DNS rewrite.
- Deleting a reservation asks whether to also delete its linked DNS rewrite.

## 6. Error handling

### 6.1 Multi-step changes

Steps run in a fixed order. Each step's result is written to `change_log`.

**Create / convert reservation**

1. Validate (5.2). On failure, nothing is sent.
2. Back up Kea's running config (6.3).
3. `reservation-add` (memory). On failure, show Kea's message and stop.
4. `config-write`. On failure, `reservation-del` (memory) to undo step 3,
   then show the error.
5. If a DNS name was given: add the AdGuard rewrite. On failure, keep the
   reservation and show "Reservation saved, DNS name failed" with a
   **Retry DNS** button.
6. Save the `dns_links` row (only if step 5 succeeded).

**Edit reservation**

1. Validate; re-read the reservation from Kea (`reservation-get`). If it
   differs from what the user loaded, stop and ask them to reload.
2. Back up the running config.
3. `reservation-update` (or delete + add). On failure, stop.
4. `config-write`. On failure, restore the previous reservation in memory,
   then show the error.
5. If the IP changed and the user agreed: update the linked rewrite. On
   failure, keep the reservation and offer **Retry DNS**.
6. Update `dns_links`.

**Delete reservation**

1. Re-read from Kea (as above).
2. Back up the running config.
3. `reservation-del` (memory). On failure, stop.
4. `config-write`. On failure, re-add the reservation in memory, then show the
   error.
5. If the user agreed: delete the linked rewrite. On failure, report it and
   leave the `dns_links` row so it shows as needing attention.
6. Delete the `dns_links` row (if step 5 ran and succeeded, or was not
   requested).

### 6.2 Concurrency

All Kea write sequences run one at a time, behind a single lock in
`inventory`, because each `config-write` saves the whole config.

### 6.3 Kea config backups

The app cannot read `kea-dhcp4.conf` (different machine). Before every
`config-write` sequence, it saves the output of `config-get` to
`/data/kea-backups/<timestamp>.json`, keeping the newest `KEA_BACKUP_KEEP`
copies. Restoring is a manual `config-set`. The README tells the user to copy
their hand-written config once before first use, because `config-write`
removes comments, formatting and includes.

### 6.4 Unavailable services

- Kea and AdGuard calls time out after 5 seconds.
- Pages still load and show a banner ("Kea unreachable", "AdGuard
  unreachable"); the IP Map shows scan data with Kea/DNS columns marked
  unknown and statuses limited to Fixed/Offline/Free.
- Write actions that need an unreachable service are disabled with an
  explanation.

### 6.5 Scanner permissions

At startup the scanner tries privileged ICMP, then unprivileged (UDP) ICMP. If
neither works, scanning is disabled and the UI explains how to fix it (add the
`NET_RAW` capability or set `net.ipv4.ping_group_range`), instead of showing
every IP as down.

### 6.6 Login and secrets

- Password compared in constant time against a bcrypt hash made at startup.
- Session token: 32 random bytes; only its SHA-256 hash is stored. Cookie is
  HttpOnly, SameSite=Strict, 7-day expiry.
- 5 failed logins per minute per client IP → further attempts refused for one
  minute.
- All `/api` write requests must have `Content-Type: application/json`.
- Kea and AdGuard credentials are never logged and never returned by the API.

## 7. REST API (outline)

All under `/api`, JSON, session required except login.

| Method & path | Purpose |
|---|---|
| `POST /api/login`, `POST /api/logout`, `GET /api/me` | Session |
| `GET /api/status` | Kea / AdGuard / scanner health |
| `GET/POST /api/subnets`, `PUT/DELETE /api/subnets/{id}`, `POST /api/subnets/import-kea` | Subnets |
| `GET /api/subnets/{id}/ipmap` | Merged per-IP view |
| `POST /api/subnets/{id}/scan` | Scan now |
| `PUT /api/hosts/{ip}` | Label and note |
| `GET /api/leases` | Kea leases |
| `GET/POST /api/reservations`, `PUT/DELETE /api/reservations/{subnetId}/{mac}` | Reservations (body includes linked DNS choices) |
| `POST /api/reservations/{subnetId}/{mac}/retry-dns` | Retry a failed DNS step |
| `GET/POST /api/dns`, `PUT/DELETE /api/dns` (body: domain + answer) | Rewrites |
| `GET /api/changelog` | Change log, newest first, paginated |

Errors use one shape: `{"error": "...", "detail": "...", "step": "..."}`, where
`step` names the failed step of a multi-step change.

## 8. Testing

- **`kea`, `adguard`:** tested against `httptest` servers returning real JSON
  formats, including Kea result codes 1/2/3, AdGuard 4xx, timeouts and wrong
  credentials.
- **`inventory`:** fake Kea, AdGuard, scanner and store. Covers the status
  rules (5.1) and every failure branch in 6.1.
- **`store`:** temporary SQLite file, including migrations.
- **`scanner`:** fake pinger; covers address listing, skipping
  network/broadcast, concurrency limit, retry. No real pings in unit tests.
- **`api` / `auth`:** login, rate limit, session requirement, JSON-only rule.
- **Frontend:** Vitest + React Testing Library for the reservation/convert
  form, DNS form and IP Map status display.
- **Local environment:** `docker-compose.dev.yml` with real Kea (with
  `lease_cmds` and `host_cmds`) and AdGuard Home containers for manual
  end-to-end testing.

## 9. Deployment

- Multi-stage Dockerfile: Node builds `web/`, Go builds a static binary that
  embeds it, then a minimal runtime image.
- Example `docker-compose.yml` with port 8080, `./data:/data`,
  `cap_add: [NET_RAW]`, and the environment variables from Section 3.
- README covers Kea prerequisites: HTTP control socket (or kea-ctrl-agent)
  with Basic Auth, `lease_cmds` and `host_cmds` hooks, write permission for
  `config-write` within Kea's config directory, a manual backup of the
  original config, and optionally the RBAC hook limiting the API user to the
  commands in Section 3.

## 10. Project layout

```
/workdir/kea
├── cmd/ipam/main.go
├── internal/
│   ├── api/  auth/  config/
│   ├── kea/  adguard/  scanner/
│   └── inventory/  store/
├── web/                  React + Vite + TypeScript
├── docs/superpowers/specs/
├── Dockerfile
├── docker-compose.yml
├── docker-compose.dev.yml
└── README.md
```
