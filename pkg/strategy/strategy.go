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

package strategy

import (
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
)

// Strategy name constants identify the legacy scoring strategies.
const (
	NameDOJI       = "doji"
	NameHeikinAshi = "heikinashi"
	NameScalper    = "scalper"
	NameStochRSI   = "stochrsi"
	NameRSI        = "rsi"
	NameRSIADX     = "rsiadx"
	NameLowCandle  = "lowcandle"
	NameHarami     = "harami"
	NameHammer     = "hammer"
	NameSMA10      = "sma10"
	NameEngulfing  = "engulfing"
)

// Strategy updates candle-based state and computes a score.
type Strategy interface {
	Name() string
	GetCandleDuration() time.Duration
	GetWarmUpCandleAmount() uint

	// Update feeds the next historical candle to the strategy.
	Update(closedCandle *ohlc.OHLC)

	// Score returns a continuous conviction score used by the ML ensemble.
	// Score reads the current state without mutating it. Existing implementations
	// do not all enforce the [-1, +1] convention.
	Score(window []*ohlc.OHLC) float64
}
