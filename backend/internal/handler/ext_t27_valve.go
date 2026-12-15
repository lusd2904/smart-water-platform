package handler

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { a.GET("/t27/supply/valve-isolation", h.t27ValveIsolation) })
}

type t27ValveViewData struct {
	ID     uint   `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Status string `json:"status"`
	PipeID uint   `json:"pipeId"`
}

func (h *H) t27ValveIsolation(c *gin.Context) {
	if h.DB == nil || !h.DB.Migrator().HasTable(&SupPipe{}) {
		resp.Fail(c, 404, "供水管段不存在")
		return
	}
	sc := mw.Get(c)
	if sc.Org.Path == "" || t27RequestOrgMismatch(c, sc) {
		resp.Fail(c, 403, "无权访问该组织")
		return
	}
	var id64 uint64
	for _, key := range []string{"pipeId", "segmentId", "id", "targetId"} {
		if raw := strings.TrimSpace(c.Query(key)); raw != "" {
			parsed, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || parsed == 0 {
				resp.Fail(c, 400, key+" 参数错误")
				return
			}
			id64 = parsed
			break
		}
	}
	var requestedPlantID uint
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		plantID, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || plantID == 0 {
			resp.Fail(c, 400, "plantId 参数错误")
			return
		}
		if !t27HasPlant(sc.PlantIDs, uint(plantID)) {
			resp.Fail(c, 403, "无权访问该厂站")
			return
		}
		requestedPlantID = uint(plantID)
	}
	var requestedOrgPath string
	for _, key := range []string{"orgId", "regionId"} {
		if raw := strings.TrimSpace(c.Query(key)); raw != "" {
			orgID, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || orgID == 0 {
				resp.Fail(c, 400, key+" 参数错误")
				return
			}
			var org model.Org
			if !h.DB.Migrator().HasTable(&model.Org{}) || h.DB.First(&org, uint(orgID)).Error != nil || !t27OrgPathWithin(org.Path, sc.Org.Path) {
				resp.Fail(c, 403, "无权访问该组织")
				return
			}
			requestedOrgPath = org.Path
		}
	}
	var target SupPipe
	if id64 == 0 {
		query := t27VisiblePipes(h.DB, sc)
		if requestedPlantID != 0 {
			query = query.Where("plant_id = ?", requestedPlantID)
		}
		if requestedOrgPath != "" {
			query = query.Where("org_path LIKE ?", t27OrgPathPrefix(requestedOrgPath))
		}
		if query.Order("id").First(&target).Error != nil {
			resp.Fail(c, 404, "供水管段不存在")
			return
		}
	} else if h.DB.First(&target, uint(id64)).Error != nil {
		resp.Fail(c, 404, "供水管段不存在")
		return
	}
	if !t27OrgPathWithin(target.OrgPath, sc.Org.Path) || !t27HasPlant(sc.PlantIDs, target.PlantID) ||
		(requestedPlantID != 0 && target.PlantID != requestedPlantID) ||
		(requestedOrgPath != "" && !t27OrgPathWithin(target.OrgPath, requestedOrgPath)) {
		resp.Fail(c, 403, "无权访问该供水管段")
		return
	}
	var pipes []SupPipe
	t27VisiblePipes(h.DB, sc).Where("plant_id = ?", target.PlantID).Find(&pipes)
	affected := t27ReachablePipeCount(target, pipes)
	valvesByPipe := map[uint][]SupValve{}
	valveByCode := map[string]SupValve{}
	if h.DB.Migrator().HasTable(&SupValve{}) {
		var valves []SupValve
		h.DB.Where("plant_id = ?", target.PlantID).Where("org_path LIKE ?", t27OrgPathPrefix(sc.Org.Path)).Order("id").Find(&valves)
		for _, v := range valves {
			valvesByPipe[v.PipeID] = append(valvesByPipe[v.PipeID], v)
			valveByCode[v.Code] = v
		}
	}
	primary, expansion := []t27ValveViewData{}, []t27ValveViewData{}
	failed := []SupValve{}
	for _, v := range valvesByPipe[target.ID] {
		if strings.EqualFold(v.Status, "fault") {
			failed = append(failed, v)
		} else if !strings.EqualFold(v.Status, "closed") {
			primary = append(primary, t27ValveView(v))
		}
	}
	for _, broken := range failed {
		for _, code := range strings.FieldsFunc(broken.SecondaryValves, func(r rune) bool { return r == ',' || r == '、' || r == ';' || r == ' ' }) {
			if v, ok := valveByCode[code]; ok && !strings.EqualFold(v.Status, "closed") {
				expansion = append(expansion, t27ValveView(v))
			}
		}
	}
	if len(failed) > 0 && len(expansion) == 0 {
		expansion = t27AdjacentValves(target, pipes, valvesByPipe)
	}
	primary, expansion = t27UniqueValves(primary), t27UniqueValves(expansion)
	allValves := t27UniqueValves(append(append([]t27ValveViewData(nil), primary...), expansion...))
	dmaIDs := map[uint]bool{}
	if target.DmaID != 0 {
		dmaIDs[target.DmaID] = true
	}
	households := 0
	for _, v := range valvesByPipe[target.ID] {
		if v.DmaID != 0 {
			dmaIDs[v.DmaID] = true
		}
		households += v.ImpactHouseholds
	}
	dmas := []gin.H{}
	if h.DB.Migrator().HasTable(&SupDma{}) && len(dmaIDs) > 0 {
		var rows []SupDma
		h.DB.Where("id IN ? AND plant_id = ? AND org_path LIKE ?", t27IDs(dmaIDs), target.PlantID, t27OrgPathPrefix(sc.Org.Path)).Order("id").Find(&rows)
		for _, d := range rows {
			dmas = append(dmas, gin.H{"id": d.ID, "code": d.Code, "name": d.Name})
			if d.Users > households {
				households = d.Users
			}
		}
	}
	if h.DB.Migrator().HasTable(&SupPumphouse{}) {
		var rows []SupPumphouse
		h.DB.Where("plant_id = ? AND org_path LIKE ?", target.PlantID, t27OrgPathPrefix(sc.Org.Path)).Find(&rows)
		for _, p := range rows {
			if t27NearPipe(p.Lng, p.Lat, target.PathJSON) {
				households += p.Households
			}
		}
	}
	feasible := len(expansion) > 0 && affected > 1
	recommendation := "建议关闭一级阀门并现场核验压力与停水边界；当前拓扑不足以确认双路转供。"
	if feasible {
		recommendation = "建议先关闭一级阀门并核验环网压力，必要时按备选阀门扩大关阀后实施双路转供。"
	}
	resp.OK(c, gin.H{
		"pipeId": target.ID, "primaryValves": primary, "expansionValves": expansion, "valves": allValves,
		"affectedPipeCount": affected, "affectedDmas": dmas, "estimatedHouseholds": households,
		"affected":                  gin.H{"pipeCount": affected, "dmas": dmas, "estimatedHouseholds": households},
		"twoSupplyTransferFeasible": feasible, "recommendation": recommendation, "source": "graph_isolation_model",
	})
}

func t27VisiblePipes(db *gorm.DB, sc *mw.Scope) *gorm.DB {
	return db.Where("plant_id IN ?", sc.PlantIDs).Where("org_path LIKE ?", t27OrgPathPrefix(sc.Org.Path))
}

func t27OrgPathPrefix(root string) string {
	if !strings.HasSuffix(root, "/") {
		root += "/"
	}
	return root + "%"
}

func t27OrgPathWithin(path, root string) bool {
	if path == "" || root == "" {
		return false
	}
	if !strings.HasSuffix(root, "/") {
		root += "/"
	}
	return path == strings.TrimSuffix(root, "/") || strings.HasPrefix(path, root)
}

func t27RequestOrgMismatch(c *gin.Context, sc *mw.Scope) bool {
	raw := strings.TrimSpace(c.GetHeader("X-Org-ID"))
	if raw == "" {
		return false
	}
	id, err := strconv.ParseUint(raw, 10, 32)
	return err != nil || id == 0 || uint(id) != sc.Org.ID
}

func t27HasPlant(ids []uint, id uint) bool {
	for _, v := range ids {
		if id != 0 && v == id {
			return true
		}
	}
	return false
}
func t27ValveView(v SupValve) t27ValveViewData {
	return t27ValveViewData{ID: v.ID, Code: v.Code, Name: v.Name, Status: v.Status, PipeID: v.PipeID}
}
func t27UniqueValves(in []t27ValveViewData) []t27ValveViewData {
	seen := map[uint]bool{}
	out := make([]t27ValveViewData, 0, len(in))
	for _, v := range in {
		if !seen[v.ID] {
			seen[v.ID] = true
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
func t27IDs(m map[uint]bool) []uint {
	out := make([]uint, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Pipes are joined by explicit nodes, or by matching endpoint coordinates when node labels are absent.
func t27ReachablePipeCount(target SupPipe, pipes []SupPipe) int {
	adj := map[string][]uint{}
	byID := map[uint]SupPipe{}
	for _, p := range pipes {
		byID[p.ID] = p
		a, b := t27Nodes(p)
		if a != "" && b != "" {
			adj[a] = append(adj[a], p.ID)
			adj[b] = append(adj[b], p.ID)
		}
	}
	seenP := map[uint]bool{target.ID: true}
	seenN := map[string]bool{}
	queue := []string{}
	a, b := t27Nodes(target)
	for _, n := range []string{a, b} {
		if n != "" && !seenN[n] {
			seenN[n] = true
			queue = append(queue, n)
		}
	}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		for _, id := range adj[n] {
			if seenP[id] {
				continue
			}
			seenP[id] = true
			x, y := t27Nodes(byID[id])
			for _, next := range []string{x, y} {
				if next != "" && !seenN[next] {
					seenN[next] = true
					queue = append(queue, next)
				}
			}
		}
	}
	return len(seenP)
}
func t27Nodes(p SupPipe) (string, string) {
	a, b := strings.TrimSpace(p.FromNode), strings.TrimSpace(p.ToNode)
	if a != "" && b != "" {
		return "n:" + a, "n:" + b
	}
	var pts [][2]float64
	if json.Unmarshal([]byte(p.PathJSON), &pts) == nil && len(pts) > 1 {
		return t27Coord(pts[0]), t27Coord(pts[len(pts)-1])
	}
	return "", ""
}
func t27Coord(p [2]float64) string { return fmt.Sprintf("xy:%.5f:%.5f", p[0], p[1]) }
func t27AdjacentValves(target SupPipe, pipes []SupPipe, byPipe map[uint][]SupValve) []t27ValveViewData {
	a, b := t27Nodes(target)
	adjacent := map[uint]bool{}
	for _, p := range pipes {
		if p.ID == target.ID {
			continue
		}
		x, y := t27Nodes(p)
		if a != "" && (x == a || y == a) || b != "" && (x == b || y == b) {
			adjacent[p.ID] = true
		}
	}
	out := []t27ValveViewData{}
	for id := range adjacent {
		for _, v := range byPipe[id] {
			if !strings.EqualFold(v.Status, "fault") && !strings.EqualFold(v.Status, "closed") {
				out = append(out, t27ValveView(v))
			}
		}
	}
	return out
}
func t27NearPipe(lng, lat float64, path string) bool {
	if lng == 0 || lat == 0 || path == "" {
		return false
	}
	var pts [][2]float64
	if json.Unmarshal([]byte(path), &pts) != nil {
		return false
	}
	for _, p := range pts {
		dx := (p[0] - lng) * 90000
		dy := (p[1] - lat) * 111000
		if dx*dx+dy*dy < 2500 {
			return true
		}
	}
	return false
}
