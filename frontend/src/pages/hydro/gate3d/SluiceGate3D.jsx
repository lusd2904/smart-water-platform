import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas } from '../../../components/twin3d/TwinCanvas.jsx'
import { createFlowRibbon, createSprayJet, createWaterSurface } from '../../../components/twin3d/waterFx.js'
import { build } from './hyd_sluice_gate.js'
import { watchModelFrame } from '../twin3d/sceneLayout.js'
import './gate3d.css'

const clamp = (v, a, b) => Math.max(a, Math.min(b, v))
const finite = (v, fallback) => v != null && v !== '' && Number.isFinite(Number(v)) ? Number(v) : fallback
const readOpen = gate => { const v = finite(gate?.openingPct ?? gate?.opening ?? gate?.openRate, 0); return clamp(v > 1 ? v / 100 : v, 0, 1) }

export default function SluiceGate3D({ gate, gates = [], onSelectGate }) {
  const [preview, setPreview] = useState(null), [roofCut, setRoofCut] = useState(false), [snapshot, setSnapshot] = useState({})
  const engineRef = useRef(null), refs = useRef(null), [loadProgress, setLoadProgress] = useState(0)
  const views = useMemo(() => ({ all: { label: '水闸全景' } }), [])
  const selectRef = useRef(null)
  const sourceGates = useMemo(() => (Array.isArray(gates) && gates.length ? gates : [gate, gate, gate, gate, gate]).slice(0, 5), [gates, gate])
  const initial = useMemo(() => sourceGates.map(readOpen), [sourceGates])
  const openings = preview == null ? initial : initial.map(() => preview)
  const upstream = finite(gate?.upstreamLevel ?? gate?.upstreamWaterLevel, 12.4), downstream = finite(gate?.downstreamLevel ?? gate?.downstreamWaterLevel, 6.8)
  const head = Math.max(0, upstream - downstream), totalFlow = openings.reduce((sum, value) => sum + value * 42 * Math.sqrt(Math.max(head, 0)), 0)
  const ecoFlow = finite(gate?.ecoFlow ?? gate?.ecologicalFlow, 0.8), ecoTarget = finite(gate?.ecoTarget ?? gate?.ecologicalTarget, 0.6), ecoOk = ecoFlow >= ecoTarget
  const live = useRef(null)
  live.current = { openings, totalFlow, head, upstream, downstream, ecoFlow, ecoOk }
  selectRef.current = data => { if (!data) onSelectGate?.(null); else if (data.key) onSelectGate?.(sourceGates[Number(data.key.split('-')[1]) - 1] || gate) }
  const setup = useCallback(engine => {
    engineRef.current = engine
    const value = live.current
    const stage = new THREE.Group(); stage.name = 'sluice-gate-stage'; stage.visible = false; engine.root.add(stage)
    const current = { stage, model: null, up: null, down: null, spray: null, flows: [], fish: null, stopFraming: null, loader: null }
    refs.current = current
    engine.setViews(views)
    const tasks = [
      { name: '水闸枢纽与五孔闸门', build: () => { current.model = build({ state: { openings: value.openings, outflow: value.totalFlow } }); return current.model } },
      { name: '上游水面', build: () => { current.up = createWaterSurface({ width: 22, depth: 44, color: 0x287b9c, opacity: 0.55, segX: engine.lowGpu ? 14 : 32, segZ: engine.lowGpu ? 22 : 48 }); current.up.mesh.position.set(-18, 4.3, 0); return current.up.mesh } },
      { name: '下游水面', build: () => { current.down = createWaterSurface({ width: 19, depth: 28, color: 0x36a8b8, opacity: 0.58, segX: engine.lowGpu ? 12 : 28, segZ: engine.lowGpu ? 16 : 32 }); current.down.mesh.position.set(17, 1.8, 0); return current.down.mesh } },
      { name: '逐孔加速泄流', build: () => {
        const flowGroup = new THREE.Group(); flowGroup.name = '过闸泄流加速水纹'
        for (let i = 0; i < 5; i++) {
          const z = -10 + i * 5
          const flow = createFlowRibbon([[-9, 4.3, z], [-1, 4.0, z], [4, 2.5, z], [12, 1.9, z]], { width: 2.0, color: 0x55d7e9, arrowColor: 0xe7fcff, speed: 0.9 })
          current.flows.push(flow); flowGroup.add(flow.mesh)
        }
        return flowGroup
      } },
      { name: '泄流喷雾', build: () => { current.spray = createSprayJet({ count: engine.lowGpu ? 48 : 240, origin: [1, 6, 0], dir: [1, -0.38, 0], spread: 2.2, speed: 8, width: 20, color: 0xb3ecf5 }); return current.spray.points } },
      { name: '生态鱼道流线', build: () => { current.fish = createFlowRibbon([[13, 1.1, -14], [15, 1.2, -8], [17, 1.3, -2], [15, 1.4, 5], [17, 1.7, 12]], { width: 1.25, color: 0x32c78e, arrowColor: 0x9bffcf, speed: 1.1 }); return current.fish.mesh } },
    ]
    current.loader = engine.mountProgressive(tasks, { root: stage, onePerFrame: true, onProgress: progress => setLoadProgress(progress.pct), onDone: () => {
      stage.visible = true
      current.stopFraming = watchModelFrame(engine, [current.model], { views, direction: [1, .8, 1.15], insets: { top: 236, bottom: 126, left: 16, right: 16 } })
      setLoadProgress(1)
      engine.setTick((t, dt) => {
      const scene = refs.current; if (!scene?.model || !scene.up || !scene.down || !scene.spray || !scene.fish) return
      const value = live.current
      scene.model.userData.updateState({ openings: value.openings, outflow: value.totalFlow, status: value.totalFlow > 0.1 ? '泄流' : '待机' })
      scene.model.userData.animate(t, dt); scene.up.update(t); scene.down.update(t); scene.fish.update(dt)
      scene.up.setLevel(4.3 + value.upstream - 12.4); scene.down.setLevel(1.8 + value.downstream - 6.8)
      scene.flows.forEach((flow, index) => {
        const opening = value.openings[index] || 0
        flow.mesh.visible = opening > 0.002 && value.head > 0.001
        flow.mesh.scale.z = Math.max(0.08, opening)
        flow.mesh.position.z = (-10 + index * 5) * (1 - flow.mesh.scale.z)
        flow.mesh.position.y = value.downstream - 6.8
        flow.update(dt * (0.25 + Math.sqrt(value.head * 2) * (0.4 + opening)))
      })
      scene.spray.update(dt, clamp(value.totalFlow / 240, 0, 1) * clamp(value.head / 5, 0.25, 1))
      if (Math.floor(t * 4) !== Math.floor((t - dt) * 4)) setSnapshot(value)
      })
      engine.refreshShadow()
    } })
  }, [views])
  useEffect(() => () => {
    const current = refs.current
    if (!current) return
    current.loader?.cancel?.(); current.stopFraming?.()
    engineRef.current?.setTick(null)
    current.stage?.removeFromParent?.()
    for (const effect of [current.up, current.down, current.spray, current.fish, ...current.flows]) {
      effect?.mesh?.removeFromParent(); effect?.points?.removeFromParent(); effect?.dispose?.()
    }
    refs.current = null
  }, [])
  const engineOpts = useMemo(() => ({ background: 0x061321, clipping: false, shadowRadius: 42, onSelect: data => selectRef.current?.(data) }), [])
  const extraTools = <button type="button" className="tw3-btn" aria-pressed={roofCut} onClick={() => { engineRef.current?.setRoofCut(!roofCut); setRoofCut(v => !v) }}>{roofCut ? '恢复机房屋顶' : '打开机房屋顶'}</button>
  return <section className="gate3d-panel" aria-label="水闸生态泄流三维场景">
    <TwinCanvas introScene="gate" className="gate3d-canvas" engineOpts={engineOpts} onEngineReady={setup} views={views} activeView="all" loadProgress={loadProgress} loading={loadProgress < 1} extraTools={extraTools} legend={<div className="gate3d-legend"><span>上游水面</span><span>下游水跃与喷雾</span><span>生态鱼道常流</span></div>}>
      <header className="gate3d-header" data-blockers=""><div><b>水闸调度与生态流量泄放</b><span>{gate?.name || '五孔水闸枢纽'} · 五孔独立启闭 · 上下游水位动态</span></div></header>
      <div className="gate3d-readouts" aria-live="polite" data-blockers=""><div><small>闸门开度</small><b>{Math.round((snapshot.openings || openings).reduce((s, v) => s + v, 0) / 5 * 100)}%</b></div><div><small>上下游水位差</small><b>{(snapshot.head ?? head).toFixed(2)} m</b></div><div><small>总过闸流量</small><b>{(snapshot.totalFlow ?? totalFlow).toFixed(1)} m³/s</b></div><div className={ecoOk ? 'ok' : 'warn'}><small>生态基流</small><b>{ecoOk ? '达标' : '未达标'} · {ecoFlow.toFixed(2)} m³/s</b></div></div>
      <div className="gate3d-hydraulic-note" data-blockers=""><span>上游 {(snapshot.upstream ?? upstream).toFixed(2)} m → 下游 {(snapshot.downstream ?? downstream).toFixed(2)} m</span><span>标尺 0–4.40 m · 每格 1.10 m · 目标开启 {(snapshot.openings || openings).map(value => (value * 4.4).toFixed(2)).join(' / ')} m</span></div>
      <div className="gate3d-sim" data-blockers=""><label htmlFor="gate-open-preview"><b>本地只读闸门开度推演，不下发远控</b><span>{Math.round((preview ?? initial.reduce((s, v) => s + v, 0) / Math.max(1, initial.length)) * 100)}%</span></label><input id="gate-open-preview" type="range" min="0" max="1" step="0.01" value={preview ?? initial.reduce((s, v) => s + v, 0) / Math.max(1, initial.length)} onChange={e => setPreview(Number(e.target.value))} /><button type="button" onClick={() => setPreview(null)}>恢复实时开度</button></div>
    </TwinCanvas>
  </section>
}
