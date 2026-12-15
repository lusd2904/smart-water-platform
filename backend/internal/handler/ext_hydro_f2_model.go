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
		result.Reason = "当前 PlantIDs 范围内没有可用的模型断面结果。"
	}
	return result, nil
}

func hydF2ModelMetadata(result *hydF2ModelResult) gin.H {
	if result == nil {
		return gin.H{"reason": "模型结果暂不可用。", "assessment": false}
	}
	return gin.H{
		"source": result.Source, "assessment": false, "modelName": result.ModelName,
		"version": result.Version, "modelFamilyDescription": result.ModelFamilyDescription,
		"boundaryConditions": result.BoundaryConditions, "calculatedAt": result.CalculatedAt,
		"uncertaintyDescription": result.UncertaintyDescription, "reason": result.Reason,
	}
}

func hydF2ReadModelResult(c *gin.Context) {
	result, err := hydF2ScopedModelResult(c)
	if err != nil {
		resp.Fail(c, 503, "模型结果读取失败，请检查模型结果配置。")
		return
	}
	resp.OK(c, result)
}
