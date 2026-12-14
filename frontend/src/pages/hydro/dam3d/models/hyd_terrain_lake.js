import * as THREE from 'three'
import { P, C } from '../../../wwtp/twin3d/core/palette.js'
import { textTexture } from '../../../wwtp/twin3d/core/builder.js'

export const meta = {
  type: 'hyd_terrain_lake', name: 'DEM 峡谷与动态库区',
  size: { w: 130, d: 90, h: 22 }, refs: ['hyd_dam_spillway', 'hyd_gate_discharge'],
}

const clamp = (v, a, b) => Math.max(a, Math.min(b, v))
const finite = v => v !== null && v !== '' && Number.isFinite(Number(v))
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
  return clamp(bed + slope + relief, 0, 22)
}

function terrainGeometry() {
  const geo = new THREE.PlaneGeometry(130, 90, 192, 132)
  geo.rotateX(-Math.PI / 2)
  const pos = geo.attributes.position, colors = new Float32Array(pos.count * 3)
  const rock = new THREE.Color(P.brick).lerp(new THREE.Color(P.concreteDark), 0.48)
  const grass = new THREE.Color(P.grass), ridge = new THREE.Color(P.green), c = new THREE.Color()
  for (let i = 0; i < pos.count; i++) {
    const x = pos.getX(i), z = pos.getZ(i), h = demHeight(x, z)
    const dx = (demHeight(x + 0.35, z) - demHeight(x - 0.35, z)) / 0.7
    const dz = (demHeight(x, z + 0.35) - demHeight(x, z - 0.35)) / 0.7
    pos.setY(i, h)
    c.copy(rock).lerp(grass, clamp((h - 1) / 7, 0, 1)).lerp(ridge, clamp((h - 10) / 12, 0, 1))
    c.lerp(rock, clamp((Math.hypot(dx, dz) - 0.75) * 0.55, 0, 0.65))
    c.toArray(colors, i * 3)
  }
  geo.setAttribute('color', new THREE.BufferAttribute(colors, 3))
  geo.computeVertexNormals()
  return geo
}

function waterSurface(x0, x1, level, color) {
  const geo = new THREE.PlaneGeometry(x1 - x0, 90, 96, 96)
  geo.rotateX(-Math.PI / 2); geo.translate((x0 + x1) / 2, 0, 0)
  const pos = geo.attributes.position, beds = new Float32Array(pos.count)
  for (let i = 0; i < pos.count; i++) beds[i] = demHeight(pos.getX(i), pos.getZ(i))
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

function shoreZ(x, height, side) {
  let lo = 0, hi = 45
  if (demHeight(x, side * hi) < height) return null
  for (let i = 0; i < 18; i++) {
    const m = (lo + hi) / 2
    if (demHeight(x, side * m) < height) lo = m
    else hi = m
  }
  return side * (lo + hi) / 2
}

function laserGeometry(height) {
  const points = []
  // Trace the sloping upstream face, then both actual DEM shoreline contours.
  const faceX = -3.6 - (16 - height) * 2.2 / 16 - 0.08
  points.push(faceX, height, -27.5, faceX, height, 27.5)
  for (const side of [-1, 1]) for (let x = -64; x < -6; x += 1) {
    const a = shoreZ(x, height, side), b = shoreZ(x + 1, height, side)
    if (a !== null && b !== null) points.push(x, height + 0.08, a, x + 1, height + 0.08, b)
  }
  return new THREE.BufferGeometry().setAttribute('position', new THREE.Float32BufferAttribute(points, 3))
}

export function build(opts = {}) {
  const g = new THREE.Group()
  g.name = opts.id || meta.type
  const terrain = new THREE.Mesh(terrainGeometry(), new THREE.MeshStandardMaterial({ vertexColors: true, roughness: 0.97 }))
  terrain.name = '程序化 DEM 峡谷'; terrain.receiveShadow = true; g.add(terrain)
  const lake = waterSurface(-65, -3.68, 9, P.effluent)
  const river = waterSurface(20, 65, 0.9, P.clarified)
  lake.mesh.name = '上游动态库面'; river.mesh.name = '下游河槽水面'; g.add(lake.mesh, river.mesh)
  const markers = FEATURES.map(feature => {
    const material = new THREE.LineBasicMaterial({ color: feature.color, transparent: true, opacity: 0.8, depthWrite: false, toneMapped: false })
    const line = new THREE.LineSegments(laserGeometry(feature.y), material)
    line.name = feature.name; line.userData.noPick = true; line.renderOrder = 3; g.add(line)
    const label = new THREE.Sprite(new THREE.SpriteMaterial({
      map: textTexture(feature.name, { color: C.labelText, bg: C.labelBg, font: 'bold 46px sans-serif' }),
      depthWrite: false, toneMapped: false,
    }))
    label.position.set(-6.5, feature.y + 0.3, -29.5); label.scale.set(6, 1.2, 1); label.userData.noPick = true; g.add(label)
    return { ...feature, line, label, warning: false }
  })
  const state = { level: 9, levels: {}, outflow: 0, showLevels: opts.showLevels ?? true }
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
        marker.line.geometry.dispose(); marker.line.geometry = laserGeometry(marker.y)
        marker.label.position.y = marker.y + 0.3
      })
    }
    if (finite(patch.outflow)) state.outflow = Math.max(0, Number(patch.outflow))
    if (patch.showLevels !== undefined) state.showLevels = patch.showLevels
    const opening = Array.isArray(patch.openings) ? patch.openings.reduce((sum, v) => sum + (finite(v) ? clamp(Number(v), 0, 1) : 0), 0) / 3 : null
    if (opening !== null && patch.outflow === undefined) state.outflow = opening * 1800
    lake.mesh.position.y = lake.uniforms.waterLevel.value = state.level
    river.mesh.position.y = river.uniforms.waterLevel.value = 0.9 + clamp(state.outflow / 1800, 0, 1) * 2.1
    const limit = markers.find(m => m.key === 'floodLimit').y, high = markers.find(m => m.key === 'floodHigh').y
    markers.forEach(marker => {
      const visible = Array.isArray(state.showLevels) ? state.showLevels.includes(marker.key) : typeof state.showLevels === 'object' && state.showLevels !== null ? state.showLevels[marker.key] !== false : !!state.showLevels
      marker.line.visible = marker.label.visible = visible
      marker.warning = marker.key === 'floodLimit' && state.level > limit || marker.key === 'floodHigh' && state.level > high
      marker.line.material.color.setHex(marker.warning ? (state.level > high ? P.red : P.yellow) : marker.color)
      marker.line.material.opacity = marker.warning ? 1 : 0.8
    })
    g.userData.level = state.level
  }
  function animate(t = 0, dt = 0, patch) {
    if (patch && typeof patch === 'object') updateState(patch)
    const time = finite(t) ? Number(t) : 0
    lake.uniforms.waterTime.value = time; river.uniforms.waterTime.value = time * 1.65
    markers.forEach(marker => {
      if (marker.warning) {
        const warningColor = marker.key === 'floodHigh' ? P.orange : P.red
        const glow = 1.2 + 1.1 * Math.abs(Math.sin(time * 4))
        marker.line.material.color.setHex(warningColor).multiplyScalar(glow)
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
