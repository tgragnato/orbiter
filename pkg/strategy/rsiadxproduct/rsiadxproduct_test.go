package rsiadxproduct_test

import (
	"math"
	"math/rand"
	"testing"
	"time"

	talib "github.com/markcheno/go-talib"

	"tgragnato.it/orbiter/pkg/ohlc"
	"tgragnato.it/orbiter/pkg/strategy/rsiadxproduct"
)

func TestMatchesBatch(t *testing.T) {
	t.Parallel()

	const count = 1000
	rng := rand.New(rand.NewSource(42))
	opens, highs := make([]float64, count), make([]float64, count)
	lows, closes := make([]float64, count), make([]float64, count)
	price := 100.0
	for i := range count {
		opens[i] = price
		price *= 1 + (rng.Float64()-0.5)*0.08
		closes[i] = price
		highs[i] = math.Max(opens[i], closes[i]) + rng.Float64()
		lows[i] = math.Min(opens[i], closes[i]) - rng.Float64()
		if i >= 300 && i < 350 {
			opens[i], highs[i], lows[i], closes[i] = 100, 100, 100, 100
			price = 100
		}
		if i >= 500 && i < 550 {
			price = 1e-14 * (1 + float64(i%5)/10)
			opens[i], highs[i], lows[i], closes[i] = price, price, price, price
		}
	}
	rsi := talib.Rsi(closes, 14)
	adx := talib.Adx(highs, lows, closes, 14)
	s := rsiadxproduct.New(time.Hour)
	for i := range closes {
		s.Update(&ohlc.OHLC{Open: opens[i], High: highs[i], Low: lows[i], Close: closes[i]})
		expected := math.Max(-1, math.Min(1, (rsi[i]/100)*(adx[i]/100)))
		if got := s.Score(nil); got != expected {
			t.Fatalf("candle %d: got %.17g, want %.17g", i, got, expected)
		}
	}
}

func TestFlatPrices(t *testing.T) {
	t.Parallel()

	s := rsiadxproduct.New(time.Hour)
	for i := range 100 {
		s.Update(&ohlc.OHLC{Open: 100, High: 100, Low: 100, Close: 100})
		if got := s.Score(nil); got != 0 {
			t.Fatalf("candle %d: got %v, want 0", i, got)
		}
	}
}
