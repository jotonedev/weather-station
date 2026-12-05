package metrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
	"go.uber.org/mock/gomock"
	"go.uber.org/zap"

	commonDB "weather-station/common/database"
	commonmetrics "weather-station/common/metrics"
	"weather-station/common/mocks"
	"weather-station/common/pb"
	database "weather-station/frontend/gateway/database"
	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

func newTestGateway(t *testing.T, readingClient *mocks.MockReadingDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient) *database.Gateway {
	t.Helper()
	gateway, err := database.New(database.GatewayParams{
		Logger:        zap.NewNop(),
		Config:        commonDB.Config{Address: "127.0.0.1:8090"},
		ReadingClient: readingClient,
		NodeClient:    nodeClient,
	})
	if err != nil {
		t.Fatalf("database.New() unexpected error = %v", err)
	}
	return gateway
}

func newHandler(t *testing.T, readingClient *mocks.MockReadingDatabaseServiceClient, nodeClient *mocks.MockNodeDatabaseServiceClient) *Handler {
	t.Helper()
	handler, err := New(HandlerParams{
		Logger:   zap.NewNop(),
		Database: newTestGateway(t, readingClient, nodeClient),
	})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}
	return handler
}

// stripReadingAge removes the wall-clock based age samples so two scrapes
// taken at different instants stay comparable in the determinism check.
func stripReadingAge(body string) string {
	const prefix = metricNamePrefix + "reading_age_seconds{"
	var kept []string
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, prefix) {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

// The node id contains a quote and a backslash to exercise label escaping.
const escapingNodeID = "station \"alpha\"\\beta"

func scrape(t *testing.T, handler *Handler) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("ServeHTTP() status = %d, want %d", recorder.Code, http.StatusOK)
	}
	return recorder.Body.String()
}

func parseFamilies(t *testing.T, body string) map[string]*dto.MetricFamily {
	t.Helper()
	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(strings.NewReader(body))
	if err != nil {
		t.Fatalf("TextToMetricFamilies() unexpected error = %v in:\n%s", err, body)
	}
	return families
}

func TestHandlerServeHTTP(t *testing.T) {
	ctrl := gomock.NewController(t)
	readingClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
	nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)

	now := time.Now().UTC()
	bootCount := int32(7)
	bufferDropped := int32(3)
	rxRssi := int32(-70)
	rxLqi := int32(60)
	ackRssi := int32(-65)
	ackLqi := int32(65)
	// All sensors healthy with rain jam, PMS timeout, and PMS error active.
	healthFlags := int32(0x3F)

	nodeClient.EXPECT().
		ListNodeCoordinates(gomock.Any(), gomock.Any()).
		Return(&protodatabasev1.ListNodeCoordinatesResponse{
			Nodes: []*protodatabasev1.NodeCoordinates{
				{NodeId: escapingNodeID},
				{NodeId: "station-beta"},
			},
		}, nil).
		AnyTimes()

	readingClient.EXPECT().
		GetLatestReadings(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, in *protodatabasev1.GetLatestReadingsRequest, opts ...any) (*protodatabasev1.GetLatestReadingsResponse, error) {
			if in.NodeId == escapingNodeID {
				return &protodatabasev1.GetLatestReadingsResponse{
					Readings: []*protodatabasev1.Reading{
						{
							NodeId:        escapingNodeID,
							Timestamp:     pb.Time(now.Add(-90 * time.Second)),
							BootCount:     &bootCount,
							BufferDropped: &bufferDropped,
							RxRssi:        &rxRssi,
							RxLqi:         &rxLqi,
							AckRssi:       &ackRssi,
							AckLqi:        &ackLqi,
							HealthFlags:   &healthFlags,
						},
					},
				}, nil
			}
			// station-beta has no readings yet.
			return &protodatabasev1.GetLatestReadingsResponse{}, nil
		}).
		AnyTimes()

	handler := newHandler(t, readingClient, nodeClient)

	body := scrape(t, handler)

	// The exposition must be deterministic across scrapes so map iteration
	// order cannot leak into the output.
	secondBody := scrape(t, handler)
	if stripReadingAge(secondBody) != stripReadingAge(body) {
		t.Errorf("metrics output not deterministic:\nfirst:\n%s\nsecond:\n%s", body, secondBody)
	}

	// Each family must emit exactly one HELP and TYPE line even with two nodes.
	for _, family := range []string{"boot_count", "rx_rssi", "sensor_fault", "reading_age_seconds"} {
		name := metricNamePrefix + family
		if got := strings.Count(body, "# TYPE "+name+" "); got != 1 {
			t.Errorf("metrics output has %d TYPE lines for %s, want 1 in:\n%s", got, name, body)
		}
		if got := strings.Count(body, "# HELP "+name+" "); got != 1 {
			t.Errorf("metrics output has %d HELP lines for %s, want 1 in:\n%s", got, name, body)
		}
	}

	families := parseFamilies(t, body)

	bootFamily, ok := families[metricNamePrefix+"boot_count"]
	if !ok {
		t.Fatalf("metrics output missing family %sboot_count in:\n%s", metricNamePrefix, body)
	}
	if len(bootFamily.GetMetric()) != 1 {
		t.Fatalf("boot_count family has %d samples, want 1", len(bootFamily.GetMetric()))
	}
	bootSample := bootFamily.GetMetric()[0]
	if len(bootSample.GetLabel()) != 1 || bootSample.GetLabel()[0].GetName() != "node_id" {
		t.Fatalf("boot_count sample has unexpected labels %v", bootSample.GetLabel())
	}
	// The escaped label must round-trip back to the original node id.
	if got := bootSample.GetLabel()[0].GetValue(); got != escapingNodeID {
		t.Errorf("boot_count node_id label = %q, want %q", got, escapingNodeID)
	}
	if got := bootSample.GetGauge().GetValue(); got != float64(bootCount) {
		t.Errorf("boot_count sample value = %v, want %d", got, bootCount)
	}

	rxRssiSample, ok := families[metricNamePrefix+"rx_rssi"]
	if !ok {
		t.Fatalf("metrics output missing family %srx_rssi in:\n%s", metricNamePrefix, body)
	}
	if len(rxRssiSample.GetMetric()) != 1 || rxRssiSample.GetMetric()[0].GetGauge().GetValue() != float64(rxRssi) {
		t.Fatalf("rx_rssi samples = %+v, want one sample of %d", rxRssiSample.GetMetric(), rxRssi)
	}

	faultFamily, ok := families[metricNamePrefix+"sensor_fault"]
	if !ok {
		t.Fatalf("metrics output missing family %ssensor_fault in:\n%s", metricNamePrefix, body)
	}
	wantFaults := map[string]float64{
		"aht20": 0, "bmp180": 0, "rain_calibration": 0,
		"rain_jam": 1, "pms_timeout": 1, "pms_error": 1,
	}
	for _, sample := range faultFamily.GetMetric() {
		labels := map[string]string{}
		for _, label := range sample.GetLabel() {
			labels[label.GetName()] = label.GetValue()
		}
		// The escaped node id label must round-trip back to the original id.
		if labels["node_id"] != escapingNodeID {
			t.Errorf("sensor_fault node_id label = %q, want %q", labels["node_id"], escapingNodeID)
		}
		fault := labels["fault"]
		wantValue, known := wantFaults[fault]
		if !known {
			t.Errorf("sensor_fault exported unexpected fault %q", fault)
			continue
		}
		if got := sample.GetGauge().GetValue(); got != wantValue {
			t.Errorf("sensor_fault %q value = %v, want %v", fault, got, wantValue)
		}
		delete(wantFaults, fault)
	}
	for fault, wantValue := range wantFaults {
		t.Errorf("sensor_fault family missing fault %q (want %v) in:\n%s", fault, wantValue, body)
	}

	// Nodes without a reading must not produce metric lines.
	for name, family := range families {
		for _, sample := range family.GetMetric() {
			for _, label := range sample.GetLabel() {
				if label.GetValue() == "station-beta" {
					t.Errorf("family %s exported a sample for the node without readings", name)
				}
			}
		}
	}

	// The reading age reflects the wall-clock gap between the reading and the
	// scrape.
	ageFamily, ok := families[metricNamePrefix+"reading_age_seconds"]
	if !ok {
		t.Fatalf("metrics output missing family %sreading_age_seconds in:\n%s", metricNamePrefix, body)
	}
	if len(ageFamily.GetMetric()) != 1 {
		t.Fatalf("reading_age_seconds family has %d samples, want 1", len(ageFamily.GetMetric()))
	}
	if age := ageFamily.GetMetric()[0].GetGauge().GetValue(); age < 85 || age > 100 {
		t.Errorf("reading age = %f, want between 85 and 100", age)
	}
}

func TestHandlerServeHTTPDatabaseError(t *testing.T) {
	ctrl := gomock.NewController(t)
	readingClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
	nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)

	nodeClient.EXPECT().
		ListNodeCoordinates(gomock.Any(), gomock.Any()).
		Return(nil, errors.New("connection failed"))

	handler := newHandler(t, readingClient, nodeClient)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("ServeHTTP() status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestHandlerServeHTTPRejectsNonGet(t *testing.T) {
	ctrl := gomock.NewController(t)
	readingClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
	nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)

	handler := newHandler(t, readingClient, nodeClient)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/metrics", nil))

	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("ServeHTTP() status = %d, want %d", recorder.Code, http.StatusMethodNotAllowed)
	}
}

func int32Ptr(value int32) *int32 {
	return &value
}

func TestActiveFaults(t *testing.T) {
	testCases := []struct {
		name  string
		flags *int32
		want  []string
	}{
		{name: "nil flags", flags: nil, want: nil},
		{name: "healthy", flags: int32Ptr(0x07), want: []string{}},
		{name: "ok sensors with jam", flags: int32Ptr(0x09), want: []string{"bmp180", "rain_calibration", "rain_jam"}},
		{name: "all sensors faulty", flags: int32Ptr(0x00), want: []string{"aht20", "bmp180", "rain_calibration"}},
		{name: "jam and pms faults", flags: int32Ptr(0x3F), want: []string{"rain_jam", "pms_timeout", "pms_error"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got := commonmetrics.ActiveFaults(testCase.flags)
			if !slices.Equal(got, testCase.want) {
				t.Errorf("ActiveFaults() = %q, want %q", got, testCase.want)
			}
		})
	}
}
