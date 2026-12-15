package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type t29b6TestEnv struct {
	h      *H
	r      *gin.Engine
	scope  *mw.Scope
	plantA model.Plant
	plantB model.Plant
	matA   BizMaterial
}

func t29b6SetupEnv(t *testing.T) *t29b6TestEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "t29b6.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })

	if err := db.AutoMigrate(
		&SwMigration{},
		&model.Org{},
		&model.Role{},
		&model.User{},
		&model.Plant{},
		&BizRolePerm{},
		&BizAuditLog{},
		&BizMessage{},
		&WwEmergencyPlan{},
		&WwDrill{},
		&WwStaff{},
		&BizMaterial{},
		&BizMaterialTxn{},
		&t29b6PlanRevision{},
		&t29b6DrillRecord{},
		&t29b6MaterialTransfer{},
		&t29b6EmergencyTeam{},
	); err != nil {
		t.Fatal(err)
	}

	orgGroup := model.Org{Name: "测试水务集团", Code: "GRP", Type: "group", Path: "/1/"}
	db.Create(&orgGroup)
	orgA := model.Org{Name: "甲厂组织", Code: "PA", Type: "plant", Path: "/1/2/", ParentID: orgGroup.ID}
	orgB := model.Org{Name: "乙厂组织", Code: "PB", Type: "plant", Path: "/1/3/", ParentID: orgGroup.ID}
	db.Create(&orgA)
	db.Create(&orgB)

	plantA := model.Plant{OrgID: orgA.ID, Name: "甲水厂", ShortName: "甲厂", Capacity: 5}
	plantB := model.Plant{OrgID: orgB.ID, Name: "乙水厂", ShortName: "乙厂", Capacity: 8}
	db.Create(&plantA)
	db.Create(&plantB)

	roleMgr := model.Role{Code: "plant_mgr", Name: "厂长"}
	roleOp := model.Role{Code: "operator", Name: "运行班组"}
	db.Create(&roleMgr)
	db.Create(&roleOp)

	userA := model.User{Username: "mgr_a", Name: "张厂长", OrgID: orgA.ID, RoleID: roleMgr.ID}
	userB := model.User{Username: "mgr_b", Name: "李厂长", OrgID: orgB.ID, RoleID: roleMgr.ID}
	userOp := model.User{Username: "op_a", Name: "王班长", OrgID: orgA.ID, RoleID: roleOp.ID}
	db.Create(&userA)
	db.Create(&userB)
	db.Create(&userOp)

	db.Create(&WwStaff{PlantID: plantA.ID, Code: "S001", Name: "赵工", Post: "安全", Team: "常日班", Phone: "13900001111", Cert: "安全员证", Status: "在岗"})
	matA := BizMaterial{PlantID: plantA.ID, Code: "FL-01", Name: "防汛沙袋", Spec: "25kg/袋", Unit: "袋", Category: "劳保", Stock: 100, SafeStock: 30, Price: 15}
	db.Create(&matA)

	h := &H{DB: db}
	r := gin.New()
	scope := &mw.Scope{
		UserID:   userA.ID,
		Role:     "plant_mgr",
		Org:      orgA,
		RootPath: orgA.Path,
		PlantIDs: []uint{plantA.ID},
	}
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", scope)
		c.Next()
	})
	h.bizSeedCommon()
	h.t29b6Register(api)

	return &t29b6TestEnv{
		h:      h,
		r:      r,
		scope:  scope,
		plantA: plantA,
		plantB: plantB,
		matA:   matA,
	}
}

func (e *t29b6TestEnv) req(t *testing.T, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	e.r.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestT29b6PlanAndDrillLifecycle(t *testing.T) {
	env := t29b6SetupEnv(t)

	// 1. 新增预案（草稿）
	code, res := env.req(t, "POST", "/api/biz/safety/plans", map[string]any{
		"plantId":   env.plantA.ID,
		"name":      "暴雨内涝应急处置预案",
		"kind":      "专项预案",
		"level":     "Ⅱ级",
		"owner":     "张厂长",
		"summary":   "强降雨应急处置流程",
		"stepList":  []string{"启动一级排涝", "开启备用泵组", "巡查配电间"},
		"resources": "龙吸水泵车、沙袋 200 袋",
		"publish":   false,
	})
	if code != 200 {
		t.Fatalf("create plan failed: %d %+v", code, res)
	}
	data := res["data"].(map[string]any)
	planID := uint(data["plan"].(map[string]any)["id"].(float64))

	// 2. 修订预案（V1.0 -> V1.1 并直接生效下发）
	code, res = env.req(t, "POST", "/api/biz/safety/plans/"+strconv.Itoa(int(planID))+"/revise", map[string]any{
		"changeLog": "补充地下泵房防倒灌措施",
		"steps":     "启动一级排涝；开启备用泵组；封堵地下泵房入口",
		"publish":   true,
	})
	if code != 200 {
		t.Fatalf("revise plan failed: %d %+v", code, res)
	}
	rev := res["data"].(map[string]any)["revision"].(map[string]any)
	if rev["version"] != "V1.1" || rev["status"] != "active" {
		t.Fatalf("unexpected revision: %+v", rev)
	}

	// 3. 修订历史查询
	code, res = env.req(t, "GET", "/api/biz/safety/plans/"+strconv.Itoa(int(planID))+"/revisions", nil)
	if code != 200 {
		t.Fatalf("list revisions failed: %d", code)
	}
	revs := res["data"].(map[string]any)["revisions"].([]any)
	if len(revs) != 2 {
		t.Fatalf("expected 2 revisions, got %d", len(revs))
	}

	// 4. 制定演练计划
	code, res = env.req(t, "POST", "/api/biz/safety/drills", map[string]any{
		"plantId":      env.plantA.ID,
		"planId":       planID,
		"name":         "汛期暴雨排涝实战演练",
		"kind":         "实战演练",
		"date":         time.Now().Format("2006-01-02"),
		"participants": 8,
		"leader":       "张厂长",
		"location":     "进水泵房",
	})
	if code != 200 {
		t.Fatalf("create drill failed: %d %+v", code, res)
	}
	drillID := uint(res["data"].(map[string]any)["drill"].(map[string]any)["id"].(float64))

	// 5. 参演人员签到与过程记录
	code, res = env.req(t, "POST", "/api/biz/safety/drills/"+strconv.Itoa(int(drillID))+"/checkin", map[string]any{
		"signIns": []map[string]any{
			{"name": "张厂长", "role": "总指挥", "team": "甲班"},
			{"name": "赵工", "role": "安全员", "team": "常日班"},
			{"name": "李工", "role": "设备抢修", "team": "甲班"},
		},
		"processLog": "14:00 集结完毕；14:05 启动备用泵组；14:20 完成挡水板安装。",
	})
	if code != 200 {
		t.Fatalf("checkin drill failed: %d %+v", code, res)
	}
	if int(res["data"].(map[string]any)["drill"].(map[string]any)["participants"].(float64)) != 3 {
		t.Fatalf("expected participants synced to 3, got %+v", res["data"])
	}

	// 6. 演练评估与评分闭环
	code, res = env.req(t, "POST", "/api/biz/safety/drills/"+strconv.Itoa(int(drillID))+"/evaluate", map[string]any{
		"scoreDetail": map[string]any{"responseTime": 23, "coordination": 22, "equipment": 24, "disposal": 22},
		"issues":      "备用电源切换耗时略长",
		"evalSummary": "整体响应迅速，需优化自备发电机合闸流程。",
	})
	if code != 200 {
		t.Fatalf("evaluate drill failed: %d %+v", code, res)
	}
	evalDrill := res["data"].(map[string]any)["drill"].(map[string]any)
	if evalDrill["status"] != "已完成" || evalDrill["score"].(float64) != 91 {
		t.Fatalf("unexpected evaluated drill: %+v", evalDrill)
	}

	// 7. 越权检查：切换到乙厂厂长不能删除甲厂预案或演练
	env.scope.PlantIDs = []uint{env.plantB.ID}
	code, _ = env.req(t, "DELETE", "/api/biz/safety/plans/"+strconv.Itoa(int(planID)), nil)
	if code != http.StatusNotFound {
		t.Fatalf("cross-plant plan delete should be blocked, got %d", code)
	}

	// 切回甲厂删除演练和预案
	env.scope.PlantIDs = []uint{env.plantA.ID}
	code, _ = env.req(t, "DELETE", "/api/biz/safety/drills/"+strconv.Itoa(int(drillID)), nil)
	if code != 200 {
		t.Fatalf("delete drill failed: %d", code)
	}
	code, _ = env.req(t, "DELETE", "/api/biz/safety/plans/"+strconv.Itoa(int(planID)), nil)
	if code != 200 {
		t.Fatalf("delete plan failed: %d", code)
	}

	// 8. 审计日志验证
	var auditCnt int64
	env.h.DB.Model(&BizAuditLog{}).Where("action IN ?", []string{"新增应急预案", "修订应急预案", "演练评估与评分"}).Count(&auditCnt)
	if auditCnt != 3 {
		t.Fatalf("expected 3 biz audit logs, got %d", auditCnt)
	}
}

func TestT29b6MaterialTransferDualConfirm(t *testing.T) {
	env := t29b6SetupEnv(t)

	// 1. 甲厂发起调拨单（先待调出）
	code, res := env.req(t, "POST", "/api/biz/material/transfers", map[string]any{
		"fromMaterialId": env.matA.ID,
		"toPlantId":      env.plantB.ID,
		"qty":            30,
		"reason":         "支援乙厂防汛应急抢险",
		"autoDispatch":   false,
	})
	if code != 200 {
		t.Fatalf("create transfer failed: %d %+v", code, res)
	}
	trID := uint(res["data"].(map[string]any)["id"].(float64))

	// 2. 甲厂确认调出 -> 库存扣减 30，状态变为 in_transit
	code, res = env.req(t, "POST", "/api/biz/material/transfers/"+strconv.Itoa(int(trID))+"/dispatch", map[string]any{
		"remark": "已装车发运",
	})
	if code != 200 {
		t.Fatalf("dispatch transfer failed: %d %+v", code, res)
	}
	if res["data"].(map[string]any)["status"] != "in_transit" {
		t.Fatalf("expected in_transit, got %+v", res["data"])
	}
	var srcMat BizMaterial
	env.h.DB.First(&srcMat, env.matA.ID)
	if srcMat.Stock != 70 {
		t.Fatalf("expected source stock 70, got %v", srcMat.Stock)
	}

	// 3. 甲厂不可替乙厂确认收货
	code, _ = env.req(t, "POST", "/api/biz/material/transfers/"+strconv.Itoa(int(trID))+"/receive", map[string]any{})
	if code != 403 {
		t.Fatalf("source plant should not confirm receive, got %d", code)
	}

	// 4. 切换到乙厂视角：列表可见且可确认收货入库（乙厂原无该物资档案，自动建档并入库 30）
	env.scope.PlantIDs = []uint{env.plantB.ID}
	env.scope.Org = model.Org{Base: model.Base{ID: 3}, Path: "/1/3/", Type: "plant"}
	env.scope.RootPath = "/1/3/"

	code, res = env.req(t, "POST", "/api/biz/material/transfers/"+strconv.Itoa(int(trID))+"/receive", map[string]any{
		"remark": "乙厂已清点入库",
	})
	if code != 200 {
		t.Fatalf("receive transfer failed: %d %+v", code, res)
	}
	trData := res["data"].(map[string]any)
	if trData["status"] != "received" {
		t.Fatalf("expected received, got %+v", trData)
	}
	var dstMat BizMaterial
	env.h.DB.Where("plant_id = ? AND code = ?", env.plantB.ID, env.matA.Code).First(&dstMat)
	if dstMat.ID == 0 || dstMat.Stock != 30 {
		t.Fatalf("expected target plant material created with stock 30, got %+v", dstMat)
	}

	// 5. 测试在途取消退库
	env.scope.PlantIDs = []uint{env.plantA.ID}
	env.scope.Org = model.Org{Base: model.Base{ID: 2}, Path: "/1/2/", Type: "plant"}
	env.scope.RootPath = "/1/2/"
	code, res = env.req(t, "POST", "/api/biz/material/transfers", map[string]any{
		"fromMaterialId": env.matA.ID,
		"toPlantId":      env.plantB.ID,
		"qty":            10,
		"reason":         "演练调拨测试",
		"autoDispatch":   true,
	})
	if code != 200 {
		t.Fatalf("autoDispatch transfer failed: %d %+v", code, res)
	}
	tr2ID := uint(res["data"].(map[string]any)["id"].(float64))
	env.h.DB.First(&srcMat, env.matA.ID)
	if srcMat.Stock != 60 {
		t.Fatalf("expected stock 60 after autoDispatch, got %v", srcMat.Stock)
	}
	code, res = env.req(t, "POST", "/api/biz/material/transfers/"+strconv.Itoa(int(tr2ID))+"/cancel", map[string]any{
		"reason": "现场险情解除无需调拨",
	})
	if code != 200 || res["data"].(map[string]any)["status"] != "cancelled" {
		t.Fatalf("cancel transfer failed: %d %+v", code, res)
	}
	env.h.DB.First(&srcMat, env.matA.ID)
	if srcMat.Stock != 70 {
		t.Fatalf("expected stock refunded to 70, got %v", srcMat.Stock)
	}
}

func TestT29b6EmergencyTeams(t *testing.T) {
	env := t29b6SetupEnv(t)

	// 1. 查询初始种子队伍（每厂 2 支 -> 甲厂可见 2 支）
	code, res := env.req(t, "GET", "/api/biz/assess/emergency-teams", nil)
	if code != 200 {
		t.Fatalf("list teams failed: %d %+v", code, res)
	}
	list := res["data"].(map[string]any)["list"].([]any)
	if len(list) != 2 {
		t.Fatalf("expected 2 seeded teams for plantA, got %d", len(list))
	}

	// 2. 新增应急队伍
	code, res = env.req(t, "POST", "/api/biz/assess/emergency-teams", map[string]any{
		"plantId":         env.plantA.ID,
		"name":            "水质应急监测小组",
		"specialty":       "水质应急",
		"leader":          "赵工",
		"leaderPhone":     "13900001111",
		"dutyPhone":       "0517-88990011",
		"dutyStatus":      "待命",
		"shiftWindow":     "24小时备勤",
		"baseLocation":    "化验楼一楼",
		"assemblyMinutes": 15,
		"members": []map[string]any{
			{"name": "赵工", "role": "队长", "post": "化验", "phone": "13900001111", "cert": "化学检验工"},
		},
		"equipment": []map[string]any{
			{"name": "便携式多参数水质仪", "spec": "HQ40d", "qty": 2, "unit": "台", "status": "完好"},
		},
	})
	if code != 200 {
		t.Fatalf("create team failed: %d %+v", code, res)
	}
	teamID := uint(res["data"].(map[string]any)["id"].(float64))

	// 3. 切换值守状态为「出动中」
	code, res = env.req(t, "POST", "/api/biz/assess/emergency-teams/"+strconv.Itoa(int(teamID))+"/duty", map[string]any{
		"dutyStatus":  "出动中",
		"shiftWindow": "应急拉动中",
	})
	if code != 200 || res["data"].(map[string]any)["dutyStatus"] != "出动中" {
		t.Fatalf("duty switch failed: %d %+v", code, res)
	}

	// 4. 越权检查：乙厂不能修改或删除甲厂队伍
	env.scope.PlantIDs = []uint{env.plantB.ID}
	code, _ = env.req(t, "DELETE", "/api/biz/assess/emergency-teams/"+strconv.Itoa(int(teamID)), nil)
	if code != http.StatusNotFound {
		t.Fatalf("cross-plant delete team should fail, got %d", code)
	}

	// 5. 权限不足检查：operator 无 assess 菜单权限
	env.scope.PlantIDs = []uint{env.plantA.ID}
	env.scope.Role = "operator"
	code, _ = env.req(t, "GET", "/api/biz/assess/emergency-teams", nil)
	if code != http.StatusForbidden {
		t.Fatalf("operator should get 403 on assess menu, got %d", code)
	}
}
