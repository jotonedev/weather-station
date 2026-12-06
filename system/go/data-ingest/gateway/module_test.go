package gateway

import (
	"testing"

	"weather-station/common/health"
	"weather-station/common/mocks"

	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/mock/gomock"
	"go.uber.org/zap"
	"google.golang.org/grpc/health/grpc_health_v1"

	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

// TestModuleResolvesDatabaseChecker verifies the module wires a working
// database readiness checker from the gateway health client.
func TestModuleResolvesDatabaseChecker(t *testing.T) {
	ctrl := gomock.NewController(t)
	readingClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
	healthClient := mocks.NewMockHealthClient(ctrl)
	healthClient.EXPECT().
		Check(gomock.Any(), &grpc_health_v1.HealthCheckRequest{Service: "ready"}).
		Return(&grpc_health_v1.HealthCheckResponse{Status: grpc_health_v1.HealthCheckResponse_SERVING}, nil).AnyTimes()

	app := fxtest.New(t,
		fx.Provide(
			func() *zap.Logger { return zap.NewNop() },
			func() protodatabasev1.ReadingDatabaseServiceClient { return readingClient },
			func() grpc_health_v1.HealthClient { return healthClient },
		),
		Module,
		fx.Invoke(fx.Annotate(checkReadinessCheckers, fx.ParamTags(`group:"readiness-checkers"`))),
	)

	app.RequireStart()
	defer app.RequireStop()
}

// checkReadinessCheckers validates the readiness checker group resolved by the module.
func checkReadinessCheckers(checkers []health.Checker) {
	if len(checkers) != 1 {
		panic("expected exactly one readiness checker")
	}
	if checkers[0].Name() != "database" {
		panic("expected the database readiness checker")
	}
}
