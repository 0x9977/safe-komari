# safe-komari

安全优先的服务器监控面板。基于 [Komari Monitor](https://github.com/komari-monitor/komari)(MIT)安全加固分叉而来,**v0.2.0**。

## 为什么有这个项目

上游 Komari 功能全面,但大量功能自带攻击面(面板内终端/RCE、插件系统内嵌 JS 运行时、皮肤市场远程下载、备份恢复直接覆盖数据目录等)。safe-komari 的原则是**白名单保留**:只保留监控本身需要的能力,其余一律物理删除(不是禁用)。

**保留**:agent 信息上报(v1/v2 协议)、服务器管理(含计费/到期/自动续期)、首页与详情页展示、ping 任务、登录 + TOTP 两步验证、审计日志、GeoIP 归属地。

**删除**:终端/远程执行/任务下发、插件系统与插件市场(含 JS 运行时)、皮肤系统与皮肤市场、备份导出/恢复、上传系统、第三方 OAuth 登录、通知推送、agent 自动发现、SQL 直查接口、master api_key、pprof、访问者统计。

**新增加固**:agent 上报身份锁定(防 uuid 投毒)、basicInfo 字段白名单(agent 无法改写计费字段)、sitename HTML 转义、X-Forwarded-伪造防护(`KOMARI_TRUSTED_PROXIES`)、未匹配 API 一律 404、容器非 root 运行(uid 1000)。

## 架构

```
safe-komari/
├── panel/      面板后端(Go,gin + SQLite;前端构建产物编译时嵌入)
├── frontend/   面板前端(React 19 + Vite)
└── agent/      采集端(Go,纯静态二进制;只上报、不执行)
```

- panel 与 agent 通过上报协议通信(agent 主动连 panel,仅出站)
- agent 是只上报的安全实现:物理删除 exec/终端/自动更新/自动发现,强制 TLS 校验
- 数据兼容官方 Komari 的 komari.db / metrics.db,可直接沿用旧数据

## 快速开始

```bash
# 构建面板镜像(完全离线自包含:前端+后端一条命令)
docker build -t safe-komari .

# 运行(首次访问 http://127.0.0.1:25774 进入安装向导)
docker run -d --name safe-komari --restart unless-stopped \
  -p 127.0.0.1:25774:25774 \
  -v /opt/safe-komari/data:/app/data \
  -e KOMARI_TRUSTED_PROXIES=127.0.0.1 \
  safe-komari
```

在面板「管理 → 服务器」添加节点后,会生成 agent 一键安装命令;手动安装:

```bash
wget -qO- https://raw.githubusercontent.com/0x9977/safe-komari/main/agent/install.sh | sudo bash -s -- -e https://你的面板地址 -t 你的token
# 生产建议带哈希校验:--sha256 <该版本 sha256sums.txt 中的值>
```

发布资产:linux/amd64 与 linux/arm64,哈希以 [release 的 sha256sums.txt](https://github.com/0x9977/safe-komari/releases) 为准。

## 目录说明与构建

- 面板:`docker build`(见上,前端会在镜像内编译并嵌入)
- agent 单独编译:`cd agent && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-s -w -X cmd.Version=0.2.0" -o safe-komari-agent .`

## 致谢与许可

- 上游项目:[komari-monitor/komari](https://github.com/komari-monitor/komari) 与 [komari-monitor/komari-web](https://github.com/komari-monitor/komari-web),MIT 协议(见 panel/LICENSE)
- 0x9977 有权授权的原创改动采用 [MIT + NO CLAUDE (MITNC-1.0)](LICENSE)。上游代码及第三方组件保留各自许可，见 [panel/LICENSE](panel/LICENSE)、[agent/LICENSE](agent/LICENSE) 和 [panel/NOTICE](panel/NOTICE)。
