#!/usr/bin/env python3
"""从 M7 / M7b CSV 生成绑核下各资源维度扰邻数量 vs 性能劣化双面板图"""
import csv, statistics, os

OUT = '/home/qi/projects/bindu/sandbox-bench/reports/2026-12-11-v4.1'

def load_m7():
    g = {}
    for r in csv.DictReader(open(f'{OUT}/xneighbor-m7-task_results.csv')):
        if r['valid'] != 'True':
            continue
        k = (r['neighbor_profile'], int(r['neighbor_count']))
        g.setdefault(k, []).append((float(r['tel_ms']) / 1000, r['slo_pass'] == 'True'))
    res = {}
    for (prof, n), items in g.items():
        vals = sorted(v for v, _ in items)
        p95 = vals[min(len(vals) - 1, int(0.95 * len(vals)))]
        res[(prof, n)] = {
            'p50': statistics.median(vals), 'p95': p95,
            'slo': sum(1 for _, ok in items if ok), 'cnt': len(vals), 'probe': False,
        }
    return res

def load_m7b():
    g = {}
    for r in csv.DictReader(open(f'{OUT}/xneighbor-m7b-task_results.csv')):
        if r['valid'] != 'True':
            continue
        k = (int(r['neighbor_count']), int(r['cpu_quota_cores']))
        g.setdefault(k, []).append((float(r['tel_ms']) / 1000, r['slo_pass'] == 'True'))
    res = {}
    for (n, q), items in g.items():
        vals = sorted(v for v, _ in items)
        p95 = vals[min(len(vals) - 1, int(0.95 * len(vals)))]
        res[(n, q)] = {
            'p50': statistics.median(vals), 'p95': p95,
            'slo': sum(1 for _, ok in items if ok), 'cnt': len(vals), 'probe': True,
        }
    return res

m7 = load_m7()
m7b = load_m7b()
base = m7[('cpu', 0)]['p50']

# 组装三条曲线：(n, p50, p95, slo_str, is_probe)
curves = {
    'cpu': [(n, m7[('cpu', n)]['p50'], m7[('cpu', n)]['p95'], f"{m7[('cpu', n)]['slo']}/{m7[('cpu', n)]['cnt']}", False) for n in (0, 1, 2)]
           + [(n, m7b[(n, 6)]['p50'], m7b[(n, 6)]['p95'], f"{m7b[(n, 6)]['slo']}/{m7b[(n, 6)]['cnt']}", True) for n in (3, 4, 5)],
    'fsync': [(0, base, m7[('cpu', 0)]['p95'], '6/6', False)]
             + [(n, m7[('fsync', n)]['p50'], m7[('fsync', n)]['p95'], f"{m7[('fsync', n)]['slo']}/{m7[('fsync', n)]['cnt']}", False) for n in (2, 4, 5)],
    'mem': [(0, base, m7[('cpu', 0)]['p95'], '6/6', False)]
           + [(n, m7[('memory_bandwidth', n)]['p50'], m7[('memory_bandwidth', n)]['p95'], f"{m7[('memory_bandwidth', n)]['slo']}/{m7[('memory_bandwidth', n)]['cnt']}", False) for n in (2, 4, 6)],
}
q8 = m7b[(5, 8)]

W, H = 920, 586
L, R = 64, 770
top_y, top_h = 92, 190
bot_y, bot_h = 356, 118
X = lambda n: L + (n / 6.5) * (R - L)
Y = lambda v: top_y + top_h - (v - 55) / 50 * top_h
Y2 = lambda v: bot_y + bot_h - (v - 55) / 70 * bot_h

C = {'cpu': '#3B7A9E', 'fsync': '#C0392B', 'mem': '#229954'}
NAME = {'cpu': 'CPU 计算', 'fsync': 'fsync 磁盘同步', 'mem': '内存带宽'}

s = [f'<svg xmlns="http://www.w3.org/2000/svg" width="{W}" height="{H}" font-family="sans-serif" font-size="12">',
     f'<rect width="{W}" height="{H}" fill="white"/>',
     f'<text x="{W/2}" y="24" text-anchor="middle" font-size="16" font-weight="bold">绑核隔离下：扰邻数量对受害者性能劣化的影响</text>',
     f'<text x="{W/2}" y="43" text-anchor="middle" font-size="11.5" fill="#555">受害者独占物理核 0/1，扰邻限在物理核 2/3 · 绑核基线 P50 = {base:.2f}s</text>']

# ===== 上面板：P50 =====
s.append(f'<text x="{L}" y="{top_y-10}" font-size="12" font-weight="bold" fill="#2C3E50">典型耗时：P50（秒）</text>')
for v in range(60, 105, 10):
    y = Y(v)
    s.append(f'<line x1="{L}" y1="{y:.1f}" x2="{R}" y2="{y:.1f}" stroke="#eee"/>')
    s.append(f'<text x="{L-8}" y="{y+4:.1f}" text-anchor="end" fill="#555">{v}s</text>')

y40 = Y(base * 1.4)
s.append(f'<line x1="{L}" y1="{y40:.1f}" x2="{R}" y2="{y40:.1f}" stroke="#8E44AD" stroke-width="1.3" stroke-dasharray="5,4"/>')
s.append(f'<text x="{L+6}" y="{y40+13:.1f}" fill="#8E44AD" font-size="10.5">+40% 拐点（{base*1.4:.1f}s）</text>')
yslo = Y(90)
s.append(f'<line x1="{L}" y1="{yslo:.1f}" x2="{R}" y2="{yslo:.1f}" stroke="#C0392B" stroke-width="1.1" stroke-dasharray="2,3"/>')
s.append(f'<text x="{L+6}" y="{yslo-5:.1f}" fill="#C0392B" font-size="10.5">90s SLO</text>')

# 图例（顶部横排，避开绘图区）
HALO = 'paint-order:stroke;stroke:#ffffff;stroke-width:3px;stroke-linejoin:round'
lx = L + 6
for k in ('cpu', 'fsync', 'mem'):
    s.append(f'<line x1="{lx}" y1="62" x2="{lx+26}" y2="62" stroke="{C[k]}" stroke-width="2.5"/>')
    s.append(f'<circle cx="{lx+13}" cy="62" r="4" fill="{C[k]}"/>')
    s.append(f'<text x="{lx+32}" y="66" fill="{C[k]}" font-size="11.5" font-weight="bold">{NAME[k]}</text>')
    lx += 168
s.append(f'<polygon points="{lx+8},56 {lx+14},62 {lx+8},68 {lx+2},62" fill="white" stroke="#555" stroke-width="1.5"/>')
s.append(f'<text x="{lx+20}" y="66" fill="#666" font-size="11">空心菱形 = M7b 单轮探针（n=2）</text>')

# 画曲线
for k, pts in curves.items():
    col = C[k]
    solid = [(n, p50) for n, p50, _, _, pr in pts if not pr]
    if k == 'cpu':
        d1 = 'M' + ' L'.join(f'{X(n):.1f},{Y(v):.1f}' for n, v in solid)
        s.append(f'<path d="{d1}" fill="none" stroke="{col}" stroke-width="2.6"/>')
        probe = [(2, curves['cpu'][2][1])] + [(n, p50) for n, p50, _, _, pr in pts if pr]
        d2 = 'M' + ' L'.join(f'{X(n):.1f},{Y(v):.1f}' for n, v in probe)
        s.append(f'<path d="{d2}" fill="none" stroke="{col}" stroke-width="2.4" stroke-dasharray="5,3"/>')
    else:
        d = 'M' + ' L'.join(f'{X(n):.1f},{Y(v):.1f}' for n, v in solid)
        s.append(f'<path d="{d}" fill="none" stroke="{col}" stroke-width="2.4"/>')

# 8 核对照点与箭头
x5 = X(5)
s.append(f'<line x1="{x5}" y1="{Y(curves["cpu"][5][1]):.1f}" x2="{x5}" y2="{Y(q8["p50"])+5:.1f}" stroke="#C0392B" stroke-width="1.5" stroke-dasharray="3,2"/>')
s.append(f'<circle cx="{x5}" cy="{Y(q8["p50"]):.1f}" r="5" fill="#FDEDEC" stroke="#C0392B" stroke-width="2"/>')

# 上面板数据点与标签（手工指定方位避免碰撞）
label_pos = {
    'cpu':   {1: (-8, -11, 'end'), 2: (-14, 15, 'end'), 3: (-8, -11, 'end'), 4: (-8, 18, 'end'), 5: (-12, 25, 'end')},
    'fsync': {2: (6, 19, 'middle'), 4: (14, -13, 'start'), 5: (14, 15, 'start')},
    'mem':   {2: (0, 19, 'middle'), 4: (0, 19, 'middle'), 6: (0, -12, 'middle')},
}
for k, pts in curves.items():
    col = C[k]
    for n, p50, _, _, pr in pts:
        x, y = X(n), Y(p50)
        if n == 0:
            continue
        if pr:
            s.append(f'<polygon points="{x:.1f},{y-5.5:.1f} {x+5.5:.1f},{y:.1f} {x:.1f},{y+5.5:.1f} {x-5.5:.1f},{y:.1f}" fill="white" stroke="{col}" stroke-width="2"/>')
        else:
            s.append(f'<circle cx="{x:.1f}" cy="{y:.1f}" r="4.5" fill="{col}" stroke="white" stroke-width="1"/>')
        dx, dy, anch = label_pos[k][n]
        txt = f'{p50:.1f}s (+{(p50/base-1)*100:.0f}%)'
        s.append(f'<text x="{x+dx:.1f}" y="{y+dy:.1f}" text-anchor="{anch}" font-size="10.8" font-weight="bold" fill="{col}" style="{HALO}">{txt}</text>')

# 基线共享点
s.append(f'<circle cx="{X(0):.1f}" cy="{Y(base):.1f}" r="4.5" fill="#2C3E50"/>')
s.append(f'<text x="{X(0)+10:.1f}" y="{Y(base)+15:.1f}" font-size="10.8" font-weight="bold" fill="#2C3E50" style="{HALO}">基线 {base:.1f}s</text>')

# 8 核标注
s.append(f'<text x="{x5+14:.1f}" y="{Y(q8["p50"])-1:.1f}" font-size="10.8" font-weight="bold" fill="#C0392B" style="{HALO}">8核配额 {q8["p50"]:.1f}s (+{(q8["p50"]/base-1)*100:.0f}%)</text>')
s.append(f'<text x="{x5+12:.1f}" y="{Y(q8["p50"])+10:.1f}" font-size="10" fill="#C0392B" style="{HALO}">（限流归零反而更慢）</text>')

# ===== 下面板：P95 =====
s.append(f'<text x="{L}" y="{bot_y-12}" font-size="12" font-weight="bold" fill="#2C3E50">尾部体验：P95（秒）与 90s SLO 达标率</text>')
for v in (60, 80, 100, 120):
    y = Y2(v)
    s.append(f'<line x1="{L}" y1="{y:.1f}" x2="{R}" y2="{y:.1f}" stroke="#eee"/>')
    s.append(f'<text x="{L-8}" y="{y+4:.1f}" text-anchor="end" fill="#555">{v}s</text>')
y2slo = Y2(90)
s.append(f'<line x1="{L}" y1="{y2slo:.1f}" x2="{R}" y2="{y2slo:.1f}" stroke="#C0392B" stroke-width="1.1" stroke-dasharray="2,3"/>')

p95_pos = {
    'cpu':   {1: (-4, 15, 'middle'), 2: (-12, 15, 'end'), 3: (-6, -8, 'middle'), 4: (12, -7, 'start'), 5: (-10, 15, 'end')},
    'fsync': {2: (12, -7, 'start'), 4: (12, -5, 'start'), 5: (12, -4, 'start')},
    'mem':   {2: (0, 15, 'middle'), 4: (0, 15, 'middle'), 6: (0, -8, 'middle')},
}
for k, pts in curves.items():
    col = C[k]
    d = 'M' + ' L'.join(f'{X(n):.1f},{Y2(p95):.1f}' for n, _, p95, _, _ in pts)
    s.append(f'<path d="{d}" fill="none" stroke="{col}" stroke-width="1.6" stroke-opacity="0.75"/>')
    for n, _, p95, slo, pr in pts:
        if n == 0:
            continue
        x, y = X(n), Y2(p95)
        if pr:
            s.append(f'<polygon points="{x:.1f},{y-4.5:.1f} {x+4.5:.1f},{y:.1f} {x:.1f},{y+4.5:.1f} {x-4.5:.1f},{y:.1f}" fill="white" stroke="{col}" stroke-width="1.6"/>')
        else:
            s.append(f'<circle cx="{x:.1f}" cy="{y:.1f}" r="3.8" fill="{col}" fill-opacity="0.85"/>')
        dx, dy, anch = p95_pos[k][n]
        bad = slo.startswith(('0', '1'))
        s.append(f'<text x="{x+dx:.1f}" y="{y+dy:.1f}" text-anchor="{anch}" font-size="10" fill="{"#C0392B" if bad else "#555"}" style="{HALO}">{p95:.1f}s</text>')

# SLO 行（按列去重 / 按资源错开）
slo_y = bot_y + bot_h + 16
slo_layout = {
    1: [(0, 'cpu', '6/6')],
    2: [(0, 'mem', '6/6')],
    3: [(0, 'cpu', '2/2')],
    4: [(-24, 'cpu', '2/2'), (0, 'fsync', '2/6'), (24, 'mem', '6/6')],
    5: [(-15, 'cpu', '0/2'), (15, 'fsync', '0/6')],
    6: [(0, 'mem', '6/6')],
}
for n, items in slo_layout.items():
    for dx, k, txt in items:
        bad = txt.startswith(('0', '1'))
        s.append(f'<text x="{X(n)+dx:.1f}" y="{slo_y:.1f}" text-anchor="middle" font-size="10" font-weight="{"bold" if bad else "normal"}" fill="{C[k] if bad else "#777"}">{txt}</text>')

s.append(f'<text x="{L-8}" y="{slo_y:.1f}" text-anchor="end" font-size="10" fill="#777">SLO</text>')
# 8 核 P95 点
s.append(f'<circle cx="{x5}" cy="{Y2(q8["p95"]):.1f}" r="4" fill="#FDEDEC" stroke="#C0392B" stroke-width="1.6"/>')
s.append(f'<text x="{x5+12:.1f}" y="{Y2(q8["p95"])+5:.1f}" font-size="10" fill="#C0392B" style="{HALO}">{q8["p95"]:.1f}s (0/2)</text>')

# X 轴刻度
for n in range(7):
    x = X(n)
    s.append(f'<line x1="{x:.1f}" y1="{top_y+bot_h*0+top_h}" x2="{x:.1f}" y2="{top_y+top_h+4}" stroke="#ccc"/>')
    s.append(f'<text x="{x:.1f}" y="{bot_y+bot_h+34:.1f}" text-anchor="middle" font-size="11.5" fill="#333">{n}</text>')
s.append(f'<text x="{(L+R)/2:.1f}" y="{bot_y+bot_h+52:.1f}" text-anchor="middle" font-size="12" fill="#333">扰邻沙箱数量（个，每沙箱 2vCPU / 2GiB）</text>')

s.append(f'<text x="{W/2}" y="{H-24}" text-anchor="middle" font-size="10.5" fill="#666">注：实心点 = M7 正式实验（3 轮 × 2 任务，n=6）；空心菱形 = M7b 探针（1 轮 × 2 任务，n=2）。fsync 与内存带宽未测格以直线连接实测点。</text>')
s.append(f'<text x="{W/2}" y="{H-8}" text-anchor="middle" font-size="10.5" fill="#666">绑核仅隔离物理核执行时间，无法隔离共享 L3 / 内存总线与整机功耗墙；8 核配额为临时对照（测后已恢复 6 核）。</text>')
s.append('</svg>')

svg_path = f'{OUT}/xneighbor-m7-resource-curves.svg'
open(svg_path, 'w').write('\n'.join(s))
print('CURVES_OK', svg_path)
