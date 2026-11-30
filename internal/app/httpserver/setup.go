package httpserver

import (
	"crypto/subtle"
	_ "embed"
	"html/template"
	"net/http"
	"strings"

	"github.com/dujiao-next/internal/config"
	adminapplication "github.com/dujiao-next/internal/modules/identity/admin/application"
	admincontract "github.com/dujiao-next/internal/modules/identity/admin/contract"
	"github.com/dujiao-next/internal/shared/passwordpolicy"
	"github.com/gin-gonic/gin"
)

const installPath = "/api/v1/setup"

//go:embed setup.html
var setupHTML string

var setupPage = template.Must(template.New("setup").Parse(setupHTML))

type setupCopy struct {
	Lang, Title, Details, Code, Password, Confirm, Submit, Invalid, Weak string
}

func setupText(language string) setupCopy {
	language = strings.ToLower(language)
	switch {
	case strings.HasPrefix(language, "zh-tw"), strings.HasPrefix(language, "zh-hant"), strings.HasPrefix(language, "zh-hk"):
		return setupCopy{"zh-Hant", "設定管理員", "為 admin 帳號設定密碼。使用 dujiao-next setup-code 取得安裝碼。", "安裝碼", "密碼", "確認密碼", "建立管理員", "安裝碼無效。", "密碼不符合安全要求，或兩次輸入不同。"}
	case strings.HasPrefix(language, "zh"):
		return setupCopy{"zh-Hans", "设置管理员", "为 admin 账号设置密码。使用 dujiao-next setup-code 获取安装码。", "安装码", "密码", "确认密码", "创建管理员", "安装码无效。", "密码不符合安全要求，或两次输入不同。"}
	default:
		return setupCopy{"en", "Set up the administrator", "Set the password for admin. Run dujiao-next setup-code to obtain the installation code.", "Installation code", "Password", "Confirm password", "Create administrator", "The installation code is invalid.", "Passwords must match and comply with the configured password policy."}
	}
}

func registerWebSetup(r *gin.Engine, cfg *config.Config, admins admincontract.Store) {
	adminPath := cfg.Web.AdminPath
	setupCode := []byte(config.SetupCode(cfg.App.SecretKey))

	r.Use(func(c *gin.Context) {
		path := c.Request.URL.Path
		if c.Request.Method == http.MethodGet && (path == adminPath || path == adminPath+"/" || path == adminPath+"/login") {
			count, err := admins.Count()
			if err == nil && count == 0 {
				c.Header("Cache-Control", "no-store")
				c.Redirect(http.StatusSeeOther, installPath)
				c.Abort()
				return
			}
		}
		c.Next()
	})

	handle := func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
		c.Header("X-Robots-Tag", "noindex")
		count, err := admins.Count()
		if err != nil {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		if count != 0 {
			c.Status(http.StatusNotFound)
			return
		}
		copy := setupText(c.GetHeader("Accept-Language"))
		showPage := func(status int, message string) {
			c.Header("Content-Type", "text/html; charset=utf-8")
			c.Status(status)
			_ = setupPage.Execute(c.Writer, struct {
				setupCopy
				Error string
			}{copy, message})
		}
		if c.Request.Method == http.MethodGet {
			showPage(http.StatusOK, "")
			return
		}
		if c.GetHeader("Sec-Fetch-Site") == "cross-site" {
			c.Status(http.StatusForbidden)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		if err := c.Request.ParseForm(); err != nil {
			c.Status(http.StatusBadRequest)
			return
		}
		if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(c.Request.PostForm.Get("code"))), setupCode) != 1 {
			showPage(http.StatusUnauthorized, copy.Invalid)
			return
		}
		password := c.Request.PostForm.Get("password")
		if len(password) == 0 || len(password) > 72 || password != c.Request.PostForm.Get("confirm") ||
			passwordpolicy.Validate(cfg.Security.PasswordPolicy.ValidationPolicy(), password) != nil {
			showPage(http.StatusBadRequest, copy.Weak)
			return
		}
		// A fixed bootstrap username has a unique index, so concurrent claims
		// cannot create a second administrator even across processes.
		if _, err := adminapplication.InitDefaultAdmin(admins, "admin", password); err != nil {
			c.Status(http.StatusConflict)
			return
		}
		c.Redirect(http.StatusSeeOther, adminPath+"/")
	}
	r.GET(installPath, handle)
	r.POST(installPath, handle)
}
