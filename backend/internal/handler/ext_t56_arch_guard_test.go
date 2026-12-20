package handler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"swplatform/internal/cache"
	"swplatform/internal/model"
	"swplatform/internal/testutil"
)

const (
	// archGuardAutoMigrateCeiling 为 handler 生产文件 AutoMigrate(...) 调用总数的棘轮基线天花板（只许减不许增）。
	archGuardAutoMigrateCeiling = 130
	// archGuardRoundFuncCeiling 为 handler 生产文件内重复数值舍入函数定义的棘轮基线天花板（只许减不许增）。
	// T57 轨道 3 由 52 压降至 12（彻底删除 40 个；保留 10 个被 *_test.go 引用的存量函数及 2 个被白名单外文件引用的薄转发 dataRound / ruralRound）。
	archGuardRoundFuncCeiling = 12
)

var archGuardRoundFuncPattern = regexp.MustCompile(`^(r[0-9]+|round[0-9]*|[a-zA-Z0-9_]+Round[0-9]*)$`)

func parseHandlerProdFiles(t *testing.T) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("读取 handler 目录失败: %v", err)
	}
	fset := token.NewFileSet()
	parsed := make(map[string]*ast.File)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Clean(name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("解析源文件 %s 失败: %v", name, err)
		}
		parsed[name] = f
	}
	if len(parsed) == 0 {
		t.Fatal("未扫描到任何 handler 生产 Go 文件，请确认测试工作目录是否正确")
	}
	return fset, parsed
}

// TestArchGuard_NoFatalInInit 禁止任何 handler 生产文件的 init() 函数体内调用 log.Fatal / log.Fatalf / os.Exit。
func TestArchGuard_NoFatalInInit(t *testing.T) {
	fset, files := parseHandlerProdFiles(t)
	var violations []string

	for name, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Name.Name != "init" || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkgIdent, ok := sel.X.(*ast.Ident)
				if !ok {
					return true
				}
				if (pkgIdent.Name == "log" && (sel.Sel.Name == "Fatal" || sel.Sel.Name == "Fatalf")) ||
					(pkgIdent.Name == "os" && sel.Sel.Name == "Exit") {
					pos := fset.Position(call.Pos())
					violations = append(violations, pos.String()+": "+pkgIdent.Name+"."+sel.Sel.Name)
					t.Errorf("架构守护失败：%s:%d 在 init() 中禁止调用 %s.%s（会导致单测或服务启动不可恢复中断，请改为返回 error 由启动入口统一处理）",
						name, pos.Line, pkgIdent.Name, sel.Sel.Name)
				}
				return true
			})
		}
	}
	t.Logf("架构守护统计：init() 非法退出调用 = %d（上限 0）", len(violations))
}

// TestArchGuard_AutoMigrateRatchet 锁定 handler 生产文件内 AutoMigrate(...) 调用总数（只许减不许增）。
func TestArchGuard_AutoMigrateRatchet(t *testing.T) {
	fset, files := parseHandlerProdFiles(t)
	count := 0
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if ok && sel.Sel.Name == "AutoMigrate" {
				count++
				_ = fset
			}
			return true
		})
	}
	t.Logf("架构守护统计：handler AutoMigrate() 调用总数 = %d（棘轮基线天花板 %d）", count, archGuardAutoMigrateCeiling)
	if count > archGuardAutoMigrateCeiling {
		t.Errorf("架构守护失败：handler 生产文件 AutoMigrate() 调用数从基线 %d 增长至 %d（只许减不许增）。请将新增表结构与索引变更统一沉淀至 backend/migrations/，禁止在业务 handler 中散落建表。",
			archGuardAutoMigrateCeiling, count)
	}
}

// TestArchGuard_RoundFuncRatchet 锁定 handler 生产文件内重复定义的舍入函数数量（只许减不许增）。
func TestArchGuard_RoundFuncRatchet(t *testing.T) {
	fset, files := parseHandlerProdFiles(t)
	var hits []string
	for name, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if archGuardRoundFuncPattern.MatchString(fn.Name.Name) {
				pos := fset.Position(fn.Pos())
				hits = append(hits, name+":"+pos.String()+":"+fn.Name.Name)
			}
		}
	}
	t.Logf("架构守护统计：handler 舍入函数定义总数 = %d（棘轮基线天花板 %d）", len(hits), archGuardRoundFuncCeiling)
	if len(hits) > archGuardRoundFuncCeiling {
		t.Errorf("架构守护失败：handler 生产文件重复舍入函数数从基线 %d 增长至 %d（只许减不许增）。请统一调用 internal/httputil 的 Round/Round1/Round2/Round3/Round4，不再新增私有 round 辅助函数。",
			archGuardRoundFuncCeiling, len(hits))
		for _, h := range hits {
			t.Logf("  命中函数: %s", h)
		}
	}
}

// TestCkValidRatesCache 验证 ckValidRates 在注入 h.Cache 时命中 30s 缓存，在未注入 h.Cache 时不跨实例串缓存。
func TestCkValidRatesCache(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	fx := testutil.SeedBasicFixture(t, db)
	now := time.Now().Truncate(time.Hour)
	start := now.Add(-24 * time.Hour)

	if err := db.Create(&model.MetricPoint{PlantID: fx.Plant1.ID, Code: complianceCodes[0], TS: start.Add(time.Hour), Value: 10}).Error; err != nil {
		t.Fatalf("写入测试 MetricPoint 失败: %v", err)
	}

	store := cache.NewMemory()
	h := &H{DB: db, Cache: store}

	// 首次调用写入缓存（使用乱序重复厂站 ID 验证 sortedPlantKey 归一化）
	by1, src1 := h.ckValidRates([]uint{fx.Plant2.ID, fx.Plant1.ID, fx.Plant1.ID}, start, now)
	if src1 == "" || by1[fx.Plant1.ID] <= 0 {
		t.Fatalf("首次 ckValidRates 返回异常: by=%v src=%q", by1, src1)
	}

	// 删除底层记录后再次调用，应命中 30s 缓存返回相同结果
	db.Where("plant_id = ?", fx.Plant1.ID).Delete(&model.MetricPoint{})
	by2, src2 := h.ckValidRates([]uint{fx.Plant1.ID, fx.Plant2.ID}, start, now)
	if src2 != src1 || by2[fx.Plant1.ID] != by1[fx.Plant1.ID] {
		t.Fatalf("缓存未命中: first=(%v,%q) second=(%v,%q)", by1, src1, by2, src2)
	}

	// 未注入 Cache 的 handler 实例不应读写上述缓存，应直接查库得到空结果
	hNoCache := &H{DB: db}
	by3, _ := hNoCache.ckValidRates([]uint{fx.Plant1.ID, fx.Plant2.ID}, start, now)
	if by3[fx.Plant1.ID] != 0 {
		t.Fatalf("未注入 h.Cache 不应命中缓存: %v", by3)
	}
}
