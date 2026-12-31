package featurizer

import (
	"math"
	"slices"
	"time"

	"tgragnato.it/orbiter/internal/portfolio"
	"tgragnato.it/orbiter/internal/portfolio/data"
	"tgragnato.it/orbiter/pkg/timeseries"
)

const (
	// benchmarkFallbackSymbol is used for FeatRelReturn20/60 when no active
	// holding can supply a benchmark return series (e.g. an empty portfolio).
	benchmarkFallbackSymbol = "EXUS.MI"

	// minBenchmarkCandles is the minimum candle count for a series to
	// contribute daily returns to the portfolio benchmark.
	minBenchmarkCandles = 2
)

// benchmark is a cumulative log-return index of the current portfolio, keyed
// by EOD date. It backs the FeatRelReturn20/60 relative-strength features: the
// benchmark log-return over a window is the difference of the cumulative index
// at the window's endpoints.
//
// The index is built from the equal-weighted mean of the daily log-returns of
// all active holdings (Quantity > 0). Equal weighting avoids mixing quotation
// currencies, which NAV weighting would require converting through FX rates
// unavailable at this layer. When the portfolio has no usable history the
// index falls back to benchmarkFallbackSymbol.
type benchmark struct {
	dates  []time.Time // sorted EOD dates (UTC, day precision)
	cumLog []float64   // cumulative log-return index parallel to dates
}

// logRetBetween returns the benchmark log-return between two dates, or false
// when either date precedes the benchmark history.
func (b *benchmark) logRetBetween(from, to time.Time) (float64, bool) {
	valueAt0, ok0 := b.valueAt(from)

	valueAt1, ok1 := b.valueAt(to)
	if !ok0 || !ok1 {
		return 0, false
	}

	return valueAt1 - valueAt0, true
}

// valueAt returns the cumulative index at the latest benchmark date <= date.
func (b *benchmark) valueAt(date time.Time) (float64, bool) {
	idx, found := slices.BinarySearchFunc(b.dates, date, func(a, b time.Time) int {
		return a.Compare(b)
	})

	if found {
		return b.cumLog[idx], true
	}

	if idx == 0 {
		return 0, false
	}

	return b.cumLog[idx-1], true
}

// buildBenchmark constructs the portfolio benchmark index from active
// holdings. Symbols whose fetch fails or whose history is too short are
// skipped; when no holding contributes, benchmarkFallbackSymbol is used.
// Returns nil when no series at all is available — callers must treat a nil
// benchmark as "relative-strength features unavailable" (feature value 0).
func buildBenchmark( //nolint:cyclop,funlen // inherently long due to the complexity
	holdings []portfolio.Holding,
	provider data.DataProvider,
	from, now time.Time,
) *benchmark {
	type agg struct {
		sum float64
		n   int
	}

	daily := make(map[time.Time]*agg)

	addSeries := func(candles []data.Candle) bool {
		added := false

		for candleIdx := 1; candleIdx < len(candles); candleIdx++ {
			prev := adjClose(candles[candleIdx-1])

			curr := adjClose(candles[candleIdx])
			if prev <= 0 || curr <= 0 {
				continue
			}

			date := eodDate(candles[candleIdx].Time)

			entry, ok := daily[date]
			if !ok {
				entry = &agg{sum: 0, n: 0}
				daily[date] = entry
			}

			entry.sum += math.Log(curr / prev)
			entry.n++
			added = true
		}

		return added
	}

	seen := make(map[string]bool)
	contributed := false

	for _, holding := range holdings {
		if holding.Quantity <= 0 || seen[holding.Symbol] {
			continue
		}

		seen[holding.Symbol] = true

		candles, err := provider.GetEOD(holding.Symbol, from, now)
		if err != nil || len(candles) < minBenchmarkCandles {
			continue
		}

		if addSeries(candles) {
			contributed = true
		}
	}

	if !contributed {
		candles, err := provider.GetEOD(benchmarkFallbackSymbol, from, now)
		if err != nil || len(candles) < minBenchmarkCandles || !addSeries(candles) {
			return nil
		}
	}

	dates := make([]time.Time, 0, len(daily))
	for date := range daily {
		dates = append(dates, date)
	}

	slices.SortFunc(dates, func(a, b time.Time) int {
		return a.Compare(b)
	})

	cumLog := make([]float64, len(dates))
	total := 0.0

	for dateIdx, date := range dates {
		entry := daily[date]
		total += entry.sum / float64(entry.n)
		cumLog[dateIdx] = total
	}

	return &benchmark{dates: dates, cumLog: cumLog}
}

// adjClose returns the adjusted close, falling back to the raw close when the
// provider did not supply an adjusted value.
func adjClose(candle data.Candle) float64 {
	if candle.AdjustedClose > 0 {
		return candle.AdjustedClose
	}

	return candle.Close
}

// eodDate truncates a candle timestamp to UTC day precision so series from
// exchanges in different timezones align on the same benchmark date.
func eodDate(t time.Time) time.Time {
	return t.UTC().Truncate(eodHours * time.Hour)
}

// relLogRet returns the asset's k-bar log-return minus the portfolio
// benchmark log-return over the same calendar window. Returns 0 when the
// asset return is unavailable or the benchmark does not cover the window,
// consistent with the other features' degrade-to-zero convention.
func relLogRet(closes []float64, candles []data.Candle, barIdx, kBar int, bench *benchmark) float64 {
	if bench == nil || barIdx < kBar {
		return 0
	}

	assetRet := timeseries.LogReturn(closes, barIdx, kBar)
	if assetRet == 0 && closes[barIdx-kBar] <= 0 {
		return 0
	}

	benchRet, ok := bench.logRetBetween(eodDate(candles[barIdx-kBar].Time), eodDate(candles[barIdx].Time))
	if !ok {
		return 0
	}

	return assetRet - benchRet
}
