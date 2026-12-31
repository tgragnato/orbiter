// Package bodyratio implements a candle body-to-range scoring strategy.
package bodyratio

import (
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

// BodyRatio scores candle body direction.
type BodyRatio struct{ *strategy.ScoringStrategy }

// New creates a strategy for candle body direction.
func New(duration time.Duration) *BodyRatio {
	return &BodyRatio{strategy.NewScoringStrategy("body-ratio-feature", duration, 1, func(candle *ohlc.OHLC) float64 {
		rng := candle.High - candle.Low
		if rng == 0 {
			return 0
		}

		return (candle.Close - candle.Open) / rng
	})}
}
