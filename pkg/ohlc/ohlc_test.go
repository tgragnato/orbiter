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

package ohlc_test

import (
	"errors"
	"testing"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
)

func TestPerformance(t *testing.T) {
	t.Parallel()

	candle := &ohlc.OHLC{Open: 100, High: 150, Low: 80, Close: 90}
	if got := candle.PerformanceInPercentage(); got != -10 {
		t.Errorf("performance = %v, want -10", got)
	}
	if got := candle.PerformanceFromOpenToHighAbsolute(); got != 50 {
		t.Errorf("open to high = %v, want 50", got)
	}
	if got := candle.PerformanceFromOpenToLowAbsolute(); got != -20 {
		t.Errorf("open to low = %v, want -20", got)
	}
	if got := candle.VolatilityInPercentage(); got != 70 {
		t.Errorf("volatility = %v, want 70", got)
	}
	if got := candle.ReversionPerformanceFromHighAbsolute(); got != -40 {
		t.Errorf("high to close = %v, want -40", got)
	}

	candle.Close = 120
	if got := candle.PerformanceInPercentage(); got != 20 {
		t.Errorf("performance = %v, want 20", got)
	}
	candle.Open, candle.Close = 50, 100
	if got := candle.PerformanceInPercentage(); got != 100 {
		t.Errorf("performance = %v, want 100", got)
	}
}

func TestNewCandleAndAge(t *testing.T) {
	t.Parallel()

	timestamp := time.Date(2026, 1, 1, 10, 15, 0, 0, time.UTC)
	candle := ohlc.New("TEST", timestamp)
	if candle.Instrument != "TEST" || !candle.Time.Equal(timestamp) {
		t.Errorf("candle: instrument = %q, time = %v", candle.Instrument, candle.Time)
	}
	if got := candle.Age(timestamp.Add(time.Minute)); got != time.Minute {
		t.Errorf("Age() = %v, want %v", got, time.Minute)
	}
}

func TestForceClose(t *testing.T) {
	t.Parallel()

	timestamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	candle := ohlc.New("TEST", timestamp)
	if candle.Closed() {
		t.Fatal("new candle is closed")
	}
	candle.ForceClose()
	if !candle.Closed() || !candle.Time.Equal(timestamp) {
		t.Errorf("closed = %t, time = %v", candle.Closed(), candle.Time)
	}
}

func TestValidateDirectCandle(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	valid := ohlc.OHLC{
		Instrument: "TEST", Open: 100, High: 110, Low: 90, Close: 105,
		Time: start,
	}
	tests := []struct {
		name   string
		candle ohlc.OHLC
		want   error
	}{
		{"valid direct candle", valid, nil},
		{"no prices", ohlc.OHLC{}, ohlc.ErrNoData},
		{"low above high", ohlc.OHLC{Low: 111, High: 110}, ohlc.ErrLowHigherThanHigh},
		{"open above high", ohlc.OHLC{Open: 111, High: 110, Low: 90}, ohlc.ErrOpenHigherThanHigh},
		{"open below low", ohlc.OHLC{Open: 89, High: 110, Low: 90}, ohlc.ErrOpenLowerThanLow},
		{"close above high", ohlc.OHLC{Open: 100, High: 110, Low: 90, Close: 111}, ohlc.ErrCloseHigherThanHigh},
		{"close below low", ohlc.OHLC{Open: 100, High: 110, Low: 90, Close: 89}, ohlc.ErrCloseLowerThanLow},
		{"missing instrument", ohlc.OHLC{Open: 100, High: 110, Low: 90, Close: 105}, ohlc.ErrMissingInstrument},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.candle.Validate(); !errors.Is(err, tt.want) {
				t.Errorf("Validate() = %v, want %v", err, tt.want)
			}
		})
	}
}
