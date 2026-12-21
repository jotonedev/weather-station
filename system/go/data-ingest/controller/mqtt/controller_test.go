package mqtt

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go.uber.org/fx/fxtest"
	"go.uber.org/mock/gomock"
	"go.uber.org/zap"

	mqttgw "weather-station/data-ingest/gateway/mqtt"
	"weather-station/data-ingest/mocks"
)

func enabledTestConfig() mqttgw.Config {
	return mqttgw.Config{
		Enabled:          true,
		BrokerURL:        "tcp://rpi4.internal:1883",
		ClientID:         "test-client",
		TopicPrefix:      "weather-station",
		DiscoveryEnabled: true,
		DiscoveryPrefix:  "homeassistant",
		QoS:              1,
		PublishTimeout:   2 * time.Second,
		KeepAlive:        30 * time.Second,
	}
}

func waitForCount(t *testing.T, ch <-chan mqttgw.Message, want int) []mqttgw.Message {
	t.Helper()
	got := make([]mqttgw.Message, 0, want)
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()

	for len(got) < want {
		select {
		case msg := <-ch:
			got = append(got, msg)
		case <-timer.C:
			t.Fatalf("timed out waiting for %d MQTT messages, received %d", want, len(got))
		}
	}
	return got
}

func TestControllerPublishReadings(t *testing.T) {
	t0 := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

	t.Run("disabled controller is a no-op", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockClient := mocks.NewMockClient(ctrl)
		lc := fxtest.NewLifecycle(t)

		c, err := New(ControllerParams{
			Lifecycle: lc,
			Logger:    zap.NewNop(),
			Config:    mqttgw.Config{Enabled: false},
			Client:    mockClient,
		})
		if err != nil {
			t.Fatalf("New() unexpected error = %v", err)
		}

		lc.RequireStart()
		c.PublishReadings([]Reading{{NodeID: "mast", Timestamp: t0, Temperature: float32Ptr(21.0)}})
		lc.RequireStop()
	})

	t.Run("publishes discovery once per node and skips on subsequent reading", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockClient := mocks.NewMockClient(ctrl)
		lc := fxtest.NewLifecycle(t)

		published := make(chan mqttgw.Message, 32)
		mockClient.EXPECT().SetOnReconnect(gomock.Any())
		mockClient.EXPECT().Publish(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, msg mqttgw.Message) error {
			published <- msg
			return nil
		}).Times(14)

		c, err := New(ControllerParams{
			Lifecycle: lc,
			Logger:    zap.NewNop(),
			Config:    enabledTestConfig(),
			Client:    mockClient,
		})
		if err != nil {
			t.Fatalf("New() unexpected error = %v", err)
		}

		lc.RequireStart()
		c.PublishReadings([]Reading{{NodeID: "mast", Timestamp: t0, Temperature: float32Ptr(21.0)}})
		c.PublishReadings([]Reading{{NodeID: "mast", Timestamp: t0.Add(time.Minute), Temperature: float32Ptr(22.0)}})

		msgs := waitForCount(t, published, 14)
		lc.RequireStop()

		var discCount, stateCount int
		for _, msg := range msgs {
			if strings.HasPrefix(msg.Topic, "homeassistant/") {
				discCount++
			} else if strings.HasPrefix(msg.Topic, "weather-station/mast/state/") {
				stateCount++
			}
		}
		if discCount != 12 || stateCount != 2 {
			t.Fatalf("got %d discovery and %d state messages, want 12 and 2", discCount, stateCount)
		}
	})

	t.Run("reconnect publishes online availability and resets discovery", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockClient := mocks.NewMockClient(ctrl)
		lc := fxtest.NewLifecycle(t)

		var onReconnect func()
		published := make(chan mqttgw.Message, 40)
		mockClient.EXPECT().SetOnReconnect(gomock.Any()).Do(func(fn func()) {
			onReconnect = fn
		})
		mockClient.EXPECT().Publish(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, msg mqttgw.Message) error {
			published <- msg
			return nil
		}).Times(27) // 12 disc + 1 state + 1 online availability + 12 disc + 1 state

		c, err := New(ControllerParams{
			Lifecycle: lc,
			Logger:    zap.NewNop(),
			Config:    enabledTestConfig(),
			Client:    mockClient,
		})
		if err != nil {
			t.Fatalf("New() unexpected error = %v", err)
		}

		lc.RequireStart()
		c.PublishReadings([]Reading{{NodeID: "mast", Timestamp: t0, Temperature: float32Ptr(21.0)}})
		waitForCount(t, published, 13)

		if onReconnect == nil {
			t.Fatal("expected OnReconnect callback to be registered")
		}
		onReconnect()
		availMsgs := waitForCount(t, published, 1)
		if availMsgs[0].Topic != "weather-station/availability" || string(availMsgs[0].Payload) != "online" {
			t.Fatalf("unexpected availability message: %+v", availMsgs[0])
		}

		c.PublishReadings([]Reading{{NodeID: "mast", Timestamp: t0.Add(time.Minute), Temperature: float32Ptr(22.0)}})
		waitForCount(t, published, 13)
		lc.RequireStop()
	})

	t.Run("failed discovery retries on next reading", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockClient := mocks.NewMockClient(ctrl)
		lc := fxtest.NewLifecycle(t)

		published := make(chan mqttgw.Message, 32)
		errOffline := errors.New("broker offline")
		failNext := true

		mockClient.EXPECT().SetOnReconnect(gomock.Any())
		mockClient.EXPECT().Publish(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, msg mqttgw.Message) error {
			if failNext {
				failNext = false
				published <- msg
				return errOffline
			}
			published <- msg
			return nil
		}).Times(14) // 1 failed discovery + 12 retry discovery + 1 state

		c, err := New(ControllerParams{
			Lifecycle: lc,
			Logger:    zap.NewNop(),
			Config:    enabledTestConfig(),
			Client:    mockClient,
		})
		if err != nil {
			t.Fatalf("New() unexpected error = %v", err)
		}

		lc.RequireStart()
		c.PublishReadings([]Reading{{NodeID: "mast", Timestamp: t0, Temperature: float32Ptr(21.0)}})
		waitForCount(t, published, 1)

		c.PublishReadings([]Reading{{NodeID: "mast", Timestamp: t0.Add(time.Minute), Temperature: float32Ptr(22.0)}})
		waitForCount(t, published, 13)
		lc.RequireStop()
	})

	t.Run("full queue drops without blocking", func(t *testing.T) {
		c := &Controller{
			log:   zap.NewNop(),
			cfg:   enabledTestConfig(),
			queue: make(chan []Reading, 1),
		}

		c.PublishReadings([]Reading{{NodeID: "mast", Timestamp: t0, Temperature: float32Ptr(21.0)}})
		c.PublishReadings([]Reading{{NodeID: "mast", Timestamp: t0.Add(time.Minute), Temperature: float32Ptr(22.0)}})

		if len(c.queue) != 1 {
			t.Fatalf("len(c.queue) = %d, want 1", len(c.queue))
		}
	})
}
