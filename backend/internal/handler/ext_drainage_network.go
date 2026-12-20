package handler

// ext_drainage_network.go 排水管网深度分析与诊断扩展接口（T25 第 2b 批）：
// 覆盖 N01(充满度与结构诊断)、N02(晴雨比与入流入渗)、N03(混错接)、N04(淤积风险)、
// N05(CCTV 缺陷与 RI/MI，CJJ 181-2012)、N06(井盖与气体)、N07(管网水质节点)、
// N08(上下游追溯到户和排口)、X35(环状管段与流向异常)、X38(管网压力/倒虹管)、X39(水质指纹库)。

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		drNetExtMigrate(h)
		g := a.Group("/drainage/network")
		g.GET("/analysis", h.drNetAnalysis)
		g.GET("/diagnose", h.drNetDiagnose)
		g.GET("/sensors", h.drNetSensors)
		g.GET("/trace-ext/:id", h.drNetTraceExt)
		g.GET("/fingerprints", h.drNetFingerprints)
	})
}

// ---------- 新表定义（N03 混错接、N06/N07/X38 管网传感、X39 水质指纹）----------

// DrCrossConnect 雨污混错接台账（N03）
type DrCrossConnect struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	PlantID   uint       `gorm:"index" json:"plantId"`
	ZoneID    uint       `gorm:"index" json:"zoneId"`
	SegmentID uint       `gorm:"index" json:"segmentId"`
	ManholeID uint       `json:"manholeId"`
	Code      string     `gorm:"size:32;uniqueIndex" json:"code"`
	Kind      string     `gorm:"size:24" json:"kind"`    // 雨接污|污接雨|阳台立管混接|企事业私接
	Trigger   string     `gorm:"size:32" json:"trigger"` // 旱天雨水井有流|雨天污水稀释|人工普查
	Road      string     `gorm:"size:32" json:"road"`
	Lng       float64    `json:"lng"`
	Lat       float64    `json:"lat"`
	Status    string     `gorm:"size:16" json:"status"` // 待整改|整改中|已销号
	FoundAt   time.Time  `json:"foundAt"`
	ClosedAt  *time.Time `json:"closedAt"`
}

func (DrCrossConnect) TableName() string { return "dr_cross_connects" }

// DrPipeSensor 管网专项感知节点（N06 井盖/气体、N07 节点水质、X38 压力管/倒虹管）
type DrPipeSensor struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	PlantID     uint      `gorm:"index" json:"plantId"`
	ZoneID      uint      `gorm:"index" json:"zoneId"`
	ManholeID   uint      `gorm:"index" json:"manholeId"`
	SegmentID   uint      `gorm:"index" json:"segmentId"`
	Code        string    `gorm:"size:32;uniqueIndex" json:"code"`
	Name        string    `gorm:"size:64" json:"name"`
	Kind        string    `gorm:"size:16;index" json:"kind"` // cover|gas|quality|pressure
	SubKind     string    `gorm:"size:32" json:"subKind"`    // 位移/满溢 | 管网气体 | 节点水质 | 压力管/倒虹管
	Road        string    `gorm:"size:32" json:"road"`
	Lng         float64   `json:"lng"`
	Lat         float64   `json:"lat"`
	Online      bool      `json:"online"`
	Alarm       bool      `json:"alarm"`
	AlarmReason string    `gorm:"size:128" json:"alarmReason"`
	MetricsJSON string    `gorm:"type:text" json:"-"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (DrPipeSensor) TableName() string { return "dr_pipe_sensors" }

// DrWaterFingerprint 排水水质指纹库（X39，用于溯源到行业与排水户）
type DrWaterFingerprint struct {
	ID           uint    `gorm:"primaryKey" json:"id"`
	Code         string  `gorm:"size:32;uniqueIndex" json:"code"`
	Industry     string  `gorm:"size:32" json:"industry"`
	Name         string  `gorm:"size:64" json:"name"`
	FeatureDesc  string  `gorm:"size:255" json:"featureDesc"`
	COD          float64 `json:"cod"`
	NH3          float64 `json:"nh3"`
	Conductivity float64 `json:"conductivity"` // uS/cm
	PH           float64 `json:"ph"`
	Turbidity    float64 `json:"turbidity"` // NTU
	ORP          float64 `json:"orp"`       // mV
	TP           float64 `json:"tp"`
	TN           float64 `json:"tn"`
}

func (DrWaterFingerprint) TableName() string { return "dr_water_fingerprints" }

// ---------- 迁移与幂等种子 ----------

func drNetExtMigrate(h *H) {
	if err := h.DB.AutoMigrate(&DrCrossConnect{}, &DrPipeSensor{}, &DrWaterFingerprint{}); err != nil {
		log.Printf("[drainage-net] automigrate: %v", err)
		return
	}
	if !h.DemoSeedEnabled() {
		return
	}
	drSeedFingerprintsIfEmpty(h)
	drSeedCrossConnectIfEmpty(h)
	drSeedPipeSensorsIfEmpty(h)
}

func drSeedFingerprintsIfEmpty(h *H) {
	var cnt int64
	h.DB.Model(&DrWaterFingerprint{}).Count(&cnt)
	if cnt > 0 {
		return
	}
	rows := []DrWaterFingerprint{
		{Code: "FP-IND-EP", Industry: "工业", Name: "电镀/机加工废水指纹", FeatureDesc: "高电导率(>2400 μS/cm)、偏酸性或强碱性 pH、低 BOD/COD、ORP 波动剧烈", COD: 380, NH3: 24, Conductivity: 2850, PH: 5.2, Turbidity: 45, ORP: 190, TP: 2.8, TN: 42},
		{Code: "FP-IND-CHEM", Industry: "工业", Name: "印染/化工高浓有机废水", FeatureDesc: "高 COD(>650 mg/L)、高电导、高色度浊度、强还原性 ORP<-120 mV", COD: 720, NH3: 38, Conductivity: 2200, PH: 8.9, Turbidity: 145, ORP: -135, TP: 3.4, TN: 58},
		{Code: "FP-FOOD", Industry: "餐饮", Name: "餐饮含油高悬浮物废水", FeatureDesc: "高浊度(>160 NTU)、高 COD、氨氮中等、pH 略偏酸、电导中等", COD: 540, NH3: 28, Conductivity: 980, PH: 6.1, Turbidity: 185, ORP: -65, TP: 5.6, TN: 48},
		{Code: "FP-MED", Industry: "医疗", Name: "医疗机构含消毒剂废水", FeatureDesc: "高 ORP(>260 mV，余氯氧化态)、中低 COD、中等电导与氨氮", COD: 220, NH3: 26, Conductivity: 1180, PH: 7.4, Turbidity: 32, ORP: 285, TP: 4.1, TN: 36},
		{Code: "FP-CAR", Industry: "洗车", Name: "洗车/汽修含泥沙表面活性剂废水", FeatureDesc: "极高浊度(>220 NTU)、较高 TP(洗涤剂)、电导偏高", COD: 290, NH3: 11, Conductivity: 1420, PH: 7.9, Turbidity: 240, ORP: 40, TP: 7.5, TN: 22},
		{Code: "FP-DOM", Industry: "小区", Name: "典型城镇生活污水", FeatureDesc: "COD 240–360、氨氮 25–38、电导 680–850、pH 7.0–7.5，碳氮比均衡", COD: 310, NH3: 32, Conductivity: 780, PH: 7.2, Turbidity: 78, ORP: -40, TP: 4.2, TN: 44},
		{Code: "FP-RAIN", Industry: "雨水径流", Name: "初期雨水地表径流", FeatureDesc: "低电导(<320 μS/cm)、高浊度冲刷、低氨氮、高 DO(>4 mg/L)", COD: 145, NH3: 4.5, Conductivity: 260, PH: 7.1, Turbidity: 195, ORP: 140, TP: 1.2, TN: 9},
		{Code: "FP-INFIL", Industry: "外水入渗", Name: "地下水/河水入渗稀释水体", FeatureDesc: "低 COD(<110 mg/L)、低氨氮(<9 mg/L)、电导 380–520、高 DO", COD: 92, NH3: 7.2, Conductivity: 440, PH: 7.3, Turbidity: 18, ORP: 115, TP: 0.7, TN: 12},
	}
	h.DB.CreateInBatches(&rows, 20)
}

func drSeedCrossConnectIfEmpty(h *H) {
	var cnt int64
	h.DB.Model(&DrCrossConnect{}).Count(&cnt)
	if cnt > 0 {
		return
	}
	var plants []model.Plant
	h.DB.Order("id").Find(&plants)
	if len(plants) == 0 {
		return
	}
	now := time.Now()
	kinds := []string{"雨接污", "污接雨", "阳台立管混接", "企事业私接"}
	triggers := []string{"旱天雨水井有流", "雨天污水稀释", "人工普查"}
	var rows []DrCrossConnect
	seq := 0
	for _, p := range plants {
		var segs []model.PipeSegment
		h.DB.Where("plant_id = ? AND kind IN ?", p.ID, []string{"YS", "HL"}).Order("risk desc").Limit(24).Find(&segs)
		if len(segs) == 0 {
			h.DB.Where("plant_id = ?", p.ID).Order("id").Limit(12).Find(&segs)
		}
		for i, s := range segs {
			seq++
			roll := drHash01(uint64(s.ID)*17 + uint64(p.ID))
			st := "已销号"
			var closedAt *time.Time
			foundAt := now.AddDate(0, 0, -10-int(roll*80))
			switch {
			case roll < 0.18:
				st = "待整改"
			case roll < 0.36:
				st = "整改中"
			default:
				ca := foundAt.AddDate(0, 0, 7+i%12)
				closedAt = &ca
			}
			rows = append(rows, DrCrossConnect{
				PlantID:   p.ID,
				ZoneID:    s.ZoneID,
				SegmentID: s.ID,
				ManholeID: s.UpID,
				Code:      fmt.Sprintf("HX-P%02d-%03d", p.ID, i+1),
				Kind:      kinds[(seq+i)%len(kinds)],
				Trigger:   triggers[(seq+i*2)%len(triggers)],
				Road:      s.Road,
				Lng:       (s.Lng1 + s.Lng2) / 2,
				Lat:       (s.Lat1 + s.Lat2) / 2,
				Status:    st,
				FoundAt:   foundAt,
				ClosedAt:  closedAt,
			})
		}
	}
	if len(rows) > 0 {
		h.DB.CreateInBatches(&rows, 200)
	}
}

func drSeedPipeSensorsIfEmpty(h *H) {
	var cnt int64
	h.DB.Model(&DrPipeSensor{}).Count(&cnt)
	if cnt > 0 {
		return
	}
	var plants []model.Plant
	h.DB.Order("id").Find(&plants)
	if len(plants) == 0 {
		return
	}
	now := time.Now().Truncate(time.Minute)
	var rows []DrPipeSensor
	for _, p := range plants {
		var mhs []model.Manhole
		h.DB.Where("plant_id = ?", p.ID).Order("id").Limit(60).Find(&mhs)
		var segs []model.PipeSegment
		h.DB.Where("plant_id = ?", p.ID).Order("pressure_main desc, diameter desc, id").Limit(40).Find(&segs)

		// 1) N06 井盖终端（位移/满溢）
		coverN := 24
		if len(mhs) < coverN {
			coverN = len(mhs)
		}
		for i := 0; i < coverN; i++ {
			m := mhs[i]
			tilt := drRound2(drHash01(uint64(m.ID)*3) * 4.5)
			overflow := false
			alarm := m.Status == "missing_cover" || i == 2 || i == 11
			reason := ""
			if alarm {
				if i%2 == 0 {
					tilt = drRound2(18 + drHash01(uint64(m.ID)*5)*22)
					reason = fmt.Sprintf("井盖开启位移 %.1f°", tilt)
				} else {
					overflow = true
					reason = "井口满溢告警"
				}
			}
			b, _ := json.Marshal(gin.H{"tiltDeg": tilt, "overflow": overflow, "batteryV": drRound2(3.45 + drHash01(uint64(m.ID)*7)*0.45)})
			rows = append(rows, DrPipeSensor{
				PlantID: p.ID, ZoneID: m.ZoneID, ManholeID: m.ID,
				Code: fmt.Sprintf("JG-P%02d-%03d", p.ID, i+1), Name: m.Road + "智能井盖",
				Kind: "cover", SubKind: "位移/满溢", Road: m.Road, Lng: m.Lng, Lat: m.Lat,
				Online: drHash01(uint64(m.ID)*11) > 0.05, Alarm: alarm, AlarmReason: reason,
				MetricsJSON: string(b), UpdatedAt: now,
			})
		}

		// 2) N06 管网气体（X13：H2S、CH4、CO、O2、TVOC）
		gasN := 12
		if len(mhs) < gasN {
			gasN = len(mhs)
		}
		for i := 0; i < gasN; i++ {
			m := mhs[(i*3)%len(mhs)]
			h2s := drRound2(1.2 + drHash01(uint64(m.ID)*13)*5.5)
			ch4 := drRound2(1.5 + drHash01(uint64(m.ID)*17)*6.0)
			co := drRound2(4.0 + drHash01(uint64(m.ID)*19)*12.0)
			o2 := drRound2(20.4 - drHash01(uint64(m.ID)*23)*1.1)
			tvoc := drRound2(0.8 + drHash01(uint64(m.ID)*29)*3.0)
			alarm, reason := false, ""
			if i == 1 || i == 7 {
				h2s = drRound2(11.5 + drHash01(uint64(m.ID)*31)*8.0)
				ch4 = drRound2(12.2 + drHash01(uint64(m.ID)*37)*6.0)
				alarm = true
				reason = fmt.Sprintf("H2S %.1f ppm / CH4 %.1f%%LEL 超阈", h2s, ch4)
			}
			b, _ := json.Marshal(gin.H{"h2s": h2s, "ch4": ch4, "co": co, "o2": o2, "tvoc": tvoc})
			rows = append(rows, DrPipeSensor{
				PlantID: p.ID, ZoneID: m.ZoneID, ManholeID: m.ID,
				Code: fmt.Sprintf("QT-P%02d-%03d", p.ID, i+1), Name: m.Road + "井下气体",
				Kind: "gas", SubKind: "五合一气体", Road: m.Road, Lng: m.Lng, Lat: m.Lat,
				Online: drHash01(uint64(m.ID)*41) > 0.04, Alarm: alarm, AlarmReason: reason,
				MetricsJSON: string(b), UpdatedAt: now,
			})
		}

		// 3) N07 管网水质节点（X14：10 项全指标 + 24h 趋势，对应指纹库特征）
		qN := 14
		if len(mhs) < qN {
			qN = len(mhs)
		}
		for i := 0; i < qN; i++ {
			m := mhs[(i*4)%len(mhs)]
			// 默认接近生活污水；前 3 个节点分别模拟工业高电导、餐饮高浊高COD、外水稀释特征，便于 X39 指纹命中
			cod := drRound2(265 + drHash01(uint64(m.ID)*43)*95)
			nh3 := drRound2(26 + drHash01(uint64(m.ID)*47)*12)
			cond := drRound2(710 + drHash01(uint64(m.ID)*53)*220)
			ph := drRound2(7.0 + drHash01(uint64(m.ID)*59)*0.6)
			doVal := drRound2(0.8 + drHash01(uint64(m.ID)*61)*1.4)
			turb := drRound2(58 + drHash01(uint64(m.ID)*67)*45)
			orp := drRound2(-65 + drHash01(uint64(m.ID)*71)*55)
			tss := drRound2(130 + drHash01(uint64(m.ID)*73)*70)
			tn := drRound2(38 + drHash01(uint64(m.ID)*79)*12)
			tp := drRound2(3.6 + drHash01(uint64(m.ID)*83)*1.5)
			alarm, reason := false, ""
			switch i % 6 {
			case 0: // 高电导强酸工业偷排嫌疑
				cod, cond, ph, orp = 425, 2780, 5.4, 175
				alarm, reason = true, "电导率突增至 2780 μS/cm · 疑似工业偷排"
			case 1: // 餐饮高 COD 高浊度
				cod, turb, tp, cond = 560, 188, 5.8, 1020
				alarm, reason = true, "COD 560 mg/L · 浊度突升"
			case 2: // 外水入渗稀释
				cod, nh3, cond, doVal = 96, 7.5, 430, 3.8
			}
			// 24h 曲线点
			pts := make([]gin.H, 0, 24)
			for hIdx := 23; hIdx >= 0; hIdx-- {
				t := now.Add(-time.Duration(hIdx) * time.Hour)
				mul := 0.86 + 0.25*drHash01(uint64(m.ID)*97+uint64(hIdx))
				if alarm && hIdx <= 3 {
					mul = 1.15
				}
				pts = append(pts, gin.H{"ts": t.Format("15:04"), "cod": drRound2(cod * mul), "nh3": drRound2(nh3 * mul), "cond": drRound2(cond * (0.9 + 0.2*drHash01(uint64(hIdx)+5)))})
			}
			b, _ := json.Marshal(gin.H{
				"cod": cod, "nh3": nh3, "conductivity": cond, "ph": ph, "do": doVal,
				"turbidity": turb, "orp": orp, "tss": tss, "tn": tn, "tp": tp, "series": pts,
			})
			rows = append(rows, DrPipeSensor{
				PlantID: p.ID, ZoneID: m.ZoneID, ManholeID: m.ID,
				Code: fmt.Sprintf("SZ-P%02d-%03d", p.ID, i+1), Name: m.Road + "节点水质",
				Kind: "quality", SubKind: "多参数水质", Road: m.Road, Lng: m.Lng, Lat: m.Lat,
				Online: drHash01(uint64(m.ID)*89) > 0.04, Alarm: alarm, AlarmReason: reason,
				MetricsJSON: string(b), UpdatedAt: now,
			})
		}

		// 4) X38 管网压力节点（压力管段 + 倒虹管）
		prN := 10
		if len(segs) < prN {
			prN = len(segs)
		}
		for i := 0; i < prN; i++ {
			s := segs[i]
			sub := "压力管"
			limitMpa := 0.45
			if !s.PressureMain && i%2 == 1 {
				sub = "倒虹管"
				limitMpa = 0.25
			}
			press := drRound2(0.12 + drHash01(uint64(s.ID)*101)*0.24)
			alarm, reason := false, ""
			if i == 0 || (s.PressureMain && i == 3) {
				press = drRound2(limitMpa + 0.06 + drHash01(uint64(s.ID)*103)*0.08)
				alarm, reason = true, fmt.Sprintf("%s运行压力 %.2f MPa 超限(%.2f)", sub, press, limitMpa)
			}
			b, _ := json.Marshal(gin.H{
				"pressureMpa": press, "limitMpa": limitMpa, "diameter": s.Diameter,
				"flowVelMs": drRound2(0.85 + drHash01(uint64(s.ID)*107)*1.1),
			})
			rows = append(rows, DrPipeSensor{
				PlantID: p.ID, ZoneID: s.ZoneID, ManholeID: s.UpID, SegmentID: s.ID,
				Code: fmt.Sprintf("YLG-P%02d-%03d", p.ID, i+1), Name: fmt.Sprintf("%s%s DN%d", s.Road, sub, s.Diameter),
				Kind: "pressure", SubKind: sub, Road: s.Road,
				Lng: (s.Lng1 + s.Lng2) / 2, Lat: (s.Lat1 + s.Lat2) / 2,
				Online: drHash01(uint64(s.ID)*109) > 0.03, Alarm: alarm, AlarmReason: reason,
				MetricsJSON: string(b), UpdatedAt: now,
			})
		}
	}
	if len(rows) > 0 {
		h.DB.CreateInBatches(&rows, 200)
	}
}

// ---------- 纯函数 1：CJJ 181-2012 修复指数 RI 与养护指数 MI（N05）----------

type drRIMI struct {
	Category   string  `json:"category"`   // 结构性|功能性
	DefectCode string  `json:"defectCode"` // PL/BX/FS/CK/TJ/CJ/JG...
	RI         float64 `json:"ri"`
	RIGrade    string  `json:"riGrade"` // I|II|III|IV
	MI         float64 `json:"mi"`
	MIGrade    string  `json:"miGrade"`
}

func drRIGradeOf(v float64) string {
	switch {
	case v > 7:
		return "IV"
	case v > 4:
		return "III"
	case v > 1:
		return "II"
	}
	return "I"
}

func drCalcRIMI(cctvGrade int, defect string, diam int, siltRatio float64) drRIMI {
	structCode := map[string]string{
		"破裂": "PL", "变形": "BX", "腐蚀": "FS", "错口": "CK", "脱节": "TJ", "渗漏": "SL", "支管暗接": "AJ",
	}
	funcCode := map[string]string{
		"沉积": "CJ", "结垢": "JG", "障碍物": "ZW", "树根": "SG",
	}
	cat, code := "结构性", "PL"
	if c, ok := funcCode[defect]; ok {
		cat, code = "功能性", c
	} else if c, ok := structCode[defect]; ok {
		code = c
	} else if defect == "" && siltRatio >= 20 {
		cat, code = "功能性", "CJ"
	} else if defect == "" {
		code = "OK"
	}
	// CJJ 181 简化计算：地区重要性 K=1.0, 管径系数 E=1.0(>800mm取1.15), 结构分值 S 按等级 0/1/3/6/10
	sMap := []float64{0, 1.0, 3.0, 6.2, 9.5}
	g := cctvGrade
	if g < 0 {
		g = 0
	}
	if g > 4 {
		g = 4
	}
	e := 1.0
	if diam >= 800 {
		e = 1.15
	}
	ri := sMap[g] * e
	if cat == "功能性" && cctvGrade <= 1 {
		ri = math.Min(2.0, ri)
	}
	mi := math.Min(10.0, (siltRatio/8.0)*e+float64(g)*0.45)
	return drRIMI{
		Category:   cat,
		DefectCode: code,
		RI:         drRound2(ri),
		RIGrade:    drRIGradeOf(ri),
		MI:         drRound2(mi),
		MIGrade:    drRIGradeOf(mi),
	}
}

// ---------- 纯函数 2：结构诊断引擎（N01 + X35，含并查集环检测与流向异常）----------

type netDiagSeg struct {
	ID                     uint
	PlantID                uint
	ZoneID                 uint
	Code                   string
	Kind                   string
	UpID, DownID           uint
	Diameter               int
	Length                 float64
	Slope                  float64
	PressureMain           bool
	Road                   string
	Lng1, Lat1, Lng2, Lat2 float64
}

type netDiagMH struct {
	ID       uint
	GroundEl float64
	Depth    float64
	Road     string
}

type netDiagIssue struct {
	SegmentID uint    `json:"segmentId"`
	Code      string  `json:"code"`
	Kind      string  `json:"kind"`
	ZoneID    uint    `json:"zoneId"`
	Road      string  `json:"road"`
	Diameter  int     `json:"diameter"`
	Type      string  `json:"type"`      // reverse_slope|big_to_small|depth_abnormal|isolated|loop_ring|flow_anomaly
	TypeLabel string  `json:"typeLabel"` // 中文名
	Detail    string  `json:"detail"`
	Lng1      float64 `json:"lng1"`
	Lat1      float64 `json:"lat1"`
	Lng2      float64 `json:"lng2"`
	Lat2      float64 `json:"lat2"`
}

var diagTypeLabels = map[string]string{
	"reverse_slope":  "逆坡管段",
	"big_to_small":   "大管接小管",
	"depth_abnormal": "埋深异常",
	"isolated":       "孤立管段",
	"loop_ring":      "环状管段",
	"flow_anomaly":   "流向异常",
}

func drDiagnoseTopology(segs []netDiagSeg, mhs map[uint]netDiagMH, specialNodes map[uint]bool) (map[string]int, []netDiagIssue) {
	counts := map[string]int{
		"reverse_slope":  0,
		"big_to_small":   0,
		"depth_abnormal": 0,
		"isolated":       0,
		"loop_ring":      0,
		"flow_anomaly":   0,
	}
	issues := []netDiagIssue{}
	addIssue := func(s netDiagSeg, typ, detail string) {
		counts[typ]++
		if len(issues) < 600 {
			issues = append(issues, netDiagIssue{
				SegmentID: s.ID, Code: s.Code, Kind: s.Kind, ZoneID: s.ZoneID, Road: s.Road, Diameter: s.Diameter,
				Type: typ, TypeLabel: diagTypeLabels[typ], Detail: detail,
				Lng1: s.Lng1, Lat1: s.Lat1, Lng2: s.Lng2, Lat2: s.Lat2,
			})
		}
	}

	// 按节点建入边/出边与无向邻接表（仅关联有效 UpID/DownID）
	type nodeKey struct {
		kind string
		id   uint
	}
	inMaxD := map[nodeKey]int{}
	outSegs := map[nodeKey][]netDiagSeg{}
	adj := map[uint][]int{} // 无向连通邻接：node -> seg indices

	for i, s := range segs {
		if s.UpID != 0 && s.DownID != 0 {
			kUp := nodeKey{s.Kind, s.UpID}
			kDn := nodeKey{s.Kind, s.DownID}
			if s.Diameter > inMaxD[kDn] {
				inMaxD[kDn] = s.Diameter
			}
			outSegs[kUp] = append(outSegs[kUp], s)
			adj[s.UpID] = append(adj[s.UpID], i)
			adj[s.DownID] = append(adj[s.DownID], i)
		}
		// 1) 逆坡与流向异常
		upM, okU := mhs[s.UpID]
		dnM, okD := mhs[s.DownID]
		if !s.PressureMain {
			if s.Slope < 0 {
				addIssue(s, "reverse_slope", fmt.Sprintf("设计坡度为负 (%.2f‰)", s.Slope))
			} else if okU && okD {
				upInvert := upM.GroundEl - upM.Depth
				dnInvert := dnM.GroundEl - dnM.Depth
				lift := dnInvert - upInvert
				if lift > 0.30 {
					addIssue(s, "flow_anomaly", fmt.Sprintf("沿流向井底高程倒抬升 %.2f m", lift))
				} else if lift > 0.05 {
					addIssue(s, "reverse_slope", fmt.Sprintf("上游管底低于下游 %.2f m", lift))
				}
			}
		}
		// 3) 埋深异常
		if okU && (upM.Depth < 0.7 || upM.Depth > 7.0) {
			addIssue(s, "depth_abnormal", fmt.Sprintf("上游井埋深 %.2f m 越界(<0.7m 或 >7.0m)", upM.Depth))
		} else if okD && (dnM.Depth < 0.7 || dnM.Depth > 7.0) {
			addIssue(s, "depth_abnormal", fmt.Sprintf("下游井埋深 %.2f m 越界(<0.7m 或 >7.0m)", dnM.Depth))
		}
	}

	// 2) 大管接小管（节点入边最大管径 > 出边管径）
	for k, outs := range outSegs {
		inD := inMaxD[k]
		if inD == 0 {
			continue
		}
		for _, s := range outs {
			if s.Diameter > 0 && inD > s.Diameter {
				addIssue(s, "big_to_small", fmt.Sprintf("上游 DN%d 接入下游 DN%d", inD, s.Diameter))
			}
		}
	}

	// 4) 连通分量分析：孤立段(无连接或组件<=2段且未连排口/泵站) + 5) 并查集环状管段检测(X35)
	parent := map[uint]uint{}
	var find func(uint) uint
	find = func(x uint) uint {
		p, ok := parent[x]
		if !ok || p == x {
			parent[x] = x
			return x
		}
		// 迭代路径压缩
		root := x
		for parent[root] != root {
			root = parent[root]
		}
		for x != root {
			nx := parent[x]
			parent[x] = root
			x = nx
		}
		return root
	}
	for i, s := range segs {
		if s.UpID == 0 || s.DownID == 0 {
			addIssue(s, "isolated", "缺少上下游井拓扑关联")
			continue
		}
		if s.UpID == s.DownID {
			addIssue(s, "loop_ring", "自环管段（起终点为同一检查井）")
			continue
		}
		ru, rd := find(s.UpID), find(s.DownID)
		if ru == rd {
			addIssue(s, "loop_ring", fmt.Sprintf("管段闭合形成环网（%s 节点成环，待核查流向）", s.Road))
		} else {
			parent[ru] = rd
		}
		_ = i
	}
	// 统计每个连通分量包含的管段索引
	compSegs := map[uint][]int{}
	compNodes := map[uint]bool{}
	for i, s := range segs {
		if s.UpID == 0 || s.DownID == 0 {
			continue
		}
		r := find(s.UpID)
		compSegs[r] = append(compSegs[r], i)
		if specialNodes[s.UpID] || specialNodes[s.DownID] {
			compNodes[r] = true
		}
	}
	for r, idxs := range compSegs {
		if len(idxs) <= 2 && !compNodes[r] {
			s := segs[idxs[0]]
			addIssue(s, "isolated", fmt.Sprintf("孤立微管段组（仅 %d 段且未连排口/泵站）", len(idxs)))
		}
	}
	return counts, issues
}

// ---------- 纯函数 3：水质指纹余弦相似度匹配（X39）----------

type drWaterVec struct {
	COD, NH3, Conductivity, PH, Turbidity, ORP, TP, TN float64
}

type drFingerprintMatch struct {
	Code        string  `json:"code"`
	Industry    string  `json:"industry"`
	Name        string  `json:"name"`
	FeatureDesc string  `json:"featureDesc"`
	Similarity  float64 `json:"similarity"` // 0–100%
}

func drMatchFingerprints(v drWaterVec, fps []DrWaterFingerprint) []drFingerprintMatch {
	// 按量纲标准尺度归一化，消除 COD/电导/ORP 量级差
	scale := [8]float64{400, 35, 1500, 3, 150, 200, 5, 45}
	vec := func(a [8]float64) [8]float64 {
		var out [8]float64
		for i := 0; i < 8; i++ {
			out[i] = a[i] / scale[i]
		}
		return out
	}
	sv := vec([8]float64{v.COD, v.NH3, v.Conductivity, v.PH - 7, v.Turbidity, v.ORP, v.TP, v.TN})
	out := make([]drFingerprintMatch, 0, len(fps))
	for _, fp := range fps {
		fv := vec([8]float64{fp.COD, fp.NH3, fp.Conductivity, fp.PH - 7, fp.Turbidity, fp.ORP, fp.TP, fp.TN})
		var dot, na, nb float64
		for i := 0; i < 8; i++ {
			dot += sv[i] * fv[i]
			na += sv[i] * sv[i]
			nb += fv[i] * fv[i]
		}
		sim := 0.0
		if na > 0 && nb > 0 {
			cos := dot / (math.Sqrt(na) * math.Sqrt(nb))
			// 将 [-1, 1] 映射并向真实水质差异拉伸为 [0, 99]
			sim = math.Max(0, math.Min(99.2, cos*100))
		}
		out = append(out, drFingerprintMatch{
			Code: fp.Code, Industry: fp.Industry, Name: fp.Name,
			FeatureDesc: fp.FeatureDesc, Similarity: drRound2(sim),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Similarity > out[j].Similarity })
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

// ---------- 诊断缓存（按 *gorm.DB + PlantID 隔离，避免多库单元测试互串）----------

type netDiagCacheKey struct {
	db      *gorm.DB
	plantID uint
}

type netDiagCacheVal struct {
	loadedAt time.Time
	counts   map[string]int
	issues   []netDiagIssue
}

var (
	netDiagMu    sync.RWMutex
	netDiagCache = map[netDiagCacheKey]netDiagCacheVal{}
)

func (h *H) drDiagnosePlant(pid uint) (map[string]int, []netDiagIssue) {
	key := netDiagCacheKey{db: h.DB, plantID: pid}
	netDiagMu.RLock()
	if c, ok := netDiagCache[key]; ok && time.Since(c.loadedAt) < 10*time.Minute {
		netDiagMu.RUnlock()
		return c.counts, c.issues
	}
	netDiagMu.RUnlock()

	var segs []netDiagSeg
	h.DB.Model(&model.PipeSegment{}).
		Select("id, plant_id, zone_id, code, kind, up_id, down_id, diameter, length, slope, pressure_main, road, lng1, lat1, lng2, lat2").
		Where("plant_id = ?", pid).Order("id").Scan(&segs)
	var mhsList []netDiagMH
	h.DB.Model(&model.Manhole{}).
		Select("id, ground_el, depth, road").
		Where("plant_id = ?", pid).Scan(&mhsList)
	mhs := make(map[uint]netDiagMH, len(mhsList))
	for _, m := range mhsList {
		mhs[m.ID] = m
	}
	special := map[uint]bool{}
	var outMhs, pumpMhs []uint
	h.DB.Model(&model.Outfall{}).Where("plant_id = ? AND manhole_id > 0", pid).Pluck("manhole_id", &outMhs)
	h.DB.Model(&model.PumpStation{}).Where("plant_id = ? AND manhole_id > 0", pid).Pluck("manhole_id", &pumpMhs)
	for _, x := range outMhs {
		special[x] = true
	}
	for _, x := range pumpMhs {
		special[x] = true
	}
	counts, issues := drDiagnoseTopology(segs, mhs, special)
	netDiagMu.Lock()
	netDiagCache[key] = netDiagCacheVal{loadedAt: time.Now(), counts: counts, issues: issues}
	netDiagMu.Unlock()
	return counts, issues
}

// ---------- 接口 1：GET /drainage/network/analysis（N01 充满度 / N02 晴雨比 / N03 混错接 / N04 淤积 / N05 CCTV RI/MI）----------

func (h *H) drNetAnalysis(c *gin.Context) {
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		empty := h.t29dr1Infiltration(nil, nil, nil, time.Now())
		resp.OK(c, gin.H{"fullness": h.t29dr1Fullness(nil, nil, time.Now()), "infiltration": empty, "crossConnect": gin.H{}, "siltation": gin.H{}, "cctv": gin.H{}, "rain_quality": empty["rainQuality"]})
		return
	}
	var zones []model.DrainZone
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&zones)
	names := h.plantNames(ids)

	now := time.Now()
	fullness := h.t29dr1Fullness(ids, zones, now)
	infiltration := h.t29dr1Infiltration(ids, zones, names, now)
	rainQuality := infiltration["rainQuality"]

	// 3) N03 混错接台账与销号率
	var ccs []DrCrossConnect
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&ccs)
	ccStat := map[string]int{"待整改": 0, "整改中": 0, "已销号": 0}
	for _, cc := range ccs {
		ccStat[cc.Status]++
	}
	ccCloseRate := 0.0
	if len(ccs) > 0 {
		ccCloseRate = drRound2(float64(ccStat["已销号"]) / float64(len(ccs)) * 100)
	}

	// 4) N04 淤积风险（低流速 + 高淤积占比管段）
	var siltSegs []model.PipeSegment
	h.DB.Where("plant_id IN ? AND silt_ratio >= 20", ids).Order("silt_ratio desc").Limit(25).Find(&siltSegs)
	siltItems := make([]gin.H, 0, len(siltSegs))
	for _, s := range siltSegs {
		vel := math.Max(0.18, 0.95-s.SiltRatio/60.0-drHash01(uint64(s.ID)*7)*0.15)
		thickMm := float64(s.Diameter) * s.SiltRatio / 100.0
		siltItems = append(siltItems, gin.H{
			"id": s.ID, "code": s.Code, "kind": s.Kind, "road": s.Road, "diameter": s.Diameter,
			"siltRatio": drRound2(s.SiltRatio), "siltMm": drRound2(thickMm), "flowVelMs": drRound2(vel),
			"source": "estimated", "isDemo": true, "asOf": nil,
			"lng1": s.Lng1, "lat1": s.Lat1, "lng2": s.Lng2, "lat2": s.Lat2,
		})
	}

	// 5) N05 CCTV 缺陷（CJJ 181-2012 RI/MI）
	var allSegs []struct {
		ID                     uint
		Code                   string
		Kind                   string
		Road                   string
		Diameter               int
		Length                 float64
		CCTVGrade              int
		Defect                 string
		SiltRatio              float64
		Risk                   float64
		Lng1, Lat1, Lng2, Lat2 float64
	}
	h.DB.Model(&model.PipeSegment{}).
		Select("id, code, kind, road, diameter, length, cctv_grade, defect, silt_ratio, risk, lng1, lat1, lng2, lat2").
		Where("plant_id IN ? AND cctv_grade > 0", ids).Order("cctv_grade desc, risk desc").Find(&allSegs)
	riDist := map[string]int{"I": 0, "II": 0, "III": 0, "IV": 0}
	miDist := map[string]int{"I": 0, "II": 0, "III": 0, "IV": 0}
	catCnt := map[string]int{"结构性": 0, "功能性": 0}
	defCnt := map[string]int{}
	var topCCTV []gin.H
	for _, s := range allSegs {
		rm := drCalcRIMI(s.CCTVGrade, s.Defect, s.Diameter, s.SiltRatio)
		riDist[rm.RIGrade]++
		miDist[rm.MIGrade]++
		catCnt[rm.Category]++
		if s.Defect != "" {
			defCnt[fmt.Sprintf("%s(%s)", s.Defect, rm.DefectCode)]++
		}
		if len(topCCTV) < 30 {
			topCCTV = append(topCCTV, gin.H{
				"id": s.ID, "code": s.Code, "kind": s.Kind, "road": s.Road, "diameter": s.Diameter, "length": s.Length,
				"cctvGrade": s.CCTVGrade, "defect": s.Defect, "defectCode": rm.DefectCode, "category": rm.Category,
				"ri": rm.RI, "riGrade": rm.RIGrade, "mi": rm.MI, "miGrade": rm.MIGrade,
				"lng1": s.Lng1, "lat1": s.Lat1, "lng2": s.Lng2, "lat2": s.Lat2,
			})
		}
	}
	defTop := []gin.H{}
	for k, n := range defCnt {
		defTop = append(defTop, gin.H{"name": k, "n": n})
	}
	sort.Slice(defTop, func(i, j int) bool { return defTop[i]["n"].(int) > defTop[j]["n"].(int) })

	resp.OK(c, gin.H{
		"rain_quality": rainQuality,
		"caliber":      "充满度=有效最新水深/登记管径；晴雨流量=同点有效时序按同厂小时雨量分组的均值×24；入渗=雨旱差值估算；RI/MI依据CJJ 181-2012；淤积流速为演示估算",
		"fullness":     fullness,
		"infiltration": infiltration,
		"crossConnect": gin.H{
			"total":     len(ccs),
			"pending":   ccStat["待整改"],
			"fixing":    ccStat["整改中"],
			"closed":    ccStat["已销号"],
			"closeRate": ccCloseRate,
			"items":     ccs,
		},
		"siltation": gin.H{
			"highCount": len(siltItems),
			"items":     siltItems,
		},
		"cctv": gin.H{
			"defectTotal": len(allSegs),
			"categories":  catCnt,
			"riGrades":    riDist,
			"miGrades":    miDist,
			"defects":     defTop,
			"topItems":    topCCTV,
		},
	})
}

// ---------- 接口 2：GET /drainage/network/diagnose（N01 结构诊断 + X35 环状/流向异常 + X38 压力管网）----------

func (h *H) drNetDiagnose(c *gin.Context) {
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		resp.OK(c, gin.H{"summary": gin.H{}, "items": []netDiagIssue{}, "pressure": []gin.H{}})
		return
	}
	typFilt := strings.TrimSpace(c.Query("type"))
	totalCounts := map[string]int{
		"reverse_slope": 0, "big_to_small": 0, "depth_abnormal": 0,
		"isolated": 0, "loop_ring": 0, "flow_anomaly": 0,
	}
	var allIssues []netDiagIssue
	for _, pid := range ids {
		cnt, iss := h.drDiagnosePlant(pid)
		for k, v := range cnt {
			totalCounts[k] += v
		}
		for _, it := range iss {
			if typFilt != "" && it.Type != typFilt {
				continue
			}
			allIssues = append(allIssues, it)
		}
	}
	if len(allIssues) > 200 {
		allIssues = allIssues[:200]
	}
	byType := make([]gin.H, 0, len(diagTypeLabels))
	order := []string{"reverse_slope", "big_to_small", "depth_abnormal", "isolated", "loop_ring", "flow_anomaly"}
	totalIssues := 0
	for _, k := range order {
		totalIssues += totalCounts[k]
		byType = append(byType, gin.H{"type": k, "label": diagTypeLabels[k], "count": totalCounts[k]})
	}

	// X38 管网压力（压力管段 + 倒虹管）
	var pSensors []DrPipeSensor
	h.DB.Where("plant_id IN ? AND kind = ?", ids, "pressure").Order("alarm desc, id").Find(&pSensors)
	pItems := make([]gin.H, 0, len(pSensors))
	pAlarm := 0
	for _, ps := range pSensors {
		if ps.Alarm {
			pAlarm++
		}
		var m map[string]any
		_ = json.Unmarshal([]byte(ps.MetricsJSON), &m)
		pItems = append(pItems, gin.H{
			"id": ps.ID, "code": ps.Code, "name": ps.Name, "subKind": ps.SubKind, "road": ps.Road,
			"segmentId": ps.SegmentID, "lng": ps.Lng, "lat": ps.Lat,
			"online": ps.Online, "alarm": ps.Alarm, "alarmReason": ps.AlarmReason, "metrics": m,
		})
	}
	resp.OK(c, gin.H{
		"note":        "结构诊断涵盖逆坡、大管接小管、埋深异常(<0.7m 或 >7m)、孤立段、环状管段(X35)、流向异常(X35)；管网压力涵盖压力管段与倒虹管(X38)",
		"totalIssues": totalIssues,
		"summary":     totalCounts,
		"byType":      byType,
		"items":       allIssues,
		"pressure": gin.H{
			"total":      len(pItems),
			"alarmCount": pAlarm,
			"items":      pItems,
		},
	})
}

// ---------- 接口 3：GET /drainage/network/sensors（N06 井盖气体 + N07 水质节点 + X38 压力）----------

func (h *H) drNetSensors(c *gin.Context) {
	ids := drScopePlantIDs(c)
	if len(ids) == 0 {
		resp.OK(c, gin.H{"items": []gin.H{}, "summary": gin.H{}})
		return
	}
	// 每个传感器因子只使用有效 MQTT 最新值；缺测清空旧演示指标和告警。
	kind := strings.TrimSpace(c.Query("kind"))
	alarmOnly := c.Query("alarmOnly") == "1"
	var all []DrPipeSensor
	h.DB.Where("plant_id IN ?", ids).Order("id").Find(&all)
	iotHit := h.drPipeSensorIot(all, time.Now())
	rows := make([]DrPipeSensor, 0, len(all))
	for _, r := range all {
		if kind != "" && kind != "all" && r.Kind != kind {
			continue
		}
		if alarmOnly && !r.Alarm {
			continue
		}
		rows = append(rows, r)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Alarm != rows[j].Alarm {
			return rows[i].Alarm
		}
		if rows[i].Kind != rows[j].Kind {
			return rows[i].Kind < rows[j].Kind
		}
		return rows[i].ID < rows[j].ID
	})
	summary := map[string]gin.H{}
	counts := map[string][3]int{} // total, online, alarm
	for _, r := range all {
		c3 := counts[r.Kind]
		c3[0]++
		if r.Online {
			c3[1]++
		}
		if r.Alarm {
			c3[2]++
		}
		counts[r.Kind] = c3
	}
	for k, c3 := range counts {
		summary[k] = gin.H{"total": c3[0], "online": c3[1], "alarm": c3[2], "source": drSensorSrc(c3[1] > 0), "isDemo": false, "asOf": nil}
	}
	var fps []DrWaterFingerprint
	h.DB.Order("id").Find(&fps)

	items := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		var m map[string]any
		_ = json.Unmarshal([]byte(r.MetricsJSON), &m)
		var fpTop []drFingerprintMatch
		if r.Kind == "quality" && iotHit[r.ID] && t29dr1FingerprintReady(m) && len(fps) > 0 {
			num := func(k string) float64 {
				if v, ok := m[k].(float64); ok {
					return v
				}
				return 0
			}
			fpTop = drMatchFingerprints(drWaterVec{
				COD: num("cod"), NH3: num("nh3"), Conductivity: num("conductivity"),
				PH: num("ph"), Turbidity: num("turbidity"), ORP: num("orp"), TP: num("tp"), TN: num("tn"),
			}, fps)
		}
		items = append(items, gin.H{
			"id": r.ID, "plantId": r.PlantID, "zoneId": r.ZoneID, "manholeId": r.ManholeID, "segmentId": r.SegmentID,
			"code": r.Code, "name": r.Name, "kind": r.Kind, "subKind": r.SubKind, "road": r.Road,
			"lng": r.Lng, "lat": r.Lat, "online": r.Online, "alarm": r.Alarm, "alarmReason": r.AlarmReason,
			"metrics": m, "fingerprintTop": fpTop, "updatedAt": r.UpdatedAt, "source": drSensorSrc(iotHit[r.ID]), "isDemo": false, "asOf": t29dr1Meta(r.UpdatedAt)["asOf"],
		})
	}
	resp.OK(c, gin.H{
		"dataSource":       "dr_pipe_sensors（登记）+ iot_point_latest（同厂同点MQTT/q=0/新鲜）；dataMeta逐因子标记缺测",
		"gasThresholdNote": "管网气体采用探测器常用报警阈值：H2S 预警5/报警10 ppm，CH4 预警10/报警25 %LEL，CO 报警35 ppm，O2 正常19.5–23.5%；职业接触限值单位为 mg/m³，下井作业以有限空间规程为准",
		"summary":          summary,
		"items":            items,
	})
}

// ---------- 接口 4：GET /drainage/network/trace-ext/:id（N08 上下游追溯到户和排口 + X39 水质指纹匹配）----------

func (h *H) drNetTraceExt(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	if len(ids) == 0 {
		resp.Fail(c, 404, "管段不存在")
		return
	}
	var seg model.PipeSegment
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).First(&seg).Error != nil {
		resp.Fail(c, 404, "管段不存在")
		return
	}
	// 向下游追溯
	var down []model.PipeSegment
	downLines := make([][2][2]float64, 0)
	cur := seg
	seenDn := map[uint]bool{seg.ID: true}
	for i := 0; i < 400; i++ {
		var nx model.PipeSegment
		if h.DB.Where("up_id = ? AND plant_id IN ?", cur.DownID, ids).Order("diameter desc").First(&nx).Error != nil || seenDn[nx.ID] {
			break
		}
		seenDn[nx.ID] = true
		down = append(down, nx)
		downLines = append(downLines, [2][2]float64{{nx.Lng1, nx.Lat1}, {nx.Lng2, nx.Lat2}})
		cur = nx
	}
	var outfall model.Outfall
	h.DB.Where("plant_id IN ? AND manhole_id = ?", ids, cur.DownID).Limit(1).Find(&outfall)

	// 向上游 BFS 追溯（同时保留管段几何用于地图连线）
	upMhs := []uint{seg.UpID}
	mhCoords := map[uint][2]float64{seg.UpID: {seg.Lng1, seg.Lat1}}
	seenUp := map[uint]bool{seg.UpID: true}
	frontier := []uint{seg.UpID}
	type segThin struct {
		ID                     uint
		UpID                   uint
		Lng1, Lat1, Lng2, Lat2 float64
	}
	upLines := make([][2][2]float64, 0)
	for depth := 0; depth < 35 && len(frontier) > 0 && len(upMhs) < 2500; depth++ {
		var ss []segThin
		h.DB.Model(&model.PipeSegment{}).Select("id, up_id, lng1, lat1, lng2, lat2").
			Where("down_id IN ? AND plant_id IN ?", frontier, ids).Scan(&ss)
		frontier = frontier[:0:0]
		for _, s := range ss {
			if len(upLines) < 800 {
				upLines = append(upLines, [2][2]float64{{s.Lng1, s.Lat1}, {s.Lng2, s.Lat2}})
			}
			if s.UpID > 0 && !seenUp[s.UpID] {
				seenUp[s.UpID] = true
				upMhs = append(upMhs, s.UpID)
				mhCoords[s.UpID] = [2]float64{s.Lng1, s.Lat1}
				frontier = append(frontier, s.UpID)
			}
		}
	}

	// 查上游排水户明细（重点/高风险优先）
	var hhs []model.Household
	for i := 0; i < len(upMhs); i += 900 {
		j := i + 900
		if j > len(upMhs) {
			j = len(upMhs)
		}
		var part []model.Household
		h.DB.Where("plant_id IN ? AND manhole_id IN ?", ids, upMhs[i:j]).Find(&part)
		hhs = append(hhs, part...)
	}
	sort.Slice(hhs, func(i, j int) bool {
		ri := map[string]int{"高": 3, "中": 2, "低": 1}[hhs[i].Risk]
		rj := map[string]int{"高": 3, "中": 2, "低": 1}[hhs[j].Risk]
		if ri != rj {
			return ri > rj
		}
		return hhs[i].DailyFlow > hhs[j].DailyFlow
	})
	hhItems := []gin.H{}
	hhLinks := [][2][2]float64{}
	for idx, hh := range hhs {
		if idx >= 25 {
			break
		}
		mc := mhCoords[hh.ManholeID]
		hhItems = append(hhItems, gin.H{
			"id": hh.ID, "code": hh.Code, "name": hh.Name, "industry": hh.Industry,
			"level": hh.Level, "permit": hh.Permit, "risk": hh.Risk, "dailyFlow": hh.DailyFlow,
			"lng": hh.Lng, "lat": hh.Lat, "manholeLng": mc[0], "manholeLat": mc[1],
		})
		if hh.Lng != 0 && hh.Lat != 0 && mc[0] != 0 && mc[1] != 0 {
			hhLinks = append(hhLinks, [2][2]float64{{hh.Lng, hh.Lat}, mc})
		}
	}

	// 取近邻管网水质节点做水质指纹匹配（X39）
	var qSensors []DrPipeSensor
	h.DB.Where("plant_id = ? AND kind = ?", seg.PlantID, "quality").Find(&qSensors)
	var bestSensor *DrPipeSensor
	bestDist := 1e9
	midLng, midLat := (seg.Lng1+seg.Lng2)/2, (seg.Lat1+seg.Lat2)/2
	for i := range qSensors {
		d := drHaversineM(midLng, midLat, qSensors[i].Lng, qSensors[i].Lat)
		if d < bestDist {
			bestDist = d
			bestSensor = &qSensors[i]
		}
	}
	var fps []DrWaterFingerprint
	h.DB.Order("id").Find(&fps)
	var fpMatches []drFingerprintMatch
	var sensorSummary gin.H
	if bestSensor != nil && len(fps) > 0 {
		var m map[string]any
		_ = json.Unmarshal([]byte(bestSensor.MetricsJSON), &m)
		num := func(k string) float64 {
			if v, ok := m[k].(float64); ok {
				return v
			}
			return 0
		}
		fpMatches = drMatchFingerprints(drWaterVec{
			COD: num("cod"), NH3: num("nh3"), Conductivity: num("conductivity"),
			PH: num("ph"), Turbidity: num("turbidity"), ORP: num("orp"), TP: num("tp"), TN: num("tn"),
		}, fps)
		sensorSummary = gin.H{"code": bestSensor.Code, "name": bestSensor.Name, "distM": drRound2(bestDist), "alarm": bestSensor.Alarm, "alarmReason": bestSensor.AlarmReason}
	}

	resp.OK(c, gin.H{
		"segment":            seg,
		"downstream":         down,
		"downstreamLines":    downLines,
		"upstreamLines":      upLines,
		"upstreamManholes":   len(upMhs),
		"upstreamHouseholds": len(hhs),
		"households":         hhItems,
		"householdLinks":     hhLinks,
		"outfall":            outfall,
		"nearestQualityNode": sensorSummary,
		"fingerprintMatches": fpMatches,
	})
}

// ---------- 接口 5：GET /drainage/network/fingerprints（X39 水质指纹库）----------

func (h *H) drNetFingerprints(c *gin.Context) {
	ids := drScopePlantIDs(c)
	var fps []DrWaterFingerprint
	h.DB.Order("id").Find(&fps)
	var matched []drFingerprintMatch
	var sensorCode string
	if sid := strings.TrimSpace(c.Query("sensorId")); sid != "" && len(ids) > 0 {
		var ps DrPipeSensor
		if h.DB.Where("id = ? AND plant_id IN ? AND kind = ?", sid, ids, "quality").First(&ps).Error == nil {
			sensorCode = ps.Code
			var m map[string]any
			_ = json.Unmarshal([]byte(ps.MetricsJSON), &m)
			num := func(k string) float64 {
				if v, ok := m[k].(float64); ok {
					return v
				}
				return 0
			}
			matched = drMatchFingerprints(drWaterVec{
				COD: num("cod"), NH3: num("nh3"), Conductivity: num("conductivity"),
				PH: num("ph"), Turbidity: num("turbidity"), ORP: num("orp"), TP: num("tp"), TN: num("tn"),
			}, fps)
		}
	}
	resp.OK(c, gin.H{
		"note":         "水质指纹库基于余弦相似度对比管网节点多参数向量(COD/氨氮/电导/pH/浊度/ORP/TP/TN)与典型行业排水指纹（X39）",
		"fingerprints": fps,
		"sensorCode":   sensorCode,
		"matches":      matched,
	})
}

// t29dr1PointZones 只接受同厂登记的目标关系，不把厂级流量按片区数或面积分摊。
func (h *H) t29dr1PointZones(points []model.MonitorPoint, ids []uint) map[uint]uint {
	out := map[uint]uint{}
	for _, spec := range []struct{ Target, Table string }{{"manhole", "manholes"}, {"pump", "pump_stations"}, {"outfall", "outfalls"}, {"household", "households"}, {"zone", "drain_zones"}} {
		targets := []uint{}
		for _, p := range points {
			if p.Target == spec.Target {
				targets = append(targets, p.TargetID)
			}
		}
		if len(targets) == 0 {
			continue
		}
		selectSQL := "id,plant_id,zone_id"
		if spec.Target == "zone" {
			selectSQL = "id,plant_id,id AS zone_id"
		}
		refs := map[uint]struct{ PlantID, ZoneID uint }{}
		for i := 0; i < len(targets); i += 800 {
			var rows []struct{ ID, PlantID, ZoneID uint }
			if h.DB.Table(spec.Table).Select(selectSQL).Where("plant_id IN ? AND id IN ?", ids, targets[i:min(i+800, len(targets))]).Scan(&rows).Error != nil {
				continue
			}
			for _, r := range rows {
				refs[r.ID] = struct{ PlantID, ZoneID uint }{r.PlantID, r.ZoneID}
			}
		}
		for _, p := range points {
			if p.Target == spec.Target {
				if ref, ok := refs[p.TargetID]; ok && ref.PlantID == p.PlantID {
					out[p.ID] = ref.ZoneID
				}
			}
		}
	}
	return out
}

func t29dr1LevelM(p model.MonitorPoint, sample t29dr1Sample) (float64, bool) {
	if sample.Value == nil || *sample.Value < 0 {
		return 0, false
	}
	switch strings.ToLower(strings.TrimSpace(p.Unit)) {
	case "m":
		return *sample.Value, true
	case "cm":
		return *sample.Value / 100, true
	case "mm":
		return *sample.Value / 1000, true
	}
	return 0, false
}

func t29dr1SortRows(rows []gin.H, field string) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, aok := rows[i][field].(float64)
		b, bok := rows[j][field].(float64)
		if aok != bok {
			return aok
		}
		return a > b
	})
}

func (h *H) t29dr1Fullness(ids []uint, zones []model.DrainZone, now time.Time) gin.H {
	result := t29dr1Meta(time.Time{})
	result["avg"], result["over80Zones"], result["zones"], result["measuredZones"] = nil, nil, []gin.H{}, 0
	if h.DB == nil || len(ids) == 0 {
		return result
	}
	names := h.plantNames(ids)
	var points []model.MonitorPoint
	h.DB.Where("plant_id IN ? AND kind = 'level' AND target = 'manhole'", ids).Find(&points)
	zoneOf := h.t29dr1PointZones(points, ids)
	latest := h.t29dr1Latest(points, now)
	var diameters []struct {
		ZoneID   uint
		Diameter float64
	}
	h.DB.Model(&model.PipeSegment{}).Select("zone_id,AVG(diameter) AS diameter").Where("plant_id IN ? AND diameter > 0", ids).Group("zone_id").Scan(&diameters)
	diam := map[uint]float64{}
	for _, d := range diameters {
		diam[d.ZoneID] = d.Diameter
	}
	type accumulator struct {
		Sum float64
		N   int
		At  time.Time
	}
	depths := map[uint]accumulator{}
	for _, p := range points {
		sample, ok := latest[p.ID]
		if !ok {
			continue
		}
		depth, valid := t29dr1LevelM(p, sample)
		if !valid || zoneOf[p.ID] == 0 {
			continue
		}
		zid := zoneOf[p.ID]
		a := depths[zid]
		a.Sum += depth
		a.N++
		if a.At.IsZero() || sample.TS.Before(a.At) {
			a.At = sample.TS
		}
		depths[zid] = a
	}
	rows := []gin.H{}
	var sum float64
	over, n := 0, 0
	var at time.Time
	for _, z := range zones {
		row := t29dr1Meta(time.Time{})
		row["zoneId"], row["zone"], row["zoneName"], row["plantId"], row["lng"], row["lat"] = z.ID, z.Name, z.Name, z.PlantID, z.Lng, z.Lat
		row["plant"] = names[z.PlantID]
		row["fullness"], row["over80"], row["high"], row["over80Hours"], row["avgDiamMm"], row["est"] = nil, nil, nil, nil, nil, false
		if a := depths[z.ID]; a.N > 0 && diam[z.ID] > 0 {
			value := math.Min(1, a.Sum/float64(a.N)/(diam[z.ID]/1000))
			row["fullness"], row["over80"], row["high"], row["avgDiamMm"] = drRound2(value), value >= 0.8, value >= 0.8, diam[z.ID]
			row["source"], row["asOf"] = "measured", a.At
			sum += value
			n++
			if value >= 0.8 {
				over++
			}
			if at.IsZero() || a.At.Before(at) {
				at = a.At
			}
		}
		rows = append(rows, row)
	}
	t29dr1SortRows(rows, "fullness")
	result["zones"], result["measuredZones"] = rows, n
	if n > 0 {
		result["avg"], result["over80Zones"], result["source"], result["asOf"] = drRound2(sum/float64(n)), over, "measured", at
	}
	return result
}

// 历史是实测输入；雨旱差值属于入渗估算，不进入实测考核分母。
func (h *H) t29dr1Infiltration(ids []uint, zones []model.DrainZone, names map[uint]string, now time.Time) gin.H {
	result := t29dr1Meta(time.Time{})
	result["zones"], result["totalInfilM3d"], result["eligibleZones"] = []gin.H{}, nil, 0
	result["windowStart"], result["windowEnd"], result["method"] = now.Add(-7*24*time.Hour), now, "同厂同小时雨量≥0.5mm为雨时；各测点小时均值分别按旱/雨时求均值×24；仅同点旱雨均有覆盖才算入渗差值；片区是测点均值代表值，非计量总水量"
	rainMeta := t29dr1Meta(time.Time{})
	rainMeta["valid_rate"], rainMeta["stale"], rainMeta["latest_valid_at"] = nil, true, nil
	result["rainQuality"] = rainMeta
	if h.DB == nil || len(ids) == 0 {
		return result
	}
	var points []model.MonitorPoint
	h.DB.Where("plant_id IN ? AND kind IN ?", ids, []string{"flow", "rain"}).Find(&points)
	byID := map[uint]model.MonitorPoint{}
	for _, p := range points {
		byID[p.ID] = p
	}
	zoneOf := h.t29dr1PointZones(points, ids)
	history := h.t29dr1History(points, now.Add(-7*24*time.Hour), now)
	type hourKey struct {
		PointID uint
		Hour    int64
	}
	type plantHour struct {
		PlantID uint
		Hour    int64
	}
	type acc struct {
		Sum float64
		N   int
		At  time.Time
	}
	hourly := map[hourKey]acc{}
	for _, r := range history {
		p := byID[r.PointID]
		if *r.Value < 0 {
			continue
		}
		unit := strings.ToLower(strings.TrimSpace(p.Unit))
		if p.Kind == "flow" && unit != "m³/h" && unit != "m3/h" {
			continue
		}
		if p.Kind == "rain" && unit != "mm" && unit != "mm/h" {
			continue
		}
		key := hourKey{r.PointID, r.TS.Truncate(time.Hour).Unix()}
		v := hourly[key]
		v.Sum += *r.Value
		v.N++
		if r.TS.After(v.At) {
			v.At = r.TS
		}
		hourly[key] = v
	}
	rain := map[plantHour]acc{}
	for key, v := range hourly {
		p := byID[key.PointID]
		if p.Kind != "rain" {
			continue
		}
		k := plantHour{p.PlantID, key.Hour}
		a := rain[k]
		a.Sum += v.Sum / float64(v.N)
		a.N++
		if v.At.After(a.At) {
			a.At = v.At
		}
		rain[k] = a
		if old, ok := rainMeta["asOf"].(time.Time); !ok || v.At.After(old) {
			rainMeta["source"], rainMeta["asOf"], rainMeta["latest_valid_at"], rainMeta["stale"] = "measured", v.At, v.At, now.Sub(v.At) > 15*time.Minute
		}
	}
	type pair struct {
		Dry, Wet   float64
		NDry, NWet int
		At         time.Time
	}
	paired := map[uint]pair{}
	for key, v := range hourly {
		p := byID[key.PointID]
		if p.Kind != "flow" || zoneOf[p.ID] == 0 {
			continue
		}
		r, ok := rain[plantHour{p.PlantID, key.Hour}]
		if !ok {
			continue
		}
		a := paired[p.ID]
		if r.Sum/float64(r.N) >= 0.5 {
			a.Wet += v.Sum / float64(v.N)
			a.NWet++
		} else {
			a.Dry += v.Sum / float64(v.N)
			a.NDry++
		}
		if v.At.After(a.At) {
			a.At = v.At
		}
		paired[p.ID] = a
	}
	type zoneAcc struct {
		Dry, Wet      float64
		N, NDry, NWet int
		At            time.Time
	}
	totals := map[uint]zoneAcc{}
	for pid, v := range paired {
		if v.NDry == 0 || v.NWet == 0 {
			continue
		}
		zid := zoneOf[pid]
		a := totals[zid]
		a.Dry += v.Dry / float64(v.NDry) * 24
		a.Wet += v.Wet / float64(v.NWet) * 24
		a.N++
		a.NDry += v.NDry
		a.NWet += v.NWet
		if v.At.After(a.At) {
			a.At = v.At
		}
		totals[zid] = a
	}
	rows := []gin.H{}
	var total float64
	eligible := 0
	var asOf time.Time
	for _, z := range zones {
		row := t29dr1Meta(time.Time{})
		row["zoneId"], row["zone"], row["plantId"], row["plant"] = z.ID, z.Name, z.PlantID, names[z.PlantID]
		for _, key := range []string{"dryFlowM3d", "rainFlowM3d", "dryWetRatio", "infiltrationM3d", "foreignPct", "highInfil"} {
			row[key] = nil
		}
		row["dryHours"], row["rainHours"], row["pointCount"] = 0, 0, 0
		data := gin.H{}
		for _, key := range []string{"dryFlowM3d", "rainFlowM3d", "infiltrationM3d"} {
			data[key] = t29dr1Meta(time.Time{})
		}
		row["dataMeta"] = data
		if a := totals[z.ID]; a.N > 0 {
			dry, wet := a.Dry/float64(a.N), a.Wet/float64(a.N)
			infil := math.Max(0, wet-dry)
			row["dryFlowM3d"], row["rainFlowM3d"], row["infiltrationM3d"] = drRound2(dry), drRound2(wet), drRound2(infil)
			row["dryHours"], row["rainHours"], row["pointCount"] = a.NDry, a.NWet, a.N
			row["source"], row["asOf"] = "estimated", a.At
			data["dryFlowM3d"], data["rainFlowM3d"] = t29dr1Meta(a.At), t29dr1Meta(a.At)
			data["infiltrationM3d"] = gin.H{"source": "estimated", "isDemo": false, "asOf": a.At}
			if dry > 0 {
				ratio := wet / dry
				row["dryWetRatio"], row["highInfil"] = drRound2(ratio), ratio >= 1.5
			}
			if wet > 0 {
				row["foreignPct"] = drRound2(infil / wet * 100)
			}
			total += infil
			eligible++
			if a.At.After(asOf) {
				asOf = a.At
			}
		}
		rows = append(rows, row)
	}
	t29dr1SortRows(rows, "dryWetRatio")
	result["zones"], result["eligibleZones"] = rows, eligible
	if eligible > 0 {
		result["totalInfilM3d"], result["source"], result["asOf"] = drRound2(total), "estimated", asOf
	}
	return result
}

// 指纹计算要求全部输入有实测，不能把缺测因子当零参与匹配。
func t29dr1FingerprintReady(metrics map[string]any) bool {
	for _, key := range []string{"cod", "nh3", "conductivity", "ph", "turbidity", "orp", "tp", "tn"} {
		if _, ok := metrics[key].(float64); !ok {
			return false
		}
	}
	return true
}
