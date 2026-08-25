package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	monitoring "github.com/komari-monitor/komari-agent/monitoring/unit"
)

// 安全版版本标识（cmd 包的 Version 为主版本，这里用于上报给面板展示）
const SafeVersion = "0.1.0-safe"

func basicInfoURL() string {
	return strings.TrimSuffix(flags.Endpoint, "/") + "/api/clients/uploadBasicInfo?token=" + flags.Token
}

// DoUploadBasicInfoWorks 周期上报基础信息（系统/CPU/磁盘/内存总量等静态信息）。
func DoUploadBasicInfoWorks() {
	ticker := time.NewTicker(time.Duration(flags.InfoReportInterval) * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		if err := uploadBasicInfo(); err != nil {
			log.Println("基础信息上报失败:", err)
		}
	}
}

// UpdateBasicInfo 立即上报一次基础信息。
func UpdateBasicInfo() {
	if err := uploadBasicInfo(); err != nil {
		log.Println("基础信息上报失败:", err)
	} else {
		log.Println("基础信息上报成功。")
	}
}

func uploadBasicInfo() error {
	cpu := monitoring.CpuStaticInfo()
	osname := monitoring.OSName()
	kernelVersion := monitoring.KernelVersion()
	ipv4, ipv6, _ := monitoring.GetIPAddress()

	data := map[string]interface{}{
		"cpu_name":           cpu.CPUName,
		"cpu_cores":          cpu.CPUCores,
		"cpu_physical_cores": cpu.CPUPhysicalCores,
		"arch":               cpu.CPUArchitecture,
		"os":                 osname,
		"kernel_version":     kernelVersion,
		"ipv4":               ipv4,
		"ipv6":               ipv6,
		"mem_total":          monitoring.Ram().Total,
		"swap_total":         monitoring.Swap().Total,
		"disk_total":         monitoring.Disk().Total,
		"gpu_name":           monitoring.GpuName(),
		"virtualization":     monitoring.Virtualized(),
		"version":            SafeVersion,
	}

	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}

	req, err := http.NewRequest("POST", basicInfoURL(), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}
