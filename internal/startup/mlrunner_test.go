//nolint:testpackage // test file accesses package internals or test fixtures
package startup

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"tgragnato.it/orbiter/internal/ml"
	"tgragnato.it/orbiter/internal/portfolio"
	"tgragnato.it/orbiter/internal/portfolio/data"
	"tgragnato.it/orbiter/internal/portfolio/fx"
	"tgragnato.it/orbiter/internal/signal"
	"tgragnato.it/orbiter/internal/signal/taa"
	"tgragnato.it/orbiter/internal/tui"
)

type horizonTestStore struct{ holdings []portfolio.Holding }

func (s *horizonTestStore) ListHoldings(context.Context) ([]portfolio.Holding, error) {
	return s.holdings, nil
}
func (*horizonTestStore) ToggleAllocation(context.Context, int64) error     { return nil }
func (*horizonTestStore) ToggleTAAEnabled(context.Context, string) error    { return nil }
func (*horizonTestStore) TotalRealizedPnL(context.Context) (float64, error) { return 0, nil }

type horizonTestHistory struct {
	candles map[string][]data.Candle
	errors  map[string]error
}

type horizonTestFX struct{ rates []fx.Rate }

func (f horizonTestFX) HistoricalRates(context.Context, string, string, time.Time, time.Time) ([]fx.Rate, error) {
	return f.rates, nil
}

type horizonTestCheckpoint struct {
	forest *ml.Forest
	scale  float64
	at     time.Time
}

func (c horizonTestCheckpoint) LoadHorizon(context.Context, string, string) (*ml.Forest, float64, time.Time, error) {
	return c.forest, c.scale, c.at, nil
}

func (horizonTestCheckpoint) SaveHorizon(context.Context, string, *ml.Forest, ml.Metrics, string, float64) error {
	return nil
}

func (h *horizonTestHistory) History(_ context.Context, symbol string, _, _ time.Time) ([]data.Candle, error) {
	if err := h.errors[symbol]; err != nil {
		return nil, err
	}
	return h.candles[symbol], nil
}

func TestMLRunnerRestoresCheckpointsBeforeReady(t *testing.T) {
	t.Parallel()

	at := time.Now().UTC()
	forest := ml.NewForest(1, 2, 1, 1)
	store := &horizonTestStore{}
	runner := newHorizonRunner(store, &horizonTestHistory{}, horizonTestCheckpoint{
		forest: forest, scale: 0.1, at: at,
	}, ml.WalkForwardConfig{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runner.run(ctx)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()

	select {
	case <-runner.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("checkpoint restore did not complete")
	}
	runner.mu.RLock()
	model, ok := runner.models["1w"]
	runner.mu.RUnlock()
	if !ok || model.forest != forest || model.scale != 0.1 || !model.trainedAt.Equal(at) {
		t.Fatalf("checkpoint model not restored before ready: %+v, present=%t", model, ok)
	}
}

func TestMLRunnerTrainsAndKeepsMissingSymbolsUnavailable(t *testing.T) {
	t.Parallel()

	candles := runnerTestCandles()
	store := &horizonTestStore{holdings: []portfolio.Holding{
		{Symbol: "A", TAAEnabled: true}, {Symbol: "B", TAAEnabled: true},
	}}
	history := &horizonTestHistory{
		candles: map[string][]data.Candle{"A": candles},
		errors:  map[string]error{"B": errors.New("offline")},
	}
	cfg := ml.WalkForwardConfig{TrainSize: 20, TestSize: 5, NTrees: 2, MaxDepth: 3, MinSamples: 2}
	runner := newHorizonRunner(store, history, nil, cfg)
	if err := runner.train(context.Background(), true); err == nil {
		t.Fatal("expected per-symbol fetch failure to be reported")
	}
	forecasts, err := runner.Forecasts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	assertRunnerForecast(t, forecasts, candles)
	assertStaleRunnerForecastHidden(t, runner, history, candles)
}

func runnerTestCandles() []data.Candle {
	candles := make([]data.Candle, 0, 180)
	start := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -179)
	for i := range 180 {
		price := 100 + float64(i)/10 + 3*math.Sin(float64(i)/4)
		candles = append(candles, data.Candle{
			Time: start.AddDate(0, 0, i), Open: price - 0.1, High: price + 1,
			Low: price - 1, Close: price, AdjustedClose: price,
		})
	}

	return candles
}

func assertRunnerForecast(t *testing.T, forecasts []ml.HorizonForecast, candles []data.Candle) {
	t.Helper()
	if len(forecasts) == 0 || forecasts[0].Horizon.Name != "1w" {
		t.Fatalf("missing trained short horizon: %+v", forecasts)
	}
	if _, ok := forecasts[0].Scores["A"]; !ok {
		t.Fatal("available symbol not scored")
	}
	if _, ok := forecasts[0].Scores["B"]; ok {
		t.Fatal("unavailable symbol must not become a zero score")
	}
	if !forecasts[0].Scores["A"].MarketDataAt.Equal(candles[len(candles)-1].Time) {
		t.Fatal("forecast did not use latest candle")
	}
}

func assertStaleRunnerForecastHidden(
	t *testing.T,
	runner *horizonRunner,
	history *horizonTestHistory,
	candles []data.Candle,
) {
	t.Helper()
	stale := append([]data.Candle(nil), candles...)
	for i := range stale {
		stale[i].Time = stale[i].Time.AddDate(0, 0, -15)
	}
	history.candles["A"] = stale
	forecasts, err := runner.Forecasts(context.Background())
	if err != nil || len(forecasts) != 0 {
		t.Fatalf("horizons with only stale data must be hidden: %+v, %v", forecasts, err)
	}
}

func TestMLRunnerHidesModelWhenHistoryBecomesInsufficient(t *testing.T) {
	t.Parallel()

	store := &horizonTestStore{holdings: []portfolio.Holding{{Symbol: "A", TAAEnabled: true}}}
	history := &horizonTestHistory{candles: map[string][]data.Candle{"A": nil}}
	cfg := ml.WalkForwardConfig{TrainSize: 20, TestSize: 5, NTrees: 2, MaxDepth: 3, MinSamples: 2}
	runner := newHorizonRunner(store, history, nil, cfg)
	runner.models["1w"] = horizonModel{forest: ml.NewForest(0, 3, 2, 1), scale: 0.1}
	forecasts, err := runner.Forecasts(context.Background())
	if err != nil || len(forecasts) != 0 {
		t.Fatalf("untrainable horizon visible: %+v, %v", forecasts, err)
	}
}

func TestMLRunnerReportsColdStartFailure(t *testing.T) {
	t.Parallel()

	store := &horizonTestStore{holdings: []portfolio.Holding{{Symbol: "A", TAAEnabled: true}}}
	history := &horizonTestHistory{errors: map[string]error{"A": errors.New("offline")}}
	runner := newHorizonRunner(store, history, nil, ml.WalkForwardConfig{TrainSize: 20, TestSize: 5, NTrees: 2})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runner.run(ctx)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-runner.updates:
			if _, err := runner.Forecasts(ctx); err != nil {
				return
			}

		case <-timer.C:
			t.Fatal("cold-start data failure was not exposed")
		}
	}
}

func TestHorizonPipelineFromHistoryToTable(t *testing.T) {
	t.Parallel()

	store := &horizonTestStore{holdings: []portfolio.Holding{
		{
			Symbol: "A", Quantity: 1, MarketPrice: 100, Currency: "EUR",
			AllocationType: portfolio.AllocationSatellite, TAAEnabled: true,
		},
		{
			Symbol: "B", Quantity: 1, MarketPrice: 100, Currency: "EUR",
			AllocationType: portfolio.AllocationSatellite, TAAEnabled: true,
		},
	}}
	history := horizonPipelineHistory()
	cfg := ml.WalkForwardConfig{TrainSize: 20, TestSize: 5, NTrees: 2, MaxDepth: 3, MinSamples: 2}
	runner := newHorizonRunner(store, history, nil, cfg)
	if err := runner.train(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	dispatcher := signal.NewMemoryDispatcher()
	engine := taa.NewHorizonEngine(
		store, taa.NullPMCReader{}, runner, dispatcher,
		taa.Config{Currency: "EUR", Buffer: 0.01},
	)
	if err := engine.Evaluate(context.Background()); err != nil {
		t.Fatal(err)
	}
	snapshot := dispatcher.Snapshot()
	assertHorizonPipelineSnapshot(t, snapshot)
	model := tui.NewSignalsTabModelWithML(signal.NewReadModel(dispatcher), runner)
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 140, Height: 25})
	model = updated.(tui.SignalsTabModel)
	batch, ok := model.Init()().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatal("expected ticker and initial refresh")
	}
	updated, _ = model.Update(batch[1]())
	view := updated.(tui.SignalsTabModel).View()
	assertHorizonPipelineTable(t, view)
}

func horizonPipelineHistory() *horizonTestHistory {
	history := &horizonTestHistory{candles: make(map[string][]data.Candle)}
	start := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -179)
	for index, symbol := range []string{"A", "B"} {
		for i := range 180 {
			price := 100 + float64(i)/10 + 3*math.Sin(float64(i)/4+float64(index))
			history.candles[symbol] = append(history.candles[symbol], data.Candle{
				Time: start.AddDate(0, 0, i), Open: price - 0.1, High: price + 1,
				Low: price - 1, Close: price, AdjustedClose: price,
			})
		}
	}
	for _, i := range []int{0, len(history.candles["A"]) - 1} {
		candle := &history.candles["A"][i]
		candle.High = candle.Close - 0.05
	}

	return history
}

func assertHorizonPipelineSnapshot(t *testing.T, snapshot signal.Snapshot) {
	t.Helper()
	if !snapshot.MultiHorizon || len(snapshot.Horizons) < 2 ||
		snapshot.Horizons[0].Name != "1w" || snapshot.Horizons[1].Name != "1m" {
		t.Fatalf("unexpected evaluated horizons: %+v", snapshot)
	}
	if !snapshot.Horizons[0].Rows[0].Available {
		t.Fatalf("symbol with an out-of-range close was not evaluated: %+v", snapshot.Horizons[0].Rows[0])
	}
}

func assertHorizonPipelineTable(t *testing.T, view string) {
	t.Helper()
	for _, text := range []string{"1w", "1m", "A", "B"} {
		if !strings.Contains(view, text) {
			t.Fatalf("missing %q in table: %s", text, view)
		}
	}
	if strings.Contains(view, "History") {
		t.Fatalf("history windows shown instead of forecast horizons: %s", view)
	}
}

func TestLoadHorizonFXRatesForwardFillsOnlyFreshRates(t *testing.T) {
	t.Parallel()

	start := time.Date(2025, 1, 10, 0, 0, 0, 0, time.UTC)
	candles := []data.Candle{
		{Time: start, Currency: "USD"},
		{Time: start.AddDate(0, 0, 1), Currency: "USD"},
		{Time: start.AddDate(0, 0, 10), Currency: "USD"},
	}
	rates := horizonTestFX{rates: []fx.Rate{
		{BaseCurrency: "USD", QuoteCurrency: "EUR", Date: start.AddDate(0, 0, -1), Rate: 0.9},
		{BaseCurrency: "USD", QuoteCurrency: "EUR", Date: start.AddDate(0, 0, 1), Rate: 0.95},
	}}
	aligned, err := loadHorizonFXRates(context.Background(), rates, "USD", "EUR", candles)
	if err != nil {
		t.Fatal(err)
	}
	if aligned[0] != 0.9 || aligned[1] != 0.95 || aligned[2] != 0 {
		t.Fatalf("unexpected aligned FX rates: %v", aligned)
	}
}

func TestBaseCurrencyChangeInvalidatesModelsAndRequestsRetraining(t *testing.T) {
	t.Parallel()

	runner := newHorizonRunner(&horizonTestStore{}, &horizonTestHistory{}, nil, ml.WalkForwardConfig{}).
		WithFXService(horizonTestFX{}, "EUR")
	runner.models["1w"] = horizonModel{forest: ml.NewForest(1, 1, 1, 1), scale: 1}
	runner.SetBaseCurrency("USD")
	if _, exists := runner.models["1w"]; exists {
		t.Fatal("model trained for previous base currency was retained")
	}
	select {
	case <-runner.trigger:
	default:
		t.Fatal("base-currency change did not request retraining")
	}
}
