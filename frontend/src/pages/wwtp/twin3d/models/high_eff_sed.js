// 高效磁混凝沉淀池（Densadeg / 磁混凝高密度沉淀池）：
// 快速混合池（高速双层涡轮搅拌 + 防涡挡板 + 磁粉投加）→ 絮凝反应池（导流筒 + 提升式双层搅拌 + 折流挡板）→
// 预沉及斜管沉淀区（60°倾斜模块化蜂窝斜管填料 + 中心传动桁架浓缩刮泥机 + 不锈钢淹没集水槽）→ 出水总渠；
// +X 侧设备间（轻钢雨棚可去顶）：泥渣回流/剩余污泥双泵管廊 + 高梯度磁分离回收机 + PAM 三槽制备 + PAC 储罐与计量加药撬。
import * as THREE from 'three'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import { M } from '../core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../core/builder.js'
import { signalTower, applyLamps } from '../core/common.js'
import { C, P } from '../core/palette.js'

export const meta = {
  type: 'high_eff_sed',
  name: '高效沉淀池',
  refs: [
    '高效磁混凝沉淀池：快速混合池（PAC+磁粉投加）+ 絮凝推流池（导流筒+提升搅拌）+ 60°倾斜蜂窝斜管沉淀区 + 中心传动桁架浓缩刮泥机',
    '泥渣外循环与磁分离回收：转子泵双联管廊（污泥回流至混合/絮凝区 + 剩余污泥外排），高梯度磁分离滚筒回收磁粉',
    '工程尺度：双系列并联 31×16.4×7.2 m，走道配标准工业安全黄护栏与踢脚板',
  ],
  size: { w: 31, d: 16.4, h: 7.2 },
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

function flipGeo(g) {
  g = g.index ? g.toNonIndexed() : g
  const p = g.attributes.position, n = g.attributes.normal, uv = g.attributes.uv
  for (let i = 0; i < p.count; i += 3) for (const a of [p, n, uv]) {
    if (!a) continue
    const s = a.itemSize
    for (let k = 0; k < s; k++) { const t = a.array[(i + 1) * s + k]; a.array[(i + 1) * s + k] = a.array[(i + 2) * s + k]; a.array[(i + 2) * s + k] = t }
  }
  for (let i = 0; i < n.array.length; i++) n.array[i] = -n.array[i]
  return g
}

function ringWall(pb, r0, r1, y0, y1, mat, { seg = 40, a0 = 0, al = Math.PI * 2, top = true, cx = 0, cz = 0 } = {}) {
  const h = y1 - y0
  pb.add(new THREE.CylinderGeometry(r1, r1, h, seg, 1, true, a0, al), mat, cx, y0 + h / 2, cz)
  pb.add(flipGeo(new THREE.CylinderGeometry(r0, r0, h, seg, 1, true, a0, al)), mat, cx, y0 + h / 2, cz)
  if (top) pb.add(new THREE.RingGeometry(r0, r1, seg, 1, a0 - Math.PI / 2, al), mat, cx, y1, cz, -Math.PI / 2, 0, 0)
}

function waterTex(base = C.clarified, hi = 'rgba(255,255,255,0.2)', { lines = 80, size = 256, vortex = false } = {}) {
  const c = document.createElement('canvas'); c.width = c.height = size; const g = c.getContext('2d')
  g.fillStyle = base; g.fillRect(0, 0, size, size)
  let s = 7; const rnd = () => (s = (s * 9301 + 49297) % 233280) / 233280
  const wrap = (fn) => { for (const ox of [-size, 0, size]) for (const oy of [-size, 0, size]) fn(ox, oy) }
  for (let i = 0; i < 160; i++) {
    const x = rnd() * size, y = rnd() * size, r = 6 + rnd() * 20, light = rnd() > 0.5
    g.fillStyle = light ? 'rgba(255,255,255,0.035)' : 'rgba(0,20,30,0.04)'
    wrap((ox, oy) => { g.beginPath(); g.ellipse(x + ox, y + oy, r * 1.8, r, 0, 0, Math.PI * 2); g.fill() })
  }
  if (vortex) {
    // 混合/絮凝区螺旋波纹
    g.strokeStyle = hi; g.lineWidth = 1.6
    for (let k = 0; k < 4; k++) {
      g.beginPath()
      for (let a = 0; a < Math.PI * 5; a += 0.2) {
        const rr = 8 + a * 6.5, px = size / 2 + Math.cos(a + k * Math.PI / 2) * rr, py = size / 2 + Math.sin(a + k * Math.PI / 2) * rr
        if (a === 0) g.moveTo(px, py); else g.lineTo(px, py)
      }
      g.stroke()
    }
  } else {
    g.strokeStyle = hi; g.lineWidth = 1.3
    for (let i = 0; i < lines; i++) {
      const y = rnd() * size, x = rnd() * size, w = 8 + rnd() * 18
      wrap((ox, oy) => { g.beginPath(); g.moveTo(x + ox, y + oy); g.quadraticCurveTo(x + ox + w / 2, y + oy - 2.6, x + ox + w, y + oy); g.stroke() })
    }
  }
  const t = new THREE.CanvasTexture(c); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.colorSpace = THREE.SRGBColorSpace; t.anisotropy = 4; return t
}

function waterMat(base, opacity = 0.85, hi, vortex = false) {
  const map = waterTex(base, hi, { vortex })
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

function motor(pb, x, y, z, r, len, axis = 'x', mat = M.motorBlue) {
  const rx = axis === 'z' ? Math.PI / 2 : 0, rz = axis === 'x' ? Math.PI / 2 : 0
  pb.add(new THREE.CylinderGeometry(r, r, len, 20), mat, x, y, z, rx, 0, rz)
  for (let i = 0; i < 8; i++) {
    const a = i / 8 * Math.PI * 2, o = [Math.cos(a) * r, Math.sin(a) * r]
    if (axis === 'x') pb.boxC(len * 0.8, 0.02, 0.02, x, y + o[0], z + o[1], mat)
    else pb.boxC(0.02, 0.02, len * 0.8, x + o[1], y + o[0], z, mat)
  }
  const e = axis === 'x' ? [len / 2 + 0.02, 0, 0] : [0, 0, len / 2 + 0.02]
  pb.add(new THREE.CylinderGeometry(r * 1.02, r * 1.02, 0.05, 20), M.darkGray, x - e[0], y, z - e[2], rx, 0, rz)
  pb.boxC(r * 0.8, r * 0.5, r * 0.8, x, y + r + r * 0.2, z, mat)
}

// ───────── 斜管蜂窝纹理（带倾斜导流格栅质感） ─────────
function tubeTex() {
  const c = document.createElement('canvas'); c.width = c.height = 128; const g = c.getContext('2d')
  g.fillStyle = '#9bb8cc'; g.fillRect(0, 0, 128, 128)
  g.strokeStyle = '#3d5e78'; g.lineWidth = 2.2
  const r = 8, w = Math.sqrt(3) * r
  for (let row = -1; row < 128 / (1.5 * r) + 1; row++) for (let col = -1; col < 128 / w + 1; col++) {
    const cx = col * w + (row % 2 ? w / 2 : 0), cy = row * 1.5 * r
    g.beginPath()
    for (let k = 0; k < 6; k++) {
      const a = Math.PI / 6 + k * Math.PI / 3
      g[k ? 'lineTo' : 'moveTo'](cx + r * Math.cos(a), cy + r * Math.sin(a))
    }
    g.closePath(); g.stroke()
    g.fillStyle = 'rgba(22,48,70,0.45)'
    g.beginPath(); g.arc(cx, cy, r * 0.48, 0, Math.PI * 2); g.fill()
  }
  const t = new THREE.CanvasTexture(c); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.colorSpace = THREE.SRGBColorSpace; t.anisotropy = 4; return t
}

const H = 5.5, WL_BASE = 4.92, T = 0.3
const X0 = -15, XM = -12.5, XF = -5.2, XB = -4.0, XS = 4.0, XE = 5.3   // 分区边界
const ZW = 7.8
const TRAINS = [-3.9, 3.9]
const TW = 7.5

export function build(opts = {}) {
  const detail = !opts.lowGpu
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder()
  const C0 = M.concrete, CD = M.concreteDark
  const ss = std(P.stainless, 0.35, 0.35)      // 低金属度浅灰，无 envMap 下不发黑
  const peTank = std(P.pe, 0.58, 0.0)
  const pacBlue = M.pipeBlue
  const roofMat = new THREE.MeshStandardMaterial({ color: P.roofLight, roughness: 0.4, metalness: 0.25, transparent: true, opacity: 0.36, depthWrite: false, side: THREE.DoubleSide })

  // ── 底板 & 外墙 & 分区隔墙 ──
  pb.box(XE - X0 + 0.6, 0.3, 2 * ZW + 0.9, (X0 + XE) / 2, -0.15, 0, CD)
  pb.box(XE - X0 + 2 * T, H, T, (X0 + XE) / 2, 0, -ZW - T / 2, C0)
  pb.box(XE - X0 + 2 * T, H, T, (X0 + XE) / 2, 0, ZW + T / 2, C0)
  pb.box(T, H, 2 * ZW, X0 - T / 2, 0, 0, C0)
  pb.box(T, H, 2 * ZW, XE + T / 2, 0, 0, C0)
  // 中隔墙
  pb.box(XE - X0, H, 0.4, (X0 + XE) / 2, 0, 0, C0)
  // 各区隔墙
  pb.box(T, H, 2 * ZW, XM, 0, 0, C0)
  pb.box(T, WL_BASE - 0.32, 2 * ZW, XF, 0, 0, C0)            // 絮凝 → 预沉过流堰墙
  pb.box(T, H - 2.0, 2 * ZW, XB, 2.0, 0, C0)                 // 预沉稳流挡墙（底部过流）
  pb.box(T, H, 2 * ZW, XS, 0, 0, C0)                         // 沉淀区 | 出水渠
  // 墙顶压顶条 + 外墙分缝与壁柱
  for (const z of [-ZW - T / 2, ZW + T / 2]) pb.boxC(XE - X0 + 2 * T + 0.1, 0.12, T + 0.12, (X0 + XE) / 2, H + 0.06, z, CD)
  for (const x of [X0 - T / 2, XM, XS, XE + T / 2]) pb.boxC(T + 0.12, 0.12, 2 * ZW + 0.1, x, H + 0.06, 0, CD)
  for (let x = X0 + 2; x < XE; x += 3) for (const z of [-ZW - T - 0.005, ZW + T + 0.005]) {
    pb.boxC(0.04, H - 0.3, 0.02, x, H / 2, z, CD)
    pb.box(0.24, H - 0.2, 0.14, x, 0, z + Math.sign(z) * 0.07, C0)
  }

  // ── 快速混合池（配水渠 + 防涡挡板） ──
  const XMc = (X0 + XM) / 2
  for (const zc of TRAINS) {
    const s = Math.sign(zc), zm = s * 2.85
    pb.box(XM - X0, H, 0.25, XMc, 0, zc + s * 1.6, C0)
    const zch0 = zc + s * 1.72, zch1 = s * ZW
    pb.box(XM - X0, 0.06, Math.abs(zch1 - zch0), XMc, H - 0.06, (zch0 + zch1) / 2, M.grating)
    // 混合池内壁 4 块防涡竖向挡板（强化高速搅拌剪切）
    for (const [bx, bz] of [[X0 + 0.25, zm - 1.8], [X0 + 0.25, zm + 1.8], [XM - 0.25, zm - 1.8], [XM - 0.25, zm + 1.8]]) {
      pb.box(0.06, H - 0.8, 0.32, bx, 0.3, bz, ss)
    }
  }

  // ── 斜管沉淀区：60° 倾斜模块化蜂窝斜管填料 + 承托梁 + 不锈钢集水槽 ──
  const tt = tubeTex(); tt.repeat.set(3, 2)
  const tubeMat = new THREE.MeshStandardMaterial({ map: tt, roughness: 0.65, metalness: 0.05 })
  const modCount = 6, modX0 = XB + 0.55, modStep = (XS - XB - 1.1) / modCount
  const cellRows = detail ? 2 : 1, cellCols = detail ? 24 : 16
  const cellCount = TRAINS.length * modCount * cellRows * cellCols
  const tubeGeo = mergeGeometries([
    new THREE.CylinderGeometry(0.13, 0.13, 1.05, 6, 1, true).toNonIndexed(),
    flipGeo(new THREE.CylinderGeometry(0.117, 0.117, 1.05, 6, 1, true).toNonIndexed()),
  ])
  const tubeMesh = new THREE.InstancedMesh(tubeGeo, tubeMat, cellCount)
  tubeMesh.userData.noPick = true
  const tubeMatrix = new THREE.Matrix4(), tubePosition = new THREE.Vector3(), tubeQuaternion = new THREE.Quaternion().setFromEuler(new THREE.Euler(0, 0, -Math.PI / 6))
  let tubeIndex = 0
  for (const zc of TRAINS) {
    // 底部工字钢托架梁
    for (let i = 0; i <= modCount; i++) {
      const bx = modX0 + i * modStep - modStep * 0.5
      if (bx > XB + 0.25 && bx < XS - 0.25) pb.boxC(0.14, 0.22, TW - 0.3, bx, WL_BASE - 1.72, zc, ss)
    }
    for (const dz of [-TW / 2 + 0.3, 0, TW / 2 - 0.3]) pb.boxC(XS - XB - 0.6, 0.14, 0.12, (XB + XS) / 2, WL_BASE - 1.8, zc + dz, ss)
    // 6 排 60° 倾斜模块化蜂窝斜管单元
    for (let m = 0; m < modCount; m++) {
      const mx = modX0 + (m + 0.5) * modStep
      const my = WL_BASE - 1.18
      // 斜管束：轻量六角环形通道按 60° 排列为开口蜂窝，单一实例批次绘制。
      for (let row = 0; row < cellRows; row++) for (let col = 0; col < cellCols; col++) {
        const gx = mx + (row - (cellRows - 1) / 2) * 0.25
        const gz = zc - ((cellCols - 1) * 0.235) / 2 + col * 0.235 + (row % 2) * 0.11
        tubePosition.set(gx, my, gz)
        tubeMatrix.compose(tubePosition, tubeQuaternion, new THREE.Vector3(1, 1, 1))
        tubeMesh.setMatrixAt(tubeIndex++, tubeMatrix)
      }
      // 模块不锈钢压条边框（上/下/前/后边肋，强化模块化质感）
      for (const dz of [-TW / 2 + 0.25, 0, TW / 2 - 0.25]) pb.boxC(0.92, 0.06, 0.06, mx + 0.26, my + 0.46, zc + dz, ss)
      // 顶部压条抬到斜管出口上方，避免遮住六角孔口。
      pb.boxC(0.94, 0.04, TW - 0.42, mx + 0.26, my + 0.62, zc, ss)
      pb.boxC(0.94, 0.04, TW - 0.42, mx - 0.26, my - 0.46, zc, ss)
      // 斜管模块上下压条夹具与检修吊环，表现工程化模块化安装。
      if (detail) for (const dz of [-TW / 2 + 0.24, TW / 2 - 0.24]) {
        pb.boxC(0.08, 0.12, 0.08, mx - 0.32, my + 0.52, zc + dz, ss)
        pb.add(new THREE.TorusGeometry(0.07, 0.014, 5, 10), ss, mx, my + 0.62, zc + dz, Math.PI / 2, 0, 0)
      }
    }
    // 顶部不锈钢淹没孔集水槽（5 条/系列）
    for (let i = 0; i < 5; i++) {
      const z = zc - TW / 2 + 0.75 + i * (TW - 1.5) / 4
      pb.boxC(XS - XB - 0.4, 0.46, 0.38, (XB + XS) / 2 + 0.2, WL_BASE - 0.06, z, ss)
      // 锯齿溢流压条与淹没孔
      pb.boxC(XS - XB - 0.4, 0.04, 0.42, (XB + XS) / 2 + 0.2, WL_BASE + 0.18, z, ss)
      for (let k = 0; k < 12; k++) for (const sz of [-1, 1]) pb.cyl(0.032, 0.014, XB + 0.6 + k * 0.62, WL_BASE - 0.02, z + sz * 0.195, M.darkGray, 8, Math.PI / 2, 0, 0)
    }
  }
  tubeMesh.count = tubeIndex
  group.add(tubeMesh)
  // 出水渠末端出水管 + 流量计
  pipeRun(pb, [[XE + T, 3.2, -2.5], [XE + 1.6, 3.2, -2.5], [XE + 1.6, 0.6, -2.5], [XE + 1.6, 0.6, -ZW - 1.2]], 0.35, M.pipeGray, 18)
  flange(pb, [XE + 0.8, 3.2, -2.5], 'x', 0.47, ss, 0.08)
  // 进水管（-X 端）+ 电动进水阀
  const equip = []
  for (const [ti, zc] of TRAINS.entries()) {
    const z = zc + Math.sign(zc) * 2.8
    pipeRun(pb, [[X0 - 3.2, 0.6, z], [X0 - 1.3, 0.6, z], [X0 - 1.3, 3.6, z], [X0 - T, 3.6, z]], 0.3, M.pipeGray, 16)
    const vg = new THREE.Group(); vg.name = `${ti + 1}#进水电动阀`
    const vp = new PartBuilder(); valve(vp, [X0 - 2.3, 0.6, z], 'x', 0.3, M.pipeBlue, M.motorBlue); vp.build(vg)
    group.add(vg)
    equip.push({ key: `inlet-valve-${ti + 1}`, category: '阀门', object: vg, label: vg.name })
  }

  // ── 走道板 & 强化黄色安全护栏 ──
  const WY = H
  // 中隔墙走道 + 黄色护栏
  pb.box(XS - X0, 0.06, 1.3, (X0 + XS) / 2, WY, 0, M.grating)
  railLine(pb, X0, -0.65, XS, -0.65, WY)
  railLine(pb, X0, 0.65, XS, 0.65, WY)
  // 外侧墙走道（+Z 操作面 / -Z 巡检侧）
  for (const s of [-1, 1]) {
    pb.box(XE - X0 + 0.6, 0.06, 1.1, (X0 + XE) / 2, WY, s * (ZW + T + 0.55), M.grating)
    for (let x = X0; x <= XE; x += 2.5) pb.boxC(0.15, 0.3, 1.0, x, WY - 0.15, s * (ZW + T + 0.5), M.steel)
    railLine(pb, X0 - T, s * (ZW + T + 1.1), XE + T, s * (ZW + T + 1.1), WY)
    railLine(pb, X0 - T, s * ZW, XE + T, s * ZW, WY, { toe: false })
  }
  // 横向跨桥走道（混合|絮凝、出水渠）
  for (const x of [XM, XS + 0.65]) {
    pb.box(1.0, 0.06, 2 * ZW, x, WY, 0, M.grating)
    railLine(pb, x - 0.5, -ZW, x - 0.5, ZW, WY)
    railLine(pb, x + 0.5, -ZW, x + 0.5, ZW, WY)
  }
  // 钢梯（+Z 侧）
  const run = stairs(pb, -10.5, ZW + T + 2.1, WY, 1.1, M.grating, { dir: 1, axis: 'x' })
  pb.box(1.2, 0.06, 1.3, -10.5 + run + 0.6, WY, ZW + T + 1.9, M.grating)
  railLine(pb, -10.5 + run, ZW + T + 2.55, -10.5 + run + 1.2, ZW + T + 2.55, WY)

  // ── 絮凝导流筒 + 折流挡板 + 搅拌桥 + 刮泥桥 ──
  const XFc = (XM + XF) / 2, XSc = (XB + XS) / 2
  // 高位投药平台与滴液托盘、计量支管支架，接通外侧巡检走道。
  if (detail) pb.boxC(2.5, 0.12, 2 * ZW + 1, XM + 1.5, H + 0.4, 0, M.grating)
  if (detail) for (const x of [XM + 0.25, XM + 2.75]) {
    railLine(pb, x, -ZW - 0.4, x, -0.75, H + 0.46)
    railLine(pb, x, 0.75, x, ZW + 0.4, H + 0.46)
  }
  if (detail) for (const zc of TRAINS) {
    pb.boxC(0.7, 0.04, 0.5, XM + 1.5, H + 0.49, zc, ss)
    pb.boxC(0.04, 0.7, 0.04, XM + 1.5, H + 0.85, zc - 0.3, ss)
  }
  for (const zc of TRAINS) {
    // 导流筒（不锈钢 + 底部锥形扩口 + 稳流消能格栅）
    ringWall(pb, 1.35, 1.42, 1.0, WL_BASE - 0.55, ss, { seg: 40, cx: XFc, cz: zc })
    pb.add(new THREE.CylinderGeometry(1.42, 2.15, 0.85, 40, 1, true), ss, XFc, 0.58, zc)
    for (let k = 0; k < 4; k++) { const a = k * Math.PI / 2; pb.boxC(0.05, 1.2, 0.55, XFc + Math.cos(a) * 1.25, WL_BASE - 1.35, zc + Math.sin(a) * 1.25, ss, 0, -a, 0) }
    // 絮凝区池壁折流挡板
    for (const bx of [XM + 1.3, XF - 1.3]) for (const dz of [-TW / 2 + 0.2, TW / 2 - 0.2]) pb.box(0.08, H - 0.9, 0.45, bx, 0.3, zc + dz, C0)
    // 絮凝搅拌工作桥 + 黄色护栏
    for (const dz of [-0.75, 0.75]) pb.boxC(XF - XM, 0.36, 0.18, XFc, H + 0.18, zc + dz, M.steel)
    pb.boxC(2.0, 0.06, 1.7, XFc, H + 0.37, zc, M.grating)
    pb.boxC(XF - XM, 0.06, 1.3, XFc, H + 0.37, zc, M.grating)
    railLine(pb, XM + 0.2, zc - 0.72, XF - 0.2, zc - 0.72, H + 0.4)
    railLine(pb, XM + 0.2, zc + 0.72, XF - 0.2, zc + 0.72, H + 0.4)
    // 混合池工作桥 + 黄色护栏
    const zm = Math.sign(zc) * 2.85
    for (const dz of [-0.55, 0.55]) pb.boxC(XM - X0, 0.3, 0.15, XMc, H + 0.15, zm + dz, M.steel)
    pb.boxC(1.6, 0.06, 1.3, XMc, H + 0.31, zm, M.grating)
    railLine(pb, X0 + 0.2, zm - 0.6, XM - 0.2, zm - 0.6, H + 0.34)
    railLine(pb, X0 + 0.2, zm + 0.6, XM - 0.2, zm + 0.6, H + 0.34)
    // 刮泥机工作桥（跨沉淀区）+ 黄色护栏
    for (const dx of [-0.6, 0.6]) pb.boxC(0.2, 0.4, TW + 0.3, XSc + dx, H + 0.2, zc, M.steel)
    pb.boxC(1.4, 0.06, TW + 0.3, XSc, H + 0.42, zc, M.grating)
    railLine(pb, XSc - 0.7, zc - TW / 2, XSc - 0.7, zc + TW / 2, H + 0.45, { step: 1.8 })
    railLine(pb, XSc + 0.7, zc - TW / 2, XSc + 0.7, zc + TW / 2, H + 0.45, { step: 1.8 })
    // 中心锥形集泥斗
    pb.add(new THREE.CylinderGeometry(1.3, 0.42, 0.85, 24, 1, true), CD, XSc, 0.42, zc, Math.PI, 0, 0)
  }

  // ── +X 侧设备区（双泵管廊 + 磁分离回收 + 加药区，轻钢雨棚可去顶） ──
  const ep = new PartBuilder()
  const enclosure = new THREE.Group(); enclosure.name = 'enclosure'; enclosure.userData.enclosure = true; group.add(enclosure)
  const EX0 = XE + 1.2, EX1 = 15.2
  pb.box(EX1 - EX0, 0.2, 2 * ZW, (EX0 + EX1) / 2, 0, 0, M.concreteLight)
  for (const x of [EX0 + 0.2, (EX0 + EX1) / 2, EX1 - 0.2]) for (const z of [-ZW + 0.3, 0, ZW - 0.3]) ep.box(0.25, 5.4, 0.25, x, 0.2, z, M.steel)
  for (const z of [-ZW + 0.3, 0, ZW - 0.3]) ep.boxC(EX1 - EX0, 0.3, 0.2, (EX0 + EX1) / 2, 5.75, z, M.steel)
  for (const x of [EX0 + 0.2, (EX0 + EX1) / 2, EX1 - 0.2]) ep.boxC(0.2, 0.3, 2 * ZW - 0.4, x, 5.75, 0, M.steel)
  ep.build(enclosure)

  // 泥渣回流 / 剩余污泥双泵管廊（4 台转子泵 + 吸排阀组 + 架空双联管廊）
  const pumps = []
  const PX = EX0 + 1.6
  const pumpZ = [-6.0, -3.8, 1.8, 4.0]
  const wasteMat = M.darkGray
  pumpZ.forEach((z, idx) => {
    const isWaste = idx % 2 === 1
    const pMat = isWaste ? wasteMat : M.pipeBrown
    pb.box(2.3, 0.26, 0.95, PX + 0.4, 0.2, z, M.concreteDark)
    pb.boxC(2.1, 0.1, 0.74, PX + 0.4, 0.51, z, M.darkGray)
    motor(pb, PX + 1.02, 0.86, z, 0.24, 0.62, 'x', M.motorBlue)
    pb.boxC(0.46, 0.42, 0.46, PX + 0.4, 0.82, z, M.darkGray)             // 减速箱
    pb.add(roundedBoxGeo(0.72, 0.64, 0.56, 0.12), M.steel, PX - 0.3, 0.88, z)
    // 吸入口管 + 手动闸阀 + 压力表
    pipeRun(pb, [[PX - 0.3, 0.88, z], [PX - 1.05, 0.88, z]], 0.11, pMat, 10)
    valve(pb, [PX - 0.78, 0.88, z], 'x', 0.1, pMat, M.red, { act: 'wheel' })
    // 排出口立管 + 止回/电动蝶阀 → 双联管廊
    const colY = isWaste ? 2.85 : 2.35
    pipeRun(pb, [[PX - 0.3, 1.2, z], [PX - 0.3, colY, z]], 0.1, pMat, 10)
    valve(pb, [PX - 0.3, 1.78, z], 'y', 0.1, pMat, M.motorBlue, { act: 'box' })
    pb.cyl(0.08, 0.04, PX - 0.3, 2.15, z + 0.14, M.ivory, 12, Math.PI / 2, 0, 0) // 压力表
    pumps.push(new THREE.Vector3(PX + 0.55, 0.86, z))
  })
  // 管廊支架（龙门架）
  for (const z of [-6.4, -2.5, 1.0, 4.6]) {
    pb.box(0.14, 3.0, 0.14, PX - 0.65, 0.2, z, M.steel)
    pb.box(0.14, 3.0, 0.14, PX + 0.05, 0.2, z, M.steel)
    pb.boxC(0.9, 0.14, 0.14, PX - 0.3, 3.1, z, M.steel)
  }
  // 泥斗 → 吸泥总管
  for (const zc of TRAINS) {
    pipeRun(pb, [[XSc, 0.35, zc], [XE + 0.5, 0.35, zc], [PX - 1.05, 0.35, zc - 0.8 * Math.sign(zc)], [PX - 1.05, 0.88, zc - 0.8 * Math.sign(zc)]], 0.12, M.pipeBrown, 10)
  }
  // 回流污泥管廊（2.35m 高，送回絮凝/混合池）+ 剩余污泥总管廊（2.85m 高，外排）
  pipeRun(pb, [[PX - 0.3, 2.35, -6.3], [PX - 0.3, 2.35, 6.3]], 0.12, M.pipeBrown, 10)
  pipeRun(pb, [[PX - 0.1, 2.85, -6.3], [PX - 0.1, 2.85, 6.3], [PX - 0.1, 0.55, 6.3], [PX + 1.5, 0.55, 6.3]], 0.12, wasteMat, 10)
  for (const zc of TRAINS) {
    const zs = Math.sign(zc) * 6.3
    pipeRun(pb, [[PX - 0.3, 2.35, zs], [XE + 0.3, 2.35, zs], [XE + 0.3, H + 0.9, zs], [XFc + 1.0, H + 0.9, zs], [XFc + 1.0, WL_BASE - 0.3, zs]], 0.1, M.pipeBrown, 10)
  }

  // 高梯度磁分离机（磁粉回收装置，位于 PX 东侧）
  const magX = EX1 - 2.3, magZ = -0.2
  pb.box(2.1, 0.24, 1.3, magX, 0.2, magZ, M.concreteDark)
  const magGroup = new THREE.Group(); magGroup.name = '高梯度磁分离机'
  {
    const mp = new PartBuilder()
    mp.box(1.9, 0.95, 1.1, magX, 0.44, magZ, M.steel)
    mp.cyl(0.42, 1.25, magX - 0.15, 1.48, magZ, ss, 20, Math.PI / 2, 0, 0)         // 磁鼓滚筒
    mp.cyl(0.22, 0.45, magX + 0.55, 1.48, magZ, M.motorBlue, 16, 0, 0, Math.PI / 2)
    mp.box(0.55, 0.7, 0.55, magX - 0.7, 1.39, magZ, M.ivory)                        // 磁粉料斗
    mp.build(magGroup)
  }
  group.add(magGroup)
  equip.push({ key: 'mag-separator', category: '加药装置', object: magGroup, label: '高梯度磁分离机' })
  // 磁粉/污泥旁路管
  pipeRun(pb, [[PX - 0.3, 2.35, -0.2], [magX - 0.15, 2.35, -0.2], [magX - 0.15, 1.9, -0.2]], 0.07, M.pipeBlue, 8)
  pipeRun(pb, [[magX - 0.7, 2.09, magZ], [magX - 0.7, H + 1.55, magZ], [XMc - 0.5, H + 1.55, magZ], [XMc - 0.5, WL_BASE - 0.2, -2.85]], 0.04, M.pipeBlue, 6)
  pipe(pb, [XMc - 0.5, H + 1.55, magZ], [XMc - 0.5, H + 1.55, 2.85], 0.04, M.pipeBlue, 6)
  pipe(pb, [XMc - 0.5, H + 1.55, 2.85], [XMc - 0.5, WL_BASE - 0.2, 2.85], 0.04, M.pipeBlue, 6)

  // PAM 制备装置（三槽式）
  const pamX = EX1 - 2.3, pamZ = 4.2
  pb.box(3.6, 1.6, 1.3, pamX, 0.2, pamZ, M.ivory)
  for (let i = 0; i < 3; i++) {
    const x = pamX - 1.2 + i * 1.2
    pb.box(0.5, 0.06, 0.5, x, 1.8, pamZ, M.steel)
    pb.cyl(0.13, 0.4, x, 2.05, pamZ, M.motorBlue, 16)
    pb.cyl(0.1, 0.12, x, 2.31, pamZ, M.darkGray, 16)
  }
  pb.boxC(0.6, 0.8, 0.6, pamX + 2.2, 1.2, pamZ, M.steel)
  pb.add(new THREE.CylinderGeometry(0.35, 0.1, 0.5, 16), M.steel, pamX + 2.2, 1.85, pamZ)
  plate(group, 'PAM 制备装置', pamX, 1.2, pamZ + 0.66, 1.8, 0.32, 0)

  // PAC 储罐（立式 PE 罐 + 围堰）
  const pacX = EX1 - 2.0, pacZ = -4.6
  pb.box(3.4, 0.4, 3.4, pacX, 0.2, pacZ, M.concreteDark)
  ringWall(pb, 1.6, 1.7, 0.2, 0.9, CD, { seg: 4, a0: Math.PI / 4, cx: pacX, cz: pacZ })
  pb.cyl(1.2, 3.6, pacX, 2.4, pacZ, peTank, 28)
  pb.add(new THREE.SphereGeometry(1.2, 28, 10, 0, Math.PI * 2, 0, Math.PI / 2), peTank, pacX, 4.2, pacZ, 0, 0, 0, 1, 0.3, 1)
  for (let i = 0; i < 4; i++) pb.add(new THREE.TorusGeometry(1.21, 0.03, 6, 32), pacBlue, pacX, 1.2 + i * 0.85, pacZ, Math.PI / 2, 0, 0)
  pb.boxC(0.08, 3.2, 0.08, pacX + 1.25, 2.4, pacZ, ss)
  plate(group, 'PAC 储罐', pacX, 3.0, pacZ + 1.22, 1.1, 0.36, 0)

  // 加药计量泵撬
  const dsX = EX1 - 4.8, dsZ = -2.2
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
  for (const zc of TRAINS) {
    pipeRun(pb, [[dsX - 0.6, 1.45, dsZ - 0.45], [dsX - 0.6, H + 1.2, dsZ - 0.45], [XE + 0.2, H + 1.2, zc * 0.3], [XMc + 0.4, H + 1.2, zc * 0.3], [XMc + 0.4, H + 1.2, Math.sign(zc) * 2.2], [XMc + 0.4, WL_BASE - 0.2, Math.sign(zc) * 2.2]], 0.035, M.pipeYellow, 6)
    pipeRun(pb, [[dsX + 0.6, 1.45, dsZ - 0.45], [dsX + 0.6, H + 1.4, dsZ - 0.45], [XE + 0.2, H + 1.4, zc * 0.3 + 0.2], [XFc - 0.6, H + 1.4, zc * 0.3 + 0.2], [XFc - 0.6, H + 1.4, zc - 0.6], [XFc - 0.6, WL_BASE - 0.2, zc - 0.6]], 0.035, M.pipeGreen, 6)
  }

  // 控制柜 + 三色信号灯 + 屋顶标记
  const lamps = controlBox(pb, group, EX0 + 0.8, 0.2, ZW - 0.9, Math.PI / 2, { w: 1.6, h: 2.0, d: 0.5, legs: false })
  const roofGroup = new THREE.Group(); roofGroup.name = 'roof'; roofGroup.userData.roof = true
  const roof = new THREE.Mesh(new THREE.BoxGeometry(EX1 - EX0 + 0.6, 0.06, 2 * ZW + 0.6), roofMat)
  roof.position.set((EX0 + EX1) / 2, 5.95, 0); roof.renderOrder = 3; roofGroup.add(roof); group.add(roofGroup)

  // 泵轴 & 计量泵头（InstancedMesh）
  const _o = new THREE.Object3D()
  const pumpIM = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.07, 0.07, 0.22, 10), M.chrome.clone(), pumps.length)
  const doseIM = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.11, 0.11, 0.06, 16), M.ivory.clone(), dosers.length)
  pumpIM.name = '污泥泵组'; doseIM.name = '加药计量泵'
  group.add(pumpIM, doseIM)
  const placeInst = (t, run, storm = 0) => {
    const spd = 1 + storm * 0.9
    pumps.forEach((p, i) => { _o.position.copy(p); _o.rotation.set(run ? t * 20 * spd : 0, 0, Math.PI / 2, 'ZXY'); _o.scale.set(1, 1, 1); _o.updateMatrix(); pumpIM.setMatrixAt(i, _o.matrix) })
    dosers.forEach((p, i) => { _o.position.copy(p); _o.rotation.set(Math.PI / 2, 0, 0); _o.scale.set(1, run ? 1 + 0.55 * Math.max(0, Math.sin(t * 6 * spd + i)) : 1, 1); _o.updateMatrix(); doseIM.setMatrixAt(i, _o.matrix) })
    pumpIM.instanceMatrix.needsUpdate = true; doseIM.instanceMatrix.needsUpdate = true
  }
  placeInst(0, false, 0)

  // ── 水面（混合螺旋涡纹 / 絮凝波动 / 澄清斜管透视） ──
  const wMix = waterMat(C.influent, 0.9, 'rgba(255,250,220,0.28)', true); wMix.map.repeat.set(1, 1)
  const wFloc = waterMat(C.influentDeep, 0.88, 'rgba(230,220,190,0.28)', true); wFloc.map.repeat.set(1.5, 1.5)
  const wClr = waterMat(C.clarified, 0.36, 'rgba(210,248,255,0.26)', false); wClr.map.repeat.set(3, 3)
  const wPb = { mix: [], floc: [], clr: [] }
  for (const zc of TRAINS) {
    const s = Math.sign(zc)
    wPb.mix.push([XM - X0 - 0.3, 5.2, XMc, s * 2.85])
    wPb.floc.push([XF - XM - 0.3, TW, XFc, zc])
    wPb.clr.push([XS - XF - 0.3, TW, (XF + XS) / 2, zc])
  }
  wPb.clr.push([XE - XS - 0.3, 2 * ZW - 0.4, (XS + XE) / 2, 0])
  const mkWater = (list, mat, y) => {
    const geos = list.map(([w, d, x, z]) => { const g = new THREE.PlaneGeometry(w, d); g.rotateX(-Math.PI / 2); g.translate(x, y, z); return g })
    const geo = geos.length > 1 ? (() => { const p = new PartBuilder(); geos.forEach(g => p.add(g, mat)); const g2 = new THREE.Group(); p.build(g2, { cloneMaterials: false, shadow: false }); return g2.children[0].geometry })() : geos[0]
    const m = new THREE.Mesh(geo, mat); m.renderOrder = 2; m.userData.noPick = true; group.add(m); return m
  }
  const mMix = mkWater(wPb.mix, wMix, WL_BASE)
  const mFloc = mkWater(wPb.floc, wFloc, WL_BASE)
  const mClr = mkWater(wPb.clr, wClr, WL_BASE)

  // ── 运动部件：双层高速混合搅拌器、提升絮凝搅拌器、中心传动空间桁架刮泥机 ──
  const rot = []
  const mkRotor = (name, buildFn, x, z, w, key, cat) => {
    const g = new THREE.Group(); g.name = name; const p = new PartBuilder(); buildFn(p); p.build(g); g.position.set(x, 0, z); group.add(g)
    // 仅轴与叶轮旋转，机壳和减速箱保留在设备交互组内静止。
    const rotor = new THREE.Group()
    for (const child of [...g.children]) if (child.material.color.equals(ss.color)) rotor.add(child)
    g.add(rotor); rot.push([rotor, w]); equip.push({ key, category: cat, object: g, label: name })
  }
  TRAINS.forEach((zc, ti) => {
    const no = ti + 1, s = Math.sign(zc), zm = s * 2.85
    // 黄色联轴器安全护笼和立式电机散热筋，静态合批。
    if (detail) for (const [mx, mz] of [[XMc, zm], [XFc, zc]]) {
      for (let k = 0; k < 12; k++) {
        const a = k * Math.PI / 6
        pb.boxC(0.025, 0.32, 0.025, mx + Math.cos(a) * 0.36, H + 0.55, mz + Math.sin(a) * 0.36, M.railing)
        pb.boxC(0.025, 0.45, 0.025, mx + Math.cos(a) * 0.27, H + 1.03, mz + Math.sin(a) * 0.27, M.motorBlue)
      }
      pb.add(new THREE.TorusGeometry(0.36, 0.025, 6, 20), M.railing, mx, H + 0.72, mz, Math.PI / 2)
    }
    // 1) 强化混合高速搅拌器（带机座、散热立式电机、联轴器罩、双层高速涡轮桨）
    pb.boxC(0.75, 0.25, 0.75, XMc, H + 0.44, zm, M.darkGray)
    mkRotor(`${no}#快速混合搅拌机`, (p) => {
      p.cyl(0.26, 0.62, 0, H + 0.85, 0, M.motorBlue, 20)
      p.cyl(0.32, 0.26, 0, H + 1.24, 0, M.motorBlue, 20)
      p.cyl(0.22, 0.2, 0, H + 1.48, 0, M.motorBlue, 20)
      p.cyl(0.14, 0.24, 0, H + 0.45, 0, ss, 14) // 联轴器护罩
      p.cyl(0.055, H - 0.8, 0, (H + 0.8) / 2 + 0.2, 0, ss, 10)
      // 下层 4 叶斜叶涡轮
      for (let k = 0; k < 4; k++) p.add(new THREE.BoxGeometry(0.62, 0.045, 0.18), ss, Math.cos(k * Math.PI / 2) * 0.34, 1.15, Math.sin(k * Math.PI / 2) * 0.34, 0.55, -k * Math.PI / 2, 0)
      p.cyl(0.16, 0.22, 0, 1.15, 0, ss, 12)
      // 上层 3 叶轴流推流桨
      for (let k = 0; k < 3; k++) p.add(new THREE.BoxGeometry(0.54, 0.04, 0.15), ss, Math.cos(k * 2.094) * 0.29, 2.75, Math.sin(k * 2.094) * 0.29, 0.4, -k * 2.094, 0)
    }, XMc, zm, 8.5, `mixer-${no}`, '搅拌器')

    // 2) 絮凝搅拌机（偏置电机 + 大直径双层提升叶轮）
    pb.box(0.95, 0.36, 0.95, XFc, H + 0.4, zc, M.darkGray)
    motor(pb, XFc + 0.64, H + 1.02, zc, 0.18, 0.52, 'x', M.motorBlue)
    mkRotor(`${no}#絮凝搅拌机`, (p) => {
      p.cyl(0.34, 0.72, 0, H + 1.12, 0, M.motorBlue, 20)
      p.cyl(0.26, 0.16, 0, H + 1.54, 0, M.motorBlue, 20)
      p.cyl(0.085, H - 1.4, 0, (H + 1.4) / 2 + 0.2, 0, ss, 12)
      // 下层大直径 4 叶提升桨
      for (let k = 0; k < 4; k++) p.add(new THREE.BoxGeometry(1.18, 0.055, 0.4), ss, Math.cos(k * Math.PI / 2) * 0.62, 1.85, Math.sin(k * Math.PI / 2) * 0.62, 0.38, -k * Math.PI / 2, 0)
      p.cyl(0.2, 0.32, 0, 1.85, 0, ss, 12)
      // 上层辅助推流桨
      for (let k = 0; k < 4; k++) p.add(new THREE.BoxGeometry(0.95, 0.05, 0.32), ss, Math.cos(k * Math.PI / 2 + 0.4) * 0.5, 3.2, Math.sin(k * Math.PI / 2 + 0.4) * 0.5, 0.35, -(k * Math.PI / 2 + 0.4), 0)
    }, XFc, zc, 1.6, `flocculator-${no}`, '搅拌器')

    // 3) 中心传动浓缩刮泥机（空间钢桁架旋转臂 + 对数刮泥板 + 竖向浓缩栅条）
    pb.cyl(0.62, 0.32, XSc, H + 0.6, zc, M.darkGray, 24)
    motor(pb, XSc + 0.72, H + 0.96, zc, 0.16, 0.46, 'x', M.motorBlue)
    mkRotor(`${no}#中心传动浓缩刮泥机`, (p) => {
      p.cyl(0.52, 0.42, 0, H + 0.96, 0, M.motorBlue, 24)
      p.cyl(0.36, 0.26, 0, H + 1.28, 0, M.motorBlue, 24)
      p.cyl(0.14, H - 0.35, 0, (H + 0.35) / 2 + 0.2, 0, ss, 14) // 主驱动竖轴
      for (const sg of [-1, 1]) {
        // 空间桁架上下弦杆（前/后双片桁架平面形成立体桁架臂）
        for (const dz of [-0.16, 0.16]) {
          p.boxC(3.3, 0.07, 0.07, sg * 1.75, 0.62, dz, ss, 0, 0, sg * 0.06)
          p.boxC(3.2, 0.07, 0.07, sg * 1.7, 1.55, dz, ss)
          for (let k = 0; k < 5; k++) {
            const kx = sg * (0.45 + k * 0.68)
            p.boxC(0.055, 0.95, 0.055, kx, 1.08, dz, ss) // 桁架竖杆
            if (k < 4) pipe(p, [kx, 0.62, dz], [kx + sg * 0.68, 1.55, dz], 0.025, ss, 6) // 桁架斜腹杆
          }
        }
        // 桁架横联杆
        for (let k = 0; k < 5; k++) p.boxC(0.055, 0.055, 0.36, sg * (0.45 + k * 0.68), 1.55, 0, ss)
        // 底部对数斜置刮泥板
        for (let k = 0; k < 5; k++) p.add(new THREE.BoxGeometry(0.62, 0.28, 0.035), ss, sg * (0.58 + k * 0.64), 0.36, 0, 0, sg * 0.52, 0)
        // 竖向浓缩栅条（6 根/侧，提升污泥浓缩效果）
        for (let k = 0; k < 6; k++) p.boxC(0.045, 2.2, 0.045, sg * (0.42 + k * 0.5), 1.75, 0.18, ss)
      }
    }, XSc, zc, 0.14, `scraper-${no}`, '刮泥机')
  })

  pb.build(group)
  equip.push({ key: 'sludge-pumps', category: '水泵', object: pumpIM, label: '污泥回流/剩余泵组' })
  equip.push({ key: 'pam-unit', category: '加药装置', object: group, label: 'PAM 制备装置' })
  equip.push({ key: 'dosing-pumps', category: '加药泵', object: doseIM, label: '加药计量泵撬' })

  plate(group, '高效磁混凝沉淀池', (X0 + XS) / 2, 3.6, ZW + T + 0.02, 5.2, 0.9, 0)

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(-4, 8.4, 0)
  group.userData.equip = equip
  let cur = opts.status || 'run'
  const setStatus = (st) => { cur = st; applyLamps(lamps, st) }
  setStatus(cur); group.userData.setStatus = setStatus

  let curWL = WL_BASE
  group.userData.animate = (t, dt, status, stormIntensity = 0) => {
    const st = status || cur; if (st !== cur) setStatus(st)
    const storm = Math.max(0, Math.min(1, Number(stormIntensity) || 0))
    const run = st === 'run'
    const boost = 1 + storm * 0.85

    // 暴雨工况液位略抬升（保持在池高 H=5.5 内，不穿出走道）
    const targetWL = WL_BASE + (run ? storm * 0.16 : 0)
    curWL += (targetWL - curWL) * Math.min(1, dt * 2.5)
    const dy = curWL - WL_BASE
    mMix.position.y = dy; mFloc.position.y = dy; mClr.position.y = dy

    if (run) {
      for (const [o, w] of rot) o.rotation.y += w * boost * dt
      placeInst(t, true, storm)
      wMix.map.rotation = t * 0.65 * boost; wMix.map.center.set(0.5, 0.5)
      wFloc.map.rotation = t * 0.18 * boost; wFloc.map.center.set(0.5, 0.5)
      wClr.map.offset.x = (t * 0.012 * (1 + storm * 1.4)) % 1
    } else {
      placeInst(t, false, 0)
    }
    if (st === 'fault' && lamps.red) lamps.red.material.emissiveIntensity = 0.6 + 0.6 * Math.abs(Math.sin(t * 5))
  }
  return group
}
