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

// Package harami scores candlestick body ratios.
package harami

import (
	"math"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

// Harami scores candle-body ratios from a candle window.
type Harami struct{ ohlcPeriod time.Duration }

const (
	smaCandles         = 200
	minCandlesForScore = 2
)

// New creates a Harami scorer.
func New(_ string, candleDuration time.Duration) *Harami { return &Harami{ohlcPeriod: candleDuration} }

// Update leaves state unchanged because scoring uses the supplied window.
func (h *Harami) Update(_ *ohlc.OHLC) {}

// GetCandleDuration returns the candle duration used by this strategy.
func (h *Harami) GetCandleDuration() time.Duration {
	return h.ohlcPeriod
}

// GetWarmUpCandleAmount returns the number of candles needed to warm up the strategy.
func (h *Harami) GetWarmUpCandleAmount() uint {
	return smaCandles
}

// Name returns the strategy name.
func (h *Harami) Name() string {
	return strategy.NameHarami
}

// Score returns a continuous conviction in [-1.0, +1.0] based on the strength of the Harami pattern.
// A score of +1.0 indicates a strong bullish Harami (large previous candle, small current candle body).
// A score of -1.0 indicates a strong bearish Harami (large previous candle, small current candle body).
// A score of 0 indicates no Harami pattern is present.
func (h *Harami) Score(closedCandles []*ohlc.OHLC) float64 {
	if len(closedCandles) < minCandlesForScore {
		return 0
	}

	second := closedCandles[len(closedCandles)-2]
	first := closedCandles[len(closedCandles)-1]

	// Calculate the relative size of the current candle body compared to the previous candle body.
	prevBody := math.Abs(second.Close - second.Open)
	currentBody := math.Abs(first.Close - first.Open)

	if prevBody == 0 {
		return 0
	}

	// Calculate the ratio of the current body size to the previous body size.
	// A smaller ratio means a stronger Harami signal.
	ratio := currentBody / prevBody

	// Define thresholds using float64 for consistent comparison
	minRatio := 0.1
	maxRatio := 1.0

	// Linear interpolation between 0 and 1: (maxRatio - ratio) / (maxRatio - minRatio)
	numerator := maxRatio - ratio
	denominator := maxRatio - minRatio
	score := numerator / denominator

	// Apply direction based on the candle type
	if first.Close > first.Open {
		// Bullish Harami
		if score > 1.0 {
			return 1.0
		}

		return score
	} else if first.Close < first.Open {
		// Bearish Harami
		if score > 1.0 {
			return -1.0
		}

		return -score
	}

	return 0
}
