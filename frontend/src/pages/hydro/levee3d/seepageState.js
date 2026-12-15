import { PROFILE } from './hyd_levee_section.js'

const clamp = (value, min, max) => Math.max(min, Math.min(max, value))
export const PIEZOMETERS = Object.freeze([
  { id: 'P1', x: -24, z: 3.9, base: 2.2 }, { id: 'P2', x: -12, z: 3.9, base: 2.2 },
  { id: 'P3', x: 0, z: 4.0, base: 2.0 }, { id: 'P4', x: 12, z: 5.4, base: 1.5 },
  { id: 'P5', x: 24, z: 7.7, base: 1.0 },
])

export function groundHeight(z) {
  for (let i = 1; i < PROFILE.length; i++) {
    const [a, b] = [PROFILE[i - 1], PROFILE[i]]
    if (z <= b[0]) return Math.max(0, a[1] + (b[1] - a[1]) * clamp((z - a[0]) / (b[0] - a[0]), 0, 1))
  }
  return 0
}

// Shared by the section geometry, pressure columns and displayed model readings.
export function seepageState(levee, level, rain = 0, backwater = 0) {
  const base = Number(levee.baseLv ?? 0), range = Math.max(1, Number(levee.crest ?? 10) - base)
  const riverLevel = clamp(Number(level) + Number(backwater), base, base + range)
  const normalized = clamp((riverLevel - base) / range, 0, 1)
  const warning = clamp((Number(levee.warn ?? base + range * 0.75) - base) / range, 0.05, 0.95)
  const guard = Math.max(warning + 0.01, clamp((Number(levee.guard ?? base + range * 0.9) - base) / range, 0.06, 1))
  const risk = clamp(normalized / warning, 0, 1) * 0.5 + clamp((normalized - warning) / (guard - warning), 0, 1) * 0.5
  const headAt = z => {
    const t = clamp((z + 21) / 47, 0, 1)
    return Math.max(0, Math.min(groundHeight(z) - 0.06, normalized * 9.8 * Math.pow(1 - t, 0.85) + Math.max(0, rain) * 1.4 * Math.sin(t * Math.PI)))
  }
  const readings = PIEZOMETERS.map(sensor => {
    const height = clamp(headAt(sensor.z) - sensor.base, 0, 6.3)
    return { ...sensor, height, head: base + (sensor.base + height) / 10 * range, risk }
  })
  return { riverLevel, riverY: normalized * 10, risk, headAt, readings }
}
