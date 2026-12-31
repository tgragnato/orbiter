package heikinashidirection_test

import (
	"math"
	"testing"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy/heikinashidirection"
)

func TestScore(t *testing.T) {
	t.Parallel()

	s := heikinashidirection.New(time.Hour)
	bars := []ohlc.OHLC{{Open: 100, High: 100, Low: 100, Close: 100}, {Open: 110, High: 110, Low: 110, Close: 110}}
	want := []float64{0, 0.1}
	for i := range bars {
		s.Update(&bars[i])
		if got := s.Score(nil); math.Abs(got-want[i]) > 1e-12 {
			t.Errorf("candle %d: got %v, want %v", i, got, want[i])
		}
	}
}

func TestClampScore(t *testing.T) {
	t.Parallel()

	s := heikinashidirection.New(time.Hour)
	for range 10 {
		s.Update(&ohlc.OHLC{Open: 100, High: 100, Low: 100, Close: 100})
	}
	s.Update(&ohlc.OHLC{Open: 300, High: 300, Low: 300, Close: 300})
	if got := s.Score(nil); got != 1 {
		t.Errorf("spike score = %v, want 1", got)
	}
}
