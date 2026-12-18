package externalfulfillmenthttp

import (
	"errors"
	"net/http"
	"strings"

	"github.com/dujiao-next/internal/modules/externalfulfillment/application"
	"github.com/dujiao-next/internal/modules/externalfulfillment/domain"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

type Handler struct{ service *application.Service }

func New(service *application.Service) *Handler { return &Handler{service: service} }

func RegisterAdminRoutes(admin gin.IRoutes, h *Handler) {
	admin.GET("/external-fulfillment", h.List)
	admin.POST("/external-fulfillment", h.Create)
	admin.PUT("/external-fulfillment/:id", h.Update)
	admin.POST("/external-fulfillment/:id/rotate", h.Rotate)
}

func (h *Handler) List(c *gin.Context) {
	list, err := h.service.List(c.Request.Context())
	if err != nil {
		adminError(c, err)
		return
	}
	response.Success(c, list)
}

func (h *Handler) Create(c *gin.Context) {
	var input application.Settings
	if err := c.ShouldBindJSON(&input); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	result, err := h.service.Create(c.Request.Context(), input)
	if err != nil {
		adminError(c, err)
		return
	}
	response.Success(c, result)
}

func (h *Handler) Update(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	var input application.Settings
	if err := c.ShouldBindJSON(&input); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	result, err := h.service.Update(c.Request.Context(), id, input)
	if err != nil {
		adminError(c, err)
		return
	}
	response.Success(c, result)
}

func (h *Handler) Rotate(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	result, err := h.service.Rotate(c.Request.Context(), id)
	if err != nil {
		adminError(c, err)
		return
	}
	response.Success(c, result)
}

func adminError(c *gin.Context, err error) {
	if errors.Is(err, domain.ErrInvalid) {
		ginutil.RespondError(c, response.CodeBadRequest, "error.external_fulfillment_input", nil)
	} else if errors.Is(err, domain.ErrNotFound) {
		ginutil.RespondError(c, response.CodeNotFound, "error.external_fulfillment_not_found", nil)
	} else {
		// 数据库错误可能包含卡密或凭证哈希，响应不记录 SQL 细节。
		ginutil.RespondError(c, response.CodeInternal, "error.external_fulfillment_failed", nil)
	}
}

// Allocate 实现外部供货取码协议 v1。
func (h *Handler) Allocate(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	token, found := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !found || token == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16*1024)
	var request domain.Request
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	code, err := h.service.Allocate(c.Request.Context(), token, c.GetHeader("Idempotency-Key"), request)
	protocolResponse(c, gin.H{"code": code}, err)
}

// Stock 使用同一凭证查询可用库存，不消费卡密。
func (h *Handler) Stock(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	token, found := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !found || token == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	if c.Query("catalog") == "1" && c.Query("sku") == "" {
		skus, err := h.service.Catalog(c.Request.Context(), token)
		protocolResponse(c, gin.H{"skus": skus}, err)
		return
	}
	available, err := h.service.Stock(c.Request.Context(), token, c.Query("sku"))
	protocolResponse(c, gin.H{"sku": c.Query("sku"), "available": available}, err)
}

func protocolResponse(c *gin.Context, data gin.H, err error) {
	switch {
	case err == nil:
		c.JSON(http.StatusOK, gin.H{"data": data})
	case errors.Is(err, domain.ErrUnauthorized):
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
	case errors.Is(err, domain.ErrForbidden):
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
	case errors.Is(err, domain.ErrInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
	case errors.Is(err, domain.ErrOutOfStock):
		c.JSON(http.StatusConflict, gin.H{"error": "stock_unavailable"})
	case errors.Is(err, domain.ErrConflict):
		c.JSON(http.StatusConflict, gin.H{"error": "idempotency_conflict"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "allocation_failed"})
	}
}
