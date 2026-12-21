package citizenopen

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

// Handler 提供水厂公众开放日场次管理、容量原子预约、安全放行双签与科普满意度回访 HTTP 处理器。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t80-citizen-open 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/sessions", h.listSessions)
	g.POST("/sessions", h.createSession)
	g.GET("/bookings", h.listBookings)
	g.POST("/bookings", h.createBooking)
	g.PUT("/bookings/:id/cancel", h.cancelBooking)
	g.GET("/signoffs", h.listSignoffs)
	g.POST("/signoffs", h.createSignoff)
	g.PUT("/signoffs/:id/approve", h.approveSignoff)
	g.GET("/feedbacks", h.listFeedbacks)
	g.POST("/feedbacks", h.createFeedback)
	g.PUT("/feedbacks/:id/archive", h.archiveFeedback)
}

func (h *Handler) bizScope(c *gin.Context) *mw.Scope {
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

func (h *Handler) authorized(c *gin.Context, plantID uint) bool {
	return plantID > 0 && httputil.ContainsPlant(h.plantIDs(c), plantID)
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
		code, msg = http.StatusConflict, "数据冲突，请检查唯一编号或重复记录"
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
	n, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 32)
	if err != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

// scopedListQuery 构建列表查询；非 admin 空范围查询返回空集（empty=true），指定越权厂站返回 403。
func (h *Handler) scopedListQuery(c *gin.Context, m any, allowSessionFilter bool) (*gorm.DB, bool, error) {
	ids := h.plantIDs(c)
	rawPlant := strings.TrimSpace(c.Query("plantId"))
	var filterPlant uint
	if rawPlant != "" {
		n, err := strconv.ParseUint(rawPlant, 10, 32)
		if err != nil || n == 0 {
			return nil, false, invalid("厂站编号无效")
		}
		filterPlant = uint(n)
	}
	if len(ids) == 0 {
		if filterPlant > 0 {
			return nil, false, denied("无权访问该厂站数据")
		}
		return nil, true, nil
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if filterPlant > 0 {
		if !httputil.ContainsPlant(ids, filterPlant) {
			return nil, false, denied("无权访问该厂站数据")
		}
		q = q.Where("plant_id = ?", filterPlant)
	}
	if allowSessionFilter {
		if rawSess := strings.TrimSpace(c.Query("sessionId")); rawSess != "" {
			n, err := strconv.ParseUint(rawSess, 10, 32)
			if err != nil || n == 0 {
				return nil, false, invalid("场次编号无效")
			}
			q = q.Where("session_id = ?", uint(n))
		}
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("status = ?", status)
	}
	return q, false, nil
}

func listRecords[T any](h *Handler, c *gin.Context, m any, allowSessionFilter bool) {
	q, empty, err := h.scopedListQuery(c, m, allowSessionFilter)
	if err != nil {
		fail(c, err)
		return
	}
	if empty {
		resp.OK(c, gin.H{"list": make([]T, 0)})
		return
	}
	out := make([]T, 0)
	if err := q.Order("id DESC").Find(&out).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func (h *Handler) listSessions(c *gin.Context) {
	listRecords[OpenSession](h, c, &OpenSession{}, false)
}

func (h *Handler) listBookings(c *gin.Context) {
	listRecords[OpenBooking](h, c, &OpenBooking{}, true)
}

func (h *Handler) listSignoffs(c *gin.Context) {
	listRecords[SafetyBriefSignoff](h, c, &SafetyBriefSignoff{}, true)
}

func (h *Handler) listFeedbacks(c *gin.Context) {
	listRecords[OpenFeedback](h, c, &OpenFeedback{}, true)
}

type createSessionInput struct {
	PlantID     uint       `json:"plantId"`
	SessionCode string     `json:"sessionCode"`
	Title       string     `json:"title"`
	OpenDate    *time.Time `json:"openDate"`
	MaxCapacity int        `json:"maxCapacity"`
	LeadGuide   string     `json:"leadGuide"`
}

func (h *Handler) createSession(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createSessionInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	row := OpenSession{
		PlantID:     in.PlantID,
		SessionCode: in.SessionCode,
		Title:       in.Title,
		OpenDate:    in.OpenDate,
		MaxCapacity: in.MaxCapacity,
		LeadGuide:   in.LeadGuide,
	}
	if err := CreateSession(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createBookingInput struct {
	PlantID      uint   `json:"plantId"`
	SessionID    uint   `json:"sessionId"`
	BookingNo    string `json:"bookingNo"`
	GroupName    string `json:"groupName"`
	ContactName  string `json:"contactName"`
	ContactPhone string `json:"contactPhone"`
	VisitorCount int    `json:"visitorCount"`
	HasMinors    bool   `json:"hasMinors"`
}

func (h *Handler) createBooking(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createBookingInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前预约登记人"))
		return
	}
	now := time.Now().UTC()
	row := OpenBooking{
		PlantID:       in.PlantID,
		SessionID:     in.SessionID,
		BookingNo:     in.BookingNo,
		GroupName:     in.GroupName,
		ContactName:   in.ContactName,
		ContactPhone:  in.ContactPhone,
		VisitorCount:  in.VisitorCount,
		HasMinors:     in.HasMinors,
		BookedAt:      &now,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateBooking(h.DB.WithContext(c.Request.Context()), &row, ids, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) cancelBooking(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	row, err := CancelBooking(h.DB.WithContext(c.Request.Context()), id, ids, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createSignoffInput struct {
	PlantID         uint   `json:"plantId"`
	SessionID       uint   `json:"sessionId"`
	SignoffNo       string `json:"signoffNo"`
	SafetyChecklist string `json:"safetyChecklist"`
	PPEVerified     bool   `json:"ppeVerified"`
	MinorEscortOk   bool   `json:"minorEscortOk"`
}

func (h *Handler) createSignoff(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createSignoffInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别有效的安全放行提请人"))
		return
	}
	row := SafetyBriefSignoff{
		PlantID:         in.PlantID,
		SessionID:       in.SessionID,
		SignoffNo:       in.SignoffNo,
		SafetyChecklist: in.SafetyChecklist,
		PPEVerified:     in.PPEVerified,
		MinorEscortOk:   in.MinorEscortOk,
		Proposer:        name,
		ProposerUserID:  uid,
	}
	if err := CreateSignoff(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveSignoff(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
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
		fail(c, invalid("无法识别有效的安全放行审批人"))
		return
	}
	row, err := ApproveSignoff(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createFeedbackInput struct {
	PlantID    uint   `json:"plantId"`
	SessionID  uint   `json:"sessionId"`
	FeedbackNo string `json:"feedbackNo"`
	BookingID  uint   `json:"bookingId"`
	Rating     int    `json:"rating"`
	Comment    string `json:"comment"`
}

func (h *Handler) createFeedback(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createFeedbackInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	now := time.Now().UTC()
	row := OpenFeedback{
		PlantID:     in.PlantID,
		SessionID:   in.SessionID,
		FeedbackNo:  in.FeedbackNo,
		BookingID:   in.BookingID,
		Rating:      in.Rating,
		Comment:     in.Comment,
		SubmittedAt: &now,
	}
	if err := CreateFeedback(h.DB.WithContext(c.Request.Context()), &row, ids, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) archiveFeedback(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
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
		fail(c, invalid("无法识别当前回访归档人"))
		return
	}
	row, err := ArchiveFeedback(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
