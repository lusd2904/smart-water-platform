package pipedisinf

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var testDBSeq atomic.Int64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), testDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func setupRouter(db *gorm.DB, scopeFn func(*gin.Context) *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if sc := scopeFn(c); sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(r.Group("/biz/t86-pipe-disinf"), db)
	return r
}

func doJSON(r *gin.Engine, method, url string, payload any) *httptest.ResponseRecorder {
	var body []byte
	if payload != nil {
		body, _ = json.Marshal(payload)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, url, bytes.NewReader(body))
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	r.ServeHTTP(w, req)
	return w
}

func seedSection(t *testing.T, db *gorm.DB, plantID uint, code, road string, dn int, lengthM, workMpa float64) PipeSection {
	t.Helper()
	sec := PipeSection{
		PlantID:       plantID,
		SectionCode:   code,
		RoadName:      road,
		DNMm:          dn,
		LengthM:       lengthM,
		WorkMpa:       workMpa,
		Creator:       "建档员甲",
		CreatorUserID: 101,
	}
	if err := CreateSection(db, &sec, []uint{plantID}); err != nil {
		t.Fatal(err)
	}
	return sec
}

func TestEmptyPlantIDsWrite403EmptySliceAndScopeIsolation(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一水厂", BizType: "supply"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "第二水厂", BizType: "supply"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 101}, Username: "op1", Name: "操作员甲"}).Error

	var curScope *mw.Scope
	r := setupRouter(db, func(*gin.Context) *mw.Scope { return curScope })

	// 1. 非 admin 空 PlantIDs：全部 GET 返回 200 且 list 为空切片 []（严禁返回 null）
	curScope = &mw.Scope{UserID: 101, Role: "operator", PlantIDs: nil}
	for _, path := range []string{"/sections", "/tests", "/samples", "/permits"} {
		w := doJSON(r, http.MethodGet, "/biz/t86-pipe-disinf"+path, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("empty scope GET %s status=%d body=%s", path, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"list":[]`) {
			t.Fatalf("GET %s must encode empty slice [], got %s", path, w.Body.String())
		}
	}

	// 2. 空 PlantIDs 所有 POST/PUT 入口优先返回 403（即使 uid==0 或参数不完整）
	curScope = &mw.Scope{UserID: 0, Role: "operator", PlantIDs: nil}
	writeCases := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/sections", map[string]any{"plantId": 1, "sectionCode": "S1", "roadName": "中路", "dnMm": 600, "lengthM": 500, "workMpa": 0.6}},
		{http.MethodPost, "/tests", map[string]any{"plantId": 1, "sectionId": 1, "testNo": "T1", "testMpa": 0.9, "dropMpa": 0.02, "soakHours": 24, "chlorineMgL": 25}},
		{http.MethodPost, "/samples", map[string]any{"plantId": 1, "sectionId": 1, "sampleNo": "L1", "turbidityNtu": 0.5, "residualClMgL": 0.8, "coliformDetected": false}},
		{http.MethodPost, "/permits", map[string]any{"plantId": 1, "sectionId": 1, "permitNo": "P1", "tieInNote": "申请并网"}},
		{http.MethodPut, "/permits/1/approve", nil},
		{http.MethodPut, "/permits/1/reject", map[string]any{"reason": "退回"}},
		{http.MethodPut, "/permits/abc/approve", nil},
	}
	for _, tc := range writeCases {
		w := doJSON(r, tc.method, "/biz/t86-pipe-disinf"+tc.path, tc.body)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope %s %s expected 403, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 3. 厂站数据隔离与跨厂外键拦截
	s1 := seedSection(t, db, 1, "PD-SC-1", "东路DN600", 600, 500, 0.6)
	s2 := seedSection(t, db, 2, "PD-SC-2", "西路DN800", 800, 600, 0.8)

	curScope = &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}}
	w := doJSON(r, http.MethodGet, "/biz/t86-pipe-disinf/sections?plantId=2", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross plant query expected 403, got %d", w.Code)
	}
	w = doJSON(r, http.MethodGet, "/biz/t86-pipe-disinf/sections", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("plant 1 GET sections status=%d", w.Code)
	}
	var listResp struct {
		Data struct {
			List []PipeSection `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 1 || listResp.Data.List[0].ID != s1.ID {
		t.Fatalf("expected only plant 1 section, got %+v", listResp.Data.List)
	}

	// 跨厂外键关联：厂站 1 提交关联 s2 (plant 2) 的试压/化验/许可均必须失败
	if err := CreateTest(db, &PressureDisinf{
		PlantID: 1, SectionID: s2.ID, TestNo: "T-CROSS", TestMpa: 1.2, DropMpa: 0.02, SoakHours: 24, ChlorineMgL: 25,
		Inspector: "操作员甲", InspectorUserID: 101,
	}, []uint{1}, time.Now().UTC()); err == nil {
		t.Fatal("cross plant test must fail")
	}
	if err := CreateSample(db, &FlushLabSample{
		PlantID: 1, SectionID: s2.ID, SampleNo: "L-CROSS", TurbidityNtu: 0.4, ResidualClMgL: 0.8, ColiformDetected: false,
		Analyst: "操作员甲", AnalystUserID: 101,
	}, []uint{1}, time.Now().UTC()); err == nil {
		t.Fatal("cross plant sample must fail")
	}
	if err := CreatePermit(db, &TieInPermit{
		PlantID: 1, SectionID: s2.ID, PermitNo: "P-CROSS", TieInNote: "跨厂", Creator: "操作员甲", CreatorUserID: 101,
	}, []uint{1}); err == nil {
		t.Fatal("cross plant permit must fail")
	}

	// 4. admin 空 PlantIDs 返回全量数据
	curScope = &mw.Scope{UserID: 1, Role: "admin", PlantIDs: nil}
	w = doJSON(r, http.MethodGet, "/biz/t86-pipe-disinf/sections", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("admin GET sections status=%d", w.Code)
	}
	_ = json.Unmarshal(w.Body.Bytes(), &listResp)
	if len(listResp.Data.List) != 2 {
		t.Fatalf("admin expected 2 sections, got %d", len(listResp.Data.List))
	}
}

func TestWriteReadbackIgnoresBadPlantIdQueryParam(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一水厂", BizType: "supply"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 201}, Username: "u_insp", Name: "检验员"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 202}, Username: "u_lab", Name: "化验员"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 203}, Username: "u_req", Name: "申请人"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 204}, Username: "u_app", Name: "核准人"}).Error

	now := time.Now().UTC()
	sec := seedSection(t, db, 1, "PD-Q-1", "解放路DN600", 600, 400, 0.6)

	t1 := now.Add(-10 * time.Minute)
	if err := CreateTest(db, &PressureDisinf{
		PlantID: 1, SectionID: sec.ID, TestNo: "T-Q-1", TestMpa: 0.90, DropMpa: 0.03, SoakHours: 24.0, ChlorineMgL: 22.0,
		TestedAt: &t1, Inspector: "检验员", InspectorUserID: 201,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	t2 := now.Add(-6 * time.Minute)
	if err := CreateSample(db, &FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-Q-1", TurbidityNtu: 0.5, ResidualClMgL: 0.8, ColiformDetected: false,
		SampledAt: &t2, Analyst: "化验员", AnalystUserID: 202,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	t3 := now.Add(-2 * time.Minute)
	if err := CreateSample(db, &FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-Q-2", TurbidityNtu: 0.4, ResidualClMgL: 0.7, ColiformDetected: false,
		SampledAt: &t3, Analyst: "化验员", AnalystUserID: 202,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	pRej := TieInPermit{PlantID: 1, SectionID: sec.ID, PermitNo: "PRM-Q-REJ", TieInNote: "首次申请", Creator: "申请人", CreatorUserID: 203}
	if err := CreatePermit(db, &pRej, []uint{1}); err != nil {
		t.Fatal(err)
	}

	r := setupRouter(db, func(*gin.Context) *mw.Scope {
		return &mw.Scope{UserID: 204, Role: "operator", PlantIDs: []uint{1}}
	})

	// PUT ?plantId=abc 驳回与核准均必须直接返回实体（200），严禁调用 h.query 解析 URL 参数！
	w := doJSON(r, http.MethodPut, fmt.Sprintf("/biz/t86-pipe-disinf/permits/%d/reject?plantId=abc", pRej.ID), map[string]any{"reason": "补充阀门井照片"})
	if w.Code != http.StatusOK {
		t.Fatalf("PUT reject with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	pOk := TieInPermit{PlantID: 1, SectionID: sec.ID, PermitNo: "PRM-Q-OK", TieInNote: "补齐资料再申请", Creator: "申请人", CreatorUserID: 203}
	if err := CreatePermit(db, &pOk, []uint{1}); err != nil {
		t.Fatal(err)
	}
	w = doJSON(r, http.MethodPut, fmt.Sprintf("/biz/t86-pipe-disinf/permits/%d/approve?plantId=abc", pOk.ID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT approve with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), PermitStatusApproved) {
		t.Fatalf("PUT approve response missing approved status: %s", w.Body.String())
	}
}

func TestPressureDisinfFailLocksAndMonotonicBaseline(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	sec := seedSection(t, db, 1, "PD-TST-1", "人民路DN600", 600, 500, 0.6) // 1.5 * 0.6 = 0.90 MPa

	// 1. 试验压力不足 (0.89 < 0.90)：必须落库留证不回滚，原子锁定并推进 last_test_fail_id/at
	t1 := now.Add(-20 * time.Minute)
	f1 := PressureDisinf{
		PlantID: 1, SectionID: sec.ID, TestNo: "T-F1", TestMpa: 0.89, DropMpa: 0.02, SoakHours: 24.0, ChlorineMgL: 25.0,
		TestedAt: &t1, Inspector: "检验员A", InspectorUserID: 301,
	}
	if err := CreateTest(db, &f1, []uint{1}, now); err != nil {
		t.Fatalf("failed test must persist without rollback, got err=%v", err)
	}
	if f1.Passed || f1.ID == 0 {
		t.Fatalf("expected persisted failed test, got %+v", f1)
	}
	var gotSec PipeSection
	_ = db.First(&gotSec, sec.ID).Error
	if gotSec.Status != SectionStatusLocked || gotSec.LastTestFailID != f1.ID || gotSec.LastTestFailAt == nil || !gotSec.LastTestFailAt.UTC().Equal(t1) {
		t.Fatalf("section test fail baseline mismatch: %+v", gotSec)
	}

	// 2. 倒填时间的二次失败（压降超标 0.06 > 0.05、浸泡时长不足 23.9 < 24、有效氯不足 19.9 < 20）：
	//    last_test_fail_id 单调递增，last_test_fail_at 保持 t1 防倒退！
	tEarlier := now.Add(-40 * time.Minute)
	f2 := PressureDisinf{
		PlantID: 1, SectionID: sec.ID, TestNo: "T-F2", TestMpa: 0.95, DropMpa: 0.06, SoakHours: 24.0, ChlorineMgL: 25.0,
		TestedAt: &tEarlier, Inspector: "检验员A", InspectorUserID: 301,
	}
	if err := CreateTest(db, &f2, []uint{1}, now); err != nil {
		t.Fatalf("second failed test must persist, got err=%v", err)
	}
	if f2.Passed {
		t.Fatal("dropMpa=0.06 must fail")
	}
	_ = db.First(&gotSec, sec.ID).Error
	if gotSec.LastTestFailID != f2.ID {
		t.Fatalf("last_test_fail_id expected %d, got %d", f2.ID, gotSec.LastTestFailID)
	}
	if !gotSec.LastTestFailAt.UTC().Equal(t1) {
		t.Fatalf("last_test_fail_at regressed! want %v got %v", t1, gotSec.LastTestFailAt)
	}

	// 浸泡时长 < 24h 与有效氯 < 20mg/L 同样自动判定失败
	t3 := now.Add(-15 * time.Minute)
	f3 := PressureDisinf{
		PlantID: 1, SectionID: sec.ID, TestNo: "T-F3", TestMpa: 0.95, DropMpa: 0.02, SoakHours: 23.5, ChlorineMgL: 25.0,
		TestedAt: &t3, Inspector: "检验员A", InspectorUserID: 301,
	}
	if err := CreateTest(db, &f3, []uint{1}, now); err != nil || f3.Passed {
		t.Fatalf("soakHours=23.5 must persist as failed, err=%v passed=%v", err, f3.Passed)
	}
	t4 := now.Add(-12 * time.Minute)
	f4 := PressureDisinf{
		PlantID: 1, SectionID: sec.ID, TestNo: "T-F4", TestMpa: 0.95, DropMpa: 0.02, SoakHours: 24.0, ChlorineMgL: 19.5,
		TestedAt: &t4, Inspector: "检验员A", InspectorUserID: 301,
	}
	if err := CreateTest(db, &f4, []uint{1}, now); err != nil || f4.Passed {
		t.Fatalf("chlorineMgL=19.5 must persist as failed, err=%v passed=%v", err, f4.Passed)
	}

	var cnt int64
	_ = db.Model(&PressureDisinf{}).Where("section_id = ? AND passed = ?", sec.ID, false).Count(&cnt).Error
	if cnt != 4 {
		t.Fatalf("expected 4 persisted failed tests, got %d", cnt)
	}
}

func TestLabFailColiformTurbidityLocksAndMonotonicBaseline(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	sec := seedSection(t, db, 1, "PD-LAB-1", "建设路DN500", 500, 300, 0.6)

	// 1. 大肠菌群检出 -> 落库留证并自动锁定
	t1 := now.Add(-20 * time.Minute)
	l1 := FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-F1", TurbidityNtu: 0.4, ResidualClMgL: 0.8, ColiformDetected: true,
		SampledAt: &t1, Analyst: "化验员A", AnalystUserID: 311,
	}
	if err := CreateSample(db, &l1, []uint{1}, now); err != nil {
		t.Fatalf("coliform fail must persist without rollback, err=%v", err)
	}
	if l1.Passed {
		t.Fatal("coliform detected must fail")
	}
	var gotSec PipeSection
	_ = db.First(&gotSec, sec.ID).Error
	if gotSec.Status != SectionStatusLocked || gotSec.LastLabFailID != l1.ID || gotSec.LastLabFailAt == nil || !gotSec.LastLabFailAt.UTC().Equal(t1) {
		t.Fatalf("section lab fail baseline mismatch: %+v", gotSec)
	}

	// 2. 倒填时间浊度超标 (1.01 > 1.0) -> last_lab_fail_id 单调增、last_lab_fail_at 保持 t1 防倒退
	tEarlier := now.Add(-50 * time.Minute)
	l2 := FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-F2", TurbidityNtu: 1.01, ResidualClMgL: 0.8, ColiformDetected: false,
		SampledAt: &tEarlier, Analyst: "化验员A", AnalystUserID: 311,
	}
	if err := CreateSample(db, &l2, []uint{1}, now); err != nil {
		t.Fatalf("turbidity fail must persist, err=%v", err)
	}
	if l2.Passed {
		t.Fatal("turbidity=1.01 must fail")
	}
	_ = db.First(&gotSec, sec.ID).Error
	if gotSec.LastLabFailID != l2.ID || !gotSec.LastLabFailAt.UTC().Equal(t1) {
		t.Fatalf("lab monotonic baseline regressed: id=%d (want %d) at=%v (want %v)", gotSec.LastLabFailID, l2.ID, gotSec.LastLabFailAt, t1)
	}

	// 3. 余氯不足 (<0.3) 与余氯过高 (>4.0) 均自动判定失败
	l3 := FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-F3", TurbidityNtu: 0.5, ResidualClMgL: 0.29, ColiformDetected: false,
		SampledAt: ptrT(now.Add(-15 * time.Minute)), Analyst: "化验员A", AnalystUserID: 311,
	}
	if err := CreateSample(db, &l3, []uint{1}, now); err != nil || l3.Passed {
		t.Fatalf("residualCl=0.29 must fail, err=%v passed=%v", err, l3.Passed)
	}
	l4 := FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-F4", TurbidityNtu: 0.5, ResidualClMgL: 4.01, ColiformDetected: false,
		SampledAt: ptrT(now.Add(-10 * time.Minute)), Analyst: "化验员A", AnalystUserID: 311,
	}
	if err := CreateSample(db, &l4, []uint{1}, now); err != nil || l4.Passed {
		t.Fatalf("residualCl=4.01 must fail, err=%v passed=%v", err, l4.Passed)
	}
}

func TestTieInGatesConsecutiveTwoLabsThirdFailAndThreePartyDualSign(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	sec := seedSection(t, db, 1, "PD-GATE-1", "中山路DN800", 800, 900, 0.8) // 1.5 * 0.8 = 1.20 MPa

	// 1. 提交并网申请单，拦截同 section_id 重复待审批 (409)
	prm := TieInPermit{
		PlantID: 1, SectionID: sec.ID, PermitNo: "PRM-G-1", TieInNote: "准备并网",
		Creator: "CreatorUser", CreatorUserID: 501,
	}
	if err := CreatePermit(db, &prm, []uint{1}); err != nil {
		t.Fatal(err)
	}
	prmDup := TieInPermit{
		PlantID: 1, SectionID: sec.ID, PermitNo: "PRM-G-DUP", TieInNote: "重复提交",
		Creator: "CreatorUser", CreatorUserID: 501,
	}
	err := CreatePermit(db, &prmDup, []uint{1})
	var re requestError
	if !errors.As(err, &re) || re.code != http.StatusConflict {
		t.Fatalf("duplicate pending permit expected 409 conflict, got %v", err)
	}

	// 无试压记录 -> 拦截并网
	if _, err := ApprovePermit(db, prm.ID, []uint{1}, "ApproverUser", 509, now); err == nil {
		t.Fatal("missing pressure test must block tie-in approval")
	}

	// 2. 录入合格试压浸泡记录
	if err := CreateTest(db, &PressureDisinf{
		PlantID: 1, SectionID: sec.ID, TestNo: "T-G-1", TestMpa: 1.20, DropMpa: 0.03, SoakHours: 24.5, ChlorineMgL: 22.0,
		TestedAt: ptrT(now.Add(-40 * time.Minute)), Inspector: "InspectorUser", InspectorUserID: 502,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 仅 1 次化验合格 -> 必须拦截并网！
	if err := CreateSample(db, &FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-G-1", TurbidityNtu: 0.50, ResidualClMgL: 0.80, ColiformDetected: false,
		SampledAt: ptrT(now.Add(-30 * time.Minute)), Analyst: "AnalystUser", AnalystUserID: 503,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApprovePermit(db, prm.ID, []uint{1}, "ApproverUser", 509, now); err == nil {
		t.Fatal("only 1 passing lab sample must block tie-in approval")
	}

	// 3. 录入第 2 次合格化验后，又录入第 3 次不合格化验 -> 必须拦截并网！
	if err := CreateSample(db, &FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-G-2", TurbidityNtu: 0.45, ResidualClMgL: 0.75, ColiformDetected: false,
		SampledAt: ptrT(now.Add(-25 * time.Minute)), Analyst: "AnalystUser", AnalystUserID: 503,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if err := CreateSample(db, &FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-G-3-FAIL", TurbidityNtu: 1.35, ResidualClMgL: 0.70, ColiformDetected: false,
		SampledAt: ptrT(now.Add(-20 * time.Minute)), Analyst: "AnalystUser", AnalystUserID: 503,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApprovePermit(db, prm.ID, []uint{1}, "ApproverUser", 509, now); err == nil {
		t.Fatal("3rd failed lab sample after 2 passes must block tie-in approval")
	}

	// 第 3 次失败后仅补录 1 次合格化验 -> 仍不足连续两次（旧合格早于 last_lab_fail_id），必须拦截！
	if err := CreateSample(db, &FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-G-4-PASS", TurbidityNtu: 0.40, ResidualClMgL: 0.85, ColiformDetected: false,
		SampledAt: ptrT(now.Add(-10 * time.Minute)), Analyst: "AnalystUser", AnalystUserID: 503,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApprovePermit(db, prm.ID, []uint{1}, "ApproverUser", 509, now); err == nil {
		t.Fatal("only 1 passing lab sample after fail baseline must block tie-in approval")
	}

	// 补录第 2 次晚于失败基线的合格化验 -> 满足连续两次水质化验门禁！
	if err := CreateSample(db, &FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-G-5-PASS", TurbidityNtu: 0.35, ResidualClMgL: 0.80, ColiformDetected: false,
		SampledAt: ptrT(now.Add(-5 * time.Minute)), Analyst: "AnalystUser", AnalystUserID: 503,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 4. 严格三方异人双签校验（含 uid==0、同申请人/同试压检验人/同最新化验人、trim+大小写判重）
	badApprovers := []struct {
		name string
		uid  uint
		desc string
	}{
		{"ApproverUser", 0, "uid == 0"},
		{"  ", 509, "blank approver name"},
		{"OtherName", 501, "same uid as creator"},
		{"  creatoruser  ", 601, "same trimmed/fold name as creator"},
		{"OtherName", 502, "same uid as latest inspector"},
		{"  INSPECTORUSER ", 602, "same trimmed/fold name as latest inspector"},
		{"OtherName", 503, "same uid as latest lab analyst"},
		{"  analystuser  ", 603, "same trimmed/fold name as latest lab analyst"},
	}
	for _, tc := range badApprovers {
		if _, err := ApprovePermit(db, prm.ID, []uint{1}, tc.name, tc.uid, now); err == nil {
			t.Fatalf("ApprovePermit should reject %s (name=%q uid=%d)", tc.desc, tc.name, tc.uid)
		}
	}

	// 异人驳回校验：同申请人禁止自驳
	if _, err := RejectPermit(db, prm.ID, []uint{1}, "  CREATORUSER ", 699, "自驳", now); err == nil {
		t.Fatal("same actor reject must fail")
	}

	// 5. 合法第四方核准并网成功 -> 许可单变“已核准并网”，管段变“已获准并网”
	approved, err := ApprovePermit(db, prm.ID, []uint{1}, "ApproverUser", 509, now)
	if err != nil {
		t.Fatalf("valid fourth-party approve failed: %v", err)
	}
	if approved.Status != PermitStatusApproved || approved.ApproverUserID != 509 {
		t.Fatalf("unexpected approved permit: %+v", approved)
	}
	var gotSec PipeSection
	_ = db.First(&gotSec, sec.ID).Error
	if gotSec.Status != SectionStatusTiedIn {
		t.Fatalf("section expected %s, got %s", SectionStatusTiedIn, gotSec.Status)
	}

	// 6. 已获准并网管段禁止再补录试压、化验或提交新许可
	if err := CreateTest(db, &PressureDisinf{
		PlantID: 1, SectionID: sec.ID, TestNo: "T-AFTER-TIEIN", TestMpa: 1.25, DropMpa: 0.02, SoakHours: 24, ChlorineMgL: 25,
		Inspector: "InspectorUser", InspectorUserID: 502,
	}, []uint{1}, now); err == nil {
		t.Fatal("tied-in section must reject new pressure test")
	}
	if err := CreateSample(db, &FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-AFTER-TIEIN", TurbidityNtu: 0.3, ResidualClMgL: 0.8, ColiformDetected: false,
		Analyst: "AnalystUser", AnalystUserID: 503,
	}, []uint{1}, now); err == nil {
		t.Fatal("tied-in section must reject new lab sample")
	}
	if err := CreatePermit(db, &TieInPermit{
		PlantID: 1, SectionID: sec.ID, PermitNo: "PRM-AFTER-TIEIN", TieInNote: "重复申请",
		Creator: "CreatorUser", CreatorUserID: 501,
	}, []uint{1}); err == nil {
		t.Fatal("tied-in section must reject new permit")
	}
}

func TestConcurrentApprovePermitOnlySucceedsOnce(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	sec := seedSection(t, db, 1, "PD-CONC-1", "工业大道DN600", 600, 600, 0.6)

	if err := CreateTest(db, &PressureDisinf{
		PlantID: 1, SectionID: sec.ID, TestNo: "T-CONC-1", TestMpa: 0.92, DropMpa: 0.02, SoakHours: 25.0, ChlorineMgL: 24.0,
		TestedAt: ptrT(now.Add(-20 * time.Minute)), Inspector: "检验员", InspectorUserID: 601,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if err := CreateSample(db, &FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-CONC-1", TurbidityNtu: 0.4, ResidualClMgL: 0.8, ColiformDetected: false,
		SampledAt: ptrT(now.Add(-10 * time.Minute)), Analyst: "化验员", AnalystUserID: 602,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if err := CreateSample(db, &FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-CONC-2", TurbidityNtu: 0.35, ResidualClMgL: 0.75, ColiformDetected: false,
		SampledAt: ptrT(now.Add(-5 * time.Minute)), Analyst: "化验员", AnalystUserID: 602,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	prm := TieInPermit{
		PlantID: 1, SectionID: sec.ID, PermitNo: "PRM-CONC-1", TieInNote: "并发核准测试",
		Creator: "申请人", CreatorUserID: 603,
	}
	if err := CreatePermit(db, &prm, []uint{1}); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var okCount atomic.Int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := ApprovePermit(db, prm.ID, []uint{1}, fmt.Sprintf("审批员%d", idx+1), uint(700+idx), now); err == nil {
				okCount.Add(1)
			}
		}(i)
	}
	wg.Wait()

	if okCount.Load() != 1 {
		t.Fatalf("expected exactly 1 concurrent approve to succeed, got %d", okCount.Load())
	}
	var gotSec PipeSection
	_ = db.First(&gotSec, sec.ID).Error
	if gotSec.Status != SectionStatusTiedIn {
		t.Fatalf("expected section status %s, got %s", SectionStatusTiedIn, gotSec.Status)
	}
}

func TestRounding0001FutureTimeAndDuplicate409(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一水厂", BizType: "supply"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 801}, Username: "u801", Name: "操作员八"}).Error

	now := time.Now().UTC()

	// 1. 0.001 经 Round2 归零拦截 + NaN/Inf 拦截
	if err := CreateSection(db, &PipeSection{
		PlantID: 1, SectionCode: "PD-TINY-LEN", RoadName: "测试路", DNMm: 300, LengthM: 0.001, WorkMpa: 0.6,
		Creator: "操作员八", CreatorUserID: 801,
	}, []uint{1}); err == nil {
		t.Fatal("lengthM=0.001 rounding to 0 must fail")
	}
	if err := CreateSection(db, &PipeSection{
		PlantID: 1, SectionCode: "PD-TINY-MPA", RoadName: "测试路", DNMm: 300, LengthM: 100, WorkMpa: 0.001,
		Creator: "操作员八", CreatorUserID: 801,
	}, []uint{1}); err == nil {
		t.Fatal("workMpa=0.001 rounding to 0 must fail")
	}
	if err := CreateSection(db, &PipeSection{
		PlantID: 1, SectionCode: "PD-NAN", RoadName: "测试路", DNMm: 300, LengthM: math.NaN(), WorkMpa: 0.6,
		Creator: "操作员八", CreatorUserID: 801,
	}, []uint{1}); err == nil {
		t.Fatal("NaN lengthM must fail")
	}

	sec := seedSection(t, db, 1, "PD-NUM-1", "测试干管", 600, 500, 0.6)
	if err := CreateTest(db, &PressureDisinf{
		PlantID: 1, SectionID: sec.ID, TestNo: "T-TINY-MPA", TestMpa: 0.001, DropMpa: 0.02, SoakHours: 24, ChlorineMgL: 25,
		Inspector: "操作员八", InspectorUserID: 801,
	}, []uint{1}, now); err == nil {
		t.Fatal("testMpa=0.001 rounding to 0 must fail")
	}
	if err := CreateTest(db, &PressureDisinf{
		PlantID: 1, SectionID: sec.ID, TestNo: "T-TINY-SOAK", TestMpa: 0.95, DropMpa: 0.02, SoakHours: 0.001, ChlorineMgL: 25,
		Inspector: "操作员八", InspectorUserID: 801,
	}, []uint{1}, now); err == nil {
		t.Fatal("soakHours=0.001 rounding to 0 must fail")
	}

	// 舍入边界验证：turbidity=1.004 -> Round2=1.00 合格；turbidity=1.006 -> Round2=1.01 不合格
	sEdgePass := FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-EDGE-PASS", TurbidityNtu: 1.004, ResidualClMgL: 0.296, ColiformDetected: false,
		SampledAt: ptrT(now.Add(-5 * time.Minute)), Analyst: "操作员八", AnalystUserID: 801,
	}
	if err := CreateSample(db, &sEdgePass, []uint{1}, now); err != nil || !sEdgePass.Passed || sEdgePass.TurbidityNtu != 1.0 || sEdgePass.ResidualClMgL != 0.3 {
		t.Fatalf("expected rounded edge pass (1.00 / 0.30), err=%v row=%+v", err, sEdgePass)
	}
	sEdgeFail := FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-EDGE-FAIL", TurbidityNtu: 1.006, ResidualClMgL: 0.80, ColiformDetected: false,
		SampledAt: ptrT(now.Add(-3 * time.Minute)), Analyst: "操作员八", AnalystUserID: 801,
	}
	if err := CreateSample(db, &sEdgeFail, []uint{1}, now); err != nil || sEdgeFail.Passed || sEdgeFail.TurbidityNtu != 1.01 {
		t.Fatalf("expected rounded edge fail (1.01), err=%v row=%+v", err, sEdgeFail)
	}

	// 2. 未来时间 (> now + 1m) 拦截
	tFuture := now.Add(2 * time.Minute)
	if err := CreateTest(db, &PressureDisinf{
		PlantID: 1, SectionID: sec.ID, TestNo: "T-FUT", TestMpa: 0.95, DropMpa: 0.02, SoakHours: 24, ChlorineMgL: 25,
		TestedAt: &tFuture, Inspector: "操作员八", InspectorUserID: 801,
	}, []uint{1}, now); err == nil {
		t.Fatal("future testedAt > now+1m must fail")
	}
	if err := CreateSample(db, &FlushLabSample{
		PlantID: 1, SectionID: sec.ID, SampleNo: "L-FUT", TurbidityNtu: 0.4, ResidualClMgL: 0.8, ColiformDetected: false,
		SampledAt: &tFuture, Analyst: "操作员八", AnalystUserID: 801,
	}, []uint{1}, now); err == nil {
		t.Fatal("future sampledAt > now+1m must fail")
	}

	// 3. 唯一键冲突返回 HTTP 409
	r := setupRouter(db, func(*gin.Context) *mw.Scope {
		return &mw.Scope{UserID: 801, Role: "operator", PlantIDs: []uint{1}}
	})
	w := doJSON(r, http.MethodPost, "/biz/t86-pipe-disinf/sections", map[string]any{
		"plantId": 1, "sectionCode": "PD-NUM-1", "roadName": "重复管段", "dnMm": 600, "lengthM": 300, "workMpa": 0.6,
	})
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate sectionCode expected 409, got %d body=%s", w.Code, w.Body.String())
	}
	testPayload := map[string]any{
		"plantId": 1, "sectionId": sec.ID, "testNo": "T-HTTP-DUP",
		"testMpa": 0.95, "dropMpa": 0.02, "soakHours": 24, "chlorineMgL": 25,
	}
	if w1 := doJSON(r, http.MethodPost, "/biz/t86-pipe-disinf/tests", testPayload); w1.Code != http.StatusOK {
		t.Fatalf("first test expected 200, got %d body=%s", w1.Code, w1.Body.String())
	}
	if w2 := doJSON(r, http.MethodPost, "/biz/t86-pipe-disinf/tests", testPayload); w2.Code != http.StatusConflict {
		t.Fatalf("duplicate testNo expected 409, got %d body=%s", w2.Code, w2.Body.String())
	}
	samplePayload := map[string]any{
		"plantId": 1, "sectionId": sec.ID, "sampleNo": "L-HTTP-DUP",
		"turbidityNtu": 0.4, "residualClMgL": 0.8, "coliformDetected": false,
	}
	if w1 := doJSON(r, http.MethodPost, "/biz/t86-pipe-disinf/samples", samplePayload); w1.Code != http.StatusOK {
		t.Fatalf("first sample expected 200, got %d body=%s", w1.Code, w1.Body.String())
	}
	if w2 := doJSON(r, http.MethodPost, "/biz/t86-pipe-disinf/samples", samplePayload); w2.Code != http.StatusConflict {
		t.Fatalf("duplicate sampleNo expected 409, got %d body=%s", w2.Code, w2.Body.String())
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 11}, OrgID: 11, Name: "城东供水厂", BizType: "supply"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 22}, OrgID: 22, Name: "城西供水厂", BizType: "supply"}).Error

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("first PolishDemoData failed: %v", err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("second PolishDemoData failed: %v", err)
	}

	var sCnt, tCnt, lCnt, pCnt int64
	_ = db.Model(&PipeSection{}).Count(&sCnt).Error
	_ = db.Model(&PressureDisinf{}).Count(&tCnt).Error
	_ = db.Model(&FlushLabSample{}).Count(&lCnt).Error
	_ = db.Model(&TieInPermit{}).Count(&pCnt).Error
	if sCnt != 4 || tCnt != 6 || lCnt != 8 || pCnt != 2 {
		t.Fatalf("unexpected demo counts after idempotent run: sections=%d tests=%d samples=%d permits=%d", sCnt, tCnt, lCnt, pCnt)
	}

	// 验证演示待审批许可单满足全部硬门禁，第四方审批人可直接核准并网
	var prm TieInPermit
	if err := db.Order("id").First(&prm).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApprovePermit(db, prm.ID, []uint{prm.PlantID}, "供水调度长", 9999, time.Now().UTC()); err != nil {
		t.Fatalf("demo pending permit should be approvable by fourth party, got %v", err)
	}
}

func TestAuditBatchBRegressions(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一水厂", BizType: "supply"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 901}, Username: "u901", Name: "操作员九"}).Error

	var curScope *mw.Scope
	r := setupRouter(db, func(*gin.Context) *mw.Scope { return curScope })

	// 1. P0-B1：缺失 scope（curScope == nil）时，4 个读列表接口必须全部返回 HTTP 403 而非 200 []
	curScope = nil
	for _, path := range []string{"/sections", "/tests", "/samples", "/permits"} {
		w := doJSON(r, http.MethodGet, "/biz/t86-pipe-disinf"+path, nil)
		if w.Code != http.StatusForbidden {
			t.Fatalf("nil scope GET %s expected 403, got %d body=%s", path, w.Code, w.Body.String())
		}
	}

	// 2. P0-B2：业务上限校验与 CreateTest 乘法 +Inf 防护（杜绝 Round2(+Inf)==0 绕过 GB 50268 红线）
	now := time.Now().UTC()
	for _, badSec := range []PipeSection{
		{PlantID: 1, SectionCode: "PD-CAP-MPA1", RoadName: "超压路", DNMm: 600, LengthM: 100, WorkMpa: 100.01, Creator: "甲", CreatorUserID: 901},
		{PlantID: 1, SectionCode: "PD-CAP-MPA2", RoadName: "溢出路", DNMm: 600, LengthM: 100, WorkMpa: 1.5e308, Creator: "甲", CreatorUserID: 901},
		{PlantID: 1, SectionCode: "PD-CAP-LEN", RoadName: "超长路", DNMm: 600, LengthM: MaxSectionLengthM + 1, WorkMpa: 0.6, Creator: "甲", CreatorUserID: 901},
		{PlantID: 1, SectionCode: "PD-CAP-DN", RoadName: "超管径", DNMm: MaxDNMm + 1, LengthM: 100, WorkMpa: 0.6, Creator: "甲", CreatorUserID: 901},
	} {
		row := badSec
		if err := CreateSection(db, &row, []uint{1}); err == nil {
			t.Fatalf("expected CreateSection %s to fail upper bound check", badSec.SectionCode)
		}
	}
	// 边界值 WorkMpa == 100.0 允许建档
	edgeSec := seedSection(t, db, 1, "PD-CAP-OK", "边界路", 600, 500, 100.0)
	if edgeSec.WorkMpa != 100.0 {
		t.Fatalf("expected WorkMpa=100.0, got %v", edgeSec.WorkMpa)
	}

	// 模拟存量脏数据 WorkMpa = 1.5e308（1.5 * 1.5e308 = +Inf），CreateTest 必须在 Round2 前拦截而绝不判定合格
	dirtySec := PipeSection{
		PlantID: 1, SectionCode: "PD-DIRTY-INF", RoadName: "存量超大压力管段",
		DNMm: 600, LengthM: 300, WorkMpa: 1.5e308, Status: SectionStatusPending,
		Creator: "甲", CreatorUserID: 901,
	}
	if err := db.Create(&dirtySec).Error; err != nil {
		t.Fatal(err)
	}
	infTest := PressureDisinf{
		PlantID: 1, SectionID: dirtySec.ID, TestNo: "T-INF-BYPASS",
		TestMpa: 0.01, DropMpa: 0.01, SoakHours: 25, ChlorineMgL: 25,
		Inspector: "检验员", InspectorUserID: 901,
	}
	if err := CreateTest(db, &infTest, []uint{1}, now); err == nil {
		t.Fatalf("CreateTest on WorkMpa=1.5e308 must reject +Inf requiredMpa, got passed=%v", infTest.Passed)
	}

	// 试压与水质化验指标上限拦截
	sec := seedSection(t, db, 1, "PD-B-NORM", "常规路", 600, 500, 0.6)
	for _, badT := range []PressureDisinf{
		{PlantID: 1, SectionID: sec.ID, TestNo: "T-CAP-1", TestMpa: MaxTestPressureMpa + 1, DropMpa: 0.02, SoakHours: 24, ChlorineMgL: 25, Inspector: "甲", InspectorUserID: 901},
		{PlantID: 1, SectionID: sec.ID, TestNo: "T-CAP-2", TestMpa: 0.95, DropMpa: MaxDropPressureMpa + 1, SoakHours: 24, ChlorineMgL: 25, Inspector: "甲", InspectorUserID: 901},
		{PlantID: 1, SectionID: sec.ID, TestNo: "T-CAP-3", TestMpa: 0.95, DropMpa: 0.02, SoakHours: MaxSoakDurationHours + 1, ChlorineMgL: 25, Inspector: "甲", InspectorUserID: 901},
		{PlantID: 1, SectionID: sec.ID, TestNo: "T-CAP-4", TestMpa: 0.95, DropMpa: 0.02, SoakHours: 24, ChlorineMgL: MaxDisinfChlorineMgL + 1, Inspector: "甲", InspectorUserID: 901},
	} {
		row := badT
		if err := CreateTest(db, &row, []uint{1}, now); err == nil {
			t.Fatalf("expected CreateTest %s to fail upper bound check", badT.TestNo)
		}
	}
	for _, badS := range []FlushLabSample{
		{PlantID: 1, SectionID: sec.ID, SampleNo: "S-CAP-1", TurbidityNtu: MaxSampleTurbidityNtu + 1, ResidualClMgL: 0.8, Analyst: "甲", AnalystUserID: 901},
		{PlantID: 1, SectionID: sec.ID, SampleNo: "S-CAP-2", TurbidityNtu: 0.4, ResidualClMgL: MaxSampleResidualClMgL + 1, Analyst: "甲", AnalystUserID: 901},
	} {
		row := badS
		if err := CreateSample(db, &row, []uint{1}, now); err == nil {
			t.Fatalf("expected CreateSample %s to fail upper bound check", badS.SampleNo)
		}
	}

	// 3. P0-B3：POST /tests 与 POST /samples 省略允许为 0 的 *float64 字段必须返回 HTTP 400，显式传 0 正常处理
	curScope = &mw.Scope{UserID: 901, Role: "operator", PlantIDs: []uint{1}}
	for _, tc := range []struct {
		name string
		path string
		body map[string]any
	}{
		{"省略dropMpa", "/tests", map[string]any{"plantId": 1, "sectionId": sec.ID, "testNo": "T-NIL-1", "testMpa": 0.95, "soakHours": 24, "chlorineMgL": 25}},
		{"省略chlorineMgL", "/tests", map[string]any{"plantId": 1, "sectionId": sec.ID, "testNo": "T-NIL-2", "testMpa": 0.95, "dropMpa": 0.02, "soakHours": 24}},
		{"省略turbidityNtu", "/samples", map[string]any{"plantId": 1, "sectionId": sec.ID, "sampleNo": "S-NIL-1", "residualClMgL": 0.8}},
		{"省略residualClMgL", "/samples", map[string]any{"plantId": 1, "sectionId": sec.ID, "sampleNo": "S-NIL-2", "turbidityNtu": 0.3}},
	} {
		w := doJSON(r, http.MethodPost, "/biz/t86-pipe-disinf"+tc.path, tc.body)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s expected 400, got %d body=%s", tc.name, w.Code, w.Body.String())
		}
	}
	// 显式传 0（dropMpa=0、turbidityNtu=0）应正常返回 200
	if w := doJSON(r, http.MethodPost, "/biz/t86-pipe-disinf/tests", map[string]any{
		"plantId": 1, "sectionId": sec.ID, "testNo": "T-ZERO-OK",
		"testMpa": 0.95, "dropMpa": 0, "soakHours": 24.5, "chlorineMgL": 25,
	}); w.Code != http.StatusOK {
		t.Fatalf("explicit zero dropMpa expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	if w := doJSON(r, http.MethodPost, "/biz/t86-pipe-disinf/samples", map[string]any{
		"plantId": 1, "sectionId": sec.ID, "sampleNo": "S-ZERO-OK",
		"turbidityNtu": 0, "residualClMgL": 0.8, "coliformDetected": false,
	}); w.Code != http.StatusOK {
		t.Fatalf("explicit zero turbidityNtu expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	// 4. P2-B1：连续两次合格化验防第 2 次（较早一条 latestSamples[1]）化验人同人双签，以及人员姓名 64 字符 rune 校验
	secDual := seedSection(t, db, 1, "PD-B-DUAL2", "双检异人路", 600, 400, 0.6)
	if err := CreateTest(db, &PressureDisinf{
		PlantID: 1, SectionID: secDual.ID, TestNo: "T-DUAL2-1",
		TestMpa: 0.95, DropMpa: 0.01, SoakHours: 25, ChlorineMgL: 25,
		TestedAt: ptrT(now.Add(-30 * time.Minute)), Inspector: "检验员甲", InspectorUserID: 910,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	// 第一次合格化验（较早 -> latestSamples[1]）：AnalystEarly (uid=911)
	if err := CreateSample(db, &FlushLabSample{
		PlantID: 1, SectionID: secDual.ID, SampleNo: "S-DUAL2-EARLY",
		TurbidityNtu: 0.4, ResidualClMgL: 0.8, ColiformDetected: false,
		SampledAt: ptrT(now.Add(-20 * time.Minute)), Analyst: "AnalystEarly", AnalystUserID: 911,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	// 第二次合格化验（较新 -> latestSamples[0]）：AnalystLate (uid=912)
	if err := CreateSample(db, &FlushLabSample{
		PlantID: 1, SectionID: secDual.ID, SampleNo: "S-DUAL2-LATE",
		TurbidityNtu: 0.35, ResidualClMgL: 0.75, ColiformDetected: false,
		SampledAt: ptrT(now.Add(-10 * time.Minute)), Analyst: "AnalystLate", AnalystUserID: 912,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	prmDual := TieInPermit{
		PlantID: 1, SectionID: secDual.ID, PermitNo: "PRM-DUAL2-1",
		TieInNote: "双化验异人核准测试", Creator: "ApplicantUser", CreatorUserID: 913,
	}
	if err := CreatePermit(db, &prmDual, []uint{1}); err != nil {
		t.Fatal(err)
	}
	// 审批人与 latestSamples[1]（AnalystEarly）同 UID 或忽略大小写同名均必须被拦截！
	if _, err := ApprovePermit(db, prmDual.ID, []uint{1}, "OtherName", 911, now); err == nil {
		t.Fatal("ApprovePermit must reject approver with same uid as 2nd latest sample analyst (latestSamples[1])")
	}
	if _, err := ApprovePermit(db, prmDual.ID, []uint{1}, "  analystearly ", 999, now); err == nil {
		t.Fatal("ApprovePermit must reject approver with same name as 2nd latest sample analyst (latestSamples[1])")
	}
	// 人员姓名超 64 rune 拦截，满 64 rune 汉字放行
	longName65 := strings.Repeat("审", 65)
	okName64 := strings.Repeat("审", 64)
	if _, err := ApprovePermit(db, prmDual.ID, []uint{1}, longName65, 920, now); err == nil {
		t.Fatal("approver name with 65 runes must fail")
	}
	if _, err := ApprovePermit(db, prmDual.ID, []uint{1}, okName64, 920, now); err != nil {
		t.Fatalf("independent approver with 64-rune Chinese name should succeed, got %v", err)
	}
}

func ptrT(t time.Time) *time.Time { return &t }
