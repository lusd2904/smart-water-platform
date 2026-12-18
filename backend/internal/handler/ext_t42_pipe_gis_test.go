package handler

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t42PipeTestEnv(t *testing.T) (*H, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t42pipe_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
		&SupPipe{}, &T42PipeGisBatch{}, &T42PipeGisProfile{},
	)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "姑苏供水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "外区供水厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "姑苏供水厂", ShortName: "姑苏厂", Capacity: 20},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "外区供水厂", ShortName: "外区厂", Capacity: 15},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "厂长", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "gusu", Name: "姑苏厂长", RoleID: 1, OrgID: 2})

	h := &H{DB: db}
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   10,
			Role:     "plant_mgr",
			Org:      orgs[1],
			RootPath: "/1/2/",
			PlantIDs: []uint{1},
		})
		c.Next()
	})
	h.registerT42PipeGis(api)
	return h, r
}

func t42PipeDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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
		t.Fatalf("%s %s 非法 JSON 响应 (%d): %s", method, url, w.Code, w.Body.String())
	}
	return w.Code, out
}

func TestT42PipeCsvSoftDeleteWktAndStats(t *testing.T) {
	_, r := t42PipeTestEnv(t)

	// 乱序表头 + RFC 4180 引号 + deleted=1 软删行 + 有效行（含共享节点与 WKT LINESTRING）
	csvText := strings.Join([]string{
		`"line_code","deleted","ds","line_texture","lay_way","line_length","start_point","end_point","start_well_deep","end_well_deep","location"`,
		`"CFX-DEL-01","1","200","1","2","120.5","N-DEL-1","N-DEL-2","0.60","0.60","LINESTRING(117.010000 32.010000, 117.020000 32.020000)"`,
		`"CFX-DEL-02","1","110","11","2","80.0","N-DEL-2","N-DEL-3","0.80","0.80","LINESTRING(117.020000 32.020000, 117.030000 32.030000)"`,
		`"CFX-ACT-01","0","110","1","2","150.0","N-A","N-B","0.50","0.70","LINESTRING(117.088000 32.085000, 117.090000 32.086000)"`,
		`"CFX-ACT-02","0","200","11","2","250.0","N-B","N-C","0.90","1.50","LINESTRING(117.090000 32.086000, 117.110000 32.100000)"`,
		`"CFX-ACT-03","0","600","6","3","600.0","N-C","N-D","0.70","1.60","LINESTRING(117.110000 32.100000, 117.150000 32.120000)"`,
	}, "\r\n")

	code, res := t42PipeDoJSON(t, r, http.MethodPost, "/api/biz/t42-pipe-gis/inspect-csv", map[string]any{
		"sourceName":  "changfeng_sample.csv",
		"csvContent":  csvText,
		"importToMap": false,
	})
	if code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d: %v", code, res)
	}
	data := res["data"].(map[string]any)
	batch := data["batch"].(map[string]any)

	if int(batch["totalRows"].(float64)) != 5 {
		t.Fatalf("totalRows 期望 5，实际 %v", batch["totalRows"])
	}
	if int(batch["deletedRows"].(float64)) != 2 {
		t.Fatalf("deletedRows 期望 2，实际 %v", batch["deletedRows"])
	}
	if int(batch["activeRows"].(float64)) != 3 {
		t.Fatalf("activeRows 期望 3，实际 %v", batch["activeRows"])
	}
	// 有效节点为 N-A, N-B, N-C, N-D 共 4 个（软删行节点不计入）
	if int(batch["uniqueNodeCount"].(float64)) != 4 {
		t.Fatalf("uniqueNodeCount 期望 4，实际 %v", batch["uniqueNodeCount"])
	}
	// 总长 = (150 + 250 + 600)m = 1.0 km
	if math.Abs(batch["totalLengthKm"].(float64)-1.0) > 1e-3 {
		t.Fatalf("totalLengthKm 期望 1.0，实际 %v", batch["totalLengthKm"])
	}
	// 有效埋深集合：[0.50, 0.70, 0.70, 0.90, 1.50, 1.60] -> P50=(0.70+0.90)/2=0.80, P90=1.55
	if math.Abs(batch["depthP50M"].(float64)-0.80) > 0.01 {
		t.Fatalf("depthP50M 期望 0.80，实际 %v", batch["depthP50M"])
	}
	if math.Abs(batch["depthP90M"].(float64)-1.55) > 0.01 {
		t.Fatalf("depthP90M 期望 1.55，实际 %v", batch["depthP90M"])
	}
	// WKT 空间包络仅取有效行：Lon 117.088~117.150, Lat 32.085~32.120（不含 deleted=1 的 117.01）
	if math.Abs(batch["lonMin"].(float64)-117.088) > 1e-4 || math.Abs(batch["lonMax"].(float64)-117.150) > 1e-4 {
		t.Fatalf("Lon 包络异常: min=%v max=%v", batch["lonMin"], batch["lonMax"])
	}
	if batch["inSuzhouBbox"].(bool) {
		t.Fatalf("长丰坐标不应判定为苏州包络")
	}

	var dnMap map[string]int
	if err := json.Unmarshal([]byte(batch["dnDistJson"].(string)), &dnMap); err != nil {
		t.Fatal(err)
	}
	if dnMap["DN110"] != 1 || dnMap["DN200"] != 1 || dnMap["DN600"] != 1 {
		t.Fatalf("DN 分布异常: %+v", dnMap)
	}

	var matMap map[string]int
	if err := json.Unmarshal([]byte(batch["materialDistJson"].(string)), &matMap); err != nil {
		t.Fatal(err)
	}
	if matMap["PE管"] != 1 || matMap["球墨铸铁管"] != 1 || matMap["钢管"] != 1 {
		t.Fatalf("材质分布异常: %+v", matMap)
	}
}

func TestT42PipeCrossProvinceAntiPollutionGate(t *testing.T) {
	h, r := t42PipeTestEnv(t)

	// 预先放一条苏州 sup_pipes，用于确认拦截时绝不被污染
	origPipe := SupPipe{
		SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"},
		Code:      "SZ-KEEP-01",
		Name:      "姑苏保留干管",
		Diameter:  600,
		IsTrunk:   true,
		LengthM:   420,
		Material:  "球墨铸铁",
		BuiltYear: 2018,
		FromNode:  "姑苏水厂",
		ToNode:    "古城DMA",
		PathJSON:  "[[120.610,31.300],[120.625,31.312]]",
	}
	if err := h.DB.Create(&origPipe).Error; err != nil {
		t.Fatal(err)
	}

	changfengCSV := strings.Join([]string{
		`deleted,ds,line_texture,lay_way,line_length,start_point,end_point,start_well_deep,end_well_deep,location`,
		`0,200,1,2,45.2,CF-1,CF-2,0.70,0.75,"LINESTRING(117.088032 32.085589, 117.089100 32.086100)"`,
	}, "\n")

	// 1. 外地坐标传 importToMap: true -> 必须返回 HTTP 400 硬拦截
	code, res := t42PipeDoJSON(t, r, http.MethodPost, "/api/biz/t42-pipe-gis/inspect-csv", map[string]any{
		"sourceName":  "changfeng_illegal_import.csv",
		"csvContent":  changfengCSV,
		"importToMap": true,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("跨省坐标尝试导入现网地图应返回 400，实际=%d body=%v", code, res)
	}
	msg, _ := res["msg"].(string)
	if !strings.Contains(msg, "坐标不在苏州服务范围") {
		t.Fatalf("拦截提示信息不符合预期: %v", res)
	}

	// 确认 sup_pipes 未受任何污染
	var checkPipe SupPipe
	if err := h.DB.First(&checkPipe, origPipe.ID).Error; err != nil {
		t.Fatal(err)
	}
	if checkPipe.PathJSON != origPipe.PathJSON || checkPipe.FromNode != origPipe.FromNode || checkPipe.ToNode != origPipe.ToNode {
		t.Fatalf("现有 sup_pipes 被异常改写: %+v", checkPipe)
	}

	// 确认有 blocked 审计批次留痕
	var blockedCnt int64
	h.DB.Model(&T42PipeGisBatch{}).Where("mode = ?", "blocked").Count(&blockedCnt)
	if blockedCnt != 1 {
		t.Fatalf("应记录 1 条 blocked 拦截审计批次，实际=%d", blockedCnt)
	}

	// 2. 外地坐标传 importToMap: false -> 正常入库质检对比批次
	code, res = t42PipeDoJSON(t, r, http.MethodPost, "/api/biz/t42-pipe-gis/inspect-csv", map[string]any{
		"sourceName":  "changfeng_audit_only.csv",
		"csvContent":  changfengCSV,
		"importToMap": false,
	})
	if code != http.StatusOK {
		t.Fatalf("只读质检模式应返回 200，实际=%d body=%v", code, res)
	}
	batch := res["data"].(map[string]any)["batch"].(map[string]any)
	if batch["mode"] != "audit" || batch["inSuzhouBbox"].(bool) {
		t.Fatalf("质检批次状态异常: %+v", batch)
	}

	// 3. 苏州本地坐标传 importToMap: true -> 通过包络校验
	suzhouCSV := strings.Join([]string{
		`deleted,ds,line_texture,lay_way,line_length,start_point,end_point,start_well_deep,end_well_deep,location`,
		`0,300,11,2,180.0,SZ-1,SZ-2,0.85,0.95,"LINESTRING(120.618000 31.305000, 120.622000 31.308000)"`,
	}, "\n")
	code, res = t42PipeDoJSON(t, r, http.MethodPost, "/api/biz/t42-pipe-gis/inspect-csv", map[string]any{
		"sourceName":  "suzhou_local.csv",
		"csvContent":  suzhouCSV,
		"importToMap": true,
	})
	if code != http.StatusOK {
		t.Fatalf("苏州本地坐标应通过校验，实际=%d body=%v", code, res)
	}
	szBatch := res["data"].(map[string]any)["batch"].(map[string]any)
	if !szBatch["inSuzhouBbox"].(bool) {
		t.Fatalf("苏州坐标应标记 inSuzhouBbox=true")
	}

	// 4. 查询批次列表，确认 blocked 与 audit 均已归档
	code, batchRes := t42PipeDoJSON(t, r, http.MethodGet, "/api/biz/t42-pipe-gis/batches", nil)
	if code != http.StatusOK {
		t.Fatalf("获取批次列表失败: %d %v", code, batchRes)
	}
	batches := batchRes["data"].(map[string]any)["list"].([]any)
	if len(batches) != 3 {
		t.Fatalf("期望 3 条质检批次（1 blocked + 2 audit），实际=%d", len(batches))
	}
}

func TestT42PipeProfileDispatchWorkOrderAndDedup(t *testing.T) {
	h, r := t42PipeTestEnv(t)

	prof := T42PipeGisProfile{
		PipeID:          101,
		PipeCode:        "GSG-OLD-101",
		PipeName:        "人民路DN400老旧球墨铸铁干管",
		PlantID:         1,
		Diameter:        400,
		Material:        "球墨铸铁",
		BuiltYear:       2005,
		LayWay:          "直埋",
		BurialDepthM:    0.62,
		LengthM:         380,
		PressZone:       "高压区",
		IsOldPipe:       true,
		HealthRiskScore: 86.5,
		RenovateAdvice:  "老旧高风险管段：建议开展非开挖内衬修复",
	}
	if err := h.DB.Create(&prof).Error; err != nil {
		t.Fatal(err)
	}
	otherProf := T42PipeGisProfile{
		PipeID:          102,
		PipeCode:        "GSG-OTHER-102",
		PipeName:        "外区管段",
		PlantID:         2,
		Diameter:        200,
		Material:        "PE100",
		BuiltYear:       2021,
		LayWay:          "直埋",
		BurialDepthM:    0.72,
		HealthRiskScore: 26.0,
	}
	if err := h.DB.Create(&otherProf).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 列表与越权过滤检查
	code, listRes := t42PipeDoJSON(t, r, http.MethodGet, "/api/biz/t42-pipe-gis/profiles", nil)
	if code != http.StatusOK {
		t.Fatalf("获取画像列表失败: %d %v", code, listRes)
	}
	list := listRes["data"].(map[string]any)["list"].([]any)
	if len(list) != 1 {
		t.Fatalf("植物权限隔离期望仅返回 1 条，实际=%d", len(list))
	}

	code, _ = t42PipeDoJSON(t, r, http.MethodGet, "/api/biz/t42-pipe-gis/profiles?plantId=2", nil)
	if code != http.StatusForbidden {
		t.Fatalf("查询未授权厂站应返回 403，实际=%d", code)
	}

	// 1.5 PUT 更新画像埋深与敷设方式
	putURL := "/api/biz/t42-pipe-gis/profiles/" + t42PipeUintStr(prof.ID)
	code, putRes := t42PipeDoJSON(t, r, http.MethodPut, putURL, map[string]any{
		"layWay":         "顶管",
		"burialDepthM":   1.45,
		"renovateAdvice": "顶管段增加沉降监测与非开挖内衬评估",
	})
	if code != http.StatusOK {
		t.Fatalf("更新管道画像失败: %d %v", code, putRes)
	}

	// 2. 一键派发改造工单
	dispatchURL := "/api/biz/t42-pipe-gis/profiles/" + t42PipeUintStr(prof.ID) + "/to-wo"
	code, woRes := t42PipeDoJSON(t, r, http.MethodPost, dispatchURL, map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("派发改造工单失败: %d %v", code, woRes)
	}
	woData := woRes["data"].(map[string]any)
	wo := woData["workOrder"].(map[string]any)
	if wo["type"] != "维修" {
		t.Fatalf("改造工单 type 期望 维修，实际 %v", wo["type"])
	}
	content, _ := wo["content"].(string)
	if !strings.Contains(content, "DN400") || !strings.Contains(content, "球墨铸铁") || !strings.Contains(content, "2005") {
		t.Fatalf("改造工单正文缺少管径/材质/年代要素: %s", content)
	}

	// 3. 重复派单防重硬门禁 -> HTTP 400
	code, dupRes := t42PipeDoJSON(t, r, http.MethodPost, dispatchURL, map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("重复派单应返回 400，实际=%d %v", code, dupRes)
	}

	// 校验数据库 WorkOrder 与 Profile 回写一致
	var woCnt int64
	h.DB.Model(&model.WorkOrder{}).Count(&woCnt)
	if woCnt != 1 {
		t.Fatalf("应仅生成 1 条 WorkOrder，实际=%d", woCnt)
	}
}

func t42PipeUintStr(id uint) string {
	b, _ := json.Marshal(id)
	return string(b)
}

func TestT42PipePolishDemoDataGuardPreserveTopoAndIdempotent(t *testing.T) {
	// 1. 空库（无 plants 与 sup_pipes 表）守卫：静默返回 nil 且不建表
	emptyDB, err := gorm.Open(sqlite.Open("file:t42pipe_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT42PipeGisDemoData(emptyDB); err != nil {
		t.Fatalf("空库守卫失败: %v", err)
	}
	if emptyDB.Migrator().HasTable(&T42PipeGisBatch{}) || emptyDB.Migrator().HasTable(&T42PipeGisProfile{}) {
		t.Fatal("空库调用 PolishT42PipeGisDemoData 不应建表")
	}

	// 2. 有表但 plants 为 0 时亦不建表
	zeroPlantDB, err := gorm.Open(sqlite.Open("file:t42pipe_zero_plants?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := zeroPlantDB.AutoMigrate(&model.Plant{}, &SupPipe{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT42PipeGisDemoData(zeroPlantDB); err != nil {
		t.Fatalf("零厂站守卫失败: %v", err)
	}
	if zeroPlantDB.Migrator().HasTable(&T42PipeGisBatch{}) || zeroPlantDB.Migrator().HasTable(&T42PipeGisProfile{}) {
		t.Fatal("plants 为 0 时不应建表")
	}

	// 3. 完整库校准：补齐空材质、拆分单一 2018 年代、严禁改动坐标拓扑、100% 幂等
	db, err := gorm.Open(sqlite.Open("file:t42pipe_polish?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Plant{}, &SupPipe{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "姑苏供水厂"}).Error; err != nil {
		t.Fatal(err)
	}

	seedPipes := []SupPipe{
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/"}, Code: "GSG-001", Name: "干管1", SupPlantID: 1, Diameter: 800, IsTrunk: true, LengthM: 1200, Material: "", BuiltYear: 2018, PressZone: "高压区", FromNode: "水厂A", ToNode: "节点B", PathJSON: "[[120.61,31.30],[120.62,31.31]]"},
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/"}, Code: "GSG-002", Name: "干管2", SupPlantID: 1, Diameter: 600, IsTrunk: true, LengthM: 900, Material: "", BuiltYear: 2018, PressZone: "中压区", FromNode: "节点B", ToNode: "节点C", PathJSON: "[[120.62,31.31],[120.63,31.32]]"},
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/"}, Code: "GSG-003", Name: "支管3", SupPlantID: 1, Diameter: 200, IsTrunk: false, LengthM: 350, Material: "", BuiltYear: 2018, PressZone: "低压区", FromNode: "节点C", ToNode: "泵房D", PathJSON: "[[120.63,31.32],[120.64,31.33]]"},
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/"}, Code: "GSG-004", Name: "支管4", SupPlantID: 1, Diameter: 150, IsTrunk: false, LengthM: 210, Material: "PE100", BuiltYear: 2018, PressZone: "低压区", FromNode: "泵房D", ToNode: "小区E", PathJSON: "[[120.64,31.33],[120.65,31.34]]"},
		{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/"}, Code: "GSG-005", Name: "环管5", SupPlantID: 1, Diameter: 400, IsTrunk: true, LengthM: 680, Material: "球墨铸铁", BuiltYear: 2018, PressZone: "中压区", FromNode: "节点C", ToNode: "水厂A", PathJSON: "[[120.63,31.32],[120.61,31.30]]"},
	}
	for _, p := range seedPipes {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := PolishT42PipeGisDemoData(db); err != nil {
		t.Fatalf("第一次校准失败: %v", err)
	}

	var afterPipes []SupPipe
	db.Order("id asc").Find(&afterPipes)
	yearSet := map[int]bool{}
	for i, p := range afterPipes {
		if p.PathJSON != seedPipes[i].PathJSON || p.FromNode != seedPipes[i].FromNode || p.ToNode != seedPipes[i].ToNode {
			t.Fatalf("禁止修改 sup_pipes 坐标或拓扑: before=%+v after=%+v", seedPipes[i], p)
		}
		if strings.TrimSpace(p.Material) == "" {
			t.Fatalf("空材质未补齐: %+v", p)
		}
		yearSet[p.BuiltYear] = true
	}
	if len(yearSet) <= 1 {
		t.Fatalf("单一 2018 年份应校准为多年代分布，实际=%v", yearSet)
	}

	var profCnt, benchCnt int64
	db.Model(&T42PipeGisProfile{}).Count(&profCnt)
	db.Model(&T42PipeGisBatch{}).Where("mode = ?", "benchmark").Count(&benchCnt)
	if int(profCnt) != len(seedPipes) {
		t.Fatalf("应幂等生成 %d 条画像，实际=%d", len(seedPipes), profCnt)
	}
	if benchCnt != 1 {
		t.Fatalf("应预置 1 条标杆基线对照批次，实际=%d", benchCnt)
	}

	// 二次执行验证幂等性
	if err := PolishT42PipeGisDemoData(db); err != nil {
		t.Fatalf("第二次校准失败: %v", err)
	}
	var profCnt2, benchCnt2 int64
	db.Model(&T42PipeGisProfile{}).Count(&profCnt2)
	db.Model(&T42PipeGisBatch{}).Count(&benchCnt2)
	if profCnt2 != profCnt || benchCnt2 != benchCnt {
		t.Fatalf("二次执行不幂等: prof %d->%d, batch %d->%d", profCnt, profCnt2, benchCnt, benchCnt2)
	}
	var rerunPipes []SupPipe
	db.Order("id asc").Find(&rerunPipes)
	for i := range afterPipes {
		if rerunPipes[i].Material != afterPipes[i].Material || rerunPipes[i].BuiltYear != afterPipes[i].BuiltYear || rerunPipes[i].PathJSON != afterPipes[i].PathJSON {
			t.Fatalf("二次执行修改了既有 sup_pipes: before=%+v after=%+v", afterPipes[i], rerunPipes[i])
		}
	}
}
