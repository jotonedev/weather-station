package mqtt

import (
	"context"
	"sync"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	mqttgw "weather-station/data-ingest/gateway/mqtt"
)

const (
	defaultQueueSize = 64
	defaultMaxNodes  = 256
)

// ControllerParams defines dependencies for Controller.
type ControllerParams struct {
	fx.In

	Lifecycle fx.Lifecycle
	Logger    *zap.Logger
	Config    mqttgw.Config
	Client    mqttgw.Client
}

// Controller manages asynchronous, non-blocking MQTT publishing via a bounded queue
// drained by a single fx-managed background worker goroutine.
type Controller struct {
	log    *zap.Logger
	cfg    mqttgw.Config
	client mqttgw.Client

	queue     chan []Reading
	resetDisc chan struct{}

	cancel context.CancelFunc
	wg     sync.WaitGroup

	// Owned exclusively by the single worker goroutine.
	discovered    map[string]struct{}
	lastPublished map[string]time.Time
}

// New creates a new MQTT Controller. When Config.Enabled is false, no queue or
// worker goroutine is started and PublishReadings is a no-op.
func New(params ControllerParams) (*Controller, error) {
	if !params.Config.Enabled {
		return &Controller{
			log: params.Logger,
			cfg: params.Config,
		}, nil
	}

	c := &Controller{
		log:           params.Logger,
		cfg:           params.Config,
		client:        params.Client,
		queue:         make(chan []Reading, defaultQueueSize),
		resetDisc:     make(chan struct{}, 1),
		discovered:    make(map[string]struct{}),
		lastPublished: make(map[string]time.Time),
	}

	if params.Client != nil {
		params.Client.SetOnReconnect(func() {
			select {
			case c.resetDisc <- struct{}{}:
			default:
			}
		})
	}

	params.Lifecycle.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			workerCtx, cancel := context.WithCancel(context.Background())
			c.cancel = cancel
			c.wg.Add(1)
			go c.run(workerCtx)
			return nil
		},
		OnStop: func(stopCtx context.Context) error {
			if c.cancel != nil {
				c.cancel()
			}
			done := make(chan struct{})
			go func() {
				c.wg.Wait()
				close(done)
			}()
			select {
			case <-done:
				return nil
			case <-stopCtx.Done():
				return stopCtx.Err()
			}
		},
	})

	return c, nil
}

// PublishReadings enqueues a deep copy of readings for background MQTT publication.
// It never blocks the caller and drops the batch with a warning if the queue is full.
func (c *Controller) PublishReadings(readings []Reading) {
	if !c.cfg.Enabled || len(readings) == 0 {
		return
	}

	batch := make([]Reading, len(readings))
	for i, reading := range readings {
		batch[i] = cloneReading(reading)
	}

	select {
	case c.queue <- batch:
	default:
		c.log.Warn("MQTT publish queue full, dropping reading batch", zap.Int("count", len(batch)))
	}
}

func (c *Controller) run(ctx context.Context) {
	defer c.wg.Done()

	for {
		select {
		case <-ctx.Done():
			return
		case <-c.resetDisc:
			c.handleReconnect(ctx)
		case batch := <-c.queue:
			c.handleBatch(ctx, batch)
		}
	}
}

func (c *Controller) handleReconnect(ctx context.Context) {
	clear(c.discovered)
	if c.client == nil {
		return
	}
	err := c.client.Publish(ctx, mqttgw.Message{
		Topic:   c.cfg.AvailabilityTopic(),
		Payload: []byte("online"),
		QoS:     c.cfg.QoS,
		Retain:  true,
	})
	if err != nil {
		c.log.Warn("Failed to publish online MQTT availability", zap.Error(err))
	}
}

func (c *Controller) handleBatch(ctx context.Context, batch []Reading) {
	if c.client == nil {
		return
	}

	coalesced := coalesceBatch(batch, c.lastPublished)
	for _, reading := range coalesced {
		if ctx.Err() != nil {
			return
		}
		c.publishNodeReading(ctx, reading)
	}
}

func (c *Controller) publishNodeReading(ctx context.Context, reading Reading) {
	if c.cfg.DiscoveryEnabled {
		if _, ok := c.discovered[reading.NodeID]; !ok {
			if !c.publishDiscovery(ctx, reading.NodeID) {
				return
			}
			c.markDiscovered(reading.NodeID)
		}
	}

	messages := buildStateMessages(c.cfg, reading)
	for _, msg := range messages {
		if err := c.client.Publish(ctx, msg); err != nil {
			c.log.Warn("Failed to publish MQTT state reading",
				zap.String("node_id", reading.NodeID),
				zap.String("topic", msg.Topic),
				zap.Error(err),
			)
			return
		}
	}

	if !reading.Timestamp.IsZero() {
		c.recordPublished(reading.NodeID, reading.Timestamp)
	}
}

func (c *Controller) publishDiscovery(ctx context.Context, nodeID string) bool {
	messages, err := buildDiscoveryMessages(c.cfg, nodeID)
	if err != nil {
		c.log.Warn("Failed to build MQTT discovery messages",
			zap.String("node_id", nodeID),
			zap.Error(err),
		)
		return false
	}

	for _, msg := range messages {
		if err := c.client.Publish(ctx, msg); err != nil {
			c.log.Warn("Failed to publish MQTT discovery message",
				zap.String("node_id", nodeID),
				zap.String("topic", msg.Topic),
				zap.Error(err),
			)
			return false
		}
	}
	return true
}

func (c *Controller) markDiscovered(nodeID string) {
	if _, exists := c.discovered[nodeID]; exists {
		return
	}
	if len(c.discovered) >= defaultMaxNodes {
		c.evictOldestNode(c.discovered)
	}
	c.discovered[nodeID] = struct{}{}
}

func (c *Controller) recordPublished(nodeID string, ts time.Time) {
	if _, exists := c.lastPublished[nodeID]; !exists && len(c.lastPublished) >= defaultMaxNodes {
		c.evictOldestNode(nil)
	}
	c.lastPublished[nodeID] = ts
}

func (c *Controller) evictOldestNode(discovered map[string]struct{}) {
	var oldestID string
	var oldestTime time.Time
	first := true

	if discovered != nil {
		for id := range discovered {
			ts := c.lastPublished[id]
			if first || ts.Before(oldestTime) {
				oldestID = id
				oldestTime = ts
				first = false
			}
		}
		if !first {
			delete(discovered, oldestID)
		}
		return
	}

	for id, ts := range c.lastPublished {
		if first || ts.Before(oldestTime) {
			oldestID = id
			oldestTime = ts
			first = false
		}
	}
	if !first {
		delete(c.lastPublished, oldestID)
	}
}
