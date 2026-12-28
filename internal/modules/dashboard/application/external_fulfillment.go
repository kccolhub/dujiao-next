package application

import (
	"cmp"
	"maps"
	"slices"
	"time"

	dashboard "github.com/dujiao-next/internal/modules/dashboard/contract"
	reporting "github.com/dujiao-next/internal/modules/reporting/domain"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
)

type supplyTotals struct {
	count, missing int64
	paid, cost     decimal.Decimal
}

func (s *supplyTotals) add(row dashboard.ExternalFulfillmentRow) {
	s.count += row.Count
	if row.PaidAmount == nil || row.CostPrice == nil {
		s.missing += row.Count
		return
	}
	quantity := decimal.NewFromInt(row.Count)
	s.paid = s.paid.Add(row.PaidAmount.Decimal.Mul(quantity))
	s.cost = s.cost.Add(row.CostPrice.Decimal.Mul(quantity))
}

func (s supplyTotals) amounts() ExternalFulfillmentAmounts {
	result := ExternalFulfillmentAmounts{MissingCount: s.missing}
	if s.count != 0 && s.missing == s.count {
		return result
	}
	paid, cost, profit := money.FromDecimal(s.paid), money.FromDecimal(s.cost), money.FromDecimal(s.paid.Sub(s.cost))
	result.PaidAmount, result.Cost, result.Profit = &paid, &cost, &profit
	return result
}

type supplySeriesBuilder struct {
	total supplyTotals
	days  map[string]supplyTotals
}

func (b *supplySeriesBuilder) add(row dashboard.ExternalFulfillmentRow) {
	if b.days == nil {
		b.days = make(map[string]supplyTotals)
	}
	b.total.add(row)
	day := b.days[row.Day]
	day.add(row)
	b.days[row.Day] = day
}

func (b *supplySeriesBuilder) series() SupplySeries {
	result := SupplySeries{Total: b.total.count, ExternalFulfillmentAmounts: b.total.amounts(), Daily: make([]ExternalFulfillmentDay, 0, len(b.days))}
	for _, date := range slices.Sorted(maps.Keys(b.days)) {
		day := b.days[date]
		result.Daily = append(result.Daily, ExternalFulfillmentDay{Date: date, Count: day.count, ExternalFulfillmentAmounts: day.amounts()})
	}
	return result
}

// Each allocation supplies one card. Derive totals, the daily series and the
// breakdown from a single snapshot, separately from sales and payment KPIs.
func summarizeExternalFulfillment(window reporting.Window, apps []dashboard.SupplyApplication, rows []dashboard.ExternalFulfillmentRow) ExternalFulfillment {
	type group struct {
		credentialID uint
		sku          string
	}
	type breakdown struct {
		detail ExternalFulfillmentItem
		totals supplyTotals
	}
	totals := make(map[group]*breakdown)
	// The overall calendar includes empty days. Per-API series only carry
	// active dates to keep long time ranges compact.
	all := supplySeriesBuilder{days: make(map[string]supplyTotals)}
	start := window.StartAt
	first := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, start.Location())
	for cursor := first; cursor.Before(window.EndAt); cursor = cursor.AddDate(0, 0, 1) {
		all.days[cursor.Format(time.DateOnly)] = supplyTotals{}
	}
	names := make(map[uint]string, len(apps))
	byID := make(map[uint]*supplySeriesBuilder, len(apps))
	for _, app := range apps {
		names[app.ID] = app.Name
		byID[app.ID] = &supplySeriesBuilder{}
	}
	for _, row := range rows {
		all.add(row)
		if byID[row.CredentialID] == nil {
			// Retain history even if the credential has since been removed.
			names[row.CredentialID] = row.Application
			byID[row.CredentialID] = &supplySeriesBuilder{}
		}
		byID[row.CredentialID].add(row)
		key := group{row.CredentialID, row.SKU}
		item, ok := totals[key]
		if !ok {
			item = &breakdown{detail: ExternalFulfillmentItem{
				CredentialID: row.CredentialID, Application: row.Application,
				SKU: row.SKU, SKUCode: row.SKUCode, ProductName: row.ProductName,
			}}
			totals[key] = item
		}
		item.totals.add(row)
	}
	result := ExternalFulfillment{SupplySeries: all.series(), Applications: make([]SupplyApplication, 0, len(byID))}
	for _, id := range slices.Sorted(maps.Keys(byID)) {
		result.Applications = append(result.Applications, SupplyApplication{
			CredentialID: id, Application: names[id], SupplySeries: byID[id].series(),
		})
	}

	result.Items = make([]ExternalFulfillmentItem, 0, len(totals))
	for _, entry := range totals {
		entry.detail.Count = entry.totals.count
		entry.detail.ExternalFulfillmentAmounts = entry.totals.amounts()
		result.Items = append(result.Items, entry.detail)
	}
	slices.SortFunc(result.Items, func(a, b ExternalFulfillmentItem) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.CredentialID, b.CredentialID), cmp.Compare(a.SKU, b.SKU))
	})
	return result
}
