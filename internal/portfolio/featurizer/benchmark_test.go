//nolint:testpackage // accesses unexported benchmark and shared test fixtures
package featurizer

import (
	"math"
	"testing"
	"time"

	"tgragnato.it/orbiter/internal/portfolio"
	"tgragnato.it/orbiter/internal/portfolio/data"
)

func TestBuildBenchmarkFallsBackWhenPortfolioEmpty(t *testing.T) {
	t.Parallel()

	provider := &fakeProvider{
		candles: map[string][]data.Candle{
			"EXUS.MI": growthCandles(200, 100, 0.001),
		},
		err: nil,
	}

	bench := buildBenchmark(nil, provider, time.Time{}, time.Now())
	if bench == nil {
		t.Fatal("expected fallback benchmark from EXUS.MI, got nil")
	}
}

func TestBuildBenchmarkNilWhenNoDataAvailable(t *testing.T) {
	t.Parallel()

	provider := &fakeProvider{candles: map[string][]data.Candle{}, err: nil}

	bench := buildBenchmark(nil, provider, time.Time{}, time.Now())
	if bench != nil {
		t.Fatal("expected nil benchmark when no series is available")
	}
}

func TestBuildBenchmarkEqualWeightsTwoHoldings(t *testing.T) {
	t.Parallel()

	const numBars = 100

	holdings := []portfolio.Holding{
		{
			ID:             0,
			Symbol:         "A",
			Quantity:       1,
			MarketPrice:    0,
			PMC:            0,
			AllocationType: "",
			TAAEnabled:     false,
			Currency:       "",
		},
		{
			ID:             0,
			Symbol:         "B",
			Quantity:       1,
			MarketPrice:    0,
			PMC:            0,
			AllocationType: "",
			TAAEnabled:     false,
			Currency:       "",
		},
	}
	provider := &fakeProvider{
		candles: map[string][]data.Candle{
			"A": growthCandles(numBars, 100, 0.002),
			"B": growthCandles(numBars, 100, 0.000),
		},
		err: nil,
	}

	bench := buildBenchmark(holdings, provider, time.Time{}, time.Now())
	if bench == nil {
		t.Fatal("expected non-nil benchmark")
	}

	// Equal-weight mean of daily log-returns: (0.002 + 0.000) / 2 per day over 20 days.
	from := bench.dates[len(bench.dates)-21]
	to := bench.dates[len(bench.dates)-1]

	got, ok := bench.logRetBetween(from, to)
	if !ok {
		t.Fatal("expected benchmark to cover the window")
	}

	want := 0.001 * 20
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("benchmark 20-day log-return = %f, want %f", got, want)
	}
}
