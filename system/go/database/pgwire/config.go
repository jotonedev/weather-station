package pgwire

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

const (
	defaultUsername      = "grafana"
	defaultQueryTimeout  = 10 * time.Second
	defaultMaxConcurrent = 2
)

// Config configures the optional read-only PostgreSQL wire server.
type Config struct {
	Address       string
	Username      string
	Password      string
	QueryTimeout  time.Duration
	MaxConcurrent int
}

// NewConfig reads PGWIRE_* settings from environment variables.
// When PGWIRE_ADDRESS is empty, the Postgres-wire server stays disabled.
func NewConfig() (*Config, error) {
	cfg := &Config{
		Username:      defaultUsername,
		QueryTimeout:  defaultQueryTimeout,
		MaxConcurrent: defaultMaxConcurrent,
	}

	if v := os.Getenv("PGWIRE_ADDRESS"); v != "" {
		cfg.Address = v
	}
	if v := os.Getenv("PGWIRE_USER"); v != "" {
		cfg.Username = v
	}
	if v := os.Getenv("PGWIRE_PASSWORD"); v != "" {
		cfg.Password = v
	}
	if v := os.Getenv("PGWIRE_QUERY_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return nil, fmt.Errorf("invalid PGWIRE_QUERY_TIMEOUT %q: %w", v, err)
		}
		if d <= 0 {
			return nil, fmt.Errorf("PGWIRE_QUERY_TIMEOUT must be positive, got %s", d)
		}
		cfg.QueryTimeout = d
	}
	if v := os.Getenv("PGWIRE_MAX_CONCURRENT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("invalid PGWIRE_MAX_CONCURRENT %q: %w", v, err)
		}
		if n <= 0 {
			return nil, fmt.Errorf("PGWIRE_MAX_CONCURRENT must be positive, got %d", n)
		}
		cfg.MaxConcurrent = n
	}

	if cfg.Address != "" && cfg.Password == "" {
		return nil, fmt.Errorf("PGWIRE_PASSWORD must be set when PGWIRE_ADDRESS is enabled")
	}

	return cfg, nil
}
