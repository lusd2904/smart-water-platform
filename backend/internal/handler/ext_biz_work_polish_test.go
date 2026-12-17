package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func TestPolishBizWorkDemoDataEmptyDatabase(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:t3708_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishBizWorkDemoData(db); err != nil {
		t.Fatalf("empty database should be a no-op: %v", err)
	}
}

func TestPolishBizWorkDemoDataIsIdempotentAndScoped(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:t3708_rows?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.User{}, &model.WorkOrder{}, &BizWoLog{}); err != nil {
		t.Fatal(err)
	}
	orgs := []model.Org{{Base: model.Base{ID: 1}, Path: "/1/", Code: "G1", Type: "group"}, {Base: model.Base{ID: 2}, ParentID: 1, Path: "/1/2/", Code: "R2", Type: "region"}, {Base: model.Base{ID: 3}, ParentID: 2, Path: "/1/2/3/", Code: "P3", Type: "plant"}, {Base: model.Base{ID: 4}, ParentID: 1, Path: "/1/4/", Code: "P4", Type: "plant"}}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	plants := []model.Plant{{Base: model.Base{ID: 1}, OrgID: 3, Name: "金湖厂"}, {Base: model.Base{ID: 2}, OrgID: 4, Name: "外区厂"}}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}
	users := []model.User{{Base: model.Base{ID: 1}, Username: "admin", Name: "系统管理员", OrgID: 1}, {Base: model.Base{ID: 2}, Username: "jinhu", Name: "金湖厂长", OrgID: 3}}
	if err := db.Create(&users).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.WorkOrder{Code: "EXISTING-TODO", PlantID: 1, Status: "pending", Creator: "原有用户"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishBizWorkDemoData(db); err != nil {
		t.Fatal(err)
	}
	var mine, done int64
	db.Model(&model.WorkOrder{}).Where("creator = ?", "金湖厂长").Count(&mine)
	if mine == 0 {
		t.Fatal("jinhu has no initiated work order")
	}
	db.Model(&BizWoLog{}).Where("actor_id = ? AND to_status = ?", 2, "done").Count(&done)
	if done == 0 {
		t.Fatal("jinhu has no completed work-order receipt")
	}
	var log BizWoLog
	if err := db.Where("actor_id = ? AND to_status = ?", 2, "done").First(&log).Error; err != nil {
		t.Fatal(err)
	}
	if time.Since(log.CreatedAt) > 7*24*time.Hour || log.Opinion == "" {
		t.Fatalf("completion log is not recent or lacks receipt: %+v", log)
	}
	var before int64
	db.Model(&model.WorkOrder{}).Count(&before)
	if err := PolishBizWorkDemoData(db); err != nil {
		t.Fatal(err)
	}
	var after int64
	db.Model(&model.WorkOrder{}).Count(&after)
	if before != after {
		t.Fatalf("rerun duplicated work orders: before=%d after=%d", before, after)
	}
	var jinhuOrders []model.WorkOrder
	db.Where("creator = ?", "金湖厂长").Find(&jinhuOrders)
	for _, wo := range jinhuOrders {
		if wo.PlantID != 1 {
			t.Fatalf("jinhu demo order escaped plant scope: %+v", wo)
		}
	}

	gin.SetMode(gin.TestMode)
	h := &H{DB: db}
	for _, tc := range []struct {
		userID uint
		role   string
		path   string
		plants []uint
		name   string
	}{{1, "admin", "/1/", []uint{1, 2}, "admin"}, {2, "plant_mgr", "/1/2/3/", []uint{1}, "jinhu"}} {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			r.GET("/api/biz/work/home", func(c *gin.Context) {
				c.Set("sw.scope", &mw.Scope{UserID: tc.userID, Role: tc.role, RootPath: tc.path, PlantIDs: tc.plants})
				c.Next()
			}, h.bizLoad(), h.bizWorkHome)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", "/api/biz/work/home", nil))
			if w.Code != 200 {
				t.Fatalf("home status=%d body=%s", w.Code, w.Body.String())
			}
			var body struct {
				Data struct {
					Mine []any `json:"mine"`
					Done []any `json:"done"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if len(body.Data.Mine) == 0 || len(body.Data.Done) == 0 {
				t.Fatalf("%s home missing mine/done: %s", tc.name, w.Body.String())
			}
		})
	}
}
