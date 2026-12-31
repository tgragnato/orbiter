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

// Package heikinashi scores Heikin-Ashi candle momentum.
package heikinashi

import (
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

const minCandlesRequired = 3

// HeikinAshi scores momentum from the supplied candle window.
type HeikinAshi struct{}

// New creates a Heikin-Ashi scorer.
func New(_ string) *HeikinAshi { return &HeikinAshi{} }

// Update leaves state unchanged because scoring uses the supplied window.
func (ha *HeikinAshi) Update(_ *ohlc.OHLC) {}

// GetCandleDuration returns the candle duration used by this strategy.
func (ha *HeikinAshi) GetCandleDuration() time.Duration {
	return time.Hour
}

// GetWarmUpCandleAmount returns the number of candles required for warm-up.
func (ha *HeikinAshi) GetWarmUpCandleAmount() uint {
	return 1
}

// Name returns the strategy name.
func (ha *HeikinAshi) Name() string {
	return strategy.NameHeikinAshi
}

// Score returns a continuous conviction in [-1.0, +1.0] based on the momentum
// of the last two Heikin-Ashi candles.
// The score is calculated based on the relative position of the current candle's
// close compared to the previous candle's close, normalized by the total range.
func (ha *HeikinAshi) Score(closedCandles []*ohlc.OHLC) float64 {
	if len(closedCandles) < minCandlesRequired {
		return 0
	}

	haNow := ohlc.ToHeikinAshi(closedCandles[len(closedCandles)-2], closedCandles[len(closedCandles)-1])
	haPrev := ohlc.ToHeikinAshi(closedCandles[len(closedCandles)-3], closedCandles[len(closedCandles)-2])

	// Calculate the total range of the two candles
	rangePrev := haPrev.High - haPrev.Low
	rangeNow := haNow.High - haNow.Low
	totalRange := rangePrev + rangeNow

	if totalRange == 0 {
		return 0
	}

	// Calculate the difference between the current and previous close
	diff := haNow.Close - haPrev.Close

	// Calculate the normalized position of the current close within the combined range.
	// Score = diff / totalRange
	score := diff / totalRange

	if score > 1.0 {
		return 1.0
	}

	if score < -1.0 {
		return -1.0
	}

	return score
}
