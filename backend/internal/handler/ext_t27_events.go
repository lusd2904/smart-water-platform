package handler

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/t27/events/feed", h.t27EventsFeed)
	})
}

type t27Event struct {
	Domain       string    `json:"domain"`
	Severity     int       `json:"severity"`
	Title        string    `json:"title"`
	EntityType   string    `json:"entityType"`
	EntityID     uint      `json:"entityId"`
	CockpitRoute string    `json:"cockpitRoute"`
	AIAskRoute   string    `json:"aiAskRoute"`
	BizRoute     string    `json:"bizRoute"`
	Source       string    `json:"source"`
	CreatedAt    time.Time `json:"createdAt"`
}

func (h *H) t27EventsFeed(c *gin.Context) {
	domain := c.DefaultQuery("domain", "all")
	if domain != "all" && domain != "supply" && domain != "drainage" && domain != "wwtp" && domain != "hydro" {
		resp.Fail(c, http.StatusBadRequest, "无效的事件域")
		return
	}
	sc := mw.Get(c)
	events := make([]t27Event, 0)
	if domain == "all" || domain == "supply" {
		var rows []SupLeakOrder
		if h.DB.Migrator().HasTable(&SupLeakOrder{}) {
			h.DB.Where("plant_id IN ? AND org_path LIKE ? AND status IN ?", sc.PlantIDs, sc.RootPath+"%", []string{"pending", "confirmed", "repairing"}).Find(&rows)
		}
		for _, row := range rows {
			events = append(events, t27MakeEvent("supply", 2, row.Kind+"："+row.Location, "leak_order", row.ID, "/supply/leak", "/biz/order/workorders", "sup_leak_orders", row.CreatedAt))
		}
	}
	if domain == "all" || domain == "drainage" {
		var pumps []model.PumpStation
		if h.DB.Migrator().HasTable(&model.PumpStation{}) {
			h.DB.Where("plant_id IN ? AND status IN ?", sc.PlantIDs, []string{"fault", "offline", "abnormal"}).Find(&pumps)
		}
		for _, row := range pumps {
			events = append(events, t27MakeEvent("drainage", 1, "泵站故障："+row.Name, "pump_station", row.ID, "/drainage/pumps", "/biz/work/alarms", "pump_stations", row.CreatedAt))
		}
		var outfalls []model.Outfall
		if h.DB.Migrator().HasTable(&model.Outfall{}) {
			h.DB.Where("plant_id IN ? AND dry_flow = ?", sc.PlantIDs, true).Find(&outfalls)
		}
		for _, row := range outfalls {
			events = append(events, t27MakeEvent("drainage", 2, "晴天排口："+row.Code, "outfall", row.ID, "/drainage/outfall", "/biz/work/alarms", "outfalls_dry_flow", row.CreatedAt))
		}
	}
	if domain == "all" || domain == "wwtp" {
		var alarms []model.Alarm
		if h.DB.Migrator().HasTable(&model.Alarm{}) {
			h.DB.Where("plant_id IN ? AND org_path LIKE ? AND status IN ?", sc.PlantIDs, sc.RootPath+"%", []string{"open", "ack"}).Find(&alarms)
		}
		for _, row := range alarms {
			events = append(events, t27MakeEvent("wwtp", row.Level, row.Title, "alarm", row.ID, "/wwtp/alarms", "/biz/work/alarms", "alarms", row.CreatedAt))
		}
		var devices []model.Device
		if h.DB.Migrator().HasTable(&model.Device{}) {
			h.DB.Where("plant_id IN ? AND station_type = ? AND status IN ?", sc.PlantIDs, "plant", []string{"fault", "offline"}).Find(&devices)
		}
		for _, row := range devices {
			events = append(events, t27MakeEvent("wwtp", 2, "设备异常："+row.Name, "device", row.ID, "/wwtp/equipment", "/biz/order/workorders", "devices", row.CreatedAt))
		}
	}
	if domain == "all" || domain == "hydro" {
		var rows []HydHazard
		if h.DB.Migrator().HasTable(&HydHazard{}) {
			h.DB.Where("plant_id IN ? AND org_path LIKE ? AND status IN ?", sc.PlantIDs, sc.RootPath+"%", []string{"reported", "handling"}).Find(&rows)
		}
		for _, row := range rows {
			sev := 3
			if row.Grade == "重大" {
				sev = 1
			} else if row.Grade == "较大" {
				sev = 2
			}
			events = append(events, t27MakeEvent("hydro", sev, "堤防险情："+row.Kind+" "+row.Location, "levee_hazard", row.ID, "/hydro/levee", "/biz/work/alarms", "hyd_hazards", row.CreatedAt))
		}
	}
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].Severity != events[j].Severity {
			return events[i].Severity < events[j].Severity
		}
		if !events[i].CreatedAt.Equal(events[j].CreatedAt) {
			return events[i].CreatedAt.After(events[j].CreatedAt)
		}
		if events[i].Domain != events[j].Domain {
			return events[i].Domain < events[j].Domain
		}
		return events[i].EntityID < events[j].EntityID
	})
	resp.OK(c, gin.H{"list": events, "total": len(events)})
}

func t27MakeEvent(domain string, severity int, title, entityType string, id uint, cockpitRoute, bizRoute, source string, at time.Time) t27Event {
	if severity < 1 || severity > 3 {
		severity = 3
	}
	return t27Event{Domain: domain, Severity: severity, Title: strings.TrimSpace(title), EntityType: entityType, EntityID: id,
		CockpitRoute: cockpitRoute, AIAskRoute: "/ai/ask?entityType=" + entityType + "&entityId=" + strconvUint(id), BizRoute: bizRoute, Source: source, CreatedAt: at}
}

func strconvUint(v uint) string { return strconv.FormatUint(uint64(v), 10) }
