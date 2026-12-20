package ts

import (
	"fmt"
	"math"
	"testing"
	"time"

	"swplatform/internal/dsl"
	"swplatform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openTestSQLStore(t *testing.T) (SQLStore, *gorm.DB) {
	t.Helper()
	dsn := fmt.Sprintf("file:ts_%s?mode=memory&cache=shared", t.Name())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("打开内存 SQLite 失败: %v", err)
	}
	if err := db.AutoMigrate(&model.MetricPoint{}); err != nil {
		t.Fatalf("迁移 MetricPoint 失败: %v", err)
	}
	return SQLStore{DB: db}, db
}

func assertFloatEq(t *testing.T, got any, want float64, label string) {
	t.Helper()
	v, ok := got.(float64)
	if !ok {
		t.Fatalf("%s 期望 float64(%v)，实际 %T(%v)", label, want, got, got)
	}
	if math.Abs(v-want) > 1e-6 {
		t.Fatalf("%s 期望 %v，实际 %v", label, want, v)
	}
}

func TestSQLDimExprWhitelist(t *testing.T) {
	cases := []struct {
		dialect     string
		groupBy     string
		granularity string
		wantDim     string
		wantGroup   string
	}{
		{"mysql", "time", "hour", "DATE_FORMAT(ts, '%Y-%m-%d %H:00')", "DATE_FORMAT(ts, '%Y-%m-%d %H:00'), code"},
		{"mysql", "time", "month", "DATE_FORMAT(ts, '%Y-%m')", "DATE_FORMAT(ts, '%Y-%m'), code"},
		{"mysql", "time", "day", "DATE_FORMAT(ts, '%Y-%m-%d')", "DATE_FORMAT(ts, '%Y-%m-%d'), code"},
		{"mysql", "time", "evil; DROP TABLE metric_points;--", "DATE_FORMAT(ts, '%Y-%m-%d')", "DATE_FORMAT(ts, '%Y-%m-%d'), code"},
		{"sqlite", "time", "hour", "substr(ts, 1, 13) || ':00'", "substr(ts, 1, 13) || ':00', code"},
		{"sqlite", "time", "month", "substr(ts, 1, 7)", "substr(ts, 1, 7), code"},
		{"sqlite", "time", "day", "substr(ts, 1, 10)", "substr(ts, 1, 10), code"},
		{"sqlite", "time", "", "substr(ts, 1, 10)", "substr(ts, 1, 10), code"},
		{"mysql", "plant", "", "plant_id", "plant_id, code"},
		{"sqlite", "plant", "", "plant_id", "plant_id, code"},
		{"mysql", "none", "", "'all'", "code"},
		{"sqlite", "none", "", "'all'", "code"},
		{"sqlite", "unknown", "", "'all'", "code"},
	}
	for _, tc := range cases {
		dim, grp := sqlDimExpr(tc.dialect, tc.groupBy, tc.granularity)
		if dim != tc.wantDim || grp != tc.wantGroup {
			t.Fatalf("sqlDimExpr(%q,%q,%q) = (%q,%q)，期望 (%q,%q)",
				tc.dialect, tc.groupBy, tc.granularity, dim, grp, tc.wantDim, tc.wantGroup)
		}
	}
}

func TestSQLStoreExecuteTimeBucketsTimezone(t *testing.T) {
	shanghai := time.FixedZone("CST", 8*3600)
	zones := []struct {
		name string
		loc  *time.Location
	}{
		{"UTC", time.UTC},
		{"AsiaShanghai", shanghai},
	}
	for _, z := range zones {
		t.Run(z.name, func(t *testing.T) {
			st, db := openTestSQLStore(t)
			t1 := time.Date(2026, 12, 10, 1, 15, 0, 0, z.loc)
			t2 := time.Date(2026, 12, 10, 1, 45, 0, 0, z.loc)
			t3 := time.Date(2026, 12, 10, 2, 10, 0, 0, z.loc)
			t4 := time.Date(2026, 12, 11, 0, 5, 0, 0, z.loc)
			t5 := time.Date(2027, 1, 2, 3, 0, 0, 0, z.loc)
			pts := []model.MetricPoint{
				{PlantID: 1, Code: "inflow", TS: t1, Value: 10},
				{PlantID: 1, Code: "inflow", TS: t2, Value: 20},
				{PlantID: 1, Code: "inflow", TS: t3, Value: 30},
				{PlantID: 1, Code: "inflow", TS: t4, Value: 40},
				{PlantID: 1, Code: "inflow", TS: t5, Value: 50},
			}
			if err := db.Create(&pts).Error; err != nil {
				t.Fatalf("写入测试数据失败: %v", err)
			}
			start := time.Date(2026, 12, 1, 0, 0, 0, 0, z.loc)
			end := time.Date(2027, 2, 1, 0, 0, 0, 0, z.loc)
			meta := map[string]dsl.MetricInfo{
				"inflow": {Code: "inflow", Name: "进水量", Unit: "m3", Agg: "sum"},
			}

			// 校验 hour/day/month 分桶结果与原 bucket(p.TS, g) 逐字符一致
			checkGran := func(gran string, wantDims []string, wantVals []float64) {
				res, err := st.Execute(dsl.Query{
					Metrics:     []string{"inflow"},
					PlantIDs:    []uint{1},
					GroupBy:     "time",
					Granularity: gran,
					TimeRange:   dsl.TimeRange{Start: start, End: end},
					Limit:       50,
				}, meta, map[uint]string{1: "一厂"})
				if err != nil {
					t.Fatalf("Execute(%s) 失败: %v", gran, err)
				}
				if len(res.Rows) != len(wantDims) {
					t.Fatalf("gran=%s 行数期望 %d，实际 %d: %+v", gran, len(wantDims), len(res.Rows), res.Rows)
				}
				for i, wd := range wantDims {
					if res.Rows[i]["dim"] != wd {
						t.Fatalf("gran=%s row[%d].dim 期望 %q，实际 %q", gran, i, wd, res.Rows[i]["dim"])
					}
					assertFloatEq(t, res.Rows[i]["inflow"], wantVals[i], fmt.Sprintf("gran=%s row[%d]", gran, i))
				}
			}

			checkGran("hour",
				[]string{bucket(t1, "hour"), bucket(t3, "hour"), bucket(t4, "hour"), bucket(t5, "hour")},
				[]float64{30, 30, 40, 50},
			)
			checkGran("day",
				[]string{bucket(t1, "day"), bucket(t4, "day"), bucket(t5, "day")},
				[]float64{60, 40, 50},
			)
			checkGran("month",
				[]string{bucket(t1, "month"), bucket(t5, "month")},
				[]float64{100, 50},
			)
		})
	}
}

func TestSQLStoreExecuteAggOrderLimitAndEmpty(t *testing.T) {
	st, db := openTestSQLStore(t)
	start := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	pts := []model.MetricPoint{
		{PlantID: 1, Code: "inflow", TS: start.Add(1 * time.Hour), Value: 10},
		{PlantID: 1, Code: "inflow", TS: start.Add(2 * time.Hour), Value: 20},
		{PlantID: 2, Code: "inflow", TS: start.Add(1 * time.Hour), Value: 50},
		{PlantID: 2, Code: "inflow", TS: start.Add(2 * time.Hour), Value: 70},
		{PlantID: 3, Code: "inflow", TS: start.Add(1 * time.Hour), Value: 5},
		{PlantID: 1, Code: "cod_out", TS: start.Add(1 * time.Hour), Value: 12.3456},
		{PlantID: 1, Code: "cod_out", TS: start.Add(2 * time.Hour), Value: 18.6544},
		// 边界外点不应计入 [start, end)
		{PlantID: 1, Code: "inflow", TS: end, Value: 999},
		{PlantID: 1, Code: "inflow", TS: start.Add(-time.Second), Value: 888},
	}
	if err := db.Create(&pts).Error; err != nil {
		t.Fatalf("写入测试数据失败: %v", err)
	}
	meta := map[string]dsl.MetricInfo{
		"inflow":  {Code: "inflow", Name: "进水量", Unit: "m3", Agg: "sum"},
		"cod_out": {Code: "cod_out", Name: "出水COD", Unit: "mg/L", Agg: "avg"},
	}
	names := map[uint]string{1: "一厂", 2: "二厂", 3: "三厂"}

	// 空 PlantIDs / 空 Metrics 直接返回空结果，不触发非法 IN () SQL
	emptyRes, err := st.Execute(dsl.Query{
		Metrics:   []string{"inflow"},
		PlantIDs:  nil,
		GroupBy:   "plant",
		TimeRange: dsl.TimeRange{Start: start, End: end},
	}, meta, names)
	if err != nil {
		t.Fatalf("空 PlantIDs 应不报错: %v", err)
	}
	if len(emptyRes.Rows) != 0 || len(emptyRes.Columns) != 2 {
		t.Fatalf("空 PlantIDs 返回异常: %+v", emptyRes)
	}
	emptyRes2, err := st.Execute(dsl.Query{
		Metrics:   nil,
		PlantIDs:  []uint{1},
		GroupBy:   "none",
		TimeRange: dsl.TimeRange{Start: start, End: end},
	}, meta, names)
	if err != nil {
		t.Fatalf("空 Metrics 应不报错: %v", err)
	}
	if len(emptyRes2.Rows) != 0 || len(emptyRes2.Columns) != 1 {
		t.Fatalf("空 Metrics 返回异常: %+v", emptyRes2)
	}

	// GroupBy=none 使用默认指标聚合（inflow=sum, cod_out=avg）
	noneRes, err := st.Execute(dsl.Query{
		Metrics:   []string{"inflow", "cod_out"},
		PlantIDs:  []uint{1, 2, 3},
		GroupBy:   "none",
		TimeRange: dsl.TimeRange{Start: start, End: end},
	}, meta, names)
	if err != nil {
		t.Fatalf("Execute(none) 失败: %v", err)
	}
	if len(noneRes.Rows) != 1 || noneRes.Rows[0]["dim"] != "合计" {
		t.Fatalf("none 结果异常: %+v", noneRes.Rows)
	}
	assertFloatEq(t, noneRes.Rows[0]["inflow"], 155, "none.inflow.sum")
	assertFloatEq(t, noneRes.Rows[0]["cod_out"], 15.5, "none.cod_out.avg")

	// 覆盖聚合 sum / avg / max / min
	for _, tc := range []struct {
		agg  string
		want float64
	}{
		{"sum", 155},
		{"avg", 31},
		{"max", 70},
		{"min", 5},
	} {
		r, err := st.Execute(dsl.Query{
			Metrics:   []string{"inflow"},
			Agg:       tc.agg,
			PlantIDs:  []uint{1, 2, 3},
			GroupBy:   "none",
			TimeRange: dsl.TimeRange{Start: start, End: end},
		}, meta, names)
		if err != nil {
			t.Fatalf("agg=%s 失败: %v", tc.agg, err)
		}
		assertFloatEq(t, r.Rows[0]["inflow"], tc.want, "agg."+tc.agg)
	}

	// GroupBy=plant + Order Desc + Limit 截断
	rankRes, err := st.Execute(dsl.Query{
		Metrics:   []string{"inflow"},
		PlantIDs:  []uint{1, 2, 3},
		GroupBy:   "plant",
		TimeRange: dsl.TimeRange{Start: start, End: end},
		Order:     &dsl.Order{By: "inflow", Desc: true},
		Limit:     2,
	}, meta, names)
	if err != nil {
		t.Fatalf("Execute(plant, desc, limit) 失败: %v", err)
	}
	if len(rankRes.Rows) != 2 {
		t.Fatalf("Limit=2 期望 2 行，实际 %d", len(rankRes.Rows))
	}
	if rankRes.Rows[0]["dim"] != "二厂" || rankRes.Rows[0]["plantId"] != uint(2) {
		t.Fatalf("排名第 1 行异常: %+v", rankRes.Rows[0])
	}
	assertFloatEq(t, rankRes.Rows[0]["inflow"], 120, "rank0.inflow")
	if rankRes.Rows[1]["dim"] != "一厂" || rankRes.Rows[1]["plantId"] != uint(1) {
		t.Fatalf("排名第 2 行异常: %+v", rankRes.Rows[1])
	}
	assertFloatEq(t, rankRes.Rows[1]["inflow"], 30, "rank1.inflow")

	// Order Asc + Limit=0 不截断
	ascRes, err := st.Execute(dsl.Query{
		Metrics:   []string{"inflow"},
		PlantIDs:  []uint{1, 2, 3},
		GroupBy:   "plant",
		TimeRange: dsl.TimeRange{Start: start, End: end},
		Order:     &dsl.Order{By: "inflow", Desc: false},
		Limit:     0,
	}, meta, names)
	if err != nil {
		t.Fatalf("Execute(plant, asc, limit=0) 失败: %v", err)
	}
	if len(ascRes.Rows) != 3 || ascRes.Rows[0]["dim"] != "三厂" || ascRes.Rows[2]["dim"] != "二厂" {
		t.Fatalf("升序或 Limit=0 结果异常: %+v", ascRes.Rows)
	}
}

func TestSQLStoreLatestBatch(t *testing.T) {
	st, db := openTestSQLStore(t)

	// 空 codes 直接返回空 map
	empty, err := st.Latest(1, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("空 codes Latest=(%v,%v)", empty, err)
	}

	base := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	pts := []model.MetricPoint{
		{ID: 1, PlantID: 1, Code: "inflow", TS: base, Value: 100},
		{ID: 2, PlantID: 1, Code: "inflow", TS: base.Add(time.Hour), Value: 110},
		// 同时间戳，id 更大者胜出
		{ID: 5, PlantID: 1, Code: "inflow", TS: base.Add(time.Hour), Value: 115},
		// 不同指标最新时间不同
		{ID: 3, PlantID: 1, Code: "cod_out", TS: base.Add(30 * time.Minute), Value: 22.5},
		{ID: 4, PlantID: 1, Code: "cod_out", TS: base, Value: 30},
		// 其他厂站与未请求指标不应出现
		{ID: 6, PlantID: 2, Code: "inflow", TS: base.Add(5 * time.Hour), Value: 999},
		{ID: 7, PlantID: 1, Code: "nh3_out", TS: base.Add(5 * time.Hour), Value: 1.2},
	}
	if err := db.Create(&pts).Error; err != nil {
		t.Fatalf("写入测试数据失败: %v", err)
	}

	got, err := st.Latest(1, []string{"inflow", "cod_out", "missing"})
	if err != nil {
		t.Fatalf("Latest 失败: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("Latest 条数期望 2，实际 %v", got)
	}
	if got["inflow"] != 115 {
		t.Fatalf("inflow 同时间戳应取 id 更大者 115，实际 %v", got["inflow"])
	}
	if got["cod_out"] != 22.5 {
		t.Fatalf("cod_out 应取最新 22.5，实际 %v", got["cod_out"])
	}
}

func TestSQLStoreSeriesMulti(t *testing.T) {
	st, db := openTestSQLStore(t)

	// 接口断言：SQLStore 实现 Store 和 MultiSeriesStore，且 Store 签名未被破坏
	var s Store = st
	ms, ok := s.(MultiSeriesStore)
	if !ok {
		t.Fatal("SQLStore 应实现 MultiSeriesStore")
	}

	empty, err := ms.SeriesMulti(1, nil, time.Time{}, time.Time{})
	if err != nil || len(empty) != 0 {
		t.Fatalf("空 codes SeriesMulti=(%v,%v)", empty, err)
	}

	start := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 10, 4, 0, 0, 0, time.UTC)
	pts := []model.MetricPoint{
		{PlantID: 1, Code: "inflow", TS: start.Add(2 * time.Hour), Value: 2},
		{PlantID: 1, Code: "inflow", TS: start.Add(1 * time.Hour), Value: 1},
		{PlantID: 1, Code: "cod_out", TS: start.Add(3 * time.Hour), Value: 30},
		{PlantID: 1, Code: "cod_out", TS: start, Value: 10},
		// 边界外及其他厂站/指标
		{PlantID: 1, Code: "cod_out", TS: end, Value: 40},
		{PlantID: 2, Code: "inflow", TS: start.Add(1 * time.Hour), Value: 99},
		{PlantID: 1, Code: "tn_out", TS: start.Add(1 * time.Hour), Value: 8},
	}
	if err := db.Create(&pts).Error; err != nil {
		t.Fatalf("写入测试数据失败: %v", err)
	}

	got, err := ms.SeriesMulti(1, []string{"inflow", "cod_out", "missing"}, start, end)
	if err != nil {
		t.Fatalf("SeriesMulti 失败: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("SeriesMulti 分组数期望 2，实际 %d: %+v", len(got), got)
	}
	inflow := got["inflow"]
	if len(inflow) != 2 || inflow[0].Value != 1 || inflow[1].Value != 2 {
		t.Fatalf("inflow 应按 ts 升序排列，实际 %+v", inflow)
	}
	cod := got["cod_out"]
	if len(cod) != 2 || cod[0].Value != 10 || cod[1].Value != 30 {
		t.Fatalf("cod_out 应遵循 [start,end) 且按 ts 升序，实际 %+v", cod)
	}
}
