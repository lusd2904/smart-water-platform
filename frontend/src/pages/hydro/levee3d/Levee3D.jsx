import React, { useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, TwinEngine, WaterEffects } from '../../../components/twin3d'
import { build as buildLevee } from './hyd_levee_section.js'
import { buildHazards } from './hyd_seepage_hazard.js'
import './levee3d.css'

const VIEWS = {
  all: { position: new THREE.Vector3(47, 30, 48), target: new THREE.Vector3(0, 3, 1), label: '堤防全景' },
  section: { position: new THREE.Vector3(42, 19, 31), target: new THREE.Vector3(0, 4, 1), label: '断面透视' },
  front: { position: new THREE.Vector3(0, 15, -48), target: new THREE.Vector3(0, 5, -4), label: '迎水防浪墙' },
  back: { position: new THREE.Vector3(0, 15, 45), target: new THREE.Vector3(0, 4, 8), label: '背水渗流与险情' },
}
function disposeLayer(layer) {
  layer.traverse(object => {
    object.geometry?.dispose()
    for (const material of Array.isArray(object.material) ? object.material : [object.material]) {
      if (!material) continue
      for (const value of Object.values(material)) if (value?.isTexture) value.dispose()
      material.dispose()
    }
  })
}

export default function Levee3D({ levee = {}, hazards = [], defense, onPickHazard }) {
  const engineRef = useRef(null), hazardLayerRef = useRef(null), ribbonRef = useRef(null)
  const [view, setView] = useState('all'), [shellAlpha, setShellAlpha] = useState(0.55)
  const [clip, setClip] = useState(28), [level, setLevel] = useState(Number(levee.level ?? levee.baseLv ?? 0))
  const [selectedHazard, setSelectedHazard] = useState('')
  const activeHazard = selectedHazard || hazards[0]?.kind || ''
  const visibleHazards = useMemo(() => hazards.filter(h => !h.status || !['closed', '已销号'].includes(h.status)), [hazards])
  const levelMin = Number(levee.baseLv ?? Math.min(level, 0)), levelMax = Number(levee.crest ?? Math.max(level + 1, 10))
  const defenseText = typeof defense === 'string' || typeof defense === 'number' ? defense : defense?.status || defense?.name || ''
  const chooseHazard = hazard => { setSelectedHazard(hazard?.kind || ''); onPickHazard?.(hazard) }

  const syncEngine = engine => {
    if (!engine || engineRef.current === engine) return
    engineRef.current = engine
    engine.root.add(buildLevee({ id: levee.id, shellAlpha }))
    const layer = buildHazards({ levee, hazards: visibleHazards, activeKind: activeHazard, level })
    hazardLayerRef.current = layer; engine.root.add(layer)
    const ribbon = WaterEffects.createFlowRibbon([[-32, level, -9], [32, level, -9]], { width: 0.2, color: 0x42d8ff, arrowColor: 0xe0f8ff, speed: 0.3 })
    ribbonRef.current = ribbon; engine.root.add(ribbon.mesh)
    const clock = new THREE.Clock()
    engine.setTick((t, dt) => { layer.userData.animate?.(clock.getElapsedTime(), dt); ribbon.update(dt) })
    engine.setShellOpacity(shellAlpha); engine.setClipX(clip >= 28 ? null : clip); engine.goView(view, true)
  }

  useEffect(() => {
    const engine = engineRef.current
    if (!engine || engine.disposed) return
    const old = hazardLayerRef.current
    if (old) { engine.root.remove(old); disposeLayer(old) }
    const layer = buildHazards({ levee, hazards: visibleHazards, activeKind: activeHazard, level })
    hazardLayerRef.current = layer; engine.root.add(layer)
    ribbonRef.current?.mesh.position.setY(0)
    engine.setTick((t, dt) => { layer.userData.animate?.(t, dt); ribbonRef.current?.update(dt) })
    layer.userData.updateLevel(level)
    return () => { if (hazardLayerRef.current === layer) { engine.root.remove(layer); disposeLayer(layer) } }
  }, [levee, visibleHazards, activeHazard, level])
  useEffect(() => { engineRef.current?.setShellOpacity(shellAlpha) }, [shellAlpha])
  useEffect(() => { engineRef.current?.setClipX(clip >= 28 ? null : clip) }, [clip])
  useEffect(() => { if (view) engineRef.current?.goView(view) }, [view])

  const extraTools = <div className="lv3-tools">
    <label><span>堤身透明度 <b>{Math.round(shellAlpha * 100)}%</b></span><input aria-label="堤身透明度" type="range" min="0.08" max="1" step="0.01" value={shellAlpha} onChange={e => setShellAlpha(+e.target.value)} /></label>
    <label><span>本地只读水位推演 <b>{level.toFixed(2)} m</b></span><input aria-label="本地只读水位推演" type="range" min={levelMin} max={levelMax} step="0.05" value={THREE.MathUtils.clamp(level, levelMin, levelMax)} onChange={e => setLevel(+e.target.value)} /></label>
    <div className="lv3-risk"><span>险情预览</span>{['管涌', '滑坡', '漫溢'].map(kind => {
      const hazard = visibleHazards.find(h => h.kind === kind)
      return <button type="button" key={kind} className={(activeHazard === kind ? 'active ' : '') + (hazard ? 'has-risk' : '')} onClick={() => chooseHazard(hazard || { kind, preview: true })}>{kind}<i>{hazard ? hazard.grade || '未销号' : '演示'}</i></button>
    })}</div>
  </div>
  const overlay = <div className="lv3-overlay">
    <header className="lv3-header"><div><span>水利堤防 · 三维孪生</span><strong>{levee.name || '复式断面堤防'}</strong><small>{levee.river || '外江河道'} · {levee.grade || '堤防'} · {levee.lengthKm ?? 0} km</small></div><span className="lv3-live"><i />实时态势</span></header>
    <div className="lv3-level"><span>外江水位</span><b>{Number(level).toFixed(2)} m</b><small>警戒 {Number(levee.warn ?? 0).toFixed(2)} · 保证 {Number(levee.guard ?? 0).toFixed(2)}</small></div>
    {defenseText && <div className="lv3-defense">{defenseText}</div>}
  </div>

  return <section className="lv3-shell" aria-label={levee.name || '堤防三维孪生'}>
    <TwinCanvas className="lv3-stage" engineOpts={{ fov: 42, near: 0.2, far: 500, background: 0x071423, clipping: true }} views={VIEWS} activeView={view} onView={setView} shellAlpha={shellAlpha} clipRange={{ min: -28, max: 28, step: 1 }} clipValue={clip >= 28 ? null : clip} onClipChange={setClip} clipLabel="X 轴剖切" clipAxis="x" extraTools={extraTools} onEngineReady={syncEngine}>{overlay}</TwinCanvas>
  </section>
}
