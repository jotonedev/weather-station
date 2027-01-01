package weatherstation

import (
	"math"
	"sort"
	"sync"
	"time"
)

const (
	defaultTempGuardMaxEntries       = 256
	defaultTempMaxJumpC              = 5.0
	defaultTempMaxRateCPerMin        = 1.5
	defaultTempJumpWindow            = 30 * time.Minute
	defaultTempStepConfirmToleranceC = 2.0
)

type tempNodeState struct {
	hasBaseline     bool
	lastTemp        float32
	lastTS          time.Time
	hasPendingStep  bool
	pendingStepTemp float32
	pendingStepTS   time.Time
}

type tempSpikeEvent struct {
	Index        int
	Temperature  float32
	PrevTemp     float32
	Elapsed      time.Duration
	AllowedDelta float64
}

type tempGuardPlan struct {
	spikes []tempSpikeEvent
	staged map[string]tempNodeState
}

// temperatureGuard tracks the last accepted temperature per node in memory and
// flags single-sample jumps exceeding the allowed rate of change.
type temperatureGuard struct {
	mu                    sync.Mutex
	nodes                 map[string]tempNodeState
	maxEntries            int
	maxJumpC              float64
	maxRateCPerMin        float64
	maxWindow             time.Duration
	stepConfirmToleranceC float64
}

func newTemperatureGuard() *temperatureGuard {
	return &temperatureGuard{
		nodes:                 make(map[string]tempNodeState),
		maxEntries:            defaultTempGuardMaxEntries,
		maxJumpC:              defaultTempMaxJumpC,
		maxRateCPerMin:        defaultTempMaxRateCPerMin,
		maxWindow:             defaultTempJumpWindow,
		stepConfirmToleranceC: defaultTempStepConfirmToleranceC,
	}
}

// evaluate checks readings in chronological order against the current per-node
// baselines without mutating committed state until commit is called.
func (g *temperatureGuard) evaluate(readings []Reading) tempGuardPlan {
	g.mu.Lock()
	defer g.mu.Unlock()

	order := make([]int, len(readings))
	for i := range readings {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return readings[order[i]].Timestamp.Before(readings[order[j]].Timestamp)
	})

	staged := make(map[string]tempNodeState)
	var spikes []tempSpikeEvent

	for _, idx := range order {
		reading := readings[idx]
		if reading.Temperature == nil || reading.NodeID == "" || reading.Timestamp.IsZero() {
			continue
		}

		state, ok := staged[reading.NodeID]
		if !ok {
			state = g.nodes[reading.NodeID]
		}

		accepted, mutated, prevTemp, elapsed, allowed := g.checkReading(&state, *reading.Temperature, reading.Timestamp)
		if mutated {
			staged[reading.NodeID] = state
		}
		if !accepted {
			spikes = append(spikes, tempSpikeEvent{
				Index:        idx,
				Temperature:  *reading.Temperature,
				PrevTemp:     prevTemp,
				Elapsed:      elapsed,
				AllowedDelta: allowed,
			})
		}
	}

	return tempGuardPlan{
		spikes: spikes,
		staged: staged,
	}
}

// commit persists staged node baselines after the readings are accepted by storage.
func (g *temperatureGuard) commit(plan tempGuardPlan) {
	if len(plan.staged) == 0 {
		return
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	for nodeID, next := range plan.staged {
		existing, exists := g.nodes[nodeID]
		if exists && existing.hasBaseline && next.hasBaseline {
			if next.lastTS.Before(existing.lastTS) {
				continue
			}
			if next.lastTS.Equal(existing.lastTS) && existing.hasPendingStep && next.hasPendingStep &&
				next.pendingStepTS.Before(existing.pendingStepTS) {
				continue
			}
		}
		if !exists && g.maxEntries > 0 && len(g.nodes) >= g.maxEntries {
			g.evictOldestLocked()
		}
		g.nodes[nodeID] = next
	}
}

func (g *temperatureGuard) checkReading(state *tempNodeState, temp float32, ts time.Time) (bool, bool, float32, time.Duration, float64) {
	if math.IsNaN(float64(temp)) || math.IsInf(float64(temp), 0) {
		return false, false, state.lastTemp, 0, 0
	}
	if state.hasBaseline {
		elapsed := ts.Sub(state.lastTS)
		if elapsed < 0 {
			// Out-of-order historical reading; accept without moving the newer baseline.
			return true, false, 0, 0, 0
		}
		if elapsed <= g.maxWindow {
			allowed := math.Max(g.maxJumpC, g.maxRateCPerMin*elapsed.Minutes())
			delta := math.Abs(float64(temp) - float64(state.lastTemp))
			if delta > allowed {
				if state.hasPendingStep {
					pendingElapsed := ts.Sub(state.pendingStepTS)
					if pendingElapsed > 0 && pendingElapsed <= g.maxWindow &&
						math.Abs(float64(temp)-float64(state.pendingStepTemp)) <= g.stepConfirmToleranceC {
						state.lastTemp = temp
						state.lastTS = ts
						state.hasPendingStep = false
						return true, true, 0, 0, 0
					}
				}
				state.hasPendingStep = true
				state.pendingStepTemp = temp
				state.pendingStepTS = ts
				return false, true, state.lastTemp, elapsed, allowed
			}
		}
	}

	state.hasBaseline = true
	state.lastTemp = temp
	state.lastTS = ts
	state.hasPendingStep = false
	return true, true, 0, 0, 0
}

func (g *temperatureGuard) evictOldestLocked() {
	var oldestID string
	var oldestTime time.Time
	first := true
	for id, state := range g.nodes {
		ts := state.lastTS
		if ts.IsZero() {
			ts = state.pendingStepTS
		}
		if first || ts.Before(oldestTime) {
			oldestID = id
			oldestTime = ts
			first = false
		}
	}
	if !first {
		delete(g.nodes, oldestID)
	}
}
