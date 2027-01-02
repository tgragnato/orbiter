package startup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tgragnato.it/orbiter/internal/ml"
	"tgragnato.it/orbiter/internal/portfolio"
	"tgragnato.it/orbiter/internal/portfolio/data"
	"tgragnato.it/orbiter/internal/portfolio/featurizer"
	"tgragnato.it/orbiter/internal/portfolio/fx"
)

const (
	horizonFeatureVersion = "window-v4"
	maxMarketDataAge      = 7 * 24 * time.Hour
)

var (
	errMissingHorizonInstrument = errors.New("ml: missing instrument or base currency")
	errBaseCurrencyChanged      = errors.New("ml: base currency changed during forecast calculation")
)

type directHorizonHistory struct{ provider *data.YahooProvider }

func (h directHorizonHistory) History(
	ctx context.Context,
	symbol string,
	from, until time.Time,
) ([]data.Candle, error) {
	candles, err := h.provider.GetEODContext(ctx, symbol, from, until)
	if err != nil {
		return nil, fmt.Errorf("startup.directHorizonHistory: fetch %s: %w", symbol, err)
	}

	return candles, nil
}

type horizonCheckpoint interface {
	LoadHorizon(ctx context.Context, modelName, featureVersion string) (*ml.Forest, float64, time.Time, error)
	SaveHorizon(
		ctx context.Context,
		modelName string,
		forest *ml.Forest,
		metrics ml.Metrics,
		featureVersion string,
		scale float64,
	) error
}

type horizonModel struct {
	forest       *ml.Forest
	scale        float64
	trainedAt    time.Time
	baseCurrency string
}

type horizonFXService interface {
	HistoricalRates(ctx context.Context, base, quote string, from, until time.Time) ([]fx.Rate, error)
}

type horizonFXConfig struct {
	service      horizonFXService
	baseCurrency string
	version      uint64
}

type horizonForecastConfig struct {
	fxConfig  horizonFXConfig
	models    map[string]horizonModel
	lastError error
}

type horizonRunner struct {
	store               portfolio.HoldingsStore
	history             featurizer.HorizonHistoryProvider
	checkpoint          horizonCheckpoint
	fxService           horizonFXService
	baseCurrency        string
	baseCurrencyVersion uint64
	cfg                 ml.WalkForwardConfig
	status              atomic.Int32
	mu                  sync.RWMutex
	models              map[string]horizonModel
	lastError           error
	trigger             chan struct{}
	resume              chan struct{}
	updates             chan struct{}
	ready               chan struct{}
}

func newHorizonRunner(
	store portfolio.HoldingsStore,
	history featurizer.HorizonHistoryProvider,
	checkpoint horizonCheckpoint,
	cfg ml.WalkForwardConfig,
) *horizonRunner {
	return &horizonRunner{
		store:               store,
		history:             history,
		checkpoint:          checkpoint,
		fxService:           nil,
		baseCurrency:        "",
		baseCurrencyVersion: 0,
		cfg:                 cfg,
		status:              atomic.Int32{},
		mu:                  sync.RWMutex{},
		models:              make(map[string]horizonModel),
		lastError:           nil,
		trigger:             make(chan struct{}, 1),
		resume:              make(chan struct{}, 1),
		updates:             make(chan struct{}, 1),
		ready:               make(chan struct{}),
	}
}

func (r *horizonRunner) WithFXService(service horizonFXService, baseCurrency string) *horizonRunner {
	r.mu.Lock()
	r.fxService = service
	r.baseCurrency = strings.ToUpper(strings.TrimSpace(baseCurrency))
	r.mu.Unlock()

	return r
}

func (r *horizonRunner) SetBaseCurrency(currency string) {
	currency = strings.ToUpper(strings.TrimSpace(currency))

	r.mu.Lock()
	if r.baseCurrency == currency {
		r.mu.Unlock()

		return
	}

	r.baseCurrency = currency
	r.baseCurrencyVersion++
	r.models = make(map[string]horizonModel)
	r.lastError = nil
	r.mu.Unlock()

	select {
	case r.trigger <- struct{}{}:
	default:
	}
}

func (r *horizonRunner) Status() int32 { return r.status.Load() }

func (r *horizonRunner) Pause() {
	r.status.CompareAndSwap(ml.StatusRunning, ml.StatusPaused)
}

func (r *horizonRunner) Resume() {
	if r.status.CompareAndSwap(ml.StatusPaused, ml.StatusRunning) {
		select {
		case r.resume <- struct{}{}:
		default:
		}
	}
}

func (r *horizonRunner) Trigger() {
	if r.Status() == ml.StatusRunning || r.Status() == ml.StatusPaused {
		return
	}

	select {
	case r.trigger <- struct{}{}:
	default:
	}
}

// Forecasts recomputes scores from current candles and excludes untrainable horizons.
func (r *horizonRunner) Forecasts(ctx context.Context) ([]ml.HorizonForecast, error) {
	config := r.forecastConfig()
	if len(config.models) == 0 {
		if config.lastError != nil {
			return nil, fmt.Errorf("ml: models unavailable: %w", config.lastError)
		}

		return nil, nil
	}

	now := time.Now().UTC()

	history, err := r.loadForecastHistory(ctx, now)
	if err != nil {
		return nil, err
	}

	fxRates := loadForecastFXRates(ctx, config.fxConfig.service, config.fxConfig.baseCurrency, history)

	result := make([]ml.HorizonForecast, 0, len(config.models))
	for _, horizon := range ml.Horizons() {
		model, ok := config.models[horizon.Name]
		if !ok || model.baseCurrency != config.fxConfig.baseCurrency {
			continue
		}

		forecast, available := r.forecastHorizon(
			now, horizon, model, history, fxRates, config.fxConfig.service != nil,
		)
		if available {
			result = append(result, forecast)
		}
	}

	r.mu.RLock()
	configurationChanged := r.baseCurrencyVersion != config.fxConfig.version
	r.mu.RUnlock()

	if configurationChanged {
		return nil, errBaseCurrencyChanged
	}

	return result, nil
}

func (r *horizonRunner) fxConfig() horizonFXConfig {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return horizonFXConfig{
		service: r.fxService, baseCurrency: r.baseCurrency, version: r.baseCurrencyVersion,
	}
}

func (r *horizonRunner) notify() {
	select {
	case r.updates <- struct{}{}:
	default:
	}
}

func (r *horizonRunner) run(ctx context.Context) {
	r.loadCheckpoints(ctx)
	close(r.ready)

	lastAttempt := time.Time{}
	run := func(force bool) {
		if !force && time.Since(lastAttempt) < 24*time.Hour {
			return
		}

		lastAttempt = time.Now().UTC()

		err := r.train(ctx, force)
		if ctx.Err() != nil {
			return
		}

		r.mu.Lock()
		r.lastError = err
		r.mu.Unlock()
		r.notify()

		if err != nil {
			slog.Warn("ml: horizon training failed", "error", err)

			lastAttempt = time.Time{}
		}
	}
	run(false)

	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run(false)
		case <-r.trigger:
			run(true)
		}
	}
}

func (r *horizonRunner) loadCheckpoints(ctx context.Context) {
	if r.checkpoint == nil {
		return
	}

	config := r.fxConfig()
	baseCurrency := config.baseCurrency

	version := horizonFeatureVersionFor(baseCurrency)
	for _, horizon := range ml.Horizons() {
		forest, scale, trainedAt, err := r.checkpoint.LoadHorizon(ctx, horizonModelName(horizon), version)
		if err != nil {
			if !errors.Is(err, ml.ErrNoActiveModel) {
				slog.Warn("ml: horizon checkpoint unavailable", "horizon", horizon.Name, "error", err)
			}

			continue
		}

		r.mu.Lock()
		r.models[horizon.Name] = horizonModel{forest: forest, scale: scale, trainedAt: trainedAt, baseCurrency: baseCurrency}
		r.mu.Unlock()
		slog.Info("ml: horizon checkpoint restored", "horizon", horizon.Name, "trained_at", trainedAt.UTC())
	}
}

func horizonModelName(horizon ml.Horizon) string { return "HORIZON/" + horizon.Name }

func horizonFeatureVersionFor(baseCurrency string) string {
	if baseCurrency == "" {
		return horizonFeatureVersion
	}

	return horizonFeatureVersion + "-" + strings.ToUpper(baseCurrency)
}

func (r *horizonRunner) train(ctx context.Context, force bool) error {
	r.status.Store(ml.StatusRunning)
	defer r.status.Store(ml.StatusDone)

	now := time.Now().UTC()
	config := r.fxConfig()

	history, err := featurizer.LoadHorizonHistory(ctx, r.store, r.history, now)
	if err != nil {
		return fmt.Errorf("startup.horizonRunner.train: load history: %w", err)
	}

	for symbol, fetchErr := range history.Errors {
		slog.Warn("ml: history unavailable", "symbol", symbol, "error", fetchErr)
	}

	fxRates := loadTrainingFXRates(ctx, config.service, config.baseCurrency, history)

	for _, horizon := range ml.Horizons() {
		stop, err := r.trainHorizon(
			ctx, horizon, force, config.baseCurrency, config.version, history, fxRates, config.service != nil,
		)
		if err != nil {
			return err
		}

		if stop {
			return nil
		}
	}

	if len(history.Errors) > 0 {
		return fmt.Errorf(
			"ml: historical data unavailable for %d symbols: %w",
			len(history.Errors),
			featurizer.ErrInsufficientHorizonHistory,
		)
	}

	return nil
}

func (r *horizonRunner) trainHorizon(
	ctx context.Context,
	horizon ml.Horizon,
	force bool,
	baseCurrency string,
	baseCurrencyVersion uint64,
	history featurizer.HorizonHistory,
	fxRates map[string][]float64,
	requireFX bool,
) (bool, error) {
	err := r.waitWhilePaused(ctx)
	if err != nil {
		return false, fmt.Errorf("startup.horizonRunner.train: wait while paused: %w", err)
	}

	r.mu.RLock()
	configurationChanged := r.baseCurrencyVersion != baseCurrencyVersion
	existing, exists := r.models[horizon.Name]
	r.mu.RUnlock()

	if configurationChanged {
		return true, nil
	}

	if !force && exists && time.Since(existing.trainedAt) < 24*time.Hour {
		return false, nil
	}

	samples, features := horizonTrainingSamples(history, horizon, fxRates, requireFX)
	if len(features) == 0 {
		return false, nil
	}

	result, err := ml.TrainHorizon(ctx, samples, features, horizon.Bars, r.cfg)
	if err != nil {
		if !errors.Is(err, ml.ErrInsufficientSamples) {
			slog.Warn("ml: horizon unavailable", "horizon", horizon.Name, "error", err)
		}

		return false, nil
	}

	r.saveHorizonCheckpoint(ctx, horizon, result, baseCurrency)

	r.mu.Lock()
	if r.baseCurrencyVersion != baseCurrencyVersion {
		r.mu.Unlock()

		return true, nil
	}

	r.models[horizon.Name] = horizonModel{
		forest: result.Forest, scale: result.PredictionScale,
		trainedAt: time.Now().UTC(), baseCurrency: baseCurrency,
	}
	r.mu.Unlock()
	r.notify()
	slog.Info("ml: horizon trained", "horizon", horizon.Name, "samples", len(samples))

	return false, nil
}

func (r *horizonRunner) saveHorizonCheckpoint(
	ctx context.Context,
	horizon ml.Horizon,
	result ml.HorizonTrainingResult,
	baseCurrency string,
) {
	if r.checkpoint == nil {
		return
	}

	metrics := result.Folds[len(result.Folds)-1].Metrics

	err := r.checkpoint.SaveHorizon(
		ctx,
		horizonModelName(horizon),
		result.Forest,
		metrics,
		horizonFeatureVersionFor(baseCurrency),
		result.PredictionScale,
	)
	if err != nil {
		slog.Warn("ml: horizon checkpoint save failed", "horizon", horizon.Name, "error", err)
	}
}

func (r *horizonRunner) waitWhilePaused(ctx context.Context) error {
	for r.Status() == ml.StatusPaused {
		select {
		case <-ctx.Done():
			return fmt.Errorf("startup.horizonRunner.waitWhilePaused: context: %w", ctx.Err())
		case <-r.resume:
		}
	}

	err := ctx.Err()
	if err != nil {
		return fmt.Errorf("startup.horizonRunner.waitWhilePaused: context: %w", err)
	}

	return nil
}

func horizonTrainingSamples(
	history featurizer.HorizonHistory, horizon ml.Horizon, ratesBySymbol map[string][]float64, requireFX bool,
) ([]ml.TimedSample, []int) {
	var (
		all      []ml.TimedSample
		features []int
	)

	for _, symbol := range history.Symbols {
		candles, ok := history.Candles[symbol]
		if !ok {
			continue
		}

		var (
			samples []ml.TimedSample
			indices []int
			err     error
		)

		if requireFX {
			rates, exists := ratesBySymbol[symbol]
			if !exists {
				continue
			}

			samples, _, indices, err = featurizer.HorizonSamplesWithFXRates(symbol, candles, horizon.Bars, rates)
		} else {
			samples, _, indices, err = featurizer.HorizonSamples(symbol, candles, horizon.Bars)
		}

		if err != nil {
			switch {
			case errors.Is(err, featurizer.ErrHorizonFXUnavailable):
				slog.Warn("ml: horizon FX unavailable for current window", "symbol", symbol, "horizon", horizon.Name)
			case !errors.Is(err, featurizer.ErrInsufficientHorizonHistory):
				slog.Warn("ml: invalid horizon data", "symbol", symbol, "horizon", horizon.Name, "error", err)
			}

			continue
		}

		features = indices

		all = append(all, samples...)
	}

	return all, features
}

func loadHorizonFXRates(
	ctx context.Context,
	service horizonFXService,
	currency, baseCurrency string,
	candles []data.Candle,
) ([]float64, error) {
	currency = normalizedCurrency(currency)

	baseCurrency = normalizedCurrency(baseCurrency)
	if currency == "" || baseCurrency == "" {
		return nil, errMissingHorizonInstrument
	}

	if len(candles) == 0 {
		return nil, featurizer.ErrInsufficientHorizonHistory
	}

	if currency == baseCurrency {
		return identityHorizonFXRates(len(candles)), nil
	}

	from := candles[0].Time.UTC().AddDate(0, 0, -7)
	until := candles[len(candles)-1].Time.UTC()

	rates, err := service.HistoricalRates(ctx, currency, baseCurrency, from, until)
	if err != nil {
		return nil, fmt.Errorf("startup.loadHorizonFXRates: get rates %s/%s: %w", currency, baseCurrency, err)
	}

	return alignHorizonFXRates(candles, rates), nil
}

func normalizedCurrency(currency string) string {
	return strings.ToUpper(strings.TrimSpace(currency))
}

func identityHorizonFXRates(count int) []float64 {
	rates := make([]float64, count)
	for i := range rates {
		rates[i] = 1
	}

	return rates
}

func alignHorizonFXRates(candles []data.Candle, rates []fx.Rate) []float64 {
	aligned := make([]float64, len(candles))
	rateIndex := -1

	for candleIndex := range candles {
		candle := &candles[candleIndex]
		for rateIndex+1 < len(rates) && !rates[rateIndex+1].Date.After(candle.Time) {
			rateIndex++
		}

		if rateIndex < 0 {
			continue
		}

		rate := rates[rateIndex]

		age := candle.Time.Sub(rate.Date)
		if age >= 0 && age <= maxMarketDataAge && validHorizonFXRate(rate.Rate) {
			aligned[candleIndex] = rate.Rate
		}
	}

	return aligned
}

func validHorizonFXRate(rate float64) bool {
	return rate > 0 && !math.IsNaN(rate) && !math.IsInf(rate, 0)
}

func (r *horizonRunner) forecastConfig() horizonForecastConfig {
	r.mu.RLock()
	defer r.mu.RUnlock()

	models := make(map[string]horizonModel, len(r.models))
	maps.Copy(models, r.models)

	return horizonForecastConfig{
		fxConfig: horizonFXConfig{
			service: r.fxService, baseCurrency: r.baseCurrency, version: r.baseCurrencyVersion,
		},
		models: models, lastError: r.lastError,
	}
}

func (r *horizonRunner) loadForecastHistory(
	ctx context.Context,
	now time.Time,
) (featurizer.HorizonHistory, error) {
	history, err := featurizer.LoadHorizonHistory(ctx, r.store, r.history, now)
	if err != nil {
		return history, fmt.Errorf("startup.horizonRunner.Forecasts: load history: %w", err)
	}

	logUnavailableForecastHistory(history)

	if len(history.Symbols) > 0 && len(history.Errors) == len(history.Symbols) {
		return history, fmt.Errorf(
			"ml: forecast data unavailable for all %d symbols: %w",
			len(history.Symbols),
			featurizer.ErrInsufficientHorizonHistory,
		)
	}

	return history, nil
}

func logUnavailableForecastHistory(history featurizer.HorizonHistory) {
	for symbol, fetchErr := range history.Errors {
		slog.Warn("ml: forecast data unavailable", "symbol", symbol, "error", fetchErr)
	}
}

func loadTrainingFXRates(
	ctx context.Context,
	service horizonFXService,
	baseCurrency string,
	history featurizer.HorizonHistory,
) map[string][]float64 {
	return loadHorizonRates(ctx, service, baseCurrency, history, "ml: FX history unavailable")
}

func loadForecastFXRates(
	ctx context.Context,
	service horizonFXService,
	baseCurrency string,
	history featurizer.HorizonHistory,
) map[string][]float64 {
	return loadHorizonRates(ctx, service, baseCurrency, history, "ml: forecast FX unavailable")
}

func loadHorizonRates(
	ctx context.Context,
	service horizonFXService,
	baseCurrency string,
	history featurizer.HorizonHistory,
	message string,
) map[string][]float64 {
	result := make(map[string][]float64)
	if service == nil {
		return result
	}

	for _, symbol := range history.Symbols {
		rates, err := loadHorizonFXRates(
			ctx, service, history.Currencies[symbol], baseCurrency, history.Candles[symbol],
		)
		if err != nil {
			slog.Warn(message, "symbol", symbol, "base_currency", baseCurrency, "error", err)

			continue
		}

		result[symbol] = rates
	}

	return result
}

func (r *horizonRunner) forecastHorizon(
	now time.Time,
	horizon ml.Horizon,
	model horizonModel,
	history featurizer.HorizonHistory,
	fxRates map[string][]float64,
	requireFX bool,
) (ml.HorizonForecast, bool) {
	samples, _ := horizonTrainingSamples(history, horizon, fxRates, requireFX)
	if ml.HorizonTrainable(samples, horizon.Bars, r.cfg) != nil {
		var emptyForecast ml.HorizonForecast

		return emptyForecast, false
	}

	forecast := ml.HorizonForecast{
		Horizon: horizon, Symbols: append([]string(nil), history.Symbols...),
		Scores: make(map[string]ml.Forecast), Unavailable: make(map[string]string),
	}
	for _, symbol := range history.Symbols {
		r.forecastSymbol(now, horizon, model, symbol, history, fxRates, requireFX, &forecast)
	}

	return forecast, len(forecast.Scores) > 0
}

func (r *horizonRunner) forecastSymbol(
	now time.Time,
	horizon ml.Horizon,
	model horizonModel,
	symbol string,
	history featurizer.HorizonHistory,
	fxRates map[string][]float64,
	requireFX bool,
	forecast *ml.HorizonForecast,
) {
	candles, exists := history.Candles[symbol]
	if !exists {
		return
	}

	var (
		current ml.Sample
		dataAt  time.Time
		err     error
	)

	if requireFX {
		rates, exists := fxRates[symbol]
		if !exists {
			forecast.Unavailable[symbol] = "FX unavailable"

			return
		}

		current, dataAt, err = featurizer.HorizonCurrentWithFXRates(symbol, candles, horizon.Bars, rates)
	} else {
		current, dataAt, err = featurizer.HorizonCurrent(symbol, candles, horizon.Bars)
	}

	if err != nil {
		if errors.Is(err, featurizer.ErrHorizonFXUnavailable) {
			forecast.Unavailable[symbol] = "FX unavailable"
		}

		return
	}

	if dataAt.After(now) || now.Sub(dataAt) > maxMarketDataAge {
		forecast.Unavailable[symbol] = "Stale data"

		return
	}

	prediction := model.forest.Predict(current.Features)

	score := model.forest.ConvictionScore(current.Features, model.scale)
	if !finiteForecastValue(prediction) || !finiteForecastValue(score) {
		slog.Warn("ml: non-finite forecast", "horizon", horizon.Name, "symbol", symbol)

		return
	}

	forecast.Scores[symbol] = ml.Forecast{Conviction: score, LogReturn: prediction, MarketDataAt: dataAt}
}

func finiteForecastValue(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
