// Package sma10distance implements a price-to-SMA scoring strategy.
package sma10distance

import (
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

const smaPeriod = 10

// SMA10 scores price distance from the 10-period SMA.
type SMA10 struct{ *strategy.ScoringStrategy }

// New creates a strategy for price distance from the 10-period SMA.
func New(duration time.Duration) *SMA10 {
	var (
		values [smaPeriod]float64
		total  float64
	)

	count := 0

	return &SMA10{strategy.NewScoringStrategy("sma10-feature", duration, smaPeriod, func(candle *ohlc.OHLC) float64 {
		total += candle.Close
		if count < smaPeriod-1 {
			values[count] = candle.Close
			count++

			return 0
		}

		sum := total
		total -= values[(count-smaPeriod+1)%smaPeriod]
		values[count%smaPeriod] = candle.Close
		count++

		sma := sum / smaPeriod
		if sma == 0 {
			return 0
		}

		return (candle.Close - sma) / sma
	})}
}
