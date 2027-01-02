package ml

import "time"

const (
	calendarDay = 24 * time.Hour

	oneWeekSessions    = 5
	oneMonthSessions   = 21
	threeMonthSessions = 63
	sixMonthSessions   = 126
	oneYearSessions    = 252
	threeYearSessions  = 756
	fiveYearSessions   = 1260
	tenYearSessions    = 2520
	twentyYearSessions = 5040
	thirtyYearSessions = 7560
)

// Horizon specifies a forecast and input window in trading sessions.
type Horizon struct {
	Name string
	Bars int
}

// Horizons returns the supported forecast horizons.
func Horizons() []Horizon {
	return []Horizon{
		{Name: "1w", Bars: oneWeekSessions},
		{Name: "1m", Bars: oneMonthSessions},
		{Name: "3m", Bars: threeMonthSessions},
		{Name: "6m", Bars: sixMonthSessions},
		{Name: "1y", Bars: oneYearSessions},
		{Name: "3y", Bars: threeYearSessions},
		{Name: "5y", Bars: fiveYearSessions},
		{Name: "10y", Bars: tenYearSessions},
		{Name: "20y", Bars: twentyYearSessions},
		{Name: "30y", Bars: thirtyYearSessions},
	}
}

// TimedSample records when features and their forward label became available.
type TimedSample struct {
	Sample   Sample
	Symbol   string
	AsOf     time.Time
	LabelEnd time.Time
}

// Forecast is one current prediction and the market-data time used to produce it.
type Forecast struct {
	Conviction   float64
	LogReturn    float64
	MarketDataAt time.Time
}

// HorizonForecast contains only predictions available for one trained horizon.
type HorizonForecast struct {
	Horizon     Horizon
	Scores      map[string]Forecast
	Unavailable map[string]string
	Symbols     []string
}
