package handler

// T29-B3 全要素资产台账（厂站/泵站/管网/检查井/排口/分区/设备/备件）与 3D/GIS 关联键、完好率统计、CSV 导入导出、备件一键转请购。
// 路由全部挂在 /api/biz/equip 下，走 h.bizAudit() + h.bizLoad() + bizMenuGuard("equip")，按 mw.Get(c).PlantIDs 严格做数据权限过滤。

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// T29B3AssetBinding 全要素资产 3D/GIS 关联键及设施分类扩展映射表
type T29B3AssetBinding struct {
	model.Base
	AssetType    string  `gorm:"size:24;uniqueIndex:idx_t29b3_asset,priority:1;index" json:"assetType"` // plant|pump|pipe|manhole|outfall|zone|device
	AssetID      uint    `gorm:"uniqueIndex:idx_t29b3_asset,priority:2;index" json:"assetId"`
	PlantID      uint    `gorm:"index" json:"plantId"`
	AssetCode    string  `gorm:"size:64;index" json:"assetCode"`
	AssetName    string  `gorm:"size:128" json:"assetName"`
	FacilityType string  `gorm:"size:32;index" json:"facilityType"` // water|wastewater|drainage|reservoir|secondary
	ModelRef     string  `gorm:"size:128;index" json:"modelRef"`    // 3D 模型节点/对象键
	SceneCode    string  `gorm:"size:64" json:"sceneCode"`          // 3D 场景标识
	GisLayer     string  `gorm:"size:64" json:"gisLayer"`           // GIS 图层名
	GisObjectID  string  `gorm:"size:128;index" json:"gisObjectId"` // GIS 空间对象 ID
	Lng          float64 `json:"lng"`
	Lat          float64 `json:"lat"`
	Elevation    float64 `json:"elevation"`
	Source       string  `gorm:"size:16" json:"source"` // manual|backfill|import
	Remark       string  `gorm:"size:255" json:"remark"`
}

func (T29B3AssetBinding) TableName() string { return "t29b3_asset_bindings" }

var (
	t29b3Facilities = []struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}{
		{"water", "净水厂"},
		{"wastewater", "污水厂"},
		{"drainage", "排水泵站"},
		{"reservoir", "水库闸泵"},
		{"secondary", "二供泵房"},
	}
	t29b3FacilitySet = map[string]string{
		"water":      "净水厂",
		"wastewater": "污水厂",
		"drainage":   "排水泵站",
		"reservoir":  "水库闸泵",
		"secondary":  "二供泵房",
	}
	t29b3AssetTypes = map[string]string{
		"device":  "主设备",
		"plant":   "厂站/水厂",
		"pump":    "泵站",
		"pipe":    "管网管段",
		"manhole": "检查井",
		"outfall": "排口",
		"zone":    "排水分区/DMA",
	}
	t29b3DefaultScene = map[string]string{
		"device":  "wwtp_twin",
		"plant":   "city_twin",
		"pump":    "drainage_pump3d",
		"pipe":    "drainage_net3d",
		"manhole": "drainage_net3d",
		"outfall": "drainage_net3d",
		"zone":    "city_twin",
	}
	t29b3DefaultLayer = map[string]string{
		"device":  "plant_device",
		"plant":   "plant_site",
		"pump":    "pump_station",
		"pipe":    "pipe_segment",
		"manhole": "manhole",
		"outfall": "outfall",
		"zone":    "drain_zone",
	}
	t29b3PrSeq uint32
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		h.t29b3EnsureSchema()
		h.t29b3RegisterRoutes(a)
	})
}

func (h *H) t29b3EnsureSchema() {
	if h.DB == nil {
		return
	}
	if err := h.DB.AutoMigrate(&T29B3AssetBinding{}); err != nil {
		fmt.Println("t29b3 automigrate:", err)
		return
	}
	h.t29b3BackfillBindings()
}

func (h *H) t29b3RegisterRoutes(a *gin.RouterGroup) {
	g := a.Group("/biz/equip", h.bizAudit(), h.bizLoad(), bizMenuGuard("equip"))

	bizR(g, "GET", "/assets/meta", "资产台账元数据", h.t29b3Meta)
	bizR(g, "GET", "/assets/units", "厂站工艺单元列表", h.t29b3PlantUnits)
	bizR(g, "GET", "/assets/availability", "设备完好率统计", h.t29b3DeviceAvailability)

	// 主设备 CRUD（增强版，服务端按 facilityType/unitId/3D-GIS 过滤）
	bizR(g, "GET", "/assets/devices", "主设备全要素台账", h.t29b3DeviceList)
	bizR(g, "POST", "/assets/devices", "新增主设备", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3DeviceCreate)
	bizR(g, "PUT", "/assets/devices/:id", "修改主设备", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3DeviceUpdate)
	bizR(g, "DELETE", "/assets/devices/:id", "删除主设备", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3DeviceDelete)

	// 厂站/水厂 CRUD
	bizR(g, "GET", "/assets/plants", "厂站台账列表", h.t29b3PlantList)
	bizR(g, "POST", "/assets/plants", "新增厂站", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3PlantCreate)
	bizR(g, "PUT", "/assets/plants/:id", "修改厂站", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3PlantUpdate)
	bizR(g, "DELETE", "/assets/plants/:id", "删除厂站", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3PlantDelete)

	// 泵站 CRUD
	bizR(g, "GET", "/assets/pumps", "泵站台账列表", h.t29b3PumpList)
	bizR(g, "POST", "/assets/pumps", "新增泵站", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3PumpCreate)
	bizR(g, "PUT", "/assets/pumps/:id", "修改泵站", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3PumpUpdate)
	bizR(g, "DELETE", "/assets/pumps/:id", "删除泵站", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3PumpDelete)

	// 管网管段 CRUD
	bizR(g, "GET", "/assets/pipes", "管段台账列表", h.t29b3PipeList)
	bizR(g, "POST", "/assets/pipes", "新增管段", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3PipeCreate)
	bizR(g, "PUT", "/assets/pipes/:id", "修改管段", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3PipeUpdate)
	bizR(g, "DELETE", "/assets/pipes/:id", "删除管段", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3PipeDelete)

	// 检查井 CRUD
	bizR(g, "GET", "/assets/manholes", "检查井台账列表", h.t29b3ManholeList)
	bizR(g, "POST", "/assets/manholes", "新增检查井", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3ManholeCreate)
	bizR(g, "PUT", "/assets/manholes/:id", "修改检查井", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3ManholeUpdate)
	bizR(g, "DELETE", "/assets/manholes/:id", "删除检查井", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3ManholeDelete)

	// 排口 CRUD
	bizR(g, "GET", "/assets/outfalls", "排口台账列表", h.t29b3OutfallList)
	bizR(g, "POST", "/assets/outfalls", "新增排口", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3OutfallCreate)
	bizR(g, "PUT", "/assets/outfalls/:id", "修改排口", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3OutfallUpdate)
	bizR(g, "DELETE", "/assets/outfalls/:id", "删除排口", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3OutfallDelete)

	// 排水分区 / DMA 分区 CRUD
	bizR(g, "GET", "/assets/zones", "排水分区台账列表", h.t29b3ZoneList)
	bizR(g, "POST", "/assets/zones", "新增排水分区", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3ZoneCreate)
	bizR(g, "PUT", "/assets/zones/:id", "修改排水分区", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3ZoneUpdate)
	bizR(g, "DELETE", "/assets/zones/:id", "删除排水分区", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3ZoneDelete)

	// 3D / GIS 关联键映射
	bizR(g, "GET", "/assets/bindings", "3D/GIS关联键列表", h.t29b3BindingList)
	bizR(g, "PUT", "/assets/bindings", "保存3D/GIS关联键", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3BindingUpsert)
	bizR(g, "DELETE", "/assets/bindings/:id", "删除3D/GIS关联键", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3BindingDelete)
	bizR(g, "POST", "/assets/bindings/batch", "批量自动生成3D/GIS关联键", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3BindingBatch)

	// 备品备件 CRUD 与低库存一键转请购
	bizR(g, "POST", "/assets/spares", "新增备件", t29b3Need("equip.spare.edit", "equip.spare.txn"), h.t29b3SpareCreate)
	bizR(g, "PUT", "/assets/spares/:id", "修改备件", t29b3Need("equip.spare.edit", "equip.spare.txn"), h.t29b3SpareUpdate)
	bizR(g, "DELETE", "/assets/spares/:id", "删除备件", t29b3Need("equip.spare.edit", "equip.inspect.edit"), h.t29b3SpareDelete)
	bizR(g, "POST", "/assets/spares/to-purchase", "备件低库存一键转请购", t29b3Need("material.purchase.apply", "equip.spare.txn"), h.t29b3SpareToPurchase)

	// 全要素 CSV 导出与批量导入
	bizR(g, "GET", "/assets/export", "资产台账CSV导出", h.t29b3AssetExport)
	bizR(g, "POST", "/assets/import", "资产台账CSV导入", t29b3Need("equip.asset.edit", "equip.inspect.edit"), h.t29b3AssetImport)
}

// t29b3Need 兼容新按钮码登记前后：若按钮码已登记进 bizButtons，严格按 bizGet(c).can(btn)；
// 否则按 fallbackBtns 回退校验角色当前有效的按钮码（仍遵循 biz_role_perms 配置与管理员特权）。
func t29b3Need(btn string, fallbacks ...string) gin.HandlerFunc {
	registered := false
	for _, b := range bizButtons {
		if b.Code == btn {
			registered = true
			break
		}
	}
	return func(c *gin.Context) {
		b := bizGet(c)
		if b.admin() || b.can(btn) {
			c.Next()
			return
		}
		if !registered {
			// 若角色矩阵已显式包含该按钮码（例如单元测试或人工更新），也放行
			for _, x := range bizSplit(b.Perm.Buttons) {
				if x == btn {
					c.Next()
					return
				}
			}
			for _, fb := range fallbacks {
				if b.can(fb) {
					c.Next()
					return
				}
			}
		}
		resp.Fail(c, http.StatusForbidden, "无操作权限："+btn)
	}
}

func t29b3Scope(c *gin.Context) ([]uint, bool) {
	ids := mw.Get(c).PlantIDs
	if p := strings.TrimSpace(c.Query("plantId")); p != "" {
		v, err := strconv.Atoi(p)
		if err != nil || v <= 0 {
			resp.Fail(c, http.StatusBadRequest, "无效的 plantId 参数")
			return nil, false
		}
		for _, id := range ids {
			if id == uint(v) {
				return []uint{id}, true
			}
		}
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
		return nil, false
	}
	return ids, true
}

func t29b3HasPlant(ids []uint, pid uint) bool {
	if pid == 0 {
		return false
	}
	for _, id := range ids {
		if id == pid {
			return true
		}
	}
	return false
}

func t29b3EmptyScopeList(c *gin.Context, extra ...gin.H) {
	res := gin.H{"list": []any{}, "total": int64(0)}
	for _, ex := range extra {
		for k, v := range ex {
			res[k] = v
		}
	}
	resp.OK(c, res)
}

func t29b3Round(v float64, n int) float64 {
	p := math.Pow(10, float64(n))
	return math.Round(v*p) / p
}

// t29b3BackfillBindings 当关联表为空时，将已有厂站/设备/泵站/排口/分区的初始分类与 3D/GIS 关联键一次性落库
func (h *H) t29b3BackfillBindings() {
	var cnt int64
	if h.DB.Model(&T29B3AssetBinding{}).Count(&cnt).Error != nil || cnt > 0 {
		return
	}
	var plants []model.Plant
	if h.DB.Migrator().HasTable(&model.Plant{}) {
		h.DB.Find(&plants)
	}
	var orgs []model.Org
	if h.DB.Migrator().HasTable(&model.Org{}) {
		h.DB.Find(&orgs)
	}
	orgMap := map[uint]model.Org{}
	for _, o := range orgs {
		orgMap[o.ID] = o
	}
	plantFac := map[uint]string{}
	plantOrg := map[uint]model.Org{}
	var batch []T29B3AssetBinding

	for _, pl := range plants {
		fac := "wastewater"
		if strings.Contains(pl.Name, "净水") || strings.Contains(pl.Name, "自来水") {
			fac = "water"
		}
		plantFac[pl.ID] = fac
		o := orgMap[pl.OrgID]
		plantOrg[pl.ID] = o
		code := o.Code
		if code == "" {
			code = fmt.Sprintf("PL-%02d", pl.ID)
		}
		batch = append(batch, T29B3AssetBinding{
			AssetType: "plant", AssetID: pl.ID, PlantID: pl.ID, AssetCode: code, AssetName: pl.Name,
			FacilityType: fac, ModelRef: fmt.Sprintf("plant_%s", strings.ToLower(code)), SceneCode: "city_twin",
			GisLayer: "plant_site", GisObjectID: fmt.Sprintf("GIS-PL-%03d", pl.ID),
			Lng: o.Lng, Lat: o.Lat, Source: "backfill",
		})
	}

	if h.DB.Migrator().HasTable(&model.Device{}) {
		unitMap := map[uint]model.ProcessUnit{}
		if h.DB.Migrator().HasTable(&model.ProcessUnit{}) {
			var units []model.ProcessUnit
			h.DB.Find(&units)
			for _, u := range units {
				unitMap[u.ID] = u
			}
		}
		var devs []model.Device
		h.DB.Find(&devs)
		for _, d := range devs {
			fac := plantFac[d.PlantID]
			if d.StationType == "pump" {
				fac = "drainage"
			} else if fac == "" {
				fac = "wastewater"
			}
			mRef := fmt.Sprintf("dev_%s", d.Code)
			if u, ok := unitMap[d.UnitID]; ok && u.ModelRef != "" {
				mRef = u.ModelRef + "/" + d.Code
			}
			o := plantOrg[d.PlantID]
			batch = append(batch, T29B3AssetBinding{
				AssetType: "device", AssetID: d.ID, PlantID: d.PlantID, AssetCode: d.Code, AssetName: d.Name,
				FacilityType: fac, ModelRef: mRef, SceneCode: t29b3DefaultScene["device"],
				GisLayer: t29b3DefaultLayer["device"], GisObjectID: fmt.Sprintf("GIS-DEV-%05d", d.ID),
				Lng: o.Lng, Lat: o.Lat, Source: "backfill",
			})
		}
	}

	if h.DB.Migrator().HasTable(&model.PumpStation{}) {
		var pumps []model.PumpStation
		h.DB.Find(&pumps)
		for _, p := range pumps {
			batch = append(batch, T29B3AssetBinding{
				AssetType: "pump", AssetID: p.ID, PlantID: p.PlantID, AssetCode: p.Code, AssetName: p.Name,
				FacilityType: "drainage", ModelRef: fmt.Sprintf("pump_%s", p.Code), SceneCode: "drainage_pump3d",
				GisLayer: "pump_station", GisObjectID: fmt.Sprintf("GIS-PS-%04d", p.ID),
				Lng: p.Lng, Lat: p.Lat, Source: "backfill",
			})
		}
	}

	if h.DB.Migrator().HasTable(&model.Outfall{}) {
		var outs []model.Outfall
		h.DB.Find(&outs)
		for _, o := range outs {
			batch = append(batch, T29B3AssetBinding{
				AssetType: "outfall", AssetID: o.ID, PlantID: o.PlantID, AssetCode: o.Code, AssetName: o.River + "排口",
				FacilityType: "drainage", ModelRef: fmt.Sprintf("outfall_%s", o.Code), SceneCode: "drainage_net3d",
				GisLayer: "outfall", GisObjectID: fmt.Sprintf("GIS-OF-%04d", o.ID),
				Lng: o.Lng, Lat: o.Lat, Source: "backfill",
			})
		}
	}

	if h.DB.Migrator().HasTable(&model.DrainZone{}) {
		var zones []model.DrainZone
		h.DB.Find(&zones)
		for _, z := range zones {
			batch = append(batch, T29B3AssetBinding{
				AssetType: "zone", AssetID: z.ID, PlantID: z.PlantID, AssetCode: z.Code, AssetName: z.Name,
				FacilityType: "drainage", ModelRef: fmt.Sprintf("zone_%s", z.Code), SceneCode: "city_twin",
				GisLayer: "drain_zone", GisObjectID: fmt.Sprintf("GIS-ZN-%04d", z.ID),
				Lng: z.Lng, Lat: z.Lat, Source: "backfill",
			})
		}
	}

	if len(batch) > 0 {
		h.DB.CreateInBatches(batch, 200)
	}
}

func (h *H) t29b3BindMap(assetType string, assetIDs []uint) map[uint]T29B3AssetBinding {
	out := map[uint]T29B3AssetBinding{}
	if len(assetIDs) == 0 {
		return out
	}
	var rows []T29B3AssetBinding
	h.DB.Where("asset_type = ? AND asset_id IN ?", assetType, assetIDs).Find(&rows)
	for _, r := range rows {
		out[r.AssetID] = r
	}
	return out
}

func (h *H) t29b3SaveBinding(tx *gorm.DB, b T29B3AssetBinding) error {
	var cur T29B3AssetBinding
	tx.Where("asset_type = ? AND asset_id = ?", b.AssetType, b.AssetID).Limit(1).Find(&cur)
	if cur.ID > 0 {
		b.ID = cur.ID
		b.CreatedAt = cur.CreatedAt
		return tx.Save(&b).Error
	}
	return tx.Create(&b).Error
}

// ---------------------------------------------------------------- 元数据与工艺单元

func (h *H) t29b3Meta(c *gin.Context) {
	ids, ok := t29b3Scope(c)
	if !ok {
		return
	}
	counts := map[string]int64{}
	boundCounts := map[string]int64{}
	if len(ids) > 0 {
		countOf := func(m any, cond string) int64 {
			var n int64
			h.DB.Model(m).Where(cond, ids).Count(&n)
			return n
		}
		counts["plant"] = countOf(&model.Plant{}, "id IN ?")
		counts["device"] = countOf(&model.Device{}, "plant_id IN ?")
		counts["pump"] = countOf(&model.PumpStation{}, "plant_id IN ?")
		counts["pipe"] = countOf(&model.PipeSegment{}, "plant_id IN ?")
		counts["manhole"] = countOf(&model.Manhole{}, "plant_id IN ?")
		counts["outfall"] = countOf(&model.Outfall{}, "plant_id IN ?")
		counts["zone"] = countOf(&model.DrainZone{}, "plant_id IN ?")
		if h.DB.Migrator().HasTable(&EqSparePart{}) {
			counts["spare"] = countOf(&EqSparePart{}, "plant_id IN ?")
		}
		type bRow struct {
			AssetType string
			N         int64
		}
		var bs []bRow
		h.DB.Model(&T29B3AssetBinding{}).Select("asset_type, count(*) as n").
			Where("plant_id IN ? AND (model_ref <> '' OR gis_object_id <> '')", ids).
			Group("asset_type").Scan(&bs)
		for _, r := range bs {
			boundCounts[r.AssetType] = r.N
		}
	}
	resp.OK(c, gin.H{
		"facilities":    t29b3Facilities,
		"assetTypes":    t29b3AssetTypes,
		"defaultScenes": t29b3DefaultScene,
		"defaultLayers": t29b3DefaultLayer,
		"counts":        counts,
		"boundCounts":   boundCounts,
	})
}

func (h *H) t29b3PlantUnits(c *gin.Context) {
	ids, ok := t29b3Scope(c)
	if !ok {
		return
	}
	if len(ids) == 0 {
		resp.OK(c, []model.ProcessUnit{})
		return
	}
	var units []model.ProcessUnit
	h.DB.Where("plant_id IN ?", ids).Order("plant_id, sort, id").Find(&units)
	resp.OK(c, units)
}

// ---------------------------------------------------------------- 设备完好率统计

func (h *H) t29b3DeviceAvailability(c *gin.Context) {
	ids, ok := t29b3Scope(c)
	if !ok {
		return
	}
	asOf := time.Now().Format(time.RFC3339)
	if len(ids) == 0 {
		resp.OK(c, gin.H{
			"total": 0, "intact": 0, "fault": 0, "maintain": 0, "stopped": 0, "running": 0,
			"availabilityPct": nil, "criticalAvailabilityPct": nil,
			"mtbfHours": nil, "mttrHours": nil, "mttrSource": "missing",
			"source": "missing", "isDemo": false, "asOf": asOf,
			"byFacility": []any{}, "byPlant": []any{},
		})
		return
	}

	var devs []model.Device
	q := h.DB.Where("plant_id IN ?", ids)
	facFilter := strings.TrimSpace(c.Query("facilityType"))
	var bindMap = map[uint]T29B3AssetBinding{}
	var allBinds []T29B3AssetBinding
	h.DB.Where("asset_type = ? AND plant_id IN ?", "device", ids).Find(&allBinds)
	for _, b := range allBinds {
		bindMap[b.AssetID] = b
	}
	q.Find(&devs)

	filtered := make([]model.Device, 0, len(devs))
	for _, d := range devs {
		b := bindMap[d.ID]
		if facFilter != "" && b.FacilityType != facFilter {
			continue
		}
		filtered = append(filtered, d)
	}

	total := len(filtered)
	if total == 0 {
		resp.OK(c, gin.H{
			"total": 0, "intact": 0, "fault": 0, "maintain": 0, "stopped": 0, "running": 0,
			"availabilityPct": nil, "criticalAvailabilityPct": nil,
			"mtbfHours": nil, "mttrHours": nil, "mttrSource": "missing",
			"source": "missing", "isDemo": false, "asOf": asOf,
			"byFacility": []any{}, "byPlant": []any{},
		})
		return
	}

	type agg struct {
		Total, Intact, Running, Stopped, Fault, Maintain int
		CritTotal, CritIntact                            int
		Bound3D, BoundGIS                                int
		RunHoursSum                                      float64
	}
	var overall agg
	facAgg := map[string]*agg{}
	plantAgg := map[uint]*agg{}
	devIDs := make([]uint, 0, total)

	for _, d := range filtered {
		devIDs = append(devIDs, d.ID)
		b := bindMap[d.ID]
		fac := b.FacilityType
		if fac == "" {
			fac = "unclassified"
		}
		if facAgg[fac] == nil {
			facAgg[fac] = &agg{}
		}
		if plantAgg[d.PlantID] == nil {
			plantAgg[d.PlantID] = &agg{}
		}
		targets := []*agg{&overall, facAgg[fac], plantAgg[d.PlantID]}
		isIntact := d.Status != "fault" && d.Status != "maintain"
		for _, a := range targets {
			a.Total++
			a.RunHoursSum += d.RunHours
			if isIntact {
				a.Intact++
			}
			switch d.Status {
			case "running":
				a.Running++
			case "stopped":
				a.Stopped++
			case "fault":
				a.Fault++
			case "maintain":
				a.Maintain++
			}
			if d.Critical {
				a.CritTotal++
				if isIntact {
					a.CritIntact++
				}
			}
			if strings.TrimSpace(b.ModelRef) != "" {
				a.Bound3D++
			}
			if strings.TrimSpace(b.GisObjectID) != "" {
				a.BoundGIS++
			}
		}
	}

	availPct := t29b3Round(float64(overall.Intact)*100/float64(overall.Total), 2)
	var critPct any
	if overall.CritTotal > 0 {
		critPct = t29b3Round(float64(overall.CritIntact)*100/float64(overall.CritTotal), 2)
	}

	var repairCount int64
	if h.DB.Migrator().HasTable(&model.MaintRecord{}) && len(devIDs) > 0 {
		h.DB.Model(&model.MaintRecord{}).
			Where("device_id IN ? AND kind IN ?", devIDs, []string{"维修", "大修"}).
			Count(&repairCount)
	}
	var mtbfHours any
	var mtbfSource = "missing"
	if repairCount > 0 && overall.RunHoursSum > 0 {
		mtbfHours = t29b3Round(overall.RunHoursSum/float64(repairCount), 1)
		mtbfSource = "estimated"
	}

	var byFac []gin.H
	for _, f := range t29b3Facilities {
		a := facAgg[f.Code]
		if a == nil {
			continue
		}
		byFac = append(byFac, gin.H{
			"facilityType": f.Code, "facilityName": f.Name,
			"total": a.Total, "intact": a.Intact, "fault": a.Fault, "maintain": a.Maintain,
			"availabilityPct": t29b3Round(float64(a.Intact)*100/float64(a.Total), 2),
		})
	}
	if a := facAgg["unclassified"]; a != nil {
		byFac = append(byFac, gin.H{
			"facilityType": "", "facilityName": "未分类",
			"total": a.Total, "intact": a.Intact, "fault": a.Fault, "maintain": a.Maintain,
			"availabilityPct": t29b3Round(float64(a.Intact)*100/float64(a.Total), 2),
		})
	}

	pNames := h.plantNames(ids)
	var byPlant []gin.H
	for _, pid := range ids {
		a := plantAgg[pid]
		if a == nil {
			continue
		}
		byPlant = append(byPlant, gin.H{
			"plantId": pid, "plantName": pNames[pid],
			"total": a.Total, "intact": a.Intact, "fault": a.Fault, "maintain": a.Maintain,
			"availabilityPct": t29b3Round(float64(a.Intact)*100/float64(a.Total), 2),
		})
	}

	resp.OK(c, gin.H{
		"total": total, "intact": overall.Intact,
		"running": overall.Running, "stopped": overall.Stopped, "fault": overall.Fault, "maintain": overall.Maintain,
		"criticalTotal": overall.CritTotal, "criticalIntact": overall.CritIntact,
		"availabilityPct": availPct, "criticalAvailabilityPct": critPct,
		"repairCount": repairCount,
		"mtbfHours":   mtbfHours, "mtbfSource": mtbfSource,
		"mttrHours": nil, "mttrSource": "missing", "mttrNote": "maint_records 未采集停机恢复耗时，暂缺测",
		"bound3d": overall.Bound3D, "boundGis": overall.BoundGIS,
		"bound3dPct":  t29b3Round(float64(overall.Bound3D)*100/float64(total), 1),
		"boundGisPct": t29b3Round(float64(overall.BoundGIS)*100/float64(total), 1),
		"source":      "measured", "isDemo": false, "asOf": asOf,
		"byFacility": byFac, "byPlant": byPlant,
	})
}

// ---------------------------------------------------------------- 主设备全要素台账 CRUD

type t29b3DeviceRow struct {
	model.Device
	PlantName    string  `json:"plantName"`
	UnitName     string  `json:"unitName"`
	FacilityType string  `json:"facilityType"`
	FacilityName string  `json:"facilityName"`
	ModelRef     string  `json:"modelRef"`
	SceneCode    string  `json:"sceneCode"`
	GisLayer     string  `json:"gisLayer"`
	GisObjectID  string  `json:"gisObjectId"`
	Lng          float64 `json:"lng"`
	Lat          float64 `json:"lat"`
}

func (h *H) t29b3DeviceList(c *gin.Context) {
	ids, ok := t29b3Scope(c)
	if !ok {
		return
	}
	if len(ids) == 0 {
		t29b3EmptyScopeList(c)
		return
	}
	q := h.DB.Model(&model.Device{}).Where("devices.plant_id IN ?", ids)
	for _, f := range [][2]string{{"category", "devices.category"}, {"status", "devices.status"}, {"stationType", "devices.station_type"}} {
		if v := strings.TrimSpace(c.Query(f[0])); v != "" {
			q = q.Where(f[1]+" = ?", v)
		}
	}
	if v := strings.TrimSpace(c.Query("unitId")); v != "" {
		if uid, err := strconv.Atoi(v); err == nil && uid > 0 {
			q = q.Where("devices.unit_id = ?", uid)
		}
	}
	if c.Query("critical") == "1" {
		q = q.Where("devices.critical = ?", true)
	}
	if c.Query("low") == "1" {
		q = q.Where("devices.health < ?", 60)
	}
	if fac := strings.TrimSpace(c.Query("facilityType")); fac != "" {
		var facDevIDs []uint
		h.DB.Model(&T29B3AssetBinding{}).
			Where("asset_type = ? AND plant_id IN ? AND facility_type = ?", "device", ids, fac).
			Pluck("asset_id", &facDevIDs)
		if len(facDevIDs) == 0 {
			t29b3EmptyScopeList(c)
			return
		}
		q = q.Where("devices.id IN ?", facDevIDs)
	}
	if bound := strings.TrimSpace(c.Query("bound")); bound == "1" || bound == "0" {
		var boundIDs []uint
		h.DB.Model(&T29B3AssetBinding{}).
			Where("asset_type = ? AND plant_id IN ? AND (model_ref <> '' OR gis_object_id <> '')", "device", ids).
			Pluck("asset_id", &boundIDs)
		if bound == "1" {
			if len(boundIDs) == 0 {
				t29b3EmptyScopeList(c)
				return
			}
			q = q.Where("devices.id IN ?", boundIDs)
		} else if len(boundIDs) > 0 {
			q = q.Where("devices.id NOT IN ?", boundIDs)
		}
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		var matchBindIDs []uint
		h.DB.Model(&T29B3AssetBinding{}).
			Where("asset_type = ? AND plant_id IN ? AND (model_ref LIKE ? OR gis_object_id LIKE ?)", "device", ids, like, like).
			Pluck("asset_id", &matchBindIDs)
		if len(matchBindIDs) > 0 {
			q = q.Where("(devices.name LIKE ? OR devices.code LIKE ? OR devices.model LIKE ? OR devices.maker LIKE ? OR devices.id IN ?)", like, like, like, like, matchBindIDs)
		} else {
			q = q.Where("(devices.name LIKE ? OR devices.code LIKE ? OR devices.model LIKE ? OR devices.maker LIKE ?)", like, like, like, like)
		}
	}

	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var ds []model.Device
	q.Order(bizEqStatusOrder + ", health, plant_id, code, id").Offset((page - 1) * size).Limit(size).Find(&ds)

	devIDs := make([]uint, 0, len(ds))
	for _, d := range ds {
		devIDs = append(devIDs, d.ID)
	}
	binds := h.t29b3BindMap("device", devIDs)
	pNames := h.plantNames(ids)
	unitNames := map[uint]string{}
	var units []model.ProcessUnit
	h.DB.Where("plant_id IN ?", ids).Find(&units)
	for _, u := range units {
		unitNames[u.ID] = u.Name
	}

	list := make([]t29b3DeviceRow, 0, len(ds))
	for _, d := range ds {
		b := binds[d.ID]
		list = append(list, t29b3DeviceRow{
			Device:       d,
			PlantName:    pNames[d.PlantID],
			UnitName:     unitNames[d.UnitID],
			FacilityType: b.FacilityType,
			FacilityName: t29b3FacilitySet[b.FacilityType],
			ModelRef:     b.ModelRef,
			SceneCode:    b.SceneCode,
			GisLayer:     b.GisLayer,
			GisObjectID:  b.GisObjectID,
			Lng:          b.Lng,
			Lat:          b.Lat,
		})
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

type t29b3DeviceIn struct {
	PlantID      uint    `json:"plantId"`
	UnitID       uint    `json:"unitId"`
	StationID    uint    `json:"stationId"`
	StationType  string  `json:"stationType"`
	Code         string  `json:"code"`
	Name         string  `json:"name"`
	Category     string  `json:"category"`
	Model        string  `json:"model"`
	Maker        string  `json:"maker"`
	PowerKW      float64 `json:"powerKw"`
	InstallYear  int     `json:"installYear"`
	Critical     bool    `json:"critical"`
	Status       string  `json:"status"`
	Health       float64 `json:"health"`
	RunHours     float64 `json:"runHours"`
	FacilityType string  `json:"facilityType"`
	ModelRef     string  `json:"modelRef"`
	SceneCode    string  `json:"sceneCode"`
	GisLayer     string  `json:"gisLayer"`
	GisObjectID  string  `json:"gisObjectId"`
	Lng          float64 `json:"lng"`
	Lat          float64 `json:"lat"`
}

func t29b3ValidDeviceInput(in *t29b3DeviceIn) string {
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	in.Category = strings.TrimSpace(in.Category)
	if in.Name == "" || in.Category == "" {
		return "设备名称与类别必填"
	}
	if in.StationType == "" {
		in.StationType = "plant"
	}
	if in.StationType != "plant" && in.StationType != "pump" && in.StationType != "rural" {
		return "无效的场所类型（须为 plant/pump/rural）"
	}
	if in.Status == "" {
		in.Status = "running"
	}
	if in.Status != "running" && in.Status != "stopped" && in.Status != "fault" && in.Status != "maintain" {
		return "无效的设备状态"
	}
	if in.FacilityType != "" && t29b3FacilitySet[in.FacilityType] == "" {
		return "无效的所属设施分类"
	}
	if in.Health <= 0 {
		in.Health = 95
	}
	if in.Health > 100 {
		in.Health = 100
	}
	if in.PowerKW < 0 || in.RunHours < 0 {
		return "功率与累计运行时长不能为负数"
	}
	return ""
}

func (h *H) t29b3DeviceCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t29b3DeviceIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if !t29b3HasPlant(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, 403, "无权操作该厂站设备")
		return
	}
	if msg := t29b3ValidDeviceInput(&in); msg != "" {
		resp.Fail(c, 400, msg)
		return
	}
	if in.Code == "" {
		in.Code = fmt.Sprintf("DEV%02d-%04d", in.PlantID, time.Now().Unix()%10000)
	}
	var dup int64
	h.DB.Model(&model.Device{}).Where("plant_id = ? AND code = ?", in.PlantID, in.Code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, 400, "该厂站下设备编码已存在")
		return
	}
	d := model.Device{
		PlantID: in.PlantID, UnitID: in.UnitID, StationID: in.StationID, StationType: in.StationType,
		Code: in.Code, Name: in.Name, Category: in.Category, Model: strings.TrimSpace(in.Model),
		Maker: strings.TrimSpace(in.Maker), PowerKW: in.PowerKW, InstallYear: in.InstallYear,
		Critical: in.Critical, Status: in.Status, Health: in.Health, RunHours: in.RunHours,
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&d).Error; err != nil {
			return err
		}
		scene := strings.TrimSpace(in.SceneCode)
		if scene == "" {
			scene = t29b3DefaultScene["device"]
		}
		layer := strings.TrimSpace(in.GisLayer)
		if layer == "" {
			layer = t29b3DefaultLayer["device"]
		}
		return h.t29b3SaveBinding(tx, T29B3AssetBinding{
			AssetType: "device", AssetID: d.ID, PlantID: d.PlantID, AssetCode: d.Code, AssetName: d.Name,
			FacilityType: in.FacilityType, ModelRef: strings.TrimSpace(in.ModelRef), SceneCode: scene,
			GisLayer: layer, GisObjectID: strings.TrimSpace(in.GisObjectID), Lng: in.Lng, Lat: in.Lat, Source: "manual",
		})
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, d)
}

func (h *H) t29b3DeviceUpdate(c *gin.Context) {
	sc := mw.Get(c)
	var d model.Device
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&d).Error != nil {
		resp.Fail(c, 404, "设备不存在或无权操作")
		return
	}
	var in t29b3DeviceIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if in.PlantID == 0 {
		in.PlantID = d.PlantID
	}
	if !t29b3HasPlant(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, 403, "无权归属到目标厂站")
		return
	}
	if msg := t29b3ValidDeviceInput(&in); msg != "" {
		resp.Fail(c, 400, msg)
		return
	}
	if in.Code != "" && in.Code != d.Code {
		var dup int64
		h.DB.Model(&model.Device{}).Where("plant_id = ? AND code = ? AND id <> ?", in.PlantID, in.Code, d.ID).Count(&dup)
		if dup > 0 {
			resp.Fail(c, 400, "目标厂站下设备编码已存在")
			return
		}
		d.Code = in.Code
	}
	d.PlantID, d.UnitID, d.StationID, d.StationType = in.PlantID, in.UnitID, in.StationID, in.StationType
	d.Name, d.Category, d.Model, d.Maker = in.Name, in.Category, strings.TrimSpace(in.Model), strings.TrimSpace(in.Maker)
	d.PowerKW, d.InstallYear, d.Critical, d.Status, d.Health, d.RunHours = in.PowerKW, in.InstallYear, in.Critical, in.Status, in.Health, in.RunHours

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&d).Error; err != nil {
			return err
		}
		scene := strings.TrimSpace(in.SceneCode)
		if scene == "" {
			scene = t29b3DefaultScene["device"]
		}
		layer := strings.TrimSpace(in.GisLayer)
		if layer == "" {
			layer = t29b3DefaultLayer["device"]
		}
		return h.t29b3SaveBinding(tx, T29B3AssetBinding{
			AssetType: "device", AssetID: d.ID, PlantID: d.PlantID, AssetCode: d.Code, AssetName: d.Name,
			FacilityType: in.FacilityType, ModelRef: strings.TrimSpace(in.ModelRef), SceneCode: scene,
			GisLayer: layer, GisObjectID: strings.TrimSpace(in.GisObjectID), Lng: in.Lng, Lat: in.Lat, Source: "manual",
		})
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, d)
}

func (h *H) t29b3DeviceDelete(c *gin.Context) {
	sc := mw.Get(c)
	var d model.Device
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&d).Error != nil {
		resp.Fail(c, 404, "设备不存在或无权操作")
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("asset_type = ? AND asset_id = ?", "device", d.ID).Delete(&T29B3AssetBinding{}).Error; err != nil {
			return err
		}
		return tx.Delete(&d).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, gin.H{"deleted": d.ID})
}

// ---------------------------------------------------------------- 厂站/水厂台账 CRUD

type t29b3PlantRow struct {
	model.Plant
	OrgCode      string  `json:"orgCode"`
	OrgPath      string  `json:"orgPath"`
	FacilityType string  `json:"facilityType"`
	FacilityName string  `json:"facilityName"`
	ModelRef     string  `json:"modelRef"`
	SceneCode    string  `json:"sceneCode"`
	GisLayer     string  `json:"gisLayer"`
	GisObjectID  string  `json:"gisObjectId"`
	Lng          float64 `json:"lng"`
	Lat          float64 `json:"lat"`
}

func (h *H) t29b3PlantList(c *gin.Context) {
	ids, ok := t29b3Scope(c)
	if !ok {
		return
	}
	if len(ids) == 0 {
		t29b3EmptyScopeList(c)
		return
	}
	q := h.DB.Model(&model.Plant{}).Where("id IN ?", ids)
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("name LIKE ? OR short_name LIKE ? OR district LIKE ? OR process LIKE ?", lk, lk, lk, lk)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var ps []model.Plant
	q.Order("id").Offset((page - 1) * size).Limit(size).Find(&ps)

	pids := make([]uint, 0, len(ps))
	orgIDs := make([]uint, 0, len(ps))
	for _, p := range ps {
		pids = append(pids, p.ID)
		orgIDs = append(orgIDs, p.OrgID)
	}
	binds := h.t29b3BindMap("plant", pids)
	orgMap := map[uint]model.Org{}
	if len(orgIDs) > 0 {
		var orgs []model.Org
		h.DB.Where("id IN ?", orgIDs).Find(&orgs)
		for _, o := range orgs {
			orgMap[o.ID] = o
		}
	}
	out := make([]t29b3PlantRow, 0, len(ps))
	for _, p := range ps {
		o := orgMap[p.OrgID]
		b := binds[p.ID]
		lng, lat := b.Lng, b.Lat
		if lng == 0 {
			lng = o.Lng
		}
		if lat == 0 {
			lat = o.Lat
		}
		out = append(out, t29b3PlantRow{
			Plant: p, OrgCode: o.Code, OrgPath: o.Path,
			FacilityType: b.FacilityType, FacilityName: t29b3FacilitySet[b.FacilityType],
			ModelRef: b.ModelRef, SceneCode: b.SceneCode, GisLayer: b.GisLayer, GisObjectID: b.GisObjectID,
			Lng: lng, Lat: lat,
		})
	}
	resp.OK(c, resp.Page{List: out, Total: total})
}

type t29b3PlantIn struct {
	ParentOrgID  uint    `json:"parentOrgId"`
	Code         string  `json:"code"`
	Name         string  `json:"name"`
	ShortName    string  `json:"shortName"`
	Capacity     float64 `json:"capacity"`
	Process      string  `json:"process"`
	Standard     string  `json:"standard"`
	District     string  `json:"district"`
	BuiltYear    int     `json:"builtYear"`
	Status       string  `json:"status"`
	SludgeRoute  string  `json:"sludgeRoute"`
	FacilityType string  `json:"facilityType"`
	ModelRef     string  `json:"modelRef"`
	SceneCode    string  `json:"sceneCode"`
	GisLayer     string  `json:"gisLayer"`
	GisObjectID  string  `json:"gisObjectId"`
	Lng          float64 `json:"lng"`
	Lat          float64 `json:"lat"`
}

func (h *H) t29b3PlantCreate(c *gin.Context) {
	b := bizGet(c)
	if !b.admin() && b.Root.Type != "group" && b.Root.Type != "region" {
		resp.Fail(c, 403, "仅集团或区域级权限可新增厂站")
		return
	}
	var in t29b3PlantIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.ShortName = strings.TrimSpace(in.ShortName)
	if in.Name == "" {
		resp.Fail(c, 400, "厂站全称必填")
		return
	}
	if in.ShortName == "" {
		in.ShortName = in.Name
	}
	if in.Capacity < 0 {
		resp.Fail(c, 400, "设计规模不能为负数")
		return
	}
	if in.Status == "" {
		in.Status = "running"
	}
	parentID := in.ParentOrgID
	var parentOrg model.Org
	if parentID > 0 {
		if h.DB.Where("id = ? AND path LIKE ?", parentID, b.sc.RootPath+"%").First(&parentOrg).Error != nil {
			resp.Fail(c, 403, "所选上级组织不在权限范围内")
			return
		}
	} else {
		// 优先挂在当前权限根下第一个 region，若无则挂在当前 Root 下
		if err := h.DB.Where("path LIKE ? AND type = ?", b.sc.RootPath+"%", "region").Order("id").First(&parentOrg).Error; err != nil {
			parentOrg = b.Root
		}
	}
	code := strings.TrimSpace(in.Code)
	if code == "" {
		code = fmt.Sprintf("P-%d", time.Now().Unix()%100000)
	}
	var dup int64
	h.DB.Model(&model.Org{}).Where("code = ?", code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, 400, "组织/厂站编码已存在")
		return
	}
	var pl model.Plant
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		org := model.Org{ParentID: parentOrg.ID, Code: code, Name: in.Name, Type: "plant", Lng: in.Lng, Lat: in.Lat}
		if err := tx.Create(&org).Error; err != nil {
			return err
		}
		org.Path = fmt.Sprintf("%s%d/", parentOrg.Path, org.ID)
		if err := tx.Model(&org).Update("path", org.Path).Error; err != nil {
			return err
		}
		pl = model.Plant{
			OrgID: org.ID, Name: in.Name, ShortName: in.ShortName, Capacity: in.Capacity,
			Process: strings.TrimSpace(in.Process), Standard: strings.TrimSpace(in.Standard),
			District: strings.TrimSpace(in.District), BuiltYear: in.BuiltYear, Status: in.Status,
			SludgeRoute: strings.TrimSpace(in.SludgeRoute),
		}
		if err := tx.Create(&pl).Error; err != nil {
			return err
		}
		fac := in.FacilityType
		if fac == "" {
			fac = "wastewater"
		}
		return h.t29b3SaveBinding(tx, T29B3AssetBinding{
			AssetType: "plant", AssetID: pl.ID, PlantID: pl.ID, AssetCode: code, AssetName: pl.Name,
			FacilityType: fac, ModelRef: strings.TrimSpace(in.ModelRef),
			SceneCode: t29b3Fallback(in.SceneCode, t29b3DefaultScene["plant"]),
			GisLayer:  t29b3Fallback(in.GisLayer, t29b3DefaultLayer["plant"]),
			GisObjectID: strings.TrimSpace(in.GisObjectID), Lng: in.Lng, Lat: in.Lat, Source: "manual",
		})
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	mw.InvalidateScopeCache()
	resp.OK(c, pl)
}

func (h *H) t29b3PlantUpdate(c *gin.Context) {
	sc := mw.Get(c)
	pid, err := strconv.Atoi(c.Param("id"))
	if err != nil || !t29b3HasPlant(sc.PlantIDs, uint(pid)) {
		resp.Fail(c, 403, "无权修改该厂站")
		return
	}
	var pl model.Plant
	if h.DB.First(&pl, pid).Error != nil {
		resp.Fail(c, 404, "厂站不存在")
		return
	}
	var in t29b3PlantIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		resp.Fail(c, 400, "厂站名称必填")
		return
	}
	if in.Capacity < 0 {
		resp.Fail(c, 400, "设计规模不能为负数")
		return
	}
	pl.Name = strings.TrimSpace(in.Name)
	pl.ShortName = t29b3Fallback(in.ShortName, pl.Name)
	pl.Capacity = in.Capacity
	pl.Process = strings.TrimSpace(in.Process)
	pl.Standard = strings.TrimSpace(in.Standard)
	pl.District = strings.TrimSpace(in.District)
	pl.BuiltYear = in.BuiltYear
	pl.Status = t29b3Fallback(in.Status, pl.Status)
	pl.SludgeRoute = strings.TrimSpace(in.SludgeRoute)

	err = h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&pl).Error; err != nil {
			return err
		}
		var org model.Org
		if pl.OrgID > 0 && tx.First(&org, pl.OrgID).Error == nil {
			tx.Model(&org).Updates(map[string]any{"name": pl.Name, "lng": in.Lng, "lat": in.Lat})
		}
		return h.t29b3SaveBinding(tx, T29B3AssetBinding{
			AssetType: "plant", AssetID: pl.ID, PlantID: pl.ID, AssetCode: org.Code, AssetName: pl.Name,
			FacilityType: in.FacilityType, ModelRef: strings.TrimSpace(in.ModelRef),
			SceneCode: t29b3Fallback(in.SceneCode, t29b3DefaultScene["plant"]),
			GisLayer:  t29b3Fallback(in.GisLayer, t29b3DefaultLayer["plant"]),
			GisObjectID: strings.TrimSpace(in.GisObjectID), Lng: in.Lng, Lat: in.Lat, Source: "manual",
		})
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, pl)
}

func (h *H) t29b3PlantDelete(c *gin.Context) {
	sc := mw.Get(c)
	pid, err := strconv.Atoi(c.Param("id"))
	if err != nil || !t29b3HasPlant(sc.PlantIDs, uint(pid)) {
		resp.Fail(c, 403, "无权删除该厂站")
		return
	}
	var pl model.Plant
	if h.DB.First(&pl, pid).Error != nil {
		resp.Fail(c, 404, "厂站不存在")
		return
	}
	var devCnt, pumpCnt, pipeCnt int64
	h.DB.Model(&model.Device{}).Where("plant_id = ?", pl.ID).Count(&devCnt)
	h.DB.Model(&model.PumpStation{}).Where("plant_id = ?", pl.ID).Count(&pumpCnt)
	h.DB.Model(&model.PipeSegment{}).Where("plant_id = ?", pl.ID).Count(&pipeCnt)
	if devCnt+pumpCnt+pipeCnt > 0 {
		resp.Fail(c, 400, fmt.Sprintf("该厂站下仍有设备(%d)/泵站(%d)/管段(%d)，请先清理后再删除", devCnt, pumpCnt, pipeCnt))
		return
	}
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		tx.Where("asset_type = ? AND asset_id = ?", "plant", pl.ID).Delete(&T29B3AssetBinding{})
		if err := tx.Delete(&pl).Error; err != nil {
			return err
		}
		if pl.OrgID > 0 {
			tx.Delete(&model.Org{}, pl.OrgID)
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	mw.InvalidateScopeCache()
	resp.OK(c, gin.H{"deleted": pl.ID})
}

// ---------------------------------------------------------------- 泵站 / 管段 / 检查井 / 排口 / 分区 CRUD

type t29b3PumpRow struct {
	model.PumpStation
	PlantName    string `json:"plantName"`
	FacilityType string `json:"facilityType"`
	ModelRef     string `json:"modelRef"`
	SceneCode    string `json:"sceneCode"`
	GisLayer     string `json:"gisLayer"`
	GisObjectID  string `json:"gisObjectId"`
}

func (h *H) t29b3PumpList(c *gin.Context) {
	ids, ok := t29b3Scope(c)
	if !ok {
		return
	}
	if len(ids) == 0 {
		t29b3EmptyScopeList(c)
		return
	}
	q := h.DB.Model(&model.PumpStation{}).Where("plant_id IN ?", ids)
	for _, f := range [][2]string{{"kind", "kind"}, {"status", "status"}} {
		if v := strings.TrimSpace(c.Query(f[0])); v != "" {
			q = q.Where(f[1]+" = ?", v)
		}
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("code LIKE ? OR name LIKE ?", lk, lk)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var rows []model.PumpStation
	q.Order("plant_id, id").Offset((page - 1) * size).Limit(size).Find(&rows)
	rowIDs := make([]uint, 0, len(rows))
	for _, x := range rows {
		rowIDs = append(rowIDs, x.ID)
	}
	binds := h.t29b3BindMap("pump", rowIDs)
	pNames := h.plantNames(ids)
	out := make([]t29b3PumpRow, 0, len(rows))
	for _, x := range rows {
		b := binds[x.ID]
		out = append(out, t29b3PumpRow{
			PumpStation: x, PlantName: pNames[x.PlantID],
			FacilityType: b.FacilityType, ModelRef: b.ModelRef, SceneCode: b.SceneCode,
			GisLayer: b.GisLayer, GisObjectID: b.GisObjectID,
		})
	}
	resp.OK(c, resp.Page{List: out, Total: total})
}

type t29b3PumpIn struct {
	PlantID      uint    `json:"plantId"`
	ZoneID       uint    `json:"zoneId"`
	Code         string  `json:"code"`
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	Capacity     float64 `json:"capacity"`
	PumpCount    int     `json:"pumpCount"`
	Lng          float64 `json:"lng"`
	Lat          float64 `json:"lat"`
	Status       string  `json:"status"`
	Level        float64 `json:"level"`
	Unmanned     bool    `json:"unmanned"`
	FacilityType string  `json:"facilityType"`
	ModelRef     string  `json:"modelRef"`
	SceneCode    string  `json:"sceneCode"`
	GisLayer     string  `json:"gisLayer"`
	GisObjectID  string  `json:"gisObjectId"`
}

func (h *H) t29b3PumpCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t29b3PumpIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if !t29b3HasPlant(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, 403, "无权操作该厂站泵站")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Code = strings.TrimSpace(in.Code)
	if in.Name == "" {
		resp.Fail(c, 400, "泵站名称必填")
		return
	}
	if in.Code == "" {
		in.Code = fmt.Sprintf("PS%02d-%04d", in.PlantID, time.Now().Unix()%10000)
	}
	var dup int64
	h.DB.Model(&model.PumpStation{}).Where("code = ?", in.Code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, 400, "泵站编码已存在")
		return
	}
	ps := model.PumpStation{
		PlantID: in.PlantID, ZoneID: in.ZoneID, Code: in.Code, Name: in.Name,
		Kind: t29b3Fallback(in.Kind, "sewage"), Capacity: in.Capacity, PumpCount: in.PumpCount,
		Lng: in.Lng, Lat: in.Lat, Status: t29b3Fallback(in.Status, "running"), Level: in.Level, Unmanned: in.Unmanned,
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&ps).Error; err != nil {
			return err
		}
		return h.t29b3SaveBinding(tx, T29B3AssetBinding{
			AssetType: "pump", AssetID: ps.ID, PlantID: ps.PlantID, AssetCode: ps.Code, AssetName: ps.Name,
			FacilityType: t29b3Fallback(in.FacilityType, "drainage"),
			ModelRef:     strings.TrimSpace(in.ModelRef),
			SceneCode:    t29b3Fallback(in.SceneCode, t29b3DefaultScene["pump"]),
			GisLayer:     t29b3Fallback(in.GisLayer, t29b3DefaultLayer["pump"]),
			GisObjectID:  strings.TrimSpace(in.GisObjectID), Lng: ps.Lng, Lat: ps.Lat, Source: "manual",
		})
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, ps)
}

func (h *H) t29b3PumpUpdate(c *gin.Context) {
	sc := mw.Get(c)
	var ps model.PumpStation
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&ps).Error != nil {
		resp.Fail(c, 404, "泵站不存在或无权操作")
		return
	}
	var in t29b3PumpIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if in.PlantID == 0 {
		in.PlantID = ps.PlantID
	}
	if !t29b3HasPlant(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, 403, "无权归属到目标厂站")
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		resp.Fail(c, 400, "泵站名称必填")
		return
	}
	if code := strings.TrimSpace(in.Code); code != "" && code != ps.Code {
		var dup int64
		h.DB.Model(&model.PumpStation{}).Where("code = ? AND id <> ?", code, ps.ID).Count(&dup)
		if dup > 0 {
			resp.Fail(c, 400, "泵站编码已存在")
			return
		}
		ps.Code = code
	}
	ps.PlantID, ps.ZoneID, ps.Name = in.PlantID, in.ZoneID, strings.TrimSpace(in.Name)
	ps.Kind = t29b3Fallback(in.Kind, ps.Kind)
	ps.Capacity, ps.PumpCount, ps.Lng, ps.Lat = in.Capacity, in.PumpCount, in.Lng, in.Lat
	ps.Status, ps.Level, ps.Unmanned = t29b3Fallback(in.Status, ps.Status), in.Level, in.Unmanned

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&ps).Error; err != nil {
			return err
		}
		return h.t29b3SaveBinding(tx, T29B3AssetBinding{
			AssetType: "pump", AssetID: ps.ID, PlantID: ps.PlantID, AssetCode: ps.Code, AssetName: ps.Name,
			FacilityType: t29b3Fallback(in.FacilityType, "drainage"),
			ModelRef:     strings.TrimSpace(in.ModelRef),
			SceneCode:    t29b3Fallback(in.SceneCode, t29b3DefaultScene["pump"]),
			GisLayer:     t29b3Fallback(in.GisLayer, t29b3DefaultLayer["pump"]),
			GisObjectID:  strings.TrimSpace(in.GisObjectID), Lng: ps.Lng, Lat: ps.Lat, Source: "manual",
		})
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, ps)
}

func (h *H) t29b3PumpDelete(c *gin.Context) {
	sc := mw.Get(c)
	var ps model.PumpStation
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&ps).Error != nil {
		resp.Fail(c, 404, "泵站不存在或无权操作")
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		tx.Where("asset_type = ? AND asset_id = ?", "pump", ps.ID).Delete(&T29B3AssetBinding{})
		return tx.Delete(&ps).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, gin.H{"deleted": ps.ID})
}

// ---- 管段 CRUD

type t29b3PipeRow struct {
	model.PipeSegment
	PlantName   string `json:"plantName"`
	ModelRef    string `json:"modelRef"`
	SceneCode   string `json:"sceneCode"`
	GisLayer    string `json:"gisLayer"`
	GisObjectID string `json:"gisObjectId"`
}

func (h *H) t29b3PipeList(c *gin.Context) {
	ids, ok := t29b3Scope(c)
	if !ok {
		return
	}
	if len(ids) == 0 {
		t29b3EmptyScopeList(c)
		return
	}
	q := h.DB.Model(&model.PipeSegment{}).Where("plant_id IN ?", ids)
	for _, f := range [][2]string{{"kind", "kind"}, {"road", "road"}} {
		if v := strings.TrimSpace(c.Query(f[0])); v != "" {
			q = q.Where(f[1]+" = ?", v)
		}
	}
	if v := strings.TrimSpace(c.Query("zoneId")); v != "" {
		if zid, err := strconv.Atoi(v); err == nil && zid > 0 {
			q = q.Where("zone_id = ?", zid)
		}
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("code LIKE ? OR road LIKE ? OR material LIKE ?", lk, lk, lk)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var rows []model.PipeSegment
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&rows)
	rowIDs := make([]uint, 0, len(rows))
	for _, x := range rows {
		rowIDs = append(rowIDs, x.ID)
	}
	binds := h.t29b3BindMap("pipe", rowIDs)
	pNames := h.plantNames(ids)
	out := make([]t29b3PipeRow, 0, len(rows))
	for _, x := range rows {
		b := binds[x.ID]
		out = append(out, t29b3PipeRow{
			PipeSegment: x, PlantName: pNames[x.PlantID],
			ModelRef: b.ModelRef, SceneCode: b.SceneCode, GisLayer: b.GisLayer, GisObjectID: b.GisObjectID,
		})
	}
	resp.OK(c, resp.Page{List: out, Total: total})
}

type t29b3PipeIn struct {
	PlantID      uint    `json:"plantId"`
	ZoneID       uint    `json:"zoneId"`
	Code         string  `json:"code"`
	Kind         string  `json:"kind"`
	UpID         uint    `json:"upId"`
	DownID       uint    `json:"downId"`
	Lng1         float64 `json:"lng1"`
	Lat1         float64 `json:"lat1"`
	Lng2         float64 `json:"lng2"`
	Lat2         float64 `json:"lat2"`
	Diameter     int     `json:"diameter"`
	Length       float64 `json:"length"`
	Slope        float64 `json:"slope"`
	Material     string  `json:"material"`
	PressureMain bool    `json:"pressureMain"`
	BuiltYear    int     `json:"builtYear"`
	Road         string  `json:"road"`
	CCTVGrade    int     `json:"cctvGrade"`
	Defect       string  `json:"defect"`
	Risk         float64 `json:"risk"`
	ModelRef     string  `json:"modelRef"`
	SceneCode    string  `json:"sceneCode"`
	GisLayer     string  `json:"gisLayer"`
	GisObjectID  string  `json:"gisObjectId"`
}

func (h *H) t29b3PipeCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t29b3PipeIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if !t29b3HasPlant(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, 403, "无权操作该厂站管段")
		return
	}
	if in.Diameter <= 0 || in.Length < 0 {
		resp.Fail(c, 400, "管径须大于 0，长度不能为负数")
		return
	}
	in.Code = strings.TrimSpace(in.Code)
	if in.Code == "" {
		in.Code = fmt.Sprintf("PIPE%02d-%04d", in.PlantID, time.Now().Unix()%10000)
	}
	seg := model.PipeSegment{
		PlantID: in.PlantID, ZoneID: in.ZoneID, Code: in.Code, Kind: t29b3Fallback(in.Kind, "WS"),
		UpID: in.UpID, DownID: in.DownID, Lng1: in.Lng1, Lat1: in.Lat1, Lng2: in.Lng2, Lat2: in.Lat2,
		Diameter: in.Diameter, Length: in.Length, Slope: in.Slope, Material: t29b3Fallback(in.Material, "HDPE"),
		PressureMain: in.PressureMain, BuiltYear: in.BuiltYear, Road: strings.TrimSpace(in.Road),
		CCTVGrade: in.CCTVGrade, Defect: strings.TrimSpace(in.Defect), Risk: in.Risk,
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&seg).Error; err != nil {
			return err
		}
		if strings.TrimSpace(in.ModelRef) != "" || strings.TrimSpace(in.GisObjectID) != "" {
			return h.t29b3SaveBinding(tx, T29B3AssetBinding{
				AssetType: "pipe", AssetID: seg.ID, PlantID: seg.PlantID, AssetCode: seg.Code, AssetName: seg.Road + " " + seg.Code,
				FacilityType: "drainage", ModelRef: strings.TrimSpace(in.ModelRef),
				SceneCode:   t29b3Fallback(in.SceneCode, t29b3DefaultScene["pipe"]),
				GisLayer:    t29b3Fallback(in.GisLayer, t29b3DefaultLayer["pipe"]),
				GisObjectID: strings.TrimSpace(in.GisObjectID), Lng: seg.Lng1, Lat: seg.Lat1, Source: "manual",
			})
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, seg)
}

func (h *H) t29b3PipeUpdate(c *gin.Context) {
	sc := mw.Get(c)
	var seg model.PipeSegment
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&seg).Error != nil {
		resp.Fail(c, 404, "管段不存在或无权操作")
		return
	}
	var in t29b3PipeIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if in.PlantID == 0 {
		in.PlantID = seg.PlantID
	}
	if !t29b3HasPlant(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, 403, "无权归属到目标厂站")
		return
	}
	if in.Diameter <= 0 || in.Length < 0 {
		resp.Fail(c, 400, "管径须大于 0，长度不能为负数")
		return
	}
	seg.PlantID, seg.ZoneID = in.PlantID, in.ZoneID
	seg.Code = t29b3Fallback(in.Code, seg.Code)
	seg.Kind = t29b3Fallback(in.Kind, seg.Kind)
	seg.UpID, seg.DownID = in.UpID, in.DownID
	seg.Lng1, seg.Lat1, seg.Lng2, seg.Lat2 = in.Lng1, in.Lat1, in.Lng2, in.Lat2
	seg.Diameter, seg.Length, seg.Slope = in.Diameter, in.Length, in.Slope
	seg.Material = t29b3Fallback(in.Material, seg.Material)
	seg.PressureMain, seg.BuiltYear, seg.Road = in.PressureMain, in.BuiltYear, strings.TrimSpace(in.Road)
	seg.CCTVGrade, seg.Defect, seg.Risk = in.CCTVGrade, strings.TrimSpace(in.Defect), in.Risk

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&seg).Error; err != nil {
			return err
		}
		if strings.TrimSpace(in.ModelRef) != "" || strings.TrimSpace(in.GisObjectID) != "" {
			return h.t29b3SaveBinding(tx, T29B3AssetBinding{
				AssetType: "pipe", AssetID: seg.ID, PlantID: seg.PlantID, AssetCode: seg.Code, AssetName: seg.Road + " " + seg.Code,
				FacilityType: "drainage", ModelRef: strings.TrimSpace(in.ModelRef),
				SceneCode:   t29b3Fallback(in.SceneCode, t29b3DefaultScene["pipe"]),
				GisLayer:    t29b3Fallback(in.GisLayer, t29b3DefaultLayer["pipe"]),
				GisObjectID: strings.TrimSpace(in.GisObjectID), Lng: seg.Lng1, Lat: seg.Lat1, Source: "manual",
			})
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, seg)
}

func (h *H) t29b3PipeDelete(c *gin.Context) {
	sc := mw.Get(c)
	var seg model.PipeSegment
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&seg).Error != nil {
		resp.Fail(c, 404, "管段不存在或无权操作")
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		tx.Where("asset_type = ? AND asset_id = ?", "pipe", seg.ID).Delete(&T29B3AssetBinding{})
		return tx.Delete(&seg).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, gin.H{"deleted": seg.ID})
}

// ---- 检查井 CRUD

type t29b3ManholeRow struct {
	model.Manhole
	PlantName   string `json:"plantName"`
	ModelRef    string `json:"modelRef"`
	SceneCode   string `json:"sceneCode"`
	GisLayer    string `json:"gisLayer"`
	GisObjectID string `json:"gisObjectId"`
}

func (h *H) t29b3ManholeList(c *gin.Context) {
	ids, ok := t29b3Scope(c)
	if !ok {
		return
	}
	if len(ids) == 0 {
		t29b3EmptyScopeList(c)
		return
	}
	q := h.DB.Model(&model.Manhole{}).Where("plant_id IN ?", ids)
	for _, f := range [][2]string{{"kind", "kind"}, {"status", "status"}} {
		if v := strings.TrimSpace(c.Query(f[0])); v != "" {
			q = q.Where(f[1]+" = ?", v)
		}
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("code LIKE ? OR road LIKE ? OR material LIKE ?", lk, lk, lk)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var rows []model.Manhole
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&rows)
	rowIDs := make([]uint, 0, len(rows))
	for _, x := range rows {
		rowIDs = append(rowIDs, x.ID)
	}
	binds := h.t29b3BindMap("manhole", rowIDs)
	pNames := h.plantNames(ids)
	out := make([]t29b3ManholeRow, 0, len(rows))
	for _, x := range rows {
		b := binds[x.ID]
		out = append(out, t29b3ManholeRow{
			Manhole: x, PlantName: pNames[x.PlantID],
			ModelRef: b.ModelRef, SceneCode: b.SceneCode, GisLayer: b.GisLayer, GisObjectID: b.GisObjectID,
		})
	}
	resp.OK(c, resp.Page{List: out, Total: total})
}

type t29b3ManholeIn struct {
	PlantID     uint    `json:"plantId"`
	ZoneID      uint    `json:"zoneId"`
	Code        string  `json:"code"`
	Kind        string  `json:"kind"`
	Lng         float64 `json:"lng"`
	Lat         float64 `json:"lat"`
	GroundEl    float64 `json:"groundEl"`
	Depth       float64 `json:"depth"`
	Material    string  `json:"material"`
	Road        string  `json:"road"`
	Status      string  `json:"status"`
	ModelRef    string  `json:"modelRef"`
	SceneCode   string  `json:"sceneCode"`
	GisLayer    string  `json:"gisLayer"`
	GisObjectID string  `json:"gisObjectId"`
}

func (h *H) t29b3ManholeCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t29b3ManholeIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if !t29b3HasPlant(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, 403, "无权操作该厂站检查井")
		return
	}
	if in.Depth < 0 {
		resp.Fail(c, 400, "井深不能为负数")
		return
	}
	in.Code = strings.TrimSpace(in.Code)
	if in.Code == "" {
		in.Code = fmt.Sprintf("MH%02d-%04d", in.PlantID, time.Now().Unix()%10000)
	}
	mh := model.Manhole{
		PlantID: in.PlantID, ZoneID: in.ZoneID, Code: in.Code, Kind: t29b3Fallback(in.Kind, "WS"),
		Lng: in.Lng, Lat: in.Lat, GroundEl: in.GroundEl, Depth: in.Depth,
		Material: t29b3Fallback(in.Material, "钢筋混凝土"), Road: strings.TrimSpace(in.Road),
		Status: t29b3Fallback(in.Status, "normal"),
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&mh).Error; err != nil {
			return err
		}
		if strings.TrimSpace(in.ModelRef) != "" || strings.TrimSpace(in.GisObjectID) != "" {
			return h.t29b3SaveBinding(tx, T29B3AssetBinding{
				AssetType: "manhole", AssetID: mh.ID, PlantID: mh.PlantID, AssetCode: mh.Code, AssetName: mh.Road + " " + mh.Code,
				FacilityType: "drainage", ModelRef: strings.TrimSpace(in.ModelRef),
				SceneCode:   t29b3Fallback(in.SceneCode, t29b3DefaultScene["manhole"]),
				GisLayer:    t29b3Fallback(in.GisLayer, t29b3DefaultLayer["manhole"]),
				GisObjectID: strings.TrimSpace(in.GisObjectID), Lng: mh.Lng, Lat: mh.Lat, Elevation: mh.GroundEl, Source: "manual",
			})
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, mh)
}

func (h *H) t29b3ManholeUpdate(c *gin.Context) {
	sc := mw.Get(c)
	var mh model.Manhole
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&mh).Error != nil {
		resp.Fail(c, 404, "检查井不存在或无权操作")
		return
	}
	var in t29b3ManholeIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if in.PlantID == 0 {
		in.PlantID = mh.PlantID
	}
	if !t29b3HasPlant(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, 403, "无权归属到目标厂站")
		return
	}
	if in.Depth < 0 {
		resp.Fail(c, 400, "井深不能为负数")
		return
	}
	mh.PlantID, mh.ZoneID = in.PlantID, in.ZoneID
	mh.Code = t29b3Fallback(in.Code, mh.Code)
	mh.Kind = t29b3Fallback(in.Kind, mh.Kind)
	mh.Lng, mh.Lat, mh.GroundEl, mh.Depth = in.Lng, in.Lat, in.GroundEl, in.Depth
	mh.Material = t29b3Fallback(in.Material, mh.Material)
	mh.Road = strings.TrimSpace(in.Road)
	mh.Status = t29b3Fallback(in.Status, mh.Status)

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&mh).Error; err != nil {
			return err
		}
		if strings.TrimSpace(in.ModelRef) != "" || strings.TrimSpace(in.GisObjectID) != "" {
			return h.t29b3SaveBinding(tx, T29B3AssetBinding{
				AssetType: "manhole", AssetID: mh.ID, PlantID: mh.PlantID, AssetCode: mh.Code, AssetName: mh.Road + " " + mh.Code,
				FacilityType: "drainage", ModelRef: strings.TrimSpace(in.ModelRef),
				SceneCode:   t29b3Fallback(in.SceneCode, t29b3DefaultScene["manhole"]),
				GisLayer:    t29b3Fallback(in.GisLayer, t29b3DefaultLayer["manhole"]),
				GisObjectID: strings.TrimSpace(in.GisObjectID), Lng: mh.Lng, Lat: mh.Lat, Elevation: mh.GroundEl, Source: "manual",
			})
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, mh)
}

func (h *H) t29b3ManholeDelete(c *gin.Context) {
	sc := mw.Get(c)
	var mh model.Manhole
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&mh).Error != nil {
		resp.Fail(c, 404, "检查井不存在或无权操作")
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		tx.Where("asset_type = ? AND asset_id = ?", "manhole", mh.ID).Delete(&T29B3AssetBinding{})
		return tx.Delete(&mh).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, gin.H{"deleted": mh.ID})
}

// ---- 排口 CRUD

type t29b3OutfallRow struct {
	model.Outfall
	PlantName   string `json:"plantName"`
	ModelRef    string `json:"modelRef"`
	SceneCode   string `json:"sceneCode"`
	GisLayer    string `json:"gisLayer"`
	GisObjectID string `json:"gisObjectId"`
}

func (h *H) t29b3OutfallList(c *gin.Context) {
	ids, ok := t29b3Scope(c)
	if !ok {
		return
	}
	if len(ids) == 0 {
		t29b3EmptyScopeList(c)
		return
	}
	q := h.DB.Model(&model.Outfall{}).Where("plant_id IN ?", ids)
	for _, f := range [][2]string{{"kind", "kind"}, {"status", "status"}} {
		if v := strings.TrimSpace(c.Query(f[0])); v != "" {
			q = q.Where(f[1]+" = ?", v)
		}
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("code LIKE ? OR river LIKE ?", lk, lk)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var rows []model.Outfall
	q.Order("plant_id, id").Offset((page - 1) * size).Limit(size).Find(&rows)
	rowIDs := make([]uint, 0, len(rows))
	for _, x := range rows {
		rowIDs = append(rowIDs, x.ID)
	}
	binds := h.t29b3BindMap("outfall", rowIDs)
	pNames := h.plantNames(ids)
	out := make([]t29b3OutfallRow, 0, len(rows))
	for _, x := range rows {
		b := binds[x.ID]
		out = append(out, t29b3OutfallRow{
			Outfall: x, PlantName: pNames[x.PlantID],
			ModelRef: b.ModelRef, SceneCode: b.SceneCode, GisLayer: b.GisLayer, GisObjectID: b.GisObjectID,
		})
	}
	resp.OK(c, resp.Page{List: out, Total: total})
}

type t29b3OutfallIn struct {
	PlantID     uint    `json:"plantId"`
	ZoneID      uint    `json:"zoneId"`
	ManholeID   uint    `json:"manholeId"`
	Code        string  `json:"code"`
	Kind        string  `json:"kind"`
	River       string  `json:"river"`
	Diameter    int     `json:"diameter"`
	Lng         float64 `json:"lng"`
	Lat         float64 `json:"lat"`
	DryFlow     bool    `json:"dryFlow"`
	Status      string  `json:"status"`
	ModelRef    string  `json:"modelRef"`
	SceneCode   string  `json:"sceneCode"`
	GisLayer    string  `json:"gisLayer"`
	GisObjectID string  `json:"gisObjectId"`
}

func (h *H) t29b3OutfallCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t29b3OutfallIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if !t29b3HasPlant(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, 403, "无权操作该厂站排口")
		return
	}
	in.Code = strings.TrimSpace(in.Code)
	if in.Code == "" {
		in.Code = fmt.Sprintf("OF%02d-%04d", in.PlantID, time.Now().Unix()%10000)
	}
	var dup int64
	h.DB.Model(&model.Outfall{}).Where("code = ?", in.Code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, 400, "排口编码已存在")
		return
	}
	of := model.Outfall{
		PlantID: in.PlantID, ZoneID: in.ZoneID, ManholeID: in.ManholeID, Code: in.Code,
		Kind: t29b3Fallback(in.Kind, "rain"), River: strings.TrimSpace(in.River), Diameter: in.Diameter,
		Lng: in.Lng, Lat: in.Lat, DryFlow: in.DryFlow, Status: t29b3Fallback(in.Status, "normal"),
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&of).Error; err != nil {
			return err
		}
		return h.t29b3SaveBinding(tx, T29B3AssetBinding{
			AssetType: "outfall", AssetID: of.ID, PlantID: of.PlantID, AssetCode: of.Code, AssetName: of.River + "排口",
			FacilityType: "drainage", ModelRef: strings.TrimSpace(in.ModelRef),
			SceneCode:   t29b3Fallback(in.SceneCode, t29b3DefaultScene["outfall"]),
			GisLayer:    t29b3Fallback(in.GisLayer, t29b3DefaultLayer["outfall"]),
			GisObjectID: strings.TrimSpace(in.GisObjectID), Lng: of.Lng, Lat: of.Lat, Source: "manual",
		})
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, of)
}

func (h *H) t29b3OutfallUpdate(c *gin.Context) {
	sc := mw.Get(c)
	var of model.Outfall
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&of).Error != nil {
		resp.Fail(c, 404, "排口不存在或无权操作")
		return
	}
	var in t29b3OutfallIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if in.PlantID == 0 {
		in.PlantID = of.PlantID
	}
	if !t29b3HasPlant(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, 403, "无权归属到目标厂站")
		return
	}
	if code := strings.TrimSpace(in.Code); code != "" && code != of.Code {
		var dup int64
		h.DB.Model(&model.Outfall{}).Where("code = ? AND id <> ?", code, of.ID).Count(&dup)
		if dup > 0 {
			resp.Fail(c, 400, "排口编码已存在")
			return
		}
		of.Code = code
	}
	of.PlantID, of.ZoneID, of.ManholeID = in.PlantID, in.ZoneID, in.ManholeID
	of.Kind = t29b3Fallback(in.Kind, of.Kind)
	of.River, of.Diameter, of.Lng, of.Lat, of.DryFlow = strings.TrimSpace(in.River), in.Diameter, in.Lng, in.Lat, in.DryFlow
	of.Status = t29b3Fallback(in.Status, of.Status)

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&of).Error; err != nil {
			return err
		}
		return h.t29b3SaveBinding(tx, T29B3AssetBinding{
			AssetType: "outfall", AssetID: of.ID, PlantID: of.PlantID, AssetCode: of.Code, AssetName: of.River + "排口",
			FacilityType: "drainage", ModelRef: strings.TrimSpace(in.ModelRef),
			SceneCode:   t29b3Fallback(in.SceneCode, t29b3DefaultScene["outfall"]),
			GisLayer:    t29b3Fallback(in.GisLayer, t29b3DefaultLayer["outfall"]),
			GisObjectID: strings.TrimSpace(in.GisObjectID), Lng: of.Lng, Lat: of.Lat, Source: "manual",
		})
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, of)
}

func (h *H) t29b3OutfallDelete(c *gin.Context) {
	sc := mw.Get(c)
	var of model.Outfall
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&of).Error != nil {
		resp.Fail(c, 404, "排口不存在或无权操作")
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		tx.Where("asset_type = ? AND asset_id = ?", "outfall", of.ID).Delete(&T29B3AssetBinding{})
		return tx.Delete(&of).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, gin.H{"deleted": of.ID})
}

// ---- 排水分区 / DMA 分区 CRUD

type t29b3ZoneRow struct {
	model.DrainZone
	PlantName   string `json:"plantName"`
	ModelRef    string `json:"modelRef"`
	SceneCode   string `json:"sceneCode"`
	GisLayer    string `json:"gisLayer"`
	GisObjectID string `json:"gisObjectId"`
}

func (h *H) t29b3ZoneList(c *gin.Context) {
	ids, ok := t29b3Scope(c)
	if !ok {
		return
	}
	if len(ids) == 0 {
		t29b3EmptyScopeList(c)
		return
	}
	q := h.DB.Model(&model.DrainZone{}).Where("plant_id IN ?", ids)
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("code LIKE ? OR name LIKE ? OR district LIKE ?", lk, lk, lk)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var rows []model.DrainZone
	q.Order("plant_id, id").Offset((page - 1) * size).Limit(size).Find(&rows)
	rowIDs := make([]uint, 0, len(rows))
	for _, x := range rows {
		rowIDs = append(rowIDs, x.ID)
	}
	binds := h.t29b3BindMap("zone", rowIDs)
	pNames := h.plantNames(ids)
	out := make([]t29b3ZoneRow, 0, len(rows))
	for _, x := range rows {
		b := binds[x.ID]
		out = append(out, t29b3ZoneRow{
			DrainZone: x, PlantName: pNames[x.PlantID],
			ModelRef: b.ModelRef, SceneCode: b.SceneCode, GisLayer: b.GisLayer, GisObjectID: b.GisObjectID,
		})
	}
	resp.OK(c, resp.Page{List: out, Total: total})
}

type t29b3ZoneIn struct {
	PlantID     uint    `json:"plantId"`
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	District    string  `json:"district"`
	AreaKm2     float64 `json:"areaKm2"`
	Lng         float64 `json:"lng"`
	Lat         float64 `json:"lat"`
	ModelRef    string  `json:"modelRef"`
	SceneCode   string  `json:"sceneCode"`
	GisLayer    string  `json:"gisLayer"`
	GisObjectID string  `json:"gisObjectId"`
}

func (h *H) t29b3ZoneCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t29b3ZoneIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if !t29b3HasPlant(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, 403, "无权操作该厂站分区")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || in.AreaKm2 < 0 {
		resp.Fail(c, 400, "分区名称必填且面积不能为负")
		return
	}
	in.Code = strings.TrimSpace(in.Code)
	if in.Code == "" {
		in.Code = fmt.Sprintf("ZN%02d-%04d", in.PlantID, time.Now().Unix()%10000)
	}
	var dup int64
	h.DB.Model(&model.DrainZone{}).Where("code = ?", in.Code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, 400, "分区编码已存在")
		return
	}
	zn := model.DrainZone{
		PlantID: in.PlantID, Code: in.Code, Name: in.Name,
		District: strings.TrimSpace(in.District), AreaKm2: in.AreaKm2, Lng: in.Lng, Lat: in.Lat,
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&zn).Error; err != nil {
			return err
		}
		return h.t29b3SaveBinding(tx, T29B3AssetBinding{
			AssetType: "zone", AssetID: zn.ID, PlantID: zn.PlantID, AssetCode: zn.Code, AssetName: zn.Name,
			FacilityType: "drainage", ModelRef: strings.TrimSpace(in.ModelRef),
			SceneCode:   t29b3Fallback(in.SceneCode, t29b3DefaultScene["zone"]),
			GisLayer:    t29b3Fallback(in.GisLayer, t29b3DefaultLayer["zone"]),
			GisObjectID: strings.TrimSpace(in.GisObjectID), Lng: zn.Lng, Lat: zn.Lat, Source: "manual",
		})
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, zn)
}

func (h *H) t29b3ZoneUpdate(c *gin.Context) {
	sc := mw.Get(c)
	var zn model.DrainZone
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&zn).Error != nil {
		resp.Fail(c, 404, "分区不存在或无权操作")
		return
	}
	var in t29b3ZoneIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if in.PlantID == 0 {
		in.PlantID = zn.PlantID
	}
	if !t29b3HasPlant(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, 403, "无权归属到目标厂站")
		return
	}
	if strings.TrimSpace(in.Name) == "" || in.AreaKm2 < 0 {
		resp.Fail(c, 400, "分区名称必填且面积不能为负")
		return
	}
	if code := strings.TrimSpace(in.Code); code != "" && code != zn.Code {
		var dup int64
		h.DB.Model(&model.DrainZone{}).Where("code = ? AND id <> ?", code, zn.ID).Count(&dup)
		if dup > 0 {
			resp.Fail(c, 400, "分区编码已存在")
			return
		}
		zn.Code = code
	}
	zn.PlantID, zn.Name, zn.District, zn.AreaKm2, zn.Lng, zn.Lat = in.PlantID, strings.TrimSpace(in.Name), strings.TrimSpace(in.District), in.AreaKm2, in.Lng, in.Lat

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&zn).Error; err != nil {
			return err
		}
		return h.t29b3SaveBinding(tx, T29B3AssetBinding{
			AssetType: "zone", AssetID: zn.ID, PlantID: zn.PlantID, AssetCode: zn.Code, AssetName: zn.Name,
			FacilityType: "drainage", ModelRef: strings.TrimSpace(in.ModelRef),
			SceneCode:   t29b3Fallback(in.SceneCode, t29b3DefaultScene["zone"]),
			GisLayer:    t29b3Fallback(in.GisLayer, t29b3DefaultLayer["zone"]),
			GisObjectID: strings.TrimSpace(in.GisObjectID), Lng: zn.Lng, Lat: zn.Lat, Source: "manual",
		})
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, zn)
}

func (h *H) t29b3ZoneDelete(c *gin.Context) {
	sc := mw.Get(c)
	var zn model.DrainZone
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&zn).Error != nil {
		resp.Fail(c, 404, "分区不存在或无权操作")
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		tx.Where("asset_type = ? AND asset_id = ?", "zone", zn.ID).Delete(&T29B3AssetBinding{})
		return tx.Delete(&zn).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, gin.H{"deleted": zn.ID})
}

// ---------------------------------------------------------------- 3D / GIS 关联键映射

func (h *H) t29b3BindingList(c *gin.Context) {
	ids, ok := t29b3Scope(c)
	if !ok {
		return
	}
	if len(ids) == 0 {
		t29b3EmptyScopeList(c)
		return
	}
	q := h.DB.Model(&T29B3AssetBinding{}).Where("plant_id IN ?", ids)
	if at := strings.TrimSpace(c.Query("assetType")); at != "" {
		q = q.Where("asset_type = ?", at)
	}
	if ft := strings.TrimSpace(c.Query("facilityType")); ft != "" {
		q = q.Where("facility_type = ?", ft)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("asset_code LIKE ? OR asset_name LIKE ? OR model_ref LIKE ? OR gis_object_id LIKE ?", lk, lk, lk, lk)
	}
	switch c.Query("bound") {
	case "1":
		q = q.Where("model_ref <> '' AND gis_object_id <> ''")
	case "0":
		q = q.Where("model_ref = '' OR gis_object_id = ''")
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var list []T29B3AssetBinding
	q.Order("asset_type, plant_id, asset_id").Offset((page - 1) * size).Limit(size).Find(&list)
	pNames := h.plantNames(ids)
	type row struct {
		T29B3AssetBinding
		PlantName     string `json:"plantName"`
		AssetTypeName string `json:"assetTypeName"`
		FacilityName  string `json:"facilityName"`
	}
	out := make([]row, 0, len(list))
	for _, b := range list {
		out = append(out, row{
			T29B3AssetBinding: b,
			PlantName:         pNames[b.PlantID],
			AssetTypeName:     t29b3AssetTypes[b.AssetType],
			FacilityName:      t29b3FacilitySet[b.FacilityType],
		})
	}
	resp.OK(c, resp.Page{List: out, Total: total})
}

func (h *H) t29b3LookupAsset(assetType string, assetID uint, ids []uint) (plantID uint, code, name string, lng, lat float64, ok bool) {
	switch assetType {
	case "device":
		var d model.Device
		if h.DB.Where("id = ? AND plant_id IN ?", assetID, ids).First(&d).Error == nil {
			return d.PlantID, d.Code, d.Name, 0, 0, true
		}
	case "plant":
		var p model.Plant
		if h.DB.Where("id = ? AND id IN ?", assetID, ids).First(&p).Error == nil {
			var o model.Org
			h.DB.Limit(1).Find(&o, p.OrgID)
			return p.ID, o.Code, p.Name, o.Lng, o.Lat, true
		}
	case "pump":
		var ps model.PumpStation
		if h.DB.Where("id = ? AND plant_id IN ?", assetID, ids).First(&ps).Error == nil {
			return ps.PlantID, ps.Code, ps.Name, ps.Lng, ps.Lat, true
		}
	case "pipe":
		var seg model.PipeSegment
		if h.DB.Where("id = ? AND plant_id IN ?", assetID, ids).First(&seg).Error == nil {
			return seg.PlantID, seg.Code, seg.Road + " " + seg.Code, seg.Lng1, seg.Lat1, true
		}
	case "manhole":
		var mh model.Manhole
		if h.DB.Where("id = ? AND plant_id IN ?", assetID, ids).First(&mh).Error == nil {
			return mh.PlantID, mh.Code, mh.Road + " " + mh.Code, mh.Lng, mh.Lat, true
		}
	case "outfall":
		var of model.Outfall
		if h.DB.Where("id = ? AND plant_id IN ?", assetID, ids).First(&of).Error == nil {
			return of.PlantID, of.Code, of.River + "排口", of.Lng, of.Lat, true
		}
	case "zone":
		var zn model.DrainZone
		if h.DB.Where("id = ? AND plant_id IN ?", assetID, ids).First(&zn).Error == nil {
			return zn.PlantID, zn.Code, zn.Name, zn.Lng, zn.Lat, true
		}
	}
	return 0, "", "", 0, 0, false
}

func (h *H) t29b3BindingUpsert(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		AssetType    string  `json:"assetType"`
		AssetID      uint    `json:"assetId"`
		FacilityType string  `json:"facilityType"`
		ModelRef     string  `json:"modelRef"`
		SceneCode    string  `json:"sceneCode"`
		GisLayer     string  `json:"gisLayer"`
		GisObjectID  string  `json:"gisObjectId"`
		Lng          float64 `json:"lng"`
		Lat          float64 `json:"lat"`
		Elevation    float64 `json:"elevation"`
		Remark       string  `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if t29b3AssetTypes[in.AssetType] == "" || in.AssetID == 0 {
		resp.Fail(c, 400, "无效的资产类型或资产 ID")
		return
	}
	if in.FacilityType != "" && t29b3FacilitySet[in.FacilityType] == "" {
		resp.Fail(c, 400, "无效的设施分类")
		return
	}
	pid, code, name, defLng, defLat, ok := h.t29b3LookupAsset(in.AssetType, in.AssetID, sc.PlantIDs)
	if !ok {
		resp.Fail(c, 404, "资产不存在或无权操作")
		return
	}
	lng, lat := in.Lng, in.Lat
	if lng == 0 {
		lng = defLng
	}
	if lat == 0 {
		lat = defLat
	}
	b := T29B3AssetBinding{
		AssetType: in.AssetType, AssetID: in.AssetID, PlantID: pid, AssetCode: code, AssetName: name,
		FacilityType: in.FacilityType, ModelRef: strings.TrimSpace(in.ModelRef),
		SceneCode:   t29b3Fallback(in.SceneCode, t29b3DefaultScene[in.AssetType]),
		GisLayer:    t29b3Fallback(in.GisLayer, t29b3DefaultLayer[in.AssetType]),
		GisObjectID: strings.TrimSpace(in.GisObjectID), Lng: lng, Lat: lat, Elevation: in.Elevation,
		Source: "manual", Remark: strings.TrimSpace(in.Remark),
	}
	if err := h.t29b3SaveBinding(h.DB, b); err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, b)
}

func (h *H) t29b3BindingDelete(c *gin.Context) {
	sc := mw.Get(c)
	var b T29B3AssetBinding
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&b).Error != nil {
		resp.Fail(c, 404, "关联记录不存在或无权操作")
		return
	}
	if err := h.DB.Delete(&b).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, gin.H{"deleted": b.ID})
}

func (h *H) t29b3BindingBatch(c *gin.Context) {
	ids, ok := t29b3Scope(c)
	if !ok {
		return
	}
	if len(ids) == 0 {
		resp.OK(c, gin.H{"updated": 0})
		return
	}
	var in struct {
		AssetType string `json:"assetType"`
	}
	_ = c.ShouldBindJSON(&in)
	updated := 0
	// 为缺失关联键的设备自动补全默认 3D/GIS 关联键
	if in.AssetType == "" || in.AssetType == "device" {
		var devs []model.Device
		h.DB.Where("plant_id IN ?", ids).Find(&devs)
		devIDs := make([]uint, 0, len(devs))
		for _, d := range devs {
			devIDs = append(devIDs, d.ID)
		}
		existing := h.t29b3BindMap("device", devIDs)
		for _, d := range devs {
			b := existing[d.ID]
			if b.ModelRef != "" && b.GisObjectID != "" {
				continue
			}
			if b.ModelRef == "" {
				b.ModelRef = fmt.Sprintf("dev_%s", d.Code)
			}
			if b.GisObjectID == "" {
				b.GisObjectID = fmt.Sprintf("GIS-DEV-%05d", d.ID)
			}
			b.AssetType, b.AssetID, b.PlantID, b.AssetCode, b.AssetName = "device", d.ID, d.PlantID, d.Code, d.Name
			b.SceneCode = t29b3Fallback(b.SceneCode, t29b3DefaultScene["device"])
			b.GisLayer = t29b3Fallback(b.GisLayer, t29b3DefaultLayer["device"])
			if b.Source == "" {
				b.Source = "backfill"
			}
			if h.t29b3SaveBinding(h.DB, b) == nil {
				updated++
			}
		}
	}
	resp.OK(c, gin.H{"updated": updated})
}

// ---------------------------------------------------------------- 备品备件 CRUD 与低库存一键转请购

type t29b3SpareIn struct {
	PlantID   uint    `json:"plantId"`
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Spec      string  `json:"spec"`
	Category  string  `json:"category"`
	DeviceCat string  `json:"deviceCat"`
	Unit      string  `json:"unit"`
	Stock     float64 `json:"stock"`
	SafeStock float64 `json:"safeStock"`
	Price     float64 `json:"price"`
	Location  string  `json:"location"`
	Supplier  string  `json:"supplier"`
	LeadDays  int     `json:"leadDays"`
}

func (h *H) t29b3SpareCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t29b3SpareIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if !t29b3HasPlant(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, 403, "无权操作该厂站备件")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Unit = strings.TrimSpace(in.Unit)
	if in.Name == "" || in.Unit == "" {
		resp.Fail(c, 400, "备件名称和单位必填")
		return
	}
	if in.Stock < 0 || in.SafeStock < 0 || in.Price < 0 || in.LeadDays < 0 {
		resp.Fail(c, 400, "库存、安全库存、单价、采购周期不能为负数")
		return
	}
	in.Code = strings.TrimSpace(in.Code)
	if in.Code == "" {
		in.Code = fmt.Sprintf("SP%02d-%04d", in.PlantID, time.Now().Unix()%10000)
	}
	var dup int64
	h.DB.Model(&EqSparePart{}).Where("plant_id = ? AND code = ?", in.PlantID, in.Code).Count(&dup)
	if dup > 0 {
		resp.Fail(c, 400, "该厂站下备件编码已存在")
		return
	}
	sp := EqSparePart{
		PlantID: in.PlantID, Code: in.Code, Name: in.Name, Spec: strings.TrimSpace(in.Spec),
		Category: t29b3Fallback(in.Category, "易损件"), DeviceCat: strings.TrimSpace(in.DeviceCat),
		Unit: in.Unit, Stock: in.Stock, SafeStock: in.SafeStock, Price: in.Price,
		Location: strings.TrimSpace(in.Location), Supplier: strings.TrimSpace(in.Supplier), LeadDays: in.LeadDays,
	}
	if err := h.DB.Create(&sp).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, sp)
}

func (h *H) t29b3SpareUpdate(c *gin.Context) {
	sc := mw.Get(c)
	var sp EqSparePart
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&sp).Error != nil {
		resp.Fail(c, 404, "备件不存在或无权操作")
		return
	}
	var in t29b3SpareIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if in.PlantID == 0 {
		in.PlantID = sp.PlantID
	}
	if !t29b3HasPlant(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, 403, "无权归属到目标厂站")
		return
	}
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Unit) == "" {
		resp.Fail(c, 400, "备件名称和单位必填")
		return
	}
	if in.SafeStock < 0 || in.Price < 0 || in.LeadDays < 0 {
		resp.Fail(c, 400, "安全库存、单价、采购周期不能为负数")
		return
	}
	if code := strings.TrimSpace(in.Code); code != "" && code != sp.Code {
		var dup int64
		h.DB.Model(&EqSparePart{}).Where("plant_id = ? AND code = ? AND id <> ?", in.PlantID, code, sp.ID).Count(&dup)
		if dup > 0 {
			resp.Fail(c, 400, "目标厂站下备件编码已存在")
			return
		}
		sp.Code = code
	}
	sp.PlantID = in.PlantID
	sp.Name = strings.TrimSpace(in.Name)
	sp.Spec = strings.TrimSpace(in.Spec)
	sp.Category = t29b3Fallback(in.Category, sp.Category)
	sp.DeviceCat = strings.TrimSpace(in.DeviceCat)
	sp.Unit = strings.TrimSpace(in.Unit)
	sp.SafeStock, sp.Price, sp.Location, sp.Supplier, sp.LeadDays = in.SafeStock, in.Price, strings.TrimSpace(in.Location), strings.TrimSpace(in.Supplier), in.LeadDays
	if err := h.DB.Save(&sp).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, sp)
}

func (h *H) t29b3SpareDelete(c *gin.Context) {
	sc := mw.Get(c)
	var sp EqSparePart
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&sp).Error != nil {
		resp.Fail(c, 404, "备件不存在或无权操作")
		return
	}
	var txnCnt int64
	h.DB.Model(&EqSpareTxn{}).Where("part_id = ?", sp.ID).Count(&txnCnt)
	if txnCnt > 0 && c.Query("force") != "1" {
		resp.Fail(c, 400, fmt.Sprintf("该备件已有 %d 条出入库流水，确认删除请附加 force=1 参数", txnCnt))
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if txnCnt > 0 {
			tx.Where("part_id = ?", sp.ID).Delete(&EqSpareTxn{})
		}
		return tx.Delete(&sp).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, gin.H{"deleted": sp.ID})
}

func (h *H) t29b3SpareToPurchase(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID uint   `json:"plantId"`
		Title   string `json:"title"`
		Reason  string `json:"reason"`
		Items   []struct {
			SpareID uint    `json:"spareId"`
			Qty     float64 `json:"qty"`
			Price   float64 `json:"price"`
		} `json:"items"`
		SpareIDs []uint `json:"spareIds"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	// 收集要转请购的备件条目
	reqQty := map[uint]float64{}
	reqPrice := map[uint]float64{}
	var spareIDs []uint
	for _, it := range in.Items {
		if it.SpareID > 0 {
			spareIDs = append(spareIDs, it.SpareID)
			reqQty[it.SpareID] = it.Qty
			reqPrice[it.SpareID] = it.Price
		}
	}
	for _, id := range in.SpareIDs {
		if id > 0 {
			if _, ok := reqQty[id]; !ok {
				spareIDs = append(spareIDs, id)
			}
		}
	}

	var parts []EqSparePart
	if len(spareIDs) > 0 {
		if len(b.sc.PlantIDs) == 0 {
			resp.Fail(c, 403, "无可用厂站权限")
			return
		}
		h.DB.Where("id IN ? AND plant_id IN ?", spareIDs, b.sc.PlantIDs).Find(&parts)
		if len(parts) == 0 {
			resp.Fail(c, 404, "所选备件不存在或无权操作")
			return
		}
	} else {
		// 未指定 spareIds 时，拉取指定 plantId 或权限内全部低于安全库存的备件
		ids, ok := t29b3Scope(c)
		if !ok {
			return
		}
		if in.PlantID > 0 {
			if !t29b3HasPlant(ids, in.PlantID) {
				resp.Fail(c, 403, "无权访问该厂站")
				return
			}
			ids = []uint{in.PlantID}
		}
		if len(ids) == 0 {
			resp.Fail(c, 400, "暂无可请购的厂站范围")
			return
		}
		h.DB.Where("plant_id IN ? AND stock < safe_stock", ids).Order("plant_id, id").Limit(50).Find(&parts)
		if len(parts) == 0 {
			resp.Fail(c, 400, "当前范围内暂无低于安全库存的备件")
			return
		}
	}

	// 确保采购单表已迁移（防止独立部署顺序下未建表）
	if err := h.DB.AutoMigrate(&BizPurchaseReq{}, &BizPurchaseItem{}); err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}

	// 按 PlantID 分组生成采购申请，保证每张单归属单个厂站
	byPlant := map[uint][]EqSparePart{}
	var plantOrder []uint
	for _, p := range parts {
		if _, exists := byPlant[p.PlantID]; !exists {
			plantOrder = append(plantOrder, p.PlantID)
		}
		byPlant[p.PlantID] = append(byPlant[p.PlantID], p)
	}
	pNames := h.plantNames(b.sc.PlantIDs)
	created := make([]BizPurchaseReq, 0, len(plantOrder))

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		for _, pid := range plantOrder {
			list := byPlant[pid]
			items := make([]BizPurchaseItem, 0, len(list))
			totalAmt := 0.0
			for _, sp := range list {
				qty := reqQty[sp.ID]
				if qty <= 0 {
					gap := sp.SafeStock - sp.Stock
					if gap < 1 {
						gap = 1
					}
					qty = math.Ceil(gap)
				}
				price := sp.Price
				if pOverride, ok := reqPrice[sp.ID]; ok && pOverride >= 0 {
					price = pOverride
				}
				amt := bizR2(qty * price)
				totalAmt += amt
				var matID uint
				if tx.Migrator().HasTable(&BizMaterial{}) {
					var m BizMaterial
					if tx.Where("plant_id = ? AND code = ?", pid, sp.Code).Limit(1).Find(&m); m.ID > 0 {
						matID = m.ID
					}
				}
				items = append(items, BizPurchaseItem{
					MaterialID: matID, Name: sp.Name, Spec: sp.Spec, Unit: sp.Unit,
					Qty: qty, Price: price, Amount: amt,
				})
			}
			title := strings.TrimSpace(in.Title)
			if title == "" {
				pn := pNames[pid]
				if pn == "" {
					pn = fmt.Sprintf("厂站#%d", pid)
				}
				title = fmt.Sprintf("%s 低库存备件补货请购（%d 项）", pn, len(items))
			}
			reason := strings.TrimSpace(in.Reason)
			if reason == "" {
				reason = "设备备品备件低于安全库存，由备件台账一键发起补货请购"
			}
			pr := BizPurchaseReq{
				Code:        fmt.Sprintf("PR%s%02d", bizNow().Format("060102150405"), atomic.AddUint32(&t29b3PrSeq, 1)%100),
				Title:       title,
				PlantID:     pid,
				OrgPath:     h.bizPlantOrgPath(pid),
				Applicant:   b.User.Name,
				ApplicantID: b.User.ID,
				Amount:      bizR2(totalAmt),
				Reason:      reason,
				Status:      "pending_region",
			}
			if err := tx.Create(&pr).Error; err != nil {
				return err
			}
			for i := range items {
				items[i].ReqID = pr.ID
			}
			if err := tx.Create(&items).Error; err != nil {
				return err
			}
			pr.PlantName = pNames[pid]
			pr.StatusName = bizPurchaseStatusName[pr.Status]
			created = append(created, pr)
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	for _, pr := range created {
		if pr.OrgPath != "" && h.DB.Migrator().HasTable(&BizMessage{}) {
			h.bizNotify(pr.OrgPath, b.User.ID, "approve", pr.PlantName+" 备件采购待审批："+pr.Title,
				fmt.Sprintf("%s 发起备件补货请购，金额 ¥%.2f。", b.User.Name, pr.Amount),
				fmt.Sprintf("/biz/material/purchase?id=%d", pr.ID), b.User.Name)
		}
	}
	resp.OK(c, gin.H{"list": created, "count": len(created)})
}

// ---------------------------------------------------------------- 全要素 CSV 导出与批量导入

func (h *H) t29b3AssetExport(c *gin.Context) {
	ids, ok := t29b3Scope(c)
	if !ok {
		return
	}
	assetType := strings.TrimSpace(c.DefaultQuery("assetType", "device"))
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM
	w := csv.NewWriter(&buf)

	switch assetType {
	case "device":
		_ = w.Write([]string{"plantId", "code", "name", "category", "stationType", "facilityType", "model", "maker", "powerKw", "installYear", "critical", "status", "health", "runHours", "modelRef", "sceneCode", "gisLayer", "gisObjectId", "lng", "lat"})
		if len(ids) > 0 {
			var devs []model.Device
			h.DB.Where("plant_id IN ?", ids).Order("plant_id, id").Limit(5000).Find(&devs)
			dids := make([]uint, 0, len(devs))
			for _, d := range devs {
				dids = append(dids, d.ID)
			}
			binds := h.t29b3BindMap("device", dids)
			for _, d := range devs {
				b := binds[d.ID]
				_ = w.Write([]string{
					t29b3FmtUint(d.PlantID), d.Code, d.Name, d.Category, d.StationType, b.FacilityType,
					d.Model, d.Maker, t29b3FmtFloat(d.PowerKW), strconv.Itoa(d.InstallYear), strconv.FormatBool(d.Critical),
					d.Status, t29b3FmtFloat(d.Health), t29b3FmtFloat(d.RunHours),
					b.ModelRef, b.SceneCode, b.GisLayer, b.GisObjectID, t29b3FmtFloat(b.Lng), t29b3FmtFloat(b.Lat),
				})
			}
		}
	case "plant":
		_ = w.Write([]string{"id", "code", "name", "shortName", "capacity", "process", "standard", "district", "builtYear", "status", "sludgeRoute", "facilityType", "modelRef", "gisObjectId", "lng", "lat"})
		if len(ids) > 0 {
			var ps []model.Plant
			h.DB.Where("id IN ?", ids).Order("id").Find(&ps)
			pids := make([]uint, 0, len(ps))
			for _, p := range ps {
				pids = append(pids, p.ID)
			}
			binds := h.t29b3BindMap("plant", pids)
			for _, p := range ps {
				b := binds[p.ID]
				_ = w.Write([]string{
					t29b3FmtUint(p.ID), b.AssetCode, p.Name, p.ShortName, t29b3FmtFloat(p.Capacity), p.Process,
					p.Standard, p.District, strconv.Itoa(p.BuiltYear), p.Status, p.SludgeRoute,
					b.FacilityType, b.ModelRef, b.GisObjectID, t29b3FmtFloat(b.Lng), t29b3FmtFloat(b.Lat),
				})
			}
		}
	case "pump":
		_ = w.Write([]string{"plantId", "code", "name", "kind", "capacity", "pumpCount", "status", "level", "unmanned", "lng", "lat", "modelRef", "gisObjectId"})
		if len(ids) > 0 {
			var ps []model.PumpStation
			h.DB.Where("plant_id IN ?", ids).Order("plant_id, id").Limit(5000).Find(&ps)
			rids := make([]uint, 0, len(ps))
			for _, x := range ps {
				rids = append(rids, x.ID)
			}
			binds := h.t29b3BindMap("pump", rids)
			for _, x := range ps {
				b := binds[x.ID]
				_ = w.Write([]string{
					t29b3FmtUint(x.PlantID), x.Code, x.Name, x.Kind, t29b3FmtFloat(x.Capacity), strconv.Itoa(x.PumpCount),
					x.Status, t29b3FmtFloat(x.Level), strconv.FormatBool(x.Unmanned), t29b3FmtFloat(x.Lng), t29b3FmtFloat(x.Lat),
					b.ModelRef, b.GisObjectID,
				})
			}
		}
	case "pipe":
		_ = w.Write([]string{"plantId", "code", "kind", "diameter", "length", "slope", "material", "road", "builtYear", "cctvGrade", "risk", "lng1", "lat1", "lng2", "lat2", "modelRef", "gisObjectId"})
		if len(ids) > 0 {
			var segs []model.PipeSegment
			h.DB.Where("plant_id IN ?", ids).Order("id").Limit(5000).Find(&segs)
			rids := make([]uint, 0, len(segs))
			for _, x := range segs {
				rids = append(rids, x.ID)
			}
			binds := h.t29b3BindMap("pipe", rids)
			for _, x := range segs {
				b := binds[x.ID]
				_ = w.Write([]string{
					t29b3FmtUint(x.PlantID), x.Code, x.Kind, strconv.Itoa(x.Diameter), t29b3FmtFloat(x.Length), t29b3FmtFloat(x.Slope),
					x.Material, x.Road, strconv.Itoa(x.BuiltYear), strconv.Itoa(x.CCTVGrade), t29b3FmtFloat(x.Risk),
					t29b3FmtFloat(x.Lng1), t29b3FmtFloat(x.Lat1), t29b3FmtFloat(x.Lng2), t29b3FmtFloat(x.Lat2), b.ModelRef, b.GisObjectID,
				})
			}
		}
	case "manhole":
		_ = w.Write([]string{"plantId", "code", "kind", "groundEl", "depth", "material", "road", "status", "lng", "lat", "modelRef", "gisObjectId"})
		if len(ids) > 0 {
			var mhs []model.Manhole
			h.DB.Where("plant_id IN ?", ids).Order("id").Limit(5000).Find(&mhs)
			rids := make([]uint, 0, len(mhs))
			for _, x := range mhs {
				rids = append(rids, x.ID)
			}
			binds := h.t29b3BindMap("manhole", rids)
			for _, x := range mhs {
				b := binds[x.ID]
				_ = w.Write([]string{
					t29b3FmtUint(x.PlantID), x.Code, x.Kind, t29b3FmtFloat(x.GroundEl), t29b3FmtFloat(x.Depth),
					x.Material, x.Road, x.Status, t29b3FmtFloat(x.Lng), t29b3FmtFloat(x.Lat), b.ModelRef, b.GisObjectID,
				})
			}
		}
	case "outfall":
		_ = w.Write([]string{"plantId", "code", "kind", "river", "diameter", "dryFlow", "status", "lng", "lat", "modelRef", "gisObjectId"})
		if len(ids) > 0 {
			var ofs []model.Outfall
			h.DB.Where("plant_id IN ?", ids).Order("id").Limit(5000).Find(&ofs)
			rids := make([]uint, 0, len(ofs))
			for _, x := range ofs {
				rids = append(rids, x.ID)
			}
			binds := h.t29b3BindMap("outfall", rids)
			for _, x := range ofs {
				b := binds[x.ID]
				_ = w.Write([]string{
					t29b3FmtUint(x.PlantID), x.Code, x.Kind, x.River, strconv.Itoa(x.Diameter),
					strconv.FormatBool(x.DryFlow), x.Status, t29b3FmtFloat(x.Lng), t29b3FmtFloat(x.Lat), b.ModelRef, b.GisObjectID,
				})
			}
		}
	case "zone":
		_ = w.Write([]string{"plantId", "code", "name", "district", "areaKm2", "lng", "lat", "modelRef", "gisObjectId"})
		if len(ids) > 0 {
			var zns []model.DrainZone
			h.DB.Where("plant_id IN ?", ids).Order("id").Limit(5000).Find(&zns)
			rids := make([]uint, 0, len(zns))
			for _, x := range zns {
				rids = append(rids, x.ID)
			}
			binds := h.t29b3BindMap("zone", rids)
			for _, x := range zns {
				b := binds[x.ID]
				_ = w.Write([]string{
					t29b3FmtUint(x.PlantID), x.Code, x.Name, x.District, t29b3FmtFloat(x.AreaKm2),
					t29b3FmtFloat(x.Lng), t29b3FmtFloat(x.Lat), b.ModelRef, b.GisObjectID,
				})
			}
		}
	case "spare":
		_ = w.Write([]string{"plantId", "code", "name", "spec", "category", "deviceCat", "unit", "stock", "safeStock", "price", "location", "supplier", "leadDays"})
		if len(ids) > 0 && h.DB.Migrator().HasTable(&EqSparePart{}) {
			var sps []EqSparePart
			h.DB.Where("plant_id IN ?", ids).Order("plant_id, id").Limit(5000).Find(&sps)
			for _, x := range sps {
				_ = w.Write([]string{
					t29b3FmtUint(x.PlantID), x.Code, x.Name, x.Spec, x.Category, x.DeviceCat,
					x.Unit, t29b3FmtFloat(x.Stock), t29b3FmtFloat(x.SafeStock), t29b3FmtFloat(x.Price),
					x.Location, x.Supplier, strconv.Itoa(x.LeadDays),
				})
			}
		}
	default:
		resp.Fail(c, 400, "不支持导出的资产类型："+assetType)
		return
	}
	w.Flush()
	fname := fmt.Sprintf("assets_%s_%s.csv", assetType, bizNow().Format("20060102_150405"))
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}

func (h *H) t29b3AssetImport(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		AssetType string `json:"assetType"`
		CSV       string `json:"csv"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	assetType := strings.TrimSpace(in.AssetType)
	if assetType == "" {
		assetType = "device"
	}
	raw := strings.TrimPrefix(in.CSV, "\uFEFF")
	if strings.TrimSpace(raw) == "" {
		resp.Fail(c, 400, "CSV 内容不能为空")
		return
	}
	r := csv.NewReader(strings.NewReader(raw))
	r.TrimLeadingSpace = true
	header, err := r.Read()
	if err != nil {
		resp.Fail(c, 400, "无法读取 CSV 表头："+err.Error())
		return
	}
	colIdx := map[string]int{}
	for i, col := range header {
		colIdx[strings.TrimSpace(strings.TrimPrefix(col, "\uFEFF"))] = i
	}
	cell := func(row []string, key string) string {
		idx, ok := colIdx[key]
		if !ok || idx < 0 || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	var total, created, updated int
	var errs []string
	rowNo := 1
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		rowNo++
		if err != nil {
			errs = append(errs, fmt.Sprintf("第%d行解析错误: %v", rowNo, err))
			continue
		}
		total++
		pid64, _ := strconv.ParseUint(cell(row, "plantId"), 10, 64)
		pid := uint(pid64)
		if assetType != "plant" && !t29b3HasPlant(sc.PlantIDs, pid) {
			errs = append(errs, fmt.Sprintf("第%d行无权操作厂站 plantId=%d", rowNo, pid))
			continue
		}

		isCreated, msg := h.t29b3ImportOneRow(assetType, pid, sc.PlantIDs, row, cell)
		if msg != "" {
			errs = append(errs, fmt.Sprintf("第%d行: %s", rowNo, msg))
			continue
		}
		if isCreated {
			created++
		} else {
			updated++
		}
	}
	resp.OK(c, gin.H{"total": total, "created": created, "updated": updated, "failed": len(errs), "errors": errs})
}

func (h *H) t29b3ImportOneRow(assetType string, pid uint, allowedPlants []uint, row []string, cell func([]string, string) string) (created bool, errMsg string) {
	code := cell(row, "code")
	name := cell(row, "name")
	modelRef := cell(row, "modelRef")
	gisID := cell(row, "gisObjectId")
	lng, _ := strconv.ParseFloat(cell(row, "lng"), 64)
	lat, _ := strconv.ParseFloat(cell(row, "lat"), 64)

	switch assetType {
	case "plant":
		id64, _ := strconv.ParseUint(cell(row, "id"), 10, 64)
		targetID := uint(id64)
		if targetID == 0 || !t29b3HasPlant(allowedPlants, targetID) {
			return false, "导入厂站需指定权限内的有效 id"
		}
		var pl model.Plant
		if h.DB.First(&pl, targetID).Error != nil {
			return false, "厂站不存在"
		}
		if name != "" {
			pl.Name = name
		}
		if sn := cell(row, "shortName"); sn != "" {
			pl.ShortName = sn
		}
		if capV, err := strconv.ParseFloat(cell(row, "capacity"), 64); err == nil && capV >= 0 {
			pl.Capacity = capV
		}
		if p := cell(row, "process"); p != "" {
			pl.Process = p
		}
		if s := cell(row, "standard"); s != "" {
			pl.Standard = s
		}
		if d := cell(row, "district"); d != "" {
			pl.District = d
		}
		if yr, err := strconv.Atoi(cell(row, "builtYear")); err == nil && yr > 0 {
			pl.BuiltYear = yr
		}
		if st := cell(row, "status"); st != "" {
			pl.Status = st
		}
		if sr := cell(row, "sludgeRoute"); sr != "" {
			pl.SludgeRoute = sr
		}
		if err := h.DB.Save(&pl).Error; err != nil {
			return false, err.Error()
		}
		fac := cell(row, "facilityType")
		_ = h.t29b3SaveBinding(h.DB, T29B3AssetBinding{
			AssetType: "plant", AssetID: pl.ID, PlantID: pl.ID, AssetCode: code, AssetName: pl.Name,
			FacilityType: fac, ModelRef: modelRef, SceneCode: t29b3DefaultScene["plant"],
			GisLayer: t29b3DefaultLayer["plant"], GisObjectID: gisID, Lng: lng, Lat: lat, Source: "import",
		})
		return false, ""

	case "device":
		if code == "" || name == "" {
			return false, "code 与 name 必填"
		}
		cat := t29b3Fallback(cell(row, "category"), "水泵")
		stType := t29b3Fallback(cell(row, "stationType"), "plant")
		status := t29b3Fallback(cell(row, "status"), "running")
		fac := cell(row, "facilityType")
		if fac != "" && t29b3FacilitySet[fac] == "" {
			return false, "无效 facilityType: " + fac
		}
		pwr, _ := strconv.ParseFloat(cell(row, "powerKw"), 64)
		yr, _ := strconv.Atoi(cell(row, "installYear"))
		crit := cell(row, "critical") == "true" || cell(row, "critical") == "1"
		hlth, _ := strconv.ParseFloat(cell(row, "health"), 64)
		if hlth <= 0 {
			hlth = 95
		}
		runH, _ := strconv.ParseFloat(cell(row, "runHours"), 64)
		var d model.Device
		h.DB.Where("plant_id = ? AND code = ?", pid, code).Limit(1).Find(&d)
		isNew := d.ID == 0
		d.PlantID, d.Code, d.Name, d.Category, d.StationType = pid, code, name, cat, stType
		d.Model, d.Maker, d.PowerKW, d.InstallYear = cell(row, "model"), cell(row, "maker"), pwr, yr
		d.Critical, d.Status, d.Health, d.RunHours = crit, status, hlth, runH
		if err := h.DB.Save(&d).Error; err != nil {
			return false, err.Error()
		}
		_ = h.t29b3SaveBinding(h.DB, T29B3AssetBinding{
			AssetType: "device", AssetID: d.ID, PlantID: pid, AssetCode: d.Code, AssetName: d.Name,
			FacilityType: fac, ModelRef: modelRef,
			SceneCode: t29b3Fallback(cell(row, "sceneCode"), t29b3DefaultScene["device"]),
			GisLayer:  t29b3Fallback(cell(row, "gisLayer"), t29b3DefaultLayer["device"]),
			GisObjectID: gisID, Lng: lng, Lat: lat, Source: "import",
		})
		return isNew, ""

	case "pump":
		if code == "" || name == "" {
			return false, "code 与 name 必填"
		}
		var ps model.PumpStation
		h.DB.Where("code = ?", code).Limit(1).Find(&ps)
		if ps.ID > 0 && !t29b3HasPlant(allowedPlants, ps.PlantID) {
			return false, "无权更新跨厂站泵站"
		}
		isNew := ps.ID == 0
		ps.PlantID, ps.Code, ps.Name = pid, code, name
		ps.Kind = t29b3Fallback(cell(row, "kind"), "sewage")
		ps.Capacity, _ = strconv.ParseFloat(cell(row, "capacity"), 64)
		ps.PumpCount, _ = strconv.Atoi(cell(row, "pumpCount"))
		ps.Status = t29b3Fallback(cell(row, "status"), "running")
		ps.Level, _ = strconv.ParseFloat(cell(row, "level"), 64)
		ps.Unmanned = cell(row, "unmanned") == "true" || cell(row, "unmanned") == "1"
		ps.Lng, ps.Lat = lng, lat
		if err := h.DB.Save(&ps).Error; err != nil {
			return false, err.Error()
		}
		_ = h.t29b3SaveBinding(h.DB, T29B3AssetBinding{
			AssetType: "pump", AssetID: ps.ID, PlantID: pid, AssetCode: ps.Code, AssetName: ps.Name,
			FacilityType: "drainage", ModelRef: modelRef, SceneCode: t29b3DefaultScene["pump"],
			GisLayer: t29b3DefaultLayer["pump"], GisObjectID: gisID, Lng: lng, Lat: lat, Source: "import",
		})
		return isNew, ""

	case "pipe":
		if code == "" {
			return false, "code 必填"
		}
		diam, _ := strconv.Atoi(cell(row, "diameter"))
		if diam <= 0 {
			return false, "diameter 须大于 0"
		}
		var seg model.PipeSegment
		h.DB.Where("plant_id = ? AND code = ?", pid, code).Limit(1).Find(&seg)
		isNew := seg.ID == 0
		seg.PlantID, seg.Code = pid, code
		seg.Kind = t29b3Fallback(cell(row, "kind"), "WS")
		seg.Diameter = diam
		seg.Length, _ = strconv.ParseFloat(cell(row, "length"), 64)
		seg.Slope, _ = strconv.ParseFloat(cell(row, "slope"), 64)
		seg.Material = t29b3Fallback(cell(row, "material"), "HDPE")
		seg.Road = cell(row, "road")
		seg.BuiltYear, _ = strconv.Atoi(cell(row, "builtYear"))
		seg.CCTVGrade, _ = strconv.Atoi(cell(row, "cctvGrade"))
		seg.Risk, _ = strconv.ParseFloat(cell(row, "risk"), 64)
		seg.Lng1, _ = strconv.ParseFloat(cell(row, "lng1"), 64)
		seg.Lat1, _ = strconv.ParseFloat(cell(row, "lat1"), 64)
		seg.Lng2, _ = strconv.ParseFloat(cell(row, "lng2"), 64)
		seg.Lat2, _ = strconv.ParseFloat(cell(row, "lat2"), 64)
		if err := h.DB.Save(&seg).Error; err != nil {
			return false, err.Error()
		}
		if modelRef != "" || gisID != "" {
			_ = h.t29b3SaveBinding(h.DB, T29B3AssetBinding{
				AssetType: "pipe", AssetID: seg.ID, PlantID: pid, AssetCode: seg.Code, AssetName: seg.Road + " " + seg.Code,
				FacilityType: "drainage", ModelRef: modelRef, SceneCode: t29b3DefaultScene["pipe"],
				GisLayer: t29b3DefaultLayer["pipe"], GisObjectID: gisID, Lng: seg.Lng1, Lat: seg.Lat1, Source: "import",
			})
		}
		return isNew, ""

	case "manhole":
		if code == "" {
			return false, "code 必填"
		}
		var mh model.Manhole
		h.DB.Where("plant_id = ? AND code = ?", pid, code).Limit(1).Find(&mh)
		isNew := mh.ID == 0
		mh.PlantID, mh.Code = pid, code
		mh.Kind = t29b3Fallback(cell(row, "kind"), "WS")
		mh.GroundEl, _ = strconv.ParseFloat(cell(row, "groundEl"), 64)
		mh.Depth, _ = strconv.ParseFloat(cell(row, "depth"), 64)
		mh.Material = t29b3Fallback(cell(row, "material"), "钢筋混凝土")
		mh.Road = cell(row, "road")
		mh.Status = t29b3Fallback(cell(row, "status"), "normal")
		mh.Lng, mh.Lat = lng, lat
		if err := h.DB.Save(&mh).Error; err != nil {
			return false, err.Error()
		}
		if modelRef != "" || gisID != "" {
			_ = h.t29b3SaveBinding(h.DB, T29B3AssetBinding{
				AssetType: "manhole", AssetID: mh.ID, PlantID: pid, AssetCode: mh.Code, AssetName: mh.Road + " " + mh.Code,
				FacilityType: "drainage", ModelRef: modelRef, SceneCode: t29b3DefaultScene["manhole"],
				GisLayer: t29b3DefaultLayer["manhole"], GisObjectID: gisID, Lng: lng, Lat: lat, Source: "import",
			})
		}
		return isNew, ""

	case "outfall":
		if code == "" {
			return false, "code 必填"
		}
		var of model.Outfall
		h.DB.Where("code = ?", code).Limit(1).Find(&of)
		if of.ID > 0 && !t29b3HasPlant(allowedPlants, of.PlantID) {
			return false, "无权更新跨厂站排口"
		}
		isNew := of.ID == 0
		of.PlantID, of.Code = pid, code
		of.Kind = t29b3Fallback(cell(row, "kind"), "rain")
		of.River = cell(row, "river")
		of.Diameter, _ = strconv.Atoi(cell(row, "diameter"))
		of.DryFlow = cell(row, "dryFlow") == "true" || cell(row, "dryFlow") == "1"
		of.Status = t29b3Fallback(cell(row, "status"), "normal")
		of.Lng, of.Lat = lng, lat
		if err := h.DB.Save(&of).Error; err != nil {
			return false, err.Error()
		}
		_ = h.t29b3SaveBinding(h.DB, T29B3AssetBinding{
			AssetType: "outfall", AssetID: of.ID, PlantID: pid, AssetCode: of.Code, AssetName: of.River + "排口",
			FacilityType: "drainage", ModelRef: modelRef, SceneCode: t29b3DefaultScene["outfall"],
			GisLayer: t29b3DefaultLayer["outfall"], GisObjectID: gisID, Lng: lng, Lat: lat, Source: "import",
		})
		return isNew, ""

	case "zone":
		if code == "" || name == "" {
			return false, "code 与 name 必填"
		}
		var zn model.DrainZone
		h.DB.Where("code = ?", code).Limit(1).Find(&zn)
		if zn.ID > 0 && !t29b3HasPlant(allowedPlants, zn.PlantID) {
			return false, "无权更新跨厂站分区"
		}
		isNew := zn.ID == 0
		zn.PlantID, zn.Code, zn.Name = pid, code, name
		zn.District = cell(row, "district")
		zn.AreaKm2, _ = strconv.ParseFloat(cell(row, "areaKm2"), 64)
		zn.Lng, zn.Lat = lng, lat
		if err := h.DB.Save(&zn).Error; err != nil {
			return false, err.Error()
		}
		_ = h.t29b3SaveBinding(h.DB, T29B3AssetBinding{
			AssetType: "zone", AssetID: zn.ID, PlantID: pid, AssetCode: zn.Code, AssetName: zn.Name,
			FacilityType: "drainage", ModelRef: modelRef, SceneCode: t29b3DefaultScene["zone"],
			GisLayer: t29b3DefaultLayer["zone"], GisObjectID: gisID, Lng: lng, Lat: lat, Source: "import",
		})
		return isNew, ""

	case "spare":
		if code == "" || name == "" {
			return false, "code 与 name 必填"
		}
		var sp EqSparePart
		h.DB.Where("plant_id = ? AND code = ?", pid, code).Limit(1).Find(&sp)
		isNew := sp.ID == 0
		sp.PlantID, sp.Code, sp.Name = pid, code, name
		sp.Spec = cell(row, "spec")
		sp.Category = t29b3Fallback(cell(row, "category"), "易损件")
		sp.DeviceCat = cell(row, "deviceCat")
		sp.Unit = t29b3Fallback(cell(row, "unit"), "个")
		sp.Stock, _ = strconv.ParseFloat(cell(row, "stock"), 64)
		sp.SafeStock, _ = strconv.ParseFloat(cell(row, "safeStock"), 64)
		sp.Price, _ = strconv.ParseFloat(cell(row, "price"), 64)
		sp.Location = cell(row, "location")
		sp.Supplier = cell(row, "supplier")
		sp.LeadDays, _ = strconv.Atoi(cell(row, "leadDays"))
		if err := h.DB.Save(&sp).Error; err != nil {
			return false, err.Error()
		}
		return isNew, ""
	}
	return false, "不支持导入的资产类型：" + assetType
}

func t29b3Fallback(v, def string) string {
	if s := strings.TrimSpace(v); s != "" {
		return s
	}
	return def
}

func t29b3FmtUint(v uint) string { return strconv.FormatUint(uint64(v), 10) }

func t29b3FmtFloat(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
