package http

import (
	"fmt"
	"os"
	"time"
)

// Config holds HTTP server settings.
type Config struct {
	// Address is the host:port the server listens on.
	Address string
	// WriteTimeout is the maximum duration before timing out writes of the response.
	WriteTimeout time.Duration
}

const (
	defaultAddress      = "0.0.0.0:8080"
	defaultWriteTimeout = 15 * time.Second
)

// NewConfig reads HTTP_ADDRESS and HTTP_WRITE_TIMEOUT from the environment, falling back to defaults.
func NewConfig() (Config, error) {
	cfg := Config{
		Address:      defaultAddress,
		WriteTimeout: defaultWriteTimeout,
	}
	if address := os.Getenv("HTTP_ADDRESS"); address != "" {
		cfg.Address = address
	}
	if rawTimeout := os.Getenv("HTTP_WRITE_TIMEOUT"); rawTimeout != "" {
		timeout, err := time.ParseDuration(rawTimeout)
		if err != nil || timeout <= 0 {
			return Config{}, fmt.Errorf("invalid HTTP_WRITE_TIMEOUT %q: must be a positive duration", rawTimeout)
		}
		cfg.WriteTimeout = timeout
	}
	return cfg, nil
}
