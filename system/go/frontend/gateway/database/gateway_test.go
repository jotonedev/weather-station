package database

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"go.uber.org/mock/gomock"
	"go.uber.org/zap"
	"google.golang.org/protobuf/types/known/timestamppb"

	commonDB "weather-station/common/database"
	"weather-station/common/mocks"
	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

func TestGatewayGetLatestReadings(t *testing.T) {
	errDatabaseFailed := errors.New("readings unavailable")

	testCases := []struct {
		name      string
		nodeID    string
		setup     func(client *mocks.MockReadingDatabaseServiceClient)
		wantErr   bool
		wantCount int
	}{
		{
			name:   "success returning latest readings",
			nodeID: "node-1",
			setup: func(client *mocks.MockReadingDatabaseServiceClient) {
				client.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Eq(&protodatabasev1.GetLatestReadingsRequest{NodeId: "node-1", Limit: 5})).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{NodeId: "node-1"},
						},
					}, nil)
			},
			wantErr:   false,
			wantCount: 1,
		},
		{
			name:   "database error is wrapped",
			nodeID: "node-1",
			setup: func(client *mocks.MockReadingDatabaseServiceClient) {
				client.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Eq(&protodatabasev1.GetLatestReadingsRequest{NodeId: "node-1", Limit: 5})).
					Return(nil, errDatabaseFailed)
			},
			wantErr: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			client := mocks.NewMockReadingDatabaseServiceClient(ctrl)
			testCase.setup(client)

			gateway, err := New(GatewayParams{
				Logger:        zap.NewNop(),
				Config:        commonDB.Config{Address: "127.0.0.1:8090"},
				ReadingClient: client,
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			readings, err := gateway.GetLatestReadings(context.Background(), testCase.nodeID, 5)
			if testCase.wantErr {
				if err == nil {
					t.Fatal("GetLatestReadings() want error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("GetLatestReadings() unexpected error = %v", err)
			}
			if len(readings) != testCase.wantCount {
				t.Fatalf("GetLatestReadings() count = %d, want %d", len(readings), testCase.wantCount)
			}
		})
	}
}

func TestGatewayListNodeCoordinates(t *testing.T) {
	ctrl := gomock.NewController(t)
	nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
	readingClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)

	nodeClient.EXPECT().
		ListNodeCoordinates(gomock.Any(), gomock.Eq(&protodatabasev1.ListNodeCoordinatesRequest{})).
		Return(&protodatabasev1.ListNodeCoordinatesResponse{
			Nodes: []*protodatabasev1.NodeCoordinates{
				{NodeId: "station-alpha"},
			},
		}, nil)

	gateway, err := New(GatewayParams{
		Logger:        zap.NewNop(),
		Config:        commonDB.Config{Address: "127.0.0.1:8090"},
		ReadingClient: readingClient,
		NodeClient:    nodeClient,
	})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	nodes, err := gateway.ListNodeCoordinates(context.Background())
	if err != nil {
		t.Fatalf("ListNodeCoordinates() unexpected error = %v", err)
	}
	if len(nodes) != 1 || nodes[0].NodeId != "station-alpha" {
		t.Fatalf("unexpected nodes: %v", nodes)
	}
}

func TestGatewayListReadingNodeIDs(t *testing.T) {
	errRPC := errors.New("rpc error")

	testCases := []struct {
		name      string
		nilClient bool
		setup     func(client *mocks.MockReadingDatabaseServiceClient)
		want      []string
		wantErr   bool
	}{
		{
			name:      "nil reading client returns nil slice",
			nilClient: true,
			want:      nil,
		},
		{
			name: "success returning distinct node ids",
			setup: func(client *mocks.MockReadingDatabaseServiceClient) {
				client.EXPECT().
					ListReadingNodeIDs(gomock.Any(), gomock.Eq(&protodatabasev1.ListReadingNodeIDsRequest{}), gomock.Any()).
					Return(&protodatabasev1.ListReadingNodeIDsResponse{
						NodeIds: []string{"station-alpha", "station-beta"},
					}, nil)
			},
			want: []string{"station-alpha", "station-beta"},
		},
		{
			name: "database error is wrapped",
			setup: func(client *mocks.MockReadingDatabaseServiceClient) {
				client.EXPECT().
					ListReadingNodeIDs(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, errRPC)
			},
			wantErr: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
			var readingClient protodatabasev1.ReadingDatabaseServiceClient
			if !testCase.nilClient {
				mockReading := mocks.NewMockReadingDatabaseServiceClient(ctrl)
				if testCase.setup != nil {
					testCase.setup(mockReading)
				}
				readingClient = mockReading
			}

			gateway, err := New(GatewayParams{
				Logger:        zap.NewNop(),
				Config:        commonDB.Config{Address: "127.0.0.1:8090"},
				ReadingClient: readingClient,
				NodeClient:    nodeClient,
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			nodeIDs, err := gateway.ListReadingNodeIDs(context.Background())
			if testCase.wantErr {
				if err == nil {
					t.Fatal("ListReadingNodeIDs() want error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("ListReadingNodeIDs() unexpected error = %v", err)
			}
			if !slices.Equal(nodeIDs, testCase.want) {
				t.Fatalf("ListReadingNodeIDs() = %v, want %v", nodeIDs, testCase.want)
			}
		})
	}
}

func TestGatewayCreateAndDeleteNode(t *testing.T) {
	errRPC := errors.New("rpc error")
	newNode := &protodatabasev1.NodeCoordinates{
		NodeId:       "station-alpha",
		Latitude:     45.0,
		Longitude:    7.0,
		ElevationM:   250.0,
		LocationName: "Turin",
	}

	tests := []struct {
		name    string
		action  string
		setup   func(client *mocks.MockNodeDatabaseServiceClient)
		wantErr bool
	}{
		{
			name:   "create node succeeds",
			action: "create",
			setup: func(client *mocks.MockNodeDatabaseServiceClient) {
				client.EXPECT().
					CreateNode(gomock.Any(), gomock.Eq(&protodatabasev1.CreateNodeRequest{Node: newNode})).
					Return(&protodatabasev1.CreateNodeResponse{}, nil)
			},
			wantErr: false,
		},
		{
			name:   "create node returns error on rpc failure",
			action: "create",
			setup: func(client *mocks.MockNodeDatabaseServiceClient) {
				client.EXPECT().
					CreateNode(gomock.Any(), gomock.Eq(&protodatabasev1.CreateNodeRequest{Node: newNode})).
					Return(nil, errRPC)
			},
			wantErr: true,
		},
		{
			name:   "delete node succeeds",
			action: "delete",
			setup: func(client *mocks.MockNodeDatabaseServiceClient) {
				client.EXPECT().
					DeleteNode(gomock.Any(), &protodatabasev1.DeleteNodeRequest{NodeId: "station-alpha"}).
					Return(&protodatabasev1.DeleteNodeResponse{}, nil)
			},
			wantErr: false,
		},
		{
			name:   "delete node returns error on rpc failure",
			action: "delete",
			setup: func(client *mocks.MockNodeDatabaseServiceClient) {
				client.EXPECT().
					DeleteNode(gomock.Any(), gomock.Eq(&protodatabasev1.DeleteNodeRequest{NodeId: "station-alpha"})).
					Return(nil, errRPC)
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
			tc.setup(nodeClient)

			gateway, err := New(GatewayParams{
				Logger:     zap.NewNop(),
				Config:     commonDB.Config{Address: "127.0.0.1:8090"},
				NodeClient: nodeClient,
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			var callErr error
			if tc.action == "create" {
				callErr = gateway.CreateNode(context.Background(), newNode)
			} else {
				callErr = gateway.DeleteNode(context.Background(), "station-alpha")
			}

			if tc.wantErr && callErr == nil {
				t.Fatal("expected error, got nil")
			}
			if !tc.wantErr && callErr != nil {
				t.Fatalf("unexpected error: %v", callErr)
			}
		})
	}
}

func TestGatewayGetForecast(t *testing.T) {
	errForecastFailed := errors.New("forecast unavailable")

	testCases := []struct {
		name      string
		nodeID    string
		withNil   bool
		setup     func(client *mocks.MockPredictionDatabaseServiceClient)
		wantErr   bool
		wantCount int
	}{
		{
			name:    "nil prediction client returns nil slice",
			nodeID:  "station-alpha",
			withNil: true,
		},
		{
			name:   "success returning forecast predictions",
			nodeID: "station-alpha",
			setup: func(client *mocks.MockPredictionDatabaseServiceClient) {
				client.EXPECT().
					GetForecast(gomock.Any(), gomock.Eq(&protodatabasev1.GetForecastRequest{NodeId: "station-alpha"})).
					Return(&protodatabasev1.GetForecastResponse{
						HourlyPredictions: []*protodatabasev1.HourlyPrediction{
							{NodeId: "station-alpha", HorizonHours: 1},
							{NodeId: "station-alpha", HorizonHours: 2},
						},
						DailyPredictions: []*protodatabasev1.DailyPrediction{
							{NodeId: "station-alpha", HorizonDays: 1},
						},
					}, nil)
			},
			wantCount: 3,
		},
		{
			name:   "database error is wrapped",
			nodeID: "station-alpha",
			setup: func(client *mocks.MockPredictionDatabaseServiceClient) {
				client.EXPECT().
					GetForecast(gomock.Any(), gomock.Eq(&protodatabasev1.GetForecastRequest{NodeId: "station-alpha"})).
					Return(nil, errForecastFailed)
			},
			wantErr: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			readingClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
			var predictionClient protodatabasev1.PredictionDatabaseServiceClient
			if !testCase.withNil {
				mockPrediction := mocks.NewMockPredictionDatabaseServiceClient(ctrl)
				if testCase.setup != nil {
					testCase.setup(mockPrediction)
				}
				predictionClient = mockPrediction
			}

			gateway, err := New(GatewayParams{
				Logger:           zap.NewNop(),
				Config:           commonDB.Config{Address: "127.0.0.1:8090"},
				ReadingClient:    readingClient,
				PredictionClient: predictionClient,
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			predictions, err := gateway.GetForecast(context.Background(), testCase.nodeID)
			if testCase.wantErr {
				if err == nil {
					t.Fatal("GetForecast() want error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("GetForecast() unexpected error = %v", err)
			}
			count := len(predictions.GetHourlyPredictions()) + len(predictions.GetDailyPredictions())
			if count != testCase.wantCount {
				t.Fatalf("GetForecast() count = %d, want %d", count, testCase.wantCount)
			}
		})
	}
}

func TestGatewayGetClimateAggregates(t *testing.T) {
	errAggregatesFailed := errors.New("aggregates unavailable")
	start := time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)

	testCases := []struct {
		name      string
		withNil   bool
		setup     func(client *mocks.MockReadingAggregateServiceClient)
		wantErr   bool
		wantCount int
	}{
		{
			name:    "nil aggregate client returns nil slice",
			withNil: true,
		},
		{
			name: "success returning climate aggregates",
			setup: func(client *mocks.MockReadingAggregateServiceClient) {
				client.EXPECT().
					GetClimateAggregates(gomock.Any(), gomock.Eq(&protodatabasev1.GetClimateAggregatesRequest{
						NodeId:        "station-alpha",
						StartTime:     timestamppb.New(start),
						EndTime:       timestamppb.New(end),
						BucketSeconds: 3600,
					})).
					Return(&protodatabasev1.GetClimateAggregatesResponse{
						Aggregates: []*protodatabasev1.ClimateAggregate{
							{NodeId: "station-alpha"},
						},
					}, nil)
			},
			wantCount: 1,
		},
		{
			name: "database error is wrapped",
			setup: func(client *mocks.MockReadingAggregateServiceClient) {
				client.EXPECT().
					GetClimateAggregates(gomock.Any(), gomock.Any()).
					Return(nil, errAggregatesFailed)
			},
			wantErr: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			readingClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
			var aggregateClient protodatabasev1.ReadingAggregateServiceClient
			if !testCase.withNil {
				mockAggregate := mocks.NewMockReadingAggregateServiceClient(ctrl)
				if testCase.setup != nil {
					testCase.setup(mockAggregate)
				}
				aggregateClient = mockAggregate
			}

			gateway, err := New(GatewayParams{
				Logger:          zap.NewNop(),
				Config:          commonDB.Config{Address: "127.0.0.1:8090"},
				ReadingClient:   readingClient,
				AggregateClient: aggregateClient,
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			aggregates, err := gateway.GetClimateAggregates(context.Background(), "station-alpha", start, end, 3600)
			if testCase.wantErr {
				if err == nil {
					t.Fatal("GetClimateAggregates() want error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("GetClimateAggregates() unexpected error = %v", err)
			}
			if len(aggregates) != testCase.wantCount {
				t.Fatalf("GetClimateAggregates() count = %d, want %d", len(aggregates), testCase.wantCount)
			}
		})
	}
}

func TestNewGatewayValidation(t *testing.T) {
	_, err := New(GatewayParams{
		Logger: zap.NewNop(),
		Config: commonDB.Config{Address: "127.0.0.1:8090"},
	})
	if !errors.Is(err, commonDB.ErrNoClient) {
		t.Fatalf("New() error = %v, want %v", err, commonDB.ErrNoClient)
	}
}

func TestGatewayRPCTimeout(t *testing.T) {
	testCases := []struct {
		name string
		call func(t *testing.T, gateway *Gateway) error
		mock func(ctrl *gomock.Controller) GatewayParams
	}{
		{
			name: "cancels stalled ListNodeCoordinates RPC",
			mock: func(ctrl *gomock.Controller) GatewayParams {
				nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					DoAndReturn(func(ctx context.Context, _ *protodatabasev1.ListNodeCoordinatesRequest, _ ...any) (*protodatabasev1.ListNodeCoordinatesResponse, error) {
						if _, hasDeadline := ctx.Deadline(); !hasDeadline {
							t.Fatal("ListNodeCoordinates context missing deadline")
						}
						<-ctx.Done()
						return nil, ctx.Err()
					})
				return GatewayParams{
					Logger:     zap.NewNop(),
					Config:     commonDB.Config{Address: "127.0.0.1:8090"},
					RPCTimeout: 25 * time.Millisecond,
					NodeClient: nodeClient,
				}
			},
			call: func(_ *testing.T, gateway *Gateway) error {
				_, err := gateway.ListNodeCoordinates(context.Background())
				return err
			},
		},
		{
			name: "cancels stalled GetLatestReadings RPC",
			mock: func(ctrl *gomock.Controller) GatewayParams {
				readingClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					DoAndReturn(func(ctx context.Context, _ *protodatabasev1.GetLatestReadingsRequest, _ ...any) (*protodatabasev1.GetLatestReadingsResponse, error) {
						if _, hasDeadline := ctx.Deadline(); !hasDeadline {
							t.Fatal("GetLatestReadings context missing deadline")
						}
						<-ctx.Done()
						return nil, ctx.Err()
					})
				return GatewayParams{
					Logger:        zap.NewNop(),
					Config:        commonDB.Config{Address: "127.0.0.1:8090"},
					RPCTimeout:    25 * time.Millisecond,
					ReadingClient: readingClient,
				}
			},
			call: func(_ *testing.T, gateway *Gateway) error {
				_, err := gateway.GetLatestReadings(context.Background(), "station-alpha", 5)
				return err
			},
		},
		{
			name: "cancels stalled GetForecast RPC",
			mock: func(ctrl *gomock.Controller) GatewayParams {
				predictionClient := mocks.NewMockPredictionDatabaseServiceClient(ctrl)
				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					DoAndReturn(func(ctx context.Context, _ *protodatabasev1.GetForecastRequest, _ ...any) (*protodatabasev1.GetForecastResponse, error) {
						if _, hasDeadline := ctx.Deadline(); !hasDeadline {
							t.Fatal("GetForecast context missing deadline")
						}
						<-ctx.Done()
						return nil, ctx.Err()
					})
				return GatewayParams{
					Logger:           zap.NewNop(),
					Config:           commonDB.Config{Address: "127.0.0.1:8090"},
					RPCTimeout:       25 * time.Millisecond,
					PredictionClient: predictionClient,
				}
			},
			call: func(_ *testing.T, gateway *Gateway) error {
				_, err := gateway.GetForecast(context.Background(), "station-alpha")
				return err
			},
		},
		{
			name: "cancels stalled GetClimateAggregates RPC",
			mock: func(ctrl *gomock.Controller) GatewayParams {
				aggregateClient := mocks.NewMockReadingAggregateServiceClient(ctrl)
				aggregateClient.EXPECT().
					GetClimateAggregates(gomock.Any(), gomock.Any()).
					DoAndReturn(func(ctx context.Context, _ *protodatabasev1.GetClimateAggregatesRequest, _ ...any) (*protodatabasev1.GetClimateAggregatesResponse, error) {
						if _, hasDeadline := ctx.Deadline(); !hasDeadline {
							t.Fatal("GetClimateAggregates context missing deadline")
						}
						<-ctx.Done()
						return nil, ctx.Err()
					})
				return GatewayParams{
					Logger:          zap.NewNop(),
					Config:          commonDB.Config{Address: "127.0.0.1:8090"},
					RPCTimeout:      25 * time.Millisecond,
					AggregateClient: aggregateClient,
				}
			},
			call: func(_ *testing.T, gateway *Gateway) error {
				now := time.Now().UTC()
				_, err := gateway.GetClimateAggregates(context.Background(), "station-alpha", now.Add(-time.Hour), now, 3600)
				return err
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			gateway, err := New(testCase.mock(ctrl))
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			err = testCase.call(t, gateway)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("error = %v, want context.DeadlineExceeded", err)
			}
		})
	}
}
