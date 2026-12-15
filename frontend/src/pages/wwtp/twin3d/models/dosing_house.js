// 加药间：剖开的轻钢厂房（后墙/左墙全高，前墙/右墙剖到 1.2 m），
// 后部防腐围堰内 PAC 溶药罐（顶装减速搅拌机）+ PAC 储罐 + 2 台碳源（乙酸钠）储罐，
// 前部隔膜计量泵撬 PAC 2 台 + 碳源 2 台（各 1 用 1 备），吸药总管 → 计量泵 → 脉冲阻尼器 → 出药管沿屋架引出右墙，
// 碳源卸料管、现场控制柜、MCC 柜、洗眼器。管道色标：PAC 黄、碳源绿。
import * as THREE from 'three'
import { M } from '../core/materials.js'
import { PartBuilder } from '../core/builder.js'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import { std, pipe, pipeRun, flange, valve, cabinet, statusDriver, blinkRed, waterMat, plate, shed } from './_kit.js'
import { C, P } from '../core/palette.js'

// 不锈钢（场景无环境贴图，高金属度会发黑，这里用低金属度浅灰）
const SS = std(P.stainless, 0.38, 0.35)
const PE = std(P.pe, 0.62, 0.0)                                   // PE 储罐（米白）
const PE_IN = std(P.pe, 0.62, 0.0, { side: THREE.DoubleSide, shadowSide: THREE.BackSide })    // 敞口溶药罐（内壁可见）
const FRP = std(P.blueLight, 0.5, 0.05)                                  // 玻璃钢碳源罐
const EPOXY = std(P.epoxy, 0.7, 0.0)                                 // 围堰环氧地坪

export const meta = {
  type: 'dosing_house',
  name: '加药间',
  refs: [
    '污水厂加药间常见布置：PAC（聚合氯化铝）溶药罐 + 储罐、碳源（乙酸钠）储罐置于防腐围堰内，前部隔膜计量泵撬 1 用 1 备',
    '外形参照 PE 立式储罐（5–10 m³）、顶装减速搅拌机、ProMinent / 米顿罗隔膜计量泵（立式电机 + 减速箱 + 泵头）',
    '药剂管按介质色标：PAC 黄色、碳源绿色，出药管设脉冲阻尼器，沿屋架引至生化池投加点',
  ],
  size: { w: 17.3, d: 10.4, h: 6.6 },
}

export function build(opts = {}) {
  const detail = !opts.lowGpu
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder(), equip = []
  const W = 16, D = 10, HH = 6, X = W / 2, Z = D / 2
  const yf = shed(pb, W, D, HH, { cut: 1.2, roofFrac: 0.4, col: M.midGray, parent: group })
  const BEAM = yf + HH - 0.32

  // ── 围堰（环氧地坪 + 挡墙） ──
  const TZ = -2.8, BZ0 = -Z + 0.2, BZ1 = -0.9, BX0 = -X + 0.2, BX1 = 7.4
  pb.box(BX1 - BX0, 0.02, BZ1 - BZ0, (BX0 + BX1) / 2, yf, (BZ0 + BZ1) / 2, EPOXY)
  pb.box(BX1 - BX0, 0.35, 0.15, (BX0 + BX1) / 2, yf, BZ1 - 0.075, M.concrete)
  pb.box(0.15, 0.35, BZ1 - BZ0, BX1 - 0.075, yf, (BZ0 + BZ1) / 2, M.concrete)

  // ── 储罐位置 ──
  const XM = 4.4, XP = -3.5, XC1 = -0.6, XC2 = 2.3, TR = 1.1, MR = 1.0, MH = 2.6, MY0 = yf + 0.2
  pb.cyl(MR + 0.12, 0.2, XM, yf + 0.1, TZ, M.concreteLight, 28)

  // ── 计量泵撬 ──
  const PZ = 1.8, ZH = 1.2, PY = yf + 0.15, YS = 1.0
  pb.box(7.0, 0.15, 1.2, -2.4, yf, PZ, M.concrete)
  for (const s of [-1, 1]) pb.box(7.4, 0.01, 0.06, -2.4, yf, PZ + s * 0.8, M.floorLine)
  for (const x of [-6.1, 1.3]) pb.box(0.06, 0.01, 1.6, x, yf, PZ, M.floorLine)
  const PUMPS = [
    { x: -5.4, key: 'pump-pac-1', label: 'PAC 计量泵 1#', mat: M.pipeYellow },
    { x: -3.9, key: 'pump-pac-2', label: 'PAC 计量泵 2#（备）', mat: M.pipeYellow },
    { x: -0.9, key: 'pump-c-1', label: '碳源计量泵 1#', mat: M.pipeGreen },
    { x: 0.6, key: 'pump-c-2', label: '碳源计量泵 2#（备）', mat: M.pipeGreen },
  ]

  // ── 吸药管：储罐出口（手动阀）→ 吸药总管 → 各泵泵头 ──
  for (const tx of [XP, XC1, XC2]) valve(pb, [tx, YS, BZ1 - 0.45], 'z', 0.045, SS, M.red, { act: 'wheel' })
  pipeRun(pb, [[XP, YS, TZ + TR - 0.02], [XP, YS, ZH], [PUMPS[0].x + 0.14, YS, ZH]], 0.045, M.pipeYellow, 10)
  pipe(pb, [XC1, YS, TZ + TR - 0.02], [XC1, YS, ZH], 0.045, M.pipeGreen, 10)
  pipeRun(pb, [[XC2, YS, TZ + TR - 0.02], [XC2, YS, ZH], [PUMPS[2].x + 0.14, YS, ZH]], 0.045, M.pipeGreen, 10)
  for (const p of PUMPS) {
    const hx = p.x + 0.14
    pipeRun(pb, [[hx, YS, ZH], [hx, PY + 0.21, ZH], [hx, PY + 0.21, PZ - 0.11]], 0.035, p.mat, 8)
  }
  // PAC 溶药罐 → PAC 储罐 转输管
  pipe(pb, [XM + MR, 0.9, TZ], [XP - TR, 0.9, TZ], 0.045, M.pipeYellow, 10)
  valve(pb, [(XM + MR + XP - TR) / 2, 0.9, TZ], 'x', 0.045, SS, M.red, { act: 'wheel' })

  // ── 出药管：泵出口 → 出药汇管（脉冲阻尼器）→ 立管 → 沿屋架 → 出右墙下地 ──
  const dx = (i) => PUMPS[i].x + 0.22, YD = PY + 0.51, YH = 1.5, YP = 4.6, YC = 4.2, ZC = PZ - 0.3
  pipeRun(pb, [[dx(0), YD, PZ], [dx(0), YH, PZ], [dx(1), YH, PZ], [dx(1), YP, PZ], [X + 0.9, YP, PZ], [X + 0.9, 0.05, PZ]], 0.04, M.pipeYellow, 10)
  pipe(pb, [dx(1), YD, PZ], [dx(1), YH, PZ], 0.04, M.pipeYellow, 10)
  pipeRun(pb, [[dx(2), YD, PZ], [dx(2), YH, PZ], [dx(3), YH, PZ], [dx(3), YC, PZ], [dx(3), YC, ZC], [X + 0.5, YC, ZC], [X + 0.5, 0.05, ZC]], 0.04, M.pipeGreen, 10)
  pipe(pb, [dx(3), YD, PZ], [dx(3), YH, PZ], 0.04, M.pipeGreen, 10)
  for (const [a, b] of [[0, 1], [2, 3]]) {
    const mx = (dx(a) + dx(b)) / 2
    pb.cyl(0.02, 0.08, mx, YH + 0.08, PZ, SS, 8)
    pb.cyl(0.085, 0.34, mx, YH + 0.29, PZ, M.ivory, 16)                 // 脉冲阻尼器
    pb.add(new THREE.SphereGeometry(0.085, 16, 8, 0, Math.PI * 2, 0, Math.PI / 2), M.ivory, mx, YH + 0.46, PZ)
  }
  for (const [x, y, z] of [[-2.6, YP, PZ], [2.6, YP, PZ], [2.6, YC, ZC]]) pb.cyl(0.015, BEAM - y, x, (BEAM + y) / 2, z, SS, 6)   // 吊架
  for (const [x, z] of [[X + 0.9, PZ], [X + 0.5, ZC]]) { flange(pb, [x, 0.35, z], 'y', 0.09, SS, 0.04); pb.box(0.36, 0.08, 0.36, x, 0, z, M.concreteLight) }

  // ── 碳源卸料管（罐顶侧 → 出右墙 → 卸料快接口） ──
  pipeRun(pb, [[XC2 + TR, 3.2, TZ], [X + 0.6, 3.2, TZ], [X + 0.6, 1.0, TZ]], 0.05, M.pipeGreen, 10)
  valve(pb, [6.0, 3.2, TZ], 'x', 0.05, SS, M.red, { act: 'wheel' })
  flange(pb, [X + 0.6, 0.98, TZ], 'y', 0.09, SS, 0.05)
  pb.box(0.12, 0.98, 0.12, X + 0.6, 0, TZ + 0.2, M.steel)

  // ── 控制柜、MCC 柜、洗眼器 ──
  const lamps = cabinet(pb, group, 5.4, yf, -Z + 0.5, { face: '+z', w: 1.0, h: 2.0, d: 0.5 })
  pb.box(0.9, 2.1, 0.5, 6.7, yf, -Z + 0.5, M.ivory)
  pb.boxC(0.012, 1.8, 0.012, 6.7, yf + 1.05, -Z + 0.76, M.darkGray)
  { const ex = 6.6, ez = 1.0
    pb.cyl(0.05, 1.0, ex, yf + 0.5, ez, M.pipeGreen, 10)
    pb.cyl(0.24, 0.1, ex, yf + 1.05, ez, M.pipeGreen, 16, 0, 0, 0, 0.12)
    if (detail) {
      // 双喷头、集水盆和脚踏阀，让洗眼器从远景也能辨认。
      pb.add(new THREE.TorusGeometry(0.22, 0.035, 6, 20), M.pipeGreen, ex, yf + 1.12, ez, Math.PI / 2)
      for (const s of [-1, 1]) {
        pb.cyl(0.025, 0.22, ex + s * 0.12, yf + 1.1, ez, M.pipeGreen, 8, 0, 0, Math.PI / 2)
        pb.cyl(0.055, 0.035, ex + s * 0.22, yf + 1.1, ez, M.steel, 12, 0, 0, Math.PI / 2)
      }
      pb.cyl(0.018, 0.28, ex + 0.2, yf + 0.8, ez, M.yellow, 6, 0, 0, Math.PI / 2)
    }
    pipeRun(pb, [[ex, yf + 0.15, ez], [ex, yf + 0.45, ez]], 0.03, M.pipeGreen, 8) }

  // 外立面压型板、进风百叶与钢门雨棚
  for (const x of [-6, -3, 0, 3, 6]) pb.boxC(0.045, 4.4, 0.06, x, yf + 3.0, -Z + 0.12, M.midGray)
  for (const x of [-5.4, -3.6, -1.8, 0, 1.8, 3.6, 5.4]) {
    pb.boxC(1.25, 0.7, 0.06, x, yf + 1.65, -Z + 0.08, M.darkGray)
    for (let k = 0; k < 5; k++) pb.boxC(1.2, 0.035, 0.09, x, yf + 1.4 + k * 0.12, -Z + 0.1, M.steel)
  }
  pb.boxC(2.2, 0.12, 1.0, 5.1, yf + 2.5, Z + 0.35, M.roof)
  for (const x of [4.35, 5.85]) pb.boxC(0.08, 0.65, 0.08, x, yf + 2.15, Z + 0.62, M.steel)

  plate(group, '加药间', 4.2, 0.9, Z + 0.012, 2.4, 0.6, 0)
  { const a = 0.42, R = TR + 0.02   // 贴罐壁切向放置，避开前方 PAC 出药立管
    plate(group, 'PAC', XP + Math.sin(a) * R, 2.6, TZ + Math.cos(a) * R, 0.7, 0.36, a, { bg: C.labelBg }) }
  plate(group, '碳源', XC1, 2.6, TZ + TR + 0.02, 0.8, 0.4, 0, { bg: C.labelBg })

  // 屋顶轴流风机与低矮通风帽，归入去顶标记组。
  const roofGroup = group.getObjectByName('roof'), roofFans = []
  for (const x of [-5.0, 0.0, 5.0]) {
    const fanGroup = new THREE.Group(); fanGroup.name = `roof-exhaust-${x}`
    const b = new PartBuilder()
    b.cyl(0.42, 0.28, 0, 0, 0, M.midGray, 20)
    b.cyl(0.32, 0.08, 0, 0.18, 0, M.midGray, 20)
    b.build(fanGroup)
    const blades = new THREE.Group(); blades.position.y = 0.24
    const rotor = new PartBuilder()
    rotor.add(new THREE.TorusGeometry(0.29, 0.035, 6, 20), M.yellow, 0, 0, 0, Math.PI / 2)
    for (let i = 0; i < 4; i++) rotor.boxC(0.42, 0.035, 0.09, 0.15, 0, 0, M.yellow, 0, i * Math.PI / 2, 0)
    rotor.build(blades)
    fanGroup.add(blades); fanGroup.position.set(x, yf + HH + 0.12, -2.1); fanGroup.userData.noPick = true
    roofGroup.add(fanGroup); roofFans.push(blades)
  }

  // ── PAC 溶药罐（敞口 + 顶装搅拌机，液面半透明可见桨叶） ──
  const mix = new THREE.Group(); mix.name = 'PAC 溶药罐'
  { const p = new PartBuilder()
    p.add(new THREE.CylinderGeometry(MR, MR, MH, 28, 1, true), PE_IN, XM, MY0 + MH / 2, TZ)
    p.add(new THREE.CircleGeometry(MR, 28), PE_IN, XM, MY0 + 0.02, TZ, -Math.PI / 2)
    for (const y of [MY0 + MH, MY0 + MH * 0.5]) p.add(new THREE.TorusGeometry(MR + 0.01, 0.035, 6, 28), SS, XM, y, TZ, Math.PI / 2)
    p.boxC(2 * MR + 0.3, 0.14, 0.24, XM, MY0 + MH + 0.07, TZ, SS)                     // 搅拌桥架
    p.box(0.36, 0.26, 0.36, XM, MY0 + MH + 0.14, TZ, M.orange)                        // 减速机
    p.cyl(0.15, 0.5, XM, MY0 + MH + 0.65, TZ, M.motorBlue, 16)                        // 立式电机
    p.cyl(0.16, 0.04, XM, MY0 + MH + 0.92, TZ, SS, 16)
    const sl = MH - 0.26; p.cyl(0.035, sl, XM, MY0 + 0.4 + sl / 2, TZ, SS, 8)        // 搅拌轴
    p.build(mix) }
  const liq = waterMat(C.chemLiquid, 0.72, 'rgba(255,240,200,0.25)')
  const lm = new THREE.Mesh(new THREE.CircleGeometry(MR - 0.03, 28), liq)
  lm.rotation.x = -Math.PI / 2; lm.position.set(XM, MY0 + MH - 0.45, TZ); lm.renderOrder = 2; lm.userData.noPick = true; mix.add(lm)
  const blade = new THREE.Mesh(new THREE.BoxGeometry(1.4, 0.05, 0.24), SS.clone())
  blade.position.set(XM, MY0 + MH - 0.72, TZ); mix.add(blade)
  group.add(mix)
  equip.push({ key: 'mixer-1', category: '搅拌器', object: mix, label: 'PAC 溶药搅拌器' })

  // ── 室外防渗围堰内 2×3 锥底加药储罐阵列 ──
  const tankRows = [
    [
      { x: -5.8, z: -3.8, key: 'tank-pac', label: 'PAC 储罐 1#', color: P.blue },
      { x: -3.5, z: -3.8, key: 'tank-c-1', label: '碳源储罐 1#', color: P.blueLight },
      { x: -1.2, z: -3.8, key: 'tank-hypo-1', label: '次钠储罐 1#', color: P.blue },
    ],
    [
      { x: -5.8, z: -1.65, key: 'tank-pac-2', label: 'PAC 储罐 2#', color: P.blue },
      { x: -3.5, z: -1.65, key: 'tank-c-2', label: '碳源储罐 2#', color: P.blueLight },
      { x: -1.2, z: -1.65, key: 'tank-hypo-2', label: '次钠储罐 2#', color: P.blue },
    ],
  ]
  const tankR = 0.68, tankH = 2.25, tankY = yf + 0.82
  const liquidFlow = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.025, 0.025, tankH * 0.72, 8), new THREE.MeshStandardMaterial({ color: 0x56d7ff, emissive: 0x087eaa, emissiveIntensity: 0.5, transparent: true, opacity: 0.65, roughness: 0.25 }), 6)
  liquidFlow.userData.noPick = true
  const liquidDummy = new THREE.Object3D(); let liquidIndex = 0
  for (const row of tankRows) for (const t of row) {
    const body = std(t.color, 0.34, 0.22)
    const g = new THREE.Group(); g.name = t.label
    const p = new PartBuilder()
    // 锥斗、罐筒与顶盖
    p.add(new THREE.CylinderGeometry(tankR, 0.16, 0.68, 24), body, t.x, tankY + 0.34, t.z)
    p.cyl(tankR, tankH, t.x, tankY + 0.68 + tankH / 2, t.z, body, 24)
    p.add(new THREE.CylinderGeometry(tankR, tankR * 0.82, 0.28, 24), body, t.x, tankY + 0.68 + tankH + 0.14, t.z)
    // 四腿支架、罐体加强圈、检修梯和顶部安全栏杆
    for (let i = 0; i < 4; i++) {
      const a = Math.PI / 4 + i * Math.PI / 2, lx = t.x + Math.cos(a) * 0.52, lz = t.z + Math.sin(a) * 0.52
      p.box(0.08, 0.78, 0.08, lx, yf, lz, SS)
    }
    for (const y of [tankY + 1.05, tankY + 2.05, tankY + 2.95]) p.add(new THREE.TorusGeometry(tankR + 0.035, 0.035, 6, 24), body, t.x, y, t.z, Math.PI / 2)
    const walkY = tankY + 0.68 + tankH + 0.18
    p.boxC(1.65, 0.09, 0.56, t.x, walkY, t.z, M.yellow)
    for (const s of [-1, 1]) {
      p.boxC(1.65, 0.05, 0.05, t.x, walkY + 0.31, t.z + s * 0.25, M.yellow)
      p.boxC(0.05, 0.34, 0.05, t.x, walkY + 0.16, t.z + s * 0.25, M.yellow)
    }
    const lx = t.x + tankR + 0.12, lz = t.z + 0.08
    p.boxC(0.05, tankH + 1.2, 0.05, lx - 0.15, tankY + tankH / 2 + 0.3, lz, M.yellow)
    p.boxC(0.05, tankH + 1.2, 0.05, lx + 0.15, tankY + tankH / 2 + 0.3, lz, M.yellow)
    for (let y = yf + 0.35; y < tankY + tankH + 0.8; y += 0.28) p.boxC(0.36, 0.035, 0.04, lx, y, lz, M.yellow)
    // 液位视管、底阀和出药短节
    p.cyl(0.035, tankH * 0.78, t.x + tankR + 0.06, tankY + 0.68 + tankH * 0.48, t.z, body, 10)
    p.cyl(0.08, 0.18, t.x, tankY - 0.1, t.z, SS, 12)
    p.cyl(0.1, 0.12, t.x, tankY + 0.02, t.z, SS, 10, 0, 0, Math.PI / 2)
    p.build(g)
    liquidDummy.position.set(t.x + tankR + 0.07, tankY + 0.68 + tankH * 0.48, t.z); liquidDummy.updateMatrix()
    liquidFlow.setMatrixAt(liquidIndex++, liquidDummy.matrix)
    group.add(g)
    equip.push({ key: t.key, category: '加药装置', object: g, label: t.label })
  }
  liquidFlow.instanceMatrix.needsUpdate = true; group.add(liquidFlow)
  // 两排黄色检修走道相连，管线从罐底汇入计量泵撬
  for (const z of [-3.8, -1.65]) {
    const walkY = tankY + 0.68 + tankH + 0.18
    pb.boxC(6.9, 0.08, 0.48, -3.5, walkY, z, M.yellow)
    for (const s of [-1, 1]) {
      pb.boxC(6.9, 0.05, 0.05, -3.5, walkY + 0.31, z + s * 0.22, M.yellow)
      for (let x = -6.8; x <= -0.2; x += 1.15) pb.boxC(0.05, 0.32, 0.05, x, walkY + 0.16, z + s * 0.22, M.yellow)
    }
  }
  pipeRun(pb, [[-5.8, tankY + 0.1, -3.8], [-5.8, 1.0, -0.75], [-5.4, 1.0, -0.75]], 0.04, M.pipeYellow, 8)
  pipeRun(pb, [[-3.5, tankY + 0.1, -1.65], [-3.5, 1.0, -0.75], [-0.9, 1.0, -0.75]], 0.04, M.pipeGreen, 8)
  pipeRun(pb, [[-1.2, tankY + 0.1, -3.8], [-1.2, 1.0, -0.75], [0.6, 1.0, -0.75]], 0.04, M.pipeBlue, 8)

  // 室内 PAM 日用配制罐：圆筒罐体、锥底、顶装搅拌驱动、液位视管和独立加药支管。
  { const px = 2.65, pz = -0.65, py = yf + 0.25, pr = 0.52, ph = 1.55
    const seg = detail ? 20 : 12
    pb.boxC(1.35, 0.12, 1.25, px, yf + 0.06, pz, M.concrete)
    pb.add(new THREE.CylinderGeometry(pr, 0.16, 0.36, seg), PE, px, py + 0.18, pz)
    pb.cyl(pr, ph, px, py + 0.36 + ph / 2, pz, PE, seg)
    pb.add(new THREE.CylinderGeometry(pr, pr * 0.82, 0.18, seg), PE, px, py + 0.36 + ph + 0.09, pz)
    pb.boxC(0.64, 0.12, 0.22, px, py + ph + 0.58, pz, SS)
    pb.box(0.28, 0.24, 0.28, px, py + ph + 0.6, pz, M.orange)
    pb.cyl(0.105, 0.34, px, py + ph + 0.88, pz, M.motorBlue, 12)
    if (detail) {
      for (const y of [py + 0.62, py + 1.28, py + 1.9]) pb.add(new THREE.TorusGeometry(pr + 0.02, 0.025, 5, seg), SS, px, y, pz, Math.PI / 2)
      pb.cyl(0.025, ph + 0.82, px, py + (ph + 0.82) / 2, pz, SS, 8)
      pb.boxC(0.22, 0.035, 0.08, px, py + 0.88, pz, SS)
      pb.cyl(0.035, 0.9, px + pr + 0.08, py + 0.92, pz, M.glassTint, 8)
      pipeRun(pb, [[px + pr, 0.82, pz], [px + pr + 0.28, 0.82, pz], [px + pr + 0.28, 1.0, 1.2], [-0.76, 1.0, 1.2]], 0.035, M.pipeGreen, 8)
      valve(pb, [px + pr + 0.28, 0.82, pz], 'x', 0.035, SS, M.red, { act: 'wheel' })
      plate(group, 'PAM 配制', px, py + 1.1, pz + pr + 0.03, 0.8, 0.3, 0, { bg: C.labelBg })
    }
  }
  compactStaticMeshes(pb.build(group), group)

  // ── 计量泵 ──
  for (const p of PUMPS) {
    const g = new THREE.Group(); g.name = p.label
    const b = new PartBuilder()
    b.box(0.6, 0.08, 0.4, 0, 0, 0, M.motorBlue)
    b.box(0.3, 0.26, 0.26, -0.08, 0.08, 0, M.motorBlue)
    b.cyl(0.1, 0.32, -0.08, 0.5, 0, M.motorBlue, 14)
    b.cyl(0.11, 0.03, -0.08, 0.67, 0, M.motorBlue, 14)
    b.cyl(0.11, 0.1, 0.14, 0.21, 0, M.motorBlue, 16, 0, 0, Math.PI / 2)
    b.cyl(0.025, 0.3, 0.22, 0.36, 0, M.motorBlue, 8)
    // 隔膜泵头阀组、脉冲阻尼器、压力表和 Y 型吸入滤器。
    if (detail) {
      b.cyl(0.075, 0.15, 0.27, 0.28, 0, M.steel, 12, Math.PI / 2)
      b.cyl(0.105, 0.26, 0.1, 0.78, 0, M.steel, 14)
      b.cyl(0.035, 0.22, -0.22, 0.34, 0, M.steel, 8, 0, 0, Math.PI / 2)
      b.cyl(0.13, 0.12, -0.26, 0.2, 0, M.steel, 12, 0, 0, Math.PI / 2)
      b.cyl(0.07, 0.22, 0.27, 0.58, 0, M.steel, 10, 0, 0, Math.PI / 2)
      b.cyl(0.018, 0.12, 0.27, 0.67, 0, M.red, 6)
    }
    compactStaticMeshes(b.build(g), g)
    g.position.set(p.x, PY, PZ); group.add(g)
    equip.push({ key: p.key, category: '加药泵', object: g, label: p.label })
  }
  for (const o of group.children.filter(x => x.name.includes('储罐'))) compactStaticMeshes(o.children.filter(x => x.isMesh), o)

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 7.4, 0)
  group.userData.equip = equip
  const drv = statusDriver(group, lamps, opts.status || 'run')
  group.userData.animate = (t, dt, status, stormIntensity = 0) => {
    drv.set(status); const st = drv.get()
    if (st === 'run') { blade.rotation.y += dt * 3.0; lm.rotation.z += dt * 0.4 }
    const highLoad = st === 'run' && stormIntensity > 0.35
    const pulse = highLoad ? 1.2 + Math.abs(Math.sin(t * 8)) * 0.9 : 0.45
    liquidFlow.scale.y = pulse; liquidFlow.material.opacity = highLoad ? 0.85 : 0.52
    for (const fan of roofFans) fan.rotation.y += dt * (highLoad ? 16 : 8) * (st === 'run' ? 1 : 0)
    if (highLoad && lamps.green) lamps.green.material.emissiveIntensity = 0.7 + Math.abs(Math.sin(t * 8)) * 1.4
    else if (lamps.green) lamps.green.material.emissiveIntensity = 0.7
    if (st === 'fault') blinkRed(lamps, t)
  }
  return group
}

// 仅在同一静态层内合批；保留材质参数并把各构件原色写入线性顶点色。
// 动画件、状态灯、透明件和实例网格由调用方保留，避免合批冻结设备状态。
function compactStaticMeshes(meshes, parent) {
  const batches = new Map()
  for (const mesh of meshes) {
    const m = mesh.material
    if (!mesh.isMesh || mesh.isInstancedMesh || Array.isArray(m) || m.transparent || m.map || m.vertexColors || Object.keys(mesh.userData).length) continue
    const key = [m.type, m.roughness, m.metalness, m.side, m.shadowSide, m.opacity, m.alphaTest, m.depthWrite, m.depthTest, m.blending, m.toneMapped, m.flatShading, m.wireframe, m.emissive?.getHex(), m.emissiveIntensity, mesh.castShadow, mesh.receiveShadow, mesh.renderOrder, mesh.visible, JSON.stringify(m.userData)].join(':')
    if (!batches.has(key)) batches.set(key, [])
    batches.get(key).push(mesh)
  }
  for (const batch of batches.values()) {
    if (batch.length < 2) continue
    const geometries = batch.map(mesh => {
      mesh.updateMatrix()
      const g = mesh.geometry.index ? mesh.geometry.toNonIndexed() : mesh.geometry.clone()
      g.applyMatrix4(mesh.matrix)
      const colors = new Float32Array(g.attributes.position.count * 3), c = mesh.material.color
      for (let i = 0; i < colors.length; i += 3) { colors[i] = c.r; colors[i + 1] = c.g; colors[i + 2] = c.b }
      g.setAttribute('color', new THREE.BufferAttribute(colors, 3))
      return g
    })
    const geometry = mergeGeometries(geometries, false)
    geometries.forEach(g => g.dispose())
    if (!geometry) continue
    const source = batch[0], material = source.material.clone()
    material.color.setHex(0xffffff); material.vertexColors = true
    const merged = new THREE.Mesh(geometry, material)
    merged.castShadow = source.castShadow; merged.receiveShadow = source.receiveShadow
    merged.renderOrder = source.renderOrder; merged.visible = source.visible
    for (const mesh of batch) { parent.remove(mesh); mesh.geometry.dispose(); mesh.material.dispose() }
    parent.add(merged)
  }
}
