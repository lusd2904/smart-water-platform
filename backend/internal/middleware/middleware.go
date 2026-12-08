// Package middleware 鉴权与组织数据权限
//
// 数据权限规则：
//   - 用户的 OrgID 是其数据权限根（集团用户=集团节点，厂长=厂站节点）
//   - 前端通过请求头 X-Org-ID 切换当前视角（集团/区域/单厂），后端校验该节点必须在用户权限子树内
//   - 业务查询统一用 Scope.Path 做前缀匹配（org.path LIKE '/1/3/%'）
package middleware

import (
	"net/http"
	"strconv"
	"strings"

	"swplatform/internal/auth"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Scope struct {
	UserID   uint
	Role     string
	RootPath string    // 用户权限根路径
	Org      model.Org // 当前视角节点
	PlantIDs []uint    // 当前视角下的所有厂站
}

const scopeKey = "sw.scope"

func Get(c *gin.Context) *Scope { return c.MustGet(scopeKey).(*Scope) }

func Auth(s *auth.Signer, db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.GetHeader("Authorization")
		tok := strings.TrimPrefix(h, "Bearer ")
		if tok == "" {
			tok = c.Query("token")
		}
		cl, err := s.Parse(tok)
		if err != nil {
			resp.Fail(c, http.StatusUnauthorized, "未登录或登录已过期")
			return
		}
		var root model.Org
		if db.First(&root, cl.OrgID).Error != nil {
			resp.Fail(c, http.StatusForbidden, "组织不存在")
			return
		}
		cur := root
		if v := c.GetHeader("X-Org-ID"); v != "" {
			id, _ := strconv.Atoi(v)
			var o model.Org
			if db.First(&o, id).Error == nil && strings.HasPrefix(o.Path, root.Path) {
				cur = o
			} else {
				resp.Fail(c, http.StatusForbidden, "无权访问该组织")
				return
			}
		}
		var ids []uint
		db.Model(&model.Plant{}).Joins("JOIN orgs ON orgs.id = plants.org_id").
			Where("orgs.path LIKE ?", cur.Path+"%").Pluck("plants.id", &ids)
		c.Set(scopeKey, &Scope{UserID: cl.UserID, Role: cl.Role, RootPath: root.Path, Org: cur, PlantIDs: ids})
		c.Next()
	}
}

// RequirePerm 操作权限（写操作：下发控制、创建工单等）
func RequirePerm(db *gorm.DB, perm string) gin.HandlerFunc {
	return func(c *gin.Context) {
		sc := Get(c)
		var r model.Role
		db.Where("code = ?", sc.Role).First(&r)
		if r.Perms == "*" || strings.Contains(","+r.Perms+",", ","+perm+",") {
			c.Next()
			return
		}
		resp.Fail(c, http.StatusForbidden, "无操作权限: "+perm)
	}
}

func CORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Org-ID")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}
