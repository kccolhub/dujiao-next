package container

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/dujiao-next/internal/constants"
	appleapp "github.com/dujiao-next/internal/modules/applegiftcard/application"
	apple "github.com/dujiao-next/internal/modules/applegiftcard/domain"
	apples "github.com/dujiao-next/internal/modules/applegiftcard/infrastructure/gormstore"
	inventory "github.com/dujiao-next/internal/modules/cardsecret/application"
	cards "github.com/dujiao-next/internal/modules/cardsecret/infrastructure/gormstore"
	category "github.com/dujiao-next/internal/modules/catalog/category/domain"
	product "github.com/dujiao-next/internal/modules/catalog/product/domain"
	products "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	"github.com/dujiao-next/internal/shared/jsonmap"
	stock "github.com/dujiao-next/internal/workflows/appleinventory/infrastructure/gormuow"
	"gorm.io/gorm"
)

// Temporary cluster exercise. No commit path, synthetic data only.
func probeInventory(db *gorm.DB) {
	if os.Getenv("APPLE_STOCK_ROLLBACK_PROBE") != "yes" || os.Getenv("APPLE_GIFT_CARD_MTA_KEY_URL") != "http://micro-service-mta-otp-test-microservice.microservices-test.svc.cluster.local/internal/apple-gift-card-us/public-key" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx := db.WithContext(ctx).Begin()
	step := "begin"
	defer func() {
		err := tx.Rollback().Error
		log.Printf("Apple stock probe step=%s rollback=%t", step, err == nil)
	}()
	if tx.Error != nil {
		return
	}
	step = "fixtures"
	slug := fmt.Sprintf("stock-probe-%d", time.Now().UnixNano())
	c := category.Category{Slug: slug, NameJSON: jsonmap.JSON{"en-US": "Test"}}
	if tx.Create(&c).Error != nil {
		return
	}
	p := product.Product{CategoryID: c.ID, Slug: slug, TitleJSON: jsonmap.JSON{"en-US": "Synthetic"}, FulfillmentType: constants.FulfillmentTypeAuto, IsActive: true}
	if tx.Create(&p).Error != nil {
		return
	}
	sku := product.ProductSKU{ProductID: p.ID, SKUCode: "TEST", IsActive: true}
	if tx.Create(&sku).Error != nil {
		return
	}
	svc := appleapp.New(apples.New(tx), "synthetic-rollback").WithInventory(stock.New(tx))
	manual := inventory.NewService(inventory.ServiceOptions{Secrets: cards.New(tx), Batches: cards.NewBatch(tx), Transactions: cards.New(tx), Products: products.NewProductStore(tx), ProductSKUs: products.NewSKUStore(tx)})
	receive := func(i int, pin string) (r apple.Record) {
		event := appleapp.Event{Status: "found", Verified: true}
		event.Mail.From = "just_for_you@giftcards.apple.com"
		event.Mail.To = "probe@example.test"
		event.Mail.MessageID = fmt.Sprintf("%s-%d@example.test", slug, i)
		event.Card.Kind = "received"
		event.Card.Currency = "USD"
		event.Card.Amount = "98373.27"
		event.Card.Recipient = event.Mail.To
		event.Card.PIN = pin
		if _, err := svc.Record(ctx, event); err != nil {
			return
		}
		tx.Where("message_id=?", event.Mail.MessageID).Take(&r)
		return
	}
	step = "unbound"
	first := receive(1, "XTESTSTOCK000001")
	if first.ID == 0 || first.StockID != 0 {
		return
	}
	step = "mapping"
	if _, err := svc.SaveBinding(ctx, apple.Binding{Amount: first.Amount, ProductID: p.ID, SKUID: sku.ID, Enabled: true, UpdatedBy: 1}); err != nil {
		return
	}
	step = "restock"
	if result, err := svc.Restock(ctx, first.ID, sku.ID, 1, false); err != nil || result != "stocked" {
		return
	}
	step = "automatic"
	if receive(2, "XTESTSTOCK000002").StockStatus != "stocked" {
		return
	}
	step = "manual"
	b, n, err := manual.CreateCardSecretBatch(inventory.CreateCardSecretBatchInput{ProductID: p.ID, SKUID: sku.ID, Secrets: []string{"XTESTSTOCK000002", "XTESTSTOCK000003"}})
	if err != nil || n != 1 || b.Skipped != 1 {
		return
	}
	step = "duplicate"
	if receive(3, "XTESTSTOCK000003").StockStatus != "duplicate" {
		return
	}
	step = "source"
	for name, expected := range map[string]int64{"manual": 1, "apple_mail": 2, "": 3} {
		rows, count, err := manual.ListCardSecrets(inventory.ListCardSecretInput{ProductID: p.ID, SKUID: sku.ID, Source: name})
		if err != nil || count != expected || int64(len(rows)) != expected {
			return
		}
	}
	step = "PASS unbound=1 restocked=1 auto=1 manual=1 duplicates=2 apple_mail=2 total=3"
}
