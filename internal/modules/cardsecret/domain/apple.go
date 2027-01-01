package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

const SourceAppleMail = "apple_mail"

var applePIN = regexp.MustCompile("^X[A-Z0-9]{15}$")

// Apple PINs are globally single-use. Other inventory can still intentionally
// contain repeated values, so those rows get NULL in the unique index.
func AppleFingerprint(secret string) *string {
	pin := strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "\t", "").Replace(strings.TrimSpace(secret)))
	if !applePIN.MatchString(pin) {
		return nil
	}
	sum := sha256.Sum256([]byte("apple-pin:v1:" + pin))
	value := hex.EncodeToString(sum[:])
	return &value
}
