import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects, ModelBreakdownTrigger } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim.js'
import StormSimBar from '../../../components/twin3d/StormSimBar.jsx'
import { createFlowRibbon, createSprayJet, createWaterSurface } from '../../../components/twin3d/waterFx.js'
import { build } from './hyd_sluice_gate.js'
import { watchModelFrame } from '../twin3d/sceneLayout.js'
import './gate3d.css'

const clamp = (v, a, b) => Math.max(a, Math.min(b, v))
const finite = (v, fallback) => v != null && v !== '' && Number.isFinite(Number(v)) ? Number(v) : fallback
const readOpen = gate => { const v = finite(gate?.openingPct ?? gate?.opening ?? gate?.openRate, 0); return clamp(v > 1 ? v / 100 : v, 0, 1) }
const stormGrade = intensity => Math.min(5, Math.floor(clamp(intensity, 0, 0.999) * 6))
const themeIsNight = value => { const theme = typeof value === 'string' ? value : value?.theme ?? value?.mode ?? value?.value; return /night|dark|夜|暗/i.test(String(theme || '')) }

export default function SluiceGate3D({ gate, gates = [], onSelectGate }) {
  const storm = useStormSim()
  const [preview, setPreview] = useState(null), [roofCut, setRoofCut] = useState(false), [snapshot, setSnapshot] = useState({})
  const [loadProgress, setLoadProgress] = useState(0), [night, setNight] = useState(false)
  const [explodeOpen, setExplodeOpen] = useState(false), [selectedBay, setSelectedBay] = useState(null), [modelGroup, setModelGroup] = useState(null)
  const engineRef = useRef(null), refs = useRef(null), selectRef = useRef(null)
  const views = useMemo(() => ({ all: { label: '三孔水闸全景' } }), [])
  const sourceGates = useMemo(() => (Array.isArray(gates) && gates.length ? gates : [gate, gate, gate]).slice(0, 3), [gates, gate])
  const actualOpenings = useMemo(() => [0, 1, 2].map(index => readOpen(sourceGates[index] || gate)), [sourceGates, gate])
  const stormIntensity = clamp(finite(storm.hydraulics?.rainIntensity ?? storm.state?.rainMmH / 100, 0), 0, 1)
  const runoff = clamp(finite(storm.hydraulics?.hydro?.reservoirInflowMult, 1) - 1, 0, 3.5) / 3.5
  const suggestionValue = finite(storm.hydraulics?.hydro?.gateOpenSuggest, 0)
  const suggestedOpening = clamp(suggestionValue > 1 ? suggestionValue / 100 : suggestionValue, 0, 0.95)
  const simulatedOpenings = preview == null
    ? actualOpenings.map(value => Math.max(value, stormIntensity > 0.015 ? suggestedOpening : 0))
    : actualOpenings.map(() => preview)
  const upstream = finite(gate?.upstreamLevel ?? gate?.upstreamWaterLevel, 12.4) + runoff * 3.2
  const downstream = finite(gate?.downstreamLevel ?? gate?.downstreamWaterLevel, 6.8) + runoff * (0.35 + suggestedOpening * 0.5)
  const head = Math.max(0, upstream - downstream)
  const totalFlow = simulatedOpenings.reduce((sum, value) => sum + value * 42 * Math.sqrt(Math.max(head, 0)), 0)
  const ecoFlow = finite(gate?.ecoFlow ?? gate?.ecologicalFlow, 0.8), ecoTarget = finite(gate?.ecoTarget ?? gate?.ecologicalTarget, 0.6), ecoOk = ecoFlow >= ecoTarget
  const live = useRef(null)
  live.current = { openings: simulatedOpenings, totalFlow, head, upstream, downstream, ecoFlow, ecoOk, stormIntensity, stormGrade: stormGrade(stormIntensity) }
  selectRef.current = data => {
    setSelectedBay(data || null)
    if (!data) onSelectGate?.(null)
    else if (data.key) onSelectGate?.(sourceGates[Number(data.key.split('-')[1]) - 1] || gate)
  }

  const setup = useCallback(engine => {
    engineRef.current = engine
    const initial = live.current
    const stage = new THREE.Group(); stage.name = 'sluice-gate-stage'; stage.visible = false; engine.root.add(stage)
    const dayBackground = 0x0b1f38, nightBackground = 0x040b16
    const sun = new THREE.DirectionalLight(0xfff0ca, 2.2); sun.position.set(-20, 32, -14); sun.castShadow = true; engine.scene.add(sun)
    const daylight = new THREE.HemisphereLight(0xe6f5ff, 0x758259, 1.25); daylight.position.set(0, 28, 0); engine.scene.add(daylight)
    const current = { stage, model: null, up: null, down: null, spray: null, weather: null, flows: [], fish: null, bubbles: null, stopFraming: null, loader: null, sun, daylight }
    refs.current = current
    const applyTheme = value => {
      const isNight = themeIsNight(value); setNight(isNight)
      engine.scene.background = new THREE.Color(isNight ? nightBackground : dayBackground)
      sun.intensity = isNight ? 0.3 : 2.2; daylight.intensity = isNight ? 0.38 : 1.25
      engine.markActive?.(0)
    }
    const onTheme = event => applyTheme(event.detail)
    window.addEventListener('sw:twin3d-theme', onTheme)
    current.removeTheme = () => window.removeEventListener('sw:twin3d-theme', onTheme)
    const tasks = [
      { name: '三孔节制闸与启闭机房', build: () => { current.model = build({ state: { openings: initial.openings, upstream: initial.upstream, downstream: initial.downstream, outflow: initial.totalFlow } }); return current.model } },
      { name: '上游闸前水面', build: () => { current.up = createWaterSurface({ width: 27, depth: 42, color: 0x438db0, opacity: 0.77, segX: engine.lowGpu ? 14 : 32, segZ: engine.lowGpu ? 22 : 48, waveAmp: 0.08 }); current.up.mesh.position.set(-17, 0, 0); return current.up.mesh } },
      { name: '下游消力池与海漫水面', build: () => { current.down = createWaterSurface({ width: 29, depth: 36, color: 0x54b9c9, opacity: 0.75, segX: engine.lowGpu ? 14 : 30, segZ: engine.lowGpu ? 20 : 40, waveAmp: 0.1 }); current.down.mesh.position.set(15, 0, 0); return current.down.mesh } },
      { name: '逐孔加速泄流与水跃', build: () => {
        const flowGroup = new THREE.Group(); flowGroup.name = '三孔泄流与动态水跃'
        for (let i = 0; i < 3; i++) { const z = [-7, 0, 7][i]; const flow = createFlowRibbon([[-5, 5.2, z], [2, 4.5, z], [9, 2.2, z], [20, 1.1, z]], { width: 4.3, color: 0x73e3ed, arrowColor: 0xf0fdff, speed: 1.1 }); current.flows.push(flow); flowGroup.add(flow.mesh) }
        return flowGroup
      } },
      { name: '动态分级白水与浪花', build: () => { current.spray = createSprayJet({ count: engine.lowGpu ? 72 : 360, origin: [3, 4.5, 0], dir: [1, -0.3, 0], spread: 3.8, speed: 9, width: 21, color: 0xe1f8ff }); return current.spray.points } },
      { name: '消力池翻滚气泡', build: () => { current.bubbles = WaterEffects.createBubbleField({ count: engine.lowGpu ? 38 : 180, area: [8, 19, -11, 11], yMin: 0.3, yMax: 3.2, color: 0xe6f6ff, size: 0.2 }); return current.bubbles.points } },
      { name: '生态基流涵管与鱼道', build: () => { current.fish = createFlowRibbon([[12, 1.05, -13], [17, 1.2, -17], [21, 1.5, -12], [21, 1.8, -5]], { width: 0.9, color: 0x42d392, arrowColor: 0xb9ffdc, speed: 0.85 }); return current.fish.mesh } },
      { name: '天气降雨氛围', build: () => { current.weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [62, 56], height: 34, count: engine.lowGpu ? 48 : 380 }); current.weather?.group?.removeFromParent(); if (current.weather?.group) stage.add(current.weather.group); current.weather?.update?.(0, 0, live.current.stormIntensity); return current.weather?.group || new THREE.Group() } },
    ]
    current.loader = engine.mountProgressive(tasks, { root: stage, onePerFrame: true, onProgress: progress => setLoadProgress(progress.pct), onDone: () => {
      stage.visible = true
      setModelGroup(current.model || null)
      current.stopFraming = watchModelFrame(engine, [current.model], { views, direction: [1.1, 0.8, 1.3], insets: { top: 108, bottom: 112, left: 16, right: 16 } })
      setLoadProgress(1)
      engine.setTick((t, dt) => {
        const scene = refs.current; if (!scene?.model || !scene.up || !scene.down || !scene.spray || !scene.fish) return
        const value = live.current
        scene.model.userData.updateState({ openings: value.openings, upstream: value.upstream, downstream: value.downstream, outflow: value.totalFlow, status: value.totalFlow > 0.1 ? '泄流' : '待机' })
        scene.model.userData.animate(t, dt); scene.up.update(t); scene.down.update(t); scene.fish.update(dt); scene.bubbles?.update(dt, value.totalFlow > 0.1)
        scene.up.setLevel(4.3 + value.upstream - 12.4); scene.down.setLevel(1.8 + value.downstream - 6.8)
        scene.flows.forEach((flow, index) => {
          const opening = value.openings[index] || 0
          flow.mesh.visible = opening > 0.002 && value.head > 0.001
          flow.mesh.scale.z = Math.max(0.12, opening)
          flow.mesh.position.z = [-7, 0, 7][index] * (1 - flow.mesh.scale.z)
          flow.mesh.position.y = value.downstream - 6.8
          flow.update(dt * (0.2 + Math.sqrt(value.head * 2) * (0.4 + opening)))
        })
        const gradePower = value.stormGrade / 5
        scene.spray.update(dt, clamp(value.totalFlow / 330, 0, 1) * clamp(value.head / 6, 0.22, 1) * (1 + gradePower * 0.4))
        scene.weather?.update?.(t, dt, value.stormIntensity)
        if (Math.floor(t * 4) !== Math.floor((t - dt) * 4)) setSnapshot(value)
      })
      engine.refreshShadow()
    } })
    applyTheme(engine.getThemeMode?.() || window.__SW_TWIN3D_THEME__ || 'day')
  }, [views])

  useEffect(() => () => {
    const current = refs.current
    if (!current) return
    current.loader?.cancel?.(); current.stopFraming?.(); current.removeTheme?.()
    engineRef.current?.setTick(null)
    current.weather?.dispose?.(); current.stage?.removeFromParent?.()
    current.sun?.removeFromParent?.(); current.daylight?.removeFromParent?.()
    for (const effect of [current.up, current.down, current.spray, current.fish, current.bubbles, ...current.flows]) {
      effect?.mesh?.removeFromParent(); effect?.points?.removeFromParent(); effect?.dispose?.()
    }
    setModelGroup(null)
    refs.current = null
  }, [])

  const engineOpts = useMemo(() => ({ background: 0x0b1f38, clipping: false, shadowRadius: 48, onSelect: data => selectRef.current?.(data) }), [])
  const explodeTarget = useMemo(() => (
    modelGroup
      ? { object: modelGroup, key: 'sluice_gate', title: selectedBay?.label ? `${selectedBay.label} · 三孔节制闸主体` : '多孔节制水闸主体构筑物' }
      : { key: 'sluice_gate', title: '多孔节制水闸主体构筑物' }
  ), [modelGroup, selectedBay])
  const extraTools = <button type="button" className="tw3-btn" aria-pressed={roofCut} onClick={() => { engineRef.current?.setRoofCut(!roofCut); setRoofCut(v => !v) }}>{roofCut ? '恢复机房屋顶' : '打开机房屋顶'}</button>
  const shownOpenings = snapshot.openings || simulatedOpenings
  const levelGrade = ['晴天', '微雨', '小到中雨', '大雨', '暴雨', '特大暴雨'][snapshot.stormGrade ?? stormGrade(stormIntensity)]
  return <section className={'gate3d-panel ' + (night ? 'is-night' : 'is-day')} aria-label="水闸生态泄流三维场景">
    <TwinCanvas introScene="gate" explodeScene="sluice_gate" explodeTarget={explodeTarget} explodeOpen={explodeOpen} onExplodeOpenChange={setExplodeOpen} className="gate3d-canvas" engineOpts={engineOpts} onEngineReady={setup} views={views} activeView="all" loadProgress={loadProgress} loading={loadProgress < 1} extraTools={extraTools} legend={<div className="gate3d-legend"><span>上游闸前水面</span><span>下游水跃与海漫白水</span><span>生态基流涵管</span></div>}>
      <header className="gate3d-header" data-blockers=""><div><b>三孔节制闸 · 防洪调度与生态基流</b><span>{gate?.name || '节制闸枢纽'} · {selectedBay?.label ? `已选 ${selectedBay.label}` : '三孔独立启闭 · 机房卷扬联动'}</span></div><div style={{ display: 'flex', alignItems: 'center', gap: 6, flexShrink: 0 }}><ModelBreakdownTrigger compact active={explodeOpen} label={explodeOpen ? '收起拆解' : '模型组成 / 拆解'} onClick={() => setExplodeOpen(v => !v)} /><i className="gate3d-live">本地推演</i></div></header>
      <div className="gate3d-storm-wrap" data-blockers=""><StormSimBar scope="hydro" compact /><span className="gate3d-storm-grade">{levelGrade} · 自动建议开度 {Math.round(suggestedOpening * 100)}%</span></div>
      <div className="gate3d-readouts" aria-live="polite" data-blockers=""><div><small>闸门平均开度</small><b>{Math.round(shownOpenings.reduce((s, v) => s + v, 0) / 3 * 100)}%</b></div><div><small>上下游水头差 ΔH</small><b>{(snapshot.head ?? head).toFixed(2)} m</b></div><div><small>模拟过闸流量</small><b>{(snapshot.totalFlow ?? totalFlow).toFixed(1)} m³/s</b></div><div className={ecoOk ? 'ok' : 'warn'}><small>生态基流</small><b>{ecoOk ? '达标' : '未达标'} · {ecoFlow.toFixed(2)} m³/s</b></div></div>
      <div className="gate3d-hydraulic-note" data-blockers=""><span>闸前 {(snapshot.upstream ?? upstream).toFixed(2)} m → 闸后 {(snapshot.downstream ?? downstream).toFixed(2)} m</span><span>开度标尺 0–4.40 m · 每格 1.10 m · 三孔目标 {shownOpenings.map(value => (value * 4.4).toFixed(2)).join(' / ')} m</span></div>
      <div className="gate3d-sim" data-blockers=""><label htmlFor="gate-open-preview"><b>本地只读开度推演，不下发远控</b><span>{Math.round((preview ?? actualOpenings.reduce((s, v) => s + v, 0) / 3) * 100)}%</span></label><input id="gate-open-preview" type="range" min="0" max="1" step="0.01" value={preview ?? actualOpenings.reduce((s, v) => s + v, 0) / 3} onChange={e => setPreview(Number(e.target.value))} /><button type="button" onClick={() => setPreview(null)}>恢复实时与暴雨建议</button></div>
    </TwinCanvas>
  </section>
}
