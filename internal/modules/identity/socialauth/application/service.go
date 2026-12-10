package application

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	socialcontract "github.com/dujiao-next/internal/modules/identity/socialauth/contract"
	"github.com/dujiao-next/internal/shared/oauthstate"
)

const socialOAuthTTL = 10 * time.Minute

type SocialOAuthService struct {
	config config.SocialAuthConfig
	store  socialcontract.Store
	client *http.Client
}

func NewSocialOAuthService(cfg config.SocialAuthConfig, store socialcontract.Store) *SocialOAuthService {
	return &SocialOAuthService{
		config: cfg,
		store:  store,
		client: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}
}

func (s *SocialOAuthService) provider(provider string) (config.SocialOAuthConfig, *url.URL, bool) {
	var cfg config.SocialOAuthConfig
	if s == nil || s.store == nil {
		return cfg, nil, false
	}
	switch provider {
	case constants.UserOAuthProviderQQ:
		cfg = s.config.QQ
	case constants.UserOAuthProviderWeChat:
		cfg = s.config.WeChat
	default:
		return cfg, nil, false
	}

	cfg.ClientID = strings.TrimSpace(cfg.ClientID)
	cfg.ClientSecret = strings.TrimSpace(cfg.ClientSecret)
	cfg.RedirectURI = strings.TrimSpace(cfg.RedirectURI)
	redirect, err := url.Parse(cfg.RedirectURI)
	if !cfg.Enabled || cfg.ClientID == "" || len(cfg.ClientID) > 64 || strings.Contains(cfg.ClientID, ":") ||
		cfg.ClientSecret == "" || err != nil || redirect.Scheme != "https" || redirect.Hostname() == "" ||
		redirect.User != nil || redirect.ForceQuery || redirect.RawQuery != "" || redirect.Fragment != "" ||
		redirect.EscapedPath() != "/auth/social/"+provider+"/callback" {
		return cfg, nil, false
	}
	return cfg, redirect, true
}

func socialOrigin(redirect *url.URL) string {
	host := strings.ToLower(redirect.Host)
	if redirect.Port() == "443" {
		host = strings.TrimSuffix(host, ":443")
	}
	return redirect.Scheme + "://" + host
}

// Providers exposes only the storefront origins where each login is available.
func (s *SocialOAuthService) Providers() map[string]string {
	providers := make(map[string]string)
	for _, provider := range []string{constants.UserOAuthProviderQQ, constants.UserOAuthProviderWeChat} {
		if _, redirect, ok := s.provider(provider); ok {
			providers[provider] = socialOrigin(redirect)
		}
	}
	return providers
}

func socialIntentKey(state, verifier, provider string, userID uint) string {
	// A leaked public state cannot consume the intent without the browser's verifier.
	sum := sha256.Sum256([]byte(state + ":" + verifier + ":" + provider + ":" + strconv.FormatUint(uint64(userID), 10)))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *SocialOAuthService) Start(ctx context.Context, provider, origin, verifier string, userID uint) (string, error) {
	cfg, redirect, ok := s.provider(provider)
	if !ok || socialOrigin(redirect) != origin {
		return "", socialcontract.ErrDisabled
	}
	if !oauthstate.Valid(verifier) {
		return "", socialcontract.ErrInvalid
	}

	state, err := oauthstate.New()
	if err != nil {
		return "", err
	}
	intent := socialcontract.Intent{Provider: provider, ClientID: cfg.ClientID, Redirect: cfg.RedirectURI, UserID: userID}
	if err := s.store.Put(ctx, socialIntentKey(state, verifier, provider, userID), intent, socialOAuthTTL); err != nil {
		return "", err
	}

	query := url.Values{"response_type": {"code"}, "state": {state}, "redirect_uri": {cfg.RedirectURI}}
	if provider == constants.UserOAuthProviderQQ {
		query.Set("client_id", cfg.ClientID)
		return "https://graph.qq.com/oauth2.0/authorize?" + query.Encode(), nil
	}
	query.Set("appid", cfg.ClientID)
	query.Set("scope", "snsapi_login")
	return "https://open.weixin.qq.com/connect/qrconnect?" + query.Encode() + "#wechat_redirect", nil
}

func (s *SocialOAuthService) Verify(ctx context.Context, provider, origin, code, state, verifier string, userID uint) (string, error) {
	cfg, redirect, ok := s.provider(provider)
	if !ok || socialOrigin(redirect) != origin {
		return "", socialcontract.ErrDisabled
	}
	if !oauthstate.Valid(state) || !oauthstate.Valid(verifier) ||
		code == "" || len(code) > 512 || strings.TrimSpace(code) != code {
		return "", socialcontract.ErrInvalid
	}
	intent, err := s.store.Take(ctx, socialIntentKey(state, verifier, provider, userID))
	if err != nil {
		return "", err
	}
	if intent == nil || intent.Provider != provider || intent.ClientID != cfg.ClientID ||
		intent.Redirect != cfg.RedirectURI || intent.UserID != userID {
		return "", socialcontract.ErrInvalid
	}

	var openID string
	switch provider {
	case constants.UserOAuthProviderQQ:
		openID, err = s.exchangeQQ(ctx, cfg, code)
	case constants.UserOAuthProviderWeChat:
		openID, err = s.exchangeWeChat(ctx, cfg, code)
	}
	if err != nil {
		return "", err
	}
	if openID == "" || strings.TrimSpace(openID) != openID || len(cfg.ClientID)+1+len(openID) > 255 {
		return "", socialcontract.ErrProvider
	}
	// OpenIDs are app-specific. Changing App ID must not remap an old binding.
	return cfg.ClientID + ":" + openID, nil
}

func (s *SocialOAuthService) IdentityEnabled(provider, subject string) bool {
	cfg, _, ok := s.provider(provider)
	clientID, openID, found := strings.Cut(subject, ":")
	return ok && found && openID != "" && clientID == cfg.ClientID
}
