package weatherstation

import (
	"sync"
	"time"
)

// NodeTelemetry holds the latest operational telemetry reported by a control node.
type NodeTelemetry struct {
	NodeID           string
	Timestamp        time.Time
	AnemoStatus      *int32
	AnemoAGC         *int32
	AnemoAGCVariance *int32
	VaneStatus       *int32
	VaneAGC          *int32
	VaneAGCVariance  *int32
	RainStatus       *int32
	RainAGC          *int32
	RainAGCVariance  *int32
	HealthFlags      *int32
	PmsErrorCode     *int32
	ResetReason      *int32
	BootCount        *int32
	AckRSSI          *int32
	AckLQI           *int32
	RxRSSI           *int32
	RxLQI            *int32
	BufferDropped    *int32
}

const (
	defaultTelemetryMaxEntries = 256
	defaultTelemetryTTL        = 24 * time.Hour
)

// TelemetryStore retains the most recent telemetry per node, bounded by entry cap and TTL.
type TelemetryStore struct {
	mu         sync.RWMutex
	latest     map[string]NodeTelemetry
	maxEntries int
	ttl        time.Duration
	now        func() time.Time
}

// NewTelemetryStore creates a bounded TelemetryStore with default limits.
func NewTelemetryStore() *TelemetryStore {
	return NewTelemetryStoreWithLimits(defaultTelemetryMaxEntries, defaultTelemetryTTL, nil)
}

// NewTelemetryStoreWithLimits creates a TelemetryStore with custom maxEntries, ttl, and clock.
func NewTelemetryStoreWithLimits(maxEntries int, ttl time.Duration, now func() time.Time) *TelemetryStore {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &TelemetryStore{
		latest:     make(map[string]NodeTelemetry),
		maxEntries: maxEntries,
		ttl:        ttl,
		now:        now,
	}
}

// Update records telemetry for a node unless an entry with a newer timestamp already exists.
func (s *TelemetryStore) Update(telemetry NodeTelemetry) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	s.evictExpiredLocked(now)

	if existing, exists := s.latest[telemetry.NodeID]; exists {
		if telemetry.Timestamp.Before(existing.Timestamp) {
			return
		}
	} else if s.maxEntries > 0 && len(s.latest) >= s.maxEntries {
		s.evictOldestLocked()
	}

	s.latest[telemetry.NodeID] = cloneNodeTelemetry(telemetry)
}

// Snapshot returns a deep copy of all non-expired node telemetry entries.
func (s *TelemetryStore) Snapshot() []NodeTelemetry {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.evictExpiredLocked(s.now())

	items := make([]NodeTelemetry, 0, len(s.latest))
	for _, entry := range s.latest {
		items = append(items, cloneNodeTelemetry(entry))
	}
	return items
}

func (s *TelemetryStore) evictExpiredLocked(now time.Time) {
	if s.ttl <= 0 {
		return
	}
	for id, entry := range s.latest {
		if !entry.Timestamp.IsZero() && now.Sub(entry.Timestamp) > s.ttl {
			delete(s.latest, id)
		}
	}
}

func (s *TelemetryStore) evictOldestLocked() {
	var oldestID string
	var oldestTime time.Time
	first := true
	for id, entry := range s.latest {
		if first || entry.Timestamp.Before(oldestTime) {
			oldestID = id
			oldestTime = entry.Timestamp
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

func cloneNodeTelemetry(t NodeTelemetry) NodeTelemetry {
	return NodeTelemetry{
		NodeID:           t.NodeID,
		Timestamp:        t.Timestamp,
		AnemoStatus:      cloneInt32Ptr(t.AnemoStatus),
		AnemoAGC:         cloneInt32Ptr(t.AnemoAGC),
		AnemoAGCVariance: cloneInt32Ptr(t.AnemoAGCVariance),
		VaneStatus:       cloneInt32Ptr(t.VaneStatus),
		VaneAGC:          cloneInt32Ptr(t.VaneAGC),
		VaneAGCVariance:  cloneInt32Ptr(t.VaneAGCVariance),
		RainStatus:       cloneInt32Ptr(t.RainStatus),
		RainAGC:          cloneInt32Ptr(t.RainAGC),
		RainAGCVariance:  cloneInt32Ptr(t.RainAGCVariance),
		HealthFlags:      cloneInt32Ptr(t.HealthFlags),
		PmsErrorCode:     cloneInt32Ptr(t.PmsErrorCode),
		ResetReason:      cloneInt32Ptr(t.ResetReason),
		BootCount:        cloneInt32Ptr(t.BootCount),
		AckRSSI:          cloneInt32Ptr(t.AckRSSI),
		AckLQI:           cloneInt32Ptr(t.AckLQI),
		RxRSSI:           cloneInt32Ptr(t.RxRSSI),
		RxLQI:            cloneInt32Ptr(t.RxLQI),
		BufferDropped:    cloneInt32Ptr(t.BufferDropped),
	}
}
