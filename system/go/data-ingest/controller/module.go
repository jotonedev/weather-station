package controller

import (
	"go.uber.org/fx"

	"weather-station/data-ingest/controller/status"
	weatherstation "weather-station/data-ingest/controller/weatherstation"
)

// Module wires service-specific controllers.
var Module = fx.Module("controller",
	fx.Provide(
		status.NewStore,
		status.New,
		weatherstation.NewTelemetryStore,
		weatherstation.New,
	),
)
