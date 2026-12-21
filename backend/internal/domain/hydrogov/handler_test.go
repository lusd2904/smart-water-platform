package hydrogov

import (
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"swplatform/internal/middleware"
	"swplatform/internal/model"
	"testing"
)

func TestDomainGates(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	f := &FourDisorder{BeforeImage: "整改前影像", AfterImage: "整改后影像"}
	if Validate("close", f) == nil {
		t.Fatal("未核查图斑不得销号")
	}
	f.Checked = true
	f.RecheckNote = "复查合格"
	if Validate("close", f) != nil {
		t.Fatal("复查合格应可销号")
	}
	c := &CanalBalance{MainFlow: 100, BranchFlow: 111}
	if Validate("canal-settle", c) == nil {
		t.Fatal("误差超限不得结算")
	}
	if c.ErrorPct != 11 {
		t.Fatalf("误差计算错误：%v", c.ErrorPct)
	}
	d := &DispatchOrder{Frozen: true}
	if Validate("dispatch-edit", d) == nil {
		t.Fatal("冻结预案不得修改")
	}
	d.Frozen = false
	d.Issuer = "张三"
	d.Reviewer = "张三"
	if Validate("dispatch-issue", d) == nil {
		t.Fatal("同名双审签不得签发")
	}
	s := &VillageSubsidy{OnlineRate: 90, AssetVerified: true}
	if Validate("village-pay", s) == nil {
		t.Fatal("低在线率不得全额发放")
	}
	s.OnlineRate = 99
	s.AssetVerified = false
	if Validate("village-pay", s) == nil {
		t.Fatal("权属未核验不得结算")
	}
}

func TestDemoPolishAndHTTP(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for _, m := range []any{&FourDisorder{}, &CanalBalance{}, &SoilProject{}, &EcoHealth{}, &DispatchOrder{}, &VillageSubsidy{}} {
		var n int64
		if err = db.Model(m).Count(&n).Error; err != nil || n != 0 {
			t.Fatalf("无厂站空库有意外演示记录：%v %d", err, n)
		}
	}
	if err = db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if err = db.Create(&model.Plant{OrgID: uint(i + 1), Name: "演示厂站"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for _, m := range []any{&FourDisorder{}, &CanalBalance{}, &SoilProject{}, &EcoHealth{}, &DispatchOrder{}, &VillageSubsidy{}} {
		var n int64
		if err = db.Model(m).Count(&n).Error; err != nil || n < 3 {
			t.Fatalf("演示台账不足三条：%v %d", err, n)
		}
	}
	var before int64
	db.Model(&FourDisorder{}).Count(&before)
	if err = PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var after int64
	db.Model(&FourDisorder{}).Count(&after)
	if before != after {
		t.Fatal("演示数据非幂等")
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &middleware.Scope{PlantIDs: []uint{1}}); c.Next() })
	Handler{DB: db}.Register(r.Group(""))
	request := func(method, path, body string) int {
		w := httptest.NewRecorder()
		q := httptest.NewRequest(method, path, strings.NewReader(body))
		q.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, q)
		return w.Code
	}
	if c := request(http.MethodGet, "/four-disorders?plantId=2", ""); c != http.StatusForbidden {
		t.Fatalf("跨厂隔离状态=%d", c)
	}
	if c := request(http.MethodGet, "/eco-health?plantId=1", ""); c != http.StatusOK {
		t.Fatalf("列表查询状态=%d", c)
	}
	if c := request(http.MethodPost, "/four-disorders", `{"plantId":1,"code":"测试销号拦截","status":"已销号"}`); c != http.StatusBadRequest {
		t.Fatalf("未核查销号状态=%d", c)
	}
	if c := request(http.MethodPost, "/canal-balances", `{"plantId":1,"code":"测试失衡结算","mainFlow":100,"branchFlow":115,"status":"已核发"}`); c != http.StatusBadRequest {
		t.Fatalf("失衡结算状态=%d", c)
	}
	if c := request(http.MethodPost, "/dispatch-orders", `{"plantId":1,"planName":"同名复核","version":"1.0","modelResult":"摘要","issuer":"张三","reviewer":"张三"}`); c != http.StatusOK {
		t.Fatalf("创建待审签预案状态=%d", c)
	}
	var same DispatchOrder
	if err := db.Where("plan_name = ?", "同名复核").First(&same).Error; err != nil {
		t.Fatal(err)
	}
	if c := request(http.MethodPut, "/dispatch-orders/"+strconv.Itoa(int(same.ID))+"?action=issue", `{}`); c != http.StatusBadRequest {
		t.Fatalf("同名双审签状态=%d", c)
	}
	if c := request(http.MethodPost, "/village-subsidies", `{"plantId":1,"village":"低在线率村","onlineRate":80,"assetOwner":"村集体","assetVerified":true,"amountYuan":5000,"status":"已发放"}`); c != http.StatusBadRequest {
		t.Fatalf("低在线率发放状态=%d", c)
	}
	for _, path := range []string{"four-disorders", "canal-balances", "soil-projects", "eco-health", "dispatch-orders", "village-subsidies"} {
		if c := request(http.MethodGet, "/"+path+"?plantId=1", ""); c != http.StatusOK {
			t.Fatalf("列表 %s 状态=%d", path, c)
		}
	}
	for _, item := range []struct{ path, body string }{
		{"four-disorders", `{"plantId":1,"code":"四乱HTTP","site":"河岸","beforeImage":"前影像","afterImage":"后影像","checked":true,"recheckNote":"复查合格"}`},
		{"canal-balances", `{"plantId":1,"code":"灌区HTTP","mainFlow":100,"branchFlow":99,"lateralFlow":98,"farmFlow":97,"savedWater":8}`},
		{"soil-projects", `{"plantId":1,"code":"水保HTTP","name":"治理工程","permitArea":5,"disturbedArea":4,"spoilChecked":true,"acceptance":"验收合格"}`},
		{"eco-health", `{"plantId":1,"period":"2026-06","water":70,"quality":70,"biology":70,"bankline":70}`},
		{"dispatch-orders", `{"plantId":1,"planName":"调度HTTP","version":"1.0","modelResult":"模型摘要","issuer":"张工","reviewer":"李工"}`},
		{"village-subsidies", `{"plantId":1,"village":"在线率达标村","period":"2026-06","expectedSamples":100,"onlineSamples":99,"assetOwner":"村集体","assetEvidence":"权属证明编号A1","assetVerified":true,"amountYuan":5000}`},
	} {
		if c := request(http.MethodPost, "/"+item.path, item.body); c != http.StatusOK {
			t.Fatalf("新增 %s 状态=%d", item.path, c)
		}
	}
	var order DispatchOrder
	if err = db.Where("plan_name = ?", "调度HTTP").First(&order).Error; err != nil {
		t.Fatal(err)
	}
	if c := request(http.MethodPut, "/dispatch-orders/"+strconv.Itoa(int(order.ID))+"?action=issue", `{}`); c != http.StatusOK {
		t.Fatalf("双审签状态=%d", c)
	}
	if c := request(http.MethodPut, "/dispatch-orders/"+strconv.Itoa(int(order.ID))+"?action=freeze", `{}`); c != http.StatusOK {
		t.Fatalf("版本冻结状态=%d", c)
	}
	if c := request(http.MethodPut, "/dispatch-orders/"+strconv.Itoa(int(order.ID))+"", `{"planName":"冻结后修改"}`); c != http.StatusBadRequest {
		t.Fatalf("冻结后修改状态=%d", c)
	}
}
