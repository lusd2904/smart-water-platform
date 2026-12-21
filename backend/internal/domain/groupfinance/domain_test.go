package groupfinance

import (
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"math"
	"net/http"
	"net/http/httptest"
	"swplatform/internal/httputil"
	"swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/testutil"
	"sync"
	"testing"
)

func fixture(t *testing.T) (*gorm.DB, uint, uint) {
	t.Helper()
	db := testutil.OpenMemorySQLite(t)
	if e := EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	fx := testutil.SeedBasicFixture(t, db)
	cap := CapInstrument{PlantID: fx.Plant1.ID, InstrumentNo: "债券一期", Name: "管网建设", InstrumentType: "专项债", TotalAmountWan: 100, Status: "有效"}
	if e := db.Create(&cap).Error; e != nil {
		t.Fatal(e)
	}
	return db, fx.Plant1.ID, cap.ID
}
func TestDrawdownGates(t *testing.T) {
	db, pid, cid := fixture(t)
	base := Drawdown{PlantID: pid, InstrumentID: cid, DrawdownNo: "拨付一", PurposeType: "行政办公", AmountWan: 1, AuditDocNo: "审核一", Applicant: "甲"}
	if e := submitDrawdown(db, &base, httputil.Actor{UserID: 10}); e == nil {
		t.Fatal("违规用途被接受")
	}
	base.PurposeType = "涉水工程"
	base.AuditDocNo = " "
	if e := submitDrawdown(db, &base, httputil.Actor{UserID: 10}); e == nil {
		t.Fatal("缺少审核单号被接受")
	}
	base.AuditDocNo = "审核一"
	base.Status = "已拨付"
	base.Approver = "伪造审批"
	if e := submitDrawdown(db, &base, httputil.Actor{UserID: 10}); e != nil {
		t.Fatalf("合法申请提交失败: %v", e)
	}
	if base.Status != "待审批" || base.Approver != "" || base.ApplicantUserID != 10 {
		t.Fatalf("受控字段未重置: %+v", base)
	}
	if _, e := approveDrawdown(db, base.ID, []uint{pid}, "伪造异名", httputil.Actor{UserID: 10}); e == nil {
		t.Fatal("同一登录用户伪造姓名审批被接受")
	}
	if _, e := approveDrawdown(db, base.ID, []uint{pid}, " 甲 ", httputil.Actor{UserID: 11}); e == nil {
		t.Fatal("同名自批被接受")
	}
	if row, e := approveDrawdown(db, base.ID, []uint{pid}, "乙", httputil.Actor{UserID: 11}); e != nil || row.Status != "已拨付" || row.ApproverUserID != 11 {
		t.Fatalf("异人审批失败: row=%+v err=%v", row, e)
	}
}
func TestConcurrentDrawdownsNeverOverdraw(t *testing.T) {
	db, pid, cid := fixture(t)
	ids := make([]uint, 8)
	for i := 0; i < 8; i++ {
		in := Drawdown{PlantID: pid, InstrumentID: cid, DrawdownNo: "并发拨付", PurposeType: "设备购置", AmountWan: 20, AuditDocNo: "审核单", Applicant: "申请人"}
		if e := submitDrawdown(db, &in, httputil.Actor{UserID: 10}); e != nil {
			t.Fatalf("提交第%d笔失败: %v", i, e)
		}
		ids[i] = in.ID
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for _, did := range ids {
		wg.Add(1)
		go func(id uint) {
			defer wg.Done()
			if _, e := approveDrawdown(db, id, []uint{pid}, "审批人", httputil.Actor{UserID: 11}); e == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}(did)
	}
	wg.Wait()
	var cap CapInstrument
	if e := db.First(&cap, cid).Error; e != nil {
		t.Fatal(e)
	}
	if cap.UsedAmountWan > 100 {
		t.Fatalf("超额支用: %v", cap.UsedAmountWan)
	}
	if success != 5 || cap.Status != "已结清" {
		t.Fatalf("成功数=%d, 已用=%v 状态=%s", success, cap.UsedAmountWan, cap.Status)
	}
}
func TestConcurrentApproveSameDrawdownOnlyOnce(t *testing.T) {
	db, pid, cid := fixture(t)
	in := Drawdown{PlantID: pid, InstrumentID: cid, DrawdownNo: "单笔并发", PurposeType: "设备购置", AmountWan: 20, AuditDocNo: "审核单", Applicant: "申请人"}
	if e := submitDrawdown(db, &in, httputil.Actor{UserID: 10}); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := approveDrawdown(db, in.ID, []uint{pid}, "审批人", httputil.Actor{UserID: 11}); e == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("重复审批成功次数=%d", ok)
	}
}
func TestConcurrentRepaymentOnlyOnce(t *testing.T) {
	db, pid, cid := fixture(t)
	row := Repayment{PlantID: pid, InstrumentID: cid, RepayNo: "还款一期", Status: "待划款"}
	if e := db.Create(&row).Error; e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := payRepayment(db, row.ID, "财务人员"); e == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("核销成功次数=%d", success)
	}
}
func TestDscrBoundaries(t *testing.T) {
	cases := []struct {
		ebitda float64
		ratio  float64
		risk   string
	}{{119, 1.19, "红色预警"}, {120, 1.2, "黄色关注"}, {149, 1.49, "黄色关注"}, {150, 1.5, "健康"}}
	for _, tc := range cases {
		row, e := buildDscr(DscrTest{Base: model.Base{ID: 9999}, PlantID: 1, InstrumentID: 1, TestNo: "压力测试", ScenarioName: "情景", EbitdaWan: tc.ebitda, DebtServiceWan: 100})
		if e != nil || row.ID != 0 || row.DscrRatio != tc.ratio || row.RiskLevel != tc.risk {
			t.Errorf("ebitda=%v row=%+v err=%v", tc.ebitda, row, e)
		}
	}
	for _, v := range []float64{math.NaN(), math.Inf(1)} {
		if _, e := buildDscr(DscrTest{PlantID: 1, InstrumentID: 1, TestNo: "测", ScenarioName: "情景", EbitdaWan: v, DebtServiceWan: 1}); e == nil {
			t.Errorf("接受非法数值 %v", v)
		}
	}
}
func TestPlantScopesAndDemoIdempotency(t *testing.T) {
	db, pid, _ := fixture(t)
	h := Handler{DB: db}
	gin.SetMode(gin.TestMode)
	newCtx := func(role string, ids []uint) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Set("sw.scope", &middleware.Scope{Role: role, PlantIDs: ids})
		return c
	}
	c := newCtx(" operator ", nil)
	if e := h.allowed(c, pid); e == nil {
		t.Fatal("普通用户空权限未 fail closed")
	}
	c = newCtx("operator", []uint{pid})
	if e := h.allowed(c, pid+100); e == nil {
		t.Fatal("普通用户越权未拒绝")
	}
	c = newCtx("admin", nil)
	if e := h.allowed(c, pid); e != nil {
		t.Fatalf("admin nil 回退失败: %v", e)
	}
	c = newCtx("admin", []uint{})
	if e := h.allowed(c, pid); e == nil {
		t.Fatal("admin 空切片应 fail closed")
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var before [4]int64
	for i, m := range []any{&CapInstrument{}, &Drawdown{}, &Repayment{}, &DscrTest{}} {
		if e := db.Model(m).Count(&before[i]).Error; e != nil {
			t.Fatal(e)
		}
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for i, m := range []any{&CapInstrument{}, &Drawdown{}, &Repayment{}, &DscrTest{}} {
		var n int64
		if e := db.Model(m).Count(&n).Error; e != nil {
			t.Fatal(e)
		}
		if n != before[i] {
			t.Fatalf("演示数据非幂等: %d => %d", before[i], n)
		}
	}
}
func TestHttpAuthorizationAndCreate(t *testing.T) {
	db, pid, cid := fixture(t)
	gin.SetMode(gin.TestMode)
	g := gin.New()
	g.Use(func(c *gin.Context) {
		c.Set("sw.scope", &middleware.Scope{Role: "operator", PlantIDs: []uint{pid}})
		c.Next()
	})
	Register(g.Group("/"), db)
	body, _ := json.Marshal(Drawdown{PlantID: pid + 99, InstrumentID: cid, DrawdownNo: "越权", PurposeType: "涉水工程", AmountWan: 1, AuditDocNo: "审核", Applicant: "甲", Approver: "乙"})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/drawdowns", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	g.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("越权写入状态=%d body=%s", w.Code, w.Body.String())
	}
}
