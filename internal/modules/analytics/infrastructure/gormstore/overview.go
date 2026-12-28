package gormstore

import (
	"context"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/modules/analytics/contract"
	"github.com/dujiao-next/internal/modules/analytics/domain"
	"github.com/dujiao-next/internal/persistence/gormutil"

	"gorm.io/gorm"
)

func (s *Store) Overview(ctx context.Context, start, end time.Time, locale string) (contract.Overview, error) {
	db := s.db.WithContext(ctx)
	from, until := start.Format(time.DateOnly), end.In(start.Location()).Format(time.DateOnly)
	result := contract.Overview{
		Trend: []contract.Day{}, Products: []contract.Product{}, Articles: []contract.Article{},
		Sources: []contract.Dimension{}, Devices: []contract.Dimension{}, Countries: []contract.Dimension{}, Regions: []contract.Dimension{}, Cities: []contract.Dimension{},
	}
	if err := db.Model(&domain.Counter{}).Select(`
		date,
		SUM(CASE WHEN metric = 'page_view' THEN total ELSE 0 END) AS pv,
		SUM(CASE WHEN metric = 'uv' THEN total ELSE 0 END) AS uv,
		SUM(CASE WHEN metric = 'product_impression' THEN total ELSE 0 END) AS product_impressions,
		SUM(CASE WHEN metric = 'product_click' THEN total ELSE 0 END) AS product_clicks,
		SUM(CASE WHEN metric = 'article_view' THEN total ELSE 0 END) AS article_views,
		SUM(CASE WHEN metric = 'read_time' THEN total ELSE 0 END) AS read_seconds,
		SUM(CASE WHEN metric = 'ad_request' THEN total ELSE 0 END) AS ad_requests,
		SUM(CASE WHEN metric = 'ad_visible' THEN total ELSE 0 END) AS ad_visible`).
		Where("date >= ? AND date < ?", from, until).
		Group("date").Order("date").Scan(&result.Trend).Error; err != nil {
		return contract.Overview{}, err
	}

	var dimensions []struct {
		Metric string
		Label  string
		Total  int64
	}
	if err := db.Model(&domain.Counter{}).Select("metric, label, SUM(total) AS total").
		Where("date >= ? AND date < ? AND metric IN ('source', 'device', 'country','region','city')", from, until).
		Group("metric, label").Order("total DESC, label").Scan(&dimensions).Error; err != nil {
		return contract.Overview{}, err
	}
	for _, row := range dimensions {
		d := contract.Dimension{Key: row.Label, Count: row.Total}
		switch row.Metric {
		case "source":
			result.Sources = append(result.Sources, d)
		case "device":
			result.Devices = append(result.Devices, d)
		case "region":
			result.Regions = append(result.Regions, d)
		case "city":
			result.Cities = append(result.Cities, d)
		case "country":
			result.Countries = append(result.Countries, d)
		}
	}

	// Aggregate before joining so PostgreSQL never groups by a JSON column.
	articles := db.Model(&domain.Counter{}).Select(`
		target_id,
		SUM(CASE WHEN metric = 'article_view' THEN total ELSE 0 END) AS views,
		SUM(CASE WHEN metric = 'read_time' THEN total ELSE 0 END) AS read_seconds`).
		Where("date >= ? AND date < ? AND metric IN ('article_view', 'read_time')", from, until).
		Group("target_id")
	if err := db.Table("(?) AS stats", articles).
		Select("stats.target_id AS id, stats.views, stats.read_seconds, " + titleExpr(db, "posts", locale) + " AS title").
		Joins("LEFT JOIN posts ON posts.id = stats.target_id AND posts.deleted_at IS NULL").
		Order("stats.views DESC, stats.read_seconds DESC, stats.target_id").Scan(&result.Articles).Error; err != nil {
		return contract.Overview{}, err
	}

	products := db.Model(&domain.Counter{}).Select("target_id, metric, total").
		Where("date >= ? AND date < ? AND metric IN ('product_impression', 'product_click')", from, until)
	// Each placed order counts once per product, even across SKUs and split deliveries.
	orders := db.Table("order_items AS item").
		Select("item.product_id AS target_id, 'order' AS metric, COUNT(DISTINCT root.id) AS total").
		Joins("JOIN orders AS o ON o.id = item.order_id").
		Joins("JOIN orders AS root ON root.id = COALESCE(o.parent_id, o.id)").
		Where("item.deleted_at IS NULL AND o.deleted_at IS NULL AND root.deleted_at IS NULL").
		Where("o.reseller_id IS NULL AND root.reseller_id IS NULL").
		Group("item.product_id")
	if gormutil.DialectName(db) == "sqlite" {
		orders = orders.Where("datetime(root.created_at) >= datetime(?) AND datetime(root.created_at) < datetime(?)",
			start.Format(time.RFC3339Nano), end.Format(time.RFC3339Nano))
	} else {
		orders = orders.Where("root.created_at >= ? AND root.created_at < ?", start, end)
	}
	stats := db.Table("(? UNION ALL ?) AS totals", products, orders).Select(`
		target_id,
		SUM(CASE WHEN metric = 'product_impression' THEN total ELSE 0 END) AS impressions,
		SUM(CASE WHEN metric = 'product_click' THEN total ELSE 0 END) AS clicks,
		SUM(CASE WHEN metric = 'order' THEN total ELSE 0 END) AS orders`).Group("target_id")
	if err := db.Table("(?) AS stats", stats).
		Select("stats.target_id AS id, stats.impressions, stats.clicks, stats.orders, " + titleExpr(db, "products", locale) + " AS title").
		Joins("LEFT JOIN products ON products.id = stats.target_id AND products.deleted_at IS NULL").
		Order("stats.impressions DESC, stats.clicks DESC, stats.orders DESC, stats.target_id").
		Scan(&result.Products).Error; err != nil {
		return contract.Overview{}, err
	}
	report, err := adReport(db, from, until)
	result.Adsense = report
	return result, err
}

func titleExpr(db *gorm.DB, table, locale string) string {
	// Only constants enter the JSON path, never the caller's language string.
	var fields []string
	for _, key := range constants.SupportedLocales {
		expr := "NULLIF(TRIM(" + gormutil.JSONTextExpr(db, table+".title_json", key) + "), '')"
		if key == locale {
			fields = append([]string{expr}, fields...)
		} else {
			fields = append(fields, expr)
		}
	}
	return "COALESCE(" + strings.Join(fields, ", ") + ", '')"
}
