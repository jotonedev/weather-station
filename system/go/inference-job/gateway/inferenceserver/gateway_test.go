package inferenceserver

import (
	"context"
	"errors"
	"testing"

	"go.uber.org/mock/gomock"
	"go.uber.org/zap"

	protoinferencev1 "weather-station/gen/go/weather/inference/v1"
	"weather-station/inference-job/internal/mocks"
)

func TestConfig(t *testing.T) {
	tests := []struct {
		name        string
		envKey      string
		envVal      string
		wantAddress string
	}{
		{
			name:        "default address when no env set",
			wantAddress: "ws-inference-server:8090",
		},
		{
			name:        "inference server address with port",
			envKey:      "INFERENCE_SERVER_ADDRESS",
			envVal:      "remote-host:9090",
			wantAddress: "remote-host:9090",
		},
		{
			name:        "inference server address without port appends default port",
			envKey:      "INFERENCE_SERVER_ADDRESS",
			envVal:      "custom-host",
			wantAddress: "custom-host:8090",
		},
		{
			name:        "inference server grpc address env",
			envKey:      "INFERENCE_SERVER_GRPC_ADDRESS",
			envVal:      "grpc-host:50051",
			wantAddress: "grpc-host:50051",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.envKey != "" {
				t.Setenv(tt.envKey, tt.envVal)
			}
			cfg := NewConfig()
			if cfg.Address != tt.wantAddress {
				t.Fatalf("Address = %q, want %q", cfg.Address, tt.wantAddress)
			}
		})
	}
}

func TestGatewayPredictHourlyWeather(t *testing.T) {
	logger := zap.NewNop()
	errCall := errors.New("rpc failed")

	tests := []struct {
		name    string
		req     *protoinferencev1.PredictHourlyWeatherRequest
		setup   func(client *mocks.MockInferenceServiceClient, req *protoinferencev1.PredictHourlyWeatherRequest)
		wantErr bool
	}{
		{
			name:    "nil request returns error",
			req:     nil,
			setup:   func(client *mocks.MockInferenceServiceClient, req *protoinferencev1.PredictHourlyWeatherRequest) {},
			wantErr: true,
		},
		{
			name: "predict hourly weather rpc error",
			req: &protoinferencev1.PredictHourlyWeatherRequest{
				NodeId:       "node-1",
				HorizonHours: 24,
			},
			setup: func(client *mocks.MockInferenceServiceClient, req *protoinferencev1.PredictHourlyWeatherRequest) {
				client.EXPECT().
					PredictHourlyWeather(gomock.Any(), gomock.Eq(req)).
					Return(nil, errCall)
			},
			wantErr: true,
		},
		{
			name: "predict hourly weather success",
			req: &protoinferencev1.PredictHourlyWeatherRequest{
				NodeId:       "node-1",
				HorizonHours: 24,
			},
			setup: func(client *mocks.MockInferenceServiceClient, req *protoinferencev1.PredictHourlyWeatherRequest) {
				client.EXPECT().
					PredictHourlyWeather(gomock.Any(), gomock.Eq(req)).
					Return(&protoinferencev1.PredictHourlyWeatherResponse{}, nil)
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			client := mocks.NewMockInferenceServiceClient(ctrl)
			tt.setup(client, tt.req)

			gw, err := New(GatewayParams{
				Logger: logger,
				Client: client,
			})
			if err != nil {
				t.Fatalf("unexpected New error: %v", err)
			}

			_, err = gw.PredictHourlyWeather(context.Background(), tt.req)
			if (err != nil) != tt.wantErr {
				t.Fatalf("PredictHourlyWeather() error = %v, wantErr = %v", err, tt.wantErr)
			}
		})
	}
}

func TestGatewayPredictDailyWeather(t *testing.T) {
	logger := zap.NewNop()
	errCall := errors.New("rpc failed")

	tests := []struct {
		name    string
		req     *protoinferencev1.PredictDailyWeatherRequest
		setup   func(client *mocks.MockInferenceServiceClient, req *protoinferencev1.PredictDailyWeatherRequest)
		wantErr bool
	}{
		{
			name:    "nil request returns error",
			req:     nil,
			setup:   func(client *mocks.MockInferenceServiceClient, req *protoinferencev1.PredictDailyWeatherRequest) {},
			wantErr: true,
		},
		{
			name: "predict daily weather rpc error",
			req: &protoinferencev1.PredictDailyWeatherRequest{
				NodeId:      "node-1",
				HorizonDays: 10,
			},
			setup: func(client *mocks.MockInferenceServiceClient, req *protoinferencev1.PredictDailyWeatherRequest) {
				client.EXPECT().
					PredictDailyWeather(gomock.Any(), gomock.Eq(req)).
					Return(nil, errCall)
			},
			wantErr: true,
		},
		{
			name: "predict daily weather success",
			req: &protoinferencev1.PredictDailyWeatherRequest{
				NodeId:      "node-1",
				HorizonDays: 10,
			},
			setup: func(client *mocks.MockInferenceServiceClient, req *protoinferencev1.PredictDailyWeatherRequest) {
				client.EXPECT().
					PredictDailyWeather(gomock.Any(), gomock.Eq(req)).
					Return(&protoinferencev1.PredictDailyWeatherResponse{}, nil)
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			client := mocks.NewMockInferenceServiceClient(ctrl)
			tt.setup(client, tt.req)

			gw, err := New(GatewayParams{
				Logger: logger,
				Client: client,
			})
			if err != nil {
				t.Fatalf("unexpected New error: %v", err)
			}

			_, err = gw.PredictDailyWeather(context.Background(), tt.req)
			if (err != nil) != tt.wantErr {
				t.Fatalf("PredictDailyWeather() error = %v, wantErr = %v", err, tt.wantErr)
			}
		})
	}
}

func TestGatewayGetModelInfo(t *testing.T) {
	logger := zap.NewNop()
	errCall := errors.New("info failed")

	tests := []struct {
		name     string
		setup    func(client *mocks.MockInferenceServiceClient)
		wantErr  bool
		wantName string
	}{
		{
			name: "rpc error",
			setup: func(client *mocks.MockInferenceServiceClient) {
				client.EXPECT().
					GetModelInfo(gomock.Any(), gomock.Any()).
					Return(nil, errCall)
			},
			wantErr: true,
		},
		{
			name: "success",
			setup: func(client *mocks.MockInferenceServiceClient) {
				client.EXPECT().
					GetModelInfo(gomock.Any(), gomock.Any()).
					Return(&protoinferencev1.GetModelInfoResponse{
						ModelName: "chronos-2",
					}, nil)
			},
			wantErr:  false,
			wantName: "chronos-2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			client := mocks.NewMockInferenceServiceClient(ctrl)
			tt.setup(client)

			gw, err := New(GatewayParams{
				Logger: logger,
				Client: client,
			})
			if err != nil {
				t.Fatalf("unexpected New error: %v", err)
			}

			res, err := gw.GetModelInfo(context.Background())
			if (err != nil) != tt.wantErr {
				t.Fatalf("GetModelInfo() error = %v, wantErr = %v", err, tt.wantErr)
			}
			if !tt.wantErr && res.GetModelName() != tt.wantName {
				t.Fatalf("GetModelInfo() name = %q, want %q", res.GetModelName(), tt.wantName)
			}
		})
	}
}

