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

//nolint:testpackage // accesses unexported fields: closedHACandles, candlesReceived
package heikinashi

import (
	"testing"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

// generateTestCandles creates valid OHLC candles with ForceClose() applied.
func generateTestCandles(count int, startPrice, step float64) []*ohlc.OHLC {
	candles := make([]*ohlc.OHLC, count)
	start := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)

	for idx := range count {
		open := startPrice + float64(idx)*step
		closePrice := open + step
		high := open + 1.0
		low := open - 1.0

		if step > 0 {
			high = closePrice + 1.0
			low = open - 1.0
		} else if step < 0 {
			high = open + 1.0
			low = closePrice - 1.0
		}

		candle := &ohlc.OHLC{
			Open:       open,
			High:       high,
			Low:        low,
			Close:      closePrice,
			Time:       start.Add(time.Duration(idx) * time.Hour),
			Instrument: "",
		}
		candle.ForceClose()
		candles[idx] = candle
	}

	return candles
}

func TestHeikinAshi_Name(t *testing.T) {
	t.Parallel()

	ha := New("test")
	if strategy.NameHeikinAshi != ha.Name() {
		t.Fatalf("expected %q, got %q", strategy.NameHeikinAshi, ha.Name())
	}
}

func TestHeikinAshi_Score(t *testing.T) {
	t.Parallel()

	t.Run("Insufficient Candles", func(t *testing.T) {
		t.Parallel()

		ha := New("test")
		candles := generateTestCandles(2, 100.0, 1.0)

		got := ha.Score(candles)
		if got != 0.0 {
			t.Errorf("Score() = %v, want 0.0 for less than 3 candles", got)
		}
	})

	t.Run("Bullish Trend (Positive Score)", func(t *testing.T) {
		t.Parallel()

		ha := New("test")
		candles := generateTestCandles(4, 100.0, 2.0)

		got := ha.Score(candles)
		if got <= 0.0 {
			t.Errorf("Score() = %v, want > 0.0 for bullish Heikin-Ashi candles", got)
		}
	})

	t.Run("Bearish Trend (Negative Score)", func(t *testing.T) {
		t.Parallel()

		ha := New("test")
		candles := generateTestCandles(4, 200.0, -2.0)

		got := ha.Score(candles)
		if got >= 0.0 {
			t.Errorf("Score() = %v, want < 0.0 for bearish Heikin-Ashi candles", got)
		}
	})
}
