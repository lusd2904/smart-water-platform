// 厂区数字孪生沙盘环境：纯透明阴影接收面，无实体底座、网格与外围杂物，透明叠加于驾驶舱大屏背景
import * as THREE from 'three'
import { PartBuilder, textTexture } from './core/builder.js'
import { P, C } from './core/palette.js'

const std = (c, r = 0.75, m = 0.2, extra = {}) => new THREE.MeshStandardMaterial({ color: c, roughness: r, metalness: m, ...extra })

export function siteMaterials() {
  return {
    // 深蓝科技建筑材质（供兼容导出 buildOffice / buildPowerRoom 使用）
    bWall: std(P.bWall, 0.65, 0.22),
    bWall2: std(P.bWall2, 0.7, 0.25),
    bGlass: std(P.bGlass, 0.15, 0.45, { emissive: P.bGlassGlow, emissiveIntensity: 0.35 }),
    bFrame: std(P.bFrame, 0.45, 0.55),
    bRoof: std(P.bRoof, 0.5, 0.35, { userData: { roof: true } }),
    screen: std(P.screen, 0.35, 0.2, { emissive: P.screenGlow, emissiveIntensity: 0.9 }),
    steel: std(P.bSteel, 0.4, 0.65),
  }
}

export function buildSite(L, plantName = '污水处理厂', opts = {}) {
  const g = new THREE.Group(); g.name = 'site'; const B = L?.bounds
  if (!B) return g
  const cx = (B.x0 + B.x1) / 2, cz = (B.z0 + B.z1) / 2, x0 = B.x0 - 34, x1 = B.x1 + 34, z0 = B.z0 - 34, z1 = B.z1 + 34
  const w = x1 - x0, d = z1 - z0, items = L.items || []
  const grassMat = texturedMat(0x4a8544, 'grass'), roadMat = texturedMat(0x343a39, 'asphalt'), concreteMat = texturedMat(0xc7cbc5, 'concrete')
  const ground = new THREE.Mesh(new THREE.PlaneGeometry(w + 24, d + 24), grassMat); ground.rotation.x = -Math.PI / 2; ground.position.set(cx, -0.14, cz); ground.receiveShadow = true; ground.userData.noPick = true; g.add(ground)
  // 环厂路、内部支路与标线
  addRoad(g, x0, cz, w, 8, roadMat); addRoad(g, x0, z0, 8, d, roadMat); addRoad(g, x0, z1, 8, d, roadMat); addRoad(g, x1, cz, w, 8, roadMat)
  const ordered = [...items].sort((a, b) => a.x - b.x)
  for (let i = 1; i < ordered.length; i++) {
    const a = ordered[i - 1], b = ordered[i], gap = b.x - b.w / 2 - (a.x + a.w / 2)
    if (gap > 6 && Math.abs(a.z - b.z) < Math.max(a.d, b.d) * 0.35) addRoad(g, (a.x + a.w / 2 + b.x - b.w / 2) / 2, (a.z + b.z) / 2, gap, 4.5, roadMat)
  }
  const line = new THREE.MeshBasicMaterial({ color: 0xf3f1e7 })
  for (const x of [x0 + 4, x1 - 4]) addRoad(g, x, cz, 0.18, d - 18, line, 0.018)
  for (const z of [z0 + 4, z1 - 4]) addRoad(g, cx, z, w - 18, 0.18, line, 0.018)
  const gateX = THREE.MathUtils.clamp(L.gate?.x ?? cx, x0 + 18, x1 - 18)
  for (let i = -4; i <= 4; i++) addRoad(g, gateX + i * 1.25, z1 - 12, 0.12, 10, line, 0.025)
  for (let i = 0; i < 8; i++) addRoad(g, x0 + 12 + i * 2.7, z0 + 13, 0.12, 5.2, line, 0.03)
  for (let i = 0; i < 10; i++) addRoad(g, x1 - 12, z0 + 5 + i * 2.3, 4.6, 0.12, line, 0.03)
  // 浅灰栏杆围墙，南侧入口设伸缩门、门卫亭和厂名牌
  const wallMat = new THREE.MeshStandardMaterial({ color: 0xdfe2dd, roughness: 0.72 }), postGeo = new THREE.BoxGeometry(0.32, 1.5, 0.32), postsAt = []
  for (let x = x0; x <= x1; x += 6) { postsAt.push([x, z0]); if (Math.abs(x - gateX) > 11) postsAt.push([x, z1]) }
  for (let z = z0 + 6; z < z1; z += 6) postsAt.push([x0, z], [x1, z])
  const posts = new THREE.InstancedMesh(postGeo, wallMat, postsAt.length), dummy = new THREE.Object3D()
  postsAt.forEach(([x, z], i) => { dummy.position.set(x, 0.62, z); dummy.updateMatrix(); posts.setMatrixAt(i, dummy.matrix) }); posts.userData.noPick = true; g.add(posts)
  for (const [z, spans] of [[z0, [[x0, x1]]], [z1, [[x0, gateX - 10], [gateX + 10, x1]]]]) spans.forEach(([a, b]) => { if (b <= a) return; const rail = new THREE.Mesh(new THREE.BoxGeometry(b - a, 0.11, 0.12), wallMat); rail.position.set((a + b) / 2, 0.25, z); rail.userData.noPick = true; g.add(rail); const upper = rail.clone(); upper.position.y = 1; g.add(upper) })
  for (const x of [x0, x1]) { const rail = new THREE.Mesh(new THREE.BoxGeometry(0.12, 0.11, d), wallMat); rail.position.set(x, 0.25, cz); g.add(rail); const upper = rail.clone(); upper.position.y = 1; g.add(upper) }
  const gate = new THREE.InstancedMesh(new THREE.BoxGeometry(0.08, 1.15, 0.08), new THREE.MeshStandardMaterial({ color: 0x9da9a6, metalness: 0.58, roughness: 0.38 }), 28)
  for (let i = 0; i < 28; i++) { dummy.position.set(gateX - 9 + i * 0.66, 0.58, z1); dummy.rotation.y = i % 2 ? 0.16 : -0.16; dummy.updateMatrix(); gate.setMatrixAt(i, dummy.matrix) } gate.userData.noPick = true; g.add(gate)
  const booth = new THREE.Mesh(new THREE.BoxGeometry(5, 3.2, 4), concreteMat); booth.position.set(gateX - 15, 1.46, z1 - 5); booth.userData.noPick = true; g.add(booth)
  const glass = new THREE.Mesh(new THREE.BoxGeometry(5.05, 1.1, 0.08), new THREE.MeshPhysicalMaterial({ color: 0x9fc8d0, roughness: 0.15, transparent: true, opacity: 0.75 })); glass.position.set(gateX - 15, 2, z1 - 2.94); g.add(glass)
  const sign = new THREE.Mesh(new THREE.BoxGeometry(15, 2.2, 1), new THREE.MeshStandardMaterial({ color: 0xd4d6d0, roughness: 0.75 })); sign.position.set(gateX + 12, 1.1, z1 + 0.4); g.add(sign)
  const text = new THREE.Mesh(new THREE.PlaneGeometry(12, 1.2), new THREE.MeshBasicMaterial({ map: textTexture(plantName || '污水处理厂', { w: 1024, h: 160, color: '#284a47', font: 'bold 88px sans-serif' }), transparent: true })); text.position.set(gateX + 12, 1.18, z1 + 0.92); g.add(text)
  // 树木、球灌木和路灯使用实例网格
  const treeAt = [], shrubAt = [], lampAt = []
  for (let x = x0 + 8; x < x1; x += 22) { treeAt.push([x, z0 + 8]); if (Math.abs(x - gateX) > 20) treeAt.push([x, z1 - 8]) }
  for (let z = z0 + 15; z < z1 - 10; z += 24) { treeAt.push([x0 + 8, z], [x1 - 8, z]); lampAt.push([x0 + 15, z], [x1 - 15, z]) }
  for (let x = x0 + 12; x < x1; x += 18) shrubAt.push([x, z0 + 3], [x, z1 - 3])
  addInstances(g, new THREE.CylinderGeometry(0.32, 0.48, 3.6, 7), new THREE.MeshStandardMaterial({ color: 0x75624a, roughness: 0.98 }), treeAt, (p, q) => p.set(q[0], 1.65, q[1]))
  addInstances(g, new THREE.SphereGeometry(2.4, 10, 7), new THREE.MeshStandardMaterial({ color: 0x397242, roughness: 0.9 }), treeAt, (p, q) => p.set(q[0], 4, q[1]), [1, 1.45, 1])
  addInstances(g, new THREE.SphereGeometry(0.8, 8, 6), new THREE.MeshStandardMaterial({ color: 0x6d9a4b, roughness: 0.95 }), shrubAt, (p, q) => p.set(q[0], 0.65, q[1]), [1.25, 0.82, 1.25])
  addInstances(g, new THREE.CylinderGeometry(0.09, 0.14, 7, 7), new THREE.MeshStandardMaterial({ color: 0x59625f, metalness: 0.6, roughness: 0.45 }), lampAt, (p, q) => p.set(q[0], 3.5, q[1]))
  addInstances(g, new THREE.BoxGeometry(1.5, 0.14, 0.32), new THREE.MeshStandardMaterial({ color: 0xf0e8cf, emissive: 0x5a523d, emissiveIntensity: 0.12, roughness: 0.4 }), lampAt, (p, q) => p.set(q[0] + 0.62, 6.95, q[1]))
  const shadow = new THREE.Mesh(new THREE.PlaneGeometry(w + 180, d + 180), new THREE.ShadowMaterial({ color: P.shadow, opacity: 0.16, depthWrite: false })); shadow.rotation.x = -Math.PI / 2; shadow.position.set(cx, -0.1, cz); shadow.receiveShadow = true; shadow.userData.noPick = true; g.add(shadow)
  return g
}

function addRoad(group, x, z, w, d, material, y = -0.115) { const m = new THREE.Mesh(new THREE.PlaneGeometry(w, d), material); m.rotation.x = -Math.PI / 2; m.position.set(x, y, z); m.receiveShadow = true; m.userData.noPick = true; group.add(m) }
function addInstances(group, geometry, material, points, place, scale = [1, 1, 1]) { if (!points.length) return; const mesh = new THREE.InstancedMesh(geometry, material, points.length), o = new THREE.Object3D(); points.forEach((p, i) => { place(o.position, p); o.scale.set(...scale); o.updateMatrix(); mesh.setMatrixAt(i, o.matrix) }); mesh.userData.noPick = true; mesh.castShadow = true; group.add(mesh) }
const textureCache = new Map()
function texturedMat(color, kind) { return new THREE.MeshStandardMaterial({ color, map: proceduralTexture(kind), roughness: kind === 'asphalt' ? 0.95 : 0.9 }) }
function addSolarArray(parent, width, depth, y, cols, rows, centerX = 0) {
  const mat = new THREE.MeshStandardMaterial({ color: 0xffffff, map: proceduralTexture('solar'), roughness: 0.3, metalness: 0.55 })
  const mesh = new THREE.InstancedMesh(new THREE.BoxGeometry(3.5, 0.1, 2.35), mat, cols * rows), o = new THREE.Object3D()
  let i = 0
  for (let r = 0; r < rows; r++) for (let c = 0; c < cols; c++) { o.position.set(centerX - width / 2 + (c + 0.5) * width / cols, y, -depth / 2 + (r + 0.5) * depth / rows); o.updateMatrix(); mesh.setMatrixAt(i++, o.matrix) }
  mesh.userData.noPick = true; parent.add(mesh)
}
function proceduralTexture(kind) { if (textureCache.has(kind)) return textureCache.get(kind); const c = document.createElement('canvas'); c.width = c.height = 256; const ctx = c.getContext('2d'); const base = kind === 'grass' ? '#69935a' : kind === 'concrete' ? '#c6c9c3' : kind === 'solar' ? '#143b56' : '#363b3a'; ctx.fillStyle = base; ctx.fillRect(0, 0, 256, 256); for (let i = 0; i < (kind === 'solar' ? 0 : 1800); i++) { const v = Math.random(), a = kind === 'grass' ? 0.08 + v * 0.16 : 0.04 + v * 0.12; ctx.fillStyle = v > 0.5 ? 'rgba(255,255,255,' + a + ')' : 'rgba(15,20,18,' + a + ')'; const s = kind === 'asphalt' ? 1 + Math.random() * 2 : 2 + Math.random() * 8; ctx.fillRect(Math.random() * 256, Math.random() * 256, s, s) } if (kind === 'solar') { ctx.strokeStyle = 'rgba(112,190,220,.6)'; ctx.lineWidth = 2; for (let i = 0; i <= 8; i++) { ctx.beginPath(); ctx.moveTo(i * 32, 0); ctx.lineTo(i * 32, 256); ctx.stroke(); ctx.beginPath(); ctx.moveTo(0, i * 32); ctx.lineTo(256, i * 32); ctx.stroke() } } const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; t.wrapS = t.wrapT = THREE.RepeatWrapping; t.repeat.set(8, 8); textureCache.set(kind, t); return t }

// 地台透明度贴图：中心不透明，向四周平滑过渡到透明（宽高比 k 保证边距均匀）
function fadeTexture(k) {
  const W = 512, H = Math.max(64, Math.round(512 / Math.max(0.2, k))), c = document.createElement('canvas'); c.width = W; c.height = H
  const g = c.getContext('2d'), img = g.createImageData(W, H), m = 0.2
  for (let y = 0; y < H; y++) for (let x = 0; x < W; x++) {
    const ex = Math.min(x / W, 1 - x / W) / m, ey = Math.min(y / H, 1 - y / H) / (m * k)
    const t = Math.max(0, Math.min(1, Math.min(ex, ey))), a = t * t * (3 - 2 * t)
    const i = (y * W + x) * 4; img.data[i] = img.data[i + 1] = img.data[i + 2] = 255; img.data[i + 3] = a * 255
  }
  g.putImageData(img, 0, 0)
  const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; return t
}

// 综合楼/中控室（深蓝科技风：收敛顶板亮度，玻璃微光）
export function buildOffice(opts = {}) {
  const g = new THREE.Group(); g.name = opts.id || 'office'
  const MAT = siteMaterials(), pb = new PartBuilder()
  const W = 34, D = 16, F = 4, FH = 3.8, BW = 22, BX = -6, T = 0.3, GAP = 2.6
  // 基座、东侧单层裙楼、入口雨棚（不参与分层）
  pb.box(W, 0.4, D, 0, 0, 0, MAT.bWall2)
  const annex = new THREE.Group(); annex.name = 'annex-enclosure'; annex.userData.enclosure = true
  const ap = new PartBuilder()
  ap.box(12, 6, D - 2, 11, 0.4, 0, MAT.bWall)
  ap.boxC(11.4, 4.2, 0.08, 11, 3.4, (D - 2) / 2 + 0.02, MAT.bGlass)
  ap.build(annex); g.add(annex)
  const annexRoof = new THREE.Group(); annexRoof.userData.roof = true
  const arp = new PartBuilder(); arp.box(12.6, 0.4, D - 1.4, 11, 6.4, 0, MAT.bRoof); arp.build(annexRoof); addSolarArray(annexRoof, 11, D - 3, 6.63, 3, 3, 11); g.add(annexRoof)
  pb.box(6, 0.3, 3, -6, 3.6, D / 2 + 1.5, MAT.bWall2)
  pb.box(0.4, 3.6, 0.4, -8.7, 0, D / 2 + 2.8, MAT.bFrame)
  pb.box(0.4, 3.6, 0.4, -3.3, 0, D / 2 + 2.8, MAT.bFrame)
  pb.build(g)
  // T23：主楼按层拆成独立组（楼板 + 外墙窗带 + 室内陈设），分层展开时逐层上抬；屋顶单独成组，展开时隐藏
  const ROOMS = ['门厅 · 接待', '中控室', '办公 · 会议', '化验室'], floors = []
  const x0 = BX - BW / 2, x1 = BX + BW / 2, zf = D / 2 - T / 2
  for (let f = 0; f < F; f++) {
    const fl = new THREE.Group(); fl.name = 'floor-' + (f + 1); fl.userData.floor = f + 1
    const p = new PartBuilder(), ep = new PartBuilder(), enclosure = new THREE.Group(), y = 0.4 + f * FH
    enclosure.name = 'enclosure'; enclosure.userData.enclosure = true
    p.box(BW, 0.25, D, BX, y, 0, MAT.bWall2)                                          // 楼板
    for (const s of [-1, 1]) {
      ep.box(BW, 0.75, T, BX, y + 0.25, s * zf, MAT.bWall)                             // 窗台
      ep.box(BW, FH - 3.0, T, BX, y + 3.0, s * zf, MAT.bWall)                          // 窗上檐
      ep.boxC(BW - 2 * T, 2.0, 0.08, BX, y + 2.0, s * zf, MAT.bGlass)                  // 玻璃带
      for (let k = 0; k <= 10; k++) ep.boxC(0.14, 2.0, T + 0.1, x0 + 0.7 + k * 2.06, y + 2.0, s * zf, MAT.bFrame)
      ep.box(T, FH - 0.25, D - 2 * T, BX + s * (BW / 2 - T / 2), y + 0.25, 0, MAT.bWall) // 山墙
    }
    p.boxC(BW + 0.2, 0.25, 0.4, BX, y + FH, D / 2 + 0.1, MAT.bWall2)                  // 层间线脚
    p.box(3.4, FH - 0.25, 3.4, x1 - T - 1.7, y + 0.25, -D / 2 + T + 1.7, MAT.bWall2)  // 楼梯 / 电梯核心筒
    if (f === 0) {          // 门厅：接待台 + 立柱
      p.box(4.2, 1.1, 1.2, BX - 3, y + 0.25, 2.6, MAT.bFrame)
      for (const x of [BX - 6, BX, BX + 6]) p.box(0.6, FH - 0.25, 0.6, x, y + 0.25, -1.5, MAT.bWall2)
    } else if (f === 1) {   // 中控室：大屏 + 三排操作台
      p.box(13, 2.6, 0.3, BX - 1.5, y + 0.6, -D / 2 + T + 0.6, MAT.steel)
      p.boxC(12.4, 2.1, 0.06, BX - 1.5, y + 1.9, -D / 2 + T + 0.78, MAT.screen)
      for (let r = 0; r < 3; r++) p.box(11 - r * 1.6, 0.8, 0.9, BX - 1.5, y + 0.25, -2 + r * 2.4, MAT.bFrame)
    } else if (f === 2) {   // 办公：工位
      for (let i = 0; i < 4; i++) for (let j = 0; j < 2; j++) p.box(2.6, 0.75, 1.3, BX - 8 + i * 3.8, y + 0.25, -2.5 + j * 4.4, MAT.bFrame)
    } else {                // 化验室：实验台
      for (let j = 0; j < 3; j++) p.box(13, 0.9, 1.0, BX - 1.5, y + 0.25, -4 + j * 3.4, MAT.steel)
    }
    p.build(fl); ep.build(enclosure); fl.add(enclosure)
    const tag = new THREE.Mesh(new THREE.PlaneGeometry(4.4, 0.7), new THREE.MeshBasicMaterial({ map: textTexture(`${f + 1}F · ${ROOMS[f]}`, { w: 640, h: 102, color: C.labelGlow, font: 'bold 54px "PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif' }), transparent: true, depthWrite: false }))
    tag.position.set(x1 - 2.6, y + 3.4, D / 2 + 0.34); tag.visible = false; tag.userData.noPick = true
    fl.add(tag); fl.userData.tag = tag
    g.add(fl); floors.push(fl)
  }
  const roof = new THREE.Group(); roof.name = 'roof'; roof.userData.roof = true
  const rp = new PartBuilder()
  rp.box(BW + 0.6, 0.5, D + 0.6, BX, 0.4 + F * FH, 0, MAT.bRoof)
  addSolarArray(roof, BW - 4, D - 4, 0.4 + F * FH + 0.3, 5, 3, BX)
  for (let k = 0; k < 3; k++) rp.box(2.4, 1.4, 1.8, -13 + k * 4, 0.9 + F * FH, -3, MAT.steel)
  rp.cyl(0.08, 4, -1, 0.9 + F * FH + 2, 3, MAT.steel, 8)
  rp.build(roof); g.add(roof)
  const sign = new THREE.Mesh(
    new THREE.PlaneGeometry(12, 1.6),
    new THREE.MeshBasicMaterial({ map: textTexture('综合楼 · 中控室', { w: 1024, h: 136, color: C.labelGlow }), transparent: true }),
  )
  sign.position.set(-6, 0.4 + F * FH - 0.9, D / 2 + 0.14); floors[F - 1].add(sign)
  g.userData.floors = floors; g.userData.floorGap = GAP
  g.userData.size = { w: W, d: D, h: F * FH + 1 }
  g.userData.labelAnchor = new THREE.Vector3(-6, F * FH + 3, 0)
  return g
}

// 配电间（10kV 变配电，收敛顶板亮度）
export function buildPowerRoom(opts = {}) {
  const g = new THREE.Group(); g.name = opts.id || 'power_room'
  const MAT = siteMaterials(), pb = new PartBuilder()
  pb.box(16, 0.8, 9, 0, 0, 0, MAT.bWall2)
  const enclosure = new THREE.Group(); enclosure.name = 'enclosure'; enclosure.userData.enclosure = true
  const ep = new PartBuilder()
  ep.box(16, 4.0, 0.25, 0, 2.4, -4.38, MAT.bWall)
  ep.box(16, 4.0, 0.25, 0, 2.4, 4.38, MAT.bWall)
  ep.box(0.25, 4.0, 8.5, -7.88, 2.4, 0, MAT.bWall)
  ep.box(0.25, 4.0, 8.5, 7.88, 2.4, 0, MAT.bWall)
  for (let k = 0; k < 5; k++) for (let j = 0; j < 5; j++) ep.boxC(1.6, 0.06, 0.06, -6 + k * 3, 1.8 + j * 0.3, 4.53, MAT.bFrame)
  ep.boxC(2, 2.6, 0.06, 6.4, 1.3, 4.52, MAT.bFrame); ep.build(enclosure); g.add(enclosure)
  const roof = new THREE.Group(); roof.userData.roof = true
  const rp = new PartBuilder(); rp.box(16.6, 0.4, 9.6, 0, 5.2, 0, MAT.bRoof); rp.build(roof); addSolarArray(roof, 13, 7, 5.43, 4, 2); g.add(roof)
  // 高压开关柜排、干式变压器与顶部母线槽
  for (let k = 0; k < 5; k++) {
    const x = -6 + k * 2.8
    pb.box(2.2, 3.4, 1.5, x, 0.8, -2.6, MAT.steel)
    pb.boxC(1.7, 0.8, 0.05, x, 1.8, -1.82, MAT.screen)
    for (let q = 0; q < 3; q++) pb.boxC(0.05, 0.45, 0.05, x - 0.55 + q * 0.55, 0.95, -1.8, MAT.bFrame)
  }
  pb.box(3.4, 2.8, 2.4, 2.8, 1.0, 2.0, MAT.steel)
  pb.box(0.3, 0.35, 11, -1, 4.2, 0, MAT.copper)
  for (let k = 0; k < 6; k++) pb.box(0.08, 0.8, 0.08, -3.5 + k * 1.1, 3.7, 0, MAT.copper)
  pb.box(0.2, 0.25, 8, 5.8, 4.2, 0, MAT.copper)
  pb.build(g)
  const sign = new THREE.Mesh(
    new THREE.PlaneGeometry(5, 0.9),
    new THREE.MeshBasicMaterial({ map: textTexture('10kV 配电间', { w: 512, h: 92, color: C.labelGlow, font: 'bold 56px "PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif' }), transparent: true }),
  )
  sign.position.set(-1, 4.2, 4.58); g.add(sign)
  g.userData.size = { w: 16, d: 9, h: 5.6 }
  g.userData.labelAnchor = new THREE.Vector3(0, 7, 0)
  return g
}
