// Package featurizer converts raw EOD candle history for a portfolio into
// ml.Sample vectors ready for walk-forward training. It sits above both the
// features and ml packages to avoid import cycles.
package featurizer

import (
	"math"

	talib "github.com/markcheno/go-talib"

	"tgragnato.it/orbiter/internal/ml"
	"tgragnato.it/orbiter/internal/portfolio/data"
	"tgragnato.it/orbiter/pkg/indicator/round"
	"tgragnato.it/orbiter/pkg/indicator/stoch"
	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/timeseries"
)

const (
	warmupBars      = 200   // leading bars consumed for indicator convergence, the 120-day momentum look-back and SMA200
	forwardDays     = 5     // label horizon: 5-trading-day forward log-return (improves SNR over 1-day)
	eodHours        = 24    // hours in one EOD bar duration
	indicatorPeriod = 14    // shared RSI / ADX / StochRSI look-back period
	sma50Period     = 50    // intermediate-trend SMA look-back period
	sma200Period    = 200   // primary-trend SMA look-back period
	sma50SlopeLag   = 10    // bars between the two SMA50 readings compared by the slope feature
	atr50Period     = 50    // medium-horizon ATR look-back period (the short one is indicatorPeriod)
	volShortWindow  = 20    // daily log-return window of the volatility ratio numerator
	volLongWindow   = 60    // daily log-return window of the volatility ratio denominator
	stochSmooth     = 3     // StochRSI smoothing period
	scalerLookback  = 99    // maximum candle look-back window passed to strategy Score()
	indicatorScale  = 100.0 // indicator values are in 0-100; divide to normalise to 0-1
	return20Days    = 20    // 20-bar log-return and z-score look-back period
	return60Days    = 60    // 60-bar (~3 months) log-return look-back period
	return120Days   = 120   // 120-bar (~6 months) log-return look-back period
)

// samplesFromCandles converts a chronological EOD candle slice for one symbol
// into ml.Sample vectors. warmupBars leading bars are consumed by the
// indicators and discarded; the final bar is reserved as the label for the
// preceding row, so it is not itself turned into a sample.
//
// bench may be nil, in which case FeatRelReturn20/60 are left at 0.
//
//nolint:cyclop,funlen // inherent algorithmic complexity; extraction would obscure the feature-vector construction
func samplesFromCandles(symbol string, candles []data.Candle, bench *benchmark) []ml.Sample {
	numCandles := len(candles)

	highs := make([]float64, numCandles)
	lows := make([]float64, numCandles)
	closes := make([]float64, numCandles)

	for barIdx, candle := range candles {
		closePrice, factor := adjustedBar(candle)

		high := candle.High * factor
		low := candle.Low * factor
		highs[barIdx] = high
		lows[barIdx] = low
		closes[barIdx] = closePrice
	}

	sma50Series := talib.Sma(closes, sma50Period)
	sma200Series := talib.Sma(closes, sma200Period)
	atr14Series := talib.Atr(highs, lows, closes, indicatorPeriod)
	atr50Series := talib.Atr(highs, lows, closes, atr50Period)

	// Convert all candles to *ohlc.OHLC once for strategy consumption.
	ohlcSlice := make([]*ohlc.OHLC, numCandles)
	for i, c := range candles {
		ohlcSlice[i] = candleToOHLC(c, symbol)
	}

	// Instantiate all ScoredStrategies and incremental indicators, then feed
	// the warm-up window. Update / Insert on every bar keeps state current.
	strats := newScoredStrategies(symbol)
	stochInd := stoch.New(indicatorPeriod, stochSmooth)
	roundInd := round.New()

	for warmIdx := 0; warmIdx < warmupBars && warmIdx < numCandles; warmIdx++ {
		for _, s := range strats {
			s.strategy.Update(ohlcSlice[warmIdx])
		}

		stochInd.Insert(ohlcSlice[warmIdx])
		roundInd.Insert(ohlcSlice[warmIdx])
	}

	var samples []ml.Sample

	for barIdx := warmupBars; barIdx < numCandles-forwardDays; barIdx++ {
		// Update all incremental state with bar barIdx before reading any value.
		for _, s := range strats {
			s.strategy.Update(ohlcSlice[barIdx])
		}

		stochInd.Insert(ohlcSlice[barIdx])
		roundInd.Insert(ohlcSlice[barIdx])

		closeVal, closeFwd := closes[barIdx], closes[barIdx+forwardDays]
		if closeVal <= 0 || closeFwd <= 0 {
			continue
		}

		// Build a candle window for strategies that inspect recent bars
		// directly (scalper needs 10, HeikinAshi needs 3, others ignore it).
		winStart := max(barIdx-scalerLookback, 0)
		window := ohlcSlice[winStart : barIdx+1]

		var sample ml.Sample

		for _, s := range strats {
			sample.Features[s.feature] = s.strategy.Score(window) / s.divisor
		}

		sample.Features[ml.FeatReturn1] = timeseries.LogReturn(closes, barIdx, 1)
		sample.Features[ml.FeatReturn5] = timeseries.LogReturn(closes, barIdx, forwardDays)
		sample.Features[ml.FeatReturn20] = timeseries.LogReturn(closes, barIdx, return20Days)
		sample.Features[ml.FeatZScore20] = timeseries.ReturnZScore(closes, barIdx, return20Days)
		sample.Features[ml.FeatReturn60] = timeseries.LogReturn(closes, barIdx, return60Days)
		sample.Features[ml.FeatReturn120] = timeseries.LogReturn(closes, barIdx, return120Days)
		sample.Features[ml.FeatRelReturn20] = relLogRet(closes, candles, barIdx, return20Days, bench)
		sample.Features[ml.FeatRelReturn60] = relLogRet(closes, candles, barIdx, return60Days, bench)
		sample.Features[ml.FeatSMA50] = timeseries.SMADistance(closeVal, sma50Series[barIdx])
		sample.Features[ml.FeatSMA200] = timeseries.SMADistance(closeVal, sma200Series[barIdx])
		sample.Features[ml.FeatSMA50Slope] = timeseries.SMASlope(sma50Series, barIdx, sma50SlopeLag)
		sample.Features[ml.FeatNormATR14] = atr14Series[barIdx] / closeVal
		sample.Features[ml.FeatNormATR50] = atr50Series[barIdx] / closeVal
		sample.Features[ml.FeatVolRatio] = timeseries.VolatilityRatio(closes, barIdx, volShortWindow, volLongWindow)
		// Fast Stochastic %K and %D from pkg/indicator/stoch (indices 23–24).
		stochVals, stochErr := stochInd.Value()
		if stochErr == nil {
			sample.Features[ml.FeatStochK] = stochVals[stoch.ValueK] / indicatorScale
			sample.Features[ml.FeatStochD] = stochVals[stoch.ValueD] / indicatorScale
		}

		// Round-number proximity: position of close within the weak round band (index 25).
		roundVals, roundErr := roundInd.Value()
		if roundErr == nil {
			lower := roundVals[round.LowerRoundNumberWeak]
			upper := roundVals[round.UpperRoundNumberWeak]

			if band := upper - lower; band > 0 {
				sample.Features[ml.FeatRoundWeak] = (closeVal - lower) / band
			}
		}

		sample.Label = math.Log(closeFwd / closeVal)

		samples = append(samples, sample)
	}

	return samples
}
