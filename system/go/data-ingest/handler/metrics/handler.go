package metrics

import (
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/fx"

	commonmetrics "weather-station/common/metrics"
	"weather-station/data-ingest/controller/status"
	"weather-station/data-ingest/controller/weatherstation"
)

// metricNamePrefix is shared by every exported heartbeat metric.
const metricNamePrefix = "weather_station_heartbeat_"

// nodeMetricPrefix is shared by every exported control-node telemetry metric.
const nodeMetricPrefix = "weather_station_node_"

// defaultTelemetryMaxAge is the maximum age of a control-node reading before live
// RF and sensor gauges stop being exported (while reading_age_seconds continues).
// Sized at 5x the 3-minute control-node report cadence (matching base-station RADIO_SILENCE_REINIT_MS).
const defaultTelemetryMaxAge = 15 * time.Minute

// heartbeatMetric describes one numeric gauge exported from a heartbeat.
type heartbeatMetric struct {
	name  string
	help  string
	value func(status.Heartbeat) *int32
}

// nodeMetric describes one numeric gauge exported from control-node telemetry.
type nodeMetric struct {
	name  string
	help  string
	value func(weatherstation.NodeTelemetry) *int32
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

// nodeMetrics lists the telemetry gauge fields exported per control node.
var nodeMetrics = []nodeMetric{
	{"reset_reason", "ESP32 reset reason code from the last boot.", func(t weatherstation.NodeTelemetry) *int32 { return t.ResetReason }},
	{"boot_count", "Boot count since first provisioning.", func(t weatherstation.NodeTelemetry) *int32 { return t.BootCount }},
	{"buffer_dropped", "Readings dropped because the outbox buffer was full.", func(t weatherstation.NodeTelemetry) *int32 { return t.BufferDropped }},
	{"rx_rssi", "Radio receive signal strength in dBm.", func(t weatherstation.NodeTelemetry) *int32 { return t.RxRSSI }},
	{"rx_lqi", "Radio receive link quality indicator.", func(t weatherstation.NodeTelemetry) *int32 { return t.RxLQI }},
	{"ack_rssi", "Radio acknowledgement signal strength in dBm.", func(t weatherstation.NodeTelemetry) *int32 { return t.AckRSSI }},
	{"ack_lqi", "Radio acknowledgement link quality indicator.", func(t weatherstation.NodeTelemetry) *int32 { return t.AckLQI }},
	{"anemo_status", "Anemometer AS5600 magnet status enum (0=no_magnet, 1=ok, 2=too_strong, 3=too_weak, 4=i2c_error).", func(t weatherstation.NodeTelemetry) *int32 { return normalizeMagnetStatus(t.AnemoStatus) }},
	{"anemo_agc", "Automatic gain control value from anemometer AS5600 sensor.", func(t weatherstation.NodeTelemetry) *int32 { return t.AnemoAGC }},
	{"anemo_agc_variance", "AGC variance from anemometer AS5600 sensor.", func(t weatherstation.NodeTelemetry) *int32 { return t.AnemoAGCVariance }},
	{"vane_status", "Wind vane AS5600 magnet status enum (0=no_magnet, 1=ok, 2=too_strong, 3=too_weak, 4=i2c_error).", func(t weatherstation.NodeTelemetry) *int32 { return normalizeMagnetStatus(t.VaneStatus) }},
	{"vane_agc", "Automatic gain control value from wind vane AS5600 sensor.", func(t weatherstation.NodeTelemetry) *int32 { return t.VaneAGC }},
	{"vane_agc_variance", "AGC variance from wind vane AS5600 sensor.", func(t weatherstation.NodeTelemetry) *int32 { return t.VaneAGCVariance }},
	{"rain_status", "Rain gauge AS5600 magnet status enum (0=no_magnet, 1=ok, 2=too_strong, 3=too_weak, 4=i2c_error).", func(t weatherstation.NodeTelemetry) *int32 { return normalizeMagnetStatus(t.RainStatus) }},
	{"rain_agc", "Automatic gain control value from rain gauge AS5600 sensor.", func(t weatherstation.NodeTelemetry) *int32 { return t.RainAGC }},
	{"rain_agc_variance", "AGC variance from rain gauge AS5600 sensor.", func(t weatherstation.NodeTelemetry) *int32 { return t.RainAGCVariance }},
	{"pms_humidity_inhibited", "Whether the PMS7003 is paused due to high humidity or invalid AHT20 data (0=active, 1=inhibited).", func(t weatherstation.NodeTelemetry) *int32 {
		return healthBitGauge(t.HealthFlags, commonmetrics.HealthFlagPmsHumidityInhibited)
	}},
}

func healthBitGauge(flags *int32, mask int32) *int32 {
	if flags == nil {
		return nil
	}
	var value int32
	if *flags&mask != 0 {
		value = 1
	}
	return &value
}

const (
	magnetStatusNoMagnet  int32 = 0
	magnetStatusOK        int32 = 1
	magnetStatusTooStrong int32 = 2
	magnetStatusTooWeak   int32 = 3
	magnetStatusI2CError  int32 = 4

	as5600StatusMask             = 0x38
	as5600MagnetDetect           = 0x20
	as5600MagnetLow              = 0x10
	as5600MagnetHigh             = 0x08
	as5600I2CErrorSentinel       = 0x80
	as5600LegacyI2CErrorSentinel = 0xFF
)

func normalizeMagnetStatus(raw *int32) *int32 {
	if raw == nil {
		return nil
	}
	v := *raw
	var code int32
	switch {
	case v == as5600I2CErrorSentinel || v == as5600LegacyI2CErrorSentinel:
		code = magnetStatusI2CError
	case (v & as5600StatusMask) == as5600MagnetDetect:
		code = magnetStatusOK
	case (v & as5600MagnetHigh) != 0:
		code = magnetStatusTooStrong
	case (v & as5600MagnetLow) != 0:
		code = magnetStatusTooWeak
	default:
		code = magnetStatusNoMagnet
	}
	return &code
}

// Handler serves latest station heartbeats and control-node telemetry in Prometheus text format.
type Handler struct {
	store      *status.Store
	telemetry  *weatherstation.TelemetryStore
	now        func() time.Time
	mu         sync.Mutex
	gauges     []*prometheus.GaugeVec
	received   *prometheus.GaugeVec
	nodeGauges []*prometheus.GaugeVec
	readingAge *prometheus.GaugeVec
	faults     *prometheus.GaugeVec
	metrics    http.Handler
}

// HandlerParams defines dependencies for Handler.
type HandlerParams struct {
	fx.In

	Store     *status.Store
	Telemetry *weatherstation.TelemetryStore `optional:"true"`
	Now       func() time.Time               `optional:"true"`
}

// New creates a new metrics Handler instance.
func New(params HandlerParams) (*Handler, error) {
	now := params.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	handler := &Handler{
		store:     params.Store,
		telemetry: params.Telemetry,
		now:       now,
	}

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

	for _, metric := range nodeMetrics {
		vec := prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Name: nodeMetricPrefix + metric.name,
				Help: metric.help,
			},
			[]string{"node_id"},
		)
		if err := registry.Register(vec); err != nil {
			return nil, err
		}
		handler.nodeGauges = append(handler.nodeGauges, vec)
	}
	handler.readingAge = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: nodeMetricPrefix + "reading_age_seconds",
			Help: "Age in seconds of the node's latest reading.",
		},
		[]string{"node_id"},
	)
	if err := registry.Register(handler.readingAge); err != nil {
		return nil, err
	}
	handler.faults = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: nodeMetricPrefix + "sensor_fault",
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

// ServeHTTP exports latest station heartbeats and control-node telemetry in Prometheus text format.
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

// refresh resets every gauge and repopulates it from the latest stored heartbeats and telemetry.
func (h *Handler) refresh() {
	for _, vec := range h.gauges {
		vec.Reset()
	}
	h.received.Reset()
	for _, vec := range h.nodeGauges {
		vec.Reset()
	}
	h.readingAge.Reset()
	h.faults.Reset()

	if h.store != nil {
		for _, heartbeat := range h.store.Snapshot() {
			for index, metric := range heartbeatMetrics {
				if value := metric.value(heartbeat); value != nil {
					h.gauges[index].WithLabelValues(heartbeat.NodeID).Set(float64(*value))
				}
			}
			h.received.WithLabelValues(heartbeat.NodeID).Set(float64(heartbeat.ReceivedAt.Unix()))
		}
	}

	if h.telemetry == nil {
		return
	}

	now := h.now()
	for _, entry := range h.telemetry.Snapshot() {
		if entry.Timestamp.IsZero() {
			continue
		}
		age := now.Sub(entry.Timestamp)
		// Clamp to zero so a node clock ahead of the server does not export a negative age.
		h.readingAge.WithLabelValues(entry.NodeID).Set(math.Max(0, age.Seconds()))
		if age > defaultTelemetryMaxAge {
			continue
		}
		for index, metric := range nodeMetrics {
			if value := metric.value(entry); value != nil {
				h.nodeGauges[index].WithLabelValues(entry.NodeID).Set(float64(*value))
			}
		}
		if entry.HealthFlags != nil {
			for _, fault := range commonmetrics.SensorFaults() {
				value := float64(0)
				if commonmetrics.IsActive(fault, *entry.HealthFlags) {
					value = 1
				}
				h.faults.WithLabelValues(entry.NodeID, fault.Name).Set(value)
			}
		}
	}
}
