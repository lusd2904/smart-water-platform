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
		if err := db.AutoMigrate(&SupLeakOrder{}, &model.PumpStation{}, &model.Outfall{}, &model.Alarm{}, &model.Device{}, &HydHazard{}); err != nil {
			t.Fatal(err)
		}
	}
	r := gin.New()
	r.GET("/api/t27/events/feed", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{RootPath: "/1/2/", PlantIDs: []uint{11}})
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
			List  []t27Event `json:"list"`
			Total int        `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != len(body.Data.List) {
		t.Fatalf("total %d != list length %d", body.Data.Total, len(body.Data.List))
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
