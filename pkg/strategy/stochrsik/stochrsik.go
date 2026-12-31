// Package stochrsik implements a StochRSI K-line scoring strategy.
package stochrsik

import (
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

const (
	stochSmooth = 3
	stochWarmUp = 2*strategy.RSIPeriod + stochSmooth - 1
)

// StochRSI scores the normalized StochRSI K line.
type StochRSI struct{ *strategy.ScoringStrategy }

// New creates a strategy for the normalized StochRSI K line.
func New(duration time.Duration) *StochRSI {
	var (
		rsi    strategy.IncrementalRSI
		values [strategy.RSIPeriod]float64
	)

	count := 0

	return &StochRSI{strategy.NewScoringStrategy("stochrsi-feature", duration, stochWarmUp, func(c *ohlc.OHLC) float64 {
		value := rsi.Update(c.Close)
		values[count%strategy.RSIPeriod] = value

		count++
		if count < stochWarmUp {
			return 0
		}

		lowest, highest := values[count%strategy.RSIPeriod], values[count%strategy.RSIPeriod]
		for i := 1; i < strategy.RSIPeriod; i++ {
			rsiValue := values[(count+i)%strategy.RSIPeriod]
			if rsiValue < lowest {
				lowest = rsiValue
			}

			if rsiValue > highest {
				highest = rsiValue
			}
		}

		diff := (highest - lowest) / strategy.IndicatorScale
		if diff == 0 {
			return 0
		}

		return ((value - lowest) / diff) / strategy.IndicatorScale
	})}
}
