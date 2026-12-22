package rainoutfall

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

// Handler 提供入河排污口/雨水排口晴天排污红牌锁定、溯源封堵与复测销号 HTTP 接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 T85-01 rainoutfall 领域路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/outfalls", h.listOutfalls)
	g.POST("/outfalls", h.createOutfall)
	g.GET("/patrols", h.listPatrols)
	g.POST("/patrols", h.createPatrol)
	g.GET("/blocks", h.listBlocks)
	g.POST("/blocks", h.createBlock)
	g.PUT("/blocks/:id/verify", h.verifyBlock)
	g.GET("/clears", h.listClears)
	g.POST("/clears", h.createClear)
	g.PUT("/clears/:id/approve", h.approveClear)
	g.PUT("/clears/:id/reject", h.rejectClear)
}

// 专用输入 DTO：严禁接收客户端伪造的 ID/Status/Abnormal/LastLock*/Creator/Verifier/Approver 等受控字段。
type createOutfallReq struct {
	PlantID     uint    `json:"plantId"`
	OutfallNo   string  `json:"outfallNo"`
	RiverName   string  `json:"riverName"`
	OutfallType string  `json:"outfallType"`
	MaxCodMgL   float64 `json:"maxCodMgL"`
	MaxNh3nMgL  float64 `json:"maxNh3nMgL"`
}

type createPatrolReq struct {
	PlantID     uint       `json:"plantId"`
	OutfallID   uint       `json:"outfallId"`
	PatrolNo    string     `json:"patrolNo"`
	Weather     string     `json:"weather"`
	IsFlowing   *bool      `json:"isFlowing"`
	CodMgL      *float64   `json:"codMgL"`
	Nh3nMgL     *float64   `json:"nh3nMgL"`
	PatrolledAt *time.Time `json:"patrolledAt"`
}

type createBlockReq struct {
	PlantID     uint     `json:"plantId"`
	OutfallID   uint     `json:"outfallId"`
	BlockNo     string   `json:"blockNo"`
	SourceUnit  string   `json:"sourceUnit"`
	BlockMethod string   `json:"blockMethod"`
	CostYuan    *float64 `json:"costYuan"`
}

type createClearReq struct {
	PlantID        uint   `json:"plantId"`
	OutfallID      uint   `json:"outfallId"`
	ReqNo          string `json:"reqNo"`
	RetestPatrolID uint   `json:"retestPatrolId"`
}

func bizScope(c *gin.Context) *mw.Scope {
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

func (h *Handler) scopedQuery(c *gin.Context, modelPtr any, allowOutfall, allowStatus, allowWeather bool) (*gorm.DB, error) {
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
	if allowOutfall {
		if raw := strings.TrimSpace(c.Query("outfallId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("排口编号无效")
			}
			q = q.Where("outfall_id = ?", uint(n))
		}
	}
	if allowStatus {
		if raw := strings.TrimSpace(c.Query("status")); raw != "" {
			q = q.Where("status = ?", raw)
		}
	}
	if allowWeather {
		if raw := strings.TrimSpace(c.Query("weather")); raw != "" {
			q = q.Where("weather = ?", raw)
		}
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, modelPtr any, allowOutfall, allowStatus, allowWeather bool) {
	q, err := h.scopedQuery(c, modelPtr, allowOutfall, allowStatus, allowWeather)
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

func (h *Handler) listOutfalls(c *gin.Context) {
	listRows[RiverOutfall](h, c, &RiverOutfall{}, false, true, false)
}

func (h *Handler) listPatrols(c *gin.Context) {
	listRows[OutfallPatrol](h, c, &OutfallPatrol{}, true, false, true)
}

func (h *Handler) listBlocks(c *gin.Context) {
	listRows[OutfallBlockOrder](h, c, &OutfallBlockOrder{}, true, true, false)
}

func (h *Handler) listClears(c *gin.Context) {
	listRows[OutfallClearReq](h, c, &OutfallClearReq{}, true, true, false)
}

func (h *Handler) createOutfall(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createOutfallReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前建档人"))
		return
	}
	row := RiverOutfall{
		PlantID:       in.PlantID,
		OutfallNo:     in.OutfallNo,
		RiverName:     in.RiverName,
		OutfallType:   in.OutfallType,
		MaxCodMgL:     in.MaxCodMgL,
		MaxNh3nMgL:    in.MaxNh3nMgL,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateOutfall(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createPatrol(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createPatrolReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前巡测人"))
		return
	}
	if in.IsFlowing == nil {
		fail(c, invalid("排口出流情况不能为空"))
		return
	}
	if in.CodMgL == nil {
		fail(c, invalid("实测COD浓度不能为空"))
		return
	}
	if in.Nh3nMgL == nil {
		fail(c, invalid("实测氨氮浓度不能为空"))
		return
	}
	now := time.Now().UTC()
	row := OutfallPatrol{
		PlantID:         in.PlantID,
		OutfallID:       in.OutfallID,
		PatrolNo:        in.PatrolNo,
		Weather:         in.Weather,
		IsFlowing:       *in.IsFlowing,
		CodMgL:          *in.CodMgL,
		Nh3nMgL:         *in.Nh3nMgL,
		PatrolledAt:     in.PatrolledAt,
		Inspector:       name,
		InspectorUserID: uid,
	}
	if err := CreatePatrol(h.DB.WithContext(c.Request.Context()), &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createBlock(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createBlockReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前工单派发人"))
		return
	}
	if in.CostYuan == nil {
		fail(c, invalid("封堵处置费用不能为空"))
		return
	}
	row := OutfallBlockOrder{
		PlantID:       in.PlantID,
		OutfallID:     in.OutfallID,
		BlockNo:       in.BlockNo,
		SourceUnit:    in.SourceUnit,
		BlockMethod:   in.BlockMethod,
		CostYuan:      *in.CostYuan,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateBlock(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) verifyBlock(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前封堵验收人"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	row, err := VerifyBlock(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createClear(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createClearReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前销号申请人"))
		return
	}
	row := OutfallClearReq{
		PlantID:        in.PlantID,
		OutfallID:      in.OutfallID,
		ReqNo:          in.ReqNo,
		RetestPatrolID: in.RetestPatrolID,
		Creator:        name,
		CreatorUserID:  uid,
	}
	if err := CreateClear(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveClear(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前销号审批人"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	row, err := ApproveClear(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) rejectClear(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前销号驳回人"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	row, err := RejectClear(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
