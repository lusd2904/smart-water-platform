import { t29supfScalar } from '../t29supf.js'
import * as THREE from 'three'

// 坐标与标高只表达工艺层次；颜色和告警只来自实测采样。
export const STAGES = [
  { key: 'source', name: '水源原水', x: -17, y: 0, z: 0, color: 0x5bafbb },
  { key: 'factory', name: '净水厂制水', x: -8.5, y: 0, z: 0, color: 0x64cbdc },
  { key: 'network', name: '清水池调蓄', x: 0, y: 0, z: 0, color: 0x65aaf0 },
  { key: 'tank', name: '市政环网与二供', x: 8.5, y: 0, z: 0, color: 0x79dfca },
  { key: 'tap', name: '居民末梢', x: 17, y: 0, z: 0, color: 0x9bcdf0 },
]
export const QUALITY_TONES = Object.freeze({ rich: 0x69cfff, safe: 0x57ddc0, near: 0xffcd78, low: 0xff647c, missing: 0x667a90, turb: 0xffb65c })
export const valueOf = value => value == null || String(value).trim() === '' || !Number.isFinite(Number(value)) ? null : Number(value)

export function stageOf(point) {
  const kind = point.stage || point.kind
  if (['source', 'raw', 'intake'].includes(kind)) return 'source'
  if (['tank', 'secondary', 'secondary_supply'].includes(kind)) return 'tank'
  return ['factory', 'network', 'tap'].includes(kind) ? kind : 'network'
}

export function thresholds(point, limits) {
  const kind = stageOf(point)
  // 原水不套用饮用水限值；采样点自身限值优先。
  return {
    clMin: valueOf(point.clMin) ?? (kind === 'source' ? null : valueOf(kind === 'factory' ? limits.clFactory : limits.clTap)),
    clMax: valueOf(point.clMax) ?? (kind === 'source' ? null : valueOf(limits.clMax)),
    turbMax: valueOf(limits.turb), phMin: valueOf(limits.phMin) ?? 6.5, phMax: valueOf(limits.phMax) ?? 8.5,
  }
}

export function outOfRange(point, key, limits) {
  if (point?.isDemo === true || (point?.source !== 'measured' && !point?.readings)) return false
  const value = t29supfScalar(point, key), range = thresholds(point, limits)
  if (value == null) return false
  if (key === 'cl') return (range.clMin != null && value < range.clMin) || (range.clMax != null && value > range.clMax)
  if (key === 'turb') return range.turbMax != null && value > range.turbMax
  return value < range.phMin || value > range.phMax
}

export function alertOf(point, limits) {
  if (!point || point.isDemo === true) return null
  const known = ['cl', 'turb', 'ph'].some(key => t29supfScalar(point, key) != null)
  if (!known) return null
  if (['cl', 'turb', 'ph'].some(key => outOfRange(point, key, limits))) return 'bad'
  return point.source === 'measured' && point.issues?.length ? 'issue' : null
}

export function stageMean(points, stage) {
  const average = { stage: stage.key, source: 'measured', isDemo: false, q: 0 }
  for (const key of ['cl', 'turb', 'ph']) {
    const values = points.map(point => t29supfScalar(point, key)).filter(value => value != null)
    average[key] = values.length ? values.reduce((sum, value) => sum + value, 0) / values.length : null
  }
  return average
}

// Physical detail shares a small material palette; PartBuilder merges every repeated fitting.
// Dimensions here are miniature scene units, independent of measured water-quality values.
export function buildQualityStage(builder, index, { lowGpu, palette }) {
  const { concrete, steel, chrome, blue, dark, grass, gravel, soil, glass, water, white, amber, red } = palette
  const seg = lowGpu ? 10 : 18
  const box = (...args) => builder.boxC(...args)
  const cyl = (r, h, x, y, z, mat, rx = 0, rz = 0) => builder.cyl(r, h, x, y, z, mat, seg, rx, 0, rz)
  const ring = (r, t, x, y, z, mat, rx = 0, ry = 0) => builder.add(new THREE.TorusGeometry(r, t, lowGpu ? 4 : 6, seg), mat, x, y, z, rx, ry)
  const elbow = (x, y, z, r = 0.1) => builder.add(new THREE.TorusGeometry(0.18, r, lowGpu ? 4 : 6, seg, Math.PI), chrome, x, y, z)
  const pipe = (a, b, r = 0.095, mat = blue, flanges = true) => {
    const start = new THREE.Vector3(...a), end = new THREE.Vector3(...b), delta = end.clone().sub(start), length = delta.length()
    if (length < 0.001) return
    const geometry = new THREE.CylinderGeometry(r, r, length, seg)
    const rotation = new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 1, 0), delta.normalize())
    geometry.applyQuaternion(rotation); geometry.translate(...start.add(end).multiplyScalar(0.5).toArray())
    builder.add(geometry, mat)
    if (flanges) for (const point of [a, b]) {
      const flange = new THREE.CylinderGeometry(r * 1.52, r * 1.52, 0.055, seg)
      flange.applyQuaternion(rotation); flange.translate(...point); builder.add(flange, chrome)
    }
  }
  const rail = (x, z, w, d, y) => {
    for (const side of [-1, 1]) {
      for (let k = 0; k <= Math.ceil(w / 0.7); k++) cyl(0.022, 0.46, x - w / 2 + w * k / Math.ceil(w / 0.7), y + 0.23, z + side * d / 2, chrome)
      for (const h of [0.23, 0.46]) pipe([x - w / 2, y + h, z + side * d / 2], [x + w / 2, y + h, z + side * d / 2], 0.02, chrome, false)
    }
  }
  const ladder = (x, z, y, h) => {
    for (const side of [-1, 1]) cyl(0.025, h, x + side * 0.17, y + h / 2, z, chrome)
    for (let step = 0.1; step < h; step += 0.2) pipe([x - 0.17, y + step, z], [x + 0.17, y + step, z], 0.018, chrome, false)
  }
  const roof = (x, z, w, d, y) => {
    box(w, 0.11, d, x, y, z, blue)
    for (let rib = -w / 2 + 0.1; rib < w / 2; rib += lowGpu ? 0.32 : 0.2) box(0.025, 0.035, d, x + rib, y + 0.07, z, chrome)
    for (const side of [-1, 1]) pipe([x - w / 2, y, z + side * d / 2], [x + w / 2, y, z + side * d / 2], 0.035, steel, false)
  }
  const cabinet = (x, z, y = 0, scale = 1) => {
    box(0.72 * scale, 1.22 * scale, 0.5 * scale, x, y + 0.61 * scale, z, white)
    box(0.61 * scale, 1.08 * scale, 0.035, x, y + 0.62 * scale, z + 0.26 * scale, steel)
    box(0.38 * scale, 0.24 * scale, 0.04, x, y + 0.86 * scale, z + 0.285 * scale, dark)
    box(0.31 * scale, 0.15 * scale, 0.042, x, y + 0.86 * scale, z + 0.29 * scale, glass)
    box(0.025, 0.18 * scale, 0.06, x + 0.22 * scale, y + 0.54 * scale, z + 0.29 * scale, chrome)
    for (let l = 0; l < 4; l++) box(0.4 * scale, 0.015, 0.04, x, y + (0.18 + l * 0.05) * scale, z + 0.29 * scale, dark)
  }
  const tank = (x, y, z, w, h, d) => {
    box(w, h, d, x, y + h / 2, z, steel)
    for (let k = 0; k <= 3; k++) {
      box(w + 0.025, 0.025, d + 0.025, x, y + h * k / 3, z, chrome)
      box(0.025, h, d + 0.035, x - w / 2 + w * k / 3, y + h / 2, z, chrome)
    }
    box(0.32, 0.045, 0.3, x, y + h + 0.03, z, dark)
    cyl(0.035, 0.3, x + w * 0.3, y + h + 0.16, z, chrome)
    elbow(x + w * 0.3 + 0.18, y + h + 0.3, z, 0.035)
  }
  const pump = (x, z, y = 0.08) => {
    box(0.85, 0.12, 0.47, x, y, z, dark)
    cyl(0.18, 0.42, x - 0.17, y + 0.27, z, blue, 0, Math.PI / 2)
    cyl(0.23, 0.16, x + 0.15, y + 0.27, z, chrome, 0, Math.PI / 2)
    for (let k = 0; k < 4; k++) ring(0.18, 0.012, x - 0.33 + k * 0.09, y + 0.27, z, chrome, 0, Math.PI / 2)
    pipe([x + 0.15, y + 0.27, z], [x + 0.15, y + 0.65, z], 0.055)
    cyl(0.09, 0.035, x + 0.15, y + 0.72, z + 0.02, white, Math.PI / 2)
  }
  const tree = (x, z, scale = 1) => {
    cyl(0.06 * scale, 0.8 * scale, x, 0.4 * scale, z, soil)
    builder.add(new THREE.IcosahedronGeometry(0.52, lowGpu ? 0 : 1), grass, x, 1.04 * scale, z, 0, 0.4, 0, scale, scale * 1.2, scale)
  }
  const building = (x, z, w, d, h) => {
    box(w, h, d, x, h / 2, z, white); box(w + 0.1, 0.13, d + 0.1, x, h, z, steel)
    for (const side of [-1, 1]) {
      box(0.16, h, d + 0.04, x + side * w * 0.43, h / 2, z, concrete)
      for (let floor = 0.56; floor < h - 0.15; floor += 0.53) {
        box(0.37, 0.3, 0.035, x + side * w * 0.23, floor, z + d / 2 + 0.025, glass)
        box(w * 0.4, 0.07, 0.23, x + side * w * 0.23, floor - 0.2, z + d / 2 + 0.11, chrome)
        box(w * 0.4, 0.11, 0.025, x + side * w * 0.23, floor - 0.13, z + d / 2 + 0.21, steel)
        box(0.035, 0.31, 0.04, x + side * w * 0.23, floor, z + d / 2 + 0.045, chrome)
      }
    }
    box(0.42, 0.65, 0.04, x, 0.33, z + d / 2 + 0.03, dark)
  }
  box(7.8, 0.13, 7.2, 0, -0.06, -0.8, index === 0 ? grass : concrete)
  if (index === 0) {
    // Lake revetment follows a scalloped bank; the geology is visible along its cut edge.
    for (const [y, mat] of [[-0.29, soil], [-0.19, gravel], [-0.1, steel]]) box(7.8, 0.09, 7.1, 0, y, -0.8, mat)
    builder.add(new THREE.CylinderGeometry(1, 1.08, 0.12, lowGpu ? 20 : 32), gravel, -0.85, 0.04, -1.65, 0, 0, 0, 2.85, 1, 2.35)
    for (let k = 0; k < (lowGpu ? 20 : 32); k++) {
      const a = k / (lowGpu ? 20 : 32) * Math.PI * 2
      builder.add(new THREE.IcosahedronGeometry(0.21, 0), concrete, -0.85 + Math.cos(a) * 2.85, 0.17, -1.65 + Math.sin(a) * 2.32, 0.1, a, 0.3, 1.4, 0.65, 1)
    }
    // Intake head under a steel-grating maintenance bridge, connected to the shore pump room.
    box(3.9, 0.12, 0.7, -0.5, 0.55, -0.8, steel); rail(-0.5, -0.8, 3.9, 0.7, 0.61)
    for (let x = -2.4; x <= 1.4; x += 0.22) box(0.025, 0.025, 0.68, x, 0.63, -0.8, dark)
    for (const x of [-2.1, -0.6, 1.1]) cyl(0.1, 0.65, x, 0.23, -0.8, concrete)
    cyl(0.48, 0.75, -2.1, 0.25, -0.8, dark); cyl(0.55, 0.08, -2.1, 0.66, -0.8, chrome)
    for (let bar = 0; bar < 10; bar++) { const a = bar * Math.PI / 5; cyl(0.018, 0.62, -2.1 + Math.cos(a) * 0.49, 0.26, -0.8 + Math.sin(a) * 0.49, chrome) }
    building(2.35, -1.1, 1.65, 2.1, 1.8); roof(2.35, -1.1, 1.85, 2.3, 1.92)
    for (const z of [-1.55, -0.7]) pump(2.35, z, 0.13)
    pipe([-2.1, 0.24, -0.8], [1.52, 0.24, -0.8], 0.13)
    cabinet(3.15, 0.85, 0, 0.75)
    // Solar buoy: float collar, immersed probes, mast, telemetry and tilted solar panel.
    cyl(0.37, 0.13, -0.85, 0.25, -2.5, amber); ring(0.31, 0.07, -0.85, 0.33, -2.5, chrome, Math.PI / 2)
    cyl(0.12, 0.27, -0.85, 0.48, -2.5, white); cyl(0.025, 0.85, -0.85, 0.9, -2.5, chrome)
    box(0.46, 0.045, 0.32, -0.85, 0.86, -2.5, glass, -0.25); cyl(0.06, 0.14, -0.85, 1.38, -2.5, amber)
    // Separate photovoltaic cells, telemetry antenna and color-coded immersed probes.
    for (const dx of [-0.12, 0.12]) cyl(0.025, 0.5, -0.85 + dx, 0.02, -2.5, chrome)
    for (let cell = 0; cell < (lowGpu ? 2 : 4); cell++) box(0.085, 0.012, 0.27, -0.98 + cell * 0.085, 0.89, -2.5, blue)
    cyl(0.018, 0.3, -0.62, 1.06, -2.5, chrome); ring(0.09, 0.012, -0.62, 1.2, -2.5, amber)
    for (const [dx, mat] of [[-0.09, blue], [0, amber], [0.09, red]]) {
      cyl(0.022, 0.55, -0.85 + dx, -0.08, -2.5, chrome)
      cyl(0.045, 0.12, -0.85 + dx, -0.37, -2.5, mat)
    }
    for (const x of [-3.25, 3.1]) { cyl(0.055, 0.28, x, 0.08, -0.8, steel); box(0.42, 0.06, 0.12, x, 0.24, -0.8, chrome) }
    for (const [x, z, s] of [[-3.35, -4, 0.9], [0.5, -4, 0.75], [3.3, -3.8, 0.8]]) tree(x, z, s)
  } else if (index === 1) {
    // Open basins: folded baffles and a clearly slanted lamella settler, not sealed boxes.
    for (const x of [-2.35, 0.05]) {
      box(2.05, 0.16, 2.6, x, 0.1, -2.15, concrete)
      for (const side of [-1, 1]) { box(0.1, 0.7, 2.6, x + side * 1, 0.5, -2.15, steel); box(2.05, 0.7, 0.1, x, 0.5, -2.15 + side * 1.25, steel) }
      box(1.88, 0.04, 2.38, x, 0.63, -2.15, water)
      if (x < 0) for (let k = 0; k < 7; k++) box(0.09, 0.58, 1.8, x - 0.7 + k * 0.23, 0.56, -2.15, concrete, 0, k % 2 ? -0.22 : 0.22)
      else for (let k = 0; k < (lowGpu ? 10 : 16); k++) box(0.035, 0.57, 1.98, x - 0.75 + k * (lowGpu ? 0.15 : 0.1), 0.64, -2.15, chrome, 0, 0, -0.55)
      box(2.17, 0.1, 0.35, x, 0.9, -2.15, steel); rail(x, -2.15, 2.17, 0.35, 0.94)
    }
    // Two rows of V-shaped filter beds and central wash-water channels.
    for (const z of [-0.05, 1.5]) for (const x of [-2.8, -1.25, 0.3]) {
      box(1.4, 0.14, 1.18, x, 0.12, z, concrete)
      for (const side of [-1, 1]) { box(0.075, 0.65, 1.18, x + side * 0.67, 0.48, z, steel); box(1.4, 0.65, 0.075, x, 0.48, z + side * 0.56, steel); box(0.44, 0.06, 0.98, x + side * 0.25, 0.34, z, gravel, 0, 0, side * 0.45) }
      box(0.12, 0.18, 1.02, x, 0.37, z, blue); box(1.18, 0.025, 0.98, x, 0.62, z, water)
    }
    building(2.6, -1.75, 1.75, 3.2, 1.55); roof(2.6, -1.75, 1.95, 3.35, 1.66)
    for (const z of [-2.6, -1.35]) { cyl(0.21, 0.16, 2.6, 1.8, z, chrome); builder.add(new THREE.ConeGeometry(0.27, 0.09, seg), steel, 2.6, 1.92, z); cyl(0.12, 0.8, 3.6, 0.5, z, blue) }
    pipe([-3.5, 1.17, 0.76], [3.5, 1.17, 0.76], 0.085)
    for (const x of [-3.2, -0.2, 2.9]) { box(0.07, 1.15, 0.07, x, 0.58, 0.76, chrome); box(0.36, 0.1, 0.32, x, 0.05, 0.76, concrete) }
    cabinet(2.75, 1.5, 0, 0.75)
  } else if (index === 2) {
    // Half-buried reservoir: rear roof remains turf-covered, front half exposes baffle cells.
    box(6.5, 0.26, 4.6, 0, 0.1, -1.3, concrete)
    for (const side of [-1, 1]) { box(0.16, 1.05, 4.6, side * 3.18, 0.65, -1.3, steel); box(6.5, 1.05, 0.16, 0, 0.65, -1.3 + side * 2.22, steel) }
    box(6.1, 0.035, 4.25, 0, 0.84, -1.3, water)
    for (const x of [-1.6, 0, 1.6]) box(0.09, 0.7, 3.4, x, 0.62, -1.6, concrete)
    box(6.48, 0.16, 1.8, 0, 1.19, -2.65, concrete); box(6.48, 0.14, 1.8, 0, 1.33, -2.65, grass)
    // Waterproofing upstand and a visible membrane seam along the exposed reservoir cut.
    box(6.72, 0.18, 0.12, 0, 0.95, -3.58, dark); box(6.62, 0.035, 0.09, 0, 1.07, -3.58, blue)
    for (const x of [-3.15, 3.15]) box(0.14, 0.94, 4.78, x, 0.62, -1.3, concrete)
    for (const x of [-2.65, -1.35, 0, 1.35, 2.65]) {
      cyl(0.055, 0.7, x, 1.69, -2.7, chrome); elbow(x + 0.18, 2.04, -2.7, 0.055); cyl(0.055, 0.2, x + 0.36, 1.94, -2.7, chrome); cyl(0.085, 0.025, x + 0.36, 1.84, -2.7, dark)
    }
    for (const x of [-2.2, 2.2]) { box(0.6, 0.1, 0.6, x, 1.44, -3.15, steel); ladder(x, -3.48, 0.15, 1.34) }
    // Bunded sodium-hypochlorite skid, metering pumps and an analyser shelter.
    box(2.25, 0.1, 1.15, -1.9, 0.08, 1.62, dark)
    for (const x of [-2.6, -1.75]) { cyl(0.28, 0.8, x, 0.53, 1.62, blue); cyl(0.29, 0.07, x, 0.97, 1.62, white); pipe([x, 0.98, 1.62], [x, 1.16, 1.62], 0.025, chrome, false) }
    for (const x of [-2.6, -1.75]) { ring(0.24, 0.014, x, 0.45, 1.62, chrome); box(0.035, 0.25, 0.035, x + 0.3, 0.52, 1.62, white) }
    pump(-0.95, 1.62, 0.18); pipe([-2.6, 1.16, 1.62], [-0.8, 1.16, 1.62], 0.025, chrome, false)
    cabinet(2.1, 1.72, 0, 0.85); roof(2.1, 1.72, 1.35, 1.02, 1.55)
    for (const side of [-1, 1]) box(0.045, 1.5, 0.045, 2.1 + side * 0.6, 0.75, 1.32, steel)
    pipe([1.48, 0.18, 1.82], [1.48, 0.95, 1.82], 0.035, chrome, false)
    // Wall-mounted emergency eyewash with twin bowls and a high-visibility pull handle.
    cyl(0.035, 1.05, 3.05, 0.55, 1.25, chrome); pipe([2.82, 0.88, 1.25], [3.28, 0.88, 1.25], 0.025, amber, false)
    for (const x of [2.88, 3.22]) { cyl(0.12, 0.035, x, 0.94, 1.25, chrome); cyl(0.018, 0.15, x, 0.85, 1.25, blue) }
    ring(0.1, 0.018, 3.05, 1.08, 1.25, amber)
  } else if (index === 3) {
    // Raised road lets the buried main read clearly above the common stage plinth.
    box(7.7, 0.43, 3.7, 0, 0.22, -0.7, soil)
    box(7.7, 0.2, 3.7, 0, 0.53, -0.7, gravel)
    box(7.7, 0.14, 2.6, 0, 1.33, -1.25, dark)
    box(7.7, 0.08, 0.4, 0, 1.37, 0.25, steel)
    for (const z of [-2.6, 0.05]) box(7.7, 0.1, 0.14, 0, 1.42, z, chrome)
    for (let x = -3.4; x < 3.6; x += 0.8) box(0.42, 0.015, 0.045, x, 1.41, -1.25, white)
    // Transparent front soil curtain and split pipe shell expose the animated water column.
    box(7.7, 0.68, 0.025, 0, 0.95, 0.82, glass)
    builder.add(new THREE.CylinderGeometry(0.23, 0.23, 7.1, seg, 1, true, 0, Math.PI * 1.2), dark, 0, 0.9, 0.05, 0, 0, Math.PI / 2)
    for (const x of [-3.4, -1.9, 0, 1.9, 3.4]) {
      cyl(0.3, 0.07, x, 0.9, 0.05, chrome, 0, Math.PI / 2)
      for (let bolt = 0; bolt < 6; bolt++) { const a = bolt * Math.PI / 3; cyl(0.026, 0.1, x, 0.9 + Math.sin(a) * 0.265, 0.05 + Math.cos(a) * 0.265, dark, 0, Math.PI / 2) }
    }
    for (const x of [-1.9, 1.9]) {
      box(0.85, 0.75, 0.13, x, 0.98, -0.3, concrete); box(0.12, 0.75, 0.8, x - 0.42, 0.98, 0.05, concrete); box(0.12, 0.75, 0.8, x + 0.42, 0.98, 0.05, concrete)
      cyl(0.19, 0.3, x, 1.07, 0.05, blue); cyl(0.035, 0.29, x, 1.35, 0.05, chrome); ring(0.17, 0.025, x, 1.5, 0.05, red, Math.PI / 2)
      box(0.86, 0.055, 0.8, x, 1.57, 0.05, steel)
    }
    // A concrete butterfly-valve chamber exposes the handwheel and flanged isolator.
    box(1.28, 0.08, 1.18, 0.15, 0.92, -2.38, concrete)
    for (const x of [-0.49, 0.79]) box(0.1, 0.78, 0.1, x, 0.52, -2.38, steel)
    pipe([-0.65, 0.84, -2.38], [0.95, 0.84, -2.38], 0.12, blue)
    ring(0.25, 0.045, 0.15, 0.84, -2.38, chrome, 0, Math.PI / 2)
    cyl(0.025, 0.45, 0.15, 1.15, -2.38, chrome); ring(0.17, 0.025, 0.15, 1.4, -2.38, amber)
    // Small analyser kiosk and pressure transmitter remain visible above the cut road.
    building(2.8, -2.3, 1.0, 0.85, 1.3); cabinet(2.8, -1.85, 0.18, 0.55)
    cyl(0.09, 0.72, -2.8, 1.83, 0.25, red); cyl(0.13, 0.08, -2.8, 2.22, 0.25, red)
    pipe([-3, 2.04, 0.25], [-2.6, 2.04, 0.25], 0.065, red); ring(0.1, 0.018, -2.8, 2.3, 0.25, chrome, Math.PI / 2)
    cabinet(2.9, 1.8, 0, 0.78); tree(3.45, -3.4, 0.9); tree(-3.3, -3.45, 0.7)
  } else {
    for (const [x, z, h] of [[-2.65, -2.65, 3.35], [-0.55, -3, 4.15], [1.6, -2.6, 3.65]]) {
      building(x, z, 1.55, 1.5, h); tank(x, h + 0.14, z, 0.92, 0.56, 0.82)
      pipe([x + 0.66, 0.3, z + 0.5], [x + 0.66, h + 0.45, z + 0.5], 0.045, chrome, false)
      box(0.36, 0.2, 0.32, x - 0.4, h + 0.17, z + 0.3, blue)
    }
    // Roof tanks read as stainless break tanks with guard rails and access ladders.
    for (const [x, z, h] of [[-2.65, -2.65, 3.35], [-0.55, -3, 4.15], [1.6, -2.6, 3.65]]) {
      for (const side of [-1, 1]) cyl(0.018, 0.34, x + side * 0.55, h + 0.92, z, chrome)
      pipe([x - 0.55, h + 1.09, z], [x + 0.55, h + 1.09, z], 0.018, chrome, false)
    }
    // A booster house with an open front exposes twin motors and the manifold.
    box(2.45, 0.12, 1.3, -1.9, 0.08, 0.48, concrete); box(2.45, 1.02, 0.1, -1.9, 0.6, -0.12, white)
    for (const x of [-3.05, -0.75]) box(0.1, 1.02, 1.25, x, 0.6, 0.48, white)
    roof(-1.9, 0.48, 2.65, 1.5, 1.2); pump(-2.5, 0.48, 0.22); pump(-1.35, 0.48, 0.22)
    pipe([-2.5, 0.87, 0.48], [-1.2, 0.87, 0.48], 0.07, chrome)
    cabinet(2.1, 0.72, 0, 0.88); pipe([1.52, 0.2, 0.78], [1.52, 1.05, 0.78], 0.035, chrome, false)
    box(1.15, 0.08, 0.9, 2.1, 1.24, 0.72, blue)
    // End-point chlorine analyser tap, sample cup, and compact digital readout.
    box(0.72, 0.96, 0.18, 3.05, 0.58, 1.05, white); box(0.54, 0.28, 0.035, 3.05, 0.82, 1.16, dark)
    box(0.46, 0.19, 0.04, 3.05, 0.82, 1.19, glass); pipe([2.72, 0.48, 1.05], [2.48, 0.48, 1.05], 0.025, chrome, false)
    cyl(0.045, 0.22, 2.45, 0.39, 1.05, chrome); ring(0.085, 0.018, 2.45, 0.26, 1.05, amber)
    for (const [x, z] of [[-3.4, 1.5], [0.4, 0.8], [3.25, -1]]) tree(x, z, 0.72)
    for (let x = -3.2; x < 3.6; x += 0.85) box(0.5, 0.025, 0.55, x, 0.03, 2.05, gravel)
  }
  // The common front-of-stage trunk remains legible beside the sampling columns.
  if (index !== 3) {
    pipe([-3.9, 0.64, 2.9], [3.9, 0.64, 2.9], 0.13, blue)
    for (const x of [-3.2, -1, 1.2, 3.2]) { box(0.32, 0.4, 0.38, x, 0.23, 2.9, concrete); ring(0.15, 0.025, x, 0.64, 2.9, chrome, 0, Math.PI / 2) }
    pipe([3, 0.64, 2.9], [3, 0.64, 1.7], 0.09, chrome)
  } else {
    pipe([-3.9, 0.64, 2.9], [-3.5, 0.9, 0.05], 0.13, blue)
    pipe([3.5, 0.9, 0.05], [3.9, 0.64, 2.9], 0.13, blue)
  }
}
