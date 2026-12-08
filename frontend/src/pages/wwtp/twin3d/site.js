// 厂区数字孪生沙盘环境：纯透明阴影接收面，无实体底座、网格与外围杂物，透明叠加于驾驶舱大屏背景
import * as THREE from 'three'
import { PartBuilder, textTexture } from './core/builder.js'

const std = (c, r = 0.75, m = 0.2, extra = {}) => new THREE.MeshStandardMaterial({ color: c, roughness: r, metalness: m, ...extra })

export function siteMaterials() {
  return {
    // 深蓝科技建筑材质（供兼容导出 buildOffice / buildPowerRoom 使用）
    bWall: std(0x173257, 0.65, 0.22),
    bWall2: std(0x102542, 0.7, 0.25),
    bGlass: std(0x279fe0, 0.15, 0.45, { emissive: 0x1668a8, emissiveIntensity: 0.45 }),
    bFrame: std(0x28568a, 0.45, 0.55),
    bRoof: std(0x163863, 0.5, 0.35),
    steel: std(0x4b77a8, 0.4, 0.65),
  }
}

export function buildSite() {
  const g = new THREE.Group(); g.name = 'site'
  // 透明阴影接收面：仅承接构筑物与管架的柔和接触阴影，画布底色完全透出驾驶舱背景
  const shadowMat = new THREE.ShadowMaterial({ color: 0x010816, opacity: 0.42, depthWrite: false })
  const shadowPlane = new THREE.Mesh(new THREE.PlaneGeometry(2400, 2400), shadowMat)
  shadowPlane.rotation.x = -Math.PI / 2
  shadowPlane.position.y = -0.02
  shadowPlane.receiveShadow = true
  shadowPlane.renderOrder = -1
  shadowPlane.userData.noPick = true
  g.add(shadowPlane)
  return g
}

// 综合楼/中控室（深蓝科技风：收敛顶板亮度，玻璃微光）
export function buildOffice(opts = {}) {
  const g = new THREE.Group(); g.name = opts.id || 'office'
  const MAT = siteMaterials(), pb = new PartBuilder()
  const W = 34, D = 16, F = 4, FH = 3.8
  pb.box(W, 0.4, D, 0, 0, 0, MAT.bWall2)
  pb.box(22, F * FH, D, -6, 0.4, 0, MAT.bWall)
  for (let f = 0; f < F; f++) {
    const y = 0.4 + f * FH + 1.0
    pb.boxC(20.6, 2.0, 0.08, -6, y + 1.0, D / 2 + 0.02, MAT.bGlass)
    pb.boxC(20.6, 2.0, 0.08, -6, y + 1.0, -D / 2 - 0.02, MAT.bGlass)
    for (let k = 0; k <= 10; k++) pb.boxC(0.14, 2.1, 0.2, -16.3 + k * 2.06, y + 1.0, D / 2 + 0.06, MAT.bFrame)
    pb.boxC(22.2, 0.25, 0.4, -6, 0.4 + (f + 1) * FH, D / 2 + 0.1, MAT.bWall2)
  }
  pb.box(22.6, 0.5, D + 0.6, -6, 0.4 + F * FH, 0, MAT.bRoof)
  pb.boxC(3, F * FH - 1, 0.1, 6.2 - 6.3, 0.4 + (F * FH) / 2, D / 2 + 0.05, MAT.bGlass)
  pb.box(12, 6, D - 2, 11, 0.4, 0, MAT.bWall)
  pb.boxC(11.4, 4.2, 0.08, 11, 3.4, (D - 2) / 2 + 0.02, MAT.bGlass)
  pb.box(12.6, 0.4, D - 1.4, 11, 6.4, 0, MAT.bRoof)
  for (let k = 0; k < 3; k++) pb.box(2.4, 1.4, 1.8, -13 + k * 4, 0.9 + F * FH, -3, MAT.steel)
  pb.cyl(0.08, 4, -1, 0.9 + F * FH + 2, 3, MAT.steel, 8)
  pb.box(6, 0.3, 3, -6, 3.6, D / 2 + 1.5, MAT.bWall2)
  pb.box(0.4, 3.6, 0.4, -8.7, 0, D / 2 + 2.8, MAT.bFrame)
  pb.box(0.4, 3.6, 0.4, -3.3, 0, D / 2 + 2.8, MAT.bFrame)
  pb.build(g)
  const sign = new THREE.Mesh(
    new THREE.PlaneGeometry(12, 1.6),
    new THREE.MeshBasicMaterial({ map: textTexture('综合楼 · 中控室', { w: 1024, h: 136, color: '#7fe6ff' }), transparent: true }),
  )
  sign.position.set(-6, 0.4 + F * FH - 0.9, D / 2 + 0.14); g.add(sign)
  g.userData.size = { w: W, d: D, h: F * FH + 1 }
  g.userData.labelAnchor = new THREE.Vector3(-6, F * FH + 3, 0)
  return g
}

// 配电间（10kV 变配电，收敛顶板亮度）
export function buildPowerRoom(opts = {}) {
  const g = new THREE.Group(); g.name = opts.id || 'power_room'
  const MAT = siteMaterials(), pb = new PartBuilder()
  pb.box(16, 5.2, 9, 0, 0, 0, MAT.bWall); pb.box(16.6, 0.4, 9.6, 0, 5.2, 0, MAT.bRoof)
  for (let k = 0; k < 5; k++) for (let j = 0; j < 5; j++) pb.boxC(1.6, 0.06, 0.06, -6 + k * 3, 1.8 + j * 0.3, 4.53, MAT.bFrame)
  pb.boxC(2, 2.6, 0.06, 6.4, 1.3, 4.52, MAT.bFrame)
  for (let k = 0; k < 2; k++) {
    pb.box(2.2, 2.2, 1.6, -4 + k * 5, 0, -6.4, MAT.steel)
    for (let f = 0; f < 6; f++) pb.boxC(0.06, 1.8, 1.7, -4.9 + k * 5 + f * 0.35, 1.1, -6.4, MAT.bFrame)
  }
  pb.box(12, 2.2, 0.1, 0, 0, -8.2, MAT.bFrame)
  pb.build(g)
  const sign = new THREE.Mesh(
    new THREE.PlaneGeometry(5, 0.9),
    new THREE.MeshBasicMaterial({ map: textTexture('10kV 配电间', { w: 512, h: 92, color: '#7fe6ff', font: 'bold 56px "PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif' }), transparent: true }),
  )
  sign.position.set(-1, 4.2, 4.58); g.add(sign)
  g.userData.size = { w: 16, d: 9, h: 5.6 }
  g.userData.labelAnchor = new THREE.Vector3(0, 7, 0)
  return g
}
