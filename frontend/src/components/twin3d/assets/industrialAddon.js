// 园区工业细部：光伏停车棚、门卫岗亭与道闸、玻璃钢除臭塔、蓝色储罐撬装。
// 单位米，Y 轴向上。每个组件按材质合并，绘制批次不超过 15。
// lowGpu 改用 Lambert 并降低圆分段，避免软件渲染走 PBR 着色器。
import * as THREE from 'three'

const _m = new THREE.Matrix4()
const _q = new THREE.Quaternion()
const _e = new THREE.Euler()
const _s = new THREE.Vector3()
const _p = new THREE.Vector3()
const _y = new THREE.Vector3(0, 1, 0)
const _dir = new THREE.Vector3()
const _mid = new THREE.Vector3()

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

function createKit(lowGpu, asset) {
  const kit = {
    lowGpu: !!lowGpu,
    seg: lowGpu ? 6 : 12,
    bins: new Map(),
    owned: [],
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
      const material = kit.lowGpu
        ? new THREE.MeshLambertMaterial(common)
        : new THREE.MeshStandardMaterial({ ...common, roughness: spec.roughness ?? 0.58, metalness: spec.metalness ?? 0.08 })
      material.userData.asset = asset
      kit.owned.push(material)
      return material
    },
    addM(geo, mat, matrix) {
      const g = takeGeo(geo)
      g.applyMatrix4(matrix)
      if (!g.attributes.normal) g.computeVertexNormals()
      let list = kit.bins.get(mat)
      if (!list) kit.bins.set(mat, list = [])
      list.push(g)
      return kit
    },
    add(geo, mat, x = 0, y = 0, z = 0, rx = 0, ry = 0, rz = 0, sx = 1, sy = 1, sz = 1) {
      _m.compose(_p.set(x, y, z), _q.setFromEuler(_e.set(rx, ry, rz)), _s.set(sx, sy, sz))
      return kit.addM(geo, mat, _m)
    },
    box(w, h, d, x, y, z, mat, ry = 0) {
      return kit.add(new THREE.BoxGeometry(w, h, d), mat, x, y + h / 2, z, 0, ry, 0)
    },
    boxC(w, h, d, x, y, z, mat, rx = 0, ry = 0, rz = 0) {
      return kit.add(new THREE.BoxGeometry(w, h, d), mat, x, y, z, rx, ry, rz)
    },
    cyl(rt, rb, h, x, y, z, mat, rx = 0, ry = 0, rz = 0, seg) {
      return kit.add(new THREE.CylinderGeometry(rt, rb, h, seg || kit.seg), mat, x, y, z, rx, ry, rz)
    },
    tube(points, radius, mat, seg) {
      const sides = seg || kit.seg
      for (let i = 0; i < points.length - 1; i += 1) {
        const a = points[i]
        const b = points[i + 1]
        _dir.set(b[0] - a[0], b[1] - a[1], b[2] - a[2])
        const len = _dir.length()
        if (len < 1e-4) continue
        _mid.set((a[0] + b[0]) / 2, (a[1] + b[1]) / 2, (a[2] + b[2]) / 2)
        _dir.multiplyScalar(1 / len)
        _q.setFromUnitVectors(_y, _dir)
        const geo = new THREE.CylinderGeometry(radius, radius, len, sides)
        _m.compose(_mid, _q, _s.set(1, 1, 1))
        kit.addM(geo, mat, _m)
      }
      return kit
    },
    build(group) {
      const used = new Set()
      for (const [mat, list] of kit.bins) {
        if (!list.length) continue
        used.add(mat)
        const geo = mergeGeometries(list)
        list.forEach(part => part.dispose())
        const mesh = new THREE.Mesh(geo, mat)
        const glassy = mat.transparent && mat.opacity < 0.95
        mesh.castShadow = !kit.lowGpu && !glassy
        mesh.receiveShadow = !kit.lowGpu && !glassy
        mesh.name = mat.name || 'part'
        group.add(mesh)
      }
      kit.bins.clear()
      for (const mat of kit.owned) {
        if (used.has(mat)) continue
        mat.map?.dispose()
        mat.dispose()
      }
      return group
    },
  }
  return kit
}

function place(group, opts) {
  const p = opts.position
  if (Array.isArray(p)) group.position.set(Number(p[0]) || 0, Number(p[1]) || 0, Number(p[2]) || 0)
  else if (p) group.position.set(Number(p.x) || 0, Number(p.y) || 0, Number(p.z) || 0)
  if (typeof opts.rotationY === 'number') group.rotation.y = opts.rotationY
  if (typeof opts.scale === 'number' && opts.scale > 0) group.scale.setScalar(opts.scale)
}

function finish(group, kit, opts) {
  kit.build(group)
  place(group, opts)
  return group
}

function pvCells() {
  return paintTexture(128, 128, (g, w, h) => {
    g.fillStyle = '#0c316e'
    g.fillRect(0, 0, w, h)
    g.strokeStyle = '#8ec4ef'
    g.lineWidth = 3
    for (let i = 1; i < 4; i += 1) {
      const p = (i / 4) * w
      g.beginPath()
      g.moveTo(p, 0)
      g.lineTo(p, h)
      g.stroke()
      g.beginPath()
      g.moveTo(0, p)
      g.lineTo(w, p)
      g.stroke()
    }
    g.strokeStyle = '#e7f4ff'
    g.lineWidth = 4
    g.beginPath()
    g.moveTo(0, h / 2)
    g.lineTo(w, h / 2)
    g.stroke()
  })
}

export function buildSolarCarport(opts = {}) {
  const lowGpu = !!opts.lowGpu
  const kit = createKit(lowGpu, 'solar-carport')
  const pvMap = pvCells()
  const pv = kit.mat({
    name: 'pv',
    color: pvMap ? 0xffffff : 0x14386f,
    map: pvMap,
    roughness: 0.32,
    metalness: 0.4,
    emissive: 0x10284f,
    emissiveIntensity: 0.14,
  })
  const aluminum = kit.mat({ name: 'aluminum', color: 0xd5dde4, roughness: 0.34, metalness: 0.62 })
  const asphalt = kit.mat({ name: 'asphalt', color: 0x3a414c, roughness: 0.94, metalness: 0 })
  const yellow = kit.mat({ name: 'stall-line', color: 0xf2c200, roughness: 0.6, metalness: 0 })
  const body = kit.mat({ name: 'ev-body', color: 0xf4f7fb, roughness: 0.45, metalness: 0.08 })
  const glass = kit.mat({
    name: 'ev-glass',
    color: lowGpu ? 0x6d8fa3 : 0xb9e2f6,
    transparent: !lowGpu,
    opacity: lowGpu ? 1 : 0.45,
    depthWrite: !!lowGpu,
    roughness: 0.08,
    metalness: 0.1,
  })
  const tire = kit.mat({ name: 'tire', color: 0x1a1e24, roughness: 0.95, metalness: 0 })
  const accent = kit.mat({ name: 'ev-accent', color: 0x1d6fd0, roughness: 0.4, metalness: 0.15 })
  const beacon = kit.mat({ name: 'beacon', color: 0xffb020, emissive: 0xff9800, emissiveIntensity: 0.7, roughness: 0.35 })

  const length = opts.length ?? 16
  const depth = opts.depth ?? 6.6
  const eaves = 2.55
  const ridge = 3.45
  const stalls = Math.max(1, opts.stalls ?? 4)
  const z0 = -depth * 0.4
  const z1 = depth * 0.4
  const yAt = z => ridge + (eaves - ridge) * ((z - z0) / (z1 - z0))
  const tilt = Math.atan2(ridge - eaves, z1 - z0)
  const group = new THREE.Group()
  group.name = opts.name || 'solar-carport'
  group.userData.assetType = 'solar-carport'
  group.userData.lowGpu = lowGpu
  group.userData.size = { w: length, h: ridge, d: depth }

  kit.box(length + 1.4, 0.08, depth + 2.6, 0, 0, 0.2, asphalt)
  const cols = lowGpu ? 3 : 4
  for (let c = 0; c < cols; c += 1) {
    const x = -length / 2 + 0.45 + c * ((length - 0.9) / (cols - 1))
    for (const z of [z0, z1]) kit.box(0.16, yAt(z) - 0.05, 0.16, x, 0.08, z, aluminum)
  }
  kit.box(length - 0.3, 0.12, 0.16, 0, yAt(z0) - 0.08, z0, aluminum)
  kit.box(length - 0.3, 0.12, 0.16, 0, yAt(z1) - 0.08, z1, aluminum)
  const purlins = lowGpu ? 4 : 6
  for (let c = 0; c < purlins; c += 1) {
    const x = -length / 2 + 0.8 + c * ((length - 1.6) / (purlins - 1))
    const z = (z0 + z1) / 2
    kit.boxC(0.08, 0.08, (z1 - z0) * 0.98, x, yAt(z) + 0.02, z, aluminum, tilt, 0, 0)
  }
  const nx = lowGpu ? 6 : 8
  const nz = 2
  const pw = (length - 0.7) / nx - 0.05
  const pd = (z1 - z0) / nz - 0.08
  for (let ix = 0; ix < nx; ix += 1) {
    for (let iz = 0; iz < nz; iz += 1) {
      const x = -length / 2 + 0.4 + pw / 2 + ix * (pw + 0.05)
      const z = z0 + pd / 2 + 0.04 + iz * (pd + 0.08)
      kit.boxC(pw, 0.045, pd, x, yAt(z) + 0.08, z, pv, tilt, 0, 0)
    }
  }

  const stallW = (length - 1.1) / stalls
  for (let i = 0; i <= stalls; i += 1) {
    const x = -length / 2 + 0.55 + i * stallW
    kit.box(0.08, 0.02, depth * 0.62, x, 0.08, 0.35, yellow)
  }
  kit.box(length - 1.3, 0.02, 0.08, 0, 0.08, z1 - 0.35, yellow)

  const evX = -length / 2 + 0.55 + stallW * 1.5
  const evZ = 0.15
  kit.box(1.15, 0.42, 2.4, evX, 0.38, evZ, body)
  kit.box(1.08, 0.62, 1.2, evX, 0.78, evZ - 0.2, body)
  kit.box(1.18, 0.08, 2.15, evX, 0.56, evZ, accent)
  kit.boxC(0.98, 0.4, 0.04, evX, 1.05, evZ + 0.38, glass, -0.28, 0, 0)
  kit.box(0.16, 0.1, 0.22, evX, 1.42, evZ - 0.15, beacon)
  for (const [dx, dz] of [[-0.48, 0.72], [0.48, 0.72], [-0.48, -0.72], [0.48, -0.72]]) {
    kit.cyl(0.28, 0.28, 0.16, evX + dx, 0.36, evZ + dz, tire, Math.PI / 2, 0, 0, kit.seg)
    kit.cyl(0.12, 0.12, 0.18, evX + dx, 0.36, evZ + dz, aluminum, Math.PI / 2, 0, 0, 6)
  }
  return finish(group, kit, opts)
}

function plaqueTexture(text) {
  return paintTexture(640, 160, (g, w, h) => {
    g.fillStyle = '#0d4c86'
    g.fillRect(0, 0, w, h)
    g.fillStyle = '#e6c36a'
    g.fillRect(0, 0, w, 12)
    g.fillRect(0, h - 12, w, 12)
    g.fillStyle = '#f5f9ff'
    g.textAlign = 'center'
    g.textBaseline = 'middle'
    const size = Math.max(28, Math.min(58, Math.floor(560 / Math.max(text.length, 1))))
    g.font = 'bold ' + size + 'px "PingFang SC","Microsoft YaHei",sans-serif'
    g.fillText(text, w / 2, h / 2 + 4)
  })
}

export function buildGuardhouseAndGate(opts = {}) {
  const lowGpu = !!opts.lowGpu
  const kit = createKit(lowGpu, 'guardhouse-gate')
  const siteName = String(opts.siteName || opts.title || '苏水应急调度场站')
  const signMap = plaqueTexture(siteName)
  const wall = kit.mat({ name: 'wall', color: 0xe7eef5, roughness: 0.72, metalness: 0.02 })
  const glass = kit.mat({
    name: 'glass',
    color: lowGpu ? 0x7f9aab : 0xc5e7f8,
    transparent: !lowGpu,
    opacity: lowGpu ? 1 : 0.38,
    depthWrite: !!lowGpu,
    roughness: 0.06,
    metalness: 0.12,
    side: lowGpu ? THREE.FrontSide : THREE.DoubleSide,
  })
  const roof = kit.mat({ name: 'roof', color: 0x2c3442, roughness: 0.55, metalness: 0.2 })
  const metal = kit.mat({ name: 'metal', color: 0xc5ced6, roughness: 0.32, metalness: 0.6 })
  const stripeRed = kit.mat({ name: 'barrier-red', color: 0xd6453d, roughness: 0.5, metalness: 0.05 })
  const stripeWhite = kit.mat({ name: 'barrier-white', color: 0xf7f8fa, roughness: 0.45, metalness: 0.02 })
  const plaque = kit.mat({
    name: 'plaque',
    color: signMap ? 0xffffff : 0x0d4c86,
    map: signMap,
    roughness: 0.4,
    metalness: 0.12,
    emissive: signMap ? 0x000000 : 0x0a3768,
    emissiveIntensity: signMap ? 0 : 0.12,
  })
  const gold = kit.mat({ name: 'plaque-trim', color: 0xe3c36d, roughness: 0.38, metalness: 0.35, emissive: 0x8a6a22, emissiveIntensity: 0.08 })
  const concrete = kit.mat({ name: 'concrete', color: 0xc9cfd4, roughness: 0.92, metalness: 0 })
  const wood = kit.mat({ name: 'desk', color: 0x8d6a43, roughness: 0.8, metalness: 0 })
  const gateLamp = kit.mat({ name: 'gate-lamp', color: 0x3ddc86, emissive: 0x16a34a, emissiveIntensity: 0.8, roughness: 0.4 })

  const group = new THREE.Group()
  group.name = opts.name || 'guardhouse-gate'
  group.userData.assetType = 'guardhouse-gate'
  group.userData.lowGpu = lowGpu
  group.userData.siteName = siteName
  group.userData.size = { w: 9.6, h: 3.7, d: 4.2 }

  kit.box(4.4, 0.16, 3.5, -0.25, 0, 0, concrete)
  kit.box(3.25, 0.08, 2.45, -0.35, 0.16, 0, wall)
  kit.box(3.35, 2.5, 0.1, -0.35, 0.24, -1.18, wall)
  kit.box(0.1, 2.5, 2.35, -1.95, 0.24, 0, wall)
  kit.box(0.1, 1.05, 2.25, 1.25, 0.24, 0, wall)
  kit.boxC(0.04, 1.35, 2.1, 1.27, 1.72, 0, glass)
  kit.boxC(0.04, 1.55, 3.05, -0.35, 1.55, 1.2, glass)
  kit.box(0.08, 2.05, 0.86, -2.02, 0.24, 0.2, roof)
  kit.box(1.15, 0.72, 0.48, -0.45, 0.24, -0.55, wood)
  kit.box(0.62, 0.38, 0.22, -0.85, 1.35, -1.32, metal)
  kit.box(4.5, 0.12, 3.7, -0.25, 2.76, 0.05, roof)
  kit.box(3.5, 0.7, 0.08, -0.2, 2.95, -1.72, plaque)
  kit.box(3.66, 0.06, 0.1, -0.2, 3.32, -1.72, gold)
  kit.box(3.66, 0.06, 0.1, -0.2, 2.62, -1.72, gold)
  kit.box(0.06, 0.7, 0.1, -2.0, 2.95, -1.72, gold)
  kit.box(0.06, 0.7, 0.1, 1.6, 2.95, -1.72, gold)

  const pivot = new THREE.Vector3(1.9, 0.98, 0)
  const angle = opts.open ? 1.2 : 0
  kit.box(1.35, 0.14, 1.5, pivot.x, 0, 0, concrete)
  kit.box(0.42, 0.95, 0.36, pivot.x, 0.14, 0, metal)
  kit.box(0.16, 0.12, 0.12, pivot.x + 0.18, 0.85, 0.2, gateLamp)
  kit.box(0.16, 0.9, 0.16, 7.55, 0.14, 0, metal)
  const sections = [[0.15, 2.2, 0.15], [2.2, 3.95, 0.12], [3.95, 5.6, 0.09]]
  const axis = new THREE.Vector3(0, 0, 1)
  for (const [a, b, height] of sections) {
    const stripes = lowGpu ? 4 : 6
    const len = (b - a) / stripes
    for (let i = 0; i < stripes; i += 1) {
      const x0 = a + i * len
      const piece = len - 0.03
      const q = new THREE.Quaternion().setFromAxisAngle(axis, angle)
      const center = new THREE.Vector3(x0 + piece / 2, 0, 0).applyQuaternion(q).add(pivot)
      const matrix = new THREE.Matrix4().compose(center, q, new THREE.Vector3(1, 1, 1))
      kit.addM(new THREE.BoxGeometry(piece, height, 0.1), i % 2 ? stripeWhite : stripeRed, matrix)
    }
  }
  group.userData.open = !!opts.open
  return finish(group, kit, opts)
}

export function buildDeodorTower(opts = {}) {
  const lowGpu = !!opts.lowGpu
  const kit = createKit(lowGpu, 'deodor-tower')
  const frp = kit.mat({ name: 'frp', color: 0xc9d5c6, roughness: 0.62, metalness: 0.04 })
  const band = kit.mat({ name: 'frp-band', color: 0x6f917c, roughness: 0.55, metalness: 0.06 })
  const steel = kit.mat({ name: 'steel', color: 0x8e9ba8, roughness: 0.4, metalness: 0.5 })
  const concrete = kit.mat({ name: 'concrete', color: 0xc5cac4, roughness: 0.94, metalness: 0 })
  const hazard = kit.mat({ name: 'stack-hazard', color: 0xd24b3a, roughness: 0.5, metalness: 0.05 })
  const media = kit.mat({ name: 'packing', color: 0x6a5134, roughness: 0.9, metalness: 0 })
  const motor = kit.mat({ name: 'fan-motor', color: 0x1f5f93, roughness: 0.42, metalness: 0.25 })
  const seg = lowGpu ? 8 : 16
  const group = new THREE.Group()
  group.name = opts.name || 'deodor-tower'
  group.userData.assetType = 'deodor-tower'
  group.userData.lowGpu = lowGpu
  group.userData.size = { w: 14, h: 16.6, d: 6 }

  kit.box(13.5, 0.22, 5.6, 0.4, 0, 0, concrete)
  const towerR = 1.42
  const towerH = 6.5
  const towerY = 0.22
  kit.cyl(towerR, towerR, towerH, 0, towerY + towerH / 2, 0, frp, 0, 0, 0, seg)
  kit.cyl(towerR + 0.08, towerR + 0.08, 0.12, 0, towerY + 0.5, 0, band, 0, 0, 0, seg)
  kit.cyl(towerR + 0.08, towerR + 0.08, 0.12, 0, towerY + 3.1, 0, band, 0, 0, 0, seg)
  kit.cyl(towerR + 0.08, towerR + 0.08, 0.12, 0, towerY + towerH - 0.15, 0, band, 0, 0, 0, seg)
  kit.cyl(towerR + 0.02, towerR + 0.02, 1.15, 0, towerY + 3.35, 0, media, 0, 0, 0, seg)
  kit.add(new THREE.ConeGeometry(towerR, 1.15, seg), frp, 0, towerY + towerH + 0.42, 0)
  kit.add(new THREE.TorusGeometry(towerR - 0.25, 0.06, lowGpu ? 4 : 6, seg), steel, 0, towerY + towerH - 0.35, 0, Math.PI / 2, 0, 0)
  kit.cyl(0.16, 0.16, 0.08, towerR * 0.2, towerY + 2.2, towerR - 0.02, steel, Math.PI / 2, 0, 0, 8)

  const rungStep = lowGpu ? 0.7 : 0.38
  for (let y = towerY + 0.4; y < towerY + towerH - 0.3; y += rungStep) {
    kit.box(0.46, 0.03, 0.04, 0, y, towerR + 0.08, steel)
  }
  kit.box(0.04, towerH - 0.2, 0.04, -0.2, towerY + 0.3, towerR + 0.1, steel)
  kit.box(0.04, towerH - 0.2, 0.04, 0.2, towerY + 0.3, towerR + 0.1, steel)

  kit.tube([[-6.4, 1.55, 0], [-towerR - 0.02, 1.55, 0]], 0.4, frp, seg)
  kit.tube([[-6.4, 4.35, 1.15], [-1.7, 4.35, 1.15], [-1.7, 1.7, 1.15]], 0.34, frp, seg)
  for (const x of [-6.2, -4.2, -2.4]) {
    kit.box(0.12, 4.2, 0.12, x, 0.22, 1.15, steel)
    kit.box(0.7, 0.08, 0.12, x, 4.15, 1.15, steel)
  }
  kit.tube([
    [0.15, towerY + towerH + 0.15, 0],
    [3.3, towerY + towerH + 0.15, 0],
    [3.3, 2.55, 0],
    [5.15, 2.55, 0],
  ], 0.36, frp, seg)

  kit.cyl(0.78, 0.78, 0.72, 3.3, 2.15, 0, frp, 0, 0, Math.PI / 2, seg)
  kit.box(0.7, 1.15, 0.7, 3.3, 0.22, 0, steel)
  kit.cyl(0.28, 0.28, 0.7, 3.95, 2.15, 0, motor, 0, 0, Math.PI / 2, 10)
  kit.box(1.5, 0.28, 1.2, 3.5, 0.22, 0, concrete)

  const stackX = 6.55
  const stackH = 15.6
  kit.box(1.5, 0.28, 1.5, stackX, 0.22, 0, concrete)
  kit.cyl(0.46, 0.46, stackH, stackX, 0.5 + stackH / 2, 0, frp, 0, 0, 0, seg)
  kit.cyl(0.5, 0.5, 0.42, stackX, 14.7, 0, hazard, 0, 0, 0, seg)
  kit.cyl(0.5, 0.5, 0.36, stackX, 15.55, 0, hazard, 0, 0, 0, seg)
  kit.add(new THREE.ConeGeometry(0.5, 0.45, seg), frp, stackX, 16.35, 0)
  kit.add(new THREE.RingGeometry(0.5, 1.25, seg), steel, stackX, 10, 0, -Math.PI / 2, 0, 0)
  for (let i = 0; i < 4; i += 1) {
    const a = i * Math.PI / 2 + Math.PI / 4
    kit.box(0.06, 0.7, 0.06, stackX + Math.cos(a) * 1.05, 10, Math.sin(a) * 1.05, steel)
  }
  for (let y = 0.8; y < 15.2; y += lowGpu ? 0.9 : 0.45) kit.box(0.32, 0.03, 0.04, stackX, y, 0.58, steel)
  kit.box(0.04, 14.6, 0.04, stackX - 0.14, 0.6, 0.62, steel)
  kit.box(0.04, 14.6, 0.04, stackX + 0.14, 0.6, 0.62, steel)
  kit.cyl(0.05, 0.05, 0.35, stackX - 0.2, 10.15, 0.7, steel, Math.PI / 2, 0, 0, 6)
  return finish(group, kit, opts)
}

export function buildTankSkidBlue(opts = {}) {
  const lowGpu = !!opts.lowGpu
  const kit = createKit(lowGpu, 'tank-skid-blue')
  const blue = kit.mat({ name: 'tank', color: 0x1a73c7, roughness: 0.32, metalness: 0.28, emissive: 0x0c3f78, emissiveIntensity: 0.08 })
  const yellow = kit.mat({ name: 'safety', color: 0xf0c400, roughness: 0.48, metalness: 0.06 })
  const steel = kit.mat({ name: 'steel', color: 0xb4bec8, roughness: 0.38, metalness: 0.55 })
  const concrete = kit.mat({ name: 'pier', color: 0xc4c8c6, roughness: 0.94, metalness: 0 })
  const pipe = kit.mat({ name: 'pipe', color: 0x667484, roughness: 0.42, metalness: 0.4 })
  const valve = kit.mat({ name: 'valve', color: 0xc6453c, roughness: 0.48, metalness: 0.12 })
  const white = kit.mat({ name: 'band', color: 0xf5f7fb, roughness: 0.4, metalness: 0.08 })
  const seg = lowGpu ? 8 : 14
  const group = new THREE.Group()
  group.name = opts.name || 'tank-skid-blue'
  group.userData.assetType = 'tank-skid-blue'
  group.userData.lowGpu = lowGpu
  group.userData.size = { w: 8.2, h: 5.4, d: 4.2 }

  for (const [x, z] of [[-3.3, -1.4], [3.3, -1.4], [-3.3, 1.4], [3.3, 1.4]]) kit.box(0.55, 0.22, 0.55, x, 0, z, concrete)
  kit.box(7.3, 0.16, 0.14, 0, 0.22, -1.35, steel)
  kit.box(7.3, 0.16, 0.14, 0, 0.22, 1.35, steel)
  kit.box(0.14, 0.16, 2.7, -3.45, 0.22, 0, steel)
  kit.box(0.14, 0.16, 2.7, 3.45, 0.22, 0, steel)
  kit.box(7.1, 0.06, 2.85, 0, 0.4, 0, steel)

  const tanks = [
    { x: -2.35, z: -0.72, r: 0.74, h: 3.15 },
    { x: -2.35, z: 0.78, r: 0.62, h: 2.5 },
    { x: 0.2, z: 0.02, r: 0.58, h: 2.85 },
    { x: 2.3, z: 0, r: 0.46, h: 4.25 },
  ]
  const deck = 0.46
  for (const tank of tanks) {
    kit.cyl(tank.r, tank.r, tank.h, tank.x, deck + tank.h / 2, tank.z, blue, 0, 0, 0, seg)
    kit.add(new THREE.SphereGeometry(tank.r, seg, Math.max(6, seg - 2)), blue, tank.x, deck + tank.h, tank.z, 0, 0, 0, 1, 0.42, 1)
    kit.cyl(tank.r + 0.02, tank.r + 0.02, 0.08, tank.x, deck + tank.h * 0.62, tank.z, white, 0, 0, 0, seg)
    kit.cyl(0.06, 0.08, 0.2, tank.x, deck + tank.h + tank.r * 0.28, tank.z, steel)
    kit.cyl(0.08, 0.08, 0.16, tank.x + tank.r * 0.55, deck + 0.28, tank.z, pipe, 0, 0, Math.PI / 2, 6)
  }
  kit.tube([[-2.35, deck + 0.32, -0.72], [-2.35, deck + 0.32, 0.78], [0.2, deck + 0.32, 0.02], [2.3, deck + 0.32, 0]], 0.07, pipe, 7)
  for (const x of [-1.2, 1.15]) {
    kit.add(new THREE.TorusGeometry(0.12, 0.025, lowGpu ? 4 : 6, lowGpu ? 8 : 12), valve, x, deck + 0.55, 0, Math.PI / 2, 0, 0)
    kit.cyl(0.03, 0.03, 0.16, x, deck + 0.55, 0, steel)
  }
  kit.cyl(0.22, 0.22, 0.36, 1.15, deck + 0.2, -0.85, steel, 0, 0, Math.PI / 2, 8)
  kit.cyl(0.14, 0.14, 0.28, 1.45, deck + 0.2, -0.85, blue, 0, 0, Math.PI / 2, 8)

  const stepN = lowGpu ? 7 : 11
  const x0 = -3.55
  const x1 = -1.35
  const y0 = 0.2
  const y1 = 2.15
  for (let i = 0; i < stepN; i += 1) {
    const t = stepN === 1 ? 0 : i / (stepN - 1)
    kit.box(0.34, 0.07, 0.85, x0 + (x1 - x0) * t, y0 + (y1 - y0) * t, 1.55, yellow)
  }
  const railLen = Math.hypot(x1 - x0, y1 - y0)
  const railAng = Math.atan2(y1 - y0, x1 - x0)
  kit.boxC(railLen, 0.04, 0.04, (x0 + x1) / 2, (y0 + y1) / 2 + 0.72, 1.18, yellow, 0, 0, railAng)
  kit.boxC(railLen, 0.04, 0.04, (x0 + x1) / 2, (y0 + y1) / 2 + 0.72, 1.92, yellow, 0, 0, railAng)
  kit.box(2.6, 0.06, 0.95, -0.7, 2.2, 1.5, yellow)
  kit.box(2.6, 0.04, 0.04, -0.7, 2.95, 1.95, yellow)
  kit.box(2.6, 0.04, 0.04, -0.7, 2.95, 1.08, yellow)
  kit.box(0.04, 0.7, 0.04, -1.95, 2.26, 1.95, yellow)
  kit.box(0.04, 0.7, 0.04, 0.55, 2.26, 1.95, yellow)
  kit.box(0.04, 0.7, 0.04, -1.95, 2.26, 1.08, yellow)
  kit.box(0.04, 0.7, 0.04, 0.55, 2.26, 1.08, yellow)
  return finish(group, kit, opts)
}
