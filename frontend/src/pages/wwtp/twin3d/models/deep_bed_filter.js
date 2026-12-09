// 深床滤池 / 反硝化深床滤池：6 格滤池（弧形进水堰、石英砂滤床）+ 管廊（出水/反冲洗水/反冲洗气/排水 四总管 + 气动蝶阀）+ 出水渠 + 反冲洗设备间（反冲洗泵、罗茨风机、空压机储气罐、MCC）
import * as THREE from 'three'
import { M, lampMat, statusColor } from '../core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../core/builder.js'
import { signalTower, applyLamps } from '../core/common.js'
import { C, P } from '../core/palette.js'

export const meta = {
  type: 'deep_bed_filter',
  name: '深床滤池',
  refs: [
    '反硝化深床滤池组成：滤料2-3mm石英砂1.83m、砾石承托层、滤砖、进水堰板、气动/电动阀门、反冲洗泵、鼓风机、碳源投加 https://www.aodlon.com/316.html',
    '滤池单排布置+管廊间，反冲洗进气总管、气动蝶阀、集水渠/出水管/反洗泵 https://max.book118.com/html/2023/0519/7033103052005110.shtm',
    '设计实例：滤池4格17×13×6m、管廊17×6×8m、风机房、清水池、反冲洗水泵 https://www.ecol-env-prot.com/index.php/eep/article/view/2517/2513',
    'DAVCO 反硝化深床滤池：弧形进水堰、布气系统、盘式滤砖、外围风机水泵气动阀空压机 https://www.davcowater.com/html/products/DeniFil/',
    '反冲洗：气洗→气水联合→水洗，冲洗周期24h https://www.cnww1985.com/upload/202306/20/202306201355127464.pdf',
  ],
  size: { w: 40, d: 19, h: 7.6 },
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


const NC = 6, CW = 4.2, WT = 0.35
const XA = -19.5, XB = XA + NC * (CW + WT) + WT      // 滤池块 x 范围
const ZI0 = -9.6, ZI1 = -8.0, ZG0 = 2.0, ZG1 = 2.35, ZGO = 6.4, ZC0 = 6.7, ZC1 = 8.3
const H = 6.5, WL = 5.9, BED = 3.6
const BX0 = 9.6, BX1 = 19.5                         // 设备间
const cellX = (i) => XA + WT + CW / 2 + i * (CW + WT)

function sandTex() {
  const c = document.createElement('canvas'); c.width = c.height = 128; const g = c.getContext('2d')
  g.fillStyle = C.sand; g.fillRect(0, 0, 128, 128)
  let s = 3; const r = () => (s = (s * 9301 + 49297) % 233280) / 233280
  for (let i = 0; i < 1400; i++) { g.fillStyle = `rgba(${90 + r() * 80},${70 + r() * 60},${40 + r() * 40},0.5)`; g.fillRect(r() * 128, r() * 128, 1.5, 1.5) }
  const t = new THREE.CanvasTexture(c); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.repeat.set(3, 6); t.colorSpace = THREE.SRGBColorSpace; return t
}

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder()
  const C = M.concrete, CD = M.concreteDark
  const ss = std(P.stainless, 0.3, 0.7)
  const sand = new THREE.MeshStandardMaterial({ map: sandTex(), roughness: 0.95 })
  const valveBody = std(P.navy, 0.45, 0.5)
  const actMat = std(P.yellow, 0.45, 0.2)       // 气动执行器（黄）
  const pipeAir = M.pipeYellow, pipeBw = M.pipeBlue, pipeEff = M.pipeGreen, pipeDrain = M.pipeBrown

  // ── 滤池池体 ──
  pb.box(BX1 - XA + 1, 0.3, ZC1 - ZI0 + 1.2, (XA + BX1) / 2, -0.3, (ZI0 + ZC1) / 2, CD)
  pb.box(XB - XA, H, WT, (XA + XB) / 2, 0, ZI0 - WT / 2, C)                  // 进水渠外墙
  pb.box(XB - XA, WL - 0.15, 0.3, (XA + XB) / 2, 0, ZI1 + 0.15, C)            // 进水渠/滤格分隔墙（堰墙）
  pb.box(XB - XA, H, WT, (XA + XB) / 2, 0, (ZG0 + ZG1) / 2, C)               // 滤格/管廊墙
  for (let i = 0; i <= NC; i++) pb.box(WT, H, ZG0 - ZI0, XA + WT / 2 + i * (CW + WT), 0, (ZI0 + ZG0) / 2, C)
  for (const x of [XA + WT / 2, XB - WT / 2]) pb.boxC(WT + 0.1, 0.12, ZG1 - ZI0 + 0.4, x, H + 0.06, (ZI0 + ZG1) / 2, CD)
  pb.boxC(XB - XA + 0.1, 0.12, WT + 0.1, (XA + XB) / 2, H + 0.06, ZI0 - WT / 2, CD)
  for (let x = XA + 2.2; x < XB; x += 4.55) pb.boxC(0.04, H - 0.3, 0.02, x, H / 2, ZI0 - WT - 0.005, CD)
  // 滤床（石英砂）与弧形进水堰
  for (let i = 0; i < NC; i++) {
    const x = cellX(i)
    pb.box(CW, BED, ZG0 - ZI1 - 0.3, x, 0, (ZI1 + 0.3 + ZG0) / 2, sand)
    pb.add(new THREE.CylinderGeometry(1.4, 1.4, 0.35, 24, 1, true, -Math.PI / 2, Math.PI), ss, x, WL - 0.05, ZI1 + 0.3, 0, 0, 0, 1, 1, 0.35)   // 弧形堰板
    pb.boxC(CW - 0.2, 0.04, 0.05, x, WL + 0.1, ZI1 + 0.32, ss)
  }
  // 进水渠端部进水管 + 碳源投加点
  pipeRun(pb, [[XA - 2.5, 0.8, (ZI0 + ZI1) / 2], [XA - 1.2, 0.8, (ZI0 + ZI1) / 2], [XA - 1.2, 4.6, (ZI0 + ZI1) / 2], [XA, 4.6, (ZI0 + ZI1) / 2]], 0.45, M.pipeGray, 20)
  pb.box(2.2, 2.2, 2.2, XA - 2.6, 0, ZI0 - 2.0, M.ivory)    // 碳源储罐撬（简化）
  pb.cyl(0.9, 2.6, XA - 2.6, 2.2 + 1.3, ZI0 - 2.0, std(P.pe, 0.6, 0), 28)
  pipeRun(pb, [[XA - 2.6, 4.9, ZI0 - 2.0], [XA - 2.6, H + 0.6, ZI0 - 2.0], [XA - 0.5, H + 0.6, (ZI0 + ZI1) / 2], [XA - 0.5, WL - 0.2, (ZI0 + ZI1) / 2]], 0.04, M.pipeYellow, 6)

  // ── 走道（滤池顶）+ 栏杆 ──
  pb.box(XB - XA + 0.4, 0.06, 1.3, (XA + XB) / 2, H, ZG1 + 0.4, M.grating)
  pb.box(XB - XA + 0.4, 0.06, 1.1, (XA + XB) / 2, H, ZI0 - WT - 0.5, M.grating)
  for (let x = XA; x <= XB; x += 2.5) pb.boxC(0.12, 0.3, 1.0, x, H - 0.15, ZI0 - WT - 0.5, M.steel)
  railLine(pb, XA, ZG0 - 0.05, XB, ZG0 - 0.05, H, { toe: false }); railLine(pb, XA, ZG1 + 1.05, XB, ZG1 + 1.05, H, {})
  railLine(pb, XA, ZI0 - WT - 1.05, XB, ZI0 - WT - 1.05, H, {}); railLine(pb, XA, ZI0, XB, ZI0, H, { toe: false })
  for (let i = 0; i <= NC; i++) { const x = XA + WT / 2 + i * (CW + WT); pb.boxC(0.6, 0.06, ZG0 - ZI1, x, H + 0.01, (ZI1 + ZG0) / 2, M.grating) }
  railLine(pb, XA, ZI0, XA, ZG1 + 1.05, H, {})
  // 每格就地控制箱（走道上）
  for (let i = 0; i < NC; i++) { const x = cellX(i) + 1.2; pb.add(roundedBoxGeo(0.6, 0.8, 0.25, 0.03), M.ivory, x, H + 0.5, ZG1 + 0.85); pb.boxC(0.4, 0.2, 0.01, x, H + 0.68, ZG1 + 0.72, M.screen); pb.boxC(0.05, 0.5, 0.05, x, H + 0.1, ZG1 + 0.95, M.steel) }

  // ── 管廊（剖开：无顶板，外墙矮墙+柱梁） ──
  pb.box(XB - XA, 0.15, ZGO - ZG1, (XA + XB) / 2, 0, (ZG1 + ZGO) / 2, M.concreteLight)
  pb.box(XB - XA, 1.2, 0.3, (XA + XB) / 2, 0, ZGO + 0.15, C)
  for (let i = 0; i <= NC; i++) { const x = XA + WT / 2 + i * (CW + WT); pb.box(0.4, H, 0.4, x, 0, ZGO + 0.15, C); pb.boxC(0.3, 0.5, ZGO - ZG1, x, H - 0.25, (ZG1 + ZGO) / 2, C) }
  pb.boxC(XB - XA, 0.5, 0.4, (XA + XB) / 2, H - 0.25, ZGO + 0.15, C)
  // 四总管（沿 x）
  const zEff = 5.3, yEff = 1.0, zBw = 4.1, yBw = 2.7, zAir = 3.2, yAir = 3.7, zDr = 3.0, yDr = 0.55
  pipeRun(pb, [[XB + 0.3, yBw, zBw], [XA + 1, yBw, zBw]], 0.27, pipeBw, 16)
  pipeRun(pb, [[XB + 0.3, yAir, zAir], [XA + 1, yAir, zAir]], 0.2, pipeAir, 14)
  pipeRun(pb, [[XB - 0.5, yEff, zEff], [XA + 0.6, yEff, zEff], [XA + 0.6, yEff, ZGO + 0.8], [XA + 0.6, 1.6, ZGO + 0.8]], 0.36, pipeEff, 18)
  pipeRun(pb, [[XB + 0.3, yDr, zDr], [XA + 1, yDr, zDr]], 0.22, pipeDrain, 14)
  // 管道支架
  for (let x = XA + 2.4; x < XB; x += 3) { pb.boxC(0.12, 4.2, 0.12, x, 2.1, 2.7, M.steel); pb.boxC(0.12, 4.2, 0.12, x, 2.1, 5.9, M.steel); for (const y of [0.25, yBw - 0.3, yAir - 0.25]) pb.boxC(0.1, 0.1, 3.3, x, y, 4.3, M.steel) }
  // 每格支管 + 阀门（出水调节阀、反冲洗进水阀、反冲洗进气阀、排水/放空阀）
  for (let i = 0; i < NC; i++) {
    const x = cellX(i)
    pipeRun(pb, [[x - 0.6, yEff, ZG1], [x - 0.6, yEff, zEff]], 0.2, pipeEff, 12)
    valve(pb, [x - 0.6, yEff, 3.9], 'z', 0.2, valveBody, actMat)
    pipeRun(pb, [[x + 0.5, yBw, ZG1], [x + 0.5, yBw, zBw]], 0.2, pipeBw, 12)
    valve(pb, [x + 0.5, yBw, 3.15], 'z', 0.2, valveBody, actMat)
    pipeRun(pb, [[x + 1.4, yAir, ZG1], [x + 1.4, yAir, zAir]], 0.14, pipeAir, 10)
    valve(pb, [x + 1.4, yAir, 2.75], 'z', 0.14, valveBody, actMat)
    pipeRun(pb, [[x - 1.5, yDr, ZG1], [x - 1.5, yDr, zDr]], 0.15, pipeDrain, 10)
    valve(pb, [x - 1.5, yDr + 0.0, 2.65], 'z', 0.15, valveBody, M.darkGray, { act: 'wheel' })
    flange(pb, [x - 0.6, yEff, ZG1 + 0.03], 'z', 0.28, valveBody, 0.06); flange(pb, [x + 0.5, yBw, ZG1 + 0.03], 'z', 0.28, valveBody, 0.06); flange(pb, [x + 1.4, yAir, ZG1 + 0.03], 'z', 0.2, valveBody, 0.06)
    // 气源管（仪表气，细不锈钢）
    pipe(pb, [x - 0.6, 2.05, 3.9], [x + 1.4, 2.05, 3.9], 0.015, ss, 4)
  }
  // 仪表气总管
  pipe(pb, [XA + 1, 2.05, 3.9], [XB + 0.5, 2.05, 3.9], 0.025, ss, 6)

  // ── 出水渠（明渠） ──
  pb.box(XB - XA + 0.3 + (BX1 - XB), 1.4, 0.25, (XA + BX1) / 2, 0, ZC0 - 0.125 + 0.12, C)
  pb.box(XB - XA + 0.3 + (BX1 - XB), 1.4, 0.25, (XA + BX1) / 2, 0, ZC1 + 0.125, C)
  pb.box(0.25, 1.4, ZC1 - ZC0, XA - 0.12, 0, (ZC0 + ZC1) / 2, C)
  pb.box(XB - XA + (BX1 - XB), 0.3, ZC1 - ZC0, (XA + BX1) / 2, 0, (ZC0 + ZC1) / 2, CD)
  // 出水堰/计量（末端）
  pb.boxC(0.06, 0.4, ZC1 - ZC0, BX1 - 0.5, 1.05, (ZC0 + ZC1) / 2, ss)
  pipeRun(pb, [[BX1, 0.7, (ZC0 + ZC1) / 2], [BX1 + 1.0, 0.7, (ZC0 + ZC1) / 2]], 0.4, M.pipeGray, 18)

  // ── 反冲洗设备间（剖开：矮墙+柱梁，无屋面） ──
  pb.box(BX1 - BX0, 0.2, ZGO - ZI0, (BX0 + BX1) / 2, 0, (ZI0 + ZGO) / 2, M.concreteLight)
  for (const z of [ZI0 - 0.15, ZGO + 0.15]) pb.box(BX1 - BX0, 1.2, 0.3, (BX0 + BX1) / 2, 0, z, M.wallPanel)
  pb.box(0.3, 1.2, ZGO - ZI0, BX1 + 0.15, 0, (ZI0 + ZGO) / 2, M.wallPanel)
  pb.box(0.3, 1.2, ZGO - ZI0, BX0 - 0.15, 0, (ZI0 + ZGO) / 2, M.wallPanel)
  for (const x of [BX0 - 0.15, (BX0 + BX1) / 2, BX1 + 0.15]) for (const z of [ZI0 - 0.15, (ZI0 + ZGO) / 2, ZGO + 0.15]) pb.box(0.35, 7.0, 0.35, x, 0, z, C)
  for (const z of [ZI0 - 0.15, (ZI0 + ZGO) / 2, ZGO + 0.15]) pb.boxC(BX1 - BX0 + 0.3, 0.5, 0.3, (BX0 + BX1) / 2, 6.75, z, C)
  for (const x of [BX0 - 0.15, (BX0 + BX1) / 2, BX1 + 0.15]) pb.boxC(0.3, 0.5, ZGO - ZI0 + 0.3, x, 6.75, (ZI0 + ZGO) / 2, C)
  // 吊车梁
  pb.boxC(BX1 - BX0, 0.35, 0.25, (BX0 + BX1) / 2, 6.3, 0.5, M.yellow)
  // 反冲洗泵 ×3（卧式离心泵，吸水管下接清水池）
  const pumpPts = [], blowerPts = []
  const pumpXs = [11.6, 14.4, 17.2], pz = 3.9
  for (const x of pumpXs) {
    pb.box(1.0, 0.3, 2.6, x, 0.2, pz, CD); pb.boxC(0.9, 0.12, 2.4, x, 0.56, pz, M.darkGray)
    pb.add(new THREE.CylinderGeometry(0.42, 0.42, 0.32, 24), M.motorBlue, x, 1.05, pz - 0.55, Math.PI / 2, 0, 0)   // 蜗壳
    pb.cyl(0.18, 0.25, x, 1.05, pz - 0.85, M.motorBlue, 16, Math.PI / 2, 0, 0)
    pb.boxC(0.25, 0.3, 0.3, x, 0.75, pz - 0.55, M.motorBlue)
    pb.boxC(0.4, 0.3, 0.35, x, 1.05, pz - 0.1, actMat)   // 联轴器护罩
    motor(pb, x, 1.05, pz + 0.65, 0.3, 0.9, 'z', M.motorGreen)
    pipeRun(pb, [[x, 1.05, pz - 0.97], [x, 1.05, pz - 1.6], [x, -0.2, pz - 1.6]], 0.17, pipeBw, 12)      // 吸水管入清水池
    pipeRun(pb, [[x, 1.5, pz - 0.55], [x, yBw, pz - 0.55], [x, yBw, zBw]], 0.15, pipeBw, 12)
    valve(pb, [x, 2.0, pz - 0.55], 'y', 0.15, valveBody, M.motorBlue)
    pumpPts.push(new THREE.Vector3(x, 1.05, pz - 0.1))
  }
  pipeRun(pb, [[pumpXs[2], yBw, zBw], [XB + 0.3, yBw, zBw]], 0.27, pipeBw, 16)
  // 罗茨鼓风机 ×2（底座+风机+电机+皮带罩+进出口消声器）
  const blXs = [12.4, 16.4], bz = -2.6
  for (const x of blXs) {
    pb.box(1.6, 0.25, 3.0, x, 0.2, bz, M.darkGray)
    pb.add(roundedBoxGeo(1.1, 0.9, 0.9, 0.18), std(P.steelBlue, 0.45, 0.4), x, 1.05, bz - 0.6)   // 风机本体
    motor(pb, x + 0.1, 0.85, bz + 0.75, 0.32, 0.9, 'z', M.motorBlue)
    pb.boxC(0.18, 1.2, 1.7, x - 0.62, 1.05, bz + 0.1, actMat)   // 皮带罩
    pb.cyl(0.35, 1.3, x - 0.2, 2.15, bz - 0.6, M.steel, 20)        // 进口消声器
    pb.add(new THREE.CylinderGeometry(0.42, 0.42, 0.06, 20), M.darkGray, x - 0.2, 2.82, bz - 0.6)
    pipeRun(pb, [[x + 0.3, 1.05, bz - 1.05], [x + 0.3, 1.05, bz - 1.5], [x + 0.3, 2.6, bz - 1.5]], 0.14, M.steel, 12)
    pb.cyl(0.3, 1.1, x + 0.3, 3.1, bz - 1.5, M.steel, 20)          // 出口消声器
    pipeRun(pb, [[x + 0.3, 3.65, bz - 1.5], [x + 0.3, yAir, bz - 1.5], [x + 0.3, yAir, zAir]], 0.14, pipeAir, 12)
    valve(pb, [x + 0.3, yAir, bz - 0.5], 'z', 0.14, valveBody, actMat)
    blowerPts.push(new THREE.Vector3(x - 0.62, 1.05, bz + 0.1))
  }
  pipeRun(pb, [[blXs[1] + 0.3, yAir, zAir], [XB + 0.3, yAir, zAir]], 0.2, pipeAir, 14)
  // 空压机 + 储气罐
  pb.box(1.4, 0.9, 0.9, 17.8, 0.2, -6.9, std(P.blue, 0.5, 0.2))
  pb.cyl(0.45, 1.8, 15.9, 0.2 + 0.9 + 0.3, -7.2, std(P.red, 0.45, 0.3), 20)
  pb.add(new THREE.SphereGeometry(0.45, 20, 8, 0, Math.PI * 2, 0, Math.PI / 2), std(P.red, 0.45, 0.3), 15.9, 2.3, -7.2)
  for (const dx of [-0.3, 0.3]) pb.boxC(0.06, 0.5, 0.06, 15.9 + dx, 0.45, -7.2, M.steel)
  pipeRun(pb, [[15.9, 2.0, -6.75], [15.9, 2.05, 3.9], [XB + 0.5, 2.05, 3.9]], 0.03, ss, 6)
  // MCC 柜列 + PLC 柜
  for (let i = 0; i < 6; i++) { const x = BX0 + 1.0 + i * 0.85; pb.box(0.8, 2.2, 0.6, x, 0.2, ZI0 + 0.7, M.ivory); pb.boxC(0.7, 2.0, 0.01, x, 1.3, ZI0 + 1.01, M.gray); pb.boxC(0.25, 0.15, 0.012, x, 1.9, ZI0 + 1.02, M.screen) }
  const lamps = controlBox(pb, group, BX0 + 6.5, 0.2, ZI0 + 0.8, 0, { w: 1.0, h: 2.0, d: 0.6, legs: false })
  // 反冲洗排水泵坑盖板
  pb.boxC(1.6, 0.06, 1.6, 18.2, 0.25, -4.6, M.grating)
  pb.build(group)

  // ── 水面：正常过滤格、反洗格（动画）、进水渠、出水渠 ──
  const wFilt = waterMat(C.clarified, 0.55, 'rgba(255,255,255,0.2)'); wFilt.map.repeat.set(1, 2)
  const filtGeo = []
  for (let i = 0; i < NC; i++) { const g = new THREE.PlaneGeometry(CW, ZG0 - ZI1 - 0.3); g.rotateX(-Math.PI / 2); g.translate(cellX(i), WL - 0.3, (ZI1 + 0.3 + ZG0) / 2); filtGeo.push(g) }
  const cells = filtGeo.map((g) => { const m = new THREE.Mesh(g, wFilt); m.renderOrder = 2; return m })
  // 合并 6 格水面为一个网格；反洗格单独覆盖一层泡沫面
  const pbW = new PartBuilder(); filtGeo.forEach(g => pbW.add(g, wFilt)); const tmpG = new THREE.Group(); pbW.build(tmpG, { cloneMaterials: false, shadow: false })
  const filtWater = tmpG.children[0]; filtWater.renderOrder = 2; group.add(filtWater); void cells
  const foamMat = waterMat(C.foamDirty, 0.9, 'rgba(255,255,255,0.55)'); foamMat.map.repeat.set(2, 4)
  const foam = new THREE.Mesh(new THREE.PlaneGeometry(CW, ZG0 - ZI1 - 0.3), foamMat); foam.rotation.x = -Math.PI / 2; foam.renderOrder = 3; group.add(foam)
  const wIn = waterMat(C.clarified, 0.8); wIn.map.repeat.set(12, 1)
  const inlet = new THREE.Mesh(new THREE.PlaneGeometry(XB - XA, ZI1 - ZI0), wIn); inlet.rotation.x = -Math.PI / 2; inlet.position.set((XA + XB) / 2, WL + 0.15, (ZI0 + ZI1) / 2); group.add(inlet)
  const wOut = waterMat(C.effluent, 0.75); wOut.map.repeat.set(20, 1)
  const outCh = new THREE.Mesh(new THREE.PlaneGeometry(BX1 - XA - 0.2, ZC1 - ZC0), wOut); outCh.rotation.x = -Math.PI / 2; outCh.position.set((XA + BX1) / 2, 1.05, (ZC0 + ZC1) / 2); group.add(outCh)
  // 反洗气泡（Points）
  const NB = 500, bPos = new Float32Array(NB * 3), bSeed = new Float32Array(NB)
  for (let i = 0; i < NB; i++) { bPos[i * 3] = (Math.random() - 0.5) * CW * 0.95; bPos[i * 3 + 1] = Math.random(); bPos[i * 3 + 2] = ZI1 + 0.4 + Math.random() * (ZG0 - ZI1 - 0.6); bSeed[i] = Math.random() }
  const bGeo = new THREE.BufferGeometry(); bGeo.setAttribute('position', new THREE.BufferAttribute(bPos, 3))
  const bubbles = new THREE.Points(bGeo, new THREE.PointsMaterial({ color: 0xffffff, size: 0.12, transparent: true, opacity: 0.85, depthWrite: false }))
  group.add(bubbles)
  // 泵/风机转动件（InstancedMesh）
  const _o = new THREE.Object3D()
  const cplIM = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.14, 0.14, 0.42, 12), M.chrome.clone(), pumpPts.length)
  const pulIM = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.3, 0.3, 0.06, 6), M.black.clone(), blowerPts.length)
  group.add(cplIM, pulIM)
  const place = (a) => {
    pumpPts.forEach((p, i) => { _o.position.copy(p); _o.rotation.set(Math.PI / 2, a, 0); _o.updateMatrix(); cplIM.setMatrixAt(i, _o.matrix) })
    blowerPts.forEach((p, i) => { _o.position.set(p.x - 0.12, p.y + 0.35, p.z - 0.6); _o.rotation.set(a, 0, Math.PI / 2, 'ZXY'); _o.updateMatrix(); pulIM.setMatrixAt(i, _o.matrix) })
    cplIM.instanceMatrix.needsUpdate = true; pulIM.instanceMatrix.needsUpdate = true
  }
  place(0)

  // ── 设备绑定 ──
  const proxy = (name, w, h, d, x, y, z) => { const m = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), new THREE.MeshBasicMaterial({ visible: false })); m.name = name; m.position.set(x, y, z); group.add(m); return m }
  const equip = []
  pumpXs.forEach((x, i) => equip.push({ key: `bw-pump-${i + 1}`, category: '冲洗泵', object: proxy(`${i + 1}#反冲洗泵`, 1.2, 1.6, 2.6, x, 1.0, pz) }))
  blXs.forEach((x, i) => equip.push({ key: `bw-blower-${i + 1}`, category: '风机', object: proxy(`${i + 1}#反冲洗风机`, 1.8, 3.6, 3.4, x, 1.8, bz - 0.4) }))
  for (let i = 0; i < NC; i++) equip.push({ key: `filter-valves-${i + 1}`, category: '阀门', object: proxy(`${i + 1}#滤格阀组`, 3.6, 3.6, 2.2, cellX(i) + 0.1, 2.0, 3.4) })

  plate(group, '反硝化深床滤池', (XA + XB) / 2, 3.6, ZI0 - WT - 0.02, 5.6, 0.9, Math.PI)
  plate(group, '反冲洗设备间', (BX0 + BX1) / 2, 0.75, ZGO + 0.32, 3.4, 0.55, 0)

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 8.6, -2)
  group.userData.equip = equip
  let cur = opts.status || 'run'
  const setStatus = (st) => { cur = st; applyLamps(lamps, st) }
  setStatus(cur); group.userData.setStatus = setStatus
  const CYCLE = 14   // 每格反冲洗演示时长（s）
  let ang = 0
  group.userData.animate = (t, dt, status) => {
    const st = status || cur; if (st !== cur) setStatus(st)
    const run = st === 'run'
    wIn.map.offset.x = (-(t * 0.03)) % 1
    wOut.map.offset.x = (-(run ? t : 0) * 0.05) % 1
    wFilt.map.offset.y = (t * 0.01) % 1
    if (run) {
      const k = Math.floor(t / CYCLE) % NC, ph = (t % CYCLE) / CYCLE   // 0~1：气洗 → 气水洗 → 水洗
      const x = cellX(k)
      foam.visible = true; bubbles.visible = ph < 0.75
      foam.position.set(x, WL - 0.28 + 0.18 * Math.sin(ph * Math.PI), (ZI1 + 0.3 + ZG0) / 2)
      foamMat.opacity = 0.55 + 0.35 * Math.sin(ph * Math.PI)
      foamMat.map.offset.set((t * 0.3) % 1, (t * 0.5) % 1)
      bubbles.position.x = x
      const p = bGeo.attributes.position.array
      for (let i = 0; i < NB; i++) { let y = p[i * 3 + 1] + dt * (1.4 + bSeed[i] * 1.5); if (y > WL - 0.3) y = BED; p[i * 3 + 1] = y }
      bGeo.attributes.position.needsUpdate = true
      ang += dt * 25; place(ang)
    } else { foam.visible = false; bubbles.visible = false }
    if (st === 'fault' && lamps.red) lamps.red.material.emissiveIntensity = 0.6 + 0.6 * Math.abs(Math.sin(t * 5))
  }
  // 初始气泡高度
  { const p = bGeo.attributes.position.array; for (let i = 0; i < NB; i++) p[i * 3 + 1] = BED + Math.random() * (WL - BED) }
  return group
}
