import { t29supfValue } from '../t29supf.js'

// Pure engineering calculations. Missing telemetry stays unknown; scenarios are labelled by callers.
export const number = value => value == null || typeof value === 'boolean' || (typeof value === 'string' && value.trim() === '') || !Number.isFinite(Number(value)) ? null : Number(value)
export const clamp = (value, low, high) => Math.min(high, Math.max(low, value))
export const removal = (inlet, outlet) => number(inlet) > 0 && number(outlet) != null ? (1 - outlet / inlet) * 100 : null

// Decode before the common response interceptor strips transport status information.
export const decodePumpQh = (body, headers, status) => status === 404 ? { code: 0, data: { missingQh: true } } : typeof body === 'string' ? JSON.parse(body) : body

export function pumpInput(station, tank, flowOverride, referenceOverride) {
  const measuredFlow = number(station?.flowM3h ?? station?.flow ?? tank?.flowM3h)
  const householdFlow = number(station?.households) > 0 ? station.households * 0.45 / 24 : null
  const q = number(flowOverride) ?? measuredFlow ?? householdFlow
  const outP = number(station?.outP), inP = number(station?.inP)
  const measuredHead = number(station?.headM ?? station?.head ?? tank?.headM)
  const h = measuredHead ?? (outP != null && inP != null ? Math.max(0, outP - inP) * 101.9716 : null)
  const referenceQ = number(referenceOverride) ?? number(station?.ratedFlowM3h ?? tank?.ratedFlowM3h) ?? q
  return { q, h, referenceQ, flowSource: number(flowOverride) != null ? '现场录入流量' : measuredFlow != null ? '泵房流量遥测' : '户数折算流量', assumedFlow: number(flowOverride) == null && measuredFlow == null, assumedReference: number(referenceOverride) == null && number(station?.ratedFlowM3h ?? tank?.ratedFlowM3h) == null, headSource: measuredHead != null ? '扬程遥测' : '进出水压差折算' }
}

export function fitPumpCurve(input) {
  const { q, h, referenceQ } = input
  if (!(q > 0) || !(h > 0) || !(referenceQ > 0)) return null
  // One-point quadratic approximation, not a manufacturer acceptance curve.
  const shutoff = h * 1.25, coefficient = (shutoff - h) / (q * q)
  const qMax = Math.min(Math.sqrt(shutoff / coefficient), Math.max(q, referenceQ) * 1.5)
  return {
    points: Array.from({ length: 41 }, (_, i) => { const flow = qMax * i / 40; return [flow, Math.max(0, shutoff - coefficient * flow * flow)] }),
    operating: [q, h], zone: { qMin: referenceQ * 0.8, qMax: referenceQ * 1.1 },
    referenceQ, estimated: true,
  }
}

export function normalizePumpQh(payload) {
  const body = payload?.qh || payload
  const rows = body?.curve || body?.points || body?.qhCurve
  if (!Array.isArray(rows)) return null
  const points = rows.map(p => Array.isArray(p) ? [number(p[0]), number(p[1])] : [number(p.q ?? p.flowM3h ?? p.flow), number(p.h ?? p.headM ?? p.head)])
    .filter(p => p[0] != null && p[1] != null && p[0] >= 0 && p[1] >= 0).sort((a, b) => a[0] - b[0])
  if (points.length < 2) return null
  const op = body.operatingPoint || body.operating || body.current
  const operating = Array.isArray(op) ? [number(op[0]), number(op[1])] : [number(op?.q ?? op?.flowM3h), number(op?.h ?? op?.headM)]
  const zone = body.efficiencyZone || body.efficientZone || body.highEfficiencyZone
  const qMin = number(zone?.qMin ?? zone?.minFlowM3h), qMax = number(zone?.qMax ?? zone?.maxFlowM3h)
  return { points, operating: operating.every(v => v != null && v >= 0) ? operating : null, zone: qMin != null && qMax > qMin && qMin >= 0 ? { qMin, qMax } : null, estimated: false }
}

export function stageStatistics(rows, clMin) {
  const valueOf = (row, key) => {
    const reading = row?.readings?.[key]
    if (reading != null) return t29supfValue(reading) ?? (typeof reading === 'object' ? null : number(reading))
    return number(row?.[key])
  }
  const known = rows.filter(p => p.isDemo !== true && valueOf(p, 'cl') != null && valueOf(p, 'turb') != null && p.status !== 'offline')
  const passing = known.filter(p => valueOf(p, 'cl') >= clMin && valueOf(p, 'turb') <= 1 && !(p.issues?.length))
  const chlorine = known.map(p => valueOf(p, 'cl')), turbidity = known.map(p => valueOf(p, 'turb'))
  return { count: rows.length, known: known.length, passing: passing.length, rate: known.length ? passing.length / known.length * 100 : null,
    min: chlorine.length ? Math.min(...chlorine) : null, max: chlorine.length ? Math.max(...chlorine) : null,
    mean: chlorine.length ? chlorine.reduce((a, b) => a + b, 0) / chlorine.length : null,
    turbMax: turbidity.length ? Math.max(...turbidity) : null }
}

const dateOnly = value => {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value || '')) return NaN
  const ts = Date.parse(value + 'T00:00:00Z')
  return Number.isFinite(ts) && new Date(ts).toISOString().slice(0, 10) === value ? ts : NaN
}
export function cleaningState(tank, station, now = new Date()) {
  const cycle = number(tank?.cleanCycleDays) ?? (number(tank?.cleanDays) != null && number(tank?.remainDays) != null ? Number(tank.cleanDays) + Number(tank.remainDays) : 180)
  const last = dateOnly(tank?.lastClean || station?.lastClean)
  const explicitDue = dateOnly(tank?.nextDueDate)
  const due = Number.isFinite(explicitDue) ? explicitDue : Number.isFinite(last) && cycle > 0 ? last + cycle * 86400000 : NaN
  const today = Date.UTC(now.getFullYear(), now.getMonth(), now.getDate())
  const remaining = Number.isFinite(due) ? Math.ceil((due - today) / 86400000) : number(tank?.remainDays)
  return { remaining, cycle, due: Number.isFinite(due) ? new Date(due).toISOString().slice(0, 10) : null, level: remaining == null ? 'unknown' : remaining < 0 ? 'danger' : remaining <= 30 ? 'warn' : 'ok' }
}

export function planReservoir({ demand, capacity, volume, depth, initialPct, low, high, strength }) {
  if (!Array.isArray(demand) || demand.length !== 24 || demand.some(q => number(q) == null || q < 0)) return null
  if (![capacity, volume, depth].every(v => number(v) > 0) || number(initialPct) == null || initialPct < 0 || initialPct > 100 || number(low) == null || number(high) == null || !(low >= 0 && high <= depth && high > low) || number(strength) == null || strength < 0 || strength > 1) return null
  const mean = demand.reduce((a, b) => a + Number(b), 0) / 24
  const minStorage = volume * low / depth, maxStorage = volume * high / depth
  const initial = volume * initialPct / 100
  let storage = initial
  const levels = [initial / volume * depth], rows = []
  let violations = initial < minStorage || initial > maxStorage ? 1 : 0
  for (let hour = 0; hour < 24; hour++) {
    const need = Number(demand[hour]), proposed = need * (1 - strength) + mean * strength
    const lower = Math.max(0, need + minStorage - storage)
    const upper = Math.min(capacity, need + maxStorage - storage)
    const feasible = lower <= upper
    const supply = feasible ? clamp(proposed, lower, upper) : clamp(proposed, 0, capacity)
    const before = storage
    storage += supply - need // One hour; preserve mass even when constraints cannot be satisfied.
    const unsafe = !feasible || storage < minStorage - 1e-6 || storage > maxStorage + 1e-6
    if (unsafe) violations++
    levels.push(storage / volume * depth)
    rows.push({ hour, demand: need, supply, delta: storage - before, storage, unsafe })
  }
  return { rows, levels, mean, violations, initial, final: storage, peakReduction: Math.max(...demand) - Math.max(...rows.map(r => r.supply)), minStorage, maxStorage }
}
