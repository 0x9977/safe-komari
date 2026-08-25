package public

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/komari-monitor/komari/internal/config"
)

func TestNormalizeHTMLLanguage(t *testing.T) {
	tests := map[string]struct {
		input string
		want  string
	}{
		"hyphen language": {
			input: "zh-CN",
			want:  "zh-CN",
		},
		"underscore language": {
			input: "zh_CN",
			want:  "zh-CN",
		},
		"reject script injection": {
			input: `zh-CN" autofocus`,
		},
		"reject too short": {
			input: "z",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := normalizeHTMLLanguage(tt.input); got != tt.want {
				t.Fatalf("normalizeHTMLLanguage(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestReplaceHTMLLanguage(t *testing.T) {
	tests := map[string]struct {
		html     string
		language string
		want     string
	}{
		"replace existing lang": {
			html:     `<html lang="en"><head></head></html>`,
			language: "zh-CN",
			want:     `<html lang="zh-CN"><head></head></html>`,
		},
		"insert missing lang": {
			html:     `<html><head></head></html>`,
			language: "ja_JP",
			want:     `<html lang="ja-JP"><head></head></html>`,
		},
		"ignore invalid lang": {
			html:     `<html lang="en"><head></head></html>`,
			language: `zh-CN" autofocus`,
			want:     `<html lang="en"><head></head></html>`,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := replaceHTMLLanguage(tt.html, tt.language); got != tt.want {
				t.Fatalf("replaceHTMLLanguage() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStaticEscapesSitenameInjection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Chdir(t.TempDir())

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open config db: %v", err)
	}
	config.SetDb(db)
	if err := config.Set(config.SitenameKey, `Komari</title><script>alert(1)</script>`); err != nil {
		t.Fatalf("set sitename: %v", err)
	}
	if err := config.Set(config.DescriptionKey, `desc"><script>alert(2)</script>`); err != nil {
		t.Fatalf("set description: %v", err)
	}

	router := gin.New()
	Static(router.Group("/"), func(handlers ...gin.HandlerFunc) {
		router.NoRoute(handlers...)
	})

	indexRequest := httptest.NewRequest("GET", "/", nil)
	indexRecorder := httptest.NewRecorder()
	router.ServeHTTP(indexRecorder, indexRequest)
	if indexRecorder.Code != 200 {
		t.Fatalf("index status = %d, want 200", indexRecorder.Code)
	}
	body, err := io.ReadAll(indexRecorder.Result().Body)
	if err != nil {
		t.Fatalf("read index: %v", err)
	}
	if strings.Contains(string(body), "<script>alert(") {
		t.Fatalf("unescaped markup injected into index.html: %q", body)
	}
	if !strings.Contains(string(body), "&lt;script&gt;alert(1)") || !strings.Contains(string(body), "&lt;script&gt;alert(2)") {
		t.Fatalf("sitename/description was not HTML-escaped: %.200q", body)
	}
}

func TestStaticServesEmbeddedDefaultThemeOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Chdir(t.TempDir())

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open config db: %v", err)
	}
	config.SetDb(db)

	router := gin.New()
	StaticRestricted(router.Group("/"), func(handlers ...gin.HandlerFunc) {
		router.NoRoute(handlers...)
	})

	// 非 default 主题 ID 必须返回 404：皮肤覆盖服务已移除。
	request := httptest.NewRequest("GET", "/themes/custom/dist/index.html", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != 404 {
		t.Fatalf("custom theme status = %d, want 404", recorder.Code)
	}

	// /themes/default/ 路径仍可访问内嵌 defaultTheme。
	request = httptest.NewRequest("GET", "/themes/default/dist/index.html", nil)
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != 200 {
		t.Fatalf("default theme asset status = %d, want 200", recorder.Code)
	}
	body, err := io.ReadAll(recorder.Result().Body)
	if err != nil {
		t.Fatalf("read default theme asset: %v", err)
	}
	if !strings.Contains(strings.ToLower(string(body)), "<!doctype html") {
		t.Fatalf("unexpected default theme asset body (want html): %.120q", body)
	}

	// 已删除/未注册的 API 路径必须 404，而不是回落到 200 的 SPA index.html。
	for _, requestPath := range []string{"/api/admin/pprof/cmd", "/api/clients/register", "/api/nonexistent"} {
		apiRequest := httptest.NewRequest("GET", requestPath, nil)
		apiRecorder := httptest.NewRecorder()
		router.ServeHTTP(apiRecorder, apiRequest)
		if apiRecorder.Code != 404 {
			t.Fatalf("unmatched API path %s status = %d, want 404", requestPath, apiRecorder.Code)
		}
		if body, err := io.ReadAll(apiRecorder.Result().Body); err == nil && strings.Contains(strings.ToLower(string(body)), "<!doctype html") {
			t.Fatalf("unmatched API path %s served SPA index", requestPath)
		}
	}

	// SPA 回退返回内嵌 index.html，且受限模式去掉 service worker 注册。
	indexRequest := httptest.NewRequest("GET", "/database-recovery", nil)
	indexRecorder := httptest.NewRecorder()
	router.ServeHTTP(indexRecorder, indexRequest)
	indexBody, err := io.ReadAll(indexRecorder.Result().Body)
	if err != nil {
		t.Fatalf("read restricted index: %v", err)
	}
	if strings.Contains(string(indexBody), `vite-plugin-pwa:register-sw`) {
		t.Fatal("restricted index still registers a service worker")
	}
	if !strings.Contains(strings.ToLower(string(indexBody)), "<!doctype html") {
		t.Fatalf("restricted index did not serve the embedded default theme: %.120q", indexBody)
	}
}
