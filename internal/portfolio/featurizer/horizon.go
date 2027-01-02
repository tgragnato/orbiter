package featurizer

import (
	"errors"
	"fmt"
	"math"
	"time"

	"tgragnato.it/orbiter/internal/ml"
	"tgragnato.it/orbiter/internal/portfolio/data"
	"tgragnato.it/orbiter/pkg/timeseries"
)

const (
	minimumHorizonBars   = 2
	zScorePeriod         = 20
	volatilityPeriod     = 20
	volatilityBaseline   = 60
	returnTreeBranching  = 2
	horizonReturn5Bars   = 6
	horizonReturn120Bars = 121
)

// ErrInsufficientHorizonHistory indicates that a symbol lacks the requested window.
var ErrInsufficientHorizonHistory = errors.New("insufficient horizon history")

// ErrHorizonFXUnavailable indicates that an FX rate required by a sample is missing.
var ErrHorizonFXUnavailable = errors.New("horizon FX rate unavailable")

var (
	errHorizonWindowTooSmall   = errors.New("featurizer.HorizonSamples: window must contain at least two bars")
	errHorizonInvalidClose     = errors.New("featurizer.HorizonSamples: invalid close")
	errHorizonInvalidOHLC      = errors.New("featurizer.HorizonSamples: invalid OHLC")
	errHorizonInconsistentOHLC = errors.New("featurizer.HorizonSamples: inconsistent OHLC")
	errHorizonMissingTime      = errors.New("featurizer.HorizonSamples: missing candle time")
	errHorizonUnorderedCandles = errors.New("featurizer.HorizonSamples: candles are not strictly ordered")
	errHorizonNonFiniteSample  = errors.New("featurizer.HorizonSamples: non-finite sample")
	errHorizonNonFiniteCurrent = errors.New("featurizer.HorizonSamples: non-finite current sample")
	errHorizonCurrentNonFinite = errors.New("featurizer.HorizonCurrent: non-finite sample")
	errHorizonMismatchedRates  = errors.New("featurizer: mismatched FX rates")
)

// HorizonSamples builds labelled historical samples and an unlabelled current
// sample, using no feature data before the requested window.
func HorizonSamples(symbol string, candles []data.Candle, bars int) ([]ml.TimedSample, ml.Sample, []int, error) {
	return HorizonSamplesWithFXRates(symbol, candles, bars, nil)
}

// HorizonSamplesWithFXRates builds samples whose labels and FX feature use rates
// aligned one-to-one with the input candles. A nil rate slice preserves local-currency labels.
func HorizonSamplesWithFXRates(
	symbol string, candles []data.Candle, bars int, rates []float64,
) ([]ml.TimedSample, ml.Sample, []int, error) {
	valid, closes, err := horizonCandles(symbol, candles, bars)
	if err != nil {
		return nil, ml.Sample{}, nil, err
	}

	validRates, err := validHorizonRates(symbol, candles, rates)
	if err != nil {
		return nil, ml.Sample{}, nil, err
	}

	features := horizonFeatureIndices(bars, validRates != nil)
	squares := horizonReturnSquares(closes)

	samples, err := horizonTrainingSamples(symbol, valid, closes, squares, bars, validRates)
	if err != nil {
		return nil, ml.Sample{}, nil, err
	}

	current, err := horizonCurrentSample(symbol, valid, closes, squares, bars, validRates)
	if err != nil {
		return nil, ml.Sample{}, nil, err
	}

	return samples, current, features, nil
}

func horizonTrainingSamples(
	symbol string, valid []data.Candle, closes []float64, squares returnSquares, bars int, rates []float64,
) ([]ml.TimedSample, error) {
	samples := make([]ml.TimedSample, 0, max(0, len(valid)-2*bars+1))
	for idx := bars - 1; idx+bars < len(valid); idx++ {
		start := idx - bars + 1

		fxReturn, fxLabel, usable := horizonTrainingFXReturns(rates, start, idx, idx+bars)
		if !usable {
			continue
		}

		sample := horizonSample(closes, squares, valid[idx], idx, bars, fxReturn)

		sample.Label = math.Log(closes[idx+bars]) - math.Log(closes[idx]) + fxLabel
		if !finiteSample(sample) {
			return nil, fmt.Errorf("%w for %s at %s", errHorizonNonFiniteSample, symbol, valid[idx].Time)
		}

		samples = append(samples, ml.TimedSample{
			Sample: sample, Symbol: symbol, AsOf: valid[idx].Time.UTC(), LabelEnd: valid[idx+bars].Time.UTC(),
		})
	}

	return samples, nil
}

func horizonTrainingFXReturns(rates []float64, start, index, labelEnd int) (float64, float64, bool) {
	if rates == nil {
		return 0, 0, true
	}

	if !validFXRate(rates[start]) || !validFXRate(rates[index]) || !validFXRate(rates[labelEnd]) {
		return 0, 0, false
	}

	return math.Log(rates[index] / rates[start]), math.Log(rates[labelEnd] / rates[index]), true
}

func horizonCurrentSample(
	symbol string, valid []data.Candle, closes []float64, squares returnSquares, bars int, rates []float64,
) (ml.Sample, error) {
	last := len(valid) - 1
	fxReturn := 0.0

	if rates != nil {
		start := last - bars + 1
		if !validFXRate(rates[start]) || !validFXRate(rates[last]) {
			return ml.Sample{}, fmt.Errorf(
				"featurizer.HorizonSamples: current FX rate for %s: %w", symbol, ErrHorizonFXUnavailable,
			)
		}

		fxReturn = math.Log(rates[last] / rates[start])
	}

	current := horizonSample(closes, squares, valid[last], last, bars, fxReturn)
	if !finiteSample(current) {
		return ml.Sample{}, fmt.Errorf("%w for %s", errHorizonNonFiniteCurrent, symbol)
	}

	return current, nil
}

// HorizonCurrent returns the most recent unlabelled sample for a forecast window.
func HorizonCurrent(symbol string, candles []data.Candle, bars int) (ml.Sample, time.Time, error) {
	return HorizonCurrentWithFXRates(symbol, candles, bars, nil)
}

// HorizonCurrentWithFXRates builds the current sample using rates aligned to the input candles.
func HorizonCurrentWithFXRates(
	symbol string, candles []data.Candle, bars int, rates []float64,
) (ml.Sample, time.Time, error) {
	valid, closes, err := horizonCandles(symbol, candles, bars)
	if err != nil {
		return ml.Sample{}, time.Time{}, err
	}

	validRates, err := validHorizonRates(symbol, candles, rates)
	if err != nil {
		return ml.Sample{}, time.Time{}, err
	}

	last := len(valid) - 1

	sample, err := horizonCurrentOnlySample(symbol, valid, closes, bars, validRates)
	if err != nil {
		return ml.Sample{}, time.Time{}, err
	}

	return sample, valid[last].Time.UTC(), nil
}

func horizonCurrentOnlySample(
	symbol string, valid []data.Candle, closes []float64, bars int, rates []float64,
) (ml.Sample, error) {
	last := len(valid) - 1
	fxReturn := 0.0

	if rates != nil {
		start := last - bars + 1
		if !validFXRate(rates[start]) || !validFXRate(rates[last]) {
			return ml.Sample{}, fmt.Errorf(
				"featurizer.HorizonCurrent: FX rate for %s: %w", symbol, ErrHorizonFXUnavailable,
			)
		}

		fxReturn = math.Log(rates[last] / rates[start])
	}

	sample := horizonSample(closes, horizonReturnSquares(closes), valid[last], last, bars, fxReturn)
	if !finiteSample(sample) {
		return ml.Sample{}, fmt.Errorf("%w for %s", errHorizonCurrentNonFinite, symbol)
	}

	return sample, nil
}

func validHorizonRates(symbol string, candles []data.Candle, rates []float64) ([]float64, error) {
	if rates == nil {
		return nil, nil
	}

	if len(rates) != len(candles) {
		return nil, fmt.Errorf(
			"%w: got %d for %d candles of %s", errHorizonMismatchedRates, len(rates), len(candles), symbol,
		)
	}

	valid := make([]float64, 0, len(candles))
	for i, candle := range candles {
		if isDividendOnly(candle) {
			continue
		}

		valid = append(valid, rates[i])
	}

	return valid, nil
}

func validFXRate(rate float64) bool {
	return rate > 0 && !math.IsNaN(rate) && !math.IsInf(rate, 0)
}

func horizonCandles(symbol string, candles []data.Candle, bars int) ([]data.Candle, []float64, error) {
	if bars < minimumHorizonBars {
		return nil, nil, errHorizonWindowTooSmall
	}

	valid := make([]data.Candle, 0, len(candles))

	closes := make([]float64, 0, len(candles))
	for _, candle := range candles {
		if isDividendOnly(candle) {
			continue
		}

		err := validateHorizonCandle(symbol, candle, valid)
		if err != nil {
			return nil, nil, err
		}

		valid = append(valid, candle)
		closes = append(closes, adjClose(candle))
	}

	if len(valid) < bars {
		return nil, nil, fmt.Errorf(
			"featurizer.HorizonSamples: %s has %d bars, needs %d: %w",
			symbol, len(valid), bars, ErrInsufficientHorizonHistory,
		)
	}

	return valid, closes, nil
}

func isDividendOnly(candle data.Candle) bool {
	return candle.Close == 0 && candle.AdjustedClose == 0 && candle.CashDividend != 0
}

func validateHorizonCandle(symbol string, candle data.Candle, previous []data.Candle) error {
	closePrice := adjClose(candle)
	if !positiveFinite(closePrice) {
		return fmt.Errorf("%w for %s at %s", errHorizonInvalidClose, symbol, candle.Time)
	}

	if !validHorizonOHLC(candle) {
		return fmt.Errorf("%w for %s at %s", errHorizonInvalidOHLC, symbol, candle.Time)
	}

	if candle.High < candle.Open || candle.Low > candle.Open || candle.High < candle.Low {
		return fmt.Errorf("%w for %s at %s", errHorizonInconsistentOHLC, symbol, candle.Time)
	}

	if candle.Time.IsZero() {
		return fmt.Errorf("%w for %s", errHorizonMissingTime, symbol)
	}

	if len(previous) > 0 && !candle.Time.After(previous[len(previous)-1].Time) {
		return fmt.Errorf("%w for %s", errHorizonUnorderedCandles, symbol)
	}

	return nil
}

func validHorizonOHLC(candle data.Candle) bool {
	for _, price := range []float64{candle.Open, candle.High, candle.Low, candle.Close} {
		if !positiveFinite(price) {
			return false
		}
	}

	return true
}

func positiveFinite(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func horizonFeatureIndices(bars int, includeFX bool) []int {
	indices := []int{ml.FeatReturn1, ml.FeatScalper, ml.FeatWindowReturn, ml.FeatWindowVol}
	if includeFX {
		indices = append(indices, ml.FeatWindowFXReturn)
	}

	for _, feature := range []struct {
		bars  int
		index int
	}{
		{horizonReturn5Bars, ml.FeatReturn5},
		{10, ml.FeatSMA10},
		{zScorePeriod + 1, ml.FeatReturn20},
		{zScorePeriod + 1, ml.FeatZScore20},
		{50, ml.FeatSMA50},
		{volatilityBaseline + 1, ml.FeatReturn60},
		{volatilityBaseline + 1, ml.FeatVolRatio},
		{horizonReturn120Bars, ml.FeatReturn120},
		{200, ml.FeatSMA200},
	} {
		if bars >= feature.bars {
			indices = append(indices, feature.index)
		}
	}

	return indices
}

func horizonSample(
	closes []float64, squares returnSquares, candle data.Candle, idx, bars int, fxReturn float64,
) ml.Sample {
	var sample ml.Sample

	start := idx - bars + 1
	windowReturn := math.Log(closes[idx]) - math.Log(closes[start])
	mean := windowReturn / float64(bars-1)
	variance := squares.sum(start+1, idx+1)/float64(bars-1) - mean*mean
	sample.Features[ml.FeatWindowReturn] = windowReturn
	sample.Features[ml.FeatWindowVol] = math.Sqrt(math.Max(0, variance))
	sample.Features[ml.FeatWindowFXReturn] = fxReturn
	sample.Features[ml.FeatReturn1] = timeseries.LogReturn(closes, idx, 1)

	if candle.High > candle.Low {
		ratio := (candle.Close - candle.Open) / (candle.High - candle.Low)
		sample.Features[ml.FeatScalper] = math.Max(-1, math.Min(1, ratio))
	}

	for _, spec := range []struct {
		lag   int
		index int
	}{
		{5, ml.FeatReturn5}, {20, ml.FeatReturn20}, {60, ml.FeatReturn60}, {120, ml.FeatReturn120},
	} {
		if bars > spec.lag {
			sample.Features[spec.index] = timeseries.LogReturn(closes, idx, spec.lag)
		}
	}

	for _, spec := range []struct {
		length int
		index  int
	}{
		{10, ml.FeatSMA10}, {50, ml.FeatSMA50}, {200, ml.FeatSMA200},
	} {
		if bars >= spec.length {
			total := 0.0
			for _, price := range closes[idx-spec.length+1 : idx+1] {
				total += price
			}

			sample.Features[spec.index] = timeseries.SMADistance(closes[idx], total/float64(spec.length))
		}
	}

	if bars >= zScorePeriod+1 {
		sample.Features[ml.FeatZScore20] = timeseries.ReturnZScore(closes, idx, zScorePeriod)
	}

	if bars >= volatilityBaseline+1 {
		sample.Features[ml.FeatVolRatio] = timeseries.VolatilityRatio(
			closes, idx, volatilityPeriod, volatilityBaseline,
		)
	}

	return sample
}

type returnSquares struct {
	tree []float64
	size int
}

func horizonReturnSquares(closes []float64) returnSquares {
	size := 1
	for size < len(closes) {
		size *= 2
	}

	squares := returnSquares{tree: make([]float64, returnTreeBranching*size), size: size}

	for i := 1; i < len(closes); i++ {
		value := math.Log(closes[i]) - math.Log(closes[i-1])
		squares.tree[size+i] = value * value
	}

	for i := size - 1; i > 0; i-- {
		left := returnTreeBranching * i
		squares.tree[i] = squares.tree[left] + squares.tree[left+1]
	}

	return squares
}

func (s returnSquares) sum(start, end int) float64 {
	start, end = start+s.size, end+s.size
	result := 0.0

	for start < end {
		if start%2 != 0 {
			result += s.tree[start]
			start++
		}

		if end%2 != 0 {
			end--
			result += s.tree[end]
		}

		start, end = start/returnTreeBranching, end/returnTreeBranching
	}

	return result
}

func finiteSample(sample ml.Sample) bool {
	if math.IsNaN(sample.Label) || math.IsInf(sample.Label, 0) {
		return false
	}

	for _, feature := range sample.Features {
		if math.IsNaN(feature) || math.IsInf(feature, 0) {
			return false
		}
	}

	return true
}
