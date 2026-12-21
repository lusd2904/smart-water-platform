package knowledgebase

import (
	"errors"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
	"swplatform/internal/model"
)

const (
	docStatusPending   = "待审签"
	docStatusActive    = "已生效"
	docStatusRejected  = "已驳回"
	docStatusArchived  = "已归档"
	chunkStatusPending = "待审核"
	chunkStatusPub     = "已发布"
	chunkStatusLocked  = "已纠偏锁定"
	corrStatusPending  = "待核准"
	corrStatusLocked   = "已纠偏锁定"
	corrStatusRejected = "已驳回"
	auditStatusDraft   = "待定稿"
	auditStatusLocked  = "已锁定"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }

func invalid(msg string) error   { return requestError{code: 400, message: msg} }
func forbidden(msg string) error { return requestError{code: 403, message: msg} }
func conflict(msg string) error  { return requestError{code: 409, message: msg} }

// lockPlantAuditAnchor 在多实例数据库事务中按固定顺序锁定厂站锚点与待定稿月报，
// 确保 CreateCorrection 与 LockMonthAudit 串行化，避免跨实例并发绕过未闭环纠偏校验。
func lockPlantAuditAnchor(tx *gorm.DB, plantID uint) error {
	if tx.Migrator().HasTable(&model.Plant{}) {
		var plantAnchor []uint
		if err := tx.Model(&model.Plant{}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", plantID).
			Pluck("id", &plantAnchor).Error; err != nil {
			return err
		}
	}
	var draftAuditIDs []uint
	return httputil.ApplyPlantScope(tx.Model(&KbMonthAudit{}), "plant_id", []uint{plantID}).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("plant_id = ? AND status = ?", plantID, auditStatusDraft).
		Order("id ASC").
		Pluck("id", &draftAuditIDs).Error
}

var (
	writeMu       sync.Mutex
	periodMonthRe = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)
)

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func domainTagOK(tag string) bool {
	switch tag {
	case "供水", "污水", "排水", "水利", "安环":
		return true
	default:
		return false
	}
}

func sameActor(actorID, originID uint, actorName, originName string) bool {
	if actorID > 0 && originID > 0 && actorID == originID {
		return true
	}
	a := strings.TrimSpace(actorName)
	b := strings.TrimSpace(originName)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func validBizTime(t *time.Time) bool {
	if t == nil {
		return true
	}
	return !t.IsZero() && !t.After(time.Now().Add(time.Minute))
}

func validActionTime(at time.Time) bool {
	return !at.IsZero() && !at.After(time.Now().Add(time.Minute))
}

func isDuplicateErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate")
}

// CreateDocument 新增水务 AI 知识文档，初始状态固定为待审签。
func CreateDocument(db *gorm.DB, row *KbDocument) error {
	if db == nil || row == nil {
		return invalid("参数不能为空")
	}
	row.DocCode = strings.TrimSpace(row.DocCode)
	row.Title = strings.TrimSpace(row.Title)
	row.DomainTag = strings.TrimSpace(row.DomainTag)
	row.VersionTag = strings.TrimSpace(row.VersionTag)
	row.ContentHash = strings.TrimSpace(row.ContentHash)
	row.Author = strings.TrimSpace(row.Author)
	if row.PlantID == 0 || row.DocCode == "" || row.Title == "" || !domainTagOK(row.DomainTag) || row.VersionTag == "" || row.ContentHash == "" {
		return invalid("知识文档信息不完整或领域标签无效")
	}
	if row.Author == "" {
		return invalid("无法识别文档编制人")
	}
	row.ID = 0
	row.Status = docStatusPending
	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.ApprovedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	if err := db.Create(row).Error; err != nil {
		if isDuplicateErr(err) {
			return invalid("文档编号已存在")
		}
		return err
	}
	return nil
}

// ApproveDocument 异人双签审签文档生效，条件更新并校验 RowsAffected == 1。
func ApproveDocument(db *gorm.DB, id uint, plantIDs []uint, reviewer string, actorID uint, at time.Time) error {
	if db == nil || id == 0 {
		return invalid("文档编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" {
		return invalid("无法识别当前审签人")
	}
	if !validActionTime(at) {
		return invalid("审签时间不得晚于当前时间")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var doc KbDocument
		if err := httputil.ApplyPlantScope(tx.Model(&KbDocument{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&doc, "id = ?", id).Error; err != nil {
			return err
		}
		if doc.Status != docStatusPending {
			return invalid("仅待审签文档可执行审签生效")
		}
		if sameActor(actorID, doc.AuthorUserID, reviewer, doc.Author) {
			return invalid("审签人与文档编制人必须为不同人员")
		}
		res := httputil.ApplyPlantScope(tx.Model(&KbDocument{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", doc.ID, doc.PlantID, docStatusPending).
			Updates(map[string]any{
				"status":           docStatusActive,
				"reviewer":         reviewer,
				"reviewer_user_id": actorID,
				"approved_at":      at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("文档状态已变化，无法重复审签")
		}
		return nil
	})
}

// CreateChunk 新增 RAG 切片：仅已生效文档允许切片，且严格门禁长度与重叠率。
func CreateChunk(db *gorm.DB, row *KbChunk) error {
	if db == nil || row == nil {
		return invalid("参数不能为空")
	}
	row.ChunkCode = strings.TrimSpace(row.ChunkCode)
	row.Content = strings.TrimSpace(row.Content)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.PlantID == 0 || row.DocID == 0 || row.ChunkCode == "" || row.SeqNo <= 0 || row.Content == "" {
		return invalid("RAG 切片信息不完整")
	}
	if row.Creator == "" {
		return invalid("无法识别切片创建人")
	}
	// 严禁信任客户端传入的 charLen，始终以正文真实字符数（Unicode rune）为准。
	row.CharLen = utf8.RuneCountInString(row.Content)
	if row.CharLen < 50 || row.CharLen > 2000 {
		return invalid("切片正文真实字符长度须在 50 至 2000 之间")
	}
	if !finite(row.OverlapPct) || row.OverlapPct < 0 || row.OverlapPct > 30 {
		return invalid("切片重叠率须在 0% 至 30% 之间")
	}
	row.ID = 0
	row.Status = chunkStatusPending
	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.PublishedAt = nil
	row.LockedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var doc KbDocument
		if err := httputil.ApplyPlantScope(tx.Model(&KbDocument{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&doc, "id = ? AND plant_id = ?", row.DocID, row.PlantID).Error; err != nil {
			return err
		}
		if doc.Status != docStatusActive {
			return invalid("仅已生效的知识文档允许创建 RAG 切片")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return invalid("切片编号已存在")
			}
			return err
		}
		return nil
	})
}

// PublishChunk 异人审核发布 RAG 切片，条件更新并校验 RowsAffected == 1。
func PublishChunk(db *gorm.DB, id uint, plantIDs []uint, reviewer string, actorID uint, at time.Time) error {
	if db == nil || id == 0 {
		return invalid("切片编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" {
		return invalid("无法识别当前审核人")
	}
	if !validActionTime(at) {
		return invalid("发布时间不得晚于当前时间")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var chunk KbChunk
		if err := httputil.ApplyPlantScope(tx.Model(&KbChunk{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&chunk, "id = ?", id).Error; err != nil {
			return err
		}
		if chunk.Status != chunkStatusPending {
			return invalid("仅待审核切片允许审核发布")
		}
		if sameActor(actorID, chunk.CreatorUserID, reviewer, chunk.Creator) {
			return invalid("审核发布人与切片创建人必须为不同人员")
		}
		var doc KbDocument
		if err := httputil.ApplyPlantScope(tx.Model(&KbDocument{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&doc, "id = ? AND plant_id = ?", chunk.DocID, chunk.PlantID).Error; err != nil {
			return err
		}
		if doc.Status != docStatusActive {
			return invalid("关联知识文档未生效，禁止发布切片")
		}
		res := httputil.ApplyPlantScope(tx.Model(&KbChunk{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", chunk.ID, chunk.PlantID, chunkStatusPending).
			Updates(map[string]any{
				"status":           chunkStatusPub,
				"reviewer":         reviewer,
				"reviewer_user_id": actorID,
				"published_at":     at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("切片状态已变化，无法重复发布")
		}
		return nil
	})
}

// CreateCorrection 登记 AI 幻觉纠偏单，校验同厂站切片且拦截未来上报时间戳。
func CreateCorrection(db *gorm.DB, row *KbCorrection) error {
	if db == nil || row == nil {
		return invalid("参数不能为空")
	}
	row.CorrectionNo = strings.TrimSpace(row.CorrectionNo)
	row.HallucinationDesc = strings.TrimSpace(row.HallucinationDesc)
	row.FixedText = strings.TrimSpace(row.FixedText)
	row.Reporter = strings.TrimSpace(row.Reporter)
	if row.PlantID == 0 || row.ChunkID == 0 || row.CorrectionNo == "" || row.HallucinationDesc == "" || row.FixedText == "" {
		return invalid("幻觉纠偏单信息不完整")
	}
	if row.Reporter == "" {
		return invalid("无法识别幻觉上报人")
	}
	if !validBizTime(row.ReportedAt) {
		return invalid("上报时间不得晚于当前时间")
	}
	if row.ReportedAt == nil {
		now := time.Now()
		row.ReportedAt = &now
	}
	row.ID = 0
	row.Status = corrStatusPending
	row.Reviewer = ""
	row.ReviewerUserID = 0
	row.ResolvedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := lockPlantAuditAnchor(tx, row.PlantID); err != nil {
			return err
		}
		var chunk KbChunk
		if err := httputil.ApplyPlantScope(tx.Model(&KbChunk{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&chunk, "id = ? AND plant_id = ?", row.ChunkID, row.PlantID).Error; err != nil {
			return err
		}
		if chunk.Status == chunkStatusLocked {
			return invalid("关联切片已处于纠偏锁定状态，请勿重复提交")
		}
		var pendingIDs []uint
		if err := httputil.ApplyPlantScope(tx.Model(&KbCorrection{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND chunk_id = ? AND status = ?", row.PlantID, row.ChunkID, corrStatusPending).
			Order("id ASC").
			Pluck("id", &pendingIDs).Error; err != nil {
			return err
		}
		if len(pendingIDs) > 0 {
			return conflict("该切片已存在待核准的幻觉纠偏单，请勿重复提交")
		}
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return conflict("纠偏单号已存在")
			}
			return err
		}
		return nil
	})
}

// ApproveCorrection 异人核准幻觉纠偏单，事务内原子将纠偏单与关联错误切片一并置为已纠偏锁定，
// 同时归并关闭同切片其余遗留待核准纠偏单，避免月度定稿永久死锁。
func ApproveCorrection(db *gorm.DB, id uint, plantIDs []uint, reviewer string, actorID uint, at time.Time) error {
	if db == nil || id == 0 {
		return invalid("纠偏单编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "" {
		return invalid("无法识别当前核准人")
	}
	if !validActionTime(at) {
		return invalid("核准时间不得晚于当前时间")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	var corrRef KbCorrection
	if err := httputil.ApplyPlantScope(db.Model(&KbCorrection{}), "plant_id", plantIDs).
		First(&corrRef, "id = ?", id).Error; err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var chunk KbChunk
		if err := httputil.ApplyPlantScope(tx.Model(&KbChunk{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&chunk, "id = ? AND plant_id = ?", corrRef.ChunkID, corrRef.PlantID).Error; err != nil {
			return err
		}
		var corr KbCorrection
		if err := httputil.ApplyPlantScope(tx.Model(&KbCorrection{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&corr, "id = ? AND plant_id = ?", corrRef.ID, corrRef.PlantID).Error; err != nil {
			return err
		}
		if corr.Status != corrStatusPending {
			return invalid("仅待核准纠偏单可执行核准锁定")
		}
		if sameActor(actorID, corr.ReporterUserID, reviewer, corr.Reporter) {
			return invalid("核准人与幻觉上报人必须为不同人员")
		}
		if chunk.Status == chunkStatusLocked {
			return invalid("关联切片已纠偏锁定，无法重复锁定")
		}
		resCorr := httputil.ApplyPlantScope(tx.Model(&KbCorrection{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", corr.ID, corr.PlantID, corrStatusPending).
			Updates(map[string]any{
				"status":           corrStatusLocked,
				"reviewer":         reviewer,
				"reviewer_user_id": actorID,
				"resolved_at":      at,
			})
		if resCorr.Error != nil {
			return resCorr.Error
		}
		if resCorr.RowsAffected != 1 {
			return invalid("纠偏单状态已变化，无法重复核准")
		}
		resChunk := httputil.ApplyPlantScope(tx.Model(&KbChunk{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status <> ?", chunk.ID, corr.PlantID, chunkStatusLocked).
			Updates(map[string]any{
				"status":    chunkStatusLocked,
				"locked_at": at,
			})
		if resChunk.Error != nil {
			return resChunk.Error
		}
		if resChunk.RowsAffected != 1 {
			return invalid("关联切片状态已变化，原子锁定失败")
		}
		// 原子归并关闭同切片其余遗留待核准纠偏单，复用 corrStatusRejected 使状态机闭环。
		resSiblings := httputil.ApplyPlantScope(tx.Model(&KbCorrection{}), "plant_id", plantIDs).
			Where("plant_id = ? AND chunk_id = ? AND id <> ? AND status = ?", corr.PlantID, corr.ChunkID, corr.ID, corrStatusPending).
			Updates(map[string]any{
				"status":           corrStatusRejected,
				"reviewer":         reviewer,
				"reviewer_user_id": actorID,
				"resolved_at":      at,
			})
		if resSiblings.Error != nil {
			return resSiblings.Error
		}
		return nil
	})
}

func countPlantMetrics(tx *gorm.DB, plantID uint) (docCount, pubChunkCount, openCorrCount int, err error) {
	var docs, chunks, corrs int64
	if err = httputil.ApplyPlantScope(tx.Model(&KbDocument{}), "plant_id", []uint{plantID}).
		Where("plant_id = ?", plantID).Count(&docs).Error; err != nil {
		return 0, 0, 0, err
	}
	if err = httputil.ApplyPlantScope(tx.Model(&KbChunk{}), "plant_id", []uint{plantID}).
		Where("plant_id = ? AND status = ?", plantID, chunkStatusPub).Count(&chunks).Error; err != nil {
		return 0, 0, 0, err
	}
	if err = httputil.ApplyPlantScope(tx.Model(&KbCorrection{}), "plant_id", []uint{plantID}).
		Where("plant_id = ? AND status = ?", plantID, corrStatusPending).Count(&corrs).Error; err != nil {
		return 0, 0, 0, err
	}
	return int(docs), int(chunks), int(corrs), nil
}

// CreateMonthAudit 生成知识库月度合规抽检草稿，统计指标由服务端实时聚合。
func CreateMonthAudit(db *gorm.DB, row *KbMonthAudit) error {
	if db == nil || row == nil {
		return invalid("参数不能为空")
	}
	row.PeriodMonth = strings.TrimSpace(row.PeriodMonth)
	row.Creator = strings.TrimSpace(row.Creator)
	if row.PlantID == 0 || !periodMonthRe.MatchString(row.PeriodMonth) {
		return invalid("厂站或抽检月份（YYYY-MM）无效")
	}
	if row.Creator == "" {
		return invalid("无法识别月报发起人")
	}
	row.ID = 0
	row.Status = auditStatusDraft
	row.Approver = ""
	row.ApproverUserID = 0
	row.LockedAt = nil

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		docs, chunks, corrs, err := countPlantMetrics(tx, row.PlantID)
		if err != nil {
			return err
		}
		row.DocCount = docs
		row.PublishedChunkCount = chunks
		row.OpenCorrectionCount = corrs
		if err := tx.Create(row).Error; err != nil {
			if isDuplicateErr(err) {
				return invalid("该厂站此月份合规抽检记录已存在")
			}
			return err
		}
		return nil
	})
}

// LockMonthAudit 异人审批定稿锁定月度抽检；若同厂站仍存在待核准纠偏单则拒绝锁定。
func LockMonthAudit(db *gorm.DB, id uint, plantIDs []uint, approver string, actorID uint, at time.Time) error {
	if db == nil || id == 0 {
		return invalid("抽检记录编号无效")
	}
	if len(plantIDs) == 0 {
		return forbidden("无权访问该厂站数据")
	}
	approver = strings.TrimSpace(approver)
	if approver == "" {
		return invalid("无法识别当前定稿审批人")
	}
	if !validActionTime(at) {
		return invalid("锁定时间不得晚于当前时间")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	var auditRef KbMonthAudit
	if err := httputil.ApplyPlantScope(db.Model(&KbMonthAudit{}), "plant_id", plantIDs).
		First(&auditRef, "id = ?", id).Error; err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := lockPlantAuditAnchor(tx, auditRef.PlantID); err != nil {
			return err
		}
		var audit KbMonthAudit
		if err := httputil.ApplyPlantScope(tx.Model(&KbMonthAudit{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&audit, "id = ? AND plant_id = ?", auditRef.ID, auditRef.PlantID).Error; err != nil {
			return err
		}
		if audit.Status != auditStatusDraft {
			return invalid("仅待定稿月度抽检允许锁定")
		}
		if sameActor(actorID, audit.CreatorUserID, approver, audit.Creator) {
			return invalid("定稿审批人与抽检发起人必须为不同人员")
		}
		// 当前读校验无待核准纠偏单，防止 MySQL RR 快照读遗漏已提交纠偏单。
		var openCorrIDs []uint
		if err := httputil.ApplyPlantScope(tx.Model(&KbCorrection{}), "plant_id", []uint{audit.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("plant_id = ? AND status = ?", audit.PlantID, corrStatusPending).
			Order("id ASC").
			Pluck("id", &openCorrIDs).Error; err != nil {
			return err
		}
		if len(openCorrIDs) > 0 {
			return invalid("同厂站仍存在待核准幻觉纠偏单，禁止锁定月度抽检")
		}
		docs, chunks, openCorrs, err := countPlantMetrics(tx, audit.PlantID)
		if err != nil {
			return err
		}
		if openCorrs > 0 {
			return invalid("同厂站仍存在待核准幻觉纠偏单，禁止锁定月度抽检")
		}
		res := httputil.ApplyPlantScope(tx.Model(&KbMonthAudit{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", audit.ID, audit.PlantID, auditStatusDraft).
			Updates(map[string]any{
				"doc_count":             docs,
				"published_chunk_count": chunks,
				"open_correction_count": 0,
				"status":                auditStatusLocked,
				"approver":              approver,
				"approver_user_id":      actorID,
				"locked_at":             at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("月度抽检状态已变化，无法重复锁定")
		}
		return nil
	})
}
