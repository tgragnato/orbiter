//nolint:testpackage // accesses unexported symbols: samplesFromCandles, warmupBars, forwardDays
package featurizer

import (
	"math"
	"testing"
	"time"

	"tgragnato.it/orbiter/internal/ml"
	"tgragnato.it/orbiter/internal/portfolio"
	"tgragnato.it/orbiter/internal/portfolio/data"
)

// --- fakes ---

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

func TestSamplesFromCandlesHammerFeature(t *testing.T) {
	t.Parallel()

	candles := syntheticCandles(warmupBars+forwardDays+3, 100)
	for i := range candles {
		candles[i].Time = time.Date(2020, 1, 1+i, 0, 0, 0, 0, time.UTC)
	}

	candles[warmupBars].Open, candles[warmupBars].High = 210, 213
	candles[warmupBars].Low, candles[warmupBars].Close = 200, 212
	candles[warmupBars].AdjustedClose = 106
	candles[warmupBars+1].Open, candles[warmupBars+1].High = 105, 111
	candles[warmupBars+1].Low, candles[warmupBars+1].Close = 104.5, 106
	candles[warmupBars+1].AdjustedClose = 106
	candles[warmupBars+2].Open, candles[warmupBars+2].High = 105, 107
	candles[warmupBars+2].Low, candles[warmupBars+2].Close = 104, 106
	candles[warmupBars+2].AdjustedClose = 106

	samples := samplesFromCandles("TEST", candles, nil)
	want := []float64{0.01, -0.01, 0}
	if len(samples) != len(want) {
		t.Fatalf("got %d samples, want %d", len(samples), len(want))
	}

	for i, sample := range samples {
		if got := sample.Features[ml.FeatLowCandle]; got != want[i] {
			t.Errorf("sample %d hammer feature = %v, want %v", i, got, want[i])
		}
	}

	wantFeatures := [36]float64{
		0.85112069838728677, 1, 0.44887210733908589, 0.058193196253333482, 0.01,
		0, 0, 0.0482165134865081, 0.15384615384615385, 0.059068913564031336,
		0.063056934825568831, 0.062996934417564446, 4.2671123002361613, 0, 0,
		-1.6800097967551795, 0.56928533156175964, 0, -1, -0.35704407821149226,
		0.39393939393939392, 0, -1, 0.93483915193386324, 0.6847661563542019,
		0.059999999999999998, 0, 0, 0.062836933329553465, 0.062596931697536884,
		0.063612723533231899, 0.064331762727162387, 0.0012619881117546289,
		0.01525251529249084, 0.012654031857527075, 1.6280925845016556,
	}
	for i, expected := range wantFeatures {
		if got := samples[0].Features[i]; math.IsNaN(got) || math.Abs(got-expected) > 1e-12 {
			t.Errorf("feature %d = %.17g, want %.17g", i, got, expected)
		}
	}
	if wantLabel := -0.063096935097571569; math.Abs(samples[0].Label-wantLabel) > 1e-12 {
		t.Errorf("label = %.17g, want %.17g", samples[0].Label, wantLabel)
	}
}

func TestSamplesFromCandlesFeatureScoresAreClipped(t *testing.T) {
	t.Parallel()

	candles := growthCandles(warmupBars+forwardDays+1, 100, 0)
	candles[warmupBars].Open = 300
	candles[warmupBars].High = 300
	candles[warmupBars].Low = 300
	candles[warmupBars].Close = 300
	candles[warmupBars].AdjustedClose = 300

	samples := samplesFromCandles("TEST", candles, nil)
	if len(samples) != 1 {
		t.Fatalf("got %d samples, want 1", len(samples))
	}
	for _, index := range []int{ml.FeatSMA10, ml.FeatHA} {
		if got := samples[0].Features[index]; got != 1 {
			t.Errorf("feature %d = %v, want 1", index, got)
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
