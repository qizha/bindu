# 实验使用指南

本文以当前 CLI 和 runner 实现为准，解释实验 YAML、命令行契约、正式 run、重试合并和产物。指标与矩阵的设计原因见[架构文档](../design/architecture.md)，站点前置条件见 [ks-site 运维指南](../deploy/ks-site.md)。

## 从零到一次 run

1. 本地配置凭据三件套，启动 `ks-site`、registry、四个模板和 kuasar-e2b bridge。
2. 复制一个最接近目标的实验 YAML，设置**独立 `experiment_id`**；smoke 不得复用正式实验 ID。
3. 根据当前 Host 调整模板绑定、绝对路径、资源池和校准文件。未知字段会报错，不能靠拼写猜测。
4. 执行 `validate`；它只解析和校验，不创建 VM。
5. 新 run 前在 `sandbox-bench/` 下删除 `.sandbox-bench/`，避免旧路由/幂等缓存影响新实验；使用新的 `--run-dir`。
6. 执行 `run`，保留成功或失败的完整目录；然后离线执行 `analyze`/`report`。
7. 正式报告前核对 cell 覆盖、任务数、`validity.json`、成功率和 SLO，不只查看进程是否退出。

README 提供可直接复制的[最小冒烟命令](../../README.md#快速开始最小真实链路冒烟)。

## 实验 YAML 全字段

配置 Schema 为 `v1alpha1`，解析实现见 [`internal/config/types.go`](../../sandbox-bench/internal/config/types.go) 和 [`parse.go`](../../sandbox-bench/internal/config/parse.go)。省略字段会采用代码默认值，但正式实验建议显式写出关键字段。所有路径都是本地路径；凭据只通过文件引用，不能把内容粘贴进 YAML。

### 顶层字段

| 字段 | 含义 |
|---|---|
| `schema_version` | 固定为 `v1alpha1`。 |
| `experiment_id` | 实验身份，参与默认 `run_id`；每次独立 smoke/重试应能清楚区分，禁止覆盖他人结果。 |
| `experiment_types` | 可选的实验类型描述。实际 `run` 由 CLI `--types EXP-CORE,...` 选择。 |
| `seed` | 固定随机种子，默认 42；控制 cell 随机顺序及可复现统计。 |
| `sandbox_platform` | Provider、Bridge、模板、NUMA Domain 和 Observer 配置。 |
| `host_observation` | Host 预留/可用物理核、存储根目录及可信映射要求。 |
| `guest` | Guest Agent 版本、可选认证文件引用和每沙箱内存。 |
| `matrix` | vCPU、密度、M5 邻居数、NUMA、邻居 Profile、压力档位六个维度。 |
| `workload` | 单个工作负载及 SLO/成功率门禁。 |
| `workloads` | 可选工作负载列表；非空时代替单个 `workload` 参与矩阵展开。 |
| `execution` | 正式/smoke、重复轮数、任务数、预热、到达和超时。 |
| `statistics` | 置信水平、bootstrap 和 P99 样本门控。 |
| `collectors` | proc/cgroup/Guest/perf/eBPF 采集开关。 |
| `storage` | 平台默认、shared 或 isolated 存储语义。 |
| `cleanup` | 总是清理及失败时保留策略。 |
| `calibration_files` | 可选的 `L1/L2/L3 → 校准 JSON 路径` 映射；正式非零压力档必需。 |

### `sandbox_platform`

| 字段 | 含义 |
|---|---|
| `default_provider` | Provider 配置名，站点 YAML 使用 `kuasar`。多 Provider 时必须显式指定。 |
| `providers.<name>.type` | 实现类型；默认真实路径为 `kuasar_sandbox`，测试可用 `fake`，可选 `cloud_hypervisor_direct` 不属于默认交付路径。 |
| `providers.<name>.enabled` | 是否启用；默认 Provider 被禁用会在创建前拒绝。 |
| `aggregate_release` | 固定 Kuasar 聚合发布，当前为 `release-v0.2.2`；运行时与 Bridge 返回值核对。 |
| `e2b.mode` | 当前为 `sdk_bridge`。 |
| `e2b.bridge_uds` | Bridge UDS 路径，当前 `/tmp/sandbox-bench-e2b.sock`。 |
| `e2b.api_endpoint` | 公开 E2B API，当前 `http://127.0.0.1:23000`。 |
| `e2b.api_key_file` | 本地 API Key 文件路径；内容不得进入 resolved config、日志或报告。 |
| `e2b.sdk_package` / `sdk_version` | 上游 SDK 包和固定版本，当前 `e2b` / `2.25.1`。 |
| `e2b.timeout_seconds` | Provider/Bridge 控制操作超时常数；不要与 `execution.timeout_seconds` 的每 cell/任务执行预算混淆。 |
| `guest_control.mode` | 当前为 `platform_exec`，通过公开执行通道调用 Guest Agent。 |
| `guest_control.agent_binary` | 模板内 Agent 路径，当前 `/usr/local/bin/sandbox-bench-agent`。 |
| `template_bindings` | 通用规格到预建模板的精确绑定列表。 |
| `template_bindings[].template_id` | 平台模板 ID，如 `sb-bench-2c2048m`。 |
| `template_bindings[].vcpu_count` / `memory_mib` | 请求 vCPU/内存；必须与模板构建规格完全一致，不能偷换档位。 |
| `template_bindings[].guest_agent_version` / `content_hash` | Guest Agent 与逻辑内容绑定；同一对照必须一致。 |
| `template_bindings[].ready` | 声明绑定只使用 READY 模板；真实运行仍需 Create/Probe/Info 验证。 |
| `node_observer.enabled` / `trusted` | 是否启用只读 Node Observer，以及其 Sandbox→Host 映射是否可信。 |
| `node_observer.endpoint` / `token_file` | Observer 入口和本地凭据文件引用；不得打印凭据内容。 |

### `numa_placement` 与 Domain

单 Endpoint 可省略显式 NUMA Domain，矩阵使用 `platform_default`。正式 local/remote/spread 对照需要多 NUMA 硬件、确定性路由和 `guest_memory_verified`，不能用默认放置冒充。

| 字段 | 含义 |
|---|---|
| `numa_placement.mode` | `single_endpoint`、`multi_endpoint` 或可选 `multi_pool`。 |
| `default_domain` | 默认 Placement Domain；默认平台放置为 `platform_default`。 |
| `require_runtime_verification` | 是否要求每 cell 的运行时 NUMA 证据。 |
| `deterministic_route` / `route_verified` | `multi_pool` 的请求→资源池路由是否确定且已验证；二者不足时禁止正式 NUMA 对照。 |
| `domains[]` | Placement Domain 列表。 |
| `domains[].id` / `numa_mode` | Domain 唯一 ID 及 local/remote/spread 语义。 |
| `domains[].scope` | 控制范围，如 `kuasar_instance` 或资源池范围。 |
| `domains[].endpoint_alias` / `api_endpoint` / `api_key_file` | 路由别名、公开 Endpoint 和该 Domain 的本地凭据引用；后续操作必须粘滞到原 Domain。 |
| `domains[].cpu_nodes` / `memory_nodes` | 固定 CPU/内存 NUMA 节点；local 相同，remote 不同，spread 跨多个节点。 |
| `domains[].memory_policy` | local/remote 使用 `bind`，spread 使用 `interleave`。 |
| `domains[].spread_tolerance_percent` | spread 页面分布允许偏差；spread 必须显式配置。 |
| `domains[].unit_dropin` / `unit_dropin_hash` | 部署方管理的 systemd placement 片段及摘要；评测器不修改它。 |
| `domains[].verification` | 该 Domain 的验证级别声明；正式定量结果仍需运行时 Guest RAM 证据。 |
| `domains[].template_bindings` | 可选 Domain 级模板覆盖；即使模板同名，也要逐 Domain 验证资源和内容。 |
| `domains[].node_observer` | 可选 Domain 级 Observer 覆盖，字段同顶层 Observer。 |

### `host_observation` 与 `guest`

| 字段 | 含义 |
|---|---|
| `reserved_cpus` | Host 控制面/预留 CPU 列表，不能纳入被测资源集合。 |
| `available_physical_cpus` | OCR（Overcommit Ratio，超分比）的分母 P；必须是扣除预留后的可用物理核数。缺失时 OCR 标 unavailable，不用逻辑 CPU 数猜测。 |
| `storage_root` | Host 观测/工作数据根目录，也参与校准适用键。 |
| `require_verified_sandbox_mapping` | true 时，创建前必须取得可信 Observer 映射；false 时可 Guest-only 降级，但 Host per-sandbox 指标为 unavailable。正式 NUMA 不适用此豁免。 |
| `guest.agent_version` | 模板绑定使用的 Agent 协议/版本，当前 v1。 |
| `guest.auth_token_file` | 可选 Guest 认证文件引用；只校验路径，不记录内容。 |
| `guest.memory_mib` | 每沙箱请求内存，必须与精确模板绑定一致。 |

### `matrix` 各维度

| 字段 | 含义与实验差异 |
|---|---|
| `vcpu_counts` | 每沙箱 vCPU 档位。EXP-CORE 全部展开；EXP-DENSITY 与密度组合；EXP-NEIGHBOR 固定使用列表第一个档位。 |
| `active_densities` | 活动沙箱数 D。core/neighbor 强制为 1；density 展开所有点，D 个 Measured Worker 全部执行计分任务。 |
| `neighbor_counts` | 仅 EXP-XNEIGHBOR 使用：独立邻居 VM 数 k，允许 0 和正整数，不允许重复。count=0 是不乘 profile/level 的基线；pressured cell 的 `active_density=k+1`。其他实验保持缺省即可。 |
| `numa_modes` | `platform_default`、local、remote、spread。后三者有严格能力和证据门禁。 |
| `neighbor_profiles` | idle、cpu、memory_capacity、memory_bandwidth、metadata_io、data_io、fsync，以及实现支持时的 mixed。core/density 只用 idle。 |
| `pressure_levels` | L0/L1/L2/L3。存在非零档时，idle 只与 L0 组合，非 idle 只与非零档组合；因此当前 neighbor 为 19 个合法组合而非 28 个。 |

即使某实验会忽略或固定一维，原有五个矩阵列表仍必须非空；声明或选择 EXP-XNEIGHBOR 时还要求 `neighbor_counts` 非空。cell 再乘 `independent_runs`，实际 ID 带 `-rNN` 后缀；密度任务数还要乘 D。

### `workload`

| 字段 | 含义 |
|---|---|
| `id` | 内置负载 ID；正式 M4 使用 `WL-MIX`。 |
| `version` | 当前正式为 v2；v1 只用于测试/冒烟。v2 是五阶段固定工作量，不是固定时间盒。 |
| `cache_state` | 当前正式为 hot；缓存语义必须随输入摘要固定。 |
| `content_hash` | 可选的模板/负载逻辑内容绑定值，用于精确 Template Binding。 |
| `slo_ms` | AE2EL SLO，当前正式为 90000 ms。P95 与单任务 `slo_pass` 都使用该口径。 |
| `success_rate_min` | 成功率门禁，当前正式为 0.99；分母含失败、超时和基础设施异常。 |

### `execution` 执行语义

| 字段 | 含义 |
|---|---|
| `mode` | `formal` 会要求非零档校准并启用 `pressure_mismatch` 门控；`smoke` 可放宽校准准入，但结果只能验证功能，不能作为正式性能结论。文件名含 smoke 不会自动改变模式；当前 `exp-core-smoke-m4.yaml` 仍是缩小样本的 `formal` 配置。 |
| `independent_runs` | 每个逻辑维度点的独立重复数，生成 `-r00`、`-r01` 等实际 cells。M4 默认 5。 |
| `tasks_per_cell` | core/neighbor/xneighbor 为每 Victim 的正式任务数；density 为**每个 Measured Worker**的正式任务数，所以每 cell 为 `D×tasks_per_cell`。xneighbor 的 k 个邻居只施压，不增加计分任务。 |
| `warmup_tasks` | 每个 worker 在正式任务前执行的预热数；成功预热不写入正式任务结果，预热失败会使 cell 失败。 |
| `warmup_runs` | 全矩阵前的实验级预热 run 数；每个预热 run 使用一个同构 independent run，写入 `warmup-run-NN/` 并整体排除统计。热态豁免可设 0，但应记录理由。 |
| `arrival` | 到达过程，正式使用 `open_loop`（开环）：后续任务按到达计划启动，不因先前响应变慢而取消。 |
| `arrival_interval_ms` | 同一 worker 相邻任务启动之间的额外间隔；0 表示不添加等待。正式站点配置为 10 ms。 |
| `randomize_cell_order` | true 时按固定 `seed` 打乱实际 cells，降低热机/时间漂移。 |
| `timeout_seconds` | 每 cell 的 context 超时，并传递给 Guest/Bridge 的执行 deadline；必须大于工作负载自身上限并留平台余量。M4 默认 600，正式站点配置为 3600。 |

### `statistics`、采集、存储与清理

| 字段 | 含义 |
|---|---|
| `statistics.confidence_level` | bootstrap 置信水平，正式为 0.95，必须在 (0,1) 内。 |
| `statistics.bootstrap_samples` | 正式统计的重采样次数，配置为 2000；归档报告应记录实际生成参数和固定种子。 |
| `statistics.report_p99` | 是否报告 P99；默认 false。 |
| `statistics.min_p99_samples` | P99 最小样本量，至少 100；不足时不可用，不能补点。 |
| `collectors.proc` / `cgroup` / `guest` | 对应 Host proc、cgroup、Guest 采集开关，默认 true。 |
| `collectors.perf` / `ebpf` | 可选增强采集，默认 `auto`；不支持时标记 unsupported，不生成零值。 |
| `storage.mode` | `platform_default`、shared、isolated。默认只表示沿用平台设置，不能冒充已验证 shared/isolated。 |
| `cleanup.always` | run 后始终执行沙箱清理。 |
| `cleanup.keep_on_failure` | 失败时是否保留特定工作产物用于诊断；不能据此跳过平台资源回收或删除失败记录。 |
| `calibration_files.<level>` | 指定压力档的校准 JSON；多档可指向同一包含全部档位的文件。 |

## CLI 命令

在 `sandbox-bench/` 构建：

```bash
cd /path/to/bindu/sandbox-bench
go build -o /tmp/sandbox-bench ./cmd/sandbox-bench
```

| 命令 | 作用与必要参数 |
|---|---|
| `/tmp/sandbox-bench capabilities --provider kuasar_sandbox` | 只读查询 Provider 能力和版本。 |
| `/tmp/sandbox-bench validate --experiment <yaml>` | 解析、未知字段/矩阵/校准准入校验；不创建沙箱。 |
| `/tmp/sandbox-bench calibrate --experiment <yaml> --output <json>` | 在真实 Provider 上执行压力校准并保存文件；需要维护窗口。 |
| `/tmp/sandbox-bench run --experiment <yaml> --types EXP-CORE --run-dir <dir>` | 执行实验；`--types` 可逗号分隔 CORE/DENSITY/NEIGHBOR/XNEIGHBOR；可选 `--state` 指定路由目录。 |
| `/tmp/sandbox-bench analyze --run <dir>` | 读取 `task_results.jsonl`，写 `analysis.json` 并输出摘要。 |
| `/tmp/sandbox-bench report --run <dir> --output <dir>` | 离线生成统计、CSV/JSON 和有数据支撑的图；省略 `--output` 时写 `<run>/report`。 |
| `/tmp/sandbox-bench clean --run <dir>` | 清理 run 下 `tmp/artifacts/calibrate-work` 等本地临时目录，保留原始结果；平台沙箱清理由 runner 负责。 |

### runner 失败与落盘契约

- 参数/配置错误通常返回码 2；Provider、任务或清理失败返回码 1。
- 任一任务 `success=false`、`quality_pass=false` 或 `pressure_mismatch` 时，run 最终返回码 **1**，stderr 包含：

  ```text
  N tasks failed; partial results saved in <run_dir>
  ```

- `task_results.jsonl` 和 `metric_samples.jsonl` **逐 cell 追加**，所以失败后仍有已完成的原始结果。
- `manifest.json`、`inventory.jsonl`、`experiment.resolved.yaml`、`validity.json` 和 `events.jsonl` 在 run 收尾才写。进程被强杀时它们可能不存在或不完整，不能据此把 run 当成功。
- 即使返回 1，CLI 仍尽可能输出 `run_dir=... tasks=... cleanup_errors=...`。不要重跑覆盖同一目录，也不要删除失败行。

## 正式 M4 v2 配置与复跑

M4 定位：EXP-CORE 是核数柔性，EXP-DENSITY 是同机对称密度争抢，EXP-NEIGHBOR 是**单沙箱资源柔性/箱内共驻压力**。EXP-NEIGHBOR 的 Neighbor 是受害者 VM 内的后台压力进程，不得称为跨沙箱争抢；该正名不改历史配置、数据或报告数字。跨 VM 非对称争抢由下文 M5 承担。

入库定义：

- [`exp-core-formal.yaml`](../../deploy/ks-site/exp-core-formal.yaml)：1/2/4 vCPU，5 runs，每 cell 10 任务，1 个实验级预热 run。
- [`exp-density-formal.yaml`](../../deploy/ks-site/exp-density-formal.yaml)：D=1/2/4，5 runs，每 worker 10 任务，P=4。
- [`exp-neighbor-formal.yaml`](../../deploy/ks-site/exp-neighbor-formal.yaml)：2 vCPU，19 组合，5 runs，每 cell 4 任务，引用本地校准文件。

以下命令先生成适配当前仓库路径的临时配置，再分别运行。前置是站点、Bridge、模板和凭据均已验收；正式实验会长时间独占 Host，不要在共享测量机上并发执行。

```bash
export BINDU_ROOT="$PWD"             # 从实际仓库根目录执行
test -d "$BINDU_ROOT/sandbox-bench"
cd "$BINDU_ROOT"
python3 - <<'PY'
import os
from pathlib import Path
root = Path(os.environ["BINDU_ROOT"])
for experiment in ("core", "density", "neighbor"):
    source = root / f"deploy/ks-site/exp-{experiment}-formal.yaml"
    target = Path(f"/tmp/exp-{experiment}-formal.yaml")
    target.write_text(source.read_text().replace("/home/qi/projects/bindu", str(root)))
    print(target)
PY

cd "$BINDU_ROOT/sandbox-bench"
go build -o /tmp/sandbox-bench ./cmd/sandbox-bench
for kind in core density neighbor; do
  /tmp/sandbox-bench validate --experiment "/tmp/exp-${kind}-formal.yaml"
done

# EXP-CORE：150 个正式任务，另有预热。
rm -rf .sandbox-bench
CORE_RUN="runs/exp-core-v2-$(date +%Y%m%d-%H%M%S)"
/tmp/sandbox-bench run --experiment /tmp/exp-core-formal.yaml \
  --types EXP-CORE --run-dir "$CORE_RUN"
/tmp/sandbox-bench report --run "$CORE_RUN" --output "$CORE_RUN/report"

# EXP-DENSITY：350 个正式任务；只有前一实验无故障且资源清理完成才继续。
rm -rf .sandbox-bench
DENSITY_RUN="runs/exp-density-v2-$(date +%Y%m%d-%H%M%S)"
/tmp/sandbox-bench run --experiment /tmp/exp-density-formal.yaml \
  --types EXP-DENSITY --run-dir "$DENSITY_RUN"
/tmp/sandbox-bench report --run "$DENSITY_RUN" --output "$DENSITY_RUN/report"

# EXP-NEIGHBOR：380 个正式任务；使用独立 attempt 目录。
rm -rf .sandbox-bench
NEIGHBOR_RUN="runs/exp-neighbor-v2-attempt$(date +%Y%m%d-%H%M%S)"
/tmp/sandbox-bench run --experiment /tmp/exp-neighbor-formal.yaml \
  --types EXP-NEIGHBOR --run-dir "$NEIGHBOR_RUN"
/tmp/sandbox-bench report --run "$NEIGHBOR_RUN" --output "$NEIGHBOR_RUN/report"
```

任一实验返回 1 时停止后续正式实验并检查现场；不要为追求成功率直接反复重跑。连续失败保护见[协作规范](contributing.md)。

## M5 EXP-XNEIGHBOR：跨沙箱非对称邻居争抢

### 设计动机与执行契约

M4 EXP-NEIGHBOR 把压力进程放在受害者沙箱内，测量单沙箱超配与资源柔性；M5 将每个压力进程放进独立 VM，用于量化同宿主机跨 VM 争抢。每个 pressured cell 包含 1 个 Victim 和 k 个 Neighbor，所有沙箱使用同一 2c/2048m READY 模板。controller 依次创建并 Probe 邻居、启动对应 profile 的校准压力，确认状态为 running 且取得首帧 measured 指标后，才创建并 Probe Victim。Victim 顺序执行 `warmup_tasks + tasks_per_cell` 个 WL-MIX v2 任务，邻居全程施压。

任一邻居创建、Probe、压力就绪、Victim 或任务失败都会生成失败结果；所有已创建沙箱均 Delete，Delete 失败时 ForceCleanup。退出时先停止邻居压力再删除沙箱，`cleanup_errors=0` 才是干净 run。manifest 记录全部 `k+1` 个不同 sandbox ID；邻居首帧指标按 `sandbox_id` 写入 `metric_samples.jsonl`，计分 `TaskResult` 记录 `experiment_type=xneighbor`、`neighbor_count=k`、`active_density=k+1`、profile 和 pressure level。

### 正式矩阵、伤害指标与复跑

[`exp-xneighbor-formal.yaml`](../../deploy/ks-site/exp-xneighbor-formal.yaml) 固定 vCPU=2、L2、5 runs、每 cell 3 个计分任务和 2 个任务级预热：

- count=0：1 个基线点 ×5=5 cells / 15 任务，不乘 profile；
- count=1/2/3：3 counts ×3 profiles（cpu、memory_bandwidth、fsync）×5=45 cells / 135 任务；
- 合计 **50 cells / 150 任务**，目标约 3 小时。count=3 时总共 4 VM×2=8 vCPU；可在列表另加 4 做 10 vCPU 超配实验，但不属于当前正式矩阵。

报告按 workload/vCPU/NUMA/存储范围汇集全部 count=0 有效 Victim 样本作为基线，不区分 pressured profile。对每个 count/profile 点：

```text
degradation_ratio = P50 / baseline_P50
harm_pct.p50_pct  = (P50 - baseline_P50) / baseline_P50 × 100%
harm_pct.p95_pct  = (P95 - baseline_P95) / baseline_P95 × 100%
```

P50/P95 只使用 valid、success、quality_pass 的 Victim；成功率分母保留失败任务。没有基线或有效样本时衍生字段为空，不填零。`summary.json`/`analysis.json` 的 `xneighbor`、报告目录的 `xneighbor_summary.csv` 和 `report.md` 均包含这些结果。

以下均为本地命令，不需要代理。正式实验会长时间占用 Host，必须先确认集群空闲，并且不要与烟测或其他实验并发：

```bash
cd /home/qi/projects/bindu/sandbox-bench
mkdir -p /tmp/m5-formal-bin
go build -o /tmp/m5-formal-bin/sandbox-bench ./cmd/sandbox-bench
/tmp/m5-formal-bin/sandbox-bench validate \
  --experiment /home/qi/projects/bindu/deploy/ks-site/exp-xneighbor-formal.yaml
/tmp/m5-formal-bin/sandbox-bench run \
  --experiment /home/qi/projects/bindu/deploy/ks-site/exp-xneighbor-formal.yaml \
  --types EXP-XNEIGHBOR \
  --state /tmp/m5-formal-state \
  --run-dir runs/exp-xneighbor-formal-m5
/tmp/m5-formal-bin/sandbox-bench report \
  --run runs/exp-xneighbor-formal-m5 \
  --output runs/exp-xneighbor-formal-m5/report
```

### 最小真实环境烟测

[`exp-xneighbor-smoke.yaml`](../../deploy/ks-site/exp-xneighbor-smoke.yaml) 只含 count=0/2、cpu、1 run、每 cell 1 任务、无任务级预热，共 2 cells / 2 任务。它只验证真实链路和跨沙箱编排，不产生正式性能结论：

```bash
cd /home/qi/projects/bindu/sandbox-bench
mkdir -p /tmp/m5-smoke-bin
go build -o /tmp/m5-smoke-bin/sandbox-bench ./cmd/sandbox-bench
/tmp/m5-smoke-bin/sandbox-bench run \
  --experiment /home/qi/projects/bindu/deploy/ks-site/exp-xneighbor-smoke.yaml \
  --types EXP-XNEIGHBOR \
  --state /tmp/m5-smoke-state \
  --run-dir runs/exp-xneighbor-smoke-m5
```

验收要求 rc=0、两任务均 success/quality_pass/valid、cleanup_errors=0；pressured cell 的 manifest 必须有 1 个 Victim 和 2 个 Neighbor，三个 sandbox ID 互不相同，且两个邻居均有首帧压力指标。保留 `runs/exp-xneighbor-smoke-m5/` 供复核。

## 重试—合并方法论

重试用于处理基础设施尾故障，不能用于删除真实慢任务、质量失败或 SLO 越线。

1. **保留每个 attempt**：使用独立 `run_dir`；同一重试组保持相同 `experiment_id` 和配置，原始 JSONL 永不覆盖。
2. **每个 attempt 都执行随机序全矩阵**：保持相同 seed、resolved config、负载、模板、SLO 和校准键；不能只挑选缺失/有利 cell，也不能更改压力档后混合。
3. **普通任务按 `task_id` 合并，成功优先**：同一 ID 同时有失败和成功时，保留 `valid && success && quality_pass` 的记录；同一 ID 多次成功时采用预先声明的确定性顺序（例如完整 attempt 中较晚者），并记录规则。SLO=false 的成功记录仍是成功记录，不能为了 SLO 再挑一次。
4. **基础设施占位按 cell 验收**：创建/Probe 失败只生成 `<cell>-infrastructure`，不会产生该 cell 的正常 `<cell>-task-NNNN` ID。后续完整 attempt 的正常任务必须整组覆盖这个 cell；不能把 infrastructure 占位当额外任务做机械字符串并集。
5. **覆盖率判定先于统计**：从 YAML 重新推导预期 cells、每 cell worker/task 数；检查唯一 task_id、预期正常任务 ID、95/95 等 cell 覆盖、无遗留失败占位、无预热混入。density 还必须核对每个 worker。
6. **披露偏差**：报告列出各 attempt、错误类别、合并规则、最终来源和覆盖率。合并不能修改原始 run，也不能把基础设施失败从历史中抹去。

### neighbor attempt0/attempt1 实例

| attempt | 原始记录 | 状态 |
|---|---:|---|
| `runs/exp-neighbor-v2-attempt0` | 365 条：360 条正常成功任务 + 5 条 `platform_error` infrastructure 占位 | 触及 95 cells，但 5 cells 没有正常任务，完整矩阵还缺 20 条正常任务 |
| `runs/exp-neighbor-v2-attempt1` | 380 条正常任务，380/380 success | 95/95 cells、每 cell 4 任务，完整干净 |

attempt0 的 360 个正常 task_id 与 attempt1 重合；5 个失败 cell 在 attempt1 中各产生 4 个正常 task_id。按“普通 task_id 成功优先、失败 cell 由完整正常任务组覆盖、全矩阵覆盖率验收”的规则，最终结果等于 **直接采用 attempt1 的 380 条**。2026-12-09-v2 报告正是以 attempt1 为 neighbor 数据源，同时保留 attempt0 作为偏差证据；不能将 5 个 infrastructure 占位额外计入最终 380。

## 产物与归档

| 位置 | 是否入库 | 内容与用途 |
|---|---|---|
| `sandbox-bench/runs/<run>/` | 否，gitignored | 原始 `task_results.jsonl`、`metric_samples.jsonl`、manifest、Inventory、resolved config、capabilities、validity、events 和离线报告；是审计与再分析事实源。 |
| `sandbox-bench/runs/<run>/warmup-run-NN/` | 否 | 实验级预热的同构产物，`warmup_run=true`，不进入正式统计。 |
| `sandbox-bench/.sandbox-bench/` | 否，gitignored | 本地 adapter CreateIntent/Handle 路由和幂等状态；新 run 前按规程清理。 |
| `sandbox-bench/reports/<批次>/` | 是 | 审查后的 `summary.md`、逐任务 CSV、SVG 图和偏差说明；保持轻量可评审。 |

`runs/` 和 `.sandbox-bench/` 是可再生产物，但“可再生”不等于可以随便删除唯一失败现场。归档报告后仍需按团队数据保留策略保存原始 run；新克隆仓库没有 runs/ 时，只能通过复跑生成，不能从报告 CSV 反推完整 manifest、事件或指标。

历史批次和文件命名见[报告索引](../../sandbox-bench/reports/README.md)。
