package strategy

const (
	// RSIPeriod is the period used by the feature RSI calculations.
	RSIPeriod = 14
	// IndicatorScale converts between normalized and percentage indicator values.
	IndicatorScale = 100
	zeroTolerance  = 1e-14
)

// IncrementalRSI tracks the RSI used by the scoring strategies.
type IncrementalRSI struct {
	count      int
	previous   float64
	gain, loss float64
}

// Update feeds a close price and returns the current RSI.
func (r *IncrementalRSI) Update(closePrice float64) float64 {
	if r.count == 0 {
		r.previous = closePrice
		r.count++

		return 0
	}

	change := closePrice - r.previous

	r.previous = closePrice
	if r.count > RSIPeriod {
		r.gain *= RSIPeriod - 1
		r.loss *= RSIPeriod - 1
	}

	if change < 0 {
		r.loss -= change
	} else {
		r.gain += change
	}

	r.count++
	if r.count <= RSIPeriod {
		return 0
	}

	r.gain /= RSIPeriod
	r.loss /= RSIPeriod

	total := r.gain + r.loss
	if -zeroTolerance < total && total < zeroTolerance {
		return 0
	}

	return IndicatorScale * (r.gain / total)
}
