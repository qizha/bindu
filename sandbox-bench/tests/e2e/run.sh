#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../.."

if [[ "${1:-}" != "density-fake" ]]; then
  : "${SANDBOX_BENCH_E2E_EXPERIMENT:?set to deployment-specific experiment YAML}"
fi
mkdir -p build runs

CGO_ENABLED=0 go build -trimpath -o build/sandbox-bench-agent ./cmd/sandbox-bench

bridge_pid=""
if [[ -n "${SANDBOX_BENCH_BRIDGE_CONFIG:-}" ]]; then
  : "${SANDBOX_BENCH_BRIDGE_SOCKET:?set to the experiment e2b.bridge_uds path}"
  socket="$SANDBOX_BENCH_BRIDGE_SOCKET"
  mkdir -p "$(dirname "$socket")"
  PYTHONPATH="$PWD/bridge/kuasar_e2b/src" \
    bridge/kuasar_e2b/.venv/bin/python -m kuasar_e2b \
    --socket "$socket" --config "$SANDBOX_BENCH_BRIDGE_CONFIG" &
  bridge_pid=$!
  trap '[[ -z "$bridge_pid" ]] || kill "$bridge_pid" 2>/dev/null || true' EXIT
  for _ in {1..50}; do
    [[ -S "$socket" ]] && break
    sleep 0.1
  done
  [[ -S "$socket" ]] || { echo "bridge did not create $socket" >&2; exit 1; }
fi

case="${1:-all}"
case "$case" in
  m0) test_regex='TestE2EM0AndKuasar' ;;
  core) test_regex='TestE2EM1Core' ;;
  neighbor) test_regex='TestE2EM1Neighbor' ;;
  density) test_regex='TestE2EM2Density$' ;;
  density-fake) test_regex='TestE2EM2DensityFakeSmoke' ;;
  all) test_regex='TestE2E' ;;
  *) echo "usage: $0 [m0|core|neighbor|density|density-fake|all]" >&2; exit 2 ;;
esac

go test -tags=e2e -count=1 -v ./tests/e2e -run "$test_regex"
echo "artifacts: $PWD/runs/<run_id>/{manifest.json,task_results.jsonl,metric_samples.jsonl,report/}"
