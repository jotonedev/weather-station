package weatherdata

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

const (
	// trendWindow is the aggregate range fetched for the 24-hour sparklines.
	trendWindow = 24 * time.Hour
	// trendBucketSeconds matches the sparkline resolution of one point per hour.
	trendBucketSeconds = uint32(3600)
	// trendLookback is the span compared for the recent trend badge.
	trendLookback = 3 * time.Hour
	// pressureRiseThreshold is the change in hPa that counts as rising or falling.
	pressureRiseThreshold = 0.3
	// temperatureRiseThreshold is the change in °C that counts as rising or falling.
	temperatureRiseThreshold = 0.3
	// sparkWidth and sparkHeight define the legacy sparkline viewBox.
	sparkWidth  = 300.0
	sparkHeight = 60.0
	sparkPad    = 4.0
	// chartPlotLeft, chartPlotRight, chartPlotTop, and chartPlotBottom define the
	// plot area inside the 360x92 trend chart SVG viewBox.
	chartPlotLeft   = 50.0
	chartPlotRight  = 352.0
	chartPlotTop    = 10.0
	chartPlotBottom = 82.0
)

type trendSample struct {
	t     time.Time
	value float64
}

// buildTrendChart computes SVG coordinates, axis labels, hover points, and a
// 3-hour trend badge for a sorted slice of hourly trend samples.
func buildTrendChart(samples []trendSample, unit, axisFormat string, now time.Time, threshold float64) *TrendChartView {
	if len(samples) < 2 {
		return nil
	}
	ordered := make([]trendSample, len(samples))
	copy(ordered, samples)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].t.Before(ordered[j].t) })

	minV, maxV := ordered[0].value, ordered[0].value
	for _, s := range ordered {
		minV = math.Min(minV, s.value)
		maxV = math.Max(maxV, s.value)
	}
	scaleMax := maxV
	if minV == scaleMax {
		scaleMax = minV + 1
	}
	span := scaleMax - minV
	midV := (minV + maxV) / 2.0

	firstT := ordered[0].t
	lastT := ordered[len(ordered)-1].t
	totalDur := lastT.Sub(firstT).Seconds()
	plotW := chartPlotRight - chartPlotLeft
	plotH := chartPlotBottom - chartPlotTop

	coords := make([]string, 0, len(ordered))
	dataPoints := make([]TrendPointView, 0, len(ordered))
	var firstX, lastX, lastY float64
	for i, s := range ordered {
		var frac float64
		if totalDur > 0 && !s.t.IsZero() {
			frac = s.t.Sub(firstT).Seconds() / totalDur
		} else {
			frac = float64(i) / float64(len(ordered)-1)
		}
		x := chartPlotLeft + frac*plotW
		y := chartPlotBottom - (s.value-minV)/span*plotH
		if i == 0 {
			firstX = x
		}
		lastX, lastY = x, y

		xStr := fmt.Sprintf("%.1f", x)
		yStr := fmt.Sprintf("%.1f", y)
		coords = append(coords, xStr+","+yStr)

		var timeISO, timeLabel string
		if !s.t.IsZero() {
			utc := s.t.UTC()
			timeISO = utc.Format(time.RFC3339)
			timeLabel = utc.Format("15:04 UTC")
		}
		dataPoints = append(dataPoints, TrendPointView{
			X:         xStr,
			Y:         yStr,
			TimeISO:   timeISO,
			TimeLabel: timeLabel,
			Value:     fmt.Sprintf("%.1f %s", s.value, unit),
		})
	}

	points := strings.Join(coords, " ")
	areaPoints := fmt.Sprintf("%.1f,%.1f %s %.1f,%.1f", firstX, chartPlotBottom, points, lastX, chartPlotBottom)

	var startISO, startLabel, midISO, midTimeLbl, endISO, endLabel string
	if !firstT.IsZero() && !lastT.IsZero() {
		startUTC := firstT.UTC()
		endUTC := lastT.UTC()
		midUTC := startUTC.Add(endUTC.Sub(startUTC) / 2)
		startISO = startUTC.Format(time.RFC3339)
		startLabel = startUTC.Format("15:04 UTC")
		midISO = midUTC.Format(time.RFC3339)
		midTimeLbl = midUTC.Format("15:04 UTC")
		endISO = endUTC.Format(time.RFC3339)
		endLabel = endUTC.Format("15:04 UTC")
	}

	badge, class := formatTrendBadge(ordered, now, unit, threshold)

	return &TrendChartView{
		Points:      points,
		AreaPoints:  areaPoints,
		MinLabel:    fmt.Sprintf("%.1f %s", minV, unit),
		MidLabel:    fmt.Sprintf("%.1f %s", midV, unit),
		MaxLabel:    fmt.Sprintf("%.1f %s", maxV, unit),
		LatestLabel: fmt.Sprintf("%.1f %s", ordered[len(ordered)-1].value, unit),
		AxisMin:     fmt.Sprintf(axisFormat, minV),
		AxisMid:     fmt.Sprintf(axisFormat, midV),
		AxisMax:     fmt.Sprintf(axisFormat, maxV),
		StartISO:    startISO,
		StartLabel:  startLabel,
		MidISO:      midISO,
		MidTimeLbl:  midTimeLbl,
		EndISO:      endISO,
		EndLabel:    endLabel,
		LastX:       fmt.Sprintf("%.1f", lastX),
		LastY:       fmt.Sprintf("%.1f", lastY),
		TrendBadge:  badge,
		TrendClass:  class,
		HasTrend:    badge != "",
		DataPoints:  dataPoints,
	}
}

func formatTrendBadge(samples []trendSample, now time.Time, unit string, threshold float64) (string, string) {
	label, delta := recentTrend(samples, now, unit, threshold)
	if label == "" {
		return "", ""
	}
	arrow := "▶"
	class := "steady"
	switch label {
	case "Rising":
		arrow = "▲"
		class = "rising"
	case "Falling":
		arrow = "▼"
		class = "falling"
	}
	return arrow + " " + label + " · " + delta, class
}

func recentTrend(samples []trendSample, now time.Time, unit string, threshold float64) (label, delta string) {
	if len(samples) < 2 {
		return "", ""
	}
	latest := samples[len(samples)-1]
	cutoff := now.Add(-trendLookback)
	if latest.t.Before(cutoff) {
		return "", ""
	}
	startIdx := sort.Search(len(samples), func(i int) bool { return !samples[i].t.Before(cutoff) })
	if startIdx >= len(samples)-1 {
		return "", ""
	}
	earliest := samples[startIdx]

	change := latest.value - earliest.value
	spanHours := math.Max(1, latest.t.Sub(earliest.t).Hours())
	label = "Steady"
	if change >= threshold {
		label = "Rising"
	}
	if change <= -threshold {
		label = "Falling"
	}
	delta = fmt.Sprintf("%+.1f %s / %.0fh", change, unit, spanHours)
	return label, delta
}

// sparklinePoints maps values into SVG polyline coordinates scaled to the box.
func sparklinePoints(values []float64, width, height, pad float64) string {
	if len(values) < 2 {
		return ""
	}
	minV, maxV := values[0], values[0]
	for _, v := range values {
		minV = math.Min(minV, v)
		maxV = math.Max(maxV, v)
	}
	if minV == maxV {
		maxV = minV + 1
	}
	span := maxV - minV
	points := make([]string, 0, len(values))
	for i, v := range values {
		x := pad + float64(i)/(float64(len(values))-1)*(width-2*pad)
		y := height - pad - (v-minV)/span*(height-2*pad)
		points = append(points, fmt.Sprintf("%.1f,%.1f", x, y))
	}
	return strings.Join(points, " ")
}

// buildSpark renders a sparkline from series values and its min, max, and
// latest labels. It returns empty strings when the series has fewer than two
// points.
func buildSpark(values []float64, unit string) (points, minLabel, maxLabel, latestLabel string) {
	if len(values) < 2 {
		return "", "", "", ""
	}
	minV, maxV := values[0], values[0]
	for _, v := range values {
		minV = math.Min(minV, v)
		maxV = math.Max(maxV, v)
	}
	points = sparklinePoints(values, sparkWidth, sparkHeight, sparkPad)
	minLabel = fmt.Sprintf("%.1f %s", minV, unit)
	maxLabel = fmt.Sprintf("%.1f %s", maxV, unit)
	latestLabel = fmt.Sprintf("%.1f %s", values[len(values)-1], unit)
	return points, minLabel, maxLabel, latestLabel
}

// pressureTrend computes the pressure direction and change across the last
// three hours of hourly climate buckets. It returns empty strings when fewer
// than two pressure samples cover the window.
func pressureTrend(buckets []*protodatabasev1.ClimateAggregate, now time.Time) (label, delta string) {
	var samples []trendSample
	for _, bucket := range buckets {
		if bucket == nil || bucket.AvgPressureHpa == nil || bucket.BucketStart == nil {
			continue
		}
		samples = append(samples, trendSample{
			t:     bucket.BucketStart.AsTime(),
			value: float64(*bucket.AvgPressureHpa),
		})
	}
	if len(samples) < 2 {
		return "", ""
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].t.Before(samples[j].t) })
	return recentTrend(samples, now, "hPa", pressureRiseThreshold)
}
