package drainsilt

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

// Handler 提供排水管网检查井淤积排查、清淤外运联单过磅核销与防坠网双签销号 HTTP 接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 T82-03 排水管网检查井清淤与防坠网双签领域路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/manholes", h.listManholes)
	g.POST("/manholes", h.createManhole)
	g.GET("/inspects", h.listInspects)
	g.POST("/inspects", h.createInspect)
	g.GET("/manifests", h.listManifests)
	g.POST("/manifests", h.createManifest)
	g.PUT("/manifests/:id/verify", h.verifyManifest)
	g.GET("/closes", h.listCloses)
	g.POST("/closes", h.createClose)
	g.PUT("/closes/:id/approve", h.approveClose)
}

// 专用输入 DTO：严禁接收客户端伪造的 ID/Status/Passed/InspectedAt/DeviationPct/Reviewer/Approver 等受控字段。
type createManholeReq struct {
	PlantID        uint     `json:"plantId"`
	WellCode       string   `json:"wellCode"`
	RoadName       string   `json:"roadName"`
	PipeDiameterMm int      `json:"pipeDiameterMm"`
	MaxSiltPct     *float64 `json:"maxSiltPct"`
	HasSafetyNet   bool     `json:"hasSafetyNet"`
}

type createInspectReq struct {
	PlantID   uint     `json:"plantId"`
	ManholeID uint     `json:"manholeId"`
	InspectNo string   `json:"inspectNo"`
	SiltPct   *float64 `json:"siltPct"`
	NetIntact bool     `json:"netIntact"`
}

type createManifestReq struct {
	PlantID    uint    `json:"plantId"`
	ManholeID  uint    `json:"manholeId"`
	ManifestNo string  `json:"manifestNo"`
	DredgeTon  float64 `json:"dredgeTon"`
	SiteName   string  `json:"siteName"`
}

type verifyManifestReq struct {
	ReceiveTon float64 `json:"receiveTon"`
}

type createCloseReq struct {
	PlantID      uint   `json:"plantId"`
	ManholeID    uint   `json:"manholeId"`
	CloseNo      string `json:"closeNo"`
	NetInstalled bool   `json:"netInstalled"`
	CloseNote    string `json:"closeNote"`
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

func (h *Handler) scopedQuery(c *gin.Context, modelPtr any, allowManhole, allowStatus bool) (*gorm.DB, error) {
	ids, ok := h.plantIDs(c)
	if !ok {
		return nil, forbidden("无权访问该厂站数据")
	}
	// 非 admin 空范围时 ApplyPlantScope 自动追加 1 = 0，读请求返回空集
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
	if allowManhole {
		if raw := strings.TrimSpace(c.Query("manholeId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("检查井编号无效")
			}
			q = q.Where("manhole_id = ?", uint(n))
		}
	}
	if allowStatus {
		if raw := strings.TrimSpace(c.Query("status")); raw != "" {
			q = q.Where("status = ?", raw)
		}
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, modelPtr any, allowManhole, allowStatus bool) {
	q, err := h.scopedQuery(c, modelPtr, allowManhole, allowStatus)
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

func (h *Handler) listManholes(c *gin.Context) {
	listRows[ManholeAsset](h, c, &ManholeAsset{}, false, true)
}

func (h *Handler) listInspects(c *gin.Context) {
	listRows[SiltInspectLog](h, c, &SiltInspectLog{}, true, false)
}

func (h *Handler) listManifests(c *gin.Context) {
	listRows[SiltDisposalManifest](h, c, &SiltDisposalManifest{}, true, true)
}

func (h *Handler) listCloses(c *gin.Context) {
	listRows[WellAcceptClose](h, c, &WellAcceptClose{}, true, true)
}

func (h *Handler) createManhole(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createManholeReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	maxSilt := DefaultMaxSiltPct
	if in.MaxSiltPct != nil {
		maxSilt = *in.MaxSiltPct
	}
	row := ManholeAsset{
		PlantID:        in.PlantID,
		WellCode:       in.WellCode,
		RoadName:       in.RoadName,
		PipeDiameterMm: in.PipeDiameterMm,
		MaxSiltPct:     maxSilt,
		HasSafetyNet:   in.HasSafetyNet,
	}
	if err := CreateManhole(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createInspect(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createInspectReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	if in.SiltPct == nil {
		fail(c, invalid("实测淤积率不能为空"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前排查人"))
		return
	}
	now := time.Now().UTC()
	row := SiltInspectLog{
		PlantID:         in.PlantID,
		ManholeID:       in.ManholeID,
		InspectNo:       in.InspectNo,
		SiltPct:         *in.SiltPct,
		NetIntact:       in.NetIntact,
		InspectedAt:     &now,
		Inspector:       name,
		InspectorUserID: uid,
	}
	if err := CreateInspect(h.DB.WithContext(c.Request.Context()), &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createManifest(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createManifestReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前联单登记人"))
		return
	}
	row := SiltDisposalManifest{
		PlantID:       in.PlantID,
		ManholeID:     in.ManholeID,
		ManifestNo:    in.ManifestNo,
		DredgeTon:     in.DredgeTon,
		SiteName:      in.SiteName,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateManifest(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) verifyManifest(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in verifyManifestReq
	if !bindJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前过磅核销复核人"))
		return
	}
	if err = VerifyManifest(h.DB.WithContext(c.Request.Context()), id, ids, in.ReceiveTon, name, uid, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	// 仅按已鉴权 ids + 主键裸回读，严禁复用解析 ?plantId=/status 的 scopedQuery。
	var row SiltDisposalManifest
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&SiltDisposalManifest{}), "plant_id", ids).
		First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createClose(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createCloseReq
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
	row := WellAcceptClose{
		PlantID:         in.PlantID,
		ManholeID:       in.ManholeID,
		CloseNo:         in.CloseNo,
		NetInstalled:    in.NetInstalled,
		CloseNote:       in.CloseNote,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := CreateClose(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveClose(c *gin.Context) {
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
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前双签审批人"))
		return
	}
	if err = ApproveClose(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	// 仅按已鉴权 ids + 主键裸回读，严禁复用解析 ?plantId=/status 的 scopedQuery。
	var row WellAcceptClose
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&WellAcceptClose{}), "plant_id", ids).
		First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
