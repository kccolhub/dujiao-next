package contract

import (
	"context"
	"errors"
	"time"
)

var ErrCurrencyMismatch = errors.New("analytics: currency mismatch")

type Repository interface {
	Record(ctx context.Context, now time.Time, batch Batch) error
	Overview(ctx context.Context, start, end time.Time, locale string) (Overview, error)
	ImportAds(ctx context.Context, rows []AdDay) error
}

type Batch struct {
	VisitorID  string  `json:"visitor_id"`
	Source     string  `json:"source"`
	Device     string  `json:"device"`
	Country    string  `json:"-"`
	Region     string  `json:"-"`
	RegionCode string  `json:"-"`
	City       string  `json:"-"`
	Events     []Event `json:"events"`
}

type Event struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Page     string `json:"page"`
	TargetID uint   `json:"target_id"`
	Seconds  int    `json:"seconds"`
}

type Overview struct {
	Trend     []Day       `json:"trend"`
	Products  []Product   `json:"products"`
	Articles  []Article   `json:"articles"`
	Sources   []Dimension `json:"sources"`
	Devices   []Dimension `json:"devices"`
	Countries []Dimension `json:"countries"`
	Regions   []Dimension `json:"regions"`
	Cities    []Dimension `json:"cities"`
	Adsense   AdsReport   `json:"adsense"`
}

type Day struct {
	Date               string `json:"date"`
	PV                 int64  `json:"pv"`
	UV                 int64  `json:"uv"`
	ProductImpressions int64  `json:"product_impressions"`
	ProductClicks      int64  `json:"product_clicks"`
	ArticleViews       int64  `json:"article_views"`
	ReadSeconds        int64  `json:"read_seconds"`
	AdRequests         int64  `json:"ad_requests"`
	AdVisible          int64  `json:"ad_visible"`
}

type Product struct {
	ID          uint   `json:"id"`
	Title       string `json:"title"`
	Impressions int64  `json:"impressions"`
	Clicks      int64  `json:"clicks"`
	Orders      int64  `json:"orders"`
}

type Article struct {
	ID          uint   `json:"id"`
	Title       string `json:"title"`
	Views       int64  `json:"views"`
	ReadSeconds int64  `json:"read_seconds"`
}

type Dimension struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
}

type AdDay struct {
	Date        string  `json:"date"`
	Currency    string  `json:"currency"`
	Impressions int64   `json:"impressions"`
	Revenue     float64 `json:"revenue"`
}

type AdsReport struct {
	Connected   bool    `json:"connected"`
	Currency    string  `json:"currency"`
	Impressions int64   `json:"impressions"`
	Revenue     float64 `json:"revenue"`
	AsOf        string  `json:"as_of"`
	Daily       []AdDay `json:"daily"`
}
