package main

import (
	"context"
	"encoding/json"
	"math/rand"
	"testing"
	"time"
)

func TestT29I2OneShotConfigDefaultsAndOverrides(t *testing.T) {
	t.Setenv("IOTSIM_ONESHOT", "")
	if cfg := LoadConfig(); !cfg.t29i2OneShot {
		t.Fatal("IOTSIM_ONESHOT should default to true")
	}

	t.Setenv("IOTSIM_ONESHOT", "false")
	if cfg := LoadConfig(); cfg.t29i2OneShot {
		t.Fatal("IOTSIM_ONESHOT=false should preserve periodic publishing")
	}

	t.Setenv("IOTSIM_ONESHOT", "true")
	if cfg := LoadConfig(); !cfg.t29i2OneShot {
		t.Fatal("IOTSIM_ONESHOT=true should enable one-shot publishing")
	}
}

func TestT29I2RunPublishesEveryDeviceBucketOnceAndReturns(t *testing.T) {
	cfg := Config{
		TimeScale:      1,
		MinIntervalSec: 1,
		OfflineRate:    0,
		FaultRate:      0,
		t29i2OneShot:   true,
	}
	now := time.Now().In(cstZone)
	devices := []SimDevice{
		{IOTCode: "DEV-A", ProductKey: "meter", PlantID: 1, PlantCode: "P01"},
		{IOTCode: "DEV-B", ProductKey: "sensor", PlantID: 1, PlantCode: "P01"},
	}
	propsByProduct := map[string][]PropertySpec{
		"meter": {
			{ProductKey: "meter", Code: "fast", SampleSec: 30, Kind: "level"},
			{ProductKey: "meter", Code: "slow", SampleSec: 300, Kind: "power"},
		},
		"sensor": {{ProductKey: "sensor", Code: "value", SampleSec: 60, Kind: "quality"}},
	}
	pub := &mockPublisher{}
	runner := &Runner{
		cfg:         cfg,
		pub:         pub,
		signal:      NewSignalEngine(cfg),
		faults:      NewFaultManager(devices, 0, 0, 1, now),
		rng:         rand.New(rand.NewSource(1)),
		seqByDevice: make(map[string]uint64),
	}
	runner.applySnapshotLocked(Snapshot{Devices: devices, PropsByProduct: propsByProduct}, now)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runner.Run(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		cancel()
		<-done
		t.Fatal("one-shot Run should return after the first publishing round")
	}
	cancel()

	if got := runner.Stats().PublishedCount; got != 2 {
		t.Fatalf("expected one publish for each device, got %d", got)
	}

	pub.mu.Lock()
	defer pub.mu.Unlock()
	counts := map[string]int{}
	for _, msg := range pub.msgs {
		counts[msg.topic]++
		if msg.topic == BuildTelemetryTopic(cfg.TopicPrefix, "P01", "meter", "DEV-A") {
			var payload TelemetryPayload
			if err := json.Unmarshal(msg.payload, &payload); err != nil {
				t.Fatalf("decode meter payload: %v", err)
			}
			codes := map[string]int{}
			for _, point := range payload.Points {
				codes[point.Code]++
			}
			if codes["fast"] != 1 || codes["slow"] != 1 {
				t.Fatalf("expected all sampling periods in the single meter payload, got points %v", codes)
			}
		}
	}
	if counts[BuildTelemetryTopic(cfg.TopicPrefix, "P01", "meter", "DEV-A")] != 1 {
		t.Fatalf("expected meter device once, got topic counts %v", counts)
	}
	if counts[BuildTelemetryTopic(cfg.TopicPrefix, "P01", "sensor", "DEV-B")] != 1 {
		t.Fatalf("expected sensor bucket once, got topic counts %v", counts)
	}
}

func TestT29I2PeriodicModeStillRunsUntilContextCancellation(t *testing.T) {
	cfg := Config{
		TimeScale:      1,
		MinIntervalSec: 1,
		OfflineRate:    0,
		FaultRate:      0,
		t29i2OneShot:   false,
	}
	now := time.Now().In(cstZone)
	device := SimDevice{IOTCode: "DEV-A", ProductKey: "meter", PlantID: 1, PlantCode: "P01"}
	pub := &mockPublisher{}
	runner := &Runner{
		cfg:         cfg,
		pub:         pub,
		signal:      NewSignalEngine(cfg),
		faults:      NewFaultManager([]SimDevice{device}, 0, 0, 1, now),
		rng:         rand.New(rand.NewSource(1)),
		seqByDevice: make(map[string]uint64),
	}
	runner.applySnapshotLocked(Snapshot{Devices: []SimDevice{device}, PropsByProduct: map[string][]PropertySpec{
		"meter": {{ProductKey: "meter", Code: "value", SampleSec: 1, Kind: "level"}},
	}}, now)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runner.Run(ctx)
		close(done)
	}()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.After(1500 * time.Millisecond)
	for runner.Stats().PublishedCount < 2 {
		select {
		case <-ticker.C:
		case <-deadline:
			cancel()
			<-done
			t.Fatal("periodic mode should publish again before cancellation")
		case <-done:
			t.Fatal("periodic mode should not return before cancellation")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("periodic mode did not stop after cancellation")
	}
}
