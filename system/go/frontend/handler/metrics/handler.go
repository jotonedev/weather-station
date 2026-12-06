package metrics

import (
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"weather-station/common/metrics"
	"weather-station/frontend/gateway/database"

	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

// metricNamePrefix is shared by every exported frontend metric.
const metricNamePrefix = "weather_station_frontend_"

// readingField describes one numeric gauge exported from a node's latest reading.
type readingField struct {
	name  string
	help  string
	value func(*protodatabasev1.Reading) *int32
}

// readingFields lists the gauge fields exported for every node.
var readingFields = []readingField{
	{"boot_count", "Boot count since first provisioning.", func(r *protodatabasev1.Reading) *int32 { return r.BootCount }},
	{"buffer_dropped", "Readings dropped because the outbox buffer was full.", func(r *protodatabasev1.Reading) *int32 { return r.BufferDropped }},
	{"rx_rssi", "Radio receive signal strength in dBm.", func(r *protodatabasev1.Reading) *int32 { return r.RxRssi }},
	{"rx_lqi", "Radio receive link quality indicator.", func(r *protodatabasev1.Reading) *int32 { return r.RxLqi }},
	{"ack_rssi", "Radio acknowledgement signal strength in dBm.", func(r *protodatabasev1.Reading) *int32 { return r.AckRssi }},
	{"ack_lqi", "Radio acknowledgement link quality indicator.", func(r *protodatabasev1.Reading) *int32 { return r.AckLqi }},
}

// Handler serves per-node station health metrics in Prometheus text format.
type Handler struct {
	log         *zap.Logger
	db          *database.Gateway
	mu          sync.Mutex
	fieldGauges []*prometheus.GaugeVec
	readingAge  *prometheus.GaugeVec
	sensorFault *prometheus.GaugeVec
	metrics     http.Handler
}

// HandlerParams defines dependencies for Handler.
type HandlerParams struct {
	fx.In

	Logger   *zap.Logger
	Database *database.Gateway
}

// New creates a new metrics Handler instance.
func New(params HandlerParams) (*Handler, error) {
	handler := &Handler{
		log: params.Logger,
		db:  params.Database,
	}

	registry := prometheus.NewRegistry()
	for _, field := range readingFields {
		vec := prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Name: metricNamePrefix + field.name,
				Help: field.help,
			},
			[]string{"node_id"},
		)
		if err := registry.Register(vec); err != nil {
			return nil, err
		}
		handler.fieldGauges = append(handler.fieldGauges, vec)
	}
	handler.readingAge = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: metricNamePrefix + "reading_age_seconds",
			Help: "Age in seconds of the node's latest reading.",
		},
		[]string{"node_id"},
	)
	if err := registry.Register(handler.readingAge); err != nil {
		return nil, err
	}
	handler.sensorFault = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: metricNamePrefix + "sensor_fault",
			Help: "Sensor fault active in the latest reading.",
		},
		[]string{"node_id", "fault"},
	)
	if err := registry.Register(handler.sensorFault); err != nil {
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

	nodes, err := h.db.ListNodeCoordinates(r.Context())
	if err != nil {
		h.log.Warn("Failed to list nodes for metrics", zap.Error(err))
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	readings := make([]*protodatabasev1.Reading, 0, len(nodes))
	for _, node := range nodes {
		if node == nil || node.NodeId == "" {
			continue
		}
		latest, err := h.db.GetLatestReadings(r.Context(), node.NodeId, 1)
		if err != nil {
			h.log.Warn("Failed to fetch latest reading for metrics", zap.String("node_id", node.NodeId), zap.Error(err))
			continue
		}
		if len(latest) > 0 {
			readings = append(readings, latest[0])
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh(time.Now().UTC(), readings)
	h.metrics.ServeHTTP(w, r)
}

// refresh resets every gauge and repopulates it from the latest readings.
func (h *Handler) refresh(now time.Time, readings []*protodatabasev1.Reading) {
	for _, vec := range h.fieldGauges {
		vec.Reset()
	}
	h.readingAge.Reset()
	h.sensorFault.Reset()

	for _, reading := range readings {
		if reading == nil || reading.NodeId == "" {
			continue
		}
		nodeID := reading.NodeId
		if ts := reading.Timestamp; ts != nil && !ts.AsTime().IsZero() {
			// Clamp to zero so a node clock ahead of the server does not export a negative age.
			h.readingAge.WithLabelValues(nodeID).Set(math.Max(0, now.Sub(ts.AsTime()).Seconds()))
		}
		for index, field := range readingFields {
			if value := field.value(reading); value != nil {
				h.fieldGauges[index].WithLabelValues(nodeID).Set(float64(*value))
			}
		}
		if reading.HealthFlags != nil {
			for _, fault := range metrics.SensorFaults() {
				value := float64(0)
				if metrics.IsActive(fault, *reading.HealthFlags) {
					value = 1
				}
				h.sensorFault.WithLabelValues(nodeID, fault.Name).Set(value)
			}
		}
	}
}
