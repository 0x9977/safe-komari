package clients

import (
	"testing"
	"time"

	"github.com/komari-monitor/komari/cmd/flags"
	"github.com/komari-monitor/komari/database/dbcore"
	"github.com/komari-monitor/komari/database/models"
)

func TestSaveClientInfoDropsNonWhitelistedFields(t *testing.T) {
	flags.DatabaseType = "sqlite"
	flags.DatabaseFile = "file:save_client_info_whitelist?mode=memory&cache=shared"

	db := dbcore.GetDBInstance()
	clientUUID := "client-whitelist"
	now := time.Now().UTC()
	if err := db.Create(&models.Client{
		UUID:      clientUUID,
		Token:     "token-whitelist",
		Name:      "original",
		Price:     10,
		Hidden:    false,
		CreatedAt: now,
		UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("create client: %v", err)
	}

	// 混入管理字段的 agent 上报：白名单外字段必须被丢弃。
	err := SaveClientInfo(map[string]interface{}{
		"uuid":         clientUUID,
		"version":      "0.1.0-safe",
		"cpu_name":     "test cpu",
		"price":        12345,
		"hidden":       true,
		"expired_at":   "2099-01-01",
		"token":        "hijacked-token",
		"name":         "pwned",
		"auto_renewal": true,
	})
	if err != nil {
		t.Fatalf("save client info: %v", err)
	}

	var got models.Client
	if err := db.First(&got, "uuid = ?", clientUUID).Error; err != nil {
		t.Fatalf("load client: %v", err)
	}
	if got.Version != "0.1.0-safe" || got.CpuName != "test cpu" {
		t.Fatalf("whitelisted fields were not applied: version=%q cpu_name=%q", got.Version, got.CpuName)
	}
	if got.Price != 10 {
		t.Fatalf("price was overwritten by agent report: %v", got.Price)
	}
	if got.Hidden {
		t.Fatal("hidden was overwritten by agent report")
	}
	if got.Name != "original" {
		t.Fatalf("name was overwritten by agent report: %q", got.Name)
	}
	if got.Token != "token-whitelist" {
		t.Fatalf("token was overwritten by agent report: %q", got.Token)
	}
	if got.AutoRenewal {
		t.Fatal("auto_renewal was overwritten by agent report")
	}

	// 全部字段都在白名单外时直接报错，不产生空更新。
	if err := SaveClientInfo(map[string]interface{}{"uuid": clientUUID, "price": 1}); err == nil {
		t.Fatal("expected error when no whitelisted field is present")
	}
}
