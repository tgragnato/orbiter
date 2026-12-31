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

// Package stoch provides a Stochastic oscillator indicator.
package stoch

import (
	"fmt"

	"github.com/markcheno/go-talib"

	"tgragnato.it/orbiter/pkg/circularbuffer"
	"tgragnato.it/orbiter/pkg/ohlc"
)

// ValueK is the map key for the Stochastic %K value.
const ValueK = "Stoch_VALUE_K"

// ValueD is the map key for the Stochastic %D value.
const ValueD = "Stoch_VALUE_D"

// Stoch computes the Stochastic oscillator over a circular buffer of OHLC data.
type Stoch struct {
	closePrices *circularbuffer.CircularBuffer
	highPrices  *circularbuffer.CircularBuffer
	lowPrices   *circularbuffer.CircularBuffer
	fastKPeriod int
	fastDPeriod int
}

// New creates a new Stoch indicator with the given fast K and fast D periods.
func New(fastKPeriod, fastDPeriod int) *Stoch {
	return &Stoch{
		closePrices: circularbuffer.New(1, fastKPeriod*fastDPeriod),
		highPrices:  circularbuffer.New(1, fastKPeriod*fastDPeriod),
		lowPrices:   circularbuffer.New(1, fastKPeriod*fastDPeriod),
		fastKPeriod: fastKPeriod,
		fastDPeriod: fastDPeriod,
	}
}

// Insert adds a closed OHLC bar to the indicator buffers.
func (v *Stoch) Insert(bar *ohlc.OHLC) {
	if !bar.Closed() {
		return
	}

	v.closePrices.Insert(bar.Close)
	v.highPrices.Insert(bar.High)
	v.lowPrices.Insert(bar.Low)
}

// Value returns the current %K and %D values of the Stochastic oscillator.
func (v *Stoch) Value() (map[string]float64, error) {
	result := map[string]float64{}

	closePrices, err := v.closePrices.GetAll()
	if err != nil {
		return nil, fmt.Errorf("stoch close prices: %w", err)
	}

	highPrices, err := v.highPrices.GetAll()
	if err != nil {
		return nil, fmt.Errorf("stoch high prices: %w", err)
	}

	lowPrices, err := v.lowPrices.GetAll()
	if err != nil {
		return nil, fmt.Errorf("stoch low prices: %w", err)
	}

	stochK, stochD := talib.StochF(highPrices, lowPrices, closePrices, v.fastKPeriod, v.fastDPeriod, talib.SMA)

	if len(stochK) > 0 {
		result[ValueK] = stochK[len(stochK)-1]
	}

	if len(stochD) > 0 {
		result[ValueD] = stochD[len(stochD)-1]
	}

	return result, nil
}

// ValueResultKeys returns the map keys produced by Value.
func (v *Stoch) ValueResultKeys() []string {
	return []string{ValueK, ValueD}
}
