package sitehse

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }
type actionInput struct {
	Expert      string `json:"expert"`
	Opinion     string `json:"opinion"`
	ApprovalDoc string `json:"approvalDoc"`
	Note        string `json:"note"`
	Verifier    string `json:"verifier"`
}
type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func fail(c *gin.Context, err error) {
	code := http.StatusInternalServerError
	msg := "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, msg = re.status, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = 404, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func allowed(c *gin.Context, id uint) error {
	if !httputil.ContainsPlant(mw.Get(c).PlantIDs, id) {
		return requestError{403, "无权访问该厂站数据"}
	}
	return nil
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func recordID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) transaction(c *gin.Context, fn func(*gorm.DB, uint) error) {
	id, err := recordID(c)
	if err == nil {
		err = h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error { return fn(tx, id) })
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"message": "操作成功"})
}

// Register 初始化独立领域表并挂载路由，不自动写入演示数据。
func Register(g *gin.RouterGroup, db *gorm.DB, seedDemo bool) {
	h := &Handler{DB: db}
	var schemaErr error
	if seedDemo {
		schemaErr = PolishDemoData(db)
	} else {
		schemaErr = EnsureSchema(db)
	}
	g.Use(func(c *gin.Context) {
		if schemaErr != nil {
			resp.Fail(c, 500, "工地安全领域初始化失败")
			return
		}
		c.Next()
	})
	g.GET("/elements", func(c *gin.Context) {
		if _, err := h.scope(c); err != nil {
			fail(c, err)
			return
		}
		resp.OK(c, gin.H{"list": Elements})
	})
	g.GET("/projects", h.projects)
	g.POST("/projects", h.createProject)
	g.PUT("/projects/:id/:action", h.projectAction)
	g.GET("/readings", h.readings)
	g.POST("/readings", h.createReading)
	g.GET("/environments", h.environments)
	g.POST("/environments", h.createEnvironment)
	g.GET("/assessments", h.assessments)
	g.POST("/assessments", h.createAssessment)
	g.PUT("/assessments/:id/submit", h.submit)
	g.GET("/issues", h.issues)
	g.POST("/issues", h.createIssue)
	g.PUT("/issues/:id/close", h.closeIssue)
	g.GET("/reviews", h.reviews)
	g.POST("/reviews", h.createReview)
}
func (h *Handler) scope(c *gin.Context) (*gorm.DB, error) {
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()), "", mw.Get(c).PlantIDs)
	if raw := c.Query("plantId"); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if e = allowed(c, uint(n)); e != nil {
			return nil, e
		}
		q = q.Where("plant_id = ?", n)
	}
	return q, nil
}
func (h *Handler) list(c *gin.Context, rows any) {
	q, err := h.scope(c)
	if err == nil {
		err = q.Order("id DESC").Find(rows).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}
func (h *Handler) projects(c *gin.Context)     { rows := []Project{}; h.list(c, &rows) }
func (h *Handler) readings(c *gin.Context)     { rows := []Reading{}; h.list(c, &rows) }
func (h *Handler) environments(c *gin.Context) { rows := []Environment{}; h.list(c, &rows) }
func (h *Handler) assessments(c *gin.Context)  { rows := []Assessment{}; h.list(c, &rows) }
func (h *Handler) issues(c *gin.Context)       { rows := []Issue{}; h.list(c, &rows) }
func (h *Handler) reviews(c *gin.Context)      { rows := []Review{}; h.list(c, &rows) }
func (h *Handler) createProject(c *gin.Context) {
	var in Project
	if !bind(c, &in) {
		return
	}
	if err := allowed(c, in.PlantID); err != nil {
		fail(c, err)
		return
	}
	if strings.TrimSpace(in.Name) == "" || (in.Kind != "深基坑" && in.Kind != "高支模" && in.Kind != "起重吊装") || !finite(in.DisplacementLimit) || !finite(in.SettlementLimit) || !finite(in.WaterLimit) || in.DisplacementLimit <= 0 || in.SettlementLimit <= 0 || in.WaterLimit <= 0 {
		fail(c, invalid("请填写工程名称、危大类型和正数监测控制值"))
		return
	}
	p := Project{PlantID: in.PlantID, Name: in.Name, Kind: in.Kind, Status: "待论证", DisplacementLimit: in.DisplacementLimit, SettlementLimit: in.SettlementLimit, WaterLimit: in.WaterLimit}
	if err := h.DB.Create(&p).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, p)
}
func (h *Handler) projectAction(c *gin.Context) {
	var in actionInput
	if !bind(c, &in) {
		return
	}
	h.transaction(c, func(tx *gorm.DB, id uint) error {
		var p Project
		if err := lock(tx).First(&p, id).Error; err != nil {
			return err
		}
		if err := allowed(c, p.PlantID); err != nil {
			return err
		}
		return projectAction(tx, &p, c.Param("action"), in)
	})
}
func (h *Handler) createReading(c *gin.Context) {
	var in Reading
	if !bind(c, &in) {
		return
	}
	var out Reading
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var p Project
		if err := lock(tx).First(&p, in.ProjectID).Error; err != nil {
			return err
		}
		if err := allowed(c, p.PlantID); err != nil {
			return err
		}
		out = Reading{Displacement: in.Displacement, Settlement: in.Settlement, Water: in.Water, Retest: in.Retest}
		return recordReading(tx, &p, &out)
	})
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, out)
}
func (h *Handler) createEnvironment(c *gin.Context) {
	var in Environment
	if !bind(c, &in) {
		return
	}
	if err := allowed(c, in.PlantID); err != nil {
		fail(c, err)
		return
	}
	if strings.TrimSpace(in.Location) == "" || !finite(in.PM10) || !finite(in.Noise) || !finite(in.PM10Limit) || !finite(in.NoiseLimit) || in.PM10 < 0 || in.Noise < 0 || in.PM10Limit <= 0 || in.NoiseLimit <= 0 {
		fail(c, invalid("请填写监测位置、非负监测值和正数限值"))
		return
	}
	r := Environment{PlantID: in.PlantID, Location: in.Location, PM10: in.PM10, Noise: in.Noise, PM10Limit: in.PM10Limit, NoiseLimit: in.NoiseLimit, Status: "正常"}
	if r.PM10 > r.PM10Limit || r.Noise > r.NoiseLimit {
		r.Status = "已联动"
		r.SprayOrder = "超标联动：下达喷淋降尘指令；噪声超标同时通知现场降噪"
	}
	if err := h.DB.Create(&r).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createAssessment(c *gin.Context) {
	var in Assessment
	if !bind(c, &in) {
		return
	}
	if err := allowed(c, in.PlantID); err != nil {
		fail(c, err)
		return
	}
	n, err := score(in.ScoresJSON)
	if err != nil {
		fail(c, err)
		return
	}
	if in.Year < 2000 || in.Year > 2100 || strings.TrimSpace(in.Evaluator) == "" {
		fail(c, invalid("请填写有效年度和自评人"))
		return
	}
	a := Assessment{PlantID: in.PlantID, Year: in.Year, Evaluator: in.Evaluator, ScoresJSON: in.ScoresJSON, Score: n, Status: "自评中"}
	if err := h.DB.Create(&a).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, a)
}
func (h *Handler) createIssue(c *gin.Context) {
	var in Issue
	if !bind(c, &in) {
		return
	}
	if in.Element < 0 || in.Element >= 8 || strings.TrimSpace(in.Description) == "" || strings.TrimSpace(in.Owner) == "" || !finite(in.Deduction) || in.Deduction < 0 || in.Deduction > 12.5 {
		fail(c, invalid("请填写有效核心要素、扣分、问题和责任人"))
		return
	}
	var out Issue
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var a Assessment
		if err := lock(tx).First(&a, in.AssessmentID).Error; err != nil {
			return err
		}
		if err := allowed(c, a.PlantID); err != nil {
			return err
		}
		out = Issue{PlantID: a.PlantID, AssessmentID: a.ID, Element: in.Element, Description: in.Description, Owner: in.Owner, Deduction: in.Deduction, Veto: in.Veto, Status: "待整改"}
		if err := tx.Create(&out).Error; err != nil {
			return err
		}
		a.Status = "整改中"
		return refreshAssessment(tx, &a)
	})
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, out)
}
func (h *Handler) closeIssue(c *gin.Context) {
	var in actionInput
	if !bind(c, &in) {
		return
	}
	if strings.TrimSpace(in.Note) == "" || strings.TrimSpace(in.Verifier) == "" {
		fail(c, invalid("请填写整改措施和销号核验人"))
		return
	}
	h.transaction(c, func(tx *gorm.DB, id uint) error {
		var i Issue
		if err := tx.First(&i, id).Error; err != nil {
			return err
		}
		if err := allowed(c, i.PlantID); err != nil {
			return err
		}
		var a Assessment
		if err := lock(tx).First(&a, i.AssessmentID).Error; err != nil {
			return err
		}
		if err := tx.First(&i, id).Error; err != nil {
			return err
		}
		if i.Status == "已销号" {
			return invalid("该问题已销号")
		}
		i.Status = "已销号"
		i.Remedy = in.Note
		i.Verifier = in.Verifier
		if err := tx.Save(&i).Error; err != nil {
			return err
		}
		return refreshAssessment(tx, &a)
	})
}
func (h *Handler) submit(c *gin.Context) {
	h.transaction(c, func(tx *gorm.DB, id uint) error {
		var a Assessment
		if err := lock(tx).First(&a, id).Error; err != nil {
			return err
		}
		if err := allowed(c, a.PlantID); err != nil {
			return err
		}
		if a.Status == "已申报" {
			return invalid("已申报，请勿重复提交")
		}
		if err := reviewGate(tx, &a); err != nil {
			return err
		}
		a.Status = "已申报"
		return tx.Save(&a).Error
	})
}
func (h *Handler) createReview(c *gin.Context) {
	var in Review
	if !bind(c, &in) {
		return
	}
	if strings.TrimSpace(in.Reviewer) == "" || strings.TrimSpace(in.Conclusion) == "" || in.Year < 2000 || in.Year > 2100 {
		fail(c, invalid("请填写复评年度、复评人和结论"))
		return
	}
	var out Review
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var a Assessment
		if err := lock(tx).First(&a, in.AssessmentID).Error; err != nil {
			return err
		}
		if err := allowed(c, a.PlantID); err != nil {
			return err
		}
		if in.Year < a.Year {
			return invalid("复评年度不得早于自评年度")
		}
		if a.Status != "已申报" {
			return invalid("请先完成一级达标申报")
		}
		if err := reviewGate(tx, &a); err != nil {
			return err
		}
		var n int64
		if err := tx.Model(&Review{}).Where("plant_id = ? AND year = ?", a.PlantID, in.Year).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return invalid("该厂站本年度已留存复评记录")
		}
		out = Review{PlantID: a.PlantID, AssessmentID: a.ID, Year: in.Year, Score: a.Score, Reviewer: in.Reviewer, Conclusion: in.Conclusion, Status: "持续达标"}
		return tx.Create(&out).Error
	})
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, out)
}
