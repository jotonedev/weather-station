package mqtt

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sync"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

//go:generate go tool mockgen -package mocks -destination ../../mocks/mqtt_client.go weather-station/data-ingest/gateway/mqtt Client

// ErrNotConnected is returned when attempting to publish before the MQTT connection manager starts.
var ErrNotConnected = errors.New("mqtt client not connected")

// Message represents a single outbound MQTT publish message.
type Message struct {
	Topic   string
	Payload []byte
	QoS     byte
	Retain  bool
}

// Client abstracts outbound MQTT publishing and reconnection notifications.
type Client interface {
	Publish(ctx context.Context, msg Message) error
	SetOnReconnect(fn func())
}

// GatewayParams defines dependencies for Gateway.
type GatewayParams struct {
	fx.In

	Lifecycle fx.Lifecycle
	Logger    *zap.Logger
	Config    Config
}

// Gateway manages an MQTT 5.0 connection using autopaho.
type Gateway struct {
	log *zap.Logger
	cfg Config

	mu          sync.RWMutex
	cm          *autopaho.ConnectionManager
	connCancel  context.CancelFunc
	onReconnect func()
}

// New creates a new MQTT Gateway. Network connections are opened only in fx.Hook.OnStart.
func New(params GatewayParams) (*Gateway, error) {
	gw := &Gateway{
		log: params.Logger,
		cfg: params.Config,
	}
	if !params.Config.Enabled {
		return gw, nil
	}

	brokerURL, err := parseBrokerURL(params.Config.BrokerURL)
	if err != nil {
		return nil, err
	}
	// autopaho expects the mqtt scheme for plain TCP connections.
	if brokerURL.Scheme == "tcp" {
		normalized := *brokerURL
		normalized.Scheme = "mqtt"
		brokerURL = &normalized
	}

	keepAliveSecs, err := keepAliveSeconds(params.Config.KeepAlive)
	if err != nil {
		return nil, err
	}

	params.Lifecycle.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			return gw.start(brokerURL, keepAliveSecs)
		},
		OnStop: func(ctx context.Context) error {
			return gw.stop(ctx)
		},
	})

	return gw, nil
}

// SetOnReconnect registers a non-blocking callback invoked on every broker connect or reconnect.
func (g *Gateway) SetOnReconnect(fn func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.onReconnect = fn
}

// Publish sends a single message to the MQTT broker with the configured publish timeout.
func (g *Gateway) Publish(ctx context.Context, msg Message) error {
	g.mu.RLock()
	cm := g.cm
	g.mu.RUnlock()
	if cm == nil {
		return ErrNotConnected
	}

	pubCtx := ctx
	var cancel context.CancelFunc
	if g.cfg.PublishTimeout > 0 {
		pubCtx, cancel = context.WithTimeout(ctx, g.cfg.PublishTimeout)
		defer cancel()
	}

	_, err := cm.Publish(pubCtx, &paho.Publish{
		Topic:   msg.Topic,
		Payload: msg.Payload,
		QoS:     msg.QoS,
		Retain:  msg.Retain,
	})
	if err != nil {
		return fmt.Errorf("publish %q: %w", msg.Topic, err)
	}
	return nil
}

func (g *Gateway) start(brokerURL *url.URL, keepAliveSeconds uint16) error {
	// Use a dedicated lifecycle context so fx cancelling the OnStart context does not stop autopaho.
	connCtx, cancel := context.WithCancel(context.Background())

	cliCfg := autopaho.ClientConfig{
		ServerUrls: []*url.URL{brokerURL},
		KeepAlive:  keepAliveSeconds,
		WillMessage: &paho.WillMessage{
			Topic:   g.cfg.AvailabilityTopic(),
			Payload: []byte("offline"),
			QoS:     g.cfg.QoS,
			Retain:  true,
		},
		OnConnectionUp: func(_ *autopaho.ConnectionManager, _ *paho.Connack) {
			g.mu.RLock()
			cb := g.onReconnect
			g.mu.RUnlock()
			if cb != nil {
				cb()
			}
			g.log.Info("MQTT connection established", zap.String("broker", brokerURL.String()))
		},
		OnConnectError: func(err error) {
			g.log.Warn("MQTT connection error", zap.String("broker", brokerURL.String()), zap.Error(err))
		},
		ClientConfig: paho.ClientConfig{
			ClientID: g.cfg.ClientID,
		},
	}

	if g.cfg.Username != "" {
		cliCfg.ConnectUsername = g.cfg.Username
		cliCfg.ConnectPassword = []byte(g.cfg.Password)
	}

	cm, err := autopaho.NewConnection(connCtx, cliCfg)
	if err != nil {
		cancel()
		return fmt.Errorf("start mqtt connection: %w", err)
	}

	g.mu.Lock()
	g.cm = cm
	g.connCancel = cancel
	g.mu.Unlock()
	return nil
}

func (g *Gateway) stop(ctx context.Context) error {
	g.mu.Lock()
	cm := g.cm
	cancel := g.connCancel
	g.cm = nil
	g.connCancel = nil
	g.mu.Unlock()

	if cm == nil {
		if cancel != nil {
			cancel()
		}
		return nil
	}

	if _, err := cm.Publish(ctx, &paho.Publish{
		Topic:   g.cfg.AvailabilityTopic(),
		Payload: []byte("offline"),
		QoS:     g.cfg.QoS,
		Retain:  true,
	}); err != nil {
		g.log.Warn("Failed to publish offline MQTT availability during shutdown", zap.Error(err))
	}

	disconnectErr := cm.Disconnect(ctx)
	if cancel != nil {
		cancel()
	}
	if disconnectErr != nil {
		return fmt.Errorf("disconnect mqtt client: %w", disconnectErr)
	}
	return nil
}
