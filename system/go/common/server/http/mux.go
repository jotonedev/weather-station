package http

import (
	"net/http"
)

func NewHTTPMux(routes []Route) *http.ServeMux {
	mux := http.NewServeMux()

	for _, route := range routes {
		var handler http.Handler = route
		if limited, ok := route.(BodyLimitedRoute); ok && limited.MaxBodyBytes() > 0 {
			limit := limited.MaxBodyBytes()
			next := handler
			handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
				next.ServeHTTP(w, r)
			})
		}
		mux.Handle(route.Pattern(), handler)
	}

	return mux
}
