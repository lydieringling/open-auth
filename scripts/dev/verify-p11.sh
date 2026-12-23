#!/usr/bin/env bash
# Build one snapshot, then exercise the complete platform gate against throwaway stores.
set -euo pipefail
# Prerequisites: Linux, Docker Compose, Git history including 6cab24e,
# Go, Node 24 with npm, Playwright Chromium, Python openapi-spec-validator.
# This gate excludes legacy release drills and external Worklane tests.
cd "$(dirname "$0")/../.."
run=$(mktemp -d "${TMPDIR:-/tmp}/open-auth-g1.XXXXXXXX")
run=$(realpath "$run")
echo "Evidence: $run"
mkdir -p "$run"/{base,candidate,browser,logs}
git rev-parse HEAD >"$run/head"
git archive 6cab24e | tar -xC "$run/base"
# Include new regression tests in an uncommitted candidate. Keep local settings out.
git ls-files -z --cached --others --exclude-standard -- backend schemas web/frontend config.toml compose.dev.yaml scripts/dev ':(exclude)web/frontend/tsconfig.tsbuildinfo' |
  tar --null -T - -cf - | tar -xC "$run/candidate"
cd "$run/candidate"
find backend schemas web/frontend scripts/dev config.toml compose.dev.yaml -type f -print0 |
  sort -z | xargs -0 sha256sum >"$run/sources.sha256"
step() {
  local name=$1
  shift
  echo "Running $name"
  "$@" >"$run/logs/$name.log" 2>&1 || { tail -n 60 "$run/logs/$name.log"; return 1; }
}
build() {
  local path=$1
  go -C "$path/backend" build -o "$path/open-auth" ./cmd/open-auth || return
  (cd "$path/web/frontend" && npm ci --prefer-offline --no-audit --no-fund && npm run build) || return
  cp -R "$path/web/frontend/dist" "$path/dist"
}
step spec python3 -m openapi_spec_validator backend/internal/gateway/.docs/api/openapi.yaml
step translations node scripts/dev/check-translations.mjs
step vet go -C backend vet ./...
step baseline-build build "$run/base"
step candidate-build build "$run/candidate"
find open-auth dist -type f -print0 | sort -z | xargs -0 sha256sum >"$run/build.sha256"
export P11_BASELINE16_RELEASE="$run/base" P11_CANDIDATE_RELEASE="$run/candidate" P08_CANDIDATE_RELEASE="$run/candidate"
export OPEN_AUTH_P04_BROWSER=1 OPEN_AUTH_P09_BROWSER=1 OPEN_AUTH_P04_EVIDENCE="$run/browser"
export OPEN_AUTH_P04_CHROMIUM="${OPEN_AUTH_P04_CHROMIUM:-$(cd web/frontend && node -p "require('playwright').chromium.executablePath()")}"
test -x "$OPEN_AUTH_P04_CHROMIUM" || { echo 'Install Playwright Chromium or set OPEN_AUTH_P04_CHROMIUM.'; exit 1; }
unset P06_BASELINE8_RELEASE P06_V2_RELEASE P06_BASELINE10_RELEASE P07_BASELINE10_RELEASE P08_BASELINE11_RELEASE WORKLANE_SYNC_BIN
unset OPEN_AUTH_P09_DIST OPEN_AUTH_P09_RUNNER OPEN_AUTH_P09_BASELINE OPEN_AUTH_P09_MIXED OPEN_AUTH_P09_BUDGET
unset OPEN_AUTH_DEV_MYSQL_ROOT_PASSWORD OPEN_AUTH_DEV_MONGO_ROOT_PASSWORD
export OPEN_AUTH_TEST_COMPOSE_PROJECT="oa-g1-${run##*.}"
OPEN_AUTH_TEST_COMPOSE_PROJECT=${OPEN_AUTH_TEST_COMPOSE_PROJECT,,}
export OPEN_AUTH_MYSQL_PORT=0 OPEN_AUTH_MONGO_PORT=0 OPEN_AUTH_SMTP_PORT=0 OPEN_AUTH_MAIL_UI_PORT=0
chmod 644 schemas/mongo/001_avatar.js
compose=(docker compose -p "$OPEN_AUTH_TEST_COMPOSE_PROJECT" -f compose.dev.yaml)
trap '"${compose[@]}" down -v >"$run/logs/down.log" 2>&1 || { echo "Cleanup failed. See $run/logs/down.log"; exit 1; }' EXIT
step up "${compose[@]}" up -d --wait
endpoint() {
  local address
  address=$("${compose[@]}" port "$1" "$2") || return
  [[ $address =~ ^127\.0\.0\.1:[1-9][0-9]*$ ]] || return 1
  echo "$address"
}
mysql=$(endpoint mysql 3306)
mongo=$(endpoint mongo 27017)
OPEN_AUTH_SMTP_ENDPOINT=$(endpoint mailpit 1025)
mail=$(endpoint mailpit 8025)
export OPEN_AUTH_SMTP_ENDPOINT P08_MAILPIT_URL="http://$mail"
export OPEN_AUTH_INTEGRATION_MYSQL_DSN="root:open-auth-dev-only@tcp($mysql)/open_auth?parseTime=true&loc=UTC"
export OPEN_AUTH_MONGO_URI="mongodb://openauth:open-auth-dev-only@$mongo/?authSource=admin"
step budget env OPEN_AUTH_P09_BASELINE=1 OPEN_AUTH_P09_DIST="$run/base/dist" go -C "$run/base/backend" test -count=1 -v -timeout=20m ./internal/gateway/acceptance -run '^TestP09Browser$'
export OPEN_AUTH_P09_BUDGET="$run/browser/p09-baseline.json"
test -s "$OPEN_AUTH_P09_BUDGET"
step all go -C backend test -tags=p11_migrations -count=1 -timeout=60m -v ./...
step race go -C backend test -v -race -count=1 ./appstreams ./internal/authenticator/...
step p11-race go -C backend test -race -count=1 -timeout=40m -v ./internal/gateway/acceptance -run '^TestP11'
# A successful go test exit alone can hide an unset integration prerequisite.
python3 - "$run/logs" <<'PY'
from pathlib import Path
import re, sys
logs = Path(sys.argv[1])
def cases(group, result):
    return set(re.findall(r'^\s*--- '+result+r': (\S+)', (logs/(group+'.log')).read_text(), re.M))
allowed = {'TestP06CutoverPreflight', 'TestP06Baseline10Rollback', 'TestP07Baseline10UpgradeRollback',
           'TestP08Baseline11UpgradeRollback', 'TestP10WorklaneMemberSync', 'TestP10WorklaneMemberQuota',
           'TestP06UpgradeFromBaseline8/isolated_backup_and_original_build_rollback',
           'TestP06UpgradeFromBaseline8/baseline_10_inventory_flags_the_imported_registration'}
required = {'TestP04Console', 'TestP07Browser', 'TestP08Browser', 'TestP09Browser', 'TestP08FormalMail',
            'TestP11Baseline16Cutover', 'TestP11ContractAndFiles/paired_restore', 'TestP11StaffConflict',
            'TestP11ContractWarningScope', 'TestP11FileDenialAudit', 'TestP11SharingWriteDenialAudit',
            'TestP11StreamFieldValidation', 'TestP11SharingExpiry/scope_first', 'TestP11SharingExpiry/worker_first',
            'TestG1PersonnelMigration', 'TestG1ReviewUpgrade', 'TestG1BusinessUpgrade'}
passed, skipped = cases('all', 'PASS'), cases('all', 'SKIP')
print('Skipped', sorted(skipped))
unexpected = (skipped - allowed) | cases('p11-race', 'SKIP') | cases('race', 'SKIP')
missing = (required - passed) | ({x for x in passed if x.startswith('TestP11')} - cases('p11-race', 'PASS'))
if unexpected or missing:
    sys.exit(f'Unexpected skips {unexpected}, missing coverage {missing}')
PY
sha256sum --check --quiet "$run/sources.sha256" "$run/build.sha256"
echo 'P11 G1 automated checks passed'
