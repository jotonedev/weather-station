package weatherstation

import (
	"testing"
	"time"
)

func TestTelemetryStoreTimestampOrdering(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := NewTelemetryStoreWithLimits(256, 24*time.Hour, func() time.Time { return now })

	newer := int32(32)
	older := int32(48)

	store.Update(NodeTelemetry{
		NodeID:      "station-1",
		Timestamp:   now.Add(-1 * time.Minute),
		AnemoStatus: &newer,
	})
	store.Update(NodeTelemetry{
		NodeID:      "station-1",
		Timestamp:   now.Add(-5 * time.Minute),
		AnemoStatus: &older,
	})

	snap := store.Snapshot()
	if len(snap) != 1 {
		t.Fatalf("Snapshot() len = %d, want 1", len(snap))
	}
	if snap[0].AnemoStatus == nil || *snap[0].AnemoStatus != newer {
		t.Fatalf("AnemoStatus = %v, want %d (older update must not overwrite newer)", snap[0].AnemoStatus, newer)
	}
}
