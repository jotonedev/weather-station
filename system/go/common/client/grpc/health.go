package grpc

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/grpc/health/grpc_health_v1"
)

// ErrNoHealthClient is returned when a checker is built without a health client.
var ErrNoHealthClient = errors.New("health client is required")

// HealthChecker reports the readiness of one gRPC dependency through the
// standard grpc.health.v1 protocol.
type HealthChecker struct {
	name   string
	health grpc_health_v1.HealthClient
}

// NewHealthChecker builds a checker for a dependency named name.
func NewHealthChecker(name string, health grpc_health_v1.HealthClient) (*HealthChecker, error) {
	if health == nil {
		return nil, ErrNoHealthClient
	}
	return &HealthChecker{name: name, health: health}, nil
}

// Name returns the checker identifier used by the shared health module.
func (checker *HealthChecker) Name() string {
	return checker.name
}

// Check verifies that the dependency reports ready over grpc.health.v1.
func (checker *HealthChecker) Check(ctx context.Context) error {
	resp, err := checker.health.Check(ctx, &grpc_health_v1.HealthCheckRequest{Service: "ready"})
	if err != nil {
		return fmt.Errorf("check %s health: %w", checker.name, err)
	}
	if resp.Status != grpc_health_v1.HealthCheckResponse_SERVING {
		return fmt.Errorf("%s status is %s", checker.name, resp.Status)
	}
	return nil
}
