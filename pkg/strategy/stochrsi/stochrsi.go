// Copyright (c) 2019 Simon Klinkert
// Copyright (c) 2026 Tommaso Gragnato
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all
// copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.

// Package stochrsi scores conviction from Stochastic RSI.
package stochrsi

import (
	"time"

	"tgragnato.it/orbiter/pkg/indicator/stochrsi"
	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

// RSI scores conviction from Stochastic RSI.
type RSI struct{ rsi *stochrsi.StochRSI }

const (
	ohlcPeriod      = time.Minute * 60
	upperThreshold  = 90
	lowerThreshold  = 10
	middleThreshold = (upperThreshold + lowerThreshold) / 2
	stochK          = 5
	stochD          = 2
	rsiPeriod       = 14
	warmUpAmount    = 99
	avgDivisor      = 2.0
)

// New creates a Stochastic RSI scorer.
func New(_ string) *RSI { return &RSI{rsi: stochrsi.New(stochK, stochD, rsiPeriod)} }

// GetCandleDuration returns the duration of the OHLC candle used by this strategy.
func (d *RSI) GetCandleDuration() time.Duration {
	return ohlcPeriod
}

// GetWarmUpCandleAmount returns the number of warm-up candles required.
func (d *RSI) GetWarmUpCandleAmount() uint {
	return warmUpAmount
}

// Name returns the strategy name.
func (d *RSI) Name() string {
	return strategy.NameStochRSI
}

// Update feeds a candle into the RSI indicator.
func (d *RSI) Update(closedCandle *ohlc.OHLC) {
	d.rsi.Insert(closedCandle)
}

// Score returns a directional conviction in [-1.0, +1.0] from the average of
// the StochRSI K and D lines. Above upperThreshold → -1.0; below lowerThreshold
// → +1.0. Interpolated linearly in between.
func (d *RSI) Score(_ []*ohlc.OHLC) float64 {
	rsiValueMap, err := d.rsi.Value()
	if err != nil {
		return 0
	}

	k := rsiValueMap[stochrsi.ValueK]
	dv := rsiValueMap[stochrsi.ValueD]
	avg := (k + dv) / avgDivisor

	switch {
	case avg >= upperThreshold:
		return -1.0
	case avg <= lowerThreshold:
		return 1.0
	case avg < middleThreshold:
		return (middleThreshold - avg) / (middleThreshold - lowerThreshold)
	default:
		return -(avg - middleThreshold) / (upperThreshold - middleThreshold)
	}
}
