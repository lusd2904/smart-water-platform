package misconnect

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open("file:"+t.Name()+strconv.FormatInt(time.Now().UnixNano(), 10)+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}

var onlyPlant1 = []uint{1}

// seedFlow 走完登记点位 -> 开立整改单 -> 整改完工，返回处于待复检的点位与整改单。
func seedFlow(t *testing.T, db *gorm.DB, code string) (MisconnectPoint, MisconnectRectify) {
	t.Helper()
	found := time.Now().Add(-5 * time.Hour)
	p := MisconnectPoint{PlantID: 1, PointCode: "P-" + code, Location: "沿河路检查井", MixType: "雨入污", Severity: "严重", SourceUnit: "沿街商户", FoundAt: &found, Reporter: "Reporter", ReporterUserID: 1}
	if e := createPoint(db, &p, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	r := MisconnectRectify{PlantID: 1, PointID: p.ID, OrderNo: "R-" + code, PlanDesc: "封堵错接口", Contractor: "市政队", Creator: "Carol", CreatorUserID: 3}
	if e := createRectify(db, &r, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	if e := finishRectify(db, r.ID, onlyPlant1, time.Now()); e != nil {
		t.Fatal(e)
	}
	return p, r
}

func recheckAt(p MisconnectPoint, r MisconnectRectify, no string, passed bool, ago time.Duration) MisconnectRecheck {
	at := time.Now().Add(-ago)
	return MisconnectRecheck{PlantID: p.PlantID, PointID: p.ID, RectifyID: r.ID, RecheckNo: no, Passed: passed, TurbidityNtu: 3, CodMgL: 20, CheckedAt: &at, Checker: "Alice", CheckerUserID: 2}
}

func isCode(e error, code int) bool {
	var re requestError
	return errors.As(e, &re) && re.code == code
}

func TestPlantIsolationAndEmptyScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	h := &Handler{db}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("GET", "/", nil)
	if len(h.plantIDs(ctx)) != 0 || h.authorized(ctx, 1) {
		t.Fatal("缺少 scope 不得放行")
	}
	ctx.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: nil})
	if len(h.plantIDs(ctx)) != 0 {
		t.Fatal("非 admin 空范围不得放行")
	}
	if _, e := h.query(ctx, &MisconnectPoint{}); !isCode(e, 403) {
		t.Fatalf("空范围查询应 403，实际 %v", e)
	}
	ctx.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: []uint{1}})
	if h.authorized(ctx, 2) {
		t.Fatal("跨厂站授权")
	}
	ctx.Request = httptest.NewRequest("GET", "/?plantId=2", nil)
	if _, e := h.query(ctx, &MisconnectPoint{}); !isCode(e, 403) {
		t.Fatalf("跨厂站查询应 403，实际 %v", e)
	}

	p, r := seedFlow(t, db, "ISO")
	found := time.Now()
	bad := MisconnectPoint{PlantID: 2, PointCode: "X", Location: "l", MixType: "雨入污", Severity: "一般", SourceUnit: "u", Reporter: "r", FoundAt: &found}
	if e := createPoint(db, &bad, onlyPlant1); !isCode(e, 403) {
		t.Fatalf("越权登记应 403，实际 %v", e)
	}
	// 范围含厂站 2 但点位属于厂站 1：整改单厂站必须一致。
	mixed := MisconnectRectify{PlantID: 2, PointID: p.ID, OrderNo: "R-MIX", PlanDesc: "x", Contractor: "c", Creator: "Carol", CreatorUserID: 3}
	if e := createRectify(db, &mixed, []uint{1, 2}); e == nil {
		t.Fatal("跨厂站关联点位被接受")
	}
	// 仅有厂站 2 范围时看不到厂站 1 的整改单。
	if e := finishRectify(db, r.ID, []uint{2}, time.Now()); !errors.Is(e, gorm.ErrRecordNotFound) {
		t.Fatalf("跨厂站完工应找不到记录，实际 %v", e)
	}
	if e := finishRectify(db, r.ID, nil, time.Now()); !isCode(e, 403) {
		t.Fatalf("空范围完工应 403，实际 %v", e)
	}
	rc := recheckAt(p, r, "RC-ISO", true, time.Hour)
	if e := createRecheck(db, &rc, []uint{2}); !isCode(e, 403) {
		t.Fatalf("跨厂站复检应 403，实际 %v", e)
	}
	// 复检的 PointID 与整改单不一致。
	other, _ := seedFlow(t, db, "ISO2")
	wrong := recheckAt(other, r, "RC-WRONG", true, time.Hour)
	if e := createRecheck(db, &wrong, onlyPlant1); e == nil {
		t.Fatal("点位与整改单不匹配的复检被接受")
	}
	if e := closeRecheck(db, 1, nil, "Bob", 9, time.Now()); !isCode(e, 403) {
		t.Fatalf("空范围销号应 403，实际 %v", e)
	}
}

func TestFutureTimestampsRejected(t *testing.T) {
	db := testDB(t)
	future := time.Now().Add(2 * time.Minute)
	p := MisconnectPoint{PlantID: 1, PointCode: "P-F", Location: "l", MixType: "雨入污", Severity: "一般", SourceUnit: "u", Reporter: "r", FoundAt: &future}
	if e := createPoint(db, &p, onlyPlant1); e == nil {
		t.Fatal("未来发现时间被接受")
	}
	pt, r := seedFlow(t, db, "FUT")
	rc := recheckAt(pt, r, "RC-FUT", true, -2*time.Minute)
	if e := createRecheck(db, &rc, onlyPlant1); e == nil {
		t.Fatal("未来检测时间被接受")
	}
	rc = recheckAt(pt, r, "RC-OK", true, time.Hour)
	if e := createRecheck(db, &rc, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	if e := closeRecheck(db, rc.ID, onlyPlant1, "Bob", 9, future); e == nil {
		t.Fatal("未来销号时间被接受")
	}
	pt2, r2 := seedFlow(t, db, "FUT2")
	_ = pt2
	if e := finishRectify(db, r2.ID, onlyPlant1, future); e == nil {
		t.Fatal("未来完工时间被接受")
	}
	pr := ThirdPartyProtect{PlantID: 1, ProjectCode: "PR-FUT", ProjectName: "n", PipeZone: "z", LimitMm: 30, Creator: "Carol", CreatorUserID: 3}
	if e := createProtection(db, &pr, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	if e := monitorProtection(db, pr.ID, onlyPlant1, 1, "Mon", 7, future); e == nil {
		t.Fatal("未来监测时间被接受")
	}
}

func TestRecheckFlowAndDoubleSign(t *testing.T) {
	db := testDB(t)
	p, r := seedFlow(t, db, "FLOW")
	var got MisconnectRectify
	_ = db.First(&got, r.ID).Error
	if got.Status != RectRecheck || got.FinishedAt == nil {
		t.Fatalf("完工后整改单 %s", got.Status)
	}
	// 不合格复检退回整改中。
	fail := recheckAt(p, r, "RC-FAIL", false, 3*time.Hour)
	if e := createRecheck(db, &fail, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	var pp MisconnectPoint
	pp, got = MisconnectPoint{}, MisconnectRectify{}
	_ = db.First(&pp, p.ID).Error
	_ = db.First(&got, r.ID).Error
	if pp.Status != PointWorking || got.Status != RectWorking || got.FinishedAt != nil {
		t.Fatalf("不合格复检未退回: %s/%s", pp.Status, got.Status)
	}
	if e := closeRecheck(db, fail.ID, onlyPlant1, "Bob", 9, time.Now()); e == nil {
		t.Fatal("不合格复检被销号")
	}
	// 整改未完工不得复检。
	early := recheckAt(p, r, "RC-EARLY", true, time.Hour)
	if e := createRecheck(db, &early, onlyPlant1); e == nil {
		t.Fatal("未完工整改单被复检")
	}
	if e := finishRectify(db, r.ID, onlyPlant1, time.Now()); e != nil {
		t.Fatal(e)
	}
	if e := finishRectify(db, r.ID, onlyPlant1, time.Now()); e == nil {
		t.Fatal("重复完工被接受")
	}
	// 合格复检但检测时间早于最近一次失败：禁止销号。
	stale := recheckAt(p, r, "RC-STALE", true, 4*time.Hour)
	if e := createRecheck(db, &stale, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	if e := closeRecheck(db, stale.ID, onlyPlant1, "Bob", 9, time.Now()); e == nil {
		t.Fatal("早于失败复检的合格复检被销号")
	}
	_ = db.Model(&MisconnectRecheck{}).Where("id = ?", stale.ID).Update("checked_at", time.Now().Add(-30*time.Minute)).Error
	for _, c := range []struct {
		name string
		id   uint
		who  string
	}{{"检测人同名", 8, " alice "}, {"检测人同ID", 2, "Zed"}, {"整改人同名", 8, "CAROL"}, {"整改人同ID", 3, "Zed"}, {"无ID", 0, "Bob"}, {"无姓名", 9, " "}} {
		if e := closeRecheck(db, stale.ID, onlyPlant1, c.who, c.id, time.Now()); e == nil {
			t.Fatalf("%s 被接受", c.name)
		}
	}
	if e := closeRecheck(db, stale.ID, onlyPlant1, "Bob", 9, time.Now()); e != nil {
		t.Fatal(e)
	}
	var c MisconnectRecheck
	_ = db.First(&c, stale.ID).Error
	_ = db.First(&pp, p.ID).Error
	_ = db.First(&got, r.ID).Error
	if c.Status != CheckClosed || c.ReviewerUserID != 9 || c.ClosedAt == nil || pp.Status != PointClosed || got.Status != RectDone {
		t.Fatalf("销号结果异常 %s/%s/%s", c.Status, pp.Status, got.Status)
	}
	if e := closeRecheck(db, stale.ID, onlyPlant1, "Dave", 10, time.Now()); e == nil {
		t.Fatal("重复销号被接受")
	}
}

func TestCloseRejectsLowerIDThanLastFailure(t *testing.T) {
	db := testDB(t)
	p, r := seedFlow(t, db, "IDORD")
	pass := recheckAt(p, r, "RC-PASS", true, 30*time.Minute)
	if e := createRecheck(db, &pass, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	// 直接写库构造“编号更大但检测时间更早”的失败记录，验证 id 门禁。
	at := time.Now().Add(-6 * time.Hour)
	f := MisconnectRecheck{PlantID: 1, PointID: p.ID, RectifyID: r.ID, RecheckNo: "RC-OLDFAIL", Passed: false, CheckedAt: &at, Checker: "Alice", CheckerUserID: 2, Status: CheckRework}
	if e := db.Create(&f).Error; e != nil {
		t.Fatal(e)
	}
	if e := closeRecheck(db, pass.ID, onlyPlant1, "Bob", 9, time.Now()); e == nil {
		t.Fatal("编号小于最近失败复检的记录被销号")
	}
	// 已有待销号的合格复检时不得重复登记复检。
	dup := recheckAt(p, r, "RC-DUP", true, time.Minute)
	if e := createRecheck(db, &dup, onlyPlant1); e == nil {
		t.Fatal("重复登记合格复检被接受")
	}
}

func TestProtectionBriefLimitAndDoubleSignResume(t *testing.T) {
	db := testDB(t)
	pr := ThirdPartyProtect{PlantID: 1, ProjectCode: "PR-1", ProjectName: "地铁基坑", PipeZone: "DN1200", LimitMm: 30, Creator: "Carol", CreatorUserID: 3, Status: ProtControl, Briefed: true, SettlementMm: 99}
	if e := createProtection(db, &pr, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	load := func() ThirdPartyProtect {
		var x ThirdPartyProtect
		_ = db.First(&x, pr.ID).Error
		return x
	}
	if x := load(); x.Status != ProtBrief || x.Briefed || x.SettlementMm != 0 {
		t.Fatalf("初始状态被伪造: %+v", x)
	}
	// 未交底监测：自动停工。
	t1 := time.Now().Add(-3 * time.Minute)
	if e := monitorProtection(db, pr.ID, onlyPlant1, 1, "MonA", 7, t1); e != nil {
		t.Fatal(e)
	}
	if x := load(); x.Status != ProtStopped || x.UpdatedCheckAt == nil || x.LastStopAt == nil {
		t.Fatalf("未交底未停工: %+v", x)
	}
	if e := resumeProtection(db, pr.ID, onlyPlant1, "Bob", 9); e == nil {
		t.Fatal("未交底复工被接受")
	}
	if e := briefProtection(db, pr.ID, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	if e := briefProtection(db, pr.ID, onlyPlant1); e == nil {
		t.Fatal("重复交底被接受")
	}
	if x := load(); !x.Briefed || x.Status != ProtStopped {
		t.Fatalf("交底后状态 %s", x.Status)
	}
	// 停工后未提交晚于停工时间的新合规沉降监测，禁止复工。
	if e := resumeProtection(db, pr.ID, onlyPlant1, "Bob", 9); e == nil {
		t.Fatal("停工后未重新监测即复工被接受")
	}
	// 提交晚于停工时间的合规沉降监测（监测人 MonA / 7）。
	t2 := time.Now().Add(-2 * time.Minute)
	if e := monitorProtection(db, pr.ID, onlyPlant1, 1, "MonA", 7, t2); e != nil {
		t.Fatal(e)
	}
	if e := resumeProtection(db, pr.ID, onlyPlant1, "carol", 8); e == nil {
		t.Fatal("登记人同名复工被接受")
	}
	if e := resumeProtection(db, pr.ID, onlyPlant1, "Zed", 3); e == nil {
		t.Fatal("登记人同ID复工被接受")
	}
	if e := resumeProtection(db, pr.ID, onlyPlant1, " mona ", 8); e == nil {
		t.Fatal("最新监测人同名复工被接受")
	}
	if e := resumeProtection(db, pr.ID, onlyPlant1, "Zed", 7); e == nil {
		t.Fatal("最新监测人同ID复工被接受")
	}
	if e := resumeProtection(db, pr.ID, onlyPlant1, "Bob", 0); e == nil {
		t.Fatal("无ID复工被接受")
	}
	if e := resumeProtection(db, pr.ID, onlyPlant1, "Bob", 9); e != nil {
		t.Fatal(e)
	}
	if x := load(); x.Status != ProtResumed || x.ResumeApproverUserID != 9 || x.ResumeApprover != "Bob" {
		t.Fatalf("复工结果异常 %+v", x)
	}
	// 超限再次停工并清除签批；超限期间禁止复工。
	t3 := time.Now().Add(-90 * time.Second)
	if e := monitorProtection(db, pr.ID, onlyPlant1, 31, "MonB", 11, t3); e != nil {
		t.Fatal(e)
	}
	if x := load(); x.Status != ProtStopped || x.ResumeApprover != "" || x.ResumeApproverUserID != 0 {
		t.Fatalf("超限未停工或签批未清除 %+v", x)
	}
	if e := resumeProtection(db, pr.ID, onlyPlant1, "Dave", 10); e == nil {
		t.Fatal("超限复工被接受")
	}
	t4 := time.Now().Add(-30 * time.Second)
	if e := monitorProtection(db, pr.ID, onlyPlant1, 12, "MonB", 11, t4); e != nil {
		t.Fatal(e)
	}
	if x := load(); x.Status != ProtStopped {
		t.Fatalf("回落后应仍需双签复工，实际 %s", x.Status)
	}
	if e := resumeProtection(db, pr.ID, onlyPlant1, "MonB", 11); e == nil {
		t.Fatal("自报回落沉降自批复工被接受")
	}
	if e := resumeProtection(db, pr.ID, onlyPlant1, "Dave", 10); e != nil {
		t.Fatal(e)
	}
	for _, v := range []float64{-1, math.NaN(), math.Inf(1)} {
		if e := monitorProtection(db, pr.ID, onlyPlant1, v, "MonB", 11, time.Now()); e == nil {
			t.Fatalf("非法监测值 %v 被接受", v)
		}
	}
	if e := resumeProtection(db, pr.ID, []uint{2}, "Dave", 10); e == nil {
		t.Fatal("跨厂站复工被接受")
	}
	bad := ThirdPartyProtect{PlantID: 1, ProjectCode: "PR-BAD", ProjectName: "n", PipeZone: "z", LimitMm: 0, Creator: "c", CreatorUserID: 1}
	if e := createProtection(db, &bad, onlyPlant1); e == nil {
		t.Fatal("零限值被接受")
	}
	// 受控施工：已交底且不超限，监测不触发停工。
	ok := ThirdPartyProtect{PlantID: 1, ProjectCode: "PR-2", ProjectName: "n", PipeZone: "z", LimitMm: 30, Creator: "Carol", CreatorUserID: 3}
	if e := createProtection(db, &ok, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	_ = briefProtection(db, ok.ID, onlyPlant1)
	_ = monitorProtection(db, ok.ID, onlyPlant1, 29.9, "MonC", 12, time.Now())
	var x ThirdPartyProtect
	_ = db.First(&x, ok.ID).Error
	if x.Status != ProtControl {
		t.Fatalf("不超限应保持受控施工，实际 %s", x.Status)
	}
}

func TestConcurrentCloseAndResume(t *testing.T) {
	db := testDB(t)
	p, r := seedFlow(t, db, "CONC")
	rc := recheckAt(p, r, "RC-CONC", true, 10*time.Minute)
	if e := createRecheck(db, &rc, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	pr := ThirdPartyProtect{PlantID: 1, ProjectCode: "PR-CONC", ProjectName: "n", PipeZone: "z", LimitMm: 30, Creator: "Carol", CreatorUserID: 3}
	if e := createProtection(db, &pr, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	if e := monitorProtection(db, pr.ID, onlyPlant1, 1, "MonA", 7, time.Now().Add(-2*time.Minute)); e != nil {
		t.Fatal(e)
	}
	_ = briefProtection(db, pr.ID, onlyPlant1)
	if e := monitorProtection(db, pr.ID, onlyPlant1, 1, "MonA", 7, time.Now().Add(-time.Minute)); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	closed, resumed := 0, 0
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if closeRecheck(db, rc.ID, onlyPlant1, "Bob", 9, time.Now()) == nil {
				mu.Lock()
				closed++
				mu.Unlock()
			}
		}()
		go func() {
			defer wg.Done()
			if resumeProtection(db, pr.ID, onlyPlant1, "Bob", 9) == nil {
				mu.Lock()
				resumed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if closed != 1 || resumed != 1 {
		t.Fatalf("并发成功次数 销号=%d 复工=%d", closed, resumed)
	}
	// 并发超限监测与复工：无论先后，最终必须停工。
	pr2 := ThirdPartyProtect{PlantID: 1, ProjectCode: "PR-RACE", ProjectName: "n", PipeZone: "z", LimitMm: 30, Creator: "Carol", CreatorUserID: 3}
	if e := createProtection(db, &pr2, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	_ = monitorProtection(db, pr2.ID, onlyPlant1, 1, "MonA", 7, time.Now().Add(-2*time.Minute))
	_ = briefProtection(db, pr2.ID, onlyPlant1)
	_ = monitorProtection(db, pr2.ID, onlyPlant1, 1, "MonA", 7, time.Now().Add(-time.Minute))
	wg.Add(2)
	go func() { defer wg.Done(); _ = resumeProtection(db, pr2.ID, onlyPlant1, "Bob", 9) }()
	go func() { defer wg.Done(); _ = monitorProtection(db, pr2.ID, onlyPlant1, 50, "MonB", 8, time.Now()) }()
	wg.Wait()
	var x ThirdPartyProtect
	_ = db.First(&x, pr2.ID).Error
	if x.Status != ProtStopped {
		t.Fatalf("超限监测后状态 %s", x.Status)
	}
}

func TestHandlerIgnoresForgedFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if e := db.AutoMigrate(&model.User{}); e != nil {
		t.Fatal(e)
	}
	if e := db.Create(&model.User{Base: model.Base{ID: 5}, Username: "u5", Name: "张三"}).Error; e != nil {
		t.Fatal(e)
	}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 5, Role: "operator", PlantIDs: []uint{1}})
	})
	Register(r.Group("/m"), db)
	body := []byte(`{"id":99,"plantId":1,"pointCode":"P-FORGE","location":"路口检查井","mixType":"污入雨","severity":"重大","sourceUnit":"某厂","status":"已销号","foundAt":"2000-01-01T00:00:00Z","reporter":"伪造","reporterUserId":1}`)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/m/points", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
	}
	var p MisconnectPoint
	if e := db.Where("point_code = ?", "P-FORGE").First(&p).Error; e != nil {
		t.Fatal(e)
	}
	if p.ID == 99 || p.Status != PointPending || p.Reporter != "张三" || p.ReporterUserID != 5 || p.FoundAt == nil || time.Since(*p.FoundAt) > time.Minute {
		t.Fatalf("伪造字段未被忽略: %+v", p)
	}
	// 跨厂站写入被拒。
	cross := bytes.NewReader([]byte(`{"plantId":2,"pointCode":"P-X","location":"l","mixType":"污入雨","severity":"一般","sourceUnit":"u"}`))
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/m/points", cross)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("跨厂站应 403，实际 %d", w.Code)
	}
	// 自己开单自己销号被拒；列表可读。
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/m/points", nil))
	var out struct {
		Data struct {
			List []MisconnectPoint `json:"list"`
		} `json:"data"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Data.List) != 1 {
		t.Fatalf("列表异常 %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/m/protections/"+strconv.Itoa(1)+"/resume", nil))
	if w.Code != 404 {
		t.Fatalf("不存在项目应 404，实际 %d", w.Code)
	}
}

func TestDemoIdempotent(t *testing.T) {
	db := testDB(t)
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	for i := uint(1); i <= 2; i++ {
		if e := db.Create(&model.Plant{Base: model.Base{ID: i}, OrgID: i, Name: "水厂" + strconv.Itoa(int(i))}).Error; e != nil {
			t.Fatal(e)
		}
	}
	for i := 0; i < 3; i++ {
		if e := PolishDemoData(db); e != nil {
			t.Fatal(e)
		}
	}
	for _, x := range []struct {
		m any
		n int64
	}{{&MisconnectPoint{}, 4}, {&MisconnectRectify{}, 2}, {&MisconnectRecheck{}, 2}, {&ThirdPartyProtect{}, 4}} {
		var n int64
		_ = db.Model(x.m).Count(&n).Error
		if n != x.n {
			t.Fatalf("%T count=%d want=%d", x.m, n, x.n)
		}
	}
	// 演示数据中的待销号复检可由异人完成销号。
	var c MisconnectRecheck
	if e := db.Order("id").First(&c).Error; e != nil {
		t.Fatal(e)
	}
	if e := closeRecheck(db, c.ID, []uint{c.PlantID}, "销号复核员", 7705, time.Now()); e != nil {
		t.Fatal(e)
	}
}

func TestT77AuditRegressions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if e := db.AutoMigrate(&model.User{}); e != nil {
		t.Fatal(e)
	}
	for _, u := range []model.User{
		{Base: model.Base{ID: 501}, Username: "u501", Name: "登记甲"},
		{Base: model.Base{ID: 502}, Username: "u502", Name: "监测乙"},
		{Base: model.Base{ID: 503}, Username: "u503", Name: "审批丙"},
	} {
		if e := db.Create(&u).Error; e != nil {
			t.Fatal(e)
		}
	}
	mkRouter := func(uid uint) *gin.Engine {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Set("sw.scope", &mw.Scope{UserID: uid, Role: "operator", PlantIDs: []uint{1}})
		})
		Register(r.Group("/m"), db)
		return r
	}
	r1, r2, r3 := mkRouter(501), mkRouter(502), mkRouter(503)
	call := func(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/m"+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}

	// 1. 唯一键冲突返回 409
	if w := call(r1, http.MethodPost, "/points", `{"plantId":1,"pointCode":"MC-409","location":"路口","mixType":"污入雨","severity":"一般","sourceUnit":"单位"}`); w.Code != 200 {
		t.Fatalf("创建点位失败: %d %s", w.Code, w.Body.String())
	}
	if w := call(r1, http.MethodPost, "/points", `{"plantId":1,"pointCode":"MC-409","location":"路口","mixType":"污入雨","severity":"一般","sourceUnit":"单位"}`); w.Code != http.StatusConflict {
		t.Fatalf("重复点位编号期望 409，实际 %d %s", w.Code, w.Body.String())
	}

	// 2. PUT 回读严禁解析 ?plantId=abc，且拦截自报沉降自批复工
	if w := call(r1, http.MethodPost, "/protections", `{"plantId":1,"projectCode":"PR-QRY","projectName":"基坑","pipeZone":"DN800","limitMm":30}`); w.Code != 200 {
		t.Fatalf("创建施工项目失败: %d %s", w.Code, w.Body.String())
	}
	var pr ThirdPartyProtect
	db.Where("project_code = ?", "PR-QRY").First(&pr)
	if w := call(r2, http.MethodPut, "/protections/"+strconv.Itoa(int(pr.ID))+"/monitor?plantId=abc", `{"settlementMm":5}`); w.Code != 200 {
		t.Fatalf("monitorProtection 带 ?plantId=abc 期望 200，实际 %d %s", w.Code, w.Body.String())
	}
	if w := call(r1, http.MethodPut, "/protections/"+strconv.Itoa(int(pr.ID))+"/brief?plantId=abc", `{}`); w.Code != 200 {
		t.Fatalf("briefProtection 带 ?plantId=abc 期望 200，实际 %d %s", w.Code, w.Body.String())
	}
	time.Sleep(5 * time.Millisecond)
	if w := call(r2, http.MethodPut, "/protections/"+strconv.Itoa(int(pr.ID))+"/monitor?plantId=abc", `{"settlementMm":10}`); w.Code != 200 {
		t.Fatalf("合规复测带 ?plantId=abc 期望 200，实际 %d %s", w.Code, w.Body.String())
	}
	if w := call(r2, http.MethodPut, "/protections/"+strconv.Itoa(int(pr.ID))+"/resume?plantId=abc", `{}`); w.Code != 400 {
		t.Fatalf("自报沉降自批复工期望 400，实际 %d %s", w.Code, w.Body.String())
	}
	if w := call(r3, http.MethodPut, "/protections/"+strconv.Itoa(int(pr.ID))+"/resume?plantId=abc", `{}`); w.Code != 200 {
		t.Fatalf("异人复工带 ?plantId=abc 期望 200，实际 %d %s", w.Code, w.Body.String())
	}

	// 3. finishRectify 与 closeRecheck 带 ?plantId=abc 回读成功，且与 createRecheck 同锁序并发无死锁
	p, r := seedFlow(t, db, "LOCKORD")
	rc := recheckAt(p, r, "RC-LOCKORD-1", true, time.Minute)
	if e := createRecheck(db, &rc, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		dup := recheckAt(p, r, "RC-LOCKORD-2", false, 30*time.Second)
		_ = createRecheck(db, &dup, onlyPlant1)
	}()
	go func() {
		defer wg.Done()
		_ = closeRecheck(db, rc.ID, onlyPlant1, "审批丙", 503, time.Now())
	}()
	wg.Wait()

	p2 := MisconnectPoint{PlantID: 1, PointCode: "P-QRY2", Location: "位置", MixType: "污入雨", Severity: "一般", SourceUnit: "单位", FoundAt: ptrTime(time.Now().Add(-2 * time.Hour)), Reporter: "登记甲", ReporterUserID: 501}
	if e := createPoint(db, &p2, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	rf2 := MisconnectRectify{PlantID: 1, PointID: p2.ID, OrderNo: "R-QRY2", PlanDesc: "方案", Contractor: "施工队", Creator: "登记甲", CreatorUserID: 501}
	if e := createRectify(db, &rf2, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	if w := call(r1, http.MethodPut, "/rectifies/"+strconv.Itoa(int(rf2.ID))+"/finish?plantId=abc", `{}`); w.Code != 200 {
		t.Fatalf("finishRectify 带 ?plantId=abc 期望 200，实际 %d %s", w.Code, w.Body.String())
	}
	rc2 := recheckAt(p2, rf2, "RC-QRY2", true, time.Minute)
	if e := createRecheck(db, &rc2, onlyPlant1); e != nil {
		t.Fatal(e)
	}
	if w := call(r3, http.MethodPut, "/rechecks/"+strconv.Itoa(int(rc2.ID))+"/close?plantId=abc", `{}`); w.Code != 200 {
		t.Fatalf("closeRecheck 带 ?plantId=abc 期望 200，实际 %d %s", w.Code, w.Body.String())
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
