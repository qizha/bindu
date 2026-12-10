# ks-site 部署与运维

本文面向已有 bindu 站点资产的验证机，说明容器拓扑、Bridge、模板重建和容器重启后的恢复。平台部署本身遵循 Kuasar Sandbox `release-v0.2.2` 的上游文档；本仓库不启动或修改 Cloud Hypervisor，也不修改上游组件。

## 拓扑与固定入口

| 组件 | 位置/入口 | 职责 |
|---|---|---|
| `sandbox-bench` CLI | 宿主机 | 校验配置、展开矩阵、运行和离线报告 |
| kuasar-e2b bridge | 宿主机 Python 长驻进程；UDS `/tmp/sandbox-bench-e2b.sock` | 将 Go adapter 的 JSON-RPC 映射到未修改的上游 `e2b==2.25.1` SDK |
| `ks-site` | Docker 容器，镜像对应 `release-v0.2.2` | 运行 node-conductor、runner/builder pools 和 E2B 兼容入口 |
| E2B API | 容器 `0.0.0.0:3000`；宿主机 `http://127.0.0.1:23000` | 模板与沙箱公开 API |
| 数据入口 | 容器 `:3001`；宿主机 `127.0.0.1:23001` | 平台数据通道 |
| `ks-registry` | Docker registry；宿主机 `127.0.0.1:5000`，容器经 `172.17.0.1:5000` 访问 | 缓存基础镜像和模板构建输入 |
| Guest Agent | 每个评测模板内 `/usr/local/bin/sandbox-bench-agent` | Probe、固定工作负载、邻居和 Guest 指标 |

`node-conductor` 的入库配置位于 [`deploy/ks-site/node-conductor/conf.d/90-instance.yaml`](../../deploy/ks-site/node-conductor/conf.d/90-instance.yaml)。当前默认资源池为 5 vCPU / 7 GiB；构建模板时会临时调整 build capacity，原因是构建时资源规格会固化进模板快照。

以下文件**需本地配置，永不入库**：`deploy/ks-site/credentials.env`、`deploy/ks-site/e2b_api_key`、`deploy/ks-site/bridge.json`。下文只检查其存在性或加载环境变量，不展示、不复制其内容。

## 启动前检查

从仓库根目录执行：

```bash
export BINDU_ROOT="$PWD"
test -d "$BINDU_ROOT/sandbox-bench"
test -r "$BINDU_ROOT/deploy/ks-site/credentials.env"
test -r "$BINDU_ROOT/deploy/ks-site/e2b_api_key"
test -r "$BINDU_ROOT/deploy/ks-site/bridge.json"

docker inspect ks-site --format '{{.State.Status}}'
docker port ks-site
curl -fsS http://127.0.0.1:5000/v2/_catalog >/dev/null
```

期望容器为 `running`，API 映射包含 `127.0.0.1:23000->3000/tcp`，registry 请求成功。若容器刚重启，不要直接开始实验，先完成本文的[固定恢复流程](#容器重启后的固定恢复流程)。

## 启动 kuasar-e2b bridge

Bridge 配置要素：

- UDS：`/tmp/sandbox-bench-e2b.sock`，权限 `0600`；
- 协议：`v1alpha1`，换行分隔 JSON-RPC 2.0；
- 站点 `api_endpoint`：`http://127.0.0.1:23000`；
- 本地配置文件：`deploy/ks-site/bridge.json`，其中只维护 Domain、Endpoint、凭据环境变量引用等站点要素；
- release：`release-v0.2.2`；SDK：上游 `e2b==2.25.1`。

在独立终端从仓库根目录执行以下命令；最后一条是长驻前台进程，不要关闭该终端。安装依赖需要可用的 Python 包来源。

```bash
export BINDU_ROOT="$PWD"
test -d "$BINDU_ROOT/sandbox-bench"
cd "$BINDU_ROOT/sandbox-bench/bridge/kuasar_e2b"
python3 -m venv .venv
.venv/bin/pip install -r requirements.txt
test -r "$BINDU_ROOT/deploy/ks-site/bridge.json"
PYTHONPATH=src .venv/bin/python -m kuasar_e2b \
  --socket /tmp/sandbox-bench-e2b.sock \
  --config "$BINDU_ROOT/deploy/ks-site/bridge.json"
```

另开终端可检查 socket，而不读取任何凭据：

```bash
test -S /tmp/sandbox-bench-e2b.sock
stat -c '%a %n' /tmp/sandbox-bench-e2b.sock
```

期望权限为 `600`。Bridge 不会启动、停止或重建 Kuasar/VMM；协议细节见 [PROTOCOL.md](../../sandbox-bench/bridge/kuasar_e2b/PROTOCOL.md)。

## 本地 registry 与模板重建

四个评测模板必须同时满足资源、Agent 版本、内容摘要和 READY 绑定：

| 模板 | vCPU | 内存 | 主要用途 |
|---|---:|---:|---|
| `sb-bench-1c1024m` | 1 | 1024 MiB | EXP-DENSITY |
| `sb-bench-1c2048m` | 1 | 2048 MiB | EXP-CORE |
| `sb-bench-2c2048m` | 2 | 2048 MiB | EXP-CORE / EXP-NEIGHBOR |
| `sb-bench-4c2048m` | 4 | 2048 MiB | EXP-CORE |

### `/tmp/rebuild_snp_templates.sh` 套路

验证机使用 `/tmp/rebuild_snp_templates.sh` 配合 `/tmp/build_templates.py` 重建模板。这两个是**本地运维辅助文件，不在仓库交付中**；使用前必须确认它们存在，并审查其与当前 release 的兼容性。辅助脚本会：

1. 从本地凭据文件加载构建所需环境，设置站点 API 和本地基础镜像；
2. 按目标模板逐一修改 node-conductor 的 build capacity 并重启服务，等待 `/templates` 恢复；
3. 依次构建 `1c2048m → 2c2048m → 1c1024m → 4c2048m`；
4. 将模板 ID/构建结果写入本地 `/tmp/template_build_results.json`。

前置条件满足后，从仓库根目录执行：

```bash
export BINDU_ROOT="$PWD"
cd "$BINDU_ROOT"
test -r /tmp/rebuild_snp_templates.sh
test -r /tmp/build_templates.py
test -x sandbox-bench/bridge/kuasar_e2b/.venv/bin/python
docker inspect ks-site --format '{{.State.Status}}'
bash /tmp/rebuild_snp_templates.sh
```

期望末尾出现 `ALL_BUILDS_DONE`。如果本地辅助文件不存在，不要假装重建成功；应按所用 release 的上游模板文档重新建立等价流程，并保持“构建 capacity 与目标规格一致、四个模板逐一 READY、精确绑定复核”这三个不变量。

### 缓存命中与验收

- `checkpoint.remote.ref_location_parent` 指向容器内 `/var/lib/node-infra/site/publications`，持久 publication 可复用已发布内容。
- `ks-registry` 保留基础镜像层；容器通过 `172.17.0.1:5000` 访问，宿主机通过 `127.0.0.1:5000` 检查。
- 日志出现 publications/registry 缓存命中是预期的内容复用，不代表可以跳过模板验收。
- 重建只能在维护窗口执行，不能与正式测量并发；完成后必须重新运行 API 创建探针和最小冒烟。

不显示密钥地检查模板 API 是否可用：

```bash
cd "$BINDU_ROOT"
set -a
. deploy/ks-site/credentials.env
set +a
curl -fsS -o /dev/null \
  -H "X-API-KEY: ${E2B_API_KEY}" \
  http://127.0.0.1:23000/templates
```

## 容器重启后的固定恢复流程

以下流程针对本验证机的专用网络，需要 root 权限。先停止评测，确认没有进行中的 run；若只是服务异常但 veth 仍存在，先检查现状，不要重复添加地址或规则。若容器未运行，先 `docker start ks-site`。

### 1. 恢复 veth 对

宿主机端为 `veth250a`（`10.250.0.1/30`），`ks-site` 容器端为 `veth250b`（`10.250.0.2/30`）。以下命令适用于重启后 veth 已消失的情况：

```bash
KS_PID="$(docker inspect -f '{{.State.Pid}}' ks-site)"
test -n "$KS_PID"
test "$KS_PID" != "0"

sudo ip link add veth250a type veth peer name veth250b
sudo ip addr add 10.250.0.1/30 dev veth250a
sudo ip link set veth250a up
sudo ip link set veth250b netns "$KS_PID"
sudo docker exec ks-site ip addr add 10.250.0.2/30 dev veth250b
sudo docker exec ks-site ip link set veth250b up

ip -brief addr show veth250a
sudo docker exec ks-site ip -brief addr show veth250b
```

### 2. 在 root 网络命名空间恢复到沙箱网段的路由

```bash
sudo ip route replace 100.100.96.0/20 via 10.250.0.2 dev veth250a
ip route show 100.100.96.0/20
```

期望路由为 `100.100.96.0/20 via 10.250.0.2 dev veth250a`。

### 3. 恢复 nftables NAT

需要 `ip nat postrouting` 链，出口接口为 `eth0`，分别对 `100.100.96.0/20` 和 `10.250.0.0/30` 做 `masquerade`：

```bash
sudo nft list table ip nat >/dev/null 2>&1 || sudo nft add table ip nat
sudo nft list chain ip nat postrouting >/dev/null 2>&1 || \
  sudo nft add chain ip nat postrouting \
  '{ type nat hook postrouting priority srcnat; policy accept; }'

# 每条规则同时匹配出口、源网段和 masquerade；不存在时才添加。
if ! sudo nft list chain ip nat postrouting | \
  grep -F '100.100.96.0/20' | grep -F 'oifname "eth0"' | grep -Fq 'masquerade'; then
  sudo nft add rule ip nat postrouting \
    oifname eth0 ip saddr 100.100.96.0/20 masquerade
fi
if ! sudo nft list chain ip nat postrouting | \
  grep -F '10.250.0.0/30' | grep -F 'oifname "eth0"' | grep -Fq 'masquerade'; then
  sudo nft add rule ip nat postrouting \
    oifname eth0 ip saddr 10.250.0.0/30 masquerade
fi
sudo nft list chain ip nat postrouting
```

上述检查可避免重复添加等价规则。不要清除整机其他 NAT 规则。恢复完成后按顺序验证：veth 两端地址 → root 路由 → 两条 NAT → registry → 模板/API。若模板在重启后不可用，再执行上述模板重建套路；2026-12-09-v2 批次即通过该网络恢复和 publications/registry 缓存命中的模板重建恢复实验。

### 4. 恢复容器内 `mgmt` 命名空间到 registry 的通路（重建模板前必查）

构建 guest 拉取 `169.254.169.254:5000` 走容器内的 `mgmt` 网络命名空间。容器重启后若重建日志报 `resolve 169.254.169.254:5000 ... i/o timeout`，需恢复 `mgmt` 到 `172.17.0.1:5000` 的通路：

> **网段冲突注意**：本机 `veth250b` 已占用 `10.250.0.2/30`，容器内 `mgmt` veth 必须使用不冲突的 `10.251.0.0/30`，否则同网段冲突会导致对端 ping 不通、`curl` 报 `No route to host`。

```bash
docker exec ks-site sh -c '
  ip link add veth-rm type veth peer name veth-mr
  ip link set veth-mr netns mgmt
  ip addr add 10.251.0.1/30 dev veth-rm && ip link set veth-rm up
  ip netns exec mgmt ip addr add 10.251.0.2/30 dev veth-mr
  ip netns exec mgmt ip link set veth-mr up
  ip netns exec mgmt ip route replace default via 10.251.0.1
  ip route replace 100.100.96.0/20 via 10.251.0.2 dev veth-rm
  nft add table ip nat
  nft add chain ip nat POSTROUTING "{ type nat hook postrouting priority 100; }"
  nft add rule ip nat POSTROUTING ip saddr 100.100.96.0/20 oifname eth0 masquerade
  nft add rule ip nat POSTROUTING ip saddr 10.251.0.0/30 oifname eth0 masquerade
'
docker exec ks-site ip netns exec mgmt curl -fsS -m 4 http://172.17.0.1:5000/v2/_catalog
```

期望返回 `{"repositories":["sandbox-bench-base"]}`。若 `GET /templates` 返回 0 或创建报 `unknown profile "sb"`，重新执行 `/tmp/rebuild_snp_templates.sh`；它只重启容器内 `node-conductor.service`，不会清除上述 veth/NAT。

### 5. 多沙箱实验的资源池配额

`deploy/ks-site/node-conductor/conf.d/90-instance.yaml` 的 `resource_listen.pools[].allocatable` 限制全节点可分配总量。默认 `cpu: 5 / memory: 7GiB` 最多容纳 4 个 `1c1G` 沙箱；跨沙箱争抢实验（M5）使用 `2c2G` 沙箱，需调至 `cpu: 10 / memory: 12GiB` 后重启 `ks-site` 容器并执行上述 1–4 步。容器重启后的前约 5 秒 runner 尚未上报容量，立即创建会瞬态返回 `503 node resources temporarily unavailable`，等待约 30 秒再跑；多沙箱 cell 删除后资源池异步回收约需 30–45 秒，紧邻的下一格可能撞上回收窗口，缺失样本按[重试-合并](../usage/experiments.md)补齐。

## `calibration.json` 的作用与结构

[`deploy/ks-site/calibration.json`](../../deploy/ks-site/calibration.json) 把 L1/L2/L3 展示档位绑定到特定 Host 上实测、稳定的开环邻居参数。L0 是 idle 基线，不需要校准文件。它不是跨机器通用常数，Host、内核、平台 release、Guest Agent、模板/文件系统、存储、负载版本或资源控制变化后必须重新校准。

结构只需掌握以下层级，不应把具体实测向量复制到文档或其他 Host：

| 字段 | 含义 |
|---|---|
| `schema_version` | 当前为 `calibration/v1alpha1` |
| `key` | 校准适用键：Host 指纹、内核、平台 release、Guest Agent/镜像、文件系统、存储、Profile/负载版本、cgroup、SMT 和频率策略 |
| `created_at` | 校准生成时间 |
| `idle_baseline` | 无压力资源向量基线 |
| `levels` | `L1`/`L2`/`L3`；每档按 neighbor profile 保存一个校准点 |
| 校准点 `kind` / `parameters` / `open_loop` | 压力类型、固定 Worker 参数和开环标志 |
| 校准点 `target` / `measured_mean` / `measured_p95` / `tolerance` | 目标资源向量、实测均值/P95 和允许偏差 |
| 校准点 `stability` / `independent_runs` | 稳定性结论及独立校准轮数 |

正式运行时，压力超出容差的任务标记 `pressure_mismatch` 并设为无效，原始记录仍保留。不得修改档位标签或删除样本使结果“合格”。需要重新校准时使用 `sandbox-bench calibrate --experiment <yaml> --output <json>`，具体命令参数见[实验指南](../usage/experiments.md#cli-命令)。

## API 创建探针：POST `/sandboxes` 期望 201

该探针会真实创建一个 `sb-bench-1c1024m` 沙箱，再删除它。只在空闲维护窗口运行。命令从仓库根目录执行，密钥仅从本地环境加载，不会打印。

```bash
export BINDU_ROOT="$PWD"
cd "$BINDU_ROOT"
(
  set -euo pipefail
  set -a
  . deploy/ks-site/credentials.env
  set +a

  BODY="$(mktemp)"
  SANDBOX_ID=""
  cleanup() {
    if [ -n "$SANDBOX_ID" ]; then
      curl -fsS -X DELETE \
        -H "X-API-KEY: ${E2B_API_KEY}" \
        "http://127.0.0.1:23000/sandboxes/${SANDBOX_ID}" \
        -o /dev/null || true
    fi
    rm -f "$BODY"
  }
  trap cleanup EXIT

  STATUS="$(curl -sS -o "$BODY" -w '%{http_code}' \
    -H "X-API-KEY: ${E2B_API_KEY}" \
    -H 'Content-Type: application/json' \
    --data '{"templateID":"sb-bench-1c1024m","timeout":60}' \
    http://127.0.0.1:23000/sandboxes)"
  test "$STATUS" = "201"

  SANDBOX_ID="$(python3 - "$BODY" <<'PY'
import json, sys
with open(sys.argv[1]) as f:
    value = json.load(f)
print(value["sandboxID"])
PY
)"
  test -n "$SANDBOX_ID"
  printf 'POST /sandboxes status=%s; sandbox created; cleanup will run\n' "$STATUS"
)
```

只有状态 201、能解析公共 sandbox ID 且 DELETE 清理成功才算探针完成。201 仍不等于 Guest Probe 成功；真实实验还会验证 TTI、实际资源和 Guest Agent。恢复后的下一步是运行 [README 最小冒烟](../../README.md#快速开始最小真实链路冒烟)。
