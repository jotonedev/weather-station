package weatherdata

import (
	"math"
	"strings"
)

// Pressure gauge bounds in hPa. Values outside the range clamp to the ends.
const (
	pressureGaugeMinHpa = 980.0
	pressureGaugeMaxHpa = 1040.0
)

// pressureNeedleDeg returns the gauge needle rotation for a pressure reading,
// from -90 degrees (low end) to +90 degrees (high end), clamped to the range.
func pressureNeedleDeg(pressureHpa *float32) float64 {
	if pressureHpa == nil {
		return 0
	}
	p := math.Max(pressureGaugeMinHpa, math.Min(pressureGaugeMaxHpa, float64(*pressureHpa)))
	fraction := (p - pressureGaugeMinHpa) / (pressureGaugeMaxHpa - pressureGaugeMinHpa)
	return -90.0 + fraction*180.0
}

// nightIcon returns the wi-night-* counterpart of a daytime Weather Icons
// condition class, falling back to the input for classes without a night icon.
func nightIcon(class string) string {
	switch class {
	case "wi-day-cloudy":
		return "wi-night-alt-cloudy"
	case "wi-showers":
		return "wi-night-alt-showers"
	case "wi-rain":
		return "wi-night-alt-rain"
	default:
		return class
	}
}

// heroBackdropVariant maps a condition label and day or night state to the
// class suffix used for the hero background gradient.
func heroBackdropVariant(conditionLabel string, isNight bool) string {
	variant := "cloudy"
	switch {
	case conditionLabel == "Clear Sky":
		variant = "clear"
	case strings.Contains(conditionLabel, "Rain"), strings.Contains(conditionLabel, "Snow"), strings.Contains(conditionLabel, "Storm"):
		variant = "rain"
	}
	if isNight {
		return "night-" + variant
	}
	return "day-" + variant
}
