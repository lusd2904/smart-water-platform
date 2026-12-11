package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// 视窗参数：合法值通过，非数字 / NaN / Inf / 越界 / 反向一律拒绝
func TestDrParseBBox(t *testing.T) {
	cases := []struct {
		name       string
		w, s, e, n string
		want       bool
	}{
		{"合法", "120.5", "31.2", "120.8", "31.4", true},
		{"空串", "", "31.2", "120.8", "31.4", false},
		{"非数字", "abc", "31.2", "120.8", "31.4", false},
		{"NaN", "NaN", "31.2", "120.8", "31.4", false},
		{"Inf", "120.5", "31.2", "+Inf", "31.4", false},
		{"西大于东", "121", "31.2", "120.8", "31.4", false},
		{"南等于北", "120.5", "31.4", "120.8", "31.4", false},
		{"经度越界", "-181", "31.2", "120.8", "31.4", false},
		{"纬度越界", "120.5", "31.2", "120.8", "91", false},
	}
	for _, c := range cases {
		w, s, e, n, ok := drParseBBox(c.w, c.s, c.e, c.n)
		if ok != c.want {
			t.Fatalf("%s: 期望 ok=%v，实际 %v", c.name, c.want, ok)
		}
		if ok && (w != 120.5 || s != 31.2 || e != 120.8 || n != 31.4) {
			t.Fatalf("%s: 解析值不符 %v %v %v %v", c.name, w, s, e, n)
		}
	}
}

// 限量：缺省 3000，上限 8000，非法值回落缺省
func TestDrManholeLimit(t *testing.T) {
	cases := map[string]int{
		"":      drManholeDefaultLimit,
		"abc":   drManholeDefaultLimit,
		"0":     drManholeDefaultLimit,
		"-5":    drManholeDefaultLimit,
		"500":   500,
		"8000":  8000,
		"99999": drManholeMaxLimit,
	}
	for in, want := range cases {
		if got := drManholeLimit(in); got != want {
			t.Fatalf("limit(%q) 期望 %d，实际 %d", in, want, got)
		}
	}
}

func manholeTestDB(t *testing.T, migrateManhole bool) *gorm.DB {
	t.Helper()
	dsn := "file:" + filepath.Join(os.TempDir(), strings.ReplaceAll(t.Name(), "/", "_")) + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if migrateManhole {
		if err := db.AutoMigrate(&model.Manhole{}); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func manholeViewIndexCount(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var n int64
	err := db.Raw("SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND tbl_name = 'manholes' AND name = ?", drManholeViewIdx).Scan(&n).Error
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDrManholeViewIndexIdempotent(t *testing.T) {
	db := manholeTestDB(t, true)
	h := &H{DB: db}
	h.drMigrateManholeViewIndex()
	h.drMigrateManholeViewIndex()
	if got := manholeViewIndexCount(t, db); got != 1 {
		t.Fatalf("索引应恰好 1 个，实际 %d", got)
	}
	var marks int64
	if err := db.Model(&SwMigration{}).Where("`key` = ?", drManholeViewIdxKey).Count(&marks).Error; err != nil {
		t.Fatal(err)
	}
	if marks != 1 {
		t.Fatalf("迁移标记应恰好 1 条，实际 %d", marks)
	}

	// 索引已在、标记被清掉时再跑一次：不重建索引，只补标记
	if err := db.Where("`key` = ?", drManholeViewIdxKey).Delete(&SwMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	h.drMigrateManholeViewIndex()
	if got := manholeViewIndexCount(t, db); got != 1 {
		t.Fatalf("已有索引时不应再建，实际 %d", got)
	}
	if err := db.Model(&SwMigration{}).Where("`key` = ?", drManholeViewIdxKey).Count(&marks).Error; err != nil {
		t.Fatal(err)
	}
	if marks != 1 {
		t.Fatalf("补记后标记应为 1，实际 %d", marks)
	}
}

func TestDrManholeViewIndexSkipsMissingTable(t *testing.T) {
	db := manholeTestDB(t, false)
	(&H{DB: db}).drMigrateManholeViewIndex()
	var n int64
	if err := db.Raw("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'sw_migrations'").Scan(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("manholes 不存在时不应建迁移表")
	}
}

func TestDrManholesViewSelectAndOrder(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := manholeTestDB(t, true)
	rows := []model.Manhole{
		{PlantID: 1, Code: "A", Kind: "WS", Lng: 120.61, Lat: 31.30, Status: "normal", Depth: 2, Road: "不应读出"},
		{PlantID: 1, Code: "B", Kind: "YS", Lng: 120.62, Lat: 31.31, Status: "damaged", Depth: 4, Road: "不应读出"},
		{PlantID: 1, Code: "C", Kind: "WS", Lng: 121.20, Lat: 32.00, Status: "damaged", Depth: 9},
		{PlantID: 2, Code: "D", Kind: "WS", Lng: 120.63, Lat: 31.32, Status: "silted", Depth: 1},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	var lastSQL string
	if err := db.Callback().Query().After("gorm:query").Register("t25-manhole-sql", func(tx *gorm.DB) {
		lastSQL = tx.Statement.SQL.String()
	}); err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	r := gin.New()
	r.GET("/view", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}})
		h.drManholesView(c)
	})
	ask := func(raw string) (list [][]any, truncated bool) {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, raw, nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("status %d body %s", w.Code, w.Body.String())
		}
		var body struct {
			Code int `json:"code"`
			Data struct {
				List      [][]any `json:"list"`
				Truncated bool    `json:"truncated"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Code != 0 {
			t.Fatalf("code=%d body=%s", body.Code, w.Body.String())
		}
		return body.Data.List, body.Data.Truncated
	}
	list, truncated := ask("/view?w=120.5&s=31.2&e=120.8&n=31.4")
	if truncated || len(list) != 2 {
		t.Fatalf("期望 2 条且未截断，实际 truncated=%v len=%d", truncated, len(list))
	}
	if list[0][1] != "B" || list[1][1] != "A" {
		t.Fatalf("异常井应排在前面，实际 %v", list)
	}
	for _, row := range list {
		if len(row) != 7 {
			t.Fatalf("每行应有 7 列，实际 %d", len(row))
		}
	}
	if strings.Contains(lastSQL, "ground_el") || strings.Contains(lastSQL, "road") || strings.Contains(lastSQL, "material") {
		t.Fatalf("查询应只取 7 列，实际 %s", lastSQL)
	}
	for _, col := range []string{"id", "code", "kind", "lng", "lat", "status", "depth"} {
		if !strings.Contains(lastSQL, col) {
			t.Fatalf("查询缺少列 %s：%s", col, lastSQL)
		}
	}
	list, truncated = ask("/view?w=120.5&s=31.2&e=120.8&n=31.4&limit=1")
	if !truncated || len(list) != 1 || list[0][1] != "B" {
		t.Fatalf("limit=1 应截断并保留异常井，实际 truncated=%v list=%v", truncated, list)
	}
}
