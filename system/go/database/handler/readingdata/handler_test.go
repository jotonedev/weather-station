package readingdata

import (
	"context"
	"slices"
	"testing"
	"time"

	"go.uber.org/zap"

	duckdb "weather-station/database/client"
	controller "weather-station/database/controller/readingdata"
	"weather-station/database/repository/timestorage"

	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

func TestListReadingNodeIDs(t *testing.T) {
	ctx := context.Background()
	client, err := duckdb.NewTestClient(ctx)
	if err != nil {
		t.Fatalf("NewTestClient: %v", err)
	}
	defer func() { _ = client.DB().Close() }()

	repo := timestorage.New(client, zap.NewNop())
	con, err := controller.New(controller.ControllerParams{Logger: zap.NewNop(), Repo: repo})
	if err != nil {
		t.Fatalf("controller.New: %v", err)
	}
	handler := New(HandlerParams{Logger: zap.NewNop(), Controller: con})

	resp, err := handler.ListReadingNodeIDs(ctx, &protodatabasev1.ListReadingNodeIDsRequest{})
	if err != nil {
		t.Fatalf("ListReadingNodeIDs on empty table: %v", err)
	}
	if len(resp.NodeIds) != 0 {
		t.Fatalf("ListReadingNodeIDs() on empty table = %v, want empty", resp.NodeIds)
	}

	base := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	if _, err := repo.StoreReadings(ctx, []timestorage.Reading{
		{NodeID: "n1", Timestamp: base},
		{NodeID: "n2", Timestamp: base.Add(time.Minute)},
		{NodeID: "n1", Timestamp: base.Add(2 * time.Minute)},
	}); err != nil {
		t.Fatalf("StoreReadings: %v", err)
	}

	resp, err = handler.ListReadingNodeIDs(ctx, &protodatabasev1.ListReadingNodeIDsRequest{})
	if err != nil {
		t.Fatalf("ListReadingNodeIDs: %v", err)
	}
	want := []string{"n1", "n2"}
	if !slices.Equal(resp.NodeIds, want) {
		t.Fatalf("ListReadingNodeIDs() = %v, want %v", resp.NodeIds, want)
	}
}
