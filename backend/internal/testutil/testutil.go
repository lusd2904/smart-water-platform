// Package testutil 提供跨模块复用的内存 SQLite、可选 MySQL 集成测试连接、基础测试夹具与 HTTP JSON 请求辅助函数。
package testutil

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"swplatform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// testPlaceholderHash 仅作单元测试占位哈希使用，并非任何真实或生产口令。
const testPlaceholderHash = "$2a$10$testplaceholderhashnotarealpassword000000000000000000"

var (
	sqliteDBSeq   atomic.Uint64
	safeNameRegex = regexp.MustCompile(`[^a-zA-Z0-9_]+`)
)

// OpenMemorySQLite 打开隔离的纯内存 SQLite 数据库并自动执行 model.All() 迁移。
// 每次调用使用唯一 URI（含测试名与原子序号），并在测试结束时自动关闭底层 *sql.DB。
func OpenMemorySQLite(t *testing.T) *gorm.DB {
	t.Helper()
	name := safeNameRegex.ReplaceAllString(t.Name(), "_")
	dsn := fmt.Sprintf("file:sw_test_%s_%d?mode=memory&cache=shared", name, sqliteDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("打开测试内存 SQLite 失败: %v", err)
	}
	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatalf("执行测试库 AutoMigrate 失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取底层 sql.DB 失败: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

// OpenTestMySQL 读取 SW_TEST_MYSQL_DSN 连接真实 MySQL 进行集成测试；未设置环境变量时自动 skip。
func OpenTestMySQL(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("SW_TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("未设置 SW_TEST_MYSQL_DSN，跳过 MySQL 集成测试")
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("连接测试 MySQL 失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取底层 MySQL sql.DB 失败: %v", err)
	}
	sqlDB.SetMaxOpenConns(10)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(5 * time.Minute)
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		t.Fatalf("测试 MySQL Ping 失败: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

// BasicFixture 包含测试常用的集团/两厂组织树、角色、用户与厂站实体。
type BasicFixture struct {
	RootOrg    model.Org
	Plant1Org  model.Org
	Plant2Org  model.Org
	AdminRole  model.Role
	OpRole     model.Role
	AdminUser  model.User
	Plant1User model.User
	Plant1     model.Plant
	Plant2     model.Plant
}

// SeedBasicFixture 在测试库中幂等地写入最小组织树、角色、用户与两座污水厂数据。
func SeedBasicFixture(t *testing.T, db *gorm.DB) BasicFixture {
	t.Helper()
	if db == nil {
		t.Fatal("SeedBasicFixture: db 不能为空")
	}
	var fx BasicFixture

	// 组织树：集团 -> 一厂 / 二厂
	fx.RootOrg = ensureOrg(t, db, "GRP_TEST", "测试水务集团", "group", 0)
	rootPath := fmt.Sprintf("/%d/", fx.RootOrg.ID)
	if fx.RootOrg.Path != rootPath {
		if err := db.Model(&fx.RootOrg).Update("path", rootPath).Error; err != nil {
			t.Fatalf("更新集团组织路径失败: %v", err)
		}
		fx.RootOrg.Path = rootPath
	}

	fx.Plant1Org = ensureOrg(t, db, "P1_TEST", "城东污水厂组织", "plant", fx.RootOrg.ID)
	p1Path := fmt.Sprintf("%s%d/", rootPath, fx.Plant1Org.ID)
	if fx.Plant1Org.Path != p1Path {
		if err := db.Model(&fx.Plant1Org).Update("path", p1Path).Error; err != nil {
			t.Fatalf("更新一厂组织路径失败: %v", err)
		}
		fx.Plant1Org.Path = p1Path
	}

	fx.Plant2Org = ensureOrg(t, db, "P2_TEST", "城西污水厂组织", "plant", fx.RootOrg.ID)
	p2Path := fmt.Sprintf("%s%d/", rootPath, fx.Plant2Org.ID)
	if fx.Plant2Org.Path != p2Path {
		if err := db.Model(&fx.Plant2Org).Update("path", p2Path).Error; err != nil {
			t.Fatalf("更新二厂组织路径失败: %v", err)
		}
		fx.Plant2Org.Path = p2Path
	}

	// 角色
	fx.AdminRole = ensureRole(t, db, "admin", "系统管理员", "*")
	fx.OpRole = ensureRole(t, db, "operator", "厂站运行员", "cockpit,wwtp,alarm,workorder")

	// 用户（仅写入非真实占位哈希）
	fx.AdminUser = ensureUser(t, db, "test_admin", "测试管理员", fx.AdminRole.ID, fx.RootOrg.ID)
	fx.Plant1User = ensureUser(t, db, "test_plant1_op", "一厂运行员", fx.OpRole.ID, fx.Plant1Org.ID)

	// 两座污水厂
	fx.Plant1 = ensurePlant(t, db, fx.Plant1Org.ID, "城东污水处理厂", "城东厂", 10.0, "AAO_DEEP", "一级A")
	fx.Plant2 = ensurePlant(t, db, fx.Plant2Org.ID, "城西污水处理厂", "城西厂", 8.0, "MBR", "准IV类")

	return fx
}

func ensureOrg(t *testing.T, db *gorm.DB, code, name, orgType string, parentID uint) model.Org {
	t.Helper()
	var o model.Org
	err := db.Where("code = ?", code).First(&o).Error
	if err == nil {
		return o
	}
	o = model.Org{Code: code, Name: name, Type: orgType, ParentID: parentID}
	if err := db.Create(&o).Error; err != nil {
		t.Fatalf("创建测试组织 %s 失败: %v", code, err)
	}
	return o
}

func ensureRole(t *testing.T, db *gorm.DB, code, name, perms string) model.Role {
	t.Helper()
	var r model.Role
	err := db.Where("code = ?", code).First(&r).Error
	if err == nil {
		return r
	}
	r = model.Role{Code: code, Name: name, Perms: perms}
	if err := db.Create(&r).Error; err != nil {
		t.Fatalf("创建测试角色 %s 失败: %v", code, err)
	}
	return r
}

func ensureUser(t *testing.T, db *gorm.DB, username, name string, roleID, orgID uint) model.User {
	t.Helper()
	var u model.User
	err := db.Where("username = ?", username).First(&u).Error
	if err == nil {
		return u
	}
	u = model.User{
		Username: username,
		Password: testPlaceholderHash,
		Name:     name,
		RoleID:   roleID,
		OrgID:    orgID,
	}
	if err := db.Create(&u).Error; err != nil {
		t.Fatalf("创建测试用户 %s 失败: %v", username, err)
	}
	return u
}

func ensurePlant(t *testing.T, db *gorm.DB, orgID uint, name, shortName string, cap float64, process, standard string) model.Plant {
	t.Helper()
	var p model.Plant
	err := db.Where("org_id = ?", orgID).First(&p).Error
	if err == nil {
		return p
	}
	p = model.Plant{
		OrgID:     orgID,
		BizType:   "wwtp",
		Name:      name,
		ShortName: shortName,
		Capacity:  cap,
		Process:   process,
		Standard:  standard,
		Status:    "online",
	}
	if err := db.Create(&p).Error; err != nil {
		t.Fatalf("创建测试厂站 %s 失败: %v", name, err)
	}
	return p
}

// DoJSON 向指定 http.Handler 发起 JSON 请求，返回响应记录器与尝试解码后的 JSON map（若响应体为非 JSON 对象则 map 为 nil）。
func DoJSON(t *testing.T, r http.Handler, method, path string, headers map[string]string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("序列化请求 JSON 失败: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	var out map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec, out
}
