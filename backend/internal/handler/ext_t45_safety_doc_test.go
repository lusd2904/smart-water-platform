package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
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

type t45SafDocTestEnvCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
	plants []uint
}

func t45SafDocTestEnv(t *testing.T) *t45SafDocTestEnvCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t45safdoc_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	models := append(model.All(),
		&BizRolePerm{}, &BizAuditLog{}, &BizMessage{}, &BizWoLog{},
	)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "苏州水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "城南污水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "城北再生水厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "城南污水厂", ShortName: "城南厂", Capacity: 20},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "城北再生水厂", ShortName: "城北厂", Capacity: 15},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "厂长", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "chen_sa", Name: "陈安监", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "ma_arch", Name: "马档案", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 12}, Username: "other_mgr", Name: "他厂厂长", RoleID: 1, OrgID: 3})

	ctx := &t45SafDocTestEnvCtx{
		h:      &H{DB: db},
		r:      gin.New(),
		userID: 10,
		plants: []uint{1},
	}
	api := ctx.r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   ctx.userID,
			Role:     "plant_mgr",
			Org:      orgs[1],
			RootPath: "/1/2/",
			PlantIDs: ctx.plants,
		})
		c.Next()
	})
	ctx.h.registerT45SafetyDoc(api)
	return ctx
}

func t45SafDocDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, url, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s 非法 JSON (%d): %s", method, url, w.Code, w.Body.String())
	}
	return w.Code, out
}

func t45SafDocMustID(t *testing.T, m map[string]any) string {
	t.Helper()
	idFloat, ok := m["id"].(float64)
	if !ok || idFloat <= 0 {
		t.Fatalf("期望有效 id 字段，实际: %v", m)
	}
	return strconv.Itoa(int(idFloat))
}

func TestT45SafDocTrainingScoreHardGate(t *testing.T) {
	ctx := t45SafDocTestEnv(t)

	// 1. 新建本厂培训记录
	code, res := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/trainings", map[string]any{
		"plantId":     1,
		"topic":       "有限空间清淤演练",
		"category":    "有限空间",
		"traineeName": "张伟",
		"teamName":    "运维一班",
		"passLine":    80,
	})
	if code != http.StatusOK {
		t.Fatalf("新建培训失败: %d %v", code, res)
	}
	id := t45SafDocMustID(t, res["data"].(map[string]any))

	// 2. 低分声称 passed 必须返 400
	code, errRes := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/trainings/"+id+"/score", map[string]any{
		"examScore": 72,
		"status":    "passed",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("低分声称 passed 必须返 400，实际 %d %v", code, errRes)
	}

	// 3. 低分声称颁证 certNo 必须返 400
	code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/trainings/"+id+"/score", map[string]any{
		"examScore": 75,
		"certNo":    "CERT-FAKE-01",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("低分传 certNo 必须返 400，实际 %d", code)
	}

	// 4. 正常录入低分：自动设为 failed 并清空 certNo
	code, lowRes := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/trainings/"+id+"/score", map[string]any{
		"examScore": 65,
	})
	if code != http.StatusOK {
		t.Fatalf("正常录入低分失败: %d %v", code, lowRes)
	}
	lowData := lowRes["data"].(map[string]any)
	if lowData["status"] != "failed" || lowData["certNo"] != "" {
		t.Fatalf("低分应自动设为 failed 且清空 certNo，实际: %v", lowData)
	}

	// 5. 补考高分自动通过并发证
	code, passRes := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/trainings/"+id+"/score", map[string]any{
		"examScore": 91.5,
	})
	if code != http.StatusOK {
		t.Fatalf("补考高分录入失败: %d %v", code, passRes)
	}
	passData := passRes["data"].(map[string]any)
	if passData["status"] != "passed" || passData["certNo"] == "" || passData["validUntil"] == "" {
		t.Fatalf("高分应自动通过并发证，实际: %v", passData)
	}

	// 6. 跨厂越权新建与查询均返 403
	code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/trainings", map[string]any{
		"plantId": 2, "topic": "越权培训", "category": "危化品", "traineeName": "李四",
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂新建培训必须返 403，实际 %d", code)
	}
	code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t45-safety-doc/trainings?plantId=2", nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂查询培训必须返 403，实际 %d", code)
	}
}

func TestT45SafDocFireInspectAndWorkOrderTx(t *testing.T) {
	ctx := t45SafDocTestEnv(t)

	// 1. 新增未超期消防设施
	code, res := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/fire-facilities", map[string]any{
		"plantId":    1,
		"name":       "干粉灭火器测试-A",
		"facType":    "干粉灭火器",
		"location":   "鼓风机房东门",
		"expireDate": "2028-12-31",
		"pressureOk": true,
	})
	if code != http.StatusOK {
		t.Fatalf("新增消防设施失败: %d %v", code, res)
	}
	id := t45SafDocMustID(t, res["data"].(map[string]any))

	// 2. 点检异常 + createWorkOrder=true：事务内生成安全工单并回写
	code, inspRes := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/fire-facilities/"+id+"/inspect", map[string]any{
		"pressureOk":      false,
		"faultDesc":       "压力表指针跌入红区，需更换干粉",
		"createWorkOrder": true,
	})
	if code != http.StatusOK {
		t.Fatalf("异常点检报修失败: %d %v", code, inspRes)
	}
	payload := inspRes["data"].(map[string]any)
	fac := payload["facility"].(map[string]any)
	wo := payload["workOrder"].(map[string]any)
	if fac["status"] != "fault" || fac["workOrderCode"] == "" || wo == nil {
		t.Fatalf("异常点检未正确置 fault 或未生成工单: %v", payload)
	}
	var woCnt int64
	ctx.h.DB.Model(&model.WorkOrder{}).Where("code = ? AND plant_id = ?", fac["workOrderCode"], 1).Count(&woCnt)
	if woCnt != 1 {
		t.Fatalf("数据库中未找到关联安全维修工单，count=%d", woCnt)
	}

	// 3. 复检正常且未超期 -> 恢复 normal
	code, normRes := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/fire-facilities/"+id+"/inspect", map[string]any{
		"pressureOk": true,
		"faultDesc":  "",
	})
	if code != http.StatusOK {
		t.Fatalf("恢复点检失败: %d %v", code, normRes)
	}
	facNorm := normRes["data"].(map[string]any)["facility"].(map[string]any)
	if facNorm["status"] != "normal" {
		t.Fatalf("未超期且正常点检应恢复 normal，实际 %v", facNorm["status"])
	}

	// 4. 跨厂点检返 403
	var otherFac T45FireFacility
	ctx.h.DB.Where("plant_id = ?", 2).Limit(1).Find(&otherFac)
	if otherFac.ID > 0 {
		code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/fire-facilities/"+strconv.Itoa(int(otherFac.ID))+"/inspect", map[string]any{
			"pressureOk": true,
		})
		if code != http.StatusForbidden {
			t.Fatalf("跨厂点检必须返 403，实际 %d", code)
		}
	}
}

func TestT45SafDocSosAckCloseHardGate(t *testing.T) {
	ctx := t45SafDocTestEnv(t)

	// 1. 登记 SOS 事件
	code, res := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/sos-events", map[string]any{
		"plantId":    1,
		"eventType":  "sos_help",
		"zoneName":   "污泥脱水间地下廊道",
		"personName": "赵工",
		"badgeNo":    "UWB-3009",
	})
	if code != http.StatusOK {
		t.Fatalf("登记 SOS 事件失败: %d %v", code, res)
	}
	id := t45SafDocMustID(t, res["data"].(map[string]any))

	// 2. 未 ack 直接 close 必须返 400
	code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/sos-events/"+id+"/close", map[string]any{
		"handleNote": "尝试跳过确认直接闭环",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("未 ack 直接 close 必须返 400，实际 %d", code)
	}

	// 3. 确认响应 ack 成功，重复 ack 返 400
	code, ackRes := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/sos-events/"+id+"/ack", map[string]any{})
	if code != http.StatusOK || ackRes["data"].(map[string]any)["status"] != "acked" {
		t.Fatalf("ack 失败: %d %v", code, ackRes)
	}
	code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/sos-events/"+id+"/ack", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("重复 ack 必须返 400，实际 %d", code)
	}

	// 4. 空 handleNote close 返 400
	code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/sos-events/"+id+"/close", map[string]any{
		"handleNote": "   ",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("空处置说明 close 必须返 400，实际 %d", code)
	}

	// 5. 合法闭环后禁止重复 close
	code, closeRes := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/sos-events/"+id+"/close", map[string]any{
		"handleNote": "值班人员已赶赴现场护送撤离，误触告警已核实。",
	})
	if code != http.StatusOK || closeRes["data"].(map[string]any)["status"] != "closed" {
		t.Fatalf("合法闭环失败: %d %v", code, closeRes)
	}
	code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/sos-events/"+id+"/close", map[string]any{
		"handleNote": "再次闭环",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("重复 close 必须返 400，实际 %d", code)
	}
}

func TestT45SafDocTechDocVersionAndPutGate(t *testing.T) {
	ctx := t45SafDocTestEnv(t)

	// 1. 新建文档草稿 v1.0
	code, res := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/tech-docs", map[string]any{
		"plantId":    1,
		"docCode":    "SOP-TEST-100",
		"versionTag": "v1.0",
		"title":      "MBR 膜池化学清洗操作规程",
		"category":   "工艺规程",
		"summary":    "初版草稿",
		"fileRef":    "/docs/SOP-TEST-100_v1.0.pdf",
	})
	if code != http.StatusOK {
		t.Fatalf("新建技术文档失败: %d %v", code, res)
	}
	id1 := t45SafDocMustID(t, res["data"].(map[string]any))

	// 2. 草稿允许 PUT 更新
	code, updRes := t45SafDocDoJSON(t, ctx.r, http.MethodPut, "/api/biz/t45-safety-doc/tech-docs/"+id1, map[string]any{
		"summary": "完善次氯酸钠浸泡浓度参数",
	})
	if code != http.StatusOK || updRes["data"].(map[string]any)["summary"] != "完善次氯酸钠浸泡浓度参数" {
		t.Fatalf("草稿更新失败: %d %v", code, updRes)
	}

	// 3. 发布 v1.0，之后禁止 PUT 修改（必须返 400）
	code, pubRes := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/tech-docs/"+id1+"/publish", map[string]any{})
	if code != http.StatusOK || pubRes["data"].(map[string]any)["doc"].(map[string]any)["status"] != "published" {
		t.Fatalf("发布 v1.0 失败: %d %v", code, pubRes)
	}
	code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodPut, "/api/biz/t45-safety-doc/tech-docs/"+id1, map[string]any{
		"summary": "试图篡改已发布文档",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("已发布文档 PUT 必须返 400，实际 %d", code)
	}

	// 4. fork 派生新版本草稿 v1.1 并发布，确认旧版自动置为 superseded 且亦禁止 PUT
	code, forkRes := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/tech-docs/"+id1+"/fork", map[string]any{
		"summary": "增加在线反洗频率调整说明",
	})
	if code != http.StatusOK {
		t.Fatalf("fork 失败: %d %v", code, forkRes)
	}
	forkData := forkRes["data"].(map[string]any)
	id2 := t45SafDocMustID(t, forkData)
	if forkData["versionTag"] != "v1.1" || forkData["status"] != "draft" {
		t.Fatalf("fork 期望生成 v1.1 draft，实际: %v", forkData)
	}

	code, pub2Res := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/tech-docs/"+id2+"/publish", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("发布 v1.1 失败: %d %v", code, pub2Res)
	}
	if int(pub2Res["data"].(map[string]any)["supersededCount"].(float64)) != 1 {
		t.Fatalf("期望替代 1 条旧版本，实际: %v", pub2Res)
	}

	var oldDoc T45TechDoc
	ctx.h.DB.First(&oldDoc, id1)
	if oldDoc.Status != "superseded" {
		t.Fatalf("旧版本应自动置为 superseded，实际 %s", oldDoc.Status)
	}
	code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodPut, "/api/biz/t45-safety-doc/tech-docs/"+id1, map[string]any{
		"summary": "试图篡改已替代文档",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("已替代文档 PUT 必须返 400，实际 %d", code)
	}
}

func TestT45SafDocHandoverArchiveHardGate(t *testing.T) {
	ctx := t45SafDocTestEnv(t)

	// 1. 新建缺件清单（缺少点位表、3D/BIM模型）
	code, res := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/handovers", map[string]any{
		"plantId":            1,
		"projectCode":        "GC-TEST-2026",
		"projectName":        "城南厂二沉池刮吸泥机更新改造",
		"hasAsBuiltDrawings": true,
		"hasEquipLedger":     true,
		"hasIoPointTable":    false,
		"hasTwin3dModel":     false,
		"checklistNote":      "初期收集",
	})
	if code != http.StatusOK {
		t.Fatalf("新建移交清单失败: %d %v", code, res)
	}
	id := t45SafDocMustID(t, res["data"].(map[string]any))

	// 2. 未 submit 直接 archive 返 400
	code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/handovers/"+id+"/archive", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("未提交直接归档必须返 400，实际 %d", code)
	}

	// 3. submit 后缺件 archive 返 400 且指明缺件名称
	code, subRes := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/handovers/"+id+"/submit", map[string]any{})
	if code != http.StatusOK || subRes["data"].(map[string]any)["status"] != "submitted" {
		t.Fatalf("提交验收失败: %d %v", code, subRes)
	}
	code, missRes := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/handovers/"+id+"/archive", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("缺件归档必须返 400，实际 %d %v", code, missRes)
	}
	msg, _ := missRes["msg"].(string)
	if !strings.Contains(msg, "点位表") || !strings.Contains(msg, "3D/BIM模型") {
		t.Fatalf("缺件拦截消息应明确指出缺件名称，实际: %s", msg)
	}

	// 4. 补齐 4 项后同人自提自验返 400
	code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodPut, "/api/biz/t45-safety-doc/handovers/"+id, map[string]any{
		"hasIoPointTable": true,
		"hasTwin3dModel":  true,
	})
	if code != http.StatusOK {
		t.Fatalf("补齐 4 项移交件失败: %d", code)
	}
	code, selfRes := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/handovers/"+id+"/archive", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("同人自提自验必须返 400，实际 %d %v", code, selfRes)
	}

	// 5. 切换异人（用户 11 马档案）终验归档成功
	ctx.userID = 11
	code, archRes := t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/handovers/"+id+"/archive", map[string]any{})
	if code != http.StatusOK || archRes["data"].(map[string]any)["status"] != "archived" {
		t.Fatalf("异人终验归档失败: %d %v", code, archRes)
	}

	// 6. 归档后禁止再修改或重复归档
	code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodPut, "/api/biz/t45-safety-doc/handovers/"+id, map[string]any{
		"checklistNote": "归档后篡改",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("已归档清单 PUT 必须返 400，实际 %d", code)
	}

	// 7. 跨厂越权归档返 403
	var otherHo T45DigitalHandover
	ctx.h.DB.Where("plant_id = ?", 2).Limit(1).Find(&otherHo)
	if otherHo.ID > 0 {
		code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-safety-doc/handovers/"+strconv.Itoa(int(otherHo.ID))+"/archive", map[string]any{})
		if code != http.StatusForbidden {
			t.Fatalf("跨厂归档必须返 403，实际 %d", code)
		}
	}
}

func TestT45SafDocOverviewAndCrossPlantForbidden(t *testing.T) {
	ctx := t45SafDocTestEnv(t)
	code, res := t45SafDocDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t45-safety-doc/overview", nil)
	if code != http.StatusOK {
		t.Fatalf("总览查询失败: %d %v", code, res)
	}
	data := res["data"].(map[string]any)
	for _, key := range []string{"training", "fire", "sos", "docs", "handover", "charts"} {
		if _, ok := data[key]; !ok {
			t.Fatalf("总览缺少字段 %s: %v", key, data)
		}
	}

	code, _ = t45SafDocDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t45-safety-doc/overview?plantId=2", nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂查询总览必须返 403，实际 %d", code)
	}
}

func TestT45SafDocDemoDataEmptyGuardAndIdempotency(t *testing.T) {
	if err := PolishT45SafetyDocDemoData(nil); err != nil {
		t.Fatalf("nil DB 应返回 nil: %v", err)
	}

	tables := []string{
		"t45_safety_trainings",
		"t45_fire_facilities",
		"t45_fence_sos_events",
		"t45_tech_docs",
		"t45_digital_handovers",
	}

	// 1. 无 plants 表空库：直接返回 nil 且不建表
	emptyDB, err := gorm.Open(sqlite.Open("file:t45safdoc_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT45SafetyDocDemoData(emptyDB); err != nil {
		t.Fatalf("空库执行应返回 nil: %v", err)
	}
	for _, tbl := range tables {
		if emptyDB.Migrator().HasTable(tbl) {
			t.Fatalf("空库守卫失效，不应创建表 %s", tbl)
		}
	}

	// 2. 有 plants 表但 0 行：同样不建表
	zeroDB, err := gorm.Open(sqlite.Open("file:t45safdoc_zero?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := zeroDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT45SafetyDocDemoData(zeroDB); err != nil {
		t.Fatalf("0 厂站库执行应返回 nil: %v", err)
	}
	for _, tbl := range tables {
		if zeroDB.Migrator().HasTable(tbl) {
			t.Fatalf("0 厂站守卫失效，不应创建表 %s", tbl)
		}
	}

	// 3. 有厂站库连续执行 2 次，验证条数与幂等性
	ctx := t45SafDocTestEnv(t)
	if err := PolishT45SafetyDocDemoData(ctx.h.DB); err != nil {
		t.Fatalf("首次执行失败: %v", err)
	}
	counts := func() [5]int64 {
		var c [5]int64
		ctx.h.DB.Model(&T45SafetyTraining{}).Count(&c[0])
		ctx.h.DB.Model(&T45FireFacility{}).Count(&c[1])
		ctx.h.DB.Model(&T45FenceSosEvent{}).Count(&c[2])
		ctx.h.DB.Model(&T45TechDoc{}).Count(&c[3])
		ctx.h.DB.Model(&T45DigitalHandover{}).Count(&c[4])
		return c
	}
	c1 := counts()
	expect := [5]int64{5, 6, 4, 5, 3}
	if c1 != expect {
		t.Fatalf("期望演示数据条数 %v，实际 %v", expect, c1)
	}
	if err := PolishT45SafetyDocDemoData(ctx.h.DB); err != nil {
		t.Fatalf("二次执行失败: %v", err)
	}
	c2 := counts()
	if c2 != c1 {
		t.Fatalf("PolishT45SafetyDocDemoData 非幂等：%v -> %v", c1, c2)
	}
}
