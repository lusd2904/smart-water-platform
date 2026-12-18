import React, { useCallback, useEffect, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinEngine } from './TwinEngine.js'
import SceneIntroButton from './intro/SceneIntroButton.jsx'
import { subscribeIntro } from './intro/introPause.js'
import { ModelExploder, ModelBreakdownPanel, ModelBreakdownTrigger } from './explode/index.js'
import './twin3d.css'

const EMPTY_OPTIONS = Object.freeze({})

export function TwinCanvas({ className = '', style, engineOpts = EMPTY_OPTIONS, views, activeView, onView, roofCut, onRoofCut, shellAlpha, onShellAlpha, clipRange, clipValue, onClipChange, clipLabel = '剖切', clipAxis = 'y', patrol, onPatrol, labelsOn, onLabelsOn, extraTools, introScene, explodeScene, explodeTarget, explodeOpen, onExplodeOpenChange, explodeTargets, activeExplodeTargetId, onSelectExplodeTarget, hideToolbarExplode = false, hideViewBar = false, disableExplode = false, legend, hoverText, loading, error, onEngineReady, quality: qualityProp, onQualityChange, loadProgress, overlayBar, children }) {
  const hostRef = useRef(null), engineRef = useRef(null), latest = useRef(null), exploderRef = useRef(null), explodeCameraRef = useRef(null), explodeLabelsRef = useRef(null)
  const [engine, setEngine] = useState(null), [initError, setInitError] = useState(null), [themeMode, setThemeMode] = useState('day')
  const [webglLost, setWebglLost] = useState(false), [sceneEpoch, setSceneEpoch] = useState(0)
  const [quality, setQuality] = useState(qualityProp || engineOpts.quality || 'balanced'), [progressVisible, setProgressVisible] = useState(false)
  const [innerExplodeOpen, setInnerExplodeOpen] = useState(false)
  const [explodeSnapshot, setExplodeSnapshot] = useState(null)
  const [explodeRatio, setExplodeRatio] = useState(0.85)
  const [explodePartId, setExplodePartId] = useState(null)
  const [explodeIsolate, setExplodeIsolate] = useState(false)
  const isExplodeOpen = explodeOpen !== undefined ? !!explodeOpen : innerExplodeOpen
  const setExplodeOpen = useCallback(next => {
    const val = typeof next === 'function' ? !!next(isExplodeOpen) : !!next
    if (explodeOpen === undefined) setInnerExplodeOpen(val)
    onExplodeOpenChange?.(val)
  }, [explodeOpen, isExplodeOpen, onExplodeOpenChange])
  const handleReinitScene = useCallback(() => {
    // 递增重建序号以释放旧渲染器并重新初始化 WebGL 上下文
    setWebglLost(false)
    setInitError(null)
    setSceneEpoch(epoch => epoch + 1)
  }, [])
  latest.current = { engineOpts, onEngineReady }
  useEffect(() => {
    if (!engine) return undefined
    if (!disableExplode && isExplodeOpen) {
      if (!explodeCameraRef.current && engine.camera && engine.controls) {
        explodeCameraRef.current = { position: engine.camera.position.clone(), target: engine.controls.target.clone() }
        explodeLabelsRef.current = engine.labelsOn ?? labelsOn ?? true
      }
      engine.setLabelsVisible?.(false)
      return undefined
    }
    if (explodeLabelsRef.current != null) engine.setLabelsVisible?.(explodeLabelsRef.current)
    const saved = explodeCameraRef.current
    explodeLabelsRef.current = null
    explodeCameraRef.current = null
    if (saved && engine.camera && engine.controls) engine.flyTo?.(saved.position, saved.target, 1.1)
    return undefined
  }, [disableExplode, isExplodeOpen, engine])
  useEffect(() => {
    let active = true
    let instance
    let canvas = null
    const onContextLost = event => {
      event.preventDefault()
      if (!active) return
      setWebglLost(true)
      instance?.pause?.('webgl-context-lost')
    }
    const onContextRestored = () => {
      if (!active) return
      // 上下文恢复后自动清理错误态并递增重建 key，确保材质/环境贴图/场景完整刷新
      setWebglLost(false)
      setInitError(null)
      setSceneEpoch(epoch => epoch + 1)
    }
    setWebglLost(false)
    try {
      instance = new TwinEngine(hostRef.current, latest.current.engineOpts)
      engineRef.current = instance; setEngine(instance); setInitError(null)
      canvas = instance.renderer?.domElement || hostRef.current?.querySelector('canvas') || null
      if (canvas) {
        canvas.addEventListener('webglcontextlost', onContextLost, false)
        canvas.addEventListener('webglcontextrestored', onContextRestored, false)
      }
      latest.current.onEngineReady?.(instance)
    } catch (cause) {
      instance?.dispose()
      if (active) {
        setEngine(null)
        setInitError(cause?.message || '三维场景初始化失败')
      }
    }
    return () => {
      active = false
      if (canvas) {
        canvas.removeEventListener('webglcontextlost', onContextLost, false)
        canvas.removeEventListener('webglcontextrestored', onContextRestored, false)
      }
      exploderRef.current?.dispose(); exploderRef.current = null
      instance?.dispose()
      if (engineRef.current === instance) engineRef.current = null
    }
  }, [sceneEpoch])
  // 按需挂载/释放三维拆解引擎：默认关闭时零资源创建、零性能开销
  useEffect(() => {
    if (disableExplode || !isExplodeOpen || !engine) {
      if (exploderRef.current) {
        exploderRef.current.reset()
        exploderRef.current = null
      }
      setExplodeSnapshot(null)
      setExplodePartId(null)
      setExplodeIsolate(false)
      return undefined
    }
    const targetObj = explodeTarget?.object || engine.root
    const specKey = explodeTarget?.key || explodeScene || introScene || 'generic'
    const title = explodeTarget?.title || ''
    const exploder = new ModelExploder({ onUpdate: () => engine.markActive?.(1200) })
    exploderRef.current = exploder
    exploder.attach(targetObj, { specKey, title, scene: engine.scene })
    const nextRatio = 0.85
    exploder.setRatio(nextRatio)
    const bounds = exploder.getExplodedBounds?.()
    if (bounds && !bounds.isEmpty() && engine.camera && engine.controls) {
      const sphere = bounds.getBoundingSphere(new THREE.Sphere())
      const cameraDirection = engine.camera.position.clone().sub(engine.controls.target)
      if (cameraDirection.lengthSq() < 1e-5) cameraDirection.set(0.42, 0.72, 1)
      cameraDirection.normalize()
      const distance = Math.max(sphere.radius * 1.18 / Math.sin(THREE.MathUtils.degToRad(engine.camera.fov) / 2), 8)
      const target = sphere.center.clone()
      const right = new THREE.Vector3().crossVectors(new THREE.Vector3(0, 1, 0), cameraDirection).normalize()
      const hostWidth = hostRef.current?.clientWidth || 1280
      const panelWidth = Math.min(320, hostWidth * 0.25)
      const viewWidth = 2 * distance * Math.tan(THREE.MathUtils.degToRad(engine.camera.fov) / 2) * engine.camera.aspect
      const padding = panelWidth / 2 / hostWidth * viewWidth
      target.addScaledVector(right, -padding)
      const position = target.clone().addScaledVector(cameraDirection, distance)
      engine.flyTo?.(position, target, 1.25)
    }
    setExplodeRatio(nextRatio)
    setExplodePartId(null)
    setExplodeIsolate(false)
    setExplodeSnapshot(exploder.getSnapshot())
    return () => {
      exploder.dispose()
      if (exploderRef.current === exploder) exploderRef.current = null
    }
  }, [disableExplode, isExplodeOpen, engine, explodeTarget?.object, explodeTarget?.key, explodeTarget?.title, explodeScene, introScene])
  const handleExplodeRatio = useCallback(next => {
    setExplodeRatio(next)
    exploderRef.current?.setRatio(next)
  }, [])
  const handleExplodePart = useCallback(partId => {
    setExplodePartId(partId)
    if (!partId) setExplodeIsolate(false)
    exploderRef.current?.highlightPart(partId, { isolate: partId ? explodeIsolate : false })
  }, [explodeIsolate])
  const handleExplodeIsolate = useCallback(next => {
    setExplodeIsolate(next)
    exploderRef.current?.highlightPart(explodePartId, { isolate: next })
  }, [explodePartId])
  useEffect(() => { engine?.setViews(views || {}) }, [engine, views])
  useEffect(() => {
    if (!engine) return undefined
    setThemeMode(engine.getThemeMode())
    const onTheme = event => { if (event.detail?.mode === 'day' || event.detail?.mode === 'night') setThemeMode(event.detail.mode) }
    window.addEventListener('sw:twin3d-theme', onTheme)
    return () => window.removeEventListener('sw:twin3d-theme', onTheme)
  }, [engine])
  useEffect(() => {
    if (!engine) return undefined
    return subscribeIntro(active => { if (active) engine.pause('intro'); else engine.resume('intro') })
  }, [engine])
  useEffect(() => { if (qualityProp) setQuality(qualityProp) }, [qualityProp])
  useEffect(() => { engine?.setQuality(quality) }, [engine, quality])
  const progress = typeof loadProgress === 'number' ? { pct: loadProgress } : loadProgress
  const progressPct = progress == null ? 1 : Math.max(0, Math.min(1, (progress.pct ?? (progress.total ? progress.loaded / progress.total : 0)) > 1 ? (progress.pct ?? 0) / 100 : (progress.pct ?? (progress.total ? progress.loaded / progress.total : 0))))
  useEffect(() => { if (loadProgress == null) { setProgressVisible(false); return } if (progressPct < 1) { setProgressVisible(true); return } const timer = setTimeout(() => setProgressVisible(false), 700); return () => clearTimeout(timer) }, [loadProgress, progressPct])
  const changeQuality = mode => { setQuality(mode); engineRef.current?.setQuality(mode); onQualityChange?.(mode) }
  useEffect(() => { if (activeView != null) engine?.goView(activeView) }, [engine, activeView, views])
  useEffect(() => { if (roofCut != null) engine?.setRoofCut(roofCut) }, [engine, roofCut])
  useEffect(() => { if (shellAlpha != null) engine?.setShellOpacity(shellAlpha) }, [engine, shellAlpha])
  useEffect(() => { if (!engine) return; engine.setClipX(null); engine.setClipY(null); if (clipRange && clipValue != null) clipAxis === 'x' ? engine.setClipX(clipValue) : engine.setClipY(clipValue) }, [engine, clipRange, clipValue, clipAxis])
  useEffect(() => {
    if (labelsOn == null) return
    if (isExplodeOpen) {
      explodeLabelsRef.current = !!labelsOn
      return
    }
    engine?.setLabelsVisible(labelsOn)
  }, [engine, labelsOn, isExplodeOpen])
  useEffect(() => { if (!engine) return; if (patrol) engine.startPatrol(Object.keys(views || {})); else engine.stopPatrol(); return () => engine.stopPatrol() }, [engine, patrol, views])
  const min = Array.isArray(clipRange) ? clipRange[0] : clipRange?.min
  const max = Array.isArray(clipRange) ? clipRange[1] : clipRange?.max
  const step = (Array.isArray(clipRange) ? clipRange[2] : clipRange?.step) || 0.1
  const problem = error || initError
  return <div className={'tw3-root ' + className} style={style}>
    <div ref={hostRef} className="tw3-host" />
    <div className="tw3-bar" data-blockers="" role="toolbar" aria-label="三维场景工具">
      {!hideViewBar && Object.keys(views || {}).length > 0 && <div className="tw3-view-group">{Object.entries(views).map(([key, view]) => <button type="button" key={key} aria-pressed={activeView === key} className={'tw3-btn' + (activeView === key ? ' tw3-active' : '')} onClick={() => { engineRef.current?.goView(key); onView?.(key) }}>{view?.label || view?.name || key}</button>)}</div>}
      {onRoofCut && <button type="button" aria-pressed={!!roofCut} className={'tw3-btn' + (roofCut ? ' tw3-active' : '')} onClick={() => { engine?.setRoofCut(!roofCut); onRoofCut(!roofCut) }}>去顶</button>}
      {onShellAlpha && <label className="tw3-control"><span>外壳</span><input aria-label="外壳透视" type="range" min="0" max="1" step="0.01" value={shellAlpha ?? 1} onChange={e => { const value = Number(e.target.value); engine?.setShellOpacity(value); onShellAlpha(value) }} /></label>}
      {clipRange && <label className="tw3-control"><span>{clipLabel}</span><input aria-label={clipLabel} type="range" min={min} max={max} step={step} value={clipValue ?? max} onChange={e => { const value = Number(e.target.value); clipAxis === 'x' ? engine?.setClipX(value) : engine?.setClipY(value); onClipChange?.(value) }} /></label>}
      {onPatrol && <button type="button" aria-pressed={!!patrol} className={'tw3-btn' + (patrol ? ' tw3-active' : '')} onClick={() => onPatrol(!patrol)}>{patrol ? '停止巡检' : '自动巡检'}</button>}
      <button type="button" className="tw3-btn tw3-theme-btn" aria-pressed={themeMode === 'day'} aria-label={themeMode === 'day' ? '切换到夜景' : '切换到日景'} onClick={() => engineRef.current?.setThemeMode(themeMode === 'day' ? 'night' : 'day')}>{themeMode === 'day' ? '☀ 日景' : '🌙 夜景'}</button>
      {onLabelsOn && <button type="button" aria-pressed={labelsOn !== false} className={'tw3-btn' + (labelsOn !== false ? ' tw3-active' : '')} onClick={() => onLabelsOn(labelsOn === false)}>{labelsOn !== false ? '隐藏标牌' : '显示标牌'}</button>}
      <div className="tw3-quality" role="group" aria-label="清晰度">{[['ultra', '高清'], ['balanced', '均衡'], ['smooth', '流畅']].map(([mode, label]) => <button type="button" key={mode} aria-pressed={quality === mode} className={'tw3-quality-btn' + (quality === mode ? ' tw3-active' : '')} onClick={() => changeQuality(mode)}>{label}</button>)}</div>
      {(extraTools || introScene || (!disableExplode && !hideToolbarExplode)) && <div className="tw3-extra">{introScene && <SceneIntroButton scene={introScene} engine={engine} />}{!disableExplode && !hideToolbarExplode && <ModelBreakdownTrigger compact active={isExplodeOpen} label={isExplodeOpen ? '收起拆解' : (explodeTarget?.title ? '拆解当前模型' : '模型拆解')} onClick={() => setExplodeOpen(!isExplodeOpen)} />}{extraTools}</div>}
      {overlayBar && <div className="tw3-overlay-bar">{overlayBar}</div>}
    </div>
    {loadProgress != null && <div className={'tw3-progress' + (progressVisible ? ' tw3-progress-visible' : '')} role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(progressPct * 100)} aria-label={progress?.currentName || '场景装配进度'}><span style={{ width: `${progressPct * 100}%` }} /><small>{progressPct < 1 ? (progress?.currentName || '场景装配中') : '场景就绪'}</small></div>}
    {legend && <div className="tw3-legend" data-blockers="">{legend}</div>}
    {hoverText && <div className="tw3-hover" data-blockers="">{hoverText}</div>}
    {loading && <div className="tw3-loading" data-blockers="" role="status"><span className="tw3-spinner" />{typeof loading === 'string' ? loading : '场景加载中'}</div>}
    {problem && !webglLost && <div className="tw3-error" data-blockers="" role="alert">{typeof problem === 'string' ? problem : problem.message || '三维场景加载失败'}</div>}
    {webglLost && (
      <div
        className="tw3-context-lost"
        data-blockers=""
        role="alert"
        aria-live="assertive"
        style={{
          position: 'absolute',
          top: '50%',
          left: '50%',
          transform: 'translate(-50%, -50%)',
          zIndex: 10,
          width: 'min(360px, calc(100% - 32px))',
          padding: '16px 18px',
          borderRadius: 10,
          border: '1px solid rgba(56, 189, 248, 0.45)',
          background: 'linear-gradient(155deg, rgba(8, 25, 50, 0.9), rgba(5, 16, 34, 0.92))',
          boxShadow: 'inset 0 0 0 1px rgba(56, 189, 248, 0.1), 0 14px 36px rgba(2, 8, 22, 0.58)',
          backdropFilter: 'blur(12px)',
          color: '#e0f2fe',
          textAlign: 'center',
          boxSizing: 'border-box',
        }}
      >
        <div style={{ fontSize: 13.5, fontWeight: 600, color: '#bae6fd', marginBottom: 6 }}>
          三维渲染上下文异常
        </div>
        <div style={{ fontSize: 12.5, lineHeight: 1.55, color: '#cbd5e1', marginBottom: 12 }}>
          WebGL 3D 渲染上下文已挂起或被浏览器回收
        </div>
        <button
          type="button"
          className="tw3-btn tw3-active"
          style={{
            padding: '5px 14px',
            borderRadius: 6,
            fontSize: 12.5,
            fontWeight: 600,
          }}
          onClick={handleReinitScene}
        >
          重新初始化三维场景
        </button>
      </div>
    )}
    {!disableExplode && isExplodeOpen && explodeSnapshot && (
      <ModelBreakdownPanel
        open={isExplodeOpen}
        snapshot={explodeSnapshot}
        ratio={explodeRatio}
        onRatioChange={handleExplodeRatio}
        activePartId={explodePartId}
        isolate={explodeIsolate}
        onSelectPart={handleExplodePart}
        onToggleIsolate={handleExplodeIsolate}
        onClose={() => setExplodeOpen(false)}
        targets={explodeTargets}
        activeTargetId={activeExplodeTargetId}
        onSelectTarget={onSelectExplodeTarget}
        modeBadge={explodeTarget?.object ? `单体拆解 · ${explodeSnapshot.totalMeshes} 构件` : `全场景拆解 · ${explodeSnapshot.totalMeshes} 构件`}
      />
    )}
    {children && <div className="tw3-overlay">{children}</div>}
  </div>
}

export default TwinCanvas
