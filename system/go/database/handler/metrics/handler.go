package metrics

import (
	"context"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"weather-station/common/metrics"
	"weather-station/database/repository/timestorage"
)

// metricNamePrefix is shared by every exported station health metric.
const metricNamePrefix = "weather_station_database_"

// readingField describes one numeric gauge exported from a node's latest reading.
type readingField struct {
	name  string
	help  string
	value func(timestorage.Reading) *int32
}

// readingFields lists the gauge fields exported for every node.
var readingFields = []readingField{
	{"reset_reason", "ESP32 reset reason code from the last boot.", func(r timestorage.Reading) *int32 { return r.ResetReason }},
	{"boot_count", "Boot count since first provisioning.", func(r timestorage.Reading) *int32 { return r.BootCount }},
	{"buffer_dropped", "Readings dropped because the outbox buffer was full.", func(r timestorage.Reading) *int32 { return r.BufferDropped }},
	{"rx_rssi", "Radio receive signal strength in dBm.", func(r timestorage.Reading) *int32 { return r.RxRSSI }},
	{"rx_lqi", "Radio receive link quality indicator.", func(r timestorage.Reading) *int32 { return r.RxLQI }},
	{"ack_rssi", "Radio acknowledgement signal strength in dBm.", func(r timestorage.Reading) *int32 { return r.AckRSSI }},
	{"ack_lqi", "Radio acknowledgement link quality indicator.", func(r timestorage.Reading) *int32 { return r.AckLQI }},
}

// Handler serves per-node station health metrics in Prometheus text format.
type Handler struct {
	log      *zap.Logger
	readings *timestorage.Repository
	mu       sync.Mutex
	gauges   []*prometheus.GaugeVec
	age      *prometheus.GaugeVec
	faults   *prometheus.GaugeVec
	metrics  http.Handler
}

// HandlerParams defines dependencies for Handler.
type HandlerParams struct {
	fx.In

	Logger   *zap.Logger
	Readings *timestorage.Repository
}

// New creates a new metrics Handler instance.
func New(params HandlerParams) (*Handler, error) {
	handler := &Handler{
		log:      params.Logger,
		readings: params.Readings,
	}

	registry := prometheus.NewRegistry()
	for _, metric := range readingFields {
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
	handler.age = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: metricNamePrefix + "reading_age_seconds",
			Help: "Age in seconds of the node's latest reading.",
		},
		[]string{"node_id"},
	)
	if err := registry.Register(handler.age); err != nil {
		return nil, err
	}
	handler.faults = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: metricNamePrefix + "sensor_fault",
			Help: "Sensor fault active in the latest reading.",
		},
		[]string{"node_id", "fault"},
	)
	if err := registry.Register(handler.faults); err != nil {
		return nil, err
	}
	handler.metrics = promhttp.HandlerFor(registry, promhttp.HandlerOpts{})

	return handler, nil
}

// Pattern returns the routing pattern for this handler.
func (*Handler) Pattern() string {
	return "/metrics"
}

// ServeHTTP exports the latest per-node readings in Prometheus text format.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.refresh(r.Context()); err != nil {
		h.log.Warn("Failed to refresh station health metrics", zap.Error(err))
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	h.metrics.ServeHTTP(w, r)
}

// refresh resets every gauge and repopulates it from the latest reading per node.
func (h *Handler) refresh(ctx context.Context) error {
	readings, err := h.readings.GetLatestReadingsByNode(ctx)
	if err != nil {
		return err
	}

	for _, vec := range h.gauges {
		vec.Reset()
	}
	h.age.Reset()
	h.faults.Reset()

	now := time.Now().UTC()
	for _, reading := range readings {
		if !reading.Timestamp.IsZero() {
			// Clamp to zero so a node clock ahead of the server does not export a negative age.
			h.age.WithLabelValues(reading.NodeID).Set(math.Max(0, now.Sub(reading.Timestamp).Seconds()))
		}
		for index, metric := range readingFields {
			if value := metric.value(reading); value != nil {
				h.gauges[index].WithLabelValues(reading.NodeID).Set(float64(*value))
			}
		}
		if reading.HealthFlags != nil {
			for _, fault := range metrics.SensorFaults() {
				value := float64(0)
				if metrics.IsActive(fault, *reading.HealthFlags) {
					value = 1
				}
				h.faults.WithLabelValues(reading.NodeID, fault.Name).Set(value)
			}
		}
	}
	return nil
}
