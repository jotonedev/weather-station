package http

import "net/http"

type Route interface {
	// Handler returns the HTTP handler for this route.
	http.Handler

	// Pattern reports the path at which this is registered.
	Pattern() string
}

// BodyLimitedRoute is an optional interface a Route can implement to bound request body size.
type BodyLimitedRoute interface {
	Route

	// MaxBodyBytes returns the maximum allowed request body size in bytes.
	MaxBodyBytes() int64
}
