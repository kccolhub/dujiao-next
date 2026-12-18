package container

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	"github.com/glebarez/sqlite"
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
	sku := productdomain.ProductSKU{ProductID: product.ID, SKUCode: "APPLE-TEST", IsActive: true}
	require.NoError(t, db.Create(&sku).Error)
	skuValue := strconv.FormatUint(uint64(sku.ID), 10)
	for _, code := range []string{"TEST-ONE", "TEST-TWO", "TEST-THREE"} {
		require.NoError(t, db.Create(&carddomain.Secret{ProductID: product.ID, SKUID: sku.ID, Secret: code, Status: carddomain.StatusAvailable}).Error)
	}
	require.NoError(t, db.Create(&carddomain.Secret{ProductID: product.ID, SKUID: sku.ID, Secret: "OTHER-ORDER-RESERVED", Status: carddomain.StatusReserved}).Error)
	service := externalapp.New(externalstore.New(db, consumeExternalCard, countExternalStock))
	settings := externalapp.Settings{Name: "Xianyu", Accounts: "123,456", SKUs: skuValue, Enabled: true}
	issued, err := service.Create(ctx, settings)
	require.NoError(t, err)
	require.NotEmpty(t, issued.Token)
	serialized, err := json.Marshal(issued.Credential)
	require.NoError(t, err)
	require.NotContains(t, string(serialized), issued.Token)
	require.NotContains(t, string(serialized), "TokenHash")
	stock, err := service.Stock(ctx, issued.Token, "123", skuValue)
	require.NoError(t, err)
	require.EqualValues(t, 3, stock)
	_, err = service.Stock(ctx, issued.Token, "999", skuValue)
	require.ErrorIs(t, err, domain.ErrForbidden)
	key := func(r domain.Request) string {
		value, _ := json.Marshal([]any{r.Channel, r.AccountID, r.OrderID, r.UnitIndex})
		digest := sha256.Sum256(value)
		return hex.EncodeToString(digest[:])
	}
	request := domain.Request{Channel: "xianyu", AccountID: "123", OrderID: "333", ItemID: "222", SKU: skuValue, UnitIndex: 1}

	// 并发提交同一个订单单元，只消费一张卡。
	var wg sync.WaitGroup
	codes := make([]string, 4)
	errs := make([]error, 4)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i], errs[i] = service.Allocate(ctx, issued.Token, key(request), request)
		}(i)
	}
	wg.Wait()
	for i := range codes {
		require.NoError(t, errs[i])
		require.Equal(t, "TEST-ONE", codes[i])
	}
	rotated, err := service.Rotate(ctx, issued.Credential.ID)
	require.NoError(t, err)
	_, err = service.Allocate(ctx, issued.Token, key(request), request)
	require.ErrorIs(t, err, domain.ErrUnauthorized)
	code, err := service.Allocate(ctx, rotated.Token, key(request), request)
	require.NoError(t, err)
	require.Equal(t, "TEST-ONE", code)
	changed := request
	changed.ItemID = "999"
	_, err = service.Allocate(ctx, rotated.Token, key(changed), changed)
	require.ErrorIs(t, err, domain.ErrConflict)
	changed.AccountID = "999"
	_, err = service.Allocate(ctx, rotated.Token, key(changed), changed)
	require.ErrorIs(t, err, domain.ErrForbidden)
	for unit := 2; unit <= 4; unit++ {
		request.UnitIndex = unit
		_, err = service.Allocate(ctx, rotated.Token, key(request), request)
		if unit == 4 {
			require.True(t, errors.Is(err, domain.ErrOutOfStock), "%v", err)
		} else {
			require.NoError(t, err)
		}
	}
	var used, reserved, allocations int64
	require.NoError(t, db.Model(&carddomain.Secret{}).Where("status = ?", carddomain.StatusUsed).Count(&used).Error)
	require.NoError(t, db.Model(&carddomain.Secret{}).Where("status = ?", carddomain.StatusReserved).Count(&reserved).Error)
	require.NoError(t, db.Model(&domain.Allocation{}).Count(&allocations).Error)
	require.EqualValues(t, 3, used)
	require.EqualValues(t, 1, reserved)
	require.EqualValues(t, 3, allocations)
	stock, err = service.Stock(ctx, rotated.Token, "123", skuValue)
	require.NoError(t, err)
	require.Zero(t, stock)
	settings.Enabled = false
	_, err = service.Update(ctx, issued.Credential.ID, settings)
	require.NoError(t, err)
	request.UnitIndex = 1
	_, err = service.Allocate(ctx, rotated.Token, key(request), request)
	require.ErrorIs(t, err, domain.ErrUnauthorized)
}
