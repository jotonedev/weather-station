package weatherstation

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

// Config holds weatherstation controller settings loaded from the environment.
type Config struct {
	WindAngleOffsetDeg float64
}

// NewConfig reads WIND_ANGLE_OFFSET_DEG from the environment.
// Unset or empty values default to 0, and non-finite or invalid floats return an error.
func NewConfig() (Config, error) {
	raw := strings.TrimSpace(os.Getenv("WIND_ANGLE_OFFSET_DEG"))
	if raw == "" {
		return Config{}, nil
	}
	parsed, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return Config{}, fmt.Errorf("invalid WIND_ANGLE_OFFSET_DEG %q: must be a finite number", raw)
	}
	return Config{WindAngleOffsetDeg: parsed}, nil
}
