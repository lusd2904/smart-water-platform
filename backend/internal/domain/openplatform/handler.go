package openplatform

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net"
	"net/http"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
	"time"
)

type Handler struct{ DB *gorm.DB }

func NewHandler(db *gorm.DB) *Handler { return &Handler{DB: db} }
func (h *Handler) RegisterAssetRoutes(g *gin.RouterGroup) {
	g.GET("/assets", h.assets)
	g.POST("/assets", h.createAsset)
	g.PUT("/assets/:id/review", h.reviewAsset)
	g.GET("/costs", h.costs)
	g.POST("/costs", h.createCost)
	g.PUT("/costs/:id/review", h.reviewCost)
	g.GET("/products", h.products)
	g.POST("/products", h.createProduct)
	g.PUT("/products/:id/publish", h.publishProduct)
}
func (h *Handler) RegisterOpenRoutes(g *gin.RouterGroup) {
	g.GET("/consumers", h.consumers)
	g.POST("/consumers", h.createConsumer)
	g.POST("/sandbox/verify", h.verifySandbox)
	g.GET("/webhooks", h.webhooks)
	g.POST("/webhooks", h.createWebhook)
	g.PUT("/webhooks/:id/replay", h.replayWebhook)
}
func (h *Handler) RegisterAIRoutes(g *gin.RouterGroup) {
	g.GET("/models", h.models)
	g.POST("/models", h.createModel)
	g.PUT("/models/:id/approve", h.approveModel)
	g.PUT("/models/:id/traffic", h.traffic)
	g.PUT("/models/:id/rollback", h.rollback)
	g.GET("/nodes", h.nodes)
	g.POST("/nodes", h.createNode)
	g.PUT("/nodes/:id/upgrade", h.upgradeNode)
	g.GET("/kg/relations", h.relations)
	g.POST("/kg/relations", h.createRelation)
	g.PUT("/kg/relations/:id/sign", h.signRelation)
	g.GET("/kg/path", h.path)
}
func bad(c *gin.Context, n int, s string) { resp.Fail(c, n, s) }
func plantIDs(c *gin.Context) []uint {
	s := mw.Get(c)
	if s == nil {
		return nil
	}
	return s.PlantIDs
}
func scoped(db *gorm.DB, c *gin.Context) *gorm.DB {
	if raw, exists := c.GetQuery("plantId"); exists {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 || !httputil.ContainsPlant(plantIDs(c), uint(id)) {
			bad(c, 403, "厂站参数无效或数据权限不足")
			return db.Where("1 = 0")
		}
		return db.Where("plant_id = ?", uint(id))
	}
	return httputil.ApplyPlantScope(db, "plant_id", plantIDs(c))
}
func (h *Handler) assets(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	var x []AssetRegister
	if err := scoped(h.DB.Model(&AssetRegister{}), c).Order("id desc").Find(&x).Error; err != nil {
		bad(c, 500, "查询失败")
		return
	}
	resp.OK(c, x)
}
func (h *Handler) createAsset(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	var x AssetRegister
	if c.ShouldBindJSON(&x) != nil || x.PlantID == 0 || x.Name == "" || x.Source == "" || x.OwnershipBasis == "" || x.CostVoucher == "" {
		bad(c, 400, "来源、权属依据与成本凭证必填")
		return
	}
	if !httputil.ContainsPlant(plantIDs(c), x.PlantID) {
		bad(c, 403, "厂站数据权限不足")
		return
	}
	x.Status = "draft"
	if err := h.DB.Create(&x).Error; err != nil {
		bad(c, 500, "登记失败")
		return
	}
	resp.OK(c, x)
}
func (h *Handler) costs(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	var rows []AssetCost
	if err := scoped(h.DB.Model(&AssetCost{}), c).Order("id desc").Find(&rows).Error; err != nil {
		bad(c, 500, "查询失败")
		return
	}
	resp.OK(c, rows)
}
func (h *Handler) createCost(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	var row AssetCost
	if c.ShouldBindJSON(&row) != nil || row.PlantID == 0 || row.AssetID == 0 || strings.TrimSpace(row.VoucherNo) == "" || row.Amount <= 0 {
		bad(c, 400, "资产、成本凭证号和正金额必填")
		return
	}
	if !httputil.ContainsPlant(plantIDs(c), row.PlantID) {
		bad(c, 403, "厂站数据权限不足")
		return
	}
	var asset AssetRegister
	if scoped(h.DB, c).First(&asset, row.AssetID).Error != nil || asset.PlantID != row.PlantID || asset.CostVoucher != row.VoucherNo {
		bad(c, 404, "凭证编号或关联资产不匹配")
		return
	}
	if err := h.DB.Create(&row).Error; err != nil {
		bad(c, 500, "成本归集失败")
		return
	}
	resp.OK(c, row)
}
func (h *Handler) reviewCost(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	id, ok := getID(c)
	if !ok {
		bad(c, 400, "编号无效")
		return
	}
	var row AssetCost
	if err := scoped(h.DB, c).First(&row, id).Error; err != nil {
		bad(c, 404, "未找到成本凭证")
		return
	}
	if err := h.DB.Model(&row).Update("reviewed", true).Error; err != nil {
		bad(c, 500, "财务复核失败")
		return
	}
	var n int64
	if err := h.DB.Model(&AssetCost{}).Where("asset_id = ? AND reviewed = ?", row.AssetID, false).Count(&n).Error; err != nil {
		bad(c, 500, "复核失败")
		return
	}
	if n == 0 {
		if err := h.DB.Model(&AssetRegister{}).Where("id = ?", row.AssetID).Update("cost_reviewed", true).Error; err != nil {
			bad(c, 500, "资产财务复核失败")
			return
		}
	}
	resp.OK(c, gin.H{"reviewed": true})
}
func (h *Handler) reviewAsset(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	id, ok := getID(c)
	if !ok {
		bad(c, 400, "编号无效")
		return
	}
	var in struct {
		CostReviewed          bool   `json:"costReviewed"`
		Classification        string `json:"classification"`
		SensitiveRiskReviewed bool   `json:"sensitiveRiskReviewed"`
	}
	if c.ShouldBindJSON(&in) != nil {
		bad(c, 400, "参数无效")
		return
	}
	if !validClassification(in.Classification) {
		bad(c, 400, "分类分级须为一般数据、重要数据或核心数据")
		return
	}
	var x AssetRegister
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := scoped(tx, c).First(&x, id).Error; err != nil {
			return gorm.ErrRecordNotFound
		}
		var reviewedCosts int64
		if err := scoped(tx.Model(&AssetCost{}), c).Where("asset_id = ? AND reviewed = ?", x.ID, true).Count(&reviewedCosts).Error; err != nil {
			return err
		}
		if reviewedCosts == 0 {
			return gorm.ErrInvalidData
		}
		x.CostReviewed = true
		x.Classification = in.Classification
		x.SensitiveRiskReviewed = in.SensitiveRiskReviewed
		if err := tx.Save(&x).Error; err != nil {
			return err
		}
		if err := ReviewAsset(tx, id); err != nil {
			return err
		}
		x.Status = "registered"
		return tx.Save(&x).Error
	})
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			bad(c, 404, "未找到资产")
		} else if err == gorm.ErrInvalidData {
			bad(c, 409, "成本归集凭证尚未完成财务复核")
		} else if err == ErrDenied {
			bad(c, 409, "财务凭证、分类分级或敏感风险复核未通过")
		} else {
			bad(c, 500, "复核失败")
		}
		return
	}
	resp.OK(c, x)
}
func (h *Handler) products(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	var x []DataProduct
	if err := scoped(h.DB.Model(&DataProduct{}), c).Order("id desc").Find(&x).Error; err != nil {
		bad(c, 500, "查询失败")
		return
	}
	resp.OK(c, x)
}
func (h *Handler) createProduct(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	var x DataProduct
	if c.ShouldBindJSON(&x) != nil || x.PlantID == 0 || x.AssetID == 0 || x.Name == "" || x.ContractNo == "" || x.BillingMode == "" || x.Quota <= 0 {
		bad(c, 400, "产品、关联资产、合同、计费模式和正配额必填")
		return
	}
	if !httputil.ContainsPlant(plantIDs(c), x.PlantID) {
		bad(c, 403, "厂站数据权限不足")
		return
	}
	var a AssetRegister
	if scoped(h.DB, c).First(&a, x.AssetID).Error != nil || a.PlantID != x.PlantID {
		bad(c, 404, "关联资产不可用")
		return
	}
	x.Status = "draft"
	if err := h.DB.Create(&x).Error; err != nil {
		bad(c, 500, "创建失败")
		return
	}
	resp.OK(c, x)
}
func (h *Handler) publishProduct(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	id, ok := getID(c)
	var x DataProduct
	if !ok || scoped(h.DB, c).First(&x, id).Error != nil {
		bad(c, 404, "未找到产品")
		return
	}
	if PublishProduct(h.DB, id) != nil {
		bad(c, 409, "资产未登记或配额无效")
		return
	}
	resp.OK(c, gin.H{"status": "published"})
}
func (h *Handler) consumers(c *gin.Context) {
	var x []OpenConsumer
	if h.DB.Select("id,name,industry,key_prefix,ip_allowlist,quota,used,status,created_at").Find(&x).Error != nil {
		bad(c, 500, "查询失败")
		return
	}
	resp.OK(c, x)
}
func (h *Handler) createConsumer(c *gin.Context) {
	var in struct {
		Name        string `json:"name"`
		Industry    string `json:"industry"`
		Secret      string `json:"secret"`
		IPAllowlist string `json:"ipAllowlist"`
		Quota       int    `json:"quota"`
	}
	if c.ShouldBindJSON(&in) != nil || in.Name == "" || in.Industry == "" || len(in.Secret) < 24 || in.Quota <= 0 {
		bad(c, 400, "应用名称、行业和正配额必填")
		return
	}
	x := OpenConsumer{Name: in.Name, Industry: in.Industry, KeyHash: HashSecret(in.Secret), KeyPrefix: in.Secret[:min(8, len(in.Secret))], IPAllowlist: in.IPAllowlist, Quota: in.Quota}
	x.Status = "active"
	if err := h.DB.Create(&x).Error; err != nil {
		bad(c, 500, "登记失败")
		return
	}
	x.KeyHash = ""
	resp.OK(c, x)
}
func (h *Handler) verifySandbox(c *gin.Context) {
	var x struct {
		ConsumerID uint   `json:"consumerId"`
		Secret     string `json:"secret"`
		Body       string `json:"body"`
		Signature  string `json:"signature"`
		ClientIP   string `json:"clientIp"`
	}
	if c.ShouldBindJSON(&x) != nil {
		bad(c, 400, "参数无效")
		return
	}
	var a OpenConsumer
	if h.DB.First(&a, x.ConsumerID).Error != nil {
		bad(c, 404, "应用不存在")
		return
	}
	pass := a.Status == "active" && a.KeyHash == HashSecret(x.Secret) && a.Used < a.Quota && verifyHMAC(x.Secret, x.Body, x.Signature)
	if pass && strings.TrimSpace(a.IPAllowlist) != "" {
		pass = ipAllowed(c.ClientIP(), a.IPAllowlist)
	}
	if pass {
		res := h.DB.Model(&OpenConsumer{}).Where("id = ? AND status = ? AND used < quota", a.ID, "active").UpdateColumn("used", gorm.Expr("used + 1"))
		pass = res.Error == nil && res.RowsAffected == 1
	}
	resp.OK(c, gin.H{"passed": pass, "remaining": max(0, a.Quota-a.Used)})
}
func (h *Handler) webhooks(c *gin.Context) {
	var x []OpenWebhook
	if h.DB.Omit("secret_hash").Find(&x).Error != nil {
		bad(c, 500, "查询失败")
		return
	}
	resp.OK(c, x)
}
func (h *Handler) createWebhook(c *gin.Context) {
	var in struct {
		ConsumerID uint   `json:"consumerId"`
		TargetURL  string `json:"targetUrl"`
		Secret     string `json:"secret"`
	}
	if c.ShouldBindJSON(&in) != nil || in.ConsumerID == 0 || len(in.Secret) < 24 || ValidateWebhookURL(in.TargetURL) != nil {
		bad(c, 400, "回调域名不合法")
		return
	}
	x := OpenWebhook{ConsumerID: in.ConsumerID, TargetURL: in.TargetURL, SecretHash: HashSecret(in.Secret)}
	x.Status = "active"
	if err := h.DB.Create(&x).Error; err != nil {
		bad(c, 500, "创建失败")
		return
	}
	x.SecretHash = ""
	resp.OK(c, x)
}
func (h *Handler) replayWebhook(c *gin.Context) {
	id, ok := getID(c)
	var in struct {
		HumanSigned bool `json:"humanSigned"`
	}
	if !ok || c.ShouldBindJSON(&in) != nil || !in.HumanSigned {
		bad(c, 403, "死信重放须人工签审")
		return
	}
	r := h.DB.Model(&OpenWebhook{}).Where("id = ? AND dead_letter_state = ?", id, "dead").Update("dead_letter_state", "replaying")
	if r.Error != nil || r.RowsAffected == 0 {
		bad(c, 409, "当前状态不可重放")
		return
	}
	resp.OK(c, gin.H{"state": "replaying"})
}
func (h *Handler) models(c *gin.Context) {
	var x []AIModel
	if h.DB.Order("id desc").Find(&x).Error != nil {
		bad(c, 500, "查询失败")
		return
	}
	resp.OK(c, x)
}
func (h *Handler) createModel(c *gin.Context) {
	var x AIModel
	if c.ShouldBindJSON(&x) != nil || x.Name == "" || x.Version == "" {
		bad(c, 400, "模型名称和版本必填")
		return
	}
	x.Status = "draft"
	if h.DB.Create(&x).Error != nil {
		bad(c, 500, "登记失败")
		return
	}
	resp.OK(c, x)
}
func (h *Handler) approveModel(c *gin.Context) {
	id, ok := getID(c)
	if !ok || ApproveModel(h.DB, id, 85, 95) != nil {
		bad(c, 409, "基准分或安全阈值未达标")
		return
	}
	resp.OK(c, gin.H{"status": "approved"})
}
func (h *Handler) traffic(c *gin.Context) {
	id, ok := getID(c)
	var in struct {
		Percent int `json:"percent"`
	}
	if !ok || c.ShouldBindJSON(&in) != nil || SetModelTraffic(h.DB, id, in.Percent) != nil {
		bad(c, 409, "灰度比例无效或模型未审批")
		return
	}
	resp.OK(c, gin.H{"percent": in.Percent})
}
func (h *Handler) rollback(c *gin.Context) {
	id, ok := getID(c)
	if !ok || RollbackModel(h.DB, id) != nil {
		bad(c, 409, "模型不可回滚")
		return
	}
	resp.OK(c, gin.H{"status": "rolled_back"})
}
func (h *Handler) nodes(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	var x []AIEdgeNode
	if scoped(h.DB.Model(&AIEdgeNode{}), c).Find(&x).Error != nil {
		bad(c, 500, "查询失败")
		return
	}
	out := make([]gin.H, 0, len(x))
	for _, n := range x {
		out = append(out, gin.H{"id": n.ID, "name": n.Name, "plantId": n.PlantID, "online": NodeOnline(n, time.Now()), "hash": n.AlgorithmHash, "upgradeStatus": n.UpgradeStatus, "grayPercent": n.GrayPercent})
	}
	resp.OK(c, out)
}
func (h *Handler) createNode(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	var x AIEdgeNode
	if c.ShouldBindJSON(&x) != nil || x.PlantID == 0 || x.Name == "" || !httputil.ContainsPlant(plantIDs(c), x.PlantID) {
		bad(c, 403, "节点参数或厂站权限无效")
		return
	}
	x.UpgradeStatus = "idle"
	if h.DB.Create(&x).Error != nil {
		bad(c, 500, "登记失败")
		return
	}
	resp.OK(c, x)
}
func (h *Handler) upgradeNode(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	id, ok := getID(c)
	var in struct {
		Hash        string `json:"hash"`
		GrayPercent int    `json:"grayPercent"`
	}
	if !ok || c.ShouldBindJSON(&in) != nil || in.GrayPercent < 0 || in.GrayPercent > 100 {
		bad(c, 400, "升级参数无效")
		return
	}
	var n AIEdgeNode
	if scoped(h.DB, c).First(&n, id).Error != nil {
		bad(c, 404, "节点不存在")
		return
	}
	if len(in.Hash) != 64 || in.Hash != n.ExpectedHash {
		bad(c, 409, "算法包哈希预检失败")
		return
	}
	n.UpgradeStatus = "gray"
	n.GrayPercent = in.GrayPercent
	if h.DB.Save(&n).Error != nil {
		bad(c, 500, "升级失败")
		return
	}
	resp.OK(c, n)
}
func (h *Handler) relations(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	var x []AIKGRelation
	if scoped(h.DB.Model(&AIKGRelation{}), c).Find(&x).Error != nil {
		bad(c, 500, "查询失败")
		return
	}
	resp.OK(c, x)
}
func (h *Handler) createRelation(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	var x AIKGRelation
	if c.ShouldBindJSON(&x) != nil || x.PlantID == 0 || x.FromNode == "" || x.Relation == "" || x.ToNode == "" || !httputil.ContainsPlant(plantIDs(c), x.PlantID) {
		bad(c, 403, "关系参数或厂站权限无效")
		return
	}
	if x.CriticalAction && !x.HumanSigned {
		bad(c, 403, "关键动作关系须人工签审")
		return
	}
	if h.DB.Create(&x).Error != nil {
		bad(c, 500, "创建失败")
		return
	}
	resp.OK(c, x)
}
func (h *Handler) signRelation(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	id, ok := getID(c)
	var in struct {
		HumanSigned bool `json:"humanSigned"`
	}
	if !ok || c.ShouldBindJSON(&in) != nil || !in.HumanSigned {
		bad(c, 403, "关键动作关系须人工签审")
		return
	}
	var row AIKGRelation
	if err := scoped(h.DB, c).First(&row, id).Error; err != nil {
		bad(c, 404, "关系不存在")
		return
	}
	if !row.CriticalAction {
		bad(c, 409, "非关键动作关系无需签审")
		return
	}
	if err := h.DB.Model(&row).Update("human_signed", true).Error; err != nil {
		bad(c, 500, "签审失败")
		return
	}
	row.HumanSigned = true
	resp.OK(c, row)
}
func (h *Handler) path(c *gin.Context) {
	scoped(h.DB, c)
	if c.IsAborted() {
		return
	}
	var x []AIKGRelation
	if scoped(h.DB.Model(&AIKGRelation{}), c).Find(&x).Error != nil {
		bad(c, 500, "查询失败")
		return
	}
	p, err := KGPath(x, c.Query("from"), c.Query("to"), plantIDs(c))
	if err != nil {
		bad(c, 404, "未找到可访问的关联路径")
		return
	}
	resp.OK(c, gin.H{"path": p})
}
func getID(c *gin.Context) (uint, bool) {
	v, e := strconv.ParseUint(c.Param("id"), 10, 32)
	return uint(v), e == nil && v > 0
}
func verifyHMAC(secret, body, sig string) bool {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(body))
	v, e := hex.DecodeString(strings.TrimSpace(sig))
	return e == nil && hmac.Equal(v, mac.Sum(nil))
}
func ipAllowed(raw, list string) bool {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return false
	}
	for _, v := range strings.Split(list, ",") {
		v = strings.TrimSpace(v)
		if v == ip.String() {
			return true
		}
		if _, n, e := net.ParseCIDR(v); e == nil && n.Contains(ip) {
			return true
		}
	}
	return false
}

var _ = http.StatusOK
