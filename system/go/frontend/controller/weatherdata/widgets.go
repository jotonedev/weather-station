package weatherdata

import "strings"

// nightIcon returns the wi-night-* counterpart of a daytime Weather Icons
// condition class, falling back to the input for classes without a night icon.
func nightIcon(class string) string {
	switch class {
	case "wi-day-sunny":
		return "wi-night-clear"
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
	case conditionLabel == "Dry":
		variant = "clear"
	case strings.Contains(conditionLabel, "Rain"), strings.Contains(conditionLabel, "Snow"), strings.Contains(conditionLabel, "Storm"):
		variant = "rain"
	}
	if isNight {
		return "night-" + variant
	}
	return "day-" + variant
}
