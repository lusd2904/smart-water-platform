import React, { useCallback, useEffect, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects } from '../../../components/twin3d'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { STAGES, QUALITY_TONES, valueOf, stageOf, thresholds, outOfRange, alertOf, stageMean } from './qualityModel.js'
import { createChlorineFlow, createQualityBuoy } from './qualityFx.js'
import './quality3d.css'

const METRICS = { cl: { name: '余氯', unit: 'mg/L', color: P.run }, turb: { name: '浊度', unit: 'NTU', color: P.orange }, ph: { name: 'pH', unit: '', color: P.lineChem } }
const VIEWS = {
  all: { label: '全流程走廊', position: new THREE.Vector3(15, 35, 59), target: new THREE.Vector3(0, 1.2, 1) },
  factory: { label: '水厂至管网', position: new THREE.Vector3(1, 17, 27), target: new THREE.Vector3(-5.5, 1, 0) },
  tank: { label: '二供至末梢', position: new THREE.Vector3(29, 17, 28), target: new THREE.Vector3(16.5, 1.5, 1) },
  tap: { label: '末梢用户', position: new THREE.Vector3(30, 12, 19), target: new THREE.Vector3(22, 1, 1) },
}
const EMPTY_POINTS = Object.freeze([]), EMPTY_LIMITS = Object.freeze({})
const LOW_GPU_FRAME_MS = 1000 / 12
const display = value => valueOf(value) == null ? '--' : Number(value).toFixed(2)
const escape = value => String(value ?? '').replace(/[&<>"']/g, char => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[char]))
const toneCss = tone => '#' + tone.toString(16).padStart(6, '0')
const alertText = (point, limits) => Object.keys(METRICS).filter(key => outOfRange(point, key, limits)).map(key => METRICS[key].name + '超限').join(' · ')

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
  const lowGpu = !!engine.lowGpu, reducedMotion = !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
  let frameTimer = null, lastFrameAt = -Infinity, ready = false, disposed = false
  const groups = STAGES.map(stage => points.filter(point => stageOf(point) === stage.key))
  const rows = Math.max(1, ...groups.map(group => Math.ceil(group.length / 6)))
  const depth = Math.max(15, 12 + rows * 1.3)
  const material = (base, props = {}) => { const result = base.clone(); Object.assign(result, props); materials.add(result); return result }
  const steel = material(M.steel), concrete = material(M.concreteDark), chrome = material(M.chrome)
  const floor = material(M.graphite), landscape = material(M.grass)
  const waterMaterials = STAGES.map(stage => material(M.waterClear, { color: new THREE.Color(stage.color), opacity: 0.58 }))
  const builders = new CorridorBuilder()
  builders.box(56, 0.35, depth, 0, -0.4, (depth - 12) / 2, floor)
  for (const z of [-5.2, depth - 6.4]) {
    builders.box(54, 0.1, 0.1, 0, 0.05, z, steel)
    for (let x = -26; x <= 26; x += 4) builders.box(0.08, 0.35, 0.08, x, 0.05, z, steel)
  }
  builders.build(root, { cloneMaterials: false })
  const addEffect = (effect, group = root, type = 'flow') => { group.add(effect.mesh || effect.group); effects.push({ effect, type }); return effect }
  const means = groups.map((group, i) => stageMean(group, STAGES[i]))

  STAGES.forEach((stage, i) => tasks.push({ name: '全流程工段 ' + stage.name, build: () => {
    const group = new THREE.Group(), builder = new CorridorBuilder()
    group.name = 'QualityStage-' + stage.key
    group.position.set(stage.x, stage.y, stage.z); root.add(group)
    const first = groups[i][0]
    if (first) group.userData.__pickMeta = first
    const accent = material(M.blue, { color: new THREE.Color(stage.color) })
    // 错层基座、后景工艺框架、前景采样区；开敞立面保留设备视线。
    builder.box(8.2, stage.y + 0.22, 5.6, 0, -stage.y, 0, concrete)
    builder.box(8.2, 0.07, 0.13, 0, 0.23, 2.76, accent)
    for (const x of [-3.9, 3.9]) builder.box(0.08, 3.7, 0.08, x, 0.22, -2.65, steel)
    builder.box(7.8, 0.1, 0.1, 0, 3.9, -2.65, accent)
    builder.box(7.6, 0.1, 2, 0, -stage.y, 4.65, concrete)
    const segments = lowGpu ? 10 : 20
    if (i === 0) {
      builder.box(5.4, 0.25, 3.7, 0, 0.3, 0, concrete)
      for (const x of [-2.6, 2.6]) builder.box(0.16, 1.1, 3.7, x, 0.4, 0, concrete)
      builder.box(5.4, 1.1, 0.16, 0, 0.4, -1.8, concrete)
      for (let x = -1.8; x <= 1.8; x += 0.45) builder.box(0.08, 1.05, 1.5, x, 0.5, 0, steel)
      for (const x of [-2.1, 0.2, 2.1]) builder.add(new THREE.ConeGeometry(1.5, 1.7, 5), landscape, x, 0.75, -2)
    } else if (i === 1) {
      for (const x of [-2, 0, 2]) { builder.cyl(0.63, 1.7, x, 1.2, -0.65, steel, segments); builder.cyl(0.67, 0.12, x, 2.08, -0.65, accent, segments); builder.cyl(0.21, 0.65, x, 2.42, -0.65, chrome, 10) }
      builder.box(5.8, 0.15, 1.2, 0, 0.25, 1.3, steel)
    } else if (i === 2) {
      builder.box(6.6, 0.2, 4.5, 0, 0.3, 0, concrete)
      for (const z of [-1.3, 1.3]) builder.cyl(0.28, 6.3, 0, 0.95, z, accent, segments, 0, 0, Math.PI / 2)
      for (const x of [-2, 0, 2]) { builder.cyl(0.2, 3.4, x, 0.95, 0, chrome, segments, Math.PI / 2); builder.cyl(0.12, 0.75, x, 1.4, 0, steel, 10); builder.cyl(0.3, 0.08, x, 1.8, 0, accent, segments) }
    } else if (i === 3) {
      builder.box(4.5, 0.2, 3.4, 0, 0.35, 0, steel)
      builder.box(4.5, 2.35, 0.1, 0, 0.55, -1.65, steel)
      for (const x of [-2.2, 2.2]) builder.box(0.1, 2.35, 3.4, x, 0.55, 0, steel)
      builder.box(4.4, 1.5, 3.2, 0, 0.55, 0, waterMaterials[i])
      for (const y of [1.1, 1.7, 2.3, 2.9]) builder.box(4.6, 0.04, 0.1, 0, y, -1.74, chrome)
    } else {
      for (const x of [-2.8, 2.8]) {
        const height = x < 0 ? 2.5 : 3.3
        builder.box(1.3, height, 1.7, x, 0.25, -1.2, concrete)
        for (let y = 0.8; y < height; y += 0.6) builder.box(1.1, 0.16, 0.06, x, y, -0.32, accent)
      }
      builder.box(3.6, 1.2, 2.4, 0, 0.25, 0, steel)
      builder.box(3.8, 0.16, 2.7, 0, 1.45, 0, chrome)
      builder.cyl(0.15, 1.05, 0, 2.05, -0.6, chrome, segments)
      builder.cyl(0.15, 1.05, 0, 2.55, -0.12, chrome, segments, Math.PI / 2)
      builder.cyl(0.15, 0.3, 0, 2.42, 0.4, chrome, segments)
      builder.box(0.55, 0.1, 0.13, 0, 2.65, -0.6, accent)
      builder.cyl(0.055, 0.6, 0, 2, 0.4, waterMaterials[i], 8)
    }
    builder.build(group, { cloneMaterials: false })
    const surface = addEffect(WaterEffects.createWaterSurface({ width: i === 0 ? 5 : i === 3 ? 4.2 : 3.2, depth: i === 3 ? 3 : 1.7, color: groups[i].length ? waterColor(means[i], metric, limits) : stage.color, opacity: 0.62, segX: lowGpu ? 4 : 8, segZ: lowGpu ? 3 : 6, waveAmp: 0.025 }), group, 'surface')
    surface.mesh.position.set(0, i === 3 ? 2.05 : i === 0 ? 1.05 : 0.65, i === 1 ? 1.25 : 0)
    surface.mesh.userData.noPick = true
    const mean = means[i][metric], text = mean == null ? '暂无实测采样' : METRICS[metric].name + ' 均值 ' + display(mean) + ' ' + METRICS[metric].unit
    labels.push({ id: 'stage-' + stage.key, anchor: new THREE.Vector3(stage.x, stage.y + 4.5, stage.z - 1.3), priority: 5, cls: 'q3d-stage-label', html: '<em>0' + (i + 1) + '</em><b>' + stage.name + '</b><small>' + text + '</small><small>' + groups[i].length + ' 个实测点' + (metric !== 'cl' ? ' · 余氯 ' + display(means[i].cl) + ' mg/L' : '') + '</small>', onClick: first ? () => pickPoint(first) : undefined })
    showSelection(selectedValue); return group
  } }))
  STAGES.forEach((stage, i) => groups[i].forEach((point, index) => tasks.push({ name: '实测采样点 ' + (index + 1), build: () => {
      const x = stage.x - 3.1 + (index % 6) * 1.2, z = stage.z + 4.3 + Math.floor(index / 6) * 1.3
      const sample = new THREE.Group(); sample.name = 'QualitySample-' + point.id; sample.position.set(x, 0, z); sample.userData.__pickMeta = point; root.add(sample)
      for (const [j, key] of Object.keys(METRICS).entries()) {
        const value = valueOf(point[key]), height = value == null ? 0.08 : key === 'ph' ? THREE.MathUtils.clamp(value / 4, 0.1, 3.2) : THREE.MathUtils.clamp(value * (key === 'cl' ? 4 : 1.3), 0.12, 3.2)
        const color = value == null ? P.offline : outOfRange(point, key, limits) ? P.fault : METRICS[key].color
        const barMat = material(M.waterClear, { color: new THREE.Color(color), emissive: new THREE.Color(color), emissiveIntensity: key === metric ? 0.65 : 0.12, opacity: key === metric ? 0.94 : 0.32 })
        const bar = new THREE.Mesh(new THREE.BoxGeometry(key === metric ? 0.22 : 0.16, height, 0.3), barMat)
        bar.position.set((j - 1) * 0.26, height / 2 + 0.18, 0); sample.add(bar)
      }
      const ring = new THREE.Mesh(new THREE.RingGeometry(0.43, 0.53, lowGpu ? 12 : 24), material(M.glass, { color: new THREE.Color(P.sel), opacity: 1, side: THREE.DoubleSide }))
      ring.rotation.x = -Math.PI / 2; ring.position.y = 0.08; ring.visible = false; ring.userData.noPick = true; sample.add(ring)
      const state = alertOf(point, limits)
      if (state) {
        const buoy = addEffect(createQualityBuoy({ chlorineBad: outOfRange(point, 'cl', limits), turbidityBad: outOfRange(point, 'turb', limits), state, lowGpu }), sample, 'buoy')
        buoy.group.userData.__pickMeta = point
        buoy.group.traverse(node => { node.userData.noPick = false })
        if (labels.filter(label => label.cls === 'q3d-alert-label').length < 4) labels.push({ id: 'alert-' + point.id, anchor: new THREE.Vector3(x, 4.3, z - 0.32), priority: 7, cls: 'q3d-alert-label', html: '<b>' + escape(point.name) + '</b><small>' + (alertText(point, limits) || '待核查') + '</small>', onClick: () => pickPoint(point) })
      }
      markers.push({ point, ring, anchor: new THREE.Vector3(x, state ? 4.6 : 3.6, z) })

    showSelection(selectedValue); return sample
  } })))
  for (let i = 0; i < STAGES.length - 1; i++) {
    const from = STAGES[i], to = STAGES[i + 1], fromRange = thresholds(means[i], limits), toRange = thresholds(means[i + 1], limits)
    tasks.push({ name: '实测余氯色温流线 ' + from.name + ' → ' + to.name, build: () => {
      const effect = addEffect(createChlorineFlow([from.x, from.y + 0.85, from.z + 3.05], [to.x, to.y + 0.85, to.z + 3.05], { fromValue: means[i].cl, toValue: means[i + 1].cl, fromMin: fromRange.clMin, toMin: toRange.clMin, fromMax: fromRange.clMax, toMax: toRange.clMax, lowGpu }), root, 'chlorine')
      return effect.group
    } })
  }
  engine.root.add(root); engine.refreshShadow()
  engine.controls.minDistance = 7; engine.controls.maxDistance = 130
  engine.options.onSelect = point => { if (point) pickPoint(point) }
  engine.setTick(t => {
    const now = performance.now()
    if (!reducedMotion && (!lowGpu || now - lastFrameAt >= LOW_GPU_FRAME_MS)) {
      lastFrameAt = now
      for (const { effect, type } of effects) if (type !== 'surface' || !lowGpu) effect.update(lowGpu ? now / 1000 : t)
    }
    if (lowGpu && ready && !reducedMotion && frameTimer == null && effects.some(({ type, effect }) => type === 'buoy' || (type === 'chlorine' && effect.hasReadings))) {
      frameTimer = window.setTimeout(() => { frameTimer = null; if (!disposed && !engine.disposed) engine.markActive(0) }, LOW_GPU_FRAME_MS)
    }
    return false
  }, { continuous: !lowGpu && !reducedMotion })
  const showSelection = selectedId => {
    selectedValue = selectedId
    const selected = markers.find(item => String(item.point.id) === String(selectedId))
    for (const item of markers) item.ring.visible = item === selected
    const selectedLabel = selected ? [{ id: 'selected-point', anchor: selected.anchor, priority: 11, cls: 'q3d-point-label', html: '<b>' + escape(selected.point.name) + '</b><small>' + METRICS[metric].name + ' ' + display(selected.point[metric]) + ' ' + METRICS[metric].unit + '</small><small>' + alertText(selected.point, limits) + '</small>' }] : []
    engine.setLabels([...labels, ...selectedLabel])
  }
  const loader = engine.mountProgressive(tasks, { root, onePerFrame: true, onDone: () => { ready = true; showSelection(selectedValue); engine.refreshShadow() } })
  return { showSelection, dispose() {
    disposed = true; if (frameTimer != null) window.clearTimeout(frameTimer)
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
    legend={<div className="q3d-legend"><b>供水五级全流程 · {info.name}</b>
      <div className="q3d-chain" aria-label="供水水质监测链条">{STAGES.map((stage, i) => <span key={stage.key}><em>0{i + 1}</em>{stage.name}{i < STAGES.length - 1 && <i aria-hidden="true">→</i>}</span>)}</div>
      <span>三柱：余氯 mg/L · 浊度 NTU · pH，当前指标高亮</span>
      <span><i className="q3d-temperature" />余氯色温：高 → 低（0.60 → 0.05 mg/L）</span>
      <span><i className="q3d-diamond" style={{ background: toneCss(QUALITY_TONES.low) }} />余氯超限 <i className="q3d-triangle" style={{ background: toneCss(QUALITY_TONES.turb) }} />浊度超限 <i style={{ background: toneCss(QUALITY_TONES.near) }} />pH / 待核查 <i style={{ background: toneCss(QUALITY_TONES.missing) }} />缺测段</span>
      <small>{data.length} 个实测点 · {alerts} 个告警 · 色温为实测均值示意，浮标按单点限值判定；缺测段不生成脉冲</small></div>}>
    {selected && <div className="q3d-selected" data-blockers=""><b>{selected.name}</b><span>余氯 {display(selected.cl)} mg/L · 浊度 {display(selected.turb)} NTU · pH {display(selected.ph)}</span>{alertText(selected, thresholds) && <small className="q3d-alert-text">{alertText(selected, thresholds)}</small>}{selected.issues?.length > 0 && <small>{Array.isArray(selected.issues) ? selected.issues.join('、') : selected.issues}</small>}</div>}
    {!data.length && <div className="q3d-empty" role="status">暂无实测采样点 · 五级设施示意</div>}
    <label className="q3d-point-picker" data-blockers="">采样点<select aria-label="选择三维水质采样点" value={selected?.id ?? ''} onChange={event => { const point = data.find(item => String(item.id) === event.target.value); if (point) pickPoint(point) }}><option value="" disabled>选择实测点</option>{data.map(point => <option key={point.id} value={point.id}>{point.name}</option>)}</select></label>
  </TwinCanvas>
}
