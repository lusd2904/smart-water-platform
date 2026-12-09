// 除臭系统（化学洗涤 + 生物滤池组合工艺）：
// 收集风管 → 化学洗涤塔（玻璃钢塔体 + 循环水泵 + 碱液罐 + 塔顶检修平台）→ 玻璃钢风管 → 生物滤池底部布气室，
// 滤池上升穿过填料层（前半敞开可见填料与喷淋管，后半盖板集气）→ 离心风机（玻璃钢蜗壳）→ 15 m 排气筒（10 m 采样平台）。
// 风向 +X，操作面 +Z（走道 + 楼梯 + 控制柜 + H₂S 检测仪）。
import * as THREE from 'three'
import { M } from '../core/materials.js'
import { PartBuilder } from '../core/builder.js'
import { std, rng, pipe, pipeRun, valve, railLine, railArc, stairs, cabinet, statusDriver, blinkRed, plate, vTank, centrifugalPump, stripeTex } from './_kit.js'
import { C, P } from '../core/palette.js'

// 不锈钢（场景无环境贴图，高金属度会发黑，这里用低金属度浅灰）
const SS = std(P.stainless, 0.38, 0.35)
const FRPG = std(P.frpPale, 0.55, 0.05)     // 玻璃钢风管/风机/排气筒（浅灰绿）
const PE = std(P.pe, 0.62, 0.0)        // 碱液罐

// 填料贴图（树皮/火山岩混合填料）
function mediaMat() {
  const c = document.createElement('canvas'); c.width = c.height = 128; const g = c.getContext('2d')
  g.fillStyle = '#6e5638'; g.fillRect(0, 0, 128, 128)
  const r = rng(23)
  for (let i = 0; i < 420; i++) {
    const v = r(); g.fillStyle = v < 0.33 ? '#8a6c45' : v < 0.66 ? '#4f3d27' : '#7a7468'
    g.beginPath(); g.ellipse(r() * 128, r() * 128, 1.5 + r() * 3.5, 1 + r() * 2.5, r() * Math.PI, 0, Math.PI * 2); g.fill()
  }
  const t = new THREE.CanvasTexture(c); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.colorSpace = THREE.SRGBColorSpace; t.repeat.set(6, 4)
  return new THREE.MeshStandardMaterial({ map: t, roughness: 0.95, metalness: 0 })
}

export const meta = {
  type: 'deodor',
  name: '除臭系统',
  refs: [
    '污水厂常用“化学洗涤 + 生物滤池”组合除臭：预洗涤塔碱液喷淋去除高浓度 H₂S，生物滤池填料层（树皮/火山岩）微生物降解，顶部喷淋保湿',
    '外形参照玻璃钢洗涤塔（塔顶锥形出风口 + 爬梯平台）、玻璃钢离心风机（蜗壳 + 皮带/直联电机）、15 m 玻璃钢排气筒带采样平台',
    'GB 14554 恶臭污染物排放标准要求排气筒不低于 15 m，并设采样口与采样平台',
  ],
  size: { w: 21.1, d: 10.0, h: 15.0 },
}

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder(), equip = []
  const G = 0.2                                     // 地坪标高
  pb.box(20, G, 10, 0, 0, 0, M.concreteLight)

  // ── 生物滤池（混凝土池体 + 填料 + 后半集气盖板） ──
  const BX0 = -5, BX1 = 4, BZ0 = -3.6, BZ1 = 2.4, BH = 3.0, T = 0.3, TOPY = G + BH
  pb.box(BX1 - BX0, BH, T, (BX0 + BX1) / 2, G, BZ0 + T / 2, M.concrete)
  pb.box(BX1 - BX0, BH, T, (BX0 + BX1) / 2, G, BZ1 - T / 2, M.concrete)
  for (const x of [BX0 + T / 2, BX1 - T / 2]) pb.box(T, BH, BZ1 - BZ0 - 2 * T, x, G, (BZ0 + BZ1) / 2, M.concrete)
  const MY = G + 2.3
  pb.box(BX1 - BX0 - 2 * T, 0.6, BZ1 - BZ0 - 2 * T, (BX0 + BX1) / 2, MY - 0.6, (BZ0 + BZ1) / 2, mediaMat())
  const LZ1 = -0.6
  pb.box(BX1 - BX0 + 0.1, 0.12, LZ1 - BZ0 + 0.05, (BX0 + BX1) / 2, TOPY, (BZ0 + LZ1) / 2, FRPG)
  for (let x = BX0 + 1.5; x < BX1 - 0.5; x += 1.5) pb.box(0.08, 0.1, LZ1 - BZ0, x, TOPY + 0.12, (BZ0 + LZ1) / 2, M.midGray)
  pb.boxC(BX1 - BX0 + 0.1, 0.16, 0.08, (BX0 + BX1) / 2, TOPY + 0.08, LZ1, M.midGray)

  // 喷淋保湿管 + 喷头
  const SY = TOPY - 0.3, SZ = [-0.1, 1.4], NX = []
  for (let x = BX0 + 0.8; x < BX1 - 0.4; x += 0.8) NX.push(x)
  for (const z of SZ) {
    pipe(pb, [BX0 + 0.4, SY, z], [BX1 - 0.4, SY, z], 0.04, M.pipeBlue, 8)
    for (const x of NX) pb.cyl(0.035, 0.1, x, SY - 0.07, z, M.darkGray, 8)
  }
  pipe(pb, [BX0 + 0.4, SY, SZ[0]], [BX0 + 0.4, SY, SZ[1]], 0.04, M.pipeBlue, 8)
  pipeRun(pb, [[BX0 + 0.4, SY, 0.6], [BX0 - 0.3, SY, 0.6], [BX0 - 0.3, G + 0.3, 0.6]], 0.04, M.pipeBlue, 8)
  valve(pb, [BX0 - 0.3, G + 1.2, 0.6], 'y', 0.04, SS, M.red, { act: 'wheel' })

  // 前侧走道 + 栏杆 + 楼梯
  const WZ0 = BZ1, WZ1 = BZ1 + 1.0, WY = TOPY
  pb.box(BX1 - BX0, 0.06, WZ1 - WZ0, (BX0 + BX1) / 2, WY, (WZ0 + WZ1) / 2, M.grating)
  for (let x = BX0 + 0.5; x <= BX1; x += 2.2) pb.box(0.12, BH, 0.12, x, G, WZ1 - 0.08, M.midGray)
  const yd = WY + 0.06, n = Math.max(3, Math.ceil((yd - G) / 0.19)), run = n * 0.26
  stairs(pb, BX0 - run, (WZ0 + WZ1) / 2, yd, 0.9, { dir: 1, axis: 'x', y0: G })
  railLine(pb, BX0, WZ1, BX1, WZ1, yd); railLine(pb, BX1, WZ0, BX1, WZ1, yd)
  railLine(pb, BX0, BZ0, BX1, BZ0, yd, { toe: false })

  // ── 化学洗涤塔循环泵管、碱液罐 ──
  const CX = -7.5, CZ = -2, CR = 1.2
  vTank(pb, -9.2, -4.2, 0.55, 1.5, PE, { y0: G, top: 'dome', rings: 1, trim: SS })
  pipeRun(pb, [[-8.65, G + 0.5, -4.2], [-8.0, G + 0.5, -4.2], [-8.0, G + 0.5, -3.09]], 0.03, M.pipeGray, 8)
  valve(pb, [-8.0, G + 0.5, -3.7], 'z', 0.03, SS, M.red, { act: 'wheel' })
  pipeRun(pb, [[-7.6, G + 0.3, 0.1], [-7.2, G + 0.3, 0.1], [-7.2, G + 0.3, -0.84]], 0.06, M.pipeGray, 10)
  pipeRun(pb, [[-7.9, G + 0.7, 0.1], [-7.9, 5.6, 0.1], [-7.9, 5.6, -0.87]], 0.06, M.pipeGray, 10)
  valve(pb, [-7.9, 1.6, 0.1], 'y', 0.06, SS, M.motorBlue, { act: 'box' })

  // ── 风管（玻璃钢） ──
  const DR = 0.42
  pipeRun(pb, [[-10.6, 4.6, CZ], [-9.5, 4.6, CZ], [-9.5, 1.6, CZ], [CX - CR + 0.05, 1.6, CZ]], DR, FRPG, 18)             // 收集总管 → 洗涤塔
  pipeRun(pb, [[CX, 7.05, CZ], [CX, 7.8, CZ], [-5.45, 7.8, CZ], [-5.45, 1.0, CZ], [BX0 + 0.05, 1.0, CZ]], DR, FRPG, 18) // 洗涤塔 → 滤池布气室
  pipeRun(pb, [[3.0, TOPY + 0.1, -1.6], [3.0, 3.9, -1.6], [5.3, 3.9, -1.6], [5.3, 1.8, -1.6], [6.05, 1.8, -1.6]], DR, FRPG, 18) // 滤池 → 风机
  pipeRun(pb, [[6.6, 3.1, -2.25], [6.6, 5.0, -2.25], [6.6, 5.0, -3.4], [8.4, 5.0, -3.4]], 0.38, FRPG, 18)            // 风机 → 排气筒
  for (const [x, z, y] of [[-10.0, CZ, 4.6], [4.2, -1.6, 3.9]]) pb.box(0.16, y - DR - G, 0.16, x, G, z, M.midGray)  // 风管支架
  pb.box(0.9, 0.12, 0.3, -10.0, 4.6 - DR - 0.12, CZ, M.midGray)

  // ── 排气筒（15 m）+ 10 m 采样平台 + 爬梯 ──
  const KX = 8.9, KZ = -3.4, KR = 0.55, KY0 = G + 0.3, KH = 15 - KY0, PY = 10
  pb.box(1.6, 0.3, 1.6, KX, G, KZ, M.concrete)
  pb.cyl(KR, KH, KX, KY0 + KH / 2, KZ, FRPG, 24)
  pb.cyl(KR + 0.02, 0.6, KX, 15 - 0.6, KZ, M.red, 24)
  pb.add(new THREE.TorusGeometry(KR + 0.02, 0.04, 6, 24), SS, KX, 15, KZ, Math.PI / 2)
  pb.cyl(0.07, 0.3, KX - 0.15, PY + 1.2, KZ + KR + 0.1, SS, 10, Math.PI / 2)                                          // 采样口
  pb.add(new THREE.RingGeometry(KR + 0.05, KR + 1.0, 24), M.grating, KX, PY, KZ, -Math.PI / 2)
  pb.add(new THREE.RingGeometry(KR + 0.05, KR + 1.0, 24), M.midGray, KX, PY - 0.04, KZ, Math.PI / 2)
  railArc(pb, KR + 1.0, 0, Math.PI * 2, PY, { cx: KX, cz: KZ })
  for (let i = 0; i < 4; i++) { const a = Math.PI / 4 + i * Math.PI / 2; pipe(pb, [KX + Math.cos(a) * KR, PY - 1.0, KZ + Math.sin(a) * KR], [KX + Math.cos(a) * (KR + 0.95), PY - 0.04, KZ + Math.sin(a) * (KR + 0.95)], 0.04, M.midGray, 4) }
  { const lz = KZ + KR + 0.25, top = 14.6
    for (const o of [-0.2, 0.2]) pb.cyl(0.022, top - G, KX + o, (top + G) / 2, lz, M.midGray, 6)
    for (let y = G + 0.3; y < top; y += 0.3) pb.add(new THREE.CylinderGeometry(0.013, 0.013, 0.4, 4), M.midGray, KX, y, lz, 0, 0, Math.PI / 2)
    for (let y = 2.4; y < top; y += 0.9) pb.add(new THREE.TorusGeometry(0.38, 0.012, 4, 12, Math.PI), M.midGray, KX, y, lz + 0.05, Math.PI / 2, 0, Math.PI) }

  // ── 控制柜 + 铭牌 ──
  const lamps = cabinet(pb, group, -1.0, G, 4.2, { face: '+z', w: 1.0, h: 1.9, d: 0.45 })
  plate(group, '除臭系统', 1.0, TOPY - 0.42, BZ1 + 1.0 + 0.012, 2.4, 0.6, 0)   // 挂在走道外沿下方，位于立柱外侧，任何视角都不被遮挡
  pb.build(group)

  // ── 化学洗涤塔（塔体 + 锥顶 + 爬梯 + 塔顶环形平台，避开 +X 出风管） ──
  const tower = new THREE.Group(); tower.name = '化学洗涤塔'
  { const p = new PartBuilder()
    const yt = vTank(p, CX, CZ, CR, 6.5, M.frp, { y0: G, top: 'cone', rings: 3, trim: SS, ladder: Math.PI * 3 / 4 })
    p.add(new THREE.RingGeometry(CR, CR + 0.6, 28, 1, Math.PI / 3, Math.PI * 4 / 3), M.grating, CX, yt, CZ, -Math.PI / 2)
    railArc(p, CR + 0.6, Math.PI / 3, Math.PI * 5 / 3, yt, { cx: CX, cz: CZ })
    for (const y of [1.2, 3.4, 5.6]) p.cyl(0.18, 0.06, CX + CR * 0.7, y, CZ + CR * 0.72, SS, 12, Math.PI / 2, 0, 0)   // 检修人孔
    p.build(tower) }
  group.add(tower)

  // ── 循环水泵 ──
  const pump = new THREE.Group(); pump.name = '洗涤塔循环泵'
  { const p = new PartBuilder(); centrifugalPump(p, 0, 0, 0, { s: 1 }); p.build(pump) }
  pump.position.set(-8.2, G, 0.1); group.add(pump)
  equip.push({ key: 'scrub-pump-1', category: '水泵', object: pump, label: '洗涤塔循环泵' })

  // ── 离心风机（玻璃钢蜗壳，轴向 X，进风 -X，出风朝上） ──
  const fan = new THREE.Group(); fan.name = '除臭离心风机'
  const FX = 6.6, FY = 1.8, FZ = -1.6
  { const p = new PartBuilder()
    p.box(3.4, 0.3, 2.0, 7.3, G, FZ, M.concrete)
    p.cyl(1.0, 0.8, FX, FY, FZ, FRPG, 28, 0, 0, Math.PI / 2)                                                   // 蜗壳
    p.box(0.8, FY + 0.65 - (G + 0.3) - 0.9, 0.7, FX, FY + 0.15, FZ - 0.65, FRPG)                                // 出风口（切向朝上）
    p.box(0.8, 1.0, 0.7, FX, G + 0.3, FZ, M.midGray)                                                            // 机座
    p.cyl(DR, 0.3, FX - 0.5, FY, FZ, FRPG, 18, 0, 0, Math.PI / 2, DR + 0.15)                                    // 进风锥
    p.box(0.5, FY - 0.2 - (G + 0.3), 0.5, 7.25, G + 0.3, FZ, M.midGray)                                         // 轴承座
    p.cyl(0.08, 0.5, 7.3, FY, FZ, SS, 10, 0, 0, Math.PI / 2)
    p.cyl(0.38, 1.0, 8.2, FY, FZ, M.motorBlue, 20, 0, 0, Math.PI / 2)                                          // 电机
    p.cyl(0.39, 0.06, 8.72, FY, FZ, M.darkGray, 20, 0, 0, Math.PI / 2)
    p.box(0.9, FY - 0.38 - (G + 0.3), 0.6, 8.2, G + 0.3, FZ, M.midGray)
    p.build(fan) }
  const cplMat = new THREE.MeshStandardMaterial({ map: stripeTex(C.yellow, C.graphite, 6, true), roughness: 0.5, metalness: 0.1 })
  const coupling = new THREE.Mesh(new THREE.CylinderGeometry(0.22, 0.22, 0.24, 20), cplMat)
  coupling.rotation.z = Math.PI / 2; coupling.position.set(7.66, FY, FZ); fan.add(coupling)
  group.add(fan)
  equip.push({ key: 'fan-1', category: '风机', object: fan, label: '除臭离心风机' })

  // ── H₂S 在线检测仪（走道端立杆） ──
  const det = new THREE.Group(); det.name = 'H₂S 检测仪'
  { const p = new PartBuilder(), x = 4.8, z = 3.6
    p.cyl(0.04, 1.5, x, G + 0.75, z, M.midGray, 8)
    p.box(0.28, 0.36, 0.14, x, G + 1.35, z + 0.08, M.yellow)
    p.cyl(0.05, 0.12, x, G + 1.29, z + 0.08, M.darkGray, 10)
    p.build(det) }
  group.add(det)
  equip.push({ key: 'gas-1', category: '气体检测', object: det, label: 'H₂S 在线检测仪' })

  // ── 喷淋水滴（运行时下落） ──
  const N = 140, drops = new THREE.InstancedMesh(new THREE.SphereGeometry(0.03, 5, 4), new THREE.MeshStandardMaterial({ color: P.bubble, roughness: 0.2, transparent: true, opacity: 0.8, depthWrite: false }), N)
  drops.userData.noPick = true; drops.frustumCulled = false; drops.renderOrder = 3
  const rd = rng(9), D = [], m4 = new THREE.Matrix4(), Y0 = SY - 0.12, Y1 = MY + 0.02
  for (let i = 0; i < N; i++) D.push([NX[i % NX.length] + (rd() - 0.5) * 0.5, Y1 + rd() * (Y0 - Y1), SZ[(i / NX.length | 0) % 2] + (rd() - 0.5) * 0.5, 0.7 + rd() * 0.6])
  const writeDrops = () => { for (let i = 0; i < N; i++) { const d = D[i]; m4.makeTranslation(d[0], d[1], d[2]); drops.setMatrixAt(i, m4) } drops.instanceMatrix.needsUpdate = true }
  writeDrops(); group.add(drops)

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 15.8, 0)
  group.userData.equip = equip
  const drv = statusDriver(group, lamps, opts.status || 'run')
  group.userData.animate = (t, dt, status) => {
    drv.set(status); const st = drv.get(), on = st === 'run'
    drops.visible = on
    if (on) {
      coupling.rotation.x += dt * 12
      for (const d of D) { d[1] -= dt * 1.2 * d[3]; if (d[1] < Y1) d[1] = Y0 }
      writeDrops()
    }
    if (st === 'fault') blinkRed(lamps, t)
  }
  return group
}
