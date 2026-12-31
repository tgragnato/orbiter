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

// Package lowcandle scores prices against recent candle ranges.
package lowcandle

import (
	"time"

	"tgragnato.it/orbiter/pkg/circularbuffer"
	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

// LowCandle scores prices against recent candle ranges.
type LowCandle struct {
	previousLows  *circularbuffer.CircularBuffer
	previousHighs *circularbuffer.CircularBuffer
	ohlcPeriod    time.Duration
}

const (
	smaCandles      = 200
	lookbackCandles = 7
)

// New creates a LowCandle scorer.
func New(_ string, candleDuration time.Duration) *LowCandle {
	return &LowCandle{
		previousLows:  circularbuffer.New(lookbackCandles, lookbackCandles),
		previousHighs: circularbuffer.New(lookbackCandles, lookbackCandles),
		ohlcPeriod:    candleDuration,
	}
}

// GetCandleDuration returns the candle duration used by this strategy.
func (d *LowCandle) GetCandleDuration() time.Duration {
	return d.ohlcPeriod
}

// GetWarmUpCandleAmount returns the number of warm-up candles required.
func (d *LowCandle) GetWarmUpCandleAmount() uint {
	return smaCandles
}

// Name returns the strategy name.
func (d *LowCandle) Name() string {
	return strategy.NameLowCandle
}

// Update processes a historical candle used to warm up indicators.
func (d *LowCandle) Update(closedCandle *ohlc.OHLC) {
	d.feedIndicator(closedCandle)
}

// Score returns a continuous conviction in [-1.0, +1.0] based on the current candle's
// position relative to the historical range (previous lows/highs).
// A score of +1.0 indicates a strong buy breakout (close significantly below previous lows).
// A score of -1.0 indicates a strong sell breakout (close significantly above previous highs).
// A score of 0 indicates the close is within the historical range.
func (d *LowCandle) Score(closedCandles []*ohlc.OHLC) float64 {
	if len(closedCandles) == 0 {
		return 0
	}

	closePrice := closedCandles[len(closedCandles)-1].Close

	prevLowFloat, errL := d.previousLows.Min()
	prevHighFloat, errH := d.previousHighs.Max()

	if errL != nil || errH != nil {
		return 0
	}

	// Convert float64 to float64 for consistent arithmetic
	prevLow := prevLowFloat
	prevHigh := prevHighFloat

	// We need a normalization factor. Let's use the total historical range.
	totalRange := prevHigh - prevLow

	if totalRange == 0 {
		return 0
	}

	// Normalize the distance.
	// If close < prevLow, score = (prevLow - close) / totalRange (positive)
	if closePrice < prevLow {
		score := (prevLow - closePrice) / totalRange

		return score
	}

	// If close > prevHigh, score = (close - prevHigh) / totalRange (negative)
	if closePrice > prevHigh {
		score := (closePrice - prevHigh) / totalRange

		return -score
	}

	return 0
}

func (d *LowCandle) feedIndicator(closedCandle *ohlc.OHLC) {
	var high = closedCandle.High

	var low = closedCandle.Low

	d.previousLows.Insert(low)
	d.previousHighs.Insert(high)
}
