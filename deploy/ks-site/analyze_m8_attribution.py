#!/usr/bin/env python3
"""Align M8 host/PMU samples with WL-MIX phase windows and decompose resource time."""
import argparse
import datetime as dt
import glob
import json
import os
import statistics

PHASES = ["cpu_serial", "memory", "metadata_io", "data_io", "persistence"]
CLK_TCK = os.sysconf("SC_CLK_TCK")


def parse_ts(s):
    return dt.datetime.fromisoformat(s.replace("Z", "+00:00")).timestamp()


def load_run(run_dir):
    tasks = []
    for line in open(os.path.join(run_dir, "task_results.jsonl")):
        r = json.loads(line)
        if r.get("valid") and not r.get("warmup_run"):
            tasks.append(r)
    tasks.sort(key=lambda r: r["submit_time"])

    phase_samples = []
    fsync_by_end = []
    mem_bw_by_end = []
    for line in open(os.path.join(run_dir, "metric_samples.jsonl")):
        m = json.loads(line)
        name = m.get("metric_name")
        if name == "workload.phase_duration_ms":
            phase_samples.append((parse_ts(m["timestamp"]), m["labels"]["phase"], m["value"] / 1000.0))
        elif name == "workload.fsync_latency_ms":
            fsync_by_end.append((parse_ts(m["timestamp"]), m["value"] / 1000.0))
        elif name == "workload.memory_bandwidth_bytes_per_second":
            mem_bw_by_end.append((parse_ts(m["timestamp"]), m["value"]))
    phase_samples.sort()

    samples = []
    for line in open(os.path.join(run_dir, "m8_samples.jsonl")):
        r = json.loads(line)
        if r.get("ok"):
            samples.append(r)
    samples.sort(key=lambda r: r["ts"])

    # Build per-task phase windows (consume sequentially: back-to-back tasks can be <0.1s apart)
    task_windows = []
    ph_idx = 0
    for t in tasks:
        sub, avail = parse_ts(t["submit_time"]), parse_ts(t["available_time"])
        ph = []
        while ph_idx < len(phase_samples) and phase_samples[ph_idx][0] < sub - 0.05:
            ph_idx += 1
        while ph_idx < len(phase_samples) and phase_samples[ph_idx][0] <= avail + 0.05:
            ph.append(phase_samples[ph_idx])
            ph_idx += 1
        if len(ph) != len(PHASES):
            continue
        windows = []
        cur = sub
        for ts, name, dur in ph:
            windows.append({"phase": name, "start": cur, "end": ts, "wall_s": ts - cur})
            cur = ts
        fs = [v for ts, v in fsync_by_end if sub - 0.05 <= ts <= avail + 0.05]
        bw = [v for ts, v in mem_bw_by_end if sub - 0.05 <= ts <= avail + 0.05]
        task_windows.append({
            "task_id": t["task_id"],
            "tel_s": t["tel_ms"] / 1000.0,
            "slo_pass": t.get("slo_pass"),
            "windows": windows,
            "fdatasync_s": fs[-1] if fs else 0.0,
            "mem_bw_mbps": (bw[-1] / 1e6) if bw else None,
        })

    def empty_acc():
        return {
            "wall_s": 0.0, "cpu_exec_s": 0.0, "utime_s": 0.0, "stime_s": 0.0,
            "cycles": 0.0, "instr": 0.0, "stall_total": 0.0, "stall_mem": 0.0,
            "throttled_s": 0.0, "nr_throttled": 0,
            "io_rbytes": 0, "io_wbytes": 0, "io_rios": 0, "io_wios": 0, "io_dios": 0,
            "host_psi_cpu_some_s": 0.0, "host_psi_io_some_s": 0.0, "host_psi_io_full_s": 0.0,
            "d_state_samples": 0.0, "n_samples": 0.0,
            "active_wall_s": 0.0, "mem_stall_wall_s": 0.0,
        }

    def integrate(start, end):
        acc = empty_acc()
        acc["wall_s"] = max(0.0, end - start)
        for prev, cur in zip(samples, samples[1:]):
            a, b = prev["ts"], cur["ts"]
            if b <= a:
                continue
            ov = max(0.0, min(b, end) - max(a, start))
            if ov <= 0:
                continue
            w = ov / (b - a)
            acc["n_samples"] += w
            d_ut = d_st = d_cy = d_in = d_stot = d_smem = 0.0
            for vc in ("vcpu0", "vcpu1"):
                p0, p1 = prev.get("vcpus", {}).get(vc), cur.get("vcpus", {}).get(vc)
                if not p0 or not p1:
                    continue
                u = max(0, p1["utime"] - p0["utime"])
                s = max(0, p1["stime"] - p0["stime"])
                d_ut += u / CLK_TCK
                d_st += s / CLK_TCK
                m0, m1 = p0.get("pmu", {}), p1.get("pmu", {})
                d_cy += max(0.0, m1.get("cycles", 0) - m0.get("cycles", 0))
                d_in += max(0.0, m1.get("instr", 0) - m0.get("instr", 0))
                d_stot += max(0.0, m1.get("stall_total", 0) - m0.get("stall_total", 0))
                d_smem += max(0.0, m1.get("stall_mem", 0) - m0.get("stall_mem", 0))
            acc["utime_s"] += d_ut * w
            acc["stime_s"] += d_st * w
            acc["cpu_exec_s"] += (d_ut + d_st) * w
            acc["cycles"] += d_cy * w
            acc["instr"] += d_in * w
            acc["stall_total"] += d_stot * w
            acc["stall_mem"] += d_smem * w
            active_frac = min(1.0, (d_ut + d_st) / (b - a))
            acc["active_wall_s"] += (b - a) * w * active_frac
            if d_cy > 0:
                acc["mem_stall_wall_s"] += (b - a) * w * active_frac * (d_smem / d_cy)

            c0, c1 = prev.get("cgroup", {}), cur.get("cgroup", {})
            acc["throttled_s"] += max(0, c1.get("throttled_usec", 0) - c0.get("throttled_usec", 0)) / 1e6 * w
            acc["nr_throttled"] += max(0, c1.get("nr_throttled", 0) - c0.get("nr_throttled", 0)) * w
            i0, i1 = c0.get("io", {}), c1.get("io", {})
            for k in ("rbytes", "wbytes", "rios", "wios", "dios"):
                acc["io_" + k] += max(0, i1.get(k, 0) - i0.get(k, 0)) * w
            h0, h1 = prev.get("host_psi", {}), cur.get("host_psi", {})
            for k, sk in (("cpu_some", "host_psi_cpu_some_s"), ("io_some", "host_psi_io_some_s"), ("io_full", "host_psi_io_full_s")):
                acc[sk] += max(0, h1.get(k, 0) - h0.get(k, 0)) / 1e6 * w
            if cur.get("vm_d_threads", 0) > 0:
                acc["d_state_samples"] += w
        return acc

    for tw in task_windows:
        for win in tw["windows"]:
            win.update(integrate(win["start"], win["end"]))
            win["ipc"] = win["instr"] / win["cycles"] if win["cycles"] > 0 else None
            win["eff_ghz"] = win["cycles"] / win["cpu_exec_s"] / 1e9 if win["cpu_exec_s"] > 0 else None
            win["mem_stall_pct"] = win["stall_mem"] / win["cycles"] if win["cycles"] > 0 else None
            win["stall_total_pct"] = win["stall_total"] / win["cycles"] if win["cycles"] > 0 else None
            # Memory-stall seconds = physical CPU-seconds spent by victim vCPUs x fraction of cycles stalled on memory
            win["mem_stall_s"] = win["cpu_exec_s"] * win["mem_stall_pct"] if win["mem_stall_pct"] is not None else None
            win["total_stall_s"] = win["cpu_exec_s"] * win["stall_total_pct"] if win["stall_total_pct"] is not None else None
        tw["total"] = integrate(tw["windows"][0]["start"], tw["windows"][-1]["end"])
        tot = tw["total"]
        tot["ipc"] = tot["instr"] / tot["cycles"] if tot["cycles"] > 0 else None
        tot["eff_ghz"] = tot["cycles"] / tot["cpu_exec_s"] / 1e9 if tot["cpu_exec_s"] > 0 else None
        tot["mem_stall_pct"] = tot["stall_mem"] / tot["cycles"] if tot["cycles"] > 0 else None
        tot["mem_stall_s"] = tot["cpu_exec_s"] * tot["mem_stall_pct"] if tot["mem_stall_pct"] is not None else None
        tot["fdatasync_s"] = tw["fdatasync_s"]
    return task_windows


def aggregate(tasks):
    out = {}
    for ph in PHASES + ["total"]:
        rows = []
        for t in tasks:
            if ph == "total":
                rows.append(t["total"])
            else:
                rows.extend(w for w in t["windows"] if w["phase"] == ph)
        if not rows:
            continue
        agg = {}
        for k in rows[0]:
            vals = [r[k] for r in rows if isinstance(r.get(k), (int, float))]
            if vals:
                agg[k] = statistics.median(vals)
        out[ph] = agg
    return out


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("runs", nargs="+", help="run directories (or glob)")
    ap.add_argument("--json", help="write full attribution JSON")
    args = ap.parse_args()

    dirs = []
    for pat in args.runs:
        matched = sorted(glob.glob(pat))
        dirs.extend(matched if matched else [pat])

    result = {}
    for d in dirs:
        if not os.path.exists(os.path.join(d, "m8_samples.jsonl")):
            continue
        tasks = load_run(d)
        if not tasks:
            continue
        name = os.path.basename(d).replace("exp-xneighbor-", "")
        agg = aggregate(tasks)
        result[name] = {"n_tasks": len(tasks), "phases": agg, "tasks": tasks}

    print(f"{'Run':26s} {'Phase':12s} {'Wall(s)':>8s} {'vCPU忙(s)':>9s} {'IPC':>5s} {'GHz':>5s} {'等内存%':>8s} {'等内存(s)':>9s} {'限流(s)':>8s}")
    for name, data in result.items():
        for ph in PHASES + ["total"]:
            a = data["phases"].get(ph)
            if not a:
                continue
            ipc = f"{a['ipc']:.2f}" if a.get("ipc") else "-"
            ghz = f"{a['eff_ghz']:.2f}" if a.get("eff_ghz") else "-"
            mp = f"{a['mem_stall_pct']*100:.1f}%" if a.get("mem_stall_pct") is not None else "-"
            ms = f"{a['mem_stall_s']:.2f}" if a.get("mem_stall_s") is not None else "-"
            print(f"{name:26s} {ph:12s} {a['wall_s']:8.2f} {a['cpu_exec_s']:9.2f} {ipc:>5s} {ghz:>5s} {mp:>8s} {ms:>9s} {a['throttled_s']:8.2f}")
        tot = data["phases"].get("total", {})
        print(f"  -> fdatasync_wait={tot.get('fdatasync_s', 0):.2f}s  io_wbytes={tot.get('io_wbytes', 0)/1e6:.1f}MB  nr_throttled={tot.get('nr_throttled', 0):.0f}")
    if args.json:
        with open(args.json, "w") as f:
            json.dump(result, f, indent=2, ensure_ascii=False)


if __name__ == "__main__":
    main()
