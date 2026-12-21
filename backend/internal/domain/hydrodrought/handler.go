package hydrodrought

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

// Handler 提供流域抗旱水源死水位硬锁、分档配额核销、应急拉水双签与旱警解除复核 HTTP 接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 T83-01 流域抗旱水源调度与应急送水领域路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/sources", h.listSources)
	g.POST("/sources", h.createSource)
	g.GET("/allocs", h.listAllocs)
	g.POST("/allocs", h.createAlloc)
	g.GET("/tankers", h.listTankers)
	g.POST("/tankers", h.createTanker)
	g.PUT("/tankers/:id/approve", h.approveTanker)
	g.GET("/lifts", h.listLifts)
	g.POST("/lifts", h.createLift)
	g.PUT("/lifts/:id/approve", h.approveLift)
}

// 专用输入 DTO：严防客户端伪造 ID/DroughtGrade/Status/AllocatedAt/ObservedAt/Operator/Proposer/Applicant/Approver 等受控字段。
type createSourceReq struct {
	PlantID        uint     `json:"plantId"`
	SourceCode     string   `json:"sourceCode"`
	SourceName     string   `json:"sourceName"`
	DeadLevelM     *float64 `json:"deadLevelM"`
	CurrentLevelM  *float64 `json:"currentLevelM"`
	AvailableWanM3 *float64 `json:"availableWanM3"`
}

type createAllocReq struct {
	PlantID      uint    `json:"plantId"`
	SourceID     uint    `json:"sourceId"`
	AllocNo      string  `json:"allocNo"`
	UseCategory  string  `json:"useCategory"`
	RequestWanM3 float64 `json:"requestWanM3"`
}

type createTankerReq struct {
	PlantID    uint    `json:"plantId"`
	SourceID   uint    `json:"sourceId"`
	OrderNo    string  `json:"orderNo"`
	TargetTown string  `json:"targetTown"`
	TruckCount int     `json:"truckCount"`
	VolumeM3   float64 `json:"volumeM3"`
}

type createLiftReq struct {
	PlantID        uint    `json:"plantId"`
	SourceID       uint    `json:"sourceId"`
	LiftNo         string  `json:"liftNo"`
	ObservedLevelM float64 `json:"observedLevelM"`
	ReplenishNote  string  `json:"replenishNote"`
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

func (h *Handler) requireWriteScope(c *gin.Context) ([]uint, bool) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return nil, false
	}
	return ids, true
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
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isDuplicateErr(err) {
		code, msg = http.StatusConflict, "编码或单号已存在，请勿重复提交"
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

func (h *Handler) scopedQuery(c *gin.Context, m any) (*gorm.DB, error) {
	ids, ok := h.plantIDs(c)
	if !ok {
		return nil, forbidden("无权访问该厂站数据")
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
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

func listRows[T any](h *Handler, c *gin.Context, m any, extra func(*gorm.DB) (*gorm.DB, error)) {
	q, err := h.scopedQuery(c, m)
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

func filterBySourceID(c *gin.Context) func(*gorm.DB) (*gorm.DB, error) {
	return func(q *gorm.DB) (*gorm.DB, error) {
		if raw := strings.TrimSpace(c.Query("sourceId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("水源编号无效")
			}
			q = q.Where("source_id = ?", uint(n))
		}
		return q, nil
	}
}

func (h *Handler) listSources(c *gin.Context) {
	listRows[DroughtSource](h, c, &DroughtSource{}, func(q *gorm.DB) (*gorm.DB, error) {
		if grade := strings.TrimSpace(c.Query("droughtGrade")); grade != "" {
			q = q.Where("drought_grade = ?", grade)
		}
		return q, nil
	})
}

func (h *Handler) listAllocs(c *gin.Context) {
	listRows[WaterQuotaAlloc](h, c, &WaterQuotaAlloc{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		q, err = filterBySourceID(c)(q)
		if err != nil {
			return nil, err
		}
		if cat := strings.TrimSpace(c.Query("useCategory")); cat != "" {
			q = q.Where("use_category = ?", cat)
		}
		return q, nil
	})
}

func (h *Handler) listTankers(c *gin.Context) {
	listRows[DroughtTankerOrder](h, c, &DroughtTankerOrder{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		q, err = filterBySourceID(c)(q)
		if err != nil {
			return nil, err
		}
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		return q, nil
	})
}

func (h *Handler) listLifts(c *gin.Context) {
	listRows[DroughtLiftReq](h, c, &DroughtLiftReq{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		q, err = filterBySourceID(c)(q)
		if err != nil {
			return nil, err
		}
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		return q, nil
	})
}

func (h *Handler) createSource(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createSourceReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	if in.DeadLevelM == nil {
		fail(c, invalid("水库死水位不能为空"))
		return
	}
	if in.CurrentLevelM == nil {
		fail(c, invalid("当前实时水位不能为空"))
		return
	}
	if in.AvailableWanM3 == nil {
		fail(c, invalid("可用抗旱库容不能为空"))
		return
	}
	row := DroughtSource{
		PlantID:        in.PlantID,
		SourceCode:     in.SourceCode,
		SourceName:     in.SourceName,
		DeadLevelM:     *in.DeadLevelM,
		CurrentLevelM:  *in.CurrentLevelM,
		AvailableWanM3: *in.AvailableWanM3,
	}
	if err := CreateSource(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createAlloc(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createAllocReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" || uid == 0 {
		fail(c, invalid("无法识别当前配额核销经办人"))
		return
	}
	now := time.Now().UTC()
	row := WaterQuotaAlloc{
		PlantID:        in.PlantID,
		SourceID:       in.SourceID,
		AllocNo:        in.AllocNo,
		UseCategory:    in.UseCategory,
		RequestWanM3:   in.RequestWanM3,
		AllocatedAt:    &now,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := CreateAlloc(h.DB.WithContext(c.Request.Context()), &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createTanker(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createTankerReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" || uid == 0 {
		fail(c, invalid("无法识别当前派遣申请人"))
		return
	}
	row := DroughtTankerOrder{
		PlantID:        in.PlantID,
		SourceID:       in.SourceID,
		OrderNo:        in.OrderNo,
		TargetTown:     in.TargetTown,
		TruckCount:     in.TruckCount,
		VolumeM3:       in.VolumeM3,
		Proposer:       name,
		ProposerUserID: uid,
	}
	if err := CreateTanker(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveTanker(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if name == "" || uid == 0 {
		fail(c, invalid("无法识别当前双签审批人身份"))
		return
	}
	updated, err := ApproveTanker(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}

func (h *Handler) createLift(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createLiftReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" || uid == 0 {
		fail(c, invalid("无法识别当前旱情解除申请人"))
		return
	}
	now := time.Now().UTC()
	row := DroughtLiftReq{
		PlantID:         in.PlantID,
		SourceID:        in.SourceID,
		LiftNo:          in.LiftNo,
		ObservedLevelM:  in.ObservedLevelM,
		ReplenishNote:   in.ReplenishNote,
		ObservedAt:      &now,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := CreateLift(h.DB.WithContext(c.Request.Context()), &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveLift(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if name == "" || uid == 0 {
		fail(c, invalid("无法识别当前双签审批人身份"))
		return
	}
	updated, err := ApproveLift(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}
