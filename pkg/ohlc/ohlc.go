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

// Package ohlc provides OHLC (Open High Low Close) candle data structures.
package ohlc

import (
	"errors"
	"fmt"
	"time"
)

const (
	percentMultiplier  = 100
	heikinAshiOpenDiv  = 2
	heikinAshiCloseDiv = 4
)

var (
	// ErrNoData is returned when no price data has been received.
	ErrNoData = errors.New("no data received")
	// ErrLowHigherThanHigh is returned when low is higher than high.
	ErrLowHigherThanHigh = errors.New("low is higher than High")
	// ErrOpenHigherThanHigh is returned when open is higher than high.
	ErrOpenHigherThanHigh = errors.New("open is higher than High")
	// ErrOpenLowerThanLow is returned when open is lower than low.
	ErrOpenLowerThanLow = errors.New("open is lower than Low")
	// ErrCloseHigherThanHigh is returned when close is higher than high.
	ErrCloseHigherThanHigh = errors.New("close is higher than High")
	// ErrCloseLowerThanLow is returned when close is lower than low.
	ErrCloseLowerThanLow = errors.New("close is lower than Low")
	// ErrMissingInstrument is returned when instrument name is missing.
	ErrMissingInstrument = errors.New("instrument name is missing")
)

// OHLC represents a full candle.
type OHLC struct {
	Instrument string
	Time       time.Time
	Open       float64
	High       float64
	Low        float64
	Close      float64
	closed     bool
}

// New creates a new OHLC candle for the given instrument.
func New(instrument string, timestamp time.Time) *OHLC {
	return &OHLC{
		Instrument: instrument,
		Time:       timestamp,
		Open:       0,
		High:       0,
		Low:        0,
		Close:      0,
		closed:     false,
	}
}

// Age returns the age of the candle relative to the given time.
func (o *OHLC) Age(now time.Time) time.Duration {
	return now.Sub(o.Time)
}

// Closed reports whether the candle has been marked as closed.
func (o *OHLC) Closed() bool {
	return o.closed
}

// ForceClose marks the candle as closed.
func (o *OHLC) ForceClose() {
	o.closed = true
}

// HasPriceData reports whether at least one OHLC price is nonzero.
func (o *OHLC) HasPriceData() bool {
	return o.Open != 0 || o.High != 0 || o.Low != 0 || o.Close != 0
}

// PerformanceFromOpenToHighAbsolute returns the percentage performance from open to high.
func (o *OHLC) PerformanceFromOpenToHighAbsolute() float64 {
	if o.Open == 0 {
		return 0
	}

	return ((o.High - o.Open) / o.Open * percentMultiplier)
}

// PerformanceFromOpenToLowAbsolute returns the percentage performance from open to low.
func (o *OHLC) PerformanceFromOpenToLowAbsolute() float64 {
	if o.Open == 0 {
		return 0
	}

	return ((o.Low - o.Open) / o.Open * percentMultiplier)
}

// PerformanceInPercentage returns the percentage change from open to close.
func (o *OHLC) PerformanceInPercentage() float64 {
	if o.Open == 0 {
		return 0
	}

	return ((o.Close - o.Open) / o.Open * percentMultiplier)
}

// ReversionPerformanceFromHighAbsolute returns the percentage reversion from high to close.
func (o *OHLC) ReversionPerformanceFromHighAbsolute() float64 {
	if o.High == 0 {
		return 0
	}

	return ((o.Close - o.High) / o.High * percentMultiplier)
}

// String returns a human-readable representation of the candle.
func (o *OHLC) String() string {
	return fmt.Sprintf("OHLC(%s, Open=%g High=%g Low=%g Close=%g, Time=%s)",
		o.Instrument, o.Open, o.High, o.Low, o.Close, o.Time)
}

// Validate returns an error if the candle is invalid.
func (o *OHLC) Validate() error {
	if !o.HasPriceData() {
		return ErrNoData
	}

	if o.Low > o.High {
		return ErrLowHigherThanHigh
	}

	if o.Open > o.High {
		return ErrOpenHigherThanHigh
	}

	if o.Open < o.Low {
		return ErrOpenLowerThanLow
	}

	if o.Close > o.High {
		return ErrCloseHigherThanHigh
	}

	if o.Close < o.Low {
		return ErrCloseLowerThanLow
	}

	if o.Instrument == "" {
		return ErrMissingInstrument
	}

	return nil
}

// VolatilityInPercentage returns the volatility of the candle as a percentage of open.
func (o *OHLC) VolatilityInPercentage() float64 {
	if o.Open == 0 {
		return 0
	}

	return ((o.High - o.Low) / o.Open * percentMultiplier)
}

// ToHeikinAshi calculates a Heikin Ashi candle from two OHLC candles.
func ToHeikinAshi(previous, now *OHLC) *OHLC {
	heikinAshi := *now
	heikinAshi.Open = (previous.Open + previous.Close) / heikinAshiOpenDiv
	heikinAshi.Close = (now.Open + now.Close + now.High + now.Low) / heikinAshiCloseDiv
	heikinAshi.High = max(now.High, heikinAshi.Open, heikinAshi.Close)
	heikinAshi.Low = min(now.Low, heikinAshi.Open, heikinAshi.Close)

	return &heikinAshi
}
