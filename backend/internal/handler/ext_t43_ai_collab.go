package handler

// ============================================================================
// T43-03：AI 知识库 RAG 切片检索与研判建议人机审签反哺闭环
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t43-ai/*，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 所有接口仅使用 GET / POST / PUT，严禁 PATCH / DELETE；
//   - 文件内所有非导出符号均以 t43Ai 开头（registerT43AiCollab 除外），防止同包符号冲突；
//   - 导出 PolishT43AiCollabDemoData(db *gorm.DB) error 供幂等初始化与空库守卫校验。
// ============================================================================

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT43AiCollab(a) })
}

// ---------------------------------------------------------------- 数据模型（兼容 MySQL 8.0 与 SQLite）

// T43AiRagDoc RAG 知识库文档元信息
type T43AiRagDoc struct {
	model.Base
	DocCode     string `gorm:"size:48;uniqueIndex" json:"docCode"`
	KnowledgeID uint   `gorm:"index" json:"knowledgeId"`
	Title       string `gorm:"size:160" json:"title"`
	Category    string `gorm:"size:32;index" json:"category"` // 规程|手册|预案|标准|案例
	Version     string `gorm:"size:32" json:"version"`
	Source      string `gorm:"size:128" json:"source"`
	Content     string `gorm:"type:text" json:"content"`
	ChunkCount  int    `json:"chunkCount"`
	Status      string `gorm:"size:16;index" json:"status"` // indexed|archived
	CreatedBy   string `gorm:"size:64" json:"createdBy"`
}

func (T43AiRagDoc) TableName() string { return "t43_ai_rag_docs" }

// T43AiRagChunk 滑窗切片与词频索引
type T43AiRagChunk struct {
	model.Base
	DocID      uint   `gorm:"index" json:"docId"`
	ChunkCode  string `gorm:"size:64;uniqueIndex" json:"chunkCode"`
	SeqNo      int    `json:"seqNo"`
	DocTitle   string `gorm:"size:160" json:"docTitle"`
	Category   string `gorm:"size:32;index" json:"category"`
	Content    string `gorm:"type:text" json:"content"`
	TokenCount int    `json:"tokenCount"`
	TermsJson  string `gorm:"type:text" json:"termsJson"`
}

func (T43AiRagChunk) TableName() string { return "t43_ai_rag_chunks" }

// T43AiProposal AI 研判建议草稿与人机审签闭环单
type T43AiProposal struct {
	model.Base
	ProposalCode      string     `gorm:"size:48;uniqueIndex" json:"proposalCode"`
	PlantID           uint       `gorm:"index" json:"plantId"`
	Domain            string     `gorm:"size:32;index" json:"domain"`     // 供水调度|污水工艺|排水防汛|设备运维
	TargetType        string     `gorm:"size:24" json:"targetType"`       // work_order|dispatch_draft
	Title             string     `gorm:"size:160" json:"title"`
	Diagnosis         string     `gorm:"type:text" json:"diagnosis"`
	ActionPlan        string     `gorm:"type:text" json:"actionPlan"`
	SafetyConstraints string     `gorm:"size:512" json:"safetyConstraints"`
	EvidenceJson      string     `gorm:"type:text" json:"evidenceJson"`
	ConfidencePct     float64    `json:"confidencePct"`
	Status            string     `gorm:"size:24;index" json:"status"` // draft|pending_review|approved|rejected|executed
	ProposedBy        string     `gorm:"size:64" json:"proposedBy"`
	ReviewedBy        string     `gorm:"size:64" json:"reviewedBy"`
	ReviewedAt        *time.Time `json:"reviewedAt"`
	ReviewNote        string     `gorm:"size:512" json:"reviewNote"`
	WorkOrderID       uint       `gorm:"index" json:"workOrderId"`
	WorkOrderCode     string     `gorm:"size:32" json:"workOrderCode"`
	FeedbackCaseID    uint       `gorm:"index" json:"feedbackCaseId"`
}

func (T43AiProposal) TableName() string { return "t43_ai_proposals" }

// T43AiCaseFeedback 处置成效复盘与案例反哺记录
type T43AiCaseFeedback struct {
	model.Base
	FeedbackCode  string `gorm:"size:48;uniqueIndex" json:"feedbackCode"`
	ProposalID    uint   `gorm:"index" json:"proposalId"`
	PlantID       uint   `gorm:"index" json:"plantId"`
	OutcomeRating string `gorm:"size:16;index" json:"outcomeRating"` // effective|partial|ineffective
	ActualEffect  string `gorm:"type:text" json:"actualEffect"`
	ParamDiffNote string `gorm:"size:512" json:"paramDiffNote"`
	PromotedToKb  bool   `json:"promotedToKb"`
	KnowledgeID   uint   `gorm:"index" json:"knowledgeId"`
	RagDocID      uint   `gorm:"index" json:"ragDocId"`
	CreatedBy     string `gorm:"size:64" json:"createdBy"`
}

func (T43AiCaseFeedback) TableName() string { return "t43_ai_case_feedbacks" }

// T43AiEvidenceRef 研判建议单引用的知识切片结构
type T43AiEvidenceRef struct {
	ChunkID   uint    `json:"chunkId"`
	ChunkCode string  `json:"chunkCode"`
	DocID     uint    `json:"docId"`
	DocTitle  string  `json:"docTitle"`
	Category  string  `json:"category"`
	Snippet   string  `json:"snippet"`
	Score     float64 `json:"score,omitempty"`
}

// T43AiSearchHit RAG 检索命中返回条目
type T43AiSearchHit struct {
	ChunkID      uint     `json:"chunkId"`
	ChunkCode    string   `json:"chunkCode"`
	DocID        uint     `json:"docId"`
	DocTitle     string   `json:"docTitle"`
	Category     string   `json:"category"`
	SeqNo        int      `json:"seqNo"`
	Score        float64  `json:"score"`
	TokenCount   int      `json:"tokenCount"`
	Content      string   `json:"content"`
	MatchedTerms []string `json:"matchedTerms"`
}

// ---------------------------------------------------------------- 常量与基础辅助（全 t43Ai 前缀）

const (
	t43AiDefaultTargetRunes  = 260
	t43AiDefaultOverlapRunes = 40
)

var (
	t43AiSeq atomic.Int64

	t43AiDocCats = map[string]bool{
		"规程": true,
		"手册": true,
		"预案": true,
		"标准": true,
		"案例": true,
	}
	t43AiDocStatuses = map[string]bool{
		"indexed":  true,
		"archived": true,
	}
	t43AiDomains = map[string]bool{
		"供水调度": true,
		"污水工艺": true,
		"排水防汛": true,
		"设备运维": true,
	}
	t43AiTargetTypes = map[string]bool{
		"work_order":     true,
		"dispatch_draft": true,
	}
	t43AiProposalStatuses = map[string]bool{
		"draft":          true,
		"pending_review": true,
		"approved":       true,
		"rejected":       true,
		"executed":       true,
	}
	t43AiOutcomeRatings = map[string]bool{
		"effective":   true,
		"partial":     true,
		"ineffective": true,
	}
	t43AiQueryStopWords = []string{
		"请问", "一下", "怎么", "如何", "应该", "什么", "多少", "是否", "为什么",
		"哪些", "可以", "吗", "呢", "？", "?", "。", "，", "、",
	}
)

type t43AiUserErr struct{ msg string }

func (e t43AiUserErr) Error() string { return e.msg }

func t43AiBad(msg string) error { return t43AiUserErr{msg: msg} }

func t43AiErr(c *gin.Context, err error) {
	var ue t43AiUserErr
	if errors.As(err, &ue) {
		resp.Fail(c, http.StatusBadRequest, ue.Error())
		return
	}
	resp.Fail(c, http.StatusInternalServerError, "操作失败："+err.Error())
}

func t43AiID(c *gin.Context, param string) (uint, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(c.Param(param)))
	if err != nil || n <= 0 {
		resp.Fail(c, http.StatusBadRequest, "无效的记录编号")
		return 0, false
	}
	return uint(n), true
}

func t43AiBind(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return false
	}
	return true
}

func t43AiNextCode(prefix string) string {
	n := t43AiSeq.Add(1)
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n%10000)
}

func t43AiWoCode(proposalID uint) string {
	n := t43AiSeq.Add(1)
	return fmt.Sprintf("T43W%s%03d%02d", bizNow().Format("060102150405"), proposalID%1000, n%100)
}

func t43AiRound(v float64, digits int) float64 {
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}

func t43AiTruncRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	rs := []rune(s)
	if len(rs) <= maxRunes || maxRunes <= 0 {
		return s
	}
	return string(rs[:maxRunes]) + "…"
}

func t43AiCheckAuth(c *gin.Context) (*mw.Scope, *bizCtx, bool) {
	sc := mw.Get(c)
	b := bizGet(c)
	if sc == nil || sc.UserID == 0 || b == nil {
		resp.Fail(c, http.StatusUnauthorized, "未获取到有效登录态，请先登录")
		return nil, nil, false
	}
	return sc, b, true
}

func t43AiActor(c *gin.Context) string {
	b := bizGet(c)
	if b != nil {
		if s := strings.TrimSpace(b.User.Name); s != "" {
			return s
		}
		if s := strings.TrimSpace(b.User.Username); s != "" {
			return s
		}
	}
	if sc := mw.Get(c); sc != nil && sc.UserID > 0 {
		return fmt.Sprintf("用户#%d", sc.UserID)
	}
	return ""
}

func (h *H) t43AiCanPlant(c *gin.Context, pid uint) bool {
	if pid == 0 {
		return false
	}
	sc := mw.Get(c)
	if sc == nil {
		return false
	}
	if bizHasPlant(sc, pid) {
		return true
	}
	b := bizGet(c)
	if b == nil {
		return false
	}
	if b.admin() {
		return true
	}
	if b.Root.Type != "region" && b.Root.Type != "group" {
		return false
	}
	path := h.bizPlantOrgPath(pid)
	return path != "" && strings.HasPrefix(path, sc.RootPath)
}

func (h *H) t43AiAllowPlant(c *gin.Context, pid uint) bool {
	if h.t43AiCanPlant(c, pid) {
		return true
	}
	resp.Fail(c, http.StatusForbidden, "无权访问或操作该厂站数据")
	return false
}

func (h *H) t43AiVisiblePlants(c *gin.Context) []uint {
	seen := map[uint]bool{}
	var out []uint
	add := func(id uint) {
		if id == 0 || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	sc := mw.Get(c)
	if sc != nil {
		for _, id := range sc.PlantIDs {
			add(id)
		}
	}
	b := bizGet(c)
	if b != nil && (b.admin() || b.Root.Type == "region" || b.Root.Type == "group") {
		var extra []uint
		q := h.DB.Model(&model.Plant{})
		if !b.admin() && sc != nil && sc.RootPath != "" {
			q = q.Joins("JOIN orgs ON orgs.id = plants.org_id").Where("orgs.path LIKE ?", sc.RootPath+"%")
		}
		_ = q.Pluck("plants.id", &extra).Error
		for _, id := range extra {
			add(id)
		}
	}
	return out
}

func (h *H) t43AiResolvePlantID(c *gin.Context, reqPID uint) (uint, bool) {
	if reqPID > 0 {
		if !h.t43AiAllowPlant(c, reqPID) {
			return 0, false
		}
		return reqPID, true
	}
	vis := h.t43AiVisiblePlants(c)
	if len(vis) == 0 {
		resp.Fail(c, http.StatusBadRequest, "请指定有效的所属厂站")
		return 0, false
	}
	return vis[0], true
}

func (h *H) t43AiFilterPlant(c *gin.Context) (uint, bool, bool) {
	raw := strings.TrimSpace(c.Query("plantId"))
	if raw == "" {
		return 0, false, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		resp.Fail(c, http.StatusBadRequest, "厂站编号无效")
		return 0, false, false
	}
	if !h.t43AiAllowPlant(c, uint(n)) {
		return 0, false, false
	}
	return uint(n), true, true
}

func (h *H) t43AiScopePlantQuery(q *gorm.DB, c *gin.Context, pid uint, filtered bool) *gorm.DB {
	if filtered {
		return q.Where("plant_id = ?", pid)
	}
	b := bizGet(c)
	if b != nil && b.admin() {
		return q
	}
	vis := h.t43AiVisiblePlants(c)
	if len(vis) == 0 {
		return q.Where("1 = 0")
	}
	return q.Where("plant_id IN ?", vis)
}

// ---------------------------------------------------------------- RAG 滑窗切片与中文词频检索内核

// t43AiSplitChunks 自然段优先 + 字符滑窗切片，保证单切片不超过 targetRunes 且相邻切片保留 overlapRunes 重叠。
func t43AiSplitChunks(content string, targetRunes, overlapRunes int) []string {
	if targetRunes <= 40 {
		targetRunes = t43AiDefaultTargetRunes
	}
	if overlapRunes < 0 || overlapRunes >= targetRunes {
		overlapRunes = t43AiDefaultOverlapRunes
		if overlapRunes >= targetRunes {
			overlapRunes = targetRunes / 5
		}
	}
	norm := strings.ReplaceAll(strings.TrimSpace(content), "\r\n", "\n")
	if norm == "" {
		return nil
	}

	rawParas := strings.Split(norm, "\n")
	var paras []string
	for _, p := range rawParas {
		p = strings.TrimSpace(p)
		if p != "" {
			paras = append(paras, p)
		}
	}
	if len(paras) == 0 {
		return nil
	}

	// 将超长自然段先按句界尽量对齐的滑窗拆为可控片段
	var segments []string
	for _, p := range paras {
		rs := []rune(p)
		if len(rs) <= targetRunes {
			segments = append(segments, p)
			continue
		}
		step := targetRunes - overlapRunes
		if step < 20 {
			step = targetRunes / 2
		}
		for start := 0; start < len(rs); {
			end := start + targetRunes
			if end >= len(rs) {
				seg := strings.TrimSpace(string(rs[start:]))
				if seg != "" {
					segments = append(segments, seg)
				}
				break
			}
			// 在末尾 20% 窗口内优先寻找中文句末标点断点
			bestEnd := end
			minBreak := start + int(float64(targetRunes)*0.75)
			for idx := end; idx > minBreak; idx-- {
				ch := rs[idx-1]
				if ch == '。' || ch == '；' || ch == '！' || ch == '？' || ch == ';' {
					bestEnd = idx
					break
				}
			}
			seg := strings.TrimSpace(string(rs[start:bestEnd]))
			if seg != "" {
				segments = append(segments, seg)
			}
			nextStart := bestEnd - overlapRunes
			if nextStart <= start {
				nextStart = start + step
			}
			start = nextStart
		}
	}

	// 合并较短自然段并在跨段切分时保留少量上下文重叠
	var chunks []string
	buf := ""
	for _, seg := range segments {
		if buf == "" {
			buf = seg
			continue
		}
		if len([]rune(buf))+1+len([]rune(seg)) <= targetRunes {
			buf += "\n" + seg
			continue
		}
		chunks = append(chunks, buf)
		// 对非同段拆分的下一块追加前块末尾 overlapRunes 作为跨段上下文
		tail := t43AiTailOverlap(buf, overlapRunes)
		if tail != "" && !strings.HasPrefix(seg, tail) && len([]rune(tail))+1+len([]rune(seg)) <= targetRunes {
			buf = tail + "\n" + seg
		} else {
			buf = seg
		}
	}
	if strings.TrimSpace(buf) != "" {
		chunks = append(chunks, buf)
	}
	return chunks
}

func t43AiTailOverlap(text string, overlapRunes int) string {
	if overlapRunes <= 0 {
		return ""
	}
	rs := []rune(strings.TrimSpace(text))
	if len(rs) <= overlapRunes {
		return ""
	}
	return strings.TrimSpace(string(rs[len(rs)-overlapRunes:]))
}

// t43AiExtractTerms 提取中文二元/三元词元及英文/数字词频。
func t43AiExtractTerms(text string) (map[string]int, int) {
	terms := map[string]int{}
	total := 0
	rs := []rune(strings.ToLower(text))

	flushHan := func(run []rune) {
		n := len(run)
		if n == 0 {
			return
		}
		if n == 1 {
			k := string(run)
			terms[k]++
			total++
			return
		}
		for i := 0; i+1 < n; i++ {
			bg := string(run[i : i+2])
			terms[bg]++
			total++
		}
		for i := 0; i+2 < n; i++ {
			tg := string(run[i : i+3])
			terms[tg]++
			total++
		}
	}

	flushASCII := func(run []rune) {
		s := strings.Trim(string(run), "._-/")
		if len([]rune(s)) < 2 {
			return
		}
		terms[s]++
		total++
	}

	var hanBuf []rune
	var asciiBuf []rune
	for _, r := range rs {
		switch {
		case unicode.Is(unicode.Han, r):
			if len(asciiBuf) > 0 {
				flushASCII(asciiBuf)
				asciiBuf = asciiBuf[:0]
			}
			hanBuf = append(hanBuf, r)
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_':
			if len(hanBuf) > 0 {
				flushHan(hanBuf)
				hanBuf = hanBuf[:0]
			}
			asciiBuf = append(asciiBuf, r)
		default:
			if len(hanBuf) > 0 {
				flushHan(hanBuf)
				hanBuf = hanBuf[:0]
			}
			if len(asciiBuf) > 0 {
				flushASCII(asciiBuf)
				asciiBuf = asciiBuf[:0]
			}
		}
	}
	flushHan(hanBuf)
	flushASCII(asciiBuf)
	return terms, total
}

func t43AiCleanQuery(query string) string {
	q := strings.TrimSpace(query)
	for _, sw := range t43AiQueryStopWords {
		q = strings.ReplaceAll(q, sw, " ")
	}
	q = strings.TrimSpace(q)
	if q == "" {
		return strings.TrimSpace(query)
	}
	return q
}

func t43AiParseTermsJson(raw string, fallbackContent string) (map[string]int, int) {
	if strings.TrimSpace(raw) != "" {
		var m map[string]int
		if json.Unmarshal([]byte(raw), &m) == nil && len(m) > 0 {
			tot := 0
			for _, cnt := range m {
				tot += cnt
			}
			return m, tot
		}
	}
	return t43AiExtractTerms(fallbackContent)
}

// t43AiSearchChunks 对切片集合执行 BM25 + 标题加权召回排序。
func t43AiSearchChunks(chunks []T43AiRagChunk, query string, topK int) []T43AiSearchHit {
	if len(chunks) == 0 {
		return []T43AiSearchHit{}
	}
	if topK <= 0 {
		topK = 8
	}
	if topK > 50 {
		topK = 50
	}

	cleaned := t43AiCleanQuery(query)
	qTerms, _ := t43AiExtractTerms(cleaned)
	if len(qTerms) == 0 {
		qTerms, _ = t43AiExtractTerms(query)
	}
	if len(qTerms) == 0 {
		return []T43AiSearchHit{}
	}

	type parsedChunk struct {
		chunk T43AiRagChunk
		terms map[string]int
		dl    int
	}
	parsed := make([]parsedChunk, len(chunks))
	df := map[string]int{}
	totalDL := 0

	for i, ch := range chunks {
		tm, tot := t43AiParseTermsJson(ch.TermsJson, ch.Content)
		if ch.TokenCount > 0 {
			tot = ch.TokenCount
		}
		if tot <= 0 {
			tot = 1
		}
		parsed[i] = parsedChunk{chunk: ch, terms: tm, dl: tot}
		totalDL += tot
		for qt := range qTerms {
			if tm[qt] > 0 {
				df[qt]++
			}
		}
	}

	nDocs := float64(len(chunks))
	avgDL := float64(totalDL) / nDocs
	if avgDL < 1 {
		avgDL = 1
	}
	const k1 = 1.5
	const b = 0.75

	lowQuery := strings.ToLower(strings.TrimSpace(query))
	lowCleaned := strings.ToLower(cleaned)

	var hits []T43AiSearchHit
	for _, pc := range parsed {
		score := 0.0
		matchedMap := map[string]bool{}
		titleTerms, _ := t43AiExtractTerms(pc.chunk.DocTitle)
		lowTitle := strings.ToLower(pc.chunk.DocTitle)
		lowContent := strings.ToLower(pc.chunk.Content)

		for qt, qtf := range qTerms {
			tf := float64(pc.terms[qt])
			titleHit := titleTerms[qt] > 0
			if tf == 0 && !titleHit {
				continue
			}
			matchedMap[qt] = true
			dfVal := float64(df[qt])
			idf := math.Log(1.0 + (nDocs-dfVal+0.5)/(dfVal+0.5))
			if idf < 0.1 {
				idf = 0.1
			}
			if tf > 0 {
				denom := tf + k1*(1.0-b+b*(float64(pc.dl)/avgDL))
				score += idf * ((tf * (k1 + 1.0)) / denom) * math.Min(float64(qtf), 3.0)
			}
			if titleHit {
				score += idf * 1.8
			}
		}

		// 完整词组/子串命中加权
		if lowCleaned != "" && len([]rune(lowCleaned)) >= 2 {
			if strings.Contains(lowTitle, lowCleaned) {
				score += 3.0
			}
			if strings.Contains(lowContent, lowCleaned) {
				score += 2.2
			}
		} else if lowQuery != "" && len([]rune(lowQuery)) >= 2 {
			if strings.Contains(lowTitle, lowQuery) {
				score += 3.0
			}
			if strings.Contains(lowContent, lowQuery) {
				score += 2.2
			}
		}

		if score <= 0 {
			continue
		}
		matched := make([]string, 0, len(matchedMap))
		for t := range matchedMap {
			matched = append(matched, t)
		}
		sort.Strings(matched)

		hits = append(hits, T43AiSearchHit{
			ChunkID:      pc.chunk.ID,
			ChunkCode:    pc.chunk.ChunkCode,
			DocID:        pc.chunk.DocID,
			DocTitle:     pc.chunk.DocTitle,
			Category:     pc.chunk.Category,
			SeqNo:        pc.chunk.SeqNo,
			Score:        t43AiRound(score, 3),
			TokenCount:   pc.dl,
			Content:      pc.chunk.Content,
			MatchedTerms: matched,
		})
	}

	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].ChunkID < hits[j].ChunkID
	})
	if len(hits) > topK {
		hits = hits[:topK]
	}
	return hits
}

func t43AiSaveDocChunksTx(tx *gorm.DB, doc *T43AiRagDoc, targetRunes, overlapRunes int) ([]T43AiRagChunk, error) {
	if err := tx.Where("doc_id = ?", doc.ID).Delete(&T43AiRagChunk{}).Error; err != nil {
		return nil, err
	}
	parts := t43AiSplitChunks(doc.Content, targetRunes, overlapRunes)
	if len(parts) == 0 {
		return nil, t43AiBad("文档正文内容为空，无法完成切片")
	}
	chunks := make([]T43AiRagChunk, 0, len(parts))
	for i, part := range parts {
		terms, tokCnt := t43AiExtractTerms(part)
		tb, _ := json.Marshal(terms)
		ch := T43AiRagChunk{
			DocID:      doc.ID,
			ChunkCode:  fmt.Sprintf("%s-C%03d", doc.DocCode, i+1),
			SeqNo:      i + 1,
			DocTitle:   doc.Title,
			Category:   doc.Category,
			Content:    part,
			TokenCount: tokCnt,
			TermsJson:  string(tb),
		}
		chunks = append(chunks, ch)
	}
	if err := tx.Create(&chunks).Error; err != nil {
		return nil, err
	}
	doc.ChunkCount = len(chunks)
	if err := tx.Model(doc).Update("chunk_count", doc.ChunkCount).Error; err != nil {
		return nil, err
	}
	return chunks, nil
}

// t43AiSyncFromKnowledgeTx 幂等扫描 ai_knowledge 表并为尚未切片的知识文档切分入库。
func t43AiSyncFromKnowledgeTx(tx *gorm.DB, actor string) (int, int, error) {
	if !tx.Migrator().HasTable(&AIKnowledge{}) {
		return 0, 0, nil
	}
	var kbs []AIKnowledge
	if err := tx.Order("id ASC").Find(&kbs).Error; err != nil {
		return 0, 0, err
	}
	syncedDocs := 0
	createdChunks := 0
	for _, kb := range kbs {
		codePart := strings.TrimSpace(kb.Code)
		if codePart == "" {
			codePart = strconv.FormatUint(uint64(kb.ID), 10)
		}
		docCode := "KB-RAG-" + codePart
		if len([]rune(docCode)) > 48 {
			docCode = string([]rune(docCode)[:48])
		}
		var existing T43AiRagDoc
		if err := tx.Where("knowledge_id = ? OR doc_code = ?", kb.ID, docCode).Limit(1).Find(&existing).Error; err != nil {
			return 0, 0, err
		}
		if existing.ID > 0 {
			// 若文档已存在但尚未生成切片，则补齐切片
			var cnt int64
			if err := tx.Model(&T43AiRagChunk{}).Where("doc_id = ?", existing.ID).Count(&cnt).Error; err != nil {
				return 0, 0, err
			}
			if cnt == 0 && strings.TrimSpace(existing.Content) != "" {
				chs, err := t43AiSaveDocChunksTx(tx, &existing, t43AiDefaultTargetRunes, t43AiDefaultOverlapRunes)
				if err != nil {
					return 0, 0, err
				}
				syncedDocs++
				createdChunks += len(chs)
			}
			continue
		}
		cat := strings.TrimSpace(kb.Category)
		if !t43AiDocCats[cat] {
			cat = "规程"
		}
		content := strings.TrimSpace(kb.Content)
		if content == "" {
			continue
		}
		doc := T43AiRagDoc{
			DocCode:     docCode,
			KnowledgeID: kb.ID,
			Title:       t43AiTruncRunes(kb.Title, 150),
			Category:    cat,
			Version:     strings.TrimSpace(kb.Version),
			Source:      strings.TrimSpace(kb.Source),
			Content:     content,
			Status:      "indexed",
			CreatedBy:   actor,
		}
		if doc.Version == "" {
			doc.Version = "V1.0"
		}
		if doc.Source == "" {
			doc.Source = "平台知识库"
		}
		if err := tx.Create(&doc).Error; err != nil {
			return 0, 0, err
		}
		chs, err := t43AiSaveDocChunksTx(tx, &doc, t43AiDefaultTargetRunes, t43AiDefaultOverlapRunes)
		if err != nil {
			return 0, 0, err
		}
		syncedDocs++
		createdChunks += len(chs)
	}
	return syncedDocs, createdChunks, nil
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT43AiCollab(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T43AiRagDoc{},
			&T43AiRagChunk{},
			&T43AiProposal{},
			&T43AiCaseFeedback{},
		); err != nil {
			fmt.Println("t43-ai automigrate:", err)
		}
	}
	if a == nil {
		return
	}
	g := a.Group("/biz/t43-ai", h.bizAudit(), h.bizLoad(), bizMenuGuard("config"))
	needEdit := bizNeed("config.edit")

	bizR(g, http.MethodGet, "/overview", "AI知识协同总览", h.t43AiOverview)

	// Tab 1：RAG 文档切片与召回检索
	bizR(g, http.MethodGet, "/rag/docs", "RAG知识文档列表", h.t43AiRagDocList)
	bizR(g, http.MethodGet, "/rag/docs/:id/chunks", "RAG文档切片明细", h.t43AiRagDocChunks)
	bizR(g, http.MethodPost, "/rag/docs", "录入知识文档并切片", needEdit, h.t43AiRagDocCreate)
	bizR(g, http.MethodPut, "/rag/docs/:id", "更新知识文档与状态", needEdit, h.t43AiRagDocUpdate)
	bizR(g, http.MethodPost, "/rag/sync-kb", "同步既有制度至RAG切片", needEdit, h.t43AiRagSyncKb)
	bizR(g, http.MethodPost, "/rag/search", "RAG切片语义召回检索", needEdit, h.t43AiRagSearch)

	// Tab 2：AI 研判建议单人机审签
	bizR(g, http.MethodGet, "/proposals", "AI研判建议单列表", h.t43AiProposalList)
	bizR(g, http.MethodGet, "/proposals/:id", "AI研判建议单详情", h.t43AiProposalDetail)
	bizR(g, http.MethodPost, "/proposals", "新建AI研判建议单", needEdit, h.t43AiProposalCreate)
	bizR(g, http.MethodPut, "/proposals/:id", "编辑AI研判建议单", needEdit, h.t43AiProposalUpdate)
	bizR(g, http.MethodPost, "/proposals/:id/submit", "提交AI研判建议审签", needEdit, h.t43AiProposalSubmit)
	bizR(g, http.MethodPost, "/proposals/:id/approve", "异人审批放行AI研判建议", needEdit, h.t43AiProposalApprove)
	bizR(g, http.MethodPost, "/proposals/:id/reject", "驳回AI研判建议单", needEdit, h.t43AiProposalReject)

	// Tab 3：处置复盘与反哺案例库
	bizR(g, http.MethodGet, "/feedbacks", "AI处置复盘与反哺台账", h.t43AiFeedbackList)
	bizR(g, http.MethodPost, "/proposals/:id/feedback", "填报处置复盘并反哺案例库", needEdit, h.t43AiProposalFeedback)
}

// ---------------------------------------------------------------- 总览与统计

func (h *H) t43AiOverview(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	pid, filtered, ok := h.t43AiFilterPlant(c)
	if !ok {
		return
	}

	var docs []T43AiRagDoc
	h.DB.Model(&T43AiRagDoc{}).Where("status = ?", "indexed").Find(&docs)
	var chunksTotal int64
	h.DB.Model(&T43AiRagChunk{}).Count(&chunksTotal)

	catOrder := []string{"规程", "手册", "预案", "标准", "案例"}
	catDocs := map[string]int{}
	catChunks := map[string]int{}
	for _, d := range docs {
		catDocs[d.Category]++
		catChunks[d.Category] += d.ChunkCount
	}
	type catDistItem struct {
		Category   string `json:"category"`
		DocCount   int    `json:"docCount"`
		ChunkCount int    `json:"chunkCount"`
	}
	catDist := make([]catDistItem, 0, len(catOrder))
	for _, cat := range catOrder {
		catDist = append(catDist, catDistItem{
			Category:   cat,
			DocCount:   catDocs[cat],
			ChunkCount: catChunks[cat],
		})
	}

	var props []T43AiProposal
	h.t43AiScopePlantQuery(h.DB.Model(&T43AiProposal{}), c, pid, filtered).Find(&props)
	var pendingCnt, approvedCnt, rejectedCnt, executedCnt, woCnt int
	domainMap := map[string][2]int{}
	for _, p := range props {
		d := domainMap[p.Domain]
		d[0]++
		switch p.Status {
		case "pending_review":
			pendingCnt++
		case "approved":
			approvedCnt++
			d[1]++
		case "rejected":
			rejectedCnt++
		case "executed":
			executedCnt++
			d[1]++
		}
		if p.WorkOrderID > 0 {
			woCnt++
		}
		domainMap[p.Domain] = d
	}
	decided := approvedCnt + executedCnt + rejectedCnt
	adoptionRate := 0.0
	if decided > 0 {
		adoptionRate = t43AiRound(float64(approvedCnt+executedCnt)*100.0/float64(decided), 1)
	}
	type domainDistItem struct {
		Domain   string `json:"domain"`
		Total    int    `json:"total"`
		Approved int    `json:"approved"`
	}
	domainOrder := []string{"供水调度", "污水工艺", "排水防汛", "设备运维"}
	domainDist := make([]domainDistItem, 0, len(domainOrder))
	for _, dom := range domainOrder {
		d := domainMap[dom]
		domainDist = append(domainDist, domainDistItem{Domain: dom, Total: d[0], Approved: d[1]})
	}

	var fbs []T43AiCaseFeedback
	h.t43AiScopePlantQuery(h.DB.Model(&T43AiCaseFeedback{}), c, pid, filtered).Find(&fbs)
	var effCnt, partCnt, ineffCnt, promotedCnt int
	for _, fb := range fbs {
		switch fb.OutcomeRating {
		case "effective":
			effCnt++
		case "partial":
			partCnt++
		case "ineffective":
			ineffCnt++
		}
		if fb.PromotedToKb {
			promotedCnt++
		}
	}

	resp.OK(c, gin.H{
		"docCount":           len(docs),
		"chunkCount":         chunksTotal,
		"categoryDist":       catDist,
		"proposalTotal":      len(props),
		"pendingReviewCount": pendingCnt,
		"approvedCount":      approvedCnt,
		"rejectedCount":      rejectedCnt,
		"executedCount":      executedCnt,
		"workOrderCount":     woCnt,
		"adoptionRatePct":    adoptionRate,
		"domainDist":         domainDist,
		"feedbackTotal":      len(fbs),
		"promotedKbCount":    promotedCnt,
		"outcomeStats": gin.H{
			"effective":   effCnt,
			"partial":     partCnt,
			"ineffective": ineffCnt,
		},
	})
}

// ---------------------------------------------------------------- Tab 1：RAG 文档切片与召回检索

func (h *H) t43AiRagDocList(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	page, size := bizPageArgs(c)
	q := h.DB.Model(&T43AiRagDoc{})
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(doc_code LIKE ? OR title LIKE ? OR source LIKE ? OR content LIKE ?)", lk, lk, lk, lk)
	}
	var total int64
	q.Count(&total)
	var list []T43AiRagDoc
	q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&list)

	resp.OK(c, gin.H{"list": list, "total": total})
}

func (h *H) t43AiRagDocChunks(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	id, ok := t43AiID(c, "id")
	if !ok {
		return
	}
	var doc T43AiRagDoc
	if err := h.DB.Limit(1).Find(&doc, id).Error; err != nil {
		t43AiErr(c, err)
		return
	}
	if doc.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "RAG 知识文档不存在")
		return
	}
	var chunks []T43AiRagChunk
	h.DB.Where("doc_id = ?", doc.ID).Order("seq_no ASC, id ASC").Find(&chunks)
	resp.OK(c, gin.H{"doc": doc, "chunks": chunks})
}

func (h *H) t43AiRagDocCreate(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	var in struct {
		DocCode      string `json:"docCode"`
		Title        string `json:"title"`
		Category     string `json:"category"`
		Version      string `json:"version"`
		Source       string `json:"source"`
		Content      string `json:"content"`
		TargetRunes  int    `json:"targetRunes"`
		OverlapRunes int    `json:"overlapRunes"`
	}
	if !t43AiBind(c, &in) {
		return
	}
	title := strings.TrimSpace(in.Title)
	cat := strings.TrimSpace(in.Category)
	content := strings.TrimSpace(in.Content)
	if title == "" {
		resp.Fail(c, http.StatusBadRequest, "知识文档标题不能为空")
		return
	}
	if !t43AiDocCats[cat] {
		resp.Fail(c, http.StatusBadRequest, "知识分类无效，仅支持：规程、手册、预案、标准、案例")
		return
	}
	if content == "" {
		resp.Fail(c, http.StatusBadRequest, "知识文档正文不能为空")
		return
	}
	docCode := strings.TrimSpace(in.DocCode)
	if docCode == "" {
		docCode = t43AiNextCode("RAG")
	}
	ver := strings.TrimSpace(in.Version)
	if ver == "" {
		ver = "V1.0"
	}
	src := strings.TrimSpace(in.Source)
	if src == "" {
		src = "业务端知识录入"
	}
	actor := t43AiActor(c)

	var doc T43AiRagDoc
	var chunks []T43AiRagChunk
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		doc = T43AiRagDoc{
			DocCode:   t43AiTruncRunes(docCode, 48),
			Title:     t43AiTruncRunes(title, 155),
			Category:  cat,
			Version:   t43AiTruncRunes(ver, 30),
			Source:    t43AiTruncRunes(src, 120),
			Content:   content,
			Status:    "indexed",
			CreatedBy: actor,
		}
		if err := tx.Create(&doc).Error; err != nil {
			return err
		}
		var err error
		chunks, err = t43AiSaveDocChunksTx(tx, &doc, in.TargetRunes, in.OverlapRunes)
		return err
	})
	if err != nil {
		t43AiErr(c, err)
		return
	}
	resp.OK(c, gin.H{"doc": doc, "chunks": chunks})
}

func (h *H) t43AiRagDocUpdate(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	id, ok := t43AiID(c, "id")
	if !ok {
		return
	}
	var in struct {
		Title        *string `json:"title"`
		Category     *string `json:"category"`
		Version      *string `json:"version"`
		Source       *string `json:"source"`
		Content      *string `json:"content"`
		Status       *string `json:"status"`
		TargetRunes  int     `json:"targetRunes"`
		OverlapRunes int     `json:"overlapRunes"`
	}
	if !t43AiBind(c, &in) {
		return
	}

	var doc T43AiRagDoc
	if err := h.DB.Limit(1).Find(&doc, id).Error; err != nil {
		t43AiErr(c, err)
		return
	}
	if doc.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "RAG 知识文档不存在")
		return
	}

	rechunk := false
	if in.Title != nil {
		t := strings.TrimSpace(*in.Title)
		if t == "" {
			resp.Fail(c, http.StatusBadRequest, "知识文档标题不能为空")
			return
		}
		doc.Title = t43AiTruncRunes(t, 155)
		rechunk = true
	}
	if in.Category != nil {
		cat := strings.TrimSpace(*in.Category)
		if !t43AiDocCats[cat] {
			resp.Fail(c, http.StatusBadRequest, "知识分类无效")
			return
		}
		doc.Category = cat
		rechunk = true
	}
	if in.Version != nil {
		doc.Version = t43AiTruncRunes(strings.TrimSpace(*in.Version), 30)
	}
	if in.Source != nil {
		doc.Source = t43AiTruncRunes(strings.TrimSpace(*in.Source), 120)
	}
	if in.Status != nil {
		st := strings.TrimSpace(*in.Status)
		if !t43AiDocStatuses[st] {
			resp.Fail(c, http.StatusBadRequest, "文档状态仅支持 indexed 或 archived")
			return
		}
		doc.Status = st
	}
	if in.Content != nil {
		cnt := strings.TrimSpace(*in.Content)
		if cnt == "" {
			resp.Fail(c, http.StatusBadRequest, "知识文档正文不能为空")
			return
		}
		doc.Content = cnt
		rechunk = true
	}

	var chunks []T43AiRagChunk
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&doc).Error; err != nil {
			return err
		}
		if rechunk {
			var err error
			chunks, err = t43AiSaveDocChunksTx(tx, &doc, in.TargetRunes, in.OverlapRunes)
			return err
		}
		return tx.Where("doc_id = ?", doc.ID).Order("seq_no ASC, id ASC").Find(&chunks).Error
	})
	if err != nil {
		t43AiErr(c, err)
		return
	}
	resp.OK(c, gin.H{"doc": doc, "chunks": chunks})
}

func (h *H) t43AiRagSyncKb(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	actor := t43AiActor(c)
	var syncedDocs, createdChunks int
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var err error
		syncedDocs, createdChunks, err = t43AiSyncFromKnowledgeTx(tx, actor)
		return err
	})
	if err != nil {
		t43AiErr(c, err)
		return
	}
	var totalDocs, totalChunks int64
	h.DB.Model(&T43AiRagDoc{}).Count(&totalDocs)
	h.DB.Model(&T43AiRagChunk{}).Count(&totalChunks)
	resp.OK(c, gin.H{
		"syncedDocs":    syncedDocs,
		"createdChunks": createdChunks,
		"totalDocs":     totalDocs,
		"totalChunks":   totalChunks,
	})
}

func (h *H) t43AiRagSearch(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	var in struct {
		Query    string `json:"query"`
		Category string `json:"category"`
		TopK     int    `json:"topK"`
	}
	if !t43AiBind(c, &in) {
		return
	}
	q := strings.TrimSpace(in.Query)
	if q == "" {
		resp.Fail(c, http.StatusBadRequest, "检索关键词不能为空")
		return
	}
	cat := strings.TrimSpace(in.Category)
	if cat != "" && !t43AiDocCats[cat] {
		resp.Fail(c, http.StatusBadRequest, "检索分类无效")
		return
	}

	// 只在处于 indexed 状态的文档切片内检索
	var indexedDocIDs []uint
	docQ := h.DB.Model(&T43AiRagDoc{}).Where("status = ?", "indexed")
	if cat != "" {
		docQ = docQ.Where("category = ?", cat)
	}
	docQ.Pluck("id", &indexedDocIDs)
	if len(indexedDocIDs) == 0 {
		resp.OK(c, gin.H{"query": q, "hits": []T43AiSearchHit{}, "total": 0})
		return
	}

	var chunks []T43AiRagChunk
	h.DB.Where("doc_id IN ?", indexedDocIDs).Order("id ASC").Find(&chunks)
	hits := t43AiSearchChunks(chunks, q, in.TopK)
	resp.OK(c, gin.H{"query": q, "hits": hits, "total": len(hits)})
}

// ---------------------------------------------------------------- Tab 2：AI 研判建议单人机审签

func t43AiParseEvidenceJson(raw string) []T43AiEvidenceRef {
	if strings.TrimSpace(raw) == "" {
		return []T43AiEvidenceRef{}
	}
	var out []T43AiEvidenceRef
	if json.Unmarshal([]byte(raw), &out) != nil {
		return []T43AiEvidenceRef{}
	}
	return out
}

func (h *H) t43AiResolveEvidences(tx *gorm.DB, chunkIDs []uint, existing []T43AiEvidenceRef) ([]T43AiEvidenceRef, error) {
	scoreByID := map[uint]float64{}
	for _, ev := range existing {
		if ev.ChunkID > 0 && ev.Score > 0 {
			scoreByID[ev.ChunkID] = ev.Score
		}
	}
	seen := map[uint]bool{}
	var ids []uint
	for _, id := range chunkIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, t43AiBad("至少需引用 1 条知识库真实切片作为研判依据，禁止无依据提交审签")
	}
	var chunks []T43AiRagChunk
	if err := tx.Where("id IN ?", ids).Find(&chunks).Error; err != nil {
		return nil, err
	}
	byID := map[uint]T43AiRagChunk{}
	for _, ch := range chunks {
		byID[ch.ID] = ch
	}
	refs := make([]T43AiEvidenceRef, 0, len(ids))
	for _, id := range ids {
		ch, ok := byID[id]
		if !ok {
			return nil, t43AiBad(fmt.Sprintf("引用的知识切片 #%d 在数据库中不存在，禁止提交审签", id))
		}
		refs = append(refs, T43AiEvidenceRef{
			ChunkID:   ch.ID,
			ChunkCode: ch.ChunkCode,
			DocID:     ch.DocID,
			DocTitle:  ch.DocTitle,
			Category:  ch.Category,
			Snippet:   t43AiTruncRunes(ch.Content, 160),
			Score:     scoreByID[ch.ID],
		})
	}
	return refs, nil
}

func (h *H) t43AiProposalList(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	pid, filtered, ok := h.t43AiFilterPlant(c)
	if !ok {
		return
	}
	page, size := bizPageArgs(c)
	q := h.t43AiScopePlantQuery(h.DB.Model(&T43AiProposal{}), c, pid, filtered)
	if dom := strings.TrimSpace(c.Query("domain")); dom != "" {
		q = q.Where("domain = ?", dom)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(proposal_code LIKE ? OR title LIKE ? OR diagnosis LIKE ? OR work_order_code LIKE ?)", lk, lk, lk, lk)
	}
	var total int64
	q.Count(&total)
	var list []T43AiProposal
	q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&list)
	resp.OK(c, gin.H{"list": list, "total": total})
}

func (h *H) t43AiProposalDetail(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	id, ok := t43AiID(c, "id")
	if !ok {
		return
	}
	var row T43AiProposal
	if err := h.DB.Limit(1).Find(&row, id).Error; err != nil {
		t43AiErr(c, err)
		return
	}
	if row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "AI 研判建议单不存在")
		return
	}
	if !h.t43AiAllowPlant(c, row.PlantID) {
		return
	}
	var fbs []T43AiCaseFeedback
	h.DB.Where("proposal_id = ?", row.ID).Order("id DESC").Find(&fbs)
	resp.OK(c, gin.H{
		"proposal":  row,
		"evidences": t43AiParseEvidenceJson(row.EvidenceJson),
		"feedbacks": fbs,
	})
}

func (h *H) t43AiProposalCreate(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	var in struct {
		PlantID           uint               `json:"plantId"`
		Domain            string             `json:"domain"`
		TargetType        string             `json:"targetType"`
		Title             string             `json:"title"`
		Diagnosis         string             `json:"diagnosis"`
		ActionPlan        string             `json:"actionPlan"`
		SafetyConstraints string             `json:"safetyConstraints"`
		ConfidencePct     float64            `json:"confidencePct"`
		ProposedBy        string             `json:"proposedBy"`
		EvidenceChunkIds  []uint             `json:"evidenceChunkIds"`
		Evidences         []T43AiEvidenceRef `json:"evidences"`
	}
	if !t43AiBind(c, &in) {
		return
	}
	pid, ok := h.t43AiResolvePlantID(c, in.PlantID)
	if !ok {
		return
	}
	dom := strings.TrimSpace(in.Domain)
	if dom == "" {
		dom = "污水工艺"
	}
	if !t43AiDomains[dom] {
		resp.Fail(c, http.StatusBadRequest, "业务域无效，仅支持：供水调度、污水工艺、排水防汛、设备运维")
		return
	}
	tt := strings.TrimSpace(in.TargetType)
	if tt == "" {
		tt = "work_order"
	}
	if !t43AiTargetTypes[tt] {
		resp.Fail(c, http.StatusBadRequest, "落地目标类型无效，仅支持 work_order 或 dispatch_draft")
		return
	}
	title := strings.TrimSpace(in.Title)
	diag := strings.TrimSpace(in.Diagnosis)
	plan := strings.TrimSpace(in.ActionPlan)
	if title == "" || diag == "" || plan == "" {
		resp.Fail(c, http.StatusBadRequest, "建议标题、研判诊断与处置方案均不能为空")
		return
	}
	conf := in.ConfidencePct
	if conf <= 0 {
		conf = 88.0
	}
	if conf > 100 {
		conf = 100
	}
	proposer := strings.TrimSpace(in.ProposedBy)
	if proposer == "" {
		proposer = t43AiActor(c)
	}
	if proposer == "" {
		proposer = "AI智能研判助手"
	}

	var chunkIDs []uint
	for _, cid := range in.EvidenceChunkIds {
		if cid > 0 {
			chunkIDs = append(chunkIDs, cid)
		}
	}
	for _, ev := range in.Evidences {
		if ev.ChunkID > 0 {
			chunkIDs = append(chunkIDs, ev.ChunkID)
		}
	}

	evidenceJSON := "[]"
	if len(chunkIDs) > 0 {
		refs, err := h.t43AiResolveEvidences(h.DB, chunkIDs, in.Evidences)
		if err != nil {
			t43AiErr(c, err)
			return
		}
		b, _ := json.Marshal(refs)
		evidenceJSON = string(b)
	}

	row := T43AiProposal{
		ProposalCode:      t43AiNextCode("PROP"),
		PlantID:           pid,
		Domain:            dom,
		TargetType:        tt,
		Title:             t43AiTruncRunes(title, 155),
		Diagnosis:         diag,
		ActionPlan:        plan,
		SafetyConstraints: t43AiTruncRunes(strings.TrimSpace(in.SafetyConstraints), 500),
		EvidenceJson:      evidenceJSON,
		ConfidencePct:     t43AiRound(conf, 1),
		Status:            "draft",
		ProposedBy:        t43AiTruncRunes(proposer, 60),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		t43AiErr(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *H) t43AiProposalUpdate(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	id, ok := t43AiID(c, "id")
	if !ok {
		return
	}
	var in struct {
		Domain            *string            `json:"domain"`
		TargetType        *string            `json:"targetType"`
		Title             *string            `json:"title"`
		Diagnosis         *string            `json:"diagnosis"`
		ActionPlan        *string            `json:"actionPlan"`
		SafetyConstraints *string            `json:"safetyConstraints"`
		ConfidencePct     *float64           `json:"confidencePct"`
		EvidenceChunkIds  []uint             `json:"evidenceChunkIds"`
		Evidences         []T43AiEvidenceRef `json:"evidences"`
		HasEvidencePatch  bool               `json:"hasEvidencePatch"`
	}
	if !t43AiBind(c, &in) {
		return
	}

	var row T43AiProposal
	if err := h.DB.Limit(1).Find(&row, id).Error; err != nil {
		t43AiErr(c, err)
		return
	}
	if row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "AI 研判建议单不存在")
		return
	}
	if !h.t43AiAllowPlant(c, row.PlantID) {
		return
	}
	if row.Status != "draft" && row.Status != "rejected" {
		resp.Fail(c, http.StatusBadRequest, "仅草稿或已驳回状态的研判建议单允许编辑")
		return
	}

	if in.Domain != nil {
		d := strings.TrimSpace(*in.Domain)
		if !t43AiDomains[d] {
			resp.Fail(c, http.StatusBadRequest, "业务域无效")
			return
		}
		row.Domain = d
	}
	if in.TargetType != nil {
		tt := strings.TrimSpace(*in.TargetType)
		if !t43AiTargetTypes[tt] {
			resp.Fail(c, http.StatusBadRequest, "落地目标类型无效")
			return
		}
		row.TargetType = tt
	}
	if in.Title != nil {
		t := strings.TrimSpace(*in.Title)
		if t == "" {
			resp.Fail(c, http.StatusBadRequest, "建议标题不能为空")
			return
		}
		row.Title = t43AiTruncRunes(t, 155)
	}
	if in.Diagnosis != nil {
		d := strings.TrimSpace(*in.Diagnosis)
		if d == "" {
			resp.Fail(c, http.StatusBadRequest, "研判诊断不能为空")
			return
		}
		row.Diagnosis = d
	}
	if in.ActionPlan != nil {
		p := strings.TrimSpace(*in.ActionPlan)
		if p == "" {
			resp.Fail(c, http.StatusBadRequest, "处置方案不能为空")
			return
		}
		row.ActionPlan = p
	}
	if in.SafetyConstraints != nil {
		row.SafetyConstraints = t43AiTruncRunes(strings.TrimSpace(*in.SafetyConstraints), 500)
	}
	if in.ConfidencePct != nil && *in.ConfidencePct > 0 {
		conf := *in.ConfidencePct
		if conf > 100 {
			conf = 100
		}
		row.ConfidencePct = t43AiRound(conf, 1)
	}

	if in.HasEvidencePatch || in.EvidenceChunkIds != nil || len(in.Evidences) > 0 {
		var chunkIDs []uint
		for _, cid := range in.EvidenceChunkIds {
			if cid > 0 {
				chunkIDs = append(chunkIDs, cid)
			}
		}
		for _, ev := range in.Evidences {
			if ev.ChunkID > 0 {
				chunkIDs = append(chunkIDs, ev.ChunkID)
			}
		}
		if len(chunkIDs) == 0 {
			row.EvidenceJson = "[]"
		} else {
			refs, err := h.t43AiResolveEvidences(h.DB, chunkIDs, in.Evidences)
			if err != nil {
				t43AiErr(c, err)
				return
			}
			b, _ := json.Marshal(refs)
			row.EvidenceJson = string(b)
		}
	}

	if err := h.DB.Save(&row).Error; err != nil {
		t43AiErr(c, err)
		return
	}
	resp.OK(c, row)
}

// t43AiProposalSubmit 硬门禁 1：无知识库真实切片依据或无安全约束禁提交审签
func (h *H) t43AiProposalSubmit(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	id, ok := t43AiID(c, "id")
	if !ok {
		return
	}
	var in struct {
		SafetyConstraints *string `json:"safetyConstraints"`
		EvidenceChunkIds  []uint  `json:"evidenceChunkIds"`
	}
	// 允许空 body 提交
	if c.Request.ContentLength > 0 {
		if !t43AiBind(c, &in) {
			return
		}
	}

	var row T43AiProposal
	if err := h.DB.Limit(1).Find(&row, id).Error; err != nil {
		t43AiErr(c, err)
		return
	}
	if row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "AI 研判建议单不存在")
		return
	}
	if !h.t43AiAllowPlant(c, row.PlantID) {
		return
	}

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var cur T43AiProposal
		if err := tx.Limit(1).Find(&cur, id).Error; err != nil {
			return err
		}
		if cur.Status != "draft" && cur.Status != "rejected" {
			return t43AiBad("仅草稿（draft）或已驳回（rejected）状态的建议单允许提交审签")
		}

		safety := strings.TrimSpace(cur.SafetyConstraints)
		if in.SafetyConstraints != nil {
			safety = strings.TrimSpace(*in.SafetyConstraints)
		}
		if safety == "" {
			return t43AiBad("安全约束条件不能为空，禁止提交审签")
		}

		existingRefs := t43AiParseEvidenceJson(cur.EvidenceJson)
		var chunkIDs []uint
		if in.EvidenceChunkIds != nil {
			chunkIDs = in.EvidenceChunkIds
		} else {
			for _, ev := range existingRefs {
				if ev.ChunkID > 0 {
					chunkIDs = append(chunkIDs, ev.ChunkID)
				}
			}
		}

		refs, err := h.t43AiResolveEvidences(tx, chunkIDs, existingRefs)
		if err != nil {
			return err
		}
		evBytes, _ := json.Marshal(refs)

		res := tx.Model(&T43AiProposal{}).
			Where("id = ? AND status IN ?", cur.ID, []string{"draft", "rejected"}).
			Updates(map[string]any{
				"safety_constraints": t43AiTruncRunes(safety, 500),
				"evidence_json":      string(evBytes),
				"status":             "pending_review",
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return t43AiBad("建议单状态已变更，无法提交审签")
		}
		return nil
	})
	if err != nil {
		t43AiErr(c, err)
		return
	}
	h.DB.Limit(1).Find(&row, id)
	resp.OK(c, row)
}

// t43AiProposalApprove 硬门禁 2：非 pending_review 拦 400 + 严禁同人自审自批 + 事务内自动派发 WorkOrder(FromAI=true)
func (h *H) t43AiProposalApprove(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	id, ok := t43AiID(c, "id")
	if !ok {
		return
	}
	var in struct {
		ReviewNote string `json:"reviewNote"`
		Assignee   string `json:"assignee"`
	}
	if c.Request.ContentLength > 0 {
		if !t43AiBind(c, &in) {
			return
		}
	}

	var row T43AiProposal
	if err := h.DB.Limit(1).Find(&row, id).Error; err != nil {
		t43AiErr(c, err)
		return
	}
	if row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "AI 研判建议单不存在")
		return
	}
	if !h.t43AiAllowPlant(c, row.PlantID) {
		return
	}

	actor := t43AiActor(c)
	orgPath := h.bizPlantOrgPath(row.PlantID)
	var createdWO *model.WorkOrder

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var cur T43AiProposal
		if err := tx.Limit(1).Find(&cur, id).Error; err != nil {
			return err
		}
		if cur.Status != "pending_review" {
			return t43AiBad("仅待审签（pending_review）状态的建议单允许审批放行，禁止跳步或重复审批")
		}
		if actor != "" && actor == strings.TrimSpace(cur.ProposedBy) {
			return t43AiBad("严禁建议拟制人与审签放行人为同一人，请由其他授权人员复核签发")
		}
		if cur.WorkOrderID != 0 {
			return t43AiBad("该建议单已关联工单，禁止重复审批派单")
		}

		note := strings.TrimSpace(in.ReviewNote)
		if note == "" {
			note = "复核知识库依据及安全约束有效，同意放行执行"
		}
		now := bizNow()
		res := tx.Model(&T43AiProposal{}).
			Where("id = ? AND status = ?", cur.ID, "pending_review").
			Updates(map[string]any{
				"status":      "approved",
				"reviewed_by": t43AiTruncRunes(actor, 60),
				"reviewed_at": &now,
				"review_note": t43AiTruncRunes(note, 500),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return t43AiBad("建议单已被处理，禁止重复审批")
		}

		if cur.TargetType == "work_order" {
			due := now.Add(24 * time.Hour)
			assignee := strings.TrimSpace(in.Assignee)
			if assignee == "" {
				assignee = "工艺运行班组"
			}
			woContent := fmt.Sprintf("【AI研判单】%s（%s）\n【诊断结论】%s\n【处置方案】%s\n【安全约束】%s\n【审签放行】%s：%s",
				cur.ProposalCode, cur.Domain, cur.Diagnosis, cur.ActionPlan, cur.SafetyConstraints, actor, note)
			wo := model.WorkOrder{
				Code:     t43AiWoCode(cur.ID),
				PlantID:  cur.PlantID,
				OrgPath:  orgPath,
				Type:     "工艺调整",
				Title:    t43AiTruncRunes("AI研判放行 · "+cur.Title, 250),
				Content:  woContent,
				Priority: 2,
				Status:   "pending",
				Assignee: t43AiTruncRunes(assignee, 60),
				Creator:  t43AiTruncRunes(actor, 60),
				FromAI:   true,
				DueAt:    &due,
			}
			if err := tx.Create(&wo).Error; err != nil {
				return err
			}
			if err := tx.Model(&T43AiProposal{}).
				Where("id = ?", cur.ID).
				Updates(map[string]any{
					"work_order_id":   wo.ID,
					"work_order_code": wo.Code,
				}).Error; err != nil {
				return err
			}
			createdWO = &wo
		}
		return nil
	})
	if err != nil {
		t43AiErr(c, err)
		return
	}
	h.DB.Limit(1).Find(&row, id)
	resp.OK(c, gin.H{"proposal": row, "workOrder": createdWO})
}

// t43AiProposalReject 硬门禁 3：非 pending_review 或驳回意见为空返回 400
func (h *H) t43AiProposalReject(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	id, ok := t43AiID(c, "id")
	if !ok {
		return
	}
	var in struct {
		ReviewNote string `json:"reviewNote"`
	}
	if !t43AiBind(c, &in) {
		return
	}
	note := strings.TrimSpace(in.ReviewNote)
	if note == "" {
		resp.Fail(c, http.StatusBadRequest, "驳回建议单必须填写驳回意见（reviewNote）")
		return
	}

	var row T43AiProposal
	if err := h.DB.Limit(1).Find(&row, id).Error; err != nil {
		t43AiErr(c, err)
		return
	}
	if row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "AI 研判建议单不存在")
		return
	}
	if !h.t43AiAllowPlant(c, row.PlantID) {
		return
	}

	actor := t43AiActor(c)
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var cur T43AiProposal
		if err := tx.Limit(1).Find(&cur, id).Error; err != nil {
			return err
		}
		if cur.Status != "pending_review" {
			return t43AiBad("仅待审签（pending_review）状态的建议单允许驳回")
		}
		now := bizNow()
		res := tx.Model(&T43AiProposal{}).
			Where("id = ? AND status = ?", cur.ID, "pending_review").
			Updates(map[string]any{
				"status":      "rejected",
				"reviewed_by": t43AiTruncRunes(actor, 60),
				"reviewed_at": &now,
				"review_note": t43AiTruncRunes(note, 500),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return t43AiBad("建议单状态已变更，无法驳回")
		}
		return nil
	})
	if err != nil {
		t43AiErr(c, err)
		return
	}
	h.DB.Limit(1).Find(&row, id)
	resp.OK(c, row)
}

// ---------------------------------------------------------------- Tab 3：处置复盘与反哺案例库

func (h *H) t43AiFeedbackList(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	pid, filtered, ok := h.t43AiFilterPlant(c)
	if !ok {
		return
	}
	page, size := bizPageArgs(c)
	q := h.t43AiScopePlantQuery(h.DB.Model(&T43AiCaseFeedback{}), c, pid, filtered)
	if rating := strings.TrimSpace(c.Query("outcomeRating")); rating != "" {
		q = q.Where("outcome_rating = ?", rating)
	}
	if prom := strings.TrimSpace(c.Query("promotedToKb")); prom != "" {
		if prom == "1" || prom == "true" {
			q = q.Where("promoted_to_kb = ?", true)
		} else if prom == "0" || prom == "false" {
			q = q.Where("promoted_to_kb = ?", false)
		}
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(feedback_code LIKE ? OR actual_effect LIKE ? OR param_diff_note LIKE ?)", lk, lk, lk)
	}
	var total int64
	q.Count(&total)
	var list []T43AiCaseFeedback
	q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&list)

	propIDs := make([]uint, 0, len(list))
	for _, fb := range list {
		if fb.ProposalID > 0 {
			propIDs = append(propIDs, fb.ProposalID)
		}
	}
	propMap := map[uint]T43AiProposal{}
	if len(propIDs) > 0 {
		var props []T43AiProposal
		h.DB.Where("id IN ?", propIDs).Find(&props)
		for _, p := range props {
			propMap[p.ID] = p
		}
	}
	type fbRow struct {
		T43AiCaseFeedback
		ProposalCode  string `json:"proposalCode"`
		ProposalTitle string `json:"proposalTitle"`
		Domain        string `json:"domain"`
		WorkOrderCode string `json:"workOrderCode"`
	}
	rows := make([]fbRow, 0, len(list))
	for _, fb := range list {
		p := propMap[fb.ProposalID]
		rows = append(rows, fbRow{
			T43AiCaseFeedback: fb,
			ProposalCode:      p.ProposalCode,
			ProposalTitle:     p.Title,
			Domain:            p.Domain,
			WorkOrderCode:     p.WorkOrderCode,
		})
	}
	resp.OK(c, gin.H{"list": rows, "total": total})
}

// t43AiProposalFeedback 硬门禁 4：仅已审签（approved/executed）允许复盘；promoteToKb 时事务内回写 AIKnowledge + 新切片
func (h *H) t43AiProposalFeedback(c *gin.Context) {
	if _, _, ok := t43AiCheckAuth(c); !ok {
		return
	}
	id, ok := t43AiID(c, "id")
	if !ok {
		return
	}
	var in struct {
		OutcomeRating string `json:"outcomeRating"`
		ActualEffect  string `json:"actualEffect"`
		ParamDiffNote string `json:"paramDiffNote"`
		PromoteToKb   bool   `json:"promoteToKb"`
	}
	if !t43AiBind(c, &in) {
		return
	}
	rating := strings.TrimSpace(in.OutcomeRating)
	if !t43AiOutcomeRatings[rating] {
		resp.Fail(c, http.StatusBadRequest, "成效评级无效，仅支持 effective、partial 或 ineffective")
		return
	}
	actual := strings.TrimSpace(in.ActualEffect)
	if actual == "" {
		resp.Fail(c, http.StatusBadRequest, "实际处置成效说明不能为空")
		return
	}

	var row T43AiProposal
	if err := h.DB.Limit(1).Find(&row, id).Error; err != nil {
		t43AiErr(c, err)
		return
	}
	if row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "AI 研判建议单不存在")
		return
	}
	if !h.t43AiAllowPlant(c, row.PlantID) {
		return
	}

	actor := t43AiActor(c)
	var fb T43AiCaseFeedback
	var createdDoc *T43AiRagDoc

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var cur T43AiProposal
		if err := tx.Limit(1).Find(&cur, id).Error; err != nil {
			return err
		}
		if cur.Status != "approved" && cur.Status != "executed" {
			return t43AiBad("仅已审签放行（approved）或已执行（executed）的建议单允许开展处置复盘与反哺案例库")
		}

		diffNote := strings.TrimSpace(in.ParamDiffNote)
		ratingCN := map[string]string{
			"effective":   "显著有效",
			"partial":     "部分改善",
			"ineffective": "未达预期",
		}[rating]

		var kbID uint
		var ragDocID uint
		if in.PromoteToKb {
			caseTitle := t43AiTruncRunes("闭环案例："+cur.Title, 120)
			caseContent := fmt.Sprintf("【业务域】%s\n【问题研判】%s\n【核准方案】%s\n【安全约束】%s\n【成效评估】%s（%s）\n【参数偏差与修正】%s",
				cur.Domain, cur.Diagnosis, cur.ActionPlan, cur.SafetyConstraints, ratingCN, actual, diffNote)

			if tx.Migrator().HasTable(&AIKnowledge{}) {
				kb := AIKnowledge{
					Code:     t43AiTruncRunes(t43AiNextCode("KBAL"), 32),
					Title:    caseTitle,
					Category: "案例",
					Content:  caseContent,
					Source:   fmt.Sprintf("AI研判闭环反哺（%s）", cur.ProposalCode),
					Version:  "V1.0",
					Tags:     t43AiTruncRunes(cur.Domain+",闭环反哺,"+ratingCN, 120),
				}
				if err := tx.Create(&kb).Error; err != nil {
					return err
				}
				kbID = kb.ID
			}

			doc := T43AiRagDoc{
				DocCode:     t43AiNextCode("RAGFB"),
				KnowledgeID: kbID,
				Title:       caseTitle,
				Category:    "案例",
				Version:     "V1.0",
				Source:      fmt.Sprintf("AI研判闭环反哺（%s）", cur.ProposalCode),
				Content:     caseContent,
				Status:      "indexed",
				CreatedBy:   actor,
			}
			if err := tx.Create(&doc).Error; err != nil {
				return err
			}
			if _, err := t43AiSaveDocChunksTx(tx, &doc, t43AiDefaultTargetRunes, t43AiDefaultOverlapRunes); err != nil {
				return err
			}
			ragDocID = doc.ID
			createdDoc = &doc
		}

		fb = T43AiCaseFeedback{
			FeedbackCode:  t43AiNextCode("FB"),
			ProposalID:    cur.ID,
			PlantID:       cur.PlantID,
			OutcomeRating: rating,
			ActualEffect:  actual,
			ParamDiffNote: t43AiTruncRunes(diffNote, 500),
			PromotedToKb:  in.PromoteToKb,
			KnowledgeID:   kbID,
			RagDocID:      ragDocID,
			CreatedBy:     t43AiTruncRunes(actor, 60),
		}
		if err := tx.Create(&fb).Error; err != nil {
			return err
		}

		if err := tx.Model(&T43AiProposal{}).
			Where("id = ?", cur.ID).
			Updates(map[string]any{
				"status":           "executed",
				"feedback_case_id": fb.ID,
			}).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t43AiErr(c, err)
		return
	}
	h.DB.Limit(1).Find(&row, id)
	resp.OK(c, gin.H{
		"feedback": fb,
		"proposal": row,
		"ragDoc":   createdDoc,
	})
}

// ---------------------------------------------------------------- 演示数据校准（空库守卫 + 100% 幂等）

// PolishT43AiCollabDemoData 幂等写入 T43-03 AI 知识库切片、研判建议单及处置复盘反哺案例演示数据：
// - 空库守卫：若不存在 plants 表或 0 行记录，不执行建表并直接返回 nil；
// - 100% 幂等：按唯一业务编号校验存在性，重复执行不产生重复行。
func PolishT43AiCollabDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plantCount int64
	if err := db.Model(&model.Plant{}).Count(&plantCount).Error; err != nil || plantCount == 0 {
		return err
	}

	if err := db.AutoMigrate(
		&T43AiRagDoc{},
		&T43AiRagChunk{},
		&T43AiProposal{},
		&T43AiCaseFeedback{},
	); err != nil {
		return err
	}

	var plants []model.Plant
	if err := db.Order("id ASC").Limit(2).Find(&plants).Error; err != nil || len(plants) == 0 {
		return err
	}
	p1 := plants[0]
	p2 := p1
	if len(plants) > 1 {
		p2 = plants[1]
	}

	now := bizNow()
	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 若 ai_knowledge 表为空（或尚无该表），补入 2 篇水务基础规程/预案再同步切片
		if !tx.Migrator().HasTable(&AIKnowledge{}) {
			if err := tx.AutoMigrate(&AIKnowledge{}); err != nil {
				return err
			}
		}
		var kbCount int64
		if err := tx.Model(&AIKnowledge{}).Count(&kbCount).Error; err != nil {
			return err
		}
		if kbCount == 0 {
			baseKBs := []AIKnowledge{
				{
					Code:     "KB-T43-BASE-01",
					Title:    "污水处理厂生物池精确曝气与碳源协同调控规程",
					Category: "规程",
					Version:  "V3.5",
					Source:   "集团生产技术部《精细化运行规程》",
					Tags:     "DO,总氮,碳源,内回流",
					Content: "第一条 生物池好氧段溶解氧（DO）宜控制在 1.5～2.5 mg/L，缺氧段控制在 0.2～0.5 mg/L，厌氧段应≤0.2 mg/L。当出水总氮（TN）连续 2 小时达到排放限值 80%（即 8.0 mg/L）以上且缺氧段碳氮比不足时，应按每去除 1 mg/L 硝态氮投加 4～5 mg/L 乙酸钠（COD 当量）梯度上调碳源投加量 10%～20%。\n" +
						"第二条 同步将内回流比由 200% 提升至 250%～300%，延长缺氧反硝化停留时间，但严禁将好氧段 DO 降至 1.2 mg/L 以下，以免抑制硝化菌群活性导致氨氮反弹。调整后每 2 小时复核在线 TN/NH3 与化验室对比值，确认仪表零漂小于 5%。",
				},
				{
					Code:     "KB-T43-BASE-02",
					Title:    "磁悬浮/罗茨鼓风机振动异常分级应急处置预案",
					Category: "预案",
					Version:  "2026版",
					Source:   "集团《关键设备突发故障应急预案》",
					Tags:     "鼓风机,振动,轴承,倒机",
					Content: "第一条 鼓风机主轴承振动速度有效值正常控制区间为 ≤2.8 mm/s；2.8～4.5 mm/s 列为关注追踪区；≥4.5 mm/s 触发二级预警；≥7.1 mm/s 触发一级联锁停机保护。\n" +
						"第二条 发生轴承高频振动告警时，运行班组必须先启动备用鼓风机并完成并网供气切换，确认出口母管风压稳定在 58～65 kPa 后，再缓慢卸载故障机组至停机，严禁先停后启造成生物池断气缺氧。停机挂牌后由机修班开展轴承润滑脂检查与对中频谱复测。",
				},
			}
			for _, kb := range baseKBs {
				var ex AIKnowledge
				if err := tx.Where("code = ?", kb.Code).Limit(1).Find(&ex).Error; err != nil {
					return err
				}
				if ex.ID == 0 {
					item := kb
					if err := tx.Create(&item).Error; err != nil {
						return err
					}
				}
			}
		}

		// 2. 从 ai_knowledge 幂等同步 RAG 文档与切片
		if _, _, err := t43AiSyncFromKnowledgeTx(tx, "系统演示"); err != nil {
			return err
		}

		var chunks []T43AiRagChunk
		if err := tx.Order("id ASC").Limit(6).Find(&chunks).Error; err != nil {
			return err
		}
		makeEvJSON := func(indices ...int) string {
			var refs []T43AiEvidenceRef
			for _, idx := range indices {
				if idx >= 0 && idx < len(chunks) {
					ch := chunks[idx]
					refs = append(refs, T43AiEvidenceRef{
						ChunkID:   ch.ID,
						ChunkCode: ch.ChunkCode,
						DocID:     ch.DocID,
						DocTitle:  ch.DocTitle,
						Category:  ch.Category,
						Snippet:   t43AiTruncRunes(ch.Content, 140),
						Score:     t43AiRound(4.8-float64(len(refs))*0.4, 2),
					})
				}
			}
			b, _ := json.Marshal(refs)
			return string(b)
		}

		// 3. 幂等预置 3 条 AI 研判建议单（pending_review / approved+WorkOrder / executed+Feedback）
		// 3.1 待审签建议单（方便在前端直接演示异人审批放行与驳回）
		var prop1 T43AiProposal
		if err := tx.Where("proposal_code = ?", "T43-PROP-DEMO-01").Limit(1).Find(&prop1).Error; err != nil {
			return err
		}
		if prop1.ID == 0 {
			prop1 = T43AiProposal{
				ProposalCode:      "T43-PROP-DEMO-01",
				PlantID:           p1.ID,
				Domain:            "污水工艺",
				TargetType:        "work_order",
				Title:             "二期生物池出水总氮逼近 8.5 mg/L 碳源与内回流协同调控建议",
				Diagnosis:         "近 4 小时二期缺氧区碳氮比偏低叠加进水负荷抬升，出水 TN 呈缓升趋势至 8.6 mg/L（准IV类限值 10 mg/L），模型预测若不干预将在 6 小时后逼近预警红线。",
				ActionPlan:        "1. 将乙酸钠碳源投加泵频率上调 15%（折合增量约 12 mg/L COD 当量）；\n2. 将生物池内回流比由 200% 调至 250%；\n3. 安排化验员 2 小时后取样比对在线 TN 仪表。",
				SafetyConstraints: "严禁好氧段 DO 低于 1.2 mg/L；碳源单次上调幅度不得超过 25%，防止出水 COD 反弹超标；调参后 2 小时必须人工复核化验。",
				EvidenceJson:      makeEvJSON(0, 1),
				ConfidencePct:     92.5,
				Status:            "pending_review",
				ProposedBy:        "AI智能研判助手",
			}
			if err := tx.Create(&prop1).Error; err != nil {
				return err
			}
		}

		// 3.2 已审签放行建议单 + 真实 WorkOrder(FromAI=true)
		var prop2 T43AiProposal
		if err := tx.Where("proposal_code = ?", "T43-PROP-DEMO-02").Limit(1).Find(&prop2).Error; err != nil {
			return err
		}
		if prop2.ID == 0 {
			if !tx.Migrator().HasTable(&model.WorkOrder{}) {
				if err := tx.AutoMigrate(&model.WorkOrder{}); err != nil {
					return err
				}
			}
			var demoWO model.WorkOrder
			if err := tx.Where("code = ?", "T43AIWDEMO02").Limit(1).Find(&demoWO).Error; err != nil {
				return err
			}
			if demoWO.ID == 0 {
				due := now.Add(18 * time.Hour)
				demoWO = model.WorkOrder{
					Code:     "T43AIWDEMO02",
					PlantID:  p2.ID,
					Type:     "工艺调整",
					Title:    "AI研判放行 · 2#磁悬浮鼓风机轴承振动偏高倒机点检",
					Content:  "【AI研判单】T43-PROP-DEMO-02（设备运维）：先启备机稳压后再停2#鼓风机开展轴承润滑与对中复测。",
					Priority: 2,
					Status:   "pending",
					Assignee: "设备维修班",
					Creator:  "周工（值班长）",
					FromAI:   true,
					DueAt:    &due,
				}
				if err := tx.Create(&demoWO).Error; err != nil {
					return err
				}
			}
			revAt := now.Add(-6 * time.Hour)
			prop2 = T43AiProposal{
				ProposalCode:      "T43-PROP-DEMO-02",
				PlantID:           p2.ID,
				Domain:            "设备运维",
				TargetType:        "work_order",
				Title:             "2#鼓风机轴承振动升至 4.8 mm/s 倒机切换与点检建议",
				Diagnosis:         "2#鼓风机主轴承振动有效值在 12 小时内由 2.4 mm/s 攀升至 4.8 mm/s，达到预案二级预警阈值，频谱呈现早期润滑不良特征。",
				ActionPlan:        "1. 优先启动 3# 备用鼓风机并网供气，待风压稳定 60 kPa 后卸载停运 2# 机；\n2. 挂牌停机后补充高速润滑脂并复核转子对中偏差。",
				SafetyConstraints: "严禁先停故障机再启备机导致生物池曝气中断；倒机全过程好氧段 DO 维持 ≥1.5 mg/L。",
				EvidenceJson:      makeEvJSON(1, 2),
				ConfidencePct:     94.0,
				Status:            "approved",
				ProposedBy:        "AI智能研判助手",
				ReviewedBy:        "周工（值班长）",
				ReviewedAt:        &revAt,
				ReviewNote:        "已核对鼓风机预案倒机时序要求，准予放行并自动派单至设备维修班。",
				WorkOrderID:       demoWO.ID,
				WorkOrderCode:     demoWO.Code,
			}
			if err := tx.Create(&prop2).Error; err != nil {
				return err
			}
		}

		// 3.3 已执行并完成复盘反哺案例库的建议单 + 1 条复盘记录
		var prop3 T43AiProposal
		if err := tx.Where("proposal_code = ?", "T43-PROP-DEMO-03").Limit(1).Find(&prop3).Error; err != nil {
			return err
		}
		if prop3.ID == 0 {
			revAt := now.Add(-48 * time.Hour)
			prop3 = T43AiProposal{
				ProposalCode:      "T43-PROP-DEMO-03",
				PlantID:           p1.ID,
				Domain:            "污水工艺",
				TargetType:        "dispatch_draft",
				Title:             "低温期进水冲击下生物池外回流与碳源动态补偿方案",
				Diagnosis:         "水温降至 11.8℃ 叠加夜间进水氨氮短时冲击，反硝化速率下降约 18%，出水 TN 出现阶段性上浮至 8.9 mg/L。",
				ActionPlan:        "1. 碳源投加量提高 18% 并分段均衡投加；\n2. 外回流比由 65% 微调至 80%，维持生物池 MLSS 在 3800 mg/L。",
				SafetyConstraints: "二沉池泥位不得高于 1.2 m；出水 COD 实时监测超过 25 mg/L 立即回撤碳源投加。",
				EvidenceJson:      makeEvJSON(0),
				ConfidencePct:     90.2,
				Status:            "executed",
				ProposedBy:        "AI智能研判助手",
				ReviewedBy:        "陈总工",
				ReviewedAt:        &revAt,
				ReviewNote:        "低温反硝化补偿思路严谨，二沉池泥位红线明确，同意执行并跟踪复盘。",
			}
			if err := tx.Create(&prop3).Error; err != nil {
				return err
			}
		}

		// 4. 幂等写入 1 条处置成效复盘与反哺案例库记录
		var fb T43AiCaseFeedback
		if err := tx.Where("feedback_code = ?", "T43-FB-DEMO-01").Limit(1).Find(&fb).Error; err != nil {
			return err
		}
		if fb.ID == 0 {
			caseTitle := "闭环案例：低温期进水冲击下生物池碳源与外回流动态补偿"
			caseContent := "【业务域】污水工艺\n【问题研判】水温 11.8℃ 下反硝化速率下降导致出水 TN 升至 8.9 mg/L。\n【核准方案】碳源分段上调 18%，外回流比提至 80%。\n【成效评估】显著有效：执行 18 小时后出水 TN 稳定回落至 6.8 mg/L，出水 COD 维持在 18 mg/L 以下，未发生二沉池跑泥。"

			var kb AIKnowledge
			if err := tx.Where("code = ?", "KB-T43-FB-01").Limit(1).Find(&kb).Error; err != nil {
				return err
			}
			if kb.ID == 0 {
				kb = AIKnowledge{
					Code:     "KB-T43-FB-01",
					Title:    caseTitle,
					Category: "案例",
					Content:  caseContent,
					Source:   "AI研判闭环反哺（T43-PROP-DEMO-03）",
					Version:  "V1.0",
					Tags:     "污水工艺,低温,总氮,闭环反哺",
				}
				if err := tx.Create(&kb).Error; err != nil {
					return err
				}
			}

			var ragDoc T43AiRagDoc
			if err := tx.Where("doc_code = ?", "RAG-T43-FB-01").Limit(1).Find(&ragDoc).Error; err != nil {
				return err
			}
			if ragDoc.ID == 0 {
				ragDoc = T43AiRagDoc{
					DocCode:     "RAG-T43-FB-01",
					KnowledgeID: kb.ID,
					Title:       caseTitle,
					Category:    "案例",
					Version:     "V1.0",
					Source:      "AI研判闭环反哺（T43-PROP-DEMO-03）",
					Content:     caseContent,
					Status:      "indexed",
					CreatedBy:   "陈总工",
				}
				if err := tx.Create(&ragDoc).Error; err != nil {
					return err
				}
				if _, err := t43AiSaveDocChunksTx(tx, &ragDoc, t43AiDefaultTargetRunes, t43AiDefaultOverlapRunes); err != nil {
					return err
				}
			}

			fb = T43AiCaseFeedback{
				FeedbackCode:  "T43-FB-DEMO-01",
				ProposalID:    prop3.ID,
				PlantID:       prop3.PlantID,
				OutcomeRating: "effective",
				ActualEffect:  "方案执行 18 小时后出水 TN 由 8.9 mg/L 稳步降至 6.8 mg/L，吨水药剂成本仅微增 0.012 元，出水 COD 保持 17.5 mg/L。",
				ParamDiffNote: "实际碳源上调 16% 即满足反硝化需求，较 AI 初始建议的 18% 节约 2%，已反哺至冬季运行案例库。",
				PromotedToKb:  true,
				KnowledgeID:   kb.ID,
				RagDocID:      ragDoc.ID,
				CreatedBy:     "工艺班组复盘",
			}
			if err := tx.Create(&fb).Error; err != nil {
				return err
			}
			if prop3.FeedbackCaseID != fb.ID {
				if err := tx.Model(&T43AiProposal{}).Where("id = ?", prop3.ID).Update("feedback_case_id", fb.ID).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
