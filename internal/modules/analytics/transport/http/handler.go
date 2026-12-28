package analyticshttp

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/dujiao-next/internal/i18n"
	"github.com/dujiao-next/internal/modules/analytics/application"
	"github.com/dujiao-next/internal/modules/analytics/contract"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/dujiao-next/internal/shared/visitorgeo"

	"github.com/gin-gonic/gin"
)

type Handler struct{ service *application.Service }

func RegisterPublicRoutes(public gin.IRoutes, s *application.Service, guards ...gin.HandlerFunc) {
	h := Handler{s}
	public.POST("/analytics/events", append(guards, h.record)...)
}

func RegisterAdminRoutes(admin gin.IRoutes, s *application.Service) {
	h := Handler{s}
	admin.GET("/analytics/overview", h.overview)
	admin.POST("/analytics/adsense/import", h.importAds)
}

var sameOrigin = http.NewCrossOriginProtection()

func (h Handler) record(c *gin.Context) {
	if c.GetHeader("DNT") == "1" || c.GetHeader("Sec-GPC") == "1" {
		c.Status(http.StatusNoContent)
		return
	}
	var b contract.Batch
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if c.ContentType() != "application/json" || sameOrigin.Check(c.Request) != nil ||
		decoder.Decode(&b) != nil || decoder.Decode(new(any)) != io.EOF {
		invalid(c, "error.bad_request")
		return
	}
	// Only use the edge hint for requests forwarded by a configured trusted proxy.
	loc := visitorgeo.Read(c)
	b.Country, b.Region, b.RegionCode, b.City = loc.Country, loc.Region, loc.RegionCode, loc.City
	if err := h.service.Record(c.Request.Context(), b); err != nil {
		if errors.Is(err, application.ErrInvalid) {
			invalid(c, "error.bad_request")
			return
		}
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h Handler) overview(c *gin.Context) {
	days, err := strconv.Atoi(c.DefaultQuery("days", "7"))
	if err != nil {
		invalid(c, "error.bad_request")
		return
	}
	data, err := h.service.Overview(c.Request.Context(), days, i18n.ResolveLocale(c))
	if errors.Is(err, application.ErrInvalid) {
		invalid(c, "error.bad_request")
		return
	}
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.dashboard_fetch_failed", err)
		return
	}
	response.Success(c, data)
}

func (h Handler) importAds(c *gin.Context) {
	const maxFile = 1 << 20
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxFile+8192)
	if err := c.Request.ParseMultipartForm(maxFile); err != nil {
		invalid(c, "error.analytics_csv")
		return
	}
	form := c.Request.MultipartForm
	defer form.RemoveAll()
	if len(form.File["file"]) != 1 || form.File["file"][0].Size > maxFile || len(form.Value["currency"]) != 1 {
		invalid(c, "error.analytics_csv")
		return
	}
	f, err := form.File["file"][0].Open()
	if err != nil {
		invalid(c, "error.analytics_csv")
		return
	}
	defer f.Close()
	count, err := h.service.ImportAds(c.Request.Context(), f, form.Value["currency"][0])
	switch {
	case errors.Is(err, contract.ErrCurrencyMismatch):
		invalid(c, "error.analytics_currency")
	case errors.Is(err, application.ErrInvalid):
		invalid(c, "error.analytics_csv")
	case err != nil:
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
	default:
		response.Success(c, gin.H{"imported": count})
	}
}

func invalid(c *gin.Context, key string) { ginutil.RespondError(c, response.CodeBadRequest, key, nil) }
