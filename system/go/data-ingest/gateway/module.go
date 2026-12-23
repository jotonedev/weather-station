package gateway

import (
	grpcclient "weather-station/common/client/grpc"
	commonDB "weather-station/common/database"
	"weather-station/common/health"
	"weather-station/data-ingest/gateway/database"
	mqttgw "weather-station/data-ingest/gateway/mqtt"

	"go.uber.org/fx"
)

// Module wires service-specific gateways and readiness checkers.
var Module = fx.Module("gateway",
	fx.Provide(
		commonDB.NewConfig,
		database.NewConfig,
		database.New,
		mqttgw.NewConfig,
		fx.Annotate(
			mqttgw.New,
			fx.As(new(mqttgw.Client)),
		),
		health.AsChecker(newDatabaseChecker),
	),
)

// newDatabaseChecker builds the readiness checker from the database gateway's health client.
func newDatabaseChecker(gw *database.Gateway) (health.Checker, error) {
	return grpcclient.NewHealthChecker("database", gw.HealthClient())
}
