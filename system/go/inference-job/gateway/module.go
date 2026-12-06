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

// newDatabaseChecker builds the readiness checker from the database gateway's health client.
func newDatabaseChecker(gw *database.Gateway) (health.Checker, error) {
	return grpcclient.NewHealthChecker("database", gw.HealthClient())
}

// newInferenceServerChecker builds the readiness checker from the inference server gateway's health client.
func newInferenceServerChecker(gw *inferenceserver.Gateway) (health.Checker, error) {
	return grpcclient.NewHealthChecker("inference-server", gw.HealthClient())
}
