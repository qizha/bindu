#!/usr/bin/env bash
set -u
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$REPO_ROOT/sandbox-bench"
BIN="${SB_BIN:-sandbox-bench}"
WORK="${M7B_WORK_DIR:-/tmp/m7b-probe}"
mkdir -p "$WORK"
export WORK SB_DIR="$REPO_ROOT/sandbox-bench" BASE_YAML="$REPO_ROOT/deploy/ks-site/exp-xneighbor-m6-formal.yaml"
CID=$(docker inspect -f '{{.Id}}' ks-site)
CG=/sys/fs/cgroup/system.slice/docker-${CID}.scope

restore_quota() {
  docker update --cpus 6 ks-site >/dev/null 2>&1 || true
}
trap restore_quota EXIT

run_cell() { # prof count run_idx tag
  local prof=$1 cnt=$2 r=$3 tag=${4:-}
  local id="m7b_${prof}_n${cnt}${tag}_r${r}"
  local tmo=900
  sleep 45
  python3 - "$prof" "$cnt" "$id" "$tmo" <<'EOF'
import os, sys, yaml
prof, cnt, eid, tmo = sys.argv[1], int(sys.argv[2]), sys.argv[3], int(sys.argv[4])
y = yaml.safe_load(open(os.environ['BASE_YAML']))
y['experiment_id'] = 'exp_xneighbor_' + eid
y['matrix'] = dict(y['matrix'], neighbor_counts=[cnt], neighbor_profiles=[prof], vcpu_counts=[2], pressure_levels=['L2'], numa_modes=['platform_default'])
y['execution'] = dict(y['execution'], independent_runs=1, tasks_per_cell=2, warmup_tasks=1, randomize_cell_order=False, timeout_seconds=tmo)
y.pop('warmup_runs', None)
yaml.safe_dump(y, open(f"{os.environ['WORK']}/{eid}.yaml", 'w'), sort_keys=False)
EOF
  rm -rf "/tmp/m5-state-$id" "runs/exp-xneighbor-$id"
  local tb ta
  tb=$(awk '/nr_throttled/{print $2}' $CG/cpu.stat)
  python3 "$REPO_ROOT/deploy/ks-site/m7_pin_watcher.py" --state-dir "/tmp/m5-state-$id" --log "$WORK/$id.pin.log" &
  local wpid=$!
  echo "[$(date +%T)] START $id (cpus=$(cat $CG/cpu.max | awk '{print $1/$2}'))"
  "$BIN" run --experiment "$WORK/$id.yaml" --types EXP-XNEIGHBOR --state "/tmp/m5-state-$id" --run-dir "runs/exp-xneighbor-$id" > "$WORK/$id.log" 2>&1
  local rc=$?
  kill $wpid 2>/dev/null || true
  wait $wpid 2>/dev/null || true
  ta=$(awk '/nr_throttled/{print $2}' $CG/cpu.stat)
  if [ -d "runs/exp-xneighbor-$id" ]; then
    cp "$WORK/$id.pin.log" "runs/exp-xneighbor-$id/m7_pinning.log" 2>/dev/null || true
    echo "{\"nr_throttled_delta\": $((ta - tb)), \"cpu_max\": \"$(cat $CG/cpu.max)\"}" > "runs/exp-xneighbor-$id/m7_throttle.json"
  fi
  python3 - "$id" <<'EOF'
import json, os, sys
d = os.path.join(os.environ['SB_DIR'], 'runs', f'exp-xneighbor-{sys.argv[1]}')
try:
    for l in open(f'{d}/task_results.jsonl'):
        r = json.loads(l)
        print('  ', r['task_id'], 'valid=', r['valid'], 'tel=', round(r['tel_ms']/1000,2), 'slo=', r.get('slo_pass'), 'err=', r.get('error_class'))
    print('   throttle:', open(f'{d}/m7_throttle.json').read().strip())
except Exception as e:
    print('  parse_err', e)
EOF
  echo "[$(date +%T)] END $id rc=$rc"
}

run_cell cpu 3 1
run_cell cpu 4 1
run_cell cpu 5 1
docker update --cpus 8 ks-site >/dev/null
echo "[$(date +%T)] Raised ks-site cpus to $(cat $CG/cpu.max)"
run_cell cpu 5 1 _q8
restore_quota
echo "[$(date +%T)] Restored ks-site cpus to $(cat $CG/cpu.max)"
echo "M7B_PROBE_ALL_DONE"
