package limsqc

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
	"time"
)

func TestLeastSquaresAndQualityCalculations(t *testing.T) {
	s, b, r, err := FitLeastSquares([]StandardPoint{{X: 0, Y: 1}, {X: 1, Y: 3}, {X: 2, Y: 5}})
	if err != nil || s != 2 || b != 1 || r != 1 {
		t.Fatalf("最小二乘结果不正确：%.4f %.4f %.4f %v", s, b, r, err)
	}
	rpd, err := CalculateRPD(100, 90)
	if err != nil || rpd != 10.53 {
		t.Fatalf("RPD计算不正确：%.2f %v", rpd, err)
	}
	recovery, err := CalculateRecovery(10, 19, 10)
	if err != nil || recovery != 90 {
		t.Fatalf("回收率计算不正确：%.2f %v", recovery, err)
	}
}

func TestQualityAndInstrumentGates(t *testing.T) {
	if _, _, _, err := FitLeastSquares([]StandardPoint{{X: 1, Y: 1}, {X: 2, Y: 2}}); err == nil {
		t.Fatal("少于三个标准点未被拦截")
	}
	old := time.Now().AddDate(0, 0, -1)
	if !instrumentLocked(Instrument{Status: "在用", NextDueAt: &old}, time.Now()) {
		t.Fatal("超期仪器未被锁定")
	}
	if _, err := CalculateRecovery(1, 2, 0); err == nil {
		t.Fatal("加标量为零未被拦截")
	}
}

func TestSchemaAndPolishGuard(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:limsqc-schema?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable(&Instrument{}) {
		t.Fatal("无厂站档案时不应创建或写入业务表")
	}
	if EnsureSchema(db) != nil {
		t.Fatal("空库建表失败")
	}
	if err = db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&model.Plant{Base: model.Base{ID: 41}, Name: "一厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err = PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err = db.Model(&Instrument{}).Count(&n).Error; err != nil || n < 3 {
		t.Fatalf("仪器记录不足：%d %v", n, err)
	}
	if err = PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var n2 int64
	_ = db.Model(&Instrument{}).Count(&n2)
	if n != n2 {
		t.Fatalf("重复写入：%d %d", n, n2)
	}
}

func TestPlantScopeAndCurveActivation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:limsqc-http?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&model.Plant{Base: model.Base{ID: 41}, Name: "一厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{41}}); c.Next() })
	Register(r.Group("/biz/t62-lims-qc"), db)
	call := func(method, path string, body any, want int) []byte {
		raw, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s 返回%d，期望%d：%s", method, path, w.Code, want, w.Body.String())
		}
		return w.Body.Bytes()
	}
	future := time.Now().AddDate(0, 1, 0).Format(time.RFC3339)
	call("POST", "/biz/t62-lims-qc/instruments", gin.H{"plantId": 41, "code": "UV-1", "name": "分光光度计", "verificationCycleDay": 365, "nextDueAt": future, "status": "在用"}, 200)
	call("GET", "/biz/t62-lims-qc/instruments?plantId=42", nil, 403)
	call("POST", "/biz/t62-lims-qc/curves", gin.H{"plantId": 41, "name": "曲线", "points": "[{\"x\":0,\"y\":0},{\"x\":1,\"y\":1},{\"x\":2,\"y\":2}]"}, 200)
}

func TestSignBatchQualityAndInstrumentGates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:limsqc-sign?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	due, old := time.Now().AddDate(0, 0, 1), time.Now().AddDate(0, 0, -1)
	goodInstrument := Instrument{PlantID: 41, Code: "UV-1", Name: "分光光度计", VerificationCycleDay: 365, NextDueAt: &due, Status: "在用"}
	oldInstrument := Instrument{PlantID: 41, Code: "UV-2", Name: "旧分光光度计", VerificationCycleDay: 365, NextDueAt: &old, Status: "在用"}
	curve := CalibrationCurve{PlantID: 41, Name: "有效曲线", Slope: 1, R2: 1, Active: true, Status: "有效"}
	if err = db.Create(&goodInstrument).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&oldInstrument).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&curve).Error; err != nil {
		t.Fatal(err)
	}
	if goodInstrument.ID == 0 || oldInstrument.ID == 0 || curve.ID == 0 {
		t.Fatal("仪器和曲线编号未生成")
	}
	valid := AnalysisBatch{PlantID: 41, BatchNo: "批次甲", InstrumentID: goodInstrument.ID, CurveID: curve.ID, BlankValue: .005, DetectionLimit: .01, ParallelA: 1, ParallelB: 1.05, BaseValue: 1, SpikedValue: 2, AddedValue: 1}
	badRPD := AnalysisBatch{PlantID: 41, BatchNo: "批次乙", InstrumentID: goodInstrument.ID, CurveID: curve.ID, BlankValue: .005, DetectionLimit: .01, ParallelA: 1, ParallelB: 1.3, BaseValue: 1, SpikedValue: 2, AddedValue: 1}
	locked := AnalysisBatch{PlantID: 41, BatchNo: "批次丙", InstrumentID: oldInstrument.ID, CurveID: curve.ID, BlankValue: .005, DetectionLimit: .01, ParallelA: 1, ParallelB: 1, BaseValue: 1, SpikedValue: 2, AddedValue: 1}
	if err = db.Create(&valid).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&badRPD).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&locked).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{41}}); c.Next() })
	Register(r.Group("/biz/t62-lims-qc"), db)
	call := func(id uint, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest("PUT", "/biz/t62-lims-qc/batches/"+strconv.Itoa(int(id))+"/sign", bytes.NewBufferString("{\"reportNo\":\"CMA-合格\"}"))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("批次%d返回%d，期望%d：%s", id, w.Code, want, w.Body.String())
		}
	}
	call(valid.ID, 200)
	call(badRPD.ID, 400)
	call(locked.ID, 400)
}
