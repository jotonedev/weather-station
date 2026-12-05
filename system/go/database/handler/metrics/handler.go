package metrics

import (
	"context"
	"math"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/fx"
	"go.uber.org/zap"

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

// sensorFault describes one sensor fault exported from the health_flags bitmask.
type sensorFault struct {
	name            string
	mask            int32
	activeWhenClear bool // Fault is active while the OK bit is clear.
}

// health flag bits follow mcu/lib/Weather/src/Weather.h kHealthFlag* constants.
const (
	healthFlagAhtOk          int32 = 1 << 0
	healthFlagBmpOk          int32 = 1 << 1
	healthFlagRainCalibrated int32 = 1 << 2
	healthFlagRainJammed     int32 = 1 << 3
	healthFlagPmsTimeout     int32 = 1 << 4
	healthFlagPmsError       int32 = 1 << 5
)

// sensorFaults lists the known sensor faults with their health_flags bits.
var sensorFaults = []sensorFault{
	{"aht20", healthFlagAhtOk, true},
	{"bmp180", healthFlagBmpOk, true},
	{"rain_calibration", healthFlagRainCalibrated, true},
	{"rain_jam", healthFlagRainJammed, false},
	{"pms_timeout", healthFlagPmsTimeout, false},
	{"pms_error", healthFlagPmsError, false},
}

// faultActive reports whether a sensor fault is active for a health flag bitmask.
func faultActive(fault sensorFault, flags int32) bool {
	active := flags&fault.mask != 0
	if fault.activeWhenClear {
		active = !active
	}
	return active
}

// Handler serves per-node station health metrics in Prometheus text format.
type Handler struct {
	log      *zap.Logger
	readings *timestorage.Repository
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
			for _, fault := range sensorFaults {
				value := float64(0)
				if faultActive(fault, *reading.HealthFlags) {
					value = 1
				}
				h.faults.WithLabelValues(reading.NodeID, fault.name).Set(value)
			}
		}
	}
	return nil
}
