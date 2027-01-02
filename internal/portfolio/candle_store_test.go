//nolint:testpackage // test file accesses package internals or test fixtures
package portfolio

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestCandleHistoryCoveragePersistence(t *testing.T) {
	t.Parallel()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	store := NewPostgresStore(db)
	from := time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)
	through := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mock.ExpectExec("INSERT INTO candle_history_coverage").
		WithArgs("A", from, through).WillReturnResult(sqlmock.NewResult(0, 1))
	if err := store.SetCandleHistoryCoverage(context.Background(), "A", from, through); err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("SELECT covered_from, covered_through FROM candle_history_coverage").
		WithArgs("A").WillReturnRows(sqlmock.NewRows([]string{"covered_from", "covered_through"}).AddRow(from, through))
	gotFrom, gotThrough, err := store.CandleHistoryCoverage(context.Background(), "A")
	if err != nil || !gotFrom.Equal(from) || !gotThrough.Equal(through) {
		t.Fatalf("coverage = %v..%v, error %v", gotFrom, gotThrough, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
