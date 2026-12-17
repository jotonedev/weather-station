package website

import (
	"context"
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
			wantStatusCode: http.StatusOK,
			wantContains:   "Weather Station",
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
						return &protodatabasev1.GetLatestReadingsResponse{
							Readings: []*protodatabasev1.Reading{
								{NodeId: in.NodeId, Temperature: &temp},
							},
						}, nil
					})
			},
			wantStatusCode: http.StatusOK,
			wantContains:   "station-omega",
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
