package userauthhttp

import (
	"context"
	"errors"
	"net/http"
	"time"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"

	"github.com/dujiao-next/internal/constants"
	captcha "github.com/dujiao-next/internal/modules/captcha/contract"
	captchahttp "github.com/dujiao-next/internal/modules/captcha/transport/http"
	userpresenter "github.com/dujiao-next/internal/modules/identity/userauth/transport/presenter"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"

	"github.com/gin-gonic/gin"
)

var (
	ErrAgreementRequired  = errors.New("agreement required")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrEmailNotVerified   = errors.New("email not verified")
)

// UserLoginSettings 是注册端点所需的设置端口。
type UserLoginSettings interface {
	GetRegistrationEnabled(defaultValue bool) (bool, error)
	GetEmailVerificationEnabled(defaultValue bool) (bool, error)
}

// UserLoginAuth 是注册/登录端点所需的认证端口。
type UserLoginAuth interface {
	Register(ctx context.Context, email, password, code, inviteCode string, agreementAccepted, emailVerificationEnabled bool) (*userdomain.User, string, time.Time, error)
	LoginStep1(ctx context.Context, email, password string, rememberMe bool) (*AuthLoginResult, error)
}

// UserLoginHandler 处理公开的注册与登录 HTTP 请求。
type UserLoginHandler struct {
	settings UserLoginSettings
	auth     UserLoginAuth
	captcha  CaptchaVerifier
	recorder LoginRecorder
}

func NewUserLoginHandler(settings UserLoginSettings, auth UserLoginAuth, captcha CaptchaVerifier, recorder LoginRecorder) *UserLoginHandler {
	if settings == nil {
		panic("user login handler: settings is nil")
	}
	if auth == nil {
		panic("user login handler: auth is nil")
	}
	return &UserLoginHandler{settings: settings, auth: auth, captcha: captcha, recorder: recorder}
}

// UserRegisterRequest 注册请求。
type UserRegisterRequest struct {
	Email             string `json:"email" binding:"required"`
	Password          string `json:"password" binding:"required"`
	Code              string `json:"code"`
	InviteCode        string `json:"invite_code"`
	AgreementAccepted bool   `json:"agreement_accepted"`
}

// UserLoginRequest 登录请求。
type UserLoginRequest struct {
	Email          string                            `json:"email" binding:"required"`
	Password       string                            `json:"password" binding:"required"`
	RememberMe     bool                              `json:"remember_me"`
	CaptchaPayload captchahttp.CaptchaPayloadRequest `json:"captcha_payload"`
}

func (h *UserLoginHandler) recordLogin(c *gin.Context, email string, userID uint, status, failReason, source string) {
	if h != nil {
		recordLoginEvent(h.recorder, c, email, userID, status, failReason, source)
	}
}

// UserRegister 用户注册。
func (h *UserLoginHandler) UserRegister(c *gin.Context) {
	var req UserRegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}

	registrationEnabled, err := h.settings.GetRegistrationEnabled(true)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.register_failed", err)
		return
	}
	if !registrationEnabled {
		ginutil.RespondError(c, response.CodeForbidden, "error.registration_disabled", nil)
		return
	}

	emailVerificationEnabled, err := h.settings.GetEmailVerificationEnabled(true)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.register_failed", err)
		return
	}

	user, token, expiresAt, err := h.auth.Register(c.Request.Context(), req.Email, req.Password, req.Code, req.InviteCode, req.AgreementAccepted, emailVerificationEnabled)
	if err != nil {
		if respondInviteCodeError(c, err) {
			return
		}
		switch {
		case errors.Is(err, ErrInvalidEmail):
			ginutil.RespondError(c, response.CodeBadRequest, "error.email_invalid", nil)
		case errors.Is(err, ErrEmailExists):
			ginutil.RespondError(c, response.CodeBadRequest, "error.email_exists", nil)
		case errors.Is(err, ErrEmailDomainNotAllowed):
			ginutil.RespondError(c, response.CodeBadRequest, "error.email_domain_not_allowed", nil)
		case errors.Is(err, ErrVerifyCodeInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.verify_code_invalid", nil)
		case errors.Is(err, ErrVerifyCodeExpired):
			ginutil.RespondError(c, response.CodeBadRequest, "error.verify_code_expired", nil)
		case errors.Is(err, ErrVerifyCodeAttemptsExceeded):
			ginutil.RespondError(c, response.CodeBadRequest, "error.verify_code_attempts_exceeded", nil)
		case errors.Is(err, ErrAgreementRequired):
			ginutil.RespondError(c, response.CodeBadRequest, "error.agreement_required", nil)
		case errors.Is(err, ErrWeakPassword):
			respondWeakPassword(c, err)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.register_failed", err)
		}
		return
	}

	response.Success(c, gin.H{
		"user":       userpresenter.NewUserAuthBriefResp(user),
		"token":      token,
		"expires_at": expiresAt.Format("2006-01-02T15:04:05Z07:00"),
	})
}

// UserLogin 用户登录。
func (h *UserLoginHandler) UserLogin(c *gin.Context) {
	var req UserLoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.recordLogin(c, req.Email, 0, constants.LoginLogStatusFailed, constants.LoginLogFailReasonBadRequest, constants.LoginLogSourceWeb)
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}

	if h.captcha != nil {
		if captchaErr := h.captcha.Verify(constants.CaptchaSceneLogin, req.CaptchaPayload, c.ClientIP()); captchaErr != nil {
			switch {
			case errors.Is(captchaErr, captcha.ErrRequired):
				h.recordLogin(c, req.Email, 0, constants.LoginLogStatusFailed, constants.LoginLogFailReasonCaptchaRequired, constants.LoginLogSourceWeb)
				ginutil.RespondError(c, response.CodeBadRequest, "error.captcha_required", nil)
				return
			case errors.Is(captchaErr, captcha.ErrInvalid):
				h.recordLogin(c, req.Email, 0, constants.LoginLogStatusFailed, constants.LoginLogFailReasonCaptchaInvalid, constants.LoginLogSourceWeb)
				ginutil.RespondError(c, response.CodeBadRequest, "error.captcha_invalid", nil)
				return
			case errors.Is(captchaErr, captcha.ErrConfigInvalid):
				h.recordLogin(c, req.Email, 0, constants.LoginLogStatusFailed, constants.LoginLogFailReasonCaptchaConfigInvalid, constants.LoginLogSourceWeb)
				ginutil.RespondError(c, response.CodeInternal, "error.captcha_config_invalid", captchaErr)
				return
			default:
				h.recordLogin(c, req.Email, 0, constants.LoginLogStatusFailed, constants.LoginLogFailReasonCaptchaVerifyFailed, constants.LoginLogSourceWeb)
				ginutil.RespondError(c, response.CodeInternal, "error.captcha_verify_failed", captchaErr)
				return
			}
		}
	}

	res, err := h.auth.LoginStep1(c.Request.Context(), req.Email, req.Password, req.RememberMe)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidEmail):
			h.recordLogin(c, req.Email, 0, constants.LoginLogStatusFailed, constants.LoginLogFailReasonInvalidEmail, constants.LoginLogSourceWeb)
			ginutil.RespondError(c, response.CodeBadRequest, "error.email_invalid", nil)
		case errors.Is(err, ErrInvalidCredentials):
			h.recordLogin(c, req.Email, 0, constants.LoginLogStatusFailed, constants.LoginLogFailReasonInvalidCredentials, constants.LoginLogSourceWeb)
			ginutil.RespondError(c, response.CodeUnauthorized, "error.login_invalid", nil)
		case errors.Is(err, ErrEmailNotVerified):
			h.recordLogin(c, req.Email, 0, constants.LoginLogStatusFailed, constants.LoginLogFailReasonEmailNotVerified, constants.LoginLogSourceWeb)
			ginutil.RespondError(c, response.CodeUnauthorized, "error.email_not_verified", nil)
		case errors.Is(err, ErrUserDisabled):
			h.recordLogin(c, req.Email, 0, constants.LoginLogStatusFailed, constants.LoginLogFailReasonUserDisabled, constants.LoginLogSourceWeb)
			ginutil.RespondError(c, response.CodeUnauthorized, "error.user_disabled", nil)
		default:
			h.recordLogin(c, req.Email, 0, constants.LoginLogStatusFailed, constants.LoginLogFailReasonInternalError, constants.LoginLogSourceWeb)
			ginutil.RespondError(c, response.CodeInternal, "error.login_failed", err)
		}
		return
	}

	if res.RequiresTOTP {
		h.recordLogin(c, res.User.Email, res.User.ID, constants.LoginLogStatusSuccess, constants.LoginLogPasswordOK2FAPending, constants.LoginLogSourceWeb)
		response.Success(c, gin.H{
			"requires_totp":        true,
			"challenge_token":      res.ChallengeToken,
			"challenge_expires_at": res.ChallengeExpiresAt.Format("2006-01-02T15:04:05Z07:00"),
		})
		return
	}

	h.recordLogin(c, res.User.Email, res.User.ID, constants.LoginLogStatusSuccess, "", constants.LoginLogSourceWeb)
	response.Success(c, gin.H{
		"requires_totp": false,
		"user":          userpresenter.NewUserAuthBriefResp(res.User),
		"token":         res.Token,
		"expires_at":    res.ExpiresAt.Format("2006-01-02T15:04:05Z07:00"),
	})
}

var (
	ErrInviteCodeRequired  = errors.New("invite code required")
	ErrInviteCodeInvalid   = errors.New("invite code invalid")
	ErrInviteTicketInvalid = errors.New("invite ticket invalid")
)

// UserInviteService 是第三方登录补填邀请码端点所需的端口。
type UserInviteService interface {
	CompleteInviteRegistration(ctx context.Context, ticket, inviteCode string) (*AuthLoginResult, error)
}

// UserInviteHandler 处理第三方登录新用户补填邀请码。
type UserInviteHandler struct {
	service  UserInviteService
	recorder LoginRecorder
}

func NewUserInviteHandler(service UserInviteService, recorder LoginRecorder) *UserInviteHandler {
	if service == nil {
		panic("user invite handler: service is nil")
	}
	return &UserInviteHandler{service: service, recorder: recorder}
}

type completeInviteRegistrationRequest struct {
	Ticket     string `json:"invite_ticket" binding:"required"`
	InviteCode string `json:"invite_code" binding:"required"`
}

// respondInviteRequired 第三方身份已验证但需邀请码才能建号：返回票据，由前端弹窗补填后调用 /auth/invite/complete。
func respondInviteRequired(c *gin.Context, res *AuthLoginResult) bool {
	if res == nil || !res.InviteRequired {
		return false
	}
	response.Success(c, gin.H{
		"invite_required": true,
		"invite_ticket":   res.InviteTicket,
	})
	return true
}

// respondInviteCodeError 映射邀请码相关错误，未命中返回 false。
func respondInviteCodeError(c *gin.Context, err error) bool {
	switch {
	case errors.Is(err, ErrInviteCodeRequired):
		ginutil.RespondError(c, response.CodeBadRequest, "error.invite_code_required", nil)
	case errors.Is(err, ErrInviteCodeInvalid):
		ginutil.RespondError(c, response.CodeBadRequest, "error.invite_code_invalid", nil)
	case errors.Is(err, ErrInviteTicketInvalid):
		ginutil.RespondError(c, response.CodeBadRequest, "error.invite_ticket_invalid", nil)
	default:
		return false
	}
	return true
}

// CompleteInviteRegistration POST /auth/invite/complete
func (h *UserInviteHandler) CompleteInviteRegistration(c *gin.Context) {
	var req completeInviteRegistrationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	res, err := h.service.CompleteInviteRegistration(c.Request.Context(), req.Ticket, req.InviteCode)
	if err != nil {
		recordLoginEvent(h.recorder, c, "", 0, constants.LoginLogStatusFailed, constants.LoginLogFailReasonBadRequest, constants.LoginLogSourceWeb)
		if respondInviteCodeError(c, err) {
			return
		}
		switch {
		case errors.Is(err, ErrSocialOAuthDisabled), errors.Is(err, ErrSocialOAuthEmail):
			respondSocialOAuthError(c, err)
		case errors.Is(err, ErrRegistrationDisabled):
			ginutil.RespondError(c, response.CodeForbidden, "error.registration_disabled", nil)
		case errors.Is(err, ErrEmailDomainNotAllowed):
			ginutil.RespondError(c, response.CodeBadRequest, "error.email_domain_not_allowed", nil)
		case errors.Is(err, ErrUserDisabled):
			ginutil.RespondError(c, response.CodeUnauthorized, "error.user_disabled", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.login_failed", err)
		}
		return
	}
	if res == nil || res.User == nil {
		ginutil.RespondError(c, response.CodeInternal, "error.login_failed", errors.New("invite registration returned an empty result"))
		return
	}
	if res.RequiresTOTP {
		response.Success(c, gin.H{
			"requires_totp":        true,
			"challenge_token":      res.ChallengeToken,
			"challenge_expires_at": res.ChallengeExpiresAt.Format("2006-01-02T15:04:05Z07:00"),
		})
		return
	}
	recordLoginEvent(h.recorder, c, res.User.Email, res.User.ID, constants.LoginLogStatusSuccess, "", constants.LoginLogSourceWeb)
	response.Success(c, gin.H{
		"requires_totp": false,
		"user":          userpresenter.NewUserAuthBriefResp(res.User),
		"token":         res.Token,
		"expires_at":    res.ExpiresAt.Format("2006-01-02T15:04:05Z07:00"),
	})
}

var (
	ErrSocialOAuthDisabled     = errors.New("social login unavailable")
	ErrSocialOAuthInvalid      = errors.New("invalid social authorization")
	ErrSocialOAuthProvider     = errors.New("social provider exchange failed")
	ErrSocialOAuthEmail        = errors.New("email registration required")
	ErrSocialOAuthUnbindLocked = errors.New("removing social login would lock account")
)

type SocialOAuthCallback struct {
	Provider string
	Origin   string
	Code     string
	State    string
	Verifier string
}

type SocialOAuthBinding struct {
	Bound     bool `json:"bound"`
	CanUnbind bool `json:"can_unbind"`
}

type UserSocialService interface {
	Providers() map[string]string
	Start(ctx context.Context, provider, origin, verifier string, userID uint) (string, error)
	Login(ctx context.Context, callback SocialOAuthCallback) (*AuthLoginResult, error)
	Bind(ctx context.Context, userID uint, callback SocialOAuthCallback) error
	Binding(userID uint, provider string) (SocialOAuthBinding, error)
	Unbind(userID uint, provider string) error
}

type UserSocialHandler struct {
	service  UserSocialService
	recorder LoginRecorder
}

func NewUserSocialHandler(service UserSocialService, recorder LoginRecorder) *UserSocialHandler {
	return &UserSocialHandler{service: service, recorder: recorder}
}

func onMainSocialSite(c *gin.Context) bool {
	tenant, ok := resellercontract.TenantFromContext(c.Request.Context())
	return !ok || (tenant.IsMain && !tenant.Unavailable)
}

func (h *UserSocialHandler) providers(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if !onMainSocialSite(c) {
		response.Success(c, gin.H{})
		return
	}
	response.Success(c, h.service.Providers())
}

func (h *UserSocialHandler) startLogin(c *gin.Context) {
	h.start(c, 0)
}

func (h *UserSocialHandler) startBind(c *gin.Context) {
	if userID, ok := ginutil.GetUserID(c); ok {
		h.start(c, userID)
	}
}

func (h *UserSocialHandler) start(c *gin.Context, userID uint) {
	var payload struct {
		Verifier string `json:"verifier" binding:"required,len=43"`
	}
	c.Header("Cache-Control", "no-store")
	if !onMainSocialSite(c) {
		respondSocialOAuthError(c, ErrSocialOAuthDisabled)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if err := c.ShouldBindJSON(&payload); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	authURL, err := h.service.Start(c.Request.Context(), c.Param("provider"), c.GetHeader("Origin"), payload.Verifier, userID)
	if err != nil {
		respondSocialOAuthError(c, err)
		return
	}
	response.Success(c, gin.H{"auth_url": authURL})
}

func readSocialCallback(c *gin.Context) (SocialOAuthCallback, bool) {
	c.Header("Cache-Control", "no-store")
	if !onMainSocialSite(c) {
		respondSocialOAuthError(c, ErrSocialOAuthDisabled)
		return SocialOAuthCallback{}, false
	}
	var payload struct {
		Code     string `json:"code" binding:"required,max=512"`
		State    string `json:"state" binding:"required,len=43"`
		Verifier string `json:"verifier" binding:"required,len=43"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if err := c.ShouldBindJSON(&payload); err != nil {
		ginutil.RespondBindError(c, err)
		return SocialOAuthCallback{}, false
	}
	return SocialOAuthCallback{
		Provider: c.Param("provider"), Origin: c.GetHeader("Origin"), Code: payload.Code,
		State: payload.State, Verifier: payload.Verifier,
	}, true
}

func (h *UserSocialHandler) login(c *gin.Context) {
	callback, ok := readSocialCallback(c)
	if !ok {
		return
	}
	result, err := h.service.Login(c.Request.Context(), callback)
	if err != nil {
		if callback.Provider == constants.UserOAuthProviderQQ || callback.Provider == constants.UserOAuthProviderWeChat {
			recordLoginEvent(h.recorder, c, "", 0, constants.LoginLogStatusFailed, constants.LoginLogFailReasonBadRequest, callback.Provider)
		}
		respondSocialOAuthError(c, err)
		return
	}
	if respondInviteRequired(c, result) {
		return
	}
	if result.RequiresTOTP {
		recordLoginEvent(h.recorder, c, result.User.Email, result.User.ID, constants.LoginLogStatusSuccess, constants.LoginLogPasswordOK2FAPending, callback.Provider)
		response.Success(c, gin.H{
			"requires_totp": true, "challenge_token": result.ChallengeToken,
			"challenge_expires_at": result.ChallengeExpiresAt,
		})
		return
	}
	recordLoginEvent(h.recorder, c, result.User.Email, result.User.ID, constants.LoginLogStatusSuccess, "", callback.Provider)
	response.Success(c, gin.H{
		"requires_totp": false, "user": userpresenter.NewUserAuthBriefResp(result.User),
		"token": result.Token, "expires_at": result.ExpiresAt,
	})
}

func (h *UserSocialHandler) binding(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	result, err := h.service.Binding(userID, c.Param("provider"))
	if err != nil {
		respondSocialOAuthError(c, err)
		return
	}
	response.Success(c, result)
}

func (h *UserSocialHandler) bind(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	callback, ok := readSocialCallback(c)
	if !ok {
		return
	}
	if err := h.service.Bind(c.Request.Context(), userID, callback); err != nil {
		respondSocialOAuthError(c, err)
		return
	}
	response.Success(c, nil)
}

func (h *UserSocialHandler) unbind(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	if err := h.service.Unbind(userID, c.Param("provider")); err != nil {
		respondSocialOAuthError(c, err)
		return
	}
	response.Success(c, nil)
}

func respondSocialOAuthError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrSocialOAuthDisabled):
		ginutil.RespondError(c, response.CodeForbidden, "error.social_login_disabled", nil)
	case errors.Is(err, ErrSocialOAuthInvalid):
		ginutil.RespondError(c, response.CodeBadRequest, "error.social_login_invalid", nil)
	case errors.Is(err, ErrSocialOAuthProvider):
		ginutil.RespondError(c, response.CodeBadRequest, "error.social_login_provider", nil)
	case errors.Is(err, ErrSocialOAuthEmail):
		ginutil.RespondError(c, response.CodeForbidden, "error.social_login_email", nil)
	case errors.Is(err, ErrSocialOAuthUnbindLocked):
		ginutil.RespondError(c, response.CodeBadRequest, "error.social_unbind_locked", nil)
	case errors.Is(err, ErrUserOAuthIdentityExists):
		ginutil.RespondError(c, response.CodeBadRequest, "error.social_bind_conflict", nil)
	case errors.Is(err, ErrUserOAuthAlreadyBound):
		ginutil.RespondError(c, response.CodeBadRequest, "error.social_already_bound", nil)
	case errors.Is(err, ErrUserOAuthNotBound):
		ginutil.RespondError(c, response.CodeBadRequest, "error.social_not_bound", nil)
	case errors.Is(err, ErrUserDisabled):
		ginutil.RespondError(c, response.CodeUnauthorized, "error.user_disabled", nil)
	case errors.Is(err, ErrRegistrationDisabled):
		ginutil.RespondError(c, response.CodeForbidden, "error.registration_disabled", nil)
	default:
		ginutil.RespondError(c, response.CodeInternal, "error.login_failed", err)
	}
}
