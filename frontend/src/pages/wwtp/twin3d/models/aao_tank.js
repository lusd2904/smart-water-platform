// AAO 生物池（厌氧-缺氧-好氧）· 多廊道矩形池
// 结构参考：HJ 576-2010《厌氧-缺氧-好氧活性污泥法污水处理工程技术规范》、改良 AAO 生化池设计图（走道板/栏杆/曝气管安装大样/出水堰）
// 本文件同时导出生物池通用工具（栏杆、走道、管道、潜水搅拌器、曝气气泡场、水面），供 ifas_tank / ags_reactor / mbr_tank 复用。
// T28-45：倒角防水压顶、黄栏杆格栅栈桥、厌氧→好氧水面渐变与微泡浮沫；animate(t, dt, status, stormIntensity=0) 暴雨时抬高进水溢流堰并加强曝气翻腾。
import * as THREE from 'three'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import { M, lampMat, statusColor } from '../core/materials.js'
import { PartBuilder } from '../core/builder.js'
import { C, P } from '../core/palette.js'

export const meta = {
  type: 'aao_tank',
  name: 'AAO 生物池',
  refs: [
    'HJ 576-2010 厌氧-缺氧-好氧活性污泥法污水处理工程技术规范 https://www.mee.gov.cn/ywgz/fgbz/bz/bzwb/other/hjbhgc/201010/W020130204569098080889.pdf',
    '改良 AAO 生化池：预缺氧/厌氧/缺氧/好氧分区、潜水搅拌器、混合液回流泵（给水排水 2023）https://jsjs1982.com/upload/portal/20231103/21dd6a4316c6f83155bc785e93f25ed1.pdf',
    'A2/O 生化池设计计算：廊道 6 条×10m、盘式微孔曝气器距池底 0.2m、供风干管/支管 https://faveira.com/doc/ZBb4E3kpCbp',
    '活性污泥生化池平面布置：配水渠淹没堰、推流器避让曝气区、走道板与楼梯 http://www.cnmhg.com/Industry-Information/6a00e90e03382c534830bd18b171c3ea.html',
    '推流式潜水搅拌机 φ2500 30rpm 带起吊架（环评设备表）https://www.nkjx.gov.cn/nkqxxgk/spjhjyxpj/202403/0993ff5e0cb04ebbad3ed4b06a3f01f3/files/93f5c134fc624e0f92c2412d45497af9.pdf',
  ],
  size: { w: 60, d: 36, h: 7.4 },
}

// ====================================================================
// 通用工具（导出）
// ====================================================================
export function rng(seed = 1) {
  let s = (seed * 2654435761) >>> 0 || 1
  return () => { s ^= s << 13; s >>>= 0; s ^= s >>> 17; s ^= s << 5; s >>>= 0; return s / 4294967296 }
}
export function canvasTex(w, h, draw, srgb = true) {
  const c = document.createElement('canvas'); c.width = w; c.height = h
  draw(c.getContext('2d'), w, h)
  const t = new THREE.CanvasTexture(c)
  t.wrapS = t.wrapT = THREE.RepeatWrapping
  if (srgb) t.colorSpace = THREE.SRGBColorSpace
  t.anisotropy = 4
  return t
}
// 盒子：UV 按世界尺寸平铺（tile 米一格）
export function uvBox(w, h, d, tile = 3) {
  const g = new THREE.BoxGeometry(w, h, d), uv = g.attributes.uv
  const dims = [[d, h], [d, h], [w, d], [w, d], [w, h], [w, h]]
  for (let f = 0; f < 6; f++) for (let k = 0; k < 4; k++) {
    const i = f * 4 + k; uv.setXY(i, uv.getX(i) * dims[f][0] / tile, uv.getY(i) * dims[f][1] / tile)
  }
  return g
}
export function wall(pb, w, h, d, x, y, z, mat, tile = 3) { pb.add(uvBox(w, h, d, tile), mat, x, y + h / 2, z) }

let _mats
// 水务生物池通用材质（模块级单例，PartBuilder 会按模型克隆）
export function bioMats() {
  if (_mats) return _mats
  const R = rng(11)
  const conc = canvasTex(256, 256, (g, w, h) => {
    g.fillStyle = C.concreteLight; g.fillRect(0, 0, w, h)
    for (let i = 0; i < 2600; i++) { const v = 175 + (R() * 70 | 0); g.fillStyle = `rgba(${v},${v + 3},${v + 6},0.35)`; g.fillRect(R() * w, R() * h, 1 + R() * 2, 1 + R() * 2) }
    for (let i = 0; i < 14; i++) { const x = R() * w, y = R() * h, r = 10 + R() * 30, gr = g.createRadialGradient(x, y, 0, x, y, r); gr.addColorStop(0, 'rgba(150,156,162,0.18)'); gr.addColorStop(1, 'rgba(150,156,162,0)'); g.fillStyle = gr; g.fillRect(x - r, y - r, r * 2, r * 2) }
    g.strokeStyle = 'rgba(128,136,146,0.35)'; g.lineWidth = 1.2; g.beginPath(); g.moveTo(0, 0.5); g.lineTo(w, 0.5); g.moveTo(0, h / 2); g.lineTo(w, h / 2); g.moveTo(0.5, 0); g.lineTo(0.5, h); g.stroke()
    g.fillStyle = 'rgba(110,118,126,0.45)'; for (const [x, y] of [[w * .25, h * .25], [w * .75, h * .25], [w * .25, h * .75], [w * .75, h * .75]]) { g.beginPath(); g.arc(x, y, 1.6, 0, 7); g.fill() }
  })
  const grate = canvasTex(64, 64, (g, w, h) => {
    g.fillStyle = C.steelDark; g.fillRect(0, 0, w, h)
    g.fillStyle = C.steelLight; for (let x = 0; x < w; x += 8) g.fillRect(x, 0, 3, h)
    g.fillStyle = C.steel; for (let y = 0; y < h; y += 32) g.fillRect(0, y, w, 3)
  })
  const ripple = canvasTex(256, 256, (g, w, h) => {
    g.fillStyle = '#8aa4a8'; g.fillRect(0, 0, w, h)
    for (let i = 0; i < 90; i++) {
      const x = R() * w, y = R() * h, r = 8 + R() * 28
      for (const dx of [-w, 0, w]) for (const dy of [-h, 0, h]) {
        const gr = g.createRadialGradient(x + dx, y + dy, r * 0.15, x + dx, y + dy, r)
        gr.addColorStop(0, 'rgba(255,255,255,0.05)'); gr.addColorStop(0.7, `rgba(230,246,248,${0.18 + R() * 0.22})`); gr.addColorStop(1, 'rgba(255,255,255,0)')
        g.fillStyle = gr; g.beginPath(); g.arc(x + dx, y + dy, r, 0, 7); g.fill()
      }
    }
    g.strokeStyle = 'rgba(255,255,255,0.28)'; g.lineWidth = 1
    for (let i = 0; i < 46; i++) {
      const x = R() * w, y = R() * h, rw = 10 + R() * 26
      g.beginPath(); g.ellipse(x, y, rw, 1.2 + R() * 1.6, R() * 0.6, 0, 7); g.stroke()
    }
    for (let i = 0; i < 180; i++) {
      g.fillStyle = `rgba(255,255,255,${0.25 + R() * 0.55})`
      g.beginPath(); g.arc(R() * w, R() * h, 0.6 + R() * 1.5, 0, 7); g.fill()
    }
  })
  const foam = canvasTex(256, 256, (g, w, h) => {
    g.clearRect(0, 0, w, h)
    for (let i = 0; i < 420; i++) {
      const x = R() * w, y = R() * h, r = 1.2 + R() * 7.5
      for (const dx of [-w, 0, w]) for (const dy of [-h, 0, h]) {
        const gr = g.createRadialGradient(x + dx, y + dy, 0, x + dx, y + dy, r)
        gr.addColorStop(0, 'rgba(255,255,255,0.95)'); gr.addColorStop(0.45, 'rgba(236,242,236,0.55)'); gr.addColorStop(1, 'rgba(255,255,255,0)')
        g.fillStyle = gr; g.beginPath(); g.arc(x + dx, y + dy, r, 0, 7); g.fill()
      }
    }
    for (let i = 0; i < 18; i++) {
      const x = R() * w, y = R() * h, r = 16 + R() * 28
      g.fillStyle = `rgba(255,255,255,${0.08 + R() * 0.1})`
      g.beginPath(); g.ellipse(x, y, r, r * (0.35 + R() * 0.3), R() * 3, 0, 7); g.fill()
    }
  })
  const fall = canvasTex(64, 256, (g, w, h) => {
    g.fillStyle = 'rgba(220,235,240,0.55)'; g.fillRect(0, 0, w, h)
    for (let i = 0; i < 60; i++) { g.fillStyle = `rgba(255,255,255,${0.3 + R() * 0.6})`; g.fillRect(R() * w, R() * h, 1 + R() * 2, 20 + R() * 60) }
  })
  _mats = {
    conc: new THREE.MeshStandardMaterial({ color: 0xffffff, map: conc, roughness: 0.92, metalness: 0 }),
    concTop: new THREE.MeshStandardMaterial({ color: P.concreteTop, map: conc, roughness: 0.9, metalness: 0 }),
    floor: new THREE.MeshStandardMaterial({ color: P.concreteDark, roughness: 0.95, metalness: 0 }),
    grate: new THREE.MeshStandardMaterial({ color: 0xffffff, map: grate, roughness: 0.55, metalness: 0.55 }),
    rail: new THREE.MeshStandardMaterial({ color: P.yellow, roughness: 0.45, metalness: 0.3 }),
    steel: M.steel, ss: new THREE.MeshStandardMaterial({ color: P.stainless, roughness: 0.28, metalness: 0.85 }),
    air: new THREE.MeshStandardMaterial({ color: P.airPipe, roughness: 0.4, metalness: 0.35 }),
    sludgePipe: new THREE.MeshStandardMaterial({ color: P.sludgePipe, roughness: 0.5, metalness: 0.3 }),
    recycle: new THREE.MeshStandardMaterial({ color: P.green, roughness: 0.45, metalness: 0.35 }),
    sewage: new THREE.MeshStandardMaterial({ color: P.darkGray, roughness: 0.5, metalness: 0.35 }),
    effluent: new THREE.MeshStandardMaterial({ color: P.teal, roughness: 0.45, metalness: 0.35 }),
    pvc: new THREE.MeshStandardMaterial({ color: P.pvc, roughness: 0.5, metalness: 0.05 }),
    dark: M.darkGray, black: M.black, motor: M.motorBlue, yellow: M.yellow,
    actuator: new THREE.MeshStandardMaterial({ color: P.blue, roughness: 0.45, metalness: 0.3 }),
    cabinet: new THREE.MeshStandardMaterial({ color: P.panel, roughness: 0.5, metalness: 0.2 }),
    tex: { ripple, foam, fall, conc, grate },
  }
  return _mats
}

// 栏杆（立柱 + 扶手 + 中杆 + 踢脚板），任意水平方向
export function railing(pb, x0, z0, x1, z1, y, mat, h = 1.1, step = 1.8) {
  const dx = x1 - x0, dz = z1 - z0, L = Math.hypot(dx, dz)
  if (L < 0.15) return
  const ry = Math.atan2(-dz, dx), n = Math.max(1, Math.round(L / step))
  for (let i = 0; i <= n; i++) {
    const f = i / n, x = x0 + dx * f, z = z0 + dz * f
    pb.boxC(0.06, h, 0.06, x, y + h / 2, z, mat)
    pb.boxC(0.1, 0.045, 0.1, x, y + h + 0.02, z, mat)
    pb.boxC(0.09, 0.04, 0.09, x, y + 0.02, z, mat)
  }
  const cx = (x0 + x1) / 2, cz = (z0 + z1) / 2
  pb.add(new THREE.CylinderGeometry(0.04, 0.04, L, 8), mat, cx, y + h, cz, 0, ry, Math.PI / 2)
  pb.add(new THREE.BoxGeometry(L, 0.042, 0.042), mat, cx, y + h * 0.62, cz, 0, ry, 0)
  pb.add(new THREE.BoxGeometry(L, 0.036, 0.036), mat, cx, y + h * 0.3, cz, 0, ry, 0)
  pb.add(new THREE.BoxGeometry(L, 0.12, 0.018), mat, cx, y + 0.06, cz, 0, ry, 0)
}
// 沿直线的栏杆，在 breaks（沿线坐标）处断开 gap 宽，用于走道交叉口
export function railingBroken(pb, axis, c, a0, a1, y, mat, breaks = [], gap = 1.0) {
  const cuts = [a0]
  for (const b of breaks.filter(b => b > a0 + 0.1 && b < a1 - 0.1).sort((p, q) => p - q)) cuts.push(b - gap / 2, b + gap / 2)
  cuts.push(a1)
  for (let i = 0; i < cuts.length; i += 2) {
    const s = cuts[i], e = cuts[i + 1]
    if (e - s < 0.3) continue
    if (axis === 'x') railing(pb, s, c, e, c, y, mat); else railing(pb, c, s, c, e, y, mat)
  }
}
// 两点间管道
const _up = new THREE.Vector3(0, 1, 0)
export function pipe(pb, a, b, r, mat, seg = 14) {
  const v = new THREE.Vector3().subVectors(b, a), L = v.length()
  if (L < 1e-3) return
  const e = new THREE.Euler().setFromQuaternion(new THREE.Quaternion().setFromUnitVectors(_up, v.normalize()))
  pb.add(new THREE.CylinderGeometry(r, r, L, seg), mat, (a.x + b.x) / 2, (a.y + b.y) / 2, (a.z + b.z) / 2, e.x, e.y, e.z)
}
// 法兰（套在管上的薄圆盘）
export function flange(pb, p, dir, r, mat) {
  const e = new THREE.Euler().setFromQuaternion(new THREE.Quaternion().setFromUnitVectors(_up, dir.clone().normalize()))
  pb.add(new THREE.CylinderGeometry(r * 1.35, r * 1.35, Math.max(0.04, r * 0.18), 16), mat, p.x, p.y, p.z, e.x, e.y, e.z)
}
// 折线管道：直段 + 弯头球 + 端部/中间法兰
export function pipeRun(pb, pts, r, mat, { flanges = true, flangeEvery = 6 } = {}) {
  const P = pts.map(p => (p.isVector3 ? p : new THREE.Vector3(...p)))
  for (let i = 0; i < P.length - 1; i++) {
    const a = P[i], b = P[i + 1]; pipe(pb, a, b, r, mat)
    if (flanges) {
      const d = new THREE.Vector3().subVectors(b, a), L = d.length(), n = Math.floor(L / flangeEvery)
      for (let k = 1; k <= n; k++) flange(pb, a.clone().addScaledVector(d, k / (n + 1)), d, r, mat)
    }
  }
  for (let i = 1; i < P.length - 1; i++) pb.add(new THREE.SphereGeometry(r * 1.02, 14, 10), mat, P[i].x, P[i].y, P[i].z)
}
// 蝶阀（法兰阀体 + 手轮/电动执行器），dir 为管轴方向
export function valve(pb, p, dir, r, mats, electric = false) {
  flange(pb, p, dir, r * 1.05, mats.dark)
  const up = Math.abs(dir.y) > 0.7 ? new THREE.Vector3(1, 0, 0) : new THREE.Vector3(0, 1, 0)
  const top = p.clone().addScaledVector(up, r * 1.4 + 0.08)
  pipe(pb, p, top, 0.03, mats.steel, 8)
  if (electric) {
    pb.add(new THREE.BoxGeometry(0.32, 0.3, 0.26), mats.actuator, top.x, top.y + 0.1, top.z)
    pb.add(new THREE.CylinderGeometry(0.1, 0.1, 0.06, 14), mats.dark, top.x, top.y + 0.28, top.z)
  } else {
    pb.add(new THREE.TorusGeometry(0.16, 0.018, 6, 18), mats.rail === undefined ? M.red : M.red, top.x, top.y + 0.02, top.z, Math.PI / 2, 0, 0)
  }
}
// 走道格栅板（含两侧槽钢边梁）
export function walkway(pb, x0, z0, x1, z1, y, mats) {
  const w = Math.abs(x1 - x0), d = Math.abs(z1 - z0), cx = (x0 + x1) / 2, cz = (z0 + z1) / 2
  const g = uvBox(w, 0.06, d, 1.2); pb.add(g, mats.grate, cx, y + 0.03, cz)
  if (w >= d) {
    for (const s of [-1, 1]) pb.boxC(w, 0.16, 0.06, cx, y - 0.02, cz + s * d / 2, mats.steel)
    if (w > 8) pb.boxC(w, 0.08, 0.1, cx, y - 0.18, cz, mats.steel)
  } else {
    for (const s of [-1, 1]) pb.boxC(0.06, 0.16, d, cx + s * w / 2, y - 0.02, cz, mats.steel)
    if (d > 8) pb.boxC(0.1, 0.08, d, cx, y - 0.18, cz, mats.steel)
  }
}
// 钢梯（单跑 ~45°），底部在 (x0,0,z)，沿 dir(±1) 方向的 X 上升到 rise
export function stair(pb, x0, z, rise, dir, mats, width = 1.0, y0 = 0) {
  const run = rise * 0.9, L = Math.hypot(run, rise), ang = Math.atan2(rise, run)
  const cx = x0 + dir * run / 2, cy = y0 + rise / 2
  for (const s of [-1, 1]) {
    pb.add(new THREE.BoxGeometry(L, 0.2, 0.06), mats.steel, cx, cy, z + s * width / 2, 0, 0, dir * ang)
    // 斜扶手
    pb.add(new THREE.CylinderGeometry(0.038, 0.038, L, 8), mats.rail, cx, cy + 1.05, z + s * (width / 2 + 0.04), 0, 0, Math.PI / 2 + dir * ang)
    pb.add(new THREE.BoxGeometry(L, 0.04, 0.04), mats.rail, cx, cy + 0.62, z + s * (width / 2 + 0.04), 0, 0, dir * ang)
    pb.add(new THREE.BoxGeometry(L, 0.032, 0.032), mats.rail, cx, cy + 0.28, z + s * (width / 2 + 0.04), 0, 0, dir * ang)
    const n = Math.round(L / 1.35)
    for (let i = 0; i <= n; i++) { const f = i / n; pb.boxC(0.055, 1.05, 0.055, x0 + dir * run * f, y0 + rise * f + 0.52, z + s * (width / 2 + 0.04), mats.rail) }
  }
  const steps = Math.round(rise / 0.2)
  for (let i = 1; i < steps; i++) {
    const f = i / steps, x = x0 + dir * run * f, yy = y0 + rise * f - 0.02
    pb.add(uvBox(0.28, 0.04, width, 1.2), mats.grate, x, yy, z)
    pb.boxC(0.045, 0.028, width + 0.02, x + dir * 0.1, yy + 0.01, z, mats.rail)
  }
}
// 潜水搅拌器 / 推流器：电机沿 +X 推流，返回 {group, prop}
export function makeMixer({ dia = 1.8, motorR = 0.26, len = 0.9, bodyMat, propMat, blades = 3 } = {}) {
  const group = new THREE.Group()
  const pb = new PartBuilder()
  const bm = bodyMat || M.motorBlue
  pb.add(new THREE.CylinderGeometry(motorR, motorR, len, 20), bm, 0, 0, 0, 0, 0, Math.PI / 2)
  pb.add(new THREE.SphereGeometry(motorR, 18, 10, 0, Math.PI * 2, 0, Math.PI / 2), bm, -len / 2, 0, 0, 0, 0, Math.PI / 2)
  pb.add(new THREE.CylinderGeometry(motorR * 0.95, motorR * 0.6, 0.35, 18), bm, len / 2 + 0.17, 0, 0, 0, 0, Math.PI / 2)
  for (let i = 0; i < 6; i++) pb.add(new THREE.BoxGeometry(len * 0.8, 0.03, 0.05), bm, 0, Math.cos(i) * motorR, Math.sin(i) * motorR, i, 0, 0)
  // 导杆滑架
  pb.boxC(0.22, 0.5, 0.36, -0.1, 0, -motorR - 0.18, bm)
  pb.boxC(0.16, 0.9, 0.16, -0.1, 0.1, -motorR - 0.42, bm)
  pb.boxC(0.12, 0.12, 0.3, len * 0.2, motorR + 0.06, 0, bm) // 接线盒
  pb.build(group)
  // 螺旋桨
  const parts = []
  for (let i = 0; i < blades; i++) {
    const b = new THREE.SphereGeometry(1, 14, 8)
    b.scale(0.035, dia * 0.24, dia * 0.11); b.translate(0, dia * 0.26, 0); b.rotateY(0.55); b.rotateX(i * Math.PI * 2 / blades)
    parts.push(b.toNonIndexed())
  }
  const hub = new THREE.ConeGeometry(motorR * 0.55, 0.32, 16); hub.rotateZ(-Math.PI / 2)
  parts.push(hub.toNonIndexed())
  for (const p of parts) { for (const k of Object.keys(p.attributes)) if (!['position', 'normal', 'uv'].includes(k)) p.deleteAttribute(k) }
  const prop = new THREE.Mesh(mergeGeometries(parts), (propMat || M.yellow).clone())
  prop.position.x = len / 2 + 0.42; prop.castShadow = true
  group.add(prop)
  return { group, prop }
}
// 曝气气泡场（InstancedMesh，单 drawcall）：src = [[x,z],...] 或 函数 R=>[x,z]
export function bubbleField({ src, n = 1200, yMin = 0.3, yMax = 5.5, size = 0.09, speed = 1.3, spread = 0.35, seed = 5, color = P.bubble }) {
  const R = rng(seed)
  const geo = new THREE.IcosahedronGeometry(size, 1)
  const mat = new THREE.MeshStandardMaterial({ color, roughness: 0.15, metalness: 0.0, emissive: P.bubbleGlow, emissiveIntensity: 0.35 })
  const mesh = new THREE.InstancedMesh(geo, mat, n)
  mesh.frustumCulled = false; mesh.instanceMatrix.setUsage(THREE.DynamicDrawUsage); mesh.userData.noPick = true
  const D = []
  for (let i = 0; i < n; i++) {
    const s = typeof src === 'function' ? src(R) : src[(R() * src.length) | 0]
    D.push({ x: s[0] + (R() - 0.5) * spread, z: s[1] + (R() - 0.5) * spread, ph: R(), v: speed * (0.75 + R() * 0.5), w: R() * 6, a: 0.05 + R() * 0.12, s: 0.6 + R() * 0.8 })
  }
  const m = new THREE.Matrix4(), q = new THREE.Quaternion(), p = new THREE.Vector3(), sc = new THREE.Vector3()
  const H = yMax - yMin
  function update(t, k = 1, yTop, speedK = 1) {
    const top = yTop ?? yMax, h = Math.max(0.2, top - yMin), sp = Math.max(0.2, speedK || 1)
    mesh.count = Math.floor(n * Math.max(0, Math.min(1, k)))
    mesh.visible = mesh.count > 0
    for (let i = 0; i < mesh.count; i++) {
      const d = D[i], f = (t * d.v * sp / H + d.ph) % 1, y = yMin + f * h, wob = d.a * (0.7 + 0.45 * sp)
      p.set(d.x + Math.sin(t * 3 * sp + d.w) * wob, y, d.z + Math.cos(t * 2.6 * sp + d.w) * wob)
      const s = d.s * (0.55 + f * 0.95); sc.set(s, s * (1 + 0.15 * f), s)
      m.compose(p, q, sc); mesh.setMatrixAt(i, m)
    }
    mesh.instanceMatrix.needsUpdate = true
  }
  update(0)
  return { mesh, update }
}
// 水面翻腾（水面白色涌泡斑，InstancedMesh 圆片）
export function boilField({ src, n = 150, y = 5.6, r = 0.7, seed = 9 }) {
  const R = rng(seed)
  const geo = new THREE.CircleGeometry(1, 18); geo.rotateX(-Math.PI / 2)
  const mat = new THREE.MeshBasicMaterial({ color: 0xffffff, transparent: true, opacity: 0.38, depthWrite: false })
  const mesh = new THREE.InstancedMesh(geo, mat, n)
  mesh.frustumCulled = false; mesh.renderOrder = 3; mesh.userData.noPick = true
  const D = []
  for (let i = 0; i < n; i++) { const s = typeof src === 'function' ? src(R) : src[(R() * src.length) | 0]; D.push({ x: s[0], z: s[1], ph: R() * 10, sp: 0.6 + R() }) }
  const m = new THREE.Matrix4(), q = new THREE.Quaternion(), p = new THREE.Vector3(), sc = new THREE.Vector3()
  function update(t, k = 1, yy = y, speedK = 1) {
    const sp = Math.max(0.2, speedK || 1)
    mesh.visible = k > 0.02
    for (let i = 0; i < n; i++) {
      const d = D[i], f = (t * d.sp * 0.5 * sp + d.ph) % 1, s = r * (0.3 + f) * Math.max(0.15, k)
      p.set(d.x, yy + 0.03, d.z); sc.set(s, 1, s); m.compose(p, q, sc); mesh.setMatrixAt(i, m)
    }
    mesh.instanceMatrix.needsUpdate = true
  }
  update(0)
  return { mesh, update }
}
// 水面：多个矩形（每块各自颜色）合并为一个网格（顶点色 + 波纹贴图）
export function waterSurface(rects, opacity = 0.8) {
  const mats = bioMats(), geos = [], c = new THREE.Color(), c2 = new THREE.Color()
  for (const r of rects) {
    const w = r.x1 - r.x0, d = r.z1 - r.z0
    const g = new THREE.PlaneGeometry(w, d); g.rotateX(-Math.PI / 2); g.translate((r.x0 + r.x1) / 2, r.y, (r.z0 + r.z1) / 2)
    const uv = g.attributes.uv; for (let i = 0; i < uv.count; i++) uv.setXY(i, uv.getX(i) * w / 7, uv.getY(i) * d / 7)
    c.set(r.color); c2.set(r.color2 == null ? r.color : r.color2)
    const pos = g.attributes.position, col = new Float32Array(pos.count * 3), span = Math.max(0.001, w)
    for (let i = 0; i < pos.count; i++) {
      const u = r.color2 == null ? 0 : Math.max(0, Math.min(1, (pos.getX(i) - r.x0) / span))
      col[i * 3] = c.r + (c2.r - c.r) * u; col[i * 3 + 1] = c.g + (c2.g - c.g) * u; col[i * 3 + 2] = c.b + (c2.b - c.b) * u
    }
    g.setAttribute('color', new THREE.BufferAttribute(col, 3)); geos.push(g.toNonIndexed())
  }
  const mat = new THREE.MeshStandardMaterial({ vertexColors: true, map: mats.tex.ripple, roughness: 0.12, metalness: 0.15, transparent: true, opacity, depthWrite: false })
  const mesh = new THREE.Mesh(mergeGeometries(geos), mat)
  mesh.renderOrder = 2; mesh.receiveShadow = true; mesh.userData.noPick = true
  return mesh
}
// 分区标识牌图集（一个网格），items: [{text, x,y,z, w,h, ry, bg}]
export function signBoards(items) {
  const n = items.length, RH = 128
  const tex = canvasTex(1024, RH * n, (g, w) => {
    items.forEach((it, i) => {
      g.fillStyle = it.bg || C.labelBg; g.fillRect(0, i * RH, w, RH)
      g.fillStyle = 'rgba(255,255,255,0.9)'; g.fillRect(8, i * RH + 8, w - 16, 4); g.fillRect(8, i * RH + RH - 12, w - 16, 4)
      g.font = 'bold 72px "PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif'; g.fillStyle = C.labelText; g.textAlign = 'center'; g.textBaseline = 'middle'
      g.fillText(it.text, w / 2, i * RH + RH / 2 + 4)
    })
  })
  tex.wrapS = tex.wrapT = THREE.ClampToEdgeWrapping
  const geos = items.map((it, i) => {
    const g = new THREE.PlaneGeometry(it.w, it.h), uv = g.attributes.uv
    for (let k = 0; k < uv.count; k++) uv.setY(k, 1 - (i + 1 - uv.getY(k)) / n)
    g.rotateY(it.ry || 0); g.translate(it.x, it.y, it.z); return g.toNonIndexed()
  })
  const mesh = new THREE.Mesh(mergeGeometries(geos), new THREE.MeshStandardMaterial({ map: tex, roughness: 0.5, metalness: 0.1, side: THREE.DoubleSide }))
  mesh.userData.noPick = true
  return mesh
}
// 现场控制箱 + 状态灯
export function controlBox(pb, group, x, z, mats, ry = 0) {
  pb.add(new THREE.BoxGeometry(0.9, 1.7, 0.45), mats.cabinet, x, 0.25 + 0.85, z, 0, ry, 0)
  pb.add(new THREE.BoxGeometry(1.1, 0.06, 0.7), mats.steel, x, 2.15, z, 0, ry, 0)
  pb.add(new THREE.BoxGeometry(0.8, 0.25, 0.4), mats.conc, x, 0.125, z, 0, ry, 0)
  const s = Math.sin(ry), c = Math.cos(ry)
  pb.add(new THREE.BoxGeometry(0.3, 0.22, 0.02), mats.dark, x + s * 0.235, 1.6, z + c * 0.235, 0, ry, 0)
  for (let i = 0; i < 3; i++) pb.add(new THREE.CylinderGeometry(0.03, 0.03, 0.03, 10), mats.dark, x + s * 0.24 + c * (i - 1) * 0.1, 1.3, z + c * 0.24 - s * (i - 1) * 0.1, Math.PI / 2, ry, 0)
  const lamp = new THREE.Mesh(new THREE.SphereGeometry(0.12, 16, 12), lampMat(statusColor.run))
  lamp.position.set(x, 2.32, z); lamp.userData.noPick = true; group.add(lamp)
  return lamp
}
export function setLamp(lamp, status) {
  if (!lamp) return
  const c = statusColor[status] ?? statusColor.run
  lamp.material.color.setHex(c); lamp.material.emissive.setHex(c)
}
// 状态 -> 运行强度
export function runK(status) { return status === 'run' ? 1 : status === 'idle' ? 0.35 : 0 }

// ====================================================================
// 多廊道生物池（AAO / IFAS 共用）
// ====================================================================
export function buildBioTank(opts, cfg) {
  const mats = bioMats()
  const detail = cfg.type === 'aao_tank' && !opts.lowGpu
  const W = cfg.W, D = cfg.D
  const HT = cfg.HT ?? 6.3           // 池壁顶
  const WY = HT - 0.7                // 水面
  const group = new THREE.Group(); group.name = opts.id || cfg.type
  const pb = new PartBuilder()
  const equip = []
  const NL = 4, tO = 0.5, tI = 0.35  // 廊道数、外墙/内墙厚
  const xL = -W / 2, xR = W / 2
  const xT0 = xL + 2.4               // 进水渠内侧墙中心
  const xT1 = xR - 2.6               // 出水堰墙中心
  const span = xT1 - xT0
  const xA = xT0 + span * cfg.fAna   // 厌氧/缺氧隔墙
  const xB = xA + span * cfg.fAnox   // 缺氧/好氧隔墙
  const zIn = D / 2 - tO / 2         // 外墙中心
  const laneW = (2 * zIn - (NL - 1) * tI) / NL
  const laneZ = [], wallZ = []
  for (let i = 0; i < NL; i++) laneZ.push(-zIn + tO / 2 + laneW / 2 + i * (laneW + tI))
  for (let i = 1; i < NL; i++) wallZ.push(-zIn + tO / 2 + i * laneW + (i - 0.5) * tI)
  const lz0 = i => laneZ[i] - laneW / 2, lz1 = i => laneZ[i] + laneW / 2

  // ---------- 土建 ----------
  pb.add(uvBox(W, 0.3, D, 4), mats.floor, 0, -0.13, 0)                     // 底板（池底）
  wall(pb, W, HT, tO, 0, 0, -zIn, mats.conc); wall(pb, W, HT, tO, 0, 0, zIn, mats.conc)
  wall(pb, tO, HT, D, xL + tO / 2, 0, 0, mats.conc); wall(pb, tO, HT, D, xR - tO / 2, 0, 0, mats.conc)
  // 外墙压顶（混凝土走道）+ 内侧 45° 防水倒角 + 不锈钢泛水压条
  for (const s of [-1, 1]) pb.add(uvBox(W + 0.4, 0.15, 1.3, 2), mats.concTop, 0, HT + 0.075, s * (zIn + 0.15))
  for (const s of [-1, 1]) pb.add(uvBox(1.3, 0.15, D - 2.2, 2), mats.concTop, s * (W / 2 - 0.4), HT + 0.075, 0)
  for (const s of [-1, 1]) {
    pb.add(new THREE.BoxGeometry(W - 1.6, 0.16, 0.16), mats.concTop, 0, HT - 0.02, s * (zIn - tO / 2 - 0.02), s * Math.PI / 4, 0, 0)
    pb.add(new THREE.BoxGeometry(W - 0.6, 0.028, 0.09), mats.ss, 0, HT + 0.2, s * (zIn + 0.72))
    pb.add(new THREE.BoxGeometry(0.16, 0.16, D - 2.8), mats.concTop, s * (W / 2 - tO - 0.02), HT - 0.02, 0, 0, 0, s * Math.PI / 4)
  }
  // 现浇扶壁、模板分仓缝及锚栓孔，与混凝土材质批次合并。
  if (detail) for (const s of [-1, 1]) for (let x = xL + 2; x < xR - 1; x += 5) {
    pb.add(uvBox(0.55, HT - 0.25, 0.5, 2), mats.conc, x, (HT - 0.25) / 2, s * (D / 2 + 0.24))
    pb.boxC(0.68, 0.18, 0.64, x, HT - 0.24, s * (D / 2 + 0.24), mats.concTop, s * Math.PI / 4)
    pb.boxC(0.025, HT - 0.3, 0.015, x + 1.7, HT / 2, s * (D / 2 + 0.012), mats.floor)
    for (const y of [1.4, 3.4, 5.4]) pb.cyl(0.035, 0.018, x + 1.2, y, s * (D / 2 + 0.02), mats.floor, 8, Math.PI / 2)
  }
  // 进水渠（-X）：渠底抬高，内侧隔墙
  pb.add(uvBox(xT0 - xL - tO, 3.4, D - 2 * tO, 3), mats.conc, (xL + tO + xT0) / 2, 1.7, 0)
  wall(pb, tI, HT, D - 2 * tO, xT0, 0, 0, mats.conc)
  // 出水渠（+X）：渠底抬高 + 堰墙（略低于水面形成溢流）
  pb.add(uvBox(xR - tO - xT1, 3.0, D - 2 * tO, 3), mats.conc, (xR - tO + xT1) / 2, 1.5, 0)
  const weirY = WY - 0.06
  wall(pb, tI, weirY - 0.25, D - 2 * tO, xT1, 0, 0, mats.conc)
  for (let i = 0; i < NL; i++) {
    pb.boxC(0.03, 0.3, laneW, xT1 - tI / 2 - 0.02, weirY - 0.1, laneZ[i], mats.ss)                  // 不锈钢堰板
    for (let k = 0; k < Math.floor(laneW / 0.25); k++) pb.boxC(0.035, 0.08, 0.1, xT1 - tI / 2 - 0.02, weirY + 0.03, lz0(i) + 0.15 + k * 0.25, mats.ss) // 三角堰齿
  }
  // 廊道隔墙（沿 X）与分区隔墙（沿 Z，带过水孔示意），墙顶倒角压边
  for (const z of wallZ) wall(pb, span, HT, tI, (xT0 + xT1) / 2, 0, z, mats.conc)
  // AAO 交错淹没过水孔：底槛、两侧墙及上部墙梁围合出真实空腔。
  if (cfg.type === 'aao_tank') {
    for (const [zone, x] of [xA, xB].entries()) for (let i = 0; i < NL; i++) {
      const portZ = laneZ[i] + (zone ? 1 : -1) * laneW * 0.23
      const portW = 1.35, sill = 0.45, lintel = 1.75
      wall(pb, tI, sill, laneW, x, 0, laneZ[i], mats.conc)
      wall(pb, tI, HT - lintel, laneW, x, lintel, laneZ[i], mats.conc)
      for (const [a, b] of [[lz0(i), portZ - portW / 2], [portZ + portW / 2, lz1(i)]]) wall(pb, tI, lintel - sill, b - a, x, sill, (a + b) / 2, mats.conc)
      if (detail) for (const face of [-1, 1]) {
        for (const dz of [-portW / 2, portW / 2]) pb.boxC(0.035, lintel - sill + 0.08, 0.06, x + face * (tI / 2 + 0.02), (sill + lintel) / 2, portZ + dz, mats.ss)
        pb.boxC(0.035, 0.06, portW, x + face * (tI / 2 + 0.02), lintel, portZ, mats.ss)
      }
    }
  } else for (const x of [xA, xB]) wall(pb, tI, HT, D - 2 * tO, x, 0, 0, mats.conc)
  for (const z of wallZ) for (const s of [-1, 1]) pb.add(new THREE.BoxGeometry(span - 0.5, 0.12, 0.12), mats.concTop, (xT0 + xT1) / 2, HT - 0.04, z + s * (tI / 2 + 0.02), s * Math.PI / 4, 0, 0)
  for (const x of [xA, xB]) for (const s of [-1, 1]) pb.add(new THREE.BoxGeometry(0.12, 0.12, D - 2 * tO - 0.6), mats.concTop, x + s * (tI / 2 + 0.02), HT - 0.04, 0, 0, 0, s * Math.PI / 4)
  // 出水堰上方的检修走道（格栅板跨在堰墙上）
  walkway(pb, xT1 - 0.6, -zIn + 0.25, xT1 + 0.6, zIn - 0.25, HT, mats)
  for (let i = 0; i < NL; i++) for (const zz of [lz0(i) + 0.4, lz1(i) - 0.4]) pb.boxC(0.25, HT - weirY, 0.25, xT1, weirY + (HT - weirY) / 2 - 0.1, zz, mats.conc)

  // ---------- 走道 + 栏杆 ----------
  const RY = HT + 0.15
  const xCross = [xT0, xA, xB, xT1]
  for (const z of wallZ) {
    walkway(pb, xT0, z - 0.9, xT1, z + 0.9, HT, mats)
    for (const s of [-1, 1]) railingBroken(pb, 'x', z + s * 0.9, xT0 + 0.6, xT1 - 0.6, HT, mats.rail, xCross.slice(1, 3), 1.4)
  }
  for (const x of [xT0, xA, xB]) {
    walkway(pb, x - 0.7, -zIn + 0.6, x + 0.7, zIn - 0.6, HT, mats)
    for (const s of [-1, 1]) railingBroken(pb, 'z', x + s * 0.7, -zIn + 0.7, zIn - 0.7, HT, mats.rail, wallZ, 1.8)
  }
  for (const s of [-1, 1]) {
    railingBroken(pb, 'x', s * (zIn - 0.55), xL + 0.9, xR - 0.9, RY, mats.rail, [...xCross], 1.4)   // 外墙内侧
    railing(pb, xL + 0.2, s * (zIn + 0.75), xR - 0.2, s * (zIn + 0.75), RY, mats.rail)              // 外墙外侧
    railing(pb, s * (W / 2 + 0.2), -zIn - 0.6, s * (W / 2 + 0.2), zIn + 0.6, RY, mats.rail)
  }
  railing(pb, xT1 + 0.6, -zIn + 0.6, xT1 + 0.6, zIn - 0.6, HT, mats.rail)
  railing(pb, xL + 1.0, -zIn + 0.6, xL + 1.0, zIn - 0.6, RY, mats.rail)

  // ---------- 进水渠：闸门启闭机、进水/回流污泥管 ----------
  for (let i = 0; i < NL; i++) {
    const z = laneZ[i]
    pb.boxC(0.1, 2.2, laneW * 0.3, xT0 + tI / 2 + 0.06, HT - 2.2, z, mats.steel)                // 闸板导轨
    pb.boxC(0.6, 0.9, 0.6, xT0 - 0.15, HT + 0.45, z, mats.actuator)                               // 启闭机
    pb.boxC(0.4, 0.3, 0.4, xT0 - 0.15, HT + 1.05, z, mats.dark)
    pb.add(new THREE.CylinderGeometry(0.035, 0.035, 1.4, 8), mats.ss, xT0 - 0.15, HT + 1.6, z)
    pb.add(new THREE.TorusGeometry(0.22, 0.025, 6, 20), M.red, xT0 + 0.2, HT + 0.6, z, 0, Math.PI / 2, 0)
  }
  pipeRun(pb, [[xL - 4, 0.9, -D / 4], [xL - 1.2, 0.9, -D / 4], [xL - 1.2, 4.6, -D / 4], [xL + 0.4, 4.6, -D / 4]], 0.55, mats.sewage)
  pipeRun(pb, [[xL - 4, 0.6, D / 4], [xL - 1.0, 0.6, D / 4], [xL - 1.0, 4.4, D / 4], [xL + 0.4, 4.4, D / 4]], 0.35, mats.sludgePipe)
  for (const z of [-D / 4, D / 4]) { pb.boxC(0.8, 0.5, 0.9, xL - 1.1, 0, z, mats.conc); pb.box(0.8, 0.5, 0.9, xL - 2.8, 0, z, mats.conc) }
  // 出水管（+X）
  pipeRun(pb, [[xR - 0.4, 3.6, 0], [xR + 1.4, 3.6, 0], [xR + 1.4, 0.8, 0], [xR + 4, 0.8, 0]], 0.6, mats.effluent)
  pb.box(1.0, 0.5, 1.2, xR + 1.4, 0, 0, mats.conc)

  // ---------- 鼓风曝气：空气干管 + 支管 + 降管 + 池底微孔曝气器 ----------
  const AY = HT + 0.45, aerX0 = xB + 0.9, aerX1 = xT1 - 1.0
  const airR = 0.28
  // 主干管：从前侧地面引入，沿 xB 走道横贯
  const zFront = zIn + 2.6
  pipeRun(pb, [[xB, 0.9, zFront + 3], [xB, 0.9, zFront], [xB, AY + 0.6, zFront], [xB, AY + 0.6, zIn], [xB, AY + 0.6, wallZ[0]]], 0.36, mats.air)
  pb.box(0.8, 0.5, 0.8, xB, 0, zFront + 2, mats.conc)
  for (let k = 0; k < 2; k++) pb.box(0.3, AY + 0.25, 0.3, xB, 0, zFront - 0.55 + k * 0, mats.steel)
  const mainValveGroup = new THREE.Group(); mainValveGroup.name = 'air-main-valve'
  {
    const vpb = new PartBuilder(); const p = new THREE.Vector3(xB, 3.2, zFront)
    flange(vpb, p, new THREE.Vector3(0, 1, 0), 0.4, mats.actuator)
    vpb.add(new THREE.BoxGeometry(0.5, 0.45, 0.4), mats.actuator, xB + 0.62, 3.2, zFront)
    vpb.add(new THREE.CylinderGeometry(0.06, 0.06, 0.35, 10), mats.actuator, xB + 0.3, 3.2, zFront, 0, 0, Math.PI / 2)
    vpb.build(mainValveGroup)
    group.add(mainValveGroup); equip.push({ key: 'air-valve-main', category: '阀门', object: mainValveGroup })
  }
  const headerZ = [wallZ[0], wallZ[2]]
  for (const z of headerZ) {
    pipeRun(pb, [[xB, AY, z], [aerX1 + 0.4, AY, z]], airR, mats.air, { flangeEvery: 5 })
    for (let x = xB + 1.5; x < aerX1; x += 3) { pb.boxC(0.12, 0.4, 0.5, x, HT + 0.2, z, mats.steel) }
  }
  // DN 主风管法兰螺栓及管夹，细节继续并入不锈钢/空气管批次。
  if (detail) for (const z of headerZ) for (let x = xB + 2; x < aerX1; x += 5) {
    for (const dx of [-0.06, 0.06]) flange(pb, new THREE.Vector3(x + dx, AY, z), new THREE.Vector3(1, 0, 0), airR, mats.air)
    for (let k = 0; k < 8; k++) { const a = k * Math.PI / 4; pb.add(new THREE.CylinderGeometry(0.026, 0.026, 0.16, 6), mats.ss, x, AY + Math.cos(a) * 0.34, z + Math.sin(a) * 0.34, 0, 0, Math.PI / 2) }
  }
  // 降管与池底曝气网格
  const discs = []
  const dropStep = cfg.dropStep ?? 6
  for (const z of headerZ) for (const side of [-1, 1]) {
    const lane = laneZ.findIndex(lzv => Math.abs(lzv - (z + side * (laneW / 2 + tI / 2))) < 0.5)
    if (lane < 0) continue
    const zEdge = z + side * (tI / 2 + 0.25)
    const zMan = z + side * (tI / 2 + 0.45)
    for (let x = aerX0 + 1.2; x < aerX1; x += dropStep) {
      pipeRun(pb, [[x, AY, z], [x, AY, zEdge], [x, 0.45, zEdge], [x, 0.45, zMan]], 0.1, mats.ss, { flanges: false })
      valve(pb, new THREE.Vector3(x, AY, z + side * 0.4), new THREE.Vector3(0, 0, 1), 0.11, mats, false)
      pb.add(new THREE.CylinderGeometry(0.075, 0.075, 0.028, 12), mats.ss, x, AY + 0.2, z + side * 0.72, Math.PI / 2, 0, 0)
      pb.add(new THREE.CylinderGeometry(0.042, 0.042, 0.012, 10), mats.dark, x, AY + 0.2, z + side * 0.7, Math.PI / 2, 0, 0)
      pb.boxC(0.02, 0.14, 0.02, x, AY + 0.1, z + side * 0.72, mats.steel)
    }
    pipe(pb, new THREE.Vector3(aerX0, 0.35, zMan), new THREE.Vector3(aerX1, 0.35, zMan), 0.12, mats.pvc)
    for (let x = aerX0 + 0.4; x < aerX1; x += 1.25) {
      const zFar = z + side * (laneW + tI / 2 - 0.4)
      pipe(pb, new THREE.Vector3(x, 0.3, zMan), new THREE.Vector3(x, 0.3, zFar), 0.05, mats.pvc, 8)
      for (let zz = zMan + side * 0.45; side > 0 ? zz < zFar : zz > zFar; zz += side * 0.6) discs.push([x, zz])
    }
    if (cfg.onAerLane) cfg.onAerLane(lane)
  }
  // 微孔曝气盘（单 drawcall）
  {
    const g = new THREE.CylinderGeometry(0.11, 0.11, 0.04, 14)
    const im = new THREE.InstancedMesh(g, new THREE.MeshStandardMaterial({ color: P.graphite, roughness: 0.7 }), discs.length)
    const m = new THREE.Matrix4()
    discs.forEach(([x, z], i) => { m.makeTranslation(x, 0.36, z); im.setMatrixAt(i, m) })
    im.frustumCulled = false; im.userData.noPick = true; group.add(im)
    // 法兰座支承支管，每八盘一组；一次实例化，不增加逐盘对象。
    if (detail) {
      const seats = discs.filter((_, i) => i % 8 === 0)
      const mounts = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.065, 0.065, 0.08, 6), mats.ss, seats.length)
      seats.forEach(([x, z], i) => { m.makeTranslation(x, 0.31, z); mounts.setMatrixAt(i, m) })
      mounts.userData.noPick = true; group.add(mounts)
    }
  }
  // ---------- 内回流：回流泵 + 回流管（沿中墙回到缺氧区首端） ----------
  const midZ = wallZ[1], pumps = []
  for (const side of [-1, 1]) {
    const lane = side < 0 ? 1 : 2
    const zP = midZ + side * (tI / 2 + 0.9), xP = aerX1 - 0.8
    const pg = new THREE.Group(); pg.name = `recycle-pump-${lane}`
    const ppb = new PartBuilder()
    ppb.add(new THREE.CylinderGeometry(0.32, 0.32, 1.0, 20), mats.motor, xP, 2.6, zP)
    ppb.add(new THREE.CylinderGeometry(0.45, 0.32, 0.5, 20), mats.motor, xP, 1.85, zP)
    ppb.add(new THREE.CylinderGeometry(0.5, 0.5, 0.6, 20), mats.motor, xP, 1.35, zP)
    ppb.add(new THREE.CylinderGeometry(0.3, 0.5, 0.35, 20), mats.motor, xP, 0.9, zP)
    ppb.boxC(0.2, 0.2, 0.3, xP, 3.15, zP, mats.motor)
    if (detail) {
      ppb.add(new THREE.TorusGeometry(0.2, 0.025, 5, 12), mats.ss, xP, 3.22, zP, 0, 0, Math.PI / 2)
      for (let k = 0; k < 8; k++) { const a = k * Math.PI / 4; ppb.boxC(0.03, 0.65, 0.04, xP + Math.cos(a) * 0.33, 2.6, zP + Math.sin(a) * 0.33, mats.motor) }
      for (const dz of [-0.35, 0.35]) ppb.boxC(0.5, 0.12, 0.1, xP - 0.25, 1.05, zP + dz, mats.ss)
    }
    ppb.build(pg); group.add(pg)
    equip.push({ key: `recycle-pump-${side < 0 ? 1 : 2}`, category: '水泵', object: pg })
    pumps.push(pg)
    // 导杆 + 起吊架
    pb.boxC(0.08, HT, 0.08, xP - 0.45, HT / 2, zP, mats.ss); pb.boxC(0.08, HT, 0.08, xP - 0.45, HT / 2, zP + 0.25 * side, mats.ss)
    // 出水立管 -> 中墙走道上方 -> 缺氧区首端
    const RY2 = HT + 1.15, zPipe = midZ + side * 0.45
    pipeRun(pb, [[xP, 1.35, zP], [xP, RY2, zP], [xP, RY2, zPipe], [xA + 1.6, RY2, zPipe], [xA + 1.6, RY2, midZ + side * (tI / 2 + 0.7)], [xA + 1.6, WY - 0.8, midZ + side * (tI / 2 + 0.7)]], 0.26, mats.recycle, { flangeEvery: 6 })
    for (let x = xA + 3; x < xP - 1; x += 4) pb.boxC(0.12, RY2 - HT, 0.12, x, HT + (RY2 - HT) / 2, zPipe, mats.steel)
    valve(pb, new THREE.Vector3(xP, HT + 0.6, zP), new THREE.Vector3(0, 1, 0), 0.26, mats, true)
  }

  // ---------- 厌氧 / 缺氧区潜水推流器 ----------
  const mixers = []
  const mixZones = [[xT0, xA, '厌氧'], [xA, xB, '缺氧']]
  let mi = 0
  for (const [x0, x1, zone] of mixZones) for (let i = 0; i < NL; i++) {
    const big = (x1 - x0) > 9
    const { group: mg, prop } = makeMixer({ dia: big ? 2.2 : 1.6, motorR: big ? 0.3 : 0.24 })
    const side = i % 2 === 0 ? 1 : -1
    const zw = laneZ[i] - side * (laneW / 2 - 1.4)
    const xm = x0 + (x1 - x0) * 0.28
    mg.position.set(xm, cfg.mixerY ?? 2.6, zw)
    mg.rotation.x = side > 0 ? 0 : Math.PI
    mg.name = `mixer-${++mi}`
    group.add(mg); mixers.push(prop)
    equip.push({ key: `mixer-${mi}`, category: '搅拌器', object: mg, zone })
    // 导杆滑靴、池底支座与导向夹板，继续按金属材质合批。
    if (detail) {
      for (const y of [0.25, HT - 0.28]) pb.boxC(0.5, 0.1, 0.6, xm - 0.1, y, zw - side * 0.68, mats.ss)
      for (const y of [1.9, 2.5, 3.1]) pb.boxC(0.25, 0.13, 0.24, xm - 0.1, y, zw - side * 0.68, mats.ss)
    }
    // 导杆、起吊架（davit）、电缆
    const zr = zw - side * (0.26 + 0.42)
    pb.boxC(0.1, HT + 0.3, 0.1, xm - 0.1, (HT + 0.3) / 2, zr, mats.ss)
    const zd = laneZ[i] - side * (laneW / 2 + tI / 2 + 0.35)
    pb.boxC(0.16, 2.2, 0.16, xm - 0.1, HT + 1.1, zd, mats.rail)
    pb.add(new THREE.BoxGeometry(0.12, 0.12, Math.abs(zr - zd) + 0.4), mats.rail, xm - 0.1, HT + 2.15, (zr + zd) / 2)
    pb.boxC(0.28, 0.25, 0.22, xm - 0.1, HT + 1.2, zd - side * 0.15, mats.dark)
    pb.add(new THREE.CylinderGeometry(0.012, 0.012, HT + 2.1 - 3.0, 5), mats.black, xm + 0.05, (HT + 2.1 + 3.0) / 2, zr + side * 0.08)
  }

  // ---------- 水面 ----------
  const zoneCol = cfg.zoneColors
  const rects = []
  for (let i = 0; i < NL; i++) {
    const z0 = lz0(i), z1 = lz1(i)
    rects.push({ x0: xT0 + tI / 2, x1: xA - tI / 2, z0, z1, y: WY, color: zoneCol.ana, color2: zoneCol.anox })
    rects.push({ x0: xA + tI / 2, x1: xB - tI / 2, z0, z1, y: WY, color: zoneCol.anox, color2: zoneCol.aer })
    rects.push({ x0: xB + tI / 2, x1: xT1 - tI / 2, z0, z1, y: WY, color: zoneCol.aer, color2: 0xa8906c })
  }
  const water = waterSurface(rects, 0.8)
  const inletWater = waterSurface([{ x0: xL + tO, x1: xT0 - tI / 2, z0: -zIn + tO / 2, z1: zIn - tO / 2, y: WY + 0.1, color: P.influent, color2: P.influentDeep }], 0.88)
  const outWater = waterSurface([{ x0: xT1 + tI / 2, x1: xR - tO, z0: -zIn + tO / 2, z1: zIn - tO / 2, y: WY - 1.0, color: P.clarified, color2: P.effluent }], 0.8)
  const rippleMap = mats.tex.ripple.clone(); rippleMap.needsUpdate = true
  for (const mesh of [water, inletWater, outWater]) mesh.material.map = rippleMap
  group.add(water, inletWater, outWater)
  // 好氧区逐廊道裁切白沫，厌氧/缺氧保留平缓回流液面。
  const foamTex = mats.tex.foam.clone(); foamTex.needsUpdate = true; foamTex.repeat.set(span / 4, D / 4)
  const foamStrip = (x0, x1, z0, z1) => {
    const w = x1 - x0, d = z1 - z0, g = new THREE.PlaneGeometry(w, d)
    g.rotateX(-Math.PI / 2); g.translate((x0 + x1) / 2, 0, (z0 + z1) / 2)
    const uv = g.attributes.uv
    for (let i = 0; i < uv.count; i++) uv.setXY(i, uv.getX(i) * w / 6, uv.getY(i) * d / 6)
    return g.toNonIndexed()
  }
  const foamGeos = cfg.type === 'aao_tank'
    ? laneZ.map((_, i) => foamStrip(xB + tI / 2 + 0.08, xT1 - tI / 2 - 0.08, lz0(i) + 0.08, lz1(i) - 0.08))
    : [foamStrip(xA + tI / 2 + 0.08, xB - tI / 2 - 0.08, -zIn + tO / 2, zIn - tO / 2), foamStrip(xB + tI / 2 + 0.08, xT1 - tI / 2 - 0.08, -zIn + tO / 2, zIn - tO / 2)]
  const foam = new THREE.Mesh(mergeGeometries(foamGeos), new THREE.MeshBasicMaterial({ map: foamTex, transparent: true, opacity: 0.55, depthWrite: false }))
  const foamBaseY = WY + 0.02
  foam.position.y = foamBaseY; foam.renderOrder = 3; foam.userData.noPick = true
  group.add(foam)
  // 出水堰跌水
  {
    const geos = []
    for (let i = 0; i < NL; i++) {
      const g = new THREE.PlaneGeometry(laneW - 0.2, 1.06), uv = g.attributes.uv
      for (let k = 0; k < uv.count; k++) uv.setX(k, uv.getX(k) * laneW / 1.5)
      g.rotateY(Math.PI / 2); g.translate(xT1 + tI / 2 + 0.08, WY - 0.53, laneZ[i]); geos.push(g)
    }
    const tex = mats.tex.fall.clone(); tex.needsUpdate = true
    const fall = new THREE.Mesh(mergeGeometries(geos), new THREE.MeshBasicMaterial({ map: tex, transparent: true, opacity: 0.85, depthWrite: false, side: THREE.DoubleSide }))
    fall.renderOrder = 3; fall.userData.noPick = true; group.add(fall)
    group.userData._fall = tex
    group.userData._fallMesh = fall
  }
  // 曝气气泡（好氧廊道）
  const aerLanes = []
  for (let i = 0; i < NL; i++) aerLanes.push([lz0(i) + 0.5, lz1(i) - 0.5])
  const srcAer = R => { const l = aerLanes[(R() * NL) | 0]; return [aerX0 + R() * (aerX1 - aerX0), l[0] + R() * (l[1] - l[0])] }
  const bub = bubbleField({ src: srcAer, n: cfg.bubbles ?? 1500, yMin: 0.4, yMax: WY, size: cfg.bubbleSize ?? 0.085, speed: 1.45, spread: 0.42 })
  const boil = boilField({ src: srcAer, n: cfg.boilN ?? 260, y: WY, r: 0.62 })
  group.add(bub.mesh, boil.mesh)

  // ---------- 仪表（DO / ORP） ----------
  const inst = (key, x, z, label) => {
    const ig = new THREE.Group(); ig.name = key
    const ipb = new PartBuilder()
    ipb.boxC(0.06, 1.3, 0.06, x, HT + 0.65, z, mats.cabinet)
    ipb.boxC(0.32, 0.4, 0.18, x, HT + 1.35, z, mats.cabinet)
    ipb.boxC(0.2, 0.12, 0.02, x, HT + 1.4, z + 0.1, detail ? M.screen : mats.cabinet)
    if (detail) {
      ipb.boxC(0.42, 0.035, 0.3, x, HT + 1.58, z, mats.ss)
      for (const y of [HT + 0.1, HT + 0.9]) ipb.boxC(0.12, 0.05, 0.12, x, y, z, mats.ss)
      ipb.cyl(0.012, HT - WY + 1.4, x + 0.34, (HT + WY) / 2, z + 0.02, mats.black, 5)
    }
    ipb.add(new THREE.CylinderGeometry(0.025, 0.025, HT - WY + 1.6, 6), mats.cabinet, x + 0.3, WY + (HT - WY + 1.6) / 2 - 0.8, z)
    ipb.boxC(0.4, 0.04, 0.04, x + 0.15, HT + 1.0, z, mats.cabinet)
    ipb.add(new THREE.CylinderGeometry(0.06, 0.06, 0.4, 10), mats.cabinet, x + 0.3, WY - 0.9, z)
    ipb.build(ig); group.add(ig)
    equip.push({ key, category: '仪表', object: ig, label })
  }
  inst('do-1', xB + span * 0.25, wallZ[0] + 0.75, 'DO 溶解氧仪')
  inst('orp-1', xA + 2.0, wallZ[2] + 0.75, 'ORP 仪')

  // ---------- 楼梯、控制箱、标识牌 ----------
  stair(pb, xB - 2.5, zIn + 1.4, HT + 0.15, -1, mats, 1.1)
  { const lx = xB - 2.5 - (HT + 0.15) * 0.9 - 0.8; for (const a of [-0.75, 0.75]) for (const b of [-0.6, 0.6]) pb.box(0.12, HT + 0.1, 0.12, lx + a, 0, zIn + 1.4 + b, mats.steel)
    railing(pb, lx - 0.8, zIn + 2.05, lx + 0.8, zIn + 2.05, HT + 0.15, mats.rail); railing(pb, lx - 0.8, zIn + 0.75, lx - 0.8, zIn + 2.05, HT + 0.15, mats.rail) }
  walkway(pb, xB - 2.5 - (HT + 0.15) * 0.9 - 1.6, zIn + 0.75, xB - 2.5 - (HT + 0.15) * 0.9, zIn + 2.05, HT + 0.15, mats)
  const lamp = controlBox(pb, group, xB - 1.0, zIn + 2.0, mats)
  const signs = [
    { text: cfg.signs[0], x: (xT0 + xA) / 2, y: HT - 1.4, z: D / 2 + 0.02, w: Math.min(7, xA - xT0 - 1), h: 1.1, bg: C.labelBg },
    { text: cfg.signs[1], x: (xA + xB) / 2, y: HT - 1.4, z: D / 2 + 0.02, w: Math.min(8, xB - xA - 1), h: 1.1, bg: C.labelBg },
    { text: cfg.signs[2], x: (xB + xT1) / 2 + 3, y: HT - 1.4, z: D / 2 + 0.02, w: 9, h: 1.1, bg: C.labelBg },
  ]
  group.add(signBoards(signs))

  if (cfg.extra) cfg.extra({ group, pb, mats, equip, laneZ, laneW, lz0, lz1, xA, xB, xT0, xT1, aerX0, aerX1, WY, HT, NL, zIn, tI, D, W })

  pb.build(group)
  if (opts.scale) group.scale.setScalar(opts.scale)
  group.userData.size = cfg.size
  group.userData.labelAnchor = new THREE.Vector3(0, HT + 3, 0)
  group.userData.equip = equip
  let status = opts.status || 'run'
  group.userData.setStatus = s => { status = s; setLamp(lamp, s) }
  group.userData.setStatus(status)
  const fallTex = group.userData._fall
  const fallMesh = group.userData._fallMesh
  delete group.userData._fall
  delete group.userData._fallMesh
  let ang = 0, stormK = 0
  group.userData.animate = (t, dt, st, stormIntensity = 0) => {
    if (st && st !== status) group.userData.setStatus(st)
    const k = runK(status)
    const storm = Math.max(0, Math.min(1, Number(stormIntensity) || 0))
    const damp = dt > 0 ? 1 - Math.exp(-2.6 * Math.min(dt, 0.1)) : 1
    stormK += (storm - stormK) * damp
    const turb = 1 + stormK * 0.85
    const slosh = Math.sin(t * (1.5 + stormK * 2.4)) * 0.018 * stormK
    inletWater.position.y = stormK * 0.28 + slosh
    outWater.position.y = stormK * 0.16 + slosh * 0.45
    water.position.y = stormK * 0.07
    foam.position.y = foamBaseY + stormK * 0.07
    fallMesh.position.y = stormK * 0.2
    rippleMap.offset.set(t * 0.012 * turb, t * 0.02 * turb)
    foamTex.offset.set(t * 0.025 * turb, Math.sin(t * 0.2) * 0.05)
    foam.material.opacity = Math.min(0.92, (0.12 + 0.38 * k) * (cfg.foamK ?? 1) * (1 + stormK * 0.55))
    fallTex.offset.y = -t * (0.9 + stormK * 1.15)
    ang += dt * 4.5 * k
    for (const p of mixers) p.rotation.x = ang
    bub.update(t, k, WY + stormK * 0.12, turb)
    boil.update(t, k * (1 + stormK * 0.45), WY + stormK * 0.07, turb)
    for (const pg of pumps) pg.position.y = k > 0 ? Math.sin(t * 40) * 0.004 * (1 + stormK * 0.4) : 0
    if (status === 'fault') lamp.visible = Math.floor(t * 2.5) % 2 === 0; else lamp.visible = true
    if (cfg.animate) cfg.animate(t, dt, k, status)
  }
  return group
}

export function build(opts = {}) {
  return buildBioTank(opts, {
    type: meta.type, W: meta.size.w, D: meta.size.d, size: meta.size,
    fAna: 0.13, fAnox: 0.25,
    bubbles: 2400, boilN: 380, bubbleSize: 0.07,
    zoneColors: { ana: P.bioDeep, anox: P.bio, aer: P.bioLight },
    signs: ['厌氧区', '缺氧区', '好氧区（微孔曝气）'],
  })
}
