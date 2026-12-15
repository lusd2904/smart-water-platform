package handler

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func audit6DB(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:audit6_"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	return db
}

func audit6Context(sc *mw.Scope, id string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/", nil)
	c.Params = gin.Params{{Key: "id", Value: id}}
	c.Set("sw.scope", sc)
	return c, w
}

func TestAudit6ScopeAiPageListCrossOrg(t *testing.T) {
	db := audit6DB(t, &AIGenPage{}, &model.Org{})
	for _, org := range []model.Org{{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "ORG-2"}, {Base: model.Base{ID: 3}, Path: "/1/3/", Code: "ORG-3"}} {
		if err := db.Create(&org).Error; err != nil {
			t.Fatal(err)
		}
	}
	pages := []AIGenPage{
		{Name: "same-org-unbound", OrgID: 2, Spec: "{\"components\":[]}"},
		{Name: "cross-org-unbound", OrgID: 3, Spec: "{\"components\":[]}"},
		{Name: "unowned-unbound", Spec: "{\"components\":[]}"},
		{Name: "out-of-plant", OrgID: 2, Spec: "{\"components\":[{\"dsl\":{\"plantIds\":[99]}}]}"},
	}
	if err := db.Create(&pages).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	c, w := audit6Context(&mw.Scope{UserID: 7, Org: model.Org{Base: model.Base{ID: 2}, Path: "/1/2/"}, PlantIDs: []uint{11}}, "")
	h.aiPageList(c)
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	var data []AIGenPage
	if err := json.Unmarshal(envelope["data"], &data); err != nil {
		t.Fatal(err)
	}
	if len(data) != 1 || data[0].Name != "same-org-unbound" {
		t.Fatalf("aiPageList leaked or dropped pages: %+v", data)
	}
}

func TestAudit6ScopeAiPageDeleteOwnership(t *testing.T) {
	db := audit6DB(t, &AIGenPage{})
	h := &H{DB: db}
	for _, tc := range []struct {
		name          string
		userID, orgID uint
		keep          bool
	}{
		{"other-user", 8, 2, true}, {"cross-org", 7, 3, true}, {"owner", 7, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := AIGenPage{Name: tc.name, CreatorID: 7, OrgID: 2}
			if err := db.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
			c, _ := audit6Context(&mw.Scope{UserID: tc.userID, Org: model.Org{Base: model.Base{ID: tc.orgID}}}, strconv.FormatUint(uint64(row.ID), 10))
			h.aiPageDelete(c)
			var count int64
			db.Model(&AIGenPage{}).Where("id = ?", row.ID).Count(&count)
			if (count == 1) != tc.keep {
				t.Fatalf("row count=%d, keep=%v", count, tc.keep)
			}
		})
	}
}

func TestAudit6ScopeAiReportDeleteOwnership(t *testing.T) {
	db := audit6DB(t, &aiReportTemplate{})
	h := &H{DB: db}
	for _, tc := range []struct {
		name                              string
		creatorID, orgID, userID, userOrg uint
		keep                              bool
	}{
		{"cross-org", 7, 3, 7, 2, true}, {"other-user", 8, 2, 7, 2, true}, {"owner", 7, 2, 7, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := aiReportTemplate{ReportTemplate: model.ReportTemplate{Name: tc.name}, CreatorID: tc.creatorID, OrgID: tc.orgID}
			if err := db.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
			c, _ := audit6Context(&mw.Scope{UserID: tc.userID, Org: model.Org{Base: model.Base{ID: tc.userOrg}}}, strconv.FormatUint(uint64(row.ID), 10))
			h.aiReportDelete(c)
			var count int64
			db.Model(&aiReportTemplate{}).Where("id = ?", row.ID).Count(&count)
			if (count == 1) != tc.keep {
				t.Fatalf("row count=%d, keep=%v", count, tc.keep)
			}
		})
	}
	legacy := aiReportTemplate{ReportTemplate: model.ReportTemplate{Name: "legacy"}, OrgID: 2}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	c, _ := audit6Context(&mw.Scope{UserID: 7, Role: "admin", Org: model.Org{Base: model.Base{ID: 2}}}, strconv.FormatUint(uint64(legacy.ID), 10))
	h.aiReportDelete(c)
	var count int64
	db.Model(&aiReportTemplate{}).Where("id = ?", legacy.ID).Count(&count)
	if count != 0 {
		t.Fatal("same-org administrator could not delete legacy row")
	}
}

type audit6SupplyRow struct {
	model.Base
	SupOrgRef
}

func (audit6SupplyRow) TableName() string { return "audit6_supply_rows" }

func TestAudit6ScopeSupInRequiresPlantIDs(t *testing.T) {
	db := audit6DB(t, &audit6SupplyRow{})
	db.Create(&audit6SupplyRow{SupOrgRef: SupOrgRef{PlantID: 11, OrgPath: "/1/2/11/"}})
	db.Create(&audit6SupplyRow{SupOrgRef: SupOrgRef{PlantID: 12, OrgPath: "/1/2/12/"}})
	db.Create(&audit6SupplyRow{SupOrgRef: SupOrgRef{PlantID: 21, OrgPath: "/1/2/21/"}})
	for _, tc := range []struct {
		name string
		ids  []uint
		want int64
	}{
		{"partial-plant-scope", []uint{11}, 1}, {"empty-plant-scope", nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := audit6Context(&mw.Scope{Org: model.Org{Path: "/1/2/"}, PlantIDs: tc.ids}, "")
			var count int64
			db.Model(&audit6SupplyRow{}).Scopes(supIn(c)).Count(&count)
			if count != tc.want {
				t.Fatalf("got %d rows, want %d", count, tc.want)
			}
		})
	}
}

func TestAudit6ScopeRateCaliber(t *testing.T) {
	if got := iotRate(3, 4, false); got != 75 {
		t.Fatalf("valid/received rate=%v, want 75", got)
	}
	if got := iotRate(4, 8, false); got != 50 {
		t.Fatalf("received/expected rate=%v, want 50", got)
	}
	if got := iotRate(2, 4, true); got != 50 {
		t.Fatalf("online/expected rate=%v, want 50", got)
	}
	defs := map[string]string{}
	for _, def := range mdMetricSeeds {
		defs[def.code] = def.synonyms
	}
	for code, term := range map[string]string{
		"valid_rate":   "有效属性点数(valid，质量位q=0)/实收属性点数(received)×100%",
		"arrival_rate": "实收属性点数(received)/应收属性点数(expected)×100%",
		"online_rate":  "在线监测点数/应在线监测点数×100%",
	} {
		if !strings.Contains(defs[code], term) {
			t.Errorf("metric dictionary %s does not declare %q", code, term)
		}
	}
	if !strings.Contains(iotRateCaliber, "valid_rate=有效属性点数(valid)/实收属性点数(received)×100%") {
		t.Fatal("IoT response caliber does not define valid_rate as valid/received")
	}
}
