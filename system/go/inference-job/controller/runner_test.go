package controller

import (
	"errors"
	"testing"
	"time"

	"weather-station/inference-job/internal/mocks"

	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/mock/gomock"
	"go.uber.org/zap"
)

func TestRunInferenceJobSuccess(t *testing.T) {
	ctrl := gomock.NewController(t)
	runner := mocks.NewMockForecastRunner(ctrl)
	runner.EXPECT().RunHourlyForecast(gomock.Any(), int32(24)).Return(nil)
	runner.EXPECT().RunDailyForecast(gomock.Any(), int32(10)).Return(nil)
	logger := zap.NewNop()

	app := fxtest.New(
		t,
		fx.Provide(func() ForecastRunner { return runner }),
		fx.Provide(func() *zap.Logger { return logger }),
		fx.Invoke(func(lc fx.Lifecycle, s fx.Shutdowner, r ForecastRunner, l *zap.Logger) {
			runInferenceJob(lc, s, r, l)
		}),
	)

	app.RequireStart()
	defer app.RequireStop()

	select {
	case wait := <-app.Wait():
		if wait.ExitCode != 0 {
			t.Fatalf("expected exit code 0, got %d", wait.ExitCode)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for app shutdown")
	}
}

func TestRunInferenceJobFailure(t *testing.T) {
	ctrl := gomock.NewController(t)
	runner := mocks.NewMockForecastRunner(ctrl)
	runner.EXPECT().RunHourlyForecast(gomock.Any(), int32(24)).Return(errors.New("hourly failed"))
	runner.EXPECT().RunDailyForecast(gomock.Any(), int32(10)).Return(nil)
	logger := zap.NewNop()

	app := fxtest.New(
		t,
		fx.Provide(func() ForecastRunner { return runner }),
		fx.Provide(func() *zap.Logger { return logger }),
		fx.Invoke(func(lc fx.Lifecycle, s fx.Shutdowner, r ForecastRunner, l *zap.Logger) {
			runInferenceJob(lc, s, r, l)
		}),
	)

	app.RequireStart()
	defer app.RequireStop()

	select {
	case wait := <-app.Wait():
		if wait.ExitCode != 1 {
			t.Fatalf("expected exit code 1, got %d", wait.ExitCode)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for app shutdown")
	}
}
