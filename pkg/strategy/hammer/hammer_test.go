package hammer_test

import (
	"testing"
	"time"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy"
	"tgragnato.it/orbiter/pkg/strategy/hammer"
)

var _ strategy.Strategy = (*hammer.Hammer)(nil)

func TestHammerMetadataThroughInterface(t *testing.T) {
	t.Parallel()

	var s strategy.Strategy = hammer.New(24 * time.Hour)
	if got := s.Name(); got != strategy.NameHammer {
		t.Errorf("Name() = %q, want %q", got, strategy.NameHammer)
	}
	if got := s.GetCandleDuration(); got != 24*time.Hour {
		t.Errorf("GetCandleDuration() = %v, want %v", got, 24*time.Hour)
	}
	if got := s.GetWarmUpCandleAmount(); got != 1 {
		t.Errorf("GetWarmUpCandleAmount() = %d, want 1", got)
	}
}

func TestHammerScore(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                   string
		open, high, low, close float64
		want                   float64
	}{
		{"hammer", 105, 106.5, 100, 106, 1},
		{"inverted hammer", 105, 111, 104.5, 106, -1},
		{"zero body", 105, 106, 100, 105, 0},
		{"no hammer", 105, 107, 104, 106, 0},
		{"lower shadow at threshold", 105, 106.5, 103, 106, 0},
		{"upper shadow at threshold", 105, 108, 104.5, 106, 0},
		{"opposite shadow at threshold", 105, 107, 100, 106, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := hammer.New(time.Hour)
			h.Update(&ohlc.OHLC{Open: tt.open, High: tt.high, Low: tt.low, Close: tt.close})
			if got := h.Score(nil); got != tt.want {
				t.Errorf("hammer signal = %f, want %f", got, tt.want)
			}
		})
	}
}

func TestHammerWarmUpReplacesScore(t *testing.T) {
	t.Parallel()

	h := hammer.New(time.Hour)
	if got := h.Score(nil); got != 0 {
		t.Fatalf("initial score = %v, want 0", got)
	}

	h.Update(&ohlc.OHLC{Open: 105, High: 106.5, Low: 100, Close: 106})
	if got := h.Score(nil); got != 1 {
		t.Fatalf("hammer score = %v, want 1", got)
	}
	if got := h.Score(nil); got != 1 {
		t.Fatalf("repeated score = %v, want 1", got)
	}

	h.Update(&ohlc.OHLC{Open: 105, High: 107, Low: 104, Close: 106})
	if got := h.Score(nil); got != 0 {
		t.Errorf("score after non-hammer = %v, want 0", got)
	}
}
