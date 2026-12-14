import * as THREE from 'three'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { createProgressiveLoader } from '../../../components/twin3d/asyncLoader'
import { WaterEffects } from '../../../components/twin3d'

const MAX_PIPES = 380
const MAX_MANHOLES = 120
const HL_COLOR = 0xb37feb
const clamp = (v, a, b) => Math.max(a, Math.min(b, v))
const num = (v, fallback = 0) => Number.isFinite(Number(v)) ? Number(v) : fallback
const coord = p => {
  const lng = Array.isArray(p) ? p[0] : p?.lng, lat = Array.isArray(p) ? p[1] : p?.lat
  return lng != null && lat != null && lng !== '' && lat !== '' && Number.isFinite(Number(lng)) && Number.isFinite(Number(lat)) ? [Number(lng), Number(lat)] : null
}
const lineRow = row => {
  const pipe = Array.isArray(row) ? { id: row[0], kind: row[1], diameter: row[2], risk: row[3], coords: row[4] } : row || {}
  const coords = pipe.coords || pipe.coordinates
  return { ...pipe, diameter: num(pipe.diameter, 300), risk: num(pipe.risk), coords: Array.isArray(coords) ? coords.map(coord).filter(Boolean) : [] }
}
const manholeRow = row => Array.isArray(row) ? ({ id: row[0], code: row[1], kind: row[2], lng: row[3], lat: row[4], status: row[5], depth: num(row[6], 4) }) : row
const pipeKind = kind => /^(WS|污水|sewage|wastewater)/i.test(String(kind || '')) ? 'sewer' : /^(YS|雨水|storm)/i.test(String(kind || '')) ? 'storm' : 'other'
const ratio = value => { const parsed = Number(value); return Number.isFinite(parsed) ? clamp(parsed > 1 ? parsed / 100 : parsed, 0, 1) : 0 }
const pipeRisk = pipe => ratio(pipe.risk)
const pipeFullness = pipe => ratio(pipe.fullness ?? pipe.fillRatio ?? pipe.fill_ratio ?? pipe.fullnessRatio ?? pipe.saturation)
const pipeColor = (pipe, mode) => {
  const risk = pipeRisk(pipe), fullness = pipeFullness(pipe)
  if (risk >= 0.8 || fullness >= 0.9) return 0xff4d4f
  if (risk >= 0.6 || fullness >= 0.78) return 0xffa940
  if (mode === 'fullness') return fullness >= 0.68 ? 0xffa940 : 0x49dcb1
  if (mode === 'risk') return risk >= 0.4 ? 0xffd666 : 0x49dcb1
  return pipeKind(pipe.kind) === 'sewer' ? P.lineSludge : pipeKind(pipe.kind) === 'storm' ? P.lineWater : HL_COLOR
}
const pipeDepth = kind => pipeKind(kind) === 'sewer' ? 4.25 : pipeKind(kind) === 'storm' ? 2.15 : 3.3

function percentile(sorted, ratio) {
  const position = (sorted.length - 1) * ratio, lower = Math.floor(position), fraction = position - lower
  return sorted[lower] + (sorted[Math.min(lower + 1, sorted.length - 1)] - sorted[lower]) * fraction
}

export function robustBounds(points, trimRatio = 0.02) {
  const valid = Array.isArray(points) ? points.map(coord).filter(Boolean) : []
  if (!valid.length) return null
  const trim = Number.isFinite(Number(trimRatio)) ? clamp(Number(trimRatio), 0, 0.49) : 0.02
  const trimmedRange = values => {
    const sorted = values.sort((a, b) => a - b), last = sorted.length - 1
    const count = Math.min(Math.floor(sorted.length * trim), Math.floor(last / 2))
    return [percentile(sorted, count / Math.max(1, last)), percentile(sorted, (last - count) / Math.max(1, last))]
  }
  const [minLng, maxLng] = trimmedRange(valid.map(point => Number(point[0])))
  const [minLat, maxLat] = trimmedRange(valid.map(point => Number(point[1])))
  return { minLng, maxLng, minLat, maxLat }
}

function insideBounds(point, bounds) { return point[0] >= bounds.minLng && point[0] <= bounds.maxLng && point[1] >= bounds.minLat && point[1] <= bounds.maxLat }

function projectedData(lines, manholes) {
  const pipes = lines.filter(pipe => pipe.coords.length > 1)
  const anchorOf = pipe => { const points = pipe.coords.map(coord).filter(Boolean); return [points.reduce((sum, point) => sum + point[0], 0) / points.length, points.reduce((sum, point) => sum + point[1], 0) / points.length] }
  const anchors = pipes.map(anchorOf)
  const anchorBounds = robustBounds(anchors)
  const corePipes = anchorBounds ? pipes.filter(pipe => insideBounds(anchorOf(pipe), anchorBounds)) : []
  const holePoints = manholes.map(raw => { const h = manholeRow(raw); return [num(h.lng), num(h.lat)] })
  const fitBounds = robustBounds([...corePipes.flatMap(pipe => pipe.coords.map(coord).filter(Boolean)), ...(corePipes.length ? [] : holePoints)])
  if (!fitBounds) return null
  const lng0 = (fitBounds.minLng + fitBounds.maxLng) / 2
  const lat0 = (fitBounds.minLat + fitBounds.maxLat) / 2
  const cos = Math.cos(lat0 * Math.PI / 180)
  const width = Math.max((fitBounds.maxLng - fitBounds.minLng) * 111320 * cos, 1)
  const depth = Math.max((fitBounds.maxLat - fitBounds.minLat) * 110540, 1)
  const scale = 108 / Math.max(width, depth)
  const point = ([lng, lat]) => new THREE.Vector3((lng - lng0) * 111320 * cos * scale, 0, -(lat - lat0) * 110540 * scale)
  const farthest = [...pipes.flatMap(pipe => pipe.coords), ...holePoints].reduce((max, coordinate) => Math.max(max, point(coordinate).length()), 0)
  return { lng0, lat0, scale, fitBounds, farthest, point }
}

function canvasTexture(draw) {
  const canvas = document.createElement('canvas'); canvas.width = 512; canvas.height = 512
  const ctx = canvas.getContext('2d'); draw(ctx, canvas.width, canvas.height)
  const texture = new THREE.CanvasTexture(canvas); texture.colorSpace = THREE.SRGBColorSpace
  texture.wrapS = texture.wrapT = THREE.RepeatWrapping; texture.anisotropy = 2
  return texture
}
function geologyTexture(index) {
  const palettes = [['#34383a', '#45494a', '#252b2e'], ['#8a765c', '#a28b68', '#715e49'], ['#777366', '#938d7a', '#625e54'], ['#6a6254', '#83765f', '#504b43']]
  return canvasTexture((ctx, w, h) => {
    const colors = palettes[index], grad = ctx.createLinearGradient(0, 0, w, h); grad.addColorStop(0, colors[0]); grad.addColorStop(.5, colors[1]); grad.addColorStop(1, colors[2]); ctx.fillStyle = grad; ctx.fillRect(0, 0, w, h)
    for (let i = 0; i < 1200; i++) {
      const x = Math.random() * w, y = Math.random() * h, r = index === 3 ? 1 + Math.random() * 5 : 1 + Math.random() * 2
      ctx.fillStyle = index === 3 ? `rgba(202,185,146,${Math.random() * .22})` : `rgba(25,20,14,${Math.random() * .12})`
      ctx.beginPath(); ctx.ellipse(x, y, r * (index === 3 ? 1.6 : 1), r, Math.random(), 0, Math.PI * 2); ctx.fill()
    }
    if (index === 0) {
      ctx.strokeStyle = 'rgba(188,216,222,.4)'; ctx.lineWidth = 9
      for (const x of [94, 270, 426]) { ctx.beginPath(); ctx.moveTo(x, 0); ctx.lineTo(x - 35, h); ctx.stroke() }
      for (const y of [112, 308, 450]) { ctx.beginPath(); ctx.moveTo(0, y); ctx.lineTo(w, y - 42); ctx.stroke() }
      ctx.lineWidth = 1; ctx.strokeStyle = 'rgba(167,198,200,.3)'
      for (let x = 22; x < w; x += 88) for (let y = 24; y < h; y += 100) ctx.strokeRect(x, y, 54, 68)
    }
  })
}
function addBox(parent, w, h, d, x, y, z, material) {
  const mesh = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), material); mesh.position.set(x, y, z); parent.add(mesh); return mesh
}
function choosePipes(rows) {
  let remaining = MAX_PIPES
  return rows.map(lineRow).map(pipe => ({ ...pipe, coords: pipe.coords.filter((point, index, coords) => !index || point[0] !== coords[index - 1][0] || point[1] !== coords[index - 1][1]) })).filter(p => p.coords.length > 1).sort((a, b) => (b.diameter + b.risk * 2) - (a.diameter + a.risk * 2)).flatMap(pipe => {
    if (!remaining) return []
    const coords = pipe.coords.slice(0, remaining + 1); remaining -= coords.length - 1
    return [{ ...pipe, coords }]
  })
}

export function createUndergroundNetViews(camera, bounds, insets = {}) {
  const box = bounds?.isBox3 && !bounds.isEmpty() ? bounds : new THREE.Box3(new THREE.Vector3(-8, -8, -8), new THREE.Vector3(8, 0.5, 8))
  const center = box.getCenter(new THREE.Vector3())
  const tanY = Math.tan(THREE.MathUtils.degToRad((camera?.fov || 42) / 2))
  const tanX = tanY * Math.max(0.01, camera?.aspect || 1)
  const screenLeft = -1 + 2 * (insets.left || 0), screenRight = 1 - 2 * (insets.right || 0)
  const screenTop = 1 - 2 * (insets.top || 0), screenBottom = -1 + 2 * (insets.bottom || 0)
  const offsetX = (screenLeft + screenRight) / 2, offsetY = (screenTop + screenBottom) / 2
  const corners = []
  for (const x of [box.min.x, box.max.x]) for (const y of [box.min.y, box.max.y]) for (const z of [box.min.z, box.max.z]) corners.push(new THREE.Vector3(x, y, z).sub(center))
  const fit = (label, direction) => {
    const forward = new THREE.Vector3(...direction).normalize()
    const right = new THREE.Vector3().crossVectors(new THREE.Vector3(0, 1, 0), forward).normalize()
    const up = new THREE.Vector3().crossVectors(forward, right).normalize()
    // Project all eight corners into each view; keep 13% framing space on both axes.
    const distance = corners.reduce((max, corner) => {
      const point = corner.clone().multiplyScalar(1.13), x = point.dot(right) / tanX, y = point.dot(up) / tanY, z = point.dot(forward)
      return Math.max(max, (x + screenRight * z) / Math.max(.01, screenRight - offsetX), (-x - screenLeft * z) / Math.max(.01, offsetX - screenLeft), (y + screenTop * z) / Math.max(.01, screenTop - offsetY), (-y - screenBottom * z) / Math.max(.01, offsetY - screenBottom), z + (camera?.near || .2) * 2)
    }, 4)
    const target = center.clone().addScaledVector(right, -offsetX * distance * tanX).addScaledVector(up, -offsetY * distance * tanY)
    return { label, position: target.clone().addScaledVector(forward, distance).toArray(), target: target.toArray() }
  }
  return { all: fit('地下透视全景', [1, .8, 1]), top: fit('正射俯瞰', [0, 1, .001]), section: fit('低角度剖面', [1, .28, .12]) }
}
export function createUndergroundNetScene(engine, { lines = [], manholes = [], sensors = [], crossConnects = [], trace = null, colorMode = 'kind', shellAlpha = 0.58, storm = {}, stormRef, onLoadProgress, onPickPipe, onPickManhole } = {}) {
  const scene = engine?.root || engine?.scene || engine?.world || engine
  if (!scene?.add) return { dispose() {} }
  const root = new THREE.Group(); root.name = 'underground-net-scene'; scene.add(root)
  const selectedPipes = choosePipes(Array.isArray(lines) ? lines : [])
  const selectedHoles = (Array.isArray(manholes) ? manholes : []).map(manholeRow).filter(h => coord(h)).slice(0, MAX_MANHOLES)
  const hitTargets = [], projection = projectedData(selectedPipes, selectedHoles)
  if (!projection) { onLoadProgress?.(100); return { root, empty: true, dispose: () => { scene.remove(root); root.clear() } } }
  // Only the robust district extent drives framing; every selected outlier still gets a mesh.
  const extent = projection.fitBounds
  const bounds = new THREE.Box3().setFromPoints([projection.point([extent.minLng, extent.minLat]), projection.point([extent.maxLng, extent.maxLat])])
  bounds.min.y = -8; bounds.max.y = .6
  const center = bounds.getCenter(new THREE.Vector3()), size = bounds.getSize(new THREE.Vector3())
  const sceneSpan = Math.max(size.x, size.z, 12)
  const minimumRadius = sceneSpan * .00155
  const radiusOf = pipe => Math.max(minimumRadius, clamp(Math.sqrt(Math.max(80, num(pipe.diameter, 300)) / 300) * sceneSpan * .0019, 0, sceneSpan * .006))
  const groundWidth = Math.max(12, size.x * 1.13), groundDepth = Math.max(12, size.z * 1.13)
  const left = center.x - groundWidth / 2, back = center.z - groundDepth / 2
  const pending = [[], [], []]
  const shell = new THREE.Group(); shell.name = 'surface-shell'; shell.userData.shell = true; shell.userData.baseOpacity = shellAlpha; root.add(shell)
  const underground = new THREE.Group(); underground.name = 'geology-and-network'; root.add(underground)
  const terrainMaterials = [0, 1, 2, 3].map(i => new THREE.MeshStandardMaterial({ color: 0xffffff, map: geologyTexture(i), roughness: .95, transparent: i === 0, opacity: i === 0 ? shellAlpha : 1, depthWrite: i !== 0, side: THREE.DoubleSide }))
  const strata = [0, -1.5, -4, -8]
  pending[0].push(() => {
    const road = new THREE.Mesh(new THREE.PlaneGeometry(groundWidth, groundDepth), terrainMaterials[0]); road.userData.shell = true; road.userData.noClip = true; road.rotation.x = -Math.PI / 2; road.position.set(center.x, 0.025, center.z); shell.add(road)
    for (let i = 0; i < strata.length - 1; i++) { const top = strata[i], bottom = strata[i + 1], h = top - bottom, material = terrainMaterials[i + 1]
      // Leave the near sides open so the soil section cannot hide the pipes.
      addBox(underground, groundWidth, h, .6, center.x, (top + bottom) / 2, back, material)
      addBox(underground, .6, h, groundDepth, left, (top + bottom) / 2, center.z, material)
    }
    addBox(underground, groundWidth, .2, groundDepth, center.x, -8.1, center.z, terrainMaterials[3])
  })
  const pipeGroups = new Map(); let segmentCount = 0
  for (const p of selectedPipes) {
    if (segmentCount >= MAX_PIPES) break
    const color = pipeColor(p, colorMode), depth = pipeDepth(p.kind); p.depth = depth
    const radius = radiusOf(p), pts = p.coords.map(c => { const v = projection.point(coord(c)); v.y = -depth; return v })
    const alert = pipeRisk(p) >= .6 || pipeFullness(p) >= .78, key = color + ':' + alert
    if (!pipeGroups.has(key)) pipeGroups.set(key, { color, alert, entries: [] })
    const batch = pipeGroups.get(key); for (let i = 1; i < pts.length && segmentCount < MAX_PIPES; i++) if (pts[i - 1].distanceToSquared(pts[i]) >= .0001) { batch.entries.push({ a: pts[i - 1], b: pts[i], pipe: p, radius }); segmentCount++ }
  }
  const pipeMeshes = [], pipeGeometry = new THREE.CylinderGeometry(1, 1, 1, 10, 1, false), pipeAxis = new THREE.Vector3(0, 1, 0)
  const updatePipeInstances = mesh => {
    const dummy = new THREE.Object3D()
    mesh.userData.pipeEntries.forEach((entry, index) => {
      entry.radius = radiusOf(entry.pipe)
      const delta = new THREE.Vector3().subVectors(entry.b, entry.a)
      dummy.position.copy(entry.a).add(entry.b).multiplyScalar(.5); dummy.quaternion.setFromUnitVectors(pipeAxis, delta.clone().normalize()); dummy.scale.set(entry.radius, delta.length(), entry.radius); dummy.updateMatrix(); mesh.setMatrixAt(index, dummy.matrix)
    })
    mesh.instanceMatrix.needsUpdate = true; mesh.computeBoundingSphere()
  }
  for (const batch of pipeGroups.values()) {
    if (!batch.entries.length) continue
    const intensity = batch.alert ? .65 : .24
    const mesh = new THREE.InstancedMesh(pipeGeometry, new THREE.MeshStandardMaterial({ color: batch.color, metalness: .22, roughness: .4, emissive: batch.color, emissiveIntensity: intensity }), batch.entries.length)
    mesh.userData.pipeEntries = batch.entries; mesh.userData.baseEmissive = intensity; mesh.userData.baseColor = batch.color
    updatePipeInstances(mesh)
    batch.entries.forEach((entry, index) => hitTargets.push({ mesh, index, pipe: entry.pipe }))
    pipeMeshes.push(mesh)
  }
  pending[0].push(() => pipeMeshes.forEach(mesh => underground.add(mesh)))

  const manholeHits = [], holeObjects = selectedHoles.map((manhole, index) => ({ manhole, index, position: projection.point(coord(manhole)), depth: clamp(num(manhole.depth, 4), 1.5, 8) }))
  const holeRadius = Math.max(.5, sceneSpan * .004), holeDummy = new THREE.Object3D()
  const holeGeometry = new THREE.CylinderGeometry(1, 1, 1, 14, 1, true, Math.PI * .12, Math.PI * 1.58)
  const coverGeometry = new THREE.CylinderGeometry(1, 1, 1, 14)
  const shaftMesh = new THREE.InstancedMesh(holeGeometry, new THREE.MeshStandardMaterial({ color: 0xa9b5be, metalness: .2, roughness: .62, side: THREE.DoubleSide }), holeObjects.length)
  const coverMesh = new THREE.InstancedMesh(coverGeometry, new THREE.MeshStandardMaterial({ color: 0x9eb5c1, metalness: .5, roughness: .48 }), holeObjects.length)
  const waterMesh = new THREE.InstancedMesh(coverGeometry, new THREE.MeshStandardMaterial({ color: 0x2ebfe0, transparent: true, opacity: .78, emissive: 0x087caa, emissiveIntensity: .3 }), holeObjects.length)
  const barMesh = new THREE.InstancedMesh(coverGeometry, new THREE.MeshBasicMaterial({ color: 0x2ebfe0 }), holeObjects.length)
  const setCylinder = (mesh, index, position, y, radius, height) => {
    holeDummy.position.set(position.x, y, position.z); holeDummy.quaternion.identity()
    holeDummy.scale.set(radius, height, radius); holeDummy.updateMatrix(); mesh.setMatrixAt(index, holeDummy.matrix)
  }
  holeObjects.forEach((hole, index) => {
    setCylinder(shaftMesh, index, hole.position, -hole.depth / 2, holeRadius, hole.depth)
    setCylinder(coverMesh, index, hole.position, .12, holeRadius * 1.14, .16)
    setCylinder(waterMesh, index, hole.position, -hole.depth * .78, holeRadius * .6, .12)
    setCylinder(barMesh, index, hole.position, -.3, holeRadius * .24, .6)
    manholeHits.push({ index, manhole: hole.manhole, position: hole.position })
  })
  for (const mesh of [shaftMesh, coverMesh, waterMesh, barMesh]) { mesh.instanceMatrix.needsUpdate = true; mesh.computeBoundingSphere() }
  const junctionGeometry = new THREE.TorusGeometry(holeRadius * .76, holeRadius * .14, 7, 12, Math.PI)
  const junctions = new THREE.InstancedMesh(junctionGeometry, new THREE.MeshStandardMaterial({ color: 0x8a9ca5, metalness: .42, roughness: .42 }), holeObjects.length)
  holeObjects.forEach((hole, index) => {
    holeDummy.position.set(hole.position.x, -pipeDepth(hole.manhole.kind || 'WS'), hole.position.z); holeDummy.rotation.set(Math.PI / 2, 0, 0); holeDummy.scale.setScalar(1); holeDummy.updateMatrix(); junctions.setMatrixAt(index, holeDummy.matrix)
  })
  junctions.instanceMatrix.needsUpdate = true; junctions.computeBoundingSphere()
  pending[1].push(() => underground.add(shaftMesh, coverMesh, waterMesh, barMesh, junctions))
  const traceRows = Array.isArray(trace) ? trace : trace?.coordinates ? [trace] : trace?.lines || [], traceObjects = []
  const traceMat = new THREE.LineBasicMaterial({ color: 0xffe66d, transparent: true, opacity: .98 })
  for (const row of traceRows) { const raw = lineRow(row), coords = raw.coords.map(c => { const p = projection.point(coord(c)); p.y = -pipeDepth(raw.kind || 'WS') - .03; return p }); if (coords.length > 1) { const line = new THREE.Line(new THREE.BufferGeometry().setFromPoints(coords), traceMat); traceObjects.push(line) } }
  const allEntries = pipeMeshes.flatMap(mesh => mesh.userData.pipeEntries)
  const arrowStride = Math.max(1, Math.ceil(allEntries.length / 80))
  const arrowEntries = allEntries.filter((entry, index) => index % arrowStride === 0 && entry.a.distanceTo(entry.b) > entry.radius * 8)
  const arrows = new THREE.InstancedMesh(new THREE.ConeGeometry(1, 1, 3), new THREE.MeshBasicMaterial({ color: 0xe2fbff }), arrowEntries.length)
  arrows.name = 'static-flow-directions'
  const updateArrows = () => {
    const dummy = new THREE.Object3D()
    arrowEntries.forEach((entry, index) => {
      const delta = new THREE.Vector3().subVectors(entry.b, entry.a), length = delta.length()
      dummy.position.copy(entry.a).lerp(entry.b, .62); dummy.position.y += entry.radius * 1.15
      dummy.quaternion.setFromUnitVectors(pipeAxis, delta.normalize()); dummy.scale.set(entry.radius * 1.45, Math.min(length * .32, entry.radius * 5), entry.radius * .8)
      dummy.updateMatrix(); arrows.setMatrixAt(index, dummy.matrix)
    })
    arrows.instanceMatrix.needsUpdate = true; arrows.computeBoundingSphere()
  }
  updateArrows()
  const alerts = [...(Array.isArray(crossConnects) ? crossConnects : crossConnects?.items || []), ...(Array.isArray(sensors) ? sensors : sensors?.items || [])]
  const alertPoints = alerts.slice(0, 80).map(item => {
    const coordinate = coord([item.lng ?? item.longitude, item.lat ?? item.latitude])
    return coordinate ? projection.point(coordinate).setY(-pipeDepth(item.kind || 'WS') + .7) : null
  }).filter(Boolean)
  const alertMesh = new THREE.InstancedMesh(new THREE.ConeGeometry(.5, 1.1, 7), new THREE.MeshBasicMaterial({ color: 0xff7a45, transparent: true, opacity: .86 }), alertPoints.length)
  alertPoints.forEach((position, index) => { const dummy = new THREE.Object3D(); dummy.position.copy(position); dummy.updateMatrix(); alertMesh.setMatrixAt(index, dummy.matrix) })
  alertMesh.instanceMatrix.needsUpdate = true; alertMesh.computeBoundingSphere()
  pending[1].push(() => underground.add(alertMesh))
  pending[2].push(...traceObjects.map(item => () => underground.add(item)), () => underground.add(arrows))
  const escapeHtml = value => String(value ?? '').replace(/[&<>"']/g, char => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[char])
  pending[2].push(() => engine.setLabels?.(holeObjects.slice(0, 60).map((item, i) => ({ id: 'net-manhole-' + i, html: '<b>' + escapeHtml(item.manhole.code || item.manhole.id || '检查井') + '</b>', anchor: item.position.clone().setY(.55), priority: 2 }))))
  const readStorm = () => stormRef?.current || storm
  const weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [groundWidth, groundDepth] })
  if (weather?.group) weather.group.position.set(center.x, 0, center.z)
  if (weather?.group) root.add(weather.group)
  if (weather?.mesh) root.add(weather.mesh)
  const puddle = new THREE.Mesh(new THREE.PlaneGeometry(groundWidth, groundDepth), new THREE.MeshPhysicalMaterial({ color: 0x7bb8cf, transparent: true, opacity: 0, roughness: .12, metalness: .35, clearcoat: .9, depthWrite: false })); puddle.rotation.x = -Math.PI / 2; puddle.position.set(center.x, .045, center.z); puddle.userData.noClip = true; shell.add(puddle)
  const surges = [], spray = []
  let lastHydraulicState = ''
  holeObjects.forEach((hole, i) => { if (i % 8 !== 0) return; const jet = WaterEffects.createSprayJet?.({ origin: [hole.position.x, .15, hole.position.z], dir: [0, 1, 0], count: 24, speed: 3, width: 1.1 }), beacon = WaterEffects.createBeaconRing?.({ radius: holeRadius, height: 8, color: 0xff4d4f }); if (jet?.points) { root.add(jet.points); spray.push(jet) } if (beacon?.group) { beacon.group.position.set(hole.position.x, 0, hole.position.z); root.add(beacon.group); surges.push(beacon) } })
  engine?.setTick?.((t, dt) => {
    const currentStorm = readStorm(), hydraulics = currentStorm.hydraulics || currentStorm.state?.hydraulics || currentStorm.simulation?.hydraulics || currentStorm, pipe = hydraulics.pipe || hydraulics, flowMult = clamp(num(pipe.flowSpeedMult, 1), .5, 8), fill = clamp(num(pipe.fillRatio, num(currentStorm.fillRatio, .12)), .04, 1), pressure = num(pipe.pressureKpa, num(currentStorm.pressureKpa, 0)), surge = num(pipe.manholeSurge, num(currentStorm.manholeSurge, 0)), rainValue = num(currentStorm.rainfall ?? currentStorm.rain ?? currentStorm.rainMm, 0), rain = clamp(rainValue <= 1 ? rainValue : rainValue / 100, 0, 1)
    const color = fill > .94 || pressure > 70 ? 0xff3b30 : fill > .65 || pressure > 35 ? 0xff9f43 : 0x2ebfe0
    const level = clamp(fill + (surge > .65 ? .18 : 0), .04, 1)
    const hydraulicState = [level, color, fill, pressure, flowMult].join(':')
    if (hydraulicState !== lastHydraulicState) {
      lastHydraulicState = hydraulicState
      holeObjects.forEach((item, index) => {
        const height = item.depth * level
        setCylinder(barMesh, index, item.position, -height / 2, holeRadius * .24, height)
        setCylinder(waterMesh, index, item.position, -item.depth + height * .5, holeRadius * .6, .12)
      })
      barMesh.instanceMatrix.needsUpdate = true; waterMesh.instanceMatrix.needsUpdate = true
      barMesh.material.color.setHex(color)
      pipeMeshes.forEach(mesh => {
        const elevated = fill > .65 || pressure > 35
        mesh.material.emissive.setHex(elevated ? color : mesh.userData.baseColor)
        mesh.material.emissiveIntensity = elevated ? .48 + fill * .3 : mesh.userData.baseEmissive
      })
    }
    puddle.material.opacity = rain * .24; puddle.visible = rain > .01
    weather?.update?.(t, dt, rain); weather?.setIntensity?.(rain); spray.forEach(item => item.update?.(dt, surge > .65 ? surge : 0)); surges.forEach(item => item.update?.(t, surge > .65))
  })
  const raycaster = new THREE.Raycaster(); raycaster.params.Line.threshold = .8
  const onClick = event => {
    const rect = engine.renderer?.domElement?.getBoundingClientRect?.() || event.currentTarget?.getBoundingClientRect?.(); if (!rect || !engine.camera) return
    raycaster.setFromCamera(new THREE.Vector2((event.clientX - rect.left) / rect.width * 2 - 1, -(event.clientY - rect.top) / rect.height * 2 + 1), engine.camera)
    const pipeHit = raycaster.intersectObjects([...new Set(hitTargets.map(x => x.mesh))], false)[0]
    if (pipeHit?.instanceId != null) { const hit = hitTargets.find(x => x.mesh === pipeHit.object && x.index === pipeHit.instanceId); if (hit) onPickPipe?.(hit.pipe); return }
    const holeHit = raycaster.intersectObjects([shaftMesh, coverMesh], false)[0]
    if (holeHit?.instanceId != null) onPickManhole?.(holeObjects[holeHit.instanceId]?.manhole)
  }
  const canvas = engine.renderer?.domElement; canvas?.addEventListener('click', onClick)
  let currentClipY = 0.2
  const updateClip = y => { currentClipY = y; engine.setClipY?.(y) }
  updateClip(currentClipY)
  const setShellAlpha = alpha => shell.traverse(obj => {
    if (!obj.isMesh || obj === puddle) return
    let parent = obj, isShell = false
    while (parent && parent !== root) { if (parent.userData.shell === true) { isShell = true; break } parent = parent.parent }
    if (!isShell) return
    const materials = Array.isArray(obj.material) ? obj.material : [obj.material]
    materials.filter(Boolean).forEach(m => { m.transparent = true; m.opacity = alpha; m.depthWrite = alpha > .98 })
  })
  setShellAlpha(shellAlpha)
  const tasks = pending.flatMap((batch, priority) => batch.map((build, index) => ({
    name: ['地表与管网', '检查井与告警', '追踪与水力效果'][priority] + ' ' + (index + 1),
    priority: priority + 1,
    build: () => { build(); return null },
  })))
  const loader = createProgressiveLoader(underground, tasks, {
    batchMs: 10,
    onProgress: info => onLoadProgress?.(Math.round((info?.pct ?? 0) * 100)),
    onDone: () => { setShellAlpha(engine.shellAlpha ?? shellAlpha); updateClip(currentClipY); onLoadProgress?.(100); engine.refreshShadow?.() },
  }).start()
  onLoadProgress?.(0)
  return { root, hitTargets, manholeHits, projection, bounds, farthest: projection.farthest, empty: !segmentCount && !holeObjects.length, setShellAlpha, updateClip, dispose: () => { loader.cancel(); canvas?.removeEventListener('click', onClick); engine?.setTick?.(null); engine?.setLabels?.([]); weather?.dispose?.(); spray.forEach(item => item.dispose?.()); surges.forEach(item => item.dispose?.()); scene.remove(root); root.traverse(o => { o.geometry?.dispose?.(); if (Array.isArray(o.material)) o.material.forEach(m => m.dispose?.()); else o.material?.dispose?.() }); terrainMaterials.forEach(material => material.map?.dispose?.()); root.clear() } }
}

export default createUndergroundNetScene
