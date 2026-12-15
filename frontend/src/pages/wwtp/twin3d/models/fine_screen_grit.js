// 自动整合：本文件独立，无外部资源；只依赖 three 与 ../core（只读）
import * as THREE from 'three'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import { M } from '../core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../core/builder.js'
import { C, P } from '../core/palette.js'

// ───────── 本文件内部工具（程序化几何/贴图，零外部资源）─────────
const _UP = new THREE.Vector3(0, 1, 0), _Q = new THREE.Quaternion(), _EU = new THREE.Euler()
const _TEX = {}
function canvasTex(key, size, draw, repeat = true) {
  if (_TEX[key]) return _TEX[key]
  const c = document.createElement('canvas'); c.width = c.height = size
  draw(c.getContext('2d'), size)
  const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; t.anisotropy = 4
  if (repeat) { t.wrapS = t.wrapT = THREE.RepeatWrapping }
  _TEX[key] = t; return t
}
let _seed = 7
function rnd() { _seed = (_seed * 16807) % 2147483647; return (_seed - 1) / 2147483646 }
function concreteTex() {
  return canvasTex('concrete', 256, (g, s) => {
    g.fillStyle = C.concreteLight; g.fillRect(0, 0, s, s)
    for (let i = 0; i < 2600; i++) { const v = 180 + rnd() * 50 | 0; g.fillStyle = `rgba(${v},${v + 2},${v + 4},0.35)`; g.fillRect(rnd() * s, rnd() * s, 1 + rnd() * 3, 1 + rnd() * 3) }
    g.strokeStyle = 'rgba(120,128,136,0.35)'; g.lineWidth = 1.2
    g.beginPath(); g.moveTo(0, s / 2); g.lineTo(s, s / 2); g.moveTo(s / 2, 0); g.lineTo(s / 2, s / 2); g.moveTo(0, 0); g.lineTo(0, s); g.stroke()
    g.fillStyle = 'rgba(110,118,126,0.4)'; for (const [x, y] of [[20, 20], [s / 2 - 20, 20], [20, s / 2 - 20], [s / 2 - 20, s / 2 - 20]]) { g.beginPath(); g.arc(x, y, 2, 0, 7); g.fill() }
  })
}
function gratingTex() {
  return canvasTex('grating', 128, (g, s) => {
    g.fillStyle = C.graphite; g.fillRect(0, 0, s, s)
    g.fillStyle = C.steelLight; for (let i = 0; i < 16; i++) g.fillRect(i * 8, 0, 2.5, s)
    g.fillStyle = C.steel; for (let j = 0; j < 4; j++) g.fillRect(0, j * 32, s, 2)
  })
}
function waterTex(base = C.influent) {
  return canvasTex('water' + base, 256, (g, s) => {
    g.fillStyle = base; g.fillRect(0, 0, s, s)
    for (let i = 0; i < 260; i++) {
      const x = rnd() * s, y = rnd() * s, l = 10 + rnd() * 40, a = 0.08 + rnd() * 0.18
      g.strokeStyle = `rgba(235,245,240,${a})`; g.lineWidth = 1 + rnd() * 1.5
      g.beginPath(); g.moveTo(x, y); g.quadraticCurveTo(x + l / 2, y + (rnd() - 0.5) * 6, x + l, y); g.stroke()
    }
  })
}
function frpTex(color = C.blueLight) {
  return canvasTex('frp' + color, 128, (g, s) => {
    g.fillStyle = color; g.fillRect(0, 0, s, s)
    for (let i = 0; i < 900; i++) { const a = rnd() * 0.08; g.fillStyle = `rgba(255,255,255,${a})`; g.fillRect(rnd() * s, rnd() * s, 2, 2) }
  })
}
function dotTex() {
  return canvasTex('dot', 64, (g, s) => {
    const gr = g.createRadialGradient(s / 2, s / 2, 0, s / 2, s / 2, s / 2)
    gr.addColorStop(0, 'rgba(255,255,255,1)'); gr.addColorStop(0.45, 'rgba(240,250,255,0.8)'); gr.addColorStop(1, 'rgba(255,255,255,0)')
    g.fillStyle = gr; g.fillRect(0, 0, s, s)
  }, false)
}
// 按世界尺寸缩放 UV（tile = 贴图覆盖米数）
function boxUV(w, h, d, tile = 3) {
  const g = new THREE.BoxGeometry(w, h, d), uv = g.attributes.uv
  const dims = [[d, h], [d, h], [w, d], [w, d], [w, h], [w, h]]
  for (let f = 0; f < 6; f++) for (let k = 0; k < 4; k++) { const i = f * 4 + k; uv.setXY(i, uv.getX(i) * dims[f][0] / tile, uv.getY(i) * dims[f][1] / tile) }
  return g
}
function tbox(pb, w, h, d, x, y, z, mat, tile = 3, ry = 0) { pb.add(boxUV(w, h, d, tile), mat, x, y + h / 2, z, 0, ry, 0) }
function planeXZ(pb, w, d, x, y, z, mat, tile = 1) {
  const g = new THREE.PlaneGeometry(w, d), uv = g.attributes.uv
  for (let i = 0; i < uv.count; i++) uv.setXY(i, uv.getX(i) * w / tile, uv.getY(i) * d / tile)
  pb.add(g, mat, x, y, z, -Math.PI / 2, 0, 0)
}
// 两点间圆柱（管道/杆件）
function cylAB(pb, a, b, r, mat, seg = 14, r2) {
  const A = new THREE.Vector3(a[0], a[1], a[2]), B = new THREE.Vector3(b[0], b[1], b[2])
  const d = B.clone().sub(A), len = d.length(); if (len < 1e-4) return
  _Q.setFromUnitVectors(_UP, d.normalize()); _EU.setFromQuaternion(_Q)
  pb.add(new THREE.CylinderGeometry(r2 ?? r, r, len, seg), mat, (a[0] + b[0]) / 2, (a[1] + b[1]) / 2, (a[2] + b[2]) / 2, _EU.x, _EU.y, _EU.z)
}
function pipeRun(pb, pts, r, mat, seg = 14, flange = true) {
  for (let i = 0; i < pts.length - 1; i++) cylAB(pb, pts[i], pts[i + 1], r, mat, seg)
  for (let i = 1; i < pts.length - 1; i++) pb.add(new THREE.SphereGeometry(r * 1.02, seg, 8), mat, ...pts[i])
  if (flange) for (const p of [pts[0], pts[pts.length - 1]]) pb.add(new THREE.SphereGeometry(r * 1.0, seg, 6), mat, ...p)
}
function flangeAB(pb, p, dir, r, mat) { // dir: 'x'|'y'|'z'
  const rot = dir === 'x' ? [0, 0, Math.PI / 2] : dir === 'z' ? [Math.PI / 2, 0, 0] : [0, 0, 0]
  pb.add(new THREE.CylinderGeometry(r * 1.45, r * 1.45, Math.max(0.03, r * 0.22), 18), mat, p[0], p[1], p[2], ...rot)
}
// 闸阀（阀体+阀盖+手轮），轴向 dir
function gateValve(pb, x, y, z, r, dir, bodyMat, wheelMat) {
  const rot = dir === 'x' ? [0, 0, Math.PI / 2] : [Math.PI / 2, 0, 0]
  pb.add(new THREE.CylinderGeometry(r * 1.3, r * 1.3, r * 1.6, 16), bodyMat, x, y, z, ...rot)
  flangeAB(pb, dir === 'x' ? [x - r * 0.85, y, z] : [x, y, z - r * 0.85], dir, r, bodyMat)
  flangeAB(pb, dir === 'x' ? [x + r * 0.85, y, z] : [x, y, z + r * 0.85], dir, r, bodyMat)
  pb.boxC(r * 1.2, r * 2.2, r * 0.9, x, y + r * 1.6, z, bodyMat)
  pb.cyl(r * 0.12, r * 1.4, x, y + r * 3.2, z, wheelMat, 8)
  pb.add(new THREE.TorusGeometry(r * 0.9, r * 0.09, 6, 20), wheelMat, x, y + r * 3.9, z, Math.PI / 2, 0, 0)
}
// 栏杆（立柱+扶手+中杆+踢脚板）
function rail(pb, x0, z0, x1, z1, y, mat, h = 1.05, toe = true) {
  const dx = x1 - x0, dz = z1 - z0, L = Math.hypot(dx, dz); if (L < 0.05) return
  const ry = Math.atan2(-dz, dx), n = Math.max(1, Math.round(L / 1.6)), mx = (x0 + x1) / 2, mz = (z0 + z1) / 2
  for (let i = 0; i <= n; i++) pb.cyl(0.022, h, x0 + dx * i / n, y + h / 2, z0 + dz * i / n, mat, 6)
  pb.add(new THREE.CylinderGeometry(0.024, 0.024, L, 6), mat, mx, y + h, mz, 0, ry, Math.PI / 2)
  pb.add(new THREE.CylinderGeometry(0.016, 0.016, L, 6), mat, mx, y + h * 0.52, mz, 0, ry, Math.PI / 2)
  if (toe) pb.boxC(L, 0.1, 0.008, mx, y + 0.05, mz, mat, 0, ry, 0)
}
function railPath(pb, pts, y, mat, h) { for (let i = 0; i < pts.length - 1; i++) rail(pb, pts[i][0], pts[i][1], pts[i + 1][0], pts[i + 1][1], y, mat, h) }
// 直爬梯（沿 +Z 面）
function ladder(pb, x, z, y0, y1, mat, cage = false) {
  const h = y1 - y0
  for (const s of [-0.22, 0.22]) pb.boxC(0.05, h + 1.0, 0.05, x + s, y0 + (h + 1.0) / 2, z, mat)
  for (let y = y0 + 0.3; y < y1; y += 0.3) pb.add(new THREE.CylinderGeometry(0.014, 0.014, 0.44, 6), mat, x, y, z, 0, 0, Math.PI / 2)
  if (cage) for (let y = y0 + 2.2; y < y1 + 1; y += 0.9) pb.add(new THREE.TorusGeometry(0.38, 0.015, 4, 16, Math.PI), mat, x, y, z + 0.02, Math.PI / 2, 0, Math.PI)
}
// 钢梯（沿 X 方向上升，dirX=±1）
function stair(pb, x0, z, y0, y1, w, dirX, mat, railMat) {
  const h = y1 - y0, run = h / Math.tan(Math.PI / 4.2), n = Math.round(h / 0.18), len = Math.hypot(run, h), ang = Math.atan2(h, run)
  for (const s of [-1, 1]) pb.boxC(len, 0.22, 0.05, x0 + dirX * run / 2, y0 + h / 2, z + s * w / 2, mat, 0, 0, dirX * ang)
  for (let i = 0; i < n; i++) pb.boxC(0.26, 0.03, w, x0 + dirX * (i + 0.5) * run / n, y0 + (i + 1) * h / n, z, mat)
  for (const s of [-1, 1]) {
    for (let i = 0; i <= 3; i++) { const t = i / 3; pb.cyl(0.02, 1.0, x0 + dirX * run * t, y0 + h * t + 0.5, z + s * w / 2, railMat, 6) }
    cylAB(pb, [x0, y0 + 1.0, z + s * w / 2], [x0 + dirX * run, y1 + 1.0, z + s * w / 2], 0.024, railMat, 6)
  }
  return run
}
// 上大下小的料斗/渣斗（锥台方箱）
function taperBox(wTop, dTop, wBot, dBot, h) {
  const g = new THREE.BoxGeometry(1, h, 1), p = g.attributes.position
  for (let i = 0; i < p.count; i++) { const top = p.getY(i) > 0; p.setX(i, p.getX(i) * (top ? wTop : wBot)); p.setZ(i, p.getZ(i) * (top ? dTop : dBot)) }
  g.computeVertexNormals(); return g
}
const lampColor = status => ({ run: P.run, idle: P.idle, fault: P.fault, maint: P.maint }[status] ?? P.run)
function lampMaterial(status) { const c = lampColor(status); return new THREE.MeshStandardMaterial({ color: c, emissive: c, emissiveIntensity: 1.4, roughness: 0.3 }) }
// 现场控制箱（立杆安装），lampPb 收集指示灯
function ctrlBox(pb, lampPb, x, y, z, ry, boxMat, poleMat) {
  const c = Math.cos(ry), s = Math.sin(ry)
  pb.cyl(0.03, 1.2, x - s * 0.05, y + 0.6, z - c * 0.05, poleMat, 8)
  pb.add(new THREE.BoxGeometry(0.5, 0.6, 0.22), boxMat, x, y + 1.35, z, 0, ry, 0)
  pb.add(new THREE.BoxGeometry(0.52, 0.04, 0.26), boxMat, x, y + 1.67, z, 0, ry, 0)
  lampPb.add(new THREE.CylinderGeometry(0.025, 0.025, 0.03, 10), LAMP_PLACE, x + s * 0.12 + c * -0.12, y + 1.5, z + c * 0.12 - s * -0.12, Math.PI / 2, ry, 0)
}
const LAMP_PLACE = new THREE.MeshBasicMaterial()
function makeLamps(group, lampPb, status) {
  const list = lampPb.parts.get(LAMP_PLACE); if (!list) return null
  lampPb.parts.delete(LAMP_PLACE); lampPb.parts.set(LAMP_PLACE, list)
  const [mesh] = lampPb.build(group, { cloneMaterials: false, shadow: false })
  mesh.material = lampMaterial(status); mesh.name = 'statusLamps'; return mesh
}
// 统一状态行为
const isRun = (s) => s === 'run'

export const meta = {
  type: 'fine_screen_grit',
  name: '细格栅及曝气沉砂池',
  refs: [
    '桥式双槽吸砂机：泵吸行车式，沿池顶轨道往返，双向吸砂、单向撇渣，行驶 2–5m/min http://www.manuallib.com/download/named/ec/technical-requirements-for-materials-and-engineering-equipment.pdf',
    '桥式除砂机及砂水分离器技术说明（主梁、走道板、端梁、驱动、吸砂泵、撇渣板）https://www.doczj.com/doc/1910324849.html',
    '西安第五污水厂：细格栅 4 台 + 曝气沉砂池 2 系列×2 格，桥式除砂桁车+罗茨风机+砂水分离器 https://emes.xauat.edu.cn/wscypt/dxwscqk/xasdwwsclc_ylc_.htm',
    '西安第八污水厂：转鼓格栅 φ1600、间隙 6mm，曝气沉砂池 2 组 18×2.6×4m https://emes.xauat.edu.cn/wscypt/dxwscqk/xasdbwsclc_jwzt_.htm',
    'GB50014 曝气沉砂池：有效水深 2–3m，宽深比 1–1.5，曝气 0.1–0.2m³/m³ 污水 http://shigongdaquan.max.book118.com/%E5%BB%BA%E7%AD%91%E8%A7%84%E8%8C%83/%E5%BB%BA%E7%AD%91%E8%A7%84%E8%8C%83GB/GB50014-2006%E5%AE%A4%E5%A4%96%E6%8E%92%E6%B0%B4%E8%AE%BE%E8%AE%A1%E8%A7%84%E8%8C%83%20%E6%AD%A3%E5%BC%8F%E7%89%88.pdf',
    '郑州新区污水厂细格栅及曝气沉砂池设计优化（转鼓细格栅、吸砂泵、砂水分离）https://csdqyfh.ijournals.cn/csdqyfh/article/pdf/250275',
    '细格栅检修平台黄色护栏、双格曝气沉砂桥式吸砂机、池壁堰口与螺旋砂水分离斜槽（图3/图4工业细部）',
  ],
  size: { w: 40, d: 14, h: 6 },
}

const DECK = 3.2, FLOOR = 0.4, WL_S = 2.5, WL_G = 2.3, ANG = 35 * Math.PI / 180

function slotTex() {
  return canvasTex('slots', 128, (g, s) => {
    g.fillStyle = C.stainless; g.fillRect(0, 0, s, s)
    g.fillStyle = C.steelDark; for (let i = 0; i < 32; i++) g.fillRect(0, i * 4, s, 1.6)
    g.fillStyle = C.metal; for (let j = 0; j < 4; j++) g.fillRect(j * 32, 0, 3, s)
  })
}
function foamTex() {
  return canvasTex('foam', 256, (g, s) => {
    g.clearRect(0, 0, s, s)
    for (let i = 0; i < 520; i++) { const r = 2 + rnd() * 9; g.fillStyle = `rgba(245,250,250,${0.15 + rnd() * 0.45})`; g.beginPath(); g.arc(rnd() * s, rnd() * s, r, 0, 7); g.fill() }
  })
}

// 转鼓式细格栅：local +Y 为螺旋轴（倾角 35°），原点为转鼓中心
function buildDrumScreen(mats, lowGpu = false) {
  const g = new THREE.Group(), axis = new THREE.Group(); axis.rotation.z = -(Math.PI / 2 - ANG); g.add(axis)
  const pb = new PartBuilder(), Lt = 6.2
  pb.add(new THREE.TorusGeometry(0.7, 0.05, 8, 32), mats.ss, 0, -0.62, 0, Math.PI / 2, 0, 0)      // 转鼓进口环
  pb.add(new THREE.TorusGeometry(0.7, 0.05, 8, 32), mats.ss, 0, 0.62, 0, Math.PI / 2, 0, 0)
  pb.cyl(0.72, 0.06, 0, 0.66, 0, mats.ss, 32)                                                         // 后端盘
  pb.cyl(0.21, Lt - 0.6, 0, 0.6 + (Lt - 0.6) / 2, 0, mats.ss, 20)                                     // 螺旋输送管
  for (const y of [1.6, 3.0, 4.4]) pb.cyl(0.26, 0.05, 0, y, 0, mats.ss, 20)                          // 法兰
  pb.boxC(0.6, 0.7, 0.6, 0, Lt + 0.05, 0, mats.ss)                                                    // 卸料箱
  pb.boxC(0.45, 0.5, 0.45, 0.35, Lt - 0.2, 0, mats.ss, 0, 0, 0.9)                                    // 卸料口
  pb.cyl(0.2, 0.32, 0, Lt + 0.55, 0, mats.dark, 18)                                                   // 减速机
  pb.cyl(0.15, 0.45, 0, Lt + 0.95, 0, mats.motor, 18)                                                 // 电机
  pb.cyl(0.16, 0.05, 0, Lt + 1.2, 0, mats.dark, 18)
  for (let k = 0; k < 6; k++) { const a = k / 6 * Math.PI * 2; pb.boxC(0.02, 0.38, 0.02, 0.15 * Math.cos(a), Lt + 0.95, 0.15 * Math.sin(a), mats.motor) }
  pb.cyl(0.035, 2.2, 0.3, 0.5, 0.0, mats.ss, 8, 0, 0, 0)                                              // 冲洗管
  // 转鼓罩壳与进水喉管（局部 -X 为倾角抬起后的上方）
  pb.boxC(0.05, 1.4, 1.62, -0.78, 0.02, 0, mats.ss)
  for (const s of [-1, 1]) pb.boxC(0.72, 1.38, 0.04, -0.38, 0.02, s * 0.8, mats.ss)
  pb.boxC(0.5, 0.36, 1.48, 0.4, -0.32, 0, mats.ss)
  pb.boxC(0.62, 0.06, 0.62, -0.2, 0.78, 0, mats.dark)
  pb.build(axis)
  const drum = new THREE.Mesh(new THREE.CylinderGeometry(0.68, 0.68, 1.22, 40, 1, true), mats.drum)
  drum.castShadow = true; axis.add(drum)
  // Stainless longitudinal bars rotate with the existing slotted screen drum.
  const barCount = lowGpu ? 24 : 32
  const bars = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.014, 0.014, 1.22, 6), mats.ss, barCount)
  const barMatrix = new THREE.Matrix4()
  for (let i = 0; i < barCount; i++) {
    const a = i * Math.PI * 2 / barCount
    barMatrix.makeTranslation(0.68 * Math.cos(a), 0, 0.68 * Math.sin(a)); bars.setMatrixAt(i, barMatrix)
  }
  bars.name = 'drum-screen-cage-bars'; bars.instanceMatrix.needsUpdate = true; bars.castShadow = !lowGpu; drum.add(bars)
  const lp = (y) => new THREE.Vector3(Math.sin(Math.PI / 2 - ANG) * y, Math.cos(Math.PI / 2 - ANG) * y, 0) // 轴向点（相对中心）
  return { group: g, drum, lp, Lt }
}

function buildBlower(mats) {
  const g = new THREE.Group(), pb = new PartBuilder()
  pb.box(2.2, 0.18, 1.1, 0, 0, 0, mats.dark)
  pb.add(roundedBoxGeo(0.8, 0.7, 0.62, 0.12), mats.body, -0.35, 0.62, 0)               // 罗茨风机机头
  pb.boxC(0.9, 0.12, 0.7, -0.35, 0.24, 0, mats.body)
  pb.add(new THREE.CylinderGeometry(0.24, 0.24, 0.7, 20), mats.motor, 0.55, 0.5, 0, 0, 0, Math.PI / 2) // 电机
  for (let k = 0; k < 8; k++) { const a = k / 8 * Math.PI * 2; pb.boxC(0.6, 0.025, 0.025, 0.55, 0.5 + 0.24 * Math.cos(a), 0.24 * Math.sin(a), mats.motor) }
  pb.boxC(1.1, 0.9, 0.12, 0.1, 0.65, 0.4, mats.guard)                                    // 皮带罩
  pb.cyl(0.22, 1.1, -0.35, 1.5, -0.15, mats.body, 20)                                    // 进口消声过滤器
  pb.cyl(0.26, 0.12, -0.35, 2.06, -0.15, mats.dark, 20)
  pb.add(new THREE.CylinderGeometry(0.2, 0.2, 0.9, 18), mats.body, -0.35, 0.45, -0.75, Math.PI / 2, 0, 0) // 出口消声器
  pb.cyl(0.08, 0.25, 0.25, 1.1, 0.0, mats.dark, 10)                                      // 压力表座
  pb.build(g)
  return g
}

export function build(opts = {}) {
  _seed = 11
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const status = opts.status || 'run'
  const lowGpu = !!opts.lowGpu
  const conc = new THREE.MeshStandardMaterial({ color: P.concreteTint, map: concreteTex(), roughness: 0.93 })
  const grate = new THREE.MeshStandardMaterial({ color: 0xffffff, map: gratingTex(), roughness: 0.55, metalness: 0.3 })
  const ss = new THREE.MeshStandardMaterial({ color: P.stainless, roughness: 0.42, metalness: 0.25 })
  const ssD = new THREE.MeshStandardMaterial({ color: P.stainless, roughness: 0.42, metalness: 0.25, side: THREE.DoubleSide })
  const stl = new THREE.MeshStandardMaterial({ color: P.metal, roughness: 0.5, metalness: 0.25 })
  const blueSteel = new THREE.MeshStandardMaterial({ color: P.blue, roughness: 0.45, metalness: 0.25 })
  const dtex = slotTex().clone(); dtex.needsUpdate = true; dtex.repeat.set(3, 1)
  const mats = {
    ss, dark: M.darkGray, motor: M.motorBlue, guard: M.yellow, body: new THREE.MeshStandardMaterial({ color: P.blue, roughness: 0.45, metalness: 0.25 }),
    drum: new THREE.MeshStandardMaterial({ color: 0xffffff, map: dtex, roughness: 0.4, metalness: 0.25, side: THREE.DoubleSide }),
  }
  const wtex = waterTex(C.influent).clone(); wtex.needsUpdate = true
  const water = new THREE.MeshStandardMaterial({ color: P.influentTint, map: wtex, roughness: 0.15, metalness: 0.1, transparent: true, opacity: 0.62, depthWrite: false })
  const ftex = foamTex().clone(); ftex.needsUpdate = true
  const foam = new THREE.MeshStandardMaterial({ map: ftex, transparent: true, depthWrite: false, roughness: 0.9 })
  const pb = new PartBuilder(), lampPb = new PartBuilder(), lampB = new PartBuilder(), wpb = new PartBuilder(), fpb = new PartBuilder()

  // ════════ 细格栅渠（x ∈ [-20,-9]，3 道渠）════════
  const SX0 = -20, SX1 = -9, chZ = [-2.1, 0, 2.1], CW = 1.6
  tbox(pb, SX1 - SX0, FLOOR, 6.8, (SX0 + SX1) / 2, 0, 0, conc)
  for (const s of [-1, 1]) tbox(pb, SX1 - SX0, DECK - FLOOR, 0.5, (SX0 + SX1) / 2, FLOOR, s * 3.15, conc)
  for (const s of [-1, 1]) tbox(pb, SX1 - SX0 + 0.4 - 1.4, DECK - FLOOR, 0.5, (SX0 + 1.0 + SX1) / 2, FLOOR, s * 1.05, conc)
  tbox(pb, 0.4, DECK - FLOOR, 6.8, SX0 + 0.2, FLOOR, 0, conc)
  pipeRun(pb, [[-21.8, 1.4, 0], [SX0, 1.4, 0]], 0.6, stl, 24); flangeAB(pb, [SX0 - 0.05, 1.4, 0], 'x', 0.6, stl)
  planeXZ(wpb, SX1 - SX0 - 0.4, 6.3, (SX0 + 0.4 + SX1) / 2, WL_S, 0, water, 4)
  for (const [xa, xb] of [[-19.5, -18.7], [-13.4, -10.8]]) {
    planeXZ(pb, xb - xa, 5.8, (xa + xb) / 2, DECK + 0.02, 0, grate, 1)
    for (const s of [-1, 1]) pb.boxC(xb - xa, 0.16, 0.08, (xa + xb) / 2, DECK - 0.06, s * 2.88, stl)
  }
  // 渠道插板闸门
  for (const z of chZ) {
    for (const s of [-1, 1]) pb.boxC(0.14, DECK + 1.2 - FLOOR, 0.1, -19.1, (DECK + 1.2 + FLOOR) / 2, z + s * (CW / 2 - 0.03), M.midGray)
    pb.boxC(0.14, 0.16, CW + 0.08, -19.1, DECK + 1.2, z, M.midGray)
    pb.boxC(0.06, 0.8, CW - 0.1, -19.1, DECK + 0.3, z, M.midGray)
    pb.add(new THREE.TorusGeometry(0.18, 0.02, 6, 18), M.red, -19.1, DECK + 1.45, z, Math.PI / 2, 0, 0)
  }
  // 转鼓格栅 ×3
  const drums = [], DX = -17.3, DY = 1.15
  chZ.forEach((z, i) => {
    const d = buildDrumScreen(mats, lowGpu); d.group.position.set(DX, DY, z); d.group.name = 'drum-screen-' + (i + 1)
    group.add(d.group); drums.push(d)
    // 支架：螺旋管 → 格栅平台
    const p = d.lp(4.6).add(new THREE.Vector3(DX, DY, z))
    for (const s of [-1, 1]) cylAB(pb, [p.x, p.y - 0.2, z + s * 0.25], [p.x, DECK, z + s * 0.45], 0.04, stl, 8)
    pb.boxC(0.12, 0.08, 0.7, p.x, p.y - 0.2, z, stl)
    const t = d.lp(d.Lt - 0.2).add(new THREE.Vector3(DX, DY, z))
    cylAB(pb, [t.x + 0.4, t.y - 0.35, z], [-11.8, DECK + 1.25, z], 0.17, ss, 14) // 卸料溜管
    ctrlBox(pb, lampPb, -14.6 + i * 0.7, DECK, -3.1, 0, M.ivory, stl)
  })
  // 无轴螺旋输送机（沿 Z）+ 落料管 + 渣斗
  const CX = -11.8, CY = DECK + 0.9, Z0 = -3.0, Z1 = 4.4
  const conv = new THREE.Group(); conv.name = 'conveyor-1'
  const cp = new PartBuilder()
  cp.add(new THREE.CylinderGeometry(0.22, 0.22, Z1 - Z0, 20, 1, true, -Math.PI / 2, Math.PI), ssD, CX, CY, (Z0 + Z1) / 2, Math.PI / 2, 0, 0)
  for (const s of [-1, 1]) cp.boxC(0.02, 0.2, Z1 - Z0, CX + s * 0.22, CY + 0.1, (Z0 + Z1) / 2, ssD)
  for (const z of [Z0, Z1]) cp.boxC(0.46, 0.44, 0.02, CX, CY, z, ssD)
  for (const [a, b] of [[Z0, -2.5], [-1.7, -0.4], [0.4, 1.7], [2.5, Z1]]) cp.boxC(0.5, 0.02, b - a, CX, CY + 0.21, (a + b) / 2, ssD)
  for (const z of [-2.6, -0.8, 0.8, 2.6]) { for (const s of [-1, 1]) cp.boxC(0.06, CY - DECK - 0.2, 0.06, CX + s * 0.25, (CY + DECK - 0.2) / 2, z, ssD); cp.boxC(0.6, 0.06, 0.1, CX, CY - 0.24, z, ssD) }
  cp.boxC(0.36, 0.36, 0.32, CX, CY, Z0 - 0.2, M.darkGray)
  cp.add(new THREE.CylinderGeometry(0.13, 0.13, 0.42, 16), M.motorBlue, CX + 0.36, CY, Z0 - 0.2, 0, 0, Math.PI / 2)
  cylAB(cp, [CX, CY - 0.2, Z1 - 0.3], [CX, 1.45, Z1 - 0.3], 0.18, ssD, 14)
  for (const s of [-1, 1]) cp.boxC(0.06, CY - 0.3, 0.06, CX + s * 0.25, (CY - 0.3) / 2, Z1 - 0.3, ssD)
  cp.build(conv); group.add(conv)
  const helix = new THREE.Group(); helix.position.set(CX, CY, 0)
  const curve = new THREE.Curve(), HL = Z1 - Z0 - 0.2, turns = HL / 0.24
  curve.getPoint = (t, out = new THREE.Vector3()) => out.set(0.17 * Math.cos(t * turns * Math.PI * 2), 0.17 * Math.sin(t * turns * Math.PI * 2), Z0 + 0.1 + t * HL)
  helix.add(new THREE.Mesh(new THREE.TubeGeometry(curve, Math.round(turns * 24), 0.022, 5, false), stl)); conv.add(helix)
  const binMat = new THREE.MeshStandardMaterial({ color: P.green, roughness: 0.55, metalness: 0.3 })
  pb.add(taperBox(1.5, 1.2, 1.2, 0.95, 1.0), binMat, CX, 0.65, Z1 - 0.3)
  pb.add(taperBox(1.36, 1.06, 1.36, 1.06, 0.1), M.sludgeCake, CX, 1.12, Z1 - 0.3)
  for (const sx of [-0.45, 0.45]) for (const sz of [-0.35, 0.35]) pb.add(new THREE.CylinderGeometry(0.08, 0.08, 0.06, 12), M.darkGray, CX + sx, 0.08, Z1 - 0.3 + sz, Math.PI / 2, 0, 0)
  // 格栅渠栏杆
  for (const s of [-1, 1]) rail(pb, SX0, s * 3.4, s > 0 ? -12.4 : SX1, s * 3.4, DECK, M.railing)
  rail(pb, -11.2, 3.4, SX1, 3.4, DECK, M.railing)
  rail(pb, SX0, -3.4, SX0, 3.4, DECK, M.railing)
  for (const s of [-1, 1]) for (const [xa, xb] of [[-18.7, -13.4], [-10.8, SX1]]) rail(pb, xa, s * 2.9, xb, s * 2.9, DECK, M.railing)
  // 细格栅出料检修平台：补齐黄色安全护栏（该段走道原先敞开）
  rail(pb, -13.35, -2.95, -10.85, -2.95, DECK, M.railing, 1.12)
  rail(pb, -13.35, 2.95, -10.85, 2.95, DECK, M.railing, 1.12)
  rail(pb, -13.35, -2.95, -13.35, -2.2, DECK, M.railing, 1.12)
  rail(pb, -13.35, 2.2, -13.35, 2.95, DECK, M.railing, 1.12)
  rail(pb, -10.85, -2.95, -10.85, 2.95, DECK, M.railing, 1.12)

  // ════════ 曝气沉砂池（2 格，x ∈ [-9,17]）════════
  const GX0 = -9, GX1 = 17, CX0 = -7.1, CX1 = 15.0
  tbox(pb, GX1 - GX0, FLOOR, 9.6, (GX0 + GX1) / 2, 0, 0, conc)
  for (const s of [-1, 1]) tbox(pb, GX1 - GX0, DECK - FLOOR, 0.5, (GX0 + GX1) / 2, FLOOR, s * 4.55, conc)
  tbox(pb, CX1 - CX0, DECK - FLOOR, 0.6, (CX0 + CX1) / 2, FLOOR, 0, conc)
  for (const s of [-1, 1]) tbox(pb, 0.4, DECK - FLOOR, 0.9, GX0 + 0.2, FLOOR, s * 3.85, conc)
  tbox(pb, 0.4, DECK - FLOOR, 8.6, CX0 - 0.2, FLOOR, 0, conc)
  tbox(pb, 0.4, DECK - FLOOR, 8.6, CX1 + 0.2, FLOOR, 0, conc)
  tbox(pb, 0.4, DECK - FLOOR, 8.6, GX1 - 0.2, FLOOR, 0, conc)
  planeXZ(wpb, 1.2, 8.6, CX1 + 1.0, WL_G - 0.25, 0, water, 4)
  const gritW = CX1 - GX0, gritD = 8.6
  const gritGeo = new THREE.PlaneGeometry(gritW, gritD, 10, 6); gritGeo.rotateX(-Math.PI / 2)
  const guv = gritGeo.attributes.uv
  for (let i = 0; i < guv.count; i++) guv.setXY(i, guv.getX(i) * gritW / 4, guv.getY(i) * gritD / 4)
  const gritBase = Float32Array.from(gritGeo.attributes.position.array)
  const gritWater = new THREE.Mesh(gritGeo, water)
  gritWater.position.set((GX0 + CX1) / 2, WL_G, 0); gritWater.receiveShadow = false; group.add(gritWater)
  // 出水堰板 + 出水管
  pb.boxC(0.06, 0.3, 8.6, CX1 + 0.43, DECK - 0.75, 0, ss)
  for (let z = -4.05; z <= 4.05; z += 0.32) pb.boxC(0.07, 0.14, 0.07, CX1 + 0.5, DECK - 0.58, z, ss)
  pb.boxC(0.08, 0.035, 8.3, CX1 + 0.56, DECK - 0.7, 0, ss)
  // Continuous V-notch crest meters flow evenly across each outlet lane.
  for (const s of [-1, 1]) {
    const weir = new THREE.Shape(), width = 3.8, teeth = 12
    weir.moveTo(-width / 2, 0); weir.lineTo(width / 2, 0); weir.lineTo(width / 2, 0.32)
    for (let i = teeth - 1; i >= 0; i--) {
      const z = -width / 2 + i * width / teeth
      weir.lineTo(z + width / teeth / 2, 0.17); weir.lineTo(z, 0.32)
    }
    weir.closePath()
    pb.add(new THREE.ShapeGeometry(weir), ssD, CX1 + 0.47, WL_G - 0.17, s * 2.2, 0, Math.PI / 2)
    pb.boxC(0.2, 0.055, 3.8, CX0 - 0.08, WL_G + 0.15, s * 2.2, ss) // 进水配水堰压条
  }
  pipeRun(pb, [[GX1, 1.2, 0], [19.6, 1.2, 0]], 0.55, stl, 22); flangeAB(pb, [GX1 + 0.05, 1.2, 0], 'x', 0.55, stl)
  // 配水渠/出水渠盖板走道
  planeXZ(pb, 1.5, 8.6, (GX0 + 0.4 + CX0 - 0.4) / 2, DECK + 0.02, 0, grate, 1)
  planeXZ(pb, 1.2, 8.6, CX1 + 1.0, DECK + 0.02, 0, grate, 1)
  // 轨道（池顶）
  const RZ = 4.55
  for (const s of [-1, 1]) { pb.boxC(GX1 - GX0 - 3.6, 0.1, 0.08, (CX0 + CX1) / 2, DECK + 0.05, s * RZ, stl); pb.boxC(GX1 - GX0 - 3.6, 0.03, 0.16, (CX0 + CX1) / 2, DECK + 0.015, s * RZ, stl) }
  // 曝气：空气总管（中隔墙顶）+ 下降支管
  const AY = DECK + 0.32
  pipeRun(pb, [[CX0 + 0.3, AY, 0], [CX1 - 0.3, AY, 0]], 0.11, M.pipeYellow, 12)
  for (let x = CX0 + 1.0; x < CX1 - 0.5; x += 2.0) for (const s of [-1, 1]) {
    pipeRun(pb, [[x, AY, 0], [x, AY, s * 0.42], [x, FLOOR + 0.5, s * 0.42]], 0.035, M.pipeYellow, 8, false)
    pb.boxC(0.12, 0.12, 0.08, x, AY + 0.04, s * 0.2, M.darkGray)
  }
  for (let x = CX0 + 1.0; x < CX1 - 0.5; x += 2.0) pb.boxC(0.1, 0.32, 0.3, x, DECK + 0.16, 0, stl)
  // Floor aeration laterals connect every existing downcomer to coarse-bubble outlets.
  for (const s of [-1, 1]) {
    cylAB(pb, [CX0 + 0.6, FLOOR + 0.5, s * 0.42], [CX1 - 0.5, FLOOR + 0.5, s * 0.42], 0.05, M.pipeYellow, 10)
    for (let x = CX0 + 1.0; x < CX1 - 0.5; x += 2.0) {
      cylAB(pb, [x, FLOOR + 0.5, s * 0.42], [x, FLOOR + 0.5, s * 1.2], 0.032, M.pipeYellow, 8)
      if (!lowGpu) for (const z of [0.65, 0.95, 1.2]) pb.cyl(0.047, 0.08, x, FLOOR + 0.52, s * z, M.darkGray, 8)
    }
  }
  // 鼓风机 ×2（罗茨）+ 送风管
  const blowers = []
  for (let i = 0; i < 2; i++) {
    const b = buildBlower(mats); b.position.set(-5.0 + i * 2.6, 0.12, 6.4); b.name = 'blower-' + (i + 1); group.add(b); blowers.push(b)
    pipeRun(pb, [[-5.35 + i * 2.6, 0.57, 5.6], [-5.35 + i * 2.6, 0.57, 5.35], [-5.35 + i * 2.6, 1.6, 5.35]], 0.1, M.pipeYellow, 12, false)
    gateValve(pb, -5.35 + i * 2.6, 1.15, 5.35, 0.1, 'x', M.darkGray, M.red)
  }
  tbox(pb, 6.0, 0.12, 2.2, -3.7, 0, 6.4, conc)
  pipeRun(pb, [[-5.35, 1.6, 5.35], [-2.75, 1.6, 5.35], [-1.9, 1.6, 5.35], [-1.9, 1.6, 5.35]], 0.12, M.pipeYellow, 12, false)
  pipeRun(pb, [[-1.9, 1.6, 5.35], [-7.4, 1.6, 5.35], [-7.4, AY + 0.5, 5.35], [-7.4, AY + 0.5, 0], [CX0 + 0.3, AY + 0.5, 0], [CX0 + 0.3, AY, 0]], 0.12, M.pipeYellow, 12, false)
  // 排砂槽（池外侧）
  const TZ = 5.15
  for (const s of [-1, 1]) {
    pb.add(new THREE.CylinderGeometry(0.2, 0.2, CX1 - CX0, 16, 1, true, -Math.PI / 2, Math.PI), ssD, (CX0 + CX1) / 2, DECK - 0.3, s * TZ, 0, 0, Math.PI / 2)
    for (let x = CX0 + 0.5; x < CX1; x += 2.5) pb.boxC(0.08, 0.08, 0.5, x, DECK - 0.52, s * (TZ - 0.25), stl)
  }
  pipeRun(pb, [[CX1, DECK - 0.4, TZ], [CX1 + 1.2, DECK - 0.4, TZ], [17.9, 1.9, TZ]], 0.1, stl, 10, false)
  pipeRun(pb, [[CX1, DECK - 0.4, -TZ], [17.9, DECK - 0.4, -TZ], [17.9, 1.9, -TZ], [17.9, 1.9, TZ]], 0.1, stl, 10, false)
  // 砂水分离器（螺旋式）
  const sep = new THREE.Group(); sep.name = 'sand-separator'
  const sp = new PartBuilder(), SXc = 17.9, SZc = 5.6
  sp.add(taperBox(1.4, 1.1, 0.6, 0.5, 0.9), ss, SXc, 1.55, SZc)
  sp.box(1.42, 0.25, 1.12, SXc, 2.0, SZc, ss)
  for (const sx of [-0.6, 0.6]) for (const sz of [-0.45, 0.45]) sp.box(0.08, 1.2, 0.08, SXc + sx, 0, SZc + sz, ss)
  const a0 = [SXc + 0.3, 1.4, SZc], a1 = [SXc + 3.2, 2.9, SZc] // 倾斜螺旋槽
  cylAB(sp, a0, a1, 0.2, ss, 18)
  {
    const len = Math.hypot(a1[0] - a0[0], a1[1] - a0[1]), ang = Math.atan2(a1[1] - a0[1], a1[0] - a0[0])
    const mx = (a0[0] + a1[0]) / 2, my = (a0[1] + a1[1]) / 2
    for (const s of [-1, 1]) sp.boxC(len, 0.2, 0.025, mx, my + 0.04, SZc + s * 0.2, ss, 0, 0, ang)
    sp.boxC(len, 0.02, 0.36, mx, my - 0.16, SZc, ss, 0, 0, ang)
    for (let i = 0; i < 7; i++) {
      const t = 0.14 + i * 0.11
      sp.boxC(0.1, 0.02, 0.32, a0[0] + (a1[0] - a0[0]) * t, a0[1] + (a1[1] - a0[1]) * t + 0.07, SZc, ss, 0, 0, ang)
    }
    pipeRun(sp, [[a0[0] + 0.05, a0[1] + 0.32, SZc], [a1[0] - 0.15, a1[1] + 0.26, SZc]], 0.022, ss, 8, false)
  }
  sp.boxC(0.35, 0.35, 0.35, a1[0] + 0.15, a1[1] + 0.1, SZc, M.darkGray)
  sp.add(new THREE.CylinderGeometry(0.13, 0.13, 0.4, 16), M.motorBlue, a1[0] + 0.15, a1[1] + 0.45, SZc)
  sp.boxC(0.3, 0.5, 0.3, a1[0] - 0.1, a1[1] - 0.45, SZc, ss)
  for (const t of [0.45, 0.85]) { const x = a0[0] + (a1[0] - a0[0]) * t, y = a0[1] + (a1[1] - a0[1]) * t; sp.box(0.08, y - 0.15, 0.08, x, 0, SZc - 0.2, ss); sp.box(0.08, y - 0.15, 0.08, x, 0, SZc + 0.2, ss) }
  pipeRun(sp, [[SXc - 0.7, 2.0, SZc], [SXc - 1.2, 2.0, SZc], [SXc - 1.2, 0.3, SZc]], 0.07, ss, 10, false)  // 溢流
  // Classifier feed baffle, overflow lip, drain valve and inclined-trough service covers.
  sp.boxC(0.06, 0.4, 0.78, SXc - 0.32, 2.12, SZc, ss)
  sp.boxC(0.1, 0.06, 0.85, SXc - 0.66, 2.14, SZc, M.darkGray)
  pipeRun(sp, [[SXc, 1.1, SZc], [SXc, 0.5, SZc], [SXc - 0.55, 0.5, SZc]], 0.055, M.pipeGray, 8, false)
  gateValve(sp, SXc - 0.35, 0.5, SZc, 0.055, 'x', M.darkGray, M.yellow)
  if (!lowGpu) for (const t of [0.3, 0.6, 0.8]) {
    const x = a0[0] + (a1[0] - a0[0]) * t, y = a0[1] + (a1[1] - a0[1]) * t
    sp.boxC(0.25, 0.025, 0.24, x, y + 0.17, SZc, M.darkGray, 0, 0, Math.atan2(1.5, 2.9))
    sp.boxC(0.06, 0.06, 0.12, x, y + 0.23, SZc, ss)
  }
  sp.build(sep); group.add(sep)
  pb.add(taperBox(1.3, 1.0, 1.1, 0.85, 0.8), binMat, a1[0] - 0.1, 0.55, SZc)
  pb.add(taperBox(1.15, 0.85, 1.15, 0.85, 0.08), new THREE.MeshStandardMaterial({ color: P.sand, roughness: 0.95 }), a1[0] - 0.1, 0.92, SZc)
  // 池端栏杆
  rail(pb, GX1, -4.8, GX1, 4.8, DECK, M.railing)
  for (const s of [-1, 1]) rail(pb, GX0, s * 4.8, GX0, s * 3.4, DECK, M.railing)
  for (const s of [-1, 1]) rail(pb, CX1 + 0.4, s * 4.8, GX1, s * 4.8, DECK, M.railing)
  // 气泡（曝气侧）与表面翻滚
  for (const s of [-1, 1]) planeXZ(fpb, CX1 - CX0 - 0.4, 1.6, (CX0 + CX1) / 2, WL_G + 0.012, s * 1.2, foam, 2)

  // ── 桥式吸砂机（往返行走）──
  const bridge = new THREE.Group(); bridge.name = 'sand-bridge'
  const bp = new PartBuilder(), BY = DECK + 0.95, SPAN = 2 * RZ + 0.5
  // Runway baseplates, end stops and resilient buffers stay within the existing pool footprint.
  for (const s of [-1, 1]) {
    for (let x = CX0 + 0.5; x < CX1; x += 1.8) {
      pb.boxC(0.32, 0.035, 0.28, x, DECK + 0.018, s * RZ, M.steel)
      if (!lowGpu) for (const dz of [-0.11, 0.11]) pb.cyl(0.025, 0.055, x, DECK + 0.055, s * RZ + dz, M.darkGray, 6)
    }
    for (const x of [CX0, CX1 - 0.1]) {
      pb.boxC(0.18, 0.28, 0.3, x, DECK + 0.14, s * RZ, M.steel)
      pb.boxC(0.12, 0.16, 0.18, x + (x < 0 ? 0.14 : -0.14), DECK + 0.18, s * RZ, M.rubber)
    }
  }
  for (const sx of [-0.55, 0.55]) { bp.boxC(0.16, 0.5, SPAN, sx, BY, 0, blueSteel); bp.boxC(0.26, 0.04, SPAN, sx, BY + 0.27, 0, blueSteel) }
  for (let i = 0; i < 5; i++) {
    const zA = -SPAN / 2 + 0.55 + i * (SPAN - 1.1) / 5, zB = zA + (SPAN - 1.1) / 5
    cylAB(bp, [-0.55, BY + 0.14, zA], [0.55, BY - 0.16, zB], 0.028, blueSteel, 6)
    cylAB(bp, [0.55, BY + 0.14, zA], [-0.55, BY - 0.16, zB], 0.028, blueSteel, 6)
  }
  for (let z = -RZ; z <= RZ + 0.01; z += RZ / 3) bp.boxC(1.1, 0.12, 0.1, 0, BY - 0.18, z, blueSteel)
  for (const s of [-1, 1]) for (const sx of [-0.86, 0.86]) bp.boxC(0.1, 0.12, 0.14, sx, DECK + 0.52, s * (RZ + 0.18), M.darkGray)
  planeXZ(bp, 1.2, SPAN - 0.3, 0, BY + 0.3, 0, grate, 1)
  for (const sx of [-0.62, 0.62]) rail(bp, sx, -SPAN / 2 + 0.2, sx, SPAN / 2 - 0.2, BY + 0.3, M.railing)
  for (const s of [-1, 1]) {
    const z = s * RZ
    bp.boxC(1.9, 0.42, 0.42, 0, DECK + 0.45, z, blueSteel)                                       // 端梁
    for (const sx of [-0.7, 0.7]) bp.add(new THREE.CylinderGeometry(0.16, 0.16, 0.12, 18), M.darkGray, sx, DECK + 0.26, z, Math.PI / 2, 0, 0)
    bp.boxC(0.3, 0.3, 0.3, 0.55, DECK + 0.82, z + s * 0.05, M.darkGray)                       // 驱动
    bp.add(new THREE.CylinderGeometry(0.12, 0.12, 0.38, 14), M.motorBlue, 0.55, DECK + 0.82, z - s * 0.3, Math.PI / 2, 0, 0)
    bp.boxC(0.06, BY - DECK - 0.4, 0.06, -0.55, (BY + DECK + 0.4) / 2, z, blueSteel)
  }
  // 吸砂泵 + 排砂管 + 撇渣板（每格）
  for (const s of [-1, 1]) {
    const z = s * 3.0
    cylAB(bp, [-0.2, BY + 0.2, z], [-0.2, FLOOR + 0.8, z], 0.08, ss, 10)
    bp.cyl(0.2, 0.5, -0.2, FLOOR + 0.55, z, M.motorBlue, 16)
    bp.cyl(0.24, 0.16, -0.2, FLOOR + 0.25, z, M.darkGray, 16)
    pipeRun(bp, [[-0.2, BY + 0.2, z], [-0.2, BY + 0.55, z], [-0.2, BY + 0.55, s * (TZ - 0.05)], [-0.2, DECK - 0.2, s * (TZ - 0.05)]], 0.07, ss, 10, false)
    for (const sx of [-1, 1]) cylAB(bp, [0.75, BY - 0.15, z + sx * 1.4], [0.85, WL_G + 0.25, z + sx * 1.4], 0.03, ss, 6)
    bp.boxC(0.05, 0.55, 3.4, 0.85, WL_G, z, ss)                                                     // 撇渣板
  }
  bp.box(0.6, 1.0, 0.35, -0.2, BY + 0.3, 0.3, M.ivory)                                                // 控制柜
  // Bolted wheel bearings and anti-lift brackets travel with the bridge.
  for (const s of [-1, 1]) for (const x of [-0.7, 0.7]) {
    bp.boxC(0.28, 0.22, 0.08, x, DECK + 0.3, s * (RZ + 0.1), M.steel)
    bp.cyl(0.065, 0.1, x, DECK + 0.26, s * (RZ + 0.14), M.darkGray, 12, Math.PI / 2)
    bp.boxC(0.08, 0.3, 0.045, x, DECK + 0.19, s * (RZ + 0.2), M.steel)
    bp.boxC(0.08, 0.04, 0.12, x, DECK + 0.06, s * (RZ + 0.16), M.steel)
  }
  lampB.add(new THREE.CylinderGeometry(0.03, 0.03, 0.03, 10), LAMP_PLACE, -0.05, BY + 1.15, 0.48, Math.PI / 2, 0, 0)
  bp.build(bridge); group.add(bridge)
  const bridgeLamp = makeLamps(bridge, lampB, status)

  // 气泡粒子
  const NB = lowGpu ? 320 : 700, bpos = new Float32Array(NB * 3), bvel = new Float32Array(NB)
  for (let i = 0; i < NB; i++) {
    const s = i % 2 ? 1 : -1
    bpos[i * 3] = CX0 + 0.3 + rnd() * (CX1 - CX0 - 0.6); bpos[i * 3 + 1] = FLOOR + 0.5 + rnd() * (WL_G - FLOOR - 0.5); bpos[i * 3 + 2] = s * (0.45 + rnd() * 1.1)
    bvel[i] = 0.35 + rnd() * 0.4
  }
  const bgeo = new THREE.BufferGeometry(); bgeo.setAttribute('position', new THREE.BufferAttribute(bpos, 3))
  const bubbles = new THREE.Points(bgeo, new THREE.PointsMaterial({ map: dotTex(), size: 0.13, transparent: true, opacity: 0.85, depthWrite: false, color: P.bubble }))
  bubbles.name = 'bubbles'; bubbles.frustumCulled = false; group.add(bubbles)

  pb.build(group)
  const lamps = makeLamps(group, lampPb, status)
  const [waterMesh] = wpb.build(group, { shadow: false, cloneMaterials: false }), [foamMesh] = fpb.build(group, { shadow: false })

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, DECK + 3, 0)
  group.userData.equip = [
    ...drums.map((d, i) => ({ key: 'drum-screen-' + (i + 1), category: '格栅机', object: d.group })),
    { key: 'conveyor-1', category: '螺旋输送机', object: conv },
    { key: 'sand-bridge', category: '吸砂机', object: bridge },
    { key: 'sand-separator', category: '砂水分离器', object: sep },
    ...blowers.map((b, i) => ({ key: 'blower-' + (i + 1), category: '鼓风机', object: b })),
  ]
  let cur = status, bx = 2.0, bdir = 1
  bridge.position.x = bx
  group.userData.setStatus = (s) => { if (s === cur) return; cur = s; const c = lampColor(s); for (const l of [bridgeLamp, lamps]) if (l) { l.material.color.setHex(c); l.material.emissive?.setHex(c) } }
  group.userData.animate = (t, dt, st = cur, stormIntensity = 0) => {
    const storm = THREE.MathUtils.clamp(Number(stormIntensity) || 0, 0, 1)
    const run = isRun(st)
    const flow = (run ? 0.06 : 0.012) * (1 + storm * 2.8)
    water.map.offset.x -= dt * flow
    waterMesh.position.y = storm * 0.1
    gritWater.position.y = WL_G + storm * 0.16
    const gpos = gritGeo.attributes.position, amp = 0.01 + storm * 0.09, spd = 1.05 + storm * 2.6
    for (let i = 0; i < gpos.count; i++) {
      const x = gritBase[i * 3], z = gritBase[i * 3 + 2]
      gpos.setY(i, gritBase[i * 3 + 1] + amp * (Math.sin(x * 0.62 + t * spd) * 0.66 + Math.sin(z * 0.88 - t * spd * 0.82) * 0.46))
    }
    gpos.needsUpdate = true
    if (!run) return
    foamMesh.material.map.offset.x -= dt * (0.05 + storm * 0.14)
    foamMesh.material.map.offset.y = Math.sin(t * (0.7 + storm * 2.2)) * (0.05 + storm * 0.08)
    drums.forEach(d => { d.drum.rotation.y += dt * (0.9 + storm * 1.4) })
    helix.rotation.z -= dt * (2.2 + storm * 1.6)
    bx += bdir * dt * 0.7 * (1 + storm * 2.4)
    if (bx > CX1 - 1.6) { bx = CX1 - 1.6; bdir = -1 } else if (bx < CX0 + 1.4) { bx = CX0 + 1.4; bdir = 1 }
    bridge.position.x = bx
    const p = bgeo.attributes.position.array, rise = 1 + storm * 1.8
    for (let i = 0; i < NB; i++) { p[i * 3 + 1] += bvel[i] * dt * rise; if (p[i * 3 + 1] > WL_G + storm * 0.16) p[i * 3 + 1] = FLOOR + 0.5 }
    bgeo.attributes.position.needsUpdate = true
    bubbles.material.size = 0.13 + storm * 0.07
  }
  if (opts.scale) group.scale.setScalar(opts.scale)
  return group
}
