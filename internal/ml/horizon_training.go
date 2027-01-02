package ml

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"
)

// HorizonTrainingResult contains the model and its out-of-sample calibration.
type HorizonTrainingResult struct {
	Forest          *Forest
	PredictionScale float64
	Folds           []WalkForwardResult
}

// TrainHorizon validates chronologically, then trains on the latest known labels.
func TrainHorizon(
	ctx context.Context,
	samples []TimedSample,
	features []int,
	bars int,
	cfg WalkForwardConfig,
) (HorizonTrainingResult, error) {
	err := validateHorizonTrainingConfig(features, bars, cfg)
	if err != nil {
		return HorizonTrainingResult{}, fmt.Errorf("ml.TrainHorizon: invalid training configuration: %w", err)
	}

	sets, err := horizonFolds(samples, bars, cfg)
	if err != nil {
		return HorizonTrainingResult{}, err
	}

	folds, predictions, err := validateHorizonFolds(ctx, sets, features, cfg)
	if err != nil {
		return HorizonTrainingResult{}, err
	}

	scale, err := horizonPredictionScale(predictions)
	if err != nil {
		return HorizonTrainingResult{}, err
	}

	err = ctx.Err()
	if err != nil {
		return HorizonTrainingResult{}, fmt.Errorf("ml.TrainHorizon: %w", err)
	}

	forest, err := fitHorizon(samples, features, cfg)
	if err != nil {
		return HorizonTrainingResult{}, fmt.Errorf("ml.TrainHorizon: final fit: %w", err)
	}

	return HorizonTrainingResult{Forest: forest, PredictionScale: scale, Folds: folds}, nil
}

func validateHorizonTrainingConfig(features []int, bars int, cfg WalkForwardConfig) error {
	if bars < 1 || cfg.TrainSize < 1 || cfg.TestSize < 1 ||
		cfg.NTrees < 1 || len(features) == 0 {
		return ErrInvalidConfig
	}

	return nil
}

func validateHorizonFolds(
	ctx context.Context,
	sets []horizonFold,
	features []int,
	cfg WalkForwardConfig,
) ([]WalkForwardResult, []float64, error) {
	var (
		folds          []WalkForwardResult
		allPredictions []float64
	)

	for fold, set := range sets {
		err := ctx.Err()
		if err != nil {
			return nil, nil, fmt.Errorf("ml.TrainHorizon: %w", err)
		}

		forest, err := fitHorizon(set.train, features, cfg)
		if err != nil {
			return nil, nil, fmt.Errorf("ml.TrainHorizon: fit: %w", err)
		}

		predictions, labels := make([]float64, len(set.test)), make([]float64, len(set.test))
		for i := range set.test {
			predictions[i] = forest.Predict(set.test[i].Sample.Features)
			labels[i] = set.test[i].Sample.Label
		}

		allPredictions = append(allPredictions, predictions...)
		folds = append(folds, WalkForwardResult{
			Fold:       fold,
			TrainStart: 0,
			TrainEnd:   0,
			TestStart:  0,
			TestEnd:    0,
			Metrics: Metrics{
				Fold:    fold,
				MSE:     MSE(predictions, labels),
				MAE:     MAE(predictions, labels),
				Sortino: 0,
			},
			Forest: forest,
		})
	}

	return folds, allPredictions, nil
}

func horizonPredictionScale(predictions []float64) (float64, error) {
	var mean float64
	for _, prediction := range predictions {
		mean += prediction
	}

	mean /= float64(len(predictions))

	var variance float64
	for _, prediction := range predictions {
		variance += (prediction - mean) * (prediction - mean)
	}

	scale := math.Sqrt(variance / float64(len(predictions)))
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		return 0, fmt.Errorf(
			"ml.TrainHorizon: predictions have no finite dispersion: %w",
			ErrInvalidConfig,
		)
	}

	return scale, nil
}

type horizonFold struct{ train, test []TimedSample }

// HorizonTrainable checks that both chronological validation folds have sufficient data.
func HorizonTrainable(samples []TimedSample, bars int, cfg WalkForwardConfig) error {
	if bars < 1 || cfg.TrainSize < 1 || cfg.TestSize < 1 {
		return fmt.Errorf("ml.HorizonTrainable: invalid configuration: %w", ErrInvalidConfig)
	}

	_, err := horizonFolds(samples, bars, cfg)

	return err
}

func horizonFolds(samples []TimedSample, bars int, cfg WalkForwardConfig) ([]horizonFold, error) {
	dates := make([]time.Time, 0, len(samples))
	for i := range samples {
		sample := &samples[i]
		if sample.Symbol == "" || sample.AsOf.IsZero() || !sample.LabelEnd.After(sample.AsOf) {
			return nil, fmt.Errorf("ml.TrainHorizon: invalid sample dates or symbol: %w", ErrInvalidConfig)
		}

		dates = append(dates, sample.AsOf.UTC().Truncate(calendarDay))
	}

	slices.SortFunc(dates, time.Time.Compare)
	dates = slices.Compact(dates)
	second := len(dates) - cfg.TestSize

	first := second - cfg.TestSize - bars
	if first < 0 {
		return nil, fmt.Errorf("ml.TrainHorizon: insufficient dates: %w", ErrInsufficientSamples)
	}

	var folds []horizonFold

	for fold, start := range []int{first, second} {
		startDate := dates[start]
		endDate := dates[start+cfg.TestSize-1].Add(calendarDay)

		var before time.Time
		if fold == 0 {
			before = dates[second]
		}

		train, test := splitHorizonSamples(samples, startDate, endDate, before)
		if len(train) < cfg.TrainSize || len(test) < cfg.TestSize {
			return nil, fmt.Errorf(
				"ml.TrainHorizon: fold %d has %d training and %d test samples: %w",
				fold, len(train), len(test), ErrInsufficientSamples,
			)
		}

		folds = append(folds, horizonFold{train: train, test: test})
	}

	return folds, nil
}

func fitHorizon(timed []TimedSample, features []int, cfg WalkForwardConfig) (*Forest, error) {
	sorted := append([]TimedSample(nil), timed...)
	slices.SortStableFunc(sorted, func(a, b TimedSample) int {
		if cmp := a.AsOf.Compare(b.AsOf); cmp != 0 {
			return cmp
		}

		return cmpSymbol(a.Symbol, b.Symbol)
	})
	sorted = sorted[len(sorted)-cfg.TrainSize:]

	training := make([]Sample, len(sorted))
	for i := range sorted {
		training[i] = sorted[i].Sample
	}

	nFeatures := int(math.Round(math.Sqrt(float64(len(features)))))

	forest := NewForest(cfg.NTrees, cfg.MaxDepth, cfg.MinSamples, nFeatures)

	err := forest.FitWithFeatures(training, cfg.NTrees, features)
	if err != nil {
		return nil, err
	}

	return forest, nil
}

func splitHorizonSamples(
	samples []TimedSample,
	testStart, testEnd, testLabelsBefore time.Time,
) ([]TimedSample, []TimedSample) {
	var train, test []TimedSample

	for i := range samples {
		sample := &samples[i]
		if sample.AsOf.Before(testStart) && sample.LabelEnd.Before(testStart) {
			train = append(train, *sample)
		} else if !sample.AsOf.Before(testStart) && sample.AsOf.Before(testEnd) &&
			(testLabelsBefore.IsZero() || sample.LabelEnd.Before(testLabelsBefore)) {
			test = append(test, *sample)
		}
	}

	return train, test
}

func cmpSymbol(a, b string) int {
	if a < b {
		return -1
	}

	if a > b {
		return 1
	}

	return 0
}
