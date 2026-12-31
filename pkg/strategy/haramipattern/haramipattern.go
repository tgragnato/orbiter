// Package haramipattern implements a harami-pattern scoring strategy.
package haramipattern

import (
	"math"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

const warmUp = 2

// Harami scores harami candlestick patterns.
type Harami struct{ *strategy.ScoringStrategy }

// New creates a strategy for harami candlestick patterns.
func New(duration time.Duration) *Harami {
	var (
		prevOpen, prevClose float64
		ready               bool
	)

	return &Harami{strategy.NewScoringStrategy("harami-feature", duration, warmUp, func(candle *ohlc.OHLC) float64 {
		score := 0.0

		if ready {
			prevLo, prevHi := math.Min(prevOpen, prevClose), math.Max(prevOpen, prevClose)
			currLo, currHi := math.Min(candle.Open, candle.Close), math.Max(candle.Open, candle.Close)

			prevBearish, currBullish := prevClose < prevOpen, candle.Close > candle.Open
			if prevBearish && currBullish && currLo >= prevLo && currHi <= prevHi {
				score = 1
			} else if !prevBearish && !currBullish && currLo >= prevLo && currHi <= prevHi {
				score = -1
			}
		}

		prevOpen, prevClose = candle.Open, candle.Close
		ready = true

		return score
	})}
}
