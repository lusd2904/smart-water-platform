import * as THREE from 'three'
import { P, C } from '../../pages/wwtp/twin3d/core/palette.js'

const disposeMaterial = material => {
  for (const m of Array.isArray(material) ? material : [material]) {
    if (!m) continue
    for (const value of Object.values(m)) if (value?.isTexture) value.dispose()
    m.dispose()
  }
}
const release = object => {
  object?.traverse?.(node => { node.geometry?.dispose(); disposeMaterial(node.material) })
}
function arrowTexture(color) {
  const canvas = document.createElement('canvas'); canvas.width = 128; canvas.height = 64
  const ctx = canvas.getContext('2d'); ctx.clearRect(0, 0, 128, 64)
  ctx.fillStyle = '#' + new THREE.Color(color).getHexString()
  for (let x = -24; x < 152; x += 48) {
    ctx.beginPath(); ctx.moveTo(x, 8); ctx.lineTo(x + 24, 32); ctx.lineTo(x, 56); ctx.lineTo(x + 8, 32); ctx.closePath(); ctx.fill()
  }
  const texture = new THREE.CanvasTexture(canvas); texture.colorSpace = THREE.SRGBColorSpace
  texture.wrapS = texture.wrapT = THREE.RepeatWrapping; texture.repeat.set(2.5, 1)
  texture.userData.arrowColor = color; return texture
}
function pathCurve(points) {
  return new THREE.CatmullRomCurve3(points.map(p => p.length === 2 ? new THREE.Vector3(p[0], 0, p[1]) : new THREE.Vector3(p[0], p[1], p[2])))
}
function pathRibbonGeometry(curve, width, yOffset) {
  const segments = Math.max(24, curve.points.length * 16), positions = [], uvs = [], indices = []
  const up = new THREE.Vector3(0, 1, 0), tangent = new THREE.Vector3(), side = new THREE.Vector3()
  for (let i = 0; i <= segments; i++) {
    const t = i / segments, center = curve.getPointAt(t); curve.getTangentAt(t, tangent)
    side.crossVectors(tangent, up).normalize(); if (side.lengthSq() < 0.001) side.set(1, 0, 0)
    center.y += yOffset
    for (const sign of [-1, 1]) {
      const p = center.clone().addScaledVector(side, sign * width / 2)
      positions.push(p.x, p.y, p.z); uvs.push(t * 4, sign > 0 ? 1 : 0)
    }
    if (i < segments) { const a = i * 2; indices.push(a, a + 1, a + 2, a + 1, a + 3, a + 2) }
  }
  const geo = new THREE.BufferGeometry(); geo.setAttribute('position', new THREE.Float32BufferAttribute(positions, 3)); geo.setAttribute('uv', new THREE.Float32BufferAttribute(uvs, 2)); geo.setIndex(indices); geo.computeVertexNormals(); return geo
}

export function createWaterSurface({ width = 20, depth = 12, color = P.clarified, opacity = 0.82, segX = 24, segZ = 24, waveAmp = 0.06 } = {}) {
  const geometry = new THREE.PlaneGeometry(width, depth, segX, segZ); geometry.rotateX(-Math.PI / 2)
  const positions = geometry.attributes.position, base = Float32Array.from(positions.array)
  const material = new THREE.MeshStandardMaterial({ color, transparent: opacity < 1, opacity, roughness: 0.22, metalness: 0.06, side: THREE.DoubleSide })
  const mesh = new THREE.Mesh(geometry, material); mesh.receiveShadow = true; mesh.userData.waterSurface = true; mesh.userData.materialMutable = true
  let lastUpdate = -Infinity, lastPhase = null
  return { mesh, update(t = 0, force = false) {
    const phase = Math.floor(t * 30)
    if (!force && (phase === lastPhase || (t - lastUpdate < 1 / 30))) return
    lastPhase = phase; lastUpdate = t
    for (let i = 0; i < positions.count; i++) { const x = base[i * 3], z = base[i * 3 + 2]; positions.setY(i, base[i * 3 + 1] + waveAmp * (Math.sin(x * 0.72 + t * 1.7) * 0.58 + Math.sin(z * 0.93 - t * 1.25) * 0.42 + Math.sin((x + z) * 0.42 + t * 0.8) * 0.25)) }
    positions.needsUpdate = true; geometry.computeVertexNormals()
  }, setLevel(y) { mesh.position.y = y }, setColor(hex) { mesh.material.color.set(hex) }, dispose() { geometry.dispose(); material.dispose(); if (mesh.material !== material) mesh.material.dispose() } }
}

export function createWeatherAtmosphere(scene, { area = [120, 120], height = 42, count = 700, stormIntensity: initialIntensity = 0, weatherTier = 'clear' } = {}) {
  const simple = !!scene.userData?.lowGpu
  count = simple ? Math.min(192, Math.max(120, count)) : count
  const group = new THREE.Group(); group.name = 'TwinWeatherAtmosphere'; group.userData.materialMutable = true; scene.add(group)
  const previous = { fog: scene.fog, background: scene.background, environmentIntensity: scene.environmentIntensity }
  let originalBackgroundColor = previous.background?.isColor ? previous.background.clone() : null
  let appliedBackground = scene.background
  let appliedFog = scene.fog, appliedEnvironmentIntensity = scene.environmentIntensity
  const fogColor = new THREE.Color(0x091626), clearSkyColor = new THREE.Color(0x0b1f38), stormSkyColor = new THREE.Color(0x050e1a)
  const fog = new THREE.FogExp2(fogColor, 0.00001)
  const lights = []
  scene.traverse(object => { if (object.isLight) lights.push({ object, intensity: object.intensity, appliedIntensity: object.intensity }) })
  const rainLayers = []
  const createRainLayer = (layerCount, speedScale, lengthScale, opacity) => {
    const geometry = new THREE.BufferGeometry(), positions = new Float32Array(layerCount * 6)
    geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3))
    const material = new THREE.LineBasicMaterial({ color: 0xc8ecff, transparent: true, opacity: simple ? Math.min(0.92, opacity * 1.8) : opacity, depthWrite: false })
    const lines = new THREE.LineSegments(geometry, material); group.add(lines)
    const drops = Array.from({ length: layerCount }, () => ({ x: (Math.random() - 0.5) * area[0], y: Math.random() * height, z: (Math.random() - 0.5) * area[1], speed: (18 + Math.random() * 17) * speedScale, sway: Math.random() * 0.8, length: (0.6 + Math.random() * 0.8) * lengthScale }))
    rainLayers.push({ geometry, lines, drops, positions, opacity: material.opacity })
  }
  createRainLayer(count, 1, simple ? 1.6 : 1, 0.48)
  createRainLayer(Math.max(18, Math.round(count * 0.52)), 0.72, simple ? 1.25 : 0.68, simple ? 0.5 : 0.22)
  createRainLayer(Math.max(12, Math.round(count * 0.28)), 1.22, simple ? 1.8 : 1.45, simple ? 0.42 : 0.18)
  const clouds = []
  {
    for (let i = 0; i < (simple ? 3 : 7); i++) {
      const geometry = new THREE.SphereGeometry(1, simple ? 10 : 14, simple ? 6 : 9)
      const material = new THREE.MeshBasicMaterial({ color: 0x2c3e52, transparent: true, opacity: 0, depthWrite: false, side: THREE.DoubleSide })
      const cloud = new THREE.Mesh(geometry, material)
      cloud.position.set((i - (simple ? 1 : 3)) * area[0] * 0.24, height * (0.72 + (i % 3) * 0.045), (i % 2 ? 1 : -1) * area[1] * 0.22)
      cloud.scale.set(area[0] * (0.16 + (i % 3) * 0.035), height * 0.055, area[1] * (0.13 + (i % 2) * 0.04))
      cloud.userData.drift = 0.12 + (i % 3) * 0.035
      cloud.userData.baseScaleY = cloud.scale.y
      group.add(cloud); clouds.push(cloud)
    }
  }
  const rippleCount = simple ? 0 : Math.max(12, Math.min(36, Math.round(count / 24))), ripples = []
  for (let i = 0; i < rippleCount; i++) {
    const rings = []
    for (let layer = 0; layer < 3; layer++) {
      const material = new THREE.MeshBasicMaterial({ color: 0x9bbbd0, transparent: true, opacity: 0, side: THREE.DoubleSide, depthWrite: false })
      const ring = new THREE.Mesh(new THREE.RingGeometry(0.12, 0.19, 20), material); ring.rotation.x = -Math.PI / 2; ring.position.y = 0.035 + layer * 0.004; group.add(ring); rings.push(ring)
    }
    ripples.push({ rings, x: (Math.random() - 0.5) * area[0] * 0.82, z: (Math.random() - 0.5) * area[1] * 0.82, phase: Math.random(), speed: 0.32 + Math.random() * 0.38 })
  }
  let intensity = 0, elapsed = 0, lightningAt = 4 + Math.random() * 9, lightning = 0, disposed = false
  function update(t, dt, stormIntensity = initialIntensity) {
    if (disposed) return
    if (scene.background !== appliedBackground) {
      previous.background = scene.background
      originalBackgroundColor = scene.background?.isColor ? scene.background.clone() : null
    }
    if (scene.fog !== appliedFog) previous.fog = scene.fog
    if (scene.environmentIntensity !== appliedEnvironmentIntensity) previous.environmentIntensity = scene.environmentIntensity
    for (const entry of lights) if (entry.object.intensity !== entry.appliedIntensity) entry.intensity = entry.object.intensity
    const target = THREE.MathUtils.clamp(stormIntensity, 0, 1), delta = Math.max(0, Math.min(dt || 0, 0.1))
    intensity += (target - intensity) * Math.min(1, delta * 8 + (target > 0 && intensity === 0 ? 0.55 : 0))
    if (intensity < 0.002) intensity = 0
    elapsed += delta
    group.visible = intensity > 0
    const darkness = intensity * 0.58
    {
      scene.fog = intensity ? fog : previous.fog
      fog.color.copy(clearSkyColor.clone().lerp(fogColor, intensity))
      fog.density = 0.00008 + intensity * 0.0022
      if (intensity) {
        scene.background = (originalBackgroundColor || clearSkyColor).clone().lerp(stormSkyColor, intensity * 0.9)
        scene.environmentIntensity = (previous.environmentIntensity ?? 1) * (1 - darkness)
      } else { scene.background = previous.background; scene.environmentIntensity = previous.environmentIntensity }
      appliedBackground = scene.background
      appliedFog = scene.fog; appliedEnvironmentIntensity = scene.environmentIntensity
      const derivedTier = intensity >= 0.84 ? 'extreme' : intensity >= 0.65 ? 'storm' : intensity >= 0.44 ? 'heavy' : intensity >= 0.23 ? 'moderate' : intensity >= 0.06 ? 'light' : 'clear'
      const tier = weatherTier === 'clear' ? derivedTier : weatherTier
      const tierBoost = tier === 'extreme' ? 1 : tier === 'storm' ? 0.88 : tier === 'heavy' ? 0.76 : tier === 'moderate' ? 0.62 : tier === 'light' ? 0.46 : 0.3
      clouds.forEach((cloud, i) => { cloud.position.x += delta * cloud.userData.drift * (i % 2 ? 1 : -1); if (cloud.position.x > area[0] * 0.7) cloud.position.x = -area[0] * 0.7; if (cloud.position.x < -area[0] * 0.7) cloud.position.x = area[0] * 0.7; cloud.scale.y = cloud.userData.baseScaleY * (0.25 + intensity * 1.2); cloud.material.opacity = intensity * (0.12 + 0.5 * tierBoost) * (0.82 + (i % 3) * 0.08); cloud.material.color.set(0x2c3e52) })
      for (const entry of lights) { entry.object.intensity = entry.intensity * (1 - darkness) + (lightning > 0 ? entry.intensity * lightning * 0.8 : 0); entry.appliedIntensity = entry.object.intensity }
      lightning = Math.max(0, lightning - delta * 2.3)
      if (intensity >= 0.75 && elapsed >= lightningAt) { lightning = 0.8 + Math.random() * 0.5; lightningAt = elapsed + 7 + Math.random() * 15 }
    }
    if (!intensity) { rainLayers.forEach(layer => { layer.lines.visible = false }); return }
    rainLayers.forEach((layer, layerIndex) => {
      const slant = intensity * (0.18 + layerIndex * 0.14)
      layer.drops.forEach((drop, i) => {
        drop.y -= drop.speed * delta * (0.35 + intensity * 0.9); drop.x += delta * (drop.sway + intensity * (3 + layerIndex * 1.5))
        if (drop.y < 0) { drop.y = height * (0.55 + Math.random() * 0.45); drop.x = (Math.random() - 0.5) * area[0]; drop.z = (Math.random() - 0.5) * area[1] }
        const j = i * 6; layer.positions[j] = drop.x - slant * drop.length; layer.positions[j + 1] = Math.min(height, drop.y + drop.length * (0.8 + intensity * 1.6)); layer.positions[j + 2] = drop.z; layer.positions[j + 3] = drop.x; layer.positions[j + 4] = drop.y; layer.positions[j + 5] = drop.z
      })
      layer.geometry.attributes.position.needsUpdate = true; layer.lines.visible = true; layer.lines.material.opacity = Math.min(1, layer.opacity * (0.3 + intensity))
    })
    ripples.forEach(ripple => { ripple.phase = (ripple.phase + delta * ripple.speed * (0.4 + intensity)) % 1; ripple.rings.forEach((ring, layer) => { ring.position.x = ripple.x; ring.position.z = ripple.z; const p = (ripple.phase + layer / 3) % 1; ring.scale.setScalar(0.45 + p * (2.5 + intensity)); ring.material.opacity = intensity * (1 - p) * 0.5 }) })
  }
  function dispose() { if (disposed) return; disposed = true; scene.remove(group); release(group); scene.fog = previous.fog; scene.background = previous.background; scene.environmentIntensity = previous.environmentIntensity; for (const entry of lights) entry.object.intensity = entry.intensity }
  return { group, update, dispose }
}

export function createFlowRibbon(points, { width = 0.8, color = C.lineWater, arrowColor = C.lineWaterArrow, speed = 0.8, yOffset = 0.05 } = {}) {
  const curve = pathCurve(points), texture = arrowTexture(arrowColor)
  const group = new THREE.Group(); group.userData.materialMutable = true
  const baseGeo = pathRibbonGeometry(curve, width, yOffset), arrowGeo = pathRibbonGeometry(curve, width * 0.82, yOffset + 0.008)
  const baseMat = new THREE.MeshBasicMaterial({ color, transparent: true, opacity: 0.36, side: THREE.DoubleSide, depthWrite: false })
  const arrowMat = new THREE.MeshBasicMaterial({ color: 0xffffff, map: texture, transparent: true, opacity: 0.94, side: THREE.DoubleSide, depthWrite: false })
  const base = new THREE.Mesh(baseGeo, baseMat), arrows = new THREE.Mesh(arrowGeo, arrowMat)
  base.renderOrder = 2; arrows.renderOrder = 3; group.add(base, arrows)
  return { mesh: group, update(dt = 0) { texture.offset.x = (texture.offset.x - speed * dt) % 1 }, dispose() { baseGeo.dispose(); arrowGeo.dispose(); baseMat.dispose(); arrowMat.dispose(); for (const mesh of [base, arrows]) if (mesh.material !== (mesh === base ? baseMat : arrowMat)) mesh.material.dispose(); texture.dispose() } }
}

export function createFlowPipe(points, { radius = 0.25, color = C.lineWater, arrowColor = C.lineWaterArrow, speed = 0.9 } = {}) {
  const curve = pathCurve(points), texture = arrowTexture(arrowColor)
  const material = new THREE.MeshStandardMaterial({ color, emissive: arrowColor, emissiveIntensity: 0.5, emissiveMap: texture, roughness: 0.28, metalness: 0.12 })
  const mesh = new THREE.Mesh(new THREE.TubeGeometry(curve, Math.max(32, points.length * 16), radius, 10, false), material); mesh.castShadow = true; mesh.userData.materialMutable = true
  return { mesh, update(dt = 0) { texture.offset.x = (texture.offset.x - speed * dt) % 1 }, dispose() { mesh.geometry.dispose(); material.dispose(); if (mesh.material !== material) mesh.material.dispose(); texture.dispose() } }
}

export function createBubbleField({ count = 120, area = [-5, 5, -3, 3], yMin = 0.2, yMax = 3.2, color = P.bubble, size = 0.14 } = {}) {
  const data = Array.from({ length: count }, () => ({ x: THREE.MathUtils.randFloat(area[0], area[1]), y: THREE.MathUtils.randFloat(yMin, yMax), z: THREE.MathUtils.randFloat(area[2], area[3]), phase: Math.random(), drift: THREE.MathUtils.randFloat(0.15, 0.5) }))
  const geo = new THREE.BufferGeometry(), coords = new Float32Array(count * 3)
  data.forEach((b, i) => coords.set([b.x, b.y, b.z], i * 3)); geo.setAttribute('position', new THREE.BufferAttribute(coords, 3))
  const mat = new THREE.PointsMaterial({ color, size, transparent: true, opacity: 0.76, depthWrite: false, sizeAttenuation: true })
  const points = new THREE.Points(geo, mat)
  return { points, update(dt = 0, active = true) { if (!active) return; data.forEach((b, i) => { b.y += b.drift * dt; b.x += Math.sin(b.phase + b.y * 1.7) * dt * 0.12; if (b.y > yMax) { b.y = yMin; b.x = THREE.MathUtils.randFloat(area[0], area[1]) } coords.set([b.x, b.y, b.z], i * 3) }); geo.attributes.position.needsUpdate = true }, dispose() { geo.dispose(); mat.dispose() } }
}

export function createSprayJet({ count = 180, origin = [0, 3, 0], dir = [1, -0.3, 0], spread = 0.6, speed = 6, width = 4, color = P.effluentHi } = {}) {
  const direction = new THREE.Vector3(...dir).normalize(), side = new THREE.Vector3().crossVectors(direction, new THREE.Vector3(0, 0, 1)).normalize(); if (side.lengthSq() < 0.01) side.set(1, 0, 0)
  const data = Array.from({ length: count }, () => ({ age: Math.random(), seed: Math.random() }))
  const geo = new THREE.BufferGeometry(), coords = new Float32Array(count * 3); geo.setAttribute('position', new THREE.BufferAttribute(coords, 3))
  const mat = new THREE.PointsMaterial({ color, size: 0.13, transparent: true, opacity: 0.9, depthWrite: false, sizeAttenuation: true }); const points = new THREE.Points(geo, mat)
  const update = (dt = 0, intensity = 1) => { const power = Math.max(0, intensity), launchSpeed = speed * (0.4 + power * 0.6); data.forEach((p, i) => { p.age += dt * (0.35 + power * 0.85); if (p.age > 1 || p.age < 0) p.age = Math.random() * 0.18; const t = p.age * (1.4 / Math.max(0.3, power)); const spreadX = (p.seed - 0.5) * spread * (0.3 + t); const lateral = (p.seed - 0.5) * width * 0.15; const v = new THREE.Vector3(...origin).addScaledVector(direction, launchSpeed * t).addScaledVector(side, spreadX + lateral); v.y -= 4.9 * t * t; coords.set([v.x, v.y, v.z], i * 3) }); geo.attributes.position.needsUpdate = true; points.geometry.setDrawRange(0, Math.floor(count * Math.min(1, power))) }
  update(0, 1); return { points, update, dispose() { geo.dispose(); mat.dispose() } }
}

export function createRainField({ count = 400, area = [80, 60], height = 28, color = 0xa5d8f3 } = {}) {
  const data = Array.from({ length: count }, () => ({ x: (Math.random() - 0.5) * area[0], y: Math.random() * height, z: (Math.random() - 0.5) * area[1], phase: Math.random() }))
  const coords = new Float32Array(count * 3), geo = new THREE.BufferGeometry(); geo.setAttribute('position', new THREE.BufferAttribute(coords, 3))
  const mat = new THREE.PointsMaterial({ color, size: 0.09, transparent: true, opacity: 0.58, depthWrite: false }); const points = new THREE.Points(geo, mat)
  return { points, update(dt = 0, intensity = 1) { const rate = Math.max(0, intensity); data.forEach((p, i) => { p.y -= dt * 19 * rate; p.x += dt * 1.6 * rate; if (p.y < 0) { p.y = height * Math.random(); p.x = (Math.random() - 0.5) * area[0]; p.z = (Math.random() - 0.5) * area[1] } coords.set([p.x, p.y, p.z], i * 3) }); geo.attributes.position.needsUpdate = true; points.geometry.setDrawRange(0, Math.floor(count * Math.min(1, rate))) }, dispose() { geo.dispose(); mat.dispose() } }
}

export function createBeaconRing({ radius = 2, height = 18, color = P.fault } = {}) {
  const group = new THREE.Group(), ringMat = new THREE.MeshBasicMaterial({ color, transparent: true, opacity: 0.72, side: THREE.DoubleSide, depthWrite: false }); group.userData.materialMutable = true
  const ring = new THREE.Mesh(new THREE.RingGeometry(radius * 0.82, radius, 64), ringMat); ring.rotation.x = -Math.PI / 2; ring.position.y = 0.04; group.add(ring)
  const canvas = document.createElement('canvas'); canvas.width = canvas.height = 2
  const ctx = canvas.getContext('2d'), grad = ctx.createLinearGradient(0, 0, 0, 2); grad.addColorStop(0, 'rgba(255,255,255,0)'); grad.addColorStop(0.15, 'rgba(255,255,255,.75)'); grad.addColorStop(0.7, 'rgba(255,255,255,.22)'); grad.addColorStop(1, 'rgba(255,255,255,0)'); ctx.fillStyle = grad; ctx.fillRect(0, 0, 2, 2)
  const texture = new THREE.CanvasTexture(canvas); texture.colorSpace = THREE.SRGBColorSpace; const beamMat = new THREE.MeshBasicMaterial({ color, map: texture, transparent: true, opacity: 0.42, blending: THREE.AdditiveBlending, depthWrite: false, side: THREE.DoubleSide })
  const beam = new THREE.Mesh(new THREE.CylinderGeometry(radius * 0.34, radius * 0.72, height, 24, 1, true), beamMat); beam.position.y = height / 2; group.add(beam)
  return { group, update(t = 0, active = true) { const pulse = active ? 0.62 + 0.38 * (0.5 + 0.5 * Math.sin(t * 3.2)) : 0.12; ring.material.opacity = pulse; ring.scale.setScalar(0.92 + (active ? 0.12 * Math.sin(t * 2.2) : 0)); beam.material.opacity = pulse * 0.58 }, setColor(hex) { ring.material.color.set(hex); beam.material.color.set(hex) }, dispose() { release(group); texture.dispose() } }
}

export const WaterEffects = Object.freeze({ createWaterSurface, createFlowRibbon, createFlowPipe, createBubbleField, createSprayJet, createRainField, createBeaconRing, createWeatherAtmosphere })
