package strategy

import (
	"math"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
)

// ScoringStrategy supplies shared candle-based scoring state.
type ScoringStrategy struct {
	name           string
	candleDuration time.Duration
	warmUp         uint
	update         func(*ohlc.OHLC) float64
	score          float64
}

// NewScoringStrategy constructs the shared scoring state.
func NewScoringStrategy(
	name string, duration time.Duration, warmUp uint, update func(*ohlc.OHLC) float64,
) *ScoringStrategy {
	return &ScoringStrategy{name: name, candleDuration: duration, warmUp: warmUp, update: update, score: 0}
}

// Name returns the strategy name.
func (s *ScoringStrategy) Name() string { return s.name }

// String returns the strategy name.
func (s *ScoringStrategy) String() string { return s.name }

// GetCandleDuration returns the candle duration.
func (s *ScoringStrategy) GetCandleDuration() time.Duration { return s.candleDuration }

// GetWarmUpCandleAmount returns the number of candles required for scoring.
func (s *ScoringStrategy) GetWarmUpCandleAmount() uint { return s.warmUp }

// Update updates the bounded score from a candle.
func (s *ScoringStrategy) Update(candle *ohlc.OHLC) {
	s.score = math.Max(-1, math.Min(1, s.update(candle)))
}

// Score returns the score of the latest candle.
func (s *ScoringStrategy) Score(_ []*ohlc.OHLC) float64 { return s.score }
