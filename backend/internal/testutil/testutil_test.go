package testutil

import (
	"net/http"
	"testing"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
)

func TestOpenMemorySQLiteIsolation(t *testing.T) {
	db1 := OpenMemorySQLite(t)
	db2 := OpenMemorySQLite(t)

	if err := db1.Create(&model.Org{Code: "ISO_ONLY", Name: "隔离测试"}).Error; err != nil {
		t.Fatalf("写入 db1 失败: %v", err)
	}
	var cnt1, cnt2 int64
	db1.Model(&model.Org{}).Where("code = ?", "ISO_ONLY").Count(&cnt1)
	db2.Model(&model.Org{}).Where("code = ?", "ISO_ONLY").Count(&cnt2)
	if cnt1 != 1 || cnt2 != 0 {
		t.Fatalf("内存 SQLite 实例未隔离: db1=%d db2=%d", cnt1, cnt2)
	}
}

func TestSeedBasicFixture(t *testing.T) {
	db := OpenMemorySQLite(t)
	fx := SeedBasicFixture(t, db)
	if fx.RootOrg.ID == 0 || fx.Plant1Org.ID == 0 || fx.Plant2Org.ID == 0 {
		t.Fatalf("组织树未正确创建: %+v", fx)
	}
	if fx.AdminRole.Code != "admin" || fx.OpRole.Code != "operator" {
		t.Fatalf("角色未正确创建: %+v", fx)
	}
	if fx.AdminUser.OrgID != fx.RootOrg.ID || fx.Plant1User.OrgID != fx.Plant1Org.ID {
		t.Fatalf("用户组织归属不正确: %+v", fx)
	}
	if fx.Plant1.ID == 0 || fx.Plant2.ID == 0 || fx.Plant1.ID == fx.Plant2.ID {
		t.Fatalf("两座污水厂未正确创建: %+v", fx)
	}
	// 再次调用应保持幂等
	fx2 := SeedBasicFixture(t, db)
	if fx2.Plant1.ID != fx.Plant1.ID || fx2.AdminUser.ID != fx.AdminUser.ID {
		t.Fatalf("SeedBasicFixture 非幂等: first=%+v second=%+v", fx, fx2)
	}
}

func TestDoJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/echo", func(c *gin.Context) {
		var payload map[string]any
		if err := c.ShouldBindJSON(&payload); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"header": c.GetHeader("X-Test"), "echo": payload})
	})

	rec, body := DoJSON(t, r, http.MethodPost, "/echo", map[string]string{"X-Test": "ok"}, map[string]any{"k": "v"})
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, want 200", rec.Code)
	}
	if body["header"] != "ok" {
		t.Fatalf("响应头回显异常: %+v", body)
	}
	echo, ok := body["echo"].(map[string]any)
	if !ok || echo["k"] != "v" {
		t.Fatalf("响应体回显异常: %+v", body)
	}
}

func TestOpenTestMySQLSkipWhenUnset(t *testing.T) {
	t.Setenv("SW_TEST_MYSQL_DSN", "")
	_ = OpenTestMySQL(t)
	t.Fatal("未设置 SW_TEST_MYSQL_DSN 时 OpenTestMySQL 应当 skip")
}
