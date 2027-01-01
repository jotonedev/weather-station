package weatherdata

import (
	"testing"
	"time"

	"weather-station/common/pb"
	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

func TestSparklinePoints(t *testing.T) {
	testCases := []struct {
		name   string
		values []float64
		want   string
	}{
		{"two or more points", []float64{0, 5, 10}, "4.0,56.0 150.0,30.0 296.0,4.0"},
		{"flat series keeps a middle line", []float64{5, 5, 5}, "4.0,56.0 150.0,56.0 296.0,56.0"},
		{"single point draws nothing", []float64{5}, ""},
		{"no points draws nothing", nil, ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := sparklinePoints(testCase.values, 300, 60, 4); got != testCase.want {
				t.Fatalf("sparklinePoints() = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestBuildSpark(t *testing.T) {
	points, minLabel, maxLabel, latestLabel := buildSpark([]float64{10, 20, 15}, "°C")
	if points != "4.0,56.0 150.0,4.0 296.0,30.0" {
		t.Fatalf("points = %q", points)
	}
	if minLabel != "10.0 °C" || maxLabel != "20.0 °C" || latestLabel != "15.0 °C" {
		t.Fatalf("labels = %q %q %q", minLabel, maxLabel, latestLabel)
	}

	if points, minLabel, maxLabel, latestLabel := buildSpark(nil, "°C"); points != "" || minLabel != "" || maxLabel != "" || latestLabel != "" {
		t.Fatalf("single-point series should be empty, got %q %q %q %q", points, minLabel, maxLabel, latestLabel)
	}
}

func TestPressureTrend(t *testing.T) {
	now := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	f := func(v float32) *float32 { return &v }

	testCases := []struct {
		name      string
		buckets   []*protodatabasev1.ClimateAggregate
		wantLabel string
		wantDelta string
	}{
		{
			name: "rising over three hours",
			buckets: []*protodatabasev1.ClimateAggregate{
				{BucketStart: pb.Time(now.Add(-3 * time.Hour)), AvgPressureHpa: f(1008.0)},
				{BucketStart: pb.Time(now.Add(-2 * time.Hour)), AvgPressureHpa: f(1009.3)},
				{BucketStart: pb.Time(now.Add(-1 * time.Hour)), AvgPressureHpa: f(1011.0)},
				{BucketStart: pb.Time(now), AvgPressureHpa: f(1012.0)},
			},
			wantLabel: "Rising",
			wantDelta: "+4.0 hPa / 3h",
		},
		{
			name: "falling over three hours",
			buckets: []*protodatabasev1.ClimateAggregate{
				{BucketStart: pb.Time(now.Add(-3 * time.Hour)), AvgPressureHpa: f(1012.0)},
				{BucketStart: pb.Time(now.Add(-2 * time.Hour)), AvgPressureHpa: f(1009.5)},
				{BucketStart: pb.Time(now.Add(-1 * time.Hour)), AvgPressureHpa: f(1009.0)},
				{BucketStart: pb.Time(now), AvgPressureHpa: f(1008.8)},
			},
			wantLabel: "Falling",
			wantDelta: "-3.2 hPa / 3h",
		},
		{
			name: "small change is steady",
			buckets: []*protodatabasev1.ClimateAggregate{
				{BucketStart: pb.Time(now.Add(-2 * time.Hour)), AvgPressureHpa: f(1010.0)},
				{BucketStart: pb.Time(now.Add(-1 * time.Hour)), AvgPressureHpa: f(1010.2)},
			},
			wantLabel: "Steady",
			wantDelta: "+0.2 hPa / 1h",
		},
		{
			name: "unsorted buckets are ordered by time",
			buckets: []*protodatabasev1.ClimateAggregate{
				{BucketStart: pb.Time(now.Add(-1 * time.Hour)), AvgPressureHpa: f(1005.0)},
				{BucketStart: pb.Time(now.Add(-3 * time.Hour)), AvgPressureHpa: f(1012.0)},
				{BucketStart: pb.Time(now.Add(-2 * time.Hour)), AvgPressureHpa: f(1008.0)},
			},
			wantLabel: "Falling",
			wantDelta: "-7.0 hPa / 2h",
		},
		{
			name: "stale buckets outside the window produce no trend",
			buckets: []*protodatabasev1.ClimateAggregate{
				{BucketStart: pb.Time(now.Add(-6 * time.Hour)), AvgPressureHpa: f(1012.0)},
				{BucketStart: pb.Time(now.Add(-5 * time.Hour)), AvgPressureHpa: f(1008.0)},
			},
			wantLabel: "",
			wantDelta: "",
		},
		{
			name: "single bucket inside the window produces no trend",
			buckets: []*protodatabasev1.ClimateAggregate{
				{BucketStart: pb.Time(now.Add(-5 * time.Hour)), AvgPressureHpa: f(1012.0)},
				{BucketStart: pb.Time(now.Add(-30 * time.Minute)), AvgPressureHpa: f(1008.0)},
			},
			wantLabel: "",
			wantDelta: "",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			label, delta := pressureTrend(testCase.buckets, now)
			if label != testCase.wantLabel || delta != testCase.wantDelta {
				t.Fatalf("pressureTrend() = (%q, %q), want (%q, %q)", label, delta, testCase.wantLabel, testCase.wantDelta)
			}
		})
	}

	if label, delta := pressureTrend(nil, now); label != "" || delta != "" {
		t.Fatalf("empty buckets should produce no trend, got %q %q", label, delta)
	}
}

func TestBuildTrendChart(t *testing.T) {
	now := time.Date(2027, 1, 1, 17, 0, 0, 0, time.UTC)
	samples := []trendSample{
		{t: now.Add(-3 * time.Hour), value: 7.0},
		{t: now.Add(-2 * time.Hour), value: 6.0},
		{t: now.Add(-1 * time.Hour), value: 5.0},
	}

	chart := buildTrendChart(samples, "°C", "%.1f°", now, temperatureRiseThreshold)
	if chart == nil {
		t.Fatal("expected non-nil chart")
	}
	if chart.MinLabel != "5.0 °C" || chart.MaxLabel != "7.0 °C" || chart.LatestLabel != "5.0 °C" {
		t.Fatalf("summary labels = %q %q %q", chart.MinLabel, chart.MaxLabel, chart.LatestLabel)
	}
	if chart.AxisMin != "5.0°" || chart.AxisMid != "6.0°" || chart.AxisMax != "7.0°" {
		t.Fatalf("axis labels = %q %q %q", chart.AxisMin, chart.AxisMid, chart.AxisMax)
	}
	if chart.StartLabel != "14:00 UTC" || chart.EndLabel != "16:00 UTC" {
		t.Fatalf("time labels = %q .. %q", chart.StartLabel, chart.EndLabel)
	}
	if !chart.HasTrend || chart.TrendClass != "falling" || chart.TrendBadge != "▼ Falling · -2.0 °C / 2h" {
		t.Fatalf("trend = (%v, %q, %q)", chart.HasTrend, chart.TrendClass, chart.TrendBadge)
	}
	if len(chart.DataPoints) != 3 {
		t.Fatalf("DataPoints len = %d, want 3", len(chart.DataPoints))
	}

	if buildTrendChart(samples[:1], "°C", "%.1f°", now, temperatureRiseThreshold) != nil {
		t.Fatal("single-sample chart should be nil")
	}
}
