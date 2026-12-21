package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

var t29i14DBSeq atomic.Uint64

func t29i14OpenMemDB(t *testing.T) *gorm.DB {
	t.Helper()
	name := strings.ReplaceAll(t.Name(), "/", "_")
	dsn := fmt.Sprintf("file:t29i14_%s_%d?mode=memory&cache=shared", name, t29i14DBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&PubScience{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ShutdownAll()
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func t29i14SeedScience(t *testing.T, db *gorm.DB, title string, views int) PubScience {
	t.Helper()
	s := PubScience{Title: title, Category: "水质知识", Summary: "摘要", Content: "正文", Status: "published", Views: views}
	if err := db.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

func t29i14StoredViews(t *testing.T, db *gorm.DB, id uint) int {
	t.Helper()
	var s PubScience
	if err := db.First(&s, id).Error; err != nil {
		t.Fatal(err)
	}
	return s.Views
}

func t29i14PendingCount(db *gorm.DB) int {
	pubScienceViews.Lock()
	defer pubScienceViews.Unlock()
	return t29i14PendingScienceViewsLocked(db)
}

func t29i14ScienceEngine(h *H) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/science", h.pubOpenScienceList)
	r.GET("/science/:id", h.pubOpenScienceDetail)
	return r
}

func t29i14HitDetail(t *testing.T, r http.Handler, id uint) int {
	t.Helper()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/science/%d", id), nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		Data struct {
			Views int `json:"views"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Data.Views
}

func t29i14ListViews(t *testing.T, r http.Handler, id uint) int {
	t.Helper()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/science", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		Data []struct {
			ID    uint `json:"id"`
			Views int  `json:"views"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, row := range body.Data {
		if row.ID == id {
			return row.Views
		}
	}
	t.Fatalf("list missing id %d", id)
	return 0
}

func Test_t29i14ViewsStayInMemoryUntilShutdown(t *testing.T) {
	db := t29i14OpenMemDB(t)
	science := t29i14SeedScience(t, db, "停机前不落库", 3)
	h := &H{DB: db}
	r := t29i14ScienceEngine(h)
	const n = 5
	for i := 1; i <= n; i++ {
		if got := t29i14HitDetail(t, r, science.ID); got != 3+i {
			t.Fatalf("detail views=%d, want %d", got, 3+i)
		}
	}
	if got := t29i14StoredViews(t, db, science.ID); got != 3 {
		t.Fatalf("wrote views before shutdown: %d", got)
	}
	if got := t29i14ListViews(t, r, science.ID); got != 3+n {
		t.Fatalf("list views=%d, want pending overlay %d", got, 3+n)
	}
	if got := t29i14StoredViews(t, db, science.ID); got != 3 {
		t.Fatalf("list overlay wrote the database: %d", got)
	}
	ShutdownAll()
	if got := t29i14StoredViews(t, db, science.ID); got != 3+n {
		t.Fatalf("shutdown views=%d, want %d", got, 3+n)
	}
	flushPubScienceViews(db)
	if got := t29i14StoredViews(t, db, science.ID); got != 3+n {
		t.Fatalf("second flush double-counted: %d", got)
	}
	if got := t29i14PendingCount(db); got != 0 {
		t.Fatalf("pending left after shutdown: %d", got)
	}
}

func Test_t29i14ViewsFlushWhenBatchReachesThreshold(t *testing.T) {
	db := t29i14OpenMemDB(t)
	const base = 10
	science := t29i14SeedScience(t, db, "达到阈值批量落库", base)
	h := &H{DB: db}
	r := t29i14ScienceEngine(h)
	last := 0
	for i := 1; i < t29i14ScienceViewFlushBatch; i++ {
		last = t29i14HitDetail(t, r, science.ID)
	}
	if last != base+t29i14ScienceViewFlushBatch-1 {
		t.Fatalf("detail before threshold=%d", last)
	}
	if got := t29i14StoredViews(t, db, science.ID); got != base {
		t.Fatalf("flushed before threshold: stored=%d", got)
	}
	if got := t29i14PendingCount(db); got != t29i14ScienceViewFlushBatch-1 {
		t.Fatalf("pending=%d, want %d", got, t29i14ScienceViewFlushBatch-1)
	}
	got := t29i14HitDetail(t, r, science.ID)
	if got != base+t29i14ScienceViewFlushBatch {
		t.Fatalf("detail at threshold=%d", got)
	}
	if stored := t29i14StoredViews(t, db, science.ID); stored != base+t29i14ScienceViewFlushBatch {
		t.Fatalf("batch stored=%d", stored)
	}
	if pending := t29i14PendingCount(db); pending != 0 {
		t.Fatalf("pending after batch=%d", pending)
	}
	extra := t29i14HitDetail(t, r, science.ID)
	if extra != base+t29i14ScienceViewFlushBatch+1 {
		t.Fatalf("detail after batch=%d", extra)
	}
	if stored := t29i14StoredViews(t, db, science.ID); stored != base+t29i14ScienceViewFlushBatch {
		t.Fatalf("single view after batch wrote the database: %d", stored)
	}
	ShutdownAll()
	if stored := t29i14StoredViews(t, db, science.ID); stored != base+t29i14ScienceViewFlushBatch+1 {
		t.Fatalf("remainder after shutdown=%d", stored)
	}
}

func Test_t29i14BatchFlushesEveryPendingArticle(t *testing.T) {
	db := t29i14OpenMemDB(t)
	a := t29i14SeedScience(t, db, "甲", 1)
	b := t29i14SeedScience(t, db, "乙", 2)
	h := &H{DB: db}
	r := t29i14ScienceEngine(h)
	const aHits = 40
	bHits := t29i14ScienceViewFlushBatch - aHits - 1
	for i := 0; i < aHits; i++ {
		t29i14HitDetail(t, r, a.ID)
	}
	for i := 0; i < bHits; i++ {
		t29i14HitDetail(t, r, b.ID)
	}
	if got := t29i14StoredViews(t, db, a.ID); got != 1 {
		t.Fatalf("article A stored early: %d", got)
	}
	if got := t29i14StoredViews(t, db, b.ID); got != 2 {
		t.Fatalf("article B stored early: %d", got)
	}
	t29i14HitDetail(t, r, b.ID)
	if got := t29i14StoredViews(t, db, a.ID); got != 1+aHits {
		t.Fatalf("article A batch=%d", got)
	}
	if got := t29i14StoredViews(t, db, b.ID); got != 2+bHits+1 {
		t.Fatalf("article B batch=%d", got)
	}
}

func Test_t29i14ConcurrentViewsDoNotWriteUntilShutdown(t *testing.T) {
	db := t29i14OpenMemDB(t)
	science := t29i14SeedScience(t, db, "并发累加", 7)
	h := &H{DB: db}
	r := t29i14ScienceEngine(h)
	const n = 32
	var wg sync.WaitGroup
	seen := make(chan int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/science/%d", science.ID), nil))
			if w.Code != http.StatusOK {
				t.Errorf("status %d: %s", w.Code, w.Body.String())
				return
			}
			var body struct {
				Data struct {
					Views int `json:"views"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Error(err)
				return
			}
			seen <- body.Data.Views
		}()
	}
	wg.Wait()
	close(seen)
	got := map[int]bool{}
	for v := range seen {
		got[v] = true
	}
	for v := 8; v < 8+n; v++ {
		if !got[v] {
			t.Fatalf("missing views=%d in %#v", v, got)
		}
	}
	if stored := t29i14StoredViews(t, db, science.ID); stored != 7 {
		t.Fatalf("concurrent views wrote the database: %d", stored)
	}
	ShutdownAll()
	if stored := t29i14StoredViews(t, db, science.ID); stored != 7+n {
		t.Fatalf("shutdown views=%d", stored)
	}
}

func Test_t29i14OpenRoutesFlushOnShutdownWithoutTicker(t *testing.T) {
	src, err := os.ReadFile("ext_public_open.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "NewTicker") || strings.Contains(string(src), "time.Tick") {
		t.Fatal("科普浏览计数不得再用定时器刷库")
	}
	db := t29i14OpenMemDB(t)
	science := t29i14SeedScience(t, db, "路由注册停机落库", 4)
	h := &H{DB: db}
	r := gin.New()
	gin.SetMode(gin.TestMode)
	h.pubRegisterOpen(r.Group("/open"))
	pubScienceViews.Lock()
	if pubScienceViews.pending[db] == nil {
		pubScienceViews.pending[db] = map[uint]int{}
	}
	pubScienceViews.pending[db][science.ID] = 6
	pubScienceViews.Unlock()
	if got := t29i14StoredViews(t, db, science.ID); got != 4 {
		t.Fatalf("manual pending wrote early: %d", got)
	}
	ShutdownAll()
	if got := t29i14StoredViews(t, db, science.ID); got != 10 {
		t.Fatalf("route shutdown flush=%d, want 10", got)
	}
}

func Test_t29i14PendingIsolatedByDatabase(t *testing.T) {
	db1 := t29i14OpenMemDB(t)
	db2 := t29i14OpenMemDB(t)
	a := t29i14SeedScience(t, db1, "库一", 5)
	b := t29i14SeedScience(t, db2, "库二", 5)
	r1 := t29i14ScienceEngine(&H{DB: db1})
	r2 := t29i14ScienceEngine(&H{DB: db2})
	for i := 0; i < 3; i++ {
		t29i14HitDetail(t, r1, a.ID)
	}
	for i := 0; i < 2; i++ {
		t29i14HitDetail(t, r2, b.ID)
	}
	flushPubScienceViews(db1)
	if got := t29i14StoredViews(t, db1, a.ID); got != 8 {
		t.Fatalf("db1=%d", got)
	}
	if got := t29i14StoredViews(t, db2, b.ID); got != 5 {
		t.Fatalf("db2 flushed with db1: %d", got)
	}
	ShutdownAll()
	if got := t29i14StoredViews(t, db2, b.ID); got != 7 {
		t.Fatalf("db2 after shutdown=%d", got)
	}
}

func Test_t29i14FailedFlushKeepsPending(t *testing.T) {
	db := t29i14OpenMemDB(t)
	science := t29i14SeedScience(t, db, "写失败保留", 2)
	h := &H{DB: db}
	r := t29i14ScienceEngine(h)
	for i := 0; i < 3; i++ {
		t29i14HitDetail(t, r, science.ID)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err = sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	flushPubScienceViews(db)
	pubScienceViews.Lock()
	left := pubScienceViews.pending[db][science.ID]
	pubScienceViews.Unlock()
	if left != 3 {
		t.Fatalf("pending after failed flush=%d, want 3", left)
	}
}
