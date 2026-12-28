package gormstore

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dujiao-next/internal/modules/analytics/contract"
	"github.com/dujiao-next/internal/modules/analytics/domain"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setup(t *testing.T) (*Store, time.Time) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { pool.Close() })
	if err := db.AutoMigrate(&domain.Counter{}, &domain.Marker{}, &domain.AdAccount{}, &domain.AdDay{}); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"CREATE TABLE products(id INTEGER PRIMARY KEY, title_json JSON, is_active BOOLEAN, deleted_at DATETIME)",
		"CREATE TABLE posts(id INTEGER PRIMARY KEY, title_json JSON, type TEXT, is_published BOOLEAN, deleted_at DATETIME)",
		"CREATE TABLE orders(id INTEGER PRIMARY KEY, parent_id INTEGER, created_at DATETIME, reseller_id INTEGER, deleted_at DATETIME)",
		"CREATE TABLE order_items(order_id INTEGER, product_id INTEGER, deleted_at DATETIME)",
		`INSERT INTO products VALUES (1,'{"zh-CN":"书","en-US":"Book"}',true,NULL), (2,'{}',false,NULL), (3,'{}',true,CURRENT_TIMESTAMP)`,
		`INSERT INTO posts VALUES (2,'{"zh-CN":"文章","en-US":""}','blog',true,NULL), (3,'{}','notice',true,NULL), (4,'{}','blog',false,NULL)`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	return New(db), time.Date(2026, 7, 2, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
}

func TestDailyCountersAndDeduplication(t *testing.T) {
	store, start := setup(t)
	ctx := t.Context()
	batch := contract.Batch{VisitorID: "hash", Source: "direct", Country: "CN", Region: "Guangdong", RegionCode: "GD", City: "Shenzhen", Device: "mobile", Events: []contract.Event{
		{ID: "a", Type: "page_view"}, {ID: "a", Type: "page_view"},
		{ID: "b", Type: "product_click", TargetID: 1}, {ID: "c", Type: "product_impression", TargetID: 1},
		{ID: "d", Type: "article_view", TargetID: 2}, {ID: "e", Type: "read_time", TargetID: 2, Seconds: 9},
		{ID: "f", Type: "ad_request", TargetID: 2}, {ID: "g", Type: "ad_visible", TargetID: 2},
		{ID: "h", Type: "article_view", TargetID: 3}, {ID: "i", Type: "article_view", TargetID: 4},
		{ID: "j", Type: "product_click", TargetID: 2}, {ID: "k", Type: "product_click", TargetID: 3},
		{ID: "l", Type: "ad_request", TargetID: 100},
	}}
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if err := store.Record(ctx, start, batch); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	batch.Events = []contract.Event{{ID: "a", Type: "page_view"}, {ID: "m", Type: "page_view"}, {ID: "n", Type: "page_view"}}
	if err := store.Record(ctx, start, batch); err != nil {
		t.Fatal(err)
	}
	batch.Events = append(batch.Events, contract.Event{ID: "o", Type: "page_view"})
	if err := store.Record(ctx, start.AddDate(0, 0, 1), batch); err != nil {
		t.Fatal(err)
	}
	if err := store.Record(ctx, start.AddDate(0, 0, 2), contract.Batch{VisitorID: "hash", Events: []contract.Event{{ID: "p", Type: "page_view"}}}); err != nil {
		t.Fatal(err)
	}
	var old int64
	if err := store.db.Model(&domain.Marker{}).Where("date = ?", start.Format(time.DateOnly)).Count(&old).Error; err != nil || old != 0 {
		t.Fatalf("stale tokens %d: %v", old, err)
	}
	got, err := store.Overview(ctx, start, start.AddDate(0, 0, 2), "en-US")
	if err != nil {
		t.Fatal(err)
	}
	want := []contract.Day{
		{Date: "2026-07-02", PV: 3, UV: 1, ProductImpressions: 1, ProductClicks: 1, ArticleViews: 1, ReadSeconds: 9, AdRequests: 1, AdVisible: 1},
		{Date: "2026-07-03", PV: 1, UV: 1},
	}
	if !slices.Equal(got.Trend, want) || !slices.Equal(got.Products, []contract.Product{{ID: 1, Title: "Book", Impressions: 1, Clicks: 1}}) ||
		!slices.Equal(got.Articles, []contract.Article{{ID: 2, Title: "文章", Views: 1, ReadSeconds: 9}}) ||
		!slices.Equal(got.Sources, []contract.Dimension{{Key: "direct", Count: 4}}) ||
		!slices.Equal(got.Devices, []contract.Dimension{{Key: "mobile", Count: 4}}) ||
		!slices.Equal(got.Regions, []contract.Dimension{{Key: "CN|GD|Guangdong", Count: 4}}) || !slices.Equal(got.Cities, []contract.Dimension{{Key: "CN|GD|Guangdong|Shenzhen", Count: 4}}) ||
		!slices.Equal(got.Countries, []contract.Dimension{{Key: "CN", Count: 4}}) || got.Adsense.Connected {
		t.Fatalf("unexpected overview: %+v", got)
	}
}

func TestRecordRollsBackDeduplicationOnFailure(t *testing.T) {
	store, start := setup(t)
	if err := store.db.Exec("CREATE TRIGGER fail BEFORE INSERT ON analytics_counters BEGIN SELECT RAISE(ABORT, 'test'); END").Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Record(t.Context(), start, contract.Batch{VisitorID: "hash", Events: []contract.Event{{ID: "event", Type: "page_view"}}}); err == nil {
		t.Fatal("expected counter failure")
	}
	var n int64
	if err := store.db.Model(&domain.Marker{}).Count(&n).Error; err != nil || n != 0 {
		t.Fatalf("markers after rollback %d: %v", n, err)
	}
}

func TestOrdersUseRootTimeAndCountProductsOncePerMainSiteOrder(t *testing.T) {
	store, start := setup(t)
	end := start.AddDate(0, 0, 1)
	if err := store.db.Exec(`INSERT INTO orders VALUES
		(1,NULL,?,NULL,NULL),(2,1,?,NULL,NULL),(3,1,?,NULL,NULL),
		(4,NULL,?,NULL,NULL),(5,NULL,?,NULL,NULL),(6,NULL,?,17,NULL),
		(7,NULL,?,NULL,CURRENT_TIMESTAMP),(8,7,?,NULL,NULL),(9,6,?,NULL,NULL),
		(10,NULL,?,NULL,NULL),(11,NULL,?,NULL,NULL)`,
		start.UTC(), end.UTC(), end.UTC(), end.UTC(), start.Add(-time.Second).UTC(), start.UTC(),
		start.UTC(), start.UTC(), start.UTC(), start.UTC(), start.UTC()).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.db.Exec(`INSERT INTO order_items VALUES
		(2,1,NULL),(3,1,NULL),(3,1,NULL),(4,1,NULL),(5,1,NULL),(6,1,NULL),
		(7,1,NULL),(8,1,NULL),(9,1,NULL),(10,1,CURRENT_TIMESTAMP),(11,1,NULL)`).Error; err != nil {
		t.Fatal(err)
	}
	got, err := store.Overview(t.Context(), start, end, "zh-TW")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Products, []contract.Product{{ID: 1, Title: "书", Orders: 2}}) {
		t.Fatalf("unexpected orders %+v", got.Products)
	}
}

func TestAdsImportUpsertsAndRejectsMixedCurrency(t *testing.T) {
	store, start := setup(t)
	ctx := t.Context()
	rows := []contract.AdDay{
		{Date: "2026-07-02", Currency: "CNY", Impressions: 4, Revenue: 0.000001},
		{Date: "2026-07-03", Currency: "CNY", Impressions: 2, Revenue: 3.2},
		{Date: "2026-07-04", Currency: "CNY", Impressions: 5, Revenue: 25},
	}
	if err := store.ImportAds(ctx, rows); err != nil {
		t.Fatal(err)
	}
	rows[1].Revenue = 1.1
	if err := store.ImportAds(ctx, rows[1:2]); err != nil {
		t.Fatal(err)
	}
	bad := contract.AdDay{Date: "2026-07-02", Currency: "USD", Revenue: 1}
	for _, batch := range [][]contract.AdDay{{bad}, {rows[1], bad}} {
		if err := store.ImportAds(ctx, batch); !errors.Is(err, contract.ErrCurrencyMismatch) {
			t.Fatalf("mixed currency accepted: %v", err)
		}
	}
	got, err := store.Overview(ctx, start, start.AddDate(0, 0, 2), "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	r := got.Adsense
	if !r.Connected || r.Currency != "CNY" || r.AsOf != "2026-07-04" || r.Impressions != 6 || r.Revenue != 1.100001 || !slices.Equal(r.Daily, rows[:2]) {
		t.Fatalf("unexpected report %+v", r)
	}
	got, err = store.Overview(ctx, start.AddDate(0, 0, -1), start, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	r = got.Adsense
	if !r.Connected || r.Currency != "CNY" || r.AsOf != "2026-07-04" || len(r.Daily) != 0 || r.Impressions != 0 || r.Revenue != 0 {
		t.Fatalf("empty interval lost import status %+v", r)
	}
}
