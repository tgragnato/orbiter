// Package heikinashidirection implements a Heikin-Ashi direction scoring strategy.
package heikinashidirection

import (
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

const (
	strategyName = "heikinashi-feature"
	warmUp       = 2
	haOpenTerms  = 2
	haCloseTerms = 4
)

// HeikinAshi scores Heikin-Ashi candle direction.
type HeikinAshi struct{ *strategy.ScoringStrategy }

// New creates a strategy for Heikin-Ashi candle direction.
func New(duration time.Duration) *HeikinAshi {
	var (
		haOpen, haClose float64
		ready           bool
	)

	return &HeikinAshi{strategy.NewScoringStrategy(strategyName, duration, warmUp, func(candle *ohlc.OHLC) float64 {
		if !ready {
			haOpen = candle.Open
			haClose = (candle.Open + candle.High + candle.Low + candle.Close) / haCloseTerms
			ready = true

			return 0
		}

		haOpen, haClose = (haOpen+haClose)/haOpenTerms, (candle.Open+candle.High+candle.Low+candle.Close)/haCloseTerms
		if haOpen > 0 {
			return (haClose - haOpen) / haOpen
		}

		return 0
	})}
}
