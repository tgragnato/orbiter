package haramipattern_test

import (
	"math"
	"testing"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy/haramipattern"
)

func TestScore(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		bars []ohlc.OHLC
		want []float64
	}{
		{"bullish harami", []ohlc.OHLC{{Open: 110, Close: 100}, {Open: 102, Close: 108}}, []float64{0, 1}},
		{"bearish harami", []ohlc.OHLC{{Open: 100, Close: 110}, {Open: 108, Close: 102}}, []float64{0, -1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := haramipattern.New(time.Hour)
			for i := range tt.bars {
				s.Update(&tt.bars[i])
				if got := s.Score(nil); math.Abs(got-tt.want[i]) > 1e-12 {
					t.Errorf("candle %d: got %v, want %v", i, got, tt.want[i])
				}
			}
		})
	}
}
