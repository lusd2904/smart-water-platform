import SceneIntroButton from '../../../components/twin3d/intro/SceneIntroButton.jsx'
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { FLOOD_LEVELS, floodLevel, floodWaterY } from './floodSceneEffects.js'
import './flood3d.css'

const box = (pb, w, h, d, x, y, z, mat) => pb.box(w, h, d, x, y, z, mat)
const makeTexture = (text, color = '#fbbf24') => {
  const c = document.createElement('canvas'); c.width = 768; c.height = 192
  const g = c.getContext('2d'); g.fillStyle = '#10243c'; g.fillRect(0, 0, c.width, c.height)
  g.strokeStyle = color; g.lineWidth = 8; g.strokeRect(5, 5, c.width - 10, c.height - 10)
  g.fillStyle = color; g.font = 'bold 88px sans-serif'; g.textAlign = 'center'; g.textBaseline = 'middle'; g.fillText(text, c.width / 2, c.height / 2)
  const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; return t
}
function addBillboard(root, text, position, size, color) {
  const texture = makeTexture(text, color), material = new THREE.MeshBasicMaterial({ map: texture, side: THREE.DoubleSide })
  const mesh = new THREE.Mesh(new THREE.PlaneGeometry(...size), material); mesh.position.set(...position); root.add(mesh); return mesh
}
function buildRoadTasks(engine, fx) {
  const root = engine.root
  return [
    { name: '道路桥面与立交主体', build: () => {
      const pb = new PartBuilder()
      box(pb, 48, .35, 29, 0, -.35, 0, M.concreteDark); box(pb, 44, .28, 18, 0, -.04, 0, M.asphalt)
      box(pb, 44, .2, 2.2, 0, .02, -10.1, M.concreteLight); box(pb, 44, .2, 2.2, 0, .02, 10.1, M.concreteLight)
      for (let z = -6.8; z <= 6.81; z += 4.5) for (let x = -20; x <= 20; x += 4.2) box(pb, 2.1, .035, .12, x, .12, z, M.white)
      for (const z of [-8.95, 8.95]) { box(pb, 44, .24, .22, 0, .1, z, M.yellow); for (let x = -21; x <= 21; x += 2) pb.cyl(.055, .82, x, .52, z, M.steel, 12) }
      for (const x of [-19, -10, 0, 10, 19]) { box(pb, 2.3, .1, .8, x, .14, -8.1, M.graphite); box(pb, 2.1, .07, .62, x, .24, -8.1, M.grating); for (let i = -5; i <= 5; i++) box(pb, .035, .03, .6, x + i * .17, .3, -8.1, M.steel) }
      box(pb, 30, .65, 15, 0, 8.15, 0, M.concreteLight); box(pb, 30, 1.25, 2.2, 0, 7.15, 0, M.concreteDark); box(pb, 30, .2, .18, 0, 8.82, -7.1, M.steel); box(pb, 30, .2, .18, 0, 8.82, 7.1, M.steel)
      for (const x of [-12, 0, 12]) for (const z of [-4.8, 4.8]) { box(pb, 1.25, 7.1, 1.3, x, .55, z, M.concrete); box(pb, 2.2, .35, 2.2, x, 7.25, z, M.concreteDark) }
      for (const x of [-14, -7, 0, 7, 14]) { box(pb, .14, .72, .18, x, 8.83, -7.05, M.yellow); box(pb, .14, .72, .18, x, 8.83, 7.05, M.yellow) }
      for (const x of [-13, -4, 5, 14]) { pb.cyl(.09, 3.7, x, 10, -5.8, M.steel, 12); box(pb, .75, .12, .12, x + .32, 13.5, -5.8, M.steel); const lamp = new THREE.Mesh(new THREE.SphereGeometry(.16, 12, 8), new THREE.MeshBasicMaterial({ color: 0xffdf9a })); lamp.position.set(x + .58, 13.38, -5.8); root.add(lamp) }
      for (const x of [-13, 13]) { box(pb, .36, 5.1, .36, x, .55, -11.8, M.steel); box(pb, .65, .18, .65, x, .55, -11.8, M.graphite) }
      box(pb, 26.4, .42, .42, 0, 5.35, -11.8, M.steel); const stage = new THREE.Group(); pb.build(stage); root.add(stage); return stage
    } },
    { name: '水尺、排水管与检查井', build: () => {
      fx.message = addBillboard(root, '正常通行', [0, 5.45, -11.59], [8.2, 1.8], '#34d399')
      const ruler = new PartBuilder(); ruler.boxC(.28, 4.7, .3, -20.5, 2.5, 0, M.graphite); ruler.box(.75, .1, .75, -20.5, .24, 0, M.steel)
      for (let cm = 0; cm <= 100; cm += 5) { const material = cm >= 50 ? M.red : cm >= 30 ? M.orange : cm >= 15 ? M.yellow : M.cyan; ruler.boxC(cm % 10 ? .4 : .75, .035, .08, -20.1, floodWaterY(cm), .2, material) }
      ruler.build(root)
      addBillboard(root, '电子水尺', [-20.15, 5.5, .2], [2.8, .6], '#7dd3fc')
      fx.rulerLabel = addBillboard(root, '0 cm', [-20.15, 4.85, .2], [2.8, .6], '#34d399')
      fx.rulerLabel.userData.materialMutable = true
      fx.thresholdMarkers = FLOOD_LEVELS.map(({ cm, label, color }) => {
        const marker = new THREE.Mesh(new THREE.BoxGeometry(1.05, .07, .12), new THREE.MeshStandardMaterial({ color, emissive: color, emissiveIntensity: .08 }))
        marker.position.set(-20.05, floodWaterY(cm), .28); marker.userData.materialMutable = true; root.add(marker)
        addBillboard(root, cm + ' cm ' + label, [-17.7, floodWaterY(cm) + .12, .23], [3.3, .5], color)
        return { cm, marker }
      })
      fx.rulerCursor = new THREE.Mesh(new THREE.BoxGeometry(1.25, .055, .15), new THREE.MeshBasicMaterial({ color: 0xe6faff }))
      fx.rulerCursor.position.set(-20.05, floodWaterY(0), .4); root.add(fx.rulerCursor)
      fx.pipe = WaterEffects.createFlowPipe([[-20, .5, -8.1], [-12, .42, -8.1], [-8, .35, -6], [-4, .32, -6]], { radius: .23, color: P.steelDark, arrowColor: P.cyan, speed: .28 }); root.add(fx.pipe.mesh)
      const manhole = new PartBuilder(); manhole.cyl(.72, .09, -4.5, .35, -7.9, M.graphite, 32); manhole.cyl(.58, .035, -4.5, .42, -7.9, M.steel, 32); manhole.build(root)
      fx.beacon = WaterEffects.createBeaconRing({ radius: 2.3, height: 12, color: P.fault }); fx.beacon.group.position.set(-4.5, .1, -7.9); root.add(fx.beacon.group); return null
    } },
    { name: '应急泵车与抽排软管', build: () => {
      const truck = new PartBuilder(); truck.box(6.2, 1.15, 2.5, 13, .4, 5, M.orange); truck.box(2.15, 1.8, 2.4, 14.6, 1.55, 5, M.blue); truck.box(1.7, .95, 2.3, 11.15, 1.35, 5, M.yellow); truck.box(.12, .75, 2.05, 13.1, .65, 5, M.graphite)
      for (const x of [11, 15]) for (const z of [3.55, 6.45]) { truck.cyl(.55, .28, x, .48, z, M.rubber, 24, Math.PI / 2); truck.cyl(.25, .3, x, .48, z, M.steel, 20, Math.PI / 2) }
      truck.build(root); fx.beaconLamp = new THREE.Mesh(new THREE.SphereGeometry(.25, 16, 12), new THREE.MeshStandardMaterial({ color: P.heat, emissive: P.heat, emissiveIntensity: 1.6 })); fx.beaconLamp.position.set(14.6, 3.55, 5); root.add(fx.beaconLamp)
      fx.beaconLamp.userData.materialMutable = true
      fx.hose = WaterEffects.createFlowPipe([[3, .42, -4], [5, .45, 2], [8, .9, 5], [11, 1.3, 5.9]], { radius: .16, color: P.orange, arrowColor: P.yellow, speed: .55 }); root.add(fx.hose.mesh)
      fx.discharge = WaterEffects.createFlowPipe([[11.5, 1.3, 4], [17, .8, 2], [20, .5, -3], [20, .5, -8]], { radius: .14, color: P.blue, arrowColor: P.cyan, speed: .65 }); root.add(fx.discharge.mesh)
      const ends = new PartBuilder(); ends.cyl(.38, .25, 3, .4, -4, M.grating, 16); ends.box(1.4, .15, 1.8, 20, .25, -9.2, M.grating); ends.build(root)
      addBillboard(root, '积水吸入 → 泵车', [7, 2.3, 6.4], [4.5, .65], '#fbbf24')
      addBillboard(root, '泵车 → 路侧排水', [18.4, 2.1, -7.8], [4.5, .65], '#7dd3fc')
      fx.spray = WaterEffects.createSprayJet({ count: engine.lowGpu ? 36 : 120, origin: [20, .5, -8], dir: [0, .15, -1], spread: .18, speed: 1.6, width: .8, color: P.effluentHi }); root.add(fx.spray.points); return null
    } },
    { name: '积水水面与气象效果', build: () => {
      fx.water = WaterEffects.createWaterSurface({ width: 44, depth: 15.5, color: P.clarified, opacity: .72, segX: 44, segZ: 24, waveAmp: .065 }); fx.water.mesh.position.set(0, floodWaterY(0), 0); root.add(fx.water.mesh)
      fx.weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [110, 110], height: 38, count: engine.lowGpu ? 120 : 360 }); fx.weather?.group?.removeFromParent(); if (fx.weather?.group) root.add(fx.weather.group)
      let lastMessage = 'normal'
      fx.setMessage = state => { if (state === lastMessage) return; lastMessage = state; const [text, color] = state === 'danger' ? ['封闭禁行', '#fb7185'] : state === 'close' || state === 'watch' ? ['注意积水', '#fbbf24'] : ['正常通行', '#34d399']; const t = makeTexture(text, color); fx.message.material.map.dispose(); fx.message.material.map = t; fx.message.material.needsUpdate = true }
      return null
    } },
  ]
}

const views = { all: { label: '立交全景', position: new THREE.Vector3(30, 24, 34), target: new THREE.Vector3(0, 2.2, 0) }, underpass: { label: '桥洞水尺', position: new THREE.Vector3(-25, 7, 13), target: new THREE.Vector3(-18.4, 2.7, 0) }, pump: { label: '应急抽排', position: new THREE.Vector3(26, 12, 17), target: new THREE.Vector3(12, 1.5, 0) } }

export default function UnderpassFlood3D({ point, depthCm = 0, rainMmH = 0, manhole, onClose }) {
  const engineRef = useRef(null), fxRef = useRef(null), loaderRef = useRef(null), [sceneReady, setSceneReady] = useState(false), [view, setView] = useState('all'), [depth, setDepth] = useState(Math.max(0, Math.min(100, +depthCm || 0)))
  const storm = useStormSim({ scope: 'flood', rainMmH }), stormRain = Number(storm?.state?.rainMmH ?? storm?.rainMmH ?? storm?.rain ?? rainMmH) || 0
  const simulatedDepth = Math.min(100, Math.max(depth, Number(storm?.hydraulics?.flood?.underpassDepthCm) || 0)), state = floodLevel(simulatedDepth)
  const pumpPower = simulatedDepth > 0 ? Math.min(1, .2 + simulatedDepth / 100 + stormRain / 200) : 0
  const engineOpts = useMemo(() => ({ background: P.bg, shadowRadius: 45 }), [])
  const onEngineReady = useCallback(engine => {
    engineRef.current = engine; setSceneReady(false); const fx = fxRef.current = {}
    loaderRef.current = engine.mountProgressive(buildRoadTasks(engine, fx), { onePerFrame: true, onDone: () => setSceneReady(true) })
  }, [])
  useEffect(() => setDepth(Math.max(0, Math.min(100, +depthCm || 0))), [depthCm])
  useEffect(() => {
    const engine = engineRef.current, fx = fxRef.current
    if (!sceneReady || !engine || !fx?.water) return
    const color = state === 'danger' ? '#ef4444' : state === 'close' ? '#fb923c' : state === 'watch' ? '#fbbf24' : '#34d399'
    fx.water.mesh.visible = simulatedDepth > 0
    fx.water.mesh.position.y = floodWaterY(simulatedDepth)
    fx.water.mesh.material.color.setHex(state === 'danger' ? P.fault : state === 'close' ? P.heat : P.clarified)
    fx.water.mesh.material.opacity = .58 + simulatedDepth / 320
    fx.setMessage(state)
    const readout = Math.round(simulatedDepth) + ' cm'
    if (fx.readout !== readout || fx.readoutState !== state) {
      fx.readout = readout; fx.readoutState = state; fx.rulerLabel.material.map.dispose()
      fx.rulerLabel.material.map = makeTexture(readout, color); fx.rulerLabel.material.needsUpdate = true
    }
    fx.rulerCursor.position.y = floodWaterY(simulatedDepth)
    const alert = !!manhole?.warnAhead || simulatedDepth >= 30 || stormRain >= 50
    fx.beacon.group.visible = alert
    fx.hose.mesh.material.emissiveIntensity = pumpPower ? .4 + pumpPower : .03
    fx.discharge.mesh.material.emissiveIntensity = pumpPower ? .4 + pumpPower : .03
    const update = (t, dt) => {
      fx.water.update?.(t); fx.pipe.update(simulatedDepth > 0 ? dt : 0)
      fx.hose.update(dt * pumpPower); fx.discharge.update(dt * pumpPower)
      fx.spray.update(dt, pumpPower); fx.beacon.update(t, alert)
      for (const { cm, marker } of fx.thresholdMarkers) marker.material.emissiveIntensity = simulatedDepth >= cm ? 1.1 + .45 * Math.sin(t * 5) : .08
      fx.beaconLamp.material.emissiveIntensity = pumpPower ? 1.1 + Math.sin(t * 7) * .7 : .08
      fx.weather?.update?.(t, dt, stormRain / 100)
    }
    update(engine.t, 0); engine.setTick(update)
  }, [sceneReady, simulatedDepth, state, pumpPower, stormRain, manhole?.warnAhead])
  useEffect(() => { const engine = engineRef.current; if (engine) engine.goView(view); else if (view !== 'all') setView('all') }, [view])
  useEffect(() => () => { loaderRef.current?.cancel?.(); fxRef.current?.weather?.dispose?.(); engineRef.current?.dispose?.(); loaderRef.current = null; fxRef.current = null; engineRef.current = null }, [])
  return <section className="f3d-shell underpass-f3d"><TwinCanvas className="f3d-twin-canvas" engineOpts={engineOpts} views={views} activeView={view} onView={setView} onEngineReady={onEngineReady}/><header className="f3d-head"><div><span className="f3d-kicker">URBAN FLOOD RESPONSE · 3D SCENE</span><h2>{point?.name || '下凹式立交内涝实景'}</h2><p>{point?.plant || '城市排水防汛'} · {point?.pumpName || '应急移动排涝泵车'} · {stormRain} mm/h</p></div><button className="f3d-close" onClick={onClose}>×</button></header><nav className="f3d-viewbar"><SceneIntroButton scene="underpass" />{Object.entries(views).map(([key, item]) => <button key={key} className={view === key ? 'active' : ''} onClick={() => setView(key)}>{item.label}</button>)}</nav><aside className={'f3d-card f3d-flood-card ' + state}><span>实时积水深度</span><strong>{Math.round(simulatedDepth)}<small> cm</small></strong><b>{state === 'danger' ? '危险淹没' : state === 'close' ? '达到封闭线' : state === 'watch' ? '警戒水位' : '水位正常'}</b><div className="f3d-gauges"><i style={{ height: 4, marginLeft: simulatedDepth + '%' }}/></div>{(manhole?.warnAhead || simulatedDepth >= 30) && <em>窨井预警 · 井口涌水</em>}<em>{pumpPower > 0 ? '泵车抽排 · ' + Math.round(pumpPower * 100) + '% 功率（推演）' : '泵车待命 · 无积水'}</em></aside><footer className="f3d-simbar"><label htmlFor="flood-depth">本地积水演进推演 <b>{depth} cm</b></label><input id="flood-depth" type="range" min="0" max="100" value={depth} onChange={e => setDepth(+e.target.value)}/><div><span>0 cm</span><span>15 警示</span><span>30 封闭</span><span>50 危险</span><span>100 cm</span></div></footer><div className="f3d-storm-control"><StormSimBar scope="flood"/><small>本地暴雨淹没推演，不控制现场泵车</small></div><div className="f3d-legend"><i className="watch"/>15 cm 警示线 <i className="close"/>30 cm 封闭线 <i className="danger"/>50 cm 危险线</div></section>
}
