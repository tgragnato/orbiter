//nolint:testpackage // accesses unexported test fixtures and featurizer constants
package featurizer

import (
	"context"
	"math"
	"testing"
	"time"

	"tgragnato.it/orbiter/internal/portfolio"
	"tgragnato.it/orbiter/internal/portfolio/data"
)

const (
	symbolETF1   = "ETF1"
	symbolVWCEMI = "VWCE.MI"

	// testBars is a history length comfortably above the warm-up window so
	// every fixture yields a non-empty sample set.
	testBars = warmupBars + 60
)

type fakeStore struct {
	holdings []portfolio.Holding
	err      error
}

func (f *fakeStore) ListHoldings(_ context.Context) ([]portfolio.Holding, error) {
	return f.holdings, f.err
}

func (f *fakeStore) ToggleAllocation(_ context.Context, _ int64) error { return nil }

func (f *fakeStore) ToggleTAAEnabled(_ context.Context, _ string) error { return nil }

func (f *fakeStore) TotalRealizedPnL(_ context.Context) (float64, error) { return 0, nil }

func TestCurrentSamplesIncludesZeroQtyTAAEnabled(t *testing.T) {
	t.Parallel()

	// Closed position (Quantity=0) with TAAEnabled=true must be included so
	// the TAA entry-signal path can compute conviction for re-entry.
	store := &fakeStore{
		holdings: []portfolio.Holding{
			{
				ID:             0,
				Symbol:         symbolETF1,
				Quantity:       0,
				MarketPrice:    0,
				PMC:            0,
				AllocationType: "",
				TAAEnabled:     true,
				Currency:       "",
			},
		},
		err: nil,
	}
	provider := &fakeProvider{
		candles: map[string][]data.Candle{
			symbolETF1: syntheticCandles(testBars, 100),
		},
		err: nil,
	}

	samples, err := CurrentSamples(context.Background(), store, provider)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, ok := samples[symbolETF1]; !ok {
		t.Error("expected CurrentSamples to include zero-qty TAAEnabled holding for re-entry conviction")
	}
}

func TestCurrentSamplesExcludesTAADisabled(t *testing.T) {
	t.Parallel()

	store := &fakeStore{
		holdings: []portfolio.Holding{
			{
				ID:             0,
				Symbol:         symbolETF1,
				Quantity:       10,
				MarketPrice:    0,
				PMC:            0,
				AllocationType: "",
				TAAEnabled:     false,
				Currency:       "",
			},
		},
		err: nil,
	}
	provider := &fakeProvider{
		candles: map[string][]data.Candle{
			symbolETF1: syntheticCandles(testBars, 100),
		},
		err: nil,
	}

	samples, err := CurrentSamples(context.Background(), store, provider)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, ok := samples[symbolETF1]; ok {
		t.Error("expected CurrentSamples to exclude TAAEnabled=false holding")
	}
}

func TestExtractMLSamplesEmptyHoldings(t *testing.T) {
	t.Parallel()

	store := &fakeStore{holdings: nil, err: nil}
	provider := &fakeProvider{candles: map[string][]data.Candle{}, err: nil}

	samples, err := ExtractMLSamples(context.Background(), store, provider)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(samples) != 0 {
		t.Fatalf("expected 0 samples, got %d", len(samples))
	}
}

func TestExtractMLSamplesSkipsZeroQty(t *testing.T) {
	t.Parallel()

	store := &fakeStore{
		holdings: []portfolio.Holding{
			{
				ID:             0,
				Symbol:         symbolVWCEMI,
				Quantity:       0,
				MarketPrice:    0,
				PMC:            0,
				AllocationType: "",
				TAAEnabled:     false,
				Currency:       "",
			},
		},
		err: nil,
	}
	provider := &fakeProvider{
		candles: map[string][]data.Candle{
			symbolVWCEMI: syntheticCandles(testBars, 100),
		},
		err: nil,
	}

	samples, err := ExtractMLSamples(context.Background(), store, provider)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(samples) != 0 {
		t.Fatalf("expected 0 samples for zero-qty holding, got %d", len(samples))
	}
}

func TestExtractMLSamplesDeduplicatesSymbols(t *testing.T) {
	t.Parallel()

	store := &fakeStore{
		holdings: []portfolio.Holding{
			{
				ID:             0,
				Symbol:         symbolVWCEMI,
				Quantity:       10,
				MarketPrice:    0,
				PMC:            0,
				AllocationType: "",
				TAAEnabled:     false,
				Currency:       "",
			},
			{
				ID:             0,
				Symbol:         symbolVWCEMI,
				Quantity:       5, // duplicate
				MarketPrice:    0,
				PMC:            0,
				AllocationType: "",
				TAAEnabled:     false,
				Currency:       "",
			},
		},
		err: nil,
	}
	candles := syntheticCandles(testBars, 100)
	provider := &fakeProvider{candles: map[string][]data.Candle{symbolVWCEMI: candles}, err: nil}

	samples, err := ExtractMLSamples(context.Background(), store, provider)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Single fetch, not doubled.
	single, _ := ExtractMLSamples(context.Background(), &fakeStore{
		holdings: []portfolio.Holding{
			{
				ID:             0,
				Symbol:         symbolVWCEMI,
				Quantity:       10,
				MarketPrice:    0,
				PMC:            0,
				AllocationType: "",
				TAAEnabled:     false,
				Currency:       "",
			},
		},
		err: nil,
	}, provider)

	if len(samples) != len(single) {
		t.Fatalf("dedup failed: got %d samples for duplicate symbol, want %d", len(samples), len(single))
	}
}

func TestExtractMLSamplesSkipsShortHistory(t *testing.T) {
	t.Parallel()

	store := &fakeStore{
		holdings: []portfolio.Holding{
			{
				ID:             0,
				Symbol:         "SHORT",
				Quantity:       1,
				MarketPrice:    0,
				PMC:            0,
				AllocationType: "",
				TAAEnabled:     false,
				Currency:       "",
			},
		},
		err: nil,
	}
	provider := &fakeProvider{
		candles: map[string][]data.Candle{
			"SHORT": syntheticCandles(warmupBars, 100), // exactly warmupBars — too short
		},
		err: nil,
	}

	samples, err := ExtractMLSamples(context.Background(), store, provider)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(samples) != 0 {
		t.Fatalf("expected 0 samples for short history, got %d", len(samples))
	}
}

func TestExtractMLSamplesProducesSamples(t *testing.T) {
	t.Parallel()

	const nCandles = testBars

	store := &fakeStore{
		holdings: []portfolio.Holding{
			{
				ID:             0,
				Symbol:         symbolETF1,
				Quantity:       10,
				MarketPrice:    0,
				PMC:            0,
				AllocationType: "",
				TAAEnabled:     false,
				Currency:       "",
			},
		},
		err: nil,
	}
	provider := &fakeProvider{
		candles: map[string][]data.Candle{
			symbolETF1: syntheticCandles(nCandles, 100),
		},
		err: nil,
	}

	samples, err := ExtractMLSamples(context.Background(), store, provider)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := nCandles - warmupBars - forwardDays
	if len(samples) != want {
		t.Fatalf("got %d samples, want %d", len(samples), want)
	}
}

func TestExtractMLSamplesFeatureCount(t *testing.T) {
	t.Parallel()

	store := &fakeStore{
		holdings: []portfolio.Holding{
			{
				ID:             0,
				Symbol:         symbolETF1,
				Quantity:       1,
				MarketPrice:    0,
				PMC:            0,
				AllocationType: "",
				TAAEnabled:     false,
				Currency:       "",
			},
		},
		err: nil,
	}
	provider := &fakeProvider{
		candles: map[string][]data.Candle{
			symbolETF1: syntheticCandles(testBars, 50),
		},
		err: nil,
	}

	samples, err := ExtractMLSamples(context.Background(), store, provider)
	if err != nil || len(samples) == 0 {
		t.Fatalf("expected samples, got err=%v len=%d", err, len(samples))
	}

	const wantFeatures = 39 // featureCount in internal/ml/sample.go

	if len(samples[0].Features) != wantFeatures {
		t.Fatalf("feature count = %d, want %d", len(samples[0].Features), wantFeatures)
	}
}

func TestExtractMLSamplesLabelIsForwardReturn(t *testing.T) {
	t.Parallel()

	// Build candles with known prices so we can verify the label.
	// Need warmupBars + forwardDays + 1 to produce exactly one sample.
	numBars := warmupBars + forwardDays + 1
	candles := make([]data.Candle, numBars)

	for barIdx := range candles {
		price := 100.0 + float64(barIdx)
		candles[barIdx] = data.Candle{
			Ticker:        "",
			Open:          price,
			High:          price * 1.01,
			Low:           price * 0.99,
			Close:         price,
			AdjustedClose: price,
			Time:          time.Now().AddDate(0, 0, -numBars+barIdx),
			Volume:        0,
			SplitFactor:   0,
			CashDividend:  0,
			Currency:      "",
		}
	}

	store := &fakeStore{
		holdings: []portfolio.Holding{{
			ID:             0,
			Symbol:         "X",
			Quantity:       1,
			MarketPrice:    0,
			PMC:            0,
			AllocationType: "",
			TAAEnabled:     false,
			Currency:       "",
		}},
		err: nil,
	}
	provider := &fakeProvider{candles: map[string][]data.Candle{"X": candles}, err: nil}

	samples, err := ExtractMLSamples(context.Background(), store, provider)
	if err != nil || len(samples) == 0 {
		t.Fatalf("expected samples, got err=%v len=%d", err, len(samples))
	}

	// First sample covers candles[warmupBars]; label = log(close[warmupBars+forwardDays] / close[warmupBars]).
	wantLabel := math.Log(candles[warmupBars+forwardDays].AdjustedClose / candles[warmupBars].AdjustedClose)
	if math.Abs(samples[0].Label-wantLabel) > 1e-9 {
		t.Fatalf("label = %f, want %f", samples[0].Label, wantLabel)
	}
}

func TestExtractMLSamplesMultipleSymbols(t *testing.T) {
	t.Parallel()

	store := &fakeStore{
		holdings: []portfolio.Holding{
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
		},
		err: nil,
	}
	provider := &fakeProvider{
		candles: map[string][]data.Candle{
			"A": syntheticCandles(testBars, 100),
			"B": syntheticCandles(testBars, 200),
		},
		err: nil,
	}

	samples, err := ExtractMLSamples(context.Background(), store, provider)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := 2 * (testBars - warmupBars - forwardDays)
	if len(samples) != want {
		t.Fatalf("got %d samples, want %d", len(samples), want)
	}
}
