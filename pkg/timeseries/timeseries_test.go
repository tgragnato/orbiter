package timeseries_test

import (
	"math"
	"testing"

	"tgragnato.it/orbiter/pkg/timeseries"
)

func TestSMADistance(t *testing.T) {
	t.Parallel()

	if got := timeseries.SMADistance(110, 100); got != 0.1 {
		t.Errorf("SMADistance = %v, want 0.1", got)
	}
	if got := timeseries.SMADistance(110, 0); got != 0 {
		t.Errorf("SMADistance with zero average = %v, want 0", got)
	}
}

func TestSMASlope(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		sma    []float64
		barIdx int
		lag    int
		want   float64
	}{
		{"rising", []float64{100, 110}, 1, 1, 0.1},
		{"falling", []float64{100, 90}, 1, 1, -0.1},
		{"lag before series start", []float64{100, 110}, 1, 5, 0},
		{"unconverged warm-up", []float64{0, 110}, 1, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := timeseries.SMASlope(tt.sma, tt.barIdx, tt.lag); math.IsNaN(got) || math.Abs(got-tt.want) > 1e-9 {
				t.Errorf("SMASlope = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLogReturn(t *testing.T) {
	t.Parallel()

	prices := []float64{100, 110, 121}
	want := math.Log(121.0 / 100.0)
	if got := timeseries.LogReturn(prices, 2, 2); math.IsNaN(got) || math.Abs(got-want) > 1e-9 {
		t.Errorf("LogReturn = %v, want %v", got, want)
	}
	if got := timeseries.LogReturn(prices, 1, 5); got != 0 {
		t.Errorf("LogReturn with unavailable lag = %v, want 0", got)
	}
	if got := timeseries.LogReturn([]float64{0, 100}, 1, 1); got != 0 {
		t.Errorf("LogReturn with zero reference = %v, want 0", got)
	}
}

func TestLogReturnWindow(t *testing.T) {
	t.Parallel()

	got := timeseries.LogReturnWindow([]float64{100, 110, 121}, 2, 2)
	if len(got) != 2 {
		t.Fatalf("got %d returns, want 2", len(got))
	}
	for _, value := range got {
		if want := math.Log(1.1); math.IsNaN(value) || math.Abs(value-want) > 1e-12 {
			t.Errorf("return = %v, want %v", value, want)
		}
	}
	if got := timeseries.LogReturnWindow([]float64{100, 110}, 1, 2); got != nil {
		t.Errorf("unavailable window = %v, want nil", got)
	}
	if got := timeseries.LogReturnWindow([]float64{100, 0, 110}, 2, 2); got != nil {
		t.Errorf("window with non-positive close = %v, want nil", got)
	}
}

func TestVolatilityRatio(t *testing.T) {
	t.Parallel()

	prices := []float64{1, 1, 1, math.E, 1}
	if got := timeseries.VolatilityRatio(prices, 4, 2, 4); math.IsNaN(got) || math.Abs(got-math.Sqrt2) > 1e-12 {
		t.Errorf("VolatilityRatio = %v, want %v", got, math.Sqrt2)
	}
	if got := timeseries.VolatilityRatio(prices, 1, 2, 4); got != 0 {
		t.Errorf("VolatilityRatio with unavailable window = %v, want 0", got)
	}
	if got := timeseries.VolatilityRatio([]float64{100, 100, 100}, 2, 1, 2); got != 0 {
		t.Errorf("VolatilityRatio with zero volatility = %v, want 0", got)
	}
}

func TestReturnZScore(t *testing.T) {
	t.Parallel()

	prices := []float64{100, 110, 132, 145.2}
	if got, want := timeseries.ReturnZScore(prices, 3, 3), -1/math.Sqrt2; math.IsNaN(got) || math.Abs(got-want) > 1e-12 {
		t.Errorf("ReturnZScore = %v, want %v", got, want)
	}
	if got := timeseries.ReturnZScore(prices, 1, 3); got != 0 {
		t.Errorf("ReturnZScore with unavailable window = %v, want 0", got)
	}
	if got := timeseries.ReturnZScore([]float64{100, 100, 100}, 2, 2); got != 0 {
		t.Errorf("ReturnZScore with zero variance = %v, want 0", got)
	}
}
