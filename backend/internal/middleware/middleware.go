// Package middleware 鉴权与组织数据权限
package middleware

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"swplatform/internal/auth"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Scope struct {
	UserID   uint
	Role     string
	RootPath string
	Org      model.Org
	PlantIDs []uint
}

const scopeKey = "sw.scope"
const scopeCacheTTL = 30 * time.Second

func Get(c *gin.Context) *Scope { return c.MustGet(scopeKey).(*Scope) }

type cacheEntry[T any] struct {
	value   T
	expires time.Time
}
type authScopeCache struct {
	mu     sync.Mutex
	orgs   map[uint]cacheEntry[model.Org]
	plants map[string]cacheEntry[[]uint]
}

var scopeCaches = struct {
	sync.Mutex
	all map[*authScopeCache]struct{}
}{all: map[*authScopeCache]struct{}{}}

// InvalidateScopeCache 清空所有 Auth 实例的组织与厂站权限缓存。
func InvalidateScopeCache() {
	scopeCaches.Lock()
	defer scopeCaches.Unlock()
	for cache := range scopeCaches.all {
		cache.mu.Lock()
		cache.orgs = map[uint]cacheEntry[model.Org]{}
		cache.plants = map[string]cacheEntry[[]uint]{}
		cache.mu.Unlock()
	}
}

func Auth(s *auth.Signer, db *gorm.DB) gin.HandlerFunc {
	cache := &authScopeCache{orgs: map[uint]cacheEntry[model.Org]{}, plants: map[string]cacheEntry[[]uint]{}}
	scopeCaches.Lock()
	scopeCaches.all[cache] = struct{}{}
	scopeCaches.Unlock()
	loadOrg := func(id uint) (model.Org, error) {
		now := time.Now()
		cache.mu.Lock()
		e, ok := cache.orgs[id]
		cache.mu.Unlock()
		if ok && now.Before(e.expires) {
			return e.value, nil
		}
		var org model.Org
		if err := db.First(&org, id).Error; err != nil {
			return org, err
		}
		cache.mu.Lock()
		cache.orgs[id] = cacheEntry[model.Org]{org, now.Add(scopeCacheTTL)}
		cache.mu.Unlock()
		return org, nil
	}
	loadPlants := func(cur model.Org) []uint {
		now := time.Now()
		cache.mu.Lock()
		e, ok := cache.plants[cur.Path]
		cache.mu.Unlock()
		if ok && now.Before(e.expires) {
			return append([]uint(nil), e.value...)
		}
		var ids []uint
		db.Model(&model.Plant{}).Joins("JOIN orgs ON orgs.id = plants.org_id").Where("orgs.path LIKE ?", cur.Path+"%").Pluck("plants.id", &ids)
		cache.mu.Lock()
		cache.plants[cur.Path] = cacheEntry[[]uint]{append([]uint(nil), ids...), now.Add(scopeCacheTTL)}
		cache.mu.Unlock()
		return ids
	}
	return func(c *gin.Context) {
		h := c.GetHeader("Authorization")
		tok := strings.TrimPrefix(h, "Bearer ")
		if tok == "" && strings.HasPrefix(c.Request.URL.Path, "/api/tiles/") {
			tok = c.Query("token")
		}
		cl, err := s.Parse(tok)
		if err != nil {
			resp.Fail(c, http.StatusUnauthorized, "未登录或登录已过期")
			return
		}
		root, err := loadOrg(cl.OrgID)
		if err != nil {
			resp.Fail(c, http.StatusForbidden, "组织不存在")
			return
		}
		cur := root
		if v := c.GetHeader("X-Org-ID"); v != "" {
			id, _ := strconv.Atoi(v)
			o, err := loadOrg(uint(id))
			if err == nil && strings.HasPrefix(o.Path, root.Path) {
				cur = o
			} else {
				resp.Fail(c, http.StatusForbidden, "无权访问该组织")
				return
			}
		}
		c.Set(scopeKey, &Scope{UserID: cl.UserID, Role: cl.Role, RootPath: root.Path, Org: cur, PlantIDs: loadPlants(cur)})
		c.Next()
	}
}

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
