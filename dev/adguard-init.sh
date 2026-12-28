#!/usr/bin/env bash
# First-time setup of the dev AdGuard Home container (admin / devpassword). Safe to run again.
set -euo pipefail
URL=${ADGUARD_URL:-http://127.0.0.1:13000}
for _ in $(seq 1 30); do curl -s -o /dev/null "$URL/" && break; sleep 1; done
# Before setup AdGuard answers 302 (redirect to install.html), which curl -f treats as success, so require 200.
if [ "$(curl -s -o /dev/null -w '%{http_code}' -u admin:devpassword "$URL/control/status")" = 200 ]; then
  echo "AdGuard already set up"; exit 0
fi
curl -fsS -H 'Content-Type: application/json' "$URL/control/install/configure" \
  -d '{"web":{"ip":"0.0.0.0","port":3000},"dns":{"ip":"0.0.0.0","port":53},"username":"admin","password":"devpassword"}'
echo "AdGuard set up"
