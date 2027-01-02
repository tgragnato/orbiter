package taa

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"tgragnato.it/orbiter/internal/ml"
	"tgragnato.it/orbiter/internal/portfolio"
	"tgragnato.it/orbiter/internal/signal"
)

var errUnsupportedHorizonDispatcher = errors.New(
	"taa.evaluateHorizons: dispatcher does not support horizon snapshots",
)

func (e *Engine) evaluateHorizons(ctx context.Context, holdings []portfolio.Holding, cfg Config) error {
	forecasts, err := e.horizons.Forecasts(ctx)
	if err != nil {
		err = fmt.Errorf("taa.evaluateHorizons: forecasts: %w", err)
		e.markEvaluationFailed(err)

		return err
	}

	now := time.Now().UTC()
	core := e.coreMessages(ctx, holdings, now)
	results := e.horizonResults(ctx, holdings, cfg, now, forecasts)

	err = ctx.Err()
	if err != nil {
		e.markEvaluationFailed(err)

		return fmt.Errorf("taa.evaluateHorizons: %w", err)
	}

	publisher, ok := e.dispatcher.(interface {
		PublishHorizonEvaluation(at time.Time, core []signal.Message, results []signal.HorizonResult)
	})
	if !ok {
		e.markEvaluationFailed(errUnsupportedHorizonDispatcher)

		return errUnsupportedHorizonDispatcher
	}

	publisher.PublishHorizonEvaluation(now, core, results)

	return nil
}

func (e *Engine) coreMessages(
	ctx context.Context, holdings []portfolio.Holding, now time.Time,
) []signal.Message {
	var core []signal.Message

	for _, holding := range holdings {
		if holding.TAAEnabled && holding.Quantity > 0 && holding.AllocationType == portfolio.AllocationCore {
			if msg, ok := e.evaluateCore(ctx, holding, now); ok {
				core = append(core, msg)
			}
		}
	}

	return core
}

func (e *Engine) horizonResults(
	ctx context.Context,
	holdings []portfolio.Holding,
	cfg Config,
	now time.Time,
	forecasts []ml.HorizonForecast,
) []signal.HorizonResult {
	results := make([]signal.HorizonResult, 0, len(forecasts))

	for _, forecast := range forecasts {
		results = append(results, e.horizonResult(ctx, holdings, forecast, cfg, now))
	}

	return results
}

func (e *Engine) horizonResult(
	ctx context.Context,
	holdings []portfolio.Holding,
	forecast ml.HorizonForecast,
	cfg Config,
	now time.Time,
) signal.HorizonResult {
	baseNAVs := e.satelliteNAVs(ctx, holdings, forecast, cfg)
	complete := completeSatelliteData(holdings, forecast, cfg, baseNAVs)

	var messages []signal.Message

	blocked := false

	if complete {
		messages, blocked = horizonSignals(holdings, forecast, cfg, now, baseNAVs)
	}

	bySymbol := make(map[string]signal.Message, len(messages))
	for i := range messages {
		bySymbol[messages[i].Instrument] = messages[i]
	}

	result := signal.HorizonResult{Name: forecast.Horizon.Name, Rows: make([]signal.HorizonRow, 0, len(forecast.Symbols))}
	for _, symbol := range forecast.Symbols {
		result.Rows = append(result.Rows, horizonRow(forecast, symbol, complete, blocked, bySymbol))
	}

	return result
}

func horizonRow(
	forecast ml.HorizonForecast,
	symbol string,
	complete bool,
	blocked bool,
	bySymbol map[string]signal.Message,
) signal.HorizonRow {
	score, available := forecast.Scores[symbol]
	row := signal.HorizonRow{
		Instrument:   symbol,
		Available:    available,
		Conviction:   score.Conviction,
		MarketDataAt: score.MarketDataAt,
		Status:       "",
		HasSignal:    false,
		Signal: signal.Message{
			Type: "", CreatedAt: time.Time{}, Instrument: "", Summary: "", OrderID: "",
			Conviction: 0, TargetWeight: 0, CurrentWeight: 0, Delta: 0, Currency: "",
			MarketPrice: 0, PMC: 0,
		},
	}

	switch {
	case !available:
		row.Status = "Unavailable"
		if status := forecast.Unavailable[symbol]; status != "" {
			row.Status = status
		}
	case !complete:
		row.Status = "Incomplete"
	case blocked:
		row.Status = "Blocked"
	default:
		row.Status = "No signal"
		row.Signal, row.HasSignal = bySymbol[symbol]
	}

	return row
}

func (e *Engine) satelliteNAVs(
	ctx context.Context, holdings []portfolio.Holding, forecast ml.HorizonForecast, cfg Config,
) map[string]float64 {
	result := make(map[string]float64)

	for _, holding := range holdings {
		if !holding.TAAEnabled || holding.Quantity <= 0 || holding.AllocationType != portfolio.AllocationSatellite {
			continue
		}

		if nav, ok := e.satelliteNAV(ctx, holding, forecast, cfg); ok {
			result[holding.Symbol] = nav
		}
	}

	return result
}

func (e *Engine) satelliteNAV(
	ctx context.Context,
	holding portfolio.Holding,
	forecast ml.HorizonForecast,
	cfg Config,
) (float64, bool) {
	score, ok := forecast.Scores[holding.Symbol]
	if !ok {
		slog.Warn("taa: satellite forecast unavailable", "horizon", forecast.Horizon.Name, "symbol", holding.Symbol)

		return 0, false
	}

	if holding.MarketPrice <= 0 || math.IsNaN(holding.MarketPrice) || math.IsInf(holding.MarketPrice, 0) {
		slog.Warn("taa: satellite market price unavailable", "horizon", forecast.Horizon.Name, "symbol", holding.Symbol)

		return 0, false
	}

	if cfg.Currency == "" || holding.Currency == "" {
		slog.Warn("taa: satellite currency unavailable", "horizon", forecast.Horizon.Name, "symbol", holding.Symbol)

		return 0, false
	}

	if e.fxService == nil {
		if !strings.EqualFold(cfg.Currency, holding.Currency) {
			slog.Warn("taa: satellite FX service unavailable", "horizon", forecast.Horizon.Name, "symbol", holding.Symbol)

			return 0, false
		}

		return holding.NAV(), true
	}

	rate, err := e.fxService.HistoricalRate(
		ctx, holding.Currency, cfg.Currency, score.MarketDataAt, 7*24*time.Hour,
	)
	if err != nil {
		slog.Warn(
			"taa: satellite FX conversion unavailable",
			"horizon", forecast.Horizon.Name,
			"symbol", holding.Symbol,
			"error", err,
		)

		return 0, false
	}

	return holding.NAVInBase(rate), true
}

func completeSatelliteData(
	holdings []portfolio.Holding, forecast ml.HorizonForecast, cfg Config, baseNAVs map[string]float64,
) bool {
	for _, holding := range holdings {
		if !holding.TAAEnabled || holding.Quantity <= 0 || holding.AllocationType != portfolio.AllocationSatellite {
			continue
		}

		if _, ok := forecast.Scores[holding.Symbol]; !ok {
			return false
		}

		if _, ok := baseNAVs[holding.Symbol]; !ok || cfg.Currency == "" {
			return false
		}
	}

	return true
}

type horizonCandidate struct {
	symbol   string
	holding  *portfolio.Holding
	forecast ml.Forecast
	raw      float64
}

const deltaEpsilon = 1e-8

func heldSatelliteCandidates(
	holdings []portfolio.Holding,
	forecast ml.HorizonForecast,
	baseNAVs map[string]float64,
) ([]horizonCandidate, map[string]bool, float64) {
	candidates := make([]horizonCandidate, 0, len(holdings))
	suppressed := make(map[string]bool)
	totalNAV := 0.0

	for i := range holdings {
		holding := &holdings[i]
		if !holding.TAAEnabled || holding.AllocationType != portfolio.AllocationSatellite || holding.Quantity > 0 {
			suppressed[holding.Symbol] = true
		}

		if !holding.TAAEnabled || holding.Quantity <= 0 || holding.AllocationType != portfolio.AllocationSatellite {
			continue
		}

		value := forecast.Scores[holding.Symbol]
		candidates = append(candidates, horizonCandidate{
			symbol:   holding.Symbol,
			holding:  holding,
			forecast: value,
			raw:      math.Max(0, 1+value.Conviction),
		})
		totalNAV += baseNAVs[holding.Symbol]
	}

	return candidates, suppressed, totalNAV
}

func watchCandidates(
	forecast ml.HorizonForecast,
	cfg Config,
	suppressed map[string]bool,
) []horizonCandidate {
	candidates := make([]horizonCandidate, 0, len(forecast.Symbols))
	for _, symbol := range forecast.Symbols {
		if suppressed[symbol] {
			continue
		}

		value, ok := forecast.Scores[symbol]
		if !ok || value.Conviction <= 0 {
			continue
		}

		friction := cfg.BrokerFeePercent*(1+cfg.TaxRate) + cfg.Buffer
		if !horizonClearsFriction(value, friction) {
			continue
		}

		candidates = append(candidates, horizonCandidate{
			symbol:   symbol,
			holding:  nil,
			forecast: value,
			raw:      1 + value.Conviction,
		})
	}

	return candidates
}

func horizonSignals(
	holdings []portfolio.Holding, forecast ml.HorizonForecast, cfg Config, now time.Time, baseNAVs map[string]float64,
) ([]signal.Message, bool) {
	candidates, suppressed, totalNAV := heldSatelliteCandidates(holdings, forecast, baseNAVs)

	if totalNAV <= 0 || math.IsNaN(totalNAV) || math.IsInf(totalNAV, 0) {
		return nil, false
	}

	candidates = append(candidates, watchCandidates(forecast, cfg, suppressed)...)

	totalRaw := 0.0
	for _, candidate := range candidates {
		totalRaw += candidate.raw
	}

	var messages []signal.Message

	for _, candidate := range candidates {
		message, include, blocked := horizonCandidateMessage(
			candidate, totalRaw, totalNAV, baseNAVs, cfg, now,
		)
		if blocked {
			return nil, true
		}

		if include {
			messages = append(messages, message)
		}
	}

	return messages, false
}

func horizonCandidateMessage(
	candidate horizonCandidate,
	totalRaw float64,
	totalNAV float64,
	baseNAVs map[string]float64,
	cfg Config,
	now time.Time,
) (signal.Message, bool, bool) {
	target := 0.0
	if totalRaw > 0 {
		target = candidate.raw / totalRaw
	}

	current, fee := horizonCandidatePosition(candidate, baseNAVs, totalNAV, cfg)
	friction := fee*(1+cfg.TaxRate) + cfg.Buffer
	delta := (target - current) * totalNAV

	if math.Abs(delta) < deltaEpsilon {
		return emptyHorizonMessage(), false, false
	}

	if !horizonClearsFriction(candidate.forecast, friction) {
		return emptyHorizonMessage(), false, true
	}

	switch {
	case candidate.holding == nil:
		return signal.NewBuyMessage(
			now, candidate.symbol, candidate.forecast.Conviction, target, delta, cfg.Currency,
		), true, false
	case target == 0:
		return signal.NewSellMessage(
			now, candidate.symbol, candidate.forecast.Conviction, current, delta, cfg.Currency,
		), true, false
	default:
		direction := "increase"
		if delta < 0 {
			direction = "decrease"
		}

		return signal.NewRebalanceMessage(
			now,
			candidate.symbol,
			candidate.forecast.Conviction,
			direction,
			current,
			target,
			delta,
			cfg.Currency,
		), true, false
	}
}

func horizonCandidatePosition(
	candidate horizonCandidate,
	baseNAVs map[string]float64,
	totalNAV float64,
	cfg Config,
) (float64, float64) {
	if candidate.holding == nil {
		return 0, cfg.BrokerFeePercent
	}

	positionNAV := baseNAVs[candidate.symbol]
	current := positionNAV / totalNAV
	fee := cfg.BrokerFeePercent

	if cfg.MaxBrokerFee > 0 {
		fee = math.Min(fee, cfg.MaxBrokerFee/positionNAV)
	}

	return current, fee
}

func emptyHorizonMessage() signal.Message {
	return signal.Message{
		Type: "", CreatedAt: time.Time{}, Instrument: "", Summary: "", OrderID: "",
		Conviction: 0, TargetWeight: 0, CurrentWeight: 0, Delta: 0, Currency: "",
		MarketPrice: 0, PMC: 0,
	}
}

func horizonClearsFriction(forecast ml.Forecast, friction float64) bool {
	grossReturn := math.Expm1(forecast.LogReturn)

	return !math.IsNaN(grossReturn) && !math.IsInf(grossReturn, 0) && math.Abs(grossReturn) > friction
}
