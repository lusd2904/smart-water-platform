package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type t42EamTestResp struct {
	HTTP int
	Code int
	Msg  string
	Data json.RawMessage
	Raw  string
}

func t42EamOpenDB(t *testing.T) *gorm.DB {
	t.Helper()
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	db, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	return db
}

func t42EamBoot(t *testing.T) (*gorm.DB, *H, *gin.Engine) {
	t.Helper()
	db := t42EamOpenDB(t)
	if err := db.AutoMigrate(
		&model.Org{}, &model.Plant{}, &model.User{}, &model.Role{},
		&BizRolePerm{}, &BizAuditLog{}, &BizMaterial{}, &BizMaterialTxn{},
		&T41EamSpecialEquip{},
	); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "G42", Name: "水务集团", Type: "group"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "金湖污水处理厂", ShortName: "金湖厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 11}, Username: "t42mgr", Name: "设备主管张伟", OrgID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	h := &H{DB: db}
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   11,
			Role:     "admin",
			RootPath: "/1/",
			PlantIDs: []uint{1},
			Org:      model.Org{Path: "/1/", Name: "水务集团"},
		})
		c.Next()
	})
	h.registerT42EamOps(api)
	return db, h, r
}

func t42EamCall(t *testing.T, r http.Handler, method, path string, body any) t42EamTestResp {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var parsed struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("%s %s 响应不是 JSON: %v body=%s", method, path, err, w.Body.String())
	}
	return t42EamTestResp{
		HTTP: w.Code,
		Code: parsed.Code,
		Msg:  parsed.Msg,
		Data: parsed.Data,
		Raw:  w.Body.String(),
	}
}

func t42EamDecode[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("JSON 解析失败: %v raw=%s", err, string(raw))
	}
	return out
}

func TestT42EamSpecialEquipLockPrecheckAndStart(t *testing.T) {
	// 1. 缺表安全检查
	bareDB := t42EamOpenDB(t)
	bareH := &H{DB: bareDB}
	if msg, eq := bareH.t42EamSpecialEquipLockMsg(1, "臭氧车间", time.Now()); msg != "" || eq != nil {
		t.Fatalf("缺少 t41_eam_special_equips 表时应安全返回空，实际 msg=%q eq=%v", msg, eq)
	}

	// 2. 完整路由与锁票联动验证
	db, h, r := t42EamBoot(t)
	now := time.Now()
	expEq := T41EamSpecialEquip{
		PlantID:       1,
		EquipCode:     "SPEC-42-O3",
		EquipName:     "臭氧接触氧化压力储罐 #1",
		SpecCategory:  "压力容器",
		CertNo:        "TS213205-2023-099",
		LastInspectAt: now.AddDate(-1, 0, -15),
		NextInspectAt: now.AddDate(0, 0, -15),
		InspectOrg:    "市特检院",
		Status:        "expired",
	}
	if err := db.Create(&expEq).Error; err != nil {
		t.Fatal(err)
	}

	// 非关联区域安全放行
	if msg, _ := h.t42EamSpecialEquipLockMsg(1, "化验室", now); msg != "" {
		t.Fatalf("无关作业区域不应误锁，实际 msg=%q", msg)
	}
	okPre := t42EamCall(t, r, http.MethodPost, "/api/biz/t42-eam/permits/precheck", map[string]any{
		"plantId": 1, "workArea": "化验室", "permitCode": "PT-SAFE-01",
	})
	if okPre.HTTP != http.StatusOK {
		t.Fatalf("无关区域 precheck 应返回 200，实际 %d %s", okPre.HTTP, okPre.Raw)
	}

	// 命中关键词或空区域触发锁票（400 + 记锁票审计日志）
	msg, hit := h.t42EamSpecialEquipLockMsg(1, "臭氧车间", now)
	if msg == "" || hit == nil || hit.EquipCode != "SPEC-42-O3" {
		t.Fatalf("命中过期特种设备应返回锁票消息及设备指针，实际 msg=%q hit=%v", msg, hit)
	}
	blkPre := t42EamCall(t, r, http.MethodPost, "/api/biz/t42-eam/permits/precheck", map[string]any{
		"plantId": 1, "workArea": "臭氧车间", "permitCode": "PT-LOCK-01",
	})
	if blkPre.HTTP != http.StatusBadRequest || !strings.Contains(blkPre.Msg, "SPEC-42-O3") {
		t.Fatalf("超期特种设备 precheck 应返回 400 并含设备编码，实际 %d %s", blkPre.HTTP, blkPre.Raw)
	}

	var locks []T42EamSpecialLock
	if err := db.Order("id asc").Find(&locks).Error; err != nil {
		t.Fatal(err)
	}
	if len(locks) != 1 || locks[0].PermitCode != "PT-LOCK-01" || locks[0].Status != "locked" {
		t.Fatalf("precheck 拦截应记录 1 条 locked 审计日志，实际=%+v", locks)
	}

	// 大中小修开工推进到 executing 时触发特检超期硬门禁 400 并记锁票日志
	created := t42EamCall(t, r, http.MethodPost, "/api/biz/t42-eam/overhauls", map[string]any{
		"plantId": 1, "repairLevel": "小修", "title": "臭氧压力储罐安全阀校验与小修",
		"equipName": "臭氧接触氧化压力储罐 #1", "vendorName": "恒泰维保", "budgetYuan": 28000,
	})
	if created.HTTP != http.StatusOK {
		t.Fatalf("创建小修单失败 %d %s", created.HTTP, created.Raw)
	}
	oh := t42EamDecode[T42EamOverhaul](t, created.Data)
	ohBase := "/api/biz/t42-eam/overhauls/" + strconv.FormatUint(uint64(oh.ID), 10)
	if res := t42EamCall(t, r, http.MethodPost, ohBase+"/budget", map[string]any{"budgetYuan": 28000}); res.HTTP != http.StatusOK {
		t.Fatalf("提交预算失败 %d %s", res.HTTP, res.Raw)
	}
	if res := t42EamCall(t, r, http.MethodPost, ohBase+"/approve", map[string]any{}); res.HTTP != http.StatusOK {
		t.Fatalf("审批预算失败 %d %s", res.HTTP, res.Raw)
	}
	startBlk := t42EamCall(t, r, http.MethodPost, ohBase+"/start", map[string]any{})
	if startBlk.HTTP != http.StatusBadRequest || !strings.Contains(startBlk.Msg, "SPEC-42-O3") {
		t.Fatalf("关联超期特种设备未定检开工应返 400，实际 %d %s", startBlk.HTTP, startBlk.Raw)
	}

	db.Order("id asc").Find(&locks)
	if len(locks) != 2 || locks[1].PermitCode != oh.OrderCode {
		t.Fatalf("开工拦截应记录关联工单号的锁票日志，实际=%+v", locks)
	}

	// 设备仍超期时禁止解锁
	lockBase := "/api/biz/t42-eam/locks/" + strconv.FormatUint(uint64(locks[1].ID), 10)
	if res := t42EamCall(t, r, http.MethodPost, lockBase+"/unlock", map[string]any{}); res.HTTP != http.StatusBadRequest {
		t.Fatalf("特检未复验前不应允许解锁，实际 %d %s", res.HTTP, res.Raw)
	}

	// 完成特种设备定检更新后，可正常开工与解锁
	if err := db.Model(&T41EamSpecialEquip{}).Where("id = ?", expEq.ID).Updates(map[string]any{
		"status":          "valid",
		"last_inspect_at": now,
		"next_inspect_at": now.AddDate(1, 0, 0),
	}).Error; err != nil {
		t.Fatal(err)
	}
	startOK := t42EamCall(t, r, http.MethodPost, ohBase+"/start", map[string]any{})
	if startOK.HTTP != http.StatusOK || t42EamDecode[T42EamOverhaul](t, startOK.Data).Status != "executing" {
		t.Fatalf("定检合格后应允许开工，实际 %d %s", startOK.HTTP, startOK.Raw)
	}
	unlockOK := t42EamCall(t, r, http.MethodPost, lockBase+"/unlock", map[string]any{})
	if unlockOK.HTTP != http.StatusOK || t42EamDecode[T42EamSpecialLock](t, unlockOK.Data).Status != "unlocked" {
		t.Fatalf("定检复验后应允许解锁，实际 %d %s", unlockOK.HTTP, unlockOK.Raw)
	}
}

func TestT42EamOverhaulStateMachineAndOverBudgetGate(t *testing.T) {
	_, _, r := t42EamBoot(t)

	// 禁止创建非草稿状态
	badCreate := t42EamCall(t, r, http.MethodPost, "/api/biz/t42-eam/overhauls", map[string]any{
		"plantId": 1, "repairLevel": "大修", "title": "跳步创建", "budgetYuan": 100000, "status": "approved",
	})
	if badCreate.HTTP != http.StatusBadRequest {
		t.Fatalf("新建非草稿状态应返回 400，实际 %d %s", badCreate.HTTP, badCreate.Raw)
	}

	res := t42EamCall(t, r, http.MethodPost, "/api/biz/t42-eam/overhauls", map[string]any{
		"plantId": 1, "repairLevel": "大修", "title": "离心鼓风机转子大修",
		"equipName": "磁悬浮鼓风机 #1", "vendorName": "华东机电", "budgetYuan": 100000,
	})
	if res.HTTP != http.StatusOK {
		t.Fatalf("创建大修单失败 %d %s", res.HTTP, res.Raw)
	}
	oh := t42EamDecode[T42EamOverhaul](t, res.Data)
	base := "/api/biz/t42-eam/overhauls/" + strconv.FormatUint(uint64(oh.ID), 10)

	// 跳步拦截：draft -> approve / start / settle，或 PUT 直接改状态
	for _, path := range []string{"/approve", "/start", "/accept", "/settle"} {
		if skip := t42EamCall(t, r, http.MethodPost, base+path, map[string]any{}); skip.HTTP != http.StatusBadRequest {
			t.Fatalf("草稿状态调用 %s 应被跳步拦截 400，实际 %d %s", path, skip.HTTP, skip.Raw)
		}
	}
	if putSkip := t42EamCall(t, r, http.MethodPut, base, map[string]any{"status": "executing"}); putSkip.HTTP != http.StatusBadRequest {
		t.Fatalf("PUT 跳步应返回 400，实际 %d %s", putSkip.HTTP, putSkip.Raw)
	}

	// 正常顺序流转到 accepted
	for _, step := range []struct {
		suffix string
		body   map[string]any
		want   string
	}{
		{"/budget", map[string]any{"budgetYuan": 100000}, "budgeted"},
		{"/approve", map[string]any{"approver": "总工李明"}, "approved"},
		{"/start", map[string]any{}, "executing"},
		{"/accept", map[string]any{"finalAccountYuan": 115000}, "accepted"},
	} {
		got := t42EamCall(t, r, http.MethodPost, base+step.suffix, step.body)
		if got.HTTP != http.StatusOK || t42EamDecode[T42EamOverhaul](t, got.Data).Status != step.want {
			t.Fatalf("步骤 %s 期望状态 %s，实际 %d %s", step.suffix, step.want, got.HTTP, got.Raw)
		}
	}

	// 超预算 >10%（115000 > 100000*1.10）且未超概审批，决算应拦 400
	overBlk := t42EamCall(t, r, http.MethodPost, base+"/settle", map[string]any{"finalAccountYuan": 115000})
	if overBlk.HTTP != http.StatusBadRequest || !strings.Contains(overBlk.Msg, "10%") {
		t.Fatalf("超预算 >10%% 无审批决算应返回 400，实际 %d %s", overBlk.HTTP, overBlk.Raw)
	}

	// 完成超概审批放行后，决算成功
	if appOver := t42EamCall(t, r, http.MethodPost, base+"/overbudget-approve", map[string]any{"overApproveRef": "集团概算批复〔2026〕18号"}); appOver.HTTP != http.StatusOK {
		t.Fatalf("超概审批放行失败 %d %s", appOver.HTTP, appOver.Raw)
	}
	settled := t42EamCall(t, r, http.MethodPost, base+"/settle", map[string]any{"finalAccountYuan": 115000})
	if settled.HTTP != http.StatusOK {
		t.Fatalf("超概放行后决算应成功，实际 %d %s", settled.HTTP, settled.Raw)
	}
	finalOH := t42EamDecode[T42EamOverhaul](t, settled.Data)
	if finalOH.Status != "settled" || !finalOH.OverBudgetApproved || finalOH.SettledAt == nil {
		t.Fatalf("决算字段状态不正确: %+v", finalOH)
	}
	if finalOH.VariancePct == nil || *finalOH.VariancePct != 15 {
		t.Fatalf("偏差率应为 15%%，实际=%v", finalOH.VariancePct)
	}
}

func TestT42EamSpareAbcApplyTransactionAndGuards(t *testing.T) {
	db, _, r := t42EamBoot(t)
	mat := BizMaterial{
		PlantID: 1, Code: "BJ-42-001", Name: "机械密封总成", Spec: "DN150", Unit: "套",
		Category: "备品备件", Stock: 50, SafeStock: 10, Price: 1200,
	}
	if err := db.Create(&mat).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 负实盘拦截 400
	negCreate := t42EamCall(t, r, http.MethodPost, "/api/biz/t42-eam/abc-counts", map[string]any{
		"plantId": 1, "materialId": mat.ID, "abcClass": "A类(核心关键)", "actualQty": -3,
	})
	if negCreate.HTTP != http.StatusBadRequest {
		t.Fatalf("新建负实盘应返 400，实际 %d %s", negCreate.HTTP, negCreate.Raw)
	}

	// 2. 盘盈过账（50 -> 58，+8）
	cRes := t42EamCall(t, r, http.MethodPost, "/api/biz/t42-eam/abc-counts", map[string]any{
		"plantId": 1, "materialId": mat.ID, "abcClass": "A类(核心关键)", "reason": "年度复盘",
	})
	if cRes.HTTP != http.StatusOK {
		t.Fatalf("创建 ABC 盘点单失败 %d %s", cRes.HTTP, cRes.Raw)
	}
	abc1 := t42EamDecode[T42EamSpareAbc](t, cRes.Data)
	abc1Base := "/api/biz/t42-eam/abc-counts/" + strconv.FormatUint(uint64(abc1.ID), 10)

	// 录入负数拦截
	if negCnt := t42EamCall(t, r, http.MethodPost, abc1Base+"/count", map[string]any{"actualQty": -1}); negCnt.HTTP != http.StatusBadRequest {
		t.Fatalf("录入负实盘应返 400，实际 %d %s", negCnt.HTTP, negCnt.Raw)
	}
	if cntOK := t42EamCall(t, r, http.MethodPost, abc1Base+"/count", map[string]any{"actualQty": 58, "reason": "清点确认多出8套"}); cntOK.HTTP != http.StatusOK {
		t.Fatalf("录入实盘失败 %d %s", cntOK.HTTP, cntOK.Raw)
	}

	app1 := t42EamCall(t, r, http.MethodPost, abc1Base+"/apply", map[string]any{})
	if app1.HTTP != http.StatusOK {
		t.Fatalf("盘盈过账调库失败 %d %s", app1.HTTP, app1.Raw)
	}
	var applyOut struct {
		Record   T42EamSpareAbc `json:"record"`
		Txn      BizMaterialTxn `json:"txn"`
		Material BizMaterial    `json:"material"`
	}
	applyOut = t42EamDecode[struct {
		Record   T42EamSpareAbc `json:"record"`
		Txn      BizMaterialTxn `json:"txn"`
		Material BizMaterial    `json:"material"`
	}](t, app1.Data)

	if applyOut.Record.Status != "applied" || applyOut.Record.TxnID == 0 || applyOut.Record.DiffQty != 8 {
		t.Fatalf("盘盈过账返回单据异常: %+v", applyOut.Record)
	}
	if applyOut.Material.Stock != 58 || applyOut.Txn.Kind != "in" || applyOut.Txn.Qty != 8 || applyOut.Txn.After != 58 {
		t.Fatalf("盘盈过账库存与流水异常: mat=%+v txn=%+v", applyOut.Material, applyOut.Txn)
	}
	if !strings.Contains(applyOut.Txn.Purpose, abc1.CountCode) {
		t.Fatalf("流水用途应包含 ABC 盘点单号 %s，实际=%s", abc1.CountCode, applyOut.Txn.Purpose)
	}

	// 二次过账拦 400
	dupApp := t42EamCall(t, r, http.MethodPost, abc1Base+"/apply", map[string]any{})
	if dupApp.HTTP != http.StatusBadRequest {
		t.Fatalf("重复过账应返回 400，实际 %d %s", dupApp.HTTP, dupApp.Raw)
	}

	// 3. 盘亏过账（58 -> 45，-13）
	c2Res := t42EamCall(t, r, http.MethodPost, "/api/biz/t42-eam/abc-counts", map[string]any{
		"plantId": 1, "materialId": mat.ID, "abcClass": "B类(常规消耗)", "actualQty": 45, "reason": "损耗出库补录",
	})
	if c2Res.HTTP != http.StatusOK {
		t.Fatalf("创建盘亏单失败 %d %s", c2Res.HTTP, c2Res.Raw)
	}
	abc2 := t42EamDecode[T42EamSpareAbc](t, c2Res.Data)
	app2 := t42EamCall(t, r, http.MethodPost, "/api/biz/t42-eam/abc-counts/"+strconv.FormatUint(uint64(abc2.ID), 10)+"/apply", map[string]any{})
	if app2.HTTP != http.StatusOK {
		t.Fatalf("盘亏过账失败 %d %s", app2.HTTP, app2.Raw)
	}
	var curMat BizMaterial
	db.First(&curMat, mat.ID)
	if curMat.Stock != 45 {
		t.Fatalf("盘亏过账后库存应为 45，实际=%v", curMat.Stock)
	}
	var txnCount int64
	db.Model(&BizMaterialTxn{}).Where("material_id = ?", mat.ID).Count(&txnCount)
	if txnCount != 2 {
		t.Fatalf("应写入 2 条 BizMaterialTxn 流水，实际=%d", txnCount)
	}
}

func TestT42EamPolishDemoDataEmptyGuardAndIdempotency(t *testing.T) {
	if err := PolishT42EamDemoData(nil); err != nil {
		t.Fatalf("nil DB 应安全返回 nil，实际=%v", err)
	}

	// 无 plants 表时不建任何 T42 表
	emptyDB := t42EamOpenDB(t)
	if err := PolishT42EamDemoData(emptyDB); err != nil {
		t.Fatalf("无 plants 表应返回 nil，实际=%v", err)
	}
	for _, tbl := range []string{"t42_eam_overhauls", "t42_eam_spare_abcs", "t42_eam_special_locks"} {
		if emptyDB.Migrator().HasTable(tbl) {
			t.Fatalf("空库守卫未生效，不应创建表 %s", tbl)
		}
	}

	// 有 plants 表但 0 行时也不建 T42 表
	zeroDB := t42EamOpenDB(t)
	if err := zeroDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT42EamDemoData(zeroDB); err != nil {
		t.Fatalf("0 厂站空库应返回 nil，实际=%v", err)
	}
	for _, tbl := range []string{"t42_eam_overhauls", "t42_eam_spare_abcs", "t42_eam_special_locks"} {
		if zeroDB.Migrator().HasTable(tbl) {
			t.Fatalf("0 行厂站守卫未生效，不应创建表 %s", tbl)
		}
	}

	// 有厂站时幂等写入
	db := t42EamOpenDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &BizMaterial{}, &T41EamSpecialEquip{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "示范污水厂", ShortName: "示范厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&BizMaterial{PlantID: 1, Code: "BJ-01", Name: "机械密封", Unit: "套", Category: "备品备件", Stock: 12, SafeStock: 5, Price: 1800}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishT42EamDemoData(db); err != nil {
		t.Fatalf("首次 PolishT42EamDemoData 失败: %v", err)
	}
	counts := func() [3]int64 {
		var out [3]int64
		db.Model(&T42EamOverhaul{}).Count(&out[0])
		db.Model(&T42EamSpareAbc{}).Count(&out[1])
		db.Model(&T42EamSpecialLock{}).Count(&out[2])
		return out
	}
	c1 := counts()
	if c1[0] < 3 || c1[1] < 3 || c1[2] < 1 {
		t.Fatalf("示范数据条数不足: %+v", c1)
	}
	if err := PolishT42EamDemoData(db); err != nil {
		t.Fatalf("重复 PolishT42EamDemoData 失败: %v", err)
	}
	c2 := counts()
	if c1 != c2 {
		t.Fatalf("PolishT42EamDemoData 非幂等: %+v -> %+v", c1, c2)
	}
}

func TestT42EamBlocksT41HsePermitApprove(t *testing.T) {
	db, h, _ := t42EamBoot(t)
	if err := db.AutoMigrate(&model.Alarm{}, &model.WorkOrder{}, &model.Device{}, &model.MetricPoint{}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   11,
			Role:     "admin",
			RootPath: "/1/",
			PlantIDs: []uint{1},
			Org:      model.Org{Path: "/1/", Name: "水务集团"},
		})
		c.Next()
	})
	h.registerT42EamOps(api)
	h.registerT41HseOps(api)

	// 登记有效持证与受限空间作业票（申请人与审批人不同），且完成合格测气
	certID := t41MakeCert(t, r, "2099-12-31", "T42-HSE-CERT-01", "监护人赵敏")
	permitID := t41MakePermit(t, r, "confined_space", "生化池清淤检修", "作业申请人陈立", "监护人赵敏", []uint{certID})
	t41PostGas(t, r, permitID, 20.9, false)

	// 写入同一厂站、作业区匹配的已超期特种设备
	expiredAt := time.Now().Add(-72 * time.Hour)
	if err := db.Create(&T41EamSpecialEquip{
		PlantID:       1,
		EquipCode:     "T42-SPEC-BIO-01",
		EquipName:     "生化池起重行车",
		SpecCategory:  "起重机械",
		CertNo:        "TS-2024-0099",
		LastInspectAt: expiredAt.AddDate(-1, 0, 0),
		NextInspectAt: expiredAt,
		InspectOrg:    "苏州特检院",
		Status:        "expired",
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 签发 HSE 作业票应被特检超期锁票联动拦截返回 HTTP 400，并自动写入锁票审计记录
	got := t41Read(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/approve"), map[string]any{}))
	if got.HTTP != http.StatusBadRequest || !strings.Contains(got.Msg, "特种设备定检超期锁票") {
		t.Fatalf("特种设备定检超期应拦截 HSE 签发返回 400，实际 %d %s", got.HTTP, got.Raw)
	}
	var lockCnt int64
	db.Model(&T42EamSpecialLock{}).Where("plant_id = ? AND status = ?", 1, "locked").Count(&lockCnt)
	if lockCnt == 0 {
		t.Fatalf("联动拦截后应向 t42_eam_special_locks 写入 locked 审计记录，实际 count=%d", lockCnt)
	}
}
