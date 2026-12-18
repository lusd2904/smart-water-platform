import { t29supfReadingText } from '../t29supf'
import { T29supfRowMeta, T29supfMeta } from '../t29supf-ui'
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects, ModelBreakdownTrigger } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim.js'
import StormSimBar from '../../../components/twin3d/StormSimBar.jsx'
import { build as buildRoom } from './sec_room.js'
import { build as buildSkid } from './sec_skid.js'
import { build as buildTank } from './sec_tank.js'
import { applyLowGpuRenderBudget, mountLowGpuScene, startLowGpuAnimation } from '../../drainage/pump3d/lowGpuRuntime.js'
import './sec3d.css'

const VIEWS = {
  all: { pos: [12, 10, 15], target: [0, 1.9, 0], label: '泵房全景' },
  skid: { pos: [7.4, 5.4, 8.5], target: [1, 1.4, -.65], label: '变频泵组' },
  tank: { pos: [-7.4, 5.2, 8], target: [-3.7, 1.7, -1.9], label: '水箱透视' },
  security: { pos: [9.5, 5.4, 11], target: [4.5, 1.8, 3.8], label: '门禁与安防' },
}
const num = v => v == null || v === '' || !Number.isFinite(Number(v)) ? null : Number(v)
const fmt = (v, d = 2) => num(v) == null ? '--' : num(v).toFixed(d)
const isOverdue = tank => num(tank?.remainDays) < 0 || /逾期/.test(tank?.cleanState || '')
const isQualityBad = pumphouse => (num(pumphouse?.cl) != null && num(pumphouse.cl) < .05) || (num(pumphouse?.turb) != null && num(pumphouse.turb) > 1)
const signalOn = value => value === true || value === 1 || /^(1|true|open|opened|alarm|fault|active|开启|打开|报警|故障)$/i.test(String(value ?? '').trim())
function lowGpuFlow(points, color) {
  const curve = new THREE.CatmullRomCurve3(points.map(point => new THREE.Vector3(...point)))
  const geometry = new THREE.TubeGeometry(curve, Math.max(16, points.length * 8), .19, 6, false)
  const material = new THREE.MeshLambertMaterial({ color, emissive: color, emissiveIntensity: .3 })
  const mesh = new THREE.Mesh(geometry, material)
  return { mesh, update() {}, dispose() { geometry.dispose(); material.dispose() } }
}
function securitySignal(security, names) {
  if (!security) return null
  const rows = Array.isArray(security) ? security : [...(security.points || security.list || security.items || [])]
  const row = rows.find(item => names.some(name => new RegExp(name, 'i').test(String(item.name || item.type || item.category || item.code || ''))))
  if (row) {
    const value = row.alarm ?? row.alarmState ?? row.status ?? row.value ?? row.state
    if (value == null || row.online === false || /^(unknown|offline|unavailable|未接入|未知|离线)$/i.test(String(value).trim())) return null
    return signalOn(value)
  }
  const direct = names.map(name => security[name]).find(value => value != null)
  if (direct != null) return signalOn(direct)
  return null
}
const securityText = value => value == null ? '未知/未接入' : value ? '告警' : '正常'

export default function Secondary3D({ pumphouse = {}, tank = {}, dataMeta, security = null, onClose }) {
  const engineRef = useRef(null), loaderRef = useRef(null), modelsRef = useRef(null), partsRef = useRef({ sec_tank: null, sec_skid: null, sec_room: null, secondary: null }), effectsRef = useRef([]), weatherRef = useRef(null), stateRef = useRef(null), selectRef = useRef(null), stopLowGpuAnimationRef = useRef(null), tourHostRef = useRef(null)
  const [activeView, setActiveView] = useState('all'), [shellAlpha, setShellAlpha] = useState(.22), [clipValue, setClipValue] = useState(null)
  const [selected, setSelected] = useState(null), [engineReady, setEngineReady] = useState(false), [roofCut, setRoofCut] = useState(true), [loadProgress, setLoadProgress] = useState(0)
  const [error, setError] = useState(null)
  const [daylight, setDaylight] = useState(true)
  const [explodeOpen, setExplodeOpen] = useState(false)
  const storm = useStormSim({ scope: 'network' })
  const rain = Number(storm.state?.rainMmH) || 0
  const measuredPressure = num(pumphouse.outP); const simulatedPressure = measuredPressure == null ? null : Math.max(0, measuredPressure - rain / 1000 * (storm.hydraulics?.pipe?.pressureKpa || 0) / 165)
  const readingText = (key, digits = 2, unit = '') => t29supfReadingText(pumphouse.readings?.[key] || { value: pumphouse[key], source: pumphouse.source, isDemo: pumphouse.isDemo, state: pumphouse.state, q: pumphouse.q, asOf: pumphouse.asOf }, digits, unit)
  const simulatedSump = Math.min(0.72, (storm.hydraulics?.pump?.wetwellRiseM || 0) * 0.2)
  const state = useMemo(() => ({
    tankPct: num(pumphouse.tank), pumpsRunning: num(tank.pumpsRunning), pumpsTotal: num(tank.pumpsTotal),
    pumpsFault: num(tank.pumpsFault), outP: num(pumphouse.outP),
    cleanOverdue: isOverdue(tank), qualityBad: isQualityBad(pumphouse),
    doorOpen: securitySignal(security, ['doorOpen', 'door', '门禁']) ?? (pumphouse.door == null ? null : signalOn(pumphouse.door)),
    floodAlarm: securitySignal(security, ['floodAlarm', 'flood', 'water', '水浸']),
    smokeAlarm: securitySignal(security, ['smokeAlarm', 'smoke', '烟感']),
  }), [pumphouse, tank, security])
  stateRef.current = { ...state, simSumpLevel: simulatedSump, simulatedPressure, simRain: rain }
  useEffect(() => {
    const host = { scene: 'secondary', getView: () => activeView, setView: view => { if (VIEWS[view]) setActiveView(view) }, views: VIEWS, engine: engineRef.current }
    tourHostRef.current = host
    window.__tw3dActiveTourHost = host
    return () => { if (window.__tw3dActiveTourHost === host) delete window.__tw3dActiveTourHost; if (tourHostRef.current === host) tourHostRef.current = null }
  }, [activeView])
  selectRef.current = obj => {
    if (!obj) { setSelected(null); return }
    let hit = obj
    while (hit && !hit.userData?.__equip && hit.parent) hit = hit.parent
    const e = hit?.userData?.__equip
    if (e) setSelected(e)
    else if (/tank/i.test(obj.name || '')) setSelected({ category: '水箱', name: 'SUS304 生活水箱' })
    else if (/pump/i.test(obj.name || '')) setSelected({ category: '水泵', name: obj.name })
    else if (obj.name) setSelected({ category: '安防设备', name: obj.name })
  }

  const onEngineReady = useCallback(engine => {
    if (!engine || engineRef.current === engine) return
    engineRef.current = engine; setError(null)
    if (tourHostRef.current) tourHostRef.current.engine = engine
    engine.scene.background = new THREE.Color(0x0b1f38)
    engine.renderer?.setClearColor?.(0x0b1f38, 1)
    engine.scene.traverse(light => { if (light.isHemisphereLight) light.intensity = 1.15; else if (light.isDirectionalLight) light.intensity = 1.35 })
    weatherRef.current?.dispose?.()
    weatherRef.current = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [28, 24], height: 15, count: engine.lowGpu ? 96 : 300 }) || null
    applyLowGpuRenderBudget(engine)
    stopLowGpuAnimationRef.current = startLowGpuAnimation(engine, () => !engine.disposed)
    try {
      setEngineReady(false); setLoadProgress(0)
      const buildSafely = (build, name) => {
        try {
          const model = build({ state: stateRef.current, lowGpu: engine.lowGpu })
          if (model?.isObject3D) return model
          setError(`${name}模型未能构建，已使用空场景占位`)
        } catch (_) { setError(`${name}模型暂不可用，其余设备仍可查看`) }
        const fallback = new THREE.Group(); fallback.name = `${name}-fallback`; return fallback
      }
      const stage = new THREE.Group(); stage.name = 'secondary-pumphouse'; stage.visible = false; engine.root.add(stage)
      modelsRef.current = { room: new THREE.Group(), skid: new THREE.Group(), tank: new THREE.Group(), stage }
      partsRef.current = { sec_tank: null, sec_skid: null, sec_room: null, secondary: stage }
      const mountModel = (key, build, name, position) => ({ name, build: () => {
        const model = buildSafely(build, name); model.position?.set?.(...position)
        const allEquip = Array.isArray(model.userData?.equip) ? model.userData.equip : []
        allEquip.forEach(e => { if (e?.object?.userData) e.object.userData.__equip = e })
        modelsRef.current[key] = model
        if (key === 'tank') partsRef.current.sec_tank = model
        else if (key === 'skid') partsRef.current.sec_skid = model
        else if (key === 'room') partsRef.current.sec_room = model
        return model
      } })
      const tasks = [
        mountModel('room', buildRoom, '泵房结构', [0, 0, 0]),
        mountModel('skid', buildSkid, '泵组与流道', [.7, 0, -.45]),
        mountModel('tank', buildTank, '生活水箱', [-3.65, 0, -1.65]),
      ]
      engine.setViews(VIEWS); engine.goView('all', true); engine.setRoofCut?.(true, stage); engine.setShellOpacity?.(shellAlpha, stage)
      engine.setTick((t, dt) => {
        const live = stateRef.current, models = modelsRef.current
        models?.room?.userData?.updateState?.(live); models?.skid?.userData?.updateState?.({ ...live, outP: live.simulatedPressure, status: live.outP == null ? 'missing' : live.status }); models?.tank?.userData?.updateState?.(live)
        models?.room?.userData?.animate?.(t, dt, live); models?.skid?.userData?.animate?.(t, dt, live); models?.tank?.userData?.animate?.(t, dt, live)
        effectsRef.current.forEach(fx => { const t29supfRunning = live.outP != null && live.pumpsRunning != null && live.pumpsRunning > 0; if (fx.mesh) fx.mesh.visible = t29supfRunning; try { if (t29supfRunning) fx?.update?.(dt) } catch (_) {} })
        weatherRef.current?.update?.(t, dt, Math.min(1, (live?.simRain || 0) / 100))
      })
      tasks.push({ name: '工艺流光', build: () => {
        const points = [[-2.6, 2.18, -.15], [-1.2, 2.18, -.15], [1.6, 2.18, -.15], [3.2, 2.18, -.15]]
        const flow = engine.lowGpu ? lowGpuFlow(points, 0x38bdf8) : WaterEffects?.createFlowPipe?.(points, { radius: .19, color: 0x38bdf8, arrowColor: 0xe0f2fe, speed: .8 })
        if (flow?.mesh?.isObject3D) { effectsRef.current.push(flow); return flow.mesh }
        setError('水流特效暂不可用，泵房模型仍可查看'); return null
      } })
      try {
        const options = { root: stage, clipAxis: 'x', onProgress: progress => setLoadProgress(progress.pct), onError: cause => setError(cause?.message || '泵房场景装配失败'), onDone: () => {
          if (engine.disposed) return
          stage.visible = true
          const tankModel = modelsRef.current?.tank
          const tankAnchor = tankModel?.position?.clone?.()?.add?.(new THREE.Vector3(0, 2.3, 0)) || new THREE.Vector3(-3.65, 2.3, -1.65)
          engine.setLabels?.([
            { id: 'tank', html: '生活水箱', anchor: tankAnchor, priority: 4 },
            { id: 'skid', html: '无负压变频泵组', anchor: new THREE.Vector3(.7, 2.0, -.45), priority: 3 },
          ])
          setLoadProgress(1); setEngineReady(true); engine.markActive()
        } }
        loaderRef.current = engine.lowGpu ? mountLowGpuScene(engine, tasks, options) : engine.mountProgressive(tasks, { ...options, onePerFrame: true })
      } catch (cause) { setError(cause?.message || '水流特效暂不可用') }
    } catch (e) { setError(e?.message || '泵房场景初始化失败'); setEngineReady(true) }
  }, [shellAlpha])

  useEffect(() => {
    const models = modelsRef.current
    if (!models) return
    models.room.userData.updateState?.(state); models.skid.userData.updateState?.(state); models.tank.userData.updateState?.(state)
    engineRef.current?.markActive?.()
  }, [state])
  useEffect(() => { engineRef.current?.goView(activeView) }, [activeView])
  useEffect(() => { engineRef.current?.setRoofCut?.(roofCut); engineRef.current?.markActive?.() }, [roofCut])
  useEffect(() => { engineRef.current?.setShellOpacity?.(shellAlpha); engineRef.current?.markActive?.() }, [shellAlpha])
  useEffect(() => { engineRef.current?.setClipX?.(clipValue); engineRef.current?.markActive?.() }, [clipValue])
  useEffect(() => { const engine = engineRef.current; if (engine?.scene) { const color = daylight ? 0x0b1f38 : 0x040b16; engine.scene.background = new THREE.Color(color); engine.renderer?.setClearColor?.(color, 1); engine.scene.traverse(light => { if (light.isHemisphereLight) light.intensity = daylight ? 1.15 : .48; else if (light.isDirectionalLight) light.intensity = daylight ? 1.35 : .55 }); engine.markActive?.() } }, [daylight])
  useEffect(() => { engineRef.current?.markActive?.(1200) }, [rain])
  useEffect(() => () => {
    loaderRef.current?.cancel?.(); loaderRef.current = null
        effectsRef.current.forEach(effect => effect.dispose?.()); effectsRef.current = []
        weatherRef.current?.dispose?.(); weatherRef.current = null
        stopLowGpuAnimationRef.current?.(); stopLowGpuAnimationRef.current = null
    modelsRef.current?.stage?.removeFromParent?.()
    modelsRef.current = null; partsRef.current = { sec_tank: null, sec_skid: null, sec_room: null, secondary: null }; engineRef.current = null
  }, [])
  useEffect(() => { if (!selected) setExplodeOpen(false) }, [selected])
  useEffect(() => { setSelected(null); setExplodeOpen(false) }, [pumphouse?.id])

  const explodeTarget = useMemo(() => {
    if (!selected) return null
    const parts = partsRef.current || {}
    const hint = `${selected.category || ''} ${selected.name || ''} ${selected.label || ''}`
    if (/水箱/.test(hint)) {
      return { object: parts.sec_tank || null, key: 'sec_tank', title: selected.name || selected.label || 'SUS304 拼装不锈钢水箱' }
    }
    if (/水泵|泵组|泵撬|稳流|气压罐|总管|压力变送|配电柜|控制柜/.test(hint)) {
      return { object: parts.sec_skid || null, key: 'sec_skid', title: selected.name || selected.label || '无负压变频供水泵撬' }
    }
    if (/机房|安防|门禁|水浸|烟感|摄像机|排涝|消毒|水质|环境|防淹/.test(hint)) {
      return { object: parts.sec_room || null, key: 'sec_room', title: selected.name || selected.label || '二次供水洁净机房环境' }
    }
    return { object: parts.secondary || null, key: 'secondary', title: pumphouse.name || '标准化二次供水泵房' }
  }, [selected, engineReady, pumphouse.name])

  const detail = selected || { category: '泵房', name: pumphouse.name || '二次供水泵房' }
  const rows = detail.category === '水箱' ? [
    ['液位', readingText('tankPct', 1, '%')], ['水箱容积', tank.tankM3 == null ? '--' : fmt(tank.tankM3, 1) + ' m³'],
    ['余氯', readingText('cl', 2, 'mg/L')], ['浊度', readingText('turb', 2, 'NTU')], ['清洗状态', '演示/台账种子 · ' + (tank.cleanState || '--')],
    ['剩余清洗天数', tank.remainDays == null ? '--' : tank.remainDays + ' 天'], ['吨水电耗', tank.kwhPerM3 == null ? '--' : fmt(tank.kwhPerM3, 3) + ' kWh/m³'],
  ] : detail.category === '水泵' ? [
    ['运行 / 总台数', (tank.pumpsRunning ?? '--') + ' / ' + (tank.pumpsTotal ?? '--')], ['故障台数', tank.pumpsFault ?? '--'],
    ['出口压力', readingText('outP', 3, 'MPa')], ['压力设定', fmt(pumphouse.setP, 2) + ' MPa'], ['泵房模式', pumphouse.mode || '--'],
  ] : [
    ['门禁', state.doorOpen == null ? '未知/未接入' : state.doorOpen ? '已开启/告警' : '关闭/正常'], ['水浸', securityText(state.floodAlarm)], ['烟感', securityText(state.smokeAlarm)],
    ['余氯 / 浊度', readingText('cl', 2, 'mg/L') + ' · ' + readingText('turb', 2, 'NTU')], ['状态', pumphouse.status ?? '缺测（未接入）'],
  ]
  return <div className="sec3d" style={{ position: 'absolute', inset: 0, zIndex: 1 }} role="dialog" aria-label="二次供水泵房三维孪生"><T29supfMeta meta={dataMeta} /><T29supfRowMeta row={pumphouse} /><T29supfMeta meta={tank.energyMeta} />
    <TwinCanvas introScene="secondary" explodeScene="secondary" explodeTarget={explodeTarget} explodeOpen={explodeOpen} onExplodeOpenChange={setExplodeOpen} hideToolbarExplode hideViewBar className="sec3d__canvas" engineOpts={{ clipping: true, onSelect: object => selectRef.current?.(object), onHover: object => { if (object) engineRef.current?.markActive?.() } }}
      views={VIEWS} activeView={activeView} onView={setActiveView} roofCut={roofCut} onRoofCut={setRoofCut}
      shellAlpha={shellAlpha} onShellAlpha={setShellAlpha} clipValue={clipValue} onClipChange={setClipValue} clipLabel="内部剖切" clipAxis="x"
      labelsOn hoverText loading={!engineReady} error={error} onEngineReady={onEngineReady}
      extraTools={<button type="button" onClick={() => setClipValue(v => v == null ? 0 : null)}>{clipValue == null ? '开启剖切' : '关闭剖切'}</button>}
      legend={<><span><i className="run" />运行</span><span><i className="idle" />待机</span><span><i className="fault" />故障</span></>}>
      <div className="sec3d__header"><div><b>{pumphouse.name || '二次供水泵房'}</b><small>{pumphouse.code || pumphouse.id || '--'} · {pumphouse.unit || '室内精细孪生'}</small></div><button type="button" aria-label="关闭" onClick={onClose}>×</button></div>
      <nav className="sec3d__views" aria-label="泵房视角">{Object.entries(VIEWS).map(([key, view]) => <button type="button" key={key} className={activeView === key ? 'active' : ''} onClick={() => setActiveView(key)}>{view.label}</button>)}</nav>
      <div className="sec3d__storm"><StormSimBar scope="network" compact /><small>本地暴雨情景推演 · 不修改真实硬件安防与水质数据</small></div>
      <div className="sec3d__metrics"><span>出水 <b>{readingText('outP', 3, 'MPa')}</b></span><span>水箱 <b>{readingText('tankPct', 1, '%')}</b></span><span>泵组 <b>{tank.pumpsRunning ?? '--'}/{tank.pumpsTotal ?? '--'}</b></span></div>
      <div className="sec3d__metrics" aria-label="P5 安防状态"><span>门禁 <b>{state.doorOpen == null ? '未知/未接入' : state.doorOpen ? '告警' : '正常'}</b></span><span>水浸 <b>{securityText(state.floodAlarm)}</b></span><span>烟感 <b>{securityText(state.smokeAlarm)}</b></span></div>
      <div className="sec3d__sim-readout"><span>推演来水压力 <b>{simulatedPressure == null ? '缺测（未接入压力）' : simulatedPressure.toFixed(3) + ' MPa'}</b></span><span>集水坑推演水位 <b>{Math.round(simulatedSump * 100)} cm</b></span><span>{simulatedSump >= .45 ? '推演水位告警' : '推演水位正常'}</span></div>
      {selected && <aside className="sec3d__detail"><button type="button" aria-label="关闭设备详情" onClick={() => { setSelected(null); setExplodeOpen(false) }}>×</button><small>{detail.category}</small><h3>{detail.name || detail.label || detail.key}</h3><p style={{ margin: '0 0 10px' }}><ModelBreakdownTrigger compact active={explodeOpen} label={explodeOpen ? '收起拆解' : '模型组成 / 拆解'} onClick={() => setExplodeOpen(v => !v)} /></p>{rows.map(([label, value]) => <div key={label}><span>{label}</span><b>{value}</b></div>)}</aside>}
      <footer className="sec3d__note">实时只读 · {pumphouse.households == null ? '--' : pumphouse.households + ' 户'} · 清洗周期 180 天</footer>
    </TwinCanvas>
  </div>
}
