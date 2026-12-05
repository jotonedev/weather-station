package handler

import (
	"weather-station/common/fxgroup"
	"weather-station/frontend/handler/metrics"
	"weather-station/frontend/handler/nodes"
	"weather-station/frontend/handler/static"
	"weather-station/frontend/handler/website"

	"go.uber.org/fx"
)

// Module registers HTTP routes for the frontend service.
var Module = fx.Module("handler",
	fx.Provide(
		fxgroup.AsHTTPRoute(website.New),
		fxgroup.AsHTTPRoute(nodes.New),
		fxgroup.AsHTTPRoute(static.New),
		fxgroup.AsHTTPRoute(metrics.New),
	),
)
