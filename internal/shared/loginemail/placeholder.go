package loginemail

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

// SocialPlaceholder reserves an internal address without exposing the provider's OpenID.
func SocialPlaceholder(provider, subject string) string {
	digest := sha256.Sum256([]byte(subject))
	return fmt.Sprintf("%s_%x@login.local", provider, digest[:24])
}

// IsPlaceholder identifies internal addresses that cannot receive email.
func IsPlaceholder(email string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	if !strings.HasSuffix(email, "@login.local") {
		return false
	}
	return strings.HasPrefix(email, "telegram_") || strings.HasPrefix(email, "qq_") || strings.HasPrefix(email, "wechat_")
}
