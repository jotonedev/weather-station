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

const (
	defaultMaxEntries = 256
	defaultTTL        = 24 * time.Hour
)

// Store retains the most recent heartbeat per base station, bounded by entry cap and TTL.
type Store struct {
	mu         sync.RWMutex
	latest     map[string]Heartbeat
	maxEntries int
	ttl        time.Duration
	now        func() time.Time
}

// NewStore creates a bounded heartbeat Store with default limits.
func NewStore() *Store {
	return NewStoreWithLimits(defaultMaxEntries, defaultTTL, nil)
}

// NewStoreWithLimits creates a heartbeat Store with custom maxEntries, ttl, and clock.
func NewStoreWithLimits(maxEntries int, ttl time.Duration, now func() time.Time) *Store {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Store{
		latest:     make(map[string]Heartbeat),
		maxEntries: maxEntries,
		ttl:        ttl,
		now:        now,
	}
}

// Update replaces the latest heartbeat for a node, evicting expired or oldest entries if needed.
func (s *Store) Update(heartbeat Heartbeat) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	s.evictExpiredLocked(now)

	if _, exists := s.latest[heartbeat.NodeID]; !exists && s.maxEntries > 0 && len(s.latest) >= s.maxEntries {
		s.evictOldestLocked()
	}

	s.latest[heartbeat.NodeID] = cloneHeartbeat(heartbeat)
}

// Snapshot returns a deep copy of all non-expired stored heartbeats.
func (s *Store) Snapshot() []Heartbeat {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.evictExpiredLocked(s.now())

	heartbeats := make([]Heartbeat, 0, len(s.latest))
	for _, heartbeat := range s.latest {
		heartbeats = append(heartbeats, cloneHeartbeat(heartbeat))
	}
	return heartbeats
}

func (s *Store) evictExpiredLocked(now time.Time) {
	if s.ttl <= 0 {
		return
	}
	for id, hb := range s.latest {
		if !hb.ReceivedAt.IsZero() && now.Sub(hb.ReceivedAt) > s.ttl {
			delete(s.latest, id)
		}
	}
}

func (s *Store) evictOldestLocked() {
	var oldestID string
	var oldestTime time.Time
	first := true
	for id, hb := range s.latest {
		if first || hb.ReceivedAt.Before(oldestTime) {
			oldestID = id
			oldestTime = hb.ReceivedAt
			first = false
		}
	}
	if !first {
		delete(s.latest, oldestID)
	}
}

func cloneInt32Ptr(v *int32) *int32 {
	if v == nil {
		return nil
	}
	copied := *v
	return &copied
}

func cloneHeartbeat(h Heartbeat) Heartbeat {
	return Heartbeat{
		NodeID:        h.NodeID,
		BootCount:     cloneInt32Ptr(h.BootCount),
		ResetReason:   cloneInt32Ptr(h.ResetReason),
		RadioResyncs:  cloneInt32Ptr(h.RadioResyncs),
		FramesInvalid: cloneInt32Ptr(h.FramesInvalid),
		FramesMissed:  cloneInt32Ptr(h.FramesMissed),
		Dropped:       cloneInt32Ptr(h.Dropped),
		BufferDropped: cloneInt32Ptr(h.BufferDropped),
		LastHTTPCode:  cloneInt32Ptr(h.LastHTTPCode),
		ReceivedAt:    h.ReceivedAt,
	}
}
