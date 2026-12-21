package citizenplus

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"gorm.io/gorm/clause"
	"math"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/domain/publicopen"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

var phoneRe = regexp.MustCompile(`^1[3-9]\d{9}$`)

const notFoundText = "未查询到匹配记录，请核对户号与预留手机号后4位"

func RegisterBiz(db *gorm.DB, g *gin.RouterGroup) {
	if err := EnsureSchema(db); err != nil {
		return
	}
	g.Use(publicopen.BodyLimitMiddleware(16384))
	g.POST("/bills/:id/points", adminSettlePoints(db))
	g.GET("/redemptions", adminList[Redemption](db))
	g.GET("/outages", adminList[Outage](db))
	g.POST("/outages", adminCreateOutage(db))
	g.PUT("/outages/:id/end", adminEndOutage(db))
	g.GET("/subscriptions", adminList[Subscription](db))
	g.PUT("/subscriptions/:id/cancel", adminCancelSubscription(db))
	g.GET("/bills", adminList[Bill](db))
	g.POST("/bills", adminCreateBill(db))
	g.GET("/payments", adminList[Payment](db))
	g.POST("/payments", adminPay(db))
	g.PUT("/payments/:id/status", adminPaymentStatus(db))
	g.GET("/hearing-opinions", adminList[HearingOpinion](db))
	g.POST("/hearing-opinions/:id/reply", adminReply(db))
	g.GET("/points", adminList[PointAccount](db))
	g.POST("/redemptions", adminRedeem(db))
}

func RegisterPublic(db *gorm.DB, g *gin.RouterGroup) {
	queryLimiter := publicopen.NewSlidingLimiter(30, time.Minute)
	submitLimiter := publicopen.NewSlidingLimiter(12, time.Minute)
	g.Use(publicopen.BodyLimitMiddleware(16384))
	if err := EnsureSchema(db); err != nil {
		return
	}
	g.GET("/outage-map", limit(queryLimiter), func(c *gin.Context) {
		var rows []Outage
		q := db.Where("status = ?", "已发布")
		if err := q.Order("starts_at").Find(&rows).Error; err != nil {
			fail(c, 500, "停水公告暂不可用")
			return
		}
		resp.OK(c, rows)
	})
	g.POST("/subscriptions", limit(submitLimiter), func(c *gin.Context) {
		var in struct {
			PlantID uint   `json:"plantId"`
			Channel string `json:"channel"`
			Contact string `json:"contact"`
			Topics  string `json:"topics"`
		}
		if c.ShouldBindJSON(&in) != nil || in.PlantID == 0 || !validContact(in.Channel, in.Contact) || !validPlant(db, in.PlantID) {
			fail(c, 400, "订阅信息不完整或格式不正确")
			return
		}
		h := sha256.Sum256([]byte(in.Contact))
		row := Subscription{PlantID: in.PlantID, Channel: in.Channel, ContactMask: mask(in.Contact), ContactHash: hex.EncodeToString(h[:]), Topics: in.Topics, Status: "已订阅"}
		if err := db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "plant_id"}, {Name: "channel"}, {Name: "contact_hash"}}, DoUpdates: clause.AssignmentColumns([]string{"status", "topics"})}).Create(&row).Error; err != nil {
			fail(c, 500, "订阅登记失败")
			return
		}
		resp.OK(c, gin.H{"id": row.ID, "contactMask": row.ContactMask, "status": row.Status})
	})
	g.POST("/subscriptions/cancel", limit(submitLimiter), func(c *gin.Context) {
		var in struct {
			Channel string `json:"channel"`
			Contact string `json:"contact"`
			PlantID uint   `json:"plantId"`
		}
		if c.ShouldBindJSON(&in) != nil || !validContact(in.Channel, in.Contact) || !validPlant(db, in.PlantID) {
			fail(c, 400, "联系方式格式不正确")
			return
		}
		sum := sha256.Sum256([]byte(in.Contact))
		if err := db.Model(&Subscription{}).Where("plant_id = ? AND contact_hash = ? AND channel = ?", in.PlantID, hex.EncodeToString(sum[:]), in.Channel).Update("status", "已退订").Error; err != nil {
			fail(c, 500, "退订失败")
			return
		}
		resp.OK(c, gin.H{"status": "已退订"})
	})
	g.POST("/hearing-opinions", limit(submitLimiter), func(c *gin.Context) {
		var in struct {
			PlantID uint   `json:"plantId"`
			Hearing string `json:"hearing"`
			Name    string `json:"name"`
			Opinion string `json:"opinion"`
		}
		if c.ShouldBindJSON(&in) != nil || !validPlant(db, in.PlantID) || len([]rune(in.Name)) > 32 || len([]rune(in.Hearing)) > 128 || len([]rune(in.Opinion)) > 2000 || strings.TrimSpace(in.Opinion) == "" {
			fail(c, 400, "听证意见信息不完整")
			return
		}
		o := HearingOpinion{PlantID: in.PlantID, Hearing: in.Hearing, NameMask: maskName(in.Name), Opinion: strings.TrimSpace(in.Opinion), Status: "待答复"}
		if err := db.Create(&o).Error; err != nil {
			fail(c, 500, "提交听证意见失败")
			return
		}
		resp.OK(c, gin.H{"id": o.ID, "status": o.Status})
	})
	g.GET("/hearing-opinions", limit(queryLimiter), func(c *gin.Context) {
		var rows []HearingOpinion
		if err := db.Select("id, plant_id, hearing, name_mask, opinion, reply, status, created_at, updated_at").Order("created_at desc").Limit(100).Find(&rows).Error; err != nil {
			fail(c, 500, "听证意见暂不可用")
			return
		}
		out := make([]gin.H, 0, len(rows))
		for _, r := range rows {
			out = append(out, gin.H{"id": r.ID, "hearing": r.Hearing, "nameMask": "市民**", "opinion": redact(r.Opinion), "reply": redact(r.Reply), "status": r.Status})
		}
		resp.OK(c, out)
	})
	g.GET("/bill-query", limit(queryLimiter), func(c *gin.Context) {
		account := strings.TrimSpace(c.Query("accountNo"))
		phone4 := strings.TrimSpace(c.Query("phone4"))
		var b Bill
		if account == "" || !regexp.MustCompile(`^\d{4}$`).MatchString(phone4) || db.Where("account_no = ?", account).First(&b).Error != nil || subtle.ConstantTimeCompare([]byte(b.PhoneHash), []byte(digest(account+":"+phone4))) != 1 {
			fail(c, 404, notFoundText)
			return
		}
		var a PointAccount
		if err := db.Where("plant_id = ? AND account_no = ?", b.PlantID, account).First(&a).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			fail(c, 500, "积分查询暂不可用")
			return
		}
		resp.OK(c, gin.H{"bill": gin.H{"accountNo": b.AccountNo, "period": b.Period, "phoneMask": b.PhoneMask, "amount": b.Amount, "usageM3": b.UsageM3, "status": b.Status}, "points": a.Balance})
	})
}

func adminList[T any](db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var rows []T
		q := httputil.ApplyPlantScope(db, "plant_id", mw.Get(c).PlantIDs)
		if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
			var id uint
			if _, err := fmtSscan(raw, &id); err != nil {
				fail(c, 400, "厂站编号不正确")
				return
			}
			scope := mw.Get(c).PlantIDs
			if !httputil.ContainsPlant(scope, id) {
				fail(c, 403, "无权查看该厂站数据")
				return
			}
			q = q.Where("plant_id = ?", id)
		}
		if err := q.Order("id desc").Find(&rows).Error; err != nil {
			fail(c, 500, "查询失败")
			return
		}
		resp.OK(c, gin.H{"list": rows})
	}
}
func adminCreateOutage(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var x Outage
		if c.ShouldBindJSON(&x) != nil || x.PlantID == 0 || x.Latitude < -90 || x.Latitude > 90 || x.Longitude < -180 || x.Longitude > 180 || x.EndsAt <= x.StartsAt {
			fail(c, 400, "停水公告信息不完整或坐标时间不正确")
			return
		}
		if !allowPlant(c, x.PlantID) {
			return
		}
		x.ID = 0
		start, e1 := time.Parse(time.RFC3339, x.StartsAt)
		end, e2 := time.Parse(time.RFC3339, x.EndsAt)
		if e1 != nil || e2 != nil || !end.After(start) || strings.TrimSpace(x.Title) == "" || strings.TrimSpace(x.Areas) == "" {
			fail(c, 400, "公告标题、片区或时间不正确")
			return
		}
		x.Status = "已发布"
		if err := db.Create(&x).Error; err != nil {
			fail(c, 500, "发布停水公告失败")
			return
		}
		resp.OK(c, x)
	}
}
func adminEndOutage(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var x Outage
		if db.First(&x, c.Param("id")).Error != nil {
			fail(c, 404, "停水公告不存在")
			return
		}
		if !allowPlant(c, x.PlantID) {
			return
		}
		x.Status = "已结束"
		if err := db.Save(&x).Error; err != nil {
			fail(c, 500, "结束停水公告失败")
			return
		}
		resp.OK(c, x)
	}
}
func adminCancelSubscription(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var row Subscription
		if db.First(&row, "id = ?", c.Param("id")).Error != nil {
			fail(c, 404, "订阅记录不存在")
			return
		}
		if !allowPlant(c, row.PlantID) {
			return
		}
		if err := db.Model(&Subscription{}).Where("id = ?", c.Param("id")).Update("status", "已退订").Error; err != nil {
			fail(c, 500, "退订失败")
			return
		}
		resp.OK(c, gin.H{"status": "已退订"})
	}
}
func adminCreateBill(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			PlantID   uint    `json:"plantId"`
			AccountNo string  `json:"accountNo"`
			Period    string  `json:"period"`
			Phone     string  `json:"phone"`
			Amount    float64 `json:"amount"`
			UsageM3   float64 `json:"usageM3"`
		}
		if c.ShouldBindJSON(&in) != nil || !phoneRe.MatchString(in.Phone) || len(in.AccountNo) > 48 || in.AccountNo == "" || !regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`).MatchString(in.Period) || in.UsageM3 < 0 || math.IsNaN(in.Amount) || math.IsInf(in.Amount, 0) || math.IsNaN(in.UsageM3) || math.IsInf(in.UsageM3, 0) {
			fail(c, 400, "账单信息或手机号不正确")
			return
		}
		x := Bill{PlantID: in.PlantID, AccountNo: in.AccountNo, Period: in.Period, PhoneMask: mask(in.Phone), PhoneHash: digest(in.AccountNo + ":" + in.Phone[7:]), Amount: httputil.Round2(in.Amount), UsageM3: httputil.Round2(in.UsageM3), Status: "待缴"}
		if x.PlantID == 0 || x.Amount < 0 {
			fail(c, 400, "账单金额或信息不正确")
			return
		}
		if !allowPlant(c, x.PlantID) {
			return
		}
		if err := db.Create(&x).Error; err != nil {
			fail(c, 400, "账期账单已存在或写入失败")
			return
		}
		resp.OK(c, x)
	}
}
func adminPay(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var x struct {
			Account string `json:"accountNo"`
			Period  string `json:"period"`
			Key     string `json:"idempotencyKey"`
			Channel string `json:"channel"`
		}
		if c.ShouldBindJSON(&x) != nil || x.Account == "" || x.Period == "" || x.Key == "" || !oneOf(x.Channel, "微信", "支付宝") {
			fail(c, 400, "缴费信息不完整或渠道不正确")
			return
		}
		var bill Bill
		if db.Where("account_no = ? AND period = ?", x.Account, x.Period).First(&bill).Error != nil {
			fail(c, 404, "账单不存在")
			return
		}
		if !allowPlant(c, bill.PlantID) {
			return
		}
		p, err := (Engine{db}).Pay(x.Account, x.Period, x.Key, x.Channel)
		if err != nil {
			fail(c, 400, err.Error())
			return
		}
		resp.OK(c, p)
	}
}
func adminPaymentStatus(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var x struct {
			Status string `json:"status"`
		}
		if c.ShouldBindJSON(&x) != nil {
			fail(c, 400, "支付状态不正确")
			return
		}
		var id uint
		if _, err := fmtSscan(c.Param("id"), &id); err != nil {
			fail(c, 400, "单据编号不正确")
			return
		}
		var row Payment
		if db.First(&row, id).Error != nil {
			fail(c, 404, "单据不存在")
			return
		}
		if !allowPlant(c, row.PlantID) {
			return
		}
		if err := (Engine{db}).WritePaymentStatus(id, x.Status); err != nil {
			fail(c, 400, err.Error())
			return
		}
		resp.OK(c, gin.H{"status": x.Status})
	}
}
func adminReply(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var x struct {
			Reply string `json:"reply"`
		}
		if c.ShouldBindJSON(&x) != nil || strings.TrimSpace(x.Reply) == "" {
			fail(c, 400, "请填写官方答复")
			return
		}
		var id uint
		if _, err := fmtSscan(c.Param("id"), &id); err != nil {
			fail(c, 400, "意见编号不正确")
			return
		}
		var row HearingOpinion
		if db.First(&row, id).Error != nil {
			fail(c, 404, "意见不存在")
			return
		}
		if !allowPlant(c, row.PlantID) {
			return
		}
		if err := (Engine{db}).ArchiveReply(id, x.Reply); err != nil {
			fail(c, 400, "答复归档失败")
			return
		}
		resp.OK(c, gin.H{"status": "已答复"})
	}
}
func adminRedeem(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var x struct {
			PlantID uint   `json:"plantId"`
			Account string `json:"accountNo"`
			Item    string `json:"item"`
			Points  int    `json:"points"`
		}
		if c.ShouldBindJSON(&x) != nil {
			fail(c, 400, "核销信息不正确")
			return
		}
		if !allowPlant(c, x.PlantID) {
			return
		}
		if strings.TrimSpace(x.Item) == "" {
			fail(c, 400, "请填写兑换物品")
			return
		}
		r, err := (Engine{db}).Redeem(x.PlantID, x.Account, x.Item, x.Points)
		if err != nil {
			status := 400
			fail(c, status, err.Error())
			return
		}
		resp.OK(c, r)
	}
}
func limit(l *publicopen.SlidingLimiter) gin.HandlerFunc {
	return publicopen.RateLimitMiddleware(l, nil, "请求过于频繁，请稍后再试")
}
func fail(c *gin.Context, status int, msg string) { resp.Fail(c, status, msg) }
func oneOf(s string, values ...string) bool {
	for _, v := range values {
		if s == v {
			return true
		}
	}
	return false
}
func mask(s string) string {
	if strings.Contains(s, "@") {
		parts := strings.Split(s, "@")
		return "***@" + parts[len(parts)-1]
	}
	if len(s) < 7 {
		return "****"
	}
	return s[:3] + "****" + s[len(s)-4:]
}
func maskName(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) == 0 {
		return "市民"
	}
	if len(r) == 1 {
		return "*"
	}
	return string(r[0]) + strings.Repeat("*", len(r)-1)
}
func fmtSscan(s string, v *uint) (int, error) {
	n, err := strconv.ParseUint(s, 10, 32)
	*v = uint(n)
	return 1, err
}

func allowPlant(c *gin.Context, id uint) bool {
	if !httputil.ContainsPlant(mw.Get(c).PlantIDs, id) {
		fail(c, 403, "无权操作该厂站数据")
		return false
	}
	return true
}
func validPlant(db *gorm.DB, id uint) bool {
	if id == 0 || !db.Migrator().HasTable("plants") {
		return false
	}
	var n int64
	return db.Table("plants").Where("id = ?", id).Count(&n).Error == nil && n == 1
}
func digest(s string) string { x := sha256.Sum256([]byte(s)); return hex.EncodeToString(x[:]) }
func validContact(channel, s string) bool {
	if len(s) > 128 || len(s) < 3 {
		return false
	}
	switch channel {
	case "短信":
		return phoneRe.MatchString(s)
	case "邮件":
		a, err := mail.ParseAddress(s)
		return err == nil && a.Address == s
	case "微信":
		return regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{5,31}$`).MatchString(s)
	}
	return false
}
func redact(s string) string {
	return regexp.MustCompile(`1[3-9]\d{9}`).ReplaceAllString(s, "手机号已隐藏")
}
func adminSettlePoints(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var b Bill
		if db.First(&b, "id = ?", c.Param("id")).Error != nil {
			fail(c, 404, "账单不存在")
			return
		}
		if !allowPlant(c, b.PlantID) {
			return
		}
		a, err := (Engine{db}).SettlePoints(b.ID)
		if err != nil {
			fail(c, 400, "积分核算失败")
			return
		}
		resp.OK(c, a)
	}
}
