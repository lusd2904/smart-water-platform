package supplymodel

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
	"time"
)

type Handler struct{ DB *gorm.DB }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("数据库连接为空")
	}
	return db.AutoMigrate(&HydModel{}, &HydNode{}, &HydPipe{}, &HydRun{}, &DQNetwork{}, &DQSample{}, &DQSubscription{})
}
func RegisterRoutes(g *gin.RouterGroup, db *gorm.DB) {
	h := &Handler{DB: db}
	g.GET("/models", h.listModels)
	g.GET("/models/:id", h.getModel)
	g.POST("/models", h.createModel)
	g.PUT("/models/:id", h.updateModel)
	g.GET("/nodes", h.listNodes)
	g.GET("/models/:id/nodes", h.listModelNodes)
	g.POST("/nodes", h.createNode)
	g.PUT("/nodes/:id", h.updateNode)
	g.GET("/pipes", h.listPipes)
	g.GET("/models/:id/pipes", h.listModelPipes)
	g.POST("/pipes", h.createPipe)
	g.PUT("/pipes/:id", h.updatePipe)
	g.GET("/runs", h.listRuns)
	g.GET("/models/:id/runs", h.listModelRuns)
	g.POST("/models/:id/calibrate", h.calibrate)
	g.POST("/models/:id/runs", h.runModel)
	g.GET("/overview", h.overview)
	g.GET("/dq/networks", h.listNetworks)
	g.POST("/dq/networks", h.createNetwork)
	g.PUT("/dq/networks/:id", h.updateNetwork)
	g.POST("/dq/networks/:id/publish", h.publishNetwork)
	g.GET("/dq/samples", h.listSamples)
	g.POST("/dq/samples", h.createSample)
	g.PUT("/dq/samples/:id", h.updateSample)
	g.GET("/dq/subscriptions", h.listSubscriptions)
	g.POST("/dq/subscriptions", h.createSubscription)
	g.PUT("/dq/subscriptions/:id", h.updateSubscription)
	g.GET("/dq/overview", h.dqOverview)
}
func plantIDs(c *gin.Context) []uint       { return mw.Get(c).PlantIDs }
func allowed(c *gin.Context, id uint) bool { return httputil.ContainsPlant(plantIDs(c), id) }
func failPlant(c *gin.Context, id uint) bool {
	if !allowed(c, id) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
		return true
	}
	return false
}
func queryPlant(c *gin.Context) (uint, bool) {
	v := strings.TrimSpace(c.Query("plantId"))
	if v == "" {
		return 0, false
	}
	id, e := strconv.ParseUint(v, 10, 64)
	return uint(id), e == nil && id > 0
}
func parseID(c *gin.Context) (uint, bool) {
	id, e := strconv.ParseUint(c.Param("id"), 10, 64)
	return uint(id), e == nil && id > 0
}
func decode(c *gin.Context, out any) bool {
	if c.ShouldBindJSON(out) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}

func (h *Handler) listModels(c *gin.Context) {
	q := httputil.ApplyPlantScope(h.DB.Model(&HydModel{}), "plant_id", plantIDs(c))
	if p, ok := queryPlant(c); ok {
		if failPlant(c, p) {
			return
		}
		q = q.Where("plant_id = ?", p)
	}
	var rows []HydModel
	var total int64
	q.Count(&total)
	if q.Order("id desc").Find(&rows).Error != nil {
		resp.Fail(c, 500, "模型查询失败")
		return
	}
	resp.OK(c, gin.H{"list": rows, "total": total})
}
func (h *Handler) getModel(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		resp.Fail(c, 400, "模型编号无效")
		return
	}
	var m HydModel
	if httputil.ApplyPlantScope(h.DB.Model(&HydModel{}), "plant_id", plantIDs(c)).First(&m, id).Error != nil {
		resp.Fail(c, 404, "模型不存在")
		return
	}
	resp.OK(c, m)
}
func (h *Handler) createModel(c *gin.Context) {
	var m HydModel
	if !decode(c, &m) {
		return
	}
	if failPlant(c, m.PlantID) {
		return
	}
	m.EngineType = strings.ToUpper(strings.TrimSpace(m.EngineType))
	if m.EngineType != "EPANET" && m.EngineType != "HAZEN-WILLIAMS" {
		resp.Fail(c, 400, "引擎类型仅支持 EPANET 或 HAZEN-WILLIAMS")
		return
	}
	if m.RMSELimit <= 0 {
		m.RMSELimit = DefaultRMSELimit
	}
	if m.CalibrationStatus == "" {
		m.CalibrationStatus = "uncalibrated"
	}
	if m.OnlineStatus == "" {
		m.OnlineStatus = "offline"
	}
	if h.DB.Create(&m).Error != nil {
		resp.Fail(c, 400, "模型档案保存失败")
		return
	}
	resp.OK(c, m)
}
func (h *Handler) updateModel(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		resp.Fail(c, 400, "模型编号无效")
		return
	}
	var old HydModel
	if httputil.ApplyPlantScope(h.DB.Model(&HydModel{}), "plant_id", plantIDs(c)).First(&old, id).Error != nil {
		resp.Fail(c, 404, "模型不存在")
		return
	}
	var in HydModel
	if !decode(c, &in) {
		return
	}
	if in.PlantID != 0 && in.PlantID != old.PlantID && failPlant(c, in.PlantID) {
		return
	}
	if in.PlantID == 0 {
		in.PlantID = old.PlantID
	}
	limit := in.RMSELimit
	if limit <= 0 {
		limit = old.RMSELimit
	}
	if h.DB.Model(&old).Updates(map[string]any{"plant_id": in.PlantID, "model_code": in.ModelCode, "model_name": in.ModelName, "gis_snapshot_version": in.GISSnapshotVersion, "engine_type": in.EngineType, "rmse_limit": limit, "note": in.Note}).Error != nil {
		resp.Fail(c, 400, "模型档案更新失败")
		return
	}
	h.DB.First(&old, id)
	resp.OK(c, old)
}
func (h *Handler) listNodes(c *gin.Context) {
	q := httputil.ApplyPlantScope(h.DB.Model(&HydNode{}), "plant_id", plantIDs(c))
	if p, ok := queryPlant(c); ok {
		if failPlant(c, p) {
			return
		}
		q = q.Where("plant_id = ?", p)
	}
	if v := c.Query("modelId"); v != "" {
		q = q.Where("hyd_model_id = ?", v)
	}
	var rows []HydNode
	if q.Order("id asc").Find(&rows).Error != nil {
		resp.Fail(c, 500, "节点查询失败")
		return
	}
	resp.OK(c, rows)
}

func (h *Handler) listModelNodes(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		resp.Fail(c, 400, "模型编号无效")
		return
	}
	if _, _, _, ok = h.loadHyd(c, id); !ok {
		resp.Fail(c, 404, "模型不存在")
		return
	}
	var rows []HydNode
	if err := httputil.ApplyPlantScope(h.DB.Model(&HydNode{}), "plant_id", plantIDs(c)).Where("hyd_model_id = ?", id).Order("id asc").Find(&rows).Error; err != nil {
		resp.Fail(c, 500, "节点查询失败")
		return
	}
	resp.OK(c, rows)
}
func (h *Handler) createNode(c *gin.Context) {
	var n HydNode
	if !decode(c, &n) {
		return
	}
	if failPlant(c, n.PlantID) {
		return
	}
	if n.NodeCode == "" {
		resp.Fail(c, 400, "节点编码不能为空")
		return
	}
	if h.DB.Create(&n).Error != nil {
		resp.Fail(c, 400, "节点保存失败")
		return
	}
	resp.OK(c, n)
}
func (h *Handler) updateNode(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		resp.Fail(c, 400, "节点编号无效")
		return
	}
	var old HydNode
	if httputil.ApplyPlantScope(h.DB.Model(&HydNode{}), "plant_id", plantIDs(c)).First(&old, id).Error != nil {
		resp.Fail(c, 404, "节点不存在")
		return
	}
	var in HydNode
	if !decode(c, &in) {
		return
	}
	if in.PlantID != 0 && in.PlantID != old.PlantID && failPlant(c, in.PlantID) {
		return
	}
	if h.DB.Model(&old).Updates(map[string]any{"node_code": in.NodeCode, "node_name": in.NodeName, "elevation_m": in.ElevationM, "base_demand_m3s": in.BaseDemandM3S, "observed_head_m": in.ObservedHeadM, "is_source": in.IsSource}).Error != nil {
		resp.Fail(c, 400, "节点更新失败")
		return
	}
	h.DB.First(&old, id)
	resp.OK(c, old)
}
func (h *Handler) listPipes(c *gin.Context) {
	q := httputil.ApplyPlantScope(h.DB.Model(&HydPipe{}), "plant_id", plantIDs(c))
	if p, ok := queryPlant(c); ok {
		if failPlant(c, p) {
			return
		}
		q = q.Where("plant_id = ?", p)
	}
	if v := c.Query("modelId"); v != "" {
		q = q.Where("hyd_model_id = ?", v)
	}
	var rows []HydPipe
	if q.Order("id asc").Find(&rows).Error != nil {
		resp.Fail(c, 500, "管段查询失败")
		return
	}
	resp.OK(c, rows)
}

func (h *Handler) listModelPipes(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		resp.Fail(c, 400, "模型编号无效")
		return
	}
	if _, _, _, ok = h.loadHyd(c, id); !ok {
		resp.Fail(c, 404, "模型不存在")
		return
	}
	var rows []HydPipe
	if err := httputil.ApplyPlantScope(h.DB.Model(&HydPipe{}), "plant_id", plantIDs(c)).Where("hyd_model_id = ?", id).Order("id asc").Find(&rows).Error; err != nil {
		resp.Fail(c, 500, "管段查询失败")
		return
	}
	resp.OK(c, rows)
}
func (h *Handler) createPipe(c *gin.Context) {
	var p HydPipe
	if !decode(c, &p) {
		return
	}
	if failPlant(c, p.PlantID) {
		return
	}
	if p.Roughness <= 0 {
		p.Roughness = 130
	}
	if p.Status == "" {
		p.Status = "open"
	}
	if h.DB.Create(&p).Error != nil {
		resp.Fail(c, 400, "管段保存失败")
		return
	}
	resp.OK(c, p)
}
func (h *Handler) updatePipe(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		resp.Fail(c, 400, "管段编号无效")
		return
	}
	var old HydPipe
	if httputil.ApplyPlantScope(h.DB.Model(&HydPipe{}), "plant_id", plantIDs(c)).First(&old, id).Error != nil {
		resp.Fail(c, 404, "管段不存在")
		return
	}
	var in HydPipe
	if !decode(c, &in) {
		return
	}
	if in.PlantID != 0 && in.PlantID != old.PlantID && failPlant(c, in.PlantID) {
		return
	}
	if h.DB.Model(&old).Updates(map[string]any{"pipe_code": in.PipeCode, "pipe_name": in.PipeName, "upstream_node": in.UpstreamNode, "downstream_node": in.DownstreamNode, "length_m": in.LengthM, "diameter_mm": in.DiameterMM, "flow_m3s": in.FlowM3S, "roughness": in.Roughness, "status": in.Status}).Error != nil {
		resp.Fail(c, 400, "管段更新失败")
		return
	}
	h.DB.First(&old, id)
	resp.OK(c, old)
}
func (h *Handler) loadHyd(c *gin.Context, id uint) (HydModel, []HydNode, []HydPipe, bool) {
	var m HydModel
	if httputil.ApplyPlantScope(h.DB.Model(&HydModel{}), "plant_id", plantIDs(c)).First(&m, id).Error != nil {
		return m, nil, nil, false
	}
	var ns []HydNode
	var ps []HydPipe
	h.DB.Where("plant_id = ? AND hyd_model_id = ?", m.PlantID, id).Find(&ns)
	h.DB.Where("plant_id = ? AND hyd_model_id = ?", m.PlantID, id).Find(&ps)
	return m, ns, ps, true
}
func (h *Handler) calibrate(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		resp.Fail(c, 400, "模型编号无效")
		return
	}
	m, ns, ps, ok := h.loadHyd(c, id)
	if !ok {
		resp.Fail(c, 404, "模型不存在")
		return
	}
	if strings.TrimSpace(m.GISSnapshotVersion) == "" {
		resp.Fail(c, 400, "未绑定 GIS 拓扑快照，禁止率定和在线投运")
		return
	}
	r := CalculateHydraulic(m, ns, ps, "calibration")
	now := time.Now()
	if m.RMSELimit <= 0 {
		m.RMSELimit = DefaultRMSELimit
	}
	m.CalibrationRMSE = r.RMSE
	m.CalibrationStatus = "qualified"
	if r.RMSE > m.RMSELimit {
		m.CalibrationStatus = "failed"
	}
	m.LastCalibratedAt = &now
	if OnlineEligible(m) {
		m.OnlineStatus = "online"
	} else {
		m.OnlineStatus = "offline"
	}
	h.DB.Model(&HydModel{}).Where("id = ?", m.ID).Updates(map[string]any{"calibration_rmse": m.CalibrationRMSE, "calibration_status": m.CalibrationStatus, "last_calibrated_at": m.LastCalibratedAt, "online_status": m.OnlineStatus, "rmse_limit": m.RMSELimit})
	for i := range ns {
		if v, yes := r.Pressures[ns[i].NodeCode]; yes {
			h.DB.Model(&HydNode{}).Where("id = ?", ns[i].ID).Update("calculated_head_m", v)
		}
	}
	run := HydRun{PlantID: m.PlantID, HydModelID: m.ID, RunCode: fmt.Sprintf("CAL-%d", now.UnixNano()), RunType: "calibration", RMSE: r.RMSE, PressureDropM: r.DropM, AffectedNodes: r.Affected, ResultStatus: m.CalibrationStatus, PressureJSON: marshalFloatMap(r.Pressures), StartedAt: &now, FinishedAt: &now, Operator: mw.Get(c).Role}
	h.DB.Create(&run)
	resp.OK(c, gin.H{"model": m, "run": run, "pressures": r.Pressures})
}
func (h *Handler) runModel(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		resp.Fail(c, 400, "模型编号无效")
		return
	}
	m, ns, ps, ok := h.loadHyd(c, id)
	if !ok {
		resp.Fail(c, 404, "模型不存在")
		return
	}
	var in struct {
		RunType  string
		Scenario string
	}
	if !decode(c, &in) {
		return
	}
	if in.RunType == "" {
		in.RunType = "burst"
	}
	r := CalculateHydraulic(m, ns, ps, in.RunType)
	now := time.Now()
	run := HydRun{PlantID: m.PlantID, HydModelID: m.ID, RunCode: fmt.Sprintf("RUN-%d", now.UnixNano()), RunType: in.RunType, Scenario: in.Scenario, RMSE: r.RMSE, PressureDropM: r.DropM, AffectedNodes: r.Affected, ResultStatus: "completed", PressureJSON: marshalFloatMap(r.Pressures), StartedAt: &now, FinishedAt: &now, Operator: mw.Get(c).Role}
	if h.DB.Create(&run).Error != nil {
		resp.Fail(c, 400, "水力运行记录保存失败")
		return
	}
	resp.OK(c, gin.H{"run": run, "pressures": r.Pressures})
}
func applyQueryPlant(c *gin.Context, q *gorm.DB) (*gorm.DB, bool) {
	raw := strings.TrimSpace(c.Query("plantId"))
	if raw == "" {
		return q, true
	}
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
		return nil, false
	}
	if failPlant(c, uint(id)) {
		return nil, false
	}
	return q.Where("plant_id = ?", uint(id)), true
}

func (h *Handler) listRuns(c *gin.Context) {
	q, ok := applyQueryPlant(c, httputil.ApplyPlantScope(h.DB.Model(&HydRun{}), "plant_id", plantIDs(c)))
	if !ok {
		return
	}
	if v := c.Query("modelId"); v != "" {
		q = q.Where("hyd_model_id = ?", v)
	}
	var rows []HydRun
	if q.Order("id desc").Find(&rows).Error != nil {
		resp.Fail(c, 500, "运行记录查询失败")
		return
	}
	resp.OK(c, rows)
}

func (h *Handler) listModelRuns(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		resp.Fail(c, 400, "模型编号无效")
		return
	}
	var rows []HydRun
	if err := httputil.ApplyPlantScope(h.DB.Model(&HydRun{}), "plant_id", plantIDs(c)).Where("hyd_model_id = ?", id).Order("id desc").Find(&rows).Error; err != nil {
		resp.Fail(c, 500, "运行记录查询失败")
		return
	}
	resp.OK(c, rows)
}
func (h *Handler) overview(c *gin.Context) {
	qm, ok := applyQueryPlant(c, httputil.ApplyPlantScope(h.DB.Model(&HydModel{}), "plant_id", plantIDs(c)))
	if !ok {
		return
	}
	qr, ok := applyQueryPlant(c, httputil.ApplyPlantScope(h.DB.Model(&HydRun{}), "plant_id", plantIDs(c)))
	if !ok {
		return
	}
	var a, b int64
	qm.Count(&a)
	qr.Count(&b)
	resp.OK(c, gin.H{"modelCount": a, "runCount": b})
}
func marshalFloatMap(v map[string]float64) string { b, _ := json.Marshal(v); return string(b) }

func (h *Handler) network(c *gin.Context, id uint) (DQNetwork, []DQSample, bool) {
	var n DQNetwork
	if httputil.ApplyPlantScope(h.DB.Model(&DQNetwork{}), "plant_id", plantIDs(c)).First(&n, id).Error != nil {
		return n, nil, false
	}
	var s []DQSample
	h.DB.Where("plant_id = ? AND network_id = ?", n.PlantID, id).Find(&s)
	return n, s, true
}
func (h *Handler) listNetworks(c *gin.Context) {
	q := httputil.ApplyPlantScope(h.DB.Model(&DQNetwork{}), "plant_id", plantIDs(c))
	if p, ok := queryPlant(c); ok {
		if failPlant(c, p) {
			return
		}
		q = q.Where("plant_id = ?", p)
	}
	var rows []DQNetwork
	if q.Order("id desc").Find(&rows).Error != nil {
		resp.Fail(c, 500, "直饮水管网查询失败")
		return
	}
	resp.OK(c, rows)
}
func (h *Handler) createNetwork(c *gin.Context) {
	var n DQNetwork
	if !decode(c, &n) {
		return
	}
	if failPlant(c, n.PlantID) {
		return
	}
	if n.FlushCycleDays <= 0 {
		n.FlushCycleDays = 7
	}
	if n.SampleCycleDays <= 0 {
		n.SampleCycleDays = 7
	}
	if n.QualityStatus == "" {
		n.QualityStatus = "blocked"
	}
	if n.PublishedStatus == "" {
		n.PublishedStatus = "blocked"
	}
	if h.DB.Create(&n).Error != nil {
		resp.Fail(c, 400, "直饮水管网保存失败")
		return
	}
	resp.OK(c, n)
}
func (h *Handler) updateNetwork(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		resp.Fail(c, 400, "管网编号无效")
		return
	}
	n, _, ok := h.network(c, id)
	if !ok {
		resp.Fail(c, 404, "直饮水管网不存在")
		return
	}
	var in DQNetwork
	if !decode(c, &in) {
		return
	}
	if in.PlantID != 0 && in.PlantID != n.PlantID && failPlant(c, in.PlantID) {
		return
	}
	if h.DB.Model(&n).Updates(map[string]any{"network_name": in.NetworkName, "pipe_segment": in.PipeSegment, "flush_cycle_days": in.FlushCycleDays, "sample_cycle_days": in.SampleCycleDays, "flush_completed": in.FlushCompleted, "last_flush_at": in.LastFlushAt, "note": in.Note}).Error != nil {
		resp.Fail(c, 400, "直饮水管网更新失败")
		return
	}
	h.DB.First(&n, id)
	resp.OK(c, n)
}
func (h *Handler) publishNetwork(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		resp.Fail(c, 400, "管网编号无效")
		return
	}
	n, s, ok := h.network(c, id)
	if !ok {
		resp.Fail(c, 404, "直饮水管网不存在")
		return
	}
	if err := gateError(n, s); err != nil {
		h.DB.Model(&n).Updates(map[string]any{"quality_status": "blocked", "published_status": "blocked"})
		resp.Fail(c, 400, err.Error())
		return
	}
	h.DB.Model(&n).Updates(map[string]any{"quality_status": "qualified", "published_status": "drinkable"})
	h.DB.First(&n, id)
	resp.OK(c, n)
}
func (h *Handler) listSamples(c *gin.Context) {
	q, ok := applyQueryPlant(c, httputil.ApplyPlantScope(h.DB.Model(&DQSample{}), "plant_id", plantIDs(c)))
	if !ok {
		return
	}
	if v := c.Query("networkId"); v != "" {
		q = q.Where("network_id = ?", v)
	}
	var rows []DQSample
	if q.Order("sampled_at desc").Find(&rows).Error != nil {
		resp.Fail(c, 500, "水质采样查询失败")
		return
	}
	resp.OK(c, rows)
}
func (h *Handler) createSample(c *gin.Context) {
	var s DQSample
	if !decode(c, &s) {
		return
	}
	if failPlant(c, s.PlantID) {
		return
	}
	if s.SampledAt.IsZero() {
		s.SampledAt = time.Now()
	}
	s.TurbidityNTU = httputil.Round2(s.TurbidityNTU)
	s.ColonyCFU = httputil.Round2(s.ColonyCFU)
	s.OxygenDemandMgL = httputil.Round2(s.OxygenDemandMgL)
	s.ResidualChlorineMgL = httputil.Round2(s.ResidualChlorineMgL)
	s.Pass = s.ColonyCFU <= 100 && s.TurbidityNTU <= 0.3 && s.OxygenDemandMgL <= 2 && s.ResidualChlorineMgL >= 0.05 && s.ResidualChlorineMgL <= 2
	if s.Pass {
		s.LabStatus = "qualified"
	} else {
		s.LabStatus = "failed"
		s.FailureReason = "菌落、浊度、耗氧量或余氯未达标"
	}
	if s.SampleCode == "" {
		s.SampleCode = fmt.Sprintf("DQ-%d", time.Now().UnixNano())
	}
	if h.DB.Create(&s).Error != nil {
		resp.Fail(c, 400, "水质采样保存失败")
		return
	}
	var network DQNetwork
	if h.DB.Where("id = ? AND plant_id = ?", s.NetworkID, s.PlantID).First(&network).Error != nil {
		resp.Fail(c, 404, "直饮水管网不存在")
		return
	}
	updates := map[string]any{"quality_status": map[bool]string{true: "qualified", false: "blocked"}[s.Pass]}
	if !s.Pass {
		updates["published_status"] = "blocked"
	}
	h.DB.Model(&network).Updates(updates)
	resp.OK(c, s)
}
func (h *Handler) listSubscriptions(c *gin.Context) {
	q, ok := applyQueryPlant(c, httputil.ApplyPlantScope(h.DB.Model(&DQSubscription{}), "plant_id", plantIDs(c)))
	if !ok {
		return
	}
	if v := c.Query("networkId"); v != "" {
		q = q.Where("network_id = ?", v)
	}
	var rows []DQSubscription
	if q.Order("id desc").Find(&rows).Error != nil {
		resp.Fail(c, 500, "订阅查询失败")
		return
	}
	resp.OK(c, rows)
}

func (h *Handler) updateSample(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		resp.Fail(c, 400, "采样编号无效")
		return
	}
	var old DQSample
	if httputil.ApplyPlantScope(h.DB.Model(&DQSample{}), "plant_id", plantIDs(c)).First(&old, id).Error != nil {
		resp.Fail(c, 404, "水质采样不存在")
		return
	}
	var in DQSample
	if !decode(c, &in) {
		return
	}
	if in.PlantID != 0 && in.PlantID != old.PlantID && failPlant(c, in.PlantID) {
		return
	}
	if in.SampledAt.IsZero() {
		in.SampledAt = old.SampledAt
	}
	in.Pass = in.ColonyCFU <= 100 && in.TurbidityNTU <= 0.3 && in.OxygenDemandMgL <= 2 && in.ResidualChlorineMgL >= 0.05 && in.ResidualChlorineMgL <= 2
	status := "failed"
	if in.Pass {
		status = "qualified"
	}
	h.DB.Model(&old).Updates(map[string]any{"sampled_at": in.SampledAt, "colony_cfu": httputil.Round2(in.ColonyCFU), "turbidity_ntu": httputil.Round2(in.TurbidityNTU), "oxygen_demand_mg_l": httputil.Round2(in.OxygenDemandMgL), "residual_chlorine_mg_l": httputil.Round2(in.ResidualChlorineMgL), "pass": in.Pass, "lab_status": status, "failure_reason": in.FailureReason})
	h.DB.First(&old, id)
	if !in.Pass {
		h.DB.Model(&DQNetwork{}).Where("id = ? AND plant_id = ?", old.NetworkID, old.PlantID).Updates(map[string]any{"quality_status": "blocked", "published_status": "blocked"})
	}
	resp.OK(c, old)
}
func (h *Handler) createSubscription(c *gin.Context) {
	var s DQSubscription
	if !decode(c, &s) {
		return
	}
	if failPlant(c, s.PlantID) {
		return
	}
	n, samples, ok := h.network(c, s.NetworkID)
	if !ok || n.PlantID != s.PlantID {
		resp.Fail(c, 404, "直饮水管网不存在")
		return
	}
	if s.BillingStatus == "billing" {
		if err := gateError(n, samples); err != nil {
			resp.Fail(c, 400, err.Error())
			return
		}
	}
	if s.SubscriptionNo == "" {
		s.SubscriptionNo = fmt.Sprintf("SUB-%d", time.Now().UnixNano())
	}
	if s.Status == "" {
		s.Status = "active"
	}
	if s.StartedAt == nil {
		now := time.Now()
		s.StartedAt = &now
	}
	if h.DB.Create(&s).Error != nil {
		resp.Fail(c, 400, "订阅保存失败")
		return
	}
	resp.OK(c, s)
}

func (h *Handler) updateSubscription(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		resp.Fail(c, 400, "订阅编号无效")
		return
	}
	var old DQSubscription
	if httputil.ApplyPlantScope(h.DB.Model(&DQSubscription{}), "plant_id", plantIDs(c)).First(&old, id).Error != nil {
		resp.Fail(c, 404, "订阅不存在")
		return
	}
	var in DQSubscription
	if !decode(c, &in) {
		return
	}
	if in.BillingStatus == "billing" {
		n, ss, found := h.network(c, old.NetworkID)
		if !found {
			resp.Fail(c, 404, "直饮水管网不存在")
			return
		}
		if err := gateError(n, ss); err != nil {
			resp.Fail(c, 400, err.Error())
			return
		}
	}
	h.DB.Model(&old).Updates(map[string]any{"customer_name": in.CustomerName, "customer_code": in.CustomerCode, "billing_status": in.BillingStatus, "status": in.Status, "blocked_reason": in.BlockedReason})
	h.DB.First(&old, id)
	resp.OK(c, old)
}
func (h *Handler) dqOverview(c *gin.Context) {
	qn, ok := applyQueryPlant(c, httputil.ApplyPlantScope(h.DB.Model(&DQNetwork{}), "plant_id", plantIDs(c)))
	if !ok {
		return
	}
	qs, ok := applyQueryPlant(c, httputil.ApplyPlantScope(h.DB.Model(&DQSample{}), "plant_id", plantIDs(c)))
	if !ok {
		return
	}
	qsub, ok := applyQueryPlant(c, httputil.ApplyPlantScope(h.DB.Model(&DQSubscription{}), "plant_id", plantIDs(c)))
	if !ok {
		return
	}
	var a, b, d int64
	qn.Count(&a)
	qs.Count(&b)
	qsub.Count(&d)
	resp.OK(c, gin.H{"networkCount": a, "sampleCount": b, "subscriptionCount": d})
}
