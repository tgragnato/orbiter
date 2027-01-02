//nolint:testpackage // test file accesses package internals or test fixtures
package fx

import (
	"context"
	"errors"
	"testing"
	"time"
)

type memoryRateStore struct{ rates map[string]Rate }

func newMemoryRateStore() *memoryRateStore {
	return &memoryRateStore{rates: make(map[string]Rate)}
}

func (s *memoryRateStore) UpsertRates(_ context.Context, rates []Rate) error {
	for _, rate := range rates {
		s.rates[rate.Date.UTC().Format("2006-01-02")] = rate
	}
	return nil
}

func (s *memoryRateStore) GetRate(_ context.Context, base, quote string, date time.Time) (float64, bool, error) {
	rate, ok := s.rates[date.UTC().Format("2006-01-02")]
	return rate.Rate, ok && rate.BaseCurrency == base && rate.QuoteCurrency == quote, nil
}

func (s *memoryRateStore) GetRateOnOrBefore(
	_ context.Context, base, quote string, date time.Time,
) (float64, bool, error) {
	var found Rate
	for _, rate := range s.rates {
		if rate.BaseCurrency == base && rate.QuoteCurrency == quote && !rate.Date.After(date) && rate.Date.After(found.Date) {
			found = rate
		}
	}
	return found.Rate, !found.Date.IsZero(), nil
}

func (s *memoryRateStore) GetRates(_ context.Context, base, quote string, from, until time.Time) ([]Rate, error) {
	var rates []Rate
	for _, rate := range s.rates {
		if rate.BaseCurrency == base && rate.QuoteCurrency == quote &&
			!rate.Date.Before(from) && !rate.Date.After(until) {
			rates = append(rates, rate)
		}
	}
	return mergeRates(nil, rates, from, until), nil
}

type fakeRateProvider struct {
	rates []Rate
	err   error
	calls int
}

func (p *fakeRateProvider) GetRates(string, string, time.Time, time.Time) ([]Rate, error) {
	p.calls++
	return p.rates, p.err
}

func TestHistoricalRatesFetchesAndPersistsMissingSeries(t *testing.T) {
	t.Parallel()

	from := time.Date(2025, 1, 6, 0, 0, 0, 0, time.UTC)
	until := from.AddDate(0, 0, 4)
	provider := &fakeRateProvider{rates: []Rate{
		{BaseCurrency: "USD", QuoteCurrency: "EUR", Date: from, Rate: 0.95},
		{BaseCurrency: "USD", QuoteCurrency: "EUR", Date: from.AddDate(0, 0, 1), Rate: 0.96},
		{BaseCurrency: "USD", QuoteCurrency: "EUR", Date: until, Rate: 0.97},
	}}
	store := newMemoryRateStore()
	service := NewService(provider, store)

	rates, err := service.HistoricalRates(context.Background(), "usd", "eur", from, until)
	if err != nil {
		t.Fatal(err)
	}
	if len(rates) != 3 || provider.calls != 1 {
		t.Fatalf("rates=%d provider calls=%d", len(rates), provider.calls)
	}
	rates, err = service.HistoricalRates(context.Background(), "USD", "EUR", from, until)
	if err != nil {
		t.Fatal(err)
	}
	if len(rates) != 3 || provider.calls != 1 {
		t.Fatalf("stored rates were fetched again: rates=%d provider calls=%d", len(rates), provider.calls)
	}
}

func TestHistoricalRatesReportsUnavailableSeries(t *testing.T) {
	t.Parallel()

	provider := &fakeRateProvider{err: errors.New("offline")}
	service := NewService(provider, newMemoryRateStore())
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := service.HistoricalRates(context.Background(), "USD", "EUR", from, from.AddDate(0, 0, 1)); err == nil {
		t.Fatal("expected provider failure")
	}

	provider.err = nil
	if _, err := service.HistoricalRates(
		context.Background(), "USD", "EUR", from, from.AddDate(0, 0, 1),
	); !errors.Is(err, ErrNoRateAvailable) {
		t.Fatalf("expected no-rate error, got %v", err)
	}
}

func TestHistoricalRateUsesFreshPriorRateAndRejectsStaleData(t *testing.T) {
	t.Parallel()

	date := time.Date(2025, 2, 10, 0, 0, 0, 0, time.UTC)
	provider := &fakeRateProvider{rates: []Rate{{
		BaseCurrency: "USD", QuoteCurrency: "EUR", Date: date.AddDate(0, 0, -2), Rate: 0.92,
	}}}
	service := NewService(provider, newMemoryRateStore())
	rate, err := service.HistoricalRate(context.Background(), "USD", "EUR", date, 7*24*time.Hour)
	if err != nil || rate != 0.92 {
		t.Fatalf("fresh prior rate = %v, %v", rate, err)
	}

	provider.rates = []Rate{{
		BaseCurrency: "USD", QuoteCurrency: "EUR", Date: date.AddDate(0, 0, -10), Rate: 0.91,
	}}
	staleService := NewService(provider, newMemoryRateStore())
	if _, err := staleService.HistoricalRate(
		context.Background(), "USD", "EUR", date, 7*24*time.Hour,
	); !errors.Is(err, ErrNoRateAvailable) {
		t.Fatalf("expected stale rate to be unavailable, got %v", err)
	}
}
