// 次氯酸钠接触消毒池：
// 5 道折流廊道接触消毒池（进水静态混合器 + 电动调节阀 + 穿孔配水墙 + 导流弯墩 + 碧青S形双向流动水纹 + 锯齿三角出水堰 + 余氯仪）
// + 东侧不锈钢防渗围堰（带格栅地沟、加强肋、冲淋洗眼器）内 3 台鲜明蓝色立式次钠储罐群（液位计、爬梯、卸料快接）
// + 计量加药撬装房（带钢化玻璃视窗、可去顶 roof、3台隔膜计量泵、脉冲阻尼器、背压阀组、PLC柜）。水流总体 +X，操作面 +Z。
import * as THREE from 'three'
import { M } from '../core/materials.js'
import { PartBuilder } from '../core/builder.js'
import { std, rng, pipe, pipeRun, flange, valve, railLine, stairs, cabinet, statusDriver, blinkRed, plate } from './_kit.js'
import { C, P } from '../core/palette.js'

// 不锈钢（场景无环境贴图，高金属度会发黑，用低金属度亮银灰）
const SS = std(0xcbd6e2, 0.32, 0.36)
// 参照图 3 同款鲜明工程蓝色立式次钠储罐（高亮钴蓝/工业蓝）
const TANK_BLUE = std(0x1b6ef3, 0.36, 0.08)
const HYPO = std(P.violet, 0.45, 0.2)           // 次氯酸钠加药管（紫色色标）
const EPOXY = std(0x2f5f6e, 0.6, 0.05)          // 围堰耐碱环氧地坪
const SKID_WALL = std(0xd8e2ec, 0.48, 0.12)     // 撬装房夹芯彩钢板
const SKID_FRAME = std(0x3a5574, 0.45, 0.35)    // 撬装房深蓝钢构框架
const ROOF_MAT = std(0x526e8e, 0.45, 0.25)

export const meta = {
  type: 'hypo_disinfect',
  name: '次氯酸钠消毒',
  refs: [
    '次氯酸钠接触消毒池：5 廊道折流接触池（接触时间 ≥30 min，GB 50014），穿孔花墙配水、导流弯角、锯齿不锈钢出水堰',
    '鲜明蓝色立式 NaClO 储罐群（3 台并联）置于不锈钢防渗围堰内，配液位视管、呼吸阀、槽车卸料快接口与紧急洗眼器',
    '一体化计量加药撬装房：钢结构撬装房带观察窗与检修顶盖，内置 3 台隔膜计量泵、脉冲阻尼器、稳压背压阀组及 PLC 柜',
  ],
  size: { w: 25.0, d: 12.6, h: 5.0 },
}

// 碧青折流廊道水纹材质（清澈亮青，带流向波纹，支持 ±X 双向滚动）
function aquaTex(base = '#249eb5', hi = 'rgba(215,252,255,0.28)') {
  const c = document.createElement('canvas'); c.width = c.height = 256; const g = c.getContext('2d')
  g.fillStyle = base; g.fillRect(0, 0, 256, 256)
  const rnd = rng(19), wrap = (fn) => { for (const ox of [-256, 0, 256]) for (const oy of [-256, 0, 256]) fn(ox, oy) }
  for (let i = 0; i < 150; i++) {
    const x = rnd() * 256, y = rnd() * 256, r = 8 + rnd() * 20, light = rnd() > 0.45
    g.fillStyle = light ? 'rgba(180,248,255,0.05)' : 'rgba(6,58,76,0.06)'
    wrap((ox, oy) => { g.beginPath(); g.ellipse(x + ox, y + oy, r * 1.9, r * 0.85, 0, 0, Math.PI * 2); g.fill() })
  }
  g.strokeStyle = hi; g.lineWidth = 1.5
  for (let i = 0; i < 72; i++) {
    const x = rnd() * 256, y = rnd() * 256, l = 14 + rnd() * 28
    wrap((ox, oy) => { g.beginPath(); g.moveTo(x + ox, y + oy); g.quadraticCurveTo(x + ox + l / 2, y + oy - 3.5, x + ox + l, y + oy); g.stroke() })
  }
  const t = new THREE.CanvasTexture(c); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.colorSpace = THREE.SRGBColorSpace; t.anisotropy = 4; return t
}

function makeAquaMat() {
  const map = aquaTex()
  map.repeat.set(3.5, 1.2)
  return new THREE.MeshStandardMaterial({ map, color: 0xffffff, roughness: 0.14, metalness: 0.1, transparent: true, opacity: 0.82, depthWrite: false })
}

function t293d01PerforatedWallGeometry(lowGpu) {
  const shape = new THREE.Shape()
  shape.moveTo(-0.85, -1.1); shape.lineTo(0.85, -1.1); shape.lineTo(0.85, 1.1); shape.lineTo(-0.85, 1.1); shape.closePath()
  const cols = lowGpu ? 4 : 6, rows = lowGpu ? 4 : 6
  for (let row = 0; row < rows; row++) for (let col = 0; col < cols; col++) {
    const hole = new THREE.Path()
    hole.absellipse(-0.64 + col * 1.28 / (cols - 1), -0.82 + row * 1.64 / (rows - 1), 0.065, 0.065, 0, Math.PI * 2, true)
    shape.holes.push(hole)
  }
  return new THREE.ExtrudeGeometry(shape, { depth: 0.08, bevelEnabled: false, curveSegments: lowGpu ? 5 : 8 })
}
function t293d01Builder(lowGpu) {
  const builder = new PartBuilder(), add = builder.add
  builder.add = function (geometry, ...args) {
    if (lowGpu) {
      const p = geometry.parameters
      if (geometry.type === 'CylinderGeometry') geometry = new THREE.CylinderGeometry(p.radiusTop, p.radiusBottom, p.height, Math.max(4, Math.floor(p.radialSegments * 0.32)), 1, p.openEnded, p.thetaStart, p.thetaLength)
      else if (geometry.type === 'SphereGeometry') geometry = new THREE.SphereGeometry(p.radius, Math.max(4, Math.floor(p.widthSegments * 0.32)), Math.max(3, Math.floor(p.heightSegments * 0.32)), p.phiStart, p.phiLength, p.thetaStart, p.thetaLength)
      else if (geometry.type === 'TorusGeometry') geometry = new THREE.TorusGeometry(p.radius, p.tube, 3, Math.max(6, Math.floor(p.tubularSegments * 0.32)), p.arc)
    }
    return add.call(this, geometry, ...args)
  }
  return builder
}

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const lowGpu = Boolean(opts.lowGpu || opts.engine?.lowGpu || opts.lowEnd)
  const detailSeg = lowGpu ? 12 : 28
  const pb = t293d01Builder(lowGpu), equip = []
  const t293d01Glass = new THREE.MeshStandardMaterial({ color: 0xb9edf0, roughness: 0.18, metalness: 0.04, transparent: true, opacity: 0.42, depthWrite: false, side: THREE.DoubleSide })
  const t293d01Electrode = std(0xa9b5c0, 0.32, 0.62)
  const TX0 = -11.6, TX1 = 3.6, TZ = 4.8, T = 0.3, H = 3.1, FL = 0.3, WL = 2.62
  const WY = H + 0.08, yd = WY + 0.06, XI0 = TX0 + T, XI1 = TX1 - T, ZI = TZ - T, CXT = (TX0 + TX1) / 2

  // ── 1. 折流接触消毒池土建：底板、外墙、加强壁柱、4 道交错导流隔墙（形成 5 条串联廊道） ──
  pb.box(TX1 - TX0 + 0.4, FL, 2 * TZ + 0.4, CXT, 0, 0, M.concreteDark)
  for (const s of [-1, 1]) {
    pb.box(TX1 - TX0, H, T, CXT, 0, s * (TZ - T / 2), M.concrete)
    pb.box(TX1 - TX0 + 0.12, 0.1, T + 0.12, CXT, H, s * (TZ - T / 2), M.concreteLight)
    for (let x = TX0 + 1.5; x < TX1 - 1; x += 3.0) pb.box(0.26, H - 0.15, 0.14, x, 0, s * (TZ + 0.06), M.concreteDark)
  }
  for (const x of [TX0 + T / 2, TX1 - T / 2]) {
    pb.box(T, H, 2 * ZI, x, 0, 0, M.concrete)
    pb.box(T + 0.12, 0.1, 2 * ZI, x, H, 0, M.concreteLight)
  }

  // 4 道交错导流隔墙（位于 z = -2.7, -0.9, 0.9, 2.7，产生 5 条 1.6m 净宽折流廊道）
  const GAP = 1.45
  const baffleZ = [[-2.7, 1], [-0.9, -1], [0.9, 1], [2.7, -1]]
  baffleZ.forEach(([z, g]) => {
    const a = g > 0 ? XI0 : XI0 + GAP
    const b = g > 0 ? XI1 - GAP : XI1
    pb.box(b - a, H - FL, 0.24, (a + b) / 2, FL, z, M.concreteLight)
    pb.box(b - a + 0.06, 0.07, 0.3, (a + b) / 2, H - 0.02, z, M.concreteDark)
    // 缺口端部导流圆弧墩（消除回水死区）
    const endX = g > 0 ? b : a
    pb.cyl(0.14, H - FL, endX, (H + FL) / 2, z, M.concreteLight, 12)
  })

  // 第 1 廊道入口穿孔配水整流栅 + 末廊道锯齿形不锈钢三角出水堰 + 出水集水槽
  pb.add(t293d01PerforatedWallGeometry(lowGpu), SS, XI0 + 0.62, (WL + FL) / 2, -3.6, 0, Math.PI / 2, 0)
  for (const z of [-4.48, -2.72]) pb.box(0.12, WL - FL + 0.08, 0.12, XI0 + 0.62, FL + (WL - FL) / 2, z, SS)
  for (const y of [FL + 0.04, WL - 0.04]) pb.box(0.12, 0.08, 1.76, XI0 + 0.62, y, -3.6, SS)
  const ZO = 3.65
  // 出水集水槽 + 锯齿堰板
  pb.box(0.08, WL - 0.04 - FL, ZI - 2.85, 2.1, FL, (2.85 + ZI) / 2, SS)
  for (let z = 2.95; z < ZI - 0.1; z += 0.22) pb.boxC(0.05, 0.12, 0.1, 2.1, WL - 0.04, z, SS, Math.PI / 4, 0, 0)
  pipeRun(pb, [[TX1, 1.1, ZO], [4.1, 1.1, ZO], [4.1, 0.35, ZO], [4.1, 0.35, 5.7], [12.8, 0.35, 5.7]], 0.28, M.pipeGray, 16)
  flange(pb, [TX1 + 0.05, 1.1, ZO], 'x', 0.4, SS, 0.06)

  // 进水管（-X，入第 1 廊道）+ 管道静态混合器
  const ZIN = -3.65, YIN = 1.65
  pipe(pb, [-13.2, YIN, ZIN], [TX0, YIN, ZIN], 0.25, M.pipeGray, 16)
  flange(pb, [TX0 - 0.05, YIN, ZIN], 'x', 0.36, SS, 0.06)
  flange(pb, [-13.2, YIN, ZIN], 'x', 0.36, SS, 0.06)
  pb.box(0.5, YIN - 0.25, 0.5, -12.9, 0, ZIN, M.concreteLight)
  // 静态混合器段（加厚不锈钢筒体 + 法兰，紧接投加点下游）
  pb.cyl(0.32, 1.1, -11.1, YIN, ZIN, SS, 16, 0, 0, Math.PI / 2)
  flange(pb, [-11.65, YIN, ZIN], 'x', 0.38, SS, 0.05); flange(pb, [-10.55, YIN, ZIN], 'x', 0.38, SS, 0.05)

  // ── 2. 接触池走道（+Z 悬挑）+ 横跨检查桥 + 钢梯 + 黄色安全护栏 ──
  const WZ0 = ZI, WZ1 = TZ + 1.05
  pb.box(TX1 - TX0 + 0.4, 0.06, WZ1 - WZ0, CXT, WY, (WZ0 + WZ1) / 2, M.grating)
  pb.boxC(TX1 - TX0 + 0.4, 0.2, 0.12, CXT, WY - 0.1, WZ1 - 0.06, M.midGray)
  for (let x = TX0; x <= TX1 + 0.01; x += 2.5) pb.box(0.12, WY - 0.2, 0.12, x, 0, WZ1 - 0.08, M.midGray)
  // 横跨 5 道廊道的中间检修桥（x = -4.0）
  pb.box(1.0, 0.06, 2 * TZ, -4.0, WY, 0, M.grating)
  railLine(pb, -4.5, -TZ + 0.1, -4.5, WZ0, yd)
  railLine(pb, -3.5, -TZ + 0.1, -3.5, WZ0, yd)
  // 钢梯（+Z 侧）
  const SX = -2.2, SZ = WZ1 + 0.45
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

  // ── 3. 不锈钢防渗围堰（东侧后半：x 4.6~12.2, z -5.2~0.5） + 鲜明蓝色次钠储罐群（3 台） ──
  const BX0 = 4.6, BX1 = 12.2, BZ0 = -5.2, BZ1 = 0.45
  // 围堰环氧底板 + 银亮不锈钢围堰墙 + 外部加强肋 + 顶部翻边 + 安全黄警示踢脚 + 内部防滑踏步格栅
  pb.box(BX1 - BX0, 0.04, BZ1 - BZ0, (BX0 + BX1) / 2, 0, (BZ0 + BZ1) / 2, EPOXY)
  for (const z of [BZ0 + 0.06, BZ1 - 0.06]) {
    pb.box(BX1 - BX0, 0.48, 0.12, (BX0 + BX1) / 2, 0, z, SS)
    pb.box(BX1 - BX0 + 0.06, 0.05, 0.18, (BX0 + BX1) / 2, 0.48, z, SS)
    pb.box(BX1 - BX0, 0.06, 0.02, (BX0 + BX1) / 2, 0.41, z + Math.sign(z - (BZ0 + BZ1) / 2) * 0.065, M.railing)
  }
  for (const x of [BX0 + 0.06, BX1 - 0.06]) {
    pb.box(0.12, 0.48, BZ1 - BZ0 - 0.24, x, 0, (BZ0 + BZ1) / 2, SS)
    pb.box(0.18, 0.05, BZ1 - BZ0, x, 0.48, (BZ0 + BZ1) / 2, SS)
  }
  for (let x = BX0 + 0.8; x <= BX1 - 0.6; x += 1.5) for (const z of [BZ0 - 0.04, BZ1 + 0.04]) pb.box(0.08, 0.46, 0.08, x, 0, z, SS)
  // 围堰内巡检格栅通道（储罐前侧）
  pb.box(BX1 - BX0 - 0.5, 0.06, 0.85, (BX0 + BX1) / 2, 0.08, -0.35, M.grating)
  // 冲淋洗眼器（不锈钢围堰角）
  {
    const ex = 11.75, ez = -0.15
    pb.cyl(0.05, 1.0, ex, 0.54, ez, M.pipeGreen, 10)
    pb.cyl(0.24, 0.1, ex, 1.09, ez, M.pipeGreen, 14, 0, 0, 0, 0.12)
    pipeRun(pb, [[ex, 1.05, ez], [ex, 2.3, ez], [ex - 0.4, 2.3, ez]], 0.03, M.pipeGreen, 8)
    pb.cyl(0.16, 0.06, ex - 0.4, 2.24, ez, M.pipeGreen, 14, 0, 0, 0, 0.05)
  }

  // 3 台立式储罐位置
  const TXS = [5.95, 8.25, 10.55], TZK = -2.85, TR = 0.88, TH = 2.85
  // 罐顶平衡呼吸连通管 + 槽车卸料快接站
  pipe(pb, [TXS[0], TH + 0.45, TZK], [TXS[2], TH + 0.45, TZK], 0.045, HYPO, 8)
  for (const tx of TXS) pipe(pb, [tx, TH + 0.25, TZK], [tx, TH + 0.45, TZK], 0.04, HYPO, 8)
  pipeRun(pb, [[TXS[2] + TR, 2.4, TZK], [12.55, 2.4, TZK], [12.55, 0.95, TZK]], 0.05, HYPO, 10)
  flange(pb, [12.55, 0.93, TZK], 'y', 0.09, SS, 0.05)
  pb.box(0.12, 0.95, 0.12, 12.55, 0, TZK + 0.2, SS)

  // ── 4. 计量加药撬装房（东侧前半：x 4.6~12.2, z 1.15~5.15，带玻璃视窗 + 可去顶 roof） ──
  const SX0 = 4.6, SX1 = 12.2, SZ0 = 1.15, SZ1 = 5.15, SH = 3.25
  const SCX = (SX0 + SX1) / 2, SCZ = (SZ0 + SZ1) / 2, SW = SX1 - SX0, SD = SZ1 - SZ0
  // 不锈钢重型撬装槽钢底座
  pb.box(SW + 0.2, 0.22, SD + 0.2, SCX, 0, SCZ, SS)
  pb.box(SW, 0.04, SD, SCX, 0.22, SCZ, EPOXY)
  const SY0 = 0.26
  // 钢构角柱 + 围护墙（enclosure）+ 大视窗玻璃（始终可见内部计量泵组）
  const enclosure = new THREE.Group(); enclosure.name = 'enclosure'; enclosure.userData.enclosure = true; group.add(enclosure)
  const ep = t293d01Builder(lowGpu)
  // 四角立柱及中柱
  for (const x of [SX0 + 0.1, SCX, SX1 - 0.1]) for (const z of [SZ0 + 0.1, SZ1 - 0.1]) ep.box(0.18, SH, 0.18, x, SY0, z, SKID_FRAME)
  // 顶部圈梁 + 屋架横梁
  for (const z of [SZ0 + 0.1, SZ1 - 0.1]) ep.boxC(SW, 0.18, 0.18, SCX, SY0 + SH - 0.09, z, SKID_FRAME)
  for (const x of [SX0 + 0.1, SCX, SX1 - 0.1]) ep.boxC(0.16, 0.16, SD, x, SY0 + SH - 0.08, SCZ, SKID_FRAME)
  // -Z 背墙（半高彩钢板 + 通风百叶窗）与 +X 端墙（全高彩钢板 + 门）
  ep.box(SW - 0.2, SH - 0.18, 0.1, SCX, SY0, SZ0 + 0.08, SKID_WALL)
  ep.box(0.1, SH - 0.18, SD - 0.2, SX1 - 0.08, SY0, SCZ, SKID_WALL)
  // +Z 正立面与 -X 侧：下部矮裙墙（0.75m）+ 大面积透明钢化玻璃观察视窗
  ep.box(SW - 0.2, 0.72, 0.1, SCX, SY0, SZ1 - 0.08, SKID_WALL)
  ep.box(0.1, 0.72, SD - 0.2, SX0 + 0.08, SY0, SCZ, SKID_WALL)
  ep.boxC(SW - 0.4, SH - 0.95, 0.03, SCX, SY0 + 0.72 + (SH - 0.95) / 2, SZ1 - 0.08, M.glass)
  ep.boxC(0.03, SH - 0.95, SD - 0.4, SX0 + 0.08, SY0 + 0.72 + (SH - 0.95) / 2, SCZ, M.glass)
  // 观察窗不锈钢框边条
  ep.boxC(SW - 0.3, 0.06, 0.12, SCX, SY0 + 0.74, SZ1 - 0.08, SS)
  ep.boxC(0.12, 0.06, SD - 0.3, SX0 + 0.08, SY0 + 0.74, SCZ, SS)
  ep.build(enclosure)

  // 撬装房屋顶（roof 标记：选中去顶自动隐藏）
  const roofGroup = new THREE.Group(); roofGroup.name = 'roof'; roofGroup.userData.roof = true
  const rp = t293d01Builder(lowGpu)
  rp.box(SW + 0.35, 0.12, SD + 0.35, SCX, SY0 + SH, SCZ, ROOF_MAT)
  rp.box(SW + 0.4, 0.05, 0.12, SCX, SY0 + SH + 0.12, SZ1 + 0.12, SS)
  // 四角吊装耳环
  for (const x of [SX0 + 0.2, SX1 - 0.2]) for (const z of [SZ0 + 0.2, SZ1 - 0.2]) rp.cyl(0.08, 0.18, x, SY0 + SH + 0.2, z, SS, 8)
  rp.build(roofGroup)
  group.add(roofGroup)

  // 撬装房内：3 台计量泵基础与精密管道阀组（吸药汇管 + 脉冲阻尼器 + 背压/安全阀 + 穿房出药管）
  const PUMPS_X = [6.1, 7.8, 9.5], PZ = 2.85, PY = SY0 + 0.18
  pb.box(5.0, 0.18, 1.3, 7.8, SY0, PZ, SS)                        // 撬内泵底座
  // 从 3 台储罐底部经吸药管 + 手动球阀引至撬装房吸药总管
  pipe(pb, [TXS[0], 0.45, -1.05], [TXS[2], 0.45, -1.05], 0.045, HYPO, 8)
  for (const tx of TXS) {
    pipe(pb, [tx, 0.45, TZK + TR - 0.02], [tx, 0.45, -1.05], 0.04, HYPO, 8)
    valve(pb, [tx, 0.45, -1.45], 'z', 0.04, SS, M.red, { act: 'wheel' })
  }
  pipeRun(pb, [[8.25, 0.45, -1.05], [8.25, 0.45, 1.65], [PUMPS_X[0], 0.45, 1.65]], 0.045, HYPO, 8)
  pipe(pb, [PUMPS_X[0], 0.45, 1.65], [PUMPS_X[2], 0.45, 1.65], 0.045, HYPO, 8)

  const doserHeads = []
  PUMPS_X.forEach((px, i) => {
    // 吸药支管入泵头（-Z 侧）
    pipeRun(pb, [[px, 0.45, 1.65], [px, PY + 0.21, 1.65], [px, PY + 0.21, PZ - 0.18]], 0.03, HYPO, 8)
    // 出药立管 + 脉冲阻尼器 + 汇流总管
    pipe(pb, [px, PY + 0.51, PZ - 0.22], [px, 1.85, PZ - 0.22], 0.03, HYPO, 8)
    pb.cyl(0.08, 0.34, px + 0.25, 1.98, PZ - 0.22, M.ivory, 12)
    pb.add(new THREE.SphereGeometry(0.08, 12, 8, 0, Math.PI * 2, 0, Math.PI / 2), M.ivory, px + 0.25, 2.15, PZ - 0.22)
    pipe(pb, [px, 1.85, PZ - 0.22], [px + 0.25, 1.85, PZ - 0.22], 0.02, SS, 6)
    valve(pb, [px, 1.45, PZ - 0.22], 'y', 0.03, SS, M.red, { act: 'wheel' })
    // 泵吸入口 Y 型过滤器、透明校准柱及带弹簧帽的背压/安全阀。
    pb.add(new THREE.CylinderGeometry(0.065, 0.065, 0.16, lowGpu ? 6 : 10), SS, px - 0.36, 0.82, PZ - 0.22, 0, 0, Math.PI / 2)
    pipe(pb, [px - 0.36, 0.82, PZ - 0.22], [px - 0.5, 0.62, PZ - 0.22], 0.025, SS, lowGpu ? 5 : 8)
    pb.cyl(0.11, 0.62, px + 0.48, 1.08, PZ + 0.36, t293d01Glass, lowGpu ? 6 : 10)
    pb.cyl(0.12, 0.04, px + 0.48, 1.4, PZ + 0.36, SS, lowGpu ? 6 : 10)
    for (let mark = 0; mark < (lowGpu ? 3 : 6); mark++) pb.boxC(0.11, 0.012, 0.012, px + 0.56, 0.86 + mark * 0.085, PZ + 0.36, M.darkGray)
    valve(pb, [px + 0.28, 1.8, PZ - 0.22], 'y', 0.05, SS, M.red, { act: 'box' })
    pb.cyl(0.055, 0.18, px + 0.28, 2.0, PZ - 0.22, M.darkGray, lowGpu ? 6 : 10)
    doserHeads.push(new THREE.Vector3(px, PY + 0.21, PZ - 0.25))
  })
  // 出药汇管 → 穿出撬装房（经接触池与围堰间通道 x=4.3）→ 沿接触池 -Z 侧外墙管架 → 进水端静态混合器投加点
  const XINJ = -11.1, ZD = -TZ - 0.35, YD = 2.05
  pipeRun(pb, [[PUMPS_X[2], 1.85, PZ - 0.22], [4.3, 1.85, PZ - 0.22], [4.3, YD, ZD], [XINJ, YD, ZD], [XINJ, YD, ZIN], [XINJ, YIN + 0.28, ZIN]], 0.04, HYPO, 8)
  for (const x of [3.0, -1.0, -5.0, -9.0]) pb.box(0.06, YD - 0.04, 0.06, x, 0, ZD, M.midGray)

  // 房内东端 PLC 柜（与外侧主控柜配合）
  pb.box(0.7, 1.7, 0.45, SX1 - 0.65, SY0, PZ + 0.1, M.ivory)
  pb.boxC(0.32, 0.24, 0.02, SX1 - 0.88, SY0 + 1.15, PZ + 0.33, M.screen)

  // ── 现场电解次氯酸钠制备撬：溶盐、软水、稀盐水、电解与排氢 ──
  const t293d01Generation = new THREE.Group(); t293d01Generation.name = '现场电解次氯酸钠制备撬'
  const t293d01Pb = t293d01Builder(lowGpu)
  const t293d01SkidX0 = 5.05, t293d01SkidX1 = 11.78, t293d01SkidZ = 4.25
  t293d01Pb.box(t293d01SkidX1 - t293d01SkidX0, 0.12, 1.05, (t293d01SkidX0 + t293d01SkidX1) / 2, 0.42, t293d01SkidZ, SS)
  // 工业盐溶解箱与锥形底斗。
  t293d01Pb.box(0.86, 0.78, 0.82, 5.58, 1.0, t293d01SkidZ, M.ivory)
  t293d01Pb.boxC(0.92, 0.08, 0.88, 5.58, 1.44, t293d01SkidZ, SS)
  t293d01Pb.add(new THREE.CylinderGeometry(0.28, 0.12, 0.42, lowGpu ? 8 : 14), M.ivory, 5.58, 0.55, t293d01SkidZ)
  t293d01Pb.cyl(0.045, 0.5, 5.58, 1.7, t293d01SkidZ, SS, lowGpu ? 6 : 10)
  t293d01Pb.cyl(0.16, 0.08, 5.58, 1.96, t293d01SkidZ, M.darkGray, lowGpu ? 6 : 10)
  // 双罐软水器与过滤器，顶部多路阀和底部树脂罐脚座。
  for (const x of [6.55, 7.22]) {
    t293d01Pb.cyl(0.24, 1.05, x, 1.0, t293d01SkidZ, t293d01Glass, lowGpu ? 8 : 14)
    t293d01Pb.add(new THREE.SphereGeometry(0.24, lowGpu ? 8 : 14, lowGpu ? 4 : 6, 0, Math.PI * 2, 0, Math.PI / 2), SS, x, 1.52, t293d01SkidZ)
    t293d01Pb.cyl(0.11, 0.15, x, 1.6, t293d01SkidZ, M.motorBlue, lowGpu ? 6 : 10)
    t293d01Pb.boxC(0.42, 0.07, 0.42, x, 0.48, t293d01SkidZ, SS)
  }
  pipeRun(t293d01Pb, [[5.58, 1.48, t293d01SkidZ], [6.25, 1.48, t293d01SkidZ], [6.25, 1.38, t293d01SkidZ]], 0.028, M.pipeBlue, lowGpu ? 5 : 8)
  pipeRun(t293d01Pb, [[6.55, 1.58, t293d01SkidZ], [7.22, 1.58, t293d01SkidZ], [7.68, 1.58, t293d01SkidZ]], 0.025, M.pipeBlue, lowGpu ? 5 : 8)
  // 软水出口盐水过滤器，滤芯筒体可透视并带进出口法兰。
  t293d01Pb.cyl(0.095, 0.48, 7.66, 1.16, t293d01SkidZ, t293d01Glass, lowGpu ? 6 : 10)
  t293d01Pb.cyl(0.14, 0.045, 7.66, 1.42, t293d01SkidZ, SS, lowGpu ? 6 : 10)
  t293d01Pb.cyl(0.14, 0.045, 7.66, 0.9, t293d01SkidZ, SS, lowGpu ? 6 : 10)
  // 透明稀盐水计量罐与液位刻度。
  t293d01Pb.cyl(0.29, 1.18, 7.95, 1.0, t293d01SkidZ, t293d01Glass, lowGpu ? 8 : 14)
  t293d01Pb.cyl(0.3, 0.06, 7.95, 1.59, t293d01SkidZ, SS, lowGpu ? 8 : 14)
  t293d01Pb.cyl(0.3, 0.06, 7.95, 0.41, t293d01SkidZ, SS, lowGpu ? 8 : 14)
  for (let mark = 0; mark < (lowGpu ? 3 : 6); mark++) t293d01Pb.boxC(0.12, 0.018, 0.018, 8.23, 0.58 + mark * 0.16, t293d01SkidZ, M.darkGray)
  // 透明电解槽壳体内可见钛电极片阵列与循环冷却盘管。
  t293d01Pb.box(1.45, 1.0, 0.82, 9.45, 1.12, t293d01SkidZ, t293d01Glass)
  for (let plateIndex = 0; plateIndex < (lowGpu ? 5 : 9); plateIndex++) {
    const x = 8.88 + plateIndex * (1.14 / (lowGpu ? 4 : 8))
    t293d01Pb.boxC(0.035, 0.72, 0.58, x, 1.15, t293d01SkidZ, t293d01Electrode)
    t293d01Pb.boxC(0.04, 0.08, 0.08, x, 1.56, t293d01SkidZ, M.red)
  }
  pipeRun(t293d01Pb, [[8.7, 1.72, t293d01SkidZ - 0.32], [8.7, 1.86, t293d01SkidZ - 0.32], [10.2, 1.86, t293d01SkidZ - 0.32], [10.2, 1.72, t293d01SkidZ - 0.32]], 0.022, M.pipeGreen, lowGpu ? 5 : 8)
  pipeRun(t293d01Pb, [[7.95, 0.82, t293d01SkidZ + 0.35], [8.55, 0.82, t293d01SkidZ + 0.35], [8.55, 1.0, t293d01SkidZ]], 0.028, M.pipeBlue, lowGpu ? 5 : 8)
  // 高频直流整流柜及通风百叶、状态灯和操作屏。
  t293d01Pb.box(0.76, 1.72, 0.72, 10.63, 1.28, t293d01SkidZ, M.ivory)
  t293d01Pb.boxC(0.58, 1.42, 0.018, 10.63, 1.28, t293d01SkidZ + 0.37, M.gray)
  for (let vent = 0; vent < (lowGpu ? 3 : 7); vent++) t293d01Pb.boxC(0.5, 0.026, 0.025, 10.63, 0.78 + vent * 0.08, t293d01SkidZ + 0.39, SS)
  t293d01Pb.boxC(0.26, 0.18, 0.028, 10.63, 1.72, t293d01SkidZ + 0.39, M.screen)
  for (let lamp = 0; lamp < 3; lamp++) t293d01Pb.cyl(0.035, 0.025, 10.48 + lamp * 0.14, 1.49, t293d01SkidZ + 0.4, lamp === 0 ? M.pipeGreen : M.yellow, lowGpu ? 5 : 8, Math.PI / 2)
  // 气液分离器、水封阻火器与两路独立排氢风机/立管。
  for (const x of [11.1, 11.58]) {
    t293d01Pb.cyl(0.14, 0.56, x, 1.05, t293d01SkidZ, t293d01Glass, lowGpu ? 8 : 12)
    t293d01Pb.cyl(0.16, 0.05, x, 1.34, t293d01SkidZ, SS, lowGpu ? 8 : 12)
    t293d01Pb.cyl(0.12, 0.07, x, 0.76, t293d01SkidZ, SS, lowGpu ? 8 : 12)
    t293d01Pb.cyl(0.13, 0.12, x, 1.55, t293d01SkidZ, M.motorBlue, lowGpu ? 6 : 10)
    pipeRun(t293d01Pb, [[x, 1.58, t293d01SkidZ], [x, 1.85, t293d01SkidZ], [x, 1.85, t293d01SkidZ + 0.26], [x, 0.74, t293d01SkidZ + 0.26]], 0.025, SS, lowGpu ? 5 : 8)
    pipeRun(t293d01Pb, [[x, 1.56, t293d01SkidZ], [x, 2.65, t293d01SkidZ], [x, 4.35, t293d01SkidZ]], 0.035, M.darkGray, lowGpu ? 5 : 8)
    t293d01Pb.add(new THREE.CylinderGeometry(0.09, 0.09, 0.08, lowGpu ? 6 : 10), M.motorBlue, x, 2.62, t293d01SkidZ)
    t293d01Pb.boxC(0.24, 0.06, 0.24, x, 4.39, t293d01SkidZ, SS)
  }
  pipeRun(t293d01Pb, [[8.15, 1.45, t293d01SkidZ], [8.65, 1.45, t293d01SkidZ]], 0.026, M.pipeBlue, lowGpu ? 5 : 8)
  t293d01Pb.build(t293d01Generation)
  group.add(t293d01Generation)
  equip.push({ key: 'hypo-generation-skid', category: '次氯酸钠发生器', object: t293d01Generation, label: t293d01Generation.name })

  // ── 5. 主控制柜 + 铭牌 ──
  const lamps = cabinet(pb, group, 1.6, 0, 6.45, { face: '+z', w: 1.0, h: 1.9, d: 0.5 })
  plate(group, '次氯酸钠消毒', -1.2, WY - 0.45, WZ1 + 0.07, 3.2, 0.6, 0)
  plate(group, '计量加药撬装房', SCX - 0.6, SY0 + SH - 0.38, SZ1 + 0.02, 2.8, 0.48, 0)
  for (const tx of TXS) plate(group, 'NaClO', tx, 2.1, TZK + TR + 0.02, 0.82, 0.34, 0)
  pb.build(group)

  // ── 6. 清晰多道折流廊道碧青水纹（S 型反向双向流动，仅 2 个 Mesh） ──
  const wmOdd = makeAquaMat()
  const wmEven = makeAquaMat()
  const cw = (2 * ZI - 4 * 0.24) / 5
  const laneZ = [-3.62, -1.81, 0, 1.81, 3.62]
  const mergeLanes = (indices, mat) => {
    const p = t293d01Builder(lowGpu)
    for (const idx of indices) {
      const g = new THREE.PlaneGeometry(XI1 - XI0, cw + 0.06)
      g.rotateX(-Math.PI / 2)
      p.add(g, mat, CXT, WL, laneZ[idx])
    }
    const g2 = new THREE.Group(); p.build(g2, { cloneMaterials: false, shadow: false })
    const m = g2.children[0]; m.renderOrder = 2; m.userData.noPick = true; group.add(m); return m
  }
  mergeLanes([0, 2, 4], wmOdd)
  mergeLanes([1, 3], wmEven)

  // ── 7. 鲜明蓝色立式次钠储罐群（3 台，底座/爬梯合入静态层以严控 draw call） ──
  TXS.forEach((tx, k) => {
    pb.cyl(TR + 0.12, 0.2, tx, 0.12, TZK, M.concreteLight, 24)
    const ca = Math.cos(Math.PI * 0.85), sa = Math.sin(Math.PI * 0.85), R = TR + 0.22
    for (const o of [-0.18, 0.18]) pb.cyl(0.02, TH + 0.8, tx + ca * R - sa * o, (TH + 0.8) / 2 + 0.05, TZK + sa * R + ca * o, SS, 6)
    for (let y = 0.35; y < TH + 0.5; y += 0.32) pb.add(new THREE.CylinderGeometry(0.012, 0.012, 0.36, 4), SS, tx + ca * R, y, TZK + sa * R, Math.PI / 2, -Math.PI * 0.85, 0)
    const g = new THREE.Group(); g.name = `${k + 1}#次氯酸钠储罐`
    const p = t293d01Builder(lowGpu)
    p.cyl(TR, TH, tx, 0.22 + TH / 2, TZK, TANK_BLUE, detailSeg)
    p.add(new THREE.SphereGeometry(TR, detailSeg, lowGpu ? 4 : 8, 0, Math.PI * 2, 0, Math.PI / 2), TANK_BLUE, tx, 0.22 + TH, TZK, 0, 0, 0, 1, 0.22, 1)
    for (let i = 1; i <= 3; i++) p.add(new THREE.TorusGeometry(TR + 0.012, 0.026, lowGpu ? 4 : 6, detailSeg), SS, tx, 0.22 + TH * i / 4, TZK, Math.PI / 2)
    p.cyl(0.14, 0.12, tx + TR * 0.2, 0.22 + TH + TR * 0.2, TZK, SS, 12)
    const ga = Math.PI * 0.42
    p.cyl(0.03, TH * 0.78, tx + Math.cos(ga) * (TR + 0.07), 0.22 + TH * 0.5, TZK + Math.sin(ga) * (TR + 0.07), SS, 8)
    p.build(g)
    group.add(g)
    equip.push({ key: `tank-${k + 1}`, category: '加药装置', object: g, label: g.name })
  })

  // ── 8. 撬装房内 3 台隔膜计量泵（底座合并至静态层以严控 draw call）+ 动态脉冲泵头 ──
  PUMPS_X.forEach((px, k) => {
    const g = new THREE.Group(); g.name = `${k + 1}#次氯酸钠计量泵${k === 2 ? '（备）' : ''}`
    const p = new PartBuilder()
    p.box(0.58, 0.08, 0.38, 0, 0, 0, SS)
    p.box(0.3, 0.26, 0.26, -0.08, 0.08, 0, M.orange)
    p.cyl(0.1, 0.32, -0.08, 0.5, 0, M.motorBlue, 14)
    p.cyl(0.11, 0.1, 0.14, 0.21, 0, M.ivory, 14, 0, 0, Math.PI / 2)
    p.build(g)
    g.position.set(px, PY, PZ); g.rotation.y = Math.PI / 2; group.add(g)
    equip.push({ key: `pump-${k + 1}`, category: '加药泵', object: g, label: g.name })
  })
  const _o = new THREE.Object3D()
  const headIM = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.09, 0.09, 0.05, 14), M.ivory.clone(), doserHeads.length)
  headIM.userData.noPick = true; group.add(headIM)
  const updateHeads = (t, run, storm = 0) => {
    const f = 5 + storm * 6
    doserHeads.forEach((pt, i) => {
      _o.position.copy(pt); _o.rotation.set(Math.PI / 2, 0, 0)
      _o.scale.set(1, run && i < 2 ? 1 + 0.5 * Math.max(0, Math.sin(t * f + i * 1.4)) : 1, 1)
      _o.updateMatrix(); headIM.setMatrixAt(i, _o.matrix)
    })
    headIM.instanceMatrix.needsUpdate = true
  }
  updateHeads(0, false, 0)

  // ── 9. 在线余氯分析仪 & 进水电动阀 ──
  const ana = new THREE.Group(); ana.name = '余氯分析仪'
  {
    const p = t293d01Builder(lowGpu), x = 2.6, z = WZ1 - 0.35
    p.cyl(0.04, 1.2, x, yd + 0.6, z, SS, 8)
    p.box(0.5, 0.7, 0.2, x, yd + 0.8, z, M.ivory)
    p.boxC(0.3, 0.2, 0.02, x, yd + 1.25, z + 0.11, M.screen)
    pipeRun(p, [[x + 0.2, yd + 0.9, z - 0.1], [x + 0.2, yd + 0.9, 4.1], [x + 0.2, WL - 0.5, 4.1]], 0.016, SS, 6)
    p.build(ana)
  }
  group.add(ana)
  equip.push({ key: 'cl-analyzer', category: '仪表', object: ana, label: '余氯分析仪' })

  const iv = new THREE.Group(); iv.name = '进水电动阀'
  { const p = t293d01Builder(lowGpu); valve(p, [-12.3, YIN, ZIN], 'x', 0.25, SS, M.motorBlue, { act: 'box' }); p.build(iv) }
  group.add(iv)
  equip.push({ key: 'inlet-valve', category: '阀门', object: iv, label: '进水电动阀' })

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 5.2, 0)
  group.userData.equip = equip
  const drv = statusDriver(group, lamps, opts.status || 'run')
  group.userData.animate = (t, dt, status, stormIntensity = 0) => {
    drv.set(status); const st = drv.get()
    const storm = Math.max(0, Math.min(1, Number(stormIntensity) || 0))
    const run = st === 'run'
    if (run) {
      const spd = 1 + storm * 0.9
      wmOdd.map.offset.set((-t * 0.08 * spd) % 1, (Math.sin(t * 0.8) * 0.015))
      wmEven.map.offset.set((t * 0.08 * spd) % 1, (-Math.sin(t * 0.8) * 0.015))
      updateHeads(t, true, storm)
    } else {
      updateHeads(t, false, 0)
    }
    if (st === 'fault') blinkRed(lamps, t)
  }
  return group
}
