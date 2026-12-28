package sms

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	"github.com/dujiao-next/internal/cache"
	"github.com/dujiao-next/internal/config"
	phone "github.com/dujiao-next/internal/modules/identity/userauth/contract"

	"github.com/stretchr/testify/require"
)

func TestRejectInvalidResponses(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{200, "bad", phone.ErrSMSUnavailable}, {429, "{}", phone.ErrSMSLimited}, {503, "{}", phone.ErrSMSUnavailable}, {302, "{}", phone.ErrSMSUnavailable},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		err := New(s.URL, "fake", "").post(t.Context(), "verify", nil, &struct{}{})
		s.Close()
		require.ErrorIs(t, err, tc.want)
	}
}

func TestSMSBinding(t *testing.T) {
	port, err := strconv.Atoi(os.Getenv("SHOP_TEST_REDIS_PORT"))
	if err != nil {
		t.Skip("requires a local test Redis")
	}
	require.NoError(t, cache.InitRedis(&config.RedisConfig{Enabled: true, Host: "127.0.0.1", Port: port, Prefix: "sms-test"}))
	t.Cleanup(func() { _ = cache.Client().Close(); _ = cache.InitRedis(nil) })
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data map[string]string
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer fake" || json.NewDecoder(r.Body).Decode(&data) != nil {
			w.WriteHeader(400)
			return
		}
		switch r.URL.Path {
		case "/api/v1/verification/send":
			if data["channel"] != "sms" || data["clientIp"] != "192.0.2.6" || data["target"] != "13800000000" || data["template"] != "common_verify" {
				w.WriteHeader(400)
				return
			}
			_, _ = w.Write([]byte(`{"verificationId":"verification-only","expiresIn":300}`))
		case "/api/v1/verification/verify":
			_ = json.NewEncoder(w).Encode(map[string]bool{"verified": data["code"] == "012345" && data["verificationId"] == "verification-only"})
		default:
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	client := New(s.URL, "fake", "")
	ctx := t.Context()
	challenge, err := client.Send(ctx, "13800000000", "192.0.2.6", "0:login:")
	require.NoError(t, err)
	require.Len(t, challenge.Handle, 48)
	require.Equal(t, 300, challenge.ExpiresIn)
	proof := phone.PhoneProof{Handle: challenge.Handle, Code: "012345", Phone: "13800000001"}
	require.ErrorIs(t, client.Verify(ctx, proof, "0:login:"), phone.ErrSMSInvalid)
	proof.Phone = "13800000000"
	require.ErrorIs(t, client.Verify(ctx, proof, "1:login:"), phone.ErrSMSInvalid)
	proof.Code = "123456"
	require.ErrorIs(t, client.Verify(ctx, proof, "0:login:"), phone.ErrSMSInvalid)
	proof.Code = "012345"
	require.NoError(t, client.Verify(ctx, proof, "0:login:"))
	require.ErrorIs(t, client.Verify(ctx, proof, "0:login:"), phone.ErrSMSInvalid)
}
