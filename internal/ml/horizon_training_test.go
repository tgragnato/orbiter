//nolint:testpackage // test file accesses package internals or test fixtures
package ml

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSplitHorizonSamplesPurgesAcrossSymbols(t *testing.T) {
	t.Parallel()

	start := time.Date(2025, 1, 10, 0, 0, 0, 0, time.UTC)
	samples := []TimedSample{
		{Symbol: "A", AsOf: start.AddDate(0, 0, -5), LabelEnd: start.AddDate(0, 0, -1)},
		{Symbol: "B", AsOf: start.AddDate(0, 0, -5), LabelEnd: start.AddDate(0, 0, 1)},
		{Symbol: "A", AsOf: start.Add(time.Hour), LabelEnd: start.AddDate(0, 0, 3)},
		{Symbol: "B", AsOf: start.Add(time.Hour), LabelEnd: start.AddDate(0, 0, 8)},
	}
	train, test := splitHorizonSamples(samples, start, start.AddDate(0, 0, 2), start.AddDate(0, 0, 5))
	if len(train) != 1 || train[0].Symbol != "A" || len(test) != 1 || test[0].Symbol != "A" {
		t.Fatalf("train=%+v test=%+v", train, test)
	}
}

func TestTrainHorizonRequiresTwoValidFolds(t *testing.T) {
	t.Parallel()

	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	samples := make([]TimedSample, 0, 80)
	for i := range 80 {
		var sample Sample
		sample.Features[FeatReturn1] = float64(i % 7)
		sample.Label = float64(i%7) / 100
		samples = append(samples, TimedSample{
			Sample: sample, Symbol: "A", AsOf: start.AddDate(0, 0, i), LabelEnd: start.AddDate(0, 0, i+5),
		})
	}
	cfg := WalkForwardConfig{TrainSize: 20, TestSize: 5, NTrees: 2, MaxDepth: 2, MinSamples: 2}
	result, err := TrainHorizon(context.Background(), samples, []int{FeatReturn1}, 5, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if result.Forest == nil || len(result.Folds) != 2 || result.PredictionScale <= 0 {
		t.Fatalf("invalid result: %+v", result)
	}
	_, err = TrainHorizon(context.Background(), samples[:25], []int{FeatReturn1}, 5, cfg)
	if !errors.Is(err, ErrInsufficientSamples) {
		t.Fatalf("insufficient data error = %v", err)
	}
}
