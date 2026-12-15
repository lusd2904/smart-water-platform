package handler

import (
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"swplatform/internal/middleware"
	"swplatform/internal/model"
)

func TestDrainageP034DemoSamplesAreExplicit(t *testing.T) {
	now := time.Now()
	events := drPumpOverflowDemoItems([]DrOverflowEvent{{ID: 1, StartAt: now, Active: true}})
	if len(events) != 1 || events[0]["source"] != "seed" || events[0]["isDemo"] != true || events[0]["valid"] != false {
		t.Fatalf("overflow demo metadata missing: %#v", events)
	}
	if got := outfallIDs([]model.Outfall{{Base: model.Base{ID: 7}}}); len(got) != 1 || got[0] != 7 {
		t.Fatalf("outfall ids: %v", got)
	}
}

func TestDrainageP034DemoOutfallDoesNotCountAsRealAlarm(t *testing.T) {
	outs := []model.Outfall{{Base: model.Base{ID: 1}, DryFlow: true}, {Base: model.Base{ID: 2}, DryFlow: true}, {Base: model.Base{ID: 3}}}
	real, demo := drOutfallAlarmCounts(outs[:2], map[uint]bool{2: true})
	if real != 1 || demo != 1 {
		t.Fatalf("got real=%d demo=%d, want 1/1", real, demo)
	}
}

func TestDrainageP034EmptyPlantScopeReturnsEmptyOutfallData(t *testing.T) {
	h, _, _ := dr2bTestDB(t)
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("sw.scope", &middleware.Scope{PlantIDs: nil})
	h.drOutfallOverviewExt(c)
	if c.Writer.Status() != 200 {
		t.Fatalf("empty plant scope status=%d", c.Writer.Status())
	}
}
