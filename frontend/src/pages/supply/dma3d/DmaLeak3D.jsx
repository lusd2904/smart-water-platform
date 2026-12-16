import React, { useCallback, useEffect, useRef, useState } from 'react'
import { t29supfReadingText } from '../t29supf'
import { T29supfMeta, T29supfRowMeta } from '../t29supf-ui'
import { TwinCanvas } from '../../../components/twin3d/index.js'
import { useStormSim } from '../../../components/twin3d/stormSim.js'
import StormSimBar from '../../../components/twin3d/StormSimBar.jsx'
import { createDmaPipeWorld } from './DmaPipeWorld.js'
import './dma3d.css'

const EMPTY_PIPES = Object.freeze([])
const MODES = [['normal', '正常工况'], ['burst', '爆管推演'], ['isolate', '关阀隔离']]

export default function DmaLeak3D({ dma, pipes = EMPTY_PIPES, burst = null, dataMeta, onPickPipe, onClose }) {
  const engineRef = useRef(null), worldRef = useRef(null), latest = useRef(null)
  const [engine, setEngine] = useState(null)
  const [mode, setMode] = useState('normal')
  const [inletPressure, setInletPressure] = useState(0.42)
  const [theme, setTheme] = useState(() => { try { return localStorage.getItem('sw:twin3d-theme') === 'night' ? 'night' : 'day' } catch { return 'day' } })
  const [soilOpacity, setSoilOpacity] = useState(0.18)
  const [error, setError] = useState(null)
  const [info, setInfo] = useState(null)
  const storm = useStormSim({ scope: 'network' })
  const pressText = t29supfReadingText(dma?.readings?.press || { value: dma?.press ?? dma?.pressureMPa ?? dma?.pressMPa, source: dma?.source, isDemo: dma?.isDemo, state: dma?.state, q: dma?.q, asOf: dma?.asOf }, 3, 'MPa')
  const flowText = t29supfReadingText(dma?.readings?.flow || { value: dma?.flow ?? dma?.flowM3h, source: dma?.source, isDemo: dma?.isDemo, state: dma?.state, q: dma?.q, asOf: dma?.asOf }, 1, 'm³/h')
  latest.current = { mode, inletPressure, burst, onPickPipe, storm: storm.state }
  const onReady = useCallback(instance => { engineRef.current = instance; setEngine(instance) }, [])
  useEffect(() => {
    if (!engine || engine.disposed) return
    let world
    try {
      world = createDmaPipeWorld(engine, { pipes, ...latest.current, onPickPipe: id => latest.current.onPickPipe?.(id) })
      worldRef.current = world; setInfo(world); setError(null)
      world.setTheme(theme); world.setCutaway(soilOpacity)
      if (typeof window !== 'undefined') window.__tw3dActiveTourHost = { engine, root: engine.root, world, scene: 'dma', getState: () => latest.current }
    } catch (cause) { setError(cause.message || 'DMA 场景加载失败') }
    return () => { world?.dispose(); if (worldRef.current === world) worldRef.current = null }
  }, [engine, pipes, dma?.id, burst?.pipe?.id])
  useEffect(() => { worldRef.current?.setScenario({ mode, inletPressure, burst, storm: storm.state }) }, [mode, inletPressure, burst, storm.state])
  useEffect(() => { worldRef.current?.setTheme(theme) }, [theme])
  useEffect(() => { worldRef.current?.setCutaway(soilOpacity) }, [soilOpacity])
  useEffect(() => {
    const apply = value => { const name = typeof value === 'string' ? value : value?.theme; if (name === 'day' || name === 'night') setTheme(name) }
    const onStorage = event => { if (event.key === 'sw:twin3d-theme') apply(event.newValue) }
    const onTheme = event => apply(event.detail)
    window.addEventListener('storage', onStorage); window.addEventListener('sw:twin3d-theme', onTheme)
    return () => { window.removeEventListener('storage', onStorage); window.removeEventListener('sw:twin3d-theme', onTheme) }
  }, [])
  useEffect(() => () => {
    worldRef.current?.dispose(); worldRef.current = null
    // TwinCanvas 负责 engine.dispose；主动释放 GL 上下文，供 GIS 重新创建。
    engineRef.current?.renderer.forceContextLoss()
  }, [])
  const tools = <div className="dma3d-tools">
    <div className="dma3d-modes" role="group" aria-label="本地水力推演工况">
      {MODES.map(([key, label]) => <button type="button" key={key} aria-pressed={mode === key} className={mode === key ? 'active' : ''} onClick={() => setMode(key)}>{label}</button>)}
    </div>
    <label className="dma3d-pressure">进口压力 <strong>{inletPressure.toFixed(2)} MPa</strong><input aria-label="进口压力微调" type="range" min="0.15" max="0.55" step="0.01" value={inletPressure} onChange={e => setInletPressure(Number(e.target.value))} /></label>
    <label className="dma3d-pressure">土层透视 <input aria-label="土层透明度" type="range" min="0.08" max="0.42" step="0.02" value={soilOpacity} onChange={e => setSoilOpacity(Number(e.target.value))} /></label>
    {onClose && <button type="button" className="dma3d-close" onClick={onClose}>返回 GIS 地图</button>}
  </div>
  return <div className="dma3d-shell">
    <TwinCanvas introScene="dma" className="dma3d-canvas" engineOpts={{ background: 0x0b1f38, shadowRadius: 40 }} onEngineReady={onReady} extraTools={tools} error={error}>
      <div className="dma3d-caption" data-blockers=""><b>{dma?.name || 'DMA 典型分区'}</b><span>供水十字街区 · 浅层土壤剖面</span>
        <T29supfRowMeta row={dma} /><T29supfMeta meta={dataMeta} />
        <span>{info?.isDemo ? '内置示意拓扑' : '分区管网示意'}{info?.total > info?.rendered ? ' · 展示 ' + info.rendered + '/' + info.total + ' 段' : ''}</span>
        <span className="dma3d-metrics">压力 {pressText} · 流量 {flowText} · 夜间最小流量 缺测（未接入同日计量）</span>
        <span className="dma3d-readonly">本地只读水力推演，不控制现场阀门</span>
      </div>
      <div className="dma3d-status" data-blockers="" aria-live="polite"><b>{MODES.find(x => x[0] === mode)?.[1]}</b>
        <span>{mode === 'normal' ? '按节点压力显示 HGL 水头曲面' : mode === 'burst' ? '喷水与压力下降为本地示意' : '红闪为推演影响片区 · 隔离段停止流动'}</span>
        <span>缺测管段不显示水头曲面、不播放流动；滑杆为本地推算参数</span>
      </div>
      <div className="dma3d-legend" data-blockers=""><span><i className="cool" />0.15 MPa</span><span><i className="mid" />0.35 MPa</span><span><i className="hot" />0.55 MPa</span></div>
      <div className="dma3d-storm" data-blockers=""><StormSimBar scope="network" compact /><span>{storm.state.rainMmH === 0 ? '晴昼基准' : storm.state.rainMmH < 10 ? '天气 1/6 · 微雨' : storm.state.rainMmH < 25 ? '天气 2/6 · 小雨' : storm.state.rainMmH < 40 ? '天气 3/6 · 中雨' : storm.state.rainMmH < 60 ? '天气 4/6 · 大雨' : storm.state.rainMmH < 80 ? '天气 5/6 · 暴雨' : '天气 6/6 · 特大暴雨'}</span></div>
    </TwinCanvas>
  </div>
}
