package httpserver

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dujiao-next/internal/config"
	"github.com/gin-gonic/gin"
)

func TestServerProxyMode(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		all                           bool
		peer, forwarded, realIP, want string
	}{
		{"default", false, "192.0.2.1:80", "198.51.100.2", "", "192.0.2.1"},
		{"xff-first", true, "192.0.2.1:80", "198.51.100.2", "203.0.113.4", "198.51.100.2"},
		{"new-peer", true, "192.0.2.9:80", "198.51.100.2", "", "198.51.100.2"},
		{"ipv6", true, "[2001:db8::1]:80", "2001:db8::2", "", "2001:db8::2"},
		{"real-ip", true, "192.0.2.1:80", "", "203.0.113.4", "203.0.113.4"},
		{"no-headers", true, "192.0.2.1:80", "", "", "192.0.2.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := gin.New()
			if err := configureServerProxies(engine, config.ServerConfig{TrustAllProxies: tc.all}); err != nil {
				t.Fatal(err)
			}
			c := gin.CreateTestContextOnly(httptest.NewRecorder(), engine)
			c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
			c.Request.RemoteAddr = tc.peer
			c.Request.Header.Set("X-Forwarded-For", tc.forwarded)
			c.Request.Header.Set("X-Real-IP", tc.realIP)
			if got := c.ClientIP(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestConfigureTrustedProxiesRejectsSpoofedForwardedIPFromUntrustedPeer(t *testing.T) {
	engine := gin.New()
	if err := configureTrustedProxies(engine, nil); err != nil {
		t.Fatal(err)
	}
	engine.GET("/ip", func(c *gin.Context) { c.String(http.StatusOK, c.ClientIP()) })

	req := httptest.NewRequest(http.MethodGet, "/ip", nil)
	req.RemoteAddr = "203.0.113.9:1234"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	resp := httptest.NewRecorder()
	engine.ServeHTTP(resp, req)
	if resp.Body.String() != "203.0.113.9" {
		t.Fatalf("untrusted peer spoofed client IP: %q", resp.Body.String())
	}
}

func TestConfigureTrustedProxiesAcceptsForwardedIPFromConfiguredProxy(t *testing.T) {
	engine := gin.New()
	if err := configureTrustedProxies(engine, []string{"127.0.0.1/32"}); err != nil {
		t.Fatal(err)
	}
	engine.GET("/ip", func(c *gin.Context) { c.String(http.StatusOK, c.ClientIP()) })

	req := httptest.NewRequest(http.MethodGet, "/ip", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	resp := httptest.NewRecorder()
	engine.ServeHTTP(resp, req)
	if resp.Body.String() != "1.2.3.4" {
		t.Fatalf("trusted proxy client IP=%q, want 1.2.3.4", resp.Body.String())
	}
}

func TestConfigureTrustedProxiesRejectsInvalidCIDR(t *testing.T) {
	if err := configureTrustedProxies(gin.New(), []string{"not-a-cidr"}); err == nil {
		t.Fatal("expected invalid trusted proxy configuration to fail")
	}
}

func TestConfigureTrustedProxiesRejectsTrustAllNetworks(t *testing.T) {
	for _, network := range []string{"0.0.0.0/0", "::/0"} {
		t.Run(network, func(t *testing.T) {
			if err := configureTrustedProxies(gin.New(), []string{network}); err == nil {
				t.Fatalf("expected %s to be rejected", network)
			}
		})
	}
}
