// 膜格栅（MBR 前置超精细格栅）：3 条倒角渠道各一台内进流网孔板转鼓/阶梯式超细格栅机组
// + 高压水反冲洗喷淋管罩 + 冲洗水回收渠 + 就地控制盒 + 无轴螺旋输送/压榨机 + 渣斗。水流 +X，操作走道在 +Z。
import * as THREE from 'three'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import { M } from '../core/materials.js'
import { PartBuilder } from '../core/builder.js'
import { std, pipe, pipeRun, flange, valve, railLine, stairs, cabinet, statusDriver, blinkRed, waterMat, waterPlane, plate, perfTex, screwGeo, centrifugalPump } from './_kit.js'
import { C, P } from '../core/palette.js'

// 不锈钢（场景无环境贴图，高金属度会发黑，这里用低金属度浅灰）
const SS = std(P.stainless, 0.36, 0.38)

export const meta = {
  type: 'membrane_screen',
  name: '膜格栅',
  refs: [
    '内进流孔板格栅（internal-feed / center-flow band & drum screen）：污水从网框/转鼓内侧进入，穿过 1–2 mm 孔板向两侧流出，栅渣被带到顶部高压冲洗卸入渣槽，MBR 预处理常用',
    '外形参照 HUBER RoK4 / RoMesh、Hydro-Dyne / Ovivo 中心进流格栅：不锈钢机架高出渠顶，顶部罩壳 + 减速电机，带防溅喷淋罩与高压水反冲洗管',
    '栅渣与冲洗水处理：冲洗水回收渠回流至进水端 + 无轴螺旋输送机 + 螺旋压榨机，压榨后入渣斗外运',
  ],
  size: { w: 18.4, d: 10.2, h: 5.8 },
}

// 45° 倒角混凝土压顶（沿 X 或 Z 挤出）
function chamferCoping(pb, len, w, h, x, y, z, axis, mat, ch = 0.05) {
  const s = new THREE.Shape(), hw = w / 2
  s.moveTo(-hw, 0); s.lineTo(hw, 0)
  s.lineTo(hw, Math.max(0.02, h - ch)); s.lineTo(hw - ch, h)
  s.lineTo(-hw + ch, h); s.lineTo(-hw, Math.max(0.02, h - ch))
  s.closePath()
  const g = new THREE.ExtrudeGeometry(s, { depth: len, bevelEnabled: false, steps: 1 })
  g.translate(0, 0, -len / 2)
  pb.add(g, mat, x, y, z, 0, axis === 'x' ? Math.PI / 2 : 0, 0)
}

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder()
  const detail = !opts.lowGpu
  const H = 2.4, T = 0.4, FL = 0.3, WL = 1.8
  const X0 = -8, X1 = 8, ZI = 3.15, ZO = ZI + T, ZW = ZO + 1.0
  const CW = 1.8, ZC = [-2.1, 0, 2.1], XS = -0.9, TOP = 4.4
  const equip = []

  // ── 土建：底板、外墙、渠道隔墙、45° 倒角压顶 ──
  pb.box(X1 - X0, FL, 2 * ZO, 0, 0, 0, M.concreteDark)
  for (const s of [-1, 1]) {
    pb.box(X1 - X0, H, T, 0, 0, s * (ZI + T / 2), M.concrete)
    chamferCoping(pb, X1 - X0 + 0.14, T + 0.14, 0.12, 0, H, s * (ZI + T / 2), 'x', M.concreteLight, 0.045)
    for (let x = -6; x <= 6; x += 4) pb.box(0.32, H - 0.1, 0.18, x, 0, s * (ZO + 0.09), M.concrete)
  }
  for (const s of [-1, 1]) {
    pb.box(T, H, 2 * ZI, s * (X1 - T / 2), 0, 0, M.concrete)
    chamferCoping(pb, 2 * ZI, T + 0.14, 0.12, s * (X1 - T / 2), H, 0, 'z', M.concreteLight, 0.045)
  }
  for (const z of [-1.05, 1.05]) {
    pb.box(8.6, H - FL, 0.3, -1, FL, z, M.concreteLight)
    chamferCoping(pb, 8.6, 0.36, 0.1, -1, H, z, 'x', M.concreteLight, 0.04)
  }

  // ── 进出水管 ──
  for (const s of [-1, 1]) {
    const xe = s * X1, xo = s * (X1 + 1.2)
    pipe(pb, [xo, 1.1, 0], [xe, 1.1, 0], 0.45, M.pipeGray, 24)
    flange(pb, [xe + s * 0.05, 1.1, 0], 'x', 0.6, M.steel, 0.08); flange(pb, [xo - s * 0.05, 1.1, 0], 'x', 0.6, M.steel, 0.08)
    pb.box(0.5, 0.65, 0.9, s * (X1 + 0.7), 0, 0, M.concreteLight)
  }

  // ── 渠前电动闸门（提起=开） ──
  const XG = -4.4
  for (const z of ZC) {
    for (const s of [-1, 1]) pb.box(0.14, H + 1.5 - FL, 0.16, XG, FL, z + s * (CW / 2 + 0.02), M.steel)
    for (const s of [-1, 1]) pb.boxC(0.2, 0.08, 0.18, XG, 0.35, z + s * (CW / 2 + 0.16), M.darkGray)
    pb.boxC(0.22, 0.16, CW + 0.34, XG, H + 1.5, z, M.steel)
    pb.boxC(0.08, 1.1, CW - 0.06, XG, H + 0.5, z, M.pipeGray)
    pb.boxC(0.18, 0.16, CW + 0.1, XG, H + 0.25, z, M.darkGray)
    pb.cyl(0.035, 1.0, XG, H + 2.0, z, SS, 8)
    pb.boxC(0.34, 0.36, 0.32, XG, H + 1.76, z, M.motorBlue)
    pb.add(new THREE.TorusGeometry(0.15, 0.02, 6, 16), M.darkGray, XG + 0.22, H + 1.76, z, 0, Math.PI / 2, 0)
    if (detail) {
      pb.boxC(0.12, 0.08, 0.12, XG, H + 2.25, z, M.ivory)
      pb.cyl(0.022, 0.24, XG + 0.08, H + 2.0, z, M.steel, 8, 0, 0, Math.PI / 2)
      for (let y = 0.55; y < H + 0.2; y += 0.5) pb.boxC(0.06, 0.035, 0.12, XG, y, z, M.yellow)
    }
  }

  // ── 平台、走道、栏杆、楼梯 ──
  const UX0 = XS - 1.5, UX1 = XS - 0.65, DX0 = XS + 0.85, DX1 = XS + 3.0
  pb.box(UX1 - UX0, 0.06, 2 * ZO, (UX0 + UX1) / 2, H, 0, M.grating)
  pb.box(DX1 - DX0, 0.06, 2 * ZO, (DX0 + DX1) / 2, H, 0, M.grating)
  pb.box(X1 - X0 + 0.4, 0.06, ZW - ZO, 0, H, (ZO + ZW) / 2, M.grating)
  pb.boxC(X1 - X0 + 0.4, 0.2, 0.12, 0, H - 0.1, ZW - 0.08, M.steel)
  for (let x = X0; x <= X1 + 0.01; x += 2) pb.box(0.14, H - 0.2, 0.14, x, 0, ZW - 0.08, M.steel)
  const yd = H + 0.06
  const SX = -1.6, SZ = ZW + 0.5
  const run = stairs(pb, SX, SZ, yd, 0.9, { dir: -1, axis: 'x' })
  const LX1 = SX - run, LX0 = LX1 - 1.0
  pb.box(LX1 - LX0, 0.06, 1.0, (LX0 + LX1) / 2, H, ZW + 0.5, M.grating)
  pb.box(0.12, H, 0.12, LX0 + 0.06, 0, ZW + 0.94, M.steel)
  railLine(pb, X0 - 0.2, ZW, LX0, ZW, yd); railLine(pb, LX1, ZW, X1 + 0.2, ZW, yd)
  railLine(pb, LX0, ZW, LX0, ZW + 1.0, yd); railLine(pb, LX0, ZW + 1.0, LX1, ZW + 1.0, yd)
  railLine(pb, X0 - 0.2, -ZO, X1 + 0.2, -ZO, yd)
  railLine(pb, X0 - 0.2, -ZO, X0 - 0.2, ZW, yd); railLine(pb, X1 + 0.2, -ZO, X1 + 0.2, ZW, yd)
  railLine(pb, X0 + T, ZI, UX0, ZI, yd, { toe: false }); railLine(pb, DX1, ZI, X1 - T, ZI, yd, { toe: false })
  railLine(pb, UX0, -ZI, UX0, ZI, yd, { toe: false }); railLine(pb, DX1, -ZI, DX1, ZI, yd, { toe: false })

  // ── 冲洗水泵 + 高压水反冲洗供水总管与支管电动阀 ──
  const PX = X0 - 1.0, PZ = ZO + 0.5
  pb.box(1.4, 0.15, 0.8, PX, 0, PZ, M.concreteLight)
  const XH = XS - 1.02
  pipeRun(pb, [[PX + 0.3, 0.85, PZ], [PX + 0.3, H + 0.4, PZ], [PX + 0.3, H + 0.4, ZO + 0.15], [XH, H + 0.4, ZO + 0.15], [XH, 4.75, ZO + 0.15], [XH, 4.75, -ZI]], 0.055, M.pipeBlue, 10)
  valve(pb, [PX + 0.3, 1.5, PZ], 'y', 0.06, M.steel, M.red, { act: 'wheel' })
  for (const z of ZC) {
    pipe(pb, [XH, 4.75, z], [XS - 0.52, 4.75, z], 0.04, M.pipeBlue, 8)
    // 高压反冲洗电动电磁阀 + 压力表
    valve(pb, [XH, 4.75, z + 0.4], 'z', 0.045, M.steel, M.motorBlue, { act: 'box' })
    pb.cyl(0.045, 0.025, XH + 0.18, 4.95, z, M.ivory, 12, Math.PI / 2)
    pb.cyl(0.078, 0.035, XH + 0.2, 5.0, z + 0.06, SS, 16, Math.PI / 2)
    pb.cyl(0.052, 0.012, XH + 0.22, 5.0, z + 0.06, M.ivory, 16, Math.PI / 2)
    if (detail) pb.boxC(0.012, 0.045, 0.012, XH + 0.23, 5.015, z + 0.06, M.red)
    // 反冲洗喷淋罩正面观察视窗（合入 pb，仅 1 draw call）
    pb.boxC(0.02, 0.52, CW * 0.58, XS - 0.68, 3.25, z, M.glassTint)
  }

  // ── 冲洗水回收渠（接各格栅反冲洗排水槽，沿横向回流至进水渠道） ──
  const XR = XS + 0.62, RY0 = H - 0.25, RL0 = -ZI + 0.15, RL1 = ZI + 0.15, RLen = RL1 - RL0
  pb.boxC(0.38, 0.05, RLen, XR, RY0, 0, SS)
  for (const s of [-1, 1]) pb.boxC(0.04, 0.32, RLen, XR + s * 0.19, RY0 + 0.16, 0, SS)
  // 回收渠格栅盖条 + 收集回流排水管（返回上游进水侧）
  for (let z = RL0 + 0.3; z < RL1; z += 0.45) pb.boxC(0.34, 0.02, 0.06, XR, RY0 + 0.32, z, M.grating)
  pipeRun(pb, [[XR, RY0 + 0.1, RL0], [XR, RY0 + 0.1, -ZO - 0.25], [XR, 1.9, -ZO - 0.25], [-5.8, 1.9, -ZO - 0.25], [-5.8, 1.9, -2.1]], 0.075, M.pipeBlue, 10)
  valve(pb, [-3.0, 1.9, -ZO - 0.25], 'x', 0.08, M.steel, M.red, { act: 'wheel' })

  // ── 无轴螺旋输送机（渠顶横贯）+ 落料溜槽 ──
  const XC = XS + 1.85, TY = H + 1.25, TL0 = -ZI + 0.1, TL1 = ZW + 1.1, TLen = TL1 - TL0, TZ = (TL0 + TL1) / 2
  pb.boxC(0.56, 0.04, TLen, XC, TY, TZ, SS)
  for (const s of [-1, 1]) { pb.boxC(0.04, 0.42, TLen, XC + s * 0.28, TY + 0.21, TZ, SS); pb.boxC(0.1, 0.03, TLen, XC + s * 0.31, TY + 0.43, TZ, M.steel) }
  for (let z = TL0 + 0.3; z < ZW - 0.1; z += 1.6) for (const s of [-1, 1]) pb.box(0.06, TY - yd, 0.06, XC + s * 0.22, yd, z, M.steel)
  pb.boxC(0.42, 0.42, 0.36, XC, TY + 0.2, TL0 - 0.2, M.darkGray)
  pb.cyl(0.14, 0.45, XC, TY + 0.2, TL0 - 0.6, M.motorBlue, 14, Math.PI / 2)
  pipe(pb, [XC, TY, ZW + 0.9], [XC, 1.5, ZW + 0.9], 0.24, SS, 4)
  const screw = new THREE.Mesh(screwGeo(TLen - 0.12, 0.17, 0.34, 0.024), M.steel.clone())
  screw.position.set(XC, TY + 0.2, TZ); screw.castShadow = true; group.add(screw)
  equip.push({ key: 'conveyor-1', category: '螺旋输送机', object: screw, label: '无轴螺旋输送机' })

  // ── 渣斗 ──
  const KX = XC + 2.9, KZ = ZW + 0.95
  pb.box(1.5, 0.12, 1.15, KX, 0, KZ, M.darkGray)
  pb.box(1.4, 0.82, 1.05, KX, 0.12, KZ, M.orange)
  pb.box(1.3, 0.05, 0.95, KX, 0.9, KZ, M.sludgeCake)
  for (const s of [-1, 1]) pb.box(0.06, 0.82, 1.08, KX + s * 0.45, 0.12, KZ, M.darkGray)

  // ── 3 台机组就地控制盒（操作走道侧，带防雨罩、急停按钮、指示灯与穿线管）+ 端头总控制柜 ──
  ZC.forEach((_, idx) => {
    const bx = XS - 1.5 + idx * 1.15, bz = ZO + 0.22
    pb.box(0.08, 1.15, 0.08, bx, yd, bz, M.steel)
    pb.boxC(0.42, 0.52, 0.24, bx, yd + 1.25, bz, SS)
    pb.boxC(0.46, 0.05, 0.3, bx, yd + 1.53, bz + 0.02, SS)
    pb.boxC(0.24, 0.14, 0.02, bx, yd + 1.34, bz + 0.125, M.screen)
    pb.cyl(0.032, 0.035, bx + 0.11, yd + 1.14, bz + 0.13, M.red, 10, Math.PI / 2)
    pb.cyl(0.025, 0.025, bx - 0.1, yd + 1.14, bz + 0.125, M.railing, 8, Math.PI / 2)
    pipeRun(pb, [[bx, yd + 1.0, bz - 0.08], [bx, yd + 0.1, bz - 0.18], [bx, yd + 0.1, ZI + 0.1]], 0.025, M.steel, 6)
  })
  const lamps = cabinet(pb, group, 7.0, yd, ZO + 0.3, { face: '+z', w: 0.8, h: 1.7, d: 0.42, mat: SS })
  // 现场 PLC 不锈钢柜防雨帽、底座和外露穿线管
  pb.boxC(1.0, 0.08, 0.6, 7.0, yd + 1.88, ZO + 0.3, M.darkGray)
  pb.boxC(0.88, 0.035, 0.54, 7.0, yd + 1.93, ZO + 0.3, SS)
  if (detail) {
    for (const x of [6.62, 7.38]) pb.boxC(0.035, 1.55, 0.025, x, yd + 0.92, ZO + 0.51, M.darkGray)
    pipeRun(pb, [[7.36, yd + 0.15, ZO + 0.28], [7.55, yd + 0.15, ZO + 0.28], [7.55, yd + 0.02, 5.2]], 0.025, SS, 6)
    pb.cyl(0.045, 0.06, 7.36, yd + 1.35, ZO + 0.54, M.red, 10, Math.PI / 2)
  }
  plate(group, '膜格栅间', X1 + 0.012, 1.45, -1.9, 2.6, 0.7, Math.PI / 2)
  pb.build(group)

  // ── 水面（格栅前浑水、格栅后水位略低、冲洗水回收渠水流） ──
  const wUp = waterMat(C.influent, 0.9, 'rgba(255,250,220,0.22)'); wUp.map.repeat.set(3, 2)
  const wDn = waterMat(C.influent, 0.85); wDn.map.repeat.set(3, 2)
  const wRec = waterMat(C.effluent, 0.82, 'rgba(255,255,255,0.25)'); wRec.map.repeat.set(1, 5)
  const wUpMesh = waterPlane(group, wUp, (XS - 0.65) - (X0 + T), 2 * ZI, ((X0 + T) + (XS - 0.65)) / 2, WL, 0)
  waterPlane(group, wDn, (X1 - T) - (XS + 0.85), 2 * ZI, ((XS + 0.85) + (X1 - T)) / 2, WL - 0.1, 0)
  waterPlane(group, wRec, 0.32, RLen - 0.1, XR, RY0 + 0.18, 0)

  // ── 3 台内进流网孔板转鼓 / 阶梯式超细格栅机组（转鼓转动 + 阶梯孔板链带上行 + 喷淋罩） ──
  const pTex = perfTex()
  const bandMat = new THREE.MeshStandardMaterial({ map: pTex, roughness: 0.42, metalness: 0.55 }); bandMat.map.repeat.set(3, 7)
  const drumMat = new THREE.MeshStandardMaterial({ map: pTex.clone(), roughness: 0.38, metalness: 0.62, side: THREE.DoubleSide })
  drumMat.map.needsUpdate = true; drumMat.map.repeat.set(6, 3)

  const drums = []
  ZC.forEach((z, i) => {
    const g = new THREE.Group(); g.name = `${i + 1}#膜格栅`; g.position.set(XS, 0, z)
    const p = new PartBuilder()
    for (const s of [-1, 1]) p.box(1.36, TOP - FL, 0.12, 0, FL, s * (CW / 2 - 0.06), SS)                   // 不锈钢侧板
    for (const sx of [-1, 1]) for (const s of [-1, 1]) p.box(0.08, TOP - H, 0.08, sx * 0.64, H, s * 0.84, M.steel)
    // 内进流导流框口（-X 侧敞口框引导污水入转鼓中心，保留内部转鼓可视性）
    for (const s of [-1, 1]) p.boxC(0.08, 1.15, 0.12, -0.68, 1.38, s * (CW / 2 - 0.22), SS)
    p.boxC(0.1, 0.08, CW - 0.34, -0.68, 1.96, 0, SS)
    p.boxC(0.32, 0.06, CW - 0.34, -0.54, 0.78, 0, M.darkGray)
    // 高压水反冲洗喷淋管罩（拱形不锈钢防溅罩 + 顶罩 + 喷淋喷嘴集管）
    p.boxC(0.92, 1.35, CW - 0.1, -0.2, 3.25, 0, SS)
    p.boxC(0.45, 0.12, CW + 0.02, -0.46, 3.92, 0, SS)
    pipe(p, [-0.52, 4.75, 0], [-0.28, 3.85, 0], 0.036, M.pipeBlue, 8)
    pipe(p, [-0.28, 3.85, -CW * 0.38], [-0.28, 3.85, CW * 0.38], 0.03, SS, 8)
    for (let k = -2; k <= 2; k++) {
      p.cyl(0.022, 0.1, -0.18, 3.78, k * 0.32, SS, 8, 0, 0, 0.45)                                            // 高压扇形喷嘴
    }
    // 顶部机罩 + 减速箱 + 驱动电机
    p.box(1.56, 0.92, CW + 0.06, 0, TOP, 0, SS)
    p.box(1.62, 0.06, CW + 0.12, 0, TOP + 0.92, 0, M.steel)
    p.boxC(0.014, 0.44, CW * 0.56, 0.785, TOP + 0.46, 0, M.darkGray)                                          // 检修门
    p.box(0.46, 0.32, 0.44, -0.25, TOP + 0.96, 0, M.darkGray)                                                // 摆线针轮减速箱
    p.cyl(0.19, 0.09, -0.25, TOP + 0.96, -0.26, M.midGray, 16, Math.PI / 2)
    p.cyl(0.15, 0.5, -0.25, TOP + 1.12, 0.45, M.motorBlue, 16, Math.PI / 2)                                   // 驱动电机
    p.cyl(0.16, 0.05, -0.25, TOP + 1.12, 0.71, M.darkGray, 16, Math.PI / 2)
    // 顶部冲洗水与栅渣接料溜槽（接向回收渠与无轴螺旋输送机）
    pipe(p, [0.76, TOP + 0.35, 0], [XC - XS - 0.12, TY + 0.48, 0], 0.22, SS, 4)
    p.boxC(0.42, 0.28, CW - 0.3, 0.48, H + 0.25, 0, SS)
    p.build(g)

    // 旋转内进流网孔板转鼓（沿 X 轴略倾，筒身网孔 + 两端加强环 + 内部提升筋合并为单网格）
    const drumPivot = new THREE.Group(); drumPivot.position.set(-0.08, 1.48, 0); drumPivot.rotation.z = 0.1
    const dGeos = [new THREE.CylinderGeometry(0.64, 0.64, 1.24, 24, 1, true).rotateZ(Math.PI / 2)]
    for (const sx of [-0.58, 0, 0.58]) {
      const rg = new THREE.TorusGeometry(0.64, 0.032, 6, 24); rg.rotateY(Math.PI / 2); rg.translate(sx, 0, 0); dGeos.push(rg)
    }
    for (let k = 0; k < 4; k++) {
      const a = k * Math.PI / 2
      const sp = new THREE.BoxGeometry(0.04, 1.22, 0.04); sp.rotateX(a); sp.translate(-0.58, 0, 0); dGeos.push(sp)
      const fl = new THREE.BoxGeometry(1.18, 0.06, 0.03); fl.rotateX(a); fl.translate(0, Math.cos(a) * 0.58, Math.sin(a) * 0.58); dGeos.push(fl)
    }
    const drumMesh = new THREE.Mesh(mergeGeometries(dGeos.map(dg => dg.toNonIndexed())), drumMat)
    drumMesh.castShadow = true; drumPivot.add(drumMesh)
    g.add(drumPivot); drums.push(drumPivot)

    // 阶梯式超细孔板链带提升段（与转鼓衔接向上提升卸渣）
    const band = new THREE.Mesh(new THREE.BoxGeometry(0.86, TOP - 1.3, CW - 0.3), bandMat)
    band.position.set(0.22, 1.3 + (TOP - 1.3) / 2, 0); band.castShadow = true; g.add(band)

    group.add(g)
    equip.push({ key: `screen-${i + 1}`, category: '格栅机', object: g, label: `${i + 1}#膜格栅` })
  })

  // ── 高压反冲洗喷淋水幕（1 个共享半透明网格） ──
  const sprayMat = new THREE.MeshBasicMaterial({ color: P.effluentHi, transparent: true, opacity: 0.32, depthWrite: false, side: THREE.DoubleSide })
  const sprayGeos = ZC.map(z => {
    const sg = new THREE.PlaneGeometry(0.45, 0.9)
    sg.rotateY(Math.PI / 2); sg.translate(XS - 0.14, 3.3, z)
    return sg
  })
  const sprayMesh = new THREE.Mesh(mergeGeometries(sprayGeos.map(sg => sg.toNonIndexed())), sprayMat)
  sprayMesh.renderOrder = 3; sprayMesh.userData.noPick = true; group.add(sprayMesh)

  // ── 螺旋压榨机（地面，接落料溜槽，出料到渣斗） ──
  const comp = new THREE.Group(); comp.name = '螺旋压榨机'
  { const p = new PartBuilder(), z = ZW + 0.9
    p.box(0.8, 0.5, 0.8, XC, 1.0, z, SS)
    for (const sx of [-1, 1]) for (const sz of [-1, 1]) p.box(0.07, 1.0, 0.07, XC + sx * 0.33, 0, z + sz * 0.33, M.darkGray)
    pipe(p, [XC + 0.1, 1.2, z], [XC + 2.55, 2.0, z], 0.2, SS, 18)
    pipe(p, [XC + 2.55, 2.0, z], [XC + 2.8, 1.25, z], 0.17, SS, 4)
    p.box(0.07, 1.6, 0.07, XC + 1.9, 0, z, M.darkGray)
    p.boxC(0.36, 0.36, 0.36, XC - 0.6, 1.2, z, M.darkGray)
    p.cyl(0.15, 0.45, XC - 1.0, 1.2, z, M.motorBlue, 14, 0, 0, Math.PI / 2)
    p.build(comp) }
  group.add(comp)
  equip.push({ key: 'compactor-1', category: '螺旋输送机', object: comp, label: '螺旋压榨机' })

  // ── 冲洗水泵 ──
  const pump = new THREE.Group(); pump.name = '冲洗水泵'
  { const p = new PartBuilder(); centrifugalPump(p, 0, 0.15, 0, { s: 1 }); p.build(pump) }
  pump.position.set(PX, 0, PZ); group.add(pump)
  equip.push({ key: 'flush-pump-1', category: '冲洗泵', object: pump, label: '冲洗水泵' })

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 6.6, 0)
  group.userData.equip = equip
  const drv = statusDriver(group, lamps, opts.status || 'run')
  let flowPhase = 0
  group.userData.animate = (t, dt, status, stormIntensity = 0) => {
    drv.set(status); const st = drv.get()
    const storm = Math.max(0, Math.min(2, Number(stormIntensity) || 0))
    const dts = Math.max(0, dt || 0)
    const run = st === 'run', idle = st === 'idle'
    const speedK = run ? (1 + storm * 1.35) : idle ? 0.35 : 0
    if (speedK > 0) {
      flowPhase += (dts > 0 ? dts : 0.016) * speedK
      for (const d of drums) d.rotation.x += dts * 1.25 * speedK
      bandMat.map.offset.y = (bandMat.map.offset.y - dts * 0.14 * speedK) % 1
      screw.rotation.z += dts * 2.4 * (run ? 1 + storm * 0.9 : 0.35)
      wUp.map.offset.x = (flowPhase * 0.055) % 1
      wDn.map.offset.x = (flowPhase * 0.085) % 1
      wRec.map.offset.y = (flowPhase * 0.12) % 1
    }
    wUpMesh.position.y = WL + Math.min(0.28, storm * 0.22) + (speedK > 0 ? Math.sin(t * (2.2 + storm * 1.5)) * (0.006 + 0.015 * storm) : 0)
    sprayMesh.visible = run
    if (run) sprayMat.opacity = (0.24 + 0.14 * Math.sin(t * 9)) * (1 + storm * 0.35)
    if (st === 'fault') blinkRed(lamps, t)
  }
  return group
}
