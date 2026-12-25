package application

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/modules/analytics/contract"
	"github.com/stretchr/testify/require"
)

type stub struct {
	batches    []contract.Batch
	online     []string
	rows       []contract.AdDay
	start, end time.Time
}

func (r *stub) Record(_ context.Context, _ time.Time, b contract.Batch) error {
	r.batches = append(r.batches, b)
	return nil
}
func (r *stub) Overview(_ context.Context, start, end time.Time, _ string) (contract.Overview, error) {
	r.start, r.end = start, end
	return contract.Overview{Trend: []contract.Day{{Date: "2026-01-01", PV: 3, UV: 2}}}, nil
}
func (r *stub) ImportAds(_ context.Context, rows []contract.AdDay) error { r.rows = rows; return nil }
func (r *stub) Touch(_ context.Context, id string, _ time.Time)          { r.online = append(r.online, id) }
func (r *stub) Count(context.Context, time.Time) int64                   { return 1 }

func TestDayBoundaryAndAnonymousPresence(t *testing.T) {
	r := new(stub)
	s := NewService(r, r)
	now := time.Date(2025, 12, 31, 15, 59, 59, 0, time.UTC)
	s.now = func() time.Time { return now }
	e := contract.Event{ID: strings.Repeat("a", 32), Page: "home", Type: "page_view"}
	b := contract.Batch{VisitorID: strings.Repeat("b", 32), Source: "direct", Device: "mobile", Country: "XX", Events: []contract.Event{e}}
	require.NoError(t, s.Record(t.Context(), b))
	now = now.Add(time.Second)
	require.NoError(t, s.Record(t.Context(), b))
	require.NotEqual(t, b.VisitorID, r.batches[0].VisitorID)
	require.NotEqual(t, r.batches[0].VisitorID, r.batches[1].VisitorID)
	require.Equal(t, "unknown", r.batches[0].Country)
	require.NotEqual(t, r.online[0], r.batches[0].VisitorID)
	require.Equal(t, r.online[0], r.online[1])
	b.Events[0].Type = "heartbeat"
	require.NoError(t, s.Record(t.Context(), b))
	require.Len(t, r.batches, 2)
	require.Len(t, r.online, 3)
	for _, days := range []int{7, 30} {
		report, err := s.Overview(t.Context(), days, "zh-CN")
		require.NoError(t, err)
		require.Len(t, report.Trend, days)
		require.Equal(t, "2026-01-02", r.end.Format(time.DateOnly))
		require.Equal(t, days*24, int(r.end.Sub(r.start).Hours()))
		require.Equal(t, r.start.Format(time.DateOnly), report.Trend[0].Date)
		require.Zero(t, report.Trend[0].UV)
		require.EqualValues(t, 3, report.Today.PV)
		require.Equal(t, "Asia/Shanghai", report.Timezone)
	}
	_, err := s.Overview(t.Context(), 14, "")
	require.ErrorIs(t, err, ErrInvalid)
}

func TestRejectInvalidEventBatches(t *testing.T) {
	r := new(stub)
	s := NewService(r, r)
	e := contract.Event{ID: strings.Repeat("a", 32), Page: "article", Type: "read_time", Seconds: 120, TargetID: 1}
	b := contract.Batch{VisitorID: strings.Repeat("c", 32), Source: "social", Device: "tablet", Events: []contract.Event{e}}
	for _, change := range []func(*contract.Event){
		func(v *contract.Event) { v.Seconds = 121 }, func(v *contract.Event) { v.Seconds = 0 },
		func(v *contract.Event) { v.Type = "purchase" }, func(v *contract.Event) { v.Type = "article_view" },
		func(v *contract.Event) { v.TargetID = 0 }, func(v *contract.Event) { v.Page = "checkout" },
		func(v *contract.Event) { v.ID = "user@example.com" },
	} {
		bad := e
		change(&bad)
		b.Events = []contract.Event{e, bad}
		require.ErrorIs(t, s.Record(t.Context(), b), ErrInvalid)
	}
	b.Events = make([]contract.Event, 21)
	for i := range b.Events {
		b.Events[i] = e
	}
	require.ErrorIs(t, s.Record(t.Context(), b), ErrInvalid)
	require.Empty(t, r.batches)
	require.Empty(t, r.online)
}

func TestAdReportImport(t *testing.T) {
	r := new(stub)
	s := NewService(r, r)
	s.now = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, zone) }
	csv := "\ufeff\"Date\",Estimated earnings (USD),Impressions,Currency\r\n2025-12-30,\"$1,005.125\",\"1,234\",USD\r\n2025/12/31,0,0,USD\r\nTotal,1005,1234,USD"
	n, err := s.ImportAds(t.Context(), strings.NewReader(csv), "usd")
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.Equal(t, contract.AdDay{Date: "2025-12-30", Revenue: 1005.125, Impressions: 1234, Currency: "USD"}, r.rows[0])
	for _, header := range []string{"日期,展示次数,估算收入（USD）", "日期,曝光次數,預估收益 (USD)"} {
		_, err := s.ImportAds(t.Context(), strings.NewReader(header+"\n2026-01-01,1,0.001"), "USD")
		require.NoError(t, err)
	}
	r.rows = nil
	for _, raw := range []string{
		"Date,Impressions,Estimated earnings (EUR)\n2025-12-30,1,1",
		"Date,Impressions,Estimated earnings,Currency\n2025-12-30,1,1,EUR",
		"Date,Impressions,Estimated earnings\n2025-12-30,1,€1",
	} {
		_, err := s.ImportAds(t.Context(), strings.NewReader(raw), "USD")
		require.ErrorIs(t, err, contract.ErrCurrencyMismatch)
	}
	for _, row := range []string{"2026-01-02,1,1", "2026-01-01,1,NaN", "2026-01-01,-1,1", "2025-12-30,4,5", "2025-12-29,1,1e15", "2025-12-29,1,\"1,23\""} {
		_, err := s.ImportAds(t.Context(), strings.NewReader("Date,Impressions,Estimated earnings\n2025-12-30,1,1\n"+row), "USD")
		require.ErrorIs(t, err, ErrInvalid)
	}
	require.Nil(t, r.rows)
}
