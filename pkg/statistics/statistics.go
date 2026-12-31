// Package statistics provides basic statistical calculations.
package statistics

import "math"

// minSampleSize is the minimum number of values required to compute a standard deviation.
const minSampleSize = 2

// Mean returns the arithmetic mean of values, or 0 when values is empty.
func Mean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}

	sum := 0.0

	for _, v := range values {
		sum += v
	}

	return sum / float64(len(values))
}

// StdDev returns the population standard deviation given a pre-computed mean,
// or 0 when fewer than two values are available.
func StdDev(values []float64, mean float64) float64 {
	if len(values) < minSampleSize {
		return 0
	}

	variance := 0.0

	for _, v := range values {
		diff := v - mean
		variance += diff * diff
	}

	return math.Sqrt(variance / float64(len(values)))
}
