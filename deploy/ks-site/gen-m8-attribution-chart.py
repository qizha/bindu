#!/usr/bin/env python3
"""Generate M8 per-phase and per-resource attribution SVG from validation runs."""
import argparse
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from analyze_m8_attribution import load_run, aggregate, PHASES

OUT_DIR = "/home/qi/projects/bindu/sandbox-bench/reports/2026-12-11-v4.1"

CELL_META = [
    ("cpu_n0", "基线（0 扰邻）", "受害者绑核 0/1，核 2/3 空闲"),
    ("cpu_n2", "CPU 扰邻 ×2", "2 个 SHA-256 邻居绑核 2/3"),
    ("fsync_n5", "fsync 扰邻 ×5", "5 个刷盘邻居绑核 2/3"),
]

PHASE_STYLE = {
    "cpu_serial": ("CPU 串行", "#3B7A9E"),
    "memory": ("访存", "#8E44AD"),
    "metadata_io": ("元数据 IO", "#16A085"),
    "data_io": ("数据 IO", "#27AE60"),
    "persistence": ("刷盘", "#C0392B"),
}


def find_run(base, key):
    for d in (os.path.join(base, f"exp-xneighbor-m8attr_{key}_r1"), os.path.join(base, f"m8attr_{key}_r1")):
        if os.path.exists(os.path.join(d, "m8_samples.jsonl")):
            return d
    raise FileNotFoundError(f"run for {key} not found under {base}")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--runs-dir", default="/home/qi/projects/bindu/sandbox-bench/runs")
    ap.add_argument("--out", default=os.path.join(OUT_DIR, "xneighbor-m8-phase-attribution.svg"))
    ap.add_argument("--json-out")
    args = ap.parse_args()

    data = {}
    for key, _, _ in CELL_META:
        tasks = load_run(find_run(args.runs_dir, key))
        data[key] = {"agg": aggregate(tasks), "n": len(tasks)}

    base_total = data["cpu_n0"]["agg"]["total"]["wall_s"]
    W, H = 1080, 760
    bx_l, scale = 230, 5.0  # 5 px per second -> 110s spans 550px (230..780)
    HALO = "paint-order:stroke;stroke:#ffffff;stroke-width:3px;stroke-linejoin:round"

    s = [
        f'<svg xmlns="http://www.w3.org/2000/svg" width="{W}" height="{H}" viewBox="0 0 {W} {H}" font-family="sans-serif" font-size="12">',
        f'<rect width="{W}" height="{H}" fill="white"/>',
        f'<text x="{W/2}" y="28" text-anchor="middle" font-size="17" font-weight="bold" fill="#2C3E50">单沙箱总耗时的资源维度拆解：CPU · 访存 · IO · 限流</text>',
        f'<text x="{W/2}" y="48" text-anchor="middle" font-size="11.5" fill="#555">M7 绑核隔离 · WL-MIX v2 五阶段 · 0.2s 无侵入采样（vCPU stat + 分组 PMU + cgroup v2 + fdatasync 计时）· 每格 {data["cpu_n0"]["n"]} 任务中位数</text>',
    ]

    # ================= Panel A: stacked horizontal phase bars =================
    s.append(f'<text x="40" y="76" font-size="13" font-weight="bold" fill="#2C3E50">A. 总耗时按执行阶段拆解（互斥墙钟时间，上下同刻度）</text>')
    lx = 44
    for ph in PHASES:
        name, col = PHASE_STYLE[ph]
        s.append(f'<rect x="{lx}" y="88" width="11" height="11" rx="2" fill="{col}"/>')
        s.append(f'<text x="{lx+15}" y="98" font-size="11" fill="#333">{name}</text>')
        lx += 112 if ph not in ("metadata_io",) else 124

    # gridlines for panel A
    for v in range(0, 111, 20):
        x = bx_l + v * scale
        s.append(f'<line x1="{x}" y1="112" x2="{x}" y2="346" stroke="#f0f0f0"/>')
        s.append(f'<text x="{x}" y="362" text-anchor="middle" font-size="10.5" fill="#777">{v}s</text>')

    for idx, (key, title, sub) in enumerate(CELL_META):
        by = 118 + idx * 78
        agg = data[key]["agg"]
        tot = agg["total"]["wall_s"]
        s.append(f'<text x="{bx_l-16}" y="{by+16}" text-anchor="end" font-size="12.5" font-weight="bold" fill="#2C3E50">{title}</text>')
        s.append(f'<text x="{bx_l-16}" y="{by+33}" text-anchor="end" font-size="10.5" fill="#666">{sub}</text>')
        cur = 0.0
        omitted = []
        for ph in PHASES:
            val = agg[ph]["wall_s"]
            seg_w = val * scale
            s.append(f'<rect x="{bx_l+cur:.1f}" y="{by}" width="{seg_w:.1f}" height="34" fill="{PHASE_STYLE[ph][1]}" stroke="#fff" stroke-width="0.8"/>')
            if seg_w >= 68:
                s.append(f'<text x="{bx_l+cur+seg_w/2:.1f}" y="{by+21}" text-anchor="middle" fill="#fff" font-size="11.5" font-weight="bold">{PHASE_STYLE[ph][0]} {val:.1f}s</text>')
            else:
                omitted.append(ph)
            cur += seg_w
        delta = (tot - base_total) / base_total * 100
        dtxt = f"总耗时 {tot:.1f}s" + ("" if idx == 0 else f"（{delta:+.1f}%）")
        rx = bx_l + cur + 10
        s.append(f'<text x="{rx}" y="{by+14}" font-size="12" font-weight="bold" fill="#2C3E50">{dtxt}</text>')
        detail = " · ".join(f"{PHASE_STYLE[p][0]} {agg[p]['wall_s']:.1f}s" for p in omitted)
        s.append(f'<text x="{rx}" y="{by+30}" font-size="10" fill="#555">{detail}</text>')

    # ================= Panel B: mutually exclusive resource time =================
    pb_top = 392
    s.append(f'<line x1="40" y1="{pb_top-10}" x2="{W-40}" y2="{pb_top-10}" stroke="#ddd"/>')
    s.append(f'<text x="40" y="{pb_top+12}" font-size="13" font-weight="bold" fill="#2C3E50">B. 同一笔总耗时按资源瓶颈拆解（互斥墙钟去向，与 A 同刻度）</text>')

    buckets = [
        ("core", "核心内执行与其他", "#3B7A9E"),
        ("mem", "等内存停顿 (PMU)", "#8E44AD"),
        ("fsync", "等刷盘 (fdatasync)", "#C0392B"),
        ("throttle", "cgroup 限流", "#E67E22"),
    ]
    lx = 44
    for _, label, col in buckets:
        s.append(f'<rect x="{lx}" y="{pb_top+24}" width="11" height="11" rx="2" fill="{col}"/>')
        s.append(f'<text x="{lx+15}" y="{pb_top+34}" font-size="11" fill="#333">{label}</text>')
        lx += 195

    for v in range(0, 111, 20):
        x = bx_l + v * scale
        s.append(f'<line x1="{x}" y1="{pb_top+44}" x2="{x}" y2="{pb_top+258}" stroke="#f0f0f0"/>')
        s.append(f'<text x="{x}" y="{pb_top+274}" text-anchor="middle" font-size="10.5" fill="#777">{v}s</text>')

    for idx, (key, title, _) in enumerate(CELL_META):
        by = pb_top + 50 + idx * 74
        agg = data[key]["agg"]
        tot = agg["total"]
        wall = tot["wall_s"]
        f_s = min(wall, tot.get("fdatasync_s", 0.0))
        m_s = min(wall - f_s, tot.get("mem_stall_wall_s", 0.0))
        t_s = min(wall - f_s - m_s, tot.get("throttled_s", 0.0))
        c_s = max(0.0, wall - f_s - m_s - t_s)
        vals = {"core": c_s, "mem": m_s, "fsync": f_s, "throttle": t_s}

        s.append(f'<text x="{bx_l-16}" y="{by+15}" text-anchor="end" font-size="12.5" font-weight="bold" fill="#2C3E50">{title}</text>')
        s.append(f'<text x="{bx_l-16}" y="{by+32}" text-anchor="end" font-size="10.5" fill="#666">合计 {wall:.1f}s</text>')
        cur = 0.0
        small = []
        for bkey, blabel, col in buckets:
            v = vals[bkey]
            if v <= 0.005:
                continue
            seg_w = v * scale
            s.append(f'<rect x="{bx_l+cur:.1f}" y="{by}" width="{seg_w:.1f}" height="34" fill="{col}"/>')
            if seg_w >= 62:
                s.append(f'<text x="{bx_l+cur+seg_w/2:.1f}" y="{by+15}" text-anchor="middle" fill="#fff" font-size="11" font-weight="bold">{v:.1f}s</text>')
                s.append(f'<text x="{bx_l+cur+seg_w/2:.1f}" y="{by+28}" text-anchor="middle" fill="#fff" font-size="10">{v/wall*100:.1f}%</text>')
            else:
                small.append((blabel, v, col))
            cur += seg_w
        if small:
            s.append(f'<text x="{bx_l}" y="{by+48}" font-size="10" fill="#555">{" · ".join(f"{lbl} {v:.2f}s" for lbl, v, _ in small)}</text>')

        cs, mm = agg["cpu_serial"], agg["memory"]
        rx = bx_l + wall * scale + 12
        ghz = tot.get("eff_ghz")
        s.append(f'<text x="{rx}" y="{by+11}" font-size="10.5" fill="#333">CPU阶段: IPC {cs["ipc"]:.2f} · 等内存 {cs["mem_stall_pct"]*100:.1f}%</text>')
        s.append(f'<text x="{rx}" y="{by+26}" font-size="10.5" fill="#333">访存阶段: IPC {mm["ipc"]:.2f} · 等内存 {mm["mem_stall_pct"]*100:.1f}%</text>')
        s.append(f'<text x="{rx}" y="{by+41}" font-size="10.5" fill="#555">vCPU 等效频率 {ghz:.2f} GHz · 限流 {tot["throttled_s"]:.2f}s</text>')

    s.append(f'<text x="40" y="{H-14}" font-size="10.5" fill="#666">注：等内存停顿 = 活跃 vCPU 墙钟时间 × PMU CYCLE_ACTIVITY.STALLS_MEM_ANY / CPU_CYCLES（含 L3 miss 与 DRAM 等待）；等刷盘为 guest 内 fdatasync 精确计时。</text>')
    s.append("</svg>")

    os.makedirs(os.path.dirname(args.out), exist_ok=True)
    with open(args.out, "w") as f:
        f.write("\n".join(s))
    print("Wrote", args.out)
    if args.json_out:
        import json
        with open(args.json_out, "w") as f:
            json.dump({k: v["agg"] for k, v in data.items()}, f, indent=2, ensure_ascii=False)


if __name__ == "__main__":
    main()
