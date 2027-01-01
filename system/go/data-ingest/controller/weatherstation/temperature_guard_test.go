package weatherstation

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.uber.org/mock/gomock"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"google.golang.org/grpc"

	commonDB "weather-station/common/database"
	"weather-station/common/mocks"
	database "weather-station/data-ingest/gateway/database"
	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

func TestTemperatureGuardRateOfChangeAndStepConfirm(t *testing.T) {
	baseTime := time.Date(2027, 1, 1, 19, 0, 0, 0, time.UTC)
	f32 := func(v float32) *float32 { return &v }

	guard := newTemperatureGuard()

	// Seed baseline at 4.9 C.
	plan := guard.evaluate([]Reading{{NodeID: "mast", Timestamp: baseTime, Temperature: f32(4.9)}})
	if len(plan.spikes) != 0 {
		t.Fatalf("seed reading flagged as spike: %+v", plan.spikes)
	}
	guard.commit(plan)

	// Normal 3-minute drift passes.
	plan = guard.evaluate([]Reading{{NodeID: "mast", Timestamp: baseTime.Add(3 * time.Minute), Temperature: f32(5.2)}})
	if len(plan.spikes) != 0 {
		t.Fatalf("normal drift flagged as spike: %+v", plan.spikes)
	}
	guard.commit(plan)

	// Single +25 C jump in 3 minutes is flagged as a spike.
	plan = guard.evaluate([]Reading{{NodeID: "mast", Timestamp: baseTime.Add(6 * time.Minute), Temperature: f32(30.0)}})
	if len(plan.spikes) != 1 {
		t.Fatalf("spikes = %d, want 1", len(plan.spikes))
	}
	guard.commit(plan)

	// Duplicate retry at the exact same timestamp must not self-confirm.
	plan = guard.evaluate([]Reading{{NodeID: "mast", Timestamp: baseTime.Add(6 * time.Minute), Temperature: f32(30.0)}})
	if len(plan.spikes) != 1 {
		t.Fatalf("duplicate timestamp confirmed spike; spikes = %d, want 1", len(plan.spikes))
	}
	guard.commit(plan)

	// Return to normal near 5.2 C passes immediately and clears pending step.
	plan = guard.evaluate([]Reading{{NodeID: "mast", Timestamp: baseTime.Add(9 * time.Minute), Temperature: f32(5.0)}})
	if len(plan.spikes) != 0 {
		t.Fatalf("recovery reading flagged as spike: %+v", plan.spikes)
	}
	guard.commit(plan)

	// Real step change (e.g. moved indoors to 22 C): first sample stripped, second confirms.
	plan = guard.evaluate([]Reading{{NodeID: "mast", Timestamp: baseTime.Add(12 * time.Minute), Temperature: f32(22.0)}})
	if len(plan.spikes) != 1 {
		t.Fatalf("first step reading spikes = %d, want 1", len(plan.spikes))
	}
	guard.commit(plan)

	plan = guard.evaluate([]Reading{{NodeID: "mast", Timestamp: baseTime.Add(15 * time.Minute), Temperature: f32(22.3)}})
	if len(plan.spikes) != 0 {
		t.Fatalf("second step reading should confirm baseline, got spikes: %+v", plan.spikes)
	}
	guard.commit(plan)

	// After > 30 min gap, jump check resets and accepts immediately.
	plan = guard.evaluate([]Reading{{NodeID: "mast", Timestamp: baseTime.Add(50 * time.Minute), Temperature: f32(2.0)}})
	if len(plan.spikes) != 0 {
		t.Fatalf("reading after long outage flagged as spike: %+v", plan.spikes)
	}
	guard.commit(plan)

	// Out-of-order older reading passes without overwriting newer baseline (2.0 C at +50m).
	plan = guard.evaluate([]Reading{{NodeID: "mast", Timestamp: baseTime.Add(40 * time.Minute), Temperature: f32(20.0)}})
	if len(plan.spikes) != 0 {
		t.Fatalf("out-of-order reading flagged as spike: %+v", plan.spikes)
	}
	guard.commit(plan)

	// Follow-up at +53m jumping to 20.0 C must still be flagged against the preserved 2.0 C baseline.
	plan = guard.evaluate([]Reading{{NodeID: "mast", Timestamp: baseTime.Add(53 * time.Minute), Temperature: f32(20.0)}})
	if len(plan.spikes) != 1 {
		t.Fatalf("baseline was overwritten by out-of-order reading; spikes = %d, want 1", len(plan.spikes))
	}
}

func TestTemperatureGuardEvictsOldestAtCapacity(t *testing.T) {
	baseTime := time.Date(2027, 1, 1, 19, 0, 0, 0, time.UTC)
	f32 := func(v float32) *float32 { return &v }

	guard := newTemperatureGuard()
	guard.maxEntries = 2

	for _, entry := range []struct {
		nodeID string
		ts     time.Time
		temp   float32
	}{
		{"node-old", baseTime, 5.0},
		{"node-mid", baseTime.Add(1 * time.Minute), 10.0},
		{"node-new", baseTime.Add(2 * time.Minute), 15.0},
	} {
		plan := guard.evaluate([]Reading{{NodeID: entry.nodeID, Timestamp: entry.ts, Temperature: f32(entry.temp)}})
		guard.commit(plan)
	}

	// node-old was evicted, so a +25 C jump at +3m seeds fresh without spiking.
	plan := guard.evaluate([]Reading{{NodeID: "node-old", Timestamp: baseTime.Add(3 * time.Minute), Temperature: f32(30.0)}})
	if len(plan.spikes) != 0 {
		t.Fatalf("evicted node-old unexpectedly spiked: %+v", plan.spikes)
	}
	// node-new was retained, so a +25 C jump at +3m is flagged as a spike.
	plan = guard.evaluate([]Reading{{NodeID: "node-new", Timestamp: baseTime.Add(3 * time.Minute), Temperature: f32(40.0)}})
	if len(plan.spikes) != 1 {
		t.Fatalf("retained node-new spikes = %d, want 1", len(plan.spikes))
	}
}

func TestControllerStripsTemperatureSpikeAndPreservesOtherFields(t *testing.T) {
	baseTime := time.Date(2027, 1, 1, 19, 0, 0, 0, time.UTC)
	f32 := func(v float32) *float32 { return &v }

	ctrl := gomock.NewController(t)
	mockClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)

	var stored []*protodatabasev1.Reading
	mockClient.EXPECT().
		StoreReadings(gomock.Any(), gomock.AssignableToTypeOf(&protodatabasev1.StoreReadingsRequest{})).
		Times(2).
		DoAndReturn(func(_ context.Context, in *protodatabasev1.StoreReadingsRequest, _ ...grpc.CallOption) (*protodatabasev1.StoreReadingsResponse, error) {
			stored = append(stored, in.Readings...)
			return &protodatabasev1.StoreReadingsResponse{Stored: uint64(len(in.Readings))}, nil
		})

	dbGateway, err := database.New(database.GatewayParams{
		Logger: zap.NewNop(),
		Config: commonDB.Config{Address: "127.0.0.1:8090"},
		Client: mockClient,
	})
	if err != nil {
		t.Fatalf("database.New() unexpected error = %v", err)
	}

	core, logs := observer.New(zap.WarnLevel)
	controller, err := New(ControllerParams{
		Logger:   zap.New(core),
		Database: dbGateway,
	})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	// First reading seeds baseline at 4.9 C.
	if err := controller.StoreReading(context.Background(), Reading{
		NodeID:      "weather-mast",
		Timestamp:   baseTime,
		Temperature: f32(4.9),
		Humidity:    f32(100),
		Rain1h:      f32(0.75),
	}); err != nil {
		t.Fatalf("StoreReading() seed unexpected error = %v", err)
	}

	// Second reading spikes to 35.0 C (+30.1 C in 3 min): Temperature stripped, Rain/Humidity preserved, Status DEGRADED.
	if err := controller.StoreReading(context.Background(), Reading{
		NodeID:      "weather-mast",
		Timestamp:   baseTime.Add(3 * time.Minute),
		Temperature: f32(35.0),
		Humidity:    f32(95.0),
		Rain1h:      f32(1.5),
	}); err != nil {
		t.Fatalf("StoreReading() spike unexpected error = %v", err)
	}

	if len(stored) != 2 {
		t.Fatalf("stored count = %d, want 2", len(stored))
	}
	if stored[0].Temperature == nil || *stored[0].Temperature != 4.9 {
		t.Fatalf("stored[0].Temperature = %v, want 4.9", stored[0].Temperature)
	}
	if stored[1].Temperature != nil {
		t.Fatalf("stored[1].Temperature = %v, want nil (stripped)", *stored[1].Temperature)
	}
	if stored[1].Rain1H == nil || *stored[1].Rain1H != 1.5 {
		t.Fatalf("stored[1].Rain1H = %v, want 1.5 preserved", stored[1].Rain1H)
	}
	if stored[1].GetStatus() != protodatabasev1.ReadingStatus_READING_STATUS_DEGRADED {
		t.Fatalf("stored[1].Status = %v, want DEGRADED", stored[1].GetStatus())
	}
	if logs.Len() != 1 {
		t.Fatalf("warn log count = %d, want 1", logs.Len())
	}
}

func TestControllerTemperatureGuardDoesNotCommitOnDBFailure(t *testing.T) {
	baseTime := time.Date(2027, 1, 1, 19, 0, 0, 0, time.UTC)
	f32 := func(v float32) *float32 { return &v }

	ctrl := gomock.NewController(t)
	mockClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
	var stored []*protodatabasev1.Reading
	gomock.InOrder(
		mockClient.EXPECT().
			StoreReadings(gomock.Any(), gomock.Any()).
			Return(nil, errors.New("db unavailable")),
		mockClient.EXPECT().
			StoreReadings(gomock.Any(), gomock.AssignableToTypeOf(&protodatabasev1.StoreReadingsRequest{})).
			DoAndReturn(func(_ context.Context, in *protodatabasev1.StoreReadingsRequest, _ ...grpc.CallOption) (*protodatabasev1.StoreReadingsResponse, error) {
				stored = append(stored, in.Readings...)
				return &protodatabasev1.StoreReadingsResponse{Stored: uint64(len(in.Readings))}, nil
			}),
	)

	dbGateway, err := database.New(database.GatewayParams{
		Logger: zap.NewNop(),
		Config: commonDB.Config{Address: "127.0.0.1:8090"},
		Client: mockClient,
	})
	if err != nil {
		t.Fatalf("database.New() unexpected error = %v", err)
	}

	controller, err := New(ControllerParams{
		Logger:   zap.NewNop(),
		Database: dbGateway,
	})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	err = controller.StoreReading(context.Background(), Reading{
		NodeID:      "weather-mast",
		Timestamp:   baseTime,
		Temperature: f32(20.0),
	})
	if err == nil {
		t.Fatal("expected DB error, got nil")
	}

	// Follow-up at +1m with 5.0 C must be accepted as OKAY since the failed 20.0 C write was not committed.
	if err := controller.StoreReading(context.Background(), Reading{
		NodeID:      "weather-mast",
		Timestamp:   baseTime.Add(1 * time.Minute),
		Temperature: f32(5.0),
	}); err != nil {
		t.Fatalf("StoreReading() follow-up unexpected error = %v", err)
	}
	if len(stored) != 1 || stored[0].Temperature == nil || *stored[0].Temperature != 5.0 {
		t.Fatalf("stored = %+v, want single reading with Temperature 5.0", stored)
	}
	if stored[0].GetStatus() != protodatabasev1.ReadingStatus_READING_STATUS_OKAY {
		t.Fatalf("stored[0].Status = %v, want OKAY", stored[0].GetStatus())
	}
}

func TestControllerStoreReadingsBatchRateOfChange(t *testing.T) {
	baseTime := time.Date(2027, 1, 1, 19, 0, 0, 0, time.UTC)
	f32 := func(v float32) *float32 { return &v }

	testCases := []struct {
		name         string
		readings     []Reading
		wantTemps    []*float32
		wantStatuses []protodatabasev1.ReadingStatus
	}{
		{
			name: "chronological batch strips spike",
			readings: []Reading{
				{NodeID: "mast", Timestamp: baseTime, Temperature: f32(5.0)},
				{NodeID: "mast", Timestamp: baseTime.Add(3 * time.Minute), Temperature: f32(35.0)},
				{NodeID: "mast", Timestamp: baseTime.Add(6 * time.Minute), Temperature: f32(5.3)},
			},
			wantTemps: []*float32{f32(5.0), nil, f32(5.3)},
			wantStatuses: []protodatabasev1.ReadingStatus{
				protodatabasev1.ReadingStatus_READING_STATUS_OKAY,
				protodatabasev1.ReadingStatus_READING_STATUS_DEGRADED,
				protodatabasev1.ReadingStatus_READING_STATUS_OKAY,
			},
		},
		{
			name: "unsorted batch evaluates chronologically and strips original index",
			readings: []Reading{
				{NodeID: "mast", Timestamp: baseTime.Add(6 * time.Minute), Temperature: f32(5.3)},
				{NodeID: "mast", Timestamp: baseTime.Add(3 * time.Minute), Temperature: f32(35.0)},
				{NodeID: "mast", Timestamp: baseTime, Temperature: f32(5.0)},
			},
			wantTemps: []*float32{f32(5.3), nil, f32(5.0)},
			wantStatuses: []protodatabasev1.ReadingStatus{
				protodatabasev1.ReadingStatus_READING_STATUS_OKAY,
				protodatabasev1.ReadingStatus_READING_STATUS_DEGRADED,
				protodatabasev1.ReadingStatus_READING_STATUS_OKAY,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)

			var stored []*protodatabasev1.Reading
			mockClient.EXPECT().
				StoreReadings(gomock.Any(), gomock.AssignableToTypeOf(&protodatabasev1.StoreReadingsRequest{})).
				DoAndReturn(func(_ context.Context, in *protodatabasev1.StoreReadingsRequest, _ ...grpc.CallOption) (*protodatabasev1.StoreReadingsResponse, error) {
					stored = in.Readings
					return &protodatabasev1.StoreReadingsResponse{Stored: uint64(len(in.Readings))}, nil
				})

			dbGateway, err := database.New(database.GatewayParams{
				Logger: zap.NewNop(),
				Config: commonDB.Config{Address: "127.0.0.1:8090"},
				Client: mockClient,
			})
			if err != nil {
				t.Fatalf("database.New() unexpected error = %v", err)
			}

			controller, err := New(ControllerParams{
				Logger:   zap.NewNop(),
				Database: dbGateway,
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			if err := controller.StoreReadings(context.Background(), tc.readings); err != nil {
				t.Fatalf("StoreReadings() unexpected error = %v", err)
			}
			if len(stored) != len(tc.wantTemps) {
				t.Fatalf("stored len = %d, want %d", len(stored), len(tc.wantTemps))
			}
			for i := range tc.wantTemps {
				if tc.wantTemps[i] == nil {
					if stored[i].Temperature != nil {
						t.Fatalf("stored[%d].Temperature = %v, want nil", i, *stored[i].Temperature)
					}
				} else if stored[i].Temperature == nil || *stored[i].Temperature != *tc.wantTemps[i] {
					t.Fatalf("stored[%d].Temperature = %v, want %v", i, stored[i].Temperature, *tc.wantTemps[i])
				}
				if stored[i].GetStatus() != tc.wantStatuses[i] {
					t.Fatalf("stored[%d].Status = %v, want %v", i, stored[i].GetStatus(), tc.wantStatuses[i])
				}
			}
		})
	}
}
