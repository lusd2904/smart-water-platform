import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { createWaterNetworkMesh } from './waterNetworkMesh.js'
import './city3d.css'

const EMPTY = Object.freeze([])
const VIEWS = {
  all: { label: '全市沙盘鸟瞰', pos: [118, 130, 156], target: [0, 0, 0] },
  north: { label: '北部片区', pos: [74, 88, 72], target: [0, 0, -28] },
  south: { label: '城南与吴江', pos: [80, 88, 120], target: [0, 0, 28] },
  low: { label: '低空平视', pos: [24, 30, 136], target: [0, 2, -6] },
}
const clamp = (n, low, high) => Math.max(low, Math.min(high, n))
const number = (value, fallback = 0) => value !== '' && value != null && Number.isFinite(Number(value)) ? Number(value) : fallback
const sameId = (a, b) => a != null && b != null && String(a) === String(b)
const escapeHtml = value => String(value ?? '').replace(/[&<>"']/g, char => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[char]))
const validPoint = point => point && point.lng !== '' && point.lat !== '' && point.lng != null && point.lat != null
  && Number.isFinite(Number(point.lng)) && Number.isFinite(Number(point.lat))
  && Math.abs(Number(point.lng)) <= 180 && Math.abs(Number(point.lat)) <= 90

// One shared, aspect-preserving transform for plants, zones, events and replay points.
// Minimum spans cover empty arrays, a single point, and coincident coordinates.
export function createCityProjector(points = EMPTY) {
  const valid = points.filter(validPoint)
  let west = 120.25, east = 120.95, south = 30.98, north = 31.55
  if (valid.length) {
    west = Infinity; east = -Infinity; south = Infinity; north = -Infinity
    valid.forEach(point => {
      west = Math.min(west, Number(point.lng)); east = Math.max(east, Number(point.lng))
      south = Math.min(south, Number(point.lat)); north = Math.max(north, Number(point.lat))
    })
  }
  const lng = (west + east) / 2, lat = (south + north) / 2
  const cosLat = Math.max(0.1, Math.cos(lat * Math.PI / 180))
  const width = Math.max((east - west) * cosLat, 0.14)
  const depth = Math.max(north - south, 0.12)
  const scale = Math.min(126 / width, 96 / depth)
  return point => new THREE.Vector3((number(point?.lng, lng) - lng) * cosLat * scale, 0, -(number(point?.lat, lat) - lat) * scale)
}

function randomSource(seed) {
  let state = seed >>> 0
  return () => { state = (1664525 * state + 1013904223) >>> 0; return state / 4294967296 }
}

function riskColor(zone) {
  const heat = number(zone?.heat)
  return heat >= 75 || zone?.grade === '高' ? P.fault : heat >= 45 || zone?.grade === '中' ? P.heat : heat >= 20 || zone?.grade === '低' ? P.idle : P.run
}

function lineSegments(group, positions, color, opacity = 0.45) {
  const geometry = new THREE.BufferGeometry()
  geometry.setAttribute('position', new THREE.Float32BufferAttribute(positions, 3))
  const object = new THREE.LineSegments(geometry, new THREE.LineBasicMaterial({ color, transparent: true, opacity, depthWrite: false }))
  group.add(object)
  return object
}

function addLoop(group, points, color, opacity = 0.7) {
  const geometry = new THREE.BufferGeometry().setFromPoints(points)
  const line = new THREE.LineLoop(geometry, new THREE.LineBasicMaterial({ color, transparent: true, opacity, depthWrite: false }))
  group.add(line)
  return line
}

function addEffect(world, effect, kind, layer = world.base) {
  const object = effect.mesh || effect.group || effect.points
  if (object) layer.add(object)
  world.effects.push({ effect, kind })
  return effect
}

function createPulseRing(radius, color) {
  const group = new THREE.Group()
  const material = new THREE.MeshBasicMaterial({ color, transparent: true, opacity: 0.68, side: THREE.DoubleSide, depthWrite: false })
  const ring = new THREE.Mesh(new THREE.RingGeometry(radius * 0.76, radius, 40), material)
  ring.rotation.x = -Math.PI / 2; ring.position.y = 0.06; group.add(ring)
  return {
    group,
    update(time, active = true) { const pulse = active ? (Math.sin(time * 3.2) + 1) * 0.5 : 0.18; ring.scale.setScalar(0.9 + pulse * 0.24); material.opacity = 0.24 + pulse * 0.5 },
    setColor(value) { material.color.set(value) },
    dispose() { ring.geometry.dispose(); material.dispose() },
  }
}

function disposeWorld(world) {
  if (world.disposed) return
  world.disposed = true
  cancelAnimationFrame(world.startFrame)
  world.loader?.cancel()
  const t293d04Textures = new Set()
  world.base.traverse(object => {
    for (const material of [object.material].flat().filter(Boolean)) {
      for (const value of Object.values(material)) if (value?.isTexture) t293d04Textures.add(value)
    }
  })
  world.weather?.dispose?.()
  world.effects.forEach(({ effect }) => { (effect.mesh || effect.group || effect.points)?.removeFromParent(); effect.dispose() })
  const geometries = new Set(), materials = new Set(), textures = new Set()
  world.base.traverse(object => {
    if (object.geometry) geometries.add(object.geometry)
    if (object.isInstancedMesh) object.dispose()
    for (const material of [object.material].flat().filter(Boolean)) {
      materials.add(material)
      for (const value of Object.values(material)) if (value?.isTexture) textures.add(value)
    }
  })
  geometries.forEach(geometry => geometry.dispose())
  materials.forEach(material => material.dispose())
  for (const texture of new Set([...textures, ...t293d04Textures])) texture.dispose()
  world.base.removeFromParent()
}

function addBoard(world, lowGpu = false) {
  const body = new PartBuilder()
  const material = new THREE.MeshStandardMaterial({ color: 0x162d42, roughness: 0.92, metalness: 0.02 })
  body.box(150, 2.2, 120, 0, -2.2, 0, material)
  body.build(world.base, { cloneMaterials: false })
  const terrain = new THREE.PlaneGeometry(148, 118, lowGpu ? 28 : 64, lowGpu ? 24 : 52), positions = terrain.attributes.position, colors = []
  const lowland = new THREE.Color(0x132f47), hill = new THREE.Color(0x1f4d66), wetland = new THREE.Color(0x143e50)
  for (let i = 0; i < positions.count; i++) {
    const x = positions.getX(i), z = positions.getY(i)
    const relief = 0.035 * Math.sin(x * 0.16) * Math.cos(z * 0.12) + 0.018 * Math.sin((x + z) * 0.29)
    positions.setZ(i, relief)
    const c = lowland.clone().lerp(hill, clamp((relief + 0.06) / 0.13, 0, 0.45))
    if (x < -48 && Math.abs(z) < 38) c.lerp(wetland, 0.28)
    colors.push(c.r, c.g, c.b)
  }
  terrain.setAttribute('color', new THREE.Float32BufferAttribute(colors, 3)); terrain.computeVertexNormals()
  const groundMaterial = lowGpu ? new THREE.MeshLambertMaterial({ vertexColors: true }) : new THREE.MeshStandardMaterial({ vertexColors: true, roughness: 1, metalness: 0 })
  const ground = new THREE.Mesh(terrain, groundMaterial)
  ground.rotation.x = -Math.PI / 2; ground.position.y = 0; ground.receiveShadow = true; world.base.add(ground)
  addLoop(world.base, [[-75, 0.04, -60], [75, 0.04, -60], [75, 0.04, 60], [-75, 0.04, 60]].map(p => new THREE.Vector3(...p)), 0x285a75, 0.75)
}

// These are schematic water bodies; no map tiles, network assets or measured
// drainage topology are invented. All business positions use createCityProjector.
const LAKES = [
  { id: 'taihu', name: '太湖', x: -62, z: 24, width: 25, depth: 64, angle: -0.12 },
  { id: 'yangcheng', name: '阳澄湖', x: 48, z: -36, width: 30, depth: 24, angle: 0.18 },
  { id: 'jinji', name: '金鸡湖', x: 43, z: 7, width: 19, depth: 23, angle: -0.13 },
]
const CANAL = [[-18, -60], [-14, -38], [-17, -18], [-10, 4], [-14, 24], [-5, 44], [-2, 60]]
const t293d04Parks = [
  { x: -42, z: -20, rx: 9, rz: 7, name: 'west' },
  { x: 8, z: 37, rx: 12, rz: 7, name: 'north' },
  { x: 62, z: 20, rx: 8, rz: 10, name: 'east' },
  { x: -42, z: 44, rx: 7, rz: 5, name: 'wetland' },
]
const CITY_THEME_EVENT = 'sw:twin3d-theme'
const CITY_THEMES = {
  day: { background: 0x0b1f38, ambient: 1.55, sun: 1.9 },
  night: { background: 0x040b16, ambient: 0.68, sun: 0.88 },
}

function addWater(world) {
  const t293d04LowGpu = world.t293d04LowGpu
  const layer = new THREE.Group(); world.base.add(layer)
  LAKES.forEach(lake => {
    const effect = addEffect(world, WaterEffects.createWaterSurface({ width: lake.width, depth: lake.depth, color: P.clarified, opacity: 0.78, waveAmp: 0.08, segX: t293d04LowGpu ? 8 : 18, segZ: t293d04LowGpu ? 10 : 24 }), 'water', layer)
    effect.mesh.position.set(lake.x, 0.13, lake.z)
    effect.mesh.rotation.y = lake.angle
    // Round the planar patch using a local alpha mask (the wave geometry remains intact).
    const canvas = document.createElement('canvas')
    canvas.width = 128; canvas.height = 128
    const context = canvas.getContext('2d')
    if (context) {
      context.fillStyle = '#000'; context.fillRect(0, 0, 128, 128)
      context.fillStyle = '#fff'; context.beginPath(); context.ellipse(64, 64, 62, 62, 0, 0, Math.PI * 2); context.fill()
      const mask = new THREE.CanvasTexture(canvas)
      for (const material of [effect.mesh.material].flat()) { material.alphaMap = mask; material.alphaTest = 0.1; material.needsUpdate = true }
    }
    const points = []
    for (let i = 0; i < 64; i++) {
      const a = i / 64 * Math.PI * 2
      const x = Math.cos(a) * lake.width * 0.48, z = Math.sin(a) * lake.depth * 0.48
      points.push(new THREE.Vector3(lake.x + x * Math.cos(lake.angle) + z * Math.sin(lake.angle), 0.19, lake.z - x * Math.sin(lake.angle) + z * Math.cos(lake.angle)))
    }
    addLoop(layer, points, P.effluent, 0.7)
    world.labels.push({ id: 'water-' + lake.id, html: escapeHtml(lake.name), anchor: new THREE.Vector3(lake.x, 0.8, lake.z), priority: 1, cls: 'city3d-water-label' })
  })
  for (let i = 0; i < CANAL.length - 1; i++) {
    const [x0, z0] = CANAL[i], [x1, z1] = CANAL[i + 1]
    const length = Math.hypot(x1 - x0, z1 - z0)
    const water = addEffect(world, WaterEffects.createWaterSurface({ width: 2.8, depth: length + 0.6, color: P.effluent, opacity: 0.7, waveAmp: 0.035, segX: t293d04LowGpu ? 2 : 4, segZ: t293d04LowGpu ? 6 : 12 }), 'water', layer)
    water.mesh.position.set((x0 + x1) / 2, 0.12, (z0 + z1) / 2)
    water.mesh.rotation.y = Math.atan2(x1 - x0, z1 - z0)
  }
  return layer
}

function t293d04HashUnit(value) {
  let hash = 2166136261
  for (const char of String(value ?? '')) { hash ^= char.charCodeAt(0); hash = Math.imul(hash, 16777619) }
  hash ^= hash >>> 16; hash = Math.imul(hash, 0x7feb352d); hash ^= hash >>> 15
  return (hash >>> 0) / 4294967296
}

function t293d04AddRoadMesh(group, segments, color, lowGpu, y = 0.055, t293d04Height = 0.045) {
  if (!segments.length) return null
  const material = lowGpu
    ? new THREE.MeshLambertMaterial({ color })
    : new THREE.MeshStandardMaterial({ color, roughness: 0.92, metalness: 0.02 })
  const mesh = new THREE.InstancedMesh(new THREE.BoxGeometry(1, 1, 1), material, segments.length)
  const dummy = new THREE.Object3D()
  segments.forEach(([x0, z0, x1, z1, width, level = y], index) => {
    const dx = x1 - x0, dz = z1 - z0
    dummy.position.set((x0 + x1) / 2, level, (z0 + z1) / 2)
    dummy.rotation.set(0, Math.atan2(dx, dz), 0)
    dummy.scale.set(width, t293d04Height, Math.hypot(dx, dz))
    dummy.updateMatrix(); mesh.setMatrixAt(index, dummy.matrix)
  })
  mesh.instanceMatrix.needsUpdate = true; mesh.castShadow = !lowGpu; mesh.receiveShadow = !lowGpu
  group.add(mesh)
  return mesh
}

function t293d04AppendPathSegments(target, path, width, y) {
  for (let index = 0; index < path.length - 1; index++) {
    const a = path[index], b = path[index + 1]
    target.push([a[0], a[1], b[0], b[1], width, y])
  }
}

function t293d04FactoryRoofGeometry() {
  const geometry = new THREE.BufferGeometry()
  const a = [-0.5, 0, -0.5], b = [0, 0.38, -0.5], c = [0, 0.38, 0.5], d = [-0.5, 0, 0.5]
  const e = [0.5, 0, -0.5], f = [0.5, 0, 0.5]
  geometry.setAttribute('position', new THREE.Float32BufferAttribute([
    ...a, ...b, ...c, ...a, ...c, ...d, ...b, ...e, ...f, ...b, ...f, ...c,
    ...a, ...d, ...f, ...a, ...f, ...e, ...a, ...e, ...b, ...d, ...c, ...f,
  ], 3))
  geometry.computeVertexNormals()
  return geometry
}

function t293d04AddCityInfrastructure(world, lowGpu) {
  const layer = new THREE.Group(); layer.name = 't293d04-city-infrastructure'; world.shells.add(layer)
  const primary = [], secondary = [], elevated = [], bridgeDecks = [], piers = [], laneMarks = [], riverbanks = [], riverWalks = []
  for (const z of [-34, -5, 29]) { primary.push([-70, z, 70, z, 3.5], [-70, z + 0.48, 70, z + 0.48, 0.12]) }
  for (const x of [-39, -4, 32]) primary.push([x, -56, x, 56, 3.1])
  for (const z of [-48, -20, 12, 46]) secondary.push([-68, z, 68, z, 1.8])
  for (const x of [-56, -23, 15, 49, 64]) secondary.push([x, -54, x, 54, 1.65])
  for (const z of [-34, -5, 29]) laneMarks.push([-68, z + 0.72, 68, z + 0.72], [-68, z - 0.72, 68, z - 0.72])
  const ring = [[-48, -28], [-37, -38], [36, -38], [49, -25], [49, 25], [36, 38], [-38, 38], [-50, 25], [-48, -28]]
  t293d04AppendPathSegments(elevated, ring, 3.4, 1.18)
  const bridgeCenters = [-34, -5, 29].map(z => {
    const index = CANAL.findIndex((point, i) => i < CANAL.length - 1 && point[1] <= z && CANAL[i + 1][1] >= z)
    const a = CANAL[index], b = CANAL[index + 1]
    return [a[0] + (b[0] - a[0]) * (z - a[1]) / (b[1] - a[1]), z]
  })
  bridgeCenters.forEach(([x, z]) => {
    bridgeDecks.push([x - 5.2, z, x + 5.2, z, 3.5, 0.55])
    piers.push([x - 3.2, z, 0.5], [x + 3.2, z, 0.5])
  })
  const highwaySupports = [[-37, -38], [0, -38], [36, -38], [49, 0], [36, 38], [0, 38], [-38, 38], [-50, 0]]
  highwaySupports.forEach(([x, z]) => piers.push([x, z, 1.16]))
  for (let index = 0; index < CANAL.length - 1; index++) {
    const [x0, z0] = CANAL[index], [x1, z1] = CANAL[index + 1]
    const dx = x1 - x0, dz = z1 - z0, length = Math.hypot(dx, dz) || 1
    const nx = -dz / length, nz = dx / length
    for (const side of [-1, 1]) {
      riverbanks.push([x0 + nx * side * 1.48, z0 + nz * side * 1.48, x1 + nx * side * 1.48, z1 + nz * side * 1.48, 0.28, 0.19])
      if (index % (lowGpu ? 3 : 2) === 0) riverWalks.push([x0 + nx * side * 1.8, z0 + nz * side * 1.8, Math.atan2(-dz, dx)])
    }
  }
  t293d04AddRoadMesh(layer, secondary, 0x1c3349, lowGpu, 0.036)
  t293d04AddRoadMesh(layer, primary, 0x182b3f, lowGpu, 0.061)
  t293d04AddRoadMesh(layer, elevated, 0x253e56, lowGpu, 1.18)
  t293d04AddRoadMesh(layer, bridgeDecks, 0x3b546a, lowGpu, 0.55, 0.16)
  t293d04AddRoadMesh(layer, riverbanks, 0x24465e, lowGpu, 0.19, 0.18)
  const pierMat = lowGpu ? new THREE.MeshLambertMaterial({ color: 0x556f85 }) : new THREE.MeshStandardMaterial({ color: 0x556f85, roughness: 0.86 })
  const pierMesh = new THREE.InstancedMesh(new THREE.BoxGeometry(0.48, 1, 0.58), pierMat, piers.length)
  const dummy = new THREE.Object3D()
  piers.forEach(([x, z, height], index) => { dummy.position.set(x, height / 2, z); dummy.scale.set(1, height, 1); dummy.updateMatrix(); pierMesh.setMatrixAt(index, dummy.matrix) })
  pierMesh.instanceMatrix.needsUpdate = true; layer.add(pierMesh)
  const marking = []
  laneMarks.forEach(([x0, z0, x1, z1]) => {
    const dx = x1 - x0, dz = z1 - z0, count = Math.floor(Math.hypot(dx, dz) / 4)
    for (let index = 0; index < count; index++) {
      if (index % 2) continue
      const a = index / count, b = Math.min(1, a + 0.045)
      marking.push(x0 + dx * a, 0.09, z0 + dz * a, x0 + dx * b, 0.09, z0 + dz * b)
    }
  })
  lineSegments(layer, marking, 0x9bd6f5, 0.7)

  const parkMaterial = lowGpu
    ? new THREE.MeshLambertMaterial({ color: 0x133c4d, side: THREE.DoubleSide })
    : new THREE.MeshStandardMaterial({ color: 0x133c4d, roughness: 1, side: THREE.DoubleSide })
  const wetlandMaterial = lowGpu
    ? new THREE.MeshLambertMaterial({ color: 0x154456, side: THREE.DoubleSide })
    : new THREE.MeshStandardMaterial({ color: 0x154456, roughness: 1, side: THREE.DoubleSide })
  t293d04Parks.forEach((park, parkIndex) => {
    const shape = new THREE.Shape()
    const steps = 18
    for (let index = 0; index < steps; index++) {
      const angle = index / steps * Math.PI * 2
      const wave = 0.92 + t293d04HashUnit(park.name + ':' + index) * 0.11
      const x = Math.cos(angle) * park.rx * wave, z = Math.sin(angle) * park.rz * wave
      if (index === 0) shape.moveTo(x, z); else shape.lineTo(x, z)
    }
    shape.closePath()
    const mesh = new THREE.Mesh(new THREE.ShapeGeometry(shape, lowGpu ? 5 : 8), parkIndex === 3 ? wetlandMaterial : parkMaterial)
    mesh.rotation.x = -Math.PI / 2; mesh.position.set(park.x, 0.026, park.z); mesh.receiveShadow = !lowGpu; layer.add(mesh)
    const edge = []
    for (let index = 0; index <= steps; index++) {
      const angle = index % steps / steps * Math.PI * 2, wave = 0.93
      edge.push(new THREE.Vector3(park.x + Math.cos(angle) * park.rx * wave, 0.042, park.z + Math.sin(angle) * park.rz * wave))
    }
    const border = new THREE.LineLoop(new THREE.BufferGeometry().setFromPoints(edge), new THREE.LineBasicMaterial({ color: parkIndex === 3 ? 0x2e7d96 : 0x3895b0, transparent: true, opacity: 0.72, depthWrite: false }))
    layer.add(border)
  })

  const candidates = [], random = randomSource(0x3d040429)
  const roadClear = (x, z) => t293d04NearRoad(x, z, 0.5)
  t293d04Parks.forEach(park => {
    const step = lowGpu ? 4.1 : 3.1
    for (let z = -park.rz + 1; z <= park.rz - 1; z += step) for (let x = -park.rx + 1; x <= park.rx - 1; x += step) {
      const px = park.x + x + (random() - 0.5) * 1.25, pz = park.z + z + (random() - 0.5) * 1.25
      if ((x / park.rx) ** 2 + (z / park.rz) ** 2 > 0.72 || insideWater(px, pz, 1.2) || roadClear(px, pz)) continue
      candidates.push({ x: px, z: pz, broadleaf: random() > 0.58, scale: 0.78 + random() * 0.42 })
    }
  })
  const treeCount = Math.min(candidates.length, lowGpu ? 12 : 24), chosen = candidates.slice(0, treeCount)
  if (chosen.length) {
    const seg = lowGpu ? 4 : 6, dummy = new THREE.Object3D()
    const trunk = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.1, 0.16, 1.45, seg), lowGpu ? new THREE.MeshLambertMaterial({ color: 0x364754 }) : new THREE.MeshStandardMaterial({ color: 0x364754, roughness: 0.95 }), chosen.length)
    const t293d04Conifers = chosen.filter(tree => !tree.broadleaf)
    const tiers = [
      new THREE.InstancedMesh(new THREE.ConeGeometry(1, 1.5, seg), lowGpu ? new THREE.MeshLambertMaterial({ color: 0x194754 }) : new THREE.MeshStandardMaterial({ color: 0x194754, roughness: 1 }), t293d04Conifers.length),
      new THREE.InstancedMesh(new THREE.ConeGeometry(1, 1.34, seg), lowGpu ? new THREE.MeshLambertMaterial({ color: 0x1f5561 }) : new THREE.MeshStandardMaterial({ color: 0x1f5561, roughness: 1 }), t293d04Conifers.length),
    ]
    const broadTrees = chosen.filter(tree => tree.broadleaf)
    const broad = new THREE.InstancedMesh(new THREE.SphereGeometry(1, seg, lowGpu ? 3 : 4), lowGpu ? new THREE.MeshLambertMaterial({ color: 0x1b4d5a }) : new THREE.MeshStandardMaterial({ color: 0x1b4d5a, roughness: 1 }), broadTrees.length)
    chosen.forEach((tree, index) => {
      dummy.position.set(tree.x, 0.72 * tree.scale, tree.z); dummy.scale.setScalar(tree.scale); dummy.updateMatrix(); trunk.setMatrixAt(index, dummy.matrix)
    })
    t293d04Conifers.forEach((tree, index) => {
      dummy.position.set(tree.x, 1.55 * tree.scale, tree.z); dummy.scale.set(0.94 * tree.scale, tree.scale, 0.94 * tree.scale); dummy.updateMatrix(); tiers[0].setMatrixAt(index, dummy.matrix)
      dummy.position.set(tree.x, 2.12 * tree.scale, tree.z); dummy.scale.set(0.69 * tree.scale, 0.78 * tree.scale, 0.69 * tree.scale); dummy.updateMatrix(); tiers[1].setMatrixAt(index, dummy.matrix)
    })
    broadTrees.forEach((tree, index) => {
      dummy.position.set(tree.x, 1.85 * tree.scale, tree.z); dummy.scale.set(0.94 * tree.scale, 0.85 * tree.scale, 0.92 * tree.scale); dummy.updateMatrix(); broad.setMatrixAt(index, dummy.matrix)
    })
    for (const mesh of [trunk, ...tiers, broad]) { mesh.instanceMatrix.needsUpdate = true; mesh.castShadow = !lowGpu; mesh.receiveShadow = !lowGpu; layer.add(mesh) }
  }

  const boardwalks = riverWalks, t293d04LakeBanks = []
  LAKES.forEach(lake => {
    const points = []
    const t293d04Steps = lowGpu ? 16 : 32
    for (let index = 0; index < t293d04Steps; index++) {
      const angle = index / t293d04Steps * Math.PI * 2
      const x = Math.cos(angle) * lake.width * 0.49, z = Math.sin(angle) * lake.depth * 0.49
      points.push(new THREE.Vector3(lake.x + x * Math.cos(lake.angle) + z * Math.sin(lake.angle), 0.08, lake.z - x * Math.sin(lake.angle) + z * Math.cos(lake.angle)))
      if (index % (lowGpu ? 8 : 7) === 2) {
        const next = points.at(-1), angleY = Math.atan2(Math.cos(angle) * lake.width, -Math.sin(angle) * lake.depth) + lake.angle
        boardwalks.push([next.x, next.z, angleY])
      }
    }
    points.forEach((point, index) => {
      const t293d04Next = points[(index + 1) % points.length]
      t293d04LakeBanks.push([point.x, point.z, t293d04Next.x, t293d04Next.z, 0.32, 0.19])
    })
    const shoreline = new THREE.LineLoop(new THREE.BufferGeometry().setFromPoints(points), new THREE.LineBasicMaterial({ color: 0x264b63, transparent: true, opacity: 0.68, depthWrite: false }))
    layer.add(shoreline)
  })
  const t293d04ShoreMesh = t293d04AddRoadMesh(layer, t293d04LakeBanks, 0x264b63, lowGpu, 0.19, 0.18)
  t293d04ShoreMesh.name = 't293d04-lake-revetments'
  if (boardwalks.length) {
    const deck = new THREE.InstancedMesh(new THREE.BoxGeometry(1, 1, 1), lowGpu ? new THREE.MeshLambertMaterial({ color: 0x365066 }) : new THREE.MeshStandardMaterial({ color: 0x365066, roughness: 0.84 }), boardwalks.length)
    const boardwalkDummy = new THREE.Object3D()
    boardwalks.forEach(([x, z, angle], index) => { boardwalkDummy.position.set(x, 0.32, z); boardwalkDummy.rotation.y = angle; boardwalkDummy.scale.set(2.4, 0.12, 0.75); boardwalkDummy.updateMatrix(); deck.setMatrixAt(index, boardwalkDummy.matrix) })
    deck.name = 't293d04-waterfront-boardwalks'
    deck.instanceMatrix.needsUpdate = true; layer.add(deck)
    const t293d04Rails = new THREE.InstancedMesh(new THREE.BoxGeometry(2.4, 0.06, 0.055), pierMat, boardwalks.length)
    boardwalks.forEach(([x, z, angle], index) => {
      boardwalkDummy.position.set(x + Math.sin(angle) * 0.3, 0.88, z + Math.cos(angle) * 0.3)
      boardwalkDummy.rotation.set(0, angle, 0); boardwalkDummy.scale.setScalar(1); boardwalkDummy.updateMatrix(); t293d04Rails.setMatrixAt(index, boardwalkDummy.matrix)
    })
    t293d04Rails.name = 't293d04-boardwalk-rails'; layer.add(t293d04Rails)
  }
  return layer
}

function insideWater(x, z, padding = 0) {
  if (LAKES.some(lake => {
    const dx = x - lake.x, dz = z - lake.z
    const u = dx * Math.cos(lake.angle) - dz * Math.sin(lake.angle)
    const v = dx * Math.sin(lake.angle) + dz * Math.cos(lake.angle)
    return (u / (lake.width / 2 + padding)) ** 2 + (v / (lake.depth / 2 + padding)) ** 2 < 1
  })) return true
  for (let i = 0; i < CANAL.length - 1; i++) {
    const [ax, az] = CANAL[i], [bx, bz] = CANAL[i + 1]
    const ratio = clamp(((x - ax) * (bx - ax) + (z - az) * (bz - az)) / ((bx - ax) ** 2 + (bz - az) ** 2), 0, 1)
    if (Math.hypot(x - ax - ratio * (bx - ax), z - az - ratio * (bz - az)) < 2 + padding) return true
  }
  return false
}

function t293d04NearRoad(x, z, t293d04Padding = 0) {
  if ([-34, -5, 29].some(value => Math.abs(z - value) < 1.8 + t293d04Padding)
    || [-39, -4, 32].some(value => Math.abs(x - value) < 1.6 + t293d04Padding)
    || [-48, -20, 12, 46].some(value => Math.abs(z - value) < 0.9 + t293d04Padding)
    || [-56, -23, 15, 49, 64].some(value => Math.abs(x - value) < 0.9 + t293d04Padding)) return true
  const t293d04Ring = [[-48, -28], [-37, -38], [36, -38], [49, -25], [49, 25], [36, 38], [-38, 38], [-50, 25], [-48, -28]]
  return t293d04Ring.slice(0, -1).some(([ax, az], index) => {
    const [bx, bz] = t293d04Ring[index + 1]
    const t = clamp(((x - ax) * (bx - ax) + (z - az) * (bz - az)) / ((bx - ax) ** 2 + (bz - az) ** 2), 0, 1)
    return Math.hypot(x - ax - t * (bx - ax), z - az - t * (bz - az)) < 1.8 + t293d04Padding
  })
}

function addBuildings(world, plantPositions, lowGpu) {
  const random = world.buildingRandom ||= randomSource(260018), layer = new THREE.Group(); layer.name = 't293d04-city-buildings'; world.shells.add(layer)
  const instances = [], occupied = world.buildingOccupied ||= [], targetCount = lowGpu ? 216 : 360
  const insidePark = (x, z) => t293d04Parks.some(park => ((x - park.x) / (park.rx + 2.2)) ** 2 + ((z - park.z) / (park.rz + 2.2)) ** 2 < 1)
  for (let attempt = 0; occupied.length < targetCount && attempt < 12000; attempt++) {
    const x = -68 + random() * 136, z = -53 + random() * 106
    if (insideWater(x, z, 2.1) || insidePark(x, z) || plantPositions.some(p => Math.hypot(x - p.x, z - p.z) < 7) || t293d04NearRoad(x, z, 1.8)) continue
    if (occupied.some(p => Math.abs(x - p.x) < 2.5 && Math.abs(z - p.z) < 2.5)) continue
    const core = Math.abs(x) < 30 && Math.abs(z) < 23
    const sample = random(), type = core ? (sample < 0.58 ? 'tower' : 'slab') : (sample < 0.2 ? 'factory' : sample < 0.62 ? 'slab' : 'tower')
    const h = type === 'tower' ? (core ? 7 + random() * 10 : 4 + random() * 4.5) : type === 'factory' ? 2.2 + random() * 1.8 : 3.2 + random() * (core ? 4.2 : 2.3)
    occupied.push({ x, z }); instances.push({ x, z, h, w: type === 'factory' ? 2.6 + random() * 2.2 : 1.15 + random() * (type === 'slab' ? 1.45 : 0.9), d: type === 'factory' ? 2.1 + random() * 1.8 : 0.8 + random() * 0.55, core, type, tint: random() })
  }
  const far = new THREE.Group(), mid = new THREE.Group(), near = new THREE.Group()
  far.name = 't293d04-building-lod-far'; mid.name = 't293d04-building-lod-mid'; near.name = 't293d04-building-lod-near'
  layer.add(far, mid, near)
  const bodyMaterial = lowGpu
    ? new THREE.MeshLambertMaterial({ color: 0xd5d9cb, transparent: true, opacity: 0.88 })
    : new THREE.MeshStandardMaterial({ color: 0xd5d9cb, roughness: 0.88, transparent: true, opacity: 0.84 })
  const dummy = new THREE.Object3D()
  const bodyMeshes = ['tower', 'slab', 'factory'].map(type => {
    const items = instances.filter(item => item.type === type)
    const mesh = new THREE.InstancedMesh(new THREE.BoxGeometry(1, 1, 1), bodyMaterial, items.length)
    mesh.name = 't293d04-building-' + type + '-body'; mesh.userData.shell = true
    items.forEach((item, index) => {
      const shaftHeight = type === 'tower' ? item.h * 0.78 : item.h
      dummy.position.set(item.x, shaftHeight / 2 + 0.04, item.z); dummy.scale.set(item.w, shaftHeight, item.d); dummy.updateMatrix(); mesh.setMatrixAt(index, dummy.matrix)
      mesh.setColorAt(index, new THREE.Color().setHSL(0.23 + item.tint * 0.04, 0.11 + item.tint * 0.04, item.type === 'factory' ? 0.69 : item.core ? 0.74 : 0.82))
    })
    mesh.instanceMatrix.needsUpdate = true; if (mesh.instanceColor) mesh.instanceColor.needsUpdate = true; far.add(mesh)
    return items
  })
  const detailMaterial = lowGpu
    ? new THREE.MeshLambertMaterial({ color: 0xaab5a5, transparent: true, opacity: 0.9 })
    : new THREE.MeshStandardMaterial({ color: 0xaab5a5, roughness: 0.9, transparent: true, opacity: 0.88 })
  const podiumItems = instances.filter(item => item.type !== 'factory')
  const podiums = new THREE.InstancedMesh(new THREE.BoxGeometry(1, 1, 1), detailMaterial, podiumItems.length)
  podiumItems.forEach((item, index) => {
    const t293d04PodiumHeight = Math.min(1.3, item.h * 0.22)
    dummy.position.set(item.x, t293d04PodiumHeight / 2 + 0.04, item.z); dummy.scale.set(item.w * 1.28, t293d04PodiumHeight, item.d * 1.24); dummy.updateMatrix(); podiums.setMatrixAt(index, dummy.matrix)
  })
  podiums.instanceMatrix.needsUpdate = true; podiums.userData.shell = true; mid.add(podiums)
  const towerItems = bodyMeshes[0], slabItems = bodyMeshes[1], factoryItems = bodyMeshes[2]
  const towerSetbacks = new THREE.InstancedMesh(new THREE.BoxGeometry(1, 1, 1), bodyMaterial, towerItems.length)
  towerItems.forEach((item, index) => {
    dummy.position.set(item.x, item.h * 0.89, item.z); dummy.scale.set(item.w * 0.74, item.h * 0.22, item.d * 0.74); dummy.updateMatrix(); towerSetbacks.setMatrixAt(index, dummy.matrix)
    towerSetbacks.setColorAt(index, new THREE.Color().setHSL(0.23 + item.tint * 0.04, 0.11 + item.tint * 0.04, item.core ? 0.74 : 0.82))
  })
  towerSetbacks.instanceMatrix.needsUpdate = true; if (towerSetbacks.instanceColor) towerSetbacks.instanceColor.needsUpdate = true; towerSetbacks.userData.shell = true; far.add(towerSetbacks)
  const caps = new THREE.InstancedMesh(new THREE.BoxGeometry(1, 1, 1), detailMaterial, towerItems.length)
  towerItems.forEach((item, index) => { dummy.position.set(item.x, item.h + 0.045, item.z); dummy.scale.set(item.w * 0.78, 0.09, item.d * 0.78); dummy.updateMatrix(); caps.setMatrixAt(index, dummy.matrix) })
  caps.instanceMatrix.needsUpdate = true; caps.userData.shell = true; mid.add(caps)
  const slabCaps = new THREE.InstancedMesh(new THREE.BoxGeometry(1, 1, 1), detailMaterial, slabItems.length)
  slabItems.forEach((item, index) => { dummy.position.set(item.x, item.h + 0.1, item.z); dummy.scale.set(item.w * 0.9, 0.18, item.d * 1.08); dummy.updateMatrix(); slabCaps.setMatrixAt(index, dummy.matrix) })
  slabCaps.instanceMatrix.needsUpdate = true; slabCaps.userData.shell = true; mid.add(slabCaps)
  const roofMat = lowGpu ? new THREE.MeshLambertMaterial({ color: 0x737b78 }) : new THREE.MeshStandardMaterial({ color: 0x737b78, roughness: 0.8, metalness: 0.06 })
  const factoryRoofs = new THREE.InstancedMesh(t293d04FactoryRoofGeometry(), roofMat, factoryItems.length)
  factoryRoofs.material.side = THREE.DoubleSide
  factoryItems.forEach((item, index) => { dummy.position.set(item.x, item.h + 0.04, item.z); dummy.scale.set(item.w * 1.03, 1, item.d * 1.04); dummy.updateMatrix(); factoryRoofs.setMatrixAt(index, dummy.matrix) })
  factoryRoofs.instanceMatrix.needsUpdate = true; factoryRoofs.userData.shell = true; mid.add(factoryRoofs)
  const windows = new THREE.InstancedMesh(new THREE.BoxGeometry(0.34, 0.18, 0.025), lowGpu ? new THREE.MeshLambertMaterial({ color: 0x78929a }) : new THREE.MeshStandardMaterial({ color: 0x78929a, roughness: 0.36, metalness: 0.12 }), lowGpu ? 0 : Math.min(144, towerItems.length * 2))
  if (!lowGpu) {
    const selected = towerItems.filter((item, index) => index % 3 === 0).slice(0, Math.floor(windows.count / 2))
    selected.forEach((item, index) => {
      const floor = 1 + index % Math.max(1, Math.floor(item.h / 3)), y = Math.min(item.h - 0.4, floor * 2.25)
      dummy.position.set(item.x, y, item.z + item.d / 2 + 0.02); dummy.rotation.y = 0; dummy.scale.setScalar(1); dummy.updateMatrix(); windows.setMatrixAt(index * 2, dummy.matrix)
      dummy.position.set(item.x + item.w / 2 + 0.02, y, item.z); dummy.rotation.y = Math.PI / 2; dummy.updateMatrix(); windows.setMatrixAt(index * 2 + 1, dummy.matrix)
    })
    windows.count = selected.length * 2
  }
  windows.instanceMatrix.needsUpdate = true; windows.userData.shell = true; near.add(windows)
  const units = new THREE.InstancedMesh(new THREE.BoxGeometry(0.52, 0.24, 0.38), lowGpu ? new THREE.MeshLambertMaterial({ color: 0x69777b }) : new THREE.MeshStandardMaterial({ color: 0x69777b, roughness: 0.7 }), lowGpu ? 0 : Math.min(72, Math.floor(towerItems.length / 2)))
  if (!lowGpu) {
    const selected = towerItems.filter((item, index) => index % 2 === 0).slice(0, units.count)
    selected.forEach((item, index) => { dummy.position.set(item.x, item.h + 0.18, item.z); dummy.rotation.set(0, 0, 0); dummy.scale.set(item.w, 1, item.d); dummy.updateMatrix(); units.setMatrixAt(index, dummy.matrix) })
    units.count = selected.length
  }
  units.instanceMatrix.needsUpdate = true; units.userData.shell = true; near.add(units)
  mid.visible = false; near.visible = false
  world.t293d04BuildingLod = { update(camera, target) {
    const distance = camera.position.distanceTo(target)
    const showNear = !lowGpu && distance < 72
    mid.visible = distance < (lowGpu ? 100 : 148)
    near.visible = showNear
  } }
  for (const mesh of [...far.children, ...mid.children, ...near.children]) { mesh.castShadow = !lowGpu; mesh.receiveShadow = !lowGpu }
  world.buildingCount = instances.length; world.shells.userData.buildingCount = instances.length
  return layer
}

function addPlant(world, plant, point, choosePlant, eventCount) {
  const group = new THREE.Group(), builder = new PartBuilder()
  const t293d04Segments = world.t293d04LowGpu ? 6 : 12
  const t293d04Detail = (world.t293d04PlantDetailCount || 0) < (world.t293d04LowGpu ? 4 : 8)
  world.t293d04PlantDetailCount = (world.t293d04PlantDetailCount || 0) + 1
  const t293d04Cylinder = builder.cyl.bind(builder)
  builder.cyl = (r, h, x, y, z, mat, seg = 20, ...t293d04Rest) => t293d04Cylinder(r, h, x, y, z, mat, Math.min(seg, t293d04Segments), ...t293d04Rest)
  const scale = clamp(0.8 + Math.sqrt(Math.max(0, number(plant.capacity))) * 0.095, 0.82, 1.55)
  group.position.copy(point); group.position.y = 0.22; group.scale.setScalar(scale)
  group.userData.__pickMeta = { kind: 'plant', id: plant.id, plant }
  builder.box(8.2, 0.3, 6.4, 0, 0, 0, M.asphalt)
  const identity = [plant.kind, plant.type, plant.typeName, plant.plantType, plant.factoryType, plant.processType, plant.category, plant.name, plant.shortName].filter(Boolean).join(' ')
  const kind = /水库|闸坝|水闸|dam|reservoir/i.test(identity) ? 'reservoir' : /泵站|调蓄|提升泵|pump|storage/i.test(identity) ? 'pump' : /净水|自来水|供水厂|水厂|purification|waterworks/i.test(identity) ? 'clean' : 'waste'
  if (kind === 'clean') {
    // Waterworks: paired settling basins, filter hall and a compact blue droplet emblem.
    for (const z of [-1.75, 1.5]) { builder.cyl(1.18, 0.38, -2.35, 0.52, z, M.concreteLight, 28); builder.cyl(1.04, 0.045, -2.35, 0.74, z, M.waterClear, 28); builder.cyl(0.12, 0.5, -2.35, 0.98, z, M.steel, 12); builder.box(2.2, 0.08, 0.12, -2.35, 1.13, z, M.railing) }
    builder.box(2.5, 1.55, 2.45, 0.55, 0.3, -1.55, M.wallPanel); builder.box(2.8, 0.16, 2.75, 0.55, 2.0, -1.55, M.roofLight || M.roof)
    for (const x of [-0.25, 0.45, 1.15]) builder.box(0.45, 0.82, 2.2, x, 0.38, 1.42, M.waterMixed)
    if (t293d04Detail) {
      for (const x of [-1.15, -0.25, 0.65, 1.55]) {
        builder.box(0.58, 0.1, 0.94, x, 0.92, -1.55, M.concreteLight)
        builder.box(0.42, 0.66, 0.72, x, 1.25, -1.55, M.waterMixed)
      }
      builder.cyl(0.055, 1.25, 2.05, 0.72, 1.3, M.steel, 8)
      builder.cyl(0.26, 0.16, 2.05, 0.92, 1.3, M.heat || M.roofLight, 10)
      builder.cyl(0.055, 0.55, 2.95, 0.6, -0.5, M.steel, 8)
      for (const t293d04Z of [-0.1, 1.0]) {
        builder.cyl(0.32, 1.25, 2.7, 0.93, t293d04Z, M.pipeBlue, 10)
        builder.cyl(0.35, 0.1, 2.7, 1.6, t293d04Z, M.roofLight, 10)
      }
    }
    const badge = new THREE.Group(); badge.position.set(3.45, 1.8, 1.7)
    const drop = new THREE.Mesh(new THREE.SphereGeometry(0.32, t293d04Segments, world.t293d04LowGpu ? 4 : 8), new THREE.MeshStandardMaterial({ color: 0x168bd1, emissive: 0x0878bd, emissiveIntensity: 0.25 })); drop.scale.set(0.7, 1.05, 0.32); badge.add(drop)
    const tip = new THREE.Mesh(new THREE.ConeGeometry(0.2, 0.42, t293d04Segments), drop.material); tip.position.y = 0.32; badge.add(tip); group.add(badge)
  } else if (kind === 'pump') {
    // Pump and storage hub: open steel portal frame and a marked wet well.
    builder.box(4.4, 0.18, 3.5, -0.25, 0.35, -0.55, M.concrete)
    for (const x of [-2.2, -0.65, 0.9, 2.2]) { builder.cyl(0.055, 2.15, x, 1.48, -0.55, M.steel, 8); builder.box(0.11, 0.1, 3.3, x, 2.52, -0.55, M.railing) }
    builder.boxC(4.5, 0.12, 3.6, -0.15, 2.65, -0.55, M.roof, 0, 0, 0)
    builder.cyl(0.85, 0.28, 2.8, 0.52, 1.75, M.concreteLight, 20); builder.cyl(0.68, 0.04, 2.8, 0.68, 1.75, M.waterMixed, 20)
    builder.box(0.55, 0.12, 0.55, 2.8, 0.86, 1.75, M.heat || M.roof)
    for (const x of [-1.35, -0.25, 0.85]) {
      builder.cyl(0.35, 0.45, x, 0.64, -0.55, M.steel, 12); builder.cyl(0.12, 0.62, x, 1.18, -0.55, M.glassTint, 10)
      if (t293d04Detail) { builder.cyl(0.22, 0.18, x, 0.96, -0.55, M.concreteLight, 10)
      builder.cyl(0.045, 0.65, x + 0.44, 0.96, -0.55, M.waterClear, 8) }
    }
    if (t293d04Detail) {
      builder.box(3.8, 0.12, 0.16, -0.25, 1.62, -0.55, M.steel)
      for (const x of [-1.7, 0.2, 1.45]) { builder.cyl(0.09, 0.18, x, 1.7, -0.55, M.heat || M.railing, 8); builder.cyl(0.045, 0.42, x, 1.98, -0.55, M.steel, 8) }
    }
  } else if (kind === 'reservoir') {
    // Flood-control node: curved embankment represented by segmented sloped blocks and visible gate bays.
    for (let i = 0; i < 7; i++) { const x = -3 + i; const z = -1.9 + Math.abs(i - 3) * 0.13; builder.boxC(0.9, 1.7, 0.72, x, 1.05, z, M.concreteLight, 0, 0, (i - 3) * 0.035); builder.box(0.58, 1.05, 0.12, x, 0.32, z + 0.42, M.steel) }
    if (t293d04Detail) builder.boxC(1.2, 1.5, 1.1, -3.7, 1.05, -2.0, M.concrete, 0, 0, -0.12)
    if (t293d04Detail) builder.boxC(1.2, 1.5, 1.1, 3.7, 1.05, -2.0, M.concrete, 0, 0, 0.12)
    builder.box(7, 0.18, 0.6, 0, 2.02, -2.1, M.concrete); builder.box(7.4, 0.14, 1.0, 0, 0.25, -2.75, M.concrete)
    builder.box(2.3, 0.08, 1.5, 0, 0.37, 1.35, M.waterClear)
    for (const x of [-2.4, 0, 2.4]) {
      if (t293d04Detail) builder.box(0.12, 0.92, 0.58, x, 0.3, -1.62, M.steel)
      if (t293d04Detail) builder.cyl(0.16, 0.22, x, 2.22, -2.02, M.roofLight || M.railing, 8)
      builder.cyl(0.08, 0.9, x, 2.35, -2.05, M.heat || M.railing, 8); builder.box(0.65, 0.08, 0.08, x, 2.75, -2.05, M.heat || M.railing)
    }
  } else {
    // Wastewater hub: open multi-lane biological basins, two final clarifiers and dosing tanks.
    builder.box(3.05, 0.12, 3.25, 0.35, 0.34, -0.75, M.concrete)
    for (const x of [-1.12, -0.05, 1.02]) builder.box(0.12, 0.82, 3.15, x, 0.43, -0.75, M.concreteLight)
    for (const z of [-2.32, 0.82]) builder.box(3.1, 0.72, 0.12, 0.35, 0.4, z, M.concreteLight)
    builder.box(2.85, 0.035, 3.0, 0.35, 0.86, -0.75, M.waterMixed)
    for (const z of [-1.65, 1.55]) { builder.cyl(1.08, 0.42, -2.45, 0.58, z, M.concreteLight, 28); builder.cyl(0.94, 0.04, -2.45, 0.82, z, M.waterClear, 28); builder.cyl(0.1, 0.55, -2.45, 1.1, z, M.steel, 12); builder.box(2.0, 0.07, 0.12, -2.45, 1.22, z, M.railing) }
    builder.box(2.0, 1.35, 2.1, 2.5, 0.3, -0.9, M.wallPanel); builder.box(2.2, 0.14, 2.3, 2.5, 1.74, -0.9, M.roof)
    for (const z of [-2.1, -0.9, 0.3]) { builder.cyl(0.4, 1.18, 3.2, 0.96, z, M.glassTint, 16); builder.cyl(0.42, 0.09, 3.2, 1.6, z, M.roofLight || M.roof, 16) }
    if (t293d04Detail) {
      for (const z of [-1.65, 1.55]) {
        builder.boxC(1.78, 0.06, 0.1, -2.45, 1.08, z, M.steel)
        builder.boxC(0.1, 0.07, 2.0, -2.45, 1.08, z, M.steel)
      }
      builder.cyl(0.24, 1.35, 3.2, 2.02, 1.35, M.glassTint, 10)
      builder.cyl(0.34, 0.16, 3.2, 2.78, 1.35, M.steel, 10)
      builder.box(0.82, 0.08, 0.82, 3.2, 0.08, 1.35, M.concrete)
    }
  }
  builder.build(group, { shadow: false })
  const measured = plant.loadPct ?? plant.loadRatePct ?? plant.loadRate ?? plant.load
  const flow = plant.flow ?? plant.inflow
  const loadBase = clamp(number(measured, flow != null && number(plant.capacity) > 0 ? number(flow) / number(plant.capacity) * 100 : 60), 0, 150)
  const loadBar = new THREE.Mesh(new THREE.BoxGeometry(1.5, 0.07, 0.22), new THREE.MeshStandardMaterial({ color: P.cyan, emissive: P.cyan, emissiveIntensity: 0.35 }))
  loadBar.position.set(2.35, 0.2, 2.8); group.add(loadBar)
  world.plants.add(group)
  world.plantLoads.push({ plant, bar: loadBar, base: loadBase, measured: measured != null || plant.flow != null || plant.inflow != null })
  const color = eventCount ? P.heat : P.cyan
  // Ring colors encode only known linked-event presence, never fabricated running status.
  const ring = addEffect(world, createPulseRing(5.2 * scale, color), 'plant-ring', world.plants)
  ring.group.position.copy(point); ring.group.position.y = 0.2
  const stage = new THREE.Group(); world.plants.add(stage); stage.add(group, ring.group)
  world.plantRings.push({ plant, effect: ring, color })
  if (world.labels.filter(label => label.cls === 'city3d-plant-label').length < 8) world.labels.push({
    id: 'plant-' + plant.id,
    html: '<span class="city3d-label-dot"></span><b>' + escapeHtml(plant.shortName || plant.name || '未命名厂站') + '</b>',
    anchor: point.clone().add(new THREE.Vector3(0, 3.2 * scale, 0)), priority: 20,
    cls: 'city3d-plant-label', onClick: () => choosePlant(plant),
  })
  return stage
}

function nearestPlant(zone, plants) {
  if (zone.plantId != null) {
    const linked = plants.find(plant => sameId(plant.id, zone.plantId))
    if (linked) return linked
  }
  const cos = Math.cos(number(zone.lat) * Math.PI / 180)
  let nearest = null, distance = Infinity
  plants.forEach(plant => {
    const d = Math.hypot((Number(plant.lng) - Number(zone.lng)) * cos, Number(plant.lat) - Number(zone.lat))
    if (d < distance) { nearest = plant; distance = d }
  })
  return nearest
}

function addZone(world, zone, point, target, targetPoint) {
  const heat = clamp(number(zone.heat), 0, 100), color = riskColor(zone)
  const radius = clamp(Math.sqrt(Math.max(0.5, number(zone.areaKm2, 3))) * 1.6, 2.6, 8)
  const height = 0.25 + heat / 100 * 2.4
  const shape = new THREE.Shape(), points = []
  for (let i = 0; i < 6; i++) {
    const angle = i / 6 * Math.PI * 2 + 0.18, r = radius * (i % 2 ? 0.88 : 1)
    const x = Math.cos(angle) * r, y = Math.sin(angle) * r
    if (i) shape.lineTo(x, y); else shape.moveTo(x, y)
    points.push(new THREE.Vector3(point.x + x, height + 0.12, point.z - y))
  }
  shape.closePath()
  const geometry = new THREE.ExtrudeGeometry(shape, { depth: height, bevelEnabled: false, steps: 1 })
  geometry.rotateX(-Math.PI / 2)
  const mesh = new THREE.Mesh(geometry, new THREE.MeshStandardMaterial({ color, emissive: color, emissiveIntensity: 0.45, transparent: true, opacity: 0.17, depthWrite: false, roughness: 0.8 }))
  mesh.position.set(point.x, 0.1, point.z)
  mesh.userData.__pickMeta = { kind: 'zone', id: zone.id, zone }
  const stage = new THREE.Group(); world.zones.add(stage); stage.add(mesh)
  const outline = addLoop(stage, points, color, 0.65)
  const warningRing = new THREE.Mesh(new THREE.RingGeometry(radius * 0.88, radius, 48), new THREE.MeshBasicMaterial({ color: 0xf04b43, transparent: true, opacity: 0, side: THREE.DoubleSide, depthWrite: false }))
  warningRing.rotation.x = -Math.PI / 2; warningRing.position.set(point.x, 0.18, point.z); stage.add(warningRing)
  world.riskRings.push({ ring: warningRing, radius, phase: t293d04HashUnit(zone.id ?? zone.name ?? `${point.x},${point.z}`) * Math.PI * 2 })
  const labelAnchor = point.clone().add(new THREE.Vector3(0, height + 1.1, 0))
  world.zonesRisk.push({ mesh, outline, color, labelAnchor, baseHeight: height })
  if (target && targetPoint) {
    const from = point.clone(); from.y = height + 0.3
    const to = targetPoint.clone(); to.y = 1.3
    const middle = from.clone().lerp(to, 0.5); middle.y += clamp(from.distanceTo(to) * 0.2, 5, 17)
    world.pendingFlows.push(() => addEffect(world, WaterEffects.createFlowPipe([from, middle, to].map(point => point.toArray()), { radius: 0.09, color, arrowColor: P.lineWaterArrow, speed: 0.8 }), 'flow', world.flows).mesh)
  }
  world.selectableLabels.push({ id: 'zone-' + zone.id, html: escapeHtml(zone.name) + '<small>' + escapeHtml(zone.grade || '') + ' · ' + heat.toFixed(0) + '</small>', anchor: world.zonesRisk.at(-1).labelAnchor, priority: 3, cls: 'city3d-zone-label', meta: { kind: 'zone', zone } })
  return stage
}

function createStormBands(world, lowGpu) {
  const group = new THREE.Group(); group.name = 'suzhou-storm-rain-bands'; world.shells.add(group)
  const material = new THREE.MeshStandardMaterial({ color: 0x2c3e52, transparent: true, opacity: 0.42, roughness: 1, metalness: 0, depthWrite: false })
  const cloudGeometry = new THREE.SphereGeometry(1, lowGpu ? 8 : 12, lowGpu ? 6 : 8)
  const bands = []
  for (let i = 0; i < 4; i++) {
    const cloud = new THREE.Group(); cloud.position.set(-58 + i * 36, 29 + (i % 2) * 3, -34 + i * 18)
    for (let puff = 0; puff < 5; puff++) { const mesh = new THREE.Mesh(cloudGeometry, material); mesh.position.set((puff - 2) * 2.8, (puff % 2) * 0.55, Math.sin(puff) * 1.2); mesh.scale.set(3.8, 1.1, 2.0); cloud.add(mesh) }
    group.add(cloud); bands.push(cloud)
  }
  world.stormBands = { group, bands, update(time, rain) {
    group.visible = rain > 0.12
    bands.forEach((band, i) => { band.position.x = -68 + ((time * (3 + rain * 9) + i * 37) % 150); band.position.y = 27 + (i % 2) * 3 + rain * 2; band.visible = rain > 0.12 })
    material.opacity = 0.2 + rain * 0.34
  } }
  return group
}

function visibleLabels(world, layers) {
  const selected = world.selectedLabel && (layers.zones || world.selectedLabel.meta.kind !== 'zone') ? [world.selectedLabel] : []
  const overview = world.labels.filter(label => label.cls === 'city3d-plant-label' || (label.cls === 'city3d-water-label' && /^water-(taihu|yangcheng|jinji)$/.test(label.id)))
  return [...overview.slice(0, 11), ...selected].slice(0, 12)
}

function addEvent(world, event, point) {
  const effect = addEffect(world, WaterEffects.createBeaconRing({ radius: 1.45, height: 5.5, color: P.fault }), 'event', world.events)
  effect.group.position.copy(point); effect.group.position.y = 0.3
  effect.group.userData.__pickMeta = { kind: 'event', id: event.id, event }
  effect.group.userData.eventSeverity = number(event.severity ?? event.level ?? event.priority)
  world.topEvents = world.events.children.slice().sort((a, b) => b.userData.eventSeverity - a.userData.eventSeverity).slice(0, 2)
  world.selectableLabels.push({ id: 'event-' + event.id, html: escapeHtml(event.title || '关联事件'), anchor: point.clone().add(new THREE.Vector3(0, 2.6, 0)), priority: 10, cls: 'city3d-event-label', meta: { kind: 'event', event } })
  return effect.group
}

function currentReplay(replay) {
  if (!replay || replay.active === false || replay.enabled === false) return null
  if (replay.frame && typeof replay.frame === 'object') return replay.frame
  if (Array.isArray(replay.frames)) {
    const index = number(replay.frameIndex ?? replay.index ?? (typeof replay.frame === 'number' ? replay.frame : undefined), -1)
    return index >= 0 ? replay.frames[index] || null : null
  }
  return replay.rain != null || replay.over || replay.warn ? replay : null
}

function replayMarkers(replay, frame) {
  if (!frame) return EMPTY
  const points = Array.isArray(replay?.points) ? replay.points : EMPTY
  const seen = new Set(), markers = []
  for (const [key, color] of [['over', P.fault], ['warn', P.idle]]) {
    const list = Array.isArray(frame[key]) ? frame[key] : EMPTY
    list.forEach(value => {
      const point = typeof value === 'object' ? value : points[value]
      const id = point?.id ?? String(point?.lng) + ',' + String(point?.lat)
      if (!validPoint(point) || seen.has(id)) return
      seen.add(id); markers.push({ point, color })
    })
  }
  return markers
}

function buildWorld(engine, data, choosePlant, controlsRef, onProgress, onError) {
  const world = { t293d04LowGpu: engine.lowGpu, base: new THREE.Group(), shells: new THREE.Group(), plants: new THREE.Group(), zones: new THREE.Group(), flows: new THREE.Group(), events: new THREE.Group(), replay: new THREE.Group(), effects: [], labels: [], selectableLabels: [], plantRings: [], plantLoads: [], zonesRisk: [], riskRings: [], pendingFlows: [], topEvents: [], stormWarnings: false, selectedLabel: null, frame: null }
  world.base.name = 'city-water-sandtable'
  world.base.add(world.shells, world.plants, world.zones, world.flows, world.events, world.replay)
  engine.root.add(world.base)
  const plants = data.plants.filter(validPoint), zones = data.zones.filter(validPoint)
  const project = createCityProjector([...plants, ...zones, ...data.events.filter(validPoint)])
  world.project = project
  const positions = plants.map(project)
  addBoard(world, engine.lowGpu)
  const eventCounts = new Map()
  data.events.forEach(event => { if (event.plantName) eventCounts.set(event.plantName, (eventCounts.get(event.plantName) || 0) + 1) })
  const tasks = [
    { name: '湖泊与运河水面', priority: 0, build: () => addWater(world) },
    { name: '城市供排水主干水网', priority: 1, build: () => {
      const network = createWaterNetworkMesh({
        THREE, canal: CANAL, lowGpu: engine.lowGpu,
        colors: { canal: P.effluent, supply: P.lineWater, intercept: P.lineChem },
        plants: plants.map((plant, index) => ({ plant, position: positions[index] })),
      })
      if (!network) return null
      world.network = addEffect(world, network, 'network', world.flows)
      return network.group
    } },
    { name: '全城雨幕与移动雨带', priority: 1, build: () => { createStormBands(world, engine.lowGpu); world.rain = addEffect(world, WaterEffects.createRainField({ count: engine.lowGpu ? 72 : 720, area: [148, 118], height: 34, color: 0x6b9abd }), 'rain', world.replay); world.rain.points.visible = false; return world.stormBands.group } },
    { name: '城市暴雨氛围', priority: 1, build: () => { world.weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [150, 120], height: 38, count: engine.lowGpu ? 72 : 720 }) || null; return world.weather?.group || null } },
    ...plants.map((plant, index) => ({ name: '污水厂与厂牌 ' + (index + 1) + '/' + plants.length, priority: 1, build: () => { const count = eventCounts.get(plant.name) || (plant.shortName ? eventCounts.get(plant.shortName) : 0) || 0; return addPlant(world, plant, positions[index], choosePlant, count) } })),
    { name: '城市道路与生态绿地', priority: 1, build: () => { t293d04AddCityInfrastructure(world, engine.lowGpu); return world.shells.children.find(child => child.name === 't293d04-city-infrastructure') } },
    { name: '城市分区建筑群', priority: 2, build: () => addBuildings(world, positions, engine.lowGpu) },
    ...zones.map(zone => ({ name: '内涝热力 ' + (zone.name || zone.id), priority: 2, build: () => { const target = nearestPlant(zone, plants); return addZone(world, zone, project(zone), target, target ? project(target) : null) } })),
    ...zones.map((zone, i) => ({ name: '片区水网流光 ' + (i + 1), priority: 3, build: () => world.pendingFlows.shift()?.() || null })),
    ...positions.slice(0, -1).map((point, i) => ({ name: '厂间转输流光 ' + (i + 1), priority: 3, build: () => {
      const from = point.clone().setY(2.5), to = positions[i + 1].clone().setY(2.5), middle = from.clone().lerp(to, 0.5)
      middle.y += clamp(from.distanceTo(to) * 0.22, 6, 20)
      const effect = addEffect(world, WaterEffects.createFlowPipe([from, middle, to].map(point => point.toArray()), { radius: 0.13, color: P.cyan, arrowColor: P.white, speed: 1.1 }), 'transfer', world.flows)
      effect.mesh.visible = false; return effect.mesh
    } })),
    { name: '关联事件标记', priority: 2, build: () => { data.events.filter(validPoint).forEach(event => addEvent(world, event, project(event))); return null } },
  ]
  // Replay particles are added after the initial basin frame.
  world.loader = engine.mountProgressive(tasks, { root: world.base, onePerFrame: true, onProgress: progress => {
    if (world.disposed) return
    const moved = progress.pct >= 1 || world.lastUiProgress == null || progress.pct - world.lastUiProgress >= 0.08
    if (moved) { world.lastUiProgress = progress.pct; onProgress(progress); const controls = controlsRef.current; engine.setLabels(visibleLabels(world, controls.layers)) }
    engine.markActive(500)
  }, onError, onDone: () => { if (!world.disposed) { engine.refreshShadow(); engine.markActive() } } })
  return world
}

export default function CitySandtable3D({ plants = EMPTY, zones = EMPTY, events = EMPTY, replay, selectedPlantId, onSelectPlant, onEnterPlant }) {
  const [activeView, setActiveView] = useState('all')
  const [shellAlpha, setShellAlpha] = useState(0.23)
  const [layers, setLayers] = useState({ shells: true, flows: true, zones: true })
  const [localPlantId, setLocalPlantId] = useState(null)
  const [engine, setEngine] = useState(null)
  const [sceneError, setSceneError] = useState('')
  const [hoverText, setHoverText] = useState('')
  const [selectedMeta, setSelectedMeta] = useState(null)
  const [hoveredMeta, setHoveredMeta] = useState(null)
  const [loadProgress, setLoadProgress] = useState(0)
  const [theme, setTheme] = useState(() => { try { return sessionStorage.getItem('sw-platform:twin3d-theme:v1') === 'night' ? 'night' : 'day' } catch { return 'day' } })
  const storm = useStormSim()
  const worldRef = useRef(null), callbacks = useRef(null), controlsRef = useRef(null)
  callbacks.current = { onSelectPlant, onEnterPlant }
  const data = useMemo(() => ({ plants: Array.isArray(plants) ? plants : EMPTY, zones: Array.isArray(zones) ? zones : EMPTY, events: Array.isArray(events) ? events : EMPTY }), [plants, zones, events])
  const activeId = selectedPlantId === undefined ? localPlantId : selectedPlantId
  const selected = data.plants.find(plant => sameId(plant.id, activeId))
  const detailMeta = [hoveredMeta, selectedMeta].find(meta => meta?.kind === 'zone' || meta?.kind === 'event') || null
  const frame = currentReplay(replay)
  controlsRef.current = { layers, shellAlpha, activeId, frame, replay, storm }

  const choosePlant = useCallback(plant => { setSelectedMeta(null); setHoveredMeta(null); setLocalPlantId(plant.id); callbacks.current?.onSelectPlant?.(plant) }, [])
  const engineOpts = useMemo(() => ({
    fov: 39, near: 0.2, far: 900, background: CITY_THEMES[theme].background, shadowRadius: 100,
    onSelect: meta => { setSelectedMeta(meta || null); if (meta?.kind === 'plant' && meta.plant) choosePlant(meta.plant) },
    onHover: meta => {
      setHoveredMeta(meta || null)
      if (meta?.kind === 'plant') setHoverText((meta.plant.shortName || meta.plant.name) + ' · 点击查看厂站')
      else if (meta?.kind === 'zone') setHoverText(meta.zone.name + ' · 风险评分 ' + number(meta.zone.heat).toFixed(0))
      else if (meta?.kind === 'event') setHoverText((meta.event.title || '关联事件') + (meta.event.plantName ? ' · ' + meta.event.plantName : ''))
      else setHoverText('')
    },
  }), [choosePlant, theme])
  const onEngineReady = useCallback(next => { setEngine(next); return () => { worldRef.current = null } }, [])

  useEffect(() => {
    const changeTheme = event => {
      const incoming = event?.detail?.theme || event?.detail?.mode || event?.detail || 'day'
      setTheme(/night|dark|夜/i.test(String(incoming)) ? 'night' : 'day')
    }
    window.addEventListener(CITY_THEME_EVENT, changeTheme)
    return () => window.removeEventListener(CITY_THEME_EVENT, changeTheme)
  }, [])

  useEffect(() => {
    if (!engine) return
    const palette = CITY_THEMES[theme]
    engine.renderer.setClearColor(palette.background, 1); engine.scene.background = new THREE.Color(palette.background)
    engine.scene.traverse(object => { if (object.isAmbientLight || object.isHemisphereLight) object.intensity = palette.ambient; else if (object.isDirectionalLight) object.intensity = palette.sun })
    engine.markActive()
  }, [engine, theme])

  useEffect(() => { engine?.markActive?.(1500) }, [engine, storm.state?.rainMmH, storm.state?.durationH])

  useEffect(() => {
    if (!engine) return undefined
    let world, tourHost, previousTourHost
    try {
      setLoadProgress(0)
      world = buildWorld(engine, data, choosePlant, controlsRef, setLoadProgress, error => setSceneError(error?.message || '沙盘细节加载失败'))
      worldRef.current = world
      previousTourHost = window.__tw3dActiveTourHost
      tourHost = { element: engine.host, engine, scene: world.base, labels: world.labels, views: VIEWS, goView: key => engine.goView(key), focus: (point, distance) => engine.focus?.(point, distance) }
      window.__tw3dActiveTourHost = tourHost
      const options = controlsRef.current
      world.shells.visible = options.layers.shells; world.flows.visible = options.layers.flows; world.zones.visible = options.layers.zones
      engine.setShellOpacity(options.shellAlpha)
      engine.setLabels(visibleLabels(world, options.layers))
      engine.goView(activeView, true)
      engine.refreshShadow()
      let lastTick = engine.t || 0, lastWater = engine.t || 0, lastStormLabel = false
      engine.setTick(t => {
        const dt = t - lastTick, moving = engine._controlsMoving || engine.animations?.length
        if (dt < (engine.lowGpu || moving ? 1 / 15 : 1 / 30)) return
        lastTick = t
        const sim = controlsRef.current.storm?.hydraulics || {}
        const rain = Math.max(clamp(number(sim.rainIntensity), 0, 1), world.replayRain || 0)
        const boost = Math.max(0, number(sim.dispatch?.plantLoadBoostPct))
        const storming = rain >= 0.5
        world.t293d04BuildingLod?.update(engine.camera, engine.controls.target)
        const stormTier = rain <= 0.005 ? 0 : rain < 0.16 ? 1 : rain < 0.34 ? 2 : rain < 0.54 ? 3 : rain < 0.76 ? 4 : 5
        const warningLabels = stormTier >= 3
        if (warningLabels !== lastStormLabel) { lastStormLabel = warningLabels; world.stormWarnings = warningLabels; engine.setLabels(visibleLabels(world, controlsRef.current.layers)) }
        const waterDue = t - lastWater >= (engine.lowGpu || moving ? 1 / 8 : 1 / 15)
        for (const { effect, kind } of world.effects) {
          if (kind === 'water') { if (waterDue) effect.update(t, dt); effect.setLevel?.(0.13 + rain * 0.34); effect.setColor?.(rain > 0.42 ? 0x5bb7d4 : 0x5bbed2) }
          else if (kind === 'flow') { if (controlsRef.current.layers.flows) effect.update(dt * (1 + boost / 100 + rain)) }
          else if (kind === 'network') { if (controlsRef.current.layers.flows) effect.update(t, rain) }
          else if (kind === 'transfer') { effect.mesh.visible = !!sim.dispatch?.transferActive; if (effect.mesh.visible && controlsRef.current.layers.flows) effect.update(dt * (1 + rain * 2 + boost / 40)) }
          else if (kind === 'rain') effect.update(dt, world.rainIntensity || 0)
          else effect.update(t, true)
        }
        world.rainIntensity = rain
        if (world.rain) world.rain.points.visible = rain > 0
        if (waterDue) lastWater = t
        world.plantLoads.forEach(({ bar, base }) => { const load = clamp(base + boost, 0, 150); bar.scale.x = 0.35 + load / 100; bar.material.color.set(load > 90 ? P.fault : P.cyan); bar.material.emissive.set(load > 90 ? P.fault : P.cyan); bar.material.emissiveIntensity = load > 90 ? 0.8 + 0.35 * Math.sin(t * 4) : 0.35 })
        world.plantRings.forEach(({ plant, effect, color }) => { const load = world.plantLoads.find(item => sameId(item.plant.id, plant.id)); effect.setColor(load && load.base + boost > 90 ? P.fault : sameId(plant.id, controlsRef.current.activeId) ? P.sel : color) })
        world.zonesRisk.forEach(({ mesh, outline, color, labelAnchor, baseHeight }) => { const rise = storming ? 0.9 + rain * 1.4 : 0; mesh.scale.y = 1 + rise / baseHeight; outline.position.y = rise; outline.material.color.set(storming ? P.fault : color); labelAnchor.y = baseHeight + 1.1 + rise; mesh.material.color.set(storming ? P.fault : color); mesh.material.emissive.set(storming ? P.fault : color); mesh.material.emissiveIntensity = storming ? 0.7 + 0.3 * Math.sin(t * 4) : 0.45 })
        world.riskRings.forEach(({ ring, phase }) => { const pulse = (Math.sin(t * (2 + stormTier) + phase) + 1) / 2; ring.visible = stormTier >= 2; ring.scale.setScalar(1 + pulse * (0.18 + stormTier * 0.055)); ring.material.opacity = ring.visible ? 0.18 + pulse * 0.46 : 0 })
        world.events.children.forEach(marker => { marker.visible = stormTier < 5 || world.topEvents.includes(marker) })
        world.stormBands?.update(t, rain)
        world.weather?.update?.(t, dt, rain)
      })
      setSceneError('')
    } catch (error) {
      if (world) disposeWorld(world)
      worldRef.current = null
      setSceneError(error?.message || '沙盘装配失败')
    }
    return () => {
      world?.loader?.cancel(); engine.setTick(null); engine.setLabels([])
      if (tourHost && window.__tw3dActiveTourHost === tourHost) window.__tw3dActiveTourHost = previousTourHost
      if (world && worldRef.current === world) { disposeWorld(world); worldRef.current = null }
    }
    // View changes are handled by TwinCanvas; data refresh preserves the current view.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [engine, data, choosePlant])

  useEffect(() => {
    const world = worldRef.current
    if (!engine || !world) return
    world.shells.visible = layers.shells; world.flows.visible = layers.flows; world.zones.visible = layers.zones
    engine.setLabels(visibleLabels(world, layers))
    engine.markActive()
  }, [engine, data, layers])

  useEffect(() => {
    const world = worldRef.current
    if (!engine || !world) return
    world.selectedLabel = world.selectableLabels.find(label => label.meta.kind === detailMeta?.kind && sameId(label.meta[detailMeta.kind]?.id, detailMeta[detailMeta.kind]?.id)) || null
    engine.setLabels(visibleLabels(world, layers))
    engine.markActive()
  }, [engine, data, detailMeta, layers, loadProgress])

  useEffect(() => {
    const world = worldRef.current
    if (!world || !engine) return
    for (const { plant, effect, color } of world.plantRings) effect.setColor(sameId(plant.id, activeId) ? P.sel : color)
    engine.markActive()
  }, [activeId, engine, data])

  useEffect(() => {
    const world = worldRef.current
    if (!world || !engine) return undefined
    const effects = []
    world.replayRain = frame ? clamp(number(frame.rain) / 20, 0, 1) : 0
    for (const { point, color } of replayMarkers(replay, frame)) {
      const effect = addEffect(world, createPulseRing(1.15, color), 'replay', world.replay)
      effect.group.position.copy(world.project(point)); effect.group.position.y = 0.25
      effects.push(effect)
    }
    engine.markActive()
    return () => {
      const removed = new Set(effects)
      world.effects = world.effects.filter(item => !removed.has(item.effect))
      effects.forEach(effect => { effect.group.removeFromParent(); effect.dispose() })
    }
  }, [engine, data, replay, frame])

  const toggleLayer = key => setLayers(current => ({ ...current, [key]: !current[key] }))
  const missing = data.plants.filter(plant => !validPoint(plant)).length
  const legend = <div className="city3d-legend">
    <span><i className="city3d-key plant" />真实厂站</span><span><i className="city3d-key event" />关联事件</span>
    <span><i className="city3d-key heat" />内涝热力 0—100</span>
  </div>
  const extraTools = <div className="city3d-tools">
    {[[ 'shells', '城市白模' ], [ 'flows', '收集飞线' ], [ 'zones', '热力浮台' ]].map(([key, label]) => <button type="button" key={key} aria-pressed={layers[key]} className={layers[key] ? 'on' : ''} onClick={() => toggleLayer(key)}>{label}</button>)}
  </div>

  return <div className="city3d-stage" data-theme={theme}>
    <TwinCanvas introScene="city" className="city3d-canvas" engineOpts={engineOpts} views={VIEWS} activeView={activeView} onView={setActiveView}
      shellAlpha={shellAlpha} onShellAlpha={setShellAlpha} onEngineReady={onEngineReady} extraTools={extraTools}
      legend={legend} hoverText={hoverText} error={sceneError || undefined} loadProgress={loadProgress}>
      <div className="city3d-storm-dock" data-blockers=""><StormSimBar scope="city" compact /></div>
      <div className="city3d-caption" data-blockers=""><span>SUZHOU WATER DIGITAL TWIN</span><b>厂 · 站 · 网 · 河</b><small>城市级三维水务沙盘</small></div>
      <div className="city3d-compass" aria-label="北向"><span>N</span><i>▲</i></div>
      <div className="city3d-note" data-blockers="">水系与白模为示意景观 · 厂区按真实点位映射<br />收集与厂间飞线为调度示意，非实测管网拓扑 · 缺少负荷数据时按 60% 推演基准{missing > 0 && <span> · {missing} 座厂站待补充坐标</span>}</div>
      {!data.plants.length && <div className="city3d-empty" role="status">暂无厂站数据<span>水网景观已就绪，等待集团厂站信息</span></div>}
      {detailMeta ? <aside className="city3d-selection" data-blockers="" aria-label="片区与事件详情">
        <span className="city3d-selection-tag">{detailMeta.kind === 'zone' ? '片区风险' : '关联事件'}</span>
        <strong>{detailMeta.zone?.name || detailMeta.event?.title || '关联事件'}</strong>
        <div><small>{detailMeta.kind === 'zone' ? '风险评分' : '关联厂站'}</small><b>{detailMeta.kind === 'zone' ? number(detailMeta.zone.heat).toFixed(0) + ' / 100' : detailMeta.event?.plantName || '全市水务'}</b></div>
        <button type="button" className="city3d-enter" onClick={() => { setSelectedMeta(null); setHoveredMeta(null) }}>关闭详情</button>
      </aside> : selected && <aside className="city3d-selection" data-blockers="" aria-label="已选厂站详情">
        <span className="city3d-selection-tag">已选厂站</span><strong>{selected.name || selected.shortName}</strong>
        <div><small>设计规模</small><b>{selected.capacity == null ? '—' : number(selected.capacity).toLocaleString('zh-CN')}<em>万m³/d</em></b></div>
        <div><small>暴雨负荷增幅</small><b>+{number(storm.hydraulics?.dispatch?.plantLoadBoostPct).toFixed(1)}<em>%</em></b></div>
        <button type="button" className="city3d-enter" disabled={!onEnterPlant} onClick={() => callbacks.current?.onEnterPlant?.(selected)}>进入厂级三维孪生 ›</button>
      </aside>}
      {frame && <div className="city3d-replay" role="status" data-blockers=""><i />回放 {frame.t || ''}<span>降雨 {number(frame.rain).toFixed(1)} mm</span><span>超限 {Array.isArray(frame.over) ? frame.over.length : 0}</span></div>}
    </TwinCanvas>
  </div>
}
