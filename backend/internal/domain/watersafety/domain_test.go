package watersafety

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	mw "swplatform/internal/middleware"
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
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}
func router(db *gorm.DB, plants []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	role := "admin"
	if plants != nil {
		role = "operator"
	}
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{Role: role, PlantIDs: plants}); c.Next() })
	Register(r.Group("/"), db)
	return r
}
func request(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func Test厂站安防危废舆情全流程与厂站权限(t *testing.T) {
	db := testDB(t)
	db.AutoMigrate(&model.Plant{})
	db.Create(&model.Plant{Name: "测试厂站"})
	r := router(db, nil)
	if w := request(r, "POST", "/sec-checks", SecurityCheck{PlantID: 1, CheckNo: "安巡-测试", AreaName: "加氯间", Inspector: "巡查甲", DualLockOK: true, FenceOK: true, CameraOK: true}); w.Code != 200 {
		t.Fatalf("管理员新增巡查失败：%d %s", w.Code, w.Body)
	}
	var check SecurityCheck
	if err := db.First(&check).Error; err != nil || check.Status != "合格" {
		t.Fatalf("巡查状态计算不正确：%+v，%v", check, err)
	}
	if w := request(r, "PUT", fmt.Sprintf("/sec-checks/%d/verify", check.ID), map[string]any{"verifier": "复核乙", "conclusion": "现场复查合格"}); w.Code != 200 {
		t.Fatalf("巡查复核失败：%d %s", w.Code, w.Body)
	}
	if w := request(r, "POST", "/hazwaste", HazwasteManifest{PlantID: 1, ManifestNo: "联单-测试", WasteName: "化验废液", SendWeightKg: 100, RecvWeightKg: 103, Creator: "制单甲"}); w.Code != 200 {
		t.Fatalf("新增联单失败：%d %s", w.Code, w.Body)
	}
	var hw HazwasteManifest
	db.First(&hw)
	if w := request(r, "PUT", fmt.Sprintf("/hazwaste/%d/archive", hw.ID), map[string]any{"approver": "审批乙", "reviewNote": "偏差复核无误"}); w.Code != 400 {
		t.Fatalf("偏差联单缺许可证应被拦截：%d", w.Code)
	}
	db.Model(&hw).Update("license_no", "许可证-有效")
	if w := request(r, "PUT", fmt.Sprintf("/hazwaste/%d/archive", hw.ID), map[string]any{"licenseNo": "许可证-有效", "approver": "制单甲", "reviewNote": "偏差复核无误"}); w.Code != 400 {
		t.Fatalf("同人审批应被拦截：%d", w.Code)
	}
	if w := request(r, "PUT", fmt.Sprintf("/hazwaste/%d/archive", hw.ID), map[string]any{"licenseNo": "许可证-有效", "approver": "审批乙", "reviewNote": "偏差复核无误"}); w.Code != 200 {
		t.Fatalf("危废归档失败：%d %s", w.Code, w.Body)
	}
	var saved HazwasteManifest
	db.First(&saved, hw.ID)
	if saved.DiffPct != 3 {
		t.Fatalf("偏差率应由服务端计算为3，实际%v", saved.DiffPct)
	}
	if w := request(r, "POST", "/sentiments", SentimentEvent{PlantID: 1, EventNo: "舆情-测试", Title: "网络集中关注", Level: "红色", Handler: "处置甲"}); w.Code != 200 {
		t.Fatalf("新增舆情失败：%d %s", w.Code, w.Body)
	}
	var event SentimentEvent
	db.First(&event)
	if w := request(r, "PUT", fmt.Sprintf("/sentiments/%d/close", event.ID), map[string]any{"approver": "审批乙"}); w.Code != 400 {
		t.Fatalf("高等级舆情缺通报文号应拦截：%d", w.Code)
	}
	if w := request(r, "PUT", fmt.Sprintf("/sentiments/%d/close", event.ID), map[string]any{"approver": "审批乙", "noticeDocNo": "通报-测试"}); w.Code != 200 {
		t.Fatalf("舆情关闭失败：%d %s", w.Code, w.Body)
	}
	if w := request(r, "POST", "/drills", AntiTerrorDrill{PlantID: 1, DrillNo: "演练-测试", Score: 90}); w.Code != 200 {
		t.Fatalf("管理员新增演练失败：%d %s", w.Code, w.Body)
	}
}

func Test受限厂站写入和查询参数权限(t *testing.T) {
	db := testDB(t)
	r := router(db, []uint{1})
	if w := request(r, "POST", "/sec-checks", SecurityCheck{PlantID: 2, CheckNo: "越权", AreaName: "重点部位", Inspector: "巡查员"}); w.Code != 403 {
		t.Fatalf("越权写入应返回403，实际%d", w.Code)
	}
	db.Create(&SecurityCheck{PlantID: 2, CheckNo: "他厂记录", AreaName: "重点部位", Inspector: "巡查员"})
	if w := request(r, "GET", "/sec-checks?plantId=2", nil); w.Code != 200 {
		t.Fatalf("厂站参数查询应安全返回：%d", w.Code)
	}
	var rows []SecurityCheck
	db.Find(&rows)
	if len(rows) != 1 {
		t.Fatalf("权限查询不应改变数据")
	}
}

func Test演示数据幂等与并发门禁(t *testing.T) {
	db := testDB(t)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	db.AutoMigrate(&model.Plant{})
	db.Create(&model.Plant{Name: "示例厂站"})
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for _, m := range []any{&SecurityCheck{}, &HazwasteManifest{}, &SentimentEvent{}, &AntiTerrorDrill{}} {
		var n int64
		db.Model(m).Count(&n)
		if n == 0 {
			t.Fatalf("表 %T 未写入中文样例", m)
		}
		before := n
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
		db.Model(m).Count(&n)
		if n != before {
			t.Fatalf("表 %T 重复写入", m)
		}
	}
	row := HazwasteManifest{PlantID: 1, ManifestNo: "并发联单", WasteName: "废机油", LicenseNo: "许可证", SendWeightKg: 100, RecvWeightKg: 100, Creator: "甲", Status: "待签收"}
	db.Create(&row)
	var wg sync.WaitGroup
	success := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := archiveHazwaste(db, row.ID, "许可证", "乙", "")
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				success++
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("并发归档应恰好成功一次，实际%d", success)
	}
}
