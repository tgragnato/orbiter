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

//nolint:testpackage // accesses unexported fields (previousCandle)
package doji

import (
	"testing"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

func TestDoji_Name(t *testing.T) {
	t.Parallel()

	dojiStrat := New("test")
	if strategy.NameDOJI != dojiStrat.Name() {
		t.Fatalf("expected %q, got %q", strategy.NameDOJI, dojiStrat.Name())
	}
}

func TestDojiMetadataThroughInterface(t *testing.T) {
	t.Parallel()

	var s strategy.Strategy = New("TEST")
	if got := s.Name(); got != strategy.NameDOJI {
		t.Errorf("Name() = %q, want %q", got, strategy.NameDOJI)
	}
	if got := s.GetCandleDuration(); got != time.Hour {
		t.Errorf("GetCandleDuration() = %v, want %v", got, time.Hour)
	}
	if got := s.GetWarmUpCandleAmount(); got != 1 {
		t.Errorf("GetWarmUpCandleAmount() = %d, want 1", got)
	}
}

func TestDoji_Update(t *testing.T) {
	t.Parallel()

	dojiStrat := New("test")
	candle := &ohlc.OHLC{Open: 100, High: 100, Low: 100, Close: 100}
	candle.ForceClose()

	dojiStrat.Update(candle)

	if dojiStrat.previousCandle != candle {
		t.Errorf("expected previousCandle to be updated by Update")
	}
}

//nolint:funlen // test function covers multiple subtests
func TestDoji_Score(t *testing.T) {
	t.Parallel()

	t.Run("Nil Previous Candle", func(t *testing.T) {
		t.Parallel()

		dojiStrat := New("test")

		got := dojiStrat.Score(nil)
		if got != 0.0 {
			t.Errorf("Score() = %v, want 0.0 when previousCandle is nil", got)
		}
	})

	t.Run("DOJI Candle Active", func(t *testing.T) {
		t.Parallel()

		dojiStrat := New("test")
		candle := &ohlc.OHLC{Open: 100, High: 100.01, Low: 100, Close: 100.01}
		candle.ForceClose()

		dojiStrat.Update(candle)

		got := dojiStrat.Score(nil)
		if got != 0.0 {
			t.Errorf("Score() = %v, want 0.0 when previousCandle is DOJI", got)
		}
	})

	t.Run("Non-DOJI Normal Range", func(t *testing.T) {
		t.Parallel()

		dojiStrat := New("test")
		candle := &ohlc.OHLC{Open: 100, High: 105, Low: 100, Close: 105}
		candle.ForceClose()

		dojiStrat.Update(candle)

		got := dojiStrat.Score(nil)
		if got != 0.0 {
			t.Errorf("Score() = %v, want 0.0 when close is within range", got)
		}
	})

	t.Run("Close Above High Breakout", func(t *testing.T) {
		t.Parallel()

		dojiStrat := New("test")
		candle := &ohlc.OHLC{
			Instrument: "",
			Open:       100.0,
			High:       102.0,
			Low:        99.0,
			Close:      103.0, // Close > High
			Time:       time.Now(),
		}
		candle.ForceClose()

		dojiStrat.Update(candle)

		got := dojiStrat.Score(nil)
		if got <= 0.0 {
			t.Errorf("Score() = %v, want > 0.0 when Close > High", got)
		}
	})

	t.Run("Close Below Low Breakout", func(t *testing.T) {
		t.Parallel()

		dojiStrat := New("test")
		candle := &ohlc.OHLC{
			Instrument: "",
			Open:       100.0,
			High:       101.0,
			Low:        98.0,
			Close:      97.0, // Close < Low
			Time:       time.Now(),
		}
		candle.ForceClose()

		dojiStrat.Update(candle)

		got := dojiStrat.Score(nil)
		if got >= 0.0 {
			t.Errorf("Score() = %v, want < 0.0 when Close < Low", got)
		}
	})
}
