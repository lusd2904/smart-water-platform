import * as THREE from 'three'
import { P, C } from '../../../wwtp/twin3d/core/palette.js'
import { textTexture } from '../../../wwtp/twin3d/core/builder.js'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'

export const meta = {
  type: 'hyd_terrain_lake', name: 'DEM 峡谷与动态库区',
  size: { w: 130, d: 90, h: 22 }, refs: ['hyd_dam_spillway', 'hyd_gate_discharge'],
}

const clamp = (v, a, b) => Math.max(a, Math.min(b, v))
const finite = v => v !== null && v !== '' && Number.isFinite(Number(v))
const yieldLowGpuSlice = () => new Promise(resolve => window.setTimeout(resolve, 0))
const FEATURES = [
  { key: 'dead', name: '死水位', y: 5, color: P.midGray },
  { key: 'floodLimit', name: '汛限水位', y: 9, color: P.yellow },
  { key: 'normal', name: '正常蓄水位', y: 12, color: P.effluent },
  { key: 'floodHigh', name: '防洪高水位', y: 14, color: P.orange },
  { key: 'designFlood', name: '设计/校核洪水位', y: 15.5, color: P.red },
]

// Metres in a synthetic DEM: a broad upstream basin contracts into a narrow downstream gorge.
export function demHeight(x, z) {
  const bend = x < -8 ? Math.sin((x + 8) * 0.055) * 2.3 : 0
  const lateral = Math.abs(z - bend)
  const halfBed = x < 0 ? 6 + 10 * (1 - Math.exp(x / 25)) : 4 + 2 * Math.exp(-x / 22)
  const bank = Math.max(0, lateral - halfBed)
  const slope = bank * 0.55 + Math.pow(bank, 1.23) * 0.12
  const relief = (Math.sin(x * 0.14 + z * 0.19) * 1.1 + Math.sin(x * 0.29 - z * 0.08) * 0.55) * Math.min(1, bank / 7)
  const bed = 0.2 + 0.15 * Math.sin(x * 0.13) + 0.18 * Math.cos(z * 0.3)
  // A tributary cuts into the northern bank; islands are part of the DEM so
  // the existing shoreline shader and geometry clipping cover them at every level.
  const tributary = x < -18 && z > 9 ? Math.exp(-Math.pow((x + 43 - (z - 14) * .34) / 3.8, 2)) * clamp((z - 9) / 9, 0, 1) : 0
  const islands = 13.2 * Math.exp(-Math.pow((x + 47) / 3.6, 2) - Math.pow((z + 3) / 2.7, 2)) + 11.8 * Math.exp(-Math.pow((x + 30) / 2.8, 2) - Math.pow((z - 5) / 2, 2))
  return clamp(bed + slope * (1 - tributary * .78) + relief + islands, 0, 22)
}

function terrainGeometry(segmentsX = 192, segmentsZ = 132) {
  const geo = new THREE.PlaneGeometry(130, 90, segmentsX, segmentsZ)
  geo.rotateX(-Math.PI / 2)
  const pos = geo.attributes.position, colors = new Float32Array(pos.count * 3)
  const rock = new THREE.Color(P.brick).lerp(new THREE.Color(P.concreteDark), 0.32)
  const grass = new THREE.Color(P.grass), ridge = new THREE.Color(P.green).lerp(new THREE.Color(0x27533b), 0.18), shore = new THREE.Color(0x8c795c), c = new THREE.Color()
  for (let i = 0; i < pos.count; i++) {
    const x = pos.getX(i), z = pos.getZ(i), h = demHeight(x, z)
    const dx = (demHeight(x + 0.35, z) - demHeight(x - 0.35, z)) / 0.7
    const dz = (demHeight(x, z + 0.35) - demHeight(x, z - 0.35)) / 0.7
    pos.setY(i, h)
    const grade = Math.hypot(dx, dz)
    c.copy(rock).lerp(grass, clamp((h - 1.2) / 5.8, 0, 1)).lerp(ridge, clamp((h - 8) / 9, 0, 1))
    c.lerp(rock, clamp((grade - 0.72) * 0.62, 0, 0.72))
    // Contour strata and exposed gravel retain continuous surface geometry.
    const band = .5 + .5 * Math.sin(h * Math.PI * 1.1 + Math.sin(x * .2 + z * .15) * .24)
    c.multiplyScalar(.91 + band * .15)
    if (h > 4.7 && h < 12.6) c.lerp(shore, .2 + .24 * (1 - Math.abs(h - 8.6) / 4))
    if (h < 2.4) c.lerp(shore, 0.34)
    c.toArray(colors, i * 3)
  }
  geo.setAttribute('color', new THREE.BufferAttribute(colors, 3))
  geo.computeVertexNormals()
  return geo
}

async function terrainGeometrySliced(onBuildSlice, segmentsX = 128, segmentsZ = 88) {
  const geo = new THREE.PlaneGeometry(130, 90, segmentsX, segmentsZ)
  geo.rotateX(-Math.PI / 2)
  const pos = geo.attributes.position, colors = new Float32Array(pos.count * 3)
  const rock = new THREE.Color(P.brick).lerp(new THREE.Color(P.concreteDark), 0.32)
  const grass = new THREE.Color(P.grass), ridge = new THREE.Color(P.green).lerp(new THREE.Color(0x27533b), 0.18), shore = new THREE.Color(0x8c795c), c = new THREE.Color()
  const columns = segmentsX + 1, rowsPerSlice = 4
  let sliceStarted = performance.now()
  for (let row = 0; row <= segmentsZ; row++) {
    const end = (row + 1) * columns
    for (let i = row * columns; i < end; i++) {
      const x = pos.getX(i), z = pos.getZ(i), h = demHeight(x, z)
      const dx = (demHeight(x + 0.35, z) - demHeight(x - 0.35, z)) / 0.7
      const dz = (demHeight(x, z + 0.35) - demHeight(x, z - 0.35)) / 0.7
      pos.setY(i, h)
      const grade = Math.hypot(dx, dz)
      c.copy(rock).lerp(grass, clamp((h - 1.2) / 5.8, 0, 1)).lerp(ridge, clamp((h - 8) / 9, 0, 1))
      c.lerp(rock, clamp((grade - 0.72) * 0.62, 0, 0.72))
      // Contour strata and exposed gravel retain continuous surface geometry.
      const band = .5 + .5 * Math.sin(h * Math.PI * 1.1 + Math.sin(x * .2 + z * .15) * .24)
      c.multiplyScalar(.91 + band * .15)
      if (h > 4.7 && h < 12.6) c.lerp(shore, .2 + .24 * (1 - Math.abs(h - 8.6) / 4))
      if (h < 2.4) c.lerp(shore, 0.34)
      c.toArray(colors, i * 3)
    }
    if (row % rowsPerSlice === rowsPerSlice - 1) await yieldLowGpuSlice()
    if (row % rowsPerSlice === rowsPerSlice - 1) { onBuildSlice?.(performance.now() - sliceStarted); sliceStarted = performance.now() }
  }
  geo.setAttribute('color', new THREE.BufferAttribute(colors, 3))
  geo.computeVertexNormals()
  return geo
}

function waterSurface(x0, x1, level, color, segments = 96) {
  const geo = new THREE.PlaneGeometry(x1 - x0, 90, segments, segments)
  geo.rotateX(-Math.PI / 2); geo.translate((x0 + x1) / 2, 0, 0)
  const pos = geo.attributes.position, beds = new Float32Array(pos.count)
  for (let i = 0; i < pos.count; i++) {
    const bed = demHeight(pos.getX(i), pos.getZ(i)); beds[i] = bed
    // Geometry clipping also survives the low-GPU Lambert material conversion.
    if (bed > level - 0.12) pos.setY(i, Math.max(-4.3 - level, -Math.max(0.5, bed - level + 1.5)))
  }
  geo.computeVertexNormals()
  geo.setAttribute('bedHeight', new THREE.BufferAttribute(beds, 1))
  const uniforms = { waterTime: { value: 0 }, waterLevel: { value: level } }
  const mat = new THREE.MeshStandardMaterial({
    color, roughness: 0.17, metalness: 0.25, transparent: true, opacity: 0.76,
    emissive: P.clarified, emissiveIntensity: 0.08, depthWrite: false,
  })
  mat.onBeforeCompile = shader => {
    Object.assign(shader.uniforms, uniforms)
    shader.vertexShader = shader.vertexShader.replace('#include <common>', '#include <common>\nattribute float bedHeight; varying float vBed; uniform float waterTime;')
      .replace('#include <beginnormal_vertex>', '#include <beginnormal_vertex>\nobjectNormal = normalize(vec3(-0.027*cos(position.x*0.36+waterTime*1.8),1.0,0.021*sin(position.z*0.44-waterTime*1.3)));')
      .replace('#include <begin_vertex>', '#include <begin_vertex>\nvBed=bedHeight; transformed.y += 0.075*sin(position.x*0.36+waterTime*1.8)+0.048*cos(position.z*0.44-waterTime*1.3);')
    shader.fragmentShader = shader.fragmentShader.replace('#include <common>', '#include <common>\nvarying float vBed; uniform float waterLevel;')
      .replace('#include <clipping_planes_fragment>', '#include <clipping_planes_fragment>\nif(vBed > waterLevel-0.08) discard;')
  }
  mat.customProgramCacheKey = () => 'hyd-dem-water-v1'
  const mesh = new THREE.Mesh(geo, mat)
  mesh.position.y = level; mesh.userData.noPick = true; mesh.renderOrder = 2
  // Wave displacement is bounded; expand the static culling volume accordingly.
  geo.computeBoundingBox(); geo.boundingBox.expandByScalar(0.15); geo.computeBoundingSphere(); geo.boundingSphere.radius += 0.15
  return { mesh, uniforms }
}

async function waterSurfaceSliced(x0, x1, level, color, onBuildSlice, segments = 64) {
  const geo = new THREE.PlaneGeometry(x1 - x0, 90, segments, segments)
  geo.rotateX(-Math.PI / 2); geo.translate((x0 + x1) / 2, 0, 0)
  const pos = geo.attributes.position, beds = new Float32Array(pos.count), columns = segments + 1
  let sliceStarted = performance.now()
  for (let row = 0; row <= segments; row++) {
    for (let i = row * columns; i < (row + 1) * columns; i++) {
      const bed = demHeight(pos.getX(i), pos.getZ(i)); beds[i] = bed
      if (bed > level - 0.12) pos.setY(i, Math.max(-4.3 - level, -Math.max(0.5, bed - level + 1.5)))
    }
    if (row % 6 === 5) await yieldLowGpuSlice()
    if (row % 6 === 5) { onBuildSlice?.(performance.now() - sliceStarted); sliceStarted = performance.now() }
  }
  geo.computeVertexNormals()
  geo.setAttribute('bedHeight', new THREE.BufferAttribute(beds, 1))
  const uniforms = { waterTime: { value: 0 }, waterLevel: { value: level } }
  const mat = new THREE.MeshStandardMaterial({
    color, roughness: 0.17, metalness: 0.25, transparent: true, opacity: 0.76,
    emissive: P.clarified, emissiveIntensity: 0.08, depthWrite: false,
  })
  mat.onBeforeCompile = shader => {
    Object.assign(shader.uniforms, uniforms)
    shader.vertexShader = shader.vertexShader.replace('#include <common>', '#include <common>\nattribute float bedHeight; varying float vBed; uniform float waterTime;')
      .replace('#include <beginnormal_vertex>', '#include <beginnormal_vertex>\nobjectNormal = normalize(vec3(-0.027*cos(position.x*0.36+waterTime*1.8),1.0,0.021*sin(position.z*0.44-waterTime*1.3)));')
      .replace('#include <begin_vertex>', '#include <begin_vertex>\nvBed=bedHeight; transformed.y += 0.075*sin(position.x*0.36+waterTime*1.8)+0.048*cos(position.z*0.44-waterTime*1.3);')
    shader.fragmentShader = shader.fragmentShader.replace('#include <common>', '#include <common>\nvarying float vBed; uniform float waterLevel;')
      .replace('#include <clipping_planes_fragment>', '#include <clipping_planes_fragment>\nif(vBed > waterLevel-0.08) discard;')
  }
  mat.customProgramCacheKey = () => 'hyd-dem-water-v1'
  const mesh = new THREE.Mesh(geo, mat)
  mesh.position.y = level; mesh.userData.noPick = true; mesh.renderOrder = 2
  geo.computeBoundingBox(); geo.boundingBox.expandByScalar(0.15); geo.computeBoundingSphere(); geo.boundingSphere.radius += 0.15
  return { mesh, uniforms }
}

function shoreZ(x, height, side) {
  // Bracket the outer bank inward, keeping interior island crossings separate.
  let hi = 45
  if (demHeight(x, side * hi) < height) return null
  let lo = hi - .75
  while (lo > 0 && demHeight(x, side * lo) >= height) { hi = lo; lo = Math.max(0, lo - .75) }
  for (let i = 0; i < 18; i++) {
    const m = (lo + hi) / 2
    if (demHeight(x, side * m) < height) lo = m
    else hi = m
  }
  return side * (lo + hi) / 2
}

function laserGeometry(height) {
  const positions = new Float32Array(234 * 3)
  // Trace the sloping upstream face, then both actual DEM shoreline contours.
  const faceX = -3.6 - (16 - height) * 2.2 / 16 - 0.08
  positions.set([faceX, height, -27.5, faceX, height, 27.5], 0)
  let offset = 6
  for (const side of [-1, 1]) for (let x = -64; x < -6; x += 1) {
    const a = shoreZ(x, height, side), b = shoreZ(x + 1, height, side)
    if (a !== null && b !== null) positions.set([x, height + 0.08, a, x + 1, height + 0.08, b], offset)
    else positions.set([x, height + 0.08, 0, x, height + 0.08, 0], offset)
    offset += 6
  }
  return new THREE.BufferGeometry().setAttribute('position', new THREE.BufferAttribute(positions, 3))
}

function featureLabelAtlas() {
  const canvas = document.createElement('canvas'); canvas.width = 2560; canvas.height = 128
  const context = canvas.getContext('2d'); context.fillStyle = C.labelBg; context.fillRect(0, 0, canvas.width, canvas.height)
  context.font = 'bold 46px sans-serif'; context.fillStyle = C.labelText; context.textAlign = 'center'; context.textBaseline = 'middle'
  FEATURES.forEach((feature, i) => context.fillText(feature.name, i * 512 + 256, 64))
  const texture = new THREE.CanvasTexture(canvas); texture.colorSpace = THREE.SRGBColorSpace; texture.anisotropy = 4
  return texture
}

function geologyBase(terrainGeo) {
  const group = new THREE.Group(); group.name = '封闭岩质地质切面底座'
  const position = terrainGeo.attributes.position, perimeter = []
  for (let i = 0; i < position.count; i++) {
    const x = position.getX(i), z = position.getZ(i)
    if (Math.abs(x) > 64.99 || Math.abs(z) > 44.99) perimeter.push([x, position.getY(i), z])
  }
  perimeter.sort((a, b) => Math.atan2(a[2], a[0]) - Math.atan2(b[2], b[0]))
  const vertices = [], colors = [], indices = [], strata = [0x59615b, 0x454c50, 0x303b46, 0x252f3a]
  perimeter.forEach(([x, y, z], i) => {
    for (let layer = 0; layer < 4; layer++) {
      vertices.push(x, layer === 0 ? y : [-0.4, -2.3, -4.5][layer - 1], z)
      const color = new THREE.Color(strata[layer]); color.toArray(colors, colors.length)
    }
    const next = (i + 1) % perimeter.length
    for (let layer = 0; layer < 3; layer++) {
      const a = i * 4 + layer, b = next * 4 + layer
      indices.push(a, b, a + 1, b, b + 1, a + 1)
    }
  })
  const geometry = new THREE.BufferGeometry()
  geometry.setAttribute('position', new THREE.Float32BufferAttribute(vertices, 3))
  geometry.setAttribute('color', new THREE.Float32BufferAttribute(colors, 3))
  geometry.setIndex(indices); geometry.computeVertexNormals()
  const sides = new THREE.Mesh(geometry, new THREE.MeshStandardMaterial({ vertexColors: true, roughness: 0.98, side: THREE.DoubleSide }))
  sides.name = '四边 DEM 贴合地质裙边'; sides.receiveShadow = true
  const bottom = new THREE.Mesh(new THREE.BoxGeometry(130, 0.12, 90), new THREE.MeshStandardMaterial({ color: 0x252f3a, roughness: 1 }))
  bottom.position.y = -4.44; bottom.name = '岩质底板 -4.5m'
  group.add(sides, bottom); return group
}

function setWaterLevel(surface, level) {
  if (surface.mesh.position.y === level) return
  const geometry = surface.mesh.geometry, position = geometry.attributes.position, beds = geometry.attributes.bedHeight
  for (let i = 0; i < position.count; i++) {
    const bed = beds.getX(i)
    position.setY(i, bed > level - 0.12 ? Math.max(-4.3 - level, -Math.max(0.5, bed - level + 1.5)) : 0)
  }
  position.needsUpdate = true; geometry.computeVertexNormals()
  geometry.computeBoundingBox(); geometry.boundingBox.expandByScalar(0.15)
  geometry.computeBoundingSphere(); geometry.boundingSphere.radius += 0.15
  surface.mesh.position.y = surface.uniforms.waterLevel.value = level
}

const terrainHash = (n, salt) => { const value = Math.sin(n * 127.1 + salt * 311.7) * 43758.5453; return value - Math.floor(value) }

function reservoirLandscape(group, lowGpu) {
  const detail = new THREE.Group(); detail.name = '库岸消落带、盘山上坝公路与支流生态岛'; group.add(detail)
  const roadVertices = [], roadIndices = [], rails = [], roadSegments = lowGpu ? 60 : 120
  for (const side of [-1, 1]) {
    let previous = null
    for (let i = 0; i <= roadSegments; i++) {
      const t = i / roadSegments, x = -63 + t * 57, z = clamp(shoreZ(x, 14.4 + Math.sin(t * Math.PI * 2) * 1.2, side) ?? side * 42, -42, 42)
      const offset = roadVertices.length / 3
      for (const edge of [-.8, .8]) roadVertices.push(x, demHeight(x, z + edge) + .16, z + edge)
      if (i) roadIndices.push(offset - 2, offset, offset - 1, offset, offset + 1, offset - 1)
      if (previous && i % 2 === 0) {
        const px = previous[0], pz = previous[1], dx = x - px, dz = z - pz, length = Math.hypot(dx, dz)
        for (const edge of [-1, 1]) rails.push({ x: (x + px) / 2, z: (z + pz) / 2 + edge, y: (demHeight(px, pz + edge) + demHeight(x, z + edge)) / 2 + .8, length, angle: -Math.atan2(dz, dx), slope: Math.atan2(demHeight(x, z + edge) - demHeight(px, pz + edge), length) })
      }
      if (i % 2 === 0) previous = [x, z]
    }
  }
  const roadGeo = new THREE.BufferGeometry(); roadGeo.setAttribute('position', new THREE.Float32BufferAttribute(roadVertices, 3)); roadGeo.setIndex(roadIndices); roadGeo.computeVertexNormals()
  const road = new THREE.Mesh(roadGeo, new THREE.MeshStandardMaterial({ color: 0x68706b, roughness: .97, side: THREE.DoubleSide })); road.name = '贴合 DEM 库周盘山上坝公路'; road.receiveShadow = true; detail.add(road)
  const dummy = new THREE.Object3D(), color = new THREE.Color()
  const guard = new THREE.InstancedMesh(new THREE.BoxGeometry(1, 1, 1), new THREE.MeshStandardMaterial({ color: 0xc3cbc1, roughness: .78 }), rails.length * 2)
  guard.name = '上坝公路连续护栏与立柱'
  rails.forEach((r, i) => {
    dummy.position.set(r.x, r.y, r.z); dummy.rotation.set(0, r.angle, r.slope); dummy.scale.set(r.length + .07, .16, .08); dummy.updateMatrix(); guard.setMatrixAt(i * 2, dummy.matrix)
    dummy.position.set(r.x, demHeight(r.x, r.z) + .43, r.z); dummy.rotation.set(0, 0, 0); dummy.scale.set(.1, .72, .1); dummy.updateMatrix(); guard.setMatrixAt(i * 2 + 1, dummy.matrix)
  })
  guard.instanceMatrix.needsUpdate = true; guard.computeBoundingSphere(); detail.add(guard)
  const gravelCount = lowGpu ? 140 : 560
  const gravel = new THREE.InstancedMesh(new THREE.IcosahedronGeometry(1, 0), new THREE.MeshStandardMaterial({ color: 0xffffff, roughness: 1 }), gravelCount)
  gravel.name = '沿岸碎石消落带与块石护岸'; gravel.userData.noPick = true
  for (let i = 0; i < gravelCount; i++) {
    const x = -63 + terrainHash(i, 11) * 56, side = i % 2 ? 1 : -1, h = 5.2 + terrainHash(i, 12) * 8.2, z = shoreZ(x, h, side) ?? side * 43
    const size = .13 + terrainHash(i, 13) * .25
    dummy.position.set(x, demHeight(x, z) + size * .15, z); dummy.rotation.set(terrainHash(i, 14), terrainHash(i, 15) * 6.28, 0); dummy.scale.set(size * 1.6, size * .65, size); dummy.updateMatrix(); gravel.setMatrixAt(i, dummy.matrix)
    gravel.setColorAt(i, color.setHex(i % 3 ? 0x9b947f : 0x6d7f79).multiplyScalar(.82 + terrainHash(i, 16) * .32))
  }
  gravel.instanceMatrix.needsUpdate = true; gravel.instanceColor.needsUpdate = true; gravel.computeBoundingSphere(); detail.add(gravel)
  // Small groves sit on DEM island summits; the normal water clip can inundate them.
  const grove = new THREE.InstancedMesh(new THREE.ConeGeometry(.38, 1.5, lowGpu ? 5 : 7).translate(0, .75, 0), new THREE.MeshStandardMaterial({ color: 0x54754c, roughness: 1 }), lowGpu ? 6 : 14)
  grove.name = '支流汇口微缩生态孤岛植被'
  for (let i = 0; i < grove.count; i++) {
    const island = i % 2, x = (island ? -30 : -47) + Math.cos(i * 2.4) * .75, z = (island ? 5 : -3) + Math.sin(i * 2.4) * .5
    dummy.position.set(x, demHeight(x, z) - .03, z); dummy.rotation.set(0, i, 0); dummy.scale.setScalar(.7 + terrainHash(i, 20) * .4); dummy.updateMatrix(); grove.setMatrixAt(i, dummy.matrix)
  }
  grove.instanceMatrix.needsUpdate = true; grove.computeBoundingSphere(); detail.add(grove)
  const buoy = new THREE.Group(); buoy.name = '进库水文浮标站'; buoy.position.set(-57, 9, 3); detail.add(buoy)
  const add = (geometry, hex, x, y, z) => { const mesh = new THREE.Mesh(geometry, new THREE.MeshStandardMaterial({ color: hex, roughness: .65 })); mesh.position.set(x, y, z); buoy.add(mesh); return mesh }
  add(new THREE.CylinderGeometry(.85, .7, .3, lowGpu ? 8 : 16), 0xe9b84b, 0, .05, 0)
  add(new THREE.CylinderGeometry(.05, .07, 2.9, 6), 0xc3d1c9, 0, 1.55, 0)
  add(new THREE.BoxGeometry(.52, .6, .32), 0xe4e8d8, 0, 1.3, 0)
  const solar = add(new THREE.BoxGeometry(1.15, .06, .7), 0x245d86, 0, 2.2, 0); solar.rotation.z = .24
  add(new THREE.SphereGeometry(.12, 6, 4), 0xd2523b, 0, 3.1, 0)
  return buoy
}

function assembleModel(opts, terrainGeo, lake, river) {
  const g = new THREE.Group()
  g.name = opts.id || meta.type
  g.userData.introId = 'reservoir'
  const terrain = new THREE.Mesh(terrainGeo, new THREE.MeshStandardMaterial({ vertexColors: true, roughness: 0.97 }))
  terrain.name = '程序化 DEM 峡谷'; terrain.receiveShadow = true; g.add(terrain)
  g.add(geologyBase(terrainGeo))
  const buoy = reservoirLandscape(g, !!opts.lowGpu)
  const treeParts = [
    new THREE.CylinderGeometry(0.11, 0.17, 1.35, 5).translate(0, 0.675, 0),
    new THREE.ConeGeometry(0.67, 1.7, 6).translate(0, 1.6, 0),
    new THREE.ConeGeometry(0.48, 1.35, 6).translate(0, 2.25, 0),
  ]
  const treeGeometry = mergeGeometries(treeParts, false)
  treeParts.forEach(part => part.dispose())
  const treeMaterial = new THREE.MeshStandardMaterial({ color: 0xffffff, roughness: 0.9, vertexColors: false })
  const treeCount = opts.lowGpu ? 220 : 980
  const trees = new THREE.InstancedMesh(treeGeometry, treeMaterial, treeCount)
  trees.name = '两岸常绿针阔混交林'; trees.castShadow = !opts.lowGpu; trees.receiveShadow = false; trees.userData.noPick = true
  const treeColors = [0x376b43, 0x477b49, 0x2f6041, 0x58824d, 0x3b714d].map(color => new THREE.Color(color))
  const dummy = new THREE.Object3D(), treeColor = new THREE.Color()
  const hash = terrainHash
  for (let i = 0; i < treeCount; i++) {
    const x = -62 + hash(i, 1) * 124, side = i % 2 ? 1 : -1
    const shore = shoreZ(x, 18.5, side)
    const inner = Math.min(42.8, Math.abs(shore ?? 42) + .4)
    const z = side * (inner + hash(i, 2) * (43.8 - inner))
    const h = demHeight(x, z)
    dummy.position.set(x, h - 0.05, z)
    const scale = 0.68 + hash(i, 3) * 0.82
    dummy.scale.set(scale * (0.82 + hash(i, 4) * 0.3), scale, scale * (0.82 + hash(i, 5) * 0.3))
    dummy.rotation.y = hash(i, 6) * Math.PI * 2; dummy.updateMatrix()
    trees.setMatrixAt(i, dummy.matrix)
    trees.setColorAt(i, treeColor.copy(treeColors[Math.floor(hash(i, 7) * treeColors.length)]).multiplyScalar(0.84 + hash(i, 8) * 0.3))
  }
  trees.instanceMatrix.needsUpdate = true; if (trees.instanceColor) trees.instanceColor.needsUpdate = true
  trees.computeBoundingSphere(); g.add(trees)
  lake.mesh.name = '上游动态库面'; river.mesh.name = '下游河槽水面'; g.add(lake.mesh, river.mesh)
  const atlas = opts.lowGpu ? featureLabelAtlas() : null
  const markers = FEATURES.map((feature, index) => {
    const material = new THREE.LineBasicMaterial({ color: feature.color, transparent: true, opacity: 0.8, depthWrite: false, toneMapped: false })
    const line = new THREE.LineSegments(laserGeometry(feature.y), material)
    line.name = feature.name; line.userData.noPick = true; line.renderOrder = 3; g.add(line)
    const map = atlas || textTexture(feature.name, { color: C.labelText, bg: C.labelBg, font: 'bold 46px sans-serif' })
    const label = opts.lowGpu
      ? new THREE.Mesh(new THREE.PlaneGeometry(1, 1), new THREE.MeshLambertMaterial({ map, transparent: true, depthWrite: false, toneMapped: false, side: THREE.DoubleSide }))
      : new THREE.Sprite(new THREE.SpriteMaterial({ map, depthWrite: false, toneMapped: false }))
    if (atlas) {
      const uv = label.geometry.attributes.uv, u0 = index / FEATURES.length, span = 1 / FEATURES.length
      for (let vertex = 0; vertex < uv.count; vertex++) uv.setX(vertex, u0 + (vertex % 2) * span)
      uv.needsUpdate = true
    }
    label.position.set(-6.5, feature.y + 0.3, -29.5); label.scale.set(6, 1.2, 1); label.userData.noPick = true; label.userData.noClip = true
    if (opts.lowGpu) label.onBeforeRender = function (_renderer, _scene, camera) { this.quaternion.copy(camera.quaternion) }
    g.add(label)
    return { ...feature, line, label, warning: false }
  })
  const state = { level: 9, levels: {}, outflow: 0, showLevels: opts.showLevels ?? true }
  const markerMaterial = marker => marker.line.userData.__lowGpuSourceMaterials?.[0] || marker.line.material
  function updateState(patch = {}) {
    if (!patch || typeof patch !== 'object') return
    if (finite(patch.level)) state.level = clamp(Number(patch.level), 0.4, 18)
    if (finite(patch.levelNorm)) state.level = 5 + clamp(Number(patch.levelNorm), 0, 1) * 11
    if (patch.levels && typeof patch.levels === 'object') {
      state.levels = { ...state.levels, ...patch.levels }
      // Also accept an explicit current elevation carried alongside the feature elevations.
      if (!finite(patch.level) && !finite(patch.levelNorm) && finite(patch.levels.current)) state.level = clamp(Number(patch.levels.current), 0.4, 18)
      markers.forEach((marker, i) => {
        const value = Array.isArray(patch.levels) ? patch.levels[i] : patch.levels[marker.key]
        if (!finite(value)) return
        marker.y = clamp(Number(value), 0.4, 18)
        const sourceGeometry = marker.line.userData.__lowGpuSourceGeometry || marker.line.geometry
        const nextGeometry = laserGeometry(marker.y), position = sourceGeometry.attributes.position
        position.array.set(nextGeometry.attributes.position.array); position.needsUpdate = true
        nextGeometry.dispose()
        marker.label.position.y = marker.y + 0.3
      })
    }
    if (finite(patch.outflow)) state.outflow = Math.max(0, Number(patch.outflow))
    if (patch.showLevels !== undefined) state.showLevels = patch.showLevels
    const opening = Array.isArray(patch.openings) ? patch.openings.reduce((sum, v) => sum + (finite(v) ? clamp(Number(v), 0, 1) : 0), 0) / 3 : null
    if (opening !== null && patch.outflow === undefined) state.outflow = opening * 1800
    setWaterLevel(lake, state.level)
    setWaterLevel(river, 0.9 + clamp(state.outflow / 1800, 0, 1) * 2.1)
    const limit = markers.find(m => m.key === 'floodLimit').y, high = markers.find(m => m.key === 'floodHigh').y
    markers.forEach(marker => {
      const visible = Array.isArray(state.showLevels) ? state.showLevels.includes(marker.key) : typeof state.showLevels === 'object' && state.showLevels !== null ? state.showLevels[marker.key] !== false : !!state.showLevels
      marker.line.visible = marker.label.visible = visible
      marker.warning = marker.key === 'floodLimit' && state.level > limit || marker.key === 'floodHigh' && state.level > high
      const material = markerMaterial(marker)
      material.color.setHex(marker.warning ? (state.level > high ? P.red : P.yellow) : marker.color)
      material.opacity = marker.warning ? 1 : 0.8
    })
    buoy.position.y = state.level
    g.userData.level = state.level
  }
  function animate(t = 0, dt = 0, patch) {
    if (patch && typeof patch === 'object') updateState(patch)
    const time = finite(t) ? Number(t) : 0
    buoy.rotation.z = Math.sin(time * .8) * .025
    buoy.rotation.x = Math.cos(time * .65) * .018
    lake.uniforms.waterTime.value = time; river.uniforms.waterTime.value = time * 1.65
    markers.forEach(marker => {
      if (marker.warning) {
        const warningColor = marker.key === 'floodHigh' ? P.orange : P.red
        const glow = 1.2 + 1.1 * Math.abs(Math.sin(time * 4))
        markerMaterial(marker).color.setHex(warningColor).multiplyScalar(glow)
      }
    })
  }
  g.userData.size = { ...meta.size }
  g.userData.labelAnchor = new THREE.Vector3(-27, 20, 0)
  g.userData.equip = []
  g.userData.featureLevels = markers.map(m => ({ key: m.key, name: m.name, object: m.line }))
  g.userData.animate = animate; g.userData.updateState = updateState
  updateState(opts.state || {})
  return g
}

export async function build(opts = {}) {
  if (!opts.lowGpu) return assembleModel(opts, terrainGeometry(), waterSurface(-65, -3.68, 9, P.effluent), waterSurface(20, 65, 0.9, P.clarified))
  const terrain = await terrainGeometrySliced(opts.onBuildSlice, 128, 88)
  const lake = await waterSurfaceSliced(-65, -3.68, 9, P.effluent, opts.onBuildSlice, 64)
  const river = await waterSurfaceSliced(20, 65, 0.9, P.clarified, opts.onBuildSlice, 64)
  return assembleModel(opts, terrain, lake, river)
}
