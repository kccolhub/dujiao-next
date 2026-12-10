package integrationtest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	socialcontract "github.com/dujiao-next/internal/modules/identity/socialauth/contract"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userauthapp "github.com/dujiao-next/internal/modules/identity/userauth/application"
	"github.com/dujiao-next/internal/shared/loginemail"
)

type verifiedSocialTestProvider struct{}

func (verifiedSocialTestProvider) Providers() map[string]string {
	return map[string]string{"qq": "https://shop.example.com", "wechat": "https://shop.example.com"}
}

func (verifiedSocialTestProvider) Start(context.Context, string, string, string, uint) (string, error) {
	return "", socialcontract.ErrDisabled
}

func (verifiedSocialTestProvider) Verify(_ context.Context, provider, _, code, _, _ string, _ uint) (string, error) {
	return provider + "-app:" + code, nil
}

func (verifiedSocialTestProvider) IdentityEnabled(provider, subject string) bool {
	return strings.HasPrefix(subject, provider+"-app:")
}

func TestSocialOAuthAccountBindingAndRecovery(t *testing.T) {
	svc, _, db := newRegistrationDomainPolicyAuthService(t)
	svc.SetSocialOAuthService(verifiedSocialTestProvider{})
	ctx := context.Background()

	qq := userauthapp.SocialOAuthCallback{Provider: "qq", Code: "qq-subscriber"}
	first, err := svc.LoginWithSocialOAuth(ctx, qq)
	if err != nil || first.Token == "" || !loginemail.IsPlaceholder(first.User.Email) || first.User.EmailVerifiedAt != nil {
		t.Fatalf("expected a session with a reserved email, got err=%v", err)
	}
	firstID := first.User.ID
	repeated, err := svc.LoginWithSocialOAuth(ctx, qq)
	if err != nil || repeated.User.ID != firstID {
		t.Fatalf("expected subsequent sign-in to use the same account, got err=%v", err)
	}
	if err := svc.UnbindSocialOAuth(firstID, "qq"); !errors.Is(err, userauthapp.ErrSocialOAuthUnbindLocked) {
		t.Fatalf("unlinking the only login method returned %v", err)
	}
	if mode, err := svc.ResolveEmailChangeMode(first.User); err != nil || mode != userauthapp.EmailChangeModeBindOnly {
		t.Fatalf("expected the account to support adding an email, got %q, %v", mode, err)
	}

	second := &userdomain.User{Email: "another@example.com", Status: constants.UserStatusActive}
	if err := db.Create(second).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.BindSocialOAuth(ctx, second.ID, qq); !errors.Is(err, userauthapp.ErrUserOAuthIdentityExists) {
		t.Fatalf("binding another user's QQ identity returned %v", err)
	}

	wechat := userauthapp.SocialOAuthCallback{Provider: "wechat", Code: "wechat-subscriber"}
	if err := svc.BindSocialOAuth(ctx, firstID, wechat); err != nil {
		t.Fatal(err)
	}
	if err := svc.UnbindSocialOAuth(firstID, "qq"); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&userdomain.User{}).Where("id = ?", firstID).Update("totp_enabled_at", time.Now()).Error; err != nil {
		t.Fatal(err)
	}
	challenge, err := svc.LoginWithSocialOAuth(ctx, wechat)
	if err != nil || challenge.User.ID != firstID || !challenge.RequiresTOTP || challenge.Token != "" || challenge.ChallengeToken == "" {
		t.Fatalf("WeChat login did not preserve the account's 2FA requirement, err=%v", err)
	}
	claims, err := svc.ParseUserChallengeToken(challenge.ChallengeToken)
	if err != nil || claims.LoginSource != "wechat" {
		t.Fatalf("unexpected login source in 2FA challenge, err=%v", err)
	}
}

func TestSocialOAuthSignupRespectsEmailAndInvitePolicies(t *testing.T) {
	svc, settings, db := newRegistrationDomainPolicyAuthService(t)
	svc.SetSocialOAuthService(verifiedSocialTestProvider{})
	ctx := context.Background()
	callback := userauthapp.SocialOAuthCallback{Provider: "qq", Code: "new-subscriber"}

	if _, err := settings.Update(constants.SettingKeyRegistrationConfig, map[string]interface{}{
		constants.SettingFieldEmailDomainAllowlistEnabled: true,
		constants.SettingFieldAllowedEmailDomains:         []interface{}{"example.com"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.LoginWithSocialOAuth(ctx, callback); !errors.Is(err, userauthapp.ErrSocialOAuthEmail) {
		t.Fatalf("new user bypassed email allowlist, err=%v", err)
	}
	if _, err := settings.Update(constants.SettingKeyRegistrationConfig, map[string]interface{}{
		constants.SettingFieldRegistrationInviteOnly: true,
	}); err != nil {
		t.Fatal(err)
	}
	pending, err := svc.LoginWithSocialOAuth(ctx, callback)
	if err != nil || !pending.InviteRequired || pending.InviteTicket == "" || pending.Token != "" {
		t.Fatalf("invite-only registration did not require an invite, err=%v", err)
	}
	var users int64
	if err := db.Model(&userdomain.User{}).Count(&users).Error; err != nil || users != 0 {
		t.Fatalf("expected no users before invite verification, got %d with err=%v", users, err)
	}
}
