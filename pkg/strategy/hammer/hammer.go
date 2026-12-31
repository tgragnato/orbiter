// Package hammer implements a hammer candlestick scoring strategy.
package hammer

import (
	"math"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
)

// Hammer scores candlesticks.
type Hammer struct {
	candleDuration time.Duration
	score          float64
}

// New creates a hammer strategy for the given candle duration.
func New(candleDuration time.Duration) *Hammer {
	return &Hammer{candleDuration: candleDuration, score: 0}
}

// Name returns the strategy name.
func (h *Hammer) Name() string {
	return strategy.NameHammer
}

// GetCandleDuration returns the candle duration.
func (h *Hammer) GetCandleDuration() time.Duration {
	return h.candleDuration
}

// GetWarmUpCandleAmount returns the number of candles required for scoring.
func (h *Hammer) GetWarmUpCandleAmount() uint {
	return 1
}

// Update updates the score from the latest candle.
func (h *Hammer) Update(candle *ohlc.OHLC) {
	body := math.Abs(candle.Close - candle.Open)
	lowerShadow := math.Min(candle.Open, candle.Close) - candle.Low
	upperShadow := candle.High - math.Max(candle.Open, candle.Close)

	h.score = 0

	if body == 0 {
		return
	}

	if lowerShadow > 2*body && upperShadow < body {
		h.score = 1
	} else if upperShadow > 2*body && lowerShadow < body {
		h.score = -1
	}
}

// Score returns 1 for a hammer, -1 for an inverted hammer, and 0 otherwise.
func (h *Hammer) Score(_ []*ohlc.OHLC) float64 {
	return h.score
}

// String returns the strategy name.
func (h *Hammer) String() string {
	return h.Name()
}
