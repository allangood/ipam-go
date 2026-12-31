# CLAUDE.md

ipam-go: a homelab IP address manager. One Go binary serves a JSON API and an embedded React SPA, and brings together ISC Kea (DHCPv4), AdGuard Home (DNS rewrites) and ICMP ping scans. The README covers setup, configuration and the Kea prerequisites.

## Commands

```sh
make web        # build the frontend into web/dist (Go embeds it, so build it before `go build`/`go vet`)
make test       # go test ./internal/... and vitest
make dev-up     # local Kea and AdGuard containers with sample data; then `make run-dev` (admin/admin)
cd web && npm run dev   # Vite on :5173, proxies /api to :8080
```

CI runs `gofmt -l cmd internal web/embed.go`, `go vet ./...`, `go test -race ./...`, then `npm test -- --run` and `npm run build` (which runs `tsc --noEmit`). Keep all of these passing. If `web/dist` doesn't exist, `mkdir -p web/dist && echo '<!doctype html>' > web/dist/index.html` is enough for Go builds and tests.

## Architecture

```
cmd/ipam            wiring only: config → store → clients → inventory.Service → api.New
internal/config     env vars, parsed through an injected getenv
internal/kea        thin Kea control-API client (no business logic)
internal/adguard    thin AdGuard rewrite-API client
internal/scanner    ICMP sweeps (raw socket, falls back to unprivileged)
internal/inventory  ALL business logic
internal/store      SQLite (modernc, pure Go, CGO_ENABLED=0)
internal/auth       single admin login, sessions, rate limit
internal/api        chi router, handlers, error → HTTP mapping
web/                React 19 + Mantine + TanStack Query + react-router, embedded via web/embed.go
```

**Sources of truth.** Kea owns leases and reservations, and AdGuard owns DNS rewrites. Never copy them into SQLite. The store keeps only what neither one knows: subnets, scan results, host labels and notes, DNS links (reservation ↔ DNS name), the change log and sessions. Reads always go live to Kea and AdGuard.

**Layering.** Handlers in `internal/api` decode, call one `inventory.Service` method and encode the result. They hold no logic. `inventory` depends on the `Kea`, `DNS` and `Sweeper` interfaces declared in `service.go`, not on the concrete clients. If you add a client method, add it to the interface, to the fakes in `inventory/fakes_test.go` and to the stubs in `api/server_test.go`.

## Key patterns

### Errors (`inventory/errors.go` → `api/errors.go`)
Return typed errors from `inventory`. `writeError` maps them to HTTP:
- `ValidationError` (use `invalid(...)`) → 400
- `ConfirmError{Warnings}` → 422. The client asks the user and resends with `confirm: true`.
- `ConflictError` → 409. The data changed outside the app; uses optimistic checks against `expected*` fields.
- `ErrNotFound` → 404
- `StepError{Step, Err}` → 502. One named step of a multi-step change failed.
- `UnavailableError` (use `unavailable("Kea", err)`) → 503
- anything else → 500

### Kea write sequence (`inventory/reservations.go`)
Every reservation change follows this order:
1. `s.keaMu.Lock()`: one Kea write sequence at a time, because each one ends with `config-write` of the whole config.
2. Validate and normalize (`NormalizeMAC`, `ParseIPv4`). On updates and deletes, re-read and compare to the user's `expected*` values (`currentReservation`).
3. Return `ConfirmError` if there are warnings and `!Confirm`.
4. `ctx = context.WithoutCancel(ctx)`, so a client disconnect can't stop the change or its rollback halfway.
5. `s.backup()`: `config-get` saved to `BackupDir`, mode 0600, pruned to `BackupKeep`.
6. The Kea memory change (`reservation-add/update/del`; `replaceReservation` falls back to delete+add when update is unsupported).
7. `s.configWrite(ctx, target, undo)`: on failure it runs `undo` and reports both errors (`withRollback`).
8. DNS last, best-effort. A DNS failure goes in `MutationResult.DNSError` and does not fail the reservation change.

Log each external step with `s.logChange(...)`. It never fails the caller.

Keep unknown reservation fields (option-data and so on): edit a copy of the reservation you read, don't rebuild it. Non-MAC reservations are `ReadOnly`.

### Subnet settings (`inventory/subnetdoc.go`, `inventory/subnetsettings.go`)
`subnetDoc` holds one subnet from `config-get` as generic JSON, so unknown fields survive. `apply` returns a changed copy and leaves untouched parts exactly as Kea had them. Never send `reservations` in `subnet4-update`: Kea refuses it and keeps the existing ones. The fingerprint (SHA-256 of the subnet without reservations) is the optimistic check. Encode what is sent with `keaJSON`: Kea uses one `\u00XX` escape per non-ASCII byte. If `subnet4-update` gets no answer, the old subnet is sent back.

### DNS links
`store.dns_links` ties `(kea_subnet_id, hw_address)` to a DNS name and IP. A link is "broken" when its rewrite no longer exists in AdGuard. Moving or deleting a reservation can move or delete its rewrite (`UpdateDNS`/`DeleteDNS` flags). Exact duplicate rewrites are refused. Compare rewrites with `rewriteKey` (domain lower-cased).

### Store
- Migrations: the `migrations` slice in `store/migrate.go`, tracked by `PRAGMA user_version`. **Never edit a released migration. Append a new one.**
- `SetMaxOpenConns(1)`, WAL, foreign keys on. Times are stored as Unix seconds.
- Has its own `ErrNotFound` and `ErrDuplicate`. `inventory` translates them.

### Concurrency
- `scanMu` + `scans` map: concurrent scan requests for one subnet share one running scan (`scanCall`).
- Background goroutines in `main` use `wg.Go` and stop on the signal context before the store closes.

### Security invariants
- Never log or return Kea or AdGuard passwords. Log only `hostOf(url)`. Config rejects `user:pass@` in URLs.
- Writes under `/api` must be `Content-Type: application/json` (`jsonOnly`). Together with `SameSite=Strict` cookies, this is the CSRF defense.
- Request bodies go through `decode` (1 MiB cap). Sessions store only the SHA-256 of the token.

## Frontend patterns (`web/src`)
- All HTTP goes through `api<T>()` in `api/client.ts`. It throws `ApiError` (status, detail, step, warnings) and dispatches `ipam:unauthorized` on a 401. `App.tsx` listens for it and returns to the login page.
- Queries live in `api/hooks.ts` with keys from `qk`. TS types in `api/types.ts` mirror the Go JSON tags (camelCase).
- After a mutation, call `qc.invalidateQueries()` (all queries). Data comes from several systems, so a broad refresh is the norm.
- Wrap mutations that can return 422 in `withConfirm(send)` (`lib/confirm.ts`). It asks in the app's dialog.
- User feedback: `notifyOk` / `notifyError` / `notifyWarn` (`lib/notify.ts`). Show `DNSError` from mutation results as a warning, not as a failure.
- Pure logic goes in `lib/*.ts` with unit tests. Component tests use `renderWithProviders` from `test/render.tsx`.
- Pages are built from shared parts: `PageHeader`, `FilterBar`, `DataList` (table, or cards on a phone), `FormModal` and the list states in `PageParts.tsx`. Pages describe columns and actions; they don't lay out tables themselves.
- `useScreen()` (`lib/screen.ts`) gives `phone`, `medium` or `wide`. Tests use `setScreen(...)`.
- Every list row opens what it shows (`onOpen` of `DataList`): an address opens its card (`HostPanel`, or `AddressPanel` outside the IP Map), a name or subnet its form. Row actions are shortcuts.
- Every add or edit is a form in a `FormModal`, mounted only while open. Forms use `useFormBusy()` and `FormActions`.
- Never use `window.confirm` or `window.prompt`. Ask with `confirmAction(...)` (`lib/confirm.ts`), which resolves to null when the user cancels.
- The verb is "Delete", it is red and always the last action. Row actions are `RowActionItem`s; set `blocked` to say why one is unavailable.
- Colors live in `theme.ts` and `app.css`. Icons are Material Symbols, outlined, weight 300.
- `dev/ui-check.mjs` opens every page in a real browser at three sizes and fails on overflow, small touch targets and low contrast. Copy it to an empty folder, `npm i playwright axe-core` there, and run it in the matching `mcr.microsoft.com/playwright` image against the dev app.
- The configured DNS domain comes from `/me` (`dnsDomain`) and is passed to pages as a prop.

## Testing
- Go tests use real SQLite in `t.TempDir()` with fake Kea and AdGuard (`fakeKea.fail[method]` injects errors, `hook[method]` runs code mid-call), and a fixed `testNow` through `Options.Now`.
- Test rollback paths and change-log entries whenever you add a write sequence.

## Conventions
- Commits: Conventional Commits with an optional scope, e.g. `feat(web): ...`, `fix(web): ...`.
- Go module name is `ipam` (imports look like `ipam/internal/...`).
- Comments and user-facing messages are short plain sentences that say what to do next (see the error strings in `inventory`).
