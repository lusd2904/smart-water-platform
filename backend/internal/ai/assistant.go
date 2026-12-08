package ai

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// ===== AI 助手：意图路由（工具选择）=====
// 助手把一句话路由到平台已有能力（问数 / 查设备 / 查预警 / 查工单 / 工单草稿 / 知识检索 / 页面导航）。
// 写操作（工单）只生成草稿，必须人工确认。

type Intent struct {
	Kind     string `json:"kind"` // ask|device|alarm|workorder_list|workorder_draft|knowledge|nav|help
	PlantIDs []uint `json:"plantIds,omitempty"`
	Keyword  string `json:"keyword,omitempty"` // 设备类别关键词 / 知识检索词 / 导航页名
	No       string `json:"no,omitempty"`      // 设备编号（2#）
	Status   string `json:"status,omitempty"`  // 预警/工单状态过滤
	Category string `json:"category,omitempty"`
	WoType   string `json:"woType,omitempty"`
	Priority int    `json:"priority,omitempty"`
}

var (
	devWords = []string{"鼓风机", "离心机", "脱水机", "搅拌器", "加药泵", "刮泥机", "吸泥机", "格栅机", "格栅", "提升泵", "潜污泵", "进水泵", "水泵", "风机", "紫外模块", "膜组器", "阀门", "仪表", "控制柜", "气体检测"}
	reDevNo  = regexp.MustCompile(`(\d+)\s*(号|#|＃)`)
	reCnNo   = regexp.MustCompile(`([一二三四五六七八九十])\s*号`)
	navWords = []string{"打开", "进入", "跳转", "切换到", "去看", "带我去", "转到"}
	alarmCat = []string{"水质", "设备", "工艺", "安全", "能耗", "管网", "排水户", "排口"}
)

func devKeyword(s string) string {
	for _, w := range devWords {
		if strings.Contains(s, w) {
			switch w {
			case "格栅":
				return "格栅机"
			case "进水泵":
				return "进水潜污泵"
			}
			return w
		}
	}
	return ""
}

func devNo(s string) string {
	if m := reDevNo.FindStringSubmatch(s); m != nil {
		return m[1] + "#"
	}
	if m := reCnNo.FindStringSubmatch(s); m != nil {
		n := reCnNum[m[1]]
		if n > 0 {
			return strconv.Itoa(n) + "#"
		}
	}
	return ""
}

// RouteIntent 规则意图识别（无大模型时可用；接模型后由模型做意图分类，结果结构不变）
func RouteIntent(msg string, cat Catalog) Intent {
	s := strings.ReplaceAll(strings.TrimSpace(msg), " ", "")
	it := Intent{Kind: "ask", PlantIDs: MatchPlants(s, cat)}
	switch {
	case s == "" || containsAny(s, "你能做什么", "你会什么", "帮助", "怎么用", "能干什么"):
		it.Kind = "help"
	case containsAny(s, navWords...):
		it.Kind = "nav"
		for _, w := range navWords {
			if i := strings.Index(s, w); i >= 0 {
				it.Keyword = strings.Trim(s[i+len(w):], "页面的吧。")
				break
			}
		}
	case strings.Contains(s, "工单") && containsAny(s, "生成", "创建", "新建", "建一个", "开一个", "派", "下一个", "起草", "建个", "开个") ||
		containsAny(s, "报修", "建单", "派单"):
		it.Kind = "workorder_draft"
		it.Keyword = devKeyword(s)
		it.No = devNo(s)
		it.WoType = "维修"
		switch {
		case containsAny(s, "巡检", "巡查", "排查"):
			it.WoType = "巡检"
		case containsAny(s, "保养", "润滑"):
			it.WoType = "保养"
		case containsAny(s, "安全", "安全帽", "闯入", "烟火"):
			it.WoType = "安全"
		case containsAny(s, "工艺", "碳源", "曝气", "加药", "调整"):
			it.WoType = "工艺调整"
		}
		it.Priority = 2
		if containsAny(s, "紧急", "马上", "立即", "尽快") {
			it.Priority = 1
		} else if containsAny(s, "一般", "不急") {
			it.Priority = 3
		}
	case strings.Contains(s, "工单"):
		it.Kind = "workorder_list"
		switch {
		case containsAny(s, "草稿"):
			it.Status = "draft"
		case containsAny(s, "待派", "未派"):
			it.Status = "pending"
		case containsAny(s, "处理中", "进行中"):
			it.Status = "processing"
		}
	case containsAny(s, "预警", "告警", "报警", "警报"):
		it.Kind = "alarm"
		it.Status = "active"
		if containsAny(s, "全部", "所有", "历史") {
			it.Status = ""
		}
		if containsAny(s, "未处理", "未确认") {
			it.Status = "open"
		}
		for _, c := range alarmCat {
			if strings.Contains(s, c) {
				it.Category = c
				break
			}
		}
	case containsAny(s, "规程", "规范", "标准是", "限值是", "预案", "手册", "怎么处理", "如何处理", "怎么办", "应该怎么", "要求是", "案例", "依据"):
		it.Kind = "knowledge"
		it.Keyword = s
	default:
		if kw := devKeyword(s); kw != "" && !containsAny(s, "电耗", "用电量", "电量", "排名", "趋势") {
			it.Kind = "device"
			it.Keyword = kw
			it.No = devNo(s)
		} else if containsAny(s, "设备") && containsAny(s, "故障", "状态", "健康", "检修", "多少", "哪些") {
			it.Kind = "device"
			if containsAny(s, "故障") {
				it.Status = "fault"
			} else if containsAny(s, "检修") {
				it.Status = "maintain"
			}
		}
	}
	return it
}

const intentPrompt = `你是智慧水务平台 AI 助手的意图分类器。只输出 JSON：{"kind":"ask|device|alarm|workorder_list|workorder_draft|knowledge|nav|help",
"keyword":"设备类别/检索词/页面名","no":"设备编号如2#","status":"状态","category":"预警类别","woType":"维修|巡检|保养|工艺调整|安全","priority":1-3}。
查指标数据为 ask；查某台设备状态为 device；生成/创建工单为 workorder_draft（只是草稿）；问规程制度为 knowledge。`

// Route 意图识别：大模型优先，规则兜底；厂站识别始终由规则完成（只认权限目录里的厂站）
func (e *Engine) Route(ctx context.Context, msg string, cat Catalog) (Intent, string) {
	rule := RouteIntent(msg, cat)
	if e.LLMEnabled() {
		if txt, err := e.ChatJSON(ctx, intentPrompt, msg); err == nil {
			var it Intent
			if json.Unmarshal([]byte(txt), &it) == nil && it.Kind != "" {
				it.PlantIDs = rule.PlantIDs
				if it.Kind == "workorder_draft" && it.Priority == 0 {
					it.Priority = 2
				}
				return it, "llm"
			}
		}
	}
	return rule, "rule"
}
