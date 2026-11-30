package httpserver

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/dujiao-next/internal/config"
	admincontract "github.com/dujiao-next/internal/modules/identity/admin/contract"
	admindomain "github.com/dujiao-next/internal/modules/identity/admin/domain"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

type setupAdminStore struct {
	admincontract.Store
	admin *admindomain.Admin
}

func (s *setupAdminStore) Count() (int64, error) {
	if s.admin != nil {
		return 1, nil
	}
	return 0, nil
}

func (s *setupAdminStore) Create(admin *admindomain.Admin) error {
	s.admin = admin
	return nil
}

func TestWebSetupClaimsEmptyInstallation(t *testing.T) {
	cfg := &config.Config{App: config.AppConfig{SecretKey: "example-install-key"}}
	cfg.Web.AdminPath = "/console"
	cfg.Security.PasswordPolicy.MinLength = 12
	store := &setupAdminStore{}
	router := gin.New()
	registerWebSetup(router, cfg, store)
	router.GET("/console/", func(c *gin.Context) { c.Status(http.StatusOK) })
	request := func(method, path string, body url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		out := httptest.NewRecorder()
		router.ServeHTTP(out, r)
		return out
	}
	if out := request(http.MethodGet, "/console/", nil); out.Code != 303 || out.Header().Get("Location") != installPath {
		t.Fatalf("expected setup redirect, got %d", out.Code)
	}
	if out := request(http.MethodGet, installPath, nil); out.Code != 200 || !strings.Contains(out.Body.String(), "Installation code") {
		t.Fatalf("setup page did not render, got %d", out.Code)
	}
	body := url.Values{"code": {"wrong"}, "password": {"test passphrase"}, "confirm": {"test passphrase"}}
	if out := request(http.MethodPost, installPath, body); out.Code != 401 || store.admin != nil {
		t.Fatalf("invalid claim was accepted, got %d", out.Code)
	}
	body.Set("code", config.SetupCode(cfg.App.SecretKey))
	if out := request(http.MethodPost, installPath, body); out.Code != 303 || out.Header().Get("Location") != "/console/" {
		t.Fatalf("claim did not redirect to login, got %d", out.Code)
	}
	if store.admin == nil || store.admin.Username != "admin" || !store.admin.IsSuper {
		t.Fatal("super administrator was not created")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(store.admin.PasswordHash), []byte(body.Get("password"))); err != nil {
		t.Fatal("password was not stored as a valid hash")
	}
	if out := request(http.MethodPost, installPath, body); out.Code != 404 {
		t.Fatalf("setup remained open after successful claim, got %d", out.Code)
	}
}
