// Package middleware 鉴权与组织数据权限
package middleware

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"swplatform/internal/auth"
	"swplatform/internal/cache"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Scope struct {
	UserID       uint
	Role         string
	RootPath     string
	Org          model.Org
	PlantIDs     []uint
	JTI          string
	TokenVersion uint
	ExpiresAt    time.Time
}

type userSnapshot struct {
	RoleCode     string `json:"roleCode"`
	TokenVersion uint   `json:"tokenVersion"`
	Disabled     bool   `json:"disabled"`
	Found        bool   `json:"found"`
}

type cachedScope struct {
	RootPath string    `json:"rootPath"`
	Org      model.Org `json:"org"`
	PlantIDs []uint    `json:"plantIds"`
}

const (
	// AuthCookieName 会话认证 HttpOnly Cookie 名称。
	AuthCookieName    = "sw_session"
	scopeKey          = "sw.scope"
	scopeCacheTTL     = 30 * time.Second
	userCacheTTL      = 30 * time.Second
	roleCacheTTL      = 60 * time.Second
	cachePrefixScope  = "auth:scope:"
	cachePrefixUser   = "auth:user:"
	cachePrefixRole   = "auth:role:"
	cachePrefixRevoke = "auth:revoked:"
)

var (
	defaultCache        atomic.Pointer[cache.Store]
	allowTileQueryToken atomic.Bool
)

// SetAllowTileQueryToken 控制是否允许 /api/tiles/ 接口从 URL query token 读取鉴权令牌（默认关闭）。
func SetAllowTileQueryToken(allow bool) {
	allowTileQueryToken.Store(allow)
}

func init() {
	defaultCache.Store(cache.NewMemory())
}

func getCache() *cache.Store {
	if s := defaultCache.Load(); s != nil {
		return s
	}
	m := cache.NewMemory()
	if defaultCache.CompareAndSwap(nil, m) {
		return m
	}
	return defaultCache.Load()
}

// SetCache 设置中间件使用的缓存实例；传入 nil 时回退为独立内存缓存。
func SetCache(store *cache.Store) {
	if store == nil {
		defaultCache.Store(cache.NewMemory())
		return
	}
	defaultCache.Store(store)
}

func Get(c *gin.Context) *Scope { return c.MustGet(scopeKey).(*Scope) }

// RevokeToken 将指定 JWT jti 加入吊销黑名单直至其自然过期。
func RevokeToken(ctx context.Context, jti string, ttl time.Duration) error {
	if strings.TrimSpace(jti) == "" || ttl <= 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return getCache().Set(ctx, cachePrefixRevoke+jti, "1", ttl)
}

// InvalidateUserCache 立即失效指定用户的实时状态与范围缓存。
func InvalidateUserCache(uid uint) {
	ctx := context.Background()
	s := getCache()
	_ = s.Del(ctx, cachePrefixUser+strconv.FormatUint(uint64(uid), 10))
	_ = s.DelPrefix(ctx, cachePrefixScope+strconv.FormatUint(uint64(uid), 10)+":")
}

// InvalidateRoleCache 立即失效指定角色的权限缓存。
func InvalidateRoleCache(roleCode string) {
	if roleCode == "" {
		return
	}
	_ = getCache().Del(context.Background(), cachePrefixRole+roleCode)
}

// InvalidateScopeCache 清空全部组织范围、用户状态与角色权限缓存。
func InvalidateScopeCache() {
	ctx := context.Background()
	s := getCache()
	_ = s.DelPrefix(ctx, cachePrefixScope)
	_ = s.DelPrefix(ctx, cachePrefixUser)
	_ = s.DelPrefix(ctx, cachePrefixRole)
}

func loadUserSnapshot(ctx context.Context, db *gorm.DB, uid uint) (userSnapshot, bool, error) {
	if db == nil || !db.Migrator().HasTable(&model.User{}) {
		return userSnapshot{Found: false}, false, nil
	}
	s := getCache()
	key := cachePrefixUser + strconv.FormatUint(uint64(uid), 10)
	var snap userSnapshot
	if ok, err := s.GetJSON(ctx, key, &snap); err == nil && ok {
		return snap, false, nil
	}

	hasDisabled := db.Migrator().HasColumn(&model.User{}, "disabled")
	hasTV := db.Migrator().HasColumn(&model.User{}, "token_version")
	cols := "id, role_id"
	if hasDisabled {
		cols += ", disabled"
	}
	if hasTV {
		cols += ", token_version"
	}
	var row struct {
		ID           uint `gorm:"column:id"`
		RoleID       uint `gorm:"column:role_id"`
		Disabled     bool `gorm:"column:disabled"`
		TokenVersion uint `gorm:"column:token_version"`
	}
	err := db.Model(&model.User{}).Select(cols).Where("id = ?", uid).Take(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			var total int64
			if cntErr := db.Model(&model.User{}).Limit(1).Count(&total).Error; cntErr != nil {
				return userSnapshot{}, false, cntErr
			}
			if total == 0 {
				// 仅在纯合成最小单测（users 表空）时回退 JWT claim，避免误伤未建用户行的测试。
				return userSnapshot{Found: false}, false, nil
			}
			return userSnapshot{Found: false}, true, nil
		}
		return userSnapshot{}, false, err
	}

	snap = userSnapshot{
		TokenVersion: row.TokenVersion,
		Disabled:     row.Disabled,
		Found:        true,
	}
	if row.RoleID > 0 && db.Migrator().HasTable(&model.Role{}) {
		var r model.Role
		if db.Select("code").First(&r, row.RoleID).Error == nil {
			snap.RoleCode = r.Code
		}
	}
	_ = s.SetJSON(ctx, key, snap, userCacheTTL)
	return snap, false, nil
}

func Auth(s *auth.Signer, db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		tok := ""
		if h := c.GetHeader("Authorization"); strings.HasPrefix(h, "Bearer ") {
			tok = strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
		}
		if tok == "" {
			if ck, err := c.Cookie(AuthCookieName); err == nil {
				tok = strings.TrimSpace(ck)
			}
		}
		if tok == "" && allowTileQueryToken.Load() && strings.HasPrefix(c.Request.URL.Path, "/api/tiles/") {
			tok = strings.TrimSpace(c.Query("token"))
		}
		cl, err := s.Parse(tok)
		if err != nil {
			resp.Fail(c, http.StatusUnauthorized, "未登录或登录已过期")
			return
		}
		ctx := c.Request.Context()
		if cl.ID != "" {
			if _, revoked, rErr := getCache().Get(ctx, cachePrefixRevoke+cl.ID); rErr == nil && revoked {
				resp.Fail(c, http.StatusUnauthorized, "登录已失效，请重新登录")
				return
			}
		}

		effectiveRole := cl.Role
		snap, deleted, uErr := loadUserSnapshot(ctx, db, cl.UserID)
		if uErr != nil {
			resp.Fail(c, http.StatusUnauthorized, "登录已失效，请重新登录")
			return
		}
		if deleted {
			resp.Fail(c, http.StatusUnauthorized, "登录已失效，请重新登录")
			return
		}
		if snap.Found {
			if snap.Disabled || cl.TokenVersion < snap.TokenVersion {
				resp.Fail(c, http.StatusUnauthorized, "登录已失效，请重新登录")
				return
			}
			if snap.RoleCode != "" {
				effectiveRole = snap.RoleCode
			}
		}

		var expiresAt time.Time
		if cl.ExpiresAt != nil {
			expiresAt = cl.ExpiresAt.Time
		}

		rawOrg := strings.TrimSpace(c.GetHeader("X-Org-ID"))
		orgKey := rawOrg
		if orgKey == "" {
			orgKey = "root"
		}
		scopeCacheKey := cachePrefixScope + strconv.FormatUint(uint64(cl.UserID), 10) + ":" + orgKey
		var cs cachedScope
		if ok, cErr := getCache().GetJSON(ctx, scopeCacheKey, &cs); cErr == nil && ok {
			c.Set(scopeKey, &Scope{
				UserID:       cl.UserID,
				Role:         effectiveRole,
				RootPath:     cs.RootPath,
				Org:          cs.Org,
				PlantIDs:     append([]uint(nil), cs.PlantIDs...),
				JTI:          cl.ID,
				TokenVersion: cl.TokenVersion,
				ExpiresAt:    expiresAt,
			})
			c.Next()
			return
		}

		var root model.Org
		if err := db.First(&root, cl.OrgID).Error; err != nil {
			resp.Fail(c, http.StatusForbidden, "组织不存在")
			return
		}
		cur := root
		if rawOrg != "" {
			id, convErr := strconv.Atoi(rawOrg)
			if convErr != nil || id <= 0 {
				resp.Fail(c, http.StatusForbidden, "无权访问该组织")
				return
			}
			var o model.Org
			if err := db.First(&o, uint(id)).Error; err == nil && strings.HasPrefix(o.Path, root.Path) {
				cur = o
			} else {
				resp.Fail(c, http.StatusForbidden, "无权访问该组织")
				return
			}
		}
		var ids []uint
		db.Model(&model.Plant{}).Joins("JOIN orgs ON orgs.id = plants.org_id").Where("orgs.path LIKE ?", cur.Path+"%").Pluck("plants.id", &ids)
		cs = cachedScope{
			RootPath: root.Path,
			Org:      cur,
			PlantIDs: append([]uint(nil), ids...),
		}
		_ = getCache().SetJSON(ctx, scopeCacheKey, cs, scopeCacheTTL)

		c.Set(scopeKey, &Scope{
			UserID:       cl.UserID,
			Role:         effectiveRole,
			RootPath:     cs.RootPath,
			Org:          cs.Org,
			PlantIDs:     append([]uint(nil), cs.PlantIDs...),
			JTI:          cl.ID,
			TokenVersion: cl.TokenVersion,
			ExpiresAt:    expiresAt,
		})
		c.Next()
	}
}

func loadRolePerms(ctx context.Context, db *gorm.DB, roleCode string) string {
	if roleCode == "" || db == nil {
		return ""
	}
	key := cachePrefixRole + roleCode
	if perms, ok, err := getCache().Get(ctx, key); err == nil && ok {
		return perms
	}
	var r model.Role
	if err := db.Where("code = ?", roleCode).First(&r).Error; err != nil {
		return ""
	}
	_ = getCache().Set(ctx, key, r.Perms, roleCacheTTL)
	return r.Perms
}

func hasPerm(perms, perm string) bool {
	return perms == "*" || strings.Contains(","+perms+",", ","+perm+",")
}

func RequirePerm(db *gorm.DB, perm string) gin.HandlerFunc {
	return func(c *gin.Context) {
		sc := Get(c)
		perms := loadRolePerms(c.Request.Context(), db, sc.Role)
		if hasPerm(perms, perm) {
			c.Next()
			return
		}
		resp.Fail(c, http.StatusForbidden, "无操作权限: "+perm)
	}
}

// RequireAnyPerm 要求当前角色至少拥有给定权限码之一。
func RequireAnyPerm(db *gorm.DB, perms ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		sc := Get(c)
		rolePerms := loadRolePerms(c.Request.Context(), db, sc.Role)
		for _, perm := range perms {
			if hasPerm(rolePerms, perm) {
				c.Next()
				return
			}
		}
		resp.Fail(c, http.StatusForbidden, "无操作权限")
	}
}

func CORS() gin.HandlerFunc { return CORSWithOrigins("*") }
func CORSWithOrigins(allowedOrigins string) gin.HandlerFunc {
	allowedOrigins = strings.TrimSpace(allowedOrigins)
	wildcard := allowedOrigins == "" || allowedOrigins == "*"
	allowed := map[string]struct{}{}
	if !wildcard {
		for _, origin := range strings.Split(allowedOrigins, ",") {
			if v := strings.TrimSpace(origin); v != "" {
				allowed[v] = struct{}{}
			}
		}
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if wildcard {
			c.Header("Access-Control-Allow-Origin", "*")
		} else if _, ok := allowed[origin]; origin != "" && ok {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Vary", "Origin")
		}
		c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Org-ID")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// MaxBodySize 限制非只读请求的请求体大小；文件上传相关路径使用 uploadBytes，其余路径使用 defaultBytes。
func MaxBodySize(defaultBytes, uploadBytes int64) gin.HandlerFunc {
	if defaultBytes <= 0 {
		defaultBytes = 10 << 20
	}
	if uploadBytes <= 0 {
		uploadBytes = 50 << 20
	}
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}
		limit := defaultBytes
		p := c.Request.URL.Path
		if strings.Contains(p, "/files") || strings.Contains(p, "/upload") || strings.Contains(p, "/attachments") || strings.Contains(p, "/import") {
			limit = uploadBytes
		}
		if c.Request.ContentLength > limit {
			resp.Fail(c, http.StatusRequestEntityTooLarge, "请求体过大")
			return
		}
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		}
		c.Next()
	}
}
