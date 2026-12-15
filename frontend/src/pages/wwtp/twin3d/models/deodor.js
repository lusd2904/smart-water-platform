// 除臭系统（化学洗涤 + 生物滤池组合工艺）：
// 玻璃钢架空抽风收集管廊（带门型钢支架、风量蝶阀、软接头）→
// 圆柱形逆流化学洗涤塔（盘旋钢构楼梯与双层检修平台 + 2台耐腐洗涤循环泵 + 碱液罐）→
// 玻璃钢模块化全封闭生物除臭滤池箱体（+Z侧透明观察视窗可见火山岩多孔滤料层、喷淋管网与水雾滴落）→
// 隔声离心风机箱（含降噪百叶、观察视窗、可去顶 roof、内部玻璃钢离心风机与旋转联轴器）→
// 15 m 高耸防腐排气筒烟囱（10 m 采样平台、护笼爬梯、红白航空警示与避雷风帽）。
import * as THREE from 'three'
import { M } from '../core/materials.js'
import { PartBuilder } from '../core/builder.js'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import { std, rng, pipe, pipeRun, flange, valve, railLine, railArc, stairs, cabinet, statusDriver, blinkRed, plate, centrifugalPump, stripeTex } from './_kit.js'
import { C, P } from '../core/palette.js'

// 不锈钢（场景无环境贴图，高金属度会发黑，使用低金属度亮银灰）
const SS = std(0xcbd6e2, 0.34, 0.35)
const FRPG = std(P.frpPale, 0.52, 0.06)          // 玻璃钢风管/滤池箱体/排气筒（浅灰绿）
const FRP_BLUE = std(0x3a82c4, 0.45, 0.1)        // 逆流化学洗涤塔玻璃钢蓝色塔体
const PE = std(P.pe, 0.6, 0.0)                   // 碱液 PE 罐
const ACOUSTIC = std(0x52677e, 0.55, 0.15)       // 隔声风机箱外壳
const ROOF_MAT = std(0x4a6380, 0.45, 0.22)

// 多孔火山岩生物滤料贴图（暗红褐/黑灰多孔粗糙质感）
function volcanicMediaMat() {
  const c = document.createElement('canvas'); c.width = c.height = 128; const g = c.getContext('2d')
  g.fillStyle = '#53352a'; g.fillRect(0, 0, 128, 128)
  const r = rng(31)
  for (let i = 0; i < 520; i++) {
    const v = r()
    g.fillStyle = v < 0.35 ? '#754636' : v < 0.7 ? '#3d2a25' : '#635d58'
    g.beginPath()
    g.ellipse(r() * 128, r() * 128, 1.8 + r() * 3.8, 1.2 + r() * 2.8, r() * Math.PI, 0, Math.PI * 2)
    g.fill()
  }
  // 微孔暗斑
  g.fillStyle = 'rgba(15,10,10,0.45)'
  for (let i = 0; i < 240; i++) {
    g.beginPath(); g.arc(r() * 128, r() * 128, 0.7 + r() * 1.4, 0, Math.PI * 2); g.fill()
  }
  const t = new THREE.CanvasTexture(c); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.colorSpace = THREE.SRGBColorSpace; t.repeat.set(5, 2)
  return new THREE.MeshStandardMaterial({ map: t, roughness: 0.96, metalness: 0 })
}

export const meta = {
  type: 'deodor',
  name: '除臭系统',
  refs: [
    '化学洗涤 + 生物滤池组合除臭：玻璃钢逆流碱洗塔（两级填料与循环喷淋、楼梯平台与双循环泵）+ 封闭式玻璃钢生物滤池（火山岩多孔滤料视窗、加湿喷淋管）',
    '玻璃钢架空抽风收集管廊（门型支架+风阀）→ 隔声降噪离心风机箱（百叶进风、视窗与可去顶屋盖）',
    'GB 14554 恶臭污染物排放标准：15 m 高耸玻璃钢防腐排气筒，设 10 m 采样平台、护笼爬梯与红白航空警示帽',
  ],
  size: { w: 21.8, d: 10.6, h: 15.0 },
}

export function build(opts = {}) {
  const detail = !opts.lowGpu
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder(), equip = []
  const G = 0.2
  pb.box(21.4, G, 10.4, 0, 0, 0, M.concreteLight)

  // ── 1. 玻璃钢生物除臭滤池箱体（全封闭 FRP 箱体 + 加强肋 + +Z 火山岩滤料观察视窗 + 喷淋管） ──
  const BX0 = -4.2, BX1 = 4.2, BZ0 = -3.6, BZ1 = 2.4, BH = 3.25, T = 0.22, TOPY = G + BH
  const BCX = (BX0 + BX1) / 2, BCZ = (BZ0 + BZ1) / 2, BW = BX1 - BX0, BD = BZ1 - BZ0
  // 箱体底座混凝土条基
  pb.box(BW + 0.3, 0.16, BD + 0.3, BCX, G, BCZ, M.concreteDark)
  const BY0 = G + 0.16
  // 后墙(-Z)、左墙(-X)、右墙(+X)全高玻璃钢壁板
  pb.box(BW, BH - 0.16, T, BCX, BY0, BZ0 + T / 2, FRPG)
  for (const x of [BX0 + T / 2, BX1 - T / 2]) pb.box(T, BH - 0.16, BD - T, x, BY0, BCZ + T / 2, FRPG)
  // 前墙(+Z 操作面)：下部裙板 + 顶部过梁 + 中间立柱，留出 2 个宽大透明观察视窗！
  pb.box(BW, 0.88, T, BCX, BY0, BZ1 - T / 2, FRPG)
  pb.box(BW, 0.56, T, BCX, TOPY - 0.56, BZ1 - T / 2, FRPG)
  for (const x of [BX0 + 0.35, BCX, BX1 - 0.35]) pb.box(0.55, BH - 0.16, T + 0.04, x, BY0, BZ1 - T / 2, FRPG)
  // 2 个火山岩滤料观察视窗（钢化玻璃 + 不锈钢压条窗框）
  for (const wx of [-2.05, 2.05]) {
    pb.boxC(3.0, 1.65, 0.04, wx, BY0 + 0.88 + 0.825, BZ1 - T / 2, M.glass)
    pb.boxC(3.08, 0.07, 0.09, wx, BY0 + 0.88, BZ1 - T / 2, SS)
    pb.boxC(3.08, 0.07, 0.09, wx, TOPY - 0.56, BZ1 - T / 2, SS)
  }
  // 箱体四周凸起玻璃钢加强肋柱
  for (let x = BX0 + 0.6; x <= BX1 - 0.5; x += 1.2) {
    pb.box(0.12, BH - 0.16, 0.12, x, BY0, BZ0 - 0.05, FRPG)
    if (Math.abs(x) < 0.3 || Math.abs(x) > 3.6) pb.box(0.12, BH - 0.16, 0.12, x, BY0, BZ1 + 0.05, FRPG)
  }
  // 滤池全封闭玻璃钢顶盖（微拱肋板 + 2 个顶部检修人孔）
  pb.box(BW + 0.16, 0.14, BD + 0.16, BCX, TOPY, BCZ, FRPG)
  for (let x = BX0 + 1.0; x < BX1 - 0.5; x += 1.4) pb.box(0.1, 0.12, BD + 0.1, x, TOPY + 0.14, BCZ, M.midGray)
  for (const mx of [-2.0, 2.0]) pb.cyl(0.42, 0.16, mx, TOPY + 0.2, BCZ, SS, 16)

  // 箱内结构：底部布气格栅 + 厚实多孔火山岩生物滤料层 + 上部喷淋加湿管网
  const MY = BY0 + 1.85
  pb.box(BW - 0.5, 0.08, BD - 0.5, BCX, BY0 + 0.65, BCZ, M.grating)                  // 进气布气支撑格栅
  pb.box(BW - 0.5, 1.15, BD - 0.5, BCX, MY - 1.15, BCZ, volcanicMediaMat())          // 火山岩滤料层
  const SY = TOPY - 0.45, SZ = [-1.8, -0.2, 1.2], NX = []
  for (let x = BX0 + 0.8; x < BX1 - 0.5; x += 0.85) NX.push(x)
  for (const z of SZ) {
    pipe(pb, [BX0 + 0.4, SY, z], [BX1 - 0.4, SY, z], 0.04, M.pipeBlue, 8)
    for (const x of NX) pb.cyl(0.036, 0.11, x, SY - 0.07, z, SS, 8)
  }
  pipe(pb, [BX0 + 0.4, SY, SZ[0]], [BX0 + 0.4, SY, SZ[2]], 0.045, M.pipeBlue, 8)
  pipeRun(pb, [[BX0 + 0.4, SY, 0.6], [BX0 - 0.35, SY, 0.6], [BX0 - 0.35, G + 0.3, 0.6]], 0.04, M.pipeBlue, 8)
  valve(pb, [BX0 - 0.35, G + 1.25, 0.6], 'y', 0.04, SS, M.red, { act: 'wheel' })

  // 滤池前侧操作走道 + 楼梯 + 黄色安全护栏
  const WZ0 = BZ1, WZ1 = BZ1 + 1.05, WY = TOPY
  pb.box(BW, 0.06, WZ1 - WZ0, BCX, WY, (WZ0 + WZ1) / 2, M.grating)
  for (let x = BX0 + 0.5; x <= BX1; x += 2.2) pb.box(0.12, BH, 0.12, x, G, WZ1 - 0.08, M.midGray)
  const yd = WY + 0.06, nSt = Math.max(3, Math.ceil((yd - G) / 0.19)), runSt = nSt * 0.26
  stairs(pb, BX0 - runSt, (WZ0 + WZ1) / 2, yd, 0.9, { dir: 1, axis: 'x', y0: G })
  railLine(pb, BX0, WZ1, BX1, WZ1, yd); railLine(pb, BX1, WZ0, BX1, WZ1, yd)
  railLine(pb, BX0, BZ0, BX1, BZ0, TOPY + 0.14)
  railLine(pb, BX0, BZ0, BX0, WZ0, TOPY + 0.14)

  // ── 2. 圆柱形逆流化学洗涤塔（楼梯平台 + 双台洗涤循环泵 + 碱液罐） ──
  const CX = -7.6, CZ = -1.7, CR = 1.28, TH = 6.6, YT = G + 0.2 + TH
  // 碱液 PE 储罐（底座放入 pb 静态层以控 draw call）
  pb.box(1.7, 0.25, 1.7, -9.5, G, -4.1, M.concreteDark)
  pb.cyl(0.66, 0.2, -9.5, G + 0.14, -4.1, M.concreteLight, 20)
  const alkali = new THREE.Group(); alkali.name = '洗涤碱液罐'
  {
    const ap = new PartBuilder()
    ap.cyl(0.55, 1.55, -9.5, G + 0.24 + 0.775, -4.1, PE, 22)
    ap.add(new THREE.SphereGeometry(0.55, 22, 8, 0, Math.PI * 2, 0, Math.PI / 2), PE, -9.5, G + 0.24 + 1.55, -4.1, 0, 0, 0, 1, 0.22, 1)
    for (let i = 1; i <= 2; i++) ap.add(new THREE.TorusGeometry(0.56, 0.022, 6, 22), SS, -9.5, G + 0.24 + 1.55 * i / 3, -4.1, Math.PI / 2)
    compactStaticMeshes(ap.build(alkali), alkali)
  }
  group.add(alkali)
  equip.push({ key: 'alkali-tank', category: '加药装置', object: alkali, label: '洗涤碱液罐' })
  pipeRun(pb, [[-8.95, G + 0.5, -4.1], [-8.2, G + 0.5, -4.1], [-8.2, G + 0.5, -2.9]], 0.032, M.pipeGray, 8)
  valve(pb, [-8.2, G + 0.5, -3.6], 'z', 0.032, SS, M.red, { act: 'wheel' })

  // 逆流洗涤塔体（含两级填料检修人孔、液位计、锥顶；静态平台并入 pb 以控 draw call）
  pb.cyl(CR + 0.12, 0.2, CX, G + 0.1, CZ, M.concreteLight, 24)
  pb.add(new THREE.RingGeometry(CR, CR + 0.68, 28, 1, Math.PI / 4, Math.PI * 1.45), M.grating, CX, YT, CZ, -Math.PI / 2)
  railArc(pb, CR + 0.68, Math.PI / 4, Math.PI * 1.7, YT, { cx: CX, cz: CZ })
  pb.box(1.5, 0.06, 1.2, CX - CR - 0.6, 3.55, CZ + 0.9, M.grating)
  railLine(pb, CX - CR - 1.35, CZ + 0.3, CX - CR - 1.35, CZ + 1.5, 3.6)
  railLine(pb, CX - CR - 1.35, CZ + 1.5, CX - CR + 0.15, CZ + 1.5, 3.6)
  const tower = new THREE.Group(); tower.name = '逆流化学洗涤塔'
  {
    const p = new PartBuilder()
    p.cyl(CR, TH, CX, G + 0.2 + TH / 2, CZ, FRP_BLUE, 28)
    p.cyl(CR, CR * 0.3, CX, YT + CR * 0.15, CZ, FRP_BLUE, 28, 0, 0, 0, 0.14)
    for (let i = 1; i <= 4; i++) p.add(new THREE.TorusGeometry(CR + 0.015, 0.026, 6, 28), SS, CX, G + 0.2 + TH * i / 5, CZ, Math.PI / 2)
    for (const y of [1.4, 3.6, 5.6]) p.cyl(0.2, 0.08, CX + CR * 0.72, y, CZ + CR * 0.72, SS, 12, Math.PI / 2, 0, 0)
    const ga = Math.PI * 0.35
    p.cyl(0.03, TH * 0.78, CX + Math.cos(ga) * (CR + 0.08), G + 0.2 + TH * 0.5, CZ + Math.sin(ga) * (CR + 0.08), SS, 8)
    // 塔外透明液位视管及两级喷淋环管，检修时可直接辨认循环液高度与喷淋层。
    if (detail) {
      p.cyl(0.055, TH * 0.72, CX + CR + 0.12, G + 0.2 + TH * 0.5, CZ, M.glassTint, 10)
      for (const f of [0.36, 0.68]) {
        const sy = G + 0.2 + TH * f
        p.add(new THREE.TorusGeometry(CR + 0.08, 0.035, 4, 24), M.pipeGray, CX, sy, CZ, Math.PI / 2)
        pipe(p, [CX + CR + 0.08, sy, CZ], [CX + CR + 0.34, sy, CZ], 0.035, M.pipeGray, 8)
        flange(p, [CX + CR + 0.23, sy, CZ], 'x', 0.065, M.steel)
      }
      pipe(p, [CX + CR + 0.34, 0.9, CZ], [CX + CR + 0.34, 5.3, CZ], 0.045, M.pipeGray, 8)
      for (const y of [1.4, 3.6, 5.6]) {
        p.boxC(0.34, 0.035, 0.035, CX + CR * 0.72, y + 0.12, CZ + CR * 0.72 + 0.05, M.steel)
        for (const dx of [-0.12, 0.12]) p.boxC(0.035, 0.035, 0.035, CX + CR * 0.72 + dx, y - 0.08, CZ + CR * 0.72 + 0.06, M.steel)
      }
    }
    compactStaticMeshes(p.build(tower), tower)
  }
  group.add(tower)
  equip.push({ key: 'scrubber-tower', category: '加药装置', object: tower, label: '逆流化学洗涤塔' })
  // 洗涤塔专用钢构楼梯（地面 z=4.4 → 3.55m 中间平台，再折返直爬梯上塔顶平台）
  stairs(pb, CX - CR - 1.0, 4.4, 3.55, 0.85, { dir: -1, axis: 'z', y0: G })
  for (const o of [-0.18, 0.18]) pb.cyl(0.022, YT - 3.55 + 1.0, CX - CR - 0.15, (YT + 3.55 + 1.0) / 2, CZ + 0.6 + o, SS, 6)
  for (let y = 3.7; y < YT + 0.6; y += 0.3) pb.add(new THREE.CylinderGeometry(0.013, 0.013, 0.36, 4), SS, CX - CR - 0.15, y, CZ + 0.6, Math.PI / 2, 0, 0)

  // 2 台洗涤循环泵（1 用 1 备）+ 循环喷淋立管（直通塔顶两级喷淋）
  const pumpX = [-8.3, -6.9], PZ_P = 0.65
  pb.box(2.5, 0.18, 1.3, -7.6, G, PZ_P, M.concreteDark)
  pumpX.forEach((px, k) => {
    const pg = new THREE.Group(); pg.name = `${k + 1}#洗涤循环泵${k ? '（备）' : ''}`
    const pp = new PartBuilder(); centrifugalPump(pp, 0, 0, 0, { s: 0.95 }); pp.build(pg)
    pg.position.set(px, G + 0.18, PZ_P); pg.rotation.y = Math.PI / 2; group.add(pg)
    equip.push({ key: `scrub-pump-${k + 1}`, category: '水泵', object: pg, label: pg.name })
    // 吸液管（塔底 → 泵）与喷淋立管
    pipeRun(pb, [[px, G + 0.45, PZ_P - 0.35], [px, G + 0.45, CZ + CR - 0.05]], 0.055, M.pipeGray, 8)
    pipeRun(pb, [[px + 0.25, G + 0.72, PZ_P], [px + 0.25, 5.4, PZ_P], [px + 0.25, 5.4, CZ + CR - 0.05]], 0.055, M.pipeGray, 8)
    valve(pb, [px + 0.25, 1.65, PZ_P], 'y', 0.055, SS, M.motorBlue, { act: 'box' })
  })

  // ── 3. 玻璃钢架空抽风收集管廊 ──
  const DR = 0.42
  // 进气收集总管（-X 厂区引入 → 门型管廊架 → 洗涤塔底部进风）
  pipeRun(pb, [[-10.6, 4.5, CZ], [-9.4, 4.5, CZ], [-9.4, 1.6, CZ], [CX - CR + 0.05, 1.6, CZ]], DR, FRPG, 18)
  // 来自格栅/污泥区的独立支管，带调节阀与可拆卸法兰。
  for (const z of [-4.1, 1.6]) {
    pipe(pb, [-10.0, 4.5, z], [-10.0, 4.5, CZ], 0.22, FRPG, 12)
    flange(pb, [-10.0, 4.5, z], 'z', 0.29, M.steel, 0.065)
    valve(pb, [-10.0, 4.5, (z + CZ) / 2], 'z', 0.18, FRPG, M.motorBlue, { act: 'box' })
    if (detail) for (const dx of [-0.2, 0.2]) for (const dy of [-0.2, 0.2]) pb.boxC(0.04, 0.04, 0.05, -10.0 + dx, 4.5 + dy, z + 0.045, M.steel)
  }
  // 洗涤塔顶锥口 → 架空过渡管廊 → 生物滤池底部布气室
  pipeRun(pb, [[CX, YT + 0.35, CZ], [CX, 7.85, CZ], [-5.3, 7.85, CZ], [-5.3, 1.1, CZ], [BX0 + 0.05, 1.1, CZ]], DR, FRPG, 18)
  // 生物滤池顶部集气总管 → 隔声风机箱入口
  pipeRun(pb, [[2.9, TOPY + 0.12, -1.6], [2.9, 4.15, -1.6], [5.15, 4.15, -1.6], [5.15, 1.85, -1.6], [5.75, 1.85, -1.6]], DR, FRPG, 18)
  // 风管调节蝶阀（可拾取）
  const fv = new THREE.Group(); fv.name = '主风量调节阀'
  { const vp = new PartBuilder(); valve(vp, [-5.3, 4.5, CZ], 'y', 0.36, FRPG, M.motorBlue, { act: 'box' }); vp.build(fv) }
  group.add(fv)
  equip.push({ key: 'air-valve-1', category: '阀门', object: fv, label: '主风量调节阀' })
  // 门型钢构管廊支架
  for (const [x, z, y] of [[-9.8, CZ, 4.5], [-5.3, CZ, 7.85], [4.75, -1.6, 4.15]]) {
    pb.box(0.16, y - DR - G, 0.16, x, G, z - 0.55, M.midGray)
    pb.box(0.16, y - DR - G, 0.16, x, G, z + 0.55, M.midGray)
    pb.boxC(0.24, 0.14, 1.3, x, y - DR - 0.08, z, M.midGray)
  }

  // ── 4. 隔声离心风机箱（含钢化玻璃观察窗、消声百叶、可去顶 roof + 内部玻璃钢离心风机与旋转联轴器） ──
  const FX0 = 5.5, FX1 = 9.0, FZ0 = -3.1, FZ1 = -0.1, FH = 2.95, FCX = (FX0 + FX1) / 2, FCZ = (FZ0 + FZ1) / 2
  const FW = FX1 - FX0, FD = FZ1 - FZ0
  pb.box(FW + 0.2, 0.25, FD + 0.2, FCX, G, FCZ, M.concrete)
  const FY0 = G + 0.25

  const enclosure = new THREE.Group(); enclosure.name = 'enclosure'; enclosure.userData.enclosure = true; group.add(enclosure)
  const ep = new PartBuilder()
  for (const x of [FX0 + 0.08, FX1 - 0.08]) for (const z of [FZ0 + 0.08, FZ1 - 0.08]) ep.box(0.16, FH, 0.16, x, FY0, z, M.steel)
  ep.box(FW, FH, 0.1, FCX, FY0, FZ0 + 0.05, ACOUSTIC)                       // 背墙
  ep.box(0.1, FH, FD, FX0 + 0.05, FY0, FCZ, ACOUSTIC)                        // 进风端墙
  ep.box(0.1, FH, FD, FX1 - 0.05, FY0, FCZ, ACOUSTIC)                        // 电机端墙（带百叶散热口）
  for (let i = 0; i < 4; i++) ep.boxC(0.12, 0.05, 1.0, FX1 - 0.04, FY0 + 1.4 + i * 0.22, FCZ, M.darkGray)
  // +Z 侧隔声观察窗（矮裙墙 + 大透明玻璃视窗 + 不锈钢窗框）
  ep.box(FW, 0.65, 0.1, FCX, FY0, FZ1 - 0.05, ACOUSTIC)
  ep.box(FW, 0.45, 0.1, FCX, FY0 + FH - 0.45, FZ1 - 0.05, ACOUSTIC)
  ep.boxC(FW - 0.45, FH - 1.1, 0.03, FCX, FY0 + 0.65 + (FH - 1.1) / 2, FZ1 - 0.05, M.glass)
  ep.boxC(FW - 0.4, 0.06, 0.12, FCX, FY0 + 0.67, FZ1 - 0.05, SS)
  compactStaticMeshes(ep.build(enclosure), enclosure)

  // 隔声箱屋顶（roof 标记：选中单元或去顶自动隐藏）
  const roofGroup = new THREE.Group(); roofGroup.name = 'roof'; roofGroup.userData.roof = true
  const rp = new PartBuilder()
  rp.box(FW + 0.28, 0.12, FD + 0.28, FCX, FY0 + FH, FCZ, ROOF_MAT)
  compactStaticMeshes(rp.build(roofGroup), roofGroup); group.add(roofGroup)

  // 箱体内部离心风机本体 + 旋转联轴器
  const fan = new THREE.Group(); fan.name = '除臭离心风机'
  const FX = 6.35, FY = 1.85, FZ = -1.6
  {
    const p = new PartBuilder()
    p.cyl(0.95, 0.78, FX, FY, FZ, FRPG, 26, 0, 0, Math.PI / 2)               // 玻璃钢蜗壳
    p.box(0.76, FY + 0.65 - FY0 - 0.88, 0.68, FX, FY + 0.15, FZ - 0.62, FRPG) // 切向出风口
    p.box(0.78, 0.96, 0.68, FX, FY0, FZ, M.midGray)
    p.cyl(DR, 0.3, FX - 0.48, FY, FZ, FRPG, 16, 0, 0, Math.PI / 2, DR + 0.14) // 进风锥
    p.box(0.48, FY - 0.2 - FY0, 0.48, 7.0, FY0, FZ, M.midGray)
    p.cyl(0.08, 0.5, 7.05, FY, FZ, SS, 10, 0, 0, Math.PI / 2)
    p.cyl(0.36, 0.95, 7.95, FY, FZ, M.motorBlue, 18, 0, 0, Math.PI / 2)      // 电机
    p.cyl(0.37, 0.06, 8.45, FY, FZ, M.darkGray, 18, 0, 0, Math.PI / 2)
    p.box(0.88, FY - 0.36 - FY0, 0.58, 7.95, FY0, FZ, M.midGray)
    // 可拆分蜗壳接缝、吸入口压圈、减振支座与电机散热筋。
    if (detail) {
      p.add(new THREE.TorusGeometry(0.92, 0.035, 4, 24), M.steel, FX - 0.4, FY, FZ, 0, Math.PI / 2)
      for (let i = 0; i < 8; i++) {
        const a = i * Math.PI / 4
        p.boxC(0.06, 0.055, 0.055, FX - 0.44, FY + Math.cos(a) * 0.8, FZ + Math.sin(a) * 0.8, M.steel)
        p.boxC(0.68, 0.025, 0.045, 7.95, FY + Math.cos(a) * 0.37, FZ + Math.sin(a) * 0.37, M.motorBlue, a)
      }
      for (const x of [FX, 7.95]) for (const z of [FZ - 0.22, FZ + 0.22]) p.boxC(0.28, 0.08, 0.18, x, FY0 + 0.04, z, M.rubber)
    }
    compactStaticMeshes(p.build(fan), fan)
  }
  const cplMat = new THREE.MeshStandardMaterial({ map: stripeTex(C.yellow, C.graphite, 6, true), roughness: 0.5, metalness: 0.1 })
  const coupling = new THREE.Mesh(new THREE.CylinderGeometry(0.22, 0.22, 0.24, 18), cplMat)
  coupling.rotation.z = Math.PI / 2; coupling.position.set(7.42, FY, FZ); fan.add(coupling)
  group.add(fan)
  equip.push({ key: 'fan-1', category: '风机', object: fan, label: '除臭离心风机' })

  // 风机出风消声器段 → 穿出风箱接 15 m 排气筒
  pipeRun(pb, [[FX, 3.1, -2.22], [FX, 4.95, -2.22], [FX, 4.95, -3.4], [9.15, 4.95, -3.4]], 0.38, FRPG, 18)

  // ── 5. 高耸防腐排气筒烟囱（15 m + 红白航空警示 + 10 m 采样平台 + 护笼爬梯） ──
  const KX = 9.45, KZ = -3.4, KR = 0.56, KY0 = G + 0.32, KH = 13.7 - KY0, PY = 10.0
  pb.box(1.7, 0.32, 1.7, KX, G, KZ, M.concrete)
  // 底座加劲肋板
  for (let i = 0; i < 4; i++) { const a = i * Math.PI / 2; pb.boxC(0.32, 0.55, 0.06, KX + Math.cos(a) * (KR + 0.14), KY0 + 0.25, KZ + Math.sin(a) * (KR + 0.14), SS, 0, -a, 0) }
  pb.cyl(KR, KH, KX, KY0 + KH / 2, KZ, FRPG, 24)
  // 三向拉索锚固烟囱中段，钢索在模型外包络内落地并由底板锚耳固定。
  if (detail) for (let i = 0; i < 3; i++) {
    const a = Math.PI / 6 + i * Math.PI * 2 / 3
    const ax = KX + Math.cos(a) * 1.28, az = KZ + Math.sin(a) * 1.28
    pipe(pb, [KX + Math.cos(a) * (KR + 0.02), 7.2, KZ + Math.sin(a) * (KR + 0.02)], [ax, G + 0.08, az], 0.018, SS, 6)
    pb.boxC(0.18, 0.12, 0.18, ax, G + 0.06, az, M.darkGray)
  }
  // 分段加强法兰环（每 3 m 一道）
  for (const fy of [3.5, 6.5, 9.5, 12.5]) pb.add(new THREE.TorusGeometry(KR + 0.03, 0.035, 6, 24), SS, KX, fy, KZ, Math.PI / 2)
  // 顶部红白航空警示段（13.7 ~ 15.0 m）+ 防雨伞帽 + 避雷针
  pb.cyl(KR + 0.01, 0.65, KX, 13.7 + 0.325, KZ, M.red, 24)
  pb.cyl(KR + 0.01, 0.65, KX, 14.35 + 0.325, KZ, M.white, 24)
  pb.add(new THREE.TorusGeometry(KR + 0.02, 0.04, 6, 24), SS, KX, 15.0, KZ, Math.PI / 2)
  pb.cyl(0.02, 0.55, KX, 15.27, KZ, SS, 6)                                  // 避雷针
  pb.cyl(0.15, 0.22, KX, 15.32, KZ, FRPG, 16, 0, 0, 0, 0.72)                 // 防雨锥帽
  for (let i = 0; i < 3; i++) { const a = i * 2 * Math.PI / 3; pb.cyl(0.015, 0.24, KX + Math.cos(a) * 0.45, 15.11, KZ + Math.sin(a) * 0.45, SS, 6) }
  // 10 m 采样平台 + 斜撑 + 黄色护栏 + CEMS 采样短管
  pb.cyl(0.075, 0.32, KX - 0.15, PY + 1.25, KZ + KR + 0.1, SS, 10, Math.PI / 2)
  pb.add(new THREE.RingGeometry(KR + 0.05, KR + 1.05, 24), M.grating, KX, PY, KZ, -Math.PI / 2)
  pb.add(new THREE.RingGeometry(KR + 0.05, KR + 1.05, 24), M.midGray, KX, PY - 0.04, KZ, Math.PI / 2)
  railArc(pb, KR + 1.05, 0, Math.PI * 2, PY, { cx: KX, cz: KZ })
  for (let i = 0; i < 4; i++) {
    const a = Math.PI / 4 + i * Math.PI / 2
    pipe(pb, [KX + Math.cos(a) * KR, PY - 1.0, KZ + Math.sin(a) * KR], [KX + Math.cos(a) * (KR + 0.98), PY - 0.04, KZ + Math.sin(a) * (KR + 0.98)], 0.04, M.midGray, 4)
  }
  // 护笼钢爬梯
  {
    const lz = KZ + KR + 0.26, top = 14.6
    for (const o of [-0.2, 0.2]) pb.cyl(0.022, top - G, KX + o, (top + G) / 2, lz, M.midGray, 6)
    for (let y = G + 0.3; y < top; y += 0.3) pb.add(new THREE.CylinderGeometry(0.013, 0.013, 0.4, 4), M.midGray, KX, y, lz, 0, 0, Math.PI / 2)
    for (let y = 2.4; y < top; y += 0.85) pb.add(new THREE.TorusGeometry(0.38, 0.012, 4, 12, Math.PI), M.midGray, KX, y, lz + 0.05, Math.PI / 2, 0, Math.PI)
  }

  // ── 6. H₂S 在线检测仪 + 主控制柜 + 铭牌 ──
  const det = new THREE.Group(); det.name = 'H₂S 检测仪'
  {
    const p = new PartBuilder(), x = 5.0, z = 3.7
    p.cyl(0.04, 1.5, x, G + 0.75, z, M.midGray, 8)
    p.box(0.28, 0.36, 0.14, x, G + 1.35, z + 0.08, M.yellow)
    p.cyl(0.05, 0.12, x, G + 1.29, z + 0.08, M.darkGray, 10)
    p.build(det)
  }
  group.add(det)
  equip.push({ key: 'gas-1', category: '气体检测', object: det, label: 'H₂S 在线检测仪' })

  const lamps = cabinet(pb, group, -1.0, G, 4.2, { face: '+z', w: 1.0, h: 1.9, d: 0.45 })
  plate(group, '除臭系统', 0.2, TOPY - 0.42, BZ1 + 1.05 + 0.02, 2.4, 0.56, 0)
  plate(group, '隔声离心风机箱', FCX, FY0 + FH - 0.22, FZ1 + 0.02, 2.4, 0.38, 0)
  // 生物滤池检修盖锁扣与走道防滑条均在原外包络以内。
  if (detail) {
    for (const x of [-2, 2]) for (const dx of [-0.3, 0.3]) pb.boxC(0.08, 0.08, 0.12, x + dx, TOPY + 0.31, BCZ, M.steel)
    for (let x = BX0 + 0.2; x < BX1; x += 0.4) pb.boxC(0.035, 0.025, 0.84, x, WY + 0.07, (WZ0 + WZ1) / 2, M.steel)
  }
  compactStaticMeshes(pb.build(group), group)

  // ── 7. 生物滤池内部喷淋水雾滴落粒子（透过火山岩滤料视窗可见） ──
  const N = opts.lowGpu ? 0 : 140
  const drops = new THREE.InstancedMesh(
    new THREE.SphereGeometry(0.032, 5, 4),
    new THREE.MeshStandardMaterial({ color: P.bubble, roughness: 0.2, transparent: true, opacity: 0.85, depthWrite: false }),
    N
  )
  drops.userData.noPick = true; drops.frustumCulled = false; drops.renderOrder = 3
  const rd = rng(9), D = [], m4 = new THREE.Matrix4(), Y0 = SY - 0.1, Y1 = MY + 0.02
  for (let i = 0; i < N; i++) {
    D.push([NX[i % NX.length] + (rd() - 0.5) * 0.5, Y1 + rd() * (Y0 - Y1), SZ[(i / NX.length | 0) % SZ.length] + (rd() - 0.5) * 0.45, 0.7 + rd() * 0.6])
  }
  const writeDrops = () => {
    for (let i = 0; i < N; i++) { const d = D[i]; m4.makeTranslation(d[0], d[1], d[2]); drops.setMatrixAt(i, m4) }
    drops.instanceMatrix.needsUpdate = true
  }
  writeDrops(); group.add(drops)

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 15.8, 0)
  group.userData.equip = equip
  const drv = statusDriver(group, lamps, opts.status || 'run')
  group.userData.animate = (t, dt, status, stormIntensity = 0) => {
    drv.set(status); const st = drv.get(), on = st === 'run'
    const storm = Math.max(0, Math.min(1, Number(stormIntensity) || 0))
    const boost = 1 + storm * 0.5
    drops.visible = on
    if (on) {
      coupling.rotation.x += dt * 14 * boost
      for (const d of D) { d[1] -= dt * 1.25 * boost * d[3]; if (d[1] < Y1) d[1] = Y0 }
      writeDrops()
    }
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
