package fx

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	hoursPerDay    = 24
	historyGapDays = 7
	historyGap     = historyGapDays * hoursPerDay * time.Hour
)

var (
	// ErrNoRateAvailable is returned when no exchange rate can be found for a pair on a given date.
	ErrNoRateAvailable        = errors.New("fx: no rate available")
	errInvalidHistoricalRates = errors.New("fx: historical rates: invalid pair or date range")
	errInvalidCurrencyPair    = errors.New("fx: historical rate: invalid currency pair")
	errInvalidRateDate        = errors.New("fx: historical rate: invalid date or maximum age")
)

// cacheKey uniquely identifies a (base, quote, UTC-day) tuple.
type cacheKey struct {
	base  string
	quote string
	day   time.Time // always UTC midnight
}

// Service combines a Provider and a Store to offer currency conversion with an
// in-memory cache. Historical rates (dates strictly before today) are cached
// permanently because they cannot change. Today's rate is re-fetched on every
// SyncRates call so it stays current.
type Service struct {
	provider Provider
	store    Store
	cache    map[cacheKey]float64
	mu       sync.RWMutex
}

// NewService creates an FX service backed by the given provider and store.
func NewService(provider Provider, store Store) *Service {
	return &Service{
		provider: provider,
		store:    store,
		cache:    make(map[cacheKey]float64),
		mu:       sync.RWMutex{},
	}
}

// Convert returns amount expressed in fromCurrency converted to toCurrency on
// the given date, using the rate convention 1 base = Rate quote.
//
// Lookup order:
//  1. In-memory cache.
//  2. DB store (exact date, then nearest prior date for weekend/holiday fill).
//  3. Live fetch from provider, persisted to store and cache.
//
// If fromCurrency == toCurrency, amount is returned unchanged.
func (s *Service) Convert(
	ctx context.Context, amount float64, fromCurrency, toCurrency string, date time.Time,
) (float64, error) {
	from := strings.ToUpper(strings.TrimSpace(fromCurrency))
	toCurr := strings.ToUpper(strings.TrimSpace(toCurrency))

	if from == toCurr {
		return amount, nil
	}

	rate, err := s.rateFor(ctx, from, toCurr, date)
	if err != nil {
		return 0, err
	}

	return amount * rate, nil
}

// SyncRates fetches the rate series for (base→quote) over [from, until] from the
// provider, persists them to the store, and warms the in-memory cache. Today's
// rates are evicted from the cache before fetching so they are always fresh.
func (s *Service) SyncRates(ctx context.Context, base, quote string, from, until time.Time) error {
	base = strings.ToUpper(strings.TrimSpace(base))
	quote = strings.ToUpper(strings.TrimSpace(quote))

	if base == quote {
		return nil
	}

	today := time.Now().UTC().Truncate(hoursPerDay * time.Hour)

	s.mu.Lock()
	delete(s.cache, cacheKey{base: base, quote: quote, day: today})
	s.mu.Unlock()

	rates, err := s.provider.GetRates(base, quote, from, until)
	if err != nil {
		return fmt.Errorf("fx: sync rates %s/%s: %w", base, quote, err)
	}

	if len(rates) == 0 {
		return nil
	}

	upsertErr := s.store.UpsertRates(ctx, rates)
	if upsertErr != nil {
		return fmt.Errorf("fx: upsert synced rates: %w", upsertErr)
	}

	s.mu.Lock()
	for _, r := range rates {
		key := cacheKey{base: r.BaseCurrency, quote: r.QuoteCurrency, day: r.Date.UTC().Truncate(hoursPerDay * time.Hour)}
		s.cache[key] = r.Rate
	}
	s.mu.Unlock()

	return nil
}

// HistoricalRates returns stored rates for a pair, fetching missing range
// boundaries from the provider and persisting any newly available data.
func (s *Service) HistoricalRates(
	ctx context.Context, base, quote string, from, until time.Time,
) ([]Rate, error) {
	base = strings.ToUpper(strings.TrimSpace(base))

	quote = strings.ToUpper(strings.TrimSpace(quote))
	if base == "" || quote == "" || from.IsZero() || until.Before(from) {
		return nil, errInvalidHistoricalRates
	}

	if base == quote {
		return []Rate{{BaseCurrency: base, QuoteCurrency: quote, Date: from.UTC(), Rate: 1}}, nil
	}

	fromDay := from.UTC().Truncate(hoursPerDay * time.Hour)
	untilDay := until.UTC().Truncate(hoursPerDay * time.Hour)

	stored, err := s.store.GetRates(ctx, base, quote, fromDay, untilDay)
	if err != nil {
		return nil, fmt.Errorf("fx: historical rates: read stored data: %w", err)
	}

	fetchFrom, needsFetch := historicalFetchRange(stored, fromDay, untilDay)
	if needsFetch {
		stored, err = s.fetchHistoricalRates(ctx, base, quote, fetchFrom, untilDay, fromDay, stored)
		if err != nil {
			return nil, err
		}
	}

	if len(stored) == 0 {
		return nil, fmt.Errorf("fx: no historical rates for %s/%s: %w", base, quote, ErrNoRateAvailable)
	}

	return stored, nil
}

func historicalFetchRange(stored []Rate, from, until time.Time) (time.Time, bool) {
	if len(stored) == 0 {
		return from, true
	}

	firstDay := stored[0].Date.UTC().Truncate(hoursPerDay * time.Hour)
	lastDay := stored[len(stored)-1].Date.UTC().Truncate(hoursPerDay * time.Hour)
	needsOlder := firstDay.Sub(from) > historyGap
	needsRecent := until.Sub(lastDay) > historyGap
	needsFetch := needsOlder || needsRecent || hasRateGap(stored, historyGap)

	fetchFrom := from
	if !needsOlder && needsRecent {
		fetchFrom = maxRateDate(from, lastDay.AddDate(0, 0, -historyGapDays))
	}

	return fetchFrom, needsFetch
}

// HistoricalRate returns the latest rate at or before date if it is no older
// than maxAge. It supports inverse pairs when the requested direction is unavailable.
func (s *Service) HistoricalRate(
	ctx context.Context, base, quote string, date time.Time, maxAge time.Duration,
) (float64, error) {
	base = strings.ToUpper(strings.TrimSpace(base))

	quote = strings.ToUpper(strings.TrimSpace(quote))
	if base == "" || quote == "" {
		return 0, errInvalidCurrencyPair
	}

	if base == quote {
		return 1, nil
	}

	if date.IsZero() || maxAge <= 0 {
		return 0, errInvalidRateDate
	}

	rate, err := s.historicalRate(ctx, base, quote, date, maxAge)
	if err == nil {
		return rate, nil
	}

	if !errors.Is(err, ErrNoRateAvailable) {
		return 0, err
	}

	inverse, inverseErr := s.historicalRate(ctx, quote, base, date, maxAge)
	if inverseErr != nil {
		return 0, fmt.Errorf(
			"fx: historical rate %s/%s: direct lookup: %w; inverse lookup: %w", base, quote, err, inverseErr,
		)
	}

	return 1 / inverse, nil
}

func (s *Service) historicalRate(
	ctx context.Context, base, quote string, date time.Time, maxAge time.Duration,
) (float64, error) {
	day := date.UTC().Truncate(hoursPerDay * time.Hour)

	rates, err := s.HistoricalRates(ctx, base, quote, day.Add(-maxAge), day)
	if err != nil {
		return 0, err
	}

	for _, rate := range slices.Backward(rates) {
		age := day.Sub(rate.Date.UTC().Truncate(hoursPerDay * time.Hour))
		if age >= 0 && age <= maxAge && rate.Rate > 0 && !math.IsNaN(rate.Rate) && !math.IsInf(rate.Rate, 0) {
			return rate.Rate, nil
		}
	}

	return 0, fmt.Errorf(
		"fx: no recent rate for %s/%s on %s: %w",
		base, quote, day.Format("2006-01-02"), ErrNoRateAvailable,
	)
}

func (s *Service) fetchHistoricalRates(
	ctx context.Context, base, quote string, fetchFrom, until, from time.Time, stored []Rate,
) ([]Rate, error) {
	fresh, err := s.provider.GetRates(base, quote, fetchFrom, until)
	if err != nil {
		return nil, fmt.Errorf("fx: historical rates: fetch %s/%s: %w", base, quote, err)
	}

	fresh, invalidRates := validHistoricalRates(fresh, base, quote, fetchFrom, until)
	if invalidRates > 0 {
		slog.Warn("fx: ignored invalid historical rate rows", "base", base, "quote", quote, "count", invalidRates)
	}

	if len(fresh) == 0 {
		return stored, nil
	}

	err = s.persistHistoricalRates(ctx, base, quote, fresh)
	if err != nil {
		return nil, err
	}

	return mergeRates(stored, fresh, from, until), nil
}

func (s *Service) persistHistoricalRates(ctx context.Context, base, quote string, rates []Rate) error {
	err := s.store.UpsertRates(ctx, rates)
	if err != nil {
		return fmt.Errorf("fx: historical rates: persist %s/%s: %w", base, quote, err)
	}

	s.mu.Lock()
	for _, rate := range rates {
		day := rate.Date.UTC().Truncate(hoursPerDay * time.Hour)
		s.cache[cacheKey{base: base, quote: quote, day: day}] = rate.Rate
	}
	s.mu.Unlock()

	return nil
}

func hasRateGap(rates []Rate, maxGap time.Duration) bool {
	for i := 1; i < len(rates); i++ {
		if rates[i].Date.Sub(rates[i-1].Date) > maxGap {
			return true
		}
	}

	return false
}

func maxRateDate(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}

	return b
}

func mergeRates(existing, fresh []Rate, from, until time.Time) []Rate {
	byDate := make(map[time.Time]Rate, len(existing)+len(fresh))
	all := make([]Rate, 0, len(existing)+len(fresh))
	all = append(all, existing...)

	all = append(all, fresh...)
	for _, rate := range all {
		day := rate.Date.UTC().Truncate(hoursPerDay * time.Hour)
		if day.Before(from) || day.After(until) || rate.Rate <= 0 {
			continue
		}

		rate.Date = day
		byDate[day] = rate
	}

	result := make([]Rate, 0, len(byDate))
	for _, rate := range byDate {
		result = append(result, rate)
	}

	slices.SortFunc(result, func(a, b Rate) int { return a.Date.Compare(b.Date) })

	return result
}

func validHistoricalRates(rates []Rate, base, quote string, from, until time.Time) ([]Rate, int) {
	valid := make([]Rate, 0, len(rates))
	for _, rate := range rates {
		day := rate.Date.UTC().Truncate(hoursPerDay * time.Hour)
		if !strings.EqualFold(rate.BaseCurrency, base) || !strings.EqualFold(rate.QuoteCurrency, quote) ||
			rate.Date.IsZero() || day.Before(from) || day.After(until) ||
			rate.Rate <= 0 || math.IsNaN(rate.Rate) || math.IsInf(rate.Rate, 0) {
			continue
		}

		rate.BaseCurrency = base
		rate.QuoteCurrency = quote
		rate.Date = day
		valid = append(valid, rate)
	}

	return valid, len(rates) - len(valid)
}

// rateFor resolves a rate through cache → store → provider, applying an
// inverse fallback when the direct pair is unavailable.
func (s *Service) rateFor(ctx context.Context, from, quoteCurrency string, date time.Time) (float64, error) {
	day := date.UTC().Truncate(hoursPerDay * time.Hour)

	// 1. In-memory cache (direct).
	s.mu.RLock()

	if cachedRate, ok := s.cache[cacheKey{base: from, quote: quoteCurrency, day: day}]; ok {
		s.mu.RUnlock()

		return cachedRate, nil
	}

	s.mu.RUnlock()

	// 2. DB — exact date.
	directRate, directOk, err := s.store.GetRate(ctx, from, quoteCurrency, day)
	if err != nil {
		return 0, fmt.Errorf("fx: get rate: %w", err)
	}

	if directOk {
		s.warmCache(from, quoteCurrency, day, directRate)

		return directRate, nil
	}

	// 3. DB — nearest prior date (forward-fill over weekends/holidays).
	priorRate, priorOk, err := s.store.GetRateOnOrBefore(ctx, from, quoteCurrency, day)
	if err != nil {
		return 0, fmt.Errorf("fx: get rate on-or-before: %w", err)
	}

	if priorOk {
		// Cache under the requested date so subsequent lookups hit memory.
		s.warmCache(from, quoteCurrency, day, priorRate)

		return priorRate, nil
	}

	// 4. Live fetch from provider.
	rates, err := s.provider.GetRates(from, quoteCurrency, day.AddDate(0, 0, -7), day)
	if err != nil {
		return 0, fmt.Errorf("fx: live fetch %s/%s: %w", from, quoteCurrency, err)
	}

	if len(rates) == 0 {
		return 0, fmt.Errorf("fx: no rate available for %s/%s on %s: %w",
			from, quoteCurrency, day.Format("2006-01-02"), ErrNoRateAvailable)
	}

	storeErr := s.store.UpsertRates(ctx, rates)
	if storeErr != nil {
		slog.Warn("fx: live rate persist failed, using in-memory value", "from", from, "to", quoteCurrency, "error", storeErr)
	}

	// Use the last (most recent) rate in the fetched series.
	last := rates[len(rates)-1]
	s.warmCache(from, quoteCurrency, day, last.Rate)

	return last.Rate, nil
}

func (s *Service) warmCache(from, to string, day time.Time, rate float64) {
	s.mu.Lock()
	s.cache[cacheKey{base: from, quote: to, day: day}] = rate
	s.mu.Unlock()
}
