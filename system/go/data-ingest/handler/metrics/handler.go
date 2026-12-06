package metrics

import (
	"net/http"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/fx"

	"weather-station/data-ingest/controller/status"
)

// metricNamePrefix is shared by every exported heartbeat metric.
const metricNamePrefix = "weather_station_heartbeat_"

// heartbeatMetric describes one numeric gauge exported from a heartbeat.
type heartbeatMetric struct {
	name  string
	help  string
	value func(status.Heartbeat) *int32
}

// heartbeatMetrics lists the fields exported for every stored heartbeat.
var heartbeatMetrics = []heartbeatMetric{
	{"boot_count", "Consecutive unhealthy station boots, reset to zero by BootWatchdog on a healthy boot.", func(h status.Heartbeat) *int32 { return h.BootCount }},
	{"reset_reason", "ESP32 reset reason code from the last boot.", func(h status.Heartbeat) *int32 { return h.ResetReason }},
	{"radio_resyncs", "Radio protocol resynchronization count.", func(h status.Heartbeat) *int32 { return h.RadioResyncs }},
	{"frames_invalid", "Invalid frames received from the control node.", func(h status.Heartbeat) *int32 { return h.FramesInvalid }},
	{"frames_missed", "Cumulative control node frames missed since boot.", func(h status.Heartbeat) *int32 { return h.FramesMissed }},
	{"dropped", "Readings dropped before delivery.", func(h status.Heartbeat) *int32 { return h.Dropped }},
	{"buffer_dropped", "Readings dropped because the outbox buffer was full.", func(h status.Heartbeat) *int32 { return h.BufferDropped }},
	{"last_http_code", "HTTP status code of the last ingest delivery.", func(h status.Heartbeat) *int32 { return h.LastHTTPCode }},
}

// Handler serves latest station heartbeats in Prometheus text format.
type Handler struct {
	store    *status.Store
	mu       sync.Mutex
	gauges   []*prometheus.GaugeVec
	received *prometheus.GaugeVec
	metrics  http.Handler
}

// HandlerParams defines dependencies for Handler.
type HandlerParams struct {
	fx.In

	Store *status.Store
}

// New creates a new metrics Handler instance.
func New(params HandlerParams) (*Handler, error) {
	handler := &Handler{store: params.Store}

	registry := prometheus.NewRegistry()
	for _, metric := range heartbeatMetrics {
		vec := prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Name: metricNamePrefix + metric.name,
				Help: metric.help,
			},
			[]string{"node_id"},
		)
		if err := registry.Register(vec); err != nil {
			return nil, err
		}
		handler.gauges = append(handler.gauges, vec)
	}
	handler.received = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: metricNamePrefix + "received_timestamp_seconds",
			Help: "Unix time of the last heartbeat.",
		},
		[]string{"node_id"},
	)
	if err := registry.Register(handler.received); err != nil {
		return nil, err
	}
	handler.metrics = promhttp.HandlerFor(registry, promhttp.HandlerOpts{})

	return handler, nil
}

// Pattern returns the routing pattern for this handler.
func (*Handler) Pattern() string {
	return "/metrics"
}

// ServeHTTP exports latest station heartbeats in Prometheus text format.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	h.metrics.ServeHTTP(w, r)
}

// refresh resets every gauge and repopulates it from the latest stored heartbeats.
func (h *Handler) refresh() {
	for _, vec := range h.gauges {
		vec.Reset()
	}
	h.received.Reset()

	for _, heartbeat := range h.store.Snapshot() {
		for index, metric := range heartbeatMetrics {
			if value := metric.value(heartbeat); value != nil {
				h.gauges[index].WithLabelValues(heartbeat.NodeID).Set(float64(*value))
			}
		}
		h.received.WithLabelValues(heartbeat.NodeID).Set(float64(heartbeat.ReceivedAt.Unix()))
	}
}
