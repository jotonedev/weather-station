package homepage

import (
	"strings"
	"testing"

	"weather-station/frontend/controller/weatherdata"
)

func TestIndexTemplateRenders(t *testing.T) {
	data := weatherdata.DashboardData{
		Title:          "Weather Station Dashboard",
		SelectedNodeID: "station-alpha",
		AvailableNodes: []string{"station-alpha"},
		LatestReading: &weatherdata.ReadingView{
			ConditionIcon:   "wi-day-cloudy",
			ConditionLabel:  "Clear Sky",
			Temperature:     "23.4 °C",
			Humidity:        "60.0 %",
			HumidityPct:     60.0,
			Pressure:        "1010.0 hPa",
			FeelsLike:       "24.8 °C",
			DewPoint:        "12.0 °C",
			WindSpeed:       "9.0 km/h",
			WindCardinal:    "N",
			WindRotationDeg: 60,
			HasWindAngle:    true,
		},
		LatestPM: &weatherdata.ReadingView{AirQualityLabel: "Good", AirQualityLevel: "good"},
		DailyForecast: []weatherdata.ForecastItemView{
			{
				HorizonLabel:       "Sat 05 Dec",
				TimeSubLabel:       "Today",
				ConditionIcon:      "wi-showers",
				ConditionLabel:     "Light Rain",
				MaxTemperature:     "12.9 °C",
				MinTemperature:     "5.4 °C",
				RainProbability:    "60%",
				RainProbabilityPct: 60,
			},
		},
		HasSunTimes:   true,
		SunIsDay:      true,
		Sunrise:       "03:42 UTC",
		Sunset:        "19:20 UTC",
		SunriseISO:    "2026-06-21T03:42:00Z",
		SunsetISO:     "2026-06-21T19:20:00Z",
		SunArc:        "M 10.0 90.0 L 190.0 90.0",
		SunElapsedArc: "M 10.0 90.0 L 100.0 0.0",
		SunArcDotX:    100,
		SunArcDotY:    0,
	}
	var sb strings.Builder
	if err := indexTmpl.Execute(&sb, data); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	body := sb.String()
	if strings.Contains(body, "%!f(") || strings.Contains(body, "%!(int=") {
		t.Fatalf("rendered body contains a format error:\n%s", body)
	}
	if !strings.Contains(body, `rotate(60 60 60)`) {
		t.Fatal("compass needle rotation missing")
	}
	if !strings.Contains(body, `<time datetime="2026-06-21T03:42:00Z" data-time-format="time">03:42 UTC</time>`) {
		t.Fatal("sunrise time element missing")
	}
	if !strings.Contains(body, `<time datetime="2026-06-21T19:20:00Z" data-time-format="time">19:20 UTC</time>`) {
		t.Fatal("sunset time element missing")
	}
	if !strings.Contains(body, `class="sun-dot"`) {
		t.Fatal("daytime sun dot missing")
	}
	if !strings.Contains(body, `class="daily-card"`) {
		t.Fatal("daily forecast card missing")
	}
	if strings.Contains(body, "diagnostics-panel") {
		t.Fatal("removed diagnostics panel still rendered")
	}
	if strings.Contains(body, "<noscript><style>") {
		t.Fatal("noscript style inside form still present")
	}
	if !strings.Contains(body, `<noscript><button type="submit"`) {
		t.Fatal("submit button not wrapped in noscript")
	}

	// Nighttime must omit the sun dot instead of clamping it to sunrise.
	data.SunIsDay = false
	data.SunElapsedArc = ""
	sb.Reset()
	if err := indexTmpl.Execute(&sb, data); err != nil {
		t.Fatalf("Execute(night) error = %v", err)
	}
	nightBody := sb.String()
	if strings.Contains(nightBody, `class="sun-dot"`) {
		t.Fatal("nighttime sun widget must not render sun-dot")
	}
	if !strings.Contains(nightBody, `class="widget-badge-night"`) {
		t.Fatal("nighttime sun widget missing night badge")
	}
}
