import * as THREE from 'three'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { createProgressiveLoader } from '../../../components/twin3d/asyncLoader.js'
import { WaterEffects } from '../../../components/twin3d/waterFx.js'

const MAX_PIPES = 380
const MAX_MANHOLES = 120
const PIPE_BUILD_SLICE_MS = 6
const DEFAULT_CLIP_Y = 0.2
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
  if (risk >= 0.6 || fullness >= 0.78) return 0xff4d4f
  if (mode === 'fullness') return fullness >= 0.68 ? 0xffa940 : 0x49dcb1
  if (mode === 'risk') return risk >= 0.4 ? 0xffd666 : 0x49dcb1
  return pipeKind(pipe.kind) === 'sewer' ? P.lineSludge : pipeKind(pipe.kind) === 'storm' ? P.lineWater : HL_COLOR
}
const pipeDepth = kind => pipeKind(kind) === 'sewer' ? 4.25 : pipeKind(kind) === 'storm' ? 2.15 : 3.3
const nextFrame = () => new Promise(resolve => {
  if (typeof globalThis.requestAnimationFrame === 'function') globalThis.requestAnimationFrame(resolve)
  else setTimeout(resolve, 0)
})
const nowMs = () => globalThis.performance?.now?.() ?? Date.now()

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

function addBox(parent, w, h, d, x, y, z, material) {
  const mesh = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), material); mesh.position.set(x, y, z); parent.add(mesh); return mesh
}
function choosePipes(rows) {
  const prioritized = rows.map((row, index) => {
    const source = Array.isArray(row) ? { diameter: row[2], risk: row[3] } : row || {}
    return { row, index, priority: num(source.diameter, 300) + num(source.risk) * 2 }
  }).sort((a, b) => b.priority - a.priority || a.index - b.index)
  let remaining = MAX_PIPES
  const selected = []
  for (const candidate of prioritized) {
    if (!remaining) break
    const pipe = lineRow(candidate.row)
    pipe.coords = pipe.coords.filter((point, index, coords) => !index || point[0] !== coords[index - 1][0] || point[1] !== coords[index - 1][1])
    if (pipe.coords.length < 2) continue
    pipe.coords = pipe.coords.slice(0, remaining + 1)
    remaining -= pipe.coords.length - 1
    selected.push(pipe)
  }
  return selected
}

export function createUndergroundNetViews(camera, bounds, insets = {}) {
  const box = bounds?.isBox3 && !bounds.isEmpty() ? bounds : new THREE.Box3(new THREE.Vector3(-8, -8, -8), new THREE.Vector3(8, 0.5, 8))
  const center = box.getCenter(new THREE.Vector3())
  const size = box.getSize(new THREE.Vector3()), longX = size.x >= size.z
  const tanY = Math.tan(THREE.MathUtils.degToRad((camera?.fov || 42) / 2))
  const tanX = tanY * Math.max(0.01, camera?.aspect || 1)
  const screenLeft = -1 + 2 * Math.max(.1, insets.left || 0), screenRight = 1 - 2 * Math.max(.1, insets.right || 0)
  const screenTop = 1 - 2 * (insets.top || 0), screenBottom = -1 + 2 * (insets.bottom || 0)
  const offsetX = (screenLeft + screenRight) / 2, offsetY = (screenTop + screenBottom) / 2
  const corners = []
  for (const x of [box.min.x, box.max.x]) for (const y of [box.min.y, box.max.y]) for (const z of [box.min.z, box.max.z]) corners.push(new THREE.Vector3(x, y, z).sub(center))
  const fit = (label, direction) => {
    const forward = new THREE.Vector3(...direction).normalize()
    const right = new THREE.Vector3().crossVectors(new THREE.Vector3(0, 1, 0), forward).normalize()
    const up = new THREE.Vector3().crossVectors(forward, right).normalize()
    // Fit the network bounds inside the unobstructed canvas area.
    const distance = corners.reduce((max, corner) => {
      const point = corner.clone().multiplyScalar(1.05), x = point.dot(right) / tanX, y = point.dot(up) / tanY, z = point.dot(forward)
      return Math.max(max, (x + screenRight * z) / Math.max(.01, screenRight - offsetX), (-x - screenLeft * z) / Math.max(.01, offsetX - screenLeft), (y + screenTop * z) / Math.max(.01, screenTop - offsetY), (-y - screenBottom * z) / Math.max(.01, offsetY - screenBottom), z + (camera?.near || .2) * 2)
    }, 4)
    const target = center.clone().addScaledVector(right, -offsetX * distance * tanX).addScaledVector(up, -offsetY * distance * tanY)
    return { label, position: target.clone().addScaledVector(forward, distance).toArray(), target: target.toArray() }
  }
  return { all: fit('地下透视全景', longX ? [0, .42, 1] : [1, .42, 0]), top: fit('正射俯瞰', longX ? [0, 1, .001] : [.001, 1, 0]), section: fit('低角度剖面', longX ? [.12, .28, 1] : [1, .28, .12]) }
}
export function createUndergroundNetScene(engine, { lines = [], manholes = [], sensors = [], crossConnects = [], trace = null, colorMode = 'kind', shellAlpha = 0.15, storm = {}, stormRef, onLoadProgress, onPickPipe, onPickManhole } = {}) {
  const setupStartedAt = nowMs()
  const scene = engine?.root || engine?.scene || engine?.world || engine
  if (!scene?.add) return { dispose() {} }
  const root = new THREE.Group(); root.name = 'underground-net-scene'; scene.add(root)
  const selectedPipes = choosePipes(Array.isArray(lines) ? lines : [])
  const selectedHoles = []
  for (const row of Array.isArray(manholes) ? manholes : []) {
    const hole = manholeRow(row)
    if (coord(hole)) selectedHoles.push(hole)
    if (selectedHoles.length === MAX_MANHOLES) break
  }
  const hitTargets = [], projection = projectedData(selectedPipes, selectedHoles)
  if (!projection) { onLoadProgress?.(100); return { root, empty: true, dispose: () => { scene.remove(root); root.clear() } } }
  // Only the robust district extent drives framing; every selected outlier still gets a mesh.
  const extent = projection.fitBounds
  const bounds = new THREE.Box3().setFromPoints([projection.point([extent.minLng, extent.minLat]), projection.point([extent.maxLng, extent.maxLat])])
  bounds.min.y = -4.8; bounds.max.y = .3
  const center = bounds.getCenter(new THREE.Vector3()), size = bounds.getSize(new THREE.Vector3())
  const sceneSpan = Math.max(size.x, size.z, 12)
  const minimumRadius = sceneSpan * .003
  const radiusOf = pipe => Math.max(minimumRadius, clamp(Math.sqrt(Math.max(80, num(pipe.diameter, 300)) / 300) * sceneSpan * .0032, 0, sceneSpan * .009))
  const groundWidth = Math.max(12, size.x * 1.13), groundDepth = Math.max(12, size.z * 1.13)
  const left = center.x - groundWidth / 2, back = center.z - groundDepth / 2
  const pending = [[], [], []]
  const shell = new THREE.Group(); shell.name = 'surface-shell'; shell.userData.shell = true; shell.userData.baseOpacity = shellAlpha; root.add(shell)
  const underground = new THREE.Group(); underground.name = 'geology-and-network'; root.add(underground)
  // Flat, unlit strata avoid software-renderer PBR/texture compilation on first open.
  const terrainMaterials = [0x526f7d, 0x8a765c, 0x777366, 0x6a6254].map(color => new THREE.MeshBasicMaterial({ color, transparent: true, opacity: shellAlpha, depthWrite: false, side: THREE.DoubleSide, forceSinglePass: true }))
  const strata = [0, -1.5, -4, -8]
  pending[0].push(() => {
    const road = new THREE.Mesh(new THREE.PlaneGeometry(groundWidth, groundDepth), terrainMaterials[0]); road.name = 'surface-road'; road.userData.shell = true; road.userData.noClip = true; road.renderOrder = 1; road.rotation.x = -Math.PI / 2; road.position.set(center.x, 0.025, center.z); shell.add(road)
    for (let i = 0; i < strata.length - 1; i++) { const top = strata[i], bottom = strata[i + 1], h = top - bottom, material = terrainMaterials[i + 1]
      // Leave the near sides open so the soil section cannot hide the pipes.
      for (const wall of [addBox(shell, groundWidth, h, .6, center.x, (top + bottom) / 2, back, material), addBox(shell, .6, h, groundDepth, left, (top + bottom) / 2, center.z, material)]) { wall.userData.shell = true; wall.renderOrder = 1 }
    }
    const base = addBox(shell, groundWidth, .2, groundDepth, center.x, -8.1, center.z, terrainMaterials[3]); base.userData.shell = true; base.renderOrder = 1
    const framePoints = [], gridPoints = [], right = left + groundWidth, front = back + groundDepth
    const edge = (a, b) => framePoints.push(...a, ...b)
    for (const y of strata) { edge([left, y, back], [right, y, back]); edge([left, y, back], [left, y, front]) }
    for (const [x, z] of [[left, back], [right, back], [left, front]]) edge([x, 0, z], [x, -8, z])
    for (let i = 0; i <= 6; i++) {
      const x = left + groundWidth * i / 6, z = back + groundDepth * i / 6
      gridPoints.push(x, .04, back, x, .04, front, left, .04, z, right, .04, z)
    }
    const frameGeometry = new THREE.BufferGeometry(); frameGeometry.setAttribute('position', new THREE.Float32BufferAttribute(framePoints, 3))
    const frame = new THREE.LineSegments(frameGeometry, new THREE.LineBasicMaterial({ color: 0x7292a3, transparent: true, opacity: .22, depthWrite: false, toneMapped: false })); frame.userData.netFrame = true; frame.renderOrder = 2; shell.add(frame)
    const gridGeometry = new THREE.BufferGeometry(); gridGeometry.setAttribute('position', new THREE.Float32BufferAttribute(gridPoints, 3))
    const grid = new THREE.LineSegments(gridGeometry, new THREE.LineBasicMaterial({ color: 0x486477, transparent: true, opacity: .08, depthWrite: false, toneMapped: false })); grid.userData.netGrid = true; grid.renderOrder = 2; shell.add(grid)
  })
  const pipeEntries = []; let segmentCount = 0
  for (const p of selectedPipes) {
    if (segmentCount >= MAX_PIPES) break
    const color = pipeColor(p, colorMode), depth = pipeDepth(p.kind); p.depth = depth
    const radius = radiusOf(p), pts = p.coords.map(c => { const v = projection.point(coord(c)); v.y = -depth; return v })
    for (let i = 1; i < pts.length && segmentCount < MAX_PIPES; i++) if (pts[i - 1].distanceToSquared(pts[i]) >= .0001) { pipeEntries.push({ a: pts[i - 1], b: pts[i], pipe: p, radius, color: new THREE.Color(color) }); segmentCount++ }
  }
  const pipeMeshes = [], pipeGeometry = new THREE.CylinderGeometry(1, 1, 1, 10, 1, false), pipeAxis = new THREE.Vector3(0, 1, 0)
  const pipeMesh = pipeEntries.length ? new THREE.InstancedMesh(pipeGeometry, new THREE.MeshBasicMaterial({ color: 0xffffff, toneMapped: false, transparent: false, opacity: 1, depthTest: true, depthWrite: true }), pipeEntries.length) : null
  if (pipeMesh) {
    pipeMesh.name = 'network-pipes'
    pipeMesh.count = 0; pipeMesh.renderOrder = 4; pipeMesh.frustumCulled = false
    pipeMesh.instanceColor = new THREE.InstancedBufferAttribute(new Float32Array(pipeEntries.length * 3).fill(1), 3)
    pipeMesh.instanceColor.needsUpdate = true
    pipeMesh.userData.pipeEntries = pipeEntries
    pipeMeshes.push(pipeMesh)
  }
  const pipeDummy = new THREE.Object3D(), pipeDelta = new THREE.Vector3(), cameraPoint = new THREE.Vector3()
  const writePipe = (mesh, index, entry, radius) => {
    pipeDelta.subVectors(entry.b, entry.a)
    const length = pipeDelta.length()
    pipeDummy.position.copy(entry.a).add(entry.b).multiplyScalar(.5)
    pipeDummy.quaternion.setFromUnitVectors(pipeAxis, pipeDelta.normalize())
    pipeDummy.scale.set(radius, length, radius); pipeDummy.updateMatrix(); mesh.setMatrixAt(index, pipeDummy.matrix)
    entry.radius = radius
  }
  const diagnostics = { synchronousSetupMs: 0, pipeBuildSlices: 0, maxPipeBuildSliceMs: 0, totalPipeBuildMs: 0, progressiveTasks: [] }
  const updatePipeInstances = async mesh => {
    let end = 0
    const totalStartedAt = nowMs()
    while (end < pipeEntries.length) {
      const sliceStart = nowMs()
      do {
        const entry = pipeEntries[end]
        writePipe(mesh, end, entry, radiusOf(entry.pipe))
        mesh.setColorAt(end, entry.color)
        hitTargets.push({ mesh, index: end, pipe: entry.pipe })
        end++
      } while (end < pipeEntries.length && nowMs() - sliceStart < PIPE_BUILD_SLICE_MS)
      mesh.count = end
      mesh.instanceMatrix.needsUpdate = true
      if (mesh.instanceColor) mesh.instanceColor.needsUpdate = true
      if (end === pipeEntries.length) { mesh.frustumCulled = true; mesh.computeBoundingSphere() }
      const elapsed = nowMs() - sliceStart
      diagnostics.pipeBuildSlices++
      diagnostics.maxPipeBuildSliceMs = Math.max(diagnostics.maxPipeBuildSliceMs, elapsed)
      engine.markActive?.(100)
      if (end < pipeEntries.length) await nextFrame()
    }
    diagnostics.totalPipeBuildMs = nowMs() - totalStartedAt
  }
  pending[0].push(() => { if (pipeMesh) underground.add(pipeMesh); return pipeMesh })
  if (pipeMesh) pending[1].push(() => updatePipeInstances(pipeMesh))

  const manholeHits = [], holeObjects = selectedHoles.map((manhole, index) => ({ manhole, index, position: projection.point(coord(manhole)), depth: clamp(num(manhole.depth, 4), 1.5, 8) }))
  const holeRadius = Math.max(.5, sceneSpan * .004), holeDummy = new THREE.Object3D()
  const holeGeometry = new THREE.CylinderGeometry(1, 1, 1, 14, 1, true, Math.PI * .12, Math.PI * 1.58)
  const coverGeometry = new THREE.CylinderGeometry(1, 1, 1, 14)
  const manholeMaterial = new THREE.MeshBasicMaterial({ color: 0xd8e4ec, toneMapped: false, transparent: true, side: THREE.DoubleSide, forceSinglePass: true })
  const shaftMesh = new THREE.InstancedMesh(holeGeometry, manholeMaterial, holeObjects.length)
  const coverMesh = new THREE.InstancedMesh(coverGeometry, manholeMaterial, holeObjects.length)
  shaftMesh.name = 'network-manhole-shafts'; coverMesh.name = 'network-manhole-covers'
  for (const mesh of [shaftMesh, coverMesh]) mesh.renderOrder = 5
  const waterMaterial = new THREE.MeshBasicMaterial({ color: 0x2ebfe0, transparent: true, opacity: .88, toneMapped: false, depthWrite: false })
  const waterMesh = new THREE.InstancedMesh(coverGeometry, waterMaterial, holeObjects.length); waterMesh.renderOrder = 6
  const barMesh = new THREE.InstancedMesh(coverGeometry, waterMaterial, holeObjects.length); barMesh.renderOrder = 6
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
  const junctions = new THREE.InstancedMesh(junctionGeometry, manholeMaterial, holeObjects.length); junctions.renderOrder = 5
  holeObjects.forEach((hole, index) => {
    holeDummy.position.set(hole.position.x, -pipeDepth(hole.manhole.kind || 'WS'), hole.position.z); holeDummy.rotation.set(Math.PI / 2, 0, 0); holeDummy.scale.setScalar(1); holeDummy.updateMatrix(); junctions.setMatrixAt(index, holeDummy.matrix)
  })
  junctions.instanceMatrix.needsUpdate = true; junctions.computeBoundingSphere()
  pending[1].push(() => { underground.add(shaftMesh, coverMesh, waterMesh, barMesh, junctions); return shaftMesh })
  const traceRows = Array.isArray(trace) ? trace : trace?.coordinates ? [trace] : trace?.lines || [], traceObjects = []
  const traceMat = new THREE.LineBasicMaterial({ color: 0xffe66d, transparent: true, opacity: .98, depthWrite: false })
  for (const row of traceRows) { const raw = lineRow(row), coords = raw.coords.map(c => { const p = projection.point(coord(c)); p.y = -pipeDepth(raw.kind || 'WS') - .03; return p }); if (coords.length > 1) { const line = new THREE.Line(new THREE.BufferGeometry().setFromPoints(coords), traceMat); line.renderOrder = 7; traceObjects.push(line) } }
  const allEntries = pipeEntries
  const arrowStride = Math.max(1, Math.ceil(allEntries.length / 80))
  const arrowEntries = allEntries.filter((entry, index) => index % arrowStride === 0 && entry.a.distanceTo(entry.b) > entry.radius * 8)
  const arrows = new THREE.InstancedMesh(new THREE.ConeGeometry(1, 1, 3), new THREE.MeshBasicMaterial({ color: 0xe2fbff, transparent: true, depthWrite: false, toneMapped: false }), arrowEntries.length); arrows.renderOrder = 6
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
  const alertMesh = new THREE.InstancedMesh(new THREE.ConeGeometry(.5, 1.1, 7), new THREE.MeshBasicMaterial({ color: 0xff7a45, transparent: true, opacity: .95, depthWrite: false }), alertPoints.length); alertMesh.renderOrder = 7
  alertMesh.name = 'network-alert-markers'
  alertPoints.forEach((position, index) => { const dummy = new THREE.Object3D(); dummy.position.copy(position); dummy.updateMatrix(); alertMesh.setMatrixAt(index, dummy.matrix) })
  alertMesh.instanceMatrix.needsUpdate = true; alertMesh.computeBoundingSphere()
  pending[1].push(() => { underground.add(alertMesh); return alertMesh })
  pending[2].push(...traceObjects.map(item => () => underground.add(item)), () => underground.add(arrows))
  const escapeHtml = value => String(value ?? '').replace(/[&<>"']/g, char => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[char])
  pending[2].push(() => engine.setLabels?.(holeObjects.slice(0, 60).map((item, i) => ({ id: 'net-manhole-' + i, html: '<b>' + escapeHtml(item.manhole.code || item.manhole.id || '检查井') + '</b>', anchor: item.position.clone().setY(.55), priority: 2 }))))
  const readStorm = () => stormRef?.current || storm
  let weather = null, surgeEffectsReady = false
  const ensureWeather = () => {
    if (weather) return weather
    weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [groundWidth, groundDepth], count: 320 }) || null
    if (weather?.group) { weather.group.position.set(center.x, 0, center.z); root.add(weather.group) }
    if (weather?.mesh) root.add(weather.mesh)
    return weather
  }
  const puddle = new THREE.Mesh(new THREE.PlaneGeometry(groundWidth, groundDepth), new THREE.MeshBasicMaterial({ color: 0x7bb8cf, transparent: true, opacity: 0, depthWrite: false })); puddle.rotation.x = -Math.PI / 2; puddle.position.set(center.x, .045, center.z); puddle.userData.noClip = true; puddle.renderOrder = 2; shell.add(puddle)
  const surges = [], spray = []
  const ensureSurgeEffects = () => {
    if (surgeEffectsReady) return
    surgeEffectsReady = true
    holeObjects.filter((_, index) => index % 8 === 0).slice(0, 8).forEach(hole => {
      const jet = WaterEffects.createSprayJet?.({ origin: [hole.position.x, .15, hole.position.z], dir: [0, 1, 0], count: 24, speed: 3, width: 1.1 })
      const beacon = WaterEffects.createBeaconRing?.({ radius: holeRadius, height: 8, color: 0xff4d4f })
      if (jet?.points) { root.add(jet.points); spray.push(jet) }
      if (beacon?.group) { beacon.group.position.set(hole.position.x, 0, hole.position.z); root.add(beacon.group); surges.push(beacon) }
    })
  }
  const updateScreenWidths = () => {
    if (!engine.camera || !engine.host) return
    engine.camera.updateMatrixWorld()
    const worldPerPixel = 2 * Math.tan(THREE.MathUtils.degToRad(engine.camera.fov / 2)) / Math.max(1, engine.host.clientHeight)
    let changed = false
    for (const mesh of pipeMeshes) {
      let dirty = false
      for (let index = 0; index < mesh.count; index++) {
        const entry = mesh.userData.pipeEntries[index]
        const depthA = -cameraPoint.copy(entry.a).applyMatrix4(engine.camera.matrixWorldInverse).z
        const depthB = -cameraPoint.copy(entry.b).applyMatrix4(engine.camera.matrixWorldInverse).z
        const radius = Math.max(radiusOf(entry.pipe), Math.max(depthA, depthB, engine.camera.near) * worldPerPixel * 2)
        if (Math.abs(radius - entry.radius) < Math.max(.001, entry.radius * .02)) continue
        writePipe(mesh, index, entry, radius); dirty = true
      }
      if (dirty) { mesh.instanceMatrix.needsUpdate = true; mesh.computeBoundingSphere(); changed = true }
    }
    if (changed) updateArrows()
  }
  let lastHydraulicState = '', weatherSettlingUntil = 0, lastRain = 0
  engine?.setTick?.((t, dt) => {
    updateScreenWidths()
    const currentStorm = readStorm(), hydraulics = currentStorm.hydraulics || currentStorm.state?.hydraulics || currentStorm.simulation?.hydraulics || currentStorm, pipe = hydraulics.pipe || hydraulics, flowMult = clamp(num(pipe.flowSpeedMult, 1), .5, 8), fill = clamp(num(pipe.fillRatio, num(currentStorm.fillRatio, .12)), .04, 1), pressure = num(pipe.pressureKpa, num(currentStorm.pressureKpa, 0)), surge = num(pipe.manholeSurge, num(currentStorm.manholeSurge, 0)), rainValue = num(currentStorm.state?.rainMmH ?? currentStorm.rainMmH ?? currentStorm.rainfall ?? currentStorm.rain ?? currentStorm.rainMm, 0), rain = clamp(rainValue / 100, 0, 1)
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
    }
    puddle.material.opacity = rain * .24; puddle.visible = rain > .01
    if (rain !== lastRain) { lastRain = rain; weatherSettlingUntil = t + 1.8 }
    if (rain > .01 || weather) ensureWeather()?.update?.(t, dt, rain)
    if (surge > .65) ensureSurgeEffects()
    spray.forEach(item => { if (item.points) item.points.visible = surge > .65; item.update?.(dt, surge > .65 ? surge : 0) })
    surges.forEach(item => { if (item.group) item.group.visible = surge > .65; item.update?.(t, surge > .65) })
    return Boolean(currentStorm.state?.playing || currentStorm.playing || t < weatherSettlingUntil)
  }, { continuous: false })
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
  let currentClipY = DEFAULT_CLIP_Y
  const updateClip = y => { currentClipY = y; engine.setClipY?.(y) }
  updateClip(currentClipY)
  let currentShellAlpha = shellAlpha
  const setShellAlpha = alpha => {
    currentShellAlpha = clamp(num(alpha, shellAlpha), 0, 1)
    const opacity = currentShellAlpha, solid = currentShellAlpha >= .99
    terrainMaterials.forEach(material => {
      if (material.transparent === solid) material.needsUpdate = true
      material.transparent = !solid; material.opacity = opacity; material.depthWrite = solid
    })
    shell.traverse(obj => {
      if (obj.userData.netFrame) obj.material.opacity = .06 + currentShellAlpha * .12
      if (obj.userData.netGrid) obj.material.opacity = .025 + currentShellAlpha * .06
    })
    engine.markActive?.(100)
  }
  setShellAlpha(shellAlpha)
  const tasks = pending.flatMap((batch, priority) => batch.map((build, index) => ({
    name: ['地表与管网', '管段与检查井', '追踪与水力效果'][priority] + ' ' + (index + 1),
    priority: priority + 1,
    build: async () => {
      const taskStartedAt = nowMs()
      const pendingResult = build()
      const syncMs = nowMs() - taskStartedAt
      const result = await pendingResult
      setShellAlpha(currentShellAlpha); engine.markActive?.(100)
      diagnostics.progressiveTasks.push({ name: ['地表与管网', '管段与检查井', '追踪与水力效果'][priority] + ' ' + (index + 1), syncMs, elapsedMs: nowMs() - taskStartedAt })
      return result ?? null
    },
  })))
  diagnostics.synchronousSetupMs = nowMs() - setupStartedAt
  const loadOptions = {
    batchMs: 10,
    onProgress: info => { onLoadProgress?.(Math.round((info?.pct ?? 0) * 100)); engine?.markActive?.(100) },
    onDone: () => { setShellAlpha(currentShellAlpha); updateClip(currentClipY); onLoadProgress?.(100); engine.refreshShadow?.() },
  }
  const loader = engine.mountProgressive ? engine.mountProgressive(tasks, loadOptions) : createProgressiveLoader(underground, tasks, loadOptions).start()
  onLoadProgress?.(0)
  let debugHook = null, previousDebugHook
  if (typeof window !== 'undefined' && new URLSearchParams(window.location?.search || '').get('debug3d') === '1') {
    previousDebugHook = window.__net3dDebug
    debugHook = () => {
      const layers = [], meshes = []
      root.traverse(object => {
        if (object.isGroup) layers.push({ name: object.name || '(unnamed)', type: object.type, count: object.children.length, visible: object.visible, layers: object.layers.mask, renderOrder: object.renderOrder })
        if (!object.isMesh && !object.isInstancedMesh) return
        const materials = (Array.isArray(object.material) ? object.material : [object.material]).filter(Boolean).map(material => ({
          type: material.type, color: material.color?.getHexString?.() ? '#' + material.color.getHexString() : null,
          transparent: material.transparent, opacity: material.opacity, depthWrite: material.depthWrite, depthTest: material.depthTest,
          clippingPlanes: material.clippingPlanes?.length || 0, toneMapped: material.toneMapped,
        }))
        const count = object.isInstancedMesh ? object.count : null
        const sampleIndexes = count ? [...new Set([0, Math.floor((count - 1) / 2), count - 1])].filter(index => index >= 0) : []
        const sampleInstanceColors = sampleIndexes.map(index => {
          const color = new THREE.Color()
          if (object.instanceColor) object.getColorAt(index, color)
          else color.setRGB(1, 1, 1)
          return { index, hex: '#' + color.getHexString(), rgb: [color.r, color.g, color.b] }
        })
        const sphere = object.boundingSphere || object.geometry?.boundingSphere
        meshes.push({
          name: object.name || '(unnamed)', type: object.type, count, visible: object.visible, layers: object.layers.mask,
          renderOrder: object.renderOrder, boundingSphereRadius: sphere?.radius ?? null, materials, sampleInstanceColors,
        })
      })
      return { clipY: currentClipY, shellAlpha: currentShellAlpha, synchronousSetupMs: diagnostics.synchronousSetupMs, pipeBuildSlices: diagnostics.pipeBuildSlices, maxPipeBuildSliceMs: diagnostics.maxPipeBuildSliceMs, totalPipeBuildMs: diagnostics.totalPipeBuildMs, progressiveTasks: diagnostics.progressiveTasks.map(task => ({ ...task })), layers, meshes }
    }
    window.__net3dDebug = debugHook
  }
  return { root, hitTargets, manholeHits, projection, bounds, farthest: projection.farthest, empty: !segmentCount && !holeObjects.length, setShellAlpha, updateClip, dispose: () => { loader.cancel(); if (debugHook && window.__net3dDebug === debugHook) { if (previousDebugHook === undefined) delete window.__net3dDebug; else window.__net3dDebug = previousDebugHook } canvas?.removeEventListener('click', onClick); engine?.setTick?.(null); engine?.setLabels?.([]); weather?.dispose?.(); spray.forEach(item => item.dispose?.()); surges.forEach(item => item.dispose?.()); scene.remove(root); root.traverse(o => { o.geometry?.dispose?.(); if (Array.isArray(o.material)) o.material.forEach(m => m.dispose?.()); else o.material?.dispose?.() }); terrainMaterials.forEach(material => material.map?.dispose?.()); root.clear() } }
}

export default createUndergroundNetScene
