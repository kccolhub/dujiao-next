package container

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"testing"

	"github.com/dujiao-next/internal/constants"
	carddomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	externalapp "github.com/dujiao-next/internal/modules/externalfulfillment/application"
	"github.com/dujiao-next/internal/modules/externalfulfillment/domain"
	externalstore "github.com/dujiao-next/internal/modules/externalfulfillment/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestExternalFulfillmentSharesInventoryAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	db, err := gorm.Open(sqlite.Open("file:external_fulfillment_test?mode=memory&cache=shared"), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&categorydomain.Category{}, &productdomain.Product{}, &productdomain.ProductSKU{},
		&carddomain.Batch{}, &carddomain.Secret{}, &domain.Credential{}, &domain.Allocation{}))

	product := productdomain.Product{Slug: "test-apple", TitleJSON: jsonmap.JSON{"zh-CN": "TEST"}, IsActive: true, FulfillmentType: constants.FulfillmentTypeAuto}
	require.NoError(t, db.Create(&product).Error)
	sku := productdomain.ProductSKU{ProductID: product.ID, SKUCode: "APPLE-TEST", IsActive: true,
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("3.71")),
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("4.29"))}
	require.NoError(t, db.Create(&sku).Error)
	skuValue := strconv.FormatUint(uint64(sku.ID), 10)
	for _, code := range []string{"TEST-ONE", "TEST-TWO", "TEST-THREE"} {
		require.NoError(t, db.Create(&carddomain.Secret{ProductID: product.ID, SKUID: sku.ID, Secret: code, Status: carddomain.StatusAvailable}).Error)
	}
	require.NoError(t, db.Create(&carddomain.Secret{ProductID: product.ID, SKUID: sku.ID, Secret: "OTHER-ORDER-RESERVED", Status: carddomain.StatusReserved}).Error)
	service := externalapp.New(externalstore.New(db, consumeExternalCard, countExternalStock, describeExternalSKU))
	settings := externalapp.Settings{Name: "Xianyu", SKUs: skuValue, Enabled: true}
	issued, err := service.Create(ctx, settings)
	require.NoError(t, err)
	require.NotEmpty(t, issued.Token)
	serialized, err := json.Marshal(issued.Credential)
	require.NoError(t, err)
	require.NotContains(t, string(serialized), issued.Token)
	require.NotContains(t, string(serialized), "TokenHash")
	stock, err := service.Stock(ctx, issued.Token, skuValue)
	require.NoError(t, err)
	require.EqualValues(t, 3, stock)
	catalog, err := service.Catalog(ctx, issued.Token)
	require.NoError(t, err)
	require.Len(t, catalog, 1)
	require.Equal(t, skuValue, catalog[0].SKU)
	require.Equal(t, "APPLE-TEST", catalog[0].SKUCode)
	require.EqualValues(t, 3, catalog[0].Available)
	_, err = service.Catalog(ctx, "invalid")
	require.ErrorIs(t, err, domain.ErrUnauthorized)

	_, err = service.Stock(ctx, issued.Token, "999")
	require.ErrorIs(t, err, domain.ErrForbidden)
	otherSKU := productdomain.ProductSKU{ProductID: product.ID, SKUCode: "OTHER-TEST", IsActive: true}
	require.NoError(t, db.Create(&otherSKU).Error)
	otherSKUValue := strconv.FormatUint(uint64(otherSKU.ID), 10)
	request := domain.Request{SKU: skuValue}
	key := "external-order-333-unit-1"

	// A failed snapshot write must roll back both the card and the idempotency key.
	require.NoError(t, db.Exec(`CREATE TRIGGER fail_price_write BEFORE UPDATE OF cost_price, paid_amount
	ON external_fulfillment_allocations BEGIN SELECT RAISE(ABORT, 'snapshot failure'); END`).Error)
	failedCode, err := service.Allocate(ctx, issued.Token, key, request)
	require.ErrorContains(t, err, "snapshot failure")
	require.Empty(t, failedCode)
	stock, err = service.Stock(ctx, issued.Token, skuValue)
	require.NoError(t, err)
	require.EqualValues(t, 3, stock)
	require.NoError(t, db.Exec("DROP TRIGGER fail_price_write").Error)

	// 多次并发重试同一个订单单元，只消费一张卡。
	var wg sync.WaitGroup
	codes := make([]string, 4)
	errs := make([]error, 4)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i], errs[i] = service.Allocate(ctx, issued.Token, key, request)
		}(i)
	}
	wg.Wait()
	for i := range codes {
		require.NoError(t, errs[i])
		require.Equal(t, "TEST-ONE", codes[i])
	}
	// Price edits and token rotation cannot rewrite a committed allocation.
	require.NoError(t, db.Model(&sku).Updates(map[string]any{"cost_price_amount": "0.00", "price_amount": "9.53"}).Error)
	rotated, err := service.Rotate(ctx, issued.Credential.ID)
	require.NoError(t, err)
	_, err = service.Allocate(ctx, issued.Token, key, request)
	require.ErrorIs(t, err, domain.ErrUnauthorized)
	code, err := service.Allocate(ctx, rotated.Token, key, request)
	require.NoError(t, err)
	require.Equal(t, "TEST-ONE", code)
	changed := domain.Request{SKU: otherSKUValue}
	_, err = service.Allocate(ctx, rotated.Token, key, changed)
	require.ErrorIs(t, err, domain.ErrForbidden)
	settings.SKUs += "," + otherSKUValue
	_, err = service.Update(ctx, issued.Credential.ID, settings)
	require.NoError(t, err)
	_, err = service.Allocate(ctx, rotated.Token, key, changed)
	require.ErrorIs(t, err, domain.ErrConflict)
	otherApp, err := service.Create(ctx, settings)
	require.NoError(t, err)
	_, err = service.Allocate(ctx, otherApp.Token, key, request)
	require.ErrorIs(t, err, domain.ErrConflict)
	for unit := 2; unit <= 4; unit++ {
		unitKey := "external-order-333-unit-" + strconv.Itoa(unit)
		_, err = service.Allocate(ctx, rotated.Token, unitKey, request)
		if unit == 4 {
			require.True(t, errors.Is(err, domain.ErrOutOfStock), "%v", err)
		} else {
			require.NoError(t, err)
		}
	}
	var snapshots []domain.Allocation
	require.NoError(t, db.Order("id").Find(&snapshots).Error)
	require.Len(t, snapshots, 3)
	for idx, row := range snapshots {
		require.NotNil(t, row.CostPrice)
		require.NotNil(t, row.PaidAmount)
		if idx == 0 {
			require.Equal(t, "3.71", row.CostPrice.String())
			require.Equal(t, "4.29", row.PaidAmount.String())
		} else {
			require.Equal(t, "0.00", row.CostPrice.String())
			require.Equal(t, "9.53", row.PaidAmount.String())
		}
	}
	var used, reserved, allocations int64
	require.NoError(t, db.Model(&carddomain.Secret{}).Where("status = ?", carddomain.StatusUsed).Count(&used).Error)
	require.NoError(t, db.Model(&carddomain.Secret{}).Where("status = ?", carddomain.StatusReserved).Count(&reserved).Error)
	require.NoError(t, db.Model(&domain.Allocation{}).Count(&allocations).Error)
	require.EqualValues(t, 3, used)
	require.EqualValues(t, 1, reserved)
	require.EqualValues(t, 3, allocations)
	stock, err = service.Stock(ctx, rotated.Token, skuValue)
	require.NoError(t, err)
	require.Zero(t, stock)
	settings.Enabled = false
	_, err = service.Update(ctx, issued.Credential.ID, settings)
	require.NoError(t, err)
	_, err = service.Allocate(ctx, rotated.Token, key, request)
	require.ErrorIs(t, err, domain.ErrUnauthorized)
}
