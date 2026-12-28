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
| `KEA_URL`, `KEA_USER`, `KEA_PASSWORD` | required | Kea control socket and its Basic Auth. `KEA_URL` must not contain `user:pass@`: the app refuses it, put the credentials in `KEA_USER` / `KEA_PASSWORD` |
| `KEA_SERVICE` | empty | `dhcp4` only when going through `kea-ctrl-agent` |
| `ADGUARD_URL`, `ADGUARD_USER`, `ADGUARD_PASSWORD` | required | AdGuard Home web address and login. Same rule: no `user:pass@` in the URL |
| `DNS_DOMAIN` | `lan` | suggested DNS names are `<hostname>.<domain>` |
| `SCAN_INTERVAL` | `5m` | background scans; minimum `30s`, or `0` to turn them off |
| `KEA_BACKUP_KEEP` | `20` | Kea config backups kept in `/data/kea-backups` (minimum `1`; files are written `0600` because Kea's config can contain database passwords) |

The container needs `NET_RAW` (already in `docker-compose.yml`) to ping. The image runs as root with only `NET_RAW` added, because file capabilities on a non-root binary are unreliable under rootless Podman. Rootless Podman may still end up using unprivileged ping, which works too. Without it the app tries unprivileged ping, which works when the host's `net.ipv4.ping_group_range` includes the container's group. The status dots in the header tell you if neither works. Scans reach your LAN through the container's normal outbound network, so no host networking is needed. Subnets larger than /22 are not scanned.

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

Needs Go 1.26 or newer (`go.mod` sets the floor; the image builds with Go 1.27), Node 24, and Docker or Podman. The frontend uses the latest majors (React 19, Mantine 9, Vite 8, TypeScript 7); `web/package-lock.json` is committed and the image build uses `npm ci`.

```sh
make dev-up            # Kea 3.2 on 127.0.0.1:18000, AdGuard on 127.0.0.1:13000, with sample data
                       # Podman: make COMPOSE=podman-compose dev-up
make web               # build the frontend once (the Go binary embeds web/dist)
make run-dev           # the app on http://127.0.0.1:8080 (admin / admin)
cd web && npm run dev  # optional: Vite with hot reload on :5173, proxying /api to :8080
make test              # Go and frontend tests
make dev-down
```

No `make`? The targets are short; read the `Makefile` and run the commands by hand. The Go race detector needs gcc, so without it run the tests in a container:
`podman run --rm -v "$PWD":/src:Z -w /src docker.io/library/golang:1.27 sh -c 'go test -race ./internal/...'`
