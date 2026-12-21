package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

func init() { AddRoutes(func(h *H, a *gin.RouterGroup) { h.t58IotRegister(a) }) }

func (h *H) t58IotRegister(a *gin.RouterGroup) {
	g := a.Group("/biz/iot", h.bizAudit(), h.bizLoad(), bizMenuGuard("iot"))
	g.GET("/dispatch-commands", h.t58IotCommands)
}

type t58IotCommandDTO struct {
	CommandID  string     `json:"commandId"`
	OrderID    string     `json:"orderId"`
	Source     string     `json:"source"`
	PlantID    uint       `json:"plantId"`
	TargetType string     `json:"targetType"`
	TargetName string     `json:"targetName"`
	DeviceCode string     `json:"deviceCode"`
	DeviceName string     `json:"deviceName"`
	PointCode  string     `json:"pointCode"`
	Action     string     `json:"action"`
	Status     string     `json:"status"`
	AckSource  string     `json:"ackSource"`
	IssuedAt   *time.Time `json:"issuedAt"`
	AckAt      *time.Time `json:"ackAt"`
	AckMs      *int64     `json:"ackMs"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

func (h *H) t58IotCommands(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	q := h.DB.Model(&DispatchCommandRecord{})
	if ids := mw.Get(c).PlantIDs; len(ids) > 0 {
		q = q.Where("plant_id IN ?", ids)
	}
	if s := strings.TrimSpace(c.Query("status")); s != "" {
		q = q.Where("status = ?", s)
	}
	if ch := strings.TrimSpace(c.Query("channel")); ch != "" {
		q = q.Where("(source = ? OR ack_source = ?)", ch, ch)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "命令审计暂不可用")
		return
	}
	var records []DispatchCommandRecord
	if err := q.Order("created_at desc, id desc").Offset((page - 1) * size).Limit(size).Find(&records).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "命令审计暂不可用")
		return
	}
	var statuses, channels []struct {
		Key   string `json:"key"`
		Count int64  `json:"count"`
	}
	base := h.DB.Model(&DispatchCommandRecord{})
	if ids := mw.Get(c).PlantIDs; len(ids) > 0 {
		base = base.Where("plant_id IN ?", ids)
	}
	base.Session(&gorm.Session{}).Select("status as `key`, count(*) as count").Group("status").Scan(&statuses)
	base.Session(&gorm.Session{}).Select("source as `key`, count(*) as count").Group("source").Scan(&channels)
	var timed []DispatchCommandRecord
	_ = base.Session(&gorm.Session{}).Select("issued_at", "ack_at").Where("issued_at IS NOT NULL AND ack_at IS NOT NULL").Find(&timed).Error
	var avg *float64
	if len(timed) > 0 {
		var sum int64
		for _, r := range timed {
			sum += r.AckAt.Sub(*r.IssuedAt).Milliseconds()
		}
		v := float64(sum) / float64(len(timed))
		avg = &v
	}
	out := make([]t58IotCommandDTO, 0, len(records))
	for _, r := range records {
		var ack *int64
		if r.IssuedAt != nil && r.AckAt != nil {
			v := r.AckAt.Sub(*r.IssuedAt).Milliseconds()
			ack = &v
		}
		out = append(out, t58IotCommandDTO{r.CommandID, r.OrderID, r.Source, r.PlantID, r.TargetType, r.TargetName, r.DeviceCode, r.DeviceName, r.PointCode, r.Action, r.Status, r.AckSource, r.IssuedAt, r.AckAt, ack, r.UpdatedAt})
	}
	resp.OK(c, gin.H{"items": out, "total": total, "page": page, "pageSize": size, "statusCounts": statuses, "channelDistribution": channels, "avgAckMs": avg})
}

// PolishT58IotCmdDemoData writes a small idempotent, explicitly gated demo audit set.
func PolishT58IotCmdDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&DispatchCommandRecord{}) || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id").Limit(4).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	now := time.Now()
	states := []struct {
		status, source, action string
		age                    time.Duration
		ack                    time.Duration
	}{{"acked", "supply", "pump_start", time.Hour, 1200 * time.Millisecond}, {"acked", "wwtp", "blower_setpoint", 2 * time.Hour, 2300 * time.Millisecond}, {"sent", "drainage", "gate_open", 3 * time.Hour, 0}, {"timeout", "hydro", "sluice_close", 4 * time.Hour, 0}, {"acked", "supply", "valve_check", 5 * time.Hour, 800 * time.Millisecond}, {"sent", "drainage", "pump_stop", 6 * time.Hour, 0}}
	for i, x := range states {
		p := plants[i%len(plants)]
		id := fmt.Sprintf("T58-DEMO-CMD-%02d", i+1)
		var exists int64
		if err := db.Model(&DispatchCommandRecord{}).Where("command_id = ?", id).Count(&exists).Error; err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		issued := now.Add(-x.age)
		r := DispatchCommandRecord{CommandID: id, OrderID: fmt.Sprintf("T58-DEMO-ORDER-%02d", i+1), Source: x.source, PlantID: p.ID, TargetType: "device", TargetName: p.Name, DeviceCode: fmt.Sprintf("T58-DEV-%02d", i+1), DeviceName: x.source + "控制设备", PointCode: x.action, Action: x.action, IssuedBy: "demo", IssuedAt: &issued, Status: x.status, UpdatedAt: now.Add(-x.age)}
		if x.ack > 0 {
			a := issued.Add(x.ack)
			r.AckAt = &a
			r.AckSource = "mqtt"
		}
		if err := db.Create(&r).Error; err != nil {
			return err
		}
	}
	return nil
}
