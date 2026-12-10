# 历史报告索引

本目录保存**入库、可评审的精简报告**；原始 run 位于本地 `sandbox-bench/runs/`，已由 `.gitignore` 排除，可复跑再生。报告中的性能数字必须能追溯到原始 `manifest.json` 和 `task_results.jsonl`，不得用手工估算或缺失点插值补齐。

## 2026-12-09-v2：M4 v2 正式实验全链

主报告：[`2026-12-09-v2/summary.md`](2026-12-09-v2/summary.md)  
平台：`kuasar_sandbox release-v0.2.2`，经 kuasar-e2b bridge（上游 `e2b==2.25.1`）连接；正式负载 WL-MIX v2。

| 实验 | 正式任务 / 成功 | success rate | cells 与拆分 | TEL 中位 / P95 |
|---|---:|---:|---|---:|
| EXP-CORE | 150 / 150 | 1.000 | 15 cells = 3 vCPU × 5 runs；每 cell 10 任务，每核数 50 | 65.7 s / 73.7 s |
| EXP-DENSITY | 350 / 350 | 1.000 | 15 cells = 3 D × 5 runs；D=1/2/4 分别 50/100/200 任务 | 104.9 s / 120.4 s |
| EXP-NEIGHBOR | 380 / 380 | 1.000 | 95/95 cells = 19 组合 × 5 runs；每 cell 4 任务 | 85.0 s / 91.3 s |

M4 定位正名：EXP-CORE=核数柔性，EXP-DENSITY=同机对称密度争抢，EXP-NEIGHBOR=**单沙箱资源柔性/箱内共驻压力**。最后一个实验的干扰进程位于受害者沙箱内部；这里只澄清语义，不修改上述任何历史数字、数据文件或验收结论。

三实验均通过 `success_rate_min: 0.99`。density 的 D=1/2/4 TEL P95 分别约为 71.2/87.5/123.6 s，90 s SLO 下 `D_SLO=2`。成功率与 SLO 必须分开解释：density `slo_pass=149/350`，neighbor `slo_pass=346/380`；neighbor 高压力级尾部越过 90 s 是预期测量现象，不影响其成功率 1.000 的事实。

原始 run（仅本地存在）：

- `../runs/exp-core-v2/`
- `../runs/exp-density-v2/`
- `../runs/exp-neighbor-v2-attempt0/`（偏差证据）
- `../runs/exp-neighbor-v2-attempt1/`（本批次 neighbor 最终数据源）

### 文件清单

| 文件 | 内容 |
|---|---|
| [`summary.md`](2026-12-09-v2/summary.md) | 总览、逐实验摘要、分维度统计、偏差与产物说明 |
| [`core-task_results.csv`](2026-12-09-v2/core-task_results.csv) | EXP-CORE 150 条逐任务明细 |
| [`density-task_results.csv`](2026-12-09-v2/density-task_results.csv) | EXP-DENSITY 350 条逐任务明细 |
| [`neighbor-task_results.csv`](2026-12-09-v2/neighbor-task_results.csv) | EXP-NEIGHBOR 380 条逐任务明细 |
| [`tel-core.svg`](2026-12-09-v2/tel-core.svg) | core TEL 分布直方图 |
| [`tel-density.svg`](2026-12-09-v2/tel-density.svg) | density TEL 分布直方图 |
| [`tel-neighbor.svg`](2026-12-09-v2/tel-neighbor.svg) | neighbor TEL 分布直方图 |
| [`neighbor-by-level.svg`](2026-12-09-v2/neighbor-by-level.svg) | neighbor 按压力级箱线图 |

### 偏差与方法说明摘要

1. **neighbor 重试—合并**：attempt0 有 365 条记录，其中 360 条正常成功、5 条尾部 infrastructure `platform_error`；attempt1 为完整干净的 380/380。普通任务按 task_id 成功优先，infrastructure 占位所在 cell 由完整正常任务组覆盖，并做全矩阵覆盖验收。attempt1 本身已覆盖 95/95 cells，因此最终 neighbor 报告直接采用 attempt1，attempt0 仅保留为偏差证据。详见[重试—合并方法论](../../docs/usage/experiments.md#重试合并方法论)。
2. **矩阵勘误**：早期曾按 28 个 profile×level 组合、140 cells 估算；runner 实际合法矩阵为 idle/L0 加 6 类非 idle×L1-L3，共 19 组合，故为 `19×5=95 cells`、`95×4=380 tasks`。
3. **ks-site 重启恢复**：实验期间容器重启一次，按固定 veth/nftables 网络流程恢复，并重建模板；publications 与本地 registry 缓存命中。恢复不等于免验收，仍需 API 与真实链路探针。见[运维指南](../../docs/deploy/ks-site.md#容器重启后的固定恢复流程)。
4. **SLO 说明**：`slo_pass` 不是成功率门禁的同义词。neighbor 346/380、density 149/350 的 SLO 通过数都如实保留；不得删除尾部样本或将 SLO 越线改记为基础设施失败。

EXP-NUMA 不在本批次出图：验证机只有单 NUMA，缺少 local/remote/spread 对照所需硬件和 Guest RAM 放置证据，按规格保留缺口，不伪造。

## M5：EXP-XNEIGHBOR 跨沙箱邻居争抢

M5 在同一宿主机部署 1 个 Victim VM 和 k 个独立 Neighbor VM，邻居先就绪并持续施加 L2 压力，再运行 Victim 的 WL-MIX v2。正式配置为 count=0/1/2/3、cpu/memory_bandwidth/fsync、5 runs、每 cell 3 任务；count=0 基线去重，总计 50 cells / 150 任务。复跑命令见[实验指南](../../docs/usage/experiments.md#m5-exp-xneighbor跨沙箱非对称邻居争抢)。

M5 离线报告新增 `xneighbor` 摘要、`xneighbor_summary.csv` 和 Markdown 汇总表，字段包括邻居数、profile、有效样本数、成功率、P50/P95、`degradation_ratio` 和 `harm_pct`。后者分别报告 P50/P95 相对全部 count=0 共同基线的劣化百分比。没有有效基线时字段为空，不填零。正式 150 任务尚未执行，因此本目录当前没有 M5 正式性能数字；本地 smoke 只用于链路验收，不归档为性能结论。

## 归档规范

一批次一个目录，建议命名为 `YYYY-MM-DD-<标签>/`；同一天已有标签时使用新的语义化标签，不覆盖历史目录。每个目录至少包含：

```text
<批次>/
├── summary.md                    # 配置/平台、样本量、成功率、SLO、统计口径、偏差
├── <experiment>-task_results.csv # 每个已归档实验一份逐任务明细
└── *.svg                         # 有数据支撑的分布/分维度图
```

归档检查清单：

- [ ] `summary.md` 写明批次、平台 release、Bridge/SDK、负载版本、run 来源和生成时间。
- [ ] 每个实验列出 cells、independent_runs、tasks_per_cell 及 density worker 乘数，任务总数可由矩阵复算。
- [ ] 成功率分母包含失败/超时/基础设施异常；`valid`、`quality_pass`、`slo_pass` 分开报告。
- [ ] 分位数附样本量；置信区间记录置信水平、bootstrap 次数和种子；P99 样本不足时不输出。
- [ ] 重试合并、矩阵勘误、站点重启、采集降级、能力缺口和 SLO 越线全部披露。
- [ ] CSV 行数与摘要任务数一致，SVG 只消费相应有效数据；无 NUMA 等能力时明确缺图原因。
- [ ] 不包含凭据三件套内容、敏感环境变量、完整原始 run 或 `.sandbox-bench/` 状态。
- [ ] 使用相对路径互链，原始 run 路径只作为本地溯源信息，不假设新克隆已存在。

新增批次后在本文件顶部追加条目，保持历史报告只读。生成或归档报告不会重新执行实验；需要重建统计时从对应原始 run 离线运行 `analyze`/`report`。
