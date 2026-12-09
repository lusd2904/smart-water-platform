// 次氯酸钠消毒：折流式接触池（4 道导流隔墙形成 5 条串联廊道，保证接触时间）+ 进水电动阀 + 进水管投加点，
// 末廊道出水堰板 → 出水管；+X 侧防腐围堰内 2 台 NaClO 储罐 + 2 台隔膜计量泵（1 用 1 备）+ 卸料管 + 洗眼器，
// 投加管沿 -Z 墙外侧引至进水管；池顶 +Z 悬挑走道 + 楼梯 + 栏杆，出水口余氯分析仪、现场控制柜。水流总体 +X，操作面 +Z。
import * as THREE from 'three'
import { M } from '../core/materials.js'
import { PartBuilder } from '../core/builder.js'
import { std, pipe, pipeRun, flange, valve, railLine, stairs, cabinet, statusDriver, blinkRed, waterMat, waterPlane, plate, vTank, meteringPump } from './_kit.js'
import { C, P } from '../core/palette.js'

// 不锈钢（场景无环境贴图，高金属度会发黑，这里用低金属度浅灰）
const SS = std(P.stainless, 0.38, 0.35)
const PE = std(P.peWarm, 0.6, 0.0)          // NaClO 储罐（PE，淡黄）
const HYPO = std(P.violet, 0.45, 0.2)       // 次氯酸钠药液管（紫色色标）
const EPOXY = std(P.epoxy, 0.7, 0.0)       // 围堰环氧地坪

export const meta = {
  type: 'hypo_disinfect',
  name: '次氯酸钠消毒',
  refs: [
    '次氯酸钠消毒接触池：钢筋混凝土矩形池内设导流隔墙形成折流廊道，接触时间 ≥30 min（GB 50014），出水经堰板跌落至出水管',
    'NaClO 投加系统：PE 储罐置于防腐围堰内，隔膜计量泵 1 用 1 备，投加点设在接触池进水管，储罐设卸料管与液位计，旁设洗眼器',
    '出水口设在线余氯分析仪，按余氯反馈调节计量泵冲程/频率',
  ],
  size: { w: 24.1, d: 12.4, h: 4.7 },
}

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder(), equip = []
  const TX0 = -10, TX1 = 6, TZ = 5, T = 0.3, H = 3.0, FL = 0.3, WL = 2.5
  const WY = H + 0.08, yd = WY + 0.06, XI0 = TX0 + T, XI1 = TX1 - T, ZI = TZ - T, CXT = (TX0 + TX1) / 2

  // ── 接触池土建：底板、外墙、压顶、4 道导流隔墙（缺口交替） ──
  pb.box(TX1 - TX0, FL, 2 * TZ, CXT, 0, 0, M.concreteDark)
  for (const s of [-1, 1]) { pb.box(TX1 - TX0, H, T, CXT, 0, s * (TZ - T / 2), M.concrete); pb.box(TX1 - TX0 + 0.1, 0.08, T + 0.1, CXT, H, s * (TZ - T / 2), M.concreteLight) }
  for (const x of [TX0 + T / 2, TX1 - T / 2]) { pb.box(T, H, 2 * ZI, x, 0, 0, M.concrete); pb.box(T + 0.1, 0.08, 2 * ZI, x, H, 0, M.concreteLight) }
  const GAP = 1.2
  ;[[-3, 1], [-1, -1], [1, 1], [3, -1]].forEach(([z, g]) => {
    const a = g > 0 ? XI0 : XI0 + GAP, b = g > 0 ? XI1 - GAP : XI1
    pb.box(b - a, H - FL, 0.25, (a + b) / 2, FL, z, M.concreteLight)
  })
  // 末廊道出水堰板 + 出水管（出 +X 墙）
  const ZO = 3.9
  pb.box(0.08, WL - 0.05 - FL, ZI - 3.12, 4.6, FL, (3.12 + ZI) / 2, SS)
  pipeRun(pb, [[TX1, 1.0, ZO], [11.6, 1.0, ZO], [11.6, 0.05, ZO]], 0.3, M.pipeGray, 16)
  flange(pb, [TX1 + 0.05, 1.0, ZO], 'x', 0.42, SS, 0.06)
  pb.box(0.5, 0.7, 0.5, 9.0, 0, ZO, M.concreteLight)
  // 进水管（-X，入第 1 廊道）+ 电动阀
  const ZIN = -3.85, YIN = 1.6
  pipe(pb, [-12.2, YIN, ZIN], [TX0, YIN, ZIN], 0.25, M.pipeGray, 16)
  flange(pb, [TX0 - 0.05, YIN, ZIN], 'x', 0.36, SS, 0.06); flange(pb, [-12.2, YIN, ZIN], 'x', 0.36, SS, 0.06)
  pb.box(0.5, YIN - 0.25, 0.5, -11.9, 0, ZIN, M.concreteLight)

  // ── 走道（+Z 悬挑）、楼梯、栏杆 ──
  const WZ0 = ZI, WZ1 = TZ + 1.0
  pb.box(TX1 - TX0 + 0.4, 0.06, WZ1 - WZ0, CXT, WY, (WZ0 + WZ1) / 2, M.grating)
  pb.boxC(TX1 - TX0 + 0.4, 0.2, 0.12, CXT, WY - 0.1, WZ1 - 0.06, M.midGray)
  for (let x = TX0; x <= TX1 + 0.01; x += 2.5) pb.box(0.12, WY - 0.2, 0.12, x, 0, WZ1 - 0.08, M.midGray)
  const SX = -1, SZ = WZ1 + 0.45
  const run = stairs(pb, SX, SZ, yd, 0.9, { dir: -1, axis: 'x' })
  const LX1 = SX - run, LX0 = LX1 - 1.0
  pb.box(1.0, 0.06, 1.0, (LX0 + LX1) / 2, WY, WZ1 + 0.5, M.grating)
  pb.box(0.12, WY, 0.12, LX0 + 0.06, 0, WZ1 + 0.94, M.midGray)
  railLine(pb, TX0 - 0.2, WZ1, LX0, WZ1, yd); railLine(pb, LX1, WZ1, TX1 + 0.2, WZ1, yd)
  railLine(pb, LX0, WZ1, LX0, WZ1 + 1.0, yd); railLine(pb, LX0, WZ1 + 1.0, LX1, WZ1 + 1.0, yd)
  for (const x of [TX0 - 0.2, TX1 + 0.2]) railLine(pb, x, WZ0, x, WZ1, yd)
  railLine(pb, XI0, WZ0, XI1, WZ0, yd, { toe: false })
  railLine(pb, TX0 + 0.05, -TZ + 0.05, TX1 - 0.05, -TZ + 0.05, WY)
  for (const x of [TX0 + 0.05, TX1 - 0.05]) railLine(pb, x, -TZ + 0.05, x, WZ0, WY)

  // ── 防腐围堰（+X）：环氧地坪 + 挡墙 + 泵基础 ──
  const BX0 = 6.4, BX1 = 11.4, BZ0 = -5.2, BZ1 = 2.4
  pb.box(BX1 - BX0, 0.02, BZ1 - BZ0, (BX0 + BX1) / 2, 0, (BZ0 + BZ1) / 2, EPOXY)
  for (const z of [BZ0 + 0.075, BZ1 - 0.075]) pb.box(BX1 - BX0, 0.4, 0.15, (BX0 + BX1) / 2, 0, z, M.concrete)
  for (const x of [BX0 + 0.075, BX1 - 0.075]) pb.box(0.15, 0.4, BZ1 - BZ0 - 0.3, x, 0, (BZ0 + BZ1) / 2, M.concrete)
  const TXS = [7.9, 10.0], TZK = -3.6, TR = 0.95, PZ = 0.6, PY = 0.25
  pb.box(3.4, PY, 1.0, 8.95, 0, PZ, M.concreteLight)
  // 吸药管（储罐底 → 泵头）+ 手动阀
  for (const tx of TXS) { pipe(pb, [tx, PY + 0.21, TZK + TR - 0.02], [tx, PY + 0.21, PZ - 0.19], 0.04, HYPO, 8); valve(pb, [tx, PY + 0.21, TZK + TR + 0.45], 'z', 0.04, SS, M.red, { act: 'wheel' }) }
  // 出药管：泵出口立管 → 出药汇管 → 沿 -Z 墙外侧 → 进水管投加点
  const DXS = TXS, ZQ = PZ - 0.22, YD = 2.0, ZD = -TZ - 0.35, XINJ = -10.6   // 泵出口在泵头 -Z 侧
  for (const x of DXS) pipe(pb, [x, PY + 0.51, ZQ], [x, YD, ZQ], 0.035, HYPO, 8)
  pipeRun(pb, [[DXS[1], YD, ZQ], [6.7, YD, ZQ], [6.7, YD, ZD], [XINJ, YD, ZD], [XINJ, YD, ZIN], [XINJ, YIN + 0.25, ZIN]], 0.04, HYPO, 8)
  for (const x of [3, -1, -5, -9]) pb.box(0.06, YD - 0.04, 0.06, x, 0, ZD, M.midGray)
  // 卸料管（罐顶侧 → 围堰外快接口）
  pipeRun(pb, [[TXS[1] + TR, 2.6, TZK], [11.8, 2.6, TZK], [11.8, 1.0, TZK]], 0.05, HYPO, 10)
  flange(pb, [11.8, 0.98, TZK], 'y', 0.09, SS, 0.05)
  pb.box(0.1, 0.98, 0.1, 11.8, 0, TZK + 0.2, M.midGray)
  pipe(pb, [TXS[0] + TR - 0.02, 2.6, TZK], [TXS[1] - TR + 0.02, 2.6, TZK], 0.05, HYPO, 10)   // 两罐连通管
  // 洗眼器
  { const ex = 11.0, ez = 1.8
    pb.cyl(0.05, 1.0, ex, 0.5, ez, M.pipeGreen, 10)
    pb.cyl(0.24, 0.1, ex, 1.05, ez, M.pipeGreen, 16, 0, 0, 0, 0.12)
    pipeRun(pb, [[ex, 1.0, ez], [ex, 2.3, ez], [ex - 0.4, 2.3, ez]], 0.03, M.pipeGreen, 8)
    pb.cyl(0.16, 0.06, ex - 0.4, 2.24, ez, M.pipeGreen, 16, 0, 0, 0, 0.05) }

  // ── 控制柜 + 铭牌 ──
  const lamps = cabinet(pb, group, 2.2, 0, 6.6, { face: '+z', w: 1.0, h: 1.9, d: 0.5 })
  plate(group, '次氯酸钠消毒', 1.0, WY - 0.45, WZ1 + 0.07, 3.2, 0.6, 0)
  for (const tx of TXS) plate(group, 'NaClO', tx, 2.0, TZK + TR + 0.02, 0.8, 0.36, 0, { bg: C.labelBg })
  pb.build(group)

  // ── 水面（流动贴图） ──
  const wm = waterMat(C.clarified, 0.82); wm.map.repeat.set(4, 3)
  waterPlane(group, wm, XI1 - XI0, 2 * ZI, CXT, WL, 0)

  // ── NaClO 储罐 ──
  TXS.forEach((tx, k) => {
    const g = new THREE.Group(); g.name = `${k + 1}#次氯酸钠储罐`
    const p = new PartBuilder(); vTank(p, tx, TZK, TR, 2.8, PE, { y0: 0.02, top: 'dome', rings: 2, trim: SS, gauge: Math.PI * 0.75 }); p.build(g)
    group.add(g)
    equip.push({ key: `tank-${k + 1}`, category: '加药装置', object: g, label: `${k + 1}#次氯酸钠储罐` })
  })
  // ── 计量泵 ──
  TXS.forEach((tx, k) => {
    const g = new THREE.Group(); g.name = `${k + 1}#次氯酸钠计量泵${k ? '（备）' : ''}`
    const p = new PartBuilder(); meteringPump(p, 0, 0, 0, { s: 1 }); p.build(g)
    g.position.set(tx, PY, PZ); g.rotation.y = Math.PI / 2; group.add(g)   // 泵头朝 -Z（储罐侧）
    equip.push({ key: `pump-${k + 1}`, category: '加药泵', object: g, label: g.name })
  })
  // ── 余氯分析仪（走道上，取样管入出水区） ──
  const ana = new THREE.Group(); ana.name = '余氯分析仪'
  { const p = new PartBuilder(), x = 4.2, z = WZ1 - 0.35
    p.cyl(0.04, 1.2, x, yd + 0.6, z, M.midGray, 8)
    p.box(0.5, 0.7, 0.2, x, yd + 0.8, z, M.ivory)
    p.boxC(0.3, 0.2, 0.02, x, yd + 1.25, z + 0.11, M.screen)
    pipeRun(p, [[x + 0.2, yd + 0.9, z - 0.1], [x + 0.2, yd + 0.9, 4.2], [x + 0.2, WL - 0.6, 4.2]], 0.015, M.midGray, 6)
    p.build(ana) }
  group.add(ana)
  equip.push({ key: 'cl-analyzer', category: '仪表', object: ana, label: '余氯分析仪' })
  // ── 进水电动阀 ──
  const iv = new THREE.Group(); iv.name = '进水电动阀'
  { const p = new PartBuilder(); valve(p, [-11.3, YIN, ZIN], 'x', 0.25, SS, M.motorBlue, { act: 'box' }); p.build(iv) }
  group.add(iv)
  equip.push({ key: 'inlet-valve', category: '阀门', object: iv, label: '进水电动阀' })

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 5.0, 0)
  group.userData.equip = equip
  const drv = statusDriver(group, lamps, opts.status || 'run')
  group.userData.animate = (t, dt, status) => {
    drv.set(status); const st = drv.get()
    if (st === 'run') wm.map.offset.set((t * 0.06) % 1, (t * 0.015) % 1)
    if (st === 'fault') blinkRed(lamps, t)
  }
  return group
}
