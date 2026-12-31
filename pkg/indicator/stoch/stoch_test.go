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

package stoch_test

import (
	"math"
	"testing"

	talib "github.com/markcheno/go-talib"

	"tgragnato.it/orbiter/pkg/indicator/stoch"
	"tgragnato.it/orbiter/pkg/ohlc"
)

func TestStoch_Value(t *testing.T) {
	t.Parallel()

	var stoch20 = stoch.New(14, 3)

	total := 0
	prices := 0

	for i := 1; i < 100; i++ {
		bar := &ohlc.OHLC{Open: float64(i), High: float64(i), Low: float64(i), Close: float64(i)}
		total += i
		prices++

		bar.ForceClose()
		stoch20.Insert(bar)
	}

	stoch20Value, err := stoch20.Value()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if stoch20Value[stoch.ValueK] != 100 {
		t.Fatalf("expected %v, got %v", 100, stoch20Value[stoch.ValueK])
	}

	if stoch20Value[stoch.ValueD] != 100 {
		t.Fatalf("expected %v, got %v", 100, stoch20Value[stoch.ValueD])
	}
}

func TestStoch_Value_Down(t *testing.T) {
	t.Parallel()

	var stoch20 = stoch.New(14, 3)

	total := 0
	prices := 0

	for i := 100; i > 0; i-- {
		bar := &ohlc.OHLC{Open: float64(i), High: float64(i), Low: float64(i), Close: float64(i)}
		total += i
		prices++

		bar.ForceClose()
		stoch20.Insert(bar)
	}

	stoch20Value, err := stoch20.Value()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if stoch20Value[stoch.ValueK] != 0 {
		t.Fatalf("expected %v, got %v", 0, stoch20Value[stoch.ValueK])
	}
}

func TestStochMatchesTalibKAndD(t *testing.T) {
	t.Parallel()

	const fastK, fastD = 14, 3
	indicator := stoch.New(fastK, fastD)
	var highs, lows, closes []float64
	different := false
	for i := range 60 {
		closePrice := 100 + float64(i%7-3)*2
		bar := &ohlc.OHLC{Open: 100, High: 110, Low: 90, Close: closePrice}
		bar.ForceClose()
		indicator.Insert(bar)
		highs = append(highs, bar.High)
		lows = append(lows, bar.Low)
		closes = append(closes, bar.Close)
		if len(closes) > fastK*fastD {
			highs, lows, closes = highs[1:], lows[1:], closes[1:]
		}

		wantK, wantD := talib.StochF(highs, lows, closes, fastK, fastD, talib.SMA)
		got, err := indicator.Value()
		if err != nil {
			t.Fatalf("candle %d: Value() error: %v", i, err)
		}
		last := len(closes) - 1
		if math.IsNaN(got[stoch.ValueK]) || math.IsNaN(got[stoch.ValueD]) ||
			math.Abs(got[stoch.ValueK]-wantK[last]) > 1e-12 ||
			math.Abs(got[stoch.ValueD]-wantD[last]) > 1e-12 {
			t.Fatalf("candle %d: K/D = %v/%v, want %v/%v",
				i, got[stoch.ValueK], got[stoch.ValueD], wantK[last], wantD[last])
		}
		different = different || math.Abs(wantK[last]-wantD[last]) > 1e-12
	}
	if !different {
		t.Fatal("fixture never distinguishes %K from %D")
	}
}
