package handler

// 导航补齐（T17-0）：seed 只在空库时写导航，已有库（含云上 MySQL）新增的一级/二级导航在这里按 code 幂等补齐。
//   - 供水、水利：reserved → enabled，并补二级页（T20/T21）
//   - 新增一级：数据中台 data（T18）、公众服务 public（T19）
// 规则：一级按 code 存在则更新名称/状态/说明/排序，不存在则新建；二级按 code 不存在才新建（不覆盖人工调整）。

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
	{"data", "数据中台", "DATA PLATFORM", "data", "集成·治理·指标·共享", 6, [][4]string{
		{"integration", "数据集成", "layout", "SCADA/IoT/视频/化验/外部数据接入与到报率"},
		{"asset", "数据资产", "report", "资产目录、主题模型、数据分层与血缘"},
		{"quality", "数据质量", "shield", "质量规则、质量得分、问题清单与整改"},
		{"metric", "指标语义", "trend", "指标库、维度、计算调度、语义模型发布"},
		{"share", "数据共享", "dispatch", "数据接口、共享申请审批、主管部门上报"},
		{"ops", "数据运维", "gear", "链路监控、设备在线率、任务日志、备份"}}},
	{"public", "公众服务", "PUBLIC SERVICE", "user", "诉求·公开·开放日", 7, [][4]string{
		{"appeal", "公众诉求", "chat", "12345 与投诉受理、转工单、处置反馈"},
		{"disclose", "信息公开", "report", "出水水质等运行信息公开与发布记录"},
		{"openday", "开放日", "house", "参观预约审核、科普内容管理"}}},
}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		if n, err := h.navSync(); err != nil {
			fmt.Println("nav sync:", err)
		} else if n > 0 {
			fmt.Printf("nav sync: %d items\n", n)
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
