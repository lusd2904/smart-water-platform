package handler

// T19 公众服务：模型、字典、校验工具、建表与演示造数。
//   - 内部大屏接口（/api/public/*，需登录）见 ext_public_admin.go；
//   - 免登录公众接口（/api/open/*）见 ext_public_open.go。
// 表：pub_appeals 公众诉求、pub_disclose_items 公开项配置、pub_disclose_records 发布记录、
//     pub_sessions 开放日场次、pub_bookings 开放日预约、pub_sciences 科普内容。
// 数据权限：属于厂站的对象按 mw.Get(c).PlantIDs 过滤；未分派厂站的诉求（plant_id=0）按 org_path LIKE RootPath% 过滤。
// 启动时 AutoMigrate，表为空时幂等造演示数据（不改 seed.go，已有库重启即生效）。

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	mrand "math/rand"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ---------- 模型 ----------

// PubAppeal 公众诉求：受理(accepted) → 转工单(dispatched) → 处置(handled) → 回访(visited)
type PubAppeal struct {
	model.Base
	Code         string     `gorm:"size:32;uniqueIndex" json:"code"` // 受理编号 GS+yymmdd+6 位随机数
	Source       string     `gorm:"size:16;index" json:"source"`     // 12345|hotline|open
	Category     string     `gorm:"size:32;index" json:"category"`
	Area         string     `gorm:"size:64" json:"area"`
	Location     string     `gorm:"size:128" json:"location"`
	Lng          float64    `json:"lng"`
	Lat          float64    `json:"lat"`
	Content      string     `gorm:"type:text" json:"content"`
	Name         string     `gorm:"size:32" json:"-"` // 诉求人姓名/手机号不直接出接口，统一打码后输出
	Phone        string     `gorm:"size:20;index" json:"-"`
	PlantID      uint       `gorm:"index" json:"plantId"`
	OrgPath      string     `gorm:"size:255;index" json:"-"`
	Status       string     `gorm:"size:16;index" json:"status"`
	Urgent       bool       `json:"urgent"`
	Operator     string     `gorm:"size:64" json:"operator"`
	AcceptedAt   time.Time  `gorm:"index" json:"acceptedAt"`
	DeadlineAt   time.Time  `json:"deadlineAt"`
	DispatchedAt *time.Time `json:"dispatchedAt"`
	HandledAt    *time.Time `json:"handledAt"`
	VisitedAt    *time.Time `json:"visitedAt"`
	WorkOrderID  uint       `gorm:"index" json:"workOrderId"`
	Feedback     string     `gorm:"size:600" json:"feedback"`
	Satisfaction int        `json:"satisfaction"` // 1–5
	VisitNote    string     `gorm:"size:400" json:"visitNote"`
}

func (PubAppeal) TableName() string { return "pub_appeals" }

// PubDiscloseItem 公开项配置：某厂某出水指标是否对外公开、更新频次（hourly=实时最新值，daily=昨日日均值）
type PubDiscloseItem struct {
	model.Base
	PlantID    uint   `gorm:"uniqueIndex:idx_pub_di,priority:1" json:"plantId"`
	MetricCode string `gorm:"size:64;uniqueIndex:idx_pub_di,priority:2" json:"metricCode"`
	Enabled    bool   `json:"enabled"`
	Freq       string `gorm:"size:16" json:"freq"`
}

func (PubDiscloseItem) TableName() string { return "pub_disclose_items" }

// PubDiscloseRecord 发布记录：published（当前生效，每厂至多一条）|superseded（被新发布替代）|revoked（已撤回）
type PubDiscloseRecord struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	OrgPath      string     `gorm:"size:255;index" json:"-"`
	Metrics      string     `gorm:"size:255" json:"metrics"`   // 本次发布的指标编码，逗号分隔
	Snapshot     string     `gorm:"type:text" json:"snapshot"` // 发布时数值快照 JSON
	Status       string     `gorm:"size:16;index" json:"status"`
	Operator     string     `gorm:"size:64" json:"operator"`
	Note         string     `gorm:"size:255" json:"note"`
	PublishedAt  time.Time  `gorm:"index" json:"publishedAt"`
	RevokedAt    *time.Time `json:"revokedAt"`
	RevokeReason string     `gorm:"size:255" json:"revokeReason"`
}

func (PubDiscloseRecord) TableName() string { return "pub_disclose_records" }

// PubSession 开放日场次：open|closed|cancelled
type PubSession struct {
	model.Base
	PlantID  uint      `gorm:"index" json:"plantId"`
	OrgPath  string    `gorm:"size:255;index" json:"-"`
	Title    string    `gorm:"size:64" json:"title"`
	StartAt  time.Time `gorm:"index" json:"startAt"`
	EndAt    time.Time `json:"endAt"`
	Capacity int       `json:"capacity"`
	Address  string    `gorm:"size:128" json:"address"`
	Note     string    `gorm:"size:400" json:"note"`
	Status   string    `gorm:"size:16;index" json:"status"`
}

func (PubSession) TableName() string { return "pub_sessions" }

// PubBooking 开放日预约：pending|approved|rejected
type PubBooking struct {
	model.Base
	Code       string     `gorm:"size:32;uniqueIndex" json:"code"` // 预约号 YY+yymmdd+6 位随机数
	SessionID  uint       `gorm:"index" json:"sessionId"`
	PlantID    uint       `gorm:"index" json:"plantId"`
	OrgPath    string     `gorm:"size:255" json:"-"`
	Name       string     `gorm:"size:32" json:"-"`
	Phone      string     `gorm:"size:20;index" json:"-"`
	People     int        `json:"people"`
	Unit       string     `gorm:"size:64" json:"unit"` // 单位/团体（可空）
	Status     string     `gorm:"size:16;index" json:"status"`
	ReviewNote string     `gorm:"size:255" json:"reviewNote"`
	Reviewer   string     `gorm:"size:64" json:"reviewer"`
	ReviewedAt *time.Time `json:"reviewedAt"`
}

func (PubBooking) TableName() string { return "pub_bookings" }

// PubScience 科普内容：draft|published
type PubScience struct {
	model.Base
	Title       string     `gorm:"size:128" json:"title"`
	Category    string     `gorm:"size:32" json:"category"`
	Summary     string     `gorm:"size:255" json:"summary"`
	Content     string     `gorm:"type:text" json:"content"`
	Status      string     `gorm:"size:16;index" json:"status"`
	OrgPath     string     `gorm:"size:255;index" json:"-"`
	Author      string     `gorm:"size:64" json:"author"`
	Views       int        `json:"views"`
	PublishedAt *time.Time `json:"publishedAt"`
}

func (PubScience) TableName() string { return "pub_sciences" }

// ---------- 字典 ----------

// pubCategories 诉求分类与处置时限（小时）、转工单默认类型
var pubCategories = []struct {
	Name   string
	Hours  int
	WoType string
}{
	{"污水冒溢", 24, "维修"}, {"管网破损", 48, "维修"}, {"井盖缺失", 12, "安全"}, {"排水不畅", 48, "维修"},
	{"异味噪声", 72, "巡检"}, {"水质疑问", 72, "巡检"}, {"施工影响", 72, "巡检"}, {"其他", 120, "巡检"},
}

func pubCat(name string) (hours int, woType string, ok bool) {
	for _, c := range pubCategories {
		if c.Name == name {
			return c.Hours, c.WoType, true
		}
	}
	return 0, "", false
}

var pubSourceName = map[string]string{"12345": "12345热线", "hotline": "服务热线", "open": "网上投诉"}
var pubAppealStatusName = map[string]string{"accepted": "已受理", "dispatched": "处置中", "handled": "已处置", "visited": "已办结"}
var pubBookingStatusName = map[string]string{"pending": "待审核", "approved": "预约成功", "rejected": "未通过"}

// pubOutMetrics 可对外公开的出水指标
var pubOutMetrics = []string{"cod_out", "nh3_out", "tn_out", "tp_out"}
var pubFreqName = map[string]string{"hourly": "每小时（实时值）", "daily": "每日（昨日日均值）"}
var pubScienceCats = []string{"工艺科普", "水质知识", "节水护水", "活动回顾"}
var pubWoTypes = []string{"维修", "巡检", "保养", "工艺调整", "安全"}

func pubIn(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// pubWoCan 工单状态能否从 from 流转到 to（复用 handler.go 的 woFlow）
func pubWoCan(from, to string) bool { return pubIn(woFlow[from], to) }

func pubInScope(ids []uint, id uint) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// pubQualityVer 公开配置/发布/撤回时递增，公众端水质缓存据此失效
var pubQualityVer atomic.Int64

// ---------- 校验与脱敏 ----------

var (
	pubPhoneRe  = regexp.MustCompile(`^1[3-9]\d{9}$`)
	pubNameRe   = regexp.MustCompile(`^[\p{Han}A-Za-z·]{1,20}$`)
	pubCodeRe   = regexp.MustCompile(`^[A-Z]{2}\d{12}$`)
	pubPhone4Re = regexp.MustCompile(`^\d{4}$`)
)

// pubClean 去首尾空白与控制字符；multiline 时保留换行（最多连续 2 个）
func pubClean(s string, multiline bool) string {
	var b strings.Builder
	nl := 0
	for _, r := range strings.TrimSpace(s) {
		if r == '\n' && multiline {
			if nl < 2 {
				b.WriteRune(r)
			}
			nl++
			continue
		}
		if r == '\t' || r == '\r' || r == '\n' {
			r = ' '
		}
		if unicode.IsControl(r) || r == utf8.RuneError {
			continue
		}
		nl = 0
		b.WriteRune(r)
	}
	return b.String()
}

func pubLen(s string) int { return utf8.RuneCountInString(s) }

// pubLenOK 去空白后的字数在 [min,max] 内
func pubLenOK(s string, min, max int) bool { n := pubLen(s); return n >= min && n <= max }

func pubMaskPhone(p string) string {
	if len(p) < 7 {
		return "****"
	}
	return p[:3] + "****" + p[len(p)-4:]
}

func pubMaskName(n string) string {
	r := []rune(n)
	switch len(r) {
	case 0:
		return ""
	case 1:
		return "*"
	case 2:
		return string(r[0]) + "*"
	}
	return string(r[0]) + strings.Repeat("*", len(r)-2) + string(r[len(r)-1])
}

func pubDigits(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		v, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			v = big.NewInt(int64(time.Now().UnixNano() % 10))
		}
		b.WriteByte(byte('0' + v.Int64()))
	}
	return b.String()
}

// pubNewCode 对外编号：两位前缀 + yymmdd + 6 位随机数（不可按顺序猜测）
func pubNewCode(prefix string, t time.Time) string { return prefix + t.Format("060102") + pubDigits(6) }

func pubWOCode(t time.Time) string { return "WO" + t.Format("060102150405") + pubDigits(3) }

// ---------- 厂站信息 ----------

type pubPlant struct {
	ID        uint    `json:"id"`
	Name      string  `json:"name"`
	ShortName string  `json:"shortName"`
	District  string  `json:"district"`
	Standard  string  `json:"standard"`
	Process   string  `json:"process"`
	Capacity  float64 `json:"capacity"`
	OrgPath   string  `json:"-"`
	Lng       float64 `json:"lng"`
	Lat       float64 `json:"lat"`
}

// pubPlantAll 全部厂站（仅供公众端与造数使用，不得用于内部接口）
func (h *H) pubPlantAll() []pubPlant { return h.pubPlantQuery(nil, true) }

// pubPlantList 按数据权限取厂站：ids 为空（含 nil）时返回空，避免权限为空时退化成全部厂站
func (h *H) pubPlantList(ids []uint) []pubPlant {
	if len(ids) == 0 {
		return []pubPlant{}
	}
	return h.pubPlantQuery(ids, false)
}

func (h *H) pubPlantQuery(ids []uint, all bool) []pubPlant {
	var rows []pubPlant
	q := h.DB.Table("plants").Select("plants.id, plants.name, plants.short_name, plants.district, plants.standard, plants.process, plants.capacity, orgs.path AS org_path, orgs.lng, orgs.lat").
		Joins("JOIN orgs ON orgs.id = plants.org_id")
	if !all {
		q = q.Where("plants.id IN ?", ids)
	}
	q.Order("plants.id").Scan(&rows)
	return rows
}

func (h *H) pubPlantOne(id uint) (pubPlant, bool) {
	l := h.pubPlantList([]uint{id})
	if len(l) == 0 {
		return pubPlant{}, false
	}
	return l[0], true
}

// pubRootPath 集团根节点路径（未分派厂站的公众诉求挂在这里，仅集团视角可见）
func (h *H) pubRootPath() string {
	var ps []string
	h.DB.Model(&model.Org{}).Where("type = ?", "group").Order("id").Limit(1).Pluck("path", &ps)
	if len(ps) == 0 || ps[0] == "" {
		return "/"
	}
	return ps[0]
}

func (h *H) pubUserName(uid uint) string {
	var u model.User
	h.DB.First(&u, uid)
	return u.Name
}

// ---------- 出水指标取值 ----------

type pubMetricVal struct {
	Code  string   `json:"code"`
	Name  string   `json:"name"`
	Unit  string   `json:"unit"`
	Limit float64  `json:"limit"`
	Freq  string   `json:"freq"`
	Value *float64 `json:"value"`
}

func (h *H) pubMetricDefs() map[string]model.MetricDef {
	var defs []model.MetricDef
	h.DB.Where("code IN ?", pubOutMetrics).Find(&defs)
	m := map[string]model.MetricDef{}
	for _, d := range defs {
		m[d.Code] = d
	}
	return m
}

// pubValues 按更新频次取值：hourly 取时序最新值；daily 取昨日日均值（无数据时回退最新值）
func (h *H) pubValues(plantID uint, freq map[string]string, codes []string, defs map[string]model.MetricDef) []pubMetricVal {
	var latestCodes []string
	for _, c := range codes {
		latestCodes = append(latestCodes, c)
	}
	latest := map[string]float64{}
	if h.TS != nil && len(latestCodes) > 0 {
		latest, _ = h.TS.Latest(plantID, latestCodes)
	}
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	out := make([]pubMetricVal, 0, len(codes))
	for _, c := range codes {
		d := defs[c]
		f := freq[c]
		if f == "" {
			f = "daily"
		}
		mv := pubMetricVal{Code: c, Name: d.Name, Unit: d.Unit, Limit: d.Limit, Freq: f}
		if v, ok := latest[c]; ok {
			v := math.Round(v*1000) / 1000
			mv.Value = &v
		}
		if f == "daily" && h.TS != nil {
			if pts, err := h.TS.Series(plantID, c, day.AddDate(0, 0, -1), day); err == nil && len(pts) > 0 {
				s := 0.0
				for _, p := range pts {
					s += p.Value
				}
				v := math.Round(s/float64(len(pts))*1000) / 1000
				mv.Value = &v
			}
		}
		if mv.Name == "" {
			mv.Name = c
		}
		out = append(out, mv)
	}
	return out
}

// ---------- 注册：建表 + 造数 + 路由 ----------

func init() {
	// Register 中免登录路由先于登录路由注册，建表与造数放在这里执行一次
	AddPublicRoutes(func(h *H, p *gin.RouterGroup) {
		if err := h.pubSetup(); err != nil {
			fmt.Println("public service setup:", err)
		}
		h.pubRegisterOpen(p)
	})
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.pubRegisterAdmin(a) })
}

func (h *H) pubSetup() error {
	if err := h.DB.AutoMigrate(&PubAppeal{}, &PubDiscloseItem{}, &PubDiscloseRecord{}, &PubSession{}, &PubBooking{}, &PubScience{}); err != nil {
		return err
	}
	// 关闭演示数据开关时仅保留建表迁移，跳过公众服务 4 步演示造数。
	if !h.DemoSeedEnabled() {
		return nil
	}
	plants := h.pubPlantAll()
	if len(plants) == 0 {
		return nil // 空库由 seed 负责，下次启动再造
	}
	for _, s := range []struct {
		name string
		m    any
		f    func([]pubPlant) error
	}{
		{"appeals", &PubAppeal{}, h.pubSeedAppeals},
		{"disclose", &PubDiscloseItem{}, h.pubSeedDisclose},
		{"openday", &PubSession{}, h.pubSeedOpenday},
		{"science", &PubScience{}, func([]pubPlant) error { return h.pubSeedScience() }},
	} {
		var n int64
		if err := h.DB.Model(s.m).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if err := s.f(plants); err != nil {
			return fmt.Errorf("seed %s: %w", s.name, err)
		}
		fmt.Println("public service seed:", s.name)
	}
	return nil
}

// ---------- 演示造数 ----------

var (
	pubSurnames = []rune("王李张刘陈杨黄赵吴周徐孙马朱胡郭何高林罗郑梁谢宋唐许韩冯邓曹彭曾肖田董袁潘蒋蔡余杜叶程苏魏吕丁任沈姚卢姜崔钟谭陆汪范金石廖贾夏韦方白邹孟熊秦邱江尹薛顾钱严戴")
	pubGiven    = []string{"伟", "芳", "敏", "静", "磊", "洋", "艳", "杰", "娟", "涛", "明", "超", "霞", "平", "刚", "华", "萍", "斌", "婷", "雪",
		"建国", "志强", "海燕", "晓东", "建华", "丽娟", "文军", "玉兰", "秀珍", "子轩", "梓涵", "一鸣", "思远", "佳怡", "雨桐", "国庆", "春梅", "永刚", "立新", "美琴"}
	pubRoads = []string{"东环路", "星湖街", "现代大道", "金鸡湖大道", "宝带西路", "吴中大道", "苏州大道东", "长江路", "友新路", "石湖西路",
		"东吴北路", "干将东路", "人民路", "西环路", "独墅湖大道", "南环东路", "金枫路", "狮山路", "太湖东路", "娄葑路", "苏虹中路", "旺墩路"}
	pubCommunities = []string{"星湖苑", "金湖湾", "东港新村", "湖畔花园", "阳光城", "新加花园", "翰林缘", "吴中锦苑", "石湖华城", "长桥新村",
		"南环新村", "滨江苑", "枫桥人家", "狮山花园", "苏锦新村", "月亮湾公寓"}
	pubContents = map[string][]string{
		"污水冒溢": {"%s附近窨井向外冒污水，路面污水横流有明显臭味，影响行人通行，请尽快处理。", "%s小区化粪池/污水井满溢，楼道口积水发臭已两天。"},
		"管网破损": {"%s人行道路面下沉开裂，疑似下方排水管道破损，存在安全隐患。", "%s路面出现塌陷坑，能看到下面的管道，请派人查看。"},
		"井盖缺失": {"%s机动车道上井盖松动，车辆经过哐哐响，夜间很吵也很危险。", "%s非机动车道井盖缺失，只放了一个锥桶，电动车容易掉进去。"},
		"排水不畅": {"昨晚下雨后%s积水严重，雨水口排水很慢，积水至今未完全退去。", "%s路口雨水箅子被落叶垃圾堵住，一下雨就积水没过脚踝。"},
		"异味噪声": {"%s附近污水泵站夜间有明显臭味，开窗就能闻到，影响周边居民休息。", "%s附近泵站设备夜间噪声较大，希望采取降噪措施。"},
		"水质疑问": {"看到%s附近河道排口有浑浊水排出，想了解是否是污水厂排水，出水是否达标。", "%s附近河道水体发黑有异味，怀疑有污水直排。"},
		"施工影响": {"%s管网施工围挡占道，没有设置警示灯，晚上通行不便。", "%s污水管道施工后路面恢复不平整，车辆颠簸。"},
		"其他":   {"咨询%s所在片区新建商铺污水接入市政管网（纳管）的办理流程和所需材料。", "%s附近想反映排水户乱接雨污水管的问题，请相关部门核查。"},
	}
	pubFeedbacks = map[string]string{
		"污水冒溢": "养护班组已到场，对下游堵塞管段进行高压疏通，冒溢已停止，现场已冲洗消毒。",
		"管网破损": "经 CCTV 检测确认管道局部破损，已完成开挖修复并恢复路面，围挡已拆除。",
		"井盖缺失": "已更换防沉降井盖并加装防坠网，现场复核无异响。",
		"排水不畅": "已清掏雨水口及连接管淤积物，复测排水正常，已纳入汛前重点巡查清单。",
		"异味噪声": "已检查泵站除臭设施并更换生物滤料，调整夜间运行时段，现场复测臭气浓度达标。",
		"水质疑问": "经现场取样检测，该排口为雨水排口，水质符合要求；已向市民说明污水厂出水水质公开渠道。",
		"施工影响": "已责成施工单位完善警示设施并夜间亮灯，路面已重新铺装找平。",
		"其他":   "已电话答复市民办理流程及所需材料，并告知线上办理渠道。",
	}
	pubVisitNotes = map[int]string{5: "市民表示满意，处置及时", 4: "基本满意，希望加强日常巡查", 3: "处置结果一般，建议持续关注", 2: "市民对处置时效不满意，已向班组反馈改进"}
	pubCrews      = []string{"管网养护一班", "管网养护二班", "泵站运维班", "厂区运行班", "巡检班组"}
)

func pubRandName(r *mrand.Rand) string {
	return string(pubSurnames[r.Intn(len(pubSurnames))]) + pubGiven[r.Intn(len(pubGiven))]
}

func pubRandPhone(r *mrand.Rand) string {
	p := []string{"3", "5", "7", "8", "9"}[r.Intn(5)]
	return fmt.Sprintf("1%s%09d", p, r.Intn(1000000000))
}

func pubRandLoc(r *mrand.Rand) string {
	switch r.Intn(3) {
	case 0:
		return fmt.Sprintf("%s%d号", pubRoads[r.Intn(len(pubRoads))], 8+r.Intn(800))
	case 1:
		a, b := r.Intn(len(pubRoads)), r.Intn(len(pubRoads))
		if a == b {
			b = (b + 1) % len(pubRoads)
		}
		return pubRoads[a] + "与" + pubRoads[b] + "交叉口"
	}
	return pubCommunities[r.Intn(len(pubCommunities))] + []string{"北门", "南门", "东门", "3号楼旁", "地下车库入口"}[r.Intn(5)]
}

func pubPick(r *mrand.Rand, weights []int) int {
	t := 0
	for _, w := range weights {
		t += w
	}
	v := r.Intn(t)
	for i, w := range weights {
		if v < w {
			return i
		}
		v -= w
	}
	return len(weights) - 1
}

func pubTP(t time.Time) *time.Time { return &t }

// pubSeedAppeals 近 90 天诉求：按受理时长自然推进到各环节；处置中的诉求真实建工单
func (h *H) pubSeedAppeals(plants []pubPlant) error {
	r := mrand.New(mrand.NewSource(20261219))
	now := time.Now()
	root := h.pubRootPath()
	catW := []int{18, 10, 12, 22, 14, 8, 10, 6}
	capW := make([]int, len(plants))
	for i, p := range plants {
		capW[i] = int(math.Max(1, p.Capacity))
	}
	var list []PubAppeal
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for d := 89; d >= 0; d-- {
		day := today.AddDate(0, 0, -d)
		n := 2 + r.Intn(4)
		rain := d%11 == 3 || d%17 == 5 // 降雨日：排水不畅、冒溢诉求集中
		if rain {
			n += 4
		}
		for k := 0; k < n; k++ {
			mins := 7*60 + r.Intn(15*60)
			t := day.Add(time.Duration(mins) * time.Minute)
			if !t.Before(now) {
				continue
			}
			ci := pubPick(r, catW)
			if rain && k >= n-4 {
				ci = []int{0, 3}[r.Intn(2)]
			}
			cat := pubCategories[ci]
			src := []string{"12345", "hotline", "open"}[pubPick(r, []int{55, 25, 20})]
			p := plants[pubPick(r, capW)]
			loc := pubRandLoc(r)
			tpl := pubContents[cat.Name]
			a := PubAppeal{Source: src, Category: cat.Name, Area: p.District, Location: loc,
				Lng: p.Lng + (r.Float64()-0.5)*0.08, Lat: p.Lat + (r.Float64()-0.5)*0.06,
				Content: fmt.Sprintf(tpl[r.Intn(len(tpl))], loc), Name: pubRandName(r), Phone: pubRandPhone(r),
				PlantID: p.ID, OrgPath: p.OrgPath, Urgent: ci == 0 || ci == 2, AcceptedAt: t,
				DeadlineAt: t.Add(time.Duration(cat.Hours) * time.Hour),
				Operator:   map[string]string{"12345": "12345工单转办", "hotline": "服务热线坐席", "open": "网上受理"}[src]}
			a.CreatedAt = t
			a.Code = fmt.Sprintf("GS%s%06d", t.Format("060102"), r.Intn(1000000))
			age := now.Sub(t).Hours()
			dd := 0.3 + r.Float64()*5
			if a.Urgent {
				dd *= 0.4
			}
			hd := float64(cat.Hours) * (0.2 + r.Float64()*0.95) // 约 15% 超时办结
			vd := 6 + r.Float64()*40
			stuck := r.Float64() < 0.03 && age > float64(cat.Hours)*1.5
			switch {
			case age < dd:
				a.Status = "accepted"
			case age < dd+hd || stuck:
				a.Status = "dispatched"
			case age < dd+hd+vd:
				a.Status = "handled"
			default:
				a.Status = "visited"
			}
			if a.Status != "accepted" {
				a.DispatchedAt = pubTP(t.Add(time.Duration(dd * float64(time.Hour))))
			}
			if a.Status == "handled" || a.Status == "visited" {
				a.HandledAt = pubTP(t.Add(time.Duration((dd + hd) * float64(time.Hour))))
				a.Feedback = pubFeedbacks[cat.Name]
			}
			if a.Status == "visited" {
				a.VisitedAt = pubTP(t.Add(time.Duration((dd + hd + vd) * float64(time.Hour))))
				a.Satisfaction = []int{5, 4, 3, 2}[pubPick(r, []int{60, 28, 8, 4})]
				if hd > float64(cat.Hours) && a.Satisfaction > 3 {
					a.Satisfaction = 3
				}
				a.VisitNote = pubVisitNotes[a.Satisfaction]
			}
			// 网上投诉未填写片区时尚未分派厂站，挂集团根节点（仅集团视角可见）
			if a.Status == "accepted" && src == "open" && r.Intn(2) == 0 {
				a.PlantID, a.OrgPath, a.Area = 0, root, ""
			}
			list = append(list, a)
		}
	}
	return h.DB.Transaction(func(tx *gorm.DB) error {
		for i := range list {
			a := &list[i]
			if a.Status == "dispatched" {
				hours, woType, _ := pubCat(a.Category)
				st := "processing"
				if now.Sub(*a.DispatchedAt) < 4*time.Hour {
					st = "pending"
				}
				prio := 2
				if a.Urgent {
					prio = 1
				}
				due := a.DeadlineAt
				wo := model.WorkOrder{Code: fmt.Sprintf("WOGS%s%03d", a.DispatchedAt.Format("0601021504"), i%1000), PlantID: a.PlantID, OrgPath: a.OrgPath,
					Type: woType, Title: pubWOTitle(a), Content: pubWOContent(a, hours), Priority: prio, Status: st,
					Assignee: pubCrews[i%len(pubCrews)], Creator: "公众服务中心", DueAt: &due}
				wo.CreatedAt = *a.DispatchedAt
				if err := tx.Create(&wo).Error; err != nil {
					return err
				}
				a.WorkOrderID = wo.ID
			}
		}
		return tx.CreateInBatches(list, 100).Error
	})
}

func pubWOTitle(a *PubAppeal) string {
	loc := []rune(a.Location)
	if len(loc) > 40 {
		loc = loc[:40]
	}
	return fmt.Sprintf("【公众诉求】%s · %s", a.Category, string(loc))
}

// pubWOContent 工单正文不含诉求人姓名与手机号（工单在全平台可见）
func pubWOContent(a *PubAppeal, hours int) string {
	return fmt.Sprintf("诉求编号：%s\n受理来源：%s\n问题位置：%s\n诉求内容：%s\n处置时限：%d 小时（%s 前）",
		a.Code, pubSourceName[a.Source], a.Location, a.Content, hours, a.DeadlineAt.Format("01-02 15:04"))
}

func (h *H) pubSnapshot(plantID uint, codes []string, freq map[string]string, defs map[string]model.MetricDef) string {
	b, _ := json.Marshal(h.pubValues(plantID, freq, codes, defs))
	return string(b)
}

// pubSeedDisclose 每厂 4 项出水指标公开配置 + 发布记录；最后一座厂留作“待配置”
func (h *H) pubSeedDisclose(plants []pubPlant) error {
	now := time.Now()
	defs := h.pubMetricDefs()
	return h.DB.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			if i == len(plants)-1 && len(plants) > 2 {
				break
			}
			freq := map[string]string{}
			var codes []string
			for _, c := range pubOutMetrics {
				f := "daily"
				if i < 2 {
					f = "hourly"
				}
				on := !(i%3 == 2 && c == "tn_out")
				freq[c] = f
				if on {
					codes = append(codes, c)
				}
				if err := tx.Create(&PubDiscloseItem{PlantID: p.ID, MetricCode: c, Enabled: on, Freq: f}).Error; err != nil {
					return err
				}
			}
			snap := h.pubSnapshot(p.ID, codes, freq, defs)
			mk := func(daysAgo float64, status, note string) PubDiscloseRecord {
				t := now.Add(-time.Duration(daysAgo * 24 * float64(time.Hour)))
				rec := PubDiscloseRecord{PlantID: p.ID, OrgPath: p.OrgPath, Metrics: strings.Join(codes, ","), Snapshot: snap, Status: status,
					Operator: "集团调度中心", Note: note, PublishedAt: t}
				rec.CreatedAt = t
				return rec
			}
			recs := []PubDiscloseRecord{mk(35+float64(i), "superseded", "季度例行发布")}
			if i == 1 {
				rv := mk(12, "revoked", "出水在线仪表更换后重新发布")
				rv.RevokedAt = pubTP(rv.PublishedAt.Add(20 * time.Hour))
				rv.RevokeReason = "在线仪表校准期间数据暂停公开"
				recs = append(recs, rv)
			}
			recs = append(recs, mk(1+float64(i%3)+0.3, "published", "月度例行发布"))
			if err := tx.Create(&recs).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// pubSeedOpenday 近 8 周已结束场次 + 未来 4 周可预约场次与预约
func (h *H) pubSeedOpenday(plants []pubPlant) error {
	r := mrand.New(mrand.NewSource(20261220))
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	sat := today.AddDate(0, 0, (int(time.Saturday)-int(today.Weekday())+7)%7)
	if !sat.After(today) {
		sat = sat.AddDate(0, 0, 7)
	}
	ps := append([]pubPlant(nil), plants...)
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].Capacity > ps[j].Capacity })
	if len(ps) > 3 {
		ps = ps[:3]
	}
	note := "参观线路：进水泵房 → 生化池 → 深度处理车间 → 中控室 → 科普展厅，全程约 2 小时。请携带身份证件、穿平底鞋，14 岁以下需家长陪同。"
	units := []string{"", "", "", "苏州工业园区星海小学", "吴中区长桥街道社区", "苏州科技大学环境学院", "金鸡湖街道志愿者协会"}
	type plan struct {
		p       pubPlant
		start   time.Time
		cap     int
		group   bool
		past    bool
		issueNo int
	}
	var plans []plan
	no := 30
	for w := -8; w <= 3; w += 2 {
		p := ps[(w+8)/2%len(ps)]
		no++
		plans = append(plans, plan{p: p, start: sat.AddDate(0, 0, 7*w).Add(9*time.Hour + 30*time.Minute), cap: 30, past: w < 0, issueNo: no})
	}
	plans = append(plans, plan{p: ps[0], start: sat.AddDate(0, 0, 4).Add(14 * time.Hour), cap: 60, group: true, issueNo: 0})
	plans = append(plans, plan{p: ps[len(ps)-1], start: sat.AddDate(0, 0, 7).Add(9*time.Hour + 30*time.Minute), cap: 30, issueNo: no + 1})
	return h.DB.Transaction(func(tx *gorm.DB) error {
		for _, x := range plans {
			name := x.p.ShortName
			if name == "" {
				name = x.p.Name
			}
			title := fmt.Sprintf("%s公众开放日（第%d期）", name, x.issueNo)
			if x.group {
				title = name + "校园·社区团体专场"
			}
			st := "open"
			if x.past {
				st = "closed"
			}
			s := PubSession{PlantID: x.p.ID, OrgPath: x.p.OrgPath, Title: title, StartAt: x.start, EndAt: x.start.Add(2 * time.Hour),
				Capacity: x.cap, Address: x.p.District + " " + x.p.Name + "（科普展厅集合）", Note: note, Status: st}
			s.CreatedAt = x.start.AddDate(0, 0, -21)
			if err := tx.Create(&s).Error; err != nil {
				return err
			}
			left := x.cap
			nb := 5 + r.Intn(5)
			for k := 0; k < nb && left > 0; k++ {
				ppl := 1 + r.Intn(4)
				unit := units[r.Intn(len(units))]
				if x.group {
					unit = units[3+r.Intn(4)]
					ppl = 8 + r.Intn(10)
				}
				if ppl > left {
					ppl = left
				}
				ct := x.start.AddDate(0, 0, -(1 + r.Intn(14))).Add(-time.Duration(r.Intn(600)) * time.Minute)
				if ct.After(now) {
					ct = now.Add(-time.Duration(1+r.Intn(48)) * time.Hour)
				}
				b := PubBooking{Code: fmt.Sprintf("YY%s%06d", ct.Format("060102"), r.Intn(1000000)), SessionID: s.ID, PlantID: x.p.ID, OrgPath: x.p.OrgPath,
					Name: pubRandName(r), Phone: pubRandPhone(r), People: ppl, Unit: unit}
				b.CreatedAt = ct
				switch v := r.Float64(); {
				case x.past || v < 0.55:
					b.Status = "approved"
				case v < 0.88:
					b.Status = "pending"
				default:
					b.Status = "rejected"
					b.ReviewNote = []string{"同一手机号已预约其他场次", "团体人数超出本场剩余名额，建议改约团体专场"}[r.Intn(2)]
				}
				if b.Status != "pending" {
					b.Reviewer = "公众服务中心"
					b.ReviewedAt = pubTP(ct.Add(time.Duration(2+r.Intn(20)) * time.Hour))
					if b.ReviewedAt.After(now) {
						b.ReviewedAt = pubTP(now)
					}
				}
				if b.Status != "rejected" {
					left -= ppl
				}
				if err := tx.Create(&b).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (h *H) pubSeedScience() error {
	now := time.Now()
	root := h.pubRootPath()
	items := []struct{ t, c, s, body string }{
		{"一滴污水的“净化之旅”", "工艺科普", "从下水道到清澈河流，污水在污水厂里要经历哪些处理环节？",
			"生活污水经市政管网收集后进入污水处理厂，首先经过粗、细格栅拦截塑料袋、树枝等大块杂物，再进入沉砂池去除泥沙。\n随后污水进入生化池，在缺氧、厌氧、好氧交替的环境中，数以亿计的微生物“吃掉”有机物，并完成脱氮除磷。\n二沉池让微生物絮体沉降分离，深度处理单元（高效沉淀、滤池）进一步去除悬浮物和总磷，最后经紫外线消毒后达标排放或再生利用。"},
		{"AAO 工艺是什么？", "工艺科普", "厌氧—缺氧—好氧，三个“A/O”区如何分工协作完成脱氮除磷。",
			"AAO 即厌氧（Anaerobic）—缺氧（Anoxic）—好氧（Oxic）工艺。厌氧区里聚磷菌释放磷；缺氧区里反硝化菌利用有机物把硝酸盐还原成氮气逸出；好氧区里硝化菌把氨氮转化为硝酸盐，聚磷菌过量吸收磷。\n通过内回流和污泥回流，三个区域循环配合，实现有机物、氮、磷的同步去除。"},
		{"好氧颗粒污泥：会“抱团”的微生物", "工艺科普", "新一代污水处理技术，占地更小、能耗更低。",
			"好氧颗粒污泥（AGS）是微生物自发聚集形成的致密颗粒，直径通常 0.2–5 毫米，沉降速度是传统絮状污泥的数倍。\n颗粒由外到内形成好氧、缺氧、厌氧分层，在一个池子里就能同时完成脱氮除磷，可节省约 30% 占地和能耗。"},
		{"出水 COD、氨氮、总磷分别代表什么？", "水质知识", "看懂水质公开页面上的几项关键指标。",
			"COD（化学需氧量）反映水中有机污染物的多少，数值越低水越干净。\n氨氮是水体中以氨形式存在的氮，过高会消耗水中溶解氧、对鱼类有毒。\n总氮、总磷是导致河湖富营养化、蓝藻暴发的主要营养元素。\n本平台公开的数据为出水口在线监测值，执行《城镇污水处理厂污染物排放标准》及地方更严格的标准。"},
		{"家庭节水小妙招", "节水护水", "一水多用、及时检修，每户每月可节水 1–2 吨。",
			"淘米水可以浇花、洗菜水可以冲厕；选用节水型马桶和花洒；刷牙、打肥皂时及时关闭水龙头；定期检查水箱和管道有无渗漏。\n每一滴节约下来的水，也意味着污水厂少处理一滴水、少耗一份电。"},
		{"请不要把油脂倒进下水道", "节水护水", "厨余油脂冷却凝固后会堵塞管道，引发污水冒溢。",
			"热油倒入下水道后遇冷凝结，会与毛发、杂物粘结成“油脂块”，逐渐堵塞小区和市政管道，下雨天极易造成污水冒溢。\n建议用厨房纸擦拭油污后投入厨余垃圾，餐饮单位须规范安装隔油设施。"},
		{"污泥去哪儿了？", "工艺科普", "污水处理产生的污泥如何实现减量化、无害化和资源化。",
			"污水处理过程中会产生大量剩余污泥。污泥先经浓缩、脱水，含水率从 99% 降到 80% 以下，再送往干化焚烧或协同处置。\n焚烧产生的热量可以发电，灰渣可用于制作建材，实现资源循环利用。"},
		{"11 月公众开放日回顾", "活动回顾", "近百位市民走进污水厂，近距离了解城市“排水心脏”。",
			"11 月的三期开放日共接待市民 96 人次，其中包括两所小学的研学团。参观者走进中控室了解智慧水务平台，在科普展厅动手做了水质小实验。\n下一期开放日预约已在“开放日预约”页面开放，欢迎报名。"},
	}
	return h.DB.Transaction(func(tx *gorm.DB) error {
		for i, x := range items {
			t := now.AddDate(0, 0, -(70 - i*8))
			st := "published"
			if i == len(items)-1 {
				st = "draft"
			}
			s := PubScience{Title: x.t, Category: x.c, Summary: x.s, Content: x.body, Status: st, OrgPath: root, Author: "公众服务中心", Views: 120 + (len(items)-i)*57}
			if st == "published" {
				s.PublishedAt = pubTP(t)
			} else {
				s.Views = 0
			}
			s.CreatedAt = t
			if err := tx.Create(&s).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
