// Package taa implements the Tactical Asset Allocation signal engine.
// It enforces two per-holding constraints before emitting signals:
//
//  1. Core PMC Floor: emit CORE_PMC_FLOOR_ALERT when market price ≤ PMC.
//
//  2. Satellite Friction Gate: emit REBALANCE or ENTRY only when the ML
//     conviction exceeds the combined friction of broker fees, capital-gains
//     tax, and a configurable safety buffer.
package taa

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"tgragnato.it/orbiter/internal/ml"
	"tgragnato.it/orbiter/internal/portfolio"
	"tgragnato.it/orbiter/internal/portfolio/fx"
	"tgragnato.it/orbiter/internal/signal"
)

// ErrNoPMCReader is returned by NullPMCReader when no PMC reader is configured.
var ErrNoPMCReader = errors.New("no PMC reader configured")

// PMCReader returns the weighted average purchase cost for a given symbol.
// An error means no cost data is available; in that case the floor check is skipped.
type PMCReader interface {
	PMC(ctx context.Context, symbol string) (float64, error)
}

// ConvictionProvider returns the current ML conviction score in [-1,+1] for a
// given holding symbol.
type ConvictionProvider interface {
	Conviction(symbol string) float64
}

// ForecastProvider supplies the current predictions for trained horizons.
type ForecastProvider interface {
	Forecasts(ctx context.Context) ([]ml.HorizonForecast, error)
}

// Config controls the friction gate parameters.
type Config struct {
	// TaxRate is the effective capital-gains tax rate (e.g. 0.26 for 26%).
	TaxRate float64
	// BrokerFeePercent is the broker transaction cost as a fraction (e.g. 0.0019).
	BrokerFeePercent float64
	// MaxBrokerFee caps the broker fee in absolute units of the portfolio base currency.
	// When > 0 the effective fee rate is min(BrokerFeePercent, MaxBrokerFee/positionValue).
	MaxBrokerFee float64
	// Buffer is an additional threshold above taxes+fees required to trade.
	Buffer float64
	// Currency is the ISO 4217 code of the portfolio base currency (e.g. "EUR").
	// It is stamped onto every emitted signal so consumers can format amounts correctly.
	Currency string
}

// Engine evaluates all holdings in the store and emits TAA signals when
// constraints are met.
type Engine struct {
	mu         sync.RWMutex
	evalMu     sync.Mutex
	store      portfolio.HoldingsStore
	pmc        PMCReader
	conviction ConvictionProvider
	symbols    SymbolProvider // optional; nil disables entry signal evaluation
	horizons   ForecastProvider
	fxService  *fx.Service
	dispatcher signal.Dispatcher
	cfg        Config // protected by mu
}

// NewEngine creates a TAA signal engine.
func NewEngine(
	store portfolio.HoldingsStore,
	pmc PMCReader,
	conviction ConvictionProvider,
	symbols SymbolProvider,
	dispatcher signal.Dispatcher,
	cfg Config,
) *Engine {
	return &Engine{
		mu:         sync.RWMutex{},
		evalMu:     sync.Mutex{},
		store:      store,
		pmc:        pmc,
		conviction: conviction,
		symbols:    symbols,
		horizons:   nil,
		fxService:  nil,
		dispatcher: dispatcher,
		cfg:        cfg,
	}
}

// NewHorizonEngine creates an engine driven by distinct forecast horizons.
func NewHorizonEngine(
	store portfolio.HoldingsStore, pmc PMCReader, forecasts ForecastProvider, dispatcher signal.Dispatcher, cfg Config,
) *Engine {
	engine := NewEngine(store, pmc, nil, nil, dispatcher, cfg)
	engine.horizons = forecasts

	return engine
}

// WithFXService enables base-currency valuation for horizon-driven satellite allocations.
func (e *Engine) WithFXService(service *fx.Service) *Engine {
	e.fxService = service

	return e
}

// SetConfig atomically replaces the engine's friction parameters.
// Safe to call while Evaluate is running from another goroutine.
func (e *Engine) SetConfig(cfg Config) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.cfg = cfg
}

// GetConfig returns a snapshot of the current friction parameters.
func (e *Engine) GetConfig() Config {
	e.mu.RLock()
	defer e.mu.RUnlock()

	return e.cfg
}

// Evaluate loads all holdings and dispatches appropriate TAA signals.
// It is safe to call repeatedly (e.g. on an EOD timer).
func (e *Engine) Evaluate(ctx context.Context) error {
	e.evalMu.Lock()
	defer e.evalMu.Unlock()

	cfg := e.GetConfig()

	holdings, err := e.store.ListHoldings(ctx)
	if err != nil {
		err = fmt.Errorf("taa.Evaluate: list holdings: %w", err)
		e.markEvaluationFailed(err)

		return err
	}

	if e.horizons != nil {
		return e.evaluateHorizons(ctx, holdings, cfg)
	}

	now := time.Now().UTC()
	messages := e.legacyMessages(ctx, holdings, cfg, now)

	err = ctx.Err()
	if err != nil {
		e.markEvaluationFailed(err)

		return fmt.Errorf("taa.Evaluate: %w", err)
	}

	if publisher, ok := e.dispatcher.(interface {
		PublishEvaluation(at time.Time, messages []signal.Message)
	}); ok {
		publisher.PublishEvaluation(now, messages)
	} else {
		err = e.dispatchMessages(messages)
		if err != nil {
			return err
		}
	}

	e.logMessages(messages)

	return nil
}

func (e *Engine) legacyMessages(
	ctx context.Context, holdings []portfolio.Holding, cfg Config, now time.Time,
) []signal.Message {
	var messages []signal.Message

	for i := range holdings {
		holding := holdings[i]
		if holding.TAAEnabled && holding.Quantity > 0 && holding.AllocationType == portfolio.AllocationCore {
			if msg, ok := e.evaluateCore(ctx, holding, now); ok {
				messages = append(messages, msg)
			}
		}
	}

	messages = append(messages, optimizeSatellite(holdings, e.conviction, cfg, now)...)
	if e.symbols != nil {
		messages = append(messages, evaluateEntries(holdings, e.symbols.Symbols(), e.conviction, cfg, now)...)
	}

	return messages
}

func (e *Engine) dispatchMessages(messages []signal.Message) error {
	for i := range messages {
		err := e.dispatcher.Dispatch(messages[i])
		if err != nil {
			return fmt.Errorf("taa.Evaluate: dispatch %s: %w", messages[i].Instrument, err)
		}
	}

	return nil
}

func (e *Engine) logMessages(messages []signal.Message) {
	for i := range messages {
		msg := messages[i]
		slog.Info("taa signal evaluated", "symbol", msg.Instrument, "type", msg.Type,
			"current_weight", msg.CurrentWeight, "target_weight", msg.TargetWeight,
			"delta", msg.Delta, "currency", msg.Currency, "market_price", msg.MarketPrice, "pmc", msg.PMC)
	}
}

func (e *Engine) markEvaluationFailed(err error) {
	if publisher, ok := e.dispatcher.(interface{ EvaluationFailed(err error) }); ok {
		publisher.EvaluationFailed(err)
	}
}

func (e *Engine) evaluateCore(ctx context.Context, holding portfolio.Holding, now time.Time) (signal.Message, bool) {
	if holding.MarketPrice <= 0 {
		return signal.Message{
			Type: "", CreatedAt: time.Time{}, Instrument: "", Summary: "", OrderID: "",
			Conviction: 0, TargetWeight: 0, CurrentWeight: 0, Delta: 0, Currency: "",
			MarketPrice: 0, PMC: 0,
		}, false
	}

	// Prefer PMC embedded in the holding (computed from transaction history);
	// fall back to the PMCReader interface (e.g. tax-lot records).
	pmc := holding.PMC

	if pmc <= 0 {
		var err error

		pmc, err = e.pmc.PMC(ctx, holding.Symbol)
		if err != nil || pmc <= 0 {
			return signal.Message{
				Type: "", CreatedAt: time.Time{}, Instrument: "", Summary: "", OrderID: "",
				Conviction: 0, TargetWeight: 0, CurrentWeight: 0, Delta: 0, Currency: "",
				MarketPrice: 0, PMC: 0,
			}, false
		}
	}

	// Floor triggered: current price ≤ PMC → emit alert.
	if holding.MarketPrice <= pmc {
		return signal.NewCorePMCFloorAlert(now, holding.Symbol, holding.MarketPrice, pmc), true
	}

	return signal.Message{
		Type: "", CreatedAt: time.Time{}, Instrument: "", Summary: "", OrderID: "",
		Conviction: 0, TargetWeight: 0, CurrentWeight: 0, Delta: 0, Currency: "",
		MarketPrice: 0, PMC: 0,
	}, false
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}

	return v
}

// NullPMCReader returns an error for every symbol so the Core floor check is
// skipped when no accounting data is wired up.
type NullPMCReader struct{}

// PMC always returns ErrNoPMCReader since no PMC reader is configured.
func (NullPMCReader) PMC(_ context.Context, _ string) (float64, error) {
	return 0, ErrNoPMCReader
}
