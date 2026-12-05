package status

import (
	"sync"
	"time"
)

// Heartbeat is the latest health report received from a base station.
type Heartbeat struct {
	NodeID        string
	BootCount     *int32
	ResetReason   *int32
	RadioResyncs  *int32
	FramesInvalid *int32
	FramesMissed  *int32
	Dropped       *int32
	BufferDropped *int32
	LastHTTPCode  *int32
	ReceivedAt    time.Time
}

// Store retains the most recent heartbeat per base station.
type Store struct {
	mu     sync.RWMutex
	latest map[string]Heartbeat
}

// NewStore creates an empty heartbeat Store.
func NewStore() *Store {
	return &Store{latest: make(map[string]Heartbeat)}
}

// Update replaces the latest heartbeat for a node.
func (s *Store) Update(heartbeat Heartbeat) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.latest[heartbeat.NodeID] = heartbeat
}

// Snapshot returns a copy of all stored heartbeats.
func (s *Store) Snapshot() []Heartbeat {
	s.mu.RLock()
	defer s.mu.RUnlock()
	heartbeats := make([]Heartbeat, 0, len(s.latest))
	for _, heartbeat := range s.latest {
		heartbeats = append(heartbeats, heartbeat)
	}
	return heartbeats
}
