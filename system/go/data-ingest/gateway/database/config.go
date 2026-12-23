package database

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config holds data-ingest specific database gateway settings loaded from the environment.
type Config struct {
	MaintenanceMode bool
}

// NewConfig reads MAINTENANCE_MODE from the environment.
// Unset or empty values default to false, and invalid booleans return an error.
func NewConfig() (Config, error) {
	raw := strings.TrimSpace(os.Getenv("MAINTENANCE_MODE"))
	if raw == "" {
		return Config{}, nil
	}
	parsed, err := strconv.ParseBool(raw)
	if err != nil {
		return Config{}, fmt.Errorf("invalid MAINTENANCE_MODE %q: %w", raw, err)
	}
	return Config{MaintenanceMode: parsed}, nil
}
