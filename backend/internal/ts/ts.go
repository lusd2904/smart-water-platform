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

// MultiSeriesStore 可选批量序列查询接口，由支持单次 SQL 批查的存储实现。
type MultiSeriesStore interface {
	SeriesMulti(plantID uint, codes []string, start, end time.Time) (map[string][]model.MetricPoint, error)
}

type SQLStore struct{ DB *gorm.DB }

var _ MultiSeriesStore = SQLStore{}

func bucket(t time.Time, g string) string {
	switch g {
	case "hour":
		return t.Format("2006-01-02 15:00")
	case "month":
		return t.Format("2006-01")
	}
	return t.Format("2006-01-02")
}

// sqlDimExpr 根据静态白名单返回维度表达式，绝不拼接任何用户输入。
func sqlDimExpr(dialect, groupBy, granularity string) (dimExpr string, groupExpr string) {
	switch groupBy {
	case "plant":
		return "plant_id", "plant_id, code"
	case "time":
		var expr string
		if dialect == "mysql" {
			switch granularity {
			case "hour":
				expr = "DATE_FORMAT(ts, '%Y-%m-%d %H:00')"
			case "month":
				expr = "DATE_FORMAT(ts, '%Y-%m')"
			default:
				expr = "DATE_FORMAT(ts, '%Y-%m-%d')"
			}
		} else {
			// SQLite 下 strftime 对带 +08:00 偏移的时间字符串会转成 UTC 导致少 8 小时，
			// 故直接截取 GORM 写入的本地时间前缀，保证与 bucket(t, g) 逐字符一致。
			switch granularity {
			case "hour":
				expr = "substr(ts, 1, 13) || ':00'"
			case "month":
				expr = "substr(ts, 1, 7)"
			default:
				expr = "substr(ts, 1, 10)"
			}
		}
		return expr, expr + ", code"
	default:
		// 常量维度 'all' 仅按指标编码分组，避免严格 SQL 模式下的常量 GROUP BY 冲突。
		return "'all'", "code"
	}
}

type aggRow struct {
	DimKey string  `gorm:"column:dim_key"`
	Code   string  `gorm:"column:code"`
	SumV   float64 `gorm:"column:sum_v"`
	AvgV   float64 `gorm:"column:avg_v"`
	MaxV   float64 `gorm:"column:max_v"`
	MinV   float64 `gorm:"column:min_v"`
	Cnt    int64   `gorm:"column:cnt"`
}

func (a aggRow) val(agg string) float64 {
	switch agg {
	case "sum":
		return a.SumV
	case "max":
		return a.MaxV
	case "min":
		return a.MinV
	}
	if a.Cnt == 0 {
		return 0
	}
	return a.AvgV
}

// Execute 将聚合下推到 SQL 层执行（维度表达式来自静态白名单，所有值参数均为绑定变量）。
func (s SQLStore) Execute(q dsl.Query, metrics map[string]dsl.MetricInfo, names map[uint]string) (*dsl.Result, error) {
	res := &dsl.Result{Query: q}
	dimName := map[string]string{"plant": "厂站", "time": "时间", "none": "范围"}[q.GroupBy]
	res.Columns = append(res.Columns, dsl.Column{Key: "dim", Name: dimName})
	for _, m := range q.Metrics {
		mi := metrics[m]
		res.Columns = append(res.Columns, dsl.Column{Key: m, Name: mi.Name, Unit: mi.Unit})
	}
	if len(q.PlantIDs) == 0 || len(q.Metrics) == 0 {
		return res, nil
	}
	dialect := ""
	if s.DB != nil && s.DB.Dialector != nil {
		dialect = s.DB.Dialector.Name()
	}
	dimExpr, groupExpr := sqlDimExpr(dialect, q.GroupBy, q.Granularity)
	var rows []aggRow
	querySQL := fmt.Sprintf(
		"SELECT %s AS dim_key, code, SUM(value) AS sum_v, AVG(value) AS avg_v, MAX(value) AS max_v, MIN(value) AS min_v, COUNT(*) AS cnt FROM metric_points WHERE plant_id IN ? AND code IN ? AND ts >= ? AND ts < ? GROUP BY %s",
		dimExpr, groupExpr,
	)
	if err := s.DB.Raw(querySQL, q.PlantIDs, q.Metrics, q.TimeRange.Start, q.TimeRange.End).Scan(&rows).Error; err != nil {
		return nil, err
	}
	groups := map[string]map[string]aggRow{}
	for _, r := range rows {
		if groups[r.DimKey] == nil {
			groups[r.DimKey] = map[string]aggRow{}
		}
		groups[r.DimKey][r.Code] = r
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
			if a, ok := g[m]; ok {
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
	if q.Limit > 0 && len(res.Rows) > q.Limit {
		res.Rows = res.Rows[:q.Limit]
	}
	return res, nil
}

func round(v float64) float64 { return float64(int64(v*1000+0.5)) / 1000 }

// Latest 使用窗口函数单条 SQL 批量获取各指标最新值，消除 N+1 查询；同时间戳按 id DESC 胜出。
func (s SQLStore) Latest(plantID uint, codes []string) (map[string]float64, error) {
	out := map[string]float64{}
	if len(codes) == 0 {
		return out, nil
	}
	var rows []struct {
		Code  string  `gorm:"column:code"`
		Value float64 `gorm:"column:value"`
	}
	const latestSQL = "SELECT code, value FROM (SELECT code, value, ROW_NUMBER() OVER (PARTITION BY code ORDER BY ts DESC, id DESC) AS rn FROM metric_points WHERE plant_id = ? AND code IN ?) t WHERE rn = 1"
	if err := s.DB.Raw(latestSQL, plantID, codes).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.Code] = r.Value
	}
	return out, nil
}

func (s SQLStore) Series(plantID uint, code string, start, end time.Time) ([]model.MetricPoint, error) {
	var pts []model.MetricPoint
	err := s.DB.Where("plant_id = ? AND code = ? AND ts >= ? AND ts < ?", plantID, code, start, end).Order("ts").Find(&pts).Error
	return pts, err
}

// SeriesMulti 单条 SQL 批量查询多个指标的时序点，按指标编码分组并按 ts 升序排列。
func (s SQLStore) SeriesMulti(plantID uint, codes []string, start, end time.Time) (map[string][]model.MetricPoint, error) {
	out := map[string][]model.MetricPoint{}
	if len(codes) == 0 {
		return out, nil
	}
	var pts []model.MetricPoint
	if err := s.DB.Where("plant_id = ? AND code IN ? AND ts >= ? AND ts < ?", plantID, codes, start, end).
		Order("code, ts").Find(&pts).Error; err != nil {
		return nil, err
	}
	for _, p := range pts {
		out[p.Code] = append(out[p.Code], p)
	}
	return out, nil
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
