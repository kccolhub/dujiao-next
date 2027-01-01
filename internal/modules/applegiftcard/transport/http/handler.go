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
	id, _ := strconv.ParseUint(c.Query("id"), 10, 32)
	f := domain.Filter{ID: uint(id), Page: page, PageSize: size, Kind: c.Query("kind"), Search: strings.TrimSpace(c.Query("q"))}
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
	// Bound the signed JSON even when the bounded mail preview is escaped.
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20))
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

func (h *Handler) Bindings(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	items, err := h.service.Bindings(c.Request.Context())
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", nil)
		return
	}
	response.Success(c, items)
}

func (h *Handler) Save(c *gin.Context) {
	admin, ok := ginutil.GetAdminID(c)
	if !ok {
		return
	}
	var req struct {
		Amount    string `json:"amount"`
		ProductID uint   `json:"product_id"`
		SKUID     uint   `json:"sku_id"`
		Enabled   *bool  `json:"enabled"`
	}
	if c.ShouldBindJSON(&req) != nil || req.Enabled == nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	b, err := h.service.SaveBinding(c.Request.Context(), domain.Binding{Amount: req.Amount, ProductID: req.ProductID, SKUID: req.SKUID, Enabled: *req.Enabled, UpdatedBy: admin})
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.card_secret_invalid", nil)
		return
	}
	response.Success(c, b)
}
func (h *Handler) Unbind(c *gin.Context) {
	if _, ok := ginutil.GetAdminID(c); !ok {
		return
	}
	sku, err := ginutil.ParseParamUint(c, "sku")
	if err != nil || h.service.Unbind(c.Request.Context(), c.Param("amount"), sku) != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.card_secret_invalid", nil)
		return
	}
	response.Success(c, gin.H{"unbound": true})
}

func (h *Handler) Stock(c *gin.Context) {
	admin, ok := ginutil.GetAdminID(c)
	if !ok {
		return
	}
	id, err := ginutil.ParseParamUint(c, "id")
	var req struct {
		SKUID   uint `json:"sku_id"`
		Approve bool `json:"approve"`
	}
	if err != nil || c.ShouldBindJSON(&req) != nil || req.SKUID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	status, err := h.service.Restock(c.Request.Context(), id, req.SKUID, admin, req.Approve)
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.card_secret_invalid", nil)
		return
	}
	response.Success(c, gin.H{"status": status})
}

func (h *Handler) Detail(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil || id == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	d, err := h.service.Detail(c.Request.Context(), id)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", nil)
		return
	}
	if d == nil {
		ginutil.RespondError(c, response.CodeNotFound, "error.apple_gift_record_not_found", nil)
		return
	}
	response.Success(c, d)
}

func (h *Handler) Review(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	strict, err := h.service.StrictReview(c.Request.Context())
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", nil)
		return
	}
	response.Success(c, gin.H{"strict_review": strict})
}

func (h *Handler) SetReview(c *gin.Context) {
	admin, ok := ginutil.GetAdminID(c)
	if !ok {
		return
	}
	var req struct {
		Strict *bool `json:"strict_review"`
	}
	if c.ShouldBindJSON(&req) != nil || req.Strict == nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	if err := h.service.SetStrictReview(c.Request.Context(), *req.Strict, admin); err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", nil)
		return
	}
	response.Success(c, gin.H{"strict_review": *req.Strict})
}
