package eamlease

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

// Handler 提供集团特检与抢修专用装备共享借用、检定锁借与归还双签 HTTP 处理器。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t81-eam-lease 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/gears", h.listGears)
	g.POST("/gears", h.createGear)
	g.GET("/loans", h.listLoans)
	g.POST("/loans", h.createLoan)
	g.PUT("/loans/:id/approve", h.approveLoan)
	g.GET("/returns", h.listReturns)
	g.POST("/returns", h.createReturn)
	g.PUT("/returns/:id/verify", h.verifyReturn)
	g.GET("/claims", h.listClaims)
	g.POST("/claims", h.createClaim)
	g.PUT("/claims/:id/approve", h.approveClaim)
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
	n, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 32)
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

func listRows[T any](h *Handler, c *gin.Context, m any) {
	q, err := h.scopedQuery(c, m)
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

func (h *Handler) listGears(c *gin.Context)   { listRows[SharedGear](h, c, &SharedGear{}) }
func (h *Handler) listLoans(c *gin.Context)   { listRows[GearLoanOrder](h, c, &GearLoanOrder{}) }
func (h *Handler) listReturns(c *gin.Context) { listRows[GearReturnCheck](h, c, &GearReturnCheck{}) }
func (h *Handler) listClaims(c *gin.Context)  { listRows[GearDamageClaim](h, c, &GearDamageClaim{}) }

// 专用输入 DTO：屏蔽 ID/Status/Borrower/Approver/Inspector/Reviewer/Proposer/CheckedAt/ApprovedAt/ReturnedAt/VerifiedAt 等服务端受控字段。
type createGearInput struct {
	PlantID      uint       `json:"plantId"`
	GearCode     string     `json:"gearCode"`
	GearName     string     `json:"gearName"`
	Category     string     `json:"category"`
	InspectDueAt *time.Time `json:"inspectDueAt"`
}

func (h *Handler) createGear(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createGearInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前装备建档人"))
		return
	}
	row := SharedGear{
		PlantID:      in.PlantID,
		GearCode:     in.GearCode,
		GearName:     in.GearName,
		Category:     in.Category,
		InspectDueAt: in.InspectDueAt,
	}
	if err := CreateGear(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createLoanInput struct {
	PlantID         uint       `json:"plantId"`
	GearID          uint       `json:"gearId"`
	LoanNo          string     `json:"loanNo"`
	BorrowerPlantID uint       `json:"borrowerPlantId"`
	Purpose         string     `json:"purpose"`
	DueReturnAt     *time.Time `json:"dueReturnAt"`
}

func (h *Handler) createLoan(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createLoanInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前借用申请人"))
		return
	}
	row := GearLoanOrder{
		PlantID:         in.PlantID,
		GearID:          in.GearID,
		LoanNo:          in.LoanNo,
		BorrowerPlantID: in.BorrowerPlantID,
		Purpose:         in.Purpose,
		DueReturnAt:     in.DueReturnAt,
		Borrower:        name,
		BorrowerUserID:  uid,
	}
	if err := CreateLoan(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveLoan(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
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
	if err = ApproveLoan(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	var row GearLoanOrder
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&GearLoanOrder{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createReturnInput struct {
	PlantID    uint   `json:"plantId"`
	GearID     uint   `json:"gearId"`
	LoanID     uint   `json:"loanId"`
	CheckNo    string `json:"checkNo"`
	Intact     bool   `json:"intact"`
	DamageNote string `json:"damageNote"`
}

func (h *Handler) createReturn(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createReturnInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前归还检验人"))
		return
	}
	now := time.Now().UTC()
	row := GearReturnCheck{
		PlantID:         in.PlantID,
		GearID:          in.GearID,
		LoanID:          in.LoanID,
		CheckNo:         in.CheckNo,
		Intact:          in.Intact,
		DamageNote:      in.DamageNote,
		CheckedAt:       &now,
		Inspector:       name,
		InspectorUserID: uid,
	}
	if err := CreateReturn(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) verifyReturn(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前归库复核人"))
		return
	}
	if err = VerifyReturn(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	var row GearReturnCheck
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&GearReturnCheck{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createClaimInput struct {
	PlantID       uint    `json:"plantId"`
	GearID        uint    `json:"gearId"`
	ReturnCheckID uint    `json:"returnCheckId"`
	ClaimNo       string  `json:"claimNo"`
	RepairYuan    float64 `json:"repairYuan"`
	LiableUnit    string  `json:"liableUnit"`
}

func (h *Handler) createClaim(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createClaimInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前定责提报人"))
		return
	}
	row := GearDamageClaim{
		PlantID:        in.PlantID,
		GearID:         in.GearID,
		ReturnCheckID:  in.ReturnCheckID,
		ClaimNo:        in.ClaimNo,
		RepairYuan:     in.RepairYuan,
		LiableUnit:     in.LiableUnit,
		Proposer:       name,
		ProposerUserID: uid,
	}
	if err := CreateClaim(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveClaim(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前核销审批人"))
		return
	}
	if err = ApproveClaim(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	var row GearDamageClaim
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&GearDamageClaim{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
