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
	// trendLookback is the span compared for the pressure trend.
	trendLookback = 3 * time.Hour
	// pressureRiseThreshold is the change in hPa that counts as rising or falling.
	pressureRiseThreshold = 0.3
	// sparkWidth and sparkHeight define the sparkline viewBox.
	sparkWidth  = 300.0
	sparkHeight = 60.0
	sparkPad    = 4.0
)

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

type pressureSample struct {
	t     time.Time
	value float64
}

// pressureTrend computes the pressure direction and change across the last
// three hours of hourly climate buckets. It returns empty strings when fewer
// than two pressure samples cover the window.
func pressureTrend(buckets []*protodatabasev1.ClimateAggregate, now time.Time) (label, delta string) {
	var samples []pressureSample
	for _, bucket := range buckets {
		if bucket == nil || bucket.AvgPressureHpa == nil || bucket.BucketStart == nil {
			continue
		}
		samples = append(samples, pressureSample{
			t:     bucket.BucketStart.AsTime(),
			value: float64(*bucket.AvgPressureHpa),
		})
	}
	if len(samples) < 2 {
		return "", ""
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].t.Before(samples[j].t) })

	latest := samples[len(samples)-1]
	cutoff := now.Add(-trendLookback)
	if latest.t.Before(cutoff) {
		// Every bucket is older than the lookback window, so any delta would
		// describe stale data under the "3 hour" heading.
		return "", ""
	}
	startIdx := sort.Search(len(samples), func(i int) bool { return !samples[i].t.Before(cutoff) })
	if startIdx >= len(samples)-1 {
		// A single bucket inside the window carries no trend signal.
		return "", ""
	}
	earliest := samples[startIdx]

	change := latest.value - earliest.value
	spanHours := math.Max(1, latest.t.Sub(earliest.t).Hours())
	label = "Steady"
	if change >= pressureRiseThreshold {
		label = "Rising"
	}
	if change <= -pressureRiseThreshold {
		label = "Falling"
	}
	delta = fmt.Sprintf("%+.1f hPa / %.0fh", change, spanHours)
	return label, delta
}

// fillDailyTempBars computes each day's range bar position as percents of the
// widest min-to-max span across the daily forecast.
func fillDailyTempBars(daily []ForecastItemView) {
	minV := math.Inf(1)
	maxV := math.Inf(-1)
	for i := range daily {
		if !daily[i].HasTempRange {
			continue
		}
		minV = math.Min(minV, daily[i].MinTempC)
		maxV = math.Max(maxV, daily[i].MaxTempC)
	}
	if math.IsInf(minV, 1) {
		return
	}
	span := maxV - minV
	for i := range daily {
		if !daily[i].HasTempRange {
			continue
		}
		if span == 0 {
			daily[i].TempMinPct = 0
			daily[i].TempMaxPct = 100
			daily[i].TempWidthPct = 100
		} else {
			daily[i].TempMinPct = 100 * (daily[i].MinTempC - minV) / span
			daily[i].TempMaxPct = 100 * (daily[i].MaxTempC - minV) / span
			daily[i].TempWidthPct = daily[i].TempMaxPct - daily[i].TempMinPct
		}
	}
}
