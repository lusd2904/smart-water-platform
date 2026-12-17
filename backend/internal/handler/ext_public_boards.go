package handler

// T37-06 公众门户「饮用水月报 · 停水抢修公告 · 随手拍附图」接口与演示数据校准
//   - 免登录公众接口（/api/open/*）：复用 ext_public_open.go pubRateLimit / pubBodyLimit / pubPhone4OK；
//     只输出专有脱敏 DTO 公开字段，绝不返回组织 path、姓名、手机号明文或内部操作人。
//   - 业务后台管理接口（/api/biz/public/*）：对齐 ext_biz_public.go，挂载 bizAudit()、bizLoad()、
//     bizMenuGuard("public")，写接口使用 bizNeed("public.disclose.edit")，只读接口不要求写权。
//   - 演示数据校准函数 PolishPublicBoardsDemoData(db *gorm.DB) error 仅在显式调用时幂等造数，
//     不在 init() 或路由注册时自动写入演示数据；空库/无 model.Plant 时直接返回 nil。

import (
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ---------- 模型定义（MySQL 8.0 / SQLite 双库兼容） ----------

// PubDrinkingWaterReport 饮用水水质月报（GB 5749-2022）
type PubDrinkingWaterReport struct {
	ID               uint       `gorm:"primaryKey" json:"id"`
	Period           string     `gorm:"size:16;uniqueIndex:ux_pub_dw_period_plant,priority:1;index" json:"period"`
	PlantName        string     `gorm:"size:64;uniqueIndex:ux_pub_dw_period_plant,priority:2" json:"plantName"`
	OrgPath          string     `gorm:"size:128;index" json:"-"`
	TurbidityFactory float64    `json:"turbidityFactory"`
	FreeClFactory    float64    `json:"freeClFactory"`
	TurbidityTap     float64    `json:"turbidityTap"`
	FreeClTap        float64    `json:"freeClTap"`
	BacteriaCFU      float64    `json:"bacteriaCfu"`
	ColiformText     string     `gorm:"size:32" json:"coliformText"`
	PassRatePct      float64    `json:"passRatePct"`
	SampleCount      int        `json:"sampleCount"`
	LabName          string     `gorm:"size:64" json:"labName"`
	Published        bool       `gorm:"index" json:"published"`
	PublishedAt      *time.Time `json:"publishedAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

func (PubDrinkingWaterReport) TableName() string { return "pub_drinking_water_reports" }

// PubServiceNotice 停水与抢修服务公告
type PubServiceNotice struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	Code           string     `gorm:"size:32;uniqueIndex" json:"code"`
	Title          string     `gorm:"size:120" json:"title"`
	Kind           string     `gorm:"size:24" json:"kind"`
	Status         string     `gorm:"size:24;index" json:"status"` // upcoming | ongoing | restored
	Areas          string     `gorm:"size:255" json:"areas"`
	OrgPath        string     `gorm:"size:128;index" json:"-"`
	StartAt        time.Time  `json:"startAt"`
	EstimatedEndAt *time.Time `json:"estimatedEndAt"`
	ActualEndAt    *time.Time `json:"actualEndAt"`
	WaterGuarantee string     `gorm:"size:255" json:"waterGuarantee"`
	Hotline        string     `gorm:"size:64" json:"hotline"`
	Note           string     `gorm:"size:255" json:"note"`
	Published      bool       `gorm:"index" json:"published"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

func (PubServiceNotice) TableName() string { return "pub_service_notices" }

// PubAppealPhoto 公众投诉随手拍附图（按 appeal_code, seq 唯一幂等存储）
type PubAppealPhoto struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	AppealCode string    `gorm:"size:32;uniqueIndex:ux_pub_appeal_photo_seq,priority:1;index" json:"appealCode"`
	Seq        int       `gorm:"uniqueIndex:ux_pub_appeal_photo_seq,priority:2" json:"seq"`
	MimeType   string    `gorm:"size:32" json:"mimeType"`
	DataURL    string    `gorm:"type:longtext" json:"dataUrl"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (PubAppealPhoto) TableName() string { return "pub_appeal_photos" }

// ---------- 常量与工具 ----------

const (
	pubBoardsStandard    = "GB 5749-2022"
	pubBoardsDefaultLine = "0512-96001111"
	pubPhotoBodyMax      = 800 << 10
	pubPhotoMaxCount     = 3
	pubPhotoDataURLMax   = 260000
	pubBoardNotFoundMsg  = "未查询到相关投诉单"
)

var (
	pubPeriodRe    = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
	pubShanghaiLoc = func() *time.Location {
		if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
			return loc
		}
		return time.FixedZone("Asia/Shanghai", 8*3600)
	}()
	pubNoticeKinds = map[string]bool{
		"repair":           true,
		"planned":          true,
		"emergency_repair": true,
		"planned_outage":   true,
		"pressure_drop":    true,
	}
	pubNoticeStatuses = map[string]bool{
		"upcoming": true,
		"ongoing":  true,
		"restored": true,
	}
)

func init() {
	AddPublicRoutes(func(h *H, p *gin.RouterGroup) {
		if h != nil && h.DB != nil {
			if err := h.DB.AutoMigrate(&PubDrinkingWaterReport{}, &PubServiceNotice{}, &PubAppealPhoto{}); err != nil {
				fmt.Println("public boards open automigrate:", err)
			}
		}
		h.pubRegisterBoardsOpen(p)
	})
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		if h != nil && h.DB != nil {
			if err := h.DB.AutoMigrate(&PubDrinkingWaterReport{}, &PubServiceNotice{}, &PubAppealPhoto{}); err != nil {
				fmt.Println("public boards biz automigrate:", err)
			}
		}
		h.pubRegisterBoardsBiz(a)
	})
}

func (h *H) pubRegisterBoardsOpen(p *gin.RouterGroup) {
	submit := pubRateLimit(newPubLimiter(pubSubmitPerMin, time.Minute), newPubLimiter(pubGlobalPerMin, time.Minute), "提交过于频繁，请稍后再试")
	query := pubRateLimit(newPubLimiter(pubQueryPerMin, time.Minute), nil, "查询过于频繁，请稍后再试")
	p.GET("/drinking-water", query, h.pubOpenDrinkingWater)
	p.GET("/notices", query, h.pubOpenNotices)
	p.POST("/complaints/:code/photos", pubBodyLimit(pubPhotoBodyMax), submit, h.pubOpenComplaintPhotos)
}

func (h *H) pubRegisterBoardsBiz(a *gin.RouterGroup) {
	b := a.Group("/biz", h.bizAudit(), h.bizLoad())
	g := b.Group("/public", bizMenuGuard("public"))
	disclose := bizNeed("public.disclose.edit")

	bizR(g, "GET", "/drinking-water", "饮用水月报列表", h.pubBizDrinkingWaterList)
	bizR(g, "POST", "/drinking-water", "发布饮用水月报", disclose, h.pubBizDrinkingWaterCreate)

	bizR(g, "GET", "/notices", "停水抢修公告列表", h.pubBizNoticeList)
	bizR(g, "POST", "/notices", "发布停水抢修公告", disclose, h.pubBizNoticeCreate)
	bizR(g, "POST", "/notices/:id/status", "更新停水抢修公告状态", disclose, h.pubBizNoticeStatus)

	bizR(g, "GET", "/appeals/:id/photos", "查看诉求随手拍附图", h.pubBizAppealPhotos)
}

func pubBoardParseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{
		"2006-01-02T15:04",
		"2006-01-02 15:04",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.ParseInLocation(layout, s, pubShanghaiLoc); err == nil {
			return t, true
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.In(pubShanghaiLoc), true
	}
	return time.Time{}, false
}

func pubValidNonNeg(v float64, maxVal float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= maxVal
}

func pubNoticeStatusRank(status string) int {
	switch status {
	case "ongoing":
		return 0
	case "upcoming":
		return 1
	case "restored":
		return 2
	default:
		return 3
	}
}

type pubNoticeCounts struct {
	Ongoing  int `json:"ongoing"`
	Upcoming int `json:"upcoming"`
	Restored int `json:"restored"`
}

func pubSortAndCountNotices(list []PubServiceNotice) pubNoticeCounts {
	var counts pubNoticeCounts
	for _, n := range list {
		switch n.Status {
		case "ongoing":
			counts.Ongoing++
		case "upcoming":
			counts.Upcoming++
		case "restored":
			counts.Restored++
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		ri, rj := pubNoticeStatusRank(list[i].Status), pubNoticeStatusRank(list[j].Status)
		if ri != rj {
			return ri < rj
		}
		if list[i].Status == "upcoming" {
			if !list[i].StartAt.Equal(list[j].StartAt) {
				return list[i].StartAt.Before(list[j].StartAt)
			}
			return list[i].ID < list[j].ID
		}
		if !list[i].StartAt.Equal(list[j].StartAt) {
			return list[i].StartAt.After(list[j].StartAt)
		}
		return list[i].ID > list[j].ID
	})
	return counts
}

func pubScopeOrgPath(sc *mw.Scope) string {
	if sc != nil {
		if sc.Org.Path != "" {
			return sc.Org.Path
		}
		if sc.RootPath != "" {
			return sc.RootPath
		}
	}
	return "/"
}

func pubBoardVisible(db *gorm.DB, modelPtr any, sc *mw.Scope) *gorm.DB {
	return db.Model(modelPtr).Where("(org_path LIKE ? OR org_path IN ?)", sc.RootPath+"%", pubAncestors(sc.RootPath))
}

func pubParseDataURLPhoto(raw string) (mimeType string, cleaned string, msg string) {
	s := strings.TrimSpace(raw)
	if len(s) == 0 {
		return "", "", "图片数据不能为空"
	}
	if len(s) > pubPhotoDataURLMax {
		return "", "", "单张图片大小不能超过限制"
	}
	var payload string
	switch {
	case strings.HasPrefix(s, "data:image/jpeg;base64,"):
		mimeType = "image/jpeg"
		payload = strings.TrimPrefix(s, "data:image/jpeg;base64,")
	case strings.HasPrefix(s, "data:image/png;base64,"):
		mimeType = "image/png"
		payload = strings.TrimPrefix(s, "data:image/png;base64,")
	case strings.HasPrefix(s, "data:image/webp;base64,"):
		mimeType = "image/webp"
		payload = strings.TrimPrefix(s, "data:image/webp;base64,")
	default:
		return "", "", "仅支持 JPG/PNG/WebP 图片格式"
	}
	if payload == "" {
		return "", "", "图片编码格式不正确"
	}
	decoded, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(decoded) == 0 {
		return "", "", "图片编码格式不正确"
	}
	return mimeType, s, ""
}

// ---------- 免登录公众接口 ----------

type pubOpenDrinkingWaterDTO struct {
	ID               uint       `json:"id"`
	Period           string     `json:"period"`
	PlantName        string     `json:"plantName"`
	TurbidityFactory float64    `json:"turbidityFactory"`
	FreeClFactory    float64    `json:"freeClFactory"`
	TurbidityTap     float64    `json:"turbidityTap"`
	FreeClTap        float64    `json:"freeClTap"`
	BacteriaCFU      float64    `json:"bacteriaCfu"`
	ColiformText     string     `json:"coliformText"`
	PassRatePct      float64    `json:"passRatePct"`
	SampleCount      int        `json:"sampleCount"`
	LabName          string     `json:"labName"`
	PublishedAt      *time.Time `json:"publishedAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

func (h *H) pubOpenDrinkingWater(c *gin.Context) {
	period := strings.TrimSpace(c.Query("period"))
	if period != "" && !pubPeriodRe.MatchString(period) {
		resp.Fail(c, http.StatusBadRequest, "月份格式不正确，应为 YYYY-MM")
		return
	}
	if period == "" {
		var latest PubDrinkingWaterReport
		if err := h.DB.Select("period").Where("published = ?", true).Order("period desc").Limit(1).Find(&latest).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "查询失败")
			return
		}
		period = latest.Period
	}
	if period == "" {
		resp.OK(c, gin.H{
			"period":    "",
			"standard":  pubBoardsStandard,
			"list":      []pubOpenDrinkingWaterDTO{},
			"updatedAt": nil,
		})
		return
	}

	var rows []PubDrinkingWaterReport
	if err := h.DB.Where("published = ? AND period = ?", true, period).Order("id asc").Find(&rows).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询失败")
		return
	}
	if len(rows) == 0 {
		resp.OK(c, gin.H{
			"period":    period,
			"standard":  pubBoardsStandard,
			"list":      []pubOpenDrinkingWaterDTO{},
			"updatedAt": nil,
		})
		return
	}

	list := make([]pubOpenDrinkingWaterDTO, 0, len(rows))
	var updatedAt *time.Time
	for _, r := range rows {
		list = append(list, pubOpenDrinkingWaterDTO{
			ID:               r.ID,
			Period:           r.Period,
			PlantName:        r.PlantName,
			TurbidityFactory: r.TurbidityFactory,
			FreeClFactory:    r.FreeClFactory,
			TurbidityTap:     r.TurbidityTap,
			FreeClTap:        r.FreeClTap,
			BacteriaCFU:      r.BacteriaCFU,
			ColiformText:     r.ColiformText,
			PassRatePct:      r.PassRatePct,
			SampleCount:      r.SampleCount,
			LabName:          r.LabName,
			PublishedAt:      r.PublishedAt,
			UpdatedAt:        r.UpdatedAt,
		})
		t := r.UpdatedAt
		if updatedAt == nil || t.After(*updatedAt) {
			cp := t
			updatedAt = &cp
		}
	}
	resp.OK(c, gin.H{
		"period":    period,
		"standard":  pubBoardsStandard,
		"list":      list,
		"updatedAt": updatedAt,
	})
}

type pubOpenNoticeDTO struct {
	ID             uint       `json:"id"`
	Code           string     `json:"code"`
	Title          string     `json:"title"`
	Kind           string     `json:"kind"`
	Status         string     `json:"status"`
	Areas          string     `json:"areas"`
	StartAt        time.Time  `json:"startAt"`
	EstimatedEndAt *time.Time `json:"estimatedEndAt"`
	ActualEndAt    *time.Time `json:"actualEndAt"`
	WaterGuarantee string     `json:"waterGuarantee"`
	Hotline        string     `json:"hotline"`
	Note           string     `json:"note"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

func (h *H) pubOpenNotices(c *gin.Context) {
	var rows []PubServiceNotice
	if err := h.DB.Where("published = ?", true).Find(&rows).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询失败")
		return
	}
	counts := pubSortAndCountNotices(rows)
	list := make([]pubOpenNoticeDTO, 0, len(rows))
	for _, n := range rows {
		list = append(list, pubOpenNoticeDTO{
			ID:             n.ID,
			Code:           n.Code,
			Title:          n.Title,
			Kind:           n.Kind,
			Status:         n.Status,
			Areas:          n.Areas,
			StartAt:        n.StartAt,
			EstimatedEndAt: n.EstimatedEndAt,
			ActualEndAt:    n.ActualEndAt,
			WaterGuarantee: n.WaterGuarantee,
			Hotline:        n.Hotline,
			Note:           n.Note,
			UpdatedAt:      n.UpdatedAt,
		})
	}
	resp.OK(c, gin.H{
		"list":   list,
		"counts": counts,
	})
}

type pubAppealPhotoDTO struct {
	ID        uint      `json:"id"`
	Seq       int       `json:"seq"`
	MimeType  string    `json:"mimeType"`
	DataURL   string    `json:"dataUrl"`
	CreatedAt time.Time `json:"createdAt"`
}

func (h *H) pubOpenComplaintPhotos(c *gin.Context) {
	var in struct {
		PhoneLast4 string `json:"phoneLast4"`
		Photos     []struct {
			DataURL string `json:"dataUrl"`
		} `json:"photos"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			resp.Fail(c, http.StatusRequestEntityTooLarge, "请求内容过长")
			return
		}
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}

	code := strings.ToUpper(strings.TrimSpace(c.Param("code")))
	last4 := strings.TrimSpace(in.PhoneLast4)
	var appeal PubAppeal
	if code != "" {
		h.DB.Where("code = ?", code).Limit(1).Find(&appeal)
	}
	if appeal.ID == 0 || !pubPhone4OK(appeal.Phone, last4) {
		resp.Fail(c, http.StatusNotFound, pubBoardNotFoundMsg)
		return
	}

	if len(in.Photos) == 0 {
		resp.Fail(c, http.StatusBadRequest, "请至少上传 1 张图片")
		return
	}
	if len(in.Photos) > pubPhotoMaxCount {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("最多上传 %d 张图片", pubPhotoMaxCount))
		return
	}

	now := time.Now()
	rows := make([]PubAppealPhoto, 0, len(in.Photos))
	for i, p := range in.Photos {
		mimeType, dataURL, msg := pubParseDataURLPhoto(p.DataURL)
		if msg != "" {
			resp.Fail(c, http.StatusBadRequest, msg)
			return
		}
		rows = append(rows, PubAppealPhoto{
			AppealCode: appeal.Code,
			Seq:        i + 1,
			MimeType:   mimeType,
			DataURL:    dataURL,
			CreatedAt:  now,
		})
	}

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "appeal_code"}, {Name: "seq"}},
			DoUpdates: clause.AssignmentColumns([]string{"mime_type", "data_url", "created_at"}),
		}).Create(&rows).Error; err != nil {
			return err
		}
		return tx.Where("appeal_code = ? AND seq > ?", appeal.Code, len(rows)).Delete(&PubAppealPhoto{}).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存失败，请稍后再试")
		return
	}

	var saved []PubAppealPhoto
	h.DB.Where("appeal_code = ?", appeal.Code).Order("seq asc").Find(&saved)
	out := make([]pubAppealPhotoDTO, 0, len(saved))
	for _, s := range saved {
		out = append(out, pubAppealPhotoDTO{
			ID:        s.ID,
			Seq:       s.Seq,
			MimeType:  s.MimeType,
			DataURL:   s.DataURL,
			CreatedAt: s.CreatedAt,
		})
	}
	resp.OK(c, gin.H{"code": appeal.Code, "count": len(out), "list": out})
}

// ---------- 业务后台管理接口 ----------

func (h *H) pubBizDrinkingWaterList(c *gin.Context) {
	sc := mw.Get(c)
	q := pubBoardVisible(h.DB, &PubDrinkingWaterReport{}, sc)
	if period := strings.TrimSpace(c.Query("period")); period != "" {
		if !pubPeriodRe.MatchString(period) {
			resp.Fail(c, http.StatusBadRequest, "月份格式不正确，应为 YYYY-MM")
			return
		}
		q = q.Where("period = ?", period)
	}
	var list []PubDrinkingWaterReport
	if err := q.Order("period desc, id asc").Limit(200).Find(&list).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询失败")
		return
	}
	if list == nil {
		list = []PubDrinkingWaterReport{}
	}
	resp.OK(c, gin.H{"list": list, "total": len(list), "standard": pubBoardsStandard})
}

func (h *H) pubBizDrinkingWaterCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		Period           string   `json:"period"`
		PlantName        string   `json:"plantName"`
		TurbidityFactory float64  `json:"turbidityFactory"`
		FreeClFactory    float64  `json:"freeClFactory"`
		TurbidityTap     float64  `json:"turbidityTap"`
		FreeClTap        float64  `json:"freeClTap"`
		BacteriaCFU      float64  `json:"bacteriaCfu"`
		ColiformText     string   `json:"coliformText"`
		PassRatePct      *float64 `json:"passRatePct"`
		SampleCount      *int     `json:"sampleCount"`
		LabName          string   `json:"labName"`
		Published        *bool    `json:"published"`
	}
	if !pubBind(c, &in) {
		return
	}

	in.Period = strings.TrimSpace(in.Period)
	in.PlantName = pubClean(in.PlantName, false)
	in.ColiformText = pubClean(in.ColiformText, false)
	in.LabName = pubClean(in.LabName, false)

	passRate := 100.0
	if in.PassRatePct != nil {
		passRate = *in.PassRatePct
	}
	sampleCount := 30
	if in.SampleCount != nil {
		if *in.SampleCount < 0 {
			resp.Fail(c, http.StatusBadRequest, "采样频次不能为负数")
			return
		}
		if *in.SampleCount > 0 {
			sampleCount = *in.SampleCount
		}
	}
	if in.ColiformText == "" {
		in.ColiformText = "未检出"
	}
	if in.LabName == "" {
		in.LabName = "集团水质检测中心（CMA）"
	}
	published := true
	if in.Published != nil {
		published = *in.Published
	}

	msg := ""
	switch {
	case !pubPeriodRe.MatchString(in.Period):
		msg = "月报周期格式不正确，应为 YYYY-MM"
	case !pubLenOK(in.PlantName, 2, 64):
		msg = "供水厂名称需 2–64 字"
	case !pubValidNonNeg(in.TurbidityFactory, 100) || !pubValidNonNeg(in.TurbidityTap, 100):
		msg = "浑浊度数值不合法"
	case !pubValidNonNeg(in.FreeClFactory, 50) || !pubValidNonNeg(in.FreeClTap, 50):
		msg = "游离余氯数值不合法"
	case !pubValidNonNeg(in.BacteriaCFU, 100000):
		msg = "菌落总数数值不合法"
	case !pubLenOK(in.ColiformText, 1, 32):
		msg = "总大肠菌群描述需 1–32 字"
	case !pubValidNonNeg(passRate, 100):
		msg = "综合合格率需在 0–100 之间"
	case !pubLenOK(in.LabName, 2, 64):
		msg = "检测机构名称需 2–64 字"
	}
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}

	now := time.Now()
	var pubAt *time.Time
	if published {
		pubAt = &now
	}
	orgPath := pubScopeOrgPath(sc)

	var existing PubDrinkingWaterReport
	h.DB.Where("period = ? AND plant_name = ?", in.Period, in.PlantName).Limit(1).Find(&existing)
	if existing.ID > 0 {
		if !pubCanEditPath(sc, existing.OrgPath) {
			resp.Fail(c, http.StatusForbidden, "无权修改上级发布的月报")
			return
		}
		existing.TurbidityFactory = in.TurbidityFactory
		existing.FreeClFactory = in.FreeClFactory
		existing.TurbidityTap = in.TurbidityTap
		existing.FreeClTap = in.FreeClTap
		existing.BacteriaCFU = in.BacteriaCFU
		existing.ColiformText = in.ColiformText
		existing.PassRatePct = passRate
		existing.SampleCount = sampleCount
		existing.LabName = in.LabName
		existing.Published = published
		if published && existing.PublishedAt == nil {
			existing.PublishedAt = pubAt
		} else if !published {
			existing.PublishedAt = nil
		}
		if err := h.DB.Save(&existing).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "保存失败")
			return
		}
		pubQualityVer.Add(1)
		resp.OK(c, existing)
		return
	}

	rec := PubDrinkingWaterReport{
		Period:           in.Period,
		PlantName:        in.PlantName,
		OrgPath:          orgPath,
		TurbidityFactory: in.TurbidityFactory,
		FreeClFactory:    in.FreeClFactory,
		TurbidityTap:     in.TurbidityTap,
		FreeClTap:        in.FreeClTap,
		BacteriaCFU:      in.BacteriaCFU,
		ColiformText:     in.ColiformText,
		PassRatePct:      passRate,
		SampleCount:      sampleCount,
		LabName:          in.LabName,
		Published:        published,
		PublishedAt:      pubAt,
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存失败")
		return
	}
	pubQualityVer.Add(1)
	resp.OK(c, rec)
}

func (h *H) pubBizNoticeList(c *gin.Context) {
	sc := mw.Get(c)
	q := pubBoardVisible(h.DB, &PubServiceNotice{}, sc)
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		if !pubNoticeStatuses[st] {
			resp.Fail(c, http.StatusBadRequest, "公告状态不正确")
			return
		}
		q = q.Where("status = ?", st)
	}
	var list []PubServiceNotice
	if err := q.Limit(200).Find(&list).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询失败")
		return
	}
	if list == nil {
		list = []PubServiceNotice{}
	}
	counts := pubSortAndCountNotices(list)
	resp.OK(c, gin.H{"list": list, "total": len(list), "counts": counts})
}

func (h *H) pubBizNoticeCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		Title          string `json:"title"`
		Kind           string `json:"kind"`
		Status         string `json:"status"`
		Areas          string `json:"areas"`
		StartAt        string `json:"startAt"`
		EstimatedEndAt string `json:"estimatedEndAt"`
		WaterGuarantee string `json:"waterGuarantee"`
		Hotline        string `json:"hotline"`
		Note           string `json:"note"`
		Published      *bool  `json:"published"`
	}
	if !pubBind(c, &in) {
		return
	}

	in.Title = pubClean(in.Title, false)
	in.Kind = strings.TrimSpace(in.Kind)
	in.Status = strings.TrimSpace(in.Status)
	in.Areas = pubClean(in.Areas, false)
	in.WaterGuarantee = pubClean(in.WaterGuarantee, false)
	in.Hotline = pubClean(in.Hotline, false)
	in.Note = pubClean(in.Note, false)

	if in.Hotline == "" {
		in.Hotline = pubBoardsDefaultLine
	}
	published := true
	if in.Published != nil {
		published = *in.Published
	}

	startAt, startOK := pubBoardParseTime(in.StartAt)
	var estPtr *time.Time
	estOK := true
	if strings.TrimSpace(in.EstimatedEndAt) != "" {
		t, ok := pubBoardParseTime(in.EstimatedEndAt)
		estOK = ok
		if ok {
			estPtr = &t
		}
	}

	now := time.Now().In(pubShanghaiLoc)
	if in.Status == "" {
		if in.Kind == "planned" || in.Kind == "planned_outage" || (startOK && startAt.After(now)) {
			in.Status = "upcoming"
		} else {
			in.Status = "ongoing"
		}
	}

	msg := ""
	switch {
	case !pubLenOK(in.Title, 2, 120):
		msg = "公告标题需 2–120 字"
	case !pubNoticeKinds[in.Kind]:
		msg = "公告类型不正确"
	case !pubNoticeStatuses[in.Status]:
		msg = "公告状态不正确"
	case !pubLenOK(in.Areas, 2, 255):
		msg = "影响区域需 2–255 字"
	case !startOK:
		msg = "开始时间格式不正确"
	case !estOK:
		msg = "预计恢复时间格式不正确"
	case estPtr != nil && estPtr.Before(startAt):
		msg = "预计恢复时间不能早于开始时间"
	case pubLen(in.WaterGuarantee) > 255:
		msg = "应急保障措施不超过 255 字"
	case pubLen(in.Hotline) > 64:
		msg = "服务热线不超过 64 字"
	case pubLen(in.Note) > 255:
		msg = "备注不超过 255 字"
	}
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}

	var actualEndAt *time.Time
	if in.Status == "restored" {
		t := now
		actualEndAt = &t
	}
	notice := PubServiceNotice{
		Title:          in.Title,
		Kind:           in.Kind,
		Status:         in.Status,
		Areas:          in.Areas,
		OrgPath:        pubScopeOrgPath(sc),
		StartAt:        startAt,
		EstimatedEndAt: estPtr,
		ActualEndAt:    actualEndAt,
		WaterGuarantee: in.WaterGuarantee,
		Hotline:        in.Hotline,
		Note:           in.Note,
		Published:      published,
	}

	var err error
	for i := 0; i < 3; i++ {
		notice.ID = 0
		notice.Code = pubNewCode("TZ", now)
		if err = h.DB.Create(&notice).Error; err == nil {
			resp.OK(c, notice)
			return
		}
	}
	resp.Fail(c, http.StatusInternalServerError, "保存失败")
}

func (h *H) pubBizNoticeStatus(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := pubParamID(c)
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if !pubBind(c, &in) {
		return
	}
	in.Status = strings.TrimSpace(in.Status)
	note := pubClean(in.Note, false)
	if !pubNoticeStatuses[in.Status] {
		resp.Fail(c, http.StatusBadRequest, "公告状态不正确")
		return
	}
	if pubLen(note) > 255 {
		resp.Fail(c, http.StatusBadRequest, "备注不超过 255 字")
		return
	}

	var notice PubServiceNotice
	if pubBoardVisible(h.DB, &PubServiceNotice{}, sc).Where("id = ?", id).Limit(1).Find(&notice); notice.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "公告不存在")
		return
	}
	if !pubCanEditPath(sc, notice.OrgPath) {
		resp.Fail(c, http.StatusForbidden, "无权修改上级发布的公告")
		return
	}

	updates := map[string]any{
		"status": in.Status,
	}
	if note != "" {
		updates["note"] = note
	}
	if in.Status == "restored" {
		now := time.Now()
		updates["actual_end_at"] = &now
	} else {
		updates["actual_end_at"] = nil
	}

	if err := h.DB.Model(&PubServiceNotice{}).Where("id = ?", notice.ID).Updates(updates).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新失败")
		return
	}
	h.DB.First(&notice, notice.ID)
	resp.OK(c, notice)
}

func (h *H) pubBizAppealPhotos(c *gin.Context) {
	appeal, ok := h.pubAppealGet(c)
	if !ok {
		return
	}
	var photos []PubAppealPhoto
	if err := h.DB.Where("appeal_code = ?", appeal.Code).Order("seq asc").Find(&photos).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询失败")
		return
	}
	list := make([]pubAppealPhotoDTO, 0, len(photos))
	for _, p := range photos {
		list = append(list, pubAppealPhotoDTO{
			ID:        p.ID,
			Seq:       p.Seq,
			MimeType:  p.MimeType,
			DataURL:   p.DataURL,
			CreatedAt: p.CreatedAt,
		})
	}
	resp.OK(c, gin.H{"list": list})
}

// ---------- 演示数据校准 ----------

// PolishPublicBoardsDemoData 幂等校准饮用水月报与停水抢修公告演示数据（空库/无 model.Plant 时直接返回 nil）。
func PolishPublicBoardsDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if err := db.AutoMigrate(&PubDrinkingWaterReport{}, &PubServiceNotice{}, &PubAppealPhoto{}); err != nil {
		return err
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plantCount int64
	if err := db.Model(&model.Plant{}).Count(&plantCount).Error; err != nil {
		return err
	}
	if plantCount == 0 {
		return nil
	}

	rootPath := "/"
	if db.Migrator().HasTable(&model.Org{}) {
		var org model.Org
		if err := db.Where("type = ?", "group").Order("id asc").Limit(1).Find(&org).Error; err == nil && org.ID > 0 && org.Path != "" {
			rootPath = org.Path
		} else if err := db.Order("id asc").Limit(1).Find(&org).Error; err == nil && org.ID > 0 && org.Path != "" {
			rootPath = org.Path
		}
	}

	return db.Transaction(func(tx *gorm.DB) error {
		now := time.Now().In(pubShanghaiLoc)
		firstOfMonth := time.Date(now.Year(), now.Month(), 1, 9, 0, 0, 0, pubShanghaiLoc)
		lastMonth := firstOfMonth.AddDate(0, -1, 0)
		period := lastMonth.Format("2006-01")
		pubAt := firstOfMonth.AddDate(0, 0, 4)
		if pubAt.After(now) {
			pubAt = now
		}

		var dwCount int64
		if err := tx.Model(&PubDrinkingWaterReport{}).Count(&dwCount).Error; err != nil {
			return err
		}
		if dwCount == 0 {
			reports := []PubDrinkingWaterReport{
				{
					Period:           period,
					PlantName:        "姑苏一水厂（演示）",
					OrgPath:          rootPath,
					TurbidityFactory: 0.18,
					FreeClFactory:    0.72,
					TurbidityTap:     0.24,
					FreeClTap:        0.38,
					BacteriaCFU:      2,
					ColiformText:     "未检出",
					PassRatePct:      100,
					SampleCount:      64,
					LabName:          "苏水集团水质检测中心（CMA）",
					Published:        true,
					PublishedAt:      &pubAt,
				},
				{
					Period:           period,
					PlantName:        "阳澄湖供水厂（演示）",
					OrgPath:          rootPath,
					TurbidityFactory: 0.15,
					FreeClFactory:    0.68,
					TurbidityTap:     0.21,
					FreeClTap:        0.35,
					BacteriaCFU:      1,
					ColiformText:     "未检出",
					PassRatePct:      100,
					SampleCount:      58,
					LabName:          "苏水集团水质检测中心（CMA）",
					Published:        true,
					PublishedAt:      &pubAt,
				},
				{
					Period:           period,
					PlantName:        "吴中太湖水厂（演示）",
					OrgPath:          rootPath,
					TurbidityFactory: 0.16,
					FreeClFactory:    0.75,
					TurbidityTap:     0.22,
					FreeClTap:        0.41,
					BacteriaCFU:      0,
					ColiformText:     "未检出",
					PassRatePct:      100,
					SampleCount:      62,
					LabName:          "吴中区域水质化验室（CMA）",
					Published:        true,
					PublishedAt:      &pubAt,
				},
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "period"}, {Name: "plant_name"}},
				DoNothing: true,
			}).Create(&reports).Error; err != nil {
				return err
			}
		}

		var noticeCount int64
		if err := tx.Model(&PubServiceNotice{}).Count(&noticeCount).Error; err != nil {
			return err
		}
		if noticeCount == 0 {
			est1 := now.Add(4 * time.Hour)
			est2 := now.Add(2 * time.Hour)
			est3 := now.Add(30 * time.Hour)
			est4 := now.Add(-15 * time.Hour)
			act4 := now.Add(-15*time.Hour - 20*time.Minute)
			notices := []PubServiceNotice{
				{
					Code:           "TZ26120101",
					Title:          "东环路DN400供水主管道突发渗漏紧急抢修通知",
					Kind:           "emergency_repair",
					Status:         "ongoing",
					Areas:          "东环路（干将东路至现代大道段）沿线商铺及东港新村1-8幢",
					OrgPath:        rootPath,
					StartAt:        now.Add(-2 * time.Hour),
					EstimatedEndAt: &est1,
					WaterGuarantee: "已在东港新村北门广场设置2辆应急送水车（07:00-22:00）",
					Hotline:        pubBoardsDefaultLine,
					Note:           "抢修班组已到场开挖作业，预计今晚恢复正常供水",
					Published:      true,
				},
				{
					Code:           "TZ26120102",
					Title:          "星湖街加压泵站变频柜切换降压供水提示",
					Kind:           "pressure_drop",
					Status:         "ongoing",
					Areas:          "星湖街以东、苏虹中路以南片区多层住宅4楼以上",
					OrgPath:        rootPath,
					StartAt:        now.Add(-45 * time.Minute),
					EstimatedEndAt: &est2,
					WaterGuarantee: "1-3层及市政直供用户不受影响，物业已启用低位水箱调蓄",
					Hotline:        pubBoardsDefaultLine,
					Note:           "正在进行备用泵组并网调压，预计2小时内恢复常压",
					Published:      true,
				},
				{
					Code:           "TZ26120103",
					Title:          "狮山路供水支管阀门更换计划停水公告",
					Kind:           "planned_outage",
					Status:         "upcoming",
					Areas:          "狮山花园南区、长江路128号-186号沿街商户",
					OrgPath:        rootPath,
					StartAt:        now.Add(24 * time.Hour),
					EstimatedEndAt: &est3,
					WaterGuarantee: "请相关用户提前做好储水准备，现场将配备临时取水点",
					Hotline:        pubBoardsDefaultLine,
					Note:           "避开早晚高峰时段施工，力争提前通水",
					Published:      true,
				},
				{
					Code:           "TZ26120104",
					Title:          "吴中大道与石湖西路交叉口消防栓碰损抢修恢复通水公告",
					Kind:           "repair",
					Status:         "restored",
					Areas:          "吴中锦苑西区、石湖华城12-19幢",
					OrgPath:        rootPath,
					StartAt:        now.Add(-20 * time.Hour),
					EstimatedEndAt: &est4,
					ActualEndAt:    &act4,
					WaterGuarantee: "已恢复正常供水，管网末梢已冲洗排放",
					Hotline:        pubBoardsDefaultLine,
					Note:           "刚通水时可能出现短暂浑浊，放水1-2分钟即可清澈",
					Published:      true,
				},
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "code"}},
				DoNothing: true,
			}).Create(&notices).Error; err != nil {
				return err
			}
		}

		return nil
	})
}
