package nodeadmin

import (
	"context"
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
