//nolint:testpackage // test file accesses package internals or test fixtures
package featurizer

import (
	"math"
	"testing"
	"time"

	"tgragnato.it/orbiter/internal/ml"
	"tgragnato.it/orbiter/internal/portfolio/data"
)

func TestHorizonSamplesSeparateTrainingAndCurrent(t *testing.T) {
	t.Parallel()

	candles := horizonTestCandles(16)
	samples, current, features, err := HorizonSamples("A", candles, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 7 || len(features) != 4 {
		t.Fatalf("samples=%d features=%v", len(samples), features)
	}

	assertHorizonSampleDates(t, samples[0], candles[4].Time, candles[9].Time)
	assertHorizonSampleLabel(t, samples[0], math.Log(candles[9].Close/candles[4].Close))

	if want := math.Log(candles[15].Close / candles[14].Close); math.Abs(current.Features[ml.FeatReturn1]-want) > 1e-12 {
		t.Fatalf("current return=%v, want %v", current.Features[ml.FeatReturn1], want)
	}
}

func TestHorizonSamplesIgnoreDataOutsideCurrentWindow(t *testing.T) {
	t.Parallel()

	candles := horizonTestCandles(16)
	_, current, _, err := HorizonSamples("A", candles, 5)
	if err != nil {
		t.Fatal(err)
	}
	candles[0].Open, candles[0].High, candles[0].Low, candles[0].Close, candles[0].AdjustedClose = 1, 1, 1, 1, 1
	_, after, _, err := HorizonSamples("A", candles, 5)
	if err != nil {
		t.Fatal(err)
	}
	assertHorizonFeaturesEqual(t, current, after)
}

func TestHorizonSamplesIncludeBeginningOfCurrentWindow(t *testing.T) {
	t.Parallel()

	candles := horizonTestCandles(16)
	_, current, _, err := HorizonSamples("A", candles, 5)
	if err != nil {
		t.Fatal(err)
	}
	candles[11].Open, candles[11].High, candles[11].Low, candles[11].Close, candles[11].AdjustedClose = 90, 90, 90, 90, 90
	_, after, _, err := HorizonSamples("A", candles, 5)
	if err != nil {
		t.Fatal(err)
	}
	if after.Features[ml.FeatWindowReturn] == current.Features[ml.FeatWindowReturn] {
		t.Fatal("the first bar of the requested window did not affect the return feature")
	}
	if after.Features[ml.FeatWindowVol] == current.Features[ml.FeatWindowVol] {
		t.Fatal("the first bar of the requested window did not affect its features")
	}
}

func horizonTestCandles(count int) []data.Candle {
	candles := make([]data.Candle, count)
	for i := range candles {
		closePrice := float64(100 + i)
		candles[i] = data.Candle{
			Time: time.Date(2025, 1, 1+i, 0, 0, 0, 0, time.UTC),
			Open: closePrice - 1, High: closePrice + 1, Low: closePrice - 2,
			Close: closePrice, AdjustedClose: closePrice,
		}
	}

	return candles
}

func assertHorizonSampleDates(t *testing.T, sample ml.TimedSample, asOf, labelEnd time.Time) {
	t.Helper()
	if !sample.AsOf.Equal(asOf) || !sample.LabelEnd.Equal(labelEnd) {
		t.Fatalf("incorrect sample dates: %+v", sample)
	}
}

func assertHorizonSampleLabel(t *testing.T, sample ml.TimedSample, want float64) {
	t.Helper()
	if math.Abs(sample.Sample.Label-want) > 1e-12 {
		t.Fatalf("label=%v, want %v", sample.Sample.Label, want)
	}
}

func assertHorizonFeaturesEqual(t *testing.T, first, second ml.Sample) {
	t.Helper()
	for i := range first.Features {
		if math.Abs(first.Features[i]-second.Features[i]) > 1e-12 {
			t.Fatalf("data outside the current window changed feature %d", i)
		}
	}
}

func TestHorizonSamplesRequireOrderedSufficientData(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	candles := []data.Candle{
		{Time: now, Open: 1, High: 1, Low: 1, Close: 1},
		{Time: now, Open: 2, High: 2, Low: 2, Close: 2},
	}

	if _, _, _, err := HorizonSamples("A", candles, 2); err == nil {
		t.Fatal("expected duplicate dates to fail")
	}
	if _, _, _, err := HorizonSamples("A", candles[:1], 2); err == nil {
		t.Fatal("expected insufficient history to fail")
	}
}

func TestHorizonSamplesRejectInvalidPrices(t *testing.T) {
	t.Parallel()

	candles := []data.Candle{
		{Time: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), Open: 1, High: 1, Low: 1, Close: 1},
		{Time: time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC), Open: math.NaN(), High: 1, Low: 1, Close: 1},
	}
	if _, _, err := HorizonCurrent("A", candles, 2); err == nil {
		t.Fatal("expected invalid candle to make inference unavailable")
	}
}

func TestHorizonSamplesAcceptCloseOutsideRange(t *testing.T) {
	t.Parallel()

	candles := []data.Candle{
		{Time: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), Open: 100, High: 101, Low: 99, Close: 98, AdjustedClose: 98},
		{Time: time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC), Open: 100, High: 101, Low: 99, Close: 100, AdjustedClose: 100},
		{Time: time.Date(2025, 1, 3, 0, 0, 0, 0, time.UTC), Open: 100, High: 101, Low: 99, Close: 100, AdjustedClose: 100},
		{Time: time.Date(2025, 1, 4, 0, 0, 0, 0, time.UTC), Open: 100, High: 101, Low: 99, Close: 102, AdjustedClose: 102},
	}

	samples, current, _, err := HorizonSamples("A", candles, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 1 || math.Abs(samples[0].Sample.Label-math.Log(102.0/100.0)) > 1e-12 {
		t.Fatalf("close was not retained for training: %+v", samples)
	}
	if current.Features[ml.FeatScalper] != 1 || math.Abs(current.Features[ml.FeatReturn1]-math.Log(102.0/100.0)) > 1e-12 {
		t.Fatalf("close was not retained for inference: %+v", current.Features)
	}
	candles[3].Open = 102
	if _, _, err := HorizonCurrent("A", candles, 2); err == nil {
		t.Fatal("expected opening price outside high-low range to fail")
	}
}

func TestHorizonSamplesUseFXForBaseCurrencyLabels(t *testing.T) {
	t.Parallel()

	candles := make([]data.Candle, 4)
	for i, price := range []float64{100, 101, 103, 104} {
		candles[i] = data.Candle{
			Time: time.Date(2025, 1, 1+i, 0, 0, 0, 0, time.UTC),
			Open: price - 1, High: price + 1, Low: price - 2, Close: price, AdjustedClose: price,
		}
	}
	rates := []float64{1, 1.05, 1.08, 1.1}
	samples, current, features, err := HorizonSamplesWithFXRates("A", candles, 2, rates)
	if err != nil {
		t.Fatal(err)
	}
	wantLabel := math.Log(104.0/101.0) + math.Log(1.1/1.05)
	if len(samples) != 1 || math.Abs(samples[0].Sample.Label-wantLabel) > 1e-12 {
		t.Fatalf("base-currency label=%+v, want %v", samples, wantLabel)
	}
	if math.Abs(samples[0].Sample.Features[ml.FeatWindowFXReturn]-math.Log(1.05)) > 1e-12 ||
		math.Abs(current.Features[ml.FeatWindowFXReturn]-math.Log(1.1/1.08)) > 1e-12 {
		t.Fatalf("unexpected input-window FX feature: train=%v current=%v",
			samples[0].Sample.Features[ml.FeatWindowFXReturn], current.Features[ml.FeatWindowFXReturn])
	}
	if len(features) != 5 || features[len(features)-1] != ml.FeatWindowFXReturn {
		t.Fatalf("FX feature not selected for training: %v", features)
	}
	if _, _, err := HorizonCurrentWithFXRates("A", candles, 2, []float64{1, 1, 0, 0}); err == nil {
		t.Fatal("expected missing current FX rate to make inference unavailable")
	}
}
