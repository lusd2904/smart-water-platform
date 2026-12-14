package handler

import "gorm.io/gorm"

const p5cCaliber = "演示口径，非考核"
const p5cMigKey = "t25_p5_ai_data_iot_seed"

type P5CModel struct {
	ID       uint    `gorm:"primaryKey"`
	Code     string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name     string  `json:"name"`
	Level    string  `json:"level"`
	Version  string  `json:"version"`
	OnlineAt string  `json:"onlineAt"`
	Accuracy float64 `json:"accuracy"`
	Scene    string  `json:"scene"`
}

func (P5CModel) TableName() string { return "p5_ai_models" }

type P5CCase struct {
	ID        uint   `gorm:"primaryKey"`
	Code      string `gorm:"size:32;uniqueIndex" json:"code"`
	Title     string `json:"title"`
	CiteCount int    `json:"citeCount"`
	State     string `json:"state"`
}

func (P5CCase) TableName() string { return "p5_ai_cases" }

type P5CVision struct {
	ID         uint    `gorm:"primaryKey"`
	Code       string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name       string  `json:"name"`
	Category   string  `json:"category"`
	Status     string  `json:"status"`
	ReviewRate float64 `json:"reviewRate"`
	FalseRate  float64 `json:"falseRate"`
}

func (P5CVision) TableName() string { return "p5_ai_vision" }

type P5CReport struct {
	ID     uint   `gorm:"primaryKey" json:"id"`
	Center string `json:"center"`
	Name   string `json:"name"`
	Period string `json:"period"`
}

func (P5CReport) TableName() string { return "p5_dp_reports" }

func (h *H) p5cInstall() error {
	if err := h.DB.AutoMigrate(&P5CModel{}, &P5CCase{}, &P5CVision{}, &P5CReport{}, &SwMigration{}); err != nil {
		return err
	}
	_, err := h.migrateOnce(p5cMigKey, func(tx *gorm.DB) error {
		models := []P5CModel{{Code: "L0", Name: "基础模型", Level: "L0 基础", Version: "1.4.2", OnlineAt: "2026-08-12", Accuracy: .91, Scene: "通用语义与规则"}, {Code: "L1", Name: "行业模型", Level: "L1 行业", Version: "2.3.0", OnlineAt: "2026-09-20", Accuracy: .93, Scene: "污水工艺与水质"}, {Code: "L2", Name: "场景模型", Level: "L2 场景", Version: "1.8.1", OnlineAt: "2026-10-08", Accuracy: .89, Scene: "预测、视觉、设备健康"}, {Code: "L3", Name: "智能体", Level: "L3 智能体", Version: "1.2.0", OnlineAt: "2026-11-02", Accuracy: .90, Scene: "多工具协同与派单草稿"}}
		cases := []P5CCase{{Code: "case-tn-01", Title: "出水总氮异常：复核、调参建议与闭环", CiteCount: 18, State: "已签发"}, {Code: "case-energy-02", Title: "曝气能耗偏高：基线识别与人工复核", CiteCount: 12, State: "已签发"}, {Code: "case-video-03", Title: "格栅满溢识别：复核后转业务处置", CiteCount: 7, State: "已签发"}}
		visions := []P5CVision{{Code: "helmet", Name: "安全帽", Category: "安全", Status: "只读监测", ReviewRate: .96, FalseRate: .04}, {Code: "fall", Name: "人员跌落", Category: "安全", Status: "只读监测", ReviewRate: .94, FalseRate: .06}, {Code: "fire", Name: "烟火", Category: "安全", Status: "只读监测", ReviewRate: .95, FalseRate: .05}, {Code: "intrusion", Name: "区域闯入", Category: "安全", Status: "只读监测", ReviewRate: .93, FalseRate: .07}, {Code: "water", Name: "积水", Category: "防汛", Status: "只读监测", ReviewRate: .92, FalseRate: .08}, {Code: "screen", Name: "格栅满溢", Category: "工艺", Status: "只读监测", ReviewRate: .91, FalseRate: .09}, {Code: "ocr", Name: "表计 OCR", Category: "仪表", Status: "只读监测", ReviewRate: .97, FalseRate: .03}, {Code: "floc", Name: "矾花识别", Category: "工艺", Status: "只读监测", ReviewRate: .90, FalseRate: .10}, {Code: "float", Name: "河湖漂浮物", Category: "河湖", Status: "只读监测", ReviewRate: .89, FalseRate: .11}}
		reports := []P5CReport{{Center: "住建", Name: "排水设施月报", Period: "月"}, {Center: "环保", Name: "污染源日报", Period: "日"}, {Center: "水利", Name: "河湖水情小时报", Period: "小时"}}
		for _, pair := range []struct {
			model any
			rows  any
		}{{&P5CModel{}, &models}, {&P5CCase{}, &cases}, {&P5CVision{}, &visions}, {&P5CReport{}, &reports}} {
			var count int64
			if e := tx.Model(pair.model).Count(&count).Error; e != nil {
				return e
			}
			if count == 0 {
				if e := tx.Create(pair.rows).Error; e != nil {
					return e
				}
			}
		}
		return nil
	})
	return err
}
