package knowledgebase

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:kb_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedUsers(t *testing.T, db *gorm.DB) {
	t.Helper()
	users := []model.User{
		{Base: model.Base{ID: 101}, Username: "alice", Name: "林清"},
		{Base: model.Base{ID: 102}, Username: "bob", Name: "陈岳"},
		{Base: model.Base{ID: 103}, Username: "alice_dup", Name: " 林清 "},
	}
	for _, u := range users {
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func newTestRouter(db *gorm.DB, sc *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/biz/t76-knowledge-base", func(c *gin.Context) {
		if sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(g, db)
	return r
}

func TestPlantScopeIsolationAndEmptyScopeBehavior(t *testing.T) {
	db := testDB(t)
	seedUsers(t, db)
	doc1 := KbDocument{PlantID: 1, DocCode: "DOC-P1", Title: "一厂规程", DomainTag: "供水", VersionTag: "V1.0", ContentHash: "h1", Author: "林清", AuthorUserID: 101}
	doc2 := KbDocument{PlantID: 2, DocCode: "DOC-P2", Title: "二厂规程", DomainTag: "污水", VersionTag: "V1.0", ContentHash: "h2", Author: "林清", AuthorUserID: 101}
	if err := CreateDocument(db, &doc1); err != nil {
		t.Fatal(err)
	}
	if err := CreateDocument(db, &doc2); err != nil {
		t.Fatal(err)
	}

	// 1. 缺失 scope -> 403
	rNoScope := newTestRouter(db, nil)
	w := httptest.NewRecorder()
	rNoScope.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t76-knowledge-base/docs", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without scope, got %d body=%s", w.Code, w.Body.String())
	}

	// 2. 非 admin 空范围查询 -> 走 1 = 0 返回空集 200
	rEmpty := newTestRouter(db, &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{}})
	w = httptest.NewRecorder()
	rEmpty.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t76-knowledge-base/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 empty list for empty operator scope, got %d body=%s", w.Code, w.Body.String())
	}
	var listResp struct {
		Code int `json:"code"`
		Data struct {
			List []KbDocument `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 0 {
		t.Fatalf("expected 0 docs for empty scope, got %d", len(listResp.Data.List))
	}

	// 3. 非 admin 空范围写入 -> 403
	body := `{"plantId":1,"docCode":"DOC-EMPTY","title":"越权","domainTag":"供水","versionTag":"V1","contentHash":"abc"}`
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t76-knowledge-base/docs", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rEmpty.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 write for empty scope, got %d body=%s", w.Code, w.Body.String())
	}

	// 4. 单厂站操作员跨厂站查询与跨厂站写 -> 403，本厂站查询仅见本厂站
	rPlant1 := newTestRouter(db, &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}})
	w = httptest.NewRecorder()
	rPlant1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t76-knowledge-base/docs?plantId=2", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 cross-plant query, got %d", w.Code)
	}
	w = httptest.NewRecorder()
	rPlant1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t76-knowledge-base/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 plant1 query, got %d", w.Code)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 1 || listResp.Data.List[0].PlantID != 1 {
		t.Fatalf("plant isolation leaked: %+v", listResp.Data.List)
	}

	// 5. 跨厂站关联 DocID 禁止切片
	if err := ApproveDocument(db, doc2.ID, []uint{2}, "陈岳", 102, time.Now()); err != nil {
		t.Fatal(err)
	}
	crossChunk := KbChunk{
		PlantID: 1, DocID: doc2.ID, ChunkCode: "CHK-CROSS", SeqNo: 1, CharLen: 120, OverlapPct: 10,
		Content: "跨厂站关联文档测试切片内容，长度满足基础要求。", Creator: "林清", CreatorUserID: 101,
	}
	if err := CreateChunk(db, &crossChunk); err == nil {
		t.Fatal("expected cross-plant docId chunk creation to fail")
	}
}

func TestUnapprovedDocCannotChunkAndChunkGates(t *testing.T) {
	db := testDB(t)
	doc := KbDocument{
		PlantID: 1, DocCode: "DOC-GATE-1", Title: "水厂滤池反冲洗规程", DomainTag: "供水",
		VersionTag: "V1.0", ContentHash: "hash1", Author: "Alice", AuthorUserID: 10,
	}
	if err := CreateDocument(db, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Status != docStatusPending {
		t.Fatalf("unexpected doc status: %s", doc.Status)
	}

	// 未生效文档禁止切片
	err := CreateChunk(db, &KbChunk{
		PlantID: 1, DocID: doc.ID, ChunkCode: "CHK-BEFORE", SeqNo: 1, CharLen: 100, OverlapPct: 10,
		Content: "测试切片内容", Creator: "Alice", CreatorUserID: 10,
	})
	if err == nil {
		t.Fatal("expected unapproved doc to reject chunk creation")
	}

	// 异人双签：同 UserID 拒绝、同姓名大小写空格兜底拒绝
	if err := ApproveDocument(db, doc.ID, []uint{1}, "Bob", 10, time.Now()); err == nil {
		t.Fatal("same userId approved doc")
	}
	if err := ApproveDocument(db, doc.ID, []uint{1}, " alice ", 20, time.Now()); err == nil {
		t.Fatal("same folded name approved doc")
	}
	if err := ApproveDocument(db, doc.ID, []uint{1}, "Bob", 20, time.Now()); err != nil {
		t.Fatalf("expected valid approval, got %v", err)
	}

	// 切片字符长度与重叠率门禁
	badCases := []struct {
		name    string
		charLen int
		overlap float64
	}{
		{"charLen<50", 49, 10},
		{"charLen>2000", 2001, 10},
		{"overlap<0", 120, -0.1},
		{"overlap>30", 120, 30.1},
		{"overlapNaN", 120, math.NaN()},
		{"overlapInf", 120, math.Inf(1)},
	}
	for i, tc := range badCases {
		c := KbChunk{
			PlantID: 1, DocID: doc.ID, ChunkCode: fmt.Sprintf("CHK-BAD-%d", i), SeqNo: i + 1,
			CharLen: tc.charLen, OverlapPct: tc.overlap, Content: "水务规程切片测试内容", Creator: "Alice", CreatorUserID: 10,
		}
		if err := CreateChunk(db, &c); err == nil {
			t.Fatalf("expected gate reject for %s", tc.name)
		}
	}

	// 合法切片并异人审核发布
	okChunk := KbChunk{
		PlantID: 1, DocID: doc.ID, ChunkCode: "CHK-OK-1", SeqNo: 1, CharLen: 50, OverlapPct: 30,
		Content: "合法边界值切片内容测试", Creator: "Alice", CreatorUserID: 10,
	}
	if err := CreateChunk(db, &okChunk); err != nil {
		t.Fatalf("expected valid boundary chunk, got %v", err)
	}
	if err := PublishChunk(db, okChunk.ID, []uint{1}, "ALICE", 20, time.Now()); err == nil {
		t.Fatal("same-name publisher accepted")
	}
	if err := PublishChunk(db, okChunk.ID, []uint{1}, "Bob", 20, time.Now()); err != nil {
		t.Fatalf("expected chunk publish success, got %v", err)
	}
}

func TestCorrectionAtomicLockAndConcurrentRaceApproval(t *testing.T) {
	db := testDB(t)
	doc := KbDocument{
		PlantID: 1, DocCode: "DOC-RACE", Title: "精确曝气规程", DomainTag: "污水",
		VersionTag: "V1.0", ContentHash: "h-race", Author: "林清", AuthorUserID: 1,
	}
	if err := CreateDocument(db, &doc); err != nil {
		t.Fatal(err)
	}
	// 并发审签文档：仅允许 1 个 goroutine 成功
	var wg sync.WaitGroup
	var mu sync.Mutex
	docOK := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if ApproveDocument(db, doc.ID, []uint{1}, fmt.Sprintf("审签员%d", idx), uint(50+idx), time.Now()) == nil {
				mu.Lock()
				docOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if docOK != 1 {
		t.Fatalf("expected exactly 1 concurrent doc approval, got %d", docOK)
	}

	chunk := KbChunk{
		PlantID: 1, DocID: doc.ID, ChunkCode: "CHK-RACE-1", SeqNo: 1, CharLen: 200, OverlapPct: 10,
		Content: "好氧池溶解氧控制基准内容", Creator: "林清", CreatorUserID: 1,
	}
	if err := CreateChunk(db, &chunk); err != nil {
		t.Fatal(err)
	}
	if err := PublishChunk(db, chunk.ID, []uint{1}, "陈岳", 2, time.Now()); err != nil {
		t.Fatal(err)
	}

	corr := KbCorrection{
		PlantID: 1, ChunkID: chunk.ID, CorrectionNo: "COR-RACE-1",
		HallucinationDesc: "溶解氧下限误答为0.3mg/L", FixedText: "正确下限为1.2mg/L",
		Reporter: "许安", ReporterUserID: 3,
	}
	if err := CreateCorrection(db, &corr); err != nil {
		t.Fatal(err)
	}

	// 同人核准拒绝
	if err := ApproveCorrection(db, corr.ID, []uint{1}, "许安", 99, time.Now()); err == nil {
		t.Fatal("same reporter name approved correction")
	}

	// 并发核准纠偏单并原子锁定切片：仅 1 个 goroutine 成功
	corrOK := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if ApproveCorrection(db, corr.ID, []uint{1}, fmt.Sprintf("核准人%d", idx), uint(100+idx), time.Now()) == nil {
				mu.Lock()
				corrOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if corrOK != 1 {
		t.Fatalf("expected exactly 1 concurrent correction approval, got %d", corrOK)
	}

	var gotCorr KbCorrection
	var gotChunk KbChunk
	db.First(&gotCorr, corr.ID)
	db.First(&gotChunk, chunk.ID)
	if gotCorr.Status != corrStatusLocked || gotCorr.ResolvedAt == nil {
		t.Fatalf("correction not locked properly: %+v", gotCorr)
	}
	if gotChunk.Status != chunkStatusLocked || gotChunk.LockedAt == nil {
		t.Fatalf("chunk not atomically locked: %+v", gotChunk)
	}
}

func TestOpenCorrectionBlocksMonthAuditLock(t *testing.T) {
	db := testDB(t)
	doc := KbDocument{
		PlantID: 1, DocCode: "DOC-AUD-1", Title: "管网调度手册", DomainTag: "排水",
		VersionTag: "V1.0", ContentHash: "h-aud", Author: "林清", AuthorUserID: 1,
	}
	if err := CreateDocument(db, &doc); err != nil {
		t.Fatal(err)
	}
	if err := ApproveDocument(db, doc.ID, []uint{1}, "陈岳", 2, time.Now()); err != nil {
		t.Fatal(err)
	}
	chunk := KbChunk{
		PlantID: 1, DocID: doc.ID, ChunkCode: "CHK-AUD-1", SeqNo: 1, CharLen: 300, OverlapPct: 12,
		Content: "强降雨期间排水泵站预抽空联动要求", Creator: "林清", CreatorUserID: 1,
	}
	if err := CreateChunk(db, &chunk); err != nil {
		t.Fatal(err)
	}
	if err := PublishChunk(db, chunk.ID, []uint{1}, "陈岳", 2, time.Now()); err != nil {
		t.Fatal(err)
	}
	corr := KbCorrection{
		PlantID: 1, ChunkID: chunk.ID, CorrectionNo: "COR-AUD-1",
		HallucinationDesc: "误答液位阈值", FixedText: "准确阈值应为4.2米",
		Reporter: "许安", ReporterUserID: 3,
	}
	if err := CreateCorrection(db, &corr); err != nil {
		t.Fatal(err)
	}
	audit := KbMonthAudit{PlantID: 1, PeriodMonth: "2026-12", Creator: "沈静", CreatorUserID: 4}
	if err := CreateMonthAudit(db, &audit); err != nil {
		t.Fatal(err)
	}
	if audit.DocCount != 1 || audit.PublishedChunkCount != 1 || audit.OpenCorrectionCount != 1 {
		t.Fatalf("unexpected audit counts: %+v", audit)
	}

	// 同厂站仍有待核准纠偏单 -> 拒绝锁定月报
	if err := LockMonthAudit(db, audit.ID, []uint{1}, "陈岳", 2, time.Now()); err == nil {
		t.Fatal("expected month audit lock to be rejected while open corrections exist")
	}

	// 核准闭环纠偏单后，同人审批仍拒绝，异人审批锁定成功
	if err := ApproveCorrection(db, corr.ID, []uint{1}, "陈岳", 2, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := LockMonthAudit(db, audit.ID, []uint{1}, "沈静", 5, time.Now()); err == nil {
		t.Fatal("same creator name locked audit")
	}
	if err := LockMonthAudit(db, audit.ID, []uint{1}, "陈岳", 2, time.Now()); err != nil {
		t.Fatalf("expected audit lock success after correction closed, got %v", err)
	}
	var got KbMonthAudit
	db.First(&got, audit.ID)
	if got.Status != auditStatusLocked || got.OpenCorrectionCount != 0 || got.LockedAt == nil {
		t.Fatalf("unexpected locked audit: %+v", got)
	}
}

func TestFutureTimestampRejectionAndDTOForgeryDefense(t *testing.T) {
	db := testDB(t)
	seedUsers(t, db)
	doc := KbDocument{
		PlantID: 1, DocCode: "DOC-TS-1", Title: "安环手册", DomainTag: "安环",
		VersionTag: "V1.0", ContentHash: "h-ts", Author: "林清", AuthorUserID: 101,
	}
	if err := CreateDocument(db, &doc); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(5 * time.Minute)
	if err := ApproveDocument(db, doc.ID, []uint{1}, "陈岳", 102, future); err == nil {
		t.Fatal("expected future approve timestamp to be rejected")
	}
	if err := ApproveDocument(db, doc.ID, []uint{1}, "陈岳", 102, time.Now()); err != nil {
		t.Fatal(err)
	}
	chunk := KbChunk{
		PlantID: 1, DocID: doc.ID, ChunkCode: "CHK-TS-1", SeqNo: 1, CharLen: 150, OverlapPct: 5,
		Content: "有限空间气体检测规范", Creator: "林清", CreatorUserID: 101,
	}
	if err := CreateChunk(db, &chunk); err != nil {
		t.Fatal(err)
	}
	if err := PublishChunk(db, chunk.ID, []uint{1}, "陈岳", 102, future); err == nil {
		t.Fatal("expected future publish timestamp to be rejected")
	}
	if err := PublishChunk(db, chunk.ID, []uint{1}, "陈岳", 102, time.Now()); err != nil {
		t.Fatal(err)
	}

	// engine 层拦截未来 ReportedAt
	badCorr := KbCorrection{
		PlantID: 1, ChunkID: chunk.ID, CorrectionNo: "COR-FUTURE",
		HallucinationDesc: "误答氧含量", FixedText: "氧含量须19.5%-23.5%",
		Reporter: "林清", ReporterUserID: 101, ReportedAt: &future,
	}
	if err := CreateCorrection(db, &badCorr); err == nil {
		t.Fatal("expected future ReportedAt to be rejected by engine")
	}

	// HTTP 层 DTO 防伪造：传入伪造 id/status/reviewer/reportedAt，全部被忽略并强制服务端覆写
	r := newTestRouter(db, &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}})
	forgedPayload := fmt.Sprintf(`{
		"id": 9999,
		"plantId": 1,
		"chunkId": %d,
		"correctionNo": "COR-HTTP-FORGE",
		"hallucinationDesc": "误答限值",
		"fixedText": "按国标执行",
		"status": "已纠偏锁定",
		"reporter": "伪造上报人",
		"reviewer": "伪造核准人",
		"reportedAt": "%s"
	}`, chunk.ID, future.Format(time.RFC3339))
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t76-knowledge-base/corrections", bytes.NewBufferString(forgedPayload))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 with server-overwritten DTO fields, got %d body=%s", w.Code, w.Body.String())
	}
	var respObj struct {
		Data KbCorrection `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &respObj); err != nil {
		t.Fatal(err)
	}
	got := respObj.Data
	if got.ID == 9999 || got.Status != corrStatusPending || got.Reporter != "林清" || got.Reviewer != "" || got.ReportedAt == nil || got.ReportedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("DTO forgery not blocked: %+v", got)
	}
}

func TestPolishDemoDataIsIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{OrgID: 1, Name: "城东水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{OrgID: 2, Name: "城南污水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	expected := []struct {
		model any
		want  int64
	}{
		{&KbDocument{}, 4},
		{&KbChunk{}, 4},
		{&KbCorrection{}, 2},
		{&KbMonthAudit{}, 2},
	}
	for _, tc := range expected {
		var cnt int64
		if err := db.Model(tc.model).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != tc.want {
			t.Fatalf("non-idempotent %T: got %d want %d", tc.model, cnt, tc.want)
		}
	}

	// 验证软删除记录存在时，tx.Unscoped().FirstOrCreate 依然幂等无唯一键冲突
	if err := db.Where("doc_code = ?", "KB-DOC-001-A").Delete(&KbDocument{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("PolishDemoData failed with soft-deleted record: %v", err)
	}
}
