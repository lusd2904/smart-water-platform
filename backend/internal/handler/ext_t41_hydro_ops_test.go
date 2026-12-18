package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func t41TestSetup(t *testing.T, dsn string) (*gorm.DB, *H) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.User{}, &model.Role{}, &BizRolePerm{}, &BizAuditLog{}); err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	h.registerT41HydroOps(nil)
	return db, h
}

func t41NewRouter(h *H, userID uint, role, rootPath string, org model.Org) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   userID,
			Role:     role,
			RootPath: rootPath,
			Org:      org,
			PlantIDs: []uint{1},
		})
		c.Next()
	})
	a := r.Group("/api")
	h.registerT41HydroOps(a)
	return r
}

func t41HydroReq(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestT41HydroOpsClass3DamGateAndRelease(t *testing.T) {
	db, h := t41TestSetup(t, "file:t41_dam_gate?mode=memory&cache=shared")
	grp := model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "G1", Name: "市水利局", Type: "group"}
	db.Create(&grp)
	db.Create(&model.User{Base: model.Base{ID: 1}, Username: "admin", Name: "总调度员", OrgID: 1})
	r := t41NewRouter(h, 1, "group_mgr", "/1/", grp)

	// 1. 创建三类坝水库时，服务端自动强制置 RestrictedOperation=true
	w := t41HydroReq(r, http.MethodPost, "/api/biz/t41-hydro/reservoirs", map[string]any{
		"resCode":     "RES-T41-01",
		"resName":     "测试病险水库",
		"damType":     "均质土坝",
		"scaleLevel":  "小(1)",
		"safetyClass": "三类坝",
		"floodLimitM": 24.5,
		"adminOwner":  "张局长",
		"techOwner":   "李高工",
		"patrolOwner": "王巡查",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("创建三类坝水库失败 status=%d body=%s", w.Code, w.Body.String())
	}
	var createResp struct {
		Data T41HydroReservoir `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createResp); err != nil {
		t.Fatal(err)
	}
	if !createResp.Data.RestrictedOperation {
		t.Fatalf("三类坝创建后应自动强制置 RestrictedOperation=true，实际=%v", createResp.Data.RestrictedOperation)
	}
	resID := createResp.Data.ID

	// 2. 仍为三类坝且未完成降等验收时，试图解除限制运用必须拦截返回 400
	wReject := t41HydroReq(r, http.MethodPut, fmt.Sprintf("/api/biz/t41-hydro/reservoirs/%d", resID), map[string]any{
		"safetyClass":         "三类坝",
		"restrictedOperation": false,
		"downgradeVerified":   false,
	})
	if wReject.Code != http.StatusBadRequest {
		t.Fatalf("三类坝未除险降等强行解除限制运用应返回 400，实际=%d body=%s", wReject.Code, wReject.Body.String())
	}

	// 3. 完成除险加固降等验收并降等为二类坝后，允许解除限制运用
	wOK := t41HydroReq(r, http.MethodPut, fmt.Sprintf("/api/biz/t41-hydro/reservoirs/%d", resID), map[string]any{
		"safetyClass":         "二类坝",
		"restrictedOperation": false,
		"downgradeVerified":   true,
		"restrictNote":        "除险加固竣工验收通过，恢复正常运行",
	})
	if wOK.Code != http.StatusOK {
		t.Fatalf("除险加固验收后解除限制运用应成功，实际=%d body=%s", wOK.Code, wOK.Body.String())
	}
	var updResp struct {
		Data T41HydroReservoir `json:"data"`
	}
	_ = json.Unmarshal(wOK.Body.Bytes(), &updResp)
	if updResp.Data.RestrictedOperation {
		t.Fatalf("验收后应允许解除限制运用")
	}
}

func TestT41HydroOpsDispatchStateMachineAndDeviations(t *testing.T) {
	db, h := t41TestSetup(t, "file:t41_dispatch?mode=memory&cache=shared")
	grp := model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "G1", Name: "市水利局", Type: "group"}
	db.Create(&grp)
	db.Create(&model.User{Base: model.Base{ID: 1}, Username: "jituan", Name: "调度科长", OrgID: 1})
	r := t41NewRouter(h, 1, "group_mgr", "/1/", grp)

	// 创建调度令（初始 draft）
	w := t41HydroReq(r, http.MethodPost, "/api/biz/t41-hydro/dispatches", map[string]any{
		"orderCode":          "ORD-TEST-01",
		"reservoirName":      "横山防洪水库",
		"dispatchType":       "pre_release",
		"targetFlowM3s":      40.0,
		"targetStorageWanM3": 1200.0,
		"targetLevelM":       32.50,
		"remark":             "台风预泄",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("创建调度令失败 status=%d body=%s", w.Code, w.Body.String())
	}
	var createOrdResp struct {
		Data T41HydroDispatchOrder `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &createOrdResp)
	ordID := createOrdResp.Data.ID

	// 跳步拦截：draft 直接转 executing 或 completed 必须返回 400
	for _, badTarget := range []string{"acked", "executing", "completed"} {
		wBad := t41HydroReq(r, http.MethodPut, fmt.Sprintf("/api/biz/t41-hydro/dispatches/%d/transition", ordID), map[string]any{
			"toStatus": badTarget,
		})
		if wBad.Code != http.StatusBadRequest {
			t.Fatalf("draft 跳步转 %s 应返回 400，实际=%d body=%s", badTarget, wBad.Code, wBad.Body.String())
		}
	}

	// 正序流转：draft -> issued -> acked -> executing
	for _, step := range []string{"issued", "acked", "executing"} {
		wStep := t41HydroReq(r, http.MethodPut, fmt.Sprintf("/api/biz/t41-hydro/dispatches/%d/transition", ordID), map[string]any{
			"toStatus": step,
		})
		if wStep.Code != http.StatusOK {
			t.Fatalf("正序推进到 %s 失败 status=%d body=%s", step, wStep.Code, wStep.Body.String())
		}
	}

	// 逆行拦截：executing 不得退回 acked 或 issued
	wRev := t41HydroReq(r, http.MethodPut, fmt.Sprintf("/api/biz/t41-hydro/dispatches/%d/transition", ordID), map[string]any{
		"toStatus": "acked",
	})
	if wRev.Code != http.StatusBadRequest {
		t.Fatalf("调度令逆行应返回 400，实际=%d", wRev.Code)
	}

	// 推进到 completed 并上报实测值，校验“一个流量、一方库容、一厘米水位”精准计算
	// Target: 40.0 m3/s, 1200.0 万m3, 32.50 m
	// Actual: 41.25 m3/s, 1200.35 万m3, 32.54 m
	// Expected Deviations: DevFlow = +1.25, DevStorage = +3500 m3, DevLevel = +4.0 cm
	wDone := t41HydroReq(r, http.MethodPut, fmt.Sprintf("/api/biz/t41-hydro/dispatches/%d/transition", ordID), map[string]any{
		"toStatus":           "completed",
		"actualFlowM3s":      41.25,
		"actualStorageWanM3": 1200.35,
		"actualLevelM":       32.54,
	})
	if wDone.Code != http.StatusOK {
		t.Fatalf("完成调度令并核算偏差失败 status=%d body=%s", wDone.Code, wDone.Body.String())
	}
	var doneResp struct {
		Data T41HydroDispatchOrder `json:"data"`
	}
	_ = json.Unmarshal(wDone.Body.Bytes(), &doneResp)
	ord := doneResp.Data
	if ord.DevFlowM3s == nil || math.Abs(*ord.DevFlowM3s-1.25) > 0.001 {
		t.Fatalf("流量偏差计算错误 got=%v want=1.25", ord.DevFlowM3s)
	}
	if ord.DevStorageM3 == nil || math.Abs(*ord.DevStorageM3-3500.0) > 0.01 {
		t.Fatalf("方级库容偏差计算错误 got=%v want=3500", ord.DevStorageM3)
	}
	if ord.DevLevelCm == nil || math.Abs(*ord.DevLevelCm-4.0) > 0.01 {
		t.Fatalf("厘米水位偏差计算错误 got=%v want=4.0", ord.DevLevelCm)
	}
}

func TestT41HydroOpsMountainAlertFiveElementsAndTimeout(t *testing.T) {
	db, h := t41TestSetup(t, "file:t41_mountain?mode=memory&cache=shared")
	grp := model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "G1", Name: "市水利局", Type: "group"}
	db.Create(&grp)
	db.Create(&model.User{Base: model.Base{ID: 1}, Username: "quyu", Name: "防汛值班", OrgID: 1})
	r := t41NewRouter(h, 1, "group_mgr", "/1/", grp)

	base := map[string]any{
		"townName":            "光福镇",
		"villageName":         "冲山村",
		"rainfallMm":          55.0,
		"whoOrganize":         "张副镇长",
		"whoEvacuate":         "低洼户38人",
		"whenEvacuate":        "20分钟内",
		"whereToGo":           "中心小学安置点",
		"noReturnRule":        "解除令发布前严禁擅返",
		"responseDeadlineMin": 15,
	}
	// 缺省任一“五要素”必须返回 400
	for _, missingKey := range []string{"whoOrganize", "whoEvacuate", "whenEvacuate", "whereToGo", "noReturnRule"} {
		payload := map[string]any{}
		for k, v := range base {
			if k != missingKey {
				payload[k] = v
			}
		}
		wBad := t41HydroReq(r, http.MethodPost, "/api/biz/t41-hydro/mountain-alerts", payload)
		if wBad.Code != http.StatusBadRequest {
			t.Fatalf("山洪叫应缺少 %s 应返回 400，实际=%d body=%s", missingKey, wBad.Code, wBad.Body.String())
		}
	}

	// 完整五要素创建成功
	wOK := t41HydroReq(r, http.MethodPost, "/api/biz/t41-hydro/mountain-alerts", base)
	if wOK.Code != http.StatusOK {
		t.Fatalf("完整五要素创建叫应单失败 status=%d body=%s", wOK.Code, wOK.Body.String())
	}
	var createAlertResp struct {
		Data T41HydroMountainAlert `json:"data"`
	}
	_ = json.Unmarshal(wOK.Body.Bytes(), &createAlertResp)
	alertID := createAlertResp.Data.ID

	// 模拟时间超时：把 issued_at 改为 40 分钟前，列表接口应自动标记 IsTimeout=true
	past := time.Now().Add(-40 * time.Minute)
	db.Model(&T41HydroMountainAlert{}).Where("id = ?", alertID).Update("issued_at", &past)

	wList := t41HydroReq(r, http.MethodGet, "/api/biz/t41-hydro/mountain-alerts", nil)
	if wList.Code != http.StatusOK {
		t.Fatalf("查询叫应单列表失败 status=%d", wList.Code)
	}
	var listResp struct {
		Data struct {
			List []T41HydroMountainAlert `json:"list"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wList.Body.Bytes(), &listResp)
	var found *T41HydroMountainAlert
	for i := range listResp.Data.List {
		if listResp.Data.List[i].ID == alertID {
			found = &listResp.Data.List[i]
			break
		}
	}
	if found == nil || !found.IsTimeout {
		t.Fatalf("超时未应答叫应单应自动标红 IsTimeout=true，实际=%+v", found)
	}
}

func TestT41HydroOpsSiluanIrrigationAndRoleGuard(t *testing.T) {
	db, h := t41TestSetup(t, "file:t41_siluan_irrig?mode=memory&cache=shared")
	grp := model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "G1", Name: "市水利局", Type: "group"}
	db.Create(&grp)
	db.Create(&model.User{Base: model.Base{ID: 1}, Username: "mgr", Name: "科长", OrgID: 1})
	db.Create(&model.User{Base: model.Base{ID: 2}, Username: "op", Name: "班组成员", OrgID: 1})

	rMgr := t41NewRouter(h, 1, "group_mgr", "/1/", grp)
	rOp := t41NewRouter(h, 2, "operator", "/1/", grp)

	// 登记四乱并销号
	wSL := t41HydroReq(rMgr, http.MethodPost, "/api/biz/t41-hydro/siluans", map[string]any{
		"riverLakeName": "胥江",
		"category":      "乱占",
		"locationDesc":  "K5+200 左岸",
		"areaM2":        80,
		"rectifyUnit":   "镇河长办",
		"beforeNote":    "违章建筑占滩",
	})
	if wSL.Code != http.StatusOK {
		t.Fatalf("登记四乱失败 status=%d body=%s", wSL.Code, wSL.Body.String())
	}
	// 运行班组写操作应被 403 拒绝，但 GET 允许读取
	if w := t41HydroReq(rOp, http.MethodPost, "/api/biz/t41-hydro/siluans", map[string]any{"riverLakeName": "test", "category": "乱占", "locationDesc": "x"}); w.Code != http.StatusForbidden {
		t.Fatalf("operator 写四乱应返回 403，实际=%d", w.Code)
	}
	if w := t41HydroReq(rOp, http.MethodGet, "/api/biz/t41-hydro/siluans", nil); w.Code != http.StatusOK {
		t.Fatalf("operator 读四乱应返回 200，实际=%d", w.Code)
	}

	// 新增灌区配水计划并查询
	wIrr := t41HydroReq(rMgr, http.MethodPost, "/api/biz/t41-hydro/irrigations", map[string]any{
		"canalName":      "东干渠",
		"reservoirName":  "穹窿山水库",
		"quotaWanM3":     200,
		"allocatedWanM3": 180,
		"meteredWanM3":   162,
		"periodLabel":    "2026秋灌",
	})
	if wIrr.Code != http.StatusOK {
		t.Fatalf("新增灌区配水计划失败 status=%d body=%s", wIrr.Code, wIrr.Body.String())
	}
	wIrrList := t41HydroReq(rMgr, http.MethodGet, "/api/biz/t41-hydro/irrigations", nil)
	if wIrrList.Code != http.StatusOK {
		t.Fatalf("查询灌区配水计划失败 status=%d", wIrrList.Code)
	}
}

func TestT41HydroOpsPolishDemoDataEmptyGuardAndIdempotency(t *testing.T) {
	// 1. 空库守卫：无基础表或无 Org/User 记录时不写入任何业务表
	emptyDB, err := gorm.Open(sqlite.Open("file:t41_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT41HydroOpsDemoData(emptyDB); err != nil {
		t.Fatalf("空库执行 PolishT41HydroOpsDemoData 应静默返回 nil，实际=%v", err)
	}
	if emptyDB.Migrator().HasTable(&T41HydroReservoir{}) {
		t.Fatalf("空库守卫未生效：不应提前建表或写入数据")
	}

	// 2. 正常库幂等验证
	db, err := gorm.Open(sqlite.Open("file:t41_seed?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Org{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	db.Create(&model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "G-SZ", Name: "苏水集团", Type: "group"})
	db.Create(&model.User{Base: model.Base{ID: 1}, Username: "admin", Name: "管理员", OrgID: 1})

	if err := PolishT41HydroOpsDemoData(db); err != nil {
		t.Fatalf("首次执行 PolishT41HydroOpsDemoData 失败: %v", err)
	}
	var cRes1, cOrd1, cMtn1, cSL1, cIrr1 int64
	db.Model(&T41HydroReservoir{}).Count(&cRes1)
	db.Model(&T41HydroDispatchOrder{}).Count(&cOrd1)
	db.Model(&T41HydroMountainAlert{}).Count(&cMtn1)
	db.Model(&T41HydroSiluan{}).Count(&cSL1)
	db.Model(&T41HydroIrrigation{}).Count(&cIrr1)
	if cRes1 == 0 || cOrd1 == 0 || cMtn1 == 0 || cSL1 == 0 || cIrr1 == 0 {
		t.Fatalf("演示数据未完整生成: res=%d ord=%d mtn=%d sl=%d irr=%d", cRes1, cOrd1, cMtn1, cSL1, cIrr1)
	}

	// 重复执行必须 100% 幂等
	if err := PolishT41HydroOpsDemoData(db); err != nil {
		t.Fatalf("重复执行 PolishT41HydroOpsDemoData 失败: %v", err)
	}
	var cRes2, cOrd2, cMtn2, cSL2, cIrr2 int64
	db.Model(&T41HydroReservoir{}).Count(&cRes2)
	db.Model(&T41HydroDispatchOrder{}).Count(&cOrd2)
	db.Model(&T41HydroMountainAlert{}).Count(&cMtn2)
	db.Model(&T41HydroSiluan{}).Count(&cSL2)
	db.Model(&T41HydroIrrigation{}).Count(&cIrr2)
	if cRes1 != cRes2 || cOrd1 != cOrd2 || cMtn1 != cMtn2 || cSL1 != cSL2 || cIrr1 != cIrr2 {
		t.Fatalf("重复执行出现数据膨胀: before=(%d,%d,%d,%d,%d) after=(%d,%d,%d,%d,%d)",
			cRes1, cOrd1, cMtn1, cSL1, cIrr1, cRes2, cOrd2, cMtn2, cSL2, cIrr2)
	}
}
