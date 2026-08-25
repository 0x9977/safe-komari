#!/usr/bin/env bash
# safe-komari-agent 安装脚本（安全版：只上报，不接受任何命令）
#
# 用法:
#   curl -fsSLo install.sh <本脚本地址> && sudo bash install.sh -e https://panel.example.com -t <token>
#
# 与官方 install.sh 的区别:
#   1. 安装前会检测并【彻底移除】已存在的 komari-agent（systemd/OpenRC/procd/launchd/裸进程/Docker 容器）
#   2. 安装的是 safe-komari-agent：无 exec/terminal/自动更新/自动发现/ping 探测
#   3. 下载强制 https + --fail + sha256 校验（--sha256 未提供时给出明确警告并退出，可用 --skip-checksum 跳过）
#   4. token 写入 0600 的环境文件，不进服务单元文件、不进 ps 可见的命令行

set -euo pipefail

# ============================== 可配置常量 ==============================
SAFE_SERVICE_NAME="safe-komari-agent"
SAFE_TARGET_DIR="/opt/safe-komari-agent"
SAFE_BIN="${SAFE_TARGET_DIR}/safe-agent"
# 默认下载源：safe-komari monorepo 的 release（0x9977/safe-komari，agent 资产挂在该仓库）。自行分发时用 --repo 或 --url 覆盖。
DEFAULT_REPO="0x9977/safe-komari"
DEFAULT_VERSION=""                            # 空 = latest
# 官方 agent 的已知服务名/路径（用于清理）
LEGACY_SERVICE_NAMES="komari-agent"
LEGACY_TARGET_DIRS="/opt/komari /usr/local/komari"
LEGACY_BINS="/opt/komari/agent /usr/local/komari/agent"

# ============================== 颜色 ==============================
if [ -t 1 ]; then
    RED='\033[0;31m'; GREEN='\033[0;32m'; YELLOW='\033[1;33m'; CYAN='\033[0;36m'; NC='\033[0m'
else
    RED=''; GREEN=''; YELLOW=''; CYAN=''; NC=''
fi
log_info()    { echo -e "${CYAN}[INFO]${NC} $*"; }
log_success() { echo -e "${GREEN}[ OK ]${NC} $*"; }
log_warn()    { echo -e "${YELLOW}[WARN]${NC} $*"; }
log_error()   { echo -e "${RED}[FAIL]${NC} $*"; }
log_step()    { echo -e "\n${CYAN}==>${NC} $*"; }

# ============================== 参数解析 ==============================
ENDPOINT=""; TOKEN=""
EXPECTED_SHA256=""
DOWNLOAD_URL=""
REPO=""
VERSION=""
INSTALL_SERVICE_NAME="$SAFE_SERVICE_NAME"
SERVICE_USER="${SUDO_USER:-$(id -un)}"
GITHUB_PROXY=""
SKIP_CHECKSUM=false
UNINSTALL_ONLY=false
NO_CLEAN_LEGACY=false

print_usage() {
    cat <<EOF
safe-komari-agent 安装器（安全版：仅上报系统指标，不执行任何面板命令）

用法: bash install.sh -e <endpoint> -t <token> [选项]

必选:
  -e, --endpoint URL        面板地址 (https://panel.example.com)
  -t, --token TOKEN         面板分配的 agent token

下载源（三选一，默认 GitHub Release）:
  --url URL                 直接指定二进制下载地址（必须 https）
  --repo OWNER/NAME         指定 GitHub 仓库（默认内置 safe 版发布仓库）
  --version TAG             指定版本（默认 latest）

校验:
  --sha256 HASH             期望的二进制 sha256（强烈建议提供）
  --skip-checksum           跳过哈希校验（不推荐）

安装行为:
  --ghproxy URL             GitHub 加速代理前缀（如 https://ghfast.top）
  --service-name NAME       服务名（默认 $SAFE_SERVICE_NAME）
  --service-user USER       运行用户（默认保持当前 sudo 用户；不建议 root）
  --no-clean-legacy         不清理旧版 komari-agent
  --uninstall               仅卸载 safe-komari-agent（含旧版清理）后退出
EOF
}

while [ $# -gt 0 ]; do
    case "$1" in
        -e|--endpoint) ENDPOINT="${2:?}"; shift 2 ;;
        -t|--token) TOKEN="${2:?}"; shift 2 ;;
        --sha256) EXPECTED_SHA256="${2:?}"; shift 2 ;;
        --url) DOWNLOAD_URL="${2:?}"; shift 2 ;;
        --repo) REPO="${2:?}"; shift 2 ;;
        --version) VERSION="${2:?}"; shift 2 ;;
        --ghproxy) GITHUB_PROXY="${2:?}"; shift 2 ;;
        --service-name) INSTALL_SERVICE_NAME="${2:?}"; shift 2 ;;
        --service-user) SERVICE_USER="${2:?}"; shift 2 ;;
        --no-clean-legacy) NO_CLEAN_LEGACY=true; shift ;;
        --uninstall) UNINSTALL_ONLY=true; shift ;;
        --skip-checksum) SKIP_CHECKSUM=true; shift ;;
        -h|--help) print_usage; exit 0 ;;
        *) log_error "未知参数: $1"; print_usage; exit 1 ;;
    esac
done

# ============================== root 检查 ==============================
if [ "$EUID" -ne 0 ]; then
    log_error "本脚本需要 root 权限管理服务，请使用 sudo 运行。"
    exit 1
fi

# ============================== 旧版 komari-agent 清理 ==============================
# 按模式杀进程，但排除本脚本自身及其全部祖先：
# pkill -f 会匹配任何 cmdline 含 "komari-agent" 的进程——包括包装本脚本的
# sh -c '...'，不排除会误杀安装器自己（容器/SSH 包装场景实测会发生）。
kill_matching() {
    local pat="$1" pid p tree=" $$ "
    p=${PPID:-0}
    while [ -n "$p" ] && [ "$p" != "0" ]; do
        tree="${tree}${p} "
        p=$(awk '/^PPid:/{print $2}' "/proc/$p/status" 2>/dev/null)
    done
    for pid in $(pgrep -f "$pat" 2>/dev/null); do
        case "$tree" in *" $pid "*) continue ;; esac
        kill "$pid" 2>/dev/null && log_info "已终止进程: pid=$pid (匹配: $pat)" || true
    done
}

remove_legacy_komari() {
    log_step "检测并移除旧版 komari-agent"
    for svc in $LEGACY_SERVICE_NAMES; do
        # systemd：有 systemctl 就走 systemctl；没有也要按路径直接删单元文件
        if command -v systemctl >/dev/null 2>&1; then
            if systemctl list-unit-files 2>/dev/null | grep -q "${svc}.service" || [ -f "/etc/systemd/system/${svc}.service" ]; then
                log_info "停止并禁用 systemd 服务 ${svc}..."
                systemctl stop "${svc}.service" 2>/dev/null || true
                systemctl disable "${svc}.service" 2>/dev/null || true
            fi
        fi
        local_removed=false
        for f in "/etc/systemd/system/${svc}.service" \
                 "/etc/systemd/system/multi-user.target.wants/${svc}.service" \
                 "/usr/lib/systemd/system/${svc}.service" \
                 "/lib/systemd/system/${svc}.service"; do
            if [ -e "$f" ] || [ -L "$f" ]; then rm -f "$f"; local_removed=true; log_info "已移除 systemd 单元: $f"; fi
        done
        if [ "$local_removed" = true ]; then
            command -v systemctl >/dev/null 2>&1 && systemctl daemon-reload 2>/dev/null || true
            log_success "已移除 systemd 服务 ${svc}"
        fi
        if command -v systemctl >/dev/null 2>&1; then
            for u in $(ls /home 2>/dev/null); do
                uf="/home/$u/.config/systemd/user/${svc}.service"
                [ -f "$uf" ] && rm -f "$uf" && log_info "已移除用户级服务: $uf"
            done
            if [ -n "${SUDO_USER:-}" ] && [ -f "/home/${SUDO_USER}/.config/systemd/user/${svc}.service" ]; then
                rm -f "/home/${SUDO_USER}/.config/systemd/user/${svc}.service"
            fi
        fi
        # OpenRC
        if command -v rc-update >/dev/null 2>&1 && rc-update show 2>/dev/null | grep -q "$svc"; then
            log_info "停止并移除 OpenRC 服务 ${svc}..."
            rc-service "$svc" stop 2>/dev/null || true
            rc-update del "$svc" default 2>/dev/null || true
            rm -f "/etc/init.d/$svc"
            log_success "已移除 OpenRC 服务 ${svc}"
        fi
        # procd (OpenWrt)
        if [ -f "/etc/rc.d/S99${svc}" ] || ls /etc/rc.d/ 2>/dev/null | grep -q "$svc"; then
            log_info "移除 procd 启动项 ${svc}..."
            "/etc/init.d/$svc" stop 2>/dev/null || true
            "/etc/init.d/$svc" disable 2>/dev/null || true
            rm -f "/etc/init.d/$svc"
            rm -f /etc/rc.d/*"${svc}"* 2>/dev/null || true
        fi
        # launchd (macOS)
        for plist in "/Library/LaunchDaemons/com.komari.${svc}.plist" "$HOME/Library/LaunchAgents/com.komari.${svc}.plist"; do
            if [ -f "$plist" ]; then
                log_info "移除 launchd 服务: $plist"
                label=$(basename "$plist" .plist)
                launchctl bootout "system/${label}" 2>/dev/null || launchctl remove "${label}" 2>/dev/null || true
                rm -f "$plist"
            fi
        done
    done

    # Docker 容器化运行的旧版：宿主机 pkill 杀不掉（unless-stopped/always 会自动重拉），
    # 必须直接删容器。实测案例：上游官方 komari-agent 镜像（ghcr.io）被 pkill 后 10 秒内复活。
    if command -v docker >/dev/null 2>&1; then
        for cid in $(docker ps -aq 2>/dev/null); do
            img=$(docker inspect -f '{{.Config.Image}}' "$cid" 2>/dev/null)
            cmd=$(docker inspect -f '{{json .Config.Cmd}} {{json .Config.Entrypoint}}' "$cid" 2>/dev/null)
            name=$(docker inspect -f '{{.Name}}' "$cid" 2>/dev/null)
            # 先排除 safe 版自身（名字里同样含 "komari-agent" 子串）
            case "$img $name" in *safe-komari-agent*) continue ;; esac
            case "$img $cmd $name" in
                *komari-agent*)
                    log_info "发现容器化旧版 komari-agent: ${name} (${img})，移除中..."
                    if docker rm -f "$cid" >/dev/null 2>&1; then
                        log_success "已移除 docker 容器: ${name}"
                    else
                        log_warn "容器 ${name} 移除失败，请手动执行: docker rm -f ${name}"
                    fi
                    ;;
            esac
        done
    fi

    # 杀掉仍在运行的旧二进制（按已知路径 + 进程名；文件已删但进程存活的也要杀）
    for bin in $LEGACY_BINS; do
        if [ -f "$bin" ] || pgrep -f "$bin" >/dev/null 2>&1; then
            kill_matching "$bin"
            rm -f "$bin"
            log_success "已删除二进制: $bin"
        fi
    done
    kill_matching "komari-agent"

    # 清理旧目录（保留 auto-discovery.json 之外的都不需要；net_static.json 为流量统计缓存，一并清除）
    for dir in $LEGACY_TARGET_DIRS; do
        if [ -d "$dir" ]; then
            log_info "移除旧目录 $dir（若残留 auto-discovery.json / net_static.json 一并删除）"
            rm -rf "$dir"
        fi
    done
    log_success "旧版 komari-agent 清理完成。"
}

# --uninstall：清理旧版 + 卸载 safe 版后退出
if [ "$UNINSTALL_ONLY" = true ]; then
    remove_legacy_komari
    log_step "卸载 safe-komari-agent"
    systemctl stop "${INSTALL_SERVICE_NAME}.service" 2>/dev/null || true
    systemctl disable "${INSTALL_SERVICE_NAME}.service" 2>/dev/null || true
    rm -f "/etc/systemd/system/${INSTALL_SERVICE_NAME}.service"
    rm -rf "$SAFE_TARGET_DIR"
    kill_matching "$SAFE_BIN"
    log_success "safe-komari-agent 已卸载。"
    exit 0
fi

# ============================== 参数校验 ==============================
if [ -z "$ENDPOINT" ] || [ -z "$TOKEN" ]; then
    log_error "缺少 -e (endpoint) 或 -t (token)"
    print_usage
    exit 1
fi
case "$ENDPOINT" in
    https://*) ;;
    http://*)  log_warn "endpoint 为 http 明文——token 与监控数据将明文传输，强烈建议使用 https。" ;;
    *)         ENDPOINT="https://${ENDPOINT}" ;;
esac

# ============================== 架构探测 ==============================
# 发布资产仅提供 linux/amd64 与 linux/arm64；其他架构明确报错，
# 避免错下 amd64 二进制到 arm64 机器上（运行时才 cryptic 失败）。
case "$(uname -m)" in
    x86_64)         AGENT_ARCH="amd64" ;;
    aarch64|arm64)  AGENT_ARCH="arm64" ;;
    *) log_error "不支持的 CPU 架构: $(uname -m)（发布资产仅提供 linux/amd64 与 linux/arm64，可自行交叉编译后用 --url 安装）"
       exit 1 ;;
esac

# ============================== 下载（强制 https + --fail + 哈希校验） ==============================
resolve_download_url() {
    if [ -n "$DOWNLOAD_URL" ]; then
        case "$DOWNLOAD_URL" in
            https://*) echo "$DOWNLOAD_URL"; return ;;
            *) log_error "--url 必须是 https 地址（安全版不接受明文/ftp 下载源）"; exit 1 ;;
        esac
    fi
    local repo="${REPO:-$DEFAULT_REPO}"
    local path="latest/download/safe-komari-agent-linux-${AGENT_ARCH}"
    [ -n "$VERSION" ] && path="download/${VERSION}/safe-komari-agent-linux-${AGENT_ARCH}"
    local base="https://github.com/${repo}/releases/${path}"
    if [ -n "$GITHUB_PROXY" ]; then
        case "$GITHUB_PROXY" in
            https://*) echo "${GITHUB_PROXY%/}/${base}" ;;
            *) log_error "--ghproxy 必须是 https 地址"; exit 1 ;;
        esac
    else
        echo "$base"
    fi
}

URL=$(resolve_download_url)
log_step "下载 safe-komari-agent"
log_info "URL: ${CYAN}${URL}${NC}"

if [ "$SKIP_CHECKSUM" = true ]; then
    log_warn "已按参数跳过 sha256 校验（不推荐）。"
elif [ -z "$EXPECTED_SHA256" ]; then
    log_error "未提供 --sha256。安全版安装器默认强制哈希校验；"
    log_error "请从可信渠道获取本版本 sha256 后带上 --sha256 <hash> 重试，"
    log_error "或明确使用 --skip-checksum 自担风险。"
    exit 1
fi

mkdir -p "$SAFE_TARGET_DIR"
TMP_BIN=$(mktemp "${SAFE_TARGET_DIR}/.download.XXXXXX")
trap 'rm -f "$TMP_BIN"' EXIT

if ! curl --fail --location --retry 3 --proto '=https' --tlsv1.2 -o "$TMP_BIN" "$URL"; then
    log_error "下载失败（curl --fail：404/5xx 均视为失败，不会把错误页当二进制）"
    exit 1
fi

if [ "$SKIP_CHECKSUM" != true ]; then
    ACTUAL_SHA256=$(sha256sum "$TMP_BIN" | awk '{print $1}')
    if [ "$ACTUAL_SHA256" != "$EXPECTED_SHA256" ]; then
        log_error "sha256 校验失败！"
        log_error "  期望: $EXPECTED_SHA256"
        log_error "  实际: $ACTUAL_SHA256"
        log_error "下载源可能被篡改或版本不匹配，已中止安装。"
        exit 1
    fi
    log_success "sha256 校验通过。"
fi

mv "$TMP_BIN" "$SAFE_BIN"
trap - EXIT
chmod 0755 "$SAFE_BIN"
log_success "二进制安装至 ${SAFE_BIN}"

# 新二进制已验证落盘后，再清理旧版 komari-agent（先立后破）
[ "$NO_CLEAN_LEGACY" = true ] || remove_legacy_komari

# ============================== 配置文件（token 不进单元文件/命令行） ==============================
ENV_FILE="${SAFE_TARGET_DIR}/safe-agent.env"
umask 077
cat > "$ENV_FILE" <<EOF
AGENT_ENDPOINT=${ENDPOINT}
AGENT_TOKEN=${TOKEN}
EOF
chown "$SERVICE_USER" "$ENV_FILE" 2>/dev/null || chown "$(id -un)" "$ENV_FILE"
chmod 0600 "$ENV_FILE"
log_success "配置写入 ${ENV_FILE}（权限 0600，token 不进服务单元与 ps 输出）"

# ============================== 服务安装 ==============================
install_systemd() {
    local unit="/etc/systemd/system/${INSTALL_SERVICE_NAME}.service"
    # Hardening：无新特权、私有 tmp、锁定更多写路径；NodeExport 只读 /proc /sys
    cat > "$unit" <<EOF
[Unit]
Description=safe-komari-agent (report-only monitoring agent)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
EnvironmentFile=${ENV_FILE}
ExecStart=${SAFE_BIN}
Restart=always
RestartSec=5
# ---- 安全加固 ----
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictSUIDSGID=true
RestrictRealtime=true
LockPersonality=true
MemoryDenyWriteExecute=true
CapabilityBoundingSet=
AmbientCapabilities=
SystemCallArchitectures=native
ReadOnlyPaths=/proc /sys
ReadWritePaths=${SAFE_TARGET_DIR}

[Install]
WantedBy=multi-user.target
EOF
    systemctl daemon-reload
    systemctl enable --now "${INSTALL_SERVICE_NAME}.service"
    sleep 1
    systemctl is-active --quiet "${INSTALL_SERVICE_NAME}.service" \
        && log_success "systemd 服务已启动: ${INSTALL_SERVICE_NAME}" \
        || { log_error "服务启动失败，请查看: journalctl -u ${INSTALL_SERVICE_NAME} -e"; exit 1; }
}

install_openrc() {
    cat > "/etc/init.d/${INSTALL_SERVICE_NAME}" <<EOF
#!/sbin/openrc-run
name="${INSTALL_SERVICE_NAME}"
description="safe-komari-agent (report-only)"
command_background=yes
pidfile="/run/${INSTALL_SERVICE_NAME}.pid"
output_log="/var/log/${INSTALL_SERVICE_NAME}.log"
error_log="/var/log/${INSTALL_SERVICE_NAME}.log"
supervisor=supervise-daemon
command="${SAFE_BIN}"
export AGENT_ENDPOINT="${ENDPOINT}"
export AGENT_TOKEN="${TOKEN}"
EOF
    chmod 0755 "/etc/init.d/${INSTALL_SERVICE_NAME}"
    rc-update add "${INSTALL_SERVICE_NAME}" default
    rc-service "${INSTALL_SERVICE_NAME}" restart
    log_success "OpenRC 服务已启动: ${INSTALL_SERVICE_NAME}"
}

detect_init() {
    if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then echo systemd
    elif command -v rc-update >/dev/null 2>&1; then echo openrc
    elif [ "$(uname)" = "Darwin" ]; then echo launchd
    else echo none; fi
}

case "$(detect_init)" in
    systemd) install_systemd ;;
    openrc)  install_openrc ;;
    launchd)
        PLIST="/Library/LaunchDaemons/com.safe-komari.agent.plist"
        cat > "$PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>com.safe-komari.agent</string>
  <key>ProgramArguments</key><array><string>${SAFE_BIN}</string></array>
  <key>EnvironmentVariables</key><dict>
    <key>AGENT_ENDPOINT</key><string>${ENDPOINT}</string>
    <key>AGENT_TOKEN</key><string>${TOKEN}</string>
  </dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>/var/log/safe-komari-agent.log</string>
  <key>StandardErrorPath</key><string>/var/log/safe-komari-agent.log</string>
</dict></plist>
EOF
        chmod 0644 "$PLIST"
        launchctl bootstrap "system/$PLIST" 2>/dev/null || launchctl load -w "$PLIST"
        log_success "launchd 服务已安装"
        ;;
    none)
        log_warn "未识别 init 系统——已安装二进制与配置，请自行配置守护进程："
        log_warn "  AGENT_ENDPOINT=${ENDPOINT} AGENT_TOKEN=<token> ${SAFE_BIN}"
        ;;
esac

log_step "完成"
echo "  safe-komari-agent 已部署。该版本只上报指标，不执行任何面板命令。"
echo "  日志: journalctl -u ${INSTALL_SERVICE_NAME} -f"
echo "  卸载: sudo bash install.sh --uninstall"
