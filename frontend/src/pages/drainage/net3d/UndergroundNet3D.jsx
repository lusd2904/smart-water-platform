import React, { useCallback, useEffect, useRef, useState } from 'react'
import { TwinCanvas } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { createUndergroundNetScene } from './UndergroundNetScene'
import './net3d.css'

const VIEWS = {
  all: { label: '地下透视全景', position: [145, 115, 145], target: [0, -2, 0] },
  top: { label: '正射俯瞰', position: [0, 225, 0], target: [0, -2, 0] },
  section: { label: '低角度剖面', position: [165, 42, 18], target: [0, -3, 0] },
}

export default function UndergroundNet3D({ lines = [], manholes = [], sensors = [], crossConnects = [], trace, colorMode = 'kind', onPickPipe, onPickManhole }) {
  const [shellAlpha, setShellAlpha] = useState(0.35)
  const [clipY, setClipY] = useState(-0.2)
  const [view, setView] = useState('all')
  const [picked, setPicked] = useState(null)
  const [loadProgress, setLoadProgress] = useState(0)
  const engineRef = useRef(null), sceneRef = useRef(null), stormRef = useRef(null), settingsRef = useRef(null)
  const stormSim = useStormSim()
  stormRef.current = stormSim
  settingsRef.current = { shellAlpha, clipY, view }
  const buildScene = useCallback(engine => {
    sceneRef.current?.dispose?.()
    sceneRef.current = createUndergroundNetScene(engine, {
      lines, manholes, sensors, crossConnects, trace, colorMode, shellAlpha, stormRef, onLoadProgress: setLoadProgress,
      onPickPipe: pipe => { setPicked({ type: 'pipe', value: pipe }); onPickPipe?.(pipe) },
      onPickManhole: manhole => { setPicked({ type: 'manhole', value: manhole }); onPickManhole?.(manhole) },
    })
    engine.setViews(VIEWS)
    engine.goView(settingsRef.current.view, true)
    engine.setClipY(settingsRef.current.clipY)
    engine.setShellOpacity(settingsRef.current.shellAlpha)
  }, [lines, manholes, sensors, crossConnects, trace, colorMode, onPickPipe, onPickManhole])
  const onEngineReady = useCallback(engine => { engineRef.current = engine; buildScene(engine) }, [buildScene])
  useEffect(() => { if (engineRef.current) buildScene(engineRef.current) }, [buildScene])
  useEffect(() => () => { sceneRef.current?.dispose?.(); sceneRef.current = null; engineRef.current = null }, [])
  useEffect(() => { engineRef.current?.goView(view) }, [view])
  useEffect(() => { sceneRef.current?.setShellAlpha?.(shellAlpha); engineRef.current?.setShellOpacity?.(shellAlpha) }, [shellAlpha])
  useEffect(() => { engineRef.current?.setClipY?.(clipY) }, [clipY])

  const pickedData = picked?.value, pipe = picked?.type === 'pipe'
  return <section className="underground-net3d">
    <TwinCanvas
      engineOpts={{ fov: 42, near: 0.2, far: 600, background: 0x07111c, clipping: true }}
      onEngineReady={onEngineReady}
      views={VIEWS}
      activeView={view}
      onView={setView}
      shellAlpha={shellAlpha}
      onShellAlpha={setShellAlpha}
      clipRange={{ min: -8, max: 0.5, step: 0.2 }}
      clipValue={clipY}
      onClipChange={setClipY}
      onCanvasMiss={() => setPicked(null)}
      loadProgress={loadProgress / 100}
      className="underground-net3d__canvas"
    >
      <nav className="underground-net3d__views" aria-label="三维视角">
        {Object.entries(VIEWS).map(([key, item]) => <button type="button" key={key} className={view === key ? 'active' : ''} onClick={() => { setView(key); engineRef.current?.goView(key) }}>{item.label}</button>)}
      </nav>
      <label className="underground-net3d__slider underground-net3d__shell">地表透明度 <input type="range" min="0" max="1" step="0.05" value={shellAlpha} onChange={e => setShellAlpha(Number(e.target.value))} /><span>{Math.round(shellAlpha * 100)}%</span></label>
      <label className="underground-net3d__slider underground-net3d__clip">开挖深度 <input type="range" min="-8" max="0.5" step="0.2" value={clipY} onChange={e => setClipY(Number(e.target.value))} /><span>{clipY.toFixed(1)} m</span></label>
      <div className="underground-net3d__storm"><StormSimBar scope="network" /></div>
      {loadProgress < 100 && <div className="underground-net3d__progress" role="status">管网场景加载 {loadProgress}%<span><i style={{ width: loadProgress + '%' }} /></span></div>}
      {pickedData && <aside className="underground-net3d__card">
        <button type="button" className="close" aria-label="关闭参数卡" onClick={() => setPicked(null)}>×</button>
        <strong>{pipe ? '管段参数' : '检查井参数'}</strong>
        <dl>
          {pipe ? <><dt>编号</dt><dd>{pickedData.id ?? '--'}</dd><dt>类型</dt><dd>{pickedData.kind ?? '--'}</dd><dt>管径</dt><dd>DN {pickedData.diameter ?? pickedData.d ?? '--'} mm</dd><dt>风险</dt><dd>{pickedData.risk ?? '--'}</dd><dt>埋深</dt><dd>{pickedData.depth ?? '--'} m</dd></> : <><dt>编号</dt><dd>{pickedData.code ?? pickedData.id ?? '--'}</dd><dt>类型</dt><dd>{pickedData.kind ?? '--'}</dd><dt>状态</dt><dd>{pickedData.status ?? '--'}</dd><dt>井深</dt><dd>{pickedData.depth ?? '--'} m</dd></>}
        </dl>
      </aside>}
      {!lines.length && <div className="underground-net3d__empty">暂无管网数据，请调整视窗或筛选范围</div>}
      {lines.length > 380 && <span className="underground-net3d__budget">已按管径与风险优先显示 380 段</span>}
    </TwinCanvas>
  </section>
}
