// 深床滤池 / 反硝化深床滤池：双排对称 2×3 格（弧形进水堰、石英砂滤床）+ 中央双层检修管廊（出水/反冲洗水/反冲洗气/排水 + 气动蝶阀、压力表）+ 出水渠 + 反冲洗设备间
// T28-45：黄栏杆斜梯、反冲洗水波泡沫；animate(t, dt, status, stormIntensity=0) 暴雨时进水渠液位抬高、冲洗波加强。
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


const NCOL = 3, NROW = 2, NC = NCOL * NROW, WT = 0.35
const XA = -19.5
const SPAN = 6 * (4.2 + WT) + WT
const XB = XA + SPAN
const CW = (SPAN - (NCOL + 1) * WT) / NCOL
const CELL_D = 5.05, GAL = 3.4, CH_S = 1.35
const ZS0 = -9.6
const ZS1 = ZS0 + CH_S
const ZGS = ZS1 + CELL_D
const ZGN = ZGS + GAL
const ZN0 = ZGN + CELL_D
const ZN1 = 6.4
const ZI0 = ZS0, ZGO = ZN1, ZC0 = 6.7, ZC1 = 8.3
const H = 6.5, WL = 5.9, BED = 3.6
const BX0 = 9.6, BX1 = 19.5
const aisleZ = (ZGS + ZGN) / 2
const zSouth = ZGS + 0.7, zNorth = ZGN - 0.7

function sandTex() {
  const c = document.createElement('canvas'); c.width = c.height = 128; const g = c.getContext('2d')
  g.fillStyle = C.sand; g.fillRect(0, 0, 128, 128)
  let s = 3; const r = () => (s = (s * 9301 + 49297) % 233280) / 233280
  for (let i = 0; i < 1400; i++) { g.fillStyle = `rgba(${90 + r() * 80},${70 + r() * 60},${40 + r() * 40},0.5)`; g.fillRect(r() * 128, r() * 128, 1.5, 1.5) }
  const t = new THREE.CanvasTexture(c); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.repeat.set(3, 4); t.colorSpace = THREE.SRGBColorSpace; return t
}
function t293d01WeirTeeth(length, count, rise = 0.075) {
  const pitch = length / count, positions = []
  for (let i = 0; i < count; i++) {
    const z = -length / 2 + (i + 0.5) * pitch
    positions.push(0, rise, z - pitch / 2, 0, 0, z, 0, rise, z + pitch / 2)
    positions.push(0.02, rise, z + pitch / 2, 0.02, 0, z, 0.02, rise, z - pitch / 2)
  }
  const geometry = new THREE.BufferGeometry()
  geometry.setAttribute('position', new THREE.Float32BufferAttribute(positions, 3))
  geometry.computeVertexNormals()
  return geometry
}
function t293d01Builder(lowGpu) {
  const builder = new PartBuilder()
  const add = builder.add
  builder.add = function (geometry, ...args) {
    if (lowGpu) {
      const p = geometry.parameters
      if (geometry.type === 'CylinderGeometry') geometry = new THREE.CylinderGeometry(p.radiusTop, p.radiusBottom, p.height, Math.max(4, Math.floor(p.radialSegments * 0.4)), 1, p.openEnded, p.thetaStart, p.thetaLength)
      else if (geometry.type === 'SphereGeometry') geometry = new THREE.SphereGeometry(p.radius, Math.max(4, Math.floor(p.widthSegments * 0.4)), Math.max(3, Math.floor(p.heightSegments * 0.4)), p.phiStart, p.phiLength, p.thetaStart, p.thetaLength)
      else if (geometry.type === 'TorusGeometry') geometry = new THREE.TorusGeometry(p.radius, p.tube, 3, Math.max(6, Math.floor(p.tubularSegments * 0.4)), p.arc)
    }
    return add.call(this, geometry, ...args)
  }
  return builder
}
function foamTex() {
  const c = document.createElement('canvas'); c.width = c.height = 256; const g = c.getContext('2d')
  g.clearRect(0, 0, 256, 256)
  let s = 9; const rnd = () => (s = (s * 9301 + 49297) % 233280) / 233280
  for (let i = 0; i < 240; i++) {
    const x = rnd() * 256, y = rnd() * 256, r = 3 + rnd() * 16
    const gr = g.createRadialGradient(x, y, 0, x, y, r)
    gr.addColorStop(0, 'rgba(255,255,255,0.95)'); gr.addColorStop(0.5, 'rgba(230,236,232,0.5)'); gr.addColorStop(1, 'rgba(255,255,255,0)')
    g.fillStyle = gr; g.beginPath(); g.arc(x, y, r, 0, 7); g.fill()
  }
  const t = new THREE.CanvasTexture(c); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.repeat.set(2, 2); t.colorSpace = THREE.SRGBColorSpace; return t
}
function grateMat() {
  const c = document.createElement('canvas'); c.width = c.height = 64; const g = c.getContext('2d')
  g.fillStyle = '#243140'; g.fillRect(0, 0, 64, 64)
  g.fillStyle = '#d5dee8'; for (let x = 0; x < 64; x += 5) g.fillRect(x, 0, 2, 64)
  g.fillStyle = '#8ea0b4'; for (let y = 0; y < 64; y += 32) g.fillRect(0, y, 64, 3)
  const t = new THREE.CanvasTexture(c); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.repeat.set(3, 2); t.colorSpace = THREE.SRGBColorSpace
  return new THREE.MeshStandardMaterial({ map: t, roughness: 0.62, metalness: 0.38 })
}
const colX = (c) => XA + WT + CW / 2 + c * (CW + WT)
function cellAt(i) {
  const col = i % NCOL, row = i < NCOL ? 0 : 1, x = colX(col)
  const z0 = row === 0 ? ZS1 + WT * 0.5 : ZGN + WT * 0.5
  const z1 = row === 0 ? ZGS - WT * 0.5 : ZN0 - WT * 0.5
  return { i, col, row, x, z0, z1, zc: (z0 + z1) / 2, len: z1 - z0 }
}

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const lowGpu = Boolean(opts.lowGpu || opts.engine?.lowGpu || opts.lowEnd)
  const pb = t293d01Builder(lowGpu)
  const conc = M.concrete, CD = M.concreteDark
  const ss = std(P.stainless, 0.3, 0.7)
  const sand = new THREE.MeshStandardMaterial({ map: sandTex(), roughness: 0.95, transparent: true, opacity: 0.8, depthWrite: false })
  const gravel = std(0x8c998e, 0.96, 0)
  const filterBrick = std(0x465764, 0.7, 0.12)
  const valveBody = std(P.navy, 0.45, 0.5)
  const actMat = std(P.yellow, 0.45, 0.2)
  const pe = std(P.pe, 0.6, 0), blowerBody = std(P.steelBlue, 0.45, 0.4), compBlue = std(P.blue, 0.5, 0.2), tankRed = std(P.red, 0.45, 0.3)
  const pipeAir = M.pipeYellow, pipeBw = M.pipeBlue, pipeEff = M.pipeGreen, pipeDrain = M.pipeBrown
  const grate = grateMat()
  const midX = (XA + XB) / 2, spanX = XB - XA
  const yDr = 0.55, yEff = 1.65, yBw = 2.45, yAir = 3.5
  const zDr = zSouth, zEff = zSouth, zBw = zNorth, zAir = zNorth
  const cells = Array.from({ length: NC }, (_, i) => cellAt(i))
  const lateralMat = std(P.pe, 0.52, 0.02)
  const dial = (x, y, z) => {
    pb.add(new THREE.CylinderGeometry(0.085, 0.085, 0.028, 12), ss, x, y, z, 0, 0, Math.PI / 2)
    pb.add(new THREE.CylinderGeometry(0.068, 0.068, 0.01, 12), M.ivory, x + 0.02, y, z, 0, 0, Math.PI / 2)
    for (let tick = 0; tick < (lowGpu ? 4 : 8); tick++) { const a = -Math.PI * 0.75 + tick * Math.PI * 1.5 / (lowGpu ? 3 : 7); pb.boxC(0.009, 0.018, 0.006, x + 0.028, y + Math.cos(a) * 0.052, z + Math.sin(a) * 0.052, M.darkGray, a, 0, 0) }
    pipe(pb, [x + 0.035, y, z], [x + 0.035, y + 0.035, z + 0.025], 0.004, M.red, 4)
    pb.boxC(0.02, 0.14, 0.02, x - 0.08, y, z, M.steel)
  }

  // ── 双排池体：南进水渠 / 南格 / 中央管廊 / 北格 / 北渠 ──
  pb.box(BX1 - XA + 1.2, 0.3, ZC1 - ZS0 + 1.4, (XA + BX1) / 2, -0.3, (ZS0 + ZC1) / 2, CD)
  pb.box(spanX, H, WT, midX, 0, ZS0, conc)
  pb.box(spanX, H, WT, midX, 0, ZN1, conc)
  pb.box(spanX, H, WT, midX, 0, ZGS, conc)
  pb.box(spanX, H, WT, midX, 0, ZGN, conc)
  pb.box(spanX, WL - 0.16, WT, midX, 0, ZS1, conc)
  pb.box(spanX, WL - 0.16, WT, midX, 0, ZN0, conc)
  for (let i = 0; i <= NCOL; i++) {
    const x = XA + WT / 2 + i * (CW + WT)
    pb.box(WT, H, ZN1 - ZS0, x, 0, (ZS0 + ZN1) / 2, conc)
  }
  pb.boxC(spanX + 0.08, 0.1, WT + 0.08, midX, H + 0.05, ZS0, CD)
  pb.boxC(spanX + 0.08, 0.1, WT + 0.08, midX, H + 0.05, ZN1, CD)
  pb.boxC(spanX + 0.08, 0.1, WT + 0.06, midX, H + 0.05, ZGS, CD)
  pb.boxC(spanX + 0.08, 0.1, WT + 0.06, midX, H + 0.05, ZGN, CD)
  pb.add(new THREE.BoxGeometry(spanX - 0.4, 0.14, 0.14), M.concreteLight, midX, H - 0.03, ZS0 + 0.24, Math.PI / 4, 0, 0)
  pb.add(new THREE.BoxGeometry(spanX - 0.4, 0.14, 0.14), M.concreteLight, midX, H - 0.03, ZN1 - 0.24, -Math.PI / 4, 0, 0)
  for (const c of cells) {
    pb.box(CW - 0.2, 0.32, c.len - 0.15, c.x, 0, c.zc, CD)
    // 左侧保留观察剖带，滤料不遮挡气水分配层。
    pb.box(CW - 1.2, BED - 1.35, c.len - 0.15, c.x + 0.5, 1.35, c.zc, sand)
    // 分层滤床剖面：砾石承托层、滤砖配气层与可透视石英砂层。
    pb.box(CW - 1.2, 0.4, c.len - 0.28, c.x + 0.5, 0.95, c.zc, gravel)
    const brickShape = new THREE.Shape()
    brickShape.moveTo(-0.2, -0.18); brickShape.lineTo(0.2, -0.18); brickShape.lineTo(0.2, -0.05); brickShape.lineTo(-0.05, -0.05)
    brickShape.lineTo(-0.05, 0.05); brickShape.lineTo(0.2, 0.05); brickShape.lineTo(0.2, 0.18); brickShape.lineTo(-0.2, 0.18)
    brickShape.lineTo(-0.2, -0.02); brickShape.lineTo(0.05, -0.02); brickShape.lineTo(0.05, -0.08); brickShape.lineTo(-0.2, -0.08); brickShape.closePath()
    for (let brick = 0; brick < (lowGpu ? 5 : 10); brick++) {
      const x = c.x - CW * 0.42 + brick * CW * 0.84 / (lowGpu ? 4 : 9)
      pb.add(new THREE.ExtrudeGeometry(brickShape, { depth: c.len - 0.42, bevelEnabled: false }), filterBrick, x, 0.72, c.z0 + 0.21)
    }
    const lateralCount = lowGpu ? 4 : 8
    for (let k = 0; k < lateralCount; k++) {
      const z = c.z0 + 0.3 + k * (c.len - 0.6) / Math.max(1, lateralCount - 1)
      const y = 0.44 + (k % 2) * 0.045
      pipe(pb, [c.x - CW * 0.43, y, z], [c.x + CW * 0.43, y, z], 0.045, lateralMat, lowGpu ? 5 : 8)
      for (let vent = -1; vent <= 1; vent++) pb.cyl(0.018, 0.035, c.x + vent * CW * 0.22, y + 0.04, z, M.darkGray, lowGpu ? 4 : 6)
    }
    // 双侧 V 型集水槽与锯齿堰口，槽端留口接向初滤排水渠。
    const troughEnd = c.row === 0 ? c.z1 - 0.1 : c.z0 + 0.1
    for (const side of [-1, 1]) {
      const troughX = c.x + side * CW * 0.3, troughY = WL - 0.52
      pb.boxC(0.38, 0.04, c.len - 0.18, troughX - 0.15, troughY + 0.13, c.zc, ss, 0, 0, -0.52)
      pb.boxC(0.38, 0.04, c.len - 0.18, troughX + 0.15, troughY + 0.13, c.zc, ss, 0, 0, 0.52)
      pb.boxC(0.12, 0.035, c.len - 0.18, troughX, troughY - 0.03, c.zc, ss)
      const teeth = t293d01WeirTeeth(c.len - 0.25, lowGpu ? 12 : 20)
      pb.add(teeth, ss, troughX + side * 0.32, troughY + 0.2, c.zc)
      pb.add(teeth.clone(), ss, troughX - side * 0.32, troughY + 0.2, c.zc)
      pb.boxC(0.2, 0.16, 0.18, troughX, troughY - 0.1, troughEnd, ss)
      pipe(pb, [troughX, troughY - 0.15, troughEnd], [troughX, 0.55, troughEnd], 0.065, M.pipeBrown, 8)
    }
    const into = c.row === 0 ? 1 : -1
    const zWeir = c.row === 0 ? ZS1 : ZN0
    pb.add(new THREE.CylinderGeometry(1.7, 1.7, 0.42, 20, 1, true, -Math.PI / 2, Math.PI), ss, c.x, WL - 0.02, zWeir + into * 0.28, 0, c.row === 0 ? 0 : Math.PI, 0, 1, 1, 0.38)
    pb.boxC(CW - 0.35, 0.05, 0.05, c.x, WL + 0.08, zWeir + into * 0.08, ss)
    pipe(pb, [c.x - CW * 0.3, 0.55, troughEnd], [c.x + CW * 0.3, 0.55, troughEnd], 0.08, M.pipeBrown, 8)
  }
  const zInCh = (ZS0 + ZS1) / 2
  pipeRun(pb, [[XA - 2.5, 0.8, zInCh], [XA - 1.2, 0.8, zInCh], [XA - 1.2, 4.6, zInCh], [XA, 4.6, zInCh]], 0.45, M.pipeGray, 20)
  pb.box(2.2, 2.2, 2.2, XA - 2.6, 0, ZS0 - 2.0, M.ivory)
  pb.cyl(0.9, 2.6, XA - 2.6, 2.2 + 1.3, ZS0 - 2.0, pe, 24)
  pipeRun(pb, [[XA - 2.6, 4.9, ZS0 - 2.0], [XA - 2.6, H + 0.4, ZS0 - 2.0], [XA - 0.4, H + 0.4, zInCh], [XA - 0.4, WL - 0.2, zInCh]], 0.04, pipeAir, 6)

  // ── 池顶走道 + 黄栏杆；南侧斜梯上到池顶 ──
  pb.box(spanX, 0.06, 1.15, midX, H, ZS0 - 0.2, grate)
  pb.box(spanX, 0.06, 1.0, midX, H, ZN1 - 0.35, grate)
  pb.box(spanX, 0.06, 0.9, midX, H, ZGS - 0.55, grate)
  pb.box(spanX, 0.06, 0.9, midX, H, ZGN + 0.55, grate)
  for (let i = 0; i <= NCOL; i++) {
    const x = XA + WT / 2 + i * (CW + WT)
    pb.boxC(0.62, 0.05, CELL_D - 0.2, x, H + 0.02, (ZS1 + ZGS) / 2, grate)
    pb.boxC(0.62, 0.05, CELL_D - 0.2, x, H + 0.02, (ZGN + ZN0) / 2, grate)
  }
  railLine(pb, XA, ZS0 - 0.72, XB, ZS0 - 0.72, H, { mat: M.railing, step: 2.0 })
  railLine(pb, XA, ZN1 + 0.08, XB, ZN1 + 0.08, H, { mat: M.railing, step: 2.0 })
  railLine(pb, XA, ZGS + 0.12, XB, ZGS + 0.12, H, { mat: M.railing, step: 2.1, toe: false })
  railLine(pb, XA, ZGN - 0.12, XB, ZGN - 0.12, H, { mat: M.railing, step: 2.1, toe: false })
  railLine(pb, XA, ZS0 - 0.72, XA, ZN1 + 0.08, H, { mat: M.railing, step: 2.0 })
  railLine(pb, XB, ZS0 - 0.72, XB, ZN1 + 0.08, H, { mat: M.railing, step: 2.0 })
  stairs(pb, XA + 0.15, ZS0 - 1.05, H, 0.95, M.grating, { dir: 1, axis: 'x', railMat: M.railing })

  // ── 中央双层管廊：下层四总管，上层格栅检修走道 ──
  pb.box(spanX, 0.16, GAL - 0.2, midX, 0, aisleZ, M.concreteLight)
  const deckY = 4.48
  const deckRun = stairs(pb, XA + 0.4, aisleZ, deckY, 0.78, M.grating, { dir: 1, axis: 'x', railMat: M.railing })
  const deckX0 = XA + 0.55 + deckRun, deckX1 = XB - 0.25
  pb.box(deckX1 - deckX0, 0.06, GAL - 0.55, (deckX0 + deckX1) / 2, deckY, aisleZ, grate)
  pb.boxC(deckX1 - deckX0, 0.26, 0.2, (deckX0 + deckX1) / 2, deckY - 0.16, ZGS + 0.38, conc)
  pb.boxC(deckX1 - deckX0, 0.26, 0.2, (deckX0 + deckX1) / 2, deckY - 0.16, ZGN - 0.38, conc)
  railLine(pb, deckX0, ZGS + 0.32, deckX1, ZGS + 0.32, deckY, { mat: M.railing, h: 1.05, step: 1.8 })
  railLine(pb, deckX0, ZGN - 0.32, deckX1, ZGN - 0.32, deckY, { mat: M.railing, h: 1.05, step: 1.8 })
  railLine(pb, deckX1, ZGS + 0.32, deckX1, ZGN - 0.32, deckY, { mat: M.railing, h: 1.05, step: 1.5 })
  for (let x = deckX0 + 0.4; x < XB; x += 4.4) {
    pb.boxC(0.1, deckY - 0.1, 0.1, x, deckY / 2, zSouth, M.steel)
    pb.boxC(0.1, deckY - 0.1, 0.1, x, deckY / 2, zNorth, M.steel)
    pb.boxC(0.08, 0.08, zNorth - zSouth, x, yEff, (zSouth + zNorth) / 2, M.steel)
    pb.boxC(0.08, 0.08, zNorth - zSouth, x, yAir - 0.15, (zSouth + zNorth) / 2, M.steel)
  }
  pipeRun(pb, [[XB, yEff, zEff], [XA + 1.1, yEff, zEff]], 0.28, pipeEff, 14)
  pipeRun(pb, [[XB, yBw, zBw], [XA + 1.1, yBw, zBw]], 0.24, pipeBw, 14)
  pipeRun(pb, [[XB, yAir, zAir], [XA + 1.1, yAir, zAir]], 0.18, pipeAir, 12)
  pipeRun(pb, [[XB, yDr, zDr], [XA + 1.1, yDr, zDr]], 0.18, pipeDrain, 12)
  pipe(pb, [deckX0, 4.05, aisleZ], [XB + 0.3, 4.05, aisleZ], 0.02, ss, 6)
  for (const c of cells) {
    const zRack = c.row === 0 ? zSouth : zNorth
    const zWall = c.row === 0 ? ZGS : ZGN
    const xe = c.x - 2.1, xb = c.x - 0.55, xa = c.x + 0.85, xd = c.x + 2.15
    pipeRun(pb, [[xe, yEff, zWall], [xe, yEff, zRack]], 0.16, pipeEff, 10)
    valve(pb, [xe, yEff, (zWall + zRack) / 2], 'z', 0.16, valveBody, actMat)
    // 止回阀、执行器限位盒和电磁阀岛随每格支路布置。
    pb.add(new THREE.CylinderGeometry(0.17, 0.17, 0.22, lowGpu ? 8 : 14), valveBody, xe, yEff, (zWall + zRack) / 2 + (c.row === 0 ? -0.36 : 0.36), Math.PI / 2, 0, 0)
    pb.boxC(0.22, 0.16, 0.18, xe, yEff + 0.46, (zWall + zRack) / 2, actMat)
    dial(xe + 0.28, yEff + 0.28, (zWall + zRack) / 2)
    pipeRun(pb, [[xb, yBw, zWall], [xb, yBw, zRack]], 0.16, pipeBw, 10)
    valve(pb, [xb, yBw, (zWall + zRack) / 2], 'z', 0.16, valveBody, actMat)
    const meterY = yBw
    pb.add(new THREE.CylinderGeometry(0.29, 0.29, 0.42, lowGpu ? 8 : 16), ss, c.x, meterY, zRack, Math.PI / 2, 0, 0)
    flange(pb, [c.x, meterY, zRack - 0.25], 'z', 0.34, ss, 0.055)
    flange(pb, [c.x, meterY, zRack + 0.25], 'z', 0.34, ss, 0.055)
    pb.boxC(0.18, 0.22, 0.15, c.x, meterY + 0.38, zRack, M.screen)
    pb.boxC(0.52, 0.18, 0.24, xb, yBw + 0.53, zWall, ss)
    for (let coil = 0; coil < 3; coil++) { pb.boxC(0.12, 0.18, 0.14, xb - 0.16 + coil * 0.16, yBw + 0.69, zWall, M.darkGray); pb.cyl(0.025, 0.06, xb - 0.16 + coil * 0.16, yBw + 0.8, zWall, actMat, 6) }
    pipeRun(pb, [[xa, yAir, zWall], [xa, yAir, zRack]], 0.12, pipeAir, 8)
    valve(pb, [xa, yAir, (zWall + zRack) / 2], 'z', 0.12, valveBody, actMat)
    dial(xa + 0.24, yAir + 0.26, (zWall + zRack) / 2)
    pipeRun(pb, [[xd, yDr, zWall], [xd, yDr, zRack]], 0.12, pipeDrain, 8)
    valve(pb, [xd, yDr, (zWall + zRack) / 2], 'z', 0.12, valveBody, M.darkGray, { act: 'wheel' })
    const into = c.row === 0 ? -1 : 1
    pipe(pb, [xb, yBw, zWall], [xb, 0.85, zWall + into * 0.55], 0.09, pipeBw, 8)
    pipe(pb, [xa, yAir, zWall], [xa, 0.7, zWall + into * 0.45], 0.07, pipeAir, 8)
    pipe(pb, [xb, 0.85, zWall + into * 0.55], [xb, 0.44, c.zc], 0.07, pipeBw, 8)
    pipe(pb, [xb, 0.44, c.z0 + 0.2], [xb, 0.44, c.z1 - 0.2], 0.08, pipeBw, 8)
    pipe(pb, [xa, 0.7, zWall + into * 0.45], [xa, 0.48, c.zc], 0.055, pipeAir, 8)
    pipe(pb, [xa, 0.48, c.z0 + 0.2], [xa, 0.48, c.z1 - 0.2], 0.055, pipeAir, 8)
    flange(pb, [xe, yEff, zWall], 'z', 0.22, valveBody, 0.05)
  }
  pipeRun(pb, [[XB - 0.2, yEff, zEff], [8.9, yEff, zEff], [8.9, 1.12, (ZC0 + ZC1) / 2], [BX1 - 0.2, 1.12, (ZC0 + ZC1) / 2]], 0.28, pipeEff, 14)
  valve(pb, [8.9, 1.12, 2.2], 'z', 0.2, valveBody, actMat)

  // ── 出水渠 ──
  const outSpan = BX1 - XA
  pb.box(outSpan, 1.4, 0.25, (XA + BX1) / 2, 0, ZC0, conc)
  pb.box(outSpan, 1.4, 0.25, (XA + BX1) / 2, 0, ZC1, conc)
  pb.box(0.25, 1.4, ZC1 - ZC0, XA, 0, (ZC0 + ZC1) / 2, conc)
  pb.box(outSpan - 0.3, 0.25, ZC1 - ZC0, (XA + BX1) / 2, 0, (ZC0 + ZC1) / 2, CD)
  pb.boxC(0.06, 0.4, ZC1 - ZC0 - 0.2, BX1 - 0.6, 1.02, (ZC0 + ZC1) / 2, ss)
  pipeRun(pb, [[BX1, 0.7, (ZC0 + ZC1) / 2], [BX1 + 1.0, 0.7, (ZC0 + ZC1) / 2]], 0.4, M.pipeGray, 16)

  // ── 反冲洗设备间 ──
  pb.box(BX1 - BX0, 0.2, ZGO - ZI0, (BX0 + BX1) / 2, 0, (ZI0 + ZGO) / 2, M.concreteLight)
  for (const z of [ZI0 - 0.15, ZGO + 0.15]) pb.box(BX1 - BX0, 1.2, 0.3, (BX0 + BX1) / 2, 0, z, M.wallPanel)
  pb.box(0.3, 1.2, ZGO - ZI0, BX1 + 0.15, 0, (ZI0 + ZGO) / 2, M.wallPanel)
  pb.box(0.3, 1.2, ZGO - ZI0, BX0 - 0.15, 0, (ZI0 + ZGO) / 2, M.wallPanel)
  for (const x of [BX0 - 0.15, (BX0 + BX1) / 2, BX1 + 0.15]) for (const z of [ZI0 - 0.15, (ZI0 + ZGO) / 2, ZGO + 0.15]) pb.box(0.35, 7.0, 0.35, x, 0, z, conc)
  for (const z of [ZI0 - 0.15, (ZI0 + ZGO) / 2, ZGO + 0.15]) pb.boxC(BX1 - BX0 + 0.3, 0.5, 0.3, (BX0 + BX1) / 2, 6.75, z, conc)
  for (const x of [BX0 - 0.15, (BX0 + BX1) / 2, BX1 + 0.15]) pb.boxC(0.3, 0.5, ZGO - ZI0 + 0.3, x, 6.75, (ZI0 + ZGO) / 2, conc)
  pb.boxC(BX1 - BX0, 0.35, 0.25, (BX0 + BX1) / 2, 6.3, 0.5, M.yellow)
  const pumpPts = [], blowerPts = []
  const pumpXs = [11.6, 14.4, 17.2], pz = 3.9
  for (const x of pumpXs) {
    pb.box(1.0, 0.3, 2.6, x, 0.2, pz, CD); pb.boxC(0.9, 0.12, 2.4, x, 0.56, pz, M.darkGray)
    pb.add(new THREE.CylinderGeometry(0.42, 0.42, 0.32, 20), M.motorBlue, x, 1.05, pz - 0.55, Math.PI / 2, 0, 0)
    pb.cyl(0.18, 0.25, x, 1.05, pz - 0.85, M.motorBlue, 12, Math.PI / 2, 0, 0)
    pb.boxC(0.25, 0.3, 0.3, x, 0.75, pz - 0.55, M.motorBlue)
    pb.boxC(0.4, 0.3, 0.35, x, 1.05, pz - 0.1, actMat)
    motor(pb, x, 1.05, pz + 0.65, 0.3, 0.9, 'z', M.motorGreen)
    pipeRun(pb, [[x, 1.05, pz - 0.97], [x, 1.05, pz - 1.6], [x, -0.2, pz - 1.6]], 0.17, pipeBw, 10)
    pipeRun(pb, [[x, 1.5, pz - 0.55], [x, yBw, pz - 0.55], [x, yBw, zBw]], 0.15, pipeBw, 10)
    valve(pb, [x, 2.05, pz - 0.55], 'y', 0.14, valveBody, M.motorBlue)
    pumpPts.push(new THREE.Vector3(x, 1.05, pz - 0.1))
  }
  pipeRun(pb, [[XB, yBw, zBw], [pumpXs[2] + 0.2, yBw, zBw]], 0.24, pipeBw, 14)
  const blXs = [12.4, 16.4], bz = -2.6
  for (const x of blXs) {
    pb.box(1.6, 0.25, 3.0, x, 0.2, bz, M.darkGray)
    pb.add(roundedBoxGeo(1.1, 0.9, 0.9, 0.18), blowerBody, x, 1.05, bz - 0.6)
    motor(pb, x + 0.1, 0.85, bz + 0.75, 0.32, 0.9, 'z', M.motorBlue)
    pb.boxC(0.18, 1.2, 1.7, x - 0.62, 1.05, bz + 0.1, actMat)
    pb.cyl(0.35, 1.3, x - 0.2, 2.15, bz - 0.6, M.steel, 16)
    pb.add(new THREE.CylinderGeometry(0.42, 0.42, 0.06, 16), M.darkGray, x - 0.2, 2.82, bz - 0.6)
    pipeRun(pb, [[x + 0.3, 1.05, bz - 1.05], [x + 0.3, 1.05, bz - 1.5], [x + 0.3, 2.6, bz - 1.5]], 0.14, M.steel, 10)
    pb.cyl(0.3, 1.1, x + 0.3, 3.1, bz - 1.5, M.steel, 16)
    pipeRun(pb, [[x + 0.3, 3.65, bz - 1.5], [x + 0.3, yAir, bz - 1.5], [x + 0.3, yAir, zAir]], 0.14, pipeAir, 10)
    valve(pb, [x + 0.3, yAir, 0.4], 'z', 0.14, valveBody, actMat)
    blowerPts.push(new THREE.Vector3(x - 0.62, 1.05, bz + 0.1))
  }
  pipeRun(pb, [[XB, yAir, zAir], [blXs[1] + 0.5, yAir, zAir]], 0.18, pipeAir, 12)
  pb.box(1.4, 0.9, 0.9, 17.8, 0.2, -6.9, compBlue)
  pb.cyl(0.45, 1.8, 15.9, 0.2 + 0.9 + 0.3, -7.2, tankRed, 16)
  pb.add(new THREE.SphereGeometry(0.45, 16, 8, 0, Math.PI * 2, 0, Math.PI / 2), tankRed, 15.9, 2.3, -7.2)
  for (const dx of [-0.3, 0.3]) pb.boxC(0.06, 0.5, 0.06, 15.9 + dx, 0.45, -7.2, M.steel)
  pipeRun(pb, [[15.9, 2.0, -6.75], [15.9, 4.05, -6.75], [XB + 0.3, 4.05, aisleZ]], 0.025, ss, 6)
  for (let i = 0; i < 6; i++) { const x = BX0 + 1.0 + i * 0.85; pb.box(0.8, 2.2, 0.6, x, 0.2, ZI0 + 0.7, M.ivory); pb.boxC(0.7, 2.0, 0.01, x, 1.3, ZI0 + 1.01, M.gray); pb.boxC(0.25, 0.15, 0.012, x, 1.9, ZI0 + 1.02, M.screen) }
  const lamps = controlBox(pb, group, BX0 + 6.5, 0.2, ZI0 + 0.8, 0, { w: 1.0, h: 2.0, d: 0.6, legs: false })
  pb.boxC(1.6, 0.06, 1.6, 18.2, 0.25, -4.6, grate)
  pb.build(group)

  // ── 水面 / 反冲洗波 ──
  const wFilt = waterMat(C.clarified, 0.6, 'rgba(255,255,255,0.22)'); wFilt.map.repeat.set(2, 1)
  const inMat = waterMat(C.clarified, 0.8); inMat.map.repeat.set(8, 1)
  const wOut = waterMat(C.effluent, 0.75); wOut.map.repeat.set(14, 1)
  const waterPB = new PartBuilder()
  for (const c of cells) {
    const g = new THREE.PlaneGeometry(CW - 0.25, c.len - 0.2); g.rotateX(-Math.PI / 2); g.translate(c.x, WL - 0.28, c.zc)
    waterPB.add(g, wFilt)
  }
  const inS = new THREE.PlaneGeometry(spanX - 0.5, ZS1 - ZS0 - 0.35); inS.rotateX(-Math.PI / 2); inS.translate(midX, WL + 0.08, (ZS0 + ZS1) / 2)
  const inN = new THREE.PlaneGeometry(spanX - 0.5, ZN1 - ZN0 - 0.3); inN.rotateX(-Math.PI / 2); inN.translate(midX, WL + 0.02, (ZN0 + ZN1) / 2)
  waterPB.add(inS, inMat); waterPB.add(inN, inMat)
  const holder = new THREE.Group(); waterPB.build(holder, { cloneMaterials: false, shadow: false })
  let filtWater, inlet
  for (const m of holder.children) { if (m.material === wFilt) filtWater = m; else inlet = m; group.add(m) }
  const outCh = new THREE.Mesh(new THREE.PlaneGeometry(outSpan - 0.4, ZC1 - ZC0 - 0.15), wOut)
  outCh.rotation.x = -Math.PI / 2; outCh.position.set((XA + BX1) / 2, 1.02, (ZC0 + ZC1) / 2); group.add(outCh)
  const foamMat = new THREE.MeshBasicMaterial({ map: foamTex(), transparent: true, opacity: 0.8, depthWrite: false })
  const foam = new THREE.Mesh(new THREE.PlaneGeometry(CW * 0.9, cells[0].len * 0.88), foamMat)
  foam.rotation.x = -Math.PI / 2; foam.renderOrder = 4; group.add(foam)
  const waveGeo = new THREE.PlaneGeometry(CW * 0.88, cells[0].len * 0.86, lowGpu ? 6 : 16, lowGpu ? 4 : 10); waveGeo.rotateX(-Math.PI / 2)
  const waveBase = Float32Array.from(waveGeo.attributes.position.array)
  const waveMat = new THREE.MeshStandardMaterial({ color: P.effluentHi, transparent: true, opacity: 0.45, roughness: 0.12, metalness: 0.04, depthWrite: false })
  const wave = new THREE.Mesh(waveGeo, waveMat); wave.renderOrder = 3; group.add(wave)
  const NB = lowGpu ? 128 : 640, bPos = new Float32Array(NB * 3), bSeed = new Float32Array(NB)
  let t293d01Seed = 0x3d01029
  const t293d01Random = () => { t293d01Seed = (t293d01Seed * 1664525 + 1013904223) >>> 0; return t293d01Seed / 0x100000000 }
  for (let i = 0; i < NB; i++) {
    bPos[i * 3] = (t293d01Random() - 0.5) * CW * 0.82
    bPos[i * 3 + 1] = BED + t293d01Random() * (WL - BED)
    bPos[i * 3 + 2] = (t293d01Random() - 0.5) * cells[0].len * 0.8
    bSeed[i] = t293d01Random()
  }
  const bGeo = new THREE.BufferGeometry(); bGeo.setAttribute('position', new THREE.BufferAttribute(bPos, 3))
  const bubbles = new THREE.Points(bGeo, new THREE.PointsMaterial({ color: 0xffffff, size: 0.11, transparent: true, opacity: 0.88, depthWrite: false }))
  group.add(bubbles)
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

  const proxy = (name, w, h, d, x, y, z) => { const m = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), new THREE.MeshBasicMaterial({ visible: false })); m.name = name; m.position.set(x, y, z); group.add(m); return m }
  const equip = []
  pumpXs.forEach((x, i) => equip.push({ key: `bw-pump-${i + 1}`, category: '冲洗泵', object: proxy(`${i + 1}#反冲洗泵`, 1.2, 1.6, 2.6, x, 1.0, pz) }))
  blXs.forEach((x, i) => equip.push({ key: `bw-blower-${i + 1}`, category: '风机', object: proxy(`${i + 1}#反冲洗风机`, 1.8, 3.6, 3.4, x, 1.8, bz - 0.4) }))
  cells.forEach((c, i) => equip.push({ key: `filter-valves-${i + 1}`, category: '阀门', object: proxy(`${i + 1}#滤格阀组`, 4.2, 3.2, 1.6, c.x, 2.1, c.row === 0 ? zSouth : zNorth) }))
  plate(group, '反硝化深床滤池', midX, 3.5, ZS0 - WT - 0.02, 5.6, 0.9, Math.PI)
  plate(group, '反冲洗设备间', (BX0 + BX1) / 2, 0.75, ZGO + 0.32, 3.4, 0.55, 0)

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 8.6, -2)
  group.userData.equip = equip
  let cur = opts.status || 'run', stormK = 0, ang = 0
  const setStatus = (st) => { cur = st; applyLamps(lamps, st) }
  setStatus(cur); group.userData.setStatus = setStatus
  const CYCLE = 14
  group.userData.animate = (t, dt, status, stormIntensity = 0) => {
    const st = status || cur; if (st !== cur) setStatus(st)
    const run = st === 'run'
    const storm = Math.max(0, Math.min(1, Number(stormIntensity) || 0))
    const damp = dt > 0 ? 1 - Math.exp(-2.4 * Math.min(dt, 0.1)) : 1
    stormK += (storm - stormK) * damp
    const flow = 1 + stormK * 1.4
    inMat.map.offset.x = (-t * 0.03 * flow) % 1
    wOut.map.offset.x = (-(run ? t : t * 0.25) * 0.05 * flow) % 1
    wFilt.map.offset.y = (t * 0.01 * flow) % 1
    if (inlet) inlet.position.y = stormK * 0.24 + Math.sin(t * (1.4 + stormK)) * 0.015 * stormK
    outCh.position.y = 1.02 + stormK * 0.12
    if (filtWater) filtWater.position.y = stormK * 0.05
    if (run) {
      const k = Math.floor(t / CYCLE) % NC, ph = (t % CYCLE) / CYCLE, c = cells[k]
      const swell = Math.sin(ph * Math.PI)
      foam.visible = true; wave.visible = true; bubbles.visible = ph < 0.8
      foam.position.set(c.x, WL - 0.2 + 0.12 * swell, c.zc)
      foamMat.opacity = 0.42 + 0.45 * swell
      foamMat.map.offset.set((t * (0.28 + stormK * 0.22)) % 1, (t * (0.45 + stormK * 0.2)) % 1)
      const amp = (ph < 0.72 ? 0.075 : 0.035) * (0.55 + swell) * (1 + stormK * 0.85)
      const arr = waveGeo.attributes.position.array
      if (!lowGpu) {
        for (let i = 0; i < arr.length; i += 3) {
          const x = waveBase[i], z = waveBase[i + 2]
          arr[i + 1] = waveBase[i + 1] + amp * Math.sin(x * 1.6 + t * 3.1) * Math.cos(z * 1.25 - t * 2.5)
        }
        waveGeo.attributes.position.needsUpdate = true
      }
      wave.position.set(c.x, WL - 0.24 + 0.05 * swell, c.zc)
      bubbles.position.set(c.x, 0, c.zc)
      const step = Math.min(0.05, Math.max(0, dt || 0))
      const speed = (ph < 0.72 ? 1.7 : 0.85) * (1 + stormK * 0.8)
      const p = bGeo.attributes.position.array
      for (let i = 0; i < NB; i++) { let y = p[i * 3 + 1] + step * speed * (1.1 + bSeed[i]); if (y > WL - 0.25) y = BED; p[i * 3 + 1] = y }
      bGeo.attributes.position.needsUpdate = true
      ang += (dt || 0) * 25; place(ang)
    } else { foam.visible = false; wave.visible = false; bubbles.visible = false }
    if (st === 'fault' && lamps.red) lamps.red.material.emissiveIntensity = 0.6 + 0.6 * Math.abs(Math.sin(t * 5))
  }
  return group
}
