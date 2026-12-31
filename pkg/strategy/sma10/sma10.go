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

// Package sma10 scores price relative to the SMA-10 and SMA-200.
package sma10

import (
	"time"

	"tgragnato.it/orbiter/pkg/indicator/sma"
	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

// SMA scores price relative to the SMA-10 and SMA-200.
type SMA struct {
	sma        *sma.SMA
	sma10      *sma.SMA
	ohlcPeriod time.Duration
}

const (
	smaCandles   = 200
	sma10Candles = 10
)

// New creates an SMA scorer.
func New(_ string, candleDuration time.Duration) *SMA {
	return &SMA{sma: sma.New(smaCandles), sma10: sma.New(sma10Candles), ohlcPeriod: candleDuration}
}

// GetCandleDuration returns the candle duration for this strategy.
func (d *SMA) GetCandleDuration() time.Duration {
	return d.ohlcPeriod
}

// GetWarmUpCandleAmount returns the number of warm-up candles required.
func (d *SMA) GetWarmUpCandleAmount() uint {
	return smaCandles
}

// Name returns the strategy name.
func (d *SMA) Name() string {
	return strategy.NameSMA10
}

// Update feeds a candle to the indicators.
func (d *SMA) Update(closedCandle *ohlc.OHLC) {
	d.feedIndicator(closedCandle)
}

// Score returns a directional conviction in [-1.0, +1.0].
// Close above SMA-200 and below SMA-10 → positive (buy setup).
// Close below SMA-200 and above SMA-10 → negative (sell setup).
//
//nolint:cyclop // inherently complex scoring function with symmetric long/short logic
func (d *SMA) Score(closedCandles []*ohlc.OHLC) float64 {
	if len(closedCandles) == 0 {
		return 0
	}

	smaValue, err := d.sma.Value()
	if err != nil {
		return 0
	}

	sma200 := smaValue[sma.Value]

	sma10val, err := d.sma10.Value()
	if err != nil {
		return 0
	}

	sma10 := sma10val[sma.Value]

	if sma200 == 0 || sma10 == 0 {
		return 0
	}

	closePrice := closedCandles[len(closedCandles)-1].Close

	// Long setup: above SMA-200 trend filter, price dipped below fast SMA-10.
	if closePrice > sma200 && closePrice < sma10 {
		if sma10-sma200 == 0 {
			return 0
		}

		conviction := (sma10 - closePrice) / (sma10 - sma200)
		if conviction > 1 {
			conviction = 1
		}

		return conviction
	}

	// Short setup: below SMA-200 trend filter, price risen above fast SMA-10.
	if closePrice < sma200 && closePrice > sma10 {
		if sma200-sma10 == 0 {
			return 0
		}

		conviction := (closePrice - sma10) / (sma200 - sma10)
		if conviction > 1 {
			conviction = 1
		}

		return -conviction
	}

	return 0
}

func (d *SMA) feedIndicator(closedCandle *ohlc.OHLC) {
	d.sma.Insert(closedCandle)
	d.sma10.Insert(closedCandle)
}
