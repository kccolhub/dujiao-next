package integrationtest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/crypto"
	"github.com/dujiao-next/internal/modules/applegiftcard/application"
	"github.com/dujiao-next/internal/modules/applegiftcard/domain"
	"github.com/dujiao-next/internal/modules/applegiftcard/infrastructure/gormstore"
	applehttp "github.com/dujiao-next/internal/modules/applegiftcard/transport/http"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setup(t *testing.T, keyURL string) (*gorm.DB, *gin.Engine) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&domain.Record{}))
	handler := applehttp.New(application.New(gormstore.New(db), "test-only"), keyURL)
	router := gin.New()
	router.POST("/api/v1/integrations/apple-gift-card-us", handler.Ingest)
	router.GET("/admin/apple-gift-card-records", handler.List)
	router.GET("/admin/apple-gift-card-records/:id", handler.Detail)
	return db, router
}

func TestSignedRecordsAreIndependentOfInventory(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	keys := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(public) }))
	defer keys.Close()
	db, router := setup(t, keys.URL)
	const received = `{"status":"found","mail":{"message_id":"Card.01@example.test","from":"just_for_you@giftcards.apple.com","to":"alex@example.test","sent_at":"2026-12-10T16:32:24Z"},"card":{"kind":"received","amount":"25.00","currency":"USD","sender":"sender@example.test","recipient":"alex@example.test","pin":"XTEST00000000001"}}`
	const sent = `{"status":"found","mail":{"message_id":"Notice.01@example.test","from":"just_for_you@email.apple.com","to":"buyer@example.test"},"card":{"kind":"sent","amount":"25.00","currency":"USD","quantity":"1","order_number":"W1234567890","recipient":"alex@example.test"}}`
	post := func(body, signed string, when time.Time) int {
		req := httptest.NewRequest("POST", "/api/v1/integrations/apple-gift-card-us", bytes.NewBufferString(body))
		ts := strconv.FormatInt(when.Unix(), 10)
		if signed != "" {
			req.Header.Set("X-MTA-Timestamp", ts)
			req.Header.Set("X-MTA-Signature", hex.EncodeToString(ed25519.Sign(private, []byte("apple-gift-card-us.v1\n"+ts+"\n"+signed))))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Empty(t, w.Body.String())
		return w.Code
	}
	now := time.Now()
	require.Equal(t, 401, post(received, "", now))
	require.Equal(t, 401, post(received, sent, now))
	require.Equal(t, 401, post(received, received, now.Add(-10*time.Minute)))
	for _, bad := range []string{strings.Replace(received, "USD", "CAD", 1), strings.Replace(received, "found", "not_found", 1), strings.Replace(received, "XTEST", "BAD", 1), strings.Replace(sent, "25.00", "25", 1)} {
		require.Equal(t, 422, post(bad, bad, now))
	}
	for _, body := range []string{received, sent, strings.Replace(sent, "Notice.01", "Notice.02", 1), strings.Replace(received, `"Card.01@example.test"`, "null", 1)} {
		require.Equal(t, 201, post(body, body, now))
		require.Equal(t, 204, post(body, body, now))
	}
	var rows []domain.Record
	require.NoError(t, db.Order("id").Find(&rows).Error)
	require.Len(t, rows, 4)
	require.Empty(t, rows[0].OrderNumber)
	require.NotContains(t, rows[0].PINEncrypted, "XTEST")
	pin, err := crypto.Decrypt(crypto.DeriveKey("apple-gift-card-us:test-only"), rows[0].PINEncrypted)
	require.NoError(t, err)
	require.Equal(t, "XTEST00000000001", pin)
	require.Equal(t, "************0001", rows[0].PINMasked)
	require.False(t, db.Migrator().HasTable("card_secrets"))
	for query, total := range map[string]int{"kind=sent&q=W123": 2, "kind=received&q=0001": 2, "q=Card.01": 1, "q=sender%40example": 2, "q=%25": 0} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/admin/apple-gift-card-records?page_size=1&"+query, nil))
		require.Equal(t, 200, w.Code)
		require.NotContains(t, w.Body.String(), "XTEST")
		require.NotContains(t, w.Body.String(), rows[0].PINEncrypted)
		var result struct {
			Data       []domain.Record
			Pagination struct{ Total int }
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		require.Equal(t, total, result.Pagination.Total)
		require.LessOrEqual(t, len(result.Data), 1)
	}
}

func TestForwardedMailRecordsRetainSenderWithoutGrantingStockApproval(t *testing.T) {
	db, _ := setup(t, "")
	svc := application.New(gormstore.New(db), "forward-test")
	e := application.Event{Status: "found", Verified: true}
	e.Mail.From, e.Mail.To = "forwarder@example.test", "giftbox@example.test"
	e.Card.Kind, e.Card.Currency, e.Card.Amount = "received", "USD", "25.00"
	e.Card.PIN, e.Card.Recipient = "XTEST00000000001", e.Mail.To
	for _, from := range []string{"", "bad", "first@example.test,other@example.test", e.Card.PIN + "@example.test"} {
		bad := e
		bad.Mail.From = from
		_, err := svc.Record(t.Context(), bad)
		require.ErrorIs(t, err, application.ErrInvalid)
	}
	for _, kind := range []string{"received", "sent"} {
		e.Card.Kind, e.Mail.MessageID = kind, kind+"@example.test"
		if kind == "sent" {
			e.Card.PIN, e.Card.OrderNumber, e.Card.Quantity = "", "W1234567890", "1"
		}
		created, err := svc.Record(t.Context(), e)
		require.NoError(t, err)
		require.True(t, created)
		var rec domain.Record
		require.NoError(t, db.Where("kind = ?", kind).First(&rec).Error)
		require.Equal(t, e.Mail.From, rec.MailFrom)
		require.False(t, rec.Verified)
		require.Zero(t, rec.StockID)
	}
}

func TestDetailKeepsPreviewAndFullPINOutOfList(t *testing.T) {
	db, router := setup(t, "")
	svc := application.New(gormstore.New(db), "test-only")
	e := application.Event{Status: "found"}
	e.Mail.From = "forwarder@example.test"
	e.Card.Kind, e.Card.Amount, e.Card.Currency, e.Card.PIN = "received", "25.00", "USD", "XTEST00000000001"
	created, err := svc.Record(t.Context(), e)
	require.NoError(t, err)
	require.True(t, created)
	e.Preview = &application.Preview{Subject: "Fwd: sample", HTML: "<b>sample preview</b>", Text: "test-only body\n" + e.Card.PIN}
	created, err = svc.Record(t.Context(), e)
	require.NoError(t, err)
	require.False(t, created)
	e.Mail.MessageID = "new@example.test"
	created, err = svc.Record(t.Context(), e)
	require.NoError(t, err)
	require.True(t, created)
	var r domain.Record
	require.NoError(t, db.Where("message_id = ?", e.Mail.MessageID).First(&r).Error)
	require.NotEmpty(t, r.PreviewEncrypted)
	require.NotContains(t, r.PreviewEncrypted, "test-only body")
	get := func(suffix string) string {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/admin/apple-gift-card-records"+suffix, nil))
		require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
		return w.Body.String()
	}
	list := get("")
	for _, secret := range []string{"test-only body", e.Card.PIN, r.PreviewEncrypted} {
		require.NotContains(t, list, secret)
	}
	old := get("/1")
	require.Contains(t, old, e.Card.PIN)
	require.NotContains(t, old, "preview")
	detail := get("/" + strconv.Itoa(int(r.ID)))
	require.Contains(t, detail, e.Card.PIN)
	require.Contains(t, detail, "test-only body")
	require.Contains(t, detail, "Fwd: sample")
	require.Contains(t, detail, "sample preview")
	require.NotContains(t, list, "sample preview")
	require.NotContains(t, get("/0"), e.Card.PIN)
	require.NotContains(t, get("/999"), e.Card.PIN)
}

func TestDisplayHintsFromPreview(t *testing.T) {
	db, _ := setup(t, "")
	svc := application.New(gormstore.New(db), "preview-test")
	e := application.Event{Status: "found"}
	e.Mail.From, e.Mail.To = "relay@example.test", "hook@example.test"
	e.Card.Kind, e.Card.Currency, e.Card.Amount = "received", "USD", "25.00"
	e.Card.PIN, e.Card.Recipient = "XTEST00000000001", e.Mail.To
	e.Preview = &application.Preview{
		Subject: "Fwd: [Nodus HTML TEST B02-10 · USD 25] Nodus Test sent you an Apple Gift Card.",
		Text:    "\r\n-------- Original Message --------\r\nSubject: Nodus Test sent you an Apple\r\nGift Card.\r\nDate: 2026-01-01\r\n From: Example <gift@example.test>\r\nTo: first@example.test\r\n\r\n" + e.Card.PIN,
	}
	created, err := svc.Record(t.Context(), e)
	require.NoError(t, err)
	require.True(t, created)
	before := *e.Preview
	e.Preview = nil
	created, err = svc.Record(t.Context(), e)
	require.NoError(t, err)
	require.False(t, created)

	check := func() {
		t.Helper()
		for _, q := range []string{"nodus test", "first@example", "hook@example"} {
			rows, total, err := svc.List(t.Context(), domain.Filter{Search: q, Page: 1, PageSize: 10})
			require.NoError(t, err)
			require.EqualValues(t, 1, total)
			row := rows[0]
			require.Equal(t, "Nodus Test", row.SenderName)
			require.Empty(t, row.Sender)
			require.Equal(t, "first@example.test", row.QuotedRecipient)
			require.Equal(t, e.Mail.To, row.Recipient)
			require.False(t, row.Verified)
			require.Empty(t, row.PreviewEncrypted)
			require.Empty(t, row.PINEncrypted)
			require.Zero(t, row.StockID)
		}
	}
	check()
	var r domain.Record
	require.NoError(t, db.First(&r).Error)
	require.NoError(t, db.Model(&r).UpdateColumns(map[string]any{"sender_name": nil, "quoted_recipient": nil}).Error)
	require.NoError(t, svc.BackfillDisplayFields(t.Context()))
	require.NoError(t, svc.BackfillDisplayFields(t.Context()))
	check()
	d, err := svc.Detail(t.Context(), r.ID)
	require.NoError(t, err)
	require.Equal(t, &before, d.Preview)
}
