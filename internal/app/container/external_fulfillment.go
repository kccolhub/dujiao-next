package container

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	cardsecretstore "github.com/dujiao-next/internal/modules/cardsecret/infrastructure/gormstore"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	"github.com/dujiao-next/internal/modules/externalfulfillment/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// externalSKU checks that the SKU is active and uses local automatic fulfillment.
func externalSKU(tx *gorm.DB, sku string, lockPrice bool) (*productdomain.ProductSKU, error) {
	id, err := strconv.ParseUint(sku, 10, 32)
	if err != nil {
		return nil, domain.ErrInvalid
	}
	skuDB := tx
	if lockPrice {
		// A concurrent SKU price update must not race the allocation snapshot.
		skuDB = tx.Clauses(clause.Locking{Strength: "SHARE"})
	}
	item, err := productstore.NewSKUStore(skuDB).GetByID(uint(id))
	if err != nil {
		return nil, err
	}
	if item == nil || !item.IsActive {
		return nil, domain.ErrOutOfStock
	}
	product, err := productstore.NewProductStore(tx).GetByID(strconv.FormatUint(uint64(item.ProductID), 10))
	if err != nil {
		return nil, err
	}
	if product == nil || !product.IsActive || product.IsMapped || product.FulfillmentType != constants.FulfillmentTypeAuto {
		return nil, domain.ErrOutOfStock
	}
	return item, nil
}

func countExternalStock(db *gorm.DB, sku string) (int64, error) {
	item, err := externalSKU(db, sku, false)
	if errors.Is(err, domain.ErrOutOfStock) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return cardsecretstore.New(db).CountAvailable(item.ProductID, item.ID)
}

func describeExternalSKU(db *gorm.DB, sku string) (*domain.CatalogSKU, error) {
	id, err := strconv.ParseUint(sku, 10, 32)
	if err != nil {
		return nil, domain.ErrInvalid
	}
	item, err := productstore.NewSKUStore(db).GetByID(uint(id))
	if err != nil || item == nil {
		return nil, err
	}
	product, err := productstore.NewProductStore(db).GetByID(strconv.FormatUint(uint64(item.ProductID), 10))
	if err != nil || product == nil {
		return nil, err
	}
	productName := product.Slug
	name := item.SKUCode
	for _, locale := range []string{"en-US", "zh-TW", "zh-CN"} {
		if text, ok := product.TitleJSON[locale].(string); ok && strings.TrimSpace(text) != "" {
			productName = text
		}
		if text, ok := item.SpecValuesJSON[locale].(string); ok && strings.TrimSpace(text) != "" {
			name = text
		}
	}
	active := item.IsActive && product.IsActive && !product.IsMapped && product.FulfillmentType == constants.FulfillmentTypeAuto
	var available int64
	if active {
		available, err = cardsecretstore.New(db).CountAvailable(product.ID, item.ID)
		if err != nil {
			return nil, err
		}
	}
	return &domain.CatalogSKU{SKU: sku, SKUCode: item.SKUCode, ProductName: productName, Name: name,
		Price: item.PriceAmount.String(), Available: available, Active: active}, nil
}

// consumeExternalCard snapshots the SKU list price and unit cost in the same transaction as card consumption.
func consumeExternalCard(tx *gorm.DB, sku string, now time.Time) (domain.ConsumedCard, error) {
	item, err := externalSKU(tx, sku, true)
	if err != nil {
		return domain.ConsumedCard{}, err
	}
	store := cardsecretstore.New(tx)
	cards, err := store.ListAvailableByProductForUpdate(item.ProductID, item.ID, 1)
	if err != nil {
		return domain.ConsumedCard{}, err
	}
	if len(cards) == 0 {
		return domain.ConsumedCard{}, domain.ErrOutOfStock
	}
	card := cards[0]
	if strings.TrimSpace(card.Secret) == "" || len([]rune(card.Secret)) > 512 {
		return domain.ConsumedCard{}, domain.ErrOutOfStock
	}
	card.Status, card.UsedAt, card.UpdatedAt = cardsecretdomain.StatusUsed, &now, now
	card.OrderID, card.ReservedAt = nil, nil
	if err = store.Update(&card); err != nil {
		return domain.ConsumedCard{}, err
	}
	return domain.ConsumedCard{
		CardSecretID: card.ID, Code: card.Secret,
		CostPrice: item.CostPriceAmount, PaidAmount: item.PriceAmount,
	}, nil
}
