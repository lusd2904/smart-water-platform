package micro

import (
	"os"
	"strconv"
	"strings"
)

// ServiceID 是平台微服务的稳定标识。
type ServiceID string

const (
	ServiceAuthWork     ServiceID = "auth-work"
	ServiceSupply       ServiceID = "supply"
	ServiceCIS          ServiceID = "cis"
	ServiceWWTP         ServiceID = "wwtp"
	ServiceDrainage     ServiceID = "drainage"
	ServiceHydro        ServiceID = "hydro"
	ServiceRural        ServiceID = "rural"
	ServiceEAMSCM       ServiceID = "eam-scm"
	ServiceHSEEnv       ServiceID = "hse-env"
	ServiceFinanceProj  ServiceID = "finance-proj"
	ServiceDataPlatform ServiceID = "dataplatform"
	ServiceAIPublic     ServiceID = "ai-public"
	ServiceIOTPlatform  ServiceID = "iot-platform"
)

// ServiceSpec 描述一个可独立部署的业务服务。
type ServiceSpec struct {
	ID          ServiceID `json:"id"`
	Name        string    `json:"name"`
	Domain      string    `json:"domain"`
	Description string    `json:"description"`
	DefaultPort int       `json:"defaultPort"`
	Prefixes    []string  `json:"prefixes"`
	MenuGroups  []string  `json:"menuGroups"`
	TechStack   string    `json:"techStack"`
	HealthPath  string    `json:"healthPath"`
	ReadyPath   string    `json:"readyPath"`
}

var serviceCatalog = []ServiceSpec{
	{ServiceAuthWork, "认证与协同中心", "auth-work", "认证、组织权限、统一待办、消息 SSE 与系统管理", 18101, []string{"/api/auth", "/api/org", "/api/system", "/api/work", "/api/todo", "/api/messages", "/api/admin", "/api/internal/v1", "/api/biz/me", "/api/biz/work", "/api/biz/t44-hub", "/api/biz/system", "/api/biz/config", "/api/biz/t60-compliance", "/api/biz/t62-group-audit", "/api/biz/t62-hr-talent", "/api/biz/t71-rd-innov", "/api/biz/t72-contract-law", "/api/biz/t75-shift-dispatch", "/api/biz/t78-org-training", "/api/biz/t81-auth-seal", "/api/biz/t84-priv-grant"}, []string{"工作台", "系统管理"}, "go", "/healthz", "/readyz"},
	{ServiceSupply, "供水全链服务", "supply", "供水全链、二次供水、DMA 与爆管仿真", 18102, []string{"/api/supply", "/api/water-supply", "/api/dma", "/api/biz/t41-supply", "/api/biz/t50-supply-eng", "/api/biz/t60-supply-model", "/api/biz/t61-supply-deep", "/api/biz/supply-plant", "/api/biz/t62-energy-mgt", "/api/biz/t63-water-loss", "/api/biz/t63-scada-ctrl", "/api/biz/t63-source-protect", "/api/biz/t66-desalination", "/api/biz/t67-direct-drink", "/api/biz/t68-smart-valve", "/api/biz/t70-sec-water", "/api/biz/t77-booster-ops", "/api/biz/t79-water-audit", "/api/biz/t83-supply-chem", "/api/biz/t86-pipe-disinf"}, []string{"供水", "管网"}, "go", "/healthz", "/readyz"},
	{ServiceCIS, "营销营业服务", "cis", "营销营业、水价计费、大表强检、96xxx 热线与报装", 18103, []string{"/api/cis", "/api/billing", "/api/metering", "/api/hotline", "/api/installation", "/api/biz/t42-cis", "/api/biz/t48-cis", "/api/biz/t60-cis-fin", "/api/biz/t63-key-customer", "/api/biz/t64-smart-meter", "/api/biz/t68-water-tariff", "/api/biz/t72-meter-verify", "/api/biz/t74-water-install", "/api/biz/t78-water-theft", "/api/biz/t81-cis-credit", "/api/biz/t84-cis-invoice"}, []string{"营销", "营业"}, "go", "/healthz", "/readyz"},
	{ServiceWWTP, "污水处理服务", "wwtp", "污水工艺、镜检、膜系统、工业纳管、污泥、再生水与双碳", 18104, []string{"/api/wwtp", "/api/wastewater", "/api/biz/t41-lims", "/api/biz/t41-sludge-chem", "/api/biz/t48-wwtp", "/api/biz/t50-wwtp-deep", "/api/biz/t60-wwtp-mpc", "/api/biz/t62-lims-qc", "/api/biz/t65-reclaim-net", "/api/biz/t67-odor-env", "/api/biz/t68-biosolids", "/api/biz/t71-ind-sewage", "/api/biz/t75-lab-waste", "/api/biz/t78-lab-accr", "/api/biz/t77-carbon-chem", "/api/biz/t79-sludge-gas", "/api/biz/t83-wwtp-energy", "/api/biz/t86-mbr-maint"}, []string{"污水", "化验", "双碳"}, "go", "/healthz", "/readyz"},
	{ServiceDrainage, "排水防汛服务", "drainage", "排水厂站网河、混接、CCTV、许可执法、排口与防汛", 18105, []string{"/api/drainage", "/api/cctv", "/api/outfalls", "/api/flood", "/api/biz/t41-drainage", "/api/biz/t42-pipe-gis", "/api/biz/t60-drain-mpc", "/api/biz/t61-drain-carbon", "/api/biz/drainage-maint", "/api/biz/t62-pipe-asset", "/api/biz/t65-dredge", "/api/biz/t66-sponge-flood", "/api/biz/t69-pipe-rehab", "/api/biz/t73-rain-storage", "/api/biz/t77-misconnect", "/api/biz/t82-drain-silt", "/api/biz/t85-rain-outfall"}, []string{"排水", "防汛"}, "go", "/healthz", "/readyz"},
	{ServiceHydro, "水利四预服务", "hydro", "水利四预、水库、大坝、堤防、生态流量与灌区", 18106, []string{"/api/hydro", "/api/reservoir", "/api/irrigation", "/api/biz/t41-hydro", "/api/biz/t50-joint-dam", "/api/biz/t60-hydro-model", "/api/biz/t61-hydro-gov", "/api/biz/hydro-eco", "/api/biz/t65-hydro-gate", "/api/biz/t66-algae-eco", "/api/biz/t67-groundwater", "/api/biz/t68-flood-reservoir", "/api/biz/t73-river-sand", "/api/biz/t77-levee-ops", "/api/biz/t79-hydro-power", "/api/biz/t83-hydro-drought", "/api/biz/t86-canal-quota"}, []string{"水利", "四预"}, "go", "/healthz", "/readyz"},
	{ServiceRural, "农村水务服务", "rural", "县域农村供水与农污三率考核补贴", 18107, []string{"/api/rural", "/api/county-water", "/api/biz/t44-assess", "/api/biz/t60-rural-county", "/api/biz/rural-station", "/api/biz/t67-rural-manage", "/api/biz/t70-rural-wq", "/api/biz/t72-rural-sewage", "/api/biz/t74-rural-pipe", "/api/biz/t76-rural-meter", "/api/biz/t80-rural-tank", "/api/biz/t82-rural-fee", "/api/biz/t85-rural-source"}, []string{"农村水务"}, "go", "/healthz", "/readyz"},
	{ServiceEAMSCM, "设备与供应链服务", "eam-scm", "设备资产 BOM、大修 RCM、特检锁票、备件、招采与 VMI", 18108, []string{"/api/eam", "/api/scm", "/api/equipment", "/api/assets", "/api/procurement", "/api/biz/equip", "/api/biz/material", "/api/biz/t42-eam", "/api/biz/t50-eam-scm", "/api/biz/t61-eam-pro", "/api/biz/t63-fleet", "/api/biz/t64-pump-health", "/api/biz/t69-chem-stock", "/api/biz/t72-spare-parts", "/api/biz/t75-supplier-perf", "/api/biz/t78-equip-calib", "/api/biz/t81-eam-lease", "/api/biz/t84-eam-warranty"}, []string{"设备", "供应链"}, "go", "/healthz", "/readyz"},
	{ServiceHSEEnv, "安全环保服务", "hse-env", "HSE 八大作业票、电气两票、双重预防、排污许可、移交档案与移动外勤", 18109, []string{"/api/hse", "/api/environment", "/api/permits", "/api/mobile", "/api/safety", "/api/biz/safety", "/api/biz/t41-hse", "/api/biz/t42-field", "/api/biz/t45-env", "/api/biz/t60-hazchem", "/api/biz/t61-site-hse", "/api/biz/safety-tickets", "/api/biz/hse-lec", "/api/biz/t63-emergency", "/api/biz/t64-water-safety", "/api/biz/t70-env-drill", "/api/biz/t73-occ-health", "/api/biz/t76-contractor-hse", "/api/biz/t81-hse-fire", "/api/biz/t84-env-discharge"}, []string{"安全", "环保", "外勤"}, "go", "/healthz", "/readyz"},
	{ServiceFinanceProj, "业财工程服务", "finance-proj", "工程转固、合同法务防超付、全面预算、吨水成本、PPP 与外委扣款考核", 18110, []string{"/api/finance", "/api/project", "/api/budget", "/api/contracts", "/api/ppp", "/api/biz/t41-group", "/api/biz/t50-ppp-contract", "/api/biz/t60-treasury", "/api/biz/project", "/api/biz/finance", "/api/biz/finance-budget", "/api/biz/t64-pipeline-ops", "/api/biz/t66-cap-finance", "/api/biz/t70-proj-settle", "/api/biz/t73-fixed-asset", "/api/biz/t76-water-insure", "/api/biz/t80-proj-bid", "/api/biz/t82-budget-cap", "/api/biz/t85-ppp-avail"}, []string{"财务", "工程"}, "go", "/healthz", "/readyz"},
	{ServiceDataPlatform, "数据中台服务", "dataplatform", "ODS/DWD/DWS/ADS 数仓 ELT、质量锁、血缘、SQL 迁移、运行态与三部委 ESG", 18111, []string{"/api/data", "/api/dataplatform", "/api/lineage", "/api/data-quality", "/api/esg", "/api/biz/data", "/api/biz/t43-data", "/api/biz/t60-data-asset", "/api/biz/t60-openapi", "/api/biz/gov-report", "/api/biz/esg-carbon", "/api/biz/t65-esg-carbon", "/api/biz/t69-data-privacy", "/api/biz/t71-data-ops", "/api/biz/t74-bim-twin", "/api/biz/t75-iot-firmware", "/api/biz/t79-dam-telemetry", "/api/biz/t80-open-api", "/api/biz/t83-data-arch", "/api/biz/t86-data-export"}, []string{"数据中台", "报送"}, "go", "/healthz", "/readyz"},
	{ServiceAIPublic, "AI 与公众服务", "ai-public", "AI 问数、值班助手、RAG 审签、视觉预测与公众门户", 18112, []string{"/api/ai", "/api/open", "/api/public", "/api/biz/t43-ai", "/api/biz/t60-ai-ops", "/api/biz/public", "/api/biz/t61-citizen", "/api/biz/t69-water-public", "/api/biz/t71-ai-govern", "/api/biz/t74-hotline-ops", "/api/biz/t76-knowledge-base", "/api/biz/t80-citizen-open", "/api/biz/t82-ai-agent", "/api/biz/t85-ai-voice"}, []string{"AI", "公众服务"}, "go", "/healthz", "/readyz"},
	{ServiceIOTPlatform, "物联网平台", "iot-platform", "独立 Rust 物联网平台及 Go API 适配层", 8081, []string{"/internal/v1", "/api/iot", "/api/biz/iot", "/api/biz/t43-iot"}, []string{"物联网"}, "rust", "/healthz", "/readyz"},
}

// AllServices 返回注册中心的完整服务清单副本。
func AllServices() []ServiceSpec {
	out := make([]ServiceSpec, len(serviceCatalog))
	for i, spec := range serviceCatalog {
		out[i] = spec
		out[i].Prefixes = append([]string(nil), spec.Prefixes...)
		out[i].MenuGroups = append([]string(nil), spec.MenuGroups...)
	}
	return out
}

func GetService(id ServiceID) (ServiceSpec, bool) {
	for _, spec := range serviceCatalog {
		if spec.ID == id {
			return spec, true
		}
	}
	return ServiceSpec{}, false
}

func DefaultFallbackService() ServiceSpec {
	spec, _ := GetService(ServiceAuthWork)
	return spec
}

// LoadTargetsFromEnv 解析默认单体目标和各服务独立目标。
// 未设置独立地址时，已设置的默认目标会作为平滑演进期兜底。
func LoadTargetsFromEnv(env map[string]string) map[ServiceID]string {
	get := func(key string) string {
		if env != nil {
			return strings.TrimSpace(env[key])
		}
		return strings.TrimSpace(os.Getenv(key))
	}
	defaultTarget := get("SW_GATEWAY_DEFAULT_TARGET")
	result := make(map[ServiceID]string, len(serviceCatalog))
	for _, spec := range serviceCatalog {
		target := defaultTarget
		key := "SW_GW_SVC_" + strings.NewReplacer("-", "_").Replace(strings.ToUpper(string(spec.ID)))
		if value := get(key); value != "" {
			target = value
		}
		if target != "" {
			result[spec.ID] = strings.TrimRight(target, "/")
		}
	}
	return result
}

func envBool(env map[string]string, key string, fallback bool) bool {
	v := strings.TrimSpace(env[key])
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}
