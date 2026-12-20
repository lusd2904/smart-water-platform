package httputil

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// validSQLIdent 限制列名仅允许合法 SQL 标识符或带单层表别名的标识符（如 plant_id 或 mp.plant_id），防 SQL 注入。
var validSQLIdent = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*(\.[a-zA-Z_][a-zA-Z0-9_]*)?$`)

// ApplyPlantScope 追加厂站数据权限过滤。
// len(plantIDs)==0 或列名未通过标识符白名单校验时，强制追加 "1 = 0" 防止越权或注入。
// col 为空时默认使用 "plant_id"。
func ApplyPlantScope(db *gorm.DB, col string, plantIDs []uint) *gorm.DB {
	if db == nil {
		return nil
	}
	if len(plantIDs) == 0 {
		return db.Where("1 = 0")
	}
	col = strings.TrimSpace(col)
	if col == "" {
		col = "plant_id"
	}
	if !validSQLIdent.MatchString(col) {
		return db.Where("1 = 0")
	}
	return db.Where(col+" IN ?", plantIDs)
}

// ApplyOrgPrefix 追加组织物化路径前缀过滤。
// orgPath 为空或列名未通过标识符白名单校验时，强制追加 "1 = 0" 防止越权或注入。
// col 为空时默认使用 "org_path"。
func ApplyOrgPrefix(db *gorm.DB, col string, orgPath string) *gorm.DB {
	if db == nil {
		return nil
	}
	orgPath = strings.TrimSpace(orgPath)
	if orgPath == "" {
		return db.Where("1 = 0")
	}
	col = strings.TrimSpace(col)
	if col == "" {
		col = "org_path"
	}
	if !validSQLIdent.MatchString(col) {
		return db.Where("1 = 0")
	}
	return db.Where(col+" LIKE ?", orgPath+"%")
}

// ContainsPlant 判断厂站 ID 是否位于允许的数据范围内。
func ContainsPlant(plantIDs []uint, id uint) bool {
	for _, p := range plantIDs {
		if p == id {
			return true
		}
	}
	return false
}

// SortedPlantKey 将厂站 ID 切片去重并升序排序后以逗号拼接，空切片返回 "none"（适用于缓存键）。
func SortedPlantKey(plantIDs []uint) string {
	if len(plantIDs) == 0 {
		return "none"
	}
	cp := make([]uint, len(plantIDs))
	copy(cp, plantIDs)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	parts := make([]string, 0, len(cp))
	for i, id := range cp {
		if i > 0 && id == cp[i-1] {
			continue
		}
		parts = append(parts, strconv.FormatUint(uint64(id), 10))
	}
	return strings.Join(parts, ",")
}

// ParsePageParams 从请求查询参数解析分页参数（支持 page 及 pageSize/size）。
// 当参数缺失、非法或越界时自动归一化至安全范围内，并返回 (page, size, offset)。
func ParsePageParams(c *gin.Context, defSize, maxSize int) (page, size, offset int) {
	if defSize <= 0 {
		defSize = 20
	}
	if maxSize <= 0 {
		maxSize = 100
	}
	if defSize > maxSize {
		defSize = maxSize
	}
	if c == nil {
		return 1, defSize, 0
	}
	page = 1
	if p, err := strconv.Atoi(strings.TrimSpace(c.Query("page"))); err == nil && p > 0 {
		page = p
	}
	rawSize := strings.TrimSpace(c.Query("pageSize"))
	if rawSize == "" {
		rawSize = strings.TrimSpace(c.Query("size"))
	}
	size = defSize
	if s, err := strconv.Atoi(rawSize); err == nil && s > 0 {
		size = s
	}
	if size > maxSize {
		size = maxSize
	}
	offset = (page - 1) * size
	return page, size, offset
}
