#!/usr/bin/env bash
# Adds a few test leases to the dev Kea (leases are in memory only, so run after every start).
set -euo pipefail
URL=${KEA_URL:-http://127.0.0.1:18000/}
k() { curl -fsS -u ipam:devpass -H 'Content-Type: application/json' "$URL" -d "$1"; echo; }
for _ in $(seq 1 30); do k '{"command":"version-get"}' >/dev/null 2>&1 && break; sleep 1; done
k '{"command":"lease4-add","arguments":{"ip-address":"10.89.0.150","hw-address":"aa:bb:cc:00:01:50","hostname":"laptop"}}'
k '{"command":"lease4-add","arguments":{"ip-address":"10.89.0.151","hw-address":"aa:bb:cc:00:01:51","hostname":"Living Room TV"}}'
k '{"command":"lease4-add","arguments":{"ip-address":"10.89.0.152","hw-address":"aa:bb:cc:00:01:52"}}'
