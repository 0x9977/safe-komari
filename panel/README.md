# safe-komari

[English](./README.md) | [简体中文](./README_zh-cn.md)

**safe-komari** is a security-hardened fork of [Komari](https://github.com/komari-monitor/komari), a self-hosted server monitoring tool. It keeps the reporting pipeline, the public homepage and the core admin surface, and deliberately removes the high-risk subsystems an internet-facing monitor does not need.

## What is kept

- **Agent reporting**: metrics upload, live status and history storage.
- **Billing bookkeeping**: per-client billing cycle and traffic renewal.
- **Homepage & core admin**: the embedded web frontend plus essential admin/account APIs.

## What is removed (attack surface reduction)

- Web terminal, exec and scheduled task subsystems
- Plugin subsystem and the embedded JS runtime
- Theme/skin system (only the embedded default theme is served)
- Backup/restore and chunked upload subsystems
- Notification senders (auto renewal bookkeeping is kept)
- OAuth login and auto-discovery client registration

## Quick start

The repository is self-contained: the frontend `dist` is committed under `web/public/defaultTheme/dist`, so a plain `docker build` produces a working image.

```bash
docker build -f Dockerfile.safe -t safe-komari:0.2.0 .
docker run -d --name safe-komari \
  -p 25774:25774 \
  -v safe-komari-data:/app/data \
  safe-komari:0.2.0
```

Then open `http://your-server:25774/` and finish the installation wizard. Data is stored under `/app/data` (SQLite).

For the reporting client, use [safe-komari-agent](https://github.com/0x9977/safe-komari) (the agent sources live in the same monorepo).

## Upstream and license

safe-komari is based on [Komari](https://github.com/komari-monitor/komari) by Akizon77 and its contributors — many thanks for the original work.

Licensing is inherited from the upstream project: see [LICENSE](./LICENSE) (MIT) and [NOTICE](./NOTICE).

> [!WARNING]
> Deploy safe-komari only on systems you own or are authorized to manage. The developers accept no liability for unauthorized access or misuse.
