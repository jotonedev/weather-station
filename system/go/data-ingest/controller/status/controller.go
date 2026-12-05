package status

import (
	"context"
	"time"

	"weather-station/common/errs"

	"go.uber.org/fx"
)

var (
	// ErrMissingNodeID is returned when a heartbeat lacks a node ID.
	ErrMissingNodeID = errs.ErrMissingNodeID
)

// Controller handles base-station heartbeat business logic.
type Controller struct {
	store *Store
}

// ControllerParams defines dependencies for Controller.
type ControllerParams struct {
	fx.In

	Store *Store
}

// New creates a new status Controller instance.
func New(params ControllerParams) (*Controller, error) {
	return &Controller{store: params.Store}, nil
}

// StoreHeartbeat records the latest heartbeat for a base station.
func (c *Controller) StoreHeartbeat(_ context.Context, heartbeat Heartbeat) error {
	if heartbeat.NodeID == "" {
		return ErrMissingNodeID
	}
	heartbeat.ReceivedAt = time.Now().UTC()
	c.store.Update(heartbeat)
	return nil
}
