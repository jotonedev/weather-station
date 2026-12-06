package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
	"go.uber.org/zap"

	"weather-station/common/metrics"
	duckdb "weather-station/database/client"
	"weather-station/database/repository/timestorage"
)

// scrapeBody scrapes the handler and fails the test on a non-OK response.
func scrapeBody(t *testing.T, handler *Handler) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("ServeHTTP() status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if contentType := recorder.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/plain") {
		t.Fatalf("ServeHTTP() Content-Type = %q, want Prometheus text format", contentType)
	}
	return recorder.Body.String()
}

// parseFamilies parses the exposition into metric families.
func parseFamilies(t *testing.T, body string) map[string]*dto.MetricFamily {
	t.Helper()
	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(strings.NewReader(body))
	if err != nil {
		t.Fatalf("TextToMetricFamilies() unexpected error = %v in:\n%s", err, body)
	}
	return families
}

// gaugeSample finds the sample in family with exactly the given labels, failing if absent.
func gaugeSample(t *testing.T, families map[string]*dto.MetricFamily, family string, labels map[string]string) *dto.Metric {
	t.Helper()
	metricFamily, ok := families[family]
	if !ok {
		t.Fatalf("metrics output missing family %s", family)
	}
	for _, sample := range metricFamily.GetMetric() {
		if len(sample.GetLabel()) != len(labels) {
			continue
		}
		matched := true
		for _, label := range sample.GetLabel() {
			if labels[label.GetName()] != label.GetValue() {
				matched = false
				break
			}
		}
		if matched {
			return sample
		}
	}
	t.Fatalf("family %s has no sample with labels %v", family, labels)
	return nil
}

func TestFaultActive(t *testing.T) {
	healthy := int32(0x07) // AHT20, BMP180, and rain calibrated with no jam or PMS errors.
	for _, fault := range metrics.SensorFaults() {
		if metrics.IsActive(fault, healthy) {
			t.Errorf("IsActive(%q, 0x07) = true, want false", fault.Name)
		}
	}

	allFaults := int32(0x38) // Every OK bit clear and every fault bit set.
	for _, fault := range metrics.SensorFaults() {
		if !metrics.IsActive(fault, allFaults) {
			t.Errorf("IsActive(%q, 0x38) = false, want true", fault.Name)
		}
	}

	// 0x09 has the AHT20 OK bit and the rain jam bit set, the BMP180 and
	// rain calibration OK bits clear, and the PMS fault bits clear.
	mixed := int32(0x09)
	wantActive := map[string]bool{
		"aht20": false, "bmp180": true, "rain_calibration": true,
		"rain_jam": true, "pms_timeout": false, "pms_error": false,
	}
	for _, fault := range metrics.SensorFaults() {
		if got := metrics.IsActive(fault, mixed); got != wantActive[fault.Name] {
			t.Errorf("IsActive(%q, 0x09) = %v, want %v", fault.Name, got, wantActive[fault.Name])
		}
	}
}

func TestHandlerServeHTTP(t *testing.T) {
	ctx := context.Background()
	client, err := duckdb.NewTestClient(ctx)
	if err != nil {
		t.Fatalf("NewTestClient: %v", err)
	}
	defer func() { _ = client.DB().Close() }()
	readingsRepo := timestorage.New(client, zap.NewNop())

	now := time.Now().UTC()
	// The node id contains a quote and a backslash to exercise label escaping.
	quotedNodeID := "station \"alpha\"\\beta"
	staleBootCount := int32(1)
	bootCount := int32(9)
	resetReason := int32(5)
	healthy := int32(0x07)
	faulty := int32(0x09) // BMP180, rain calibration, and rain jam faults.
	if _, err := readingsRepo.StoreReadings(ctx, []timestorage.Reading{
		// A superseded reading that must not be exported.
		{NodeID: quotedNodeID, Timestamp: now.Add(-2 * time.Minute), BootCount: &staleBootCount},
		// An unregistered node with stored readings must still be exported.
		{NodeID: quotedNodeID, Timestamp: now.Add(-90 * time.Second), BootCount: &bootCount},
		{NodeID: "station-beta", Timestamp: now.Add(-30 * time.Second), ResetReason: &resetReason, HealthFlags: &healthy},
		{NodeID: "station-gamma", Timestamp: now.Add(-10 * time.Second), HealthFlags: &faulty},
		// A node clock ahead of the server must clamp the age to zero.
		{NodeID: "station-delta", Timestamp: now.Add(time.Minute), HealthFlags: &healthy},
	}); err != nil {
		t.Fatalf("StoreReadings: %v", err)
	}

	handler, err := New(HandlerParams{Logger: zap.NewNop(), Readings: readingsRepo})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	body := scrapeBody(t, handler)

	// Each family must emit exactly one HELP and TYPE line even with many nodes.
	for _, family := range []string{"reset_reason", "boot_count", "reading_age_seconds", "sensor_fault"} {
		name := metricNamePrefix + family
		if got := strings.Count(body, "# TYPE "+name+" gauge"); got != 1 {
			t.Errorf("metrics output has %d TYPE lines for %s, want 1 in:\n%s", got, name, body)
		}
		if got := strings.Count(body, "# HELP "+name+" "); got != 1 {
			t.Errorf("metrics output has %d HELP lines for %s, want 1 in:\n%s", got, name, body)
		}
	}

	families := parseFamilies(t, body)

	// Only the latest reading per node is exported and the escaped label round-trips.
	bootFamily, ok := families[metricNamePrefix+"boot_count"]
	if !ok {
		t.Fatalf("metrics output missing boot_count family in:\n%s", body)
	}
	if len(bootFamily.GetMetric()) != 1 {
		t.Fatalf("boot_count family has %d samples, want 1 (only the quoted node sets it)", len(bootFamily.GetMetric()))
	}
	sample := bootFamily.GetMetric()[0]
	if len(sample.GetLabel()) != 1 || sample.GetLabel()[0].GetName() != "node_id" {
		t.Fatalf("boot_count sample has unexpected labels %v", sample.GetLabel())
	}
	if got := sample.GetLabel()[0].GetValue(); got != quotedNodeID {
		t.Errorf("boot_count node_id label = %q, want %q (escaping must round-trip)", got, quotedNodeID)
	}
	if sample.GetGauge().GetValue() != float64(bootCount) {
		t.Errorf("boot_count value = %v, want %d (latest reading only)", sample.GetGauge().GetValue(), bootCount)
	}

	// reset_reason is exported only for nodes that report it.
	if got := gaugeSample(t, families, metricNamePrefix+"reset_reason",
		map[string]string{"node_id": "station-beta"}).GetGauge().GetValue(); got != float64(resetReason) {
		t.Errorf("reset_reason value = %v, want %d", got, resetReason)
	}
	for _, sample := range families[metricNamePrefix+"reset_reason"].GetMetric() {
		if sample.GetLabel()[0].GetValue() != "station-beta" {
			t.Errorf("reset_reason exported for node %q without the field", sample.GetLabel()[0].GetValue())
		}
	}

	// Cleared sensor faults export 0 instead of being omitted.
	faultFamily, ok := families[metricNamePrefix+"sensor_fault"]
	if !ok {
		t.Fatalf("metrics output missing sensor_fault family in:\n%s", body)
	}
	if len(faultFamily.GetMetric()) != 3*len(metrics.SensorFaults()) {
		t.Errorf("sensor_fault family has %d samples, want %d (three nodes with health flags)",
			len(faultFamily.GetMetric()), 3*len(metrics.SensorFaults()))
	}
	for _, fault := range metrics.SensorFaults() {
		healthyValue := gaugeSample(t, families, metricNamePrefix+"sensor_fault",
			map[string]string{"node_id": "station-beta", "fault": fault.Name}).GetGauge().GetValue()
		if healthyValue != 0 {
			t.Errorf("sensor_fault{%s} for a healthy node = %v, want 0", fault.Name, healthyValue)
		}
	}
	wantFaulty := map[string]float64{"bmp180": 1, "rain_calibration": 1, "rain_jam": 1, "aht20": 0, "pms_timeout": 0, "pms_error": 0}
	for name, want := range wantFaulty {
		got := gaugeSample(t, families, metricNamePrefix+"sensor_fault",
			map[string]string{"node_id": "station-gamma", "fault": name}).GetGauge().GetValue()
		if got != want {
			t.Errorf("sensor_fault{station-gamma, %s} = %v, want %v", name, got, want)
		}
	}

	// The age of a node whose clock runs ahead is clamped to zero.
	if got := gaugeSample(t, families, metricNamePrefix+"reading_age_seconds",
		map[string]string{"node_id": "station-delta"}).GetGauge().GetValue(); got != 0 {
		t.Errorf("reading_age_seconds for a skewed clock = %v, want 0", got)
	}
	if got := gaugeSample(t, families, metricNamePrefix+"reading_age_seconds",
		map[string]string{"node_id": "station-beta"}).GetGauge().GetValue(); got < 29 || got > 31 {
		t.Errorf("reading_age_seconds for station-beta = %v, want between 29 and 31", got)
	}
}

func TestHandlerServeHTTPRejectsNonGet(t *testing.T) {
	handler, err := New(HandlerParams{Logger: zap.NewNop(), Readings: timestorage.New(nil, zap.NewNop())})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/metrics", nil))

	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("ServeHTTP() status = %d, want %d", recorder.Code, http.StatusMethodNotAllowed)
	}
}

func TestHandlerServeHTTPDatabaseError(t *testing.T) {
	ctx := context.Background()
	client, err := duckdb.NewTestClient(ctx)
	if err != nil {
		t.Fatalf("NewTestClient: %v", err)
	}
	if err := client.DB().Close(); err != nil {
		t.Fatalf("closing test DuckDB: %v", err)
	}
	handler, err := New(HandlerParams{
		Logger:   zap.NewNop(),
		Readings: timestorage.New(client, zap.NewNop()),
	})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("ServeHTTP() status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}
