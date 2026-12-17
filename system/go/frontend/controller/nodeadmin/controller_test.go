package nodeadmin

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"
	"go.uber.org/zap"

	commonDB "weather-station/common/database"
	"weather-station/common/mocks"
	database "weather-station/frontend/gateway/database"

	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

func TestRenderUnregisteredStations(t *testing.T) {
	ctrl := gomock.NewController(t)
	nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
	readingClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)

	nodeClient.EXPECT().
		ListNodeCoordinates(gomock.Any(), gomock.Any()).
		Return(&protodatabasev1.ListNodeCoordinatesResponse{
			Nodes: []*protodatabasev1.NodeCoordinates{
				{NodeId: "station-alpha", Latitude: 45.0, Longitude: 7.0, ElevationM: 250, LocationName: "Turin"},
			},
		}, nil)

	readingClient.EXPECT().
		ListReadingNodeIDs(gomock.Any(), gomock.Any()).
		Return(&protodatabasev1.ListReadingNodeIDsResponse{
			NodeIds: []string{"station-alpha", "station-beta"},
		}, nil)

	gateway, err := database.New(database.GatewayParams{
		Logger:        zap.NewNop(),
		Config:        commonDB.Config{Address: "127.0.0.1:8090"},
		ReadingClient: readingClient,
		NodeClient:    nodeClient,
	})
	if err != nil {
		t.Fatalf("database.New() unexpected error = %v", err)
	}

	controller, err := New(ControllerParams{Logger: zap.NewNop(), Database: gateway})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	body, err := controller.Render(context.Background(), "", "", "csrf")
	if err != nil {
		t.Fatalf("Render() unexpected error = %v", err)
	}
	html := string(body)

	if !strings.Contains(html, "Unregistered Stations") {
		t.Fatal("rendered page missing Unregistered Stations section")
	}
	if !strings.Contains(html, "station-beta") {
		t.Fatal("rendered page missing unregistered station id")
	}
	if !strings.Contains(html, "station-alpha") {
		t.Fatal("rendered page missing registered node id")
	}
}

func TestRenderWithoutUnregisteredStations(t *testing.T) {
	ctrl := gomock.NewController(t)
	nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
	readingClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)

	nodeClient.EXPECT().
		ListNodeCoordinates(gomock.Any(), gomock.Any()).
		Return(&protodatabasev1.ListNodeCoordinatesResponse{}, nil)

	readingClient.EXPECT().
		ListReadingNodeIDs(gomock.Any(), gomock.Any()).
		Return(&protodatabasev1.ListReadingNodeIDsResponse{}, nil)

	gateway, err := database.New(database.GatewayParams{
		Logger:        zap.NewNop(),
		Config:        commonDB.Config{Address: "127.0.0.1:8090"},
		ReadingClient: readingClient,
		NodeClient:    nodeClient,
	})
	if err != nil {
		t.Fatalf("database.New() unexpected error = %v", err)
	}

	controller, err := New(ControllerParams{Logger: zap.NewNop(), Database: gateway})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	body, err := controller.Render(context.Background(), "", "", "csrf")
	if err != nil {
		t.Fatalf("Render() unexpected error = %v", err)
	}
	if strings.Contains(string(body), "Unregistered Stations") {
		t.Fatal("rendered page shows Unregistered Stations section when there are none")
	}
}

func TestRenderAccessibilityMarkup(t *testing.T) {
	ctrl := gomock.NewController(t)
	nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
	readingClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)

	nodeClient.EXPECT().
		ListNodeCoordinates(gomock.Any(), gomock.Any()).
		Return(&protodatabasev1.ListNodeCoordinatesResponse{
			Nodes: []*protodatabasev1.NodeCoordinates{
				{NodeId: "station-alpha", Latitude: 45.0, Longitude: 7.0, ElevationM: 250, LocationName: "Turin"},
			},
		}, nil)

	readingClient.EXPECT().
		ListReadingNodeIDs(gomock.Any(), gomock.Any()).
		Return(&protodatabasev1.ListReadingNodeIDsResponse{
			NodeIds: []string{"station-alpha"},
		}, nil)

	gateway, err := database.New(database.GatewayParams{
		Logger:        zap.NewNop(),
		Config:        commonDB.Config{Address: "127.0.0.1:8090"},
		ReadingClient: readingClient,
		NodeClient:    nodeClient,
	})
	if err != nil {
		t.Fatalf("database.New() unexpected error = %v", err)
	}

	controller, err := New(ControllerParams{Logger: zap.NewNop(), Database: gateway})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	body, err := controller.Render(context.Background(), "", "", "csrf")
	if err != nil {
		t.Fatalf("Render() unexpected error = %v", err)
	}
	html := string(body)

	if got := strings.Count(html, "<h1"); got != 1 {
		t.Fatalf("rendered page has %d <h1> elements, want 1", got)
	}
	if !strings.Contains(html, `<h2 id="delete-node-dialog-title">Delete node?</h2>`) {
		t.Fatal("rendered page missing <h2 id=\"delete-node-dialog-title\"> dialog heading")
	}
	if !strings.Contains(html, `aria-labelledby="delete-node-dialog-title"`) {
		t.Fatal("rendered page missing aria-labelledby=\"delete-node-dialog-title\" on delete dialog")
	}
	if !strings.Contains(html, "<noscript>") || !strings.Contains(html, "JavaScript is required to confirm node deletion.") {
		t.Fatal("rendered page missing <noscript> notice for node deletion")
	}
}

func TestRenderNodesLoadError(t *testing.T) {
	testCases := []struct {
		name           string
		listErr        error
		wantContains   []string
		wantNotContain []string
	}{
		{
			name:    "database error shows inline retry error instead of empty state",
			listErr: errors.New("rpc error: code = Unavailable desc = ws-database:8090"),
			wantContains: []string{
				"Unable to load registered nodes",
				`href="/nodes" class="retry-button">Retry</a>`,
			},
			wantNotContain: []string{
				"No Registered Nodes",
				"0 total",
				"ws-database",
				"rpc error",
			},
		},
		{
			name:    "timeout error shows timeout message with retry action",
			listErr: context.DeadlineExceeded,
			wantContains: []string{
				"Unable to load registered nodes",
				"timed out",
				`href="/nodes" class="retry-button">Retry</a>`,
			},
			wantNotContain: []string{
				"No Registered Nodes",
				"0 total",
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
			readingClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)

			nodeClient.EXPECT().
				ListNodeCoordinates(gomock.Any(), gomock.Any()).
				Return(nil, testCase.listErr)

			gateway, err := database.New(database.GatewayParams{
				Logger:        zap.NewNop(),
				Config:        commonDB.Config{Address: "127.0.0.1:8090"},
				ReadingClient: readingClient,
				NodeClient:    nodeClient,
			})
			if err != nil {
				t.Fatalf("database.New() unexpected error = %v", err)
			}

			controller, err := New(ControllerParams{Logger: zap.NewNop(), Database: gateway})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			body, err := controller.Render(context.Background(), "", "", "csrf")
			if err != nil {
				t.Fatalf("Render() unexpected error = %v", err)
			}
			html := string(body)

			for _, want := range testCase.wantContains {
				if !strings.Contains(html, want) {
					t.Errorf("rendered HTML missing %q", want)
				}
			}
			for _, unwanted := range testCase.wantNotContain {
				if strings.Contains(html, unwanted) {
					t.Errorf("rendered HTML unexpectedly contains %q", unwanted)
				}
			}
		})
	}
}
