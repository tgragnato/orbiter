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

// Package rsi scores directional conviction from RSI.
package rsi

import (
	"fmt"
	"log/slog"
	"time"

	indicatorrsi "tgragnato.it/orbiter/pkg/indicator/rsi"
	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

// RSI scores directional conviction from RSI.
type RSI struct {
	rsi            *indicatorrsi.RSI
	candleDuration time.Duration
}

const (
	upperThreshold   = 75
	lowerThreshold   = 25
	rsiSize          = 14
	warmUpMultiplier = 10
)

// New creates an RSI scorer.
func New(_ string, candleDuration time.Duration) *RSI {
	return &RSI{rsi: indicatorrsi.New(rsiSize), candleDuration: candleDuration}
}

// GetCandleDuration returns the candle duration used by this strategy.
func (d *RSI) GetCandleDuration() time.Duration {
	return d.candleDuration
}

// GetWarmUpCandleAmount returns the number of candles needed to warm up the indicators.
func (d *RSI) GetWarmUpCandleAmount() uint {
	return rsiSize * warmUpMultiplier
}

// Name returns the strategy name.
func (d *RSI) Name() string {
	return strategy.NameRSI
}

// Update feeds a candle into the RSI indicator.
func (d *RSI) Update(closedCandle *ohlc.OHLC) {
	d.rsi.Insert(closedCandle)
}

// Score returns a directional conviction in [-1.0, +1.0] based on the current
// RSI value. RSI <= lowerThreshold -> +1.0 (oversold/buy); RSI >= upperThreshold
// -> -1.0 (overbought/sell). SMA confirmation is not required here so the ML
// ensemble can learn to combine indicators on its own.
func (d *RSI) Score(_ []*ohlc.OHLC) float64 {
	rsiVal, err := d.getRSIValues()
	if err != nil {
		return 0
	}

	const mid = 50.0

	switch {
	case rsiVal <= lowerThreshold:
		return 1.0
	case rsiVal >= upperThreshold:
		return -1.0
	case rsiVal < mid:
		return (mid - rsiVal) / (mid - lowerThreshold)
	default:
		return -(rsiVal - mid) / (upperThreshold - mid)
	}
}

func (d *RSI) getRSIValues() (float64, error) {
	rsiValueMap, err := d.rsi.Value()
	if err != nil {
		slog.Warn("Cannot get value from indicator", "error", err)

		return 0, fmt.Errorf("rsi value: %w", err)
	}

	rsiValue := rsiValueMap[indicatorrsi.Value]

	return rsiValue, nil
}
