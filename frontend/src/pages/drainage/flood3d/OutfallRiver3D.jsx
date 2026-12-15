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
  const canvas = document.createElement('canvas'); canvas.width = 768; canvas.height = 192
  const context = canvas.getContext('2d'); context.fillStyle = '#10243c'; context.fillRect(0, 0, 768, 192)
  context.strokeStyle = color; context.lineWidth = 8; context.strokeRect(5, 5, 758, 182)
  context.fillStyle = color; context.textAlign = 'center'; context.textBaseline = 'middle'; context.font = 'bold 82px sans-serif'; context.fillText(text, 384, 96)
  const texture = new THREE.CanvasTexture(canvas); texture.colorSpace = THREE.SRGBColorSpace; return texture
}
const label = (root, text, position, size, color) => {
  const material = new THREE.MeshBasicMaterial({ map: panelTexture(text, color), side: THREE.DoubleSide, transparent: true })
  const mesh = new THREE.Mesh(new THREE.PlaneGeometry(...size), material); mesh.position.set(...position); root.add(mesh); return mesh
}
const addTreeLine = (root, side, lowGpu) => {
  const count = lowGpu ? 7 : 11, trunk = new THREE.InstancedMesh(new THREE.CylinderGeometry(.12, .19, 2.5, 7), M.brick, count)
  const crown = new THREE.InstancedMesh(new THREE.IcosahedronGeometry(1, 1), M.grass, count * 3), dummy = new THREE.Object3D()
  for (let i = 0; i < count; i++) {
    const x = -20 + i * (40 / (count - 1)), z = side * 15.2
    dummy.position.set(x, 4.6, z); dummy.scale.set(1, 1, 1); dummy.updateMatrix(); trunk.setMatrixAt(i, dummy.matrix)
    for (let crownIndex = 0; crownIndex < 3; crownIndex++) {
      const offsets = [[-.72, 5.85, -.25], [.68, 6.05, .22], [0, 6.65, -.02]][crownIndex]
      dummy.position.set(x + offsets[0], offsets[1], z + offsets[2]); dummy.scale.set(crownIndex === 2 ? 1.22 : 1.08, crownIndex === 2 ? 1.15 : 1.03, crownIndex === 2 ? 1.1 : 1.06); dummy.updateMatrix(); crown.setMatrixAt(i * 3 + crownIndex, dummy.matrix)
    }
  }
  const reeds = new THREE.InstancedMesh(new THREE.CylinderGeometry(.035, .06, 1.25, 5), M.grass, lowGpu ? 32 : 56)
  for (let i = 0; i < reeds.count; i++) { const x = -22 + (i % 14) * 3.4, z = side * (7.9 + (i % 3) * .3); dummy.position.set(x, .65 + (i % 4) * .12, z); dummy.rotation.z = (i % 2 ? -.12 : .12); dummy.scale.set(1, .7 + (i % 5) * .13, 1); dummy.updateMatrix(); reeds.setMatrixAt(i, dummy.matrix) }
  trunk.castShadow = crown.castShadow = reeds.castShadow = true; root.add(trunk, crown, reeds)
}
function buildBankTasks(engine, fx, outfall) {
  const root = engine.root, lowGpu = engine.lowGpu
  return [
    { name: '河床与生态护岸断面', build: () => {
      const scene = new PartBuilder()
      scene.box(48, 3.2, 34, 0, -3.6, 0, M.sludgeCake).box(48, .4, 34, 0, -.4, 0, M.concreteDark).box(48, .35, 15, 0, -.08, 0, M.sludgeCake)
      for (const side of [-1, 1]) {
        scene.box(48, .48, 1.2, 0, -.25, side * 7.9, M.concreteDark)
        for (let level = 0; level < 5; level++) {
          const z = side * (8.55 + level * .86), y = -.05 + level * .68
          scene.box(48, .62, .9, 0, y, z, level < 3 ? M.concreteLight : M.grass)
          if (level < 3) for (let x = -22; x < 23; x += 2.2) scene.boxC(1.96, .055, .035, x, y + .57, z, M.concreteDark)
        }
        scene.box(48, 3.5, 4.8, 0, -.4, side * 14, M.sludgeCake)
        scene.box(48, .2, 4.8, 0, 3.12, side * 14, M.grass)
        scene.box(48, .2, 3.2, 0, 3.12, side * 13.15, M.roofLight)
        scene.box(48, .08, 1.65, 0, 3.29, side * 13.15, M.brick)
        scene.box(48, .09, .16, 0, 4.25, side * 11.25, M.yellow)
        for (let x = -23; x <= 23; x += 2.4) {
          scene.cyl(.055, .95, x, 3.78, side * 11.25, M.yellow, 8)
          scene.cyl(.08, .22, x, 4.25, side * 11.25, M.yellow, 8)
        }
      }
      scene.build(root); addTreeLine(root, -1, lowGpu); addTreeLine(root, 1, lowGpu)
      const lamps = new PartBuilder()
      for (const side of [-1, 1]) for (let x = -18; x <= 18; x += 9) {
        lamps.cyl(.065, 3.8, x, 5.1, side * 10.7, M.graphite, 10)
        lamps.boxC(.72, .16, .24, x, 7.02, side * 10.7, M.yellow)
      }
      lamps.build(root)
      const bridge = new PartBuilder(), segments = 20, span = 25
      for (let i = 0; i < segments; i++) {
        const z = -span / 2 + (i + .5) * span / segments, height = 3.45 + 1.65 * (1 - (z / (span / 2)) ** 2), angle = Math.atan(-3.3 * z / ((span / 2) ** 2))
        bridge.boxC(2.3, .22, span / segments + .08, 11, height, z, M.roofLight, -angle)
        for (const x of [9.85, 12.15]) { bridge.boxC(.07, 1.05, .07, x, height + .58, z, M.steel); bridge.boxC(.09, .09, span / segments + .1, x, height + 1.12, z, M.railing, -angle); bridge.boxC(.14, .35, span / segments + .1, x, height - .28, z, M.steel, -angle) }
      }
      for (const z of [-12.5, 12.5]) bridge.boxC(3.2, .65, 1.6, 11, 3.12, z, M.concrete)
      bridge.build(root); return null
    } },
    { name: '箱涵、翼墙与铰接拍门', build: () => {
      const masonry = new PartBuilder()
      masonry.box(1.15, 3.3, .72, -6.22, .15, -5.95, M.concreteLight)
      masonry.box(1.15, 3.3, .72, -1.78, .15, -5.95, M.concreteLight)
      masonry.box(4.3, .72, .82, -4, 2.86, -5.95, M.concreteLight)
      masonry.box(4.3, .36, 1.05, -4, -.04, -5.82, M.concreteDark)
      masonry.boxC(1.9, 2.9, .48, -7.15, 1.45, -5.55, M.concrete, 0, -.18, -.1)
      masonry.boxC(1.9, 2.9, .48, -.85, 1.45, -5.55, M.concrete, 0, .18, .1)
      for (const x of [-6.35, -1.65]) masonry.boxC(.08, 2.8, .12, x, .9, -5.18, M.steel)
      for (const x of [-6, -2]) { masonry.boxC(.22, 2.4, .24, x, 3.7, -5.8, M.steel); masonry.boxC(.85, .15, .9, x, 2.65, -5.8, M.concreteTop) }
      masonry.boxC(4.5, .3, .55, -4, 4.95, -5.8, M.steel); masonry.cyl(.12, 2.5, -4, 3.65, -5.6, M.chrome, 12); masonry.boxC(.72, .45, .58, -4, 5.25, -5.8, M.blue)
      for (const z of [-6.2, -5.4]) masonry.boxC(5.1, .08, .08, -4, 3.3, z, M.railing)
      masonry.build(root)
      const conduit = new THREE.Mesh(new THREE.CylinderGeometry(1.23, 1.23, 13, 32, 1, true), M.concreteDark)
      conduit.rotation.x = Math.PI / 2; conduit.position.set(-4, 1.05, -12.1); conduit.castShadow = true; root.add(conduit)
      const liner = new THREE.Mesh(new THREE.CylinderGeometry(1.02, 1.02, 13.05, 32, 1, true), M.steelDark || M.steel)
      liner.rotation.x = Math.PI / 2; liner.position.copy(conduit.position); root.add(liner)
      const flowPipe = WaterEffects.createFlowPipe([[-4, 1.05, -21], [-4, 1.05, -13], [-4, 1.05, -6.1]], { radius: .56, color: P.steelDark, arrowColor: P.cyan, speed: .58 })
      root.add(flowPipe.mesh); fx.flowPipe = flowPipe
      fx.gatePivot = new THREE.Group(); fx.gatePivot.position.set(-4, 2.02, -5.14); root.add(fx.gatePivot)
      const door = new THREE.Group(); fx.gatePivot.add(door); fx.gate = door
      const slab = new THREE.Mesh(new THREE.BoxGeometry(2.48, 2.22, .2), new THREE.MeshStandardMaterial({ color: 0x77858b, roughness: .48, metalness: .72 }))
      slab.position.set(0, -1.1, 0); slab.castShadow = true; door.add(slab)
      const ribMat = new THREE.MeshStandardMaterial({ color: 0x9da9a9, roughness: .5, metalness: .66 })
      for (const x of [-.96, 0, .96]) { const rib = new THREE.Mesh(new THREE.BoxGeometry(.12, 1.95, .12), ribMat); rib.position.set(x, -1.1, .15); door.add(rib) }
      const hinge = new THREE.Mesh(new THREE.CylinderGeometry(.13, .13, 2.75, 16), M.chrome); hinge.rotation.z = Math.PI / 2; hinge.position.y = .03; fx.gatePivot.add(hinge)
      const nameplate = label(root, outfall?.code || '入河排口', [-8.0, 3.05, -5.25], [4.1, .78], '#7dd3fc'); fx.sign = nameplate
      const headwallLamp = new THREE.Mesh(new THREE.SphereGeometry(.24, 14, 10), new THREE.MeshStandardMaterial({ color: P.run, emissive: P.run, emissiveIntensity: 1.1 }))
      headwallLamp.position.set(-7.2, 3.65, -5.7); headwallLamp.userData.materialMutable = true; root.add(headwallLamp); fx.alarm = headwallLamp
      return null
    } },
    { name: '河岸浮标与太阳能采样亭', build: () => {
      const stations = new PartBuilder()
      for (const [x, side] of [[-14, -1], [15, 1]]) {
        stations.cyl(.62, .38, x, .95, side * 2.4, M.yellow, 24)
        stations.cyl(.39, .18, x, 1.23, side * 2.4, M.white, 20)
        stations.cyl(.07, 1.2, x, 1.88, side * 2.4, M.steel, 12)
        stations.boxC(.68, .08, .42, x, 2.54, side * 2.4, M.blue)
        stations.cyl(.1, .72, x, 1.82, side * 2.4, M.white, 12)
      }
      stations.box(1.65, 1.9, 1.35, 18, .15, -9.3, M.white)
      stations.boxC(1.9, .1, 1.55, 18, 2.22, -9.3, M.blue)
      for (const x of [17.35, 18.65]) stations.boxC(.08, 1.65, .08, x, 1.05, -9.3, M.steel)
      stations.box(1.3, .92, .08, 18, 1.12, -8.59, M.glassTint)
      stations.build(root)
      fx.buoyBeacons = []
      for (const [x, z] of [[-14, -2.4], [15, 2.4]]) {
        const beacon = new THREE.Mesh(new THREE.SphereGeometry(.11, 10, 8), new THREE.MeshBasicMaterial({ color: P.run })); beacon.position.set(x, 2.63, z); root.add(beacon); fx.buoyBeacons.push(beacon)
      }
      fx.upstreamSign = label(root, '上游对照断面', [-14, 3.05, -2.4], [3.4, .58], '#fff4bd')
      fx.downstreamSign = label(root, '下游监测断面', [15, 3.05, 2.4], [3.4, .58], '#fff4bd')
      return null
    } },
    { name: '分层河面与污染羽流', build: () => {
      const layers = [
        { width: 46, depth: 14.7, color: P.clarified, opacity: .78, amp: .065 },
        { width: 38, depth: 12.4, color: 0x49acb2, opacity: .16, amp: .08 },
        { width: 29, depth: 9.6, color: 0x8ad0c1, opacity: .09, amp: .095 },
      ]
      fx.waterLayers = layers.map((options, index) => {
        const water = WaterEffects.createWaterSurface({ width: options.width, depth: options.depth, color: options.color, opacity: options.opacity, segX: lowGpu ? 28 : 52, segZ: lowGpu ? 16 : 28, waveAmp: options.amp })
        water.mesh.position.set(0, .92 + index * .025, 0); root.add(water.mesh); return water
      })
      fx.water = fx.waterLayers[0]
      fx.plume = WaterEffects.createFlowRibbon([[-3.8, 1.02, -4.9], [-1.5, .99, -2.5], [2.6, .96, 0], [8.3, .94, 1.2]], { width: 3.4, color: P.influent, arrowColor: P.heatGlow, speed: .48, yOffset: .12 }); root.add(fx.plume.mesh)
      fx.diffusion = createPollutionPlume(root, lowGpu)
      fx.backflow = WaterEffects.createFlowRibbon([[9, .94, 2], [4, .94, .7], [-1, .94, -1.8], [-4, .94, -4.7]], { width: 1.45, color: P.fault, arrowColor: P.heatGlow, speed: .78, yOffset: .09 }); root.add(fx.backflow.mesh)
      fx.backflow.mesh.visible = false
      fx.backwaterSign = label(root, '外江顶托 · 拍门受压', [2, 4.7, -1], [6.8, .76], '#fb7185'); fx.backwaterSign.visible = false
      fx.spray = WaterEffects.createSprayJet({ count: lowGpu ? 28 : 96, origin: [-4, 1.2, -4.8], dir: [.12, -.14, 1], spread: .65, speed: 3.3, width: 2.7, color: P.effluentHi }); root.add(fx.spray.points)
      fx.overflow = WaterEffects.createBeaconRing({ radius: 2.1, height: 11, color: P.fault }); fx.overflow.group.position.set(-4, .08, -4.7); root.add(fx.overflow.group); fx.overflow.group.visible = false
      fx.weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [70, 58], height: 30, count: lowGpu ? 68 : 260 })
      fx.weather?.group?.removeFromParent(); if (fx.weather?.group) root.add(fx.weather.group)
      return fx.weather?.group || null
    } },
  ]
}
const views = {
  all: { label: '河道全景', position: new THREE.Vector3(31, 23, 34), target: new THREE.Vector3(0, 2.1, 0) },
  outfall: { label: '箱涵拍门', position: new THREE.Vector3(-13, 9, 15), target: new THREE.Vector3(-4, 1.5, -4) },
  river: { label: '监测断面', position: new THREE.Vector3(24, 14, 7), target: new THREE.Vector3(2, 1.1, 0) },
}
const themeName = value => {
  const raw = typeof value === 'string' ? value : value?.theme || value?.mode || value?.value
  return /night|dark|夜/i.test(String(raw || '')) ? 'night' : 'day'
}

export default function OutfallRiver3D({ outfall, section, blackOdor, detail, onClose }) {
  const engineRef = useRef(null), fxRef = useRef(null), loaderRef = useRef(null)
  const [sceneReady, setSceneReady] = useState(false), [view, setView] = useState('all'), [theme, setTheme] = useState('day')
  const storm = useStormSim({ scope: 'flood' })
  const rain = Number(storm?.state?.rainMmH ?? storm?.rainMmH ?? storm?.rain ?? 0) || 0
  const reportedBackwater = Number(storm?.hydraulics?.flood?.riverBackwaterM ?? storm?.riverBackwaterM ?? 0) || 0
  const cso = Number(storm?.csoPlumeIntensity ?? storm?.hydraulics?.flood?.csoPlumeIntensity ?? 0) || 0
  const backwater = Math.max(reportedBackwater, rain >= 20 ? Math.min(1.55, (rain - 10) / 58) : 0)
  const flow = useMemo(() => riverFlowState({ backwater, rain, cso, kind: outfall?.kind, dryFlow: outfall?.dryFlow }), [backwater, rain, cso, outfall?.kind, outfall?.dryFlow])
  const engineOpts = useMemo(() => ({ background: 0x0b1f38, shadowRadius: 48 }), [])
  const onEngineReady = useCallback(engine => {
    engineRef.current = engine; setSceneReady(false); const fx = fxRef.current = {}
    loaderRef.current = engine.mountProgressive(buildBankTasks(engine, fx, outfall), { onePerFrame: true, onDone: () => setSceneReady(true) })
  }, [outfall?.code])
  const grade = blackOdor?.grade || 'none'
  const healthy = section?.reach == null || section.reach === '达标' || section.reach === '正常' || section.reach === true

  useEffect(() => {
    const onTheme = event => setTheme(themeName(event.detail))
    window.addEventListener('sw:twin3d-theme', onTheme)
    return () => window.removeEventListener('sw:twin3d-theme', onTheme)
  }, [])
  useEffect(() => {
    const engine = engineRef.current
    if (!engine) return
    const night = theme === 'night'
    const background = night ? 0x040b16 : 0x0b1f38
    engine.scene.background = new THREE.Color(background); engine.renderer.setClearColor(background, 1)
    engine.sun.intensity = night ? .48 : 1.65
    engine.markActive?.(250)
  }, [theme, sceneReady])
  useEffect(() => {
    const fx = fxRef.current, engine = engineRef.current
    if (!sceneReady || !engine || !fx?.water) return
    const waterColor = grade === 'severe' ? 0x303438 : grade === 'mild' ? 0x88754d : P.effluent
    const sourceColor = grade === 'severe' ? 0x34383b : grade === 'mild' ? 0x9b7d47 : P.influent
    const { back, backflow, dryPollution, plumeIntensity, outflowIntensity } = flow
    const csoSurge = outfall?.kind === 'cso' && rain > .1 ? Math.min(2.5, Math.max(plumeIntensity, cso + rain / 90)) : plumeIntensity
    const level = .92 + back, alert = backflow || grade === 'severe' || !healthy || (outfall?.kind === 'cso' && (csoSurge > 1 || rain >= 45))
    fx.waterLayers.forEach((layer, index) => {
      layer.mesh.material.color.setHex(index === 0 ? waterColor : grade === 'none' ? (index === 1 ? 0x49acb2 : 0x8ad0c1) : waterColor)
      layer.mesh.position.y = level + index * .025
    })
    fx.water.mesh.material.opacity = grade === 'severe' ? .94 : grade === 'mild' ? .86 : .78
    fx.alarm.material.color.setHex(alert ? P.fault : P.run); fx.alarm.material.emissive.setHex(alert ? P.fault : P.run)
    fx.gate.rotation.x = backflow ? THREE.MathUtils.clamp(back * .08, 0, .18) : -THREE.MathUtils.clamp(outflowIntensity * .32, 0, .78)
    fx.plume.mesh.visible = (csoSurge > .08 || backflow && dryPollution) && (dryPollution || rain > .1 || outfall?.kind === 'plant')
    fx.plume.mesh.position.y = level - .92
    fx.backflow.mesh.visible = backflow; fx.backflow.mesh.position.y = level + .11
    fx.backwaterSign.visible = backflow
    fx.overflow.group.visible = alert
    fx.flowPipe.mesh.material.emissiveIntensity = backflow ? .8 : outflowIntensity ? .52 : .025
    fx.buoyBeacons.forEach((beacon, index) => {
      const abnormal = !healthy || alert || (index === 1 && csoSurge > .5)
      beacon.material.color.setHex(abnormal ? P.fault : P.run)
      beacon.visible = !abnormal || Math.sin(engine.t * 7 + index) > -.25
    })
    const plumeState = { intensity: Math.max(csoSurge, backflow && dryPollution ? .38 : 0), level, sourceColor, waterColor }
    const update = (t, dt) => {
      fx.waterLayers.forEach(layer => layer.update?.(t))
      fx.flowPipe.update(dt * (backflow ? -.18 : outflowIntensity))
      fx.plume.update(dt * Math.max(.35, csoSurge)); fx.backflow.update(backflow ? dt : 0)
      fx.backflow.mesh.children[1].material.opacity = .7 + .25 * Math.sin(t * 5)
      fx.diffusion.update(t, dt, plumeState)
      fx.spray.update(dt, backflow ? Math.max(.22, csoSurge * .3) : Math.max(outflowIntensity, csoSurge))
      fx.overflow.update(t, alert)
      fx.alarm.material.emissiveIntensity = alert ? 1.15 + .55 * Math.sin(t * 6) : 1.05
      fx.weather?.update?.(t, dt, rain / 100)
      engine.scene.background?.setHex(theme === 'night' ? 0x040b16 : 0x0b1f38)
    }
    update(engine.t, 0); engine.setTick(update)
  }, [sceneReady, grade, healthy, outfall?.kind, rain, flow, theme])
  useEffect(() => {
    const fx = fxRef.current
    if (!fx?.sign) return
    const texture = panelTexture(outfall?.code || '入河排口')
    fx.sign.material.map?.dispose(); fx.sign.material.map = texture; fx.sign.material.needsUpdate = true
  }, [outfall?.code, sceneReady])
  useEffect(() => { const engine = engineRef.current; if (engine) engine.goView(view) }, [view])
  useEffect(() => () => {
    loaderRef.current?.cancel?.(); fxRef.current?.weather?.dispose?.()
    fxRef.current?.waterLayers?.forEach(layer => layer.dispose?.())
    fxRef.current?.flowPipe?.dispose?.(); fxRef.current?.plume?.dispose?.(); fxRef.current?.backflow?.dispose?.(); fxRef.current?.spray?.dispose?.(); fxRef.current?.overflow?.dispose?.()
    engineRef.current?.dispose?.(); loaderRef.current = null; fxRef.current = null; engineRef.current = null
  }, [])

  const waterLabel = grade === 'severe' ? '重度黑臭' : grade === 'mild' ? '轻度黄褐' : '清亮蓝绿'
  const modeLabel = flow.backflow ? '外江顶托 · 拍门受压 / 倒灌风险（推演）' : outfall?.kind === 'cso' && flow.plumeIntensity > .2 ? `CSO 溢流羽流 · ${Math.round(cso * 100)}%` : flow.dryPollution ? '晴天混接污染 · 扩散渐消（推演）' : outfall?.kind === 'plant' ? '处理尾水排放' : flow.outflowIntensity ? '雨水排放' : '拍门关闭'
  return <section className="f3d-shell outfall-f3d"><TwinCanvas className="f3d-twin-canvas" engineOpts={engineOpts} views={views} activeView={view} onView={setView} onEngineReady={onEngineReady}/><header className="f3d-head"><div><span className="f3d-kicker">RIVER OUTFALL · WATER QUALITY TWIN</span><h2>{outfall?.code || '入河排口'} · {outfall?.river || section?.name || '受纳河道'}</h2><p>{outfall?.kind === 'cso' ? '合流溢流口' : outfall?.kind === 'plant' ? '污水厂排口' : '雨水排口'} · DN{outfall?.diameter || '800–1500'} · {outfall?.dryFlow ? '旱流排放' : '拍门待命'}</p></div><button className="f3d-close" onClick={onClose}>×</button></header><nav className="f3d-viewbar"><SceneIntroButton scene="outfall"/>{Object.entries(views).map(([key, item]) => <button key={key} className={view === key ? 'active' : ''} onClick={() => setView(key)}>{item.label}</button>)}</nav><aside className={'f3d-card f3d-river-card ' + grade}><span>河道水质状态</span><strong>{waterLabel}</strong><b>{section?.className || '水质断面'} · {section?.reach || '在线监测'}</b><dl><div><dt>DO</dt><dd>{blackOdor?.do ?? section?.do ?? '—'} mg/L</dd></div><div><dt>COD</dt><dd>{blackOdor?.cod ?? section?.cod ?? '—'} mg/L</dd></div><div><dt>NH₃-N</dt><dd>{blackOdor?.nh3 ?? section?.nh3 ?? '—'} mg/L</dd></div></dl><em>{modeLabel}</em></aside><div className="f3d-outfall-label">{outfall?.code || '排口'} <span>在线监测 {healthy ? '正常' : '异常'}</span>{detail?.name && <small> · {detail.name}</small>}</div><div className="f3d-dock"><div className="f3d-storm-control"><StormSimBar scope="flood"/><small>本地暴雨与河道顶托推演 · {Math.round(rain)} mm/h</small></div><footer className="f3d-simbar f3d-quality"><div><span>河道回水</span><b>{flow.back.toFixed(2)} m</b></div><div><span>CSO 羽流强度</span><b>{Math.round(cso * 100)}%</b></div><div><span>目标断面</span><b>{section?.targetName || section?.name || '受纳河道'}</b></div></footer></div></section>
}
