// 紫外消毒（明渠式）：进水闸门 → 紫外渠（2 组灯管模块，灯管平行水流、8 支/模块、自动清洗刮环）→ 固定溢流堰水位控制 → 巴氏计量槽 → 出水；配电中心(PDC)+系统控制中心(SCC)+清洗气动站
import * as THREE from 'three'
import { M, lampMat, statusColor } from '../core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../core/builder.js'
import { signalTower, applyLamps } from '../core/common.js'
import { C, P } from '../core/palette.js'

export const meta = {
  type: 'uv_channel',
  name: '紫外消毒渠',
  refs: [
    'TrojanUV3000B/PTP：灯管水平平行水流置于不锈钢框架、配电中心(PDC)横跨渠道、固定堰/自动拍门水位控制、系统控制中心 http://trojanuv.com/resources//Products/TrojanUV3000PTP-B/3000B_brochure_CN.pdf',
    'TrojanUV3000B 产品图 https://www.trojantechnologies.com/products/trojanuv/trojanuv3000b',
    'ONYX-WSH 明渠紫外：8 支 320W 灯/模块、气动在线机械清洗、每渠 UV 传感器+水位传感器、固定堰/电动堰门 https://www.onyxepi.com/products/show-14.html',
    '紫外消毒渠及巴氏计量槽系统：进水井-消毒渠道(闸门/导流栅/模块组)-固定堰水位控制渠-汇水渠-巴氏计量渠-出水井 https://www.jigao616.com/zhuanlijieshao_34820300.aspx',
    'GB50014-2021：灯管前后渠长≥1m，设水位探测和控制装置 https://www.jsjs1982.com/upload/portal/20241217/ae511f43b87c3276cca62676c0c0f485.pdf',
    '明渠紫外：混凝土壁顶防水压顶、不锈钢模块吊架、石英套管紫蓝辉光、电动闸门、巴氏计量槽与就地 PLC 箱',
  ],
  size: { w: 19, d: 5.8, h: 3.2 },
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


const FL = 0.3, TOP = 1.9, WL = 1.5          // 渠底 / 墙顶 / 水位
const Z0 = -1.5, Z1 = 0.3, ZC = (Z0 + Z1) / 2, WT = 0.3
const XI0 = -9.2, XI1 = -7.2, XU1 = 3.0, XW = 3.6, XF0 = 3.9, XF1 = 8.9
const BANKS = [-4.6, -1.6], NMOD = 6, NLAMP = 8, LAMP_L = 1.55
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
  const pb = t293d01Builder(lowGpu)
  const rp = t293d01Builder(lowGpu)
  const roof = new THREE.Group(); roof.name = 'roof'; roof.userData.roof = true; group.add(roof)
  const C = M.concrete, CD = M.concreteDark
  const ss = std(P.stainless, 0.28, 0.75)
  const frpBox = std(P.midGray, 0.5, 0.15)

  // ── 渠道土建 ──
  pb.box(XF1 - XI0 + 0.8, 0.3, 5.2, (XI0 + XF1) / 2, 0, -0.2, CD)
  const L = XU1 - XI0
  pb.box(XF1 - XI0, TOP - 0.3, WT, (XI0 + XF1) / 2, 0.3, Z0 - WT / 2, C)
  pb.box(XF1 - XI0, TOP - 0.3, WT, (XI0 + XF1) / 2, 0.3, Z1 + WT / 2, C)
  pb.box(WT, TOP - 0.3, Z1 - Z0 + 2 * WT, XI0 - WT / 2, 0.3, ZC, C)
  for (const z of [Z0 - WT / 2, Z1 + WT / 2]) pb.boxC(XF1 - XI0 + 0.2, 0.1, WT + 0.1, (XI0 + XF1) / 2, TOP + 0.05, z, CD)
  // 壁顶防水压顶与不锈钢滴水沿
  for (const z of [Z0 - WT / 2, Z1 + WT / 2]) {
    const sgn = z < ZC ? -1 : 1
    pb.boxC(XF1 - XI0 + 0.5, 0.022, WT + 0.24, (XI0 + XF1) / 2, TOP + 0.112, z + sgn * 0.05, ss)
    pb.boxC(XF1 - XI0 + 0.5, 0.045, 0.03, (XI0 + XF1) / 2, TOP + 0.09, z + sgn * (WT / 2 + 0.14), ss)
  }
  pb.box(XF1 - XI0, FL - 0.3 + 0.01, Z1 - Z0, (XI0 + XF1) / 2, 0.3, ZC, CD)
  void L
  // 进水闸门（渠道闸门，带启闭机）
  const gx = XI1
  pb.boxC(0.08, TOP - FL + 0.9, Z1 - Z0 + 0.2, gx, FL + (TOP - FL + 0.9) / 2, ZC, M.steel)  // 闸框
  pb.boxC(0.05, 1.0, Z1 - Z0 - 0.05, gx, 2.15, ZC, M.pipeBlue)     // 闸板（提起一半）
  pb.boxC(0.4, 0.12, Z1 - Z0 + 0.6, gx, TOP + 0.95, ZC, M.steel)
  pb.boxC(0.35, 0.4, 0.35, gx, TOP + 1.2, ZC, M.motorBlue)        // 启闭机
  pb.add(new THREE.TorusGeometry(0.18, 0.02, 6, 18), M.red, gx + 0.2, TOP + 1.2, ZC, 0, Math.PI / 2, 0)
  pb.cyl(0.035, 1.2, gx, TOP + 1.6, ZC, M.steel, 8)
  // 不锈钢电动闸门：导槽、肋板、头罩
  for (const zz of [Z0 + 0.04, Z1 - 0.04]) pb.boxC(0.11, TOP - FL + 0.35, 0.08, gx, FL + (TOP - FL + 0.35) / 2, zz, ss)
  pb.boxC(0.02, 0.9, Z1 - Z0 - 0.2, gx - 0.05, 2.15, ZC, ss)
  for (let k = 0; k < 4; k++) pb.boxC(0.028, 0.035, Z1 - Z0 - 0.28, gx - 0.065, 1.82 + k * 0.2, ZC, ss)
  pb.add(roundedBoxGeo(0.48, 0.3, 0.4, 0.03), ss, gx, TOP + 1.48, ZC)
  pb.boxC(0.18, 0.12, 0.16, gx + 0.16, TOP + 1.22, ZC, M.motorBlue)
  // 进水管
  pipeRun(pb, [[XI0 - 1.0, 0.9, ZC], [XI0 - WT, 0.9, ZC]], 0.35, M.pipeGray, 18)
  // 整流导流栅（模块前）
  for (let k = 0; k < 9; k++) pb.boxC(0.04, WL - FL + 0.1, 0.02, -6.4, (WL + FL) / 2, Z0 + 0.1 + k * (Z1 - Z0 - 0.2) / 8, ss)
  pb.boxC(0.08, 0.06, Z1 - Z0, -6.4, WL + 0.15, ZC, ss)
  // 模块支撑架（横跨渠道的不锈钢横梁）+ 遮光板
  for (const bx of BANKS) {
    for (const dx of [-LAMP_L / 2 - 0.15, LAMP_L / 2 + 0.15]) pb.boxC(0.1, 0.1, Z1 - Z0 + 0.6, bx + dx, TOP + 0.05, ZC, ss)
  }
  // 模块吊架纵梁（两组共用）
  pb.boxC(BANKS[1] - BANKS[0] + LAMP_L + 0.4, 0.07, 0.07, (BANKS[0] + BANKS[1]) / 2, TOP + 0.95, ZC, ss)
  for (const bx of BANKS) {
    pb.boxC(0.06, 0.55, 0.06, bx - 0.4, TOP + 0.66, ZC, ss)
    pb.boxC(0.06, 0.55, 0.06, bx + 0.4, TOP + 0.66, ZC, ss)
  }
  // 遮光盖板：第 2 组盖上（一块掀开），渠道其余部分铝盖板
  rp.boxC(LAMP_L + 0.4, 0.04, Z1 - Z0 + 0.4, BANKS[1] + 0.0, TOP + 0.75, ZC, std(P.metal, 0.35, 0.6))
  rp.add(new THREE.BoxGeometry(0.7, 0.04, Z1 - Z0 + 0.4), std(P.metal, 0.35, 0.6), BANKS[0] - LAMP_L / 2 - 0.15 - 0.33, TOP + 0.6, ZC, 0, 0, 1.1)
  // PDC 配电中心（玻璃钢箱，横跨渠道，位于两组之间）
  const px = (BANKS[0] + BANKS[1]) / 2
  pb.add(roundedBoxGeo(0.8, 0.9, Z1 - Z0 + 1.2, 0.05), frpBox, px, TOP + 0.55, ZC)
  for (const dz of [Z0 - 0.4, Z1 + 0.4]) pb.boxC(0.08, 0.2, 0.08, px, TOP + 0.1, dz, M.steel)
  for (let k = 0; k < 4; k++) pb.add(new THREE.CylinderGeometry(0.03, 0.03, 0.04, 10), M.darkGray, px + 0.41, TOP + 0.35, Z0 + 0.1 + k * 0.5, 0, 0, Math.PI / 2)
  plate(group, 'UV PDC', px + 0.41, TOP + 0.75, ZC, 0.9, 0.22, Math.PI / 2, { bg: C.labelBg, color: C.labelChem })
  // 电缆桥架：PDC → 控制柜区
  pipeRun(pb, [[px, TOP + 1.0, Z1 + 0.6], [px, TOP + 1.0, 2.0], [px, 0.5, 2.0]], 0.06, M.darkGray, 8)
  // 电动丝杠可调液位控制堰 + 放空阀
  const weirX = XU1 + 0.25
  // 导槽框架、偏转堰板和丝杠启闭器构成可调液位控制堰。
  for (const z of [Z0 + 0.06, Z1 - 0.06]) {
    pb.boxC(0.12, WL - FL + 0.2, 0.12, weirX, FL + (WL - FL + 0.2) / 2, z, ss)
    pb.boxC(0.16, 0.12, 0.18, weirX, WL + 0.12, z, M.darkGray)
  }
  pb.boxC(0.1, 0.16, Z1 - Z0 - 0.12, weirX, FL + 0.1, ZC, M.darkGray)
  pb.boxC(0.1, 0.12, Z1 - Z0 - 0.12, weirX, WL - 0.02, ZC, ss)
  pb.boxC(0.12, WL - FL - 0.1, Z1 - Z0 - 0.18, weirX, FL + (WL - FL - 0.1) / 2, ZC, ss, 0, 0, -0.22)
  pipe(pb, [weirX, WL + 0.08, ZC], [weirX, TOP + 0.86, ZC], 0.045, M.steel, lowGpu ? 6 : 10)
  pb.cyl(0.16, 0.24, weirX, TOP + 0.82, ZC, M.motorBlue, lowGpu ? 8 : 14)
  pb.add(new THREE.TorusGeometry(0.15, 0.018, lowGpu ? 4 : 6, lowGpu ? 12 : 20), M.yellow, weirX, TOP + 0.98, ZC, Math.PI / 2, 0, 0)
  // 下游跌水消能坎与短挡板。
  pb.boxC(0.3, 0.24, Z1 - Z0 - 0.16, weirX + 0.5, FL + 0.12, ZC, CD)
  for (const z of [-0.42, 0, 0.42]) pb.boxC(0.16, 0.38, 0.08, weirX + 0.72, FL + 0.32, ZC + z, ss)
  valve(pb, [XU1 + 0.25, FL + 0.25, Z0 - WT - 0.4], 'z', 0.1, M.pipeBlue, M.red, { act: 'wheel' })
  // 汇水渠（堰后跌水）
  pb.box(XF0 - XU1 - 0.4, 0.3, Z1 - Z0, (XU1 + 0.4 + XF0) / 2, FL - 0.25, ZC, CD)
  // 巴氏计量槽（收缩段-喉道-扩散段）
  const half = (Z1 - Z0) / 2, thr = 0.22
  const segs = [[XF0, half, XF0 + 1.8, thr], [XF0 + 1.8, thr, XF0 + 2.4, thr], [XF0 + 2.4, thr, XF1, half * 0.85]]
  for (const [xa, ha, xb, hb] of segs) for (const s of [-1, 1]) {
    const len = Math.hypot(xb - xa, hb - ha), ang = Math.atan2(s * (hb - ha), xb - xa)
    pb.add(new THREE.BoxGeometry(len, TOP - FL - 0.15, 0.08), ss, (xa + xb) / 2, FL + (TOP - FL - 0.15) / 2, ZC + s * (ha + hb) / 2, 0, -ang, 0)
  }
  // 喉道底板跌坎
  pb.boxC(0.6, 0.12, 2 * thr, XF0 + 2.1, FL + 0.02, ZC, ss)
  pb.boxC(0.018, 0.72, 0.1, XF0 + 2.1, FL + 1.02, ZC + thr + 0.12, M.ivory)
  for (let k = 0; k < 7; k++) pb.boxC(0.012, 0.012, k % 2 ? 0.07 : 0.04, XF0 + 2.115, FL + 0.7 + k * 0.1, ZC + thr + 0.12, M.darkGray)
  pb.boxC(0.55, 0.025, 0.035, XF0 + 2.1, FL + 0.18, ZC, M.yellow)
  // 超声波液位计（巴氏槽上游 2/3 处）
  const lgx = XF0 + 1.2
  pb.boxC(0.06, 0.06, 1.2, lgx, TOP + 0.5, Z1 - 0.3, M.steel); pb.cyl(0.04, 0.5, lgx, TOP + 0.25, Z1 + 0.25, M.steel, 8)
  pb.cyl(0.07, 0.2, lgx, TOP + 0.38, ZC, M.ivory, 16)
  pb.boxC(0.25, 0.32, 0.12, lgx, TOP + 0.75, Z1 + 0.35, M.ivory); pb.boxC(0.16, 0.08, 0.01, lgx, TOP + 0.8, Z1 + 0.415, M.screen)
  // UVI 在线紫外强度计：防水接线盒、穿墙探头和浸没式光强头。
  const uviX = XU1 - 0.35, uviZ = Z1 + 0.72, uviProbeZ = Z1 - 0.22
  pb.boxC(0.48, 0.38, 0.24, uviX, TOP + 0.38, uviZ, frpBox)
  pb.boxC(0.3, 0.16, 0.014, uviX, TOP + 0.4, uviZ + 0.13, M.screen)
  pb.boxC(0.12, 0.06, uviZ - uviProbeZ, uviX, TOP + 0.02, (uviZ + uviProbeZ) / 2, ss)
  pipeRun(pb, [[uviX, TOP + 0.2, uviZ], [uviX, TOP + 0.2, uviProbeZ], [uviX, WL - 0.12, uviProbeZ]], 0.035, ss, lowGpu ? 5 : 8)
  pb.cyl(0.065, 0.12, uviX, WL - 0.13, uviProbeZ, M.uvGlow, lowGpu ? 6 : 12)
  pipe(pb, [uviX + 0.2, TOP + 0.2, uviZ], [px, TOP + 0.95, Z1 + 0.6], 0.018, M.darkGray, lowGpu ? 5 : 8)
  // 出水
  pipeRun(pb, [[XF1, 0.65, ZC], [XF1 + 0.9, 0.65, ZC]], 0.38, M.pipeGray, 18)
  pb.box(0.3, TOP - 0.3, Z1 - Z0 + 2 * WT, XF1 + 0.15, 0.3, ZC, C)

  // ── 走道（-Z 侧）+ 栏杆 + 起吊架 ──
  pb.box(XF1 - XI0 + 0.4, 0.06, 1.0, (XI0 + XF1) / 2, TOP, Z0 - WT - 0.5, M.grating)
  for (let x = XI0; x <= XF1; x += 2) { pb.boxC(0.1, TOP, 0.1, x, TOP / 2, Z0 - WT - 0.95, M.steel) }
  railLine(pb, XI0, Z0 - WT - 1.0, XF1, Z0 - WT - 1.0, TOP, { step: 1.6 })
  // 就地 PLC 防护箱（不锈钢，观察窗，不另加灯塔以免多出网格）
  {
    const plcX = -6.15, plcZ = Z0 - WT - 0.42
    pb.add(roundedBoxGeo(0.52, 0.66, 0.28, 0.025), ss, plcX, TOP + 0.5, plcZ)
    pb.boxC(0.28, 0.18, 0.014, plcX, TOP + 0.58, plcZ - 0.15, M.screen)
    pb.boxC(0.6, 0.03, 0.36, plcX, TOP + 0.86, plcZ, M.darkGray)
    pb.boxC(0.07, 0.045, 0.016, plcX + 0.15, TOP + 0.38, plcZ - 0.15, M.darkGray)
    pb.cyl(0.018, 0.28, plcX, TOP + 0.14, plcZ, M.steel, 8)
  }
  stairs(pb, XI0 - 0.2 - 0.25 * Math.ceil(TOP / 0.2), Z0 - WT - 0.5, TOP, 0.9, M.grating, { dir: 1, axis: 'x' })
  // 模块检修吊架（单臂吊）
  pb.cyl(0.08, 2.6, -3.1, TOP + 1.3, Z0 - WT - 0.85, M.yellow, lowGpu ? 6 : 12)
  pb.boxC(1.6, 0.14, 0.14, -3.1, TOP + 2.55, Z0 - WT - 0.2, M.yellow, 0, Math.PI / 2, 0)
  pb.boxC(0.2, 0.25, 0.2, -3.1, TOP + 2.35, ZC - 0.5, M.darkGray); pipe(pb, [-3.1, TOP + 2.2, ZC - 0.5], [-3.1, TOP + 1.2, ZC - 0.5], 0.01, M.steel, 4)
  pb.boxC(3.8, 0.12, 0.12, (BANKS[0] + BANKS[1]) / 2, TOP + 2.75, ZC, ss)
  for (const bx of BANKS) {
    pb.boxC(0.64, 0.2, 0.2, bx, TOP + 2.62, ZC, M.darkGray)
    pb.cyl(0.09, 0.18, bx, TOP + 2.42, ZC, M.motorBlue, lowGpu ? 6 : 10)
    for (const z of [Z0 - 0.16, Z1 + 0.16]) pipe(pb, [bx - 0.82, 0.78, z], [bx + 0.82, 0.78, z], 0.025, ss, lowGpu ? 5 : 8)
    // 电动葫芦链条与吊钩垂至模块横梁。
    for (const dx of [-0.06, 0.06]) pipe(pb, [bx + dx, TOP + 2.4, ZC], [bx + dx, TOP + 1.2, ZC], 0.012, M.darkGray, 5)
    pb.add(new THREE.TorusGeometry(0.09, 0.018, 5, lowGpu ? 8 : 12), M.yellow, bx, TOP + 1.16, ZC, Math.PI / 2, 0, 0)
  }
  // 维修清洗槽（备用模块存放）
  pb.box(1.9, 0.7, 0.5, -6.0, 0, 2.35, ss)

  // ── 控制柜区（+Z 侧地面） ──
  pb.box(6.4, 0.15, 1.4, -0.4, 0, 2.2, M.concreteLight)
  for (let i = 0; i < 3; i++) { const x = -2.3 + i * 0.95; pb.add(roundedBoxGeo(0.9, 2.0, 0.6, 0.03), M.ivory, x, 1.15, 2.25); pb.boxC(0.82, 1.9, 0.01, x, 1.15, 1.94, M.gray); for (let k = 0; k < 4; k++) pb.boxC(0.6, 0.04, 0.01, x, 0.4 + k * 0.08, 1.93, M.darkGray); for (let k = 0; k < (lowGpu ? 3 : 7); k++) pb.boxC(0.54, 0.022, 0.018, x, 1.45 + k * 0.055, 1.92, ss) }
  plate(group, '镇流器柜', -1.35, 2.0, 1.93, 1.6, 0.25, Math.PI, { bg: C.labelBg })
  // SCC 系统控制中心（带触摸屏 + 三色灯）
  const lamps = controlBox(pb, group, 1.3, 0.15, 2.25, Math.PI, { w: 0.9, h: 1.7, d: 0.45, legs: false })
  // 清洗气动站（空压机箱）
  pb.add(roundedBoxGeo(1.0, 0.9, 0.7, 0.05), std(P.blue, 0.45, 0.2), 2.6, 0.6, 2.2)
  pipeRun(pb, [[2.6, 1.05, 1.9], [2.6, TOP + 0.95, 1.9], [BANKS[1], TOP + 0.95, 1.9], [BANKS[1], TOP + 0.95, Z1 + 0.5]], 0.025, M.steel, 6)
  const uviProbe = new THREE.Group(); uviProbe.name = 'UVI 紫外光强传感器'; uviProbe.position.set(uviX, 0, 0)
  const uviHit = new THREE.Mesh(new THREE.BoxGeometry(0.52, 1.2, uviZ - uviProbeZ + 0.3), new THREE.MeshBasicMaterial({ visible: false }))
  uviHit.position.set(0, TOP + 0.16, (uviZ + uviProbeZ) / 2); uviHit.name = uviProbe.name; uviProbe.add(uviHit); group.add(uviProbe)
  pb.build(group)

  // ── 水面（紫外渠清水，低不透明度以透见灯管） ──
  const wUv = waterMat(C.effluent, 0.3, 'rgba(255,255,255,0.3)'); wUv.map.repeat.set(10, 1)
  const wPl = new THREE.Mesh(new THREE.PlaneGeometry(XU1 - XI1, Z1 - Z0), wUv); wPl.rotation.x = -Math.PI / 2; wPl.position.set((XI1 + XU1) / 2, WL, ZC); wPl.renderOrder = 4; group.add(wPl)
  const wIn = waterMat(C.clarified, 0.8); wIn.map.repeat.set(2, 1)
  const wInP = new THREE.Mesh(new THREE.PlaneGeometry(XI1 - XI0, Z1 - Z0), wIn); wInP.rotation.x = -Math.PI / 2; wInP.position.set((XI0 + XI1) / 2, WL + 0.05, ZC); group.add(wInP)
  // 巴氏槽水面（按平面形状）
  const sh = new THREE.Shape(); sh.moveTo(XU1 + 0.35, -half); sh.lineTo(XF0, -half); sh.lineTo(XF0 + 1.8, -thr); sh.lineTo(XF0 + 2.4, -thr); sh.lineTo(XF1, -half * 0.85); sh.lineTo(XF1, half * 0.85); sh.lineTo(XF0 + 2.4, thr); sh.lineTo(XF0 + 1.8, thr); sh.lineTo(XF0, half); sh.lineTo(XU1 + 0.35, half); sh.closePath()
  const fGeo = new THREE.ShapeGeometry(sh); fGeo.rotateX(Math.PI / 2)
  const wF = waterMat(C.effluent, 0.8, 'rgba(255,255,255,0.35)'); wF.side = THREE.DoubleSide
  const flume = new THREE.Mesh(fGeo, wF); flume.position.set(0, FL + 0.55, ZC); group.add(flume)
  // UV 设计 UV 坐标简化：ShapeGeometry uv 来自 xy，重复较密
  wF.map.repeat.set(0.6, 0.6)
  // 溢流跌水水帘
  const fallMat = waterMat(C.effluentHi, 0.6, 'rgba(255,255,255,0.6)'); fallMat.side = THREE.DoubleSide; fallMat.map.repeat.set(3, 1)
  const fall = new THREE.Mesh(new THREE.PlaneGeometry(Z1 - Z0, WL - FL - 0.2), fallMat); fall.rotation.y = Math.PI / 2; fall.position.set(XU1 + 0.38, (WL + FL) / 2 - 0.05, ZC); group.add(fall)

  // ── 紫外灯模块组（2 组 × 6 模块 × 8 灯） ──
  const banks = [], wipers = [], glowMats = []
  BANKS.forEach((bx, bi) => {
    const bank = new THREE.Group(); bank.name = `${bi + 1}#紫外灯模块组`
    const bp = t293d01Builder(lowGpu)
    const glow = new THREE.MeshStandardMaterial({ color: P.uvLamp, emissive: P.uvEmissive, emissiveIntensity: lowGpu ? 1.4 : 3.6, roughness: 0.12, toneMapped: false })
    const sleeve = new THREE.MeshStandardMaterial({ color: 0xf6f3ff, emissive: P.uvEmissive, emissiveIntensity: 0.35, roughness: 0.03, metalness: 0.02, transparent: true, opacity: 0.34, depthWrite: false, toneMapped: false })
    const lampGeo = [], sleeveGeo = []
    for (let m = 0; m < NMOD; m++) {
      const z = Z0 + 0.13 + m * (Z1 - Z0 - 0.26) / (NMOD - 1)
      // 模块顶部镇流器/接线盒 + 状态灯条
      bp.add(roundedBoxGeo(LAMP_L + 0.2, 0.26, 0.07, 0.015), ss, 0, TOP + 0.25, z)
      bp.boxC(LAMP_L * 0.6, 0.025, 0.075, 0, TOP + 0.33, z, M.screen)
      bp.boxC(0.032, 0.38, 0.032, -0.42, TOP + 0.5, z, ss)
      bp.boxC(0.032, 0.38, 0.032, 0.42, TOP + 0.5, z, ss)
      bp.boxC(0.9, 0.032, 0.032, 0, TOP + 0.68, z, ss)
      bp.add(new THREE.TorusGeometry(0.042, 0.009, 5, 10), ss, 0, TOP + 0.73, z)
      // 两侧竖腿（灯架）
      for (const dx of [-LAMP_L / 2 - 0.06, LAMP_L / 2 + 0.06]) bp.boxC(0.05, TOP + 0.15 - FL - 0.1, 0.06, dx, (TOP + 0.15 + FL + 0.1) / 2, z, ss)
      bp.boxC(LAMP_L + 0.17, 0.04, 0.06, 0, FL + 0.12, z, ss)
      // 灯管 8 支（竖向排列）
      for (let k = 0; k < NLAMP; k++) {
        const y = FL + 0.25 + k * 0.105
        const segments = lowGpu ? 4 : 8
        const lg = new THREE.CylinderGeometry(0.017, 0.017, LAMP_L - 0.06, segments); lg.rotateZ(Math.PI / 2); lg.translate(0, y, z); lampGeo.push(lg)
        const sg = new THREE.CylinderGeometry(0.024, 0.024, LAMP_L, lowGpu ? 6 : 10); sg.rotateZ(Math.PI / 2); sg.translate(0, y, z); sleeveGeo.push(sg)
        bp.add(new THREE.CylinderGeometry(0.04, 0.04, 0.06, lowGpu ? 6 : 10), ss, -LAMP_L / 2, y, z, 0, 0, Math.PI / 2)
        bp.add(new THREE.CylinderGeometry(0.04, 0.04, 0.06, lowGpu ? 6 : 10), ss, LAMP_L / 2, y, z, 0, 0, Math.PI / 2)
        bp.add(new THREE.CylinderGeometry(0.012, 0.012, 0.12, lowGpu ? 4 : 8), M.uvGlow, 0, y, z, 0, 0, Math.PI / 2)
      }
    }
    // 每组灯架两侧固定导向杆与清洗气缸，刮环架沿套管往复。
    bp.cyl(0.035, LAMP_L + 0.12, 0, 0.82, Z0 + 0.03, ss, lowGpu ? 5 : 10, 0, 0, Math.PI / 2)
    bp.cyl(0.035, LAMP_L + 0.12, 0, 1.62, Z1 - 0.03, ss, lowGpu ? 5 : 10, 0, 0, Math.PI / 2)
    bp.cyl(0.095, 0.42, -LAMP_L / 2 - 0.24, 1.23, ZC, M.motorBlue, lowGpu ? 5 : 10, 0, 0, Math.PI / 2)
    bp.build(bank)
    // 灯管几何已烘焙坐标，合并时保留变换，不再重新降段。
    const mergeTo = (geos, mat) => { const p = new PartBuilder(); geos.forEach(g => p.add(g, mat)); const tg = new THREE.Group(); p.build(tg, { cloneMaterials: false, shadow: false }); const m = tg.children[0]; bank.add(m); return m }
    mergeTo(lampGeo, glow); const sl = mergeTo(sleeveGeo, sleeve); sl.renderOrder = 3
    // 自动清洗刮环（随气缸往复）
    const wip = new THREE.Group(); const wp = t293d01Builder(lowGpu)
    for (let m = 0; m < NMOD; m++) { const z = Z0 + 0.13 + m * (Z1 - Z0 - 0.26) / (NMOD - 1); wp.boxC(0.05, NLAMP * 0.105 + 0.06, 0.07, 0, FL + 0.25 + (NLAMP - 1) * 0.105 / 2, z, M.darkGray); for (let k = 0; k < NLAMP; k++) wp.add(new THREE.TorusGeometry(0.03, 0.009, lowGpu ? 4 : 5, lowGpu ? 6 : 10), M.darkGray, 0, FL + 0.25 + k * 0.105, z, 0, Math.PI / 2, 0) }
    wp.boxC(0.075, 0.075, Z1 - Z0, 0, 1.62, ZC, ss)
    for (const z of [Z0 + 0.03, Z1 - 0.03]) wp.boxC(0.1, 0.5, 0.06, 0, 1.37, z, ss)
    // 双导杆、驱动气缸和压缩空气螺旋软管与同步刮环架连接。
    const hosePoints = []
    for (let h = 0; h <= (lowGpu ? 12 : 24); h++) { const f = h / (lowGpu ? 12 : 24), a = f * Math.PI * 8; hosePoints.push(new THREE.Vector3(-LAMP_L / 2 - 0.48 + f * 0.44, 1.23 + Math.cos(a) * 0.1, ZC + Math.sin(a) * 0.1)) }
    const hose = new THREE.CatmullRomCurve3(hosePoints)
    wp.add(new THREE.TubeGeometry(hose, lowGpu ? 18 : 36, 0.018, lowGpu ? 4 : 6, false), M.pipeBlue)
    wp.build(wip); bank.add(wip); wipers.push(wip)
    const rod = new THREE.Mesh(new THREE.CylinderGeometry(0.025, 0.025, 1, lowGpu ? 5 : 10), ss.clone())
    rod.rotation.z = Math.PI / 2; rod.position.set(-0.5, 1.23, ZC); rod.userData.noPick = true; bank.add(rod)
    wip.userData.t293d01Rod = rod
    bank.position.x = bx; group.add(bank); banks.push(bank); glowMats.push(glow)
  })
  // 紫外光照射效果（渠内淡紫光晕）
  const haloMat = new THREE.MeshBasicMaterial({ color: P.uvHalo, transparent: true, opacity: lowGpu ? 0.2 : 0.62, depthWrite: false, blending: lowGpu ? THREE.NormalBlending : THREE.AdditiveBlending, toneMapped: false })
  const halo = new THREE.Mesh(new THREE.BoxGeometry(BANKS[1] - BANKS[0] + LAMP_L + 0.5, WL - FL + 0.15, Z1 - Z0 + 0.05), haloMat)
  halo.position.set((BANKS[0] + BANKS[1]) / 2, (WL + FL) / 2, ZC); halo.renderOrder = 1; group.add(halo)
  const uvLight = lowGpu ? null : new THREE.PointLight(P.uvLight, 10, 8, 1.4)
  if (uvLight) { uvLight.position.set((BANKS[0] + BANKS[1]) / 2, TOP + 0.3, ZC); group.add(uvLight) }

  rp.build(roof)
  const equip = banks.map((b, i) => ({ key: `uv-bank-${i + 1}`, category: '紫外模块', object: b }))
  equip.push({ key: 'uvi-probe', category: '仪表', object: uviProbe })
  const pxy = new THREE.Mesh(new THREE.BoxGeometry(0.5, 0.9, 1.4), new THREE.MeshBasicMaterial({ visible: false })); pxy.position.set(lgx, TOP + 0.5, ZC + 0.6); pxy.name = '巴氏槽超声波流量计'; group.add(pxy)
  equip.push({ key: 'flowmeter', category: '仪表', object: pxy })
  const gpx = new THREE.Mesh(new THREE.BoxGeometry(0.5, 2.0, 2.4), new THREE.MeshBasicMaterial({ visible: false })); gpx.position.set(gx, TOP + 0.4, ZC); gpx.name = '进水闸门'; group.add(gpx)
  equip.push({ key: 'inlet-gate', category: '阀门', object: gpx })

  plate(group, '紫外消毒渠', -8.0, 1.1, Z1 + WT + 0.02, 2.2, 0.5, 0)
  plate(group, '巴氏计量槽', (XF0 + XF1) / 2, 1.1, Z1 + WT + 0.02, 2.4, 0.5, 0)

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(-1.5, 4.6, ZC)
  group.userData.equip = equip
  let cur = opts.status || 'run'
  const setStatus = (st) => {
    cur = st; applyLamps(lamps, st)
    const on = st === 'run' || st === 'idle'
    for (const g of glowMats) { g.emissive.setHex(st === 'fault' ? P.uvFault : P.uvEmissive); g.emissiveIntensity = on ? (lowGpu ? 1.6 : 3.6) : 0.08; g.color.setHex(on ? P.uvLamp : P.uvOff) }
    halo.visible = on; if (uvLight) uvLight.intensity = on ? 10 : 0
    haloMat.opacity = on ? (lowGpu ? 0.2 : 0.62) : 0
  }
  setStatus(cur); group.userData.setStatus = setStatus
  group.userData.animate = (t, dt, status, stormIntensity = 0) => {
    const st = status || cur; if (st !== cur) setStatus(st)
    const storm = THREE.MathUtils.clamp(Number(stormIntensity) || 0, 0, 1)
    const run = st === 'run'
    const rush = (run ? 1 : 0) + storm * (run ? 3.8 : 1.7)
    if (run) {
      const flick = 3.3 + 0.4 * Math.sin(t * 13) + 0.22 * Math.sin(t * 7.3)
      for (const g of glowMats) g.emissiveIntensity = lowGpu ? flick * 0.55 : flick
      haloMat.opacity = lowGpu ? 0.18 : 0.55 + 0.1 * Math.sin(t * 3)
      // 清洗刮环：每 12s 往复一次
      const ph = (t % 12) / 12, s = ph < 0.5 ? ph * 2 : 2 - ph * 2
      for (const w of wipers) {
        w.position.x = (s - 0.5) * (LAMP_L - 0.12)
        const rod = w.userData.t293d01Rod, start = -LAMP_L / 2 - 0.04
        rod.scale.y = Math.max(0.05, w.position.x - start)
        rod.position.x = (start + w.position.x) / 2
      }
    }
    if (rush > 0) {
      wUv.map.offset.x = (-t * 0.14 * rush) % 1
      wIn.map.offset.x = (-t * 0.1 * rush) % 1
      wF.map.offset.x = (-t * 0.3 * rush) % 1
      fallMat.map.offset.y = (t * 0.9 * rush) % 1
    }
    wPl.position.y = WL + storm * 0.12 + Math.sin(t * (1.7 + storm * 2.8)) * (0.004 + storm * 0.03)
    wInP.position.y = WL + 0.05 + storm * 0.14
    flume.position.y = FL + 0.55 + storm * 0.08
    if (st === 'fault' && lamps.red) lamps.red.material.emissiveIntensity = 0.6 + 0.6 * Math.abs(Math.sin(t * 5))
  }
  return group
}
