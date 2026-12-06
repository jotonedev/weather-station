// Package database provides shared connectivity to the database gRPC service.
package database

import (
	"fmt"
	"os"
	"strings"

	grpcclient "weather-station/common/client/grpc"
	"weather-station/common/errs"

	"google.golang.org/grpc"
)

// Config holds database gateway settings.
type Config struct {
	// Address is the host and port of the database gRPC service.
	Address string
}

const (
	defaultHost    = "ws-database"
	defaultPort    = "8090"
	defaultAddress = defaultHost + ":" + defaultPort
)

// NewConfig reads DATABASE_ADDRESS or DATABASE_GRPC_ADDRESS from the environment.
// It falls back to the default service address ws-database:8090 if neither is set.
func NewConfig() Config {
	address := defaultAddress
	if env := os.Getenv("DATABASE_ADDRESS"); env != "" {
		address = env
	} else if env := os.Getenv("DATABASE_GRPC_ADDRESS"); env != "" {
		address = env
	}

	if !strings.Contains(address, ":") {
		address = address + ":" + defaultPort
	}

	return Config{Address: address}
}

// ErrNoClient is returned when neither a client nor a client factory is configured.
var ErrNoClient = errs.New(errs.CodeUnavailable, "client or client factory is required")

// Connect dials a database connection through the client factory.
func Connect(cfg Config, factory *grpcclient.ClientFactory) (*grpc.ClientConn, error) {
	if factory == nil {
		return nil, ErrNoClient
	}
	conn, err := factory.NewConnection(cfg.Address)
	if err != nil {
		return nil, fmt.Errorf("connect to database %q: %w", cfg.Address, err)
	}
	return conn, nil
}
