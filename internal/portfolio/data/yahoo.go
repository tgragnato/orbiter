package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const defaultYahooBaseURL = "https://query1.finance.yahoo.com"
const bodyReadLimit = 512
const truncateDay = hoursPerDay * time.Hour
const defaultHTTPTimeout = 15 * time.Second

// Sentinel errors for Yahoo Finance data fetching.
var (
	ErrTickerRequired        = errors.New("ticker is required")
	ErrInvalidDateRange      = errors.New("invalid date range: to before from")
	ErrYahooRequestFailed    = errors.New("yahoo request failed")
	ErrYahooAPIError         = errors.New("yahoo api error")
	ErrYahooNoResult         = errors.New("yahoo response has no result")
	ErrYahooMissingQuoteData = errors.New("yahoo response missing quote/adjclose data")
)

// YahooProvider fetches EOD data from Yahoo Finance chart API.
type YahooProvider struct {
	mu      sync.RWMutex
	client  *http.Client
	baseURL string
	apiKey  string
}

// NewYahooProvider creates a provider using a production Yahoo endpoint.
func NewYahooProvider(client *http.Client) *YahooProvider {
	if client == nil {
		client = &http.Client{
			Transport:     nil,
			CheckRedirect: nil,
			Jar:           nil,
			Timeout:       defaultHTTPTimeout,
		}
	}

	return &YahooProvider{
		mu:      sync.RWMutex{},
		client:  client,
		baseURL: defaultYahooBaseURL,
		apiKey:  "",
	}
}

// APIKey returns the current API key.
func (p *YahooProvider) APIKey() string {
	p.mu.RLock()
	defer p.mu.RUnlock()

	return p.apiKey
}

// SetAPIKey dynamically updates the API key used for authenticated Yahoo endpoints.
func (p *YahooProvider) SetAPIKey(apiKey string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.apiKey = strings.TrimSpace(apiKey)
}

// WithAPIKey sets an optional API key for authenticated Yahoo endpoints.
func (p *YahooProvider) WithAPIKey(apiKey string) *YahooProvider {
	p.SetAPIKey(apiKey)

	return p
}

// GetEOD returns daily candles including adjusted close and corporate action fields.
func (p *YahooProvider) GetEOD(ticker string, from, until time.Time) ([]Candle, error) {
	return p.GetEODContext(context.Background(), ticker, from, until)
}

// GetEODContext is the cancellable form of GetEOD.
func (p *YahooProvider) GetEODContext(ctx context.Context, ticker string, from, until time.Time) ([]Candle, error) {
	ticker = strings.TrimSpace(ticker)
	if ticker == "" {
		return nil, ErrTickerRequired
	}

	if until.Before(from) {
		return nil, ErrInvalidDateRange
	}

	requestURL, err := p.buildURL(ticker, from, until)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build yahoo request: %w", err)
	}

	const userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) " +
		"AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.3.1 Safari/605.1.15"
	req.Header.Set("User-Agent", userAgent)

	if key := p.APIKey(); key != "" {
		req.Header.Set("X-Api-Key", key)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("yahoo request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	result, err := readYahooResult(resp)
	if err != nil {
		return nil, err
	}

	candles, err := candlesFromChartResult(ticker, result)
	if err != nil {
		return nil, err
	}

	return candles, nil
}

func readYahooResult(resp *http.Response) (yahooResult, error) {
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, bodyReadLimit))

		return yahooResult{}, fmt.Errorf(
			"%w with status %d: %s", ErrYahooRequestFailed, resp.StatusCode, string(body),
		)
	}

	var payload yahooChartResponse

	err := json.NewDecoder(resp.Body).Decode(&payload)
	if err != nil {
		return yahooResult{}, fmt.Errorf("decode yahoo response: %w", err)
	}

	if payload.Chart.Error != nil {
		return yahooResult{}, fmt.Errorf("%w: %s", ErrYahooAPIError, payload.Chart.Error.Description)
	}

	if len(payload.Chart.Result) == 0 {
		return yahooResult{}, ErrYahooNoResult
	}

	return payload.Chart.Result[0], nil
}

func candlesFromChartResult(ticker string, result yahooResult) ([]Candle, error) {
	if len(result.Indicators.Quote) == 0 || len(result.Indicators.AdjClose) == 0 {
		return nil, ErrYahooMissingQuoteData
	}

	quote := result.Indicators.Quote[0]
	adjClose := result.Indicators.AdjClose[0]
	dividends := parseDividends(result.Events.Dividends)
	splits := parseSplits(result.Events.Splits)
	currency := strings.ToUpper(strings.TrimSpace(result.Meta.Currency))
	candles, matchedDivDates := marketCandles(ticker, currency, result.Timestamp, quote, adjClose, dividends, splits)
	candles = appendUnmatchedDividends(candles, ticker, currency, dividends, matchedDivDates)

	slices.SortFunc(candles, func(a, b Candle) int {
		return a.Time.Compare(b.Time)
	})

	return candles, nil
}

func marketCandles(
	ticker, currency string, timestamps []int64, quote yahooQuote, adjClose yahooAdjustedClose,
	dividends, splits map[int64]float64,
) ([]Candle, map[int64]bool) {
	candles := make([]Candle, 0, len(timestamps))
	matchedDivDates := make(map[int64]bool, len(dividends))

	for idx, timestamp := range timestamps {
		if !quoteIndexAvailable(idx, quote, adjClose) {
			continue
		}

		candleTime := time.Unix(timestamp, 0).UTC()
		dateTS := candleTime.Truncate(truncateDay).Unix()
		candle := Candle{
			Ticker:        ticker,
			Time:          candleTime,
			Open:          *quote.Open[idx],
			High:          *quote.High[idx],
			Low:           *quote.Low[idx],
			Close:         *quote.Close[idx],
			AdjustedClose: *adjClose.AdjClose[idx],
			Volume:        *quote.Volume[idx],
			SplitFactor:   1,
			CashDividend:  0,
			Currency:      currency,
		}

		if dividend, ok := dividends[dateTS]; ok {
			candle.CashDividend = dividend
			matchedDivDates[dateTS] = true
		}

		if splitFactor, ok := splits[dateTS]; ok {
			candle.SplitFactor = splitFactor
		}

		candles = append(candles, candle)
	}

	return candles, matchedDivDates
}

func quoteIndexAvailable(idx int, quote yahooQuote, adjClose yahooAdjustedClose) bool {
	availableLengths := []int{
		len(quote.Open), len(quote.High), len(quote.Low),
		len(quote.Close), len(quote.Volume), len(adjClose.AdjClose),
	}
	if !indexInRange(idx, availableLengths...) {
		return false
	}

	for _, present := range []bool{
		quote.Open[idx] != nil,
		quote.High[idx] != nil,
		quote.Low[idx] != nil,
		quote.Close[idx] != nil,
		quote.Volume[idx] != nil,
		adjClose.AdjClose[idx] != nil,
	} {
		if !present {
			return false
		}
	}

	return true
}

func indexInRange(idx int, lengths ...int) bool {
	for _, length := range lengths {
		if idx >= length {
			return false
		}
	}

	return true
}

func appendUnmatchedDividends(
	candles []Candle, ticker, currency string, dividends map[int64]float64, matched map[int64]bool,
) []Candle {
	for dateTS, amount := range dividends {
		if matched[dateTS] {
			continue
		}

		candles = append(candles, Candle{
			Ticker:        ticker,
			Time:          time.Unix(dateTS, 0).UTC(),
			Open:          0,
			High:          0,
			Low:           0,
			Close:         0,
			AdjustedClose: 0,
			Volume:        0,
			CashDividend:  amount,
			SplitFactor:   1,
			Currency:      currency,
		})
	}

	return candles
}

func (p *YahooProvider) buildURL(ticker string, from, until time.Time) (string, error) {
	base, err := url.Parse(p.baseURL)
	if err != nil {
		return "", fmt.Errorf("invalid base URL: %w", err)
	}

	base.Path = strings.TrimRight(base.Path, "/") + "/v8/finance/chart/" + url.PathEscape(ticker)

	query := base.Query()
	query.Set("interval", "1d")
	query.Set("events", "div,split")
	query.Set("includeAdjustedClose", "true")
	query.Set("period1", strconv.FormatInt(from.UTC().Unix(), 10))
	query.Set("period2", strconv.FormatInt(until.UTC().Unix(), 10))
	base.RawQuery = query.Encode()

	return base.String(), nil
}

func parseDividends(raw map[string]yahooDividendEvent) map[int64]float64 {
	out := make(map[int64]float64, len(raw))
	for _, event := range raw {
		dateTS := time.Unix(event.Date, 0).UTC().Truncate(truncateDay).Unix()
		out[dateTS] = event.Amount
	}

	return out
}

func parseSplits(raw map[string]yahooSplitEvent) map[int64]float64 {
	out := make(map[int64]float64, len(raw))
	for _, event := range raw {
		factor := 1.0
		if event.Denominator > 0 {
			factor = event.Numerator / event.Denominator
		}

		dateTS := time.Unix(event.Date, 0).UTC().Truncate(truncateDay).Unix()
		out[dateTS] = factor
	}

	return out
}

type yahooChartResponse struct {
	Chart struct {
		Result []yahooResult `json:"result"`
		Error  *struct {
			Description string `json:"description"`
		} `json:"error"`
	} `json:"chart"`
}

type yahooResult struct {
	Meta       yahooMeta    `json:"meta"`
	Timestamp  []int64      `json:"timestamp"`
	Indicators yahooMetrics `json:"indicators"`
	Events     yahooEvents  `json:"events"`
}

type yahooMeta struct {
	Currency string `json:"currency"`
}

type yahooMetrics struct {
	Quote    []yahooQuote         `json:"quote"`
	AdjClose []yahooAdjustedClose `json:"adjclose"`
}

type yahooQuote struct {
	Open   []*float64 `json:"open"`
	High   []*float64 `json:"high"`
	Low    []*float64 `json:"low"`
	Close  []*float64 `json:"close"`
	Volume []*int64   `json:"volume"`
}

type yahooAdjustedClose struct {
	AdjClose []*float64 `json:"adjclose"`
}

type yahooEvents struct {
	Dividends map[string]yahooDividendEvent `json:"dividends"`
	Splits    map[string]yahooSplitEvent    `json:"splits"`
}

type yahooDividendEvent struct {
	Date   int64   `json:"date"`
	Amount float64 `json:"amount"`
}

type yahooSplitEvent struct {
	Date        int64   `json:"date"`
	Numerator   float64 `json:"numerator"`
	Denominator float64 `json:"denominator"`
}
