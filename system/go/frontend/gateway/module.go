package gateway

import (
	commonDB "weather-station/common/database"
	"weather-station/common/health"
	"weather-station/frontend/gateway/database"

	"go.uber.org/fx"
)

// Module wires service-specific gateways and readiness checkers.
var Module = fx.Module("gateway",
	fx.Provide(
		commonDB.NewConfig,
		database.New,
		health.AsChecker(func(g *database.Gateway) health.Checker { return g }),
	),
)
