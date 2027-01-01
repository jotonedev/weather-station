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

const (
	// stationOnlineMaxAge is the newest reading age that keeps a station online.
	stationOnlineMaxAge = 5 * time.Minute
	// stationOfflineMaxAge is the reading age after which a station is offline.
	stationOfflineMaxAge = 15 * time.Minute
)

// classifyStationStatus derives the station status badge from the latest
// reading age and stored reading status.
func classifyStationStatus(readingTime, now time.Time, status protodatabasev1.ReadingStatus) (string, string) {
	if readingTime.IsZero() || now.Sub(readingTime) > stationOfflineMaxAge || status == protodatabasev1.ReadingStatus_READING_STATUS_OFFLINE {
		return "Offline", "offline"
	}
	if status == protodatabasev1.ReadingStatus_READING_STATUS_DEGRADED || now.Sub(readingTime) > stationOnlineMaxAge {
		return "Degraded", "degraded"
	}
	return "Online", "online"
}

const (
	// unavailableValue is displayed when a sensor has no recent valid reading.
	unavailableValue = "No data"
	// defaultReadingMaxAge is how old a per-field sensor value can be and still
	// be displayed when newer readings omit that field.
	defaultReadingMaxAge = 1 * time.Hour
	// latestReadingsLimit covers the default 1h window at the 3-minute
	// control-node report rate with headroom for retries.
	latestReadingsLimit = 35
	// maxLatestReadingsLimit caps the number of readings fetched for large
	// READING_MAX_AGE values.
	maxLatestReadingsLimit = 200
)

// readingsLimitForMaxAge computes how many recent readings to request so the
// configured max-age window is covered at the 3-minute sampling cadence.
func readingsLimitForMaxAge(maxAge time.Duration) uint32 {
	if maxAge <= 0 {
		return latestReadingsLimit
	}
	needed := int64(maxAge/(2*time.Minute)) + 5
	if needed < latestReadingsLimit {
		return latestReadingsLimit
	}
	if needed > maxLatestReadingsLimit {
		return maxLatestReadingsLimit
	}
	return uint32(needed)
}

// mergeLatestReadings returns a synthetic reading whose metadata (node ID,
// timestamp, status) comes from readings[0] and whose individual sensor fields
// are filled from the newest non-nil reading within maxAge of now.
func mergeLatestReadings(now time.Time, readings []*protodatabasev1.Reading, maxAge time.Duration) *protodatabasev1.Reading {
	if len(readings) == 0 || readings[0] == nil {
		return nil
	}
	if maxAge <= 0 {
		maxAge = defaultReadingMaxAge
	}

	merged := &protodatabasev1.Reading{
		NodeId:    readings[0].NodeId,
		Timestamp: readings[0].Timestamp,
		Status:    readings[0].Status,
	}

	for idx, reading := range readings {
		if reading == nil {
			continue
		}
		ts := readingTime(reading)
		if !ts.IsZero() {
			if now.Sub(ts) > maxAge {
				continue
			}
		} else if idx > 0 {
			continue
		}

		if merged.Temperature == nil && reading.Temperature != nil {
			merged.Temperature = reading.Temperature
		}
		if merged.Humidity == nil && reading.Humidity != nil {
			merged.Humidity = reading.Humidity
		}
		if merged.Pressure == nil && reading.Pressure != nil {
			merged.Pressure = reading.Pressure
		}
		if merged.WindSpeed == nil && reading.WindSpeed != nil {
			merged.WindSpeed = reading.WindSpeed
		}
		if merged.WindAngle == nil && reading.WindAngle != nil {
			merged.WindAngle = reading.WindAngle
		}
		if merged.Rain1H == nil && reading.Rain1H != nil {
			merged.Rain1H = reading.Rain1H
		}
		if merged.Rain24H == nil && reading.Rain24H != nil {
			merged.Rain24H = reading.Rain24H
		}
		if merged.RainRate == nil && reading.RainRate != nil {
			merged.RainRate = reading.RainRate
		}
		if merged.Pm1 == nil && reading.Pm1 != nil {
			merged.Pm1 = reading.Pm1
		}
		if merged.Pm25 == nil && reading.Pm25 != nil {
			merged.Pm25 = reading.Pm25
		}
		if merged.Pm10 == nil && reading.Pm10 != nil {
			merged.Pm10 = reading.Pm10
		}
	}

	return merged
}

// pbLatestPM returns the newest reading with particle values from inside the
// configured maxAge window, newest first, so air quality stays visible when
// the PMS7003 pauses between samples.
func pbLatestPM(now time.Time, readings []*protodatabasev1.Reading, maxAge time.Duration) *ReadingView {
	if maxAge <= 0 {
		maxAge = defaultReadingMaxAge
	}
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
		if now.Sub(reading.Timestamp.AsTime()) > maxAge {
			continue
		}
		view := pbReadingToView(reading)
		return &view
	}
	return nil
}

func formatFloat(value *float32, format string, unit string) string {
	if value == nil {
		return unavailableValue
	}
	formatted := fmt.Sprintf(format, *value)
	if unit != "" {
		return formatted + " " + unit
	}
	return formatted
}

func formatInt(value *int32, unit string) string {
	if value == nil {
		return unavailableValue
	}
	formatted := fmt.Sprintf("%d", *value)
	if unit != "" {
		return formatted + " " + unit
	}
	return formatted
}

func formatWindSpeedKmH(speedMps *float32) string {
	if speedMps == nil {
		return unavailableValue
	}
	return fmt.Sprintf("%.1f km/h", *speedMps*3.6)
}

// apparentTemperatureC formats the apparent temperature using the Australian
// formula from temperature, relative humidity, and wind speed in m/s.
func apparentTemperatureC(tempC, humidityPct, windMps *float32) string {
	if tempC == nil || humidityPct == nil || windMps == nil {
		return unavailableValue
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
		return unavailableValue
	}
	t := float64(*tempC)
	b := 243.12
	gamma := math.Log(float64(*humidityPct)/100.0) + 17.62*t/(b+t)
	dewPoint := b * gamma / (17.62 - gamma)
	if math.IsNaN(dewPoint) || math.IsInf(dewPoint, 0) {
		return unavailableValue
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
		return unavailableValue, 0, false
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
		return unavailableValue, 0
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

	formattedTime := unavailableValue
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
	feelsLike := apparentTemperatureC(reading.Temperature, reading.Humidity, reading.WindSpeed)
	dewPoint := dewPointC(reading.Temperature, reading.Humidity)

	return ReadingView{
		TimestampISO:   timestampISO,
		FormattedTime:  formattedTime,
		ConditionIcon:  condIcon,
		ConditionLabel: condLabel,

		Temperature:    formatFloat(reading.Temperature, "%.1f", "°C"),
		Humidity:       formatFloat(reading.Humidity, "%.1f", "%"),
		Pressure:       formatFloat(reading.Pressure, "%.1f", "hPa"),
		HasTemperature: reading.Temperature != nil,
		HasHumidity:    reading.Humidity != nil,
		HasPressure:    reading.Pressure != nil,

		FeelsLike:    feelsLike,
		DewPoint:     dewPoint,
		HasFeelsLike: feelsLike != unavailableValue,
		HasDewPoint:  dewPoint != unavailableValue,
		HumidityPct:  humidityPct,

		WindSpeed:       formatWindSpeedKmH(reading.WindSpeed),
		HasWindSpeed:    reading.WindSpeed != nil,
		WindCardinal:    windCardinal,
		WindRotationDeg: windRot,
		HasWindAngle:    hasWind,

		PM1_0:           formatInt(reading.Pm1, "µg/m³"),
		PM2_5:           formatInt(reading.Pm25, "µg/m³"),
		PM10_0:          formatInt(reading.Pm10, "µg/m³"),
		HasPM1_0:        reading.Pm1 != nil,
		HasPM2_5:        reading.Pm25 != nil,
		HasPM10_0:       reading.Pm10 != nil,
		AirQualityLabel: aqLabel,
		AirQualityLevel: aqLevel,

		Rain1h:      formatFloat(reading.Rain1H, "%.1f", "mm"),
		Rain24h:     formatFloat(reading.Rain24H, "%.1f", "mm"),
		RainRate:    formatFloat(reading.RainRate, "%.1f", "mm/h"),
		HasRain1h:   reading.Rain1H != nil,
		HasRain24h:  reading.Rain24H != nil,
		HasRainRate: reading.RainRate != nil,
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
