package integrationtest

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userauthapp "github.com/dujiao-next/internal/modules/identity/userauth/application"
	phone "github.com/dujiao-next/internal/modules/identity/userauth/contract"

	"github.com/stretchr/testify/require"
)

type phoneStub struct{ number, scope, ip string }

func (s *phoneStub) Send(_ context.Context, number, ip, scope string) (phone.SMSChallenge, error) {
	s.number, s.ip, s.scope = number, ip, scope
	return phone.SMSChallenge{Handle: strings.Repeat("a", 48), ExpiresIn: 300}, nil
}
func (s *phoneStub) Verify(_ context.Context, p phone.PhoneProof, scope string) error {
	if p.Phone != s.number || p.Code != "012345" || scope != s.scope {
		return phone.ErrSMSInvalid
	}
	s.scope = ""
	return nil
}

func TestSMSRegistrationAndLogin(t *testing.T) {
	svc, _, db := newRegistrationDomainPolicyAuthService(t)
	sms := new(phoneStub)
	svc.RequirePhone(sms)
	ctx := t.Context()
	const email = "buyer@example.com"
	register := func(account string, proof phone.PhoneProof) (*userdomain.User, error) {
		user, _, _, err := svc.RegisterWithPhone(ctx, account, "Secret123", "", "", true, false, proof)
		return user, err
	}
	_, err := register(email, phone.PhoneProof{})
	require.ErrorIs(t, err, phone.ErrPhoneRequired)
	issue := func(purpose, subject string) phone.PhoneProof {
		result, err := svc.SendSMS(ctx, phone.SMSSend{Phone: "+8613800000000", Purpose: purpose, Email: subject}, "192.0.2.5")
		require.NoError(t, err)
		require.Equal(t, "192.0.2.5", sms.ip)
		return phone.PhoneProof{Phone: "13800000000", Handle: result.Handle, Code: "012345"}
	}
	proof := issue("register", email)
	_, err = register("other@example.com", proof)
	require.ErrorIs(t, err, phone.ErrSMSInvalid)
	_, err = svc.LoginSMS(ctx, proof, false)
	require.ErrorIs(t, err, phone.ErrSMSInvalid)
	user, err := register(email, proof)
	require.NoError(t, err)
	require.Equal(t, proof.Phone, *user.Phone)
	public, err := json.Marshal(user)
	require.NoError(t, err)
	require.NotContains(t, string(public), proof.Phone)
	_, err = register("other@example.com", issue("register", "other@example.com"))
	require.ErrorIs(t, err, phone.ErrPhoneUsed)
	proof = issue("login", "")
	login, err := svc.LoginSMS(ctx, proof, true)
	require.NoError(t, err)
	require.NotEmpty(t, login.Token)
	require.Equal(t, user.ID, login.User.ID)
	_, err = svc.LoginSMS(ctx, proof, false)
	require.ErrorIs(t, err, phone.ErrSMSInvalid)
	require.NoError(t, db.Model(user).Update("totp_enabled_at", time.Now()).Error)
	login, err = svc.LoginSMS(ctx, issue("login", ""), false)
	require.NoError(t, err)
	require.True(t, login.RequiresTOTP)
	require.NotEmpty(t, login.ChallengeToken)
	require.Empty(t, login.Token)
	require.NoError(t, db.Model(user).Update("status", constants.UserStatusDisabled).Error)
	_, err = svc.LoginSMS(ctx, issue("login", ""), false)
	require.ErrorIs(t, err, userauthapp.ErrUserDisabled)
}

func TestPhoneRequiredForExternalAccounts(t *testing.T) {
	svc, _, db := setupTelegramOAuthTestService(t)
	svc.RequirePhone(new(phoneStub))
	ctx := t.Context()
	google := verifiedGoogleIdentity("buyer@gmail.com", "google-phone-1", true)
	g, err := svc.LoginVerifiedGoogle(google)
	require.NoError(t, err)
	require.True(t, g.InviteRequired)
	require.Empty(t, g.Token)
	tg, err := svc.LoginVerifiedTelegram(tgIdentity("70003"))
	require.NoError(t, err)
	require.True(t, tg.InviteRequired)
	_, _, _, err = svc.ProvisionTelegramChannelIdentity(userauthapp.TelegramChannelIdentityInput{ChannelUserID: "70004"})
	require.ErrorIs(t, err, phone.ErrPhoneRequired)
	var count int64
	require.NoError(t, db.Model(&userdomain.User{}).Count(&count).Error)
	require.Zero(t, count)
	for number, ticket := range map[string]string{"13800000001": g.InviteTicket, "13800000002": tg.InviteTicket} {
		c, err := svc.SendSMS(ctx, phone.SMSSend{Phone: number, Purpose: "external", InviteTicket: ticket}, "192.0.2.5")
		require.NoError(t, err)
		result, err := svc.CompleteRegistrationWithPhone(ctx, ticket, "", phone.PhoneProof{Phone: number, Handle: c.Handle, Code: "012345"})
		require.NoError(t, err)
		require.NotEmpty(t, result.Token)
		require.Equal(t, number, *result.User.Phone)
	}
	again, err := svc.LoginVerifiedGoogle(google)
	require.NoError(t, err)
	require.NotEmpty(t, again.Token)
}

func TestFirstPhoneBindingForExistingUsers(t *testing.T) {
	svc, _, db := newRegistrationDomainPolicyAuthService(t)
	ctx := t.Context()
	a, _, _, err := svc.Register("first@example.com", "Secret123", "", "", true, false)
	require.NoError(t, err)
	b, _, _, err := svc.Register("second@example.com", "Secret123", "", "", true, false)
	require.NoError(t, err)
	sms := new(phoneStub)
	svc.RequirePhone(sms)
	const number = "13800000000"
	const ip = "192.0.2.5"
	proof := phone.PhoneProof{Phone: number, Code: "012345", Handle: strings.Repeat("a", 48)}
	_, err = svc.SendSMS(ctx, phone.SMSSend{Phone: number, Purpose: "bind"}, ip)
	require.ErrorIs(t, err, userauthapp.ErrInvalidVerifyPurpose)
	_, err = svc.SendSMS(ctx, phone.SMSSend{Phone: number, Purpose: "login"}, ip)
	require.NoError(t, err)
	require.ErrorIs(t, svc.BindPhone(ctx, a.ID, proof), phone.ErrSMSInvalid)
	_, err = svc.LoginSMS(ctx, proof, false)
	require.ErrorIs(t, err, userauthapp.ErrInvalidCredentials)
	var count int64
	require.NoError(t, db.Model(&userdomain.User{}).Count(&count).Error)
	require.EqualValues(t, 2, count)

	_, err = svc.SendBindingSMS(ctx, a.ID, number, ip)
	require.NoError(t, err)
	require.ErrorIs(t, svc.BindPhone(ctx, b.ID, proof), phone.ErrSMSInvalid)
	_, err = svc.LoginSMS(ctx, proof, false)
	require.ErrorIs(t, err, phone.ErrSMSInvalid)
	firstTicket := *sms
	_, err = svc.SendBindingSMS(ctx, a.ID, "13900000000", ip)
	require.NoError(t, err)
	secondTicket := *sms
	*sms = firstTicket
	require.NoError(t, svc.BindPhone(ctx, a.ID, proof))
	require.ErrorIs(t, svc.BindPhone(ctx, a.ID, proof), phone.ErrSMSInvalid)
	*sms = secondTicket
	otherProof := proof
	otherProof.Phone = "13900000000"
	require.ErrorIs(t, svc.BindPhone(ctx, a.ID, otherProof), phone.ErrAlreadyBound)
	_, err = svc.SendBindingSMS(ctx, a.ID, otherProof.Phone, ip)
	require.ErrorIs(t, err, phone.ErrAlreadyBound)
	_, err = svc.SendBindingSMS(ctx, b.ID, number, ip)
	require.NoError(t, err)
	require.ErrorIs(t, svc.BindPhone(ctx, b.ID, proof), phone.ErrPhoneUsed)
	_, err = svc.SendSMS(ctx, phone.SMSSend{Phone: number, Purpose: "login"}, ip)
	require.NoError(t, err)
	login, err := svc.LoginSMS(ctx, proof, false)
	require.NoError(t, err)
	require.Equal(t, a.ID, login.User.ID)
	require.Equal(t, number, *login.User.Phone)
}
