// Package rsilevel implements a normalized RSI scoring strategy.
package rsilevel

import (
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

// RSI scores the normalized 14-period RSI.
type RSI struct{ *strategy.ScoringStrategy }

// New creates a strategy for the normalized 14-period RSI.
func New(duration time.Duration) *RSI {
	var rsi strategy.IncrementalRSI

	return &RSI{strategy.NewScoringStrategy("rsi-feature", duration, strategy.RSIPeriod+1, func(c *ohlc.OHLC) float64 {
		return rsi.Update(c.Close) / strategy.IndicatorScale
	})}
}
