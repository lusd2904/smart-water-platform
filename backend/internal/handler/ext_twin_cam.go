// 三维孪生摄像头（T23-T）：按厂站列出摄像头台账 + 所属工艺单元 + 近 24h 识别事件，供三维场景布点与视频弹窗使用（只读）。
// 台账来自 ext_ai.go 的 ai_cameras（aiEnsureCameras 生成：工艺单元机位名为「厂站简称·单元名」，另有东/西周界与泵站/管网/排口机位）。
// 视频流地址为 ai_cameras 上的可空列 stream_url（本文件补列，不改 AICamera 结构体）；未配置时前端显示孪生模拟画面。
package handler

import (
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

// twinCamStream 仅用于给 ai_cameras 补 stream_url 列并读取该列
type twinCamStream struct {
	ID        uint    `gorm:"primaryKey"`
	StreamURL *string `gorm:"column:stream_url;size:255"`
}

func (twinCamStream) TableName() string { return "ai_cameras" }

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		h.DB.AutoMigrate(&AICamera{}) // 幂等：保证表已存在（不依赖各 ext 文件注册顺序）
		if m := h.DB.Migrator(); !m.HasColumn(&twinCamStream{}, "stream_url") {
			m.AddColumn(&twinCamStream{}, "StreamURL")
		}
		a.GET("/ai/vision/cameras", h.twinCameras)
	})
}

type twinCamEvent struct {
	ID         uint      `json:"id"`
	Algo       string    `json:"algo"`
	AlgoName   string    `json:"algoName"`
	Level      int       `json:"level"`
	Confidence float64   `json:"confidence"`
	BBox       string    `json:"bbox"`
	Status     string    `json:"status"`
	AlarmID    uint      `json:"alarmId"`
	CreatedAt  time.Time `json:"createdAt"`
}

type twinCamOut struct {
	ID         uint           `json:"id"`
	PlantID    uint           `json:"plantId"`
	Code       string         `json:"code"`
	Name       string         `json:"name"`
	Location   string         `json:"location"`
	Spot       string         `json:"spot"` // unit 工艺单元 | perimeter_east | perimeter_west | perimeter 厂区其他 | external 厂外（泵站/管网/排口）
	UnitID     *uint          `json:"unitId"`
	UnitName   string         `json:"unitName"`
	Online     bool           `json:"online"`
	Algos      []string       `json:"algos"`
	AlgoNames  []string       `json:"algoNames"`
	StreamURL  string         `json:"streamUrl"`
	Events24h  int            `json:"events24h"`
	Pending24h int            `json:"pending24h"`
	Recent     []twinCamEvent `json:"recent"`
}

// GET /ai/vision/cameras?plantId= ：plantId 缺省时返回当前视角下全部厂站的摄像头
func (h *H) twinCameras(c *gin.Context) {
	sc := mw.Get(c)
	pids := sc.PlantIDs
	if p := c.Query("plantId"); p != "" {
		id, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			resp.Fail(c, 400, "plantId 非法")
			return
		}
		ok := false
		for _, x := range sc.PlantIDs {
			if uint64(x) == id {
				ok = true
				break
			}
		}
		if !ok {
			resp.Fail(c, 403, "无权访问该厂站")
			return
		}
		pids = []uint{uint(id)}
	}
	out := []twinCamOut{}
	if len(pids) == 0 {
		resp.OK(c, out)
		return
	}
	h.aiEnsureCameras()
	h.aiEnsureVisionEvents()

	var cams []AICamera
	h.DB.Where("plant_id IN ?", pids).Order("plant_id, id").Find(&cams)
	if len(cams) == 0 {
		resp.OK(c, out)
		return
	}
	ids := make([]uint, len(cams))
	for i, cm := range cams {
		ids[i] = cm.ID
	}
	// 流地址
	var streams []twinCamStream
	h.DB.Where("id IN ?", ids).Find(&streams)
	sm := map[uint]string{}
	for _, s := range streams {
		if s.StreamURL != nil {
			sm[s.ID] = strings.TrimSpace(*s.StreamURL)
		}
	}
	// 工艺单元（按台账生成规则「厂站简称·单元名」匹配）
	var units []model.ProcessUnit
	h.DB.Where("plant_id IN ?", pids).Order("sort").Find(&units)
	unitsOf := map[uint][]model.ProcessUnit{}
	for _, u := range units {
		unitsOf[u.PlantID] = append(unitsOf[u.PlantID], u)
	}
	// 算法名
	var algos []AIVisionAlgo
	h.DB.Find(&algos)
	an := map[string]string{}
	for _, a := range algos {
		an[a.Code] = a.Name
	}
	// 事件：近 24h 计数；最近 3 条取近 7 天
	now := time.Now()
	var evs []AIVisionEvent
	h.DB.Where("camera_id IN ? AND plant_id IN ? AND created_at >= ?", ids, pids, now.Add(-7*24*time.Hour)).
		Order("created_at desc").Find(&evs)
	byCam := map[uint][]AIVisionEvent{}
	for _, e := range evs {
		byCam[e.CameraID] = append(byCam[e.CameraID], e)
	}
	day := now.Add(-24 * time.Hour)

	for _, cm := range cams {
		o := twinCamOut{ID: cm.ID, PlantID: cm.PlantID, Code: cm.Code, Name: cm.Name, Location: cm.Location, Online: cm.Online,
			StreamURL: sm[cm.ID], Algos: []string{}, AlgoNames: []string{}, Recent: []twinCamEvent{}}
		for _, a := range strings.Split(cm.Algos, ",") {
			if a = strings.TrimSpace(a); a != "" {
				o.Algos = append(o.Algos, a)
				if n, ok := an[a]; ok {
					o.AlgoNames = append(o.AlgoNames, n)
				}
			}
		}
		o.Spot = "external"
		if cm.Location == "厂区" {
			sub := cm.Name
			if i := strings.Index(sub, "·"); i >= 0 {
				sub = sub[i+len("·"):]
			}
			switch {
			case strings.Contains(sub, "东周界"):
				o.Spot = "perimeter_east"
			case strings.Contains(sub, "西周界"):
				o.Spot = "perimeter_west"
			default:
				o.Spot = "perimeter"
				var hit *model.ProcessUnit
				for i, u := range unitsOf[cm.PlantID] {
					if u.Name == sub {
						hit = &unitsOf[cm.PlantID][i]
						break
					}
				}
				if hit == nil {
					for i, u := range unitsOf[cm.PlantID] {
						if u.Name != "" && (strings.Contains(sub, u.Name) || strings.Contains(u.Name, sub)) {
							hit = &unitsOf[cm.PlantID][i]
							break
						}
					}
				}
				if hit != nil {
					uid := hit.ID
					o.Spot, o.UnitID, o.UnitName = "unit", &uid, hit.Name
				}
			}
		}
		for _, e := range byCam[cm.ID] {
			if e.CreatedAt.After(day) {
				o.Events24h++
				if e.Status == "pending" {
					o.Pending24h++
				}
			}
			if len(o.Recent) < 3 {
				o.Recent = append(o.Recent, twinCamEvent{ID: e.ID, Algo: e.Algo, AlgoName: e.AlgoName, Level: e.Level, Confidence: e.Confidence,
					BBox: e.BBox, Status: e.Status, AlarmID: e.AlarmID, CreatedAt: e.CreatedAt})
			}
		}
		out = append(out, o)
	}
	resp.OK(c, out)
}
