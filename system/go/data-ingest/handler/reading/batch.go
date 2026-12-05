package reading

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"weather-station/common/auth/basic"
	commonhttp "weather-station/common/server/http"
	"weather-station/data-ingest/controller/weatherstation"
)

// BatchHandler handles incoming HTTP requests containing multiple weather readings.
type BatchHandler struct {
	log        *zap.Logger
	controller *weatherstation.Controller
	auth       *basic.Authenticator
}

// BatchHandlerParams defines dependencies for BatchHandler.
type BatchHandlerParams struct {
	fx.In

	Logger     *zap.Logger
	Controller *weatherstation.Controller
	Auth       *basic.Authenticator
}

// NewBatch creates a new BatchHandler instance.
func NewBatch(params BatchHandlerParams) (*BatchHandler, error) {
	return &BatchHandler{
		log:        params.Logger,
		controller: params.Controller,
		auth:       params.Auth,
	}, nil
}

// Pattern returns the routing pattern for batch readings.
func (*BatchHandler) Pattern() string {
	return "/readings"
}

// MaxBodyBytes returns the maximum allowed request body size for a batch of readings.
func (*BatchHandler) MaxBodyBytes() int64 {
	return 1 << 20
}

// ServeHTTP parses a batch of weather readings and forwards them to the controller.
func (h *BatchHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !h.auth.RequireAuth(w, r) {
		return
	}

	bodyBytes, err := commonhttp.ReadBody(r)
	if err != nil {
		commonhttp.WriteError(w, err)
		return
	}

	trimmed := bytes.TrimSpace(bodyBytes)
	if len(trimmed) == 0 {
		http.Error(w, "empty request body", http.StatusBadRequest)
		return
	}

	var readings []weatherstation.Reading
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &readings); err != nil {
			http.Error(w, "invalid json array", http.StatusBadRequest)
			return
		}
	} else {
		var payload struct {
			Readings []weatherstation.Reading `json:"readings"`
		}
		if err := json.Unmarshal(trimmed, &payload); err != nil {
			http.Error(w, "invalid json payload", http.StatusBadRequest)
			return
		}
		readings = payload.Readings
	}

	if len(readings) == 0 {
		http.Error(w, "no readings provided", http.StatusBadRequest)
		return
	}

	if err := h.controller.StoreReadings(r.Context(), readings); err != nil {
		if errors.Is(err, weatherstation.ErrMissingNodeID) || errors.Is(err, weatherstation.ErrReadingOutOfRange) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		h.log.Error("Failed to store readings batch", zap.Error(err))
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}
