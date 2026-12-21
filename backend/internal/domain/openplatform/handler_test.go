package openplatform

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"reflect"
	"strings"
	mw "swplatform/internal/middleware"
	"testing"
	"time"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}
func TestCredentialAndSignature(t *testing.T) {
	secret, hash, prefix, err := NewCredential()
	if err != nil || len(secret) != 64 || len(hash) != 64 || len(prefix) != 8 {
		t.Fatal("凭证格式无效")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("body"))
	sig := hex.EncodeToString(mac.Sum(nil))
	if !VerifySignature(secret, "body", sig) || VerifySignature(secret, "body", "bad") {
		t.Fatal("HMAC验签行为错误")
	}
}
func TestAssetAndProductGates(t *testing.T) {
	db := testDB(t)
	a := AssetRegister{PlantID: 1, Name: "水质明细", Source: "在线监测", OwnershipBasis: "授权协议", CostVoucher: "凭证-1"}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	if ReviewAsset(db, a.ID) == nil {
		t.Fatal("未复核不应登记")
	}
	a.CostReviewed = true
	a.Classification = "重要数据"
	a.SensitiveRiskReviewed = true
	if err := db.Save(&a).Error; err != nil {
		t.Fatal(err)
	}
	if err := ReviewAsset(db, a.ID); err != nil {
		t.Fatal(err)
	}
	p := DataProduct{PlantID: 1, AssetID: a.ID, Name: "水质趋势", ContractNo: "HT-1", BillingMode: "monthly", Quota: 100}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	if err := PublishProduct(db, p.ID); err != nil {
		t.Fatal(err)
	}
}
func TestDemoDataAndWebhookAndKGGuards(t *testing.T) {
	db := testDB(t)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Model(&AIModel{}).Count(&n)
	if n != 0 {
		t.Fatalf("演示数据不幂等: %d", n)
	}
	if ValidateWebhookURL("http://127.0.0.1/hook") == nil {
		t.Fatal("应拒绝回环地址")
	}
	rows := []AIKGRelation{{PlantID: 1, FromNode: "事件", ToNode: "设施", Relation: "影响"}, {PlantID: 1, FromNode: "设施", ToNode: "风险", Relation: "产生"}}
	path, err := KGPath(rows, "事件", "风险", []uint{1})
	if err != nil || len(path) != 3 {
		t.Fatalf("BFS路径错误: %v %v", path, err)
	}
	if _, err = KGPath(rows, "事件", "风险", nil); err == nil {
		t.Fatal("空厂站范围必须拒绝")
	}
	if NodeOnline(AIEdgeNode{HeartbeatAt: time.Now().Add(-3 * time.Minute)}, time.Now()) {
		t.Fatal("过期心跳不应在线")
	}
}

func testRouter(db *gorm.DB, ids []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: ids}); c.Next() })
	h := NewHandler(db)
	h.RegisterAssetRoutes(r.Group("/assets-api"))
	h.RegisterOpenRoutes(r.Group("/open"))
	h.RegisterAIRoutes(r.Group("/ai"))
	return r
}
func request(t *testing.T, r *gin.Engine, method, path, body string, status int) map[string]any {
	t.Helper()
	w := httptest.NewRecorder()
	q := httptest.NewRequest(method, path, strings.NewReader(body))
	q.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, q)
	if w.Code != status {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("重复响应或无效JSON: %s: %v", w.Body.String(), err)
	}
	for _, key := range []string{"KeyHash", "SecretHash", "keyHash", "secretHash"} {
		if strings.Contains(w.Body.String(), key) {
			t.Fatalf("泄漏摘要字段: %s", w.Body.String())
		}
	}
	return out
}
func TestHTTPSerializationAndGates(t *testing.T) {
	db := testDB(t)
	r := testRouter(db, []uint{11})
	request(t, r, "POST", "/assets-api/assets", "{}", 400)
	request(t, r, "POST", "/assets-api/assets", `{"plantId":12,"name":"水质","source":"监测","ownershipBasis":"协议","costVoucher":"凭证"}`, 403)
	created := request(t, r, "POST", "/assets-api/assets", `{"plantId":11,"name":"水质","source":"监测","ownershipBasis":"协议","costVoucher":"凭证"}`, 200)["data"].(map[string]any)
	if created["plantId"] != float64(11) || created["ownershipBasis"] != "协议" || created["id"] == nil {
		t.Fatal(created)
	}
	id := int(created["id"].(float64))
	for _, query := range []string{"12", "invalid", "0", "-1", ""} {
		for _, path := range []string{"/assets-api/assets", "/assets-api/costs", "/assets-api/products", "/ai/nodes", "/ai/kg/relations", "/ai/kg/path"} {
			request(t, r, "GET", path+"?plantId="+query, "", 403)
		}
	}
	request(t, r, "PUT", fmt.Sprintf("/assets-api/assets/%d/review", id), `{"classification":"一般数据","sensitiveRiskReviewed":true}`, 409)
	cost := request(t, r, "POST", "/assets-api/costs", fmt.Sprintf(`{"plantId":11,"assetId":%d,"voucherNo":"凭证","amount":120}`, id), 200)["data"].(map[string]any)
	request(t, r, "PUT", fmt.Sprintf("/assets-api/costs/%d/review", int(cost["id"].(float64))), "{}", 200)
	reviewed := request(t, r, "PUT", fmt.Sprintf("/assets-api/assets/%d/review", id), `{"classification":"一般数据","sensitiveRiskReviewed":true}`, 200)
	if reviewed["data"].(map[string]any)["status"] != "registered" {
		t.Fatal(reviewed)
	}
	product := request(t, r, "POST", "/assets-api/products", fmt.Sprintf(`{"plantId":11,"assetId":%d,"name":"水质订阅","contractNo":"合同","billingMode":"monthly","quota":100}`, id), 200)["data"].(map[string]any)
	request(t, r, "PUT", fmt.Sprintf("/assets-api/products/%d/publish", int(product["id"].(float64))), "{}", 200)
	app := request(t, r, "POST", "/open/consumers", `{"name":"水务应用","industry":"water","secret":"test-secret-at-least-24-characters","quota":100}`, 200)["data"].(map[string]any)
	hook := request(t, r, "POST", "/open/webhooks", fmt.Sprintf(`{"consumerId":%d,"targetUrl":"https://8.8.8.8/events","secret":"test-webhook-secret-24-characters"}`, int(app["id"].(float64))), 200)["data"].(map[string]any)
	if hook["targetUrl"] != "https://8.8.8.8/events" {
		t.Fatal(hook)
	}
	request(t, r, "GET", "/open/consumers", "", 200)
	request(t, r, "GET", "/open/webhooks", "", 200)
	request(t, r, "PUT", "/open/webhooks/1/replay", `{"humanSigned":false}`, 403)
	request(t, r, "PUT", "/open/webhooks/1/replay", `{"humanSigned":true}`, 409)
	request(t, r, "POST", "/open/webhooks", `{"consumerId":1,"targetUrl":"http://127.0.0.1/hook","secret":"test-webhook-secret-24-characters"}`, 400)
	model := request(t, r, "POST", "/ai/models", `{"name":"预测","version":"第一版","benchmarkScore":60,"safetyScore":80}`, 200)["data"].(map[string]any)
	request(t, r, "PUT", fmt.Sprintf("/ai/models/%d/approve", int(model["id"].(float64))), "{}", 409)
	node := request(t, r, "POST", "/ai/nodes", `{"plantId":11,"name":"泵房终端","algorithmHash":"a","expectedHash":"b"}`, 200)["data"].(map[string]any)
	request(t, r, "PUT", fmt.Sprintf("/ai/nodes/%d/upgrade", int(node["id"].(float64))), `{"hash":"wrong","grayPercent":10}`, 409)
	request(t, r, "POST", "/ai/kg/relations", `{"plantId":11,"fromNode":"事件","relation":"触发","toNode":"预案","criticalAction":true}`, 403)
	rel := AIKGRelation{PlantID: 11, FromNode: "事件", Relation: "触发", ToNode: "预案", CriticalAction: true}
	if err := db.Create(&rel).Error; err != nil {
		t.Fatal(err)
	}
	url := fmt.Sprintf("/ai/kg/relations/%d/sign", rel.ID)
	request(t, r, "PUT", url, `{"humanSigned":false}`, 403)
	request(t, r, "PUT", url+"?plantId=12", `{"humanSigned":true}`, 403)
	result := request(t, r, "PUT", url, `{"humanSigned":true}`, 200)
	if result["data"].(map[string]any)["humanSigned"] != true {
		t.Fatal(result)
	}
	request(t, r, "GET", "/ai/kg/path?from=事件&to=预案&plantId=11", "", 200)
	for _, path := range []string{"/assets-api/assets", "/assets-api/costs", "/assets-api/products", "/ai/nodes", "/ai/kg/relations", "/ai/models"} {
		request(t, r, "GET", path, "", 200)
	}
}

func TestAssetReviewGateFailureRollsBackFields(t *testing.T) {
	db := testDB(t)
	r := testRouter(db, []uint{11})
	a := AssetRegister{PlantID: 11, Name: "遗留资产", OwnershipBasis: "协议", CostVoucher: "凭证", Classification: "未分类", Status: "draft"}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	cost := AssetCost{PlantID: 11, AssetID: a.ID, VoucherNo: "已复核凭证", Amount: 10, Reviewed: true}
	if err := db.Create(&cost).Error; err != nil {
		t.Fatal(err)
	}
	request(t, r, "PUT", fmt.Sprintf("/assets-api/assets/%d/review", a.ID), `{"classification":"一般数据","sensitiveRiskReviewed":true}`, 409)
	var saved AssetRegister
	if err := db.First(&saved, a.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.CostReviewed || saved.Classification != "未分类" || saved.SensitiveRiskReviewed || saved.Status != "draft" {
		t.Fatalf("门禁失败后字段未回滚：%+v", saved)
	}
}
func TestAllModelJSONTags(t *testing.T) {
	for _, m := range []any{AssetRegister{}, AssetCost{}, DataProduct{}, OpenConsumer{KeyHash: "private"}, OpenWebhook{SecretHash: "private"}, AIModel{}, AIEdgeNode{}, AIKGRelation{}} {
		typ := reflect.TypeOf(m)
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			tag := field.Tag.Get("json")
			if tag == "" || (tag != "-" && (tag[0] < 'a' || tag[0] > 'z')) {
				t.Fatalf("%s.%s 缺少camelCase标签", typ.Name(), field.Name)
			}
		}
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "private") {
			t.Fatal("摘要泄漏")
		}
	}
}
func TestDemoRealPlantsAndIndependentIdempotency(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(nil); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable(&AIModel{}) {
		t.Fatal("无plants不应迁移或写入")
	}
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable(&AIModel{}) {
		t.Fatal("无厂站不应写入")
	}
	if err := db.Exec("INSERT INTO plants (id) VALUES (11),(23),(47)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	models := []any{&AssetRegister{}, &AssetCost{}, &DataProduct{}, &OpenConsumer{}, &OpenWebhook{}, &AIModel{}, &AIEdgeNode{}, &AIKGRelation{}}
	for _, m := range models {
		var n int64
		if err := db.Model(m).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if n < 3 {
			t.Fatalf("%T只有%d条", m, n)
		}
		counts[fmt.Sprintf("%T", m)] = n
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for _, m := range models {
		var n int64
		if err := db.Model(m).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if n != counts[fmt.Sprintf("%T", m)] {
			t.Fatalf("%T不幂等", m)
		}
	}
	if err := db.Where("1=1").Delete(&AIModel{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := db.Model(&AIModel{}).Count(&n).Error; err != nil || n < 3 {
		t.Fatal("未独立补齐空表", n, err)
	}
	for _, m := range []any{&AssetRegister{}, &AssetCost{}, &DataProduct{}, &AIEdgeNode{}, &AIKGRelation{}} {
		var n int64
		if err := db.Model(m).Where("plant_id NOT IN ?", []uint{11, 23, 47}).Count(&n).Error; err != nil || n != 0 {
			t.Fatal("虚构厂站", m, n, err)
		}
	}
	request(t, testRouter(db, []uint{11, 23, 47}), "GET", "/open/webhooks", "", 200)
}
