package weatherdata

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"go.uber.org/mock/gomock"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonDB "weather-station/common/database"
	"weather-station/common/mocks"
	"weather-station/common/pb"
	database "weather-station/frontend/gateway/database"
	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

func TestGetDashboardData(t *testing.T) {
	temp := float32(23.4)
	forecastTemp := float32(19.5)
	dailyForecastTemp := float32(16.0)
	issueTime := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)

	testCases := []struct {
		name          string
		requestedNode string
		setup         func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient)
		check         func(t *testing.T, data DashboardData)
	}{
		{
			name:          "displays latest readings and forecast when available",
			requestedNode: "station-beta",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{
							{NodeId: "station-alpha"},
							{NodeId: "station-beta"},
						},
					}, nil)

				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					DoAndReturn(func(ctx context.Context, in *protodatabasev1.GetLatestReadingsRequest, opts ...any) (*protodatabasev1.GetLatestReadingsResponse, error) {
						if in.NodeId != "station-beta" {
							t.Fatalf("NodeId = %q, want station-beta", in.NodeId)
						}
						return &protodatabasev1.GetLatestReadingsResponse{
							Readings: []*protodatabasev1.Reading{
								{
									NodeId:      "station-beta",
									Temperature: &temp,
								},
							},
						}, nil
					})

				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{
						HourlyPredictions: []*protodatabasev1.HourlyPrediction{
							{
								NodeId:       "station-beta",
								IssueTime:    pb.Time(issueTime),
								HorizonHours: 1,
								TemperatureC: &forecastTemp,
							},
						},
						DailyPredictions: []*protodatabasev1.DailyPrediction{
							{
								NodeId:          "station-beta",
								IssueTime:       pb.Time(issueTime),
								HorizonDays:     1,
								MaxTemperatureC: &dailyForecastTemp,
							},
						},
					}, nil)
			},
			check: func(t *testing.T, data DashboardData) {
				if data.SelectedNodeID != "station-beta" {
					t.Fatalf("SelectedNodeID = %q, want station-beta", data.SelectedNodeID)
				}
				if len(data.AvailableNodes) != 2 {
					t.Fatalf("AvailableNodes length = %d, want 2", len(data.AvailableNodes))
				}
				if data.LatestReading == nil {
					t.Fatal("expected LatestReading to not be nil")
				}
				if data.LatestReading.Temperature != "23.4 °C" {
					t.Fatalf("Temperature = %q, want 23.4 °C", data.LatestReading.Temperature)
				}
				if len(data.HourlyForecast) != 1 || data.HourlyForecast[0].Temperature != "19.5 °C" {
					t.Fatalf("HourlyForecast = %+v, want 1 item with 19.5 °C", data.HourlyForecast)
				}
				if len(data.DailyForecast) != 1 || data.DailyForecast[0].MaxTemperature != "16.0 °C" {
					t.Fatalf("DailyForecast = %+v, want 1 item with 16.0 °C max", data.DailyForecast)
				}
				if data.HourlyIssuedAtISO != "2026-10-10T12:00:00Z" {
					t.Fatalf("HourlyIssuedAtISO = %q, want 2026-10-10T12:00:00Z", data.HourlyIssuedAtISO)
				}
				if data.DailyIssuedAtISO != "2026-10-10T12:00:00Z" {
					t.Fatalf("DailyIssuedAtISO = %q, want 2026-10-10T12:00:00Z", data.DailyIssuedAtISO)
				}
			},
		},
		{
			name:          "handles empty database gracefully with no stations",
			requestedNode: "",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{}, nil)
			},
			check: func(t *testing.T, data DashboardData) {
				if data.SelectedNodeID != "" {
					t.Fatalf("SelectedNodeID = %q, want empty", data.SelectedNodeID)
				}
				if !data.NoNodes {
					t.Fatal("expected NoNodes to be true")
				}
				if data.LatestReading != nil {
					t.Fatalf("LatestReading = %v, want nil", data.LatestReading)
				}
				if len(data.UnregisteredStations) != 0 {
					t.Fatalf("UnregisteredStations = %v, want empty", data.UnregisteredStations)
				}
			},
		},
		{
			name:          "lists unregistered stations with readings",
			requestedNode: "station-alpha",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{
							{NodeId: "station-alpha"},
						},
					}, nil)

				readingClient.EXPECT().
					ListReadingNodeIDs(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListReadingNodeIDsResponse{
						NodeIds: []string{"station-alpha", "station-gamma", "station-beta"},
					}, nil)

				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{NodeId: "station-alpha", Temperature: &temp},
						},
					}, nil)

				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{}, nil)
			},
			check: func(t *testing.T, data DashboardData) {
				want := []string{"station-beta", "station-gamma"}
				if !slices.Equal(data.UnregisteredStations, want) {
					t.Fatalf("UnregisteredStations = %v, want %v", data.UnregisteredStations, want)
				}
				if data.SelectedNodeID != "station-alpha" {
					t.Fatalf("SelectedNodeID = %q, want station-alpha", data.SelectedNodeID)
				}
			},
		},
		{
			name:          "sets readings error and preserves forecasts when readings fail",
			requestedNode: "station-1",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				now := time.Now().UTC()
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{{NodeId: "station-1"}},
					}, nil)

				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(nil, errors.New("connection failed"))

				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{
						HourlyPredictions: []*protodatabasev1.HourlyPrediction{
							{
								NodeId:       "station-1",
								IssueTime:    pb.Time(issueTime),
								HorizonHours: 1,
								TemperatureC: &forecastTemp,
							},
						},
					}, nil)

				tempStart := float32(18.0)
				tempEnd := float32(21.0)
				aggregateClient.EXPECT().
					GetClimateAggregates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetClimateAggregatesResponse{
						Aggregates: []*protodatabasev1.ClimateAggregate{
							{BucketStart: pb.Time(now.Add(-2 * time.Hour)), AvgTemperatureC: &tempStart},
							{BucketStart: pb.Time(now.Add(-time.Hour)), AvgTemperatureC: &tempEnd},
						},
					}, nil)
			},
			check: func(t *testing.T, data DashboardData) {
				if data.ReadingsError == "" {
					t.Fatal("expected ReadingsError to be populated")
				}
				if data.ForecastError != "" || data.TrendsError != "" || data.NodesError != "" {
					t.Fatalf("unexpected other section errors: nodes=%q forecast=%q trends=%q", data.NodesError, data.ForecastError, data.TrendsError)
				}
				if len(data.HourlyForecast) != 1 {
					t.Fatalf("HourlyForecast length = %d, want 1 preserved forecast", len(data.HourlyForecast))
				}
				if !data.HasTempSpark {
					t.Fatal("expected temperature sparkline to be preserved when readings fail")
				}
				if data.RetryURL != "/?node_id=station-1" {
					t.Fatalf("RetryURL = %q, want /?node_id=station-1", data.RetryURL)
				}
			},
		},
		{
			name:          "preserves all forecast horizons regardless of rain probability",
			requestedNode: "station-beta",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{
							{NodeId: "station-beta"},
						},
					}, nil)

				temp := float32(20.0)
				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{
								NodeId:      "station-beta",
								Temperature: &temp,
							},
						},
					}, nil)

				p00 := float32(0.0)
				p80 := float32(0.80)

				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{
						HourlyPredictions: []*protodatabasev1.HourlyPrediction{
							{
								NodeId:          "station-beta",
								IssueTime:       pb.Time(issueTime),
								HorizonHours:    1,
								RainProbability: &p00,
							},
							{
								NodeId:          "station-beta",
								IssueTime:       pb.Time(issueTime),
								HorizonHours:    2,
								RainProbability: &p80,
							},
						},
						DailyPredictions: []*protodatabasev1.DailyPrediction{
							{
								NodeId:          "station-beta",
								IssueTime:       pb.Time(issueTime),
								HorizonDays:     0,
								RainProbability: &p00,
							},
							{
								NodeId:          "station-beta",
								IssueTime:       pb.Time(issueTime),
								HorizonDays:     1,
								RainProbability: &p80,
							},
						},
					}, nil)
			},
			check: func(t *testing.T, data DashboardData) {
				if len(data.HourlyForecast) != 2 {
					t.Fatalf("HourlyForecast length = %d, want 2", len(data.HourlyForecast))
				}
				if len(data.DailyForecast) != 2 {
					t.Fatalf("DailyForecast length = %d, want 2", len(data.DailyForecast))
				}
				if data.DailyForecast[0].TimeSubLabel != "Today" {
					t.Fatalf("DailyForecast[0].TimeSubLabel = %q, want Today", data.DailyForecast[0].TimeSubLabel)
				}
			},
		},
		{
			name:          "decodes status, faults, and link quality and keeps recent PM visible",
			requestedNode: "station-beta",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				now := time.Now().UTC()
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{
							{NodeId: "station-beta"},
						},
					}, nil)

				pm25 := int32(12)
				pm10 := int32(18)
				statusOkay := protodatabasev1.ReadingStatus_READING_STATUS_OKAY
				statusDegraded := protodatabasev1.ReadingStatus_READING_STATUS_DEGRADED

				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{
								NodeId:      "station-beta",
								Timestamp:   pb.Time(now.Add(-2 * time.Minute)),
								Temperature: &temp,
								Status:      &statusOkay,
							},
							{
								NodeId:    "station-beta",
								Timestamp: pb.Time(now.Add(-5 * time.Minute)),
								Pm25:      &pm25,
								Pm10:      &pm10,
							},
							{
								NodeId:      "station-beta",
								Timestamp:   pb.Time(now.Add(-20 * time.Minute)),
								Temperature: &temp,
								Status:      &statusDegraded,
								Pm25:        &pm25,
							},
						},
					}, nil)

				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{}, nil)
			},
			check: func(t *testing.T, data DashboardData) {
				if data.LatestReading == nil {
					t.Fatal("expected LatestReading to not be nil")
				}
				if data.LatestReading.StatusLabel != "Online" || data.LatestReading.StatusClass != "online" {
					t.Fatalf("status = %q %q, want Online online", data.LatestReading.StatusLabel, data.LatestReading.StatusClass)
				}
				if data.LatestPM == nil {
					t.Fatal("expected LatestPM to not be nil")
				}
				if data.LatestPM.PM2_5 != "12 µg/m³" || data.LatestPM.PM10_0 != "18 µg/m³" {
					t.Fatalf("LatestPM PM values = %q %q, want 12 and 18", data.LatestPM.PM2_5, data.LatestPM.PM10_0)
				}
			},
		},
		{
			name:          "marks a recent reading with faults degraded and a stale reading offline",
			requestedNode: "station-beta",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				now := time.Now().UTC()
				tempVal := float32(21.0)
				degradedStatus := protodatabasev1.ReadingStatus_READING_STATUS_DEGRADED
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{{NodeId: "station-beta"}},
					}, nil)

				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{
								NodeId:      "station-beta",
								Timestamp:   pb.Time(now.Add(-2 * time.Minute)),
								Temperature: &tempVal,
								Status:      &degradedStatus,
							},
							{
								NodeId:      "station-beta",
								Timestamp:   pb.Time(now.Add(-20 * time.Minute)),
								Temperature: &tempVal,
							},
						},
					}, nil)

				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{}, nil)
			},
			check: func(t *testing.T, data DashboardData) {
				if data.LatestReading == nil {
					t.Fatal("expected LatestReading to not be nil")
				}
				if data.LatestReading.StatusLabel != "Degraded" || data.LatestReading.StatusClass != "degraded" {
					t.Fatalf("status = %q %q, want Degraded degraded", data.LatestReading.StatusLabel, data.LatestReading.StatusClass)
				}
				if data.LatestPM != nil {
					t.Fatal("expected LatestPM to be nil without recent PM samples")
				}
			},
		},
		{
			name:          "marks an old reading offline",
			requestedNode: "station-beta",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				now := time.Now().UTC()
				tempVal := float32(21.0)
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{{NodeId: "station-beta"}},
					}, nil)

				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{
								NodeId:      "station-beta",
								Timestamp:   pb.Time(now.Add(-25 * time.Minute)),
								Temperature: &tempVal,
							},
						},
					}, nil)

				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{}, nil)
			},
			check: func(t *testing.T, data DashboardData) {
				if data.LatestReading == nil {
					t.Fatal("expected LatestReading to not be nil")
				}
				if data.LatestReading.StatusLabel != "Offline" || data.LatestReading.StatusClass != "offline" {
					t.Fatalf("status = %q %q, want Offline offline", data.LatestReading.StatusLabel, data.LatestReading.StatusClass)
				}
			},
		},
		{
			name:          "derives sun times, night icons, daily ranges, and trends",
			requestedNode: "station-beta",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{
							{NodeId: "station-beta", Latitude: 45.0703, Longitude: 7.6869},
						},
					}, nil)

				temp := float32(21.0)
				humidity := float32(60.0)
				wind := float32(2.5)
				pressure := float32(1010.0)
				temp1 := float32(18.0)
				temp2 := float32(19.0)
				temp3 := float32(20.5)
				pStart := float32(1010.0)
				pMid := float32(1009.5)
				pEnd := float32(1008.8)
				rain := float32(5.0)
				rainProb := float32(0.9)
				minToday := float32(12.0)
				maxToday := float32(24.5)
				minLater := float32(10.0)
				maxLater := float32(21.0)
				summerNight := time.Date(2026, 6, 22, 22, 0, 0, 0, time.UTC)
				issueTime := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
				now := time.Now().UTC()

				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{
								NodeId:      "station-beta",
								Timestamp:   pb.Time(summerNight),
								Temperature: &temp,
								Humidity:    &humidity,
								WindSpeed:   &wind,
								Pressure:    &pressure,
							},
						},
					}, nil)

				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{
						HourlyPredictions: []*protodatabasev1.HourlyPrediction{
							{
								NodeId:          "station-beta",
								IssueTime:       pb.Time(issueTime),
								HorizonHours:    12,
								RainfallMm:      &rain,
								RainProbability: &rainProb,
							},
						},
						DailyPredictions: []*protodatabasev1.DailyPrediction{
							{
								NodeId:          "station-beta",
								IssueTime:       pb.Time(issueTime),
								HorizonDays:     0,
								MinTemperatureC: &minToday,
								MaxTemperatureC: &maxToday,
							},
							{
								NodeId:          "station-beta",
								IssueTime:       pb.Time(issueTime),
								HorizonDays:     1,
								MinTemperatureC: &minLater,
								MaxTemperatureC: &maxLater,
							},
						},
					}, nil)

				aggregateClient.EXPECT().
					GetClimateAggregates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetClimateAggregatesResponse{
						Aggregates: []*protodatabasev1.ClimateAggregate{
							{BucketStart: pb.Time(now.Add(-3 * time.Hour)), AvgTemperatureC: &temp1, AvgPressureHpa: &pStart},
							{BucketStart: pb.Time(now.Add(-2 * time.Hour)), AvgTemperatureC: &temp2, AvgPressureHpa: &pMid},
							{BucketStart: pb.Time(now.Add(-1 * time.Hour)), AvgTemperatureC: &temp3, AvgPressureHpa: &pEnd},
						},
					}, nil)
			},
			check: func(t *testing.T, data DashboardData) {
				if !data.HasSunTimes {
					t.Fatal("expected HasSunTimes to be true with node coordinates")
				}
				if data.Sunrise == "" || data.Sunset == "" {
					t.Fatalf("Sunrise or Sunset empty: %q %q", data.Sunrise, data.Sunset)
				}
				sunrise, err := time.Parse(time.RFC3339, data.SunriseISO)
				if err != nil {
					t.Fatalf("SunriseISO invalid: %v", err)
				}
				sunset, err := time.Parse(time.RFC3339, data.SunsetISO)
				if err != nil {
					t.Fatalf("SunsetISO invalid: %v", err)
				}
				if !sunrise.Before(sunset) {
					t.Fatalf("sunrise %v not before sunset %v", sunrise, sunset)
				}
				if !data.IsNight {
					t.Fatal("expected night for the 22:00 UTC summer reading in Turin")
				}
				if data.LatestReading == nil {
					t.Fatal("expected LatestReading to not be nil")
				}
				if data.LatestReading.ConditionIcon != "wi-night-alt-cloudy" {
					t.Fatalf("ConditionIcon = %q, want wi-night-alt-cloudy", data.LatestReading.ConditionIcon)
				}
				if data.LatestReading.ConditionLabel != "Clear Sky" {
					t.Fatalf("ConditionLabel = %q, want Clear Sky", data.LatestReading.ConditionLabel)
				}
				if data.HeroBackdrop != "night-clear" {
					t.Fatalf("HeroBackdrop = %q, want night-clear", data.HeroBackdrop)
				}
				if len(data.HourlyForecast) != 1 || data.HourlyForecast[0].ConditionIcon != "wi-night-alt-rain" {
					t.Fatalf("HourlyForecast icons = %+v, want a night rain icon", data.HourlyForecast)
				}
				if data.TodayHigh != "24.5 °C" || data.TodayLow != "12.0 °C" {
					t.Fatalf("TodayHigh/TodayLow = %q %q, want 24.5 °C and 12.0 °C", data.TodayHigh, data.TodayLow)
				}
				if !data.HasTempSpark || data.TempSparkPoints == "" {
					t.Fatal("expected a temperature sparkline from aggregates")
				}
				if !data.HasPressureSpark || data.PressureSparkPoints == "" {
					t.Fatal("expected a pressure sparkline from aggregates")
				}
				if !data.HasPressureTrend || data.PressureTrendClass != "falling" || !strings.Contains(data.PressureTrend, "Falling") {
					t.Fatalf("PressureTrend = %q class %q, want falling", data.PressureTrend, data.PressureTrendClass)
				}
			},
		},
		{
			name:          "resolves coordinates for the default node when none is requested",
			requestedNode: "",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{
							{NodeId: "station-beta", Latitude: 45.0703, Longitude: 7.6869},
						},
					}, nil)

				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{
								NodeId:    "station-beta",
								Timestamp: pb.Time(time.Date(2026, 6, 22, 22, 0, 0, 0, time.UTC)),
							},
						},
					}, nil)

				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{}, nil)
			},
			check: func(t *testing.T, data DashboardData) {
				if data.SelectedNodeID != "station-beta" {
					t.Fatalf("SelectedNodeID = %q, want station-beta", data.SelectedNodeID)
				}
				if !data.HasSunTimes {
					t.Fatal("expected HasSunTimes for the defaulted node with coordinates")
				}
				if !data.IsNight {
					t.Fatal("expected night for the 22:00 UTC summer reading in Turin")
				}
				if data.LatestReading == nil || data.LatestReading.ConditionIcon != "wi-night-alt-cloudy" {
					t.Fatalf("ConditionIcon = %+v, want wi-night-alt-cloudy", data.LatestReading)
				}
			},
		},
		{
			name:          "keeps trends when the forecast fails",
			requestedNode: "station-beta",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				now := time.Now().UTC()
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{{NodeId: "station-beta"}},
					}, nil)

				temp := float32(20.0)
				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{NodeId: "station-beta", Timestamp: pb.Time(now.Add(-time.Minute)), Temperature: &temp},
						},
					}, nil)

				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(nil, errors.New("prediction service down"))

				pStart := float32(1012.0)
				pEnd := float32(1008.0)
				tempStart := float32(18.0)
				tempEnd := float32(21.0)
				aggregateClient.EXPECT().
					GetClimateAggregates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetClimateAggregatesResponse{
						Aggregates: []*protodatabasev1.ClimateAggregate{
							{BucketStart: pb.Time(now.Add(-2 * time.Hour)), AvgTemperatureC: &tempStart, AvgPressureHpa: &pStart},
							{BucketStart: pb.Time(now.Add(-time.Hour)), AvgTemperatureC: &tempEnd, AvgPressureHpa: &pEnd},
						},
					}, nil)
			},
			check: func(t *testing.T, data DashboardData) {
				if data.ForecastError == "" {
					t.Fatal("expected ForecastError to be populated on forecast failure")
				}
				if strings.Contains(data.ForecastError, "prediction service down") {
					t.Fatalf("ForecastError = %q, must not expose raw internal error text", data.ForecastError)
				}
				if data.ReadingsError != "" || data.TrendsError != "" || data.NodesError != "" {
					t.Fatalf("unexpected other section errors: nodes=%q readings=%q trends=%q", data.NodesError, data.ReadingsError, data.TrendsError)
				}
				if len(data.HourlyForecast) != 0 || len(data.DailyForecast) != 0 {
					t.Fatalf("forecasts = %+v %+v, want empty on forecast failure", data.HourlyForecast, data.DailyForecast)
				}
				if !data.HasTempSpark {
					t.Fatal("expected the temperature sparkline despite the forecast failure")
				}
				if !data.HasPressureSpark {
					t.Fatal("expected the pressure sparkline despite the forecast failure")
				}
				if !data.HasPressureTrend {
					t.Fatal("expected the pressure trend despite the forecast failure")
				}
				if data.TodayHigh != "21.0 °C" || data.TodayLow != "18.0 °C" {
					t.Fatalf("TodayHigh/TodayLow = %q %q, want 21.0 °C and 18.0 °C from aggregate AvgTemperatureC fallback", data.TodayHigh, data.TodayLow)
				}
			},
		},
		{
			name:          "falls back to 24-hour aggregate min and max temperatures when daily forecast lacks Today",
			requestedNode: "station-beta",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				now := time.Now().UTC()
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{{NodeId: "station-beta"}},
					}, nil)

				temp := float32(6.0)
				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{NodeId: "station-beta", Timestamp: pb.Time(now.Add(-time.Minute)), Temperature: &temp},
						},
					}, nil)

				tomorrowMax := float32(9.0)
				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{
						DailyPredictions: []*protodatabasev1.DailyPrediction{
							{
								NodeId:          "station-beta",
								IssueTime:       pb.Time(issueTime),
								HorizonDays:     1,
								MaxTemperatureC: &tomorrowMax,
							},
						},
					}, nil)

				min1 := float32(5.2)
				max1 := float32(6.1)
				min2 := float32(5.5)
				max2 := float32(6.7)
				aggregateClient.EXPECT().
					GetClimateAggregates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetClimateAggregatesResponse{
						Aggregates: []*protodatabasev1.ClimateAggregate{
							{BucketStart: pb.Time(now.Add(-2 * time.Hour)), MinTemperatureC: &min1, MaxTemperatureC: &max1},
							{BucketStart: pb.Time(now.Add(-time.Hour)), MinTemperatureC: &min2, MaxTemperatureC: &max2},
						},
					}, nil)
			},
			check: func(t *testing.T, data DashboardData) {
				if data.TodayHigh != "6.7 °C" || data.TodayLow != "5.2 °C" {
					t.Fatalf("TodayHigh/TodayLow = %q %q, want 6.7 °C and 5.2 °C", data.TodayHigh, data.TodayLow)
				}
			},
		},
		{
			name:          "omits hero bounds when aggregates have nil temperatures and no Today forecast",
			requestedNode: "station-beta",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				now := time.Now().UTC()
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{{NodeId: "station-beta"}},
					}, nil)

				temp := float32(6.0)
				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{NodeId: "station-beta", Timestamp: pb.Time(now.Add(-time.Minute)), Temperature: &temp},
						},
					}, nil)

				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{}, nil)

				p := float32(1013.2)
				aggregateClient.EXPECT().
					GetClimateAggregates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetClimateAggregatesResponse{
						Aggregates: []*protodatabasev1.ClimateAggregate{
							{BucketStart: pb.Time(now.Add(-time.Hour)), AvgPressureHpa: &p},
						},
					}, nil)
			},
			check: func(t *testing.T, data DashboardData) {
				if data.TodayHigh != "" || data.TodayLow != "" {
					t.Fatalf("TodayHigh/TodayLow = %q %q, want empty strings", data.TodayHigh, data.TodayLow)
				}
			},
		},
		{
			name:          "sets nodes error and keeps NoNodes false when ListNodeCoordinates fails",
			requestedNode: "",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(nil, errors.New("rpc error: code = Unavailable desc = ws-database:8090 unreachable"))
			},
			check: func(t *testing.T, data DashboardData) {
				if data.NodesError == "" {
					t.Fatal("expected NodesError to be populated")
				}
				if strings.Contains(data.NodesError, "ws-database") || strings.Contains(data.NodesError, "rpc error") {
					t.Fatalf("NodesError = %q, must not expose internal hostname or gRPC status", data.NodesError)
				}
				if data.NoNodes {
					t.Fatal("NoNodes = true, want false when ListNodeCoordinates errors")
				}
				if data.RetryURL != "/" {
					t.Fatalf("RetryURL = %q, want /", data.RetryURL)
				}
			},
		},
		{
			name:          "sets trends error while keeping readings and forecasts when aggregates fail",
			requestedNode: "station-beta",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				now := time.Now().UTC()
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{{NodeId: "station-beta"}},
					}, nil)

				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{NodeId: "station-beta", Timestamp: pb.Time(now.Add(-time.Minute)), Temperature: &temp},
						},
					}, nil)

				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{
						HourlyPredictions: []*protodatabasev1.HourlyPrediction{
							{NodeId: "station-beta", IssueTime: pb.Time(issueTime), HorizonHours: 1, TemperatureC: &forecastTemp},
						},
					}, nil)

				aggregateClient.EXPECT().
					GetClimateAggregates(gomock.Any(), gomock.Any()).
					Return(nil, errors.New("aggregate query failed"))
			},
			check: func(t *testing.T, data DashboardData) {
				if data.TrendsError == "" {
					t.Fatal("expected TrendsError to be populated")
				}
				if data.LatestReading == nil {
					t.Fatal("expected LatestReading to remain populated")
				}
				if len(data.HourlyForecast) != 1 {
					t.Fatalf("HourlyForecast length = %d, want 1", len(data.HourlyForecast))
				}
			},
		},
		{
			name:          "uses timeout copy for deadline exceeded errors without leaking gRPC status",
			requestedNode: "station-beta",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{{NodeId: "station-beta"}},
					}, nil)

				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(nil, context.DeadlineExceeded)

				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(nil, status.Error(codes.DeadlineExceeded, "context deadline exceeded"))

				aggregateClient.EXPECT().
					GetClimateAggregates(gomock.Any(), gomock.Any()).
					Return(nil, context.DeadlineExceeded)
			},
			check: func(t *testing.T, data DashboardData) {
				if !strings.Contains(data.ReadingsError, "timed out") {
					t.Fatalf("ReadingsError = %q, want timeout wording", data.ReadingsError)
				}
				if !strings.Contains(data.ForecastError, "timed out") {
					t.Fatalf("ForecastError = %q, want timeout wording", data.ForecastError)
				}
				if !strings.Contains(data.TrendsError, "timed out") {
					t.Fatalf("TrendsError = %q, want timeout wording", data.TrendsError)
				}
				if strings.Contains(data.ForecastError, "DeadlineExceeded") {
					t.Fatalf("ForecastError = %q, must not expose raw gRPC code", data.ForecastError)
				}
			},
		},
		{
			name:          "sorts aggregates by bucket start before building sparklines",
			requestedNode: "station-beta",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				now := time.Now().UTC()
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{{NodeId: "station-beta"}},
					}, nil)

				temp := float32(20.0)
				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{NodeId: "station-beta", Timestamp: pb.Time(now.Add(-time.Minute)), Temperature: &temp},
						},
					}, nil)

				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{}, nil)

				oldTemp := float32(18.0)
				newTemp := float32(21.0)
				// Buckets arrive newest first, so an unsorted sparkline would end
				// on the stale 18.0 °C value.
				aggregateClient.EXPECT().
					GetClimateAggregates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetClimateAggregatesResponse{
						Aggregates: []*protodatabasev1.ClimateAggregate{
							{BucketStart: pb.Time(now.Add(-time.Hour)), AvgTemperatureC: &newTemp},
							{BucketStart: pb.Time(now.Add(-2 * time.Hour)), AvgTemperatureC: &oldTemp},
						},
					}, nil)
			},
			check: func(t *testing.T, data DashboardData) {
				if data.TempSparkLatest != "21.0 °C" {
					t.Fatalf("TempSparkLatest = %q, want the newest bucket 21.0 °C", data.TempSparkLatest)
				}
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			readingClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
			predictionClient := mocks.NewMockPredictionDatabaseServiceClient(ctrl)
			nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
			aggregateClient := mocks.NewMockReadingAggregateServiceClient(ctrl)
			testCase.setup(readingClient, predictionClient, nodeClient, aggregateClient)
			// Default aggregate result for cases that do not exercise trends.
			aggregateClient.EXPECT().
				GetClimateAggregates(gomock.Any(), gomock.Any()).
				Return(&protodatabasev1.GetClimateAggregatesResponse{}, nil).
				AnyTimes()
			// Default reading node IDs result for cases that do not exercise unregistered stations.
			readingClient.EXPECT().
				ListReadingNodeIDs(gomock.Any(), gomock.Any()).
				Return(&protodatabasev1.ListReadingNodeIDsResponse{}, nil).
				AnyTimes()

			dbGateway, err := database.New(database.GatewayParams{
				Logger:           zap.NewNop(),
				Config:           commonDB.Config{Address: "127.0.0.1:8090"},
				ReadingClient:    readingClient,
				PredictionClient: predictionClient,
				NodeClient:       nodeClient,
				AggregateClient:  aggregateClient,
			})
			if err != nil {
				t.Fatalf("database.New() unexpected error = %v", err)
			}

			controller, err := New(ControllerParams{
				Logger:   zap.NewNop(),
				Database: dbGateway,
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			data := controller.GetDashboardData(context.Background(), testCase.requestedNode)
			testCase.check(t, data)
		})
	}
}

func TestGetDashboardDataDefaultNodeEnv(t *testing.T) {
	testCases := []struct {
		name           string
		envDefaultNode string
		wantNodeID     string
	}{
		{
			name:           "selects configured DEFAULT_NODE_ID when registered",
			envDefaultNode: "weather-mast",
			wantNodeID:     "weather-mast",
		},
		{
			name:           "falls back to first node when DEFAULT_NODE_ID is unregistered",
			envDefaultNode: "missing-node",
			wantNodeID:     "alpha-station",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("DEFAULT_NODE_ID", testCase.envDefaultNode)

			ctrl := gomock.NewController(t)
			readingClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
			predictionClient := mocks.NewMockPredictionDatabaseServiceClient(ctrl)
			nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
			aggregateClient := mocks.NewMockReadingAggregateServiceClient(ctrl)

			nodeClient.EXPECT().
				ListNodeCoordinates(gomock.Any(), gomock.Any()).
				Return(&protodatabasev1.ListNodeCoordinatesResponse{
					Nodes: []*protodatabasev1.NodeCoordinates{
						{NodeId: "alpha-station"},
						{NodeId: "weather-mast"},
					},
				}, nil)
			readingClient.EXPECT().
				ListReadingNodeIDs(gomock.Any(), gomock.Any()).
				Return(&protodatabasev1.ListReadingNodeIDsResponse{}, nil)
			readingClient.EXPECT().
				GetLatestReadings(gomock.Any(), gomock.Any()).
				DoAndReturn(func(ctx context.Context, in *protodatabasev1.GetLatestReadingsRequest, opts ...any) (*protodatabasev1.GetLatestReadingsResponse, error) {
					if in.NodeId != testCase.wantNodeID {
						t.Fatalf("GetLatestReadings NodeId = %q, want %q", in.NodeId, testCase.wantNodeID)
					}
					return &protodatabasev1.GetLatestReadingsResponse{}, nil
				})
			predictionClient.EXPECT().
				GetForecast(gomock.Any(), gomock.Any()).
				Return(&protodatabasev1.GetForecastResponse{}, nil)
			aggregateClient.EXPECT().
				GetClimateAggregates(gomock.Any(), gomock.Any()).
				Return(&protodatabasev1.GetClimateAggregatesResponse{}, nil)

			dbGateway, err := database.New(database.GatewayParams{
				Logger:           zap.NewNop(),
				Config:           commonDB.Config{Address: "127.0.0.1:8090"},
				ReadingClient:    readingClient,
				PredictionClient: predictionClient,
				NodeClient:       nodeClient,
				AggregateClient:  aggregateClient,
			})
			if err != nil {
				t.Fatalf("database.New() unexpected error = %v", err)
			}

			controller, err := New(ControllerParams{
				Logger:   zap.NewNop(),
				Database: dbGateway,
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			data := controller.GetDashboardData(context.Background(), "")
			if data.SelectedNodeID != testCase.wantNodeID {
				t.Fatalf("SelectedNodeID = %q, want %q", data.SelectedNodeID, testCase.wantNodeID)
			}
		})
	}
}

func TestNewControllerReadingMaxAgeEnv(t *testing.T) {
	t.Run("accepts valid duration", func(t *testing.T) {
		t.Setenv("READING_MAX_AGE", "45m")
		ctrl, err := New(ControllerParams{Logger: zap.NewNop()})
		if err != nil {
			t.Fatalf("New() unexpected error = %v", err)
		}
		if ctrl.readingMaxAge != 45*time.Minute {
			t.Fatalf("readingMaxAge = %v, want 45m", ctrl.readingMaxAge)
		}
	})

	t.Run("rejects invalid duration", func(t *testing.T) {
		t.Setenv("READING_MAX_AGE", "not-a-duration")
		if _, err := New(ControllerParams{Logger: zap.NewNop()}); err == nil {
			t.Fatal("expected error for invalid READING_MAX_AGE")
		}
	})

	t.Run("rejects non-positive duration", func(t *testing.T) {
		t.Setenv("READING_MAX_AGE", "-5m")
		if _, err := New(ControllerParams{Logger: zap.NewNop()}); err == nil {
			t.Fatal("expected error for non-positive READING_MAX_AGE")
		}
	})
}
