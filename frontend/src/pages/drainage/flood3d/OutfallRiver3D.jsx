import SceneIntroButton from '../../../components/twin3d/intro/SceneIntroButton.jsx'
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { createPollutionPlume, riverFlowState } from './floodSceneEffects.js'
import './flood3d.css'

const panelTexture = (text, color = '#7dd3fc') => {
  const c = document.createElement('canvas'); c.width = 768; c.height = 192; const g = c.getContext('2d')
  g.fillStyle = '#10243c'; g.fillRect(0, 0, 768, 192); g.strokeStyle = color; g.lineWidth = 8; g.strokeRect(5, 5, 758, 182)
  g.fillStyle = color; g.textAlign = 'center'; g.textBaseline = 'middle'; g.font = 'bold 82px sans-serif'; g.fillText(text, 384, 96)
  const texture = new THREE.CanvasTexture(c); texture.colorSpace = THREE.SRGBColorSpace; return texture
}
const label = (root, text, position, size, color) => { const material = new THREE.MeshBasicMaterial({ map: panelTexture(text, color), side: THREE.DoubleSide }); const mesh = new THREE.Mesh(new THREE.PlaneGeometry(...size), material); mesh.position.set(...position); root.add(mesh); return mesh }
function buildBankTasks(engine, fx, outfall) {
  const root = engine.root
  return [
    { name: '河道、河床与挡墙', build: () => { const base = new PartBuilder(); base.box(44, .65, 28, 0, -.6, 0, M.concreteDark).box(44, .3, 22, 0, -.05, 0, M.sludgeCake).box(44, 1.9, 5.2, 0, .1, -10.7, M.concrete).box(44, 1.9, 5.2, 0, .1, 10.7, M.concrete); base.build(root); return null } },
    ...[-1, 1].map((side, index) => ({ name: index ? '背水岸线与护栏' : '迎水岸线与护栏', build: () => {
      const bank = new THREE.Mesh(new THREE.BoxGeometry(44, 1.3, 4.8), M.concreteLight); bank.position.set(0, 1.6, side * 7.55); bank.rotation.x = side * .28; root.add(bank)
      const details = new PartBuilder()
      const rockGeo = new THREE.DodecahedronGeometry(.44, 0), rocks = new THREE.InstancedMesh(rockGeo, M.concreteDark, 29), transform = new THREE.Object3D()
      for (let i = 0; i < 29; i++) { const x = -21 + i * 1.5; transform.scale.set(1.4, .42, .7); transform.position.set(x, 1.62, side * 8.75); transform.rotation.y = (x % 4) * .1; transform.updateMatrix(); rocks.setMatrixAt(i, transform.matrix) }
      root.add(rocks)
      for (let x = -20; x <= 20; x += 2.5) { details.cyl(.42, .42, x, 2.18, side * 9.6, M.grass, 8); details.cyl(.035, .72, x, 2.7, side * 9.6, M.green, 7) }
      details.box(44, .16, .18, 0, 3.45, side * 10, M.steel); for (let x = -21; x <= 21; x += 2) details.cyl(.045, 1.1, x, 2.9, side * 10, M.steel, 8); details.build(root); return null
    } })),
    { name: '排口拍门与监测站', build: () => {
      const apparatus = new PartBuilder(); apparatus.box(5.4, 4.1, .75, -4, .6, -5.2, M.concreteDark).box(4.4, 3.1, .2, -4, 1.2, -4.7, M.graphite)
      for (const x of [-5.5, -2.5]) apparatus.cyl(.12, 3.3, x, 1.2, -4.58, M.steel, 16)
      apparatus.box(3.2, 2.7, 2.8, 11, 1.05, 9.4, M.wallPanel).box(3.4, .18, 3, 11, 3.82, 9.4, M.roof)
      apparatus.box(1.05, 1.55, .12, 10.1, 1.65, 7.98, M.glassTint).box(1.05, 1.55, .12, 11.6, 1.65, 7.98, M.glassTint).box(2.2, .12, 1.35, 11, 4.2, 9.2, M.blue)
      for (let x = 10.2; x <= 11.8; x += .4) apparatus.boxC(.035, .04, 1.25, x, 4.28, 9.2, M.steel)
      apparatus.cyl(.11, 1.5, 12.6, 3.95, 9.6, M.steel, 12); const stage = new THREE.Group(); apparatus.build(stage); root.add(stage)
      const pipe = new THREE.Mesh(new THREE.CylinderGeometry(1.25, 1.25, 8.2, 32), M.steel); pipe.rotation.x = Math.PI / 2; pipe.position.set(-4, 2.65, -8.4); root.add(pipe)
      fx.gatePivot = new THREE.Group(); fx.gatePivot.position.set(-4, 2.65, -4.56); root.add(fx.gatePivot); const gate = new THREE.Mesh(new THREE.BoxGeometry(2.45, 2.5, .12), M.chrome); gate.position.set(0, -1.22, 0); gate.castShadow = true; fx.gatePivot.add(gate)
      fx.alarm = new THREE.Mesh(new THREE.SphereGeometry(.24, 16, 12), new THREE.MeshStandardMaterial({ color: P.run, emissive: P.run, emissiveIntensity: 1.2 })); fx.alarm.position.set(12.6, 4.82, 9.6); root.add(fx.alarm)
      fx.alarm.userData.materialMutable = true
      const buoy = new PartBuilder(); buoy.cyl(.28, .38, 8, 1, 3, M.yellow, 18); buoy.cyl(.055, 1.6, 8, 1.35, 3, M.steel, 12); buoy.build(root)
      fx.sign = label(root, outfall?.code || '入河排口', [-7.7, 3.3, -4.65], [3.8, .95], '#7dd3fc'); return null
    } },
    { name: '水面羽流、拦污浮筒与喷溅', build: () => {
      fx.pipeFlow = WaterEffects.createFlowPipe([[-4, 2.65, -13], [-4, 2.65, -9], [-4, 2.65, -6]], { radius: .5, color: P.steelDark, arrowColor: P.cyan, speed: .5 }); root.add(fx.pipeFlow.mesh)
      fx.intake = WaterEffects.createFlowPipe([[11, 1.55, 9], [9, 1.35, 7], [8, 1.1, 2], [7, .95, 0]], { radius: .09, color: P.blue, arrowColor: P.cyan, speed: .35 }); root.add(fx.intake.mesh)
      fx.water = WaterEffects.createWaterSurface({ width: 38, depth: 14.2, color: P.effluent, opacity: .84, segX: 52, segZ: 30, waveAmp: .07 }); fx.water.mesh.position.set(0, .92, 0); root.add(fx.water.mesh)
      fx.plume = WaterEffects.createFlowRibbon([[-3.8, 1.03, -4], [-1.2, .98, -2.6], [2.4, .94, -.3], [7.8, .91, 0]], { width: 2.8, color: P.influent, arrowColor: P.heatGlow, speed: .45, yOffset: .12 }); root.add(fx.plume.mesh)
      fx.diffusion = createPollutionPlume(root, engine.lowGpu)
      fx.backflow = WaterEffects.createFlowRibbon([[8, 0, 3], [3, 0, 1], [-1, 0, -1.8], [-4, 0, -4.2]], { width: 1.1, color: P.fault, arrowColor: P.heatGlow, speed: .8, yOffset: .04 }); root.add(fx.backflow.mesh); fx.backflow.mesh.visible = false
      fx.backwaterSign = label(root, '外江顶托 · 倒灌风险', [1, 4.4, -2], [7, .9], '#fb7185'); fx.backwaterSign.visible = false
      fx.spray = WaterEffects.createSprayJet({ count: engine.lowGpu ? 36 : 120, origin: [-4, 2.6, -4.5], dir: [.72, -.18, 1], spread: .5, speed: 4.2, width: 3.6, color: P.effluentHi }); root.add(fx.spray.points)
      const boom = new PartBuilder(); for (let x = -2; x <= 13; x += 1.2) { boom.cyl(.09, .16, x, .9, -2.4, M.yellow, 12); boom.cyl(.08, .16, x, .9, -1.6, M.graphite, 12) } boom.build(root)
      fx.overflow = WaterEffects.createBeaconRing({ radius: 2.2, height: 13, color: P.fault }); fx.overflow.group.position.set(-4, .05, -4.5); root.add(fx.overflow.group); fx.overflow.group.visible = false
      fx.weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [110, 110], height: 38, count: engine.lowGpu ? 120 : 360 }); fx.weather?.group?.removeFromParent(); if (fx.weather?.group) root.add(fx.weather.group); return fx.weather?.group || null
    } },
  ]
}
const views = { all: { label: '断面全景', position: new THREE.Vector3(28, 21, 30), target: new THREE.Vector3(0, 2, 0) }, outfall: { label: '排口拍门', position: new THREE.Vector3(-13, 9, 15), target: new THREE.Vector3(-4, 2.2, -4) }, river: { label: '受纳河道', position: new THREE.Vector3(23, 13, 4), target: new THREE.Vector3(0, 1, 0) } }

export default function OutfallRiver3D({ outfall, section, blackOdor, detail, onClose }) {
  const engineRef = useRef(null), fxRef = useRef(null), loaderRef = useRef(null), [sceneReady, setSceneReady] = useState(false), [view, setView] = useState('all')
  const storm = useStormSim({ scope: 'flood' }), rain = Number(storm?.state?.rainMmH ?? storm?.rainMmH ?? storm?.rain ?? 0) || 0
  const backwater = Number(storm?.hydraulics?.flood?.riverBackwaterM ?? storm?.riverBackwaterM ?? 0) || 0
  const cso = Number(storm?.csoPlumeIntensity ?? storm?.hydraulics?.flood?.csoPlumeIntensity ?? 0) || 0
  const flow = useMemo(() => riverFlowState({ backwater, rain, cso, kind: outfall?.kind, dryFlow: outfall?.dryFlow }), [backwater, rain, cso, outfall?.kind, outfall?.dryFlow])
  const engineOpts = useMemo(() => ({ background: P.bg, shadowRadius: 42 }), [])
  const onEngineReady = useCallback(engine => {
    engineRef.current = engine; setSceneReady(false); const fx = fxRef.current = {}
    loaderRef.current = engine.mountProgressive(buildBankTasks(engine, fx, outfall), { onePerFrame: true, onDone: () => setSceneReady(true) })
  }, [outfall?.code])
  const grade = blackOdor?.grade || 'none', healthy = section?.reach == null || section.reach === '达标' || section.reach === '正常' || section.reach === true
  useEffect(() => {
    const fx = fxRef.current, engine = engineRef.current
    if (!sceneReady || !engine || !fx?.water) return
    const waterColor = grade === 'severe' ? 0x303438 : grade === 'mild' ? 0x88754d : P.effluent
    const sourceColor = grade === 'severe' ? 0x34383b : grade === 'mild' ? 0x9b7d47 : P.influent
    const { back, backflow, dryPollution, plumeIntensity, outflowIntensity } = flow
    const level = .92 + back, alert = backflow || grade === 'severe' || !healthy || (outfall?.kind === 'cso' && plumeIntensity > 1)
    fx.water.mesh.material.color.setHex(waterColor)
    fx.water.mesh.material.opacity = grade === 'severe' ? .96 : grade === 'mild' ? .9 : .79
    fx.water.mesh.position.y = level
    fx.alarm.material.color.setHex(alert ? P.fault : P.run); fx.alarm.material.emissive.setHex(alert ? P.fault : P.run)
    fx.gatePivot.rotation.x = backflow ? 0 : THREE.MathUtils.clamp(outflowIntensity * .24 - back * .12, 0, .7)
    fx.plume.mesh.visible = plumeIntensity > .08 && !dryPollution
    fx.plume.mesh.position.y = back
    fx.backflow.mesh.visible = backflow; fx.backflow.mesh.position.y = level + .12
    fx.backwaterSign.visible = backflow
    fx.overflow.group.visible = alert
    fx.pipeFlow.mesh.material.emissiveIntensity = backflow ? .9 : outflowIntensity ? .5 : .03
    const plumeState = { intensity: plumeIntensity, level, sourceColor, waterColor }
    const update = (t, dt) => {
      fx.water.update?.(t)
      fx.pipeFlow.update(dt * (backflow ? -1 : outflowIntensity))
      fx.intake.update(dt); fx.plume.update(dt * plumeIntensity); fx.backflow.update(backflow ? dt : 0)
      fx.backflow.mesh.children[1].material.opacity = .7 + .25 * Math.sin(t * 5)
      fx.diffusion.update(t, dt, plumeState)
      fx.spray.update(dt, outflowIntensity); fx.overflow.update(t, alert)
      fx.alarm.material.emissiveIntensity = alert ? 1.2 + .6 * Math.sin(t * 6) : 1.2
      fx.weather?.update?.(t, dt, rain / 100)
    }
    update(engine.t, 0); engine.setTick(update)
  }, [sceneReady, grade, healthy, outfall?.kind, rain, flow])
  useEffect(() => { const fx = fxRef.current; if (!fx?.sign || !outfall?.code) return; fx.sign.material.map.dispose(); fx.sign.material.map = panelTexture(outfall.code); fx.sign.material.needsUpdate = true }, [outfall?.code])
  useEffect(() => { const engine = engineRef.current; if (engine) engine.goView(view) }, [view])
  useEffect(() => () => { loaderRef.current?.cancel?.(); fxRef.current?.weather?.dispose?.(); engineRef.current?.dispose?.(); loaderRef.current = null; fxRef.current = null; engineRef.current = null }, [])
  const waterLabel = grade === 'severe' ? '重度黑臭' : grade === 'mild' ? '轻度黄褐' : '清亮蓝绿'
  return <section className="f3d-shell outfall-f3d"><TwinCanvas className="f3d-twin-canvas" engineOpts={engineOpts} views={views} activeView={view} onView={setView} onEngineReady={onEngineReady}/><header className="f3d-head"><div><span className="f3d-kicker">RIVER OUTFALL · WATER QUALITY TWIN</span><h2>{outfall?.code || '入河排口'} · {outfall?.river || section?.name || '受纳河道'}</h2><p>{outfall?.kind === 'cso' ? '合流溢流口' : outfall?.kind === 'plant' ? '污水厂排口' : '雨水排口'} · DN{outfall?.diameter || '800–1500'} · {outfall?.dryFlow ? '旱流排放' : '拍门待命'}</p></div><button className="f3d-close" onClick={onClose}>×</button></header><nav className="f3d-viewbar"><SceneIntroButton scene="outfall" />{Object.entries(views).map(([key, item]) => <button key={key} className={view === key ? 'active' : ''} onClick={() => setView(key)}>{item.label}</button>)}</nav><aside className={'f3d-card f3d-river-card ' + grade}><span>河道水质状态</span><strong>{waterLabel}</strong><b>{section?.className || '水质断面'} · {section?.reach || '在线监测'}</b><dl><div><dt>DO</dt><dd>{blackOdor?.do ?? section?.do ?? '—'} mg/L</dd></div><div><dt>COD</dt><dd>{section?.cod ?? '—'} mg/L</dd></div><div><dt>NH₃-N</dt><dd>{section?.nh3 ?? '—'} mg/L</dd></div></dl><em>{flow.backflow ? '外江顶托 · 拍门受压 / 倒灌风险（推演）' : outfall?.kind === 'cso' && flow.plumeIntensity > .2 ? `CSO 溢流羽流 · ${Math.round(cso * 100)}%` : flow.dryPollution ? '晴天混接污染 · 扩散渐消（推演）' : outfall?.kind === 'plant' ? '处理尾水排放' : flow.outflowIntensity ? '雨水排放' : '拍门关闭'}</em></aside><div className="f3d-outfall-label">{outfall?.code || '排口'} <span>在线监测 {healthy ? '正常' : '异常'}</span>{detail?.name && <small> · {detail.name}</small>}</div><div className="f3d-storm-control"><StormSimBar scope="flood"/><small>本地暴雨与河道顶托推演</small></div><footer className="f3d-simbar f3d-quality"><div><span>河道回水</span><b>{flow.back.toFixed(2)} m</b></div><div><span>CSO 羽流强度</span><b>{Math.round(cso * 100)}%</b></div><div><span>目标断面</span><b>{section?.targetName || section?.name || '受纳河道'}</b></div></footer></section>
}
