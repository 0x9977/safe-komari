package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/spf13/cobra"

	pkg_flags "github.com/komari-monitor/komari-agent/cmd/flags"
	"github.com/komari-monitor/komari-agent/server"
)

// Version 通过构建注入: -ldflags "-X cmd.Version=x.y.z"
var Version = "0.2.0"

var flags = pkg_flags.GlobalConfig

var rootCmd = &cobra.Command{
	Use:   "safe-komari-agent",
	Short: "Komari 监控上报代理（安全版）",
	Long: "safe-komari-agent — komari-agent 的最小化安全分支\n" +
		"只做一件事：把本机系统信息（CPU/内存/磁盘/网络/负载/在线时长）周期性上报给 komari 面板。\n\n" +
		"已彻底移除的能力：远程命令执行(exec)、Web 终端(terminal)、任务下发、自动更新、\n" +
		"自动发现、ping 探测、自定义 DNS。面板下发的任何消息都会被忽略。",
	RunE: func(cmd *cobra.Command, args []string) error {
		loadFromEnv()
		if flags.ConfigFile != "" {
			raw, err := os.ReadFile(flags.ConfigFile)
			if err != nil {
				return fmt.Errorf("failed to read config file: %w", err)
			}
			if err := json.Unmarshal(raw, flags); err != nil {
				return fmt.Errorf("failed to parse config file: %w", err)
			}
		}
		if err := validateConfig(); err != nil {
			return err
		}

		fmt.Printf("safe-komari-agent %s (%s)\n", Version, runtime.Version())
		fmt.Println("安全模式：仅上报系统指标，不执行面板下发的任何命令。")
		fmt.Printf("面板: %s\n", flags.Endpoint)

		// 基础信息上报（低频）+ 指标上报循环，全部异步：
		// 防止异常面板（如对 POST 也返回 101 的恶意服务）阻塞主流程。
		// 服务端下发的任何 WS 消息一律被忽略——本 agent 不含命令处理代码。
		go server.DoUploadBasicInfoWorks()
		go server.UpdateBasicInfo()
		go server.ReportLoop()

		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		<-ch
		fmt.Println("收到退出信号，再见。")
		return nil
	},
}

func loadFromEnv() {
	// 与原版一致：环境变量优先级低于 CLI，但高于默认值。
	set := func(dst *string, env string) {
		if *dst == "" {
			if v, ok := os.LookupEnv(env); ok {
				*dst = v
			}
		}
	}
	set(&flags.Endpoint, "AGENT_ENDPOINT")
	set(&flags.Token, "AGENT_TOKEN")
}

func validateConfig() error {
	if flags.Endpoint == "" {
		return fmt.Errorf("缺少面板地址，使用 -e 指定（等价于环境变量 AGENT_ENDPOINT）")
	}
	if flags.Token == "" {
		return fmt.Errorf("缺少 Token，使用 -t 指定（等价于环境变量 AGENT_TOKEN）")
	}
	if flags.Interval <= 0 {
		flags.Interval = 1.0
	}
	if flags.MaxRetries <= 0 {
		flags.MaxRetries = 10
	}
	if flags.ReconnectInterval <= 0 {
		flags.ReconnectInterval = 5
	}
	if flags.InfoReportInterval <= 0 {
		flags.InfoReportInterval = 10
	}
	return nil
}

func init() {
	rootCmd.Flags().SortFlags = false
	f := rootCmd.Flags()

	f.StringVarP(&flags.Endpoint, "endpoint", "e", "", "面板地址，例如 https://panel.example.com")
	f.StringVarP(&flags.Token, "token", "t", "", "面板分配的 Token")
	f.Float64VarP(&flags.Interval, "interval", "c", 1.0, "数据采集间隔（秒）")
	f.IntVar(&flags.MaxRetries, "max-retries", 10, "最大重试次数")
	f.IntVar(&flags.ReconnectInterval, "reconnect-interval", 5, "重连间隔（秒）")
	f.IntVar(&flags.InfoReportInterval, "info-report-interval", 10, "基础信息上报间隔（分钟）")
	f.StringVar(&flags.IncludeNics, "include-nics", "", "仅统计的网卡（逗号分隔，支持通配符）")
	f.StringVar(&flags.ExcludeNics, "exclude-nics", "", "排除统计的网卡（逗号分隔，支持通配符）")
	f.StringVar(&flags.IncludeMountpoints, "include-mountpoints", "", "磁盘统计包含的挂载点（分号分隔）")
	f.IntVar(&flags.MonthRotate, "month-rotate", 0, "流量统计月度重置日（0=禁用）")
	f.BoolVar(&flags.MemoryIncludeCache, "memory-include-cache", false, "内存统计包含缓存/缓冲")
	f.BoolVar(&flags.MemoryReportRawUsed, "memory-report-raw-used", false, "按原始值上报内存占用")
	f.BoolVar(&flags.EnableGPU, "enable-gpu", false, "启用 GPU 监控（调用本机 nvidia-smi 等工具）")
	f.StringVar(&flags.CustomIpv4, "custom-ipv4", "", "自定义上报 IPv4")
	f.StringVar(&flags.CustomIpv6, "custom-ipv6", "", "自定义上报 IPv6")
	f.BoolVar(&flags.GetIpAddrFromNic, "get-ip-addr-from-nic", false, "从网卡获取 IP 地址")
	f.StringVar(&flags.HostProc, "host-proc", "", "容器环境下宿主机 /proc 挂载点")
	f.StringVar(&flags.ConfigFile, "config", "", "JSON 配置文件路径")
	f.StringVar(&flags.PreferIPVersion, "prefer-ip-version", "", "面板连接优先 IP 版本: 4 或 6")
	f.BoolVar(&flags.DisableCompression, "disable-compression", false, "兼容参数（安全版固定 v1 明文 JSON 上报）")

	// 兼容旗标：原版服务定义/文档里可能出现，安全版接受但无对应功能。
	f.BoolVar(new(bool), "disable-auto-update", false, "兼容参数：安全版无自动更新")
	f.BoolVar(new(bool), "disable-web-ssh", false, "兼容参数：安全版无远程控制")
	f.StringVar(new(string), "protocol-version", "", "兼容参数：安全版固定 v1 上报")
	f.StringVar(new(string), "custom-dns", "", "兼容参数：安全版使用系统 DNS")
	f.BoolVar(new(bool), "ignore-unsafe-cert", false, "兼容参数：安全版始终校验 TLS 证书，此参数无效果")
	f.BoolVar(new(bool), "insecure", false, "兼容参数：同上，无效果")
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
