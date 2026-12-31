// Package engulfingpattern implements an engulfing-pattern scoring strategy.
package engulfingpattern

import (
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

const warmUp = 2

// Engulfing scores engulfing candlestick patterns.
type Engulfing struct{ *strategy.ScoringStrategy }

// New creates a strategy for engulfing candlestick patterns.
func New(duration time.Duration) *Engulfing {
	var (
		prevOpen, prevClose float64
		ready               bool
	)

	return &Engulfing{strategy.NewScoringStrategy("engulfing-feature", duration, warmUp, func(candle *ohlc.OHLC) float64 {
		score := 0.0

		if ready {
			prevBody := prevClose - prevOpen

			currBody := candle.Close - candle.Open
			if prevBody < 0 && currBody > 0 && candle.Close >= prevOpen && candle.Open <= prevClose {
				score = 1
			} else if prevBody > 0 && currBody < 0 && candle.Close <= prevOpen && candle.Open >= prevClose {
				score = -1
			}
		}

		prevOpen, prevClose = candle.Open, candle.Close
		ready = true

		return score
	})}
}
