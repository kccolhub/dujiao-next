package application

import (
	"testing"

	"github.com/dujiao-next/internal/modules/applegiftcard/domain"
	"github.com/stretchr/testify/require"
)

func TestDisplayFields(t *testing.T) {
	const suffix = " sent you an Apple Gift Card."
	const header = "---------- Forwarded message ---------\nFrom: Apple\nSubject: Alex" + suffix + "\nTo: "
	const quoted = header + "Alex <alex@example.test>\n\n"
	for _, test := range []struct{ subject, text, sender, name, to string }{
		{"Alex Doe", "", "", "Alex Doe", ""},
		{"转发：小王", quoted, "", "小王", "alex@example.test"},
		{"FW: Test", "To: other@example.test", "", "Test", ""},
		{"FW: Fwd: Test", quoted, "", "Test", ""},
		{"FW: Test", quoted + quoted, "", "Test", ""},
		{"FW: Test", header + "a@example.test,b@example.test", "", "Test", ""},
		{"FW: Test", header + "a@example.test\nTo: b@example.test", "", "Test", ""},
		{"FW: Test", header + "XTEST00000000001@example.test", "", "Test", ""},
		{"FW: XTEST00000000001", "", "", "", ""},
		{"Alex", "", "gift@example.test", "", ""},
		{"gift@example.test", "", "", "", ""},
	} {
		r := domain.Record{Kind: "received", Sender: test.sender}
		setDisplayFields(&r, &Preview{Subject: test.subject + suffix, Text: test.text})
		require.Equal(t, test.name, r.SenderName, test.subject)
		require.Equal(t, test.to, r.QuotedRecipient, test.subject)
	}
}
