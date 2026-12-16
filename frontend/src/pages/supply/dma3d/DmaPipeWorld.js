import { t29supfScalar, t29supfReadingText } from '../t29supf'
import * as THREE from 'three'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { WaterEffects } from '../../../components/twin3d/index.js'

const PIPE_LIMIT = 20 // 管件、街区按材质合批；导入的大型 GIS 网络保持固定管段预算。
const clamp = (v, lo = 0.15, hi = 0.55) => THREE.MathUtils.clamp(v, lo, hi)
const number = (v, fallback) => v != null && v !== '' && Number.isFinite(Number(v)) ? Number(v) : fallback
const key = value => value == null ? '' : String(value)
const escape = value => String(value ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c])
const PRESSURE_STOPS = [new THREE.Color(0x2563eb), new THREE.Color(0x22d3ee), new THREE.Color(0xef4444)]
const PRESSURE_COLOR = new THREE.Color()
function pressureColor(p) {
  if (p == null) return PRESSURE_COLOR.setHex(0x667a90)
  const scaled = clamp((p - 0.15) / 0.4, 0, 1) * 2, segment = Math.min(1, Math.floor(scaled))
  return PRESSURE_COLOR.copy(PRESSURE_STOPS[segment]).lerp(PRESSURE_STOPS[segment + 1], scaled - segment)
}
function setPipePressureGradient(fx, inlet, outlet) {
  const geometry = fx.mesh.geometry, segments = geometry.parameters?.tubularSegments || 32
  let colors = geometry.getAttribute('color')
  if (!colors) { colors = new THREE.Float32BufferAttribute(new Float32Array(geometry.attributes.position.count * 3), 3); geometry.setAttribute('color', colors) }
  const radialSegments = geometry.parameters?.radialSegments || 10
  for (let i = 0; i <= segments; i++) {
    const color = pressureColor(inlet == null ? null : inlet + (outlet - inlet) * i / segments)
    for (let j = 0; j <= radialSegments; j++) colors.setXYZ(i * (radialSegments + 1) + j, color.r, color.g, color.b)
  }
  colors.needsUpdate = true; fx.mesh.material.vertexColors = true; fx.mesh.material.color.setHex(0xffffff); fx.mesh.material.needsUpdate = true
}
function createDmaSpray(count) {
  const particles = Array.from({ length: count }, () => ({ age: Math.random(), seed: Math.random() }))
  const origin = [0, 0.25, 0], direction = [0.12, 1, 0.08], directionLength = Math.hypot(...direction)
  direction[0] /= directionLength; direction[1] /= directionLength; direction[2] /= directionLength
  let side = [-direction[1], direction[0], 0], sideLength = Math.hypot(...side)
  if (sideLength < 0.01) { side = [1, 0, 0]; sideLength = 1 }
  side[0] /= sideLength; side[1] /= sideLength; side[2] /= sideLength
  const positions = new Float32Array(count * 3), geometry = new THREE.BufferGeometry()
  geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3))
  const material = new THREE.PointsMaterial({ color: P.effluentHi, size: 0.13, transparent: true, opacity: 0.9, depthWrite: false, sizeAttenuation: true })
  const points = new THREE.Points(geometry, material)
  const update = (dt = 0, intensity = 1) => {
    const power = Math.max(0, intensity), speed = 10 * (0.4 + power * 0.6)
    particles.forEach((particle, i) => {
      particle.age += dt * (0.35 + power * 0.85)
      if (particle.age > 1 || particle.age < 0) particle.age = Math.random() * 0.18
      const t = particle.age * (1.4 / Math.max(0.3, power)), spread = (particle.seed - 0.5) * 0.9 * (0.3 + t) + (particle.seed - 0.5) * 0.6
      const offset = i * 3
      positions[offset] = origin[0] + direction[0] * speed * t + side[0] * spread
      positions[offset + 1] = origin[1] + direction[1] * speed * t + side[1] * spread - 4.9 * t * t
      positions[offset + 2] = origin[2] + direction[2] * speed * t + side[2] * spread
    })
    geometry.attributes.position.needsUpdate = true
    geometry.setDrawRange(0, Math.floor(count * Math.min(1, power)))
  }
  update(0, 1)
  return { points, update, dispose() { geometry.dispose(); material.dispose() } }
}

function topology(pipes, burst) {
  const valid = (Array.isArray(pipes) ? pipes : []).filter(p => p && Array.isArray(p.path)).map(p => ({ ...p,
    path: p.path.filter(c => Array.isArray(c) && c.length >= 2 && Number.isFinite(Number(c[0])) && Number.isFinite(Number(c[1]))),
  })).filter(p => p.path.length > 1 && p.path.some(c => c[0] !== p.path[0][0] || c[1] !== p.path[0][1]))
  const isDemo = false, source = valid
  const affected = new Set((burst?.affectedPipeIds || []).map(key)), selected = key(burst?.pipe?.id)
  // 优先保留选中管段与影响管段，再补充同分区相邻管段；大管网保持固定渲染预算。
  const ranked = source.map((p, i) => ({ p, i, priority: key(p.id) === selected ? 0 : affected.has(key(p.id)) ? 1 : 2 }))
  ranked.sort((a, b) => a.priority - b.priority || a.i - b.i)
  const chosen = ranked.slice(0, PIPE_LIMIT).map(x => x.p)
  const xs = chosen.flatMap(p => p.path.map(c => Number(c[0]))), zs = chosen.flatMap(p => p.path.map(c => Number(c[1])) )
  const minX = Math.min(...xs), maxX = Math.max(...xs), minZ = Math.min(...zs), maxZ = Math.max(...zs)
  const longitudeScale = isDemo ? 1 : Math.max(0.1, Math.cos((minZ + maxZ) / 2 * Math.PI / 180))
  const scale = isDemo ? 1 : 38 / Math.max((maxX - minX) * longitudeScale, maxZ - minZ, 0.000001)
  return { isDemo, total: source.length, pipes: chosen.map((p, i) => ({ ...p,
    id: p.id ?? 'local-' + i, pickable: !isDemo && p.id != null,
    name: p.name || ['DMA 干管', '分区支管', '入户监测管'][(p.tier || 2) - 1] || '监测管段',
    tier: p.tier || (number(p.diameter, 200) >= 400 ? 1 : number(p.diameter, 200) >= 150 ? 2 : 3),
    pressure: t29supfScalar(p, 'pressMPa'),
    points: p.path.map(c => new THREE.Vector3(isDemo ? Number(c[0]) : (Number(c[0]) - (minX + maxX) / 2) * longitudeScale * scale, -1.45, isDemo ? Number(c[1]) : ((minZ + maxZ) / 2 - Number(c[1])) * scale)),
  })) }
}

// PartBuilder 克隆源几何后即可释放临时原件，材质库 M 保持只读。
class OwnedBuilder extends PartBuilder {
  add(geometry, ...args) { try { return super.add(geometry, ...args) } finally { geometry.dispose() } }
}
function releaseTree(root) {
  const geometries = new Set(), materials = new Set(), textures = new Set()
  root.traverse(o => {
    if (o.geometry) geometries.add(o.geometry)
    for (const m of Array.isArray(o.material) ? o.material : [o.material]) if (m) materials.add(m)
  })
  for (const m of materials) { Object.values(m).forEach(v => { if (v?.isTexture) textures.add(v) }); m.dispose() }
  geometries.forEach(g => g.dispose()); textures.forEach(t => t.dispose()); root.clear()
}
function buildStations(root, locations, startIndex = 0) {
  const b = new OwnedBuilder(), y = -1.45
  locations.forEach((p, index) => {
    const i = index + startIndex, { x, z } = p
    b.cyl(1.35, 0.22, x, -2.05, z, M.concreteDark, 24)
    // 四周井壁留出开口；地下阀体、法兰与仪表可见。
    for (const dz of [-0.9, 0.9]) b.box(2.3, 1.05, 0.16, x, -1.65, z + dz, M.concreteLight)
    for (const dx of [-0.58, 0.58]) {
      b.cyl(0.39, 0.13, x + dx, y, z, M.steel, 20, 0, 0, Math.PI / 2)
      for (let j = 0; j < 6; j++) {
        const a = j * Math.PI / 3
        b.cyl(0.045, 0.17, x + dx, y + Math.cos(a) * 0.3, z + Math.sin(a) * 0.3, M.chrome, 6, 0, 0, Math.PI / 2)
      }
    }
    b.cyl(0.29, 1.05, x, y, z, M.blue, 20, 0, 0, Math.PI / 2)
    b.add(new THREE.TorusGeometry(0.76, 0.075, 8, 28), M.graphite, x, -0.04, z, Math.PI / 2)
    for (const dx of [-.3, .3]) b.boxC(.045, 1.5, .05, x + dx, -.95, z - .78, M.chrome)
    for (let rung = 0; rung < 7; rung++) b.boxC(.64, .045, .06, x, -1.62 + rung * .22, z - .78, M.chrome)
    for (const dz of [-1.13, 1.13]) b.box(2.55, 0.16, 0.18, x, -0.95, z + dz, M.concreteDark)
    // Rear semicircle is retained; the camera-facing half exposes the valve and brick courses.
    b.add(new THREE.CylinderGeometry(1.18, 1.18, 1.65, 24, 1, true, Math.PI / 2, Math.PI), M.brick, x, -1.02, z)
    for (let row = 0; row < 6; row++) b.add(new THREE.TorusGeometry(1.19, .024, 4, 20, Math.PI), M.concreteDark, x, -1.75 + row * .26, z, Math.PI / 2, 0, Math.PI / 2)
    b.cyl(.68,.09,x+1.65,.12,z,M.graphite,24)
    for (let line=-2;line<=2;line++) b.boxC(1.0,.016,.035,x+1.65,.175,z+line*.18,M.steel)
    if (i === 1) {
      b.cyl(.07,2.8,x+1.6,1.5,z+.95,M.steel,10)
      b.boxC(.4,.65,.25,x+1.6,2.5,z+.95,M.ivory)
      b.boxC(.28,.25,.03,x+1.6,2.6,z+1.09,M.screen)
      b.boxC(.75,.045,.5,x+1.6,2.9,z+.95,M.navy,0,0,-.18)
      b.cyl(.018,.42,x+1.78,3.08,z+.95,M.graphite,6)
    }
    if (i < 2) {
      b.cyl(0.15, 0.72, x, -0.62, z, M.steel, 16)
      b.cyl(0.34, 0.08, x, -0.23, z, i === 0 ? M.red : M.cyan, 24)
      b.box(0.46, 0.24, 0.22, x + 0.65, -0.45, z, M.graphite)
      b.box(0.37, 0.015, 0.16, x + 0.65, -0.205, z, M.screen)
      if (i === 0) {
        b.add(new THREE.TorusGeometry(0.34, 0.045, 8, 20), M.yellow, x, y + 0.62, z)
        b.boxC(0.06, 0.62, 0.06, x, y + 0.62, z, M.chrome)
        b.boxC(0.62, 0.06, 0.06, x, y + 0.62, z, M.chrome)
      }
    } else {
      b.box(0.55, 0.52, 0.42, x, -1.12, z, M.graphite)
      b.box(0.34, 0.02, 0.24, x, -0.84, z, M.screen)
      b.cyl(0.035, 0.65, x + 0.2, -0.8, z, M.chrome, 8)
      b.add(new THREE.TorusGeometry(0.22, 0.035, 6, 16), M.cyan, x + 0.2, y + 0.5, z)
      b.boxC(0.28, 0.035, 0.035, x + 0.2, y + 0.5, z, M.red, 0, 0, -0.55)
    }
  })
  b.build(root, { shadow: false })
}
function buildCityCrossSection(root, lowGpu, pipes) {
  const b = new OwnedBuilder()
  // Four-way asphalt junction with sidewalks, lane markings and zebra crossings.
  // Layered perimeter geology frames a central glazed inspection cross over the live mains.
  for (const [x, z, w, d, color] of [[0, -21.8, 52, 0.36, 0x493e35], [0, 21.8, 52, 0.36, 0x493e35], [-25.8, 0, 0.36, 44, 0x493e35], [25.8, 0, 0.36, 44, 0x493e35], [0, -21.3, 52, 0.28, 0x8c6949], [0, 21.3, 52, 0.28, 0x8c6949], [-25.3, 0, 0.28, 44, 0x8c6949], [25.3, 0, 0.28, 44, 0x8c6949]]) b.box(w, 0.22, d, x, -0.16, z, new THREE.MeshStandardMaterial({ color, roughness: 0.98 }))
  // Open the surface above the actual main and branch routes, including imported GIS geometry.
  const segments = pipes.flatMap(pipe => pipe.points.slice(1).map((end, i) => [pipe.points[i], end]))
  const distanceToPipe = (x, z) => segments.some(([a, c]) => {
    const dx = c.x - a.x, dz = c.z - a.z, length = dx * dx + dz * dz
    const t = length ? THREE.MathUtils.clamp(((x - a.x) * dx + (z - a.z) * dz) / length, 0, 1) : 0
    return Math.hypot(x - a.x - t * dx, z - a.z - t * dz) < 1.35
  })
  const surfaces = [[], [], []], cell = 1
  for (let x = -26; x < 26; x += cell) for (let z = -22; z < 22; z += cell) {
    const inspection = Math.abs(x + .5) < 1 || Math.abs(z + .5) < 1 || distanceToPipe(x + .5, z + .5)
    const surface = surfaces[inspection ? 2 : Math.abs(z + .5) < 6.5 || Math.abs(x + .5) < 6.5 ? 0 : 1]
    const y = inspection ? -.04 : .1
    surface.push(x,y,z, x,y,z+cell, x+cell,y,z, x+cell,y,z, x,y,z+cell, x+cell,y,z+cell)
  }
  const observationGlass = new THREE.MeshStandardMaterial({ color: 0x55cce2, transparent: true, opacity: 0.12, roughness: 0.18, metalness: 0.22, depthWrite: false, side: THREE.DoubleSide })
  surfaces.forEach((vertices, i) => {
    if (!vertices.length) return
    const geometry = new THREE.BufferGeometry(); geometry.setAttribute('position', new THREE.Float32BufferAttribute(vertices, 3)); geometry.computeVertexNormals()
    b.add(geometry, [M.asphalt, M.grass, observationGlass][i])
  })
  // Curbs and continuous lane dividers.
  for (const side of [-1, 1]) for (const sign of [-1, 1]) {
    b.box(19, .16, .18, sign * 16.5, .1, side * 6.7, M.concreteLight)
    b.box(.18, .16, 15, side * 6.7, .1, sign * 14.5, M.concreteLight)
    b.box(.1,.016,14,side * .25,.11,sign * 15,M.yellow)
    b.box(18,.016,.1,sign * 17,.11,side * .25,M.yellow)
  }
  // Crosswalk bars at each approach.
  for (const sign of [-1, 1]) for (let i = -4; i <= 4; i++) {
    b.box(0.48, 0.016, 1.6, i * 0.72, 0.11, sign * 5.35, M.white)
    b.box(1.6, 0.016, 0.48, sign * 5.35, 0.11, i * 0.72, M.white)
  }
  for (let mark = -19; mark <= 19; mark += 4) {
    if (Math.abs(mark) < 8) continue
    b.box(0.13, 0.015, 1.75, -1.25, 0.11, mark, M.white)
    b.box(1.75, 0.015, 0.13, mark, 0.11, -1.25, M.white)
  }
  for (const sign of [-1, 1]) {
    const z = sign * 9.8, x = sign * 9.8
    b.box(.16,.02,1.15,sign * 3.8,.11,z,M.white)
    b.boxC(.62,.02,.15,sign * 3.8-.2,.12,z-sign*.5,M.white,0,sign*Math.PI/4)
    b.boxC(.62,.02,.15,sign * 3.8+.2,.12,z-sign*.5,M.white,0,-sign*Math.PI/4)
    b.box(1.15,.02,.16,x,.11,-sign*3.8,M.white)
    b.boxC(.15,.02,.62,x-sign*.5,.12,-sign*3.8-.2,M.white,0,sign*Math.PI/4)
    b.boxC(.15,.02,.62,x-sign*.5,.12,-sign*3.8+.2,M.white,0,-sign*Math.PI/4)
  }
  for (const side of [-1, 1]) for (let x = -25; x < 26; x += 0.75) {
    b.box(0.68, 0.04, 0.62, x + 0.34, 0.045, side * 7.7, (Math.round(x / .75) % 2) ? M.concreteTop : M.concreteLight)
  }
  for (const side of [-1, 1]) for (let z = -21; z < 22; z += 0.75) {
    b.box(0.62, 0.04, 0.68, side * 7.7, 0.045, z + 0.34, (Math.round(z / .75) % 2) ? M.concreteTop : M.concreteLight)
  }
  for (const side of [-1, 1]) for (let i = -4; i <= 4; i++) {
    b.box(0.62, 0.022, 0.38, i * 0.72, 0.07, side * 7.05, M.yellow)
    b.box(0.38, 0.022, 0.62, side * 7.05, 0.07, i * 0.72, M.yellow)
  }
  // Kerbed planted median, trees, street lights and recognizable red hydrants.
  for (const x of [-21, -14, 14, 21]) {
    b.cyl(0.18, 1.25, x, 0.72, 9.1, M.pallet, 8); b.cyl(0.62, 1.02, x, 1.95, 9.1, M.grass, 10)
    b.cyl(0.55, 0.72, x - .38, 2.05, 9.18, M.grass, 8); b.cyl(.52, .62, x + .38, 1.9, 9.04, M.grass, 8)
    if (!lowGpu || Math.abs(x) === 14) {
      const lx = x + 1.1
      b.cyl(0.11, 3.1, lx, 1.55, 9.1, M.graphite, 10); b.cyl(0.28, 0.08, lx, 3.12, 9.1, M.chrome, 12)
      b.cyl(0.38, 0.12, lx, 3.08, 9.35, M.white, 12); b.box(.6,.09,.1,lx,3.06,9.02,M.white)
    }
  }
  for (const x of [-23, 23]) {
    b.cyl(0.16, 0.72, x, 0.56, 8.15, M.red, 12); b.cyl(0.25, 0.12, x, .99, 8.15, M.red, 12)
    b.cyl(0.12, 0.64, x, .64, 8.15, M.red, 10, 0, 0, Math.PI / 2)
    for(const dx of [-.35,.35]) b.cyl(.13,.07,x+dx,.64,8.15,M.chrome,10,0,0,Math.PI/2)
    b.cyl(.26,.06,x,.18,8.15,M.graphite,12)
  }
  // Transparent podiums and block outlines frame the open utility section.
  for (const [x, z, w, d, h] of [[-18,-17,10,9,7],[-7,-17,8,9,5],[18,-17,10,9,8],[-18,17,10,9,6],[7,17,8,9,7],[18,17,10,9,5]]) {
    b.box(w, 0.24, d, x, 0.12, z, M.concreteLight)
    b.box(w - 0.5, h, d - 0.5, x, h / 2 + 0.24, z, M.concreteTop)
    b.box(w - 0.36, h - 0.22, .09, x, (h - .22) / 2 + .26, z + d / 2 - .2, M.concreteLight)
    b.box(w, 0.2, d, x, h + 0.34, z, M.concreteTop)
    for (let floor = 1; floor < Math.floor(h / 1.6); floor++) {
      const y = floor * 1.6 + 0.24
      b.box(w - 0.5, 0.12, 0.08, x, y - 0.56, z + d / 2 - 0.22, M.blue)
      b.box(w, 0.045, 0.12, x, y - 0.8, z + d / 2 - 0.16, M.concreteTop)
      for (let wx = -w / 2 + 0.9; wx < w / 2 - 0.4; wx += 1.15) {
        b.box(0.8, 0.88, 0.07, x + wx, y, z + d / 2 - 0.18, M.glassTint)
        b.box(0.06, 0.92, 0.1, x + wx, y, z + d / 2 - 0.12, M.chrome)
        b.box(0.84, 0.055, 0.1, x + wx, y - .48, z + d / 2 - 0.12, M.chrome)
        b.box(.8,.035,.45,x+wx,y-.55,z+d/2+.03,M.concreteTop)
      }
      if (floor === 1) {
        b.box(w - 1.3, 0.12, 0.18, x, 0.6, z + d / 2 + .02, M.red)
        for (let bay = -w / 2 + .7; bay < w / 2 - .5; bay += 1.25) {
          b.box(.86,.68,.1,x+bay,.95,z+d/2-.12,M.blue); b.box(.88,.08,.16,x+bay,.6,z+d/2-.06,M.yellow)
        }
      }
    }
    for (const dz of [-d/2+.2,d/2-.2]) b.box(w,.45,.15,x,h+.44,z+dz,M.concreteLight)
    for (const dx of [-w/2+.2,w/2-.2]) b.box(.15,.45,d,x+dx,h+.44,z,M.concreteLight)
    for (const dx of [-w/2+1,w/2-1]) {
      b.box(.68,.54,.55,x+dx,h+.53,z,M.ivory)
      for(let grille=0;grille<5;grille++) b.box(.5,.035,.025,x+dx,h+.58+grille*.085,z+.29,M.graphite)
    }
    if (!lowGpu) { b.cyl(.42,.82,x+.5,h+1.33,z-.45,M.steel,12); b.cyl(.56,.18,x-.75,h+1.0,z-.5,M.blue,14); b.cyl(.12,.65,x-.75,h+1.4,z-.5,M.steel,8) }
    b.box(w-1.2,1.16,.08,x,.88,z+d/2-.11,M.graphite); b.box(w-1.45,.68,.07,x,.9,z+d/2-.05,M.glassTint)
    b.box(w-1.05,.12,.22,x,1.65,z+d/2+.02,M.red)
    for (let wx=-w/2+1;wx<w/2;wx+=1.25) b.box(.045,1.2,.12,x+wx,.86,z+d/2+.02,M.chrome)
  }
  // Low school block and playground outline among the mixed-use buildings.
  b.box(8, 3.2, 6, 0, 1.6, 17, M.concreteLight); b.box(8.4, 0.22, 6.4, 0, 3.32, 17, M.concreteTop)
  for (const x of [-2.7, -1.3, 0.1, 1.5, 2.9]) b.box(0.9, 0.76, 0.08, x, 2.15, 13.96, M.glassTint)
  b.box(3.2, 0.04, 0.05, 0, 2.25, 13.96, M.yellow); b.box(7.4, 0.035, 0.035, 0, 0.22, 20.6, M.red)
  b.build(root, { shadow: false })
  // Exposed transparent soil prism: strata edge bands and trench walls.
  const soil = new THREE.Group(); soil.name = 'Transparent soil cutaway'; soil.userData.cutaway = true; root.add(soil)
  const layers = [[-.12,.18,0x303737],[-.39,.35,0xaaa28d],[-.95,.77,0xb38c64],[-1.65,.64,0x6e503d]]
  layers.forEach(([y, height, color]) => {
    const material = new THREE.MeshStandardMaterial({ color, roughness: 1, transparent: true, opacity: .18, depthWrite: false })
    for (const [w, d, x, z] of [[52,.28,0,-22], [52,.28,0,22], [.28,44,-26,0], [.28,44,26,0]]) {
      const mesh = new THREE.Mesh(new THREE.BoxGeometry(w, height, d), material); mesh.position.set(x, y, z); mesh.userData.noPick = true; soil.add(mesh)
    }
  })
}
function buildNetworkDetails(root, pipes, lowGpu) {
  const b = new OwnedBuilder(), orientation = new THREE.Quaternion(), forward = new THREE.Vector3(0,0,1)
  const jointNodes = new Map()
  for(const pipe of pipes) {
    const radius = pipe.tier === 1 ? .3 : pipe.tier === 2 ? .2 : .12
    pipe.points.forEach(point => {
      const id = point.x.toFixed(2) + ':' + point.z.toFixed(2)
      const node = jointNodes.get(id) || { point, radius, count: 0 }; node.count++; node.radius = Math.max(radius,node.radius); jointNodes.set(id,node)
    })
    pipe.points.slice(1).forEach((end,index) => {
      const start=pipe.points[index], axis=end.clone().sub(start), length=axis.length()
      if(length < .1) return
      axis.normalize(); orientation.setFromUnitVectors(forward,axis)
      const step=lowGpu ? 4.5 : 2.8
      for(let offset=.25;offset<length;offset+=step) {
        const point=start.clone().addScaledVector(axis,offset)
        const ring=new THREE.TorusGeometry(radius*1.12,radius*.14,5,12); ring.applyQuaternion(orientation)
        b.add(ring,M.graphite,point.x,point.y,point.z)
        const flange=new THREE.TorusGeometry(radius*1.16,.025,5,12); flange.applyQuaternion(orientation)
        b.add(flange,M.steel,point.x+axis.x*.12,point.y,point.z+axis.z*.12)
      }
    })
  }
  for(const {point,radius,count} of jointNodes.values()) {
    if(count>1) b.add(new THREE.SphereGeometry(radius*1.16,10,8),M.pipeBlue,point.x,point.y,point.z)
    b.boxC(.85,.22,.8,point.x,-1.92,point.z,M.concreteDark)
    if(count>2) {
      b.cyl(radius*.65,.8,point.x,-1.1,point.z,M.pipeBlue,10)
      b.cyl(radius*.9,.08,point.x,-.7,point.z,M.steel,10)
    }
  }
  b.build(root,{shadow:false})
}
const HGL_STOPS = PRESSURE_STOPS
const HGL_COLOR = new THREE.Color()
function setHglColor(value) {
  const t = clamp((value - 0.15) / 0.4, 0, 1) * 2, segment = Math.min(1, Math.floor(t))
  return HGL_COLOR.copy(HGL_STOPS[segment]).lerp(HGL_STOPS[segment + 1], t - segment)
}
function makeHgl(root, pipes) {
  const segmentsX = 28, segmentsZ = 22
  const geometry = new THREE.PlaneGeometry(43, 35, segmentsX, segmentsZ); geometry.rotateX(-Math.PI / 2)
  const positions = geometry.attributes.position, colors = new THREE.Float32BufferAttribute(new Float32Array(positions.count * 3), 3)
  geometry.setAttribute('color', colors)
  const samples = pipes.flatMap(pipe => pipe.points.map(point => ({ point, pipe })))
  const material = new THREE.MeshBasicMaterial({ vertexColors: true, transparent: true, opacity: 0.26, side: THREE.DoubleSide, depthWrite: false, forceSinglePass: true })
  const mesh = new THREE.Mesh(geometry, material); mesh.userData.noPick = true; mesh.name = 'HGL pressure head'; root.add(mesh)
  const t29supfKnown = pipes.filter(pipe => pipe.pressure != null); mesh.visible = t29supfKnown.length > 0
  const initial = t29supfKnown.length ? t29supfKnown.reduce((sum, pipe) => sum + pipe.pressure, 0) / t29supfKnown.length : 0, initialColor = setHglColor(initial)
  for (let i = 0; i < positions.count; i++) { positions.setY(i, -0.55 + initial * 1e6 / (1000 * 9.81) * 0.005); colors.setXYZ(i, initialColor.r, initialColor.g, initialColor.b) }
  let frame = 0, generation = 0
  const update = pressureOf => {
    cancelAnimationFrame(frame); const run = ++generation; let row = 0
    const updateRow = () => {
      if (run !== generation) return
      const stop = Math.min(segmentsZ + 1, row + 1)
      for (; row < stop; row++) for (let column = 0; column <= segmentsX; column++) {
        const i = row * (segmentsX + 1) + column, x = positions.getX(i), z = positions.getZ(i)
        let weights = 0, pressure = 0
        for (const sample of samples) { if (pressureOf(sample.pipe) == null) continue; const w = 1 / (0.3 + (sample.point.x - x) ** 2 + (sample.point.z - z) ** 2); pressure += pressureOf(sample.pipe) * w; weights += w }
        const value = weights ? clamp(pressure / weights) : 0, color = weights ? setHglColor(value) : new THREE.Color(0x667a90)
        // p/(rho*g) 转水头米，再按沙盘竖向比例 0.16 展示。
        positions.setY(i, -0.55 + value * 1e6 / (1000 * 9.81) * 0.005); colors.setXYZ(i, color.r, color.g, color.b)
      }
      positions.needsUpdate = true; colors.needsUpdate = true
      if (row <= segmentsZ) frame = requestAnimationFrame(updateRow)
      else { geometry.computeBoundingSphere(); frame = 0 }
    }
    updateRow()
  }
  update.cancel = () => { generation++; cancelAnimationFrame(frame); frame = 0 }
  return update
}

export function createDmaPipeWorld(engine, { pipes = [], burst = null, mode = 'normal', inletPressure = 0.42, onPickPipe } = {}) {
  const world = new THREE.Group(); world.name = 'DMA Hydraulic World'; engine.root.add(world)
  const effects = [], labels = [], flows = [], tasks = [], valveWarnings = []; let loader, updateHgl, spray, beacon, alarmLabel, weather, puddle
  let disposed = false, state = { burst, mode, inletPressure }, incident, affected = new Set(), cutawayOpacity = 0.18
  const themeLights = [], initialBackground = engine.scene.background?.clone?.() || engine.scene.background
  const dispose = () => {
    if (disposed) return
    disposed = true; loader?.cancel(); updateHgl?.cancel?.(); engine.setTick(null)
    labels.forEach(label => engine.labels.remove(label))
    themeLights.forEach(({ node, intensity }) => { node.intensity = intensity })
    if (initialBackground) engine.scene.background = initialBackground
    if (typeof window !== 'undefined' && window.__tw3dActiveTourHost?.engine === engine) delete window.__tw3dActiveTourHost
    effects.forEach(fx => { (fx.mesh || fx.points || fx.group)?.removeFromParent(); fx.dispose() })
    releaseTree(world); world.removeFromParent()
  }
  try {
    const topologyData = topology(pipes, burst), data = topologyData.pipes
    // 阴影额外渲染会放大 draw calls；此沙盘通过实体材质与环境光呈现。
    engine.renderer.shadowMap.enabled = false
    engine.scene.traverse(node => { if (node.isLight) themeLights.push({ node, intensity: node.intensity }) })
    tasks.push({ name: '十字路口街区与透明土层', build: () => { const stage = new THREE.Group(); buildCityCrossSection(stage, engine.lowGpu, data); stage.traverse(node => { if (node.userData?.cutaway) node.traverse(part => { if (part.material) part.material.opacity = cutawayOpacity }) }); world.add(stage); return stage } })
    const locations = [data[0].points[0], data[Math.min(1, data.length - 1)].points[0], data[data.length - 1].points.at(-1)]
    locations.forEach((point, index) => tasks.push({ name: ['控制阀门井', 'DMA 边界流量计井', '测压井'][index], build: () => { const stage = new THREE.Group(); buildStations(stage, [point], index); world.add(stage); return stage } }))
    locations.forEach((point, i) => labels.push(engine.labels.add({ id: 'dma-station-' + i, anchor: point.clone().setY(-0.02), priority: 8,
      html: '<b>' + ['控制阀门井', 'DMA 边界电磁流量计井', '测压井'][i] + '</b>', cls: 'dma3d-station' })))
    tasks.push({ name: '水力水头曲面', build: () => { updateHgl = makeHgl(world, data); return null } })
    tasks.push({ name: '球墨铸铁承插接口与混凝土支墩', build: () => { const group=new THREE.Group(); group.name='ductile-iron-network-fittings'; buildNetworkDetails(group,data,engine.lowGpu); world.add(group); return group } })
    data.forEach(pipe => tasks.push({ name: '分区管道 ' + pipe.name, build: () => {
      const fx = WaterEffects.createFlowPipe(pipe.points.map(p => p.toArray()), { radius: pipe.tier === 1 ? 0.3 : pipe.tier === 2 ? 0.2 : 0.12, color: 0xffffff, arrowColor: P.lineWaterArrow, speed: 1 })
      setPipePressureGradient(fx, pipe.pressure, pipe.pressure)
      fx.mesh.userData.__pickMeta = pipe
      world.add(fx.mesh); effects.push(fx)
      const label = labels.length < 13 ? engine.labels.add({ id: 'dma-pipe-' + key(pipe.id), anchor: new THREE.LineCurve3(pipe.points[0], pipe.points.at(-1)).getPoint(0.5).setY(0.2), priority: 3,
        html: '<b>' + escape(pipe.name) + '</b>', cls: 'dma3d-pipe-label', onClick: () => { if (pipe.pickable) onPickPipe?.(pipe.id) } }) : null
      if (label) labels.push(label)
      flows.push({ fx, pipe, label }); return fx.mesh
    } }))
    tasks.push({ name: '天气与街面积水氛围', build: () => {
      weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [54, 46], height: 28, count: engine.lowGpu ? 42 : 180 }) || null
      weather?.group?.removeFromParent(); if (weather?.group) world.add(weather.group); if (weather) effects.push(weather)
      const stage = new THREE.Group(); const geo = new THREE.CircleGeometry(1.65, engine.lowGpu ? 18 : 28); geo.rotateX(-Math.PI / 2)
      const mat = new THREE.MeshBasicMaterial({ color: 0x35b9d0, transparent: true, opacity: 0.44, depthWrite: false, side: THREE.DoubleSide }); puddle = new THREE.Mesh(geo, mat); puddle.position.y = 0.065; stage.add(puddle)
      const crackMat = new THREE.MeshBasicMaterial({ color: 0x151a20, transparent: true, opacity: 0.92, depthWrite: false })
      for (let i = 0; i < 8; i++) { const crack = new THREE.Mesh(new THREE.BoxGeometry(0.95 + (i % 3) * 0.35, 0.018, 0.055), crackMat); crack.position.set(Math.cos(i * Math.PI / 4) * 0.72, 0.075, Math.sin(i * Math.PI / 4) * 0.72); crack.rotation.y = i * Math.PI / 4; stage.add(crack) }
      stage.userData.noPick = true; world.add(stage); effects.push({ group: stage, dispose() { geo.dispose(); mat.dispose(); crackMat.dispose(); stage.clear() } }); return stage
    } })
    tasks.push({ name: '爆管喷流与预警雷达', build: () => {
    spray = WaterEffects.createSprayJet({ count: engine.lowGpu ? 48 : 144, origin: [0, 0.15, 0], dir: [0.08, 1, 0.04], spread: 0.62, speed: 8.2, width: 1.8, color: P.effluentHi })
    beacon = WaterEffects.createBeaconRing({ radius: 1.15, height: 10, color: P.fault })
    beacon.group.children.forEach(o => { if (o.material) o.material.forceSinglePass = true })
    world.add(spray.points, beacon.group); effects.push(spray, beacon)
    alarmLabel = engine.labels.add({ id: 'dma-incident', anchor: new THREE.Vector3(), priority: 12, html: '爆管推演', cls: 'dma3d-alarm-label' }); labels.push(alarmLabel); return null
    } })
    tasks.push({ name: '必关阀门警示', build: () => {
      ;(burst?.primaryValves || []).slice(0, 6).forEach((valve, index) => {
        const pipe = data.find(item => key(item.id) === key(valve.pipeId)) || data.find(item => key(item.id) === key(burst?.pipe?.id))
        if (!pipe) return
        const valveLng = Number(valve.lng), valveLat = Number(valve.lat)
        let nearest = 0, distance = Infinity
        if (Number.isFinite(valveLng) && Number.isFinite(valveLat)) pipe.path.forEach((coord, i) => {
          const d = (Number(coord[0]) - valveLng) ** 2 + (Number(coord[1]) - valveLat) ** 2
          if (d < distance) { distance = d; nearest = i }
        })
        const point = pipe.points[nearest].clone()
        // Surface marker sits directly over the underground valve chamber.
        const ring = new THREE.Mesh(new THREE.RingGeometry(0.92, 1.22, 32), new THREE.MeshBasicMaterial({ color: P.fault, transparent: true, opacity: 0.9, side: THREE.DoubleSide, depthWrite: false }))
        ring.rotation.x = -Math.PI / 2; ring.position.copy(point).setY(0.12); ring.userData.noPick = true; ring.visible = false; world.add(ring)
        const marker = new THREE.Group(); marker.position.copy(point).setY(0.16); marker.visible = false; marker.userData.noPick = true
        const post = new THREE.Mesh(new THREE.CylinderGeometry(0.045, 0.07, 1.15, 8), new THREE.MeshBasicMaterial({ color: P.fault })); post.position.y = 0.58; marker.add(post)
        const badge = new THREE.Mesh(new THREE.SphereGeometry(0.22, 12, 8), new THREE.MeshBasicMaterial({ color: P.fault })); badge.position.y = 1.2; marker.add(badge); world.add(marker)
        // Visible handwheel actuator inside the open valve chamber.
        const valveBody = new THREE.Group(); valveBody.position.copy(point); valveBody.userData.noPick = true
        const body = new THREE.Mesh(new THREE.CylinderGeometry(0.24, 0.24, 0.62, 16), new THREE.MeshStandardMaterial({ color: 0x256b9b, metalness: 0.55, roughness: 0.32 })); body.rotation.z = Math.PI / 2; valveBody.add(body)
        const wheel = new THREE.Mesh(new THREE.TorusGeometry(0.38, 0.045, 8, 20), new THREE.MeshStandardMaterial({ color: 0xe9a83e, metalness: 0.65, roughness: 0.3 })); wheel.position.y = 0.55; valveBody.add(wheel)
        const stem = new THREE.Mesh(new THREE.CylinderGeometry(0.045, 0.045, 0.58, 8), wheel.material); stem.position.y = 0.28; valveBody.add(stem); world.add(valveBody)
        const label = engine.labels.add({ id: 'dma-must-close-' + key(valve.id ?? index), anchor: point.clone().setY(1.8), priority: 11, html: '<b>必关阀 ' + escape(valve.code || valve.name || '') + '</b><span>状态：' + escape(valve.status || '待关闭') + '</span>', cls: 'dma3d-valve-alert' })
        label.hidden = true; labels.push(label); valveWarnings.push({ ring, marker, label })
      })
      return null
    } })
    const pressureOf = pipe => {
      if (pipe.pressure == null) return null
      const loss = state.mode === 'burst' ? (affected.has(key(pipe.id)) ? 0.13 : 0.04) : state.mode === 'isolate' && affected.has(key(pipe.id)) ? 0.25 : 0
      return clamp(pipe.pressure + number(state.inletPressure, 0.42) - 0.42 - loss)
    }
    const pressureSource = () => state.mode === 'normal' && number(state.inletPressure, 0.42) === 0.42 ? '实测压力' : '推算压力'
    const applyScenario = () => {
      if (!data.length || !spray || !beacon || !alarmLabel || !updateHgl) return
      incident = data.find(p => key(p.id) === key(state.burst?.pipe?.id)) || data.find(p => p.tier === 2) || data[0]
      affected = new Set((state.burst?.affectedPipeIds || []).map(key))
      // 空数据演示隔离支管及下游入户；有分析数据则严格采用分析返回的影响集。
      if (!state.burst?.affectedPipeIds?.length) data.filter(p => topologyData.isDemo ? p.tier > 1 && Math.sign(p.points.at(-1).z) === Math.sign(incident.points.at(-1).z) : p.id === incident.id).forEach(p => affected.add(key(p.id)))
      affected.add(key(incident.id))
      let point = new THREE.CatmullRomCurve3(incident.points).getPoint(0.5)
      const burstPoint = state.burst?.point || state.burst?.burstPoint || state.burst?.location
      const bx = Number(Array.isArray(burstPoint) ? burstPoint[0] : burstPoint?.lng ?? state.burst?.lng), bz = Number(Array.isArray(burstPoint) ? burstPoint[1] : burstPoint?.lat ?? state.burst?.lat)
      if (Number.isFinite(bx) && Number.isFinite(bz) && incident.path?.length > 1) {
        let nearest = 0, distance = Infinity
        incident.path.forEach((coord, index) => { const d = (Number(coord[0]) - bx) ** 2 + (Number(coord[1]) - bz) ** 2; if (d < distance) { distance = d; nearest = index } })
        point = incident.points[nearest].clone()
      }
      spray.points.position.copy(point); beacon.group.position.copy(point).setY(-0.05)
      if (puddle?.parent) puddle.parent.position.set(point.x, 0, point.z)
      alarmLabel.anchor.copy(point).setY(2)
      alarmLabel.hidden = state.mode === 'normal'
      engine.labels.setHtml(alarmLabel, '<b>' + (state.mode === 'isolate' ? '关阀隔离 · 影响片区' : '爆管点 · 高速喷水') + '</b>')
      spray.points.visible = state.mode === 'burst'; beacon.group.visible = state.mode !== 'normal'
      valveWarnings.forEach(({ ring, marker, label }) => { const active = state.mode !== 'normal'; ring.visible = active; marker.visible = active; label.hidden = !active })
      flows.forEach(({ fx, pipe, label }) => {
        const pressure = pressureOf(pipe), flow = t29supfScalar(pipe, 'flowM3h')
        fx.mesh.visible = true
        if (pressure == null) setPipePressureGradient(fx, null, null)
        else {
          const drop = flow != null && flow > 0 ? Math.min(0.08, Math.max(0.025, flow / 10000)) : 0
          setPipePressureGradient(fx, pressure, Math.max(0.15, pressure - drop))
        }
        if (label) {
          const pressureText = pressure == null ? t29supfReadingText(pipe.readings?.pressMPa || pipe.readings?.press || { value: pipe.pressMPa, source: pipe.source, isDemo: pipe.isDemo, state: pipe.state, q: pipe.q, asOf: pipe.asOf }, 3, 'MPa') : pressure.toFixed(3) + ' MPa · ' + pressureSource()
          const flowText = t29supfReadingText(pipe.readings?.flowM3h || pipe.readings?.flow || { value: pipe.flowM3h, source: pipe.source, isDemo: pipe.isDemo, state: pipe.state, q: pipe.q, asOf: pipe.asOf }, 1, 'm³/h')
          engine.labels.setHtml(label, '<b>' + escape(pipe.name) + '</b><span>' + escape(pressureText) + ' · ' + escape(flowText) + '</span>')
          engine.labels.setClass(label, 'dma3d-isolated', state.mode === 'isolate' && affected.has(key(pipe.id)))
        }
      })
      updateHgl(pressureOf); engine.markActive()
    }
    loader = engine.mountProgressive(tasks, { root: world, onePerFrame: true, onDone: applyScenario })
    engine.options.onSelect = meta => { if (meta?.pickable) onPickPipe?.(meta.id) }
    engine.flyTo(new THREE.Vector3(44, 35, 44), new THREE.Vector3(0, 1, 0), 0)
    engine.controls.maxDistance = 140; engine.controls.minDistance = 16
    engine.setTick((t, dt) => {
      const flash = 0.5 + 0.5 * Math.sin(t * 6)
      flows.forEach(({ fx, pipe }) => {
        const closed = state.mode === 'isolate' && affected.has(key(pipe.id))
        const flow = t29supfScalar(pipe, 'flowM3h'), pressure = pressureOf(pipe)
        const t29supfMoving = flow != null && flow > 0
        fx.mesh.visible = true
        if (t29supfMoving) fx.update(closed ? 0 : dt)
        fx.mesh.material.emissive.setHex(!t29supfMoving ? 0x667a90 : closed ? P.fault : P.lineWaterArrow)
        fx.mesh.material.emissiveIntensity = !t29supfMoving ? 0 : closed ? 0.25 + flash * 0.8 : pressure == null ? 0.2 : 0.48
      })
      valveWarnings.forEach(({ ring, marker }, index) => { if (ring.visible) { ring.material.opacity = 0.45 + 0.45 * (0.5 + 0.5 * Math.sin(t * 4 + index)); marker.position.y = 0.16 + 0.08 * Math.sin(t * 3 + index) } })
      if (spray?.points.visible) spray.update(dt, clamp(state.inletPressure / 0.42, 0.4, 1.3))
      if (beacon?.group.visible) beacon.update(t, true)
      const rain = Number(state.storm?.rainMmH) || 0
      weather?.update?.(t, dt, rain / 100)
      if (puddle) { puddle.visible = state.mode === 'burst'; puddle.scale.setScalar(0.9 + 0.18 * (0.5 + 0.5 * Math.sin(t * 1.4))) }
    }, { continuous: !engine.lowGpu })
    return { total: topologyData.total, rendered: data.length, isDemo: topologyData.isDemo,
      setScenario(next) { if (!disposed) { state = { ...state, ...next }; applyScenario() } },
      setTheme(theme) { const day = theme !== 'night', color = day ? 0x0b1f38 : 0x040b16; if (engine.scene.background?.isColor) engine.scene.background.setHex(color); engine.renderer?.setClearColor?.(color, 1); themeLights.forEach(({ node, intensity }) => { node.intensity = intensity * (day ? 1 : 0.38) }); engine.markActive() },
      setCutaway(opacity) { cutawayOpacity = opacity; world.traverse(node => { if (node.userData?.cutaway) node.traverse(part => { if (part.material) { part.material.opacity = opacity; part.material.transparent = opacity < 1; part.material.needsUpdate = true } }) }); engine.markActive() },
      dispose() { engine.options.onSelect = undefined; dispose() },
    }
  } catch (error) { dispose(); throw error }
}
