// 缓冲池（调节池）：矩形钢砼池 + 潜水推流/搅拌器（导杆+提升架）+ 潜污提升泵（耦合导轨）+ 阀门井 + 电动葫芦起吊梁
import * as THREE from 'three'
import { M, lampMat, statusColor } from '../core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../core/builder.js'
import { signalTower, applyLamps } from '../core/common.js'
import { C, P } from '../core/palette.js'

export const meta = {
  type: 'buffer_tank',
  name: '缓冲池',
  refs: [
    '调节池/中间提升泵房：潜污泵（耦合导轨安装）+ 单轨电动葫芦，3用1备 https://ojs.as-pub.com/index.php/HJFZ/article/download/14167/9774',
    '贮泥池/调节池潜水搅拌器（导杆式安装、提升支架） http://www.ynsygc.cn/storage/files/2023.03%E6%A5%9A%E9%9B%84%E7%A6%84%E4%B8%B0%E6%B1%A1%E6%B0%B4%E5%8E%82%E6%8A%80%E6%9C%AF%E8%A6%81%E6%B1%82%EF%BC%88%E5%B7%A5%E8%89%BA%E8%AE%BE%E5%A4%87%E8%87%AA%E6%8E%A7%E4%BB%AA%E8%A1%A8%EF%BC%89.pdf',
    '潜水搅拌机 QJB 导杆+手动/电动起吊架外观（厂家样本）',
  ],
  size: { w: 21, d: 13, h: 6.2 },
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


const X0 = -10, X1 = 8, ZW = 6, H = 4.5, WL = 3.7, T = 0.35
const XP = 5.0          // 泵坑盖板起点

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder()
  const C = M.concrete, CD = M.concreteDark

  // ── 池体 ──
  pb.box(X1 - X0 + 2 * T + 0.4, 0.25, 2 * ZW + 2 * T + 0.4, (X0 + X1) / 2, -0.1, 0, CD)
  pb.box(X1 - X0 + 2 * T, H, T, (X0 + X1) / 2, 0, -ZW - T / 2, C); pb.box(X1 - X0 + 2 * T, H, T, (X0 + X1) / 2, 0, ZW + T / 2, C)
  pb.box(T, H, 2 * ZW, X0 - T / 2, 0, 0, C); pb.box(T, H, 2 * ZW, X1 + T / 2, 0, 0, C)
  for (const z of [-ZW - T / 2, ZW + T / 2]) pb.boxC(X1 - X0 + 2 * T + 0.1, 0.12, T + 0.1, (X0 + X1) / 2, H + 0.06, z, CD)
  for (const x of [X0 - T / 2, X1 + T / 2]) pb.boxC(T + 0.1, 0.12, 2 * ZW + 0.1, x, H + 0.06, 0, CD)
  for (let x = X0 + 2; x < X1; x += 3) for (const z of [-ZW - T - 0.005, ZW + T + 0.005]) pb.boxC(0.04, H - 0.3, 0.02, x, H / 2, z, CD)
  // 池底与泥层（透过水面隐约可见）
  pb.box(X1 - X0, 0.4, 2 * ZW, (X0 + X1) / 2, 0, 0, M.sludge)
  // 泵坑上方盖板（带检修孔）
  pb.box(X1 - XP, 0.25, 2 * ZW, (XP + X1) / 2, H - 0.25, 0, CD)
  pb.boxC(0.3, 0.6, 2 * ZW, XP + 0.15, H - 0.55, 0, C)   // 盖板梁
  // 进水管（-X）+ 进水井
  pipeRun(pb, [[X0 - 2.8, 0.5, -3.5], [X0 - 1.0, 0.5, -3.5], [X0 - 1.0, 2.6, -3.5], [X0 - T, 2.6, -3.5]], 0.35, M.pipeGray, 18)
  pb.box(1.6, 0.6, 1.6, X0 - 2.8, 0, -3.5, CD)
  valve(pb, [X0 - 1.0, 1.6, -3.5], 'y', 0.35, M.pipeBlue, M.motorBlue)
  // 溢流口
  pb.boxC(0.02, 0.5, 1.2, X0 + 0.02, WL + 0.3, 3.5, M.black)

  // ── 潜污泵 ×3（耦合导轨 + 出水立管 + 止回阀 + 闸阀 + 出水总管） ──
  const pumpZ = [-3.6, 0, 3.6], PXp = 6.5
  const pumpMat = std(P.blue, 0.45, 0.35)
  pumpZ.forEach((z) => {
    // 泵体（水下）
    pb.cyl(0.42, 1.1, PXp, 0.95, z, pumpMat, 20); pb.cyl(0.5, 0.25, PXp, 1.6, z, pumpMat, 20)
    pb.add(new THREE.CylinderGeometry(0.55, 0.65, 0.45, 20), M.darkGray, PXp, 0.4, z)
    pb.cyl(0.12, 0.08, PXp, 1.78, z, M.steel, 10)
    // 自耦底座 + 导轨（双管）
    pb.box(0.6, 0.3, 0.8, PXp + 0.8, 0.2, z, M.darkGray)
    for (const dz of [-0.2, 0.2]) pb.cyl(0.03, H - 0.4, PXp + 0.55, (H - 0.4) / 2 + 0.2, z + dz, M.steel, 8)
    // 出水立管 → 盖板上弯头 → 阀门 → 总管
    pipeRun(pb, [[PXp + 0.8, 0.5, z], [PXp + 0.8, H + 0.55, z], [X1 + 0.1, H + 0.55, z]], 0.16, M.pipeGray, 14)
    valve(pb, [PXp + 1.3, H + 0.55, z], 'x', 0.16, M.steel, M.darkGray, { act: 'wheel' })          // 止回阀（以手轮示意）
    valve(pb, [PXp + 1.9, H + 0.55, z], 'x', 0.16, M.pipeBlue, M.motorBlue)                          // 电动闸阀
    // 起吊链（检修孔内）
    pipe(pb, [PXp, 1.8, z], [PXp, H + 3.0, z], 0.012, M.steel, 4)
    // 检修孔框（盖板上）
    pb.boxC(1.5, 0.08, 1.6, PXp + 0.2, H + 0.04, z, M.steel)
    pb.boxC(1.3, 0.04, 1.4, PXp + 0.2, H + 0.1, z, M.grating)
  })
  // 出水总管（沿 z，穿出池外）
  pipeRun(pb, [[X1 + 0.1, H + 0.55, -ZW - 1.2], [X1 + 0.1, H + 0.55, ZW + 0.2]], 0.28, M.pipeGray, 18)
  pipeRun(pb, [[X1 + 0.1, H + 0.55, -ZW - 1.2], [X1 + 0.1, 0.5, -ZW - 1.2], [X1 + 2.3, 0.5, -ZW - 1.2]], 0.28, M.pipeGray, 18)
  for (const z of pumpZ) flange(pb, [X1 + 0.1, H + 0.55, z], 'x', 0.22, M.steel, 0.06)
  for (const z of [-ZW + 0.5, 0, ZW - 0.5]) pb.boxC(0.3, H + 0.3, 0.3, X1 + 0.5, (H + 0.3) / 2, z, M.steel)   // 管道支架
  // 电磁流量计
  pb.cyl(0.42, 0.5, X1 + 1.2, 0.5, -ZW - 1.2, M.steel, 20, 0, 0, Math.PI / 2); pb.boxC(0.3, 0.3, 0.2, X1 + 1.2, 1.05, -ZW - 1.2, M.ivory)

  // ── 起吊龙门梁 + 电动葫芦（沿 z） ──
  for (const z of [-ZW + 0.3, ZW - 0.3]) { pb.box(0.25, 3.0, 0.25, PXp, H, z, M.steel); pb.box(0.25, 3.0, 0.25, PXp + 0.2, H, z, M.steel) }
  pb.boxC(0.3, 0.4, 2 * ZW, PXp + 0.1, H + 3.1, 0, M.yellow)
  pb.boxC(0.12, 0.05, 2 * ZW, PXp + 0.1, H + 2.88, 0, M.yellow)

  // ── 潜水搅拌器导杆与起吊架（静态） ──
  const mixers = [[-6.5, -3.2, 0.45], [-2.0, 3.2, -0.45 + Math.PI]]   // x, z, yaw（推流方向）
  for (const [mx, mz] of mixers) {
    const wz = Math.sign(mz) * ZW
    pb.boxC(0.12, H + 0.3, 0.12, mx, (H + 0.3) / 2 + 0.1, wz - Math.sign(mz) * 0.25, M.steel)      // 导杆
    pb.boxC(0.6, 0.2, 0.6, mx, H + 0.1, wz + Math.sign(mz) * 0.1, M.steel)                         // 底座
    pb.cyl(0.07, 2.0, mx, H + 1.1, wz + Math.sign(mz) * 0.1, M.steel, 10)                            // 起吊架立柱
    pb.boxC(0.08, 0.08, 1.0, mx, H + 2.05, wz - Math.sign(mz) * 0.35, M.steel)                       // 吊臂
    pb.boxC(0.18, 0.25, 0.25, mx, H + 1.0, wz + Math.sign(mz) * 0.25, M.darkGray)                   // 手动绞车
    pipe(pb, [mx, H + 2.0, wz - Math.sign(mz) * 0.8], [mx, 3.0, wz - Math.sign(mz) * 0.6], 0.01, M.steel, 4)
  }

  // ── 走道、栏杆、楼梯 ──
  for (const s of [-1, 1]) { pb.box(X1 - X0 + 1.2, 0.06, 1.0, (X0 + X1) / 2, H, s * (ZW + T + 0.5), M.grating); for (let x = X0; x <= X1; x += 2.5) pb.boxC(0.12, 0.3, 0.9, x, H - 0.15, s * (ZW + T + 0.45), M.steel) }
  railLine(pb, X0 - T, ZW + T + 1.0, X1 + T, ZW + T + 1.0, H, {}); railLine(pb, X0 - T, -ZW - T - 1.0, X1 + T, -ZW - T - 1.0, H, {})
  railLine(pb, X0, ZW, XP, ZW, H, { toe: false }); railLine(pb, X0, -ZW, XP, -ZW, H, { toe: false })
  railLine(pb, X0, -ZW, X0, ZW, H, { toe: false }); railLine(pb, XP, -ZW, XP, ZW, H, {})
  const run = stairs(pb, -6, ZW + T + 1.6, H, 1.0, M.grating, { dir: 1, axis: 'x' })
  pb.box(1.2, 0.06, 1.2, -6 + run + 0.6, H, ZW + T + 1.5, M.grating)
  // 超声波液位计（悬臂）
  pb.boxC(1.4, 0.08, 0.08, X0 + 0.9, H + 0.6, -1.0, M.steel); pb.cyl(0.04, 0.6, X0 + 0.2, H + 0.3, -1.0, M.steel, 8)
  pb.cyl(0.09, 0.25, X0 + 1.5, H + 0.42, -1.0, M.ivory, 16); pb.boxC(0.22, 0.28, 0.12, X0 + 0.2, H + 0.95, -1.0, M.ivory)
  // 控制箱（+Z 走道端）
  const lamps = controlBox(pb, group, X1 - 1.0, H + 0.03, ZW + T + 0.55, 0, { w: 0.8, h: 1.3, d: 0.35, legs: false })
  pb.build(group)

  // ── 水面 ──
  const wMat = waterMat(C.influent, 0.7, 'rgba(255,250,225,0.24)'); wMat.map.repeat.set(4, 3)
  const water = new THREE.Mesh(new THREE.PlaneGeometry(XP - X0, 2 * ZW), wMat); water.rotation.x = -Math.PI / 2; water.position.set((X0 + XP) / 2, WL, 0); water.renderOrder = 2; group.add(water)
  const wMat2 = waterMat(C.influentDeep, 0.95); wMat2.map.repeat.set(1, 3)
  const water2 = new THREE.Mesh(new THREE.PlaneGeometry(X1 - XP, 2 * ZW), wMat2); water2.rotation.x = -Math.PI / 2; water2.position.set((XP + X1) / 2, WL, 0); group.add(water2)

  // ── 运动件：潜水搅拌器（电机+导流罩+三叶螺旋桨） ──
  const equip = [], props = []
  mixers.forEach(([mx, mz, yaw], i) => {
    const g = new THREE.Group(); g.name = `${i + 1}#潜水搅拌器`
    const p = new PartBuilder()
    p.cyl(0.26, 0.85, 0, 0, 0, M.motorBlue, 20, 0, 0, Math.PI / 2)
    p.add(new THREE.SphereGeometry(0.26, 16, 8, 0, Math.PI), M.motorBlue, -0.42, 0, 0, 0, -Math.PI / 2, 0)
    p.boxC(0.3, 0.3, 0.3, 0.1, 0.25, 0, M.motorBlue)   // 导杆滑座
    p.add(new THREE.CylinderGeometry(0.08, 0.15, 0.25, 12), M.steel, 0.5, 0, 0, 0, 0, Math.PI / 2)
    p.build(g)
    const prop = new THREE.Group(); const pp = new PartBuilder()
    pp.add(new THREE.SphereGeometry(0.12, 12, 8), M.steel, 0, 0, 0)
    for (let k = 0; k < 3; k++) { const a = k * 2 * Math.PI / 3; pp.add(new THREE.BoxGeometry(0.06, 0.55, 0.22), M.steel, 0, Math.cos(a) * 0.32, Math.sin(a) * 0.32, a, 0, 0.35) }
    pp.build(prop); prop.position.set(0.68, 0, 0); g.add(prop); props.push(prop)
    g.position.set(mx, 2.75, mz - Math.sign(mz) * 0.6); g.rotation.y = yaw; group.add(g)
    equip.push({ key: `mixer-${i + 1}`, category: '搅拌器', object: g })
  })
  // 潜污泵（可点击：用起吊链所在泵体位置的包围盒代理）
  pumpZ.forEach((z, i) => {
    const proxy = new THREE.Mesh(new THREE.BoxGeometry(1.4, 1.9, 1.3), new THREE.MeshBasicMaterial({ visible: false }))
    proxy.position.set(PXp + 0.3, 1.0, z); proxy.name = `${i + 1}#提升泵`; group.add(proxy)
    equip.push({ key: `pump-${i + 1}`, category: '水泵', object: proxy })
  })
  // 电动葫芦（小车可往复）
  const hoist = new THREE.Group(); hoist.name = '电动葫芦'
  const hp = new PartBuilder()
  hp.boxC(0.5, 0.3, 0.6, 0, 0, 0, M.yellow); hp.cyl(0.18, 0.6, 0, -0.3, 0, M.darkGray, 16, Math.PI / 2, 0, 0); hp.boxC(0.3, 0.3, 0.3, 0, -0.65, 0.2, M.darkGray)
  pipe(hp, [0, -0.6, 0], [0, -1.6, 0], 0.012, M.steel, 4); hp.boxC(0.12, 0.15, 0.06, 0, -1.68, 0, M.red)
  hp.build(hoist); hoist.position.set(PXp + 0.1, H + 2.72, 0); group.add(hoist)

  plate(group, '缓冲池', 1.5, 2.6, ZW + T + 0.02, 2.6, 0.8, 0)

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(-1, 7.5, 0)
  group.userData.equip = equip
  let cur = opts.status || 'run'
  const setStatus = (st) => { cur = st; applyLamps(lamps, st) }
  setStatus(cur); group.userData.setStatus = setStatus
  group.userData.animate = (t, dt, status) => {
    const st = status || cur; if (st !== cur) setStatus(st)
    const run = st === 'run'
    if (run) {
      for (const p of props) p.rotation.x += 9 * dt
      wMat.map.offset.x = (t * 0.03) % 1; wMat.map.offset.y = (Math.sin(t * 0.2) * 0.05)
      wMat2.map.offset.y = (t * 0.05) % 1
      hoist.position.z = Math.sin(t * 0.15) * 3.6
    }
    if (st === 'fault' && lamps.red) lamps.red.material.emissiveIntensity = 0.6 + 0.6 * Math.abs(Math.sin(t * 5))
  }
  return group
}
