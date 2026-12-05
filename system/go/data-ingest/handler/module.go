package handler

import (
	"weather-station/common/fxgroup"
	"weather-station/data-ingest/handler/metrics"
	"weather-station/data-ingest/handler/reading"
	"weather-station/data-ingest/handler/status"

	"go.uber.org/fx"
)

// Module registers HTTP routes for data-ingest.
var Module = fx.Module("handler",
	fx.Provide(
		fxgroup.AsHTTPRoute(reading.New),
		fxgroup.AsHTTPRoute(reading.NewBatch),
		fxgroup.AsHTTPRoute(status.New),
		fxgroup.AsHTTPRoute(metrics.New),
	),
)
