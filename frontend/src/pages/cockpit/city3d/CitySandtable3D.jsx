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

function eventColor(event) {
  const kind = String(event.eventType || '').toLowerCase()
  if (/fault|alarm|incident|故障|报警|告警/.test(kind)) return P.fault
  if (/flood|rain|overflow|warn|涝|雨|溢|预警/.test(kind)) return P.heat
  return P.lineChem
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

function disposeWorld(world) {
  world.disposed = true
  cancelAnimationFrame(world.startFrame)
  world.loader?.cancel()
  world.weather?.dispose?.()
  world.effects.forEach(({ effect }) => { (effect.mesh || effect.group || effect.points)?.removeFromParent(); effect.dispose() })
  const geometries = new Set(), materials = new Set(), textures = new Set()
  world.base.traverse(object => {
    if (object.geometry) geometries.add(object.geometry)
    for (const material of [object.material].flat().filter(Boolean)) {
      materials.add(material)
      for (const value of Object.values(material)) if (value?.isTexture) textures.add(value)
    }
  })
  geometries.forEach(geometry => geometry.dispose())
  materials.forEach(material => material.dispose())
  textures.forEach(texture => texture.dispose())
  world.base.removeFromParent()
}

function addBoard(world) {
  const body = new PartBuilder()
  const material = new THREE.MeshStandardMaterial({ color: P.groundPlate, metalness: 0.42, roughness: 0.7, emissive: P.navy, emissiveIntensity: 0.12 })
  body.box(150, 2.2, 120, 0, -2.2, 0, material)
  body.build(world.base, { cloneMaterials: false })
  addLoop(world.base, [[-75, 0.04, -60], [75, 0.04, -60], [75, 0.04, 60], [-75, 0.04, 60]].map(p => new THREE.Vector3(...p)), P.cyan, 0.65)
  const grid = []
  for (let x = -70; x <= 70; x += 5) grid.push(x, 0.025, -60, x, 0.025, 60)
  for (let z = -55; z <= 55; z += 5) grid.push(-75, 0.025, z, 75, 0.025, z)
  lineSegments(world.base, grid, P.hoverTint, 0.075)
  const ticks = []
  for (let x = -70; x <= 70; x += 10) ticks.push(x, 0.05, -60, x, 0.05, -58.8, x, 0.05, 60, x, 0.05, 58.8)
  for (let z = -50; z <= 50; z += 10) ticks.push(-75, 0.05, z, -73.8, 0.05, z)
  lineSegments(world.base, ticks, P.cyan, 0.5)
}

// These are schematic water bodies; no map tiles, network assets or measured
// drainage topology are invented. All business positions use createCityProjector.
const LAKES = [
  { id: 'taihu', name: '太湖', x: -62, z: 24, width: 25, depth: 64, angle: -0.12 },
  { id: 'yangcheng', name: '阳澄湖', x: 48, z: -36, width: 30, depth: 24, angle: 0.18 },
  { id: 'jinji', name: '金鸡湖', x: 43, z: 7, width: 19, depth: 23, angle: -0.13 },
]
const CANAL = [[-18, -60], [-14, -38], [-17, -18], [-10, 4], [-14, 24], [-5, 44], [-2, 60]]

function addWater(world) {
  const layer = new THREE.Group(); world.base.add(layer)
  LAKES.forEach(lake => {
    const effect = addEffect(world, WaterEffects.createWaterSurface({ width: lake.width, depth: lake.depth, color: P.clarified, opacity: 0.78, waveAmp: 0.08, segX: 18, segZ: 24 }), 'water', layer)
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
    const water = addEffect(world, WaterEffects.createWaterSurface({ width: 2.8, depth: length + 0.6, color: P.effluent, opacity: 0.7, waveAmp: 0.035, segX: 4, segZ: 12 }), 'water', layer)
    water.mesh.position.set((x0 + x1) / 2, 0.12, (z0 + z1) / 2)
    water.mesh.rotation.y = Math.atan2(x1 - x0, z1 - z0)
  }
  world.labels.push({ id: 'grand-canal', html: '京杭大运河', anchor: new THREE.Vector3(-13, 0.8, -30), priority: 1, cls: 'city3d-water-label' })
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

function addBuildings(world, plantPositions, limit = 18) {
  const random = world.buildingRandom ||= randomSource(260018)
  const builder = new PartBuilder(), unit = new THREE.BoxGeometry(1, 1, 1), layer = new THREE.Group(); world.shells.add(layer)
  const material = new THREE.MeshStandardMaterial({ color: P.glass, emissive: P.bGlassGlow, emissiveIntensity: 0.18, metalness: 0.16, roughness: 0.55, transparent: true, opacity: 0.23, depthWrite: false })
  const edges = [], occupied = world.buildingOccupied ||= []
  const cornerPairs = [[0, 1], [1, 2], [2, 3], [3, 0], [4, 5], [5, 6], [6, 7], [7, 4], [0, 4], [1, 5], [2, 6], [3, 7]]
  let count = 0
  for (let attempt = 0; count < limit && attempt < 3000; attempt++) {
    const x = -68 + random() * 136, z = -53 + random() * 106
    const width = 1.15 + random() * 2.3, depth = 1.25 + random() * 2.2
    const height = 1.8 + random() ** 2 * 9.5 + (Math.abs(x) < 30 && Math.abs(z) < 24 ? 2.4 : 0)
    if (insideWater(x, z, 1.9) || plantPositions.some(p => Math.hypot(x - p.x, z - p.z) < 6)) continue
    if (occupied.some(p => Math.abs(x - p.x) < (width + p.width) / 2 + 0.7 && Math.abs(z - p.z) < (depth + p.depth) / 2 + 0.7)) continue
    if (Math.abs(z + 12) < 1.8 || Math.abs(x - 23) < 1.6) continue
    occupied.push({ x, z, width, depth })
    builder.add(unit, material, x, height / 2 + 0.07, z, 0, 0, 0, width, height, depth)
    const corners = [[-1, -1, -1], [1, -1, -1], [1, -1, 1], [-1, -1, 1], [-1, 1, -1], [1, 1, -1], [1, 1, 1], [-1, 1, 1]]
      .map(([cx, cy, cz]) => [x + cx * width / 2, 0.07 + (cy + 1) * height / 2, z + cz * depth / 2])
    cornerPairs.forEach(([a, b]) => edges.push(...corners[a], ...corners[b]))
    count++
  }
  unit.dispose()
  builder.build(layer, { cloneMaterials: false, shadow: false }).forEach(mesh => { mesh.userData.shell = true })
  lineSegments(layer, edges, P.hoverTint, 0.25)
  world.shells.userData.buildingCount = occupied.length
  return layer
}

function addPlant(world, plant, point, choosePlant, eventCount) {
  const group = new THREE.Group(), builder = new PartBuilder()
  const scale = clamp(0.8 + Math.sqrt(Math.max(0, number(plant.capacity))) * 0.095, 0.82, 1.55)
  group.position.copy(point); group.position.y = 0.22; group.scale.setScalar(scale)
  group.userData.__pickMeta = { kind: 'plant', id: plant.id, plant }
  builder.box(8.2, 0.3, 6.4, 0, 0, 0, M.asphalt)
  // Two circular final clarifiers with exposed water, central piers and scraper bridges.
  for (const z of [-1.5, 1.5]) {
    builder.cyl(1.25, 0.6, -2.1, 0.6, z, M.concreteLight, 28)
    builder.cyl(1.08, 0.05, -2.1, 0.93, z, M.waterClear, 28)
    builder.cyl(0.13, 0.68, -2.1, 1.08, z, M.steel, 12)
    builder.box(2.6, 0.1, 0.18, -2.1, 1.35, z, M.railing)
  }
  // Rectangular biological tank: open cells rather than a solid colored cuboid.
  builder.box(2.9, 0.16, 3.5, 0.6, 0.34, -0.9, M.concrete)
  for (const x of [-0.9, 0.6, 2.1]) builder.box(0.13, 0.8, 3.5, x, 0.4, -0.9, M.concreteLight)
  for (const z of [-2.65, 0.85]) builder.box(3.1, 0.8, 0.13, 0.6, 0.4, z, M.concreteLight)
  builder.box(2.7, 0.04, 3.25, 0.6, 0.89, -0.9, M.waterMixed)
  builder.box(1.6, 1.65, 3.6, 3.05, 0.3, -0.65, M.wallPanel)
  builder.box(1.8, 0.16, 3.8, 3.05, 1.95, -0.65, M.roof)
  builder.box(2.8, 1.15, 1.6, 0.7, 0.3, 2, M.white)
  builder.box(3, 0.16, 1.8, 0.7, 1.45, 2, M.roofLight || M.roof)
  builder.box(0.04, 0.5, 2.6, 3.88, 1, -0.65, M.glassTint)
  builder.build(group, { shadow: false })
  const measured = plant.loadPct ?? plant.loadRatePct ?? plant.loadRate ?? plant.load
  const flow = plant.flow ?? plant.inflow
  const loadBase = clamp(number(measured, flow != null && number(plant.capacity) > 0 ? number(flow) / number(plant.capacity) * 100 : 60), 0, 150)
  const loadBar = new THREE.Mesh(new THREE.BoxGeometry(0.65, 1, 0.65), new THREE.MeshStandardMaterial({ color: P.cyan, emissive: P.cyan, emissiveIntensity: 0.55 }))
  loadBar.position.set(3.2, 2.35, 2.7); loadBar.scale.y = 0.01; group.add(loadBar)
  world.plants.add(group)
  world.plantLoads.push({ plant, bar: loadBar, base: loadBase, measured: measured != null || plant.flow != null || plant.inflow != null })
  const color = eventCount ? P.heat : P.cyan
  // Ring colors encode only known linked-event presence, never fabricated running status.
  const ring = addEffect(world, WaterEffects.createBeaconRing({ radius: 5.2 * scale, height: 0.45, color }), 'plant-ring', world.plants)
  ring.group.position.copy(point); ring.group.position.y = 0.2
  const stage = new THREE.Group(); world.plants.add(stage); stage.add(group, ring.group)
  world.plantRings.push({ plant, effect: ring, color })
  world.labels.push({
    id: 'plant-' + plant.id,
    html: '<span class="city3d-label-dot"></span><b>' + escapeHtml(plant.shortName || plant.name || '未命名厂站') + '</b>',
    anchor: point.clone().add(new THREE.Vector3(0, 5.6 * scale, 0)), priority: 20,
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
  world.zonesRisk.push({ mesh, outline, color, labelAnchor: point.clone().add(new THREE.Vector3(0, height + 1.1, 0)), baseHeight: height })
  if (target && targetPoint) {
    const from = point.clone(); from.y = height + 0.3
    const to = targetPoint.clone(); to.y = 1.3
    const middle = from.clone().lerp(to, 0.5); middle.y += clamp(from.distanceTo(to) * 0.2, 5, 17)
    world.pendingFlows.push(() => addEffect(world, WaterEffects.createFlowPipe([from, middle, to].map(point => point.toArray()), { radius: 0.09, color, arrowColor: P.lineWaterArrow, speed: 0.8 }), 'flow', world.flows).mesh)
  }
  world.labels.push({ id: 'zone-' + zone.id, html: escapeHtml(zone.name) + '<small>' + escapeHtml(zone.grade || '') + ' · ' + heat.toFixed(0) + '</small>', anchor: world.zonesRisk.at(-1).labelAnchor, priority: 3, cls: 'city3d-zone-label' })
  return stage
}

function addEvent(world, event, point) {
  const effect = addEffect(world, WaterEffects.createBeaconRing({ radius: 1.45, height: 7.5, color: eventColor(event) }), 'event', world.events)
  effect.group.position.copy(point); effect.group.position.y = 0.3
  effect.group.userData.__pickMeta = { kind: 'event', id: event.id, event }
  world.labels.push({ id: 'event-' + event.id, html: escapeHtml(event.title || '关联事件'), anchor: point.clone().add(new THREE.Vector3(0, 9.2, 0)), priority: 10, cls: 'city3d-event-label' })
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
  const world = { base: new THREE.Group(), shells: new THREE.Group(), plants: new THREE.Group(), zones: new THREE.Group(), flows: new THREE.Group(), events: new THREE.Group(), replay: new THREE.Group(), effects: [], labels: [], plantRings: [], plantLoads: [], zonesRisk: [], pendingFlows: [], frame: null }
  world.base.name = 'city-water-sandtable'
  world.base.add(world.shells, world.plants, world.zones, world.flows, world.events, world.replay)
  engine.root.add(world.base)
  const plants = data.plants.filter(validPoint), zones = data.zones.filter(validPoint)
  const project = createCityProjector([...plants, ...zones, ...data.events.filter(validPoint)])
  world.project = project
  const positions = plants.map(project)
  addBoard(world)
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
      world.labels.push(...network.labels)
      return network.group
    } },
    { name: '城市降雨粒子', priority: 1, build: () => { world.rain = addEffect(world, WaterEffects.createRainField({ count: engine.lowGpu ? 100 : 360, area: [148, 118], height: 30, color: P.effluentHi }), 'rain', world.replay); world.rain.points.visible = false; return null } },
    ...plants.map((plant, index) => ({ name: '污水厂与厂牌 ' + (index + 1) + '/' + plants.length, priority: 1, build: () => { const count = eventCounts.get(plant.name) || (plant.shortName ? eventCounts.get(plant.shortName) : 0) || 0; return addPlant(world, plant, positions[index], choosePlant, count) } })),
    ...Array.from({ length: 4 }, (_, index) => ({ name: '城市建筑集群 ' + (index + 1) + '/4', priority: 2, build: () => addBuildings(world, positions) })),
    ...zones.map(zone => ({ name: '内涝热力 ' + (zone.name || zone.id), priority: 2, build: () => { const target = nearestPlant(zone, plants); return addZone(world, zone, project(zone), target, target ? project(target) : null) } })),
    ...zones.map((zone, i) => ({ name: '片区水网流光 ' + (i + 1), priority: 3, build: () => world.pendingFlows.shift()?.() || null })),
    ...positions.slice(0, -1).map((point, i) => ({ name: '厂间转输流光 ' + (i + 1), priority: 3, build: () => {
      const from = point.clone().setY(2.5), to = positions[i + 1].clone().setY(2.5), middle = from.clone().lerp(to, 0.5)
      middle.y += clamp(from.distanceTo(to) * 0.22, 6, 20)
      const effect = addEffect(world, WaterEffects.createFlowPipe([from, middle, to].map(point => point.toArray()), { radius: 0.13, color: P.cyan, arrowColor: P.white, speed: 1.1 }), 'transfer', world.flows)
      effect.mesh.visible = false; return effect.mesh
    } })),
    ...data.events.filter(validPoint).map((event, index) => ({ name: '关联事件 ' + (index + 1) + '/' + data.events.length, priority: 3, build: () => addEvent(world, event, project(event)) })),
    { name: '城市暴雨氛围', priority: 3, build: () => { world.weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [150, 120], height: 34, count: engine.lowGpu ? 180 : 560 }) || null; world.weather?.group?.removeFromParent(); return world.weather?.group || null } },
  ]
  // Replay particles are added after the initial basin frame.
  world.loader = engine.mountProgressive(tasks, { root: world.base, onePerFrame: true, onProgress: progress => {
    if (world.disposed) return
    const moved = progress.pct >= 1 || world.lastUiProgress == null || progress.pct - world.lastUiProgress >= 0.08
    if (moved) { world.lastUiProgress = progress.pct; onProgress(progress); const controls = controlsRef.current; engine.setLabels(world.labels.filter(label => controls.layers.zones || !label.cls.includes('zone'))) }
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
  const [loadProgress, setLoadProgress] = useState(0)
  const storm = useStormSim()
  const worldRef = useRef(null), callbacks = useRef(null), controlsRef = useRef(null)
  callbacks.current = { onSelectPlant, onEnterPlant }
  const data = useMemo(() => ({ plants: Array.isArray(plants) ? plants : EMPTY, zones: Array.isArray(zones) ? zones : EMPTY, events: Array.isArray(events) ? events : EMPTY }), [plants, zones, events])
  const activeId = selectedPlantId === undefined ? localPlantId : selectedPlantId
  const selected = data.plants.find(plant => sameId(plant.id, activeId))
  const frame = currentReplay(replay)
  controlsRef.current = { layers, shellAlpha, activeId, frame, replay, storm }

  const choosePlant = useCallback(plant => { setLocalPlantId(plant.id); callbacks.current?.onSelectPlant?.(plant) }, [])
  const engineOpts = useMemo(() => ({
    fov: 39, near: 0.2, far: 900, background: P.bg, shadowRadius: 100,
    onSelect: meta => { if (meta?.kind === 'plant' && meta.plant) choosePlant(meta.plant) },
    onHover: meta => {
      if (meta?.kind === 'plant') setHoverText((meta.plant.shortName || meta.plant.name) + ' · 点击查看厂站')
      else if (meta?.kind === 'zone') setHoverText(meta.zone.name + ' · 风险评分 ' + number(meta.zone.heat).toFixed(0))
      else if (meta?.kind === 'event') setHoverText((meta.event.title || '关联事件') + (meta.event.plantName ? ' · ' + meta.event.plantName : ''))
      else setHoverText('')
    },
  }), [choosePlant])
  const onEngineReady = useCallback(next => { setEngine(next); return () => { worldRef.current = null } }, [])

  useEffect(() => {
    if (!engine) return undefined
    let world
    try {
      setLoadProgress(0)
      world = buildWorld(engine, data, choosePlant, controlsRef, setLoadProgress, error => setSceneError(error?.message || '沙盘细节加载失败'))
      worldRef.current = world
      const options = controlsRef.current
      world.shells.visible = options.layers.shells; world.flows.visible = options.layers.flows; world.zones.visible = options.layers.zones
      engine.setShellOpacity(options.shellAlpha)
      engine.setLabels(world.labels.filter(label => options.layers.zones || !label.cls.includes('zone')))
      engine.goView(activeView, true)
      engine.refreshShadow()
      let lastTick = engine.t || 0, lastWater = engine.t || 0
      engine.setTick(t => {
        const dt = t - lastTick, moving = engine._controlsMoving || engine.animations?.length
        if (dt < (engine.lowGpu || moving ? 1 / 15 : 1 / 30)) return
        lastTick = t
        const sim = controlsRef.current.storm?.hydraulics || {}
        const rain = Math.max(clamp(number(sim.rainIntensity), 0, 1), world.replayRain || 0)
        const boost = Math.max(0, number(sim.dispatch?.plantLoadBoostPct))
        const storming = rain >= 0.5
        const waterDue = t - lastWater >= (engine.lowGpu || moving ? 1 / 8 : 1 / 15)
        for (const { effect, kind } of world.effects) {
          if (kind === 'water') { if (waterDue) effect.update(t, dt) }
          else if (kind === 'flow') { if (controlsRef.current.layers.flows) effect.update(dt * (1 + boost / 100 + rain)) }
          else if (kind === 'network') { if (controlsRef.current.layers.flows) effect.update(t) }
          else if (kind === 'transfer') { effect.mesh.visible = !!sim.dispatch?.transferActive; if (effect.mesh.visible && controlsRef.current.layers.flows) effect.update(dt * (1 + rain * 2 + boost / 40)) }
          else if (kind === 'rain') effect.update(dt, world.rainIntensity || 0)
          else effect.update(t, true)
        }
        world.rainIntensity = rain
        if (world.rain) world.rain.points.visible = rain > 0
        if (waterDue) lastWater = t
        world.plantLoads.forEach(({ bar, base }) => { const load = clamp(base + boost, 0, 150), height = Math.max(0.02, load / 100 * 5); bar.scale.y = height; bar.position.y = 0.3 + height / 2; bar.material.color.set(load > 90 ? P.fault : P.cyan); bar.material.emissive.set(load > 90 ? P.fault : P.cyan); bar.material.emissiveIntensity = load > 90 ? 0.8 + 0.35 * Math.sin(t * 4) : 0.5 })
        world.plantRings.forEach(({ plant, effect, color }) => { const load = world.plantLoads.find(item => sameId(item.plant.id, plant.id)); effect.setColor(load && load.base + boost > 90 ? P.fault : sameId(plant.id, controlsRef.current.activeId) ? P.sel : color) })
        world.zonesRisk.forEach(({ mesh, outline, color, labelAnchor, baseHeight }) => { const rise = storming ? 0.9 + rain * 1.4 : 0; mesh.scale.y = 1 + rise / baseHeight; outline.position.y = rise; outline.material.color.set(storming ? P.fault : color); labelAnchor.y = baseHeight + 1.1 + rise; mesh.material.color.set(storming ? P.fault : color); mesh.material.emissive.set(storming ? P.fault : color); mesh.material.emissiveIntensity = storming ? 0.7 + 0.3 * Math.sin(t * 4) : 0.45 })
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
      if (world && worldRef.current === world) { disposeWorld(world); worldRef.current = null }
    }
    // View changes are handled by TwinCanvas; data refresh preserves the current view.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [engine, data, choosePlant])

  useEffect(() => {
    const world = worldRef.current
    if (!engine || !world) return
    world.shells.visible = layers.shells; world.flows.visible = layers.flows; world.zones.visible = layers.zones
    engine.setLabels(world.labels.filter(label => layers.zones || !label.cls.includes('zone')))
    engine.markActive()
  }, [engine, data, layers])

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
      const effect = addEffect(world, WaterEffects.createBeaconRing({ radius: 1.15, height: 5.5, color }), 'replay', world.replay)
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

  return <div className="city3d-stage">
    <TwinCanvas introScene="city" className="city3d-canvas" engineOpts={engineOpts} views={VIEWS} activeView={activeView} onView={setActiveView}
      shellAlpha={shellAlpha} onShellAlpha={setShellAlpha} onEngineReady={onEngineReady} extraTools={extraTools}
      legend={legend} hoverText={hoverText} error={sceneError || undefined} loadProgress={loadProgress}>
      <div data-blockers="" style={{ position: 'absolute', left: 0, right: 0, bottom: 52 }}><StormSimBar scope="city" compact /></div>
      <div className="city3d-caption" data-city3d-blocker="true"><span>SUZHOU WATER DIGITAL TWIN</span><b>厂 · 站 · 网 · 河</b><small>城市级三维水务沙盘</small></div>
      <div className="city3d-compass" aria-label="北向"><span>N</span><i>▲</i></div>
      <div className="city3d-note" data-city3d-blocker="true">水系与白模为示意景观 · 厂区按真实点位映射<br />收集与厂间飞线为调度示意，非实测管网拓扑 · 缺少负荷数据时按 60% 推演基准{missing > 0 && <span> · {missing} 座厂站待补充坐标</span>}</div>
      {!data.plants.length && <div className="city3d-empty" role="status">暂无厂站数据<span>水网景观已就绪，等待集团厂站信息</span></div>}
      {selected && <aside className="city3d-selection" data-city3d-blocker="true" aria-label="已选厂站详情">
        <span className="city3d-selection-tag">已选厂站</span><strong>{selected.name || selected.shortName}</strong>
        <div><small>设计规模</small><b>{selected.capacity == null ? '—' : number(selected.capacity).toLocaleString('zh-CN')}<em>万m³/d</em></b></div>
        <div><small>暴雨负荷增幅</small><b>+{number(storm.hydraulics?.dispatch?.plantLoadBoostPct).toFixed(1)}<em>%</em></b></div>
        <button type="button" className="city3d-enter" disabled={!onEnterPlant} onClick={() => callbacks.current?.onEnterPlant?.(selected)}>进入厂级三维孪生 ›</button>
      </aside>}
      {frame && <div className="city3d-replay" role="status" data-city3d-blocker="true"><i />回放 {frame.t || ''}<span>降雨 {number(frame.rain).toFixed(1)} mm</span><span>超限 {Array.isArray(frame.over) ? frame.over.length : 0}</span></div>}
    </TwinCanvas>
  </div>
}
