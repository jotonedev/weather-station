package weatherdata

import (
	"fmt"
	"math"
	"time"

	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

var (
	cardinalDirections = []string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}
	pm25Thresholds     = [5]int32{5, 15, 50, 90, 140}
	pm10Thresholds     = [5]int32{15, 45, 120, 195, 270}
	aqLabels           = [7][2]string{
		{"No Data", "unknown"},
		{"Good", "good"},
		{"Fair", "fair"},
		{"Moderate", "moderate"},
		{"Poor", "poor"},
		{"Very Poor", "very-poor"},
		{"Extremely Poor", "extremely-poor"},
	}
)

// Health flag bits are defined by the control-node firmware in
// mcu/lib/Weather/src/Weather.h as the kHealthFlag* constants.
const (
	// HealthFlagAhtOk marks the AHT20 temperature and humidity sensor healthy.
	HealthFlagAhtOk int32 = 1 << 0
	// HealthFlagBmpOk marks the BMP180 pressure sensor healthy.
	HealthFlagBmpOk int32 = 1 << 1
	// HealthFlagRainCalibrated marks the rain meter calibrated.
	HealthFlagRainCalibrated int32 = 1 << 2
	// HealthFlagRainJammed marks the rain meter reed switch jammed.
	HealthFlagRainJammed int32 = 1 << 3
	// HealthFlagPmsTimeout marks a PMS7003 frame timeout.
	HealthFlagPmsTimeout int32 = 1 << 4
	// HealthFlagPmsError marks a PMS7003 serial error.
	HealthFlagPmsError int32 = 1 << 5
)

// decodeHealthFlags returns an active fault label per set fault bit in the
// health_flags bitmask. The OK bits read as faults when they are clear.
func decodeHealthFlags(flags *int32) []string {
	if flags == nil {
		return nil
	}
	value := *flags
	faults := make([]string, 0, 6)
	if value&HealthFlagAhtOk == 0 {
		faults = append(faults, "AHT20 sensor fault")
	}
	if value&HealthFlagBmpOk == 0 {
		faults = append(faults, "BMP180 sensor fault")
	}
	if value&HealthFlagRainCalibrated == 0 {
		faults = append(faults, "Rain meter uncalibrated")
	}
	if value&HealthFlagRainJammed != 0 {
		faults = append(faults, "Rain meter jammed")
	}
	if value&HealthFlagPmsTimeout != 0 {
		faults = append(faults, "PMS7003 timeout")
	}
	if value&HealthFlagPmsError != 0 {
		faults = append(faults, "PMS7003 error")
	}
	return faults
}

const (
	// stationOnlineMaxAge is the newest reading age that keeps a station online.
	stationOnlineMaxAge = 5 * time.Minute
	// stationOfflineMaxAge is the reading age after which a station is offline.
	stationOfflineMaxAge = 15 * time.Minute
)

// classifyStationStatus derives the station status badge from the latest
// reading age and active sensor faults.
func classifyStationStatus(readingTime, now time.Time, faults []string) (string, string) {
	if readingTime.IsZero() || now.Sub(readingTime) > stationOfflineMaxAge {
		return "Offline", "offline"
	}
	if len(faults) > 0 || now.Sub(readingTime) > stationOnlineMaxAge {
		return "Degraded", "degraded"
	}
	return "Online", "online"
}

const (
	// pmWithinWindow is how old a PM sample can be and still be displayed.
	pmWithinWindow = 30 * time.Minute
	// latestReadingsLimit covers the PM window at the control-node one-minute
	// report rate with headroom for PMS7003 pauses.
	latestReadingsLimit = 35
)

// pbLatestPM returns the newest reading with particle values from inside the
// PM window, newest first, so air quality stays visible when the PMS7003
// pauses between samples.
func pbLatestPM(now time.Time, readings []*protodatabasev1.Reading) *ReadingView {
	for _, reading := range readings {
		if reading == nil {
			continue
		}
		if reading.Pm1 == nil && reading.Pm25 == nil && reading.Pm10 == nil {
			continue
		}
		if reading.Timestamp == nil || reading.Timestamp.AsTime().IsZero() {
			continue
		}
		if now.Sub(reading.Timestamp.AsTime()) > pmWithinWindow {
			continue
		}
		view := pbReadingToView(reading)
		return &view
	}
	return nil
}

func formatFloat(value *float32, format string, unit string) string {
	if value == nil {
		return "—"
	}
	formatted := fmt.Sprintf(format, *value)
	if unit != "" {
		return formatted + " " + unit
	}
	return formatted
}

func formatInt(value *int32, unit string) string {
	if value == nil {
		return "—"
	}
	formatted := fmt.Sprintf("%d", *value)
	if unit != "" {
		return formatted + " " + unit
	}
	return formatted
}

func formatWindSpeedKmH(speedMps *float32) string {
	if speedMps == nil {
		return "—"
	}
	return fmt.Sprintf("%.1f km/h", *speedMps*3.6)
}

// apparentTemperatureC formats the apparent temperature using the Australian
// formula from temperature, relative humidity, and wind speed in m/s.
func apparentTemperatureC(tempC, humidityPct, windMps *float32) string {
	if tempC == nil || humidityPct == nil || windMps == nil {
		return "—"
	}
	t := float64(*tempC)
	e := float64(*humidityPct) / 100.0 * 6.105 * math.Exp(17.27*t/(237.7+t))
	apparent := t + 0.33*e - 0.70*float64(*windMps) - 4.00
	return fmt.Sprintf("%.1f °C", apparent)
}

// dewPointC formats the dew point from temperature and relative humidity.
// Non-positive humidity makes the logarithm undefined, so the dew point is
// omitted in that case.
func dewPointC(tempC, humidityPct *float32) string {
	if tempC == nil || humidityPct == nil || *humidityPct <= 0 {
		return "—"
	}
	t := float64(*tempC)
	b := 243.12
	gamma := math.Log(float64(*humidityPct)/100.0) + 17.62*t/(b+t)
	dewPoint := b * gamma / (17.62 - gamma)
	if math.IsNaN(dewPoint) || math.IsInf(dewPoint, 0) {
		return "—"
	}
	return fmt.Sprintf("%.1f °C", dewPoint)
}

func formatRange(low, high *float32, format string, unit string) string {
	if low == nil || high == nil {
		return ""
	}
	formatted := fmt.Sprintf(format+"–"+format, *low, *high)
	if unit != "" {
		return formatted + " " + unit
	}
	return formatted
}

// degreesToCardinal converts a compass angle in degrees to an 8-point cardinal label and normalized rotation.
func degreesToCardinal(angle *float32) (string, int, bool) {
	if angle == nil {
		return "—", 0, false
	}
	normalized := math.Mod(float64(*angle), 360.0)
	if normalized < 0 {
		normalized += 360.0
	}
	index := int(math.Round(normalized/45.0)) % 8
	// Rounding 359.7 yields 360, which has no wi-wind towards-360-deg class.
	return cardinalDirections[index], int(math.Round(normalized)) % 360, true
}

// classifyWeatherCondition determines a Weather Icons class name and human-readable label from rainfall.
func classifyWeatherCondition(rainfallMm *float32) (string, string) {
	if rainfallMm != nil && *rainfallMm >= 0.2 {
		if *rainfallMm >= 4.0 {
			return "wi-rain", "Heavy Rain"
		}
		return "wi-showers", "Light Rain"
	}
	return "wi-day-cloudy", "Clear Sky"
}

const (
	hourlyLightRainMm         = 0.2
	hourlyHeavyRainMm         = 4.0
	dailyLightRainMm          = 1.0
	dailyHeavyRainMm          = 10.0
	forecastRainProbThreshold = 0.4
)

// classifyForecastConditionWithThresholds determines a Weather Icons class name and label using explicit rainfall bounds.
func classifyForecastConditionWithThresholds(rainfallMm, rainProb *float32, lightRainMm, heavyRainMm float32) (string, string) {
	isRainy := (rainProb != nil && *rainProb >= forecastRainProbThreshold) || (rainfallMm != nil && *rainfallMm >= lightRainMm)
	if !isRainy {
		return "wi-day-cloudy", "Clear Sky"
	}
	if rainfallMm != nil && *rainfallMm >= heavyRainMm {
		return "wi-rain", "Heavy Rain"
	}
	return "wi-showers", "Light Rain"
}

func classifyHourlyForecastCondition(rainfallMm, rainProb *float32) (string, string) {
	return classifyForecastConditionWithThresholds(rainfallMm, rainProb, hourlyLightRainMm, hourlyHeavyRainMm)
}

func classifyDailyForecastCondition(rainfallMm, rainProb *float32) (string, string) {
	return classifyForecastConditionWithThresholds(rainfallMm, rainProb, dailyLightRainMm, dailyHeavyRainMm)
}

func scorePollutant(val *int32, thresholds [5]int32) int {
	if val == nil {
		return 0
	}
	for idx, bound := range thresholds {
		if *val <= bound {
			return idx + 1
		}
	}
	return 6
}

// classifyAirQuality returns an air quality label and level class from PM2.5 and PM10 readings
// using the European Air Quality Index (EAQI) worst-of logic.
func classifyAirQuality(pm25, pm10 *int32) (string, string) {
	worst := max(scorePollutant(pm25, pm25Thresholds), scorePollutant(pm10, pm10Thresholds))
	return aqLabels[worst][0], aqLabels[worst][1]
}

// formatProbability formats a [0, 1] probability as a percentage string and integer.
func formatProbability(prob *float32) (string, int) {
	if prob == nil {
		return "—", 0
	}
	pct := max(0, min(100, int(math.Round(float64(*prob)*100.0))))
	return fmt.Sprintf("%d%%", pct), pct
}

func formatHourlyHorizonLabel(issueTime time.Time, horizonHours int32) (string, string, string) {
	subLabel := fmt.Sprintf("+%dh", horizonHours)
	if issueTime.IsZero() {
		return subLabel, "Forecast", ""
	}
	targetTime := issueTime.UTC().Add(time.Duration(horizonHours) * time.Hour)
	return targetTime.Format("15:04 UTC"), subLabel, targetTime.Format(time.RFC3339)
}

func formatDailyHorizonLabel(issueTime time.Time, horizonDays int32) (string, string, string) {
	subLabel := fmt.Sprintf("+%dd", horizonDays)
	if horizonDays == 0 {
		subLabel = "Today"
	}
	if issueTime.IsZero() {
		return subLabel, "Forecast", ""
	}
	targetTime := issueTime.UTC().Add(time.Duration(horizonDays) * 24 * time.Hour)
	return targetTime.Format("Mon 02 Jan"), subLabel, targetTime.Format(time.RFC3339)
}

// pbReadingToView converts a protobuf Reading into a template-friendly ReadingView.
func pbReadingToView(reading *protodatabasev1.Reading) ReadingView {
	if reading == nil {
		return ReadingView{}
	}

	formattedTime := "—"
	var timestampISO string
	if reading.Timestamp != nil && !reading.Timestamp.AsTime().IsZero() {
		utcTime := reading.Timestamp.AsTime().UTC()
		formattedTime = utcTime.Format("2006-01-02 15:04:05 UTC")
		timestampISO = utcTime.Format(time.RFC3339)
	}

	rainIndicator := reading.RainRate
	if rainIndicator == nil {
		rainIndicator = reading.Rain1H
	}
	condIcon, condLabel := classifyWeatherCondition(rainIndicator)
	windCardinal, windRot, hasWind := degreesToCardinal(reading.WindAngle)
	aqLabel, aqLevel := classifyAirQuality(reading.Pm25, reading.Pm10)
	var humidityPct float64
	if reading.Humidity != nil {
		humidityPct = math.Max(0, math.Min(100, float64(*reading.Humidity)))
	}

	return ReadingView{
		TimestampISO:   timestampISO,
		FormattedTime:  formattedTime,
		ConditionIcon:  condIcon,
		ConditionLabel: condLabel,

		Temperature: formatFloat(reading.Temperature, "%.1f", "°C"),
		Humidity:    formatFloat(reading.Humidity, "%.1f", "%"),
		Pressure:    formatFloat(reading.Pressure, "%.1f", "hPa"),

		FeelsLike:   apparentTemperatureC(reading.Temperature, reading.Humidity, reading.WindSpeed),
		DewPoint:    dewPointC(reading.Temperature, reading.Humidity),
		HumidityPct: humidityPct,

		WindSpeed:       formatWindSpeedKmH(reading.WindSpeed),
		WindCardinal:    windCardinal,
		WindRotationDeg: windRot,
		HasWindAngle:    hasWind,

		PM1_0:           formatInt(reading.Pm1, "µg/m³"),
		PM2_5:           formatInt(reading.Pm25, "µg/m³"),
		PM10_0:          formatInt(reading.Pm10, "µg/m³"),
		AirQualityLabel: aqLabel,
		AirQualityLevel: aqLevel,

		Rain1h:   formatFloat(reading.Rain1H, "%.1f", "mm"),
		Rain24h:  formatFloat(reading.Rain24H, "%.1f", "mm"),
		RainRate: formatFloat(reading.RainRate, "%.1f", "mm/h"),
	}
}

// pbHourlyToView converts a protobuf HourlyPrediction into a template-friendly ForecastItemView.
func pbHourlyToView(pred *protodatabasev1.HourlyPrediction) ForecastItemView {
	if pred == nil {
		return ForecastItemView{}
	}

	var issueTime time.Time
	if pred.IssueTime != nil {
		issueTime = pred.IssueTime.AsTime()
	}

	horizonLabel, subLabel, targetTimeISO := formatHourlyHorizonLabel(issueTime, pred.HorizonHours)
	condIcon, condLabel := classifyHourlyForecastCondition(pred.RainfallMm, pred.RainProbability)
	probText, probPct := formatProbability(pred.RainProbability)

	return ForecastItemView{
		HorizonLabel:       horizonLabel,
		TimeSubLabel:       subLabel,
		TargetTimeISO:      targetTimeISO,
		ConditionIcon:      condIcon,
		ConditionLabel:     condLabel,
		Temperature:        formatFloat(pred.TemperatureC, "%.1f", "°C"),
		TemperatureRange:   formatRange(pred.TemperatureCP10, pred.TemperatureCP90, "%.1f", "°C"),
		Rainfall:           formatFloat(pred.RainfallMm, "%.1f", "mm"),
		RainProbability:    probText,
		RainProbabilityPct: probPct,
	}
}

// pbDailyToView converts a protobuf DailyPrediction into a template-friendly ForecastItemView.
func pbDailyToView(pred *protodatabasev1.DailyPrediction) ForecastItemView {
	if pred == nil {
		return ForecastItemView{}
	}

	var issueTime time.Time
	if pred.IssueTime != nil {
		issueTime = pred.IssueTime.AsTime()
	}

	horizonLabel, subLabel, targetTimeISO := formatDailyHorizonLabel(issueTime, pred.HorizonDays)
	condIcon, condLabel := classifyDailyForecastCondition(pred.RainfallMm, pred.RainProbability)
	probText, probPct := formatProbability(pred.RainProbability)

	var minTemp, maxTemp string
	if pred.MinTemperatureC != nil {
		minTemp = formatFloat(pred.MinTemperatureC, "%.1f", "°C")
	}
	if pred.MaxTemperatureC != nil {
		maxTemp = formatFloat(pred.MaxTemperatureC, "%.1f", "°C")
	}

	return ForecastItemView{
		HorizonLabel:       horizonLabel,
		TimeSubLabel:       subLabel,
		TargetTimeISO:      targetTimeISO,
		ConditionIcon:      condIcon,
		ConditionLabel:     condLabel,
		MinTemperature:     minTemp,
		MaxTemperature:     maxTemp,
		Rainfall:           formatFloat(pred.RainfallMm, "%.1f", "mm"),
		RainProbability:    probText,
		RainProbabilityPct: probPct,
	}
}
