package application

import (
	"context"
	"errors"
	"time"

	"github.com/dujiao-next/internal/constants"
	externalidentitydomain "github.com/dujiao-next/internal/modules/identity/externalidentity/domain"
	socialcontract "github.com/dujiao-next/internal/modules/identity/socialauth/contract"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	"github.com/dujiao-next/internal/shared/loginemail"
)

var (
	ErrSocialOAuthUnbindLocked = errors.New("removing social login would lock account")
	ErrSocialOAuthEmail        = errors.New("register with an allowed email before binding social login")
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

func (s *Service) SetSocialOAuthService(service socialcontract.Authorizer) {
	s.socialOAuth = service
}

func (s *Service) SocialOAuthProviders() map[string]string {
	if s.socialOAuth == nil {
		return map[string]string{}
	}
	return s.socialOAuth.Providers()
}

func (s *Service) StartSocialOAuth(ctx context.Context, provider, origin, verifier string, userID uint) (string, error) {
	if s.socialOAuth == nil {
		return "", socialcontract.ErrDisabled
	}
	return s.socialOAuth.Start(ctx, provider, origin, verifier, userID)
}

func (s *Service) socialIdentityEnabled(provider, subject string) bool {
	return s.socialOAuth != nil && s.socialOAuth.IdentityEnabled(provider, subject)
}

func (s *Service) LoginWithSocialOAuth(ctx context.Context, callback SocialOAuthCallback) (*UserLoginResult, error) {
	if s.socialOAuth == nil {
		return nil, socialcontract.ErrDisabled
	}
	subject, err := s.socialOAuth.Verify(ctx, callback.Provider, callback.Origin, callback.Code, callback.State, callback.Verifier, 0)
	if err != nil {
		return nil, err
	}
	return s.loginVerifiedSocial(ctx, callback.Provider, subject, "", false)
}

func (s *Service) loginVerifiedSocial(ctx context.Context, provider, subject, inviteCode string, newOnly bool) (*UserLoginResult, error) {
	if !s.socialIdentityEnabled(provider, subject) || s.authUnitOfWork == nil || s.userOAuthIdentityRepo == nil {
		return nil, socialcontract.ErrDisabled
	}
	bound, err := s.userOAuthIdentityRepo.GetByProviderUserID(provider, subject)
	if err != nil {
		return nil, err
	}
	if bound != nil {
		if newOnly {
			return nil, ErrInviteTicketInvalid
		}
		return s.loginBoundSocial(ctx, bound)
	}

	policy, err := s.loadRegistrationPolicy(inviteCode)
	if err != nil {
		return nil, err
	}
	if !policy.Enabled {
		return nil, ErrRegistrationDisabled
	}
	if policy.EmailDomain.Enabled {
		return nil, ErrSocialOAuthEmail
	}
	if err := s.precheckInviteCode(policy); err != nil {
		if errors.Is(err, ErrInviteCodeRequired) && !newOnly {
			return s.inviteRequiredResult(inviteTicketClaims{Provider: provider, SocialSubject: subject})
		}
		return nil, err
	}

	displayName := "QQ"
	if provider == constants.UserOAuthProviderWeChat {
		displayName = "WeChat"
	}
	now := time.Now()
	user := &userdomain.User{
		Email:                 loginemail.SocialPlaceholder(provider, subject),
		PasswordSetupRequired: true,
		DisplayName:           displayName,
		Status:                constants.UserStatusActive,
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	err = s.authUnitOfWork.WithinTransaction(ctx, func(tx AuthTransaction) error {
		if err := createRegisteredUser(tx, user, policy); err != nil {
			return err
		}
		return tx.CreateIdentity(newSocialIdentity(user.ID, provider, subject, now))
	})
	if err != nil {
		// A concurrent login may have registered this identity. The losing
		// transaction rolled back both the user and any invite consumption.
		current, lookupErr := s.userOAuthIdentityRepo.GetByProviderUserID(provider, subject)
		if lookupErr == nil && current != nil {
			if newOnly {
				return nil, ErrInviteTicketInvalid
			}
			return s.loginBoundSocial(ctx, current)
		}
		return nil, err
	}

	if s.memberLevelSvc != nil {
		_ = s.memberLevelSvc.AssignDefaultLevel(user.ID)
		if refreshed, refreshErr := s.userRepo.GetByID(user.ID); refreshErr == nil && refreshed != nil {
			user = refreshed
		}
	}
	return s.completeExternalLogin(user, provider)
}

func (s *Service) loginBoundSocial(ctx context.Context, bound *externalidentitydomain.Identity) (*UserLoginResult, error) {
	var user *userdomain.User
	err := s.authUnitOfWork.WithinTransaction(ctx, func(tx AuthTransaction) error {
		var err error
		user, err = activeTransactionUser(tx, bound.UserID)
		if err != nil {
			return err
		}
		identity, err := tx.GetIdentityByProviderUserID(bound.Provider, bound.ProviderUserID)
		if err != nil {
			return err
		}
		if identity == nil || identity.UserID != user.ID {
			return socialcontract.ErrInvalid
		}
		now := time.Now()
		identity.AuthAt = &now
		identity.UpdatedAt = now
		return tx.UpdateIdentity(identity)
	})
	if err != nil {
		return nil, err
	}
	return s.completeExternalLogin(user, bound.Provider)
}

func newSocialIdentity(userID uint, provider, subject string, now time.Time) *externalidentitydomain.Identity {
	return &externalidentitydomain.Identity{
		UserID: userID, Provider: provider, ProviderUserID: subject,
		AuthAt: &now, CreatedAt: now, UpdatedAt: now,
	}
}

func (s *Service) BindSocialOAuth(ctx context.Context, userID uint, callback SocialOAuthCallback) error {
	if s.socialOAuth == nil || s.authUnitOfWork == nil || userID == 0 {
		return socialcontract.ErrDisabled
	}
	subject, err := s.socialOAuth.Verify(ctx, callback.Provider, callback.Origin, callback.Code, callback.State, callback.Verifier, userID)
	if err != nil {
		return err
	}
	err = s.authUnitOfWork.WithinTransaction(ctx, func(tx AuthTransaction) error {
		if _, err := activeTransactionUser(tx, userID); err != nil {
			return err
		}
		current, err := tx.GetIdentityByUserProvider(userID, callback.Provider)
		if err != nil {
			return err
		}
		if current != nil {
			if current.ProviderUserID != subject {
				return ErrUserOAuthAlreadyBound
			}
			return nil
		}
		occupied, err := tx.GetIdentityByProviderUserID(callback.Provider, subject)
		if err != nil {
			return err
		}
		if occupied != nil {
			return ErrUserOAuthIdentityExists
		}
		return tx.CreateIdentity(newSocialIdentity(userID, callback.Provider, subject, time.Now()))
	})
	if err != nil {
		occupied, readErr := s.userOAuthIdentityRepo.GetByProviderUserID(callback.Provider, subject)
		if readErr == nil && occupied != nil && occupied.UserID != userID {
			return ErrUserOAuthIdentityExists
		}
	}
	return err
}

func isSocialProvider(provider string) bool {
	return provider == constants.UserOAuthProviderQQ || provider == constants.UserOAuthProviderWeChat
}

func (s *Service) GetSocialOAuthBinding(userID uint, provider string) (SocialOAuthBinding, error) {
	if !isSocialProvider(provider) {
		return SocialOAuthBinding{}, socialcontract.ErrInvalid
	}
	user, err := s.getActiveUserByID(userID)
	if err != nil {
		return SocialOAuthBinding{}, err
	}
	identity, err := s.userOAuthIdentityRepo.GetByUserProvider(userID, provider)
	if err != nil || identity == nil {
		return SocialOAuthBinding{}, err
	}
	canUnbind, err := s.canUnbindExternalIdentity(user, identity)
	return SocialOAuthBinding{Bound: true, CanUnbind: canUnbind}, err
}

func (s *Service) UnbindSocialOAuth(userID uint, provider string) error {
	if !isSocialProvider(provider) {
		return socialcontract.ErrInvalid
	}
	err := s.unbindExternalIdentity(userID, provider)
	if errors.Is(err, errExternalIdentityUnbindLocked) {
		return ErrSocialOAuthUnbindLocked
	}
	return err
}
