// 调节/应急缓冲池：
// 格栅前集水区（进水井 + 电动调节阀 + 2台拦截细格栅机 + 配水溢流墙）→
// 分格钢筋混凝土缓冲大池（南/北双格带连通闸孔与中隔墙检修桥 + 壁柱分缝 + 水尺）→
// 水下防缠绕双曲面搅拌机 ×2 + 防缠绕潜水推进搅拌器 ×2（带水面水花微动动画）→
// 多台大流量潜污提升泵 ×4（耦合导轨 + 单轨电动葫芦龙门架 + 地上多泵并联出水管廊与流量计）；
// 支持 animate(t, dt, status, stormIntensity = 0) 暴雨工况缓冲液位明显抬升。
import * as THREE from 'three'
import { M } from '../core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../core/builder.js'
import { signalTower, applyLamps } from '../core/common.js'
import { C, P } from '../core/palette.js'

export const meta = {
  type: 'buffer_tank',
  name: '缓冲池',
  refs: [
    '调节/应急缓冲池：前设格栅集水区拦截漂浮物，主池分格（南/北双格可调连通），兼顾暴雨峰值调蓄与防淤搅拌',
    '水下防缠绕双曲面搅拌机（顶置立式减速机 + 双曲面放射叶片盘）+ 防缠绕导流罩潜水推流器（导杆+起吊架），防止纤维缠绕',
    '4 台大流量潜污提升泵（3用1备，自耦导轨+单轨电动葫芦）配地上标准化多泵出水管廊（止回阀+电动闸阀+电磁流量计）',
  ],
  size: { w: 22.8, d: 13.8, h: 7.4 },
}

// ───────── 本文件内部工具（避免改动 core/） ─────────
const _UP = new THREE.Vector3(0, 1, 0)
const _q0 = new THREE.Quaternion(), _e0 = new THREE.Euler()
const std = (color, roughness = 0.55, metalness = 0.1, extra = {}) => new THREE.MeshStandardMaterial({ color, roughness, metalness, ...extra })

function pipe(pb, a, b, r, mat, seg = 12) {
  const va = new THREE.Vector3(...a), vb = new THREE.Vector3(...b), d = vb.clone().sub(va), len = d.length()
  if (len < 1e-4) return
  _q0.setFromUnitVectors(_UP, d.normalize()); _e0.setFromQuaternion(_q0)
  pb.add(new THREE.CylinderGeometry(r, r, len, seg), mat, (va.x + vb.x) / 2, (va.y + vb.y) / 2, (va.z + vb.z) / 2, _e0.x, _e0.y, _e0.z)
}

function pipeRun(pb, pts, r, mat, seg = 12) {
  for (let i = 0; i < pts.length - 1; i++) pipe(pb, pts[i], pts[i + 1], r, mat, seg)
  for (let i = 1; i < pts.length - 1; i++) pb.add(new THREE.SphereGeometry(r * 1.02, seg, 8), mat, ...pts[i])
}

function flange(pb, p, axis, r, mat, t = 0.04) {
  const rx = axis === 'z' ? Math.PI / 2 : 0, rz = axis === 'x' ? Math.PI / 2 : 0
  pb.add(new THREE.CylinderGeometry(r, r, t, 16), mat, p[0], p[1], p[2], rx, 0, rz)
}

function valve(pb, p, axis, r, bodyMat, actMat, { act = 'box', up = 1 } = {}) {
  const off = r * 0.55
  const d = axis === 'x' ? [off, 0, 0] : axis === 'z' ? [0, 0, off] : [0, off, 0]
  flange(pb, [p[0] - d[0], p[1] - d[1], p[2] - d[2]], axis, r * 1.45, bodyMat, r * 0.22)
  flange(pb, [p[0] + d[0], p[1] + d[1], p[2] + d[2]], axis, r * 1.45, bodyMat, r * 0.22)
  flange(pb, p, axis, r * 1.25, bodyMat, r * 0.9)
  const h = r * 1.6
  pb.cyl(r * 0.18, h, p[0], p[1] + up * (r * 1.2 + h / 2 - r * 0.3), p[2], M.steel, 8)
  const ay = p[1] + up * (r * 1.2 + h)
  if (act === 'box') {
    pb.boxC(r * 1.5, r * 1.1, r * 1.1, p[0], ay, p[2], actMat)
    pb.cyl(r * 0.35, r * 0.4, p[0], ay + up * r * 0.7, p[2], actMat, 12)
  } else {
    pb.add(new THREE.TorusGeometry(r * 0.9, r * 0.09, 6, 18), actMat, p[0], ay, p[2], Math.PI / 2, 0, 0)
  }
}

function railLine(pb, x1, z1, x2, z2, y, { h = 1.1, mat = M.railing, step = 1.5, toe = true } = {}) {
  const dx = x2 - x1, dz = z2 - z1, len = Math.hypot(dx, dz), ry = Math.atan2(-dz, dx)
  if (len < 1e-3) return
  const n = Math.max(1, Math.round(len / step))
  for (let i = 0; i <= n; i++) { const t = i / n; pb.cyl(0.025, h, x1 + dx * t, y + h / 2, z1 + dz * t, mat, 6) }
  const cx = (x1 + x2) / 2, cz = (z1 + z2) / 2
  pb.add(new THREE.CylinderGeometry(0.028, 0.028, len, 6), mat, cx, y + h, cz, 0, ry, Math.PI / 2)
  pb.add(new THREE.CylinderGeometry(0.02, 0.02, len, 6), mat, cx, y + h * 0.52, cz, 0, ry, Math.PI / 2)
  if (toe) pb.add(new THREE.BoxGeometry(len, 0.11, 0.014), mat, cx, y + 0.055, cz, 0, ry, 0)
}

function waterTex(base = C.influent, hi = 'rgba(255,255,255,0.22)', { lines = 76, size = 256 } = {}) {
  const c = document.createElement('canvas'); c.width = c.height = size; const g = c.getContext('2d')
  g.fillStyle = base; g.fillRect(0, 0, size, size)
  let s = 13; const rnd = () => (s = (s * 9301 + 49297) % 233280) / 233280
  const wrap = (fn) => { for (const ox of [-size, 0, size]) for (const oy of [-size, 0, size]) fn(ox, oy) }
  for (let i = 0; i < 160; i++) {
    const x = rnd() * size, y = rnd() * size, r = 6 + rnd() * 22, light = rnd() > 0.5
    g.fillStyle = light ? 'rgba(255,255,255,0.035)' : 'rgba(0,20,30,0.04)'
    wrap((ox, oy) => { g.beginPath(); g.ellipse(x + ox, y + oy, r * 1.8, r, 0, 0, Math.PI * 2); g.fill() })
  }
  g.strokeStyle = hi; g.lineWidth = 1.4
  for (let i = 0; i < lines; i++) {
    const y = rnd() * size, x = rnd() * size, w = 8 + rnd() * 18
    wrap((ox, oy) => { g.beginPath(); g.moveTo(x + ox, y + oy); g.quadraticCurveTo(x + ox + w / 2, y + oy - 2.6, x + ox + w, y + oy); g.stroke() })
  }
  const t = new THREE.CanvasTexture(c); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.colorSpace = THREE.SRGBColorSpace; t.anisotropy = 4; return t
}

function waterMat(base, opacity = 0.72, hi) {
  const map = waterTex(base, hi)
  return new THREE.MeshStandardMaterial({ map, color: 0xffffff, roughness: 0.14, metalness: 0.12, transparent: true, opacity, depthWrite: false })
}

function plate(group, text, x, y, z, w, h, ry = 0, opts = {}) {
  const cw = 1024, ch = Math.round(cw * h / w), fs = Math.min(ch * 0.62, (cw * 0.9) / Math.max(1, [...text].length * 0.98))
  const tex = textTexture(text, { w: cw, h: ch, bg: opts.bg || C.labelBg, color: opts.color || C.labelText, font: `bold ${Math.round(fs)}px "PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif` })
  const m = new THREE.Mesh(new THREE.PlaneGeometry(w, h), new THREE.MeshBasicMaterial({ map: tex, transparent: true }))
  m.position.set(x, y, z); m.rotation.y = ry; m.userData.noPick = true; group.add(m); return m
}

function controlBox(pb, group, x, y, z, ry = 0, { w = 0.6, h = 0.9, d = 0.3, legs = true } = {}) {
  const c = Math.cos(ry), s = Math.sin(ry)
  if (legs) { pb.boxC(0.06, y, 0.06, x - c * w * 0.35, y / 2, z + s * w * 0.35, M.steel); pb.boxC(0.06, y, 0.06, x + c * w * 0.35, y / 2, z - s * w * 0.35, M.steel) }
  pb.add(roundedBoxGeo(w, h, d, 0.03), M.ivory, x, y + h / 2, z, 0, ry, 0)
  pb.add(new THREE.BoxGeometry(w * 0.9, h * 0.9, 0.01), M.gray, x + s * (d / 2 + 0.005), y + h / 2, z + c * (d / 2 + 0.005), 0, ry, 0)
  pb.add(new THREE.BoxGeometry(w * 0.4, h * 0.22, 0.012), M.screen, x + s * (d / 2 + 0.012), y + h * 0.7, z + c * (d / 2 + 0.012), 0, ry, 0)
  for (let i = 0; i < 3; i++) pb.add(new THREE.CylinderGeometry(0.025, 0.025, 0.02, 12), M.darkGray, x + s * (d / 2 + 0.015) + c * (i - 1) * 0.12, y + h * 0.4, z + c * (d / 2 + 0.015) - s * (i - 1) * 0.12, Math.PI / 2, ry, 0)
  pb.add(new THREE.BoxGeometry(w + 0.08, 0.04, d + 0.1), M.gray, x, y + h + 0.02, z, 0, ry, 0)
  return signalTower(group, x + c * w * 0.3, y + h + 0.04, z - s * w * 0.3, 0.3)
}

function stairs(pb, x, z, h, w, mat, { dir = 1, axis = 'x', railMat = M.railing } = {}) {
  const n = Math.ceil(h / 0.2), run = n * 0.25
  for (let i = 0; i < n; i++) {
    const t = (i + 0.5) * 0.25 * dir
    if (axis === 'x') pb.boxC(0.28, 0.04, w, x + t, (i + 1) * h / n - 0.02, z, mat)
    else pb.boxC(w, 0.04, 0.28, x, (i + 1) * h / n - 0.02, z + t, mat)
  }
  const L = Math.hypot(run, h), ang = Math.atan2(h, run)
  for (const s of [-1, 1]) {
    if (axis === 'x') {
      pb.add(new THREE.BoxGeometry(L, 0.2, 0.04), M.grating, x + dir * run / 2, h / 2, z + s * w / 2, 0, 0, dir * ang)
      pipe(pb, [x, 1.0, z + s * w / 2], [x + dir * run, h + 1.0, z + s * w / 2], 0.025, railMat, 6)
      for (let k = 0; k <= 3; k++) pb.cyl(0.022, 1.0, x + dir * run * k / 3, h * k / 3 + 0.5, z + s * w / 2, railMat, 6)
    } else {
      pb.add(new THREE.BoxGeometry(0.04, 0.2, L), M.grating, x + s * w / 2, h / 2, z + dir * run / 2, -dir * ang, 0, 0)
      pipe(pb, [x + s * w / 2, 1.0, z], [x + s * w / 2, h + 1.0, z + dir * run], 0.025, railMat, 6)
      for (let k = 0; k <= 3; k++) pb.cyl(0.022, 1.0, x + s * w / 2, h * k / 3 + 0.5, z + dir * run * k / 3, railMat, 6)
    }
  }
  return run
}

// 池内水尺标尺贴图（暴雨缓冲水位直观对比）
function gaugeMat() {
  const c = document.createElement('canvas'); c.width = 64; c.height = 256; const g = c.getContext('2d')
  g.fillStyle = '#e2e8f0'; g.fillRect(0, 0, 64, 256)
  for (let i = 0; i < 16; i++) {
    g.fillStyle = i < 4 ? '#dc2626' : '#1d4ed8'
    if (i % 2 === 0) g.fillRect(0, i * 16, 36, 16)
    g.fillStyle = '#0f172a'; g.fillRect(36, i * 16, 28, 2)
  }
  const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; return new THREE.MeshStandardMaterial({ map: t, roughness: 0.5 })
}

const X0 = -10.4, XS = -7.2, XP = 4.6, X1 = 8.4, ZW = 6.0, H = 4.9, T = 0.35
const WL_BASE = 3.12, WL_MAX = 4.28

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const lowGpu = !!opts.lowGpu
  const pb = new PartBuilder(), equip = []
  const C0 = M.concrete, CD = M.concreteDark
  const SS = std(0xcbd6e2, 0.35, 0.35)
  const FRP_DISK = std(0x3a7ca5, 0.42, 0.08)

  // ── 1. 分格钢筋混凝土池体 ──
  pb.box(X1 - X0 + 2 * T + 0.4, 0.28, 2 * ZW + 2 * T + 0.4, (X0 + X1) / 2, -0.14, 0, CD)
  pb.box(X1 - X0 + 2 * T, H, T, (X0 + X1) / 2, 0, -ZW - T / 2, C0)
  pb.box(X1 - X0 + 2 * T, H, T, (X0 + X1) / 2, 0, ZW + T / 2, C0)
  pb.box(T, H, 2 * ZW, X0 - T / 2, 0, 0, C0)
  pb.box(T, H, 2 * ZW, X1 + T / 2, 0, 0, C0)
  // 压顶条 + 外墙分缝与壁柱
  for (const z of [-ZW - T / 2, ZW + T / 2]) pb.boxC(X1 - X0 + 2 * T + 0.12, 0.12, T + 0.12, (X0 + X1) / 2, H + 0.06, z, CD)
  for (const x of [X0 - T / 2, X1 + T / 2]) pb.boxC(T + 0.12, 0.12, 2 * ZW + 0.12, x, H + 0.06, 0, CD)
  for (let x = X0 + 2; x < X1; x += 3) for (const z of [-ZW - T - 0.005, ZW + T + 0.005]) {
    pb.boxC(0.04, H - 0.3, 0.02, x, H / 2, z, CD)
    pb.box(0.24, H - 0.15, 0.14, x, 0, z + Math.sign(z) * 0.07, C0)
  }
  // 池底泥砂斜坡层
  pb.box(X1 - X0, 0.35, 2 * ZW, (X0 + X1) / 2, 0, 0, M.sludge)

  // 格栅前集水区隔墙（XS = -7.2，顶部低堰 + 两个配水连通口）
  pb.box(0.28, H - 0.55, 2.2, XS, 0, -ZW + 1.1, C0)
  pb.box(0.28, H - 0.55, 2.6, XS, 0, 0, C0)
  pb.box(0.28, H - 0.55, 2.2, XS, 0, ZW - 1.1, C0)
  pb.box(0.28, 1.5, 2 * ZW, XS, 0, 0, C0) // 底部拦砂墙
  pb.box(0.32, 0.1, 2 * ZW, XS, H - 0.55, 0, CD)

  // 中隔墙（z = 0，把主池分为南/北两格；中间开连通口以便流量均衡）
  for (const [xa, xb] of [[XS + 0.14, -2.5], [0.5, XP]]) pb.box(xb - xa, H - 0.35, 0.28, (xa + xb) / 2, 0, 0, C0)
  pb.box(3.0, 1.4, 0.28, -1.0, 0, 0, C0)
  pb.box(3.0, 1.2, 0.28, -1.0, H - 1.55, 0, C0)
  // 格栅集水区中导流墙（将两格格栅进水通道分开）
  pb.box(XS - X0, H - 0.6, 0.25, (X0 + XS) / 2, 0, 0, C0)

  // 泵坑分隔墙 + 检修盖板（局部敞开可见水下提升泵）
  pb.box(0.28, H - 0.5, 2 * ZW, XP, 0, 0, C0)
  pb.box(X1 - XP, 0.24, 2 * ZW, (XP + X1) / 2, H - 0.24, 0, CD)
  pb.boxC(0.3, 0.55, 2 * ZW, XP + 0.15, H - 0.52, 0, C0)
  // 水位标尺（贴于北格前池壁内侧与南格壁内侧，暴雨水位上涨明显可感）
  pb.boxC(0.03, 3.6, 0.24, -1.5, 2.6, ZW - 0.02, gaugeMat())

  // ── 2. 进水管与电动进水阀 + 格栅前集水区（2 台倾斜式机械细格栅） ──
  pipeRun(pb, [[X0 - 3.0, 0.5, -3.2], [X0 - 1.1, 0.5, -3.2], [X0 - 1.1, 2.75, -3.2], [X0 - T, 2.75, -3.2]], 0.35, M.pipeGray, 18)
  pb.box(1.6, 0.6, 1.6, X0 - 3.0, 0, -3.2, CD)
  const iv = new THREE.Group(); iv.name = '进水电动阀'
  { const p = new PartBuilder(); valve(p, [X0 - 1.1, 1.65, -3.2], 'y', 0.35, M.pipeBlue, M.motorBlue); p.build(iv) }
  group.add(iv)
  equip.push({ key: 'inlet-valve', category: '阀门', object: iv, label: '进水电动阀' })
  // 应急溢流管口（WL_MAX + 0.25）
  pb.boxC(0.04, 0.45, 1.4, X0 + 0.02, WL_MAX + 0.25, 3.5, M.black)

  // 格栅前集水区：2 台倾斜拦截细格栅（栅渣斗并入静态层以精简 draw call）
  for (const [si, gz] of [-3.0, 3.0].entries()) {
    const gx = -8.7
    pb.box(0.6, 0.5, 0.9, gx + 1.1, H - 0.1, gz, M.darkGray)
    const sg = new THREE.Group(); sg.name = `${si + 1}#集水区格栅机`
    const sp = new PartBuilder()
    // 倾斜 70° 不锈钢机架 + 栅条 + 顶部驱动电机
    for (const dz of [-0.95, 0.95]) sp.boxC(0.18, 4.6, 0.1, gx, 2.5, gz + dz, SS, 0, 0, -0.32)
    for (let k = -4; k <= 4; k++) sp.boxC(0.04, 4.3, 0.03, gx + 0.05, 2.45, gz + k * 0.2, SS, 0, 0, -0.32)
    sp.boxC(0.6, 0.5, 2.1, gx + 0.72, H + 0.15, gz, SS)
    sp.cyl(0.16, 0.45, gx + 0.72, H + 0.55, gz + 0.7, M.motorBlue, 14, Math.PI / 2, 0, 0)
    sp.build(sg); group.add(sg)
    equip.push({ key: `screen-${si + 1}`, category: '格栅机', object: sg, label: sg.name })
  }

  // ── 3. 多台大流量潜污提升泵（×4，3用1备）+ 地上标准化多泵出水管廊 ──
  const pumpZ = [-4.35, -1.45, 1.45, 4.35], PXp = 6.2
  const pumpMat = M.motorBlue
  pumpZ.forEach((z, idx) => {
    // 水下大流量潜污泵体 + 自耦底座 + 双导向杆
    pb.cyl(0.42, 1.15, PXp, 0.98, z, pumpMat, 20)
    pb.cyl(0.5, 0.26, PXp, 1.66, z, pumpMat, 20)
    pb.add(new THREE.CylinderGeometry(0.56, 0.66, 0.46, 20), M.darkGray, PXp, 0.42, z)
    pb.cyl(0.12, 0.08, PXp, 1.84, z, SS, 10)
    pb.box(0.62, 0.3, 0.82, PXp + 0.82, 0.2, z, M.darkGray)
    for (const dz of [-0.2, 0.2]) pb.cyl(0.032, H - 0.4, PXp + 0.55, (H - 0.4) / 2 + 0.2, z + dz, SS, 8)
    // 出水立管 → 地上多泵管廊水平支管（配橡胶软接 + 止回阀 + 电动闸阀 + 压力表）
    const pipeX = X1 + 0.8
    pipeRun(pb, [[PXp + 0.82, 0.5, z], [PXp + 0.82, H + 0.62, z], [pipeX + 1.4, H + 0.62, z]], 0.17, M.pipeGray, 14)
    pb.cyl(0.21, 0.18, PXp + 1.25, H + 0.62, z, M.black, 12, 0, 0, Math.PI / 2)       // 柔性软接头
    valve(pb, [PXp + 1.75, H + 0.62, z], 'x', 0.16, SS, M.darkGray, { act: 'wheel' }) // 止回阀
    valve(pb, [pipeX + 0.65, H + 0.62, z], 'x', 0.16, M.pipeBlue, M.motorBlue)       // 电动闸阀
    pb.cyl(0.08, 0.04, pipeX + 0.2, H + 0.92, z + 0.14, M.ivory, 12, Math.PI / 2)    // 压力表
    // 起吊链 + 检修格栅框
    pipe(pb, [PXp, 1.85, z], [PXp, H + 3.0, z], 0.012, SS, 4)
    pb.boxC(1.45, 0.08, 1.55, PXp + 0.18, H + 0.04, z, M.steel)
    pb.boxC(1.25, 0.04, 1.35, PXp + 0.18, H + 0.1, z, M.grating)
  })
  // 地上大口径出水总管廊（沿 z 汇流 → 电磁流量计 → 管廊支架）
  const hdrX = X1 + 2.2
  pipeRun(pb, [[hdrX, H + 0.62, -ZW - 1.1], [hdrX, H + 0.62, ZW + 0.2]], 0.3, M.pipeGray, 18)
  pipeRun(pb, [[hdrX, H + 0.62, -ZW - 1.1], [hdrX, 0.52, -ZW - 1.1], [hdrX + 1.9, 0.52, -ZW - 1.1]], 0.3, M.pipeGray, 18)
  for (const z of pumpZ) flange(pb, [hdrX, H + 0.62, z], 'x', 0.24, SS, 0.06)
  // 管廊钢架立柱与托梁
  for (const z of [-ZW + 0.4, -1.5, 1.5, ZW - 0.4]) {
    pb.box(0.22, H + 0.35, 0.22, hdrX - 0.7, 0, z, M.steel)
    pb.box(0.22, H + 0.35, 0.22, hdrX + 0.25, 0, z, M.steel)
    pb.boxC(1.2, 0.18, 0.22, hdrX - 0.22, H + 0.28, z, M.steel)
  }
  // 电磁流量计（可拾取）
  const fm = new THREE.Group(); fm.name = '出水电磁流量计'
  {
    const fp = new PartBuilder()
    fp.cyl(0.44, 0.55, hdrX + 1.0, 0.52, -ZW - 1.1, SS, 20, 0, 0, Math.PI / 2)
    fp.boxC(0.32, 0.32, 0.22, hdrX + 1.0, 1.08, -ZW - 1.1, M.ivory)
    fp.build(fm); group.add(fm)
  }
  equip.push({ key: 'flowmeter-1', category: '仪表', object: fm, label: '出水电磁流量计' })

  // ── 4. 起吊龙门梁 + 电动葫芦（沿 z） ──
  for (const z of [-ZW + 0.3, ZW - 0.3]) {
    pb.box(0.25, 3.0, 0.25, PXp, H, z, M.steel)
    pb.box(0.25, 3.0, 0.25, PXp + 0.2, H, z, M.steel)
  }
  pb.boxC(0.3, 0.4, 2 * ZW, PXp + 0.1, H + 3.1, 0, M.railing)
  pb.boxC(0.12, 0.05, 2 * ZW, PXp + 0.1, H + 2.88, 0, M.railing)

  // ── 5. 搅拌机支撑桥架（双曲面跨桥 + 潜水推进导杆起吊架） ──
  const hyperPos = [[-1.4, -3.0], [-1.4, 3.0]]
  hyperPos.forEach(([hx, hz]) => {
    const z0 = Math.sign(hz) < 0 ? -ZW : 0, z1 = Math.sign(hz) < 0 ? 0 : ZW
    for (const dx of [-0.55, 0.55]) pb.boxC(0.16, 0.34, ZW, hx + dx, H + 0.17, (z0 + z1) / 2, M.steel)
    pb.boxC(1.25, 0.06, ZW, hx, H + 0.36, (z0 + z1) / 2, M.grating)
    railLine(pb, hx - 0.62, z0 + 0.2, hx - 0.62, z1 - 0.2, H + 0.39)
    railLine(pb, hx + 0.62, z0 + 0.2, hx + 0.62, z1 - 0.2, H + 0.39)
    pb.box(0.85, 0.32, 0.85, hx, H + 0.39, hz, M.darkGray) // 减速机底座
  })

  const subMixers = [[-5.0, -3.1, 0.35], [2.2, 3.1, -0.35 + Math.PI]]
  for (const [mx, mz] of subMixers) {
    const wz = Math.sign(mz) * ZW
    // Stainless twin guide bars, wall anchors and lift cable terminate over each mixer.
    for (const dx of [-0.12, 0.12]) {
      pb.cyl(0.035, H + 0.45, mx + dx, (H + 0.45) / 2, wz - Math.sign(mz) * 0.25, M.steel, 8)
      for (const y of [0.55, 1.85, 3.15, 4.45]) {
        pb.boxC(0.08, 0.07, 0.08, mx + dx, y, wz - Math.sign(mz) * 0.25, M.darkGray)
      }
    }
    pb.boxC(0.46, 0.1, 0.18, mx, H + 0.15, wz - Math.sign(mz) * 0.25, M.steel)
    pb.cyl(0.018, 2.2, mx, H + 1.25, wz - Math.sign(mz) * 0.25, M.chrome, 6)
    pb.add(new THREE.TorusGeometry(0.055, 0.012, 5, 12), M.chrome, mx, H + 0.16, wz - Math.sign(mz) * 0.25, Math.PI / 2)
    pb.boxC(0.12, H + 0.3, 0.12, mx, (H + 0.3) / 2 + 0.1, wz - Math.sign(mz) * 0.25, SS)
    pb.boxC(0.6, 0.2, 0.6, mx, H + 0.1, wz + Math.sign(mz) * 0.1, M.steel)
    pb.cyl(0.07, 2.0, mx, H + 1.1, wz + Math.sign(mz) * 0.1, M.steel, 10)
    pb.boxC(0.08, 0.08, 1.0, mx, H + 2.05, wz - Math.sign(mz) * 0.35, M.steel)
    pb.boxC(0.18, 0.25, 0.25, mx, H + 1.0, wz + Math.sign(mz) * 0.25, M.darkGray)
    pipe(pb, [mx, H + 2.0, wz - Math.sign(mz) * 0.8], [mx, 3.0, wz - Math.sign(mz) * 0.6], 0.01, SS, 4)
  }

  // ── 6. 走道板、黄色安全护栏、钢梯、超声波液位计、控制柜 ──
  for (const s of [-1, 1]) {
    pb.box(X1 - X0 + 1.2, 0.06, 1.05, (X0 + X1) / 2, H, s * (ZW + T + 0.52), M.grating)
    for (let x = X0; x <= X1; x += 2.5) pb.boxC(0.12, 0.3, 0.95, x, H - 0.15, s * (ZW + T + 0.45), M.steel)
  }
  // 中隔墙检修走道 + 黄色护栏
  pb.box(XP - X0, 0.06, 1.0, (X0 + XP) / 2, H, 0, M.grating)
  railLine(pb, X0, -0.5, XP, -0.5, H)
  railLine(pb, X0, 0.5, XP, 0.5, H)
  // 外圈护栏 & 横隔墙护栏
  railLine(pb, X0 - T, ZW + T + 1.05, X1 + T, ZW + T + 1.05, H)
  railLine(pb, X0 - T, -ZW - T - 1.05, X1 + T, -ZW - T - 1.05, H)
  railLine(pb, X0, ZW, XP, ZW, H, { toe: false }); railLine(pb, X0, -ZW, XP, -ZW, H, { toe: false })
  railLine(pb, X0, -ZW, X0, ZW, H, { toe: false }); railLine(pb, XS, -ZW, XS, ZW, H, { toe: false }); railLine(pb, XP, -ZW, XP, ZW, H)
  // Fixed access ladder on the north wall, with wall brackets and extended grab rails.
  const ladderX = X0 + 1.0, ladderZ = ZW + T / 2 + 0.04, ladderTop = H + 0.42
  for (const dx of [-0.23, 0.23]) {
    pb.cyl(0.025, ladderTop, ladderX + dx, ladderTop / 2, ladderZ, M.chrome, 8)
    pb.boxC(0.12, 0.08, 0.14, ladderX + dx, H - 0.35, ladderZ - 0.04, M.steel)
    pb.boxC(0.12, 0.08, 0.14, ladderX + dx, H * 0.55, ladderZ - 0.04, M.steel)
  }
  for (let y = 0.32; y < ladderTop; y += 0.28) pb.cyl(0.018, 0.46, ladderX, y, ladderZ, M.chrome, 8, 0, 0, Math.PI / 2)
  for (const dx of [-0.23, 0.23]) pb.cyl(0.025, 0.72, ladderX + dx, H + 0.36, ladderZ, M.chrome, 8)
  // Stainless staff gauge with contrasting decimetre marks and a protected level-transmitter head.
  pb.boxC(0.08, 3.45, 0.035, X0 + 0.55, 2.55, ZW - T / 2 + 0.02, M.ivory)
  if (!lowGpu) for (let i = 0; i <= 17; i++) {
    const y = 0.86 + i * 0.2, len = i % 5 === 0 ? 0.22 : 0.12
    pb.boxC(0.025, 0.018, len, X0 + 0.55, y, ZW - T / 2 + 0.042, i % 5 === 0 ? M.red : M.darkGray)
  }
  pb.boxC(0.34, 0.28, 0.22, X0 + 1.48, H + 0.98, -1.2, M.ivory)
  pb.boxC(0.24, 0.08, 0.025, X0 + 1.48, H + 1.01, -1.075, M.screen)
  pb.cyl(0.035, 0.62, X0 + 1.48, H + 0.42, -1.2, M.steel, 10)
  if (!lowGpu) for (const x of [X0 + 1.37, X0 + 1.59]) pb.cyl(0.024, 0.04, x, H + 1.11, -1.05, M.green, 8, Math.PI / 2)
  const run = stairs(pb, -6.2, ZW + T + 1.65, H, 1.0, M.grating, { dir: 1, axis: 'x' })
  pb.box(1.2, 0.06, 1.25, -6.2 + run + 0.6, H, ZW + T + 1.55, M.grating)
  // 超声波液位计
  pb.boxC(1.4, 0.08, 0.08, X0 + 0.9, H + 0.6, -1.2, M.steel); pb.cyl(0.04, 0.6, X0 + 0.2, H + 0.3, -1.2, M.steel, 8)
  pb.cyl(0.09, 0.25, X0 + 1.5, H + 0.42, -1.2, M.ivory, 16); pb.boxC(0.22, 0.28, 0.12, X0 + 0.2, H + 0.95, -1.2, M.ivory)
  // 控制柜
  const lamps = controlBox(pb, group, X1 - 1.0, H + 0.03, ZW + T + 0.55, 0, { w: 0.85, h: 1.35, d: 0.36, legs: false })
  pb.build(group)

  // ── 7. 动态可升降缓冲液面（支持暴雨工况水位抬升） ──
  const wMat = waterMat(C.influent, 0.68, 'rgba(255,250,225,0.26)'); wMat.map.repeat.set(4, 3)
  const waterMain = new THREE.Mesh(new THREE.PlaneGeometry(XP - X0, 2 * ZW), wMat)
  waterMain.rotation.x = -Math.PI / 2; waterMain.position.set((X0 + XP) / 2, WL_BASE, 0); waterMain.renderOrder = 2; waterMain.userData.noPick = true
  group.add(waterMain)

  const wMat2 = waterMat(C.influentDeep, 0.9); wMat2.map.repeat.set(1, 3)
  const waterPump = new THREE.Mesh(new THREE.PlaneGeometry(X1 - XP, 2 * ZW), wMat2)
  waterPump.rotation.x = -Math.PI / 2; waterPump.position.set((XP + X1) / 2, WL_BASE - 0.08, 0); waterPump.renderOrder = 2; waterPump.userData.noPick = true
  group.add(waterPump)

  // ── 8. 运动件：双曲面搅拌机 ×2 + 防缠绕潜水推进器 ×2 + 提升泵拾取代理 + 电动葫芦 ──
  const hyperRotors = []
  hyperPos.forEach(([hx, hz], i) => {
    const g = new THREE.Group(); g.name = `${i + 1}#防缠绕双曲面搅拌机`
    const p = new PartBuilder()
    // 顶部立式驱动减速机 + 电机
    p.cyl(0.26, 0.45, 0, H + 0.92, 0, M.motorBlue, 18)
    p.cyl(0.22, 0.42, 0, H + 1.35, 0, M.motorBlue, 18)
    p.cyl(0.06, H - 0.2, 0, (H - 0.2) / 2 + 0.6, 0, SS, 10)
    // 水下双曲面叶轮盘（双层倒置锥盘 + 8 条放射弧形防缠绕导流叶）
    p.add(new THREE.CylinderGeometry(0.18, 1.15, 0.45, 24), FRP_DISK, 0, 1.15, 0)
    p.add(new THREE.CylinderGeometry(1.15, 1.22, 0.08, 24), FRP_DISK, 0, 0.89, 0)
    for (let k = 0; k < 8; k++) {
      const a = k * Math.PI / 4
      p.boxC(0.75, 0.14, 0.05, Math.cos(a) * 0.65, 1.15, Math.sin(a) * 0.65, SS, 0, -a + 0.35, 0.35)
    }
    p.build(g); g.position.set(hx, 0, hz); group.add(g); hyperRotors.push(g)
    equip.push({ key: `hyper-mixer-${i + 1}`, category: '搅拌器', object: g, label: g.name })
  })

  const subProps = []
  subMixers.forEach(([mx, mz, yaw], i) => {
    const g = new THREE.Group(); g.name = `${i + 1}#防缠绕潜水推进器`
    const p = new PartBuilder()
    p.cyl(0.24, 0.8, 0, 0, 0, M.motorBlue, 18, 0, 0, Math.PI / 2)
    p.add(new THREE.SphereGeometry(0.24, 14, 8, 0, Math.PI), M.motorBlue, -0.4, 0, 0, 0, -Math.PI / 2, 0)
    p.boxC(0.28, 0.28, 0.28, 0.1, 0.24, 0, M.motorBlue)
    // 防缠绕流线导流罩（圆环护圈）
    p.add(new THREE.CylinderGeometry(0.46, 0.46, 0.34, 20, 1, true), SS, 0.66, 0, 0, 0, 0, Math.PI / 2)
    p.build(g)
    const prop = new THREE.Group(); const pp = new PartBuilder()
    pp.add(new THREE.SphereGeometry(0.11, 10, 8), SS, 0, 0, 0)
    // 后掠防缠绕三叶螺旋桨
    for (let k = 0; k < 3; k++) {
      const a = k * 2 * Math.PI / 3
      pp.add(new THREE.BoxGeometry(0.05, 0.42, 0.19), SS, 0, Math.cos(a) * 0.24, Math.sin(a) * 0.24, a, 0.25, 0.42)
    }
    pp.build(prop); prop.position.set(0.66, 0, 0); g.add(prop); subProps.push(prop)
    g.position.set(mx, 2.25, mz - Math.sign(mz) * 0.6); g.rotation.y = yaw; group.add(g)
    equip.push({ key: `mixer-${i + 1}`, category: '搅拌器', object: g, label: g.name })
  })

  // 水花微动粒子（InstancedMesh：随液位 WL 抬升并在搅拌区翻涌微动）
  const SPLASH_N = 64
  const splashIM = new THREE.InstancedMesh(
    new THREE.CylinderGeometry(0.14, 0.18, 0.04, 10),
    new THREE.MeshStandardMaterial({ color: 0xe6f6ff, roughness: 0.25, transparent: true, opacity: 0.62, depthWrite: false }),
    SPLASH_N
  )
  splashIM.userData.noPick = true; splashIM.frustumCulled = false; splashIM.renderOrder = 3
  const splashSeeds = []
  for (let i = 0; i < SPLASH_N; i++) {
    const src = i < 40 ? hyperPos[i % 2] : [subMixers[i % 2][0] + 0.9 * Math.cos(subMixers[i % 2][2]), subMixers[i % 2][1] - Math.sign(subMixers[i % 2][1]) * 0.6]
    const ang = (i * 2.399) % (Math.PI * 2), rad = 0.25 + ((i * 17) % 10) * 0.14
    splashSeeds.push({ cx: src[0], cz: src[1], ang, rad, ph: i * 0.7 })
  }
  group.add(splashIM)
  const _so = new THREE.Object3D()
  const updateSplash = (t, wl, run, storm) => {
    splashIM.visible = run
    if (!run) return
    const amp = 1 + storm * 0.6
    splashSeeds.forEach((s, i) => {
      const a = s.ang + t * (1.2 + storm * 0.9)
      const r = s.rad * (0.88 + 0.16 * Math.sin(t * 3 + s.ph))
      _so.position.set(s.cx + Math.cos(a) * r, wl + 0.03 + 0.025 * amp * Math.sin(t * 5 + s.ph), s.cz + Math.sin(a) * r)
      const sc = (0.7 + 0.55 * Math.sin(t * 4 + s.ph)) * amp
      _so.scale.set(sc, 1, sc); _so.rotation.y = -a; _so.updateMatrix()
      splashIM.setMatrixAt(i, _so.matrix)
    })
    splashIM.instanceMatrix.needsUpdate = true
  }

  // 潜污泵拾取代理（×4）
  pumpZ.forEach((z, i) => {
    const proxy = new THREE.Mesh(new THREE.BoxGeometry(1.4, 2.0, 1.3), new THREE.MeshBasicMaterial({ visible: false }))
    proxy.position.set(PXp + 0.3, 1.0, z); proxy.name = `${i + 1}#提升泵`; group.add(proxy)
    equip.push({ key: `pump-${i + 1}`, category: '水泵', object: proxy, label: proxy.name })
  })

  // 电动葫芦（小车可往复）
  const hoist = new THREE.Group(); hoist.name = '电动葫芦'
  const hp = new PartBuilder()
  hp.boxC(0.5, 0.3, 0.6, 0, 0, 0, M.yellow)
  hp.cyl(0.18, 0.6, 0, -0.3, 0, M.darkGray, 16, Math.PI / 2, 0, 0)
  hp.boxC(0.3, 0.3, 0.3, 0, -0.65, 0.2, M.darkGray)
  pipe(hp, [0, -0.6, 0], [0, -1.6, 0], 0.012, SS, 4)
  hp.boxC(0.12, 0.15, 0.06, 0, -1.68, 0, M.red)
  hp.build(hoist); hoist.position.set(PXp + 0.1, H + 2.72, 0); group.add(hoist)

  plate(group, '调节缓冲池', 0.2, 2.6, ZW + T + 0.02, 3.0, 0.8, 0)

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(-1, 7.6, 0)
  group.userData.equip = equip
  let cur = opts.status || 'run'
  const setStatus = (st) => { cur = st; applyLamps(lamps, st) }
  setStatus(cur); group.userData.setStatus = setStatus

  let curWL = WL_BASE
  group.userData.animate = (t, dt, status, stormIntensity = 0) => {
    const st = status || cur; if (st !== cur) setStatus(st)
    const storm = Math.max(0, Math.min(1, Number(stormIntensity) || 0))
    const run = st === 'run'

    // 暴雨工况液位显著抬升缓冲（3.12m → 4.28m，逼近 4.4m 溢流线）
    const targetWL = WL_BASE + storm * (WL_MAX - WL_BASE)
    curWL += (targetWL - curWL) * Math.min(1, dt * 2.4)
    waterMain.position.y = curWL
    waterPump.position.y = curWL - 0.08

    if (run) {
      const boost = 1 + storm * 0.8
      for (const h of hyperRotors) h.rotation.y += 2.2 * boost * dt
      for (const p of subProps) p.rotation.x += 9.5 * boost * dt
      wMat.map.offset.x = (t * 0.035 * boost) % 1
      wMat.map.offset.y = Math.sin(t * 0.25) * 0.05
      wMat2.map.offset.y = (t * 0.055 * boost) % 1
      hoist.position.z = Math.sin(t * 0.16) * 4.35
      updateSplash(t, curWL, true, storm)
    } else {
      updateSplash(t, curWL, false, 0)
    }
    if (st === 'fault' && lamps.red) lamps.red.material.emissiveIntensity = 0.6 + 0.6 * Math.abs(Math.sin(t * 5))
  }
  return group
}
