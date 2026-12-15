import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects } from '../../../components/twin3d'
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
const riverCenterAt = x => riverCurve.getPointAt(clamp((x + 55) / 112, 0, 1)).z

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

function addBridge(group, x, z, angle = 0) {
  const bridge = new THREE.Group(); bridge.position.set(x, 4.5, z); bridge.rotation.y = angle; group.add(bridge)
  const deck = new THREE.Mesh(new THREE.BoxGeometry(3.8, 0.55, 24), material(0xb8b9b2)); deck.castShadow = true; bridge.add(deck)
  const road = new THREE.Mesh(new THREE.BoxGeometry(3.5, 0.12, 19), material(0x394448)); road.position.y = 0.34; bridge.add(road)
  for (const z0 of [-8, 0, 8]) { const pier = new THREE.Mesh(new THREE.BoxGeometry(0.7, 5, 0.8), material(0x9fa6a2)); pier.position.set(0, -2.7, z0); pier.castShadow = true; bridge.add(pier) }
  for (const side of [-1, 1]) { const rail = new THREE.Mesh(new THREE.BoxGeometry(0.12, 0.55, 20), material(0xd2d3cc)); rail.position.set(side * 1.78, 0.65, 0); bridge.add(rail) }
  for (const z0 of [-7, 7]) { const lamp = new THREE.Mesh(new THREE.BoxGeometry(0.12, 1.1, 0.12), material(0xe3d9b7, { emissive: 0xffd277, emissiveIntensity: 0.3 })); lamp.position.set(1.25, 0.9, z0); bridge.add(lamp) }
}

function addBank(group, xs, side, crests, base, scale, channelWidth) {
  const positions = [], colors = [], indices = [], strips = 8
  xs.forEach((x, i) => {
    const crestY = heightAt(crests[i], base, scale), outerZ = side * (channelWidth / 2 + 3.8)
    for (let j = 0; j <= strips; j += 1) {
      const t = j / strips, z = lerp(side * (channelWidth / 2 - 0.2), outerZ, t) + Math.sin(x * 0.075) * 1.35
      const y = lerp(0.72, crestY, t) + Math.sin(t * Math.PI) * 0.36
      positions.push(x, y, z)
      const c = new THREE.Color(t < 0.47 ? P.grass : P.concrete)
      if (t > 0.76 && t < 0.82) c.set(P.yellow)
      if (t >= 0.82 && t < 0.88) c.set(P.red)
      colors.push(c.r, c.g, c.b)
      if (i && j) { const a = i * (strips + 1) + j, b = a - strips - 1; indices.push(a, b, a - 1, b, b - 1, a - 1) }
    }
  })
  const geometry = new THREE.BufferGeometry()
  geometry.setAttribute('position', new THREE.Float32BufferAttribute(positions, 3)); geometry.setAttribute('color', new THREE.Float32BufferAttribute(colors, 3)); geometry.setIndex(indices); geometry.computeVertexNormals()
  const bank = new THREE.Mesh(geometry, new THREE.MeshStandardMaterial({ vertexColors: true, roughness: 0.9, side: THREE.DoubleSide }))
  bank.castShadow = true; bank.receiveShadow = true; group.add(bank)
}

function addWaterSurface(group, xs, levels, base, scale, color, opacity, animated = false) {
  const rows = Math.max(40, (xs.length - 1) * 12), cols = 20, positions = [], colors = [], uvs = [], indices = []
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
  mesh.renderOrder = opacity < 0.55 ? 4 : 3; group.add(mesh)
  if (animated) {
    const attr = geometry.getAttribute('position'), baseHeights = Float32Array.from({ length: attr.count }, (_, i) => attr.getY(i))
    let lastNormals = 0
    return { mesh, rows, update: (t, rise = 0) => { for (let i = 0; i < attr.count; i += 1) { const x = attr.getX(i), z = attr.getZ(i); const along = clamp((x + 55) / 110, 0, 1), front = (t * 0.07) % 1, crest = rise * Math.exp(-Math.pow((along - front) * 7, 2)); attr.setY(i, baseHeights[i] + crest + Math.sin(x * 0.19 + z * 0.7 + t * 1.4) * 0.014) }; attr.needsUpdate = true; if (Math.abs(t - lastNormals) >= 0.3) { geometry.computeVertexNormals(); lastNormals = t } } }
  }
  return { mesh, rows, update: () => {} }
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
  const scale = clamp(7 / Math.max(1.4, top - base), 0.72, 5.2), xs = sorted.map((_, i) => -55 + i * 110 / (count - 1)), width = 13
  const center = riverCenterAt
  const current = sorted.map(s => num(s.level, base)), crest = sorted.map(s => num(s.crest, top)), warn = sorted.map(s => num(s.warn, base)), flows = sorted.map(s => num(s.flow))
  const averageFlow = flows.reduce((sum, value) => sum + value, 0) / Math.max(1, flows.length)

  const floor = new THREE.Mesh(new THREE.PlaneGeometry(145, 108), material(0x748454)); floor.rotation.x = -Math.PI / 2; floor.position.y = -0.48; floor.receiveShadow = true; initial.add(floor)
  // Layered floodplain, distant foothills, town blocks, storage gate and two road bridges.
  for (const side of [-1, 1]) {
    addTerrainTile(initial, 0, side * 38, 136, 34, side * 1.7, side < 0 ? 0x607a50 : 0x6b8052)
    for (let i = 0; i < 9; i += 1) {
      const x = -50 + i * 12.5, z = side * (15 + (i % 3) * 1.8)
      const terrace = new THREE.Mesh(new THREE.BoxGeometry(10, 0.28, 5.5), material(i % 2 ? 0x82965b : 0x657d4d)); terrace.position.set(x, 0.85 + (i % 3) * 0.18, z); terrace.castShadow = true; initial.add(terrace)
      if (i % 2 === 0) { const tree = new THREE.Mesh(new THREE.ConeGeometry(0.8, 2.2, 7), material(0x426b45)); tree.position.set(x, 1.6, side * (z + 2.5)); initial.add(tree) }
    }
  }
  for (let i = 0; i < 14; i += 1) {
    const x = -37 + i * 5.5, z = (i % 2 ? 1 : -1) * (18 + (i % 3) * 2), h = 2.2 + (i % 4) * 0.65
    const house = new THREE.Mesh(new THREE.BoxGeometry(2.8, h, 2.6), material([0xc8b89b, 0xb7c4b1, 0xc8d0c7][i % 3])); house.position.set(x, h / 2, z); house.castShadow = true; initial.add(house)
    const roof = new THREE.Mesh(new THREE.ConeGeometry(1.9, 1.05, 4), material(0x8f6550)); roof.position.set(x, h + 0.45, z); roof.rotation.y = Math.PI / 4; initial.add(roof)
  }
  addBridge(initial, -20, 0.3, -0.24); addBridge(initial, 27, -0.6, 0.22)
  const gate = new THREE.Group(); gate.position.set(4, 0, 28); initial.add(gate)
  const gateWall = new THREE.Mesh(new THREE.BoxGeometry(14, 2, 2), material(0xb9bbb4)); gateWall.position.y = 1; gate.add(gateWall)
  for (let i = -2; i <= 2; i += 1) { const pier = new THREE.Mesh(new THREE.BoxGeometry(0.25, 3.6, 0.35), material(0xe1e0d6)); pier.position.set(i * 2.5, 2.3, 0); gate.add(pier) }
  const pond = new THREE.Mesh(new THREE.PlaneGeometry(24, 16), material(0x4e8e83, { transparent: true, opacity: 0.8, side: THREE.DoubleSide })); pond.rotation.x = -Math.PI / 2; pond.position.set(2, 0.08, 13); gate.add(pond)
  const bedPositions = [], bedIndices = []
  xs.forEach((x, i) => { for (let j = 0; j < 9; j += 1) { const across = j / 8; bedPositions.push(x, 0.62 + Math.sin(across * Math.PI) * 0.16 + i * 0.003, (across - 0.5) * width + center(x)); if (i && j) { const a = i * 9 + j, b = a - 9; bedIndices.push(a, b, a - 1, b, b - 1, a - 1) } } })
  const bedGeo = new THREE.BufferGeometry(); bedGeo.setAttribute('position', new THREE.Float32BufferAttribute(bedPositions, 3)); bedGeo.setIndex(bedIndices); bedGeo.computeVertexNormals()
  const bed = new THREE.Mesh(bedGeo, material(P.sand, { side: THREE.DoubleSide })); bed.receiveShadow = true; initial.add(bed)
  addBank(initial, xs, -1, crest, base, scale, width); addBank(initial, xs, 1, crest, base, scale, width)
  const water = addWaterSurface(initial, xs, current, base, scale, P.clarified, 0.88, true)
  const tint = water.mesh.geometry.getAttribute('color')
  for (let i = 0; i < tint.count; i += 1) { const section = clamp(Math.round(Math.floor(i / 21) / water.rows * (count - 1)), 0, count - 1); if (current[section] >= warn[section]) tint.setXYZ(i, 0.95, 0.32, 0.12) }
  tint.needsUpdate = true

  for (const [levels, color] of [[warn, P.yellow], [crest, P.red]]) for (const side of [-1, 1]) {
    addLine(initial, xs.map((x, i) => new THREE.Vector3(x, heightAt(levels[i], base, scale), side * (width / 2 + 3.8) + center(x))), color, 0.88)
  }
  const labels = [], effects = []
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
    const flow = WaterEffects.createFlowRibbon(xs.map(x => [x, 0.92, center(x)]), { width: 0.34, color: P.effluent, arrowColor: P.white, speed: clamp(averageFlow / 220, 0.18, 0.85), yOffset: 0 })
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
    water.update(t, clamp(rain / 100, 0, 1) * 0.7)
    water.mesh.material.emissive.set(rain > 35 || current.some((value, i) => value >= warn[i]) ? P.red : P.clarified)
    water.mesh.material.emissiveIntensity = 0.1 + (rain > 35 ? 0.35 + Math.max(0, Math.sin(t * 5)) * 0.45 : 0)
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
    group.traverse(obj => { obj.geometry?.dispose?.(); if (Array.isArray(obj.material)) obj.material.forEach(m => m.dispose()); else obj.material?.dispose?.() })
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
  const [engine, setEngine] = useState(null), [localHour, setLocalHour] = useState(hour ?? 0), [view, setView] = useState('all'), [playing, setPlaying] = useState(false), [labelsOn, setLabelsOn] = useState(true), [loadProgress, setLoadProgress] = useState(0)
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
    engine.hemi.color.setHex(night ? 0x809cc8 : 0xdaf2ff); engine.hemi.groundColor.setHex(night ? 0x172c42 : 0x728367); engine.hemi.intensity = night ? 0.6 : 1.35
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
    <TwinCanvas engineOpts={{ background: 0x0b1f38 }} introScene="floodRoute" className="flood3d-canvas-host" activeView={view} onView={setView} views={VIEWS} labelsOn={labelsOn} onLabelsOn={setLabelsOn} extraTools={toolbar} loadProgress={loadProgress} legend={<div className="flood3d-legend"><span><i className="water" />模型断面水位</span><span><i className="warn" />警戒水位</span><span><i className="keep" />保证水位</span></div>} onEngineReady={ready}>
      <div className="flood3d-heading"><span className="flood3d-live"><i /> 三维演进沙盘</span><b>{river || profileData?.river || '流域河道'}</b><small>{profileData?.at || ('模型时刻 +' + shownHour + ' h')} · 暴雨 {stormRain} mm/h</small><em>{profileData?.modelName || '模型结果'} · {profileData?.version || '—'} · 计算于 {profileData?.calculatedAt || '—'} · {profileData?.source || '—'} · {profileData?.assessment ? '考核口径' : '非考核'}</em></div>
      <div className="flood3d-storm" data-blockers=""><StormSimBar scope="hydro" compact /></div>
    </TwinCanvas>
    <div className="flood3d-controls"><button type="button" className={'flood3d-play ' + (playing ? 'on' : '')} onClick={() => setPlaying(v => !v)}>{playing ? 'Ⅱ 暂停' : '▶ 推演播放'}</button><div className="flood3d-timeline">{HOURS.map(value => <button type="button" key={value} className={shownHour === value ? 'on' : ''} onClick={() => { changeHour(value); setPlaying(false) }}><span>{value === 0 ? '现在' : (value > 0 ? '+' : '−') + Math.abs(value) + 'h'}</span><i /></button>)}</div><span className="flood3d-river-name">{river || profileData?.river || '流域河道'}</span></div>
  </section>
}
