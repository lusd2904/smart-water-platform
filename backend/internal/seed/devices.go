package seed

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"time"

	"swplatform/internal/model"

	"gorm.io/gorm"
)

// devTpl 设备模板：按工艺单元给出真实设备清单，台数随规模缩放
type devTpl struct {
	code, cat, name string
	n               int     // 基准台数（10 万 m³/d）
	kw              float64 // 单台功率
	crit            bool
	makers          []string
}

var (
	mkPump   = []string{"格兰富", "赛莱默/飞力", "凯泉", "KSB", "南方泵业"}
	mkBlow   = []string{"豪顿华", "ABS", "西门子(透平)", "Kaeser", "亿昇(磁悬浮)"}
	mkMix    = []string{"赛莱默/飞力", "威乐", "南京蓝深", "ABS"}
	mkInst   = []string{"哈希", "E+H", "西门子", "WTW", "力合科技"}
	mkMech   = []string{"中持", "天朗环保", "江苏一环", "宜兴华都"}
	mkSludge = []string{"安德里茨", "阿法拉伐", "福乐伟", "景津"}
	mkValve  = []string{"AUMA", "罗托克", "伯纳德"}
)

func unitDevices(u string) []devTpl {
	var t []devTpl
	add := func(x ...devTpl) { t = append(t, x...) }
	switch {
	case strings.Contains(u, "粗格栅"):
		add(devTpl{"GS", "格栅机", "回转式粗格栅", 3, 2.2, false, mkMech}, devTpl{"SB", "水泵", "进水潜污泵", 6, 110, true, mkPump},
			devTpl{"SZ", "螺旋输送机", "无轴螺旋输送机", 2, 4, false, mkMech}, devTpl{"YW", "仪表", "超声波液位计", 2, 0, false, mkInst},
			devTpl{"LL", "仪表", "电磁流量计", 2, 0, true, mkInst}, devTpl{"QF", "阀门", "电动闸门", 4, 3, false, mkValve},
			devTpl{"QT", "气体检测", "H2S检测仪", 2, 0, false, mkInst})
	case strings.Contains(u, "细格栅"):
		add(devTpl{"GS", "格栅机", "转鼓细格栅", 3, 3, false, mkMech}, devTpl{"CS", "吸砂机", "桥式吸砂机", 2, 5.5, false, mkMech},
			devTpl{"SS", "砂水分离器", "砂水分离器", 2, 1.5, false, mkMech}, devTpl{"FJ", "鼓风机", "沉砂池罗茨风机", 2, 15, false, mkBlow},
			devTpl{"YB", "仪表", "进水COD/氨氮在线仪", 2, 0, true, mkInst})
	case strings.Contains(u, "膜格栅"):
		add(devTpl{"GS", "格栅机", "内进流孔板格栅", 3, 2.2, true, mkMech}, devTpl{"CX", "冲洗泵", "格栅冲洗泵", 2, 7.5, false, mkPump})
	case strings.Contains(u, "初沉"):
		add(devTpl{"GN", "刮泥机", "周边传动刮泥机", 4, 1.1, false, mkMech}, devTpl{"PN", "水泵", "初沉排泥泵", 4, 7.5, false, mkPump},
			devTpl{"NW", "仪表", "泥位计", 4, 0, false, mkInst})
	case strings.Contains(u, "生物池"), strings.Contains(u, "AGS"):
		add(devTpl{"FJ", "鼓风机", "空气悬浮离心鼓风机", 5, 200, true, mkBlow}, devTpl{"JB", "搅拌器", "潜水推流器", 24, 4, false, mkMix},
			devTpl{"NH", "水泵", "内回流泵", 8, 18.5, true, mkPump}, devTpl{"DO", "仪表", "溶解氧仪", 16, 0, true, mkInst},
			devTpl{"MS", "仪表", "MLSS仪", 4, 0, false, mkInst}, devTpl{"AN", "仪表", "氨氮/硝氮在线仪", 4, 0, true, mkInst},
			devTpl{"ORP", "仪表", "ORP仪", 4, 0, false, mkInst}, devTpl{"QL", "阀门", "曝气调节阀", 16, 0.4, true, mkValve},
			devTpl{"QG", "仪表", "热式气体流量计", 16, 0, false, mkInst}, devTpl{"JY", "加药泵", "碳源投加泵", 4, 1.5, true, mkPump})
	case strings.Contains(u, "MBR"):
		add(devTpl{"MZ", "膜组器", "PVDF中空纤维膜组器", 24, 0, true, []string{"碧水源", "旭化成", "三菱", "苏伊士"}},
			devTpl{"CS", "水泵", "产水泵", 8, 22, true, mkPump}, devTpl{"FJ", "鼓风机", "膜吹扫风机", 4, 160, true, mkBlow},
			devTpl{"SH", "水泵", "剩余污泥泵", 4, 7.5, false, mkPump}, devTpl{"TMP", "仪表", "跨膜压差变送器", 24, 0, true, mkInst},
			devTpl{"XY", "加药泵", "化学清洗加药泵", 4, 1.5, false, mkPump})
	case strings.Contains(u, "二沉"):
		add(devTpl{"XN", "吸泥机", "周边传动吸泥机", 4, 1.5, false, mkMech}, devTpl{"WH", "水泵", "外回流泵", 6, 30, true, mkPump},
			devTpl{"SH", "水泵", "剩余污泥泵", 4, 7.5, false, mkPump}, devTpl{"NW", "仪表", "泥位计", 4, 0, false, mkInst})
	case strings.Contains(u, "沉淀"), strings.Contains(u, "磁混凝"):
		add(devTpl{"JB", "搅拌器", "混合/絮凝搅拌机", 8, 5.5, false, mkMix}, devTpl{"GN", "刮泥机", "中心传动刮泥机", 4, 1.5, false, mkMech},
			devTpl{"JY", "加药泵", "PAC加药泵", 6, 1.5, true, mkPump}, devTpl{"PAM", "加药装置", "PAM制备装置", 2, 3, false, mkMech},
			devTpl{"TP", "仪表", "总磷在线仪", 2, 0, true, mkInst}, devTpl{"PN", "水泵", "排泥泵", 4, 5.5, false, mkPump})
	case strings.Contains(u, "滤池"):
		add(devTpl{"FX", "水泵", "反冲洗水泵", 3, 55, false, mkPump}, devTpl{"FQ", "鼓风机", "反冲洗风机", 3, 75, false, mkBlow},
			devTpl{"QF", "阀门", "气动蝶阀", 24, 0.2, false, mkValve}, devTpl{"YW", "仪表", "滤池液位计", 12, 0, false, mkInst},
			devTpl{"JY", "加药泵", "碳源投加泵", 4, 1.5, true, mkPump})
	case strings.Contains(u, "紫外"):
		add(devTpl{"UV", "紫外模块", "紫外消毒模块", 6, 12, true, []string{"特洁安", "WEDECO", "福斯特"}},
			devTpl{"UVT", "仪表", "UVT透光率仪", 2, 0, false, mkInst}, devTpl{"YB", "仪表", "出水五参数在线仪", 4, 0, true, mkInst})
	case strings.Contains(u, "次氯酸钠"):
		add(devTpl{"JY", "加药泵", "次氯酸钠投加泵", 4, 0.75, true, mkPump}, devTpl{"YL", "仪表", "余氯仪", 2, 0, true, mkInst},
			devTpl{"YB", "仪表", "出水五参数在线仪", 4, 0, true, mkInst})
	case strings.Contains(u, "缓冲"):
		add(devTpl{"SB", "水泵", "提升泵", 4, 30, false, mkPump}, devTpl{"JB", "搅拌器", "潜水搅拌器", 4, 4, false, mkMix})
	case strings.Contains(u, "污泥脱水"):
		add(devTpl{"LX", "离心机", "卧螺离心脱水机", 3, 90, true, mkSludge}, devTpl{"BK", "脱水机", "板框压滤机", 2, 15, true, mkSludge},
			devTpl{"JL", "水泵", "进泥螺杆泵", 4, 11, false, mkPump}, devTpl{"PAM", "加药装置", "PAM制备投加装置", 2, 3, false, mkMech},
			devTpl{"SZ", "螺旋输送机", "污泥输送机", 3, 7.5, false, mkMech}, devTpl{"CN", "储泥仓", "污泥料仓", 2, 5.5, false, mkMech})
	case strings.Contains(u, "除臭"):
		add(devTpl{"FJ", "风机", "除臭离心风机", 3, 37, false, mkBlow}, devTpl{"XH", "水泵", "生物滤池循环泵", 4, 5.5, false, mkPump},
			devTpl{"QT", "气体检测", "H2S/NH3检测仪", 6, 0, false, mkInst})
	}
	return t
}

func genDevices(tx *gorm.DB, pl model.Plant, units []model.ProcessUnit, r *rand.Rand) ([]model.Device, error) {
	scale := math.Max(0.5, pl.Capacity/10)
	var out []model.Device
	for _, pu := range units {
		for _, d := range unitDevices(pu.Name) {
			n := int(math.Round(float64(d.n) * scale))
			if n < 1 {
				n = 1
			}
			for j := 0; j < n; j++ {
				h := 70 + r.Float64()*29
				st := "running"
				switch {
				case h < 74:
					st = "fault"
				case h < 80:
					st = "maintain"
				case d.cat == "水泵" && j%3 == 2, d.cat == "鼓风机" && j == n-1:
					st = "stopped" // 备用
				}
				yr := pl.BuiltYear + r.Intn(int(math.Max(1, float64(2026-pl.BuiltYear))))
				out = append(out, model.Device{PlantID: pl.ID, UnitID: pu.ID, StationType: "plant",
					Code: fmt.Sprintf("%s-%s-%s%02d", fmt.Sprintf("P%02d", pl.ID), pu.Code, d.code, j+1), Name: fmt.Sprintf("%s%d#%s", pu.Name, j+1, d.name),
					Category: d.cat, Maker: d.makers[r.Intn(len(d.makers))], Model: fmt.Sprintf("%s-%d", d.code, 100+r.Intn(900)),
					PowerKW: d.kw, InstallYear: yr, Critical: d.crit, Status: st, Health: math.Round(h*10) / 10,
					RunHours: float64((2026-yr)*6000 + r.Intn(5000))})
			}
		}
	}
	return out, tx.CreateInBatches(&out, 500).Error
}

// genDeviceReadings 关键转动设备 7 天小时级运行数据；故障/低健康设备带劣化趋势，用于预测性维护演示
func genDeviceReadings(tx *gorm.DB, devs []model.Device, r *rand.Rand) error {
	end := time.Now().Truncate(time.Hour)
	const hours = 7 * 24
	var batch []model.DeviceReading
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := tx.CreateInBatches(&batch, 1000).Error
		batch = batch[:0]
		return err
	}
	for _, d := range devs {
		if !(d.Critical && d.PowerKW >= 7.5) || d.Status == "stopped" {
			continue
		}
		rated := d.PowerKW * 1.9 // 额定电流 A（近似）
		degrade := 0.0
		if d.Health < 82 {
			degrade = (82 - d.Health) / 10 // 劣化强度
		}
		for i := hours; i > 0; i-- {
			ts := end.Add(-time.Duration(i) * time.Hour)
			k := float64(hours-i) / hours // 0→1
			load := 0.72 + 0.12*math.Sin(float64(ts.Hour()-8)/24*2*math.Pi) + r.NormFloat64()*0.02
			vib := 1.6 + r.NormFloat64()*0.15 + degrade*k*k*3.2
			tmp := 52 + load*15 + r.NormFloat64()*1.2 + degrade*k*9
			batch = append(batch,
				model.DeviceReading{DeviceID: d.ID, Code: "current", TS: ts, Value: round2(rated * load)},
				model.DeviceReading{DeviceID: d.ID, Code: "vibration", TS: ts, Value: round2(vib)},
				model.DeviceReading{DeviceID: d.ID, Code: "bearing_temp", TS: ts, Value: round2(tmp)},
				model.DeviceReading{DeviceID: d.ID, Code: "freq", TS: ts, Value: round2(35 + load*15)},
			)
			if len(batch) >= 20000 {
				if err := flush(); err != nil {
					return err
				}
			}
		}
	}
	return flush()
}

func genMaint(tx *gorm.DB, devs []model.Device, r *rand.Rand) error {
	kinds := []struct{ k, c string }{{"巡检", "例行点检：振动、温度、异响检查"}, {"保养", "更换润滑油/润滑脂，紧固件检查"}, {"维修", "更换机械密封"},
		{"维修", "更换轴承"}, {"保养", "清理叶轮缠绕物"}, {"大修", "返厂解体大修"}, {"维修", "变频器故障复位及参数调整"}}
	ops := []string{"张工", "李工", "王工", "陈工", "周工", "吴工", "徐工", "孙工"}
	var out []model.MaintRecord
	now := time.Now()
	for _, d := range devs {
		n := 2 + r.Intn(6)
		for i := 0; i < n; i++ {
			k := kinds[r.Intn(len(kinds))]
			cost := 0.0
			if k.k != "巡检" {
				cost = float64(200 + r.Intn(15000))
			}
			out = append(out, model.MaintRecord{DeviceID: d.ID, PlantID: d.PlantID, Kind: k.k, Content: k.c, Operator: ops[r.Intn(len(ops))],
				Cost: cost, DoneAt: now.Add(-time.Duration(r.Intn(365*24)) * time.Hour)})
		}
	}
	return tx.CreateInBatches(&out, 1000).Error
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
