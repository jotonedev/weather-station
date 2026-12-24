package controller

import (
	"go.uber.org/fx"

	mqttctrl "weather-station/data-ingest/controller/mqtt"
	"weather-station/data-ingest/controller/status"
	weatherstation "weather-station/data-ingest/controller/weatherstation"
)

// Module wires service-specific controllers.
var Module = fx.Module("controller",
	fx.Provide(
		status.NewStore,
		status.New,
		weatherstation.NewTelemetryStore,
		weatherstation.NewConfig,
		fx.Annotate(
			mqttctrl.New,
			fx.As(new(weatherstation.ReadingPublisher)),
		),
		weatherstation.New,
	),
)
