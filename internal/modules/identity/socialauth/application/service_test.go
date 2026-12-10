package application

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/config"
	socialcontract "github.com/dujiao-next/internal/modules/identity/socialauth/contract"
	"github.com/dujiao-next/internal/shared/oauthstate"
)

type testSocialStore map[string]socialcontract.Intent

func (s testSocialStore) Put(_ context.Context, key string, intent socialcontract.Intent, _ time.Duration) error {
	s[key] = intent
	return nil
}

func (s testSocialStore) Take(_ context.Context, key string) (*socialcontract.Intent, error) {
	intent, ok := s[key]
	if !ok {
		return nil, nil
	}
	delete(s, key)
	return &intent, nil
}

type socialRoundTripper func(*http.Request) (*http.Response, error)

func (f socialRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func socialTestResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}
}

func TestSocialOAuthRoundTrip(t *testing.T) {
	const origin = "https://shop.example.com"
	for _, tc := range []struct {
		provider string
		appID    string
		authHost string
	}{
		{provider: "qq", appID: "1234", authHost: "graph.qq.com"},
		{provider: "wechat", appID: "wx1234", authHost: "open.weixin.qq.com"},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			redirect := origin + "/auth/social/" + tc.provider + "/callback"
			cfg := config.SocialOAuthConfig{Enabled: true, ClientID: tc.appID, ClientSecret: "test-secret", RedirectURI: redirect}
			s := NewSocialOAuthService(config.SocialAuthConfig{QQ: cfg, WeChat: cfg}, testSocialStore{})
			var providerCalls int
			s.client.Transport = socialRoundTripper(func(req *http.Request) (*http.Response, error) {
				providerCalls++
				q := req.URL.Query()
				switch req.URL.Host + req.URL.Path {
				case "graph.qq.com/oauth2.0/token":
					if q.Get("redirect_uri") != redirect || q.Get("client_id") != tc.appID || q.Get("client_secret") != cfg.ClientSecret || q.Get("code") != "code" {
						t.Fatal("QQ token request did not use the configured application and callback")
					}
					return socialTestResponse("access_token=provider-token&expires_in=3600"), nil
				case "graph.qq.com/oauth2.0/me":
					if q.Get("access_token") != "provider-token" {
						t.Fatal("QQ OpenID request did not use the issued token")
					}
					return socialTestResponse(`callback ( {"client_id":"1234","openid":"provider-user"} );`), nil
				case "api.weixin.qq.com/sns/oauth2/access_token":
					if q.Get("appid") != tc.appID || q.Get("secret") != cfg.ClientSecret || q.Get("code") != "code" {
						t.Fatal("WeChat token request did not use the configured application")
					}
					return socialTestResponse(`{"access_token":"provider-token","openid":"provider-user"}`), nil
				default:
					t.Fatalf("unexpected provider host/path: %s%s", req.URL.Host, req.URL.Path)
					return nil, nil
				}
			})

			ctx := context.Background()
			verifier, err := oauthstate.New()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Start(ctx, tc.provider, "https://elsewhere.example.com", verifier, 42); !errors.Is(err, socialcontract.ErrDisabled) {
				t.Fatalf("foreign origin start error = %v", err)
			}
			raw, err := s.Start(ctx, tc.provider, origin, verifier, 42)
			if err != nil {
				t.Fatal(err)
			}
			target, err := url.Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			query := target.Query()
			state := query.Get("state")
			if target.Host != tc.authHost || query.Get("redirect_uri") != redirect || len(state) != 43 {
				t.Fatalf("unexpected authorization URL: %s", raw)
			}
			if tc.provider == "wechat" && (target.Fragment != "wechat_redirect" || query.Get("scope") != "snsapi_login") {
				t.Fatalf("incorrect WeChat website login URL: %s", raw)
			}
			wrongVerifier, err := oauthstate.New()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Verify(ctx, tc.provider, origin, "code", state, wrongVerifier, 42); !errors.Is(err, socialcontract.ErrInvalid) {
				t.Fatalf("authorization with wrong browser error = %v", err)
			}
			if _, err := s.Verify(ctx, tc.provider, origin, "code", state, verifier, 0); !errors.Is(err, socialcontract.ErrInvalid) {
				t.Fatalf("binding callback used as a login error = %v", err)
			}
			if providerCalls != 0 {
				t.Fatal("provider contacted for an invalid callback")
			}
			subject, err := s.Verify(ctx, tc.provider, origin, "code", state, verifier, 42)
			if err != nil || subject != tc.appID+":provider-user" {
				t.Fatalf("subject = %q, err = %v", subject, err)
			}
			callsAfterSuccess := providerCalls
			if _, err := s.Verify(ctx, tc.provider, origin, "code", state, verifier, 42); !errors.Is(err, socialcontract.ErrInvalid) {
				t.Fatalf("replayed authorization error = %v", err)
			}
			if providerCalls != callsAfterSuccess {
				t.Fatal("replayed callback contacted the provider")
			}
		})
	}
}

func TestQQRejectsOpenIDIssuedForDifferentApp(t *testing.T) {
	oauth := NewSocialOAuthService(config.SocialAuthConfig{}, testSocialStore{})
	oauth.client.Transport = socialRoundTripper(func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, "/token") {
			return socialTestResponse(`{"access_token":"token"}`), nil
		}
		return socialTestResponse(`{"client_id":"other-app","openid":"same-openid"}`), nil
	})
	_, err := oauth.exchangeQQ(context.Background(), config.SocialOAuthConfig{ClientID: "expected-app"}, "code")
	if !errors.Is(err, socialcontract.ErrProvider) {
		t.Fatalf("different App ID error = %v", err)
	}
}
