package gormuow

import (
	"context"
	"fmt"
	"github.com/dujiao-next/internal/constants"
	appleapp "github.com/dujiao-next/internal/modules/applegiftcard/application"
	apple "github.com/dujiao-next/internal/modules/applegiftcard/domain"
	apples "github.com/dujiao-next/internal/modules/applegiftcard/infrastructure/gormstore"
	inventory "github.com/dujiao-next/internal/modules/cardsecret/application"
	card "github.com/dujiao-next/internal/modules/cardsecret/domain"
	cards "github.com/dujiao-next/internal/modules/cardsecret/infrastructure/gormstore"
	product "github.com/dujiao-next/internal/modules/catalog/product/domain"
	products "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"sync"
	"testing"
	"time"
)

func TestAppleInventory(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true})
	require.NoError(t, err)
	conn, _ := db.DB()
	conn.SetMaxOpenConns(1)
	defer conn.Close()
	require.NoError(t, db.AutoMigrate(&product.Product{}, &product.ProductSKU{}, &apple.Binding{}, &apple.ReviewPolicy{}, &apple.Record{}, &card.Batch{}, &card.Secret{}))
	p := product.Product{CategoryID: 1, Slug: "smoke", TitleJSON: jsonmap.JSON{"zh-CN": "Apple US"}, FulfillmentType: constants.FulfillmentTypeAuto, IsActive: true}
	require.NoError(t, db.Create(&p).Error)
	sku := product.ProductSKU{ProductID: p.ID, SKUCode: "TEST25", IsActive: true, SpecValuesJSON: jsonmap.JSON{"zh-CN": "25 USD"}}
	require.NoError(t, db.Create(&sku).Error)
	app := appleapp.New(apples.New(db), "only-local").WithInventory(New(db))
	manual := inventory.NewService(inventory.ServiceOptions{Secrets: cards.New(db), Batches: cards.NewBatch(db), Transactions: cards.New(db), Products: products.NewProductStore(db), ProductSKUs: products.NewSKUStore(db)})
	ctx := context.Background()
	receive := func(id int, pin string, verified bool) error {
		event := appleapp.Event{Status: "found", Verified: verified}
		event.Mail.From = "just_for_you@giftcards.apple.com"
		event.Mail.To = "demo@example.test"
		event.Mail.MessageID = fmt.Sprintf("test-%d@example.test", id)
		event.Card.Kind = "received"
		event.Card.Currency = "USD"
		event.Card.Amount = "25.00"
		event.Card.Recipient = event.Mail.To
		event.Card.PIN = pin
		_, err := app.Record(ctx, event)
		return err
	}
	load := func(i int) apple.Record {
		var r apple.Record
		require.NoError(t, db.Where("message_id=?", fmt.Sprintf("test-%d@example.test", i)).First(&r).Error)
		return r
	}
	const one = "XTEST00000000001"
	require.NoError(t, receive(1, one, true))
	r := load(1)
	require.Zero(t, r.StockID)
	b := apple.Binding{ProductID: p.ID, SKUID: sku.ID, Amount: "25.00", Enabled: true, UpdatedBy: 1}
	_, err = app.SaveBinding(ctx, b)
	require.NoError(t, err)
	entries, err := app.Bindings(ctx)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.True(t, entries[0].Valid)
	check := func(id, expected uint, approve bool, want string) {
		status, err := app.Restock(ctx, id, expected, 1, approve)
		require.NoError(t, err)
		require.Equal(t, want, status)
	}
	check(r.ID, sku.ID+1, false, "changed")
	check(r.ID, sku.ID, false, "stocked")
	check(r.ID, sku.ID, false, "stocked")
	require.Equal(t, sku.ID, load(1).SKUID)
	require.NoError(t, receive(2, one, true))
	require.Equal(t, "duplicate", load(2).StockStatus)
	require.NoError(t, receive(3, "XTEST00000000002", false))
	check(load(3).ID, sku.ID, false, "review")
	no := false
	input := inventory.CreateCardSecretBatchInput{ProductID: p.ID, SKUID: sku.ID, Secrets: []string{"xtes-t000-0000-0001", "XTEST00000000002"}, Deduplicate: &no}
	batch, n, err := manual.CreateCardSecretBatch(input)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Equal(t, 1, batch.Skipped)
	check(load(3).ID, sku.ID, true, "duplicate")
	input.Source = constants.CardSecretSourceCSV
	_, _, err = manual.CreateCardSecretBatch(input)
	require.ErrorIs(t, err, inventory.ErrDuplicate)
	require.NoError(t, receive(4, "XTEST00000000003", true))
	require.Equal(t, "stocked", load(4).StockStatus)
	require.NotZero(t, load(4).StockID)
	for name, total := range map[string]int64{card.SourceAppleMail: 2, "manual": 1, "csv": 0} {
		rows, count, err := manual.ListCardSecrets(inventory.ListCardSecretInput{Source: name})
		require.NoError(t, err)
		require.Equal(t, total, count)
		for _, row := range rows {
			require.Equal(t, name, row.Batch.Source)
		}
		_, count, err = manual.ListBatches(p.ID, sku.ID, 1, 10, name)
		require.NoError(t, err)
		require.Equal(t, total, count)
	}
	old := card.Secret{ProductID: p.ID, SKUID: sku.ID, Secret: "XTEST00000000004", Status: "used", DeletedAt: new(time.Time)}
	require.NoError(t, db.Create(&old).Error)
	require.NoError(t, cards.BackfillApplePINs(db))
	require.NoError(t, cards.BackfillApplePINs(db))
	require.NoError(t, receive(5, old.Secret, true))
	require.Equal(t, old.ID, load(5).StockID)
	require.Equal(t, "duplicate", load(5).StockStatus)
	var wg sync.WaitGroup
	for i := 6; i < 14; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := receive(i, "XTEST00000000005", true); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var count int64
	require.NoError(t, db.Model(&card.Secret{}).Where("status=?", "available").Count(&count).Error)
	require.EqualValues(t, 4, count)
	strict, err := app.StrictReview(ctx)
	require.NoError(t, err)
	require.True(t, strict)
	require.ErrorIs(t, app.SetStrictReview(ctx, false, 0), appleapp.ErrInvalid)
	forward := func(id, pin string) {
		event := appleapp.Event{Status: "found"}
		event.Mail.From = "forwarder@example.test"
		event.Mail.To = "demo@example.test"
		event.Mail.MessageID = id + "@example.test"
		event.Card.Kind = "received"
		event.Card.Currency = "USD"
		event.Card.Amount = "25.00"
		event.Card.Recipient = event.Mail.To
		event.Card.PIN = pin
		_, err := app.Record(ctx, event)
		require.NoError(t, err)
	}
	forward("test-20", "XTEST00000000020")
	require.Zero(t, load(20).StockID)
	require.NoError(t, app.SetStrictReview(ctx, false, 1))
	strict, err = New(db).StrictReview(ctx)
	require.NoError(t, err)
	require.False(t, strict)
	forward("test-20", "XTEST00000000020")
	require.Zero(t, load(20).StockID)
	forward("test-21", "XTEST00000000021")
	require.Equal(t, "stocked", load(21).StockStatus)
	require.False(t, load(21).Verified)
	require.Zero(t, load(21).ProcessedBy)
	forward("test-22", "XTEST00000000021")
	require.Equal(t, "duplicate", load(22).StockStatus)
	require.Equal(t, load(21).StockID, load(22).StockID)
	forward("test-23", "XTEST00000000002")
	require.Equal(t, "duplicate", load(23).StockStatus)
	b.Enabled = false
	_, err = app.SaveBinding(ctx, b)
	require.NoError(t, err)
	require.NoError(t, receive(14, "XTEST00000000006", true))
	check(load(14).ID, sku.ID, false, "disabled")
	forward("test-24", "XTEST00000000024")
	require.Zero(t, load(24).StockID)
	b.Enabled = true
	_, err = app.SaveBinding(ctx, b)
	require.NoError(t, err)
	require.NoError(t, db.Model(&sku).Update("is_active", false).Error)
	check(load(14).ID, sku.ID, false, "invalid")
	require.Error(t, app.Unbind(ctx, b.Amount, sku.ID+1))
	require.NoError(t, app.Unbind(ctx, b.Amount, sku.ID))
	check(load(14).ID, sku.ID, false, "unbound")
	forward("test-25", "XTEST00000000025")
	require.Zero(t, load(25).StockID)
	require.NoError(t, db.Model(&sku).Update("is_active", true).Error)
	_, err = app.SaveBinding(ctx, b)
	require.NoError(t, err)
	require.NoError(t, app.SetStrictReview(ctx, true, 2))
	strict, err = app.StrictReview(ctx)
	require.NoError(t, err)
	require.True(t, strict)
	forward("test-26", "XTEST00000000026")
	require.Zero(t, load(26).StockID)
	check(load(26).ID, sku.ID, false, "review")
	require.NoError(t, app.Unbind(ctx, b.Amount, sku.ID))
	require.NoError(t, receive(15, "XTEST00000000007", true))
	require.Zero(t, load(15).StockID)
	require.Equal(t, sku.ID, load(1).SKUID)
	require.Equal(t, "stocked", load(1).StockStatus)
	require.NoError(t, db.Model(&sku).Update("is_active", true).Error)
	b.Amount = "30.00"
	_, err = app.SaveBinding(ctx, b)
	require.NoError(t, err)
	require.NoError(t, db.Model(&card.Secret{}).Where("status=?", "available").Count(&count).Error)
	require.EqualValues(t, 5, count)
}
