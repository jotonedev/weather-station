package database

import (
	"context"
	"errors"
	"fmt"

	"go.uber.org/fx"
	"go.uber.org/zap"

	grpcclient "weather-station/common/client/grpc"
	commonDB "weather-station/common/database"
	protodatabasev1 "weather-station/gen/go/weather/database/v1"

	"google.golang.org/grpc/health/grpc_health_v1"
)

var (
	// ErrNilReading is returned when attempting to store a nil reading.
	ErrNilReading = errors.New("reading is nil")
	// ErrMaintenanceMode is returned when attempting to write to the database in maintenance mode.
	ErrMaintenanceMode = errors.New("database writes disabled in maintenance mode")
)

// Gateway provides access to the database gRPC service.
type Gateway struct {
	log             *zap.Logger
	client          protodatabasev1.ReadingDatabaseServiceClient
	health          grpc_health_v1.HealthClient
	maintenanceMode bool
}

// MaintenanceMode reports whether database writes are disabled for maintenance.
func (g *Gateway) MaintenanceMode() bool {
	return g.maintenanceMode
}

// HealthClient returns the health client used by the readiness checker.
func (g *Gateway) HealthClient() grpc_health_v1.HealthClient {
	return g.health
}

// GatewayParams defines dependencies for Gateway.
type GatewayParams struct {
	fx.In

	Logger            *zap.Logger
	Config            commonDB.Config
	MaintenanceConfig Config                                       `optional:"true"`
	ClientFactory     *grpcclient.ClientFactory                    `optional:"true"`
	Client            protodatabasev1.ReadingDatabaseServiceClient `optional:"true"`
	HealthClient      grpc_health_v1.HealthClient                  `optional:"true"`
}

// New creates a new database Gateway instance.
func New(params GatewayParams) (*Gateway, error) {
	maintenanceMode := params.MaintenanceConfig.MaintenanceMode
	if maintenanceMode && params.Logger != nil {
		params.Logger.Warn("Data ingest running in maintenance mode; database writes disabled and readings logged")
	}

	if params.Client != nil {
		return &Gateway{
			log:             params.Logger,
			client:          params.Client,
			health:          params.HealthClient,
			maintenanceMode: maintenanceMode,
		}, nil
	}

	conn, err := commonDB.Connect(params.Config, params.ClientFactory)
	if err != nil {
		return nil, err
	}

	return &Gateway{
		log:             params.Logger,
		client:          protodatabasev1.NewReadingDatabaseServiceClient(conn),
		health:          grpc_health_v1.NewHealthClient(conn),
		maintenanceMode: maintenanceMode,
	}, nil
}

// StoreReading sends a single reading to the database service.
func (g *Gateway) StoreReading(ctx context.Context, reading *protodatabasev1.Reading) error {
	if reading == nil {
		return ErrNilReading
	}
	return g.StoreReadings(ctx, []*protodatabasev1.Reading{reading})
}

// StoreReadings sends a batch of readings to the database service.
func (g *Gateway) StoreReadings(ctx context.Context, readings []*protodatabasev1.Reading) error {
	if g.maintenanceMode {
		return ErrMaintenanceMode
	}
	if len(readings) == 0 {
		return nil
	}

	_, err := g.client.StoreReadings(ctx, &protodatabasev1.StoreReadingsRequest{
		Readings: readings,
	})
	if err != nil {
		return fmt.Errorf("store readings: %w", err)
	}

	return nil
}
