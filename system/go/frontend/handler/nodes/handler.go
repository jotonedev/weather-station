package nodes

import (
	"net/http"
	"strconv"
	"strings"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"weather-station/common/auth/basic"
	"weather-station/common/errs"
	"weather-station/frontend/controller/nodeadmin"
)

// Handler serves the HTTP Basic Auth protected node administration interface.
type Handler struct {
	log        *zap.Logger
	controller *nodeadmin.Controller
	auth       *basic.Authenticator
}

// HandlerParams defines dependencies for Handler.
type HandlerParams struct {
	fx.In

	Logger     *zap.Logger
	Controller *nodeadmin.Controller
	Auth       *basic.Authenticator
}

// New creates a new nodes Handler instance.
func New(params HandlerParams) (*Handler, error) {
	return &Handler{
		log:        params.Logger,
		controller: params.Controller,
		auth:       params.Auth,
	}, nil
}

// Pattern returns the routing pattern for node management.
func (*Handler) Pattern() string {
	return "/nodes"
}

// ServeHTTP handles GET and POST requests for managing station nodes.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.auth.RequireAuth(w, r) {
		return
	}

	var statusMsg string
	var errorMsg string
	writeStatus := http.StatusOK

	switch r.Method {
	case http.MethodGet:
		// Render current state.
	case http.MethodPost:
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form data", http.StatusBadRequest)
			return
		}
		if !requestHasValidCSRF(r) {
			http.Error(w, "invalid or missing CSRF token", http.StatusForbidden)
			return
		}
		action := strings.TrimSpace(r.FormValue("action"))
		switch action {
		case "create":
			input, err := parseCreateForm(r)
			if err != nil {
				errorMsg, writeStatus = reportHandlerError(h.log, "Failed to save node", err)
			} else if err := h.controller.SaveNode(r.Context(), input); err != nil {
				errorMsg, writeStatus = reportHandlerError(h.log, "Failed to save node", err)
			} else {
				statusMsg = "Saved node " + strings.TrimSpace(input.NodeID) + "."
			}
		case "delete":
			nodeID := strings.TrimSpace(r.FormValue("node_id"))
			if err := h.controller.DeleteNode(r.Context(), nodeID); err != nil {
				errorMsg, writeStatus = reportHandlerError(h.log, "Failed to delete node", err)
			} else {
				statusMsg = "Deleted node " + nodeID + " and all associated data."
			}
		default:
			http.Error(w, "invalid action", http.StatusBadRequest)
			return
		}
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// GET pages reuse the existing cookie token so concurrent tabs keep
	// working, while every POST rotates the token.
	var csrfToken string
	if r.Method == http.MethodGet {
		if cookie, err := r.Cookie(csrfCookieName); err == nil && validCSRFToken(cookie.Value) {
			csrfToken = cookie.Value
		}
	}
	if csrfToken == "" {
		token, err := newCSRFToken()
		if err != nil {
			h.log.Error("Failed to generate CSRF token", zap.Error(err))
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		setCSRFToken(w, r, token)
		csrfToken = token
	}

	htmlBytes, err := h.controller.Render(r.Context(), statusMsg, errorMsg, csrfToken)
	if err != nil {
		h.log.Error("Failed to render nodes page", zap.Error(err))
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(writeStatus)
	_, _ = w.Write(htmlBytes)
}

// reportHandlerError maps a controller error to a status and client message,
// logging internal failures once.
func reportHandlerError(log *zap.Logger, message string, err error) (string, int) {
	status, msg := errs.ToHTTP(err)
	if status == http.StatusInternalServerError {
		log.Error(message, zap.Error(err))
	}
	return msg, status
}

func parseCreateForm(r *http.Request) (nodeadmin.NodeFormInput, error) {
	lat, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("latitude")), 64)
	if err != nil {
		return nodeadmin.NodeFormInput{}, errs.Wrap(errs.CodeInvalidArgument, "invalid latitude value", err)
	}
	lon, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("longitude")), 64)
	if err != nil {
		return nodeadmin.NodeFormInput{}, errs.Wrap(errs.CodeInvalidArgument, "invalid longitude value", err)
	}
	elev, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("elevation_m")), 64)
	if err != nil {
		return nodeadmin.NodeFormInput{}, errs.Wrap(errs.CodeInvalidArgument, "invalid elevation value", err)
	}

	return nodeadmin.NodeFormInput{
		NodeID:       r.FormValue("node_id"),
		LocationName: r.FormValue("location_name"),
		Latitude:     lat,
		Longitude:    lon,
		ElevationM:   elev,
	}, nil
}
