package hydrodrought

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var testDBSeq atomic.Uint64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	seq := testDBSeq.Add(1)
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), seq)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func newTestRouter(db *gorm.DB, scope *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/biz/t83-hydro-drought", func(c *gin.Context) {
		if scope != nil {
			c.Set("sw.scope", scope)
		}
		c.Next()
	})
	Register(g, db)
	return r
}

func seedSource(t *testing.T, db *gorm.DB, plantID uint, code string, deadM, curM, availWan float64) DroughtSource {
	t.Helper()
	s := DroughtSource{
		PlantID:        plantID,
		SourceCode:     code,
		SourceName:     "抗旱水库-" + code,
		DeadLevelM:     deadM,
		CurrentLevelM:  curM,
		AvailableWanM3: availWan,
	}
	if err := CreateSource(db, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestScopeIsolationAndEmptyScope403(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "青龙水库管理站"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 102, Name: "清溪水库管理站"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 10}, Username: "op1", Name: "调度员甲"}).Error; err != nil {
		t.Fatal(err)
	}

	s1 := seedSource(t, db, 1, "P1-SRC-01", 100, 102, 50)
	s2 := seedSource(t, db, 2, "P2-SRC-01", 100, 102, 50)

	// 1. 非 admin 空范围（nil 与 []uint{}）：GET 返回 200 空集，带 plantId 查询及所有写操作返回 403
	for idx, emptyScope := range []*mw.Scope{
		{UserID: 10, Role: "operator", PlantIDs: nil},
		{UserID: 10, Role: "operator", PlantIDs: []uint{}},
	} {
		r := newTestRouter(db, emptyScope)

		for _, path := range []string{"/sources", "/allocs", "/tankers", "/lifts"} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t83-hydro-drought"+path, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("case %d GET %s expected 200, got %d: %s", idx, path, w.Code, w.Body.String())
			}
			var listResp struct {
				Data struct {
					List []map[string]any `json:"list"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
				t.Fatal(err)
			}
			if len(listResp.Data.List) != 0 {
				t.Fatalf("case %d GET %s expected empty list, got %d", idx, path, len(listResp.Data.List))
			}

			w = httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t83-hydro-drought"+path+"?plantId=1", nil))
			if w.Code != http.StatusForbidden {
				t.Fatalf("case %d GET %s?plantId=1 expected 403, got %d", idx, path, w.Code)
			}
		}

		writeCases := []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodPost, "/sources", `{"plantId":1,"sourceCode":"NP-S1","sourceName":"无权水源","deadLevelM":100,"currentLevelM":105,"availableWanM3":20}`},
			{http.MethodPost, "/allocs", fmt.Sprintf(`{"plantId":1,"sourceId":%d,"allocNo":"NP-A1","useCategory":"城乡生活保供","requestWanM3":1}`, s1.ID)},
			{http.MethodPost, "/tankers", fmt.Sprintf(`{"plantId":1,"sourceId":%d,"orderNo":"NP-T1","targetTown":"白沙镇","truckCount":2,"volumeM3":40}`, s1.ID)},
			{http.MethodPut, "/tankers/1/approve", `{}`},
			{http.MethodPost, "/lifts", fmt.Sprintf(`{"plantId":1,"sourceId":%d,"liftNo":"NP-L1","observedLevelM":105,"replenishNote":"补水"}`, s1.ID)},
			{http.MethodPut, "/lifts/1/approve", `{}`},
		}
		for _, wc := range writeCases {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(wc.method, "/api/biz/t83-hydro-drought"+wc.path, bytes.NewBufferString(wc.body))
			req.Header.Set("Content-Type", "application/json")
			r.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatalf("case %d %s %s expected 403, got %d: %s", idx, wc.method, wc.path, w.Code, w.Body.String())
			}
		}
	}

	// 2. admin 空 PlantIDs=nil 可查全部厂站
	rAdmin := newTestRouter(db, &mw.Scope{UserID: 1, Role: "admin", PlantIDs: nil})
	w := httptest.NewRecorder()
	rAdmin.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t83-hydro-drought/sources", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("admin GET /sources expected 200, got %d", w.Code)
	}
	var adminResp struct {
		Data struct {
			List []DroughtSource `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &adminResp); err != nil {
		t.Fatal(err)
	}
	if len(adminResp.Data.List) != 2 {
		t.Fatalf("admin expected 2 sources, got %d", len(adminResp.Data.List))
	}

	// 3. 厂站 1 操作员仅可见厂站 1，且禁止跨厂站查询与跨厂引用 SourceID
	r1 := newTestRouter(db, &mw.Scope{UserID: 10, Role: "operator", PlantIDs: []uint{1}})
	w = httptest.NewRecorder()
	r1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t83-hydro-drought/sources", nil))
	var p1Resp struct {
		Data struct {
			List []DroughtSource `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &p1Resp); err != nil {
		t.Fatal(err)
	}
	if len(p1Resp.Data.List) != 1 || p1Resp.Data.List[0].PlantID != 1 {
		t.Fatalf("plant 1 operator expected only plant 1 source, got %+v", p1Resp.Data.List)
	}

	w = httptest.NewRecorder()
	r1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t83-hydro-drought/sources?plantId=2", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-plant query expected 403, got %d", w.Code)
	}

	if err := CreateAlloc(db, &WaterQuotaAlloc{
		PlantID: 1, SourceID: s2.ID, AllocNo: "XP-ALC-1", UseCategory: UseCategoryDomestic,
		RequestWanM3: 1, Operator: "调度员甲", OperatorUserID: 10,
	}, time.Now()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-plant sourceId alloc expected ErrRecordNotFound, got %v", err)
	}
	if err := CreateTanker(db, &DroughtTankerOrder{
		PlantID: 1, SourceID: s2.ID, OrderNo: "XP-TNK-1", TargetTown: "白沙镇",
		TruckCount: 2, VolumeM3: 30, Proposer: "调度员甲", ProposerUserID: 10,
	}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-plant sourceId tanker expected ErrRecordNotFound, got %v", err)
	}
	if err := CreateLift(db, &DroughtLiftReq{
		PlantID: 1, SourceID: s2.ID, LiftNo: "XP-LFT-1", ObservedLevelM: 106,
		ReplenishNote: "跨厂解警测试", Applicant: "调度员甲", ApplicantUserID: 10,
	}, time.Now()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-plant sourceId lift expected ErrRecordNotFound, got %v", err)
	}
}

func TestSourceAutoGradingAndRedDroughtDomesticOnlyGate(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()

	// 参数非法校验
	if err := CreateSource(db, &DroughtSource{PlantID: 1, SourceCode: "BAD-1", SourceName: "死水位非正", DeadLevelM: 0, CurrentLevelM: 10, AvailableWanM3: 10}); err == nil {
		t.Fatal("DeadLevelM <= 0 must be rejected")
	}
	if err := CreateSource(db, &DroughtSource{PlantID: 1, SourceCode: "BAD-2", SourceName: "负水位", DeadLevelM: 10, CurrentLevelM: -1, AvailableWanM3: 10}); err == nil {
		t.Fatal("CurrentLevelM < 0 must be rejected")
	}
	if err := CreateSource(db, &DroughtSource{PlantID: 1, SourceCode: "BAD-3", SourceName: "负库容", DeadLevelM: 10, CurrentLevelM: 15, AvailableWanM3: -0.1}); err == nil {
		t.Fatal("AvailableWanM3 < 0 must be rejected")
	}
	if err := CreateSource(db, &DroughtSource{PlantID: 1, SourceCode: "BAD-4", SourceName: "NaN", DeadLevelM: math.NaN(), CurrentLevelM: 15, AvailableWanM3: 10}); err == nil {
		t.Fatal("NaN DeadLevelM must be rejected")
	}

	// 自动定级边界校验
	sRed := seedSource(t, db, 1, "GR-RED", 100.0, 101.0, 20.0)
	if sRed.DroughtGrade != GradeRedLockIndustry {
		t.Fatalf("CurrentLevelM == DeadLevelM+1.0 expected %s, got %s", GradeRedLockIndustry, sRed.DroughtGrade)
	}
	sYellow := seedSource(t, db, 1, "GR-YEL", 100.0, 103.0, 20.0)
	if sYellow.DroughtGrade != GradeYellowDrought {
		t.Fatalf("CurrentLevelM == DeadLevelM+3.0 expected %s, got %s", GradeYellowDrought, sYellow.DroughtGrade)
	}
	sNorm := seedSource(t, db, 1, "GR-NRM", 100.0, 103.01, 20.0)
	if sNorm.DroughtGrade != GradeNormal {
		t.Fatalf("CurrentLevelM > DeadLevelM+3.0 expected %s, got %s", GradeNormal, sNorm.DroughtGrade)
	}

	// 红色特旱锁工业：严禁核销工业生产与农业灌溉，仅放行城乡生活保供
	if err := CreateAlloc(db, &WaterQuotaAlloc{
		PlantID: 1, SourceID: sRed.ID, AllocNo: "RED-IND-1", UseCategory: UseCategoryIndustry,
		RequestWanM3: 2.0, Operator: "调度员", OperatorUserID: 21,
	}, now); err == nil {
		t.Fatal("red drought source must block industry allocation")
	}
	if err := CreateAlloc(db, &WaterQuotaAlloc{
		PlantID: 1, SourceID: sRed.ID, AllocNo: "RED-AGR-1", UseCategory: UseCategoryAgriculture,
		RequestWanM3: 2.0, Operator: "调度员", OperatorUserID: 21,
	}, now); err == nil {
		t.Fatal("red drought source must block agriculture allocation")
	}

	// 确认被拦截后可用库容未变动
	var gotRed DroughtSource
	if err := db.First(&gotRed, sRed.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotRed.AvailableWanM3 != 20.0 {
		t.Fatalf("blocked allocs must not deduct available volume, got %v", gotRed.AvailableWanM3)
	}

	// 放行城乡生活保供并扣减可用库容
	domAlloc := WaterQuotaAlloc{
		PlantID: 1, SourceID: sRed.ID, AllocNo: "RED-DOM-1", UseCategory: UseCategoryDomestic,
		RequestWanM3: 3.25, Operator: "调度员", OperatorUserID: 21,
	}
	if err := CreateAlloc(db, &domAlloc, now); err != nil {
		t.Fatalf("domestic allocation on red drought source should pass, got %v", err)
	}
	if domAlloc.Status != StatusAllocDone {
		t.Fatalf("expected status %s, got %s", StatusAllocDone, domAlloc.Status)
	}
	if err := db.First(&gotRed, sRed.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotRed.AvailableWanM3 != 16.75 {
		t.Fatalf("expected remaining 16.75, got %v", gotRed.AvailableWanM3)
	}

	// 即使数据库中 DroughtGrade 被历史标为黄色，但 CurrentLevelM <= DeadLevelM 仍须硬锁工业与农业
	sDead := seedSource(t, db, 1, "GR-DEAD", 100.0, 99.5, 10.0)
	if err := db.Model(&DroughtSource{}).Where("id = ?", sDead.ID).Update("drought_grade", GradeYellowDrought).Error; err != nil {
		t.Fatal(err)
	}
	if err := CreateAlloc(db, &WaterQuotaAlloc{
		PlantID: 1, SourceID: sDead.ID, AllocNo: "DEAD-IND-1", UseCategory: UseCategoryIndustry,
		RequestWanM3: 1.0, Operator: "调度员", OperatorUserID: 21,
	}, now); err == nil {
		t.Fatal("source at or below dead level must block industry allocation")
	}
	if err := CreateAlloc(db, &WaterQuotaAlloc{
		PlantID: 1, SourceID: sDead.ID, AllocNo: "DEAD-AGR-1", UseCategory: UseCategoryAgriculture,
		RequestWanM3: 1.0, Operator: "调度员", OperatorUserID: 21,
	}, now); err == nil {
		t.Fatal("source at or below dead level must block agriculture allocation")
	}
	if err := CreateAlloc(db, &WaterQuotaAlloc{
		PlantID: 1, SourceID: sDead.ID, AllocNo: "DEAD-DOM-1", UseCategory: UseCategoryDomestic,
		RequestWanM3: 1.0, Operator: "调度员", OperatorUserID: 21,
	}, now); err != nil {
		t.Fatalf("domestic allocation below dead level should still be allowed while volume available, got %v", err)
	}

	// 黄色抗旱允许农业/工业正常扣减
	if err := CreateAlloc(db, &WaterQuotaAlloc{
		PlantID: 1, SourceID: sYellow.ID, AllocNo: "YEL-AGR-1", UseCategory: UseCategoryAgriculture,
		RequestWanM3: 4.5, Operator: "调度员", OperatorUserID: 21,
	}, now); err != nil {
		t.Fatalf("yellow drought agriculture allocation expected ok, got %v", err)
	}
}

func TestConcurrent10AllocsNoOverdraftNoNegativeVolume(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	// 初始可用库容 10.0 万m³，10 并发每次请求 1.5 万m³ -> 恰好 6 次成功（9.0），剩余 1.0，绝不超扣不负库容
	s := seedSource(t, db, 1, "CONC-SRC-1", 100, 105, 10.0)

	var wg sync.WaitGroup
	var mu sync.Mutex
	okCnt, failCnt := 0, 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			err := CreateAlloc(db, &WaterQuotaAlloc{
				PlantID:        1,
				SourceID:       s.ID,
				AllocNo:        fmt.Sprintf("CONC-ALC-%02d", idx),
				UseCategory:    UseCategoryDomestic,
				RequestWanM3:   1.5,
				Operator:       fmt.Sprintf("并发调度员%d", idx),
				OperatorUserID: uint(300 + idx),
			}, now)
			mu.Lock()
			if err == nil {
				okCnt++
			} else {
				failCnt++
			}
			mu.Unlock()
		}(i)
	}
	wg.Wait()

	if okCnt != 6 || failCnt != 4 {
		t.Fatalf("expected 6 successes and 4 failures, got ok=%d fail=%d", okCnt, failCnt)
	}

	var got DroughtSource
	if err := db.First(&got, s.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.AvailableWanM3 < 0 || math.Abs(got.AvailableWanM3-1.0) > 1e-6 {
		t.Fatalf("expected remaining volume 1.0 (>=0), got %v", got.AvailableWanM3)
	}

	var allocCnt int64
	if err := db.Model(&WaterQuotaAlloc{}).Where("source_id = ?", s.ID).Count(&allocCnt).Error; err != nil {
		t.Fatal(err)
	}
	if allocCnt != 6 {
		t.Fatalf("expected 6 persisted alloc rows, got %d", allocCnt)
	}
}

func TestLiftGatesLowLevelAndPendingTankerBlockAndDualSign(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()

	// 1. 常态水源禁止提交旱情解除申请
	sNorm := seedSource(t, db, 1, "LIFT-NORM", 100.0, 106.0, 80.0)
	if err := CreateLift(db, &DroughtLiftReq{
		PlantID: 1, SourceID: sNorm.ID, LiftNo: "LFT-NORM-1", ObservedLevelM: 107.0,
		ReplenishNote: "常态误提", Applicant: "观测员", ApplicantUserID: 401,
	}, now); err == nil {
		t.Fatal("normal grade source must reject lift request")
	}

	// 2. 红色特旱水源（死水位 100.0m，安全解警线 > 103.0m）
	sRed := seedSource(t, db, 1, "LIFT-RED", 100.0, 100.5, 15.0)

	// 创建一条待双签派遣的应急拉水单
	tanker := DroughtTankerOrder{
		PlantID: 1, SourceID: sRed.ID, OrderNo: "TNK-GATE-1", TargetTown: "青云乡",
		TruckCount: 5, VolumeM3: 100, Proposer: "TankerLead", ProposerUserID: 501,
	}
	if err := CreateTanker(db, &tanker); err != nil {
		t.Fatal(err)
	}

	// 应急拉水单异人双签阻断：ApproverUserID == 0 / 同 UserID / 同名大小写与空白
	if _, err := ApproveTanker(db, tanker.ID, []uint{1}, "值班长", 0, now); err == nil {
		t.Fatal("ApproveTanker must reject zero approverID")
	}
	if _, err := ApproveTanker(db, tanker.ID, []uint{1}, "其他人", 501, now); err == nil {
		t.Fatal("ApproveTanker must reject same userID")
	}
	if _, err := ApproveTanker(db, tanker.ID, []uint{1}, "  tankerlead ", 599, now); err == nil {
		t.Fatal("ApproveTanker must reject case-insensitive trimmed same name")
	}

	// 提交低水位解警申请（103.0m == DeadLevelM + 3.0m，未严格超过安全线）
	liftLow := DroughtLiftReq{
		PlantID: 1, SourceID: sRed.ID, LiftNo: "LFT-LOW-1", ObservedLevelM: 103.0,
		ReplenishNote: "水位刚到 103.0m", Applicant: "LiftUser", ApplicantUserID: 601,
	}
	if err := CreateLift(db, &liftLow, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveLift(db, liftLow.ID, []uint{1}, "指挥长", 602, now); err == nil {
		t.Fatal("observedLevelM <= deadLevelM + 3.0 must block lift approval")
	}

	// 提交达标水位解警申请（104.2m > 103.0m），但因存在待双签派遣送水单，必须阻断解警！
	liftOK := DroughtLiftReq{
		PlantID: 1, SourceID: sRed.ID, LiftNo: "LFT-OK-1", ObservedLevelM: 104.2,
		ReplenishNote: "跨流域补水后水位升至 104.2m", Applicant: "LiftUser", ApplicantUserID: 601,
	}
	if err := CreateLift(db, &liftOK, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveLift(db, liftOK.ID, []uint{1}, "指挥长", 602, now); err == nil {
		t.Fatal("pending tanker order must block lift approval")
	}

	// 异人双签完成应急拉水单派遣（并发 6 协程仅 1 次成功）
	var wg sync.WaitGroup
	var mu sync.Mutex
	tankerOK := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := ApproveTanker(db, tanker.ID, []uint{1}, fmt.Sprintf("副总工%d", idx), uint(510+idx), now); err == nil {
				mu.Lock()
				tankerOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if tankerOK != 1 {
		t.Fatalf("expected exactly 1 concurrent tanker approval, got %d", tankerOK)
	}

	// 此时送水单已闭环，先验证解警异人双签阻断：ApproverUserID == 0 / 同 ID / 同名大小写与空白
	if _, err := ApproveLift(db, liftOK.ID, []uint{1}, "指挥长", 0, now); err == nil {
		t.Fatal("ApproveLift must reject zero approverID")
	}
	if _, err := ApproveLift(db, liftOK.ID, []uint{1}, "其他人", 601, now); err == nil {
		t.Fatal("ApproveLift must reject same userID")
	}
	if _, err := ApproveLift(db, liftOK.ID, []uint{1}, "  liftuser ", 699, now); err == nil {
		t.Fatal("ApproveLift must reject case-insensitive trimmed same name")
	}

	// 再次确认低水位申请即使送水单已闭环依然被安全水位线拦截
	if _, err := ApproveLift(db, liftLow.ID, []uint{1}, "指挥长", 602, now); err == nil {
		t.Fatal("low level lift must remain blocked even after tanker done")
	}

	// 并发 6 协程异人双签解警：仅 1 次成功，且水源原子恢复为常态 + 更新当前水位
	liftDoneCnt := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := ApproveLift(db, liftOK.ID, []uint{1}, fmt.Sprintf("指挥长%d", idx), uint(620+idx), now); err == nil {
				mu.Lock()
				liftDoneCnt++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if liftDoneCnt != 1 {
		t.Fatalf("expected exactly 1 concurrent lift approval, got %d", liftDoneCnt)
	}

	var gotSource DroughtSource
	if err := db.First(&gotSource, sRed.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotSource.DroughtGrade != GradeNormal || gotSource.CurrentLevelM != 104.2 {
		t.Fatalf("expected source updated to Normal & 104.2m, got %+v", gotSource)
	}
}

func TestFutureTimeAndDTOForgeryBlocked(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	s := seedSource(t, db, 1, "DTO-SRC-0", 100, 102, 50)

	// 1. Engine 层拒绝 > now + 1m 的未来时间
	future := now.Add(2 * time.Minute)
	if err := CreateAlloc(db, &WaterQuotaAlloc{
		PlantID: 1, SourceID: s.ID, AllocNo: "FUT-ALC-1", UseCategory: UseCategoryDomestic,
		RequestWanM3: 1.0, AllocatedAt: &future, Operator: "调度员", OperatorUserID: 701,
	}, now); err == nil {
		t.Fatal("future AllocatedAt (> now + 1m) must be rejected")
	}
	if err := CreateLift(db, &DroughtLiftReq{
		PlantID: 1, SourceID: s.ID, LiftNo: "FUT-LFT-1", ObservedLevelM: 105.0,
		ReplenishNote: "未来时间观测", ObservedAt: &future, Applicant: "观测员", ApplicantUserID: 702,
	}, now); err == nil {
		t.Fatal("future ObservedAt (> now + 1m) must be rejected")
	}

	// 2. HTTP 层专用 DTO 防伪造与时间强制覆写
	if err := db.Create(&model.User{Base: model.Base{ID: 75}, Username: "hd_op", Name: "抗旱值班长"}).Error; err != nil {
		t.Fatal(err)
	}
	r := newTestRouter(db, &mw.Scope{UserID: 75, Role: "operator", PlantIDs: []uint{1}})

	// 伪造水源 ID 与 DroughtGrade
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t83-hydro-drought/sources",
		bytes.NewBufferString(`{"id":999,"plantId":1,"sourceCode":"DTO-SRC-1","sourceName":"伪造分级水库","deadLevelM":100,"currentLevelM":100.5,"availableWanM3":30,"droughtGrade":"常态"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /sources failed: %d %s", w.Code, w.Body.String())
	}
	var srcResp struct {
		Data DroughtSource `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &srcResp); err != nil {
		t.Fatal(err)
	}
	if srcResp.Data.ID == 999 || srcResp.Data.DroughtGrade != GradeRedLockIndustry {
		t.Fatalf("source DTO forgery not blocked: %+v", srcResp.Data)
	}

	// 伪造配额放水 ID/Status/AllocatedAt/Operator
	w = httptest.NewRecorder()
	aBody := fmt.Sprintf(`{"id":888,"plantId":1,"sourceId":%d,"allocNo":"DTO-ALC-1","useCategory":"城乡生活保供","requestWanM3":2,"status":"伪造状态","allocatedAt":"2099-01-01T00:00:00Z","operator":"伪造人","operatorUserId":1}`, srcResp.Data.ID)
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t83-hydro-drought/allocs", bytes.NewBufferString(aBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /allocs failed: %d %s", w.Code, w.Body.String())
	}
	var alcResp struct {
		Data WaterQuotaAlloc `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &alcResp); err != nil {
		t.Fatal(err)
	}
	if alcResp.Data.ID == 888 || alcResp.Data.Status != StatusAllocDone || alcResp.Data.Operator != "抗旱值班长" || alcResp.Data.OperatorUserID != 75 || alcResp.Data.AllocatedAt == nil || alcResp.Data.AllocatedAt.Year() >= 2099 {
		t.Fatalf("alloc DTO forgery not blocked: %+v", alcResp.Data)
	}

	// 伪造拉水派遣单 ID/Status/Proposer/Approver/ApprovedAt
	w = httptest.NewRecorder()
	tBody := fmt.Sprintf(`{"id":777,"plantId":1,"sourceId":%d,"orderNo":"DTO-TNK-1","targetTown":"白沙镇","truckCount":3,"volumeM3":60,"status":"已完成送水","proposer":"伪造人","approver":"伪造审批人","approverUserId":99,"approvedAt":"2026-01-01T00:00:00Z"}`, srcResp.Data.ID)
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t83-hydro-drought/tankers", bytes.NewBufferString(tBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /tankers failed: %d %s", w.Code, w.Body.String())
	}
	var tnkResp struct {
		Data DroughtTankerOrder `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &tnkResp); err != nil {
		t.Fatal(err)
	}
	if tnkResp.Data.ID == 777 || tnkResp.Data.Status != StatusTankerPending || tnkResp.Data.Proposer != "抗旱值班长" || tnkResp.Data.Approver != "" || tnkResp.Data.ApproverUserID != 0 || tnkResp.Data.ApprovedAt != nil {
		t.Fatalf("tanker DTO forgery not blocked: %+v", tnkResp.Data)
	}

	// 伪造解警单 ID/Status/ObservedAt/Applicant/Approver
	w = httptest.NewRecorder()
	lBody := fmt.Sprintf(`{"id":666,"plantId":1,"sourceId":%d,"liftNo":"DTO-LFT-1","observedLevelM":105,"replenishNote":"降雨补水","observedAt":"2099-01-01T00:00:00Z","status":"已解除旱警","applicant":"伪造申请人","approver":"伪造审批人","approverUserId":88}`, srcResp.Data.ID)
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t83-hydro-drought/lifts", bytes.NewBufferString(lBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /lifts failed: %d %s", w.Code, w.Body.String())
	}
	var lftResp struct {
		Data DroughtLiftReq `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &lftResp); err != nil {
		t.Fatal(err)
	}
	if lftResp.Data.ID == 666 || lftResp.Data.Status != StatusLiftPending || lftResp.Data.Applicant != "抗旱值班长" || lftResp.Data.Approver != "" || lftResp.Data.ObservedAt == nil || lftResp.Data.ObservedAt.Year() >= 2099 {
		t.Fatalf("lift DTO forgery not blocked: %+v", lftResp.Data)
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "青龙湖流域管理站"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 102, Name: "清溪河流域管理站"}).Error; err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		model any
		want  int64
	}{
		{&DroughtSource{}, 6},
		{&WaterQuotaAlloc{}, 6},
		{&DroughtTankerOrder{}, 4},
		{&DroughtLiftReq{}, 4},
	} {
		var cnt int64
		if err := db.Model(tc.model).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != tc.want {
			t.Fatalf("%T expected %d rows, got %d", tc.model, tc.want, cnt)
		}
	}

	// 验证演示数据的父子前置态合法：待双签拉水单与待双签解警单均可被第三方审批人合法闭环
	var pendTanker DroughtTankerOrder
	if err := db.Where("plant_id = ? AND status = ?", 1, StatusTankerPending).First(&pendTanker).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveTanker(db, pendTanker.ID, []uint{1}, "防汛抗旱总值班", 8901, time.Now().UTC()); err != nil {
		t.Fatalf("demo pending tanker should be legally approvable, got %v", err)
	}

	var pendLift DroughtLiftReq
	if err := db.Where("plant_id = ? AND status = ?", 1, StatusLiftPending).First(&pendLift).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveLift(db, pendLift.ID, []uint{1}, "防汛抗旱总值班", 8901, time.Now().UTC()); err != nil {
		t.Fatalf("demo pending lift should be legally approvable, got %v", err)
	}

	// 删除首厂并新增厂站后重跑 PolishDemoData，验证单号按真实 p.ID 构造且按唯一键列查重，不撞 1062
	if err := db.Unscoped().Delete(&model.Plant{}, 1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 3}, OrgID: 103, Name: "白鹤水库管理站"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("PolishDemoData after deleting first plant must not hit 1062, got %v", err)
	}
	var srcAfter int64
	db.Model(&DroughtSource{}).Count(&srcAfter)
	if srcAfter != 9 {
		t.Fatalf("expected 9 sources (plants 1,2,3), got %d", srcAfter)
	}
}

func TestAuditRegressions_Priority403_ZeroUID_Rounding_NilDTO_RuneLen(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "一厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 11}, Username: "op11", Name: "操作员甲"}).Error; err != nil {
		t.Fatal(err)
	}

	// 1. P1-01：空 PlantIDs 传坏 JSON / 非法 ID / uid==0 全部 6 个写入口最优先返回 403
	rEmpty := newTestRouter(db, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}})
	badWriteCases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/sources", `{bad-json`},
		{http.MethodPost, "/allocs", `{bad-json`},
		{http.MethodPost, "/tankers", `{bad-json`},
		{http.MethodPut, "/tankers/not-an-id/approve", `{bad-json`},
		{http.MethodPost, "/lifts", `{bad-json`},
		{http.MethodPut, "/lifts/0/approve", `{bad-json`},
	}
	for _, tc := range badWriteCases {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, "/api/biz/t83-hydro-drought"+tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty PlantIDs %s %s expected 403 priority, got %d: %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 2. P0-07：createAlloc/createTanker/createLift 拒绝 uid==0（Handler & Engine 两层），且 sameActor 双侧 uid==0 fail-closed
	sYel := seedSource(t, db, 1, "AUD-YEL-01", 100, 102, 50)
	if err := CreateAlloc(db, &WaterQuotaAlloc{
		PlantID: 1, SourceID: sYel.ID, AllocNo: "AUD-ALC-Z", UseCategory: UseCategoryDomestic,
		RequestWanM3: 1, Operator: "匿名员", OperatorUserID: 0,
	}, now); err == nil {
		t.Fatal("Engine CreateAlloc must reject OperatorUserID == 0")
	}
	if err := CreateTanker(db, &DroughtTankerOrder{
		PlantID: 1, SourceID: sYel.ID, OrderNo: "AUD-TNK-Z", TargetTown: "青云乡",
		TruckCount: 2, VolumeM3: 20, Proposer: "匿名员", ProposerUserID: 0,
	}); err == nil {
		t.Fatal("Engine CreateTanker must reject ProposerUserID == 0")
	}
	if err := CreateLift(db, &DroughtLiftReq{
		PlantID: 1, SourceID: sYel.ID, LiftNo: "AUD-LFT-Z", ObservedLevelM: 105,
		ReplenishNote: "补水", Applicant: "匿名员", ApplicantUserID: 0,
	}, now); err == nil {
		t.Fatal("Engine CreateLift must reject ApplicantUserID == 0")
	}

	rZeroUID := newTestRouter(db, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{1}})
	for _, tc := range []struct {
		path string
		body string
	}{
		{"/allocs", fmt.Sprintf(`{"plantId":1,"sourceId":%d,"allocNo":"H-Z-1","useCategory":"城乡生活保供","requestWanM3":1}`, sYel.ID)},
		{"/tankers", fmt.Sprintf(`{"plantId":1,"sourceId":%d,"orderNo":"H-Z-2","targetTown":"白沙镇","truckCount":1,"volumeM3":10}`, sYel.ID)},
		{"/lifts", fmt.Sprintf(`{"plantId":1,"sourceId":%d,"liftNo":"H-Z-3","observedLevelM":105,"replenishNote":"补水"}`, sYel.ID)},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/biz/t83-hydro-drought"+tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rZeroUID.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("Handler uid==0 POST %s expected 400, got %d: %s", tc.path, w.Code, w.Body.String())
		}
	}

	// 历史脏数据 ProposerUserID==0 / ApplicantUserID==0 在双签时 fail-closed 拦截
	if !sameActor(11, 0, "甲", "乙") || !sameActor(0, 11, "甲", "乙") || !sameActor(0, 0, "甲", "乙") {
		t.Fatal("sameActor must fail-closed when either uid == 0")
	}
	legacyTanker := DroughtTankerOrder{
		PlantID: 1, SourceID: sYel.ID, OrderNo: "LEGACY-TNK-0", TargetTown: "老镇",
		TruckCount: 1, VolumeM3: 10, Proposer: "历史申请人", ProposerUserID: 0, Status: StatusTankerPending,
	}
	if err := db.Create(&legacyTanker).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveTanker(db, legacyTanker.ID, []uint{1}, "合规审批人", 22, now); err == nil {
		t.Fatal("ApproveTanker must fail-closed when ProposerUserID == 0")
	}

	// 3. P1-04：0.001 经 Round2 舍入归零拦截
	if err := CreateTanker(db, &DroughtTankerOrder{
		PlantID: 1, SourceID: sYel.ID, OrderNo: "AUD-TNK-TINY", TargetTown: "白沙镇",
		TruckCount: 1, VolumeM3: 0.001, Proposer: "操作员甲", ProposerUserID: 11,
	}); err == nil {
		t.Fatal("CreateTanker VolumeM3=0.001 must be rejected after Round2")
	}
	if err := CreateSource(db, &DroughtSource{
		PlantID: 1, SourceCode: "AUD-SRC-TINY", SourceName: "极小死水位",
		DeadLevelM: 0.001, CurrentLevelM: 10, AvailableWanM3: 10,
	}); err == nil {
		t.Fatal("CreateSource DeadLevelM=0.001 must be rejected after Round2")
	}
	if err := CreateLift(db, &DroughtLiftReq{
		PlantID: 1, SourceID: sYel.ID, LiftNo: "AUD-LFT-TINY", ObservedLevelM: 0.001,
		ReplenishNote: "极小水位", Applicant: "操作员甲", ApplicantUserID: 11,
	}, now); err == nil {
		t.Fatal("CreateLift ObservedLevelM=0.001 must be rejected after Round2")
	}

	// 4. P1-05：水位/库容 DTO *float64 缺省/null 返回 400，显式 0 放行
	rValid := newTestRouter(db, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}})
	for _, body := range []string{
		`{"plantId":1,"sourceCode":"NIL-1","sourceName":"缺水位","deadLevelM":100,"availableWanM3":10}`,
		`{"plantId":1,"sourceCode":"NIL-2","sourceName":"缺库容","deadLevelM":100,"currentLevelM":105}`,
		`{"plantId":1,"sourceCode":"NIL-3","sourceName":"空死水位","deadLevelM":null,"currentLevelM":105,"availableWanM3":10}`,
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/biz/t83-hydro-drought/sources", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		rValid.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("missing/null numeric field expected 400, got %d: %s", w.Code, w.Body.String())
		}
	}
	wZero := httptest.NewRecorder()
	reqZero := httptest.NewRequest(http.MethodPost, "/api/biz/t83-hydro-drought/sources",
		bytes.NewBufferString(`{"plantId":1,"sourceCode":"ZERO-OK","sourceName":"显式零水位库容","deadLevelM":100,"currentLevelM":0,"availableWanM3":0}`))
	reqZero.Header.Set("Content-Type", "application/json")
	rValid.ServeHTTP(wZero, reqZero)
	if wZero.Code != http.StatusOK {
		t.Fatalf("explicit 0 currentLevelM/availableWanM3 should succeed, got %d: %s", wZero.Code, wZero.Body.String())
	}

	// 5. P2-01：中文满字长（64 / 128 汉字）放行，超长（65 / 129 汉字）返 400
	full64 := strings.Repeat("水", 64)
	full128 := strings.Repeat("库", 128)
	over65 := strings.Repeat("水", 65)
	over129 := strings.Repeat("库", 129)
	if err := CreateSource(db, &DroughtSource{
		PlantID: 1, SourceCode: full64, SourceName: full128,
		DeadLevelM: 100, CurrentLevelM: 105, AvailableWanM3: 10,
	}); err != nil {
		t.Fatalf("64/128 Chinese runes should be accepted, got %v", err)
	}
	if err := CreateSource(db, &DroughtSource{
		PlantID: 1, SourceCode: over65, SourceName: "正常名",
		DeadLevelM: 100, CurrentLevelM: 105, AvailableWanM3: 10,
	}); err == nil {
		t.Fatal("65 Chinese runes SourceCode must be rejected")
	}
	if err := CreateSource(db, &DroughtSource{
		PlantID: 1, SourceCode: "OK-CODE-LEN", SourceName: over129,
		DeadLevelM: 100, CurrentLevelM: 105, AvailableWanM3: 10,
	}); err == nil {
		t.Fatal("129 Chinese runes SourceName must be rejected")
	}
	if err := CreateTanker(db, &DroughtTankerOrder{
		PlantID: 1, SourceID: sYel.ID, OrderNo: full64, TargetTown: full128,
		TruckCount: 2, VolumeM3: 40, Proposer: "操作员甲", ProposerUserID: 11,
	}); err != nil {
		t.Fatalf("tanker 64/128 Chinese runes should pass, got %v", err)
	}
	if err := CreateTanker(db, &DroughtTankerOrder{
		PlantID: 1, SourceID: sYel.ID, OrderNo: "TNK-LEN-BAD", TargetTown: over129,
		TruckCount: 2, VolumeM3: 40, Proposer: "操作员甲", ProposerUserID: 11,
	}); err == nil {
		t.Fatal("tanker 129 Chinese runes TargetTown must be rejected")
	}
}
