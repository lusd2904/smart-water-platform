import React, { useCallback, useEffect, useRef, useState } from 'react'
import { TwinCanvas } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { createUndergroundNetScene, createUndergroundNetViews } from './UndergroundNetScene'
import './net3d.css'

const EMPTY_ROWS = Object.freeze([])
const ENGINE_OPTIONS = Object.freeze({ fov: 32, near: .2, far: 600, background: 0x0b1f38, clipping: true })
const CLIP_RANGE = Object.freeze({ min: -8, max: .5, step: .2 })
const DEFAULT_CLIP_Y = 0.2

export default function UndergroundNet3D({ lines = EMPTY_ROWS, manholes = EMPTY_ROWS, sensors = EMPTY_ROWS, crossConnects = EMPTY_ROWS, trace, colorMode = 'kind', onPickPipe, onPickManhole, onBack }) {
  const [shellAlpha, setShellAlpha] = useState(0.15)
  const [clipY, setClipY] = useState(DEFAULT_CLIP_Y)
  const [view, setView] = useState('all')
  const [views, setViews] = useState(() => createUndergroundNetViews())
  const [picked, setPicked] = useState(null)
  const [empty, setEmpty] = useState(false)
  const [loadProgress, setLoadProgress] = useState(0)
  const [engine, setEngine] = useState(null)
  const [surfaceVisible, setSurfaceVisible] = useState(true)
  const footerRef = useRef(null), engineRef = useRef(null), sceneRef = useRef(null), stormRef = useRef(null), settingsRef = useRef(null)
  const stormSim = useStormSim()
  stormRef.current = stormSim
  settingsRef.current = { shellAlpha, clipY, view }

  const refit = useCallback(() => {
    const current = engineRef.current
    if (!current || current.disposed) return
    current.resize()
    const rect = current.host.getBoundingClientRect()
    const toolbar = current.host.parentElement.querySelector('.tw3-bar')?.getBoundingClientRect()
    const footer = footerRef.current?.getBoundingClientRect()
    current.host.parentElement.style.setProperty('--net3d-footer-height', (footer?.height || 0) + 'px')
    const framingPoints = sceneRef.current?.pipeEntries?.flatMap(entry => [entry.a, entry.b])
    const nextViews = createUndergroundNetViews(current.camera, sceneRef.current?.bounds, {
      top: Math.min(.12, Math.max(0, (toolbar?.bottom ?? rect.top) - rect.top + 12) / Math.max(1, rect.height)),
      bottom: Math.min(.4, Math.max(0, rect.bottom - (footer?.top ?? rect.bottom) + 12) / Math.max(1, rect.height)),
      left: .02, right: .02,
    }, framingPoints)
    const viewDistances = Object.values(nextViews).map(item => Math.hypot(...item.position.map((value, i) => value - item.target[i])))
    const farthestView = Math.max(...viewDistances)
    current.camera.far = Math.min(100000, Math.max(600, (sceneRef.current?.farthest ?? 0) + farthestView + 100, farthestView * 3))
    current.camera.updateProjectionMatrix()
    current.setViews(nextViews)
    current.animations.length = 0
    current.goView(settingsRef.current.view, true)
    sceneRef.current?.updateLabels?.()
    setViews(nextViews)
  }, [])
  const onEngineReady = useCallback(instance => { engineRef.current = instance; setEngine(instance) }, [])
  useEffect(() => {
    if (!engine) return
    const scene = createUndergroundNetScene(engine, {
      lines, manholes, sensors, crossConnects, trace, colorMode, shellAlpha: settingsRef.current.shellAlpha, stormRef, onLoadProgress: setLoadProgress,
      onPickPipe: pipe => { setPicked({ type: 'pipe', value: pipe }); onPickPipe?.(pipe) },
      onPickManhole: manhole => { setPicked({ type: 'manhole', value: manhole }); onPickManhole?.(manhole) },
    })
    sceneRef.current = scene
    scene.setSurfaceVisible?.(surfaceVisible)
    setPicked(null)
    setEmpty(!!scene.empty)
    scene.updateClip?.(settingsRef.current.clipY)
    scene.setShellAlpha?.(settingsRef.current.shellAlpha)
    engine.setShellOpacity(settingsRef.current.shellAlpha)
    refit()
    return () => { scene.dispose(); sceneRef.current = null }
  }, [engine, lines, manholes, sensors, crossConnects, trace, colorMode, onPickPipe, onPickManhole, refit])
  useEffect(() => {
    if (!engine) return
    const observer = new ResizeObserver(refit)
    observer.observe(engine.host)
    if (footerRef.current) observer.observe(footerRef.current)
    const toolbar = engine.host.parentElement.querySelector('.tw3-bar')
    if (toolbar) observer.observe(toolbar)
    return () => observer.disconnect()
  }, [engine, refit])
  useEffect(() => {
    if (!engine) return
    const syncTheme = event => {
      const value = event?.detail?.theme ?? event?.detail?.mode ?? event?.detail ?? 'day'
      const night = /night|dark|夜/i.test(String(value)) || value === true
      const background = night ? 0x040b16 : 0x0b1f38
      engine.scene.background?.set(background); engine.renderer.setClearColor(background, 1)
      if (engine.sun) engine.sun.intensity = night ? .4 : 1.65
      engine.markActive?.()
    }
    syncTheme()
    window.addEventListener('sw:twin3d-theme', syncTheme)
    return () => window.removeEventListener('sw:twin3d-theme', syncTheme)
  }, [engine])
  useEffect(() => () => { engineRef.current = null }, [])
  useEffect(() => { engine?.markActive?.() }, [engine, stormSim.state, stormSim.hydraulics])
  useEffect(() => { sceneRef.current?.setShellAlpha?.(shellAlpha) }, [shellAlpha])
  useEffect(() => { sceneRef.current?.updateClip?.(clipY) }, [clipY])

  const pickedData = picked?.value, pipe = picked?.type === 'pipe'
  const hasOtherPipes = (Array.isArray(lines) ? lines : []).some(row => {
    const kind = Array.isArray(row) ? row[1] : row?.kind
    return !/^(WS|污水|sewage|wastewater|YS|雨水|storm)/i.test(String(kind || ''))
  })
  const legend = colorMode === 'risk'
    ? [['#49dcb1', '低风险'], ['#ffd666', '中风险'], ['#ffa940', '较高风险'], ['#ff4d4f', '高风险'], ['#a9b5be', '检查井']]
    : colorMode === 'fullness'
      ? [['#49dcb1', '低充满度'], ['#ffa940', '较高充满度'], ['#ff4d4f', '高充满度'], ['#a9b5be', '检查井']]
      : [['#f59e0b', '污水管'], ['#38bdf8', '雨水管'], ...(hasOtherPipes ? [['#b37feb', '其他管线']] : []), ['#ff4d4f', '高风险标记'], ['#a9b5be', '检查井']]
  return <section className="underground-net3d" aria-label="地下管网三维舞台">
    <TwinCanvas introScene="network"
      engineOpts={ENGINE_OPTIONS}
      onEngineReady={onEngineReady}
      views={views}
      activeView={view}
      onView={setView}
      shellAlpha={shellAlpha}
      onShellAlpha={setShellAlpha}
      clipRange={CLIP_RANGE}
      clipLabel="开挖深度"
      clipValue={clipY}
      onClipChange={setClipY}
      extraTools={onBack && <button type="button" className="tw3-btn" onClick={onBack}>🗺️ 返回地理管网</button>}
      loadProgress={loadProgress / 100}
      className="underground-net3d__canvas"
    >
      <div ref={footerRef} className="underground-net3d__footer">
        <div className="underground-net3d__status" data-blockers="">
          <div className="underground-net3d__legend" aria-label="管网图例">{legend.map(([color, label]) => <span key={label}><i style={{ background: color }} />{label}</span>)}<span title="按 DN 80–2400 映射实体管径；缺高程时坡度与埋深为示意，低性能模式减少实例">按 DN 分级 · 近景展开井室、流槽与防坠圈</span></div>
          {loadProgress < 100 && <div className="underground-net3d__progress" role="status">管网场景加载 {loadProgress}%<span><i style={{ width: loadProgress + '%' }} /></span></div>}
          {lines?.length > (engine?.lowGpu ? 190 : 380) && <span className="underground-net3d__budget">已按类型与空间分布显示最多 {engine?.lowGpu ? 190 : 380} 条管线</span>}
        </div>
        <div className="underground-net3d__storm" data-blockers=""><StormSimBar scope="network" compact /></div>
      </div>
      <button type="button" className="underground-net3d__surface-toggle" aria-label="切换道路、街区与行道树地表参考" aria-pressed={surfaceVisible} onClick={() => { const next = !surfaceVisible; setSurfaceVisible(next); sceneRef.current?.setSurfaceVisible?.(next) }}>{surfaceVisible ? '隐藏地表' : '显示地表'}</button>
      {pickedData && <aside className="underground-net3d__card" data-blockers="">
        <button type="button" className="close" aria-label="关闭参数卡" onClick={() => setPicked(null)}>×</button>
        <strong>{pipe ? '管段参数' : '检查井参数'}</strong>
        <dl>
          {pipe ? <><dt>编号</dt><dd>{pickedData.id ?? '--'}</dd><dt>类型</dt><dd>{pickedData.kind ?? '--'}</dd><dt>管径</dt><dd>DN {pickedData.diameter ?? pickedData.d ?? '--'} mm</dd><dt>风险</dt><dd>{pickedData.risk ?? '--'}</dd><dt>埋深</dt><dd>{pickedData.depth ?? '--'} m</dd></> : <><dt>编号</dt><dd>{pickedData.code ?? pickedData.id ?? '--'}</dd><dt>类型</dt><dd>{pickedData.kind ?? '--'}</dd><dt>状态</dt><dd>{pickedData.status ?? '--'}</dd><dt>井深</dt><dd>{pickedData.depth ?? '--'} m</dd></>}
        </dl>
      </aside>}
      {empty && <div className="underground-net3d__empty" role="status">暂无管网数据，请调整视窗或筛选范围</div>}
    </TwinCanvas>
  </section>
}
