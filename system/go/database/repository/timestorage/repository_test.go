package timestorage

import (
	"context"
	"slices"
	"testing"
	"time"

	"go.uber.org/zap"

	duckdb "weather-station/database/client"
)

func TestExtractValues(t *testing.T) {
	timestamp := time.Date(2026, 10, 9, 10, 0, 0, 0, time.UTC)
	temperature := float32(21.5)
	pm2_5 := int32(12)

	tests := []struct {
		name       string
		reading    Reading
		wantLen    int
		wantFirst  any
		wantSecond any
	}{
		{
			name:       "full reading",
			reading:    Reading{NodeID: "n1", Timestamp: timestamp, Temperature: &temperature, PM2_5: &pm2_5},
			wantLen:    17,
			wantFirst:  "n1",
			wantSecond: timestamp,
		},
		{
			name:    "node id and timestamp present",
			reading: Reading{NodeID: "n1", Timestamp: timestamp},
			wantLen: 17,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values := extractValues(tt.reading)
			if len(values) != tt.wantLen {
				t.Fatalf("len(values) = %d, want %d", len(values), tt.wantLen)
			}
			if tt.wantFirst != nil && values[0] != tt.wantFirst {
				t.Errorf("node_id = %v, want %v", values[0], tt.wantFirst)
			}
			if tt.wantSecond != nil && values[1] != tt.wantSecond {
				t.Errorf("timestamp = %v, want %v", values[1], tt.wantSecond)
			}
		})
	}
}

func TestExtractValuesNullAndPresentColumns(t *testing.T) {
	temperature := float32(19.0)
	reading := Reading{NodeID: "n2", Timestamp: time.Now(), Temperature: &temperature}

	values := extractValues(reading)
	if values[7] == nil {
		t.Errorf("temperature column should not be nil")
	}
	if value, ok := values[7].(float32); !ok || value != temperature {
		t.Errorf("temperature = %v, want %v", values[7], temperature)
	}
	for _, columnIndex := range []int{2, 3, 4, 5, 6, 8, 9, 10, 11, 12, 13, 14, 15} {
		if values[columnIndex] != nil {
			t.Errorf("index %d should be nil (absent field), got %v", columnIndex, values[columnIndex])
		}
	}
	if values[16] != nil {
		t.Errorf("index 16 (status) should be nil (absent field), got %v", values[16])
	}
}

func TestStoreReadingsEmpty(t *testing.T) {
	repo := &Repository{client: nil, log: zap.NewNop()}
	stored, err := repo.StoreReadings(context.Background(), nil)
	if err != nil {
		t.Fatalf("StoreReadings(empty): %v", err)
	}
	if stored != 0 {
		t.Errorf("stored = %d, want 0", stored)
	}
}

func TestStoreAndGetReadingHealthFields(t *testing.T) {
	ctx := context.Background()
	client, err := duckdb.NewTestClient(ctx)
	if err != nil {
		t.Fatalf("NewTestClient: %v", err)
	}
	defer func() { _ = client.DB().Close() }()

	repo := New(client, zap.NewNop())
	timestamp := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	temperature := float32(21.5)
	windGust := float32(7.8)
	rawWindSpeed := float32(4.2)
	status := "degraded"

	stored, err := repo.StoreReadings(ctx, []Reading{
		{
			NodeID:       "n1",
			Timestamp:    timestamp,
			Temperature:  &temperature,
			WindGust:     &windGust,
			RawWindSpeed: &rawWindSpeed,
			Status:       &status,
		},
	})
	if err != nil {
		t.Fatalf("StoreReadings: %v", err)
	}
	if stored != 1 {
		t.Fatalf("stored = %d, want 1", stored)
	}

	readings, err := repo.GetReadings(ctx, "n1", timestamp.Add(-time.Second), timestamp.Add(time.Second))
	if err != nil {
		t.Fatalf("GetReadings: %v", err)
	}
	if len(readings) != 1 {
		t.Fatalf("GetReadings() length = %d, want 1", len(readings))
	}
	got := readings[0]
	if got.WindGust == nil || *got.WindGust != windGust {
		t.Fatalf("WindGust = %v, want %v", got.WindGust, windGust)
	}
	if got.RawWindSpeed == nil || *got.RawWindSpeed != rawWindSpeed {
		t.Fatalf("RawWindSpeed = %v, want %v", got.RawWindSpeed, rawWindSpeed)
	}
	if got.Status == nil || *got.Status != status {
		t.Fatalf("Status = %v, want %q", got.Status, status)
	}
	if got.WindSpeed != nil {
		t.Fatalf("WindSpeed = %v, want nil", got.WindSpeed)
	}
}

func TestStoreDuplicateReadingSkipsConflict(t *testing.T) {
	ctx := context.Background()
	client, err := duckdb.NewTestClient(ctx)
	if err != nil {
		t.Fatalf("NewTestClient: %v", err)
	}
	defer func() { _ = client.DB().Close() }()

	repo := New(client, zap.NewNop())
	timestamp := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	reading := Reading{NodeID: "n1", Timestamp: timestamp}

	stored, err := repo.StoreReadings(ctx, []Reading{reading})
	if err != nil {
		t.Fatalf("StoreReadings first: %v", err)
	}
	if stored != 1 {
		t.Fatalf("stored = %d, want 1", stored)
	}
	stored, err = repo.StoreReadings(ctx, []Reading{reading})
	if err != nil {
		t.Fatalf("StoreReadings duplicate (ON CONFLICT DO NOTHING): %v", err)
	}
	if stored != 0 {
		t.Errorf("stored = %d, want 0 (duplicate skipped)", stored)
	}

	readings, err := repo.GetReadings(ctx, "n1", timestamp.Add(-time.Second), timestamp.Add(time.Second))
	if err != nil {
		t.Fatalf("GetReadings: %v", err)
	}
	if len(readings) != 1 {
		t.Fatalf("GetReadings() length = %d, want 1 (duplicate must be skipped)", len(readings))
	}
}

func TestGetLatestReadingsByNode(t *testing.T) {
	ctx := context.Background()
	client, err := duckdb.NewTestClient(ctx)
	if err != nil {
		t.Fatalf("NewTestClient: %v", err)
	}
	defer func() { _ = client.DB().Close() }()

	repo := New(client, zap.NewNop())
	base := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)

	readings, err := repo.GetLatestReadingsByNode(ctx)
	if err != nil {
		t.Fatalf("GetLatestReadingsByNode on empty table: %v", err)
	}
	if len(readings) != 0 {
		t.Fatalf("GetLatestReadingsByNode() on empty table = %v, want empty", readings)
	}

	status := "okay"
	if _, err := repo.StoreReadings(ctx, []Reading{
		{NodeID: "n2", Timestamp: base, Status: &status},
		{NodeID: "n1", Timestamp: base, Status: &status},
		{NodeID: "n1", Timestamp: base.Add(time.Minute)},
		{NodeID: "n2", Timestamp: base.Add(2 * time.Minute), Status: &status},
	}); err != nil {
		t.Fatalf("StoreReadings: %v", err)
	}

	readings, err = repo.GetLatestReadingsByNode(ctx)
	if err != nil {
		t.Fatalf("GetLatestReadingsByNode: %v", err)
	}
	if len(readings) != 2 {
		t.Fatalf("GetLatestReadingsByNode() length = %d, want 2 (one per node)", len(readings))
	}
	// Results are ordered by node id and carry only the newest reading per node.
	if got := readings[0]; got.NodeID != "n1" || !got.Timestamp.Equal(base.Add(time.Minute)) || got.Status != nil {
		t.Errorf("first reading = %+v, want n1 at %v with nil status", got, base.Add(time.Minute))
	}
	if got := readings[1]; got.NodeID != "n2" || !got.Timestamp.Equal(base.Add(2*time.Minute)) ||
		got.Status == nil || *got.Status != status {
		t.Errorf("second reading = %+v, want n2 at %v with status %q", got, base.Add(2*time.Minute), status)
	}
}

func TestListReadingNodeIDs(t *testing.T) {
	ctx := context.Background()
	client, err := duckdb.NewTestClient(ctx)
	if err != nil {
		t.Fatalf("NewTestClient: %v", err)
	}
	defer func() { _ = client.DB().Close() }()

	repo := New(client, zap.NewNop())
	base := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)

	nodeIDs, err := repo.ListReadingNodeIDs(ctx)
	if err != nil {
		t.Fatalf("ListReadingNodeIDs on empty table: %v", err)
	}
	if len(nodeIDs) != 0 {
		t.Fatalf("ListReadingNodeIDs() on empty table = %v, want empty", nodeIDs)
	}

	if _, err := repo.StoreReadings(ctx, []Reading{
		{NodeID: "n1", Timestamp: base},
		{NodeID: "n2", Timestamp: base.Add(time.Minute)},
		{NodeID: "n1", Timestamp: base.Add(2 * time.Minute)},
		{NodeID: "n3", Timestamp: base.Add(3 * time.Minute)},
	}); err != nil {
		t.Fatalf("StoreReadings: %v", err)
	}

	nodeIDs, err = repo.ListReadingNodeIDs(ctx)
	if err != nil {
		t.Fatalf("ListReadingNodeIDs: %v", err)
	}
	want := []string{"n1", "n2", "n3"}
	if !slices.Equal(nodeIDs, want) {
		t.Fatalf("ListReadingNodeIDs() = %v, want %v (distinct and ordered)", nodeIDs, want)
	}
}
