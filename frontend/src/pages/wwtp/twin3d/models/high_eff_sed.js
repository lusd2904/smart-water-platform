// 高效沉淀池（高密度沉淀池 / Densadeg 型）：混合池 → 絮凝池（导流筒+提升搅拌）→ 预沉/斜管沉淀区（集水槽+中心传动浓缩刮泥机）+ 污泥回流/剩余污泥泵 + 加药
import * as THREE from 'three'
import { M, lampMat, statusColor } from '../core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../core/builder.js'
import { signalTower, applyLamps } from '../core/common.js'
import { C, P } from '../core/palette.js'

export const meta = {
  type: 'high_eff_sed',
  name: '高效沉淀池',
  refs: [
    '高效沉淀池组成：混合反应区+推流反应区，澄清区含预沉、斜管沉淀及浓缩区；导流筒+提升式搅拌机；中心传动浓缩刮泥机、出水槽、斜管 http://www.jbya.net/readpro.asp?id=67',
    'Densadeg 高密度澄清池设计（快速混合池、推流反应、斜管上升流速20~40m/h、污泥外循环） http://files.h2o-china.com/paper/200802/111781203555757.pdf',
    '工程实例：混合池3×3m、絮凝池16×5.4m、沉淀池16×16m、斜管斜长1.5m、中心传动刮泥机 https://m.dragongams.com/mnews/20200310/1052541.shtml',
    '工程实例：高效沉淀池2组、混合池1.3×1.3、絮凝池2.8×2.8、沉淀池5.5×5.5、悬挂中心传动刮泥机 https://panjin.gov.cn:803/uploadfile/files/20250421141533463.pdf',
    'Veolia Densadeg XRC 外观参考 https://www.youtube.com/watch?v=CsS2LV_HfOg',
  ],
  size: { w: 31, d: 16.4, h: 7.2 },
}

// ───────── 本文件内部工具（各模型自带，避免改动 core/） ─────────
const _UP = new THREE.Vector3(0, 1, 0)
const _q0 = new THREE.Quaternion(), _e0 = new THREE.Euler()
const std = (color, roughness = 0.55, metalness = 0.1, extra = {}) => new THREE.MeshStandardMaterial({ color, roughness, metalness, ...extra })
// 两点间圆管
function pipe(pb, a, b, r, mat, seg = 12) {
  const va = new THREE.Vector3(...a), vb = new THREE.Vector3(...b), d = vb.clone().sub(va), len = d.length()
  if (len < 1e-4) return
  _q0.setFromUnitVectors(_UP, d.normalize()); _e0.setFromQuaternion(_q0)
  pb.add(new THREE.CylinderGeometry(r, r, len, seg), mat, (va.x + vb.x) / 2, (va.y + vb.y) / 2, (va.z + vb.z) / 2, _e0.x, _e0.y, _e0.z)
}
// 折线管道（拐点加弯头球）
function pipeRun(pb, pts, r, mat, seg = 12) {
  for (let i = 0; i < pts.length - 1; i++) pipe(pb, pts[i], pts[i + 1], r, mat, seg)
  for (let i = 1; i < pts.length - 1; i++) pb.add(new THREE.SphereGeometry(r * 1.02, seg, 8), mat, ...pts[i])
}
// 法兰盘（沿 axis 方向的薄圆盘）axis: 'x'|'y'|'z'
function flange(pb, p, axis, r, mat, t = 0.04) {
  const rx = axis === 'z' ? Math.PI / 2 : 0, rz = axis === 'x' ? Math.PI / 2 : 0
  pb.add(new THREE.CylinderGeometry(r, r, t, 16), mat, p[0], p[1], p[2], rx, 0, rz)
}
// 蝶阀/闸阀：管径 r，阀体 + 两法兰 + 执行器
function valve(pb, p, axis, r, bodyMat, actMat, { act = 'box', up = 1 } = {}) {
  const off = r * 0.55
  const d = axis === 'x' ? [off, 0, 0] : axis === 'z' ? [0, 0, off] : [0, off, 0]
  flange(pb, [p[0] - d[0], p[1] - d[1], p[2] - d[2]], axis, r * 1.45, bodyMat, r * 0.22)
  flange(pb, [p[0] + d[0], p[1] + d[1], p[2] + d[2]], axis, r * 1.45, bodyMat, r * 0.22)
  flange(pb, p, axis, r * 1.25, bodyMat, r * 0.9)
  const h = r * 1.6
  pb.cyl(r * 0.18, h, p[0], p[1] + up * (r * 1.2 + h / 2 - r * 0.3), p[2], M.steel, 8)
  const ay = p[1] + up * (r * 1.2 + h)
  if (act === 'box') { pb.boxC(r * 1.5, r * 1.1, r * 1.1, p[0], ay, p[2], actMat); pb.cyl(r * 0.35, r * 0.4, p[0], ay + up * r * 0.7, p[2], actMat, 12) }
  else pb.add(new THREE.TorusGeometry(r * 0.9, r * 0.09, 6, 18), actMat, p[0], ay, p[2], Math.PI / 2, 0, 0)
}
// 直线栏杆：立柱 + 扶手 + 中横杆 + 踢脚板
function railLine(pb, x1, z1, x2, z2, y, { h = 1.1, mat = M.railing, step = 1.5, toe = true } = {}) {
  const dx = x2 - x1, dz = z2 - z1, len = Math.hypot(dx, dz), ry = Math.atan2(-dz, dx)
  const n = Math.max(1, Math.round(len / step))
  for (let i = 0; i <= n; i++) { const t = i / n; pb.cyl(0.024, h, x1 + dx * t, y + h / 2, z1 + dz * t, mat, 6) }
  const cx = (x1 + x2) / 2, cz = (z1 + z2) / 2
  pb.add(new THREE.CylinderGeometry(0.026, 0.026, len, 6), mat, cx, y + h, cz, 0, ry, Math.PI / 2)
  pb.add(new THREE.CylinderGeometry(0.018, 0.018, len, 6), mat, cx, y + h * 0.52, cz, 0, ry, Math.PI / 2)
  if (toe) pb.add(new THREE.BoxGeometry(len, 0.1, 0.012), mat, cx, y + 0.05, cz, 0, ry, 0)
}
// 圆弧栏杆
function railArc(pb, r, a0, a1, y, { h = 1.1, mat = M.railing, step = 1.6, cx = 0, cz = 0 } = {}) {
  const n = Math.max(2, Math.round(Math.abs(a1 - a0) * r / step))
  let px, pz
  for (let i = 0; i <= n; i++) {
    const a = a0 + (a1 - a0) * i / n, x = cx + Math.cos(a) * r, z = cz + Math.sin(a) * r
    pb.cyl(0.024, h, x, y + h / 2, z, mat, 6)
    if (i > 0) {
      const len = Math.hypot(x - px, z - pz), ry = Math.atan2(-(z - pz), x - px)
      pb.add(new THREE.CylinderGeometry(0.026, 0.026, len, 6), mat, (x + px) / 2, y + h, (z + pz) / 2, 0, ry, Math.PI / 2)
      pb.add(new THREE.CylinderGeometry(0.018, 0.018, len, 6), mat, (x + px) / 2, y + h * 0.52, (z + pz) / 2, 0, ry, Math.PI / 2)
    }
    px = x; pz = z
  }
}
// 翻转法线的几何（用于内壁）
function flipGeo(g) {
  g = g.index ? g.toNonIndexed() : g
  const p = g.attributes.position, n = g.attributes.normal, uv = g.attributes.uv
  for (let i = 0; i < p.count; i += 3) for (const a of [p, n, uv]) { if (!a) continue; const s = a.itemSize; for (let k = 0; k < s; k++) { const t = a.array[(i + 1) * s + k]; a.array[(i + 1) * s + k] = a.array[(i + 2) * s + k]; a.array[(i + 2) * s + k] = t } }
  for (let i = 0; i < n.array.length; i++) n.array[i] = -n.array[i]
  return g
}
// 圆环壁（外壁+内壁+顶面），可指定弧段
function ringWall(pb, r0, r1, y0, y1, mat, { seg = 96, a0 = 0, al = Math.PI * 2, top = true, cx = 0, cz = 0 } = {}) {
  const h = y1 - y0
  pb.add(new THREE.CylinderGeometry(r1, r1, h, seg, 1, true, a0, al), mat, cx, y0 + h / 2, cz)
  pb.add(flipGeo(new THREE.CylinderGeometry(r0, r0, h, seg, 1, true, a0, al)), mat, cx, y0 + h / 2, cz)
  if (top) pb.add(new THREE.RingGeometry(r0, r1, seg, 1, a0 - Math.PI / 2, al), mat, cx, y1, cz, -Math.PI / 2, 0, 0)
}
// 水面贴图（canvas 波纹，可做 offset 流动）
function waterTex(base = C.clarified, hi = 'rgba(255,255,255,0.16)', { lines = 70, size = 256 } = {}) {
  const c = document.createElement('canvas'); c.width = c.height = size; const g = c.getContext('2d')
  g.fillStyle = base; g.fillRect(0, 0, size, size)
  let s = 7; const rnd = () => (s = (s * 9301 + 49297) % 233280) / 233280
  const wrap = (fn) => { for (const ox of [-size, 0, size]) for (const oy of [-size, 0, size]) fn(ox, oy) }
  for (let i = 0; i < 160; i++) {   // 明暗斑块
    const x = rnd() * size, y = rnd() * size, r = 6 + rnd() * 22, light = rnd() > 0.5
    g.fillStyle = light ? 'rgba(255,255,255,0.03)' : 'rgba(0,20,30,0.035)'
    wrap((ox, oy) => { g.beginPath(); g.ellipse(x + ox, y + oy, r * 1.8, r, 0, 0, Math.PI * 2); g.fill() })
  }
  g.strokeStyle = hi; g.lineWidth = 1.2
  for (let i = 0; i < lines; i++) {   // 细碎波纹
    const y = rnd() * size, x = rnd() * size, w = 6 + rnd() * 16
    wrap((ox, oy) => { g.beginPath(); g.moveTo(x + ox, y + oy); g.quadraticCurveTo(x + ox + w / 2, y + oy - 2.5, x + ox + w, y + oy); g.stroke() })
  }
  const t = new THREE.CanvasTexture(c); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.colorSpace = THREE.SRGBColorSpace; t.anisotropy = 4; return t
}
function waterMat(base, opacity = 0.85, hi) {
  const map = waterTex(base, hi)
  return new THREE.MeshStandardMaterial({ map, color: 0xffffff, roughness: 0.12, metalness: 0.15, transparent: true, opacity, depthWrite: false })
}
// 铭牌（贴图平面）
function plate(group, text, x, y, z, w, h, ry = 0, opts = {}) {
  const cw = 1024, ch = Math.round(cw * h / w), fs = Math.min(ch * 0.62, (cw * 0.9) / Math.max(1, [...text].length * 0.98))
  const tex = textTexture(text, { w: cw, h: ch, bg: opts.bg || C.labelBg, color: opts.color || C.labelText, font: `bold ${Math.round(fs)}px "PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif` })
  const m = new THREE.Mesh(new THREE.PlaneGeometry(w, h), new THREE.MeshBasicMaterial({ map: tex, transparent: true }))
  m.position.set(x, y, z); m.rotation.y = ry; group.add(m); return m
}
// 现场控制箱 + 三色灯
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
// 简易楼梯（沿 +x 上升），宽 w，起点 (x,0,z) 升到 h
function stairs(pb, x, z, h, w, mat, { dir = 1, axis = 'x', railMat = M.railing } = {}) {
  const n = Math.ceil(h / 0.2), run = n * 0.25
  for (let i = 0; i < n; i++) {
    const t = (i + 0.5) * 0.25 * dir
    if (axis === 'x') pb.boxC(0.28, 0.04, w, x + t, (i + 1) * h / n - 0.02, z, mat); else pb.boxC(w, 0.04, 0.28, x, (i + 1) * h / n - 0.02, z + t, mat)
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
// 电机（卧式，沿 axis）
function motor(pb, x, y, z, r, len, axis = 'x', mat = M.motorBlue) {
  const rx = axis === 'z' ? Math.PI / 2 : 0, rz = axis === 'x' ? Math.PI / 2 : 0
  pb.add(new THREE.CylinderGeometry(r, r, len, 20), mat, x, y, z, rx, 0, rz)
  for (let i = 0; i < 8; i++) { const a = i / 8 * Math.PI * 2; const o = [Math.cos(a) * r, Math.sin(a) * r]; if (axis === 'x') pb.boxC(len * 0.8, 0.02, 0.02, x, y + o[0], z + o[1], mat); else pb.boxC(0.02, 0.02, len * 0.8, x + o[1], y + o[0], z, mat) }
  const e = axis === 'x' ? [len / 2 + 0.02, 0, 0] : [0, 0, len / 2 + 0.02]
  pb.add(new THREE.CylinderGeometry(r * 1.02, r * 1.02, 0.05, 20), M.darkGray, x - e[0], y, z - e[2], rx, 0, rz)
  pb.boxC(r * 0.8, r * 0.5, r * 0.8, x, y + r + r * 0.2, z, mat)
}


const H = 5.5, WL = 5.0, T = 0.3
const X0 = -15, XM = -12.5, XF = -5.2, XB = -4.0, XS = 4.0, XE = 5.3   // 分区边界
const ZW = 7.8                                       // 半宽（外墙内侧）
const TRAINS = [-3.9, 3.9]                           // 两个系列中心线
const TW = 7.5                                       // 单系列内宽

function tubeTex() {
  const c = document.createElement('canvas'); c.width = c.height = 128; const g = c.getContext('2d')
  g.fillStyle = C.lamella; g.fillRect(0, 0, 128, 128)
  g.strokeStyle = C.lamellaLine; g.lineWidth = 2
  const r = 8, w = Math.sqrt(3) * r
  for (let row = -1; row < 128 / (1.5 * r) + 1; row++) for (let col = -1; col < 128 / w + 1; col++) {
    const cx = col * w + (row % 2 ? w / 2 : 0), cy = row * 1.5 * r
    g.beginPath(); for (let k = 0; k < 6; k++) { const a = Math.PI / 6 + k * Math.PI / 3; g[k ? 'lineTo' : 'moveTo'](cx + r * Math.cos(a), cy + r * Math.sin(a)) } g.closePath(); g.stroke()
    g.fillStyle = 'rgba(40,70,90,0.35)'; g.beginPath(); g.arc(cx, cy, r * 0.45, 0, Math.PI * 2); g.fill()
  }
  const t = new THREE.CanvasTexture(c); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.colorSpace = THREE.SRGBColorSpace; return t
}

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder()
  const C = M.concrete, CD = M.concreteDark
  const ss = std(P.stainless, 0.3, 0.7)
  const peTank = std(P.pe, 0.6, 0.0)
  const pamTank = std(P.blueLight, 0.5, 0.1)
  const roofMat = new THREE.MeshStandardMaterial({ color: P.roofLight, roughness: 0.4, metalness: 0.3, transparent: true, opacity: 0.35, depthWrite: false, side: THREE.DoubleSide })

  // ── 底板 & 外墙 ──
  pb.box(XE - X0 + 0.6, 0.3, 2 * ZW + 0.9, (X0 + XE) / 2, -0.15, 0, CD)
  pb.box(XE - X0 + 2 * T, H, T, (X0 + XE) / 2, 0, -ZW - T / 2, C); pb.box(XE - X0 + 2 * T, H, T, (X0 + XE) / 2, 0, ZW + T / 2, C)
  pb.box(T, H, 2 * ZW, X0 - T / 2, 0, 0, C); pb.box(T, H, 2 * ZW, XE + T / 2, 0, 0, C)
  // 两系列中隔墙（顶部做 1.2m 走道）
  pb.box(XE - X0, H, 0.4, (X0 + XE) / 2, 0, 0, C)
  // 各区隔墙
  pb.box(T, H, 2 * ZW, XM, 0, 0, C)                         // 混合 | 絮凝
  pb.box(T, WL - 0.35, 2 * ZW, XF, 0, 0, C)                 // 絮凝 → 预沉（顶部溢流）
  pb.box(T, H - 2.0, 2 * ZW, XB, 2.0, 0, C)                 // 预沉挡墙（底部过流）
  pb.box(T, H, 2 * ZW, XS, 0, 0, C)                         // 沉淀区 | 出水渠
  // 墙顶压顶条（视觉厚度）
  for (const z of [-ZW - T / 2, ZW + T / 2]) pb.boxC(XE - X0 + 2 * T + 0.1, 0.12, T + 0.12, (X0 + XE) / 2, H + 0.06, z, CD)
  for (const x of [X0 - T / 2, XM, XS, XE + T / 2]) pb.boxC(T + 0.12, 0.12, 2 * ZW + 0.1, x, H + 0.06, 0, CD)
  // 外墙分缝
  for (let x = X0 + 2; x < XE; x += 3) for (const z of [-ZW - T - 0.005, ZW + T + 0.005]) pb.boxC(0.04, H - 0.3, 0.02, x, H / 2, z, CD)

  // 混合池：每系列一个 3×3 混合格，余下为进水渠（盖板）
  for (const zc of TRAINS) {
    const s = Math.sign(zc)
    pb.box(XM - X0, H, 0.25, (X0 + XM) / 2, 0, zc + s * 1.6, C)      // 混合格外侧墙
    const zch0 = zc + s * 1.72, zch1 = s * ZW
    pb.box(XM - X0, 0.06, Math.abs(zch1 - zch0), (X0 + XM) / 2, H - 0.06, (zch0 + zch1) / 2, M.grating)  // 进水渠盖板
  }
  // 斜管模块（蜂窝）
  const tt = tubeTex(); tt.repeat.set(6, 6)
  const tubeMat = new THREE.MeshStandardMaterial({ map: tt, roughness: 0.7, metalness: 0 })
  for (const zc of TRAINS) {
    pb.box(XS - XB - 0.5, 1.0, TW - 0.3, (XB + XS) / 2 + 0.1, WL - 1.45, zc, tubeMat)
    // 斜管支撑梁
    for (let i = 0; i < 5; i++) pb.boxC(0.12, 0.2, TW - 0.3, XB + 0.6 + i * 1.75, WL - 1.55, zc, ss)
  }
  // 集水槽（不锈钢，带淹没孔）+ 出水总渠
  for (const zc of TRAINS) {
    for (let i = 0; i < 5; i++) {
      const z = zc - TW / 2 + 0.75 + i * (TW - 1.5) / 4
      pb.boxC(XS - XB - 0.4, 0.5, 0.4, (XB + XS) / 2 + 0.2, WL - 0.1, z, ss)
      for (let k = 0; k < 12; k++) for (const sz of [-1, 1]) pb.cyl(0.03, 0.01, XB + 0.6 + k * 0.62, WL - 0.02, z + sz * 0.205, M.darkGray, 8, Math.PI / 2, 0, 0)
    }
  }
  // 出水渠末端出水管
  pipeRun(pb, [[XE + T, 3.2, -2.5], [XE + 1.6, 3.2, -2.5], [XE + 1.6, 0.6, -2.5], [XE + 1.6, 0.6, -ZW - 1.2]], 0.35, M.pipeGray, 18)
  flange(pb, [XE + 0.8, 3.2, -2.5], 'x', 0.47, M.pipeGray, 0.08)
  // 进水管（-X 端）
  for (const zc of TRAINS) {
    const z = zc + Math.sign(zc) * 2.8
    pipeRun(pb, [[X0 - 3.2, 0.6, z], [X0 - 1.3, 0.6, z], [X0 - 1.3, 3.6, z], [X0 - T, 3.6, z]], 0.3, M.pipeGray, 16)
    valve(pb, [X0 - 2.3, 0.6, z], 'x', 0.3, M.pipeBlue, M.motorBlue)
  }

  // ── 走道板（墙顶，带栏杆） ──
  const WY = H
  // 中隔墙走道
  pb.box(XS - X0, 0.06, 1.3, (X0 + XS) / 2, WY, 0, M.grating)
  railLine(pb, X0, -0.65, XS, -0.65, WY, {}); railLine(pb, X0, 0.65, XS, 0.65, WY, {})
  // 外侧墙走道（+Z 操作面 / -Z）
  for (const s of [-1, 1]) {
    pb.box(XE - X0 + 0.6, 0.06, 1.1, (X0 + XE) / 2, WY, s * (ZW + T + 0.55), M.grating)
    for (let x = X0; x <= XE; x += 2.5) pb.boxC(0.15, 0.3, 1.0, x, WY - 0.15, s * (ZW + T + 0.5), M.steel)
    railLine(pb, X0 - T, s * (ZW + T + 1.1), XE + T, s * (ZW + T + 1.1), WY, {})
    railLine(pb, X0 - T, s * ZW, XE + T, s * ZW, WY, { toe: false })
  }
  // 横向走道（混合|絮凝、出水渠）
  for (const x of [XM, XS + 0.65]) { pb.box(1.0, 0.06, 2 * ZW, x, WY, 0, M.grating); railLine(pb, x - 0.5, -ZW, x - 0.5, ZW, WY, {}); railLine(pb, x + 0.5, -ZW, x + 0.5, ZW, WY, {}) }
  // 楼梯（+Z 侧，沿 x 上升到走道）
  const run = stairs(pb, -10.5, ZW + T + 2.1, WY, 1.1, M.grating, { dir: 1, axis: 'x' })
  pb.box(1.2, 0.06, 1.3, -10.5 + run + 0.6, WY, ZW + T + 1.9, M.grating)

  // ── 絮凝池导流筒（静态） & 搅拌桥 ──
  const XFc = (XM + XF) / 2
  for (const zc of TRAINS) {
    ringWall(pb, 1.35, 1.42, 1.0, WL - 0.6, ss, { seg: 40, cx: XFc, cz: zc })
    pb.add(new THREE.CylinderGeometry(1.42, 2.1, 0.8, 40, 1, true), ss, XFc, 0.6, zc)   // 锥体
    for (let k = 0; k < 4; k++) { const a = k * Math.PI / 2; pb.boxC(0.05, 1.2, 0.5, XFc + Math.cos(a) * 1.2, WL - 1.4, zc + Math.sin(a) * 1.2, ss, 0, -a, 0) }  // 稳流栅
    // 搅拌桥（横跨絮凝池）
    for (const dz of [-0.7, 0.7]) pb.boxC(XF - XM, 0.35, 0.18, XFc, H + 0.17, zc + dz, M.steel)
    pb.boxC(1.8, 0.06, 1.6, XFc, H + 0.36, zc, M.grating)
    pb.boxC(XF - XM, 0.06, 1.2, XFc, H + 0.36, zc, M.grating)
    // 混合池桥
    for (const dz of [-0.5, 0.5]) pb.boxC(XM - X0, 0.3, 0.15, (X0 + XM) / 2, H + 0.15, Math.sign(zc) * 2.85 + dz, M.steel)
    pb.boxC(1.4, 0.06, 1.2, (X0 + XM) / 2, H + 0.31, Math.sign(zc) * 2.85, M.grating)
    // 刮泥机工作桥（跨沉淀区，沿 z）
    const XSc = (XB + XS) / 2
    for (const dx of [-0.6, 0.6]) pb.boxC(0.2, 0.4, TW + 0.3, XSc + dx, H + 0.2, zc, M.steel)
    pb.boxC(1.4, 0.06, TW + 0.3, XSc, H + 0.42, zc, M.grating)
    railLine(pb, XSc - 0.7, zc - TW / 2, XSc - 0.7, zc + TW / 2, H + 0.45, { step: 1.8 })
    railLine(pb, XSc + 0.7, zc - TW / 2, XSc + 0.7, zc + TW / 2, H + 0.45, { step: 1.8 })
    // 泥斗
    pb.add(new THREE.CylinderGeometry(1.2, 0.4, 0.8, 24, 1, true), CD, XSc, 0.4, zc, Math.PI, 0, 0)
  }

  // ── 设备区（加药 + 污泥泵），轻钢雨棚 ──
  const ep = new PartBuilder()
  const enclosure = new THREE.Group(); enclosure.name = 'enclosure'; enclosure.userData.enclosure = true; group.add(enclosure)
  const EX0 = XE + 1.2, EX1 = 15.2
  pb.box(EX1 - EX0, 0.2, 2 * ZW, (EX0 + EX1) / 2, 0, 0, M.concreteLight)
  for (const x of [EX0 + 0.2, (EX0 + EX1) / 2, EX1 - 0.2]) for (const z of [-ZW + 0.3, 0, ZW - 0.3]) ep.box(0.25, 5.4, 0.25, x, 0.2, z, M.steel)
  for (const z of [-ZW + 0.3, 0, ZW - 0.3]) ep.boxC(EX1 - EX0, 0.3, 0.2, (EX0 + EX1) / 2, 5.75, z, M.steel)
  for (const x of [EX0 + 0.2, (EX0 + EX1) / 2, EX1 - 0.2]) ep.boxC(0.2, 0.3, 2 * ZW - 0.4, x, 5.75, 0, M.steel)
  ep.build(enclosure)
  // 污泥循环泵 / 剩余污泥泵（转子泵 × 4）
  const pumps = []
  const PX = EX0 + 1.6
  const pumpZ = [-6.0, -3.8, 1.8, 4.0]
  pumpZ.forEach((z, i) => {
    pb.box(2.2, 0.25, 0.9, PX + 0.4, 0.2, z, M.concreteDark)
    pb.boxC(2.0, 0.1, 0.7, PX + 0.4, 0.5, z, M.darkGray)
    motor(pb, PX + 1.0, 0.85, z, 0.24, 0.6, 'x', M.motorBlue)
    pb.boxC(0.45, 0.4, 0.45, PX + 0.4, 0.8, z, M.darkGray)  // 减速箱
    pb.add(roundedBoxGeo(0.7, 0.62, 0.55, 0.12), M.steel, PX - 0.3, 0.86, z)  // 转子泵体
    pipeRun(pb, [[PX - 0.3, 0.86, z], [PX - 1.0, 0.86, z], [PX - 1.0, 0.86, z]], 0.11, M.pipeBrown, 10)
    pipeRun(pb, [[PX - 0.3, 1.2, z], [PX - 0.3, 2.4, z], [PX - 0.3, 2.4, z]], 0.1, M.pipeBrown, 10)
    valve(pb, [PX - 0.3, 1.8, z], 'y', 0.1, M.pipeBrown, M.darkGray, { act: 'wheel' })
    pumps.push(new THREE.Vector3(PX + 0.55, 0.85, z))
  })
  // 污泥管：泥斗 → 泵（埋地走墙外）
  for (const zc of TRAINS) pipeRun(pb, [[(XB + XS) / 2, 0.35, zc], [XE + 0.5, 0.35, zc], [PX - 1.0, 0.35, zc - 0.8 * Math.sign(zc)], [PX - 1.0, 0.86, zc - 0.8 * Math.sign(zc)]], 0.12, M.pipeBrown, 10)
  // 回流污泥总管（架空 2.4m 回到絮凝池）
  pipeRun(pb, [[PX - 0.3, 2.4, -6.3], [PX - 0.3, 2.4, 6.3]], 0.12, M.pipeBrown, 10)
  pipeRun(pb, [[PX - 0.3, 2.4, -6.3], [XE + 0.3, 2.4, -6.3], [XE + 0.3, H + 0.9, -6.3], [XFc + 1.0, H + 0.9, -6.3], [XFc + 1.0, WL - 0.3, -6.3]], 0.1, M.pipeBrown, 10)
  pipeRun(pb, [[PX - 0.3, 2.4, 6.3], [XE + 0.3, 2.4, 6.3], [XE + 0.3, H + 0.9, 6.3], [XFc + 1.0, H + 0.9, 6.3], [XFc + 1.0, WL - 0.3, 6.3]], 0.1, M.pipeBrown, 10)
  // PAM 制备装置（三槽式）
  const pamX = EX1 - 2.4, pamZ = 3.5
  pb.box(3.6, 1.6, 1.3, pamX, 0.2, pamZ, M.ivory)
  for (let i = 0; i < 3; i++) { const x = pamX - 1.2 + i * 1.2; pb.box(0.5, 0.06, 0.5, x, 1.8, pamZ, M.steel); pb.cyl(0.13, 0.4, x, 2.05, pamZ, M.motorBlue, 16); pb.cyl(0.1, 0.12, x, 2.31, pamZ, M.darkGray, 16) }
  pb.boxC(0.6, 0.8, 0.6, pamX + 2.2, 1.2, pamZ, M.steel)   // 干粉料斗
  pb.add(new THREE.CylinderGeometry(0.35, 0.1, 0.5, 16), M.steel, pamX + 2.2, 1.85, pamZ)
  plate(group, 'PAM 制备装置', pamX, 1.2, pamZ + 0.66, 1.8, 0.32, 0, { bg: C.labelBg })
  // PAC 储罐（立式 PE 罐）
  const pacX = EX1 - 2.0, pacZ = -4.4
  pb.box(3.4, 0.4, 3.4, pacX, 0.2, pacZ, M.concreteDark)   // 围堰
  ringWall(pb, 1.6, 1.7, 0.2, 0.9, CD, { seg: 4, a0: Math.PI / 4, cx: pacX, cz: pacZ })
  pb.cyl(1.2, 3.6, pacX, 0.6 + 1.8, pacZ, peTank, 32)
  pb.add(new THREE.SphereGeometry(1.2, 32, 10, 0, Math.PI * 2, 0, Math.PI / 2), peTank, pacX, 4.2, pacZ, 0, 0, 0, 1, 0.3, 1)
  for (let i = 0; i < 4; i++) pb.add(new THREE.TorusGeometry(1.21, 0.03, 6, 40), M.gray, pacX, 1.2 + i * 0.85, pacZ, Math.PI / 2, 0, 0)
  pb.boxC(0.08, 3.2, 0.08, pacX + 1.25, 2.4, pacZ, ss)   // 液位管
  plate(group, 'PAC', pacX, 3.0, pacZ + 1.22, 0.9, 0.36, 0, { bg: C.labelBg, color: C.labelBg })
  // 加药计量泵撬
  const dsX = EX1 - 5.0, dsZ = -1.6
  pb.box(2.6, 0.12, 1.0, dsX, 0.2, dsZ, M.steel)
  pb.boxC(2.6, 1.2, 0.06, dsX, 1.0, dsZ - 0.5, M.steel)
  const dosers = []
  for (let i = 0; i < 4; i++) {
    const x = dsX - 1.0 + i * 0.66
    pb.boxC(0.32, 0.3, 0.3, x, 0.5, dsZ, M.darkGray)
    pb.add(roundedBoxGeo(0.34, 0.32, 0.22, 0.05), M.motorBlue, x, 0.62, dsZ + 0.24)
    pipeRun(pb, [[x, 0.8, dsZ], [x, 1.45, dsZ], [x, 1.45, dsZ - 0.45]], 0.025, i < 2 ? M.pipeYellow : M.pipeGreen, 6)
    dosers.push(new THREE.Vector3(x, 0.62, dsZ + 0.38))
  }
  // 加药管（架空到混合池/絮凝池）
  for (const zc of TRAINS) {
    pipeRun(pb, [[dsX - 0.6, 1.45, dsZ - 0.45], [dsX - 0.6, H + 1.2, dsZ - 0.45], [XE + 0.2, H + 1.2, zc * 0.3], [(X0 + XM) / 2 + 0.4, H + 1.2, zc * 0.3], [(X0 + XM) / 2 + 0.4, H + 1.2, Math.sign(zc) * 2.2], [(X0 + XM) / 2 + 0.4, WL - 0.2, Math.sign(zc) * 2.2]], 0.035, M.pipeYellow, 6)
    pipeRun(pb, [[dsX + 0.6, 1.45, dsZ - 0.45], [dsX + 0.6, H + 1.4, dsZ - 0.45], [XE + 0.2, H + 1.4, zc * 0.3 + 0.2], [XFc - 0.6, H + 1.4, zc * 0.3 + 0.2], [XFc - 0.6, H + 1.4, zc - 0.6], [XFc - 0.6, WL - 0.2, zc - 0.6]], 0.035, M.pipeGreen, 6)
  }
  // 控制柜
  const lamps = controlBox(pb, group, EX0 + 0.8, 0.2, ZW - 0.9, Math.PI / 2, { w: 1.6, h: 2.0, d: 0.5, legs: false })
  // 半透明屋面板
  const roofGroup = new THREE.Group(); roofGroup.name = 'roof'; roofGroup.userData.roof = true
  const roof = new THREE.Mesh(new THREE.BoxGeometry(EX1 - EX0 + 0.6, 0.06, 2 * ZW + 0.6), roofMat); roof.position.set((EX0 + EX1) / 2, 5.95, 0); roof.renderOrder = 3; roofGroup.add(roof); group.add(roofGroup)

  // 泵轴 / 计量泵泵头（InstancedMesh，单 draw call）
  const _o = new THREE.Object3D()
  const pumpIM = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.07, 0.07, 0.22, 10), M.chrome.clone(), pumps.length)
  const doseIM = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.11, 0.11, 0.06, 16), M.ivory.clone(), dosers.length)
  group.add(pumpIM, doseIM)
  const placeInst = (t, run) => {
    pumps.forEach((p, i) => { _o.position.copy(p); _o.rotation.set(run ? t * 20 : 0, 0, Math.PI / 2, 'ZXY'); _o.scale.set(1, 1, 1); _o.updateMatrix(); pumpIM.setMatrixAt(i, _o.matrix) })
    dosers.forEach((p, i) => { _o.position.copy(p); _o.rotation.set(Math.PI / 2, 0, 0); _o.scale.set(1, run ? 1 + 0.5 * Math.max(0, Math.sin(t * 6 + i)) : 1, 1); _o.updateMatrix(); doseIM.setMatrixAt(i, _o.matrix) })
    pumpIM.instanceMatrix.needsUpdate = true; doseIM.instanceMatrix.needsUpdate = true
  }
  placeInst(0, false)

  // ── 水面 ──
  const wMix = waterMat(C.influent, 0.9, 'rgba(255,250,220,0.2)'); wMix.map.repeat.set(1, 1)
  const wFloc = waterMat(C.influentDeep, 0.92, 'rgba(230,220,190,0.28)'); wFloc.map.repeat.set(2, 2)
  const wClr = waterMat(C.clarified, 0.42, 'rgba(255,255,255,0.22)'); wClr.map.repeat.set(3, 3)
  const wPb = { mix: [], floc: [], clr: [] }
  for (const zc of TRAINS) {
    const s = Math.sign(zc)
    wPb.mix.push([XM - X0 - 0.3, 5.2, (X0 + XM) / 2, s * 2.85])
    wPb.floc.push([XF - XM - 0.3, TW, XFc, zc])
    wPb.clr.push([XS - XF - 0.3, TW, (XF + XS) / 2, zc])
  }
  wPb.clr.push([XE - XS - 0.3, 2 * ZW - 0.4, (XS + XE) / 2, 0])
  const mkWater = (list, mat, y) => {
    const geos = list.map(([w, d, x, z]) => { const g = new THREE.PlaneGeometry(w, d); g.rotateX(-Math.PI / 2); g.translate(x, y, z); return g })
    const geo = geos.length > 1 ? (() => { const p = new PartBuilder(); geos.forEach(g => p.add(g, mat)); const g2 = new THREE.Group(); p.build(g2, { cloneMaterials: false, shadow: false }); return g2.children[0].geometry })() : geos[0]
    const m = new THREE.Mesh(geo, mat); m.renderOrder = 2; group.add(m); return m
  }
  mkWater(wPb.mix, wMix, WL); mkWater(wPb.floc, wFloc, WL); mkWater(wPb.clr, wClr, WL)

  // ── 运动部件：快速混合搅拌器、絮凝搅拌器、中心传动浓缩刮泥机（立式驱动头随轴一起做成回转体，偏置电机/底座为静态） ──
  const rot = []   // [obj, speed]
  const equip = []
  const sp = pb   // 静态驱动底座并入静态合并
  const mkRotor = (name, build, x, z, w, key, cat) => {
    const g = new THREE.Group(); g.name = name; const p = new PartBuilder(); build(p); p.build(g); g.position.set(x, 0, z); group.add(g)
    rot.push([g, w]); equip.push({ key, category: cat, object: g })
  }
  TRAINS.forEach((zc, ti) => {
    const no = ti + 1, s = Math.sign(zc)
    // 快速混合搅拌机：立式减速电机 + 轴 + 轴流桨
    mkRotor(`${no}#快速混合搅拌机`, (p) => {
      p.cyl(0.24, 0.55, 0, H + 0.62, 0, M.motorBlue, 20); p.cyl(0.3, 0.3, 0, H + 1.05, 0, M.motorBlue, 20); p.cyl(0.2, 0.22, 0, H + 1.32, 0, M.motorBlue, 20)
      p.cyl(0.05, H - 1.0, 0, (H + 1.0) / 2 + 0.2, 0, M.steel, 10)
      for (let k = 0; k < 3; k++) p.add(new THREE.BoxGeometry(0.55, 0.04, 0.16), M.steel, Math.cos(k * 2.094) * 0.3, 1.2, Math.sin(k * 2.094) * 0.3, 0.4, -k * 2.094, 0)
    }, (X0 + XM) / 2, s * 2.85, 6, `mixer-${no}`, '搅拌器')
    // 絮凝搅拌机：大直径提升叶轮（导流筒内）
    sp.box(0.9, 0.35, 0.9, XFc, H + 0.4, zc, M.darkGray); motor(sp, XFc + 0.62, H + 1.0, zc, 0.18, 0.5, 'x', M.motorBlue)
    mkRotor(`${no}#絮凝搅拌机`, (p) => {
      p.cyl(0.32, 0.7, 0, H + 1.1, 0, M.motorBlue, 20); p.cyl(0.25, 0.15, 0, H + 1.52, 0, M.motorBlue, 20)
      p.cyl(0.08, H - 1.6, 0, (H + 1.6) / 2 + 0.2, 0, M.steel, 12)
      for (let k = 0; k < 4; k++) p.add(new THREE.BoxGeometry(1.1, 0.05, 0.38), M.steel, Math.cos(k * Math.PI / 2) * 0.6, 2.4, Math.sin(k * Math.PI / 2) * 0.6, 0.35, -k * Math.PI / 2, 0)
      p.cyl(0.18, 0.3, 0, 2.4, 0, M.steel, 12)
    }, XFc, zc, 1.2, `flocculator-${no}`, '搅拌器')
    // 中心传动浓缩刮泥机
    const xs = (XB + XS) / 2
    sp.cyl(0.6, 0.3, xs, H + 0.6, zc, M.darkGray, 24); motor(sp, xs + 0.7, H + 0.95, zc, 0.16, 0.45, 'x', M.motorBlue)
    mkRotor(`${no}#中心传动浓缩刮泥机`, (p) => {
      p.cyl(0.5, 0.4, 0, H + 0.95, 0, M.motorBlue, 24); p.cyl(0.36, 0.25, 0, H + 1.27, 0, M.motorBlue, 24)
      p.cyl(0.12, H - 0.4, 0, (H + 0.4) / 2 + 0.2, 0, M.steel, 12)
      for (const sg of [-1, 1]) {
        p.boxC(3.4, 0.12, 0.12, sg * 1.7, 0.55, 0, M.steel, 0, 0, sg * 0.06)
        for (let k = 0; k < 5; k++) p.add(new THREE.BoxGeometry(0.6, 0.25, 0.03), M.steel, sg * (0.6 + k * 0.65), 0.38, 0, 0, sg * 0.5, 0)
        for (let k = 0; k < 6; k++) p.boxC(0.05, 2.0, 0.05, sg * (0.4 + k * 0.5), 1.6, 0.15, M.steel)
      }
    }, xs, zc, 0.12, `scraper-${no}`, '刮泥机')
  })
  pb.build(group)
  equip.push({ key: 'sludge-pumps', category: '水泵', object: pumpIM })
  equip.push({ key: 'pam-unit', category: '加药装置', object: group })
  equip.push({ key: 'dosing-pumps', category: '加药泵', object: doseIM })

  plate(group, '高效沉淀池', (X0 + XS) / 2, 3.6, ZW + T + 0.02, 4.2, 0.9, 0)

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(-5, 8.2, 0)
  group.userData.equip = equip
  let cur = opts.status || 'run'
  const setStatus = (st) => { cur = st; applyLamps(lamps, st) }
  setStatus(cur); group.userData.setStatus = setStatus
  group.userData.animate = (t, dt, status) => {
    const st = status || cur; if (st !== cur) setStatus(st)
    const run = st === 'run'
    if (run) {
      for (const [o, w] of rot) o.rotation.y += w * dt
      placeInst(t, true)
      wMix.map.rotation = t * 0.6; wMix.map.center.set(0.5, 0.5)
      wFloc.map.rotation = t * 0.15; wFloc.map.center.set(0.5, 0.5)
      wClr.map.offset.x = (t * 0.01) % 1
    }
    if (st === 'fault' && lamps.red) lamps.red.material.emissiveIntensity = 0.6 + 0.6 * Math.abs(Math.sin(t * 5))
  }
  return group
}
