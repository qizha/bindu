# 系统设计

本文描述当前代码实现的评测链路、测量口径和实验模型。顶层需求见[开发规格说明书](../../Agent沙箱资源消费模式评测系统_TDD开发规格说明书.md)，需求与测试的对应关系见 [TRACEBILITY](../../sandbox-bench/TRACEBILITY.md)。

## 组件链路

```mermaid
flowchart LR
    subgraph Host["宿主机：评测控制面"]
        CLI["sandbox-bench CLI<br/>run / analyze / report"]
        CR["controller / runner<br/>矩阵、编排、预热、清理"]
        PA["kuasar platform adapter<br/>SandboxPlatform SPI"]
        BR["kuasar-e2b bridge<br/>Python 长驻进程"]
        SDK["上游 e2b==2.25.1 SDK"]
        RPT["analyze / report<br/>离线统计与图表"]
        CLI --> CR --> PA
        PA -->|"UDS /tmp/sandbox-bench-e2b.sock<br/>换行分隔 JSON-RPC 2.0"| BR --> SDK
        CR --> RPT
    end
    subgraph Site["Docker 容器：ks-site"]
        API["E2B API :3000"]
        NC["node-conductor<br/>runner / builder pools"]
        VM["沙箱实例与 VMM"]
        GA["Guest Agent<br/>/usr/local/bin/sandbox-bench-agent"]
        API --> NC --> VM --> GA
    end
    SDK -->|"HTTP 127.0.0.1:23000 → :3000"| API
    GA -->|"单调时钟任务结果、指标、交付物摘要"| CR
```

关键边界：

1. CLI 解析实验 YAML，controller/runner 展开 cell、创建角色、执行预热和正式任务，并在结束后清理资源。
2. controller 只调用通用 SandboxPlatform SPI；Kuasar 特有逻辑只存在于 [`internal/platform/kuasar/`](../../sandbox-bench/internal/platform/kuasar/)。不直接调用 Cloud Hypervisor 或 `sandbox-ctl`。
3. kuasar-e2b bridge 是单个长期驻留的 Python 进程，使用未修改的上游 E2B SDK。传输为 UDS 上的换行分隔 JSON-RPC 2.0，协议版本 `v1alpha1`，socket 权限 `0600`；完整契约见 [PROTOCOL.md](../../sandbox-bench/bridge/kuasar_e2b/PROTOCOL.md)。
4. Bridge 按 `(provider_key, placement_domain_id)` 池化客户端，同一 Handle 的操作串行化；后续生命周期操作粘滞到原 Domain，不能回退到默认 Endpoint。
5. `Sandbox.create` 返回不代表 Guest 可执行命令。adapter 必须通过平台执行通道调用 Guest Agent Probe，Probe 成功后才就绪。
6. Bridge 的 `exec.duration_ms` 只表示 Bridge/SDK 控制面耗时，绝不是 Guest TEL。

## 执行与测量管线

一次 run 的顺序如下：

1. **准入与展开**：校验 YAML、release、SDK、精确模板绑定、校准文件、NUMA/存储能力；生成 `run_id`、`cell_id`、`task_id`。
2. **实验级预热**：`warmup_runs > 0` 时先执行同构的一个 independent run，写入 `warmup-run-NN/`，标记 `warmup_run=true`，不进入正式统计。
3. **沙箱就绪**：为 cell/worker 创建沙箱并 Probe，测量 TTI；查询实际 vCPU、内存和模板信息，写入 Inventory。
4. **邻居与任务级预热**：非 idle cell 启动经校准的邻居；每个 worker 先执行 `warmup_tasks`，这些任务不进入正式 `task_results.jsonl`。
5. **正式任务**：M1–M4 按到达间隔开环启动任务，density cell 中 D 个 Measured Worker 并发，每个都执行正式任务；neighbor 中只有 Victim 计入结果。M5 xneighbor 则在同一 Victim 上依次执行预热和正式任务，邻居压力全程保活。
6. **逐 cell 落盘**：每个 cell 完成后追加 `task_results.jsonl` 和 `metric_samples.jsonl`。失败、超时、质量失败、压力失配和基础设施异常均保留。
7. **run 收尾**：所有 cell 结束后写 `manifest.json`、`inventory.jsonl`、`experiment.resolved.yaml`、`validity.json` 和 `events.jsonl`，再返回最终错误状态。
8. **离线分析**：`analyze`/`report` 只读取原始结果，计算 P50/P95、可选 P99、bootstrap 置信区间、SLO Goodput、有效密度和劣化率；不会重跑实验，也不对缺失点插值。

M5 `EXP-XNEIGHBOR` 使用独立 `runXNeighborCell`：依次创建并 Probe k 个 Role=neighbor 的独立沙箱，对每个启动经校准的压力，确认 `running` 和首帧有效指标后才创建 Role=victim 的沙箱。受害者 TTI 仍按 Create→Probe 计时。任一阶段失败都会保留失败结果并清理全部已创建沙箱；正常或失败退出都先停邻居压力，再 Delete（失败时 ForceCleanup）受害者和邻居。邻居首帧指标带各自 `sandbox_id` 写入 `metric_samples.jsonl`，全部沙箱写入 manifest。

原始数据模型见 [`internal/domain/types.go`](../../sandbox-bench/internal/domain/types.go)，通用编排见 [`internal/controller/runner.go`](../../sandbox-bench/internal/controller/runner.go)，M5 独立路径见 [`internal/controller/xneighbor.go`](../../sandbox-bench/internal/controller/xneighbor.go)。

## 指标定义与分解

| 字段 | 全称与含义 | 起点 → 终点 | 当前 WL-MIX v2 口径 |
|---|---|---|---|
| `tti_ms` | TTI（Time To Interactive，沙箱可交互时间） | 规范口径为沙箱创建/启动调用 → Guest 内首条 Probe 成功 | 每个沙箱一次并复制到其任务记录，不计入后续单任务 AE2EL；当前 runner 在 Create 调用前开始计时，Probe 完成后停止，落盘值覆盖 Create→Probe 全段 |
| `harness_ms` | 测试支架初始化时间 | 任务提交后 → 模型回放/工具阶段可开始 | 当前合成路径为 0 |
| `model_replay_ms` | 固定模型输出/等待的回放时间 | 模型回放开始 → 工具阶段开始 | 当前不依赖真实大模型，该值为 0 |
| `tel_ms` | TEL（工具调用时延：从调用发起到结果可供后续阶段使用） | Guest Agent 开始固定工作负载 → 五阶段和交付物完成、结果可用 | 由 Guest Agent 单调时钟测量；不能用 SDK `exec.duration_ms` 替代 |
| `ae2el_ms` | AE2EL（Agent End-to-End Latency，Agent 端到端时延） | 完整任务提交 → 最终结果及声明交付物可用 | 当前满足 `ae2el_ms = harness_ms + model_replay_ms + tel_ms`，因此本批次 AE2EL=TEL |

WL-MIX v2 的工具阶段固定为 `cpu_serial → memory → metadata_io → data_io → persistence`。每阶段另有 `workload.phase_duration_ms` 指标和 `phase` 标签，用于解释 TEL 内部构成；固定工作量意味着干扰增大时完成时间可以变长，而不是按时间盒提前停止。

所有持续时间由单调时钟计算。跨 Host/Guest 时间戳只做区间关联，不能假设两个时钟完全同步。指标样本必须带 `quality`；`unavailable` 或 `unsupported` 不得转成 0，也不得用于伪造定量结论。

## 有效性、质量与 SLO

SLO（Service Level Objective，服务级目标）与“任务是否成功”是不同门禁。

| 判据 | 定义与用途 |
|---|---|
| `success` | 平台调用和 Guest 工作负载执行成功。超时、创建失败、Probe 失败等均为 false，并保留错误类别。 |
| `quality_pass` | 固定输入、校验和及交付物质量校验通过。成功但质量不合格仍不是有效成功任务。 |
| `valid` | 任务核心数据可用于定量分析；质量失败、执行失败或正式邻居压力 `pressure_mismatch` 等会使其无效。可选采集缺失可标记 `degraded`，不能填零。 |
| `slo_pass` | runner 按 `success && quality_pass && ae2el_ms <= workload.slo_ms` 计算；报告的 Goodput 还要求任务 `valid`。SLO 超时不等于执行失败。 |
| `success_rate_min` | 成功率下限，正式配置为 **0.99**。`success_rate = (success && quality_pass 的任务数) / submitted_task_count`，分母包含失败、超时和基础设施异常。 |

因此，成功率 1.000 不代表全部任务满足 SLO。2026-12-09-v2 中 neighbor 的 `slo_pass` 为 346/380，density 为 149/350，但两者成功率门禁都通过；报告必须分别呈现，不得用成功率掩盖尾部越线。

run 级 `validity.json` 还要求无失败任务、无清理错误且 Inventory 写入成功。分位数只消费有效成功样本，但成功率分母不能因此剔除失败。SLO Goodput 定义为测量窗口内 `slo_pass` 任务数除以窗口秒数；density 的有效密度 `D_SLO` 是同时满足成功率下限和 P95 SLO 的最大 D。

## 实验矩阵模型

一个**逻辑维度点**由实验类型涉及的维度组成：

- 通用：vCPU、NUMA、工作负载；
- density：再乘活动密度 D；
- neighbor：固定首个 vCPU 档位，再展开合法 `neighbor_profile × pressure_level` 组合；这是**单沙箱资源柔性/箱内共驻压力**，干扰进程与 Victim 位于同一沙箱；
- xneighbor：展开 `neighbor_count × neighbor_profile × pressure_level`，但 count=0 只产生一个 idle/L0 基线点；每个 pressured cell 是同一宿主机上的 1 个 Victim VM 加 k 个 Neighbor VM，测**跨沙箱非对称邻居争抢**。

每个逻辑点再乘 `independent_runs`，形成带 `-rNN` 后缀的实际 cell，再为每个 cell/worker 生成 `tasks_per_cell` 个任务。`randomize_cell_order: true` 使用固定 `seed` 打乱实际 cell 的执行顺序，降低时间和热态漂移；相同配置与种子可复现顺序。

```text
core 任务数    = vCPU 点数 × NUMA 数 × workload 数 × independent_runs × tasks_per_cell
density 任务数 = Σ(每个 density cell 的 D × tasks_per_cell)
neighbor 任务数 = 合法 profile×level 组合数 × NUMA 数 × workload 数
                 × independent_runs × tasks_per_cell
xneighbor 任务数 = (1 + Σ非零 count 点的 profile×level 组合数) × NUMA 数 × workload 数
                   × independent_runs × tasks_per_cell
```

neighbor 的合法组合不是简单笛卡尔积：存在非零档位时，`idle` 只配 `L0`，非 idle 只配 `L1/L2/L3`。本批次为 `1 + 6×3 = 19` 个组合，故 `19×5=95 cells`、`95×4=380 tasks`。

M4 v2 的实际拆分：

| 实验 | 实际 cells | 每 cell 正式任务 | 总任务 |
|---|---:|---:|---:|
| core | 3 vCPU × 5 runs = 15 | 10 | 150 |
| density | 3 D × 5 runs = 15 | D=1/2/4 时分别为 10/20/40 | 50+100+200=350 |
| neighbor | 19 组合 × 5 runs = 95 | 4 | 380 |

M4 定位正名：core=核数柔性，density=同机对称密度争抢，neighbor=单沙箱资源柔性/箱内共驻压力。该说明不改变 M4 历史数据、任务 ID 或报告数字。

M5 正式矩阵为 count=0 的 1×5=5 cells，加上 count=1/2/3 × 3 profiles × 5 runs=45 cells，共 50 cells；每 cell 仅 Victim 执行 3 个计分任务，合计 150 任务。邻居数不额外乘 Victim 任务数。

## 报告与可追溯性

`manifest.json` 固定工具、负载、Provider、平台 release、SDK、resolved config 摘要、沙箱资源和时间窗口；逐任务 JSONL 固定 cell/task、模板、角色、输入与交付物摘要、时延和有效性。报告只能从二者及指标样本生成。

核心图的输入有过滤契约：core 只用 D=1、无邻居 Victim；density 只用 Measured Worker，Neighbor 不计 Goodput；neighbor 劣化以同 independent run 块内 idle 为基线；xneighbor 按 count/profile 汇总有效 Victim，并以相同负载、vCPU、NUMA、存储范围内所有 count=0 样本为共同基线，输出 P50 比值及 P50/P95 伤害百分比；NUMA 只用 `numa_mode_actual=local` 且达到 `guest_memory_verified` 的基线。单 NUMA 或证据不足时保留缺口，不用 `platform_default` 冒充 local/remote/spread。

完整使用与重试合并流程见[实验使用指南](../usage/experiments.md)，部署恢复见 [ks-site 运维指南](../deploy/ks-site.md)。
