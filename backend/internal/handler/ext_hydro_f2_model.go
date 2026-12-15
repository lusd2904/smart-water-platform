package handler

import (
	"embed"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

//go:embed ext_hydro_f2_model_precomputed.json
var hydF2PrecomputedModel embed.FS

const hydF2ModelResultFileEnv = "HYDRO_F2_MODEL_RESULT_FILE"

type hydF2ModelInput struct {
	PlantID uint      `json:"plantId"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	Value   float64   `json:"value"`
	Unit    string    `json:"unit"`
	Source  string    `json:"source"`
	Quality string    `json:"quality"`
	At      time.Time `json:"at"`
}

type hydF2ModelBoundary struct {
	Name        string `json:"name"`
	Source      string `json:"source"`
	Description string `json:"description"`
}

type hydF2ModelUncertainty struct {
	WaterLevelM float64 `json:"waterLevelM"`
	FlowPercent float64 `json:"flowPercent"`
	Method      string  `json:"method"`
}

type hydF2ModelStep struct {
	Hour        int                   `json:"hour"`
	At          time.Time             `json:"at"`
	WaterLevel  float64               `json:"waterLevel"`
	Flow        float64               `json:"flow"`
	Uncertainty hydF2ModelUncertainty `json:"uncertainty"`
}

type hydF2ModelSection struct {
	PlantID  uint             `json:"plantId"`
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	River    string           `json:"river"`
	Chainage float64          `json:"chainage"`
	Warn     float64          `json:"warn"`
	Crest    float64          `json:"crest"`
	Results  []hydF2ModelStep `json:"results"`
}

type hydF2ModelGrid struct {
	PlantID uint            `json:"plantId"`
	ID      string          `json:"id"`
	Data    json.RawMessage `json:"data"`
}

type hydF2ModelResult struct {
	Source                 string               `json:"source"`
	Assessment             bool                 `json:"assessment"`
	ModelName              string               `json:"modelName"`
	Version                string               `json:"version"`
	ModelFamilyDescription string               `json:"modelFamilyDescription"`
	BoundaryConditions     []hydF2ModelBoundary `json:"boundaryConditions"`
	CalculatedAt           time.Time            `json:"calculatedAt"`
	UncertaintyDescription string               `json:"uncertaintyDescription"`
	Inputs                 []hydF2ModelInput    `json:"inputs"`
	Sections               []hydF2ModelSection  `json:"sections"`
	GridResults            []hydF2ModelGrid     `json:"gridResults"`
	Rivers                 []string             `json:"rivers,omitempty"`
	Reason                 string               `json:"reason,omitempty"`
	// 数据口径。source 仍是结果文件来源（precomputed / external）；dataSource 才是实测口径。
	DataSource  string     `json:"dataSource,omitempty"`
	IsDemo      bool       `json:"isDemo"`
	Degraded    bool       `json:"degraded"`
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
}

func init() {
	AddRoutes(func(_ *H, api *gin.RouterGroup) {
		api.Group("/hydro").GET("/flood/model-result", hydF2ReadModelResult)
	})
}

func hydF2LoadModelResult() (*hydF2ModelResult, error) {
	path := strings.TrimSpace(os.Getenv(hydF2ModelResultFileEnv))
	var raw []byte
	source := "precomputed"
	if path == "" {
		var err error
		raw, err = hydF2PrecomputedModel.ReadFile("ext_hydro_f2_model_precomputed.json")
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		raw, err = os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		source = "external"
	}
	var result hydF2ModelResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	if strings.TrimSpace(result.ModelName) == "" || strings.TrimSpace(result.Version) == "" ||
		strings.TrimSpace(result.ModelFamilyDescription) == "" || result.CalculatedAt.IsZero() {
		return nil, errors.New("model metadata is incomplete")
	}
	for _, section := range result.Sections {
		if section.PlantID == 0 || section.ID == "" || section.River == "" || len(section.Results) == 0 {
			return nil, errors.New("model section is incomplete")
		}
		for _, step := range section.Results {
			if step.At.IsZero() {
				return nil, errors.New("model result time is missing")
			}
		}
	}
	for _, input := range result.Inputs {
		if input.PlantID == 0 || input.Name == "" || input.Source == "" || input.Quality == "" || input.At.IsZero() {
			return nil, errors.New("model input metadata is incomplete")
		}
	}
	for _, grid := range result.GridResults {
		if grid.PlantID == 0 || grid.ID == "" || len(grid.Data) == 0 {
			return nil, errors.New("model grid result is incomplete")
		}
	}
	result.Source = source
	// Model results are retained for decision support and never enter an assessment caliber.
	result.Assessment = false
	return &result, nil
}

func hydF2ScopedModelResult(c *gin.Context) (*hydF2ModelResult, error) {
	result, err := hydF2LoadModelResult()
	if err != nil {
		return nil, err
	}
	allowed := make(map[uint]struct{}, len(mw.Get(c).PlantIDs))
	for _, id := range mw.Get(c).PlantIDs {
		allowed[id] = struct{}{}
	}
	sections := make([]hydF2ModelSection, 0, len(result.Sections))
	for _, section := range result.Sections {
		if _, ok := allowed[section.PlantID]; ok {
			sections = append(sections, section)
		}
	}
	inputs := make([]hydF2ModelInput, 0, len(result.Inputs))
	for _, input := range result.Inputs {
		if _, ok := allowed[input.PlantID]; ok {
			inputs = append(inputs, input)
		}
	}
	grids := make([]hydF2ModelGrid, 0, len(result.GridResults))
	for _, grid := range result.GridResults {
		if _, ok := allowed[grid.PlantID]; ok {
			grids = append(grids, grid)
		}
	}
	result.Sections = sections
	result.Inputs = inputs
	result.GridResults = grids
	rivers := make(map[string]struct{})
	for _, section := range sections {
		rivers[section.River] = struct{}{}
	}
	result.Rivers = make([]string, 0, len(rivers))
	for river := range rivers {
		result.Rivers = append(result.Rivers, river)
	}
	sort.Strings(result.Rivers)
	if len(sections) == 0 {
		result.Reason = "当前 PlantIDs 范围内没有可用的模型断面结果，未使用公式外推充当预报。"
	}
	t29hy2AnnotateModel(result)
	return result, nil
}

func hydF2ModelMetadata(result *hydF2ModelResult) gin.H {
	if result == nil {
		return t29hy2UnavailableModel("模型结果暂不可用，未使用公式外推充当预报。")
	}
	var published any
	if result.PublishedAt != nil {
		published = *result.PublishedAt
	} else if !result.CalculatedAt.IsZero() {
		published = result.CalculatedAt
	}
	return gin.H{
		"source": result.Source, "dataSource": result.DataSource, "assessment": false,
		"isDemo": result.IsDemo, "degraded": result.Degraded,
		"modelName": result.ModelName, "version": result.Version,
		"modelFamilyDescription": result.ModelFamilyDescription,
		"boundaryConditions":     result.BoundaryConditions,
		"calculatedAt":           published, "publishedAt": published, "asOf": published,
		"uncertaintyDescription": result.UncertaintyDescription, "reason": result.Reason,
	}
}

func hydF2ReadModelResult(c *gin.Context) {
	result, err := hydF2ScopedModelResult(c)
	if err != nil {
		resp.OK(c, t29hy2UnavailableModel("模型结果读取失败，未使用公式外推充当预报。"))
		return
	}
	resp.OK(c, result)
}

func t29hy2ModelFamilyText() string {
	names := make([]string, 0, 3)
	for _, item := range hydF2Models() {
		name, _ := item["name"].(string)
		if name != "" {
			names = append(names, name)
		}
	}
	return "模型族：" + strings.Join(names, "、") + "。没有预报结果时只保留模型族、发布时间和降级状态，不用公式外推充当预报。"
}

func t29hy2ModelIsDemo(result *hydF2ModelResult) bool {
	if result == nil {
		return false
	}
	if result.Source == "precomputed" {
		return true
	}
	blob := result.ModelName + result.ModelFamilyDescription + result.UncertaintyDescription
	if strings.Contains(blob, "演示") || strings.Contains(blob, "样例") {
		return true
	}
	for _, input := range result.Inputs {
		if strings.EqualFold(input.Quality, "demo") || strings.Contains(input.Quality, "演示") || strings.Contains(input.Source, "演示") {
			return true
		}
	}
	return false
}

func t29hy2AnnotateModel(result *hydF2ModelResult) {
	if result == nil {
		return
	}
	result.Assessment = false
	result.Degraded = len(result.Sections) == 0
	if result.Degraded {
		result.DataSource = "missing"
		result.IsDemo = false
		if strings.TrimSpace(result.Reason) == "" {
			result.Reason = "当前范围没有模型断面结果，未使用公式外推充当预报。"
		}
	} else if t29hy2ModelIsDemo(result) {
		result.DataSource = "seed"
		result.IsDemo = true
	} else {
		result.DataSource = "estimated"
		result.IsDemo = false
	}
	if result.PublishedAt == nil && !result.CalculatedAt.IsZero() {
		published := result.CalculatedAt
		result.PublishedAt = &published
	}
}

func t29hy2UnavailableModel(reason string) gin.H {
	return gin.H{
		"source": "missing", "dataSource": "missing", "assessment": false,
		"isDemo": false, "degraded": true,
		"modelName": "", "version": "",
		"modelFamilyDescription": t29hy2ModelFamilyText(),
		"models":                 hydF2Models(),
		"boundaryConditions":     []hydF2ModelBoundary{},
		"calculatedAt":           nil, "publishedAt": nil, "asOf": nil,
		"uncertaintyDescription": "",
		"inputs":                 []hydF2ModelInput{},
		"sections":               []hydF2ModelSection{},
		"gridResults":            []hydF2ModelGrid{},
		"rivers":                 []string{},
		"reason":                 reason,
	}
}

func t29hy2StepsInHorizon(steps []hydF2ModelStep, horizon int) []hydF2ModelStep {
	out := make([]hydF2ModelStep, 0, len(steps))
	for _, step := range steps {
		if step.Hour >= 0 && step.Hour <= horizon {
			out = append(out, step)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Hour < out[j].Hour })
	return out
}

// t29hy2SectionHorizon 用模型断面的流量、水位积分洪量。点数不足两步时洪量为缺测，不回退公式。
func t29hy2SectionHorizon(steps []hydF2ModelStep, horizon int) (volume float64, peakFlow float64, peakLevel float64, hasVolume bool, hasPeak bool) {
	pts := t29hy2StepsInHorizon(steps, horizon)
	if len(pts) == 0 {
		return 0, 0, 0, false, false
	}
	peakFlow, peakLevel = pts[0].Flow, pts[0].WaterLevel
	for _, step := range pts[1:] {
		if step.Flow > peakFlow {
			peakFlow = step.Flow
		}
		if step.WaterLevel > peakLevel {
			peakLevel = step.WaterLevel
		}
	}
	hasPeak = true
	if len(pts) < 2 {
		return 0, peakFlow, peakLevel, false, true
	}
	flowHours := 0.0
	for i := 1; i < len(pts); i++ {
		dh := float64(pts[i].Hour - pts[i-1].Hour)
		if dh <= 0 {
			continue
		}
		flowHours += (pts[i].Flow + pts[i-1].Flow) / 2 * dh
	}
	if flowHours <= 0 {
		return 0, peakFlow, peakLevel, false, true
	}
	// m³/s × h = 0.36 万m³，与既有洪量单位一致，但只积分模型结果。
	return supR(flowHours*0.36, 1), supR(peakFlow, 1), supR(peakLevel, 2), true, true
}

func t29hy2HorizonBlock(result *hydF2ModelResult, hours int) gin.H {
	block := gin.H{
		"hours": hours, "volume": nil, "peakFlow": nil, "peakLevel": nil, "peakAt": "",
		"caliber": hydF2Caliber, "source": "missing", "isDemo": false, "asOf": nil,
	}
	if result == nil || len(result.Sections) == 0 {
		return block
	}
	var (
		bestFlow, bestLevel float64
		bestName            string
		bestVolume          float64
		haveFlow, haveLevel bool
		haveVolume          bool
	)
	for _, section := range result.Sections {
		volume, flow, level, okVolume, okPeak := t29hy2SectionHorizon(section.Results, hours)
		if !okPeak {
			continue
		}
		if okVolume && (!haveVolume || volume > bestVolume) {
			bestVolume = volume
			haveVolume = true
		}
		if !haveFlow || flow > bestFlow {
			bestFlow = flow
			haveFlow = true
		}
		if !haveLevel || level > bestLevel {
			bestLevel = level
			bestName = section.Name
			haveLevel = true
		}
	}
	if !haveFlow && !haveLevel {
		return block
	}
	if haveVolume {
		block["volume"] = bestVolume
	}
	if haveFlow {
		block["peakFlow"] = bestFlow
	}
	if haveLevel {
		block["peakLevel"] = bestLevel
		block["peakAt"] = bestName
	}
	block["source"] = result.DataSource
	block["isDemo"] = result.IsDemo
	if result.PublishedAt != nil {
		block["asOf"] = *result.PublishedAt
	} else if !result.CalculatedAt.IsZero() {
		block["asOf"] = result.CalculatedAt
	}
	return block
}
