import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { api } from '../../../api'
import { Chart, Tag, statusTag, fmt } from '../../../components/ui'
import { eqApi } from '../equipment/api'
import { PROC_M, procCodes, procSeries } from '../equipment/procSeries.js'
import { TwinWorld, VIEW_NAMES } from './world.js'
import { LINE_STYLE } from './flow.js'
import { C } from './core/palette.js'
import { Icon } from '../../../components/hud'
import CameraPopup from './CameraPopup.jsx'
import { createPortal } from 'react-dom'
import { useTwinCameras } from './camApi.js'
import SceneIntroButton from '../../../components/twin3d/intro/SceneIntroButton.jsx'
import { subscribeIntro } from '../../../components/twin3d/intro/introPause.js'
import { useStormSim } from '../../../components/twin3d/stormSim.js'
import { ModelExploder, ModelBreakdownPanel, ModelBreakdownTrigger } from '../../../components/twin3d/explode/index.js'
import './twin3d.css'

const healthColor = h => h >= 85 ? C.health : h >= 78 ? C.healthWarn : C.healthBad
const ST_N = { running: '运行', stopped: '备用', maintain: '检修', fault: '故障' }
const SERIES = [
  { code: 'vibration', name: '振动', unit: 'mm/s', color: C.seriesVib },
  { code: 'current', name: '电流', unit: 'A', color: C.seriesCurrent },
  { code: 'bearing_temp', name: '轴承温度', unit: '℃', color: C.seriesTemp },
  { code: 'freq', name: '频率', unit: 'Hz', color: C.seriesFreq },
]
const PRESENTATION_KEY = 'sw-platform:wwtp-presentation:v1'
const readPresentationMode = () => { try { return sessionStorage.getItem(PRESENTATION_KEY) === 'engineering' ? 'engineering' : 'operations' } catch { return 'operations' } }

// 三维孪生舞台：WebGL 场景 + 工具条 + 单元设备面板 + 设备详情（遥测曲线 + PHM AI 结论）
// cameras：摄像头列表（GET /ai/vision/cameras）；未传时按厂站自行拉取，传 null / [] 表示不显示
export default function Twin3D({ plant, units, stats, latest, onUnit, cameras, popupHost, anchors, focusUnitId }) {
  const hostRef = useRef(null), worldRef = useRef(null), introActiveRef = useRef(false), exploderRef = useRef(null)
  const [prog, setProg] = useState({ done: 0, total: 0 })
  const [ready, setReady] = useState(null)
  const [err, setErr] = useState(null)
  const [view, setView] = useState('all')
  const [patrol, setPatrol] = useState(null)
  const [opt, setOpt] = useState({ labels: true, flow: true, cams: true, cut: false })
  const [quality, setQuality] = useState('balanced')
  const [presentationMode, setPresentationMode] = useState(readPresentationMode)
  const presentationRef = useRef(presentationMode)
  const storm = useStormSim()
  const [hover, setHover] = useState(null)
  const [sel, setSel] = useState(null)          // unitId
  const [devs, setDevs] = useState(null)
  const [equip, setEquip] = useState(null)       // 选中设备 info
  const [devQ, setDevQ] = useState('all')
  // 摄像头图层
  const selfCams = useTwinCameras(cameras === undefined ? plant?.id : null)
  const cams = cameras === undefined ? selfCams : cameras
  const [cam, setCam] = useState(null)            // 弹窗中的摄像头
  const [camHover, setCamHover] = useState(null)
  const [bld, setBld] = useState(null)            // 分层展开中的建筑
  const [showAlm, setShowAlm] = useState(false)
  const [legendOpen, setLegendOpen] = useState(false)
  const [breakdownOpen, setBreakdownOpen] = useState(false)
  const [breakdownSnapshot, setBreakdownSnapshot] = useState(null)
  const [breakdownRatio, setBreakdownRatio] = useState(0.85)
  const [breakdownTargetId, setBreakdownTargetId] = useState(null)
  const [breakdownPartId, setBreakdownPartId] = useState(null)
  const [breakdownIsolate, setBreakdownIsolate] = useState(false)
  const unitKey = (units || []).map(u => u.id + u.name).join(',')
  useEffect(() => {
    return subscribeIntro(active => {
      introActiveRef.current = active
      const world = worldRef.current
      if (!world || world.disposed) return
      world._introRunning = !!active
    })
  }, [])
  useEffect(() => {
    let lastStep = ''
    const publishStep = () => {
      const dialog = document.querySelector('.scene-intro-dialog[aria-label="污水处理厂场景介绍"]')
      if (!dialog) {
        if (lastStep) window.dispatchEvent(new CustomEvent('sw:twin3d-tour', { detail: { clear: true } }))
        lastStep = ''
        return
      }
      const title = dialog.querySelector('.scene-intro-caption b')?.textContent?.trim()
      const caption = dialog.querySelector('.scene-intro-caption span')?.textContent?.trim()
      if (!title || title === lastStep) return
      lastStep = title
      window.dispatchEvent(new CustomEvent('sw:twin3d-tour', { detail: { step: { title, caption } } }))
    }
    const observer = new MutationObserver(publishStep)
    observer.observe(document.body, { childList: true, subtree: true, characterData: true })
    publishStep()
    return () => { observer.disconnect(); if (lastStep) window.dispatchEvent(new CustomEvent('sw:twin3d-tour', { detail: { clear: true } })) }
  }, [])

  // 构建/销毁（厂站或单元变化时重建，卸载时完整 dispose）
  useEffect(() => {
    if (!hostRef.current || !units?.length) return
    setReady(null); setErr(null); setSel(null); setEquip(null); setPatrol(null); setView('all'); setCam(null); setCamHover(null); setBld(null); setBreakdownOpen(false); setBreakdownTargetId(null)
    let w, alive = true
    try {
      w = new TwinWorld(hostRef.current, {
        plant, units, presentationMode: presentationRef.current,
        onEvent: (ev, a) => {
          if (!alive) return
          if (ev === 'progress') setProg(a)
          else if (ev === 'cut') setOpt(o => ({ ...o, cut: !!a }))
          else if (ev === 'ready') setReady(a)
          else if (ev === 'select') { setSel(a); setEquip(null); setDevQ('all'); setBreakdownOpen(false) }
          else if (ev === 'equip') setEquip(a)
          else if (ev === 'hover') setHover(a)
          else if (ev === 'patrol') { setPatrol(a); if (a != null) setBreakdownOpen(false) }
          else if (ev === 'view') setView(a)
          else if (ev === 'camera') setCam(a)
          else if (ev === 'camHover') setCamHover(a)
          else if (ev === 'explode') { setBld(a); if (a != null) setBreakdownOpen(false) }
          else if (ev === 'blank') { setBreakdownOpen(false); w.selectUnit(null) }
        },
      })
      worldRef.current = w
      if (introActiveRef.current) w._introRunning = true
      w.build().catch(e => { if (alive) { console.error(e); setReady(null); setErr(e.message || String(e)) } })
    } catch (e) { setErr(e.message || String(e)) }
    return () => {
      alive = false
      exploderRef.current?.dispose()
      exploderRef.current = null
      w?.dispose()
      worldRef.current = null
    }
  }, [plant?.id, unitKey])
  // T23 去顶：场景重建后按工具栏开关恢复
  useEffect(() => { if (ready) worldRef.current?.setCutAll(opt.cut) }, [ready])
  useEffect(() => { worldRef.current?.setWeatherState({ rainMmH: storm.state.rainMmH, durationH: storm.state.durationH, hydraulics: storm.hydraulics }) }, [storm.state.rainMmH, storm.state.durationH, storm.hydraulics])
  useEffect(() => {
    presentationRef.current = presentationMode
    worldRef.current?.setPresentationMode(presentationMode, false)
  }, [presentationMode])

  useEffect(() => { if (ready && worldRef.current) worldRef.current.setStats(stats || [], latest || {}) }, [ready, stats, latest])
  useEffect(() => { onUnit?.(sel) }, [sel])
  useEffect(() => {
    if (!ready || focusUnitId == null) return
    worldRef.current?.selectUnit(focusUnitId)
  }, [ready, focusUnitId])
  useEffect(() => { if (ready && worldRef.current) worldRef.current.setCameras(cams || []) }, [ready, cams])
  // 列表刷新后同步弹窗里的摄像头数据；摄像头已不在列表中则关闭弹窗
  useEffect(() => { if (!cam) return; const c = (cams || []).find(x => x.id === cam.id); if (!c) setCam(null); else if (c !== cam) setCam(c) }, [cams])

  // 单元设备清单
  useEffect(() => {
    if (sel == null || !plant) { setDevs(null); return }
    let alive = true; setDevs(null)
    api.plantDevices(plant.id, sel).then(d => { if (!alive) return; setDevs(d); worldRef.current?.bindDevices(sel, d) }).catch(() => alive && setDevs([]))
    return () => { alive = false }
  }, [sel, plant?.id])

  // T30：构筑物三维拆解只接受真实单体目标；未选中时默认定位 AAO 核心生物池。
  useEffect(() => {
    const w = worldRef.current
    if (!ready || !breakdownOpen || !w || w.disposed) {
      if (exploderRef.current) {
        exploderRef.current.dispose()
        exploderRef.current = null
      }
      if (w && !w.disposed) w.setBreakdownMode?.(false)
      setBreakdownSnapshot(null)
      setBreakdownPartId(null)
      setBreakdownIsolate(false)
      return undefined
    }
    const targets = w.getBreakdownTargets?.() || []
    const selectedTargetId = targets.some(target => target.id === breakdownTargetId)
      ? breakdownTargetId
      : targets.some(target => target.id === sel) ? sel : targets[0]?.id
    if (selectedTargetId == null) {
      w.setBreakdownMode?.(false)
      setBreakdownSnapshot(null)
      return undefined
    }
    if (selectedTargetId !== breakdownTargetId) setBreakdownTargetId(selectedTargetId)
    w.setBreakdownMode?.(true, selectedTargetId)
    setShowAlm(false)
    const target = w.getUnitBreakdownTarget(selectedTargetId)
    if (!target?.object) {
      w.setBreakdownMode?.(false)
      setBreakdownSnapshot(null)
      return undefined
    }
    const exploder = new ModelExploder({ onUpdate: () => worldRef.current?.requestRender?.() })
    exploderRef.current = exploder
    const snap = exploder.attach(target.object, { specKey: target.key, title: target.title, scene: w.scene })
    const nextRatio = 0.85
    exploder.setRatio(nextRatio)
    w.flyToBreakdownBounds?.(exploder.getExplodedBounds?.())
    setBreakdownRatio(nextRatio)
    setBreakdownPartId(null)
    setBreakdownIsolate(false)
    setBreakdownSnapshot({ ...snap, diagnostics: exploder.getDiagnostics?.() || snap.diagnostics })
    return () => {
      exploder.dispose()
      if (exploderRef.current === exploder) exploderRef.current = null
    }
  }, [ready, breakdownOpen, breakdownTargetId, sel])

  const toggleBreakdown = useCallback(() => {
    if (breakdownOpen) {
      setBreakdownOpen(false)
      return
    }
    setShowAlm(false)
    const targets = worldRef.current?.getBreakdownTargets?.() || []
    const selected = targets.find(target => target.id === sel) || targets[0]
    setBreakdownTargetId(selected?.id ?? null)
    if (selected) {
      setSel(selected.id)
      worldRef.current?.selectUnit(selected.id, { fly: false, silent: true })
    }
    setBreakdownOpen(true)
  }, [breakdownOpen, sel])
  const selectBreakdownTarget = useCallback(targetId => {
    setBreakdownTargetId(targetId)
    setBreakdownPartId(null)
    setBreakdownIsolate(false)
    setSel(targetId)
    worldRef.current?.selectUnit(targetId, { fly: false, silent: true })
  }, [])
  const handleBreakdownRatio = useCallback(next => {
    setBreakdownRatio(next)
    exploderRef.current?.setRatio(next)
  }, [])
  const handleBreakdownPart = useCallback(partId => {
    setBreakdownPartId(partId)
    if (!partId) setBreakdownIsolate(false)
    exploderRef.current?.highlightPart(partId, { isolate: partId ? breakdownIsolate : false })
  }, [breakdownIsolate])
  const handleBreakdownIsolate = useCallback(next => {
    setBreakdownIsolate(next)
    exploderRef.current?.highlightPart(breakdownPartId, { isolate: next })
  }, [breakdownPartId])

  const W = () => worldRef.current
  const breakdownTargets = breakdownOpen ? (W()?.getBreakdownTargets?.() || []) : []
  const choosePresentation = mode => {
    try { sessionStorage.setItem(PRESENTATION_KEY, mode) } catch { /* storage can be disabled */ }
    setPresentationMode(mode)
    W()?.setPresentationMode(mode)
  }
  const goView = k => { setBreakdownOpen(false); W()?.selectUnit(null); W()?.setExplode(null); W()?.setView(k); setPatrol(null) }
  const togglePatrol = () => { const w = W(); if (!w) return; if (w.patrol) { w.stopPatrol(); setPatrol(null) } else { setBreakdownOpen(false); w.setExplode(null); w.startPatrol() } }
  const closeCam = () => { W()?.setActiveCamera(null); setCam(null) }
  const toggle = k => {
    const v = !opt[k]; setOpt({ ...opt, [k]: v })
    if (k === 'labels') W()?.setLabels(v)
    else if (k === 'cams') { W()?.setCameraLayer(v); if (!v) { closeCam(); setCamHover(null) } }
    else if (k === 'cut') W()?.setCutAll(v)
    else W()?.setFlow(v)
  }
  const ust = stats?.find(s => s.unitId === sel)
  const unit = units?.find(u => u.id === sel)
  const devShown = useMemo(() => (devs || []).filter(d => devQ === 'all' || d.status === devQ).sort((a, b) => (a.status === 'fault' ? 0 : 1) - (b.status === 'fault' ? 0 : 1) || a.health - b.health), [devs, devQ])

  const pickDevice = d => {
    const w = W(); if (!w) return
    if (!w.focusEquipByDevice(d.id)) setEquip({ key: 'dev' + d.id, category: d.category, unitId: sel, device: d, noModel: true })
  }


  return <div className={'t3-stage' + (presentationMode === 'engineering' ? ' is-engineering' : '') + (err ? ' has-error' : '')} >
    <div className="t3-host" ref={hostRef} data-blockers=".t3-bottom-dock,.t3-bar,.t3-side,.t3-legend-dock,.t3-legend,.t3-patrol,.t3-cam,.sw-exp-panel" />
    {!ready && !err && <div className="t3-loading"><div className="ring" /><div>三维孪生场景加载中… {prog.total ? `模型 ${prog.done}/${prog.total}` : ''}</div></div>}
    {err && <div className="t3-loading err" role="status"><div>三维场景初始化失败：{err}</div><small>可使用场景介绍；也可点击页面右上角“二维流程”</small></div>}

    <div className="t3-bottom-dock">
      <div className="t3-bar" role="toolbar" aria-label="三维场景工具条（可横向滚动）" tabIndex={0}>
        <SceneIntroButton scene="wwtp" />
        <span className="t3-presentation" role="group" aria-label="三维视图模式">
          <button type="button" className={'t3-btn' + (presentationMode === 'operations' ? ' on' : '')} aria-pressed={presentationMode === 'operations'} onClick={() => choosePresentation('operations')}>运行态势</button>
          <button type="button" className={'t3-btn' + (presentationMode === 'engineering' ? ' on' : '')} aria-pressed={presentationMode === 'engineering'} onClick={() => choosePresentation('engineering')}>工程模型</button>
        </span>
        {Object.entries(VIEW_NAMES).map(([k, n]) => <button key={k} className={'t3-btn' + (view === k && !patrol && sel == null ? ' on' : '')} disabled={!ready} onClick={() => goView(k)}>{n}</button>)}
        <i className="sep" />
        <button className={'t3-btn' + (patrol ? ' on' : '')} disabled={!ready} onClick={togglePatrol}>{patrol ? '■ 停止巡检' : '▶ 虚拟巡检'}</button>
        <button className={'t3-btn' + (opt.labels ? ' on' : '')} onClick={() => toggle('labels')}>标签</button>
        <button className={'t3-btn' + (opt.flow ? ' on' : '')} onClick={() => toggle('flow')}>水流</button>
        <span className="t3-quality" aria-label="画质"><button className={'t3-btn' + (quality === 'ultra' ? ' on' : '')} disabled={!ready} onClick={() => { setQuality('ultra'); W()?.setQuality('ultra') }}>高清</button><button className={'t3-btn' + (quality === 'balanced' ? ' on' : '')} disabled={!ready} onClick={() => { setQuality('balanced'); W()?.setQuality('balanced') }}>自适应</button><button className={'t3-btn' + (quality === 'smooth' ? ' on' : '')} disabled={!ready} onClick={() => { setQuality('smooth'); W()?.setQuality('smooth') }}>流畅</button></span>
        <button className={'t3-btn' + (opt.cut ? ' on' : '')} disabled={!ready} title="隐藏厂房屋面、屋架与檐口以上墙体，露出室内设备（选中单元时自动去顶）" onClick={() => toggle('cut')}>去顶</button>
        <ModelBreakdownTrigger
          compact
          disabled={!ready}
          active={breakdownOpen}
          label={breakdownOpen ? '收起拆解' : (sel != null ? '拆解当前构筑物' : '模型拆解')}
          onClick={toggleBreakdown}
        />
        {cams?.length > 0 && <button className={'t3-btn' + (opt.cams ? ' on' : '')} onClick={() => toggle('cams')}>摄像头 <span className="num">{cams.length}</span></button>}
        <button className={'t3-btn' + (showAlm ? ' on' : '')} disabled={!ready} onClick={() => setShowAlm(v => { const next = !v; if (next) setBreakdownOpen(false); return next })}>报警{anchors?.length ? ` ${anchors.length}` : ''}</button>
        {!ready && !err && prog.total > 0 && <span className="t3-load-progress" style={{ display: 'inline-flex', alignItems: 'center', gap: 5, fontSize: 10, opacity: 0.8 }}><i style={{ display: 'block', width: 56, height: 2, background: `linear-gradient(90deg, ${C.cyan} ${Math.min(100, Math.round(prog.done / prog.total * 100))}%, #20344b 0)` }} />{Math.round(prog.done / prog.total * 100)}%</span>}
      </div>
    </div>

    {patrol && <PatrolBar world={W()} patrol={patrol} unit={units.find(u => u.id === patrol.unitId)}
      stat={stats?.find(s => s.unitId === patrol.unitId)} latest={latest} cams={cams} />}

    {bld && <div className="t3-patrol" style={{ pointerEvents: 'auto' }}><i className="pulse" />{bld.name} · 分层展开 <b>{bld.floors}</b> 层<button className="t3-btn" style={{ marginLeft: 10 }} onClick={() => W()?.setExplode(null)}>收起</button></div>}

    {hover && !camHover && !sel && (hover.unitId != null || hover.building) && <div className="t3-hover">{hover.equip ? `${hover.equip.category} · ` : ''}{hover.name}<small>{hover.building ? (hover.exploded ? '点击收起楼层' : '点击分层展开') : hover.equip ? '点击查看设备详情' : '点击查看单元设备'}</small></div>}

    {camHover && opt.cams && <div className="t3-hover">{camHover.name}<small>{camHover.code} · {camHover.online ? (camHover.pending24h ? `待处理 ${camHover.pending24h} · ` : '') + '点击查看监控画面' : '设备离线'}</small></div>}
    {/* T23：监控弹窗挂到宿主层（驾驶舱 HUD 两侧面板之上），不被面板遮挡；无宿主时原地渲染 */}
    {cam && opt.cams && (popupHost ? createPortal(<CameraPopup cam={cam} getWorld={W} onClose={closeCam} />, popupHost) : <CameraPopup cam={cam} getWorld={W} onClose={closeCam} />)}

    {showAlm && <div className="t3-side t3-alarms">
      <div className="hd"><b>报警定位</b><span className="muted">{anchors?.length || 0} 条</span><button className="x" style={{ marginLeft: 'auto' }} onClick={() => setShowAlm(false)}><Icon n="x" s={14} /></button></div>
      <div className="list">
        {(anchors || []).length ? anchors.map(a => <div key={a.alarmId} className="row" onClick={() => { if (a.unitId) W()?.selectUnit(a.unitId) }}>
          <div className="nm"><div>{a.title}</div><small>{a.unitName || '未匹配单元'}{a.deviceName ? ` · ${a.deviceName}` : ''}{a.cameraName ? ` · ${a.cameraName}${a.cameraOnline ? '' : '（离线）'}` : ''}</small></div>
        </div>) : <div className="empty">当前厂站无未关闭报警</div>}
      </div>
      <div className="ft">点击定位到工艺单元。处置在业务系统，这里不下发控制。</div>
    </div>}

    {sel != null && unit && <div className={'t3-side' + (equip ? ' wide' : '')}>
      {equip ? <DevicePanel equip={equip} plant={plant} stage={unit?.stage} onBack={() => { W()?.selectEquip(null); setEquip(null); W()?.flyToUnit(sel) }} onClose={() => { W()?.selectEquip(null); setEquip(null); W()?.selectUnit(null) }} /> : <>
      <div className="hd">
        <div className="t3-hd-title">
          <b>{unit.name}</b>
          <span className="muted">{unit.stage}</span>
        </div>
        <div className="t3-hd-actions">
          {(() => { const fi = W()?.byUnit.get(sel)?.find(it => it.obj.userData.floors); return fi ? <button className={'t3-btn' + (bld ? ' on' : '')} style={{ padding: '2px 8px', fontSize: 12 }} onClick={() => { if (!bld) setBreakdownOpen(false); W()?.setExplode(bld ? null : fi) }}>{bld ? '收起楼层' : '分层展开'}</button> : null })()}
          <ModelBreakdownTrigger
            compact
            active={breakdownOpen}
            label={breakdownOpen ? '收起拆解' : '模型组成 / 拆解'}
            onClick={() => setBreakdownOpen(v => !v)}
          />
          <button className="x" onClick={() => W()?.selectUnit(null)}><Icon n="x" s={14} /></button>
        </div>
      </div>
      <div className="kv">
        <div><span>设备</span><b>{ust?.total ?? '--'}</b></div>
        <div><span>运行</span><b style={{ color: C.run }}>{ust?.status?.running ?? 0}</b></div>
        <div><span>故障</span><b style={{ color: C.fault }}>{ust?.status?.fault ?? 0}</b></div>
        <div><span>检修</span><b style={{ color: C.maint }}>{ust?.status?.maintain ?? 0}</b></div>
        <div><span>健康度</span><b style={{ color: healthColor(ust?.avgHealth ?? 100) }}>{fmt(ust?.avgHealth, 1)}</b></div>
      </div>
      <div className="flt">{[['all', '全部'], ['fault', '故障'], ['maintain', '检修'], ['running', '运行']].map(([k, n]) =>
        <button key={k} className={devQ === k ? 'on' : ''} onClick={() => setDevQ(k)}>{n}{k !== 'all' && devs ? ` ${devs.filter(d => d.status === k).length}` : ''}</button>)}</div>
      <div className="list">
        {!devs ? <div className="loading">加载设备…</div> : !devShown.length ? <div className="empty">暂无设备</div> :
          devShown.map(d => <div key={d.id} className={'row' + (equip?.device?.id === d.id ? ' on' : '')} onClick={() => pickDevice(d)}>
            <i className={'dot st-' + d.status} />
            <div className="nm"><div>{d.name}</div><small className="num">{d.code} · {d.category}</small></div>
            <div className="hb"><span className="bar"><i style={{ width: d.health + '%', background: healthColor(d.health) }} /></span><span className="num">{fmt(d.health, 1)}</span></div>
            <span className={'st st-' + d.status}>{ST_N[d.status] || d.status}</span>
          </div>)}
      </div>
      <div className="ft">点击三维设备或列表定位 · 红色“!”为故障设备</div>
      </>}
    </div>}

    {breakdownOpen && breakdownSnapshot && (
      <ModelBreakdownPanel
        open={breakdownOpen}
        snapshot={breakdownSnapshot}
        ratio={breakdownRatio}
        onRatioChange={handleBreakdownRatio}
        activePartId={breakdownPartId}
        isolate={breakdownIsolate}
        onSelectPart={handleBreakdownPart}
        onToggleIsolate={handleBreakdownIsolate}
        onClose={() => setBreakdownOpen(false)}
        placement="left"
        targets={breakdownTargets}
        activeTargetId={breakdownTargetId}
        onSelectTarget={selectBreakdownTarget}
        modeBadge={'构筑物拆解 · ' + breakdownSnapshot.totalMeshes + ' 构件'}
      />
    )}

    <div className={'t3-legend-dock' + (legendOpen ? ' is-open' : '')}>
      <button
        type="button"
        className={'t3-legend-toggle' + (legendOpen ? ' on' : '')}
        aria-expanded={legendOpen}
        aria-label={legendOpen ? '收起三维图例' : '展开三维图例'}
        onClick={() => setLegendOpen(v => !v)}
      >
        <Icon n="layers" s={13} />
        <span>图例</span>
      </button>
      {legendOpen && (
        <div className="t3-legend">
          {[['run', '运行'], ['maint', '检修'], ['fault', '故障']].map(([k, n]) => <span key={k}><i className={'ring st-' + k} />{n}</span>)}
          <i className="sep" />
          {Object.entries(LINE_STYLE).map(([k, s]) => <span key={k}><i className="ln" style={{ background: s.color }} />{s.name}</span>)}
          <i className="sep" />
          {opt.cams && cams?.length > 0 && <><span><i className="cam on" />摄像头</span><span><i className="cam alarm" />待处理</span><span><i className="cam off" />离线</span></>}
          <i className="sep" />
          <span className="tip">旋转 · 平移 · 缩放 · 点击查看</span>
          {ready?.models?.placeholder?.length > 0 && <span className="tip" title={ready.models.placeholder.join(', ')}>精细模型 {ready.models.real.length}/{ready.models.real.length + ready.models.placeholder.length}</span>}
        </div>
      )}
    </div>
  </div>
}

// 设备详情：基本信息 + 苏水智脑 PHM 结论卡 + 遥测曲线
function DevicePanel({ equip, plant, stage, onBack, onClose }) {
  const d0 = equip.device
  const [tele, setTele] = useState(null), [phm, setPhm] = useState(null), [tab, setTab] = useState('vibration')
  useEffect(() => {
    if (!d0) return
    let alive = true; setTele(null); setPhm(null)
    api.deviceTelemetry(d0.id).then(r => alive && setTele(r)).catch(() => alive && setTele({ series: {} }))
    eqApi.phm(d0.id).then(r => alive && setPhm(r)).catch(e => alive && setPhm({ error: e.message }))
    return () => { alive = false }
  }, [d0?.id])

  const d = tele?.device || d0
  const series = tele?.series || {}
  const avail = SERIES.filter(s => series[s.code]?.length)
  const cur = avail.find(s => s.code === tab) || avail[0]
  // T23：设备未接入在线遥测 → 所属单元工艺曲线兜底（厂站级小时值，界面标注来源）
  const noTele = !!tele && avail.length === 0
  const pcodes = procCodes(stage, equip.category || d0?.category)
  const [proc, setProc] = useState(null)
  useEffect(() => {
    setProc(null)
    if (!noTele) return
    const pid = d0?.plantId || plant?.id
    if (!pid) { setProc({}); return }
    let alive = true
    api.plantSeries(pid, pcodes, 168).then(r => alive && setProc(r || {})).catch(() => alive && setProc({}))
    return () => { alive = false }
  }, [noTele, d0?.id, pcodes.join(',')])
  const pser = procSeries(pcodes).filter(s => proc?.[s.code]?.length)
  const pcur = pser.find(s => s.code === tab) || pser[0]
  const showProc = noTele && pser.length > 0
  const procOpt = useMemo(() => {
    if (!showProc || !pcur) return null
    const v = proc[pcur.code]
    return {
      grid: { left: 42, right: 10, top: 22, bottom: 22 }, legend: { show: false }, tooltip: { trigger: 'axis' },
      xAxis: { type: 'category', data: v.map(p => p[0]), axisLabel: { color: C.axis, interval: 47, formatter: x => x.slice(0, 5), fontSize: 10 } },
      yAxis: { type: 'value', scale: true, axisLabel: { color: C.axis, fontSize: 10 }, name: pcur.unit, nameTextStyle: { color: C.axis, fontSize: 10 } },
      series: [{ name: pcur.name, type: 'line', showSymbol: false, data: v.map(p => p[1]), lineStyle: { width: 1.2, color: pcur.color }, itemStyle: { color: pcur.color },
        areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: pcur.color + '55' }, { offset: 1, color: pcur.color + '00' }] } } }],
    }
  }, [proc, showProc, pcur?.code])
  const chartOpt = useMemo(() => {
    if (!cur) return null
    const v = series[cur.code]
    const base = {
      grid: { left: 38, right: 10, top: 22, bottom: 22 }, legend: { show: false }, tooltip: { trigger: 'axis' },
      xAxis: { type: 'category', data: v.map(p => p[0]), axisLabel: { color: C.axis, interval: 47, formatter: x => x.slice(0, 5), fontSize: 10 } },
      yAxis: { type: 'value', scale: true, axisLabel: { color: C.axis, fontSize: 10 }, name: cur.unit, nameTextStyle: { color: C.axis, fontSize: 10 } },
      series: [{ name: cur.name, type: 'line', showSymbol: false, data: v.map(p => p[1]), lineStyle: { width: 1.2, color: cur.color }, itemStyle: { color: cur.color },
        areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: cur.color + '55' }, { offset: 1, color: cur.color + '00' }] } } }],
    }
    if (cur.code === 'vibration' && phm && !phm.error && phm.projection?.length) {
      const proj = phm.projection.slice(1).map(p => p[0] + ' 预测')
      base.xAxis.data = [...base.xAxis.data, ...proj]
      base.xAxis.axisLabel.interval = 'auto'
      base.series.push({ name: '外推预测', type: 'line', showSymbol: false, data: [...Array(v.length - 1).fill(null), v[v.length - 1][1], ...phm.projection.slice(1).map(p => p[1])], lineStyle: { type: 'dashed', color: C.healthBad, width: 1.6 }, itemStyle: { color: C.healthBad } })
      base.series[0].markLine = { symbol: 'none', silent: true, data: [
        { yAxis: phm.alarmThreshold ?? 4.5, lineStyle: { color: C.idle, type: 'dashed' }, label: { formatter: '报警', color: C.idle, fontSize: 10, position: 'insideStartTop' } },
        { yAxis: phm.tripThreshold ?? 7.1, lineStyle: { color: C.fault, type: 'dashed' }, label: { formatter: '停机', color: C.fault, fontSize: 10, position: 'insideStartTop' } }] }
    }
    return base
  }, [tele, phm, cur?.code])
  const ai = phm && !phm.error ? {
    conclusion: phm.conclusion,
    evidence: phm.hasData ? `当前振动 ${phm.current} mm/s，趋势 ${phm.slopePerDay > 0 ? '+' : ''}${phm.slopePerDay} mm/s/天（R²=${phm.r2}），24h 峰值 ${phm.max24h}，轴承温度 ${phm.tempNow}℃；${phm.method}` : `${phm.method || '无在线振动数据'}；健康度 ${fmt(d?.health, 1)}`,
    confidence: phm.hasData ? Math.round(55 + (phm.r2 || 0) * 40) : 60,
    action: (phm.advice || []).join('；'),
    level: phm.level,
  } : null
  return <div className="t3-dev">
    <div className="hd"><button className="back" onClick={onBack}><Icon n="chevLeft" s={13} />设备列表</button><span className="cat">{equip.category}</span><b>{d ? d.name : '未绑定台账设备'}</b>{onClose && <button className="x" title="关闭" onClick={onClose}><Icon n="x" s={14} /></button>}</div>
    {!d ? <div className="empty">该部件在设备台账中暂无对应记录</div> : <div className="bd">
      <div className="kv">
        <div><span>编号</span><b className="num">{d.code}</b></div>
        <div><span>状态</span><b>{statusTag(d.status)}{d.critical && <Tag c="red">关键</Tag>}</b></div>
        <div><span>健康度</span><b style={{ color: healthColor(d.health) }} className="num">{fmt(d.health, 1)}</b></div>
        <div><span>型号/厂家</span><b>{d.model} · {d.maker}</b></div>
        <div><span>功率</span><b className="num">{fmt(d.powerKw, 1)} kW</b></div>
        <div><span>累计运行</span><b className="num">{fmt(d.runHours, 0)} h</b></div>
      </div>
      <div className="sec-t">预测性维护</div>
      {!phm ? <div className="loading">苏水智脑·水务大模型 分析中…</div> : phm.error ? <div className="empty">{phm.error}</div> :
        <div className={'t3-ai ' + (ai.level === 'danger' ? 'red' : ai.level === 'warning' ? 'orange' : '')}>
          <div className="h"><i className="spark" /><span className="brand">苏水智脑·水务大模型</span>
            {phm.hasData && <span className="rul">剩余寿命 <b className="num">{phm.daysToTrip === 0 ? '0' : phm.daysToTrip < 0 || phm.rulDays >= 365 ? '>365' : fmt(phm.rulDays, 0)}</b> 天</span>}
            <span className="cf">置信度 <b className="num">{ai.confidence}%</b></span></div>
          <div className="c"><span>结论</span>{ai.conclusion}</div>
          <div className="e"><span>依据</span>{ai.evidence}</div>
          <div className="a"><span>建议</span>{ai.action}</div>
        </div>}
      <div className="sec-t">{showProc ? '所属单元工艺曲线' : '运行曲线'} · 近7天 {(showProc ? pser : avail).length > 0 && <span className="tabs">{(showProc ? pser : avail).map(s => <button key={s.code} className={(showProc ? pcur : cur)?.code === s.code ? 'on' : ''} onClick={() => setTab(s.code)}>{s.name}</button>)}</span>}</div>
      <div className="chart">{!tele || (noTele && !proc) ? <div className="loading">加载中…</div> : chartOpt ? <Chart option={chartOpt} /> : procOpt ? <Chart option={procOpt} /> : <div className="empty">该设备未接入在线监测，所属单元近 7 天亦无工艺数据</div>}</div>
      {showProc && <div className="src">设备未接入在线遥测，以上为{stage ? `「${stage}」` : '所属厂站'}工艺监测小时值（厂站级），仅供参考</div>}
    </div>}
  </div>
}

function PatrolBar({ world, patrol, unit, stat, latest, cams }) {
  const point = procCodes(unit?.stage, unit?.name).find(code => latest?.[code] != null)
  const video = (cams || []).filter(c => c.unitId === patrol.unitId)
  const online = video.filter(c => c.online).length
  return <div className="t3-patrol p5a-patrol">
    <select aria-label="巡检预设路线" value={patrol.route} onChange={e => world.startPatrol(e.target.value)}>
      <option value="all">全厂工艺线</option><option value="water">水处理主线</option><option value="reverse">全厂逆向复核</option>
    </select>
    <button className="p5a-action" onClick={() => world.nextPatrol(-1)}>上一站</button>
    <button className="p5a-action" onClick={() => world.pausePatrol()}>{patrol.paused ? '播放' : '暂停'}</button>
    <button className="p5a-action" onClick={() => world.nextPatrol()}>下一站</button>
    <b>{patrol.i + 1}/{patrol.n} · {patrol.name}</b>
    <span>{point ? `${PROC_M[point].name} ${fmt(latest[point], 2)} ${PROC_M[point].unit}` : '暂无关联测点'}</span>
    <span>模拟视频 {video.length ? `${online}/${video.length} 在线` : '未绑定'}</span>
    <small>设备 {stat?.total ?? '—'} 台 · 故障 {stat?.status?.fault ?? 0} · 健康 {fmt(stat?.avgHealth)} · 演示口径，非考核</small>
  </div>
}
