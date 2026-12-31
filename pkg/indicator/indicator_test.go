package indicator_test

import (
	"slices"
	"testing"

	"tgragnato.it/orbiter/pkg/indicator"
	"tgragnato.it/orbiter/pkg/indicator/adx"
	"tgragnato.it/orbiter/pkg/indicator/round"
	"tgragnato.it/orbiter/pkg/indicator/rsi"
	"tgragnato.it/orbiter/pkg/indicator/sma"
	"tgragnato.it/orbiter/pkg/indicator/stoch"
	"tgragnato.it/orbiter/pkg/indicator/stochrsi"
	"tgragnato.it/orbiter/pkg/ohlc"
)

func TestIndicatorValueResultKeys(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		indicator indicator.Indicator
		keys      []string
	}{
		{"ADX", adx.New(14), []string{adx.Value}},
		{"round", round.New(), []string{
			round.LowerRoundNumberWeak, round.LowerRoundNumberStrong,
			round.UpperRoundNumberWeak, round.UpperRoundNumberStrong,
		}},
		{"RSI", rsi.New(14), []string{rsi.Value}},
		{"SMA", sma.New(14), []string{sma.Value}},
		{"stochastic", stoch.New(14, 3), []string{stoch.ValueK, stoch.ValueD}},
		{"stochastic RSI", stochrsi.New(5, 2, 14), []string{stochrsi.ValueK, stochrsi.ValueD}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.indicator.ValueResultKeys(); !slices.Equal(got, tt.keys) {
				t.Fatalf("ValueResultKeys() = %v, want %v", got, tt.keys)
			}
			for i := range 60 {
				price := 100 + float64(i%7)
				candle := &ohlc.OHLC{Open: price, High: price + 1, Low: price - 1, Close: price}
				candle.ForceClose()
				tt.indicator.Insert(candle)
			}
			values, err := tt.indicator.Value()
			if err != nil {
				t.Fatalf("Value() error: %v", err)
			}
			if len(values) != len(tt.keys) {
				t.Fatalf("Value() keys = %v, want %v", values, tt.keys)
			}
			for _, key := range tt.keys {
				if _, ok := values[key]; !ok {
					t.Errorf("Value() is missing key %q", key)
				}
			}
		})
	}
}
