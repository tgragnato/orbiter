package bodyratio_test

import (
	"math"
	"testing"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
	"tgragnato.it/orbiter/pkg/strategy/bodyratio"
)

func TestMetadataThroughInterface(t *testing.T) {
	t.Parallel()

	var s strategy.Strategy = bodyratio.New(24 * time.Hour)
	if got := s.Name(); got != "body-ratio-feature" {
		t.Errorf("Name() = %q, want %q", got, "body-ratio-feature")
	}
	if got := s.GetCandleDuration(); got != 24*time.Hour {
		t.Errorf("GetCandleDuration() = %v, want %v", got, 24*time.Hour)
	}
	if got := s.GetWarmUpCandleAmount(); got != 1 {
		t.Errorf("GetWarmUpCandleAmount() = %d, want 1", got)
	}
}

func TestScore(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		bars []ohlc.OHLC
		want []float64
	}{
		{"body ratio",
			[]ohlc.OHLC{{Open: 100, High: 110, Low: 90, Close: 108}, {Open: 100, High: 100, Low: 100, Close: 100}},
			[]float64{0.4, 0}},
		{"negative body ratio", []ohlc.OHLC{{Open: 100, High: 110, Low: 90, Close: 92}}, []float64{-0.4}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := bodyratio.New(time.Hour)
			for i := range tt.bars {
				s.Update(&tt.bars[i])
				if got := s.Score(nil); math.Abs(got-tt.want[i]) > 1e-12 {
					t.Errorf("candle %d: got %v, want %v", i, got, tt.want[i])
				}
			}
		})
	}
}
