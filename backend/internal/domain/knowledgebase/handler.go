package knowledgebase

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

// Handler 提供水务 AI 知识库审签、切片门禁、幻觉纠偏与月度抽检 HTTP 接口。
type Handler struct{ DB *gorm.DB }

// Register 注册知识库领域包全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/docs", h.listDocs)
	g.POST("/docs", h.createDoc)
	g.PUT("/docs/:id/approve", h.approveDoc)

	g.GET("/chunks", h.listChunks)
	g.POST("/chunks", h.createChunk)
	g.PUT("/chunks/:id/publish", h.publishChunk)

	g.GET("/corrections", h.listCorrections)
	g.POST("/corrections", h.createCorrection)
	g.PUT("/corrections/:id/approve", h.approveCorrection)

	g.GET("/audits", h.listAudits)
	g.POST("/audits", h.createAudit)
	g.PUT("/audits/:id/lock", h.lockAudit)
}

func (h *Handler) bizScope(c *gin.Context) *mw.Scope {
	raw, ok := c.Get("sw.scope")
	if !ok || raw == nil {
		return nil
	}
	sc, _ := raw.(*mw.Scope)
	return sc
}

func (h *Handler) plantIDs(c *gin.Context) ([]uint, bool) {
	sc := h.bizScope(c)
	if sc == nil {
		return nil, false
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if h.DB == nil || !h.DB.Migrator().HasTable("plants") {
			return []uint{}, true
		}
		var ids []uint
		if err := h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error; err != nil {
			return []uint{}, true
		}
		return ids, true
	}
	if len(sc.PlantIDs) == 0 {
		return []uint{}, true
	}
	return sc.PlantIDs, true
}

func (h *Handler) allowedPlant(c *gin.Context, plantID uint) bool {
	ids, ok := h.plantIDs(c)
	return ok && plantID > 0 && len(ids) > 0 && httputil.ContainsPlant(ids, plantID)
}

func (h *Handler) actor(c *gin.Context) (uint, string) {
	sc := h.bizScope(c)
	if sc == nil {
		return 0, ""
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), sc)
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	return a.UserID, name
}

func fail(c *gin.Context, err error) {
	var re requestError
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isDuplicateErr(err) {
		code, msg = http.StatusConflict, "单号或编码已存在，请勿重复提交"
	}
	resp.Fail(c, code, msg)
}

func bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}

func parseID(c *gin.Context) (uint, error) {
	n, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

func (h *Handler) scopedQuery(c *gin.Context, modelPtr any) (*gorm.DB, error) {
	ids, ok := h.plantIDs(c)
	if !ok {
		return nil, forbidden("无权访问该厂站数据")
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(modelPtr), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, forbidden("无权访问该厂站数据")
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, modelPtr any, extra func(*gorm.DB) (*gorm.DB, error)) {
	q, err := h.scopedQuery(c, modelPtr)
	if err == nil && extra != nil {
		q, err = extra(q)
	}
	rows := make([]T, 0)
	if err == nil {
		err = q.Order("id DESC").Find(&rows).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) listDocs(c *gin.Context) {
	listRows[KbDocument](h, c, &KbDocument{}, nil)
}

func (h *Handler) listChunks(c *gin.Context) {
	listRows[KbChunk](h, c, &KbChunk{}, func(q *gorm.DB) (*gorm.DB, error) {
		if raw := strings.TrimSpace(c.Query("docId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("文档编号无效")
			}
			q = q.Where("doc_id = ?", uint(n))
		}
		return q, nil
	})
}

func (h *Handler) listCorrections(c *gin.Context) {
	listRows[KbCorrection](h, c, &KbCorrection{}, func(q *gorm.DB) (*gorm.DB, error) {
		if raw := strings.TrimSpace(c.Query("chunkId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("切片编号无效")
			}
			q = q.Where("chunk_id = ?", uint(n))
		}
		return q, nil
	})
}

func (h *Handler) listAudits(c *gin.Context) {
	listRows[KbMonthAudit](h, c, &KbMonthAudit{}, nil)
}

// 写接口专用 DTO：严禁接收客户端伪造的 ID / Status / Author / Reviewer / Approver / 时间戳字段。
type createDocDTO struct {
	PlantID     uint   `json:"plantId"`
	DocCode     string `json:"docCode"`
	Title       string `json:"title"`
	DomainTag   string `json:"domainTag"`
	VersionTag  string `json:"versionTag"`
	ContentHash string `json:"contentHash"`
}

type createChunkDTO struct {
	PlantID    uint    `json:"plantId"`
	DocID      uint    `json:"docId"`
	ChunkCode  string  `json:"chunkCode"`
	SeqNo      int     `json:"seqNo"`
	OverlapPct float64 `json:"overlapPct"`
	Content    string  `json:"content"`
}

type createCorrectionDTO struct {
	PlantID           uint   `json:"plantId"`
	ChunkID           uint   `json:"chunkId"`
	CorrectionNo      string `json:"correctionNo"`
	HallucinationDesc string `json:"hallucinationDesc"`
	FixedText         string `json:"fixedText"`
}

type createAuditDTO struct {
	PlantID     uint   `json:"plantId"`
	PeriodMonth string `json:"periodMonth"`
}

func (h *Handler) createDoc(c *gin.Context) {
	var in createDocDTO
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowedPlant(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前编制人"))
		return
	}
	row := KbDocument{
		PlantID:      in.PlantID,
		DocCode:      in.DocCode,
		Title:        in.Title,
		DomainTag:    in.DomainTag,
		VersionTag:   in.VersionTag,
		ContentHash:  in.ContentHash,
		Author:       name,
		AuthorUserID: uid,
	}
	if err := CreateDocument(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveDoc(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前审签人"))
		return
	}
	if err := ApproveDocument(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row KbDocument
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&KbDocument{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createChunk(c *gin.Context) {
	var in createChunkDTO
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowedPlant(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前切片创建人"))
		return
	}
	row := KbChunk{
		PlantID:       in.PlantID,
		DocID:         in.DocID,
		ChunkCode:     in.ChunkCode,
		SeqNo:         in.SeqNo,
		OverlapPct:    in.OverlapPct,
		Content:       in.Content,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateChunk(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) publishChunk(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前审核人"))
		return
	}
	if err := PublishChunk(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row KbChunk
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&KbChunk{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createCorrection(c *gin.Context) {
	var in createCorrectionDTO
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowedPlant(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前上报人"))
		return
	}
	now := time.Now()
	row := KbCorrection{
		PlantID:           in.PlantID,
		ChunkID:           in.ChunkID,
		CorrectionNo:      in.CorrectionNo,
		HallucinationDesc: in.HallucinationDesc,
		FixedText:         in.FixedText,
		Reporter:          name,
		ReporterUserID:    uid,
		ReportedAt:        &now,
	}
	if err := CreateCorrection(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveCorrection(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前核准人"))
		return
	}
	if err := ApproveCorrection(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row KbCorrection
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&KbCorrection{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createAudit(c *gin.Context) {
	var in createAuditDTO
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowedPlant(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前月报发起人"))
		return
	}
	row := KbMonthAudit{
		PlantID:       in.PlantID,
		PeriodMonth:   in.PeriodMonth,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateMonthAudit(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) lockAudit(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前审批人"))
		return
	}
	if err := LockMonthAudit(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row KbMonthAudit
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&KbMonthAudit{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
