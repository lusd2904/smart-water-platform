package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

var t42FieldTestSeq atomic.Int64

func t42FieldTestDB(t *testing.T) (*gorm.DB, *H) {
	t.Helper()
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	name += "_" + strconv.FormatInt(t42FieldTestSeq.Add(1), 10)
	db, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(
		&model.Org{},
		&model.Plant{},
		&model.User{},
		&model.Role{},
		&model.WorkOrder{},
		&model.Alarm{},
		&BizRolePerm{},
		&BizAuditLog{},
	); err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	h.registerT42FieldOps(nil)
	return db, h
}

func t42FieldTestRouter(h *H, userID uint, role, rootPath string, org model.Org, plantIDs []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   userID,
			Role:     role,
			RootPath: rootPath,
			Org:      org,
			PlantIDs: plantIDs,
		})
		c.Next()
	})
	h.registerT42FieldOps(r.Group("/api"))
	return r
}

func t42FieldTestReq(r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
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

func t42FieldTestDecode(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	var body struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应非 JSON：%s", w.Body.String())
	}
	if dst != nil && len(body.Data) > 0 {
		if err := json.Unmarshal(body.Data, dst); err != nil {
			t.Fatalf("解析响应 data 失败：%v raw=%s", err, w.Body.String())
		}
	}
}

func TestT42FieldPatrolToWorkOrderGates(t *testing.T) {
	db, h := t42FieldTestDB(t)
	org := model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "O1", Name: "水务集团", Type: "plant"}
	db.Create(&org)
	db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "城西排水片区", ShortName: "城西片区"})
	db.Create(&model.User{Base: model.Base{ID: 1}, Username: "mgr", Name: "张队长", OrgID: 1})
	r := t42FieldTestRouter(h, 1, "plant_mgr", "/1/", org, []uint{1})

	// 1. 登记无异常的巡检单 -> 派单必须拦 400
	wNoDef := t42FieldTestReq(r, http.MethodPost, "/api/biz/t42-field/patrols", map[string]any{
		"plantId":      1,
		"teamName":     "清疏一班",
		"patrolType":   "高压冲洗",
		"vehiclePlate": "苏E·10001",
		"zoneName":     "人民路干管",
		"trackJson":    `[{"lng":120.6,"lat":31.3}]`,
		"distanceKm":   3.5,
		"desiltM3":     6.2,
		"defectFound":  0,
		"status":       "completed",
	})
	if wNoDef.Code != http.StatusOK {
		t.Fatalf("创建无异常巡检单失败 status=%d body=%s", wNoDef.Code, wNoDef.Body.String())
	}
	var pNoDef T42FieldPatrol
	t42FieldTestDecode(t, wNoDef, &pNoDef)

	wBadWO := t42FieldTestReq(r, http.MethodPost, fmt.Sprintf("/api/biz/t42-field/patrols/%d/to-wo", pNoDef.ID), map[string]any{})
	if wBadWO.Code != http.StatusBadRequest {
		t.Fatalf("无异常巡检派单应返回 400，实际=%d body=%s", wBadWO.Code, wBadWO.Body.String())
	}

	// 2. 登记有异常的巡检单 -> 首次派单成功生成维修工单
	wDef := t42FieldTestReq(r, http.MethodPost, "/api/biz/t42-field/patrols", map[string]any{
		"plantId":      1,
		"teamName":     "应急排查班",
		"patrolType":   "淤泥清疏",
		"vehiclePlate": "苏E·20002",
		"zoneName":     "干将路雨水支管",
		"trackJson":    `[{"lng":120.61,"lat":31.31},{"lng":120.62,"lat":31.32}]`,
		"distanceKm":   5.1,
		"desiltM3":     14.8,
		"defectFound":  2,
		"summary":      "发现2处检查井井壁破损",
		"status":       "completed",
	})
	if wDef.Code != http.StatusOK {
		t.Fatalf("创建有异常巡检单失败 status=%d body=%s", wDef.Code, wDef.Body.String())
	}
	var pDef T42FieldPatrol
	t42FieldTestDecode(t, wDef, &pDef)

	wOK := t42FieldTestReq(r, http.MethodPost, fmt.Sprintf("/api/biz/t42-field/patrols/%d/to-wo", pDef.ID), map[string]any{})
	if wOK.Code != http.StatusOK {
		t.Fatalf("有异常巡检派单应成功，实际=%d body=%s", wOK.Code, wOK.Body.String())
	}
	var woResp struct {
		Patrol    T42FieldPatrol  `json:"patrol"`
		WorkOrder model.WorkOrder `json:"workOrder"`
	}
	t42FieldTestDecode(t, wOK, &woResp)
	if woResp.WorkOrder.ID == 0 || woResp.WorkOrder.Type != "维修" {
		t.Fatalf("应生成维修工单，实际=%+v", woResp.WorkOrder)
	}
	if woResp.Patrol.Status != "dispatched" || woResp.Patrol.WorkOrderID != woResp.WorkOrder.ID || woResp.Patrol.WorkOrderCode != woResp.WorkOrder.Code {
		t.Fatalf("巡检单回写关联工单异常：%v", woResp.Patrol)
	}

	// 3. 同一巡检单重复派单 -> 必须拦截返回 400
	wDup := t42FieldTestReq(r, http.MethodPost, fmt.Sprintf("/api/biz/t42-field/patrols/%d/to-wo", pDef.ID), map[string]any{})
	if wDup.Code != http.StatusBadRequest {
		t.Fatalf("重复派单应返回 400，实际=%d body=%s", wDup.Code, wDup.Body.String())
	}
}

func TestT42FieldFloodEquipBorrowAndReturnAtomicity(t *testing.T) {
	db, h := t42FieldTestDB(t)
	org := model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "O1", Name: "防汛物资库", Type: "plant"}
	db.Create(&org)
	db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "防汛总库", ShortName: "总库"})
	db.Create(&model.User{Base: model.Base{ID: 1}, Username: "op", Name: "库管员", OrgID: 1})
	r := t42FieldTestRouter(h, 1, "operator", "/1/", org, []uint{1})

	// 1. 创建移动泵车台账（总数 3）
	wAsset := t42FieldTestReq(r, http.MethodPost, "/api/biz/t42-field/assets", map[string]any{
		"plantId":       1,
		"equipName":     "大流量防汛移动泵车",
		"category":      "移动泵车",
		"specModel":     "3000m³/h",
		"totalQty":      3,
		"unit":          "台",
		"depotLocation": "1号应急车库",
	})
	if wAsset.Code != http.StatusOK {
		t.Fatalf("创建防汛装备失败 status=%d body=%s", wAsset.Code, wAsset.Body.String())
	}
	var asset T42FloodEquipAsset
	t42FieldTestDecode(t, wAsset, &asset)

	// 2. 超库存领用 4 台 -> 拦截返回 400，且库存保持 3
	wOver := t42FieldTestReq(r, http.MethodPost, "/api/biz/t42-field/loans", map[string]any{
		"assetId":    asset.ID,
		"qty":        4,
		"eventName":  "暴雨应急排涝",
		"borrower":   "李队长",
		"targetSpot": "桐泾立交",
	})
	if wOver.Code != http.StatusBadRequest {
		t.Fatalf("超库存领用应返回 400，实际=%d body=%s", wOver.Code, wOver.Body.String())
	}
	var checkAsset T42FloodEquipAsset
	db.First(&checkAsset, asset.ID)
	if checkAsset.AvailQty != 3 {
		t.Fatalf("超库存被拦后库存不得变化，got=%d want=3", checkAsset.AvailQty)
	}

	// 3. 正常领用 2 台 -> AvailQty=1, Status=partial_out
	wBorrow := t42FieldTestReq(r, http.MethodPost, "/api/biz/t42-field/loans", map[string]any{
		"assetId":    asset.ID,
		"qty":        2,
		"eventName":  "暴雨应急排涝",
		"borrower":   "李队长",
		"targetSpot": "桐泾立交",
	})
	if wBorrow.Code != http.StatusOK {
		t.Fatalf("正常领用失败 status=%d body=%s", wBorrow.Code, wBorrow.Body.String())
	}
	var borrowResp struct {
		Loan  T42FloodEquipLoan  `json:"loan"`
		Asset T42FloodEquipAsset `json:"asset"`
	}
	t42FieldTestDecode(t, wBorrow, &borrowResp)
	if borrowResp.Asset.AvailQty != 1 || borrowResp.Asset.Status != "partial_out" {
		t.Fatalf("领用后资产库存或状态错误：%v", borrowResp.Asset)
	}
	loanID := borrowResp.Loan.ID

	// 4. 再领用剩余 1 台 -> AvailQty=0, Status=all_out；再领 1 台拦 400
	wBorrowAll := t42FieldTestReq(r, http.MethodPost, "/api/biz/t42-field/loans", map[string]any{
		"assetId":    asset.ID,
		"qty":        1,
		"eventName":  "暴雨应急排涝",
		"borrower":   "王班长",
		"targetSpot": "东环隧道",
	})
	if wBorrowAll.Code != http.StatusOK {
		t.Fatalf("领用最后1台失败 status=%d", wBorrowAll.Code)
	}
	var borrowAllResp struct {
		Asset T42FloodEquipAsset `json:"asset"`
	}
	t42FieldTestDecode(t, wBorrowAll, &borrowAllResp)
	if borrowAllResp.Asset.AvailQty != 0 || borrowAllResp.Asset.Status != "all_out" {
		t.Fatalf("全部借出后应为 all_out，实际=%v", borrowAllResp.Asset)
	}

	wEmpty := t42FieldTestReq(r, http.MethodPost, "/api/biz/t42-field/loans", map[string]any{
		"assetId":    asset.ID,
		"qty":        1,
		"eventName":  "暴雨应急排涝",
		"borrower":   "赵工",
		"targetSpot": "南环立交",
	})
	if wEmpty.Code != http.StatusBadRequest {
		t.Fatalf("库存为 0 时领用应返回 400，实际=%d", wEmpty.Code)
	}

	// 5. 超量归还（借2还3）-> 拦 400
	wOverRet := t42FieldTestReq(r, http.MethodPost, fmt.Sprintf("/api/biz/t42-field/loans/%d/return", loanID), map[string]any{
		"returnQty": 3,
	})
	if wOverRet.Code != http.StatusBadRequest {
		t.Fatalf("超量归还应返回 400，实际=%d body=%s", wOverRet.Code, wOverRet.Body.String())
	}

	// 6. 部分归还 1 台 -> loan partial_returned, asset AvailQty=1
	wRet1 := t42FieldTestReq(r, http.MethodPost, fmt.Sprintf("/api/biz/t42-field/loans/%d/return", loanID), map[string]any{
		"returnQty":  1,
		"returnNote": "北口退水先还1台",
	})
	if wRet1.Code != http.StatusOK {
		t.Fatalf("部分归还失败 status=%d body=%s", wRet1.Code, wRet1.Body.String())
	}
	var ret1Resp struct {
		Loan  T42FloodEquipLoan  `json:"loan"`
		Asset T42FloodEquipAsset `json:"asset"`
	}
	t42FieldTestDecode(t, wRet1, &ret1Resp)
	if ret1Resp.Loan.Status != "partial_returned" || ret1Resp.Loan.ReturnedQty != 1 || ret1Resp.Asset.AvailQty != 1 {
		t.Fatalf("部分归还状态或回补库存错误：loan=%+v asset=%+v", ret1Resp.Loan, ret1Resp.Asset)
	}

	// 7. 再次超剩余待还数量归还（剩1还2）-> 拦 400
	wOverRem := t42FieldTestReq(r, http.MethodPost, fmt.Sprintf("/api/biz/t42-field/loans/%d/return", loanID), map[string]any{
		"returnQty": 2,
	})
	if wOverRem.Code != http.StatusBadRequest {
		t.Fatalf("超出待还数归还应返回 400，实际=%d", wOverRem.Code)
	}

	// 8. 归还剩余 1 台 -> loan returned, asset AvailQty=2
	wRet2 := t42FieldTestReq(r, http.MethodPost, fmt.Sprintf("/api/biz/t42-field/loans/%d/return", loanID), map[string]any{
		"returnQty":  1,
		"returnNote": "全部归还",
	})
	if wRet2.Code != http.StatusOK {
		t.Fatalf("全额结清归还失败 status=%d body=%s", wRet2.Code, wRet2.Body.String())
	}
	var ret2Resp struct {
		Loan  T42FloodEquipLoan  `json:"loan"`
		Asset T42FloodEquipAsset `json:"asset"`
	}
	t42FieldTestDecode(t, wRet2, &ret2Resp)
	if ret2Resp.Loan.Status != "returned" || ret2Resp.Loan.ReturnedQty != 2 || ret2Resp.Loan.ReturnedAt == nil || ret2Resp.Asset.AvailQty != 2 {
		t.Fatalf("全额归还结果异常：loan=%+v asset=%+v", ret2Resp.Loan, ret2Resp.Asset)
	}

	// 9. 已结清流水重复归还 -> 拦 400
	wDupRet := t42FieldTestReq(r, http.MethodPost, fmt.Sprintf("/api/biz/t42-field/loans/%d/return", loanID), map[string]any{
		"returnQty": 1,
	})
	if wDupRet.Code != http.StatusBadRequest {
		t.Fatalf("已结清重复归还应返回 400，实际=%d", wDupRet.Code)
	}
}

func TestT42FieldFloodReviewGenerateRealAggregation(t *testing.T) {
	db, h := t42FieldTestDB(t)
	org := model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "G1", Name: "水务集团", Type: "group"}
	db.Create(&org)
	db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一排水分厂", ShortName: "一分厂"})
	db.Create(&model.User{Base: model.Base{ID: 1}, Username: "mgr", Name: "总调度", OrgID: 1})
	r := t42FieldTestRouter(h, 1, "group_mgr", "/1/", org, []uint{1})

	winStart := time.Date(2026, 7, 15, 0, 0, 0, 0, bizLoc)
	winEnd := time.Date(2026, 7, 16, 23, 59, 59, 0, bizLoc)
	inTime := time.Date(2026, 7, 15, 14, 0, 0, 0, bizLoc)
	outTime := time.Date(2026, 7, 10, 10, 0, 0, 0, bizLoc)

	// 插入窗内 2 条 + 窗外 1 条防汛借用流水
	db.Create(&T42FloodEquipLoan{LoanCode: "LN-IN-1", PlantID: 1, AssetID: 1, AssetName: "泵车A", EventName: "台风", BorrowedQty: 2, Status: "borrowed", BorrowedAt: &inTime})
	db.Create(&T42FloodEquipLoan{LoanCode: "LN-IN-2", PlantID: 1, AssetID: 2, AssetName: "泵车B", EventName: "台风", BorrowedQty: 1, ReturnedQty: 1, Status: "returned", BorrowedAt: &inTime})
	db.Create(&T42FloodEquipLoan{LoanCode: "LN-OUT-1", PlantID: 1, AssetID: 1, AssetName: "泵车A", EventName: "旧场次", BorrowedQty: 1, Status: "returned", BorrowedAt: &outTime})

	// 插入窗内 2 条抢险/维修工单（1 done + 1 pending）、1 条非抢险巡检工单、1 条窗外工单
	db.Create(&model.WorkOrder{Base: model.Base{CreatedAt: inTime}, Code: "WO-IN-1", PlantID: 1, Type: "维修", Title: "泵站抢修1", Status: "done"})
	db.Create(&model.WorkOrder{Base: model.Base{CreatedAt: inTime}, Code: "WO-IN-2", PlantID: 1, Type: "抢险", Title: "立交抢险2", Status: "pending"})
	db.Create(&model.WorkOrder{Base: model.Base{CreatedAt: inTime}, Code: "WO-IN-3", PlantID: 1, Type: "巡检", Title: "例行巡检", Status: "done"})
	db.Create(&model.WorkOrder{Base: model.Base{CreatedAt: outTime}, Code: "WO-OUT-1", PlantID: 1, Type: "维修", Title: "窗外维修", Status: "done"})

	// 插入窗内 3 条告警 + 窗外 1 条告警
	db.Create(&model.Alarm{Base: model.Base{CreatedAt: inTime}, PlantID: 1, Level: 1, Category: "安全", Source: "rule", Title: "液位超高1", Status: "closed"})
	db.Create(&model.Alarm{Base: model.Base{CreatedAt: inTime}, PlantID: 1, Level: 1, Category: "设备", Source: "rule", Title: "泵机过载2", Status: "open"})
	db.Create(&model.Alarm{Base: model.Base{CreatedAt: inTime}, PlantID: 1, Level: 2, Category: "安全", Source: "rule", Title: "雨量超警3", Status: "ack"})
	db.Create(&model.Alarm{Base: model.Base{CreatedAt: outTime}, PlantID: 1, Level: 3, Category: "设备", Source: "rule", Title: "窗外告警", Status: "closed"})

	// 1. 尚无 t41_hydro_* 表时，HasTable 防护必须确保生成不报错且统计为 0
	wNoHydro := t42FieldTestReq(r, http.MethodPost, "/api/biz/t42-field/reviews/generate", map[string]any{
		"plantId":     1,
		"eventName":   "7·15台风暴雨（无水利表阶段）",
		"windowStart": winStart.Format(time.RFC3339),
		"windowEnd":   winEnd.Format(time.RFC3339),
		"maxRainMm":   142.5,
	})
	if wNoHydro.Code != http.StatusOK {
		t.Fatalf("无 t41_hydro 表时生成复盘失败 status=%d body=%s", wNoHydro.Code, wNoHydro.Body.String())
	}
	var rev1 T42FloodReview
	t42FieldTestDecode(t, wNoHydro, &rev1)
	if rev1.HydroOrderCnt != 0 || rev1.MountainAlertCnt != 0 {
		t.Fatalf("无水利表时计数应为 0，实际 hydro=%d mtn=%d", rev1.HydroOrderCnt, rev1.MountainAlertCnt)
	}
	if rev1.PumpDispatchCnt != 2 || rev1.WorkOrderTotal != 2 || math.Abs(rev1.ClosedOrderRate-50.0) > 0.01 || rev1.AlarmTotal != 3 {
		t.Fatalf("多表聚合数据不准确：%+v", rev1)
	}

	// 2. 迁移 t41_hydro_dispatch_orders & t41_hydro_mountain_alerts 并插入窗内/窗外数据后再次生成
	if err := db.AutoMigrate(&T41HydroDispatchOrder{}, &T41HydroMountainAlert{}); err != nil {
		t.Fatal(err)
	}
	db.Create(&T41HydroDispatchOrder{OrgPath: "/1/", OrderCode: "HYD-IN-1", ReservoirName: "A库", DispatchType: "flood_control", IssuedAt: &inTime, Status: "completed"})
	db.Create(&T41HydroDispatchOrder{OrgPath: "/1/", OrderCode: "HYD-IN-2", ReservoirName: "B库", DispatchType: "pre_release", IssuedAt: &inTime, Status: "executing"})
	db.Create(&T41HydroDispatchOrder{OrgPath: "/1/", OrderCode: "HYD-OUT-1", ReservoirName: "C库", DispatchType: "eco_flow", IssuedAt: &outTime, Status: "completed"})

	db.Create(&T41HydroMountainAlert{OrgPath: "/1/", AlertCode: "MTN-IN-1", TownName: "光福镇", VillageName: "冲山村", RainfallMm: 80, IssuedAt: &inTime, IsTimeout: true, Status: "issued"})
	db.Create(&T41HydroMountainAlert{OrgPath: "/1/", AlertCode: "MTN-OUT-1", TownName: "东山镇", VillageName: "东村", RainfallMm: 30, IssuedAt: &outTime, Status: "closed"})

	wFull := t42FieldTestReq(r, http.MethodPost, "/api/biz/t42-field/reviews/generate", map[string]any{
		"plantId":     1,
		"eventName":   "7·15台风暴雨综合复盘",
		"windowStart": winStart.Format(time.RFC3339),
		"windowEnd":   winEnd.Format(time.RFC3339),
		"maxRainMm":   168.0,
	})
	if wFull.Code != http.StatusOK {
		t.Fatalf("全源聚合生成复盘失败 status=%d body=%s", wFull.Code, wFull.Body.String())
	}
	var rev2 T42FloodReview
	t42FieldTestDecode(t, wFull, &rev2)
	if rev2.PumpDispatchCnt != 2 || rev2.HydroOrderCnt != 2 || rev2.MountainAlertCnt != 1 || rev2.AlarmTotal != 3 || rev2.WorkOrderTotal != 2 || math.Abs(rev2.ClosedOrderRate-50.0) > 0.01 {
		t.Fatalf("全源聚合统计异常：%+v", rev2)
	}
	if !strings.Contains(rev2.LessonsSummary, "168.0 mm") || !strings.Contains(rev2.LessonsSummary, "防洪调度令 2 份") {
		t.Fatalf("复盘结论未正确拼接真实统计值：%s", rev2.LessonsSummary)
	}

	// 3. 归档复盘报告，归档后不可再次修改
	wArch := t42FieldTestReq(r, http.MethodPut, fmt.Sprintf("/api/biz/t42-field/reviews/%d", rev2.ID), map[string]any{
		"status": "archived",
	})
	if wArch.Code != http.StatusOK {
		t.Fatalf("归档复盘报告失败 status=%d body=%s", wArch.Code, wArch.Body.String())
	}
	wReEdit := t42FieldTestReq(r, http.MethodPut, fmt.Sprintf("/api/biz/t42-field/reviews/%d", rev2.ID), map[string]any{
		"status": "draft",
	})
	if wReEdit.Code != http.StatusBadRequest {
		t.Fatalf("已归档报告应禁止再编辑，实际=%d", wReEdit.Code)
	}
}

func TestT42FieldPolishDemoDataGuardAndIdempotency(t *testing.T) {
	// 1. 空库（无 plants 表）：绝不建表且静默返回 nil
	emptyDB, err := gorm.Open(sqlite.Open("file:t42_field_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT42FieldDemoData(emptyDB); err != nil {
		t.Fatalf("空库执行 PolishT42FieldDemoData 应返回 nil，实际=%v", err)
	}
	for _, tbl := range []any{&T42FieldPatrol{}, &T42FloodEquipAsset{}, &T42FloodEquipLoan{}, &T42FloodReview{}} {
		if emptyDB.Migrator().HasTable(tbl) {
			t.Fatalf("空库守卫失效：无 plants 表时不应建表 %T", tbl)
		}
	}

	// 2. 有 plants 表但 0 行记录：绝不建表且静默返回 nil
	zeroDB, err := gorm.Open(sqlite.Open("file:t42_field_zero?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := zeroDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT42FieldDemoData(zeroDB); err != nil {
		t.Fatalf("0行 plants 时执行 PolishT42FieldDemoData 应返回 nil，实际=%v", err)
	}
	for _, tbl := range []any{&T42FieldPatrol{}, &T42FloodEquipAsset{}, &T42FloodEquipLoan{}, &T42FloodReview{}} {
		if zeroDB.Migrator().HasTable(tbl) {
			t.Fatalf("空库守卫失效：plants 为空时不应建表 %T", tbl)
		}
	}

	// 3. 有真实 Plant 记录时写入演示数据且多次调用 100% 幂等
	seedDB, err := gorm.Open(sqlite.Open("file:t42_field_seed?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := seedDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	seedDB.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "姑苏城西厂", ShortName: "城西厂"})
	seedDB.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "高新南厂", ShortName: "高新厂"})

	if err := PolishT42FieldDemoData(seedDB); err != nil {
		t.Fatalf("首次写入演示数据失败：%v", err)
	}
	var p1, a1, l1, r1 int64
	seedDB.Model(&T42FieldPatrol{}).Count(&p1)
	seedDB.Model(&T42FloodEquipAsset{}).Count(&a1)
	seedDB.Model(&T42FloodEquipLoan{}).Count(&l1)
	seedDB.Model(&T42FloodReview{}).Count(&r1)
	if p1 == 0 || a1 == 0 || l1 == 0 || r1 == 0 {
		t.Fatalf("演示数据写入不完整：patrol=%d asset=%d loan=%d review=%d", p1, a1, l1, r1)
	}

	// 重复执行两次验证严格幂等
	for i := 0; i < 2; i++ {
		if err := PolishT42FieldDemoData(seedDB); err != nil {
			t.Fatalf("第 %d 次重复写入演示数据失败：%v", i+2, err)
		}
	}
	var p2, a2, l2, r2 int64
	seedDB.Model(&T42FieldPatrol{}).Count(&p2)
	seedDB.Model(&T42FloodEquipAsset{}).Count(&a2)
	seedDB.Model(&T42FloodEquipLoan{}).Count(&l2)
	seedDB.Model(&T42FloodReview{}).Count(&r2)
	if p1 != p2 || a1 != a2 || l1 != l2 || r1 != r2 {
		t.Fatalf("PolishT42FieldDemoData 非幂等：before=(%d,%d,%d,%d) after=(%d,%d,%d,%d)",
			p1, a1, l1, r1, p2, a2, l2, r2)
	}
}
