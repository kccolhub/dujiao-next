package applegiftcardhttp

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/modules/applegiftcard/application"
	"github.com/dujiao-next/internal/modules/applegiftcard/domain"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	service *application.Service
	keyURL  string
	client  *http.Client
}

func New(service *application.Service, keyURL string) *Handler {
	return &Handler{service: service, keyURL: keyURL, client: &http.Client{
		Timeout:       1500 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (h *Handler) List(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	page, size := ginutil.ParsePaginationWithBounds(c, "page", "page_size", 20, 100)
	f := domain.Filter{Page: page, PageSize: size, Kind: c.Query("kind"), Search: strings.TrimSpace(c.Query("q"))}
	if page > 1000000 || len(f.Search) > 998 || (f.Kind != "" && f.Kind != "sent" && f.Kind != "received") {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	rows, total, err := h.service.List(c.Request.Context(), f)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", nil)
		return
	}
	response.SuccessWithPage(c, rows, response.BuildPagination(page, size, total))
}

// The key endpoint is fixed by the deployment, never provided by the sender.
// The MTA owns the signing key for the lifetime of its single replica.
func (h *Handler) Ingest(c *gin.Context) {
	if h.keyURL == "" {
		c.Status(http.StatusNotFound)
		return
	}
	ts := c.GetHeader("X-MTA-Timestamp")
	epoch, err := strconv.ParseInt(ts, 10, 64)
	now := time.Now().Unix()
	if err != nil || epoch < now-300 || epoch > now+300 {
		c.Status(http.StatusUnauthorized)
		return
	}
	sig, err := hex.DecodeString(c.GetHeader("X-MTA-Signature"))
	if err != nil || len(sig) != ed25519.SignatureSize {
		c.Status(http.StatusUnauthorized)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 16384))
	if err != nil {
		c.Status(http.StatusRequestEntityTooLarge)
		return
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, h.keyURL, nil)
	if err != nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	resp, err := h.client.Do(req)
	if err != nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	defer resp.Body.Close()
	key, err := io.ReadAll(io.LimitReader(resp.Body, ed25519.PublicKeySize+1))
	if err != nil || resp.StatusCode != http.StatusOK || len(key) != ed25519.PublicKeySize {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	if !ed25519.Verify(key, append([]byte("apple-gift-card-us.v1\n"+ts+"\n"), raw...), sig) {
		c.Status(http.StatusUnauthorized)
		return
	}
	var event application.Event
	if err := json.Unmarshal(raw, &event); err != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	created, err := h.service.Record(c.Request.Context(), event)
	switch {
	case errors.Is(err, application.ErrInvalid):
		c.Status(http.StatusUnprocessableEntity)
	case err != nil:
		c.Status(http.StatusServiceUnavailable)
	case created:
		c.Status(http.StatusCreated)
	default:
		c.Status(http.StatusNoContent)
	}
}
