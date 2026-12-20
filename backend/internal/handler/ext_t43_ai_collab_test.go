package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

var t43AiTestSeq atomic.Int64

func t43AiTestDB(t *testing.T) (*gorm.DB, *H) {
	t.Helper()
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	name += "_" + strconv.FormatInt(t43AiTestSeq.Add(1), 10)
	db, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(
		&model.Org{},
		&model.Plant{},
		&model.User{},
		&model.Role{},
		&model.WorkOrder{},
		&AIKnowledge{},
		&BizRolePerm{},
		&BizAuditLog{},
	); err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	h.registerT43AiCollab(nil)
	return db, h
}

func t43AiTestRouter(h *H, userID uint, role, rootPath string, org model.Org, plantIDs []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   userID,
			Role:     role,
			RootPath: rootPath,
			Org:      org,
			PlantIDs: plantIDs,
		})
		c.Next()
	})
	h.registerT43AiCollab(r.Group("/api"))
	return r
}

func t43AiTestReq(r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func t43AiTestDecode(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	var body struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应非 JSON：%s", w.Body.String())
	}
	if dst != nil && len(body.Data) > 0 {
		if err := json.Unmarshal(body.Data, dst); err != nil {
			t.Fatalf("解析响应 data 失败：%v raw=%s", err, w.Body.String())
		}
	}
}

func TestT43AiRagChunkingAndSearchRanking(t *testing.T) {
	db, h := t43AiTestDB(t)
	org := model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "O1", Name: "水务集团", Type: "group"}
	db.Create(&org)
	db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "金湖污水处理厂", ShortName: "金湖厂"})
	db.Create(&model.User{Base: model.Base{ID: 1}, Username: "admin", Name: "系统管理员", OrgID: 1})
	r := t43AiTestRouter(h, 1, "admin", "/1/", org, []uint{1})

	// 1. 录入长篇规程文档（超过 600 字符），验证自然段/滑窗切片与重叠
	longText := strings.Join([]string{
		"第一条 生物池好氧段溶解氧（DO）应当稳定控制在 1.5～2.5 mg/L，缺氧段溶解氧不超过 0.5 mg/L，厌氧段应控制在 0.2 mg/L 以下。",
		"当在线监测显示出水总氮（TN）连续两小时达到排放标准限值 80%（即 8.0 mg/L）以上时，工艺运行人员应立即核查碳氮比是否不足。",
		"第二条 碳源投加与内回流协同调控细则：在确认缺氧段硝态氮累积且碳源不足后，应优先将乙酸钠碳源投加量提高 15% 至 20%，同时将生物池内回流比由 200% 调整至 250%，强化反硝化脱氮效率。",
		"第三条 安全边界与仪表比对要求：严禁好氧段溶解氧下调至 1.2 mg/L 以下，以免抑制硝化细菌活性造成氨氮超标反弹；调整后每 2 小时开展一次化验室对比，排除在线总氮分析仪漂移干扰。",
		"第四条 排泥与混合液浓度控制：冬季水温低于 12℃ 时，应适当提高生物池 MLSS 至 3800～4200 mg/L，确保冬季低温运行期间出水水质持续稳定达标。",
	}, "")
	if utf8.RuneCountInString(longText) < 350 {
		t.Fatalf("测试长文本长度不足：%d", utf8.RuneCountInString(longText))
	}

	wDoc := t43AiTestReq(r, http.MethodPost, "/api/biz/t43-ai/rag/docs", map[string]any{
		"title":        "生物池出水总氮超标碳源调控规程",
		"category":     "规程",
		"version":      "V4.0",
		"source":       "集团运行规程",
		"content":      longText,
		"targetRunes":  180,
		"overlapRunes": 30,
	})
	if wDoc.Code != http.StatusOK {
		t.Fatalf("创建长文档切片失败 status=%d body=%s", wDoc.Code, wDoc.Body.String())
	}
	var docResp struct {
		Doc    T43AiRagDoc     `json:"doc"`
		Chunks []T43AiRagChunk `json:"chunks"`
	}
	t43AiTestDecode(t, wDoc, &docResp)
	if docResp.Doc.ChunkCount < 2 || len(docResp.Chunks) != docResp.Doc.ChunkCount {
		t.Fatalf("长文档切片数异常：chunkCount=%d len=%d", docResp.Doc.ChunkCount, len(docResp.Chunks))
	}
	for i, ch := range docResp.Chunks {
		if ch.TokenCount <= 0 || !strings.Contains(ch.TermsJson, "{") {
			t.Fatalf("切片 #%d 词频提取失败：token=%d terms=%s", i, ch.TokenCount, ch.TermsJson)
		}
	}

	// 录入另一篇不相关的设备维护手册作为干扰项
	wNoise := t43AiTestReq(r, http.MethodPost, "/api/biz/t43-ai/rag/docs", map[string]any{
		"title":    "离心脱水机螺旋磨损检修手册",
		"category": "手册",
		"content":  "离心脱水机泥饼含水率目标不超过80%，PAM絮凝剂投加量为3到5千克每吨干泥，转鼓振动异常时检查差速器齿轮与螺旋磨损情况。",
	})
	if wNoise.Code != http.StatusOK {
		t.Fatalf("录入干扰文档失败 status=%d", wNoise.Code)
	}

	// 2. 从 ai_knowledge 幂等同步切片
	db.Create(&AIKnowledge{
		Code:     "KB-TEST-01",
		Title:    "罗茨鼓风机轴承振动处置预案",
		Category: "预案",
		Version:  "2026",
		Source:   "设备预案",
		Content:  "鼓风机轴承振动速度达到4.5mm/s触发二级报警，必须先启备用鼓风机稳压后再切换停机检查轴承润滑。",
	})
	wSync1 := t43AiTestReq(r, http.MethodPost, "/api/biz/t43-ai/rag/sync-kb", map[string]any{})
	if wSync1.Code != http.StatusOK {
		t.Fatalf("同步 ai_knowledge 失败 status=%d body=%s", wSync1.Code, wSync1.Body.String())
	}
	var syncRes1 struct {
		SyncedDocs    int `json:"syncedDocs"`
		CreatedChunks int `json:"createdChunks"`
	}
	t43AiTestDecode(t, wSync1, &syncRes1)
	if syncRes1.SyncedDocs != 1 || syncRes1.CreatedChunks < 1 {
		t.Fatalf("首次同步应新增 1 篇文档及切片，实际=%+v", syncRes1)
	}
	// 再次同步验证幂等
	wSync2 := t43AiTestReq(r, http.MethodPost, "/api/biz/t43-ai/rag/sync-kb", map[string]any{})
	var syncRes2 struct {
		SyncedDocs int `json:"syncedDocs"`
	}
	t43AiTestDecode(t, wSync2, &syncRes2)
	if syncRes2.SyncedDocs != 0 {
		t.Fatalf("重复同步应幂等为 0，实际=%d", syncRes2.SyncedDocs)
	}

	// 3. 检索排序测试：搜索“出水总氮超标 碳源投加 内回流比”
	wSearch := t43AiTestReq(r, http.MethodPost, "/api/biz/t43-ai/rag/search", map[string]any{
		"query": "出水总氮超标怎么调整碳源投加和内回流比？",
		"topK":  5,
	})
	if wSearch.Code != http.StatusOK {
		t.Fatalf("RAG 检索失败 status=%d body=%s", wSearch.Code, wSearch.Body.String())
	}
	var searchRes struct {
		Hits []T43AiSearchHit `json:"hits"`
	}
	t43AiTestDecode(t, wSearch, &searchRes)
	if len(searchRes.Hits) == 0 {
		t.Fatalf("RAG 检索应命中至少 1 条切片")
	}
	if searchRes.Hits[0].DocID != docResp.Doc.ID {
		t.Fatalf("排第一的应为总氮碳源规程(docId=%d)，实际=%+v", docResp.Doc.ID, searchRes.Hits[0])
	}
	if !strings.Contains(searchRes.Hits[0].Content, "碳源") && !strings.Contains(searchRes.Hits[0].Content, "总氮") {
		t.Fatalf("最高分切片内容未精准命中关键词：%s", searchRes.Hits[0].Content)
	}
	// 校验按分类过滤
	wCat := t43AiTestReq(r, http.MethodPost, "/api/biz/t43-ai/rag/search", map[string]any{
		"query":    "鼓风机轴承振动",
		"category": "预案",
	})
	var catRes struct {
		Hits []T43AiSearchHit `json:"hits"`
	}
	t43AiTestDecode(t, wCat, &catRes)
	if len(catRes.Hits) == 0 || catRes.Hits[0].Category != "预案" {
		t.Fatalf("分类检索未命中预案切片：%+v", catRes.Hits)
	}
}

func TestT43AiProposalAndApprovalGates(t *testing.T) {
	db, h := t43AiTestDB(t)
	org := model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "O1", Name: "水务集团", Type: "group"}
	db.Create(&org)
	db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "城东污水厂", ShortName: "城东厂"})
	db.Create(&model.User{Base: model.Base{ID: 1}, Username: "li", Name: "李明", OrgID: 1})
	db.Create(&model.User{Base: model.Base{ID: 2}, Username: "wang", Name: "王工", OrgID: 1})

	rLi := t43AiTestRouter(h, 1, "group_mgr", "/1/", org, []uint{1})
	rWang := t43AiTestRouter(h, 2, "group_mgr", "/1/", org, []uint{1})

	// 准备 1 篇知识切片
	wDoc := t43AiTestReq(rLi, http.MethodPost, "/api/biz/t43-ai/rag/docs", map[string]any{
		"title":    "精确曝气运行规程",
		"category": "规程",
		"content":  "好氧段溶解氧 DO 宜控制在 1.5～2.5 mg/L，严禁低于 1.2 mg/L。",
	})
	var docRes struct {
		Chunks []T43AiRagChunk `json:"chunks"`
	}
	t43AiTestDecode(t, wDoc, &docRes)
	chunkID := docRes.Chunks[0].ID

	// 1. 新建无依据且无安全约束的草稿建议单（拟制人李明）
	wProp := t43AiTestReq(rLi, http.MethodPost, "/api/biz/t43-ai/proposals", map[string]any{
		"plantId":    1,
		"domain":     "污水工艺",
		"targetType": "work_order",
		"title":      "下调鼓风机风量以降低吨水电耗",
		"diagnosis":  "好氧段 DO 长期高于 3.2 mg/L，存在过曝气能耗浪费。",
		"actionPlan": "启用精确曝气控制，将好氧段 DO 设定值调整为 1.8 mg/L。",
	})
	if wProp.Code != http.StatusOK {
		t.Fatalf("创建建议单失败 status=%d body=%s", wProp.Code, wProp.Body.String())
	}
	var prop T43AiProposal
	t43AiTestDecode(t, wProp, &prop)

	// 硬门禁 1a：无知识切片依据提交审签 -> 400
	wSubNoEv := t43AiTestReq(rLi, http.MethodPost, fmt.Sprintf("/api/biz/t43-ai/proposals/%d/submit", prop.ID), map[string]any{
		"safetyConstraints": "好氧段 DO 不得低于 1.2 mg/L",
	})
	if wSubNoEv.Code != http.StatusBadRequest {
		t.Fatalf("无依据提交审签应返回 400，实际=%d body=%s", wSubNoEv.Code, wSubNoEv.Body.String())
	}

	// 硬门禁 1b：引用虚假切片 ID 提交审签 -> 400
	wSubFakeEv := t43AiTestReq(rLi, http.MethodPost, fmt.Sprintf("/api/biz/t43-ai/proposals/%d/submit", prop.ID), map[string]any{
		"evidenceChunkIds":  []uint{999999},
		"safetyConstraints": "好氧段 DO 不得低于 1.2 mg/L",
	})
	if wSubFakeEv.Code != http.StatusBadRequest {
		t.Fatalf("虚假切片 ID 提交审签应返回 400，实际=%d", wSubFakeEv.Code)
	}

	// 硬门禁 1c：有真实切片但安全约束为空 -> 400
	wSubNoSafe := t43AiTestReq(rLi, http.MethodPost, fmt.Sprintf("/api/biz/t43-ai/proposals/%d/submit", prop.ID), map[string]any{
		"evidenceChunkIds":  []uint{chunkID},
		"safetyConstraints": "   ",
	})
	if wSubNoSafe.Code != http.StatusBadRequest {
		t.Fatalf("无安全约束提交审签应返回 400，实际=%d", wSubNoSafe.Code)
	}

	// 跳步测试：draft 状态直接审批 -> 400
	wSkip := t43AiTestReq(rWang, http.MethodPost, fmt.Sprintf("/api/biz/t43-ai/proposals/%d/approve", prop.ID), map[string]any{})
	if wSkip.Code != http.StatusBadRequest {
		t.Fatalf("draft 状态跳过提交直接审批应返回 400，实际=%d", wSkip.Code)
	}

	// 合法提交审签 -> pending_review
	wSubOK := t43AiTestReq(rLi, http.MethodPost, fmt.Sprintf("/api/biz/t43-ai/proposals/%d/submit", prop.ID), map[string]any{
		"evidenceChunkIds":  []uint{chunkID},
		"safetyConstraints": "好氧段 DO 严禁低于 1.2 mg/L；2 小时后复核出水氨氮。",
	})
	if wSubOK.Code != http.StatusOK {
		t.Fatalf("合法提交审签应成功，实际=%d body=%s", wSubOK.Code, wSubOK.Body.String())
	}

	// 硬门禁 2a：同人审签（李明自己审自己拟制的单）-> 400
	wSelfApp := t43AiTestReq(rLi, http.MethodPost, fmt.Sprintf("/api/biz/t43-ai/proposals/%d/approve", prop.ID), map[string]any{
		"reviewNote": "自批自审",
	})
	if wSelfApp.Code != http.StatusBadRequest {
		t.Fatalf("同人审签放行应返回 400，实际=%d body=%s", wSelfApp.Code, wSelfApp.Body.String())
	}

	// 硬门禁 3：驳回意见为空 -> 400
	wRejEmpty := t43AiTestReq(rWang, http.MethodPost, fmt.Sprintf("/api/biz/t43-ai/proposals/%d/reject", prop.ID), map[string]any{
		"reviewNote": "",
	})
	if wRejEmpty.Code != http.StatusBadRequest {
		t.Fatalf("无意见驳回应返回 400，实际=%d", wRejEmpty.Code)
	}

	// 合法驳回后重新提交
	wRejOK := t43AiTestReq(rWang, http.MethodPost, fmt.Sprintf("/api/biz/t43-ai/proposals/%d/reject", prop.ID), map[string]any{
		"reviewNote": "请补充变频风机最低运行频率下限限制",
	})
	if wRejOK.Code != http.StatusOK {
		t.Fatalf("合法驳回应成功，实际=%d", wRejOK.Code)
	}
	wReSub := t43AiTestReq(rLi, http.MethodPost, fmt.Sprintf("/api/biz/t43-ai/proposals/%d/submit", prop.ID), map[string]any{
		"safetyConstraints": "好氧段 DO ≥ 1.2 mg/L，鼓风机频率 ≥ 32 Hz",
	})
	if wReSub.Code != http.StatusOK {
		t.Fatalf("驳回后重新提交失败 status=%d body=%s", wReSub.Code, wReSub.Body.String())
	}

	// 硬门禁 4 前置校验：pending_review 未审签前填报复盘 -> 400
	wEarlyFB := t43AiTestReq(rWang, http.MethodPost, fmt.Sprintf("/api/biz/t43-ai/proposals/%d/feedback", prop.ID), map[string]any{
		"outcomeRating": "effective",
		"actualEffect":  "提前尝试复盘",
		"promoteToKb":   true,
	})
	if wEarlyFB.Code != http.StatusBadRequest {
		t.Fatalf("未审签放行前复盘应返回 400，实际=%d", wEarlyFB.Code)
	}

	// 硬门禁 2b：异人（王工）审批放行 -> approved + 事务创建 WorkOrder(FromAI=true)
	wAppOK := t43AiTestReq(rWang, http.MethodPost, fmt.Sprintf("/api/biz/t43-ai/proposals/%d/approve", prop.ID), map[string]any{
		"reviewNote": "安全约束完备，同意按精准曝气策略执行",
		"assignee":   "运行一班",
	})
	if wAppOK.Code != http.StatusOK {
		t.Fatalf("异人审批放行应成功，实际=%d body=%s", wAppOK.Code, wAppOK.Body.String())
	}
	var appRes struct {
		Proposal  T43AiProposal   `json:"proposal"`
		WorkOrder model.WorkOrder `json:"workOrder"`
	}
	t43AiTestDecode(t, wAppOK, &appRes)
	if appRes.Proposal.Status != "approved" || appRes.Proposal.WorkOrderID == 0 || appRes.Proposal.WorkOrderCode == "" {
		t.Fatalf("审批后未回写工单关联：%+v", appRes.Proposal)
	}
	if !appRes.WorkOrder.FromAI || appRes.WorkOrder.Type != "工艺调整" || appRes.WorkOrder.Priority != 2 || appRes.WorkOrder.Status != "pending" {
		t.Fatalf("自动生成的 AI 工单字段不合规：%+v", appRes.WorkOrder)
	}

	// 防重复审批 -> 400
	wReApp := t43AiTestReq(rWang, http.MethodPost, fmt.Sprintf("/api/biz/t43-ai/proposals/%d/approve", prop.ID), map[string]any{})
	if wReApp.Code != http.StatusBadRequest {
		t.Fatalf("重复审批应返回 400，实际=%d", wReApp.Code)
	}

	// 硬门禁 4：对已放行建议单执行处置复盘并一键反哺案例库（事务写 AIKnowledge + T43AiRagDoc + T43AiRagChunk）
	var kbBefore, docBefore, chunkBefore int64
	db.Model(&AIKnowledge{}).Count(&kbBefore)
	db.Model(&T43AiRagDoc{}).Count(&docBefore)
	db.Model(&T43AiRagChunk{}).Count(&chunkBefore)

	wFB := t43AiTestReq(rWang, http.MethodPost, fmt.Sprintf("/api/biz/t43-ai/proposals/%d/feedback", prop.ID), map[string]any{
		"outcomeRating": "effective",
		"actualEffect":  "鼓风机精确曝气下调后好氧段 DO 稳定在 1.85 mg/L，吨水电耗下降 0.032 kWh/m³，出水氨氮维持 0.35 mg/L。",
		"paramDiffNote": "实际最低稳定频率为 34 Hz",
		"promoteToKb":   true,
	})
	if wFB.Code != http.StatusOK {
		t.Fatalf("处置复盘反哺失败 status=%d body=%s", wFB.Code, wFB.Body.String())
	}
	var fbRes struct {
		Feedback T43AiCaseFeedback `json:"feedback"`
		Proposal T43AiProposal     `json:"proposal"`
		RagDoc   *T43AiRagDoc      `json:"ragDoc"`
	}
	t43AiTestDecode(t, wFB, &fbRes)
	if fbRes.Proposal.Status != "executed" || fbRes.Proposal.FeedbackCaseID != fbRes.Feedback.ID {
		t.Fatalf("复盘后建议单状态或反馈ID未回写：%+v", fbRes.Proposal)
	}
	if !fbRes.Feedback.PromotedToKb || fbRes.Feedback.KnowledgeID == 0 || fbRes.Feedback.RagDocID == 0 {
		t.Fatalf("反哺案例库未记录 KnowledgeID/RagDocID：%+v", fbRes.Feedback)
	}

	var kbAfter, docAfter, chunkAfter int64
	db.Model(&AIKnowledge{}).Count(&kbAfter)
	db.Model(&T43AiRagDoc{}).Count(&docAfter)
	db.Model(&T43AiRagChunk{}).Count(&chunkAfter)
	if kbAfter != kbBefore+1 || docAfter != docBefore+1 || chunkAfter <= chunkBefore {
		t.Fatalf("反哺案例库未正确写入表：kb(%d->%d) doc(%d->%d) chunk(%d->%d)",
			kbBefore, kbAfter, docBefore, docAfter, chunkBefore, chunkAfter)
	}

	// 验证反哺的新案例切片立即可被 RAG 检索召回
	wSearchFB := t43AiTestReq(rLi, http.MethodPost, "/api/biz/t43-ai/rag/search", map[string]any{
		"query":    "吨水电耗下降 精确曝气 最低稳定频率",
		"category": "案例",
	})
	var srFB struct {
		Hits []T43AiSearchHit `json:"hits"`
	}
	t43AiTestDecode(t, wSearchFB, &srFB)
	if len(srFB.Hits) == 0 || srFB.Hits[0].DocID != fbRes.Feedback.RagDocID {
		t.Fatalf("反哺生成的新案例切片未能被 RAG 检索召回：%+v", srFB.Hits)
	}
}

func TestT43AiPlantPermissionScope(t *testing.T) {
	db, h := t43AiTestDB(t)
	org1 := model.Org{Base: model.Base{ID: 1}, Path: "/1/2/", Code: "P1", Name: "一厂", Type: "group"}
	org2 := model.Org{Base: model.Base{ID: 2}, Path: "/1/3/", Code: "P2", Name: "二厂", Type: "plant"}
	db.Create(&org1)
	db.Create(&org2)
	db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "一厂"})
	db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "二厂"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "p1mgr", Name: "一厂长", OrgID: 1})

	db.Create(&T43AiProposal{
		ProposalCode: "PROP-P2-01",
		PlantID:      2,
		Domain:       "供水调度",
		TargetType:   "dispatch_draft",
		Title:        "二厂供水加压泵站调度建议",
		Diagnosis:    "夜间管网压力偏高",
		ActionPlan:   "降频运行",
		Status:       "draft",
		ProposedBy:   "AI助手",
	})

	rP1 := t43AiTestRouter(h, 10, "group_mgr", "/1/2/", org1, []uint{1})

	// 跨厂新建 -> 403
	wCreateP2 := t43AiTestReq(rP1, http.MethodPost, "/api/biz/t43-ai/proposals", map[string]any{
		"plantId":    2,
		"domain":     "供水调度",
		"title":      "越权建单",
		"diagnosis":  "测试",
		"actionPlan": "测试",
	})
	if wCreateP2.Code != http.StatusForbidden {
		t.Fatalf("跨厂创建研判建议单应返回 403，实际=%d", wCreateP2.Code)
	}

	// 列表按权限隔离
	wList := t43AiTestReq(rP1, http.MethodGet, "/api/biz/t43-ai/proposals", nil)
	var listRes struct {
		List  []T43AiProposal `json:"list"`
		Total int64           `json:"total"`
	}
	t43AiTestDecode(t, wList, &listRes)
	if listRes.Total != 0 || len(listRes.List) != 0 {
		t.Fatalf("一厂管理员不应看到二厂建议单：total=%d", listRes.Total)
	}
}

func TestT43AiPolishDemoDataGuardAndIdempotency(t *testing.T) {
	// 1. nil DB 安全返回 nil
	if err := PolishT43AiCollabDemoData(nil); err != nil {
		t.Fatalf("nil db 应返回 nil，实际=%v", err)
	}

	// 2. 空库（无 plants 表）：绝不建表且静默返回 nil
	emptyDB, err := gorm.Open(sqlite.Open("file:t43_ai_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT43AiCollabDemoData(emptyDB); err != nil {
		t.Fatalf("空库执行 PolishT43AiCollabDemoData 应返回 nil，实际=%v", err)
	}
	for _, tbl := range []any{&T43AiRagDoc{}, &T43AiRagChunk{}, &T43AiProposal{}, &T43AiCaseFeedback{}} {
		if emptyDB.Migrator().HasTable(tbl) {
			t.Fatalf("空库守卫失效：无 plants 表时不应建表 %T", tbl)
		}
	}

	// 3. 有 plants 表但 0 行记录：绝不建表且静默返回 nil
	zeroDB, err := gorm.Open(sqlite.Open("file:t43_ai_zero?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := zeroDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT43AiCollabDemoData(zeroDB); err != nil {
		t.Fatalf("0行 plants 时应返回 nil，实际=%v", err)
	}
	for _, tbl := range []any{&T43AiRagDoc{}, &T43AiRagChunk{}, &T43AiProposal{}, &T43AiCaseFeedback{}} {
		if zeroDB.Migrator().HasTable(tbl) {
			t.Fatalf("空库守卫失效：plants 为空时不应建表 %T", tbl)
		}
	}

	// 4. 有真实 Plant 记录时写入演示数据且多次调用 100% 幂等
	seedDB, err := gorm.Open(sqlite.Open("file:t43_ai_seed?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := seedDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	seedDB.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "金湖污水处理厂", ShortName: "金湖厂"})
	seedDB.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "城西净水厂", ShortName: "城西厂"})

	if err := PolishT43AiCollabDemoData(seedDB); err != nil {
		t.Fatalf("首次写入演示数据失败：%v", err)
	}
	var d1, c1, p1, f1, kb1, wo1 int64
	seedDB.Model(&T43AiRagDoc{}).Count(&d1)
	seedDB.Model(&T43AiRagChunk{}).Count(&c1)
	seedDB.Model(&T43AiProposal{}).Count(&p1)
	seedDB.Model(&T43AiCaseFeedback{}).Count(&f1)
	seedDB.Model(&AIKnowledge{}).Count(&kb1)
	seedDB.Model(&model.WorkOrder{}).Where("from_ai = ?", true).Count(&wo1)
	if d1 < 3 || c1 < 3 || p1 != 3 || f1 != 1 || kb1 < 3 || wo1 != 1 {
		t.Fatalf("演示数据写入数量不符预期：doc=%d chunk=%d prop=%d fb=%d kb=%d wo=%d", d1, c1, p1, f1, kb1, wo1)
	}

	for i := 0; i < 2; i++ {
		if err := PolishT43AiCollabDemoData(seedDB); err != nil {
			t.Fatalf("第 %d 次重复执行 PolishT43AiCollabDemoData 失败：%v", i+2, err)
		}
	}
	var d2, c2, p2, f2, kb2, wo2 int64
	seedDB.Model(&T43AiRagDoc{}).Count(&d2)
	seedDB.Model(&T43AiRagChunk{}).Count(&c2)
	seedDB.Model(&T43AiProposal{}).Count(&p2)
	seedDB.Model(&T43AiCaseFeedback{}).Count(&f2)
	seedDB.Model(&AIKnowledge{}).Count(&kb2)
	seedDB.Model(&model.WorkOrder{}).Where("from_ai = ?", true).Count(&wo2)
	if d1 != d2 || c1 != c2 || p1 != p2 || f1 != f2 || kb1 != kb2 || wo1 != wo2 {
		t.Fatalf("PolishT43AiCollabDemoData 非幂等：before=(%d,%d,%d,%d,%d,%d) after=(%d,%d,%d,%d,%d,%d)",
			d1, c1, p1, f1, kb1, wo1, d2, c2, p2, f2, kb2, wo2)
	}
}
