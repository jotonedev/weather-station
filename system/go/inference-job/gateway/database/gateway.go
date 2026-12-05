package database

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"
	"google.golang.org/protobuf/types/known/timestamppb"

	grpcclient "weather-station/common/client/grpc"
	commonDB "weather-station/common/database"
	"weather-station/common/errs"
	protodatabasev1 "weather-station/gen/go/weather/database/v1"

	"google.golang.org/grpc/health/grpc_health_v1"
)

var (
	// ErrEmptyNodeID is returned when node ID is empty.
	ErrEmptyNodeID = errs.New(errs.CodeInvalidArgument, "node ID is empty")
)

// Gateway provides access to the database gRPC services for aggregates, nodes, and predictions.
type Gateway struct {
	*commonDB.Gateway
	log              *zap.Logger
	aggregateClient  protodatabasev1.ReadingAggregateServiceClient
	predictionClient protodatabasev1.PredictionDatabaseServiceClient
	nodeClient       protodatabasev1.NodeDatabaseServiceClient
}

// GatewayParams defines dependencies for Gateway.
type GatewayParams struct {
	fx.In

	Logger           *zap.Logger
	Config           commonDB.Config
	ClientFactory    *grpcclient.ClientFactory                       `optional:"true"`
	AggregateClient  protodatabasev1.ReadingAggregateServiceClient   `optional:"true"`
	PredictionClient protodatabasev1.PredictionDatabaseServiceClient `optional:"true"`
	NodeClient       protodatabasev1.NodeDatabaseServiceClient       `optional:"true"`
	HealthClient     grpc_health_v1.HealthClient                     `optional:"true"`
}

// New creates a new database Gateway instance.
func New(params GatewayParams) (*Gateway, error) {
	if params.AggregateClient != nil && params.PredictionClient != nil && params.NodeClient != nil {
		return &Gateway{
			Gateway:          &commonDB.Gateway{HealthClient: params.HealthClient},
			log:              params.Logger,
			aggregateClient:  params.AggregateClient,
			predictionClient: params.PredictionClient,
			nodeClient:       params.NodeClient,
		}, nil
	}

	conn, err := commonDB.Connect(params.Config, params.ClientFactory)
	if err != nil {
		return nil, err
	}

	aggregateClient := params.AggregateClient
	if aggregateClient == nil {
		aggregateClient = protodatabasev1.NewReadingAggregateServiceClient(conn)
	}

	predictionClient := params.PredictionClient
	if predictionClient == nil {
		predictionClient = protodatabasev1.NewPredictionDatabaseServiceClient(conn)
	}

	nodeClient := params.NodeClient
	if nodeClient == nil {
		nodeClient = protodatabasev1.NewNodeDatabaseServiceClient(conn)
	}

	return &Gateway{
		Gateway:          &commonDB.Gateway{HealthClient: grpc_health_v1.NewHealthClient(conn)},
		log:              params.Logger,
		aggregateClient:  aggregateClient,
		predictionClient: predictionClient,
		nodeClient:       nodeClient,
	}, nil
}

// ListNodeCoordinates returns the metadata and identifiers of all configured weather nodes.
func (g *Gateway) ListNodeCoordinates(ctx context.Context) ([]*protodatabasev1.NodeCoordinates, error) {
	res, err := g.nodeClient.ListNodeCoordinates(ctx, &protodatabasev1.ListNodeCoordinatesRequest{})
	if err != nil {
		return nil, fmt.Errorf("list node coordinates: %w", err)
	}

	return res.GetNodes(), nil
}

// GetClimateAggregates retrieves aggregated climate observations for a node within a time range.
func (g *Gateway) GetClimateAggregates(ctx context.Context, nodeID string, start, end time.Time, bucketSeconds uint32) ([]*protodatabasev1.ClimateAggregate, error) {
	if nodeID == "" {
		return nil, ErrEmptyNodeID
	}

	res, err := g.aggregateClient.GetClimateAggregates(ctx, &protodatabasev1.GetClimateAggregatesRequest{
		NodeId:        nodeID,
		StartTime:     timestamppb.New(start),
		EndTime:       timestamppb.New(end),
		BucketSeconds: bucketSeconds,
	})
	if err != nil {
		return nil, fmt.Errorf("get climate aggregates for node %q: %w", nodeID, err)
	}

	return res.GetAggregates(), nil
}

// StoreHourlyPredictions sends a batch of hourly forecast predictions to the database.
func (g *Gateway) StoreHourlyPredictions(ctx context.Context, predictions []*protodatabasev1.HourlyPrediction) error {
	if len(predictions) == 0 {
		return nil
	}

	_, err := g.predictionClient.StoreHourlyPredictions(ctx, &protodatabasev1.StoreHourlyPredictionsRequest{
		Predictions: predictions,
	})
	if err != nil {
		return fmt.Errorf("store hourly predictions: %w", err)
	}

	return nil
}

// StoreDailyPredictions sends a batch of daily forecast predictions to the database.
func (g *Gateway) StoreDailyPredictions(ctx context.Context, predictions []*protodatabasev1.DailyPrediction) error {
	if len(predictions) == 0 {
		return nil
	}

	_, err := g.predictionClient.StoreDailyPredictions(ctx, &protodatabasev1.StoreDailyPredictionsRequest{
		Predictions: predictions,
	})
	if err != nil {
		return fmt.Errorf("store daily predictions: %w", err)
	}

	return nil
}
