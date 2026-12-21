package hydrogov

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"reflect"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func (h Handler) Register(g *gin.RouterGroup) {
	if err := EnsureSchema(h.DB); err != nil {
		panic(err)
	}
	for _, r := range []struct {
		path, kind string
		makeRow    func() any
	}{{"four-disorders", "four", func() any { return &FourDisorder{} }}, {"canal-balances", "canal", func() any { return &CanalBalance{} }}, {"soil-projects", "soil", func() any { return &SoilProject{} }}, {"eco-health", "eco", func() any { return &EcoHealth{} }}, {"dispatch-orders", "dispatch", func() any { return &DispatchOrder{} }}, {"village-subsidies", "village", func() any { return &VillageSubsidy{} }}} {
		kind := r.kind
		factory := r.makeRow
		g.GET("/"+r.path, func(c *gin.Context) { h.list(c, kind, factory) })
		g.POST("/"+r.path, func(c *gin.Context) { h.create(c, kind, factory) })
		g.PUT("/"+r.path+"/:id", func(c *gin.Context) { h.update(c, kind, factory) })
	}
}
func (h Handler) list(c *gin.Context, k string, f func() any) {
	row := f()
	plant := uint(0)
	if s := c.Query("plantId"); s != "" {
		n, e := strconv.ParseUint(s, 10, 32)
		if e != nil {
			resp.Fail(c, 400, "厂站编号无效")
			return
		}
		plant = uint(n)
		if !httputil.ContainsPlant(mw.Get(c).PlantIDs, plant) {
			resp.Fail(c, 403, "无权查看该厂站数据")
			return
		}
	}
	q := h.DB.Model(row)
	if plant > 0 {
		q = q.Where("plant_id = ?", plant)
	} else {
		q = httputil.ApplyPlantScope(q, "plant_id", mw.Get(c).PlantIDs)
	}
	var rows any
	var err error
	switch k {
	case "four":
		var x []FourDisorder
		err = q.Find(&x).Error
		rows = x
	case "canal":
		var x []CanalBalance
		err = q.Find(&x).Error
		rows = x
	case "soil":
		var x []SoilProject
		err = q.Find(&x).Error
		rows = x
	case "eco":
		var x []EcoHealth
		err = q.Find(&x).Error
		rows = x
	case "dispatch":
		var x []DispatchOrder
		err = q.Find(&x).Error
		rows = x
	case "village":
		var x []VillageSubsidy
		err = q.Find(&x).Error
		rows = x
	}
	if err != nil {
		resp.Fail(c, 500, "读取水利治理台账失败")
		return
	}
	resp.OK(c, gin.H{"list": rows})
}
func (h Handler) create(c *gin.Context, k string, f func() any) {
	row := f()
	if c.ShouldBindJSON(row) != nil {
		resp.Fail(c, 400, "提交内容格式错误")
		return
	}
	if d, ok := row.(*DispatchOrder); ok {
		d.Issued = false
		d.Frozen = false
	}
	if !httputil.ContainsPlant(mw.Get(c).PlantIDs, plantOf(row)) {
		resp.Fail(c, 403, "无权操作该厂站数据")
		return
	}
	base := reflect.ValueOf(row).Elem().FieldByName("Base")
	base.Set(reflect.Zero(base.Type()))
	if err := Validate(k, row); err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	if err := h.DB.Create(row).Error; err != nil {
		resp.Fail(c, 500, "保存水利治理记录失败")
		return
	}
	resp.OK(c, row)
}
func (h Handler) update(c *gin.Context, k string, f func() any) {
	row := f()
	id, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil {
		resp.Fail(c, 400, "记录编号无效")
		return
	}
	if e = h.DB.First(row, uint(id)).Error; e != nil {
		resp.Fail(c, 404, "记录不存在")
		return
	}
	if !httputil.ContainsPlant(mw.Get(c).PlantIDs, plantOf(row)) {
		resp.Fail(c, 403, "无权操作该厂站数据")
		return
	}
	oldPlant := plantOf(row)
	action := strings.ToLower(c.Query("action"))
	if d, ok := row.(*DispatchOrder); ok && d.Frozen && action != "receipt" && action != "review" {
		resp.Fail(c, 400, "已冻结模型成果及预案不可修改")
		return
	}
	var patch map[string]json.RawMessage
	if c.ShouldBindJSON(&patch) != nil {
		resp.Fail(c, 400, "提交内容格式错误")
		return
	}
	for _, field := range []string{"id", "createdAt", "updatedAt", "deletedAt"} {
		delete(patch, field)
	}
	if k == "dispatch" {
		if _, ok := patch["issued"]; ok {
			resp.Fail(c, 400, "请通过异人双审签操作签发调度令")
			return
		}
	}
	if d, ok := row.(*DispatchOrder); ok && d.Frozen {
		for key := range patch {
			if (action == "receipt" && key != "receipt") || (action == "review" && key != "reviewNote") {
				resp.Fail(c, 400, "冻结后仅能记录执行回执与汛后复盘")
				return
			}
		}
	}
	if k == "dispatch" {
		if _, ok := patch["frozen"]; ok {
			resp.Fail(c, 400, "请通过冻结操作锁定预案")
			return
		}
	}
	current, _ := json.Marshal(row)
	var mergedMap map[string]json.RawMessage
	if json.Unmarshal(current, &mergedMap) != nil {
		resp.Fail(c, 500, "读取更新记录失败")
		return
	}
	for key, value := range patch {
		mergedMap[key] = value
	}
	raw, _ := json.Marshal(mergedMap)
	if json.Unmarshal(raw, row) != nil {
		resp.Fail(c, 400, "提交内容格式错误")
		return
	}
	if plantOf(row) != oldPlant {
		resp.Fail(c, 403, "禁止变更记录所属厂站")
		return
	}
	if err := Validate(k+"-"+action, row); err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	switch v := row.(type) {
	case *FourDisorder:
		if action == "close" {
			v.Status = "已销号"
		}
	case *CanalBalance:
		if action == "settle" {
			v.Status = "已核发"
		}
	case *SoilProject:
		if action == "accept" {
			v.Status = "已验收"
		}
	case *DispatchOrder:
		if action == "issue" {
			v.Issued = true
		}
		if action == "freeze" {
			v.Frozen = true
		}
	case *VillageSubsidy:
		if action == "pay" {
			v.Status = "已发放"
		}
	}
	merged := row
	if err := h.DB.Save(merged).Error; err != nil {
		resp.Fail(c, 500, "更新水利治理记录失败")
		return
	}
	resp.OK(c, merged)
}
func plantOf(v any) uint {
	switch x := v.(type) {
	case *FourDisorder:
		return x.PlantID
	case *CanalBalance:
		return x.PlantID
	case *SoilProject:
		return x.PlantID
	case *EcoHealth:
		return x.PlantID
	case *DispatchOrder:
		return x.PlantID
	case *VillageSubsidy:
		return x.PlantID
	}
	return 0
}
