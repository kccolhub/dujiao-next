package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"slices"
	"time"

	"github.com/dujiao-next/internal/modules/analytics/contract"
)

var (
	ErrInvalid  = errors.New("analytics: invalid data")
	zone        = time.FixedZone("Asia/Shanghai", 8*3600)
	randomID    = regexp.MustCompile("^[0-9a-f]{32}$")
	countryCode = regexp.MustCompile("^[A-Z]{2}$")
)

type Presence interface {
	Touch(context.Context, string, time.Time)
	Count(context.Context, time.Time) int64
}

type Service struct {
	repo     contract.Repository
	presence Presence
	now      func() time.Time
}

func NewService(repo contract.Repository, presence Presence) *Service {
	return &Service{repo: repo, presence: presence, now: time.Now}
}

func validEvent(e contract.Event) bool {
	if !randomID.MatchString(e.ID) || !slices.Contains([]string{"home", "products", "product", "category", "blog", "article", "notice", "about"}, e.Page) {
		return false
	}
	if e.Type != "read_time" && e.Seconds != 0 {
		return false
	}
	if e.TargetID > 1<<53-1 {
		return false
	}
	switch e.Type {
	case "heartbeat", "page_view":
		return e.TargetID == 0
	case "product_impression", "product_click":
		return e.TargetID > 0
	case "article_view", "ad_request", "ad_visible":
		return e.Page == "article" && e.TargetID > 0
	case "read_time":
		return e.Page == "article" && e.TargetID > 0 && e.Seconds > 0 && e.Seconds <= 120
	}
	return false
}

func digest(scope, id string) string {
	sum := sha256.Sum256([]byte(scope + ":" + id))
	return hex.EncodeToString(sum[:])
}

func (s *Service) Record(ctx context.Context, b contract.Batch) error {
	if !randomID.MatchString(b.VisitorID) || len(b.Events) == 0 || len(b.Events) > 20 ||
		!slices.Contains([]string{"direct", "internal", "search", "social", "referral"}, b.Source) ||
		!slices.Contains([]string{"desktop", "mobile", "tablet"}, b.Device) {
		return ErrInvalid
	}
	if !countryCode.MatchString(b.Country) || b.Country == "XX" {
		b.Country = "unknown"
	}
	events := make([]contract.Event, 0, len(b.Events))
	for _, e := range b.Events {
		if !validEvent(e) {
			return ErrInvalid
		}
		if e.Type != "heartbeat" {
			events = append(events, e)
		}
	}
	now := s.now().In(zone)
	onlineID := digest("presence", b.VisitorID)
	if len(events) > 0 {
		b.Events = events
		b.VisitorID = digest(now.Format(time.DateOnly), b.VisitorID)
		if err := s.repo.Record(ctx, now, b); err != nil {
			return err
		}
	}
	s.presence.Touch(ctx, onlineID, now)
	return nil
}

type Overview struct {
	contract.Overview
	Days     int          `json:"days"`
	Timezone string       `json:"timezone"`
	Online   int64        `json:"online"`
	Today    contract.Day `json:"today"`
}

func (s *Service) Overview(ctx context.Context, days int, locale string) (Overview, error) {
	if days != 7 && days != 30 {
		return Overview{}, ErrInvalid
	}
	now := s.now().In(zone)
	end := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, zone)
	start := end.AddDate(0, 0, -days)
	data, err := s.repo.Overview(ctx, start, end, locale)
	if err != nil {
		return Overview{}, err
	}
	byDate := make(map[string]contract.Day, days)
	for _, d := range data.Trend {
		byDate[d.Date] = d
	}
	data.Trend = make([]contract.Day, days)
	for i := range data.Trend {
		date := start.AddDate(0, 0, i).Format(time.DateOnly)
		d := byDate[date]
		d.Date = date
		data.Trend[i] = d
	}
	return Overview{Overview: data, Days: days, Timezone: zone.String(), Online: s.presence.Count(ctx, now), Today: data.Trend[days-1]}, nil
}
