package stochrsik_test

import (
	"math"
	"math/rand"
	"testing"
	"time"

	talib "github.com/markcheno/go-talib"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy/stochrsik"
)

func TestMatchesBatch(t *testing.T) {
	t.Parallel()

	rng := rand.New(rand.NewSource(42))
	closes := make([]float64, 1000)
	price := 100.0
	for i := range closes {
		price *= 1 + (rng.Float64()-0.5)*0.08
		if i >= 300 && i < 350 {
			price = 100
		}
		if i >= 500 && i < 550 {
			price = 1e-14 * (1 + float64(i%5)/10)
		}
		closes[i] = price
	}
	want, _ := talib.StochRsi(closes, 14, 14, 3, talib.SMA)
	s := stochrsik.New(time.Hour)
	for i := range closes {
		s.Update(&ohlc.OHLC{Close: closes[i]})
		expected := math.Max(-1, math.Min(1, want[i]/100))
		if got := s.Score(nil); got != expected {
			t.Fatalf("candle %d: got %.17g, want %.17g", i, got, expected)
		}
	}
}

func TestFlatPrices(t *testing.T) {
	t.Parallel()

	s := stochrsik.New(time.Hour)
	for i := range 100 {
		s.Update(&ohlc.OHLC{Open: 100, High: 100, Low: 100, Close: 100})
		if got := s.Score(nil); got != 0 {
			t.Fatalf("candle %d: got %v, want 0", i, got)
		}
	}
}
