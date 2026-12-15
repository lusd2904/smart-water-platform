// Null means the corresponding point or accounting period is absent.
export const number = value => value !== null && value !== undefined && value !== '' && Number.isFinite(Number(value)) ? Number(value) : null
export const positive = value => number(value) !== null && Number(value) >= 0 ? Number(value) : null
export const display = (value, digits = 1) => number(value) === null ? '—' : Number(value).toLocaleString('zh-CN', { maximumFractionDigits: digits, minimumFractionDigits: digits })
export const loadKg = (flow, concentration) => positive(flow) === null || positive(concentration) === null ? null : Number(flow) * Number(concentration) / 1000
export const POLLUTANTS = [
  { code: 'cod', name: 'COD', color: '#38bdf8', shares: [0, .88, .98, 1] },
  { code: 'nh3', name: 'NH3-N', color: '#2dd4bf', shares: [0, .97, .995, 1] },
  { code: 'tn', name: 'TN', color: '#a78bfa', shares: [0, .94, .99, 1] },
  { code: 'tp', name: 'TP', color: '#fbbf24', shares: [0, .65, .98, 1] },
]
export function removalProfile(latest = {}) {
  return POLLUTANTS.map(p => {
    const incoming = positive(latest[p.code + '_in']), outgoing = positive(latest[p.code + '_out'])
    const concentrations = p.shares.map(share => incoming === null || outgoing === null ? null : incoming - (incoming - outgoing) * share)
    return { ...p, incoming, outgoing, concentrations, rates: concentrations.map(c => incoming === null || incoming === 0 || c === null ? null : (incoming - c) / incoming * 100) }
  })
}

// Scenario assumptions, not design guarantees. Quantities are period totals.
export function sludgeBalance(summary = {}, digestion = true) {
  const cake = positive(summary.sludge), power = positive(summary.power), pv = positive(summary.pv_gen)
  if (cake === null) return null
  const ds = cake * .2, wet = ds / .04, filtrate = wet - cake
  const destroyed = digestion ? ds * .7 * .5 : 0
  const residualDs = ds - destroyed, residualCake = residualDs / .2
  const biogas = destroyed * 1000 * .8, fuel = biogas * .6 * 9.94
  const electricity = fuel * .35, heat = fuel * .45, losses = fuel * .2
  const green = electricity + (pv ?? 0), used = power === null ? null : Math.min(green, power)
  return { cake, ds, wet, filtrate, destroyed, residualDs, residualCake, biogas, fuel, electricity, heat, losses, power, pv, green, used,
    selfSupply: power > 0 && pv !== null ? used / power * 100 : null,
    grid: power === null ? null : Math.max(0, power - green), surplus: power === null ? null : Math.max(0, green - power) }
}

// Example boundaries only, pending verification of machine group and support.
export const EXAMPLE_ZONES = [
  { code: 'A', name: '良好', from: 0, to: 2.3, color: '#34d399' },
  { code: 'B', name: '合格', from: 2.3, to: 4.5, color: '#38bdf8' },
  { code: 'C', name: '警戒', from: 4.5, to: 7.1, color: '#fbbf24' },
  { code: 'D', name: '危险', from: 7.1, to: Infinity, color: '#f87171' },
]
export const vibrationZone = value => positive(value) === null ? null : EXAMPLE_ZONES.find(z => value < z.to)
export function rulCurve(phm = {}) {
  const current = positive(phm.current), slope = number(phm.slopePerDay), trip = positive(phm.tripThreshold) ?? 7.1
  if (!phm.hasData || phm.error || current === null || slope === null) return []
  if (current >= trip) return [[0, 0]]
  if (slope <= 0) return []
  const days = (trip - current) / slope, horizon = Math.min(365, days)
  return Array.from({ length: 25 }, (_, i) => { const t = horizon * i / 24; return [t, Math.max(0, days - t)] })
}
