# 多人 / 多 Agent 协作规范

目标是让任何工程师或 AI agent 都能在不破坏实验证据、不泄露凭据、不修改上游平台的前提下协作。开始改动前先读[顶层规格](../../Agent沙箱资源消费模式评测系统_TDD开发规格说明书.md)、[需求追踪表](../../sandbox-bench/TRACEBILITY.md)和本文件。

## 工作区与责任边界

1. 本仓库交付只包含顶层文档、`sandbox-bench/` 和 `deploy/ks-site/` 等受顶层 Git 管理的内容。
2. `accelerator/`、`cloud-hypervisor/`、`connector/`、`erofs-utils/`、`go-erofs/`、`guest-runtime/`、`kuasar-sandbox/`、`linux/`、`orchestrator/`、`rocksdb/`、`sandboxer/` 是 **11 个独立上游 clone，必须零改动**。它们有自己的 `.git`，顶层 `.gitignore` 排除不代表可以修改。
3. 平台交互只能经 SandboxPlatform SPI 和公开 E2B API；禁止直接调用内部 `sandbox-ctl`、VMM socket、LD_PRELOAD、二进制 Patch 或私有存储格式。
4. 多 agent 并行时先划分文件/目录所有权，不要同时改同一配置、同一测试或同一 run 目录。共享正式 Host 同一时间只跑一个实验批次。
5. 每次开工先执行 `git status --porcelain`，记录已有未提交文件；不要把别人的改动当成自己的，也不要覆盖。

## TDD：合同测试就是契约

行为变更按固定顺序进行：

1. 在 [TRACEBILITY](../../sandbox-bench/TRACEBILITY.md) 找到需求 ID、测试 ID 和实现模块；新行为先补追踪关系。
2. **先改/新增测试并确认它因旧行为而失败**，再写最小实现；不得先改实现后删断言，不得放宽确定性断言来迁就错误行为。
3. 普通单元/契约测试不得依赖 root、KVM、真实 Kuasar 或机器实时 `/proc`；使用 Fake 和固定 fixtures。
4. 真实 E2E 与 smoke 分开，Mock 结果不能冒充实机证据；缺少能力时输出结构化 unavailable/unsupported，不填零、不插值。
5. 改指标、矩阵、超时、预热、重试或清理语义时，同时更新相关合同测试、文档和追踪表。

M4 的六个核心契约测试文件如下，改对应行为必须先改这些测试：

| 文件 | 保护的核心契约 |
|---|---|
| [`internal/config/m4_test.go`](../../sandbox-bench/internal/config/m4_test.go) | v2 默认值：5 runs、12 tasks、预热、600 秒等配置语义 |
| [`internal/controller/m4_test.go`](../../sandbox-bench/internal/controller/m4_test.go) | v2 工作负载解析与 600 秒超时向 Guest 传递 |
| [`internal/platform/kuasar/m4_test.go`](../../sandbox-bench/internal/platform/kuasar/m4_test.go) | Execute 超时转换为 Bridge deadline |
| [`internal/controller/warmup_test.go`](../../sandbox-bench/internal/controller/warmup_test.go) | 实验级预热同构、落盘、标记和正式结果分离 |
| [`internal/report/warmup_test.go`](../../sandbox-bench/internal/report/warmup_test.go) | 预热任务从所有汇总统计中排除 |
| [`internal/report/duration_validity_test.go`](../../sandbox-bench/internal/report/duration_validity_test.go) | v2 时长带有效性、警示与不阻断有数据图表 |

支撑测试同样不能绕过：

- [`internal/workload/v2_test.go`](../../sandbox-bench/internal/workload/v2_test.go)：固定工作量、输入摘要、阶段指标和可选真实时长标定。
- [`internal/neighbor/io_test.go`](../../sandbox-bench/internal/neighbor/io_test.go)：持久化写量及 fdatasync 行为。
- [`bridge/kuasar_e2b/tests/test_contract.py`](../../sandbox-bench/bridge/kuasar_e2b/tests/test_contract.py)：UDS 协议、Domain 粘滞、幂等、脱敏和 600 秒 deadline。

普通回归命令：

```bash
cd /path/to/bindu/sandbox-bench
go test ./...

cd bridge/kuasar_e2b
python3 -m venv /tmp/sandbox-bench-contrib-venv
/tmp/sandbox-bench-contrib-venv/bin/pip install -r requirements.txt
PYTHONPATH=src /tmp/sandbox-bench-contrib-venv/bin/python -m pytest tests
```

只有对应测试、静态检查和必要的真实环境验收通过后，行为变更才算完成。不得通过 `go test` 的缓存结果替代改动后的实际回归，可使用 `go test -count=1 ./...` 强制重跑。

## 凭据与实验产物永不入库

以下文件只需本地配置，**永不读取到回复/日志、永不展示具体值、永不提交**：

- `deploy/ks-site/credentials.env`
- `deploy/ks-site/e2b_api_key`
- `deploy/ks-site/bridge.json`

同样永不入库：

- `sandbox-bench/runs/`：原始 run、JSONL、manifest、离线报告；
- `sandbox-bench/.sandbox-bench/`：路由、CreateIntent/Handle 和幂等缓存；
- 临时构建结果、日志、虚拟环境及任何包含凭据的本地副本。

不要绕过 `.gitignore` 强制添加这些路径。文档可以提文件名、作用、路径和“需本地配置”，但不能出现密钥值。实验 YAML、resolved config、manifest、报告和提交信息也只能保留凭据引用/摘要，不能保留内容。归档报告只放 `summary.md`、逐任务 CSV 和 SVG 等审查后的非敏感产物。

提交前至少检查：

```bash
cd /path/to/bindu
git status --porcelain
git diff --check
git diff --name-only
```

如果状态里出现意外文件，先确认来源；不要批量 `git add .` 代替审查。

## 实验与 smoke 纪律

1. **烟测使用独立 `experiment_id`**，并使用独立 `run_dir`；不能复用正式 ID 或把 smoke 数字写入正式报告。缩小样本不等于性能结论。
2. **每次新跑/重跑前**在 `sandbox-bench/` 执行：

   ```bash
   rm -rf .sandbox-bench
   ```

   该目录只是本地适配器缓存；不要删除 `runs/` 中的历史结果。
3. 正式 run 必须保留失败、超时、质量失败和基础设施异常；成功率分母不得剔除它们。SLO 失败与执行失败分别报告。
4. 重试使用独立 attempt 目录和全矩阵随机序，按正常 `task_id` 成功优先合并，并做整 cell 覆盖验收；详见[重试—合并方法论](experiments.md#重试合并方法论)。
5. 不在正式测量窗口重建模板、重启 ks-site、生成大型压缩包或运行另一个实验。
6. 校准文件绑定 Host/内核/release/Guest/负载等适用键，不能跨 Host 复制 L1-L3 数值冒充本地校准。

## 连续失败 3 次：停手并保护现场

同一阻塞问题连续 **3 次** run/attempt 失败后，不得继续“再试一次”。立即停止后续实验和自动重试，保留现场并升级给负责人：

- 保留每个 attempt 的 `run_dir`、终端返回码、错误类别、开始/结束时间和所用配置摘要；不要删除失败 JSONL。
- 记录 ks-site/Bridge/registry 状态、release/SDK/模板版本和最近是否发生容器重启；不得打印凭据文件或敏感环境变量。
- 按正常契约清理仍存活的沙箱，但不要清空日志、删除 run、重建整个站点或修改校准值来掩盖故障。
- 若涉及 ks-site 重启，按[固定恢复流程](../deploy/ks-site.md#容器重启后的固定恢复流程)逐步验证；恢复探针未通过前不开放正式实验。
- 由负责人根据三次共同错误类别决定修复、校准或硬件/平台升级；修复后先用独立 smoke，再恢复正式矩阵。

## 给 AI agent 的特别提示

1. **禁止用 `git checkout -- <file>`、`git restore <file>`、`git reset --hard` 或 `git clean -f` 处理未提交交付文件。**这些操作可能直接销毁另一 agent 或用户的工作。
2. 需要切换任务或隔离改动时，先确认文件所有者，由所有者 **commit**，或在获得会话授权后用 `git stash push -u -m "中文：保全未提交工作"` 保全；完成后及时恢复并核对。若当前会话明确禁止 commit/stash，就停止并请求负责人处理，不能改用删除命令。
3. 不要把另一个 agent 的未完成文件当作“脏工作区”清理；开工和交活都列出自己实际修改的路径。
4. 不读取凭据三件套内容，不运行会打印全部环境的命令，不把秘密放入 shell 回显、测试输出或提交信息。
5. 不执行真实正式实验来“验证文档”；真实 run 需要独占 Host、明确授权和完整前置条件。普通文档变更用链接检查、命令静态核对和普通测试验证。
6. 遇到规格与代码不一致时，以已验证代码/原始 run 为事实记录差异，不要静默修改规格或伪造数据。

## 提交与评审

- 提交信息使用**中文概述**，说明行为和验证范围，例如：`文档：整理 M4 v2 实验与站点恢复指南`、`控制器：保留密度 worker 失败结果`。
- 一个提交聚焦一个逻辑变更；测试先行记录、实现、配置和文档应能相互追踪。
- 评审至少检查：合同测试是否先改、失败样本是否保留、凭据是否脱敏、上游是否零改动、报告数字能否追溯到 run、文档命令与相对链接是否有效。
- 不把他人的未提交改动纳入自己的提交；多人/多 agent 汇总时由指定负责人统一提交。
