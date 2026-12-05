package metrics

import (
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"weather-station/frontend/controller/weatherdata"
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

// sensorFault describes one sensor fault exported from the health_flags bitmask.
type sensorFault struct {
	name            string
	mask            int32
	activeWhenClear bool // Fault is active while the OK bit is clear.
}

// sensorFaults lists the known sensor faults with their health_flags bits.
var sensorFaults = []sensorFault{
	{"aht20", weatherdata.HealthFlagAhtOk, true},
	{"bmp180", weatherdata.HealthFlagBmpOk, true},
	{"rain_calibration", weatherdata.HealthFlagRainCalibrated, true},
	{"rain_jam", weatherdata.HealthFlagRainJammed, false},
	{"pms_timeout", weatherdata.HealthFlagPmsTimeout, false},
	{"pms_error", weatherdata.HealthFlagPmsError, false},
}

// Handler serves per-node station health metrics in Prometheus text format.
type Handler struct {
	log         *zap.Logger
	db          *database.Gateway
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
			h.readingAge.WithLabelValues(nodeID).Set(now.Sub(ts.AsTime()).Seconds())
		}
		for index, field := range readingFields {
			if value := field.value(reading); value != nil {
				h.fieldGauges[index].WithLabelValues(nodeID).Set(float64(*value))
			}
		}
		for _, fault := range activeSensorFaults(reading.HealthFlags) {
			h.sensorFault.WithLabelValues(nodeID, fault).Set(1)
		}
	}
}

// activeSensorFaults returns the sensor fault names active for a health flag bitmask.
func activeSensorFaults(flags *int32) []string {
	if flags == nil {
		return nil
	}
	value := *flags
	faults := make([]string, 0, len(sensorFaults))
	for _, fault := range sensorFaults {
		active := value&fault.mask != 0
		if fault.activeWhenClear {
			active = !active
		}
		if active {
			faults = append(faults, fault.name)
		}
	}
	return faults
}
