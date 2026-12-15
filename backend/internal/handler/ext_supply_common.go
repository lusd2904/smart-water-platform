package handler

// ext_supply_common.go 供水（T20）/水利（T21）两个板块共用的后端工具：
//   - 数据范围：业务对象均带 org_path（属地厂站的组织路径），按当前视角 org_path 前缀过滤
//     （当前视角由中间件校验必在用户权限根 RootPath 子树内，故范围 ⊆ RootPath）
//   - 角色分级：admin=9；其余按权限根深度：集团=3、区域=2、厂站=1；运行班组=0（只读）
//   - 确定性演示时序：按对象 ID + 时间哈希生成，随当前时间滚动，不存大量读数
// 水利（ext_hydro*.go）直接复用这里的 sup* 工具。

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// SupOrgRef 业务对象公共字段：属地厂站 + 组织路径（数据权限按 org_path 前缀过滤）
type SupOrgRef struct {
	PlantID uint   `gorm:"index" json:"plantId"`
	OrgPath string `gorm:"size:255;index" json:"orgPath"`
}

// 角色级别
const (
	supLvOp     = 0
	supLvPlant  = 1
	supLvRegion = 2
	supLvGroup  = 3
	supLvAdmin  = 9
)

var supLevelName = map[int]string{supLvOp: "运行班组（只读）", supLvPlant: "厂站级", supLvRegion: "区域级", supLvGroup: "集团级", supLvAdmin: "系统管理员"}

// supIn 数据范围同时受组织路径与授权厂站限制。空 PlantIDs 必须返回空集。
func supIn(c *gin.Context) func(*gorm.DB) *gorm.DB {
	sc := mw.Get(c)
	path := sc.Org.Path
	ids := append([]uint(nil), sc.PlantIDs...)
	return func(db *gorm.DB) *gorm.DB {
		if path == "" || len(ids) == 0 {
			return db.Where("1 = 0")
		}
		return db.Where("org_path LIKE ?", path+"%").Where("plant_id IN ?", ids)
	}
}

// supLevel 角色级别：admin 最高；其余按权限根深度（/1/ 集团、/1/3/ 区域、/1/3/12/ 厂站）
func supLevel(c *gin.Context) int {
	sc := mw.Get(c)
	if sc.Role == "admin" {
		return supLvAdmin
	}
	if sc.Role == "operator" {
		return supLvOp
	}
	switch len(strings.Split(strings.Trim(sc.RootPath, "/"), "/")) {
	case 1:
		return supLvGroup
	case 2:
		return supLvRegion
	default:
		return supLvPlant
	}
}

// supHasPerm 角色操作权限码（与 mw.RequirePerm 同规则）
func supHasPerm(h *H, c *gin.Context, perm string) bool {
	var r model.Role
	h.DB.Where("code = ?", mw.Get(c).Role).Limit(1).Find(&r)
	return r.Perms == "*" || strings.Contains(","+r.Perms+",", ","+perm+",")
}

func supUserName(h *H, c *gin.Context) string {
	var u model.User
	h.DB.Limit(1).Find(&u, mw.Get(c).UserID)
	return u.Name
}

// supPermBase 权限说明公共部分
func supPermBase(c *gin.Context, lv int) gin.H {
	sc := mw.Get(c)
	return gin.H{"level": lv, "levelName": supLevelName[lv], "role": sc.Role, "org": sc.Org.Name, "orgType": sc.Org.Type}
}

// ---------- 确定性伪随机 ----------

func supHash(a, b uint64) uint64 {
	x := a*0x9E3779B97F4A7C15 ^ (b + 0x632BE59BD9B4E019)
	x ^= x >> 30
	x *= 0xBF58476D1CE4E5B9
	x ^= x >> 27
	x *= 0x94D049BB133111EB
	x ^= x >> 31
	return x
}

// supNoise 返回 [-1,1)
func supNoise(a, b uint64) float64 { return float64(supHash(a, b)>>11)/float64(uint64(1)<<53)*2 - 1 }

// supU01 返回 [0,1)
func supU01(a, b uint64) float64 { return (supNoise(a, b) + 1) / 2 }

func supR(v float64, n int) float64 {
	p := math.Pow(10, float64(n))
	return math.Round(v*p) / p
}

// supHourIdx 小时序号（本地时区整点）
func supHourIdx(t time.Time) int64 { return t.Truncate(time.Hour).Unix() / 3600 }

// supDayIdx 本地日序号
func supDayIdx(t time.Time) int64 {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local).Unix() / 86400
}

func supToday() time.Time {
	y, m, d := time.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

// ---------- 组织与属地单元 ----------

// supUnit 属地单元（一个厂站组织节点），演示数据按单元生成
type supUnit struct {
	Idx      int
	PlantID  uint
	Path     string
	Short    string // 金湖
	Code     string // JH
	District string
	Region   string
	Lng, Lat float64
}

func (h *H) supUnits() []supUnit {
	var ps []model.Plant
	h.DB.Order("id").Find(&ps)
	var os []model.Org
	h.DB.Find(&os)
	m := map[uint]model.Org{}
	for _, o := range os {
		m[o.ID] = o
	}
	var out []supUnit
	for i, p := range ps {
		o, ok := m[p.OrgID]
		if !ok || o.Path == "" {
			continue
		}
		code := strings.TrimPrefix(o.Code, "P-")
		if code == "" {
			code = fmt.Sprintf("U%d", p.ID)
		}
		out = append(out, supUnit{Idx: i, PlantID: p.ID, Path: o.Path, Short: strings.TrimSuffix(p.ShortName, "厂"), Code: code,
			District: p.District, Region: m[o.ParentID].Name, Lng: o.Lng, Lat: o.Lat})
	}
	return out
}

// supChildNamer 返回 org_path → 下级单位名：集团视角归到区域，区域视角归到厂站，厂站视角为本单位
func (h *H) supChildNamer(cur model.Org) func(string) string {
	var os []model.Org
	h.DB.Where("path LIKE ?", cur.Path+"%").Find(&os)
	var ps []model.Plant
	h.DB.Find(&ps)
	short := map[uint]string{}
	for _, p := range ps {
		short[p.OrgID] = strings.TrimSuffix(p.ShortName, "厂")
	}
	name := map[string]string{}
	for _, o := range os {
		n := strings.TrimSuffix(o.Name, "区域")
		if s, ok := short[o.ID]; ok && s != "" {
			n = s
		}
		name[strconv.FormatUint(uint64(o.ID), 10)] = n
	}
	self := name[strconv.FormatUint(uint64(cur.ID), 10)]
	if self == "" {
		self = cur.Name
	}
	return func(path string) string {
		rest := strings.Trim(strings.TrimPrefix(path, cur.Path), "/")
		if rest == "" {
			return self
		}
		seg := strings.SplitN(rest, "/", 2)[0]
		if n, ok := name[seg]; ok {
			return n
		}
		return self
	}
}

// supGroupLabel 当前视角下“下级单位”的称呼
func supGroupLabel(cur model.Org) string {
	switch cur.Type {
	case "group":
		return "区域"
	case "region":
		return "厂站"
	default:
		return "本单位"
	}
}

// supPage 分页参数
func supPage(c *gin.Context, def int) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", strconv.Itoa(def)))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = def
	}
	return page, size
}

// supCode 生成单号：前缀 + 年月日时分秒 + 毫秒
func supCode(prefix string) string {
	n := time.Now()
	return fmt.Sprintf("%s%s%03d", prefix, n.Format("060102150405"), n.Nanosecond()/1e6)
}

// supKV 分组计数
type supKV struct {
	K string `json:"k"`
	N int64  `json:"n"`
}
