package weatherstation

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"go.uber.org/fx/fxtest"
	"go.uber.org/mock/gomock"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"google.golang.org/grpc"

	commonDB "weather-station/common/database"
	"weather-station/common/errs"
	"weather-station/common/mocks"
	mqttctrl "weather-station/data-ingest/controller/mqtt"
	database "weather-station/data-ingest/gateway/database"
	mqttgw "weather-station/data-ingest/gateway/mqtt"
	ingestmocks "weather-station/data-ingest/mocks"
	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

func TestControllerStoreReading(t *testing.T) {
	testTime := time.Date(2026, 10, 10, 10, 0, 0, 0, time.UTC)
	beforeCall := time.Now().UTC()
	errGateway := errors.New("gateway failure")

	testCases := []struct {
		name        string
		reading     Reading
		setup       func(client *mocks.MockReadingDatabaseServiceClient)
		wantErr     bool
		expectedErr error
	}{
		{
			name: "success storing valid reading",
			reading: Reading{
				NodeID:    "station-alpha",
				Timestamp: testTime,
			},
			setup: func(client *mocks.MockReadingDatabaseServiceClient) {
				client.EXPECT().
					StoreReadings(gomock.Any(), gomock.AssignableToTypeOf(&protodatabasev1.StoreReadingsRequest{})).
					DoAndReturn(func(ctx context.Context, in *protodatabasev1.StoreReadingsRequest, opts ...grpc.CallOption) (*protodatabasev1.StoreReadingsResponse, error) {
						if len(in.Readings) != 1 {
							t.Fatalf("stored readings length = %d, want 1", len(in.Readings))
						}
						if in.Readings[0].NodeId != "station-alpha" {
							t.Fatalf("stored NodeId = %q, want station-alpha", in.Readings[0].NodeId)
						}
						return &protodatabasev1.StoreReadingsResponse{Stored: 1}, nil
					})
			},
			wantErr: false,
		},
		{
			name: "sets default timestamp when zero",
			reading: Reading{
				NodeID: "station-beta",
			},
			setup: func(client *mocks.MockReadingDatabaseServiceClient) {
				client.EXPECT().
					StoreReadings(gomock.Any(), gomock.AssignableToTypeOf(&protodatabasev1.StoreReadingsRequest{})).
					DoAndReturn(func(ctx context.Context, in *protodatabasev1.StoreReadingsRequest, opts ...grpc.CallOption) (*protodatabasev1.StoreReadingsResponse, error) {
						if len(in.Readings) != 1 {
							t.Fatalf("stored readings length = %d, want 1", len(in.Readings))
						}
						if in.Readings[0].Timestamp == nil {
							t.Fatal("expected timestamp to be populated, got nil")
						}
						timestamp := in.Readings[0].Timestamp.AsTime()
						if timestamp.Before(beforeCall) || timestamp.After(time.Now().UTC()) {
							t.Fatalf("default timestamp = %v, want between %v and now", timestamp, beforeCall)
						}
						return &protodatabasev1.StoreReadingsResponse{Stored: 1}, nil
					})
			},
			wantErr: false,
		},
		{
			name: "missing node id returns error",
			reading: Reading{
				Timestamp: testTime,
			},
			setup:       func(client *mocks.MockReadingDatabaseServiceClient) {},
			wantErr:     true,
			expectedErr: errs.ErrMissingNodeID,
		},
		{
			name: "gateway error is wrapped",
			reading: Reading{
				NodeID:    "station-gamma",
				Timestamp: testTime,
			},
			setup: func(client *mocks.MockReadingDatabaseServiceClient) {
				client.EXPECT().
					StoreReadings(gomock.Any(), gomock.Any()).
					Return(nil, errGateway)
			},
			wantErr:     true,
			expectedErr: errGateway,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
			testCase.setup(mockClient)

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

			err = controller.StoreReading(context.Background(), testCase.reading)
			if testCase.wantErr {
				if err == nil {
					t.Fatal("StoreReading() want error, got nil")
				}
				if testCase.expectedErr != nil && !errors.Is(err, testCase.expectedErr) {
					t.Fatalf("StoreReading() error = %v, want %v", err, testCase.expectedErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("StoreReading() unexpected error = %v", err)
			}
		})
	}
}

func TestControllerStoreReadings(t *testing.T) {
	testTime := time.Date(2026, 10, 10, 10, 0, 0, 0, time.UTC)
	errGateway := errors.New("gateway batch failure")

	testCases := []struct {
		name        string
		readings    []Reading
		setup       func(client *mocks.MockReadingDatabaseServiceClient)
		wantErr     bool
		expectedErr error
	}{
		{
			name:     "empty batch returns without error",
			readings: nil,
			setup:    func(client *mocks.MockReadingDatabaseServiceClient) {},
			wantErr:  false,
		},
		{
			name: "success storing multiple readings",
			readings: []Reading{
				{NodeID: "station-1", Timestamp: testTime},
				{NodeID: "station-2", Timestamp: testTime},
			},
			setup: func(client *mocks.MockReadingDatabaseServiceClient) {
				client.EXPECT().
					StoreReadings(gomock.Any(), gomock.AssignableToTypeOf(&protodatabasev1.StoreReadingsRequest{})).
					DoAndReturn(func(ctx context.Context, in *protodatabasev1.StoreReadingsRequest, opts ...grpc.CallOption) (*protodatabasev1.StoreReadingsResponse, error) {
						if len(in.Readings) != 2 {
							t.Fatalf("stored readings length = %d, want 2", len(in.Readings))
						}
						if in.Readings[0].NodeId != "station-1" || in.Readings[1].NodeId != "station-2" {
							t.Fatalf("unexpected stored node ids: %v, %v", in.Readings[0].NodeId, in.Readings[1].NodeId)
						}
						return &protodatabasev1.StoreReadingsResponse{Stored: 2}, nil
					})
			},
			wantErr: false,
		},
		{
			name: "missing node id in batch returns error",
			readings: []Reading{
				{NodeID: "station-1", Timestamp: testTime},
				{Timestamp: testTime},
			},
			setup:       func(client *mocks.MockReadingDatabaseServiceClient) {},
			wantErr:     true,
			expectedErr: errs.ErrMissingNodeID,
		},
		{
			name: "gateway error is wrapped in batch",
			readings: []Reading{
				{NodeID: "station-1", Timestamp: testTime},
			},
			setup: func(client *mocks.MockReadingDatabaseServiceClient) {
				client.EXPECT().
					StoreReadings(gomock.Any(), gomock.Any()).
					Return(nil, errGateway)
			},
			wantErr:     true,
			expectedErr: errGateway,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
			testCase.setup(mockClient)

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

			err = controller.StoreReadings(context.Background(), testCase.readings)
			if testCase.wantErr {
				if err == nil {
					t.Fatal("StoreReadings() want error, got nil")
				}
				if testCase.expectedErr != nil && !errors.Is(err, testCase.expectedErr) {
					t.Fatalf("StoreReadings() error = %v, want %v", err, testCase.expectedErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("StoreReadings() unexpected error = %v", err)
			}
		})
	}
}

func TestControllerStoreReadingValidation(t *testing.T) {
	testTime := time.Date(2026, 10, 10, 10, 0, 0, 0, time.UTC)
	float32Value := func(v float32) *float32 { return &v }

	testCases := []struct {
		name        string
		reading     Reading
		wantErr     bool
		expectedErr error
		checkPB     func(t *testing.T, got *protodatabasev1.Reading)
	}{
		{
			name: "accepts reading with out-of-range health values",
			reading: Reading{
				NodeID:        "station-healthy",
				Timestamp:     testTime,
				Temperature:   float32Value(21.5),
				Humidity:      float32Value(55),
				AckLQI:        new(int32(255)),
				BootCount:     new(int32(-3)),
				BufferDropped: new(int32(65535)),
			},
			checkPB: func(t *testing.T, got *protodatabasev1.Reading) {
				if got.GetStatus() != protodatabasev1.ReadingStatus_READING_STATUS_OKAY {
					t.Fatalf("stored Status = %v, want OKAY", got.GetStatus())
				}
			},
		},
		{
			name: "accepts agc variance up to uint16 max for degraded magnets",
			reading: Reading{
				NodeID:           "station-degraded-magnet",
				Timestamp:        testTime,
				AnemoAGCVariance: new(int32(65535)),
				VaneAGCVariance:  new(int32(300)),
				RainAGCVariance:  new(int32(65535)),
			},
			checkPB: func(t *testing.T, got *protodatabasev1.Reading) {
				if got.GetStatus() != protodatabasev1.ReadingStatus_READING_STATUS_OKAY {
					t.Fatalf("stored Status = %v, want OKAY", got.GetStatus())
				}
			},
		},
		{
			name: "rejects agc variance above uint16 max",
			reading: Reading{
				NodeID:           "station-bad-variance",
				Timestamp:        testTime,
				AnemoAGCVariance: new(int32(65536)),
			},
			wantErr:     true,
			expectedErr: errs.ErrReadingOutOfRange,
		},
		{
			name: "accepts temperature at lower bound",
			reading: Reading{
				NodeID:      "station-cold-ok",
				Timestamp:   testTime,
				Temperature: float32Value(-20.0),
			},
			checkPB: func(t *testing.T, got *protodatabasev1.Reading) {
				if got.Temperature == nil || *got.Temperature != -20.0 {
					t.Fatalf("stored Temperature = %v, want -20.0", got.Temperature)
				}
			},
		},
		{
			name: "rejects temperature below lower bound",
			reading: Reading{
				NodeID:      "station-too-cold",
				Timestamp:   testTime,
				Temperature: float32Value(-20.1),
			},
			wantErr:     true,
			expectedErr: errs.ErrReadingOutOfRange,
		},
		{
			name: "accepts temperature at upper bound",
			reading: Reading{
				NodeID:      "station-hot-ok",
				Timestamp:   testTime,
				Temperature: float32Value(50.0),
			},
			checkPB: func(t *testing.T, got *protodatabasev1.Reading) {
				if got.Temperature == nil || *got.Temperature != 50.0 {
					t.Fatalf("stored Temperature = %v, want 50.0", got.Temperature)
				}
			},
		},
		{
			name: "rejects temperature above upper bound",
			reading: Reading{
				NodeID:      "station-too-hot",
				Timestamp:   testTime,
				Temperature: float32Value(50.1),
			},
			wantErr:     true,
			expectedErr: errs.ErrReadingOutOfRange,
		},
		{
			name: "rejects 62.5 temperature regression case",
			reading: Reading{
				NodeID:      "station-hot-spike",
				Timestamp:   testTime,
				Temperature: float32Value(62.5),
			},
			wantErr:     true,
			expectedErr: errs.ErrReadingOutOfRange,
		},
		{
			name: "rejects humidity above 100 percent",
			reading: Reading{
				NodeID:    "station-wet",
				Timestamp: testTime,
				Humidity:  float32Value(150),
			},
			wantErr:     true,
			expectedErr: errs.ErrReadingOutOfRange,
		},
		{
			name: "rejects negative wind speed",
			reading: Reading{
				NodeID:    "station-badwind",
				Timestamp: testTime,
				WindSpeed: float32Value(-5),
			},
			wantErr:     true,
			expectedErr: errs.ErrReadingOutOfRange,
		},
		{
			name: "rejects NaN temperature",
			reading: Reading{
				NodeID:      "station-nan",
				Timestamp:   testTime,
				Temperature: float32Value(float32(math.NaN())),
			},
			wantErr:     true,
			expectedErr: errs.ErrReadingOutOfRange,
		},
		{
			name: "rejects negative pm1_0",
			reading: Reading{
				NodeID:    "station-negpm",
				Timestamp: testTime,
				PM1_0:     new(int32(-1)),
			},
			wantErr:     true,
			expectedErr: errs.ErrReadingOutOfRange,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
			if !testCase.wantErr {
				mockClient.EXPECT().
					StoreReadings(gomock.Any(), gomock.AssignableToTypeOf(&protodatabasev1.StoreReadingsRequest{})).
					DoAndReturn(func(ctx context.Context, in *protodatabasev1.StoreReadingsRequest, opts ...grpc.CallOption) (*protodatabasev1.StoreReadingsResponse, error) {
						testCase.checkPB(t, in.Readings[0])
						return &protodatabasev1.StoreReadingsResponse{Stored: 1}, nil
					})
			}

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

			err = controller.StoreReading(context.Background(), testCase.reading)
			if testCase.wantErr {
				if !errors.Is(err, testCase.expectedErr) {
					t.Fatalf("StoreReading() error = %v, want %v", err, testCase.expectedErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("StoreReading() unexpected error = %v", err)
			}
		})
	}
}

func TestControllerStoreReadingsRejectsOutOfRange(t *testing.T) {
	testTime := time.Date(2026, 10, 10, 10, 0, 0, 0, time.UTC)
	temperature := float32(21.5)

	ctrl := gomock.NewController(t)
	mockClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)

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

	ofRange := float32(500)
	readings := []Reading{
		{NodeID: "good", Timestamp: testTime, Temperature: &temperature},
		{NodeID: "bad", Timestamp: testTime, Temperature: &ofRange},
	}
	err = controller.StoreReadings(context.Background(), readings)
	if !errors.Is(err, errs.ErrReadingOutOfRange) {
		t.Fatalf("StoreReadings() error = %v, want %v", err, errs.ErrReadingOutOfRange)
	}
}

func TestControllerTelemetryUpdatedOnlyOnDBSuccess(t *testing.T) {
	testTime := time.Now().UTC()
	anemoStatus := int32(32)

	ctrl := gomock.NewController(t)
	mockClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
	mockClient.EXPECT().
		StoreReadings(gomock.Any(), gomock.Any()).
		Return(nil, errors.New("db down"))

	dbGateway, err := database.New(database.GatewayParams{
		Logger: zap.NewNop(),
		Config: commonDB.Config{Address: "127.0.0.1:8090"},
		Client: mockClient,
	})
	if err != nil {
		t.Fatalf("database.New() unexpected error = %v", err)
	}

	telemetryStore := NewTelemetryStore()
	controller, err := New(ControllerParams{
		Logger:    zap.NewNop(),
		Database:  dbGateway,
		Telemetry: telemetryStore,
	})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}

	err = controller.StoreReading(context.Background(), Reading{
		NodeID:      "station-1",
		Timestamp:   testTime,
		AnemoStatus: &anemoStatus,
	})
	if err == nil {
		t.Fatal("StoreReading() expected error, got nil")
	}
	if snap := telemetryStore.Snapshot(); len(snap) != 0 {
		t.Fatalf("TelemetryStore.Snapshot() len = %d, want 0 after DB failure", len(snap))
	}
}

func TestControllerMQTTChain(t *testing.T) {
	testTime := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	temp := float32(21.5)
	badTemp := float32(250.0)

	mqttCfg := mqttgw.Config{
		Enabled:          true,
		BrokerURL:        "tcp://rpi4.internal:1883",
		ClientID:         "test-chain",
		TopicPrefix:      "weather-station",
		DiscoveryEnabled: false,
		QoS:              1,
		PublishTimeout:   2 * time.Second,
		KeepAlive:        30 * time.Second,
	}

	testCases := []struct {
		name      string
		call      func(c *Controller) error
		setupDB   func(client *mocks.MockReadingDatabaseServiceClient)
		wantErr   bool
		wantTopic string
	}{
		{
			name: "valid single reading publishes to MQTT after DB success",
			call: func(c *Controller) error {
				return c.StoreReading(context.Background(), Reading{
					NodeID:      "station-1",
					Timestamp:   testTime,
					Temperature: &temp,
				})
			},
			setupDB: func(client *mocks.MockReadingDatabaseServiceClient) {
				client.EXPECT().
					StoreReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.StoreReadingsResponse{Stored: 1}, nil)
			},
			wantTopic: "weather-station/station-1/state/temperature",
		},
		{
			name: "valid batch publishes to MQTT after DB success",
			call: func(c *Controller) error {
				return c.StoreReadings(context.Background(), []Reading{
					{NodeID: "station-1", Timestamp: testTime, Temperature: &temp},
				})
			},
			setupDB: func(client *mocks.MockReadingDatabaseServiceClient) {
				client.EXPECT().
					StoreReadings(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.StoreReadingsResponse{Stored: 1}, nil)
			},
			wantTopic: "weather-station/station-1/state/temperature",
		},
		{
			name: "validation failure does not publish to MQTT",
			call: func(c *Controller) error {
				return c.StoreReading(context.Background(), Reading{
					NodeID:      "station-1",
					Timestamp:   testTime,
					Temperature: &badTemp,
				})
			},
			setupDB: func(_ *mocks.MockReadingDatabaseServiceClient) {},
			wantErr: true,
		},
		{
			name: "db failure does not publish to MQTT",
			call: func(c *Controller) error {
				return c.StoreReading(context.Background(), Reading{
					NodeID:      "station-1",
					Timestamp:   testTime,
					Temperature: &temp,
				})
			},
			setupDB: func(client *mocks.MockReadingDatabaseServiceClient) {
				client.EXPECT().
					StoreReadings(gomock.Any(), gomock.Any()).
					Return(nil, errors.New("db down"))
			},
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockDB := mocks.NewMockReadingDatabaseServiceClient(ctrl)
			tc.setupDB(mockDB)

			mockMQTT := ingestmocks.NewMockClient(ctrl)
			mockMQTT.EXPECT().SetOnReconnect(gomock.Any())

			published := make(chan mqttgw.Message, 4)
			if tc.wantTopic != "" {
				mockMQTT.EXPECT().Publish(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, msg mqttgw.Message) error {
					published <- msg
					return nil
				})
			}

			lc := fxtest.NewLifecycle(t)
			mqttPublisher, err := mqttctrl.New(mqttctrl.ControllerParams{
				Lifecycle: lc,
				Logger:    zap.NewNop(),
				Config:    mqttCfg,
				Client:    mockMQTT,
			})
			if err != nil {
				t.Fatalf("mqttctrl.New() unexpected error = %v", err)
			}

			dbGateway, err := database.New(database.GatewayParams{
				Logger: zap.NewNop(),
				Config: commonDB.Config{Address: "127.0.0.1:8090"},
				Client: mockDB,
			})
			if err != nil {
				t.Fatalf("database.New() unexpected error = %v", err)
			}

			controller, err := New(ControllerParams{
				Logger:    zap.NewNop(),
				Database:  dbGateway,
				Publisher: mqttPublisher,
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			lc.RequireStart()
			defer lc.RequireStop()

			err = tc.call(controller)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error = %v", err)
			}

			select {
			case msg := <-published:
				if msg.Topic != tc.wantTopic {
					t.Fatalf("published topic = %q, want %q", msg.Topic, tc.wantTopic)
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("timed out waiting for MQTT publish to %q", tc.wantTopic)
			}
		})
	}
}

func TestControllerMaintenanceMode(t *testing.T) {
	testTime := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	temp := float32(12.5)
	badTemp := float32(250.0)
	anemoStatus := int32(32)

	mqttCfg := mqttgw.Config{
		Enabled:          true,
		BrokerURL:        "tcp://rpi4.internal:1883",
		ClientID:         "test-maint",
		TopicPrefix:      "weather-station",
		DiscoveryEnabled: false,
		QoS:              1,
		PublishTimeout:   2 * time.Second,
		KeepAlive:        30 * time.Second,
	}

	testCases := []struct {
		name          string
		call          func(c *Controller) error
		wantErr       bool
		expectedErr   error
		wantLogCount  int
		wantTelemetry int
	}{
		{
			name: "single reading logs, updates telemetry, and skips DB and MQTT",
			call: func(c *Controller) error {
				return c.StoreReading(context.Background(), Reading{
					NodeID:      "station-1",
					Timestamp:   testTime,
					Temperature: &temp,
					AnemoStatus: &anemoStatus,
				})
			},
			wantLogCount:  1,
			wantTelemetry: 1,
		},
		{
			name: "single reading with zero timestamp populates default timestamp before logging",
			call: func(c *Controller) error {
				return c.StoreReading(context.Background(), Reading{
					NodeID:      "station-2",
					Temperature: &temp,
				})
			},
			wantLogCount:  1,
			wantTelemetry: 1,
		},
		{
			name: "batch readings log each item, update telemetry, and skip DB and MQTT",
			call: func(c *Controller) error {
				return c.StoreReadings(context.Background(), []Reading{
					{NodeID: "station-1", Timestamp: testTime, Temperature: &temp, AnemoStatus: &anemoStatus},
					{NodeID: "station-2", Timestamp: testTime, Temperature: &temp, AnemoStatus: &anemoStatus},
				})
			},
			wantLogCount:  2,
			wantTelemetry: 2,
		},
		{
			name: "invalid single reading returns error without logging or updating telemetry",
			call: func(c *Controller) error {
				return c.StoreReading(context.Background(), Reading{
					NodeID:      "station-1",
					Timestamp:   testTime,
					Temperature: &badTemp,
				})
			},
			wantErr:     true,
			expectedErr: errs.ErrReadingOutOfRange,
		},
		{
			name: "invalid reading in batch rejects whole batch without logging or updating telemetry",
			call: func(c *Controller) error {
				return c.StoreReadings(context.Background(), []Reading{
					{NodeID: "station-1", Timestamp: testTime, Temperature: &temp},
					{NodeID: "station-2", Timestamp: testTime, Temperature: &badTemp},
				})
			},
			wantErr:     true,
			expectedErr: errs.ErrReadingOutOfRange,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockDB := mocks.NewMockReadingDatabaseServiceClient(ctrl)
			mockMQTT := ingestmocks.NewMockClient(ctrl)
			mockMQTT.EXPECT().SetOnReconnect(gomock.Any())

			lc := fxtest.NewLifecycle(t)
			mqttPublisher, err := mqttctrl.New(mqttctrl.ControllerParams{
				Lifecycle: lc,
				Logger:    zap.NewNop(),
				Config:    mqttCfg,
				Client:    mockMQTT,
			})
			if err != nil {
				t.Fatalf("mqttctrl.New() unexpected error = %v", err)
			}

			dbGateway, err := database.New(database.GatewayParams{
				Logger:            zap.NewNop(),
				Config:            commonDB.Config{Address: "127.0.0.1:8090"},
				MaintenanceConfig: database.Config{MaintenanceMode: true},
				Client:            mockDB,
			})
			if err != nil {
				t.Fatalf("database.New() unexpected error = %v", err)
			}

			core, logs := observer.New(zap.InfoLevel)
			telemetryStore := NewTelemetryStoreWithLimits(defaultTelemetryMaxEntries, defaultTelemetryTTL, func() time.Time {
				return testTime
			})
			controller, err := New(ControllerParams{
				Logger:    zap.New(core),
				Database:  dbGateway,
				Telemetry: telemetryStore,
				Publisher: mqttPublisher,
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			lc.RequireStart()
			defer lc.RequireStop()

			err = tc.call(controller)
			if tc.wantErr {
				if !errors.Is(err, tc.expectedErr) {
					t.Fatalf("error = %v, want %v", err, tc.expectedErr)
				}
			} else if err != nil {
				t.Fatalf("unexpected error = %v", err)
			}

			entries := logs.All()
			if len(entries) != tc.wantLogCount {
				t.Fatalf("log entries = %d, want %d", len(entries), tc.wantLogCount)
			}
			for i, entry := range entries {
				ctx := entry.ContextMap()
				if ctx["maintenance"] != true {
					t.Fatalf("entry[%d] maintenance = %v, want true", i, ctx["maintenance"])
				}
				if ts, ok := ctx["timestamp"].(time.Time); !ok || ts.IsZero() {
					t.Fatalf("entry[%d] timestamp = %v, want non-zero time.Time", i, ctx["timestamp"])
				}
				if tc.wantLogCount > 1 {
					if ctx["batch_size"] != int64(tc.wantLogCount) || ctx["batch_index"] != int64(i) {
						t.Fatalf("entry[%d] batch metadata = (%v, %v), want (%d, %d)", i, ctx["batch_index"], ctx["batch_size"], i, tc.wantLogCount)
					}
				}
			}

			if snap := telemetryStore.Snapshot(); len(snap) != tc.wantTelemetry {
				t.Fatalf("TelemetryStore.Snapshot() len = %d, want %d", len(snap), tc.wantTelemetry)
			}
		})
	}
}

func TestControllerWindAngleOffset(t *testing.T) {
	testTime := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	float32Ptr := func(value float32) *float32 { return &value }

	testCases := []struct {
		name      string
		offsetDeg float64
		angle     *float32
		rawAngle  *float32
		batch     bool
		wantAngle *float32
		wantRaw   *float32
	}{
		{
			name:      "positive offset wraps 301 plus 59 to 0",
			offsetDeg: 59,
			angle:     float32Ptr(301),
			rawAngle:  float32Ptr(250),
			wantAngle: float32Ptr(0),
			wantRaw:   float32Ptr(250),
		},
		{
			name:      "negative offset wraps 10 minus 301 to 69",
			offsetDeg: -301,
			angle:     float32Ptr(10),
			rawAngle:  float32Ptr(12),
			wantAngle: float32Ptr(69),
			wantRaw:   float32Ptr(12),
		},
		{
			name:      "zero offset leaves angle unchanged",
			offsetDeg: 0,
			angle:     float32Ptr(301),
			rawAngle:  float32Ptr(250),
			wantAngle: float32Ptr(301),
			wantRaw:   float32Ptr(250),
		},
		{
			name:      "nil wind angle remains nil",
			offsetDeg: 59,
			angle:     nil,
			wantAngle: nil,
		},
		{
			name:      "batch applies offset and preserves raw wind angle",
			offsetDeg: 59,
			angle:     float32Ptr(301),
			rawAngle:  float32Ptr(100),
			batch:     true,
			wantAngle: float32Ptr(0),
			wantRaw:   float32Ptr(100),
		},
		{
			name:      "large offset wraps multiple turns",
			offsetDeg: 419,
			angle:     float32Ptr(301),
			wantAngle: float32Ptr(0),
		},
		{
			name:      "rounding near 360 normalizes to 0",
			offsetDeg: 59 - 1e-8,
			angle:     float32Ptr(301),
			wantAngle: float32Ptr(0),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockClient := mocks.NewMockReadingDatabaseServiceClient(ctrl)
			mockClient.EXPECT().
				StoreReadings(gomock.Any(), gomock.AssignableToTypeOf(&protodatabasev1.StoreReadingsRequest{})).
				DoAndReturn(func(_ context.Context, in *protodatabasev1.StoreReadingsRequest, _ ...grpc.CallOption) (*protodatabasev1.StoreReadingsResponse, error) {
					if len(in.Readings) != 1 {
						t.Fatalf("stored readings length = %d, want 1", len(in.Readings))
					}
					stored := in.Readings[0]
					if testCase.wantAngle == nil {
						if stored.WindAngle != nil {
							t.Fatalf("stored WindAngle = %v, want nil", *stored.WindAngle)
						}
					} else if stored.WindAngle == nil || *stored.WindAngle != *testCase.wantAngle {
						t.Fatalf("stored WindAngle = %v, want %v", stored.WindAngle, *testCase.wantAngle)
					}
					if testCase.wantRaw == nil {
						if stored.RawWindAngle != nil {
							t.Fatalf("stored RawWindAngle = %v, want nil", *stored.RawWindAngle)
						}
					} else if stored.RawWindAngle == nil || *stored.RawWindAngle != *testCase.wantRaw {
						t.Fatalf("stored RawWindAngle = %v, want %v", stored.RawWindAngle, *testCase.wantRaw)
					}
					return &protodatabasev1.StoreReadingsResponse{Stored: 1}, nil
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
				Config:   Config{WindAngleOffsetDeg: testCase.offsetDeg},
			})
			if err != nil {
				t.Fatalf("New() unexpected error = %v", err)
			}

			reading := Reading{
				NodeID:       "weather-mast",
				Timestamp:    testTime,
				WindAngle:    testCase.angle,
				RawWindAngle: testCase.rawAngle,
			}
			if testCase.batch {
				err = controller.StoreReadings(context.Background(), []Reading{reading})
			} else {
				err = controller.StoreReading(context.Background(), reading)
			}
			if err != nil {
				t.Fatalf("unexpected error = %v", err)
			}
		})
	}
}
