package featurizer

import (
	"context"
	"fmt"
	"slices"
	"time"

	"tgragnato.it/orbiter/internal/portfolio"
	"tgragnato.it/orbiter/internal/portfolio/data"
)

// HorizonHistoryProvider loads the available market history for one symbol.
type HorizonHistoryProvider interface {
	History(ctx context.Context, symbol string, from, until time.Time) ([]data.Candle, error)
}

// HorizonHistory contains successful histories and per-symbol failures.
type HorizonHistory struct {
	Symbols    []string
	Candles    map[string][]data.Candle
	Currencies map[string]string
	Errors     map[string]error
}

// LoadHorizonHistory loads holdings and watchlist data without conflating errors with zero scores.
func LoadHorizonHistory(
	ctx context.Context, store portfolio.HoldingsStore, provider HorizonHistoryProvider, now time.Time,
) (HorizonHistory, error) {
	symbols, currencies, err := horizonSymbols(ctx, store)
	if err != nil {
		return HorizonHistory{}, err
	}

	result := HorizonHistory{
		Symbols:    symbols,
		Candles:    make(map[string][]data.Candle),
		Currencies: currencies,
		Errors:     make(map[string]error),
	}
	from := time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)

	for _, symbol := range symbols {
		err := ctx.Err()
		if err != nil {
			return HorizonHistory{}, fmt.Errorf("featurizer.LoadHorizonHistory: %w", err)
		}

		candles, currency, fetchErr := loadSymbolHistory(ctx, provider, symbol, from, now)
		if fetchErr != nil {
			result.Errors[symbol] = fetchErr

			continue
		}

		result.Candles[symbol] = candles
		if currency != "" {
			result.Currencies[symbol] = currency
		}
	}

	return result, nil
}

func horizonSymbols(ctx context.Context, store portfolio.HoldingsStore) ([]string, map[string]string, error) {
	holdings, err := store.ListHoldings(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("featurizer.LoadHorizonHistory: list holdings: %w", err)
	}

	seen := make(map[string]bool)
	currencies := make(map[string]string)

	for _, holding := range holdings {
		if holding.TAAEnabled && holding.Symbol != "" {
			seen[holding.Symbol] = true
			if holding.Currency != "" {
				currencies[holding.Symbol] = holding.Currency
			}
		}
	}

	err = addWatchlistSymbols(ctx, store, seen, currencies)
	if err != nil {
		return nil, nil, err
	}

	symbols := make([]string, 0, len(seen))
	for symbol := range seen {
		symbols = append(symbols, symbol)
	}

	slices.Sort(symbols)

	return symbols, currencies, nil
}

func addWatchlistSymbols(
	ctx context.Context, store portfolio.HoldingsStore, seen map[string]bool, currencies map[string]string,
) error {
	switch watchlistStore := store.(type) {
	case portfolio.WatchlistStore:
		items, listErr := watchlistStore.ListWatchlist(ctx)
		if listErr != nil {
			return fmt.Errorf("featurizer.LoadHorizonHistory: list watchlist: %w", listErr)
		}

		for _, item := range items {
			if item.Symbol != "" {
				seen[item.Symbol] = true
				if item.Currency != "" {
					currencies[item.Symbol] = item.Currency
				}
			}
		}
	case watchlistLister:
		watchlist, listErr := watchlistStore.ListWatchlistSymbols(ctx)
		if listErr != nil {
			return fmt.Errorf("featurizer.LoadHorizonHistory: list watchlist: %w", listErr)
		}

		for _, symbol := range watchlist {
			if symbol != "" {
				seen[symbol] = true
			}
		}
	}

	return nil
}

func loadSymbolHistory(
	ctx context.Context, provider HorizonHistoryProvider, symbol string, from, until time.Time,
) ([]data.Candle, string, error) {
	candles, err := provider.History(ctx, symbol, from, until)
	if err != nil {
		return nil, "", fmt.Errorf("featurizer.loadSymbolHistory: %s: %w", symbol, err)
	}

	for _, candle := range candles {
		if candle.Currency != "" {
			return candles, candle.Currency, nil
		}
	}

	return candles, "", nil
}
