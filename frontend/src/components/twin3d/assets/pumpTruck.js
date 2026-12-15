// 橙黄色“龙吸水”应急排水抢险泵车。单位米，Y 轴向上，车头朝 +X。
// 同色零件按材质合并，整车绘制批次（含水柱粒子）不超过 15。
// lowGpu 使用 Lambert、更少分段和更少粒子，便于软件渲染。
import * as THREE from 'three'

const _m = new THREE.Matrix4()
const _q = new THREE.Quaternion()
const _e = new THREE.Euler()
const _s = new THREE.Vector3()
const _p = new THREE.Vector3()
const _y = new THREE.Vector3(0, 1, 0)
const _dir = new THREE.Vector3()
const _mid = new THREE.Vector3()

function hash(n) {
  const x = Math.sin(n * 127.1 + 311.7) * 43758.5453
  return x - Math.floor(x)
}

function takeGeo(geo) {
  if (!geo.index) return geo
  const next = geo.toNonIndexed()
  geo.dispose()
  return next
}

function mergeGeometries(list) {
  let count = 0
  for (const geo of list) count += geo.attributes.position.count
  const pos = new Float32Array(count * 3)
  const nrm = new Float32Array(count * 3)
  const hasUv = list.every(geo => geo.attributes.uv)
  const uv = hasUv ? new Float32Array(count * 2) : null
  let offset = 0
  for (const geo of list) {
    const position = geo.attributes.position
    const normal = geo.attributes.normal
    const n = position.count
    pos.set(position.array.subarray(0, n * 3), offset * 3)
    if (normal) nrm.set(normal.array.subarray(0, n * 3), offset * 3)
    if (hasUv) uv.set(geo.attributes.uv.array.subarray(0, n * 2), offset * 2)
    offset += n
  }
  const geo = new THREE.BufferGeometry()
  geo.setAttribute('position', new THREE.BufferAttribute(pos, 3))
  geo.setAttribute('normal', new THREE.BufferAttribute(nrm, 3))
  if (hasUv) geo.setAttribute('uv', new THREE.BufferAttribute(uv, 2))
  geo.computeBoundingSphere()
  return geo
}

function paintTexture(width, height, draw) {
  if (typeof document === 'undefined' || typeof document.createElement !== 'function') return null
  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  draw(ctx, width, height)
  const texture = new THREE.CanvasTexture(canvas)
  if (THREE.SRGBColorSpace) texture.colorSpace = THREE.SRGBColorSpace
  texture.needsUpdate = true
  return texture
}

class Kit {
  constructor(lowGpu) {
    this.lowGpu = !!lowGpu
    this.seg = lowGpu ? 6 : 12
    this.bins = new Map()
    this.owned = []
  }
  mat(spec) {
    const common = {
      name: spec.name || '',
      color: spec.color,
      map: spec.map || null,
      emissive: spec.emissive ?? 0x000000,
      emissiveIntensity: spec.emissiveIntensity ?? 0,
      transparent: !!spec.transparent,
      opacity: spec.opacity ?? 1,
      depthWrite: spec.depthWrite ?? !spec.transparent,
      side: spec.side ?? THREE.FrontSide,
    }
    const material = this.lowGpu
      ? new THREE.MeshLambertMaterial(common)
      : new THREE.MeshStandardMaterial({ ...common, roughness: spec.roughness ?? 0.58, metalness: spec.metalness ?? 0.06 })
    material.userData.asset = 'pump-truck'
    this.owned.push(material)
    return material
  }
  addM(geo, mat, matrix) {
    const g = takeGeo(geo)
    g.applyMatrix4(matrix)
    if (!g.attributes.normal) g.computeVertexNormals()
    let list = this.bins.get(mat)
    if (!list) this.bins.set(mat, list = [])
    list.push(g)
    return this
  }
  add(geo, mat, x = 0, y = 0, z = 0, rx = 0, ry = 0, rz = 0, sx = 1, sy = 1, sz = 1) {
    _m.compose(_p.set(x, y, z), _q.setFromEuler(_e.set(rx, ry, rz)), _s.set(sx, sy, sz))
    return this.addM(geo, mat, _m)
  }
  box(w, h, d, x, y, z, mat, ry = 0) {
    return this.add(new THREE.BoxGeometry(w, h, d), mat, x, y + h / 2, z, 0, ry, 0)
  }
  boxC(w, h, d, x, y, z, mat, rx = 0, ry = 0, rz = 0) {
    return this.add(new THREE.BoxGeometry(w, h, d), mat, x, y, z, rx, ry, rz)
  }
  cyl(rt, rb, h, x, y, z, mat, rx = 0, ry = 0, rz = 0, seg) {
    return this.add(new THREE.CylinderGeometry(rt, rb, h, seg || this.seg), mat, x, y, z, rx, ry, rz)
  }
  tube(points, radius, mat, seg) {
    const sides = seg || (this.lowGpu ? 6 : 8)
    for (let i = 0; i < points.length - 1; i += 1) {
      const a = points[i]
      const b = points[i + 1]
      _dir.set(b[0] - a[0], b[1] - a[1], b[2] - a[2])
      const len = _dir.length()
      if (len < 1e-4) continue
      _mid.set((a[0] + b[0]) / 2, (a[1] + b[1]) / 2, (a[2] + b[2]) / 2)
      _dir.multiplyScalar(1 / len)
      _q.setFromUnitVectors(_y, _dir)
      const rad = i % 2 === 0 ? radius : radius * 1.16
      const geo = new THREE.CylinderGeometry(rad, rad, len, sides)
      _m.compose(_mid, _q, _s.set(1, 1, 1))
      this.addM(geo, mat, _m)
    }
    return this
  }
  build(group) {
    const used = new Set()
    for (const [mat, list] of this.bins) {
      if (!list.length) continue
      used.add(mat)
      const geo = mergeGeometries(list)
      list.forEach(part => part.dispose())
      const mesh = new THREE.Mesh(geo, mat)
      const glassy = mat.transparent && mat.opacity < 0.95
      mesh.castShadow = !this.lowGpu && !glassy
      mesh.receiveShadow = !this.lowGpu && !glassy
      mesh.name = mat.name || 'part'
      group.add(mesh)
    }
    this.bins.clear()
    for (const mat of this.owned) {
      if (used.has(mat)) continue
      mat.map?.dispose()
      mat.dispose()
    }
    return group
  }
}

function place(group, opts) {
  const p = opts.position
  if (Array.isArray(p)) group.position.set(Number(p[0]) || 0, Number(p[1]) || 0, Number(p[2]) || 0)
  else if (p) group.position.set(Number(p.x) || 0, Number(p.y) || 0, Number(p.z) || 0)
  if (typeof opts.rotationY === 'number') group.rotation.y = opts.rotationY
  if (typeof opts.scale === 'number' && opts.scale > 0) group.scale.setScalar(opts.scale)
}

function truckLabel() {
  return paintTexture(512, 160, (g, w, h) => {
    g.fillStyle = '#e25c12'
    g.fillRect(0, 0, w, h)
    g.strokeStyle = '#1c140c'
    g.lineWidth = 14
    g.strokeRect(8, 8, w - 16, h - 16)
    g.fillStyle = '#fff8ef'
    g.font = 'bold 78px "PingFang SC","Microsoft YaHei",sans-serif'
    g.textAlign = 'center'
    g.textBaseline = 'middle'
    g.fillText('龙吸水', w / 2, 62)
    g.font = '28px "PingFang SC","Microsoft YaHei",sans-serif'
    g.fillText('应急排水抢险', w / 2, 118)
  })
}

function rampGeo(width, length, rearH, frontH) {
  const x0 = -length / 2
  const x1 = length / 2
  const z0 = -width / 2
  const z1 = width / 2
  const v = [
    [x0, 0, z0], [x1, 0, z0], [x1, 0, z1], [x0, 0, z1],
    [x0, rearH, z0], [x1, frontH, z0], [x1, frontH, z1], [x0, rearH, z1],
  ]
  const faces = [
    [0, 2, 1], [0, 3, 2],
    [4, 5, 6], [4, 6, 7],
    [0, 1, 5], [0, 5, 4],
    [3, 6, 2], [3, 7, 6],
    [0, 4, 7], [0, 7, 3],
    [1, 2, 6], [1, 6, 5],
  ]
  const pos = new Float32Array(faces.length * 9)
  let o = 0
  for (const f of faces) {
    for (const idx of f) {
      pos[o] = v[idx][0]
      pos[o + 1] = v[idx][1]
      pos[o + 2] = v[idx][2]
      o += 3
    }
  }
  const geo = new THREE.BufferGeometry()
  geo.setAttribute('position', new THREE.BufferAttribute(pos, 3))
  geo.computeVertexNormals()
  return geo
}

function buildSpray(lowGpu, muzzle, jetDir) {
  const count = lowGpu ? 36 : 120
  const positions = new Float32Array(count * 3)
  const life = new Float32Array(count)
  const lateral = new Float32Array(count)
  const vertical = new Float32Array(count)
  for (let i = 0; i < count; i += 1) {
    life[i] = hash(i + 4)
    lateral[i] = (hash(i + 1) - 0.5) * 2
    vertical[i] = (hash(i + 9) - 0.5) * 2
    positions[i * 3] = muzzle.x
    positions[i * 3 + 1] = muzzle.y
    positions[i * 3 + 2] = muzzle.z
  }
  const geo = new THREE.BufferGeometry()
  geo.setAttribute('position', new THREE.BufferAttribute(positions, 3))
  const mat = new THREE.PointsMaterial({
    color: 0xb7e4ff,
    size: lowGpu ? 0.22 : 0.14,
    transparent: true,
    opacity: 0.82,
    depthWrite: false,
    sizeAttenuation: true,
  })
  mat.userData.asset = 'pump-truck'
  const spray = new THREE.Points(geo, mat)
  spray.name = 'discharge-jet'
  spray.frustumCulled = false
  spray.visible = false
  spray.userData.fx = { count, life, lateral, vertical, muzzle, jetDir }
  return spray
}

export function buildEmergencyPumpTruck(opts = {}) {
  const lowGpu = !!opts.lowGpu
  const kit = new Kit(lowGpu)
  const orange = kit.mat({ name: 'orange', color: 0xe36a12, roughness: 0.48, metalness: 0.04 })
  const dark = kit.mat({ name: 'dark', color: 0x1b1f27, roughness: 0.92, metalness: 0.02 })
  const metal = kit.mat({ name: 'metal', color: 0xb7c2cc, roughness: 0.36, metalness: 0.55 })
  const glass = kit.mat({
    name: 'glass',
    color: lowGpu ? 0x6e93ab : 0xb7dff5,
    roughness: 0.08,
    metalness: 0.12,
    transparent: !lowGpu,
    opacity: lowGpu ? 1 : 0.42,
    depthWrite: !!lowGpu,
    side: lowGpu ? THREE.FrontSide : THREE.DoubleSide,
  })
  const lampWhite = kit.mat({ name: 'headlamp', color: 0xfff4d2, emissive: 0xfff1c4, emissiveIntensity: 0.85, roughness: 0.3 })
  const lampRed = kit.mat({ name: 'strobe-red', color: 0xff3b30, emissive: 0xff2a22, emissiveIntensity: 0.7, roughness: 0.35 })
  const lampBlue = kit.mat({ name: 'strobe-blue', color: 0x2f7bff, emissive: 0x1d5dff, emissiveIntensity: 0.7, roughness: 0.35 })
  const lampAmber = kit.mat({ name: 'strobe-amber', color: 0xffb020, emissive: 0xff9a00, emissiveIntensity: 0.65, roughness: 0.35 })
  const yellow = kit.mat({ name: 'hazard', color: 0xf0c400, roughness: 0.5, metalness: 0.04 })
  const hoseMat = kit.mat({ name: 'hose', color: 0x2f6b32, roughness: 0.84, metalness: 0.02 })
  const lampGreen = kit.mat({ name: 'run-lamp', color: 0x37d67a, emissive: 0x16a34a, emissiveIntensity: 0.05, roughness: 0.4 })
  const labelMap = truckLabel()
  const decal = labelMap
    ? kit.mat({ name: 'decal', color: 0xffffff, roughness: 0.62, map: labelMap })
    : null

  const group = new THREE.Group()
  group.name = opts.name || 'emergency-pump-truck'
  group.userData.assetType = 'emergency-pump-truck'
  group.userData.lowGpu = lowGpu
  group.userData.size = { w: 8.7, h: 3.55, d: 2.55 }

  // 底盘、三轴与保险杠。原点在地面中心。
  kit.box(8.15, 0.28, 0.12, 0.05, 0.62, 0.55, dark)
  kit.box(8.15, 0.28, 0.12, 0.05, 0.62, -0.55, dark)
  kit.box(7.6, 0.08, 1.15, 0.05, 0.78, 0, dark)
  kit.box(2.35, 0.22, 0.28, 4.22, 0.48, 0, dark)
  kit.box(0.12, 0.42, 2.2, 4.32, 0.5, 0, metal)
  const axles = [3.15, -0.15, -1.45]
  for (const x of axles) {
    kit.cyl(0.08, 0.08, 2.35, x, 0.48, 0, metal, Math.PI / 2, 0, 0, 8)
    for (const z of [-1.05, 1.05]) {
      kit.cyl(0.48, 0.48, 0.28, x, 0.48, z, dark, Math.PI / 2, 0, 0, kit.seg)
      kit.cyl(0.22, 0.22, 0.3, x, 0.48, z > 0 ? z + 0.02 : z - 0.02, metal, Math.PI / 2, 0, 0, 8)
    }
  }
  kit.box(0.55, 0.16, 1.7, 3.55, 0.42, 0, metal)
  kit.box(0.7, 0.55, 0.42, -0.2, 0.7, -1.02, metal)

  // 驾驶室、机盖、挡风玻璃、后视镜。
  kit.box(1.85, 0.92, 2.2, 2.55, 0.95, 0, orange)
  kit.box(1.55, 0.92, 2.05, 2.35, 1.87, 0, orange)
  kit.add(rampGeo(2.05, 1.15, 0.72, 0.38), orange, 3.72, 0.95, 0)
  kit.box(0.9, 0.16, 2.15, 2.15, 2.75, 0, orange)
  kit.boxC(0.05, 0.78, 1.85, 3.22, 2.18, 0, glass, 0, 0, 0.46)
  kit.boxC(0.04, 0.48, 0.72, 2.72, 2.22, 1.04, glass, 0, 0, 0.08)
  kit.boxC(0.04, 0.48, 0.72, 2.72, 2.22, -1.04, glass, 0, 0, -0.08)
  kit.box(0.08, 0.22, 0.16, 2.95, 2.15, 1.28, metal)
  kit.box(0.08, 0.22, 0.16, 2.95, 2.15, -1.28, metal)
  kit.boxC(0.06, 0.18, 0.22, 3.02, 2.15, 1.4, glass)
  kit.boxC(0.06, 0.18, 0.22, 3.02, 2.15, -1.4, glass)
  kit.cyl(0.07, 0.09, 0.7, 2.05, 1.15, -0.85, metal)

  // 前大灯与转向灯。
  for (const z of [-0.78, 0.78]) {
    kit.box(0.08, 0.18, 0.32, 4.28, 0.95, z, lampWhite)
    kit.box(0.06, 0.1, 0.16, 4.28, 0.78, z, lampAmber)
  }

  // 车顶红蓝/琥珀工程爆闪灯。
  kit.box(1.15, 0.1, 0.42, 2.35, 2.9, 0, dark)
  kit.box(0.28, 0.16, 0.32, 2.05, 3.02, 0, lampRed)
  kit.box(0.22, 0.14, 0.28, 2.35, 3.04, 0, lampAmber)
  kit.box(0.28, 0.16, 0.32, 2.65, 3.02, 0, lampBlue)
  kit.box(0.1, 0.08, 0.1, 1.95, 3.08, 0.22, lampRed)
  kit.box(0.1, 0.08, 0.1, 2.75, 3.08, -0.22, lampBlue)

  // 防雨设备箱、格栅、黄黑警示条纹。
  kit.box(4.55, 1.55, 2.28, -1.15, 1.02, 0, orange)
  kit.box(4.7, 0.08, 2.42, -1.15, 2.57, 0, orange)
  kit.box(4.35, 0.06, 2.1, -1.15, 1.08, 0, metal)
  for (const z of [-1.16, 1.16]) {
    for (let i = 0; i < 5; i += 1) kit.box(1.15, 0.06, 0.04, -1.7, 1.35 + i * 0.2, z, dark)
  }
  for (let i = 0; i < 6; i += 1) {
    const mat = i % 2 === 0 ? yellow : dark
    kit.box(0.08, 0.16, 2.32, -3.46 + i * 0.16, 0.95, 0, mat)
    kit.box(0.7, 0.1, 0.06, -2.6, 1.22 + i * 0.16, 1.16, mat)
  }
  kit.box(0.46, 0.28, 0.04, -0.35, 1.85, 1.16, lampGreen)
  kit.box(0.7, 0.5, 0.05, 0.85, 1.45, 1.16, dark)
  if (decal) kit.add(new THREE.PlaneGeometry(2.15, 0.68), decal, -1.55, 2.05, 1.17)
  else kit.box(2.15, 0.42, 0.04, -1.55, 1.85, 1.15, yellow)

  // 侧置软管卷盘与柔性吸水管。
  kit.cyl(0.62, 0.62, 0.08, -1.35, 1.72, 1.22, metal, Math.PI / 2, 0, 0, kit.seg)
  kit.cyl(0.62, 0.62, 0.08, -1.35, 1.72, 1.52, metal, Math.PI / 2, 0, 0, kit.seg)
  kit.cyl(0.46, 0.46, 0.28, -1.35, 1.72, 1.37, hoseMat, Math.PI / 2, 0, 0, kit.seg)
  kit.cyl(0.08, 0.08, 0.46, -1.35, 1.72, 1.37, metal, Math.PI / 2, 0, 0, 8)
  kit.tube([
    [-1.35, 1.25, 1.4],
    [-1.35, 0.42, 1.85],
    [-0.2, 0.2, 2.05],
    [1.35, 0.16, 1.95],
    [2.55, 0.14, 1.45],
    [3.15, 0.18, 0.85],
  ], 0.11, hoseMat)
  kit.cyl(0.16, 0.2, 0.22, 3.15, 0.22, 0.85, metal)

  // 箱顶排水炮。
  const elev = 0.42
  kit.cyl(0.18, 0.22, 0.28, 0.85, 2.78, 0.15, metal)
  kit.cyl(0.09, 0.11, 1.15, 0.9, 3.08, 0.72, metal, elev, 0, 0, 8)
  kit.cyl(0.13, 0.1, 0.16, 0.95, 3.28, 1.22, metal, elev, 0, 0, 8)
  const muzzle = new THREE.Vector3(0.98, 3.36, 1.48)
  const jetDir = new THREE.Vector3(0.08, Math.sin(elev), Math.cos(elev)).normalize()
  const spray = buildSpray(lowGpu, muzzle, jetDir)
  group.add(spray)

  kit.build(group)
  place(group, opts)

  const state = { active: false, intensity: 0 }
  group.userData.setActive = (active, intensity = 1) => {
    if (group.userData.disposed) return state
    state.active = !!active
    const next = Number(intensity)
    state.intensity = Number.isFinite(next) ? Math.min(1, Math.max(0, next)) : 1
    spray.visible = state.active && state.intensity > 0.02
    lampGreen.emissiveIntensity = state.active ? 0.85 : 0.05
    return state
  }
  group.userData.animate = (t = 0, dt = 1 / 60) => {
    if (group.userData.disposed) return
    const time = Number.isFinite(t) ? t : 0
    const blink = Math.abs(Math.sin(time * 10))
    lampRed.emissiveIntensity = 0.12 + blink * 1.55
    lampBlue.emissiveIntensity = 0.12 + (1 - blink) * 1.55
    lampAmber.emissiveIntensity = 0.18 + Math.abs(Math.sin(time * 16)) * 1.15
    lampGreen.emissiveIntensity = state.active ? 0.45 + 0.5 * Math.abs(Math.sin(time * 6)) : 0.05
    if (!spray.visible) return
    const step = Math.min(Math.max(Number(dt) || 1 / 60, 0), 0.08)
    const fx = spray.userData.fx
    const arr = spray.geometry.attributes.position.array
    const reach = 3.4 + 6.2 * state.intensity
    for (let i = 0; i < fx.count; i += 1) {
      fx.life[i] += step * (0.55 + (i % 5) * 0.06)
      if (fx.life[i] > 1) fx.life[i] -= 1
      const u = fx.life[i]
      const along = u * reach
      const spread = u * (0.18 + 0.42 * (1 - state.intensity))
      arr[i * 3] = fx.muzzle.x + fx.jetDir.x * along + fx.lateral[i] * spread
      arr[i * 3 + 1] = fx.muzzle.y + fx.jetDir.y * along + fx.vertical[i] * spread * 0.45 - u * u * 1.45
      arr[i * 3 + 2] = fx.muzzle.z + fx.jetDir.z * along
    }
    spray.geometry.attributes.position.needsUpdate = true
  }
  return group
}
