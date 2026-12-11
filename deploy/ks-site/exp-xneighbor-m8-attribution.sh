#!/usr/bin/env bash
# M8 per-phase resource attribution validation runner (M7 pinning + M8 PMU/cgroup/PSI sampler).
# Usage:
#   SB_BIN=/tmp/sb-m8 bash deploy/ks-site/exp-xneighbor-m8-attribution.sh            # default 3 cells
#   SB_BIN=/tmp/sb-m8 TASKS=1 bash deploy/ks-site/exp-xneighbor-m8-attribution.sh cpu 0 1   # smoke
set -u
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$REPO_ROOT/sandbox-bench"
BIN="${SB_BIN:-/tmp/sb-m8}"
WORK="${M8_WORK_DIR:-/tmp/m8-attr}"
TASKS="${TASKS:-2}"
mkdir -p "$WORK"
CID="$(docker inspect -f '{{.Id}}' ks-site)"
CG="/sys/fs/cgroup/system.slice/docker-${CID}.scope"
PIN_WATCHER="$REPO_ROOT/deploy/ks-site/m7_pin_watcher.py"
ATTR_SAMPLER="$REPO_ROOT/deploy/ks-site/m8_resource_sampler.py"
BASE_YAML="$REPO_ROOT/deploy/ks-site/exp-xneighbor-m6-formal.yaml"

export WORK BASE_YAML
SB_DIR="$REPO_ROOT/sandbox-bench"
export SB_DIR

run_cell() { # prof count run_idx
  local prof=$1 cnt=$2 r=$3
  local id="m8attr_${prof}_n${cnt}_r${r}"
  local tmo=900
  [ "$prof" = "cpu" ] && [ "$cnt" -eq 0 ] && tmo=600

  sleep 45
  python3 - "$prof" "$cnt" "$id" "$tmo" "$TASKS" <<'EOF'
import os, sys, yaml
prof, cnt, eid, tmo, tasks = sys.argv[1], int(sys.argv[2]), sys.argv[3], int(sys.argv[4]), int(sys.argv[5])
y = yaml.safe_load(open(os.environ["BASE_YAML"]))
y['experiment_id'] = 'exp_xneighbor_' + eid
y['matrix'] = dict(y['matrix'], neighbor_counts=[cnt], neighbor_profiles=[prof], vcpu_counts=[2], pressure_levels=['L2'], numa_modes=['platform_default'])
y['execution'] = dict(y['execution'], independent_runs=1, tasks_per_cell=tasks, warmup_tasks=1, randomize_cell_order=False, timeout_seconds=tmo)
y.pop('warmup_runs', None)
yaml.safe_dump(y, open(f"{os.environ['WORK']}/{eid}.yaml", 'w'), sort_keys=False)
EOF
  rm -rf "/tmp/m5-state-$id" "runs/exp-xneighbor-$id"
  local tb ta
  tb=$(awk '/nr_throttled/{print $2}' "$CG/cpu.stat")
  python3 "$PIN_WATCHER" --state-dir "/tmp/m5-state-$id" --log "$WORK/$id.pin.log" &
  local wpid=$!
  python3 "$ATTR_SAMPLER" --state-dir "/tmp/m5-state-$id" --output "$WORK/$id.samples.jsonl" --log "$WORK/$id.sampler.log" &
  local spid=$!
  echo "[$(date +%T)] START $id (tasks=$TASKS tmo=$tmo)"
  "$BIN" run --experiment "$WORK/$id.yaml" --types EXP-XNEIGHBOR --state "/tmp/m5-state-$id" --run-dir "runs/exp-xneighbor-$id" > "$WORK/$id.log" 2>&1
  local rc=$?
  kill -TERM $spid 2>/dev/null || true
  wait $spid 2>/dev/null || true
  kill $wpid 2>/dev/null || true
  wait $wpid 2>/dev/null || true
  ta=$(awk '/nr_throttled/{print $2}' "$CG/cpu.stat")
  if [ -d "runs/exp-xneighbor-$id" ]; then
    cp "$WORK/$id.pin.log" "runs/exp-xneighbor-$id/m7_pinning.log" 2>/dev/null || true
    cp "$WORK/$id.samples.jsonl" "runs/exp-xneighbor-$id/m8_samples.jsonl" 2>/dev/null || true
    cp "$WORK/$id.sampler.log" "runs/exp-xneighbor-$id/m8_sampler.log" 2>/dev/null || true
    echo "{\"nr_throttled_delta\": $((ta - tb))}" > "runs/exp-xneighbor-$id/m7_throttle.json"
  fi
  python3 - "$id" <<'EOF'
import json, os, sys
d = os.path.join(os.environ['SB_DIR'], 'runs', f'exp-xneighbor-{sys.argv[1]}')
try:
    for l in open(f'{d}/task_results.jsonl'):
        r = json.loads(l)
        print('  ', r['task_id'], 'valid=', r['valid'], 'warmup=', r.get('warmup_run'), 'tel=', round(r['tel_ms']/1000,2), 'slo=', r.get('slo_pass'), 'err=', r.get('error_class'))
    print('   throttle:', open(f'{d}/m7_throttle.json').read().strip())
    print('   samples:', sum(1 for _ in open(f'{d}/m8_samples.jsonl')))
except Exception as e:
    print('  parse_err', e)
EOF
  echo "[$(date +%T)] END $id rc=$rc"
}

if [ "$#" -ge 3 ]; then
  run_cell "$1" "$2" "$3"
else
  run_cell cpu 0 1
  run_cell cpu 2 1
  run_cell fsync 5 1
fi
echo "M8_ATTR_DONE"
