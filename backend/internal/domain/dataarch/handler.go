package dataarch

import (
	"errors"
	"io"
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

// Handler 提供政务数据归档留存期禁删锁、司法保全冻结与期满销毁双签 HTTP 接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t83-data-arch 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}

	g.GET("/batches", h.listBatches)
	g.POST("/batches", h.createBatch)

	g.GET("/holds", h.listHolds)
	g.POST("/holds", h.createHold)
	g.PUT("/holds/:id/release", h.releaseHold)

	g.GET("/destroys", h.listDestroys)
	g.POST("/destroys", h.createDestroy)
	g.PUT("/destroys/:id/approve", h.approveDestroy)
	g.PUT("/destroys/:id/reject", h.rejectDestroy)

	g.GET("/certs", h.listCerts)
}

func bizScope(c *gin.Context) *mw.Scope {
	if c == nil {
		return nil
	}
	raw, ok := c.Get("sw.scope")
	if !ok || raw == nil {
		return nil
	}
	sc, _ := raw.(*mw.Scope)
	return sc
}

func (h *Handler) plantIDs(c *gin.Context) ([]uint, bool) {
	sc := bizScope(c)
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

func (h *Handler) actor(c *gin.Context) (uint, string) {
	sc := bizScope(c)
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
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	var re requestError
	switch {
	case errors.As(err, &re):
		code, msg = re.code, re.message
	case errors.Is(err, gorm.ErrRecordNotFound):
		code, msg = http.StatusNotFound, "记录不存在"
	case isDuplicateErr(err):
		code, msg = http.StatusConflict, "数据冲突，唯一编号或存证记录已存在"
	}
	resp.Fail(c, code, msg)
}

func parseID(c *gin.Context) (uint, error) {
	n, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 32)
	if err != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

func bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}

func bindOptionalJSON(c *gin.Context, dst any) bool {
	if c.Request == nil || c.Request.Body == nil || c.Request.ContentLength == 0 {
		return true
	}
	if err := c.ShouldBindJSON(dst); err != nil && !errors.Is(err, io.EOF) {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}

func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids, ok := h.plantIDs(c)
	if !ok {
		return nil, denied("无权访问该厂站数据")
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, denied("无权访问该厂站数据")
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, m any) {
	q, err := h.query(c, m)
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

func (h *Handler) listBatches(c *gin.Context)  { listRows[ArchiveBatch](h, c, &ArchiveBatch{}) }
func (h *Handler) listHolds(c *gin.Context)    { listRows[LegalHold](h, c, &LegalHold{}) }
func (h *Handler) listDestroys(c *gin.Context) { listRows[DestroyRequest](h, c, &DestroyRequest{}) }
func (h *Handler) listCerts(c *gin.Context)    { listRows[DestroyCert](h, c, &DestroyCert{}) }

// 写接口专用 DTO：严禁接收客户端伪造的 ID / Status / Creator / Issuer / Approver / Releaser / 存证摘要等服务端受控字段。
type createBatchInput struct {
	PlantID     uint       `json:"plantId"`
	BatchNo     string     `json:"batchNo"`
	DatasetName string     `json:"datasetName"`
	DataDomain  string     `json:"dataDomain"`
	SecLevel    string     `json:"secLevel"`
	RecordCount int64      `json:"recordCount"`
	SizeMB      float64    `json:"sizeMb"`
	ArchivedAt  *time.Time `json:"archivedAt"`
	RetainUntil *time.Time `json:"retainUntil"`
}

func (h *Handler) createBatch(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createBatchInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前归档登记人身份"))
		return
	}
	row := ArchiveBatch{
		PlantID:       in.PlantID,
		BatchNo:       in.BatchNo,
		DatasetName:   in.DatasetName,
		DataDomain:    in.DataDomain,
		SecLevel:      in.SecLevel,
		RecordCount:   in.RecordCount,
		SizeMB:        in.SizeMB,
		ArchivedAt:    in.ArchivedAt,
		RetainUntil:   in.RetainUntil,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateBatch(h.DB.WithContext(c.Request.Context()), &row, ids, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createHoldInput struct {
	PlantID  uint       `json:"plantId"`
	BatchID  uint       `json:"batchId"`
	HoldNo   string     `json:"holdNo"`
	CaseNo   string     `json:"caseNo"`
	Reason   string     `json:"reason"`
	IssuedAt *time.Time `json:"issuedAt"`
}

func (h *Handler) createHold(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createHoldInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前冻结下达人身份"))
		return
	}
	row := LegalHold{
		PlantID:      in.PlantID,
		BatchID:      in.BatchID,
		HoldNo:       in.HoldNo,
		CaseNo:       in.CaseNo,
		Reason:       in.Reason,
		IssuedAt:     in.IssuedAt,
		Issuer:       name,
		IssuerUserID: uid,
	}
	if err := CreateLegalHold(h.DB.WithContext(c.Request.Context()), &row, ids, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type releaseHoldInput struct {
	ReleaseNote string `json:"releaseNote"`
}

func (h *Handler) releaseHold(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前解除冻结审批人身份"))
		return
	}
	var in releaseHoldInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := ReleaseLegalHold(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReleaseNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createDestroyInput struct {
	PlantID uint   `json:"plantId"`
	BatchID uint   `json:"batchId"`
	ReqNo   string `json:"reqNo"`
	Method  string `json:"method"`
	Reason  string `json:"reason"`
}

func (h *Handler) createDestroy(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createDestroyInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前销毁申请人身份"))
		return
	}
	row := DestroyRequest{
		PlantID:       in.PlantID,
		BatchID:       in.BatchID,
		ReqNo:         in.ReqNo,
		Method:        in.Method,
		Reason:        in.Reason,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateDestroyRequest(h.DB.WithContext(c.Request.Context()), &row, ids, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type reviewDestroyInput struct {
	ReviewNote string `json:"reviewNote"`
}

type approveDestroyResponse struct {
	DestroyRequest
	Cert *DestroyCert `json:"cert"`
}

func (h *Handler) approveDestroy(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前销毁双签审批人身份"))
		return
	}
	var in reviewDestroyInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, cert, err := ApproveDestroyRequest(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, approveDestroyResponse{DestroyRequest: *row, Cert: cert})
}

func (h *Handler) rejectDestroy(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前销毁审批人身份"))
		return
	}
	var in reviewDestroyInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := RejectDestroyRequest(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
