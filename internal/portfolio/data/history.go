package data

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

const (
	historyDay                     = 24 * time.Hour
	adjustedCloseRelativeTolerance = 1e-7
	adjustedCloseAbsoluteTolerance = 5e-8
)

var errInvalidHistoryRange = errors.New("data.History: invalid symbol or date range")

// HistoryStorer persists the candles and the ranges successfully requested.
type HistoryStorer interface {
	CandleStorer
	CandleHistoryCoverage(ctx context.Context, symbol string) (time.Time, time.Time, error)
	SetCandleHistoryCoverage(ctx context.Context, symbol string, from, through time.Time) error
}

// HistoryProvider recovers missing history once and refreshes recent candles.
type HistoryProvider struct {
	upstream  DataProvider
	store     HistoryStorer
	mu        sync.Mutex
	refreshed map[string]time.Time
}

// NewHistoryProvider creates a persistent historical data loader.
func NewHistoryProvider(upstream DataProvider, store HistoryStorer) *HistoryProvider {
	return &HistoryProvider{
		upstream:  upstream,
		store:     store,
		refreshed: make(map[string]time.Time),
		mu:        sync.Mutex{},
	}
}

// History returns candles from the requested range, including the latest data.
func (p *HistoryProvider) History(
	ctx context.Context, symbol string, from, until time.Time,
) ([]Candle, error) {
	if symbol == "" || from.IsZero() || until.Before(from) {
		return nil, errInvalidHistoryRange
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	err := ctx.Err()
	if err != nil {
		return nil, fmt.Errorf("data.History: %w", err)
	}

	from = from.UTC().Truncate(historyDay)
	until = until.UTC()
	today := until.Truncate(historyDay)

	coveredFrom, coveredThrough, err := p.store.CandleHistoryCoverage(ctx, symbol)
	if err != nil {
		return nil, fmt.Errorf("data.History: read coverage: %w", err)
	}

	needsHistory, needsRecent := p.refreshNeeds(symbol, from, until, today, coveredFrom, coveredThrough)
	if needsHistory || needsRecent {
		err = p.refresh(ctx, symbol, from, until, today, coveredFrom, coveredThrough, needsHistory)
		if err != nil {
			return nil, err
		}

		p.refreshed[symbol] = until
	}

	candles, err := p.store.GetCachedCandles(ctx, symbol, from, until)
	if err != nil {
		return nil, fmt.Errorf("data.History: read candles %s: %w", symbol, err)
	}

	return candles, nil
}

func (p *HistoryProvider) refreshNeeds(
	symbol string, from, until, today, coveredFrom, coveredThrough time.Time,
) (bool, bool) {
	needsHistory := coveredFrom.IsZero() || from.Before(coveredFrom)
	needsRecent := until.After(coveredThrough) && (p.refreshed[symbol].IsZero() ||
		until.Sub(p.refreshed[symbol]) >= time.Hour || today.After(coveredThrough))

	return needsHistory, needsRecent
}

func (p *HistoryProvider) refresh(
	ctx context.Context, symbol string, from, until, today, coveredFrom, coveredThrough time.Time, needsHistory bool,
) error {
	fetchFrom, fetchUntil := refreshRange(from, until, coveredFrom, coveredThrough, needsHistory)

	candles, err := p.fetch(ctx, symbol, fetchFrom, fetchUntil)
	if err != nil {
		return fmt.Errorf("data.History: fetch %s: %w", symbol, err)
	}

	if !needsHistory {
		candles, err = p.refreshAdjustedHistory(ctx, symbol, fetchFrom, until, today, coveredFrom, candles)
		if err != nil {
			return err
		}
	}

	err = p.store.UpsertCandles(ctx, candles)
	if err != nil {
		return fmt.Errorf("data.History: save candles %s: %w", symbol, err)
	}

	err = p.store.SetCandleHistoryCoverage(ctx, symbol, from, today)
	if err != nil {
		return fmt.Errorf("data.History: save coverage %s: %w", symbol, err)
	}

	return nil
}

func refreshRange(from, until, coveredFrom, coveredThrough time.Time, needsHistory bool) (time.Time, time.Time) {
	fetchFrom, fetchUntil := from, until
	if !needsHistory {
		fetchFrom = maxTime(coveredFrom, coveredThrough.AddDate(0, 0, -7))
	} else if !coveredFrom.IsZero() {
		fetchUntil = maxTime(until, coveredFrom)
	}

	return fetchFrom, fetchUntil
}

func (p *HistoryProvider) refreshAdjustedHistory(
	ctx context.Context, symbol string, fetchFrom, until, today, coveredFrom time.Time, fresh []Candle,
) ([]Candle, error) {
	previous, err := p.store.GetCachedCandles(ctx, symbol, fetchFrom, today)
	if err != nil {
		return nil, fmt.Errorf("data.History: read overlapping candles %s: %w", symbol, err)
	}

	if !adjustedHistoryChanged(previous, fresh, today) {
		return fresh, nil
	}

	candles, err := p.fetch(ctx, symbol, coveredFrom, until)
	if err != nil {
		return nil, fmt.Errorf("data.History: refresh adjusted history %s: %w", symbol, err)
	}

	return candles, nil
}

func (p *HistoryProvider) fetch(ctx context.Context, symbol string, from, until time.Time) ([]Candle, error) {
	if provider, ok := p.upstream.(interface {
		GetEODContext(ctx context.Context, symbol string, from, until time.Time) ([]Candle, error)
	}); ok {
		candles, err := provider.GetEODContext(ctx, symbol, from, until)
		if err != nil {
			return nil, fmt.Errorf("data.History: get EOD context %s: %w", symbol, err)
		}

		return candles, nil
	}

	err := ctx.Err()
	if err != nil {
		return nil, fmt.Errorf("data.History: context ended before fetch %s: %w", symbol, err)
	}

	candles, err := p.upstream.GetEOD(symbol, from, until)
	if err != nil {
		return nil, fmt.Errorf("data.History: get EOD %s: %w", symbol, err)
	}

	return candles, nil
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}

	return b
}

func adjustedHistoryChanged(previous, fresh []Candle, today time.Time) bool {
	old := make(map[time.Time]float64, len(previous))
	for _, candle := range previous {
		if candle.AdjustedClose > 0 {
			old[candle.Time.UTC().Truncate(historyDay)] = candle.AdjustedClose
		}
	}

	for _, candle := range fresh {
		day := candle.Time.UTC().Truncate(historyDay)

		value, ok := old[day]
		if ok && day.Before(today) && candle.AdjustedClose > 0 &&
			math.Abs(value-candle.AdjustedClose) > math.Max(
				adjustedCloseRelativeTolerance*math.Abs(value), adjustedCloseAbsoluteTolerance,
			) {
			return true
		}
	}

	return false
}
