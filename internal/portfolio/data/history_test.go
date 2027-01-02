//nolint:testpackage // test file accesses package internals or test fixtures
package data

import (
	"context"
	"errors"
	"testing"
	"time"
)

type historyRange struct{ from, until time.Time }

type historySource struct {
	calls   []historyRange
	candles []Candle
	err     error
}

func (s *historySource) GetEOD(_ string, from, until time.Time) ([]Candle, error) {
	s.calls = append(s.calls, historyRange{from, until})
	if s.err != nil {
		return nil, s.err
	}
	var result []Candle
	for _, candle := range s.candles {
		if !candle.Time.Before(from) && !candle.Time.After(until) {
			result = append(result, candle)
		}
	}
	return result, nil
}

type historyStore struct {
	candles       map[time.Time]Candle
	from, through time.Time
	saveErr       error
}

func (s *historyStore) GetCachedCandles(_ context.Context, _ string, from, until time.Time) ([]Candle, error) {
	var result []Candle
	for day := from.Truncate(24 * time.Hour); !day.After(until); day = day.AddDate(0, 0, 1) {
		if candle, ok := s.candles[day]; ok {
			result = append(result, candle)
		}
	}
	return result, nil
}

func (s *historyStore) UpsertCandles(_ context.Context, candles []Candle) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	for _, candle := range candles {
		day := candle.Time.UTC().Truncate(24 * time.Hour)
		candle.Time = day
		s.candles[day] = candle
	}
	return nil
}

func (s *historyStore) LatestCandleDate(context.Context, string) (time.Time, error) {
	var latest time.Time
	for date := range s.candles {
		if date.After(latest) {
			latest = date
		}
	}
	return latest, nil
}

func (s *historyStore) CandleHistoryCoverage(context.Context, string) (time.Time, time.Time, error) {
	return s.from, s.through, nil
}

func (s *historyStore) SetCandleHistoryCoverage(_ context.Context, _ string, from, through time.Time) error {
	if s.from.IsZero() || from.Before(s.from) {
		s.from = from
	}
	if through.After(s.through) {
		s.through = through
	}
	return nil
}

func TestHistoryDoesNotRefetchExhaustedPast(t *testing.T) {
	t.Parallel()

	from := time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 1, 15, 15, 0, 0, 0, time.UTC)
	source := &historySource{candles: []Candle{{Time: now.AddDate(0, 0, -1), Close: 10, AdjustedClose: 10}}}
	store := &historyStore{candles: make(map[time.Time]Candle)}
	provider := NewHistoryProvider(source, store)
	for _, date := range []time.Time{now, now.Add(30 * time.Minute), now.Add(2 * time.Hour)} {
		candles, err := provider.History(context.Background(), "A", from, date)
		if err != nil || len(candles) != 1 {
			t.Fatalf("candles=%v err=%v", candles, err)
		}
	}
	if len(source.calls) != 2 || !source.calls[0].from.Equal(from) || !source.calls[1].from.After(from) {
		t.Fatalf("unexpected requests: %+v", source.calls)
	}

	restarted := NewHistoryProvider(source, store)
	if _, err := restarted.History(context.Background(), "A", from, now.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(source.calls) != 3 || !source.calls[2].from.After(from) {
		t.Fatalf("restart refetched history: %+v", source.calls)
	}
}

func TestHistoryDoesNotRecordFailedFetchOrWrite(t *testing.T) {
	t.Parallel()

	from := time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 1, 15, 15, 0, 0, 0, time.UTC)
	source := &historySource{err: errors.New("network")}
	store := &historyStore{candles: make(map[time.Time]Candle)}
	provider := NewHistoryProvider(source, store)
	if _, err := provider.History(context.Background(), "A", from, now); err == nil || !store.from.IsZero() {
		t.Fatal("failed fetch recorded coverage")
	}
	source.err = nil
	store.saveErr = errors.New("storage")
	if _, err := provider.History(context.Background(), "A", from, now); err == nil || !store.from.IsZero() {
		t.Fatal("failed write recorded coverage")
	}
	store.saveErr = nil
	if _, err := provider.History(context.Background(), "A", from, now); err != nil || store.from.IsZero() {
		t.Fatalf("successful empty range not recorded: %v", err)
	}
	if _, err := provider.History(context.Background(), "A", from, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(source.calls) != 4 || !source.calls[3].from.After(from) {
		t.Fatalf("empty historical range fetched again: %+v", source.calls)
	}
}

func TestHistoryRefreshesChangedAdjustedPricesOnce(t *testing.T) {
	t.Parallel()

	from := time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 1, 15, 15, 0, 0, 0, time.UTC)
	source := &historySource{candles: []Candle{{Time: now.AddDate(0, 0, -1), Close: 10, AdjustedClose: 10}}}
	store := &historyStore{candles: make(map[time.Time]Candle)}
	provider := NewHistoryProvider(source, store)
	if _, err := provider.History(context.Background(), "A", from, now); err != nil {
		t.Fatal(err)
	}
	source.candles[0].AdjustedClose = 9
	if _, err := provider.History(context.Background(), "A", from, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.History(context.Background(), "A", from, now.Add(4*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(source.calls) != 4 || !source.calls[2].from.Equal(from) || !source.calls[3].from.After(from) {
		t.Fatalf("unexpected adjusted-history refreshes: %+v", source.calls)
	}
}

func TestHistoryCoverageDoesNotBridgeUnfetchedGaps(t *testing.T) {
	t.Parallel()

	date := func(year int) time.Time { return time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC) }
	source := &historySource{}
	store := &historyStore{candles: make(map[time.Time]Candle), from: date(2020), through: date(2022)}
	provider := NewHistoryProvider(source, store)
	if _, err := provider.History(context.Background(), "A", date(2000), date(2010)); err != nil {
		t.Fatal(err)
	}
	if len(source.calls) != 1 || !source.calls[0].until.Equal(date(2020)) {
		t.Fatalf("backfill failed to reach previous coverage: %+v", source.calls)
	}
	if _, err := provider.History(context.Background(), "A", date(2025), date(2026)); err != nil {
		t.Fatal(err)
	}
	if len(source.calls) != 2 || source.calls[1].from.After(date(2022)) {
		t.Fatalf("refresh skipped an uncovered interval: %+v", source.calls)
	}
	restarted := NewHistoryProvider(source, store)
	if _, err := restarted.History(context.Background(), "A", date(2005), date(2010)); err != nil {
		t.Fatal(err)
	}
	if len(source.calls) != 2 {
		t.Fatalf("covered historical range fetched again: %+v", source.calls)
	}
}
