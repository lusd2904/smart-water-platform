// 模型内部公用小工具（T14 后补的 6 个模型共用）。
// 文件名以 _ 开头，不是工艺类型，world.js 只按工艺类型找模型文件，不会把它当成模型加载；core/ 保持不动。
import * as THREE from 'three'
import { M } from '../core/materials.js'
import { PartBuilder, textTexture } from '../core/builder.js'
import { applyLamps } from '../core/common.js'
import { C, P } from '../core/palette.js'

export const std = (color, roughness = 0.55, metalness = 0.1, extra = {}) => new THREE.MeshStandardMaterial({ color, roughness, metalness, ...extra })

// 固定种子的伪随机数（保证每次构建一致）
export function rng(seed = 7) { let s = seed; return () => (s = (s * 9301 + 49297) % 233280) / 233280 }

// ───────── 管道 / 阀门 ─────────
const _UP = new THREE.Vector3(0, 1, 0), _q = new THREE.Quaternion(), _e = new THREE.Euler()
// 两点间圆管（seg=4 可当方形溜槽/型钢）
export function pipe(pb, a, b, r, mat, seg = 12) {
  const va = new THREE.Vector3(...a), vb = new THREE.Vector3(...b), d = vb.clone().sub(va), len = d.length()
  if (len < 1e-4) return
  _q.setFromUnitVectors(_UP, d.normalize()); _e.setFromQuaternion(_q)
  pb.add(new THREE.CylinderGeometry(r, r, len, seg), mat, (va.x + vb.x) / 2, (va.y + vb.y) / 2, (va.z + vb.z) / 2, _e.x, _e.y, _e.z)
}
// 折线管道（拐点加弯头球）
export function pipeRun(pb, pts, r, mat, seg = 12) {
  for (let i = 0; i < pts.length - 1; i++) pipe(pb, pts[i], pts[i + 1], r, mat, seg)
  for (let i = 1; i < pts.length - 1; i++) pb.add(new THREE.SphereGeometry(r * 1.02, seg, 8), mat, ...pts[i])
}
// 法兰（沿 axis 方向的薄圆盘）
export function flange(pb, p, axis, r, mat = M.steel, t = 0.04) {
  const rx = axis === 'z' ? Math.PI / 2 : 0, rz = axis === 'x' ? Math.PI / 2 : 0
  pb.add(new THREE.CylinderGeometry(r, r, t, 16), mat, p[0], p[1], p[2], rx, 0, rz)
}
// 阀门：阀体 + 两法兰 + 阀杆 + 执行器（box=电动头，wheel=手轮）
export function valve(pb, p, axis, r, bodyMat = M.steel, actMat = M.motorBlue, { act = 'box', up = 1 } = {}) {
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

// ───────── 栏杆 / 楼梯 / 走道 ─────────
// 直线栏杆：立柱 + 扶手 + 中横杆 + 踢脚板
export function railLine(pb, x1, z1, x2, z2, y, { h = 1.1, mat = M.railing, step = 1.5, toe = true } = {}) {
  const dx = x2 - x1, dz = z2 - z1, len = Math.hypot(dx, dz), ry = Math.atan2(-dz, dx)
  if (len < 1e-3) return
  const n = Math.max(1, Math.round(len / step))
  for (let i = 0; i <= n; i++) { const t = i / n; pb.cyl(0.024, h, x1 + dx * t, y + h / 2, z1 + dz * t, mat, 6) }
  const cx = (x1 + x2) / 2, cz = (z1 + z2) / 2
  pb.add(new THREE.CylinderGeometry(0.026, 0.026, len, 6), mat, cx, y + h, cz, 0, ry, Math.PI / 2)
  pb.add(new THREE.CylinderGeometry(0.018, 0.018, len, 6), mat, cx, y + h * 0.52, cz, 0, ry, Math.PI / 2)
  if (toe) pb.add(new THREE.BoxGeometry(len, 0.1, 0.012), mat, cx, y + 0.05, cz, 0, ry, 0)
}
// 圆周栏杆
export function railArc(pb, r, a0, a1, y, { h = 1.1, mat = M.railing, step = 1.6, cx = 0, cz = 0 } = {}) {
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
// 钢梯：(x,z) 为地面起步点，沿 axis 的 dir 方向爬升到高度 H，返回水平长度
export function stairs(pb, x, z, H, w = 0.9, { dir = 1, axis = 'x', mat = M.grating, rail = M.railing, y0 = 0 } = {}) {
  const n = Math.max(3, Math.ceil((H - y0) / 0.19)), rise = (H - y0) / n, tread = 0.26, run = n * tread
  const P = (s, y, o) => axis === 'x' ? [x + dir * s, y, z + o] : [x + o, y, z + dir * s]
  for (let i = 0; i < n; i++) {
    const [px, py, pz] = P((i + 0.5) * tread, y0 + (i + 1) * rise - 0.03, 0)
    pb.boxC(axis === 'x' ? tread : w, 0.04, axis === 'x' ? w : tread, px, py, pz, mat)
  }
  for (const o of [-w / 2, w / 2]) {
    pipe(pb, P(0, y0, o), P(run, H, o), 0.06, M.steel, 4)
    if (rail) {
      pipe(pb, P(0, y0 + 1.0, o), P(run, H + 1.0, o), 0.026, rail, 6)
      for (const s of [0, run / 2, run]) { const [a, b, c] = P(s, y0 + s / run * (H - y0), o); pb.cyl(0.024, 1.0, a, b + 0.5, c, rail, 6) }
    }
  }
  return run
}

// ───────── 状态灯 / 控制柜 ─────────
// 一排 4 个指示灯（绿/黄/红/蓝），配合 core/common.js 的 applyLamps 使用
export function lampSet(group, x, y, z, { axis = 'x', gap = 0.1, r = 0.04 } = {}) {
  const order = [['green', P.run], ['yellow', P.idle], ['red', P.fault], ['blue', P.maint]], lamps = {}
  order.forEach(([k, c], i) => {
    const m = new THREE.Mesh(new THREE.SphereGeometry(r, 12, 8), M.lampOff.clone())
    const o = (i - 1.5) * gap
    m.position.set(axis === 'x' ? x + o : x, y, axis === 'x' ? z : z + o)
    m.userData.lampColor = c; m.userData.noPick = true; group.add(m); lamps[k] = m
  })
  return lamps
}
// 现场控制柜（底座 + 柜体 + 顶帽 + 门缝 + 触摸屏 + 指示灯），face 为柜门朝向，返回 lamps
export function cabinet(pb, group, x, y, z, { w = 0.8, h = 1.8, d = 0.45, face = '+z', mat = M.ivory, screen = true } = {}) {
  const fx = face === '+x' ? 1 : face === '-x' ? -1 : 0, fz = face === '+z' ? 1 : face === '-z' ? -1 : 0
  const alongX = fz !== 0, W = alongX ? w : d, D = alongX ? d : w
  pb.box(W + 0.04, 0.1, D + 0.04, x, y, z, M.darkGray)
  pb.box(W, h, D, x, y + 0.1, z, mat)
  pb.box(W + 0.06, 0.06, D + 0.06, x, y + 0.1 + h, z, M.midGray)
  const fo = (alongX ? D : W) / 2 + 0.008, cx = x + fx * fo, cz = z + fz * fo
  const L = (o) => alongX ? [cx + o, cz] : [cx, cz + o]            // 柜面横向偏移
  const thin = (a, b) => alongX ? [a, b, 0.012] : [0.012, b, a]
  { const [px, pz] = L(0); pb.boxC(...thin(0.012, h * 0.86), px, y + 0.1 + h / 2, pz, M.darkGray) }       // 门缝
  if (screen) { const [px, pz] = L(-w * 0.22); pb.boxC(...thin(w * 0.32, 0.22), px, y + 0.1 + h * 0.7, pz, M.screen) }
  { const [px, pz] = L(w * 0.08); pb.boxC(...thin(0.03, 0.14), px, y + 0.1 + h * 0.5, pz, M.metal) }       // 门把手
  const [lx, lz] = L(w * 0.24)
  return lampSet(group, lx + fx * 0.02, y + 0.1 + h * 0.82, lz + fz * 0.02, { axis: alongX ? 'x' : 'z', gap: 0.075, r: 0.03 })
}
// 状态驱动：setStatus 只在状态变化时更新指示灯
export function statusDriver(group, lamps, init = 'run', onSet) {
  let cur = null
  const set = (st) => { if (!st || st === cur) return; cur = st; applyLamps(lamps, st); onSet?.(st) }
  set(init); group.userData.setStatus = set
  return { get: () => cur, set }
}
// 故障时红灯闪烁
export function blinkRed(lamps, t) {
  const m = lamps?.red; if (m?.userData.on) m.material.emissiveIntensity = 0.4 + 0.9 * Math.abs(Math.sin(t * 5))
}

// ───────── 贴图 / 水面 / 铭牌 ─────────
function canvasTex(S, draw, { repeat = true } = {}) {
  const c = document.createElement('canvas'); c.width = c.height = S; const g = c.getContext('2d'); draw(g, S)
  const t = new THREE.CanvasTexture(c); if (repeat) t.wrapS = t.wrapT = THREE.RepeatWrapping
  t.colorSpace = THREE.SRGBColorSpace; t.anisotropy = 4; return t
}
// 水面材质（canvas 波纹贴图，可做 offset 流动）
export function waterMat(base = C.clarified, opacity = 0.85, hi = 'rgba(255,255,255,0.18)', rough = 0.2) {
  const map = canvasTex(256, (g, S) => {
    g.fillStyle = base; g.fillRect(0, 0, S, S)
    const rnd = rng(11), wrap = (fn) => { for (const ox of [-S, 0, S]) for (const oy of [-S, 0, S]) fn(ox, oy) }
    for (let i = 0; i < 140; i++) {
      const x = rnd() * S, y = rnd() * S, r = 6 + rnd() * 20, light = rnd() > 0.5
      g.fillStyle = light ? 'rgba(255,255,255,0.035)' : 'rgba(0,20,30,0.05)'
      wrap((ox, oy) => { g.beginPath(); g.arc(x + ox, y + oy, r, 0, Math.PI * 2); g.fill() })
    }
    g.strokeStyle = hi; g.lineWidth = 1.4
    for (let i = 0; i < 60; i++) {
      const x = rnd() * S, y = rnd() * S, l = 10 + rnd() * 26
      wrap((ox, oy) => { g.beginPath(); g.moveTo(x + ox, y + oy); g.quadraticCurveTo(x + ox + l / 2, y + oy - 3, x + ox + l, y + oy); g.stroke() })
    }
  })
  return new THREE.MeshStandardMaterial({ map, roughness: rough, metalness: 0.1, transparent: opacity < 1, opacity, depthWrite: opacity >= 1 })
}
export function waterPlane(group, mat, w, d, x, y, z) {
  const m = new THREE.Mesh(new THREE.PlaneGeometry(w, d), mat)
  m.rotation.x = -Math.PI / 2; m.position.set(x, y, z); m.receiveShadow = true; m.renderOrder = 2; m.userData.noPick = true
  group.add(m); return m
}
// 冲孔板贴图（膜格栅孔板链带）
export function perfTex({ base = C.metal, hole = C.graphite, seam = C.steelDark } = {}) {
  return canvasTex(128, (g, S) => {
    g.fillStyle = base; g.fillRect(0, 0, S, S)
    g.fillStyle = hole
    for (let i = 0; i < 8; i++) for (let j = 0; j < 8; j++) { g.beginPath(); g.arc(8 + i * 16 + (j % 2) * 8 - 4, 12 + j * 14, 3.4, 0, Math.PI * 2); g.fill() }
    g.fillStyle = seam; g.fillRect(0, 0, S, 4); g.fillRect(0, 0, 3, S)
  })
}
// 条纹贴图（滤布、百叶、波纹板等）
export function stripeTex(a = C.panel, b = C.metal, n = 8, vertical = false) {
  return canvasTex(128, (g, S) => {
    g.fillStyle = a; g.fillRect(0, 0, S, S); g.fillStyle = b
    for (let i = 0; i < n; i++) { const p = (i + 0.5) * S / n; if (vertical) g.fillRect(p - S / n / 4, 0, S / n / 2, S); else g.fillRect(0, p - S / n / 4, S, S / n / 2) }
  })
}
// 铭牌（蓝底白字），返回 mesh
export function plate(group, text, x, y, z, w = 2.4, h = 0.7, ry = 0, { color = C.labelText, bg = C.labelBg } = {}) {
  const pw = 512, ph = Math.max(64, Math.round(pw * h / w))
  const px = Math.round(Math.min(ph * 0.62, pw * 0.86 / Math.max(1, text.length)))
  const tex = textTexture(text, { w: pw, h: ph, color, bg, font: `bold ${px}px "PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif` })
  const m = new THREE.Mesh(new THREE.PlaneGeometry(w, h), new THREE.MeshStandardMaterial({ map: tex, roughness: 0.6 }))
  m.position.set(x, y, z); m.rotation.y = ry; m.userData.noPick = true; group.add(m); return m
}

// ───────── 动态效果 ─────────
// 曝气气泡（InstancedMesh，1 个网格）
export function bubbles(group, n, { x0, x1, z0, z1, y0, y1 }, { r = 0.07, speed = 0.9, color = P.bubble, opacity = 0.7, seed = 5 } = {}) {
  const mesh = new THREE.InstancedMesh(new THREE.SphereGeometry(r, 6, 4), new THREE.MeshStandardMaterial({ color, roughness: 0.3, transparent: true, opacity, depthWrite: false }), n)
  mesh.userData.noPick = true; mesh.frustumCulled = false; mesh.renderOrder = 3
  const rnd = rng(seed), P = [], m4 = new THREE.Matrix4()
  for (let i = 0; i < n; i++) P.push([x0 + (x1 - x0) * rnd(), y0 + (y1 - y0) * rnd(), z0 + (z1 - z0) * rnd(), 0.6 + rnd() * 0.8])
  const write = () => {
    for (let i = 0; i < n; i++) { const p = P[i], k = 0.6 + 0.8 * (p[1] - y0) / (y1 - y0); m4.makeScale(k, k, k).setPosition(p[0], p[1], p[2]); mesh.setMatrixAt(i, m4) }
    mesh.instanceMatrix.needsUpdate = true
  }
  write(); group.add(mesh)
  return {
    mesh,
    update(dt, on) {
      mesh.visible = on; if (!on) return
      for (const p of P) { p[1] += dt * speed * p[3]; if (p[1] > y1) p[1] = y0 }
      write()
    },
  }
}
// 螺旋叶片几何（沿 Z 轴，用于无轴螺旋输送机）
export function screwGeo(len, r, pitch, tube = 0.022) {
  class Helix extends THREE.Curve {
    getPoint(t, out = new THREE.Vector3()) { const a = t * len / pitch * Math.PI * 2; return out.set(Math.cos(a) * r, Math.sin(a) * r, (t - 0.5) * len) }
  }
  return new THREE.TubeGeometry(new Helix(), Math.ceil(len / pitch * 14), tube, 5, false)
}

// ───────── 剖开厂房 ─────────
// 原点为厂房底面中心；后墙(-Z)、左墙(-X) 全高，前墙(+Z)、右墙(+X) 剖到 cut 高度，屋面只盖后部 roofFrac，前部露出屋面梁。
// 返回室内地坪标高。
export function shed(pb, w, d, h, { y0 = 0, wall = M.wallPanel, col = M.steel, roof = M.roof, cut = 1.2, roofFrac = 0.4, bay = 6, base = M.concreteLight, win = true, parent = null } = {}) {
  const X = w / 2, Z = d / 2, t = 0.2
  const enclosurePb = new PartBuilder(), roofPb = new PartBuilder()
  pb.box(w + 0.4, 0.3, d + 0.4, 0, y0, 0, base)
  const yf = y0 + 0.3
  pb.box(w, Math.min(h, 0.9), t, 0, yf, -Z + t / 2, wall)
  pb.box(t, Math.min(h, 0.9), d - 2 * t, -X + t / 2, yf, 0, wall)
  if (h > 0.9) {
    enclosurePb.box(w, h - 0.9, t, 0, yf + 0.9, -Z + t / 2, wall)
    enclosurePb.box(t, h - 0.9, d - 2 * t, -X + t / 2, yf + 0.9, 0, wall)
  }
  pb.box(w, Math.min(cut, 0.9), t, 0, yf, Z - t / 2, wall)
  pb.box(t, Math.min(cut, 0.9), d - 2 * t, X - t / 2, yf, 0, wall)
  if (cut > 0.9) {
    enclosurePb.box(w, cut - 0.9, t, 0, yf + 0.9, Z - t / 2, wall)
    enclosurePb.box(t, cut - 0.9, d - 2 * t, X - t / 2, yf + 0.9, 0, wall)
    enclosurePb.box(w + 0.04, 0.04, t + 0.03, 0, yf + cut, Z - t / 2, M.darkGray)
    enclosurePb.box(t + 0.03, 0.04, d - 2 * t, X - t / 2, yf + cut, 0, M.darkGray)
  }
  // 钢柱 + 圈梁 + 屋面梁
  const nb = Math.max(1, Math.round(w / bay)), xs = []
  for (let i = 0; i <= nb; i++) xs.push(-X + 0.15 + (w - 0.3) * i / nb)
  for (const x of xs) for (const s of [-1, 1]) enclosurePb.box(0.3, h, 0.3, x, yf, s * (Z - 0.15), col)
  for (const s of [-1, 1]) enclosurePb.boxC(w, 0.36, 0.3, 0, yf + h - 0.18, s * (Z - 0.15), col)
  for (const x of xs) enclosurePb.boxC(0.2, 0.32, d, x, yf + h - 0.16, 0, col)
  const rd = d * roofFrac
  roofPb.box(w + 0.3, 0.16, rd, 0, yf + h, -Z + rd / 2, roof)
  roofPb.box(w + 0.3, 0.08, 0.12, 0, yf + h + 0.16, -Z + rd, M.darkGray)
  if (win) {
    for (let x = -X + 1.6; x < X - 1.8; x += 3) { enclosurePb.boxC(2.0, 1.1, 0.03, x + 0.9, yf + h * 0.66, -Z + t + 0.02, M.glassTint); enclosurePb.boxC(2.1, 0.06, 0.05, x + 0.9, yf + h * 0.66 - 0.58, -Z + t + 0.03, M.midGray) }
    for (let z = -Z + 1.8; z < Z - 1.8; z += 3) enclosurePb.boxC(0.03, 1.1, 2.0, -X + t + 0.02, yf + h * 0.66, z + 0.9, M.glassTint)
  }
  const enclosure = new THREE.Group(); enclosure.name = 'enclosure'; enclosure.userData.enclosure = true
  const roofGroup = new THREE.Group(); roofGroup.name = 'roof'; roofGroup.userData.roof = true
  const buildShell = (target, options) => {
    enclosurePb.build(enclosure, options); roofPb.build(roofGroup, options)
    target.add(enclosure, roofGroup)
  }
  if (parent) buildShell(parent)
  else for (const parts of [enclosurePb.parts, roofPb.parts]) {
    for (const [mat, geometries] of parts) for (const geometry of geometries) pb.add(geometry, mat)
  }
  return yf
}

// ───────── 常用设备 ─────────
// 立式储罐：基础/支腿 + 罐体 + 封头 + 加强圈 + 爬梯 + 液位计，返回罐顶高度
export function vTank(pb, x, z, r, h, mat, { y0 = 0, top = 'dome', legs = 0, ladder = null, rings = 2, seg = 28, trim = M.steel, gauge = null } = {}) {
  let yb = y0
  if (legs) {
    for (let i = 0; i < 4; i++) { const a = Math.PI / 4 + i * Math.PI / 2; pb.box(0.1, legs, 0.1, x + Math.cos(a) * r * 0.75, y0, z + Math.sin(a) * r * 0.75, trim) }
    yb = y0 + legs
    pb.add(new THREE.SphereGeometry(r, seg, 8, 0, Math.PI * 2, Math.PI / 2, Math.PI / 2), mat, x, yb, z, 0, 0, 0, 1, 0.3, 1)
  } else { pb.cyl(r + 0.12, 0.2, x, y0 + 0.1, z, M.concreteLight, seg); yb = y0 + 0.2 }
  pb.cyl(r, h, x, yb + h / 2, z, mat, seg)
  const yt = yb + h
  if (top === 'dome') pb.add(new THREE.SphereGeometry(r, seg, 8, 0, Math.PI * 2, 0, Math.PI / 2), mat, x, yt, z, 0, 0, 0, 1, 0.22, 1)
  else if (top === 'cone') pb.cyl(r, r * 0.3, x, yt + r * 0.15, z, mat, seg, 0, 0, 0, 0.12)
  else pb.add(new THREE.CircleGeometry(r, seg), mat, x, yt, z, -Math.PI / 2)
  for (let i = 1; i <= rings; i++) pb.add(new THREE.TorusGeometry(r + 0.01, 0.025, 6, seg), trim, x, yb + h * i / (rings + 1), z, Math.PI / 2)
  pb.cyl(0.14, 0.1, x + r * 0.2, yt + (top === 'dome' ? r * 0.2 : 0.05), z, trim, 12)         // 人孔/呼吸阀
  if (ladder != null) {
    const ca = Math.cos(ladder), sa = Math.sin(ladder), R = r + 0.22
    for (const o of [-0.2, 0.2]) { const lx = x + ca * R - sa * o, lz = z + sa * R + ca * o; pb.cyl(0.02, yt - y0 + 0.9, lx, y0 + (yt - y0 + 0.9) / 2, lz, M.steel, 6) }
    for (let y = y0 + 0.3; y < yt + 0.6; y += 0.32) pb.add(new THREE.CylinderGeometry(0.012, 0.012, 0.4, 4), M.steel, x + ca * R, y, z + sa * R, Math.PI / 2, -ladder, 0)
  }
  if (gauge != null) {
    const ca = Math.cos(gauge), sa = Math.sin(gauge), R = r + 0.08
    pb.cyl(0.025, h * 0.8, x + ca * R, yb + h * 0.5, z + sa * R, M.glass, 8)
  }
  return yt
}
// 卧式离心泵（底座 + 电机 + 联轴器 + 蜗壳 + 出口短管），沿 X 布置，出口朝上
export function centrifugalPump(pb, x, y, z, { s = 1, motor = M.motorBlue, body = M.steel, dir = 1 } = {}) {
  pb.box(1.1 * s, 0.1 * s, 0.42 * s, x, y, z, M.darkGray)
  pb.cyl(0.16 * s, 0.5 * s, x - dir * 0.22 * s, y + 0.3 * s, z, motor, 16, 0, 0, Math.PI / 2)
  pb.cyl(0.17 * s, 0.04 * s, x - dir * 0.48 * s, y + 0.3 * s, z, M.darkGray, 16, 0, 0, Math.PI / 2)
  pb.cyl(0.07 * s, 0.12 * s, x + dir * 0.08 * s, y + 0.3 * s, z, M.steel, 10, 0, 0, Math.PI / 2)
  pb.cyl(0.2 * s, 0.14 * s, x + dir * 0.3 * s, y + 0.3 * s, z, body, 18, Math.PI / 2)
  pb.cyl(0.06 * s, 0.3 * s, x + dir * 0.3 * s, y + 0.55 * s, z, body, 10)
  pb.cyl(0.07 * s, 0.25 * s, x + dir * 0.48 * s, y + 0.3 * s, z, body, 10, 0, 0, Math.PI / 2)
}
// 隔膜计量泵（底座 + 立式电机 + 减速箱 + 泵头 + 吸/排管），返回泵头高度
export function meteringPump(pb, x, y, z, { s = 1, motor = M.motorBlue, head = M.ivory } = {}) {
  pb.box(0.6 * s, 0.08 * s, 0.4 * s, x, y, z, M.darkGray)
  pb.box(0.3 * s, 0.26 * s, 0.26 * s, x - 0.08 * s, y + 0.08 * s, z, M.orange)                 // 减速箱
  pb.cyl(0.1 * s, 0.32 * s, x - 0.08 * s, y + 0.5 * s, z, motor, 14)                           // 立式电机
  pb.cyl(0.11 * s, 0.03 * s, x - 0.08 * s, y + 0.67 * s, z, M.darkGray, 14)
  pb.cyl(0.11 * s, 0.1 * s, x + 0.14 * s, y + 0.21 * s, z, head, 16, 0, 0, Math.PI / 2)        // 泵头
  pb.cyl(0.025 * s, 0.3 * s, x + 0.22 * s, y + 0.36 * s, z, M.pipeGray, 8)                     // 排出管
  return y + 0.21 * s
}
