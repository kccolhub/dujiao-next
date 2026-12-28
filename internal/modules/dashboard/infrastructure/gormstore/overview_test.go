package gormstore

import (
	"strconv"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	dashboard "github.com/dujiao-next/internal/modules/dashboard/contract"
	external "github.com/dujiao-next/internal/modules/externalfulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func TestGetOverviewUsesOrderCreationWindowForPaidGMV(t *testing.T) {
	repo, db := setupDashboardRepositoryTest(t)
	now := time.Now().UTC().Truncate(time.Second)

	paidOutsideWindow := now.Add(24 * time.Hour)
	inWindowOrder := &orderdomain.Order{
		OrderNo:        "DJ-GMV-IN-WINDOW",
		UserID:         1,
		Status:         constants.OrderStatusPaid,
		Currency:       "CNY",
		OriginalAmount: money.FromDecimal(decimal.NewFromInt(100)),
		DiscountAmount: money.FromDecimal(decimal.Zero),
		TotalAmount:    money.FromDecimal(decimal.NewFromInt(100)),
		CreatedAt:      now,
		PaidAt:         &paidOutsideWindow,
	}
	if err := db.Create(inWindowOrder).Error; err != nil {
		t.Fatalf("create in-window order failed: %v", err)
	}

	paidInsideWindow := now
	outOfWindowOrder := &orderdomain.Order{
		OrderNo:        "DJ-GMV-OUT-WINDOW",
		UserID:         1,
		Status:         constants.OrderStatusPaid,
		Currency:       "CNY",
		OriginalAmount: money.FromDecimal(decimal.NewFromInt(60)),
		DiscountAmount: money.FromDecimal(decimal.Zero),
		TotalAmount:    money.FromDecimal(decimal.NewFromInt(60)),
		CreatedAt:      now.Add(-48 * time.Hour),
		PaidAt:         &paidInsideWindow,
	}
	if err := db.Create(outOfWindowOrder).Error; err != nil {
		t.Fatalf("create out-of-window order failed: %v", err)
	}

	deletedAt := now.Add(time.Minute)
	deletedInWindowOrder := &orderdomain.Order{
		OrderNo:        "DJ-GMV-DELETED-IN-WINDOW",
		UserID:         1,
		Status:         constants.OrderStatusPaid,
		Currency:       "CNY",
		OriginalAmount: money.FromDecimal(decimal.NewFromInt(999)),
		DiscountAmount: money.FromDecimal(decimal.Zero),
		TotalAmount:    money.FromDecimal(decimal.NewFromInt(999)),
		CreatedAt:      now,
		PaidAt:         &paidInsideWindow,
		DeletedAt:      &deletedAt,
	}
	if err := db.Create(deletedInWindowOrder).Error; err != nil {
		t.Fatalf("create deleted in-window order failed: %v", err)
	}

	overview, err := repo.GetOverview(now.Add(-time.Hour), now.Add(time.Hour))
	if err != nil {
		t.Fatalf("get overview failed: %v", err)
	}
	if overview.GMVPaid != 100 {
		t.Fatalf("gmv paid want 100 got %.2f", overview.GMVPaid)
	}
}

func TestExternalFulfillmentUsesSuccessfulAllocationsInLocalWindow(t *testing.T) {
	repo, db := setupDashboardRepositoryTest(t)
	require.NoError(t, db.AutoMigrate(&external.Credential{}, &external.Allocation{}))
	app := external.Credential{Name: "Test supplier", TokenHash: "not-for-reports", SKUs: "1", Enabled: false}
	require.NoError(t, db.Create(&app).Error)
	category := createDashboardCategory(t, db, "supply")
	product := productdomain.Product{CategoryID: category.ID, Slug: "sample", TitleJSON: jsonmap.JSON{"zh-CN": "测试商品"}}
	require.NoError(t, db.Create(&product).Error)
	sku := productdomain.ProductSKU{ProductID: product.ID, SKUCode: "SKU-A"}
	require.NoError(t, db.Create(&sku).Error)
	skuID := strconv.Itoa(int(sku.ID))

	zone, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	start := time.Date(2026, 1, 4, 23, 30, 0, 0, zone)
	end := start.Add(time.Hour)
	cost := money.FromDecimal(decimal.RequireFromString("1.35"))
	paid := money.FromDecimal(decimal.RequireFromString("2.55"))
	insert := func(id uint, at time.Time, credentialID uint, sku, code string) {
		t.Helper()
		row := external.Allocation{CredentialID: credentialID, IdempotencyKey: "unit-" + strconv.Itoa(int(id)), Request: external.Request{SKU: sku}, CreatedAt: at.UTC(), Code: code}
		if credentialID == app.ID {
			row.CostPrice, row.PaidAmount = &cost, &paid
		}
		if id != 0 {
			row.CardSecretID = &id
		}
		require.NoError(t, db.Create(&row).Error)
	}
	insert(1, start.Add(-time.Second), app.ID, skuID, "outside")
	insert(2, start, app.ID, skuID, "one")
	insert(3, start.Add(time.Minute), app.ID, skuID, "two")
	insert(4, start.Add(30*time.Minute), app.ID, skuID, "three")
	insert(5, end, app.ID, skuID, "outside")
	insert(0, start, app.ID, skuID, "incomplete")
	insert(6, start, app.ID, skuID, "")
	// Missing application and SKU records must not remove historical deliveries.
	insert(7, start, 999, "OLD", "legacy")
	// A price change during the same day must not re-price earlier allocations.
	newPrice := money.FromDecimal(decimal.RequireFromString("3.00"))
	otherCard := uint(8)
	require.NoError(t, db.Create(&external.Allocation{CredentialID: app.ID, IdempotencyKey: "unit-8", CardSecretID: &otherCard, Code: "eight", CreatedAt: start.UTC(), Request: external.Request{SKU: skuID}, CostPrice: &cost, PaidAmount: &newPrice}).Error)
	require.NoError(t, db.Model(&sku).Updates(map[string]any{"price_amount": "17.12", "cost_price_amount": "13.19"}).Error)

	apps, err := repo.ListSupplyApplications()
	require.NoError(t, err)
	require.Equal(t, []dashboard.SupplyApplication{{ID: app.ID, Name: app.Name}}, apps)
	rows, err := repo.GetExternalFulfillment(start, end)
	require.NoError(t, err)
	first := dashboard.ExternalFulfillmentRow{Day: "2026-01-04", CredentialID: app.ID, Application: app.Name, SKU: skuID, SKUCode: sku.SKUCode, ProductName: "测试商品", Count: 2, CostPrice: &cost, PaidAmount: &paid}
	second := first
	second.Day, second.Count = "2026-01-05", 1
	repriced := first
	repriced.PaidAmount, repriced.Count = &newPrice, 1
	require.ElementsMatch(t, []dashboard.ExternalFulfillmentRow{first, second, repriced, {Day: "2026-01-04", CredentialID: 999, SKU: "OLD", Count: 1}}, rows)
}
