package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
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

var pubBoardsDBSeq atomic.Uint64

func pubBoardsTestDB(t *testing.T, withSeedPlants bool) *gorm.DB {
	t.Helper()
	name := strings.ReplaceAll(t.Name(), "/", "_")
	dsn := fmt.Sprintf("file:pubboards_%s_%d?mode=memory&cache=shared", name, pubBoardsDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := db.AutoMigrate(
		&model.Org{},
		&model.Plant{},
		&model.Role{},
		&model.User{},
		&BizRolePerm{},
		&BizAuditLog{},
		&PubAppeal{},
		&PubDrinkingWaterReport{},
		&PubServiceNotice{},
		&PubAppealPhoto{},
	); err != nil {
		t.Fatal(err)
	}
	if !withSeedPlants {
		return db
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "集团", Type: "group"},
		{Base: model.Base{ID: 2}, ParentID: 1, Path: "/1/2/", Code: "REG1", Name: "区域一", Type: "region"},
		{Base: model.Base{ID: 3}, ParentID: 1, Path: "/1/3/", Code: "REG2", Name: "区域二", Type: "region"},
		{Base: model.Base{ID: 4}, ParentID: 2, Path: "/1/2/4/", Code: "PLT1", Name: "一厂", Type: "plant"},
		{Base: model.Base{ID: 5}, ParentID: 3, Path: "/1/3/5/", Code: "PLT2", Name: "二厂", Type: "plant"},
	}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 4, Name: "平江厂", ShortName: "平江"},
		{Base: model.Base{ID: 2}, OrgID: 5, Name: "金湖厂", ShortName: "金湖"},
	}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}
	roles := []model.Role{
		{Base: model.Base{ID: 1}, Code: "admin", Name: "管理员", Perms: "*"},
		{Base: model.Base{ID: 2}, Code: "group_mgr", Name: "集团管理", Perms: "nav.*"},
		{Base: model.Base{ID: 3}, Code: "plant_mgr", Name: "厂长", Perms: "nav.*"},
		{Base: model.Base{ID: 4}, Code: "operator", Name: "运行班组", Perms: "nav.wwtp"},
	}
	if err := db.Create(&roles).Error; err != nil {
		t.Fatal(err)
	}
	users := []model.User{
		{Base: model.Base{ID: 1}, Username: "admin", Name: "系统管理员", RoleID: 1, OrgID: 1},
		{Base: model.Base{ID: 2}, Username: "grp", Name: "集团主管", RoleID: 2, OrgID: 1},
		{Base: model.Base{ID: 3}, Username: "pm1", Name: "一厂厂长", RoleID: 3, OrgID: 4},
		{Base: model.Base{ID: 4}, Username: "pm2", Name: "二厂厂长", RoleID: 3, OrgID: 5},
		{Base: model.Base{ID: 5}, Username: "op1", Name: "一厂班组", RoleID: 4, OrgID: 4},
	}
	if err := db.Create(&users).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

type pubBoardsHarness struct {
	h      *H
	router *gin.Engine
	scope  *mw.Scope
}

func newPubBoardsHarness(t *testing.T, db *gorm.DB) *pubBoardsHarness {
	t.Helper()
	gin.SetMode(gin.TestMode)
	th := &pubBoardsHarness{h: &H{DB: db}, router: gin.New()}
	open := th.router.Group("/api/open")
	th.h.pubRegisterBoardsOpen(open)
	api := th.router.Group("/api", func(c *gin.Context) {
		if th.scope != nil {
			c.Set("sw.scope", th.scope)
		}
		c.Next()
	})
	th.h.pubRegisterBoardsBiz(api)
	return th
}

func (th *pubBoardsHarness) doJSON(t *testing.T, method, path string, body any, clientIP string) (int, map[string]any, string) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		switch v := body.(type) {
		case string:
			buf.WriteString(v)
		case []byte:
			buf.Write(v)
		default:
			if err := json.NewEncoder(&buf).Encode(v); err != nil {
				t.Fatal(err)
			}
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if clientIP != "" {
		req.RemoteAddr = clientIP + ":12345"
	}
	w := httptest.NewRecorder()
	th.router.ServeHTTP(w, req)
	raw := w.Body.String()
	var parsed map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &parsed)
	return w.Code, parsed, raw
}

func TestPublicBoardsModelMySQLIndexSizes(t *testing.T) {
	models := []any{PubDrinkingWaterReport{}, PubServiceNotice{}, PubAppealPhoto{}}
	for _, m := range models {
		rt := reflect.TypeOf(m)
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			tag := f.Tag.Get("gorm")
			if (strings.Contains(tag, "index") || strings.Contains(tag, "Index")) && f.Type.Kind() == reflect.String {
				if !strings.Contains(tag, "size:") {
					t.Fatalf("%s.%s has indexed string without explicit size tag: %q", rt.Name(), f.Name, tag)
				}
			}
		}
	}
}

func TestPublicBoardsPolishDemoDataAndRouteNoAutoSeed(t *testing.T) {
	// 1. nil db safe
	if err := PolishPublicBoardsDemoData(nil); err != nil {
		t.Fatalf("nil db should return nil, got %v", err)
	}

	// 2. empty db (no plants): route registration and PolishPublicBoardsDemoData must NOT write demo data
	emptyDB := pubBoardsTestDB(t, false)
	_ = newPubBoardsHarness(t, emptyDB)
	if err := PolishPublicBoardsDemoData(emptyDB); err != nil {
		t.Fatalf("empty db polish failed: %v", err)
	}
	var dwCnt, noticeCnt int64
	emptyDB.Model(&PubDrinkingWaterReport{}).Count(&dwCnt)
	emptyDB.Model(&PubServiceNotice{}).Count(&noticeCnt)
	if dwCnt != 0 || noticeCnt != 0 {
		t.Fatalf("expected 0 demo rows on empty db, got dw=%d notice=%d", dwCnt, noticeCnt)
	}

	// 3. db with plants: route registration still does not write demo data; PolishPublicBoardsDemoData writes idempotently
	db := pubBoardsTestDB(t, true)
	_ = newPubBoardsHarness(t, db)
	db.Model(&PubDrinkingWaterReport{}).Count(&dwCnt)
	db.Model(&PubServiceNotice{}).Count(&noticeCnt)
	if dwCnt != 0 || noticeCnt != 0 {
		t.Fatalf("route registration must not auto-seed demo data, got dw=%d notice=%d", dwCnt, noticeCnt)
	}

	if err := PolishPublicBoardsDemoData(db); err != nil {
		t.Fatalf("first polish failed: %v", err)
	}
	if err := PolishPublicBoardsDemoData(db); err != nil {
		t.Fatalf("second polish failed: %v", err)
	}

	db.Model(&PubDrinkingWaterReport{}).Count(&dwCnt)
	db.Model(&PubServiceNotice{}).Count(&noticeCnt)
	if dwCnt != 3 {
		t.Fatalf("expected 3 drinking water reports, got %d", dwCnt)
	}
	if noticeCnt != 4 {
		t.Fatalf("expected 4 service notices, got %d", noticeCnt)
	}

	var reports []PubDrinkingWaterReport
	db.Find(&reports)
	now := time.Now().In(pubShanghaiLoc)
	expectedPeriod := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, pubShanghaiLoc).AddDate(0, -1, 0).Format("2006-01")
	for _, r := range reports {
		if r.Period != expectedPeriod || !r.Published {
			t.Fatalf("unexpected demo report: %+v (want period=%s)", r, expectedPeriod)
		}
	}

	var notices []PubServiceNotice
	db.Find(&notices)
	statusSeen := map[string]bool{}
	for _, n := range notices {
		statusSeen[n.Status] = true
	}
	for _, st := range []string{"ongoing", "upcoming", "restored"} {
		if !statusSeen[st] {
			t.Fatalf("demo notices missing status %q: %+v", st, statusSeen)
		}
	}
}

func TestPublicBoardsOpenDrinkingWaterAndNotices(t *testing.T) {
	db := pubBoardsTestDB(t, true)
	th := newPubBoardsHarness(t, db)

	// Empty DB response contract
	code, body, raw := th.doJSON(t, http.MethodGet, "/api/open/drinking-water", nil, "10.0.0.1")
	if code != http.StatusOK {
		t.Fatalf("empty drinking-water status=%d body=%s", code, raw)
	}
	data := body["data"].(map[string]any)
	if data["period"] != "" || data["standard"] != "GB 5749-2022" || data["updatedAt"] != nil {
		t.Fatalf("unexpected empty drinking-water response: %v", data)
	}
	if list, ok := data["list"].([]any); !ok || len(list) != 0 {
		t.Fatalf("expected empty list array, got %#v", data["list"])
	}

	// Unpublished report must not appear
	now := time.Now()
	db.Create(&PubDrinkingWaterReport{
		Period: "2026-10", PlantName: "未发布水厂", OrgPath: "/1/2/",
		TurbidityFactory: 0.2, FreeClFactory: 0.6, TurbidityTap: 0.3, FreeClTap: 0.3,
		BacteriaCFU: 5, ColiformText: "未检出", PassRatePct: 100, SampleCount: 10, LabName: "实验室", Published: false,
	})
	code, body, _ = th.doJSON(t, http.MethodGet, "/api/open/drinking-water", nil, "10.0.0.1")
	if code != http.StatusOK {
		t.Fatalf("status=%d", code)
	}
	if body["data"].(map[string]any)["period"] != "" {
		t.Fatalf("unpublished report leaked into open endpoint: %v", body)
	}

	// Run PolishPublicBoardsDemoData on clean table and verify open DTO fields & no orgPath leak
	db.Where("1 = 1").Delete(&PubDrinkingWaterReport{})
	if err := PolishPublicBoardsDemoData(db); err != nil {
		t.Fatal(err)
	}
	// Newer unpublished period must NOT override latest published period or leak
	db.Create(&PubDrinkingWaterReport{
		Period: "2099-01", PlantName: "未来未发布水厂", OrgPath: "/1/2/",
		TurbidityFactory: 0.2, FreeClFactory: 0.6, TurbidityTap: 0.3, FreeClTap: 0.3,
		BacteriaCFU: 5, ColiformText: "未检出", PassRatePct: 100, SampleCount: 10, LabName: "实验室", Published: false,
	})
	code, body, raw = th.doJSON(t, http.MethodGet, "/api/open/drinking-water", nil, "10.0.0.2")
	if code != http.StatusOK {
		t.Fatalf("status=%d body=%s", code, raw)
	}
	if strings.Contains(raw, "orgPath") || strings.Contains(raw, "OrgPath") || strings.Contains(raw, "2099-01") {
		t.Fatalf("internal orgPath or unpublished period leaked in open drinking-water response: %s", raw)
	}
	if !strings.Contains(raw, `"bacteriaCfu"`) {
		t.Fatalf("expected lowercase fu JSON key bacteriaCfu in response: %s", raw)
	}
	data = body["data"].(map[string]any)
	list := data["list"].([]any)
	if len(list) != 3 || data["standard"] != "GB 5749-2022" || data["updatedAt"] == nil {
		t.Fatalf("unexpected drinking-water data: %v", data)
	}

	// Add an unpublished notice and verify open notices ordering & counts
	est := now.Add(5 * time.Hour)
	db.Create(&PubServiceNotice{
		Code: "TZ_DRAFT", Title: "草稿未发布公告", Kind: "planned", Status: "upcoming",
		Areas: "测试片区", OrgPath: "/1/", StartAt: now.Add(time.Hour), EstimatedEndAt: &est, Published: false,
	})
	code, body, raw = th.doJSON(t, http.MethodGet, "/api/open/notices", nil, "10.0.0.2")
	if code != http.StatusOK {
		t.Fatalf("notices status=%d body=%s", code, raw)
	}
	if strings.Contains(raw, "orgPath") || strings.Contains(raw, "TZ_DRAFT") {
		t.Fatalf("unpublished notice or orgPath leaked: %s", raw)
	}
	ndata := body["data"].(map[string]any)
	nlist := ndata["list"].([]any)
	if len(nlist) != 4 {
		t.Fatalf("expected 4 published notices, got %d", len(nlist))
	}
	counts := ndata["counts"].(map[string]any)
	if int(counts["ongoing"].(float64)) != 2 || int(counts["upcoming"].(float64)) != 1 || int(counts["restored"].(float64)) != 1 {
		t.Fatalf("unexpected notice counts: %v", counts)
	}
	// Verify ordering: ongoing -> upcoming -> restored
	statuses := make([]string, len(nlist))
	for i, item := range nlist {
		statuses[i] = item.(map[string]any)["status"].(string)
	}
	if statuses[0] != "ongoing" || statuses[1] != "ongoing" || statuses[2] != "upcoming" || statuses[3] != "restored" {
		t.Fatalf("unexpected notice status ordering: %v", statuses)
	}
}

func TestPublicBoardsOpenComplaintPhotosAndRateLimit(t *testing.T) {
	db := pubBoardsTestDB(t, true)
	th := newPubBoardsHarness(t, db)

	now := time.Now()
	appeal := PubAppeal{
		Code:       "GS261217123456",
		Source:     "open",
		Category:   "污水冒溢",
		Location:   "东环路100号",
		Content:    "测试投诉内容超过十个字",
		Name:       "张三",
		Phone:      "13812345678",
		PlantID:    1,
		OrgPath:    "/1/2/4/",
		Status:     "accepted",
		AcceptedAt: now,
		DeadlineAt: now.Add(24 * time.Hour),
	}
	if err := db.Create(&appeal).Error; err != nil {
		t.Fatal(err)
	}

	validJpeg := "data:image/jpeg;base64,/9j/4AAQSkZJRg=="
	validPng := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	validWebp := "data:image/webp;base64,UklGRh4AAABXRUJQVlA4TBEAAAAvAAAAAAfQ//73v/+BiOh/AAA="

	// 1. Non-existent code and wrong phoneLast4 must return identical 404 message
	code1, b1, _ := th.doJSON(t, http.MethodPost, "/api/open/complaints/GS000000000000/photos", map[string]any{
		"phoneLast4": "5678",
		"photos":     []map[string]string{{"dataUrl": validJpeg}},
	}, "10.1.0.1")
	code2, b2, _ := th.doJSON(t, http.MethodPost, "/api/open/complaints/GS261217123456/photos", map[string]any{
		"phoneLast4": "9999",
		"photos":     []map[string]string{{"dataUrl": validJpeg}},
	}, "10.1.0.2")
	code3, b3, _ := th.doJSON(t, http.MethodPost, "/api/open/complaints/GS261217123456/photos", map[string]any{
		"phoneLast4": "abc",
		"photos":     []map[string]string{{"dataUrl": validJpeg}},
	}, "10.1.0.3")
	if code1 != http.StatusNotFound || code2 != http.StatusNotFound || code3 != http.StatusNotFound {
		t.Fatalf("expected all 404, got %d, %d, %d", code1, code2, code3)
	}
	if b1["msg"] != "未查询到相关投诉单" || b2["msg"] != "未查询到相关投诉单" || b3["msg"] != "未查询到相关投诉单" {
		t.Fatalf("404 messages must match identically without leaking phone check: %v / %v / %v", b1["msg"], b2["msg"], b3["msg"])
	}

	// 2. Reject >3 photos, bad mime prefix, >260000 single photo, >800KB body
	cTooMany, _, _ := th.doJSON(t, http.MethodPost, "/api/open/complaints/GS261217123456/photos", map[string]any{
		"phoneLast4": "5678",
		"photos": []map[string]string{
			{"dataUrl": validJpeg}, {"dataUrl": validPng}, {"dataUrl": validWebp}, {"dataUrl": validJpeg},
		},
	}, "10.1.0.4")
	if cTooMany != http.StatusBadRequest {
		t.Fatalf("expected 400 for >3 photos, got %d", cTooMany)
	}

	cBadMime, _, _ := th.doJSON(t, http.MethodPost, "/api/open/complaints/GS261217123456/photos", map[string]any{
		"phoneLast4": "5678",
		"photos":     []map[string]string{{"dataUrl": "data:image/svg+xml;base64,PHN2Zz48L3N2Zz4="}},
	}, "10.1.0.5")
	if cBadMime != http.StatusBadRequest {
		t.Fatalf("expected 400 for svg dataUrl, got %d", cBadMime)
	}

	oversizedPhoto := "data:image/png;base64," + strings.Repeat("AAAA", 66000) // >260000 bytes
	cTooBigPhoto, _, _ := th.doJSON(t, http.MethodPost, "/api/open/complaints/GS261217123456/photos", map[string]any{
		"phoneLast4": "5678",
		"photos":     []map[string]string{{"dataUrl": oversizedPhoto}},
	}, "10.1.0.6")
	if cTooBigPhoto != http.StatusBadRequest {
		t.Fatalf("expected 400 for >260000 photo, got %d", cTooBigPhoto)
	}

	oversizedBody := fmt.Sprintf(`{"phoneLast4":"5678","photos":[{"dataUrl":"data:image/png;base64,%s"}]}`, strings.Repeat("A", (810<<10)))
	cTooBigBody, _, _ := th.doJSON(t, http.MethodPost, "/api/open/complaints/GS261217123456/photos", oversizedBody, "10.1.0.7")
	if cTooBigBody != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for >800KB body, got %d", cTooBigBody)
	}

	// 3. Valid upload (3 photos: jpeg, png, webp)
	cOK, bOK, rawOK := th.doJSON(t, http.MethodPost, "/api/open/complaints/GS261217123456/photos", map[string]any{
		"phoneLast4": "5678",
		"photos": []map[string]string{
			{"dataUrl": validJpeg},
			{"dataUrl": validPng},
			{"dataUrl": validWebp},
		},
	}, "10.1.0.8")
	if cOK != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", cOK, rawOK)
	}
	if int(bOK["data"].(map[string]any)["count"].(float64)) != 3 {
		t.Fatalf("expected count=3, got %v", bOK)
	}

	// 4. Idempotent upsert (re-upload 2 photos overwrites seq 1..2 and removes seq 3)
	cUpsert, bUpsert, rawUpsert := th.doJSON(t, http.MethodPost, "/api/open/complaints/GS261217123456/photos", map[string]any{
		"phoneLast4": "5678",
		"photos": []map[string]string{
			{"dataUrl": validWebp},
			{"dataUrl": validJpeg},
		},
	}, "10.1.0.9")
	if cUpsert != http.StatusOK {
		t.Fatalf("expected 200 on upsert, got %d: %s", cUpsert, rawUpsert)
	}
	if int(bUpsert["data"].(map[string]any)["count"].(float64)) != 2 {
		t.Fatalf("expected count=2 after upsert, got %v", bUpsert)
	}
	var saved []PubAppealPhoto
	db.Where("appeal_code = ?", appeal.Code).Order("seq asc").Find(&saved)
	if len(saved) != 2 || saved[0].MimeType != "image/webp" || saved[1].MimeType != "image/jpeg" {
		t.Fatalf("unexpected persisted photos after upsert: %+v", saved)
	}

	// 5. Rate limit check on POST (> pubSubmitPerMin=5 per minute from same IP)
	for i := 0; i < pubSubmitPerMin; i++ {
		c, _, _ := th.doJSON(t, http.MethodPost, "/api/open/complaints/GS261217123456/photos", map[string]any{
			"phoneLast4": "5678",
			"photos":     []map[string]string{{"dataUrl": validJpeg}},
		}, "10.9.9.9")
		if c != http.StatusOK {
			t.Fatalf("request %d should succeed, got %d", i+1, c)
		}
	}
	cLimited, _, _ := th.doJSON(t, http.MethodPost, "/api/open/complaints/GS261217123456/photos", map[string]any{
		"phoneLast4": "5678",
		"photos":     []map[string]string{{"dataUrl": validJpeg}},
	}, "10.9.9.9")
	if cLimited != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after exceeding submit rate limit, got %d", cLimited)
	}
}

func TestPublicBoardsBizEndpointsAndPermissions(t *testing.T) {
	db := pubBoardsTestDB(t, true)
	th := newPubBoardsHarness(t, db)

	grpScope := &mw.Scope{
		UserID:   2,
		Role:     "group_mgr",
		Org:      model.Org{Base: model.Base{ID: 1}, Path: "/1/", Type: "group", Name: "集团"},
		RootPath: "/1/",
		PlantIDs: []uint{1, 2},
	}
	pm1Scope := &mw.Scope{
		UserID:   3,
		Role:     "plant_mgr",
		Org:      model.Org{Base: model.Base{ID: 4}, Path: "/1/2/4/", Type: "plant", Name: "一厂"},
		RootPath: "/1/2/4/",
		PlantIDs: []uint{1},
	}
	pm2Scope := &mw.Scope{
		UserID:   4,
		Role:     "plant_mgr",
		Org:      model.Org{Base: model.Base{ID: 5}, Path: "/1/3/5/", Type: "plant", Name: "二厂"},
		RootPath: "/1/3/5/",
		PlantIDs: []uint{2},
	}
	opScope := &mw.Scope{
		UserID:   5,
		Role:     "operator",
		Org:      model.Org{Base: model.Base{ID: 4}, Path: "/1/2/4/", Type: "plant", Name: "一厂"},
		RootPath: "/1/2/4/",
		PlantIDs: []uint{1},
	}

	// 1. Operator does not have "public" menu -> 403
	th.scope = opScope
	code, _, _ := th.doJSON(t, http.MethodGet, "/api/biz/public/drinking-water", nil, "")
	if code != http.StatusForbidden {
		t.Fatalf("operator should get 403 on public menu, got %d", code)
	}

	// 2. Plant manager without public.disclose.edit button can still GET, gets 403 on POST
	db.Create(&BizRolePerm{
		RoleCode:  "plant_mgr",
		Menus:     "work,public",
		Buttons:   "public.appeal.handle",
		DataScope: "subtree",
	})
	th.scope = pm1Scope
	if c, _, _ := th.doJSON(t, http.MethodGet, "/api/biz/public/drinking-water", nil, ""); c != http.StatusOK {
		t.Fatalf("read-only user should GET drinking-water 200, got %d", c)
	}
	if c, _, _ := th.doJSON(t, http.MethodPost, "/api/biz/public/drinking-water", map[string]any{
		"period": "2026-12", "plantName": "测试水厂", "turbidityFactory": 0.1, "freeClFactory": 0.5,
		"turbidityTap": 0.2, "freeClTap": 0.3, "bacteriaCfu": 1,
	}, ""); c != http.StatusForbidden {
		t.Fatalf("user without public.disclose.edit should get 403 on POST, got %d", c)
	}

	// 3. Group manager creates drinking water report & verifies open endpoint picks it up
	th.scope = grpScope
	code, dwRes, dwRaw := th.doJSON(t, http.MethodPost, "/api/biz/public/drinking-water", map[string]any{
		"period":           "2026-12",
		"plantName":        "古城水厂（演示）",
		"turbidityFactory": 0.14,
		"freeClFactory":    0.70,
		"turbidityTap":     0.19,
		"freeClTap":        0.36,
		"bacteriaCfu":      3,
		"coliformText":     "未检出",
		"passRatePct":      100,
		"sampleCount":      45,
		"labName":          "集团中心化验室",
	}, "")
	if code != http.StatusOK {
		t.Fatalf("create drinking-water failed: %d %s", code, dwRaw)
	}
	if !strings.Contains(dwRaw, `"bacteriaCfu":3`) || strings.Contains(dwRaw, "orgPath") {
		t.Fatalf("unexpected drinking-water JSON: %s", dwRaw)
	}
	_ = dwRes

	// Verify open endpoint returns latest period 2026-12
	_, openDW, _ := th.doJSON(t, http.MethodGet, "/api/open/drinking-water", nil, "10.2.0.1")
	if openDW["data"].(map[string]any)["period"] != "2026-12" {
		t.Fatalf("expected open drinking-water period 2026-12, got %v", openDW)
	}

	// 4. Notices: kind compatibility & datetime-local (Asia/Shanghai) + RFC3339 + status->restored sets ActualEndAt
	kinds := []string{"repair", "planned", "emergency_repair", "planned_outage", "pressure_drop"}
	var createdID float64
	for i, k := range kinds {
		startStr := "2026-12-17T08:30"
		estStr := "2026-12-17T18:00:00"
		if i%2 == 1 {
			startStr = "2026-12-17T08:30:00+08:00"
			estStr = "2026-12-17T20:00"
		}
		c, nRes, nRaw := th.doJSON(t, http.MethodPost, "/api/biz/public/notices", map[string]any{
			"title":          fmt.Sprintf("测试公告-%s", k),
			"kind":           k,
			"areas":          "姑苏区测试路段",
			"startAt":        startStr,
			"estimatedEndAt": estStr,
			"waterGuarantee": "应急送水车保障",
		}, "")
		if c != http.StatusOK {
			t.Fatalf("notice kind %q failed: %d %s", k, c, nRaw)
		}
		nd := nRes["data"].(map[string]any)
		if nd["kind"] != k {
			t.Fatalf("expected kind=%q, got %v", k, nd["kind"])
		}
		if i == 0 {
			createdID = nd["id"].(float64)
			var stored PubServiceNotice
			db.First(&stored, uint(createdID))
			wantStart := time.Date(2026, 12, 17, 8, 30, 0, 0, pubShanghaiLoc)
			if !stored.StartAt.Equal(wantStart) {
				t.Fatalf("datetime-local must parse in Asia/Shanghai: got %v, want %v", stored.StartAt, wantStart)
			}
		}
	}

	// Update notice status to restored -> ActualEndAt must be set automatically
	cSt, stRes, stRaw := th.doJSON(t, http.MethodPost, fmt.Sprintf("/api/biz/public/notices/%.0f/status", createdID), map[string]any{
		"status": "restored",
		"note":   "抢修完成并已恢复供水",
	}, "")
	if cSt != http.StatusOK {
		t.Fatalf("notice status update failed: %d %s", cSt, stRaw)
	}
	stData := stRes["data"].(map[string]any)
	if stData["status"] != "restored" || stData["actualEndAt"] == nil {
		t.Fatalf("restored notice must set actualEndAt: %s", stRaw)
	}

	// Subordinate cannot modify group notice
	th.scope = pm2Scope
	if cForb, _, _ := th.doJSON(t, http.MethodPost, fmt.Sprintf("/api/biz/public/notices/%.0f/status", createdID), map[string]any{
		"status": "ongoing",
	}, ""); cForb != http.StatusForbidden {
		t.Fatalf("subordinate modifying group notice should get 403, got %d", cForb)
	}

	// 5. Appeal photos admin read with pubAppealScope isolation
	now := time.Now()
	a1 := PubAppeal{
		Code: "GS261217000001", Source: "open", Category: "污水冒溢", Location: "一厂路", Content: "内容超过十个字",
		Name: "李四", Phone: "13900001111", PlantID: 1, OrgPath: "/1/2/4/", Status: "accepted",
		AcceptedAt: now, DeadlineAt: now.Add(24 * time.Hour),
	}
	a2 := PubAppeal{
		Code: "GS261217000002", Source: "open", Category: "管网破损", Location: "二厂路", Content: "内容超过十个字",
		Name: "王五", Phone: "13900002222", PlantID: 2, OrgPath: "/1/3/5/", Status: "accepted",
		AcceptedAt: now, DeadlineAt: now.Add(24 * time.Hour),
	}
	db.Create(&a1)
	db.Create(&a2)
	db.Create(&PubAppealPhoto{
		AppealCode: a1.Code, Seq: 1, MimeType: "image/png",
		DataURL: "data:image/png;base64,iVBORw0KGgo=", CreatedAt: now,
	})

	th.scope = pm1Scope
	cPh, phRes, phRaw := th.doJSON(t, http.MethodGet, fmt.Sprintf("/api/biz/public/appeals/%d/photos", a1.ID), nil, "")
	if cPh != http.StatusOK {
		t.Fatalf("get appeal photos failed: %d %s", cPh, phRaw)
	}
	phList := phRes["data"].(map[string]any)["list"].([]any)
	if len(phList) != 1 || phList[0].(map[string]any)["mimeType"] != "image/png" {
		t.Fatalf("unexpected appeal photos response: %s", phRaw)
	}

	// pm1 cannot read pm2's appeal photos
	cPhOut, _, _ := th.doJSON(t, http.MethodGet, fmt.Sprintf("/api/biz/public/appeals/%d/photos", a2.ID), nil, "")
	if cPhOut != http.StatusNotFound {
		t.Fatalf("out-of-scope appeal photos should return 404, got %d", cPhOut)
	}
}
