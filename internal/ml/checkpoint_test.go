//nolint:testpackage // test file accesses package internals or test fixtures
package ml

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestHorizonCheckpointRejectsInvalidTree(t *testing.T) {
	t.Parallel()

	roots := []*nodeData{
		nil,
		{
			FeatureIdx: featureCount,
			Left:       &nodeData{IsLeaf: true},
			Right:      &nodeData{IsLeaf: true},
		},
	}
	for _, root := range roots {
		data, err := encodeForestData(&forestData{Trees: []*treeData{{Root: root}}})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := unmarshalHorizonForest(data); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("invalid tree error = %v", err)
		}
	}
}

func TestHorizonCheckpointPreservesCalibration(t *testing.T) {
	t.Parallel()

	forest := NewForest(1, 2, 1, 1)
	samples := make([]Sample, 0, 10)
	for i := range 10 {
		var sample Sample
		sample.Features[FeatReturn1] = float64(i)
		sample.Label = float64(i) / 10
		samples = append(samples, sample)
	}

	if err := forest.FitWithFeatures(samples, 1, []int{FeatReturn1}); err != nil {
		t.Fatal(err)
	}
	encoded, err := marshalHorizonForest(forest, "v1", 0.17)
	if err != nil {
		t.Fatal(err)
	}
	restored, version, scale, err := unmarshalHorizonForest(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if version != "v1" || scale != 0.17 ||
		math.Abs(
			restored.ConvictionScore(samples[3].Features, scale)-
				forest.ConvictionScore(samples[3].Features, 0.17),
		) > 1e-12 {
		t.Fatal("checkpoint changed the model or calibration")
	}
}

func TestLoadHorizonRejectsIncompatibleVersion(t *testing.T) {
	t.Parallel()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	forest := NewForest(1, 2, 1, 1)
	var sample Sample
	forest.Fit([]Sample{sample}, 1)
	encoded, err := marshalHorizonForest(forest, "old", 0.1)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("SELECT model_data, created_at").WithArgs("1w").
		WillReturnRows(sqlmock.NewRows([]string{"model_data", "created_at"}).AddRow(encoded, time.Now().UTC()))
	loadedForest, loadedScale, loadedAt, loadErr := NewCheckpoint(db).LoadHorizon(context.Background(), "1w", "new")
	if loadedForest != nil || loadedScale != 0 || !loadedAt.IsZero() {
		t.Fatal("incompatible checkpoint unexpectedly loaded")
	}
	if !errors.Is(loadErr, ErrInvalidConfig) {
		t.Fatalf("expected incompatible checkpoint, got %v", loadErr)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
