package publicconfighttp

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/dujiao-next/internal/constants"
	reseller "github.com/dujiao-next/internal/modules/reseller/contract"
	"github.com/gin-gonic/gin"
)

type adsTxtSettingsStub struct {
	Settings
	config map[string]interface{}
}

func (s adsTxtSettingsStub) GetConfig(_ map[string]interface{}) (map[string]interface{}, error) {
	return s.config, nil
}

func TestAdsTxtRoutes(t *testing.T) {
	resellerID := uint(1)
	for _, tc := range []struct {
		name        string
		publisherID string
		resellerID  *uint
		wantStatus  int
	}{
		{name: "publisher set before ads are enabled", publisherID: "ca-pub-1234567890123456", wantStatus: http.StatusOK},
		{name: "missing publisher", wantStatus: http.StatusNotFound},
		{name: "invalid publisher", publisherID: "ca-pub-123\ninvalid", wantStatus: http.StatusNotFound},
		{name: "reseller", publisherID: "ca-pub-1234567890123456", resellerID: &resellerID, wantStatus: http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			handler := &Handler{settings: adsTxtSettingsStub{config: map[string]interface{}{
				constants.SettingFieldBlogAdSense: map[string]interface{}{"publisher_id": tc.publisherID},
			}}}
			RegisterAdsTxtRoutes(router, handler)
			req := httptest.NewRequest(http.MethodGet, "/ads.txt", nil)
			req = req.WithContext(reseller.WithTenantContext(req.Context(), reseller.TenantContext{ResellerID: tc.resellerID}))
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", res.Code, tc.wantStatus)
			}
			if tc.wantStatus != http.StatusOK {
				return
			}
			if res.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
				t.Fatalf("unexpected content type: %v", res.Header())
			}
			if res.Body.String() != "google.com, pub-1234567890123456, DIRECT, f08c47fec0942fa0\n" {
				t.Fatalf("unexpected seller record: %q", res.Body.String())
			}
			res = httptest.NewRecorder()
			router.ServeHTTP(res, httptest.NewRequest(http.MethodHead, "/ads.txt", nil))
			if res.Code != http.StatusOK {
				t.Fatalf("HEAD status = %d", res.Code)
			}
		})
	}
}

type googleAuthPublicStub map[string]interface{}

func (s googleAuthPublicStub) PublicConfig() map[string]interface{} {
	return map[string]interface{}(s)
}

func TestResolveGoogleAuthPublicConfig(t *testing.T) {
	tests := []struct {
		name     string
		source   GoogleAuthPublic
		fallback GoogleAuthFallback
		want     map[string]interface{}
	}{
		{
			name:     "fallback enabled",
			fallback: GoogleAuthFallback{Enabled: true, ClientID: " fallback-client "},
			want:     map[string]interface{}{"enabled": true, "client_id": "fallback-client"},
		},
		{
			name:     "service overrides fallback",
			source:   googleAuthPublicStub{"enabled": true, "client_id": " runtime-client ", "unexpected": "private"},
			fallback: GoogleAuthFallback{Enabled: false, ClientID: "fallback-client"},
			want:     map[string]interface{}{"enabled": true, "client_id": "runtime-client"},
		},
		{
			name:     "missing client id fails closed",
			source:   googleAuthPublicStub{"enabled": true, "client_id": ""},
			fallback: GoogleAuthFallback{Enabled: true, ClientID: "fallback-client"},
			want:     map[string]interface{}{"enabled": false, "client_id": ""},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := resolveGoogleAuthPublicConfig(test.source, test.fallback); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("public config = %#v, want %#v", got, test.want)
			}
		})
	}
}
