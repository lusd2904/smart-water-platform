package main

import (
	"testing"
	"time"
)

func TestRunnerReloadPreservesUnchangedSamplingBuckets(t *testing.T) {
	cfg := Config{TimeScale: 1, MinIntervalSec: 1, OfflineRate: 0, FaultRate: 0}
	at := time.Date(2026, 12, 15, 12, 0, 0, 0, cstZone)
	deviceA := SimDevice{IOTCode: "DEV-A", ProductKey: "meter", PlantID: 1, PlantCode: "P01"}
	deviceB := SimDevice{IOTCode: "DEV-B", ProductKey: "meter", PlantID: 1, PlantCode: "P01"}
	deviceC := SimDevice{IOTCode: "DEV-C", ProductKey: "meter", PlantID: 1, PlantCode: "P01"}
	power := PropertySpec{ProductKey: "meter", Code: "power", SampleSec: 300, Kind: "power"}
	level := PropertySpec{ProductKey: "meter", Code: "level", SampleSec: 60, Kind: "level"}
	added := PropertySpec{ProductKey: "meter", Code: "status", SampleSec: 60, Kind: "state"}
	r := &Runner{cfg: cfg, faults: NewFaultManager([]SimDevice{deviceA, deviceB}, 0, 0, 1, at)}
	r.applySnapshotLocked(Snapshot{
		PropsByProduct: map[string][]PropertySpec{"meter": {power, level}},
		Devices:        []SimDevice{deviceA, deviceB},
	}, at)

	var original300, original60 time.Time
	for _, bucket := range r.buckets {
		if bucket.dev.IOTCode == "DEV-A" && bucket.periodSec == 300 {
			original300 = at.Add(287 * time.Second)
			bucket.nextAt = original300
		}
		if bucket.dev.IOTCode == "DEV-A" && bucket.periodSec == 60 {
			original60 = bucket.nextAt
		}
	}
	if original300.IsZero() || original60.IsZero() {
		t.Fatal("initial 60s and 300s buckets were not built")
	}

	reloadAt := at.Add(60 * time.Second)
	r.applySnapshotLocked(Snapshot{
		PropsByProduct: map[string][]PropertySpec{"meter": {power, added}},
		Devices:        []SimDevice{deviceA, deviceC},
	}, reloadAt)

	found300, foundChanged60, foundNewDevice := false, false, false
	for _, bucket := range r.buckets {
		switch {
		case bucket.dev.IOTCode == "DEV-A" && bucket.periodSec == 300:
			found300 = true
			if !bucket.nextAt.Equal(original300) {
				t.Fatalf("unchanged 300s bucket nextAt reset: got %s, want %s", bucket.nextAt, original300)
			}
		case bucket.dev.IOTCode == "DEV-A" && bucket.periodSec == 60:
			foundChanged60 = true
			if !bucket.nextAt.After(reloadAt) || bucket.nextAt.Equal(original60) {
				t.Fatalf("changed 60s bucket did not get a fresh schedule: got %s", bucket.nextAt)
			}
		case bucket.dev.IOTCode == "DEV-C":
			foundNewDevice = true
		}
		if bucket.dev.IOTCode == "DEV-B" {
			t.Fatal("removed device retained a schedule bucket")
		}
	}
	if !found300 || !foundChanged60 || !foundNewDevice {
		t.Fatalf("reloaded buckets missing expected 300s=%t changed60s=%t newDevice=%t", found300, foundChanged60, foundNewDevice)
	}
}
