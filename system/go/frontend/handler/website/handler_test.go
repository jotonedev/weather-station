package website

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/mock/gomock"
	"go.uber.org/zap"

	commonDB "weather-station/common/database"
	"weather-station/common/mocks"
	"weather-station/common/pb"
	homepage "weather-station/frontend/controller/homepage"
	"weather-station/frontend/controller/weatherdata"
	database "weather-station/frontend/gateway/database"
	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

func TestWebsiteHandlerServeHTTP(t *testing.T) {
	testCases := []struct {
		name            string
		method          string
		url             string
		setup           func(client *mocks.MockReadingDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient)
		wantStatusCode  int
		wantContains    string
		wantContainsAll []string
		wantNotContains string
	}{
		{
			name:   "success serving homepage on GET",
			method: http.MethodGet,
			url:    "/",
			setup: func(client *mocks.MockReadingDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient) {
				temp := float32(20.0)
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{
							{NodeId: "station-omega"},
						},
					}, nil)
				client.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{NodeId: "station-omega", Temperature: &temp},
						},
					}, nil)
			},
			wantStatusCode:  http.StatusOK,
			wantContains:    "Weather Station",
			wantNotContains: `id="node_id"`,
		},
		{
			name:   "shows station selector without duplicate subtitle when multiple stations exist",
			method: http.MethodGet,
			url:    "/?node_id=station-beta",
			setup: func(client *mocks.MockReadingDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient) {
				temp := float32(20.0)
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{
							{NodeId: "station-alpha"},
							{NodeId: "station-beta"},
						},
					}, nil)
				client.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{NodeId: "station-beta", Temperature: &temp},
						},
					}, nil)
			},
			wantStatusCode:  http.StatusOK,
			wantContainsAll: []string{`id="node_id"`, "station-alpha", "station-beta"},
			wantNotContains: "station-subtitle",
		},
		{
			name:   "success querying specific station via node_id query param",
			method: http.MethodGet,
			url:    "/?node_id=station-omega",
			setup: func(client *mocks.MockReadingDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient) {
				temp := float32(20.0)
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{}, nil)
				client.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					DoAndReturn(func(ctx context.Context, in *protodatabasev1.GetLatestReadingsRequest, opts ...any) (*protodatabasev1.GetLatestReadingsResponse, error) {
						if in.NodeId != "station-omega" {
							t.Fatalf("GetLatestReadings NodeId = %q, want station-omega", in.NodeId)
						}
						return &protodatabasev1.GetLatestReadingsResponse{
							Readings: []*protodatabasev1.Reading{
								{NodeId: in.NodeId, Temperature: &temp},
							},
						}, nil
					})
			},
			wantStatusCode: http.StatusOK,
			wantContains:   "20.0 °C",
		},
		{
			name:   "omits status badge when station is online",
			method: http.MethodGet,
			url:    "/",
			setup: func(client *mocks.MockReadingDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient) {
				temp := float32(20.0)
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{
							{NodeId: "station-omega"},
						},
					}, nil)
				client.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{
								NodeId:      "station-omega",
								Timestamp:   pb.Time(time.Now().UTC().Add(-1 * time.Minute)),
								Temperature: &temp,
							},
						},
					}, nil)
			},
			wantStatusCode:  http.StatusOK,
			wantContains:    "20.0 °C",
			wantNotContains: "status-badge",
		},
		{
			name:   "renders status badge when station is offline",
			method: http.MethodGet,
			url:    "/",
			setup: func(client *mocks.MockReadingDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient) {
				temp := float32(20.0)
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{
							{NodeId: "station-omega"},
						},
					}, nil)
				client.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{
								NodeId:      "station-omega",
								Timestamp:   pb.Time(time.Now().UTC().Add(-20 * time.Minute)),
								Temperature: &temp,
							},
						},
					}, nil)
			},
			wantStatusCode: http.StatusOK,
			wantContains:   "status-badge status-offline",
		},
		{
			name:   "renders visually-hidden sunrise and sunset labels when sun times exist",
			method: http.MethodGet,
			url:    "/",
			setup: func(client *mocks.MockReadingDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient) {
				temp := float32(20.0)
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{
							{NodeId: "station-omega", Latitude: 45.0703, Longitude: 7.6869},
						},
					}, nil)
				client.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{
								NodeId:      "station-omega",
								Timestamp:   pb.Time(time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)),
								Temperature: &temp,
							},
						},
					}, nil)
			},
			wantStatusCode: http.StatusOK,
			wantContainsAll: []string{
				`<span class="visually-hidden">Sunrise: </span>`,
				`<span class="visually-hidden">Sunset: </span>`,
			},
		},
		{
			name:   "method not allowed for POST",
			method: http.MethodPost,
			url:    "/",
			setup: func(client *mocks.MockReadingDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient) {
			},
			wantStatusCode: http.StatusMethodNotAllowed,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
			nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
			testCase.setup(mockClient, nodeClient)
			mockClient.EXPECT().
				ListReadingNodeIDs(gomock.Any(), gomock.Any()).
				Return(&protodatabasev1.ListReadingNodeIDsResponse{}, nil).
				AnyTimes()

			dbGateway, err := database.New(database.GatewayParams{
				Logger:        zap.NewNop(),
				Config:        commonDB.Config{Address: "127.0.0.1:8090"},
				ReadingClient: mockClient,
				NodeClient:    nodeClient,
			})
			if err != nil {
				t.Fatalf("database.New() unexpected error = %v", err)
			}

			dataCtrl, err := weatherdata.New(weatherdata.ControllerParams{
				Logger:   zap.NewNop(),
				Database: dbGateway,
			})
			if err != nil {
				t.Fatalf("weatherdata.New() unexpected error = %v", err)
			}

			templateCtrl, err := homepage.New(homepage.ControllerParams{
				Logger:      zap.NewNop(),
				WeatherData: dataCtrl,
			})
			if err != nil {
				t.Fatalf("homepage.New() unexpected error = %v", err)
			}

			handler, err := New(HandlerParams{
				Logger:             zap.NewNop(),
				HomepageController: templateCtrl,
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			request := httptest.NewRequest(testCase.method, testCase.url, nil)
			recorder := httptest.NewRecorder()

			handler.ServeHTTP(recorder, request)

			if recorder.Code != testCase.wantStatusCode {
				t.Fatalf("ServeHTTP() status = %d, want %d", recorder.Code, testCase.wantStatusCode)
			}

			body := recorder.Body.String()
			if testCase.wantContains != "" && !strings.Contains(body, testCase.wantContains) {
				t.Fatalf("body does not contain %q", testCase.wantContains)
			}
			for _, want := range testCase.wantContainsAll {
				if !strings.Contains(body, want) {
					t.Fatalf("body does not contain %q", want)
				}
			}
			if testCase.wantNotContains != "" && strings.Contains(body, testCase.wantNotContains) {
				t.Fatalf("body unexpectedly contains %q", testCase.wantNotContains)
			}
		})
	}
}

func TestWebsiteHandlerErrorAndEmptyStates(t *testing.T) {
	temp := float32(6.0)
	forecastTemp := float32(7.5)
	issueTime := time.Date(2026, 12, 16, 18, 0, 0, 0, time.UTC)

	testCases := []struct {
		name           string
		url            string
		setup          func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient)
		wantContains   []string
		wantNotContain []string
	}{
		{
			name: "nodes outage shows connection error with retry and manage nodes link without empty state",
			url:  "/",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(nil, errors.New("database unreachable"))
			},
			wantContains: []string{
				"Unable to load weather stations",
				`href="/" class="retry-button">Retry</a>`,
				`href="/nodes" class="retry-button">Manage Nodes</a>`,
			},
			wantNotContain: []string{
				"No Weather Stations Available",
				"No Readings Recorded Yet",
			},
		},
		{
			name: "readings outage renders inline error with retry and preserves forecasts",
			url:  "/?node_id=weather-mast",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{{NodeId: "weather-mast"}},
					}, nil)
				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(nil, errors.New("readings failed"))
				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{
						HourlyPredictions: []*protodatabasev1.HourlyPrediction{
							{NodeId: "weather-mast", IssueTime: pb.Time(issueTime), HorizonHours: 1, TemperatureC: &forecastTemp},
						},
					}, nil)
			},
			wantContains: []string{
				"Current conditions unavailable",
				`href="/?node_id=weather-mast" class="retry-button">Retry</a>`,
				"7.5 °C",
			},
			wantNotContain: []string{
				"No Readings Recorded Yet",
			},
		},
		{
			name: "forecast and trends outages render inline errors while keeping current conditions",
			url:  "/?node_id=weather-mast",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{{NodeId: "weather-mast"}},
					}, nil)
				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{NodeId: "weather-mast", Temperature: &temp},
						},
					}, nil)
				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(nil, context.DeadlineExceeded)
				aggregateClient.EXPECT().
					GetClimateAggregates(gomock.Any(), gomock.Any()).
					Return(nil, errors.New("aggregates failed"))
			},
			wantContains: []string{
				"6.0 °C",
				"Forecast service unavailable",
				"Daily forecast unavailable",
				"Trends unavailable",
				`href="/?node_id=weather-mast" class="retry-button">Retry</a>`,
			},
			wantNotContain: []string{
				"No hourly forecast predictions available",
				"No daily forecast predictions available",
			},
		},
		{
			name: "trend charts omit HTML hidden attribute on SVG hover indicators",
			url:  "/?node_id=weather-mast",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				t1, t2 := float32(5.0), float32(6.5)
				p1, p2 := float32(990.0), float32(992.5)
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{{NodeId: "weather-mast"}},
					}, nil)
				readingClient.EXPECT().
					GetLatestReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetLatestReadingsResponse{
						Readings: []*protodatabasev1.Reading{
							{NodeId: "weather-mast", Temperature: &t2},
						},
					}, nil)
				predictionClient.EXPECT().
					GetForecast(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetForecastResponse{}, nil)
				aggregateClient.EXPECT().
					GetClimateAggregates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.GetClimateAggregatesResponse{
						Aggregates: []*protodatabasev1.ClimateAggregate{
							{BucketStart: pb.Time(issueTime.Add(-2 * time.Hour)), AvgTemperatureC: &t1, AvgPressureHpa: &p1},
							{BucketStart: pb.Time(issueTime), AvgTemperatureC: &t2, AvgPressureHpa: &p2},
						},
					}, nil)
			},
			wantContains: []string{
				`<line class="spark-hover-line" x1="0" y1="10" x2="0" y2="82"></line>`,
				`<circle class="spark-hover-dot spark-dot-temp" cx="0" cy="0" r="4"></circle>`,
				`<circle class="spark-hover-dot spark-dot-pressure" cx="0" cy="0" r="4"></circle>`,
				`hoverLine.classList.add("is-visible")`,
				`hoverDot.classList.remove("is-visible")`,
			},
			wantNotContain: []string{
				`spark-hover-line" x1="0" y1="10" x2="0" y2="82" hidden`,
				`spark-hover-dot spark-dot-temp" cx="0" cy="0" r="4" hidden`,
				`spark-hover-dot spark-dot-pressure" cx="0" cy="0" r="4" hidden`,
				`hoverLine.hidden`,
				`hoverDot.hidden`,
			},
		},
		{
			name: "truly empty workspace shows No Weather Stations Available with Manage Nodes link",
			url:  "/",
			setup: func(readingClient *mocks.MockReadingDatabaseServiceClient, predictionClient *mocks.MockPredictionDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient, aggregateClient *mocks.MockReadingAggregateServiceClient) {
				nodeClient.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{}, nil)
			},
			wantContains: []string{
				"No Weather Stations Available",
				`<div class="empty-state-actions">`,
				`href="/nodes" class="nav-button">Manage Nodes</a>`,
			},
			wantNotContain: []string{
				"Unable to load weather stations",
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

			readingClient.EXPECT().
				ListReadingNodeIDs(gomock.Any(), gomock.Any()).
				Return(&protodatabasev1.ListReadingNodeIDsResponse{}, nil).
				AnyTimes()
			aggregateClient.EXPECT().
				GetClimateAggregates(gomock.Any(), gomock.Any()).
				Return(&protodatabasev1.GetClimateAggregatesResponse{}, nil).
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

			dataCtrl, err := weatherdata.New(weatherdata.ControllerParams{
				Logger:   zap.NewNop(),
				Database: dbGateway,
			})
			if err != nil {
				t.Fatalf("weatherdata.New() unexpected error = %v", err)
			}

			templateCtrl, err := homepage.New(homepage.ControllerParams{
				Logger:      zap.NewNop(),
				WeatherData: dataCtrl,
			})
			if err != nil {
				t.Fatalf("homepage.New() unexpected error = %v", err)
			}

			handler, err := New(HandlerParams{
				Logger:             zap.NewNop(),
				HomepageController: templateCtrl,
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			request := httptest.NewRequest(http.MethodGet, testCase.url, nil)
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusOK {
				t.Fatalf("ServeHTTP() status = %d, want 200", recorder.Code)
			}
			body := recorder.Body.String()
			for _, want := range testCase.wantContains {
				if !strings.Contains(body, want) {
					t.Errorf("body missing %q", want)
				}
			}
			for _, unwanted := range testCase.wantNotContain {
				if strings.Contains(body, unwanted) {
					t.Errorf("body unexpectedly contains %q", unwanted)
				}
			}
		})
	}
}
