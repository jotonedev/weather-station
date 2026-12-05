package status

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestNewAndStoreHeartbeat(t *testing.T) {
	store := NewStore()
	controller, err := New(ControllerParams{Store: store})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	bootCount := int32(7)
	heartbeat := Heartbeat{
		NodeID:    "station-alpha",
		BootCount: &bootCount,
	}
	before := time.Now().UTC()
	if err := controller.StoreHeartbeat(context.Background(), heartbeat); err != nil {
		t.Fatalf("StoreHeartbeat() unexpected error = %v", err)
	}

	snapshot := store.Snapshot()
	if len(snapshot) != 1 {
		t.Fatalf("Snapshot() length = %d, want 1", len(snapshot))
	}
	stored := snapshot[0]
	if stored.NodeID != "station-alpha" {
		t.Fatalf("stored NodeID = %q, want station-alpha", stored.NodeID)
	}
	if stored.BootCount == nil || *stored.BootCount != bootCount {
		t.Fatalf("stored BootCount = %v, want %d", stored.BootCount, bootCount)
	}
	if stored.ReceivedAt.Before(before) || stored.ReceivedAt.After(time.Now().UTC()) {
		t.Fatalf("stored ReceivedAt = %v, want between %v and now", stored.ReceivedAt, before)
	}
}

func TestStoreHeartbeatRequiresNodeID(t *testing.T) {
	controller, err := New(ControllerParams{Store: NewStore()})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	err = controller.StoreHeartbeat(context.Background(), Heartbeat{})
	if !errors.Is(err, ErrMissingNodeID) {
		t.Fatalf("StoreHeartbeat() error = %v, want %v", err, ErrMissingNodeID)
	}
}

func TestStoreKeepsLatestHeartbeatPerNode(t *testing.T) {
	store := NewStore()
	first := int32(1)
	second := int32(2)

	store.Update(Heartbeat{NodeID: "n1", BootCount: &first})
	store.Update(Heartbeat{NodeID: "n1", BootCount: &second})

	snapshot := store.Snapshot()
	if len(snapshot) != 1 {
		t.Fatalf("Snapshot() length = %d, want 1", len(snapshot))
	}
	if snapshot[0].BootCount == nil || *snapshot[0].BootCount != second {
		t.Fatalf("stored BootCount = %v, want latest %d", snapshot[0].BootCount, second)
	}
}
