package featurizer

import (
	"tgragnato.it/orbiter/internal/portfolio/data"
	"tgragnato.it/orbiter/pkg/ohlc"
)

// adjustedBar returns a bar's dividend/split-adjusted close together with the
// factor that rescales its raw open/high/low onto the same price scale.
//
// Anything that relates the current bar's extremes to a previous close — true
// range, directional movement, cross-bar candle patterns — reads the whole
// adjustment gap as market range when the two sides live on different scales,
// and that gap shrinks towards the most recent bar, so it also injects a
// spurious trend into otherwise stationary features.
func adjustedBar(candle data.Candle) (float64, float64) {
	closePrice := candle.AdjustedClose
	if closePrice <= 0 {
		closePrice = candle.Close
	}

	factor := 1.0
	if candle.Close > 0 {
		factor = closePrice / candle.Close
	}

	return closePrice, factor
}

// candleToOHLC converts a data.Candle (float64 fields) to *ohlc.OHLC
// (float64 fields) so strategy indicators can consume it.
// The resulting candle is treated as a closed EOD bar.
func candleToOHLC(candle data.Candle, symbol string) *ohlc.OHLC {
	price, factor := adjustedBar(candle)

	ohlcBar := ohlc.New(symbol, candle.Time)
	ohlcBar.Open = candle.Open * factor
	ohlcBar.High = candle.High * factor
	ohlcBar.Low = candle.Low * factor
	ohlcBar.Close = price
	// Preserve the existing assumption that provider EOD bars are closed.
	ohlcBar.ForceClose()

	return ohlcBar
}
