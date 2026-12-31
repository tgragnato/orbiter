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

// Package engulfing scores engulfing candlestick patterns.
package engulfing

import (
	"math"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

// Engulfing scores an engulfing pattern from a candle window.
type Engulfing struct{ ohlcPeriod time.Duration }

const (
	smaCandles         = 200
	minCandlesRequired = 2
)

// New creates an engulfing scorer.
func New(_ string, candleDuration time.Duration) *Engulfing {
	return &Engulfing{ohlcPeriod: candleDuration}
}

// Update leaves state unchanged because scoring uses the supplied window.
func (d *Engulfing) Update(_ *ohlc.OHLC) {}

// GetCandleDuration returns the candle duration for this strategy.
func (d *Engulfing) GetCandleDuration() time.Duration {
	return d.ohlcPeriod
}

// GetWarmUpCandleAmount returns the number of warm-up candles required.
func (d *Engulfing) GetWarmUpCandleAmount() uint {
	return smaCandles
}

// Name returns the strategy name.
func (d *Engulfing) Name() string {
	return strategy.NameEngulfing
}

// Score returns a continuous conviction in [-1.0, +1.0] based on the strength of the engulfing pattern.
// A score of +1.0 indicates a strong bearish engulfing (large previous candle, small current candle body).
// A score of -1.0 indicates a strong bullish engulfing (small previous candle, large current candle body).
// A score of 0 indicates no engulfing pattern is present.
func (d *Engulfing) Score(closedCandles []*ohlc.OHLC) float64 {
	if len(closedCandles) < minCandlesRequired {
		return 0
	}

	second := closedCandles[len(closedCandles)-2]
	first := closedCandles[len(closedCandles)-1]

	// Calculate the body sizes using float64.
	prevBody := math.Abs(second.Close - second.Open)
	currentBody := math.Abs(first.Close - first.Open)

	if prevBody == 0 {
		return 0
	}

	// Calculate the ratio of the current body size to the previous body size.
	ratio := currentBody / prevBody

	// Define thresholds for strong/weak engulfing.
	// A ratio significantly greater than 1.0 indicates a strong engulfing.
	minRatio := 0.5 // Weak engulfing
	maxRatio := 2.0 // Strong engulfing

	// Map the ratio to a continuous score between 0 and 1 (strength of engulfing).
	// If ratio is <= minRatio, score is 1.0 (strongest signal).
	// If ratio is >= maxRatio, score is 0 (weakest signal).
	var score float64

	switch {
	case ratio <= minRatio:
		score = 1.0
	case ratio >= maxRatio:
		score = 0.0
	default:
		// Linear interpolation between 0 and 1: (maxRatio - ratio) / (maxRatio - minRatio)
		numerator := maxRatio - ratio
		denominator := maxRatio - minRatio
		score = numerator / denominator
	}

	// Apply direction based on the type of engulfing.
	if d.isBearishEngulfingCandle(closedCandles) {
		// Bearish engulfing (counter-trend long): positive score.
		return score
	}

	if d.isBullishEngulfingCandle(closedCandles) {
		// Bullish engulfing (counter-trend short): negative score.
		return -score
	}

	return 0
}

// Rules:
// 1. close(-1) > open(-1)
// 2. close (0) < open(0)
// 3. open(0) > close(-1)
// 4. close(0) < open(-1).
func (d *Engulfing) isBearishEngulfingCandle(closedCandles []*ohlc.OHLC) bool {
	if len(closedCandles) < minCandlesRequired {
		return false
	}

	currentCandle := closedCandles[len(closedCandles)-1]
	previousCandle := closedCandles[len(closedCandles)-2]

	// Rule 1
	if !(previousCandle.Close > previousCandle.Open) {
		return false
	}

	// Rule 2
	if !(currentCandle.Close < currentCandle.Open) {
		return false
	}

	// Rule 3
	if !(currentCandle.Open > previousCandle.Close) {
		return false
	}

	// Rule 4
	if !(currentCandle.Close < previousCandle.Open) {
		return false
	}

	return true
}

// Rules:
// 1. close(0) > open(0)
// 2. close(-1) < open(-1)
// 3. open(-1) > close(0)
// 4. close(-1) < open(0).
func (d *Engulfing) isBullishEngulfingCandle(closedCandles []*ohlc.OHLC) bool {
	if len(closedCandles) < minCandlesRequired {
		return false
	}

	currentCandle := closedCandles[len(closedCandles)-1]
	previousCandle := closedCandles[len(closedCandles)-2]

	// Rule 1
	if !(currentCandle.Close > currentCandle.Open) {
		return false
	}

	// Rule 2
	if !(previousCandle.Close < previousCandle.Open) {
		return false
	}

	// Rule 3
	if !(previousCandle.Open > currentCandle.Close) {
		return false
	}

	// Rule 4
	if !(previousCandle.Close < currentCandle.Open) {
		return false
	}

	return true
}
