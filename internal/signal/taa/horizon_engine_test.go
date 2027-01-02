package taa_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"tgragnato.it/orbiter/internal/ml"
	"tgragnato.it/orbiter/internal/portfolio"
	"tgragnato.it/orbiter/internal/portfolio/fx"
	"tgragnato.it/orbiter/internal/signal"
	"tgragnato.it/orbiter/internal/signal/taa"
)

type fakeForecasts struct {
	values []ml.HorizonForecast
	err    error
}

type horizonStore struct {
	holdings []portfolio.Holding
}

func (s *horizonStore) ListHoldings(context.Context) ([]portfolio.Holding, error) {
	return s.holdings, nil
}

func (s *horizonStore) ToggleAllocation(context.Context, int64) error {
	return nil
}

func (s *horizonStore) ToggleTAAEnabled(context.Context, string) error {
	return nil
}

func (s *horizonStore) TotalRealizedPnL(context.Context) (float64, error) {
	return 0, nil
}

type taaFXStore struct{ rates []fx.Rate }

func (s taaFXStore) UpsertRates(context.Context, []fx.Rate) error { return nil }
func (s taaFXStore) GetRate(context.Context, string, string, time.Time) (float64, bool, error) {
	return 0, false, nil
}
func (s taaFXStore) GetRateOnOrBefore(context.Context, string, string, time.Time) (float64, bool, error) {
	return 0, false, nil
}
func (s taaFXStore) GetRates(_ context.Context, base, quote string, from, until time.Time) ([]fx.Rate, error) {
	var result []fx.Rate
	for _, rate := range s.rates {
		if rate.BaseCurrency == base && rate.QuoteCurrency == quote &&
			!rate.Date.Before(from) && !rate.Date.After(until) {
			result = append(result, rate)
		}
	}
	return result, nil
}

type taaFXProvider struct{ rates []fx.Rate }

func (p taaFXProvider) GetRates(string, string, time.Time, time.Time) ([]fx.Rate, error) {
	return p.rates, nil
}

func (f *fakeForecasts) Forecasts(context.Context) ([]ml.HorizonForecast, error) {
	return f.values, f.err
}

func TestHorizonEvaluationSeparatesPeriodsAndInvalidates(t *testing.T) {
	t.Parallel()

	store := &horizonStore{holdings: []portfolio.Holding{
		{
			Symbol: "A", Quantity: 1, MarketPrice: 100, Currency: "EUR",
			AllocationType: portfolio.AllocationSatellite, TAAEnabled: true,
		},
		{
			Symbol: "B", Quantity: 1, MarketPrice: 100, Currency: "EUR",
			AllocationType: portfolio.AllocationSatellite, TAAEnabled: true,
		},
	}}
	source := &fakeForecasts{values: []ml.HorizonForecast{
		{Horizon: ml.Horizon{Name: "1w", Bars: 5}, Symbols: []string{"A", "B"}, Scores: map[string]ml.Forecast{
			"A": {Conviction: 0.8, LogReturn: 0.1}, "B": {Conviction: -0.5, LogReturn: -0.1},
		}},
		{Horizon: ml.Horizon{Name: "1m", Bars: 21}, Symbols: []string{"A", "B"}, Scores: map[string]ml.Forecast{
			"A": {Conviction: 0.8, LogReturn: 0.1},
		}},
	}}
	dispatcher := signal.NewMemoryDispatcher()
	engine := taa.NewHorizonEngine(
		store, &taa.NullPMCReader{}, source, dispatcher,
		taa.Config{Currency: "EUR", Buffer: 0.01},
	)
	evaluateHorizonNoError(t, engine)
	snapshot := dispatcher.Snapshot()
	assertInitialHorizonSnapshot(t, snapshot)
	snapshot.Horizons[0].Rows[0].Instrument = "changed"
	if dispatcher.Snapshot().Horizons[0].Rows[0].Instrument != "A" {
		t.Fatal("snapshot exposes internal rows")
	}
	source.values = nil
	evaluateHorizonNoError(t, engine)
	if got := dispatcher.Snapshot(); len(got.Horizons) != 0 {
		t.Fatalf("previous horizon was not invalidated: %+v", got)
	}
	source.err = errors.New("offline")
	if err := engine.Evaluate(context.Background()); err == nil || dispatcher.Snapshot().Error == "" {
		t.Fatal("failed evaluation not reported")
	}
}

func evaluateHorizonNoError(t *testing.T, engine *taa.Engine) {
	t.Helper()

	if err := engine.Evaluate(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func assertInitialHorizonSnapshot(t *testing.T, snapshot signal.Snapshot) {
	t.Helper()

	if !snapshot.MultiHorizon ||
		len(snapshot.Horizons) != 2 ||
		!snapshot.Horizons[0].Rows[0].HasSignal ||
		snapshot.Horizons[1].Rows[0].HasSignal ||
		snapshot.Horizons[1].Rows[0].Status != "Incomplete" ||
		snapshot.Horizons[1].Rows[1].Available {
		t.Fatalf("incorrect horizon results: %+v", snapshot)
	}
}

func TestHorizonEvaluationRequiresComparableReturnsAndCurrencies(t *testing.T) {
	t.Parallel()

	store := &horizonStore{holdings: []portfolio.Holding{
		{
			Symbol: "A", Quantity: 1, MarketPrice: 100, Currency: "EUR",
			AllocationType: portfolio.AllocationSatellite, TAAEnabled: true,
		},
		{
			Symbol: "B", Quantity: 1, MarketPrice: 100, Currency: "USD",
			AllocationType: portfolio.AllocationSatellite, TAAEnabled: true,
		},
	}}
	source := &fakeForecasts{values: []ml.HorizonForecast{{
		Horizon: ml.Horizon{Name: "1w", Bars: 5}, Symbols: []string{"A", "B"},
		Scores: map[string]ml.Forecast{
			"A": {Conviction: 0.9, LogReturn: 0.00001},
			"B": {Conviction: -0.8, LogReturn: -0.00001},
		},
	}}}
	dispatcher := signal.NewMemoryDispatcher()
	engine := taa.NewHorizonEngine(
		store, &taa.NullPMCReader{}, source, dispatcher,
		taa.Config{Currency: "EUR", Buffer: 0.01},
	)
	if err := engine.Evaluate(context.Background()); err != nil {
		t.Fatal(err)
	}

	if row := dispatcher.Snapshot().Horizons[0].Rows[0]; row.Status != "Incomplete" || row.HasSignal {
		t.Fatalf("mixed currencies produced a trade: %+v", row)
	}
	store.holdings[1].Currency = "EUR"
	if err := engine.Evaluate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if row := dispatcher.Snapshot().Horizons[0].Rows[0]; row.Status != "Blocked" || row.HasSignal {
		t.Fatalf("conviction was mistaken for expected return: %+v", row)
	}
	source.values[0].Scores["A"] = ml.Forecast{Conviction: 0.9, LogReturn: 0.2}
	if err := engine.Evaluate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if row := dispatcher.Snapshot().Horizons[0].Rows[0]; row.Status != "Blocked" || row.HasSignal {
		t.Fatalf("incomplete rebalance was published: %+v", row)
	}
}

func TestHorizonEvaluationConvertsSatelliteNAVToBaseCurrency(t *testing.T) {
	t.Parallel()

	at := time.Date(2025, 2, 10, 0, 0, 0, 0, time.UTC)
	store := &horizonStore{holdings: []portfolio.Holding{
		{
			Symbol: "EUR", Quantity: 1, MarketPrice: 100, Currency: "EUR",
			AllocationType: portfolio.AllocationSatellite, TAAEnabled: true,
		},
		{
			Symbol: "USD", Quantity: 1, MarketPrice: 100, Currency: "USD",
			AllocationType: portfolio.AllocationSatellite, TAAEnabled: true,
		},
	}}
	source := &fakeForecasts{values: []ml.HorizonForecast{{
		Horizon: ml.Horizon{Name: "1w", Bars: 5}, Symbols: []string{"EUR", "USD"},
		Scores: map[string]ml.Forecast{
			"EUR": {Conviction: 0.9, LogReturn: 0.2, MarketDataAt: at},
			"USD": {Conviction: 0.9, LogReturn: 0.2, MarketDataAt: at},
		},
	}}}
	provider := taaFXProvider{rates: []fx.Rate{{BaseCurrency: "USD", QuoteCurrency: "EUR", Date: at, Rate: 0.5}}}
	fxService := fx.NewService(provider, taaFXStore(provider))
	dispatcher := signal.NewMemoryDispatcher()
	engine := taa.NewHorizonEngine(store, &taa.NullPMCReader{}, source, dispatcher, taa.Config{Currency: "EUR"}).
		WithFXService(fxService)
	if err := engine.Evaluate(context.Background()); err != nil {
		t.Fatal(err)
	}
	snapshot := dispatcher.Snapshot()
	if len(snapshot.Horizons) != 1 {
		t.Fatalf("unexpected evaluation: %+v", snapshot)
	}
	signalsBySymbol := make(map[string]signal.Message)
	for _, row := range snapshot.Horizons[0].Rows {
		if row.HasSignal {
			signalsBySymbol[row.Instrument] = row.Signal
		}
	}
	if len(signalsBySymbol) != 2 ||
		math.Abs(signalsBySymbol["EUR"].Delta+25) > 1e-6 ||
		math.Abs(signalsBySymbol["USD"].Delta-25) > 1e-6 ||
		signalsBySymbol["USD"].Currency != "EUR" {
		t.Fatalf("signals were not sized in base currency: %+v", signalsBySymbol)
	}
}
