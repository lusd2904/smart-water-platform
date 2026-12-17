import { t29supfScalar } from '../t29supf.js'
import { t29supfReadingText } from '../t29supf.js'
import { T29supfMeta, T29supfRowMeta } from '../t29supf-ui'
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects, ModelBreakdownTrigger } from '../../../components/twin3d'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { STAGES, QUALITY_TONES, valueOf, stageOf, thresholds, outOfRange, alertOf, stageMean, buildQualityStage } from './qualityModel.js'
import { createChlorineFlow, createQualityBuoy } from './qualityFx.js'
import { useStormSim } from '../../../components/twin3d/stormSim.js'
import StormSimBar from '../../../components/twin3d/StormSimBar.jsx'
import './quality3d.css'

const METRICS = { cl: { name: '余氯', unit: 'mg/L', color: P.run }, turb: { name: '浊度', unit: 'NTU', color: P.orange }, ph: { name: 'pH', unit: '', color: P.lineChem } }
const VIEWS = {
  all: { label: '全链沙盘', position: new THREE.Vector3(10, 19, 32), target: new THREE.Vector3(0, 1, 0) },
  factory: { label: '水源与净水厂', position: new THREE.Vector3(-13, 15, 22), target: new THREE.Vector3(-13, 1, 0) },
  tank: { label: '清水池与二供', position: new THREE.Vector3(5, 13, 20), target: new THREE.Vector3(4, 1, 0) },
  tap: { label: '居民末梢', position: new THREE.Vector3(20, 13, 20), target: new THREE.Vector3(17, 1, 0) },
}
const EMPTY_POINTS = Object.freeze([]), EMPTY_LIMITS = Object.freeze({})
const STAGE_SPEC_MAP = { source: 'quality', factory: 'waterplant', network: 'clear_water_tank', tank: 'secondary', tap: 'quality' }
const LOW_GPU_FRAME_MS = 1000 / 12
const display = value => valueOf(value) == null ? '--' : Number(value).toFixed(2)
const readingText = (point, key) => t29supfReadingText(point?.readings?.[key] || { value: point?.[key], source: point?.source, isDemo: point?.isDemo, state: point?.state, q: point?.q, asOf: point?.asOf }, 2)
const escape = value => String(value ?? '').replace(/[&<>"']/g, char => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[char]))
const toneCss = tone => '#' + tone.toString(16).padStart(6, '0')
const alertText = (point, limits) => Object.keys(METRICS).filter(key => outOfRange(point, key, limits)).map(key => METRICS[key].name + '超限').join(' · ')

function waterColor(point, key, limits) {
  const value = t29supfScalar(point, key)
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

function buildCorridor(engine, points, metric, limits, pickPoint, weather = { rainMmH: 0, durationH: 0 }) {
  const root = new THREE.Group(), effects = [], materials = new Set(), markers = [], labels = [], tasks = [], stageGroups = new Map(); let selectedValue = null
  const lowGpu = !!engine.lowGpu, reducedMotion = !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
  let frameTimer = null, lastFrameAt = -Infinity, ready = false, disposed = false
  const groups = STAGES.map(stage => points.filter(point => stageOf(point) === stage.key))
  const rows = Math.max(1, ...groups.map(group => Math.ceil(group.length / 6)))
  const depth = Math.max(18, 13 + rows * 1.2)
  const rain = THREE.MathUtils.clamp(Number(weather.rainMmH) || 0, 0, 100)
  const rainLevel = rain >= 75 ? 5 : rain >= 50 ? 4 : rain >= 25 ? 3 : rain >= 8 ? 2 : rain > 0 ? 1 : 0
  const stormLoad = THREE.MathUtils.clamp((rain / 100) * (0.55 + Math.min(6, Number(weather.durationH) || 0) / 12), 0, 1)
  const material = (base, props = {}) => { const result = base.clone(); Object.assign(result, props); materials.add(result); return result }
  const steel = material(M.steel), concrete = material(M.concreteDark), chrome = material(M.chrome)
  const floor = material(M.grass, { color: new THREE.Color(0x112b40) }), landscape = material(M.grass, { color: new THREE.Color(0x15374a) }), road = material(M.graphite, { color: new THREE.Color(0x192e44) })
  const waterMaterials = STAGES.map(stage => material(M.waterClear, { color: new THREE.Color(stage.color), opacity: 0.58 }))
  const palette = { concrete, steel, chrome,
    blue: material(M.blue, { color: new THREE.Color(0x4f91ba), roughness: 0.35 }),
    dark: material(M.graphite, { color: new THREE.Color(0x243746), metalness: 0.58 }),
    grass: material(M.grass, { color: new THREE.Color(0x15374a), roughness: 0.95 }),
    gravel: material(M.concreteDark, { color: new THREE.Color(0x4a6378), roughness: 1 }),
    soil: material(M.concreteDark, { color: new THREE.Color(0x23384a), roughness: 1 }),
    white: material(M.concreteDark, { color: new THREE.Color(0xc5d3d9), roughness: 0.76 }),
    glass: material(M.glass, { color: new THREE.Color(0x6fbbd4), transparent: true, opacity: 0.2, depthWrite: false, forceSinglePass: true }),
    amber: material(M.blue, { color: new THREE.Color(0xc5a160) }),
    red: material(M.blue, { color: new THREE.Color(0xb2534a) }),
  }
  const builders = new CorridorBuilder()
  // Deep stone plinth with a fine luminous perimeter line separates the chain from the cockpit canvas.
  builders.box(43, 1.15, depth + 2, 0, -1.05, (depth - 12) / 2, concrete)
  builders.box(42.4, 0.1, depth + 1.4, 0, -0.43, (depth - 12) / 2, chrome)
  builders.box(41, 0.28, depth, 0, -0.35, (depth - 12) / 2, floor)
  builders.box(42.4, 0.05, 0.12, 0, -0.17, -depth / 2 + 0.15, steel)
  builders.box(42.4, 0.05, 0.12, 0, -0.17, depth / 2 - 0.15, steel)
  builders.box(41, 0.12, 3.2, 0, -0.14, 0, road)
  builders.build(root, { cloneMaterials: false })
  const addEffect = (effect, group = root, type = 'flow') => { group.add(effect.mesh || effect.group); effects.push({ effect, type }); return effect }
  const means = groups.map((group, i) => stageMean(group, STAGES[i]))

  STAGES.forEach((stage, i) => tasks.push({ name: '全流程工段 ' + stage.name, build: () => {
    const group = new THREE.Group(), builder = new CorridorBuilder()
    group.name = 'QualityStage-' + stage.key
    group.position.set(stage.x, stage.y, stage.z); root.add(group)
    stageGroups.set(stage.key, group)
    const first = groups[i][0]
    if (first) group.userData.__pickMeta = first
    // 湖盆与岸线、山体、混凝土取水塔及格栅取水口。
    // 絮凝沉淀池、V 型滤格和带加药罐的净水厂房。
    // 覆土池体，中央剖开呈现清水和分格隔墙。
    // 切面道路下的环状主干管与小区地下不锈钢水箱、泵组。
    // 居民楼群、社区直饮水亭和在线水质电子屏。
    buildQualityStage(builder, i, { lowGpu, palette: { ...palette, water: waterMaterials[i] } })
    builder.build(group, { cloneMaterials: false })
    if (i === 0 && means[i].turb != null) {
      const reading = means[i].turb, rainColor = new THREE.Color(0x39b9b0).lerp(new THREE.Color(0x9a7134), stormLoad)
      const measuredColor = reading == null ? rainColor : new THREE.Color(waterColor(means[i], 'turb', limits)).lerp(rainColor, stormLoad)
      const surface = addEffect(WaterEffects.createWaterSurface({ width: 5.25, depth: 3.8, color: measuredColor.getHex(), opacity: 0.76, segX: lowGpu ? 4 : 8, segZ: lowGpu ? 4 : 8, waveAmp: 0.035 }), group, 'surface')
      surface.mesh.position.set(-0.85, 0.16, -1.65); surface.mesh.userData.noPick = true
    }
    if (i === 3) {
      addEffect(createChlorineFlow([-3.45, 0.9, 0.05], [3.45, 0.9, 0.05], {
        fromValue: means[i].cl, toValue: means[i].cl, fromMin: thresholds(means[i], limits).clMin, toMin: thresholds(means[i], limits).clMin,
        fromMax: thresholds(means[i], limits).clMax, toMax: thresholds(means[i], limits).clMax, lowGpu, lift: 0, radius: 0.15, stormLoad,
      }), group, 'chlorine')
    }
    const mean = means[i][metric], measuredCount = groups[i].filter(point => t29supfScalar(point, metric) != null).length
    const text = mean == null ? '暂无带来源的历史' : METRICS[metric].name + ' 均值 ' + display(mean) + ' ' + METRICS[metric].unit
    const stormNote = i === 0 && rain >= 50 ? '<small class="q3d-dose-warning">暴雨原水浑浊加剧 · 加药量关注</small>' : i === 0 && rain >= 25 ? '<small class="q3d-dose-warning">雨水入湖 · 关注混凝加药</small>' : ''
    labels.push({ id: 'stage-' + stage.key, anchor: new THREE.Vector3(stage.x, stage.y + 5.1, stage.z - 1.3), priority: 5, cls: 'q3d-stage-label', html: '<em>0' + (i + 1) + '</em><b>' + stage.name + '</b><small>' + text + '</small><small>' + measuredCount + ' 个可信实测点' + (metric !== 'cl' ? ' · 余氯 ' + display(means[i].cl) + ' mg/L' : '') + '</small>' + stormNote, onClick: first ? () => pickPoint(first) : undefined })
    showSelection(selectedValue); return group
  } }))
  STAGES.forEach((stage, i) => groups[i].forEach((point, index) => tasks.push({ name: '实测采样点 ' + (index + 1), build: () => {
      const x = stage.x - 3.1 + (index % 6) * 1.2, z = stage.z + 4.3 + Math.floor(index / 6) * 1.3
      const sample = new THREE.Group(); sample.name = 'QualitySample-' + point.id; sample.position.set(x, 0, z); sample.userData.__pickMeta = point; root.add(sample)
      for (const [j, key] of Object.keys(METRICS).entries()) {
        const value = t29supfScalar(point, key), height = value == null ? 0.08 : key === 'ph' ? THREE.MathUtils.clamp(value / 4, 0.1, 3.2) : THREE.MathUtils.clamp(value * (key === 'cl' ? 4 : 1.3), 0.12, 3.2)
        const color = value == null ? P.offline : outOfRange(point, key, limits) ? P.fault : METRICS[key].color
        const barMat = material(M.waterClear, { color: new THREE.Color(color), emissive: new THREE.Color(color), emissiveIntensity: key === metric ? 0.65 : 0.12, opacity: key === metric ? 0.94 : 0.32 })
        const bar = new THREE.Mesh(new THREE.BoxGeometry(key === metric ? 0.22 : 0.16, height, 0.3), barMat); bar.visible = value != null
        bar.position.set((j - 1) * 0.26, height / 2 + 0.18, 0); sample.add(bar)
      }
      const halo = new THREE.Mesh(new THREE.CylinderGeometry(0.39, 0.39, 0.055, lowGpu ? 12 : 24), material(M.glass, { color: new THREE.Color(P.sel), emissive: new THREE.Color(P.sel), emissiveIntensity: 0.75, transparent: true, opacity: 0.82 })); halo.position.y = 0.07; halo.visible = false; halo.userData.noPick = true; sample.add(halo)
      const ring = new THREE.Mesh(new THREE.RingGeometry(0.43, 0.53, lowGpu ? 12 : 24), material(M.glass, { color: new THREE.Color(P.sel), opacity: 1, side: THREE.DoubleSide }))
      ring.rotation.x = -Math.PI / 2; ring.position.y = 0.105; ring.visible = false; ring.userData.noPick = true; sample.add(ring)
      const state = alertOf(point, limits)
      if (state) {
        const buoy = addEffect(createQualityBuoy({ chlorineBad: outOfRange(point, 'cl', limits), turbidityBad: outOfRange(point, 'turb', limits), state, lowGpu }), sample, 'buoy')
        buoy.group.userData.__pickMeta = point
        buoy.group.traverse(node => { node.userData.noPick = false })
        if (labels.filter(label => label.cls === 'q3d-alert-label').length < 4) labels.push({ id: 'alert-' + point.id, anchor: new THREE.Vector3(x, 4.3, z - 0.32), priority: 7, cls: 'q3d-alert-label', html: '<b>' + escape(point.name) + '</b><small>' + (alertText(point, limits) || '待核查') + '</small>', onClick: () => pickPoint(point) })
      }
      markers.push({ point, ring, halo, anchor: new THREE.Vector3(x, state ? 4.6 : 3.6, z) })

    showSelection(selectedValue); return sample
  } })))
  if (rainLevel > 0) tasks.push({ name: '六档立体降雨幕', build: () => {
    const rainGroup = new THREE.Group(); rainGroup.name = 'QualityRainCurtain'; rainGroup.userData.noPick = true
    const count = lowGpu ? rainLevel * 32 : rainLevel * 64, positions = new Float32Array(count * 6)
    for (let i = 0; i < count; i++) {
      const x = -21 + (i * 37 % 420) / 10, z = -6 + (i * 19 % 120) / 10, y = 1.6 + (i * 29 % 180) / 18
      positions.set([x, y, z, x - 0.14, y - 0.9, z], i * 6)
    }
    const geometry = new THREE.BufferGeometry(); geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3))
    const rainMaterial = material(M.glass, { color: 0xa6e5ff, transparent: true, opacity: Math.min(0.92, 0.45 + rainLevel * 0.08), depthWrite: false })
    const rainMesh = new THREE.LineSegments(geometry, rainMaterial)
    const cloudMat = new THREE.MeshBasicMaterial({ color: 0x26384c, transparent: true, opacity: Math.min(0.62, 0.22 + rainLevel * 0.08), depthWrite: false, side: THREE.DoubleSide })
    materials.add(cloudMat)
    for (const [cx, cy, cz, sx] of [[-12, 11.2, -2.5, 6.2], [0, 12.1, -1.5, 7.2], [12, 11.4, -2.2, 6.0]]) {
      const cloud = new THREE.Mesh(new THREE.SphereGeometry(1, lowGpu ? 10 : 12, lowGpu ? 6 : 8), cloudMat)
      cloud.position.set(cx, cy, cz); cloud.scale.set(sx, 1.05, 3.6); rainGroup.add(cloud)
    }
    rainGroup.add(rainMesh)
    addEffect({ mesh: rainGroup, update: t => { rainMesh.position.y = -((t * 3.8) % 8) }, dispose() {} }, root, 'rain')
    return rainGroup
  } })
  for (let i = 0; i < STAGES.length - 1; i++) {
    const from = STAGES[i], to = STAGES[i + 1], fromRange = thresholds(means[i], limits), toRange = thresholds(means[i + 1], limits)
    tasks.push({ name: '实测余氯色温流线 ' + from.name + ' → ' + to.name, build: () => {
      const effect = addEffect(createChlorineFlow([from.x + 3.9, 0.64, 2.9], [to.x - 3.9, 0.64, 2.9], { fromValue: means[i].cl, toValue: means[i + 1].cl, fromMin: fromRange.clMin, toMin: toRange.clMin, fromMax: fromRange.clMax, toMax: toRange.clMax, lowGpu, lift: 0, radius: 0.11, fittings: true }), root, 'chlorine')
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
    if (lowGpu && ready && !reducedMotion && frameTimer == null && effects.some(({ type, effect }) => type === 'rain' || type === 'buoy' || (type === 'chlorine' && effect.hasReadings))) {
      frameTimer = window.setTimeout(() => { frameTimer = null; if (!disposed && !engine.disposed) engine.markActive(0) }, LOW_GPU_FRAME_MS)
    }
    return false
  }, { continuous: !lowGpu && !reducedMotion })
  const showSelection = selectedId => {
    selectedValue = selectedId
    const selected = markers.find(item => String(item.point.id) === String(selectedId))
    for (const item of markers) { item.ring.visible = item === selected; item.halo.visible = item === selected }
    const selectedLabel = selected ? [{ id: 'selected-point', anchor: selected.anchor, priority: 11, cls: 'q3d-point-label', html: '<b>' + escape(selected.point.name) + '</b><small>' + METRICS[metric].name + ' ' + escape(readingText(selected.point, metric)) + ' ' + METRICS[metric].unit + '</small><small>' + alertText(selected.point, limits) + '</small>' }] : []
    engine.setLabels([...labels, ...selectedLabel])
  }
  const loader = engine.mountProgressive(tasks, { root, onePerFrame: true, onDone: () => { ready = true; showSelection(selectedValue); engine.refreshShadow() } })
  return { showSelection, getStageObject: key => stageGroups.get(key) || null, dispose() {
    disposed = true; if (frameTimer != null) window.clearTimeout(frameTimer)
    loader.cancel(); engine.setTick(null); engine.setLabels([]); engine.options.onSelect = null
    for (const { effect } of effects) { (effect.mesh || effect.group).removeFromParent(); effect.dispose() }
    const geometries = new Set()
    root.traverse(object => { if (object.geometry) geometries.add(object.geometry) })
    geometries.forEach(geometry => geometry.dispose()); materials.forEach(item => item.dispose())
    root.removeFromParent(); root.clear()
  } }
}

export default function QualityChain3D({ points = [], limits = {}, dataMeta, selectedId, metric = 'cl', onPickPoint, onClose }) {
  const data = points.length ? points : EMPTY_POINTS, thresholds = Object.keys(limits).length ? limits : EMPTY_LIMITS
  const activeMetric = METRICS[metric] ? metric : 'cl'
  const storm = useStormSim(), rainMmH = Number(storm.state.rainMmH) || 0, durationH = Number(storm.state.durationH) || 0
  const rainBand = rainMmH >= 75 ? 90 : rainMmH >= 50 ? 60 : rainMmH >= 25 ? 35 : rainMmH >= 8 ? 18 : rainMmH > 0 ? 5 : 0
  const durationBand = Math.min(6, Math.floor(durationH))
  const [engine, setEngine] = useState(null), [view, setView] = useState('all'), [labelsOn, setLabelsOn] = useState(true), [error, setError] = useState(null)
  const [theme, setTheme] = useState('day')
  const [explodeOpen, setExplodeOpen] = useState(false)
  const [sceneSeq, setSceneSeq] = useState(0)
  const sceneRef = useRef(null), latest = useRef(null)
  latest.current = { onPickPoint, selectedId }
  const pickPoint = useCallback(point => latest.current.onPickPoint?.(point), [])
  useEffect(() => {
    if (!engine || engine.disposed) return
    try {
      const scene = buildCorridor(engine, data, activeMetric, thresholds, pickPoint, { rainMmH: rainBand, durationH: durationBand })
      sceneRef.current = scene; scene.showSelection(latest.current.selectedId); setSceneSeq(n => n + 1); setError(null)
      return () => { scene.dispose(); sceneRef.current = null }
    } catch (cause) { setError(cause.message || '水质剖面构建失败') }
  }, [engine, data, activeMetric, thresholds, pickPoint, rainBand, durationBand])
  const applyTheme = useCallback((nextTheme, target = engine, stormBand = rainBand) => {
    const night = nextTheme === 'night'
    setTheme(night ? 'night' : 'day')
    if (!target || target.disposed) return
    const rainFactor = Math.min(1, (Number(stormBand) || 0) / 100)
    const baseColor = new THREE.Color(night ? 0x040b16 : 0x0b1f38)
    const stormColor = new THREE.Color(0x030914)
    const bgColor = baseColor.lerp(stormColor, rainFactor * 0.85)
    target.scene.background = bgColor; target.renderer.setClearColor(bgColor, 1)
    const lightFactor = 1 - rainFactor * 0.46
    target.scene.traverse(object => {
      if (object.isHemisphereLight) object.intensity = (night ? 0.48 : 1.0) * lightFactor
      if (object.isDirectionalLight) object.intensity = (night ? 0.62 : 1.0) * lightFactor
    })
    target.markActive(1200)
  }, [engine, rainBand])
  useEffect(() => {
    applyTheme(theme, engine, rainBand)
    const onTheme = event => { const value = event.detail?.theme ?? event.detail?.mode ?? event.detail; if (value === 'night' || value === 'day') applyTheme(value, engine, rainBand) }
    window.addEventListener('sw:twin3d-theme', onTheme)
    return () => window.removeEventListener('sw:twin3d-theme', onTheme)
  }, [engine, theme, rainBand, applyTheme])
  useEffect(() => { sceneRef.current?.showSelection(selectedId) }, [selectedId])
  useEffect(() => { if (!selectedId) setExplodeOpen(false) }, [selectedId])
  useEffect(() => { if (!engine) return; return () => { engine.dispose(); engine.renderer.forceContextLoss() } }, [engine])
  const selected = data.find(point => String(point.id) === String(selectedId)), info = METRICS[activeMetric]
  const alerts = data.filter(point => alertOf(point, thresholds)).length
  const explodeTarget = useMemo(() => {
    if (!selected) return null
    const stageKey = stageOf(selected)
    const stageInfo = STAGES.find(s => s.key === stageKey)
    return {
      object: sceneRef.current?.getStageObject?.(stageKey) || null,
      key: STAGE_SPEC_MAP[stageKey] || 'quality',
      title: (stageInfo ? stageInfo.name + ' · ' : '') + selected.name,
    }
  }, [selected, sceneSeq])
  return <TwinCanvas introScene="quality" explodeScene="quality" explodeTarget={explodeTarget} explodeOpen={explodeOpen} onExplodeOpenChange={setExplodeOpen} className="quality-chain3d" engineOpts={{ background: P.bg, shadowRadius: 35, far: 300 }} views={VIEWS} activeView={view} onView={setView}
    onEngineReady={setEngine} labelsOn={labelsOn} onLabelsOn={setLabelsOn} error={error}
    extraTools={<><button type="button" aria-pressed={theme === 'day'} className="tw3-btn" onClick={() => window.dispatchEvent(new CustomEvent('sw:twin3d-theme', { detail: { theme: 'day' } }))}>白昼</button><button type="button" aria-pressed={theme === 'night'} className="tw3-btn" onClick={() => window.dispatchEvent(new CustomEvent('sw:twin3d-theme', { detail: { theme: 'night' } }))}>夜景</button>{onClose && <button type="button" className="tw3-btn" onClick={onClose}>返回 GIS</button>}</>}
    legend={<div className="q3d-legend"><b>供水五级全流程 · {info.name}</b>
      <div className="q3d-chain" aria-label="供水水质监测链条">{STAGES.map((stage, i) => <span key={stage.key}><em>0{i + 1}</em>{stage.name}{i < STAGES.length - 1 && <i aria-hidden="true">→</i>}</span>)}</div>
      <span>三柱：余氯 mg/L · 浊度 NTU · pH，当前指标高亮</span>
      <span><i className="q3d-temperature" />余氯色温：高 → 低（0.60 → 0.05 mg/L）</span>
      <span><i className="q3d-diamond" style={{ background: toneCss(QUALITY_TONES.low) }} />余氯超限 <i className="q3d-triangle" style={{ background: toneCss(QUALITY_TONES.turb) }} />浊度超限 <i style={{ background: toneCss(QUALITY_TONES.near) }} />pH / 待核查 <i style={{ background: toneCss(QUALITY_TONES.missing) }} />缺测段</span>
      <small>{data.length} 个监测点 · {alerts} 个可信实测告警 · 当前{rainMmH ? rainMmH + ' mm/h 降雨' : '晴天'} · 色温为实测均值示意</small><T29supfMeta meta={dataMeta} /></div>}>
    {selected && <div className="q3d-selected" data-blockers=""><b>{selected.name}</b><T29supfRowMeta row={selected} /><span>余氯 {readingText(selected, 'cl')} mg/L · 浊度 {readingText(selected, 'turb')} NTU · pH {readingText(selected, 'ph')}</span>{alertText(selected, thresholds) && <small className="q3d-alert-text">{alertText(selected, thresholds)}</small>}{selected.issues?.length > 0 && <small>{Array.isArray(selected.issues) ? selected.issues.join('、') : selected.issues}</small>}<div style={{ marginTop: 4 }}><ModelBreakdownTrigger compact active={explodeOpen} label={explodeOpen ? '收起拆解' : '模型组成 / 拆解'} onClick={() => setExplodeOpen(v => !v)} /></div></div>}
    {!data.length && <div className="q3d-empty" role="status">暂无实测采样点 · 五级设施示意</div>}
    <label className="q3d-point-picker" data-blockers="">采样点<select aria-label="选择三维水质采样点" value={selected?.id ?? ''} onChange={event => { const point = data.find(item => String(item.id) === event.target.value); if (point) pickPoint(point) }}><option value="" disabled>选择实测点</option>{data.map(point => <option key={point.id} value={point.id}>{point.name}</option>)}</select></label>
    <div className="q3d-weather" data-blockers=""><StormSimBar scope="supply" compact /></div>
  </TwinCanvas>
}
