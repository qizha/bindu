# bindu

bindu 是基于 Kuasar Sandbox 的 Agent 沙箱资源消费模式评测仓库：用固定工作负载和可复现实验矩阵，测量虚拟中央处理器（vCPU）规格、活动密度、邻居干扰及非统一内存访问（NUMA）布局对任务时延的影响。

## 当前能力：M4 v2 正式实验与 M5 跨沙箱争抢

M4 的三个资源实验定位分别为：EXP-CORE 测核数柔性，EXP-DENSITY 测同机对称密度争抢，EXP-NEIGHBOR 测**单沙箱资源柔性（箱内共驻压力）**。EXP-NEIGHBOR 的干扰进程运行在受害者沙箱内部，不是跨 VM 邻居实验；以下历史数据、代码标识和报告数字保持不变。

以下数据来自 [2026-12-09-v2 正式报告](sandbox-bench/reports/2026-12-09-v2/summary.md)。TEL（工具调用时延：从调用发起到结果可供后续阶段使用）的 P50/P95 分别表示第 50/95 百分位数；成功率分母包含基础设施失败。三个已执行实验的成功率均为 **1.000**，达到 `success_rate_min: 0.99` 门禁。

| 实验 | 已验证矩阵与样本拆分 | 正式任务 | 成功率 | TEL P50 / P95 | 状态 |
|---|---|---:|---:|---:|---|
| EXP-CORE | 3 个 vCPU 点（1/2/4）× 5 independent runs = 15 cells；每 cell 10 任务，每核数 50 任务 | 150/150 | 1.000 | 65.7 s / 73.7 s | 已完成 M4 v2 |
| EXP-DENSITY | 3 个密度点 D=1/2/4 × 5 independent runs = 15 cells；每 cell 的每个 worker 执行 10 任务，故各点分别为 50/100/200 任务 | 350/350 | 1.000 | 104.9 s / 120.4 s | 已完成 M4 v2；`D_SLO=2` |
| EXP-NEIGHBOR | 19 个 profile×level 组合 × 5 independent runs = 95 cells；每 cell 4 任务，95/95 cells 全覆盖 | 380/380 | 1.000 | 85.0 s / 91.3 s | 已完成 M4 v2；单沙箱资源柔性，采用完整干净的 attempt1 |
| EXP-NUMA | local/remote/spread 需要多 NUMA 节点及运行时放置证据 | — | — | — | 当前验证机为单 NUMA，存在硬件缺口；按规格不伪造数据或图 |

正式负载为 WL-MIX v2，依次执行 CPU 串行、内存、元数据 I/O、数据 I/O、持久化五个固定工作量阶段。不同实验的 `tasks_per_cell` 和密度 worker 数不同，不能套用一个统一的“每 cell 任务数”。

### M5：EXP-XNEIGHBOR 跨沙箱非对称邻居争抢

M5 在同一宿主机先创建 k 个独立邻居沙箱并确认 L2 压力已运行，再创建 1 个受害者沙箱执行 WL-MIX v2。正式配置 [`exp-xneighbor-formal.yaml`](deploy/ks-site/exp-xneighbor-formal.yaml) 使用 2c/2048m、`neighbor_counts=[0,1,2,3]`、CPU/内存带宽/fsync 三种压力、5 runs、每 cell 3 任务；count=0 基线不乘 profile，共 **50 cells / 150 任务**，目标约 3 小时。配置列表也可加入 count=4 以测试 10 vCPU 超配，但当前正式矩阵不执行该点。

报告以所有 count=0 有效受害者样本为共同基线，输出 `degradation_ratio = P50 / baseline_P50`，以及 `harm_pct.p50_pct = (P50-baseline_P50)/baseline_P50×100%` 和同口径的 P95 伤害百分比。完整执行语义和复跑命令见[实验指南](docs/usage/experiments.md#m5-exp-xneighbor跨沙箱非对称邻居争抢)。

## 仓库结构

```text
bindu/
├── README.md                         # 项目入口与最小冒烟路径
├── Agent沙箱资源消费模式评测系统_TDD开发规格说明书.md
│                                     # 顶层需求、有效性与验收规格
├── docs/
│   ├── design/architecture.md        # 组件、指标、矩阵和有效性
│   ├── deploy/ks-site.md             # 站点部署、恢复和探针
│   └── usage/
│       ├── experiments.md            # YAML、CLI、重试合并与产物
│       └── contributing.md           # 多人/多 agent 协作约束
├── sandbox-bench/                    # 评测系统本体（Go 1.22）
│   ├── cmd/sandbox-bench/            # CLI 与 Guest Agent 入口
│   ├── internal/                     # controller、platform、workload、report 等
│   ├── bridge/kuasar_e2b/            # Python E2B SDK Bridge（UDS、协议与测试）
│   ├── tests/                        # fixtures 与真实环境 E2E 测试
│   ├── reports/                      # 入库的精简历史报告；见 reports/README.md
│   ├── runs/                         # 本地原始 run，gitignored，可复跑再生
│   └── .sandbox-bench/               # 本地适配器路由/幂等缓存，gitignored
└── deploy/ks-site/                   # ks-site 配置、实验 YAML、L1-L3 校准文件
    ├── exp-*-formal.yaml
    ├── exp-core-smoke-m4.yaml
    ├── calibration.json
    └── node-conductor/               # 站点 API、资源池和构建配置
```

### 上游目录出处

以下 11 个组件目录都是 `https://github.com/kuasar-sandbox/<目录名>.git` 的独立 clone，有自己的 Git 元数据，已由顶层 `.gitignore` 排除，**不属于本仓库交付，也不得为本项目修改**。`.github/` 同样是独立 clone 的组织社区文件，不在交付范围内。

| 本地目录 | 出处/用途 |
|---|---|
| `kuasar-sandbox/` | `kuasar-sandbox/kuasar-sandbox`，平台聚合发布与部署文档 |
| `sandboxer/` | `kuasar-sandbox/sandboxer`，沙箱运行时 |
| `orchestrator/` | `kuasar-sandbox/orchestrator`，编排组件 |
| `connector/` | `kuasar-sandbox/connector`，网络连接组件 |
| `accelerator/` | `kuasar-sandbox/accelerator`，加速组件 |
| `guest-runtime/` | `kuasar-sandbox/guest-runtime`，Guest 运行时 |
| `cloud-hypervisor/` | `kuasar-sandbox/cloud-hypervisor`，虚拟机监视器相关源码 |
| `linux/` | `kuasar-sandbox/linux`，内核源码 |
| `erofs-utils/` | `kuasar-sandbox/erofs-utils`，EROFS 工具 |
| `go-erofs/` | `kuasar-sandbox/go-erofs`，EROFS Go 库 |
| `rocksdb/` | `kuasar-sandbox/rocksdb`，存储依赖 |

本仓库只通过 SandboxPlatform SPI（Service Provider Interface，服务提供者接口）和公开 E2B API 与平台交互；不得绕过适配器直接操作 Cloud Hypervisor、`sandbox-ctl` 或平台私有状态。

## 快速开始：最小真实链路冒烟

目标配置是 [`deploy/ks-site/exp-core-smoke-m4.yaml`](deploy/ks-site/exp-core-smoke-m4.yaml)：3 个 vCPU cells、1 个 independent run、每 cell 2 个正式任务，另有任务级预热。它只验证真实链路，**不产生正式性能结论**；该文件当前仍显式使用 `execution.mode: formal`，字段语义见[实验指南](docs/usage/experiments.md#execution-执行语义)。

前置条件：

1. 按 [ks-site 部署运维指南](docs/deploy/ks-site.md)启动 `ks-site`、本地 registry、四个模板和 kuasar-e2b bridge；Bridge 的 Unix Domain Socket（UDS，Unix 域套接字）为 `/tmp/sandbox-bench-e2b.sock`。
2. 本机已安装 Go 1.22.2 或兼容的 Go 1.22 工具链、Python 3、Docker、`curl`。
3. `deploy/ks-site/credentials.env`、`deploy/ks-site/e2b_api_key`、`deploy/ks-site/bridge.json` 已在本地配置。它们只需存在且可读，不要打印、复制或提交其内容。
4. 从仓库根目录执行以下命令。站点 YAML 含有原验证机的绝对路径，下面用临时副本替换为当前仓库路径，不修改入库配置。

```bash
export BINDU_ROOT="$PWD"
test -d "$BINDU_ROOT/sandbox-bench"
test -r "$BINDU_ROOT/deploy/ks-site/credentials.env"
test -r "$BINDU_ROOT/deploy/ks-site/e2b_api_key"
test -r "$BINDU_ROOT/deploy/ks-site/bridge.json"
test -S /tmp/sandbox-bench-e2b.sock

python3 - <<'PY'
import os
from pathlib import Path
root = Path(os.environ["BINDU_ROOT"])
source = root / "deploy/ks-site/exp-core-smoke-m4.yaml"
target = Path("/tmp/exp-core-smoke-m4.yaml")
target.write_text(source.read_text().replace("/home/qi/projects/bindu", str(root)))
print(target)
PY

cd "$BINDU_ROOT/sandbox-bench"
go build -o /tmp/sandbox-bench ./cmd/sandbox-bench

# 新冒烟前清理适配器路由/幂等缓存；run 目录使用新名字，保留历史结果。
rm -rf .sandbox-bench
/tmp/sandbox-bench validate --experiment /tmp/exp-core-smoke-m4.yaml
RUN_DIR="runs/exp-core-smoke-m4-$(date +%Y%m%d-%H%M%S)"
/tmp/sandbox-bench run \
  --experiment /tmp/exp-core-smoke-m4.yaml \
  --types EXP-CORE \
  --run-dir "$RUN_DIR"
/tmp/sandbox-bench report --run "$RUN_DIR" --output "$RUN_DIR/report"
```

成功时 `run` 返回码为 0，并输出 `run_dir=... tasks=6 ...`。若有任务失败，返回码为 1，但部分结果仍会保存；不要删除失败现场。离线重建报告可重复执行最后一条 `report` 命令，不会重新运行沙箱任务。

普通单元/契约测试不需要 root、KVM 或真实站点：

```bash
cd "$BINDU_ROOT/sandbox-bench"
go test ./...

cd bridge/kuasar_e2b
python3 -m venv /tmp/sandbox-bench-bridge-venv
/tmp/sandbox-bench-bridge-venv/bin/pip install -r requirements.txt
PYTHONPATH=src /tmp/sandbox-bench-bridge-venv/bin/python -m pytest tests
```

## 文档索引

- [系统设计](docs/design/architecture.md)：调用链、测量管线、TEL/TTI/AE2EL 等口径、有效性和矩阵模型。
- [ks-site 部署运维](docs/deploy/ks-site.md)：容器与 registry、Bridge、模板重建、重启后固定恢复流程、API 探针。
- [实验使用指南](docs/usage/experiments.md)：YAML 全字段、CLI 契约、正式实验、重试合并和产物。
- [协作规范](docs/usage/contributing.md)：TDD、凭据、上游零改动、失败保护和 AI agent 注意事项。
- [历史报告索引](sandbox-bench/reports/README.md)：正式批次数字、文件清单、偏差和归档规范。
- [需求追踪表](sandbox-bench/TRACEBILITY.md)：需求 ID → 测试 ID → 实现模块。
- [Bridge 协议](sandbox-bench/bridge/kuasar_e2b/PROTOCOL.md)：UDS JSON-RPC、路由、幂等和超时。

## 已验证平台与可再生产物

- 平台：`kuasar_sandbox` `release-v0.2.2`，上游 `e2b==2.25.1`，经 kuasar-e2b bridge 连接。
- 站点入口：宿主机 `http://127.0.0.1:23000`，映射到 `ks-site` 容器内 E2B API `:3000`。
- 模板：`sb-bench-{1c1024m,1c2048m,2c2048m,4c2048m}`；模板资源必须与实验绑定精确匹配。
- 本地 registry：宿主机 `127.0.0.1:5000`，容器经 `172.17.0.1:5000` 访问。
- 验证宿主机：11th Gen Intel Core i7-1165G7，4C8T、单 NUMA；资源池 5 vCPU / 7 GiB。
- `sandbox-bench/runs/` 保存原始 JSONL、manifest 和离线报告，`.sandbox-bench/` 保存本地路由/幂等状态；二者均不入库，可通过实验配置重新生成。`sandbox-bench/reports/` 只归档审查后的摘要、逐任务 CSV 和 SVG 图。

## 安全说明

凭据三件套 `deploy/ks-site/credentials.env`、`deploy/ks-site/e2b_api_key`、`deploy/ks-site/bridge.json` **需本地配置、永不入库**。文档和终端操作不得展示其具体值；不要把密钥写入实验 YAML、运行日志、manifest、报告或提交信息。Bridge socket 权限为 `0600`，所有外部调用必须有超时，实验结束后必须清理沙箱。
