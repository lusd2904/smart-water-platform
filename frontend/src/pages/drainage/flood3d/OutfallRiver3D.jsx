import SceneIntroButton from '../../../components/twin3d/intro/SceneIntroButton.jsx'
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinEngine, TwinCanvas, WaterEffects } from '../../../components/twin3d'
import { createProgressiveLoader } from '../../../components/twin3d/asyncLoader'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
import './flood3d.css'

const panelTexture = (text, color = '#7dd3fc') => {
  const c = document.createElement('canvas'); c.width = 768; c.height = 192; const g = c.getContext('2d')
  g.fillStyle = '#10243c'; g.fillRect(0, 0, 768, 192); g.strokeStyle = color; g.lineWidth = 8; g.strokeRect(5, 5, 758, 182)
  g.fillStyle = color; g.textAlign = 'center'; g.textBaseline = 'middle'; g.font = 'bold 82px sans-serif'; g.fillText(text, 384, 96)
  const texture = new THREE.CanvasTexture(c); texture.colorSpace = THREE.SRGBColorSpace; return texture
}
const label = (root, text, position, size, color) => { const material = new THREE.MeshBasicMaterial({ map: panelTexture(text, color), side: THREE.DoubleSide }); const mesh = new THREE.Mesh(new THREE.PlaneGeometry(...size), material); mesh.position.set(...position); root.add(mesh); return mesh }
function buildBanks(engine, fx, outfall) {
  const root = engine.root, pb = new PartBuilder()
  pb.box(44, .65, 28, 0, -.6, 0, M.concreteDark).box(44, .3, 22, 0, -.05, 0, M.sludgeCake)
  // Main channel and raised banks with stone facing.
  pb.box(44, 1.9, 5.2, 0, .1, -10.7, M.concrete).box(44, 1.9, 5.2, 0, .1, 10.7, M.concrete)
  for (const side of [-1, 1]) {
    const bank = new THREE.Mesh(new THREE.BoxGeometry(44, 1.3, 4.8), M.concreteLight); bank.position.set(0, 1.6, side * 7.55); bank.rotation.x = side * .28; root.add(bank)
    for (let x = -21; x <= 21; x += 1.5) { const stone = new THREE.Mesh(new THREE.DodecahedronGeometry(.44, 0), M.concreteDark); stone.scale.set(1.4, .42, .7); stone.position.set(x, 1.62, side * 8.75); stone.rotation.y = (x % 4) * .1; root.add(stone) }
    for (let x = -20; x <= 20; x += 2.5) { pb.cyl(.42, .42, x, 2.18, side * 9.6, M.grass, 8); pb.cyl(.035, .72, x, 2.7, side * 9.6, M.green, 7) }
    pb.box(44, .16, .18, 0, 3.45, side * 10, M.steel); for (let x = -21; x <= 21; x += 2) pb.cyl(.045, 1.1, x, 2.9, side * 10, M.steel, 8)
  }
  // Retaining headwall and DN-sized culvert, with a hinged stainless flap.
  pb.box(5.4, 4.1, .75, -4, .6, -5.2, M.concreteDark).box(4.4, 3.1, .2, -4, 1.2, -4.7, M.graphite)
  const pipe = new THREE.Mesh(new THREE.CylinderGeometry(1.25, 1.25, 8.2, 32), M.steel); pipe.rotation.x = Math.PI / 2; pipe.position.set(-4, 2.65, -8.4); root.add(pipe)
  fx.gatePivot = new THREE.Group(); fx.gatePivot.position.set(-4, 2.65, -4.56); root.add(fx.gatePivot)
  const gate = new THREE.Mesh(new THREE.BoxGeometry(2.45, 2.5, .12), M.chrome); gate.position.set(0, -1.22, 0); gate.castShadow = true; fx.gatePivot.add(gate); fx.gate = gate
  for (const x of [-5.5, -2.5]) pb.cyl(.12, 3.3, x, 1.2, -4.58, M.steel, 16)
  // Outfall marker and monitoring kiosk with solar panel, intake line and warning lamp.
  pb.box(3.2, 2.7, 2.8, 11, 1.05, 9.4, M.wallPanel).box(3.4, .18, 3, 11, 3.82, 9.4, M.roof)
  pb.box(1.05, 1.55, .12, 10.1, 1.65, 7.98, M.glassTint).box(1.05, 1.55, .12, 11.6, 1.65, 7.98, M.glassTint)
  pb.box(2.2, .12, 1.35, 11, 4.2, 9.2, M.blue)
  for (let x = 10.2; x <= 11.8; x += .4) pb.boxC(.035, .04, 1.25, x, 4.28, 9.2, M.steel)
  pb.cyl(.11, 1.5, 12.6, 3.95, 9.6, M.steel, 12)
  pb.build(root)
  fx.alarm = new THREE.Mesh(new THREE.SphereGeometry(.24, 16, 12), new THREE.MeshStandardMaterial({ color: P.run, emissive: P.run, emissiveIntensity: 1.2 })); fx.alarm.position.set(12.6, 4.82, 9.6); root.add(fx.alarm)
  const pipeFlow = WaterEffects.createFlowPipe([[-4, 2.65, -13], [-4, 2.65, -9], [-4, 2.65, -6]], { radius: .5, color: P.steelDark, arrowColor: P.cyan, speed: .5 }); root.add(pipeFlow.mesh); fx.pipeFlow = pipeFlow
  const intake = WaterEffects.createFlowPipe([[11, 1.55, 9], [9, 1.35, 7], [8, 1.1, 2], [7, .95, 0]], { radius: .09, color: P.blue, arrowColor: P.cyan, speed: .35 }); root.add(intake.mesh); fx.intake = intake
  const buoy = new PartBuilder(); buoy.cyl(.28, .38, 8, 1, 3, M.yellow, 18); buoy.cyl(.055, 1.6, 8, 1.35, 3, M.steel, 12); buoy.build(root)
  fx.sign = label(root, outfall?.code || '入河排口', [-7.7, 3.3, -4.65], [3.8, .95], '#7dd3fc')
  // Adjustable river surface, pollutant fan, floating boom and discharge spray.
  fx.water = WaterEffects.createWaterSurface({ width: 38, depth: 14.2, color: P.effluent, opacity: .84, segX: 52, segZ: 30, waveAmp: .07 }); fx.water.mesh.position.set(0, .92, 0); root.add(fx.water.mesh)
  fx.plume = WaterEffects.createFlowRibbon([[-3.8, 1.03, -4], [-1.2, .98, -2.6], [2.4, .94, -.3], [7.8, .91, 0]], { width: 2.8, color: P.influent, arrowColor: P.heatGlow, speed: .45, yOffset: .12 }); root.add(fx.plume.mesh)
  fx.plumeFan = new THREE.Mesh(new THREE.CircleGeometry(1, 48, -Math.PI / 2, Math.PI), new THREE.MeshBasicMaterial({ color: P.influent, transparent: true, opacity: .24, side: THREE.DoubleSide, depthWrite: false })); fx.plumeFan.rotation.x = -Math.PI / 2; fx.plumeFan.rotation.z = -Math.PI / 2; fx.plumeFan.position.set(2, 1.03, 0); fx.plumeFan.scale.set(8, 3.5, 1); root.add(fx.plumeFan)
  fx.spray = WaterEffects.createSprayJet({ count: 120, origin: [-4, 2.6, -4.5], dir: [0.72, -.18, 1], spread: .5, speed: 4.2, width: 3.6, color: P.effluentHi }); root.add(fx.spray.points)
  fx.boom = new PartBuilder(); for (let x = -2; x <= 13; x += 1.2) { fx.boom.cyl(.09, .16, x, .9, -2.4, M.yellow, 12); fx.boom.cyl(.08, .16, x, .9, -1.6, M.graphite, 12) } fx.boom.build(root)
  fx.overflow = WaterEffects.createBeaconRing({ radius: 2.2, height: 13, color: P.fault }); fx.overflow.group.position.set(-4, .05, -4.5); root.add(fx.overflow.group); fx.overflow.group.visible = false
  fx.weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [110, 110], height: 38 })
}
function progressive(loader, steps) {
  if (typeof loader?.addBatch === 'function') loader.addBatch(steps)
  else if (typeof loader?.enqueue === 'function') steps.forEach(([name, run]) => loader.enqueue(name, run))
  else if (typeof loader?.add === 'function' && typeof loader?.start === 'function') { steps.forEach(([name, run]) => loader.add(name, run)); loader.start() }
  else { let i = 0, timer; const next = () => { if (i >= steps.length) return; steps[i++][1](); timer = requestAnimationFrame(next) }; timer = requestAnimationFrame(next); loader.cancel = () => cancelAnimationFrame(timer) }
}
const views = { all: { label: '断面全景', position: new THREE.Vector3(28, 21, 30), target: new THREE.Vector3(0, 2, 0) }, outfall: { label: '排口拍门', position: new THREE.Vector3(-13, 9, 15), target: new THREE.Vector3(-4, 2.2, -4) }, river: { label: '受纳河道', position: new THREE.Vector3(23, 13, 4), target: new THREE.Vector3(0, 1, 0) } }

export default function OutfallRiver3D({ outfall, section, blackOdor, detail, onClose }) {
  const engineRef = useRef(null), fxRef = useRef(null), loaderRef = useRef(null), [view, setView] = useState('all')
  const storm = useStormSim({ scope: 'flood' }), rain = Number(storm?.rainMmH ?? storm?.rain ?? 0) || 0
  const backwater = Number(storm?.hydraulics?.flood?.riverBackwaterM ?? storm?.riverBackwaterM ?? 0) || 0
  const cso = Number(storm?.csoPlumeIntensity ?? storm?.hydraulics?.flood?.csoPlumeIntensity ?? 0) || 0
  const engineOpts = useMemo(() => ({ background: P.bg, shadowRadius: 42 }), [])
  const onEngineReady = useCallback(engine => {
    engineRef.current = engine; const loader = loaderRef.current = createProgressiveLoader(engine), fx = fxRef.current = {}
    progressive(loader, [['河岸排口与监测设施', () => buildBanks(engine, fx, outfall)]])
  }, [outfall?.code])
  const grade = blackOdor?.grade || 'none', healthy = section?.reach == null || section.reach === '达标' || section.reach === '正常' || section.reach === true
  useEffect(() => { const fx = fxRef.current, engine = engineRef.current; if (!fx?.water) return; const waterColor = grade === 'severe' ? 0x303438 : grade === 'mild' ? 0x88754d : P.effluent; fx.water.mesh.material.color.setHex(waterColor); fx.water.mesh.material.opacity = grade === 'severe' ? .96 : grade === 'mild' ? .9 : .79; fx.alarm.material.color.setHex(healthy ? P.run : P.fault); fx.alarm.material.emissive.setHex(healthy ? P.run : P.fault); const isCso = outfall?.kind === 'cso', intensity = Math.min(2.5, (isCso ? Math.max(.25, cso) : outfall?.dryFlow ? .6 : .12) + rain / 90); const back = Math.min(2.2, Math.max(0, backwater)); fx.water.mesh.position.y = .92 + back; fx.gatePivot.rotation.x = THREE.MathUtils.clamp(intensity * .24 - back * .32, -.15, .7); fx.plume.mesh.visible = intensity > .08; fx.plume.mesh.scale.setScalar(.75 + intensity * .5); fx.plumeFan.scale.set(3 + intensity * 3.4, 1.4 + intensity * 1.8, 1); fx.plumeFan.material.color.setHex(grade === 'severe' ? 0x34383b : grade === 'mild' ? 0x9b7d47 : P.influent); fx.spray.update(0, intensity); const alert = grade === 'severe' || !healthy || (isCso && intensity > 1); fx.overflow.group.visible = alert; fx.overflow.update(engine?.t || 0, alert); fx.weather?.update?.(rain / 100); engine?.setTick((t, dt) => { fx.water.update?.(dt); fx.pipeFlow.update(dt); fx.intake.update(dt); fx.plume.update(dt); fx.spray.update(dt, intensity); fx.overflow.update(t, alert); fx.weather?.update?.(dt, rain / 100) }) }, [grade, healthy, outfall?.kind, outfall?.dryFlow, rain, backwater, cso])
  useEffect(() => { const fx = fxRef.current; if (!fx?.sign || !outfall?.code) return; fx.sign.material.map.dispose(); fx.sign.material.map = panelTexture(outfall.code); fx.sign.material.needsUpdate = true }, [outfall?.code])
  useEffect(() => { const engine = engineRef.current; if (engine) engine.goView(view) }, [view])
  useEffect(() => () => { loaderRef.current?.cancel?.(); fxRef.current?.weather?.dispose?.(); engineRef.current?.dispose?.(); loaderRef.current = null; fxRef.current = null; engineRef.current = null }, [])
  const waterLabel = grade === 'severe' ? '重度黑臭' : grade === 'mild' ? '轻度黄褐' : '清亮蓝绿'
  return <section className="f3d-shell outfall-f3d"><TwinCanvas className="f3d-twin-canvas" engineOpts={engineOpts} views={views} activeView={view} onView={setView} onEngineReady={onEngineReady}/><header className="f3d-head"><div><span className="f3d-kicker">RIVER OUTFALL · WATER QUALITY TWIN</span><h2>{outfall?.code || '入河排口'} · {outfall?.river || section?.name || '受纳河道'}</h2><p>{outfall?.kind === 'cso' ? '合流溢流口' : outfall?.kind === 'plant' ? '污水厂排口' : '雨水排口'} · DN{outfall?.diameter || '800–1500'} · {outfall?.dryFlow ? '旱流排放' : '拍门待命'}</p></div><button className="f3d-close" onClick={onClose}>×</button></header><nav className="f3d-viewbar"><SceneIntroButton scene="outfall" />{Object.entries(views).map(([key, item]) => <button key={key} className={view === key ? 'active' : ''} onClick={() => setView(key)}>{item.label}</button>)}</nav><aside className={'f3d-card f3d-river-card ' + grade}><span>河道水质状态</span><strong>{waterLabel}</strong><b>{section?.className || '水质断面'} · {section?.reach || '在线监测'}</b><dl><div><dt>DO</dt><dd>{blackOdor?.do ?? section?.do ?? '—'} mg/L</dd></div><div><dt>COD</dt><dd>{section?.cod ?? '—'} mg/L</dd></div><div><dt>NH₃-N</dt><dd>{section?.nh3 ?? '—'} mg/L</dd></div></dl><em>{outfall?.kind === 'cso' && cso > .2 ? `CSO 溢流羽流 · ${Math.round(cso * 100)}%` : outfall?.dryFlow ? '旱流羽流扩散中' : '拍门关闭'}</em></aside><div className="f3d-outfall-label">{outfall?.code || '排口'} <span>在线监测 {healthy ? '正常' : '异常'}</span>{detail?.name && <small> · {detail.name}</small>}</div><div className="f3d-storm-control"><StormSimBar scope="flood"/><small>本地暴雨与河道顶托推演</small></div><footer className="f3d-simbar f3d-quality"><div><span>河道回水</span><b>{backwater.toFixed(2)} m</b></div><div><span>CSO 羽流强度</span><b>{Math.round(cso * 100)}%</b></div><div><span>目标断面</span><b>{section?.targetName || section?.name || '受纳河道'}</b></div></footer></section>
}
