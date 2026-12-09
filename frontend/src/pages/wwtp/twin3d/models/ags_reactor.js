// AGS（好氧颗粒污泥）反应池：4 格 SBR 式矩形池沿 X 排列，序批运行（进水 → 曝气 → 沉淀 → 滗水），4 格错开 1/4 周期。
// 每格一台旋转式滗水器（池底固定枢轴出水管 + 摇臂 + 浮筒堰槽，堰槽随液面升降并保持水平）、一根带电动阀的曝气下降管 + 池底曝气支管、
// 液位/DO 仪表；-Z 侧进水总管（每格电动进水阀），+Z 侧出水总管；-X 端 2 台鼓风机经空气总管（沿 +Z 墙内侧）供气。
// 隔墙顶走道 + +Z 悬挑走道 + 楼梯 + 黄色栏杆。水流 +X，操作面 +Z。
import * as THREE from 'three'
import { M } from '../core/materials.js'
import { PartBuilder } from '../core/builder.js'
import { std, pipe, pipeRun, flange, valve, railLine, stairs, cabinet, statusDriver, blinkRed, waterMat, waterPlane, plate, bubbles } from './_kit.js'
import { C, P } from '../core/palette.js'

// 不锈钢（场景无环境贴图，高金属度会发黑，这里用低金属度浅灰）
const SS = std(P.stainless, 0.38, 0.35)

export const meta = {
  type: 'ags_reactor',
  name: 'AGS反应池',
  refs: [
    '好氧颗粒污泥（AGS，如 Nereda®）工艺：SBR 式序批运行，单池内完成进水、曝气反应、沉淀、排水，颗粒污泥沉速快、沉淀时间短，常设 3–4 格交替运行',
    '旋转式滗水器：池底枢轴出水管 + 摇臂 + 浮筒式堰槽，排水时由电动推杆驱动堰槽随液面下降，非排水期停在最高水位以上',
    '池底微孔曝气支管由鼓风机经空气总管与各格下降管（电动调节阀）供气，各格设液位计与溶解氧仪控制周期',
  ],
  size: { w: 49.0, d: 26.0, h: 8.5 },
}

const sm = (f) => f * f * (3 - 2 * f)
const lerp = (a, b, f) => a + (b - a) * f

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder(), equip = []
  const X1 = 22, Z1 = 11, T = 0.4, H = 7.0, FL = 0.3
  const WL = 5.0, WH = 6.2, PARK = 6.8, PY = 1.2, L = 6.5, CYCLE = 60
  const WY = H + 0.08, yd = WY + 0.06
  const XA = [-21.6, -10.8, 0.2, 11.2], CW = 10.4, ZI = Z1 - T

  // ── 土建：底板、外墙、隔墙、压顶 ──
  pb.box(2 * X1, FL, 2 * Z1, 0, 0, 0, M.concreteDark)
  for (const s of [-1, 1]) { pb.box(2 * X1, H, T, 0, 0, s * (Z1 - T / 2), M.concrete); pb.box(2 * X1 + 0.1, 0.08, T + 0.1, 0, H, s * (Z1 - T / 2), M.concreteLight) }
  for (const s of [-1, 1]) { pb.box(T, H, 2 * ZI, s * (X1 - T / 2), 0, 0, M.concrete); pb.box(T + 0.1, 0.08, 2 * ZI, s * (X1 - T / 2), H, 0, M.concreteLight) }
  const XP = [-11, 0, 11]
  for (const x of XP) { pb.box(T, H - FL, 2 * ZI, x, FL, 0, M.concrete); pb.box(T + 0.1, 0.08, 2 * ZI, x, H, 0, M.concreteLight) }

  // ── 走道：隔墙顶 + +Z 悬挑走道 + 楼梯 + 栏杆 ──
  for (const x of XP) pb.box(1.2, 0.06, 2 * ZI, x, WY, 0, M.grating)
  const WZ0 = ZI, WZ1 = Z1 + 1.0
  pb.box(2 * X1 + 0.4, 0.06, WZ1 - WZ0, 0, WY, (WZ0 + WZ1) / 2, M.grating)
  pb.boxC(2 * X1 + 0.4, 0.2, 0.12, 0, WY - 0.1, WZ1 - 0.06, M.midGray)
  for (let x = -X1; x <= X1 + 0.01; x += 4) pb.box(0.14, WY - 0.2, 0.14, x, 0, WZ1 - 0.08, M.midGray)
  const SX = -9, SZ = WZ1 + 0.45
  const run = stairs(pb, SX, SZ, yd, 0.9, { dir: -1, axis: 'x' })
  const LX1 = SX - run, LX0 = LX1 - 1.0
  pb.box(1.0, 0.06, 1.0, (LX0 + LX1) / 2, WY, WZ1 + 0.5, M.grating)
  pb.box(0.12, WY, 0.12, LX0 + 0.06, 0, WZ1 + 0.94, M.midGray)
  railLine(pb, -X1 - 0.2, WZ1, LX0, WZ1, yd); railLine(pb, LX1, WZ1, X1 + 0.2, WZ1, yd)
  railLine(pb, LX0, WZ1, LX0, WZ1 + 1.0, yd); railLine(pb, LX0, WZ1 + 1.0, LX1, WZ1 + 1.0, yd)
  for (const s of [-1, 1]) railLine(pb, s * (X1 + 0.2), WZ0, s * (X1 + 0.2), WZ1, yd)
  const segs = [[-X1 + T, -11.6], [-10.4, -0.6], [0.6, 10.4], [11.6, X1 - T]]
  for (const [a, b] of segs) railLine(pb, a, WZ0, b, WZ0, yd, { toe: false })
  for (const x of XP) for (const s of [-1, 1]) railLine(pb, x + s * 0.6, -Z1 + 0.05, x + s * 0.6, WZ0, yd, { toe: false })
  railLine(pb, -X1 + 0.05, -Z1 + 0.05, X1 - 0.05, -Z1 + 0.05, H + 0.08)
  railLine(pb, X1 - 0.05, -Z1 + 0.05, X1 - 0.05, WZ0, H + 0.08)
  railLine(pb, -X1 + 0.05, -Z1 + 0.05, -X1 + 0.05, 9.6, H + 0.08)

  // ── 鼓风机基础 + 出风短管 + 空气总管（沿 +Z 墙内侧） ──
  const BXB = -24.1, BZ = [2.4, 6.4], AZ = ZI - 0.35, AY = 7.6
  pb.box(2.8, 0.2, 8.5, BXB, 0, 4.5, M.concreteLight)
  for (const z of BZ) { pipe(pb, [BXB, 1.85, z + 0.5], [BXB, 2.75, z + 0.5], 0.15, M.pipeBlue, 12); flange(pb, [BXB, 1.9, z + 0.5], 'y', 0.22, SS, 0.05) }
  const cx = XA.map((a) => a + CW / 2)
  pipeRun(pb, [[BXB, 2.75, BZ[0] + 0.5], [BXB, 2.75, AZ], [BXB, AY, AZ], [cx[3] + 0.5, AY, AZ]], 0.28, M.pipeBlue, 16)
  pb.cyl(0.3, 0.06, cx[3] + 0.5, AY, AZ, SS, 16, 0, 0, Math.PI / 2)

  // ── 每格：曝气下降管（电动阀）+ 池底曝气支管；滗水器枢轴出水管 + 支墩；进水支管（电动阀） ──
  const FZ = -Z1 - 1.3, EZ = Z1 + 0.45
  XA.forEach((xa, i) => {
    const xb = xa + CW, xc = cx[i], xp = xb - 0.7
    pipeRun(pb, [[xc, AY, AZ], [xc, AY, AZ - 0.75], [xc, 0.6, AZ - 0.75]], 0.15, M.pipeBlue, 12)
    valve(pb, [xc, AY, AZ - 0.4], 'z', 0.15, SS, M.motorBlue, { act: 'box' })
    pipe(pb, [xa + 0.8, 0.6, AZ - 0.75], [xb - 0.9, 0.6, AZ - 0.75], 0.12, M.pipeBlue, 10)
    for (const dx of [-3, 0, 3]) pipe(pb, [xc + dx, 0.55, AZ - 0.75], [xc + dx, 0.55, -ZI + 0.4], 0.08, M.pipeBlue, 8)
    pipe(pb, [xp, PY, -8.2], [xp, PY, EZ], 0.28, M.pipeGray, 16)
    for (const z of [-7.8, 0, 7.8]) pb.box(0.6, PY - FL, 0.6, xp, FL, z, M.concreteLight)
    const xf = xa + 1.2
    pipe(pb, [xf, PY, FZ], [xf, PY, -Z1], 0.22, M.pipeGray, 14)
    valve(pb, [xf, PY, -Z1 - 0.6], 'z', 0.22, SS, M.motorBlue, { act: 'box' })
  })
  // 进水总管（-Z）、出水总管（+Z），及管墩
  pipe(pb, [-25.5, PY, FZ], [XA[3] + 1.5, PY, FZ], 0.3, M.pipeGray, 16)
  flange(pb, [-25.5, PY, FZ], 'x', 0.42, SS, 0.06)
  pipeRun(pb, [[XA[0] + CW - 0.7, PY, EZ], [23.2, PY, EZ], [23.2, 0.05, EZ]], 0.3, M.pipeGray, 16)
  for (let x = -21; x <= 21; x += 6) { pb.box(0.5, PY - 0.3, 0.5, x, 0, FZ, M.concreteLight); if (x > -11) pb.box(0.5, PY - 0.3, 0.5, x + 1, 0, EZ, M.concreteLight) }

  // ── 控制柜 + 铭牌（挂在走道外沿下方） ──
  const lamps = cabinet(pb, group, -3.0, 0, 13.0, { face: '+z', w: 1.0, h: 1.9, d: 0.5 })
  plate(group, 'AGS 反应池', 4, WY - 0.6, WZ1 + 0.07, 3.6, 0.8, 0)
  pb.build(group)

  // ── 鼓风机 ──
  BZ.forEach((z, k) => {
    const g = new THREE.Group(); g.name = `${k + 1}#鼓风机`
    const p = new PartBuilder()
    p.box(1.3, 0.15, 2.2, 0, 0, 0, M.darkGray)
    p.box(1.1, 1.5, 2.0, 0, 0.15, 0, M.ivory)                       // 隔音罩
    p.boxC(0.8, 0.5, 0.02, 0, 0.6, 1.01, M.darkGray)                // 进风百叶
    p.boxC(0.4, 0.26, 0.02, 0, 1.3, 1.01, M.screen)                 // 触摸屏
    p.build(g)
    g.position.set(BXB, 0.2, z); group.add(g)
    equip.push({ key: `blower-${k + 1}`, category: '鼓风机', object: g, label: `${k + 1}#鼓风机` })
  })

  // ── 各格：水面、气泡、滗水器、仪表 ──
  const wBase = waterMat(C.waterNeutral, 0.88, 'rgba(255,255,255,0.2)'); wBase.map.repeat.set(3, 6)
  const CMIX = new THREE.Color(P.bioLight), CCLR = new THREE.Color(P.clarified)
  const cells = XA.map((xa, i) => {
    const xb = xa + CW, xc = cx[i], xp = xb - 0.7
    const mat = wBase.clone()
    const w = waterPlane(group, mat, CW - 0.02, 2 * ZI - 0.02, xc, WH, 0)
    const bub = bubbles(group, 80, { x0: xa + 0.4, x1: xb - 0.4, z0: -ZI + 0.4, z1: AZ - 1.0, y0: 0.7, y1: WH - 0.05 }, { r: 0.08, speed: 1.1, seed: 5 + i })
    // 滗水器：枢轴在 (xp, PY)，摇臂沿 -X，末端堰槽子组反向旋转保持水平
    const dec = new THREE.Group(); dec.name = `${i + 1}#滗水器`; dec.position.set(xp, PY, 0)
    { const p = new PartBuilder()
      for (const z of [-4, 4]) { pipe(p, [0, 0, z], [-L, 0, z], 0.16, SS, 12); p.cyl(0.36, 0.3, 0, 0, z, SS, 16, Math.PI / 2) }
      p.build(dec) }
    const sub = new THREE.Group(); sub.position.set(-L, 0, 0)
    { const p = new PartBuilder()
      p.boxC(0.6, 0.45, 14.4, 0, 0.05, 0, SS)                                       // 堰槽
      for (const s of [-1, 1]) p.boxC(0.32, 0.3, 13.6, s * 0.5, 0.1, 0, M.orange)     // 浮筒
      p.build(sub) }
    dec.add(sub); group.add(dec)
    equip.push({ key: `decanter-${i + 1}`, category: '阀门', object: dec, label: `${i + 1}#滗水器` })
    // 液位/DO 仪表（立杆 + 变送器 + 悬臂 + 探头，跨过空气总管）
    const ins = new THREE.Group(); ins.name = `${i + 1}#液位/DO 仪`
    { const p = new PartBuilder(), z0 = ZI + 0.15, zp = AZ - 0.45, ya = yd + 0.95
      p.cyl(0.04, 1.0, 0, yd + 0.5, z0, M.yellow, 8)
      p.box(0.3, 0.36, 0.16, 0, yd + 1.0, z0 + 0.1, M.yellow)
      p.boxC(0.06, 0.06, z0 - zp, 0, ya, (z0 + zp) / 2, M.yellow)
      p.cyl(0.03, ya - 5.3, 0, (ya + 5.3) / 2, zp, M.yellow, 8)
      p.build(ins) }
    ins.position.set(xc + 2.5, 0, 0); group.add(ins)
    equip.push({ key: `inst-${i + 1}`, category: '仪表', object: ins, label: `${i + 1}#液位/DO 仪` })
    return { w, mat, bub, dec, sub, tc: 0, off: i / 4 }
  })

  // 序批周期：进水 0–0.25 → 曝气 0.25–0.6 → 沉淀 0.6–0.75 → 滗水 0.75–1
  const phase = (u) => {
    if (u < 0.25) { const f = u / 0.25; return { lv: WL + (WH - WL) * sm(f), dy: f < 0.2 ? lerp(WL - 0.1, PARK, sm(f / 0.2)) : PARK, aer: false, clr: 1 - f } }
    if (u < 0.6) return { lv: WH, dy: PARK, aer: true, clr: 0 }
    if (u < 0.75) return { lv: WH, dy: PARK, aer: false, clr: (u - 0.6) / 0.15 }
    const f = (u - 0.75) / 0.25
    if (f < 0.12) return { lv: WH, dy: lerp(PARK, WH - 0.1, sm(f / 0.12)), aer: false, clr: 1 }
    const lv = WH - (WH - WL) * (f - 0.12) / 0.88
    return { lv, dy: lv - 0.1, aer: false, clr: 1 }
  }
  const apply = (c, dt, run) => {
    const ph = phase((c.tc / CYCLE + c.off) % 1)
    c.w.position.y = ph.lv
    const th = Math.asin(Math.max(-0.99, Math.min(0.99, (ph.dy - PY) / L)))
    c.dec.rotation.z = -th; c.sub.rotation.z = th
    c.mat.color.lerpColors(CMIX, CCLR, ph.clr)
    c.bub.update(dt, run && ph.aer)
  }
  for (const c of cells) apply(c, 0, false)

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 9.4, 0)
  group.userData.equip = equip
  const drv = statusDriver(group, lamps, opts.status || 'run')
  group.userData.animate = (t, dt, status) => {
    drv.set(status); const st = drv.get(), run = st === 'run'
    for (const c of cells) { if (run) c.tc += dt; apply(c, dt, run) }
    if (run) wBase.map.offset.set((t * 0.03) % 1, (t * 0.02) % 1)
    if (st === 'fault') blinkRed(lamps, t)
  }
  return group
}
