package handler

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var t41MemSeq atomic.Int64

func t41Mem(t *testing.T) *gorm.DB {
	t.Helper()
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	name += "_" + strconv.FormatInt(t41MemSeq.Add(1), 10)
	db, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{})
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

func t41DrainReady(t *testing.T) *gorm.DB {
	t.Helper()
	db := t41Mem(t)
	err := db.AutoMigrate(
		&model.Org{}, &model.Plant{}, &model.User{}, &model.Role{}, &BizRolePerm{}, &BizAuditLog{},
		&model.Manhole{}, &model.PipeSegment{}, &model.Household{}, &model.WorkOrder{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "金湖厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "外区厂"}).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func t41DrainHTTP(db *gorm.DB) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := &H{DB: db}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 1, Role: "plant_mgr", RootPath: "/1/2/3/", PlantIDs: []uint{1}})
		c.Next()
	})
	h.registerT41DrainageOps(r.Group("/api"))
	return r
}

func t41DrainCall(r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func t41Decode(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	var body struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是 JSON：%s", w.Body.String())
	}
	if dst == nil || len(body.Data) == 0 {
		return
	}
	if err := json.Unmarshal(body.Data, dst); err != nil {
		t.Fatalf("解析 data 失败：%v 原文 %s", err, w.Body.String())
	}
}

func t41Near(t *testing.T, got, want float64, label string) {
	t.Helper()
	if math.Abs(got-want) > 0.001 {
		t.Fatalf("%s = %v，期望 %v", label, got, want)
	}
}

func t41Pipe(t *testing.T, db *gorm.DB, id uint, dia int, length float64) {
	t.Helper()
	err := db.Create(&model.PipeSegment{
		ID: id, PlantID: 1, Code: "GD-" + strings.TrimPrefix(t.Name(), "Test"), Kind: "WS",
		Diameter: dia, Length: length, Material: "HDPE", Slope: 1.2, UpID: 11, DownID: 12,
	}).Error
	if err != nil {
		// 同一测试里多条管段编号不能重复，改用 id 区分。
		err = db.Create(&model.PipeSegment{
			ID: id, PlantID: 1, Code: "GD-" + t41DrainItoa(id), Kind: "WS",
			Diameter: dia, Length: length, Material: "HDPE", Slope: 1.2, UpID: 11, DownID: 12,
		}).Error
	}
	if err != nil {
		t.Fatal(err)
	}
}

func t41DrainItoa(n uint) string {
	return strings.TrimPrefix(strings.ReplaceAll(strings.Trim(strings.TrimSpace(
		jsonNumber(n)), "\""), " ", ""), "")
}

func jsonNumber(n uint) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestT41DrainageOpsCJJ181GradesAndDispatch(t *testing.T) {
	// 纯函数：1 m 内分值叠加封顶 10，间距 1.2 m 时 α=1.1 使平均值超过最大分值。
	merged := t41EvalCJJ(500, 20, []T41CctvDefect{
		{DefectCode: "PL", DefectLevel: 3, DistanceM: 5},
		{DefectCode: "BX", DefectLevel: 3, DistanceM: 5.4},
	})
	t41Near(t, merged.StructRi, 7, "叠加后 RI")
	if merged.PipeGrade != "Ⅲ" {
		t.Fatalf("1 m 内两处 3 级缺陷应评为 Ⅲ 级，实际 %s", merged.PipeGrade)
	}
	apart := t41EvalCJJ(500, 20, []T41CctvDefect{
		{DefectCode: "PL", DefectLevel: 3, DistanceM: 5},
		{DefectCode: "BX", DefectLevel: 3, DistanceM: 16},
	})
	t41Near(t, apart.StructRi, 3.5, "分开计分 RI")
	if apart.PipeGrade != "Ⅱ" {
		t.Fatalf("两处分开的 3 级缺陷应评为 Ⅱ 级，实际 %s", apart.PipeGrade)
	}
	weighted := t41EvalCJJ(600, 30, []T41CctvDefect{
		{DefectCode: "PL", DefectLevel: 2, DistanceM: 1},
		{DefectCode: "BX", DefectLevel: 2, DistanceM: 2.2},
	})
	t41Near(t, weighted.StructRi, 1.54, "α 加权 RI")
	if weighted.PipeGrade != "Ⅱ" || weighted.EstCostYuan != 13500 {
		t.Fatalf("加权结果异常：%+v", weighted)
	}
	if _, _, err := t41DefectScore("PL", 5); err == nil {
		t.Fatal("5 级缺陷应被拒绝")
	}
	if _, _, err := t41DefectScore("FS", 4); err == nil {
		t.Fatal("腐蚀没有 4 级，应被拒绝")
	}

	db := t41DrainReady(t)
	t41Pipe(t, db, 1, 300, 18)
	t41Pipe(t, db, 2, 500, 28)
	t41Pipe(t, db, 3, 800, 36)
	t41Pipe(t, db, 4, 600, 30)
	r := t41DrainHTTP(db)

	bad := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/cctv", map[string]any{"pipeId": 1, "inspector": "张检"})
	if bad.Code != 200 {
		t.Fatalf("建单失败 %d %s", bad.Code, bad.Body.String())
	}
	var light T41CctvInspection
	t41Decode(t, bad, &light)
	denied := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/cctv/"+jsonNumber(light.ID)+"/defects", map[string]any{
		"defectCode": "PL", "defectLevel": 5, "distanceM": 1,
	})
	if denied.Code != http.StatusBadRequest || !strings.Contains(denied.Body.String(), "1 到 4") {
		t.Fatalf("非法等级应返回 400，实际 %d %s", denied.Code, denied.Body.String())
	}
	zero := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/cctv/"+jsonNumber(light.ID)+"/defects", map[string]any{
		"defectCode": "PL", "defectLevel": 0, "distanceM": 1,
	})
	if zero.Code != http.StatusBadRequest {
		t.Fatalf("0 级应返回 400，实际 %d %s", zero.Code, zero.Body.String())
	}

	add := func(id uint, code string, level int, dist float64) T41CctvInspection {
		t.Helper()
		w := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/cctv/"+jsonNumber(id)+"/defects", map[string]any{
			"defectCode": code, "defectLevel": level, "distanceM": dist,
		})
		if w.Code != 200 {
			t.Fatalf("录入缺陷失败 %d %s", w.Code, w.Body.String())
		}
		var pack struct {
			Inspection T41CctvInspection `json:"inspection"`
		}
		t41Decode(t, w, &pack)
		return pack.Inspection
	}
	create := func(pipeID uint) T41CctvInspection {
		t.Helper()
		w := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/cctv", map[string]any{"pipeId": pipeID, "inspector": "张检"})
		if w.Code != 200 {
			t.Fatalf("建单失败 %d %s", w.Code, w.Body.String())
		}
		var row T41CctvInspection
		t41Decode(t, w, &row)
		return row
	}

	grade1 := add(light.ID, "PL", 1, 2)
	grade1 = add(light.ID, "CJ", 1, 9)
	t41Near(t, grade1.StructRi, 0.35, "Ⅰ级 RI")
	t41Near(t, grade1.FuncMi, 0.4, "Ⅰ级 MI")
	if grade1.PipeGrade != "Ⅰ" || grade1.EstCostYuan != 0 {
		t.Fatalf("Ⅰ级结果异常：%+v", grade1)
	}
	reject := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/cctv/"+jsonNumber(light.ID)+"/to-wo", map[string]any{})
	if reject.Code != http.StatusBadRequest || !strings.Contains(reject.Body.String(), "Ⅰ级") {
		t.Fatalf("Ⅰ级误派应 400，实际 %d %s", reject.Code, reject.Body.String())
	}

	mid := create(4)
	midGot := add(mid.ID, "PL", 2, 1)
	midGot = add(mid.ID, "BX", 2, 2.2)
	t41Near(t, midGot.StructRi, 1.54, "Ⅱ级 RI")
	if midGot.PipeGrade != "Ⅱ" {
		t.Fatalf("Ⅱ级管段等级异常：%s", midGot.PipeGrade)
	}
	midReject := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/cctv/"+jsonNumber(mid.ID)+"/to-wo", map[string]any{})
	if midReject.Code != http.StatusBadRequest {
		t.Fatalf("Ⅱ级误派应 400，实际 %d %s", midReject.Code, midReject.Body.String())
	}

	third := create(2)
	thirdGot := add(third.ID, "PL", 4, 3)
	thirdGot = add(third.ID, "BX", 1, 10)
	thirdGot = add(third.ID, "CJ", 2, 6)
	t41Near(t, thirdGot.StructRi, 7, "Ⅲ级 RI")
	t41Near(t, thirdGot.FuncMi, 1.6, "Ⅲ级 MI")
	t41Near(t, thirdGot.EstCostYuan, 33600, "Ⅲ级造价")
	if thirdGot.PipeGrade != "Ⅲ" {
		t.Fatalf("应为 Ⅲ 级，实际 %s", thirdGot.PipeGrade)
	}
	dispatch := func(id uint) {
		t.Helper()
		w := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/cctv/"+jsonNumber(id)+"/to-wo", map[string]any{})
		if w.Code != 200 {
			t.Fatalf("派单失败 %d %s", w.Code, w.Body.String())
		}
		again := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/cctv/"+jsonNumber(id)+"/to-wo", map[string]any{})
		if again.Code != http.StatusBadRequest || !strings.Contains(again.Body.String(), "重复") {
			t.Fatalf("重复派单应 400，实际 %d %s", again.Code, again.Body.String())
		}
	}
	dispatch(third.ID)

	fourth := create(3)
	fourthGot := add(fourth.ID, "PL", 4, 5)
	fourthGot = add(fourth.ID, "BX", 2, 12)
	fourthGot = add(fourth.ID, "SG", 4, 8)
	fourthGot = add(fourth.ID, "CJ", 3, 20)
	t41Near(t, fourthGot.StructRi, 7.15, "Ⅳ级 RI")
	t41Near(t, fourthGot.FuncMi, 8.15, "Ⅳ级 MI")
	t41Near(t, fourthGot.EstCostYuan, 154440, "Ⅳ级造价")
	if fourthGot.PipeGrade != "Ⅳ" {
		t.Fatalf("应为 Ⅳ 级，实际 %s", fourthGot.PipeGrade)
	}
	dispatch(fourth.ID)

	var orders int64
	db.Model(&model.WorkOrder{}).Count(&orders)
	if orders != 2 {
		t.Fatalf("应只生成 2 张修复工单，实际 %d", orders)
	}
}

func TestT41DrainageOpsPermitHouseholdTx(t *testing.T) {
	db := t41DrainReady(t)
	exp := "2027-06-30"
	hh := model.Household{ID: 7, PlantID: 1, Code: "HH-7", Name: "湖滨餐馆", Industry: "餐饮", Permit: "未办", DailyFlow: 12}
	if err := db.Create(&hh).Error; err != nil {
		t.Fatal(err)
	}
	r := t41DrainHTTP(db)
	created := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/permits", map[string]any{
		"householdId": 7, "bizType": "new", "drainCategory": "餐饮废水", "maxFlowTpd": 12.5, "expireAt": exp,
	})
	if created.Code != 200 {
		t.Fatalf("提交许可失败 %d %s", created.Code, created.Body.String())
	}
	var permit T41DrainPermit
	t41Decode(t, created, &permit)
	review := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/permits/"+jsonNumber(permit.ID)+"/decide", map[string]any{"status": "reviewing", "approver": "值班长"})
	if review.Code != 200 {
		t.Fatalf("受理失败 %d %s", review.Code, review.Body.String())
	}
	approved := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/permits/"+jsonNumber(permit.ID)+"/decide", map[string]any{"status": "approved", "approver": "审批员"})
	if approved.Code != 200 {
		t.Fatalf("签发失败 %d %s", approved.Code, approved.Body.String())
	}
	var saved model.Household
	if err := db.First(&saved, 7).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Permit != "有效" || saved.PermitTo == nil || saved.PermitTo.Format("2006-01-02") != exp {
		t.Fatalf("户档未同步许可证状态和有效期：%+v", saved)
	}

	cancel := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/permits", map[string]any{
		"householdId": 7, "bizType": "cancel", "drainCategory": "餐饮废水", "maxFlowTpd": 12.5,
	})
	if cancel.Code != 200 {
		t.Fatalf("注销申请失败 %d %s", cancel.Code, cancel.Body.String())
	}
	var cancelPermit T41DrainPermit
	t41Decode(t, cancel, &cancelPermit)
	if w := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/permits/"+jsonNumber(cancelPermit.ID)+"/decide", map[string]any{"status": "reviewing"}); w.Code != 200 {
		t.Fatalf("注销受理失败 %s", w.Body.String())
	}
	if w := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/permits/"+jsonNumber(cancelPermit.ID)+"/decide", map[string]any{"status": "approved", "approver": "审批员"}); w.Code != 200 {
		t.Fatalf("注销签发失败 %s", w.Body.String())
	}
	// 重新声明，避免 GORM 把 NULL 扫进已有指针时保留旧有效期。
	var cancelled model.Household
	if err := db.First(&cancelled, 7).Error; err != nil {
		t.Fatal(err)
	}
	if cancelled.Permit != "注销" || cancelled.PermitTo != nil {
		t.Fatalf("注销后户档应无效：%+v", cancelled)
	}

	other := model.Household{ID: 8, PlantID: 1, Code: "HH-8", Name: "待回滚餐馆", Permit: "未办"}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	rollback := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/permits", map[string]any{
		"householdId": 8, "bizType": "renew", "drainCategory": "生活污水", "maxFlowTpd": 3, "expireAt": exp,
	})
	var pending T41DrainPermit
	t41Decode(t, rollback, &pending)
	if w := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/permits/"+jsonNumber(pending.ID)+"/decide", map[string]any{"status": "reviewing"}); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if err := db.Delete(&model.Household{}, 8).Error; err != nil {
		t.Fatal(err)
	}
	failed := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/permits/"+jsonNumber(pending.ID)+"/decide", map[string]any{"status": "approved", "approver": "审批员"})
	if failed.Code != http.StatusBadRequest {
		t.Fatalf("排水户缺失时应拒绝签发，实际 %d %s", failed.Code, failed.Body.String())
	}
	var still T41DrainPermit
	if err := db.First(&still, pending.ID).Error; err != nil {
		t.Fatal(err)
	}
	if still.Status != "reviewing" {
		t.Fatalf("签发失败后事务应回滚，状态仍为受理中，实际 %s", still.Status)
	}
}

func TestT41DrainageOpsOutfallCloseGate(t *testing.T) {
	db := t41DrainReady(t)
	r := t41DrainHTTP(db)
	created := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/outfalls", map[string]any{
		"outfallCode": "PK-01", "outfallName": "城南排口", "plantId": 1, "riverName": "金湖河",
	})
	if created.Code != 200 {
		t.Fatalf("建账失败 %d %s", created.Code, created.Body.String())
	}
	var row T41OutfallRemediation
	t41Decode(t, created, &row)
	path := "/api/biz/t41-drainage/outfalls/" + jsonNumber(row.ID)
	early := t41DrainCall(r, http.MethodPost, path+"/close", map[string]any{})
	if early.Code != http.StatusBadRequest || !strings.Contains(early.Body.String(), "禁止销号") {
		t.Fatalf("未开展查测溯治时销号应 400，实际 %d %s", early.Code, early.Body.String())
	}
	steps := []string{"check", "measure", "trace"}
	notes := []string{"已核查位置", "已取样检测", "已溯源到混接点"}
	for i, step := range steps {
		w := t41DrainCall(r, http.MethodPut, path, map[string]any{"step": step, "note": notes[i], "doneAt": "2026-12-18T09:00:00+08:00"})
		if w.Code != 200 {
			t.Fatalf("推进%s失败 %d %s", step, w.Code, w.Body.String())
		}
	}
	partial := t41DrainCall(r, http.MethodPost, path+"/close", map[string]any{})
	if partial.Code != http.StatusBadRequest || !strings.Contains(partial.Body.String(), "禁止销号") {
		t.Fatalf("只完成查测溯、未完成治时销号应 400，实际 %d %s", partial.Code, partial.Body.String())
	}
	empty := t41DrainCall(r, http.MethodPut, path, map[string]any{"step": "govern", "note": "  ", "doneAt": "2026-12-18T11:00:00+08:00"})
	if empty.Code != http.StatusBadRequest {
		t.Fatalf("空结论应 400，实际 %d %s", empty.Code, empty.Body.String())
	}
	done := t41DrainCall(r, http.MethodPut, path, map[string]any{"step": "govern", "note": "混接已封堵并复测", "doneAt": "2026-12-18T11:00:00+08:00"})
	if done.Code != 200 {
		t.Fatalf("完成治失败 %s", done.Body.String())
	}
	closed := t41DrainCall(r, http.MethodPost, path+"/close", map[string]any{})
	if closed.Code != 200 {
		t.Fatalf("四步完成后应允许销号，实际 %d %s", closed.Code, closed.Body.String())
	}
	t41Decode(t, closed, &row)
	if row.Status != "closed" || row.ClosedAt == nil {
		t.Fatalf("销号结果异常：%+v", row)
	}
	again := t41DrainCall(r, http.MethodPost, path+"/close", map[string]any{})
	if again.Code != http.StatusBadRequest {
		t.Fatalf("重复销号应 400，实际 %d %s", again.Code, again.Body.String())
	}
}

func TestT41DrainageOpsQaScanIdempotent(t *testing.T) {
	db := t41DrainReady(t)
	mhs := []model.Manhole{
		{ID: 1, PlantID: 1, Code: "WS-1", Kind: "WS"},
		{ID: 2, PlantID: 1, Code: "WS-2", Kind: "WS"},
		{ID: 3, PlantID: 1, Code: "WS-3", Kind: "WS"},
		{ID: 4, PlantID: 1, Code: "YS-4", Kind: "YS"},
		{ID: 5, PlantID: 1, Code: "WS-5", Kind: "WS"},
	}
	if err := db.Create(&mhs).Error; err != nil {
		t.Fatal(err)
	}
	segs := []model.PipeSegment{
		{ID: 1, PlantID: 1, Code: "S1", Kind: "WS", UpID: 1, DownID: 2, Diameter: 600, Length: 20, Slope: -2},
		{ID: 2, PlantID: 1, Code: "S2", Kind: "WS", UpID: 2, DownID: 3, Diameter: 300, Length: 18, Slope: 1},
		{ID: 3, PlantID: 1, Code: "S3", Kind: "WS", UpID: 1, DownID: 4, Diameter: 400, Length: 16, Slope: 1},
		{ID: 4, PlantID: 1, Code: "S4", Kind: "WS", UpID: 2, DownID: 3, Diameter: 600, Length: 12, Slope: -3, PressureMain: true},
		{ID: 5, PlantID: 2, Code: "OUT", Kind: "WS", UpID: 1, DownID: 2, Diameter: 500, Length: 10, Slope: -4},
	}
	if err := db.Create(&segs).Error; err != nil {
		t.Fatal(err)
	}
	r := t41DrainHTTP(db)
	first := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/qa/scan", map[string]any{})
	if first.Code != 200 {
		t.Fatalf("扫描失败 %d %s", first.Code, first.Body.String())
	}
	var scan struct {
		Created int `json:"created"`
		Skipped int `json:"skipped"`
	}
	t41Decode(t, first, &scan)
	if scan.Created != 4 {
		t.Fatalf("应新建 4 条质检问题，实际 %d %s", scan.Created, first.Body.String())
	}
	var types []string
	db.Model(&T41PipeQaIssue{}).Where("plant_id = ?", 1).Order("issue_type").Pluck("issue_type", &types)
	got := strings.Join(types, ",")
	for _, want := range []string{"cross_connect", "dia_mismatch", "orphan_manhole", "reverse_slope"} {
		if !strings.Contains(got, want) {
			t.Fatalf("缺少 %s，实际 %s", want, got)
		}
	}
	var outsider int64
	db.Model(&T41PipeQaIssue{}).Where("plant_id = ?", 2).Count(&outsider)
	if outsider != 0 {
		t.Fatal("不应扫描权限外厂站")
	}
	second := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/qa/scan", map[string]any{})
	t41Decode(t, second, &scan)
	if scan.Created != 0 {
		t.Fatalf("重复扫描不应新建，实际 %d", scan.Created)
	}
	if err := db.Model(&T41PipeQaIssue{}).Where("issue_type = ?", "orphan_manhole").Update("rec_state", "resolved").Error; err != nil {
		t.Fatal(err)
	}
	third := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/qa/scan", map[string]any{})
	t41Decode(t, third, &scan)
	if scan.Created != 1 {
		t.Fatalf("已闭环问题应允许重新建账，实际新建 %d", scan.Created)
	}
	forbidden := t41DrainCall(r, http.MethodPost, "/api/biz/t41-drainage/qa/scan", map[string]any{"plantId": 2})
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("越权扫描应 403，实际 %d %s", forbidden.Code, forbidden.Body.String())
	}
}

func TestT41DrainageOpsPolishGuard(t *testing.T) {
	empty := t41Mem(t)
	if err := PolishT41DrainageOpsDemoData(empty); err != nil {
		t.Fatal(err)
	}
	if empty.Migrator().HasTable(&T41PipeQaIssue{}) {
		t.Fatal("空库不应创建排水监管表")
	}

	bare := t41Mem(t)
	if err := bare.AutoMigrate(&model.Plant{}, &model.PipeSegment{}, &model.Manhole{}); err != nil {
		t.Fatal(err)
	}
	if err := bare.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "空管网厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishT41DrainageOpsDemoData(bare); err != nil {
		t.Fatal(err)
	}
	if bare.Migrator().HasTable(&T41CctvInspection{}) {
		t.Fatal("没有管段时不应写入演示检测单")
	}

	db := t41DrainReady(t)
	if err := db.Create(&model.Manhole{ID: 1, PlantID: 1, Code: "MH-1", Kind: "WS"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.PipeSegment{ID: 1, PlantID: 1, Code: "MAIN", Kind: "WS", Diameter: 400, Length: 25, UpID: 1, DownID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Household{ID: 3, PlantID: 1, Code: "HH-3", Name: "示范餐饮", Industry: "餐饮", Permit: "未办"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishT41DrainageOpsDemoData(db); err != nil {
		t.Fatal(err)
	}
	var rows []T41CctvInspection
	if err := db.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	by := map[string]T41CctvInspection{}
	for _, row := range rows {
		by[row.InspectCode] = row
	}
	want := map[string]struct {
		ri, mi, cost float64
		grade        string
		defects      int64
	}{
		"T41CCTV-DEMO-P1-1": {0.35, 0.4, 0, "Ⅰ", 2},
		"T41CCTV-DEMO-P1-2": {1.4, 1.6, 6600, "Ⅱ", 3},
		"T41CCTV-DEMO-P1-3": {7, 1.6, 33600, "Ⅲ", 3},
		"T41CCTV-DEMO-P1-4": {7.15, 8.15, 154440, "Ⅳ", 4},
		"T41CCTV-DEMO-P1-W": {1.54, 0, 13500, "Ⅱ", 2},
	}
	for code, exp := range want {
		row, ok := by[code]
		if !ok {
			t.Fatalf("缺少演示检测单 %s", code)
		}
		t41Near(t, row.StructRi, exp.ri, code+" RI")
		t41Near(t, row.FuncMi, exp.mi, code+" MI")
		t41Near(t, row.EstCostYuan, exp.cost, code+" 造价")
		if row.PipeGrade != exp.grade {
			t.Fatalf("%s 等级 = %s，期望 %s", code, row.PipeGrade, exp.grade)
		}
		var n int64
		db.Model(&T41CctvDefect{}).Where("inspection_id = ?", row.ID).Count(&n)
		if n != exp.defects {
			t.Fatalf("%s 缺陷数 = %d，期望 %d", code, n, exp.defects)
		}
	}
	type t41Tally struct {
		qa, cctv, defect, permit, grease, enf, outfall int64
	}
	count := func() t41Tally {
		var n t41Tally
		db.Model(&T41PipeQaIssue{}).Count(&n.qa)
		db.Model(&T41CctvInspection{}).Count(&n.cctv)
		db.Model(&T41CctvDefect{}).Count(&n.defect)
		db.Model(&T41DrainPermit{}).Count(&n.permit)
		db.Model(&T41GreaseTrap{}).Count(&n.grease)
		db.Model(&T41DrainEnforcement{}).Count(&n.enf)
		db.Model(&T41OutfallRemediation{}).Count(&n.outfall)
		return n
	}
	before := count()
	if before.qa < 4 || before.permit < 1 || before.grease < 3 || before.enf < 3 || before.outfall < 5 {
		t.Fatalf("演示台账不完整：%+v", before)
	}
	var closed int64
	db.Model(&T41OutfallRemediation{}).Where("rec_state = ?", "closed").Count(&closed)
	if closed != 1 {
		t.Fatalf("应有 1 条已销号排口，实际 %d", closed)
	}
	if err := PolishT41DrainageOpsDemoData(db); err != nil {
		t.Fatal(err)
	}
	after := count()
	if before != after {
		t.Fatalf("重复校准不应新增数据：before %+v after %+v", before, after)
	}
}
