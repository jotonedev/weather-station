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
	"weather-station/data-ingest/controller/weatherstation"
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

func TestHandlerServeHTTPNodeTelemetry(t *testing.T) {
	now := time.Now().UTC()
	readingTime := now.Add(-45 * time.Second)
	telemetryStore := weatherstation.NewTelemetryStoreWithLimits(256, 24*time.Hour, func() time.Time { return now })

	anemoStatus := int32(32)
	anemoAGC := int32(105)
	anemoVar := int32(4)
	vaneStatus := int32(48)
	rainStatus := int32(32)
	healthFlags := int32(1 | 2 | 4 | 8 | 128) // AHT, BMP, rain cal OK; rain_jam active; PMS humidity inhibited
	rxRSSI := int32(-72)

	telemetryStore.Update(weatherstation.NodeTelemetry{
		NodeID:           "station-alpha",
		Timestamp:        readingTime,
		AnemoStatus:      &anemoStatus,
		AnemoAGC:         &anemoAGC,
		AnemoAGCVariance: &anemoVar,
		VaneStatus:       &vaneStatus,
		RainStatus:       &rainStatus,
		HealthFlags:      &healthFlags,
		RxRSSI:           &rxRSSI,
	})

	handler, err := New(HandlerParams{
		Store:     status.NewStore(),
		Telemetry: telemetryStore,
	})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("ServeHTTP() status = %d, want %d", recorder.Code, http.StatusOK)
	}

	var parser = expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(strings.NewReader(recorder.Body.String()))
	if err != nil {
		t.Fatalf("TextToMetricFamilies() unexpected error = %v", err)
	}

	for name, want := range map[string]float64{
		nodeMetricPrefix + "anemo_status":           1,
		nodeMetricPrefix + "anemo_agc":              105,
		nodeMetricPrefix + "anemo_agc_variance":     4,
		nodeMetricPrefix + "vane_status":            3,
		nodeMetricPrefix + "rain_status":            1,
		nodeMetricPrefix + "rx_rssi":                -72,
		nodeMetricPrefix + "pms_humidity_inhibited": 1,
	} {
		fam, ok := families[name]
		if !ok || len(fam.GetMetric()) != 1 {
			t.Fatalf("metric %s missing or wrong sample count: %+v", name, fam)
		}
		if got := fam.GetMetric()[0].GetGauge().GetValue(); got != want {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}

	faultFam, ok := families[nodeMetricPrefix+"sensor_fault"]
	if !ok || len(faultFam.GetMetric()) != 6 {
		t.Fatalf("sensor_fault missing or wrong sample count: %+v", faultFam)
	}
	for _, sample := range faultFam.GetMetric() {
		var faultName string
		for _, lbl := range sample.GetLabel() {
			if lbl.GetName() == "fault" {
				faultName = lbl.GetValue()
			}
		}
		want := 0.0
		if faultName == "rain_jam" {
			want = 1.0
		}
		if got := sample.GetGauge().GetValue(); got != want {
			t.Errorf("sensor_fault{fault=%q} = %v, want %v", faultName, got, want)
		}
	}

	ageFam, ok := families[nodeMetricPrefix+"reading_age_seconds"]
	if !ok || len(ageFam.GetMetric()) != 1 {
		t.Fatalf("reading_age_seconds missing or wrong sample count: %+v", ageFam)
	}
	if got := ageFam.GetMetric()[0].GetGauge().GetValue(); got < 40 || got > 60 {
		t.Errorf("reading_age_seconds = %v, want ~45", got)
	}
}

func TestHandlerServeHTTPNodeTelemetryStaleness(t *testing.T) {
	baseTime := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)

	tests := []struct {
		name           string
		zeroTimestamp  bool
		age            time.Duration
		wantAge        bool
		wantAgeSeconds float64
		wantLiveGauges bool
	}{
		{
			name:           "fresh reading exports live gauges",
			age:            45 * time.Second,
			wantAge:        true,
			wantAgeSeconds: 45,
			wantLiveGauges: true,
		},
		{
			name:           "exact max age boundary exports live gauges",
			age:            defaultTelemetryMaxAge,
			wantAge:        true,
			wantAgeSeconds: defaultTelemetryMaxAge.Seconds(),
			wantLiveGauges: true,
		},
		{
			name:           "stale reading omits live gauges but keeps reading age",
			age:            defaultTelemetryMaxAge + time.Second,
			wantAge:        true,
			wantAgeSeconds: (defaultTelemetryMaxAge + time.Second).Seconds(),
			wantLiveGauges: false,
		},
		{
			name:           "future clock skew clamps age to zero and exports live gauges",
			age:            -30 * time.Second,
			wantAge:        true,
			wantAgeSeconds: 0,
			wantLiveGauges: true,
		},
		{
			name:           "zero timestamp omits reading age and live gauges",
			zeroTimestamp:  true,
			wantAge:        false,
			wantLiveGauges: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clock := func() time.Time { return baseTime }
			telemetryStore := weatherstation.NewTelemetryStoreWithLimits(256, 24*time.Hour, clock)

			anemoStatus := int32(32)
			anemoAGC := int32(50)
			rxRSSI := int32(-77)
			rxLQI := int32(46)
			healthFlags := int32(1 | 2 | 4)

			ts := baseTime.Add(-tt.age)
			if tt.zeroTimestamp {
				ts = time.Time{}
			}
			telemetryStore.Update(weatherstation.NodeTelemetry{
				NodeID:      "weather-mast",
				Timestamp:   ts,
				AnemoStatus: &anemoStatus,
				AnemoAGC:    &anemoAGC,
				RxRSSI:      &rxRSSI,
				RxLQI:       &rxLQI,
				HealthFlags: &healthFlags,
			})

			handler, err := New(HandlerParams{
				Store:     status.NewStore(),
				Telemetry: telemetryStore,
				Now:       clock,
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
			if recorder.Code != http.StatusOK {
				t.Fatalf("ServeHTTP() status = %d, want %d", recorder.Code, http.StatusOK)
			}

			parser := expfmt.NewTextParser(model.UTF8Validation)
			families, err := parser.TextToMetricFamilies(strings.NewReader(recorder.Body.String()))
			if err != nil {
				t.Fatalf("TextToMetricFamilies() unexpected error = %v", err)
			}

			ageFam, ok := families[nodeMetricPrefix+"reading_age_seconds"]
			if ok != tt.wantAge {
				t.Fatalf("reading_age_seconds exported = %v, want %v", ok, tt.wantAge)
			}
			if tt.wantAge {
				if len(ageFam.GetMetric()) != 1 {
					t.Fatalf("reading_age_seconds wrong sample count: %+v", ageFam)
				}
				if got := ageFam.GetMetric()[0].GetGauge().GetValue(); got != tt.wantAgeSeconds {
					t.Errorf("reading_age_seconds = %v, want %v", got, tt.wantAgeSeconds)
				}
			}

			for _, name := range []string{
				nodeMetricPrefix + "anemo_status",
				nodeMetricPrefix + "anemo_agc",
				nodeMetricPrefix + "rx_rssi",
				nodeMetricPrefix + "rx_lqi",
				nodeMetricPrefix + "sensor_fault",
			} {
				_, exists := families[name]
				if exists != tt.wantLiveGauges {
					t.Errorf("metric %s exported = %v, want %v", name, exists, tt.wantLiveGauges)
				}
			}
		})
	}
}

func TestHandlerServeHTTPTransitionsFreshToStale(t *testing.T) {
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	telemetryStore := weatherstation.NewTelemetryStoreWithLimits(256, 24*time.Hour, clock)

	anemoAGC := int32(55)
	rxRSSI := int32(-70)
	healthFlags := int32(1 | 2 | 4)
	telemetryStore.Update(weatherstation.NodeTelemetry{
		NodeID:      "weather-mast",
		Timestamp:   now,
		AnemoAGC:    &anemoAGC,
		RxRSSI:      &rxRSSI,
		HealthFlags: &healthFlags,
	})

	handler, err := New(HandlerParams{
		Store:     status.NewStore(),
		Telemetry: telemetryStore,
		Now:       clock,
	})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	scrape := func() (map[string]bool, float64, bool) {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("ServeHTTP() status = %d, want %d", rec.Code, http.StatusOK)
		}
		parser := expfmt.NewTextParser(model.UTF8Validation)
		families, parseErr := parser.TextToMetricFamilies(strings.NewReader(rec.Body.String()))
		if parseErr != nil {
			t.Fatalf("TextToMetricFamilies() unexpected error = %v", parseErr)
		}
		present := make(map[string]bool, len(families))
		for k := range families {
			present[k] = true
		}
		ageFam, ok := families[nodeMetricPrefix+"reading_age_seconds"]
		if !ok || len(ageFam.GetMetric()) != 1 {
			return present, 0, false
		}
		return present, ageFam.GetMetric()[0].GetGauge().GetValue(), true
	}

	first, _, _ := scrape()
	if !first[nodeMetricPrefix+"anemo_agc"] {
		t.Fatal("fresh scrape did not export anemo_agc")
	}

	now = now.Add(defaultTelemetryMaxAge + time.Second)
	second, gotAge, hasAge := scrape()
	if second[nodeMetricPrefix+"anemo_agc"] {
		t.Fatal("stale scrape still exported anemo_agc")
	}
	if second[nodeMetricPrefix+"rx_rssi"] {
		t.Fatal("stale scrape still exported rx_rssi")
	}
	if second[nodeMetricPrefix+"sensor_fault"] {
		t.Fatal("stale scrape still exported sensor_fault")
	}
	if !hasAge {
		t.Fatal("stale scrape missing reading_age_seconds")
	}
	if gotAge != (defaultTelemetryMaxAge + time.Second).Seconds() {
		t.Errorf("reading_age_seconds = %v, want %v", gotAge, (defaultTelemetryMaxAge + time.Second).Seconds())
	}
}

func TestNormalizeMagnetStatus(t *testing.T) {
	tests := []struct {
		name string
		raw  *int32
		want *int32
	}{
		{name: "nil stays nil", raw: nil, want: nil},
		{name: "no magnet", raw: new(int32(0)), want: new(magnetStatusNoMagnet)},
		{name: "ok 32", raw: new(int32(32)), want: new(magnetStatusOK)},
		{name: "ok with reserved bits 103", raw: new(int32(103)), want: new(magnetStatusOK)},
		{name: "too strong 40", raw: new(int32(40)), want: new(magnetStatusTooStrong)},
		{name: "too weak 48", raw: new(int32(48)), want: new(magnetStatusTooWeak)},
		{name: "i2c error 128", raw: new(int32(128)), want: new(magnetStatusI2CError)},
		{name: "i2c error 255", raw: new(int32(255)), want: new(magnetStatusI2CError)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeMagnetStatus(tt.raw)
			if tt.want == nil {
				if got != nil {
					t.Fatalf("normalizeMagnetStatus() = %v, want nil", *got)
				}
				return
			}
			if got == nil || *got != *tt.want {
				t.Fatalf("normalizeMagnetStatus() = %v, want %d", got, *tt.want)
			}
		})
	}
}
