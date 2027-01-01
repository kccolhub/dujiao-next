package application

import (
	"context"
	"encoding/json"
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/dujiao-next/internal/crypto"
	"github.com/dujiao-next/internal/modules/applegiftcard/domain"
)

var (
	forwardPrefix = regexp.MustCompile(`(?i)^(?:fwd?|转发|轉發|轉寄)\s*[:：]\s*`)
	testLabel     = regexp.MustCompile(`(?i)^\[Nodus (?:HTML TEST|Mock) [^\]]+\]\s*(?:USD [0-9.]+ · [^·]+ · )?`)
	giftSubject   = regexp.MustCompile(`(?i)^(.+) sent you an apple gift card\.*$`)
	unsafeDisplay = regexp.MustCompile(`(?i)X[A-Z0-9]{15}|[\p{Cc}\p{Cf}]`)
	quoteMarker   = regexp.MustCompile(`(?im)^[ \t>]*-{2,}\s*(?:original message|forwarded message|原始邮件|转发的邮件|原始郵件|轉寄的郵件)\s*-{2,}[ \t]*\r?$`)
	quoteField    = regexp.MustCompile(`(?i)^(from|发件人|寄件者|寄件人|to|收件人|收件者|subject|主题|主旨)\s*[:：]\s*(.*)$`)
)

// These are display hints only. Never replace the envelope fields, signed
// event, verification decision or identity used for inventory deduplication.
func setDisplayFields(r *domain.Record, p *Preview) {
	if r.Kind != "received" || p == nil {
		return
	}
	subject := strings.TrimSpace(p.Subject)
	depth := 0
	for forwardPrefix.MatchString(subject) {
		subject = forwardPrefix.ReplaceAllString(subject, "")
		depth++
	}
	if r.Sender == "" {
		subject = testLabel.ReplaceAllString(subject, "")
		if match := giftSubject.FindStringSubmatch(subject); match != nil {
			name := strings.TrimSpace(match[1])
			if utf8.RuneCountInString(name) <= 120 && !strings.ContainsAny(name, "@<>") && !unsafeDisplay.MatchString(name) {
				r.SenderName = name
			}
		}
	}
	if depth == 1 && !r.Verified {
		r.QuotedRecipient = quotedRecipient(p.Text)
	}
}

// Read a single quoted header only. A greeting, signature or free-form To:
// line is not evidence of the original recipient.
func quotedRecipient(text string) string {
	markers := quoteMarker.FindAllStringIndex(text, 2)
	if len(markers) != 1 {
		return ""
	}
	var from, subject bool
	var recipient string
	for i, line := range strings.SplitN(strings.TrimLeft(text[markers[0][1]:], "\r\n"), "\n", 21) {
		line = strings.TrimSpace(strings.TrimLeft(line, " >\t"))
		if line == "" || i == 20 {
			break
		}
		field := quoteField.FindStringSubmatch(line)
		if field == nil {
			continue
		}
		switch strings.ToLower(field[1]) {
		case "from", "发件人", "寄件者", "寄件人":
			from = true
		case "subject", "主题", "主旨":
			subject = true
			if forwardPrefix.MatchString(field[2]) {
				return ""
			}
		default:
			addr, err := mail.ParseAddress(field[2])
			if err != nil || recipient != "" || len(addr.Address) > 254 || unsafeDisplay.MatchString(addr.Address) {
				return ""
			}
			recipient = addr.Address
		}
	}
	if !from || !subject {
		return ""
	}
	return recipient
}

// Older rows have NULL display columns. Do this once, outside list requests,
// without reading the inventory or the separately encrypted PIN.
func (s *Service) BackfillDisplayFields(ctx context.Context) error {
	return s.store.BackfillDisplayFields(ctx, func(r *domain.Record) error {
		raw, err := crypto.Decrypt(s.key, r.PreviewEncrypted)
		if err != nil {
			return err
		}
		var p Preview
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			return err
		}
		setDisplayFields(r, &p)
		return nil
	})
}
