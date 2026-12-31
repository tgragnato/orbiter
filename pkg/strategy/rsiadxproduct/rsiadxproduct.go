// Package rsiadxproduct implements an RSI and ADX product scoring strategy.
package rsiadxproduct

import (
	"math"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

const (
	adxWarmUp     = 2 * strategy.RSIPeriod
	zeroTolerance = 1e-14
)

type adxState struct {
	count                             int
	prevHigh, prevLow, prevClose      float64
	minusDM, plusDM, trueRange, sumDX float64
	value                             float64
}

//nolint:cyclop,funlen // Mirrors the incremental ADX calculation.
func (a *adxState) update(candle *ohlc.OHLC) float64 {
	idx := a.count

	a.count++
	if idx == 0 {
		a.prevHigh, a.prevLow, a.prevClose = candle.High, candle.Low, candle.Close

		return 0
	}

	diffP := candle.High - a.prevHigh
	diffM := a.prevLow - candle.Low

	trueRange := candle.High - candle.Low
	if v := math.Abs(candle.High - a.prevClose); v > trueRange {
		trueRange = v
	}

	if v := math.Abs(candle.Low - a.prevClose); v > trueRange {
		trueRange = v
	}

	a.prevHigh, a.prevLow, a.prevClose = candle.High, candle.Low, candle.Close

	if idx >= strategy.RSIPeriod {
		a.minusDM -= a.minusDM / strategy.RSIPeriod
		a.plusDM -= a.plusDM / strategy.RSIPeriod
	}

	if diffM > 0 && diffP < diffM {
		a.minusDM += diffM
	} else if diffP > 0 && diffP > diffM {
		a.plusDM += diffP
	}

	if idx < strategy.RSIPeriod {
		a.trueRange += trueRange

		return 0
	}

	a.trueRange = a.trueRange - a.trueRange/strategy.RSIPeriod + trueRange
	if !(-zeroTolerance < a.trueRange && a.trueRange < zeroTolerance) {
		minusDI := strategy.IndicatorScale * (a.minusDM / a.trueRange)
		plusDI := strategy.IndicatorScale * (a.plusDM / a.trueRange)

		total := minusDI + plusDI
		if !(-zeroTolerance < total && total < zeroTolerance) {
			dx := strategy.IndicatorScale * (math.Abs(minusDI-plusDI) / total)
			if idx < 2*strategy.RSIPeriod {
				a.sumDX += dx
			} else {
				a.value = (a.value*(strategy.RSIPeriod-1) + dx) / strategy.RSIPeriod
			}
		}
	}

	if idx == 2*strategy.RSIPeriod-1 {
		a.value = a.sumDX / strategy.RSIPeriod
	}

	return a.value
}

// RSIADX scores the normalized RSI and ADX product.
type RSIADX struct{ *strategy.ScoringStrategy }

// New creates a strategy for the normalized RSI and ADX product.
func New(duration time.Duration) *RSIADX {
	var (
		rsi strategy.IncrementalRSI
		adx adxState
	)

	return &RSIADX{strategy.NewScoringStrategy("rsiadx-feature", duration, adxWarmUp, func(c *ohlc.OHLC) float64 {
		return (rsi.Update(c.Close) / strategy.IndicatorScale) * (adx.update(c) / strategy.IndicatorScale)
	})}
}
