# Kea subnet settings: design

Date: 2026-12-31
Status: awaiting review

## Goal

Change routine DHCP settings of an existing Kea subnet from the app, instead of
editing `kea-dhcp4.conf` by hand.

Editable per subnet: pools, gateway (`routers`), DNS servers
(`domain-name-servers`), domain name (`domain-name`) and lease time.

Out of scope: creating or deleting subnets, global settings, shared-network
settings, other DHCP options, and DHCPv6.

## Approach

Use `subnet4-update` from Kea's `libdhcp_subnet_cmds.so` hook, then
`config-write`. The target server runs Kea 3.2.1 and has the library installed.

Rejected:

- `config-set`: replaces the whole config, so a mistake can affect all of DHCP.
- `subnet4-delta-add` / `subnet4-delta-del`: resizing a pool takes two commands,
  so a failure can leave half a change.

### Behaviour confirmed on Kea 3.2.1

Tested against a throwaway container:

- `subnet4-update` refuses a subnet that contains `reservations`. When they are
  left out, Kea keeps the existing ones, in memory and after `config-write`.
- Sending the old subnet back restores it exactly, so undo is one command.
- Unmanaged fields such as `user-context` survive if they are sent back.
- A subnet inside a shared network stays in that network.
- Kea rejects overlapping, reversed and out-of-subnet pools and changes nothing.
- An active lease outside a shrunken pool stays in the lease database.
- `config-get` shows lease times on every subnet, even inherited ones. Inherited
  options are not copied into the subnet.
- `valid-lifetime` must lie between `min-valid-lifetime` and `max-valid-lifetime`.

Not tested: what a device gets when it renews a lease that is outside the pools.
Messages must not promise that it keeps, or loses, its address.

## API

Both routes need a session, like the rest of `/api`. `{id}` is the Kea subnet ID.

### `GET /api/kea/subnets/{id}/settings`

```json
{
  "id": 1,
  "cidr": "10.89.0.0/24",
  "fingerprint": "<sha256 hex>",
  "editable": true,
  "pools": [{ "key": "10.89.0.100-10.89.0.200", "start": "10.89.0.100", "end": "10.89.0.200" }],
  "gateway":    { "custom": true,  "value": ["10.89.0.1"], "inherited": [], "locked": false },
  "dnsServers": { "custom": false, "value": [], "inherited": ["1.1.1.1"], "locked": false },
  "domainName": { "custom": false, "value": [], "inherited": [], "locked": false },
  "leaseTime":  { "value": 4000, "min": 4000, "max": 4000, "default": 4000 }
}
```

- `fingerprint` is the SHA-256 of the subnet's canonical JSON without
  `reservations`, so editing a reservation does not cause a conflict.
- `editable` is false when `hooks-libraries` has no `libdhcp_subnet_cmds.so`.
- `inherited` and `default` come from the shared network when the subnet is in
  one and it sets the value, otherwise from the global config.
- `locked` is true when the app cannot edit the option safely: it has more than
  one entry for the option, `csv-format` is false, or it is limited to client
  classes. A locked option is shown but never changed.

### `PUT /api/kea/subnets/{id}/settings`

```json
{
  "expectedFingerprint": "<sha256 hex>",
  "pools": [{ "key": "10.89.0.100-10.89.0.200", "start": "10.89.0.100", "end": "10.89.0.150" }],
  "gateway":    { "custom": true,  "value": ["10.89.0.1"] },
  "dnsServers": { "custom": false, "value": [] },
  "domainName": { "custom": true,  "value": ["lan"] },
  "leaseTime": 3600,
  "useDefaultLeaseTime": false,
  "confirm": false
}
```

It returns the new settings in the same shape as `GET`. A pool's `key` is the
pool string from `GET`; a new pool has an empty key.

## Building the updated subnet

Work on a copy of the subnet as generic JSON, so unknown fields are kept. Decode
numbers with `UseNumber`.

- **Reservations:** removed from what is sent.
- **Pools:** a pool with a known `key` keeps its object, and only the range
  changes. An unknown or repeated key is a validation error. An unchanged range
  keeps its original text, including CIDR notation.
- **Options:** matched by space `dhcp4` and codes 3, 6 and 15. Custom changes the
  `data` of the existing entry or adds one; inherited removes the entry. Flags
  such as `always-send` are kept.
- **Lease time:** if minimum, maximum and current value are all equal, all three
  are set. If they differ, the limits are kept and the new value must be between
  them.
- **Use server default:** copies the three lease values from the shared network
  or global config. Kea omits a global minimum or maximum that is not set; use
  `valid-lifetime` for it. They are stored as explicit values, so later changes to the
  default do not follow. The UI says so.

If nothing changed, return the current settings without a backup or a write.

## Save sequence

Follows the existing Kea write sequence, in a new file
`internal/inventory/subnetsettings.go`:

1. Lock `keaMu`.
2. Read the config. Missing subnet: `ErrNotFound`. Different fingerprint:
   `ConflictError`. Hook not loaded: `ValidationError` with the line to add.
3. Validate, then collect warnings. Warnings without `confirm`: `ConfirmError`.
4. `context.WithoutCancel`.
5. `s.backup()`.
6. `subnet4-update`. If the request fails without an answer from Kea, the change
   may have been applied, so send the old subnet back and report both results.
7. `s.configWrite()`, whose undo sends the old subnet back.
8. Read the settings again and return them.

Log `kea.subnet-update` with the old and new subnet, without reservations. The
existing `kea.backup`, `kea.config-write` and `kea.rollback` entries still apply.

### Validation errors (400)

- a pool address that is not IPv4, or is outside the subnet
- a pool whose start is after its end
- pools that overlap
- a custom gateway or DNS list that is empty or has an invalid IPv4 address
- a custom domain that is empty or not a valid domain name
- a lease time outside 60 seconds to 365 days, or outside the kept limits
- a change to a locked option

### Warnings that need confirmation (422)

- Active leases that were inside the old pools and are outside the new ones. List
  up to 10 devices with IP, MAC and hostname, then "and N more". Leases on
  reserved addresses are left out, because reservations work outside pools.
- Removing the last pool: devices without a reservation get no address.
- Leaving the subnet without a gateway.
- A gateway outside the subnet.
- A gateway inside a pool.

The gateway warnings appear only when this request causes them.

## Code changes

| Where | Change |
|---|---|
| `internal/kea` | `SubnetUpdate(ctx, json.RawMessage)`; it only sends the command |
| `internal/inventory` | `subnetsettings.go` with the logic above; `SubnetUpdate` in the `Kea` interface and fakes |
| `internal/api` | two routes and thin handlers; stubs updated |
| `web/src/api` | types and a `useSubnetSettings` hook |
| `web/src/lib/subnetSettings.ts` | form state, request building and client-side checks |
| `web/src/components/SubnetSettingsForm.tsx` | the form |
| `web/src/pages/SubnetsPage.tsx` | a "DHCP settings" button on rows with a Kea subnet |
| `dev/kea/kea-dhcp4.conf` | load `libdhcp_subnet_cmds.so` |
| `README.md`, `CLAUDE.md` | hook prerequisite, feature description, code notes |

There are no database changes: Kea stays the source of truth.

## UI

"DHCP settings" opens a modal, full screen on phones:

- **Pools:** rows with start and end, a remove button, and "Add pool".
- **Gateway, DNS servers, domain name:** a switch between inherited, showing the
  value, and custom, with an input. Lists are comma-separated.
- **Lease time:** a number with a minutes, hours or days unit, the server default
  next to it, and "Use server default". Values that are not whole minutes are
  shown in seconds.

Saving uses `withConfirm`. Errors stay in the form, so input is not lost. After a
conflict, the user can reload the current settings. Without the hook, the form is
read-only and shows the line to add to `hooks-libraries`.

## Testing

- **Go, inventory:** each validation error and warning, conflict, missing hook,
  no-op, preserved unknown fields and pool options, reservations never sent,
  shared networks, lease limits, defaults, rollback after a failed `config-write`,
  an unanswered update, and change-log entries.
- **Go, client and API:** the command sent, and status codes.
- **Web:** request building, inherited and custom switching, confirmation,
  read-only mode and conflict handling.
- **End to end:** on the dev Kea, resize a pool and change each setting through
  the UI, then check `kea-dhcp4.conf` and that reservations are still there.

## Rollout

Before using this on the real server, add this to `hooks-libraries` in
`kea-dhcp4.conf`, using the path found there, and restart Kea once:

```json
{ "library": "/usr/lib/x86_64-linux-gnu/kea/hooks/libdhcp_subnet_cmds.so" }
```

Without it, the rest of the app works as before.
