package ruralrevital

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"swplatform/internal/httputil"
	"swplatform/internal/middleware"
	"swplatform/internal/model"
	"sync"
	"testing"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}
func steward(t *testing.T, db *gorm.DB) GridSteward {
	t.Helper()
	s := GridSteward{PlantID: 1, StewardCode: "管护-001", StewardName: "张建民", VillageName: "青河村", AnnualFundWan: 3, AssessStatus: "合格"}
	if err := db.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

func Test收缴率95边界(t *testing.T) {
	db := testDB(t)
	s := steward(t, db)
	row := FeeCollect{PlantID: 1, StewardID: s.ID, Period: "2026-12", DueYuan: 200, CollectedYuan: 190}
	if err := CreateFeeCollect(db, &row); err != nil {
		t.Fatal(err)
	}
	if row.CollectRatePct != 95 || !row.TargetMet {
		t.Fatalf("95%%边界不正确：%+v", row)
	}
	bad := FeeCollect{PlantID: 1, StewardID: s.ID, Period: "2026-12", DueYuan: 0}
	if CreateFeeCollect(db, &bad) == nil {
		t.Fatal("应拒绝零应收金额")
	}
}
func Test基金强制待拨付及拨付门禁(t *testing.T) {
	db := testDB(t)
	s := steward(t, db)
	if err := db.Model(&GridSteward{}).Where("id = ?", s.ID).Update("used_fund_wan", 2.5).Error; err != nil {
		t.Fatal(err)
	}
	row := FundGrant{Base: model.Base{ID: 99}, PlantID: 1, StewardID: s.ID, GrantNo: "维修-01", AcceptDocNo: "验收-01", AuditedWan: 1, Applicant: "赵工", Approver: "伪造审批", Status: "已拨付"}
	if err := CreateFundGrant(db, &row); err != nil {
		t.Fatal(err)
	}
	if row.ID == 0 || row.Status != "待拨付" || row.Approver != "" || row.DisbursedAt != nil {
		t.Fatalf("创建状态未被安全重置：%+v", row)
	}
	if DisburseFundGrant(db, row.ID, " 赵工 ") == nil {
		t.Fatal("应阻止申请人自审")
	}
	if DisburseFundGrant(db, row.ID, "财务李敏") == nil {
		t.Fatal("预算仅3万元，累计拨付4万元应拒绝")
	}
	var got FundGrant
	if err := db.First(&got, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != "待拨付" {
		t.Fatal("失败拨付不应改变状态")
	}
}
func Test并发拨付仅成功一次(t *testing.T) {
	db := testDB(t)
	s := steward(t, db)
	row := FundGrant{PlantID: 1, StewardID: s.ID, GrantNo: "维修-并发", AcceptDocNo: "验收-并发", AuditedWan: 1, Applicant: "申请人"}
	if err := CreateFundGrant(db, &row); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := DisburseFundGrant(db, row.ID, "审批人")
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				ok++
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("成功次数=%d", ok)
	}
	var got GridSteward
	if err := db.First(&got, s.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.UsedFundWan != 1 {
		t.Fatalf("累计拨付金额=%v", got.UsedFundWan)
	}
}
func Test末梢水质联动整改(t *testing.T) {
	db := testDB(t)
	s := steward(t, db)
	row := QualityAudit{PlantID: 1, StewardID: s.ID, AuditNo: "抽检-01", ResidualClMgL: 0.04, TurbidityNTU: 0.4}
	if err := CreateQualityAudit(db, &row); err != nil {
		t.Fatal(err)
	}
	if row.Passed {
		t.Fatal("余氯低于阈值应不合格")
	}
	var got GridSteward
	if err := db.First(&got, s.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.AssessStatus != "待整改" {
		t.Fatalf("状态=%s", got.AssessStatus)
	}
	good := QualityAudit{PlantID: 1, StewardID: s.ID, AuditNo: "抽检-02", ResidualClMgL: 0.08, TurbidityNTU: 0.5}
	if err := CreateQualityAudit(db, &good); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&got, s.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.AssessStatus != "待整改" {
		t.Fatal("合格抽检不得自动覆盖整改状态")
	}
}
func Test厂站范围空切片failClosed(t *testing.T) {
	db := testDB(t)
	steward(t, db)
	var rows []GridSteward
	if err := httputil.ApplyPlantScope(db.Model(&GridSteward{}), "plant_id", []uint{}).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatal("空授权范围应无记录")
	}
	if httputil.ContainsPlant(nil, 1) || httputil.ContainsPlant([]uint{}, 1) || httputil.ContainsPlant([]uint{2}, 1) {
		t.Fatal("空范围或未授权厂站不应通过")
	}
	if !httputil.ContainsPlant([]uint{1}, 1) {
		t.Fatal("授权厂站应匹配")
	}
}

func Test厂站范围仅管理员空值回退(t *testing.T) {
	db := testDB(t)
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants(id) VALUES (4),(7)").Error; err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	adminCtx, _ := gin.CreateTestContext(nil)
	adminCtx.Request = httptest.NewRequest("GET", "/", nil)
	adminCtx.Set("sw.scope", &middleware.Scope{Role: " ADMIN ", PlantIDs: nil})
	h := &Handler{DB: db}
	ids := h.plantIDs(adminCtx)
	if len(ids) != 2 || ids[0] != 4 || ids[1] != 7 {
		t.Fatalf("管理员回退范围错误：%v", ids)
	}
	userCtx, _ := gin.CreateTestContext(nil)
	userCtx.Request = httptest.NewRequest("GET", "/", nil)
	userCtx.Set("sw.scope", &middleware.Scope{Role: "operator", PlantIDs: nil})
	if userIDs := h.plantIDs(userCtx); userIDs != nil {
		t.Fatalf("普通用户不应回退：%v", userIDs)
	}
	emptyCtx, _ := gin.CreateTestContext(nil)
	emptyCtx.Request = httptest.NewRequest("GET", "/", nil)
	emptyCtx.Set("sw.scope", &middleware.Scope{Role: "admin", PlantIDs: []uint{}})
	if emptyIDs := h.plantIDs(emptyCtx); len(emptyIDs) != 0 {
		t.Fatalf("显式空授权必须 fail closed：%v", emptyIDs)
	}
}
func Test演示数据幂等(t *testing.T) {
	db := testDB(t)
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants(id) VALUES (1),(2)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var a, b int64
	if err := db.Model(&GridSteward{}).Count(&a).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&GridSteward{}).Count(&b).Error; err != nil {
		t.Fatal(err)
	}
	if a != b || a == 0 {
		t.Fatalf("演示数据非幂等：%d -> %d", a, b)
	}
}

func Test整改复核恢复必须先有合格复检(t *testing.T) {
	db := testDB(t)
	s := steward(t, db)
	failAudit := QualityAudit{PlantID: 1, StewardID: s.ID, AuditNo: "抽检-败", ResidualClMgL: 0.02, TurbidityNTU: 1.5}
	if err := CreateQualityAudit(db, &failAudit); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreAssessment(db, s.ID, []uint{1}); err == nil {
		t.Fatal("无整改后合格复检不应恢复为合格")
	}
	passAudit := QualityAudit{PlantID: 1, StewardID: s.ID, AuditNo: "抽检-胜", ResidualClMgL: 0.08, TurbidityNTU: 0.4}
	if err := CreateQualityAudit(db, &passAudit); err != nil {
		t.Fatal(err)
	}
	got, err := RestoreAssessment(db, s.ID, []uint{1})
	if err != nil || got.AssessStatus != "合格" {
		t.Fatalf("有合格复检应恢复成功：got=%+v err=%v", got, err)
	}
	if _, err := RestoreAssessment(db, s.ID, []uint{1}); err == nil {
		t.Fatal("重复恢复应被拒绝")
	}
}
