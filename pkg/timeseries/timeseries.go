// Package timeseries provides calculations over financial time series.
package timeseries

import (
	"math"

	"tgragnato.it/orbiter/pkg/statistics"
)

// SMADistance returns (price - sma) / sma, or 0 when sma is zero.
func SMADistance(price, sma float64) float64 {
	if sma == 0 {
		return 0
	}

	return (price - sma) / sma
}

// SMASlope returns the relative change over lag bars, or 0 when the lag is
// unavailable or the reference value is non-positive. barIdx must be a valid
// index and lag must be non-negative.
func SMASlope(sma []float64, barIdx, lag int) float64 {
	if barIdx < lag || sma[barIdx-lag] <= 0 {
		return 0
	}

	return (sma[barIdx] - sma[barIdx-lag]) / sma[barIdx-lag]
}

// LogReturn returns the log-return over lag bars, or 0 when the lag is
// unavailable or the reference close is non-positive. barIdx must be a valid
// index and lag must be non-negative.
func LogReturn(closes []float64, barIdx, lag int) float64 {
	if barIdx < lag || closes[barIdx-lag] <= 0 {
		return 0
	}

	return math.Log(closes[barIdx] / closes[barIdx-lag])
}

// LogReturnWindow returns window consecutive one-bar log-returns ending at
// barIdx, or nil when the window is unavailable or contains non-positive
// closes. barIdx must be a valid index and window must be non-negative.
func LogReturnWindow(closes []float64, barIdx, window int) []float64 {
	if barIdx < window {
		return nil
	}

	rets := make([]float64, window)

	for retIdx := range window {
		idx := barIdx - window + retIdx
		if closes[idx] <= 0 || closes[idx+1] <= 0 {
			return nil
		}

		rets[retIdx] = math.Log(closes[idx+1] / closes[idx])
	}

	return rets
}

// VolatilityRatio returns short-window divided by long-window return standard
// deviation, or 0 when a window is unavailable or long volatility is zero.
// barIdx must be a valid index and window sizes must be non-negative.
func VolatilityRatio(closes []float64, barIdx, shortWindow, longWindow int) float64 {
	longRets := LogReturnWindow(closes, barIdx, longWindow)

	shortRets := LogReturnWindow(closes, barIdx, shortWindow)
	if longRets == nil || shortRets == nil {
		return 0
	}

	longStd := statistics.StdDev(longRets, statistics.Mean(longRets))
	if longStd == 0 {
		return 0
	}

	return statistics.StdDev(shortRets, statistics.Mean(shortRets)) / longStd
}

// ReturnZScore returns the current one-bar log-return's z-score over a window
// ending at barIdx, or 0 when the window is unavailable or has zero variance.
// barIdx must be a valid index and window must be non-negative.
func ReturnZScore(closes []float64, barIdx, window int) float64 {
	rets := LogReturnWindow(closes, barIdx, window)
	if rets == nil {
		return 0
	}

	mean := statistics.Mean(rets)

	std := statistics.StdDev(rets, mean)
	if std == 0 {
		return 0
	}

	curr := LogReturn(closes, barIdx, 1)

	return (curr - mean) / std
}
