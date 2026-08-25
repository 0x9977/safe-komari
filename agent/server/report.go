package server

import (
	"crypto/tls"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/komari-monitor/komari-agent/dnsresolver"
	"github.com/komari-monitor/komari-agent/monitoring"
	pkg_flags "github.com/komari-monitor/komari-agent/cmd/flags"
)

// 安全版核心约束：
// 1. 只建立到面板的出站连接，本 agent 不监听任何端口。
// 2. 只发送（指标 JSON），从不根据收到的消息做任何事——读循环读完即丢。
// 3. TLS 证书始终校验，不提供任何跳过校验的选项。

var flags = pkg_flags.GlobalConfig

func reportURL() string {
	// 固定 v1 端点：wss://host/api/clients/report?token=...
	ep := strings.TrimSuffix(flags.Endpoint, "/")
	switch {
	case strings.HasPrefix(ep, "https://"):
		return strings.Replace(ep, "https://", "wss://", 1) + "/api/clients/report?token=" + flags.Token
	case strings.HasPrefix(ep, "http://"):
		return strings.Replace(ep, "http://", "ws://", 1) + "/api/clients/report?token=" + flags.Token
	case strings.HasPrefix(ep, "wss://"), strings.HasPrefix(ep, "ws://"):
		return ep + "/api/clients/report?token=" + flags.Token
	default:
		return "wss://" + ep + "/api/clients/report?token=" + flags.Token
	}
}

func httpClient() *http.Client {
	// dnsresolver 已净化：不含 ignoreUnsafeCert 分支，TLS 证书始终校验。
	return dnsresolver.GetHTTPClient(30 * time.Second)
}

// ReportLoop 持续上报指标；断线后按 ReconnectInterval 重连。
func ReportLoop() {
	for {
		err := reportOnce()
		if err != nil {
			log.Println("上报连接中断:", err, "—", flags.ReconnectInterval, "秒后重连")
		}
		time.Sleep(time.Duration(flags.ReconnectInterval) * time.Second)
	}
}

func reportOnce() error {
	dialer := &websocket.Dialer{
		HandshakeTimeout: 15 * time.Second,
		TLSClientConfig:  &tls.Config{}, // 默认校验
		Proxy:            http.ProxyFromEnvironment,
	}

	conn, resp, err := dialer.Dial(reportURL(), nil)
	if err != nil {
		if resp != nil {
			return fmt.Errorf("连接面板失败: %w (HTTP %d)", err, resp.StatusCode)
		}
		return fmt.Errorf("连接面板失败: %w", err)
	}
	defer conn.Close()
	log.Println("已连接面板，开始上报。")

	// 收到的任何消息一律丢弃。安全版没有 exec/terminal/task 处理代码，
	// 这里读出来只是为了维持协议与排空对端数据。
	go func() {
		conn.SetReadLimit(64 * 1024)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
			// 忽略内容。即使是面板（或链路上的攻击者）发来的 exec/terminal 指令也毫无效果。
		}
	}()

	interval := time.Duration(flags.Interval * float64(time.Second))
	if interval < time.Second {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for range ticker.C {
		payload := monitoring.GenerateReport()
		conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
		if err := conn.WriteMessage(websocket.TextMessage, payload); err != nil {
			return fmt.Errorf("上报失败: %w", err)
		}
	}
	return nil
}
