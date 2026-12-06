package gateway

import (
	grpcclient "weather-station/common/client/grpc"
	commonDB "weather-station/common/database"
	"weather-station/common/health"
	"weather-station/inference-job/gateway/database"
	"weather-station/inference-job/gateway/inferenceserver"

	"go.uber.org/fx"
)

// Module wires service-specific gateways and readiness checkers.
var Module = fx.Module("gateway",
	fx.Provide(
		commonDB.NewConfig,
		database.New,
		inferenceserver.NewConfig,
		inferenceserver.New,
		health.AsChecker(newDatabaseChecker),
		health.AsChecker(newInferenceServerChecker),
	),
)

// newDatabaseChecker builds the shared readiness checker for the database gRPC service.
func newDatabaseChecker(params database.GatewayParams) (health.Checker, error) {
	return grpcclient.NewHealthChecker("database", params.HealthClient)
}

// newInferenceServerChecker builds the shared readiness checker for the inference server gRPC service.
func newInferenceServerChecker(params inferenceserver.GatewayParams) (health.Checker, error) {
	return grpcclient.NewHealthChecker("inference-server", params.HealthClient)
}
