package application

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/dujiao-next/internal/config"
	socialcontract "github.com/dujiao-next/internal/modules/identity/socialauth/contract"
)

func (s *SocialOAuthService) exchangeQQ(ctx context.Context, cfg config.SocialOAuthConfig, code string) (string, error) {
	token, err := s.providerGet(ctx, "https://graph.qq.com/oauth2.0/token", url.Values{
		"grant_type": {"authorization_code"}, "client_id": {cfg.ClientID},
		"client_secret": {cfg.ClientSecret}, "code": {code}, "redirect_uri": {cfg.RedirectURI},
		"fmt": {"json"},
	})
	if err != nil {
		return "", err
	}
	var payload struct {
		AccessToken string `json:"access_token"`
		Error       int    `json:"error"`
	}
	if !decodeQQResponse(token, &payload) {
		values, err := url.ParseQuery(string(token))
		if err != nil || values.Has("error") {
			return "", socialcontract.ErrProvider
		}
		payload.AccessToken = values.Get("access_token")
	}
	if payload.Error != 0 || payload.AccessToken == "" {
		return "", socialcontract.ErrProvider
	}

	raw, err := s.providerGet(ctx, "https://graph.qq.com/oauth2.0/me", url.Values{
		"access_token": {payload.AccessToken}, "fmt": {"json"},
	})
	if err != nil {
		return "", err
	}
	var identity struct {
		ClientID string `json:"client_id"`
		OpenID   string `json:"openid"`
		Error    int    `json:"error"`
	}
	if !decodeQQResponse(raw, &identity) || identity.Error != 0 || identity.ClientID != cfg.ClientID {
		return "", socialcontract.ErrProvider
	}
	return identity.OpenID, nil
}

func decodeQQResponse(raw []byte, target any) bool {
	value := strings.TrimSpace(string(raw))
	if wrapper, ok := strings.CutPrefix(value, "callback"); ok {
		wrapper = strings.TrimSuffix(strings.TrimSpace(wrapper), ";")
		jsonp, starts := strings.CutPrefix(strings.TrimSpace(wrapper), "(")
		value, ok = strings.CutSuffix(strings.TrimSpace(jsonp), ")")
		if !starts || !ok {
			return false
		}
	}
	return json.Unmarshal([]byte(value), target) == nil
}

func (s *SocialOAuthService) exchangeWeChat(ctx context.Context, cfg config.SocialOAuthConfig, code string) (string, error) {
	raw, err := s.providerGet(ctx, "https://api.weixin.qq.com/sns/oauth2/access_token", url.Values{
		"appid": {cfg.ClientID}, "secret": {cfg.ClientSecret},
		"code": {code}, "grant_type": {"authorization_code"},
	})
	if err != nil {
		return "", err
	}
	var identity struct {
		OpenID      string `json:"openid"`
		AccessToken string `json:"access_token"`
		Error       int    `json:"errcode"`
	}
	if json.Unmarshal(raw, &identity) != nil || identity.Error != 0 || identity.AccessToken == "" {
		return "", socialcontract.ErrProvider
	}
	return identity.OpenID, nil
}

func (s *SocialOAuthService) providerGet(ctx context.Context, endpoint string, query url.Values) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+query.Encode(), nil)
	if err != nil {
		return nil, socialcontract.ErrProvider
	}
	response, err := s.client.Do(request)
	if err != nil {
		// HTTP errors may include the URL containing an app secret or token.
		return nil, socialcontract.ErrProvider
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, socialcontract.ErrProvider
	}
	const responseLimit = 64 * 1024
	body, err := io.ReadAll(io.LimitReader(response.Body, responseLimit+1))
	if err != nil || len(body) > responseLimit {
		return nil, socialcontract.ErrProvider
	}
	return body, nil
}
