# safe-komari

[English](./README.md) | [简体中文](./README_zh-cn.md)

**safe-komari** 是 [Komari](https://github.com/komari-monitor/komari)(自托管服务器监控工具)的安全加固分叉。保留上报链路、公开首页与核心管理面,并刻意移除面向公网的监控站并不需要的高风险子系统。

## 保留的能力

- **Agent 上报**:指标上传、实时状态与历史数据存储。
- **计费记录**:按节点的计费周期与流量续费记录。
- **首页与核心管理**:内嵌 Web 前端及必要的管理/账户 API。

## 移除的攻击面

- 网页终端、命令执行与计划任务子系统
- 插件子系统及内嵌 JS 运行时
- 主题/皮肤系统(仅服务内嵌默认主题)
- 备份恢复与分块上传子系统
- 通知发送器(自动续费记录保留)
- OAuth 登录与自动发现式客户端注册

## 快速开始

仓库自包含:前端 `dist` 已提交在 `web/public/defaultTheme/dist`,直接 `docker build` 即可得到可用镜像。

```bash
docker build -f Dockerfile.safe -t safe-komari:0.2.0 .
docker run -d --name safe-komari \
  -p 25774:25774 \
  -v safe-komari-data:/app/data \
  safe-komari:0.2.0
```

随后访问 `http://your-server:25774/` 完成安装向导。数据保存在 `/app/data`(SQLite)。

上报客户端请使用 [safe-komari-agent](https://github.com/0x9977/safe-komari)(agent 源码位于同一 monorepo)。

## 上游与许可

safe-komari 基于 Akizon77 及其贡献者的 [Komari](https://github.com/komari-monitor/komari) 项目——感谢上游的原始工作。

许可继承自上游项目:见 [LICENSE](./LICENSE)(MIT)与 [NOTICE](./NOTICE)。

> [!WARNING]
> 请仅在归你所有或已获授权管理的系统上部署 safe-komari。开发者不对未经授权的访问或滥用行为承担责任。
