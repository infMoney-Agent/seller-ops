#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
export SCREENING_QA_DIR="${SCREENING_QA_DIR:-/tmp/screening-go-qa}"
mkdir -p "$SCREENING_QA_DIR"
fixture_dir=$(mktemp -d /tmp/screening-browser-fixtures.XXXXXX)
api_pid= ecom_pid= web_pid=
cleanup() {
  local status=$?
  trap - EXIT
  for pid in "$web_pid" "$api_pid" "$ecom_pid"; do
    if [[ -n "$pid" ]]; then kill "$pid" 2>/dev/null || true; fi
  done
  for pid in "$web_pid" "$api_pid" "$ecom_pid"; do
    if [[ -n "$pid" ]]; then
      if wait "$pid" 2>/dev/null; then
        :
      elif [[ "$pid" == "$api_pid" && "$status" -eq 0 ]]; then
        status=1
      fi
    fi
  done
  if [[ "$status" -ne 0 ]]; then
    tail -n 80 "$SCREENING_QA_DIR"/*.log 2>/dev/null || true
  fi
  rm -f "$fixture_dir/screening" "$fixture_dir/ecom"
  rmdir "$fixture_dir"
  exit "$status"
}
trap cleanup EXIT
(cd apps/backend && go test ./internal/screening -c -o "$fixture_dir/screening")
(cd apps/backend && go test ./internal/ecom -c -o "$fixture_dir/ecom")
# A deleted or renamed fixture must fail here, rather than silently run no tests.
"$fixture_dir/screening" -test.list '^TestBrowserFixture$' | grep -qx TestBrowserFixture
"$fixture_dir/ecom" -test.list '^TestEcomBrowserFixture$' | grep -qx TestEcomBrowserFixture
"$fixture_dir/screening" -test.run '^TestBrowserFixture$' -test.timeout 10m > "$SCREENING_QA_DIR/screening-api.log" 2>&1 &
api_pid=$!
"$fixture_dir/ecom" -test.run '^TestEcomBrowserFixture$' -test.timeout 10m > "$SCREENING_QA_DIR/ecom-api.log" 2>&1 &
ecom_pid=$!
(cd apps/web && exec node node_modules/next/dist/bin/next start --hostname 127.0.0.1 --port 19443) > "$SCREENING_QA_DIR/web.log" 2>&1 &
web_pid=$!
ready=false
for attempt in {1..60}; do
  for pid in "$api_pid" "$ecom_pid" "$web_pid"; do
    if ! kill -0 "$pid" 2>/dev/null; then echo "Browser test fixture exited before readiness" >&2; exit 1; fi
  done
  if curl -fsS --max-time 2 http://127.0.0.1:19580/healthz -o /dev/null 2>/dev/null &&
     curl -fsS --max-time 2 http://127.0.0.1:19581/health -o /dev/null 2>/dev/null &&
     curl -fsS --max-time 10 http://127.0.0.1:19443/dashboard/ecom/screening -o /dev/null 2>/dev/null; then
    ready=true
    break
  fi
  sleep 1
done
if [[ "$ready" != true ]]; then echo "Browser test fixtures did not become ready" >&2; exit 1; fi
(cd apps/backend && go test ./internal/ecom -count=1 -run '^TestBrowserScreening$' -v)
