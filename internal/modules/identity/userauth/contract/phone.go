package contract

import "errors"

var (
	ErrPhoneRequired  = errors.New("verified phone required")
	ErrAlreadyBound   = errors.New("account already has a phone")
	ErrPhoneUsed      = errors.New("phone already bound")
	ErrSMSInvalid     = errors.New("invalid SMS verification")
	ErrSMSUnavailable = errors.New("SMS verification unavailable")
	ErrSMSLimited     = errors.New("SMS rate limited")
)

type PhoneProof struct {
	Phone  string `json:"phone"`
	Code   string `json:"sms_code"`
	Handle string `json:"sms_ticket"`
}

type SMSSend struct {
	Phone        string `json:"phone"`
	Purpose      string `json:"purpose"`
	Email        string `json:"email"`
	InviteTicket string `json:"invite_ticket"`
}

type SMSChallenge struct {
	Handle    string `json:"sms_ticket"`
	ExpiresIn int    `json:"expires_in"`
}
