# safe-komari-agent

komari-agent 的安全重写版：**只上报系统指标，不接受面板下发的任何命令**。

官方 komari-agent 内置 exec / terminal(网页 SSH) / 自动更新 / 自动发现等能力。审计验证：
**任何能伪装成面板或污染 GitHub release 链路的人，都可以通过官方 agent 在你的所有服务器上
以 agent 权限执行任意命令**。本版本把这些能力的代码**物理删除**（不是加开关），从根源上消除该类风险。

## 一键安装

```bash
wget -qO- https://raw.githubusercontent.com/0x9977/safe-komari/main/agent/install.sh | \
  sudo bash -s -- -e https://你的面板地址 -t 面板分配的token \
  --sha256 <该版本二进制的 sha256，以 release 的 sha256sums.txt 为准>
```

国内服务器拉不动 GitHub 时（脚本本身和二进制都走加速）：

```bash
wget -qO- https://ghfast.top/https://raw.githubusercontent.com/0x9977/safe-komari/main/agent/install.sh | \
  sudo bash -s -- -e https://你的面板地址 -t 面板分配的token \
  --ghproxy https://ghfast.top \
  --sha256 <该版本二进制的 sha256，以 release 的 sha256sums.txt 为准>
```

> `--sha256` 是强制的：不提供则安装器拒绝继续。这保证你装的就是发布仓库 release 里
> 那个经过验证的二进制，而不是链路上被替换的东西。请勿照抄任何文档里的旧哈希——
> 每个版本的正确值以该版本 release 附带的 `sha256sums.txt` 为准。

## 与官方 agent 的差异

| 能力 | 官方 agent | safe-komari-agent |
|---|---|---|
| CPU/内存/磁盘/负载/流量/连接数/进程数上报 | ✅ | ✅ |
| 基础信息上报（系统/内核/架构/虚拟化/IP/GPU 型号） | ✅ | ✅ |
| 面板远程执行命令 (exec) | ✅ | ❌ 代码已删除 |
| 网页 SSH 终端 (terminal/PTY) | ✅ | ❌ 代码已删除 |
| 自动更新（拉取 GitHub release 替换自身） | ✅ | ❌ 代码已删除，永不过问 github |
| 自动发现（auto-discovery 自动注册） | ✅ | ❌ 代码已删除 |
| ping 探测任务 | ✅ | ❌ 代码已删除 |
| TLS 证书校验 | 可用 `--ignore-unsafe-cert` 跳过 | 始终校验，无跳过选项 |
| token 存放 | 命令行/单元文件可见 | 0600 环境文件，ps 不可见 |

面板下发的所有 WebSocket 消息会被读取后**直接丢弃**——即使面板本身被攻破，
攻击者也无法通过本 agent 执行任何操作。

## 兼容性

- 上报协议固定为 v1（`wss://面板/api/clients/report`），与 komari 主站完全兼容：
  节点在线状态、实时图表、基本信息展示均正常。
- 面板侧的"执行命令 / Web SSH / 脚本任务"功能对本 agent **无效**（这是设计目的）。
- 发布渠道：linux/amd64 与 linux/arm64 双架构（安装脚本自动探测架构下载对应资产）。
  各版本二进制的哈希以该版本 release 附带的 `sha256sums.txt` 为准；其他平台可自行交叉编译（见下文构建）。

## NAS / Docker 部署

仓库根目录有现成的 [compose.yaml](compose.yaml)，导入 NAS 容器管理或 `docker compose up -d` 即可，
只需改 `AGENT_TOKEN`。原理：alpine 容器启动时从 Release 下载二进制并强制 sha256 校验，
校验不过直接退出重试。NAS 拉不动 GitHub 时取消 `GH_PROXY` 注释走 ghfast.top。
监控 NAS 宿主机本身（而非容器视图）的配置见文件内注释。

镜像内置 linux/amd64 资产（v0.2.0 起 pin 到固定版本 + sha256）；arm64 NAS 请改用
一键安装脚本（自动探测架构下载 linux/arm64 资产），或自行交叉编译（`GOARCH=arm64 go build ...`）。

## 安装器行为

1. 探测 CPU 架构（x86_64→amd64，aarch64/arm64→arm64；其余架构直接报错退出）
2. 下载 + **强制 sha256 校验**（`--skip-checksum` 可跳过但不推荐）
3. 校验通过后**先装新版，再清理旧版**（下载失败不会动现有系统）
4. 彻底清除旧版 komari-agent：systemd（含 wants 软链、用户级单元）、OpenRC、
   procd、launchd、残留进程、`/opt/komari`、`/usr/local/komari`，以及
   **Docker 容器化运行的旧版**（`unless-stopped` 会自动复活，`pkill` 杀不掉，必须删容器）
5. token 写入 `/opt/safe-komari-agent/safe-agent.env`（0600），服务单元和 ps 均不可见
6. systemd 单元带加固：`NoNewPrivileges` / `ProtectSystem=strict` / `ProtectHome` /
   `CapabilityBoundingSet=`（空）/ `MemoryDenyWriteExecute` 等

其他操作：

```bash
sudo bash install.sh --uninstall   # 卸载（同时清旧版）
bash install.sh --help             # 全部选项（网卡/挂载点过滤、上报间隔等兼容参数）
```

手动运行（调试）：

```bash
AGENT_ENDPOINT=https://面板 AGENT_TOKEN=xxx /opt/safe-komari-agent/safe-agent
# 或： /opt/safe-komari-agent/safe-agent -e https://面板 -t xxx
```

## 自行构建 / 分发

```bash
docker run --rm -e GOPROXY=https://goproxy.cn,direct -v "$PWD":/build -w /build \
  golang:1.25-alpine sh -c \
  'CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w -X cmd.Version=0.2.0" -o dist-safe-komari-agent-linux-amd64 .'
sha256sum dist-safe-komari-agent-linux-amd64
```

传到自己的 GitHub Release（fork 本仓库改 `install.sh` 里的 `DEFAULT_REPO`，或安装时用
`--repo`/`--url` 覆盖）或任意 HTTPS 静态服务器即可。

## 验证记录（Docker 隔离环境，2026-08-18）

| 测试 | 结果 |
|---|---|
| 对接真实 komari 面板 | 节点在线，60 条/分钟指标记录，基本信息（CPU 型号/系统/内核/虚拟化/版本）完整 |
| 恶意面板下发 v1 exec / terminal 指令 | 无任何效果，无文件落地，agent 稳定运行 |
| 伪造 v2 JSON-RPC exec / terminal / update / script 帧（v1 通道） | 全部丢弃，无任何效果 |
| 200KB 超帧 + ping 洪水 | 读限 64KB 触发断连，agent 自动重连，无泄漏无崩溃 |
| api.github.com 被劫持指向恶意服务器 | agent 从不发起任何更新请求（无更新代码） |
| install.sh：缺 `--sha256` / 错误哈希 | 均中止安装，且不触碰现有旧版（先立后破） |
| install.sh：旧版清理 | 进程/二进制/systemd 单元+wants 软链/目录全部移除 |
| 卸载 | 服务/二进制/env 全清，运行中进程被终止 |

## 源码说明

```
cmd/root.go        CLI 入口：只启动 基础信息上报 + 指标上报循环（均异步）
server/report.go   v1 WS 上报：读循环读完即丢，不存在任何消息分发
server/basicInfo.go 基础信息 POST：响应体限读 1MB
monitoring/        指标采集（exec.Command 仅调用本机固定系统工具，不接受任何远程输入）
dnsresolver/       DNS 解析（已删除 InsecureSkipVerify 分支）
```

## 许可

MIT（与上游 komari-agent 一致，见 LICENSE）
