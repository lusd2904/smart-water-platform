package handler

// ext_hydro_y11.go 提供河湖四乱与河长问题只读态势；固定演示模板仅驻留内存，不写业务库。

import (
	"net/http"
	"sort"
	"sync"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

const (
	hydY11DemoIssueCount  = 12
	hydY11DemoSource      = "demo"
	hydY11DemoQuality     = "demo"
	hydY11OverdueLimit    = 5
	hydY11OpenMonthOffset = -99
)

type hydY11Issue struct {
	ID                 string
	PlantID            uint
	Type               string
	Section            string
	Owner              string
	OwnerTitle         string
	Status             string
	HighRisk           bool
	OverdueDays        int
	CreatedMonthOffset int
	ClosedMonthOffset  int
}

type hydY11Catalog struct {
	issues []hydY11Issue
}

type hydY11RiskCount struct {
	count    int
	highRisk int
	overdue  int
}

var (
	hydY11DemoOnce  sync.Once
	hydY11Templates [hydY11DemoIssueCount]hydY11Issue
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.Group("/hydro").GET("/project/y11", h.hydY11Overview)
	})
}

func hydY11DemoCatalog(ids []uint) hydY11Catalog {
	hydY11DemoOnce.Do(func() {
		hydY11Templates = [hydY11DemoIssueCount]hydY11Issue{
			{ID: "Y11-001", Type: "乱占", Section: "东河下游", Owner: "陈明", OwnerTitle: "镇级河长", Status: "整改中", HighRisk: true, OverdueDays: 23, CreatedMonthOffset: -5, ClosedMonthOffset: hydY11OpenMonthOffset},
			{ID: "Y11-002", Type: "乱占", Section: "西支河口", Owner: "李宁", OwnerTitle: "村级河长", Status: "待整改", CreatedMonthOffset: -4, ClosedMonthOffset: hydY11OpenMonthOffset},
			{ID: "Y11-003", Type: "乱采", Section: "南河中段", Owner: "周勇", OwnerTitle: "镇级河长", Status: "整改中", HighRisk: true, OverdueDays: 12, CreatedMonthOffset: -4, ClosedMonthOffset: hydY11OpenMonthOffset},
			{ID: "Y11-004", Type: "乱堆", Section: "东河下游", Owner: "陈明", OwnerTitle: "镇级河长", Status: "整改中", OverdueDays: 4, CreatedMonthOffset: -3, ClosedMonthOffset: hydY11OpenMonthOffset},
			{ID: "Y11-005", Type: "乱堆", Section: "北渠入河口", Owner: "王芳", OwnerTitle: "区级河长", Status: "整改中", HighRisk: true, OverdueDays: 17, CreatedMonthOffset: -2, ClosedMonthOffset: hydY11OpenMonthOffset},
			{ID: "Y11-006", Type: "乱建", Section: "西支河口", Owner: "李宁", OwnerTitle: "村级河长", Status: "待整改", OverdueDays: 1, CreatedMonthOffset: -1, ClosedMonthOffset: hydY11OpenMonthOffset},
			{ID: "Y11-007", Type: "河长巡查", Section: "南河中段", Owner: "周勇", OwnerTitle: "镇级河长", Status: "整改中", HighRisk: true, OverdueDays: 6, CreatedMonthOffset: -5, ClosedMonthOffset: hydY11OpenMonthOffset},
			{ID: "Y11-008", Type: "河长巡查", Section: "北渠入河口", Owner: "王芳", OwnerTitle: "区级河长", Status: "整改中", CreatedMonthOffset: -3, ClosedMonthOffset: hydY11OpenMonthOffset},
			{ID: "Y11-009", Type: "河长巡查", Section: "东河下游", Owner: "陈明", OwnerTitle: "镇级河长", Status: "待整改", HighRisk: true, OverdueDays: 9, CreatedMonthOffset: -1, ClosedMonthOffset: hydY11OpenMonthOffset},
			{ID: "Y11-010", Type: "乱建", Section: "西支河口", Owner: "李宁", OwnerTitle: "村级河长", Status: "已销号", CreatedMonthOffset: -5, ClosedMonthOffset: -4},
			{ID: "Y11-011", Type: "河长巡查", Section: "北渠入河口", Owner: "王芳", OwnerTitle: "区级河长", Status: "已销号", CreatedMonthOffset: -4, ClosedMonthOffset: -2},
			{ID: "Y11-012", Type: "乱采", Section: "南河中段", Owner: "周勇", OwnerTitle: "镇级河长", Status: "已销号", CreatedMonthOffset: -2, ClosedMonthOffset: -1},
		}
	})
	issues := make([]hydY11Issue, len(hydY11Templates))
	for i, issue := range hydY11Templates {
		issues[i] = issue
		if len(ids) > 0 {
			issues[i].PlantID = ids[i%len(ids)]
		}
	}
	return hydY11Catalog{issues: issues}
}

func (h *H) hydY11Overview(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	if len(ids) == 0 {
		resp.Fail(c, http.StatusForbidden, "当前视角没有授权厂站，无法查看河湖问题态势")
		return
	}
	catalog := hydY11DemoCatalog(ids)
	data := hydY11Aggregate(catalog.issues, ids)
	data["source"] = hydY11DemoSource
	data["quality"] = hydY11DemoQuality
	data["note"] = "演示口径：12 条固定内存模板按当前授权厂站范围映射，仅用于界面展示，不作为业务考核数据。"
	data["businessLink"] = "/biz/safety/hazards"
	resp.OK(c, data)
}

func hydY11Aggregate(issues []hydY11Issue, ids []uint) gin.H {
	allowed := make(map[uint]bool, len(ids))
	for _, id := range ids {
		allowed[id] = true
	}
	typeCounts := map[string]int{"乱占": 0, "乱采": 0, "乱堆": 0, "乱建": 0}
	sections := map[string]*hydY11RiskCount{}
	owners := map[string]*hydY11RiskCount{}
	now := time.Now()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	trendByMonth := make(map[string]gin.H, 6)
	trend := make([]gin.H, 0, 6)
	for i := 5; i >= 0; i-- {
		month := monthStart.AddDate(0, -i, 0).Format("2006-01")
		row := gin.H{"month": month, "newIssues": 0, "closedIssues": 0}
		trendByMonth[month] = row
		trend = append(trend, row)
	}
	stock, fourDisorderStock, chiefStock, overdue, highRisk := 0, 0, 0, 0, 0
	overdueList := make([]gin.H, 0, hydY11DemoIssueCount)
	for _, issue := range issues {
		if !allowed[issue.PlantID] {
			continue
		}
		closed := issue.ClosedMonthOffset != hydY11OpenMonthOffset
		createdMonth := monthStart.AddDate(0, issue.CreatedMonthOffset, 0).Format("2006-01")
		if row, ok := trendByMonth[createdMonth]; ok {
			row["newIssues"] = row["newIssues"].(int) + 1
		}
		if closed {
			closedMonth := monthStart.AddDate(0, issue.ClosedMonthOffset, 0).Format("2006-01")
			if row, ok := trendByMonth[closedMonth]; ok {
				row["closedIssues"] = row["closedIssues"].(int) + 1
			}
			continue
		}
		stock++
		isFourDisorder := issue.Type == "乱占" || issue.Type == "乱采" || issue.Type == "乱堆" || issue.Type == "乱建"
		if isFourDisorder {
			fourDisorderStock++
			typeCounts[issue.Type]++
		} else {
			chiefStock++
		}
		if issue.HighRisk {
			highRisk++
		}
		section := sections[issue.Section]
		if section == nil {
			section = &hydY11RiskCount{}
			sections[issue.Section] = section
		}
		owner := owners[issue.Owner]
		if owner == nil {
			owner = &hydY11RiskCount{}
			owners[issue.Owner] = owner
		}
		for _, item := range []*hydY11RiskCount{section, owner} {
			item.count++
			if issue.HighRisk {
				item.highRisk++
			}
		}
		if issue.OverdueDays > 0 {
			overdue++
			section.overdue++
			owner.overdue++
			deadline := now.AddDate(0, 0, -issue.OverdueDays).Format("2006-01-02")
			overdueList = append(overdueList, gin.H{
				"id": issue.ID, "plantId": issue.PlantID, "section": issue.Section, "type": issue.Type,
				"owner": issue.Owner, "ownerTitle": issue.OwnerTitle, "deadline": deadline,
				"overdueDays": issue.OverdueDays, "status": issue.Status,
			})
		}
	}
	sort.Slice(overdueList, func(i, j int) bool {
		return overdueList[i]["overdueDays"].(int) > overdueList[j]["overdueDays"].(int)
	})
	if len(overdueList) > hydY11OverdueLimit {
		overdueList = overdueList[:hydY11OverdueLimit]
	}
	typeDistribution := make([]gin.H, 0, len(typeCounts))
	for _, kind := range []string{"乱占", "乱采", "乱堆", "乱建"} {
		typeDistribution = append(typeDistribution, gin.H{"type": kind, "count": typeCounts[kind]})
	}
	return gin.H{
		"kpi":              gin.H{"stock": stock, "fourDisorderStock": fourDisorderStock, "chiefStock": chiefStock, "overdue": overdue, "highRisk": highRisk},
		"typeDistribution": typeDistribution, "overdueList": overdueList,
		"riskBySection": hydY11RiskRows(sections), "riskByOwner": hydY11RiskRows(owners), "trend": trend,
	}
}

func hydY11RiskRows(groups map[string]*hydY11RiskCount) []gin.H {
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		left, right := groups[names[i]], groups[names[j]]
		if left.count == right.count {
			return names[i] < names[j]
		}
		return left.count > right.count
	})
	rows := make([]gin.H, 0, len(names))
	for _, name := range names {
		group := groups[name]
		rows = append(rows, gin.H{"name": name, "count": group.count, "highRisk": group.highRisk, "overdue": group.overdue})
	}
	return rows
}
