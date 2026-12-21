package fixedasset

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Adapter 将固定资产领域路由挂载到财务项目微服务的业务 API 前缀下。
func Adapter(g *gin.RouterGroup, db *gorm.DB) { Register(g, db) }
