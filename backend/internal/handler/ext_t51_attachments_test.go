package handler

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"swplatform/internal/auth"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type t51AttTestCtx struct {
	h      *H
	r      *gin.Engine
	dir    string
	userID uint
	role   string
	plants []uint
}

func t51AttTestEnv(t *testing.T) *t51AttTestCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	tmpDir := t.TempDir()
	t.Setenv("SW_UPLOAD_DIR", tmpDir)

	dsn := "file:t51att_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	models := append(model.All(), &BizRolePerm{}, &BizAuditLog{})
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	// 创建两张业务目标表以验证首条记录关联
	if err := db.AutoMigrate(&T48Gb5749FullReport{}, &T50GroupContract{}); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "苏州水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "城南净水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "城北再生水厂", Type: "plant"},
		{Base: model.Base{ID: 4}, Path: "/1/4/", Code: "P3", Name: "东郊再生水厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "城南净水厂", ShortName: "城南厂", Capacity: 20},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "城北再生水厂", ShortName: "城北厂", Capacity: 15},
		{Base: model.Base{ID: 3}, OrgID: 4, Name: "东郊再生水厂", ShortName: "东郊厂", Capacity: 10},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "admin", Name: "集团管理员", Perms: "*"})
	db.Create(&model.Role{Base: model.Base{ID: 2}, Code: "plant_mgr", Name: "厂站经理", Perms: ""})
	db.Create(&model.Role{Base: model.Base{ID: 3}, Code: "operator", Name: "运行班组", Perms: ""})
	db.Create(&BizRolePerm{RoleCode: "plant_mgr", Menus: "report,finance,safety", Buttons: "report.daily.approve,safety.hazard.accept"})
	db.Create(&BizRolePerm{RoleCode: "operator", Menus: "report", Buttons: "report.daily.edit"})

	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "admin_u", Name: "管理员", RoleID: 1, OrgID: 1})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "mgr_u", Name: "李经理", RoleID: 2, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 12}, Username: "op_a", Name: "王班长", RoleID: 3, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 13}, Username: "op_b", Name: "赵运行", RoleID: 3, OrgID: 2})

	db.Create(&T48Gb5749FullReport{Base: model.Base{ID: 77}, PlantID: 1, ReportCode: "GB-TEST-77"})
	db.Create(&T50GroupContract{Base: model.Base{ID: 88}, PlantID: 3, ContractNo: "HT-TEST-88"})

	ctx := &t51AttTestCtx{
		h:      &H{DB: db},
		r:      gin.New(),
		dir:    tmpDir,
		userID: 10,
		role:   "admin",
		plants: []uint{1, 2, 3},
	}
	api := ctx.r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   ctx.userID,
			Role:     ctx.role,
			Org:      orgs[0],
			RootPath: "/1/",
			PlantIDs: ctx.plants,
		})
		c.Next()
	})
	ctx.h.registerT51Attachments(api)
	return ctx
}

func t51AttUploadReq(t *testing.T, r *gin.Engine, filename string, data []byte, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if filename != "" {
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/biz/files/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func t51AttParseResp(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("非法 JSON (%d): %s", w.Code, w.Body.String())
	}
	return out
}

func TestT51AttEmptyDBGuard(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("SW_UPLOAD_DIR", tmpDir)

	if err := PolishT51AttachmentDemoData(nil); err != nil {
		t.Fatalf("nil db 应返回 nil: %v", err)
	}

	db1, err := gorm.Open(sqlite.Open("file:t51att_empty1?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT51AttachmentDemoData(db1); err != nil {
		t.Fatalf("无 plants 表应返回 nil: %v", err)
	}
	if db1.Migrator().HasTable("t51_biz_attachments") {
		t.Fatal("无 plants 表时不应创建 t51_biz_attachments 表")
	}

	db2, err := gorm.Open(sqlite.Open("file:t51att_empty2?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db2.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT51AttachmentDemoData(db2); err != nil {
		t.Fatalf("plants 0 行应返回 nil: %v", err)
	}
	if db2.Migrator().HasTable("t51_biz_attachments") {
		t.Fatal("plants 0 行时不应创建 t51_biz_attachments 表")
	}
	entries, _ := os.ReadDir(tmpDir)
	if len(entries) != 0 {
		t.Fatalf("空库守卫不应写入任何文件，实际写入 %d 项", len(entries))
	}
}

func TestT51AttPolishIdempotentAndPreview(t *testing.T) {
	ctx := t51AttTestEnv(t)

	// 再次执行验证幂等性
	if err := PolishT51AttachmentDemoData(ctx.h.DB); err != nil {
		t.Fatal(err)
	}
	var rows []T51BizAttachment
	if err := ctx.h.DB.Order("id asc").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 6 {
		t.Fatalf("期望 6 条幂等佐证附件，实际 %d", len(rows))
	}

	// 验证目标表关联到真实首条 ID
	byType := map[string]T51BizAttachment{}
	for _, r := range rows {
		byType[r.BizType] = r
	}
	if byType["gb5749"].BizID != 77 || byType["gb5749"].PlantID != 1 {
		t.Fatalf("gb5749 关联错误: %+v", byType["gb5749"])
	}
	if byType["contract"].BizID != 88 || byType["contract"].PlantID != 3 {
		t.Fatalf("contract 关联错误: %+v", byType["contract"])
	}

	// 校验 preview 响应头与 SVG XML 合法性及 SHA256
	rec := byType["gb5749"]
	req := httptest.NewRequest(http.MethodGet, "/api/biz/files/"+strconv.Itoa(int(rec.ID))+"/preview", nil)
	w := httptest.NewRecorder()
	ctx.r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("preview 期望 200，实际 %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "image/svg+xml") {
		t.Fatalf("Content-Type 异常: %s", ct)
	}
	if csp := w.Header().Get("Content-Security-Policy"); csp != "sandbox" {
		t.Fatalf("SVG preview 缺少 sandbox CSP: %q", csp)
	}
	if nosniff := w.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("缺少 nosniff: %q", nosniff)
	}
	if disp := w.Header().Get("Content-Disposition"); !strings.HasPrefix(disp, "inline") {
		t.Fatalf("preview Content-Disposition 应为 inline: %q", disp)
	}
	sum := sha256.Sum256(w.Body.Bytes())
	if hex.EncodeToString(sum[:]) != rec.Sha256Hex {
		t.Fatalf("preview 字节 SHA256 不一致")
	}
	var svgCheck any
	if err := xml.Unmarshal(w.Body.Bytes(), &svgCheck); err != nil {
		t.Fatalf("生成 SVG 非法 XML: %v", err)
	}

	// 校验 download 响应头
	reqDl := httptest.NewRequest(http.MethodGet, "/api/biz/files/"+strconv.Itoa(int(rec.ID))+"/download", nil)
	wDl := httptest.NewRecorder()
	ctx.r.ServeHTTP(wDl, reqDl)
	if wDl.Code != http.StatusOK {
		t.Fatalf("download 期望 200，实际 %d", wDl.Code)
	}
	dispDl := wDl.Header().Get("Content-Disposition")
	if !strings.HasPrefix(dispDl, "attachment; filename*=UTF-8''") {
		t.Fatalf("download Content-Disposition 异常: %q", dispDl)
	}
	if wDl.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("download 缺少 nosniff")
	}
}

func TestT51AttUploadValidationAndLargeFile(t *testing.T) {
	ctx := t51AttTestEnv(t)

	// 1. 拒绝非白名单扩展名
	for _, bad := range []string{"shell.sh", "evil.html", "malware.exe", "script.js"} {
		w := t51AttUploadReq(t, ctx.r, bad, []byte("abc"), map[string]string{"bizType": "gb5749", "bizId": "1", "plantId": "1"})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s 应被拦截 400，实际 %d: %s", bad, w.Code, w.Body.String())
		}
	}

	// 2. 拒绝空文件
	wEmpty := t51AttUploadReq(t, ctx.r, "empty.csv", []byte{}, map[string]string{"bizType": "gb5749", "bizId": "1", "plantId": "1"})
	if wEmpty.Code != http.StatusBadRequest {
		t.Fatalf("空文件应 400，实际 %d", wEmpty.Code)
	}

	// 3. 拒绝超过 10MB 文件
	tooBig := bytes.Repeat([]byte("A"), (10<<20)+1)
	wBig := t51AttUploadReq(t, ctx.r, "big.pdf", tooBig, map[string]string{"bizType": "gb5749", "bizId": "1", "plantId": "1"})
	if wBig.Code != http.StatusBadRequest {
		t.Fatalf("超 10MB 文件应 400，实际 %d: %s", wBig.Code, wBig.Body.String())
	}

	// 4. 路径穿越拦截 + SHA256 一致
	payload := []byte("fake-png-content-123456")
	wantHash := sha256.Sum256(payload)
	wantHex := hex.EncodeToString(wantHash[:])
	wTrav := t51AttUploadReq(t, ctx.r, "../../etc/passwd/../../safe_photo.png", payload, map[string]string{
		"bizType": "sec_clean", "bizId": "12", "plantId": "1", "category": "photo", "note": "现场留档",
	})
	if wTrav.Code != http.StatusOK {
		t.Fatalf("路径穿越净化后应成功 200，实际 %d: %s", wTrav.Code, wTrav.Body.String())
	}
	res := t51AttParseResp(t, wTrav)
	data := res["data"].(map[string]any)
	if data["origName"] != "safe_photo.png" {
		t.Fatalf("origName 未净化: %v", data["origName"])
	}
	if data["sha256Hex"] != wantHex {
		t.Fatalf("SHA256 不一致: got %v want %s", data["sha256Hex"], wantHex)
	}
	stored := data["storedName"].(string)
	if strings.Contains(stored, "..") {
		t.Fatalf("storedName 不得包含 ..: %s", stored)
	}
	absPath := filepath.Join(ctx.dir, filepath.FromSlash(stored))
	rel, err := filepath.Rel(ctx.dir, absPath)
	if err != nil || strings.HasPrefix(rel, "..") {
		t.Fatalf("文件落盘越界: %s", absPath)
	}

	// 5. >1MB 正常文件不被 bizAudit 截断
	bigOK := bytes.Repeat([]byte("PDFDATA!"), 200*1024) // ~1.6MB
	sumBig := sha256.Sum256(bigOK)
	wOK := t51AttUploadReq(t, ctx.r, "report_16mb.pdf", bigOK, map[string]string{
		"bizType": "contract", "bizId": "88", "plantId": "3", "category": "contract",
	})
	if wOK.Code != http.StatusOK {
		t.Fatalf("1.6MB 文件应上传成功 200，实际 %d: %s", wOK.Code, wOK.Body.String())
	}
	dOK := t51AttParseResp(t, wOK)["data"].(map[string]any)
	if int64(dOK["sizeBytes"].(float64)) != int64(len(bigOK)) {
		t.Fatalf("1.6MB 文件大小被截断: got %v want %d", dOK["sizeBytes"], len(bigOK))
	}
	if dOK["sha256Hex"] != hex.EncodeToString(sumBig[:]) {
		t.Fatalf("1.6MB 文件 SHA256 不一致")
	}

	// 验证审计日志已写入
	var auditCnt int64
	ctx.h.DB.Model(&BizAuditLog{}).Where("path = ?", "/api/biz/files/upload").Count(&auditCnt)
	if auditCnt == 0 {
		t.Fatal("上传操作应写入 biz_audit_logs 审计日志")
	}
}

func TestT51AttCrossPlantAndDeletePerms(t *testing.T) {
	ctx := t51AttTestEnv(t)

	// 先以管理员上传：厂站 2 附件、集团级(0)附件、王班长(12)在厂站 1 的附件
	wP2 := t51AttUploadReq(t, ctx.r, "p2_secret.pdf", []byte("p2-data"), map[string]string{"bizType": "sludge", "bizId": "9", "plantId": "2"})
	if wP2.Code != http.StatusOK {
		t.Fatal(wP2.Body.String())
	}
	p2ID := uint(t51AttParseResp(t, wP2)["data"].(map[string]any)["id"].(float64))

	wGrp := t51AttUploadReq(t, ctx.r, "group_doc.pdf", []byte("grp-data"), map[string]string{"bizType": "gov_package", "bizId": "9", "plantId": "0"})
	if wGrp.Code != http.StatusOK {
		t.Fatal(wGrp.Body.String())
	}
	grpID := uint(t51AttParseResp(t, wGrp)["data"].(map[string]any)["id"].(float64))

	// 切换为王班长（operator，仅管辖厂站 [1, 3]）
	ctx.userID = 12
	ctx.role = "operator"
	ctx.plants = []uint{1, 3}

	// 跨厂上传到 plantId=2 -> 403
	wCrossUp := t51AttUploadReq(t, ctx.r, "cross.png", []byte("x"), map[string]string{"bizType": "sludge", "bizId": "9", "plantId": "2"})
	if wCrossUp.Code != http.StatusForbidden {
		t.Fatalf("跨厂上传应 403，实际 %d", wCrossUp.Code)
	}

	// 列表过滤：可见集团级(0)，不可见厂站 2
	reqList := httptest.NewRequest(http.MethodGet, "/api/biz/files/?bizId=9", nil)
	wList := httptest.NewRecorder()
	ctx.r.ServeHTTP(wList, reqList)
	if wList.Code != http.StatusOK {
		t.Fatal(wList.Body.String())
	}
	listData := t51AttParseResp(t, wList)["data"].(map[string]any)
	items := listData["list"].([]any)
	var sawGrp, sawP2 bool
	for _, it := range items {
		m := it.(map[string]any)
		id := uint(m["id"].(float64))
		if id == grpID {
			sawGrp = true
		}
		if id == p2ID {
			sawP2 = true
		}
	}
	if !sawGrp || sawP2 {
		t.Fatalf("跨厂列表过滤失败: sawGrp=%v sawP2=%v", sawGrp, sawP2)
	}

	// 跨厂预览/下载/删除 -> 403
	for _, path := range []struct{ method, url string }{
		{http.MethodGet, "/api/biz/files/" + strconv.Itoa(int(p2ID)) + "/preview"},
		{http.MethodGet, "/api/biz/files/" + strconv.Itoa(int(p2ID)) + "/download"},
		{http.MethodPost, "/api/biz/files/" + strconv.Itoa(int(p2ID)) + "/delete"},
	} {
		req := httptest.NewRequest(path.method, path.url, nil)
		w := httptest.NewRecorder()
		ctx.r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s %s 应 403，实际 %d", path.method, path.url, w.Code)
		}
	}

	// 王班长上传自己文件到厂站 1
	wOwn := t51AttUploadReq(t, ctx.r, "own_evidence.jpg", []byte("own-bytes"), map[string]string{"bizType": "sec_clean", "bizId": "5", "plantId": "1"})
	if wOwn.Code != http.StatusOK {
		t.Fatal(wOwn.Body.String())
	}
	ownData := t51AttParseResp(t, wOwn)["data"].(map[string]any)
	ownID := uint(ownData["id"].(float64))
	ownPath := filepath.Join(ctx.dir, filepath.FromSlash(ownData["storedName"].(string)))

	// 切换为赵运行（同厂 operator，非上传人，无审批权限）-> 删除 403
	ctx.userID = 13
	reqDeny := httptest.NewRequest(http.MethodPost, "/api/biz/files/"+strconv.Itoa(int(ownID))+"/delete", nil)
	wDeny := httptest.NewRecorder()
	ctx.r.ServeHTTP(wDeny, reqDeny)
	if wDeny.Code != http.StatusForbidden {
		t.Fatalf("越权删除应 403，实际 %d", wDeny.Code)
	}
	if _, err := os.Stat(ownPath); err != nil {
		t.Fatalf("越权删除不应移除磁盘文件: %v", err)
	}

	// 切换为李经理（拥有 report.daily.approve）-> 可删除并清理文件
	ctx.userID = 11
	ctx.role = "plant_mgr"
	reqDel := httptest.NewRequest(http.MethodPost, "/api/biz/files/"+strconv.Itoa(int(ownID))+"/delete", nil)
	wDel := httptest.NewRecorder()
	ctx.r.ServeHTTP(wDel, reqDel)
	if wDel.Code != http.StatusOK {
		t.Fatalf("审批负责人删除应 200，实际 %d: %s", wDel.Code, wDel.Body.String())
	}
	if _, err := os.Stat(ownPath); !os.IsNotExist(err) {
		t.Fatalf("删除后磁盘文件应不存在，实际 err=%v", err)
	}
	var cnt int64
	ctx.h.DB.Model(&T51BizAttachment{}).Where("id = ?", ownID).Count(&cnt)
	if cnt != 0 {
		t.Fatal("删除后 DB 记录应不存在")
	}

	// 确认无认证请求在正式 Register 下返回 401
	fullR := gin.New()
	fullDB, err := gorm.Open(sqlite.Open("file:t51att_auth?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	_ = fullDB.AutoMigrate(&model.Org{}, &model.Plant{}, &model.User{}, &model.Role{}, &BizRolePerm{}, &BizAuditLog{}, &T51BizAttachment{})
	fullH := &H{DB: fullDB, Signer: auth.NewSigner("test-secret-t51")}
	authGrp := fullR.Group("/api", mw.Auth(fullH.Signer, fullH.DB))
	fullH.registerT51Attachments(authGrp)
	reqUnauth := httptest.NewRequest(http.MethodGet, "/api/biz/files/", nil)
	wUnauth := httptest.NewRecorder()
	fullR.ServeHTTP(wUnauth, reqUnauth)
	if wUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("无认证访问 /api/biz/files/ 应 401，实际 %d", wUnauth.Code)
	}
}
