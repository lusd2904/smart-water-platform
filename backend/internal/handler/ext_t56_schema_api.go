package handler

// ext_t56_schema_api.go 版本化 SQL 迁移状态只读查询接口（T56）。
//
// 严格遵守零演示数据铁律：Register 钩子仅挂载只读路由，
// 绝不在 Register 期调用 migrate.Run、AutoMigrate 或任何写库操作。

import (
	"net/http"

	"swplatform/internal/migrate"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/data", h.bizAudit(), h.bizLoad(), bizMenuGuard("data"))
		bizR(g, http.MethodGet, "/schema/migrations", "查询版本化 SQL 迁移状态", h.dpSchemaMigrations)
	})
}

func (h *H) dpSchemaMigrations(c *gin.Context) {
	if h == nil || h.DB == nil {
		resp.Fail(c, http.StatusInternalServerError, "数据库未初始化")
		return
	}
	report, err := migrate.Status(c.Request.Context(), h.DB)
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询 SQL 迁移状态失败："+err.Error())
		return
	}
	resp.OK(c, report)
}
