//nolint:testpackage // accesses unexported candleToOHLC
package featurizer

import (
	"testing"
	"time"

	"tgragnato.it/orbiter/internal/portfolio/data"
)

func TestCandleToOHLCPreservesMetadataAndCloses(t *testing.T) {
	t.Parallel()

	timestamp := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	candle := data.Candle{
		Time: timestamp, Open: 90, High: 110, Low: 80, Close: 100, AdjustedClose: 50,
	}
	bar := candleToOHLC(candle, "TEST")
	if bar.Instrument != "TEST" || !bar.Time.Equal(timestamp) || !bar.Closed() {
		t.Errorf("instrument = %q, time = %v, closed = %t", bar.Instrument, bar.Time, bar.Closed())
	}
	if bar.Open != 45 || bar.High != 55 || bar.Low != 40 || bar.Close != 50 {
		t.Errorf("adjusted OHLC = %v/%v/%v/%v, want 45/55/40/50", bar.Open, bar.High, bar.Low, bar.Close)
	}
}
