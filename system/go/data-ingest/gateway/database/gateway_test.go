package database

import (
	"context"
	"errors"
	"testing"

	"go.uber.org/mock/gomock"
	"go.uber.org/zap"
	"google.golang.org/grpc"

	commonDB "weather-station/common/database"
	"weather-station/common/mocks"
	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

func TestGatewayStoreReading(t *testing.T) {
	errDatabaseFailed := errors.New("connection failed")

	testCases := []struct {
		name        string
		reading     *protodatabasev1.Reading
		setup       func(client *mocks.MockReadingDatabaseServiceClient)
		wantErr     bool
		expectedErr error
	}{
		{
			name: "success storing single reading",
			reading: &protodatabasev1.Reading{
				NodeId: "node-1",
			},
			setup: func(client *mocks.MockReadingDatabaseServiceClient) {
				client.EXPECT().
					StoreReadings(gomock.Any(), gomock.AssignableToTypeOf(&protodatabasev1.StoreReadingsRequest{})).
					DoAndReturn(func(ctx context.Context, in *protodatabasev1.StoreReadingsRequest, opts ...grpc.CallOption) (*protodatabasev1.StoreReadingsResponse, error) {
						if len(in.Readings) != 1 || in.Readings[0].NodeId != "node-1" {
							t.Fatalf("unexpected readings: %v", in.Readings)
						}
						return &protodatabasev1.StoreReadingsResponse{Stored: 1}, nil
					})
			},
			wantErr: false,
		},
		{
			name:        "nil reading returns error",
			reading:     nil,
			setup:       func(client *mocks.MockReadingDatabaseServiceClient) {},
			wantErr:     true,
			expectedErr: ErrNilReading,
		},
		{
			name: "database service error is wrapped",
			reading: &protodatabasev1.Reading{
				NodeId: "node-1",
			},
			setup: func(client *mocks.MockReadingDatabaseServiceClient) {
				client.EXPECT().
					StoreReadings(gomock.Any(), gomock.Eq(&protodatabasev1.StoreReadingsRequest{
						Readings: []*protodatabasev1.Reading{{NodeId: "node-1"}},
					})).
					Return(nil, errDatabaseFailed)
			},
			wantErr:     true,
			expectedErr: errDatabaseFailed,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			client := mocks.NewMockReadingDatabaseServiceClient(ctrl)
			testCase.setup(client)

			gateway, err := New(GatewayParams{
				Logger: zap.NewNop(),
				Config: commonDB.Config{Address: "127.0.0.1:8090"},
				Client: client,
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			err = gateway.StoreReading(context.Background(), testCase.reading)
			if testCase.wantErr {
				if err == nil {
					t.Fatal("StoreReading() want error, got nil")
				}
				if testCase.expectedErr != nil && !errors.Is(err, testCase.expectedErr) {
					t.Fatalf("StoreReading() error = %v, want %v", err, testCase.expectedErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("StoreReading() unexpected error = %v", err)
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

func TestGatewayMaintenanceModeBlocksWrites(t *testing.T) {
	ctrl := gomock.NewController(t)
	client := mocks.NewMockReadingDatabaseServiceClient(ctrl)

	gateway, err := New(GatewayParams{
		Logger:            zap.NewNop(),
		Config:            commonDB.Config{Address: "127.0.0.1:8090"},
		MaintenanceConfig: Config{MaintenanceMode: true},
		Client:            client,
	})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	if err := gateway.StoreReading(context.Background(), &protodatabasev1.Reading{NodeId: "node-1"}); !errors.Is(err, ErrMaintenanceMode) {
		t.Fatalf("StoreReading() error = %v, want %v", err, ErrMaintenanceMode)
	}
	if err := gateway.StoreReadings(context.Background(), []*protodatabasev1.Reading{{NodeId: "node-1"}}); !errors.Is(err, ErrMaintenanceMode) {
		t.Fatalf("StoreReadings() error = %v, want %v", err, ErrMaintenanceMode)
	}
}
