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

export function buildSite(L) {
  const g = new THREE.Group(); g.name = 'site'
  // 深色地台：圆角矩形径向渐隐，边缘透出驾驶舱 HUD 底色（#040b16），让厂区"落"在地面上又不出现硬边
  const B = L?.bounds
  if (B) {
    const w = B.x1 - B.x0 + 120, d = B.z1 - B.z0 + 120
    const plate = new THREE.Mesh(new THREE.PlaneGeometry(w, d), new THREE.MeshBasicMaterial({ color: P.groundPlate, map: fadeTexture(w / d), transparent: true, depthWrite: false, opacity: 0.9 }))
    plate.rotation.x = -Math.PI / 2; plate.position.set((B.x0 + B.x1) / 2, -0.06, (B.z0 + B.z1) / 2)
    plate.renderOrder = -2; plate.userData.noPick = true; g.add(plate)
  }
  // 透明阴影接收面：仅承接构筑物与管架的柔和接触阴影，画布底色完全透出驾驶舱背景
  const shadowMat = new THREE.ShadowMaterial({ color: P.shadow, opacity: 0.42, depthWrite: false })
  const shadowPlane = new THREE.Mesh(new THREE.PlaneGeometry(2400, 2400), shadowMat)
  shadowPlane.rotation.x = -Math.PI / 2
  shadowPlane.position.y = -0.02
  shadowPlane.receiveShadow = true
  shadowPlane.renderOrder = -1
  shadowPlane.userData.noPick = true
  g.add(shadowPlane)
  return g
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
  const arp = new PartBuilder(); arp.box(12.6, 0.4, D - 1.4, 11, 6.4, 0, MAT.bRoof); arp.build(annexRoof); g.add(annexRoof)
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
  const rp = new PartBuilder(); rp.box(16.6, 0.4, 9.6, 0, 5.2, 0, MAT.bRoof); rp.build(roof); g.add(roof)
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
