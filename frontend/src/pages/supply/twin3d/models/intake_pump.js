// 米制模型：底面 y=0，原水从 -X 流向 +X，+Z 为操作面。
import * as THREE from 'three'
import { P, C } from '../../../wwtp/twin3d/core/palette.js'
import { M, lampMat, statusColor } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../../../wwtp/twin3d/core/builder.js'
import { signalTower, applyLamps, statusRing, setRingStatus, vents, handle } from '../../../wwtp/twin3d/core/common.js'

export const meta = {
  type: 'intake_pump', name: '取水泵房', size: { w: 22, d: 14, h: 8 },
  refs: ['本地建模参考：wwtp/twin3d/models/aao_tank.js、high_eff_sed.js', '构造示意：细格栅前池、立式长轴离心泵、电动闸阀、单梁桥式起重机'],
}

function pipe(pb, points, radius, mat) {
  for (let i = 1; i < points.length; i++) {
    const a = new THREE.Vector3(...points[i - 1]), b = new THREE.Vector3(...points[i])
    const v = b.clone().sub(a), length = v.length()
    if (length < 0.001) continue
    const e = new THREE.Euler().setFromQuaternion(new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 1, 0), v.normalize()))
    const mid = a.add(b).multiplyScalar(0.5)
    pb.add(new THREE.CylinderGeometry(radius, radius, length, 16), mat, mid.x, mid.y, mid.z, e.x, e.y, e.z)
    if (i < points.length - 1) pb.add(new THREE.SphereGeometry(radius, 12, 8), mat, ...points[i])
  }
}
function rail(pb, a, b, y) {
  for (const h of [0.5, 1.0]) pipe(pb, [[...a.slice(0, 1), y + h, a[1]], [b[0], y + h, b[1]]], 0.025, M.railing)
  const n = Math.ceil(Math.hypot(b[0] - a[0], b[1] - a[1]) / 1.5)
  for (let i = 0; i <= n; i++) pb.cyl(0.025, 1, a[0] + (b[0] - a[0]) * i / n, y + 0.5, a[1] + (b[1] - a[1]) * i / n, M.railing, 8)
}
function waterTexture() {
  const canvas = document.createElement('canvas'); canvas.width = canvas.height = 256
  const g = canvas.getContext('2d'); g.fillStyle = C.influent; g.fillRect(0, 0, 256, 256)
  g.strokeStyle = C.influentTint; g.globalAlpha = 0.25; g.lineWidth = 1.5
  for (let i = 0; i < 85; i++) { const x = (i * 61) % 256, y = (i * 37) % 256; g.beginPath(); g.moveTo(x, y); g.quadraticCurveTo(x + 7, y - 3, x + 17, y); g.stroke() }
  const t = new THREE.CanvasTexture(canvas); t.colorSpace = THREE.SRGBColorSpace; t.wrapS = t.wrapT = THREE.RepeatWrapping; t.repeat.set(2, 3); return t
}
function controlTexture() {
  const t = textTexture('取水泵组  PLC', { w: 512, h: 384, bg: C.labelBg, color: C.labelText, font: 'bold 30px sans-serif' })
  const g = t.image.getContext('2d'); g.fillStyle = C.labelBg; g.fillRect(0, 0, 512, 384)
  g.fillStyle = C.labelText; g.font = 'bold 30px sans-serif'; g.fillText('取水泵组  PLC', 256, 37)
  for (let i = 0; i < 3; i++) {
    const x = 86 + i * 170; g.strokeStyle = C.lineWater; g.lineWidth = 5; g.beginPath(); g.moveTo(x, 180); g.lineTo(x, 240); g.lineTo(256, 240); g.stroke()
    g.fillStyle = C.blue; g.fillRect(x - 29, 108, 58, 65); g.fillStyle = C.labelGlow; g.fillText((i + 1) + '#', x, 94)
  }
  g.font = '22px sans-serif'; g.fillStyle = C.labelText; g.fillText('进水  →  取水泵  →  配水母管', 256, 327)
  t.needsUpdate = true; return t
}

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder(), equip = [], pumps = []
  const lowGpu = Boolean(opts.lowGpu || opts.engine?.lowGpu || opts.lowEnd), detail = !lowGpu
  const steelBlue = M.steel.clone(); steelBlue.color.setHex(P.steelBlue)
  const deck = 2.85, waterY = 1.75
  pb.box(22, 0.35, 14, 0, 0, 0, M.concreteDark)
  // 半地下湿井：泵房地坪抬至井顶，井底仍以模型 y=0 为基准。
  pb.box(10.7, 0.22, 12, -5.25, 0.35, 0, M.concrete)
  for (const z of [-5.85, 5.85]) pb.box(10.7, 2.35, 0.35, -5.25, 0.55, z, M.concrete)
  pb.box(0.35, 2.35, 11.7, -10.45, 0.55, 0, M.concrete)
  for (const z of [-1.95, 1.95]) pb.box(5.0, 2.0, 0.18, -7.85, 0.55, z, M.concrete)
  // Stainless access grating and guard rails protect the open wet-well bays.
  for (const z of [-5.25, 5.25]) {
    pb.boxC(10.2, 0.1, 1.05, -5.3, 2.52, z, M.grating)
    rail(pb, [-10.15, z - 0.45], [-0.5, z - 0.45], 2.57)
    rail(pb, [-10.15, z + 0.45], [-0.5, z + 0.45], 2.57)
  }
  // 倾斜细格栅、各渠检修桥和栅渣提升箱。
  for (const z of [-3.9, 0, 3.9]) {
    for (const dz of [-1.55, 1.55]) pipe(pb, [[-8.9, 0.65, z + dz], [-7.9, 3.15, z + dz]], 0.065, M.steel)
    for (let k = 0; k < (detail ? 25 : 13); k++) pipe(pb, [[-8.9, 0.65, z - 1.5 + k * 3 / (detail ? 24 : 12)], [-7.9, 3.15, z - 1.5 + k * 3 / (detail ? 24 : 12)]], detail ? 0.016 : 0.024, M.chrome)
    pb.box(0.8, 0.45, 2.9, -7.85, 3.05, z, steelBlue)
    pb.cyl(0.13, 0.45, -7.85, 3.66, z, M.motorBlue, 16, Math.PI / 2)
  }
  pb.box(0.9, 0.12, 11.7, -7.1, deck, 0, M.grating)
  rail(pb, [-7.55, -5.7], [-7.55, 5.7], deck + 0.12)
  // 立式泵井盖板与操作层；泵轴穿过独立基础盖板进入湿井。
  pb.box(13.9, 0.22, 2.0, 3.65, deck, 5.7, M.concreteLight)
  pb.box(13.9, 0.22, 2.0, 3.65, deck, -5.7, M.concreteLight)
  pb.box(3.0, 0.22, 11.4, 9.1, deck, 0, M.concreteLight)
  for (const z of [-3.5, 0, 3.5]) pb.box(3.1, 0.3, 2.3, -1.8, deck, z, M.concreteLight)
  // 重型门架、墙裙、连续工业采光窗（单独 shell 网格）。
  for (const z of [-6.0, 6.0]) {
    pb.box(14, 0.9, 0.22, 3.6, deck + 0.22, z, M.wallPanel)
    for (const x of [-3.3, 0.1, 3.5, 6.9, 10.3]) pb.box(0.22, 4.4, 0.24, x, deck + 0.22, z, steelBlue)
    for (const y of [4.2, 5.8, 7.1]) pb.boxC(13.8, 0.07, 0.11, 3.5, y, z, steelBlue)
    // Tight standing seams make the insulated metal cladding read at facility scale.
    if (detail) for (let x = -3.15; x <= 10.2; x += 0.42) pb.boxC(0.035, 2.55, 0.045, x, 4.05, z + Math.sign(z) * 0.035, steelBlue)
    // High-side clerestory glazing sits above the insulated wall panels.
    for (let x = -2.9; x <= 9.4; x += 1.55) {
      pb.boxC(1.34, 0.66, 0.035, x, 6.4, z + Math.sign(z) * 0.045, M.glass)
    if (detail) for (const dx of [-0.7, 0.7]) pb.boxC(0.045, 0.78, 0.08, x + dx, 6.4, z + Math.sign(z) * 0.08, steelBlue)
    }
    for (const y of [6.02, 6.78]) pb.boxC(13.5, 0.055, 0.08, 3.4, y, z + Math.sign(z) * 0.08, steelBlue)
  }
  // Weather canopy and a clearly marked personnel door on the operating side.
  pb.boxC(2.7, 0.16, 1.2, 8.7, 4.0, 6.85, steelBlue, -0.08)
  pb.boxC(1.15, 2.25, 0.12, 8.7, 3.45, 6.08, M.darkGray)
  pb.boxC(1.02, 2.12, 0.04, 8.7, 3.45, 6.16, M.wallPanel)
  handle(pb, 9.08, 3.4, 6.2, 0.18)
  const shellPB = new PartBuilder(), glass = M.glass.clone(); glass.opacity = 0.2
  for (const z of [-5.99, 5.99]) shellPB.box(13.5, 2.65, 0.025, 3.5, 4.1, z, glass)
  for (const m of shellPB.build(group)) { m.name = '半透明工业窗墙'; m.userData.shell = true }
  // 可去顶的空间网架、檩条与分片屋面全部挂 roof 标记。
  const roofPB = new PartBuilder()
  for (let x = -3.4; x <= 10.3; x += 2.74) {
    pipe(roofPB, [[x, 7.15, -6.2], [x, 7.85, 0], [x, 7.15, 6.2]], 0.065, steelBlue)
    pipe(roofPB, [[x, 7.12, -6.2], [x, 7.12, 6.2]], 0.055, steelBlue)
    for (const z of [-4, -2, 0, 2, 4]) pipe(roofPB, [[x, 7.12, z - 1], [x, 7.85 - Math.abs(z) * 0.11, z + 1]], 0.025, steelBlue)
  }
  for (const z of [-6, -3, 0, 3, 6]) roofPB.boxC(14.1, 0.09, 0.09, 3.45, 7.83 - Math.abs(z) * 0.11, z, steelBlue)
  for (const s of [-1, 1]) roofPB.boxC(14.2, 0.04, 6.28, 3.5, 7.51, s * 3.1, M.roof, -s * 0.11)
  // Roof exhaust fans and raised curbs are part of the removable roof assembly.
  for (const x of (detail ? [-1.7, 4.8, 9.0] : [4.8])) {
    roofPB.boxC(1.45, 0.18, 1.25, x, 7.47, 0, steelBlue)
    roofPB.cyl(0.42, 0.38, x, 7.78, 0, M.darkGray, 20)
    roofPB.cyl(0.34, 0.08, x, 7.99, 0, M.chrome, 20)
    for (let k = 0; k < (detail ? 6 : 3); k++) { const a = k * Math.PI / (detail ? 3 : 1.5); roofPB.boxC(0.07, 0.035, 0.58, x + Math.cos(a) * 0.13, 8.04, Math.sin(a) * 0.13, M.steel, 0, -a) }
    roofPB.boxC(1.65, 0.08, 1.45, x, 8.1, 0, M.roof)
  }
  for (const m of roofPB.build(group)) m.userData.roof = true
  // 高架双轨、横跨泵列的黄色桥梁、吊车和真实开放吊钩。
  for (const z of [-5.45, 5.45]) { pb.boxC(13.4, 0.26, 0.22, 3.5, 6.45, z, steelBlue); pb.boxC(13.4, 0.07, 0.1, 3.5, 6.62, z, M.chrome) }
  const crane = new THREE.Group(); crane.name = lowGpu ? '电动葫芦桥式检修行车' : '电动双梁桥式起重机'
  const cp = new PartBuilder(); cp.boxC(0.42, 0.4, 11.4, -1.8, 6.85, 0, M.yellow)
  for (const z of [-5.45, 5.45]) { cp.boxC(1.1, 0.2, 0.45, -1.8, 6.72, z, steelBlue); cp.cyl(0.12, 0.35, -1.8, 6.65, z, M.chrome, 16, Math.PI / 2) }
  cp.boxC(0.75, 0.28, 0.8, -1.8, 7.12, 0, M.motorBlue)
  for (const x of [-1.87, -1.73]) pipe(cp, [[x, 6.7, 0], [x, 5.75, 0]], 0.012, M.chrome)
  cp.add(new THREE.TorusGeometry(0.14, 0.035, 8, 20, Math.PI * 1.65), M.chrome, -1.8, 5.55, 0)
  cp.build(crane); group.add(crane)
  equip.push({ key: 'intake-crane', category: '起重设备', name: crane.name, object: crane })
  // The overhead service beam carries a compact electric trolley and cable festoon.
  const hoist = new THREE.Group(); hoist.name = '电动葫芦与检修吊梁'
  const hp = new PartBuilder()
  hp.boxC(0.92, 0.35, 0.72, -1.8, 6.98, 0, M.motorBlue)
  for (const z of [-0.28, 0.28]) hp.cyl(0.13, 0.16, -1.8, 6.79, z, M.rubber, 12, Math.PI / 2)
  hp.cyl(0.18, 0.3, -1.8, 6.68, 0, M.darkGray, 16)
  pipe(hp, [[-1.8, 6.55, 0], [-1.8, 5.8, 0]], 0.018, M.chrome)
  hp.build(hoist); crane.add(hoist)
  // 共用出水母管沿泵列汇集，再折向 +X 配水端。
  pipe(pb, [[4.7, 4.0, -4.1], [4.7, 4.0, 4.1], [10.5, 4.0, 4.1]], 0.31, M.pipeBlue)
  for (const z of [-3.5, 0, 3.5]) {
    const i = pumps.length, pump = new THREE.Group(); pump.position.set(-1.8, 0, z); pump.name = (i + 1) + '#立式长轴取水泵'
    const pp = new PartBuilder()
    pp.box(1.65, 0.22, 1.65, 0, 3.15, 0, M.darkGray)
    // Twin channels and anchor plates make the vertical-pump stool legible.
    for (const x of [-0.57, 0.57]) { pp.boxC(0.14, 0.52, 0.18, x, 3.48, 0, M.steel); pp.boxC(0.3, 0.08, 0.34, x, 3.18, 0, M.chrome) }
    pp.cyl(0.44, 0.28, 0, 3.52, 0, M.motorBlue, 24)
    pp.cyl(0.1, 3.25, 0, 2.42, 0, M.chrome, 16)
    pp.cyl(0.34, 0.48, 0, 1.05, 0, M.motorBlue, 24)
    pp.add(new THREE.CylinderGeometry(0.25, 0.48, 0.32, 24), M.chrome, 0, 0.65, 0)
    for (const y of [1.6, 2.7, 3.6]) pp.cyl(0.18, 0.1, 0, y, 0, M.darkGray, 16)
    pp.cyl(0.43, 0.95, 0, 4.95, 0, M.motorBlue, 24)
    pp.cyl(0.47, 0.12, 0, 5.47, 0, M.darkGray, 24)
    pp.box(0.38, 0.25, 0.3, 0.5, 4.8, 0, M.motorBlue)
    for (let k = 0; k < (detail ? 16 : 8); k++) { const a = k * Math.PI / (detail ? 8 : 4); pp.boxC(0.035, 0.74, 0.06, Math.cos(a) * 0.43, 4.95, Math.sin(a) * 0.43, M.motorBlue, 0, -a, 0) }
    // 联轴器护罩、橡胶软接头、微阻缓闭止回阀及出水电动蝶阀执行机构。
    pp.cyl(0.25, 0.22, 0, 4.23, 0, M.yellow, detail ? 20 : 10)
    pp.cyl(0.28, 0.24, 2.32, 4, 0, M.rubber, detail ? 20 : 10, 0, 0, Math.PI / 2)
    pipe(pp, [[0, 3.9, 0], [0.55, 4.0, 0], [6.5, 4.0, 0]], 0.2, M.pipeBlue)
    // 止回阀阀盖和双法兰、电动闸阀执行器。
    for (const x of [1.3, 1.85, 3.0, 3.45, 6.2]) pp.cyl(0.29, 0.09, x, 4.0, 0, M.chrome, 20, 0, 0, Math.PI / 2)
    pp.cyl(0.27, 0.38, 1.57, 4.0, 0, M.pipeBlue, 20, 0, 0, Math.PI / 2)
    pp.box(0.38, 0.18, 0.34, 1.57, 4.18, 0, M.chrome)
    pp.cyl(0.25, 0.35, 3.23, 4, 0, M.pipeBlue, 20, 0, 0, Math.PI / 2)
    pp.cyl(0.045, 0.5, 3.23, 4.4, 0, M.chrome, 10)
    pp.box(0.4, 0.28, 0.32, 3.23, 4.64, 0, M.motorBlue)
    for (const x of [1.1, 4.8]) { pp.box(0.36, 0.62, 0.36, x, 3.12, 0, M.darkGray); pp.box(0.55, 0.07, 0.55, x, 3.08, 0, M.chrome) }
    pp.build(pump)
    const rotor = new THREE.Group(), rp = new PartBuilder()
    for (const y of [4.25, 5.56]) { rp.cyl(0.22, 0.11, 0, y, 0, M.chrome, 16); rp.boxC(0.65, 0.04, 0.08, 0, y + 0.07, 0, M.chrome); rp.boxC(0.08, 0.04, 0.65, 0, y + 0.07, 0, M.chrome) }
    rp.build(rotor); pump.add(rotor)
    const lamp = new THREE.Mesh(new THREE.SphereGeometry(0.07, 12, 8), lampMat(P.run)); lamp.position.set(0.5, 5.18, 0.18); pump.add(lamp)
    group.add(pump); pumps.push({ rotor, lamp, status: '' })
    equip.push({ key: 'intake-pump-' + (i + 1), category: '水泵', name: pump.name, object: pump })
  }
  // +Z 配电控制柜及原水井检修楼梯。
  pb.add(roundedBoxGeo(1.8, 2.2, 0.65, 0.07), M.wallPanel, 8.9, 4.18, 5.55)
  vents(pb, 8.9, 3.35, 5.89, 1.4, 0.3, 7); handle(pb, 9.58, 4.2, 5.9, 0.22)
  const panel = new THREE.Mesh(new THREE.PlaneGeometry(1.34, 1), new THREE.MeshBasicMaterial({ map: controlTexture() })); panel.position.set(8.9, 4.58, 5.89); group.add(panel)
  const lamps = signalTower(group, 9.55, 5.3, 5.55, 0.28)
  equip.push({ key: 'intake-plc', category: '控制柜', name: '取水泵房配电控制柜', object: panel })
  for (let i = 0; i < 15; i++) pb.box(0.25, 0.045, 0.9, -5.7 + i * 0.24, (i + 1) * 3.07 / 15, 6.25, M.grating)
  pipe(pb, [[-5.8, 1.25, 6.7], [-2.1, 4.1, 6.7]], 0.025, M.railing)
  const waterMat = M.waterMixed.clone(); waterMat.color.setHex(P.white); waterMat.map = waterTexture(); waterMat.depthWrite = false
  const water = new THREE.Mesh(new THREE.PlaneGeometry(9.9, 11.2), waterMat); water.rotation.x = -Math.PI / 2; water.position.set(-5.3, waterY, 0); water.renderOrder = 1; group.add(water)
  // Exposed river forebay, sloped riprap bank and three screened intake mouths.
  pb.box(6.8, 0.18, 12.4, -14.0, 1.58, 0, M.concreteDark)
  for (let i = 0; i < 13; i++) {
    const x = -18.3 + i * 0.34
    pb.boxC(0.5, 0.16, 12.0, x, 0.62 + (x + 18.3) * 0.22, 0, i % 2 ? M.concrete : M.concreteLight, 0, 0, -0.22)
  }
  for (const z of [-3.9, 0, 3.9]) {
    pb.box(0.32, 1.55, 2.6, -17.0, 2.18, z, M.darkGray)
    for (let k = 0; k < 17; k++) pb.boxC(0.055, 1.38, 0.045, -16.78, 2.18, z - 1.17 + k * 0.146, M.chrome)
    for (const zz of [-1.25, 1.25]) pb.box(0.12, 1.75, 0.12, -16.75, 2.15, z + zz, M.steel)
  }
  const riverMat = M.waterMixed.clone(); riverMat.color.setHex(P.white); riverMat.map = waterTexture(); riverMat.depthWrite = false
  const river = new THREE.Mesh(new THREE.PlaneGeometry(7.1, 12.2), riverMat); river.rotation.x = -Math.PI / 2; river.position.set(-14.15, 1.82, 0); river.renderOrder = 1; group.add(river)
  const suctionArrows = new THREE.Group(); suctionArrows.name = '取水口吸入流线'
  const flowCount = detail ? 9 : 3, flowGeo = new THREE.SphereGeometry(0.075, detail ? 8 : 5, detail ? 6 : 4)
  const flowMat = new THREE.MeshBasicMaterial({ color: P.bubbleGlow, transparent: true, opacity: 0.82 })
  const flowBeads = new THREE.InstancedMesh(flowGeo, flowMat, flowCount), flowDummy = new THREE.Object3D(), flowStates = []
  flowBeads.name = '取水口吸入流线颗粒'; suctionArrows.add(flowBeads)
  for (let i = 0; i < flowCount; i++) flowStates.push({ z: [-3.9, 0, 3.9][Math.floor(i / (detail ? 3 : 1))], phase: (i % (detail ? 3 : 1)) / (detail ? 3 : 1) })
  group.add(suctionArrows)
  // Vacuum priming vessels are visible beside the discharge manifold.
  for (const z of [-2.1, 2.1]) {
    pb.cyl(0.28, 1.35, 5.9, 5.25, z, M.chrome, 18)
    pb.cyl(0.31, 0.12, 5.9, 4.58, z, M.darkGray, 18); pb.cyl(0.31, 0.12, 5.9, 5.92, z, M.darkGray, 18)
    pipe(pb, [[5.9, 4.6, z], [6.5, 4.0, z], [6.5, 4.0, 4.1]], 0.065, M.pipeBlue)
  }
  const ring = statusRing(21.3, 13.3); group.add(ring)
  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, meta.size.h + 1.0, 0)
  group.userData.equip = equip
  let current = opts.status || 'missing', towerStatus = '', pumpStates = ['idle', 'idle', 'idle'], turbidity = opts.turbidity == null || !Number.isFinite(Number(opts.turbidity)) ? null : Math.max(0, Number(opts.turbidity)), stormIntensity = 0
  const setTurbidity = ntu => { if (ntu != null && Number.isFinite(Number(ntu))) turbidity = THREE.MathUtils.clamp(Number(ntu), 0, 3000) }
  group.userData.setTurbidity = setTurbidity
  const updateState = (state = {}) => {
    const s = typeof state === 'string' ? { status: state } : state || {}
    if (s.status) current = s.status
    if (s.turbidity != null) setTurbidity(s.turbidity)
    if (s.stormIntensity != null) stormIntensity = THREE.MathUtils.clamp(Number(s.stormIntensity) || 0, 0, 1)
    if (s.pumps) pumpStates = pumps.map((_, i) => { const value = s.pumps['intake-pump-' + (i + 1)] ?? s.pumps[i]; return value === false ? 'idle' : typeof value === 'string' ? value : value?.status || 'run' })
    if (towerStatus !== current) { applyLamps(lamps, current); setRingStatus(ring, current); towerStatus = current }
    pumps.forEach((p, i) => {
      const st = current === 'run' ? pumpStates[i] : current
      if (p.status === st) return
      const color = st === 'run' ? statusColor.run : st === 'fault' ? statusColor.fault : P.lampOff
      p.lamp.material.color.setHex(color); p.lamp.material.emissive.setHex(color); p.lamp.material.emissiveIntensity = st === 'run' || st === 'fault' ? 0.9 : 0
      p.status = st
    })
  }
  group.userData.updateState = updateState
  group.userData.animate = (t, dt, status, stormIntensity = 0) => {
    updateState(typeof status === 'object' ? { ...status, stormIntensity: status.stormIntensity ?? stormIntensity } : { status, stormIntensity })
    for (const p of pumps) if (p.status === 'run') p.rotor.rotation.y += Math.max(0, dt || 0) * 12
    if (current === 'run') waterMat.map.offset.x = -(t * 0.025) % 1
    water.position.y = waterY + Math.sin(t * 1.3) * 0.015
    const dirty = THREE.MathUtils.clamp((turbidity == null ? 0 : (turbidity - 5) / 180) + stormIntensity * 0.72, 0, 1)
    const raw = new THREE.Color(P.influent).lerp(new THREE.Color('#a87832'), dirty)
    waterMat.color.copy(raw); riverMat.color.copy(raw)
    waterMat.opacity = 0.78 + dirty * 0.14; riverMat.opacity = 0.73 + dirty * 0.2
    if (current === 'run') riverMat.map.offset.x = -(t * (0.04 + stormIntensity * 0.11)) % 1
    flowStates.forEach((flow, i) => {
      const phase = (t * (0.22 + stormIntensity * 0.3) + flow.phase) % 1
      flowDummy.position.set(-17.4 + phase * 4.5, 1.95 + Math.sin(t * 3 + i) * 0.07, flow.z)
      flowDummy.updateMatrix(); flowBeads.setMatrixAt(i, flowDummy.matrix)
    })
    flowBeads.instanceMatrix.needsUpdate = true; flowBeads.visible = current === 'run'
  }
  updateState(opts)
  return group
}
