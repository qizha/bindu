# M0 需求追踪表

范围仅含 `sandbox-bench/`。所有 UT/CT 均使用纯函数、内存 Fake 或固定 fixtures，不访问真实 Kuasar、KVM 或机器 `/proc`。

| 需求 ID（规格章节） | 测试 ID | 实现模块 |
|---|---|---|
| CFG-001：最小配置与默认值（§10） | UT-CFG-001 | `internal/config/parse.go`, `types.go` |
| CFG-002：未知字段路径（§10） | UT-CFG-002 | `internal/config/parse.go` |
| CFG-003：矩阵创建前校验（§10） | UT-CFG-003 | `internal/config/validate.go` |
| CFG-004：release/SDK 固定（§10） | UT-CFG-004 | `internal/config/validate.go` |
| CFG-005：OCR 独立分组（§4, §7.2） | UT-CFG-005 | `internal/config/validate.go` |
| CFG-006：校准文件准入（§10, §15） | UT-CFG-006 | `internal/config/validate.go` |
| CFG-007：resolved hash 稳定（§27.1） | UT-CFG-007 | `internal/config/parse.go` |
| CFG-008：默认 kuasar_sandbox（§3.3） | UT-CFG-008 | `internal/config/parse.go` |
| CFG-009：Provider 创建前准入（§10） | UT-CFG-009 | `internal/config/validate.go`, `internal/platform/registry.go` |
| CFG-010：精确模板绑定（§6.2.5） | UT-CFG-010 | `internal/config/validate.go` |
| CFG-011：NUMA 能力门控（§6.2.10） | UT-CFG-011 | `internal/config/validate.go` |
| CFG-012：凭据不进入产物（§24） | UT-CFG-012 | `internal/config/parse.go`, `internal/platform/kuasar/adapter.go` |
| CFG-013：Observer 映射准入（§10） | UT-CFG-013 | `internal/config/validate.go` |
| CFG-014：存储能力门控（§10） | UT-CFG-014 | `internal/config/validate.go` |
| CFG-015：多 Endpoint Domain Schema（§6.2.9） | UT-CFG-015 | `internal/config/types.go`, `parse.go`, `validate.go` |
| CFG-016：local/remote/spread 语义（§6.2.9） | UT-CFG-016 | `internal/config/validate.go` |
| CFG-017：Domain 模板覆盖（§6.2.9） | UT-CFG-017 | `internal/config/validate.go` |
| DATA-001：TaskResult JSONL 往返（§12.2） | UT-DATA-001 | `internal/domain/types.go`, `jsonl.go` |
| DATA-002：失败/超时保留（§16.8） | UT-DATA-002 | `internal/domain/jsonl.go` |
| DATA-003：unsupported 不转零（§12.3） | UT-DATA-003 | `internal/domain/types.go` |
| DATA-004：产物摘要（§12） | UT-DATA-004 | `internal/domain/jsonl.go` |
| STAT-001：P50/P95（§16.2） | UT-STAT-001 | `internal/analyze/statistics.go` |
| STAT-002：固定种子 bootstrap（§16.2） | UT-STAT-002 | `internal/analyze/statistics.go` |
| STAT-003：P99 样本门控（§16.2） | UT-STAT-003 | `internal/analyze/statistics.go` |
| STAT-004：SLO Goodput（§16.8） | UT-STAT-004 | `internal/analyze/statistics.go` |
| STAT-005：有效密度（§7.2） | UT-STAT-005 | `internal/analyze/statistics.go` |
| STAT-006：核数加速比（§7.1） | UT-STAT-006 | `internal/analyze/statistics.go` |
| STAT-007：验证 local 的 NUMA 劣化（§16.6） | UT-STAT-007 | `internal/analyze/statistics.go` |
| STAT-008：idle 基线邻居劣化（§16.7） | UT-STAT-008 | `internal/analyze/statistics.go` |
| STAT-009：跨平台可比性（§7.6） | UT-STAT-009 | `internal/analyze/statistics.go` |
| RPT-001：核数图输入过滤（§16.4） | UT-RPT-001 | `internal/report/report.go` |
| RPT-002：密度角色过滤（§16.5） | UT-RPT-002 | `internal/report/report.go` |
| RPT-003：NUMA 配置一致（§16.6） | UT-RPT-003 | `internal/report/report.go` |
| RPT-004：邻居压力/存储分组（§16.7） | UT-RPT-004 | `internal/report/report.go` |
| RPT-005：缺数据不生成误导图（§12.4） | UT-RPT-005 | `internal/report/report.go` |
| RPT-006：离线统计可重复（§13） | UT-RPT-006 | `internal/report/report.go` |
| SP-001：Registry 与无私有分支 Controller（§6.2） | CT-SP-001, `TestControllerUsesOnlyGenericSPI` | `internal/platform/registry.go`, `internal/controller/controller.go` |
| SP-002：Create 成功 Probe 超时（§11.1） | CT-SP-002 | `internal/platform/fake/platform.go` |
| SP-003：Info 结构化错误（§11.1） | CT-SP-003 | `internal/platform/fake/platform.go`, `internal/platform/spi.go` |
| SP-004：可选能力 unsupported（§11.1） | CT-SP-004 | `internal/platform/fake/platform.go` |
| SP-005：幂等 Delete/Cleanup（§11.1） | CT-SP-005 | `internal/platform/fake/platform.go` |
| SP-006：统一 Conformance Suite（§11.1） | CT-SP-006 | `internal/platform/conformance.go` |
| KS-001：默认创建经 Bridge（§6.2.4） | CT-KS-001 | `internal/platform/kuasar/adapter.go`, `internal/platform/fake/bridge.go` |
| KS-002：模板精确映射（§6.2.5） | CT-KS-002 | `internal/platform/kuasar/adapter.go` |
| KS-003：platform_exec Probe（§6.2.6） | CT-KS-003 | `internal/platform/kuasar/adapter.go` |
| KS-004：pause/connect-resume（§6.2.6） | CT-KS-004 | `internal/platform/kuasar/adapter.go`, `internal/platform/fake/bridge.go` |
| KS-005：崩溃后按 Domain 对账（§6.2.9） | CT-KS-005 | `internal/platform/kuasar/adapter.go`, `internal/platform/fake/bridge.go` |
| KS-006：不可信 Observer 不归因（§14.2） | CT-KS-006 | `internal/platform/kuasar/adapter.go` |
| KS-007：错误脱敏（§24） | CT-KS-007 | `internal/platform/kuasar/adapter.go` |
| KS-008：Placement Create 路由（§6.2.9） | CT-KS-008 | `internal/platform/kuasar/adapter.go` |
| KS-009：生命周期 Domain 粘滞与恢复（§6.2.9） | CT-KS-009 | `internal/platform/kuasar/adapter.go` |
| KS-010：multi_pool 确定性门控（§6.2.8） | CT-KS-010 | `internal/platform/kuasar/adapter.go` |
| KS-011：NUMA 证据不一致（§6.2.10） | CT-KS-011 | `internal/platform/kuasar/adapter.go`, `internal/platform/fake/bridge.go` |
| GUEST-001：协议版本（§11.2） | CT-GUEST-001 | `internal/guest/guest.go` |
| GUEST-002：邻居幂等（§11.2） | CT-GUEST-002 | `internal/guest/guest.go` |
| GUEST-003：超时/取消/失败保留（§11.2） | CT-GUEST-003 | `internal/guest/guest.go` |
| GUEST-004：变更操作认证（§24） | CT-GUEST-004 | `internal/guest/guest.go` |
| COL-001：procfs PID/TID/CPU/内存（§14.3） | UT-COL-001 | `internal/collect/collect.go`, `tests/fixtures/proc` |
| COL-002：进程退出竞态（§18.4） | UT-COL-002 | `internal/collect/collect.go` |
| COL-003：cgroup 字段级 unavailable（§14.4） | UT-COL-003 | `internal/collect/collect.go`, `tests/fixtures/cgroup` |
| COL-004：numa_maps 仅页面分布（§14.3） | UT-COL-004 | `internal/collect/collect.go` |
| COL-005：PMU unsupported（§14.8） | UT-COL-005 | `internal/collect/collect.go`, `tests/fixtures/golden` |
| COL-006：NUMA 三层证据组合（§14.2） | UT-COL-006 | `internal/collect/collect.go` |
| CLI-001：capabilities 只读（§13） | `TestCapabilitiesCommands` | `cmd/sandbox-bench/main.go` |
| CLI-002：validate 不创建 VM（§13） | `TestValidateDoesNotCreateVM`, `TestValidateRejectsUnknownField` | `cmd/sandbox-bench/main.go` |
| FAKE-001：延迟/版本/布局异常与路由恢复（§18.1） | `TestFakeIdempotencyRouteRecoveryAndPlacement`, `TestFakeDelayCancellationVersionAndPlacementMismatch` | `internal/platform/fake/platform.go` |
| GUEST-MAP-001：双控制映射与部分指标（§18.3） | `TestGuestProtocolMappingsAndPartialMetrics` | `internal/guest/guest.go` |
| BRIDGE-001：placement_domain_id 协议（§11.5） | CT-KS-008, CT-KS-009 | `bridge/kuasar_e2b/PROTOCOL.md`, `internal/platform/kuasar/bridge.go` |

## TDD 执行记录

- 配置/数据/统计/报告测试先运行，因 API 不存在而失败；实现后转绿。
- SPI/Fake/Kuasar 契约测试先运行，因 SPI 包不存在而失败；实现后转绿。
- Guest/采集测试先运行，因解析与协议 API 不存在而失败；实现后转绿。
- CLI/Controller 测试先运行，因入口不存在而失败；实现后转绿。
- 出口复核新增的“缺失默认 Provider”和“邻居 P95 基线”断言均先失败，再修正实现；未删除或放宽断言。

# M1 需求追踪表

M1 普通测试仍不访问 root、KVM 或真实平台；真实用例全部位于 `tests/e2e/` 且要求 `e2e` build tag。未在本开发任务中触发真实 Kuasar，因此 M1 的真实环境出口条件保持“待部署方执行”。

| 需求 ID（规格章节） | 测试 ID / 测试名 | 实现模块 |
|---|---|---|
| 七类 Victim 及声明、摘要、质量校验（§8） | `TestBuiltinWorkloadDeclarations`, `TestVictimWorkloadsQualityAndArtifacts`, `TestVictimDeterminismAndInputDigest` | `internal/workload/workload.go` |
| CPU constant/duty/burst/trace 与实测时间（§9.2） | UT-CPU-001~004, IT-CPU-001 | `internal/neighbor/cpu.go` |
| Memory resident/working set、固定种子、sink（§9.3） | UT-MEM-001~003, IT-MEM-001 | `internal/neighbor/memory.go` |
| Metadata I/O 与取消清理（§9.4） | UT-META-001, IT-META-001~002 | `internal/neighbor/metadata.go` |
| Data I/O、对齐和 direct unsupported（§9.5） | UT-DIO-001, IT-DATA-001~002 | `internal/neighbor/data_io.go` |
| Persistence 计数、时延和失败（§9.6） | IT-FSYNC-001~002 | `internal/neighbor/persistence.go` |
| 存储声明与设备路径一致（§9.5） | IT-STOR-001 | `internal/neighbor/storage.go` |
| Phase Scheduler 与四种 M1 混合模式（§9.7~9.8） | `TestPhaseSchedulerAndMixedOrchestration` | `internal/neighbor/scheduler.go` |
| Guest 全操作、幂等、取消和单调 TEL（§11.2） | `TestRealAgentWorkloadUsesGuestTEL`, `TestRealAgentNeighborIdempotencyAndCancellation`, `TestPlatformExecCLIAllOperations` | `internal/guest/agent.go`, `cmd/sandbox-bench/cli_m1.go` |
| Host proc 可信映射与 terminated（§14.2~14.3） | UT-COL-001~002, `TestProcCollectorTrustedMappingAndTerminated` | `internal/collect/collect.go`, `collector.go` |
| cgroup v2 字段级 unavailable、PSI/IO（§14.4） | UT-COL-003, `TestCollectorMissingGuestFieldsAndCgroupPressure` | `internal/collect/collect.go`, `cgroup_collector.go` |
| Guest proc/meminfo/vmstat/PSI/diskstats（§14.5） | `TestGuestCollectorParsesProcAndPressure` | `internal/collect/collector.go` |
| 核心/可选采集失败和开销对照（§14.1） | IT-COL-003~004 (`TestCollectorFailureValidityAndOverhead`) | `internal/collect/collector.go` |
| 校准键、idle→单 Worker→独立验证（§15） | `TestCalibrationFlowAndFileRoundTrip`, `TestUnstableProbeDoesNotBecomeQuantitative` | `internal/calibrate/calibrate.go`, `local.go` |
| 校准隔离与 pressure_mismatch（§15.4） | `TestCalibrationKeyIsolationAndPressureMismatch`, IT-CTL-009 | `internal/calibrate/calibrate.go`, `internal/controller/pressure.go` |
| EXP-CORE 矩阵（§7.1） | IT-CTL-001 | `internal/controller/runner.go` |
| EXP-NEIGHBOR 单 Victim 与七类 Profile（§7.4） | IT-CTL-003 | `internal/controller/runner.go`, `guest_client.go` |
| 开环到达、固定种子、失败保留与清理（§16.1, §19.7） | IT-CTL-005~008 | `internal/controller/runner.go` |
| Kuasar Intent/Handle 磁盘恢复与错误分类（§6.2, §11.5） | CT-KS-001~011, `TestDiskRouteStoreRestoresIntentAndHandleRouting`, `TestBridgeRemoteErrorClassification` | `internal/platform/kuasar/` |
| Bridge 长驻 Client 池、UDS、golden 互测（§11.5） | 5 pytest contract tests, `TestBridgeGoldenMessageShape` | `bridge/kuasar_e2b/src/`, `internal/platform/kuasar/uds_bridge.go` |
| 图一 P50/P95/CI、TEL、S/E/S_tool（§16.4） | UT-RPT-001, `TestM1CoreChartIncludesCIAndSpeedups` | `internal/report/report.go`, `generate.go` |
| 图四 idle 基线、档位分组、CI（§16.7） | UT-RPT-004~006, `TestM1GeneratePNGCSVJSONAndMissingReason` | `internal/report/report.go`, `generate.go` |
| calibrate/run/analyze/report/clean/agent CLI（§13） | `TestM1CommandsRequireInputs`, `TestM1OfflineAnalyzeAndReport`, `TestAgentCLIHealth` | `cmd/sandbox-bench/cli_m1.go` |
| E2E-M0、E2E-KUASAR、E2E-M1-CORE、E2E-M1-NEIGHBOR（§20） | build-tag 测试与 runner；待真实执行 | `tests/e2e/m1_test.go`, `tests/e2e/run.sh` |

## M1 TDD 执行记录

- Worker、Guest/Collector、校准、控制器、报告和磁盘路由测试均先运行并因 API 不存在而失败，再实现至通过。
- 控制器测试发现 EXP-NEIGHBOR 错乘 vCPU 维度，修正为固定 Victim 核数，仅展开邻居类型和校准档位。
- Victim 测试发现修改种子后输入摘要过期，执行入口现统一重算摘要。
- Python Bridge 与 Go 共用 `golden_create_request.json`；pytest 使用 mock SDK，不访问真实服务。

## 真实 E2E 触发

前置：已按本地 `kuasar-sandbox` 文档启动站点配置的 `ks-dev`/节点，模板内含静态 `sandbox-bench-agent`，1/2/4 vCPU 模板 READY 且内容摘要精确匹配；Bridge 配置与节点 API/TLS/临时凭据有效。Quick Start 的 shell profile 不是外部 SDK 服务，不能直接代替站点模板部署。

```bash
cd /home/qi/projects/bindu/sandbox-bench
export SANDBOX_BENCH_E2E_EXPERIMENT="$PWD/examples/e2e-core.yaml" # 先替换部署占位值
export SANDBOX_BENCH_BRIDGE_CONFIG="$PWD/examples/bridge.json"     # 可选：由 runner 启动 Bridge
export SANDBOX_BENCH_BRIDGE_SOCKET=/tmp/sandbox-bench-e2b.sock
export E2B_API_KEY='由部署方临时提供'
tests/e2e/run.sh m0
tests/e2e/run.sh core
export SANDBOX_BENCH_E2E_EXPERIMENT="$PWD/examples/e2e-neighbor.yaml"
tests/e2e/run.sh neighbor
```

若不设置 `SANDBOX_BENCH_BRIDGE_CONFIG`，runner 使用已由部署方启动的 Bridge。产物位于 `runs/<run_id>/`，包括 `manifest.json`、`task_results.jsonl`、`metric_samples.jsonl` 和 `report/{summary.json,chart_data.csv,*.png}`。示例 neighbor 为 smoke；正式 L1/L2/L3 必须先 `calibrate`，提供同校准键文件，失配样本不会进入定量图。

# M2 需求追踪表

M2 普通测试与 fake E2E 均不访问真实 Kuasar、KVM、Docker、systemd 或 `127.0.0.1:23000`。真实平台用例继续要求 `e2e` build tag 和部署环境变量。

| 需求 ID（规格章节） | 测试 ID / 测试名 | 实现模块 |
|---|---|---|
| EXP-DENSITY 矩阵与固定种子顺序（§7.2, IT-CTL-002） | `TestITCTL002DensityMatrix`, `TestM2DensityCellIDsRemainUniqueAcrossRuns` | `internal/controller/runner.go` |
| D 个 Measured Worker 并发创建、执行、清理及失败保留（§7.2, §16.8） | `TestM2DensityRunsEveryWorkerConcurrently`, `TestM2DensityWorkerFailureIsPreserved` | `internal/controller/runner.go` |
| 可用物理核数配置与 OCR 可用性（§4, §7.2） | `TestM2AvailablePhysicalCPUConfiguration`, `TestM2NegativeAvailablePhysicalCPUsRejected` | `internal/config/types.go`, `validate.go`, `internal/controller/runner.go` |
| 成功率、P95、时间窗 Goodput 与 D_SLO（§7.2, §16.5, §16.8） | `TestM2DensityStatisticsAndDSLO`, `TestM2DensityUnavailableStatisticsAreNotZeroFilled` | `internal/report/report.go`, `internal/analyze/statistics.go` |
| 密度图、CSV 与缺图原因（§16.5） | `TestM2GenerateDensityPNGAndCSV`, `TestE2EM2DensityFakeSmoke` | `internal/report/generate.go`, `tests/e2e/m2_test.go` |
| 四图框架 NUMA PNG／CSV 与绝对 P95（§16.6, §21.3） | `TestM2GenerateNUMAPNGAndCSV` | `internal/report/report.go`, `generate.go` |
| mixed 校准组件组合（§9.8, §15, §21.3） | `TestM2MixedCalibrationComposesMeasuredComponentPoints`, `TestM2MixedCalibrationRequiresMultipleComponents` | `internal/calibrate/calibrate.go`, `mixed.go` |
| mixed 同沙箱多 Worker 与实测组合向量（§9.8, §16.7） | `TestM2MixedNeighborRunsCalibratedComponentsTogether`, `TestM2MixedNeighborRejectsMissingComposition` | `internal/guest/mixed.go`, `agent.go` |
| mixed 参数传递与创建前能力准入（§6.2.10, §21.3） | `TestM2MixedUsesCalibratedComponents`, `TestM2MixedWithoutCalibrationUnsupportedBeforeCreate` | `internal/controller/runner.go`, `guest_client.go` |
| 单 NUMA／证据不足 cell 门控（§6.2.10, UT-CFG-011） | `TestM2UnverifiedNUMACellFailsBeforeCreate`, `TestM2RuntimeUnverifiedNUMAStopsMeasurement` | `internal/controller/runner.go` |
| run 块内 idle 配对与跨块均值 CI（§16.7） | `TestM2NeighborDegradationUsesRunBlockPairedIdle`, `TestM2NeighborUnpairedRunDoesNotInventDegradation` | `internal/report/report.go`, `generate.go`, `internal/analyze/statistics.go` |
| E2E-M2-DENSITY fake smoke 与真实环境门控（§20.4） | `TestE2EM2DensityFakeSmoke`, `TestE2EM2Density` | `tests/e2e/m2_test.go`, `run.sh` |

## M2 口径与缺口决策

- 密度 cell 按 `active_densities` 配置顺序展开，ID 使用全局 cell 序列和 `rNN` run 后缀；每个沙箱执行 `tasks_per_cell` 个任务。worker 下标只用于幂等键、任务 ID 和确定性汇总，不改变开环到达语义。
- OCR 的分母 P 只能来自 `host_observation.available_physical_cpus`（扣除 Host 控制面／预留核后的物理核数）或测试显式注入的 `Runner.PhysicalCores`。未提供时 `ocr_available=false`、OCR 分组为 `unavailable`，不从逻辑 CPU 数估算。缺少时间窗或 SLO 元数据时 Goodput／D_SLO 为 `null` 并给出原因。
- Goodput 使用每个 cell 的最早 SubmitTime 至最晚 AvailableTime 作为测量窗口，跨独立 cell／run 累加窗口秒数；失败、超时和基础设施异常保留在 submitted 分母中，P95 仅使用有效成功样本。
- `mixed` 的组件是矩阵中除 `idle`、`mixed` 外的压力 profile，至少需要两个。校准器只测量单资源组件，再按 `sum_of_calibrated_component_pressure_vectors` 合成 mixed 的期望压力向量和容差；该合成不用于预测 Victim 劣化。Guest 同时运行组件并返回同时实测的组合向量，正式运行仍按压力不匹配规则门控。组件不足、重复或未校准时标 `capability_unsupported`，且在 Create 前拒绝。
- 非默认 NUMA 同时要求静态能力和每 cell 运行时 `guest_memory_verified`。静态缺口在 Create 前标 `capability_unsupported`；Create 后证据不足标 `placement_verification_failed`，不执行任务并清理沙箱。报告继续使用已验证 local 作为 NUMA 定量图基线。
- 邻居劣化按 workload、资源、存储、NUMA 和独立 run 块配对 idle。每块分别计算 idle P95 与邻居 P95 的劣化率，再对块结果取算术均值和固定种子 bootstrap 均值 CI；`baseline_p95_ms` 是各块 idle P95 的均值。旧数据没有 `independent_run` 字段时从 CellID 的 `-rNN` 后缀恢复块号。无配对块时不产生 baseline／degradation 数值，P50/P95 的原始样本口径不变。
- 真实 M2 smoke 使用 D={1,2}、每沙箱两个任务；规格中至少四个密度点及资源拐点覆盖仍属于正式部署实验矩阵。真实路径需要 `SANDBOX_BENCH_E2E_PHYSICAL_CPUS` 或等价 YAML 配置，未在本开发任务中触发。


# M4 需求追踪表

| 需求 ID（规格章节） | 测试 ID / 测试名 | 实现模块 |
|---|---|---|
| WL-MIX v2 固定工作量、版本与输入摘要（§8.1） | `TestM4WLMixVersionSelectionAndDeclarations`, `TestM4MixPhaseDurationMetrics` | `internal/workload/workload.go`, `internal/config/types.go`, `internal/controller/guest_client.go` |
| v2 单任务独立时长 45–90 秒（§8.1） | `TestM4WLMixV2IndependentDuration`（`SANDBOX_BENCH_V2_CALIBRATE=1` 且 `GOMAXPROCS=1` 时执行） | `internal/workload/v2_test.go` |
| 32 MiB／4 KiB fdatasync 不按前缀放大写量（§8.1） | `TestM4PersistenceBlockWritesDoNotRewritePrefixes` | `internal/neighbor/persistence.go` |
| 600 秒任务超时端到端传递（§8.1, §10） | `TestM4SPIGuestResolvesV2AndPropagates600SecondTimeout`, `TestM4AdapterExecuteTimeoutBecomesBridgeDeadline`, `test_exec_preserves_600_second_deadline` | `internal/controller/guest_client.go`, `internal/platform/kuasar/adapter.go`, `bridge/kuasar_e2b/` |
| 邻居跨 CLI 进程全程保活、并发冷启动互斥、空 token 兼容与认证（§11.2，邻居全程保活契约） | `TestAgentNeighborDaemonSurvivesCLIProcess`, `TestAgentNeighborDaemonConcurrentAutoStart`, `TestAgentNeighborDaemonEmptyToken`, `TestGuestHTTPBareBearerMeansEmptyToken` | `cmd/sandbox-bench/agent_daemon.go`, `internal/guest/agent.go`, `guest.go` |
| 实验级预热 run 落盘与统计排除（§16.1） | `TestM4WarmupRunIsHomogeneousTraceableAndExcluded`, `TestM4WarmupTasksExcludedFromEverySummaryStatistic` | `internal/controller/runner.go`, `internal/domain/types.go`, `internal/report/report.go` |
| v2 TEL 中位数带外警示且不阻断出图（§8.1） | `TestM4WorkloadDurationBandValidityAndReportWarning` | `internal/report/report.go`, `generate.go` |
| 正式样本量与执行默认值（§10, §16.2） | `TestM4WorkloadVersionAndV2ExecutionDefaults` | `internal/config/parse.go`, `types.go` |

M4 默认执行为 5 个正式 independent runs、每 cell 12 个任务、2 个任务级预热、1 个实验级预热 run 和 600 秒任务超时。预热 run 使用一个同构 independent run，写入正式 run 下的 `warmup-run-NN/` 子目录；其 manifest 和任务均标 `warmup_run=true`，正式报告只读取顶层正式结果，汇总层也会再次排除带标记任务。`exp-neighbor-formal.yaml` 按墙钟预算显式配置每 cell 6 个任务。
