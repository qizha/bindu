#!/usr/bin/env python3
"""M8 non-intrusive per-sandbox resource attribution sampler.

Runs on the host alongside m7_pin_watcher.py. Discovers the victim Cloud
Hypervisor PID inside ks-site from intents.json (or --sandbox-id), then samples:
  - per-vCPU TID utime/stime, state, delayacct_blkio_ticks (inside ks-site)
  - grouped PMU counters per vCPU TID via perf_event_open inside ks-site:
      CPU_CYCLES, INSTRUCTIONS, CYCLE_ACTIVITY.STALLS_TOTAL,
      CYCLE_ACTIVITY.STALLS_MEM_ANY (Intel Tiger Lake raw encodings)
  - VM-wide runnable (R) and uninterruptible (D) thread counts
  - host ks-site root cgroup cpu.stat (usage_usec, throttled_usec) and io.stat
  - host /proc/pressure/{cpu,io,memory} cumulative stall totals (us)

Output: JSONL with one record per --interval seconds (default 0.2s).
Zero guest interference and zero E2B exec lock contention.
"""
import argparse
import json
import os
import selectors
import signal
import subprocess
import sys
import time

CONTAINER = "ks-site"

HELPER_SRC = r"""
import ctypes, fcntl, glob, json, os, struct, sys

libc = ctypes.CDLL(None, use_errno=True)
PERF_EVENT_IOC_ENABLE = 0x2400
PERF_EVENT_IOC_DISABLE = 0x2401
PERF_EVENT_IOC_RESET = 0x2403
PERF_IOC_FLAG_GROUP = 1

EVENTS = [
    ("cycles", 0, 0),
    ("instr", 0, 1),
    # Intel CYCLE_ACTIVITY: event=0xa3, cmask in bits 24..31, umask in bits 8..15
    ("stall_total", 4, 0xa3 | (0x04 << 8) | (4 << 24)),
    ("stall_mem", 4, 0xa3 | (0x14 << 8) | (0x14 << 24)),
]

def open_ev(tid, typ, cfg, group_fd):
    attr = bytearray(128)
    struct.pack_into("IIQ", attr, 0, typ, 120, cfg)
    struct.pack_into("Q", attr, 32, 0x3)  # read_format: TOTAL_TIME_ENABLED | TOTAL_TIME_RUNNING
    struct.pack_into("Q", attr, 40, 1)    # disabled = 1
    fd = libc.syscall(298, bytes(attr), tid, -1, group_fd, 0)
    return fd

def close_group(fds):
    if not fds:
        return
    try:
        fcntl.ioctl(next(iter(fds.values())), PERF_EVENT_IOC_DISABLE, PERF_IOC_FLAG_GROUP)
    except OSError:
        pass
    for fd in fds.values():
        try:
            os.close(fd)
        except OSError:
            pass

groups = {}

def attach(pid):
    for old in list(groups):
        close_group(groups.pop(old))
    out = {}
    for tdir in sorted(glob.glob(f"/proc/{pid}/task/*")):
        tid = int(os.path.basename(tdir))
        try:
            comm = open(f"{tdir}/comm").read().strip()
        except OSError:
            continue
        if not comm.startswith("vcpu"):
            continue
        fds = {}
        try:
            leader = -1
            for name, typ, cfg in EVENTS:
                fd = open_ev(tid, typ, cfg, leader)
                if fd < 0:
                    raise OSError(ctypes.get_errno(), f"perf_event_open {name}")
                if leader < 0:
                    leader = fd
                fds[name] = fd
            fcntl.ioctl(leader, PERF_EVENT_IOC_RESET, PERF_IOC_FLAG_GROUP)
            fcntl.ioctl(leader, PERF_EVENT_IOC_ENABLE, PERF_IOC_FLAG_GROUP)
            groups[comm] = fds
            out[comm] = tid
        except OSError as e:
            close_group(fds)
            out[comm] = f"error:{e.errno}"
    return out

tid_map = {}

def do_sample(pid):
    vcpus = {}
    for comm in list(groups):
        tid = tid_map.get(comm)
        if tid is None:
            continue
        try:
            raw = open(f"/proc/{pid}/task/{tid}/stat").read()
            rparen = raw.rfind(")")
            rest = raw[rparen + 2:].split()
            state = rest[0]
            utime = int(rest[11])
            stime = int(rest[12])
            blkio = int(rest[39]) if len(rest) > 39 else 0
        except (OSError, IndexError, ValueError):
            state, utime, stime, blkio = "X", 0, 0, 0
        pmu = {}
        for name, fd in groups[comm].items():
            try:
                val, en, run = struct.unpack("QQQ", os.read(fd, 24))
                pmu[name] = val * en / run if run > 0 else 0.0
            except OSError:
                pmu[name] = 0.0
        vcpus[comm] = {"tid": tid, "state": state, "utime": utime, "stime": stime,
                       "blkio_ticks": blkio, "pmu": pmu}
    r_thr = d_thr = 0
    for tdir in glob.glob(f"/proc/{pid}/task/*"):
        try:
            raw = open(f"{tdir}/stat").read()
            st = raw[raw.rfind(")") + 2:].split()[0]
            if st == "R":
                r_thr += 1
            elif st == "D":
                d_thr += 1
        except (OSError, IndexError):
            pass
    return {"vcpus": vcpus, "vm_r_threads": r_thr, "vm_d_threads": d_thr}

for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    parts = line.split()
    cmd = parts[0]
    try:
        if cmd == "ATTACH":
            pid = int(parts[1])
            tid_map.clear()
            for tdir in glob.glob(f"/proc/{pid}/task/*"):
                try:
                    comm = open(f"{tdir}/comm").read().strip()
                    if comm.startswith("vcpu"):
                        tid_map[comm] = int(os.path.basename(tdir))
                except (OSError, ValueError):
                    pass
            res = attach(pid)
            print(json.dumps({"ok": True, "vcpus": res}), flush=True)
        elif cmd == "SAMPLE":
            print(json.dumps({"ok": True, **do_sample(int(parts[1]))}), flush=True)
        elif cmd == "DETACH":
            for old in list(groups):
                close_group(groups.pop(old))
            print(json.dumps({"ok": True}), flush=True)
            break
    except Exception as e:
        print(json.dumps({"ok": False, "error": str(e)}), flush=True)
"""


def find_container_pid(sandbox_id):
    cmd = (
        "for p in $(pgrep -x cloud-hyperviso); do "
        f"tr '\\0' ' ' < /proc/$p/cmdline 2>/dev/null | grep -q 'sandboxes/{sandbox_id}/' && echo $p; "
        "done | head -1"
    )
    out = subprocess.check_output(["docker", "exec", CONTAINER, "sh", "-c", cmd], timeout=5).decode().strip()
    return int(out) if out.isdigit() else None


def read_cgroup(cg_dir):
    res = {}
    try:
        for line in open(os.path.join(cg_dir, "cpu.stat")):
            k, v = line.split()
            if k in ("usage_usec", "user_usec", "system_usec", "nr_throttled", "throttled_usec"):
                res[k] = int(v)
    except OSError:
        pass
    io = {"rbytes": 0, "wbytes": 0, "rios": 0, "wios": 0, "dbytes": 0, "dios": 0}
    try:
        for line in open(os.path.join(cg_dir, "io.stat")):
            for kv in line.split()[1:]:
                k, v = kv.split("=")
                if k in io:
                    io[k] += int(v)
    except OSError:
        pass
    res["io"] = io
    return res


def read_host_psi():
    res = {}
    for name, short in (("cpu", "cpu"), ("io", "io"), ("memory", "mem")):
        try:
            for line in open(f"/proc/pressure/{name}"):
                parts = line.split()
                if not parts or parts[0] not in ("some", "full"):
                    continue
                for kv in parts[1:]:
                    if kv.startswith("total="):
                        res[f"{short}_{parts[0]}"] = int(kv.split("=", 1)[1])
        except OSError:
            pass
    return res


def read_victim_sid(state_dir):
    try:
        d = json.load(open(os.path.join(state_dir, "intents.json")))
        for k, sid in d.get("idempotency", {}).items():
            if k.endswith("/victim"):
                return sid
    except (OSError, ValueError):
        pass
    return None


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--state-dir")
    ap.add_argument("--sandbox-id")
    ap.add_argument("--output", required=True)
    ap.add_argument("--interval", type=float, default=0.2)
    ap.add_argument("--log")
    args = ap.parse_args()

    cid = subprocess.check_output(["docker", "inspect", "-f", "{{.Id}}", CONTAINER]).decode().strip()
    cg_dir = f"/sys/fs/cgroup/system.slice/docker-{cid}.scope"

    proc = subprocess.Popen(
        ["docker", "exec", "-i", CONTAINER, "python3", "-u", "-c", HELPER_SRC],
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True, bufsize=1,
    )
    sel = selectors.DefaultSelector()
    sel.register(proc.stdout, selectors.EVENT_READ)

    def helper_call(msg, timeout=5.0):
        proc.stdin.write(msg + "\n")
        proc.stdin.flush()
        if sel.select(timeout):
            line = proc.stdout.readline()
            return json.loads(line) if line else {"ok": False, "error": "eof"}
        return {"ok": False, "error": "timeout"}

    sid = args.sandbox_id
    pid = None
    deadline = time.time() + 120
    logf = open(args.log, "a") if args.log else None

    def log(msg):
        line = f"[{time.strftime('%H:%M:%S')}] {msg}"
        if logf:
            logf.write(line + "\n")
            logf.flush()
        print(line, flush=True)

    stop = False

    def on_sig(*_):
        nonlocal stop
        stop = True

    signal.signal(signal.SIGTERM, on_sig)
    signal.signal(signal.SIGINT, on_sig)

    try:
        while not stop and pid is None and time.time() < deadline:
            if not sid and args.state_dir:
                sid = read_victim_sid(args.state_dir)
            if sid:
                try:
                    pid = find_container_pid(sid)
                except Exception:
                    pid = None
            if pid is None:
                time.sleep(0.3)

        if pid is None:
            log("FATAL victim CH pid not found")
            return 2

        att = helper_call(f"ATTACH {pid}")
        log(f"ATTACH sid={sid} pid={pid} result={att}")
        if not att.get("ok"):
            return 3

        with open(args.output, "w") as out:
            while not stop:
                t0 = time.time()
                mono = time.monotonic()
                sres = helper_call(f"SAMPLE {pid}", timeout=3.0)
                rec = {
                    "ts": t0,
                    "mono": mono,
                    "sandbox_id": sid,
                    "pid": pid,
                    "ok": bool(sres.get("ok")),
                    "vcpus": sres.get("vcpus", {}),
                    "vm_r_threads": sres.get("vm_r_threads", 0),
                    "vm_d_threads": sres.get("vm_d_threads", 0),
                    "cgroup": read_cgroup(cg_dir),
                    "host_psi": read_host_psi(),
                }
                out.write(json.dumps(rec) + "\n")
                out.flush()
                dt = time.time() - t0
                if dt < args.interval:
                    time.sleep(args.interval - dt)
        helper_call("DETACH", timeout=2.0)
        log(f"DONE samples written to {args.output}")
        return 0
    finally:
        if logf:
            logf.close()
        proc.terminate()


if __name__ == "__main__":
    sys.exit(main())
