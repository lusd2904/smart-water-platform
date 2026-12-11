package ts

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"swplatform/internal/dsl"
)

func TestTDengineRESTAndFallback(t *testing.T) {
	var mu sync.Mutex
	var sqls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/sql" {
			http.NotFound(w, r)
			return
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "root" || pass != "unit" {
			mu.Lock()
			sqls = append(sqls, "AUTH-MISMATCH")
			mu.Unlock()
		}
		body, _ := io.ReadAll(r.Body)
		q := string(body)
		mu.Lock()
		sqls = append(sqls, q)
		mu.Unlock()
		up := strings.ToUpper(q)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(up, "CREATE"):
			_, _ = w.Write([]byte(`{"code":0,"column_meta":[],"data":[],"rows":0}`))
		case strings.Contains(up, "INSERT"):
			_, _ = w.Write([]byte(`{"code":0,"rows":1}`))
		case strings.Contains(up, "AVG(") || strings.Contains(up, "SUM(") || strings.Contains(up, "MAX(") || strings.Contains(up, "MIN(") || strings.Contains(up, "INTERVAL("):
			_, _ = w.Write([]byte(`{"code":0,"column_meta":[["val","DOUBLE",8]],"data":[[9.5]],"rows":1}`))
		case strings.Contains(up, "ORDER BY TS DESC"):
			_, _ = w.Write([]byte(`{"code":0,"column_meta":[["ts","TIMESTAMP",8],["val","DOUBLE",8]],"data":[["2026-12-11 00:00:00.000",3.5]],"rows":1}`))
		default:
			_, _ = w.Write([]byte(`{"code":0,"column_meta":[["ts","TIMESTAMP",8],["val","DOUBLE",8]],"data":[["2026-12-10 01:00:00.000",1],["2026-12-10 02:00:00.000",2]],"rows":2}`))
		}
	}))
	defer srv.Close()

	st, err := NewTDengine(srv.URL, "root", "unit")
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	joined := strings.Join(sqls, "\n")
	mu.Unlock()
	for _, want := range []string{
		"CREATE DATABASE IF NOT EXISTS sw KEEP 3650",
		"CREATE STABLE IF NOT EXISTS sw.metrics (ts TIMESTAMP, val DOUBLE, q TINYINT) TAGS (plant_id INT, code NCHAR(64))",
		"CREATE STABLE IF NOT EXISTS sw.monitor_readings",
		"CREATE STABLE IF NOT EXISTS sw.device_readings",
		"plant_id INT, kind NCHAR(16)",
		"device_id INT, plant_id INT, code NCHAR(32)",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("建表 SQL 缺少 %s\n%s", want, joined)
		}
	}

	latest, err := st.Latest(1, []string{"inflow"})
	if err != nil {
		t.Fatal(err)
	}
	if latest["inflow"] != 3.5 {
		t.Fatalf("Latest=%v", latest)
	}
	start := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	pts, err := st.Series(1, "inflow", start, end)
	if err != nil {
		t.Fatal(err)
	}
	if len(pts) != 2 || pts[0].Value != 1 || pts[1].Value != 2 {
		t.Fatalf("Series=%+v", pts)
	}
	res, err := st.Execute(dsl.Query{
		Metrics:   []string{"cod_out"},
		Agg:       "avg",
		PlantIDs:  []uint{1},
		GroupBy:   "none",
		TimeRange: dsl.TimeRange{Start: start, End: end},
		Limit:     10,
	}, map[string]dsl.MetricInfo{"cod_out": {Code: "cod_out", Name: "出水COD", Unit: "mg/L", Agg: "avg"}}, map[uint]string{1: "一厂"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 1 || res.Rows[0]["cod_out"] != 9.5 || res.Rows[0]["dim"] != "合计" {
		t.Fatalf("Execute=%v", res.Rows)
	}
	mu.Lock()
	joined = strings.Join(sqls, "\n")
	mu.Unlock()
	if !strings.Contains(joined, "AVG(val)") || !strings.Contains(joined, "code='cod_out'") {
		t.Fatal("聚合 SQL 未发出")
	}
	err = st.WritePoints([]Point{
		{Kind: "metric", PlantID: 1, Code: "cod_out", TS: start, Value: 1.25},
		{Kind: "monitor", PlantID: 1, PointID: 7, Code: "level", TS: start, Value: 2.5, Q: 0},
		{Kind: "device", PlantID: 1, DeviceID: 9, Code: "vib_de", TS: start, Value: 4.5, Q: 0},
		{Kind: "metric", PlantID: 1, Code: "bad-code", TS: start, Value: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	joined = strings.Join(sqls, "\n")
	mu.Unlock()
	for _, want := range []string{"INSERT INTO", "cod_out", "1.25", "sw.monitor_readings", "sw.device_readings", "sw.p_7", "sw.d_9_vib_de"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("写入 SQL 缺少 %s", want)
		}
	}
	if strings.Contains(joined, "bad-code") {
		t.Fatal("非法编码不应写入")
	}
	if strings.Contains(joined, "AUTH-MISMATCH") {
		t.Fatal("basic auth mismatch")
	}
	if Snapshot().LastWrite.IsZero() {
		t.Fatal("写入后应记下时间")
	}

	var store Store = SQLStore{}
	if _, ok := store.(Writer); ok {
		t.Fatal("SQLStore 不应实现 Writer")
	}

	t.Setenv("SW_TS_BACKEND", "")
	if _, ok := Open(nil).(SQLStore); !ok {
		t.Fatal("默认应是 SQLStore")
	}
	if snap := Snapshot(); snap.Fallback || snap.Active != "mysql" {
		t.Fatalf("mysql 状态 %+v", snap)
	}
	t.Setenv("SW_TS_BACKEND", "tdengine")
	t.Setenv("SW_TDENGINE_URL", "http://127.0.0.1:1")
	t.Setenv("SW_TDENGINE_USER", "root")
	t.Setenv("SW_TDENGINE_PASSWORD", "unit")
	if _, ok := Open(nil).(SQLStore); !ok {
		t.Fatal("连不上时应回退 SQLStore")
	}
	snap := Snapshot()
	if !snap.Fallback || snap.Active != "mysql" || snap.Requested != "tdengine" {
		t.Fatalf("回退状态 %+v", snap)
	}
}
