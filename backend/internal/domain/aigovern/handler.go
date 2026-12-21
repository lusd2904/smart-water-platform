package aigovern

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	"swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

var writeMu sync.Mutex

type Handler struct{ DB *gorm.DB }

func Register(g *gin.RouterGroup, db *gorm.DB) { _ = EnsureSchema(db); (&Handler{DB: db}).routes(g) }
func scopePlantIDs(db *gorm.DB, sc *middleware.Scope) []uint {
	if sc == nil {
		return []uint{}
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if !db.Migrator().HasTable("plants") {
			return []uint{}
		}
		var ids []uint
		if db.Table("plants").Pluck("id", &ids).Error != nil {
			return []uint{}
		}
		return ids
	}
	if len(sc.PlantIDs) == 0 {
		return []uint{}
	}
	return sc.PlantIDs
}
func (h *Handler) db(c *gin.Context) *gorm.DB { return h.DB.WithContext(c.Request.Context()) }
func (h *Handler) allowed(c *gin.Context, plant uint) bool {
	return httputil.ContainsPlant(scopePlantIDs(h.db(c), middleware.Get(c)), plant)
}
func fail(c *gin.Context, code int, msg string) { resp.Fail(c, code, msg) }
func parseID(c *gin.Context) (uint, bool) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	return uint(n), e == nil && n > 0
}
func (h *Handler) list(c *gin.Context, dst any, val any) {
	ids := scopePlantIDs(h.db(c), middleware.Get(c))
	q := httputil.ApplyPlantScope(h.db(c).Model(dst), "plant_id", ids)
	if raw := c.Query("plantId"); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			fail(c, 400, "厂站编号无效")
			return
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			fail(c, 403, "无权访问该厂站数据")
			return
		}
		q = q.Where("plant_id = ?", n)
	}
	if e := q.Order("id DESC").Find(val).Error; e != nil {
		fail(c, 500, "数据库操作失败")
		return
	}
	resp.OK(c, gin.H{"list": val})
}
func (h *Handler) routes(g *gin.RouterGroup) {
	g.GET("/models", func(c *gin.Context) { rows := []AiModelRegistry{}; h.list(c, &AiModelRegistry{}, &rows) })
	g.POST("/models", h.createModel)
	g.GET("/evals", func(c *gin.Context) { rows := []ModelEvalReport{}; h.list(c, &ModelEvalReport{}, &rows) })
	g.POST("/evals", h.createEval)
	g.GET("/rollouts", func(c *gin.Context) { rows := []RolloutDecision{}; h.list(c, &RolloutDecision{}, &rows) })
	g.POST("/rollouts", h.createRollout)
	g.PUT("/rollouts/:id/approve", h.approve)
	g.GET("/circuit-breaks", func(c *gin.Context) { rows := []CircuitBreakEvent{}; h.list(c, &CircuitBreakEvent{}, &rows) })
	g.POST("/circuit-breaks", h.breakCircuit)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func (h *Handler) createModel(c *gin.Context) {
	var x AiModelRegistry
	if !bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		fail(c, 403, "无权访问该厂站数据")
		return
	}
	x.ID = 0
	x.ModelCode = strings.TrimSpace(x.ModelCode)
	x.ModelName = strings.TrimSpace(x.ModelName)
	x.VersionNo = strings.TrimSpace(x.VersionNo)
	x.FilingNo = strings.TrimSpace(x.FilingNo)
	if x.PlantID == 0 || x.ModelCode == "" || x.ModelName == "" || x.VersionNo == "" || x.FilingNo == "" || !scenarioOK(x.Scenario) {
		fail(c, 400, "模型备案信息无效")
		return
	}
	x.Status = "研发中"
	writeMu.Lock()
	defer writeMu.Unlock()
	if e := h.db(c).Transaction(func(tx *gorm.DB) error { return tx.Create(&x).Error }); e != nil {
		fail(c, 500, "数据库操作失败")
		return
	}
	resp.OK(c, x)
}
func scenarioOK(s string) bool {
	return s == "精准曝气" || s == "漏损定位" || s == "需水预测" || s == "智能客服"
}
func (h *Handler) createEval(c *gin.Context) {
	var x ModelEvalReport
	if !bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		fail(c, 403, "无权访问该厂站数据")
		return
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	var out ModelEvalReport
	e := h.db(c).Transaction(func(tx *gorm.DB) error {
		var m AiModelRegistry
		if err := lock(tx).Where("id = ? AND plant_id = ?", x.ModelID, x.PlantID).First(&m).Error; err != nil {
			return err
		}
		if !finite(x.MapePct) || !finite(x.RecallPct) {
			return ErrGate
		}
		actor := httputil.ResolveActor(tx, middleware.Get(c))
		x.ID = 0
		x.EvalNo = strings.TrimSpace(x.EvalNo)
		if x.EvalNo == "" {
			return ErrGate
		}
		x.Passed = evalPassed(x.MapePct, x.RecallPct, x.RedTeamPassed)
		x.Evaluator = actor.Name
		x.EvaluatorUserID = actor.UserID
		now := time.Now()
		x.EvaluatedAt = &now
		if m.Status == "研发中" {
			r := tx.Model(&AiModelRegistry{}).Where("id = ? AND plant_id = ? AND status = ?", m.ID, m.PlantID, "研发中").Update("status", "待评测")
			if r.Error != nil {
				return r.Error
			}
			if r.RowsAffected != 1 {
				return ErrGate
			}
		}
		if err := tx.Create(&x).Error; err != nil {
			return err
		}
		out = x
		return nil
	})
	if e != nil {
		fail(c, 400, "模型不存在或评测数据无效")
		return
	}
	resp.OK(c, out)
}
func (h *Handler) createRollout(c *gin.Context) {
	var x RolloutDecision
	if !bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		fail(c, 403, "无权访问该厂站数据")
		return
	}
	if x.TrafficPct < 1 || x.TrafficPct > 100 {
		fail(c, 400, "流量比例须为1至100")
		return
	}
	if x.ModelID == 0 {
		fail(c, 400, "模型或申请人无效")
		return
	}
	x.ID = 0
	x.DecisionNo = strings.TrimSpace(x.DecisionNo)
	if x.DecisionNo == "" {
		fail(c, 400, "发布单号不能为空")
		return
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	e := h.db(c).Transaction(func(tx *gorm.DB) error {
		var m AiModelRegistry
		if err := lock(tx).Where("id = ? AND plant_id = ?", x.ModelID, x.PlantID).First(&m).Error; err != nil {
			return err
		}
		actor := httputil.ResolveActor(tx, middleware.Get(c))
		if actor.Name == "" {
			return ErrGate
		}
		x.Applicant = actor.Name
		x.ApplicantUserID = actor.UserID
		x.Approver = ""
		x.ApproverUserID = 0
		x.ApprovedAt = nil
		x.Status = "待审批"
		return tx.Create(&x).Error
	})
	if e != nil {
		fail(c, 500, "数据库操作失败")
		return
	}
	resp.OK(c, x)
}
func (h *Handler) approve(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		fail(c, 400, "记录编号无效")
		return
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	e := h.db(c).Transaction(func(tx *gorm.DB) error {
		var r RolloutDecision
		if err := lock(tx).First(&r, id).Error; err != nil {
			return err
		}
		if !httputil.ContainsPlant(scopePlantIDs(tx, middleware.Get(c)), r.PlantID) {
			return errDenied
		}
		var m AiModelRegistry
		if err := lock(tx).Where("id = ? AND plant_id = ?", r.ModelID, r.PlantID).First(&m).Error; err != nil {
			return err
		}
		a := httputil.ResolveActor(tx, middleware.Get(c))
		return approveRollout(tx, &r, &m, a.Name, a.UserID, time.Now())
	})
	if e != nil {
		if e == errDenied {
			fail(c, 403, "无权访问该厂站数据")
		} else {
			fail(c, 400, "发布审批门禁未通过")
		}
		return
	}
	resp.OK(c, gin.H{"message": "发布已生效"})
}

var errDenied = gorm.ErrInvalidDB

func (h *Handler) breakCircuit(c *gin.Context) {
	var x CircuitBreakEvent
	if !bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		fail(c, 403, "无权访问该厂站数据")
		return
	}
	if !finite(x.DriftMetric) || strings.TrimSpace(x.EventNo) == "" || strings.TrimSpace(x.Reason) == "" {
		fail(c, 400, "熔断事件信息无效")
		return
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	e := h.db(c).Transaction(func(tx *gorm.DB) error {
		var m AiModelRegistry
		if err := lock(tx).Where("id = ? AND plant_id = ?", x.ModelID, x.PlantID).First(&m).Error; err != nil {
			return err
		}
		if !httputil.ContainsPlant(scopePlantIDs(tx, middleware.Get(c)), m.PlantID) {
			return errDenied
		}
		a := httputil.ResolveActor(tx, middleware.Get(c))
		x.ID = 0
		x.Operator = a.Name
		x.OperatorUserID = a.UserID
		x.RollbackVersion = m.VersionNo
		now := time.Now()
		x.TriggeredAt = &now
		return tripCircuit(tx, &m, &x)
	})
	if e != nil {
		if e == errDenied {
			fail(c, 403, "无权访问该厂站数据")
		} else {
			fail(c, 400, "熔断失败")
		}
		return
	}
	resp.OK(c, x)
}
