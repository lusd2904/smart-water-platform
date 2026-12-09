// 膜格栅（MBR 前置精细格栅）：3 条渠道各一台内进流孔板格栅（不锈钢机架 + 孔板链带 + 顶部减速电机 + 喷淋冲洗），
// 渠前电动闸门、栅渣溜槽 → 无轴螺旋输送机 → 螺旋压榨机 → 渣斗，冲洗水泵、现场控制柜。水流 +X，操作走道在 +Z。
import * as THREE from 'three'
import { M } from '../core/materials.js'
import { PartBuilder } from '../core/builder.js'
import { std, pipe, pipeRun, flange, valve, railLine, stairs, cabinet, statusDriver, blinkRed, waterMat, waterPlane, plate, perfTex, screwGeo, centrifugalPump } from './_kit.js'
import { C, P } from '../core/palette.js'

// 不锈钢（场景无环境贴图，高金属度会发黑，这里用低金属度浅灰）
const SS = std(P.stainless, 0.38, 0.35)

export const meta = {
  type: 'membrane_screen',
  name: '膜格栅',
  refs: [
    '内进流孔板格栅（internal-feed / center-flow band screen）：污水从网框内侧进入，穿过 1–2 mm 孔板向两侧流出，栅渣被带到顶部冲洗卸入渣槽，MBR 预处理常用',
    '外形参照 HUBER RoK4、Hydro-Dyne / Ovivo 中心进流格栅：不锈钢机架高出渠顶，顶部罩壳 + 减速电机，喷淋冲洗管',
    '栅渣处理：无轴螺旋输送机 + 螺旋压榨机，压榨后入渣斗外运',
  ],
  size: { w: 18.4, d: 10.2, h: 5.8 },
}

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder()
  const H = 2.4, T = 0.4, FL = 0.3, WL = 1.8
  const X0 = -8, X1 = 8, ZI = 3.15, ZO = ZI + T, ZW = ZO + 1.0
  const CW = 1.8, ZC = [-2.1, 0, 2.1], XS = -0.9, TOP = 4.4
  const equip = []

  // ── 土建：底板、外墙、渠道隔墙、压顶 ──
  pb.box(X1 - X0, FL, 2 * ZO, 0, 0, 0, M.concreteDark)
  for (const s of [-1, 1]) pb.box(X1 - X0, H, T, 0, 0, s * (ZI + T / 2), M.concrete)
  for (const s of [-1, 1]) pb.box(T, H, 2 * ZI, s * (X1 - T / 2), 0, 0, M.concrete)
  for (const z of [-1.05, 1.05]) pb.box(8, H - FL, 0.3, -1, FL, z, M.concreteLight)
  for (const s of [-1, 1]) pb.box(X1 - X0 + 0.1, 0.08, T + 0.1, 0, H, s * (ZI + T / 2), M.concreteLight)
  for (const s of [-1, 1]) pb.box(T + 0.1, 0.08, 2 * ZI, s * (X1 - T / 2), H, 0, M.concreteLight)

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
    pb.boxC(0.22, 0.16, CW + 0.34, XG, H + 1.5, z, M.steel)
    pb.boxC(0.08, 1.1, CW - 0.06, XG, H + 0.5, z, M.pipeGray)
    pb.cyl(0.035, 1.0, XG, H + 2.0, z, M.chrome, 8)
    pb.boxC(0.34, 0.36, 0.32, XG, H + 1.76, z, M.motorBlue)
    pb.add(new THREE.TorusGeometry(0.15, 0.02, 6, 16), M.darkGray, XG + 0.22, H + 1.76, z, 0, Math.PI / 2, 0)
  }

  // ── 平台、走道、栏杆、楼梯 ──
  const UX0 = XS - 1.5, UX1 = XS - 0.6, DX0 = XS + 0.6, DX1 = XS + 2.9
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

  // ── 冲洗水泵 + 冲洗总管（到各台格栅顶部喷淋管） ──
  const PX = X0 - 1.0, PZ = ZO + 0.5
  pb.box(1.4, 0.15, 0.8, PX, 0, PZ, M.concreteLight)
  const XH = XS - 0.95
  pipeRun(pb, [[PX + 0.3, 0.85, PZ], [PX + 0.3, H + 0.4, PZ], [PX + 0.3, H + 0.4, ZO + 0.15], [XH, H + 0.4, ZO + 0.15], [XH, 5.0, ZO + 0.15], [XH, 5.0, -ZI]], 0.05, M.pipeBlue, 10)
  valve(pb, [PX + 0.3, 1.5, PZ], 'y', 0.06, M.steel, M.red, { act: 'wheel' })
  for (const z of ZC) { pipe(pb, [XH, 5.0, z], [XS - 0.75, 5.0, z], 0.035, M.pipeBlue, 8); valve(pb, [XH, 5.0, z + 0.35], 'z', 0.04, M.steel, M.red, { act: 'wheel' }) }

  // ── 无轴螺旋输送机（渠顶横贯）+ 落料溜槽 ──
  const XC = XS + 1.75, TY = H + 1.25, TL0 = -ZI + 0.1, TL1 = ZW + 1.1, TLen = TL1 - TL0, TZ = (TL0 + TL1) / 2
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

  // ── 控制柜（走道端头） ──
  const lamps = cabinet(pb, group, 7.0, yd, ZO + 0.3, { face: '+z', w: 0.8, h: 1.7, d: 0.42 })
  plate(group, '膜格栅间', X1 + 0.012, 1.45, -1.9, 2.6, 0.7, Math.PI / 2)
  pb.build(group)

  // ── 水面（格栅前浑水、格栅后水位略低） ──
  const wUp = waterMat(C.influent, 0.9, 'rgba(255,250,220,0.22)'); wUp.map.repeat.set(3, 2)
  const wDn = waterMat(C.influent, 0.85); wDn.map.repeat.set(3, 2)
  waterPlane(group, wUp, (XS - 0.6) - (X0 + T), 2 * ZI, ((X0 + T) + (XS - 0.6)) / 2, WL, 0)
  waterPlane(group, wDn, (X1 - T) - (XS + 0.6), 2 * ZI, ((XS + 0.6) + (X1 - T)) / 2, WL - 0.1, 0)

  // ── 3 台内进流孔板格栅（链带贴图上行） ──
  const bandMat = new THREE.MeshStandardMaterial({ map: perfTex(), roughness: 0.45, metalness: 0.55 }); bandMat.map.repeat.set(3, 7)
  ZC.forEach((z, i) => {
    const g = new THREE.Group(); g.name = `${i + 1}#膜格栅`; g.position.set(XS, 0, z)
    const p = new PartBuilder()
    for (const s of [-1, 1]) p.box(1.3, TOP - FL, 0.12, 0, FL, s * (CW / 2 - 0.06), SS)                 // 不锈钢侧板
    for (const sx of [-1, 1]) for (const s of [-1, 1]) p.box(0.08, TOP - H, 0.08, sx * 0.62, H, s * 0.84, M.steel) // 立柱
    p.box(1.5, 0.9, CW + 0.04, 0, TOP, 0, SS)                                                          // 顶罩
    p.box(1.56, 0.05, CW + 0.1, 0, TOP + 0.9, 0, M.steel)
    p.boxC(0.012, 0.42, CW * 0.55, 0.755, TOP + 0.45, 0, M.darkGray)                                       // 检修门
    p.box(0.44, 0.3, 0.42, -0.25, TOP + 0.95, 0, M.darkGray)                                                // 减速箱
    p.cyl(0.15, 0.48, -0.25, TOP + 1.1, 0.45, M.motorBlue, 16, Math.PI / 2)                                 // 电机
    p.cyl(0.16, 0.04, -0.25, TOP + 1.1, 0.7, M.darkGray, 16, Math.PI / 2)
    pipe(p, [0.75, TOP + 0.35, 0], [XC - XS - 0.12, TY + 0.48, 0], 0.22, SS, 4)                      // 栅渣溜槽
    p.boxC(0.05, 1.0, CW - 0.5, -0.58, 1.0, 0, M.darkGray)                                                  // 内进流口
    p.build(g)
    const band = new THREE.Mesh(new THREE.BoxGeometry(1.1, TOP - FL - 0.1, CW - 0.28), bandMat)
    band.position.set(0, FL + (TOP - FL - 0.1) / 2, 0); band.castShadow = true; g.add(band)
    group.add(g)
    equip.push({ key: `screen-${i + 1}`, category: '格栅机', object: g, label: `${i + 1}#膜格栅` })
  })

  // ── 螺旋压榨机（地面，接落料溜槽，出料到渣斗） ──
  const comp = new THREE.Group(); comp.name = '螺旋压榨机'
  { const p = new PartBuilder(), z = ZW + 0.9
    p.box(0.8, 0.5, 0.8, XC, 1.0, z, SS)
    for (const sx of [-1, 1]) for (const sz of [-1, 1]) p.box(0.07, 1.0, 0.07, XC + sx * 0.33, 0, z + sz * 0.33, M.steel)
    pipe(p, [XC + 0.1, 1.2, z], [XC + 2.55, 2.0, z], 0.2, SS, 18)
    pipe(p, [XC + 2.55, 2.0, z], [XC + 2.8, 1.25, z], 0.17, SS, 4)
    p.box(0.07, 1.6, 0.07, XC + 1.9, 0, z, M.steel)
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
  group.userData.animate = (t, dt, status) => {
    drv.set(status); const st = drv.get()
    if (st === 'run') {
      bandMat.map.offset.y = (bandMat.map.offset.y - dt * 0.12) % 1
      screw.rotation.z += dt * 2.4
      wUp.map.offset.x = (t * 0.05) % 1; wDn.map.offset.x = (t * 0.08) % 1
    }
    if (st === 'fault') blinkRed(lamps, t)
  }
  return group
}
