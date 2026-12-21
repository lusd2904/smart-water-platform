package grpaudit

import (
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"testing"
)

func Test业务门禁与报价识别(t *testing.T) {
	if ValidateDecision(Decision{Title: "专项资金安排", AmountWan: 500, Status: "已通过"}) == nil {
		t.Fatal("大额决策缺少前置审查仍被放行")
	}
	if ValidateIssue(AuditIssue{Title: "整改事项", Owner: "工程部", Evidence: "已补材料", Auditor: "甲", Reviewer: "甲", Status: "已销号"}) == nil {
		t.Fatal("同一审计人员不得复核销号")
	}
	if !DetectBidRisk([]BidCase{{IP: "10.0.0.1", QuoteWan: 100}, {IP: "10.0.0.1", QuoteWan: 100.5}}) {
		t.Fatal("同 IP 投标未识别")
	}
	if !DetectBidRisk([]BidCase{{IP: "a", QuoteWan: 100}, {IP: "b", QuoteWan: 101}}) {
		t.Fatal("低离散度报价未识别")
	}
}
func TestSchema与逐表幂等写入(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e = db.Exec("CREATE TABLE plants (id integer primary key)").Error; e != nil {
		t.Fatal(e)
	}
	if e = db.Exec("INSERT INTO plants(id) VALUES (1)").Error; e != nil {
		t.Fatal(e)
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var n int64
	if e = db.Model(&Decision{}).Count(&n).Error; e != nil || n != 3 {
		t.Fatalf("决策记录未按空表初始化：数量=%d 错误=%v", n, e)
	}
}
