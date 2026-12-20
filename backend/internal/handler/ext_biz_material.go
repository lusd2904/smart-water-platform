package handler

// T17 业务办理端 —— 物资采购：物资档案与库存台账（低于安全库存预警）、出入库登记、采购申请与两级审批、供应商档案
//
// 采购审批：申请 → pending_region（区域审批）→ 金额 ≥ bizPurchaseGroupThreshold 时进入 pending_group（集团审批）→ approved → 入库 received
//   集团层级审批人直接审批 pending_region 时一次通过（不再二次流转到集团）；任一环节驳回即 rejected。
// 供应商：集团统一维护（挂集团节点，下级共享可见），按钮 material.supplier.edit 仅集团层级可用。

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"sync/atomic"
	"time"

	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// BizMaterial 物资档案（按厂站一行一物资，含当前库存）
type BizMaterial struct {
	model.Base
	PlantID   uint    `gorm:"index" json:"plantId"`
	Code      string  `gorm:"size:32;index" json:"code"`
	Name      string  `gorm:"size:128" json:"name"`
	Spec      string  `gorm:"size:128" json:"spec"`
	Unit      string  `gorm:"size:16" json:"unit"`
	Category  string  `gorm:"size:16;index" json:"category"` // 药剂|化验试剂|备品备件|劳保|其他
	Stock     float64 `json:"stock"`
	SafeStock float64 `json:"safeStock"`
	Price     float64 `json:"price"` // 参考单价 元
	Location  string  `gorm:"size:64" json:"location"`
	Remark    string  `gorm:"type:text" json:"remark"`
	PlantName string  `gorm:"-" json:"plantName,omitempty"`
	Warn      bool    `gorm:"-" json:"warn"`
}

func (BizMaterial) TableName() string { return "biz_materials" }

// BizMaterialTxn 出入库流水
type BizMaterialTxn struct {
	model.Base
	MaterialID uint    `gorm:"index" json:"materialId"`
	PlantID    uint    `gorm:"index" json:"plantId"`
	Name       string  `gorm:"size:128" json:"name"`
	Unit       string  `gorm:"size:16" json:"unit"`
	Kind       string  `gorm:"size:8;index" json:"kind"` // in|out
	Qty        float64 `json:"qty"`
	Price      float64 `json:"price"`
	Amount     float64 `json:"amount"`
	After      float64 `json:"after"` // 变动后库存
	Purpose    string  `gorm:"size:255" json:"purpose"`
	PurchaseID uint    `gorm:"index" json:"purchaseId"`
	OperatorID uint    `gorm:"index" json:"operatorId"`
	Operator   string  `gorm:"size:64" json:"operator"`
	PlantName  string  `gorm:"-" json:"plantName,omitempty"`
}

func (BizMaterialTxn) TableName() string { return "biz_material_txns" }

// BizSupplier 供应商档案
type BizSupplier struct {
	model.Base
	OrgPath  string `gorm:"size:255;index" json:"-"`
	OrgName  string `gorm:"size:128" json:"orgName"`
	Name     string `gorm:"size:128" json:"name"`
	Category string `gorm:"size:32" json:"category"`
	Contact  string `gorm:"size:64" json:"contact"`
	Phone    string `gorm:"size:32" json:"phone"`
	Address  string `gorm:"size:255" json:"address"`
	Rating   int    `json:"rating"`                // 1-5
	Status   string `gorm:"size:16" json:"status"` // active|disabled
	Remark   string `gorm:"type:text" json:"remark"`
	Writable bool   `gorm:"-" json:"writable"`
}

func (BizSupplier) TableName() string { return "biz_suppliers" }

// BizPurchaseReq 采购申请
type BizPurchaseReq struct {
	model.Base
	Code        string  `gorm:"size:32;uniqueIndex" json:"code"`
	Title       string  `gorm:"size:255" json:"title"`
	PlantID     uint    `gorm:"index" json:"plantId"`
	OrgPath     string  `gorm:"size:255;index" json:"-"`
	SupplierID  uint    `json:"supplierId"`
	Applicant   string  `gorm:"size:64" json:"applicant"`
	ApplicantID uint    `gorm:"index" json:"applicantId"`
	Amount      float64 `json:"amount"`
	Reason      string  `gorm:"type:text" json:"reason"`
	Status      string  `gorm:"size:16;index" json:"status"` // pending_region|pending_group|approved|rejected|received
	PlantName   string  `gorm:"-" json:"plantName,omitempty"`
	StatusName  string  `gorm:"-" json:"statusName"`
	CanApprove  bool    `gorm:"-" json:"canApprove"`
}

func (BizPurchaseReq) TableName() string { return "biz_purchase_reqs" }

// BizPurchaseItem 采购明细
type BizPurchaseItem struct {
	model.Base
	ReqID      uint    `gorm:"index" json:"reqId"`
	MaterialID uint    `json:"materialId"`
	Name       string  `gorm:"size:128" json:"name"`
	Spec       string  `gorm:"size:128" json:"spec"`
	Unit       string  `gorm:"size:16" json:"unit"`
	Qty        float64 `json:"qty"`
	Price      float64 `json:"price"`
	Amount     float64 `json:"amount"`
}

func (BizPurchaseItem) TableName() string { return "biz_purchase_items" }

// BizPurchaseFlow 采购审批记录
type BizPurchaseFlow struct {
	model.Base
	ReqID      uint   `gorm:"index" json:"reqId"`
	Stage      string `gorm:"size:16" json:"stage"` // region|group
	ApproverID uint   `gorm:"index" json:"approverId"`
	Approver   string `gorm:"size:64" json:"approver"`
	Result     string `gorm:"size:8" json:"result"` // pass|reject
	Opinion    string `gorm:"type:text" json:"opinion"`
}

func (BizPurchaseFlow) TableName() string { return "biz_purchase_flows" }

var bizPurchaseStatusName = map[string]string{"pending_region": "待区域审批", "pending_group": "待集团审批", "approved": "已批准待入库",
	"rejected": "已驳回", "received": "已入库"}

var bizMaterialCats = []string{"药剂", "化验试剂", "备品备件", "劳保", "其他"}

func bizR2(v float64) float64 { return math.Round(v*100) / 100 }

// purchaseCanApprove 当前用户能否审批该申请
func (b *bizCtx) purchaseCanApprove(p BizPurchaseReq) bool {
	if !b.can("material.purchase.approve") {
		return false
	}
	switch p.Status {
	case "pending_region":
		return true
	case "pending_group":
		return b.admin() || b.Root.Type == "group"
	}
	return false
}

// ---------------------------------------------------------------- 注册

func (h *H) bizRegMaterial(g *gin.RouterGroup) {
	if err := h.DB.AutoMigrate(&BizMaterial{}, &BizMaterialTxn{}, &BizSupplier{}, &BizPurchaseReq{}, &BizPurchaseItem{}, &BizPurchaseFlow{}); err != nil {
		fmt.Println("biz material automigrate:", err)
	}
	bizR(g, "GET", "/items", "物资台账", h.bizMatList)
	bizR(g, "POST", "/items", "新增物资", bizNeed("material.item.edit"), h.bizMatSave)
	bizR(g, "PUT", "/items/:id", "修改物资", bizNeed("material.item.edit"), h.bizMatSave)
	bizR(g, "GET", "/txns", "出入库流水", h.bizTxnList)
	bizR(g, "POST", "/txns", "出入库登记", bizNeed("material.txn"), h.bizTxnCreate)
	bizR(g, "GET", "/suppliers", "供应商列表", h.bizSupplierList)
	bizR(g, "POST", "/suppliers", "新增供应商", bizNeed("material.supplier.edit"), h.bizSupplierSave)
	bizR(g, "PUT", "/suppliers/:id", "修改供应商", bizNeed("material.supplier.edit"), h.bizSupplierSave)
	bizR(g, "GET", "/purchases", "采购申请列表", h.bizPurchaseList)
	bizR(g, "GET", "/purchases/:id", "采购申请详情", h.bizPurchaseDetail)
	bizR(g, "POST", "/purchases", "提交采购申请", bizNeed("material.purchase.apply"), h.bizPurchaseCreate)
	bizR(g, "POST", "/purchases/:id/approve", "采购审批", bizNeed("material.purchase.approve"), h.bizPurchaseApprove)
	bizR(g, "POST", "/purchases/:id/receive", "采购到货入库", bizNeed("material.txn"), h.bizPurchaseReceive)
	if h.DemoSeedEnabled() {
		h.bizSeedMaterial()
	}
}

// ---------------------------------------------------------------- 物资台账

func (h *H) bizMatList(c *gin.Context) {
	b := bizGet(c)
	q := h.DB.Model(&BizMaterial{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if cat := c.Query("category"); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(name LIKE ? OR code LIKE ? OR spec LIKE ?)", lk, lk, lk)
	}
	if c.Query("warn") == "1" {
		q = q.Where("stock < safe_stock")
	}
	q = q.Session(&gorm.Session{})
	var total, warn int64
	q.Count(&total)
	q.Where("stock < safe_stock").Count(&warn)
	var value float64
	q.Select("COALESCE(SUM(stock * price), 0)").Scan(&value)
	p, s := bizPageArgs(c)
	var list []BizMaterial
	q.Order("CASE WHEN stock < safe_stock THEN 0 ELSE 1 END, plant_id, category, id").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	for i := range list {
		list[i].PlantName, list[i].Warn = names[list[i].PlantID], list[i].Stock < list[i].SafeStock
	}
	resp.OK(c, gin.H{"list": list, "total": total, "stats": gin.H{"warn": warn, "value": bizR2(value)}, "categories": bizMaterialCats})
}

func (h *H) bizMatSave(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID   uint    `json:"plantId"`
		Code      string  `json:"code"`
		Name      string  `json:"name"`
		Spec      string  `json:"spec"`
		Unit      string  `json:"unit"`
		Category  string  `json:"category"`
		SafeStock float64 `json:"safeStock"`
		Price     float64 `json:"price"`
		Location  string  `json:"location"`
		Remark    string  `json:"remark"`
		Stock     float64 `json:"stock"` // 仅新增时作为期初库存
	}
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Unit) == "" {
		resp.Fail(c, 400, "物资名称和单位必填")
		return
	}
	if in.SafeStock < 0 || in.Price < 0 || in.Stock < 0 {
		resp.Fail(c, 400, "数值不能为负")
		return
	}
	var m BizMaterial
	if id := c.Param("id"); id != "" {
		h.DB.Where("id = ? AND plant_id IN ?", id, b.sc.PlantIDs).Limit(1).Find(&m)
		if m.ID == 0 {
			resp.Fail(c, 404, "物资不存在或无权修改")
			return
		}
	} else {
		if !bizHasPlant(b.sc, in.PlantID) {
			resp.Fail(c, 403, "无权在该厂站新增物资")
			return
		}
		m.PlantID, m.Stock = in.PlantID, in.Stock
	}
	ok := false
	for _, x := range bizMaterialCats {
		ok = ok || x == in.Category
	}
	if !ok {
		in.Category = "其他"
	}
	m.Code, m.Name, m.Spec, m.Unit, m.Category = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name), strings.TrimSpace(in.Spec), strings.TrimSpace(in.Unit), in.Category
	m.SafeStock, m.Price, m.Location, m.Remark = in.SafeStock, in.Price, strings.TrimSpace(in.Location), in.Remark
	if m.Code == "" {
		m.Code = "M" + bizNow().Format("0102150405")
	}
	if err := h.DB.Save(&m).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, m)
}

// ---------------------------------------------------------------- 出入库

func (h *H) bizTxnList(c *gin.Context) {
	b := bizGet(c)
	q := h.DB.Model(&BizMaterialTxn{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if b.self() {
		q = q.Where("operator_id = ?", b.User.ID)
	}
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if mid := c.Query("materialId"); mid != "" {
		q = q.Where("material_id = ?", mid)
	}
	if k := c.Query("kind"); k == "in" || k == "out" {
		q = q.Where("kind = ?", k)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []BizMaterialTxn
	q.Order("created_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": total})
}

// bizTxnApply 在事务内登记一笔出入库并更新库存；出库库存不足返回错误
func bizTxnApply(tx *gorm.DB, m BizMaterial, kind string, qty, price float64, purpose string, purchaseID uint, b *bizCtx) (BizMaterialTxn, error) {
	var r *gorm.DB
	if kind == "out" {
		r = tx.Model(&BizMaterial{}).Where("id = ? AND stock >= ?", m.ID, qty).Update("stock", gorm.Expr("stock - ?", qty))
	} else {
		r = tx.Model(&BizMaterial{}).Where("id = ?", m.ID).Update("stock", gorm.Expr("stock + ?", qty))
	}
	if r.Error != nil {
		return BizMaterialTxn{}, r.Error
	}
	if r.RowsAffected == 0 {
		return BizMaterialTxn{}, fmt.Errorf("「%s」库存不足（当前 %g %s）", m.Name, m.Stock, m.Unit)
	}
	var after BizMaterial
	tx.Select("id, stock").Limit(1).Find(&after, m.ID)
	if price <= 0 {
		price = m.Price
	}
	t := BizMaterialTxn{MaterialID: m.ID, PlantID: m.PlantID, Name: m.Name, Unit: m.Unit, Kind: kind, Qty: qty, Price: price, Amount: bizR2(qty * price),
		After: after.Stock, Purpose: purpose, PurchaseID: purchaseID, OperatorID: b.User.ID, Operator: b.User.Name}
	return t, tx.Create(&t).Error
}

func (h *H) bizTxnCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		MaterialID uint    `json:"materialId"`
		Kind       string  `json:"kind"`
		Qty        float64 `json:"qty"`
		Price      float64 `json:"price"`
		Purpose    string  `json:"purpose"`
	}
	if c.ShouldBindJSON(&in) != nil || (in.Kind != "in" && in.Kind != "out") || in.Qty <= 0 || in.Price < 0 {
		resp.Fail(c, 400, "请选择出入库类型并填写大于 0 的数量")
		return
	}
	var m BizMaterial
	h.DB.Where("id = ? AND plant_id IN ?", in.MaterialID, b.sc.PlantIDs).Limit(1).Find(&m)
	if m.ID == 0 {
		resp.Fail(c, 404, "物资不存在或无权操作")
		return
	}
	if in.Kind == "out" && strings.TrimSpace(in.Purpose) == "" {
		resp.Fail(c, 400, "出库请填写领用用途")
		return
	}
	var t BizMaterialTxn
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var e error
		t, e = bizTxnApply(tx, m, in.Kind, in.Qty, in.Price, strings.TrimSpace(in.Purpose), 0, b)
		return e
	})
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	if in.Kind == "out" && t.After < m.SafeStock && m.Stock >= m.SafeStock {
		pname := h.plantNames([]uint{m.PlantID})[m.PlantID]
		h.bizNotify(h.bizPlantOrgPath(m.PlantID), 0, "system", fmt.Sprintf("%s 库存预警：%s", pname, m.Name),
			fmt.Sprintf("出库后库存 %g %s，低于安全库存 %g %s，请及时申请采购。", t.After, m.Unit, m.SafeStock, m.Unit), "/biz/material/stock", b.User.Name)
	}
	resp.OK(c, t)
}

// ---------------------------------------------------------------- 供应商

func (h *H) bizSupplierList(c *gin.Context) {
	sc := bizGet(c).sc
	q := bizOrgScope(h.DB.Model(&BizSupplier{}), sc.RootPath)
	if cat := c.Query("category"); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(name LIKE ? OR contact LIKE ?)", lk, lk)
	}
	if st := c.Query("status"); st != "" {
		q = q.Where("status = ?", st)
	}
	var list []BizSupplier
	q.Order("status, rating desc, id").Find(&list)
	for i := range list {
		list[i].Writable = bizOrgWritable(sc.RootPath, list[i].OrgPath)
	}
	resp.OK(c, list)
}

func (h *H) bizSupplierSave(c *gin.Context) {
	sc := bizGet(c).sc
	var in struct {
		Name     string `json:"name"`
		Category string `json:"category"`
		Contact  string `json:"contact"`
		Phone    string `json:"phone"`
		Address  string `json:"address"`
		Rating   int    `json:"rating"`
		Status   string `json:"status"`
		Remark   string `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" {
		resp.Fail(c, 400, "供应商名称必填")
		return
	}
	var s BizSupplier
	if id := c.Param("id"); id != "" {
		if h.DB.Limit(1).Find(&s, id); s.ID == 0 {
			resp.Fail(c, 404, "供应商不存在")
			return
		}
		if !bizOrgWritable(sc.RootPath, s.OrgPath) {
			resp.Fail(c, 403, "上级维护的供应商不可修改")
			return
		}
	} else {
		s.OrgPath, s.OrgName = sc.Org.Path, sc.Org.Name
		if !strings.HasPrefix(s.OrgPath, sc.RootPath) {
			s.OrgPath = sc.RootPath
		}
	}
	if in.Rating < 1 || in.Rating > 5 {
		in.Rating = 3
	}
	if in.Status != "disabled" {
		in.Status = "active"
	}
	s.Name, s.Category, s.Contact, s.Phone, s.Address = strings.TrimSpace(in.Name), strings.TrimSpace(in.Category), strings.TrimSpace(in.Contact), strings.TrimSpace(in.Phone), strings.TrimSpace(in.Address)
	s.Rating, s.Status, s.Remark = in.Rating, in.Status, in.Remark
	if err := h.DB.Save(&s).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	s.Writable = true
	resp.OK(c, s)
}

// ---------------------------------------------------------------- 采购申请与审批

func (h *H) bizPurchaseList(c *gin.Context) {
	b := bizGet(c)
	q := h.DB.Model(&BizPurchaseReq{}).Where("plant_id IN ?", b.sc.PlantIDs)
	switch st := c.Query("status"); st {
	case "":
	case "todo": // 待我审批
		sts := []string{"pending_region"}
		if b.admin() || b.Root.Type == "group" {
			sts = append(sts, "pending_group")
		}
		if !b.can("material.purchase.approve") {
			sts = []string{"-"}
		}
		q = q.Where("status IN ?", sts)
	case "mine":
		q = q.Where("applicant_id = ?", b.User.ID)
	default:
		q = q.Where("status = ?", st)
	}
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []BizPurchaseReq
	q.Order("created_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	for i := range list {
		list[i].PlantName, list[i].StatusName, list[i].CanApprove = names[list[i].PlantID], bizPurchaseStatusName[list[i].Status], b.purchaseCanApprove(list[i])
	}
	resp.OK(c, gin.H{"list": list, "total": total, "threshold": bizPurchaseGroupThreshold})
}

func (h *H) bizPurchaseGet(c *gin.Context, b *bizCtx) (BizPurchaseReq, bool) {
	var p BizPurchaseReq
	h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&p)
	if p.ID == 0 {
		resp.Fail(c, 404, "采购申请不存在或无权查看")
		return p, false
	}
	p.PlantName, p.StatusName, p.CanApprove = h.plantNames([]uint{p.PlantID})[p.PlantID], bizPurchaseStatusName[p.Status], b.purchaseCanApprove(p)
	return p, true
}

func (h *H) bizPurchaseDetail(c *gin.Context) {
	b := bizGet(c)
	p, ok := h.bizPurchaseGet(c, b)
	if !ok {
		return
	}
	var items []BizPurchaseItem
	h.DB.Where("req_id = ?", p.ID).Order("id").Find(&items)
	var flows []BizPurchaseFlow
	h.DB.Where("req_id = ?", p.ID).Order("created_at, id").Find(&flows)
	var sup BizSupplier
	if p.SupplierID > 0 {
		h.DB.Limit(1).Find(&sup, p.SupplierID)
	}
	resp.OK(c, gin.H{"purchase": p, "items": items, "flows": flows, "supplier": sup,
		"canReceive": p.Status == "approved" && b.can("material.txn"), "threshold": bizPurchaseGroupThreshold})
}

var bizPrSeq uint32

func (h *H) bizPurchaseCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID    uint   `json:"plantId"`
		Title      string `json:"title"`
		Reason     string `json:"reason"`
		SupplierID uint   `json:"supplierId"`
		Items      []struct {
			MaterialID uint    `json:"materialId"`
			Name       string  `json:"name"`
			Spec       string  `json:"spec"`
			Unit       string  `json:"unit"`
			Qty        float64 `json:"qty"`
			Price      float64 `json:"price"`
		} `json:"items"`
	}
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Title) == "" {
		resp.Fail(c, 400, "采购事由标题必填")
		return
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, 403, "无权为该厂站申请采购")
		return
	}
	if in.SupplierID > 0 {
		var n int64
		bizOrgScope(h.DB.Model(&BizSupplier{}), b.sc.RootPath).Where("id = ? AND status = ?", in.SupplierID, "active").Count(&n)
		if n == 0 {
			resp.Fail(c, 400, "供应商不存在或已停用")
			return
		}
	}
	items, amount := []BizPurchaseItem{}, 0.0
	for _, x := range in.Items {
		it := BizPurchaseItem{MaterialID: x.MaterialID, Name: strings.TrimSpace(x.Name), Spec: strings.TrimSpace(x.Spec), Unit: strings.TrimSpace(x.Unit), Qty: x.Qty, Price: x.Price}
		if x.MaterialID > 0 {
			var m BizMaterial
			if h.DB.Where("id = ? AND plant_id = ?", x.MaterialID, in.PlantID).Limit(1).Find(&m); m.ID == 0 {
				resp.Fail(c, 400, "采购明细中的物资不属于该厂站")
				return
			}
			if it.Name == "" {
				it.Name = m.Name
			}
			if it.Spec == "" {
				it.Spec = m.Spec
			}
			if it.Unit == "" {
				it.Unit = m.Unit
			}
		}
		if it.Name == "" || it.Qty <= 0 || it.Price < 0 {
			resp.Fail(c, 400, "采购明细需填写名称、大于 0 的数量和单价")
			return
		}
		it.Amount = bizR2(it.Qty * it.Price)
		amount += it.Amount
		items = append(items, it)
	}
	if len(items) == 0 {
		resp.Fail(c, 400, "请至少填写一条采购明细")
		return
	}
	p := BizPurchaseReq{Code: fmt.Sprintf("PR%s%02d", bizNow().Format("060102150405"), atomic.AddUint32(&bizPrSeq, 1)%100), Title: strings.TrimSpace(in.Title),
		PlantID: in.PlantID, OrgPath: h.bizPlantOrgPath(in.PlantID), SupplierID: in.SupplierID, Applicant: b.User.Name, ApplicantID: b.User.ID,
		Amount: bizR2(amount), Reason: strings.TrimSpace(in.Reason), Status: "pending_region"}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&p).Error; err != nil {
			return err
		}
		for i := range items {
			items[i].ReqID = p.ID
		}
		return tx.Create(&items).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	pname := h.plantNames([]uint{p.PlantID})[p.PlantID]
	h.bizNotify(p.OrgPath, b.User.ID, "approve", pname+" 采购申请待审批："+p.Title, fmt.Sprintf("%s 申请，金额 ¥%.2f。", b.User.Name, p.Amount),
		fmt.Sprintf("/biz/material/purchase?id=%d", p.ID), b.User.Name)
	p.StatusName = bizPurchaseStatusName[p.Status]
	resp.OK(c, p)
}

func (h *H) bizPurchaseApprove(c *gin.Context) {
	b := bizGet(c)
	p, ok := h.bizPurchaseGet(c, b)
	if !ok {
		return
	}
	if !p.CanApprove {
		resp.Fail(c, 403, "当前环节「"+p.StatusName+"」不在您的审批权限内")
		return
	}
	var in struct {
		Pass    bool   `json:"pass"`
		Opinion string `json:"opinion"`
	}
	c.ShouldBindJSON(&in)
	op := strings.TrimSpace(in.Opinion)
	if !in.Pass && op == "" {
		resp.Fail(c, 400, "请填写驳回原因")
		return
	}
	if op == "" {
		op = "同意"
	}
	groupLevel := b.admin() || b.Root.Type == "group"
	stage, next := "region", "rejected"
	if p.Status == "pending_group" || groupLevel {
		stage = "group"
	}
	if in.Pass {
		next = "approved"
		if p.Status == "pending_region" && !groupLevel && p.Amount >= bizPurchaseGroupThreshold {
			next = "pending_group"
		}
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		r := tx.Model(&BizPurchaseReq{}).Where("id = ? AND status = ?", p.ID, p.Status).Update("status", next)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 0 {
			return fmt.Errorf("申请状态已变化，请刷新后重试")
		}
		return tx.Create(&BizPurchaseFlow{ReqID: p.ID, Stage: stage, ApproverID: b.User.ID, Approver: b.User.Name,
			Result: map[bool]string{true: "pass", false: "reject"}[in.Pass], Opinion: op}).Error
	})
	if err != nil {
		resp.Fail(c, 409, err.Error())
		return
	}
	h.bizNotify(p.OrgPath, b.User.ID, "approve", fmt.Sprintf("采购申请%s：%s", bizPurchaseStatusName[next], p.Title), b.User.Name+"："+op,
		fmt.Sprintf("/biz/material/purchase?id=%d", p.ID), b.User.Name)
	resp.OK(c, gin.H{"id": p.ID, "status": next, "statusName": bizPurchaseStatusName[next]})
}

// bizPurchaseReceive 已批准的申请到货入库：明细关联了物资档案的逐条入库，其余仅记录
func (h *H) bizPurchaseReceive(c *gin.Context) {
	b := bizGet(c)
	p, ok := h.bizPurchaseGet(c, b)
	if !ok {
		return
	}
	if p.Status != "approved" {
		resp.Fail(c, 400, "仅已批准的申请可以入库")
		return
	}
	var items []BizPurchaseItem
	h.DB.Where("req_id = ?", p.ID).Find(&items)
	n := 0
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		r := tx.Model(&BizPurchaseReq{}).Where("id = ? AND status = ?", p.ID, "approved").Update("status", "received")
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 0 {
			return fmt.Errorf("申请状态已变化，请刷新后重试")
		}
		for _, it := range items {
			if it.MaterialID == 0 {
				continue
			}
			var m BizMaterial
			if tx.Where("id = ? AND plant_id = ?", it.MaterialID, p.PlantID).Limit(1).Find(&m); m.ID == 0 {
				continue
			}
			if _, err := bizTxnApply(tx, m, "in", it.Qty, it.Price, "采购入库 "+p.Code, p.ID, b); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 409, err.Error())
		return
	}
	resp.OK(c, gin.H{"id": p.ID, "status": "received", "statusName": bizPurchaseStatusName["received"], "stocked": n})
}

// ---------------------------------------------------------------- 演示数据

func (h *H) bizSeedMaterial() {
	db := h.DB
	var plants []model.Plant
	if db.Order("id").Find(&plants); len(plants) == 0 {
		return
	}
	var grp model.Org
	db.Where("type = ?", "group").Order("id").Limit(1).Find(&grp)
	r := rand.New(rand.NewSource(20261212))
	now := time.Now()

	var n int64
	db.Model(&BizSupplier{}).Count(&n)
	if n == 0 && grp.ID > 0 {
		sups := []BizSupplier{
			{Name: "苏州清源水处理药剂有限公司", Category: "药剂", Contact: "沈经理", Phone: "0512-6551xxxx", Address: "苏州市相城区", Rating: 5},
			{Name: "江苏华澄环保材料有限公司", Category: "药剂", Contact: "钱经理", Phone: "0510-8233xxxx", Address: "无锡市新吴区", Rating: 4},
			{Name: "上海科仪分析仪器有限公司", Category: "化验试剂", Contact: "孙工", Phone: "021-5466xxxx", Address: "上海市闵行区", Rating: 4},
			{Name: "南京宁风鼓风机设备有限公司", Category: "备品备件", Contact: "李工", Phone: "025-5281xxxx", Address: "南京市江宁区", Rating: 4},
			{Name: "苏州吴中泵阀机电有限公司", Category: "备品备件", Contact: "周经理", Phone: "0512-6620xxxx", Address: "苏州市吴中区", Rating: 3},
			{Name: "无锡光源紫外设备有限公司", Category: "备品备件", Contact: "吴工", Phone: "0510-8519xxxx", Address: "无锡市滨湖区", Rating: 4},
			{Name: "苏州安盾劳保用品有限公司", Category: "劳保", Contact: "郑经理", Phone: "0512-6878xxxx", Address: "苏州市姑苏区", Rating: 3},
			{Name: "昆山恒通化工贸易有限公司", Category: "药剂", Contact: "王经理", Phone: "0512-5737xxxx", Address: "昆山市", Rating: 2, Status: "disabled", Remark: "2026 年供货延迟两次，暂停合作"},
		}
		for i := range sups {
			sups[i].OrgPath, sups[i].OrgName = grp.Path, grp.Name
			if sups[i].Status == "" {
				sups[i].Status = "active"
			}
		}
		db.Create(&sups)
	}

	db.Model(&BizMaterial{}).Count(&n)
	if n == 0 {
		tpl := []BizMaterial{
			{Code: "YJ-001", Name: "聚合氯化铝 PAC", Spec: "液体 10%", Unit: "t", Category: "药剂", Stock: 30, SafeStock: 10, Price: 2400, Location: "加药间储罐"},
			{Code: "YJ-002", Name: "乙酸钠（碳源）", Spec: "液体 25%", Unit: "t", Category: "药剂", Stock: 20, SafeStock: 8, Price: 3200, Location: "碳源储罐"},
			{Code: "YJ-003", Name: "阳离子聚丙烯酰胺 PAM", Spec: "1200 万分子量", Unit: "kg", Category: "药剂", Stock: 800, SafeStock: 300, Price: 18, Location: "污泥脱水间"},
			{Code: "YJ-004", Name: "次氯酸钠", Spec: "有效氯 10%", Unit: "t", Category: "药剂", Stock: 12, SafeStock: 4, Price: 900, Location: "消毒间储罐"},
			{Code: "SJ-001", Name: "COD 消解试剂", Spec: "0-150 mg/L", Unit: "盒", Category: "化验试剂", Stock: 40, SafeStock: 15, Price: 260, Location: "化验室试剂柜"},
			{Code: "SJ-002", Name: "氨氮纳氏试剂", Spec: "500 mL", Unit: "瓶", Category: "化验试剂", Stock: 25, SafeStock: 10, Price: 85, Location: "化验室试剂柜"},
			{Code: "BJ-001", Name: "鼓风机进风过滤棉", Spec: "G4 初效", Unit: "套", Category: "备品备件", Stock: 6, SafeStock: 4, Price: 1200, Location: "备件仓库 A-01"},
			{Code: "BJ-002", Name: "粗格栅耙齿", Spec: "不锈钢 304", Unit: "个", Category: "备品备件", Stock: 30, SafeStock: 20, Price: 150, Location: "备件仓库 A-03"},
			{Code: "BJ-003", Name: "潜污泵机械密封", Spec: "Φ45", Unit: "套", Category: "备品备件", Stock: 4, SafeStock: 2, Price: 2600, Location: "备件仓库 B-02"},
			{Code: "BJ-004", Name: "紫外消毒灯管", Spec: "320 W 低压高强", Unit: "支", Category: "备品备件", Stock: 24, SafeStock: 12, Price: 680, Location: "备件仓库 B-05"},
			{Code: "LB-001", Name: "防毒面具滤盒", Spec: "综合型", Unit: "个", Category: "劳保", Stock: 20, SafeStock: 10, Price: 45, Location: "劳保仓"},
			{Code: "LB-002", Name: "耐酸碱手套", Spec: "加长型", Unit: "双", Category: "劳保", Stock: 50, SafeStock: 30, Price: 12, Location: "劳保仓"},
		}
		purposes := []string{"日常投加", "设备检修更换", "化验室日常检测", "班组领用", "污泥脱水投加"}
		operators := []string{"王工", "李班长", "张工", "陈工"}
		for _, p := range plants {
			for _, t := range tpl {
				m := t
				m.PlantID = p.ID
				m.Stock = math.Round(t.Stock * (0.7 + r.Float64()*0.6))
				if r.Float64() < 0.12 { // 少量低于安全库存，用于预警演示
					m.Stock = math.Floor(t.SafeStock * (0.3 + r.Float64()*0.5))
				}
				if db.Create(&m).Error != nil {
					continue
				}
				// 由当前库存倒推近 30 天流水，保证每笔 After 与库存连续
				var txns []BizMaterialTxn
				after := m.Stock
				for k := 0; k < 6; k++ {
					at := now.Add(-time.Duration(k*5*24+r.Intn(96)) * time.Hour)
					kind := "out"
					if k%3 == 2 {
						kind = "in"
					}
					q := math.Max(1, math.Round(t.SafeStock*(0.2+r.Float64()*0.4)))
					if kind == "in" && after-q < 0 {
						kind = "out"
					}
					tx := BizMaterialTxn{MaterialID: m.ID, PlantID: p.ID, Name: m.Name, Unit: m.Unit, Kind: kind, Qty: q, Price: m.Price, Amount: bizR2(q * m.Price),
						After: after, Operator: operators[r.Intn(len(operators))]}
					if kind == "in" {
						tx.Purpose, after = "采购入库", after-q
					} else {
						tx.Purpose, after = purposes[r.Intn(len(purposes))], after+q
					}
					tx.CreatedAt, tx.UpdatedAt = at, at
					txns = append(txns, tx)
				}
				db.CreateInBatches(txns, 50)
			}
		}
	}

	db.Model(&BizPurchaseReq{}).Count(&n)
	if n > 0 {
		return
	}
	// 审批人：区域 group_mgr（按组织路径匹配厂站）与集团 group_mgr
	var role model.Role
	db.Where("code = ?", "group_mgr").Limit(1).Find(&role)
	var mgrs []model.User
	if role.ID > 0 {
		db.Where("role_id = ?", role.ID).Find(&mgrs)
	}
	var orgs []model.Org
	db.Find(&orgs)
	om := map[uint]model.Org{}
	for _, o := range orgs {
		om[o.ID] = o
	}
	plantMgr := h.bizPlantMgrOf()
	var sups []BizSupplier
	db.Where("status = ?", "active").Order("id").Find(&sups)
	supOf := func(cat string) uint {
		for _, s := range sups {
			if s.Category == cat {
				return s.ID
			}
		}
		return 0
	}
	for i, p := range plants {
		po := om[p.OrgID]
		var region, group model.User
		for _, u := range mgrs {
			o := om[u.OrgID]
			if o.Type == "group" && group.ID == 0 {
				group = u
			}
			if o.Type == "region" && strings.HasPrefix(po.Path, o.Path) {
				region = u
			}
		}
		app := plantMgr[p.OrgID]
		if app.ID == 0 {
			app.Name = "设备物资员"
		}
		var mats []BizMaterial
		db.Where("plant_id = ?", p.ID).Find(&mats)
		mat := func(code string) BizMaterial {
			for _, m := range mats {
				if m.Code == code {
					return m
				}
			}
			return BizMaterial{}
		}
		demo := []struct {
			title, reason, code, cat string
			qty                      float64
			status                   string
		}{
			{"PAC 药剂季度采购", "四季度 PAC 用量增加，库存仅能维持两周。", "YJ-001", "药剂", 30, []string{"pending_group", "approved", "pending_region"}[i%3]},
			{"化验试剂补充采购", "COD 消解试剂即将用完，保障日常检测。", "SJ-001", "化验试剂", 40, []string{"pending_region", "received", "approved"}[i%3]},
			{"鼓风机过滤棉更换采购", "鼓风机进风压差升高，按保养计划更换过滤棉。", "BJ-001", "备品备件", 6, []string{"received", "rejected", "pending_region"}[i%3]},
		}
		for j, d := range demo {
			m := mat(d.code)
			if m.ID == 0 {
				continue
			}
			at := now.Add(-time.Duration((j+1)*30+r.Intn(48)) * time.Hour)
			amt := bizR2(d.qty * m.Price)
			pr := BizPurchaseReq{Code: fmt.Sprintf("PRB%s%02d%d", now.Format("0601"), i, j), Title: d.title, PlantID: p.ID, OrgPath: po.Path, SupplierID: supOf(d.cat),
				Applicant: app.Name, ApplicantID: app.ID, Amount: amt, Reason: d.reason, Status: d.status}
			pr.CreatedAt, pr.UpdatedAt = at, at
			if db.Create(&pr).Error != nil {
				continue
			}
			it := BizPurchaseItem{ReqID: pr.ID, MaterialID: m.ID, Name: m.Name, Spec: m.Spec, Unit: m.Unit, Qty: d.qty, Price: m.Price, Amount: amt}
			it.CreatedAt, it.UpdatedAt = at, at
			db.Create(&it)
			var flows []BizPurchaseFlow
			add := func(stage string, u model.User, res, op string, t time.Time) {
				if u.ID == 0 {
					u.Name = map[string]string{"region": "区域负责人", "group": "集团负责人"}[stage]
				}
				f := BizPurchaseFlow{ReqID: pr.ID, Stage: stage, ApproverID: u.ID, Approver: u.Name, Result: res, Opinion: op}
				f.CreatedAt, f.UpdatedAt = t, t
				flows = append(flows, f)
			}
			t1, t2 := at.Add(3*time.Hour), at.Add(20*time.Hour)
			big := amt >= bizPurchaseGroupThreshold
			switch d.status {
			case "pending_group":
				add("region", region, "pass", "同意，报集团审批", t1)
			case "approved", "received":
				add("region", region, "pass", "同意", t1)
				if big {
					add("group", group, "pass", "同意采购，注意比价", t2)
				}
			case "rejected":
				add("region", region, "reject", "库存尚可维持一个月，暂缓采购", t1)
			}
			if len(flows) > 0 {
				db.Create(&flows)
			}
		}
	}
}
