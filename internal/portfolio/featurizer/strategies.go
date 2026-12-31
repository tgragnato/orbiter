package featurizer

import (
	"time"

	"tgragnato.it/orbiter/internal/ml"
	"tgragnato.it/orbiter/pkg/strategy"
	stratha "tgragnato.it/orbiter/pkg/strategy/HeikinAshi"
	stratbodyratio "tgragnato.it/orbiter/pkg/strategy/bodyratio"
	stratdoji "tgragnato.it/orbiter/pkg/strategy/doji"
	stratengulf "tgragnato.it/orbiter/pkg/strategy/engulfing"
	stratengulfpattern "tgragnato.it/orbiter/pkg/strategy/engulfingpattern"
	strathammer "tgragnato.it/orbiter/pkg/strategy/hammer"
	stratharami "tgragnato.it/orbiter/pkg/strategy/harami"
	stratharamipattern "tgragnato.it/orbiter/pkg/strategy/haramipattern"
	strathadirection "tgragnato.it/orbiter/pkg/strategy/heikinashidirection"
	stratlowcandle "tgragnato.it/orbiter/pkg/strategy/lowcandle"
	stratrsi "tgragnato.it/orbiter/pkg/strategy/rsi"
	stratrsiadx "tgragnato.it/orbiter/pkg/strategy/rsiadx"
	stratrsiadxproduct "tgragnato.it/orbiter/pkg/strategy/rsiadxproduct"
	stratrsilevel "tgragnato.it/orbiter/pkg/strategy/rsilevel"
	stratscalper "tgragnato.it/orbiter/pkg/strategy/scalper"
	stratsma10 "tgragnato.it/orbiter/pkg/strategy/sma10"
	stratsma10distance "tgragnato.it/orbiter/pkg/strategy/sma10distance"
	stratstochrsi "tgragnato.it/orbiter/pkg/strategy/stochrsi"
	stratstochrsik "tgragnato.it/orbiter/pkg/strategy/stochrsik"
)

type scoredStrategy struct {
	feature  int
	divisor  float64
	strategy strategy.Strategy
}

func newScoredStrategies(symbol string) []scoredStrategy {
	dur := eodHours * time.Hour

	return []scoredStrategy{
		{ml.FeatScoreDoji, 1, stratdoji.New(symbol)},
		{ml.FeatScoreEngulf, 1, stratengulf.New(symbol, dur)},
		{ml.FeatScoreHarami, 1, stratharami.New(symbol, dur)},
		{ml.FeatScoreHA, 1, stratha.New(symbol)},
		{ml.FeatScoreLowCand, 1, stratlowcandle.New(symbol, dur)},
		{ml.FeatScoreRSI, 1, stratrsi.New(symbol, dur)},
		{ml.FeatScoreRSIADX, 1, stratrsiadx.New(symbol, dur)},
		{ml.FeatScoreScalper, 1, stratscalper.New(symbol)},
		{ml.FeatScoreSMA10, 1, stratsma10.New(symbol, dur)},
		{ml.FeatScoreStochRSI, 1, stratstochrsi.New(symbol)},
		{ml.FeatLowCandle, indicatorScale, strathammer.New(dur)},
		{ml.FeatRSI, 1, stratrsilevel.New(dur)},
		{ml.FeatStochRSI, 1, stratstochrsik.New(dur)},
		{ml.FeatRSIADX, 1, stratrsiadxproduct.New(dur)},
		{ml.FeatSMA10, 1, stratsma10distance.New(dur)},
		{ml.FeatEngulfing, indicatorScale, stratengulfpattern.New(dur)},
		{ml.FeatHarami, indicatorScale, stratharamipattern.New(dur)},
		{ml.FeatHA, 1, strathadirection.New(dur)},
		{ml.FeatScalper, 1, stratbodyratio.New(dur)},
	}
}
