// 厂站网调度取数归一化。字段名以后端为准，这里只做别名归并。
// 缺字段保持 null，页面显示「暂无」；不补业务数值。
// 剩余能力：仅当接口没给 remain、但同时给了设计规模和负荷率时，按 capacity×(100−load)/100 折算，并打上 derived。

export const NA = '暂无'
export const PLANT_PALETTE = ['#3ff2ff', '#2ee6a6', '#ffb547', '#b37feb', '#60a5fa', '#fb923c', '#f472b6', '#a3e635']

export const num = v => {
  if (v == null || v === '' || typeof v === 'boolean') return null
  const n = typeof v === 'number' ? v : Number(v)
  return Number.isFinite(n) ? n : null
}
export const sid = v => (v == null || v === '' ? '' : String(v))
export const pick = (obj, keys) => {
  if (!obj || typeof obj !== 'object') return undefined
  for (const k of keys) {
    const v = obj[k]
    if (v != null && v !== '') return v
  }
  return undefined
}
const arr = v => (Array.isArray(v) ? v : [])
const text = v => (v == null ? '' : String(v))

export const isDemoNote = note => /估算|演示|简化|非考核|口径/.test(note || '')

export function plantColorOf(id, index = 0) {
  const n = num(id)
  const i = n == null ? index : Math.abs(Math.trunc(n))
  return PLANT_PALETTE[i % PLANT_PALETTE.length]
}

// 颜色按余量：负荷越高余量越少
export const loadColor = load => {
  if (load == null) return '#8aa4be'
  if (load >= 100) return '#ff4d4f'
  if (load >= 90) return '#ff8a3d'
  if (load >= 75) return '#ffc53d'
  return '#2ee6a6'
}
// 距警戒（m）：≤0 已到或超过警戒
export const gapColor = gap => {
  if (gap == null) return '#8aa4be'
  if (gap <= 0) return '#ff4d4f'
  if (gap <= 0.3) return '#ff8a3d'
  if (gap <= 0.8) return '#ffc53d'
  return '#2ee6a6'
}

export const TYPE_NAME = {
  plant: '污水厂', wwtp: '污水厂', factory: '污水厂',
  pump: '泵站', sewage: '泵站', rain: '泵站', integrated: '泵站',
  storage: '调蓄池', tank: '调蓄池',
  cso: '溢流口', outfall: '排口',
  zone: '片区',
}

const MODE_ORDER = [
  ['eco', '经济恒液位', ['eco', 'economic', 'level', 'constlevel', '经济恒液位', '经济']],
  ['storm', '暴雨全负荷', ['storm', 'full', 'rainstorm', '暴雨全负荷', '暴雨']],
  ['joint', '联调', ['joint', 'coord', 'coordinate', 'linked', '联调']],
  ['preset', '断网预置', ['preset', 'offline', 'disconnect', 'island', '断网预置', '断网']],
  ['local', '本地', ['local', '本地']],
]

function modeCount(v) {
  if (v == null) return null
  if (typeof v === 'object') return num(v.n ?? v.count ?? v.value ?? v.v)
  return num(v)
}
function normalizeModes(raw) {
  const blank = () => MODE_ORDER.map(([k, name]) => ({ k, name, n: null }))
  // 后端给 {note,total,items[{key,name,n}]}
  if (raw && typeof raw === 'object' && !Array.isArray(raw) && Array.isArray(raw.items)) raw = raw.items
  if (raw == null) return blank()
  const entries = Array.isArray(raw)
    ? raw.map(x => [text(x.k ?? x.mode ?? x.key ?? x.name), x])
    : typeof raw === 'object' ? Object.entries(raw) : []
  const hit = aliases => entries.find(([ek]) => aliases.includes(ek) || aliases.includes(ek.toLowerCase()))
  const mapped = MODE_ORDER.map(([k, name, aliases]) => {
    const h = hit(aliases)
    return { k, name, n: h ? modeCount(h[1]) : null }
  })
  if (mapped.every(m => m.n == null) && entries.length) {
    return entries.map(([k, v], i) => ({ k: k || String(i), name: k || NA, n: modeCount(v) }))
  }
  return mapped
}

function forebayGap(p) {
  const g = num(pick(p, ['gap', 'toWarn', 'toAlarm', 'margin', 'headroom', 'distance']))
  if (g != null) return g
  const level = num(pick(p, ['level', 'wetWell', 'forebay', 'pool']))
  const warn = num(pick(p, ['warn', 'alert', 'alarm', 'warning', 'warnLevel', 'alarmLevel', 'limit']))
  if (level != null && warn != null) return warn - level
  return null
}

function flagOverflow(p) {
  const v = pick(p, ['overflowing', 'overflow', 'spilling', 'spill', 'csoOn', 'active'])
  if (v === true || v === 1 || v === '1' || v === 'true' || v === 'overflow' || v === 'spilling') return true
  if (v === false || v === 0 || v === '0' || v === 'false' || v === 'normal') return false
  return null
}

function normalizePlant(p) {
  const load = num(pick(p, ['load', 'loadRate', 'rate']))
  const capacity = num(pick(p, ['capacity', 'cap', 'design']))
  let remain = num(pick(p, ['remain', 'remainCap', 'spare', 'left', 'surplus']))
  let remainDerived = false
  if (remain == null && capacity != null && load != null) {
    remain = capacity * Math.max(0, 100 - load) / 100
    remainDerived = true
  }
  const id = pick(p, ['id', 'plantId'])
  return {
    id, name: text(pick(p, ['name', 'plantName'])), short: text(pick(p, ['short', 'shortName']) || pick(p, ['name']) || ''),
    lng: num(pick(p, ['lng', 'lon', 'longitude'])), lat: num(pick(p, ['lat', 'latitude'])),
    load, capacity, remain, remainDerived, remainUnit: text(pick(p, ['remainUnit']) || '万m³/d'),
    inflow: num(pick(p, ['inflow', 'in'])),
    source: text(p.source || ''), quality: text(p.quality || ''), dataTs: p.dataTs || null,
  }
}

function normalizeTriggers(s) {
  const raw = pick(s, ['triggers', 'constraints', 'hits'])
  return arr(raw).map(t => {
    if (t == null || typeof t !== 'object') return { name: '约束', value: t, limit: null, unit: '' }
    return {
      name: text(pick(t, ['name', 'k', 'key', 'label']) || '约束'),
      value: pick(t, ['value', 'v', 'actual']) ?? null,
      limit: pick(t, ['limit', 'threshold', 'max', 'constraint']) ?? null,
      unit: text(pick(t, ['unit']) || ''),
      source: text(t.source || ''), quality: text(t.quality || ''), status: text(t.status || ''), dataTs: t.dataTs || null,
    }
  })
}

function normalizeSuggestion(s, i) {
  const targets = arr(pick(s, ['targets', 'orders', 'commands'])).map(t => ({
    type: text(pick(t, ['type', 'targetType']) || 'pump'),
    id: pick(t, ['id', 'targetId']),
    name: text(pick(t, ['name', 'targetName']) || ''),
    command: text(pick(t, ['command', 'cmd', 'action']) || ''),
  })).filter(t => t.id != null && t.command)
  return {
    id: pick(s, ['id']) ?? i,
    plantId: pick(s, ['plantId', 'plant']),
    kind: text(pick(s, ['kind', 'type']) || ''),
    level: text(pick(s, ['level']) || ''),
    conclusion: text(pick(s, ['conclusion', 'title', 'text']) || ''),
    evidence: text(pick(s, ['evidence', 'basis']) || ''),
    action: text(pick(s, ['action', 'advice']) || ''),
    model: text(pick(s, ['model']) || ''),
    confidence: num(pick(s, ['confidence', 'conf'])),
    triggers: normalizeTriggers(s),
    conditions: arr(s.conditions).map(x => ({ ...x, name: text(x.name || x.key || ''), value: num(x.value), source: text(x.source || ''), quality: text(x.quality || ''), status: text(x.status || '') })),
    source: text(s.source || ''), quality: text(s.quality || ''),
    targets,
    actions: arr(pick(s, ['actions', 'simActions'])).map(a => ({
      targetType: text(pick(a, ['targetType', 'type']) || ''),
      targetId: num(pick(a, ['targetId', 'id'])),
      action: text(pick(a, ['action']) || ''),
      params: a && a.params && typeof a.params === 'object' ? a.params : {},
    })).filter(a => a.targetType && a.targetId != null && a.action),
    caliber: text(pick(s, ['caliber']) || ''),
  }
}

function normalizeForebay(p) {
  return {
    id: pick(p, ['id', 'pumpId', 'stationId']),
    name: text(pick(p, ['name', 'station', 'pump']) || ''),
    plantId: pick(p, ['plantId', 'plant']),
    plantName: text(pick(p, ['plantName', 'plantShort', 'short']) || ''),
    lng: num(pick(p, ['lng', 'lon'])), lat: num(pick(p, ['lat'])),
    level: num(pick(p, ['level', 'wetWell', 'forebay'])),
    warn: num(pick(p, ['warn', 'alert', 'alarm', 'warnLevel', 'alarmLevel', 'limit'])),
    gap: forebayGap(p),
    running: num(pick(p, ['running', 'runCount', 'runningPumps', 'pumpsOn', 'onCount'])),
    source: text(p.source || ''), quality: text(p.quality || ''), dataTs: p.dataTs || null,
    mode: text(p.mode || ''), modeSource: text(p.modeSource || ''), modeQuality: text(p.modeQuality || ''),
    runtimeHours: arr(p.runtimeHours).map(num).filter(v => v != null), runtimeSource: text(p.runtimeSource || ''), runtimeQuality: text(p.runtimeQuality || ''),
  }
}

function storageRateOf(p) {
  const pct = num(pick(p, ['availRate', 'availablePct']))
  if (pct != null) return pct
  const rate = num(pick(p, ['rate', 'availableRate', 'freeRate', 'ratio']))
  if (rate != null) return rate > 1.5 ? rate : rate * 100
  const cap = num(pick(p, ['capacity', 'volumeCap', 'effective', 'effectiveVolume']))
  const avail = num(pick(p, ['available', 'free', 'spare', 'avail']))
  if (cap != null && avail != null && cap > 0) return avail / cap * 100
  const used = num(pick(p, ['volume', 'stored', 'storage']))
  if (cap != null && used != null && cap > 0) return Math.max(0, cap - used) / cap * 100
  return null
}

function normalizeStorage(p) {
  return {
    id: pick(p, ['id']),
    name: text(pick(p, ['name']) || ''),
    plantId: pick(p, ['plantId', 'plant']),
    lng: num(pick(p, ['lng', 'lon'])), lat: num(pick(p, ['lat'])),
    rate: storageRateOf(p),
    volume: num(pick(p, ['volume', 'stored', 'storage'])),
    capacity: num(pick(p, ['capacity', 'volumeCap', 'effective', 'effectiveVolume'])),
    level: num(pick(p, ['level'])),
    source: text(p.source || ''), quality: text(p.quality || ''), curveSource: text(p.curveSource || ''),
    curve: arr(p.curve).map(x => ({ level: num(x.level), volume: num(x.volume) })).filter(x => x.level != null && x.volume != null),
    levelLinked: p.levelLinked === true,
    levelQuality: text(p.levelQuality || ''),
  }
}

function normalizeCso(p) {
  return {
    id: pick(p, ['id']),
    name: text(pick(p, ['name', 'code']) || ''),
    plantId: pick(p, ['plantId', 'plant']),
    lng: num(pick(p, ['lng', 'lon'])), lat: num(pick(p, ['lat'])),
    overflowing: flagOverflow(p),
    river: text(pick(p, ['river']) || ''),
    risk: !!pick(p, ['reason', 'riskReason']),
    reason: text(pick(p, ['reason', 'riskReason']) || ''),
  }
}

function normalizeZone(z) {
  const ring = arr(pick(z, ['ring', 'polygon', 'coordinates']))
  return {
    id: pick(z, ['id', 'zoneId']),
    name: text(pick(z, ['name', 'zone']) || ''),
    plantId: pick(z, ['plantId', 'plant']),
    lng: num(pick(z, ['lng', 'lon'])), lat: num(pick(z, ['lat'])),
    areaKm2: num(pick(z, ['areaKm2', 'area'])),
    ring: ring.length > 2 && Array.isArray(ring[0]) ? ring : null,
  }
}

// rain.recent 是逐时面雨量，最后一个点即最近 1 h
const lastRainV = list => {
  const a = arr(list)
  if (!a.length) return null
  const p = a[a.length - 1]
  return num(p && typeof p === 'object' ? (p.v ?? p.value) : p)
}

function normalizeRain(d) {
  const rain = pick(d, ['rain', 'rainfall'])
  const obj = rain && typeof rain === 'object' && !Array.isArray(rain) ? rain : {}
  const fromNum = typeof rain === 'number' || typeof rain === 'string' ? num(rain) : null
  const points = arr(pick(d, ['rainPoints', 'rainStations']) || pick(obj, ['stations', 'points', 'list'])).map(p => ({
    name: text(pick(p, ['name', 'code']) || ''),
    lng: num(pick(p, ['lng', 'lon'])), lat: num(pick(p, ['lat'])),
    w6: num(pick(p, ['w6', 'future6h', 'forecast6h', 'h6', 'next6h', 'forecast'])),
    w1: num(pick(p, ['w1', 'past1h', 'obs1h', 'h1', 'last1h', 'obs', 'actual'])),
  })).filter(p => p.lng != null && p.lat != null)
  return {
    rain6h: num(pick(d, ['rain6h', 'future6h', 'forecast6h'])) ?? num(pick(obj, ['future6h', 'forecast6h', 'h6', 'next6h', 'mm6h'])) ?? fromNum,
    rain1h: num(pick(d, ['rain1h', 'past1h', 'obs1h'])) ?? num(pick(obj, ['past1h', 'obs1h', 'h1', 'last1h'])) ?? lastRainV(obj.recent),
    points,
  }
}

function aggregateStorageRate(list, explicit) {
  if (explicit != null) return explicit > 1.5 ? explicit : explicit <= 1 ? explicit * 100 : explicit
  const rated = list.filter(s => s.rate != null)
  if (!rated.length) return null
  const capSum = rated.reduce((a, s) => a + (s.capacity || 0), 0)
  if (capSum > 0 && rated.every(s => s.capacity != null)) return rated.reduce((a, s) => a + s.rate * s.capacity, 0) / capSum
  return rated.reduce((a, s) => a + s.rate, 0) / rated.length
}

export function normalizeOverview(raw) {
  const d = raw && typeof raw === 'object' ? raw : {}
  const plants = arr(pick(d, ['plants', 'plantLoads', 'loads'])).map(normalizePlant)
  const forebays = arr(pick(d, ['forebays', 'levelTop', 'forebayTop', 'wetWells', 'pools'])).map(normalizeForebay)
  const storageRaw = pick(d, ['storages', 'storage', 'tanks'])
  const storageObj = storageRaw && typeof storageRaw === 'object' && !Array.isArray(storageRaw) ? storageRaw : null
  const storages = arr(storageObj ? storageObj.items : storageRaw).map(normalizeStorage)
  const csoRaw = pick(d, ['csos', 'cso', 'overflows'])
  const csoObj = csoRaw && typeof csoRaw === 'object' && !Array.isArray(csoRaw) ? csoRaw : null
  const csos = arr(csoObj ? csoObj.items : csoRaw).map(normalizeCso)
  const pumps = arr(pick(d, ['pumps', 'stations', 'pumpStations'])).map(p => ({ ...normalizeForebay(p), kind: text(pick(p, ['kind', 'type']) || '') }))
  const rain = normalizeRain(d)
  const river = pick(d, ['riverLevel', 'river']) || {}
  const riverObj = river && typeof river === 'object' ? river : {}
  const csoRisk = num(pick(d, ['csoRisk', 'csoRiskCount', 'overflowRisk', 'overflowRiskCount'])) ?? num(csoObj?.risk)
  const csoKnown = csos.filter(c => c.overflowing != null)
  return {
    note: text(pick(d, ['note', 'notes']) || ''),
    plants, forebays, storages, pumps, csos,
    zones: arr(pick(d, ['zones'])).map(normalizeZone),
    suggestions: arr(pick(d, ['suggestions', 'drafts', 'advice'])).map(normalizeSuggestion),
    modes: normalizeModes(pick(d, ['modes', 'pumpModes', 'runModes', 'modeDist'])),
    modeSource: text(d.modes?.source || ''), modeQuality: text(d.modes?.quality || ''),
    modeStations: arr(d.modes?.stations).map(s => ({ id: s.id, name: text(s.name || ''), mode: text(s.mode || ''), source: text(s.source || ''), quality: text(s.quality || ''), runtimeHours: arr(s.runtimeHours).map(num).filter(v => v != null), runtimeSource: text(s.runtimeSource || ''), runtimeQuality: text(s.runtimeQuality || '') })),
    constraintCheck: arr(d.constraintCheck).map(c => ({ plantId: c.plantId, plantName: text(c.plantName || ''), qualified: c.qualified === true, quality: text(c.quality || ''), items: arr(c.items).map(x => ({ ...x, value: num(x.value), source: text(x.source || ''), quality: text(x.quality || ''), status: text(x.status || '') })) })),
    storageInfo: storageObj ? { source: text(storageObj.source || ''), quality: text(storageObj.quality || ''), levelCoverage: storageObj.levelCoverage || null } : null,
    riverCoverage: d.riverCoverage || null,
    storageRate: storageObj && storageObj.availRate != null
      ? (num(storageObj.count) ? num(storageObj.availRate) : null)
      : storageObj ? (num(storageObj.count) ? num(storageObj.availRate) : null)
      : aggregateStorageRate(storages, num(pick(d, ['storageRate', 'storageAvail', 'storageAvailableRate']))),
    rain6h: rain.rain6h, rain1h: rain.rain1h, rainPoints: rain.points,
    csoRisk: csoRisk != null ? csoRisk : (csoKnown.length ? csoKnown.filter(c => c.overflowing).length : null),
    riverLevel: {
      available: riverObj.available === true,
      note: text(riverObj.note || ''),
      value: num(pick(riverObj, ['value', 'level'])),
      limit: num(pick(riverObj, ['limit', 'stopDrainLevelM'])),
      margin: num(pick(riverObj, ['margin', 'marginM'])),
      river: text(pick(riverObj, ['river']) || ''),
      caliber: text(riverObj.caliber || ''),
      backed: riverObj.backed === true,
      levee: text(pick(riverObj, ['levee', 'leveeName']) || ''),
      station: text(riverObj.station || ''),
    },
    inflow72: normalizeInflow(pick(d, ['inflow72', 'inflowForecast', 'forecast72'])),
  }
}

const NODE_TYPE = t => {
  const s = text(t).toLowerCase()
  if (/plant|wwtp|factory|污水厂/.test(s)) return 'plant'
  if (/storage|tank|调蓄/.test(s)) return 'storage'
  if (/cso|溢流/.test(s)) return 'cso'
  if (/outfall|排口/.test(s)) return 'outfall'
  if (/zone|片区/.test(s)) return 'zone'
  if (/pump|泵站|sewage|integrated/.test(s)) return 'pump'
  return s || 'node'
}

function normalizeNode(n) {
  return {
    id: sid(pick(n, ['id'])),
    rawId: pick(n, ['rawId', 'targetId', 'refId']) ?? null,
    type: NODE_TYPE(pick(n, ['type', 'kind'])),
    name: text(pick(n, ['name', 'short', 'shortName']) || ''),
    lng: num(pick(n, ['lng', 'lon', 'longitude'])),
    lat: num(pick(n, ['lat', 'latitude'])),
    plantId: pick(n, ['plantId', 'plant']) ?? null,
  }
}

const ARROW_RE = /transfer|divert|suggest|dispatch|arrow|调水|分流/
export function edgeRole(kind) {
  return ARROW_RE.test(text(kind).toLowerCase()) ? 'arrow' : 'link'
}

function normalizeEdge(e) {
  const from = sid(pick(e, ['from', 'sourceId', 'a', 'start']))
  const to = sid(pick(e, ['to', 'target', 'targetId', 'b', 'end']))
  // 约定 edges[].source 是台账来源。旧图的 source 若是节点 id，上面的 from 已经取不到，再退回 source。
  const fromId = from || (typeof e.source === 'string' || typeof e.source === 'number' ? sid(e.source) : '')
  return {
    from: fromId,
    to,
    kind: text(pick(e, ['kind', 'type']) || ''),
    source: text(pick(e, ['ledger', 'origin', 'sourceNote', 'ref']) || (typeof e.source === 'string' && from ? e.source : '')),
    quality: text(e.quality || ''), verified: e.verified === true,
    coords: arr(e.coords).map(p => [num(p?.[0]), num(p?.[1])]).filter(p => p[0] != null && p[1] != null),
    role: edgeRole(pick(e, ['kind', 'type'])),
  }
}

function normalizeUnlinked(raw) {
  return arr(raw).map(x => {
    if (x == null || typeof x !== 'object') return { name: text(x) || NA, type: '', reason: '' }
    return { name: text(pick(x, ['name', 'code', 'id']) || NA), type: text(pick(x, ['type', 'kind']) || ''), reason: text(pick(x, ['reason', 'note', 'why']) || '') }
  })
}

export function normalizeTopology(raw) {
  const d = raw && typeof raw === 'object' ? raw : {}
  return {
    note: text(pick(d, ['note', 'notes']) || ''),
    nodes: arr(d.nodes).map(normalizeNode).filter(n => n.id),
    edges: arr(pick(d, ['edges', 'links'])).map(normalizeEdge).filter(e => e.from && e.to),
    unlinked: normalizeUnlinked(d.unlinked),
    interplant: d.interplant && typeof d.interplant === 'object' ? { available: d.interplant.available === true, count: num(d.interplant.count) ?? 0, note: text(d.interplant.note || '') } : { available: false, count: 0, note: '' },
  }
}

function normalizeProfile(raw, valueKeys) {
  return arr(raw).map(p => ({
    name: text(pick(p, ['name', 'station', 'label', 'node']) || ''),
    km: num(pick(p, ['km', 'x', 'chain', 'dist'])),
    flux: num(pick(p, valueKeys)),
  })).filter(p => p.name || p.flux != null)
}

export function normalizeInflow(raw) {
  if (!raw) return []
  if (Array.isArray(raw)) {
    return raw.map(p => ({
      ts: pick(p, ['ts', 't', 'time']) ?? null,
      forecast: num(pick(p, ['forecast', 'pred', 'predict', 'plan'])),
      actual: num(pick(p, ['actual', 'real', 'value', 'v'])),
      plant: text(pick(p, ['plant', 'plantName', 'name']) || ''),
    })).filter(p => p.ts && (p.forecast != null || p.actual != null))
  }
  if (typeof raw === 'object') {
    if (Array.isArray(raw.series) || Array.isArray(raw.points)) return normalizeInflow(raw.series || raw.points)
    if (Array.isArray(raw.plants)) {
      return raw.plants.flatMap(p => normalizeInflow(p.series || p.points || p.data).map(x => ({ ...x, plant: x.plant || text(p.short || p.shortName || p.name || '') })))
    }
  }
  return []
}

export const INFLOW_TOTAL = '合计'
const INFLOW_HOUR = 60 * 60 * 1000

export function inflowPlantNames(rows) {
  const names = []
  arr(rows).forEach(r => {
    const n = text(r && r.plant)
    if (n && !names.includes(n)) names.push(n)
  })
  return names
}

function inflowHour(ts) {
  const d = new Date(ts)
  if (Number.isNaN(d.getTime())) return null
  d.setMinutes(0, 0, 0)
  return d.getTime()
}

function round2(v) { return Math.round(v * 100) / 100 }

// 实测 / 外推各自按整点铺开。中间缺的小时填 null，调用方不要把 null 连成线，也不要用邻近值填上。
// 合计只在该小时每个厂都有数时相加；少了厂就当缺测，避免把残缺和画成全厂水量。
export function inflowLines(rows, plant) {
  const list = arr(rows)
  const names = inflowPlantNames(list)
  const total = !plant || plant === INFLOW_TOTAL
  const want = total ? names : [plant]
  const buckets = { actual: new Map(), forecast: new Map() }
  list.forEach(r => {
    const name = text(r && r.plant) || ''
    if (want.length && !want.includes(name)) return
    const h = inflowHour(r.ts)
    if (h == null) return
    ;['actual', 'forecast'].forEach(k => {
      const v = num(r[k])
      if (v == null) return
      const m = buckets[k]
      let cell = m.get(h)
      if (!cell) {
        cell = new Map()
        m.set(h, cell)
      }
      if (!cell.has(name)) cell.set(name, v)
    })
  })
  const need = total ? Math.max(names.length, 1) : 1
  const dense = m => {
    const hours = [...m.keys()].sort((a, b) => a - b)
    if (!hours.length) return []
    const out = []
    for (let t = hours[0]; t <= hours[hours.length - 1]; t += INFLOW_HOUR) {
      const cell = m.get(t)
      const full = cell && cell.size >= need && need > 0
      let sum = 0
      if (full) cell.forEach(v => { sum += v })
      out.push([t, full ? round2(sum) : null])
    }
    return out
  }
  return { actual: dense(buckets.actual), forecast: dense(buckets.forecast) }
}

function normalizeSankey(d) {
  const sk = d.sankey && typeof d.sankey === 'object' ? d.sankey : d
  // 节点名去重（同名加 #n）；link 的 source/target 是节点 id 时换成对应名称
  const seen = new Map()
  const idName = new Map()
  const nodes = arr(sk.nodes).map((n, i) => {
    const base = text(typeof n === 'string' ? n : pick(n, ['name', 'id']) || ('节点' + (i + 1)))
    const c = (seen.get(base) || 0) + 1
    seen.set(base, c)
    const name = c > 1 ? `${base}#${c}` : base
    if (n && typeof n === 'object' && n.id != null) idName.set(sid(n.id), name)
    const obj = n && typeof n === 'object' ? n : null
    return { name, est: !!(obj && obj.est === true), stage: text(obj && obj.stage), value: obj ? num(obj.value) : null, source: text(obj?.source || ''), quality: text(obj?.quality || ''), coverage: obj?.coverage || null }
  })
  const names = new Set(nodes.map(n => n.name))
  const nameOf = v => (typeof v === 'number' ? nodes[v]?.name : idName.get(sid(v)) ?? text(v))
  const links = arr(pick(sk, ['links', 'edges'])).map(l => ({
    source: nameOf(pick(l, ['source', 'from'])),
    target: nameOf(pick(l, ['target', 'to'])),
    value: num(pick(l, ['value', 'flow', 'v'])),
    quality: text(l.quality || ''), origin: text(l.origin || ''),
  })).filter(l => l.source && l.target && l.value != null && l.source !== l.target && names.has(l.source) && names.has(l.target))
  return { nodes: nodes.filter(n => n.name), links }
}

// balance.profile[{stage,label,volume,cod{conc,flux,est},nh3{...}}] → 沿程通量折线
function profileFlux(rows, key) {
  return arr(rows).map(r => {
    const f = r && typeof r[key] === 'object' && r[key] ? r[key] : {}
    const missing = f.quality === 'missing'
    return { name: text(pick(r, ['label', 'stage', 'name']) || ''), km: null, flux: missing ? null : num(f.flux), conc: missing ? null : num(f.conc), est: f.est === true, source: text(f.source || ''), quality: text(f.quality || ''), coverage: f.coverage || null }
  }).filter(p => p.name)
}

export function normalizeBalance(raw) {
  const d = raw && typeof raw === 'object' ? raw : {}
  const sankey = normalizeSankey(d)
  const cl = d.closure
  const closureObj = cl && typeof cl === 'object' ? {
    in: num(cl.in), out: num(cl.out), diff: num(cl.diff), diffRate: num(cl.diffRate),
    note: text(cl.note || ''), caliber: text(cl.caliber || ''), source: text(cl.source || ''), quality: text(cl.quality || ''), coverage: cl.coverage || null,
  } : null
  const codRaw = pick(d, ['cod', 'codProfile', 'codFlux'])
  const nh3Raw = pick(d, ['nh3', 'nh3n', 'ammonia', 'nh3Profile', 'anProfile', 'nh3Flux'])
  const inflowRaw = pick(d, ['inflow72', 'inflow', 'plantInflow', 'forecast72', 'inflowForecast'])
  // plants 结构摊成点列给曲线；note（含「数据截至」）单独留给底栏。
  const inflowNote = inflowRaw && typeof inflowRaw === 'object' && !Array.isArray(inflowRaw) ? text(inflowRaw.note || '') : ''
  return {
    note: text(pick(d, ['note', 'notes']) || ''),
    source: text(d.source || ''), quality: text(d.quality || ''),
    sankey,
    closure: closureObj ? closureObj.diff : num(pick(d, ['closure', 'closureGap', 'balanceGap', 'imbalance', 'residual', 'closeError'])),
    closureObj,
    plants: arr(d.plants).map(p => ({ id: p.id, name: text(p.name || ''), measures: Object.entries(p.measures || {}).map(([key, m]) => ({ key, source: text(m.source || ''), quality: text(m.quality || ''), coverage: m.coverage || null })) })),
    profile: arr(d.profile).map(r => ({ label: text(r.label || r.stage || ''), stage: text(r.stage || ''), volume: num(r.volume), volumeSource: text(r.volumeSource || ''), volumeQuality: text(r.volumeQuality || ''), coverage: r.coverage || null, codQuality: text(r.cod?.quality || ''), codSource: text(r.cod?.source || ''), nh3Quality: text(r.nh3?.quality || ''), nh3Source: text(r.nh3?.source || '') })),
    cod: codRaw != null ? normalizeProfile(codRaw, ['flux', 'value', 'cod', 'v']) : profileFlux(d.profile, 'cod'),
    nh3: nh3Raw != null ? normalizeProfile(nh3Raw, ['flux', 'value', 'nh3', 'nh3n', 'v']) : profileFlux(d.profile, 'nh3'),
    inflow72: normalizeInflow(inflowRaw),
    inflowNote,
  }
}

function normalizeSimSide(s) {
  if (!s || typeof s !== 'object') return null
  return {
    overflowCount: num(pick(s, ['overflowCount', 'overflows', 'csoCount', 'spillCount', 'count'])),
    overflowVolume: num(pick(s, ['overflowVolume', 'spillVolume', 'overflowM3', 'volume'])),
    energy: num(pick(s, ['pumpEnergyKwh', 'energy', 'power', 'kwh', 'pumpEnergy'])),
    plants: arr(pick(s, ['plantPeaks', 'plants', 'peaks', 'peakLoads'])).map(p => ({
      id: pick(p, ['id', 'plantId']),
      name: text(pick(p, ['name', 'short', 'shortName', 'plant']) || ''),
      peak: num(pick(p, ['peakLoadPct', 'peak', 'peakLoad', 'load', 'value'])),
      peakHour: num(pick(p, ['peakHour'])),
    })),
  }
}

export function normalizeSimulate(raw) {
  const d = raw && typeof raw === 'object' ? raw : {}
  const groups = d.groups && typeof d.groups === 'object' ? d.groups : {}
  return {
    note: text(pick(d, ['note', 'notes']) || ''),
    source: text(d.source || ''), quality: text(d.quality || ''), linkCount: num(d.linkCount) ?? 0,
    curveSources: arr(d.curveSources).map(x => ({ poolId: x.poolId, source: text(x.source || ''), quality: text(x.quality || ''), levelSource: text(x.levelSource || ''), levelQuality: text(x.levelQuality || ''), levelLinked: x.levelLinked === true })),
    baseline: normalizeSimSide(pick(d, ['baseline', 'none', 'noDispatch', 'without', 'base']) || groups.none || groups.baseline),
    draft: normalizeSimSide(pick(d, ['draft', 'plan', 'with', 'scheduled']) || groups.draft || groups.plan),
    applied: arr(d.applied).map(a => ({ action: text(a?.action || ''), targetType: text(a?.targetType || ''), targetId: a?.targetId ?? null, detail: text(a?.detail || '') })),
    warnings: arr(d.warnings).map(w => text(w)).filter(Boolean),
  }
}

function normalizeWindow(w) {
  if (!w || typeof w !== 'object') return null
  // 后端外层是 {from,to,series,summary}，均值与溢流在 summary 里
  const s = w.summary && typeof w.summary === 'object' ? { ...w, ...w.summary } : w
  return {
    overflowCount: num(pick(s, ['overflowCount', 'overflows', 'csoCount', 'spillCount'])),
    overflowVolume: num(pick(s, ['overflowVolume', 'spillVolume', 'volume'])),
    energy: num(pick(s, ['energy', 'power', 'kwh', 'pumpEnergy'])),
    compliance: num(pick(s, ['compliance', 'standardRate', 'okRate'])),
    load: num(pick(s, ['load', 'peak', 'peakLoad'])),
    avgLevel: num(pick(s, ['avgLevel'])),
    avgFlow: num(pick(s, ['avgFlow'])),
  }
}

export function normalizeEffect(raw) {
  const d = raw && typeof raw === 'object' ? raw : {}
  const dev = d.deviation && typeof d.deviation === 'object' ? d.deviation : (d.dev && typeof d.dev === 'object' ? d.dev : {})
  return {
    note: text(pick(d, ['note', 'notes']) || ''),
    deviation: {
      text: text(pick(dev, ['text', 'summary', 'note']) || pick(d, ['deviationText']) || ''),
      suggested: num(pick(dev, ['suggested', 'plan', 'command'])),
      actual: num(pick(dev, ['actual', 'real'])),
      delta: num(pick(dev, ['delta', 'diff', 'bias'])),
      items: arr(dev.items || d.deviations).map(x => ({
        name: text(pick(x, ['name', 'target', 'pump']) || ''),
        suggested: text(pick(x, ['suggested', 'plan', 'command']) ?? ''),
        actual: text(pick(x, ['actual', 'real']) ?? ''),
      })),
    },
    before: normalizeWindow(pick(d, ['before', 'pre', 'before6h'])),
    after: normalizeWindow(pick(d, ['after', 'post', 'after6h'])),
  }
}

export function emptyOverview() {
  return normalizeOverview(null)
}
export function emptyTopology() {
  return normalizeTopology(null)
}
export function emptyBalance() {
  return normalizeBalance(null)
}

const sameId = (a, b) => sid(a) !== '' && sid(a) === sid(b)

function centroid(list) {
  const ok = list.filter(p => p.lng != null && p.lat != null)
  if (!ok.length) return null
  return {
    lng: ok.reduce((s, p) => s + p.lng, 0) / ok.length,
    lat: ok.reduce((s, p) => s + p.lat, 0) / ok.length,
  }
}

// 把总览、拓扑、片区、netgeo 收成地图用的一份视图。坐标只取接口里已有的点，厂站无坐标时用其片区质心。
export function joinView(ov, topo, zoneRows, geo) {
  const overview = ov || emptyOverview()
  const topology = topo || emptyTopology()
  const colorOf = id => plantColorOf(id)
  const zoneSrc = overview.zones.some(z => z.lng != null) ? overview.zones : arr(zoneRows).map(normalizeZone)
  const zones = zoneSrc.filter(z => z.lng != null && z.lat != null).map(z => ({ ...z, color: colorOf(z.plantId) }))

  const plants = overview.plants.map(p => {
    let lng = p.lng, lat = p.lat
    if (lng == null || lat == null) {
      const node = topology.nodes.find(n => n.type === 'plant' && (sameId(n.id, p.id) || sameId(n.rawId, p.id) || sameId(n.plantId, p.id)))
      if (node?.lng != null) { lng = node.lng; lat = node.lat }
    }
    if (lng == null || lat == null) {
      const c = centroid(zones.filter(z => sameId(z.plantId, p.id)))
      if (c) { lng = c.lng; lat = c.lat }
    }
    return { ...p, lng, lat, color: loadColor(p.load) }
  })

  const metric = new Map()
  overview.forebays.forEach(f => { if (f.id != null) metric.set(sid(f.id), f) })
  overview.pumps.forEach(f => { if (f.id != null && !metric.has(sid(f.id))) metric.set(sid(f.id), f) })

  const geoPumps = arr(geo?.pumps)
  const geoOuts = arr(geo?.outfalls)
  const pumpSeen = new Set()
  const pumps = []
  const storages = []
  const pushPump = (base, extra = {}) => {
    const id = base.id
    if (id == null || pumpSeen.has(sid(id))) return
    const m = metric.get(sid(id)) || {}
    const kind = text(base.kind || extra.kind || m.kind || '')
    const row = {
      id, name: text(base.name || m.name || ''),
      plantId: base.plantId ?? m.plantId ?? null,
      lng: num(base.lng ?? m.lng), lat: num(base.lat ?? m.lat),
      kind, level: m.level ?? num(base.level),
      gap: m.gap ?? forebayGap(base),
      running: m.running ?? num(pick(base, ['running', 'runCount', 'runningPumps', 'pumpsOn'])),
      warn: m.warn ?? num(pick(base, ['warn', 'alarm', 'warnLevel'])),
    }
    if (row.lng == null || row.lat == null) return
    pumpSeen.add(sid(id))
    if (kind === 'storage') {
      const st = overview.storages.find(s => sameId(s.id, id))
      storages.push({ ...row, rate: st?.rate ?? storageRateOf(base), volume: st?.volume ?? null, capacity: st?.capacity ?? num(base.capacity) })
    } else pumps.push({ ...row, color: gapColor(m.gap ?? forebayGap(base)) })
  }
  geoPumps.forEach(p => pushPump(p))
  overview.storages.forEach(s => pushPump({ ...s, kind: 'storage' }))
  topology.nodes.forEach(n => {
    if (n.type === 'storage') pushPump({ id: n.rawId ?? n.id, name: n.name, plantId: n.plantId, lng: n.lng, lat: n.lat, kind: 'storage' })
    else if (n.type === 'pump') pushPump({ id: n.rawId ?? n.id, name: n.name, plantId: n.plantId, lng: n.lng, lat: n.lat, kind: 'pump' })
  })

  const csoMetric = new Map(overview.csos.map(c => [sid(c.id), c]))
  const csoSeen = new Set()
  const csos = []
  const pushCso = base => {
    const id = base.id
    if (id == null || csoSeen.has(sid(id))) return
    const m = csoMetric.get(sid(id)) || {}
    const lng = num(base.lng ?? m.lng), lat = num(base.lat ?? m.lat)
    if (lng == null || lat == null) return
    csoSeen.add(sid(id))
    csos.push({
      id, name: text(base.name || base.code || m.name || ''),
      plantId: base.plantId ?? m.plantId ?? null, lng, lat,
      overflowing: m.overflowing ?? flagOverflow(base),
      river: text(base.river || m.river || ''),
    })
  }
  geoOuts.filter(o => o.kind === 'cso').forEach(pushCso)
  overview.csos.forEach(pushCso)
  topology.nodes.filter(n => n.type === 'cso').forEach(n => pushCso({ id: n.rawId ?? n.id, name: n.name, plantId: n.plantId, lng: n.lng, lat: n.lat }))

  const nodes = topology.nodes.map(n => {
    if (n.lng != null && n.lat != null) return n
    const pool = n.type === 'plant' ? plants : n.type === 'storage' ? storages : n.type === 'cso' || n.type === 'outfall' ? csos : n.type === 'zone' ? zones : pumps
    const hit = pool.find(x => sameId(x.id, n.rawId) || sameId(x.id, n.id) || (n.type === 'plant' && sameId(x.id, n.plantId)))
    return hit?.lng != null ? { ...n, lng: hit.lng, lat: hit.lat, name: n.name || hit.name || hit.short || '' } : n
  })
  const byId = new Map(nodes.map(n => [n.id, n]))
  const edges = topology.edges.map(e => {
    const a = byId.get(e.from), b = byId.get(e.to)
    const coords = e.coords?.length > 1 ? e.coords : a?.lng != null && b?.lng != null ? [[a.lng, a.lat], [b.lng, b.lat]] : null
    return { ...e, coords }
  })

  return {
    plants, zones, pumps, storages, csos, nodes, edges,
    rainPoints: overview.rainPoints,
    unlinked: topology.unlinked,
  }
}

// 选中厂或泵站后，沿拓扑边走上下游。id 对不上时按类型别名再试一次。
export function traceChain(nodes, edges, sel) {
  const empty = { root: null, nodes: [], edges: [] }
  if (!sel || !nodes?.length) return empty
  const id = sid(sel.id)
  const kind = sel.kind
  const aliases = new Set([id, `${kind}:${id}`, `${kind}-${id}`, kind === 'plant' ? `p${id}` : '', kind === 'pump' ? `s${id}` : ''].filter(Boolean))
  const root = nodes.find(n => aliases.has(n.id) || aliases.has(sid(n.rawId)))
    || nodes.find(n => kind === 'plant' && n.type === 'plant' && (sameId(n.plantId, id) || sameId(n.id, id)))
    || nodes.find(n => n.type === kind && sameId(n.rawId ?? n.id, id))
  if (!root) return empty
  const up = new Map(), down = new Map()
  edges.forEach(e => {
    if (!e.from || !e.to) return
    if (!down.has(e.from)) down.set(e.from, [])
    down.get(e.from).push(e)
    if (!up.has(e.to)) up.set(e.to, [])
    up.get(e.to).push(e)
  })
  const seen = new Set([root.id])
  const kept = []
  const walk = (nid, dir, depth) => {
    if (depth > 24) return
    ;(dir === 'up' ? up : down).get(nid)?.forEach(e => {
      const nxt = dir === 'up' ? e.from : e.to
      kept.push(e)
      if (seen.has(nxt)) return
      seen.add(nxt)
      walk(nxt, dir, depth + 1)
    })
  }
  walk(root.id, 'up', 0)
  walk(root.id, 'down', 0)
  const byId = new Map(nodes.map(n => [n.id, n]))
  return { root, nodes: [...seen].map(k => byId.get(k)).filter(Boolean), edges: kept }
}
