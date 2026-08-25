package public

import (
	"embed"
	"html"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/komari-monitor/komari/internal/config"
)

//go:embed defaultTheme
var PublicFS embed.FS

// 常量定义
const (
	DataDir            = "./data"
	FaviconFile        = "favicon.ico"
	DefaultTheme       = "default"
	LanguageCookieName = "language"

	// 主题内部结构定义
	DistDir   = "dist"       // 静态资源存放目录
	IndexFile = "index.html" // 相对于 DistDir
)

func init() {
	_ = os.MkdirAll(DataDir, 0755)
}

func normalizeHTMLLanguage(language string) string {
	language = strings.TrimSpace(strings.ReplaceAll(language, "_", "-"))
	if len(language) < 2 || len(language) > 32 {
		return ""
	}

	for _, r := range language {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			continue
		}
		return ""
	}

	return language
}

func replaceHTMLLanguage(htmlStr, language string) string {
	language = normalizeHTMLLanguage(language)
	if language == "" {
		return htmlStr
	}

	replacements := []struct {
		old string
		new string
	}{
		{`<html lang="en">`, `<html lang="` + language + `">`},
		{`<html lang='en'>`, `<html lang='` + language + `'>`},
		{`<html>`, `<html lang="` + language + `">`},
	}

	for _, replacement := range replacements {
		if strings.Contains(htmlStr, replacement.old) {
			return strings.Replace(htmlStr, replacement.old, replacement.new, 1)
		}
	}

	return htmlStr
}

func stripServiceWorkerRegistration(html string) string {
	return strings.ReplaceAll(html, `<script id="vite-plugin-pwa:register-sw" src="/registerSW.js"></script>`, "")
}

// Static 注册静态资源和 SPA 路由处理。仅服务内嵌 defaultTheme。
func Static(r *gin.RouterGroup, noRoute func(handlers ...gin.HandlerFunc)) {
	static(r, noRoute, false)
}

// StaticRestricted serves only the embedded default frontend for restricted
// startup listeners (install/recovery/migration guides).
func StaticRestricted(r *gin.RouterGroup, noRoute func(handlers ...gin.HandlerFunc)) {
	static(r, noRoute, true)
}

func static(r *gin.RouterGroup, noRoute func(handlers ...gin.HandlerFunc), restricted bool) {
	// 初始化嵌入式文件系统，指向 defaultTheme 根目录
	defaultThemeFS, err := fs.Sub(PublicFS, "defaultTheme")
	if err != nil {
		panic("you may forget to put dist of frontend to web/public/defaultTheme/dist")
	}

	getConfig := func() map[string]any {
		cfg, _ := config.GetMany(map[string]any{
			config.DescriptionKey: "A simple server monitor tool.",
			config.SitenameKey:    "safe-komari",
		})
		return cfg
	}

	// getFileContent 从嵌入式 defaultTheme 读取文件。
	// filePath: 相对于主题根目录的路径 (例如 "komari-theme.json" 或 "dist/assets/a.js")
	// 返回: content, contentType, exists
	getFileContent := func(relativePath string) ([]byte, string, bool) {
		cleanPath := strings.TrimPrefix(relativePath, "/")

		cleanPath = filepath.Clean(cleanPath)

		embedPath := filepath.ToSlash(cleanPath)
		if strings.Contains(embedPath, "..") {
			return nil, "", false
		}

		if content, err := fs.ReadFile(defaultThemeFS, embedPath); err == nil {
			return content, mime.TypeByExtension(filepath.Ext(embedPath)), true
		}

		return nil, "", false
	}

	// 核心逻辑：渲染 Index.html
	serveIndex := func(c *gin.Context) {
		// 获取 dist/index.html (相对于主题根目录)
		targetFile := path.Join(DistDir, IndexFile)
		content, _, exists := getFileContent(targetFile)
		if !exists {
			c.String(http.StatusNotFound, "Index file missing (defaultTheme/dist/index.html).")
			return
		}

		htmlStr := string(content)
		if restricted {
			htmlStr = stripServiceWorkerRegistration(htmlStr)
		}
		if language, err := c.Cookie(LanguageCookieName); err == nil {
			htmlStr = replaceHTMLLanguage(htmlStr, language)
		}

		cfg := getConfig()

		// 执行 HTML 内容替换。动态值（站点名/描述）注入 <title> 与
		// <meta> 前必须 HTML 转义，防止存储型 XSS。
		sitename := html.EscapeString(cfg[config.SitenameKey].(string))
		description := html.EscapeString(cfg[config.DescriptionKey].(string))
		// 兼容两代内嵌 dist 的兜底 title：当前已提交的 dist 仍为
		// "<title>Komari Monitor</title>"；后续 monorepo 组装切换为
		// "<title>safe-komari</title>" 后同样可被站点名覆盖。
		replacer := strings.NewReplacer(
			"<title>Komari Monitor</title>", "<title>"+sitename+"</title>",
			"<title>safe-komari</title>", "<title>"+sitename+"</title>",
			"A simple server monitor tool.", description,
		)

		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(replacer.Replace(htmlStr)))
	}

	// ================= 路由定义 =================
	// 1. Favicon 优先策略：./data/favicon.ico（管理员上传），其次内嵌主题 favicon。
	r.GET("/favicon.ico", func(c *gin.Context) {
		if !restricted {
			localFavicon := filepath.Join(DataDir, FaviconFile)
			if _, err := os.Stat(localFavicon); err == nil {
				c.File(localFavicon)
				return
			}
		}

		themeFaviconPath := path.Join(DistDir, FaviconFile)
		if content, mimeType, exists := getFileContent(themeFaviconPath); exists {
			c.Data(http.StatusOK, mimeType, content)
			return
		}

		c.Status(http.StatusNotFound)
	})

	// 2. 静态资源路由 /themes/default/*path（保持旧路径兼容，仅服务内嵌 defaultTheme）
	r.GET("/themes/:id/*path", func(c *gin.Context) {
		if c.Param("id") != DefaultTheme {
			c.Status(http.StatusNotFound)
			return
		}
		content, mimeType, exists := getFileContent(c.Param("path"))
		if exists {
			c.Data(http.StatusOK, mimeType, content)
			return
		}
		c.Status(http.StatusNotFound)
	})

	// 3. SPA 路由 (noRoute)
	noRoute(func(c *gin.Context) {
		// API 路径不参与 SPA 回退：未注册/已删除的接口一律 404，
		// 不能把 200 + index.html 当作接口响应返回（含非 GET 方法）。
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.Status(http.StatusNotFound)
			return
		}
		if c.Request.Method != http.MethodGet {
			c.Status(http.StatusNotFound)
			return
		}
		//
		func() {
			tempKey := c.Query("temp_key")
			if tempKey == "" {
				return
			}

			tempKeyExpireTime, err := config.GetAs[int64]("tempory_share_token_expire_at", 0)
			if err != nil {
				return
			}
			allowTempKey, err := config.GetAs[string]("tempory_share_token", "")
			if err != nil {
				return
			}

			if allowTempKey == "" || tempKey != allowTempKey {
				return
			}
			now := time.Now().Unix()
			if tempKeyExpireTime < now {
				return
			}
			expireSeconds := int(tempKeyExpireTime - now)
			if expireSeconds > 0 {
				c.SetCookie(
					"temp_key",    // key
					tempKey,       // value
					expireSeconds, // maxAge（秒）
					"/",           // path
					"",            // domain
					false,         // secure
					false,         // httpOnly
				)
			}
		}()

		reqPath := c.Request.URL.Path

		// SPA 静态资源回退
		distPath := path.Join(DistDir, reqPath)
		if content, mimeType, exists := getFileContent(distPath); exists {
			c.Data(http.StatusOK, mimeType, content)
			return
		}

		// 路由 (如 /dashboard, /settings) -> 返回 index.html
		serveIndex(c)
	})
}
