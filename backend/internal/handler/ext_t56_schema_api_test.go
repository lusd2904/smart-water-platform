package handler

import (
	"context"
	"net/http"
	"testing"

	"swplatform/internal/migrate"
)

func TestT56SchemaMigrationsAPI(t *testing.T) {
	env := setupDpEltTestEnv(t, 0)

	// 1. 冷库只读调用：不建表、不报错、appliedCount=0、pendingCount=3
	if env.db.Migrator().HasTable(migrate.TableName) {
		t.Fatalf("Register 钩子不得预先创建 %s", migrate.TableName)
	}
	w, res := dpDoReq(t, env.r, http.MethodGet, "/api/biz/data/schema/migrations", env.adminTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("冷库查询期望 200，实际 %d: %v", w.Code, res)
	}
	if env.db.Migrator().HasTable(migrate.TableName) {
		t.Fatalf("只读状态接口不得创建 %s", migrate.TableName)
	}
	data := res["data"].(map[string]any)
	if got := int(data["appliedCount"].(float64)); got != 0 {
		t.Fatalf("冷库期望 appliedCount=0，实际 %d", got)
	}
	if got := int(data["pendingCount"].(float64)); got != 3 {
		t.Fatalf("冷库期望 pendingCount=3，实际 %d", got)
	}
	if got, _ := data["latestVersion"].(string); got != "" {
		t.Fatalf("冷库期望 latestVersion 为空，实际 %q", got)
	}

	// 2. 执行 migrate.Run 后再次查询：appliedCount=3、pendingCount=0、latestVersion=0003
	migRes, err := migrate.Run(context.Background(), env.db)
	if err != nil {
		t.Fatalf("执行 migrate.Run 失败: %v", err)
	}
	if migRes.StatementsSkipped != 0 {
		t.Fatalf("完整 Register 后执行迁移期望 0 跳过语句，实际 %d", migRes.StatementsSkipped)
	}
	w2, res2 := dpDoReq(t, env.r, http.MethodGet, "/api/biz/data/schema/migrations", env.adminTok, nil)
	if w2.Code != http.StatusOK {
		t.Fatalf("迁移后查询期望 200，实际 %d: %v", w2.Code, res2)
	}
	data2 := res2["data"].(map[string]any)
	if got := int(data2["appliedCount"].(float64)); got != 3 {
		t.Fatalf("迁移后期望 appliedCount=3，实际 %d", got)
	}
	if got := int(data2["pendingCount"].(float64)); got != 0 {
		t.Fatalf("迁移后期望 pendingCount=0，实际 %d", got)
	}
	if got, _ := data2["latestVersion"].(string); got != "0003" {
		t.Fatalf("迁移后期望 latestVersion=0003，实际 %q", got)
	}
	items := data2["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("期望返回 3 条迁移记录，实际 %d", len(items))
	}
	for _, raw := range items {
		it := raw.(map[string]any)
		if applied, _ := it["applied"].(bool); !applied {
			t.Fatalf("迁移条目期望 applied=true: %v", it)
		}
		if ok, _ := it["checksumOk"].(bool); !ok {
			t.Fatalf("迁移条目期望 checksumOk=true: %v", it)
		}
	}

	// 3. 验证 data 菜单权限守卫
	// 未登录 → 401
	wNoAuth, _ := dpDoReq(t, env.r, http.MethodGet, "/api/biz/data/schema/migrations", "", nil)
	if wNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("未登录期望 401，实际 %d", wNoAuth.Code)
	}
	// 无 data 菜单权限的角色 → 403
	wOp, _ := dpDoReq(t, env.r, http.MethodGet, "/api/biz/data/schema/migrations", env.operatorTk, nil)
	if wOp.Code != http.StatusForbidden {
		t.Fatalf("无 data 菜单权限角色期望 403，实际 %d", wOp.Code)
	}
	// 拥有 data 菜单权限的只读角色 → 200
	wViewer, _ := dpDoReq(t, env.r, http.MethodGet, "/api/biz/data/schema/migrations", env.limitedTk, nil)
	if wViewer.Code != http.StatusOK {
		t.Fatalf("拥有 data 菜单权限角色期望 200，实际 %d", wViewer.Code)
	}
}
