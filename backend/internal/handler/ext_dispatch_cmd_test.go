package handler

import (
	"testing"
	"time"
)

func TestDispatchCmdTransitionFlow(t *testing.T) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	cmd := dispatchCommand{Status: "drafted"}
	for _, status := range []string{"issued", "acked", "executing", "done"} {
		if !dispatchCmdTransition(&cmd, status, "device", now, "") {
			t.Fatalf("expected transition to %q from prior state", status)
		}
	}
	if dispatchCmdTransition(&cmd, "executing", "device", now, "duplicate") {
		t.Fatal("completed command must not transition again")
	}
}

func TestDispatchCmdTransitionTimeoutAndReject(t *testing.T) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	for _, terminal := range []string{"timeout", "rejected"} {
		cmd := dispatchCommand{Status: "drafted"}
		if !dispatchCmdTransition(&cmd, "issued", "manual", now, "") {
			t.Fatal("drafted → issued should be valid")
		}
		if !dispatchCmdTransition(&cmd, terminal, "device", now.Add(time.Second), "") {
			t.Fatalf("issued → %s should be valid", terminal)
		}
		if dispatchCmdTransition(&cmd, "done", "device", now.Add(2*time.Second), "") {
			t.Fatalf("terminal %s command must not transition to done", terminal)
		}
	}
}
