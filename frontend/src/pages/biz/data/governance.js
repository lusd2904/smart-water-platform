// T27-31：本地语义目录与展示适配；不替代运行时许可证/标准限值配置。
export const STANDARDS = ['GB 5749', 'GB 18918', 'CJJ 92']
export const SEMANTICS = [
  { code: 'factory_turbidity', name: '出厂水浊度', aliases: '浑浊度 NTU 饮用水 水质', standard: 'GB 5749', version: 'GB 5749-2022', unit: 'NTU', scope: '生活饮用水 · 出厂水', grain: '检测点 / 采样时刻', formula: '按采样点与检测时刻记录浊度；q=0 才进入有效样本统计。', compare: '与污水出水悬浮物 SS 的 mg/L 口径不同，不能换算后直接比较。', caution: '限值及适用条件须按标准原文与水厂检测方案核对。', path: 'supply', table: 'sup_plant_lab_items' },
  { code: 'factory_chlorine', name: '出厂 / 末梢游离氯', aliases: '余氯 消毒 chlorine CL 饮用水', standard: 'GB 5749', version: 'GB 5749-2022', unit: 'mg/L', scope: '生活饮用水 · 消毒控制', grain: '出厂 / 管网末梢分别统计', formula: '按消毒剂种类、接触时间和采样位置分别判定，不合并出厂与末梢样本。', compare: '同为 mg/L 不代表判定条件相同；污水余氯按排放适用要求另行配置。', caution: '需同时核验消毒剂、接触时间与采样位置。', path: 'supply', table: 'sup_plant_lab_items' },
  { code: 'cod_out', name: '污水出水 COD', aliases: '化学需氧量 达标率 一级A cod 排放', standard: 'GB 18918', version: 'GB 18918-2002（含修改单）', unit: 'mg/L', scope: '城镇污水处理厂 · 出水', grain: '厂站 / 因子 / 日均或瞬时', formula: '按许可证因子匹配日均与瞬时限值；日达标率=达标日数÷应测日数×100%。', compare: '日均、瞬时与适用温度分别核对，不能用日均限值判断所有瞬时点。', caution: '需核验修改单、标准等级、地方要求及许可证生效时间；待许可证核对。', path: 'wwtp', table: 'wwtp_permit_limits' },
  { code: 'nh3_out', name: '污水出水氨氮', aliases: 'NH3-N NH₃-N 氨氮 冬季 水温', standard: 'GB 18918', version: 'GB 18918-2002（含修改单）', unit: 'mg/L', scope: '城镇污水处理厂 · 出水', grain: '厂站 / 采样时段 / 水温', formula: '按日均、瞬时与适用水温匹配有效期内限值，保留原始水温及质量码。', compare: '污水氨氮与饮用水氨指标的使用场景和判定条件独立。', caution: '缺少水温或许可证时不自动判为达标；待许可证核对。', path: 'wwtp', table: 'wwtp_permit_limits' },
  { code: 'leak_rate_rwl', name: '综合漏损率 RWL', aliases: '漏损 水平衡 注册用水 无收益水 DMA', standard: 'CJJ 92', version: 'CJJ 92-2016', unit: '%', scope: '城镇供水管网 · 漏损控制与评定', grain: '供水区域 / 同一统计周期', formula: 'RWL=(供水总量−注册用水量)÷供水总量×100%。', compare: '注册用水含注册免费用水，产销差率不能直接当作综合漏损率。', caution: '供水总量为 0、计量边界或周期不一致时不出数。', path: 'supply', table: 'sup_dma_exts' },
  { code: 'leak_rate_rbl', name: '修正漏损率 RBL', aliases: '漏损率 修正值 压力 管长 抄表 冻土', standard: 'CJJ 92', version: 'CJJ 92-2016', unit: '%', scope: '城镇供水管网 · 分级评定', grain: '供水区域 / 评定周期', formula: 'RBL=综合漏损率 RWL−适用修正值（百分点）。', compare: '修正值按抄表到户、管长、压力、冻土等条件核定，不能直接拿在线率作比较。', caution: '修正依据不全时仅展示 RWL，评定等级待核验。', path: 'supply', table: 'sup_dma_exts' },
]

const canonical = value => String(value || '').toLowerCase().replace(/₃/g, '3').replace(/[\s_-]/g, '').replace(/氨氮/g, 'nh3')
export function searchSemantics(query, standard = '') {
  const words = String(query || '').trim().split(/\s+/).filter(Boolean).map(canonical)
  return SEMANTICS.filter(row => (!standard || row.standard === standard) && words.every(word =>
    canonical([row.code, row.name, row.aliases, row.unit, row.standard, row.version, row.scope, row.formula, row.compare].join(' ')).includes(word)))
}

export const LINEAGE_PATHS = {
  supply: { name: '供水水质 / 漏损', topic: 'sup_plant_lab_items / sup_dma_exts', metric: '出厂水质 · RWL / RBL', rule: '检测记录、注册用水与供水总量需对齐厂站和统计周期；业务主题表还包含化验与计量资料。' },
  wwtp: { name: '污水排放达标', topic: 'wwtp_permit_limits', metric: 'COD / 氨氮 · 出水达标率', rule: '许可证作为限值维度与有效出水样本关联；按日均、瞬时、水温和生效日期匹配。' },
  network: { name: '全网监测质量', topic: 'iot_stats_hour', metric: '在线率 · 到报率 · 有效率', rule: '按组织与自然日汇总应到、实到及 q=0 的点数；零分母不产出 0%。' },
}
export const QUALITY_CODES = ['正常', '缺测', '超量程', '恒值', '突变', '维护', '故障']

// 接口返回百分数（0..100），不猜测 0..1 小数的单位；到报率允许补传导致 >100%。
const number = value => (typeof value === 'number' || (typeof value === 'string' && value.trim() !== '')) && Number.isFinite(Number(value)) && Number(value) >= 0 ? Number(value) : null
const percent = (value, max = 100) => { const n = number(value); return n != null && n <= max ? n : null }
const object = value => value && typeof value === 'object' && !Array.isArray(value) ? value : {}
const SOURCE_LABELS = { measured: '实测', real: '实测', live: '实测', demo: '演示', simulated: '演示', estimated: '推算', mixed: '混合来源', pending: '待接入', none: '待接入' }
export const sourceLabel = value => SOURCE_LABELS[value] || '来源待核验'
export const AUDIT_METRICS = [
  { key: 'connectedRate', name: '管网连通率', formula: '已连通管段 ÷ 纳入拓扑检查管段 ×100%', group: 'network', numerator: 'connected', denominator: 'total' },
  { key: 'onlineRate', name: '在线率', formula: '在线监测点 ÷ 应在线监测点 ×100%', group: 'rates', numerator: 'online', denominator: 'devices' },
  { key: 'arrivalRate', name: '到报率', formula: '去重实到采样点 ÷ 应到采样点 ×100%', group: 'rates', numerator: 'received', denominator: 'expected', max: Infinity },
  { key: 'validRate', name: '有效率', formula: 'q=0 有效采样点 ÷ 实到采样点 ×100%', group: 'rates', numerator: 'valid', denominator: 'received' },
]

export function normalizeAudit(payload) {
  const data = object(payload)
  const metrics = AUDIT_METRICS.map(def => {
    const group = object(data[def.group] || (def.group === 'network' ? data.spatial : data.iot))
    const raw = data.metrics?.[def.key] ?? group[def.key] ?? data[def.key]
    const item = object(raw)
    const numerator = number(item.numerator ?? group[def.numerator])
    const denominator = number(item.denominator ?? group[def.denominator])
    let value = percent(item.value ?? raw, def.max)
    let calculated = false
    if (denominator === 0) value = null
    else if (value == null && numerator != null && denominator > 0) { value = percent(numerator / denominator * 100, def.max); calculated = value != null }
    return { ...def, value, numerator, denominator, source: value == null ? '待接入' : calculated ? '推算' : sourceLabel(item.source ?? group.source ?? data.source), note: typeof item.note === 'string' ? item.note : '' }
  })
  const composition = object(data.provenance || data.dataComposition)
  const kinds = ['measured', 'demo', 'estimated', 'unknown']
  const names = ['实测', '演示', '推算', '来源待核验']
  const total = number(composition.total)
  const counts = kinds.map(key => number(composition[key]))
  const sum = counts.reduce((a, b) => a + (b || 0), 0)
  let shares = kinds.map(key => percent(composition[key + 'Rate'] ?? data[key + 'Rate']))
  let shareBasis = '接口百分数口径'
  if (total > 0 && counts.some(n => n != null) && sum <= total) {
    shares = counts.map(n => n == null ? null : n / total * 100)
    shareBasis = '由来源条数推算 · 共 ' + total.toLocaleString('zh-CN') + ' 条'
  }
  const shareTotal = shares.reduce((a, b) => a + (b || 0), 0)
  if ((total === 0 && counts.some(n => n != null)) || (total != null && sum > total) || shareTotal > 100.001) {
    shares = kinds.map(() => null); shareBasis = '来源统计口径冲突，待核验'
  } else if (shares.some(n => n != null)) {
    shares[3] = (shares[3] || 0) + Math.max(0, 100 - shareTotal)
  }
  return { metrics, shares: kinds.map((key, i) => ({ key, name: names[i], value: shares[i] })), shareBasis,
    scope: typeof data.scope === 'string' ? data.scope : '当前授权组织范围',
    window: typeof data.window === 'string' ? data.window : '统计窗口待接口提供',
    auditedAt: typeof data.auditedAt === 'string' ? data.auditedAt : null }
}

// 共享 http 的拦截器会丢弃 HTTP 错误状态；在解包前仅将 404 显式转为待接入。
export function fetchQualityAudit(client, signal) {
  const transforms = [].concat(client.defaults?.transformResponse || [])
  return client.get('/t27/data/quality-audit', { signal, timeout: 15000,
    validateStatus: status => (status >= 200 && status < 300) || status === 404,
    transformResponse: [...transforms, (body, headers, status) => status === 404 ? { code: 0, data: { auditUnavailable: true } } : body],
  })
}
