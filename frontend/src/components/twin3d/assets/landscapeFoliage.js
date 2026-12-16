// 山体常绿林与水岸芦苇。林木用树冠 + 树干两层 InstancedMesh，百棵级 2 个绘制批次。
// lowGpu 将实例数量减半，并降低单株分段。芦苇与水生灌木提供 userData.animate(t, dt) 微风摆动。
// 单位米，Y 轴向上。坐标只使用调用方给出的点，不请求外部资源。
import * as THREE from 'three'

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
  const colors = new Float32Array(count * 3).fill(1)
  let offset = 0
  for (const geo of list) {
    const position = geo.attributes.position
    const normal = geo.attributes.normal
    const n = position.count
    pos.set(position.array.subarray(0, n * 3), offset * 3)
    if (normal) nrm.set(normal.array.subarray(0, n * 3), offset * 3)
    if (geo.attributes.color) colors.set(geo.attributes.color.array.subarray(0, n * 3), offset * 3)
    offset += n
  }
  const geo = new THREE.BufferGeometry()
  geo.setAttribute('position', new THREE.BufferAttribute(pos, 3))
  geo.setAttribute('normal', new THREE.BufferAttribute(nrm, 3))
  geo.setAttribute('color', new THREE.BufferAttribute(colors, 3))
  geo.computeBoundingSphere()
  return geo
}

function makeMat(lowGpu, spec, asset) {
  const common = {
    name: spec.name || '',
    color: spec.color,
    emissive: spec.emissive ?? 0x000000,
    emissiveIntensity: spec.emissiveIntensity ?? 0,
    vertexColors: true,
  }
  const material = lowGpu
    ? new THREE.MeshLambertMaterial(common)
    : new THREE.MeshStandardMaterial({ ...common, roughness: spec.roughness ?? 0.86, metalness: 0 })
  material.userData.asset = asset
  return material
}

function place(group, opts) {
  const p = opts.position
  if (Array.isArray(p)) group.position.set(Number(p[0]) || 0, Number(p[1]) || 0, Number(p[2]) || 0)
  else if (p) group.position.set(Number(p.x) || 0, Number(p.y) || 0, Number(p.z) || 0)
  if (typeof opts.rotationY === 'number') group.rotation.y = opts.rotationY
  if (typeof opts.scale === 'number' && opts.scale > 0) group.scale.setScalar(opts.scale)
}

function normalizeSpots(spots) {
  if (!Array.isArray(spots)) return []
  const out = []
  for (const spot of spots) {
    if (!spot) continue
    let x
    let y
    let z
    if (Array.isArray(spot)) {
      x = Number(spot[0])
      if (spot.length > 2) {
        y = Number(spot[1])
        z = Number(spot[2])
      } else {
        y = 0
        z = Number(spot[1])
      }
    } else {
      x = Number(spot.x)
      y = Number(spot.y) || 0
      z = Number(spot.z)
    }
    if (!Number.isFinite(x) || !Number.isFinite(y) || !Number.isFinite(z)) continue
    out.push({ x, y, z, index: out.length })
  }
  return out
}

function thinForLowGpu(list, lowGpu, keepSingle = true) {
  if (!lowGpu || (keepSingle && list.length < 2)) return list
  const target = Math.floor(list.length / 2)
  const chosen = []
  // 覆盖首尾、稳定保留源实例的种类/色阶/尺度；切换质量不重新播种。
  for (let i = 0; i < target; i += 1) chosen.push(list[target === 1 ? 0 : Math.floor(i * (list.length - 1) / (target - 1))])
  return chosen
}

const SPECIES = [
  { xz: 1.85, y: 2.15, color: 0x1e6b34 },
  { xz: 1.15, y: 3.15, color: 0x1a5c49 },
  { xz: 2.05, y: 1.85, color: 0x3d7c30 },
  { xz: 1.45, y: 2.65, color: 0x245838 },
]

function shadeGeometry(geo, tint = 0xffffff) {
  const positions = geo.attributes.position
  const colors = new Float32Array(positions.count * 3)
  const base = new THREE.Color(tint)
  for (let i = 0; i < positions.count; i += 1) {
    const x = positions.getX(i)
    const y = positions.getY(i)
    const z = positions.getZ(i)
    const shade = 0.83 + 0.1 * Math.sin(x * 13.7 + y * 9.1 + z * 17.3) + Math.min(0.07, Math.max(0, y) * 0.018)
    colors[i * 3] = base.r * shade
    colors[i * 3 + 1] = base.g * shade
    colors[i * 3 + 2] = base.b * shade
  }
  geo.setAttribute('color', new THREE.BufferAttribute(colors, 3))
  return geo
}

function fitEnvelope(geo, envelope) {
  // 精修冠幅/叶片后仍使用旧资产的局部包络，避免侵入调用方预留的道路和岸线。
  geo.computeBoundingBox()
  const oldSize = geo.boundingBox.getSize(new THREE.Vector3())
  const newSize = envelope.getSize(new THREE.Vector3())
  const min = geo.boundingBox.min.clone()
  geo.translate(-min.x, -min.y, -min.z)
  geo.scale(newSize.x / oldSize.x, newSize.y / oldSize.y, newSize.z / oldSize.z)
  geo.translate(envelope.min.x, envelope.min.y, envelope.min.z)
  geo.computeBoundingBox()
  geo.computeBoundingSphere()
  return geo
}

function canopyGeometry(seg) {
  const parts = []
  // 三层不规则冠幅保持原来的半径、高度包络，低配仅保留主冠。
  const crowns = [[0, 2.15, 0, 1.15, 0.85, 1.15], [0, 3.15, 0, 0.9, 0.725, 0.9], [0, 4.05, 0, 0.5, 0.575, 0.5]]
  if (seg > 5) crowns.push([-0.64, 2.35, 0.13, 0.44, 0.58, 0.5], [0.58, 2.05, -0.2, 0.48, 0.52, 0.47], [0.24, 3.2, 0.4, 0.45, 0.5, 0.42])
  for (const [x, y, z, rx, ry, rz] of crowns) {
    const geo = new THREE.SphereGeometry(1, seg, seg > 5 ? 6 : 4)
    const positions = geo.attributes.position
    for (let i = 0; i < positions.count; i += 1) {
      const px = positions.getX(i)
      const py = positions.getY(i)
      const pz = positions.getZ(i)
      const ripple = 0.96 + 0.04 * Math.sin(px * 11 + py * 7 + pz * 13)
      positions.setXYZ(i, x + px * rx * ripple, y + py * ry, z + pz * rz * ripple)
    }
    geo.computeVertexNormals()
    parts.push(shadeGeometry(takeGeo(geo)))
  }
  const merged = mergeGeometries(parts)
  parts.forEach(part => part.dispose())
  const footprint = new THREE.ConeGeometry(1.15, 1.7, seg)
  footprint.computeBoundingBox()
  const envelope = footprint.boundingBox.clone()
  footprint.dispose()
  envelope.min.y = 1.3
  envelope.max.y = 4.625
  return fitEnvelope(merged, envelope)
}

function trunkGeometry(seg) {
  const geo = new THREE.CylinderGeometry(0.16, 0.22, 1.7, seg)
  geo.translate(0, 0.85, 0)
  const parts = [shadeGeometry(takeGeo(geo))]
  if (seg > 5) for (let i = 0; i < 3; i += 1) {
    const branch = new THREE.CylinderGeometry(0.035, 0.075, 1.05, 5)
    branch.rotateZ(0.5)
    branch.translate(-0.22, 1.5, 0)
    branch.rotateY(i * Math.PI * 2 / 3)
    parts.push(shadeGeometry(takeGeo(branch)))
  }
  const merged = mergeGeometries(parts)
  parts.forEach(part => part.dispose())
  return merged
}

function fillInstances(mesh, bases) {
  const dummy = new THREE.Object3D()
  const color = new THREE.Color()
  for (let i = 0; i < bases.length; i += 1) {
    const base = bases[i]
    dummy.position.set(base.x, base.y, base.z)
    dummy.rotation.set(base.rx || 0, base.ry || 0, base.rz || 0)
    dummy.scale.set(base.sx, base.sy, base.sz)
    dummy.updateMatrix()
    mesh.setMatrixAt(i, dummy.matrix)
    if (base.color != null) {
      color.setHex(base.color)
      mesh.setColorAt(i, color)
    }
  }
  mesh.instanceMatrix.needsUpdate = true
  if (mesh.instanceColor) mesh.instanceColor.needsUpdate = true
  mesh.computeBoundingSphere()
  return dummy
}

export function buildInstancedForest(spots, opts = {}) {
  const lowGpu = !!opts.lowGpu
  const seed = Number.isFinite(opts.seed) ? opts.seed : 1
  const chosen = thinForLowGpu(normalizeSpots(spots), lowGpu).slice(0, 5000)
  const group = new THREE.Group()
  group.name = opts.name || 'instanced-forest'
  group.userData.assetType = 'instanced-forest'
  group.userData.lowGpu = lowGpu
  group.userData.treeCount = chosen.length
  if (!chosen.length) {
    place(group, opts)
    return group
  }
  const seg = lowGpu ? 5 : 8
  const canopyGeo = canopyGeometry(seg)
  const trunkGeo = trunkGeometry(Math.max(5, seg - 1))
  const canopyMat = makeMat(lowGpu, { name: 'canopy', color: 0xffffff, roughness: 0.9 }, 'forest')
  const trunkMat = makeMat(lowGpu, { name: 'trunk', color: 0x6b4a32, roughness: 0.92 }, 'forest')
  const canopy = new THREE.InstancedMesh(canopyGeo, canopyMat, chosen.length)
  const trunk = new THREE.InstancedMesh(trunkGeo, trunkMat, chosen.length)
  canopy.name = 'canopy'
  trunk.name = 'trunk'
  canopy.castShadow = !lowGpu
  canopy.receiveShadow = !lowGpu
  trunk.castShadow = !lowGpu
  trunk.receiveShadow = !lowGpu
  const bases = chosen.map(spot => {
    const index = spot.index
    const species = SPECIES[index % SPECIES.length]
    const jitter = 0.86 + hash(seed + index * 1.7) * 0.28
    return {
      x: spot.x,
      y: spot.y,
      z: spot.z,
      ry: hash(seed + index * 3.1) * Math.PI * 2,
      sx: species.xz * jitter,
      sy: species.y * jitter,
      sz: species.xz * jitter,
      color: new THREE.Color(species.color).multiplyScalar(0.94 + hash(seed + index * 9.3) * 0.06).getHex(),
    }
  })
  fillInstances(canopy, bases)
  fillInstances(trunk, bases.map(base => ({ ...base, color: null })))
  group.add(trunk, canopy)
  group.userData.speciesCount = SPECIES.length
  place(group, opts)
  return group
}

function parseBounds(bounds) {
  if (!bounds) return { x0: -8, x1: 8, z0: -2.5, z1: 2.5, y: 0 }
  if (Array.isArray(bounds)) {
    if (bounds.length >= 4 && bounds.every(item => typeof item === 'number')) {
      return { x0: bounds[0], x1: bounds[0] + bounds[2], z0: bounds[1], z1: bounds[1] + bounds[3], y: 0 }
    }
    let x0 = Infinity
    let x1 = -Infinity
    let z0 = Infinity
    let z1 = -Infinity
    let y = 0
    for (const point of bounds) {
      if (!point) continue
      const x = Array.isArray(point) ? Number(point[0]) : Number(point.x)
      const z = Array.isArray(point) ? Number(point.length > 2 ? point[2] : point[1]) : Number(point.z)
      const py = Array.isArray(point) ? Number(point.length > 2 ? point[1] : 0) : Number(point.y) || 0
      if (!Number.isFinite(x) || !Number.isFinite(z)) continue
      x0 = Math.min(x0, x)
      x1 = Math.max(x1, x)
      z0 = Math.min(z0, z)
      z1 = Math.max(z1, z)
      y = py
    }
    if (!Number.isFinite(x0)) return { x0: -8, x1: 8, z0: -2.5, z1: 2.5, y: 0 }
    if (x1 - x0 < 0.2) x1 = x0 + 0.2
    if (z1 - z0 < 0.2) z1 = z0 + 0.2
    return { x0, x1, z0, z1, y }
  }
  if (typeof bounds.w === 'number') {
    const x = Number(bounds.x) || 0
    const z = Number(bounds.z) || 0
    return { x0: x, x1: x + bounds.w, z0: z, z1: z + (Number(bounds.d) || 0), y: Number(bounds.y) || 0 }
  }
  const x0 = Number(bounds.minX ?? bounds.x0 ?? -8)
  const x1 = Number(bounds.maxX ?? bounds.x1 ?? 8)
  const z0 = Number(bounds.minZ ?? bounds.z0 ?? -2.5)
  const z1 = Number(bounds.maxZ ?? bounds.z1 ?? 2.5)
  return { x0, x1, z0, z1, y: Number(bounds.y) || 0 }
}

function clumpGeometry(kind, seg) {
  const parts = []
  const envelope = new THREE.Box3()
  if (kind === 'reed') {
    const blades = seg > 5 ? 5 : 3
    for (let i = 0; i < blades; i += 1) {
      const geo = new THREE.BoxGeometry(0.065, 1.45, 0.018, 1, seg > 5 ? 4 : 2, 1)
      const positions = geo.attributes.position
      for (let v = 0; v < positions.count; v += 1) {
        const t = (positions.getY(v) + 0.725) / 1.45
        positions.setX(v, positions.getX(v) * (1 - t * 0.93) + Math.sin(t * Math.PI * 0.8) * 0.06)
      }
      geo.translate(0, 0.72, 0)
      const lean = new THREE.Matrix4().makeRotationZ((i - (blades - 1) / 2) * 0.14)
      lean.multiply(new THREE.Matrix4().makeRotationX((i - 2) * 0.07))
      const offset = new THREE.Vector3((i - (blades - 1) / 2) * 0.025, 0, (i % 2) * 0.02)
      envelope.union(new THREE.Box3(new THREE.Vector3(-0.0175, -0.005, -0.006), new THREE.Vector3(0.0175, 1.445, 0.006)).applyMatrix4(lean).translate(offset))
      geo.applyMatrix4(lean)
      geo.translate((i - (blades - 1) / 2) * 0.025, 0, (i % 2) * 0.02)
      geo.computeVertexNormals()
      parts.push(shadeGeometry(takeGeo(geo)))
      if (i % 2 === 0) {
        const head = new THREE.CylinderGeometry(0.025, 0.035, 0.16, seg > 5 ? 6 : 4)
        head.translate(0.045, 1.3, 0)
        head.applyMatrix4(lean)
        head.translate((i - (blades - 1) / 2) * 0.025, 0, (i % 2) * 0.02)
        parts.push(shadeGeometry(takeGeo(head), 0xb1a275))
      }
    }
  } else {
    const a = new THREE.SphereGeometry(0.34, seg, Math.max(4, seg - 2))
    a.translate(0, 0.3, 0)
    const b = new THREE.SphereGeometry(0.24, seg, Math.max(4, seg - 2))
    b.translate(0.22, 0.22, 0.06)
    const c = new THREE.ConeGeometry(0.2, 0.7, seg)
    c.translate(-0.12, 0.52, -0.04)
    for (const geo of [a, b, c]) { geo.computeBoundingBox(); envelope.union(geo.boundingBox) }
    parts.push(shadeGeometry(takeGeo(a)), shadeGeometry(takeGeo(b)), shadeGeometry(takeGeo(c)))
    if (seg > 5) for (const [x, y, z] of [[-0.12, 0.28, 0.12], [0.12, 0.48, -0.1]]) {
      const lobe = new THREE.SphereGeometry(0.21, seg, 5)
      lobe.scale(1, 0.85, 1)
      lobe.translate(x, y, z)
      parts.push(shadeGeometry(takeGeo(lobe)))
    }
  }
  const merged = mergeGeometries(parts)
  parts.forEach(part => part.dispose())
  return fitEnvelope(merged, envelope)
}

const REED_COLORS = [0x9aaf55, 0x7f9a3e, 0xc2b15a, 0x6f8f45]
const SHRUB_COLORS = [0x2f6a45, 0x24563c, 0x3d7a52]

function scatter(box, count, seed, kind) {
  const bases = []
  const colors = kind === 'reed' ? REED_COLORS : SHRUB_COLORS
  for (let i = 0; i < count; i += 1) {
    const u = hash(seed + i * 2.17)
    const v = hash(seed + i * 5.91 + 4)
    const tall = 0.75 + hash(seed + i * 1.3) * 0.7
    bases.push({
      x: box.x0 + u * (box.x1 - box.x0),
      y: box.y,
      z: box.z0 + v * (box.z1 - box.z0),
      ry: hash(seed + i * 8.2) * Math.PI * 2,
      sx: kind === 'reed' ? 0.75 + hash(seed + i) * 0.5 : 0.85 + hash(seed + i) * 0.8,
      sy: kind === 'reed' ? tall : 0.7 + hash(seed + i * 1.1) * 0.65,
      sz: kind === 'reed' ? 0.75 + hash(seed + i + 2) * 0.5 : 0.85 + hash(seed + i + 3) * 0.8,
      phase: hash(seed + i * 4.4) * Math.PI * 2,
      color: new THREE.Color(colors[i % colors.length]).multiplyScalar(0.94 + hash(seed + i * 6.7) * 0.06).getHex(),
    })
  }
  return bases
}

function sway(mesh, bases, dummy, time, freq, amp) {
  if (!mesh || !bases.length) return
  for (let i = 0; i < bases.length; i += 1) {
    const base = bases[i]
    const wave = Math.sin(time * freq + base.phase) * amp
    dummy.position.set(base.x, base.y, base.z)
    dummy.rotation.set(wave, base.ry, wave * 0.35)
    dummy.scale.set(base.sx, base.sy, base.sz)
    dummy.updateMatrix()
    mesh.setMatrixAt(i, dummy.matrix)
  }
  mesh.instanceMatrix.needsUpdate = true
}

export function buildWetlandReeds(bounds, opts = {}) {
  const lowGpu = !!opts.lowGpu
  const box = parseBounds(bounds)
  const wind = Number.isFinite(opts.wind) ? opts.wind : 1
  const seed = Number.isFinite(opts.seed) ? opts.seed : 3
  const safeCount = value => Number.isFinite(Number(value)) ? Math.max(0, Math.round(Number(value))) : 0
  const reedBases = thinForLowGpu(scatter(box, safeCount(opts.count ?? 72 * (opts.density ?? 1)), seed, 'reed'), lowGpu, false)
  const shrubBases = thinForLowGpu(scatter(box, safeCount(opts.shrubs ?? 18 * (opts.density ?? 1)), seed + 20, 'shrub'), lowGpu, false)
  const reedCount = reedBases.length
  const shrubCount = shrubBases.length
  const group = new THREE.Group()
  group.name = opts.name || 'wetland-reeds'
  group.userData.assetType = 'wetland-reeds'
  group.userData.lowGpu = lowGpu
  group.userData.reedCount = reedCount
  group.userData.shrubCount = shrubCount
  const seg = lowGpu ? 5 : 7
  let reeds = null
  let shrubs = null
  if (reedBases.length) {
    const geo = clumpGeometry('reed', seg)
    const mat = makeMat(lowGpu, { name: 'reed', color: 0xffffff, roughness: 0.9 }, 'reeds')
    reeds = new THREE.InstancedMesh(geo, mat, reedBases.length)
    reeds.instanceMatrix.setUsage(THREE.DynamicDrawUsage)
    reeds.name = 'reeds'
    reeds.castShadow = false
    reeds.frustumCulled = false
    fillInstances(reeds, reedBases)
    group.add(reeds)
  }
  if (shrubBases.length) {
    const geo = clumpGeometry('shrub', seg)
    const mat = makeMat(lowGpu, { name: 'shrub', color: 0xffffff, roughness: 0.88 }, 'reeds')
    shrubs = new THREE.InstancedMesh(geo, mat, shrubBases.length)
    shrubs.instanceMatrix.setUsage(THREE.DynamicDrawUsage)
    shrubs.name = 'shrubs'
    shrubs.castShadow = false
    shrubs.frustumCulled = false
    fillInstances(shrubs, shrubBases)
    group.add(shrubs)
  }
  const dummy = new THREE.Object3D()
  group.userData.animate = (t = 0, dt = 0) => {
    if (group.userData.disposed) return
    const time = Number.isFinite(t) ? t : 0
    void dt
    const gust = Math.max(0, wind)
    sway(reeds, reedBases, dummy, time, 1.7, 0.11 * gust)
    sway(shrubs, shrubBases, dummy, time, 0.85, 0.035 * gust)
  }
  place(group, opts)
  return group
}
