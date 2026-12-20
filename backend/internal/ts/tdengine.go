package ts

// TDengineStore 走 REST（POST /rest/sql），不引入新的 Go 依赖。
// 超级表与调研 6.5 节一致。库 sw 只有一个 KEEP，取厂级指标的保留天数；
// 监测秒级和设备读数的更短天数是策略常量，状态接口会说明这一点。

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"swplatform/internal/dsl"
	"swplatform/internal/model"

	"gorm.io/gorm"
)

const (
	// RetainMetricsDays 厂级指标保留天数。单库 sw 的 KEEP 取最大值 RetainMetricsDays=3650，
	// 短周期保留（监测秒级、设备读数）需后续按库拆分或定时清理。
	RetainMetricsDays = 3650
	// RetainMonitorDays 监测秒级点的策略保留天数。单库 sw 不能按超级表拆 KEEP，
	// 实际 KEEP 取最大值 RetainMetricsDays=3650，短周期保留需后续按库拆分或定时清理。
	RetainMonitorDays = 90
	// RetainDeviceDays 设备读数的策略保留天数。单库 sw 不能按超级表拆 KEEP，
	// 实际 KEEP 取最大值 RetainMetricsDays=3650，短周期保留需后续按库拆分或定时清理。
	RetainDeviceDays = 365
)

// Retention 一种点的保留说明。
type Retention struct {
	Kind string `json:"kind"`
	Days int    `json:"days"`
	Text string `json:"text"`
}

// Retentions 按点类型返回保留策略。天数来自上面的常量。
// 说明：当前单库 sw 的 KEEP 取最大值 RetainMetricsDays=3650，短周期保留需后续按库拆分或定时清理。
func Retentions() []Retention {
	return []Retention{
		{Kind: "metrics", Days: RetainMetricsDays, Text: "厂级小时指标。库 sw 的 KEEP 用这个天数。"},
		{Kind: "monitor", Days: RetainMonitorDays, Text: "监测秒级点的策略保留天数。与指标同库，实际 KEEP 取最长；秒级点不另写进 MySQL。"},
		{Kind: "device", Days: RetainDeviceDays, Text: "设备读数的策略保留天数。与指标同库，实际 KEEP 取最长。"},
	}
}

// Runtime 进程内的时序后端选择结果。最近一次 TDengine 写入也记在这里。
type Runtime struct {
	Requested string
	Active    string
	Fallback  bool
	Reason    string
	LastWrite time.Time
	WriteCost time.Duration
}

var tdRuntime struct {
	sync.RWMutex
	Runtime
}

func setRuntime(requested, active string, fallback bool, reason string) {
	tdRuntime.Lock()
	tdRuntime.Requested = requested
	tdRuntime.Active = active
	tdRuntime.Fallback = fallback
	tdRuntime.Reason = reason
	tdRuntime.Unlock()
}

func noteRuntimeWrite(at time.Time, cost time.Duration) {
	tdRuntime.Lock()
	tdRuntime.LastWrite = at
	tdRuntime.WriteCost = cost
	tdRuntime.Unlock()
}

// Snapshot 返回当前后端选择。Active 为空时调用方按 mysql 理解。
func Snapshot() Runtime {
	tdRuntime.RLock()
	defer tdRuntime.RUnlock()
	return tdRuntime.Runtime
}

// Open 按 SW_TS_BACKEND 选择存储。tdengine 连不上时记日志并回退 SQLStore，不让进程起不来。
// 口令只从环境变量读取，日志不打印口令。
func Open(db *gorm.DB) Store {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("SW_TS_BACKEND")))
	if raw == "" {
		raw = "mysql"
	}
	if raw != "tdengine" {
		fallback := false
		reason := ""
		if raw != "mysql" {
			fallback = true
			reason = "SW_TS_BACKEND 不是 mysql 或 tdengine，已回退 SQLStore"
			log.Printf("[ts] %s", reason)
		}
		setRuntime(raw, "mysql", fallback, reason)
		return SQLStore{DB: db}
	}
	st, err := NewTDengine(os.Getenv("SW_TDENGINE_URL"), os.Getenv("SW_TDENGINE_USER"), os.Getenv("SW_TDENGINE_PASSWORD"))
	if err != nil {
		log.Printf("[ts] TDengine 连不上，回退 SQLStore: %v", err)
		setRuntime("tdengine", "mysql", true, "TDengine 连不上，已回退 SQLStore")
		return SQLStore{DB: db}
	}
	setRuntime("tdengine", "tdengine", false, "")
	return st
}

// TDengineStore 实现 Store 和 Writer。
type TDengineStore struct {
	base   string
	user   string
	pass   string
	client *http.Client
}

var (
	_ Store  = (*TDengineStore)(nil)
	_ Writer = (*TDengineStore)(nil)
)

// NewTDengine 连上 REST 并幂等建库建表。失败时返回错误，由 Open 回退。
func NewTDengine(base, user, pass string) (*TDengineStore, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return nil, errors.New("TDengine 地址为空")
	}
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	s := &TDengineStore{
		base: base,
		user: user,
		pass: pass,
		client: &http.Client{
			Timeout: 3 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	if err := s.ensureSchema(); err != nil {
		return nil, err
	}
	return s, nil
}

func schemaSQL() []string {
	return []string{
		fmt.Sprintf("CREATE DATABASE IF NOT EXISTS sw KEEP %d DURATION 10 BUFFER 256", RetainMetricsDays),
		"CREATE STABLE IF NOT EXISTS sw.metrics (ts TIMESTAMP, val DOUBLE, q TINYINT) TAGS (plant_id INT, code NCHAR(64))",
		"CREATE STABLE IF NOT EXISTS sw.monitor_readings (ts TIMESTAMP, val DOUBLE, q TINYINT) TAGS (point_id INT, plant_id INT, kind NCHAR(16))",
		"CREATE STABLE IF NOT EXISTS sw.device_readings (ts TIMESTAMP, val DOUBLE, q TINYINT) TAGS (device_id INT, plant_id INT, code NCHAR(32))",
	}
}

func (s *TDengineStore) ensureSchema() error {
	for _, q := range schemaSQL() {
		if _, err := s.exec(q); err != nil {
			return err
		}
	}
	return nil
}

func (s *TDengineStore) exec(sql string) ([][]any, error) {
	req, err := http.NewRequest(http.MethodPost, s.base+"/rest/sql", strings.NewReader(sql))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "text/plain")
	if s.user != "" || s.pass != "" {
		req.SetBasicAuth(s.user, s.pass)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("tdengine http %d", resp.StatusCode)
	}
	var out struct {
		Code int     `json:"code"`
		Desc string  `json:"desc"`
		Data [][]any `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, errors.New("tdengine 响应无法解析")
	}
	if out.Code != 0 {
		if out.Desc == "" {
			return nil, fmt.Errorf("tdengine code %d", out.Code)
		}
		return nil, fmt.Errorf("tdengine code %d: %s", out.Code, out.Desc)
	}
	return out.Data, nil
}

func (s *TDengineStore) Latest(plantID uint, codes []string) (map[string]float64, error) {
	out := map[string]float64{}
	for _, c := range codes {
		code, ok := tdIdent(c)
		if !ok {
			continue
		}
		q := fmt.Sprintf("SELECT ts, val FROM sw.metrics WHERE plant_id=%d AND code='%s' ORDER BY ts DESC LIMIT 1", plantID, code)
		rows, err := s.exec(q)
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 || len(rows[0]) < 2 {
			continue
		}
		if v, ok := tdFloat(rows[0][1]); ok {
			out[c] = v
		}
	}
	return out, nil
}

func (s *TDengineStore) Series(plantID uint, code string, start, end time.Time) ([]model.MetricPoint, error) {
	id, ok := tdIdent(code)
	if !ok {
		return nil, errors.New("非法指标编码")
	}
	q := fmt.Sprintf("SELECT ts, val FROM sw.metrics WHERE plant_id=%d AND code='%s' AND ts >= '%s' AND ts < '%s' ORDER BY ts LIMIT 2000",
		plantID, id, tdTime(start), tdTime(end))
	rows, err := s.exec(q)
	if err != nil {
		return nil, err
	}
	var pts []model.MetricPoint
	for _, row := range rows {
		if len(row) < 2 {
			continue
		}
		ts, okT := tdParseTime(row[0])
		val, okV := tdFloat(row[1])
		if !okT || !okV {
			continue
		}
		pts = append(pts, model.MetricPoint{PlantID: plantID, Code: code, TS: ts, Value: val})
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i].TS.Before(pts[j].TS) })
	return pts, nil
}

func (s *TDengineStore) Execute(q dsl.Query, metrics map[string]dsl.MetricInfo, names map[uint]string) (*dsl.Result, error) {
	res := &dsl.Result{Query: q}
	dimName := map[string]string{"plant": "厂站", "time": "时间", "none": "范围"}[q.GroupBy]
	if dimName == "" {
		dimName = "范围"
	}
	res.Columns = append(res.Columns, dsl.Column{Key: "dim", Name: dimName})
	for _, m := range q.Metrics {
		mi := metrics[m]
		res.Columns = append(res.Columns, dsl.Column{Key: m, Name: mi.Name, Unit: mi.Unit})
	}
	if len(q.PlantIDs) == 0 || len(q.Metrics) == 0 {
		return res, nil
	}
	in := tdIn(q.PlantIDs)
	type row struct {
		dim    string
		pid    uint
		hasPID bool
		vals   map[string]float64
	}
	rows := map[string]*row{}
	var order []string
	for _, m := range q.Metrics {
		code, ok := tdIdent(m)
		if !ok {
			return nil, errors.New("非法指标编码")
		}
		agg := q.Agg
		if agg == "" {
			agg = metrics[m].Agg
		}
		fn := map[string]string{"sum": "SUM", "max": "MAX", "min": "MIN"}[agg]
		if fn == "" {
			fn = "AVG"
		}
		var sql string
		switch q.GroupBy {
		case "plant":
			sql = fmt.Sprintf("SELECT plant_id, %s(val) FROM sw.metrics WHERE code='%s' AND plant_id IN (%s) AND ts >= '%s' AND ts < '%s' GROUP BY plant_id",
				fn, code, in, tdTime(q.TimeRange.Start), tdTime(q.TimeRange.End))
		case "time":
			iv := map[string]string{"hour": "1h", "month": "1n"}[q.Granularity]
			if iv == "" {
				iv = "1d"
			}
			sql = fmt.Sprintf("SELECT _wstart, %s(val) FROM sw.metrics WHERE code='%s' AND plant_id IN (%s) AND ts >= '%s' AND ts < '%s' INTERVAL(%s)",
				fn, code, in, tdTime(q.TimeRange.Start), tdTime(q.TimeRange.End), iv)
		default:
			sql = fmt.Sprintf("SELECT %s(val) FROM sw.metrics WHERE code='%s' AND plant_id IN (%s) AND ts >= '%s' AND ts < '%s'",
				fn, code, in, tdTime(q.TimeRange.Start), tdTime(q.TimeRange.End))
		}
		data, err := s.exec(sql)
		if err != nil {
			return nil, err
		}
		gran := q.Granularity
		if gran == "" {
			gran = "day"
		}
		for _, rec := range data {
			key := "all"
			var pid uint
			var hasPID bool
			var val float64
			var okV bool
			switch q.GroupBy {
			case "plant":
				if len(rec) < 2 {
					continue
				}
				pid, hasPID = tdUint(rec[0])
				key = strconv.FormatUint(uint64(pid), 10)
				val, okV = tdFloat(rec[1])
			case "time":
				if len(rec) < 2 {
					continue
				}
				if ts, okT := tdParseTime(rec[0]); okT {
					key = bucket(ts, gran)
				} else {
					key = fmt.Sprint(rec[0])
				}
				val, okV = tdFloat(rec[1])
			default:
				if len(rec) < 1 {
					continue
				}
				val, okV = tdFloat(rec[0])
			}
			if !okV {
				continue
			}
			r := rows[key]
			if r == nil {
				r = &row{dim: key, pid: pid, hasPID: hasPID, vals: map[string]float64{}}
				rows[key] = r
				order = append(order, key)
			}
			r.vals[m] = round(val)
		}
	}
	for _, key := range order {
		r := rows[key]
		item := map[string]any{"dim": r.dim}
		if q.GroupBy == "plant" {
			name := ""
			if names != nil {
				name = names[r.pid]
			}
			if name == "" {
				name = r.dim
			}
			item["dim"] = name
			item["plantId"] = r.pid
		}
		if q.GroupBy == "none" || q.GroupBy == "" {
			item["dim"] = "合计"
		}
		for _, m := range q.Metrics {
			if v, ok := r.vals[m]; ok {
				item[m] = v
			}
		}
		res.Rows = append(res.Rows, item)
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

// WritePoints 把监测、设备和厂级点额外写入超级表。空切片直接返回。
func (s *TDengineStore) WritePoints(points []Point) error {
	if len(points) == 0 {
		return nil
	}
	start := time.Now()
	var b strings.Builder
	n := 0
	wrote := false
	flush := func() error {
		if n == 0 {
			return nil
		}
		if _, err := s.exec(b.String()); err != nil {
			return err
		}
		wrote = true
		b.Reset()
		n = 0
		return nil
	}
	for _, p := range points {
		stmt, ok := tdInsert(p)
		if !ok {
			continue
		}
		if n == 0 {
			b.WriteString("INSERT INTO ")
		} else {
			b.WriteByte(' ')
		}
		b.WriteString(stmt)
		n++
		if n >= 40 {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := flush(); err != nil {
		return err
	}
	if wrote {
		noteRuntimeWrite(time.Now(), time.Since(start))
	}
	return nil
}

func tdInsert(p Point) (string, bool) {
	ts := tdTime(p.TS)
	val := strconv.FormatFloat(p.Value, 'f', -1, 64)
	q := int(p.Q)
	switch p.Kind {
	case "monitor":
		if p.PointID == 0 || p.PlantID == 0 {
			return "", false
		}
		kind := tdTag(p.Code, 16)
		return fmt.Sprintf("sw.p_%d USING sw.monitor_readings TAGS(%d,%d,'%s') VALUES ('%s',%s,%d)", p.PointID, p.PointID, p.PlantID, kind, ts, val, q), true
	case "device":
		code, ok := tdIdent(p.Code)
		if !ok || p.DeviceID == 0 || p.PlantID == 0 {
			return "", false
		}
		return fmt.Sprintf("sw.d_%d_%s USING sw.device_readings TAGS(%d,%d,'%s') VALUES ('%s',%s,%d)", p.DeviceID, code, p.DeviceID, p.PlantID, code, ts, val, q), true
	default:
		code, ok := tdIdent(p.Code)
		if !ok || p.PlantID == 0 {
			return "", false
		}
		return fmt.Sprintf("sw.m_%d_%s USING sw.metrics TAGS(%d,'%s') VALUES ('%s',%s,%d)", p.PlantID, code, p.PlantID, code, ts, val, q), true
	}
}

func tdIdent(s string) (string, bool) {
	if s == "" || len(s) > 64 {
		return "", false
	}
	for i, r := range s {
		ok := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && r >= '0' && r <= '9')
		if !ok {
			return "", false
		}
	}
	return s, true
}

func tdTag(s string, n int) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
		if b.Len() >= n {
			break
		}
	}
	if b.Len() == 0 {
		return "pt"
	}
	return b.String()
}

func tdIn(ids []uint) string {
	var b strings.Builder
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatUint(uint64(id), 10))
	}
	return b.String()
}

func tdTime(t time.Time) string {
	if t.IsZero() {
		t = time.Unix(0, 0).UTC()
	}
	return t.Format("2006-01-02 15:04:05.000")
}

func tdFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func tdUint(v any) (uint, bool) {
	f, ok := tdFloat(v)
	if !ok || f < 0 {
		return 0, false
	}
	return uint(f), true
}

func tdParseTime(v any) (time.Time, bool) {
	switch n := v.(type) {
	case float64:
		if n > 1e12 {
			return time.UnixMilli(int64(n)), true
		}
		if n > 1e9 {
			return time.Unix(int64(n), 0), true
		}
	case string:
		layouts := []string{"2006-01-02 15:04:05.000", "2006-01-02 15:04:05", time.RFC3339Nano, time.RFC3339}
		for _, layout := range layouts {
			if t, err := time.ParseInLocation(layout, n, time.Local); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}
