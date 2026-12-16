import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import { TwinCanvas, WaterEffects, ModelBreakdownTrigger } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { P } from '../../wwtp/twin3d/core/palette.js'
import './flood3d.css'

const HOURS = [-12, -6, 0, 6, 12, 24, 48, 72]
const VIEW_NAMES = { all: '全河段鸟瞰', upstream: '上游来水', reach: '重点超警河段' }
const VIEWS = {
  all: { pos: [0, 72, 100], target: [0, 2, 0], label: '流域全貌' },
  upstream: { pos: [-40, 34, 42], target: [-38, 2, 0], label: VIEW_NAMES.upstream },
  reach: { pos: [12, 20, 31], target: [0, 2, 0], label: VIEW_NAMES.reach },
}
const num = (value, fallback = 0) => value != null && value !== '' && Number.isFinite(Number(value)) ? Number(value) : fallback
const lerp = (a, b, t) => a + (b - a) * t
const clamp = (value, min, max) => Math.max(min, Math.min(max, value))
const safe = value => String(value ?? '').replace(/[&<>"']/g, ch => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[ch])
const heightAt = (value, base, scale) => 0.8 + (num(value, base) - base) * scale
const material = (color, extra = {}) => new THREE.MeshStandardMaterial({ color, roughness: 0.76, metalness: 0.04, ...extra })
const riverCurve = new THREE.CatmullRomCurve3([[-55, 0, -4], [-42, 0, 1], [-27, 0, -6], [-12, 0, -2], [3, 0, 7], [19, 0, 3], [34, 0, -5], [49, 0, 1], [57, 0, 5]].map(point => new THREE.Vector3(...point)), false, 'catmullrom', 0.28)
const riverSample = new THREE.Vector3()
const riverCenterAt = x => riverCurve.getPointAt(clamp((x + 55) / 112, 0, 1), riverSample).z

function addLine(group, points, color, opacity = 1) {
  const line = new THREE.Line(new THREE.BufferGeometry().setFromPoints(points), new THREE.LineBasicMaterial({ color, transparent: opacity < 1, opacity }))
  line.frustumCulled = false
  group.add(line)
  return line
}

function addTerrainTile(group, x, z, width, depth, seed, color) {
  const cols = 16, rows = 12, positions = [], indices = []
  for (let iz = 0; iz <= rows; iz += 1) for (let ix = 0; ix <= cols; ix += 1) {
    const px = (ix / cols - 0.5) * width, pz = (iz / rows - 0.5) * depth
    const edge = Math.min(ix, cols - ix, iz, rows - iz)
    const y = Math.max(0, Math.sin((px + x) * 0.1 + seed) * 0.7 + Math.cos((pz + z) * 0.14) * 0.8) * Math.min(1, edge / 2) - 0.1
    positions.push(px, y, pz)
    if (ix && iz) { const a = iz * (cols + 1) + ix, b = a - cols - 1; indices.push(a, b, a - 1, b, b - 1, a - 1) }
  }
  const geometry = new THREE.BufferGeometry(); geometry.setAttribute('position', new THREE.Float32BufferAttribute(positions, 3)); geometry.setIndex(indices); geometry.computeVertexNormals()
  const hill = new THREE.Mesh(geometry, material(color, { side: THREE.DoubleSide })); hill.position.set(x, 0, z); hill.receiveShadow = true; group.add(hill)
}

// Static fittings share one vertex-colored draw per engineering assembly.
function engineeringBatch(parent, name, lowGpu = false) {
  const parts = [], counts = {}, transform = new THREE.Object3D(), tint = new THREE.Color()
  const add = (geometry, color, x, y, z, rx = 0, ry = 0) => {
    transform.position.set(x, y, z); transform.rotation.set(rx, ry, 0); transform.updateMatrix(); geometry.applyMatrix4(transform.matrix)
    const colors = new Float32Array(geometry.attributes.position.count * 3); tint.setHex(color)
    for (let i = 0; i < colors.length; i += 3) tint.toArray(colors, i)
    geometry.setAttribute('color', new THREE.BufferAttribute(colors, 3)); parts.push(geometry)
  }
  return {
    box: (w, h, d, color, x, y, z, rx = 0, ry = 0) => add(new THREE.BoxGeometry(w, h, d), color, x, y, z, rx, ry),
    cylinder: (r, h, color, x, y, z) => add(new THREE.CylinderGeometry(r, r * 1.08, h, lowGpu ? 6 : 12), color, x, y, z),
    count: key => { counts[key] = (counts[key] || 0) + 1 },
    finish: () => {
      const geometry = mergeGeometries(parts, false); parts.forEach(part => part.dispose())
      const mesh = new THREE.Mesh(geometry, material(0xffffff, { vertexColors: true }))
      mesh.name = name; mesh.userData.partCounts = counts; mesh.castShadow = !lowGpu; mesh.receiveShadow = true; parent.add(mesh); return mesh
    },
  }
}

function addBridge(group, x, z, angle = 0, elevation = 8.8, lowGpu = false) {
  const bridge = new THREE.Group(); bridge.name = '多跨预应力混凝土连续梁公路桥'
  bridge.position.set(x, elevation, z); bridge.rotation.y = angle; group.add(bridge)
  const b = engineeringBatch(bridge, '连续箱梁、双柱墩与警戒水尺', lowGpu)
  b.box(4.8, .38, 44, 0xbfc4bf, 0, 0, 0); b.box(4.35, .1, 43.6, 0x38434a, 0, .24, 0)
  for (const side of [-1, 1]) {
    b.box(.65, .9, 43.7, 0x939f9e, side * 1.38, -.6, 0); b.box(.3, .72, 43.7, 0xd1d4ce, side * 2.25, .48, 0)
    b.box(.1, .12, 43.7, 0xa2b4bc, side * 2.25, .94, 0); b.box(.07, .018, 43.2, 0xe7dcb6, side * 1.84, .3, 0)
  }
  for (const pierZ of [-16, -8, 0, 8, 16]) {
    b.count('pierPairs'); b.box(4.15, .55, 1.55, 0xa9b4b1, 0, -1.02, pierZ); b.box(4.25, .55, 2.1, 0x788783, 0, .35 - elevation, pierZ)
    for (const side of [-1, 1]) {
      b.cylinder(.35, elevation - 1.35, 0xb4bfba, side * 1.3, -(elevation + 1.2) / 2, pierZ)
      b.box(.32, Math.max(2, elevation - 1.65), .04, 0xeee9d9, side * 1.3, -elevation / 2, pierZ + .38)
      for (let i = 0; i < Math.floor((elevation - 1.7) / .32); i++) b.box(i % 5 === 0 ? .31 : .18, .07, .055, i > 13 ? 0xc8443b : i % 2 ? 0x377ca7 : 0xf4f5ea, side * 1.3, .9 - elevation + i * .32, pierZ + .41)
      b.box(.65, .2, .8, 0x424e56, side * 1.3, -.55, pierZ)
    }
  }
  for (let at = -20; at <= 20; at += 4) {
    b.box(.08, .02, 1.85, 0xf4e8bd, 0, .305, at)
    if (Math.abs(at % 8) === 4) for (const side of [-1, 1]) {
      b.cylinder(.045, 2.65, 0x96aab5, side * 2.12, 1.58, at); b.box(.65, .08, .11, 0x96aab5, side * 1.86, 2.93, at); b.box(.42, .08, .24, 0xffe6ac, side * 1.64, 2.87, at)
    }
  }
  b.finish()
}

function addHydrometricStation(group, x, centerZ, crestY, lowGpu) {
  const station = new THREE.Group(); station.name = '标准化水文自动测报站'; station.position.set(x, crestY, centerZ - 13.2); group.add(station)
  const b = engineeringBatch(station, '测流缆道、雷达水位计、太阳能与遥测箱', lowGpu)
  b.box(5.5, .2, 3.2, 0xa2aaa0, 0, .1, -1.3); b.box(2.6, 2, 2.1, 0xd0d8ce, -1, 1.2, -1.4); b.box(2.9, .18, 2.4, 0x546d7b, -1, 2.31, -1.4); b.box(1, .65, .07, 0x38788e, -1, 1.55, -.31)
  b.cylinder(.07, 4.3, 0xa4b5bc, 1.6, 2.25, -.8); b.box(.85, .95, .4, 0xe4e7de, 1.6, 1.7, -.75); b.box(1.7, .07, 1.05, 0x204c77, 1.6, 3.5, -.8, -.4)
  for (let i = -2; i <= 2; i++) b.box(.025, .02, 1.02, 0xb5c7ce, 1.6 + i * .31, 3.55, -.8, -.4)
  b.box(.12, .12, 5.4, 0x9caeb6, 1.6, 4.35, 1.8); b.cylinder(.22, .35, 0x6bb2c8, 1.6, 4.1, 4.4)
  for (const bank of [0, 26.4]) { for (const dx of [-.65, .65]) b.box(.13, 4.7, .16, 0xa1b7bd, -3.2 + dx, 2.4, bank); b.box(1.7, .18, .25, 0xcbd5d3, -3.2, 4.8, bank) }
  b.finish()
  const cable = []; for (let i = 0; i <= 32; i++) cable.push(new THREE.Vector3(-3.2, 4.88 - Math.sin(i / 32 * Math.PI) * .55, i / 32 * 26.4)); addLine(station, cable, 0x8faab6)
}

function sectionAt(xs, values, x) {
  let i = 0
  while (i < xs.length - 2 && x > xs[i + 1]) i++
  return lerp(values[i], values[i + 1], clamp((x - xs[i]) / Math.max(.001, xs[i + 1] - xs[i]), 0, 1))
}

function addBank(group, xs, side, crests, base, scale, channelWidth, lowGpu = false) {
  // Toe, stone facing, mid-slope berm, crest road and vegetated backslope.
  const profile = [[0, 0], [.9, .2], [1.7, .2], [2.4, .42], [3.1, .42], [4.1, .7], [4.7, .7], [5.2, 1], [7.9, 1], [11.2, .22], [13.4, .08]]
  const positions = [], colors = [], indices = [], rows = lowGpu ? 60 : 120, cols = profile.length
  for (let i = 0; i <= rows; i++) {
    const x = lerp(xs[0], xs[xs.length - 1], i / rows), crestY = heightAt(sectionAt(xs, crests, x), base, scale)
    profile.forEach(([offset, fraction], j) => {
      positions.push(x, lerp(.52, crestY, fraction), riverCenterAt(x) + side * (channelWidth / 2 + offset))
      const c = new THREE.Color(j < 7 ? (i % 2 ? 0x334f66 : 0x3d5b73) : j < 9 ? 0x1b3045 : 0x153b4d)
      colors.push(c.r, c.g, c.b)
      if (i && j) { const a = i * cols + j, b = a - cols; indices.push(a, b, a - 1, b, b - 1, a - 1) }
    })
  }
  const geo = new THREE.BufferGeometry(); geo.setAttribute('position', new THREE.Float32BufferAttribute(positions, 3)); geo.setAttribute('color', new THREE.Float32BufferAttribute(colors, 3)); geo.setIndex(indices); geo.computeVertexNormals()
  const bank = new THREE.Mesh(geo, material(0xffffff, { vertexColors: true, side: THREE.DoubleSide })); bank.castShadow = bank.receiveShadow = true; group.add(bank)
  for (const offset of [5.4, 7.7]) {
    const points = Array.from({ length: 121 }, (_, i) => {
      const x = lerp(xs[0], xs[xs.length - 1], i / 120)
      return new THREE.Vector3(x, heightAt(sectionAt(xs, crests, x), base, scale) + .035, riverCenterAt(x) + side * (channelWidth / 2 + offset))
    })
    addLine(group, points, 0x9bd6f5, .9)
  }
  const fittings = engineeringBatch(group, side < 0 ? '左岸阶梯浆砌石护岸与防汛步道' : '右岸阶梯浆砌石护岸与防汛步道', lowGpu)
  for (let i = 0; i <= (lowGpu ? 22 : 44); i++) {
    const x = lerp(xs[0], xs[xs.length - 1], i / (lowGpu ? 22 : 44)), y = heightAt(sectionAt(xs, crests, x), base, scale), center = riverCenterAt(x)
    fittings.box(.1, .72, .1, 0xd1d5bf, x, y + .36, center + side * (channelWidth / 2 + 8))
    if (i % 2 === 0) { fittings.cylinder(.09, 1.1, 0xeee6c9, x, .94, center + side * (channelWidth / 2 + .75)); fittings.cylinder(.1, .25, 0xc84f3b, x, 1.48, center + side * (channelWidth / 2 + .75)) }
    for (const [offset, fraction] of [[1.7, .2], [3.1, .42], [4.7, .7]]) fittings.box(.055, .025, .75, 0x2b455a, x, lerp(.52, y, fraction) + .025, center + side * (channelWidth / 2 + offset - .35))
  }
  fittings.finish()
}

function addWaterSurface(group, xs, levels, base, scale, color, opacity, animated = false, lowGpu = false) {
  const rows = Math.max(40, (xs.length - 1) * (lowGpu ? 6 : 12)), cols = lowGpu ? 10 : 20, positions = [], colors = [], uvs = [], indices = []
  const tint = new THREE.Color(color), width = 11.8
  for (let i = 0; i <= rows; i += 1) {
    const t = i / rows, at = t * (xs.length - 1), ix = Math.min(xs.length - 2, Math.floor(at)), f = at - ix
    const x = lerp(xs[ix], xs[ix + 1], f), level = lerp(levels[ix], levels[ix + 1], f)
    for (let j = 0; j <= cols; j += 1) {
      const across = j / cols, z = (across - 0.5) * width + riverCenterAt(x)
      positions.push(x, heightAt(level, base, scale), z)
      const shade = 0.82 + 0.18 * Math.sin(across * Math.PI)
      colors.push(tint.r * shade, tint.g * shade, tint.b * shade); uvs.push(t * 8, across * 3)
      if (i && j) { const a = i * (cols + 1) + j, b = a - cols - 1; indices.push(a, b, a - 1, b, b - 1, a - 1) }
    }
  }
  const geometry = new THREE.BufferGeometry()
  geometry.setAttribute('position', new THREE.Float32BufferAttribute(positions, 3)); geometry.setAttribute('color', new THREE.Float32BufferAttribute(colors, 3)); geometry.setAttribute('uv', new THREE.Float32BufferAttribute(uvs, 2)); geometry.setIndex(indices); geometry.computeVertexNormals()
  const mesh = new THREE.Mesh(geometry, material(0xffffff, { vertexColors: true, transparent: true, opacity, depthWrite: false, side: THREE.DoubleSide, roughness: 0.2, metalness: 0.13, emissive: color, emissiveIntensity: 0.1 }))
  mesh.name = '模型断面水面'
  mesh.renderOrder = opacity < 0.55 ? 4 : 3; group.add(mesh)
  if (animated) {
    const attr = geometry.getAttribute('position'), baseHeights = Float32Array.from({ length: attr.count }, (_, i) => attr.getY(i))
    let lastNormals = 0
    return { mesh, rows, cols, update: t => { for (let i = 0; i < attr.count; i += 1) { const x = attr.getX(i), z = attr.getZ(i); attr.setY(i, baseHeights[i] + Math.sin(x * 0.19 + z * 0.7 + t * 1.4) * 0.014) }; attr.needsUpdate = true; if (Math.abs(t - lastNormals) >= 0.3) { geometry.computeVertexNormals(); lastNormals = t } } }
  }
  return { mesh, rows, cols, update: () => {} }
}

function makeScene(engine, sections, view, tasks, stormRefs) {
  const sorted = [...sections].sort((a, b) => num(a.chainage) - num(b.chainage)), count = sorted.length
  if (count < 2 || !engine?.root) return () => {}
  const group = new THREE.Group(); group.name = 'flood-routing-scene'; group.visible = false; engine.root.add(group)
  const initial = new THREE.Group(); initial.name = 'flood-routing-core'; group.add(initial)
  tasks.root = group
  tasks[0] = { name: '河道底板与核心水网', priority: 1, build: () => initial }
  const base = Math.min(...sorted.flatMap(s => [num(s.level), num(s.warn, num(s.level)), num(s.crest, num(s.level))]))
  const top = Math.max(...sorted.map(s => Math.max(num(s.crest), num(s.warn), num(s.level))))
  const scale = clamp(7 / Math.max(1.4, top - base), 0.72, 5.2), firstChainage = num(sorted[0].chainage), span = num(sorted[count - 1].chainage) - firstChainage, xs = sorted.map((section, i) => span > 0 ? -55 + (num(section.chainage) - firstChainage) / span * 110 : -55 + i * 110 / (count - 1)), width = 13
  const center = riverCenterAt
  const current = sorted.map(s => num(s.level, base)), crest = sorted.map(s => num(s.crest, top)), warn = sorted.map(s => num(s.warn, base)), flows = sorted.map(s => num(s.flow))
  const averageFlow = flows.reduce((sum, value) => sum + value, 0) / Math.max(1, flows.length)

  const floor = new THREE.Mesh(new THREE.BoxGeometry(145, 2.6, 108), material(0x0f2840)); floor.position.y = -1.78; floor.receiveShadow = true; initial.add(floor)
  // Layered floodplain, distant foothills, town blocks, storage gate and two road bridges.
  for (const side of [-1, 1]) {
    addTerrainTile(initial, 0, side * 38, 136, 34, side * 1.7, side < 0 ? 0x133248 : 0x173b52)
    // Layered toe berm and floodplain terraces follow the sinuous river alignment.
    for (let i = 0; i < xs.length; i++) {
      const x = xs[i], bankZ = center(x) + side * 18.4
      const berm = new THREE.Mesh(new THREE.BoxGeometry(110 / (count - 1) + .25, 1.35, 2.1), material(0x2d485e)); berm.position.set(x, .12, bankZ); berm.rotation.y = Math.sin(x * .075) * .035; berm.receiveShadow = true; initial.add(berm)
      const cap = new THREE.Mesh(new THREE.BoxGeometry(110 / (count - 1) + .28, .16, 2.3), material(0x1d4a5c)); cap.position.set(x, .87, bankZ); initial.add(cap)
    }
    for (let i = 0; i < 9; i += 1) {
      const x = -50 + i * 12.5, z = side * (24 + (i % 3) * 1.8) + center(x)
      const terrace = new THREE.Mesh(new THREE.BoxGeometry(10, 0.28, 5.5), material(i % 2 ? 0x194359 : 0x133548)); terrace.position.set(x, 0.85 + (i % 3) * 0.18, z); terrace.castShadow = true; initial.add(terrace)
      if (i % 2 === 0) { const tree = new THREE.Mesh(new THREE.ConeGeometry(0.8, 2.2, 7), material(0x1b4e5a)); tree.position.set(x, 1.6, z + side * 2.5); initial.add(tree) }
    }
  }
  for (let i = 0; i < 14; i += 1) {
    const x = -37 + i * 5.5, z = (i % 2 ? 1 : -1) * (32 + (i % 3) * 2), h = 2.2 + (i % 4) * 0.65
    const house = new THREE.Mesh(new THREE.BoxGeometry(2.8, h, 2.6), material([0xb2c4d4, 0xc2d2df, 0xd1dde6][i % 3])); house.position.set(x, h / 2, z); house.castShadow = true; initial.add(house)
    const roof = new THREE.Mesh(new THREE.ConeGeometry(1.9, 1.05, 4), material(0x354d63)); roof.position.set(x, h + 0.45, z); roof.rotation.y = Math.PI / 4; initial.add(roof)
  }
  addBridge(initial, -20, center(-20), -0.24, Math.max(...crest.map(v => heightAt(v, base, scale))) + 1.7, engine.lowGpu); addBridge(initial, 27, center(27), .22, Math.max(...crest.map(v => heightAt(v, base, scale))) + 1.7, engine.lowGpu)
  addHydrometricStation(initial, -37, center(-37), heightAt(sectionAt(xs, crest, -37), base, scale), engine.lowGpu)
  const gate = new THREE.Group(); gate.position.set(4, 0, 28); initial.add(gate)
  const gateWall = new THREE.Mesh(new THREE.BoxGeometry(14, 2, 2), material(0xb9bbb4)); gateWall.position.y = 1; gate.add(gateWall)
  for (let i = -2; i <= 2; i += 1) { const pier = new THREE.Mesh(new THREE.BoxGeometry(0.25, 3.6, 0.35), material(0xe1e0d6)); pier.position.set(i * 2.5, 2.3, 0); gate.add(pier) }
  const pond = new THREE.Mesh(new THREE.PlaneGeometry(24, 16), material(0x4e8e83, { transparent: true, opacity: 0.8, side: THREE.DoubleSide })); pond.rotation.x = -Math.PI / 2; pond.position.set(2, 0.08, 13); gate.add(pond)
  const bedPositions = [], bedIndices = []
  xs.forEach((x, i) => { for (let j = 0; j < 9; j += 1) { const across = j / 8; bedPositions.push(x, 0.62 + Math.sin(across * Math.PI) * 0.16 + i * 0.003, (across - 0.5) * width + center(x)); if (i && j) { const a = i * 9 + j, b = a - 9; bedIndices.push(a, b, a - 1, b, b - 1, a - 1) } } })
  const bedGeo = new THREE.BufferGeometry(); bedGeo.setAttribute('position', new THREE.Float32BufferAttribute(bedPositions, 3)); bedGeo.setIndex(bedIndices); bedGeo.computeVertexNormals()
  const bed = new THREE.Mesh(bedGeo, material(P.sand, { side: THREE.DoubleSide })); bed.receiveShadow = true; initial.add(bed)
  addBank(initial, xs, -1, crest, base, scale, width, engine.lowGpu); addBank(initial, xs, 1, crest, base, scale, width, engine.lowGpu)
  const water = addWaterSurface(initial, xs, current, base, scale, P.clarified, 0.88, true, engine.lowGpu)
  // Narrow/deep thalweg with shallow margins follows section chainage and the meander centerline.
  const channelEdge = new THREE.Mesh(new THREE.TubeGeometry(riverCurve, 180, .09, 6, false), material(0x224b63)); channelEdge.position.y = .67; initial.add(channelEdge)
  const tint = water.mesh.geometry.getAttribute('color'), cool = new THREE.Color(0x287a95), warm = new THREE.Color(0xe4ae64), alert = new THREE.Color(0xd35b41), waterColor = new THREE.Color()
  // Longitudinal flood-crest gradient is derived exclusively from model sections.
  for (let i = 0; i < tint.count; i++) {
    const x = water.mesh.geometry.attributes.position.getX(i), level = sectionAt(xs, current, x), warning = sectionAt(xs, warn, x), bank = sectionAt(xs, crest, x)
    const severity = clamp((level - warning) / Math.max(.25, bank - warning), 0, 1), across = (i % (water.cols + 1)) / water.cols
    waterColor.copy(cool).lerp(warm, clamp(1 - (warning - level) / Math.max(.5, bank - warning), 0, 1) * .65).lerp(alert, severity).multiplyScalar(.78 + .22 * Math.sin(across * Math.PI))
    tint.setXYZ(i, waterColor.r, waterColor.g, waterColor.b)
  }
  tint.needsUpdate = true

  for (const [levels, color] of [[warn, P.yellow], [crest, P.red]]) for (const side of [-1, 1]) {
    addLine(initial, xs.map((x, i) => new THREE.Vector3(x, heightAt(levels[i], base, scale), side * (width / 2 + 5.2) + center(x))), color, 0.88)
  }
  const labels = [], effects = []
  // Flow ripples pulse down the modeled channel; crest position follows time, not synthetic forecasts.
  const rippleMaterial = material(0x9ae9ef, { transparent: true, opacity: .55, depthWrite: false, emissive: 0x247d9d, emissiveIntensity: .35 })
  const ripples = Array.from({ length: Math.min(9, Math.max(4, count)) }, (_, i) => {
    const mesh = new THREE.Mesh(new THREE.TorusGeometry(.48, .025, 5, 28), rippleMaterial)
    mesh.rotation.x = -Math.PI / 2; mesh.position.y = 0.92; mesh.userData.phase = i / Math.min(9, Math.max(4, count)); initial.add(mesh); return mesh
  })
  const flowArrows = [], arrowShape = new THREE.Shape()
  arrowShape.moveTo(-.8, -.14); arrowShape.lineTo(.05, -.14); arrowShape.lineTo(.05, -.42); arrowShape.lineTo(.85, 0); arrowShape.lineTo(.05, .42); arrowShape.lineTo(.05, .14); arrowShape.lineTo(-.8, .14); arrowShape.closePath()
  const arrowGeometry = new THREE.ShapeGeometry(arrowShape); arrowGeometry.rotateX(-Math.PI / 2)
  const arrowMaterial = new THREE.MeshBasicMaterial({ color: 0xd4f4ed, side: THREE.DoubleSide, transparent: true, opacity: .8, depthWrite: false })
  for (let i = 0; i < (engine.lowGpu ? 9 : 18); i++) { const arrow = new THREE.Mesh(arrowGeometry, arrowMaterial); arrow.name = '模型流速箭头'; arrow.userData.phase = i / (engine.lowGpu ? 9 : 18); arrow.renderOrder = 5; initial.add(arrow); flowArrows.push(arrow) }
  sorted.forEach((section, i) => tasks.push({ name: '断面标尺 ' + (section.name || i + 1), priority: 2, build: () => {
    const x = xs[i], z = center(x), crestY = heightAt(crest[i], base, scale)
    const pole = new THREE.Mesh(new THREE.CylinderGeometry(0.09, 0.13, Math.max(1, crestY - 0.62), 10), material(P.steelLight, { metalness: 0.42 })); pole.position.set(x, 0.62 + Math.max(1, crestY - 0.62) / 2, z); pole.castShadow = true; group.add(pole)
    const ruler = new THREE.Mesh(new THREE.BoxGeometry(0.22, Math.max(1.1, crestY - 0.9), 0.18), material(P.white, { emissive: P.cyan, emissiveIntensity: 0.18 })); ruler.position.set(x, 0.68 + Math.max(1.1, crestY - 0.9) / 2, z + 0.24); group.add(ruler)
    const crestSign = new THREE.Mesh(new THREE.BoxGeometry(1.4, 0.48, 0.12), material(P.red, { emissive: P.red, emissiveIntensity: 0.22 })); crestSign.position.set(x, crestY + 0.52, z); group.add(crestSign)
    return null
  } }))
  sorted.forEach((section, i) => tasks.push({ name: '断面预警光环与标签 ' + (section.name || i + 1), priority: 3, build: () => {
    const x = xs[i], z = center(x), crestY = heightAt(crest[i], base, scale), levelY = heightAt(current[i], base, scale)
    const beacon = WaterEffects.createBeaconRing({ radius: 0.72, height: 0.12, color: current[i] >= crest[i] ? P.red : P.orange })
    beacon.group.position.set(x, levelY + 0.12, z); group.add(beacon.group); effects.push({ beacon, section: i, baseY: levelY + 0.12 })
    const level = current[i], uncertainty = num(section.uncertainty?.waterLevelM)
    labels.push({ id: 'flood-section-' + section.id, html: '<b>' + safe(section.name || ('断面 ' + (i + 1))) + '</b><br><span>水位 ' + level.toFixed(2) + ' ±' + uncertainty.toFixed(2) + ' m · 流量 ' + flows[i].toFixed(1) + ' m³/s</span>', anchor: new THREE.Vector3(x, crestY + 1, z), priority: 2, cls: level >= warn[i] ? 'flood3d-label-alert' : 'flood3d-label-normal' })
    engine.setLabels?.(labels)
    return null
  } }))
  // Flow ribbon supplies moving directional marks over the channel.
  tasks.push({ name: '模型断面流向标记', priority: 3, build: () => {
    const flow = WaterEffects.createFlowRibbon(xs.map((x, i) => [x, heightAt(current[i], base, scale) + .07, center(x)]), { width: 0.62, color: P.effluent, arrowColor: P.white, speed: clamp(averageFlow / 220, 0.18, 0.85), yOffset: 0 })
    group.add(flow.mesh); effects.push({ flow })
    return null
  } })
  tasks.push({ name: '暴雨云雨氛围', priority: 3, build: () => {
    const weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [128, 96], height: 38, count: engine.lowGpu ? 36 : 240 })
    weather?.group?.removeFromParent()
    if (weather?.group) group.add(weather.group)
    effects.push({ weather })
    return weather?.group || null
  } })
  const viewMap = {
    all: VIEWS.all,
    upstream: { ...VIEWS.upstream, target: [xs[0], 2, center(xs[0])] },
    reach: (() => { const ix = Math.max(0, current.findIndex((v, i) => v >= warn[i])); return { ...VIEWS.reach, pos: [xs[ix] + 13, 20, center(xs[ix]) + 31], target: [xs[ix], 2, center(xs[ix])] } })(),
  }
  engine.setViews?.(viewMap)
  engine.setLabels?.(labels)
  engine.goView?.(view, true)
  let lastTick = engine.t || 0
  engine.setTick?.(t => {
    const elapsed = t - lastTick
    if (elapsed < (engine.lowGpu || engine._controlsMoving || engine.animations?.length ? 1 / 12 : 1 / 24)) return
    lastTick = t
    const rain = Number(stormRefs?.rain?.current) || 0
    water.update(t)
    ripples.forEach(mesh => {
      const along = (mesh.userData.phase + (t * clamp(averageFlow / 1000, .025, .11))) % 1
      const x = lerp(xs[0], xs[xs.length - 1], along), section = clamp(Math.round(along * (count - 1)), 0, count - 1)
      const speedScale = clamp(flows[section] / Math.max(1, averageFlow), .7, 1.5)
      mesh.position.set(x, heightAt(sectionAt(xs, current, x), base, scale) + .06, center(x)); mesh.scale.setScalar(.65 + speedScale * .16 + Math.sin(t * 2 + along * 8) * .04)
      mesh.material.opacity = .35 + .2 * speedScale
    })
    for (const arrow of flowArrows) {
      const x = lerp(xs[0], xs[xs.length - 1], (arrow.userData.phase + t * clamp(averageFlow / 12000, .008, .035)) % 1)
      const speed = sectionAt(xs, flows, x) / Math.max(1, averageFlow), z = center(x)
      arrow.position.set(x, heightAt(sectionAt(xs, current, x), base, scale) + .13, z)
      arrow.rotation.y = -Math.atan2(center(x + .2) - z, .2); arrow.scale.setScalar(clamp(speed, .65, 1.5))
    }
    water.mesh.material.emissive.set(current.some((value, i) => value >= warn[i]) ? P.red : P.clarified)
    water.mesh.material.emissiveIntensity = 0.1
    for (const item of effects) {
      if (item.beacon) item.beacon.update(t, current[item.section] >= warn[item.section])
      item.weather?.update?.(t, elapsed, clamp(rain / 100, 0, 1))
      item.flow?.update(elapsed)
    }

  })
  return () => {
    engine.setTick?.(null)
    engine.setLabels?.([])
    group.removeFromParent()
    effects.forEach(item => { item.beacon?.group.removeFromParent(); item.flow?.mesh.removeFromParent() })
    const geometries = new Set(), materials = new Set([rippleMaterial])
    group.traverse(obj => { if (obj.geometry) geometries.add(obj.geometry); for (const mat of [obj.material].flat()) if (mat) materials.add(mat) })
    geometries.forEach(geometry => geometry.dispose()); materials.forEach(mat => mat.dispose())
    effects.forEach(item => { item.beacon?.dispose?.(); item.flow?.dispose?.(); item.weather?.dispose?.() })
  }
}

export default function FloodRouting3D({ profileData, hour, onHourChange, river }) {
  const timerRef = useRef(null)
  const storm = useStormSim()
  const stormRain = Number(storm?.state?.rainMmH ?? 0)
  const stormRef = useRef(stormRain); stormRef.current = stormRain
  const themeRef = useRef('day')
  const [theme, setTheme] = useState(() => { try { return sessionStorage.getItem('sw-platform:twin3d-theme:v1') === 'night' ? 'night' : 'day' } catch { return 'day' } })
  themeRef.current = theme
  const [engine, setEngine] = useState(null), [localHour, setLocalHour] = useState(hour ?? 0), [view, setView] = useState('all'), [playing, setPlaying] = useState(false), [labelsOn, setLabelsOn] = useState(true), [loadProgress, setLoadProgress] = useState(0), [explodeOpen, setExplodeOpen] = useState(false)
  const viewRef = useRef(view)
  viewRef.current = view
  const sections = useMemo(() => (Array.isArray(profileData?.sections) ? profileData.sections : []).filter(s => s && Number.isFinite(Number(s.chainage))), [profileData?.sections])
  const shownHour = hour == null ? localHour : num(hour)
  const changeHour = useCallback(next => { setLocalHour(next); onHourChange?.(next) }, [onHourChange])
  const ready = useCallback(value => { if (value) { value.setViews?.(VIEWS); value.goView?.(viewRef.current || 'all', true) } setEngine(value) }, [])
  useEffect(() => { if (hour != null) setLocalHour(num(hour)) }, [hour])
  useEffect(() => {
    const onTheme = event => { const value = event.detail?.mode ?? event.detail?.theme ?? event.detail; setTheme(/night|dark/i.test(String(value)) ? 'night' : 'day') }
    window.addEventListener('sw:twin3d-theme', onTheme)
    return () => window.removeEventListener('sw:twin3d-theme', onTheme)
  }, [])
  useEffect(() => {
    if (!engine || engine.disposed) return
    const night = theme === 'night', background = night ? 0x040b16 : 0x0b1f38
    engine.scene.background = new THREE.Color(background)
    engine.scene.fog = new THREE.Fog(background, night ? 80 : 100, night ? 175 : 205)
    engine.sun.color.setHex(night ? 0x8da9d5 : 0xfff0d6); engine.sun.intensity = night ? 0.5 : 2.1
    engine.hemi.color.setHex(night ? 0x809cc8 : 0xdaf2ff); engine.hemi.groundColor.setHex(night ? 0x172c42 : 0x1b374e); engine.hemi.intensity = night ? 0.6 : 1.35
    engine.refreshShadow?.(); engine.markActive(100)
  }, [engine, theme])
  useEffect(() => {
    if (!playing) return undefined
    const index = HOURS.indexOf(shownHour)
    timerRef.current = window.setInterval(() => changeHour(HOURS[(Math.max(0, index) + 1) % HOURS.length]), 1600)
    return () => window.clearInterval(timerRef.current)
  }, [playing, shownHour, changeHour])
  useEffect(() => {
    if (!engine || sections.length < 2) return undefined
    setLoadProgress(0)
    const tasks = [{ name: '河道底板与核心水网', priority: 1, build: () => null }]
    const dispose = makeScene(engine, sections, viewRef.current, tasks, { rain: stormRef, theme: themeRef })
    const loader = engine.mountProgressive(tasks, { root: tasks.root || engine.root, onePerFrame: true, onProgress: progress => { setLoadProgress(progress.pct); engine.markActive?.() }, onDone: () => { if (tasks.root) tasks.root.visible = true; engine.goView?.(viewRef.current || 'all', true); engine.markActive?.(800); setLoadProgress(1) } })
    return () => { loader.cancel(); dispose() }
  }, [engine, sections])
  useEffect(() => { engine?.setLabelsVisible?.(labelsOn) }, [engine, labelsOn])
  useEffect(() => { engine?.markActive?.(1200) }, [engine, stormRain])
  const toolbar = <div className="flood3d-toolbar">
    <button type="button" className={'flood3d-tool ' + (labelsOn ? 'on' : '')} onClick={() => { setLabelsOn(v => !v); engine?.setLabelsVisible?.(!labelsOn) }}>断面标牌</button>
    <button type="button" className="flood3d-tool" onClick={() => engine?.setThemeMode?.(theme === 'day' ? 'night' : 'day')}>{theme === 'day' ? '☾ 夜景' : '☀ 白昼'}</button>
  </div>
  if (profileData?.reason || sections.length < 2) return <div className="flood3d-empty"><span className="flood3d-empty-icon">≈</span><b>当前没有可用的模型断面结果</b><small>{profileData?.reason || '至少需要两个有效的预计算模型断面才能构建洪水演进沙盘。'}</small></div>
  return <section className={'flood3d-shell ' + theme} aria-label="三维洪水演进沙盘">
    <TwinCanvas engineOpts={{ background: 0x0b1f38 }} introScene="floodRoute" explodeScene="flood_route" explodeOpen={explodeOpen} onExplodeOpenChange={setExplodeOpen} className="flood3d-canvas-host" activeView={view} onView={setView} views={VIEWS} labelsOn={labelsOn} onLabelsOn={setLabelsOn} extraTools={toolbar} loadProgress={loadProgress} legend={<div className="flood3d-legend"><span><i className="water" />模型断面水位</span><span><i className="warn" />警戒水位</span><span><i className="keep" />保证水位</span></div>} onEngineReady={ready}>
      <div className="flood3d-heading"><span className="flood3d-live"><i /> 三维演进沙盘</span><b>{river || profileData?.river || '流域河道'}</b><small>{profileData?.at || ('模型时刻 +' + shownHour + ' h')} · 暴雨 {stormRain} mm/h</small><em>{profileData?.modelName || '模型结果'} · {profileData?.version || '—'} · 计算于 {profileData?.calculatedAt || '—'} · {profileData?.source || '—'} · {profileData?.assessment ? '考核口径' : '非考核'}</em><div data-blockers="" style={{ pointerEvents: 'auto', marginTop: 4 }}><ModelBreakdownTrigger compact active={explodeOpen} label={explodeOpen ? '收起拆解' : '模型组成 / 拆解'} onClick={() => setExplodeOpen(v => !v)} /></div></div>
      <div className="flood3d-storm" data-blockers=""><StormSimBar scope="hydro" compact /></div>
    </TwinCanvas>
    <div className="flood3d-controls"><button type="button" className={'flood3d-play ' + (playing ? 'on' : '')} onClick={() => setPlaying(v => !v)}>{playing ? 'Ⅱ 暂停' : '▶ 推演播放'}</button><div className="flood3d-timeline">{HOURS.map(value => <button type="button" key={value} className={shownHour === value ? 'on' : ''} onClick={() => { changeHour(value); setPlaying(false) }}><span>{value === 0 ? '现在' : (value > 0 ? '+' : '−') + Math.abs(value) + 'h'}</span><i /></button>)}</div><span className="flood3d-river-name">{river || profileData?.river || '流域河道'}</span></div>
  </section>
}
