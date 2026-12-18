package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"strings"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"testing"
)

func t41LimsDB(t *testing.T) *gorm.DB {
	db, e := gorm.Open(sqlite.Open("file:t41_lims_test_"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.WorkOrder{}, &BizLabRecord{}, &T41LimsSample{}, &T41LimsWorksheet{}, &T41LimsCompare{}, &T41LimsHazwaste{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.Plant{Base: model.Base{ID: 1}, Name: "测试厂"})
	return db
}
func t41LimsReq(h gin.HandlerFunc, m, p, b, u string) int {
	r := gin.New()
	r.Any(p, func(c *gin.Context) {
		sc := &mw.Scope{UserID: 1, PlantIDs: []uint{1}}
		c.Set("sw.scope", sc)
		parts := strings.Split(p, "/")
		for i, part := range parts {
			if (part == "worksheets" || part == "compare") && i+1 < len(parts) {
				c.Params = gin.Params{{Key: "id", Value: parts[i+1]}}
			}
		}
		c.Set(bizCtxKey, &bizCtx{sc: sc, User: model.User{Name: u}})
		h(c)
	})
	w := httptest.NewRecorder()
	q := httptest.NewRequest(m, p, strings.NewReader(b))
	q.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, q)
	return w.Code
}
func TestT41LimsCalculation(t *testing.T) {
	db := t41LimsDB(t)
	h := &H{DB: db}
	w := T41LimsWorksheet{PlantID: 1, TitrationVol: 10, BlankVol: 2, Factor: 2}
	t41Calc(&w)
	if w.CalcResult != 16 {
		t.Fatal(w.CalcResult)
	}
	_ = h
}
func TestT41LimsQAGate(t *testing.T) {
	db := t41LimsDB(t)
	h := &H{DB: db}
	w := T41LimsWorksheet{PlantID: 1, ParallelA: 100, ParallelB: 120, Analyst: "同人"}
	t41Calc(&w)
	db.Create(&w)
	if c := t41LimsReq(h.t41WorksheetSubmit, "POST", "/worksheets/1/submit", "{}", "同人"); c != 400 {
		t.Fatal(c)
	}
}
func TestT41LimsThreeLevelReviewAndCompareToWO(t *testing.T) {
	db := t41LimsDB(t)
	h := &H{DB: db}
	w := T41LimsWorksheet{
		PlantID: 1, ItemName: "余氯", ItemCode: "CL2", Unit: "mg/L",
		ParallelA: 0.45, ParallelB: 0.47, SpikeAdded: 0.46,
		GbDailyLimit: 0.8, GbInstLimit: 1.0, CorpInnerLimit: 0.6,
		Analyst: "张化验",
	}
	t41Calc(&w)
	db.Create(&w)

	if c := t41LimsReq(h.t41WorksheetSubmit, "POST", "/worksheets/1/submit", "{}", "张化验"); c != 200 {
		t.Fatalf("合格质控提交初审应成功，实际 %d", c)
	}
	if c := t41LimsReq(h.t41WorksheetReview, "POST", "/worksheets/1/review", "{}", "张化验"); c != 400 {
		t.Fatalf("同人复核应返回 400，实际 %d", c)
	}
	if c := t41LimsReq(h.t41WorksheetReview, "POST", "/worksheets/1/review", "{}", "李复核"); c != 200 {
		t.Fatalf("异人复核应成功，实际 %d", c)
	}
	if c := t41LimsReq(h.t41WorksheetPublish, "POST", "/worksheets/1/publish", "{}", "李复核"); c != 400 {
		t.Fatalf("与复核人同人发布应返回 400，实际 %d", c)
	}
	if c := t41LimsReq(h.t41WorksheetPublish, "POST", "/worksheets/1/publish", "{}", "王主管"); c != 200 {
		t.Fatalf("三级异人审签发布应成功，实际 %d", c)
	}
	var labCnt int64
	db.Model(&BizLabRecord{}).Count(&labCnt)
	if labCnt != 1 {
		t.Fatalf("发布应事务回写 1 条 BizLabRecord，实际 %d", labCnt)
	}

	cmp := T41LimsCompare{PlantID: 1, InstrumentName: "余氯在线仪", ItemName: "余氯", OnlineVal: 0.55, LabVal: 0.40, RelErrorPct: 37.5, ThresholdPct: 10, IsOverDiff: true, Creator: "张化验"}
	db.Create(&cmp)
	if c := t41LimsReq(h.t41CompareToWO, "POST", "/compare/1/to-wo", "{}", "张化验"); c != 200 {
		t.Fatalf("超差生成校准工单应成功，实际 %d", c)
	}
	if c := t41LimsReq(h.t41CompareToWO, "POST", "/compare/1/to-wo", "{}", "张化验"); c != 400 {
		t.Fatalf("重复生成工单应返回 400，实际 %d", c)
	}
	var woCnt int64
	db.Model(&model.WorkOrder{}).Count(&woCnt)
	if woCnt != 1 {
		t.Fatalf("应仅生成 1 张校准工单，实际 %d", woCnt)
	}
}
func TestT41LimsPolishIdempotent(t *testing.T) {
	emptyDb, e := gorm.Open(sqlite.Open("file:t41_lims_empty?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e := PolishT41LimsDemoData(emptyDb); e != nil {
		t.Fatal(e)
	}
	if emptyDb.Migrator().HasTable(&T41LimsSample{}) {
		t.Fatal("空库不应自动建表")
	}

	db := t41LimsDB(t)
	if e := PolishT41LimsDemoData(db); e != nil {
		t.Fatal(e)
	}
	var a, b int64
	db.Model(&T41LimsSample{}).Count(&a)
	if a == 0 {
		t.Fatal("应幂等生成示例采样数据")
	}
	if e := PolishT41LimsDemoData(db); e != nil {
		t.Fatal(e)
	}
	db.Model(&T41LimsSample{}).Count(&b)
	if a != b {
		t.Fatal(a, b)
	}
}
