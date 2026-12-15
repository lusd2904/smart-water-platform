package handler

import (
	"testing"
)

func TestT27RoadRouteUsesRoadNetwork(t *testing.T) {
	a := t27RoadPoint{Lng: 120.59, Lat: 31.34}
	b := t27RoadPoint{Lng: 120.77, Lat: 31.34}
	route := t27RoadRoute(a, b)
	if len(route) < 4 {
		t.Fatalf("expected snapped multi-edge road route, got %d vertices", len(route))
	}
	if route[0] != a || route[len(route)-1] != b {
		t.Fatalf("route endpoints were not preserved: %#v", route)
	}
	for _, p := range route[1 : len(route)-1] {
		if t27LakeContains(p.Lng, p.Lat) {
			t.Fatalf("route enters mapped water at %+v", p)
		}
	}
}

func TestT27WaterMask(t *testing.T) {
	if !t27LakeContains(120.70, 31.30) {
		t.Fatal("Jinji Lake should be masked")
	}
	if t27LakeContains(120.64, 31.30) {
		t.Fatal("urban road corridor should remain routable")
	}
}
