package gormstore

import (
	"context"
	"maps"
	"math"
	"slices"

	"github.com/dujiao-next/internal/modules/analytics/contract"
	"github.com/dujiao-next/internal/modules/analytics/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const micros = 1_000_000

func (s *Store) ImportAds(ctx context.Context, rows []contract.AdDay) error {
	if len(rows) == 0 {
		return nil
	}
	currency := rows[0].Currency
	days := make(map[string]domain.AdDay, len(rows))
	for _, row := range rows {
		if row.Currency != currency {
			return contract.ErrCurrencyMismatch
		}
		days[row.Date] = domain.AdDay{
			Date: row.Date, Impressions: row.Impressions,
			RevenueMicros: int64(math.Round(row.Revenue * micros)),
		}
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		account := domain.AdAccount{ID: 1, Currency: currency}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&account).Error; err != nil {
			return err
		}
		if err := tx.First(&account, 1).Error; err != nil {
			return err
		}
		if account.Currency != currency {
			return contract.ErrCurrencyMismatch
		}
		values := make([]domain.AdDay, 0, len(days))
		for _, date := range slices.Sorted(maps.Keys(days)) {
			values = append(values, days[date])
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "date"}},
			DoUpdates: clause.AssignmentColumns([]string{"impressions", "revenue_micros"}),
		}).CreateInBatches(&values, 250).Error
	})
}

func adReport(db *gorm.DB, from, until string) (contract.AdsReport, error) {
	// The import status and most recent reporting day are global, even if the
	// selected interval does not overlap with any imported day.
	var history struct {
		Currency string
		AsOf     string
	}
	if err := db.Model(&domain.AdAccount{}).
		Select("currency, (SELECT MAX(date) FROM analytics_ad_days) AS as_of").
		Where("id = 1").Scan(&history).Error; err != nil {
		return contract.AdsReport{}, err
	}
	report := contract.AdsReport{
		Connected: history.AsOf != "", Currency: history.Currency, AsOf: history.AsOf, Daily: []contract.AdDay{},
	}
	if !report.Connected {
		return report, nil
	}
	var rows []struct {
		domain.AdDay
		TotalImpressions int64
		TotalMicros      int64
	}
	if err := db.Model(&domain.AdDay{}).Select(`
		date, impressions, revenue_micros,
		SUM(impressions) OVER () AS total_impressions,
		SUM(revenue_micros) OVER () AS total_micros`).
		Where("date >= ? AND date < ?", from, until).
		Order("date").Scan(&rows).Error; err != nil {
		return contract.AdsReport{}, err
	}
	if len(rows) > 0 {
		report.Impressions = rows[0].TotalImpressions
		report.Revenue = float64(rows[0].TotalMicros) / micros
	}
	for _, row := range rows {
		report.Daily = append(report.Daily, contract.AdDay{
			Date: row.Date, Currency: report.Currency, Impressions: row.Impressions,
			Revenue: float64(row.RevenueMicros) / micros,
		})
	}
	return report, nil
}
