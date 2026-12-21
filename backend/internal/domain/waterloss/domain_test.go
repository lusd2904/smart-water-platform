package waterloss

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	mw "swplatform/internal/middleware"
	"sync"
	"testing"
)

func TestFavad精确核算与压力红线边界(t *testing.T) {
	z := PmzZone{BasePressureMPa: 0.4, BaseLeakM3D: 100, Status: "运行中"}
	cases := []struct{ n, want float64 }{{0.5, 20.94}, {1, 37.5}, {1.5, 50.59}}
	for _, tc := range cases {
		z.FavadN1 = tc.n
		got, err := calculateSaving(z, 0.25, 0.16)
		if err != nil || got != tc.want {
			t.Fatalf("漏失指数 %.1f 核算结果为 %.2f，期望 %.2f，错误 %v", tc.n, got, tc.want, err)
		}
	}
	if _, err := calculateSaving(z, 0.25, 0.159999); err == nil {
		t.Fatal("低于压力红线时应拒绝办理")
	}
	if got, err := calculateSaving(z, 0.25, 0.16); err != nil || got != 50.59 {
		t.Fatalf("压力红线边界应允许办理，结果 %.2f，错误 %v", got, err)
	}
}

func 测试数据库(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sql.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = sql.Close() })
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestMNF疑似漏失由服务端计算(t *testing.T) {
	a := MnfAlert{AlertNo: "夜流告警", MonitorDate: "2026-12-22", GrossMnfM3H: 12.345, LegalNightM3H: 2.1, SuspectLeakM3H: 999, Status: "已误报归档"}
	if err := normalizeAlert(&a); err != nil {
		t.Fatal(err)
	}
	if a.SuspectLeakM3H != 10.25 || a.Status != "待处置" {
		t.Fatalf("服务端未覆盖客户端告警派生值：%+v", a)
	}
}

func Test修复验收校验(t *testing.T) {
	row := LeakRepair{Repairer: "李强", BeforeLeakM3H: 10}
	if err := verifyRepair(nil, &row, verifyInput{Verifier: "李强", AfterLeakM3H: ptr(2), AfterPressureMPa: ptr(.2)}); err == nil {
		t.Fatal("修复人与验收人相同应拒绝")
	}
	if err := verifyRepair(nil, &row, verifyInput{Verifier: "周敏", AfterLeakM3H: ptr(10), AfterPressureMPa: ptr(.2)}); err == nil {
		t.Fatal("漏失未下降应拒绝")
	}
}

func Test并发验收仅能成功一次(t *testing.T) {
	db := 测试数据库(t)
	row := LeakRepair{PlantID: 7, AlertID: 1, RepairNo: "修复一号", Location: "阀井旁", PipeDn: "一百毫米", Repairer: "李强", BeforeLeakM3H: 10, BeforePressureMPa: .3, Status: "修复中"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			var current LeakRepair
			if err := db.First(&current, row.ID).Error; err != nil {
				results <- err
				return
			}
			results <- verifyRepair(db, &current, verifyInput{Verifier: "周敏", AfterLeakM3H: ptr(2), AfterPressureMPa: ptr(.28)})
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	success, conflictCount := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if requestStatus(err) == 409 {
			conflictCount++
		} else {
			t.Errorf("并发验收返回意外错误：%v", err)
		}
	}
	if success != 1 || conflictCount != 1 {
		t.Fatalf("并发验收成功%d次、冲突%d次", success, conflictCount)
	}
}

func Test发布方案重算并校验最不利点压力(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := 测试数据库(t)
	z := PmzZone{PlantID: 7, ZoneCode: "分区一号", ZoneName: "测试分区", BasePressureMPa: .4, BaseLeakM3D: 100, FavadN1: 1, WorstPointDesc: "末端", Status: "运行中"}
	if err := db.Create(&z).Error; err != nil {
		t.Fatal(err)
	}
	s := PrvSchedule{PlantID: 7, ZoneID: z.ID, ScheduleNo: "方案一号", WindowLabel: "夜间00:00-05:00", TargetPressureMPa: .2, WorstPointPressureMPa: .18, BasePressureMPa: 99, BaseLeakM3D: 999, FavadN1: 1.5, ExpectedSavingM3D: 999, Status: "草稿"}
	if err := db.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{7}}); c.Next() })
	Register(router.Group("/biz/t63-water-loss"), db)
	call := func(worst float64, want int) {
		body, _ := json.Marshal(map[string]any{"targetPressureMPa": .2, "worstPointPressureMPa": worst, "basePressureMPa": 999, "baseLeakM3D": 999, "favadN1": 1.5, "expectedSavingM3D": 999, "status": "已发布"})
		req := httptest.NewRequest("PUT", "/biz/t63-water-loss/prv-schedules/"+jsonNumber(s.ID)+"/publish", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		if recorder.Code != want {
			t.Fatalf("发布压力%.3f返回%d，期望%d：%s", worst, recorder.Code, want, recorder.Body.String())
		}
	}
	call(.1599, 400)
	call(.16, 200)
	var got PrvSchedule
	if err := db.First(&got, s.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.BasePressureMPa != .4 || got.BaseLeakM3D != 100 || got.FavadN1 != 1 || got.ExpectedSavingM3D != 50 || got.Status != "已发布" {
		t.Fatalf("发布值未由服务端重算：%+v", got)
	}
}

func jsonNumber(id uint) string {
	if id == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for id > 0 {
		i--
		b[i] = byte('0' + id%10)
		id /= 10
	}
	return string(b[i:])
}

func requestStatus(err error) int {
	var re requestError
	if errors.As(err, &re) {
		return re.status
	}
	return 0
}
func ptr(v float64) *float64 { return &v }
