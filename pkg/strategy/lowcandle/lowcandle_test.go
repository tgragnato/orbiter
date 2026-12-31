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

package lowcandle_test

import (
	"testing"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
	"tgragnato.it/orbiter/pkg/strategy/lowcandle"
)

// generateTestCandles creates valid OHLC candles with ForceClose() applied.
//
//nolint:unparam // basePrice is always 100.0 in tests; kept parametric for readability
func generateTestCandles(count int, basePrice float64) []*ohlc.OHLC {
	candles := make([]*ohlc.OHLC, count)
	start := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)

	for idx := range count {
		// Alternate prices slightly to create a high/low range
		offset := float64(idx % 3)
		openPrice := basePrice + offset
		closePrice := openPrice + 0.5
		high := openPrice + 2.0
		low := openPrice - 2.0

		candle := &ohlc.OHLC{
			Instrument: "",
			Open:       openPrice,
			High:       high,
			Low:        low,
			Close:      closePrice,
			Time:       start.Add(time.Duration(idx) * time.Hour),
		}
		candle.ForceClose()
		candles[idx] = candle
	}

	return candles
}

func TestLowCandle_Name(t *testing.T) {
	t.Parallel()

	lc := lowcandle.New("test", time.Minute*60)
	if strategy.NameLowCandle != lc.Name() {
		t.Fatalf("expected %q, got %q", strategy.NameLowCandle, lc.Name())
	}
}

//nolint:funlen // test function covers multiple subtests; splitting would reduce readability
func TestLowCandle_Score_And_Update(t *testing.T) {
	t.Parallel()

	t.Run("No WarmUp (Empty Buffers)", func(t *testing.T) {
		t.Parallel()

		lc := lowcandle.New("test", time.Minute*60)
		candles := generateTestCandles(1, 100.0)

		got := lc.Score(candles)
		if got != 0.0 {
			t.Errorf("Score() = %v, want 0.0 when circular buffers are uninitialized", got)
		}
	})

	t.Run("Inside Historical Range (Neutral Score)", func(t *testing.T) {
		t.Parallel()

		lowCandleInst := lowcandle.New("test", time.Minute*60)
		warmUp := generateTestCandles(7, 100.0)

		for _, c := range warmUp {
			lowCandleInst.Update(c)
		}

		// Close price inside range
		testCandles := []*ohlc.OHLC{warmUp[0]}

		got := lowCandleInst.Score(testCandles)
		if got != 0.0 {
			t.Errorf("Score() = %v, want 0.0 for close price inside historical range", got)
		}
	})

	t.Run("Breakout Below Low (Positive Buy Score)", func(t *testing.T) {
		t.Parallel()

		lowCandleInst := lowcandle.New("test", time.Minute*60)
		warmUp := generateTestCandles(7, 100.0)

		for _, c := range warmUp {
			lowCandleInst.Update(c)
		}

		// Historical Low is 98.0, High is 104.5 -> totalRange = 6.5
		// Create a candle with Close = 91.5 (below min low 98.0)
		breakoutCandle := &ohlc.OHLC{
			Instrument: "",
			Open:       93.0,
			High:       94.0,
			Low:        90.0,
			Close:      91.5,
			Time:       time.Now(),
		}
		breakoutCandle.ForceClose()

		got := lowCandleInst.Score([]*ohlc.OHLC{breakoutCandle})
		if got <= 0.0 {
			t.Errorf("Score() = %v, want > 0.0 for breakout below historical low", got)
		}
	})

	t.Run("Breakout Above High (Negative Sell Score)", func(t *testing.T) {
		t.Parallel()

		lowCandleInst := lowcandle.New("test", time.Minute*60)
		warmUp := generateTestCandles(7, 100.0)

		for _, c := range warmUp {
			lowCandleInst.Update(c)
		}

		// Create a candle with Close = 110.0 (above max high 104.5)
		breakoutCandle := &ohlc.OHLC{
			Instrument: "",
			Open:       108.0,
			High:       111.0,
			Low:        107.0,
			Close:      110.0,
			Time:       time.Now(),
		}
		breakoutCandle.ForceClose()

		got := lowCandleInst.Score([]*ohlc.OHLC{breakoutCandle})
		if got >= 0.0 {
			t.Errorf("Score() = %v, want < 0.0 for breakout above historical high", got)
		}
	})
}
