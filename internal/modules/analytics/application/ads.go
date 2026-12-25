package application

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/modules/analytics/contract"
)

var (
	currencyCode   = regexp.MustCompile("^[A-Z]{3}$")
	earningsHeader = regexp.MustCompile("^(estimated earnings|估算收入|预计收入|预估收入|預估收益|預估收入|預估收益額|估算收益)(?: *[(（]([a-z]{3})[)）])?$")
	amountFormat   = regexp.MustCompile("^-?([0-9]+|[0-9]{1,3}(,[0-9]{3})+)([.][0-9]{1,6})?$")
)

type columns struct{ date, impressions, revenue, currency int }

func parseColumns(header []string, currency string) (columns, error) {
	cols := columns{-1, -1, -1, -1}
	for i, cell := range header {
		name := strings.ToLower(strings.TrimSpace(cell))
		var index *int
		switch name {
		case "currency", "currency code", "币种", "货币", "幣別", "貨幣":
			index = &cols.currency
		case "date", "day", "日期", "天":
			index = &cols.date
		case "impressions", "展示次数", "曝光次數", "曝光次数", "展示次數":
			index = &cols.impressions
		case "site", "sites", "country", "ad unit", "platform", "ad format", "网站", "網站", "国家", "國家", "广告单元", "廣告單元", "平台", "广告格式", "廣告格式":
			return cols, ErrInvalid
		default:
			match := earningsHeader.FindStringSubmatch(name)
			if match == nil {
				continue
			}
			if match[2] != "" && strings.ToUpper(match[2]) != currency {
				return cols, contract.ErrCurrencyMismatch
			}
			index = &cols.revenue
		}
		if *index != -1 {
			return cols, ErrInvalid
		}
		*index = i
	}
	if cols.date < 0 || cols.impressions < 0 || cols.revenue < 0 {
		return cols, ErrInvalid
	}
	return cols, nil
}

func reportDate(raw string) string {
	for _, layout := range []string{time.DateOnly, "2006/1/2", "1/2/2006", "Jan 2, 2006", "2006年1月2日"} {
		if d, err := time.Parse(layout, raw); err == nil && d.Year() >= 2000 {
			return d.Format(time.DateOnly)
		}
	}
	return ""
}

func parseAmount(raw, currency string) (float64, error) {
	raw = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), currency))
	for symbol, code := range map[string]string{"US$": "USD", "$": "USD", "€": "EUR", "£": "GBP", "CN¥": "CNY", "¥": "CNY"} {
		if strings.HasPrefix(raw, symbol) {
			if code != currency {
				return 0, contract.ErrCurrencyMismatch
			}
			raw = strings.TrimSpace(strings.TrimPrefix(raw, symbol))
			break
		}
	}
	if !amountFormat.MatchString(raw) {
		return 0, ErrInvalid
	}
	n, err := strconv.ParseFloat(strings.ReplaceAll(raw, ",", ""), 64)
	if err != nil || n < -1e9 || n > 1e9 {
		return 0, ErrInvalid
	}
	return n, nil
}

// ImportAds validates the entire daily report before replacing any rows.
func (s *Service) ImportAds(ctx context.Context, file io.Reader, currency string) (int, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if !currencyCode.MatchString(currency) {
		return 0, ErrInvalid
	}
	input := bufio.NewReader(file)
	if bom, _ := input.Peek(3); string(bom) == "\ufeff" {
		_, _ = input.Discard(3)
	}
	r := csv.NewReader(input)
	header, err := r.Read()
	if err != nil {
		return 0, ErrInvalid
	}
	cols, err := parseColumns(header, currency)
	if err != nil {
		return 0, err
	}
	today := s.now().In(zone).Format(time.DateOnly)
	seen := map[string]bool{}
	rows := []contract.AdDay{}
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, ErrInvalid
		}
		raw := strings.TrimSpace(row[cols.date])
		switch strings.ToLower(raw) {
		case "total", "totals", "总计", "合计", "總計", "合計":
			continue
		}
		date := reportDate(raw)
		if cols.currency >= 0 && !strings.EqualFold(strings.TrimSpace(row[cols.currency]), currency) {
			return 0, contract.ErrCurrencyMismatch
		}
		if date == "" || date > today || seen[date] {
			return 0, ErrInvalid
		}
		seen[date] = true
		count := strings.TrimSpace(row[cols.impressions])
		if !amountFormat.MatchString(count) {
			return 0, ErrInvalid
		}
		n, err := strconv.ParseInt(strings.ReplaceAll(count, ",", ""), 10, 64)
		if err != nil || n < 0 || n > 1e12 {
			return 0, ErrInvalid
		}
		revenue, err := parseAmount(row[cols.revenue], currency)
		if err != nil {
			return 0, err
		}
		rows = append(rows, contract.AdDay{Date: date, Currency: currency, Impressions: n, Revenue: revenue})
	}
	if len(rows) == 0 {
		return 0, ErrInvalid
	}
	if err := s.repo.ImportAds(ctx, rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}
