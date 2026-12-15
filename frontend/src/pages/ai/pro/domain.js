// 专业场景与实体路由口径；不把前端上下文当作已核验的资产或拓扑。
export const DOMAINS = {
  supply: { name: '供水厂网', route: '/supply/leak', questions: ['疑似供水爆管，如何结合压力突降和流量突增交叉核查？', 'DMA MNF 异常，如何排除夜间合法用水与流量计漂移？', '末梢压力不足，如何核查泵组、阀门与高峰用水？'] },
  drainage: { name: '排水厂网', route: '/drainage/outfall', questions: ['排口晴天溢流，如何排查错混接、泵站故障与管网淤堵？', '外江顶托，如何联查河道水位、拍门和泵闸工况？', '积水尺持续上升，如何研判上游来水与泵站抽排能力？'] },
  wwtp: { name: '污水处理', route: '/wwtp/production', questions: ['污水厂进水 COD 冲击，如何结合上游排水户、调蓄池和化验结果溯源？', '出水总氮逼近限值，如何核查碳源、DO 和内回流？', '吨水电药耗升高，如何区分水质负荷变化与设备效率下降？'] },
  hydro: { name: '河湖水利', route: '/hydro/levee', questions: ['河湖四乱与水面漂浮物事件，如何复核位置并组织巡查？', '外江水位升高，如何联查堤防与排口顶托风险？'] },
}

const TYPES = {
  supply: ['supply', 'supplywater', 'watersupply', 'water', 'dma', 'supplydma', 'supplypipe', 'pipe', 'pipeline', 'waterplant', 'supplyplant', 'secondary', '供水', '供水厂网', '管段'],
  drainage: ['drainage', 'drain', 'outfall', 'outlet', 'pump', 'pumpstation', 'drainagepump', 'drainagepipe', 'flood', '排水', '排口', '泵站'],
  wwtp: ['wwtp', 'sewage', 'sewageplant', 'wwtpplant', 'plant', '污水', '污水厂'],
  hydro: ['hydro', 'river', 'levee', 'reservoir', '河湖', '河道', '堤防'],
}
const COCKPITS = new Set([
  '/cockpit/overview', '/cockpit/region', '/cockpit/city-twin', '/cockpit/benchmark', '/cockpit/business', '/cockpit/project', '/cockpit/safety',
  '/supply/overview', '/supply/source', '/supply/raw', '/supply/leak', '/supply/secondary', '/supply/quality', '/supply/dispatch', '/supply/rural-supply',
  '/drainage/twin', '/drainage/network', '/drainage/pump', '/drainage/outfall', '/drainage/rural', '/drainage/flood', '/drainage/dispatch',
  '/wwtp/twin', '/wwtp/production', '/wwtp/quality', '/wwtp/sludge', '/wwtp/equipment', '/wwtp/control', '/wwtp/safety',
  '/hydro/rain', '/hydro/reservoir', '/hydro/levee', '/hydro/flood', '/hydro/project', '/rural/overview',
])
const WORK_PAGES = new Set(['/biz/work/home', '/biz/work/alarms', '/biz/work/board', '/biz/work/messages'])

export function safeSource(value = '') {
  if (!value.startsWith('/') || value.startsWith('//') || /[\\\u0000-\u001f]/.test(value)) return ''
  try {
    const url = new URL(value, 'https://water.invalid')
    return url.origin === 'https://water.invalid' && (COCKPITS.has(url.pathname) || WORK_PAGES.has(url.pathname))
      ? url.pathname + url.search + url.hash : ''
  } catch { return '' }
}

export function readContext(search = '') {
  const q = new URLSearchParams(search)
  const entityType = (q.get('entityType') || '').trim().slice(0, 64)
  const entityId = (q.get('entityId') || '').trim().slice(0, 128)
  const sector = (q.get('sector') || '').trim().slice(0, 64)
  const prompt = (q.get('prompt') || '').trim().slice(0, 1000)
  const type = entityType.toLowerCase().replace(/[-_\s]/g, '')
  const from = safeSource(q.get('from') || '')
  const typedDomain = Object.keys(TYPES).find(k => TYPES[k].includes(type))
  const sectorType = sector.toLowerCase().replace(/[-_\s]/g, '')
  const sectorDomain = Object.keys(TYPES).find(k => TYPES[k].includes(sectorType)) || (Object.hasOwn(DOMAINS, sectorType) ? sectorType : '')
  const domain = typedDomain || sectorDomain || Object.keys(DOMAINS).find(k => from.startsWith('/' + k + '/')) || ''
  return { entityType, entityId, sector, prompt, from, domain, knownType: !!(typedDomain || sectorDomain),
    hasEntity: !!entityType || !!entityId, completeEntity: !!entityType && !!entityId,
    hasInput: !!entityType || !!entityId || !!q.get('from') || !!sector }
}

export function contextParams(context, extra = {}) {
  return { entityType: context.entityType || undefined, entityId: context.entityId || undefined, ...extra }
}

export function contextualQuestion(question, context, plants = []) {
  if (!context.hasEntity) return question
  const plant = context.domain === 'wwtp' && context.knownType
    ? plants.find(p => String(p.id) === context.entityId) : null
  return '【待核验实体上下文：' + (context.entityType || '实体') + (context.entityId ? ' / ' + context.entityId : '') +
    (plant ? ' / ' + plant.name : '') + (context.from ? '；来源 ' + context.from : '') + '】' + question
}

export function alarmDomain(alarm = {}, context = {}) {
  const text = [alarm.title, alarm.content, alarm.category].join(' ')
  if (/爆管|MNF|DMA|供水|漏损|末梢压力/i.test(text)) return 'supply'
  if (/溢流|顶托|排口|积水|内涝|泵站|淤堵/.test(text)) return 'drainage'
  if (/河湖|堤防|河道|四乱/.test(text)) return 'hydro'
  if (/COD|总氮|总磷|氨氮|污水|曝气|污泥|生物池|鼓风机|碳源/i.test(text) || alarm.plantId) return 'wwtp'
  return context.domain || ''
}

export const VISION_SCENES = [
  { key: 'river', name: '河湖“四乱”与水面漂浮物', note: '占用岸线 / 水面漂浮物', route: '/hydro/levee' },
  { key: 'flood', name: '城市内涝积水尺', note: '积水深度 / 涨水趋势', route: '/drainage/flood' },
  { key: 'safety', name: '厂区安全着装与有限空间电子围栏', note: '安全帽 / 安全着装 / 越界', route: '/wwtp/safety' },
  { key: 'meter', name: '仪表与液位读取', note: '表盘 OCR / 液位尺读数', route: '/biz/work/alarms' },
]

export function visionScene(event = {}) {
  const text = [event.algo, event.algoName, event.cameraName, event.location, event.scene].join(' ')
  if (/helmet|intrusion|fire|ppe|safety|confined|安全帽|着装|有限空间|电子围栏|烟火/i.test(text)) return 'safety'
  if (/meter|gauge|ocr|liquid.?level|water.?level.?read|仪表|表盘|液位读取/i.test(text)) return 'meter'
  if (/flood|waterlogging|积水|内涝|积水尺/i.test(text)) return 'flood'
  if (/河湖|河道|岸线|四乱|river|river.?float|illegal.?dump/i.test(text)) return 'river'
  // 现有厂区浮泥算法不冒充河湖漂浮物；排口溢流也不冒充城市积水尺。
  return 'other'
}

export function visionAlarmParams(event = {}) {
  return { id: event.alarmId > 0 ? event.alarmId : undefined, visionEventId: event.id,
    cameraId: event.cameraId, plantId: event.plantId, source: 'video', status: 'all' }
}

const numberOrNull = value => value !== '' && value != null && Number.isFinite(Number(value)) ? Number(value) : null
export function compareScenario(base, plan) {
  const flow = numberOrNull(base.flow), pressure = numberOrNull(base.pressure)
  const energy = numberOrNull(base.energy), chemical = numberOrNull(base.chemical)
  const limit = numberOrNull(base.limit), effluent = numberOrNull(base.effluent)
  return {
    peakCut: flow == null ? null : flow * plan.cut / 100,
    pressure: pressure == null ? null : pressure + plan.pressure,
    energy: energy == null ? null : energy * (1 + plan.energy / 100),
    chemical: chemical == null ? null : chemical * (1 + plan.chemical / 100),
    // 无工艺模型时不虚构预案对出水浓度的改善。
    margin: limit == null || effluent == null ? null : limit - effluent,
  }
}
