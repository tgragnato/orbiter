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

//nolint:testpackage // accesses unexported field previousLows
package harami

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
		closeVal := open + step
		high := open + 1.0
		low := open - 1.0

		if step > 0 {
			high = closeVal + 1.0
			low = open - 1.0
		} else if step < 0 {
			high = open + 1.0
			low = closeVal - 1.0
		}

		candle := &ohlc.OHLC{
			Instrument: "",
			Open:       open,
			High:       high,
			Low:        low,
			Close:      closeVal,
			Time:       start.Add(time.Duration(idx) * time.Hour),
		}
		candle.ForceClose()
		candles[idx] = candle
	}

	return candles
}

func TestHarami_Name(t *testing.T) {
	t.Parallel()

	harami := New("test", time.Minute*60)
	if strategy.NameHarami != harami.Name() {
		t.Fatalf("expected %q, got %q", strategy.NameHarami, harami.Name())
	}
}

//nolint:funlen // table-driven subtests require length
func TestHarami_Score(t *testing.T) {
	t.Parallel()

	t.Run("Insufficient Candles", func(t *testing.T) {
		t.Parallel()

		harami := New("test", time.Minute*60)
		candles := generateTestCandles(1, 100.0, 1.0)

		got := harami.Score(candles)
		if got != 0.0 {
			t.Errorf("Score() = %v, want 0.0 for less than 2 candles", got)
		}
	})

	t.Run("Zero Previous Body", func(t *testing.T) {
		t.Parallel()

		harami := New("test", time.Minute*60)

		// Create previous candle with Open == Close (Doji / zero body)
		prev := &ohlc.OHLC{
			Instrument: "",
			Open:       100.0,
			High:       101.0,
			Low:        99.0,
			Close:      100.0,
			Time:       time.Now(),
		}
		prev.ForceClose()

		current := &ohlc.OHLC{
			Instrument: "",
			Open:       100.0,
			High:       102.0,
			Low:        99.5,
			Close:      101.5,
			Time:       time.Now().Add(time.Hour),
		}
		current.ForceClose()

		got := harami.Score([]*ohlc.OHLC{prev, current})
		if got != 0.0 {
			t.Errorf("Score() = %v, want 0.0 when previous body is zero", got)
		}
	})

	t.Run("Bullish Harami (Positive Score)", func(t *testing.T) {
		t.Parallel()

		harami := New("test", time.Minute*60)

		// Large Bearish candle followed by small Bullish candle
		prev := &ohlc.OHLC{
			Instrument: "",
			Open:       100.0,
			High:       101.0,
			Low:        79.0,
			Close:      80.0, // body = 20
			Time:       time.Now(),
		}
		prev.ForceClose()

		current := &ohlc.OHLC{
			Instrument: "",
			Open:       82.0,
			High:       86.0,
			Low:        81.0,
			Close:      84.0, // body = 2
			Time:       time.Now().Add(time.Hour),
		}
		current.ForceClose()

		got := harami.Score([]*ohlc.OHLC{prev, current})
		if got <= 0.0 {
			t.Errorf("Score() = %v, want > 0.0 for Bullish Harami pattern", got)
		}
	})

	t.Run("Bearish Harami (Negative Score)", func(t *testing.T) {
		t.Parallel()

		harami := New("test", time.Minute*60)

		// Large Bullish candle followed by small Bearish candle
		prev := &ohlc.OHLC{
			Instrument: "",
			Open:       80.0,
			High:       101.0,
			Low:        79.0,
			Close:      100.0, // body = 20
			Time:       time.Now(),
		}
		prev.ForceClose()

		current := &ohlc.OHLC{
			Instrument: "",
			Open:       98.0,
			High:       99.0,
			Low:        95.0,
			Close:      96.0, // body = 2
			Time:       time.Now().Add(time.Hour),
		}
		current.ForceClose()

		got := harami.Score([]*ohlc.OHLC{prev, current})
		if got >= 0.0 {
			t.Errorf("Score() = %v, want < 0.0 for Bearish Harami pattern", got)
		}
	})
}
