//nolint:testpackage // accesses unexported symbols: samplesFromCandles, warmupBars, forwardDays
package featurizer

import (
	"context"
	"math"
	"testing"
	"time"

	"tgragnato.it/orbiter/internal/ml"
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

// --- fakes ---

type fakeStore struct {
	holdings []portfolio.Holding
	err      error
}

func (f *fakeStore) ListHoldings(_ context.Context) ([]portfolio.Holding, error) {
	return f.holdings, f.err
}

func (f *fakeStore) ToggleAllocation(_ context.Context, _ int64) error   { return nil }
func (f *fakeStore) ToggleTAAEnabled(_ context.Context, _ string) error  { return nil }
func (f *fakeStore) TotalRealizedPnL(_ context.Context) (float64, error) { return 0, nil }

type fakeProvider struct {
	candles map[string][]data.Candle
	err     error
}

func (f *fakeProvider) GetEOD(ticker string, _, _ time.Time) ([]data.Candle, error) {
	if f.err != nil {
		return nil, f.err
	}

	return f.candles[ticker], nil
}

// syntheticCandles builds count daily candles with a simple linear price trend
// starting at basePrice, so all indicators have valid, non-trivial input.
func syntheticCandles(count int, basePrice float64) []data.Candle {
	candles := make([]data.Candle, count)
	startPrice := basePrice

	for idx := range candles {
		open := startPrice
		closePrice := startPrice * (1 + 0.002*float64(idx%5-2)) // small oscillation
		high := math.Max(open, closePrice) * 1.005
		low := math.Min(open, closePrice) * 0.995
		candles[idx] = data.Candle{
			Ticker:        "TEST",
			Time:          time.Now().AddDate(0, 0, -count+idx),
			Open:          open,
			High:          high,
			Low:           low,
			Close:         closePrice,
			AdjustedClose: closePrice,
			Volume:        0,
			SplitFactor:   0,
			CashDividend:  0,
			Currency:      "",
		}
		startPrice = closePrice
	}

	return candles
}

// --- tests ---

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

	const wantFeatures = 36 // featureCount in internal/ml/sample.go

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

func TestSamplesFromCandlesHeikinAshiNoLookahead(t *testing.T) {
	t.Parallel()

	candles := syntheticCandles(warmupBars+10, 100)

	samplesOrig := samplesFromCandles("TEST", candles, nil)

	// Mutating a future candle must not change earlier samples.
	candles[len(candles)-1].Close *= 100

	samplesMutated := samplesFromCandles("TEST", candles, nil)
	if len(samplesOrig) == 0 || len(samplesMutated) == 0 {
		t.Skip("no samples produced")
	}

	if samplesOrig[0].Features[ml.FeatHA] != samplesMutated[0].Features[ml.FeatHA] {
		t.Errorf("HA signal changed after mutating a future candle: before=%f after=%f",
			samplesOrig[0].Features[ml.FeatHA], samplesMutated[0].Features[ml.FeatHA])
	}
}

func TestBodyRatio(t *testing.T) {
	t.Parallel()

	tests := []struct {
		open, high, low, close float64
		want                   float64
	}{
		{100, 110, 90, 108, 0.4}, // body=(8), range=(20) -> 8/20=0.4
		{100, 110, 90, 92, -0.4}, // body=(-8), range=(20) -> -8/20=-0.4
		{100, 100, 100, 100, 0},  // doji: range=0
	}

	for _, tc := range tests {
		got := bodyRatio(tc.open, tc.high, tc.low, tc.close)
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("bodyRatio(%v,%v,%v,%v) = %f, want %f",
				tc.open, tc.high, tc.low, tc.close, got, tc.want)
		}
	}
}

func TestLogRet(t *testing.T) {
	t.Parallel()

	prices := []float64{100, 110, 121}

	got := logRet(prices, 2, 2)

	want := math.Log(121.0 / 100.0)
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("logRet = %f, want %f", got, want)
	}

	if logRet(prices, 1, 5) != 0 {
		t.Error("out-of-bounds k should return 0")
	}
}

// growthCandles builds count daily candles whose adjusted close grows by a
// constant daily log-return, so multi-horizon momentum has a closed form.
func growthCandles(count int, basePrice, dailyLogRet float64) []data.Candle {
	candles := make([]data.Candle, count)

	for idx := range candles {
		price := basePrice * math.Exp(dailyLogRet*float64(idx))
		candles[idx] = data.Candle{
			Ticker:        "TEST",
			Time:          time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -count+idx),
			Open:          price,
			High:          price * 1.001,
			Low:           price * 0.999,
			Close:         price,
			AdjustedClose: price,
			Volume:        0,
			SplitFactor:   0,
			CashDividend:  0,
			Currency:      "",
		}
	}

	return candles
}

func TestSamplesFromCandlesMediumTermMomentum(t *testing.T) {
	t.Parallel()

	const dailyLogRet = 0.001

	candles := growthCandles(warmupBars+forwardDays+1, 100, dailyLogRet)

	samples := samplesFromCandles("TEST", candles, nil)
	if len(samples) == 0 {
		t.Fatal("expected samples")
	}

	first := samples[0]

	want60 := dailyLogRet * 60
	if math.Abs(first.Features[ml.FeatReturn60]-want60) > 1e-9 {
		t.Errorf("FeatReturn60 = %f, want %f", first.Features[ml.FeatReturn60], want60)
	}

	want120 := dailyLogRet * 120
	if math.Abs(first.Features[ml.FeatReturn120]-want120) > 1e-9 {
		t.Errorf("FeatReturn120 = %f, want %f", first.Features[ml.FeatReturn120], want120)
	}
}

// smaScale returns SMA_period[i] / close[i] for a series growing at a constant
// daily log-return, where the ratio is independent of i.
func smaScale(dailyLogRet float64, period int) float64 {
	sum := 0.0
	for lag := range period {
		sum += math.Exp(-dailyLogRet * float64(lag))
	}

	return sum / float64(period)
}

func TestSamplesFromCandlesPrimaryTrendRegime(t *testing.T) {
	t.Parallel()

	const dailyLogRet = 0.001

	candles := growthCandles(warmupBars+forwardDays+1, 100, dailyLogRet)

	samples := samplesFromCandles("TEST", candles, nil)
	if len(samples) == 0 {
		t.Fatal("expected samples")
	}

	first := samples[0]

	want50 := 1/smaScale(dailyLogRet, sma50Period) - 1
	if math.Abs(first.Features[ml.FeatSMA50]-want50) > 1e-9 {
		t.Errorf("FeatSMA50 = %f, want %f", first.Features[ml.FeatSMA50], want50)
	}

	want200 := 1/smaScale(dailyLogRet, sma200Period) - 1
	if math.Abs(first.Features[ml.FeatSMA200]-want200) > 1e-9 {
		t.Errorf("FeatSMA200 = %f, want %f", first.Features[ml.FeatSMA200], want200)
	}

	// The SMA inherits the geometric growth of the series, so the k-bar slope
	// collapses to exp(k · dailyLogRet) − 1 regardless of the averaging window.
	wantSlope := math.Exp(dailyLogRet*sma50SlopeLag) - 1
	if math.Abs(first.Features[ml.FeatSMA50Slope]-wantSlope) > 1e-9 {
		t.Errorf("FeatSMA50Slope = %f, want %f", first.Features[ml.FeatSMA50Slope], wantSlope)
	}
}

func TestSamplesFromCandlesRescalesRawExtremes(t *testing.T) {
	t.Parallel()

	// A dividend-adjusted series (raw OHLC, adjusted close 10 % below it) must
	// produce the same feature vectors as the same bars already expressed on
	// the adjusted scale. Without the rescaling, true range and directional
	// movement would read the 10 % gap as market range.
	const adjFactor = 0.9

	raw := growthCandles(warmupBars+forwardDays+1, 100, 0.001)

	gapped := make([]data.Candle, len(raw))
	scaled := make([]data.Candle, len(raw))

	for idx, candle := range raw {
		gapped[idx] = candle
		gapped[idx].AdjustedClose = candle.Close * adjFactor

		scaled[idx] = candle
		scaled[idx].Open = candle.Open * adjFactor
		scaled[idx].High = candle.High * adjFactor
		scaled[idx].Low = candle.Low * adjFactor
		scaled[idx].Close = candle.Close * adjFactor
		scaled[idx].AdjustedClose = candle.AdjustedClose * adjFactor
	}

	gotSamples := samplesFromCandles("TEST", gapped, nil)

	wantSamples := samplesFromCandles("TEST", scaled, nil)
	if len(gotSamples) == 0 || len(gotSamples) != len(wantSamples) {
		t.Fatalf("sample counts = %d and %d", len(gotSamples), len(wantSamples))
	}

	for featIdx, want := range wantSamples[0].Features {
		if got := gotSamples[0].Features[featIdx]; math.Abs(got-want) > 1e-9 {
			t.Errorf("feature %d = %f, want %f", featIdx, got, want)
		}
	}
}

func TestSamplesFromCandlesNormalisedATR(t *testing.T) {
	t.Parallel()

	// Flat closes with a fixed 2-point range: the true range is 2 on every bar
	// (high−low dominates both gap terms), so ATR converges to exactly 2 and
	// the normalised feature to 2/100 for both look-back periods.
	const (
		price   = 100.0
		wantATR = 0.02
	)

	numBars := warmupBars + forwardDays + 1
	candles := make([]data.Candle, numBars)

	for idx := range candles {
		candles[idx] = data.Candle{
			Ticker:        "TEST",
			Time:          time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -numBars+idx),
			Open:          price,
			High:          price + 1,
			Low:           price - 1,
			Close:         price,
			AdjustedClose: price,
			Volume:        0,
			SplitFactor:   0,
			CashDividend:  0,
			Currency:      "",
		}
	}

	samples := samplesFromCandles("TEST", candles, nil)
	if len(samples) == 0 {
		t.Fatal("expected samples")
	}

	first := samples[0]

	if math.Abs(first.Features[ml.FeatNormATR14]-wantATR) > 1e-9 {
		t.Errorf("FeatNormATR14 = %f, want %f", first.Features[ml.FeatNormATR14], wantATR)
	}

	if math.Abs(first.Features[ml.FeatNormATR50]-wantATR) > 1e-9 {
		t.Errorf("FeatNormATR50 = %f, want %f", first.Features[ml.FeatNormATR50], wantATR)
	}
}

func TestSamplesFromCandlesVolatilityRatio(t *testing.T) {
	t.Parallel()

	// Alternating returns of ±2d over the 40 bars preceding the short window
	// and ±d inside it: both windows have mean 0, so σ20 = d and
	// σ60 = sqrt((40·4d² + 20·d²)/60) = d·sqrt(3).
	const magnitude = 0.01

	numBars := warmupBars + forwardDays + 1
	candles := make([]data.Candle, numBars)
	price := 100.0

	for idx := range candles {
		if idx > 0 {
			ret := 2 * magnitude
			if idx > warmupBars-volShortWindow {
				ret = magnitude
			}

			if idx%2 != 0 {
				ret = -ret
			}

			price *= math.Exp(ret)
		}

		candles[idx] = data.Candle{
			Ticker:        "TEST",
			Time:          time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -numBars+idx),
			Open:          price,
			High:          price * 1.001,
			Low:           price * 0.999,
			Close:         price,
			AdjustedClose: price,
			Volume:        0,
			SplitFactor:   0,
			CashDividend:  0,
			Currency:      "",
		}
	}

	samples := samplesFromCandles("TEST", candles, nil)
	if len(samples) == 0 {
		t.Fatal("expected samples")
	}

	want := 1 / math.Sqrt(3)
	if got := samples[0].Features[ml.FeatVolRatio]; math.Abs(got-want) > 1e-9 {
		t.Errorf("FeatVolRatio = %f, want %f", got, want)
	}
}

func TestVolRatio(t *testing.T) {
	t.Parallel()

	flat := make([]float64, 100)
	for idx := range flat {
		flat[idx] = 100
	}

	tests := []struct {
		name   string
		closes []float64
		barIdx int
		want   float64
	}{
		{"long window before series start", flat, 10, 0},
		{"zero long-window volatility", flat, 90, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := volRatio(tc.closes, tc.barIdx, volShortWindow, volLongWindow)
			if math.Abs(got-tc.want) > 1e-9 {
				t.Errorf("volRatio = %f, want %f", got, tc.want)
			}
		})
	}
}

func TestSMASlope(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		sma    []float64
		barIdx int
		kBar   int
		want   float64
	}{
		{"rising", []float64{100, 110}, 1, 1, 0.1},
		{"falling", []float64{100, 90}, 1, 1, -0.1},
		{"lag before series start", []float64{100, 110}, 1, 5, 0},
		{"unconverged talib warm-up zero", []float64{0, 110}, 1, 1, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := smaSlope(tc.sma, tc.barIdx, tc.kBar)
			if math.Abs(got-tc.want) > 1e-9 {
				t.Errorf("smaSlope = %f, want %f", got, tc.want)
			}
		})
	}
}

func TestSamplesFromCandlesNilBenchmarkZeroRelReturns(t *testing.T) {
	t.Parallel()

	candles := growthCandles(warmupBars+forwardDays+1, 100, 0.001)

	samples := samplesFromCandles("TEST", candles, nil)
	if len(samples) == 0 {
		t.Fatal("expected samples")
	}

	if samples[0].Features[ml.FeatRelReturn20] != 0 || samples[0].Features[ml.FeatRelReturn60] != 0 {
		t.Errorf("nil benchmark must yield zero relative returns, got %f and %f",
			samples[0].Features[ml.FeatRelReturn20], samples[0].Features[ml.FeatRelReturn60])
	}
}

func TestSamplesFromCandlesRelativeReturnVsBenchmark(t *testing.T) {
	t.Parallel()

	const (
		assetDaily = 0.002
		benchDaily = 0.001
	)

	numBars := warmupBars + forwardDays + 1
	assetCandles := growthCandles(numBars, 100, assetDaily)
	benchCandles := growthCandles(numBars, 50, benchDaily)

	holdings := []portfolio.Holding{{
		ID:             0,
		Symbol:         "BENCH",
		Quantity:       1,
		MarketPrice:    0,
		PMC:            0,
		AllocationType: "",
		TAAEnabled:     false,
		Currency:       "",
	}}
	provider := &fakeProvider{
		candles: map[string][]data.Candle{"BENCH": benchCandles},
		err:     nil,
	}

	bench := buildBenchmark(holdings, provider, time.Time{}, time.Now())
	if bench == nil {
		t.Fatal("expected non-nil benchmark")
	}

	samples := samplesFromCandles("TEST", assetCandles, bench)
	if len(samples) == 0 {
		t.Fatal("expected samples")
	}

	first := samples[0]

	want20 := (assetDaily - benchDaily) * 20
	if math.Abs(first.Features[ml.FeatRelReturn20]-want20) > 1e-6 {
		t.Errorf("FeatRelReturn20 = %f, want %f", first.Features[ml.FeatRelReturn20], want20)
	}

	want60 := (assetDaily - benchDaily) * 60
	if math.Abs(first.Features[ml.FeatRelReturn60]-want60) > 1e-6 {
		t.Errorf("FeatRelReturn60 = %f, want %f", first.Features[ml.FeatRelReturn60], want60)
	}
}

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

func TestEngulfingSignals(t *testing.T) {
	t.Parallel()

	// Bullish engulfing: bearish bar [110->100] then bullish bar [99->112]
	opens := []float64{110, 99}
	closes := []float64{100, 112}

	sig := engulfingSignals(opens, closes)
	if sig[1] != 1 {
		t.Errorf("bullish engulfing signal = %f, want 1", sig[1])
	}

	// Bearish engulfing: bullish [90->100] then bearish [101->89]
	opens2 := []float64{90, 101}
	closes2 := []float64{100, 89}

	sig2 := engulfingSignals(opens2, closes2)
	if sig2[1] != -1 {
		t.Errorf("bearish engulfing signal = %f, want -1", sig2[1])
	}
}

func TestHammerSignals(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                   string
		open, high, low, close float64
		want                   float64
	}{
		{"hammer", 105, 106.5, 100, 106, 1},
		{"inverted hammer", 105, 111, 104.5, 106, -1},
		{"zero body", 105, 106, 100, 105, 0},
		{"no hammer", 105, 107, 104, 106, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := hammerSignal(tt.open, tt.high, tt.low, tt.close); got != tt.want {
				t.Errorf("hammer signal = %f, want %f", got, tt.want)
			}
		})
	}
}
