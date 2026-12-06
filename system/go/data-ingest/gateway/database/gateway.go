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
)

// Gateway provides access to the database gRPC service.
type Gateway struct {
	log    *zap.Logger
	client protodatabasev1.ReadingDatabaseServiceClient
	health grpc_health_v1.HealthClient
}

// HealthClient returns the health client used by the readiness checker.
func (g *Gateway) HealthClient() grpc_health_v1.HealthClient {
	return g.health
}

// GatewayParams defines dependencies for Gateway.
type GatewayParams struct {
	fx.In

	Logger        *zap.Logger
	Config        commonDB.Config
	ClientFactory *grpcclient.ClientFactory                    `optional:"true"`
	Client        protodatabasev1.ReadingDatabaseServiceClient `optional:"true"`
	HealthClient  grpc_health_v1.HealthClient                  `optional:"true"`
}

// New creates a new database Gateway instance.
func New(params GatewayParams) (*Gateway, error) {
	if params.Client != nil {
		return &Gateway{
			log:    params.Logger,
			client: params.Client,
			health: params.HealthClient,
		}, nil
	}

	conn, err := commonDB.Connect(params.Config, params.ClientFactory)
	if err != nil {
		return nil, err
	}

	return &Gateway{
		log:    params.Logger,
		client: protodatabasev1.NewReadingDatabaseServiceClient(conn),
		health: grpc_health_v1.NewHealthClient(conn),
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
