import * as THREE from 'three'
import { M as STANDARD_M, lampMat } from '../../wwtp/twin3d/core/materials.js'
import { PartBuilder, textTexture } from '../../wwtp/twin3d/core/builder.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { sceneMaterials, sceneMaterial } from './lowGpu.js'

export const meta = { type: 'sec_skid', name: '箱式无负压变频供水机组', refs: ['箱式管网叠压供水机组：稳流补偿罐、立式多级泵、气压罐、总管及分体变频控制柜'], size: { w: 6.5, d: 3.4, h: 2.8 } }
const steelMaterial = () => new THREE.MeshStandardMaterial({ color: P.stainless, roughness: .29, metalness: .82 })
function pipe(a, b, radius, material, segments = 16) {
  const start = new THREE.Vector3(...a), end = new THREE.Vector3(...b), delta = end.clone().sub(start)
  const mesh = new THREE.Mesh(new THREE.CylinderGeometry(radius, radius, delta.length(), segments), material)
  mesh.position.copy(start.add(end).multiplyScalar(.5)); mesh.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), delta.normalize()); return mesh
}
function bladeGeo() {
  const g = new THREE.BufferGeometry(), verts = []
  for (let i = 0; i < 6; i++) {
    const a = i * Math.PI / 3, b = a + .42
    verts.push(0, 0, 0, Math.cos(a) * .14, Math.sin(a) * .14, 0, Math.cos(b) * .26, Math.sin(b) * .26, .03)
  }
  g.setAttribute('position', new THREE.Float32BufferAttribute(verts, 3)); g.computeVertexNormals(); return g
}

export function build(opts = {}) {
  const M = sceneMaterials(STANDARD_M, opts.lowGpu), steel = opts.lowGpu ? new THREE.MeshLambertMaterial({ color: P.stainless }) : steelMaterial()
  const root = new THREE.Group(); root.name = opts.id || meta.type
  const radialSegments = opts.lowGpu ? 10 : 24
  const pb = new PartBuilder(), equip = [], pumps = [], pumpX = [-1.9, -.65, .6, 1.85]
  // Heavy painted channel skid with elastomer isolators and anchor plates.
  const framePaint = sceneMaterial({ color: 0x344454, roughness: .46, metalness: .5 }, opts.lowGpu)
  for (const z of [-1.15, 1.15]) pb.boxC(5.9, .14, .13, 0, .24, z, framePaint)
  for (let x = -2.65; x <= 2.66; x += .55) pb.boxC(.1, .14, 2.3, x, .24, 0, steel)
  pb.boxC(5.6, .035, 2.1, 0, .34, 0, M.grating)
  // Raised channel frame, end caps and adjustable vibration-isolating feet.
  for (const x of [-2.85, 2.85]) pb.boxC(.16, .2, 2.4, x, .25, 0, M.darkGray)
  for (const x of [-2.55, 2.55]) for (const z of [-1.02, 1.02]) { pb.cyl(.07, .12, x, .07, z, M.black, 12); pb.cyl(.035, .16, x, .17, z, M.steel, 10) }

  // 稳流补偿罐、压力表与真空抑制器
  const compensator = new THREE.Group(); compensator.name = '稳流补偿罐'
  const body = new THREE.Mesh(new THREE.CapsuleGeometry(.4, 1.12, 8, (opts.lowGpu ? 10 : 28)), steel); body.position.set(-2.65, 1.25, -.38); compensator.add(body)
  const tankBandA = new THREE.Mesh(new THREE.TorusGeometry(.405, .035, 8, (opts.lowGpu ? 10 : 28)), M.chrome); tankBandA.rotation.x = Math.PI / 2; tankBandA.position.set(-2.65, .76, -.38); compensator.add(tankBandA)
  const tankBandB = tankBandA.clone(); tankBandB.position.y = 1.76; compensator.add(tankBandB)
  for (const z of [-.7, -.06]) { const leg = new THREE.Mesh(new THREE.CylinderGeometry(.045, .06, .55, 12), steel); leg.position.set(-2.65, .45, z); compensator.add(leg) }
  const dial = new THREE.Mesh(new THREE.CylinderGeometry(.13, .13, .045, (opts.lowGpu ? 10 : 24)), M.white); dial.rotation.x = Math.PI / 2; dial.position.set(-2.65, 1.64, .045); compensator.add(dial)
  const needle = new THREE.Mesh(new THREE.BoxGeometry(.012, .1, .014), M.red); needle.position.set(-2.65, 1.65, .076); needle.rotation.z = -.5; compensator.add(needle)
  const gaugeDetail = new PartBuilder()
  gaugeDetail.cyl(.14, .028, -2.65, 1.64, .072, M.chrome, radialSegments, Math.PI / 2)
  gaugeDetail.cyl(.12, .008, -2.65, 1.64, .091, M.white, radialSegments, Math.PI / 2)
  for (let k = 0; k <= 10; k++) { const a = -.75 * Math.PI + k / 10 * Math.PI * 1.5; gaugeDetail.boxC(.009, k % 5 ? .018 : .031, .008, -2.65 + Math.sin(a) * .09, 1.64 + Math.cos(a) * .09, .1, M.graphite, 0, 0, -a) }
  gaugeDetail.cyl(.125, .008, -2.65, 1.64, .115, M.glassTint, radialSegments, Math.PI / 2)
  gaugeDetail.build(compensator); needle.position.z = .11
  dial.name = '硅油抗震压力表'
  const vacuum = new THREE.Mesh(new THREE.CylinderGeometry(.12, .08, .22, (opts.lowGpu ? 10 : 16)), steel); vacuum.position.set(-2.65, 2.24, -.38); compensator.add(vacuum)
  const vacuumDetails = new PartBuilder()
  vacuumDetails.cyl(.14, .03, -2.65, 2.365, -.38, M.steel, radialSegments)
  for (let k = 0; k < 6; k++) { const a = k * Math.PI / 3; vacuumDetails.boxC(.035, .06, .012, -2.65 + Math.sin(a) * .1, 2.27, -.38 + Math.cos(a) * .1, M.graphite, 0, a) }
  vacuumDetails.build(compensator)
  const sight = new THREE.Mesh(new THREE.CylinderGeometry(.07, .07, .48, (opts.lowGpu ? 10 : 16)), M.glassTint); sight.position.set(-2.65, 1.2, .035); compensator.add(sight)
  const sightMark = new THREE.Mesh(new THREE.BoxGeometry(.018, .3, .018), M.cyan); sightMark.position.set(-2.65, 1.2, .1); compensator.add(sightMark)
  root.add(compensator); equip.push({ key: 'compensator', category: '稳流补偿罐', object: compensator, label: '稳流补偿罐 / 真空抑制器' })
  for (let i = 0; i < 2; i++) {
    const x = -.95 + i * 1.25, tank = new THREE.Group(); tank.name = 'pressure-tank-' + (i + 1)
    const shell = new THREE.Mesh(new THREE.CapsuleGeometry(.26, .58, 8, (opts.lowGpu ? 10 : 20)), steel); shell.position.set(x, .91, -.91); tank.add(shell)
    const ring = new THREE.Mesh(new THREE.TorusGeometry(.24, .025, 8, (opts.lowGpu ? 10 : 24)), M.chrome); ring.rotation.x = Math.PI / 2; ring.position.set(x, .92, -.91); tank.add(ring)
    const pressureDetail = new PartBuilder()
    pressureDetail.cyl(.035, .18, x, 1.49, -.91, M.steel, 8)
    pressureDetail.cyl(.05, .04, x, 1.58, -.91, M.black, 8)
    pressureDetail.cyl(.045, .2, x, .31, -.91, M.stainless, radialSegments)
    for (const dx of [-.18, .18]) pressureDetail.boxC(.1, .13, .22, x + dx, .43, -.91, M.steel)
    pressureDetail.build(tank)
    root.add(tank); equip.push({ key: tank.name, category: '气压罐', object: tank, label: (i + 1) + '# 囊式缓冲罐' })
  }
  // 不锈钢进出水总管，朝前的狭长透明观察带显露管内流向箭头
  const pipes = new THREE.Group(); pipes.name = '进出水总管'
  const arrowMaterial = new THREE.MeshBasicMaterial({ color: P.lineWaterArrow }), arrowMesh = new THREE.InstancedMesh(new THREE.ConeGeometry(.07, .18, 3), arrowMaterial, 14), arrowDummy = new THREE.Object3D()
  const arrowRows = []
  for (const [y, z, radius] of [[.6, -.25, .13], [2.18, .3, .15]]) {
    const manifold = new THREE.Mesh(new THREE.CylinderGeometry(radius, radius, 4.9, (opts.lowGpu ? 10 : 24), 1, true, 0, Math.PI * 1.65), steel)
    manifold.rotation.z = Math.PI / 2; manifold.position.set(0, y, z); pipes.add(manifold)
    const liner = new THREE.Mesh(new THREE.CylinderGeometry(radius * .95, radius * .95, 4.9, (opts.lowGpu ? 10 : 20)), new THREE.MeshBasicMaterial({ color: P.effluent, transparent: true, opacity: .22, depthWrite: false }))
    liner.rotation.z = Math.PI / 2; liner.position.set(0, y, z); pipes.add(liner)
    arrowRows.push({ y, z })
  }
  for (let row = 0; row < arrowRows.length; row++) for (let k = 0; k < 7; k++) { const { y, z } = arrowRows[row]; arrowDummy.position.set(-2.1 + k * .7, y, z + .06); arrowDummy.rotation.set(0, 0, -Math.PI / 2); arrowDummy.updateMatrix(); arrowMesh.setMatrixAt(row * 7 + k, arrowDummy.matrix) }
  arrowMesh.instanceMatrix.needsUpdate = true; pipes.add(arrowMesh)
  // Network pressure transmitter, gauge and pipework bypass linking the headers.
  const transmitter = new THREE.Group(); transmitter.name = '压力变送器'
  const tp = new PartBuilder(); tp.cyl(.07, .34, 2.15, 2.38, .3, steel, 14); tp.cyl(.16, .08, 2.15, 2.58, .3, M.white, (opts.lowGpu ? 10 : 20)); tp.boxC(.12, .12, .12, 2.15, 2.72, .3, M.screen); tp.build(transmitter); root.add(transmitter)
  pipes.add(pipe([2.15, .8, -.25], [2.15, 2.18, .3], .045, steel))
  equip.push({ key: 'pressure-transmitter', category: '压力变送器', object: transmitter, label: '管网压力变送器' })
  root.add(pipes); equip.push({ key: 'manifold', category: '总管', object: pipes, label: '不锈钢进出水总管' })
  for (let i = 0; i < 4; i++) {
    const x = pumpX[i], pump = new THREE.Group(), b = new PartBuilder(); pump.name = 'pump-' + (i + 1)
    // Four rubber seats and wound spring isolators belong to their pump equipment.
    const springPoints = []
    for (let n = 0; n <= 48; n++) { const a = n / 48 * Math.PI * 8; springPoints.push(new THREE.Vector3(Math.cos(a) * .043, n / 48 * .13, Math.sin(a) * .043)) }
    const springGeometry = new THREE.TubeGeometry(new THREE.CatmullRomCurve3(springPoints), opts.lowGpu ? 24 : 48, .008, opts.lowGpu ? 4 : 6, false)
    for (const dx of [-.25, .25]) for (const dz of [-.26, .26]) {
      b.boxC(.15, .025, .15, x + dx, .35, .77 + dz, M.rubber)
      b.boxC(.15, .025, .15, x + dx, .51, .77 + dz, M.steel)
      b.add(springGeometry, M.chrome, x + dx, .365, .77 + dz)
      b.cyl(.012, .2, x + dx, .44, .77 + dz, M.darkGray, 6)
    }
    springGeometry.dispose()
    b.boxC(.7, .12, .78, x, .56, .77, M.steel)
    b.cyl(.25, .27, x, .66, .77, steel, (opts.lowGpu ? 10 : 24))
    b.cyl(.18, .7, x, 1.12, .77, steel, (opts.lowGpu ? 10 : 24))
    for (let k = 0; k < 5; k++) b.cyl(.2, .045, x, .87 + k * .12, .77, M.chrome, (opts.lowGpu ? 10 : 24))
    for (const dx of [-.17, .17]) for (const dz of [-.17, .17]) b.cyl(.018, .76, x + dx, 1.12, .77 + dz, M.chrome, 8)
    b.cyl(.23, .48, x, 1.8, .77, M.motorBlue, (opts.lowGpu ? 10 : 24)); b.cyl(.25, .1, x, 2.07, .77, M.chrome, (opts.lowGpu ? 10 : 24))
    const finCount = opts.lowGpu ? 12 : 24
    for (let k = 0; k < finCount; k++) {
      const a = k * Math.PI * 2 / finCount
      b.boxC(.018, .42, .075, x + Math.sin(a) * .24, 1.8, .77 + Math.cos(a) * .24, M.motorBlue, 0, a)
    }
    // Mechanical seal chamber, coupling guard windows and top fan grille.
    b.cyl(.19, .16, x, 1.52, .77, M.graphite, radialSegments)
    for (const dx of [-.15, .15]) b.boxC(.055, .24, .055, x + dx, 1.52, .77, steel)
    b.cyl(.245, .035, x, 2.15, .77, M.darkGray, radialSegments)
    for (let k = -3; k <= 3; k++) b.boxC(.34, .014, .014, x, 2.175, .77 + k * .045, M.chrome)
    b.boxC(.19, .17, .14, x + .25, 1.83, .77, M.motorBlue)
    b.boxC(.2, .09, .22, x, 2.23, .77, M.graphite); b.boxC(.14, .04, .14, x, 2.29, .77, M.steel)
    // Inlet Y-strainer, flange bolts and elastomer flexible connector.
    b.cyl(.115, .18, x, .6, -.02, M.rubber, radialSegments, Math.PI / 2)
    for (const z of [-.13, .09]) {
      b.cyl(.155, .035, x, .6, z, steel, radialSegments, Math.PI / 2)
      for (let k = 0; k < 6; k++) { const a = k * Math.PI / 3; b.cyl(.016, .055, x + Math.cos(a) * .13, .6 + Math.sin(a) * .13, z, M.chrome, 6, Math.PI / 2) }
    }
    b.cyl(.1, .19, x, .6, .24, steel, radialSegments, Math.PI / 2)
    b.cyl(.065, .22, x, .5, .29, M.stainless, radialSegments, Math.PI / 4)
    b.cyl(.085, .035, x, .42, .37, M.steel, radialSegments, Math.PI / 4)
    b.cyl(.065, .35, x + .175, 1.4, .77, steel, radialSegments, 0, 0, Math.PI / 2)
    b.cyl(.065, .78, x + .35, 1.79, .77, steel, radialSegments)
    b.cyl(.065, .35, x + .175, 2.18, .77, steel, radialSegments, 0, 0, Math.PI / 2)
    // 出口蝶阀、止回阀、压力传感器
    b.cyl(.13, .13, x, 2.18, .57, M.steel, (opts.lowGpu ? 10 : 16), Math.PI / 2)
    b.cyl(.1, .12, x, 2.18, .4, M.chrome, (opts.lowGpu ? 10 : 16), Math.PI / 2)
    b.boxC(.14, .12, .12, x, 2.37, .57, M.motorBlue)
    b.cyl(.025, .22, x + .2, 2.31, .35, M.steel, 10)
    b.boxC(.12, .1, .1, x + .2, 2.48, .35, M.motorBlue)
    // Grooved check valve body, electric butterfly actuator and flow direction marker.
    b.cyl(.19, .12, x, 2.18, .22, steel, (opts.lowGpu ? 10 : 20), Math.PI / 2)
    b.cyl(.065, .24, x, 2.18, .08, M.chrome, (opts.lowGpu ? 10 : 16), Math.PI / 2)
    b.boxC(.22, .19, .18, x, 2.34, .08, M.motorBlue)
    const direction = new THREE.Mesh(new THREE.ConeGeometry(.075, .22, 12), M.cyan); direction.rotation.z = -Math.PI / 2; direction.position.set(x, 2.18, -.08); pump.add(direction)
    b.build(pump)
    // 泵联轴器观察窗：可见转轴和六叶轮，只有运行泵旋转
    const shaft = new THREE.Group(); shaft.position.set(x, 1.5, .77); shaft.name = 'shaft-' + (i + 1)
    const wheel = new THREE.Mesh(bladeGeo(), sceneMaterial({ color: P.chrome, metalness: .8, roughness: .18, side: THREE.DoubleSide }, opts.lowGpu))
    wheel.rotation.x = -Math.PI / 2; shaft.add(wheel); pump.add(shaft)
    const light = new THREE.Mesh(new THREE.SphereGeometry(.065, 12, 8), opts.lowGpu ? new THREE.MeshLambertMaterial({ color: P.run, emissive: P.run }) : lampMat(P.run)); light.userData.materialMutable = true; light.position.set(x + .27, 2.05, .83); pump.add(light)
    pb.cyl(.065, 1.02, x, .6, .26, steel, (opts.lowGpu ? 10 : 16), Math.PI / 2); pb.cyl(.06, .47, x, 2.18, .535, steel, (opts.lowGpu ? 10 : 16), Math.PI / 2)
    root.add(pump); pumps.push({ pump, shaft, light, index: i }); equip.push({ key: pump.name, category: '水泵', object: pump, label: (i + 1) + '# 立式多级泵', index: i })
  }
  const cabinet = new THREE.Group(); cabinet.name = '变频控制柜'
  const cb = new PartBuilder()
  cb.boxC(.85, 2.15, .5, 2.78, 1.42, -.72, M.white); cb.boxC(.68, .08, .04, 2.78, 2.25, -.45, M.blue)
  cb.boxC(.62, .46, .045, 2.78, 1.88, -.44, M.graphite); cb.boxC(.55, .37, .025, 2.78, 1.9, -.405, M.screen)
  for (let k = 0; k < 3; k++) cb.boxC(.32, .025, .008, 2.78, 1.98 - k * .09, -.388, M.cyan)
  for (let j = 0; j < 3; j++) { cb.cyl(.04, .03, 2.58 + j * .2, 1.38, -.44, [M.green, M.yellow, M.red][j], 12, Math.PI / 2); cb.cyl(.055, .025, 2.58 + j * .2, 1.38, -.405, M.chrome, (opts.lowGpu ? 10 : 16), Math.PI / 2) }
  for (let j = 0; j < 5; j++) cb.boxC(.55, .035, .025, 2.78, .65 + j * .08, -.45, M.grating)
  cb.cyl(.1, .18, 2.78, 1.15, -.42, M.red, 18, Math.PI / 2); cb.boxC(.72, .08, .22, 2.78, 2.53, -.7, M.darkGray)
  // Floor plinth, folded door seam, keyed latch, emergency stop and bottom cable tray.
  cb.boxC(.9, .22, .56, 2.78, .22, -.72, M.darkGray)
  for (const x of [2.4, 3.16]) cb.boxC(.012, 1.95, .018, x, 1.42, -.457, M.steel)
  cb.boxC(.035, .26, .045, 3.08, 1.36, -.415, M.chrome)
  cb.cyl(.12, .02, 2.78, 1.15, -.30, M.yellow, 18, Math.PI / 2)
  cb.cyl(.085, .055, 2.78, 1.15, -.27, M.red, (opts.lowGpu ? 10 : 16), Math.PI / 2)
  cb.cyl(.025, .34, 2.78, 2.56, -.72, M.steel, 8)
  cb.boxC(1.8, .055, .25, 2.26, .13, -.75, M.steel)
  for (const z of [-.89, -.61]) cb.boxC(1.8, .12, .025, 2.26, .19, z, M.steel)
  for (let k = 0; k < 10; k++) cb.boxC(.018, .025, .26, 1.45 + k * .18, .23, -.75, M.chrome)
  const towerLights = [P.fault, P.yellow, P.run].map((color, i) => {
    const material = opts.lowGpu ? new THREE.MeshLambertMaterial({ color, emissive: color, emissiveIntensity: .2 }) : lampMat(color)
    const light = new THREE.Mesh(new THREE.CylinderGeometry(.065, .065, .1, radialSegments), material)
    light.position.set(2.78, 2.81 - i * .11, -.72); light.userData.materialMutable = true; cabinet.add(light); return light
  })
  const hmi = new THREE.Mesh(new THREE.PlaneGeometry(.49, .29), new THREE.MeshBasicMaterial({ map: textTexture('恒压变频  ·  数据待接入', { font: 'bold 24px sans-serif', color: '#7ee2ef', bg: '#102b3f' }) }))
  hmi.position.set(2.78, 1.9, -.389); hmi.name = '内嵌 HMI 发光触摸屏'; cabinet.add(hmi)
  cb.build(cabinet); root.add(cabinet); equip.push({ key: 'vfd-cabinet', category: '配电柜', object: cabinet, label: '分体变频控制柜' })
  equip.forEach(item => { if (item.object) item.object.userData.__equip = item; item.name = item.name || item.label || item.key })
  pb.build(root); root.userData.size = meta.size; root.userData.equip = equip; root.userData.labelAnchor = new THREE.Vector3(0, meta.size.h + 1, 0)
  let state = { pumpsRunning: null, pumpsTotal: null, pumpsFault: null, outP: null, ...opts.state }
  root.userData.updateState = next => { state = { ...state, ...next } }
  root.userData.animate = (t, dt = 1 / 60) => {
    const t29supfTotal = state.pumpsTotal == null ? null : THREE.MathUtils.clamp(Number(state.pumpsTotal), 0, 4)
    const t29supfFaults = state.pumpsFault == null || t29supfTotal == null ? null : THREE.MathUtils.clamp(Number(state.pumpsFault), 0, t29supfTotal)
    const t29supfRunning = state.pumpsRunning == null || t29supfTotal == null ? null : THREE.MathUtils.clamp(Number(state.pumpsRunning), 0, t29supfTotal - (t29supfFaults ?? 0))
    pumps.forEach(({ pump, shaft, light, index }) => {
      pump.visible = t29supfTotal == null || index < t29supfTotal
      const fault = t29supfFaults != null && index >= t29supfTotal - t29supfFaults && index < t29supfTotal
      const t29supfUnknown = t29supfTotal == null || t29supfRunning == null
      const active = state.outP != null && t29supfRunning != null && index < t29supfRunning && !fault
      pump.userData.status = fault ? 'fault' : t29supfUnknown ? 'missing' : active ? 'run' : 'idle'
      if (active) shaft.rotation.y += dt * 18
      light.material.color.setHex(fault ? (Math.sin(t * 7) > 0 ? P.fault : P.lampOff) : active ? P.run : t29supfUnknown ? P.offline : P.idle); light.material.emissive.copy(light.material.color)
    })
    const towerState = t29supfFaults > 0 ? 0 : t29supfTotal == null || t29supfRunning == null || state.outP == null ? -1 : t29supfRunning > 0 ? 2 : 1
    towerLights.forEach((light, i) => { light.material.emissiveIntensity = i === towerState ? 1.3 : .08 })
    arrowMesh.visible = state.outP != null && t29supfRunning != null && t29supfRunning > 0
    for (let row = 0; row < 2; row++) for (let k = 0; k < 7; k++) { const { y, z } = arrowRows[row]; arrowDummy.position.set(-2.2 + ((k * .7 + t * .9) % 4.4), y, z + .06); arrowDummy.rotation.set(0, 0, -Math.PI / 2); arrowDummy.updateMatrix(); arrowMesh.setMatrixAt(row * 7 + k, arrowDummy.matrix) }
    arrowMesh.instanceMatrix.needsUpdate = true
    needle.visible = state.outP != null; if (state.outP != null) needle.rotation.z = THREE.MathUtils.clamp(Number(state.outP), 0, 1) * -2.6 + 1.3
  }
  root.userData.animate(0, 0); return root
}
