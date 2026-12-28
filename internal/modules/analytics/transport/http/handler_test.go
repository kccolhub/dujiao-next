package analyticshttp

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/modules/analytics/application"
	"github.com/dujiao-next/internal/modules/analytics/contract"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type recorder struct {
	contract.Repository
	batches []contract.Batch
}

func (r *recorder) Record(_ context.Context, _ time.Time, b contract.Batch) error {
	r.batches = append(r.batches, b)
	return nil
}
func (*recorder) Count(context.Context, time.Time) int64   { return 0 }
func (*recorder) Touch(context.Context, string, time.Time) {}

func TestEventsIngress(t *testing.T) {
	const valid = `{"visitor_id":"0123456789abcdef0123456789abcdef","source":"search","device":"mobile","events":[{"type":"page_view","page":"blog","id":"12341234123412341234123412341234"}]}`
	r := new(recorder)
	router := gin.New()
	require.NoError(t, router.SetTrustedProxies([]string{"127.0.0.1/32"}))
	RegisterPublicRoutes(router, application.NewService(r, r))
	post := func(body, addr, origin, dnt string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "http://shop.test/analytics/events", strings.NewReader(body))
		req.RemoteAddr = addr
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("CF-IPCountry", "CN")
		req.Header.Set("CF-Region", "Guangdong")
		req.Header.Set("CF-Region-Code", "GD")
		req.Header.Set("CF-IPCity", "Shenzhen")
		req.Header.Set("X-Forwarded-For", "192.0.2.1")
		req.Header.Set("DNT", dnt)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	const trusted = "127.0.0.1:8000"
	const origin = "http://shop.test"
	require.Equal(t, 204, post(valid, trusted, origin, "1").Code)
	require.Contains(t, post(valid, trusted, "http://other.test", "").Body.String(), `"status_code":400`)
	for _, bad := range []string{valid + "{}", strings.Repeat(" ", 16384) + valid, strings.Replace(valid, "{", `{"country":"CN",`, 1), strings.Replace(valid, "{", `{"email":"x",`, 1)} {
		require.Contains(t, post(bad, trusted, origin, "").Body.String(), `"status_code":400`)
	}
	require.Empty(t, r.batches)
	require.Equal(t, 204, post(valid, trusted, origin, "").Code)
	require.Equal(t, 204, post(valid, "192.0.2.2:8000", origin, "").Code)
	require.Len(t, r.batches, 2)
	require.Equal(t, "Shenzhen", r.batches[0].City)
	require.Empty(t, r.batches[1].Region)
	require.Empty(t, r.batches[1].City)
	require.Equal(t, "CN", r.batches[0].Country)
	require.Equal(t, "unknown", r.batches[1].Country)
}
