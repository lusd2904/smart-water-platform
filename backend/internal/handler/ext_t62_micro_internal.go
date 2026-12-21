package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"swplatform/internal/microbus"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

const t62SignedContext = "sw.t62.internal"

// 通过公共注册器挂载精确的 /api/internal/v1 路径；所有纯签名请求先验签。
func init() {
	AddPublicRoutes(func(h *H, p *gin.RouterGroup) {
		g := p.Group("/../internal/v1", h.t62EitherAuth())
		g.GET("/health-mesh", h.t62MenuGuard("system"), h.t62HealthMesh)
		g.POST("/special-lock/check", h.t62MenuGuard("equip", "system"), h.t62SpecialLockCheck)
	})
}

// 内部端点接受有效 HMAC 或平台会话；签名请求不会回退到会话鉴权。
func (h *H) t62EitherAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		signedHeader := c.GetHeader(microbus.InternalSignHeader) != "" || c.GetHeader(microbus.InternalTsHeader) != "" || c.GetHeader(microbus.InternalNonceHeader) != ""
		if signedHeader {
			t62RequireInternalSign()(c)
			if c.IsAborted() {
				return
			}
			c.Next()
			return
		}
		if h == nil || h.Signer == nil || h.DB == nil {
			resp.Fail(c, http.StatusUnauthorized, "内部请求鉴权失败")
			return
		}
		mw.Auth(h.Signer, h.DB)(c)
	}
}

func (h *H) t62MenuGuard(menus ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, signed := c.Get(t62SignedContext); signed {
			c.Next()
			return
		}
		scope, ok := c.Get("sw.scope")
		if !ok || scope == nil {
			resp.Fail(c, http.StatusUnauthorized, "未登录或登录已过期")
			return
		}
		sc, ok := scope.(*mw.Scope)
		if !ok || sc == nil {
			resp.Fail(c, http.StatusUnauthorized, "未登录或登录已过期")
			return
		}
		if sc.Role == "admin" {
			c.Next()
			return
		}
		menusAllowed := ""
		if h != nil && h.DB != nil && h.DB.Migrator().HasTable(&BizRolePerm{}) {
			var permissions BizRolePerm
			if h.DB.Where("role_code = ?", sc.Role).First(&permissions).Error == nil {
				menusAllowed = permissions.Menus
			}
		}
		if strings.TrimSpace(menusAllowed) == "" {
			menusAllowed = strings.Join(bizDefaultPerms[sc.Role].menus, ",")
		}
		if strings.TrimSpace(menusAllowed) == "*" {
			c.Next()
			return
		}
		for _, permission := range strings.Split(menusAllowed, ",") {
			for _, menu := range menus {
				if strings.TrimSpace(permission) == menu {
					c.Next()
					return
				}
			}
		}
		resp.Fail(c, http.StatusForbidden, "无内部核验所需菜单权限")
	}
}

// 纯签名接口的任何鉴权失败均返回 401。
func t62RequireInternalSign() gin.HandlerFunc {
	return func(c *gin.Context) {
		var body []byte
		if c.Request.Body != nil {
			raw, err := io.ReadAll(io.LimitReader(c.Request.Body, (1<<20)+1))
			if err != nil || len(raw) > 1<<20 {
				resp.Fail(c, http.StatusUnauthorized, "内部请求鉴权失败")
				return
			}
			body = raw
			c.Request.Body = io.NopCloser(bytes.NewReader(raw))
		}
		if microbus.VerifyRequest(c.Request, body) != nil {
			resp.Fail(c, http.StatusUnauthorized, "内部请求鉴权失败")
			return
		}
		c.Set(t62SignedContext, true)
	}
}

// 健康网格仅检查本实例依赖，不将未探测的远端服务标记为健康。
func (h *H) t62HealthMesh(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
	defer cancel()
	degraded := make([]string, 0)
	databaseAvailable := false
	cacheMode := "memory"
	if h != nil && h.DB != nil {
		connection, err := h.DB.DB()
		if err == nil {
			databaseAvailable = connection.PingContext(ctx) == nil
		}
	}
	if !databaseAvailable {
		degraded = append(degraded, "数据库")
	}
	if h != nil && h.Cache != nil {
		cacheMode = h.Cache.Mode()
		if h.Cache.Ping(ctx) != nil {
			degraded = append(degraded, "缓存")
		}
	}
	c.JSON(http.StatusOK, resp.Body{Code: 0, Msg: "核验完成", Data: gin.H{"available": len(degraded) == 0, "scope": "本实例依赖", "databaseAvailable": databaseAvailable, "cacheMode": cacheMode, "signatureConfigured": microbus.InternalToken() != "", "degradedServices": degraded}})
}

// 纯签名服务的厂站权限由 SW_INTERNAL_PLANT_IDS 显式授权；会话请求仍受原有范围约束。
func (h *H) t62AllowedPlant(c *gin.Context, plantID uint) bool {
	if raw, ok := c.Get("sw.scope"); ok {
		scope, ok := raw.(*mw.Scope)
		return ok && scope != nil && bizHasPlant(scope, plantID)
	}
	signed, _ := c.Get(t62SignedContext)
	if signed != true {
		return false
	}
	for _, value := range strings.Split(os.Getenv("SW_INTERNAL_PLANT_IDS"), ",") {
		id, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
		if err == nil && id == uint64(plantID) {
			return true
		}
	}
	return false
}

// 核验只查询真实锁票表，缺表或查询失败不会返回已解锁结论。
func (h *H) t62SpecialLockCheck(c *gin.Context) {
	var input struct {
		PlantID uint `json:"plantId"`
	}
	decoder := json.NewDecoder(io.LimitReader(c.Request.Body, (1<<20)+1))
	decoder.DisallowUnknownFields()
	var extra any
	if decoder.Decode(&input) != nil || decoder.Decode(&extra) != io.EOF || input.PlantID == 0 {
		resp.Fail(c, http.StatusBadRequest, "厂站编号参数无效")
		return
	}
	if !h.t62AllowedPlant(c, input.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
		return
	}
	unavailable := func(reason string) {
		c.JSON(http.StatusOK, resp.Body{Code: 0, Msg: "核验未完成", Data: gin.H{"plantId": input.PlantID, "available": false, "allowed": false, "reason": reason}})
	}
	if h == nil || h.DB == nil {
		unavailable("数据库不可用，已拦截")
		return
	}
	db := h.DB.WithContext(c.Request.Context())
	if !db.Migrator().HasTable("t42_eam_special_locks") {
		unavailable("特种设备锁票表不存在，已拦截")
		return
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		unavailable("厂站目录不可用，已拦截")
		return
	}
	var plants int64
	if err := db.Model(&model.Plant{}).Where("id = ?", input.PlantID).Count(&plants).Error; err != nil {
		unavailable("厂站核验失败，已拦截")
		return
	}
	if plants != 1 {
		resp.Fail(c, http.StatusForbidden, "厂站不存在或无权访问")
		return
	}
	var count int64
	if err := db.Model(&T42EamSpecialLock{}).Where("plant_id = ? AND status = ?", input.PlantID, "locked").Count(&count).Error; err != nil {
		unavailable("特种设备锁票查询失败，已拦截")
		return
	}
	reason := "未发现有效特种设备锁票"
	if count > 0 {
		reason = "存在有效特种设备锁票，禁止继续办理"
	}
	c.JSON(http.StatusOK, resp.Body{Code: 0, Msg: "核验完成", Data: gin.H{"available": true, "plantId": input.PlantID, "allowed": count == 0, "locked": count > 0, "count": count, "reason": reason}})
}
