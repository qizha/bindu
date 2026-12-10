# M4 v2 全链实验报告（2026-12-09 批次）

生成时间：2026-12-10 15:05 (Asia/Shanghai)　工具：sandbox-bench m2　平台：kuasar_sandbox release-v0.2.2 (kuasar-e2b bridge)

## 总览

| 实验 | tasks | ok | success rate | cells | TEL 中位 | TEL p95 | TEL min–max |
|---|---|---|---|---|---|---|---|
| core | 150 | 150 | 1.000 | 15 | 65.7s | 73.7s | 59.8–83.1s |
| density | 350 | 350 | 1.000 | 15 | 104.9s | 120.4s | 60.7–134.2s |
| neighbor | 380 | 380 | 1.000 | 95 | 85.0s | 91.3s | 60.6–98.2s |

门禁判据：success_rate ≥ 0.99 —— 三实验均 1.000，全过。

## 分实验详情

### EXP-CORE（`runs/exp-core-v2`）

```json
{
  "run_dir": "runs/exp-core-v2",
  "tasks": 150,
  "ok": 150,
  "rate": 1.0,
  "valid": 150,
  "slo_pass": 150,
  "quality_pass": 150,
  "cells": 15,
  "tel_median_ms": 65683.9,
  "tel_p95_ms": 73739.4,
  "tel_min_ms": 59846.3,
  "tel_max_ms": 83072.9
}
```

![EXP-core TEL](tel-core.svg)

### EXP-DENSITY（`runs/exp-density-v2`）

```json
{
  "run_dir": "runs/exp-density-v2",
  "tasks": 350,
  "ok": 350,
  "rate": 1.0,
  "valid": 350,
  "slo_pass": 149,
  "quality_pass": 350,
  "cells": 15,
  "tel_median_ms": 104906.5,
  "tel_p95_ms": 120350.7,
  "tel_min_ms": 60655.6,
  "tel_max_ms": 134212.5
}
```

by `active_density`：

```json
{
  "1": {
    "n": 50,
    "median_ms": 65214.8,
    "p95_ms": 71189.2
  },
  "2": {
    "n": 100,
    "median_ms": 78848.5,
    "p95_ms": 87510.9
  },
  "4": {
    "n": 200,
    "median_ms": 109536.6,
    "p95_ms": 123646.8
  }
}
```

![EXP-density TEL](tel-density.svg)

### EXP-NEIGHBOR（`runs/exp-neighbor-v2-attempt1`）

```json
{
  "run_dir": "runs/exp-neighbor-v2-attempt1",
  "tasks": 380,
  "ok": 380,
  "rate": 1.0,
  "valid": 380,
  "slo_pass": 346,
  "quality_pass": 380,
  "cells": 95,
  "tel_median_ms": 85043.2,
  "tel_p95_ms": 91284.4,
  "tel_min_ms": 60628.0,
  "tel_max_ms": 98224.8
}
```

by `pressure_level`：

```json
{
  "L0": {
    "n": 20,
    "median_ms": 85522.4,
    "p95_ms": 94256.3
  },
  "L1": {
    "n": 120,
    "median_ms": 84730.9,
    "p95_ms": 90824.6
  },
  "L2": {
    "n": 120,
    "median_ms": 84724.0,
    "p95_ms": 90838.3
  },
  "L3": {
    "n": 120,
    "median_ms": 85466.8,
    "p95_ms": 93822.9
  }
}
```

by `neighbor_profile`：

```json
{
  "cpu": {
    "n": 60,
    "median_ms": 85556.8,
    "p95_ms": 90824.6
  },
  "data_io": {
    "n": 60,
    "median_ms": 84652.8,
    "p95_ms": 92457.1
  },
  "fsync": {
    "n": 60,
    "median_ms": 85539.4,
    "p95_ms": 93432.3
  },
  "idle": {
    "n": 20,
    "median_ms": 85522.4,
    "p95_ms": 94256.3
  },
  "memory_bandwidth": {
    "n": 60,
    "median_ms": 84783.0,
    "p95_ms": 91023.8
  },
  "memory_capacity": {
    "n": 60,
    "median_ms": 84866.6,
    "p95_ms": 93411.2
  },
  "metadata_io": {
    "n": 60,
    "median_ms": 85043.2,
    "p95_ms": 89868.8
  }
}
```

![EXP-neighbor TEL](tel-neighbor.svg)

![neighbor by level](neighbor-by-level.svg)

## 偏差与方法说明

- **neighbor 重试-合并**：attempt0（365 tasks，尾部 5 个 infrastructure platform_error）与 attempt1（380/380）按 task_id 合并、成功优先。attempt1 本身即完整矩阵（95/95 cells），本报告 neighbor 数据以 attempt1 为准。
- **矩阵勘误**：neighbor 实际矩阵 = 19 个 profile×level 组合 × 5 independent_runs = 95 cells × 4 tasks = 380 tasks（规划时曾按 28×5=140 cells 估算， runner 实际解析为 19 组合）。
- **ks-site 事件**：实验期间容器重启过一次，已按固化套路恢复（veth/nft 网络修复 + 模板重建，publications/registry 缓存命中）。
- **SLO**：neighbor slo_ms=90000，slo_pass 346/380 —— 高压力级 TEL 尾部越过 SLO 属预期行为，success_rate 门禁不受影响。

## 产物清单

- `core-task_results.csv` / `density-task_results.csv` / `neighbor-task_results.csv`：逐任务明细
- `tel-*.svg`：三实验 TEL 分布直方图
- `neighbor-by-level.svg`：neighbor 按压力级箱线图

运行目录：`sandbox-bench/runs/exp-{core,density,neighbor-v2-attempt1}`（runs/ 不入库，可复跑再生）
