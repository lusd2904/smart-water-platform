import React, { useCallback, useEffect, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects } from '../../../components/twin3d'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P, C } from '../../wwtp/twin3d/core/palette.js'
import './quality3d.css'

const STAGES = [
  { key: 'source', name: '原水水源', x: -20, color: P.influent },
  { key: 'factory', name: '水厂出厂', x: -10, color: P.clarified },
  { key: 'network', name: '市政管网', x: 0, color: P.effluent },
  { key: 'tank', name: '二次供水箱', x: 10, color: P.effluentHi },
  { key: 'tap', name: '终端龙头', x: 20, color: P.effluentHi },
]
const METRICS = { cl: { name: '余氯', unit: 'mg/L', color: P.run }, turb: { name: '浊度', unit: 'NTU', color: P.orange }, ph: { name: 'pH', unit: '', color: P.lineChem } }
const VIEWS = {
  all: { label: '全流程走廊', position: new THREE.Vector3(12, 33, 55), target: new THREE.Vector3(0, 1, 0) },
  factory: { label: '水厂至管网', position: new THREE.Vector3(1, 17, 26), target: new THREE.Vector3(-5, 1, 0) },
  tap: { label: '末端龙头', position: new THREE.Vector3(28, 12, 19), target: new THREE.Vector3(20, 1, 0) },
}
const EMPTY_POINTS = Object.freeze([]), EMPTY_LIMITS = Object.freeze({})
const valueOf = value => value == null || value === '' || !Number.isFinite(Number(value)) ? null : Number(value)
const display = value => valueOf(value) == null ? '--' : Number(value).toFixed(2)
const escape = value => String(value ?? '').replace(/[&<>"']/g, char => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[char]))

function stageOf(point) {
  const kind = point.stage || point.kind
  if (['source', 'raw', 'intake'].includes(kind)) return 'source'
  if (['tank', 'secondary', 'secondary_supply'].includes(kind)) return 'tank'
  return ['factory', 'network', 'tap'].includes(kind) ? kind : 'network'
}

function thresholds(point, limits) {
  const kind = stageOf(point)
  // 原水不套用饮用水余氯下限；采样点自身下限优先于类型限值。
  return {
    clMin: valueOf(point.clMin) ?? (kind === 'source' ? null : valueOf(kind === 'factory' ? limits.clFactory : limits.clTap)),
    turbMax: valueOf(limits.turb), phMin: valueOf(limits.phMin) ?? 6.5, phMax: valueOf(limits.phMax) ?? 8.5,
  }
}

function outOfRange(point, key, limits) {
  const value = valueOf(point[key]), range = thresholds(point, limits)
  if (value == null) return false
  if (key === 'cl') return range.clMin != null && value < range.clMin
  if (key === 'turb') return range.turbMax != null && value > range.turbMax
  return value < range.phMin || value > range.phMax
}

function alertOf(point, limits) {
  return Object.keys(METRICS).some(key => outOfRange(point, key, limits)) ? 'bad' : point.issues?.length ? 'issue' : null
}

function waterColor(point, key, limits) {
  const value = valueOf(point?.[key])
  if (value == null) return P.offline
  if (outOfRange(point, key, limits)) return P.fault
  const range = thresholds(point, limits)
  const ratio = key === 'cl' ? value / Math.max(0.3, (range.clMin || 0.05) * 3)
    : key === 'turb' ? 1 - value / Math.max(1, range.turbMax || 1)
      : 1 - Math.abs(value - (range.phMin + range.phMax) / 2) / 2
  return new THREE.Color(P.clarified).lerp(new THREE.Color(P.effluentHi), THREE.MathUtils.clamp(ratio, 0, 1)).getHex()
}

// PartBuilder 会克隆输入几何体；局部构建器同时回收原始几何，避免反复换指标时累积。
class CorridorBuilder extends PartBuilder {
  add(geometry, ...args) { try { return super.add(geometry, ...args) } finally { geometry.dispose() } }
}

function buildCorridor(engine, points, metric, limits, pickPoint) {
  const root = new THREE.Group(), effects = [], materials = new Set(), markers = [], labels = [], tasks = []; let selectedValue = null
  const groups = STAGES.map(stage => points.filter(point => stageOf(point) === stage.key))
  const rows = Math.max(1, ...groups.map(group => Math.ceil(group.length / 6)))
  const depth = Math.max(13, 9 + rows * 1.3)
  const material = (base, props = {}) => { const result = base.clone(); Object.assign(result, props); materials.add(result); return result }
  const steel = material(M.steel), concrete = material(M.concreteDark), chrome = material(M.chrome)
  const glass = material(M.glass, { opacity: 0.14, side: THREE.DoubleSide }), floor = material(M.graphite)
  const waterMaterials = STAGES.map(stage => material(M.waterClear, { color: new THREE.Color(stage.color), opacity: 0.58 }))
  const builders = new CorridorBuilder()
  builders.box(50, 0.35, depth, 0, -0.4, (depth - 10) / 2, floor)
  for (const z of [-3.4, 3.4]) {
    builders.box(48, 0.12, 0.12, 0, 0.1, z, steel)
    for (let x = -24; x <= 24; x += 4) builders.box(0.1, 0.7, 0.1, x, 0.2, z, steel)
  }
  builders.build(root, { cloneMaterials: false })
  const addEffect = (effect, group = root, type = 'flow') => { group.add(effect.mesh || effect.group); effects.push({ effect, type }); return effect }
  const means = groups.map(group => {
    const average = {}
    for (const key of Object.keys(METRICS)) { const values = group.map(point => valueOf(point[key])).filter(value => value != null); average[key] = values.length ? values.reduce((sum, value) => sum + value, 0) / values.length : null }
    return average
  })

  STAGES.forEach((stage, i) => tasks.push({ name: '全流程工段 ' + stage.name, build: () => {
    const group = new THREE.Group(), builder = new CorridorBuilder()
    group.position.x = stage.x; root.add(group)
    const first = groups[i][0]
    if (first) group.userData.__pickMeta = first
    const accent = material(M.blue, { color: new THREE.Color(stage.color) })
    builder.box(7.6, 0.22, 5.3, 0, 0, 0, concrete)
    // 三面玻璃与开敞正立面，保留内部处理设备和水体的剖面视线。
    builder.box(7.5, 3.2, 0.05, 0, 0.25, -2.6, glass)
    for (const x of [-3.7, 3.7]) builder.box(0.05, 3.2, 5.2, x, 0.25, 0, glass)
    for (const x of [-3.7, 3.7]) for (const z of [-2.6, 2.6]) builder.box(0.09, 3.5, 0.09, x, 0.23, z, steel)
    builder.box(7.5, 0.1, 0.1, 0, 3.7, -2.6, steel)
    if (i === 0) {
      builder.box(5.4, 0.25, 3.7, 0, 0.3, 0, concrete)
      for (const x of [-2.6, 2.6]) builder.box(0.16, 1.1, 3.7, x, 0.4, 0, concrete)
      builder.box(5.4, 1.1, 0.16, 0, 0.4, -1.8, concrete)
      for (let x = -1.8; x <= 1.8; x += 0.45) builder.box(0.08, 1.05, 1.5, x, 0.5, 0, steel)
    } else if (i === 1) {
      for (const x of [-2, 0, 2]) { builder.cyl(0.63, 1.7, x, 1.2, -0.65, steel, 20); builder.cyl(0.67, 0.12, x, 2.08, -0.65, accent, 20); builder.cyl(0.21, 0.65, x, 2.42, -0.65, chrome, 12) }
      builder.box(5.8, 0.15, 1.2, 0, 0.25, 1.3, steel)
    } else if (i === 2) {
      builder.box(6.6, 0.2, 4.5, 0, 0.3, 0, concrete)
      for (const z of [-1.3, 1.3]) builder.cyl(0.28, 6.3, 0, 0.95, z, accent, 16, 0, 0, Math.PI / 2)
      for (const x of [-2, 0, 2]) { builder.cyl(0.2, 3.4, x, 0.95, 0, chrome, 16, Math.PI / 2); builder.cyl(0.12, 0.75, x, 1.4, 0, steel, 12); builder.cyl(0.3, 0.08, x, 1.8, 0, accent, 20) }
    } else if (i === 3) {
      builder.box(4.5, 0.2, 3.4, 0, 0.35, 0, steel)
      builder.box(4.5, 2.35, 0.1, 0, 0.55, -1.65, steel)
      for (const x of [-2.2, 2.2]) builder.box(0.1, 2.35, 3.4, x, 0.55, 0, steel)
      builder.box(4.4, 1.5, 3.2, 0, 0.55, 0, waterMaterials[i])
      for (const y of [1.1, 1.7, 2.3, 2.9]) builder.box(4.6, 0.04, 0.1, 0, y, -1.74, chrome)
    } else {
      builder.box(3.6, 1.2, 2.4, 0, 0.25, 0, steel)
      builder.box(3.8, 0.16, 2.7, 0, 1.45, 0, chrome)
      builder.cyl(0.15, 1.05, 0, 2.05, -0.6, chrome, 18)
      builder.cyl(0.15, 1.05, 0, 2.55, -0.12, chrome, 18, Math.PI / 2)
      builder.cyl(0.15, 0.3, 0, 2.42, 0.4, chrome, 18)
      builder.box(0.55, 0.1, 0.13, 0, 2.65, -0.6, accent)
      addEffect(WaterEffects.createFlowPipe([[0, 2.3, 0.4], [0, 1.7, 0.4]], { radius: 0.07, color: waterColor(means[i], metric, limits), speed: 0.7 }), group)
    }
    builder.build(group, { cloneMaterials: false })
    const surface = addEffect(WaterEffects.createWaterSurface({ width: i === 0 ? 5 : i === 3 ? 4.2 : 3.2, depth: i === 3 ? 3 : 1.7, color: groups[i].length ? waterColor(means[i], metric, limits) : stage.color, opacity: 0.62, segX: 8, segZ: 6, waveAmp: 0.025 }), group, 'surface')
    surface.mesh.position.set(0, i === 3 ? 2.05 : i === 0 ? 1.05 : 0.65, i === 1 ? 1.25 : 0)
    surface.mesh.userData.noPick = true
    const mean = means[i][metric], text = mean == null ? '暂无实测采样' : METRICS[metric].name + ' 均值 ' + display(mean) + ' ' + METRICS[metric].unit
    labels.push({ id: 'stage-' + stage.key, anchor: new THREE.Vector3(stage.x, 4.1, -1), priority: 5, cls: 'q3d-stage-label', html: '<b>' + stage.name + '</b><small>' + text + '</small><small>' + groups[i].length + ' 个实测点</small>', onClick: first ? () => pickPoint(first) : undefined })
    showSelection(selectedValue); return group
  } }))
  STAGES.forEach((stage, i) => groups[i].forEach((point, index) => tasks.push({ name: '实测采样点 ' + (index + 1), build: () => {
      const x = stage.x - 3.1 + (index % 6) * 1.2, z = 4.3 + Math.floor(index / 6) * 1.3
      const sample = new THREE.Group(); sample.position.set(x, 0, z); sample.userData.__pickMeta = point; root.add(sample)
      for (const [j, key] of Object.keys(METRICS).entries()) {
        const value = valueOf(point[key]), height = value == null ? 0.08 : key === 'ph' ? THREE.MathUtils.clamp(value / 4, 0.1, 3.2) : THREE.MathUtils.clamp(value * (key === 'cl' ? 4 : 1.3), 0.12, 3.2)
        const color = value == null ? P.offline : outOfRange(point, key, limits) ? P.fault : METRICS[key].color
        const barMat = material(M.waterClear, { color: new THREE.Color(color), emissive: new THREE.Color(color), emissiveIntensity: key === metric ? 0.65 : 0.12, opacity: key === metric ? 0.94 : 0.32 })
        const bar = new THREE.Mesh(new THREE.BoxGeometry(key === metric ? 0.22 : 0.16, height, 0.3), barMat)
        bar.position.set((j - 1) * 0.26, height / 2 + 0.18, 0); sample.add(bar)
      }
      const ring = new THREE.Mesh(new THREE.RingGeometry(0.43, 0.53, 24), material(M.glass, { color: new THREE.Color(P.sel), opacity: 1, side: THREE.DoubleSide }))
      ring.rotation.x = -Math.PI / 2; ring.position.y = 0.08; ring.visible = false; ring.userData.noPick = true; sample.add(ring)
      const state = alertOf(point, limits)
      if (state) { const beacon = addEffect(WaterEffects.createBeaconRing({ radius: 0.48, height: 4, color: state === 'bad' ? P.fault : P.orange }), sample, 'beacon'); beacon.group.traverse(node => { node.userData.noPick = true }) }
      markers.push({ point, ring, anchor: new THREE.Vector3(x, 3.6, z) })

    showSelection(selectedValue); return sample
  } })))
  for (let i = 0; i < STAGES.length - 1; i++) {
    const start = STAGES[i].x, end = STAGES[i + 1].x, from = waterColor(means[i], metric, limits), to = waterColor(means[i + 1], metric, limits)
    for (let section = 0; section < 3; section++) {
      const left = start + (end - start) * section / 3, right = start + (end - start) * (section + 1) / 3
      const color = new THREE.Color(from).lerp(new THREE.Color(to), (section + 0.5) / 3).getHex()
      tasks.push({ name: '工段水流与余氯光带', build: () => { const effect = addEffect(WaterEffects.createFlowPipe([[left, 0.85, 2.75], [right, 0.85, 2.75]], { radius: 0.16, color, speed: 0.7 })); return effect.mesh } })
    }
  }
  tasks.push({ name: '全流程导流带', build: () => { const effect = addEffect(WaterEffects.createFlowRibbon(STAGES.map(stage => [stage.x, 0.15, -3]), { width: 0.5, color: P.lineWater, arrowColor: P.effluentHi, speed: 0.55 })); return effect.mesh } })
  // 只连接存在实测余氯的工段均值；缺失工段不伪造水质或衰减读数。
  const chlorine = STAGES.map((stage, i) => means[i].cl == null ? null : [stage.x, 1.3 + THREE.MathUtils.clamp(means[i].cl * 5, 0, 6), -2.7]).filter(Boolean)
  if (chlorine.length > 1) tasks.push({ name: '实测余氯趋势', build: () => { const effect = addEffect(WaterEffects.createFlowPipe(chlorine, { radius: 0.065, color: P.run, arrowColor: P.effluentHi, speed: 0.35 })); return effect.mesh } })
  engine.root.add(root); engine.refreshShadow()
  engine.controls.minDistance = 7; engine.controls.maxDistance = 130
  engine.options.onSelect = point => { if (point) pickPoint(point) }
  engine.setTick((t, dt) => effects.forEach(({ effect, type }) => { if (type === 'beacon' || type === 'surface') effect.update(t); else effect.update(dt) }))
  const showSelection = selectedId => {
    selectedValue = selectedId
    const selected = markers.find(item => String(item.point.id) === String(selectedId))
    for (const item of markers) item.ring.visible = item === selected
    const selectedLabel = selected ? [{ id: 'selected-point', anchor: selected.anchor, priority: 11, cls: 'q3d-point-label', html: '<b>' + escape(selected.point.name) + '</b><small>' + METRICS[metric].name + ' ' + display(selected.point[metric]) + ' ' + METRICS[metric].unit + '</small>' }] : []
    engine.setLabels([...labels, ...selectedLabel])
  }
  const loader = engine.mountProgressive(tasks, { root, onePerFrame: true, onDone: () => { showSelection(selectedValue); engine.refreshShadow() } })
  return { showSelection, dispose() {
    loader.cancel(); engine.setTick(null); engine.setLabels([]); engine.options.onSelect = null
    for (const { effect } of effects) { (effect.mesh || effect.group).removeFromParent(); effect.dispose() }
    const geometries = new Set()
    root.traverse(object => { if (object.geometry) geometries.add(object.geometry) })
    geometries.forEach(geometry => geometry.dispose()); materials.forEach(item => item.dispose())
    root.removeFromParent(); root.clear()
  } }
}

export default function QualityChain3D({ points = [], limits = {}, selectedId, metric = 'cl', onPickPoint, onClose }) {
  const data = points.length ? points : EMPTY_POINTS, thresholds = Object.keys(limits).length ? limits : EMPTY_LIMITS
  const activeMetric = METRICS[metric] ? metric : 'cl'
  const [engine, setEngine] = useState(null), [view, setView] = useState('all'), [labelsOn, setLabelsOn] = useState(true), [error, setError] = useState(null)
  const sceneRef = useRef(null), latest = useRef(null)
  latest.current = { onPickPoint, selectedId }
  const pickPoint = useCallback(point => latest.current.onPickPoint?.(point), [])
  useEffect(() => {
    if (!engine || engine.disposed) return
    try {
      const scene = buildCorridor(engine, data, activeMetric, thresholds, pickPoint)
      sceneRef.current = scene; scene.showSelection(latest.current.selectedId); setError(null)
      return () => { scene.dispose(); sceneRef.current = null }
    } catch (cause) { setError(cause.message || '水质剖面构建失败') }
  }, [engine, data, activeMetric, thresholds, pickPoint])
  useEffect(() => { sceneRef.current?.showSelection(selectedId) }, [selectedId])
  useEffect(() => { if (!engine) return; return () => { engine.dispose(); engine.renderer.forceContextLoss() } }, [engine])
  const selected = data.find(point => String(point.id) === String(selectedId)), info = METRICS[activeMetric]
  const alerts = data.filter(point => alertOf(point, thresholds)).length
  return <TwinCanvas introScene="quality" className="quality-chain3d" engineOpts={{ background: P.bg, shadowRadius: 35, far: 300 }} views={VIEWS} activeView={view} onView={setView}
    onEngineReady={setEngine} labelsOn={labelsOn} onLabelsOn={setLabelsOn} error={error}
    extraTools={onClose && <button type="button" className="tw3-btn" onClick={onClose}>返回 GIS</button>}
    legend={<div className="q3d-legend"><b>+X 供水五级全流程 · {info.name}</b><span>余氯 mg/L · 浊度 NTU · pH 三柱对比，当前指标高亮</span><span><i style={{ background: C.run }} />余氯均值沿程光带 <i style={{ background: C.fault }} />超限 <i style={{ background: C.orange }} />待核查</span><small>{data.length} 个实测点 · {alerts} 个告警 · 设施为工艺示意；缺测工段不生成读数</small></div>}>
    {selected && <div className="q3d-selected" data-blockers=""><b>{selected.name}</b><span>余氯 {display(selected.cl)} mg/L · 浊度 {display(selected.turb)} NTU · pH {display(selected.ph)}</span>{selected.issues?.length > 0 && <small>{Array.isArray(selected.issues) ? selected.issues.join('、') : selected.issues}</small>}</div>}
    {!data.length && <div className="q3d-empty" role="status">暂无实测采样点 · 五级设施示意</div>}
    <label className="q3d-point-picker" data-blockers="">采样点<select aria-label="选择三维水质采样点" value={selected?.id ?? ''} onChange={event => { const point = data.find(item => String(item.id) === event.target.value); if (point) pickPoint(point) }}><option value="" disabled>选择实测点</option>{data.map(point => <option key={point.id} value={point.id}>{point.name}</option>)}</select></label>
  </TwinCanvas>
}
