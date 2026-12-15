package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t27Router(t *testing.T, migrate bool) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "events.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if migrate {
		if err := db.AutoMigrate(&model.Org{}, &SupLeakOrder{}, &model.PumpStation{}, &model.Outfall{}, &model.Alarm{}, &model.Device{}, &HydHazard{}); err != nil {
			t.Fatal(err)
		}
	}
	r := gin.New()
	r.GET("/api/t27/events/feed", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{RootPath: "/1/2/", Org: model.Org{Base: model.Base{ID: 2}, Path: "/1/2/"}, PlantIDs: []uint{11}})
		(&H{DB: db}).t27EventsFeed(c)
	})
	return r, db
}

func t27Request(r http.Handler, domain string) *httptest.ResponseRecorder {
	q := "/api/t27/events/feed"
	if domain != "" {
		q += "?domain=" + domain
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, q, nil))
	return w
}

func t27Payload(t *testing.T, w *httptest.ResponseRecorder) []t27Event {
	t.Helper()
	var body struct {
		Data struct {
			Source string     `json:"source"`
			List   []t27Event `json:"list"`
			Total  int        `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != len(body.Data.List) {
		t.Fatalf("total %d != list length %d", body.Data.Total, len(body.Data.List))
	}
	if body.Data.Source == "" {
		t.Fatal("feed is missing top-level source")
	}
	return body.Data.List
}

func TestT27EventsAggregateSortAndFilter(t *testing.T) {
	r, db := t27Router(t, true)
	now := time.Now().UTC().Truncate(time.Second)
	good := SupOrgRef{PlantID: 11, OrgPath: "/1/2/4/"}
	badPath := SupOrgRef{PlantID: 11, OrgPath: "/1/20/"}
	db.Create(&SupLeakOrder{SupOrgRef: good, Code: "L1", Location: "东路", Kind: "爆管", Status: "pending"})
	db.Create(&SupLeakOrder{SupOrgRef: badPath, Code: "L2", Status: "pending"})
	db.Create(&SupLeakOrder{SupOrgRef: good, Code: "L3", Status: "closed"})
	db.Create(&model.PumpStation{PlantID: 11, Name: "一号泵站", Status: "fault"})
	db.Create(&model.PumpStation{PlantID: 99, Name: "越权泵站", Status: "fault"})
	db.Create(&model.Outfall{PlantID: 11, Code: "OF-1", DryFlow: true})
	db.Create(&model.Alarm{PlantID: 11, OrgPath: "/1/2/4/", Level: 1, Title: "进水异常", Status: "open"})
	db.Create(&model.Alarm{PlantID: 11, OrgPath: "/1/20/", Level: 1, Title: "越权告警", Status: "open"})
	db.Create(&model.Device{PlantID: 11, StationType: "plant", Name: "鼓风机", Status: "fault"})
	db.Create(&HydHazard{SupOrgRef: good, Code: "H1", Kind: "渗水", Grade: "重大", Status: "reported"})
	// Explicit timestamps make same-severity ordering deterministic.
	db.Model(&model.Outfall{}).Where("code = ?", "OF-1").Update("created_at", now)

	w := t27Request(r, "")
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	list := t27Payload(t, w)
	if len(list) != 6 {
		t.Fatalf("expected 6 authorized active events, got %d: %+v", len(list), list)
	}
	if list[0].Severity != 1 {
		t.Fatalf("most severe event should lead: %+v", list[0])
	}
	for i, ev := range list {
		if i > 0 && list[i-1].Severity > ev.Severity {
			t.Fatalf("events are not sorted by severity: %+v", list)
		}
		if ev.Title == "越权告警" || ev.Title == "越权泵站" || ev.EntityID == 0 {
			t.Fatalf("unexpected event: %+v", ev)
		}
		if ev.AIAskRoute == "" || ev.CockpitRoute == "" || ev.BizRoute == "" || ev.Source == "" {
			t.Fatalf("missing routing metadata: %+v", ev)
		}
	}
	w = t27Request(r, "drainage")
	list = t27Payload(t, w)
	if len(list) != 2 || list[0].Domain != "drainage" || list[1].Domain != "drainage" {
		t.Fatalf("domain filter failed: %+v", list)
	}
}

func TestT27EventsEmptyTablesAndInvalidDomain(t *testing.T) {
	r, _ := t27Router(t, false)
	w := t27Request(r, "all")
	if w.Code != http.StatusOK || len(t27Payload(t, w)) != 0 {
		t.Fatalf("empty tables should return an empty feed: %d %s", w.Code, w.Body.String())
	}
	w = t27Request(r, "other")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid domain status=%d", w.Code)
	}
}

func TestT27EventsRejectsOutOfScopeSelectors(t *testing.T) {
	r, db := t27Router(t, true)
	for _, org := range []model.Org{
		{Base: model.Base{ID: 1}, Code: "ORG-1", Path: "/1/"},
		{Base: model.Base{ID: 2}, Code: "ORG-2", Path: "/1/2/"},
		{Base: model.Base{ID: 3}, Code: "ORG-3", Path: "/1/3/"},
		{Base: model.Base{ID: 4}, Code: "ORG-4", Path: "/1/2/4/"},
	} {
		if err := db.Create(&org).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.PumpStation{PlantID: 11, Code: "AUTHORIZED-11", Name: "授权泵站", Status: "fault"}).Error; err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		path   string
		org    string
		wantOK bool
	}{
		{name: "allowed plant", path: "/api/t27/events/feed?plantId=11", wantOK: true},
		{name: "allowed organization query", path: "/api/t27/events/feed?orgId=4", wantOK: true},
		{name: "foreign plant", path: "/api/t27/events/feed?plantId=99"},
		{name: "foreign organization query", path: "/api/t27/events/feed?orgId=3"},
		{name: "foreign organization header", path: "/api/t27/events/feed", org: "3"},
		{name: "foreign entity", path: "/api/t27/events/feed?entityId=99"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			if tt.org != "" {
				req.Header.Set("X-Org-Id", tt.org)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if tt.wantOK && w.Code != http.StatusOK {
				t.Fatalf("authorized selector status=%d body=%s", w.Code, w.Body.String())
			}
			if !tt.wantOK && w.Code != http.StatusForbidden && w.Code != http.StatusNotFound {
				t.Fatalf("out-of-scope selector status=%d, want 403 or 404: %s", w.Code, w.Body.String())
			}
		})
	}
}
