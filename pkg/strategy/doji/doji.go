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

// Package doji scores the latest candle.
package doji

import (
	"math"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

// Doji scores the latest candle.
type Doji struct{ previousCandle *ohlc.OHLC }

const (
	ohlcPeriod    = time.Minute * 60
	dojiThreshold = 0.025
)

// New creates a Doji scorer.
func New(_ string) *Doji { return &Doji{previousCandle: nil} }

// GetCandleDuration returns the candle duration for this strategy.
func (d *Doji) GetCandleDuration() time.Duration {
	return ohlcPeriod
}

// GetWarmUpCandleAmount returns the number of warm-up candles required.
func (d *Doji) GetWarmUpCandleAmount() uint {
	return 1
}

// Name returns the strategy name.
func (d *Doji) Name() string {
	return strategy.NameDOJI
}

// Update records the latest candle.
func (d *Doji) Update(closedCandle *ohlc.OHLC) {
	d.previousCandle = closedCandle
}

// Score returns a continuous conviction in [-1.0, +1.0] based on the proximity of the current
// candle to the DOJI candle's range. If the current candle is a DOJI, the score is 0.
// If the current candle breaks the range, the score is 1.0 (buy) or -1.0 (sell).
func (d *Doji) Score(_ []*ohlc.OHLC) float64 {
	if isDOJI(d.previousCandle) {
		return 0
	}

	// Check if the current candle breaks the range.
	// Since Score is called on closed candles, we check the last closed candle.
	lastCandle := d.previousCandle
	if lastCandle == nil {
		return 0
	}

	// Calculate the distance from the DOJI range.
	// If the close is above the high, it's positive (buy).
	// If the close is below the low, it's negative (sell).

	// We use a sensitivity factor to determine how quickly the score reaches 1.0 or -1.0.
	// A value of 100 pips (0.0010) is used as a normalization factor for the "strength" of the breakout.
	sensitivity := 0.0010

	score := 0.0

	if lastCandle.Close > lastCandle.High {
		// Distance above high.
		dist := lastCandle.Close - lastCandle.High
		// Normalize: score = dist / sensitivity, clamped to 1.0.
		score = dist / sensitivity
		if score > 1.0 {
			score = 1.0
		}
	} else if lastCandle.Close < lastCandle.Low {
		// Distance below low.
		dist := lastCandle.Low - lastCandle.Close
		// Normalize: score = - (dist / sensitivity), clamped to -1.0.
		score -= dist / sensitivity
		if score < -1.0 {
			score = -1.0
		}
	}

	return score
}

func isDOJI(candle *ohlc.OHLC) bool {
	if candle == nil || !candle.Closed() {
		return false
	}

	perfPercentage := math.Abs(candle.PerformanceInPercentage())

	return perfPercentage <= dojiThreshold
}
