export const PLAYBOOKS = [
  { id: 'burst', name: '供水爆管', domain: '水源 → 水厂 → 管网 → 用户', signal: '压力突降 / 流量异常', to: '/supply/leak', board: '分区计量与漏损', evidence: '压力与流量时序、DMA 边界、阀门台账、现场巡查', boundary: '关阀与停水由调度人员复核现场阀位后执行。', steps: [
    ['校验遥测', '压力、流量测点在线且时间同步吗？', '继续比较上下游与相邻分区。', '先复核传感器状态，并联系现场。', '记录缺测点与最后有效时间；转人工核查。'],
    ['定位影响', '相邻压力与流量变化符合日常范围吗？', '核对合法用水、报漏与施工变化。', '圈定疑似管段及影响用户，提交调度复核。', '补齐 DMA 边界；暂不认定爆管位置。'],
    ['现场排查', '施工报备、阀位与现场巡查均无异常吗？', '保留巡查证据，追踪压力恢复。', '记录漏水、阀位或施工证据，联系抢修。', '安排现场核对；不得凭地图直接关阀。'],
    ['供水保障', '重点用户保障与抢修资源已落实吗？', '交接修复进度、复水核验时间。', '协调重点用户保障、抢修力量与告知。', '补齐责任人与保障状态后交接。'],
  ] },
  { id: 'flood', name: '内涝预警', domain: '降雨 → 汇水 → 管网 → 泵闸 → 水体', signal: '雨势增强 / 易涝点水位上涨', to: '/drainage/flood', board: '排水防汛', evidence: '雨量、水位、视频、泵站状态、下游水位', boundary: '预警级别、交通管制与泵闸操作由防汛值班负责人确认。', steps: [
    ['核验监测', '雨量、水位与视频均在线且及时吗？', '结合实测降雨开展点位复核。', '标注失联或遮挡点，派巡查补测。', '记录最后有效时间；缺测不代表正常。'],
    ['核对积水', '低洼路段、下穿通道与易涝点均无异常吗？', '持续观察雨势、水位和影响路段。', '记录水深、范围、时间与照片并上报。', '安全位置观察，禁止冒险进入积水区域。'],
    ['检查排水', '泵组、格栅、供电与下游排水正常吗？', '交接可用泵组并持续监测。', '区分设备故障、堵塞与顶托后提交复核。', '核实泵站与下游水位，不直接推定启停。'],
    ['跟进响应', '巡查、资源与下一次报告均已落实吗？', '持续跟踪水位回落并更新记录。', '列出泵车、人员、影响道路和责任人。', '补齐资源位置、负责人和报告时点。'],
  ] },
  { id: 'outfall', name: '排口混接', domain: '排水户 → 支管 → 干管 → 排口 → 水体', signal: '旱天出流 / 水质异常', to: '/drainage/outfall', board: '排口监管', evidence: '旱天流量、降雨、化验质控、管线与取证照片', boundary: '仅筛查疑似支线；认定与执法需现场取证和专业复核。', steps: [
    ['核对样品', '点位、采样时间与质控记录有效吗？', '对照降雨与流量，排除雨后残留影响。', '复核采样链条并安排复测。', '补齐质控证据；暂不判断来源。'],
    ['识别出流', '旱天出流与水质均无异常吗？', '结合不同时间段继续观察。', '记录出流和水质变化，形成疑似线索。', '补充旱天对照；未采样不视为达标。'],
    ['上溯支线', '支线、旁通与排水户核查均无异常吗？', '保留排查范围与排除依据。', '登记疑似位置，安排专业排查并留证。', '补齐拓扑信息，避免错认污染源。'],
    ['复测闭环', '复测、整改责任与回访均已明确吗？', '交接复测日期与证据索引。', '列出未整改点、责任人和复核要求。', '补齐任务、证据索引与责任人。'],
  ] },
  { id: 'sludge', name: '污泥膨胀', domain: '进水 → 生化池 → 二沉池 → 出水', signal: 'SVI 上升 / 沉降性变差 / 泥位异常', to: '/wwtp/production', board: '污水厂生产运行', evidence: 'SVI、镜检、MLSS、DO、污泥龄、泥位与出水化验', boundary: '不替代工艺诊断；加药、排泥及参数调整须由工艺负责人审批。', steps: [
    ['复核化验', 'SVI、镜检与污泥浓度记录有效吗？', '结合沉降性、泥位和出水开展判断。', '复查采样过程，补做关键指标。', '联系化验与工艺人员补测。'],
    ['检查负荷', '进水负荷、DO、污泥龄与回流工况正常吗？', '继续观察水温与近期工艺变动。', '标注负荷、曝气或回流异常供工艺分析。', '补齐趋势和运行记录，不提供调参值。'],
    ['确认原因', '镜检与运行证据排除了膨胀风险吗？', '记录排除依据，跟踪沉降性。', '梳理丝状菌、营养失衡和设备等因素供复核。', '专业复核，不能凭单一 SVI 定因。'],
    ['跟踪效果', '审批、复测与出水跟踪均已落实吗？', '交接调整内容、审批人和观察变化。', '加密出水、泥位观察并上报未改善项。', '明确工艺负责人和复测时间。'],
  ] },
]

export function normalizeRecord(value) {
  const r = value && typeof value === 'object' ? value : {}
  const answers = Object.fromEntries([0, 1, 2, 3].flatMap(i => ['verified', 'risk', 'unknown'].includes(r.answers?.[i]) ? [[i, r.answers[i]]] : []))
  const text = key => typeof r[key] === 'string' ? r[key] : ''
  return { location: text('location'), observedAt: text('observedAt'), evidence: text('evidence'), actions: text('actions'), followUp: text('followUp'), answers }
}
export function defaultRecord() { return normalizeRecord(null) }

export function handoverText({ play, record, fields, organization, generatedAt }) {
  const r = normalizeRecord(record)
  const status = { verified: '已核实正常', risk: '发现异常', unknown: '缺测 / 待核实' }
  const pending = play.steps.flatMap((s, i) => r.answers[i] === 'verified' ? [] : [s[0] + '（' + (status[r.answers[i]] || '未排查') + '）：' + (s[{ risk: 3, unknown: 4 }[r.answers[i]]] || '请接班人员继续核实。')])
  return [
    '【跨班次值班交接简报 · 本机草稿 / 未签收】',
    '生成时间：' + generatedAt,
    '组织：' + organization,
    '交接班次：' + fields.shift,
    '交班人：' + (fields.from.trim() || '待填写') + '；接班人：' + (fields.to.trim() || '待指定'),
    '剧本：' + play.name + '；点位 / 事件：' + (r.location.trim() || '未填写'),
    '现场观测时间：' + (r.observedAt.replace('T', ' ') || '未填写'),
    '核查进度：' + Object.keys(r.answers).length + '/' + play.steps.length + ' 项有记录（不代表事件已解除）',
    ...play.steps.map((s, i) => s[0] + '：' + (status[r.answers[i]] || '未排查')),
    '事实 / 证据索引：' + (r.evidence.trim() || '未补充，交接前须复核'),
    '接班待办：' + (pending.join('；') || '剧本核查已记录正常，仍需核对未结告警和工单。'),
    '已采取措施：' + (fields.actions.trim() || '待填写'),
    '下一次复核 / 报告：' + (fields.followUp.trim() || '待明确责任人与时点'),
    '人工确认边界：' + play.boundary,
    '口径：基于人工填写，未自动读取实时告警或工单；本机草稿不构成交接签收。',
  ].join('\n')
}
