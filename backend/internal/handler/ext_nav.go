package handler

// 导航补齐（T17-0）：seed 只在空库时写导航，已有库（含云上 MySQL）新增的一级/二级导航在这里按 code 幂等补齐。
//   - 供水、水利：reserved → enabled，并补二级页（T20/T21）
//   - T18/T19 曾在这里新增一级 数据中台 data、公众服务 public；T22 起二者迁到业务系统（/biz/data、/biz/public），已从 navExts 去掉，
//     否则下面的一级同步会把 navMove 设的 moved 改回 enabled
// 规则：一级按 code 存在则更新名称/状态/说明/排序，不存在则新建；二级按 code 不存在才新建（不覆盖人工调整）。
// navMove（T22-0）：驾驶舱里的录入/台账/配置类页面迁到业务系统，导航项 status 设为 moved（不删数据，改回 enabled 即恢复），
//   前端 ctx.jsx 过滤 moved；只执行一次（sw_migrations 标记 t22_nav_move），之后人工调整不会被覆盖。

import (
	"fmt"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type navExt struct {
	code, name, en, icon, desc string
	sort                       int
	children                   [][4]string // code, name, icon, desc
}

var navExts = []navExt{
	{"supply", "供水", "WATER SUPPLY", "water", "水源·水厂·管网·二供一体化", 1, [][4]string{
		{"overview", "供水总览", "chart", "供水规模、水量水压、漏损与水质总览"},
		{"source", "水源水厂", "plant", "水源地监测、水厂工艺与出厂水质"},
		{"leak", "管网漏损", "pipe", "DMA 分区计量、产销差、夜间最小流量"},
		{"secondary", "二次供水", "pump", "二供泵房运行、水箱水质、安防"},
		{"quality", "水质保障", "flask", "管网水质监测、末梢水质、预警处置"},
		{"dispatch", "供水调度", "dispatch", "水量预测、压力调度、应急供水"}}},
	{"hydro", "水利", "HYDRAULICS", "hydro", "水雨情·工程·防汛调度", 4, [][4]string{
		{"rain", "水雨情", "rain", "雨量站、水位站、河湖水情实时监测"},
		{"reservoir", "水库闸泵", "pump", "水库库容、闸站泵站运行与调度"},
		{"levee", "堤防河湖", "river", "堤防巡查、河湖长制、岸线管理"},
		{"flood", "防汛调度", "shield", "汛情研判、调度方案、应急响应"},
		{"project", "工程运行", "tool", "水利工程运行管理、安全鉴定、维养"}}},
}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		if n, err := h.navSync(); err != nil {
			fmt.Println("nav sync:", err)
		} else if n > 0 {
			fmt.Printf("nav sync: %d items\n", n)
		}
		if ok, err := h.navMove(); err != nil {
			fmt.Println("nav move:", err)
		} else if ok {
			fmt.Println("nav move: t22 applied")
		}
	})
}

// navSync 返回新建或更新的导航条数
func (h *H) navSync() (int, error) {
	var total int64
	if err := h.DB.Model(&model.NavItem{}).Count(&total).Error; err != nil || total == 0 {
		return 0, err // 空库由 seed 负责
	}
	n := 0
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		for _, x := range navExts {
			var p model.NavItem
			err := tx.Where("code = ? AND level = 1", x.code).Limit(1).Find(&p).Error // Find 不存在时不打 record not found 日志
			if err == nil && p.ID == 0 {
				p = model.NavItem{Code: x.code, Name: x.name, NameEn: x.en, Icon: x.icon, Desc: x.desc, Status: "enabled", Level: 1, Sort: x.sort, Path: "/nav/" + x.code}
				if err := tx.Create(&p).Error; err != nil {
					return err
				}
				n++
			} else if err != nil {
				return err
			} else if p.Status != "enabled" || p.Desc != x.desc || p.Name != x.name || p.Sort != x.sort {
				if err := tx.Model(&p).Updates(map[string]any{"status": "enabled", "desc": x.desc, "name": x.name, "name_en": x.en, "sort": x.sort}).Error; err != nil {
					return err
				}
				n++
			}
			for j, c := range x.children {
				code := x.code + "." + c[0]
				var cnt int64
				tx.Model(&model.NavItem{}).Where("code = ?", code).Count(&cnt)
				if cnt > 0 {
					continue
				}
				if err := tx.Create(&model.NavItem{ParentID: p.ID, Code: code, Name: c[1], Icon: c[2], Desc: c[3], Level: 2, Sort: j,
					Status: "enabled", Path: "/" + x.code + "/" + c[0]}).Error; err != nil {
					return err
				}
				n++
			}
		}
		return nil
	})
	return n, err
}

// T22：迁到业务系统的导航项（一级 data/public 整组，二级按 code）
var navMoved = []string{"data", "public", "drainage.household", "wwtp.staff", "ai.models", "ai.report", "ai.page"}

// T22：瘦身后改名的驾驶舱二级页：code → {原名, 新名, 新说明}；只在名称仍为原名时改（不覆盖人工改名）
var navRenamed = map[string][3]string{
	"wwtp.equipment": {"设备运维", "设备态势", "设备状态与健康度、类别 Top、PHM 预测性维护预警"},
	"wwtp.safety":    {"安全应急", "安全监测", "有毒有害气体实时监测与报警"},
}

func (h *H) navMove() (bool, error) {
	return h.migrateOnce("t22_nav_move", func(tx *gorm.DB) error {
		if err := tx.Model(&model.NavItem{}).Where("code IN ?", navMoved).Update("status", "moved").Error; err != nil {
			return err
		}
		for code, r := range navRenamed {
			if err := tx.Model(&model.NavItem{}).Where("code = ? AND name = ?", code, r[0]).
				Updates(map[string]any{"name": r[1], "desc": r[2]}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
