package weatherdata

import (
	"testing"
	"time"

	"weather-station/common/pb"
	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

func TestPbHourlyToView(t *testing.T) {
	issueTime := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	temp := float32(18.4)
	tempP10 := float32(17.1)
	tempP90 := float32(19.9)
	rain := float32(1.2)
	rainProb := float32(0.9)

	testCases := []struct {
		name       string
		prediction *protodatabasev1.HourlyPrediction
		check      func(t *testing.T, view ForecastItemView)
	}{
		{
			name: "converts hourly forecast prediction with light rain, bands, and probability",
			prediction: &protodatabasev1.HourlyPrediction{
				NodeId:          "station-1",
				IssueTime:       pb.Time(issueTime),
				HorizonHours:    3,
				TemperatureC:    &temp,
				TemperatureCP10: &tempP10,
				TemperatureCP90: &tempP90,
				RainfallMm:      &rain,
				RainProbability: &rainProb,
			},
			check: func(t *testing.T, view ForecastItemView) {
				if view.HorizonLabel != "15:00 UTC" {
					t.Fatalf("HorizonLabel = %q, want 15:00 UTC", view.HorizonLabel)
				}
				if view.TargetTimeISO != "2026-10-10T15:00:00Z" {
					t.Fatalf("TargetTimeISO = %q, want 2026-10-10T15:00:00Z", view.TargetTimeISO)
				}
				if view.TimeSubLabel != "+3h" {
					t.Fatalf("TimeSubLabel = %q, want +3h", view.TimeSubLabel)
				}
				if view.ConditionIcon != "wi-showers" {
					t.Fatalf("ConditionIcon = %q, want wi-showers", view.ConditionIcon)
				}
				if view.Temperature != "18.4 °C" {
					t.Fatalf("Temperature = %q, want 18.4 °C", view.Temperature)
				}
				if view.TemperatureRange != "17.1–19.9 °C" {
					t.Fatalf("TemperatureRange = %q, want 17.1–19.9 °C", view.TemperatureRange)
				}
				if view.Rainfall != "1.2 mm" {
					t.Fatalf("Rainfall = %q, want 1.2 mm", view.Rainfall)
				}
				if view.RainProbability != "90%" || view.RainProbabilityPct != 90 {
					t.Fatalf("RainProbability = %q (%d), want 90%% (90)", view.RainProbability, view.RainProbabilityPct)
				}
			},
		},
		{
			name:       "handles nil prediction",
			prediction: nil,
			check: func(t *testing.T, view ForecastItemView) {
				if view.HorizonLabel != "" {
					t.Fatalf("HorizonLabel = %q, want empty", view.HorizonLabel)
				}
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			view := pbHourlyToView(testCase.prediction)
			testCase.check(t, view)
		})
	}
}

func TestPbDailyToView(t *testing.T) {
	issueTime := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	temp := float32(18.4)

	prediction := &protodatabasev1.DailyPrediction{
		NodeId:          "station-1",
		IssueTime:       pb.Time(issueTime),
		HorizonDays:     2,
		MinTemperatureC: &temp,
		MaxTemperatureC: &temp,
	}
	view := pbDailyToView(prediction)

	if view.HorizonLabel != "Mon 12 Oct" {
		t.Fatalf("HorizonLabel = %q, want Mon 12 Oct", view.HorizonLabel)
	}
	if view.TargetTimeISO != "2026-10-12T12:00:00Z" {
		t.Fatalf("TargetTimeISO = %q, want 2026-10-12T12:00:00Z", view.TargetTimeISO)
	}
	if view.TimeSubLabel != "+2d" {
		t.Fatalf("TimeSubLabel = %q, want +2d", view.TimeSubLabel)
	}
	if view.MinTemperature != "18.4 °C" || view.MaxTemperature != "18.4 °C" {
		t.Fatalf("Min/Max = %q / %q, want 18.4 °C / 18.4 °C", view.MinTemperature, view.MaxTemperature)
	}
	if view.ConditionIcon != "wi-day-cloudy" {
		t.Fatalf("ConditionIcon = %q, want wi-day-cloudy", view.ConditionIcon)
	}
	if view.ConditionLabel != "Clear Sky" {
		t.Fatalf("ConditionLabel = %q, want Clear Sky", view.ConditionLabel)
	}

	todayView := pbDailyToView(&protodatabasev1.DailyPrediction{
		NodeId:      "station-1",
		IssueTime:   pb.Time(issueTime),
		HorizonDays: 0,
	})
	if todayView.TimeSubLabel != "Today" {
		t.Fatalf("todayView.TimeSubLabel = %q, want Today", todayView.TimeSubLabel)
	}

	if pbDailyToView(nil).HorizonLabel != "" {
		t.Fatal("nil prediction should produce an empty view")
	}
}

func TestLatestPMIgnoresStaleSamples(t *testing.T) {
	now := time.Now().UTC()
	recentPM := int32(8)
	withinWindowPM := int32(7)
	stalePM := int32(9)
	withinWindowTime := now.Add(-45 * time.Minute)
	staleTime := now.Add(-75 * time.Minute)

	readings := []*protodatabasev1.Reading{
		{NodeId: "station-1", Timestamp: pb.Time(staleTime), Pm25: &stalePM},
		{NodeId: "station-1", Timestamp: pb.Time(withinWindowTime), Pm25: &withinWindowPM},
		{NodeId: "station-1", Timestamp: pb.Time(now.Add(-3 * time.Minute)), Pm25: &recentPM},
		{NodeId: "station-1", Timestamp: pb.Time(now.Add(-2 * time.Minute))},
	}

	view := pbLatestPM(now, readings, defaultReadingMaxAge)
	if view == nil {
		t.Fatal("expected a recent PM sample")
	}
	if view.PM2_5 != "7 µg/m³" {
		t.Fatalf("PM2_5 = %q, want 7 µg/m³", view.PM2_5)
	}

	recentView := pbLatestPM(now, readings[2:], defaultReadingMaxAge)
	if recentView == nil || recentView.PM2_5 != "8 µg/m³" {
		t.Fatalf("recentView = %+v, want PM2_5 8 µg/m³", recentView)
	}

	if pbLatestPM(now, readings[:1], defaultReadingMaxAge) != nil {
		t.Fatal("stale PM sample should be ignored")
	}
	if pbLatestPM(now, nil, defaultReadingMaxAge) != nil {
		t.Fatal("nil readings should produce no PM view")
	}
}

func TestMergeLatestReadingsPerFieldFallback(t *testing.T) {
	now := time.Date(2027, 1, 1, 17, 0, 0, 0, time.UTC)
	f32 := func(v float32) *float32 { return &v }
	i32 := func(v int32) *int32 { return &v }
	degraded := protodatabasev1.ReadingStatus_READING_STATUS_DEGRADED

	readings := []*protodatabasev1.Reading{
		{
			NodeId:    "weather-mast",
			Timestamp: pb.Time(now.Add(-2 * time.Minute)),
			Status:    &degraded,
			WindAngle: f32(183),
			Rain1H:    f32(0),
		},
		{
			NodeId:      "weather-mast",
			Timestamp:   pb.Time(now.Add(-25 * time.Minute)),
			Temperature: f32(5.3),
			Humidity:    f32(98.0),
			Pressure:    f32(991.9),
		},
		{
			NodeId:    "weather-mast",
			Timestamp: pb.Time(now.Add(-50 * time.Minute)),
			WindSpeed: f32(1.5),
			Pm25:      i32(10),
		},
		{
			NodeId:      "weather-mast",
			Timestamp:   pb.Time(now.Add(-90 * time.Minute)),
			Temperature: f32(9.9),
			RainRate:    f32(2.4),
		},
	}

	merged := mergeLatestReadings(now, readings, time.Hour)
	if merged == nil {
		t.Fatal("expected non-nil merged reading")
	}
	if merged.GetStatus() != degraded {
		t.Fatalf("status = %v, want degraded from readings[0]", merged.GetStatus())
	}
	if merged.Temperature == nil || *merged.Temperature != 5.3 {
		t.Fatalf("Temperature = %v, want 5.3 from 25m-old reading", merged.Temperature)
	}
	if merged.WindSpeed == nil || *merged.WindSpeed != 1.5 {
		t.Fatalf("WindSpeed = %v, want 1.5 from 50m-old reading", merged.WindSpeed)
	}
	if merged.WindAngle == nil || *merged.WindAngle != 183 {
		t.Fatalf("WindAngle = %v, want 183 from newest reading", merged.WindAngle)
	}
	if merged.RainRate != nil {
		t.Fatalf("RainRate = %v, want nil because 90m-old reading exceeds 1h maxAge", *merged.RainRate)
	}
	if merged.Pm25 == nil || *merged.Pm25 != 10 {
		t.Fatalf("Pm25 = %v, want 10 from 50m-old reading", merged.Pm25)
	}

	// Shorter maxAge (30m) should exclude the 50m-old WindSpeed and Pm25.
	shortMerged := mergeLatestReadings(now, readings, 30*time.Minute)
	if shortMerged.Temperature == nil || *shortMerged.Temperature != 5.3 {
		t.Fatalf("shortMerged.Temperature = %v, want 5.3", shortMerged.Temperature)
	}
	if shortMerged.WindSpeed != nil {
		t.Fatalf("shortMerged.WindSpeed = %v, want nil outside 30m window", *shortMerged.WindSpeed)
	}
}

func TestClassifyStationStatus(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		ts        time.Time
		status    protodatabasev1.ReadingStatus
		wantLabel string
		wantClass string
	}{
		{"recent okay", now.Add(-1 * time.Minute), protodatabasev1.ReadingStatus_READING_STATUS_OKAY, "Online", "online"},
		{"recent degraded", now.Add(-1 * time.Minute), protodatabasev1.ReadingStatus_READING_STATUS_DEGRADED, "Degraded", "degraded"},
		{"recent offline status", now.Add(-1 * time.Minute), protodatabasev1.ReadingStatus_READING_STATUS_OFFLINE, "Offline", "offline"},
		{"stale reading degraded", now.Add(-6 * time.Minute), protodatabasev1.ReadingStatus_READING_STATUS_OKAY, "Degraded", "degraded"},
		{"very stale reading offline", now.Add(-16 * time.Minute), protodatabasev1.ReadingStatus_READING_STATUS_OKAY, "Offline", "offline"},
		{"missing timestamp is offline", time.Time{}, protodatabasev1.ReadingStatus_READING_STATUS_OKAY, "Offline", "offline"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			label, class := classifyStationStatus(tt.ts, now, tt.status)
			if label != tt.wantLabel || class != tt.wantClass {
				t.Errorf("classifyStationStatus() = (%q, %q), want (%q, %q)", label, class, tt.wantLabel, tt.wantClass)
			}
		})
	}
}

func TestApparentTemperature(t *testing.T) {
	f32 := func(v float32) *float32 { return &v }

	temp := f32(25.0)
	humidity := f32(50.0)
	wind := f32(2.0)
	if got := apparentTemperatureC(temp, humidity, wind); got != "24.8 °C" {
		t.Fatalf("apparentTemperatureC() = %q, want 24.8 °C", got)
	}
	if got := apparentTemperatureC(nil, humidity, wind); got != unavailableValue {
		t.Fatalf("missing temperature should read as %q, got %q", unavailableValue, got)
	}
}

func TestDewPoint(t *testing.T) {
	f32 := func(v float32) *float32 { return &v }

	temp := f32(20.0)
	humidity := f32(60.0)
	if got := dewPointC(temp, humidity); got != "12.0 °C" {
		t.Fatalf("dewPointC() = %q, want 12.0 °C", got)
	}
	if got := dewPointC(nil, humidity); got != unavailableValue {
		t.Fatalf("missing temperature should read as %q, got %q", unavailableValue, got)
	}
	// Non-positive humidity makes the logarithm undefined, so the dew point
	// must stay unavailable instead of rendering NaN.
	if got := dewPointC(temp, f32(0)); got != unavailableValue {
		t.Fatalf("zero humidity should read as %q, got %q", unavailableValue, got)
	}
	if got := dewPointC(temp, f32(-5)); got != unavailableValue {
		t.Fatalf("negative humidity should read as %q, got %q", unavailableValue, got)
	}
}

func TestDegreesToCardinal(t *testing.T) {
	f32 := func(v float32) *float32 { return &v }

	testCases := []struct {
		name       string
		angle      *float32
		wantLabel  string
		wantRotDeg int
		wantHas    bool
	}{
		{"no angle", nil, unavailableValue, 0, false},
		{"north", f32(0), "N", 0, true},
		{"south", f32(180), "S", 180, true},
		{"west after wrap", f32(-90), "W", 270, true},
		{"full circle wraps to zero", f32(360), "N", 0, true},
		// Rounding 359.7 yields 360, which has no wi-wind towards-360-deg class.
		{"near full circle rounds to zero", f32(359.7), "N", 0, true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			label, rotDeg, has := degreesToCardinal(testCase.angle)
			if label != testCase.wantLabel || rotDeg != testCase.wantRotDeg || has != testCase.wantHas {
				t.Fatalf("degreesToCardinal(%v) = (%q, %d, %v), want (%q, %d, %v)",
					testCase.angle, label, rotDeg, has, testCase.wantLabel, testCase.wantRotDeg, testCase.wantHas)
			}
		})
	}
}

func TestNightIcon(t *testing.T) {
	testCases := []struct {
		class string
		want  string
	}{
		{"wi-day-cloudy", "wi-night-alt-cloudy"},
		{"wi-showers", "wi-night-alt-showers"},
		{"wi-rain", "wi-night-alt-rain"},
		{"wi-day-sunny", "wi-day-sunny"},
	}

	for _, tt := range testCases {
		t.Run(tt.class, func(t *testing.T) {
			if got := nightIcon(tt.class); got != tt.want {
				t.Errorf("nightIcon(%q) = %q, want %q", tt.class, got, tt.want)
			}
		})
	}
}

func TestHeroBackdropVariant(t *testing.T) {
	testCases := []struct {
		label   string
		isNight bool
		want    string
	}{
		{"Clear Sky", false, "day-clear"},
		{"Clear Sky", true, "night-clear"},
		{"Light Rain", true, "night-rain"},
		{"Heavy Rain", false, "day-rain"},
		{"Something Else", false, "day-cloudy"},
	}

	for _, tt := range testCases {
		t.Run(tt.label, func(t *testing.T) {
			if got := heroBackdropVariant(tt.label, tt.isNight); got != tt.want {
				t.Errorf("heroBackdropVariant(%q, %v) = %q, want %q", tt.label, tt.isNight, got, tt.want)
			}
		})
	}
}

func TestClassifyWeatherCondition(t *testing.T) {
	f32 := func(v float32) *float32 { return &v }

	tests := []struct {
		name      string
		rainfall  *float32
		wantIcon  string
		wantLabel string
	}{
		{"nil rainfall is clear sky", nil, "wi-day-cloudy", "Clear Sky"},
		{"zero rainfall is clear sky", f32(0.0), "wi-day-cloudy", "Clear Sky"},
		{"light rain", f32(0.5), "wi-showers", "Light Rain"},
		{"heavy rain", f32(4.0), "wi-rain", "Heavy Rain"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			icon, label := classifyWeatherCondition(tt.rainfall)
			if icon != tt.wantIcon || label != tt.wantLabel {
				t.Errorf("classifyWeatherCondition(%v) = (%q, %q), want (%q, %q)", tt.rainfall, icon, label, tt.wantIcon, tt.wantLabel)
			}
		})
	}
}

func TestClassifyAirQuality(t *testing.T) {
	val := func(n int32) *int32 { return &n }

	tests := []struct {
		name      string
		pm25      *int32
		pm10      *int32
		wantLabel string
		wantLevel string
	}{
		{"both nil", nil, nil, "No Data", "unknown"},
		{"pm25 good", val(3), nil, "Good", "good"},
		{"pm25 fair", val(10), nil, "Fair", "fair"},
		{"pm25 moderate", val(30), nil, "Moderate", "moderate"},
		{"pm25 poor", val(70), nil, "Poor", "poor"},
		{"pm25 very poor", val(110), nil, "Very Poor", "very-poor"},
		{"pm25 extremely poor", val(160), nil, "Extremely Poor", "extremely-poor"},
		{"pm10 good", nil, val(12), "Good", "good"},
		{"pm10 fair", nil, val(35), "Fair", "fair"},
		{"pm10 moderate", nil, val(80), "Moderate", "moderate"},
		{"pm10 poor", nil, val(150), "Poor", "poor"},
		{"pm10 very poor", nil, val(220), "Very Poor", "very-poor"},
		{"pm10 extremely poor", nil, val(300), "Extremely Poor", "extremely-poor"},
		{"worst of chooses higher severity (pm25 good, pm10 poor)", val(4), val(160), "Poor", "poor"},
		{"worst of chooses higher severity (pm25 moderate, pm10 fair)", val(25), val(20), "Moderate", "moderate"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			label, level := classifyAirQuality(tt.pm25, tt.pm10)
			if label != tt.wantLabel || level != tt.wantLevel {
				t.Errorf("classifyAirQuality(%v, %v) = (%q, %q), want (%q, %q)", tt.pm25, tt.pm10, label, level, tt.wantLabel, tt.wantLevel)
			}
		})
	}
}

func TestClassifyForecastCondition(t *testing.T) {
	f32 := func(v float32) *float32 { return &v }

	tests := []struct {
		name      string
		isDaily   bool
		rainfall  *float32
		rainProb  *float32
		wantIcon  string
		wantLabel string
	}{
		{"hourly dry low prob", false, f32(0.0), f32(0.25), "wi-day-cloudy", "Clear Sky"},
		{"hourly moderate prob triggers showers", false, f32(0.0), f32(0.45), "wi-showers", "Light Rain"},
		{"hourly rainfall >= 0.2 triggers showers even with low prob", false, f32(0.3), f32(0.2), "wi-showers", "Light Rain"},
		{"hourly heavy rain", false, f32(4.5), f32(0.9), "wi-rain", "Heavy Rain"},
		{"hourly nil prob uses rainfall", false, f32(0.2), nil, "wi-showers", "Light Rain"},
		{"daily sub-1mm drizzle with low prob stays clear sky", true, f32(0.4), f32(0.36), "wi-day-cloudy", "Clear Sky"},
		{"daily rainfall >= 1.0 triggers light rain", true, f32(2.5), f32(0.35), "wi-showers", "Light Rain"},
		{"daily rainfall >= 10.0 triggers heavy rain", true, f32(12.0), f32(0.90), "wi-rain", "Heavy Rain"},
		{"daily moderate rain >= 4.0 stays light rain below 10.0", true, f32(5.0), f32(0.80), "wi-showers", "Light Rain"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var icon, label string
			if tt.isDaily {
				icon, label = classifyDailyForecastCondition(tt.rainfall, tt.rainProb)
			} else {
				icon, label = classifyHourlyForecastCondition(tt.rainfall, tt.rainProb)
			}
			if icon != tt.wantIcon || label != tt.wantLabel {
				t.Errorf("classify condition(daily=%v) = (%q, %q), want (%q, %q)", tt.isDaily, icon, label, tt.wantIcon, tt.wantLabel)
			}
		})
	}
}
