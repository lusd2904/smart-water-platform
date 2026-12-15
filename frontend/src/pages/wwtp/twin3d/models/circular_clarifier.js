// 圆形沉淀池（辐流式，中心进水/周边出水）— 初沉/二沉通用
// opts.variant: 'secondary'（默认，全桥周边传动刮吸泥机：吸泥管+集泥槽+虹吸）| 'primary'（半桥周边传动刮泥机：对数螺旋刮板+撇渣）
// T28-45：池壁倒角、立体三角堰槽、配水筒导流裙板、黄栏杆格子板桁架与边沿滚轮；animate 第 4 参 stormIntensity 抬高液位并加快撇渣流。
import * as THREE from 'three'
import { M, lampMat, statusColor } from '../core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../core/builder.js'
import { signalTower, applyLamps } from '../core/common.js'
import { C, P } from '../core/palette.js'

export const meta = {
  type: 'circular_clarifier',
  name: '圆形沉淀池',
  refs: [
    'ZBGX 周边传动刮吸泥机：中心进水、周边出水、中心排泥，稳流筒、三角堰板、浮渣挡板、撇渣斗 https://www.wthb.com.cn/product/71.html',
    '全桥式周边传动刮吸泥机：工作桥+双周边驱动+吸泥管+集泥槽+虹吸+出水堰刷，线速度≤2.4m/min http://www.xlhb88.com/articles/zbcdgn.html',
    '周边传动刮泥机结构：主桥架/驱动端梁/中心转轴集电环/中立柱/集泥桶/稳流筒 http://www.sgthb.com/pd.jsp?fromColId=2&id=31',
    '无锡芦村污水厂二沉池 Φ36m，池边水深 4.5m https://files.h2o-china.com/paper/200911/241671258009061.pdf',
    'ZBG 周边传动刮泥机（初沉，对数螺旋刮板） https://www.tnwhb.com/chanpinzhongxin/a2/206.html',
    '现场照片：全桥式周边传动刮泥机 http://www.njlj2019.com/jsshow-491812.html',
  ],
  size: { w: 39, d: 39, h: 5.2 },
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


const R_IN = 18          // 池内半径（Φ36）
const WALL_T = 0.4
const WALL_H = 3.2       // 池壁顶（地面以上，示意）
const WL = 2.9           // 水面标高
const R_LAUNDER_IN = 16.75   // 出水槽内侧壁（堰板所在）
const R_BAFFLE = 16.2        // 浮渣挡板
const R_FEED = 2.6           // 稳流筒
const DECK_Y = 3.55          // 桥面标高

// 不锈钢三角锯齿堰（有厚度的 V 形齿环）
function sawRing(r, yBase, toothH, n, thick = 0.05) {
  const pos = [], nor = []
  const inn = r - thick * 0.5, out = r + thick * 0.5
  const P = (a, yy, rad) => [Math.cos(a) * rad, yy, Math.sin(a) * rad]
  const tri = (a, b, c) => {
    const ax = b[0] - a[0], ay = b[1] - a[1], az = b[2] - a[2]
    const bx = c[0] - a[0], by = c[1] - a[1], bz = c[2] - a[2]
    let nx = ay * bz - az * by, ny = az * bx - ax * bz, nz = ax * by - ay * bx
    const len = Math.hypot(nx, ny, nz) || 1
    nx /= len; ny /= len; nz /= len
    pos.push(a[0], a[1], a[2], b[0], b[1], b[2], c[0], c[1], c[2])
    nor.push(nx, ny, nz, nx, ny, nz, nx, ny, nz)
  }
  for (let i = 0; i < n; i++) {
    const a0 = i / n * Math.PI * 2, a1 = (i + 1) / n * Math.PI * 2, am = (a0 + a1) / 2
    const yTip = yBase + toothH, yN = yBase + toothH * 0.2
    const b0i = P(a0, yBase, inn), b0o = P(a0, yBase, out)
    const b1i = P(a1, yBase, inn), b1o = P(a1, yBase, out)
    const t0i = P(a0, yTip, inn), t0o = P(a0, yTip, out)
    const t1i = P(a1, yTip, inn), t1o = P(a1, yTip, out)
    const ni = P(am, yN, inn), no = P(am, yN, out)
    tri(b0i, t0i, ni); tri(b0i, ni, b1i); tri(b1i, ni, t1i)
    tri(b0o, no, t0o); tri(b0o, b1o, no); tri(b1o, t1o, no)
    tri(t0i, t0o, no); tri(t0i, no, ni)
    tri(t1i, ni, no); tri(t1i, no, t1o)
    tri(b0i, b0o, b1o); tri(b0i, b1o, b1i)
  }
  const g = new THREE.BufferGeometry()
  g.setAttribute('position', new THREE.Float32BufferAttribute(pos, 3))
  g.setAttribute('normal', new THREE.Float32BufferAttribute(nor, 3))
  return g
}

export function build(opts = {}) {
  const detail = !opts.lowGpu
  const variant = opts.variant === 'primary' ? 'primary' : 'secondary'
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder()
  const concrete = M.concrete, cLight = M.concreteLight
  const stainless = std(P.stainless, 0.3, 0.75)
  const weirMat = std(P.stainless, 0.3, 0.7, { side: THREE.DoubleSide })
  const paint = std(variant === 'secondary' ? P.blue : P.teal, 0.45, 0.35)   // 桥架涂装
  const frp = std(P.frpLight, 0.5, 0.2)

  // ── 地坪与池体 ──
  pb.add(new THREE.RingGeometry(R_IN + WALL_T, R_IN + WALL_T + 1.6, 96), cLight, 0, 0.02, 0, -Math.PI / 2, 0, 0)
  ringWall(pb, R_IN, R_IN + WALL_T, 0, WALL_H, concrete, { seg: 128 })
  // 池顶压顶（走轮轨道面）+ 圆角防水沿、外滴水线
  ringWall(pb, R_IN - 0.05, R_IN + WALL_T + 0.15, WALL_H, WALL_H + 0.12, M.concreteDark, { seg: 128 })
  pb.add(new THREE.TorusGeometry(R_IN + WALL_T * 0.35, 0.1, 6, 96), cLight, 0, WALL_H + 0.1, 0, Math.PI / 2, 0, 0)
  pb.add(new THREE.TorusGeometry(R_IN + WALL_T + 0.1, 0.045, 6, 80), M.concreteDark, 0, WALL_H - 0.04, 0, Math.PI / 2, 0, 0)
  // 环池防滑砖缝及内侧细密防滑槽，使用既有材质批次。
  if (detail) for (let i = 0; i < 192; i++) {
    const a = i * Math.PI * 2 / 192
    pb.boxC(0.5, 0.012, 0.014, Math.cos(a) * (R_IN + 0.2), WALL_H + 0.129, Math.sin(a) * (R_IN + 0.2), cLight, 0, -a)
  }
  // 外壁腰线/分缝
  for (let i = 0; i < 24; i++) { const a = i / 24 * Math.PI * 2; pb.boxC(0.03, WALL_H - 0.2, 0.06, Math.cos(a) * (R_IN + WALL_T + 0.01), WALL_H / 2, Math.sin(a) * (R_IN + WALL_T + 0.01), M.concreteDark, 0, -a, 0) }
  railArc(pb, R_IN + WALL_T + 0.72, Math.PI / 2 + 0.28, Math.PI / 2 + Math.PI * 2 - 0.28, WALL_H + 0.14, { h: 1.05, mat: M.railing, step: 1.9 })
  // 池底（锥形泥斗面）与污泥层
  pb.add(new THREE.CylinderGeometry(R_IN, 3, 0.6, 64, 1, true), concrete, 0, 0.3, 0, Math.PI, 0, 0)
  pb.add(new THREE.CircleGeometry(R_IN, 64), M.concreteDark, 0, 0.62, 0, -Math.PI / 2, 0, 0)
  pb.add(new THREE.CylinderGeometry(R_IN - 0.5, 3, 0.35, 64), M.sludge, 0, 0.82, 0)

  // ── 出水槽（环形）+ 立体三角堰 ──
  ringWall(pb, R_LAUNDER_IN, R_LAUNDER_IN + 0.18, 1.9, WL - 0.08, concrete, { seg: 96 })
  pb.add(new THREE.RingGeometry(R_LAUNDER_IN + 0.18, R_IN, 96), M.concreteDark, 0, 2.05, 0, -Math.PI / 2, 0, 0)
  ringWall(pb, R_LAUNDER_IN - 0.015, R_LAUNDER_IN + 0.03, WL - 0.46, WL - 0.22, stainless, { seg: 80, top: false })
  pb.add(sawRing(R_LAUNDER_IN - 0.07, WL - 0.4, 0.34, 168, 0.055), weirMat)
  // 出水槽支撑牛腿
  for (let i = 0; i < 48; i++) { const a = i / 48 * Math.PI * 2; pb.boxC(0.12, 0.25, 0.4, Math.cos(a) * (R_LAUNDER_IN + 0.3), 1.95, Math.sin(a) * (R_LAUNDER_IN + 0.3), concrete, 0, -a, 0) }
  // 浮渣挡板 + 支架
  ringWall(pb, R_BAFFLE, R_BAFFLE + 0.02, WL - 0.3, WL + 0.2, frp, { seg: 128, top: false })
  for (let i = 0; i < 48; i++) { const a = (i + 0.5) / 48 * Math.PI * 2; const r0 = R_BAFFLE, r1 = R_LAUNDER_IN; pb.boxC(r1 - r0, 0.05, 0.05, Math.cos(a) * (r0 + r1) / 2, WL + 0.12, Math.sin(a) * (r0 + r1) / 2, M.steel, 0, -a, 0) }

  // ── 中心：支墩、进水竖管、稳流筒、中心旋转支座 ──
  pb.cyl(0.9, DECK_Y - 0.2, 0, (DECK_Y - 0.2) / 2, 0, concrete, 32)
  ringWall(pb, R_FEED, R_FEED + 0.04, 1.55, WL + 0.28, stainless, { seg: 48, top: false })
  pb.add(new THREE.CylinderGeometry(R_FEED + 0.04, R_FEED + 0.72, 0.62, 40, 1, true), stainless, 0, 1.22, 0)
  pb.add(new THREE.TorusGeometry(R_FEED + 0.02, 0.045, 6, 48), M.steel, 0, WL + 0.28, 0, Math.PI / 2, 0, 0)
  pb.add(new THREE.TorusGeometry(R_FEED + 0.7, 0.035, 6, 40), M.steel, 0, 0.92, 0, Math.PI / 2, 0, 0)
  for (let i = 0; i < 12; i++) {
    const a = i / 12 * Math.PI * 2
    pb.boxC(0.42, 0.85, 0.035, Math.cos(a) * (R_FEED + 0.28), 2.15, Math.sin(a) * (R_FEED + 0.28), stainless, 0, -a, 0)
    pb.boxC(0.16, 0.22, 0.16, Math.cos(a) * (R_FEED - 0.15), 1.15, Math.sin(a) * (R_FEED - 0.15), M.darkGray, 0, -a, 0)
  }
  for (let i = 0; i < 8; i++) { const a = i / 8 * Math.PI * 2; pipe(pb, [Math.cos(a) * 0.9, WL + 0.2, Math.sin(a) * 0.9], [Math.cos(a) * R_FEED, WL + 0.2, Math.sin(a) * R_FEED], 0.04, M.steel, 6) }
  // 进水管（-X 方向埋地进入，地面露出检查井）
  pb.box(1.6, 0.5, 1.6, -R_IN - 3.2, 0, 0, M.concreteDark)
  pb.add(new THREE.CircleGeometry(0.4, 20), M.darkGray, -R_IN - 3.2, 0.51, 0, -Math.PI / 2, 0, 0)
  // 排泥管井 & 出水管（+X）
  pipeRun(pb, [[R_IN + WALL_T, 2.1, 1.8], [R_IN + 3.0, 2.1, 1.8], [R_IN + 3.0, 0.4, 1.8], [R_IN + 4.5, 0.4, 1.8]], 0.35, M.pipeGray, 20)
  flange(pb, [R_IN + 1.2, 2.1, 1.8], 'x', 0.48, M.pipeGray, 0.08)
  pb.box(1.8, 0.6, 1.8, R_IN + 4.5, 0, 1.8, M.concreteDark)
  pb.box(1.4, 0.55, 1.4, R_IN + 3.2, 0, -2.2, M.concreteDark)   // 排泥井
  // 撇渣斗（浮渣斗，靠池壁 +Z 侧，primary 更明显）
  const sa = Math.PI * 0.5 + 0.15
  // 敞口浮渣斗：上宽下窄四面板与底板，避免实心盒盖住收渣入口。
  const hopper = new THREE.BufferGeometry()
  hopper.setAttribute('position', new THREE.Float32BufferAttribute([
    -0.7, 0.4, -0.5, 0.7, 0.4, -0.5, 0.7, 0.4, 0.5, -0.7, 0.4, 0.5,
    -0.25, -0.4, -0.18, 0.25, -0.4, -0.18, 0.25, -0.4, 0.18, -0.25, -0.4, 0.18,
  ], 3))
  hopper.setIndex([0, 4, 5, 0, 5, 1, 1, 5, 6, 1, 6, 2, 2, 6, 7, 2, 7, 3, 3, 7, 4, 3, 4, 0, 4, 7, 6, 4, 6, 5])
  hopper.computeVertexNormals()
  const hx = Math.cos(sa) * (R_BAFFLE - 0.7), hz = Math.sin(sa) * (R_BAFFLE - 0.7)
  pb.add(hopper, weirMat, hx, WL - 0.05, hz, 0, -sa, 0)
  if (detail) for (const dz of [-0.5, 0.5]) {
    // 斗口折边随浮渣斗朝向布置，沿周边收渣位置固定。
    const edge = new THREE.BoxGeometry(1.44, 0.035, 0.045)
    edge.translate(0, 0, dz); edge.rotateY(-sa)
    pb.add(edge, stainless, hx, WL + 0.37, hz)
  }
  pipe(pb, [Math.cos(sa) * (R_BAFFLE - 0.7), WL - 0.5, Math.sin(sa) * (R_BAFFLE - 0.7)], [Math.cos(sa) * (R_IN + 1), 0.5, Math.sin(sa) * (R_IN + 1)], 0.15, M.pipeBrown, 10)

  // ── 池顶外侧检修平台 + 爬梯（+Z 操作面） ──
  const px = 4.5, pz = R_IN + WALL_T + 0.9
  pb.box(3.0, 0.1, 1.5, px, WALL_H, pz, M.grating)
  for (const sx of [-1, 1]) for (const sz of [-1, 1]) pb.cyl(0.06, WALL_H, px + sx * 1.4, WALL_H / 2, pz + sz * 0.65, M.steel, 8)
  railLine(pb, px - 1.5, pz + 0.75, px + 1.5, pz + 0.75, WALL_H + 0.1, { step: 1.5 })
  railLine(pb, px + 1.5, pz - 0.75, px + 1.5, pz + 0.75, WALL_H + 0.1, { step: 1.5 })
  stairs(pb, px - 1.5 - 0.25 * Math.ceil(WALL_H / 0.2), pz, WALL_H, 1.0, M.grating, { dir: 1, axis: 'x' })
  // 现场配电/控制柜（地面，+Z）
  const lampsFixed = controlBox(pb, group, -3.5, 0.01, R_IN + WALL_T + 1.2, 0, { w: 0.9, h: 1.6, d: 0.45, legs: false })
  void lampsFixed

  // 静态部分合并
  pb.build(group)

  // ── 水面（中心区与出水槽） ──
  const wMat = variant === 'primary' ? waterMat(C.influent, 0.92, 'rgba(240,235,215,0.2)') : waterMat(C.clarified, 0.84)
  wMat.map.repeat.set(10, 10)
  const water = new THREE.Mesh(new THREE.RingGeometry(R_FEED + 0.03, R_LAUNDER_IN - 0.02, 128, 1), wMat)
  water.rotation.x = -Math.PI / 2; water.position.y = WL; water.renderOrder = 2; water.receiveShadow = true; group.add(water)
  const feedW = new THREE.Mesh(new THREE.CircleGeometry(R_FEED, 48), variant === 'primary' ? waterMat(C.influentDeep, 0.92) : waterMat(C.bioDeep, 0.9))
  feedW.material.map.repeat.set(2, 2)
  feedW.rotation.x = -Math.PI / 2; feedW.position.y = WL + 0.02; group.add(feedW)
  const lMat = waterMat(C.effluent, 0.78); lMat.map.repeat.set(60, 1)
  const launder = new THREE.Mesh(new THREE.RingGeometry(R_LAUNDER_IN + 0.18, R_IN, 96, 1), lMat)
  launder.rotation.x = -Math.PI / 2; launder.position.y = WL - 0.45; group.add(launder)
  const scumMat = waterMat(C.foam, 0.62, 'rgba(255,255,255,0.55)')
  scumMat.map.repeat.set(28, 1)
  const scum = new THREE.Mesh(new THREE.RingGeometry(R_BAFFLE - 1.15, R_BAFFLE - 0.06, 80), scumMat)
  scum.rotation.x = -Math.PI / 2; scum.position.y = WL + 0.03; scum.renderOrder = 3; group.add(scum)

  // ── 旋转工作桥 ──
  const bridge = new THREE.Group(); bridge.name = variant === 'secondary' ? '周边传动刮吸泥机' : '周边传动刮泥机'
  const bp = new PartBuilder()
  const full = variant === 'secondary'
  const x0 = full ? -(R_IN + 0.2) : 0.6, x1 = R_IN + 0.2, L = x1 - x0, cxB = (x0 + x1) / 2
  const BW = 1.3, TH = 1.15
  // 桥面主梁 + 花纹走道板
  for (const sz of [-1, 1]) {
    bp.boxC(L, 0.28, 0.14, cxB, DECK_Y - 0.14, sz * BW / 2, paint)      // 下弦/主梁
    bp.boxC(L, 0.1, 0.1, cxB, DECK_Y + TH, sz * BW / 2, paint)          // 上弦
    const n = Math.round(L / 1.6)
    for (let i = 0; i <= n; i++) {
      const x = x0 + L * i / n
      bp.boxC(0.08, TH, 0.08, x, DECK_Y + TH / 2, sz * BW / 2, paint)
      if (i < n) { const xa = x, xb = x0 + L * (i + 1) / n, len = Math.hypot(xb - xa, TH), ang = Math.atan2(TH, xb - xa) * (i % 2 ? 1 : -1); bp.add(new THREE.BoxGeometry(len, 0.06, 0.06), paint, (xa + xb) / 2, DECK_Y + TH / 2, sz * BW / 2, 0, 0, ang) }
    }
  }
  // 桁架桥腹板、连接节点盖板与端部检修踏步，均并入桥架涂装材质。
  if (detail) for (const s of [-1, 1]) {
    for (let i = 0; i < Math.round(L / 2.4); i++) {
      const xa = x0 + i * 2.4, xb = Math.min(x1, xa + 2.4), xm = (xa + xb) / 2
      if (xb <= xa) continue
      const len = Math.hypot(xb - xa, TH * 0.82), a = Math.atan2(TH * 0.82, xb - xa)
      bp.add(new THREE.BoxGeometry(len, 0.055, 0.055), paint, xm, DECK_Y + TH * 0.56, s * BW / 2, 0, 0, a)
      bp.add(new THREE.BoxGeometry(len, 0.055, 0.055), paint, xm, DECK_Y + TH * 0.56, s * BW / 2, 0, 0, -a)
      bp.boxC(0.16, 0.2, 0.18, xa, DECK_Y + 0.12, s * BW / 2, M.steel)
    }
  }
  if (detail) {
    bp.boxC(0.9, 0.08, BW - 0.2, x0 + 0.8, DECK_Y + 0.08, 0, M.grating)
    bp.boxC(0.9, 0.08, BW - 0.2, x1 - 1.1, DECK_Y + 0.08, 0, M.grating)
  }
  railLine(bp, x0 + 0.35, BW / 2 + 0.16, x1 - 0.7, BW / 2 + 0.16, DECK_Y + 0.05, { h: 1.05, mat: M.railing, step: 1.85 })
  railLine(bp, x0 + 0.35, -(BW / 2 + 0.16), x1 - 0.7, -(BW / 2 + 0.16), DECK_Y + 0.05, { h: 1.05, mat: M.railing, step: 1.85 })
  const grateCanvas = document.createElement('canvas'); grateCanvas.width = grateCanvas.height = 64
  const gg = grateCanvas.getContext('2d')
  gg.fillStyle = '#2a3442'; gg.fillRect(0, 0, 64, 64)
  gg.fillStyle = '#d5dee8'; for (let x = 0; x < 64; x += 5) gg.fillRect(x, 0, 2, 64)
  gg.fillStyle = '#8ea0b4'; for (let y = 0; y < 64; y += 32) gg.fillRect(0, y, 64, 3)
  const grateTex = new THREE.CanvasTexture(grateCanvas)
  grateTex.wrapS = grateTex.wrapT = THREE.RepeatWrapping; grateTex.colorSpace = THREE.SRGBColorSpace
  grateTex.repeat.set(Math.max(2, L / 1.1), 2.2)
  const deckMat = new THREE.MeshStandardMaterial({ map: grateTex, roughness: 0.62, metalness: 0.42 })
  bp.boxC(L, 0.05, BW - 0.02, cxB, DECK_Y + 0.03, 0, deckMat)
  for (let i = 0; i < Math.round(L / 2); i++) bp.boxC(0.06, 0.06, BW, x0 + 1 + i * 2, DECK_Y - 0.2, 0, paint)   // 横梁
  // 中心旋转支座 + 集电环罩
  bp.cyl(1.05, 0.3, 0, DECK_Y - 0.05, 0, M.darkGray, 32)
  bp.cyl(0.55, 0.5, 0, DECK_Y + 0.35, 0, M.ivory, 24)
  bp.cyl(0.6, 0.06, 0, DECK_Y + 0.62, 0, M.darkGray, 24)
  // 周边驱动桥的中心从动回转轴承：螺栓圈与润滑接口。
  if (detail) {
    for (let i = 0; i < 16; i++) { const a = i * Math.PI / 8; bp.cyl(0.035, 0.09, Math.cos(a) * 0.88, DECK_Y + 0.13, Math.sin(a) * 0.88, stainless, 6) }
    bp.cyl(0.035, 0.16, 0.45, DECK_Y + 0.7, 0, stainless, 6)
  }
  // 驱动端梁（端部：减速电机+行走轮），全桥两端、半桥一端
  const wheels = []
  const ends = full ? [1, -1] : [1]
  for (const s of ends) {
    const ex = s * (R_IN + 0.2)
    bp.boxC(0.6, 0.35, 2.6, ex, WALL_H + 0.62, 0, paint)   // 端梁
    bp.boxC(0.5, 0.5, 0.5, ex, DECK_Y + 0.02, 0, paint)
    for (const sz of [-1, 1]) bp.boxC(0.12, 0.5, 0.12, ex, WALL_H + 0.95, sz * 0.6, paint)
    // 减速电机
    motor(bp, ex - s * 0.05, WALL_H + 1.05, 0.95, 0.18, 0.45, 'z', M.motorBlue)
    bp.boxC(0.4, 0.32, 0.36, ex - s * 0.05, WALL_H + 1.05, 0.55, M.darkGray)
    // 行走轮（实心胶轮）+ 钢叉
    for (const wz of [-0.9, 0.9]) {
      const w = new THREE.Mesh(new THREE.CylinderGeometry(0.32, 0.32, 0.2, 18), M.rubber.clone())
      w.rotation.z = Math.PI / 2; w.rotation.order = 'ZXY'
      w.position.set(ex, WALL_H + 0.4, wz); bridge.add(w); wheels.push(w)
      if (detail) for (const side of [-1, 1]) {
        bp.cyl(0.16, 0.035, ex + side * 0.115, WALL_H + 0.4, wz, stainless, 12, 0, 0, Math.PI / 2)
        bp.cyl(0.06, 0.045, ex + side * 0.14, WALL_H + 0.4, wz, M.steel, 6, 0, 0, Math.PI / 2)
      }
      bp.boxC(0.08, 0.62, 0.08, ex, WALL_H + 0.62, wz - 0.2, M.steel)
      bp.boxC(0.08, 0.62, 0.08, ex, WALL_H + 0.62, wz + 0.2, M.steel)
      bp.add(new THREE.CylinderGeometry(0.08, 0.08, 0.46, 10), M.steel, ex, WALL_H + 0.4, wz, Math.PI / 2, 0, 0)
    }
    // 出水堰清洗刷臂
    pipe(bp, [ex, WALL_H + 0.5, -1.2], [s * (R_LAUNDER_IN - 0.2), WL - 0.1, -1.4], 0.03, M.steel, 6)
    bp.boxC(0.15, 0.5, 0.25, s * (R_LAUNDER_IN - 0.15), WL - 0.2, -1.4, M.black)
  }
  // 桥上控制箱+三色灯（随桥旋转）
  const lamps = controlBox(bp, bridge, 4.2, DECK_Y + 0.03, -0.25, Math.PI, { w: 0.5, h: 0.7, d: 0.25, legs: false })

  if (full) {
    // 二沉：集泥槽 + 吸泥管阵列 + 虹吸管 + 调节阀
    for (const s of [1, -1]) {
      const xa = s * 3.2, xb = s * (R_LAUNDER_IN - 1.2)
      bp.boxC(Math.abs(xb - xa), 0.55, 0.55, (xa + xb) / 2, WL - 0.05, 0.95 * s, stainless)  // 集泥槽（半淹没）
      const n = 13
      for (let i = 0; i < n; i++) {
        const x = xa + (xb - xa) * i / (n - 1), z = 0.95 * s + (i % 2 ? 0.0 : 0.0)
        pipe(bp, [x, WL + 0.25, z], [x, 1.05, z], 0.08, M.steel, 8)                      // 吸泥立管
        bp.add(new THREE.CylinderGeometry(0.08, 0.2, 0.25, 12), M.steel, x, 1.0, z)          // 喇叭吸口
        bp.boxC(0.7, 0.3, 0.04, x, 1.05, z + 0.25, M.steel, 0, s * 0.6, 0)                  // 集泥板（八字）
        pipeRun(bp, [[x, WL + 0.25, z], [x, WL + 0.55, z], [x, WL + 0.55, z - 0.3 * s]], 0.05, M.steel, 6)
        bp.add(new THREE.TorusGeometry(0.09, 0.015, 5, 12), M.red, x, WL + 0.72, z - 0.15 * s, Math.PI / 2, 0, 0)   // 调节阀手轮
        bp.cyl(0.015, 0.15, x, WL + 0.63, z - 0.15 * s, M.steel, 6)
      }
      // 吸泥管吊架（桁架下垂）
      for (let i = 0; i < 6; i++) {
        const x = xa + (xb - xa) * (i + 0.5) / 6
        bp.boxC(0.06, DECK_Y - 1.1, 0.06, x, (DECK_Y + 1.1) / 2, 0.6 * s, paint)
        bp.boxC(0.06, DECK_Y - 1.1, 0.06, x, (DECK_Y + 1.1) / 2, 1.3 * s, paint)
      }
      bp.boxC(Math.abs(xb - xa), 0.08, 0.8, (xa + xb) / 2, 1.15, 0.95 * s, paint)
      // 虹吸管：集泥槽 → 中心泥缸
      pipeRun(bp, [[xa, WL, 0.95 * s], [xa, DECK_Y + 0.5, 0.95 * s], [s * 1.2, DECK_Y + 0.5, 0.95 * s], [s * 1.2, WL - 0.5, 0.6 * s]], 0.14, M.steel, 12)
      bp.boxC(0.3, 0.3, 0.3, s * 1.6, DECK_Y + 0.75, 0.95 * s, M.darkGray)   // 真空泵/射流器
    }
    // 中心泥缸
    ringWall(bp, 1.15, 1.25, WL - 0.6, WL + 0.15, stainless, { seg: 32 })
  } else {
    // 初沉：对数螺旋刮板（水下）+ 刮臂吊架 + 撇渣板
    const n = 10
    for (let i = 0; i < n; i++) {
      const r = 3.5 * Math.pow((R_IN - 1) / 3.5, i / (n - 1)), x = r
      bp.boxC(0.07, DECK_Y - 0.9, 0.07, x, (DECK_Y + 0.9) / 2, 0.5, paint)
      bp.boxC(0.07, DECK_Y - 0.9, 0.07, x, (DECK_Y + 0.9) / 2, -0.5, paint)
      const a = Math.log(r / 3.5) * 0.24
      bp.add(new THREE.BoxGeometry(1.6, 0.45, 0.04), stainless, x, 1.0, Math.sin(a) * r * 0.15, 0, 0.55 - a, 0)
    }
    bp.boxC(R_IN - 3.5, 0.12, 1.1, (R_IN + 3.5) / 2, 1.3, 0, paint)
    // 撇渣板：桥前方贴水面斜置，伸向撇渣斗
    const pts = []; for (let i = 0; i <= 8; i++) { const r = R_FEED + 0.4 + (R_BAFFLE - R_FEED - 0.8) * i / 8; pts.push([r, WL + 0.05, -1.2 - i * 0.35]) }
    for (let i = 0; i < pts.length - 1; i++) { const a = pts[i], b = pts[i + 1], len = Math.hypot(b[0] - a[0], b[2] - a[2]), ry = Math.atan2(-(b[2] - a[2]), b[0] - a[0]); bp.add(new THREE.BoxGeometry(len, 0.4, 0.03), stainless, (a[0] + b[0]) / 2, WL + 0.05, (a[2] + b[2]) / 2, 0, ry, 0) }
    for (let i = 0; i <= 8; i += 2) pipe(bp, [pts[i][0], DECK_Y - 0.1, -0.6], [pts[i][0], WL + 0.2, pts[i][2]], 0.03, M.steel, 6)
    // 撇渣耙（端部）
    bp.boxC(0.8, 0.5, 0.05, R_BAFFLE - 0.5, WL + 0.15, -2.4, M.steel, 0, 0.3, 0)
  }
  // 全桥/半桥共用水面旋转浮渣撇渣管、吊撑与末端刮唇。
  if (detail) {
  const scumPts = []
  for (let i = 0; i <= 12; i++) {
    const r = R_FEED + 0.5 + (R_BAFFLE - R_FEED - 1) * i / 12
    scumPts.push([r, WL + 0.1, -0.9 - i * 0.1])
    if (i % 3 === 0) pipe(bp, [r, DECK_Y - 0.16, -0.55], scumPts[i], 0.035, M.steel, 8)
  }
  pipeRun(bp, scumPts, 0.085, stainless, 12)
  bp.boxC(0.9, 0.22, 0.045, R_BAFFLE - 0.55, WL - 0.02, -2.1, M.black, 0, 0.2)
  }
  bp.build(bridge)
  group.add(bridge)
  const mlist = []; bridge.traverse(o => { if (o.isMesh) mlist.push(o) })

  // ── 铭牌 ──
  plate(group, variant === 'secondary' ? '二沉池 · 周边传动刮吸泥机' : '初沉池 · 周边传动刮泥机', 0, 1.9, R_IN + WALL_T + 0.12, 5.2, 0.75, 0, { bg: C.labelBg })

  // ── 元数据 / 交互 ──
  group.userData.size = meta.size
  group.userData.variant = variant
  group.userData.labelAnchor = new THREE.Vector3(0, 6.5, 0)
  group.userData.equip = [{ key: variant === 'secondary' ? 'suction-scraper-1' : 'scraper-1', category: variant === 'secondary' ? '吸泥机' : '刮泥机', object: bridge }]
  let cur = opts.status || 'run'
  const setStatus = (st) => { cur = st; applyLamps(lamps, st) }
  setStatus(cur)
  group.userData.setStatus = setStatus
  let ang = 0, stormK = 0
  group.userData.animate = (t, dt, status, stormIntensity = 0) => {
    const st = status || cur
    if (st !== cur) setStatus(st)
    const run = st === 'run'
    const storm = Math.max(0, Math.min(1, Number(stormIntensity) || 0))
    const damp = dt > 0 ? 1 - Math.exp(-2.4 * Math.min(dt, 0.1)) : 1
    stormK += (storm - stormK) * damp
    if (run) {
      const w = 0.045            // rad/s（示意加速：真实约 40~70 min/圈）
      ang += w * dt
      bridge.rotation.y = ang
      for (const wh of wheels) wh.rotation.x -= w * (R_IN + 0.2) / 0.32 * dt
    }
    const rise = stormK * 0.16, slosh = Math.sin(t * (1.3 + stormK * 2)) * 0.012 * stormK
    water.position.y = WL + rise * 0.85 + slosh
    feedW.position.y = WL + 0.02 + rise * 0.7 + slosh * 0.6
    launder.position.y = WL - 0.45 + rise * 1.25
    scum.position.y = WL + 0.03 + rise + slosh
    const flow = (run ? 1 : 0.2) * (1 + stormK * 1.9)
    wMat.map.offset.x = (t * (0.004 + stormK * 0.008)) % 1; wMat.map.offset.y = (t * 0.006 * flow) % 1
    lMat.map.offset.x = (-t * 0.02 * flow) % 1
    scumMat.map.offset.x = (t * 0.028 * flow) % 1
    feedW.material.map.offset.y = (t * (0.03 + stormK * 0.04)) % 1
    scumMat.opacity = 0.38 + 0.28 * Math.min(1, flow / 2)
    // 故障闪烁：红灯
    if (st === 'fault' && lamps.red) lamps.red.material.emissiveIntensity = 0.6 + 0.6 * Math.abs(Math.sin(t * 5))
  }
  return group
}
