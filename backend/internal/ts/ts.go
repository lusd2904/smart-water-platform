// Package ts 时序存储抽象。
// 演示环境：MySQLStore 直接聚合 metric_points 表；
// 生产环境：TDengineStore（超级表 metrics(ts, value) TAGS(plant_id, code)），接口一致可无缝切换。
package ts

import (
	"fmt"
	"sort"
	"time"

	"swplatform/internal/dsl"
	"swplatform/internal/model"

	"gorm.io/gorm"
)

type Store interface {
	Execute(q dsl.Query, metrics map[string]dsl.MetricInfo, plantNames map[uint]string) (*dsl.Result, error)
	Latest(plantID uint, codes []string) (map[string]float64, error)
	Series(plantID uint, code string, start, end time.Time) ([]model.MetricPoint, error)
}

type SQLStore struct{ DB *gorm.DB }

func bucket(t time.Time, g string) string {
	switch g {
	case "hour":
		return t.Format("2006-01-02 15:00")
	case "month":
		return t.Format("2006-01")
	}
	return t.Format("2006-01-02")
}

type acc struct {
	sum, max, min float64
	n             int
}

func (a *acc) add(v float64) {
	if a.n == 0 || v > a.max {
		a.max = v
	}
	if a.n == 0 || v < a.min {
		a.min = v
	}
	a.sum += v
	a.n++
}

func (a *acc) val(agg string) float64 {
	switch agg {
	case "sum":
		return a.sum
	case "max":
		return a.max
	case "min":
		return a.min
	}
	if a.n == 0 {
		return 0
	}
	return a.sum / float64(a.n)
}

// Execute 在应用层完成聚合，避免拼接动态 SQL（所有参数均为绑定变量）。
func (s SQLStore) Execute(q dsl.Query, metrics map[string]dsl.MetricInfo, names map[uint]string) (*dsl.Result, error) {
	var pts []model.MetricPoint
	if err := s.DB.Where("plant_id IN ? AND code IN ? AND ts >= ? AND ts < ?", q.PlantIDs, q.Metrics, q.TimeRange.Start, q.TimeRange.End).
		Find(&pts).Error; err != nil {
		return nil, err
	}
	// 小时级原始点先按 厂站+天 汇总量类指标（sum 型日累计），再按维度聚合
	groups := map[string]map[string]*acc{}
	keyOf := func(p model.MetricPoint) string {
		switch q.GroupBy {
		case "plant":
			return fmt.Sprint(p.PlantID)
		case "time":
			return bucket(p.TS, q.Granularity)
		}
		return "all"
	}
	for _, p := range pts {
		k := keyOf(p)
		if groups[k] == nil {
			groups[k] = map[string]*acc{}
		}
		if groups[k][p.Code] == nil {
			groups[k][p.Code] = &acc{}
		}
		groups[k][p.Code].add(p.Value)
	}
	res := &dsl.Result{Query: q}
	dimName := map[string]string{"plant": "厂站", "time": "时间", "none": "范围"}[q.GroupBy]
	res.Columns = append(res.Columns, dsl.Column{Key: "dim", Name: dimName})
	for _, m := range q.Metrics {
		mi := metrics[m]
		res.Columns = append(res.Columns, dsl.Column{Key: m, Name: mi.Name, Unit: mi.Unit})
	}
	for k, g := range groups {
		row := map[string]any{"dim": k}
		if q.GroupBy == "plant" {
			var id uint
			fmt.Sscan(k, &id)
			row["dim"] = names[id]
			row["plantId"] = id
		}
		if q.GroupBy == "none" {
			row["dim"] = "合计"
		}
		for _, m := range q.Metrics {
			agg := q.Agg
			if agg == "" {
				agg = metrics[m].Agg
			}
			if a := g[m]; a != nil {
				row[m] = round(a.val(agg))
			}
		}
		res.Rows = append(res.Rows, row)
	}
	sort.Slice(res.Rows, func(i, j int) bool {
		if q.Order != nil {
			a, _ := res.Rows[i][q.Order.By].(float64)
			b, _ := res.Rows[j][q.Order.By].(float64)
			if q.Order.Desc {
				return a > b
			}
			return a < b
		}
		return fmt.Sprint(res.Rows[i]["dim"]) < fmt.Sprint(res.Rows[j]["dim"])
	})
	if len(res.Rows) > q.Limit {
		res.Rows = res.Rows[:q.Limit]
	}
	return res, nil
}

func round(v float64) float64 { return float64(int64(v*1000+0.5)) / 1000 }

func (s SQLStore) Latest(plantID uint, codes []string) (map[string]float64, error) {
	out := map[string]float64{}
	for _, c := range codes {
		var p model.MetricPoint
		if s.DB.Where("plant_id = ? AND code = ?", plantID, c).Order("ts desc").First(&p).Error == nil {
			out[c] = p.Value
		}
	}
	return out, nil
}

func (s SQLStore) Series(plantID uint, code string, start, end time.Time) ([]model.MetricPoint, error) {
	var pts []model.MetricPoint
	err := s.DB.Where("plant_id = ? AND code = ? AND ts >= ? AND ts < ?", plantID, code, start, end).Order("ts").Find(&pts).Error
	return pts, err
}

// TDengineSQL 生成 TDengine 查询（生产环境实现参考；参数已经过 dsl.Validate 白名单校验）
func TDengineSQL(q dsl.Query, code string, agg string) string {
	fn := map[string]string{"sum": "SUM", "max": "MAX", "min": "MIN", "avg": "AVG"}[agg]
	if fn == "" {
		fn = "AVG"
	}
	interval := map[string]string{"hour": "1h", "day": "1d", "month": "1n"}[q.Granularity]
	// code 已经过语义层白名单校验，时间由服务端生成，不含用户原文
	s := fmt.Sprintf("SELECT _wstart, plant_id, %s(value) FROM sw.metrics WHERE code='%s' AND ts >= '%s' AND ts < '%s'",
		fn, code, q.TimeRange.Start.Format(time.RFC3339), q.TimeRange.End.Format(time.RFC3339))
	if interval != "" {
		s += " PARTITION BY plant_id INTERVAL(" + interval + ")"
	}
	return s
}

// Point 是一条待写入 TDengine 的时序点。Kind 取 metric、monitor、device。
// SQLStore 不实现 Writer。默认 mysql 模式类型断言失败，不会多写任何表。
type Point struct {
	Kind     string
	PlantID  uint
	Code     string
	TS       time.Time
	Value    float64
	Q        int8
	PointID  uint
	DeviceID uint
}

// Writer 可选写入。只有 TDengineStore 实现。
type Writer interface {
	WritePoints(points []Point) error
}
