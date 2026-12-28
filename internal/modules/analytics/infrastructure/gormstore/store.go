package gormstore

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/modules/analytics/contract"
	"github.com/dujiao-next/internal/modules/analytics/domain"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Store struct {
	db          *gorm.DB
	lastCleanup atomic.Value
}

func New(db *gorm.DB) *Store { return &Store{db: db} }

var _ contract.Repository = (*Store)(nil)

func (s *Store) Record(ctx context.Context, now time.Time, batch contract.Batch) error {
	date := now.Format(time.DateOnly)
	cleanup := s.lastCleanup.Load() != date
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if cleanup {
			// Keep yesterday's UUIDs so retries across local midnight are idempotent.
			if err := tx.Where("date < ?", now.AddDate(0, 0, -1).Format(time.DateOnly)).Delete(&domain.Marker{}).Error; err != nil {
				return err
			}
		}
		events, err := validEvents(tx, batch.Events)
		if err != nil || len(events) == 0 {
			return err
		}
		var tokens []string
		// RETURNING selects just the winners, including when a concurrent retry overlaps
		// only part of this batch. Lock keys in the same order on PostgreSQL.
		args := make([]any, 0, len(events)*2)
		for _, token := range slices.Sorted(maps.Keys(events)) {
			args = append(args, token, date)
		}
		values := strings.TrimSuffix(strings.Repeat("(?,?),", len(events)), ",")
		if err := tx.Raw("INSERT INTO analytics_markers (token, date) VALUES "+values+
			" ON CONFLICT (token) DO NOTHING RETURNING token", args...).Scan(&tokens).Error; err != nil {
			return err
		}
		if len(tokens) == 0 {
			return nil
		}
		counts := make(map[domain.Counter]int64)
		var pv int64
		for _, token := range tokens {
			event := events[token]
			delta := int64(1)
			switch event.Type {
			case "page_view":
				pv++
			case "read_time":
				delta = int64(event.Seconds)
			}
			counts[domain.Counter{Date: date, Metric: event.Type, TargetID: event.TargetID}] += delta
		}
		if pv > 0 {
			visitor := domain.Marker{Token: "uv:" + date + ":" + batch.VisitorID, Date: date}
			result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&visitor)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 1 {
				counts[domain.Counter{Date: date, Metric: "uv"}] = 1
			}
			counts[domain.Counter{Date: date, Metric: "source", Label: batch.Source}] = pv
			counts[domain.Counter{Date: date, Metric: "device", Label: batch.Device}] = pv
			counts[domain.Counter{Date: date, Metric: "country", Label: batch.Country}] = pv
			// Keep country and subdivision in the key to separate identically named cities.
			if batch.Country != "unknown" {
				prefix := batch.Country + "|" + batch.RegionCode + "|" + batch.Region
				if batch.Region != "" || batch.RegionCode != "" {
					counts[domain.Counter{Date: date, Metric: "region", Label: prefix}] = pv
				}
				if batch.City != "" {
					counts[domain.Counter{Date: date, Metric: "city", Label: prefix + "|" + batch.City}] = pv
				}
			}
		}
		rows := make([]domain.Counter, 0, len(counts))
		for key, total := range counts {
			key.Total = total
			rows = append(rows, key)
		}
		slices.SortFunc(rows, func(a, b domain.Counter) int {
			return cmp.Or(cmp.Compare(a.Metric, b.Metric), cmp.Compare(a.TargetID, b.TargetID), cmp.Compare(a.Label, b.Label))
		})
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "date"}, {Name: "metric"}, {Name: "target_id"}, {Name: "label"}},
			DoUpdates: clause.Assignments(map[string]any{"total": gorm.Expr("analytics_counters.total + excluded.total")}),
		}).Create(&rows).Error
	})
	if cleanup && err == nil {
		s.lastCleanup.Store(date)
	}
	return err
}

func validEvents(tx *gorm.DB, events []contract.Event) (map[string]contract.Event, error) {
	var productIDs, postIDs []uint
	for _, e := range events {
		switch e.Type {
		case "product_impression", "product_click":
			productIDs = append(productIDs, e.TargetID)
		case "article_view", "read_time", "ad_request", "ad_visible":
			postIDs = append(postIDs, e.TargetID)
		}
	}
	var products, posts []uint
	if len(productIDs) > 0 {
		if err := tx.Table("products").Where("id IN ? AND deleted_at IS NULL AND is_active = ?", productIDs, true).
			Pluck("id", &products).Error; err != nil {
			return nil, err
		}
	}
	if len(postIDs) > 0 {
		if err := tx.Table("posts").Where("id IN ? AND deleted_at IS NULL AND is_published = ? AND type = ?", postIDs, true, constants.PostTypeBlog).
			Pluck("id", &posts).Error; err != nil {
			return nil, err
		}
	}
	valid := make(map[string]contract.Event)
	for _, e := range events {
		if _, seen := valid[e.ID]; seen || e.ID == "" {
			continue
		}
		switch e.Type {
		case "page_view":
			e.TargetID = 0
		case "product_impression", "product_click":
			if !slices.Contains(products, e.TargetID) {
				continue
			}
		case "article_view", "read_time", "ad_request", "ad_visible":
			if !slices.Contains(posts, e.TargetID) || (e.Type == "read_time" && e.Seconds <= 0) {
				continue
			}
		default:
			continue
		}
		valid[e.ID] = e
	}
	return valid, nil
}
