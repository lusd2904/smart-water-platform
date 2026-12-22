package dataexport

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var testDBSeq atomic.Uint64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	name := strings.ReplaceAll(t.Name(), "/", "_")
	dsn := fmt.Sprintf("file:dataexport_%s_%d?mode=memory&cache=shared", name, testDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, e := db.DB(); e == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func newRouter(db *gorm.DB, getScope func() *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if sc := getScope(); sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(r.Group(""), db)
	return r
}

func seedDataset(t *testing.T, db *gorm.DB, plantID uint, code, domain, secLevel string, maxRows int, reqWM bool) ExportDataset {
	t.Helper()
	ds := ExportDataset{
		PlantID:          plantID,
		DatasetCode:      code,
		DatasetName:      "数据集-" + code,
		DomainName:       domain,
		SecLevel:         secLevel,
		MaxRowsPerExport: maxRows,
		RequireWatermark: reqWM,
		Creator:          "资产管理员甲",
		CreatorUserID:    101,
	}
	if err := CreateDataset(db, &ds, []uint{plantID}); err != nil {
		t.Fatalf("CreateDataset failed: %v", err)
	}
	return ds
}

func TestPlantScopeEmptyListAndEmptyPlantIDsWrite403(t *testing.T) {
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "op11", Name: "操作员甲"})
	db.Create(&model.User{Base: model.Base{ID: 12}, Username: "op12", Name: "审批员乙"})

	var currentScope *mw.Scope
	r := newRouter(db, func() *mw.Scope { return currentScope })

	// 1. 无数据时 4 个列表接口均返回空切片 [] 而非 null
	currentScope = &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}}
	for _, ep := range []string{"/datasets", "/orders", "/incidents", "/unfreezes"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, ep, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", ep, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"list":[]`) || strings.Contains(w.Body.String(), `"list":null`) {
			t.Fatalf("%s must return empty slice [], got: %s", ep, w.Body.String())
		}
	}

	ds1 := seedDataset(t, db, 1, "DS-P1", DomainSCADA, SecLevelCore, 10000, true)
	_ = seedDataset(t, db, 2, "DS-P2", DomainMarketing, SecLevelImportant, 10000, true)

	expStr := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	dsPayload := fmt.Sprintf(`{"plantId":1,"datasetCode":"DS-DENY","domainName":"%s","secLevel":"%s","maxRowsPerExport":1000}`, DomainSCADA, SecLevelCore)
	ordPayload := fmt.Sprintf(`{"plantId":1,"orderNo":"ORD-DENY","datasetId":%d,"targetOrg":"市水务局","rowCount":100,"maskVerified":true,"watermarkCode":"WM-1","maxDownloads":2,"expireAt":"%s"}`, ds1.ID, expStr)
	incPayload := fmt.Sprintf(`{"plantId":1,"incidentNo":"INC-DENY","datasetId":%d,"severity":"%s","evidenceDesc":"水印溯源证据"}`, ds1.ID, SeverityMinor)
	unfPayload := fmt.Sprintf(`{"plantId":1,"reqNo":"UNF-DENY","datasetId":%d,"auditNote":"整改说明"}`, ds1.ID)

	// 2. 缺失 scope / 空 PlantIDs 写入一律 403；PUT 入口在空 PlantIDs 且 uid==0 时也优先返 403
	cases := []struct {
		name   string
		method string
		url    string
		body   string
		scope  *mw.Scope
		want   int
	}{
		{"缺失scope读403", http.MethodGet, "/datasets", "", nil, http.StatusForbidden},
		{"缺失scope写数据集403", http.MethodPost, "/datasets", dsPayload, nil, http.StatusForbidden},
		{"空PlantIDs写数据集403", http.MethodPost, "/datasets", dsPayload, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"nilPlantIDs写数据集403", http.MethodPost, "/datasets", dsPayload, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: nil}, http.StatusForbidden},
		{"空PlantIDs写导出单403", http.MethodPost, "/orders", ordPayload, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs写外泄事件403", http.MethodPost, "/incidents", incPayload, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs写解封单403", http.MethodPost, "/unfreezes", unfPayload, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs核准导出优先403即使uid为0", http.MethodPut, "/orders/1/approve", `{}`, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs驳回导出优先403即使uid为0", http.MethodPut, "/orders/1/reject", `{}`, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs下载核销优先403即使uid为0", http.MethodPut, "/orders/1/download", `{}`, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs闭环外泄优先403即使uid为0", http.MethodPut, "/incidents/1/close", `{}`, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs核准解封优先403即使uid为0", http.MethodPut, "/unfreezes/1/approve", `{}`, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs驳回解封优先403即使uid为0", http.MethodPut, "/unfreezes/1/reject", `{}`, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs显式查plantId403", http.MethodGet, "/datasets?plantId=1", "", &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"跨厂查询403", http.MethodGet, "/datasets?plantId=2", "", &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}}, http.StatusForbidden},
		{"跨厂写数据集403", http.MethodPost, "/datasets", strings.Replace(dsPayload, `"plantId":1`, `"plantId":2`, 1), &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}}, http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			currentScope = tc.scope
			w := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.url, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tc.want, w.Body.String())
			}
		})
	}

	// 3. 非 admin 空 PlantIDs 列表查询返回 200 空切片且不泄露数据
	for _, sc := range []*mw.Scope{
		{UserID: 11, Role: "operator", PlantIDs: []uint{}},
		{UserID: 11, Role: "operator", PlantIDs: nil},
	} {
		currentScope = sc
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/datasets", nil))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"list":[]`) || strings.Contains(w.Body.String(), "DS-P1") {
			t.Fatalf("empty scope query failed: status=%d body=%s", w.Code, w.Body.String())
		}
	}

	// 4. 跨厂外键引用拦截（厂站 2 不能引用厂站 1 的 datasetId）
	now := time.Now().UTC()
	exp := now.Add(12 * time.Hour)
	if err := CreateOrder(db, &ExportOrder{
		PlantID: 2, OrderNo: "ORD-CROSS", DatasetID: ds1.ID, TargetOrg: "跨厂单位", RowCount: 10,
		MaskVerified: true, WatermarkCode: "WM-X", MaxDownloads: 2, ExpireAt: &exp,
		Creator: "操作员", CreatorUserID: 11,
	}, []uint{2}, now); err == nil {
		t.Fatal("cross-plant export order must fail")
	}
	if err := CreateIncident(db, &LeakIncident{
		PlantID: 2, IncidentNo: "INC-CROSS", DatasetID: ds1.ID, Severity: SeverityMajor, EvidenceDesc: "跨厂外泄",
		Reporter: "溯源员", ReporterUserID: 11,
	}, []uint{2}, now); err == nil {
		t.Fatal("cross-plant leak incident must fail")
	}
	if err := CreateUnfreezeReq(db, &DatasetUnfreezeReq{
		PlantID: 2, ReqNo: "UNF-CROSS", DatasetID: ds1.ID, AuditNote: "跨厂解封",
		Creator: "专员", CreatorUserID: 11,
	}, []uint{2}); err == nil {
		t.Fatal("cross-plant unfreeze req must fail")
	}
	if httputil.ContainsPlant(nil, 1) {
		t.Fatal("empty plant scope must deny")
	}
}

func TestPutWriteReadbackIgnoresInvalidPlantIdQuery(t *testing.T) {
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 21}, Username: "u21", Name: "发起人甲"})
	db.Create(&model.User{Base: model.Base{ID: 22}, Username: "u22", Name: "审批人乙"})
	db.Create(&model.User{Base: model.Base{ID: 23}, Username: "u23", Name: "三方解封审批人丙"})

	var currentScope *mw.Scope
	r := newRouter(db, func() *mw.Scope { return currentScope })
	now := time.Now().UTC()
	exp := now.Add(24 * time.Hour)

	ds := seedDataset(t, db, 1, "DS-RB-1", DomainSCADA, SecLevelCore, 5000, true)

	// 1. PUT /orders/:id/approve?plantId=abc
	ordApp := ExportOrder{
		PlantID: 1, OrderNo: "ORD-RB-APP", DatasetID: ds.ID, TargetOrg: "市水务局", RowCount: 500,
		MaskVerified: true, WatermarkCode: "WM-RB-1", MaxDownloads: 2, ExpireAt: &exp,
		Creator: "发起人甲", CreatorUserID: 21,
	}
	if err := CreateOrder(db, &ordApp, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	currentScope = &mw.Scope{UserID: 22, Role: "operator", PlantIDs: []uint{1}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/orders/%d/approve?plantId=abc", ordApp.ID), strings.NewReader(`{"reviewNote":"核准通过"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), OrderStatusApproved) {
		t.Fatalf("approve order with ?plantId=abc failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 2. PUT /orders/:id/download?plantId=abc
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/orders/%d/download?plantId=abc", ordApp.ID), nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"usedDownloads":1`) {
		t.Fatalf("download order with ?plantId=abc failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 3. PUT /orders/:id/reject?plantId=abc
	ordRej := ExportOrder{
		PlantID: 1, OrderNo: "ORD-RB-REJ", DatasetID: ds.ID, TargetOrg: "市水务局", RowCount: 500,
		MaskVerified: true, WatermarkCode: "WM-RB-2", MaxDownloads: 2, ExpireAt: &exp,
		Creator: "发起人甲", CreatorUserID: 21,
	}
	if err := CreateOrder(db, &ordRej, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/orders/%d/reject?plantId=abc", ordRej.ID), strings.NewReader(`{"reviewNote":"字段过多"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), OrderStatusRejected) {
		t.Fatalf("reject order with ?plantId=abc failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 4. 严重外泄熔断 -> PUT /incidents/:id/close?plantId=abc
	inc := LeakIncident{
		PlantID: 1, IncidentNo: "INC-RB-1", DatasetID: ds.ID, OrderID: ordApp.ID, Severity: SeverityMajor,
		EvidenceDesc: "水印外泄溯源证据", Reporter: "发起人甲", ReporterUserID: 21,
	}
	if err := CreateIncident(db, &inc, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/incidents/%d/close?plantId=abc", inc.ID), strings.NewReader(`{"closeNote":"已溯源核销"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), IncidentStatusClosed) {
		t.Fatalf("close incident with ?plantId=abc failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 5. PUT /unfreezes/:id/reject?plantId=abc
	unfRej := DatasetUnfreezeReq{
		PlantID: 1, ReqNo: "UNF-RB-REJ", DatasetID: ds.ID, AuditNote: "初次整改",
		Creator: "审批人乙", CreatorUserID: 22,
	}
	if err := CreateUnfreezeReq(db, &unfRej, []uint{1}); err != nil {
		t.Fatal(err)
	}
	currentScope = &mw.Scope{UserID: 23, Role: "operator", PlantIDs: []uint{1}}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/unfreezes/%d/reject?plantId=abc", unfRej.ID), strings.NewReader(`{"reviewNote":"补充复检材料"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), UnfreezeStatusRejected) {
		t.Fatalf("reject unfreeze with ?plantId=abc failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 6. PUT /unfreezes/:id/approve?plantId=abc（由三方 23 核准，既不同于申请人 22 也不同于熔断人 21）
	unfApp := DatasetUnfreezeReq{
		PlantID: 1, ReqNo: "UNF-RB-APP", DatasetID: ds.ID, AuditNote: "已完成脱敏整改复检",
		Creator: "审批人乙", CreatorUserID: 22,
	}
	if err := CreateUnfreezeReq(db, &unfApp, []uint{1}); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/unfreezes/%d/approve?plantId=abc", unfApp.ID), strings.NewReader(`{"reviewNote":"三方核准解封"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), UnfreezeStatusApproved) {
		t.Fatalf("approve unfreeze with ?plantId=abc failed: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestImportantCoreWatermarkGateRowCapAndDTOForgery(t *testing.T) {
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 31}, Username: "u31", Name: "真实建档人"})
	sc := &mw.Scope{UserID: 31, Role: "operator", PlantIDs: []uint{1}}
	r := newRouter(db, func() *mw.Scope { return sc })
	now := time.Now().UTC()
	exp := now.Add(24 * time.Hour)

	// 1. 通过 HTTP 创建重要/核心级数据集，客户端伪造 requireWatermark=false 及受控字段，服务端必须强制置 requireWatermark=true 并忽略伪造字段
	for i, lvl := range []string{SecLevelImportant, SecLevelCore} {
		code := fmt.Sprintf("DS-FORCE-WM-%d", i)
		body, _ := json.Marshal(map[string]any{
			"plantId":          1,
			"datasetCode":      code,
			"domainName":       DomainFinance,
			"secLevel":         lvl,
			"maxRowsPerExport": 500,
			"requireWatermark": false, // 服务端必须强制覆盖为 true
			"status":           DatasetStatusFrozen,
			"creator":          "伪造人",
			"creatorUserId":    999,
		})
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/datasets", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("create %s dataset failed: %d %s", lvl, w.Code, w.Body.String())
		}
		var saved ExportDataset
		db.Where("dataset_code = ?", code).First(&saved)
		if !saved.RequireWatermark {
			t.Fatalf("%s dataset must force require_watermark=true", lvl)
		}
		if saved.Status != DatasetStatusOpen || saved.Creator != "真实建档人" || saved.CreatorUserID != 31 {
			t.Fatalf("forged fields were not ignored: %+v", saved)
		}
	}

	// 2. maxRowsPerExport < 1 拦截
	if err := CreateDataset(db, &ExportDataset{
		PlantID: 1, DatasetCode: "DS-BAD-ROW", DomainName: DomainSCADA, SecLevel: SecLevelNormal,
		MaxRowsPerExport: 0, Creator: "人", CreatorUserID: 31,
	}, []uint{1}); err == nil {
		t.Fatal("maxRowsPerExport=0 must fail")
	}

	// 3. 超单次行数上限拦截、maxDownloads 越界拦截、expireAt <= now 拦截
	var dsImp ExportDataset
	db.Where("dataset_code = ?", "DS-FORCE-WM-0").First(&dsImp)

	if err := CreateOrder(db, &ExportOrder{
		PlantID: 1, OrderNo: "ORD-OVER-ROWS", DatasetID: dsImp.ID, TargetOrg: "某局",
		RowCount: 501, MaskVerified: true, WatermarkCode: "WM-OK", MaxDownloads: 2, ExpireAt: &exp,
		Creator: "申请人", CreatorUserID: 31,
	}, []uint{1}, now); err == nil {
		t.Fatal("rowCount > maxRowsPerExport must fail")
	}
	if err := CreateOrder(db, &ExportOrder{
		PlantID: 1, OrderNo: "ORD-ZERO-ROWS", DatasetID: dsImp.ID, TargetOrg: "某局",
		RowCount: 0, MaskVerified: true, WatermarkCode: "WM-OK", MaxDownloads: 2, ExpireAt: &exp,
		Creator: "申请人", CreatorUserID: 31,
	}, []uint{1}, now); err == nil {
		t.Fatal("rowCount=0 must fail")
	}
	for _, badDl := range []int{0, 6} {
		if err := CreateOrder(db, &ExportOrder{
			PlantID: 1, OrderNo: fmt.Sprintf("ORD-BAD-DL-%d", badDl), DatasetID: dsImp.ID, TargetOrg: "某局",
			RowCount: 100, MaskVerified: true, WatermarkCode: "WM-OK", MaxDownloads: badDl, ExpireAt: &exp,
			Creator: "申请人", CreatorUserID: 31,
		}, []uint{1}, now); err == nil {
			t.Fatalf("maxDownloads=%d must fail", badDl)
		}
	}
	past := now.Add(-time.Minute)
	if err := CreateOrder(db, &ExportOrder{
		PlantID: 1, OrderNo: "ORD-EXPIRED", DatasetID: dsImp.ID, TargetOrg: "某局",
		RowCount: 100, MaskVerified: true, WatermarkCode: "WM-OK", MaxDownloads: 2, ExpireAt: &past,
		Creator: "申请人", CreatorUserID: 31,
	}, []uint{1}, now); err == nil {
		t.Fatal("expireAt <= now must fail")
	}

	// 4. 重要/核心级导出单：未脱敏核验或水印码为空白时，核准必须拦截；两者同时满足方可核准
	ordNoMask := ExportOrder{
		PlantID: 1, OrderNo: "ORD-NO-MASK", DatasetID: dsImp.ID, TargetOrg: "某局",
		RowCount: 200, MaskVerified: false, WatermarkCode: "WM-123", MaxDownloads: 2, ExpireAt: &exp,
		Creator: "申请人", CreatorUserID: 31,
	}
	if err := CreateOrder(db, &ordNoMask, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveOrder(db, ordNoMask.ID, []uint{1}, "审批人", 32, "审", now); err == nil {
		t.Fatal("approve order with maskVerified=false on watermark-required dataset must fail")
	}

	ordBlankWM := ExportOrder{
		PlantID: 1, OrderNo: "ORD-BLANK-WM", DatasetID: dsImp.ID, TargetOrg: "某局",
		RowCount: 200, MaskVerified: true, WatermarkCode: "   ", MaxDownloads: 2, ExpireAt: &exp,
		Creator: "申请人", CreatorUserID: 31,
	}
	if err := CreateOrder(db, &ordBlankWM, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveOrder(db, ordBlankWM.ID, []uint{1}, "审批人", 32, "审", now); err == nil {
		t.Fatal("approve order with blank watermarkCode on watermark-required dataset must fail")
	}

	ordValidWM := ExportOrder{
		PlantID: 1, OrderNo: "ORD-OK-WM", DatasetID: dsImp.ID, TargetOrg: "某局",
		RowCount: 500, MaskVerified: true, WatermarkCode: "WM-VALID-01", MaxDownloads: 5, ExpireAt: &exp,
		Creator: "申请人", CreatorUserID: 31,
	}
	if err := CreateOrder(db, &ordValidWM, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if got, err := ApproveOrder(db, ordValidWM.ID, []uint{1}, "审批人", 32, "脱敏水印合规", now); err != nil || got.Status != OrderStatusApproved {
		t.Fatalf("approve valid watermark order failed: got=%+v err=%v", got, err)
	}

	// 5. 一般级且 requireWatermark=false 的数据集允许无水印核准
	dsNorm := seedDataset(t, db, 1, "DS-NORM-NOWM", DomainBasin, SecLevelNormal, 1000, false)
	if dsNorm.RequireWatermark {
		t.Fatal("normal dataset with requireWatermark=false should stay false")
	}
	ordNorm := ExportOrder{
		PlantID: 1, OrderNo: "ORD-NORM-OK", DatasetID: dsNorm.ID, TargetOrg: "环保局",
		RowCount: 100, MaskVerified: false, WatermarkCode: "", MaxDownloads: 1, ExpireAt: &exp,
		Creator: "申请人", CreatorUserID: 31,
	}
	if err := CreateOrder(db, &ordNorm, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if got, err := ApproveOrder(db, ordNorm.ID, []uint{1}, "审批人", 32, "一般数据核准", now); err != nil || got.Status != OrderStatusApproved {
		t.Fatalf("normal dataset without watermark should approve: got=%+v err=%v", got, err)
	}
}

func TestConcurrentDownloadQuotaExactAndExhausted(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	exp := now.Add(2 * time.Hour)

	ds := seedDataset(t, db, 1, "DS-DL-RACE", DomainSCADA, SecLevelCore, 2000, true)
	ord := ExportOrder{
		PlantID: 1, OrderNo: "ORD-DL-RACE", DatasetID: ds.ID, TargetOrg: "市水务局",
		RowCount: 1000, MaskVerified: true, WatermarkCode: "WM-RACE-01", MaxDownloads: 3, ExpireAt: &exp,
		Creator: "申请人甲", CreatorUserID: 401,
	}
	if err := CreateOrder(db, &ord, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveOrder(db, ord.ID, []uint{1}, "审批人乙", 402, "通过", now); err != nil {
		t.Fatal(err)
	}

	// 并发 10 协程抢下载：max_downloads=3，必须恰好成功 3 次且最终状态置为次数耗尽
	start := make(chan struct{})
	var wg sync.WaitGroup
	var okCount atomic.Int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			if _, err := DownloadOrder(db, ord.ID, []uint{1}, fmt.Sprintf("下载员-%d", i), uint(500+i), now); err == nil {
				okCount.Add(1)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if okCount.Load() != 3 {
		t.Fatalf("expected exactly 3 downloads succeeded (max=3), got %d", okCount.Load())
	}

	var saved ExportOrder
	db.First(&saved, ord.ID)
	if saved.UsedDownloads != 3 || saved.Status != OrderStatusExhausted {
		t.Fatalf("expected usedDownloads=3 status=%s, got used=%d status=%s", OrderStatusExhausted, saved.UsedDownloads, saved.Status)
	}

	// 耗尽后再次下载必须被拦截
	if _, err := DownloadOrder(db, ord.ID, []uint{1}, "下载员-后", 599, now); err == nil {
		t.Fatal("download after exhaustion must fail")
	}

	// 过期导出单禁止下载
	ordExp := ExportOrder{
		PlantID: 1, OrderNo: "ORD-DL-EXP", DatasetID: ds.ID, TargetOrg: "市水务局",
		RowCount: 100, MaskVerified: true, WatermarkCode: "WM-EXP", MaxDownloads: 2, ExpireAt: &exp,
		Creator: "申请人甲", CreatorUserID: 401,
	}
	if err := CreateOrder(db, &ordExp, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveOrder(db, ordExp.ID, []uint{1}, "审批人乙", 402, "通过", now); err != nil {
		t.Fatal(err)
	}
	if _, err := DownloadOrder(db, ordExp.ID, []uint{1}, "下载员", 501, exp.Add(time.Second)); err == nil {
		t.Fatal("expired order download must fail")
	}
}

func TestMajorLeakAtomicFreezeRevokeAndMonotonicLockBaseline(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	exp := now.Add(24 * time.Hour)

	ds := seedDataset(t, db, 1, "DS-LEAK-MONO", DomainMarketing, SecLevelImportant, 5000, true)

	// 准备 2 条已核准可下导出单 + 1 条待审批导出单
	ordApproved1 := ExportOrder{
		PlantID: 1, OrderNo: "ORD-LEAK-A1", DatasetID: ds.ID, TargetOrg: "外部单位A",
		RowCount: 500, MaskVerified: true, WatermarkCode: "WM-A1", MaxDownloads: 3, ExpireAt: &exp,
		Creator: "申请甲", CreatorUserID: 601,
	}
	if err := CreateOrder(db, &ordApproved1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveOrder(db, ordApproved1.ID, []uint{1}, "审批乙", 602, "通过", now); err != nil {
		t.Fatal(err)
	}

	ordApproved2 := ExportOrder{
		PlantID: 1, OrderNo: "ORD-LEAK-A2", DatasetID: ds.ID, TargetOrg: "外部单位B",
		RowCount: 300, MaskVerified: true, WatermarkCode: "WM-A2", MaxDownloads: 3, ExpireAt: &exp,
		Creator: "申请甲", CreatorUserID: 601,
	}
	if err := CreateOrder(db, &ordApproved2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveOrder(db, ordApproved2.ID, []uint{1}, "审批乙", 602, "通过", now); err != nil {
		t.Fatal(err)
	}

	ordPending := ExportOrder{
		PlantID: 1, OrderNo: "ORD-LEAK-P", DatasetID: ds.ID, TargetOrg: "外部单位C",
		RowCount: 200, MaskVerified: true, WatermarkCode: "WM-P", MaxDownloads: 2, ExpireAt: &exp,
		Creator: "申请甲", CreatorUserID: 601,
	}
	if err := CreateOrder(db, &ordPending, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 1. 一般违规不触发熔断也不吊销导出单
	t0 := now.Add(-60 * time.Minute)
	incMinor := LeakIncident{
		PlantID: 1, IncidentNo: "INC-MINOR-1", DatasetID: ds.ID, OrderID: ordApproved1.ID,
		Severity: SeverityMinor, EvidenceDesc: "轻度格式不规范", DetectedAt: &t0,
		Reporter: "巡检员", ReporterUserID: 610,
	}
	if err := CreateIncident(db, &incMinor, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	var gotDS ExportDataset
	db.First(&gotDS, ds.ID)
	if gotDS.Status != DatasetStatusOpen || gotDS.LastLockID != 0 {
		t.Fatalf("minor incident must not freeze dataset: %+v", gotDS)
	}

	// 2. 未来 detectedAt (> now+1m) 拒绝
	futureAt := now.Add(5 * time.Minute)
	if err := CreateIncident(db, &LeakIncident{
		PlantID: 1, IncidentNo: "INC-FUT", DatasetID: ds.ID, Severity: SeverityMajor,
		EvidenceDesc: "未来时间", DetectedAt: &futureAt, Reporter: "溯源员", ReporterUserID: 611,
	}, []uint{1}, now); err == nil {
		t.Fatal("future detected_at > now+1m must fail")
	}

	// 3. 第 1 条严重外泄（T2 = now - 10m）：原子熔断数据集 + 吊销关联已核准可下导出单 + 记录锁基线
	t2 := now.Add(-10 * time.Minute)
	inc1 := LeakIncident{
		PlantID: 1, IncidentNo: "INC-MAJ-1", DatasetID: ds.ID, OrderID: ordApproved1.ID,
		Severity: SeverityMajor, EvidenceDesc: "外部截图提取暗水印 WM-A1", DetectedAt: &t2,
		Reporter: "熔断人甲", ReporterUserID: 611,
	}
	if err := CreateIncident(db, &inc1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	db.First(&gotDS, ds.ID)
	if gotDS.Status != DatasetStatusFrozen || gotDS.LastLockID != inc1.ID || gotDS.LastLockAt == nil || !gotDS.LastLockAt.UTC().Equal(t2) || gotDS.LastLockerUserID != 611 {
		t.Fatalf("major leak 1 did not freeze dataset properly: %+v", gotDS)
	}

	var gotOrd1, gotOrd2, gotOrdP ExportOrder
	db.First(&gotOrd1, ordApproved1.ID)
	db.First(&gotOrd2, ordApproved2.ID)
	db.First(&gotOrdP, ordPending.ID)
	if gotOrd1.Status != OrderStatusRevoked || gotOrd2.Status != OrderStatusRevoked {
		t.Fatalf("approved orders must be atomically revoked: ord1=%s ord2=%s", gotOrd1.Status, gotOrd2.Status)
	}
	if gotOrdP.Status != OrderStatusPending {
		t.Fatalf("pending order should stay pending, got %s", gotOrdP.Status)
	}
	// 熔断后，待审批导出单禁止核准，已吊销导出单禁止下载
	if _, err := ApproveOrder(db, ordPending.ID, []uint{1}, "审批乙", 602, "尝试核准", now); err == nil {
		t.Fatal("frozen dataset must block approving pending order")
	}
	if _, err := DownloadOrder(db, ordApproved1.ID, []uint{1}, "下载员", 603, now); err == nil {
		t.Fatal("revoked order / frozen dataset must block download")
	}

	// 4. 第 2 条补录严重外泄（更早时间 T1 = now - 40m < T2）：事件落库不回滚，LastLockID 推进，LastLockAt 严禁倒退（保持 T2）
	t1 := now.Add(-40 * time.Minute)
	inc2 := LeakIncident{
		PlantID: 1, IncidentNo: "INC-MAJ-2", DatasetID: ds.ID,
		Severity: SeverityMajor, EvidenceDesc: "补录更早外泄副本溯源", DetectedAt: &t1,
		Reporter: "熔断人乙", ReporterUserID: 612,
	}
	if err := CreateIncident(db, &inc2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	var savedInc2 LeakIncident
	if err := db.First(&savedInc2, inc2.ID).Error; err != nil {
		t.Fatalf("incident 2 must persist: %v", err)
	}
	db.First(&gotDS, ds.ID)
	if gotDS.Status != DatasetStatusFrozen || gotDS.LastLockID != inc2.ID {
		t.Fatalf("expected last_lock_id advanced to %d, got %d", inc2.ID, gotDS.LastLockID)
	}
	if gotDS.LastLockAt == nil || !gotDS.LastLockAt.UTC().Equal(t2) {
		t.Fatalf("last_lock_at regressed! want %s, got %v", t2, gotDS.LastLockAt)
	}
	if gotDS.LastLockerUserID != 612 || gotDS.LastLocker != "熔断人乙" {
		t.Fatalf("expected last_locker updated to 612, got %+v", gotDS)
	}

	// 5. 第 3 条严重外泄（更新的时间 T3 = now - 2m > T2）：LastLockAt 单调向前推进至 T3
	t3 := now.Add(-2 * time.Minute)
	inc3 := LeakIncident{
		PlantID: 1, IncidentNo: "INC-MAJ-3", DatasetID: ds.ID,
		Severity: SeverityMajor, EvidenceDesc: "最新外泄通报", DetectedAt: &t3,
		Reporter: "熔断人丙", ReporterUserID: 613,
	}
	if err := CreateIncident(db, &inc3, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	db.First(&gotDS, ds.ID)
	if gotDS.LastLockID != inc3.ID || gotDS.LastLockAt == nil || !gotDS.LastLockAt.UTC().Equal(t3) {
		t.Fatalf("expected last_lock_at advanced to %s, got %+v", t3, gotDS)
	}
}

func TestUnfreezeOpenIncidentGateAndThreePartyDualSign(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	exp := now.Add(24 * time.Hour)

	ds := seedDataset(t, db, 1, "DS-3PARTY", DomainFinance, SecLevelCore, 1000, true)

	// 1. 导出单异人双签校验（uid==0、同 uid、trim+忽略大小写同名）
	ord := ExportOrder{
		PlantID: 1, OrderNo: "ORD-3P-1", DatasetID: ds.ID, TargetOrg: "财政局",
		RowCount: 100, MaskVerified: true, WatermarkCode: "WM-3P", MaxDownloads: 2, ExpireAt: &exp,
		Creator: "AliceWu", CreatorUserID: 701,
	}
	if err := CreateOrder(db, &ord, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveOrder(db, ord.ID, []uint{1}, "Other", 0, "ok", now); err == nil {
		t.Fatal("approve order with uid=0 must fail")
	}
	if _, err := ApproveOrder(db, ord.ID, []uint{1}, "Other", 701, "ok", now); err == nil {
		t.Fatal("approve order with same uid must fail")
	}
	if _, err := ApproveOrder(db, ord.ID, []uint{1}, "  alicewu ", 702, "ok", now); err == nil {
		t.Fatal("approve order with trimmed case-insensitive same name must fail")
	}
	if _, err := RejectOrder(db, ord.ID, []uint{1}, " ALICEWU ", 702, "no", now); err == nil {
		t.Fatal("reject order with trimmed case-insensitive same name must fail")
	}
	if _, err := ApproveOrder(db, ord.ID, []uint{1}, "BobZhou", 702, "核准", now); err != nil {
		t.Fatal(err)
	}

	// 开放状态数据集禁止提交解封申请
	if err := CreateUnfreezeReq(db, &DatasetUnfreezeReq{
		PlantID: 1, ReqNo: "UNF-NOT-FROZEN", DatasetID: ds.ID, AuditNote: "未熔断",
		Creator: "申请人", CreatorUserID: 703,
	}, []uint{1}); err == nil {
		t.Fatal("open dataset must reject unfreeze request")
	}

	// 2. 上报 2 条事件（1 条一般违规 + 1 条严重外泄触发熔断，熔断触发人为 LockerUser）
	inc1 := LeakIncident{
		PlantID: 1, IncidentNo: "INC-3P-1", DatasetID: ds.ID, Severity: SeverityMinor,
		EvidenceDesc: "一般违规待处置", Reporter: "ReporterOne", ReporterUserID: 711,
	}
	if err := CreateIncident(db, &inc1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	inc2 := LeakIncident{
		PlantID: 1, IncidentNo: "INC-3P-2", DatasetID: ds.ID, OrderID: ord.ID, Severity: SeverityMajor,
		EvidenceDesc: "严重外泄熔断", Reporter: "LockerUser", ReporterUserID: 712,
	}
	if err := CreateIncident(db, &inc2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 3. 熔断数据集允许提交解封单，且拦截同 dataset_id 重复待审批解封单
	unfReq := DatasetUnfreezeReq{
		PlantID: 1, ReqNo: "UNF-3P-1", DatasetID: ds.ID, AuditNote: "已完成脱敏规则加固与终端清理",
		Creator: "UnfreezeApplicant", CreatorUserID: 721,
	}
	if err := CreateUnfreezeReq(db, &unfReq, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if err := CreateUnfreezeReq(db, &DatasetUnfreezeReq{
		PlantID: 1, ReqNo: "UNF-3P-DUP", DatasetID: ds.ID, AuditNote: "重复提交",
		Creator: "UnfreezeApplicant", CreatorUserID: 721,
	}, []uint{1}); err == nil {
		t.Fatal("duplicate pending unfreeze req for same dataset must fail")
	}

	// 4. 存在待处置事件时禁止核准解封
	if _, err := ApproveUnfreezeReq(db, unfReq.ID, []uint{1}, "ThirdApprover", 731, "核准", now); err == nil {
		t.Fatal("approve unfreeze must fail while pending incidents exist")
	}

	// 核销事件异人校验（uid==0、同 uid、trim+忽略大小写同名）
	if _, err := CloseIncident(db, inc2.ID, []uint{1}, "Other", 0, "核销", now); err == nil {
		t.Fatal("close incident with uid=0 must fail")
	}
	if _, err := CloseIncident(db, inc2.ID, []uint{1}, "Other", 712, "核销", now); err == nil {
		t.Fatal("close incident with same uid must fail")
	}
	if _, err := CloseIncident(db, inc2.ID, []uint{1}, "  lockeruser ", 799, "核销", now); err == nil {
		t.Fatal("close incident with trimmed case-insensitive same name must fail")
	}

	// 仅闭环 inc2，仍有 inc1 待处置 -> 仍必须拦截解封
	if _, err := CloseIncident(db, inc2.ID, []uint{1}, "CloserA", 741, "inc2闭环", now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveUnfreezeReq(db, unfReq.ID, []uint{1}, "ThirdApprover", 731, "核准", now); err == nil {
		t.Fatal("approve unfreeze must fail while another incident inc1 is still pending")
	}
	// 闭环 inc1 后全部事件已闭环
	if _, err := CloseIncident(db, inc1.ID, []uint{1}, "CloserA", 741, "inc1闭环", now); err != nil {
		t.Fatal(err)
	}

	// 5. 三方异人双签门禁校验
	if _, err := ApproveUnfreezeReq(db, unfReq.ID, []uint{1}, "ThirdApprover", 0, "核准", now); err == nil {
		t.Fatal("approve unfreeze with uid=0 must fail")
	}
	if _, err := ApproveUnfreezeReq(db, unfReq.ID, []uint{1}, "ThirdApprover", 721, "核准", now); err == nil {
		t.Fatal("approve unfreeze by same creator uid must fail")
	}
	if _, err := ApproveUnfreezeReq(db, unfReq.ID, []uint{1}, "  unfreezeapplicant ", 732, "核准", now); err == nil {
		t.Fatal("approve unfreeze by trimmed case-insensitive creator name must fail")
	}
	if _, err := ApproveUnfreezeReq(db, unfReq.ID, []uint{1}, "ThirdApprover", 712, "核准", now); err == nil {
		t.Fatal("approve unfreeze by same last_locker uid must fail")
	}
	if _, err := ApproveUnfreezeReq(db, unfReq.ID, []uint{1}, "  LOCKERUSER ", 733, "核准", now); err == nil {
		t.Fatal("approve unfreeze by trimmed case-insensitive last_locker name must fail")
	}
	if _, err := RejectUnfreezeReq(db, unfReq.ID, []uint{1}, "  UNFREEZEAPPLICANT ", 734, "驳回", now); err == nil {
		t.Fatal("reject unfreeze by same creator name must fail")
	}

	// 6. 真正第三人核准解封成功，原子恢复数据集为开放审批
	approvedReq, err := ApproveUnfreezeReq(db, unfReq.ID, []uint{1}, "ThirdApprover", 731, "三方复核通过", now)
	if err != nil {
		t.Fatalf("third-party approve unfreeze failed: %v", err)
	}
	if approvedReq.Status != UnfreezeStatusApproved {
		t.Fatalf("expected unfreeze approved, got %s", approvedReq.Status)
	}
	var gotDS ExportDataset
	db.First(&gotDS, ds.ID)
	if gotDS.Status != DatasetStatusOpen {
		t.Fatalf("expected dataset restored to open, got %s", gotDS.Status)
	}
}

func TestConcurrentApproveUnfreezeOnlySucceedsOnce(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	ds := seedDataset(t, db, 1, "DS-UNF-RACE", DomainSCADA, SecLevelCore, 2000, true)

	inc := LeakIncident{
		PlantID: 1, IncidentNo: "INC-UNF-RACE", DatasetID: ds.ID, Severity: SeverityMajor,
		EvidenceDesc: "熔断测试", Reporter: "熔断人", ReporterUserID: 801,
	}
	if err := CreateIncident(db, &inc, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := CloseIncident(db, inc.ID, []uint{1}, "核销人", 802, "已核销", now); err != nil {
		t.Fatal(err)
	}
	ur := DatasetUnfreezeReq{
		PlantID: 1, ReqNo: "UNF-RACE-1", DatasetID: ds.ID, AuditNote: "已完成整改",
		Creator: "解封申请人", CreatorUserID: 803,
	}
	if err := CreateUnfreezeReq(db, &ur, []uint{1}); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	var okCount atomic.Int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			if _, err := ApproveUnfreezeReq(db, ur.ID, []uint{1}, fmt.Sprintf("三方审批人-%d", i), uint(900+i), "核准解封", now); err == nil {
				okCount.Add(1)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if okCount.Load() != 1 {
		t.Fatalf("expected exactly 1 concurrent unfreeze approval success, got %d", okCount.Load())
	}
	var gotReq DatasetUnfreezeReq
	var gotDS ExportDataset
	db.First(&gotReq, ur.ID)
	db.First(&gotDS, ds.ID)
	if gotReq.Status != UnfreezeStatusApproved || gotDS.Status != DatasetStatusOpen {
		t.Fatalf("inconsistent state after concurrent unfreeze approve: req=%s ds=%s", gotReq.Status, gotDS.Status)
	}
}

func TestUniqueConflict409AcrossAllTables(t *testing.T) {
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 91}, Username: "u91", Name: "操作员A"})
	sc := &mw.Scope{UserID: 91, Role: "operator", PlantIDs: []uint{1}}
	r := newRouter(db, func() *mw.Scope { return sc })
	expStr := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)

	post := func(path string, payload map[string]any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(payload)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}

	// 1. 重复 datasetCode -> 409
	dp := map[string]any{"plantId": 1, "datasetCode": "UNIQ-DS-1", "domainName": DomainSCADA, "secLevel": SecLevelCore, "maxRowsPerExport": 1000}
	if w := post("/datasets", dp); w.Code != http.StatusOK {
		t.Fatalf("first dataset failed: %d %s", w.Code, w.Body.String())
	}
	if w := post("/datasets", dp); w.Code != http.StatusConflict {
		t.Fatalf("duplicate datasetCode expected 409, got %d %s", w.Code, w.Body.String())
	}

	var ds1 ExportDataset
	db.Where("dataset_code = ?", "UNIQ-DS-1").First(&ds1)

	// 2. 重复 orderNo -> 409
	op := map[string]any{
		"plantId": 1, "orderNo": "UNIQ-ORD-1", "datasetId": ds1.ID, "targetOrg": "市水务局",
		"rowCount": 100, "maskVerified": true, "watermarkCode": "WM-U1", "maxDownloads": 2, "expireAt": expStr,
	}
	if w := post("/orders", op); w.Code != http.StatusOK {
		t.Fatalf("first order failed: %d %s", w.Code, w.Body.String())
	}
	if w := post("/orders", op); w.Code != http.StatusConflict {
		t.Fatalf("duplicate orderNo expected 409, got %d %s", w.Code, w.Body.String())
	}

	// 3. 重复 incidentNo -> 409
	ip := map[string]any{"plantId": 1, "incidentNo": "UNIQ-INC-1", "datasetId": ds1.ID, "severity": SeverityMajor, "evidenceDesc": "唯一外泄证据"}
	if w := post("/incidents", ip); w.Code != http.StatusOK {
		t.Fatalf("first incident failed: %d %s", w.Code, w.Body.String())
	}
	if w := post("/incidents", ip); w.Code != http.StatusConflict {
		t.Fatalf("duplicate incidentNo expected 409, got %d %s", w.Code, w.Body.String())
	}

	// 4. 重复 reqNo（跨不同熔断数据集）-> 409
	ds2 := seedDataset(t, db, 1, "UNIQ-DS-2", DomainFinance, SecLevelCore, 1000, true)
	if err := CreateIncident(db, &LeakIncident{
		PlantID: 1, IncidentNo: "UNIQ-INC-2", DatasetID: ds2.ID, Severity: SeverityMajor, EvidenceDesc: "熔断2",
		Reporter: "溯源员", ReporterUserID: 92,
	}, []uint{1}, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if w := post("/unfreezes", map[string]any{"plantId": 1, "reqNo": "UNIQ-UNF-1", "datasetId": ds1.ID, "auditNote": "整改1"}); w.Code != http.StatusOK {
		t.Fatalf("first unfreeze failed: %d %s", w.Code, w.Body.String())
	}
	if w := post("/unfreezes", map[string]any{"plantId": 1, "reqNo": "UNIQ-UNF-1", "datasetId": ds2.ID, "auditNote": "整改2"}); w.Code != http.StatusConflict {
		t.Fatalf("duplicate reqNo expected 409, got %d %s", w.Code, w.Body.String())
	}
}

func TestPolishDemoDataIsIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.Exec("CREATE TABLE plants (id integer primary key autoincrement)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants (id) VALUES (1), (2)").Error; err != nil {
		t.Fatal(err)
	}

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("first PolishDemoData failed: %v", err)
	}
	counts1 := make([]int64, 4)
	db.Model(&ExportDataset{}).Count(&counts1[0])
	db.Model(&ExportOrder{}).Count(&counts1[1])
	db.Model(&LeakIncident{}).Count(&counts1[2])
	db.Model(&DatasetUnfreezeReq{}).Count(&counts1[3])
	for idx, cnt := range counts1 {
		if cnt == 0 {
			t.Fatalf("expected non-zero demo rows for table %d", idx)
		}
	}

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("second PolishDemoData failed: %v", err)
	}
	counts2 := make([]int64, 4)
	db.Model(&ExportDataset{}).Count(&counts2[0])
	db.Model(&ExportOrder{}).Count(&counts2[1])
	db.Model(&LeakIncident{}).Count(&counts2[2])
	db.Model(&DatasetUnfreezeReq{}).Count(&counts2[3])
	for idx := range counts1 {
		if counts1[idx] != counts2[idx] {
			t.Fatalf("PolishDemoData not idempotent for table %d: %d -> %d", idx, counts1[idx], counts2[idx])
		}
	}
}

func TestAuditBatchBChineseRunesAndLastLockIDZeroFailClosed(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	exp := now.Add(24 * time.Hour)

	// 1. P1-B1：22 个汉字（66 字节 > 64 字节，22 rune <= 64）与 64 个汉字编码/水印码/单号/人员姓名均合法放行；65 个汉字返回 400
	cn22 := strings.Repeat("水", 22)
	cn64 := strings.Repeat("政", 64)
	cn65 := strings.Repeat("政", 65)

	ds22 := ExportDataset{
		PlantID:          1,
		DatasetCode:      cn22,
		DatasetName:      strings.Repeat("集", 128),
		DomainName:       DomainSCADA,
		SecLevel:         SecLevelCore,
		MaxRowsPerExport: 5000,
		RequireWatermark: true,
		Creator:          cn64,
		CreatorUserID:    901,
	}
	if err := CreateDataset(db, &ds22, []uint{1}); err != nil {
		t.Fatalf("22-rune Chinese datasetCode & 64-rune Creator should succeed, got %v", err)
	}
	if err := CreateDataset(db, &ExportDataset{
		PlantID: 1, DatasetCode: cn65, DomainName: DomainSCADA, SecLevel: SecLevelNormal,
		MaxRowsPerExport: 1000, Creator: "建档员", CreatorUserID: 901,
	}, []uint{1}); err == nil {
		t.Fatal("65-rune datasetCode must fail")
	}
	if err := CreateDataset(db, &ExportDataset{
		PlantID: 1, DatasetCode: "DS-ACTOR-65", DomainName: DomainSCADA, SecLevel: SecLevelNormal,
		MaxRowsPerExport: 1000, Creator: cn65, CreatorUserID: 901,
	}, []uint{1}); err == nil {
		t.Fatal("65-rune Creator must fail")
	}

	ord22 := ExportOrder{
		PlantID:       1,
		OrderNo:       strings.Repeat("单", 22),
		DatasetID:     ds22.ID,
		TargetOrg:     "市水务数据中心",
		RowCount:      200,
		MaskVerified:  true,
		WatermarkCode: strings.Repeat("印", 22),
		MaxDownloads:  2,
		ExpireAt:      &exp,
		Creator:       strings.Repeat("申", 22),
		CreatorUserID: 902,
	}
	if err := CreateOrder(db, &ord22, []uint{1}, now); err != nil {
		t.Fatalf("22-rune Chinese orderNo & watermarkCode should succeed, got %v", err)
	}
	if _, err := ApproveOrder(db, ord22.ID, []uint{1}, cn65, 903, "超长审批人", now); err == nil {
		t.Fatal("65-rune approver name must fail")
	}
	if _, err := ApproveOrder(db, ord22.ID, []uint{1}, strings.Repeat("核", 22), 903, "通过", now); err != nil {
		t.Fatalf("22-rune approver name should succeed, got %v", err)
	}

	inc22 := LeakIncident{
		PlantID:        1,
		IncidentNo:     strings.Repeat("警", 22),
		DatasetID:      ds22.ID,
		OrderID:        ord22.ID,
		Severity:       SeverityMajor,
		EvidenceDesc:   "暗水印溯源命中",
		Reporter:       strings.Repeat("报", 22),
		ReporterUserID: 904,
	}
	if err := CreateIncident(db, &inc22, []uint{1}, now); err != nil {
		t.Fatalf("22-rune Chinese incidentNo should succeed, got %v", err)
	}
	if _, err := CloseIncident(db, inc22.ID, []uint{1}, strings.Repeat("销", 22), 905, "已核销闭环", now); err != nil {
		t.Fatalf("22-rune closer should succeed, got %v", err)
	}

	unf22 := DatasetUnfreezeReq{
		PlantID:       1,
		ReqNo:         strings.Repeat("解", 22),
		DatasetID:     ds22.ID,
		AuditNote:     "已完成脱敏策略加固",
		Creator:       strings.Repeat("请", 22),
		CreatorUserID: 906,
	}
	if err := CreateUnfreezeReq(db, &unf22, []uint{1}); err != nil {
		t.Fatalf("22-rune Chinese reqNo should succeed, got %v", err)
	}

	// 2. P2-B3：当熔断数据集 ds.LastLockID == 0 时必须 fail-closed 拦截解封（哪怕底下已有已闭环事件）
	if err := db.Model(&ExportDataset{}).Where("id = ?", ds22.ID).Update("last_lock_id", 0).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveUnfreezeReq(db, unf22.ID, []uint{1}, "独立三方审批人", 907, "尝试在LastLockID=0时解封", now); err == nil {
		t.Fatal("ApproveUnfreezeReq must fail-closed when ds.LastLockID == 0")
	}

	// 恢复真实 LastLockID 后，独立三方审批人核准解封正常通过
	if err := db.Model(&ExportDataset{}).Where("id = ?", ds22.ID).Update("last_lock_id", inc22.ID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveUnfreezeReq(db, unf22.ID, []uint{1}, "独立三方审批人", 907, "锁基线有效允许解封", now); err != nil {
		t.Fatalf("ApproveUnfreezeReq with valid LastLockID should succeed, got %v", err)
	}
}
