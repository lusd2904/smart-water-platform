// 厂区总图自动布局：工艺单元（/plants/:id/units 顺序与名称）→ 模型 type → 列式总图（水线自西向东 +X，污泥/除臭在北侧后排，办公在南侧前排）
// 纯函数，不依赖 three；footprint 可由真实模型包围盒覆盖（world.js 构建后回填再排布）

// 单元名称 → 模型 type（顺序敏感：先判断更具体的名称）
export function unitType(u) {
  const n = (u.name || '').toUpperCase()
  if (n.includes('除臭')) return { type: 'deodor' }
  if (n.includes('污泥') || n.includes('脱水')) return { type: 'sludge_dewater' }
  if (n.includes('膜格栅')) return { type: 'membrane_screen' }
  if (n.includes('粗格栅') || n.includes('进水泵')) return { type: 'bar_screen' }
  if (n.includes('细格栅') || n.includes('沉砂')) return { type: 'fine_screen_grit' }
  if (n.includes('初沉')) return { type: 'circular_clarifier', variant: 'primary' }
  if (n.includes('二沉')) return { type: 'circular_clarifier', variant: 'secondary' }
  if (n.includes('MBR') || n.includes('膜池')) return { type: 'mbr_tank' }
  if (n.includes('IFAS') || n.includes('MBBR')) return { type: 'ifas_tank' }
  if (n.includes('AGS') || n.includes('颗粒')) return { type: 'ags_reactor' }
  if (n.includes('AAO') || n.includes('A2O') || n.includes('A²O') || n.includes('生物池')) return { type: 'aao_tank' }
  if (n.includes('高效沉淀') || n.includes('磁混凝') || n.includes('沉淀池')) return { type: 'high_eff_sed' }
  if (n.includes('缓冲') || n.includes('调节')) return { type: 'buffer_tank' }
  if (n.includes('滤池')) return { type: 'deep_bed_filter' }
  if (n.includes('紫外')) return { type: 'uv_channel' }
  if (n.includes('次氯酸') || n.includes('消毒')) return { type: 'hypo_disinfect' }
  // 兜底：按工艺段
  const s = u.stage || ''
  if (s.includes('生物')) return { type: 'aao_tank' }
  if (s.includes('污泥')) return { type: 'sludge_dewater' }
  if (s.includes('消毒')) return { type: 'uv_channel' }
  if (s.includes('深度')) return { type: 'deep_bed_filter' }
  return { type: 'buffer_tank' }
}

// 模型缺省外包络（米，w=X 方向，d=Z 方向）
export const DEFAULT_SIZE = {
  bar_screen: { w: 30, d: 18, h: 9 }, fine_screen_grit: { w: 40, d: 14, h: 6 }, membrane_screen: { w: 16, d: 8, h: 5 },
  deodor: { w: 20, d: 10, h: 15 }, aao_tank: { w: 60, d: 36, h: 7 }, ifas_tank: { w: 56, d: 32, h: 7 }, ags_reactor: { w: 48, d: 30, h: 8 },
  mbr_tank: { w: 36, d: 22, h: 6 }, blower_house: { w: 24, d: 12, h: 8 }, circular_clarifier: { w: 36, d: 36, h: 5 },
  high_eff_sed: { w: 30, d: 16, h: 7 }, buffer_tank: { w: 20, d: 12, h: 5 }, deep_bed_filter: { w: 40, d: 20, h: 7 },
  uv_channel: { w: 18, d: 6, h: 3 }, hypo_disinfect: { w: 22, d: 12, h: 5 }, sludge_dewater: { w: 28, d: 16, h: 10 }, dosing_house: { w: 16, d: 10, h: 7 },
  office: { w: 34, d: 16, h: 16 }, power_room: { w: 16, d: 9, h: 6 },
}
export const TYPE_NAME = {
  bar_screen: '粗格栅及进水泵房', fine_screen_grit: '细格栅及曝气沉砂池', membrane_screen: '膜格栅', deodor: '除臭系统', aao_tank: 'AAO生物池',
  ifas_tank: 'IFAS生物池', ags_reactor: 'AGS反应池', mbr_tank: 'MBR膜池', blower_house: '鼓风机房', circular_clarifier: '沉淀池',
  high_eff_sed: '高效沉淀池', buffer_tank: '缓冲池', deep_bed_filter: '深床滤池', uv_channel: '紫外消毒', hypo_disinfect: '次氯酸钠消毒',
  sludge_dewater: '污泥脱水机房', dosing_house: '加药间', office: '综合楼/中控室', power_room: '配电间',
}

// 视角分区
export const ZONES = { pre: '预处理区', bio: '生物处理区', adv: '深度处理区', sludge: '污泥区' }
function zoneOf(t, variant, stage) {
  if (t === 'sludge_dewater' || t === 'deodor') return 'sludge'
  if (['bar_screen', 'fine_screen_grit', 'membrane_screen'].includes(t)) return 'pre'
  if (t === 'circular_clarifier') return variant === 'primary' ? 'pre' : 'bio'
  if (['aao_tank', 'ifas_tank', 'ags_reactor', 'mbr_tank', 'blower_house'].includes(t)) return 'bio'
  if (stage && stage.includes('预处理')) return 'pre'
  return 'adv'
}
// 列（自西向东的工艺段）
function colOf(t, variant) {
  if (['bar_screen', 'fine_screen_grit', 'membrane_screen'].includes(t)) return 'pre'
  if (t === 'circular_clarifier') return variant === 'primary' ? 'prim' : 'sec'
  if (['aao_tank', 'ifas_tank', 'ags_reactor'].includes(t)) return 'bio'
  if (t === 'mbr_tank') return 'mbr'
  if (['buffer_tank', 'high_eff_sed'].includes(t)) return 'adv'
  if (t === 'deep_bed_filter') return 'filt'
  if (t === 'uv_channel' || t === 'hypo_disinfect') return 'dis'
  return null // 后排/前排
}
const COL_ORDER = ['pre', 'prim', 'bio', 'mbr', 'sec', 'adv', 'filt', 'dis']

// 单元实例数：生物池 2 组，二沉池按规模 2–4 座，初沉池 2 座
function countOf(t, variant, cap) {
  if (['aao_tank', 'ifas_tank', 'ags_reactor', 'mbr_tank'].includes(t)) return 2
  if (t === 'circular_clarifier') return variant === 'primary' ? 2 : cap >= 15 ? 4 : cap >= 9 ? 3 : 2
  return 1
}

// 生成布局计划（未定位）：units = /plants/:id/units
export function makePlan(units, plant) {
  const cap = plant?.capacity || 10
  const list = [...units].sort((a, b) => (a.sort ?? 0) - (b.sort ?? 0))
  const items = []
  list.forEach((u, i) => {
    const { type, variant } = unitType(u)
    const n = countOf(type, variant, cap)
    const name = u.name
    for (let k = 0; k < n; k++) items.push({ key: `u${u.id}-${k}`, unitId: u.id, unit: u, order: i, type, variant, idx: k, count: n,
      name: n > 1 ? `${name} ${k + 1}#` : name, zone: zoneOf(type, variant, u.stage), col: colOf(type, variant), water: colOf(type, variant) != null })
  })
  const has = t => items.some(it => it.type === t)
  // 辅助建筑：鼓风机房（有生物池/MBR 时）、加药间、综合楼/中控室、配电间
  const aux = (type, zone, col, extra = {}) => items.push({ key: 'aux-' + type, unitId: null, type, name: TYPE_NAME[type], zone, col, aux: true, idx: 0, count: 1, ...extra })
  if (['aao_tank', 'ifas_tank', 'ags_reactor', 'mbr_tank'].some(has)) aux('blower_house', 'bio', 'bio')
  aux('dosing_house', 'adv', items.some(it => it.col === 'dis') ? 'dis' : items.some(it => it.col === 'adv') ? 'adv' : 'sec')
  aux('office', null, 'front')
  aux('power_room', null, 'front')
  return items
}

// 排布：footprint(it) → {w,d}，返回 { items(带 x,z), bounds, roads, cols, rows }
export function arrange(items, footprint) {
  const GAP_X = 18, GAP_Z = 10, ROW_GAP = 22
  const fp = it => footprint(it) || DEFAULT_SIZE[it.type] || { w: 20, d: 12 }
  // 1. 主行（水线）列
  const cols = COL_ORDER.map(k => ({ k, items: items.filter(it => it.col === k) })).filter(c => c.items.length)
  for (const c of cols) {
    const main = c.items.filter(it => !it.aux), aux = c.items.filter(it => it.aux)
    const cl = main.filter(it => it.type === 'circular_clarifier')
    let cells = [] // 每个 cell 为一行（z 方向），可放 1–2 个（圆池 2×2）
    if (cl.length >= 3) { for (let i = 0; i < cl.length; i += 2) cells.push(cl.slice(i, i + 2)) }
    else cl.forEach(it => cells.push([it]))
    main.filter(it => it.type !== 'circular_clarifier').forEach(it => cells.push([it]))
    // 保持工艺顺序：按 order 排
    cells.sort((a, b) => (a[0].order - b[0].order) || (a[0].idx - b[0].idx))
    aux.forEach(it => cells.push([it]))
    c.cells = cells
    c.w = Math.max(...cells.map(cell => cell.reduce((s, it) => s + fp(it).w, 0) + (cell.length - 1) * 8))
    c.d = cells.reduce((s, cell) => s + Math.max(...cell.map(it => fp(it).d)), 0) + (cells.length - 1) * GAP_Z
  }
  let x = 0
  for (const c of cols) { c.x0 = x; c.x1 = x + c.w; x = c.x1 + GAP_X }
  const totalW = x - GAP_X, ox = -totalW / 2
  const mainD = Math.max(...cols.map(c => c.d))
  for (const c of cols) {
    c.x0 += ox; c.x1 += ox; const cx = (c.x0 + c.x1) / 2
    let z = -c.d / 2
    for (const cell of c.cells) {
      const cd = Math.max(...cell.map(it => fp(it).d)), cw = cell.reduce((s, it) => s + fp(it).w, 0) + (cell.length - 1) * 8
      let xx = cx - cw / 2
      for (const it of cell) { const f = fp(it); it.x = xx + f.w / 2; it.z = z + cd / 2; it.w = f.w; it.d = f.d; xx += f.w + 8 }
      z += cd + GAP_Z
    }
  }
  const mainZ0 = -mainD / 2, mainZ1 = mainD / 2
  // 2. 后排（北，-Z）：除臭靠预处理列，污泥脱水靠二沉/深度列
  const colCx = k => { const c = cols.find(c => c.k === k); return c ? (c.x0 + c.x1) / 2 : null }
  const back = items.filter(it => it.col == null && (it.type === 'sludge_dewater' || it.type === 'deodor'))
  const backX = it => it.type === 'deodor' ? (colCx('pre') ?? colCx('prim') ?? ox) : (colCx('sec') ?? colCx('mbr') ?? colCx('adv') ?? colCx('bio') ?? 0)
  const backD = Math.max(0, ...back.map(it => fp(it).d))
  const placedBack = []
  back.sort((a, b) => backX(a) - backX(b)).forEach(it => {
    const f = fp(it); let bx = backX(it)
    for (const p of placedBack) if (Math.abs(bx - p.x) < (f.w + p.w) / 2 + 10) bx = p.x + (f.w + p.w) / 2 + 12
    it.x = bx; it.z = mainZ0 - ROW_GAP - backD / 2; it.w = f.w; it.d = f.d; placedBack.push(it)
  })
  // 3. 前排（南，+Z）：综合楼/中控室 + 配电间，靠中部偏西（大门在南侧中部）
  const front = items.filter(it => it.col === 'front')
  const frontD = Math.max(0, ...front.map(it => fp(it).d))
  const bioX = colCx('bio') ?? 0
  let fx = bioX - 30
  front.forEach(it => { const f = fp(it); it.x = fx - f.w / 2; it.z = mainZ1 + ROW_GAP + frontD / 2; it.w = f.w; it.d = f.d; fx = it.x - f.w / 2 - 14 })
  // 4. 外围：围墙内边界
  const all = items.filter(it => it.x != null)
  const minX = Math.min(...all.map(it => it.x - it.w / 2)), maxX = Math.max(...all.map(it => it.x + it.w / 2))
  const minZ = Math.min(...all.map(it => it.z - it.d / 2)), maxZ = Math.max(...all.map(it => it.z + it.d / 2))
  const M = 26
  const bounds = { x0: minX - M, x1: maxX + M + 10, z0: minZ - M, z1: maxZ + M + 6 }
  // 5. 道路：环路 + 列间南北路 + 主行南北两侧东西路
  const R = 7 // 路宽
  const roads = []
  const rr = (x0, z0, x1, z1) => roads.push({ x0, z0, x1, z1 })
  const ringIn = 12
  const rx0 = bounds.x0 + ringIn, rx1 = bounds.x1 - ringIn, rz0 = bounds.z0 + ringIn, rz1 = bounds.z1 - ringIn
  rr(rx0 - R / 2, rz0 - R / 2, rx1 + R / 2, rz0 + R / 2); rr(rx0 - R / 2, rz1 - R / 2, rx1 + R / 2, rz1 + R / 2)
  rr(rx0 - R / 2, rz0 - R / 2, rx0 + R / 2, rz1 + R / 2); rr(rx1 - R / 2, rz0 - R / 2, rx1 + R / 2, rz1 + R / 2)
  const ezN = mainZ0 - ROW_GAP / 2, ezS = mainZ1 + ROW_GAP / 2
  rr(rx0, ezN - R / 2, rx1, ezN + R / 2); rr(rx0, ezS - R / 2, rx1, ezS + R / 2)
  for (let i = 0; i < cols.length - 1; i++) { const gx = (cols[i].x1 + cols[i + 1].x0) / 2; rr(gx - R / 2, ezN, gx + R / 2, ezS) }
  // 大门：南侧围墙，正对前排与主行之间的南北路
  const gate = { x: (front[0]?.x ?? bioX) + 30, z: bounds.z1 }
  rr(gate.x - R / 2, ezS, gate.x + R / 2, bounds.z1 + 30)
  return { items: all, bounds, roads, cols, gate, mainZ0, mainZ1, ezN, ezS, ring: { x0: rx0, x1: rx1, z0: rz0, z1: rz1 }, roadW: R }
}

// 工艺连接：水线（相邻工艺单元依次连接）、污泥线（沉淀/膜池/高效沉淀 → 脱水）、空气线（鼓风机房 → 生物池）、臭气线（预处理/脱水 → 除臭）
export function connections(items) {
  const units = [...new Set(items.filter(it => it.water && !it.aux).map(it => it.unitId))]
    .map(id => items.filter(it => it.unitId === id)).sort((a, b) => a[0].order - b[0].order)
  const out = []
  for (let i = 0; i < units.length - 1; i++) {
    const A = units[i], B = units[i + 1]
    if (A.length === 1) B.forEach((b, j) => out.push({ kind: 'water', a: A[0], b, lane: j - (B.length - 1) / 2 }))
    else if (B.length === 1) A.forEach((a, j) => out.push({ kind: 'water', a, b: B[0], lane: j - (A.length - 1) / 2 }))
    else { const n = Math.max(A.length, B.length); for (let j = 0; j < n; j++) out.push({ kind: 'water', a: A[j % A.length], b: B[j % B.length], lane: 0 }) }
  }
  const sludge = items.find(it => it.type === 'sludge_dewater')
  if (sludge) items.filter(it => (it.type === 'circular_clarifier' || it.type === 'high_eff_sed' || it.type === 'mbr_tank' || it.type === 'ags_reactor') && it.idx === 0)
    .forEach((a, j) => out.push({ kind: 'sludge', a, b: sludge, lane: j }))
  const blower = items.find(it => it.type === 'blower_house')
  if (blower) items.filter(it => ['aao_tank', 'ifas_tank', 'ags_reactor', 'mbr_tank'].includes(it.type)).forEach((b, j) => out.push({ kind: 'air', a: blower, b, lane: j }))
  const deo = items.find(it => it.type === 'deodor')
  if (deo) items.filter(it => ['bar_screen', 'fine_screen_grit', 'sludge_dewater'].includes(it.type)).forEach((a, j) => out.push({ kind: 'odor', a, b: deo, lane: j }))
  const dosing = items.find(it => it.type === 'dosing_house')
  if (dosing) items.filter(it => ['high_eff_sed', 'deep_bed_filter', 'hypo_disinfect'].includes(it.type) || (it.type === 'aao_tank' && it.idx === 0) || (it.type === 'ifas_tank' && it.idx === 0))
    .slice(0, 3).forEach((b, j) => out.push({ kind: 'chem', a: dosing, b, lane: j }))
  return out
}
