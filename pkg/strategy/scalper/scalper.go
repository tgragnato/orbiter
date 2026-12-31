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

// Package scalper scores candle-direction divergence.
package scalper

import (
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

type scalper struct{}

const candleDuration = 5

// New creates a candle-direction scorer.
func New(_ string) *scalper { return &scalper{} }

func (mr *scalper) GetCandleDuration() time.Duration {
	return time.Minute * candleDuration
}

func (mr *scalper) GetWarmUpCandleAmount() uint {
	return 1
}

func (mr *scalper) Name() string {
	return strategy.NameScalper
}

func (mr *scalper) Update(_ *ohlc.OHLC) {}

// Score returns a continuous conviction in [-1.0, +1.0] based on the number of
// prior candles that are in the opposite direction of the last candle.
// The score is calculated as (number of opposite candles / 9.0) * sign.
func (mr *scalper) Score(closedCandles []*ohlc.OHLC) float64 {
	total := len(closedCandles)
	if total <= 1 {
		return 0
	}

	last := closedCandles[total-1]
	lastDir := getBuyDirection(last)
	oppositeCount := 0

	// Check all prior candles.
	for idx := range total - 1 {
		if getBuyDirection(closedCandles[idx]) != lastDir {
			oppositeCount++
		}
	}

	// Calculate continuous score: (opposite count / total-1) * sign.
	score := float64(oppositeCount) / float64(total-1)

	if lastDir {
		// Last candle long, opposite candles are short -> buy signal (positive score).
		return score
	}

	// Last candle short, opposite candles are long -> sell signal (negative score).
	return -score
}

func getBuyDirection(candle *ohlc.OHLC) bool { return candle.PerformanceInPercentage() >= 0 }
