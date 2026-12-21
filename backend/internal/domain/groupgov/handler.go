package groupgov

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
)

type Handler struct{ DB *gorm.DB }

var paymentWriteMu sync.Mutex

func NewHandler(db *gorm.DB) *Handler { return &Handler{DB: db} }
func (h *Handler) RegisterTreasury(g *gin.RouterGroup) {
	g.GET("/accounts", h.accounts)
	g.GET("/collection", h.collection)
	g.GET("/payments", h.payments)
	g.POST("/payments", h.createPayment)
	g.GET("/site/wbs", h.wbs)
	g.GET("/site/workers", h.workers)
	g.PUT("/site/workers/:id/entry", h.entry)
}
func (h *Handler) RegisterHazchem(g *gin.RouterGroup) {
	g.GET("/lots", h.lots)
	g.GET("/transactions", h.txns)
	g.POST("/transactions", h.createTxn)
}
func (h *Handler) RegisterCompliance(g *gin.RouterGroup) {
	g.GET("/matrix", h.matrix)
	g.PUT("/matrix/:id", h.updateMatrix)
	g.GET("/checks", h.checks)
	g.PUT("/checks/:id", h.updateCheck)
	g.GET("/summary", h.complianceSummary)
}
func success(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"code": 0, "msg": "ok", "data": data})
}
func fail(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, gin.H{"code": status, "msg": message})
}
func scope(c *gin.Context) *mw.Scope {
	v, ok := c.Get("sw.scope")
	if !ok {
		return nil
	}
	s, _ := v.(*mw.Scope)
	return s
}
func scoped(c *gin.Context, db *gorm.DB, col string) (*gorm.DB, *mw.Scope, bool) {
	s := scope(c)
	if s == nil || db == nil {
		return nil, nil, false
	}
	q := httputil.ApplyPlantScope(db, col, s.PlantIDs)
	if _, present := c.Request.URL.Query()["plantId"]; present {
		raw := c.Query("plantId")
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 || !httputil.ContainsPlant(s.PlantIDs, uint(id)) {
			return nil, s, false
		}
		q = q.Where(col+" = ?", id)
	}
	return q, s, q != nil
}
func systemScoped(c *gin.Context, db *gorm.DB) (*gorm.DB, bool) {
	s := scope(c)
	if s == nil || db == nil {
		return nil, false
	}
	q, _, ok := scoped(c, db, "plant_id")
	if !ok {
		return nil, false
	}
	if _, selected := c.Request.URL.Query()["plantId"]; !selected {
		q = db.Where("(plant_id IN ? OR plant_id = 0)", s.PlantIDs)
	}
	return q, true
}
func (h *Handler) accounts(c *gin.Context) {
	q, _, ok := scoped(c, h.DB.Model(&TreasuryAccount{}), "plant_id")
	if !ok {
		fail(c, 403, "厂站数据权限不足")
		return
	}
	var rows []TreasuryAccount
	if q.Find(&rows).Error != nil {
		fail(c, 500, "读取账户失败")
		return
	}
	for i := range rows {
		if len(rows[i].AccountMasked) == 0 && len(rows[i].AccountNo) > 4 {
			rows[i].AccountMasked = "****" + rows[i].AccountNo[len(rows[i].AccountNo)-4:]
		}
		rows[i].AccountNo = ""
	}
	success(c, 200, rows)
}
func (h *Handler) collection(c *gin.Context) {
	q, _, ok := scoped(c, h.DB.Model(&TreasuryAccount{}), "plant_id")
	if !ok {
		fail(c, 403, "厂站数据权限不足")
		return
	}
	var rows []TreasuryAccount
	if q.Find(&rows).Error != nil {
		fail(c, 500, "读取账户失败")
		return
	}
	success(c, 200, CollectionAdvice(rows))
}
func (h *Handler) payments(c *gin.Context) {
	q, _, ok := scoped(c, h.DB.Model(&PaymentOrder{}), "plant_id")
	if !ok {
		fail(c, 403, "厂站数据权限不足")
		return
	}
	var rows []PaymentOrder
	if q.Order("id desc").Find(&rows).Error != nil {
		fail(c, 500, "读取支付指令失败")
		return
	}
	success(c, 200, rows)
}
func (h *Handler) createPayment(c *gin.Context) {
	var in PaymentInput
	if c.ShouldBindJSON(&in) != nil {
		fail(c, 400, "请求格式无效")
		return
	}
	s := scope(c)
	if s == nil || !httputil.ContainsPlant(s.PlantIDs, in.PlantID) {
		fail(c, 403, "厂站数据权限不足")
		return
	}
	paymentWriteMu.Lock()
	defer paymentWriteMu.Unlock()
	var row PaymentOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var duplicate int64
		if err := tx.Model(&PaymentOrder{}).Where("plant_id = ? AND idempotency_key = ?", in.PlantID, in.IdempotencyKey).Count(&duplicate).Error; err != nil {
			return err
		}
		var contractCount, payeeCount int64
		if tx.Migrator().HasTable("t50_group_contracts") {
			if err := tx.Table("t50_group_contracts").Clauses(clause.Locking{Strength: "UPDATE"}).Where("contract_no = ? AND plant_id = ? AND counterparty_name = ? AND contract_status = ?", in.ContractNo, in.PlantID, in.PayeeName, "executing").Count(&contractCount).Error; err != nil {
				return err
			}
		}
		if tx.Migrator().HasTable("t50_contract_milestones") {
			if err := tx.Table("t50_contract_milestones").Clauses(clause.Locking{Strength: "UPDATE"}).Where("contract_no = ? AND plant_id = ? AND node_status <> ?", in.ContractNo, in.PlantID, "paid").Count(&payeeCount).Error; err != nil {
				return err
			}
		}
		var budgetAvailable float64
		if payeeCount > 0 {
			if err := tx.Table("t50_contract_milestones").Where("contract_no = ? AND plant_id = ? AND node_status <> ?", in.ContractNo, in.PlantID, "paid").Select("COALESCE(SUM(plan_amt_wan - actual_amt_wan), 0) * 10000").Scan(&budgetAvailable).Error; err != nil {
				return err
			}
			var reserved float64
			if err := tx.Model(&PaymentOrder{}).Where("plant_id = ? AND contract_no = ? AND status IN ?", in.PlantID, in.ContractNo, []string{"pending", "approved"}).Select("COALESCE(SUM(amount), 0)").Scan(&reserved).Error; err != nil {
				return err
			}
			budgetAvailable -= reserved
		}
		in.BudgetAvailable = budgetAvailable
		if err := ValidatePayment(in, contractCount > 0, payeeCount > 0, duplicate == 0); err != nil {
			return err
		}
		row = PaymentOrder{PlantID: in.PlantID, OrderNo: in.OrderNo, IdempotencyKey: in.IdempotencyKey, ContractNo: in.ContractNo, PayeeName: in.PayeeName, PayeeAccount: in.PayeeAccount, Amount: httputil.Round2(in.Amount), BudgetAvailable: in.BudgetAvailable, Maker: in.Maker, Approver: in.Approver, Status: "approved"}
		return tx.Create(&row).Error
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			fail(c, 400, "幂等号或支付单号已存在")
			return
		}
		if err == ErrInvalid {
			fail(c, 400, err.Error())
			return
		}
		if err == ErrBudget || err == ErrWhitelist || err == ErrDuplicate || err == ErrApproval {
			fail(c, 409, err.Error())
			return
		}
		fail(c, 500, "支付指令保存失败")
		return
	}
	success(c, 201, row)
}
func (h *Handler) wbs(c *gin.Context) {
	q, _, ok := scoped(c, h.DB.Model(&SiteWBS{}), "plant_id")
	if !ok {
		fail(c, 403, "厂站数据权限不足")
		return
	}
	var rows []SiteWBS
	if q.Find(&rows).Error != nil {
		fail(c, 500, "读取 WBS 失败")
		return
	}
	success(c, 200, rows)
}
func (h *Handler) workers(c *gin.Context) {
	q, _, ok := scoped(c, h.DB.Model(&SiteWorker{}), "plant_id")
	if !ok {
		fail(c, 403, "厂站数据权限不足")
		return
	}
	var rows []SiteWorker
	if q.Find(&rows).Error != nil {
		fail(c, 500, "读取劳务人员失败")
		return
	}
	success(c, 200, rows)
}
func (h *Handler) entry(c *gin.Context) {
	q, s, ok := scoped(c, h.DB.Model(&SiteWorker{}), "plant_id")
	if !ok {
		fail(c, 403, "厂站数据权限不足")
		return
	}
	var id uint
	if _, err := fmtSscanf(c.Param("id"), &id); err != nil {
		fail(c, 400, "人员编号无效")
		return
	}
	var row SiteWorker
	if q.First(&row, id).Error != nil {
		fail(c, 404, "人员不存在")
		return
	}
	if !httputil.ContainsPlant(s.PlantIDs, row.PlantID) {
		fail(c, 403, "厂站数据权限不足")
		return
	}
	if err := CanEnterSite(row); err != nil {
		fail(c, 409, err.Error())
		return
	}
	row.EntryAllowed = true
	if h.DB.Model(&SiteWorker{}).Where("id = ? AND plant_id IN ?", row.ID, s.PlantIDs).Update("entry_allowed", true).Error != nil {
		fail(c, 500, "更新入场状态失败")
		return
	}
	row.EntryAllowed = true
	success(c, 200, row)
}
func fmtSscanf(v string, out *uint) (int, error) {
	var n uint
	if _, err := fmt.Sscan(v, &n); err != nil {
		return 0, err
	}
	*out = n
	return 1, nil
}
func (h *Handler) lots(c *gin.Context) {
	q, _, ok := scoped(c, h.DB.Model(&ChemLot{}), "plant_id")
	if !ok {
		fail(c, 403, "厂站数据权限不足")
		return
	}
	var rows []ChemLot
	if q.Find(&rows).Error != nil {
		fail(c, 500, "读取危化品批次失败")
		return
	}
	success(c, 200, rows)
}
func (h *Handler) txns(c *gin.Context) {
	q, _, ok := scoped(c, h.DB.Model(&ChemTxn{}), "plant_id")
	if !ok {
		fail(c, 403, "厂站数据权限不足")
		return
	}
	var rows []ChemTxn
	if q.Order("id desc").Find(&rows).Error != nil {
		fail(c, 500, "读取危化品记录失败")
		return
	}
	success(c, 200, rows)
}
func (h *Handler) createTxn(c *gin.Context) {
	var in ChemTxn
	if c.ShouldBindJSON(&in) != nil {
		fail(c, 400, "请求格式无效")
		return
	}
	s := scope(c)
	if s == nil || !httputil.ContainsPlant(s.PlantIDs, in.PlantID) {
		fail(c, 403, "厂站数据权限不足")
		return
	}
	var lot ChemLot
	if h.DB.Where("plant_id = ? AND lot_no = ?", in.PlantID, in.LotNo).First(&lot).Error != nil {
		fail(c, 404, "危化品批次不存在")
		return
	}
	var err error
	if in.Quantity <= 0 {
		fail(c, 409, ErrChemStock.Error())
		return
	}
	switch strings.ToLower(in.TxnType) {
	case "inbound", "入库":
		err = ValidateChemInbound(lot, time.Now(), h.chemZoneCompatible(in.PlantID, in.ZoneCode, lot))
	case "outbound", "领用", "出库":
		err = ValidateChemOutbound(lot, in)
	default:
		err = ErrInvalid
	}
	if err != nil {
		fail(c, 409, err.Error())
		return
	}
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		stock := tx.Model(&ChemLot{}).Where("id = ? AND plant_id = ?", lot.ID, in.PlantID)
		if strings.EqualFold(in.TxnType, "inbound") || in.TxnType == "入库" {
			if err := stock.UpdateColumn("quantity", gorm.Expr("quantity + ?", in.Quantity)).Error; err != nil {
				return err
			}
		} else {
			result := stock.Where("quantity >= ?", in.Quantity).UpdateColumn("quantity", gorm.Expr("quantity - ?", in.Quantity))
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrChemStock
			}
		}
		return tx.Create(&in).Error
	})
	if err != nil {
		if err == ErrChemStock {
			fail(c, 409, err.Error())
			return
		}
		fail(c, 500, "保存危化品流转失败")
		return
	}
	success(c, 201, in)
}
func (h *Handler) chemZoneCompatible(plantID uint, zone string, lot ChemLot) bool {
	if strings.TrimSpace(zone) == "" {
		return false
	}
	var existing []ChemLot
	if h.DB.Where("plant_id = ? AND zone_code = ? AND lot_no <> ? AND quantity > 0", plantID, zone, lot.LotNo).Find(&existing).Error != nil {
		return false
	}
	for _, peer := range existing {
		var rule ChemCompatibility
		err := h.DB.Where("plant_id = ? AND zone_code = ? AND ((cas_no_a = ? AND cas_no_b = ?) OR (cas_no_a = ? AND cas_no_b = ?))", plantID, zone, lot.CASNo, peer.CASNo, peer.CASNo, lot.CASNo).First(&rule).Error
		if err != nil || !rule.Compatible {
			return false
		}
	}
	return true
}
func (h *Handler) matrix(c *gin.Context) {
	q, ok := systemScoped(c, h.DB.Model(&XCMatrix{}))
	if !ok {
		fail(c, 403, "厂站数据权限不足")
		return
	}
	var rows []XCMatrix
	if q.Find(&rows).Error != nil {
		fail(c, 500, "读取兼容矩阵失败")
		return
	}
	success(c, 200, rows)
}
func (h *Handler) updateMatrix(c *gin.Context) {
	q, ok := systemScoped(c, h.DB.Model(&XCMatrix{}))
	if !ok {
		fail(c, 403, "厂站数据权限不足")
		return
	}
	var id uint
	if _, err := fmtSscanf(c.Param("id"), &id); err != nil {
		fail(c, 400, "记录编号无效")
		return
	}
	var row XCMatrix
	if q.First(&row, id).Error != nil {
		fail(c, 404, "记录不存在")
		return
	}
	var in XCMatrix
	if c.ShouldBindJSON(&in) != nil {
		fail(c, 400, "请求格式无效")
		return
	}
	row.Status = in.Status
	row.ReportFile = in.ReportFile
	row.ReportSigned = in.ReportSigned
	row.AcceptanceNote = in.AcceptanceNote
	if err := ValidateXCResult(row); err != nil {
		fail(c, 409, err.Error())
		return
	}
	if h.DB.Save(&row).Error != nil {
		fail(c, 500, "更新验收状态失败")
		return
	}
	success(c, 200, row)
}
func (h *Handler) checks(c *gin.Context) {
	q, ok := systemScoped(c, h.DB.Model(&ComplianceCheck{}))
	if !ok {
		fail(c, 403, "系统合规数据权限不足")
		return
	}
	var rows []ComplianceCheck
	if q.Find(&rows).Error != nil {
		fail(c, 500, "读取合规控制项失败")
		return
	}
	success(c, 200, rows)
}
func (h *Handler) updateCheck(c *gin.Context) {
	q, ok := systemScoped(c, h.DB.Model(&ComplianceCheck{}))
	if !ok {
		fail(c, 403, "系统合规数据权限不足")
		return
	}
	var id uint
	if _, err := fmtSscanf(c.Param("id"), &id); err != nil {
		fail(c, 400, "记录编号无效")
		return
	}
	var row ComplianceCheck
	if q.First(&row, id).Error != nil {
		fail(c, 404, "记录不存在")
		return
	}
	var in ComplianceCheck
	if c.ShouldBindJSON(&in) != nil {
		fail(c, 400, "请求格式无效")
		return
	}
	row.Status = in.Status
	row.Owner = in.Owner
	row.DueDate = in.DueDate
	row.Evidence = in.Evidence
	row.Remediation = in.Remediation
	if h.DB.Save(&row).Error != nil {
		fail(c, 500, "保存整改进度失败")
		return
	}
	success(c, 200, row)
}
func (h *Handler) complianceSummary(c *gin.Context) {
	q, ok := systemScoped(c, h.DB.Model(&ComplianceCheck{}))
	if !ok {
		fail(c, 403, "系统合规数据权限不足")
		return
	}
	var rows []ComplianceCheck
	if q.Find(&rows).Error != nil {
		fail(c, 500, "读取合规控制项失败")
		return
	}
	success(c, 200, gin.H{"total": len(rows), "blockers": BlockingComplianceCount(rows)})
}
