package weatherdata

// ReadingView represents a formatted weather station reading for display.
type ReadingView struct {
	TimestampISO  string
	FormattedTime string

	// Station status
	StatusLabel string
	StatusClass string

	// Derived condition
	ConditionIcon  string
	ConditionLabel string

	// Climate
	Temperature string
	Humidity    string
	Pressure    string

	// Derived comfort values
	FeelsLike   string
	DewPoint    string
	HumidityPct float64

	// Wind
	WindSpeed       string
	WindCardinal    string
	WindRotationDeg int
	HasWindAngle    bool

	// Air Quality
	PM1_0           string
	PM2_5           string
	PM10_0          string
	AirQualityLabel string
	AirQualityLevel string

	// Rain
	Rain1h   string
	Rain24h  string
	RainRate string
}

// ForecastItemView represents a single horizon forecast prediction for display.
type ForecastItemView struct {
	HorizonLabel       string
	TimeSubLabel       string
	TargetTimeISO      string
	ConditionIcon      string
	ConditionLabel     string
	Temperature        string
	TemperatureRange   string
	MinTemperature     string
	MaxTemperature     string
	Rainfall           string
	RainProbability    string
	RainProbabilityPct int
}

// DashboardData represents the weather data context retrieved from the database.
type DashboardData struct {
	Title                string
	SelectedNodeID       string
	AvailableNodes       []string
	UnregisteredStations []string
	NoNodes              bool
	LatestReading        *ReadingView
	LatestPM             *ReadingView
	HourlyForecast       []ForecastItemView
	DailyForecast        []ForecastItemView
	HourlyIssuedAt       string
	HourlyIssuedAtISO    string
	DailyIssuedAt        string
	DailyIssuedAtISO     string
	NodesError           string
	ReadingsError        string
	ForecastError        string
	TrendsError          string
	RetryURL             string

	// Sunrise, sunset, and day or night state from the node coordinates.
	Sunrise        string
	Sunset         string
	SunriseISO     string
	SunsetISO      string
	IsNight        bool
	HasSunTimes    bool
	SunIsDay       bool
	SunArcProgress float64
	SunArcDotX     float64
	SunArcDotY     float64
	// SVG geometry for the sun widget.
	SunArc        string
	SunElapsedArc string

	// Today high and low from the daily forecast or 24-hour climate aggregates.
	TodayHigh string
	TodayLow  string

	// Hero background variant combining condition and time of day.
	HeroBackdrop string

	// 24-hour trends and 3-hour pressure trend from ReadingAggregateService.
	TempSparkPoints     string
	TempSparkMin        string
	TempSparkMax        string
	TempSparkLatest     string
	HasTempSpark        bool
	PressureSparkPoints string
	PressureSparkMin    string
	PressureSparkMax    string
	PressureSparkLatest string
	HasPressureSpark    bool
	PressureTrend       string
	PressureTrendClass  string
	HasPressureTrend    bool
}
