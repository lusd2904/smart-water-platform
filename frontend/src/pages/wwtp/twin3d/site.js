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
  const lowGpu = Boolean(opts.lowGpu)
  const cx = (B.x0 + B.x1) / 2, cz = (B.z0 + B.z1) / 2, x0 = B.x0 - 34, x1 = B.x1 + 34, z0 = B.z0 - 34, z1 = B.z1 + 34
  const w = x1 - x0, d = z1 - z0, items = L.items || []
  const grassMat = texturedMat(0xffffff, 'grass'), roadMat = texturedMat(0xffffff, 'asphalt'), concreteMat = texturedMat(0x6d879e, 'concrete')
  const ground = new THREE.Mesh(new THREE.PlaneGeometry(w + 24, d + 24), grassMat); ground.rotation.x = -Math.PI / 2; ground.position.set(cx, -0.14, cz); ground.receiveShadow = true; ground.userData.noPick = true; g.add(ground)
  // 环厂路、内部支路与标线
  addRoad(g, x0, cz, w, 8, roadMat); addRoad(g, x0, z0, 8, d, roadMat); addRoad(g, x0, z1, 8, d, roadMat); addRoad(g, x1, cz, w, 8, roadMat)
  t293d02AddRoadEdges(g, x0, cz, w, 8, concreteMat, true); t293d02AddRoadEdges(g, x0, z0, 8, d, concreteMat, false); t293d02AddRoadEdges(g, x0, z1, 8, d, concreteMat, false); t293d02AddRoadEdges(g, x1, cz, w, 8, concreteMat, true)
  const ordered = [...items].sort((a, b) => a.x - b.x)
  for (let i = 1; i < ordered.length; i++) {
    const a = ordered[i - 1], b = ordered[i], gap = b.x - b.w / 2 - (a.x + a.w / 2)
    if (gap > 6 && Math.abs(a.z - b.z) < Math.max(a.d, b.d) * 0.35) {
      const roadX = (a.x + a.w / 2 + b.x - b.w / 2) / 2, roadZ = (a.z + b.z) / 2
      addRoad(g, roadX, roadZ, gap, 4.5, roadMat); t293d02AddRoadEdges(g, roadX, roadZ, gap, 4.5, concreteMat, true)
    }
  }
  const line = new THREE.MeshBasicMaterial({ color: 0x7dd3fc })
  for (const x of [x0 + 4, x1 - 4]) addRoad(g, x, cz, 0.18, d - 18, line, 0.018)
  for (const z of [z0 + 4, z1 - 4]) addRoad(g, cx, z, w - 18, 0.18, line, 0.018)
  const gateX = THREE.MathUtils.clamp(L.gate?.x ?? cx, x0 + 18, x1 - 18)
  for (let i = -4; i <= 4; i++) addRoad(g, gateX + i * 1.25, z1 - 12, 0.12, 10, line, 0.025)
  for (let i = 0; i < 8; i++) addRoad(g, x0 + 12 + i * 2.7, z0 + 13, 0.12, 5.2, line, 0.03)
  for (let i = 0; i < 10; i++) addRoad(g, x1 - 12, z0 + 5 + i * 2.3, 4.6, 0.12, line, 0.03)
  // 减速带、人行道与访客车位，全部是轻量可重复构件
  const speedBumpMat = new THREE.MeshStandardMaterial({ color: 0x3b82b6, roughness: 0.72 })
  const bumpPoints = []
  for (const x of [x0 + 25, x1 - 25]) for (let i = 0; i < 8; i++) bumpPoints.push([x - 3.15 + i * 0.9, -0.02, cz, 0.9, 0.18, 0.72])
  t293d02AddScaledInstances(g, new THREE.BoxGeometry(1, 1, 1), speedBumpMat, bumpPoints)
  const parkingMat = new THREE.MeshBasicMaterial({ color: 0x7dd3fc })
  for (let i = 0; i <= 6; i++) { const px = gateX + 6 + i * 3.2; addRoad(g, px, z1 - 23, 0.12, 5.2, parkingMat, 0.025) }
  // 深海蓝灰栏杆围墙，南侧入口设伸缩门、门卫亭和厂名牌
  const wallMat = new THREE.MeshStandardMaterial({ color: 0x5c7c99, roughness: 0.65 }), postGeo = new THREE.BoxGeometry(0.32, 1.5, 0.32), postsAt = []
  for (let x = x0; x <= x1; x += 6) { postsAt.push([x, z0]); if (Math.abs(x - gateX) > 11) postsAt.push([x, z1]) }
  for (let z = z0 + 6; z < z1; z += 6) postsAt.push([x0, z], [x1, z])
  const posts = new THREE.InstancedMesh(postGeo, wallMat, postsAt.length), dummy = new THREE.Object3D()
  postsAt.forEach(([x, z], i) => { dummy.position.set(x, 0.62, z); dummy.updateMatrix(); posts.setMatrixAt(i, dummy.matrix) }); posts.userData.noPick = true; g.add(posts)
  const railPoints = []
  for (const [z, spans] of [[z0, [[x0, x1]]], [z1, [[x0, gateX - 10], [gateX + 10, x1]]]]) spans.forEach(([a, b]) => { if (b > a) railPoints.push([(a + b) / 2, 0.25, z, b - a, 0.11, 0.12], [(a + b) / 2, 1, z, b - a, 0.11, 0.12]) })
  for (const x of [x0, x1]) railPoints.push([x, 0.25, cz, 0.12, 0.11, d], [x, 1, cz, 0.12, 0.11, d])
  t293d02AddScaledInstances(g, new THREE.BoxGeometry(1, 1, 1), wallMat, railPoints)
  const gate = new THREE.InstancedMesh(new THREE.BoxGeometry(0.08, 1.15, 0.08), new THREE.MeshStandardMaterial({ color: 0x9da9a6, metalness: 0.58, roughness: 0.38 }), 28)
  for (let i = 0; i < 28; i++) { dummy.position.set(gateX - 9 + i * 0.66, 0.58, z1); dummy.rotation.y = i % 2 ? 0.16 : -0.16; dummy.updateMatrix(); gate.setMatrixAt(i, dummy.matrix) } gate.userData.noPick = true; g.add(gate)
  const booth = new THREE.Mesh(new THREE.BoxGeometry(5, 3.2, 4), concreteMat); booth.position.set(gateX - 15, 1.46, z1 - 5); booth.userData.noPick = true; g.add(booth)
  const glassMat = new THREE.MeshPhysicalMaterial({ color: 0x9fc8d0, roughness: 0.15, transparent: true, opacity: 0.75 })
  for (const [x, z] of [[gateX - 15, z1 - 2.94], [gateX - 17.46, z1 - 5]]) { const glass = new THREE.Mesh(new THREE.BoxGeometry(x === gateX - 15 ? 5.05 : 0.08, 1.1, x === gateX - 15 ? 0.08 : 2.8), glassMat); glass.position.set(x, 2, z); g.add(glass) }
  const boothDoor = new THREE.Mesh(new THREE.BoxGeometry(0.9, 2.15, 0.06), wallMat); boothDoor.position.set(gateX - 12.85, 1.1, z1 - 2.96); g.add(boothDoor)
  t293d02AddScaledInstances(g, new THREE.BoxGeometry(1, 1, 1), wallMat, [
    [gateX - 17.5, 2.02, z1 - 2.88, 0.1, 1.28, 0.12], [gateX - 12.5, 2.02, z1 - 2.88, 0.1, 1.28, 0.12],
    [gateX - 15, 2.64, z1 - 2.88, 5.1, 0.1, 0.12], [gateX - 15, 1.38, z1 - 2.88, 5.1, 0.1, 0.12],
    [gateX - 17.5, 2.02, z1 - 6.35, 0.1, 1.28, 0.12], [gateX - 17.5, 2.02, z1 - 3.65, 0.1, 1.28, 0.12],
  ])
  const boothDesk = new THREE.Mesh(new THREE.BoxGeometry(2.3, 0.75, 0.8), wallMat); boothDesk.position.set(gateX - 15, 0.65, z1 - 4.1); g.add(boothDesk)
  const awning = new THREE.Mesh(new THREE.BoxGeometry(5.8, 0.18, 1.25), wallMat); awning.position.set(gateX - 15, 3.2, z1 - 3.2); awning.rotation.x = -0.08; g.add(awning)
  t293d02AddScaledInstances(g, new THREE.BoxGeometry(1, 1, 1), wallMat, [[gateX - 17.2, 1.65, z1 - 2.35, 0.16, 3.1, 0.16], [gateX - 12.8, 1.65, z1 - 2.35, 0.16, 3.1, 0.16]])
  const barrierMat = new THREE.MeshStandardMaterial({ color: 0xd64a3b, roughness: 0.55 }), barrierPost = new THREE.Mesh(new THREE.BoxGeometry(0.7, 1.1, 0.7), new THREE.MeshStandardMaterial({ color: 0x66716c, metalness: 0.38, roughness: 0.56 })); barrierPost.position.set(gateX - 4.9, 0.55, z1 - 1.5); g.add(barrierPost)
  const barrier = new THREE.Mesh(new THREE.BoxGeometry(6.4, 0.1, 0.16), barrierMat); barrier.position.set(gateX - 1.4, 1.1, z1 - 1.2); barrier.rotation.z = -0.12; g.add(barrier)
  const sign = new THREE.Mesh(new THREE.BoxGeometry(15, 2.2, 1), new THREE.MeshStandardMaterial({ color: 0x102844, roughness: 0.55, metalness: 0.25 })); sign.position.set(gateX + 12, 1.1, z1 + 0.4); g.add(sign)
  const signBase = new THREE.Mesh(new THREE.BoxGeometry(16.2, 0.42, 1.8), concreteMat); signBase.position.set(gateX + 12, 0.21, z1 + 0.35); g.add(signBase)
  t293d02AddScaledInstances(g, new THREE.BoxGeometry(1, 1, 1), wallMat, [[gateX + 5.1, 1.1, z1 + 0.35, 0.48, 2.35, 1.18], [gateX + 18.9, 1.1, z1 + 0.35, 0.48, 2.35, 1.18]])
  const text = new THREE.Mesh(new THREE.PlaneGeometry(12, 1.2), new THREE.MeshBasicMaterial({ map: textTexture(plantName || '污水处理厂', { w: 1024, h: 160, color: '#e0f2fe', font: 'bold 88px sans-serif' }), transparent: true })); text.position.set(gateX + 12, 1.18, z1 + 0.92); g.add(text)
  // 树木、球灌木和路灯使用实例网格
  const treeAt = [], shrubAt = [], lampAt = [], landscape = new THREE.Group(); landscape.name = 'site-landscape'
  const step = lowGpu ? 30 : 22
  for (let x = x0 + 8; x < x1; x += step) { treeAt.push([x, z0 + 8]); if (Math.abs(x - gateX) > 20) treeAt.push([x, z1 - 8]) }
  for (let z = z0 + 15; z < z1 - 10; z += lowGpu ? 34 : 24) { treeAt.push([x0 + 8, z], [x1 - 8, z]); lampAt.push([x0 + 15, z], [x1 - 15, z]) }
  for (let x = x0 + 12; x < x1; x += lowGpu ? 26 : 18) shrubAt.push([x, z0 + 3], [x, z1 - 3])
  const treeSeg = lowGpu ? 6 : 9
  addInstances(landscape, new THREE.CylinderGeometry(0.32, 0.48, 3.6, treeSeg), new THREE.MeshStandardMaterial({ color: 0x354857, roughness: 0.96 }), treeAt, (p, q) => p.set(q[0], 1.65, q[1]))
  addInstances(landscape, new THREE.ConeGeometry(2.2, 2.8, treeSeg), new THREE.MeshStandardMaterial({ color: 0x16424f, roughness: 0.88 }), treeAt, (p, q) => p.set(q[0], 4.1, q[1]))
  addInstances(landscape, new THREE.ConeGeometry(1.45, 1.6, treeSeg), new THREE.MeshStandardMaterial({ color: 0x1d525f, roughness: 0.88 }), treeAt, (p, q) => p.set(q[0], 5.65, q[1]))
  addInstances(landscape, new THREE.ConeGeometry(0.78, 1.2, treeSeg), new THREE.MeshStandardMaterial({ color: 0x24606d, roughness: 0.86 }), treeAt, (p, q) => p.set(q[0], 6.75, q[1]))
  addInstances(landscape, new THREE.SphereGeometry(0.8, lowGpu ? 6 : 8, lowGpu ? 4 : 6), new THREE.MeshStandardMaterial({ color: 0x1d5460, roughness: 0.92 }), shrubAt, (p, q) => p.set(q[0], 0.65, q[1]), [1.25, 0.82, 1.25])
  addInstances(landscape, new THREE.CylinderGeometry(0.09, 0.14, 7, lowGpu ? 5 : 7), new THREE.MeshStandardMaterial({ color: 0x4b6378, metalness: 0.62, roughness: 0.42 }), lampAt, (p, q) => p.set(q[0], 3.5, q[1]))
  t293d02AddScaledInstances(landscape, new THREE.BoxGeometry(1, 1, 1), new THREE.MeshStandardMaterial({ color: 0x4b6378, metalness: 0.62, roughness: 0.42 }), lampAt.map(([x, z]) => [x + 0.58, 6.45, z, 1.2, 0.11, 0.11, -0.12]))
  addInstances(landscape, new THREE.BoxGeometry(1.5, 0.14, 0.32), new THREE.MeshStandardMaterial({ color: 0xbde9ff, emissive: 0x38bdf8, emissiveIntensity: 0.38, roughness: 0.35 }), lampAt, (p, q) => p.set(q[0] + 0.62, 6.95, q[1]))
  g.add(landscape)
  const shadow = new THREE.Mesh(new THREE.PlaneGeometry(w + 180, d + 180), new THREE.ShadowMaterial({ color: P.shadow, opacity: 0.18, depthWrite: false })); shadow.rotation.x = -Math.PI / 2; shadow.position.set(cx, -0.1, cz); shadow.receiveShadow = true; shadow.userData.noPick = true; g.add(shadow)
  g.userData.presentation = {
    landscape,
    materials: [
      { material: grassMat, color: 0xffffff, map: grassMat.map, engineeringColor: 0xffffff, engineeringMap: proceduralTexture('cad-ground') },
      { material: roadMat, color: 0xffffff, map: roadMat.map, engineeringColor: 0xffffff, engineeringMap: proceduralTexture('cad-road') },
      { material: concreteMat, color: 0x6d879e, map: concreteMat.map, engineeringColor: 0x334d66, engineeringMap: null },
      { material: line, color: 0x7dd3fc, map: null, engineeringColor: 0x38bdf8, engineeringMap: null },
      { material: parkingMat, color: 0x7dd3fc, map: null, engineeringColor: 0x38bdf8, engineeringMap: null },
      { material: speedBumpMat, color: 0x3b82b6, map: null, engineeringColor: 0x2b5070, engineeringMap: null },
      { material: wallMat, color: 0x5c7c99, map: null, engineeringColor: 0x24425e, engineeringMap: null },
    ],
  }
  return g
}

export function applySitePresentation(site, mode = 'operations') {
  const presentation = site?.userData?.presentation
  if (!presentation) return
  const engineering = mode === 'engineering'
  presentation.landscape.visible = !engineering
  for (const item of presentation.materials) {
    item.material.color.setHex(engineering ? item.engineeringColor : item.color)
    if (item.material.map !== (engineering ? item.engineeringMap : item.map)) {
      item.material.map = engineering ? item.engineeringMap : item.map
      item.material.needsUpdate = true
    }
  }
}

function addRoad(group, x, z, w, d, material, y = -0.115) { const m = new THREE.Mesh(new THREE.PlaneGeometry(w, d), material); m.rotation.x = -Math.PI / 2; m.position.set(x, y, z); m.receiveShadow = true; m.userData.noPick = true; group.add(m) }
function addInstances(group, geometry, material, points, place, scale = [1, 1, 1]) { if (!points.length) return; const mesh = new THREE.InstancedMesh(geometry, material, points.length), o = new THREE.Object3D(); points.forEach((p, i) => { place(o.position, p); o.scale.set(...scale); o.updateMatrix(); mesh.setMatrixAt(i, o.matrix) }); mesh.userData.noPick = true; mesh.castShadow = true; group.add(mesh) }
function t293d02AddScaledInstances(group, geometry, material, points) { if (!points.length) return; const mesh = new THREE.InstancedMesh(geometry, material, points.length), o = new THREE.Object3D(); points.forEach(([x, y, z, sx, sy, sz, rz = 0], i) => { o.position.set(x, y, z); o.rotation.z = rz; o.scale.set(sx, sy, sz); o.updateMatrix(); mesh.setMatrixAt(i, o.matrix) }); mesh.userData.noPick = true; group.add(mesh) }
function t293d02AddRoadEdges(group, x, z, w, d, material, horizontal) {
  const gap = 0.2, curbPoints = []
  if (horizontal) {
    for (const side of [-1, 1]) {
      const edgeZ = z + side * (d / 2 - gap); addRoad(group, x, edgeZ + side * 1.05, w, 1.7, material, -0.105)
      curbPoints.push([x, -0.015, edgeZ, w, 0.25, 0.3])
    }
  } else {
    for (const side of [-1, 1]) {
      const edgeX = x + side * (w / 2 - gap); addRoad(group, edgeX + side * 1.05, z, 1.7, d, material, -0.105)
      curbPoints.push([edgeX, -0.015, z, 0.3, 0.25, d])
    }
  }
  t293d02AddScaledInstances(group, new THREE.BoxGeometry(1, 1, 1), material, curbPoints)
}
const textureCache = new Map()
function texturedMat(color, kind) { return new THREE.MeshStandardMaterial({ color, map: proceduralTexture(kind), roughness: kind === 'asphalt' ? 0.95 : 0.9 }) }
function addSolarArray(parent, width, depth, y, cols, rows, centerX = 0, lowGpu = false) {
  const mat = new THREE.MeshStandardMaterial({ color: 0xffffff, map: proceduralTexture('solar'), roughness: 0.3, metalness: 0.55 })
  const activeCols = lowGpu ? Math.max(1, Math.ceil(cols * 0.65)) : cols, activeRows = lowGpu ? Math.max(1, Math.ceil(rows * 0.65)) : rows
  const mesh = new THREE.InstancedMesh(new THREE.BoxGeometry(3.5, 0.1, 2.35), mat, activeCols * activeRows), o = new THREE.Object3D()
  let i = 0
  for (let r = 0; r < activeRows; r++) for (let c = 0; c < activeCols; c++) { o.position.set(centerX - width / 2 + (c + 0.5) * width / activeCols, y, -depth / 2 + (r + 0.5) * depth / activeRows); o.updateMatrix(); mesh.setMatrixAt(i++, o.matrix) }
  mesh.userData.noPick = true; parent.add(mesh)
}
function t293d02Seeded01(seed) { let x = (seed >>> 0) + 0x6d2b79f5; x = Math.imul(x ^ x >>> 15, x | 1); x ^= x + Math.imul(x ^ x >>> 7, x | 61); return ((x ^ x >>> 14) >>> 0) / 4294967296 }
function proceduralTexture(kind) {
  if (textureCache.has(kind)) return textureCache.get(kind)
  const c = document.createElement('canvas'); c.width = c.height = 256; const ctx = c.getContext('2d')
  const base = kind === 'grass' ? '#0e283f' : kind === 'concrete' ? '#8ea6bc' : kind === 'cad-ground' ? '#08182e' : kind === 'cad-road' ? '#122742' : kind === 'solar' ? '#143b56' : '#162a42'
  ctx.fillStyle = base; ctx.fillRect(0, 0, 256, 256)
  if (kind === 'cad-ground') {
    ctx.strokeStyle = 'rgba(56, 189, 248, 0.13)'; ctx.lineWidth = 1
    for (let i = 32; i < 256; i += 32) {
      ctx.beginPath(); ctx.moveTo(i, 0); ctx.lineTo(i, 256); ctx.stroke()
      ctx.beginPath(); ctx.moveTo(0, i); ctx.lineTo(256, i); ctx.stroke()
    }
    ctx.strokeStyle = 'rgba(56, 189, 248, 0.28)'; ctx.lineWidth = 1.5
    ctx.beginPath(); ctx.moveTo(0, 0); ctx.lineTo(256, 0); ctx.moveTo(0, 0); ctx.lineTo(0, 256); ctx.stroke()
  } else if (kind === 'grass') {
    ctx.strokeStyle = 'rgba(45, 212, 191, 0.065)'; ctx.lineWidth = 1
    for (let i = 64; i < 256; i += 64) {
      ctx.beginPath(); ctx.moveTo(i, 0); ctx.lineTo(i, 256); ctx.stroke()
      ctx.beginPath(); ctx.moveTo(0, i); ctx.lineTo(256, i); ctx.stroke()
    }
    for (let i = 0; i < 1400; i++) {
      const v = t293d02Seeded01(i * 17 + 155), a = 0.03 + v * 0.07
      ctx.fillStyle = v > 0.52 ? `rgba(56,189,248,${a})` : `rgba(4,16,32,${a * 1.4})`
      const s = 2 + t293d02Seeded01(i * 37 + 11) * 5
      ctx.fillRect(t293d02Seeded01(i * 43 + 13) * 256, t293d02Seeded01(i * 47 + 19) * 256, s, s)
    }
  } else {
    for (let i = 0; i < (kind === 'solar' ? 0 : 1800); i++) {
      const v = t293d02Seeded01(i * 17 + kind.length * 31), a = kind.startsWith('cad-') ? 0.02 + v * 0.04 : 0.035 + v * 0.09
      ctx.fillStyle = v > 0.5 ? 'rgba(180,220,250,' + a + ')' : 'rgba(6,16,30,' + a + ')'
      const s = kind === 'asphalt' ? 1 + t293d02Seeded01(i * 29 + 7) * 2 : kind.startsWith('cad-') ? 1 + t293d02Seeded01(i * 37 + 11) * 2 : 2 + t293d02Seeded01(i * 37 + 11) * 8
      ctx.fillRect(t293d02Seeded01(i * 43 + 13) * 256, t293d02Seeded01(i * 47 + 19) * 256, s, s)
    }
  }
  if (kind === 'solar') { ctx.strokeStyle = 'rgba(112,190,220,.6)'; ctx.lineWidth = 2; for (let i = 0; i <= 8; i++) { ctx.beginPath(); ctx.moveTo(i * 32, 0); ctx.lineTo(i * 32, 256); ctx.stroke(); ctx.beginPath(); ctx.moveTo(0, i * 32); ctx.lineTo(256, i * 32); ctx.stroke() } }
  const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; t.wrapS = t.wrapT = THREE.RepeatWrapping; t.repeat.set(8, 8); textureCache.set(kind, t); return t
}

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
  const lowGpu = Boolean(opts.lowGpu)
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
  const arp = new PartBuilder(); arp.box(12.6, 0.4, D - 1.4, 11, 6.4, 0, MAT.bRoof); arp.build(annexRoof); addSolarArray(annexRoof, 11, D - 3, 6.63, 3, 3, 11, lowGpu); g.add(annexRoof)
  pb.box(6, 0.3, 3, -6, 3.6, D / 2 + 1.5, MAT.bWall2)
  pb.box(0.4, 3.6, 0.4, -8.7, 0, D / 2 + 2.8, MAT.bFrame)
  pb.box(0.4, 3.6, 0.4, -3.3, 0, D / 2 + 2.8, MAT.bFrame)
  pb.box(6.4, 0.18, 0.2, -6, 3.72, D / 2 + 2.98, MAT.bFrame)
  pb.box(6.5, 0.09, 3.2, -6, 3.92, D / 2 + 1.5, MAT.bRoof)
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
  const roofY = 0.4 + F * FH
  rp.box(BW + 0.6, 0.5, D + 0.6, BX, roofY, 0, MAT.bRoof)
  addSolarArray(roof, BW - 4, D - 4, roofY + 0.3, 5, 3, BX, lowGpu)
  for (const side of [-1, 1]) {
    rp.boxC(BW + 0.2, 0.65, 0.22, BX, roofY + 0.48, side * (D / 2 + 0.1), MAT.bWall2)
    rp.boxC(0.22, 0.65, D + 0.2, BX + side * (BW / 2 + 0.1), roofY + 0.48, 0, MAT.bWall2)
  }
  for (let k = 0; k < 3; k++) {
    const x = -13 + k * 4, y = 0.9 + F * FH, z = -3
    rp.box(2.4, 1.4, 1.8, x, y, z, MAT.steel)
    rp.boxC(2.05, 0.72, 0.05, x, y + 0.78, z + 0.93, MAT.bFrame)
    const fins = lowGpu ? 3 : 6
    for (let fin = 0; fin < fins; fin++) rp.boxC(0.04, 0.62, 0.06, x - 0.72 + fin * (1.44 / Math.max(1, fins - 1)), y + 0.78, z + 0.97, MAT.bWall2)
    rp.cyl(0.34, 0.08, x, y + 1.46, z, MAT.steel, lowGpu ? 8 : 14)
  }
  rp.cyl(0.08, 4, -1, 0.9 + F * FH + 2, 3, MAT.steel, 8)
  rp.cyl(0.32, 0.55, -1, roofY + 1.1, 3, MAT.bFrame, lowGpu ? 8 : 14)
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
  const lowGpu = Boolean(opts.lowGpu)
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
  const rp = new PartBuilder(); rp.box(16.6, 0.4, 9.6, 0, 5.2, 0, MAT.bRoof)
  for (const side of [-1, 1]) {
    rp.boxC(16.2, 0.55, 0.22, 0, 5.62, side * 4.58, MAT.bWall2)
    rp.boxC(0.22, 0.55, 9.2, side * 7.98, 5.62, 0, MAT.bWall2)
  }
  const units = lowGpu ? [-3, 3] : [-4.2, 0, 4.2]
  for (const x of units) {
    rp.box(2.2, 1.1, 1.8, x, 5.6, -2.2, MAT.steel)
    rp.boxC(1.8, 0.7, 0.05, x, 6.25, -1.27, MAT.bFrame)
    const fins = lowGpu ? 3 : 5
    for (let i = 0; i < fins; i++) rp.boxC(0.04, 0.56, 0.06, x - 0.6 + i * (1.2 / Math.max(1, fins - 1)), 6.25, -1.22, MAT.bWall2)
    rp.cyl(0.28, 0.08, x, 6.76, -2.2, MAT.steel, lowGpu ? 8 : 12)
  }
  rp.build(roof); addSolarArray(roof, 13, 7, 5.43, 4, 2, 0, lowGpu); g.add(roof)
  // 入口挑檐与室外冷凝机组
  pb.boxC(3.2, 0.18, 1.35, 6.4, 3.0, 5.05, MAT.bRoof)
  pb.boxC(0.16, 2.35, 0.16, 5.25, 1.55, 5.45, MAT.bFrame); pb.boxC(0.16, 2.35, 0.16, 7.55, 1.55, 5.45, MAT.bFrame)
  for (const x of [-6.4, -3.8]) {
    pb.boxC(1.5, 1.0, 0.75, x, 1.25, 5.0, MAT.steel)
    pb.boxC(1.24, 0.58, 0.05, x, 1.25, 5.4, MAT.bFrame)
    for (let i = 0; i < (lowGpu ? 3 : 5); i++) pb.boxC(0.04, 0.48, 0.06, x - 0.4 + i * (0.8 / (lowGpu ? 2 : 4)), 1.25, 5.44, MAT.bWall2)
  }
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
  for (let i = 0; i < 7; i++) pb.boxC(0.04, 0.72, 0.04, 7.9, 1.15 + i * 0.4, -2.8, MAT.bFrame)
  pb.build(g)
  const sign = new THREE.Mesh(
    new THREE.PlaneGeometry(5, 0.9),
    new THREE.MeshBasicMaterial({ map: textTexture('10kV 配电间', { w: 512, h: 92, color: C.labelGlow, font: 'bold 56px "PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif' }), transparent: true }),
  )
  sign.position.set(-1, 4.2, 4.58); g.add(sign)
  const signFrame = new THREE.Mesh(new THREE.BoxGeometry(5.5, 1.08, 0.14), MAT.bFrame); signFrame.position.set(-1, 4.2, 4.45); g.add(signFrame)
  g.userData.size = { w: 16, d: 9, h: 5.6 }
  g.userData.labelAnchor = new THREE.Vector3(0, 7, 0)
  return g
}
