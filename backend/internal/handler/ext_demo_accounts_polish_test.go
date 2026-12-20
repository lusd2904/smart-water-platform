package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"swplatform/internal/auth"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func openDemoAccountsPolishTestDB(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	return db
}

func TestPolishDemoRoleAccountsEmptyDatabaseNoOp(t *testing.T) {
	if err := PolishDemoRoleAccounts(nil); err != nil {
		t.Fatalf("nil db should return nil, got: %v", err)
	}

	// 未建表空库直接跳过
	rawDB := openDemoAccountsPolishTestDB(t, "file:t3802_raw_empty?mode=memory&cache=shared")
	if err := PolishDemoRoleAccounts(rawDB); err != nil {
		t.Fatalf("empty db without tables should return nil, got: %v", err)
	}

	// 已建表但 orgs/roles 为空时严禁创建组织/角色/用户
	db := openDemoAccountsPolishTestDB(t, "file:t3802_migrated_empty?mode=memory&cache=shared")
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.Role{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoRoleAccounts(db); err != nil {
		t.Fatalf("empty migrated db should return nil, got: %v", err)
	}
	var orgCnt, roleCnt, userCnt int64
	db.Model(&model.Org{}).Count(&orgCnt)
	db.Model(&model.Role{}).Count(&roleCnt)
	db.Model(&model.User{}).Count(&userCnt)
	if orgCnt != 0 || roleCnt != 0 || userCnt != 0 {
		t.Fatalf("empty db must stay empty: orgs=%d roles=%d users=%d", orgCnt, roleCnt, userCnt)
	}

	// 仅存在 orgs 但 roles 为空时也必须跳过
	if err := db.Create(&model.Org{Code: "G-SZ", Name: "苏水环境集团", Type: "group", Path: "/1/"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoRoleAccounts(db); err != nil {
		t.Fatalf("db without roles should return nil, got: %v", err)
	}
	db.Model(&model.User{}).Count(&userCnt)
	if userCnt != 0 {
		t.Fatalf("db without roles must not create users, got %d", userCnt)
	}
}

func TestPolishDemoRoleAccountsHealAlignProtectAndIdempotent(t *testing.T) {
	db := openDemoAccountsPolishTestDB(t, "file:t3802_heal_full?mode=memory&cache=shared")
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.Role{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("ALTER TABLE users ADD COLUMN disabled BOOLEAN NOT NULL DEFAULT 0").Error; err != nil {
		t.Fatalf("add disabled column: %v", err)
	}

	orgGroup := model.Org{Code: "G-SZ", Name: "苏水环境集团（演示）", Type: "group", Path: "/1/"}
	orgRegion := model.Org{Code: "R-YQ", Name: "园区-吴中区域", Type: "region", Path: "/1/2/"}
	orgPJ := model.Org{Code: "P-PJ", Name: "平江水质净化厂", Type: "plant", Path: "/1/2/3/"}
	orgJH := model.Org{Code: "P-JH", Name: "金湖水质净化厂", Type: "plant", Path: "/1/2/4/"}
	for _, o := range []*model.Org{&orgGroup, &orgRegion, &orgPJ, &orgJH} {
		if err := db.Create(o).Error; err != nil {
			t.Fatal(err)
		}
	}

	roleAdmin := model.Role{Code: "admin", Name: "系统管理员", Perms: "*"}
	roleGroup := model.Role{Code: "group_mgr", Name: "集团管理", Perms: "nav.*"}
	rolePlant := model.Role{Code: "plant_mgr", Name: "厂长", Perms: "nav.*"}
	roleOp := model.Role{Code: "operator", Name: "运行班组", Perms: "nav.wwtp"}
	for _, r := range []*model.Role{&roleAdmin, &roleGroup, &rolePlant, &roleOp} {
		if err := db.Create(r).Error; err != nil {
			t.Fatal(err)
		}
	}

	adminHash := auth.Hash("Sw@2026")
	jituanHash := auth.Hash("Sw@2026")
	quyuHash := auth.Hash("Sw@2026")
	jinhuOldHash := auth.Hash("OldPwd@2025")
	customHash := auth.Hash("CustomSecret@99")

	seedUsers := []model.User{
		{Username: "admin", Password: adminHash, Name: "系统管理员", RoleID: roleAdmin.ID, OrgID: orgGroup.ID},
		{Username: "jituan", Password: jituanHash, Name: "集团调度中心", RoleID: roleGroup.ID, OrgID: orgGroup.ID},
		{Username: "quyu", Password: quyuHash, Name: "园区-吴中区域经理", RoleID: roleGroup.ID, OrgID: orgRegion.ID},
		{Username: "jinhu", Password: jinhuOldHash, Name: "金湖厂厂长", RoleID: 0, OrgID: orgPJ.ID},
		{Username: "custom_user", Password: customHash, Name: "外部运维人员", RoleID: rolePlant.ID, OrgID: orgPJ.ID},
	}
	if err := db.Create(&seedUsers).Error; err != nil {
		t.Fatal(err)
	}
	// 将 jinhu 与 custom_user 置为禁用，验证前者恢复启用而后者原封不动
	if err := db.Model(&model.User{}).Where("username IN ?", []string{"jinhu", "custom_user"}).Update("disabled", true).Error; err != nil {
		t.Fatal(err)
	}

	if err := PolishDemoRoleAccounts(db); err != nil {
		t.Fatalf("first PolishDemoRoleAccounts failed: %v", err)
	}

	readDisabled := func(username string) bool {
		var row struct {
			Disabled bool `gorm:"column:disabled"`
		}
		if err := db.Model(&model.User{}).Select("disabled").Where("username = ?", username).Take(&row).Error; err != nil {
			t.Fatalf("read disabled for %s: %v", username, err)
		}
		return row.Disabled
	}

	// 验证默认场景下 jinhu 启用状态、角色与金湖厂组织自愈，但既有非空口令不被覆盖
	var gotJinhu model.User
	if err := db.Where("username = ?", "jinhu").First(&gotJinhu).Error; err != nil {
		t.Fatal(err)
	}
	if gotJinhu.Password != jinhuOldHash || !auth.Check(gotJinhu.Password, "OldPwd@2025") || auth.Check(gotJinhu.Password, "Sw@2026") {
		t.Fatal("jinhu existing password should be preserved by default")
	}
	if readDisabled("jinhu") {
		t.Fatal("jinhu should be re-enabled (disabled=false)")
	}
	if gotJinhu.RoleID != rolePlant.ID || gotJinhu.OrgID != orgJH.ID {
		t.Fatalf("jinhu binding mismatch: roleId=%d (want %d) orgId=%d (want %d)", gotJinhu.RoleID, rolePlant.ID, gotJinhu.OrgID, orgJH.ID)
	}

	// 验证 banzu 缺失时自动补全并绑定 operator + 金湖厂
	var gotBanzu model.User
	if err := db.Where("username = ?", "banzu").First(&gotBanzu).Error; err != nil {
		t.Fatalf("banzu should be created automatically: %v", err)
	}
	if !auth.Check(gotBanzu.Password, "Sw@2026") {
		t.Fatal("banzu password should match Sw@2026")
	}
	if readDisabled("banzu") {
		t.Fatal("banzu should be enabled")
	}
	if gotBanzu.RoleID != roleOp.ID || gotBanzu.OrgID != orgJH.ID {
		t.Fatalf("banzu binding mismatch: roleId=%d (want %d) orgId=%d (want %d)", gotBanzu.RoleID, roleOp.ID, gotBanzu.OrgID, orgJH.ID)
	}

	// 验证原本已正确的 admin/jituan/quyu 未发生无谓重写（bcrypt 哈希完全一致）
	for username, wantHash := range map[string]string{
		"admin":  adminHash,
		"jituan": jituanHash,
		"quyu":   quyuHash,
	} {
		var u model.User
		if err := db.Where("username = ?", username).First(&u).Error; err != nil {
			t.Fatal(err)
		}
		if u.Password != wantHash {
			t.Fatalf("%s password hash was unnecessarily rewritten", username)
		}
	}

	// 验证非演示用户 custom_user 密码与状态原封不动
	var gotCustom model.User
	if err := db.Where("username = ?", "custom_user").First(&gotCustom).Error; err != nil {
		t.Fatal(err)
	}
	if gotCustom.Password != customHash || !auth.Check(gotCustom.Password, "CustomSecret@99") || auth.Check(gotCustom.Password, "Sw@2026") {
		t.Fatal("custom_user password was modified unexpectedly")
	}
	if !readDisabled("custom_user") {
		t.Fatal("custom_user disabled flag was modified unexpectedly")
	}
	if gotCustom.RoleID != rolePlant.ID || gotCustom.OrgID != orgPJ.ID || gotCustom.Name != "外部运维人员" {
		t.Fatalf("custom_user attributes modified: %+v", gotCustom)
	}

	// 二次重复执行完全幂等：无报错、无重复账号、零脏写（哈希保持逐字节不变）
	var beforeUsers []model.User
	if err := db.Order("id asc").Find(&beforeUsers).Error; err != nil {
		t.Fatal(err)
	}
	if len(beforeUsers) != 6 {
		t.Fatalf("expected 6 users after first polish, got %d", len(beforeUsers))
	}

	if err := PolishDemoRoleAccounts(db); err != nil {
		t.Fatalf("second PolishDemoRoleAccounts failed: %v", err)
	}

	var afterUsers []model.User
	if err := db.Order("id asc").Find(&afterUsers).Error; err != nil {
		t.Fatal(err)
	}
	if len(afterUsers) != len(beforeUsers) {
		t.Fatalf("rerun changed user count: before=%d after=%d", len(beforeUsers), len(afterUsers))
	}
	for i := range beforeUsers {
		if afterUsers[i].Username != beforeUsers[i].Username ||
			afterUsers[i].Password != beforeUsers[i].Password ||
			afterUsers[i].RoleID != beforeUsers[i].RoleID ||
			afterUsers[i].OrgID != beforeUsers[i].OrgID {
			t.Fatalf("rerun modified user %s unexpectedly", beforeUsers[i].Username)
		}
	}

	// 显式开启 SW_DEMO_RESET_PASSWORDS=true 时，重置演示账号口令，非演示账号依然不受影响
	t.Setenv("SW_DEMO_RESET_PASSWORDS", "true")
	if err := PolishDemoRoleAccounts(db); err != nil {
		t.Fatalf("PolishDemoRoleAccounts with reset flag failed: %v", err)
	}
	if err := db.Where("username = ?", "jinhu").First(&gotJinhu).Error; err != nil {
		t.Fatal(err)
	}
	if !auth.Check(gotJinhu.Password, "Sw@2026") || auth.Check(gotJinhu.Password, "OldPwd@2025") {
		t.Fatal("jinhu password should be reset to Sw@2026 when SW_DEMO_RESET_PASSWORDS=true")
	}
	if err := db.Where("username = ?", "custom_user").First(&gotCustom).Error; err != nil {
		t.Fatal(err)
	}
	if gotCustom.Password != customHash || !auth.Check(gotCustom.Password, "CustomSecret@99") || auth.Check(gotCustom.Password, "Sw@2026") {
		t.Fatal("custom_user password must never be modified even when SW_DEMO_RESET_PASSWORDS=true")
	}
	if !readDisabled("custom_user") {
		t.Fatal("custom_user disabled flag must never be modified even when SW_DEMO_RESET_PASSWORDS=true")
	}
}

func TestPolishDemoRoleAccountsStandardSchemaAndLogin(t *testing.T) {
	db := openDemoAccountsPolishTestDB(t, "file:t3802_std_login?mode=memory&cache=shared")
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.Role{}, &model.User{}); err != nil {
		t.Fatal(err)
	}

	// 不含标准 code（测试按 type 与金湖厂名回退定位）且无 disabled 列的标准 model.User 表
	orgGroup := model.Org{Code: "GRP-1", Name: "水务集团", Type: "group", Path: "/1/"}
	orgRegion := model.Org{Code: "REG-1", Name: "姑苏片区", Type: "region", Path: "/1/2/"}
	orgPlant := model.Org{Code: "PLT-9", Name: "示范厂站", Type: "plant", Path: "/1/2/3/"}
	for _, o := range []*model.Org{&orgGroup, &orgRegion, &orgPlant} {
		if err := db.Create(o).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.Plant{OrgID: orgPlant.ID, Name: "金湖水质净化厂", ShortName: "金湖厂"}).Error; err != nil {
		t.Fatal(err)
	}

	roleAdmin := model.Role{Code: "admin", Name: "系统管理员", Perms: "*"}
	roleGroup := model.Role{Code: "group_mgr", Name: "集团管理", Perms: "nav.*"}
	rolePlant := model.Role{Code: "plant_mgr", Name: "厂长", Perms: "nav.*"}
	roleOp := model.Role{Code: "operator", Name: "运行班组", Perms: "nav.wwtp"}
	for _, r := range []*model.Role{&roleAdmin, &roleGroup, &rolePlant, &roleOp} {
		if err := db.Create(r).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.User{Username: "jinhu", Password: "broken-hash", Name: "金湖厂厂长", RoleID: rolePlant.ID, OrgID: orgPlant.ID}).Error; err != nil {
		t.Fatal(err)
	}

	if err := PolishDemoRoleAccounts(db); err != nil {
		t.Fatalf("PolishDemoRoleAccounts on standard schema failed: %v", err)
	}
	// 默认不覆盖已存在的非空口令
	var keptJinhu model.User
	if err := db.Where("username = ?", "jinhu").First(&keptJinhu).Error; err != nil {
		t.Fatal(err)
	}
	if keptJinhu.Password != "broken-hash" {
		t.Fatalf("expected existing non-empty password to be kept by default, got %q", keptJinhu.Password)
	}
	// 显式开启重置开关后恢复默认口令并验证 5 个演示账号均可登录
	t.Setenv("SW_DEMO_RESET_PASSWORDS", "true")
	if err := PolishDemoRoleAccounts(db); err != nil {
		t.Fatalf("PolishDemoRoleAccounts with reset flag on standard schema failed: %v", err)
	}

	gin.SetMode(gin.TestMode)
	h := &H{DB: db, Signer: auth.NewSigner("t3802-test-secret")}
	r := gin.New()
	r.POST("/api/auth/login", h.login)

	for _, tc := range []struct {
		username string
		wantRole string
		wantOrg  uint
	}{
		{"admin", "admin", orgGroup.ID},
		{"jituan", "group_mgr", orgGroup.ID},
		{"quyu", "group_mgr", orgRegion.ID},
		{"jinhu", "plant_mgr", orgPlant.ID},
		{"banzu", "operator", orgPlant.ID},
	} {
		body, _ := json.Marshal(map[string]string{"username": tc.username, "password": "Sw@2026"})
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("login %s failed: status=%d body=%s", tc.username, w.Code, w.Body.String())
		}
		var respBody struct {
			Data struct {
				Token string `json:"token"`
				User  struct {
					Username string `json:"username"`
					OrgID    uint   `json:"orgId"`
					Role     struct {
						Code string `json:"code"`
					} `json:"role"`
				} `json:"user"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &respBody); err != nil {
			t.Fatalf("decode login response for %s: %v", tc.username, err)
		}
		if respBody.Data.Token == "" || respBody.Data.User.Role.Code != tc.wantRole || respBody.Data.User.OrgID != tc.wantOrg {
			t.Fatalf("login %s unexpected payload: %+v", tc.username, respBody.Data)
		}
	}
}
