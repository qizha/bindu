#!/usr/bin/env python3
"""M7 SMT-aware CPU pinning watcher for Kuasar Cloud Hypervisor sandboxes.

Runs on the host (user qi, docker group). Reads sandbox-bench state intents.json
to identify the exact victim and neighbor sandbox_ids, then confines:
  - victim CH: physical cores 0,1 (logical 0,1 + idle SMT siblings 4,5); vcpu0->0, vcpu1->1
  - neighbor CHs + all ks-site host daemons: physical cores 2,3 (logical 2,3 + SMT siblings 6,7)
    neighbor i vCPUs round-robin pools: even i -> [2,3], odd i -> [6,7]
"""
import argparse
import glob
import json
import os
import subprocess
import time

CONTAINER = "ks-site"


def log_line(logf, msg):
    line = f"[{time.strftime('%H:%M:%S')}] {msg}"
    with open(logf, "a") as f:
        f.write(line + "\n")


def build_script(victims, neighbors):
    # neighbors: list of sandbox_id in deterministic neighbor-00..k order
    lines = ["set +e"]
    # 1. Confine non-CH host processes (conductor, proxy, sandbox-ctl, systemd-journal, etc.)
    lines.append(
        "for p in $(ps -eo pid=,comm= | awk '$2 != \"cloud-hyperviso\" && $1 != 1 && $1 != " + "$$" + " {print $1}'); do "
        "taskset -pc 2-3,6-7 $p >/dev/null 2>&1; done"
    )
    # 2. Pin CH processes by sandbox_id
    all_vms = [(sid, "victim", "0-1,4-5", ["0", "1"]) for sid in victims]
    for i, sid in enumerate(neighbors):
        pool = ["2", "3"] if i % 2 == 0 else ["6", "7"]
        all_vms.append((sid, f"neighbor-{i:02d}", "2-3,6-7", pool))
    for sid, role, mask, vcpus in all_vms:
        # Find CH pid inside container matching /run/sandbox/sandboxes/<sid>/ch.sock
        lines.append(f'pid=$(pgrep -x cloud-hyperviso | while read p; do tr "\\0" " " < /proc/$p/cmdline 2>/dev/null | grep -q "sandboxes/{sid}/" && echo $p; done | head -1)')
        lines.append('if [ -n "$pid" ]; then')
        lines.append(f'  for t in /proc/$pid/task/*; do taskset -pc {mask} $(basename $t) >/dev/null 2>&1; done')
        for vidx, cpu in enumerate(vcpus):
            lines.append(f'  for t in /proc/$pid/task/*; do [ "$(cat $t/comm 2>/dev/null)" = "vcpu{vidx}" ] && taskset -pc {cpu} $(basename $t) >/dev/null 2>&1; done')
        # Print compact verification string: role:sid:pid:vcpu0_mask,vcpu1_mask
        lines.append(f'  m0=$(awk "/Cpus_allowed_list/{{print \\$2}}" /proc/$pid/task/*/status 2>/dev/null | head -1)')
        lines.append('  vm=$(for t in /proc/$pid/task/*; do c=$(cat $t/comm 2>/dev/null); case "$c" in vcpu*) printf "%s=%s," "$c" "$(awk \'/Cpus_allowed_list/{print $2}\' $t/status)";; esac; done)')
        lines.append(f'  echo "PIN_STATE {role} {sid} $pid $vm"')
        lines.append('fi')
    return "\n".join(lines)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--state-dir", required=True)
    ap.add_argument("--log", required=True)
    ap.add_argument("--interval", type=float, default=0.8)
    args = ap.parse_args()

    seen = set()
    while True:
        intents_path = os.path.join(args.state_dir, "intents.json")
        victims, neighbors = [], []
        if os.path.exists(intents_path):
            try:
                d = json.load(open(intents_path))
                idem = d.get("idempotency", {})
                victims = [sid for k, sid in idem.items() if k.endswith("/victim")]
                neighbors = [sid for _, sid in sorted((k, sid) for k, sid in idem.items() if "/neighbor-" in k)]
            except Exception:
                pass
        if victims or neighbors:
            script = build_script(victims, neighbors)
            try:
                out = subprocess.check_output(
                    ["docker", "exec", "-i", CONTAINER, "sh"],
                    input=script.encode(), stderr=subprocess.DEVNULL, timeout=5,
                ).decode()
                states = [l for l in out.splitlines() if l.startswith("PIN_STATE ")]
                sig = "|".join(states)
                if sig and sig != seen:
                    log_line(args.log, sig)
                    seen = sig
            except Exception as e:
                log_line(args.log, f"exec_err {e}")
        time.sleep(args.interval)


if __name__ == "__main__":
    main()
