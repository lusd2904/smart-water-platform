package httputil

import (
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"gorm.io/gorm"
)

// Actor 表示当前请求的操作者身份摘要（供审计留痕、工单创建人等场景统一使用）。
type Actor struct {
	UserID   uint
	Username string
	Name     string
	Role     string
	OrgID    uint
	OrgPath  string
}

// ResolveActor 安全地从权限上下文与数据库解析操作者信息。
// 当 sc 或 db 为 nil 时不 panic，并在 db 可用时从 users 表补充 Username 与 Name。
func ResolveActor(db *gorm.DB, sc *mw.Scope) Actor {
	if sc == nil {
		return Actor{}
	}
	orgPath := sc.RootPath
	if orgPath == "" {
		orgPath = sc.Org.Path
	}
	a := Actor{
		UserID:  sc.UserID,
		Role:    sc.Role,
		OrgID:   sc.Org.ID,
		OrgPath: orgPath,
	}
	if db == nil || sc.UserID == 0 {
		return a
	}
	var u model.User
	if err := db.Select("id", "username", "name", "org_id").First(&u, sc.UserID).Error; err == nil {
		a.Username = u.Username
		a.Name = u.Name
		if a.OrgID == 0 {
			a.OrgID = u.OrgID
		}
	}
	return a
}
