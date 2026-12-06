package status

import (
	"context"
	"errors"
	"testing"
	"time"

	"weather-station/common/errs"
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
	if !errors.Is(err, errs.ErrMissingNodeID) {
		t.Fatalf("StoreHeartbeat() error = %v, want %v", err, errs.ErrMissingNodeID)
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

func TestStoreCopiesPointerValues(t *testing.T) {
	store := NewStore()
	bootCount := int32(10)
	store.Update(Heartbeat{NodeID: "n1", BootCount: &bootCount})

	// Mutating caller's pointer must not affect the stored value.
	bootCount = 99

	snap1 := store.Snapshot()
	if len(snap1) != 1 || *snap1[0].BootCount != 10 {
		t.Fatalf("stored BootCount = %v, want 10", snap1[0].BootCount)
	}

	// Mutating snapshot's pointer must not affect subsequent snapshots.
	*snap1[0].BootCount = 77
	snap2 := store.Snapshot()
	if *snap2[0].BootCount != 10 {
		t.Fatalf("stored BootCount after snapshot mutation = %d, want 10", *snap2[0].BootCount)
	}
}

func TestStoreEvictsByMaxEntriesAndTTL(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	store := NewStoreWithLimits(2, time.Minute, func() time.Time { return now })

	store.Update(Heartbeat{NodeID: "n1", ReceivedAt: now})
	store.Update(Heartbeat{NodeID: "n2", ReceivedAt: now.Add(10 * time.Second)})
	// Inserting n3 should evict n1 (oldest).
	store.Update(Heartbeat{NodeID: "n3", ReceivedAt: now.Add(20 * time.Second)})

	snap := store.Snapshot()
	if len(snap) != 2 {
		t.Fatalf("Snapshot() length = %d, want 2", len(snap))
	}
	seen := map[string]bool{}
	for _, hb := range snap {
		seen[hb.NodeID] = true
	}
	if seen["n1"] || !seen["n2"] || !seen["n3"] {
		t.Fatalf("unexpected nodes after cap eviction: %v", seen)
	}

	// Advance clock past n2's TTL (now+10s + 60s = now+70s), before n3's TTL (now+80s).
	now = now.Add(75 * time.Second)
	snap = store.Snapshot()
	if len(snap) != 1 || snap[0].NodeID != "n3" {
		t.Fatalf("Snapshot() after TTL = %v, want only n3", snap)
	}
}
