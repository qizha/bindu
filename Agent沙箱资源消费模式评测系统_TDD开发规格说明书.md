# Agent 沙箱资源消费模式评测系统

## TDD 开发规格说明书（可扩展沙箱平台版，默认 kuasar-sandbox）

| 文档项 | 内容 |
|---|---|
| 文档版本 | V1.1（2026-12-08：新增 §8.1 WL-MIX v2 分钟级正式负载；正式样本量改为 5 runs × 12 tasks；密度 SLO 改为 90 s；新增实验级预热 run 要求。动机：v1 毫秒级任务与系统抖动同数量级，噪声污染正式结论） |
| 文档状态 | 可直接进入开发 |
| 目标读者 | 负责实现系统的开发 Agent／开发工程师 |
| 默认沙箱平台 | kuasar-sandbox，通过其 E2B 兼容入口对接 |
| 扩展能力 | 可配置 Sandbox Platform Adapter，可接入其他沙箱平台 |
| 开发方式 | 测试驱动开发（TDD），测试用例先行 |
| 核心约束 | 不修改沙箱平台及其 VMM；所有评测能力通过新增组件实现 |
| 文档日期 | 2026 年 12 月 |

> **给开发 Agent 的执行指令：**严格按照 M0→M1→M2→M3 的顺序开发。每个组件先实现本文件规定的失败测试，再编写实现；不得为了通过测试而删除断言、伪造指标或跳过结果校验。Host Controller 只能通过统一 Sandbox Platform Adapter 操作沙箱，默认选择 `kuasar_sandbox`，不得绕过该适配器直接调用 Kuasar 内部组件或 Cloud Hypervisor。其他平台通过同一适配契约接入。不得修改沙箱平台、SDK 或其 VMM；缺少某项能力或指标时，必须明确标记 `unsupported` 或 `unavailable`，不得填入零值、估算值或模拟值冒充实测值。

# 1　背景与原始命题

本系统用于回答以下问题：

1. 对 Agent 沙箱而言，强单核性能和高 CPU 核密度分别带来什么收益？
2. 单个沙箱分配多少 vCPU 后，任务时延收益开始明显减弱？
3. 活动沙箱密度增加时，P95／P99 和 SLO Goodput 如何变化，密度拐点出现在哪里？
4. 密度增加造成的性能损失中，NUMA、CPU 调度、内存和文件 I/O 争用分别表现出什么特征？
5. 不同类型的邻居负载，会对一个固定受害者 Agent 任务造成多大的端到端性能影响？
6. 在相同任务成功率、结果质量和时延 SLO 下，哪种配置具有更高的有效沙箱密度和更低的单位成功任务成本？

本系统不预设“核数越多越好”或“单核越强越好”。最终结论必须由相同任务轨迹、相同质量要求和可比资源配置下的实测结果产生。

# 2　建设目标与最终交付

## 2.1 总体目标

实现一套可配置、可校准、可复现、可审计的 Agent 沙箱资源消费评测系统，包含：

- 确定性受害者负载执行器；
- 多维资源邻居负载生成器；
- 可扩展沙箱平台适配层与实验控制器；
- 默认 kuasar-sandbox Adapter 和 E2B SDK Bridge；
- Host／Guest／平台指标采集系统；
- 校准、统计分析和报告生成器；
- 自动化单元、契约、集成和端到端测试。

## 2.2 四张必出核心图

系统在具备相应实验数据后，必须自动生成：

1. **核数—任务时延：**每沙箱 vCPU 数对 AE2EL／TEL 的 P50、P95 及置信区间；
2. **密度—P95／Goodput：**活动沙箱密度对 P95／P99 和 SLO Goodput，标出 SLO 线和有效密度拐点；
3. **NUMA 布局—性能劣化：**local、remote、spread 等布局相对 local 基线的性能劣化；
4. **邻居类型—受害者时延：**CPU、内存、元数据 I/O、数据 I/O、持久化及混合邻居对受害者 P95 的影响。

每张图必须同时有机读 CSV／JSON 数据，图中必须能够追溯到实验配置、样本量和数据版本。没有有效数据时不得生成空白但看似成功的图。

## 2.3 阶段交付概览

| 阶段 | 核心能力 | 图表交付 |
|---|---|---|
| M0 | 工程骨架、平台 SPI、Fake Platform／Kuasar Bridge／Guest、测试框架 | 无真实性能图，仅测试报告 |
| M1 | 单沙箱核数扫描、单邻居压力、基础采集和校准 | 核数图基础版、单邻居干扰图 |
| M2 | 多沙箱密度、NUMA 能力门控、混合邻居、完整采集 | 四图框架；有能力的数据生成完整图，无能力项明确缺图 |
| M3 | 真实 Agent 资源轨迹回放、合成与真实对照 | 有数据支撑的真实轨迹图及合成／真实对照图 |
| M4 | 核数柔性、同机对称密度争抢、单沙箱资源柔性（箱内共驻压力） | M4 既有历史报告与验收结论保持冻结 |
| M5 | 跨沙箱非对称邻居争抢，独立 Victim 与 k 个 Neighbor VM | count/profile 汇总、P50 劣化比、P50/P95 伤害百分比 |

# 3　范围与硬性约束

## 3.1 范围内

- 统一、可配置、可扩展的 Sandbox Platform Adapter；
- 默认 `kuasar_sandbox` Provider，通过其 E2B 兼容控制入口对接；
- 其他沙箱平台可通过内置 Provider 或外部进程 Provider 接入；
- 单 Host 或多节点平台提供的沙箱实例；集群放置仍由平台负责；
- CPU、内存、NUMA、Guest 文件系统、virtio／平台存储路径和 Host 块设备的可观测部分；
- 合成资源轨迹与真实 Agent 资源轨迹回放；
- 开环任务到达、固定随机种子、重复实验和置信区间；
- 冷／热缓存分离、shared／isolated 存储对照（以平台实际能力为准）；
- 本地测试环境的安全限额、凭据保护和自动清理。

## 3.2 范围外

- 修改 Kuasar、其他沙箱平台、E2B SDK、Cloud Hypervisor 或其他 VMM；
- 绕过平台公共 API 直接操作其内部 `sandbox-ctl`、VMM Socket 或存储格式；
- 由本系统替代平台的多 Host 调度、准入、网络和资源治理；
- 真实大模型精度评测；
- 网络 I/O 资源争用评测；
- 跨租户安全隔离和攻击测试；
- 将资源利用率直接解释为关键路径耗时；
- 将合成邻居宣称为真实 Agent 市场份额或真实业务比例；
- 将 Checkpoint、Pause、Resume 等生命周期原语作为独立 Agent 效率评分项。

## 3.3 沙箱平台无侵入与可替换约束

实现必须满足：

1. Host Controller 只依赖统一 `SandboxPlatform` 接口，不直接依赖 Kuasar 或 CH 类型；
2. 默认 Provider 为 `kuasar_sandbox`，通过配置可切换到其他 Provider；
3. Kuasar 使用已部署、固定 aggregate release 的服务和原版上游 E2B SDK，不修改、不重编译其任何组件；
4. Kuasar 内部可以使用其 release 自带的 VMM；本系统不要求该 VMM 是上游原版 CH，也不得替换它；
5. 记录平台名称、Provider 版本、平台 release／组件版本和凭据摘要；能够取得时记录 VMM 哈希；
6. 平台能力通过 `Capabilities()` 和实际 Probe 确定，不能由 Provider 名称推断；
7. 不支持某实验所需能力时，在创建沙箱前拒绝该实验或按规格降级；
8. 无法获得的内部指标进入第 23 章“指标缺口与决策项”；
9. 禁止通过 LD_PRELOAD、二进制 Patch、内部协议逆向绕过公共接口或修改平台日志绕过约束。

允许在专用测试模板中预置新增 Guest Agent 和负载二进制，也允许部署新增的只读 Node Observer。上述新增内容必须版本化，不得改变平台生命周期语义。

# 4　关键定义与统一口径

| 名称 | 定义 |
|---|---|
| Victim | 执行固定任务轨迹、被测量端到端性能的 Agent 沙箱 |
| Neighbor | 只产生指定资源压力、不计入任务 Goodput 的沙箱 |
| Measured Worker | 密度实验中执行完整任务且计入 Goodput 的沙箱 |
| Sandbox Platform Provider | 将统一沙箱操作映射到具体平台 API 的适配实现 |
| Template Binding | 将通用 vCPU／内存／镜像规格映射到平台已就绪模板的配置 |
| Node Observer | 新增只读组件，按平台公开或可验证映射补充 Host 资源归属，不参与生命周期控制 |
| 活动沙箱数 D | 测量窗口内实际执行任务的沙箱数，不等于已创建或待机数量 |
| n | 每个沙箱配置的 vCPU 数 |
| P | 扣除 Host 控制面和预留核后的可用物理 CPU 核数 |
| OCR | `D×n/P`；OCR≤1 为非超分测试，OCR>1 为独立超分实验 |
| AE2EL | 从负载发生器完整提交任务到最终完整结果及声明交付物可用的时间 |
| TEL | 工具调用发起到其结果可供后续 Agent 阶段使用的时间 |
| TTI | 沙箱创建／启动调用到 Guest 内首条探针命令成功执行的时间 |
| SLO Goodput | 测量窗口内同时满足质量、成功和 AE2EL SLO 的任务数除以测量时长 |
| 有效沙箱密度 | 满足成功率、P95 SLO 和稳定性要求的最大活动沙箱数 |
| Degraded Run | 可选采集能力缺失但核心实验仍可执行的运行，必须显著标记 |
| Invalid Run | 核心数据、配置或质量校验失败，不能进入图表的运行 |

所有时延使用单调时钟计算持续时间。跨 Host／Guest 的时间戳必须记录同步方式和误差，不得直接假设两个时钟完全一致。

# 5　推荐技术路线

为减少多语言集成成本，建议采用：

- **Go：**实验控制器、Sandbox Platform SPI、Guest Agent、负载执行器、采集器、CLI 和报告数据生成；
- **Python 3＋上游 E2B SDK：**默认 Kuasar E2B SDK Bridge，以长期驻留的本地进程提供服务，避免每次操作启动 Python 解释器造成额外控制面开销；
- **Go `testing`＋Python `pytest`：**单元、契约和集成测试；E2E 使用独立标记启用；
- **YAML：**实验配置；
- **JSONL：**事件、任务结果和指标样本；
- **CSV／JSON：**图表输入和统计摘要；
- **PNG：**四张核心图，使用 Go 绘图库生成；
- **SQLite（可选）：**需要交互查询时增加，不作为首版依赖；
- **perf／bpftrace／eBPF：**可选增强采集，通过能力探测和适配器调用；
- **静态编译 Guest Agent：**同一二进制支持 amd64 和 arm64，避免依赖 Guest 中的脚本运行时。

开发 Agent 若选择替代库，不得改变本文件的数据契约、测试语义和无侵入约束。

# 6　总体架构与组件职责

系统由以下新增组件组成：

## 6.1 Experiment Controller

职责：

- 解析并校验 Experiment Descriptor；
- 展开核数、密度、NUMA、邻居类型和压力档位矩阵；
- 生成 `run_id`、`cell_id`、`task_id` 和随机种子；
- 创建、放置、启动和清理沙箱；
- 控制受害者、Measured Worker 和 Neighbor 的角色；
- 执行预热、测量、冷却和独立重复；
- 调用采集器和报告生成器；
- 将失败、超时和能力缺失写入结果，不得静默丢弃。

## 6.2 Sandbox Platform Adapter

### 6.2.1 统一职责

所有 Provider 必须实现：

- 平台和协议版本校验；
- 能力探测与实验准入；
- 模板／镜像引用解析；
- 沙箱创建、执行、Probe、信息查询和删除；
- 可选 Pause／Connect-Resume；
- 统一错误、超时和幂等语义；
- 公共 Sandbox ID 与 Adapter 自有句柄的关联；平台内部执行 ID 仅在公开或可验证时记录，不得为取得它而访问私有接口；
- 可选 Node Observer 和平台遥测关联；
- 凭据脱敏、审计事件和资源清理。

Controller 不得包含 `if platform == "kuasar"` 之类的业务分支。平台差异只能存在于 Provider、Capability Profile 和配置映射中。

### 6.2.2 Provider 加载方式

支持两种实现：

1. **内置 Provider：**编译进控制器并注册到 Provider Registry，首版提供 `kuasar_sandbox`；
2. **外部 Provider：**通过本机 UDS 上的版本化协议接入，供其他平台独立开发。

首版不采用 Go 动态 `.so` 插件，避免跨平台构建和 ABI 问题。所有 Provider 必须通过同一套 Conformance Tests。

### 6.2.3 默认 `kuasar_sandbox` Provider

默认调用链固定为：

```text
Experiment Controller
  → SandboxPlatform SPI
  → KuasarSandboxAdapter
  → 本地 Kuasar E2B SDK Bridge
  → 未修改的上游 E2B Python SDK
  → Kuasar E2B 兼容入口
  → Kuasar 平台内部生命周期
```

Bridge 是长期驻留的新增本地组件，通过 UDS 与 Go Controller 通信。不得为每次 create／execute 新起 Python 进程。SDK 包名和版本必须锁定并记录，不允许 fork 或本地 Patch。

Kuasar 服务由部署方预先安装和启动。本系统不负责启动、停止或重建 `node-ctl`、`sandbox-ctl`、connector、accelerator 或 CH；只使用平台公开控制入口。

### 6.2.4 Kuasar 默认创建与就绪流程

1. 校验 Kuasar aggregate release、API Endpoint、TLS 和凭据；
2. 根据通用 SandboxSpec 查找完全匹配的 `template_binding`；
3. 通过 E2B SDK `Sandbox.create(template_id, ...)` 创建实例；
4. 保存公共 `sandbox_id`、模板 ID、Provider 和平台 release；
5. 通过平台执行通道运行 Guest Agent Probe；
6. Probe 成功后才将沙箱标记为 READY，并结束 TTI；
7. 可选 Node Observer 将公共 Sandbox ID 关联到节点、执行实例和 Host 资源；
8. 启动采集与任务；
9. 测试结束通过 SDK `kill()` 删除实例，并验证平台侧清理。

`Sandbox.create()` 返回不等于 Guest 可执行命令。TTI 终点必须是实际 Probe 成功。上述是 `platform_default` 单 Endpoint 流程；显式 `local／remote／spread` 请求必须先经过 6.2.9 的 PlacementResolver，再在同一 Domain 内执行模板解析、Create 和全部后续操作。

### 6.2.5 Kuasar 模板资源绑定

Kuasar 快速开始路径在模板构建时确定 CPU／内存。默认 Adapter 不假设 `Sandbox.create` 可以覆盖模板资源。

配置必须提供：

```yaml
template_bindings:
  - template_id: "由部署环境填写"
    vcpu_count: 1
    memory_mib: 4096
    guest_agent_version: v1
    content_hash: "由部署环境填写"
  - template_id: "由部署环境填写"
    vcpu_count: 2
    memory_mib: 4096
    guest_agent_version: v1
    content_hash: "由部署环境填写"
```

EXP-CORE 请求某个 vCPU 档位时，必须存在相同内存、Guest Agent 和负载内容的模板。没有精确匹配时该 cell 标记 `template_binding_missing`，不得偷偷使用其他规格。

模板构建本身不计入单次 AE2EL／TTI，但模板版本、READY 状态、构建参数和内容摘要必须进入 RunManifest。

### 6.2.6 Kuasar 执行、暂停和恢复映射

- Probe、Victim 和 Neighbor 操作默认通过 E2B `commands.run` 等公开执行能力调用模板内 Guest Agent CLI；
- 长时邻居由 Guest Agent 内部启动受控 Worker，Adapter 通过短命令查询状态和停止；
- Pause 映射到 SDK `pause()`；
- 同一逻辑实例恢复映射到 `Sandbox.connect(sandbox_id)`，其自动恢复语义必须记录；
- 生命周期能力只用于测试准备或专项验证，不纳入 Agent 效率独立评分；
- 如果部署版本不支持某项操作，Capabilities 中返回 unsupported，而不是模拟成功。

### 6.2.7 可选 `cloud_hypervisor_direct` Provider

原直接 CH 启动方式仅保留为可选参考 Provider，默认禁用，不是 M1～M3 的交付依赖。只有显式配置 `type: cloud_hypervisor_direct` 时，才允许使用原 managed／adopted CH 流程。所有通用实验仍必须通过 SandboxPlatform SPI 调用。

### 6.2.8 Kuasar 原生 NUMA Placement 配置

Kuasar 原生部署体系允许为 Runner／Builder 资源池配置 placement 片段，并通过 systemd drop-in 设置 CPU／NUMA 绑定。部署方必须在预热和正式 Create 前完成配置；本系统只消费这些部署能力，不修改 Kuasar、VMM 或其 unit 生成逻辑。`local／remote／spread` 是本评测系统定义的实验语义，不是假设 Kuasar E2B API 已提供同名参数。

以下是双 NUMA 节点 Host 的配置模板。`<NUMA0_CPUS>` 等占位符必须替换为实际 Host CPU 列表，并明确 SMT sibling 是否纳入；不得直接照抄示例编号。

`local-n0.conf`：

```ini
[Service]
AllowedCPUs=<NUMA0_CPUS>
AllowedMemoryNodes=0
NUMAPolicy=bind
NUMAMask=0
```

`remote-n0-mem1.conf`：

```ini
[Service]
AllowedCPUs=<NUMA0_CPUS>
AllowedMemoryNodes=1
NUMAPolicy=bind
NUMAMask=1
```

`spread-n0-n1.conf`：

```ini
[Service]
AllowedCPUs=<NUMA0_AND_NUMA1_CPUS>
AllowedMemoryNodes=0-1
NUMAPolicy=interleave
NUMAMask=0-1
```

Conductor 资源池通过其原生 `unit_dropins` 字段引用相应 placement 片段；完整 Runner／Builder pool 配置必须遵循所用 release 的官方 Schema，不能只复制上述片段后假设路由已经生效。采用 `units.install: false` 时，unit 模板和 drop-in 由部署方配置管理流程安装。reload systemd 不会迁移已经运行的进程，因此配置必须在预热和沙箱创建前生效。

支持两种部署方式：

1. **`multi_endpoint`，首版默认的 NUMA 扩展方式：**同一 Host 上运行多个 Kuasar 实例，每个实例固定一种放置策略，并具有独立 Node ID、配置／数据目录、API／Data Endpoint、凭据、持久状态和执行 unit；Adapter 向选定实例的公开 E2B 入口 Create。
2. **`multi_pool`，可选：**同一 Kuasar 实例内为不同资源池配置不同 drop-in。只有固定 release 能提供可验证的“请求→目标 pool”确定性路由时才允许启用；如果 Create 可能落入任意池，该模式不得用于 NUMA 定量对照。

上述配置只证明“声明了放置策略”。正式 EXP-NUMA 还必须通过平台公开证据或只读 Node Observer 验证 VMM 实际 CPU／内存掩码，以及可识别 Guest RAM 的页面节点分布。

### 6.2.9 多 Placement Domain 创建与生命周期路由

Host Controller 不直接选择 Kuasar Endpoint，也不包含 `if numa_mode == ...` 的 Kuasar 私有分支。Controller 只在通用 `SandboxSpec.Placement` 中传入 `platform_default／local／remote／spread`；Kuasar Adapter 内的 `PlacementResolver` 将请求映射到预配置 Placement Domain。

Provider 配置示例：

```yaml
numa_placement:
  mode: multi_endpoint
  default_domain: platform_default
  require_runtime_verification: true
  domains:
    - id: local-n0
      numa_mode: local
      scope: kuasar_instance
      api_endpoint: "由部署环境填写"
      api_key_file: /etc/agent-sandbox-bench/kuasar-local-n0-api-key
      cpu_nodes: [0]
      memory_nodes: [0]
      memory_policy: bind
      unit_dropin: /etc/node-infra/placement/local-n0.conf
      unit_dropin_hash: "由部署环境填写"
    - id: remote-n0-mem1
      numa_mode: remote
      scope: kuasar_instance
      api_endpoint: "由部署环境填写"
      api_key_file: /etc/agent-sandbox-bench/kuasar-remote-n0-mem1-api-key
      cpu_nodes: [0]
      memory_nodes: [1]
      memory_policy: bind
      unit_dropin: /etc/node-infra/placement/remote-n0-mem1.conf
      unit_dropin_hash: "由部署环境填写"
    - id: spread-n0-n1
      numa_mode: spread
      scope: kuasar_instance
      api_endpoint: "由部署环境填写"
      api_key_file: /etc/agent-sandbox-bench/kuasar-spread-n0-n1-api-key
      cpu_nodes: [0, 1]
      memory_nodes: [0, 1]
      memory_policy: interleave
      unit_dropin: /etc/node-infra/placement/spread-n0-n1.conf
      unit_dropin_hash: "由部署环境填写"
```

`platform_default` 使用顶层 `e2b.api_endpoint`，不继承某个显式 Domain 的节点标签。每个显式 Domain 必须能取得与请求 vCPU、内存、Guest Agent 和内容摘要完全匹配的模板；可使用该 Domain 的 `template_bindings` 覆盖顶层绑定。即使不同实例使用相同模板 ID，也必须分别验证模板 READY 和内容摘要，不能假设模板已跨实例同步。每个 Domain 还可覆盖 `node_observer` 配置；Observer 返回的 Inventory 必须同时带 Domain ID 和 node_id。

创建与后续操作按以下顺序执行：

1. Controller 提交通用 SandboxSpec，Kuasar Adapter 校验 NUMA 模式和 Placement Domain；
2. PlacementResolver 选择 Domain，Bridge 取得该 Domain 对应的长期驻留 E2B Client；
3. Adapter 在所选 Domain 内解析精确 Template Binding；
4. 通过该 Domain 的公开 E2B SDK `Sandbox.create(template_id, ...)` 创建沙箱，不向 SDK 添加私有 NUMA 字段；
5. SandboxHandle 持久保存公共 Sandbox ID、`placement_domain_id`、Endpoint 别名和路由代际，敏感 Endpoint 凭据不进入 Handle 日志；
6. Probe、Execute、Info、Inventory、Pause、Delete 和 ForceCleanup 必须使用 Handle 中的原 Domain；
7. `ConnectResume(ctx, sandbox_id)` 必须先查询持久路由表恢复原 Domain，再调用对应 Endpoint；路由缺失时返回 `placement_route_missing`，不得改用默认 Endpoint 碰运气；
8. TTI 仍在 Guest Probe 成功时结束；NUMA 生效验证是测量准入条件，必须在正式测量窗口前完成，但不得改变 TTI 定义；
9. RunManifest 同时保存请求布局、Domain、控制范围、配置摘要和实测布局证据；
10. Bridge 或 Controller 重启后先从持久 Inventory 恢复路由，再执行对账清理，禁止跨 Domain 猜测沙箱归属。

Adapter 必须在 Create 前持久化包含 request_id、Domain、模板和幂等键的 `CreateIntent`，Create 成功后再原子更新公共 Sandbox ID 和 Handle。若进程在平台 Create 成功后、本地记录更新前崩溃，恢复流程只能依据 CreateIntent 到原 Domain 对账，不得因为本地尚无 Sandbox ID 就判定无资源残留。

### 6.2.10 Kuasar 默认能力基线

以下是 Adapter 的默认声明起点，运行时仍须用实际 release 和 Probe 校验：

| Capability | 默认实现 |
|---|---|
| create／execute／probe／delete | 通过 E2B SDK 支持 |
| pause／connect_resume | 所用 release 支持时启用，并执行真实契约测试 |
| create_time_resource_override | 默认 false |
| create_time_numa_override | 默认 false；multi_endpoint 通过选择 Endpoint 实现，不表示 E2B Create 接受 NUMA 参数 |
| template_resource_binding | true，必须精确匹配；多 Domain 时逐 Domain 验证 |
| numa_local／remote／spread | 原生部署层可配置；只有 Domain 配置和运行时证据均通过才声明 supported |
| numa_control_scope | multi_endpoint 为 `kuasar_instance`；multi_pool 为 `kuasar_resource_pool`，后者必须验证确定性路由 |
| numa_verification | 支持 `unconfigured／configured_unverified／process_mask_verified／guest_memory_verified`；正式 NUMA 对照要求最后一级 |
| platform_default placement | true，但只表示平台默认放置 |
| platform_metrics | auto，按实际部署版本探测 |
| verified_node_inventory | Node Observer 可信时 true，否则 false |
| shared／isolated storage | 按部署和实验可验证性决定，不从 Kuasar 名称推断 |

EXP-CORE 需要 template binding；EXP-DENSITY 需要 create／execute／probe／delete；EXP-NEIGHBOR 还需要 platform_exec；EXP-NUMA 需要相应 NUMA Capability、确定性 Domain 路由和 `guest_memory_verified`。只有 drop-in 配置而缺少实际证据时状态为 `configured_unverified`，不得开放正式 NUMA cell。配置、路由等静态准入失败必须发生在创建资源之前；Create 后的运行时放置验证失败必须停止测量、清理沙箱并将该 cell 标为 `placement_verification_failed`，不得降级为 `platform_default` 继续计分。

## 6.3 Guest Control Agent

通过可配置控制通道提供。`kuasar_sandbox` 默认使用 `platform_exec`，即由 Kuasar E2B 执行通道调用模板内 Agent CLI；`direct_agent_http` 仅作为其他平台或明确网络配置的备选：

- 健康检查和探针命令；
- 能力上报；
- 受害者任务执行；
- 邻居负载启动、停止和状态查询；
- Guest 指标快照；
- 轨迹和结果上传；
- 超时取消和资源清理。

控制通道必须尽量与测量的文件 I/O 路径隔离。平台执行通道的调用耗时只用于控制面诊断，不得误算为工具实际执行时间；Victim 的 TEL 由 Guest Agent 单调时钟测量。管理网络流量不属于被测资源负载。

## 6.4 Victim Workload Runner

执行确定性的任务轨迹：

```text
submit → optional queue → sandbox ready → harness init
→ model replay wait → tool phases → final artifact available
```

首版可使用固定模型输出与固定等待时间，不依赖真实 LLM。每次运行必须保证工具输入、轮数、交付物和校验器一致。

## 6.5 Neighbor Generator

提供 CPU、内存容量、内存带宽、元数据 I/O、数据 I/O、持久化五类执行器，并支持阶段化组合、开环调度和真实资源轨迹回放。

## 6.6 Metrics Collection System

包含：

- Sandbox Platform Collector；
- 可选 Kuasar Node Observer；
- Host Proc／cgroup Collector（依赖可验证的节点资源映射）；
- Guest Collector；
- Scheduler／PSI Collector；
- Storage Collector；
- Perf Collector（可选）；
- eBPF Collector（可选）；
- Inventory 与资源归属管理器；
- 时钟、采样开销和数据有效性校验器。

## 6.7 Analyzer & Report Generator

职责：

- 校验任务质量和运行有效性；
- 计算 P50／P95／P99、Goodput、有效密度、劣化率和置信区间；
- 生成四张核心图及对应 CSV／JSON；
- 生成能力缺口、未归因项和降级说明；
- 不根据缺失数据自动补点或插值。

# 7　实验类型与执行语义

## 7.1 EXP-CORE：单沙箱核数扩展

目的：测量单沙箱增加 vCPU 对任务时延的影响。

固定条件：无邻居、活动沙箱数 1、相同模板内容／任务轨迹和固定 NUMA 条件。支持显式放置时使用 NUMA local；不支持时使用 `platform_default` 单独标注，不得宣称 local。

变量：`vcpu_count ∈ 配置集合`，每个配置通过重新创建沙箱实现。默认 Kuasar Provider 使用对应 vCPU／内存档位的预构建模板，不依赖 CH 热插拔。

输出：

- `S(n)=AE2EL(1)/AE2EL(n)`；
- `E(n)=S(n)/n`；
- `S_tool(n)=TEL(1)/TEL(n)`；
- 核数—P50／P95 图。

## 7.2 EXP-DENSITY：活动密度扩展

目的：测量密度对 P95／P99 和 Goodput 的影响。

在 density 实验中，所有活动沙箱均为 Measured Worker，执行相同任务并计入 Goodput；不能只让一个受害者工作、其他沙箱待机后声称测得任务密度。

变量：活动沙箱数 D、每沙箱核数 n、到达模式和 NUMA 策略。

分别执行：

- `OCR≤1` 的非超分密度测试；
- `OCR>1` 的独立超分／Bursting 测试。

输出有效密度：

```text
D_SLO = 满足 success_rate ≥ 目标且 P95 ≤ SLO 的最大 D
```

## 7.3 EXP-NUMA：NUMA 布局对照

统一实验模型定义以下布局，但 Provider 只在实际支持并可验证时声明对应 Capability：

- `local`：vCPU 和 Guest RAM 位于同一 Host NUMA 节点；
- `remote`：vCPU 与主要 Guest RAM 位于不同节点；
- `spread`：vCPU 和内存按配置跨节点分布；
- `io_remote`（可选增强）：vCPU／内存 local，但可识别的 Host I/O 线程放到远端节点。

布局是否实际生效应通过平台放置结果、Host 配置、VMM CPU／内存掩码、可识别 Guest RAM 页面位置和可用 PMU 数据验证。不能仅因为 drop-in 配置成功就宣称实际远端访问比例。Kuasar 默认通过 6.2.8 的原生部署放置能力和 6.2.9 的 Domain 路由实现三种主布局；E2B Create 本身不必暴露 NUMA 参数。未配置 Domain 或运行时证据不足时，对应模式必须返回 `unsupported` 或 `configured_unverified`，不能用 `platform_default` 代替 local／remote 对照。

Kuasar 多实例 NUMA 对照还必须满足：

- local 与 remote 使用相同 CPU 节点和 CPU 集合，仅 Guest RAM 节点不同；固定 CPU／内存节点对及 Host NUMA distance；
- spread 使用预先声明的 CPU 集合、interleave 节点集合和页面分布容差，不能只凭允许跨节点就宣称实际 spread；
- 正式矩阵前在每个 Domain 运行 canary Create／Probe／放置验证；每个正式 cell 仍重新验证；
- 每个被测实例同一时刻只运行一个 Victim，其余实例和池保持空闲，模板逻辑内容、vCPU、内存、存储和任务一致；
- 多个仅“CPU＋内存同绑各自节点”的实例只能形成 local-nodeA／local-nodeB 对照，不得把其中一个改名为 remote。

## 7.4 EXP-NEIGHBOR：单沙箱资源柔性（箱内共驻压力）

M4 定位正名：EXP-CORE 测核数柔性，EXP-DENSITY 测同机对称密度争抢，EXP-NEIGHBOR 测单沙箱资源柔性。这里的 Neighbor 是运行在 Victim 同一沙箱内部的后台压力进程，不是另一台 VM；不得把该历史实验解释为跨沙箱邻居争抢。本说明不修改 M4 已冻结的配置、数据、历史报告数字或验收结论。

一个 Victim 执行固定任务；箱内 Neighbor 不计入 Goodput。

邻居类型：

- `idle`；
- `cpu`；
- `memory_capacity`；
- `memory_bandwidth`；
- `metadata_io`；
- `data_io`；
- `fsync`；
- `mixed`。

每个类型执行多个经校准的压力档位；Provider 具备且能验证 shared／isolated 能力时执行存储对照，否则按实际可验证模式运行并记录缺口。`platform_default` 只表示平台默认存储，不得标为 shared 或 isolated。受害者相对 idle 基线的变化用于计算干扰，不允许将不同绝对压力的邻居仅按名称横向排名。

## 7.4A M5 EXP-XNEIGHBOR：跨沙箱非对称邻居争抢

目的：量化同一宿主机上独立 Neighbor VM 对 Victim VM 的跨沙箱资源伤害，与 7.4 的箱内共驻压力严格区分。`experiment_type=xneighbor`，每个 pressured cell 包含 1 个 Role=victim 和 k 个 Role=neighbor 的不同沙箱；受害者固定 WL-MIX v2，邻居不执行计分任务。

执行顺序必须是：依次 Create/Probe k 个邻居→对每个 StartNeighbor 注入 profile 和校准档位→确认返回 running 且取得首帧 measured 压力指标→Create/Probe Victim（TTI=Create→Probe）→顺序执行 `warmup_tasks + tasks_per_cell` 个任务。邻居全程保活。任一步失败都生成 failedCell；退出先停止邻居压力，再 Delete 所有已创建的 Victim/Neighbor，Delete 失败时 ForceCleanup，干净 run 要求 cleanup_errors=0。manifest 记录全部沙箱，邻居指标以各自 sandbox_id 写入 metric_samples.jsonl。

正式矩阵固定每沙箱 2 vCPU/2048 MiB、L2、5 independent runs、每 cell 3 个计分任务和 2 个预热任务：`neighbor_counts=[0,1,2,3]`、`neighbor_profiles=[cpu,memory_bandwidth,fsync]`。count=0 只生成 idle/L0 基线，不乘 profile/level；因此为 `(1+3×3)×5=50 cells`、`50×3=150 tasks`，目标约 3 小时。count=1/2/3 对应全 cell 2/4/6/8 vCPU；字段支持另加 count=4 做 10 vCPU 超配，但不属于当前正式矩阵。

报告以相同负载、vCPU、NUMA 和存储范围内全部 count=0 有效 Victim 样本为共同基线，不区分 pressured profile，输出：

```text
degradation_ratio = P50 / baseline_P50
harm_pct.p50_pct  = (P50 - baseline_P50) / baseline_P50 × 100%
harm_pct.p95_pct  = (P95 - baseline_P95) / baseline_P95 × 100%
```

P50/P95 仅消费 valid+success+quality_pass 的 Victim，成功率分母保留失败。无有效基线时衍生指标为空，不得填零或 panic。正式配置和本地复跑命令见 `deploy/ks-site/exp-xneighbor-formal.yaml` 与 `docs/usage/experiments.md`；最小 smoke 只验证 0/2 邻居编排与清理，不形成性能结论。

## 7.5 EXP-TRACE：真实资源轨迹回放

输入真实 Agent 的资源行为轨迹，执行：

- 操作级回放（若数据充分）；
- 统计级回放（只复现资源时间序列）。

统计级回放结果必须标注“资源行为等效邻居”，不得宣称为完整 Agent 行为复现。

## 7.6 EXP-PLATFORM：多核密度型与强单核型平台最终对照

该实验用于裁决原始命题，不能用单台 Host 上的 vCPU 扫描替代。

执行要求：

1. 在至少两类目标平台上分别完成 EXP-CORE、EXP-DENSITY 和 EXP-NEIGHBOR；仅在能力支持时完成 EXP-NUMA，并记录能力差异；
2. 使用相同负载版本、输入摘要、模型回放、Guest 镜像逻辑内容、质量校验器和 SLO；
3. 记录 CPU 型号、物理核、SMT、频率策略、内存通道／容量、NUMA、平台／VMM／Guest 与 Host 内核版本和存储能力；
4. 各平台独立校准邻居压力，不得直接复用另一平台的 L1／L2／L3 参数；
5. 比较各平台自身最优每沙箱核数、D_SLO、最大 SLO Goodput、P95 和单位成功任务成本；
6. 成本或功耗模型不可用时，只比较性能，不补造性价比结论；
7. 核心图按平台分别生成；某平台缺少 NUMA 等能力时明确保留缺口，`summary.json` 增加平台对照表、能力差异和 Pareto 数据。

只有单平台时，可以交付该平台有数据支撑的全部图表及缺图说明，但必须将“高核密度与强单核哪个更有利”标记为 `unresolved_requires_second_platform`，不得根据单平台结果外推。

# 8　受害者负载规格

首版至少实现以下负载：

| ID | 负载内容 | 主要验证点 |
|---|---|---|
| WL-CPU-S | 单线程计算、序列化、脚本式串行阶段 | 单核敏感性、额外核数无收益时的识别 |
| WL-CPU-P | 可控 Worker 数的并行计算 | 多核扩展和并行效率 |
| WL-MEM | 固定工作集的顺序／随机访问 | LLC、内存带宽和 NUMA |
| WL-FIO-META | 目录遍历、小文件创建、`open/stat/read/write/delete` | 元数据和 Guest／Host CPU |
| WL-FIO-DATA | 顺序／随机读写、Buffered／Direct | 存储带宽和时延 |
| WL-FSYNC | 定量写入后执行 `fsync/fdatasync` | 持久化和写回尾时延 |
| WL-MIX | 固定顺序组合上述阶段 | 端到端综合验证 |

每个负载必须声明：版本、输入摘要、工作集、文件数量、目录结构、缓存状态、Worker 数、阶段顺序、交付物、质量校验器和资源上限。

首版合成负载只用于因果分析；M3 才能增加真实轨迹的代表性验证。

## 8.1 WL-MIX v2（分钟级正式负载）

**动机**：v1 单任务约 7.6 ms，与宿主机调度抖动（毫秒级）同数量级，系统噪声对 P50/P95 的污染不可接受。正式实验负载必须满足：单任务在参考模板（1 vCPU / 1024 MiB）上独立运行时长落入 **45–90 s** 目标带，使毫秒级抖动占任务时延比例低于 0.1%，且单任务资源消耗足以真实触碰各资源路径。

WL-MIX v2 保持 v1 的五阶段固定顺序与**固定工作量**语义（不得以"按时间盒跑"替代——工作量固定，时延随干扰变化，这正是被测量），各阶段工作量按目标带标定：

| 阶段 | v2 工作量（标称） | v1 对照 | 资源路径 |
|---|---|---|---|
| cpu_serial | JSON 序列化＋FNV 校验链，迭代数按 1 vCPU 约 15 s 标定 | 20,000 次（≈2 ms） | 单核 CPU |
| memory | 工作集 256 MiB，顺序＋随机多轮访问，约 12 s | 1 MiB（≈1 ms） | LLC／内存带宽 |
| metadata_io | 512 文件 × 3 层目录，create/stat/read/rename/delete 循环，约 10 s | 8 文件 × 1 层 | 元数据 |
| data_io | 128 MiB 文件，顺序写＋读＋4 KiB–1 MiB 随机读，约 13 s | 64 KiB | 数据带宽 |
| persistence | 32 MiB 写入，每 4 KiB 一次 fdatasync 并校验，约 10 s | 16 KiB | 持久化尾时延 |

各阶段迭代数／字节数的最终标定值在实现校准时确定并随 `workload_version: v2` 与 `input_hash` 固定；改动任一数值必须 bump 版本。沙箱内实测独立时长必须记录在报告中，落入目标带之外时该批次标 `workload_duration_out_of_band`，不得作为正式结论。

资源上限随之上调：`MaxDuration` 300 s、`MaxBytes` 512 MiB、`MaxFiles` 1024。任务级超时必须大于 `MaxDuration` 并留有平台余量（正式配置 600 s）。

WL-MIX v1 参数保留，仅供单元测试与 smoke 使用；smoke 结果不得作为正式性能结论。

# 9　Neighbor Generator 详细规格

## 9.1 多维压力模型

每个邻居在任何时刻由以下压力向量描述：

```text
P_i(t) = (
  runnable_workers,
  cpu_duty_cycle,
  resident_memory,
  memory_working_set,
  memory_bandwidth,
  metadata_ops_per_second,
  file_bandwidth,
  io_queue_depth,
  fsync_frequency,
  numa_policy
)
```

“低／中／高”只是展示标签。正式结果必须保存绝对配置和实测资源值。

## 9.2 CPU Worker

必须支持：

- `constant`：固定 Worker 持续执行；
- `duty_cycle`：按 busy／sleep 周期执行；
- `burst`：指定周期内同时启动多个 Worker；
- `trace`：按轨迹改变 Worker 数和占空比。

实现要求：

- 使用单调时钟；
- busy loop 不得被编译器优化；
- Worker 数与占空比独立；
- 可配置整数、浮点或混合指令模式，但首版只需固定整数／浮点混合；
- 停止后所有线程必须退出；
- 上报实际运行时间，不把目标占空比当实测值。

## 9.3 Memory Worker

容量和带宽分开控制，支持：

- resident memory 保持；
- 工作集顺序／随机访问；
- 读写比例；
- 页面触摸周期；
- 目标访问速率；
- local／remote 内存策略；
- 校验和sink，防止优化删除访问。

必须区分“申请内存”“实际常驻内存”“工作集大小”“实际内存带宽”。OOM、回收或交换发生时必须记录事件。

## 9.4 Metadata I/O Worker

支持：

- 多级目录创建；
- 批量小文件创建、读取和删除；
- `open/close`、`stat/lstat`、rename；
- 各操作比例；
- 目标操作速率；
- 冷／热目录树；
- 每轮独立目录和清理。

不得用单一大文件顺序读替代元数据负载。

## 9.5 Data I/O Worker

支持：

- read、write、read_write；
- sequential、random；
- block size；
- queue depth；
- buffered、direct；
- hot、cold；
- 固定数据集和摘要校验。

Direct I/O 的对齐、最小块大小和文件系统支持必须经能力探测；不支持时测试明确跳过或回退为单独实验，不得静默改为 buffered。

## 9.6 Persistence Worker

支持：

- 每写入指定字节执行一次 `fsync/fdatasync`；
- 按时间间隔执行；
- 记录调用次数、成功／失败和实际时延；
- 校验写入数据；
- 单独记录后台写回，不将 write 返回当持久化完成。

## 9.7 Phase Scheduler

每个 Profile 由多个阶段组成，每阶段可包含一个或多个并行 Worker：

```yaml
profile_id: coding_like_v1
seed: 42
phases:
  - id: wait
    duration_ms: 500
  - id: workspace_prepare
    workers:
      metadata_io:
        target_ops_per_s: 1000
  - id: build
    workers:
      cpu:
        mode: duty_cycle
        count: 4
        duty_cycle: 0.85
      memory:
        working_set_mib: 1024
        pattern: sequential
  - id: writeback
    workers:
      data_io:
        pattern: sequential
        operation: write
        block_size_kib: 64
      persistence:
        fsync_every_mib: 32
```

以上数值仅用于接口示例，不是标准负载。正式 Profile 必须版本化并说明来源。

## 9.8 混合负载编排

支持：

- `steady`：固定数量和类型的邻居持续运行；
- `open_loop`：按到达过程创建任务；
- `synchronized_burst`：多个邻居同时进入高压阶段；
- `random_burst`：按固定种子独立触发；
- `trace_timestamp`：按原始时间戳回放。

`fraction` 必须明确是邻居数量比例还是任务到达比例，不得解释为资源占比。

# 10　实验配置契约

首版 Experiment Descriptor 至少支持以下结构：

```yaml
schema_version: v1alpha1
experiment_id: exp_core_density_example
experiment_types: [core, density, neighbor]
seed: 42

sandbox_platform:
  default_provider: kuasar
  providers:
    kuasar:
      type: kuasar_sandbox
      enabled: true
      aggregate_release: "固定为部署使用的 release tag"
      e2b:
        mode: sdk_bridge
        bridge_uds: /run/agent-sandbox-bench/kuasar-e2b.sock
        api_endpoint: "由部署环境填写"
        api_key_file: /etc/agent-sandbox-bench/kuasar-api-key
        sdk_package: e2b
        sdk_version: "固定版本"
        timeout_seconds: 300
      numa_placement:
        mode: single_endpoint
        default_domain: platform_default
        require_runtime_verification: true
        domains: []
      guest_control:
        mode: platform_exec
        agent_binary: /usr/local/bin/sandbox-bench-agent
      template_bindings:
        - template_id: "由部署环境填写"
          vcpu_count: 1
          memory_mib: 4096
          guest_agent_version: v1
          content_hash: "由部署环境填写"
        - template_id: "由部署环境填写"
          vcpu_count: 2
          memory_mib: 4096
          guest_agent_version: v1
          content_hash: "由部署环境填写"
        - template_id: "由部署环境填写"
          vcpu_count: 4
          memory_mib: 4096
          guest_agent_version: v1
          content_hash: "由部署环境填写"
        - template_id: "由部署环境填写"
          vcpu_count: 8
          memory_mib: 4096
          guest_agent_version: v1
          content_hash: "由部署环境填写"
      node_observer:
        enabled: false
        endpoint: ""
        token_file: ""
    direct_ch:
      type: cloud_hypervisor_direct
      enabled: false

host_observation:
  reserved_cpus: [0, 1]
  storage_root: /var/lib/agent-sandbox-bench/data
  require_verified_sandbox_mapping: false

guest:
  agent_version: v1
  auth_token_file: /etc/agent-sandbox-bench/guest-token
  memory_mib: 4096

matrix:
  vcpu_counts: [1, 2, 4, 8]
  active_densities: [1, 2, 4, 8]
  neighbor_counts: [0, 1, 2, 3]  # 仅 EXP-XNEIGHBOR；其他实验可省略
  numa_modes: [platform_default]
  neighbor_profiles: [idle, cpu, memory_bandwidth, metadata_io, data_io, fsync]
  pressure_levels: [L0, L1, L2, L3]

workload:
  id: WL-MIX
  version: v2
  cache_state: hot
  slo_ms: 90000
  success_rate_min: 0.99

execution:
  independent_runs: 5
  tasks_per_cell: 12
  warmup_tasks: 2
  warmup_runs: 1
  arrival: open_loop
  randomize_cell_order: true
  timeout_seconds: 600

statistics:
  confidence_level: 0.95
  bootstrap_samples: 2000
  report_p99: false

collectors:
  proc: true
  cgroup: true
  guest: true
  perf: auto
  ebpf: auto

storage:
  mode: platform_default

cleanup:
  always: true
  keep_on_failure: false
```

校验要求：

- 未知字段默认报错，避免拼写错误被忽略；
- 路径、资源上限、矩阵非空和统计配置必须校验；
- `pressure_levels` 必须能关联到校准文件；
- 正式运行前检查 Provider、模板、Guest Agent 和平台架构；
- 默认 Provider 必须存在且 enabled；未知 Provider 或未知类型在创建沙箱前报错；
- Kuasar aggregate release、E2B SDK 版本和 Endpoint 必须固定；参与同一 NUMA 对照的所有 Domain 必须使用相同 release、SDK 和模板逻辑内容；
- `multi_endpoint` 的 Domain ID 必须唯一，Endpoint／凭据文件必须明确，且每个 Domain 都具有请求资源档位的精确 Template Binding；
- `local` 要求 CPU／内存节点一致，`remote` 要求二者不同且固定，`spread` 要求至少两个节点并声明 interleave 与分布校验规则；非法组合在 Create 前拒绝；
- `multi_pool` 只有在请求→资源池路由可确定且可验证时才能用于正式 NUMA 对照，否则只能使用 `multi_endpoint` 或 `platform_default`；
- 每个请求资源档位必须具有精确 Template Binding；
- 实验所需能力不在 Provider Capabilities 中时，按规则拒绝或降级；
- `platform_default` 不得被解释为 NUMA local；
- `require_verified_sandbox_mapping=true` 时，必须在创建实验资源前取得可信 Observer／平台映射；默认 false 时允许 Guest-only 降级运行，但 Host per-sandbox 指标必须为 `unavailable`；
- 正式 EXP-NUMA 不受上述 Guest-only 默认值豁免：必须取得可信 VMM 映射、CPU／内存掩码和 Guest RAM 页面证据；`configured_unverified` 不得进入定量图；
- 存储 `platform_default` 只表示沿用平台默认设置；请求 shared／isolated 时必须具备相应 Capability 并验证实际路径与设备，否则拒绝该对照或按实验规则记录缺口；
- 凭据文件只校验可读性和权限，不得将内容写入 resolved config 或日志；
- smoke 测试可降低样本量，但报告必须标注 `smoke`，不得作为正式性能结论。

# 11　组件接口契约

以下接口为语义要求，开发 Agent 可调整具体 Go 签名，但不得减少能力。

## 11.1 SandboxPlatform SPI

```go
type SandboxPlatform interface {
    Name() string
    Version(ctx context.Context) (PlatformVersion, error)
    Capabilities(ctx context.Context) (PlatformCapabilities, error)
    Validate(ctx context.Context, spec SandboxSpec) error
    Create(ctx context.Context, spec SandboxSpec) (SandboxHandle, error)
    Probe(ctx context.Context, sb SandboxHandle) (ProbeResult, error)
    Execute(ctx context.Context, sb SandboxHandle, req ExecRequest) (ExecResult, error)
    Info(ctx context.Context, sb SandboxHandle) (SandboxInfo, error)
    Pause(ctx context.Context, sb SandboxHandle) error
    ConnectResume(ctx context.Context, sandboxID string) (SandboxHandle, error)
    Delete(ctx context.Context, sb SandboxHandle) error
    ForceCleanup(ctx context.Context, sb SandboxHandle) error
    Inventory(ctx context.Context, sb SandboxHandle) (SandboxInventory, error)
}
```

`SandboxSpec` 只包含通用字段：资源规格、模板引用、角色、标签、超时、数据挂载、放置请求和幂等键。放置请求至少包含 `mode=platform_default／local／remote／spread`；Kuasar Endpoint、Placement Domain ID、资源池名称、drop-in 路径和 SDK 版本等 Provider 私有字段不得进入通用 Spec，而由 Adapter 从 Provider 配置解析。

`SandboxHandle` 必须允许携带由 Controller 透明持久化的 Provider 路由令牌。Controller 不解析其内容，但必须保证后续 SPI 调用和重启恢复使用同一 Handle；Kuasar Adapter 用其保存 Domain 路由，其他 Provider 可保存等价路由信息。

`PlatformCapabilities` 至少包含：

```text
create, execute, probe, delete, pause, connect_resume,
create_time_resource_override, create_time_numa_override, template_resource_binding,
numa_local, numa_remote, numa_spread,
numa_control_scope, numa_verification,
shared_storage, isolated_storage,
platform_metrics, verified_node_inventory,
per_sandbox_cpu, per_sandbox_memory, per_sandbox_io
```

`numa_control_scope` 至少支持 `none／platform_default／instance／resource_pool／sandbox_api`，Manifest 另记录 Provider 原始值，例如 `kuasar_instance`。`numa_verification` 至少支持 `unconfigured／configured_unverified／process_mask_verified／guest_memory_verified`。只有配置和证据满足实验要求时，`numa_local／remote／spread` 才能为 true。

`Probe` 成功前不得将 TTI 标记完成。Create／Connect 返回不等于 Guest 可交互。所有 Provider 使用统一错误类别：`capability_unsupported`、`template_binding_missing`、`placement_route_missing`、`placement_verification_failed`、`admission_denied`、`timeout`、`probe_failed`、`platform_error`、`resource_exhausted` 和 `cleanup_failed`。

新增 Provider 必须通过 Sandbox Platform Conformance Suite，不能只实现 Create／Delete 就声明支持全部实验。

## 11.2 Guest Agent 逻辑接口

以下为逻辑操作。`direct_agent_http` 可映射为 REST；Kuasar 默认 `platform_exec` 映射为等价的 `sandbox-bench-agent <operation> --json` CLI，通过 E2B 执行通道调用：

| 接口 | 功能 |
|---|---|
| `GET /v1/health` | 健康与协议版本 |
| `GET /v1/capabilities` | Guest 架构、内核、文件系统、perf／eBPF 等能力 |
| `POST /v1/probe` | 首条探针命令 |
| `POST /v1/workloads/run` | 执行受害者任务 |
| `POST /v1/neighbors/start` | 启动邻居 Profile |
| `POST /v1/neighbors/{id}/stop` | 停止并清理邻居 |
| `GET /v1/neighbors/{id}/status` | 查询阶段和实际 Worker 状态 |
| `GET /v1/metrics/snapshot` | Guest 指标快照 |
| `POST /v1/cancel` | 取消任务或负载 |

所有变更操作需要认证或平台执行凭据、幂等键和超时。重复停止操作不得报错导致清理失败。platform_exec 模式下不得将 SDK 调用总耗时直接当作 Guest 操作耗时，必须解析 Agent 返回的单调时钟结果。

## 11.3 Collector

```go
type Collector interface {
    Name() string
    Capabilities(ctx context.Context) (CapabilitySet, error)
    Start(ctx context.Context, inv Inventory) error
    Snapshot(ctx context.Context) ([]MetricSample, error)
    Events(ctx context.Context) (<-chan MetricEvent, error)
    Close(ctx context.Context) error
}
```

采集器异常不得被转换为全零数据。核心采集器失败使运行无效；可选采集器失败使运行降级并记录原因。

## 11.4 Report Generator

输入必须为已校验的 TaskResult、RunManifest、MetricSample 和 CapabilityReport。缺少某实验维度时，只生成有数据支撑的图，并在报告中列出未生成原因。

## 11.5 Kuasar E2B SDK Bridge 协议

Bridge 通过本机 UDS 提供版本化 JSON-RPC 或 HTTP JSON 接口，逻辑操作包括：`health`、`version`、`create`、`exec`、`info`、`pause`、`connect_resume`、`kill`。所有沙箱操作请求必须携带 `placement_domain_id`；`platform_default` 也是显式 Domain 值。要求：

- 单进程长期驻留，内部串行保护非线程安全 SDK 对象；
- 按 `provider_key／placement_domain_id` 维护长期驻留 E2B Client 池，不得为每次操作新建 Python 进程或把请求发往默认 Endpoint；
- 支持多 Sandbox Handle 并发，但每个 Handle 的操作顺序明确；
- 请求带 `request_id`、`sandbox_id`、deadline 和幂等键；
- 响应保留平台错误类别和可脱敏诊断信息；
- 不记录 API Key、Access Token、Guest 凭据和任务原文；
- Controller 与 Bridge 的协议版本不兼容时拒绝启动；
- Bridge 崩溃后不得假设沙箱已删除，应根据持久 Domain 路由到对应平台查询并执行对账清理；路由缺失时停止自动 Delete 并报告，不得遍历所有 Endpoint 试错；
- Bridge 自身 Host CPU／内存开销单独采集，不计入 Guest 工具执行时间。

# 12　数据模型与运行产物

## 12.1 RunManifest

至少包含：

- schema、工具、Profile 和负载版本；
- run_id、cell_id、实验类型、随机种子；
- Provider 类型、版本和平台 release／组件版本；Kuasar 运行另含 E2B SDK 版本，其他 Provider 记录各自公开客户端版本；
- 平台模板 ID、内容摘要和资源绑定；可取得时记录 VMM 版本和哈希；
- Host／节点 CPU 拓扑、NUMA、内核和 cgroup 信息（可取得时）；
- Guest 模板、内核和 Agent 版本摘要；
- 每沙箱公共 ID、Provider 可见执行 ID（可取得时）、vCPU、内存、存储和角色；
- 请求 NUMA 模式、Placement Domain ID、控制范围、Endpoint 别名、路由代际、配置 drop-in 摘要、CPU／内存节点声明和内存策略；
- 实际 VMM CPU／内存掩码、Guest RAM 页面节点分布、NUMA distance、验证级别、证据来源和验证失败原因；
- Node Observer 映射来源、可信状态和缺失项；
- 邻居目标压力和校准文件摘要；
- 采集器能力、采样配置和降级项；
- 开始、结束、测量窗口和时钟同步信息。

## 12.2 TaskResult

至少包含：

```text
run_id, cell_id, task_id, sandbox_id, role,
provider, platform_sandbox_id, template_id, node_id,
placement_domain_id, numa_mode_requested, numa_mode_actual,
numa_control_scope, numa_verification,
workload_id, workload_version, input_hash,
submit_time, available_time, ae2el_ms,
tti_ms, tel_ms, harness_ms, model_replay_ms,
success, quality_pass, slo_pass,
error_class, timeout, retry_count,
artifact_hash, trace_id,
experiment_type, active_density, neighbor_count,
neighbor_profile, pressure_level, valid
```

失败和超时任务保留记录，不得从成功率分母删除。`numa_mode_actual` 只能依据运行时证据填写；证据不足时为 `unverified`，不得直接复制 `numa_mode_requested`。

## 12.3 MetricSample

统一字段：

```text
timestamp, run_id, cell_id, provider, host_id, sandbox_id,
source, entity_type, entity_id, metric_name,
value, unit, labels, quality, error
```

`quality` 至少支持：

- `measured`；
- `derived`；
- `aggregate_only`；
- `estimated_not_for_ranking`；
- `unavailable`；
- `unsupported`。

首版禁止将 `estimated_not_for_ranking` 用于四张核心图的定量结论。

## 12.4 运行目录

```text
runs/<run_id>/
  manifest.json
  experiment.resolved.yaml
  capabilities.json
  inventory.jsonl
  events.jsonl
  task_results.jsonl
  metric_samples.jsonl
  validity.json
  report/
    core_count_latency.png
    density_p95_goodput.png
    numa_layout_degradation.png
    neighbor_type_victim_latency.png
    chart_data.csv
    summary.json
    report.md
```

没有数据支撑的图可以不生成，但 `summary.json` 必须说明缺失原因。

# 13　CLI 与可重复执行

统一二进制建议提供：

```text
sandbox-bench agent
sandbox-bench capabilities
sandbox-bench validate --experiment <file>
sandbox-bench calibrate --profile <file> --output <file>
sandbox-bench run --experiment <file> --output <dir>
sandbox-bench analyze --run <dir>
sandbox-bench report --run <dir>
sandbox-bench clean --run <dir>
```

要求：

- `validate` 不创建 VM；
- `capabilities` 不修改系统配置；
- `run` 失败时仍保存已采集数据和清理结果；
- `analyze` 和 `report` 可离线重复执行；
- 相同输入和工具版本应得到相同统计结果；
- 绘图不得重新执行实验。

# 14　指标采集实现规格

## 14.1 采集原则

1. 先建立 Inventory，再启动采集；
2. 所有样本带 `source` 和 `quality`；
3. 配置值、目标压力、实测值和推导值分开；
4. Host 聚合指标不得直接按 VM 平均分摊；
5. Guest 与 Host 指标通过 run_id、sandbox_id、task_id 和时间窗口关联；
6. 测量窗口必须排除预热，除非该实验专门测量启动；
7. 采集开销需通过开启／关闭对照测量；
8. 缺失指标进入缺口报告，不得阻断其他有效指标分析。

## 14.2 Sandbox Platform Collector 与 Kuasar Node Observer

Platform Collector 采集：

- Provider、平台 release／组件版本和公开 API 能力；
- 公共 Sandbox ID、模板 ID、资源声明、角色和状态；
- 控制器发起的 create、execute、probe、pause、connect、delete 事件；
- 平台公开遥测（存在且版本支持时）；
- E2B Bridge 自身错误、时延和资源开销。

默认 Kuasar Provider 不通过公共 E2B 入口读取 CH PID／TID、内部 Socket 或私有存储格式。需要 Host 侧每沙箱指标时，可部署新增只读 Kuasar Node Observer：

1. 使用部署版本提供且可验证的 Sandbox ID→节点执行实例映射；
2. 在映射可信时采集对应进程、cgroup、TID 和节点信息；
3. 无法验证映射时只返回节点聚合数据，不按进程名猜测归属；
4. Observer 不执行 create、kill、pause、affinity 修改或其他生命周期操作；
5. Observer 协议和映射规则按 Kuasar release 版本化；
6. 多节点平台必须带 node_id，禁止把不同节点聚合数据混入同一 per-sandbox 样本。
7. NUMA 实验采集 VMM 及相关 TID 的 `Cpus_allowed_list`、`Mems_allowed_list`、cgroup cpuset 和可识别 Guest RAM 的 `numa_maps`；配置掩码与页面分布分别保存。
8. Observer 将证据关联到公共 Sandbox ID 和 Placement Domain，但不得修改 affinity、NUMA policy、unit drop-in 或平台资源池。

Observer 未启用或映射不可信时，正式结果仍可使用 Guest 任务时延和 Guest 自采集资源数据，但 Host per-sandbox CPU／内存／I/O 必须标记 `unavailable`，相关归因运行降级。该豁免不适用于正式 EXP-NUMA：缺少可信 VMM 映射或 Guest RAM 页面证据时，对应 NUMA cell 无效。

## 14.3 Host Proc Collector

采集：

- 经 Node Observer 验证归属的沙箱运行时／VMM 进程及每 TID CPU 时间；
- 实际运行 Host CPU、允许 CPU 集合；
- minor／major page fault；
- RSS 和内存摘要；
- 每沙箱 `smaps_rollup`（映射可信且性能允许时低频采集）；
- `numa_maps`（用于页面节点分布，不解释为访问比例）；
- Host CPU、内存、vmstat、diskstats；
- PSI CPU／memory／I/O；
- 进程和线程状态变化。

线程角色无法可靠识别时记录 `unknown_thread`，不得仅靠名称猜测后用于精细归因。

## 14.4 cgroup Collector

优先使用 cgroup v2，采集：

- `cpu.stat`：usage、throttling 等实际存在字段；
- `cpu.pressure`；
- `memory.current`、`memory.stat`、`memory.events`、`memory.pressure`；
- `io.stat`、`io.pressure`；
- cpuset CPUs／MEMs；
- 配额、限额和实际 throttled 事件。

共享设备线程和异步写回可能无法完整归属到 VM。cgroup 数据与块设备汇总差异较大时，必须输出归属完整性警告。

## 14.5 Guest Collector

采集：

- `/proc/stat`、`/proc/meminfo`、`/proc/vmstat`；
- `/proc/pressure/*`；
- Guest 块设备统计；
- 受害者进程和负载 Worker 的 CPU／内存；
- 实际线程数、运行状态和工具阶段；
- Agent 内自采集的文件操作次数和时延；
- Guest perf／eBPF 能力。

Guest 内 perf 是否可用必须通过能力探测，不得假设所有 VMM、KVM 和处理器组合都暴露相同虚拟 PMU。

## 14.6 Scheduler Collector

基础版：

- PSI；
- cgroup throttled；
- vCPU 线程状态；
- Host 每核利用率；
- Guest run queue 和调度统计。

增强版可通过 eBPF 采集：

- run queue latency；
- sched switch；
- off-CPU 原因分类；
- vCPU TID 与 Host CPU 迁移。

无 eBPF 时不得输出“每沙箱精确运行队列时延”，只能输出基础指标。

## 14.7 Storage Collector

Guest 侧：

- Agent 自采集的 open、stat、read、write、fsync 时延；
- Guest 块设备统计；
- 页缓存和脏页相关指标。

Host 侧：

- `/proc/diskstats`；
- 经验证归属的 VMM／沙箱运行时与外部设备进程 I/O；
- Host vmstat 的 dirty／writeback；
- 文件系统和设备队列；
- 可选 eBPF 的 VFS、block issue／complete 和 writeback 事件。

首版只承诺区间级和聚合级归因，不承诺每个 Guest 请求在 Kuasar 内部组件或 VMM 中的精确耗时。

## 14.8 Perf／PMU Collector

按能力探测选择：

- cycles、instructions、IPC；
- cache references／misses；
- LLC 相关事件；
- 本地／远端内存访问事件；
- 内存带宽和 uncore 事件；
- per-core、per-TID 或系统级模式。

要求：

- 事件名由平台 Capability Profile 定义，不在代码中硬编码为所有 CPU 通用；
- PMU multiplexing 和采样窗口必须记录；
- 仅整机可用的指标标为 `aggregate_only`；
- 不支持时保留空值和原因；
- 在 aarch64 与 x86_64 上分别维护能力描述。

# 15　校准系统设计

## 15.1 校准目的

建立“Worker 配置→实际资源压力”的映射，使 L1／L2／L3 等档位在特定 Host 上可复现。校准不是跨平台常数。

## 15.2 校准键

校准文件至少由以下信息确定适用范围：

- Host CPU 型号、拓扑和 NUMA；
- 内核、沙箱平台 release／组件版本和 Guest Agent 版本；
- Guest 镜像和文件系统；
- 存储设备和挂载选项；
- Profile 与负载版本；
- cgroup 和资源配额；
- SMT、频率策略等关键配置。

关键配置变化后必须提示重新校准。

## 15.3 校准流程

1. 执行 idle 基线；
2. 每次只启用一种资源 Worker；
3. 扫描 Worker 数、占空比、带宽目标、IOPS 或队列深度；
4. 测量实际资源向量；
5. 保存参数、实测均值／分位数和稳定性；
6. 确定压力档位对应的固定开环参数；
7. 用另一轮独立运行验证校准映射。

正式测试默认使用校准后的固定开环参数，不根据受害者表现动态反馈调整。

## 15.4 压力有效性

每个档位配置允许偏差。实际压力超出范围时：

- 不将该样本用于压力点定量比较；
- 标记 `pressure_mismatch`；
- 保留原始数据；
- 触发重新校准建议；
- 不得通过修改标签使样本看似合格。

# 16　统计、有效性与四图生成规则

## 16.1 实验顺序与环境控制

- 预热与正式测量分开；每个正式实验在全部 cell 之前先执行一个**完整预热 run**（结构与正式 run 相同，结果整体丢弃、不进任何统计），使宿主频率、缓存与平台路径进入热态，消除冷启动漂移；预热 run 必须在 RunManifest 中标记 `warmup_run: true`；**豁免**：若前一正式实验刚结束（间隔 <30 min）且主机持续处于热态，后续实验可设 `warmup_runs: 0` 跳过预热 run，豁免理由必须记入 RunManifest；
- 各 cell 默认随机交错执行，降低温度和时间漂移；
- 每轮记录频率、SMT、NUMA 自动均衡、THP、IRQ affinity 和挂载配置；
- Host 预留核不得分配给被测沙箱；
- 冷／热缓存由负载描述明确指定；
- 清缓存属于独立环境操作，必须记录且不能在测量窗口内意外执行；
- 开环到达用于正式密度测试；
- 同步突发只作为压力用例，不替代稳态到达。

## 16.2 样本量

- 单元和集成测试使用小型固定样本，不用于性能结论；
- E2E smoke 只验证功能；
- 正式实验默认 `independent_runs=5`、`tasks_per_cell=12`（WL-MIX v2 分钟级负载），均可配置；
- 样本量与任务时长联合设计：v2 单任务 45–90 s，毫秒级系统抖动对单任务时延的影响低于 0.1%，每维度点样本量 = `tasks_per_cell × independent_runs`（默认 60）；分位数必须同时输出样本量与 bootstrap 置信区间，置信区间过宽时如实呈现，不得用缩短任务时长换取样本数；
- 密度实验 SLO 与负载标称时长联动：正式默认 `slo_ms = 90000`（标称 60 s 的 1.5 倍），`success_rate_min = 0.99`；
- P99 默认关闭，除非样本量满足实验配置并被统计校验接受；
- 以上默认值是工程起点，不作为行业标准阈值。

## 16.3 运行有效性

出现以下情况之一，运行无效：

- 任务质量校验失败或输入／输出摘要变化；
- 配置与 RunManifest 不一致；
- 实际压力超出允许范围且无法修正；
- 核心任务时间戳缺失；
- VM 创建、清理或存储校验失败；
- 核心采集器数据无法关联到 Victim；
- 使用未声明的环境变化；
- 样本量未达到该报告类型要求。

可选采集缺失不一定使运行无效，但必须标为 degraded。

## 16.4 图一：核数—任务时延

输入：EXP-CORE 的有效 TaskResult。

要求：

- X 轴为 vCPU 数；
- Y 轴分别为 AE2EL 和 TEL；
- 至少绘制 P50、P95 和置信区间；
- 按 workload 分面或分线；
- 固定无邻居、D=1 和固定 NUMA 条件；支持显式放置时使用 local，不支持时使用并标注 `platform_default`，不得混排或冒充 local；
- 输出 S(n)、E(n) 和工具阶段加速比；
- 不将跨不同任务集的曲线放在同一排名轴上。

## 16.5 图二：密度—P95／Goodput

输入：EXP-DENSITY 的有效 Measured Worker 结果。

要求：

- 使用上下两个子图，分别展示 P95／P99 和 Goodput；
- 标出 SLO 和 D_SLO；
- 按每沙箱核数或 NUMA 策略分线；
- OCR>1 的数据使用独立分面；
- 不把 Neighbor 计入 Goodput；
- 不只展示最快一轮。

## 16.6 图三：NUMA 布局—性能劣化

输入：相同核数、密度、任务和存储条件下的 EXP-NUMA 结果。

要求：

- 仅使用 `numa_mode_actual=local` 且达到 `guest_memory_verified` 的数据作为基线；
- Y 轴为相对 local 的 P95 劣化率；
- 按密度、负载、Host NUMA 拓扑和 `numa_control_scope` 分组；instance 与 resource_pool 控制范围不得无标识混排；
- 同时输出绝对 P95，避免只展示百分比；
- 附 Placement Domain、配置摘要、实际 CPU／内存掩码、页面节点分布和可用 PMU 摘要；
- 没有实际远端访问计数时，不标注“实测远端访问比例”。

## 16.7 图四：邻居类型—受害者时延

输入：EXP-NEIGHBOR 的有效 Victim 结果。

要求：

- X 轴为邻居 Profile；
- Y 轴为 Victim P95 和相对 idle 的劣化率；
- 按校准后的压力档位分组；
- 具备并验证 shared／isolated 能力时按存储模式分面；否则按实际可验证模式展示，`platform_default` 不得冒充 shared 或 isolated；
- 同图邻居必须具有可比的实际压力定义；
- 混合邻居效果不得由单资源结果相加预测。

## 16.8 统一衍生指标与成本口径

```text
success_rate = success_and_quality_pass_task_count / submitted_task_count
SLO_Goodput = slo_pass_task_count / measurement_seconds
P95_degradation = (P95_test - P95_baseline) / P95_baseline
cost_per_slo_success = measurement_cost / slo_pass_task_count
```

`submitted_task_count` 包含失败、超时和基础设施异常任务。`measurement_cost` 只能来自显式成本模型，至少记录价格类型、采集日期、Host／存储／待机资源边界和模型版本；没有成本模型时，`cost_per_slo_success` 必须为 `unavailable`。

跨平台报告应同时给出原始 AE2EL、Goodput、有效密度和成本，不得只用一个未公开权重的综合分替代。

# 17　TDD 总体规则

## 17.1 开发纪律

每个需求按以下顺序实施：

1. 从本文件提取需求 ID 和测试 ID；
2. 先写测试及测试数据；
3. 运行并确认测试因功能未实现而失败；
4. 编写最小实现使测试通过；
5. 重构并保持测试通过；
6. 执行静态检查、单元测试、契约测试和对应集成测试；
7. 达到阶段出口条件后才能进入下一阶段。

禁止：

- 先完成全部实现再补测试；
- 将确定性的失败测试改成宽松断言；
- 用随机数据代替固定测试向量；
- 在单元测试中依赖 KVM、root、真实 Kuasar 或其他真实沙箱平台；
- 通过删除失败样本使 Goodput 或 P95 变好看；
- 用 Mock 结果冒充实机 E2E 证据。

## 17.2 测试层级

| 层级 | 运行环境 | 依赖 | 用途 |
|---|---|---|---|
| UT | 普通 CI | 无 root、无 KVM | 纯逻辑、解析、统计和 Worker 单元行为 |
| CT | 普通 CI | Fake Platform、Fake Kuasar Bridge、Fake Guest、procfs fixtures | 外部接口和错误语义 |
| IT | Linux 测试机 | 临时目录、cgroup namespace 或可用测试资源 | 多组件协作、采集与清理 |
| E2E-SMOKE | 专用沙箱平台 runner | 默认固定 release Kuasar、模板和 Guest Agent | 少量样本验证真实链路 |
| E2E-PERF | 隔离性能机 | 独占 Host、校准文件 | 正式性能和四图验收 |

E2E 缺少能力时可以跳过，但跳过原因必须是结构化能力检测结果，不能手工永久忽略。

# 18　测试基础设施先行

实现功能前先提供：

## 18.1 Fake Sandbox Platform

实现内存态 SandboxPlatform Fake，支持：

- create、execute、info、probe、pause、connect-resume、delete；
- 可配置延迟、失败、超时和状态异常；
- 任意 Capability 组合；
- 平台版本匹配／不匹配；
- Create 返回成功但 Probe 失败；
- 公共 Sandbox ID 与内部执行 ID 变化；
- 通用 Placement 请求、Domain 路由令牌和重启后的路由恢复；
- 配置布局与实际布局一致／不一致，以及 `placement_verification_failed`；
- 非预期请求、幂等重试和重复清理。

不得让 Fake 直接调用真实 Provider，以免形成循环验证。所有新 Provider 必须复用该 Fake 对应的 Conformance Suite。

## 18.2 Fake Kuasar E2B SDK Bridge

实现独立 Bridge Fake，模拟上游 SDK 行为边界：

- 固定 template_id 创建、命令执行和 kill；
- 多个 `placement_domain_id`／Endpoint Client，记录每次操作实际命中的 Domain；
- 同一公共 Sandbox ID 在正确／错误 Domain 下的可见性差异，防止跨 Endpoint 误连；
- 每 Domain 独立模板、凭据和 Observer 映射；
- pause 后 connect 自动恢复；
- 模板资源不匹配；
- API 凭据、TLS、超时和平台错误；
- Create 返回但命令执行失败；
- Bridge 崩溃、重启和对账清理；
- 敏感字段脱敏。

Kuasar Adapter 的契约测试必须先通过 Fake Bridge，再运行真实 Kuasar E2E。

## 18.3 Fake Guest Agent

支持：

- 健康和 capabilities；
- 固定任务结果；
- 可配置 AE2EL／TEL；
- platform_exec CLI 与 direct HTTP 两种映射；
- 邻居启动、状态、停止；
- 部分指标缺失；
- 任务失败、超时、取消和幂等重试。

## 18.4 procfs／sysfs Fixtures

提供固定文本样本：

- 单 NUMA／双 NUMA；
- 沙箱运行时／VMM 进程与多个 TID；
- `Cpus_allowed_list`、`Mems_allowed_list`、cgroup cpuset 与配置一致／不一致样例；
- local、remote、spread 及错误单节点分布的 Guest RAM `numa_maps` 样例；
- cgroup v2 完整／缺字段；
- Guest 和 Host 不同架构的统计样例；
- 空文件、权限拒绝、字段变化和进程退出竞态。

采集解析器必须面向接口读取文件，测试不依赖 CI 机器自身 `/proc` 内容。

## 18.5 Golden Report Fixtures

提供小型、确定性的 TaskResult 和 MetricSample，用于：

- 统计结果 Golden Test；
- 四图输入 CSV Golden Test；
- 缺失数据报告；
- degraded／invalid 标识；
- 可重复离线分析。

# 19　测试用例先行矩阵

## 19.1 配置与数据模型单元测试

| 测试 ID | 先行测试内容 | 通过标准 |
|---|---|---|
| UT-CFG-001 | 解析最小合法 YAML | 字段、默认值和版本正确 |
| UT-CFG-002 | 未知字段 | 返回包含字段路径的错误 |
| UT-CFG-003 | 空矩阵、非法 vCPU、负数密度 | 创建 VM 前拒绝 |
| UT-CFG-004 | 平台 release／SDK 版本不匹配 | 终止且不创建沙箱 |
| UT-CFG-005 | OCR≤1 与 OCR>1 分组 | 超分数据进入独立 cell |
| UT-CFG-006 | pressure level 无校准文件 | 正式运行拒绝并给出校准提示 |
| UT-CFG-007 | 相同配置重复解析 | resolved config 哈希一致 |
| UT-CFG-008 | 默认 Provider | 未显式选择时解析为 kuasar_sandbox |
| UT-CFG-009 | 禁用／未知 Provider | 创建沙箱前报错 |
| UT-CFG-010 | Kuasar 资源模板绑定 | vCPU、内存、Agent 和内容摘要精确匹配 |
| UT-CFG-011 | NUMA 能力缺失 | platform_default 不冒充 local，NUMA 实验被拒绝或标记缺口 |
| UT-CFG-012 | 凭据脱敏 | resolved config、日志和 Manifest 不包含密钥内容 |
| UT-CFG-013 | Observer 与 Host 映射准入 | 默认无 Observer 可 Guest-only 降级；强制可信映射但映射缺失时在创建前拒绝 |
| UT-CFG-014 | 存储能力门控 | platform_default 不被误标；不支持的 shared／isolated 对照被拒绝或记录缺口 |
| UT-CFG-015 | Kuasar 多 Endpoint Placement 配置 | Domain ID、Endpoint 别名、凭据引用和 Observer 覆盖解析正确，密钥不进入 resolved config |
| UT-CFG-016 | local／remote／spread 配置语义 | local 同节点、remote 固定异节点、spread 多节点 interleave；非法组合在 Create 前拒绝 |
| UT-CFG-017 | Domain 模板覆盖 | 每 Domain 独立校验资源档位、READY 状态和内容摘要，缺失时返回 template_binding_missing |
| UT-DATA-001 | TaskResult 序列化往返 | 字段和单位不丢失 |
| UT-DATA-002 | 失败／超时任务 | 保留且计入提交分母 |
| UT-DATA-003 | Metric quality | unsupported 不转换为 0 |
| UT-DATA-004 | 产物摘要 | 输入变化导致哈希变化 |

## 19.2 统计与图表单元测试

| 测试 ID | 先行测试内容 | 通过标准 |
|---|---|---|
| UT-STAT-001 | 固定样本 P50／P95 | 与手工结果一致 |
| UT-STAT-002 | 固定种子 bootstrap | CI 可重复 |
| UT-STAT-003 | 样本不足 P99 | 不输出正式 P99 |
| UT-STAT-004 | Goodput | 只统计 quality＋success＋SLO 合格任务 |
| UT-STAT-005 | 有效密度 | 选择满足全部约束的最大 D |
| UT-STAT-006 | 核数加速比 | S、E 和工具加速比正确 |
| UT-STAT-007 | NUMA 劣化率 | 仅以实际验证 local 为基线并保留绝对值，unverified 数据被排除 |
| UT-STAT-008 | 邻居劣化率 | 以 idle 为基线 |
| UT-STAT-009 | 跨平台对照 | 负载、质量和 SLO 不一致时拒绝排名；单平台时保持命题未决 |
| UT-RPT-001 | 核数图输入 | 只使用无邻居、D=1 数据 |
| UT-RPT-002 | 密度图输入 | 只使用 Measured Worker，排除 Neighbor |
| UT-RPT-003 | NUMA 图输入 | 除布局外配置一致 |
| UT-RPT-004 | 邻居图输入 | 压力档位和存储模式分组正确 |
| UT-RPT-005 | 缺失数据 | 不生成误导图，summary 给出原因 |
| UT-RPT-006 | 离线重复报告 | 统计 JSON 一致，图像生成无实验副作用 |

## 19.3 CPU／Memory Worker 测试

| 测试 ID | 先行测试内容 | 通过标准 |
|---|---|---|
| UT-CPU-001 | Worker 启动与停止 | 全部线程退出，无泄漏 |
| UT-CPU-002 | 占空比边界 | 0、1 和非法值行为正确 |
| UT-CPU-003 | burst 调度 | 阶段和 Worker 数符合配置 |
| UT-CPU-004 | 固定运行窗口 | 实际 CPU 时间显著大于零且在容差内 |
| IT-CPU-001 | 多 Worker CPU 消耗 | 随 Worker 数增加，实测压力可观测 |
| UT-MEM-001 | 工作集分配 | 校验和防止优化，释放完整 |
| UT-MEM-002 | 顺序／随机访问 | 固定种子下访问序列可复现 |
| UT-MEM-003 | resident 与 working set 区分 | 数据模型和实现均不混用 |
| IT-MEM-001 | 实际常驻内存 | 与目标在容差内，OOM 时明确失败 |

性能测试使用容差验证行为，不要求 CI 中达到固定硬件带宽。

## 19.4 文件 I/O Worker 测试

| 测试 ID | 先行测试内容 | 通过标准 |
|---|---|---|
| UT-META-001 | 目录与文件计划生成 | 数量、深度和操作比例正确 |
| IT-META-001 | create/stat/open/read/delete | 实际执行，内容正确，无残留 |
| IT-META-002 | 中途取消 | 停止接收新操作并清理测试目录 |
| UT-DIO-001 | Direct I/O 对齐计划 | 非对齐配置在写入前报错 |
| IT-DATA-001 | buffered read/write | 字节数、摘要和速率记录正确 |
| IT-DATA-002 | direct 不支持 | 标记 unsupported，不静默回退 |
| IT-FSYNC-001 | 每定量写入执行 fsync | 次数、结果和时延符合配置 |
| IT-FSYNC-002 | 注入 fsync 失败 | 任务失败，不能记为持久化成功 |
| IT-STOR-001 | shared／isolated | 实际路径与设备符合实验声明 |

## 19.5 Sandbox Platform、Kuasar 与 Guest 契约测试

| 测试 ID | 先行测试内容 | 通过标准 |
|---|---|---|
| CT-SP-001 | Provider Registry | 按配置选择 Provider，Controller 无平台私有分支 |
| CT-SP-002 | Create 成功但 Probe 超时 | TTI 不完成，运行按规则失败 |
| CT-SP-003 | Info 字段缺失 | 返回结构化错误 |
| CT-SP-004 | 可选能力 unsupported | 标记缺口，其他能力继续 |
| CT-SP-005 | 重复 Delete／Cleanup | 幂等，不残留资源 |
| CT-SP-006 | Conformance Suite | 所有新 Provider 执行同一契约集 |
| CT-KS-001 | Kuasar 默认创建 | 经 Bridge 调用上游 SDK，不直接调用 CH／sandbox-ctl |
| CT-KS-002 | 模板资源映射 | 请求规格与 template_id 精确对应 |
| CT-KS-003 | platform_exec Probe | 解析 Agent 真实结果，SDK 返回不代表 Probe 成功 |
| CT-KS-004 | pause／connect-resume | 公共 Sandbox ID 保持，语义和版本记录完整 |
| CT-KS-005 | Bridge 崩溃与对账 | 不假定沙箱消失，依据 CreateIntent／Domain 路由查询后清理 |
| CT-KS-006 | Node Observer 映射不可信 | Host per-sandbox 指标 unavailable，不猜测 PID |
| CT-KS-007 | 凭据和错误脱敏 | API Key／Token 不进入日志 |
| CT-KS-008 | Placement Domain Create 路由 | local／remote／spread 经 PlacementResolver 命中对应 Endpoint；通用 Spec 不含 Kuasar 私有字段 |
| CT-KS-009 | 生命周期 Domain 粘滞 | Probe／Execute／Info／Pause／ConnectResume／Delete 全部回到原 Domain；重启后路由可恢复 |
| CT-KS-010 | multi_pool 路由不确定 | 无法证明请求落入目标池时在 Create 前拒绝，不生成 NUMA 定量结果 |
| CT-KS-011 | NUMA 配置与实际证据不一致 | Capability 不升级为 supported，cell 返回 placement_verification_failed，不冒充 platform_default |
| CT-GUEST-001 | 协议版本不匹配 | 拒绝执行 |
| CT-GUEST-002 | 重复 start／stop 幂等键 | 不产生重复邻居 |
| CT-GUEST-003 | Guest 超时和取消 | 控制器保留错误并执行清理 |
| CT-GUEST-004 | 管理接口未认证 | 拒绝变更操作 |

## 19.6 采集器测试

| 测试 ID | 先行测试内容 | 通过标准 |
|---|---|---|
| UT-COL-001 | procfs fixture 解析 | PID／TID、CPU 和内存字段正确 |
| UT-COL-002 | 进程退出竞态 | 返回 terminated，不生成零值样本 |
| UT-COL-003 | cgroup 缺字段 | 字段级 unavailable，不影响其他字段 |
| UT-COL-004 | numa_maps | 只输出页面节点分布 |
| UT-COL-005 | PMU 不支持 | quality=unsupported，原因完整 |
| UT-COL-006 | NUMA 生效证据组合 | 分别解析 VMM CPU／内存掩码与 Guest RAM 页面；配置、掩码或页面不一致时不得标记 verified |
| CT-COL-001 | Inventory 映射 | run→Provider→Sandbox→node／PID／TID→cgroup→task 可追踪；不可信映射不用于归因 |
| IT-COL-001 | 已知 CPU 负载 | 观测值与负载方向一致 |
| IT-COL-002 | 已知文件写入 | Guest／Host 指标可关联，单位正确 |
| IT-COL-003 | 采集器崩溃 | 核心／可选采集失败处理符合规则 |
| IT-COL-004 | 采集开关对照 | 输出测量开销和有效性结论 |

## 19.7 控制器集成测试

| 测试 ID | 先行测试内容 | 通过标准 |
|---|---|---|
| IT-CTL-001 | EXP-CORE 矩阵展开 | 无邻居、D=1、核数顺序正确 |
| IT-CTL-002 | EXP-DENSITY 角色 | 全部活动沙箱为 Measured Worker |
| IT-CTL-003 | EXP-NEIGHBOR 角色 | Victim 唯一，Neighbor 不计 Goodput |
| IT-CTL-004 | NUMA 对照 | 除布局外配置不变 |
| IT-CTL-005 | 开环到达 | 发送速率不因响应变慢而自动下降 |
| IT-CTL-006 | cell 随机顺序 | 固定种子可复现 |
| IT-CTL-007 | 某 cell 失败 | 保留结果，其他 cell 按策略继续或终止 |
| IT-CTL-008 | 超时与强制清理 | 无 VM、线程和测试文件残留 |
| IT-CTL-009 | 校准压力不匹配 | 样本不进入定量图 |
| IT-CTL-010 | 可选采集缺失 | 运行 degraded 并列出缺口 |
| IT-CTL-011 | 跨平台校准隔离 | Host 指纹变化后拒绝直接复用压力参数 |
| IT-CTL-012 | 默认 Kuasar 路由 | 全实验只经过 SandboxPlatform，不产生直接 CH 调用 |
| IT-CTL-013 | 第三方 Provider 替换 | 不改 Controller 即可运行同一 Conformance 和 smoke 实验 |
| IT-CTL-014 | 通用 NUMA 请求端到端路由 | Controller 只提交通用 Placement；Adapter 选择 Domain，Handle 持久化，后续操作无跨 Endpoint 调用 |
| IT-CTL-M5-001 | EXP-XNEIGHBOR 矩阵与启动顺序 | count=0 基线去重；正式矩阵 50 cells/150 任务；全部邻居 running 且有首帧指标后才创建 Victim |
| IT-CTL-M5-002 | 跨沙箱失败清理 | 邻居或 Victim 失败均保留 failedCell；所有已创建沙箱停止压力并 Delete/ForceCleanup，无资源残留 |
| UT-RPT-M5-001 | 跨沙箱伤害统计 | 按 count/profile 输出样本、成功率、P50/P95、degradation_ratio 和 harm_pct；无基线时不填零或 panic |

# 20　真实环境 E2E 验收用例

## 20.1 E2E-M0：无性能结论的链路自检

前置：默认使用已部署、固定 release 的真实 Kuasar、可用模板、E2B SDK Bridge 和模板内 Guest Agent；KVM 和平台服务由 Kuasar 部署保证。

步骤：Provider 能力探测→解析 Template Binding→通过 E2B 创建沙箱→platform_exec Probe→执行最小固定任务→采集基础指标→kill。

通过标准：

- Kuasar、SDK 和 VMM 未被修改，release／组件版本记录完整；
- 全程无直接 CH／sandbox-ctl 调用；
- 公共 Sandbox ID、模板和任务 Inventory 完整；Host per-sandbox 映射不可用时明确降级；
- 任务结果、事件和指标可关联；
- 无资源残留；
- 报告明确标记 smoke。

## 20.2 E2E-M1-CORE

至少执行 1／2／4 vCPU 三个点，负载包含 WL-CPU-S 和 WL-CPU-P。

通过标准：

- 每个核数档位使用匹配的模板，平台返回和 Guest 可见核数一致；
- NUMA 条件按 Provider 能力固定或标记 platform_default；
- 无邻居且 D=1；
- 生成核数图及机读数据；
- CPU-S 不被人为加速；
- CPU-P 的实际 Worker 数符合配置；
- 重复运行结果具有可解释的波动和 CI。

该用例不要求必须出现加速，只要求测量真实。

## 20.3 E2E-M1-NEIGHBOR

Victim 固定执行 WL-MIX，分别运行 idle、cpu、memory_bandwidth、metadata_io、data_io、fsync 单邻居。

通过标准：

- 每类邻居实际压力可观测；
- Victim 任务输入和质量一致；
- 生成单邻居图；
- 压力未达标的数据不进入定量比较；
- 清理后 Victim 基线能够恢复，或解释不可恢复原因。

## 20.4 E2E-M2-DENSITY

至少四个密度点，包含一个接近资源拐点的区间；全部活动沙箱执行可计分任务。

通过标准：

- 活动密度、OCR 和任务到达符合配置；
- P95、成功率、Goodput 计算正确；
- 生成密度图和 D_SLO；
- 失败与超时未删除；
- Host 控制面资源未计入被测核集合。

## 20.5 E2E-M2-NUMA

前置：Host 至少暴露两个 NUMA 节点；按 6.2.8 配置 local、remote、spread placement 片段，并按 6.2.9 配置三个可路由 Domain；所有 Domain 使用相同 Kuasar release、SDK、模板逻辑内容和资源规格。每 Domain 的 canary Create／Probe／放置验证已通过，正式测试具备可信 VMM／Guest RAM 映射。

本用例使用的 Kuasar 配置—证据对照如下，实际 CPU 列表和节点号由 Host 拓扑替换：

| Domain | Kuasar 部署配置 | Create 目标 | 必须取得的实际证据 |
|---|---|---|---|
| local-n0 | AllowedCPUs=node0 CPUs；AllowedMemoryNodes=0；NUMAPolicy=bind；NUMAMask=0 | local-n0 Endpoint | VMM CPU 在 node0，可识别 Guest RAM 页面在 node0 |
| remote-n0-mem1 | AllowedCPUs=node0 CPUs；AllowedMemoryNodes=1；NUMAPolicy=bind；NUMAMask=1 | remote-n0-mem1 Endpoint | VMM CPU 仍在 node0，可识别 Guest RAM 页面在 node1 |
| spread-n0-n1 | AllowedCPUs=node0＋node1 CPUs；AllowedMemoryNodes=0-1；NUMAPolicy=interleave；NUMAMask=0-1 | spread-n0-n1 Endpoint | CPU 集合跨两节点，Guest RAM 页面分布符合预声明 spread 规则 |

步骤：

1. 执行 Capabilities 和静态路由准入，记录 Domain、Endpoint 别名、drop-in 摘要、CPU／内存节点和 NUMA distance；
2. Controller 以相同通用 SandboxSpec 分别请求 local、remote、spread，仅 Placement.mode 不同；
3. 每 Domain 通过原 E2B Endpoint Create 和 Probe，保存 SandboxHandle 与公共 Sandbox ID；
4. 预热后采集 VMM／TID CPU 掩码、内存掩码、cgroup cpuset 和可识别 Guest RAM 的 `numa_maps`；
5. 放置验证通过后运行相同 Victim 负载；验证失败则停止测量并清理，该 cell 记为 `placement_verification_failed`；
6. 通过原 Domain kill，并检查没有跨 Endpoint 操作或资源残留。

通过标准：

- local／remote 使用相同 CPU 节点与集合，只有 Guest RAM 节点按实验定义变化；spread 的 CPU／内存跨节点策略和实际分布符合预声明规则；
- 配置、实际掩码和页面位置证据均保存，不能只凭 drop-in 文本或 Endpoint 名称判定布局；
- Create／Probe／Execute／Delete 命中同一 Domain；专项 ConnectResume 验收时也必须恢复原 Domain；
- 三种模式均有有效数据时生成 NUMA 劣化图；任一模式缺失或验证失败时保留原始结果并输出缺口，不生成伪造的完整对照；
- PMU 不可用时报告降级，但不得伪造远端访问比例；
- 静态 Kuasar drop-in 由部署方管理，本系统不得在测量窗口修改；新增组件若临时变更自有 affinity，测试结束后必须恢复。

## 20.6 E2E-M2-MIXED

运行至少一种 CPU＋MEM＋FIO 混合邻居；仅在 Provider 声明并可验证 shared／isolated 能力时执行两种存储对照。

通过标准：

- 生成混合邻居结果；
- 单资源与混合结果分别展示；
- 不用相加模型替代混合实测；
- 请求存储对照时，存储隔离必须实际生效；默认 Kuasar 无法验证时仅运行 `platform_default` 或已验证模式，并输出对照缺口，不得伪造另一种存储结果。

## 20.7 E2E-M3-TRACE

输入一段真实 Agent 资源轨迹，分别运行真实邻居和统计回放邻居。

通过标准：

- 轨迹版本、来源和许可元数据完整；
- 目标／实际资源序列可比较；
- 有能力数据的核心图按真实轨迹重新生成，其余图说明缺口；
- 合成与真实 Victim P95 差异单独报告；
- 统计回放明确标记“资源行为等效”。

## 20.8 E2E-PLATFORM：原始命题最终裁决

前置：至少两台符合目标配置的平台，或明确声明本阶段无法执行。

通过标准：

- 两平台分别通过核心实验有效性校验；
- 负载、质量和 SLO 一致；
- 校准文件不跨 Host 指纹误用；
- 输出两平台有数据支撑的核心图、最优密度、Goodput、P95 和可用成本数据；
- 单平台或配置不可比时输出 `unresolved_requires_second_platform`，不得生成平台排名。

## 20.9 E2E-KUASAR：默认 Provider 专项验收

在固定 aggregate release 的真实 Kuasar 环境执行：

1. Bridge 健康、版本和凭据校验；
2. 通过模板创建沙箱并执行真实命令 Probe；
3. 运行 Victim 与一种 Neighbor；
4. Pause 后通过 connect 恢复同一公共 Sandbox ID（作为能力测试，不计入评分）；
5. kill 并验证清理；
6. 可选 Node Observer 对账；
7. 若配置 Placement Domains，逐 Domain 执行 Create／Probe／ConnectResume／kill，核对全部操作命中原 Endpoint；完整性能对照另按 E2E-M2-NUMA 验收。

通过标准：SDK 无 fork／Patch；无直接内部组件调用；模板规格与请求一致；公共 ID、Placement Domain 和 Trace 可追踪；生命周期操作无跨 Endpoint 误路由；敏感信息不泄露；Observer 缺失只影响 Host 归因，不影响其他有效结果，但正式 NUMA cell 仍必须满足其更严格的证据要求。

# 21　分阶段开发计划与出口条件

## 21.1 M0：契约与测试骨架

先写并通过：UT-CFG、UT-DATA、UT-STAT 的纯函数部分，以及 Fake SandboxPlatform／Fake Kuasar Bridge／Fake Guest 的基础契约测试。

实现：

- Go 工程、CLI 骨架、配置模型；
- 数据模型和 JSONL 读写；
- Provider Registry、SandboxPlatform SPI 和 Conformance Suite；
- Fake SandboxPlatform／Kuasar E2B Bridge／Guest；
- Kuasar SDK Bridge 协议骨架，包括 `placement_domain_id` 和多 Endpoint Client 池契约；
- Placement Domain 配置 Schema、Fake Domain 路由，以及包含 NUMA 证据的 procfs／sysfs fixtures；
- CI、格式化、静态检查和测试覆盖率报告；
- capabilities 和 validate 命令。

出口条件：

- 普通 CI 无 root／KVM 可运行全部 UT／CT；
- 非法配置在任何平台沙箱操作前失败；
- Fake 接口错误语义完整；
- 尚无真实性能结论。

## 21.2 M1：单沙箱、单邻居和两张基础图

先写并通过：Worker、cgroup／proc 采集、EXP-CORE／EXP-NEIGHBOR、E2E-M1 测试，再完成实现。

实现：

- 默认 KuasarSandboxAdapter 和长期驻留 E2B SDK Bridge；
- Kuasar Template Binding、platform_exec、基础 Capabilities 和单 Domain Handle 路由持久化；
- Guest Agent 和 Victim Runner；
- 五类 Worker；
- 单邻居 Phase Scheduler；
- Host／Guest 基础采集；
- 校准器；
- EXP-CORE、EXP-NEIGHBOR；
- 图一基础版和图四单邻居版。

出口条件：

- E2E-M0、E2E-KUASAR、E2E-M1-CORE、E2E-M1-NEIGHBOR 通过；
- 所有生成图可追溯到原始数据；
- 无 Kuasar、E2B SDK、CH 或其他平台组件修改，无直接 CH 调用；
- 可选指标缺失均有结构化说明。

## 21.3 M2：密度、NUMA 能力门控和四图框架

先写并通过：多沙箱编排、NUMA 能力门控、混合邻居、密度统计、四图和 E2E-M2 测试，再完成实现。

实现：

- 多沙箱 Inventory 和并发控制；
- 开环到达和突发调度；
- Kuasar PlacementResolver、多 Endpoint E2B Client 池、Domain 模板绑定和生命周期路由恢复；
- Kuasar 原生 NUMA drop-in 配置样例、multi_endpoint 支持及可选 multi_pool 确定性路由门控；
- VMM CPU／内存掩码和 Guest RAM 页面验证；未配置或证据不足时输出结构化缺口；
- 按 Provider 能力执行 shared／isolated 存储；
- 混合 Profile；
- PSI、Perf／eBPF 可选增强；
- 四张核心图的统一生成框架；对 Provider 不支持的数据显式输出缺图原因。

出口条件：

- E2E-M2-DENSITY、MIXED 核心用例通过；Kuasar 已配置三个 NUMA Domain 时 E2E-M2-NUMA 必须通过，未配置或证据不足时明确输出 `unconfigured／configured_unverified／placement_verification_failed`；shared／isolated 对照仍按实际能力门控；
- 有数据支撑的核心图和 CSV／JSON 一致，缺图原因完整；
- 无效、降级、压力不匹配样本处理正确；
- 运行后 Host 无残留配置。

## 21.4 M3：真实轨迹与代表性验证

先写并通过：轨迹 Schema、回放、同步、真实／合成对照和 E2E-M3 测试，再完成实现。

实现：

- 真实资源轨迹导入器；
- 操作级或统计级回放；
- 轨迹版本和许可元数据；
- 合成／真实资源序列比较；
- 有数据支撑的真实轨迹图、缺图说明和偏差报告；
- EXP-PLATFORM 跨平台对照与原始命题裁决报告。

出口条件：

- E2E-M3-TRACE 通过；
- 第二平台可用时 E2E-PLATFORM 通过；不可用时明确保留原始命题为未决；
- 回放误差不隐藏；
- 不将统计回放宣传为完整 Agent 行为；
- 全部历史 UT／CT／IT／E2E 回归通过。

# 22　完成定义（Definition of Done）

每个组件和阶段只有同时满足以下条件才算完成：

- 对应测试先于实现提交；
- 所有单元和契约测试通过；
- 对应集成和真实环境测试通过，或有明确能力跳过原因；
- 无手工修改测试结果；
- 配置、数据、事件和图表可追踪；
- 错误、超时和清理路径经过测试；
- Kuasar、E2B SDK、VMM 及其他沙箱平台组件未被修改；
- 缺失指标没有被伪造；
- 文档、示例配置和 CLI 帮助同步更新；
- 可从运行目录离线重建统计和报告。

# 23　沙箱平台无侵入方案的指标缺口与决策项

以下缺口不得由开发 Agent 自行“补齐算法”后冒充实测。未作出新决策前，按表中的默认降级方式实现，不阻塞 M0～M2。

## GAP-01：平台内部 virtio 请求级排队与处理时间

**现状：**不修改 Kuasar／VMM 时，无法保证获得每个请求的 enqueue、backend start、backend complete 和 guest complete。

**默认实现：**

- 采集 Guest 文件／块层时延；
- 采集 Guest 块层、Host 块层、经验证归属的运行时／VMM 线程和存储聚合指标；
- 输出区间级分解和 `unattributed_latency_ms`；
- 报告只称“Guest／Host 区间归因”。

**不能宣称：**已精确测得每个请求的平台内部或 VMM 耗时。

**待决策：**

- A：接受区间归因，保持完全无侵入（默认）；
- B：未来单独立项，讨论是否允许平台／VMM Trace；不属于当前实现；
- C：引入外部存储／设备追踪方案，但仍需验证请求级关联能力。

## GAP-02：每沙箱 实际本地／远端内存访问比例

**现状：**平台放置声明、可验证的 affinity／Memory Zone 和 `numa_maps` 能说明配置与页面位置，不等于实际访问比例；默认 Kuasar 公共入口还可能不提供这些细节。

**默认实现：**

- 保存配置、页面节点分布和 Host 节点统计；
- 若 PMU 支持，采集对应粒度的本地／远端事件；
- 只有平台聚合数据时标记 `aggregate_only`；
- 使用 local／remote 干预后的性能恢复量作为因果证据。

**不能宣称：**由页面位置推算出了每沙箱 远端访问百分比。

**待决策：**接受无 per-VM 比例，或提供特定平台的 PMU／硬件 QoS 能力。

## GAP-03：每沙箱 内存带宽与 LLC 占用

**现状：**部分平台只提供整机或每核事件，无法稳定归属到 VM。

**默认实现：**输出 per-core／整机指标和 Victim 性能响应；无法归属时不生成 per-VM 数值。

**待决策：**是否针对具体处理器启用可用 PMU、uncore 或硬件 QoS／监控机制。

## GAP-04：任意 Guest 工具的文件系统调用时延

**现状：**新增 Guest Agent 能精确计时自身发起的操作，但不能自动覆盖任意第三方 Agent 工具。

**默认实现：**

- 对内置 Victim／Neighbor 操作精确计时；
- 对外部工具只采集 Guest 聚合指标；
- Guest eBPF 可用时增加系统调用和 VFS 事件。

**不能宣称：**仅凭 Agent 自采集就覆盖所有 Guest 文件操作。

**待决策：**是否允许在 Guest 启用 eBPF、加载相应权限和内核依赖。

## GAP-05：每沙箱 精确运行队列时延

**现状：**PSI、cgroup throttled 和线程状态可反映压力，但不等于每沙箱 run queue latency 分布。

**默认实现：**报告基础压力指标；Host eBPF 可用时增加 TID 级调度事件。

**待决策：**是否将 Host eBPF 作为正式性能环境的必装能力。

## GAP-06：异步写回的每沙箱 精确归属

**现状：**共享文件系统、内核写回线程和外部设备进程可能使归属不完整。

**默认实现：**输出 cgroup 数据、设备聚合 dirty／writeback 和归属完整性警告；不按比例分摊。

**待决策：**接受设备级证据，或为关键实验使用独立存储／独立设备。

## GAP-07：外部 virtiofsd／vhost-user 进程指标

**现状：**资源可能不在 CH 主进程和其 TID 中。

**默认实现：**配置显式 PID／进程组／cgroup 映射；无法识别时标记 `external_device_unattributed`。

**待决策：**是否要求部署侧提供固定外部进程清单和专属 cgroup。

## GAP-08：Guest 内 PMU／perf 硬件事件

**现状：**是否可用取决于沙箱平台、VMM、KVM、Host 内核和处理器能力。

**默认实现：**启动时能力探测；不可用时使用 Host perf，并明确无法获得 Guest 进程级硬件事件。

**待决策：**是否将 Guest PMU 能力作为特定实验的强制准入条件。

## GAP-09：NUMA-IO 的精确线程放置

**现状：**并非所有 VMM／设备版本都能可靠识别 I/O 线程角色，IRQ 亲和性也可能需要额外权限。

**默认实现：**仅对明确配置的 TID 执行；无法验证时跳过 `io_remote`，保留 local／remote／spread 三种主对照。

**待决策：**是否由部署侧提供 I/O TID／IRQ 映射和修改权限。

## GAP-10：跨 Guest／Host 的每请求精确时间关联

**现状：**统一时钟误差、virtio 异步处理和缺少请求 ID 传播会影响逐请求关联。

**默认实现：**使用 task_id、trace_id、时间窗口和单调时钟持续时间做区间关联，记录同步误差；不强行拼接逐请求链路。

**待决策：**接受区间级 Trace，或未来设计跨组件请求关联协议。

## GAP-11：Kuasar 公共 API 不保证提供 Host PID／TID／cgroup 映射

**默认实现：**启用新增只读 Node Observer；未启用或映射不可信时，只使用平台公开数据、Guest 自采集和节点聚合指标，Host per-sandbox 指标为 unavailable。

**待决策：**是否允许在计算节点部署 Observer，以及由谁维护各 release 的可信映射。

## GAP-12：Kuasar NUMA 部署配置不等于单次 Create 动态参数或实际生效证据

**现状：**Kuasar 原生部署层支持通过资源池 placement 片段和 systemd drop-in 配置 CPU／NUMA 绑定，但 E2B Create 不应被假设为接受 `local／remote／spread` 动态参数。配置声明、进程掩码和 Guest RAM 实际页面位置是三个不同证据层级。

**默认实现：**按 6.2.8／6.2.9 使用 `multi_endpoint` Placement Domains；可选 `multi_pool` 必须证明确定性路由。每 Domain 先执行 canary，正式 cell 再验证 VMM 掩码和 Guest RAM 页面。未配置时使用 `platform_default`；已配置但证据不足时输出 `configured_unverified`，不得生成对应 NUMA 定量图，也不得通过直接操作 CH 绕过。

**待决策：**生产环境采用多实例还是可确定性路由的多资源池，以及由谁维护各 release 的 unit drop-in、模板同步和 Observer 映射。

## GAP-13：创建时资源覆盖与模板规格绑定

**默认实现：**按 Kuasar 模板构建时的资源声明进行精确 Template Binding；每个核数档位需要独立 READY 模板，缺失时 cell 无效并说明。

**待决策：**由部署方预建全部模板，或在所用平台版本明确支持创建时资源覆盖后增加对应 Capability 和测试。

## GAP-14：Kuasar release 自带 VMM 与版本完整性

**现状：**Kuasar 组件可以独立发布，aggregate release 选择具体组件组合，VMM 由平台内部管理。

**默认实现：**固定 aggregate release、E2B SDK 和模板版本，记录平台声明的组件版本；只有 Observer 能可信读取时才记录 VMM 哈希。不要求它是上游原版 CH，也不直接校验内部启动参数。

**待决策：**是否要求部署方额外提供完整 release 资产校验清单作为实验准入材料。

# 24　安全、资源保护与清理

系统仅在隔离测试环境运行，必须实现：

- Guest 管理接口、Kuasar E2B 和 Node Observer 认证；
- 平台 API Key、Token、TLS 材料和日志脱敏；
- 每 Placement Domain 的凭据和 Client 隔离；原 Domain 路由失败时禁止回退默认 Endpoint 执行 Info／Connect／Delete；
- Kuasar unit drop-in 和资源池配置由部署方管理，本系统只读取经授权的配置摘要和运行证据，不在测量窗口改写；
- 配置文件路径和资源上限校验；
- CPU、内存、文件数量、磁盘容量和运行时长上限；
- 专用测试目录和文件前缀；
- OOM、磁盘写满和存储故障检测；
- 超时取消、平台沙箱强制回收和 Bridge 对账清理；
- 本新增组件变更的 Host affinity、cgroup 和 IRQ 配置恢复；不得修改平台自有配置；
- 失败产物保留策略；
- 不读取或公开用户敏感文件内容；
- 日志默认只保存操作元数据和内容哈希。

清理本身也必须具备 IT／E2E 测试，不能只测试成功路径。

# 25　性能测量开销控制

1. 常规 proc／cgroup 采样默认低频，可配置；
2. `smaps_rollup`、PMU 和 eBPF 采用独立采集档位；
3. 每类高开销采集器执行开启／关闭对照；
4. 记录采集器自身 CPU、内存和文件写入；
5. 报告测量窗口内的采集开销；
6. 超过实验配置阈值时，运行降级或无效；
7. 不在测量窗口生成 PNG、压缩大型日志或执行非必要哈希扫描；
8. 原始结果先写入独立结果盘，避免与被测文件 I/O 共用设备；若无法隔离，必须披露。

# 26　建议代码模块边界

以下不是强制目录名，但模块依赖方向必须保持：

```text
cmd/                    CLI 与 Guest Agent 入口
internal/config/        配置、校验和 resolved hash
internal/domain/        Experiment、Task、Metric、Inventory 类型
internal/platform/      SandboxPlatform SPI、Registry 和 Conformance
internal/platform/kuasar/ 默认 Kuasar Adapter、PlacementResolver、Domain 路由与模板绑定
bridge/kuasar_e2b/      Python 上游 E2B SDK Bridge、多 Endpoint Client 池（无 SDK Patch）
internal/platform/ch/   可选 direct CH Provider，默认禁用
internal/observer/      可选只读 Node Observer 客户端／服务端
internal/guest/         Guest 控制协议与 platform_exec 映射
internal/workload/      Victim 负载与阶段轨迹
internal/neighbor/      CPU／Memory／File／Persistence Worker
internal/controller/    矩阵、编排、开环到达和清理
internal/collect/       proc、cgroup、Guest、perf、eBPF
internal/calibrate/     压力校准与有效性
internal/analyze/       统计、SLO、有效密度和劣化率
internal/report/        CSV、JSON、PNG 和 Markdown
internal/capability/    能力探测与降级决策
tests/fixtures/         Fake、procfs、统计和报告测试数据
tests/e2e/              真实 Kuasar 与其他 Provider 验收测试
```

依赖要求：

- `domain` 不依赖 Kuasar、CH、Linux 文件路径或绘图库；
- `analyze` 只依赖 domain 和统计数据；
- `report` 不调用控制器或重新运行实验；
- `controller` 只通过 SandboxPlatform、Guest 和 Collector 接口操作；
- Provider 私有类型不得泄漏到 controller、domain、analyze 或 report；
- Linux 专有实现与纯逻辑分离，保证普通 CI 可测试。

# 27　非功能要求

## 27.1 可复现性

- 固定种子和 resolved config；
- 版本化 Profile、负载、轨迹和校准文件；
- 保存原始结果；
- 离线报告可重复；
- 环境关键参数完整披露。

## 27.2 可扩展性

- 新 Worker 实现统一接口；
- 新沙箱平台实现 SandboxPlatform 并通过 Conformance Suite，不需要修改 Controller；
- 首版默认并实际验证 Kuasar；direct CH 仅可选参考；
- 新采集器通过 CapabilitySet 注册；
- 新图表只消费已验证数据；
- 新平台通过 Capability Profile 增加 PMU 事件，不修改核心统计逻辑。

## 27.3 可观测性

系统自身必须输出：

- 当前 cell、VM 和任务状态；
- 采集器状态；
- 失败与重试；
- 清理进度；
- 实际压力与目标偏差；
- 运行降级和无效原因。

## 27.4 可靠性

- 所有外部调用有超时；
- 启动、停止和清理使用幂等键；
- 进程退出和文件消失按正常竞态处理；
- 单 cell 失败不得破坏已完成 cell 的数据；
- 报告生成失败不影响原始结果保存。

# 28　开发 Agent 的最终交付清单

开发完成后应交付：

1. 完整源码和构建说明；
2. Host 控制器与 Guest Agent 二进制构建方式；
3. 单元、契约、集成和 E2E 测试；
4. Fake SandboxPlatform、Fake Kuasar Bridge、Fake Guest 和 fixtures；
5. SandboxPlatform SPI、Provider Registry、Conformance Suite、默认 Kuasar Adapter、PlacementResolver、Domain 路由持久化和多 Endpoint E2B SDK Bridge；
6. Kuasar 示例配置、Template Binding、local／remote／spread systemd drop-in、multi_endpoint／multi_pool 配置样例和可选 Node Observer 接口；
7. 示例 Experiment Descriptor；
8. 五类 Worker 和至少一个 WL-MIX 示例；
9. 校准文件 Schema 和示例；
10. capabilities、validate、calibrate、run、analyze、report、clean 命令；
11. M1 两张基础图、M2 有数据支撑的核心图、M3 对照图及跨平台命题裁决报告；
12. 每项指标的来源、单位和 quality；
13. 指标缺口和降级报告；
14. 测试执行记录及阶段出口检查表；
15. 无 Kuasar、E2B SDK、Cloud Hypervisor 或其他平台组件修改的证明：release、版本、可取得哈希和交互方式清单；
16. 已知限制和后续工作，不得隐藏在代码注释中。

# 29　开发 Agent 开工检查表

开发 Agent 应在开始编码前逐项确认：

- [ ] 已读取并接受“不修改沙箱平台、SDK 或 VMM”的硬约束；
- [ ] 默认 Provider 是 kuasar_sandbox，Controller 不直接调用 Kuasar 内部组件或 CH；
- [ ] 新平台只需实现 SandboxPlatform 并通过 Conformance Suite；
- [ ] Kuasar 使用固定 release、上游 E2B SDK 和精确 Template Binding；
- [ ] Controller 只提交通用 Placement，Kuasar Adapter 负责 Domain 路由，后续生命周期操作不跨 Endpoint；
- [ ] NUMA 模式具有配置、VMM 掩码和 Guest RAM 页面三层证据，configured_unverified 不进入定量图；
- [ ] 已建立需求 ID→测试 ID→实现模块的追踪表；
- [ ] 已先实现 Fake、fixtures 和失败测试；
- [ ] 普通 CI 不依赖 KVM 和 root；
- [ ] 真实 E2E 与性能测试分离；
- [ ] density 与 neighbor 的 Goodput 语义不同且测试覆盖；
- [ ] AE2EL、TTI、TEL 不由 API 返回时间简单替代；
- [ ] 缺失指标不填零、不插值、不伪造；
- [ ] 正式邻居压力使用校准后的开环配置；
- [ ] 失败、超时和重试样本保留；
- [ ] 已生成图表及缺图说明可由原始结果与 CapabilityReport 离线重建；
- [ ] 每阶段达到出口条件后才继续。

# 30　参考接口资料

默认实现以部署环境固定的 Kuasar aggregate release、对应组件文档和上游 E2B SDK 版本为准：

- Kuasar Sandbox 项目与入口说明：<https://github.com/kuasar-sandbox/kuasar-sandbox>
- Kuasar Quick Start：<https://github.com/kuasar-sandbox/kuasar-sandbox/blob/main/docs/quickstart.md>
- Kuasar 部署、资源池与 NUMA／CPU placement 验收：<https://github.com/kuasar-sandbox/kuasar-sandbox/blob/main/docs/deployment_zh.md>
- Kuasar node-infra 多实例与资源池部署：<https://github.com/kuasar-sandbox/kuasar-sandbox/blob/main/docs/node-infra_zh.md>
- Kuasar 多资源池和 `AllowedCPUs`／`AllowedMemoryNodes` 配置示例：<https://github.com/kuasar-sandbox/kuasar-sandbox/blob/main/node-infra/examples/README_zh.md>
- Kuasar multi-pool Conductor 配置样例：<https://github.com/kuasar-sandbox/kuasar-sandbox/blob/main/node-infra/examples/multi-pool/50-platform.yaml>
- systemd NUMAPolicy／NUMAMask 等执行配置：<https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html>
- systemd AllowedCPUs／AllowedMemoryNodes 资源配置：<https://www.freedesktop.org/software/systemd/man/latest/systemd.resource-control.html>
- 上游 E2B SDK：<https://github.com/e2b-dev/E2B>

以下资料仅供可选 `cloud_hypervisor_direct` Provider 使用，默认 Kuasar 路径不得调用：

- Cloud Hypervisor API 文档：<https://github.com/cloud-hypervisor/cloud-hypervisor/blob/main/docs/api.md>
- Cloud Hypervisor CPU affinity／topology：<https://github.com/cloud-hypervisor/cloud-hypervisor/blob/main/docs/cpu.md>
- Cloud Hypervisor Memory／NUMA 配置：<https://github.com/cloud-hypervisor/cloud-hypervisor/blob/main/docs/memory.md>

---

**规格结束。实现顺序固定为：测试契约→M0→M1→M2→M3。默认通过 kuasar-sandbox E2B 兼容入口运行，其他平台通过 SandboxPlatform SPI 扩展。任何阶段均不得修改沙箱平台、SDK 或 VMM，也不得绕过 Provider 直接操作内部组件。**
