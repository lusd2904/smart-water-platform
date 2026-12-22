package pipedisinf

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

// Handler 提供供水管网试压消毒浸泡、连续两次水质化验门禁与并网三方双签 HTTP 处理器。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t86-pipe-disinf 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/sections", h.listSections)
	g.POST("/sections", h.createSection)
	g.GET("/tests", h.listTests)
	g.POST("/tests", h.createTest)
	g.GET("/samples", h.listSamples)
	g.POST("/samples", h.createSample)
	g.GET("/permits", h.listPermits)
	g.POST("/permits", h.createPermit)
	g.PUT("/permits/:id/approve", h.approvePermit)
	g.PUT("/permits/:id/reject", h.rejectPermit)
}

func (h *Handler) bizScope(c *gin.Context) *mw.Scope {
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

func (h *Handler) plantIDs(c *gin.Context) []uint {
	sc := h.bizScope(c)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if h.DB == nil || !h.DB.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		if h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error != nil {
			return nil
		}
		return ids
	}
	return sc.PlantIDs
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
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isDuplicateErr(err) {
		code, msg = http.StatusConflict, "单号或编号已存在"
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

func parseID(c *gin.Context) (uint, error) {
	n, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 32)
	if err != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

func parseTimeField(raw string, required bool, label string) (*time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		if required {
			return nil, invalid(label + "不能为空")
		}
		return nil, nil
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if ts, err := time.Parse(layout, s); err == nil {
			u := ts.UTC()
			return &u, nil
		}
	}
	return nil, invalid(label + "格式无效，请使用 ISO-8601 时间格式")
}

// query 构建带厂站隔离的读查询（仅供 GET 列表接口使用，写接口严禁调用）。
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	if h.bizScope(c) == nil {
		return nil, denied("无权访问该水厂数据")
	}
	ids := h.plantIDs(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("水厂编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, denied("无权访问该水厂数据")
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}

func listRecords[T any](h *Handler, c *gin.Context, m any, filterFn func(*gorm.DB) (*gorm.DB, error)) {
	q, err := h.query(c, m)
	if err != nil {
		fail(c, err)
		return
	}
	if filterFn != nil {
		q, err = filterFn(q)
		if err != nil {
			fail(c, err)
			return
		}
	}
	out := make([]T, 0)
	if err := q.Order("id DESC").Find(&out).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func parseSectionQuery(c *gin.Context, q *gorm.DB) (*gorm.DB, error) {
	if raw := strings.TrimSpace(c.Query("sectionId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("管段编号参数无效")
		}
		q = q.Where("section_id = ?", uint(n))
	}
	return q, nil
}

func (h *Handler) listSections(c *gin.Context) {
	listRecords[PipeSection](h, c, &PipeSection{}, func(q *gorm.DB) (*gorm.DB, error) {
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			if !validSectionStatus(st) {
				return nil, invalid("管段状态参数无效")
			}
			q = q.Where("status = ?", st)
		}
		return q, nil
	})
}

func (h *Handler) listTests(c *gin.Context) {
	listRecords[PressureDisinf](h, c, &PressureDisinf{}, func(q *gorm.DB) (*gorm.DB, error) {
		return parseSectionQuery(c, q)
	})
}

func (h *Handler) listSamples(c *gin.Context) {
	listRecords[FlushLabSample](h, c, &FlushLabSample{}, func(q *gorm.DB) (*gorm.DB, error) {
		return parseSectionQuery(c, q)
	})
}

func (h *Handler) listPermits(c *gin.Context) {
	listRecords[TieInPermit](h, c, &TieInPermit{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		q, err = parseSectionQuery(c, q)
		if err != nil {
			return nil, err
		}
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			if !validPermitStatus(st) {
				return nil, invalid("许可状态参数无效")
			}
			q = q.Where("status = ?", st)
		}
		return q, nil
	})
}

type createSectionInput struct {
	PlantID     uint    `json:"plantId"`
	SectionCode string  `json:"sectionCode"`
	RoadName    string  `json:"roadName"`
	DNMm        int     `json:"dnMm"`
	LengthM     float64 `json:"lengthM"`
	WorkMpa     float64 `json:"workMpa"`
}

func (h *Handler) createSection(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该水厂数据"))
		return
	}
	var in createSectionInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 {
		fail(c, invalid("归属水厂不能为空"))
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该水厂数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效建档人身份"))
		return
	}
	row := PipeSection{
		PlantID:       in.PlantID,
		SectionCode:   in.SectionCode,
		RoadName:      in.RoadName,
		DNMm:          in.DNMm,
		LengthM:       in.LengthM,
		WorkMpa:       in.WorkMpa,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateSection(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createTestInput struct {
	PlantID     uint     `json:"plantId"`
	SectionID   uint     `json:"sectionId"`
	TestNo      string   `json:"testNo"`
	TestMpa     float64  `json:"testMpa"`
	DropMpa     *float64 `json:"dropMpa"`
	SoakHours   float64  `json:"soakHours"`
	ChlorineMgL *float64 `json:"chlorineMgL"`
	TestedAt    string   `json:"testedAt"`
	Remark      string   `json:"remark"`
}

func (h *Handler) createTest(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该水厂数据"))
		return
	}
	var in createTestInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 {
		fail(c, invalid("归属水厂不能为空"))
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该水厂数据"))
		return
	}
	if in.DropMpa == nil {
		fail(c, invalid("稳压压降（MPa）不能为空"))
		return
	}
	if in.ChlorineMgL == nil {
		fail(c, invalid("消毒液有效氯浓度（mg/L）不能为空"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效检验人身份"))
		return
	}
	testedAt, err := parseTimeField(in.TestedAt, false, "试压消毒完成时间")
	if err != nil {
		fail(c, err)
		return
	}
	row := PressureDisinf{
		PlantID:         in.PlantID,
		SectionID:       in.SectionID,
		TestNo:          in.TestNo,
		TestMpa:         in.TestMpa,
		DropMpa:         *in.DropMpa,
		SoakHours:       in.SoakHours,
		ChlorineMgL:     *in.ChlorineMgL,
		TestedAt:        testedAt,
		Inspector:       name,
		InspectorUserID: uid,
		Remark:          in.Remark,
	}
	if err := CreateTest(h.DB.WithContext(c.Request.Context()), &row, ids, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createSampleInput struct {
	PlantID          uint     `json:"plantId"`
	SectionID        uint     `json:"sectionId"`
	SampleNo         string   `json:"sampleNo"`
	TurbidityNtu     *float64 `json:"turbidityNtu"`
	ResidualClMgL    *float64 `json:"residualClMgL"`
	ColiformDetected bool     `json:"coliformDetected"`
	SampledAt        string   `json:"sampledAt"`
	Remark           string   `json:"remark"`
}

func (h *Handler) createSample(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该水厂数据"))
		return
	}
	var in createSampleInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 {
		fail(c, invalid("归属水厂不能为空"))
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该水厂数据"))
		return
	}
	if in.TurbidityNtu == nil {
		fail(c, invalid("浊度（NTU）不能为空"))
		return
	}
	if in.ResidualClMgL == nil {
		fail(c, invalid("末梢余氯（mg/L）不能为空"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效化验人身份"))
		return
	}
	sampledAt, err := parseTimeField(in.SampledAt, false, "采样化验时间")
	if err != nil {
		fail(c, err)
		return
	}
	row := FlushLabSample{
		PlantID:          in.PlantID,
		SectionID:        in.SectionID,
		SampleNo:         in.SampleNo,
		TurbidityNtu:     *in.TurbidityNtu,
		ResidualClMgL:    *in.ResidualClMgL,
		ColiformDetected: in.ColiformDetected,
		SampledAt:        sampledAt,
		Analyst:          name,
		AnalystUserID:    uid,
		Remark:           in.Remark,
	}
	if err := CreateSample(h.DB.WithContext(c.Request.Context()), &row, ids, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createPermitInput struct {
	PlantID   uint   `json:"plantId"`
	SectionID uint   `json:"sectionId"`
	PermitNo  string `json:"permitNo"`
	TieInNote string `json:"tieInNote"`
}

func (h *Handler) createPermit(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该水厂数据"))
		return
	}
	var in createPermitInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 {
		fail(c, invalid("归属水厂不能为空"))
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该水厂数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效申请人身份"))
		return
	}
	row := TieInPermit{
		PlantID:       in.PlantID,
		SectionID:     in.SectionID,
		PermitNo:      in.PermitNo,
		TieInNote:     in.TieInNote,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreatePermit(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approvePermit(c *gin.Context) {
	// PUT 入口优先检查 scope 与非空厂站范围（否则 403），再校验 id 与 actor，严禁回读 URL query。
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该水厂数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效审批人身份"))
		return
	}
	row, err := ApprovePermit(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type rejectPermitInput struct {
	Reason string `json:"reason"`
	Remark string `json:"remark"`
}

func (h *Handler) rejectPermit(c *gin.Context) {
	// PUT 入口优先检查 scope 与非空厂站范围（否则 403），再校验 id、JSON 与 actor，严禁回读 URL query。
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该水厂数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in rejectPermitInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效审批人身份"))
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = strings.TrimSpace(in.Remark)
	}
	row, err := RejectPermit(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, reason, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
