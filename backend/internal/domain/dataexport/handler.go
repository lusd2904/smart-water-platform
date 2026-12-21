package dataexport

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

// Handler 提供政务涉敏数据批量导出脱敏水印门禁、原子下载与外泄熔断解封 HTTP 接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t86-data-export 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}

	g.GET("/datasets", h.listDatasets)
	g.POST("/datasets", h.createDataset)

	g.GET("/orders", h.listOrders)
	g.POST("/orders", h.createOrder)
	g.PUT("/orders/:id/approve", h.approveOrder)
	g.PUT("/orders/:id/reject", h.rejectOrder)
	g.PUT("/orders/:id/download", h.downloadOrder)

	g.GET("/incidents", h.listIncidents)
	g.POST("/incidents", h.createIncident)
	g.PUT("/incidents/:id/close", h.closeIncident)

	g.GET("/unfreezes", h.listUnfreezes)
	g.POST("/unfreezes", h.createUnfreeze)
	g.PUT("/unfreezes/:id/approve", h.approveUnfreeze)
	g.PUT("/unfreezes/:id/reject", h.rejectUnfreeze)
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
		code, msg = http.StatusConflict, "数据冲突，唯一编码或单号已存在"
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

func filterByDatasetID(c *gin.Context, q *gorm.DB) (*gorm.DB, error) {
	if raw := strings.TrimSpace(c.Query("datasetId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("数据集编号无效")
		}
		q = q.Where("dataset_id = ?", uint(n))
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, m any, extra func(*gorm.DB) (*gorm.DB, error)) {
	q, err := h.query(c, m)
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

func (h *Handler) listDatasets(c *gin.Context) {
	listRows[ExportDataset](h, c, &ExportDataset{}, func(q *gorm.DB) (*gorm.DB, error) {
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		if dm := strings.TrimSpace(c.Query("domainName")); dm != "" {
			q = q.Where("domain_name = ?", dm)
		}
		if sl := strings.TrimSpace(c.Query("secLevel")); sl != "" {
			q = q.Where("sec_level = ?", sl)
		}
		return q, nil
	})
}

func (h *Handler) listOrders(c *gin.Context) {
	listRows[ExportOrder](h, c, &ExportOrder{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		if q, err = filterByDatasetID(c, q); err != nil {
			return nil, err
		}
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		return q, nil
	})
}

func (h *Handler) listIncidents(c *gin.Context) {
	listRows[LeakIncident](h, c, &LeakIncident{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		if q, err = filterByDatasetID(c, q); err != nil {
			return nil, err
		}
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		if sev := strings.TrimSpace(c.Query("severity")); sev != "" {
			q = q.Where("severity = ?", sev)
		}
		return q, nil
	})
}

func (h *Handler) listUnfreezes(c *gin.Context) {
	listRows[DatasetUnfreezeReq](h, c, &DatasetUnfreezeReq{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		if q, err = filterByDatasetID(c, q); err != nil {
			return nil, err
		}
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		return q, nil
	})
}

// 写接口专用 DTO：严禁接收客户端伪造的 status / usedDownloads / lastLock* / creator* / approver* / reporter* / closer* 等服务端受控字段。
type createDatasetInput struct {
	PlantID          uint   `json:"plantId"`
	DatasetCode      string `json:"datasetCode"`
	DatasetName      string `json:"datasetName"`
	DomainName       string `json:"domainName"`
	SecLevel         string `json:"secLevel"`
	MaxRowsPerExport int    `json:"maxRowsPerExport"`
	RequireWatermark bool   `json:"requireWatermark"`
}

func (h *Handler) createDataset(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createDatasetInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前建档操作人身份"))
		return
	}
	row := ExportDataset{
		PlantID:          in.PlantID,
		DatasetCode:      in.DatasetCode,
		DatasetName:      in.DatasetName,
		DomainName:       in.DomainName,
		SecLevel:         in.SecLevel,
		MaxRowsPerExport: in.MaxRowsPerExport,
		RequireWatermark: in.RequireWatermark,
		Creator:          name,
		CreatorUserID:    uid,
	}
	if err := CreateDataset(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createOrderInput struct {
	PlantID       uint       `json:"plantId"`
	OrderNo       string     `json:"orderNo"`
	DatasetID     uint       `json:"datasetId"`
	TargetOrg     string     `json:"targetOrg"`
	RowCount      int        `json:"rowCount"`
	MaskVerified  bool       `json:"maskVerified"`
	WatermarkCode string     `json:"watermarkCode"`
	MaxDownloads  int        `json:"maxDownloads"`
	ExpireAt      *time.Time `json:"expireAt"`
}

func (h *Handler) createOrder(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createOrderInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前导出申请人身份"))
		return
	}
	row := ExportOrder{
		PlantID:       in.PlantID,
		OrderNo:       in.OrderNo,
		DatasetID:     in.DatasetID,
		TargetOrg:     in.TargetOrg,
		RowCount:      in.RowCount,
		MaskVerified:  in.MaskVerified,
		WatermarkCode: in.WatermarkCode,
		MaxDownloads:  in.MaxDownloads,
		ExpireAt:      in.ExpireAt,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateOrder(h.DB.WithContext(c.Request.Context()), &row, ids, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type reviewNoteInput struct {
	ReviewNote string `json:"reviewNote"`
}

func (h *Handler) approveOrder(c *gin.Context) {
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
	var in reviewNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前导出审批人身份"))
		return
	}
	row, err := ApproveOrder(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) rejectOrder(c *gin.Context) {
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
	var in reviewNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前导出驳回人身份"))
		return
	}
	row, err := RejectOrder(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) downloadOrder(c *gin.Context) {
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
		fail(c, invalid("无法识别当前下载操作人身份"))
		return
	}
	row, err := DownloadOrder(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createIncidentInput struct {
	PlantID      uint       `json:"plantId"`
	IncidentNo   string     `json:"incidentNo"`
	DatasetID    uint       `json:"datasetId"`
	OrderID      uint       `json:"orderId"`
	Severity     string     `json:"severity"`
	EvidenceDesc string     `json:"evidenceDesc"`
	DetectedAt   *time.Time `json:"detectedAt"`
}

func (h *Handler) createIncident(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createIncidentInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前外泄事件上报人身份"))
		return
	}
	row := LeakIncident{
		PlantID:        in.PlantID,
		IncidentNo:     in.IncidentNo,
		DatasetID:      in.DatasetID,
		OrderID:        in.OrderID,
		Severity:       in.Severity,
		EvidenceDesc:   in.EvidenceDesc,
		DetectedAt:     in.DetectedAt,
		Reporter:       name,
		ReporterUserID: uid,
	}
	if err := CreateIncident(h.DB.WithContext(c.Request.Context()), &row, ids, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type closeIncidentInput struct {
	CloseNote string `json:"closeNote"`
}

func (h *Handler) closeIncident(c *gin.Context) {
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
	var in closeIncidentInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前外泄事件核销人身份"))
		return
	}
	row, err := CloseIncident(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.CloseNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createUnfreezeInput struct {
	PlantID   uint   `json:"plantId"`
	ReqNo     string `json:"reqNo"`
	DatasetID uint   `json:"datasetId"`
	AuditNote string `json:"auditNote"`
}

func (h *Handler) createUnfreeze(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createUnfreezeInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前解封申请人身份"))
		return
	}
	row := DatasetUnfreezeReq{
		PlantID:       in.PlantID,
		ReqNo:         in.ReqNo,
		DatasetID:     in.DatasetID,
		AuditNote:     in.AuditNote,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateUnfreezeReq(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveUnfreeze(c *gin.Context) {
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
	var in reviewNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前解封审批人身份"))
		return
	}
	row, err := ApproveUnfreezeReq(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) rejectUnfreeze(c *gin.Context) {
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
	var in reviewNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前解封驳回人身份"))
		return
	}
	row, err := RejectUnfreezeReq(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
