import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
import './flood3d.css'

const HOURS = [-12, -6, 0, 6, 12, 24, 48, 72]
const EMPTY = Object.freeze([])
const VIEW_NAMES = { all: '全河段鸟瞰', upstream: '上游来水', reach: '重点超警河段' }
const VIEWS = {
  all: { pos: [0, 65, 99], target: [0, 2, 0], label: VIEW_NAMES.all },
  upstream: { pos: [-40, 31, 38], target: [-38, 2, 0], label: VIEW_NAMES.upstream },
  reach: { pos: [12, 20, 31], target: [0, 2, 0], label: VIEW_NAMES.reach },
}
const num = (value, fallback = 0) => value != null && value !== '' && Number.isFinite(Number(value)) ? Number(value) : fallback
const lerp = (a, b, t) => a + (b - a) * t
const clamp = (value, min, max) => Math.max(min, Math.min(max, value))
const safe = value => String(value ?? '').replace(/[&<>"']/g, ch => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[ch])
const heightAt = (value, base, scale) => 0.8 + (num(value, base) - base) * scale
const material = (color, extra = {}) => new THREE.MeshStandardMaterial({ color, roughness: 0.76, metalness: 0.04, ...extra })

function addLine(group, points, color, opacity = 1) {
  const line = new THREE.Line(new THREE.BufferGeometry().setFromPoints(points), new THREE.LineBasicMaterial({ color, transparent: opacity < 1, opacity }))
  line.frustumCulled = false
  group.add(line)
  return line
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
      const across = j / cols, z = (across - 0.5) * width + Math.sin(x * 0.075) * 1.35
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
    return { mesh, rows, update: (t, rise = 0) => { for (let i = 0; i < attr.count; i += 1) { const x = attr.getX(i), z = attr.getZ(i); attr.setY(i, baseHeights[i] + rise + Math.sin(x * 0.19 + z * 0.7 + t * 1.4) * 0.014) }; attr.needsUpdate = true; if (Math.abs(t - lastNormals) >= 0.3) { geometry.computeVertexNormals(); lastNormals = t } } }
  }
  return { mesh, rows, update: () => {} }
}

function makeScene(engine, sections, schemes, selectedScheme, compare, view, stormRef, tasks) {
  const sorted = [...sections].sort((a, b) => num(a.chainage) - num(b.chainage)), count = sorted.length
  if (count < 2 || !engine?.root) return () => {}
  const group = new THREE.Group(); group.name = 'flood-routing-scene'; group.visible = false; engine.root.add(group)
  const initial = new THREE.Group(); initial.name = 'flood-routing-core'; group.add(initial)
  tasks.root = group
  tasks[0] = { name: '河道底板与核心水网', priority: 1, build: () => initial }
  const base = Math.min(...sorted.flatMap(s => [num(s.level), num(s.warn, num(s.level)), num(s.crest, num(s.level))]))
  const top = Math.max(...sorted.map(s => Math.max(num(s.crest), num(s.fcPeak), num(s.warn), num(s.level))))
  const scale = clamp(7 / Math.max(1.4, top - base), 0.72, 5.2), xs = sorted.map((_, i) => -55 + i * 110 / (count - 1)), width = 13
  const center = x => Math.sin(x * 0.075) * 1.35
  const current = sorted.map(s => num(s.level, base)), crest = sorted.map(s => num(s.crest, top)), warn = sorted.map(s => num(s.warn, base)), forecast = sorted.map(s => num(s.fcPeak, num(s.level, base)))

  const floor = new THREE.Mesh(new THREE.BoxGeometry(128, 0.55, 52), M.graphite.clone()); floor.position.y = -0.2; floor.receiveShadow = true; initial.add(floor)
  const bedPositions = [], bedIndices = []
  xs.forEach((x, i) => { for (let j = 0; j < 9; j += 1) { const across = j / 8; bedPositions.push(x, 0.62 + Math.sin(across * Math.PI) * 0.16 + i * 0.003, (across - 0.5) * width + center(x)); if (i && j) { const a = i * 9 + j, b = a - 9; bedIndices.push(a, b, a - 1, b, b - 1, a - 1) } } })
  const bedGeo = new THREE.BufferGeometry(); bedGeo.setAttribute('position', new THREE.Float32BufferAttribute(bedPositions, 3)); bedGeo.setIndex(bedIndices); bedGeo.computeVertexNormals()
  const bed = new THREE.Mesh(bedGeo, material(P.sand, { side: THREE.DoubleSide })); bed.receiveShadow = true; initial.add(bed)
  addBank(initial, xs, -1, crest, base, scale, width); addBank(initial, xs, 1, crest, base, scale, width)
  const water = addWaterSurface(initial, xs, current, base, scale, P.clarified, 0.88, true)
  const tint = water.mesh.geometry.getAttribute('color')
  const normalTint = tint.array.slice(), forecasts = []
  for (let i = 0; i < tint.count; i += 1) { const section = clamp(Math.round(Math.floor(i / 21) / water.rows * (count - 1)), 0, count - 1); if (current[section] >= warn[section]) tint.setXYZ(i, 0.95, 0.32, 0.12) }
  tint.needsUpdate = true

  const keep = schemes.find(s => s.code === 'keep'), active = schemes.find(s => s.code === selectedScheme)
  const delta = keep && active && active.code !== 'keep' ? num(active.maxLevel) - num(keep.maxLevel) : 0
  if (compare) {
    tasks.push({ name: '洪峰预演对比水面', priority: 2, build: () => { forecasts.push(addWaterSurface(group, xs, forecast, base, scale, P.red, 0.23).mesh, addWaterSurface(group, xs, forecast.map(v => v + delta), base, scale, P.violet, 0.36).mesh); return null } })
  }
  for (const [levels, color] of [[warn, P.yellow], [crest, P.red]]) for (const side of [-1, 1]) {
    addLine(initial, xs.map((x, i) => new THREE.Vector3(x, heightAt(levels[i], base, scale), side * (width / 2 + 3.8) + center(x))), color, 0.88)
  }
  const labels = [], effects = []
  sorted.forEach((section, i) => tasks.push({ name: '断面标尺 ' + (section.name || i + 1), priority: 2, build: () => {
    const x = xs[i], z = center(x), crestY = heightAt(crest[i], base, scale)
    const pole = new THREE.Mesh(new THREE.CylinderGeometry(0.09, 0.13, Math.max(1, crestY - 0.62), 10), material(P.steelLight, { metalness: 0.42 })); pole.position.set(x, 0.62 + Math.max(1, crestY - 0.62) / 2, z); pole.castShadow = true; group.add(pole)
    const ruler = new THREE.Mesh(new THREE.BoxGeometry(0.22, Math.max(1.1, crestY - 0.9), 0.18), material(P.white, { emissive: P.cyan, emissiveIntensity: 0.18 })); ruler.position.set(x, 0.68 + Math.max(1.1, crestY - 0.9) / 2, z + 0.24); group.add(ruler)
    const crestSign = new THREE.Mesh(new THREE.BoxGeometry(1.12, 0.4, 0.12), material(P.navy, { emissive: P.blue, emissiveIntensity: 0.22 })); crestSign.position.set(x, crestY + 0.52, z); group.add(crestSign)
    return null
  } }))
  sorted.forEach((section, i) => tasks.push({ name: '断面预警光环与标签 ' + (section.name || i + 1), priority: 3, build: () => {
    const x = xs[i], z = center(x), crestY = heightAt(crest[i], base, scale), levelY = heightAt(current[i], base, scale)
    const beacon = WaterEffects.createBeaconRing({ radius: 0.72, height: 0.12, color: current[i] >= crest[i] ? P.red : P.orange })
    beacon.group.position.set(x, levelY + 0.12, z); group.add(beacon.group); effects.push({ beacon, section: i, baseY: levelY + 0.12 })
    const level = current[i] + num(stormRef.current?.hydraulics?.rainIntensity) * 1.4
    labels.push({ id: 'flood-section-' + section.id, html: '<b>' + safe(section.name || ('断面 ' + (i + 1))) + '</b><br><span>水位 ' + level.toFixed(2) + ' m · 警戒 ' + warn[i].toFixed(2) + ' m</span>', anchor: new THREE.Vector3(x, crestY + 1, z), priority: 2, cls: level >= warn[i] ? 'flood3d-label-alert' : 'flood3d-label-normal' })
    engine.setLabels?.(labels)
    return null
  } }))
  // Flow ribbon supplies moving directional marks over the channel.
  let weather = null, rain = null
  tasks.push({ name: '河道流光与河谷暴雨', priority: 3, build: () => {
    const flow = WaterEffects.createFlowRibbon(xs.map(x => [x, 0.92, center(x)]), { width: 0.34, color: P.effluent, arrowColor: P.white, speed: 0.45, yOffset: 0 })
    group.add(flow.mesh); effects.push({ flow })
    weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [130, 64], height: 34, count: engine.lowGpu ? 160 : 480 }) || null
    if (!weather) { rain = WaterEffects.createRainField({ count: engine.lowGpu ? 120 : 360, area: [130, 64], height: 34, color: P.effluentHi }); rain.points.position.y = 2; group.add(rain.points) }
    return null
  } })
  const viewMap = {
    all: VIEWS.all,
    upstream: { ...VIEWS.upstream, target: [xs[0], 2, center(xs[0])] },
    reach: (() => { const ix = Math.max(0, current.findIndex((v, i) => v >= warn[i])); return { ...VIEWS.reach, pos: [xs[ix] + 13, 20, center(xs[ix]) + 31], target: [xs[ix], 2, center(xs[ix])] } })(),
  }
  engine.setViews?.(viewMap)
  engine.setLabels?.(labels)
  engine.goView?.(view, true)
  let lastTick = engine.t || 0, lastRain = -1
  engine.setTick?.(t => {
    const elapsed = t - lastTick
    if (elapsed < (engine.lowGpu || engine._controlsMoving || engine.animations?.length ? 1 / 12 : 1 / 24)) return
    lastTick = t
    const intensity = clamp(num(stormRef.current?.hydraulics?.rainIntensity), 0, 1), rainLevel = intensity * 1.4
    water.update(t * (1 + intensity * 1.8), rainLevel * scale)
    forecasts.forEach(mesh => { mesh.position.y = rainLevel * scale })
    if (lastRain !== intensity) {
      lastRain = intensity
      for (let i = 0; i < tint.count; i++) { const at = clamp(Math.round(Math.floor(i / 21) / water.rows * (count - 1)), 0, count - 1); if (current[at] + rainLevel >= warn[at]) tint.setXYZ(i, 0.95, 0.32, 0.12); else tint.setXYZ(i, normalTint[i * 3], normalTint[i * 3 + 1], normalTint[i * 3 + 2]) }
      tint.needsUpdate = true
      labels.forEach((label, i) => { const level = current[i] + rainLevel; label.html = '<b>' + safe(sorted[i].name || ('断面 ' + (i + 1))) + '</b><br><span>水位 ' + level.toFixed(2) + ' m · 警戒 ' + warn[i].toFixed(2) + ' m</span>'; label.cls = level >= warn[i] ? 'flood3d-label-alert' : 'flood3d-label-normal' })
      engine.setLabels?.(labels)
    }
    water.mesh.material.emissive.set(current.some((value, i) => value + rainLevel >= warn[i]) ? P.red : P.clarified)
    if (rain) { rain.points.visible = intensity > 0; rain.update(elapsed, intensity) }
    weather?.update?.(t, elapsed, intensity)
    effects.forEach(item => {
      if (item.beacon) { const i = item.section, level = current[i] + rainLevel; item.beacon.setColor(level >= warn[i] ? P.red : P.orange); item.beacon.group.position.y = item.baseY + rainLevel * scale; item.beacon.update(t, level >= warn[i]) }
      item.flow?.update(elapsed * (1 + intensity * 1.8))
    })
  })
  return () => {
    engine.setTick?.(null)
    engine.setLabels?.([])
    group.removeFromParent()
    effects.forEach(item => { item.beacon?.group.removeFromParent(); item.flow?.mesh.removeFromParent() })
    rain?.points.removeFromParent()
    group.traverse(obj => { obj.geometry?.dispose?.(); if (Array.isArray(obj.material)) obj.material.forEach(m => m.dispose()); else obj.material?.dispose?.() })
    effects.forEach(item => { item.beacon?.dispose?.(); item.flow?.dispose?.() })
    rain?.dispose(); weather?.dispose?.()
  }
}

export default function FloodRouting3D({ profileData, rehearsalData, hour, onHourChange, river, scheme }) {
  const timerRef = useRef(null)
  const [engine, setEngine] = useState(null), [localHour, setLocalHour] = useState(hour ?? 0), [view, setView] = useState('all'), [compare, setCompare] = useState(true), [playing, setPlaying] = useState(false), [labelsOn, setLabelsOn] = useState(true), [loadProgress, setLoadProgress] = useState(0)
  const storm = useStormSim()
  const stormRef = useRef(storm)
  stormRef.current = storm
  const viewRef = useRef(view)
  viewRef.current = view
  const sections = useMemo(() => (Array.isArray(profileData?.sections) ? profileData.sections : []).filter(s => s && Number.isFinite(Number(s.chainage))), [profileData])
  const schemes = Array.isArray(rehearsalData?.schemes) ? rehearsalData.schemes : EMPTY
  const activeScheme = scheme || schemes.find(s => s.code !== 'keep')?.code || schemes[0]?.code || 'keep'
  const shownHour = hour == null ? localHour : num(hour)
  const changeHour = useCallback(next => { setLocalHour(next); onHourChange?.(next) }, [onHourChange])
  const ready = useCallback(value => setEngine(value), [])
  useEffect(() => { if (hour != null) setLocalHour(num(hour)) }, [hour])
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
    const dispose = makeScene(engine, sections, schemes, activeScheme, compare, viewRef.current, stormRef, tasks)
    const loader = engine.mountProgressive(tasks, { root: tasks.root || engine.root, onePerFrame: true, onProgress: progress => { setLoadProgress(progress.pct); engine.markActive?.() }, onDone: () => { if (tasks.root) tasks.root.visible = true; setLoadProgress(1) } })
    return () => { loader.cancel(); dispose() }
  }, [engine, sections, schemes, activeScheme, compare])
  useEffect(() => { engine?.setLabelsVisible?.(labelsOn) }, [engine, labelsOn])
  const toolbar = <div className="flood3d-toolbar">
    <button type="button" className={'flood3d-tool ' + (compare ? 'on' : '')} aria-pressed={compare} onClick={() => setCompare(v => !v)}><i className="f3d-compare-mark" />{compare ? '隐藏预演对比' : '叠显预演对比'}</button>
    <button type="button" className={'flood3d-tool ' + (labelsOn ? 'on' : '')} onClick={() => { setLabelsOn(v => !v); engine?.setLabelsVisible?.(!labelsOn) }}>断面标牌</button>
  </div>
  if (sections.length < 2) return <div className="flood3d-empty"><span className="flood3d-empty-icon">≈</span><b>当前河段暂无足够断面</b><small>至少需要两个有效断面才能构建洪水演进沙盘</small></div>
  return <section className="flood3d-shell" aria-label="三维洪水演进沙盘">
    <TwinCanvas introScene="floodRoute" className="flood3d-canvas-host" activeView={view} onView={setView} views={VIEWS} labelsOn={labelsOn} onLabelsOn={setLabelsOn} extraTools={toolbar} loadProgress={loadProgress} legend={<div className="flood3d-legend"><span><i className="water" />当前水位</span><span><i className="warn" />超警水面</span>{compare && <><span><i className="keep" />维持现状洪峰</span><span><i className="scheme" />当前方案水面</span></>}</div>} onEngineReady={ready}>
      <div data-blockers="" style={{ position: 'absolute', left: 0, right: 0, bottom: 52 }}><StormSimBar scope="hydro" compact /></div>
      <div className="flood3d-heading"><span className="flood3d-live"><i /> 三维演进沙盘</span><b>{river || profileData?.river || '流域河道'}</b><small>{profileData?.at || ('相对现在 ' + (shownHour > 0 ? '+' : '') + shownHour + ' h')}</small><em>堤顶随断面 crest 建模 · 河道约 110 m · {schemes.find(s => s.code === activeScheme)?.name || '未选择方案'}</em></div>
    </TwinCanvas>
    <div className="flood3d-controls"><button type="button" className={'flood3d-play ' + (playing ? 'on' : '')} onClick={() => setPlaying(v => !v)}>{playing ? 'Ⅱ 暂停' : '▶ 推演播放'}</button><div className="flood3d-timeline">{HOURS.map(value => <button type="button" key={value} className={shownHour === value ? 'on' : ''} onClick={() => { changeHour(value); setPlaying(false) }}><span>{value === 0 ? '现在' : (value > 0 ? '+' : '−') + Math.abs(value) + 'h'}</span><i /></button>)}</div><span className="flood3d-river-name">{river || profileData?.river || '流域河道'}</span></div>
  </section>
}
