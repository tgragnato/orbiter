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

// Package rsiadx scores directional conviction from RSI and ADX.
package rsiadx

import (
	"fmt"
	"log/slog"
	"time"

	"tgragnato.it/orbiter/pkg/eo"
	indicatoradx "tgragnato.it/orbiter/pkg/indicator/adx"
	indicatorrsi "tgragnato.it/orbiter/pkg/indicator/rsi"
	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

// RSIADX scores directional conviction from RSI and ADX.
type RSIADX struct {
	rsi            *indicatorrsi.RSI
	adx            *indicatoradx.ADX
	candleDuration time.Duration
	eo             *eo.EnvironmentOverlay
}

const (
	adxThreshold     = 35
	adxCandles       = 10
	rsiCandles       = 2
	warmUpMultiplier = 2
	adxScaleCeiling  = 100.0
	rsiMidpoint      = 50.0
)

// New creates an RSIADX scorer.
func New(_ string, candleDuration time.Duration) *RSIADX {
	return &RSIADX{
		rsi:            indicatorrsi.New(rsiCandles),
		adx:            indicatoradx.New(adxCandles),
		candleDuration: candleDuration,
		eo:             eo.New(),
	}
}

// GetCandleDuration returns the candle duration for this strategy.
func (d *RSIADX) GetCandleDuration() time.Duration {
	return d.candleDuration
}

// GetWarmUpCandleAmount returns the number of warm-up candles needed.
func (d *RSIADX) GetWarmUpCandleAmount() uint {
	return adxCandles * warmUpMultiplier
}

// Name returns the strategy name.
func (d *RSIADX) Name() string {
	return strategy.NameRSIADX
}

// Update feeds a warm-up candle into the indicators.
func (d *RSIADX) Update(closedCandle *ohlc.OHLC) {
	d.rsi.Insert(closedCandle)
	d.adx.Insert(closedCandle)
	d.eo.AddCandle(closedCandle)
}

// Score returns a conviction in [-1.0, +1.0]. Without a strong ADX trend the
// score is zero. With ADX >= threshold the RSI conviction is scaled by the
// normalised ADX strength (capped at 1.0).
func (d *RSIADX) Score(_ []*ohlc.OHLC) float64 {
	adxVal, err := d.getADX()
	if err != nil || adxVal < adxThreshold {
		return 0
	}

	rsiVal, err := d.getRSI()
	if err != nil {
		return 0
	}

	upper, lower := d.eo.RSI()

	// Normalise ADX strength relative to threshold (100 as ceiling).
	adxScale := (adxVal - adxThreshold) / (adxScaleCeiling - adxThreshold)
	if adxScale > 1 {
		adxScale = 1
	}

	var rsiConviction float64

	switch {
	case rsiVal <= lower:
		rsiConviction = 1.0
	case rsiVal >= upper:
		rsiConviction = -1.0
	case rsiVal < rsiMidpoint:
		rsiConviction = (rsiMidpoint - rsiVal) / (rsiMidpoint - lower)
	default:
		rsiConviction = -(rsiVal - rsiMidpoint) / (upper - rsiMidpoint)
	}

	return rsiConviction * adxScale
}

func (d *RSIADX) getADX() (float64, error) {
	adxValueMap, err := d.adx.Value()
	if err != nil {
		slog.Warn("Cannot get value from indicator", "error", err)

		return 0, fmt.Errorf("adx value: %w", err)
	}

	adxValue := adxValueMap[indicatoradx.Value]

	return adxValue, nil
}

func (d *RSIADX) getRSI() (float64, error) {
	rsiValueMap, err := d.rsi.Value()
	if err != nil {
		slog.Warn("Cannot get value from indicator", "error", err)

		return 0, fmt.Errorf("rsi value: %w", err)
	}

	rsiValue := rsiValueMap[indicatorrsi.Value]

	return rsiValue, nil
}
