package featurizer

import (
	"context"
	"fmt"
	"time"

	"tgragnato.it/orbiter/internal/ml"
	"tgragnato.it/orbiter/internal/portfolio"
	"tgragnato.it/orbiter/internal/portfolio/data"
)

const historyYears = 8 // years of EOD history requested per symbol (~2016 bars)

// watchlistLister is satisfied by any store that exposes watchlist symbol access.
type watchlistLister interface {
	ListWatchlistSymbols(ctx context.Context) ([]string, error)
}

// CurrentSamples returns the latest available labelled feature vector for each
// TAA-eligible holding, including those with Quantity=0 (closed positions
// preserved in the portfolio). The vector is at least forwardDays bars behind
// the latest candle; its Label field should be ignored for inference.
//
// If the store also implements watchlistLister, watchlist symbols are included
// so the TAA engine can emit TypeBuy signals for assets not yet held.
func CurrentSamples(
	ctx context.Context,
	store portfolio.HoldingsStore,
	provider data.DataProvider,
) (map[string]ml.Sample, error) {
	holdings, err := store.ListHoldings(ctx)
	if err != nil {
		return nil, fmt.Errorf("list holdings: %w", err)
	}

	now := time.Now().UTC()
	from := now.AddDate(-historyYears, 0, 0)

	bench := buildBenchmark(holdings, provider, from, now)

	result := make(map[string]ml.Sample)

	seen := make(map[string]bool)

	for _, holding := range holdings {
		if !holding.TAAEnabled || seen[holding.Symbol] {
			continue
		}

		seen[holding.Symbol] = true

		candles, fetchErr := provider.GetEOD(holding.Symbol, from, now)
		if fetchErr != nil || len(candles) < warmupBars+forwardDays+1 {
			continue
		}

		samples := samplesFromCandles(holding.Symbol, candles, bench)
		if len(samples) == 0 {
			continue
		}

		result[holding.Symbol] = samples[len(samples)-1]
	}

	// Also score watchlist symbols so the TAA entry path can emit TypeBuy
	// signals for assets not yet in the portfolio.
	if lister, ok := store.(watchlistLister); ok {
		addCurrentWatchlistSamples(ctx, lister, provider, from, now, seen, bench, result)
	}

	return result, nil
}

// addCurrentWatchlistSamples extends result with the latest available labelled
// feature vectors for watchlist symbols not already represented in seen.
func addCurrentWatchlistSamples(
	ctx context.Context,
	lister watchlistLister,
	provider data.DataProvider,
	from, now time.Time,
	seen map[string]bool,
	bench *benchmark,
	result map[string]ml.Sample,
) {
	syms, err := lister.ListWatchlistSymbols(ctx)
	if err != nil {
		return
	}

	for _, sym := range syms {
		if seen[sym] {
			continue
		}

		seen[sym] = true

		candles, fetchErr := provider.GetEOD(sym, from, now)
		if fetchErr != nil || len(candles) < warmupBars+forwardDays+1 {
			continue
		}

		samples := samplesFromCandles(sym, candles, bench)
		if len(samples) == 0 {
			continue
		}

		result[sym] = samples[len(samples)-1]
	}
}

// ExtractMLSamples fetches historyYears of EOD candles for every active
// holding (Quantity > 0) and converts them into ml.Sample vectors ready for
// walk-forward training. Symbols whose fetch fails or whose history is too
// short are silently skipped so a partial portfolio still yields samples.
//
// If the store also implements watchlistLister, watchlist symbols are included
// in the training set so the model learns their patterns before entry.
func ExtractMLSamples(
	ctx context.Context,
	store portfolio.HoldingsStore,
	provider data.DataProvider,
) ([]ml.Sample, error) {
	holdings, err := store.ListHoldings(ctx)
	if err != nil {
		return nil, fmt.Errorf("list holdings: %w", err)
	}

	now := time.Now().UTC()
	from := now.AddDate(-historyYears, 0, 0)

	bench := buildBenchmark(holdings, provider, from, now)

	seen := make(map[string]bool)

	var all []ml.Sample

	for _, holding := range holdings {
		if holding.Quantity <= 0 || seen[holding.Symbol] {
			continue
		}

		seen[holding.Symbol] = true

		candles, fetchErr := provider.GetEOD(holding.Symbol, from, now)
		if fetchErr != nil || len(candles) < warmupBars+forwardDays+1 {
			continue
		}

		all = append(all, samplesFromCandles(holding.Symbol, candles, bench)...)
	}

	// Include watchlist symbols in the training corpus so the model learns
	// their feature distributions before the user opens a position.
	if lister, ok := store.(watchlistLister); ok {
		all = appendWatchlistSamples(ctx, lister, provider, from, now, seen, bench, all)
	}

	return all, nil
}

// appendWatchlistSamples extends all with training samples for any watchlist
// symbol not already represented in seen.
func appendWatchlistSamples(
	ctx context.Context,
	lister watchlistLister,
	provider data.DataProvider,
	from, now time.Time,
	seen map[string]bool,
	bench *benchmark,
	all []ml.Sample,
) []ml.Sample {
	syms, err := lister.ListWatchlistSymbols(ctx)
	if err != nil {
		return all
	}

	for _, sym := range syms {
		if seen[sym] {
			continue
		}

		seen[sym] = true

		candles, fetchErr := provider.GetEOD(sym, from, now)
		if fetchErr != nil || len(candles) < warmupBars+forwardDays+1 {
			continue
		}

		all = append(all, samplesFromCandles(sym, candles, bench)...)
	}

	return all
}
