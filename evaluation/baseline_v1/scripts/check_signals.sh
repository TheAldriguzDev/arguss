#!/bin/sh
# Static, read-only check that only the two V1 detection signals are active
# and records the exact detection engine under test (hashes, constants).
# Usage (from the repository root): sh evaluation/baseline_v1/scripts/check_signals.sh
set -eu
cd "$(git rev-parse --show-toplevel)"

echo "=== Code state ==="
echo "branch: $(git rev-parse --abbrev-ref HEAD)  commit: $(git rev-parse --short HEAD)"
echo "uncommitted changes under be/src/detection and the redeem handler:"
git status --short be/src/detection be/src/server/handler/service/redeem.go

echo
echo "=== Detection engine files (sha256) ==="
shasum -a 256 be/src/detection/*.go be/src/server/handler/service/redeem.go

echo
echo "=== Signals defined by the engine (expected: device_cookie_id, local_storage_id) ==="
grep -nE 'Signal[A-Za-z]+ +Signal *=' be/src/detection/*.go

echo
echo "=== Identifiers compared by FindLinkedAccounts (expected: DeviceCookieID, LocalStorageID) ==="
grep -nE 'sameID\(' be/src/detection/correlation.go | grep -v '^.*func '

echo
echo "=== Scoring constants ==="
grep -nE '(SingleSignalScore|BothSignalsScore|ReviewThreshold) *=' be/src/detection/scoring.go

echo
echo "=== Observation model columns used as signals ==="
grep -nE 'DeviceCookieID|LocalStorageID' be/src/database/models/observation.go

echo
echo "=== Frontend signal modules imported (expected: only signals/storage.js) ==="
grep -rnE 'from +"[^"]*signals/' fe/src || true
echo "stub modules (size in bytes, content):"
for f in fe/src/js/signals/collector.js fe/src/js/signals/fingerprint.js; do
  printf '%s  %s bytes  ' "$f" "$(wc -c < "$f" | tr -d ' ')"; tr '\n' ' ' < "$f"; echo
done

echo
echo "=== Other fingerprinting / network signals referenced in source (expected: none) ==="
grep -rniE 'fingerprintjs|getContext\(.(webgl|2d)|navigator\.(userAgent|plugins|hardwareConcurrency)|x-forwarded-for|c\.IP\(\)' \
  be/src fe/src --include='*.go' --include='*.js' | grep -v '_test.go' | grep -vE ':[0-9]+:[[:space:]]*//' || echo "none (comment lines excluded)"

echo
echo "=== Backend environment (key only; detection details are exposed only in development) ==="
grep -E '^APP_ENV=' be/.env || echo "APP_ENV unset (defaults to development)"
