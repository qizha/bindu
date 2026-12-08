# bindu

基于 Kuasar Sandbox 的 **Agent 沙箱资源消费模式评测系统**。

在真实沙箱平台上系统化测量 AI Agent 工作负载的资源消费模式：vCPU 规格、同机密度、邻居干扰、NUMA 放置对沙箱内任务时延分布的影响，产出可复现的四图报告。

## 评测能力

| 实验 | 图 | 自变量 | 状态 |
|---|---|---|---|
| EXP-CORE | 图一：vCPU 数—任务时延 | vCPU ∈ {1,2,4} | ✅ 已出正式数据 |
| EXP-DENSITY | 图二：密度—P95—SLO Goodput | 同机沙箱数 D ∈ {1,2,4} | ✅ 已出正式数据（D_SLO=2） |
| EXP-NEIGHBOR | 图四：邻居类型—受害者时延 | 6 类压力源 × 3 档 | ✅ 已出正式数据 |
| EXP-NUMA | 图三：NUMA 放置 | local/remote | ⛔ 单 NUMA 硬件缺口（按规格不伪造） |

负载模型为合成微负载 WL-MIX（CPU 串行 / 内存 / 元数据 / 数据 IO / 持久化 五阶段），每 cell 200 任务 × 5 runs，P50/P95 + bootstrap 95% CI，成功率分母含基础设施失败，不做重试粉饰。

## 目录结构

```
bindu/
├── Agent沙箱资源消费模式评测系统_TDD开发规格说明书.md   # TDD 开发规格（唯一事实源）
├── sandbox-bench/          # 评测系统本体（Go 1.22）
│   ├── cmd/sandbox-bench/  # CLI 入口（run / report / calibrate）
│   ├── internal/           # controller / workload / neighbor / report / analyze ...
│   ├── bridge/kuasar_e2b/  # E2B SDK → 站点 API 桥（Python，UDS）
│   ├── tests/              # e2e 与 fixtures
│   └── examples/           # 实验配置样例
├── deploy/ks-site/         # 站点部署与正式实验配置
│   ├── exp-*-formal.yaml   # 三个正式实验配置（可复跑）
│   ├── calibration.json    # 邻居压力校准实测向量（L1-L3 × 6 类）
│   └── node-*/             # node-conductor / proxy / telemetry 配置
└── <上游组件仓库>/          # 独立 clone，不入本仓库（见下）
```

## 上游组件（独立仓库，不在本仓库内）

| 组件 | 来源 |
|---|---|
| kuasar-sandbox / sandboxer / orchestrator / connector | github.com/kuasar-sandbox |
| cloud-hypervisor / linux / guest-runtime | github.com/kuasar-sandbox |
| accelerator / erofs-utils / go-erofs / rocksdb | 上游依赖 |

本项目的纪律：**不改上游任何仓库**；评测系统只经 SandboxPlatform SPI 与平台交互。

## 快速开始

```bash
cd sandbox-bench
go build -o /tmp/sb ./cmd/sandbox-bench

# 正式实验（需先部署站点与 bridge，见 deploy/ks-site）
/tmp/sb run --experiment ../deploy/ks-site/exp-core-formal.yaml \
    --types EXP-CORE --run-dir runs/my-run
/tmp/sb report --run runs/my-run --output runs/my-run/report

# 测试
go test ./...
```

注意：重跑实验前删除 `.sandbox-bench/`（适配器幂等键缓存）；烟测须使用独立 `experiment_id`。

## 部署注意

`deploy/ks-site/` 中的 `credentials.env`、`e2b_api_key`、`bridge.json` 含站点凭据，**不入库**（见 .gitignore），需按站点实际情况本地配置。

## 已验证环境

- 宿主机：11th Gen Intel i7-1165G7（4C8T，单 NUMA），资源池 5 vCPU / 7 GiB
- 平台：Kuasar Sandbox release v0.2.2（快照恢复模板）
- Guest agent：sandbox-bench-agent v1

## 状态

活跃开发中。当前里程碑：M2 完成（密度编排、配对退化、NUMA 门控、压力校准）；M3 候选：预热 run / 交错基线以消除热机漂移。
