import * as THREE from 'three'
import { WaterEffects } from '../../../components/twin3d'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { PIEZOMETERS, seepageState } from './seepageState.js'

export const meta = { type: 'hyd_seepage_hazard', name: '堤防暴雨渗流与险情', refs: [], size: { w: 64, d: 52, h: 15 } }
const mat = (color, options = {}) => new THREE.MeshStandardMaterial({ color, roughness: 0.45, ...options })
const line = (a, b, color, radius = 0.07) => {
  const start = new THREE.Vector3(...a), end = new THREE.Vector3(...b), delta = end.clone().sub(start)
  const mesh = new THREE.Mesh(new THREE.CylinderGeometry(radius, radius, delta.length(), 8), mat(color, { emissive: color, emissiveIntensity: 0.22 }))
  mesh.position.copy(start.add(end).multiplyScalar(0.5)); mesh.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), delta.normalize()); return mesh
}
function makeSeepageSurface(lowGpu = false) {
  const nx = lowGpu ? 32 : 52, nz = lowGpu ? 22 : 36, geo = new THREE.BufferGeometry(), positions = [], colors = [], indices = []
  for (let ix = 0; ix <= nx; ix++) {
    const x = -32 + 64 * ix / nx
    for (let iz = 0; iz <= nz; iz++) {
      const t = iz / nz, z = -12.5 + t * 33
      positions.push(x, 2.0, z); colors.push(1, 1, 1)
      if (ix < nx && iz < nz) { const a = ix * (nz + 1) + iz, b = a + nz + 1; indices.push(a, b, a + 1, b, b + 1, a + 1) }
    }
  }
  geo.setIndex(indices); geo.setAttribute('position', new THREE.Float32BufferAttribute(positions, 3)); geo.setAttribute('color', new THREE.Float32BufferAttribute(colors, 3)); geo.computeVertexNormals()
  const surface = new THREE.Mesh(geo, new THREE.MeshStandardMaterial({ vertexColors: true, side: THREE.DoubleSide, transparent: true, opacity: lowGpu ? 0.68 : 0.82, roughness: 0.28, metalness: 0.08, depthWrite: false }))
  surface.name = '三维渗压浸润面'; surface.userData.noPick = true; surface.userData.grid = { nx, nz }; return surface
}

export function buildHazards(opts = {}) {
  const { levee = {}, hazards = [], activeKind = hazards[0]?.kind, level = levee.level ?? 4, rainIntensity = 0, riverBackwaterM = 0, lowGpu = false } = opts
  let currentLevee = levee, currentHazards = hazards, currentKind = String(activeKind || '')
  let currentRain = Number(rainIntensity) || 0, currentBackwater = Number(riverBackwaterM) || 0
  const g = new THREE.Group(); g.name = 'seepage-hazard-layer'
  const surface = makeSeepageSurface(lowGpu); g.add(surface)
  const sectionSegments = lowGpu ? 32 : 64
  const sectionGeometry = new THREE.BufferGeometry(), sectionPositions = new Float32Array((sectionSegments + 1) * 6), sectionIndices = []
  const linePositions = new Float32Array((sectionSegments + 1) * 3)
  for (let i = 0; i < sectionSegments; i++) { const a = i * 2; sectionIndices.push(a, a + 1, a + 2, a + 1, a + 3, a + 2) }
  sectionGeometry.setAttribute('position', new THREE.BufferAttribute(sectionPositions, 3).setUsage(THREE.DynamicDrawUsage)); sectionGeometry.setIndex(sectionIndices)
  const sectionMaterial = mat(0x35ccdf, { transparent: true, opacity: 0.62, depthWrite: false, side: THREE.DoubleSide })
  const section = new THREE.Mesh(sectionGeometry, sectionMaterial); section.name = '堤身浸润线动态断面'; section.userData.noPick = true; section.userData.noClip = true; g.add(section)
  const phreaticGeometry = new THREE.BufferGeometry(); phreaticGeometry.setAttribute('position', new THREE.BufferAttribute(linePositions, 3).setUsage(THREE.DynamicDrawUsage))
  const phreaticMaterial = new THREE.LineBasicMaterial({ color: 0x7df5ff })
  const phreaticLine = new THREE.Line(phreaticGeometry, phreaticMaterial); phreaticLine.name = '断面浸润线'; phreaticLine.userData.noClip = true; g.add(phreaticLine)
  const riverFx = WaterEffects.createWaterSurface({ width: 64, depth: 28, color: 0x2585a5, opacity: lowGpu ? 0.62 : 0.72, segX: lowGpu ? 28 : 56, segZ: lowGpu ? 10 : 18, waveAmp: 0.1 })
  const river = riverFx.mesh; river.position.set(0, level, -23); river.name = '外江水面'; g.add(river)
  const baseLv = Number(levee.baseLv ?? 0), crest = Number(levee.crest ?? 10)
  let currentLevel = Number(level)
  let lastSurfaceState = null
  const seepageColor = new THREE.Color()
  const elevationY = value => (Number(value) - baseLv) / Math.max(1, crest - baseLv) * 10
  const warn = elevationY(levee.warn ?? (baseLv + (crest - baseLv) * 0.75)), guard = elevationY(levee.guard ?? (baseLv + (crest - baseLv) * 0.9))
  g.add(line([-32, warn, -8.35], [32, warn, -8.35], 0xffd44d, 0.055)); g.add(line([-32, guard, -8.35], [32, guard, -8.35], 0xff5353, 0.065))
  // 五根玻璃测压管与断面使用同一水头模型，蓝—黄—红同步渐变。
  const piezos = []
  for (const { id, x, z, base } of PIEZOMETERS) {
    const glass = new THREE.Mesh(new THREE.CylinderGeometry(0.24, 0.24, 6.8, 16, 1, true), mat(0x86d8ef, { transparent: true, opacity: 0.2, depthWrite: false, side: THREE.DoubleSide }))
    glass.position.set(x, base + 3.4, z); g.add(glass)
    const water = new THREE.Mesh(new THREE.CylinderGeometry(0.17, 0.17, 1, 12), mat(0x38bdf8, { transparent: true, opacity: 0.82, emissive: 0x087cb1, emissiveIntensity: 0.3 }))
    water.name = id + ' 渗压读数柱'; water.position.set(x, base + 0.5, z); g.add(water); piezos.push({ water, base, material: water.material })
    for (const y of [base, base + 6.8]) g.add(new THREE.Mesh(new THREE.TorusGeometry(0.24, 0.035, 8, 20), M.metal.clone()).translateX(x).translateY(y).translateZ(z))
  }
  // GNSS 墩与方向箭头。
  const arrows = []
  for (const x of [-22, 22]) {
    const pier = new THREE.Mesh(new THREE.CylinderGeometry(0.38, 0.48, 1.3, 8), M.concreteLight.clone()); pier.position.set(x, 10.2, 2.8); g.add(pier)
    const arrow = new THREE.ArrowHelper(new THREE.Vector3(0, 0, 1), new THREE.Vector3(x, 11.2, 2.8), 1.5, 0xff4545, 0.45, 0.28); arrow.visible = false; g.add(arrow); arrows.push(arrow)
  }
  const fx = new THREE.Group(), variants = new Map(); g.add(fx)
  for (const kind of ['管涌', '滑坡', '漫溢']) {
    const variant = new THREE.Group(); variant.name = '险情效果-' + kind; fx.add(variant); variants.set(kind, variant)
    if (kind === '管涌') {
    const center = new THREE.Vector3(11, 0.2, 24.5), count = lowGpu ? 32 : 96, coords = new Float32Array(count * 3), phases = Array.from({ length: count }, (_, i) => i * 2.399)
    const particleGeo = new THREE.BufferGeometry(); particleGeo.setAttribute('position', new THREE.BufferAttribute(coords, 3))
    const particleMat = new THREE.PointsMaterial({ color: 0xb79564, size: 0.2, transparent: true, opacity: 0.88, depthWrite: false })
    const particles = new THREE.Points(particleGeo, particleMat); variant.add(particles)
    const ring = new THREE.Mesh(new THREE.TorusGeometry(1.05, 0.11, 8, 48), mat(0xff3333, { emissive: 0xff2222, emissiveIntensity: 0.9, transparent: true, opacity: 0.85 })); ring.rotation.x = -Math.PI / 2; ring.position.set(center.x, 0.15, center.z); variant.add(ring)
    variant.userData.animateFx = t => { const spread = 1 + Math.min(1.4, currentRain * 0.9 + currentBackwater * 0.12), pulse = spread * (0.78 + 0.35 * (0.5 + 0.5 * Math.sin(t * 4))); ring.scale.set(pulse, pulse, 1); phases.forEach((phase, i) => { const q = (t * (0.75 + currentRain * 1.3) + phase) % 1; coords.set([center.x + Math.sin(phase + t * 3) * q * spread, center.y + q * 2.3, center.z + Math.cos(phase + t * 3) * q * spread], i * 3) }); particleGeo.attributes.position.needsUpdate = true }
    } else if (kind === '滑坡') {
    const slipFaces = []
    for (let i = 0; i < 4; i++) { const curve = new THREE.QuadraticBezierCurve3(new THREE.Vector3(-3 + i * 0.3, 5.6 - i * 0.2, 5.7), new THREE.Vector3(0.5, 5.1 - i * 0.2, 6.9), new THREE.Vector3(4.4, 4.5 - i * 0.2, 5.8)); const mesh = new THREE.Mesh(new THREE.TubeGeometry(curve, 32, 0.055, 6, false), mat(0xff3232, { emissive: 0xc40000, emissiveIntensity: 1.1 })); variant.add(mesh); slipFaces.push(mesh) }
    const sign = new THREE.Mesh(new THREE.ConeGeometry(0.42, 1.0, 3), mat(0xff3131, { emissive: 0xc40000, emissiveIntensity: 0.7 })); sign.position.set(0, 7.5, 6.4); variant.add(sign)
    variant.userData.animateFx = t => slipFaces.forEach((face, i) => { face.position.z = Math.sin(t * 1.8 + i * 0.35) * 0.18; face.position.y = -0.12 - 0.08 * (0.5 + 0.5 * Math.sin(t * 1.8 + i)) })
    } else {
    const sheetMat = new THREE.MeshStandardMaterial({ color: 0x55c9ef, transparent: true, opacity: 0.76, side: THREE.DoubleSide, emissive: 0x08799d, emissiveIntensity: 0.35 })
    const sheet = new THREE.Mesh(new THREE.PlaneGeometry(8, 1.8), sheetMat); sheet.position.set(0, 10.0, -4.1); sheet.rotation.x = -0.45; variant.add(sheet)
    for (let i = 0; i < 9; i++) { const bag = new THREE.Mesh(new THREE.CapsuleGeometry(0.22, 0.48, 4, 8), M.concrete.clone()); bag.rotation.z = Math.PI / 2; bag.position.set(-3.3 + i * 0.82, 10.0, 3.4); variant.add(bag) }
    variant.userData.animateFx = t => { sheet.position.z = -4.1 + Math.sin(t * 2.2) * 0.17; sheet.position.y = Math.max(9.7, (currentLevel - baseLv) / Math.max(1, crest - baseLv) * 10); sheet.material.opacity = 0.55 + (0.5 + 0.5 * Math.sin(t * 3)) * 0.25 }
    }
  }
  const syncHazardVisibility = () => {
    for (const [kind, variant] of variants) variant.visible = currentKind.includes(kind)
    const alert = currentRain >= 0.6 || ['超警戒', '超保证'].includes(currentLevee.state) || currentHazards.some(hazard => hazard.grade === '重大' || hazard.grade === '较大')
    arrows.forEach(arrow => { arrow.visible = alert })
  }
  g.userData.updateLevel = next => {
    currentLevel = Number(next)
    const surfaceState = [currentLevel, currentRain, currentBackwater, currentLevee.baseLv, currentLevee.crest, currentLevee.warn, currentLevee.guard].join('|')
    if (surfaceState === lastSurfaceState) return
    lastSurfaceState = surfaceState
    const state = seepageState(currentLevee, currentLevel, currentRain, currentBackwater)
    riverFx.setLevel(state.riverY)
    seepageColor.setHSL(0.54 * (1 - state.risk), 0.88, 0.54)
    sectionMaterial.color.copy(seepageColor); phreaticMaterial.color.copy(seepageColor)
    piezos.forEach(({ water, base, material }, index) => {
      const { height, head } = state.readings[index]
      water.visible = height > 0.001; water.scale.y = Math.max(0.001, height); water.position.y = base + height / 2
      material.color.copy(seepageColor); water.userData.reading = head
    })
    for (let i = 0; i <= sectionSegments; i++) {
      const z = -21 + i / sectionSegments * 47, head = state.headAt(z)
      sectionPositions.set([32.12, 0, z, 32.12, head, z], i * 6); linePositions.set([32.2, head + 0.03, z], i * 3)
    }
    sectionGeometry.attributes.position.needsUpdate = true; sectionGeometry.computeVertexNormals(); sectionGeometry.computeBoundingSphere()
    phreaticGeometry.attributes.position.needsUpdate = true; phreaticGeometry.computeBoundingSphere()
    g.userData.seepageReadings = state.readings
    const pos = surface.geometry.attributes.position, colors = surface.geometry.attributes.color
    let i = 0
    const { nx, nz } = surface.userData.grid
    for (let ix = 0; ix <= nx; ix++) for (let iz = 0; iz <= nz; iz++) {
      const t = iz / nz, z = -12.5 + t * 33, head = state.headAt(z)
      pos.setY(i, head)
      seepageColor.setHSL(0.54 * (1 - state.risk) + t * 0.04, 0.9, 0.5); colors.setXYZ(i, seepageColor.r, seepageColor.g, seepageColor.b); i++
    }
    pos.needsUpdate = true; colors.needsUpdate = true; surface.geometry.computeVertexNormals()
  }
  g.userData.setConditions = ({ rainIntensity: rain = currentRain, riverBackwaterM: backwater = currentBackwater } = {}) => {
    currentRain = Math.max(0, Number(rain) || 0); currentBackwater = Number(backwater) || 0
    g.userData.updateLevel(currentLevel)
  }
  g.userData.animate = (t = 0) => {
    riverFx.update(t); g.userData.updateLevel(currentLevel)
    for (const [kind, variant] of variants) if (variant.visible) variant.userData.animateFx?.(t)
    syncHazardVisibility()
    arrows.forEach((a, i) => { if (a.visible) { const pulse = 0.84 + 0.2 * (0.5 + 0.5 * Math.sin(t * 5 + i)); a.setLength(1.5 * pulse, 0.45 * pulse, 0.28 * pulse) } })
  }
  g.userData.labelAnchor = new THREE.Vector3(0, 13, 8)
  g.userData.equip = [
    { key: 'seepage-cloud', category: '渗流监测', name: '三维渗压浸润面', object: surface },
    { key: 'river-level', category: '水位监测', name: '外江水位波面', object: river },
  ]
  g.userData.updateState = state => {
    if (state?.levee) currentLevee = state.levee
    if (Array.isArray(state?.hazards)) currentHazards = state.hazards
    if (state?.activeKind !== undefined) currentKind = String(state.activeKind || '')
    if (Number.isFinite(Number(state?.level))) g.userData.updateLevel(Number(state.level))
    if (Number.isFinite(Number(state?.rainIntensity)) || Number.isFinite(Number(state?.riverBackwaterM))) {
      g.userData.setConditions({ rainIntensity: state?.rainIntensity, riverBackwaterM: state?.riverBackwaterM })
    }
    syncHazardVisibility()
  }
  g.userData.updateLevel(level)
  syncHazardVisibility()
  return g
}

export const build = buildHazards
