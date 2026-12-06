package grpc

import (
	"context"
	"errors"
	"testing"

	mockgrpc "weather-station/common/mocks"

	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/health/grpc_health_v1"
)

func TestHealthChecker(t *testing.T) {
	testCases := []struct {
		name      string
		status    grpc_health_v1.HealthCheckResponse_ServingStatus
		checkErr  error
		wantError bool
	}{
		{
			name:      "serving passes",
			status:    grpc_health_v1.HealthCheckResponse_SERVING,
			wantError: false,
		},
		{
			name:      "not serving fails",
			status:    grpc_health_v1.HealthCheckResponse_NOT_SERVING,
			wantError: true,
		},
		{
			name:      "health rpc error fails",
			checkErr:  errors.New("unreachable"),
			wantError: true,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			healthClient := mockgrpc.NewMockHealthClient(ctrl)
			healthClient.EXPECT().
				Check(gomock.Any(), &grpc_health_v1.HealthCheckRequest{Service: "ready"}).
				Return(&grpc_health_v1.HealthCheckResponse{Status: testCase.status}, testCase.checkErr)

			checker, err := NewHealthChecker("database", healthClient)
			if err != nil {
				t.Fatalf("NewHealthChecker() unexpected error = %v", err)
			}
			if checker.Name() != "database" {
				t.Fatalf("Name() = %q, want %q", checker.Name(), "database")
			}
			err = checker.Check(context.Background())
			if testCase.wantError && err == nil {
				t.Fatal("Check() want error, got nil")
			}
			if !testCase.wantError && err != nil {
				t.Fatalf("Check() unexpected error = %v", err)
			}
		})
	}
}

func TestNewHealthCheckerRequiresClient(t *testing.T) {
	_, err := NewHealthChecker("database", nil)
	if !errors.Is(err, ErrNoHealthClient) {
		t.Fatalf("NewHealthChecker() error = %v, want %v", err, ErrNoHealthClient)
	}
}
