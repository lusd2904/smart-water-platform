package eampro

import (
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"strconv"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"testing"
)

func TestEngineGatesAndNullMeasurements(t *testing.T) {
	h, r, s := CalculateCBM(nil, nil, nil)
	if h != nil || r != nil || s != "待补测" {
		t.Fatal("缺测必须保留为空")
	}
	if validateSettlement(0, 0) == nil || validateSettlement(2, 3) == nil {
		t.Fatal("VMI 消耗门禁失效")
	}
	if validateAward(Supplier{Blacklisted: true}, "甲", "乙") == nil || validateAward(Supplier{}, "甲", "甲") == nil {
		t.Fatal("招采门禁失效")
	}
	if validateScrap("甲", "甲") == nil {
		t.Fatal("报废同名双签未拦截")
	}
}
func TestDemoSeedEmptyAndIdempotent(t *testing.T) {
	db, e := gorm.Open(sqlite.Open("file:eampro-demo?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	if e = db.Create(&[]model.Plant{{OrgID: 101, Name: "一厂"}, {OrgID: 102, Name: "二厂"}}).Error; e != nil {
		t.Fatal(e)
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var n int64
	if e = db.Model(&CbmRecord{}).Count(&n).Error; e != nil || n < 3 {
		t.Fatalf("演示数据未写入: %d %v", n, e)
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var n2 int64
	if e = db.Model(&CbmRecord{}).Count(&n2).Error; e != nil || n != n2 {
		t.Fatalf("种子非幂等: %d %d %v", n, n2, e)
	}
}

func TestHTTPIntegration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, e := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	if e = db.Create(&[]model.Plant{{Base: model.Base{ID: 41}, OrgID: 41, Name: "北厂"}, {Base: model.Base{ID: 42}, OrgID: 42, Name: "南厂"}}).Error; e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	r := gin.New()
	g := r.Group("/biz/t61-eam-pro", func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{41}}); c.Next() })
	RegisterRoutes(g, db)
	call := func(method, path string, body any, want int) json.RawMessage {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/biz/t61-eam-pro"+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d %s", method, path, w.Code, want, w.Body.String())
		}
		var out struct{ Data json.RawMessage }
		if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
			t.Fatal(e)
		}
		return out.Data
	}
	id := func(raw json.RawMessage) string {
		var v struct{ ID uint }
		if e := json.Unmarshal(raw, &v); e != nil {
			t.Fatal(e)
		}
		return strconv.Itoa(int(v.ID))
	}
	cb := call("POST", "/cbm", gin.H{"plantId": 41, "assetCode": "缺测泵"}, 200)
	var c CbmRecord
	if e = json.Unmarshal(cb, &c); e != nil || c.Health != nil || c.RULHours != nil || c.Vibration != nil {
		t.Fatalf("缺测保持 null: %s", cb)
	}
	call("PUT", "/cbm/"+id(cb)+"/work-order", gin.H{"workOrder": "检修-2026-01"}, 200)
	call("POST", "/cbm", gin.H{"plantId": 41, "assetCode": "低健康泵", "vibration": 10, "temperature": 90, "ironPpm": 70}, 200)
	call("POST", "/stocks", gin.H{"plantId": 41, "name": "轴承", "onHand": 2, "dailyUse": 2, "leadDays": 4, "safetyDays": 3}, 200)
	vm := call("POST", "/vmi", gin.H{"plantId": 41, "supplier": "清源", "item": "密封圈"}, 200)
	call("PUT", "/vmi/"+id(vm)+"/settle", gin.H{"quantity": 1}, 400)
	call("PUT", "/vmi/"+id(vm)+"/consume", gin.H{"consumed": 4}, 200)
	call("PUT", "/vmi/"+id(vm)+"/settle", gin.H{"quantity": 5}, 400)
	call("PUT", "/vmi/"+id(vm)+"/settle", gin.H{"quantity": 3}, 200)
	call("PUT", "/vmi/"+id(vm)+"/settle", gin.H{"quantity": 2}, 400)
	su := call("POST", "/suppliers", gin.H{"plantId": 41, "name": "清源", "status": "准入有效"}, 200)
	bidBody := gin.H{"plantId": 41, "title": "年度轴承招标", "supplierId": mustID(t, su), "applicant": "张工", "techScore": 80, "bizScore": 90, "techWeight": 60, "bizWeight": 40}
	bi := call("POST", "/bids", bidBody, 200)
	call("PUT", "/bids/"+id(bi)+"/award", gin.H{"applicant": "张工", "approver": "张工"}, 400)
	call("PUT", "/suppliers/"+id(su)+"/admission", gin.H{"status": "准入有效"}, 200)
	call("PUT", "/suppliers/"+id(su)+"/admission", gin.H{"status": "准入有效"}, 200)
	call("PUT", "/suppliers/"+id(su)+"/blacklist", gin.H{"blacklisted": true}, 200)
	call("POST", "/bids", bidBody, 400)
	call("PUT", "/bids/"+id(bi)+"/award", gin.H{"applicant": "张工", "approver": "李工"}, 400)
	call("PUT", "/suppliers/"+id(su)+"/blacklist", gin.H{"blacklisted": false}, 200)
	call("PUT", "/suppliers/"+id(su)+"/admission", gin.H{"status": "准入有效"}, 200)
	call("PUT", "/bids/"+id(bi)+"/award", gin.H{"applicant": "张工", "approver": "李工"}, 200)
	for _, stage := range []string{"采购", "转固", "维保", "大修", "报废"} {
		call("POST", "/lcc", gin.H{"plantId": 41, "assetCode": "泵-A", "stage": stage, "amount": 10}, 200)
	}
	call("POST", "/scrap", gin.H{"plantId": 41, "assetCode": "泵-A", "financeSigner": "财务"}, 400)
	call("POST", "/scrap", gin.H{"plantId": 41, "assetCode": "泵-A", "financeSigner": "同名", "equipmentSigner": " 同名 "}, 400)
	call("POST", "/scrap", gin.H{"plantId": 41, "assetCode": "泵-A", "financeSigner": "财务", "equipmentSigner": "设备"}, 200)
	for _, path := range []string{"/cbm", "/stocks", "/vmi", "/suppliers", "/bids", "/lcc", "/scrap"} {
		call("GET", path, nil, 200)
		call("GET", path+"?plantId=41", nil, 200)
		call("GET", path+"?plantId=42", nil, 403)
	}
	call("POST", "/cbm", gin.H{"plantId": 42, "assetCode": "越权"}, 403)
	hidden := CbmRecord{PlantID: 42, AssetCode: "南厂泵"}
	if e = db.Create(&hidden).Error; e != nil {
		t.Fatal(e)
	}
	call("PUT", "/cbm/"+strconv.Itoa(int(hidden.ID))+"/work-order", gin.H{"workOrder": "越权"}, 403)
	raw := call("GET", "/cbm", nil, 200)
	if bytes.Contains(raw, []byte("南厂泵")) {
		t.Fatal("厂站列表泄露")
	}
}
func mustID(t *testing.T, b json.RawMessage) uint {
	t.Helper()
	var v struct{ ID uint }
	if e := json.Unmarshal(b, &v); e != nil {
		t.Fatal(e)
	}
	return v.ID
}

func TestDemoAllTablesEmptyAndIndependent(t *testing.T) {
	db, e := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if EnsureSchema(nil) == nil || PolishDemoData(nil) == nil {
		t.Fatal("空连接应返回错误")
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if db.Migrator().HasTable(&CbmRecord{}) {
		t.Fatal("无厂站不应创建领域数据")
	}
	if e = db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if db.Migrator().HasTable(&CbmRecord{}) {
		t.Fatal("空厂站库不应写数据")
	}
	if e = db.Create(&[]model.Plant{{Base: model.Base{ID: 71}, OrgID: 71, Name: "东厂"}, {Base: model.Base{ID: 72}, OrgID: 72, Name: "西厂"}}).Error; e != nil {
		t.Fatal(e)
	}
	tables := []any{&CbmRecord{}, &SpareStock{}, &VMISettlement{}, &Supplier{}, &Bid{}, &LCCRecord{}, &ScrapApproval{}}
	for i := 0; i < 2; i++ {
		if e = PolishDemoData(db); e != nil {
			t.Fatal(e)
		}
		for _, v := range tables {
			var n int64
			if e = db.Model(v).Count(&n).Error; e != nil || n < 3 || n > 4 {
				t.Fatalf("演示记录 %T 数量 %d 错误 %v", v, n, e)
			}
			var invalid int64
			if e = db.Model(v).Where("plant_id NOT IN ?", []uint{71, 72}).Count(&invalid).Error; e != nil || invalid > 0 {
				t.Fatal("演示数据引用了不存在的厂站")
			}
		}
	}
	if e = db.Where("1 = 1").Delete(&SpareStock{}).Error; e != nil {
		t.Fatal(e)
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var n int64
	if e = db.Model(&SpareStock{}).Count(&n).Error; e != nil || n != 3 {
		t.Fatal("应按表独立补齐")
	}
}
