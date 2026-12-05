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
			wantLen:    32,
			wantFirst:  "n1",
			wantSecond: timestamp,
		},
		{
			name:    "node id and timestamp present",
			reading: Reading{NodeID: "n1", Timestamp: timestamp},
			wantLen: 32,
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
	if values[6] == nil {
		t.Errorf("temperature column should not be nil")
	}
	if value, ok := values[6].(float32); !ok || value != temperature {
		t.Errorf("temperature = %v, want %v", values[6], temperature)
	}
	for _, columnIndex := range []int{2, 3, 4, 5, 7, 8, 9, 10, 11, 12, 13, 14} {
		if values[columnIndex] != nil {
			t.Errorf("index %d should be nil (absent field), got %v", columnIndex, values[columnIndex])
		}
	}
	for _, columnIndex := range []int{15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31} {
		if values[columnIndex] != nil {
			t.Errorf("index %d should be nil (absent field), got %v", columnIndex, values[columnIndex])
		}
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
	bootCount := int32(12)
	ackLqi := int32(220)
	bufferDropped := int32(3)
	healthFlags := int32(4)

	stored, err := repo.StoreReadings(ctx, []Reading{
		{
			NodeID:        "n1",
			Timestamp:     timestamp,
			Temperature:   &temperature,
			BootCount:     &bootCount,
			AckLQI:        &ackLqi,
			BufferDropped: &bufferDropped,
			HealthFlags:   &healthFlags,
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
	if got.BootCount == nil || *got.BootCount != bootCount {
		t.Fatalf("BootCount = %v, want %d", got.BootCount, bootCount)
	}
	if got.AckLQI == nil || *got.AckLQI != ackLqi {
		t.Fatalf("AckLQI = %v, want %d", got.AckLQI, ackLqi)
	}
	if got.BufferDropped == nil || *got.BufferDropped != bufferDropped {
		t.Fatalf("BufferDropped = %v, want %d", got.BufferDropped, bufferDropped)
	}
	if got.HealthFlags == nil || *got.HealthFlags != healthFlags {
		t.Fatalf("HealthFlags = %v, want %d", got.HealthFlags, healthFlags)
	}
	if got.ResetReason != nil {
		t.Fatalf("ResetReason = %v, want nil", got.ResetReason)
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
	bootCount := int32(7)

	readings, err := repo.GetLatestReadingsByNode(ctx)
	if err != nil {
		t.Fatalf("GetLatestReadingsByNode on empty table: %v", err)
	}
	if len(readings) != 0 {
		t.Fatalf("GetLatestReadingsByNode() on empty table = %v, want empty", readings)
	}

	if _, err := repo.StoreReadings(ctx, []Reading{
		{NodeID: "n2", Timestamp: base, BootCount: &bootCount},
		{NodeID: "n1", Timestamp: base, BootCount: &bootCount},
		{NodeID: "n1", Timestamp: base.Add(time.Minute)},
		{NodeID: "n2", Timestamp: base.Add(2 * time.Minute), BootCount: &bootCount},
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
	if got := readings[0]; got.NodeID != "n1" || !got.Timestamp.Equal(base.Add(time.Minute)) || got.BootCount != nil {
		t.Errorf("first reading = %+v, want n1 at %v with no boot count", got, base.Add(time.Minute))
	}
	if got := readings[1]; got.NodeID != "n2" || !got.Timestamp.Equal(base.Add(2*time.Minute)) ||
		got.BootCount == nil || *got.BootCount != bootCount {
		t.Errorf("second reading = %+v, want n2 at %v with boot count %d", got, base.Add(2*time.Minute), bootCount)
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
