// AGS（好氧颗粒污泥）反应池：4 格倒角 SBR 并联反应池沿 X 排列，序批运行（厌氧进水 → 曝气 → 沉淀 → 滗水），4 格错开 1/4 周期。
// 每格配备旋转/升降式不锈钢桁架滗水器臂（池底枢轴 + 桁架双摇臂 + 浮筒防浮渣锯齿堰槽 + 池顶电动推杆连杆）、
// 电动蝶阀控制的曝气下降管与池底微孔曝气盘阵列、-Z 侧进水支管电动蝶阀、池底厌氧配水稳流墙、清晰水色及周期液位升降动画。
import * as THREE from 'three'
import { M } from '../core/materials.js'
import { PartBuilder } from '../core/builder.js'
import { std, pipe, pipeRun, flange, railLine, stairs, cabinet, statusDriver, blinkRed, waterMat, waterPlane, plate, bubbles } from './_kit.js'
import { C, P } from '../core/palette.js'

// 不锈钢（场景无环境贴图，高金属度会发黑，这里用低金属度浅灰）
const SS = std(P.stainless, 0.36, 0.38)

export const meta = {
  type: 'ags_reactor',
  name: 'AGS反应池',
  refs: [
    '好氧颗粒污泥（AGS，如 Nereda®）工艺：SBR 式序批运行，单池内完成厌氧进水、曝气反应、沉淀、排水，颗粒污泥沉速快、澄清界面清晰，常设 3–4 格交替运行',
    '旋转/升降式不锈钢滗水器：池底枢轴出水管 + 桁架摇臂 + 浮筒式锯齿堰槽（带防浮渣挡板），排水时由池顶电动推杆驱动堰槽随液面下降',
    '池底微孔曝气盘由鼓风机经空气总管与各格下降管（电动调节蝶阀）供气；-Z 侧进水总管经电动开关蝶阀及池底布水管进入厌氧推流区',
  ],
  size: { w: 49.0, d: 26.0, h: 8.5 },
}

const sm = (f) => f * f * (3 - 2 * f)
const lerp = (a, b, f) => a + (b - a) * f
const UP = new THREE.Vector3(0, 1, 0)

// 45° 倒角混凝土压顶（合入 pb，0 额外 draw call）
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

// 工业电动蝶阀大样（双法兰夹持阀体 + 不锈钢支架 + 蓝色电动执行器 + 应急红手轮 + 开度指示盘）
function elecButterflyValve(pb, p, axis, r) {
  const off = r * 0.52
  const d = axis === 'x' ? [off, 0, 0] : axis === 'z' ? [0, 0, off] : [0, off, 0]
  flange(pb, [p[0] - d[0], p[1] - d[1], p[2] - d[2]], axis, r * 1.45, SS, r * 0.2)
  flange(pb, [p[0] + d[0], p[1] + d[1], p[2] + d[2]], axis, r * 1.45, SS, r * 0.2)
  flange(pb, p, axis, r * 1.22, M.darkGray, r * 0.72)
  const h = r * 1.35 + 0.14
  const up = axis === 'y' ? [1, 0, 0] : [0, 1, 0]
  const ax = p[0] + up[0] * h, ay = p[1] + up[1] * h, az = p[2] + up[2] * h
  pipe(pb, p, [ax, ay, az], Math.max(0.03, r * 0.18), SS, 8)
  // 电动执行器箱体 + 顶部应急手轮 + 侧面开度表盘 + 接线盒
  pb.boxC(r * 1.7, r * 1.15, r * 1.25, ax, ay + up[1] * r * 0.45, az, M.motorBlue)
  pb.boxC(r * 0.65, r * 0.55, r * 0.6, ax + r * 0.95, ay + up[1] * r * 0.2, az, M.darkGray)
  pb.cyl(r * 0.38, r * 0.12, ax, axis === 'y' ? ay : ay + up[1] * (r * 1.1), az + (axis === 'y' ? r * 0.66 : 0), M.ivory, 12, axis === 'y' ? Math.PI / 2 : 0)
  pb.add(new THREE.TorusGeometry(r * 0.78, Math.max(0.016, r * 0.08), 6, 16), M.red, ax - r * 0.55, ay + up[1] * r * 0.55, az, 0, Math.PI / 2, 0)
}

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder(), equip = []
  const detail = !opts.lowGpu
  const X1 = 22, Z1 = 11, T = 0.4, H = 7.0, FL = 0.3
  const WL = 5.0, WH = 6.2, PARK = 6.8, PY = 1.2, L = 6.5, CYCLE = 60
  const WY = H + 0.08, yd = WY + 0.06
  const XA = [-21.6, -10.8, 0.2, 11.2], CW = 10.4, ZI = Z1 - T

  // ── 土建：底板、外墙、4 格 SBR 隔墙、45° 倒角压顶与扶壁柱 ──
  pb.box(2 * X1 + 0.4, FL, 2 * Z1 + 0.4, 0, 0, 0, M.concreteDark)
  for (const s of [-1, 1]) {
    pb.box(2 * X1, H, T, 0, 0, s * (Z1 - T / 2), M.concrete)
    chamferCoping(pb, 2 * X1 + 0.16, T + 0.18, 0.14, 0, H, s * (Z1 - T / 2), 'x', M.concreteLight, 0.05)
    for (let x = -19; x <= 19; x += 5.5) {
      pb.box(0.42, H - 0.15, 0.28, x, 0, s * (Z1 + 0.14), M.concrete)
      chamferCoping(pb, 0.42, 0.34, 0.14, x, H - 0.15, s * (Z1 + 0.14), 'x', M.concreteLight, 0.04)
    }
  }
  for (const s of [-1, 1]) {
    pb.box(T, H, 2 * ZI, s * (X1 - T / 2), 0, 0, M.concrete)
    chamferCoping(pb, 2 * ZI, T + 0.18, 0.14, s * (X1 - T / 2), H, 0, 'z', M.concreteLight, 0.05)
  }
  const XP = [-11, 0, 11]
  for (const x of XP) {
    pb.box(T, H - FL, 2 * ZI, x, FL, 0, M.concrete)
    chamferCoping(pb, 2 * ZI, T + 0.18, 0.14, x, H, 0, 'z', M.concreteLight, 0.05)
  }

  // ── 走道：隔墙顶 + +Z 悬挑走道 + 楼梯 + 黄色栏杆 ──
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

  // ── 鼓风机基础 + 出口电动蝶阀 + 空气总管（沿 +Z 墙内侧） ──
  const BXB = -24.1, BZ = [2.4, 6.4], AZ = ZI - 0.35, AY = 7.6
  pb.box(2.8, 0.2, 8.5, BXB, 0, 4.5, M.concreteLight)
  for (const z of BZ) {
    pipe(pb, [BXB, 1.85, z + 0.5], [BXB, 2.75, z + 0.5], 0.15, M.pipeBlue, 12)
    flange(pb, [BXB, 1.9, z + 0.5], 'y', 0.22, SS, 0.05)
    elecButterflyValve(pb, [BXB, 2.35, z + 0.5], 'y', 0.15)
  }
  const cx = XA.map((a) => a + CW / 2)
  pipeRun(pb, [[BXB, 2.75, BZ[0] + 0.5], [BXB, 2.75, AZ], [BXB, AY, AZ], [cx[3] + 0.5, AY, AZ]], 0.28, M.pipeBlue, 16)
  pb.cyl(0.3, 0.06, cx[3] + 0.5, AY, AZ, SS, 16, 0, 0, Math.PI / 2)

  // ── 每格 SBR 细化：曝气下降管（电动蝶阀）+ 池底微孔曝气支管；厌氧进水布水区 + 电动蝶阀；滗水器底座与推杆悬臂架 ──
  const FZ = -Z1 - 1.3, EZ = Z1 + 0.45
  const discCoords = []
  XA.forEach((xa, i) => {
    const xb = xa + CW, xc = cx[i], xp = xb - 0.7
    // 曝气支管 + 电动调节蝶阀 + 池底曝气支管网
    pipeRun(pb, [[xc, AY, AZ], [xc, AY, AZ - 0.75], [xc, 0.6, AZ - 0.75]], 0.15, M.pipeBlue, 12)
    elecButterflyValve(pb, [xc, AY, AZ - 0.42], 'z', 0.15)
    pipe(pb, [xa + 0.8, 0.6, AZ - 0.75], [xb - 0.9, 0.6, AZ - 0.75], 0.12, M.pipeBlue, 10)
    for (const dx of [-3, 0, 3]) {
      pipe(pb, [xc + dx, 0.55, AZ - 0.75], [xc + dx, 0.55, -ZI + 1.4], 0.08, M.pipeBlue, 8)
      for (let z = -ZI + 2.2; z <= AZ - 1.6; z += 2.2) discCoords.push([xc + dx, z])
    }

    // 滗水器枢轴出水管 + 出水支管电动蝶阀 + 池底支墩 + 池顶推杆悬臂支架
    pipe(pb, [xp, PY, -8.2], [xp, PY, EZ], 0.28, M.pipeGray, 16)
    elecButterflyValve(pb, [xp, PY, Z1 + 0.05], 'z', 0.22)
    for (const z of [-7.8, 0, 7.8]) pb.box(0.65, PY - FL, 0.65, xp, FL, z, M.concreteLight)
    // 池顶电动升降推杆悬臂梁（从 +Z 走道墙伸向 z=4.0 滗水器前摇臂上方）
    const gx = xp - 3.8
    pb.boxC(0.24, 0.24, ZI - 3.7, gx, WY + 0.42, (ZI + 3.9) / 2, SS)
    pipe(pb, [gx, 4.4, ZI - 0.1], [gx, WY + 0.35, 6.8], 0.07, SS, 8) // 斜撑
    pb.boxC(0.46, 0.42, 0.42, gx, WY + 0.62, 4.0, M.motorBlue)         // 电动推杆驱动头
    pb.cyl(0.12, 0.35, gx, WY + 0.9, 4.0, M.darkGray, 12)

    // -Z 侧进水支管电动蝶阀 + 池底厌氧配水穿孔管 + 稳流折流挡墙
    const xf = xa + 1.2
    pipeRun(pb, [[xf, PY, FZ], [xf, PY, -Z1], [xf, 0.55, -ZI + 0.55]], 0.22, M.pipeGray, 14)
    pipe(pb, [xa + 0.6, 0.55, -ZI + 0.55], [xb - 0.6, 0.55, -ZI + 0.55], 0.15, M.pipeGray, 12)
    elecButterflyValve(pb, [xf, PY, -Z1 - 0.62], 'z', 0.22)
    pb.box(CW - 0.6, 2.3, 0.22, xc, FL, -ZI + 1.15, M.concrete) // 厌氧进水稳流折流墙

    // 池内不锈钢检修爬梯（+Z 侧壁）
    if (detail) {
      for (const dx of [-0.22, 0.22]) pb.cyl(0.022, H - 0.6, xa + 2.2 + dx, (H + 0.6) / 2, ZI - 0.12, SS, 8)
      for (let y = 1.0; y < H; y += 0.42) pb.cyl(0.015, 0.44, xa + 2.2, y, ZI - 0.12, SS, 6, 0, 0, Math.PI / 2)
    }
  })

  // 进水总管（-Z）、出水总管（+Z），及管墩
  pipe(pb, [-25.5, PY, FZ], [XA[3] + 1.5, PY, FZ], 0.3, M.pipeGray, 16)
  flange(pb, [-25.5, PY, FZ], 'x', 0.42, SS, 0.06)
  pipeRun(pb, [[XA[0] + CW - 0.7, PY, EZ], [23.2, PY, EZ], [23.2, 0.05, EZ]], 0.3, M.pipeGray, 16)
  for (let x = -21; x <= 21; x += 6) { pb.box(0.5, PY - 0.3, 0.5, x, 0, FZ, M.concreteLight); if (x > -11) pb.box(0.5, PY - 0.3, 0.5, x + 1, 0, EZ, M.concreteLight) }

  // 排泥总管、池底集泥支管与手动闸阀（外包络内沿 -Z 池底布置）
  const SY = 0.42, SLUDGE_Z = -ZI + 0.72
  pipe(pb, [-21.4, SY, SLUDGE_Z], [21.4, SY, SLUDGE_Z], 0.14, M.pipeGray, 12)
  for (const xc0 of cx) {
    pipeRun(pb, [[xc0, SY, SLUDGE_Z], [xc0, SY, -ZI + 0.25], [xc0, 0.2, -ZI + 0.25]], 0.085, M.pipeGray, 8)
    flange(pb, [xc0, SY, SLUDGE_Z], 'z', 0.19, SS, 0.045)
    // 明杆闸阀：阀体、阀杆、手轮与支墩
    pb.cyl(0.16, 0.24, xc0, SY, SLUDGE_Z, M.darkGray, 10, Math.PI / 2)
    pb.cyl(0.025, 0.38, xc0, SY + 0.28, SLUDGE_Z, SS, 8)
    pb.add(new THREE.TorusGeometry(0.14, 0.018, 6, 12), M.red, xc0, SY + 0.5, SLUDGE_Z, Math.PI / 2, 0, 0)
    pb.box(0.38, 0.18, 0.38, xc0, 0.09, SLUDGE_Z, M.concreteLight)
  }
  pipeRun(pb, [[-22.5, SY, SLUDGE_Z], [-22.5, 0.2, SLUDGE_Z], [-25.3, 0.2, SLUDGE_Z]], 0.18, M.pipeGray, 12)

  // ── 池底微孔曝气盘阵列（单 InstancedMesh，1 draw call） ──
  {
    const dg = new THREE.CylinderGeometry(0.15, 0.15, 0.05, 14)
    const dm = new THREE.MeshStandardMaterial({ color: P.graphite, roughness: 0.7 })
    const im = new THREE.InstancedMesh(dg, dm, discCoords.length)
    const m4 = new THREE.Matrix4()
    discCoords.forEach(([x, z], idx) => { m4.makeTranslation(x, 0.62, z); im.setMatrixAt(idx, m4) })
    im.frustumCulled = false; im.userData.noPick = true; group.add(im)
  }

  // ── 控制柜 + 铭牌（挂在走道外沿下方） ──
  const lamps = cabinet(pb, group, -3.0, 0, 13.0, { face: '+z', w: 1.0, h: 1.9, d: 0.5 })
  plate(group, 'AGS 反应池', 4, WY - 0.6, WZ1 + 0.07, 3.6, 0.8, 0)
  pb.build(group)

  // ── 鼓风机 ──
  BZ.forEach((z, k) => {
    const g = new THREE.Group(); g.name = `${k + 1}#鼓风机`
    const p = new PartBuilder()
    p.box(1.35, 0.16, 2.25, 0, 0, 0, M.darkGray)
    p.box(1.12, 1.55, 2.02, 0, 0.16, 0, M.ivory)
    p.boxC(0.82, 0.52, 0.03, 0, 0.62, 1.02, M.darkGray)
    p.boxC(0.42, 0.28, 0.02, 0, 1.32, 1.02, M.screen)
    p.build(g)
    g.position.set(BXB, 0.2, z); group.add(g)
    equip.push({ key: `blower-${k + 1}`, category: '鼓风机', object: g, label: `${k + 1}#鼓风机` })
  })

  // ── 各格：清晰可变的动态水面、曝气气泡、桁架式不锈钢滗水器臂、电动升降连杆、仪表 ──
  const wBase = waterMat('#ffffff', 0.72, 'rgba(255,255,255,0.28)', 0.12); wBase.map.repeat.set(3, 6)
  const CMIX = new THREE.Color(P.bioLight), CCLR = new THREE.Color(P.effluent)
  const cells = XA.map((xa, i) => {
    const xb = xa + CW, xc = cx[i], xp = xb - 0.7
    const mat = wBase.clone()
    const w = waterPlane(group, mat, CW - 0.02, 2 * ZI - 0.02, xc, WH, 0)
    const bub = bubbles(group, 110, { x0: xa + 0.4, x1: xb - 0.4, z0: -ZI + 1.4, z1: AZ - 1.0, y0: 0.7, y1: WH - 0.05 }, { r: 0.085, speed: 1.25, seed: 5 + i })

    // 旋转/升降式不锈钢桁架滗水器臂
    const dec = new THREE.Group(); dec.name = `${i + 1}#滗水器`; dec.position.set(xp, PY, 0)
    {
      const p = new PartBuilder()
      for (const z of [-4, 4]) {
        pipe(p, [0, 0, z], [-L, 0, z], 0.16, SS, 12)
        p.cyl(0.38, 0.34, 0, 0, z, SS, 16, Math.PI / 2)                                                      // 旋转密封枢轴
      }
      // 双臂桁架横梁与交叉斜撑
      for (const fx of [0.28, 0.62, 0.92]) pipe(p, [-L * fx, 0, -4], [-L * fx, 0, 4], 0.065, SS, 8)
      pipe(p, [-L * 0.28, 0, -4], [-L * 0.62, 0, 4], 0.045, SS, 6)
      pipe(p, [-L * 0.28, 0, 4], [-L * 0.62, 0, -4], 0.045, SS, 6)
      p.build(dec)
    }
    const sub = new THREE.Group(); sub.position.set(-L, 0, 0)
    {
      const p = new PartBuilder()
      // 不锈钢锯齿堰槽 + 防浮渣挡板
      p.boxC(0.58, 0.42, 14.4, 0, 0.04, 0, SS)
      p.boxC(0.05, 0.46, 14.5, -0.36, -0.02, 0, SS)
      if (detail) for (let z = -6.8; z <= 6.8; z += 0.68) p.boxC(0.04, 0.09, 0.24, -0.27, 0.28, z, SS)
      // 双圆柱浮筒 + 不锈钢抱箍
      for (const s of [-1, 1]) {
        p.cyl(0.18, 13.4, s * 0.52, 0.1, 0, M.orange, 12, Math.PI / 2)
        for (const z of [-5.2, 0, 5.2]) p.add(new THREE.TorusGeometry(0.19, 0.025, 6, 12), SS, s * 0.52, 0.1, z)
      }
      p.build(sub)
    }
    dec.add(sub); group.add(dec)
    equip.push({ key: `decanter-${i + 1}`, category: '阀门', object: dec, label: `${i + 1}#滗水器` })

    // 电动升降推杆传动连杆（连接池顶驱动头与前摇臂）
    const rod = new THREE.Mesh(new THREE.CylinderGeometry(0.045, 0.045, 1, 8), SS)
    rod.castShadow = true; rod.userData.noPick = true; group.add(rod)

    // 液位/DO 仪表
    const ins = new THREE.Group(); ins.name = `${i + 1}#液位/DO 仪`
    { const p = new PartBuilder(), z0 = ZI + 0.15, zp = AZ - 0.45, ya = yd + 0.95
      p.cyl(0.04, 1.0, 0, yd + 0.5, z0, M.yellow, 8)
      p.box(0.3, 0.36, 0.16, 0, yd + 1.0, z0 + 0.1, M.yellow)
      // 防雨变送器箱与 DO、MLSS、液位探头支架
      p.boxC(0.38, 0.28, 0.3, 0.18, yd + 1.28, z0 + 0.14, M.ivory)
      p.boxC(0.22, 0.035, 0.24, 0.18, yd + 1.45, z0 + 0.14, M.midGray)
      p.cyl(0.026, 0.68, 0.32, yd + 0.38, z0 + 0.05, SS, 8)
      p.boxC(0.06, 0.06, z0 - zp, 0, ya, (z0 + zp) / 2, M.yellow)
      p.cyl(0.03, ya - 5.3, 0, (ya + 5.3) / 2, zp, M.yellow, 8)
      if (detail) {
        // 三支探头、带电缆夹的立管和仪表箱门铰链
        for (const dx of [-0.1, 0, 0.1]) {
          p.cyl(0.012, 0.62, dx, yd - 0.55, zp, SS, 6)
          p.cyl(0.018, 0.08, dx, yd - 0.86, zp, M.darkGray, 8)
        }
        for (const yy of [yd + 0.6, yd + 0.9, yd + 1.2]) p.boxC(0.06, 0.035, 0.07, 0.07, yy, z0 + 0.12, SS)
      }
      p.build(ins) }
    ins.position.set(xc + 2.5, 0, 0); group.add(ins)
    equip.push({ key: `inst-${i + 1}`, category: '仪表', object: ins, label: `${i + 1}#液位/DO 仪` })
    return { w, mat, bub, dec, sub, rod, xp, tc: 0, off: i / 4 }
  })

  // 序批周期：进水 0–0.25 → 曝气 0.25–0.6 → 沉淀 0.6–0.75 → 滗水 0.75–1
  const phase = (u) => {
    if (u < 0.25) { const f = u / 0.25; return { lv: WL + (WH - WL) * sm(f), dy: f < 0.2 ? lerp(WL - 0.1, PARK, sm(f / 0.2)) : PARK, aer: false, clr: 1 - 0.45 * f } }
    if (u < 0.6) return { lv: WH, dy: PARK, aer: true, clr: 0 }
    if (u < 0.75) return { lv: WH, dy: PARK, aer: false, clr: sm((u - 0.6) / 0.15) }
    const f = (u - 0.75) / 0.25
    if (f < 0.12) return { lv: WH, dy: lerp(PARK, WH - 0.1, sm(f / 0.12)), aer: false, clr: 1 }
    const lv = WH - (WH - WL) * (f - 0.12) / 0.88
    return { lv, dy: lv - 0.1, aer: false, clr: 1 }
  }

  const _topPt = new THREE.Vector3(), _armPt = new THREE.Vector3(), _dir = new THREE.Vector3()
  const apply = (c, dt, run) => {
    const ph = phase((c.tc / CYCLE + c.off) % 1)
    c.w.position.y = ph.lv
    const th = Math.asin(Math.max(-0.99, Math.min(0.99, (ph.dy - PY) / L)))
    c.dec.rotation.z = -th; c.sub.rotation.z = th
    c.mat.color.lerpColors(CMIX, CCLR, ph.clr)
    c.mat.opacity = ph.aer ? 0.8 : lerp(0.8, 0.56, ph.clr)
    c.bub.update(dt, run && ph.aer)

    // 更新电动推杆连杆位置与姿态
    _topPt.set(c.xp - 3.8, WY + 0.42, 4.0)
    _armPt.set(c.xp - L * 0.62 * Math.cos(th), PY + L * 0.62 * Math.sin(th), 4.0)
    _dir.subVectors(_armPt, _topPt)
    const len = Math.max(0.1, _dir.length())
    c.rod.position.copy(_topPt).addScaledVector(_dir, 0.5)
    c.rod.scale.set(1, len, 1)
    c.rod.quaternion.setFromUnitVectors(UP, _dir.normalize())
  }
  for (const c of cells) apply(c, 0, false)

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 9.4, 0)
  group.userData.equip = equip
  const drv = statusDriver(group, lamps, opts.status || 'run')
  let wavePhase = 0
  group.userData.animate = (t, dt, status, stormIntensity = 0) => {
    drv.set(status); const st = drv.get(), run = st === 'run'
    const storm = Math.max(0, Math.min(2, Number(stormIntensity) || 0))
    const dts = Math.max(0, dt || 0)
    const stepDt = dts * (1 + storm * 0.65)
    for (const c of cells) {
      if (run) c.tc += stepDt
      apply(c, stepDt, run)
    }
    if (run) {
      wavePhase += (dts > 0 ? dts : 0.016) * (1 + storm * 1.2)
      wBase.map.offset.set((wavePhase * 0.032) % 1, (wavePhase * 0.022) % 1)
    }
    if (st === 'fault') blinkRed(lamps, t)
  }
  return group
}
