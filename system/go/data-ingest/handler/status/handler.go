package status

import (
	"encoding/json"
	"errors"
	"net/http"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"weather-station/common/auth/basic"
	controllerstatus "weather-station/data-ingest/controller/status"
	"weather-station/data-ingest/handler/bodylimit"
)

// Handler handles incoming HTTP requests for base-station health heartbeats.
type Handler struct {
	log        *zap.Logger
	controller *controllerstatus.Controller
	auth       *basic.Authenticator
}

// HandlerParams defines dependencies for Handler.
type HandlerParams struct {
	fx.In

	Logger     *zap.Logger
	Controller *controllerstatus.Controller
	Auth       *basic.Authenticator
}

// New creates a new status Handler instance.
func New(params HandlerParams) (*Handler, error) {
	return &Handler{
		log:        params.Logger,
		controller: params.Controller,
		auth:       params.Auth,
	}, nil
}

// Pattern returns the routing pattern for this handler.
func (*Handler) Pattern() string {
	return "/status"
}

// maxStatusBodyBytes bounds a status heartbeat request body.
const maxStatusBodyBytes = 4 << 10

// ServeHTTP parses a base-station heartbeat and records it.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !h.auth.RequireAuth(w, r) {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxStatusBodyBytes)

	var payload struct {
		NodeID        string `json:"node_id"`
		BootCount     *int32 `json:"boot_count"`
		ResetReason   *int32 `json:"reset_reason"`
		RadioResyncs  *int32 `json:"radio_resyncs"`
		FramesInvalid *int32 `json:"frames_invalid"`
		FramesMissed  *int32 `json:"frames_missed"`
		Dropped       *int32 `json:"dropped"`
		BufferDropped *int32 `json:"buffer_dropped"`
		LastHTTPCode  *int32 `json:"last_http_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		if bodylimit.IsBodyTooLarge(err) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "invalid json payload", http.StatusBadRequest)
		return
	}

	heartbeat := controllerstatus.Heartbeat{
		NodeID:        payload.NodeID,
		BootCount:     payload.BootCount,
		ResetReason:   payload.ResetReason,
		RadioResyncs:  payload.RadioResyncs,
		FramesInvalid: payload.FramesInvalid,
		FramesMissed:  payload.FramesMissed,
		Dropped:       payload.Dropped,
		BufferDropped: payload.BufferDropped,
		LastHTTPCode:  payload.LastHTTPCode,
	}
	if err := h.controller.StoreHeartbeat(r.Context(), heartbeat); err != nil {
		if errors.Is(err, controllerstatus.ErrMissingNodeID) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		h.log.Error("Failed to store status heartbeat", zap.Error(err))
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}
