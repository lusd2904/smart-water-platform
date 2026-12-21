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
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func sampleChunkText(n int) string {
	return strings.Repeat("水", n)
}

var testDBSeq atomic.Uint64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:kb_%s_%d?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"), testDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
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
		PlantID: 1, DocID: doc2.ID, ChunkCode: "CHK-CROSS", SeqNo: 1, OverlapPct: 10,
		Content: sampleChunkText(60), Creator: "林清", CreatorUserID: 101,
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
		PlantID: 1, DocID: doc.ID, ChunkCode: "CHK-BEFORE", SeqNo: 1, OverlapPct: 10,
		Content: sampleChunkText(60), Creator: "Alice", CreatorUserID: 10,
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

	// 切片真实字符长度与重叠率门禁（即便伪造 CharLen 也必须以正文真实 rune 数校验）
	badCases := []struct {
		name       string
		contentLen int
		forgedLen  int
		overlap    float64
	}{
		{"realLen<50_forged120", 49, 120, 10},
		{"realLen>2000_forged500", 2001, 500, 10},
		{"overlap<0", 80, 80, -0.1},
		{"overlap>30", 80, 80, 30.1},
		{"overlapNaN", 80, 80, math.NaN()},
		{"overlapInf", 80, 80, math.Inf(1)},
	}
	for i, tc := range badCases {
		c := KbChunk{
			PlantID: 1, DocID: doc.ID, ChunkCode: fmt.Sprintf("CHK-BAD-%d", i), SeqNo: i + 1,
			CharLen: tc.forgedLen, OverlapPct: tc.overlap, Content: sampleChunkText(tc.contentLen), Creator: "Alice", CreatorUserID: 10,
		}
		if err := CreateChunk(db, &c); err == nil {
			t.Fatalf("expected gate reject for %s", tc.name)
		}
	}

	// 合法切片并异人审核发布（服务端必须以真实 rune 长度覆盖传入的 CharLen）
	okChunk := KbChunk{
		PlantID: 1, DocID: doc.ID, ChunkCode: "CHK-OK-1", SeqNo: 1, CharLen: 999, OverlapPct: 30,
		Content: sampleChunkText(50), Creator: "Alice", CreatorUserID: 10,
	}
	if err := CreateChunk(db, &okChunk); err != nil {
		t.Fatalf("expected valid boundary chunk, got %v", err)
	}
	if okChunk.CharLen != 50 {
		t.Fatalf("expected server computed charLen=50, got %d", okChunk.CharLen)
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
		PlantID: 1, DocID: doc.ID, ChunkCode: "CHK-RACE-1", SeqNo: 1, OverlapPct: 10,
		Content: sampleChunkText(80), Creator: "林清", CreatorUserID: 1,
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
		PlantID: 1, DocID: doc.ID, ChunkCode: "CHK-AUD-1", SeqNo: 1, OverlapPct: 12,
		Content: sampleChunkText(90), Creator: "林清", CreatorUserID: 1,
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
		PlantID: 1, DocID: doc.ID, ChunkCode: "CHK-TS-1", SeqNo: 1, OverlapPct: 5,
		Content: sampleChunkText(70), Creator: "林清", CreatorUserID: 101,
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

func TestHTTPChunkCharLenForgeryBlocked(t *testing.T) {
	db := testDB(t)
	seedUsers(t, db)
	doc := KbDocument{
		PlantID: 1, DocCode: "DOC-FORGE-CHK", Title: "切片长度防伪造规程", DomainTag: "供水",
		VersionTag: "V1.0", ContentHash: "h-chk", Author: "林清", AuthorUserID: 101,
	}
	if err := CreateDocument(db, &doc); err != nil {
		t.Fatal(err)
	}
	if err := ApproveDocument(db, doc.ID, []uint{1}, "陈岳", 102, time.Now()); err != nil {
		t.Fatal(err)
	}

	r := newTestRouter(db, &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}})
	// 1. 短正文 + 伪造 charLen=120 必须被服务端 400 拦截
	shortPayload := fmt.Sprintf(`{"plantId":1,"docId":%d,"chunkCode":"CHK-FORGE-SHORT","seqNo":1,"charLen":120,"overlapPct":10,"content":"只有十几个字"}`, doc.ID)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t76-knowledge-base/chunks", bytes.NewBufferString(shortPayload))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for short content with forged charLen, got %d body=%s", w.Code, w.Body.String())
	}

	// 2. 合法中文正文 + 伪造 charLen=1888 -> 服务端必须计算真实 rune 数覆写
	realContent := "出厂水余氯控制目标为0.45至0.65mg/L，管网末梢余氯不得低于0.05mg/L；清水池液位低于警戒线时应联动二次加氯与调峰泵组自动切换。"
	okPayload := fmt.Sprintf(`{"plantId":1,"docId":%d,"chunkCode":"CHK-FORGE-OK","seqNo":2,"charLen":1888,"overlapPct":10,"content":%q}`, doc.ID, realContent)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t76-knowledge-base/chunks", bytes.NewBufferString(okPayload))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid content, got %d body=%s", w.Code, w.Body.String())
	}
	var respObj struct {
		Data KbChunk `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &respObj); err != nil {
		t.Fatal(err)
	}
	wantLen := utf8.RuneCountInString(realContent)
	if respObj.Data.CharLen != wantLen {
		t.Fatalf("expected charLen=%d, got %d", wantLen, respObj.Data.CharLen)
	}
}

func TestDuplicateCorrectionBlockedAndLegacySiblingsMergedForAuditLock(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "一厂"}).Error; err != nil {
		t.Fatal(err)
	}
	doc := KbDocument{
		PlantID: 1, DocCode: "DOC-DOS-1", Title: "防死锁规程", DomainTag: "供水",
		VersionTag: "V1.0", ContentHash: "h-dos", Author: "林清", AuthorUserID: 1,
	}
	if err := CreateDocument(db, &doc); err != nil {
		t.Fatal(err)
	}
	if err := ApproveDocument(db, doc.ID, []uint{1}, "陈岳", 2, time.Now()); err != nil {
		t.Fatal(err)
	}
	chunk := KbChunk{
		PlantID: 1, DocID: doc.ID, ChunkCode: "CHK-DOS-1", SeqNo: 1, OverlapPct: 10,
		Content: sampleChunkText(75), Creator: "林清", CreatorUserID: 1,
	}
	if err := CreateChunk(db, &chunk); err != nil {
		t.Fatal(err)
	}
	if err := PublishChunk(db, chunk.ID, []uint{1}, "陈岳", 2, time.Now()); err != nil {
		t.Fatal(err)
	}

	c1 := KbCorrection{
		PlantID: 1, ChunkID: chunk.ID, CorrectionNo: "COR-DOS-1",
		HallucinationDesc: "误答参数1", FixedText: "正确参数1", Reporter: "许安", ReporterUserID: 3,
	}
	if err := CreateCorrection(db, &c1); err != nil {
		t.Fatal(err)
	}
	// 同切片重复提交待核准纠偏单必须被拦截
	c2 := KbCorrection{
		PlantID: 1, ChunkID: chunk.ID, CorrectionNo: "COR-DOS-2",
		HallucinationDesc: "误答参数2", FixedText: "正确参数2", Reporter: "周明", ReporterUserID: 4,
	}
	if err := CreateCorrection(db, &c2); err == nil {
		t.Fatal("expected duplicate pending correction on same chunk to be blocked")
	}

	// 模拟历史遗留的同切片第二条待核准纠偏单
	now := time.Now()
	legacy := KbCorrection{
		PlantID: 1, ChunkID: chunk.ID, CorrectionNo: "COR-DOS-LEGACY",
		HallucinationDesc: "历史遗留重复单", FixedText: "历史修正", Reporter: "周明", ReporterUserID: 4,
		Status: corrStatusPending, ReportedAt: &now,
	}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}

	audit := KbMonthAudit{PlantID: 1, PeriodMonth: "2026-12", Creator: "沈静", CreatorUserID: 5}
	if err := CreateMonthAudit(db, &audit); err != nil {
		t.Fatal(err)
	}
	// 核准 c1 锁切片时，必须原子把遗留待核准单归并置为已驳回
	if err := ApproveCorrection(db, c1.ID, []uint{1}, "陈岳", 2, time.Now()); err != nil {
		t.Fatalf("approve c1 failed: %v", err)
	}
	var gotLegacy KbCorrection
	if err := db.First(&gotLegacy, legacy.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotLegacy.Status != corrStatusRejected || gotLegacy.ResolvedAt == nil || gotLegacy.Reviewer != "陈岳" {
		t.Fatalf("expected legacy sibling correction closed as %s, got %+v", corrStatusRejected, gotLegacy)
	}
	// 归并关闭后，月度抽检应可正常定稿，不存在全厂永久死锁
	if err := LockMonthAudit(db, audit.ID, []uint{1}, "陈岳", 2, time.Now()); err != nil {
		t.Fatalf("expected audit lock to succeed after sibling corrections closed, got %v", err)
	}
}

func TestConcurrentCreateCorrectionAndLockMonthAudit(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "并发厂"}).Error; err != nil {
		t.Fatal(err)
	}
	doc := KbDocument{
		PlantID: 1, DocCode: "DOC-CONC-AUD", Title: "并发抽检规程", DomainTag: "污水",
		VersionTag: "V1.0", ContentHash: "h-ca", Author: "林清", AuthorUserID: 1,
	}
	if err := CreateDocument(db, &doc); err != nil {
		t.Fatal(err)
	}
	if err := ApproveDocument(db, doc.ID, []uint{1}, "陈岳", 2, time.Now()); err != nil {
		t.Fatal(err)
	}
	chunk := KbChunk{
		PlantID: 1, DocID: doc.ID, ChunkCode: "CHK-CONC-AUD", SeqNo: 1, OverlapPct: 10,
		Content: sampleChunkText(80), Creator: "林清", CreatorUserID: 1,
	}
	if err := CreateChunk(db, &chunk); err != nil {
		t.Fatal(err)
	}
	if err := PublishChunk(db, chunk.ID, []uint{1}, "陈岳", 2, time.Now()); err != nil {
		t.Fatal(err)
	}
	audit := KbMonthAudit{PlantID: 1, PeriodMonth: "2026-12", Creator: "沈静", CreatorUserID: 5}
	if err := CreateMonthAudit(db, &audit); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var corrErr, lockErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		c := KbCorrection{
			PlantID: 1, ChunkID: chunk.ID, CorrectionNo: "COR-CONC-LOCK",
			HallucinationDesc: "并发上报幻觉", FixedText: "标准值", Reporter: "许安", ReporterUserID: 3,
		}
		corrErr = CreateCorrection(db, &c)
	}()
	go func() {
		defer wg.Done()
		lockErr = LockMonthAudit(db, audit.ID, []uint{1}, "陈岳", 2, time.Now())
	}()
	wg.Wait()

	if corrErr != nil {
		t.Fatalf("create correction failed: %v", corrErr)
	}
	// 两者按行锁串行化：若纠偏单先落库，则月报定稿必被拒；若月报先定稿，则无待核准纠偏单时完成锁定且后续纠偏单仍成功登记
	var gotAudit KbMonthAudit
	if err := db.First(&gotAudit, audit.ID).Error; err != nil {
		t.Fatal(err)
	}
	if lockErr == nil && gotAudit.Status != auditStatusLocked {
		t.Fatalf("expected locked audit when lockErr is nil, got %+v", gotAudit)
	}
	if lockErr != nil && gotAudit.Status != auditStatusDraft {
		t.Fatalf("expected draft audit when lockErr != nil, got %+v", gotAudit)
	}
}

func TestPutEndpointsCheckEmptyScopeBeforeActor(t *testing.T) {
	db := testDB(t)
	rEmpty := newTestRouter(db, &mw.Scope{UserID: 9999, Role: "operator", PlantIDs: []uint{}})
	for _, path := range []string{
		"/api/biz/t76-knowledge-base/docs/1/approve",
		"/api/biz/t76-knowledge-base/chunks/1/publish",
		"/api/biz/t76-knowledge-base/corrections/1/approve",
		"/api/biz/t76-knowledge-base/audits/1/lock",
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, path, bytes.NewBufferString(`{}`))
		req.Header.Set("Content-Type", "application/json")
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for %s with empty scope, got %d body=%s", path, w.Code, w.Body.String())
		}
	}
}
