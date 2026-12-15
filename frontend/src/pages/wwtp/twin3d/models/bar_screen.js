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
// 压型钢板：竖向波峰 + 横缝 + 自攻钉，tile≈2m 时波距约 12cm
function corrugatedTex() {
  return canvasTex('corrug-panel', 128, (g, s) => {
    g.fillStyle = C.panel; g.fillRect(0, 0, s, s)
    for (let x = 0; x < s; x++) {
      const wave = Math.sin((x / s) * Math.PI * 18)
      const v = 196 + wave * 34
      g.fillStyle = `rgb(${v | 0},${(v + 6) | 0},${(v + 12) | 0})`
      g.fillRect(x, 0, 1, s)
    }
    g.strokeStyle = 'rgba(62,76,94,0.62)'; g.lineWidth = 1.4
    for (let y = 0; y < s; y += 32) { g.beginPath(); g.moveTo(0, y); g.lineTo(s, y); g.stroke() }
    g.fillStyle = 'rgba(48,58,74,0.75)'
    for (let y = 6; y < s; y += 32) for (let x = 6; x < s; x += 14) g.fillRect(x, y, 1.5, 1.5)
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
  type: 'bar_screen',
  name: '粗格栅及进水泵房',
  refs: [
    'GSHP 回转耙式格栅除污机结构（驱动、机架、栅条、齿耙牵引链，安装角 75°）http://www.zgcrhb.com/show/74.html',
    'GSHZ 回转式格栅除污机安装尺寸（倾角60–80°，排渣高度400–1200mm）https://www.ysqwj.com/jscs/732.html',
    '回转式机械粗格栅+无轴螺旋输送机技术要求（耙齿、链条、渣车）https://zjjcmspublic.oss-cn-hangzhou-zwynet-d01-a.internet.cloud.zj.gov.cn/jcms_files/jcms1/web2760/site/attach/-1/2401261854478191062.pdf',
    '新航城西区再生水厂 粗格栅间及进水泵房设备表（潜污泵4用1备、回转式格栅 1.2m×75°、无轴螺旋、3t 电动葫芦）https://www.bjdx.gov.cn/docs/2018-08/20180803125314917780.pdf',
    '西安第五污水厂：提升泵房潜水污水泵 3用1备 https://emes.xauat.edu.cn/wscypt/dxwscqk/xasdwwsclc_ylc_.htm',
    '现场照片参考：兰江 GSHZ 回转式格栅 https://yang2019.cn.goepe.com/apollo/prodetail-16203204.html',
    '进水泵房工业外立面：压型钢板、防噪百叶进风窗、黄色雨棚大门与屋顶通风机（图4厂房肌理）',
  ],
  size: { w: 31, d: 16, h: 9.2 },
}

const DECK = 2.4, FLOOR = 0.35, WL = 1.75, WL_PIT = 1.45, TILT = 15 * Math.PI / 180

// 齿耙（横梁 + 一排钩形耙齿），耙齿指向 -x
function rakeGeo(W) {
  const parts = [new THREE.BoxGeometry(0.07, 0.06, W)], n = Math.floor(W / 0.1)
  for (let i = 0; i < n; i++) {
    const z = -W / 2 + (i + 0.5) * W / n
    const t = new THREE.BoxGeometry(0.2, 0.024, 0.022); t.translate(-0.13, 0.015, z); parts.push(t)
    const tip = new THREE.BoxGeometry(0.03, 0.08, 0.022); tip.translate(-0.225, 0.05, z); parts.push(tip)
  }
  return mergeGeometries(parts.map(g => g.toNonIndexed()))
}

function buildScreen(W, L, mats, lowGpu = false) {
  const g = new THREE.Group(), pb = new PartBuilder()
  const c = 0.1, R = 0.22, yb = R + 0.06, yt = L - 0.5, Ls = yt - yb
  // 侧板 / 机架
  for (const s of [-1, 1]) {
    pb.boxC(0.62, L, 0.05, c, L / 2, s * (W / 2 + 0.03), mats.ss)
    pb.boxC(0.06, L, 0.12, c - 0.4, L / 2, s * (W / 2 + 0.09), mats.ss)
    pb.boxC(0.06, L, 0.12, c + 0.4, L / 2, s * (W / 2 + 0.09), mats.ss)
  }
  // 固定栅条
  const nb = Math.floor(W / 0.055)
  for (let i = 0; i < nb; i++) pb.boxC(0.05, L - 0.7, 0.014, c - R - 0.15, (L - 0.7) / 2 + 0.05, -W / 2 + (i + 0.5) * W / nb, mats.dark)
  for (const y of [0.15, L * 0.45]) pb.boxC(0.1, 0.1, W, c, y, 0, mats.ss)
  // 头部罩壳（检修门、观察窗）
  pb.add(roundedBoxGeo(0.95, 0.8, W + 0.16, 0.08), mats.ss2, c + 0.05, L - 0.05, 0)
  pb.boxC(0.02, 0.3, W * 0.6, c - 0.43, L, 0, mats.dark)
  pb.boxC(0.4, 0.6, W + 0.18, c + 0.62, L - 0.55, 0, mats.ss2, 0, 0, -0.5) // 卸料溜槽
  // 驱动：减速机 + 电机
  pb.boxC(0.38, 0.4, 0.32, c, L - 0.5, W / 2 + 0.3, mats.dark)
  pb.add(new THREE.CylinderGeometry(0.15, 0.15, 0.5, 18), mats.motor, c + 0.38, L - 0.5, W / 2 + 0.3, 0, 0, Math.PI / 2)
  pb.add(new THREE.CylinderGeometry(0.16, 0.16, 0.06, 18), mats.dark, c + 0.65, L - 0.5, W / 2 + 0.3, 0, 0, Math.PI / 2)
  for (let k = 0; k < 6; k++) pb.boxC(0.4, 0.02, 0.02, c + 0.38, L - 0.5 + 0.15 * Math.cos(k), W / 2 + 0.3 + 0.15 * Math.sin(k), mats.motor)
  pb.boxC(0.35, 0.35, 0.05, c, L - 0.5, W / 2 + 0.08, mats.yellow) // 链轮护罩
  for (const z of [-W / 2 - 0.07, W / 2 + 0.07]) for (const y of [yb, yt]) {
    pb.boxC(0.35, 0.24, 0.08, c, y, z, mats.ss) // 轴承座
    pb.cyl(0.11, 0.11, c, y, z, mats.dark, 12, Math.PI / 2)
  }
  if (!lowGpu) {
    for (const y of [L - 0.22, L + 0.15]) pb.boxC(0.025, 0.025, W * 0.66, c - 0.45, y, 0, mats.ss)
    pb.boxC(0.035, 0.14, 0.04, c - 0.46, L, W * 0.24, mats.ss) // 检修门把手
  }
  pb.build(g)
  // 齿耙链（实例化，沿体育场形回路运动）
  const N = 11, rakes = new THREE.InstancedMesh(rakeGeo(W), mats.rake, N)
  rakes.castShadow = true; g.add(rakes)
  const P = 2 * Ls + 2 * Math.PI * R, m4 = new THREE.Matrix4(), q = new THREE.Quaternion(), e = new THREE.Euler(), one = new THREE.Vector3(1, 1, 1), pos = new THREE.Vector3()
  // Twin stainless chain runs carry the comb bars around the lower and upper sprockets.
  const chainPath = new THREE.Curve()
  chainPath.getPoint = (t, out = new THREE.Vector3()) => {
    let s = t * P, x, y
    if (s < Ls) { x = c - R; y = yb + s }
    else if ((s -= Ls) < Math.PI * R) { const a = Math.PI - s / R; x = c + R * Math.cos(a); y = yt + R * Math.sin(a) }
    else if ((s -= Math.PI * R) < Ls) { x = c + R; y = yt - s }
    else { s -= Ls; const a = -s / R; x = c + R * Math.cos(a); y = yb + R * Math.sin(a) }
    return out.set(x, y, 0)
  }
  const chainGeo = new THREE.TubeGeometry(chainPath, 96, 0.018, 5, true)
  const chains = new THREE.InstancedMesh(chainGeo, mats.dark, 2), chainMatrix = new THREE.Matrix4()
  for (let i = 0; i < 2; i++) { chainMatrix.makeTranslation(0, 0, (i ? 1 : -1) * (W / 2 - 0.02)); chains.setMatrixAt(i, chainMatrix) }
  chains.name = 'rake-drive-chains'; chains.castShadow = !lowGpu; chains.instanceMatrix.needsUpdate = true; g.add(chains)
  // Bearing bolts are useful close up and omitted on software-rendered/low-memory devices.
  if (!lowGpu) {
    const bolts = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.035, 0.035, 0.025, 8), mats.dark, 8)
    let bolt = 0
    for (const z of [-W / 2 - 0.061, W / 2 + 0.061]) for (const y of [0.36, L - 0.45]) {
      for (const x of [c - 0.2, c + 0.2]) {
        chainMatrix.makeRotationX(Math.PI / 2); chainMatrix.setPosition(x, y, z); bolts.setMatrixAt(bolt++, chainMatrix)
      }
    }
    bolts.name = 'screen-bearing-bolts'; bolts.instanceMatrix.needsUpdate = true; g.add(bolts)
  }
  let phase = 0
  const place = () => {
    for (let i = 0; i < N; i++) {
      let s = ((i / N) * P + phase) % P, x, y, nrm
      if (s < Ls) { x = c - R; y = yb + s; nrm = Math.PI }
      else if ((s -= Ls) < Math.PI * R) { const a = Math.PI - s / R; x = c + R * Math.cos(a); y = yt + R * Math.sin(a); nrm = a }
      else if ((s -= Math.PI * R) < Ls) { x = c + R; y = yt - s; nrm = 0 }
      else { s -= Ls; const a = -s / R; x = c + R * Math.cos(a); y = yb + R * Math.sin(a); nrm = a }
      q.setFromEuler(e.set(0, 0, nrm - Math.PI)); m4.compose(pos.set(x, y, 0), q, one); rakes.setMatrixAt(i, m4)
    }
    rakes.instanceMatrix.needsUpdate = true
  }
  place()
  return { group: g, step: (dt) => { phase = (phase + dt * 0.22) % P; place() } }
}

function buildPump(mats, lowGpu = false) {
  const g = new THREE.Group(), pb = new PartBuilder()
  pb.cyl(0.46, 0.38, 0, 0.19, 0, mats.volute, 24)                    // 蜗壳
  pb.cyl(0.3, 0.08, 0, 0.42, 0, mats.volute, 24)
  pb.add(new THREE.CylinderGeometry(0.16, 0.2, 0.55, 16), mats.volute, 0, 0.2, -0.55, Math.PI / 2, 0, 0) // 出口
  pb.cyl(0.33, 0.95, 0, 0.92, 0, mats.motor, 24)                     // 电机
  const fins = lowGpu ? 8 : 12
  for (let k = 0; k < fins; k++) { const a = k / fins * Math.PI * 2; pb.boxC(0.04, 0.8, 0.04, Math.cos(a) * 0.33, 0.9, Math.sin(a) * 0.33, mats.motor) }
  pb.cyl(0.26, 0.12, 0, 1.45, 0, mats.volute, 20)
  pb.add(new THREE.TorusGeometry(0.1, 0.025, 6, 16), mats.volute, 0, 1.6, 0, 0, Math.PI / 2, 0) // 吊环
  pb.build(g)
  return g
}

export function build(opts = {}) {
  _seed = 7
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const status = opts.status || 'run'
  const lowGpu = !!opts.lowGpu
  const conc = new THREE.MeshStandardMaterial({ color: P.concreteTint, map: concreteTex(), roughness: 0.93 })
  const concCut = new THREE.MeshStandardMaterial({ color: P.concreteDark, map: concreteTex(), roughness: 0.95 })
  const grate = new THREE.MeshStandardMaterial({ color: 0xffffff, map: gratingTex(), roughness: 0.55, metalness: 0.3 })
  const ss = new THREE.MeshStandardMaterial({ color: P.stainless, roughness: 0.42, metalness: 0.25 })
  const stl = new THREE.MeshStandardMaterial({ color: P.metal, roughness: 0.5, metalness: 0.25 })
  const ssD = new THREE.MeshStandardMaterial({ color: P.stainless, roughness: 0.42, metalness: 0.25, side: THREE.DoubleSide })
  const wtex = waterTex(C.influent).clone(); wtex.needsUpdate = true
  const water = new THREE.MeshStandardMaterial({ color: P.influentTint, map: wtex, roughness: 0.15, metalness: 0.1, transparent: true, opacity: 0.55, depthWrite: false })
  const steelBlue = new THREE.MeshStandardMaterial({ color: P.steelBlue, roughness: 0.5, metalness: 0.4 })
  const panel = new THREE.MeshStandardMaterial({ color: 0xffffff, map: corrugatedTex(), roughness: 0.52, metalness: 0.32, side: THREE.DoubleSide })
  const mats = { ss, ss2: ss, bar: ss, dark: M.darkGray, motor: M.motorBlue, yellow: M.darkGray, rake: stl, volute: new THREE.MeshStandardMaterial({ color: P.navy, roughness: 0.5, metalness: 0.35 }) }

  const pb = new PartBuilder(), lampPb = new PartBuilder()
  // ════════ 粗格栅渠道（x ∈ [-15,-2.4]）════════
  const X0 = -15, X1 = -2.4, CW = 1.4, chZ = [-1.8, 0, 1.8]
  tbox(pb, X1 - X0, FLOOR, 7.0, (X0 + X1) / 2, 0, 0, conc)
  for (const s of [-1, 1]) tbox(pb, X1 - X0, DECK - FLOOR, 1.0, (X0 + X1) / 2, FLOOR, s * 3.0, conc)
  tbox(pb, 0.4, DECK - FLOOR, 5.0, X0 + 0.2, FLOOR, 0, conc)
  for (const s of [-1, 1]) tbox(pb, X1 - (-12), DECK - FLOOR, 0.4, (X1 - 12) / 2, FLOOR, s * 0.9, conc)
  for (const s of [-1, 1]) tbox(pb, 0.6, 0.1, 0.5, -12, DECK, s * 0.9, concCut)
  // 进水管
  pipeRun(pb, [[-16.4, 1.0, 0], [X0, 1.0, 0]], 0.75, stl, 28)
  flangeAB(pb, [X0 - 0.05, 1.0, 0], 'x', 0.75, stl); flangeAB(pb, [-16.0, 1.0, 0], 'x', 0.75, stl)
  // 水面
  const wCh = new PartBuilder(), wPit = new PartBuilder()
  planeXZ(wCh, X1 - X0 - 0.4, 5.0, (X0 + 0.4 + X1) / 2, WL, 0, water, 4)
  // 格栅检修走道（钢格板）
  for (const [xa, xb] of [[-12.7, -11.3], [-6.6, -4.9], [-3.5, X1]]) planeXZ(pb, xb - xa, 5.0, (xa + xb) / 2, DECK + 0.02, 0, grate, 1)
  for (const [xa, xb] of [[-12.7, -11.3], [-6.6, -4.9], [-3.5, X1]]) for (const s of [-1, 1]) pb.boxC(xb - xa, 0.16, 0.08, (xa + xb) / 2, DECK - 0.06, s * 2.46, stl)
  // 渠道闸门（导轨+闸板+启闭机）
  const gateG = new THREE.Group(), gp = new PartBuilder()
  for (const z of chZ) {
    for (const s of [-1, 1]) gp.boxC(0.18, DECK + 1.9 - FLOOR, 0.12, -12, (DECK + 1.9 + FLOOR) / 2, z + s * (CW / 2 - 0.04), M.midGray)
    gp.boxC(0.16, 0.2, CW + 0.1, -12, DECK + 1.9, z, M.midGray)
    gp.boxC(0.08, 1.0, CW - 0.12, -11.98, DECK + 0.45, z, M.midGray)        // 闸板（已提起）
    for (let k = 0; k < 3; k++) gp.boxC(0.1, 0.06, CW - 0.12, -11.93, DECK + 0.1 + k * 0.35, z, M.midGray)
    gp.cyl(0.03, 1.2, -12, DECK + 2.5, z, M.midGray, 8)
    gp.cyl(0.07, 0.16, -12, DECK + 1.92, z, M.steel, 12) // 丝杆推力轴承
    for (const s of [-1, 1]) gp.boxC(0.3, 0.08, 0.25, -12, DECK + 0.04, z + s * (CW / 2 - 0.04), M.steel)
    gp.boxC(0.42, 0.5, 0.36, -12, DECK + 2.25, z, M.motorBlue)               // 电动启闭机
    gp.add(new THREE.TorusGeometry(0.16, 0.02, 6, 18), M.motorBlue, -11.75, DECK + 2.25, z, 0, Math.PI / 2, 0)
  }
  gp.build(gateG); group.add(gateG)

  // 回转式格栅除污机 ×3
  const screens = [], L = (DECK + 1.75 - FLOOR) / Math.cos(TILT), XS = -8.0
  chZ.forEach((z, i) => {
    const s = buildScreen(CW - 0.12, L, mats, lowGpu)
    s.group.position.set(XS, FLOOR, z); s.group.rotation.z = -TILT; s.group.name = 'screen-' + (i + 1)
    group.add(s.group); screens.push(s)
    ctrlBox(pb, lampPb, -10.4 + i * 0.7, DECK, -3.15, 0, M.ivory, stl)
  })
  // 无轴螺旋输送机（沿 Z）
  const CX = -5.75, CY = DECK + 0.95, Z0 = -3.3, Z1 = 3.6
  const conv = new THREE.Group(); conv.name = 'conveyor-1'
  const cp = new PartBuilder()
  cp.add(new THREE.CylinderGeometry(0.22, 0.22, Z1 - Z0, 20, 1, true, -Math.PI / 2, Math.PI), ssD, CX, CY, (Z0 + Z1) / 2, Math.PI / 2, 0, 0)
  for (const s of [-1, 1]) cp.boxC(0.02, 0.2, Z1 - Z0, CX + s * 0.22, CY + 0.1, (Z0 + Z1) / 2, ssD)
  for (const z of [Z0, Z1]) cp.boxC(0.46, 0.44, 0.02, CX, CY, z, ssD)
  const covers = [[Z0, -2.55], [-2.0, -1.0], [-0.55, 0.55], [1.0, 2.0], [2.55, Z1]]
  for (const [a, b] of covers) cp.boxC(0.5, 0.02, b - a, CX, CY + 0.21, (a + b) / 2, ssD)
  for (const z of chZ) { cp.add(taperBox(1.3, 0.75, 0.42, 0.42, 0.4), ssD, CX - 0.05, CY + 0.42, z); }
  for (const z of [-3.0, -0.9, 0.9, 3.0]) { for (const s of [-1, 1]) cp.boxC(0.06, CY - DECK - 0.2, 0.06, CX + s * 0.25, (CY + DECK - 0.2) / 2, z, ssD); cp.boxC(0.6, 0.06, 0.1, CX, CY - 0.24, z, ssD) }
  cp.boxC(0.36, 0.36, 0.32, CX, CY, Z0 - 0.2, M.darkGray)
  cp.add(new THREE.CylinderGeometry(0.13, 0.13, 0.42, 16), M.motorBlue, CX + 0.36, CY, Z0 - 0.2, 0, 0, Math.PI / 2)
  cp.build(conv); group.add(conv)
  // Wheeled screenings collection trolley beside the press discharge.
  const cartX = -7.35, cartZ = 4.1, cartY = DECK + 0.12, cart = new PartBuilder()
  cart.boxC(1.05, 0.08, 0.82, cartX, cartY, cartZ, M.darkGray)
  cart.boxC(1.02, 0.58, 0.055, cartX, cartY + 0.33, cartZ - 0.38, M.steel)
  cart.boxC(1.02, 0.58, 0.055, cartX, cartY + 0.33, cartZ + 0.38, M.steel)
  cart.boxC(0.055, 0.58, 0.76, cartX - 0.48, cartY + 0.33, cartZ, M.steel)
  cart.boxC(0.055, 0.58, 0.76, cartX + 0.48, cartY + 0.33, cartZ, M.steel)
  for (const sx of [-0.42, 0.42]) for (const sz of [-0.32, 0.32]) {
    cart.cyl(0.12, 0.08, cartX + sx, cartY - 0.05, cartZ + sz, M.black, 12, Math.PI / 2)
    cart.cyl(0.045, 0.09, cartX + sx, cartY - 0.05, cartZ + sz, M.steel, 10, Math.PI / 2)
  }
  cart.boxC(0.05, 0.05, 0.6, cartX, cartY + 0.69, cartZ + 0.65, M.steel)
  cart.boxC(0.05, 0.28, 0.05, cartX - 0.28, cartY + 0.55, cartZ + 0.9, M.steel)
  cart.boxC(0.05, 0.28, 0.05, cartX + 0.28, cartY + 0.55, cartZ + 0.9, M.steel)
  cart.boxC(0.62, 0.05, 0.05, cartX, cartY + 0.7, cartZ + 0.9, M.steel)
  cart.build(group, { shadow: !lowGpu })
  const helix = new THREE.Group(); helix.position.set(CX, CY, 0)
  const curve = new THREE.Curve(); const HL = Z1 - Z0 - 0.2, turns = HL / 0.24
  curve.getPoint = (t, out = new THREE.Vector3()) => out.set(0.17 * Math.cos(t * turns * Math.PI * 2), 0.17 * Math.sin(t * turns * Math.PI * 2), Z0 + 0.1 + t * HL)
  const hm = new THREE.Mesh(new THREE.TubeGeometry(curve, Math.round(turns * 24), 0.022, 5, false), stl); hm.position.set(-0, 0, 0)
  helix.add(hm); conv.add(helix)
  // 溜槽（格栅头部 → 输送机料斗）
  for (const z of chZ) {
    const hx = XS + 0.85 * Math.cos(TILT) + (L - 0.75) * Math.sin(TILT), hy = FLOOR - 0.85 * Math.sin(TILT) + (L - 0.75) * Math.cos(TILT)
    pb.boxC(Math.hypot(CX - 0.1 - hx, hy - CY - 0.6), 0.04, CW - 0.25, (hx + CX - 0.1) / 2, (hy + CY + 0.6) / 2, z, ss, 0, 0, -Math.atan2(hy - CY - 0.6, CX - 0.1 - hx))
  }
  // 螺旋压榨机 + 渣斗（外挑平台）
  const press = new THREE.Group(); press.name = 'press-1'
  const pp = new PartBuilder()
  const pa = [CX, CY - 0.2, Z1 + 0.1], pz = [CX, CY + 0.55, Z1 + 2.6]
  cylAB(pp, pa, pz, 0.2, ss, 20)
  cylAB(pp, [CX, CY - 0.0, Z1 + 1.2], [CX, CY + 0.35, Z1 + 2.2], 0.215, M.darkGray, 20) // 脱水段筛筒
  pp.add(taperBox(0.6, 0.6, 0.3, 0.3, 0.35), ss, CX, CY + 0.08, Z1 + 0.25)
  pp.boxC(0.4, 0.4, 0.34, CX, CY - 0.25, Z1 - 0.05, M.darkGray)
  pp.add(new THREE.CylinderGeometry(0.14, 0.14, 0.45, 16), M.motorBlue, CX + 0.38, CY - 0.25, Z1 - 0.05, 0, 0, Math.PI / 2)
  pp.add(new THREE.CylinderGeometry(0.15, 0.15, 0.7, 16), ss, CX, CY + 0.25, Z1 + 2.75)
  pipeRun(pp, [[CX, CY - 0.15, Z1 + 1.7], [CX, DECK + 0.25, Z1 + 1.7], [CX - 0.7, DECK + 0.25, Z1 + 1.7]], 0.05, ss, 10, false)
  // 压榨筒加强环、接水盘、检修盖、排液口
  for (const t of [0.28, 0.52, 0.76]) pp.add(new THREE.TorusGeometry(0.23, 0.016, 6, 16), ss, CX, (CY - 0.2) + 0.75 * t, (Z1 + 0.1) + 2.5 * t, Math.PI / 2, 0, 0)
  pp.boxC(0.62, 0.04, 1.15, CX, CY - 0.42, Z1 + 1.65, ss)
  pp.boxC(0.5, 0.1, 0.04, CX, CY - 0.36, Z1 + 1.08, ss)
  pp.boxC(0.5, 0.1, 0.04, CX, CY - 0.22, Z1 + 2.22, ss)
  pp.boxC(0.36, 0.025, 0.48, CX, CY + 0.66, Z1 + 1.55, M.darkGray)
  pp.cyl(0.03, 0.14, CX + 0.28, CY - 0.02, Z1 + 1.7, M.darkGray, 8, 0, 0, Math.PI / 2)
  // Wash manifold, isolation valve and press drain connect the compaction section.
  cylAB(pp, [CX - 0.26, CY + 0.33, Z1 + 0.7], [CX - 0.26, CY + 0.65, Z1 + 2.1], 0.025, ss, 8)
  for (const t of [0.25, 0.5, 0.75]) {
    const z = Z1 + 0.7 + 1.4 * t, y = CY + 0.33 + 0.32 * t
    cylAB(pp, [CX - 0.26, y, z], [CX - 0.12, y - 0.08, z], 0.018, ss, 6)
  }
  pp.boxC(0.08, 0.08, 0.08, CX - 0.26, CY + 0.33, Z1 + 0.7, M.darkGray)
  if (!lowGpu) for (const z of [Z1 + 0.5, Z1 + 1.1, Z1 + 1.8]) for (const s of [-1, 1]) {
    pp.boxC(0.06, 0.025, 0.12, CX + s * 0.19, CY + 0.65, z, ss) // 盖板卡扣
  }
  for (const z of [Z1 + 0.6, Z1 + 2.3]) for (const s of [-1, 1]) pp.boxC(0.06, CY - DECK + (z - Z1) * 0.28, 0.06, CX + s * 0.22, DECK + (CY - DECK + (z - Z1) * 0.28) / 2 - 0.25, z, ss)
  pp.build(press); group.add(press)
  const BZ = Z1 + 2.95
  pb.add(taperBox(1.6, 1.3, 1.3, 1.0, 0.95), new THREE.MeshStandardMaterial({ color: P.green, roughness: 0.55, metalness: 0.3 }), CX, DECK + 0.25 + 0.475, BZ)
  for (const sx of [-0.5, 0.5]) for (const sz of [-0.38, 0.38]) pb.add(new THREE.CylinderGeometry(0.09, 0.09, 0.06, 12), M.black, CX + sx, DECK + 0.12, BZ + sz, Math.PI / 2, 0, 0)
  pb.add(taperBox(1.45, 1.15, 1.45, 1.15, 0.12), M.sludgeCake, CX, DECK + 1.08, BZ)
  for (const sx of [-0.72, 0.72]) pb.boxC(0.045, 0.95, 0.045, CX + sx, DECK + 0.72, BZ, stl)
  for (const sz of [-0.55, 0.55]) pb.boxC(0.045, 0.95, 0.045, CX, DECK + 0.72, BZ + sz, stl)
  pb.boxC(1.72, 0.05, 0.05, CX, DECK + 1.22, BZ + 0.68, stl)
  pb.boxC(1.72, 0.05, 0.05, CX, DECK + 1.22, BZ - 0.68, stl)
  pb.boxC(0.05, 0.05, 1.4, CX + 0.82, DECK + 1.22, BZ, stl)
  pb.boxC(0.05, 0.05, 1.4, CX - 0.82, DECK + 1.22, BZ, stl)
  pb.add(new THREE.CylinderGeometry(0.04, 0.04, 0.16, 10), M.darkGray, CX + 0.55, DECK + 0.32, BZ + 0.5, 0, 0, Math.PI / 2)
  // 外挑平台 + 楼梯
  tbox(pb, 4.2, 0.25, 3.6, -6.1, DECK - 0.25, 5.3, conc)
  for (const x of [-8.0, -4.2]) for (const z of [3.8, 6.9]) tbox(pb, 0.4, DECK - 0.25, 0.4, x, 0, z, conc)
  railPath(pb, [[-8.2, 3.5], [-8.2, 4.9]], DECK, M.railing)
  railPath(pb, [[-8.2, 6.3], [-8.2, 7.1], [-4.0, 7.1], [-4.0, 3.5]], DECK, M.railing)
  const run = stair(pb, -12.4, 5.6, 0, DECK, 1.0, 1, stl, M.railing)
  planeXZ(pb, -8.2 - (-12.4 + run), 1.4, (-8.2 + -12.4 + run) / 2, DECK + 0.02, 5.6, grate, 1)
  rail(pb, -12.4 + run, 6.3, -8.2, 6.3, DECK, M.railing)
  rail(pb, -12.4 + run, 4.9, -8.2, 4.9, DECK, M.railing)
  // 渠道外缘栏杆
  for (const s of [-1, 1]) {
    railPath(pb, [[X0, s * 3.5], [s > 0 ? -8.2 : X1, s * 3.5]], DECK, M.railing)
    if (s > 0) rail(pb, -4.0, 3.5, X1, 3.5, DECK, M.railing)
    for (const [xa, xb] of [[-14.6, -12.7], [-11.3, -8.4], [-4.9, -3.5]]) rail(pb, xa, s * 2.5, xb, s * 2.5, DECK, M.railing)
  }
  rail(pb, X0, -3.5, X0, 3.5, DECK, M.railing)

  // ════════ 进水泵房（x ∈ [-2.4,14]，湿井半剖）════════
  const PX0 = -2.4, PX1 = 14, PZ = 7
  tbox(pb, PX1 - PX0, 0.3, PZ * 2, (PX0 + PX1) / 2, 0, 0, conc)
  tbox(pb, PX1 - PX0, DECK - 0.3, 0.4, (PX0 + PX1) / 2, 0.3, -PZ + 0.2, conc)
  tbox(pb, 0.4, DECK - 0.3, PZ * 2, PX1 - 0.2, 0.3, 0, conc)
  for (const [za, zb] of [[-PZ, -2.5], [2.5, PZ]]) tbox(pb, 0.4, DECK - 0.3, zb - za, PX0 + 0.2, 0.3, (za + zb) / 2, conc)
  tbox(pb, 0.4, DECK - WL - 0.15, 5.0, PX0 + 0.2, WL + 0.15, 0, conc)
  // 前墙剖切：只保留两端，剖面深色
  for (const [xa, xb] of [[PX0, 0.2], [11.6, PX1]]) tbox(pb, xb - xa, DECK - 0.3, 0.4, (xa + xb) / 2, 0.3, PZ - 0.2, conc)
  tbox(pb, 11.4, 0.6, 0.4, 5.9, 0.3, PZ - 0.2, conc)
  for (const x of [0.2, 11.6]) pb.boxC(0.02, DECK - 0.3, 0.42, x, (DECK + 0.3) / 2, PZ - 0.2, concCut)
  pb.boxC(11.4, 0.02, 0.42, 5.9, 0.91, PZ - 0.2, concCut)
  // 操作层楼板（后半）+ 剖切边
  tbox(pb, PX1 - PX0 - 0.8, 0.3, PZ - 0.4 + 0.2, (PX0 + PX1) / 2, DECK - 0.3, (-PZ + 0.4 - 0.2) / 2, conc)
  pb.boxC(PX1 - PX0 - 0.8, 0.3, 0.02, (PX0 + PX1) / 2, DECK - 0.15, -0.19, concCut)
  railPath(pb, [[PX0 + 0.4, -0.2], [PX1 - 0.4, -0.2]], DECK, M.railing)
  planeXZ(wPit, PX1 - PX0 - 0.8, PZ * 2 - 0.8, (PX0 + PX1) / 2, WL_PIT, 0, water, 4)
  // 渠道出水汇流段走道
  // 潜污泵 ×4 + 耦合底座 + 导杆 + 出水立管 + 阀门 + 出水总管
  const pumpX = [1.2, 4.4, 7.6, 10.8], PZc = 2.6, HZ = -2.4, HY = 3.35
  const pumps = []
  pumpX.forEach((x, i) => {
    const p = buildPump(mats, lowGpu); p.position.set(x, 0.3, PZc); p.name = 'pump-' + (i + 1); group.add(p); pumps.push(p)
    pb.boxC(0.5, 0.35, 0.5, x, 0.47, PZc - 1.0, M.darkGray)                         // 耦合底座
    pipeRun(pb, [[x, 0.62, PZc - 1.0], [x, HY, PZc - 1.0], [x, HY, HZ + 0.4]], 0.2, M.pipeBlue, 16)
    for (const s of [-1, 1]) {
      cylAB(pb, [x + s * 0.16, 0.6, PZc - 0.75], [x + s * 0.16, DECK + 0.1, PZc - 0.75], 0.025, stl, 6)
      for (const y of [1.05, 2.35]) pb.boxC(0.18, 0.06, 0.08, x + s * 0.16, y, PZc - 0.75, M.darkGray) // 导杆夹座
    }
    cylAB(pb, [x, 1.95, PZc], [x + 0.25, DECK + 0.6, PZc - 1.5], 0.012, M.darkGray, 4)  // 起吊链
    flangeAB(pb, [x, HY, -0.6], 'z', 0.2, M.pipeBlue)
    pb.add(new THREE.CylinderGeometry(0.27, 0.27, 0.5, 16), M.darkGray, x, HY, -0.95, Math.PI / 2, 0, 0)  // 止回阀
    pb.boxC(0.18, 0.2, 0.35, x, HY + 0.28, -0.95, M.darkGray)
    gateValve(pb, x, HY, -1.65, 0.2, 'z', M.darkGray, M.yellow)
    for (const z of [-0.95, -1.65]) pb.boxC(0.12, HY - DECK - 0.25, 0.12, x, DECK + (HY - DECK - 0.25) / 2, z, stl)
    pb.cyl(0.035, 0.18, x + 0.12, HY + 0.25, -0.3, stl, 8); pb.cyl(0.07, 0.03, x + 0.12, HY + 0.36, -0.3, M.ivory, 14) // 压力表
  })
  pipeRun(pb, [[-0.3, HY, HZ], [15.4, HY, HZ], [15.4, 0.2, HZ]], 0.38, M.pipeBlue, 24)
  flangeAB(pb, [-0.3, HY, HZ], 'x', 0.38, M.pipeBlue)
  for (const x of [0.5, 3.0, 6.0, 9.2, 12.4]) pb.boxC(0.25, HY - DECK - 0.38, 0.6, x, DECK + (HY - DECK - 0.38) / 2, HZ, stl)
  pb.cyl(0.5, 0.3, 15.4, 0.15, HZ, conc, 20)
  // 电磁流量计
  pb.add(new THREE.CylinderGeometry(0.52, 0.52, 0.6, 20), M.pipeBlue, 15.4, 1.3, HZ)
  pb.boxC(0.3, 0.3, 0.2, 15.4, 1.3, HZ + 0.6, M.ivory)
  // MCC 配电柜
  for (let k = 0; k < 5; k++) {
    const x = 0.5 + k * 0.85
    pb.box(0.82, 2.1, 0.6, x, DECK, -PZ + 0.85, M.ivory)
    pb.boxC(0.7, 1.8, 0.01, x, DECK + 1.1, -PZ + 1.155, stl)
    pb.boxC(0.03, 0.18, 0.02, x + 0.28, DECK + 1.1, -PZ + 1.17, M.darkGray)
    lampPb.add(new THREE.CylinderGeometry(0.025, 0.025, 0.02, 10), LAMP_PLACE, x - 0.2, DECK + 1.75, -PZ + 1.17, Math.PI / 2, 0, 0)
  }
  // ── 上部厂房钢结构（前侧与屋面半剖）──
  const ep = new PartBuilder(), rp = new PartBuilder()
  const enclosure = new THREE.Group(); enclosure.name = 'enclosure'; enclosure.userData.enclosure = true; group.add(enclosure)
  const roof = new THREE.Group(); roof.name = 'roof'; roof.userData.roof = true; group.add(roof)
  const cols = [-2.2, 3.2, 8.6, 13.8], EY = 8.0, RY = 9.0
  for (const x of cols) {
    for (const z of [-6.8, 6.8]) { ep.box(0.32, EY - DECK, 0.32, x, DECK, z, steelBlue); ep.boxC(0.12, EY - DECK, 0.34, x, (EY + DECK) / 2, z, steelBlue) }
    for (const s of [-1, 1]) ep.boxC(0.2, 0.38, Math.hypot(6.8, RY - EY), x, (EY + RY) / 2, s * 3.4, steelBlue, Math.atan2(RY - EY, 6.8) * s, 0, 0)
      }
  for (const z of [-6.8, 6.8]) ep.boxC(16.3, 0.36, 0.2, 5.8, EY, z, steelBlue)
  for (let k = 0; k <= 5; k++) for (const s of [-1, 1]) { const z = s * 6.8 * (1 - k / 5), y = EY + (RY - EY) * k / 5; rp.boxC(16.2, 0.12, 0.1, 5.8, y + 0.25, z, steelBlue) }
  // 屋面板：后坡 + 前坡仅保留 1/3（剖切）
  const slope = Math.atan2(RY - EY, 6.8)
  rp.add(boxUV(16.5, 0.08, Math.hypot(6.8, RY - EY) + 0.3, 2), M.roof, 5.8, (EY + RY) / 2 + 0.36, -3.4, -slope, 0, 0)
  rp.add(boxUV(16.5, 0.08, 2.4, 2), M.roof, 5.8, RY - 0.18 + 0.36, 1.15, slope, 0, 0)
  // 屋顶轴流通风机 + 检修吊架（挂在 roof 上，去顶时一并隐藏）
  for (const x of [2.0, 9.6]) {
    const z = -2.6, y = EY + (RY - EY) * (1 - Math.abs(z) / 6.8) + 0.48
    rp.add(new THREE.CylinderGeometry(0.42, 0.48, 0.22, 14), steelBlue, x, y, z)
    rp.add(new THREE.CylinderGeometry(0.64, 0.5, 0.07, 14), steelBlue, x, y + 0.2, z)
    rp.add(new THREE.CylinderGeometry(0.09, 0.09, 0.26, 8), steelBlue, x, y + 0.36, z)
    rp.boxC(0.86, 0.04, 0.86, x, y + 0.52, z, M.roof)
    for (let k = 0; k < 4; k++) {
      const a = k / 4 * Math.PI * 2
      rp.boxC(0.035, 0.18, 0.035, x + Math.cos(a) * 0.28, y + 0.06, z + Math.sin(a) * 0.28, steelBlue)
    }
  }
  rp.cyl(0.055, 0.62, 6.4, RY + 0.2, -1.15, steelBlue, 8)
  rp.boxC(1.15, 0.07, 0.07, 6.95, RY + 0.5, -1.15, steelBlue)
  rp.cyl(0.012, 0.42, 7.4, RY + 0.26, -1.15, steelBlue, 6)
  rp.add(new THREE.TorusGeometry(0.06, 0.016, 6, 10), steelBlue, 7.4, RY + 0.04, -1.15)
  // 墙板：后墙（带窗带）+ 两端山墙后半
  tbox(pb, 16.3, 0.9, 0.1, 5.8, DECK, -6.95, panel, 2)
  tbox(ep, 16.3, 1.6, 0.1, 5.8, DECK + 0.9, -6.95, panel, 2)
  ep.box(16.3, 1.2, 0.08, 5.8, DECK + 2.5, -6.95, M.glassTint)
  for (let x = -1.8; x < 13.9; x += 1.6) ep.box(0.06, 1.2, 0.12, x, DECK + 2.5, -6.95, steelBlue)
  tbox(ep, 16.3, EY - DECK - 3.7, 0.1, 5.8, DECK + 3.7, -6.95, panel, 2)
  for (const x of [-2.35, 13.95]) {
    tbox(pb, 0.1, 0.9, 6.8, x, DECK, -3.4, panel, 2)
    tbox(ep, 0.1, EY - DECK - 0.9, 6.8, x, DECK + 0.9, -3.4, panel, 2)
    pb.add(new THREE.CylinderGeometry(0.42, 0.42, 0.14, 20), M.darkGray, x, 6.6, -4.5, 0, 0, Math.PI / 2)
    pb.add(new THREE.CylinderGeometry(0.3, 0.3, 0.16, 6), stl, x, 6.6, -4.5, 0, 0, Math.PI / 2)
    ep.boxC(0.1, EY - DECK, 0.06, x, (EY + DECK) / 2, -0.02, concCut)
  }
  const sign = new THREE.MeshBasicMaterial({ map: textTexture('进水泵房', { w: 512, h: 128, color: C.labelText, bg: C.labelBg }) })
  pb.add(new THREE.PlaneGeometry(3.6, 0.9), sign, 5.8, 7.2, -6.88)
  // 防噪百叶进风窗（后墙低位 + 两侧山墙）
  const louver = (x, y, z, w, h, axis) => {
    const n = 6
    if (axis === 'z') {
      ep.boxC(w + 0.08, 0.05, 0.08, x, y + h / 2, z, steelBlue)
      ep.boxC(w + 0.08, 0.05, 0.08, x, y - h / 2, z, steelBlue)
      ep.boxC(0.05, h, 0.08, x - w / 2, y, z, steelBlue)
      ep.boxC(0.05, h, 0.08, x + w / 2, y, z, steelBlue)
      for (let i = 0; i < n; i++) ep.boxC(w - 0.08, 0.03, 0.1, x, y - h / 2 + (i + 0.55) * h / n, z - 0.03, steelBlue, -0.55, 0, 0)
    } else {
      ep.boxC(0.08, 0.05, w + 0.08, x, y + h / 2, z, steelBlue)
      ep.boxC(0.08, 0.05, w + 0.08, x, y - h / 2, z, steelBlue)
      ep.boxC(0.08, h, 0.05, x, y, z - w / 2, steelBlue)
      ep.boxC(0.08, h, 0.05, x, y, z + w / 2, steelBlue)
      for (let i = 0; i < n; i++) ep.boxC(0.1, 0.03, w - 0.08, x + (x > 0 ? 0.03 : -0.03), y - h / 2 + (i + 0.55) * h / n, z, steelBlue, -0.55, 0, 0)
    }
  }
  louver(1.15, DECK + 1.72, -7.08, 2.35, 1.15, 'z')
  louver(10.55, DECK + 1.72, -7.08, 2.35, 1.15, 'z')
  louver(-2.48, DECK + 4.35, -4.15, 1.55, 0.95, 'x')
  louver(14.08, DECK + 4.35, -4.15, 1.55, 0.95, 'x')
  // 黄色雨棚大门（后墙检修门）
  {
    const dx = 11.2, dz = -7.05
    pb.boxC(1.72, 2.28, 0.06, dx, DECK + 1.18, dz, M.darkGray)
    pb.boxC(1.88, 0.08, 0.1, dx, DECK + 2.36, dz, M.yellow)
    pb.boxC(0.08, 2.36, 0.1, dx - 0.86, DECK + 1.18, dz, M.yellow)
    pb.boxC(0.08, 2.36, 0.1, dx + 0.86, DECK + 1.18, dz, M.yellow)
    pb.boxC(0.03, 2.05, 0.02, dx, DECK + 1.12, dz - 0.045, stl)
    pb.boxC(2.35, 0.07, 0.95, dx, DECK + 2.52, dz - 0.38, M.yellow)
    pb.boxC(2.35, 0.05, 0.06, dx, DECK + 2.4, dz - 0.84, M.yellow)
    for (const s of [-1, 1]) pb.boxC(0.06, 0.32, 0.06, dx + s * 1.08, DECK + 2.32, dz - 0.72, M.yellow)
    pb.boxC(0.06, 0.16, 0.04, dx + 0.52, DECK + 1.12, dz - 0.07, M.yellow)
  }
  // 桥式行车：双跑道 + 移动主梁（不放入 roof，去顶后仍能看到行车、潜污泵与格栅）
  const RZ0 = 1.05, RZ1 = 4.15, MZ = (RZ0 + RZ1) / 2, MY = 7.4, SPANZ = RZ1 - RZ0
  for (const z of [RZ0, RZ1]) {
    pb.boxC(16.0, 0.2, 0.1, 5.8, MY + 0.12, z, M.yellow)
    pb.boxC(16.0, 0.04, 0.2, 5.8, MY + 0.01, z, M.yellow)
    for (const x of cols) cylAB(pb, [x, MY + 0.12, z], [x, EY + (RY - EY) * (1 - Math.abs(z) / 6.8), z], 0.035, steelBlue, 6)
  }
  const hoist = new THREE.Group(), hp = new PartBuilder()
  hp.boxC(0.3, 0.36, SPANZ + 0.12, 0, 0.02, 0, M.yellow)
  hp.boxC(0.48, 0.07, SPANZ + 0.28, 0, 0.22, 0, M.yellow)
  for (const z of [-SPANZ / 2, SPANZ / 2]) {
    hp.boxC(0.62, 0.18, 0.26, 0, 0.06, z, M.orange)
    hp.add(new THREE.CylinderGeometry(0.08, 0.08, 0.08, 12), M.darkGray, -0.22, -0.04, z, 0, 0, Math.PI / 2)
    hp.add(new THREE.CylinderGeometry(0.08, 0.08, 0.08, 12), M.darkGray, 0.22, -0.04, z, 0, 0, Math.PI / 2)
  }
  hp.boxC(0.7, 0.24, 0.38, 0, -0.26, 0, M.orange)
  hp.cyl(0.16, 0.66, 0, -0.52, 0, M.orange, 16, 0, 0, Math.PI / 2)
  hp.boxC(0.28, 0.3, 0.28, 0.4, -0.52, 0, M.orange)
  for (const x of [-0.31, 0.31]) hp.cyl(0.21, 0.04, x, -0.52, 0, M.darkGray, 16, 0, 0, Math.PI / 2) // 卷筒挡绳缘
  hp.cyl(0.12, 0.3, -0.5, -0.52, 0, M.motorBlue, 14, 0, 0, Math.PI / 2)
  if (!lowGpu) {
    hp.boxC(0.18, 0.23, 0.1, -0.3, -0.94, 0.25, M.ivory) // 随行检修手柄
    cylAB(hp, [-0.3, -0.83, 0.25], [-0.3, -0.3, 0.25], 0.012, M.darkGray, 4)
  }
  hp.cyl(0.012, 1.3, 0, -1.38, 0, M.darkGray, 4)
  hp.add(new THREE.TorusGeometry(0.08, 0.025, 6, 12, Math.PI * 1.4), M.darkGray, 0, -2.08, 0)
  hp.build(hoist); hoist.position.set(6, MY, MZ); group.add(hoist)

  ep.build(enclosure); rp.build(roof); pb.build(group)
  const [channelWater] = wCh.build(group, { shadow: false, cloneMaterials: false })
  const [pitWater] = wPit.build(group, { shadow: false, cloneMaterials: false })
  const lamps = makeLamps(group, lampPb, status)

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, RY + 1, 0)
  group.userData.equip = [
    ...screens.map((s, i) => ({ key: 'screen-' + (i + 1), category: '格栅机', object: s.group })),
    { key: 'conveyor-1', category: '螺旋输送机', object: conv },
    { key: 'press-1', category: '螺旋输送机', object: press },
    ...pumps.map((p, i) => ({ key: 'pump-' + (i + 1), category: '水泵', object: p })),
    { key: 'gate-1', category: '阀门', object: gateG },
  ]
  let cur = status
  group.userData.setStatus = (s) => { if (s === cur) return; cur = s; if (lamps) { const c = lampColor(s); lamps.material.color.setHex(c); lamps.material.emissive?.setHex(c) } }
  group.userData.animate = (t, dt, st = cur, stormIntensity = 0) => {
    const storm = THREE.MathUtils.clamp(Number(stormIntensity) || 0, 0, 1)
    const run = isRun(st)
    const flow = (run ? 0.08 : 0.018) * (1 + storm * 3.2)
    channelWater.material.map.offset.x -= dt * flow
    // 暴雨：进水渠液面明显抬高并起伏，湿井只轻微跟随
    channelWater.position.y = storm * 0.46 + Math.sin(t * (1.5 + storm * 3.4)) * (0.008 + storm * 0.042)
    pitWater.position.y = storm * 0.18 + Math.sin(t * 1.25 + 0.6) * storm * 0.02
    if (!run) return
    const rush = 1 + storm * 2.8
    screens.forEach(s => s.step(dt * rush))
    helix.rotation.z -= dt * (2.2 + storm * 2.6)
    hoist.position.x = 6 + 5 * Math.sin(t * (0.12 + storm * 0.08))
  }
  if (opts.scale) group.scale.setScalar(opts.scale)
  return group
}
