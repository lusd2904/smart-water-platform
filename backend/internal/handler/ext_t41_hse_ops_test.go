package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestT41HseOpsGasFormula(t *testing.T) {
	if !t41GasQualified(19.5, 0, 0, 0) || !t41GasQualified(23.5, 9.99, 9.99, 23.99) {
		t.Fatal("氧含端点且其余三项低于限值时应合格")
	}
	if t41GasQualified(19.49, 0, 0, 0) || t41GasQualified(23.51, 0, 0, 0) || t41GasQualified(20.9, 10, 0, 0) || t41GasQualified(20.9, 0, 10, 0) || t41GasQualified(20.9, 0, 0, 24) {
		t.Fatal("越出 GB 30871 限值时应不合格")
	}
}

func TestT41HseOpsGasGateBlocksApprove(t *testing.T) {
	db, r := t41Boot(t)
	certID := t41MakeCert(t, r, "2099-12-31", "T41-CERT-OK", "作业人陈立")
	permitID := t41MakePermit(t, r, "confined_space", "无测气清淤", "作业申请人陈立", "监护人王敏", []uint{certID})
	got := t41Read(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/approve"), map[string]any{}))
	if got.HTTP != http.StatusBadRequest || !strings.Contains(got.Msg, "30") {
		t.Fatalf("无 30 分钟内合格气体检测应拒绝签发，实际 %d %s", got.HTTP, got.Msg)
	}
	forged := t41Read(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/gas"), map[string]any{
		"phase": "pre_approve", "o2Pct": 15.0, "lelPct": 0.1, "h2sPpm": 0.1, "coPpm": 1.0, "passed": true, "tester": "检测员",
	}))
	if forged.HTTP != http.StatusBadRequest || !strings.Contains(forged.Msg, "GB 30871") {
		t.Fatalf("伪造 passed 应被拒绝，实际 %d %s", forged.HTTP, forged.Msg)
	}
	var log T41HseGasLog
	if err := db.Where("permit_id = ?", permitID).Order("id desc").First(&log).Error; err != nil {
		t.Fatal(err)
	}
	if log.Passed {
		t.Fatal("不合格实测不应被记为合格")
	}
	_ = db
}

func TestT41HseOpsExpiredCertBlocksApprove(t *testing.T) {
	_, r := t41Boot(t)
	certID := t41MakeCert(t, r, "2000-01-01", "T41-CERT-OLD", "过期焊工")
	permitID := t41MakePermit(t, r, "hot_work", "管道焊接", "作业申请人陈立", "过期焊工", []uint{certID})
	t41PostGas(t, r, permitID, 20.9, true)
	got := t41Read(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/approve"), map[string]any{}))
	if got.HTTP != http.StatusBadRequest || !strings.Contains(got.Msg, "过期") {
		t.Fatalf("过期证书应拒绝签发，实际 %d %s", got.HTTP, got.Msg)
	}
}

func TestT41HseOpsResumeOver60RequiresRetest(t *testing.T) {
	db, r := t41Boot(t)
	certID := t41MakeCert(t, r, "2099-12-31", "T41-CERT-RESUME", "监护人王敏")
	permitID := t41MakePermit(t, r, "confined_space", "生物池检修", "作业申请人陈立", "监护人王敏", []uint{certID})
	t41PostGas(t, r, permitID, 20.8, false)
	t41MustStatus(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/approve"), map[string]any{}), "approved")
	t41MustStatus(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/start"), map[string]any{}), "working")
	t41MustStatus(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/suspend"), map[string]any{}), "suspended")
	suspendedAt := time.Now().Add(-70 * time.Minute)
	gasAt := time.Now().Add(-80 * time.Minute)
	if err := db.Model(&T41HsePermit{}).Where("id = ?", permitID).Updates(map[string]any{"suspended_at": suspendedAt, "last_gas_at": gasAt, "last_gas_pass": true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&T41HseGasLog{}).Where("permit_id = ?", permitID).Update("measured_at", gasAt).Error; err != nil {
		t.Fatal(err)
	}
	blocked := t41Read(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/resume"), map[string]any{}))
	if blocked.HTTP != http.StatusBadRequest || !strings.Contains(blocked.Msg, "60") {
		t.Fatalf("中断超过 60 分钟未重测应拒绝复工，实际 %d %s", blocked.HTTP, blocked.Msg)
	}
	t41PostGas(t, r, permitID, 20.9, false)
	t41MustStatus(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/resume"), map[string]any{}), "working")
}

func TestT41HseOpsCloseOver120RequiresRetest(t *testing.T) {
	db, r := t41Boot(t)
	certID := t41MakeCert(t, r, "2099-12-31", "T41-CERT-CLOSE", "监护人王敏")
	permitID := t41MakePermit(t, r, "hot_work", "支架动火", "作业申请人陈立", "监护人王敏", []uint{certID})
	t41PostGas(t, r, permitID, 20.9, false)
	t41MustStatus(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/approve"), map[string]any{}), "approved")
	t41MustStatus(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/start"), map[string]any{}), "working")
	stale := time.Now().Add(-130 * time.Minute)
	if err := db.Model(&T41HsePermit{}).Where("id = ?", permitID).Updates(map[string]any{"last_gas_at": stale, "last_gas_pass": true}).Error; err != nil {
		t.Fatal(err)
	}
	blocked := t41Read(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/close"), map[string]any{"closeSummary": "准备撤场"}))
	if blocked.HTTP != http.StatusBadRequest || !strings.Contains(blocked.Msg, "120") {
		t.Fatalf("超过 120 分钟未复测应拒绝关票，实际 %d %s", blocked.HTTP, blocked.Msg)
	}
	t41PostGas(t, r, permitID, 20.8, false)
	t41MustStatus(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/close"), map[string]any{"closeSummary": "补测合格后撤场"}), "closed")
}

func TestT41HseOpsHappyPathDraftToClosed(t *testing.T) {
	_, r := t41Boot(t)
	certID := t41MakeCert(t, r, "2099-12-31", "T41-CERT-FLOW", "监护人王敏")
	permitID := t41MakePermit(t, r, "confined_space", "集水井清淤", "作业申请人陈立", "监护人王敏", []uint{certID})
	got := t41Read(t, t41HseCall(r, http.MethodGet, t41PermitPath(permitID, ""), nil))
	if t41StatusOf(t, got.Data) != "draft" {
		t.Fatalf("新建应为草稿，实际 %s", got.Data)
	}
	t41PostGas(t, r, permitID, 20.9, false)
	t41MustStatus(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/approve"), map[string]any{}), "approved")
	t41MustStatus(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/start"), map[string]any{}), "working")
	t41MustStatus(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/close"), map[string]any{"closeSummary": "清淤完成，现场已恢复"}), "closed")
}

func TestT41HseOpsHandoverSamePersonBlockedAndSnapshot(t *testing.T) {
	db, r := t41Boot(t)
	if err := db.Create(&model.Alarm{PlantID: 1, Title: "进水泵房硫化氢告警", Status: "open", Level: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.WorkOrder{Code: "WO-T41-1", PlantID: 1, Title: "回流泵盘根泄漏", Status: "processing"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Device{PlantID: 1, Code: "P-1", Name: "进水泵", Status: "running"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.MetricPoint{PlantID: 1, Code: "cod_out", TS: time.Now().Add(-time.Hour), Value: 18.6}).Error; err != nil {
		t.Fatal(err)
	}
	confirmedAt := time.Now().Add(-8 * time.Hour)
	prev := T41OpsHandover{
		PlantID: 1, ShiftDate: time.Now().Add(-24 * time.Hour).Format("2006-01-02"), ShiftName: "晚班",
		HandoverFrom: "夜班赵敏", HandoverTo: "早班孙倩", Status: "confirmed", ConfirmedAt: &confirmedAt,
		CarryoverItems: `[{"kind":"prev","refId":0,"title":"曝气机异响未消缺","closed":false}]`,
		PlantSnapshot:  `{"takenAt":"2026-01-01T00:00:00+08:00","metrics":[]}`, KeyEvents: "上一班已确认",
	}
	if err := db.Create(&prev).Error; err != nil {
		t.Fatal(err)
	}
	same := t41Read(t, t41HseCall(r, http.MethodPost, "/api/biz/t41-ops/handovers", map[string]any{
		"plantId": 1, "shiftDate": time.Now().Format("2006-01-02"), "shiftName": "早班",
		"handoverFrom": "当班李雷", "handoverTo": "当班李雷", "keyEvents": "同人交班待拦截",
	}))
	if same.HTTP != http.StatusOK {
		t.Fatalf("创建交接班应成功并生成快照，实际 %d %s", same.HTTP, same.Msg)
	}
	sameView := t41HandoverOf(t, same.Data)
	if sameView.Snapshot.AlarmOpen == nil || *sameView.Snapshot.AlarmOpen != 1 || sameView.Snapshot.DeviceOnline == nil || *sameView.Snapshot.DeviceOnline != 1 {
		t.Fatalf("工况快照未抓到告警或在线设备：%s", same.Data)
	}
	if !t41HasMetric(sameView.Snapshot, "cod_out") || !t41HasCarry(sameView.Carryover, "进水泵房硫化氢告警") || !t41HasCarry(sameView.Carryover, "曝气机异响未消缺") {
		t.Fatalf("快照或缺测滚存不完整：%s", same.Data)
	}
	blocked := t41Read(t, t41HseCall(r, http.MethodPost, t41HandoverPath(sameView.ID, "/confirm"), map[string]any{}))
	if blocked.HTTP != http.StatusBadRequest || !strings.Contains(blocked.Msg, "同一人") {
		t.Fatalf("同人接班应返回 400，实际 %d %s", blocked.HTTP, blocked.Msg)
	}
	other := t41Read(t, t41HseCall(r, http.MethodPost, "/api/biz/t41-ops/handovers", map[string]any{
		"plantId": 1, "shiftDate": time.Now().Format("2006-01-02"), "shiftName": "中班",
		"handoverFrom": "交班赵敏", "handoverTo": "接班孙倩", "keyEvents": "异人交接",
	}))
	if other.HTTP != http.StatusOK {
		t.Fatalf("异人交接班创建失败 %d %s", other.HTTP, other.Msg)
	}
	otherView := t41HandoverOf(t, other.Data)
	confirmed := t41Read(t, t41HseCall(r, http.MethodPost, t41HandoverPath(otherView.ID, "/confirm"), map[string]any{}))
	if confirmed.HTTP != http.StatusOK || t41HandoverOf(t, confirmed.Data).Status != "confirmed" {
		t.Fatalf("异人接班应成功，实际 %d %s", confirmed.HTTP, confirmed.BodyText())
	}
}

func TestT41HseOpsPolishEmptyAndIdempotent(t *testing.T) {
	if err := PolishT41HseOpsDemoData(nil); err != nil {
		t.Fatal(err)
	}
	db := t41Memory(t)
	if err := PolishT41HseOpsDemoData(db); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable(&T41HsePermit{}) {
		t.Fatal("没有厂站表时不应创建作业票表")
	}
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT41HseOpsDemoData(db); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable(&T41HsePermit{}) {
		t.Fatal("厂站为零时不应创建作业票表")
	}
	if err := db.Create(&model.Plant{Name: "金湖污水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishT41HseOpsDemoData(db); err != nil {
		t.Fatal(err)
	}
	first := t41Counts(t, db)
	if err := PolishT41HseOpsDemoData(db); err != nil {
		t.Fatal(err)
	}
	second := t41Counts(t, db)
	if first != second {
		t.Fatalf("演示数据不是幂等的：%v -> %v", first, second)
	}
	if first[0] < 2 || first[1] < 2 || first[2] < 3 || first[3] < 2 || first[4] < 2 || first[5] < 2 {
		t.Fatalf("演示样本不完整：%v", first)
	}
	var okPermit, stale T41HsePermit
	if err := db.Where("code = ?", "HSE-CS-202612-01").First(&okPermit).Error; err != nil {
		t.Fatal(err)
	}
	if !okPermit.LastGasPass || okPermit.LastGasAt == nil || time.Since(*okPermit.LastGasAt) > 30*time.Minute || okPermit.PermitType != "confined_space" {
		t.Fatalf("缺少 30 分钟内合格的受限空间作业票：%+v", okPermit)
	}
	if okPermit.ApprovedBy == "" || okPermit.ApprovedAt == nil || okPermit.ApprovedBy == okPermit.Applicant {
		t.Fatalf("作业中票据必须具备合法审批人与审批时间：%+v", okPermit)
	}
	if err := db.Where("code = ?", "HSE-CS-202612-02").First(&stale).Error; err != nil {
		t.Fatal(err)
	}
	if stale.LastGasAt == nil || time.Since(*stale.LastGasAt) <= 30*time.Minute {
		t.Fatalf("超时作业票应超出 30 分钟：%+v", stale)
	}
	var hot int64
	db.Model(&T41HsePermit{}).Where("permit_type = ?", "hot_work").Count(&hot)
	if hot == 0 {
		t.Fatal("缺少动火作业票")
	}
	var expired int64
	db.Model(&T41HseWorkerCert{}).Where("cert_no = ? AND status = ?", "T41-CERT-EXPIRED", "expired").Count(&expired)
	if expired != 1 {
		t.Fatalf("过期持证样本异常：%d", expired)
	}
	var handover T41OpsHandover
	if err := db.Where("key_events LIKE ?", "%HB-202612-NOW%").First(&handover).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(handover.PlantSnapshot, "takenAt") {
		t.Fatal("电子交接班未生成工况快照")
	}
}

func t41Boot(t *testing.T) (*gorm.DB, *gin.Engine) {
	t.Helper()
	db := t41Memory(t)
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.User{}, &model.Role{}, &model.Alarm{}, &model.WorkOrder{}, &model.Device{}, &model.MetricPoint{}, &BizAuditLog{}, &BizRolePerm{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "G1", Name: "集团", Type: "group"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "金湖污水厂", ShortName: "金湖"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 7}, Username: "t41safe", Name: "安全员周洋", OrgID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	h := &H{DB: db}
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 7, Role: "plant_mgr", RootPath: "/1/", PlantIDs: []uint{1}, Org: model.Org{Name: "金湖污水厂", Path: "/1/"}})
		c.Next()
	})
	h.registerT41HseOps(api)
	return db, r
}

func t41Memory(t *testing.T) *gorm.DB {
	t.Helper()
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	db, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	return db
}

func t41HseCall(r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	var reader *bytes.Reader
	if body != nil {
		buf, _ := json.Marshal(body)
		reader = bytes.NewReader(buf)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

type t41HseHTTP struct {
	HTTP int
	Code int
	Msg  string
	Data json.RawMessage
	Raw  string
}

func (x t41HseHTTP) BodyText() string { return x.Raw }

func t41Read(t *testing.T, w *httptest.ResponseRecorder) t41HseHTTP {
	t.Helper()
	var body struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是 JSON：%s", w.Body.String())
	}
	return t41HseHTTP{HTTP: w.Code, Code: body.Code, Msg: body.Msg, Data: body.Data, Raw: w.Body.String()}
}

func t41MakeCert(t *testing.T, r http.Handler, expire, certNo, person string) uint {
	t.Helper()
	got := t41Read(t, t41HseCall(r, http.MethodPost, "/api/biz/t41-hse/certs", map[string]any{
		"plantId": 1, "personName": person, "certType": "受限空间", "certNo": certNo, "expireAt": expire,
	}))
	if got.HTTP != http.StatusOK {
		t.Fatalf("登记证书失败 %d %s", got.HTTP, got.Msg)
	}
	return t41UintField(t, got.Data, "id")
}

func t41MakePermit(t *testing.T, r http.Handler, permitType, title, applicant, guardian string, certs []uint) uint {
	t.Helper()
	got := t41Read(t, t41HseCall(r, http.MethodPost, "/api/biz/t41-hse/permits", map[string]any{
		"plantId": 1, "permitType": permitType, "title": title, "workArea": "生化池",
		"applicant": applicant, "guardian": guardian, "workerCertIds": certs,
	}))
	if got.HTTP != http.StatusOK {
		t.Fatalf("新建作业票失败 %d %s", got.HTTP, got.Msg)
	}
	return t41UintField(t, got.Data, "id")
}

func t41PostGas(t *testing.T, r http.Handler, permitID uint, o2 float64, forged bool) {
	t.Helper()
	body := map[string]any{"phase": "pre_approve", "o2Pct": o2, "lelPct": 0.2, "h2sPpm": 0.2, "coPpm": 1.0, "tester": "检测员"}
	if forged {
		body["passed"] = true
	}
	got := t41Read(t, t41HseCall(r, http.MethodPost, t41PermitPath(permitID, "/gas"), body))
	if forged {
		return
	}
	if got.HTTP != http.StatusOK {
		t.Fatalf("录入合格气体失败 %d %s", got.HTTP, got.Msg)
	}
}

func t41MustStatus(t *testing.T, w *httptest.ResponseRecorder, want string) {
	t.Helper()
	got := t41Read(t, w)
	if got.HTTP != http.StatusOK || t41StatusOf(t, got.Data) != want {
		t.Fatalf("期望状态 %s，实际 %d %s", want, got.HTTP, got.Raw)
	}
}

func t41StatusOf(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var body struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	return body.Status
}

func t41UintField(t *testing.T, raw json.RawMessage, key string) uint {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	n, ok := body[key].(float64)
	if !ok || n <= 0 {
		t.Fatalf("响应缺少 %s：%s", key, raw)
	}
	return uint(n)
}

func t41PermitPath(id uint, suffix string) string {
	return "/api/biz/t41-hse/permits/" + t41HseItoa(id) + suffix
}

func t41HandoverPath(id uint, suffix string) string {
	return "/api/biz/t41-ops/handovers/" + t41HseItoa(id) + suffix
}

func t41HseItoa(n uint) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func t41HandoverOf(t *testing.T, raw json.RawMessage) struct {
	ID        uint           `json:"id"`
	Status    string         `json:"status"`
	Snapshot  t41Snapshot    `json:"snapshot"`
	Carryover []t41CarryItem `json:"carryover"`
} {
	t.Helper()
	var view struct {
		ID        uint           `json:"id"`
		Status    string         `json:"status"`
		Snapshot  t41Snapshot    `json:"snapshot"`
		Carryover []t41CarryItem `json:"carryover"`
	}
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	return view
}

func t41HasMetric(snap t41Snapshot, code string) bool {
	for _, item := range snap.Metrics {
		if item.Code == code {
			return true
		}
	}
	return false
}

func t41HasCarry(items []t41CarryItem, title string) bool {
	for _, item := range items {
		if strings.Contains(item.Title, title) {
			return true
		}
	}
	return false
}

func t41Counts(t *testing.T, db *gorm.DB) [6]int64 {
	t.Helper()
	var out [6]int64
	models := []any{&T41HsePermit{}, &T41HseGasLog{}, &T41HseWorkerCert{}, &T41OpsHandover{}, &T41OpsProcessAdjust{}, &T41OpsEnvReport{}}
	for i, item := range models {
		if err := db.Model(item).Count(&out[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	return out
}
