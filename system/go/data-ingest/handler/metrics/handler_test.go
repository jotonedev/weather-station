package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"

	"weather-station/data-ingest/controller/status"
)

func TestHandlerServeHTTP(t *testing.T) {
	receivedAt := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	store := status.NewStoreWithLimits(256, 24*time.Hour, func() time.Time { return receivedAt })
	bootCount := int32(12)
	radioResyncs := int32(1)
	bufferDropped := int32(0)
	// The node id contains a quote and a backslash to exercise label escaping.
	nodeID := "station \"alpha\"\\beta"

	store.Update(status.Heartbeat{
		NodeID:        nodeID,
		BootCount:     &bootCount,
		RadioResyncs:  &radioResyncs,
		BufferDropped: &bufferDropped,
		ReceivedAt:    receivedAt,
	})
	store.Update(status.Heartbeat{
		NodeID:     "station-beta",
		BootCount:  &bootCount,
		ReceivedAt: receivedAt,
	})

	handler, err := New(HandlerParams{Store: store})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	request := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("ServeHTTP() status = %d, want %d", recorder.Code, http.StatusOK)
	}
	body := recorder.Body.String()

	// The exposition must be deterministic across scrapes so map iteration
	// order cannot leak into the output.
	secondRecorder := httptest.NewRecorder()
	handler.ServeHTTP(secondRecorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if secondRecorder.Body.String() != body {
		t.Errorf("metrics output not deterministic:\nfirst:\n%s\nsecond:\n%s", body, secondRecorder.Body.String())
	}

	// Each family must emit exactly one HELP and TYPE line even with two nodes.
	for _, family := range []string{"boot_count", "radio_resyncs", "buffer_dropped", "received_timestamp_seconds"} {
		name := metricNamePrefix + family
		if got := strings.Count(body, "# TYPE "+name+" gauge"); got != 1 {
			t.Errorf("metrics output has %d TYPE lines for %s, want 1 in:\n%s", got, name, body)
		}
		if got := strings.Count(body, "# HELP "+name+" "); got != 1 {
			t.Errorf("metrics output has %d HELP lines for %s, want 1 in:\n%s", got, name, body)
		}
	}

	var parser = expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(strings.NewReader(body))
	if err != nil {
		t.Fatalf("TextToMetricFamilies() unexpected error = %v in:\n%s", err, body)
	}

	bootFamily, ok := families[metricNamePrefix+"boot_count"]
	if !ok {
		t.Fatalf("metrics output missing family %sboot_count in:\n%s", metricNamePrefix, body)
	}
	if len(bootFamily.GetMetric()) != 2 {
		t.Fatalf("boot_count family has %d samples, want 2", len(bootFamily.GetMetric()))
	}
	for _, sample := range bootFamily.GetMetric() {
		if len(sample.GetLabel()) != 1 || sample.GetLabel()[0].GetName() != "node_id" {
			t.Fatalf("boot_count sample has unexpected labels %v", sample.GetLabel())
		}
		if sample.GetGauge().GetValue() != float64(bootCount) {
			t.Errorf("boot_count sample value = %v, want %d", sample.GetGauge().GetValue(), bootCount)
		}
		// The escaped label must round-trip back to the original node id.
		if want := sample.GetLabel()[0].GetValue(); want != nodeID && want != "station-beta" {
			t.Errorf("boot_count node_id label = %q, want %q or %q", want, nodeID, "station-beta")
		}
	}

	receivedFamily, ok := families[metricNamePrefix+"received_timestamp_seconds"]
	if !ok {
		t.Fatalf("metrics output missing family %sreceived_timestamp_seconds in:\n%s", metricNamePrefix, body)
	}
	if len(receivedFamily.GetMetric()) != 2 {
		t.Fatalf("received_timestamp_seconds family has %d samples, want 2", len(receivedFamily.GetMetric()))
	}
	for _, sample := range receivedFamily.GetMetric() {
		if sample.GetGauge().GetValue() != float64(receivedAt.Unix()) {
			t.Errorf("received_timestamp_seconds value = %v, want %d", sample.GetGauge().GetValue(), receivedAt.Unix())
		}
	}

	// Absent fields must not be exported.
	if _, ok := families[metricNamePrefix+"reset_reason"]; ok {
		t.Errorf("metrics output exported absent reset_reason field in:\n%s", body)
	}
}

func TestHandlerServeHTTPRejectsNonGet(t *testing.T) {
	handler, err := New(HandlerParams{Store: status.NewStore()})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/metrics", nil))

	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("ServeHTTP() status = %d, want %d", recorder.Code, http.StatusMethodNotAllowed)
	}
}
