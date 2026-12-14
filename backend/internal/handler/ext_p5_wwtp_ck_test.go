package handler

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"swplatform/internal/dsl"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// 不向时序表写测试点；只为 DSL 返回权限内的聚合结果。
type p5aTestStore struct{ ts.Store }

func (p5aTestStore) Execute(q dsl.Query, _ map[string]dsl.MetricInfo, _ map[uint]string) (*dsl.Result, error) {
	r := &dsl.Result{Query: q}
	for _, id := range q.PlantIDs {
		r.Rows = append(r.Rows, map[string]any{"plantId": id, "inflow": 10000., "power": 3000., "sludge": 7., "pv_gen": float64(id) * 100, "pac": 210., "carbon": 130., "cod_in": 260., "cod_out": 20., "nh3_in": 21., "nh3_out": 1., "tn_out": 10., "tp_out": .1})
	}
	return r, nil
}

func p5aTestDB(t *testing.T) *H {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	if err = db.AutoMigrate(&SwMigration{}, &CkSettlementRule{}, &BizAssessScore{}, &WwtpPermitLimit{}, &model.Plant{}, &model.MetricDef{}, &CockpitProject{}, &model.Alarm{}, &model.WorkOrder{}, &WwControlLog{}, &WwStaff{}, &WwConfinedPermit{}); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"inflow", "power", "sludge", "pac", "carbon", "pv_gen", "power_blower", "power_lift", "power_dewater", "power_dose", "pam", "naclo", "cod_in", "cod_out", "nh3_in", "nh3_out", "tp_out", "tn_out"} {
		if err := db.Create(&model.MetricDef{Code: code, Agg: "sum", Limit: 50}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i, name := range []string{"甲厂", "乙厂", "金湖厂"} {
		p := model.Plant{OrgID: uint(i + 1), ShortName: name, Capacity: 10}
		if i == 2 {
			p.SludgeRoute = "THP+厌氧消化+沼气发电"
		}
		if err = db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
		for _, record := range []any{
			&CkSettlementRule{PlantID: p.ID, BasePrice: 1.4, Mode: "按达标水量"},
			&CockpitProject{PlantID: p.ID, Code: name, Name: name, Start: time.Now().AddDate(0, -2, 0), PlanEnd: time.Now()},
			&WwConfinedPermit{PlantID: p.ID, Status: "作业中", Code: name},
			&model.WorkOrder{PlantID: p.ID, Code: name, Status: "pending"},
		} {
			if err = db.Create(record).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	return &H{DB: db, TS: p5aTestStore{}}
}

func TestP5AScope(t *testing.T) {
	h := p5aTestDB(t)
	r := gin.New()
	var ids []uint
	g := r.Group("/api", func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: ids}) })
	p5aRoutes(h, g)
	for _, path := range []string{"cockpit/resources", "cockpit/settlement", "cockpit/projects", "wwtp/equipment", "wwtp/sludge", "wwtp/production", "wwtp/control", "wwtp/safety", "wwtp/shift"} {
		t.Run(path, func(t *testing.T) {
			for _, tc := range []struct {
				scope  []uint
				query  string
				status int
				want   []uint
			}{
				{nil, "?plantId=1", 200, nil},
				{[]uint{1, 3}, "", 200, []uint{1, 3}},
				{[]uint{1, 3}, "?plantId=", 200, []uint{1, 3}},
				{[]uint{1, 2, 3}, "", 200, []uint{1, 2, 3}},
				{[]uint{1, 3}, "?plantId=3", 200, []uint{3}},
				{[]uint{1, 3}, "?plantId=2", 403, nil},
				{[]uint{1}, "?plantId=none", 400, nil},
			} {
				ids = tc.scope
				w := httptest.NewRecorder()
				r.ServeHTTP(w, httptest.NewRequest("GET", "/api/p5/"+path+tc.query, nil))
				if w.Code != tc.status {
					t.Fatalf("%v %s: %d %s", ids, tc.query, w.Code, w.Body.String())
				}
				if w.Code != 200 {
					continue
				}
				var got struct {
					Data struct {
						Rows []struct {
							PlantID uint
							Diff    float64
							Pending int
							Tickets []struct{ Code string }
							Loops   []struct{ Persisted *bool }
							Assets  []any
						}
						Caliber string
					}
				}
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				if got.Data.Caliber != p5aCaliber || got.Data.Rows == nil || len(got.Data.Rows) != len(tc.want) {
					t.Fatal(w.Body.String())
				}
				for i, row := range got.Data.Rows {
					if row.PlantID != tc.want[i] {
						t.Fatal(w.Body.String())
					}
					switch path {
					case "cockpit/settlement":
						if row.Diff != 2000 {
							t.Fatal(row)
						}
					case "wwtp/shift":
						if row.Pending != 1 {
							t.Fatal(row)
						}
					case "wwtp/equipment":
						if len(row.Assets) != 2 {
							t.Fatal(row)
						}
					case "wwtp/safety":
						if len(row.Tickets) != 1 || row.Tickets[0].Code != []string{"甲厂", "乙厂", "金湖厂"}[row.PlantID-1] {
							t.Fatal(row)
						}
					case "wwtp/control":
						if len(row.Loops) != 4 {
							t.Fatal(row)
						}
						for _, l := range row.Loops {
							if l.Persisted == nil || *l.Persisted {
								t.Fatal(row)
							}
						}
					}
				}
			}
		})
	}
}

func TestP5AMigration(t *testing.T) {
	for _, pre := range []bool{false, true} {
		h := p5aTestDB(t)
		want := int64(6)
		if pre {
			if err := h.DB.AutoMigrate(&p5aInspection{}); err != nil {
				t.Fatal(err)
			}
			if err := h.DB.Create(&p5aInspection{PlantID: 1, Asset: "已有台账"}).Error; err != nil {
				t.Fatal(err)
			}
			want = 1
		}
		for range 2 {
			if err := h.p5aMigrate(); err != nil {
				t.Fatal(err)
			}
		}
		var n int64
		if err := h.DB.Model(&p5aInspection{}).Count(&n).Error; err != nil || n != want {
			t.Fatalf("台账 %d, %v", n, err)
		}
		if err := h.DB.Model(&SwMigration{}).Where("`key` = ?", p5aMigKey).Count(&n).Error; err != nil || n != 1 {
			t.Fatal(n, err)
		}
	}
}

func TestP5ABalancesAndDrafts(t *testing.T) {
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, ckCST)
	p := model.Plant{Base: model.Base{ID: 4}, SludgeRoute: "厌氧消化"}
	m := map[string]any{"power": 3033.1, "pv_gen": 230., "inflow": 10000., "sludge": 6.7}
	r := p5aResource(p, m, now)
	if !reflect.DeepEqual(r, p5aResource(p, m, now)) {
		t.Fatal("读值漂移")
	}
	var energy, mass float64
	for _, v := range r["electric"].([]float64) {
		energy += v
	}
	for _, trip := range r["trips"].([]gin.H) {
		mass += trip["weight"].(float64)
	}
	if math.Abs(energy-3033.1) > .001 || math.Abs(mass-6.7) > .001 || r["gas"].(float64) <= 0 || r["netKg"].(float64) >= r["grossKg"].(float64) {
		t.Fatal(r)
	}
	p.SludgeRoute = "板框压滤"
	m["inflow"] = 0.
	r = p5aResource(p, m, now)
	if r["gen"] != 0. || r["intensity"] != nil || r["yield"] != nil {
		t.Fatal(r)
	}
	for _, l := range p5aControl(p.ID, now) {
		s := l["suggest"].(float64)
		if s < l["lower"].(float64) || s > l["upper"].(float64) || l["persisted"] != false {
			t.Fatal(l)
		}
	}
	milestone := p5aProject(CockpitProject{Start: now.AddDate(0, 0, -100), PlanEnd: now, Progress: 70}, now)
	if milestone["rate"] != 60 || milestone["lag"] != 10 || len(milestone["files"].([]string)) != 4 {
		t.Fatal(milestone)
	}
}

func TestP5ASubmeters(t *testing.T) {
	m := map[string]any{"inflow": 1000., "power": 250., "power_blower": 103., "power_lift": 54., "power_dewater": 33., "power_dose": 25., "pac": 22., "carbon": 16., "pam": 4., "naclo": 3.}
	r := p5aResource(model.Plant{}, m, time.Now())
	if !reflect.DeepEqual(r["electric"], []float64{103, 54, 33, 25, 35}) || !reflect.DeepEqual(r["drugs"], []float64{22, 16, 4, 3}) || r["exception"] != "吨水药耗偏高" {
		t.Fatal(r)
	}
	m["power"] = 190.
	if p5aResource(model.Plant{}, m, time.Now())["exception"] != "分表合计超总表" {
		t.Fatal("分表未核对")
	}
}

func TestP5AShiftAndPermitWindow(t *testing.T) {
	h := p5aTestDB(t)
	start := time.Date(2026, 12, 14, 8, 0, 0, 0, ckCST)
	now := start.Add(3 * time.Hour)
	q := p5aQuery{ids: []uint{1}, plants: []model.Plant{{Base: model.Base{ID: 1}}}, now: now}
	for _, id := range []uint{1, 2} {
		for i, stamp := range []time.Time{start.Add(-time.Minute), start, now.Add(time.Minute)} {
			base := model.Base{CreatedAt: stamp}
			expires := now.AddDate(0, 0, []int{-1, 14, 61}[i])
			for _, v := range []any{
				&model.Alarm{Base: base, PlantID: id, Status: []string{"open", "closed", "closed"}[i]},
				&WwControlLog{Base: base, PlantID: id, Mode: "采纳建议"},
				&WwStaff{PlantID: id, CertExpire: &expires},
			} {
				if err := h.DB.Create(v).Error; err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	shifts, err := h.p5aShift(q)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"exceptions", "open", "adopted", "pending"} {
		if shifts[0][k] != int64(1) {
			t.Fatalf("%s 计数有误：%v", k, shifts)
		}
	}
	safety, err := h.p5aSafety(q)
	if err != nil {
		t.Fatal(err)
	}
	if safety[0]["expiring"] != int64(1) || len(safety[0]["points"].([]gin.H)) != 60 {
		t.Fatal(safety)
	}
	production, err := h.p5aProduction(q)
	if err != nil {
		t.Fatal(err)
	}
	r := production[0]
	if r["reuse"] != 280. || r["industrial"].(float64)+r["landscape"].(float64)+r["street"].(float64) != 280 {
		t.Fatal(r)
	}
}
