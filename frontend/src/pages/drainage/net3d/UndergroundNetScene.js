import * as THREE from 'three'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { createProgressiveLoader } from '../../../components/twin3d/asyncLoader.js'
import { WaterEffects } from '../../../components/twin3d/waterFx.js'

const MAX_PIPES = 380
const MAX_MANHOLES = 120
const MAX_PIPE_SEGMENTS = 4
const MAX_PIPE_INSTANCES = MAX_PIPES * MAX_PIPE_SEGMENTS
const MAX_MANHOLE_LABELS = 14
const MAX_FLOW_ARROWS = 72
const MAX_PROGRAM_VARIANTS = 4
const TARGET_PIPE_SCREEN_WIDTH_RATIO = 0.78
const MANHOLE_NEAR_DISTANCE_RATIO = 0.9
const MIN_PROGRAM_AUDIT_SAMPLES = 10
const PIPE_WIDTHS_PIXELS = Object.freeze([3, 5, 7, 9])
const PIPE_RADIUS_PIXELS = Object.freeze(PIPE_WIDTHS_PIXELS.map(width => width / 2))
const LABEL_COLLISION_GAP_PIXELS = 14
const LABEL_UPDATE_INTERVAL_MS = 180
const CAMERA_WIDTH_UPDATE_INTERVAL_MS = 120
const PIPE_BUILD_SLICE_MS = 6
const DEFAULT_CLIP_Y = 0.2
const PREWARM_PAUSE_REASON = 'underground-net3d-prewarm'
const HL_COLOR = 0xb37feb
const programObjectIds = new WeakMap()
let nextProgramObjectId = 1
const clamp = (v, a, b) => Math.max(a, Math.min(b, v))
const num = (v, fallback = 0) => Number.isFinite(Number(v)) ? Number(v) : fallback
const coord = p => {
  const lng = Array.isArray(p) ? p[0] : p?.lng, lat = Array.isArray(p) ? p[1] : p?.lat
  return lng != null && lat != null && lng !== '' && lat !== '' && Number.isFinite(Number(lng)) && Number.isFinite(Number(lat)) ? [Number(lng), Number(lat)] : null
}
const t293d05FirstNumber = (...values) => {
  for (const value of values) if (value != null && value !== '' && Number.isFinite(Number(value))) return Number(value)
  return null
}
const t293d05PointElevation = point => Array.isArray(point)
  ? t293d05FirstNumber(point[2], point[3])
  : t293d05FirstNumber(point?.invertElevation, point?.invert_elevation, point?.elevation, point?.elev, point?.altitude, point?.z, point?.level)
const lineRow = row => {
  const pipe = Array.isArray(row) ? { id: row[0], kind: row[1], diameter: row[2], risk: row[3], coords: row[4] } : row || {}
  const t293d05RawCoords = pipe.coords || pipe.coordinates
  const t293d05Coords = [], t293d05Elevations = []
  for (const t293d05RawPoint of Array.isArray(t293d05RawCoords) ? t293d05RawCoords : []) {
    const t293d05Point = coord(t293d05RawPoint)
    if (!t293d05Point) continue
    t293d05Coords.push(t293d05Point); t293d05Elevations.push(t293d05PointElevation(t293d05RawPoint))
  }
  return {
    ...pipe, diameter: num(pipe.diameter, 300), risk: num(pipe.risk), coords: t293d05Coords, elevations: t293d05Elevations,
    startDepth: t293d05FirstNumber(pipe.startDepth, pipe.start_depth, pipe.depthStart, pipe.depth_start, pipe.upstreamDepth),
    endDepth: t293d05FirstNumber(pipe.endDepth, pipe.end_depth, pipe.depthEnd, pipe.depth_end, pipe.downstreamDepth),
    startElevation: t293d05FirstNumber(pipe.startInvertElevation, pipe.start_invert_elevation, pipe.fromInvertElevation, pipe.from_invert_elevation, pipe.startElevation, pipe.start_elevation, pipe.fromElevation, pipe.from_elevation, pipe.upstreamInvert),
    endElevation: t293d05FirstNumber(pipe.endInvertElevation, pipe.end_invert_elevation, pipe.toInvertElevation, pipe.to_invert_elevation, pipe.endElevation, pipe.end_elevation, pipe.toElevation, pipe.to_elevation, pipe.downstreamInvert),
    surfaceElevation: t293d05FirstNumber(pipe.surfaceElevation, pipe.surface_elevation, pipe.groundElevation, pipe.ground_elevation),
  }
}
const manholeRow = row => Array.isArray(row) ? ({ id: row[0], code: row[1], kind: row[2], lng: row[3], lat: row[4], status: row[5], depth: num(row[6], 4) }) : row
const pipeKind = kind => /^(WS|污水|sewage|wastewater)/i.test(String(kind || '')) ? 'sewer' : /^(YS|雨水|storm)/i.test(String(kind || '')) ? 'storm' : 'other'
const ratio = value => { const parsed = Number(value); return Number.isFinite(parsed) ? clamp(parsed > 1 ? parsed / 100 : parsed, 0, 1) : 0 }
// /netgeo/lines returns the persisted PipeSegment.risk score on a 0–100 scale.
const pipeRisk = pipe => clamp(num(pipe.risk) / 100, 0, 1)
const pipeFullness = pipe => ratio(pipe.fullness ?? pipe.fillRatio ?? pipe.fill_ratio ?? pipe.fullnessRatio ?? pipe.saturation)
const pipeColor = (pipe, mode) => {
  const risk = pipeRisk(pipe), fullness = pipeFullness(pipe)
  if (mode === 'fullness') return fullness >= 0.8 ? 0xff4d4f : fullness >= 0.6 ? 0xffa940 : 0x49dcb1
  if (mode === 'risk') return risk >= 0.85 ? 0xff4d4f : risk >= 0.7 ? 0xffa940 : risk >= 0.4 ? 0xffd666 : 0x49dcb1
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

export function robustBounds(points, trimRatio = 0.05) {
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

function projectedData(lines, manholes) {
  const pipes = lines.filter(pipe => pipe.coords.length > 1)
  const corePipes = pipes
  const holePoints = manholes.map(raw => { const h = manholeRow(raw); return [num(h.lng), num(h.lat)] })
  const fitBounds = robustBounds([...corePipes.flatMap(pipe => pipe.coords.map(coord).filter(Boolean)), ...(corePipes.length ? [] : holePoints)], 0.01)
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

function enableInstanceColors(mesh) {
  if (!mesh?.instanceMatrix?.count || mesh.instanceColor) return mesh
  mesh.instanceColor = new THREE.InstancedBufferAttribute(new Float32Array(mesh.instanceMatrix.count * 3).fill(1), 3)
  mesh.instanceColor.needsUpdate = true
  return mesh
}
function t293d05SimplifyPolylineIndices(coords, maxSegments = MAX_PIPE_SEGMENTS) {
  if (coords.length <= maxSegments + 1) return coords.map((_, index) => index)
  const keep = [0, coords.length - 1]
  while (keep.length < maxSegments + 1) {
    let bestIndex = -1, bestDistance = -1
    for (let span = 1; span < keep.length; span++) {
      const start = coords[keep[span - 1]], end = coords[keep[span]]
      const dx = end[0] - start[0], dy = end[1] - start[1], lengthSq = dx * dx + dy * dy
      for (let index = keep[span - 1] + 1; index < keep[span]; index++) {
        const point = coords[index]
        const t = lengthSq ? clamp(((point[0] - start[0]) * dx + (point[1] - start[1]) * dy) / lengthSq, 0, 1) : 0
        const ox = point[0] - (start[0] + dx * t), oy = point[1] - (start[1] + dy * t)
        const distance = ox * ox + oy * oy
        if (distance > bestDistance) { bestDistance = distance; bestIndex = index }
      }
    }
    if (bestIndex < 0 || bestDistance <= 1e-14) break
    keep.push(bestIndex); keep.sort((a, b) => a - b)
  }
  return keep
}

function spatialOrder(items, coordinateOf, priorityOf = () => 0, gridSize = 8) {
  if (items.length < 2) return items
  const coordinates = items.map(coordinateOf).filter(Boolean)
  if (!coordinates.length) return [...items].sort((a, b) => priorityOf(b) - priorityOf(a))
  const minLng = Math.min(...coordinates.map(point => point[0])), maxLng = Math.max(...coordinates.map(point => point[0]))
  const minLat = Math.min(...coordinates.map(point => point[1])), maxLat = Math.max(...coordinates.map(point => point[1]))
  const buckets = Array.from({ length: gridSize * gridSize }, () => [])
  for (const item of items) {
    const point = coordinateOf(item)
    const x = clamp(Math.floor((point[0] - minLng) / Math.max(1e-12, maxLng - minLng) * gridSize), 0, gridSize - 1)
    const y = clamp(Math.floor((point[1] - minLat) / Math.max(1e-12, maxLat - minLat) * gridSize), 0, gridSize - 1)
    buckets[y * gridSize + x].push(item)
  }
  const populated = buckets.filter(bucket => bucket.length)
  populated.forEach(bucket => bucket.sort((a, b) => priorityOf(b) - priorityOf(a)))
  const ordered = []
  for (let depth = 0; ; depth++) {
    let added = false
    for (const bucket of populated) if (bucket[depth]) { ordered.push(bucket[depth]); added = true }
    if (!added) break
  }
  return ordered
}

function choosePipes(rows, t293d05PipeLimit = MAX_PIPES, t293d05SegmentLimit = MAX_PIPE_SEGMENTS) {
  const prepared = rows.map(row => {
    const pipe = lineRow(row)
    const t293d05UniqueCoords = [], t293d05UniqueElevations = []
    pipe.coords.forEach((point, t293d05Index) => {
      if (!t293d05Index || point[0] !== pipe.coords[t293d05Index - 1][0] || point[1] !== pipe.coords[t293d05Index - 1][1]) {
        t293d05UniqueCoords.push(point); t293d05UniqueElevations.push(pipe.elevations[t293d05Index])
      }
    })
    pipe.coords = t293d05UniqueCoords; pipe.elevations = t293d05UniqueElevations
    if (pipe.coords.length < 2) return null
    const first = pipe.coords[0], last = pipe.coords[pipe.coords.length - 1]
    return { pipe, priority: pipe.diameter + pipe.risk * 2, endpoints: [first, last] }
  }).filter(Boolean)
  const nodeKey = point => point.map(value => Number(value).toFixed(6)).join(',')
  const incident = new Map()
  for (const item of prepared) for (const point of item.endpoints) {
    const key = nodeKey(point), edges = incident.get(key) || []
    edges.push(item); incident.set(key, edges)
  }
  const byPriority = (a, b) => b.priority - a.priority
  for (const edges of incident.values()) edges.sort(byPriority)
  const selectedItems = [], selectedSet = new Set()
  const expandNetworks = seeds => {
    const queuedNodes = new Set(), cursorQueue = []
    const addPipe = item => {
      if (selectedSet.has(item) || selectedItems.length >= t293d05PipeLimit) return
      selectedSet.add(item); selectedItems.push(item)
      for (const point of item.endpoints) { const key = nodeKey(point); if (!queuedNodes.has(key)) { queuedNodes.add(key); cursorQueue.push(key) } }
    }
    for (const seed of seeds) addPipe(seed)
    while (cursorQueue.length && selectedItems.length < t293d05PipeLimit) {
      const edges = incident.get(cursorQueue.shift()) || []
      for (const edge of edges) {
        if (selectedSet.has(edge)) continue
        addPipe(edge)
        if (selectedItems.length >= t293d05PipeLimit) break
      }
    }
  }
  // Seed each pipe family from its largest main, then follow shared endpoints through branches.
  const familySeeds = ['sewer', 'storm', 'other'].map(kind => prepared.filter(item => pipeKind(item.pipe.kind) === kind).sort(byPriority)[0]).filter(Boolean)
  expandNetworks(familySeeds)
  for (const seed of [...prepared].sort(byPriority)) {
    if (selectedItems.length >= t293d05PipeLimit) break
    if (!selectedSet.has(seed)) expandNetworks([seed])
  }
  const selected = selectedItems.map(item => {
    const t293d05Indices = t293d05SimplifyPolylineIndices(item.pipe.coords, t293d05SegmentLimit)
    item.pipe.coords = t293d05Indices.map(index => item.pipe.coords[index])
    item.pipe.elevations = t293d05Indices.map(index => item.pipe.elevations[index])
    return item.pipe
  })
  return selected
}

function spatiallySelect(items, coordinateOf, limit) {
  const ordered = spatialOrder(items, coordinateOf, () => 0)
  if (ordered.length <= limit) return ordered
  return Array.from({ length: limit }, (_, index) => ordered[Math.floor(index * ordered.length / limit)])
}

function spatialCellCount(items, coordinateOf, gridSize = 8) {
  const points = items.map(coordinateOf).filter(Boolean)
  if (!points.length) return 0
  const minLng = points.reduce((value, point) => Math.min(value, point[0]), Infinity)
  const maxLng = points.reduce((value, point) => Math.max(value, point[0]), -Infinity)
  const minLat = points.reduce((value, point) => Math.min(value, point[1]), Infinity)
  const maxLat = points.reduce((value, point) => Math.max(value, point[1]), -Infinity)
  const cells = new Set(points.map(point => {
    const x = clamp(Math.floor((point[0] - minLng) / Math.max(1e-12, maxLng - minLng) * gridSize), 0, gridSize - 1)
    const y = clamp(Math.floor((point[1] - minLat) / Math.max(1e-12, maxLat - minLat) * gridSize), 0, gridSize - 1)
    return y * gridSize + x
  }))
  return cells.size
}

export function createUndergroundNetViews(camera, bounds, insets = {}, framingPoints = null) {
  const box = bounds?.isBox3 && !bounds.isEmpty() ? bounds : new THREE.Box3(new THREE.Vector3(-8, -8, -8), new THREE.Vector3(8, 0.5, 8))
  const center = box.getCenter(new THREE.Vector3())
  const size = box.getSize(new THREE.Vector3()), longX = size.x >= size.z
  const tanY = Math.tan(THREE.MathUtils.degToRad((camera?.fov || 42) / 2))
  const tanX = tanY * Math.max(0.01, camera?.aspect || 1)
  const leftInset = clamp(num(insets.left, .02), .01, .45), rightInset = clamp(num(insets.right, .02), .01, .45)
  const screenLeft = -1 + 2 * leftInset, screenRight = 1 - 2 * rightInset
  const screenTop = 1 - 2 * (insets.top || 0), screenBottom = -1 + 2 * (insets.bottom || 0)
  const offsetX = (screenLeft + screenRight) / 2, offsetY = (screenTop + screenBottom) / 2
  const corners = []
  for (const x of [box.min.x, box.max.x]) for (const y of [box.min.y, box.max.y]) for (const z of [box.min.z, box.max.z]) corners.push(new THREE.Vector3(x, y, z).sub(center))
  const fitPoints = Array.isArray(framingPoints) && framingPoints.length ? framingPoints.map(point => point.clone().sub(center)) : corners
  const fit = (label, direction) => {
    const forward = new THREE.Vector3(...direction).normalize()
    const right = new THREE.Vector3().crossVectors(new THREE.Vector3(0, 1, 0), forward).normalize()
    const up = new THREE.Vector3().crossVectors(forward, right).normalize()
    const minimumDistance = label === '地下透视全景' ? Math.max(size.x, size.z, 12) * MANHOLE_NEAR_DISTANCE_RATIO : 0
    let distance = 4, viewOffsetX = offsetX, viewOffsetY = offsetY
    if (label === '地下透视全景') {
      const offsetRange = atDistance => {
        let minX = -Infinity, maxX = Infinity, minY = -Infinity, maxY = Infinity
        for (const point of fitPoints) {
          const depth = atDistance - point.dot(forward)
          if (depth <= (camera?.near || .2)) return null
          const x = point.dot(right), y = point.dot(up)
          minX = Math.max(minX, screenLeft * depth / atDistance - x / (atDistance * tanX))
          maxX = Math.min(maxX, screenRight * depth / atDistance - x / (atDistance * tanX))
          minY = Math.max(minY, screenBottom * depth / atDistance - y / (atDistance * tanY))
          maxY = Math.min(maxY, screenTop * depth / atDistance - y / (atDistance * tanY))
        }
        return minX <= maxX && minY <= maxY ? { minX, maxX, minY, maxY } : null
      }
      let farDistance = minimumDistance, fitRange = offsetRange(farDistance)
      if (!fitRange) {
        farDistance = Math.max(farDistance, 4)
        while (!fitRange && farDistance < 100000) { farDistance *= 2; fitRange = offsetRange(farDistance) }
        if (fitRange) {
          let nearDistance = minimumDistance
          for (let iteration = 0; iteration < 24; iteration++) {
            const middle = (nearDistance + farDistance) / 2, middleRange = offsetRange(middle)
            if (middleRange) { farDistance = middle; fitRange = middleRange }
            else nearDistance = middle
          }
        }
      }
      distance = farDistance
      if (fitRange) { viewOffsetX = (fitRange.minX + fitRange.maxX) / 2; viewOffsetY = (fitRange.minY + fitRange.maxY) / 2 }
    } else {
      const fittedDistance = fitPoints.reduce((max, point) => {
        const x = point.dot(right) / tanX, y = point.dot(up) / tanY, z = point.dot(forward)
        return Math.max(max, (x + screenRight * z) / Math.max(.01, screenRight - offsetX), (-x - screenLeft * z) / Math.max(.01, offsetX - screenLeft), (y + screenTop * z) / Math.max(.01, screenTop - offsetY), (-y - screenBottom * z) / Math.max(.01, offsetY - screenBottom), z + (camera?.near || .2) * 2)
      }, 4)
      distance = Math.max(fittedDistance, minimumDistance)
    }
    const target = center.clone().addScaledVector(right, -viewOffsetX * distance * tanX).addScaledVector(up, -viewOffsetY * distance * tanY)
    return { label, position: target.clone().addScaledVector(forward, distance).toArray(), target: target.toArray(), offsetX: viewOffsetX, offsetY: viewOffsetY }
  }
  const viewCoverage = (direction, view) => {
    const forward = new THREE.Vector3(...direction).normalize()
    const right = new THREE.Vector3().crossVectors(new THREE.Vector3(0, 1, 0), forward).normalize()
    const up = new THREE.Vector3().crossVectors(forward, right).normalize()
    const distance = new THREE.Vector3(...view.position).distanceTo(new THREE.Vector3(...view.target))
    const viewOffsetX = view.offsetX ?? offsetX, viewOffsetY = view.offsetY ?? offsetY
    let minX = Infinity, maxX = -Infinity, minY = Infinity, maxY = -Infinity
    for (const corner of fitPoints) {
      const depth = Math.max(camera?.near || .2, distance - corner.dot(forward))
      const x = (corner.dot(right) + viewOffsetX * distance * tanX) / (depth * tanX)
      const y = (corner.dot(up) + viewOffsetY * distance * tanY) / (depth * tanY)
      minX = Math.min(minX, x); maxX = Math.max(maxX, x); minY = Math.min(minY, y); maxY = Math.max(maxY, y)
    }
    const widthRatio = (maxX - minX) / 2, heightRatio = (maxY - minY) / 2
    const topBlankRatio = (1 - maxY) / 2, bottomBlankRatio = (1 + minY) / 2
    const topOverflow = Math.max(0, topBlankRatio - .12), bottomOverflow = Math.max(0, bottomBlankRatio - (insets.bottom || 0) - .04)
    const widthShortfall = Math.max(0, TARGET_PIPE_SCREEN_WIDTH_RATIO - widthRatio)
    return { score: widthRatio - widthShortfall * 10 - topOverflow * 1000 - bottomOverflow * 100, widthRatio, heightRatio, topBlankRatio, bottomBlankRatio }
  }
  let all = null, bestScore = -Infinity
  for (let pitchDegrees = 12; pitchDegrees <= 42; pitchDegrees += 2) for (let yawDegrees = -40; yawDegrees <= 40; yawDegrees += 2) {
    const pitch = THREE.MathUtils.degToRad(pitchDegrees), yaw = THREE.MathUtils.degToRad(yawDegrees), cosPitch = Math.cos(pitch)
    const direction = longX ? [Math.sin(yaw) * cosPitch, Math.sin(pitch), Math.cos(yaw) * cosPitch] : [Math.cos(yaw) * cosPitch, Math.sin(pitch), Math.sin(yaw) * cosPitch]
    const view = fit('地下透视全景', direction), coverage = viewCoverage(direction, view)
    if (coverage.score > bestScore) { bestScore = coverage.score; all = view }
  }
  return { all, top: fit('正射俯瞰', longX ? [0, 1, .001] : [.001, 1, 0]), section: fit('低角度剖面', longX ? [.12, .24, 1] : [1, .24, .12]) }
}

function assignDiameterTiers(pipes) {
  const t293d05Ordered = [...pipes].sort((a, b) => num(a.diameter, 300) - num(b.diameter, 300))
  const tierByPipe = new Map(), tiers = PIPE_WIDTHS_PIXELS.map(widthPixels => ({ widthPixels, count: 0, minMm: Infinity, maxMm: -Infinity }))
  t293d05Ordered.forEach((pipe, index) => {
    const tierIndex = Math.min(tiers.length - 1, Math.floor(index * tiers.length / Math.max(1, t293d05Ordered.length)))
    const diameter = clamp(num(pipe.diameter, 300), 80, 2400), tier = tiers[tierIndex]
    tierByPipe.set(pipe, tierIndex); tier.count++; tier.minMm = Math.min(tier.minMm, diameter); tier.maxMm = Math.max(tier.maxMm, diameter)
  })
  return { tierByPipe, tiers: tiers.map(tier => ({ ...tier, minMm: tier.count ? tier.minMm : null, maxMm: tier.count ? tier.maxMm : null })) }
}
function t293d05PipeProfile(pipe, points, projection) {
  const t293d05Lengths = [0]
  for (let t293d05Index = 1; t293d05Index < points.length; t293d05Index++) t293d05Lengths.push(t293d05Lengths[t293d05Index - 1] + points[t293d05Index - 1].distanceTo(points[t293d05Index]))
  const t293d05Run = t293d05Lengths.at(-1) || 0
  const t293d05CoordinateElevations = Array.isArray(pipe.elevations) ? pipe.elevations : []
  const t293d05StartElevation = pipe.startElevation ?? t293d05CoordinateElevations.find(value => value != null) ?? null
  const t293d05EndElevation = pipe.endElevation ?? [...t293d05CoordinateElevations].reverse().find(value => value != null) ?? null
  const t293d05HasElevationPair = Number.isFinite(t293d05StartElevation) && Number.isFinite(t293d05EndElevation)
  const t293d05BaseDepth = clamp(pipeDepth(pipe.kind), .6, 8)
  let t293d05StartDepth = pipe.startDepth, t293d05EndDepth = pipe.endDepth
  const t293d05Estimated = t293d05StartDepth == null && t293d05EndDepth == null && !t293d05HasElevationPair
  const t293d05VerticalScale = clamp(projection.scale, .04, 1.5)
  if (t293d05StartDepth == null && pipe.surfaceElevation != null && t293d05StartElevation != null) t293d05StartDepth = (pipe.surfaceElevation - t293d05StartElevation) * t293d05VerticalScale
  if (t293d05EndDepth == null && pipe.surfaceElevation != null && t293d05EndElevation != null) t293d05EndDepth = (pipe.surfaceElevation - t293d05EndElevation) * t293d05VerticalScale
  if (t293d05StartDepth == null) t293d05StartDepth = t293d05BaseDepth
  if (t293d05EndDepth == null) {
    if (t293d05HasElevationPair) {
      t293d05EndDepth = t293d05StartDepth - (t293d05EndElevation - t293d05StartElevation) * t293d05VerticalScale
    } else {
      const t293d05Slope = clamp(.0035 * Math.sqrt(300 / clamp(num(pipe.diameter, 300), 80, 1600)), .001, .009)
      const t293d05Drop = Math.max(.04, t293d05Run * t293d05Slope)
      if (t293d05Estimated) t293d05StartDepth -= t293d05Drop / 2
      t293d05EndDepth = t293d05StartDepth + t293d05Drop
    }
  }
  t293d05StartDepth = clamp(t293d05StartDepth, .6, 8); t293d05EndDepth = clamp(t293d05EndDepth, .6, 8)
  const t293d05Y = t293d05Lengths.map((distance, index) => {
    const t293d05Elevation = t293d05CoordinateElevations[index]
    if (Number.isFinite(t293d05Elevation) && Number.isFinite(t293d05StartElevation)) {
      const t293d05Depth = pipe.surfaceElevation != null
        ? (pipe.surfaceElevation - t293d05Elevation) * t293d05VerticalScale
        : t293d05StartDepth - (t293d05Elevation - t293d05StartElevation) * t293d05VerticalScale
      return -clamp(t293d05Depth, .6, 8)
    }
    return -t293d05StartDepth + (t293d05StartDepth - t293d05EndDepth) * (t293d05Run ? distance / t293d05Run : 0)
  })
  return { y: t293d05Y, depth: (t293d05StartDepth + t293d05EndDepth) / 2, source: t293d05Estimated ? 'estimated' : 'design' }
}

function programVariantKey(object, material, scene, renderer) {
  return [
    material.type, object.isInstancedMesh ? 'instanced' : 'single', object.instanceColor ? 'instanceColor' : 'noInstanceColor',
    object.isPoints ? 'points' : object.isLine ? 'line' : 'mesh',
    object.geometry?.attributes?.color ? 'vertexColor' : 'noVertexColor', material.vertexColors,
    material.clippingPlanes?.length || 0, material.side, material.flatShading, material.toneMapped, material.alphaTest, material.transparent ? 'transparent' : 'opaque',
    material.map ? 'map' : 'noMap', material.alphaMap ? 'alphaMap' : 'noAlphaMap', material.normalMap ? 'normalMap' : 'noNormalMap',
    material.defines ? JSON.stringify(material.defines) : '',
    material.customProgramCacheKey?.() || '', material.fog && scene.fog?.isFogExp2 ? 'fogExp2' : material.fog && scene.fog ? 'fog' : 'noFog', renderer.shadowMap?.enabled, scene.environment?.uuid || '',
  ].join(':')
}
function rendererProgramEntries(renderer) {
  return (renderer?.info?.programs || []).map((program, index) => {
    const cacheKey = program?.cacheKey ?? program?.program?.cacheKey ?? null
    const name = program?.name ?? program?.program?.name ?? null
    if (program && typeof program === 'object' && !programObjectIds.has(program)) programObjectIds.set(program, nextProgramObjectId++)
    const id = cacheKey != null ? 'cache:' + cacheKey : program && typeof program === 'object' ? 'object:' + programObjectIds.get(program) : 'program:' + index
    return { id, cacheKey, name, program }
  })
}
function rendererProgramList(renderer) { return rendererProgramEntries(renderer).map(({ id, cacheKey, name }) => ({ id, cacheKey, name })) }
function programSetDifference(before, after) {
  const known = new Set(before.map(program => program.id))
  return after.filter(program => !known.has(program.id))
}
function forceProgramLink(programEntry) {
  const candidates = [programEntry?.program?.program, programEntry?.program, programEntry]
  for (const candidate of candidates) {
    if (typeof candidate?.getUniforms === 'function') { candidate.getUniforms(); return 'uniforms' }
    if (typeof candidate?.getAttributes === 'function') { candidate.getAttributes(); return 'attributes' }
  }
  throw new Error('compiled program does not expose a synchronous link check')
}
function framePipeEnvelope(camera, entries, renderer, host, sceneSpan, target) {
  if (!camera || !entries.length) return { pipeScreenWidthRatio: 0, topBlankRatio: 0, bottomBlankRatio: 0, distance: null, sceneSpan: sceneSpan ?? null, distanceSceneSpanRatio: null, shortfallReason: 'pipe envelope is unavailable' }
  camera.updateMatrixWorld(true)
  const width = Math.max(1, renderer?.domElement?.clientWidth || host?.clientWidth || 1)
  const height = Math.max(1, renderer?.domElement?.clientHeight || host?.clientHeight || 1)
  const projected = []
  const point = new THREE.Vector3()
  for (const entry of entries) for (const endpoint of [entry.a, entry.b]) {
    point.copy(endpoint).project(camera)
    if (point.z >= -1 && point.z <= 1) projected.push({ x: (point.x + 1) * .5 * width, y: (1 - point.y) * .5 * height })
  }
  if (!projected.length) return { pipeScreenWidthRatio: 0, topBlankRatio: 0, bottomBlankRatio: 0, distance: null, sceneSpan: sceneSpan ?? null, distanceSceneSpanRatio: null, shortfallReason: 'pipe endpoints are outside the camera frustum' }
  const radiusPixels = entries.reduce((max, entry) => {
    const depth = Math.max(camera.position.distanceTo(entry.a), camera.near)
    return Math.max(max, entry.radius * height / (2 * Math.tan(THREE.MathUtils.degToRad(camera.fov / 2)) * depth))
  }, 0)
  const minX = Math.min(...projected.map(point => point.x)) - radiusPixels, maxX = Math.max(...projected.map(point => point.x)) + radiusPixels
  const minY = Math.min(...projected.map(point => point.y)) - radiusPixels, maxY = Math.max(...projected.map(point => point.y)) + radiusPixels
  const pipeScreenWidthRatio = clamp((maxX - minX) / width, 0, 1), topBlankRatio = clamp(minY / height, 0, 1), bottomBlankRatio = clamp((height - maxY) / height, 0, 1)
  const distance = target ? camera.position.distanceTo(target) : null, distanceSceneSpanRatio = distance != null && sceneSpan ? distance / sceneSpan : null
  const shortfalls = []
  if (distanceSceneSpanRatio != null && distanceSceneSpanRatio < MANHOLE_NEAR_DISTANCE_RATIO) shortfalls.push('distance is below the manhole visibility threshold')
  if (pipeScreenWidthRatio < .75) shortfalls.push('pipe width is below 0.75 screen ratio while preserving the manhole visibility threshold')
  if (topBlankRatio > .12) shortfalls.push('top blank exceeds 0.12')
  return { pipeScreenWidthRatio, topBlankRatio, bottomBlankRatio, distance, sceneSpan: sceneSpan ?? null, distanceSceneSpanRatio, shortfallReason: shortfalls.join('; ') || null }
}
export function createUndergroundNetScene(engine, { lines = [], manholes = [], sensors = [], crossConnects = [], trace = null, colorMode = 'kind', shellAlpha = 0.15, storm = {}, stormRef, onLoadProgress, onPickPipe, onPickManhole } = {}) {
  const setupStartedAt = nowMs()
  const debugEnabled = typeof window !== 'undefined' && new URLSearchParams(window.location?.search || '').get('debug3d') === '1'
  const diagnostics = { synchronousSetupMs: 0, pipeBuildSlices: 0, maxPipeBuildSliceMs: 0, totalPipeBuildMs: 0, progressiveTasks: [], phaseTimings: [], longTasks: [], programVariants: [], programWarmupCount: 0, programWarmupMs: 0, programWarmupNewProgramCount: 0, programWarmupCacheHitCount: 0, programWarmupPerProgramMs: [], programWarmupForcedLink: false, programWarmupErrors: [], postRevealPrograms: { baseline: null, maxDelta: null, newPrograms: [], observedMs: 0, samples: [] } }
  const perfId = 'underground-net3d-' + Math.round(setupStartedAt * 1000)
  const measurePhase = (name, callback) => {
    const startedAt = nowMs(), startMark = perfId + ':' + name + ':start', endMark = perfId + ':' + name + ':end', measureName = perfId + ':' + name
    if (debugEnabled) globalThis.performance?.mark?.(startMark)
    try { return callback() } finally {
      const durationMs = nowMs() - startedAt
      diagnostics.phaseTimings.push({ name, startTime: startedAt, durationMs })
      if (debugEnabled && globalThis.performance?.mark && globalThis.performance?.measure) {
        globalThis.performance.mark(endMark)
        globalThis.performance.measure(measureName, startMark, endMark)
        globalThis.performance.clearMarks?.(startMark); globalThis.performance.clearMarks?.(endMark)
      }
    }
  }
  const scene = engine?.root || engine?.scene || engine?.world || engine
  if (!scene?.add) return { dispose() {} }
  const t293d05LowGpu = !!engine.lowGpu
  engine.pause?.(PREWARM_PAUSE_REASON)
  let sceneDisposed = false
  const root = new THREE.Group(); root.name = 'underground-net-scene'; root.visible = false; scene.add(root)
  const selectedPipes = measurePhase('choose-pipes', () => choosePipes(Array.isArray(lines) ? lines : [], t293d05LowGpu ? MAX_PIPES / 2 : MAX_PIPES, t293d05LowGpu ? 2 : MAX_PIPE_SEGMENTS))
  const pipeCoordinates = selectedPipes.flatMap(pipe => pipe.coords)
  const pipeBounds = pipeCoordinates.reduce((range, point) => ({
    minLng: Math.min(range.minLng, point[0]), maxLng: Math.max(range.maxLng, point[0]),
    minLat: Math.min(range.minLat, point[1]), maxLat: Math.max(range.maxLat, point[1]),
  }), { minLng: Infinity, maxLng: -Infinity, minLat: Infinity, maxLat: -Infinity })
  const hasPipeBounds = Number.isFinite(pipeBounds.minLng)
  const sourceManholeCount = Array.isArray(manholes) ? manholes.length : 0
  let selectedHoles = measurePhase('select-manholes', () => {
    const candidates = (Array.isArray(manholes) ? manholes : []).map(manholeRow).filter(hole => {
      const point = coord(hole)
      if (!point) return false
      if (!hasPipeBounds) return true
      const lngPad = Math.max((pipeBounds.maxLng - pipeBounds.minLng) * .04, .0001)
      const latPad = Math.max((pipeBounds.maxLat - pipeBounds.minLat) * .04, .0001)
      return point[0] >= pipeBounds.minLng - lngPad && point[0] <= pipeBounds.maxLng + lngPad && point[1] >= pipeBounds.minLat - latPad && point[1] <= pipeBounds.maxLat + latPad
    })
    if (candidates.length) return spatiallySelect(candidates, coord, t293d05LowGpu ? Math.floor(MAX_MANHOLES / 2) : MAX_MANHOLES)
    const endpoints = new Map()
    for (const pipe of selectedPipes) for (const point of [pipe.coords[0], pipe.coords[pipe.coords.length - 1]]) {
      const key = point[0].toFixed(6) + ',' + point[1].toFixed(6)
      if (!endpoints.has(key)) endpoints.set(key, { id: 'junction-' + key, code: '端点检查井', kind: pipe.kind, lng: point[0], lat: point[1], depth: pipeDepth(pipe.kind), synthetic: true })
    }
    return spatiallySelect([...endpoints.values()], coord, t293d05LowGpu ? Math.floor(MAX_MANHOLES / 2) : MAX_MANHOLES)
  })
  const fallbackManholeCount = selectedHoles.filter(hole => hole.synthetic).length
  const hitTargets = [], projection = measurePhase('project-network', () => projectedData(selectedPipes, selectedHoles))
  if (!projection) { root.visible = true; engine.resume?.(PREWARM_PAUSE_REASON); onLoadProgress?.(100); return { root, empty: true, dispose: () => { scene.remove(root); root.clear() } } }
  const t293d05PipePoints = new Map()
  for (const t293d05Pipe of selectedPipes) {
    const t293d05Points = t293d05Pipe.coords.map(coordinate => projection.point(coordinate))
    const t293d05Profile = t293d05PipeProfile(t293d05Pipe, t293d05Points, projection)
    t293d05Pipe.depth = t293d05Profile.depth
    t293d05Pipe.t293d05ProfileSource = t293d05Profile.source
    t293d05PipePoints.set(t293d05Pipe, t293d05Points.map((point, index) => point.setY(t293d05Profile.y[index])))
  }
  const pipeWorldBounds = new THREE.Box3()
  for (const t293d05Points of t293d05PipePoints.values()) for (const t293d05Point of t293d05Points) pipeWorldBounds.expandByPoint(t293d05Point)
  if (pipeWorldBounds.isEmpty()) {
    const extent = projection.fitBounds
    pipeWorldBounds.setFromPoints([projection.point([extent.minLng, extent.minLat]), projection.point([extent.maxLng, extent.maxLat])])
    pipeWorldBounds.min.y = -4.8; pipeWorldBounds.max.y = .3
  } else {
    pipeWorldBounds.min.y -= .3; pipeWorldBounds.max.y += .3
  }
  const pipeFootprint = pipeWorldBounds.getSize(new THREE.Vector3())
  const framePaddingX = Math.max(pipeFootprint.x * .01, .08), framePaddingZ = Math.max(pipeFootprint.z * .01, .08)
  const bounds = pipeWorldBounds.clone().expandByVector(new THREE.Vector3(framePaddingX, 0, framePaddingZ))
  const center = bounds.getCenter(new THREE.Vector3()), size = bounds.getSize(new THREE.Vector3())
  const sceneSpan = Math.max(size.x, size.z, 12)
  const diameterOf = pipe => clamp(num(pipe.diameter, 300), 80, 2400)
  const diameterTiers = assignDiameterTiers(selectedPipes), tierOf = pipe => diameterTiers.tierByPipe.get(pipe) ?? 0
  // Convert DN millimetres to a physical metre radius before applying a bounded display scale.
  const t293d05PhysicalScale = clamp(projection.scale, .04, 1.5)
  const radiusOf = pipe => diameterOf(pipe) / 2000 * t293d05PhysicalScale * (diameterOf(pipe) >= 1000 ? 1.12 : diameterOf(pipe) >= 600 ? 1.08 : 1)
  const groundWidth = Math.max(.1, pipeFootprint.x * 1.08), groundDepth = Math.max(.1, pipeFootprint.z * 1.08)
  const left = center.x - groundWidth / 2, back = center.z - groundDepth / 2
  const pending = [[], [], []]
  const shell = new THREE.Group(); shell.name = 'surface-shell'; shell.userData.shell = true; shell.userData.baseOpacity = shellAlpha; root.add(shell)
  const citySurface = new THREE.Group(); citySurface.name = 'city-surface-details'; citySurface.userData.surface = true; root.add(citySurface)
  const underground = new THREE.Group(); underground.name = 'geology-and-network'; root.add(underground)
  // Flat, unlit strata avoid software-renderer PBR/texture compilation on first open.
  const terrainColors = [0x526f7d, 0x8a765c, 0x777366, 0x6a6254]
  const terrainMaterials = [
    new THREE.MeshBasicMaterial({ color: terrainColors[0], transparent: true, opacity: shellAlpha, depthWrite: false, side: THREE.DoubleSide, forceSinglePass: true }),
    new THREE.MeshBasicMaterial({ color: 0xffffff, transparent: true, opacity: shellAlpha, depthWrite: false, side: THREE.DoubleSide, forceSinglePass: true }),
  ]
  const strata = [0, -1.5, -4, -8]
  pending[0].push(() => {
    const road = new THREE.Mesh(new THREE.PlaneGeometry(groundWidth, groundDepth), terrainMaterials[0]); road.name = 'surface-road'; road.userData.shell = true; road.userData.noClip = true; road.renderOrder = 1; road.rotation.x = -Math.PI / 2; road.position.set(center.x, 0.025, center.z); shell.add(road)
    const soilBoxes = []
    for (let i = 0; i < strata.length - 1; i++) { const top = strata[i], bottom = strata[i + 1], h = top - bottom, color = terrainColors[i + 1]
      // Leave the near sides open so the soil section cannot hide the pipes.
      soilBoxes.push({ w: groundWidth, h, d: .6, x: center.x, y: (top + bottom) / 2, z: back, color }, { w: .6, h, d: groundDepth, x: left, y: (top + bottom) / 2, z: center.z, color })
    }
    soilBoxes.push({ w: groundWidth, h: .2, d: groundDepth, x: center.x, y: -8.1, z: center.z, color: terrainColors[3] })
    const soil = new THREE.InstancedMesh(new THREE.BoxGeometry(1, 1, 1), terrainMaterials[1], soilBoxes.length), soilDummy = new THREE.Object3D()
    soil.name = 'surface-soil-shell'; soil.userData.shell = true; soil.renderOrder = 1
    soilBoxes.forEach((box, index) => { soilDummy.position.set(box.x, box.y, box.z); soilDummy.scale.set(box.w, box.h, box.d); soilDummy.updateMatrix(); soil.setMatrixAt(index, soilDummy.matrix); soil.setColorAt(index, new THREE.Color(box.color)) })
    soil.instanceMatrix.needsUpdate = true; soil.computeBoundingSphere(); shell.add(soil)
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
    const blocks = [], addBlock = (x, y, z, sx, sy, sz, color) => blocks.push({ x, y, z, sx, sy, sz, color })
    const longX = groundWidth >= groundDepth, roadWidth = (longX ? groundDepth : groundWidth) * .58
    const sideWidth = Math.max(.12, ((longX ? groundDepth : groundWidth) - roadWidth) / 2)
    const roadLength = longX ? groundWidth : groundDepth
    addBlock(center.x, .035, center.z, longX ? roadLength : roadWidth, .035, longX ? roadWidth : roadLength, 0x30363b)
    for (const side of [-1, 1]) {
      const offset = roadWidth / 2 + sideWidth / 2
      addBlock(center.x + (longX ? 0 : side * offset), .055, center.z + (longX ? side * offset : 0), longX ? roadLength : sideWidth, .08, longX ? sideWidth : roadLength, 0xb7b9b5)
      addBlock(center.x + (longX ? 0 : side * (roadWidth / 2 + .025)), .09, center.z + (longX ? side * (roadWidth / 2 + .025) : 0), longX ? roadLength : .06, .12, longX ? .06 : roadLength, 0xd3c7a5)
    }
    const stripeCount = 8
    for (let i = 0; i < stripeCount; i++) {
      const along = (i - (stripeCount - 1) / 2) * Math.min(.18, roadLength / 40)
      addBlock(center.x + (longX ? along : 0), .06, center.z + (longX ? 0 : along), longX ? .08 : roadWidth * .72, .012, longX ? roadWidth * .72 : .08, 0xe5e5df)
    }
    // Drain grates sit in the curb line above each connected storm main.
    const stormPipes = selectedPipes.filter(pipe => pipeKind(pipe.kind) === 'storm').slice(0, t293d05LowGpu ? 12 : 32)
    const gratePositions = stormPipes.map(pipe => {
      const t293d05Point = projection.point(pipe.coords[Math.floor((pipe.coords.length - 1) / 2)])
      if (longX) t293d05Point.z = center.z + (t293d05Point.z < center.z ? -1 : 1) * roadWidth / 2
      else t293d05Point.x = center.x + (t293d05Point.x < center.x ? -1 : 1) * roadWidth / 2
      return t293d05Point
    })
    gratePositions.forEach(point => {
      for (const side of [-1, 1]) {
        const x = point.x + (longX ? 0 : side * .105), z = point.z + (longX ? side * .105 : 0)
        addBlock(x, .14, z, longX ? .31 : .085, .028, longX ? .085 : .31, 0x20282c)
        for (let bar = 0; bar < 4; bar++) {
          const along = (bar - 1.5) * .065
          addBlock(x + (longX ? along : 0), .158, z + (longX ? 0 : along), longX ? .012 : .064, .009, longX ? .064 : .012, 0x68767a)
        }
      }
    })
    const surfaceObjects = [], t293d05TreeCanopies = [], t293d05SurfaceMaterial = terrainMaterials[0].clone()
    t293d05SurfaceMaterial.color.setHex(0xffffff); t293d05SurfaceMaterial.opacity = .76; t293d05SurfaceMaterial.depthWrite = false
    // Keep the street reference intact while sharing the prepared one-plane instanced program.
    t293d05SurfaceMaterial.clippingPlanes = [new THREE.Plane(new THREE.Vector3(0, -1, 0), 10000)]
    const placeBlock = (position, scale, color) => blocks.push({ x: position.x, y: position.y, z: position.z, sx: scale.x, sy: scale.y, sz: scale.z, color })
    for (let i = 0; i < 4; i++) {
      const fraction = (i + 1) / 5, along = -roadLength / 2 + roadLength * fraction
      const x = center.x + (longX ? along : 0), z = center.z + (longX ? 0 : along)
      for (const side of [-1, 1]) {
        const edgeX = x + (longX ? 0 : side * (roadWidth / 2 + sideWidth * .72)), edgeZ = z + (longX ? side * (roadWidth / 2 + sideWidth * .72) : 0)
        placeBlock(new THREE.Vector3(edgeX, .72, edgeZ), new THREE.Vector3(.05, 1.35, .05), 0x4a5356)
        placeBlock(new THREE.Vector3(edgeX + (longX ? .17 : 0), 1.36, edgeZ + (longX ? 0 : .17)), new THREE.Vector3(.38, .045, .045), 0x4a5356)
        placeBlock(new THREE.Vector3(edgeX - (longX ? .17 : 0), 1.36, edgeZ - (longX ? 0 : .17)), new THREE.Vector3(.38, .045, .045), 0x4a5356)
        const buildingX = edgeX + (longX ? 0 : side * .42), buildingZ = edgeZ + (longX ? side * .42 : 0), buildingHeight = 1.2 + (i % 2) * .4
        const buildingColor = i % 2 ? 0x87949a : 0x9b8f7c
        placeBlock(new THREE.Vector3(buildingX, .62, buildingZ), new THREE.Vector3(.75, buildingHeight, .8), buildingColor)
        placeBlock(new THREE.Vector3(buildingX, .62 + buildingHeight / 2, buildingZ), new THREE.Vector3(.8, .055, .85), 0x737d80)
        const facadeZ = buildingZ + (longX ? side * .405 : 0)
        for (let floor = 0; floor < 2; floor++) for (let window = 0; window < 2; window++) {
          const windowX = buildingX + (window ? .19 : -.19)
          placeBlock(new THREE.Vector3(windowX, .42 + floor * .38, facadeZ), new THREE.Vector3(.17, .12, .018), 0xb8d8de)
          placeBlock(new THREE.Vector3(windowX, .42 + floor * .38, facadeZ + (longX ? side * .012 : 0)), new THREE.Vector3(.19, .018, .022), 0x606c70)
        }
        placeBlock(new THREE.Vector3(buildingX + .27, .22, facadeZ), new THREE.Vector3(.13, .3, .025), 0x493f35)
        placeBlock(new THREE.Vector3(buildingX, .62 + buildingHeight / 2, buildingZ + (longX ? 0 : side * .42)), new THREE.Vector3(.8, .055, .04), 0x737d80)
        if (i % (t293d05LowGpu ? 4 : 2) === 0) {
          const treeX = edgeX + (longX ? 0 : side * .2), treeZ = edgeZ + (longX ? side * .2 : 0)
          placeBlock(new THREE.Vector3(treeX, .35, treeZ), new THREE.Vector3(.07, .62, .07), 0x725b3b)
          for (let tier = 0; tier < 3; tier++) t293d05TreeCanopies.push({ x: treeX, y: .58 + tier * .2, z: treeZ, radius: .34 - tier * .075, height: .58 - tier * .06, color: tier ? 0x4a7b4c : 0x548b52 })
        }
      }
    }
    if (blocks.length) {
      const t293d05SurfaceMesh = new THREE.InstancedMesh(new THREE.BoxGeometry(1, 1, 1), t293d05SurfaceMaterial, blocks.length), t293d05SurfaceDummy = new THREE.Object3D()
      t293d05SurfaceMesh.name = 'city-surface-details'; t293d05SurfaceMesh.renderOrder = 2; t293d05SurfaceMesh.userData.surface = true; t293d05SurfaceMesh.userData.noClip = true; enableInstanceColors(t293d05SurfaceMesh)
      blocks.forEach((block, index) => {
        t293d05SurfaceDummy.position.set(block.x, block.y, block.z); t293d05SurfaceDummy.scale.set(block.sx, block.sy, block.sz); t293d05SurfaceDummy.updateMatrix()
        t293d05SurfaceMesh.setMatrixAt(index, t293d05SurfaceDummy.matrix); t293d05SurfaceMesh.setColorAt(index, new THREE.Color(block.color))
      })
      t293d05SurfaceMesh.instanceMatrix.needsUpdate = true; t293d05SurfaceMesh.instanceColor.needsUpdate = true; t293d05SurfaceMesh.computeBoundingSphere(); surfaceObjects.push(t293d05SurfaceMesh)
    }
    if (t293d05TreeCanopies.length) {
      const t293d05TreeGeometry = new THREE.ConeGeometry(1, 1, t293d05LowGpu ? 5 : 8), t293d05TreeMesh = new THREE.InstancedMesh(t293d05TreeGeometry, t293d05SurfaceMaterial, t293d05TreeCanopies.length), t293d05TreeDummy = new THREE.Object3D()
      t293d05TreeMesh.name = 'city-street-tree-canopies'; t293d05TreeMesh.renderOrder = 2; t293d05TreeMesh.userData.surface = true; t293d05TreeMesh.userData.noClip = true; enableInstanceColors(t293d05TreeMesh)
      t293d05TreeCanopies.forEach((tree, index) => {
        t293d05TreeDummy.position.set(tree.x, tree.y, tree.z); t293d05TreeDummy.scale.set(tree.radius, tree.height, tree.radius); t293d05TreeDummy.updateMatrix()
        t293d05TreeMesh.setMatrixAt(index, t293d05TreeDummy.matrix); t293d05TreeMesh.setColorAt(index, new THREE.Color(tree.color))
      })
      t293d05TreeMesh.instanceMatrix.needsUpdate = true; t293d05TreeMesh.instanceColor.needsUpdate = true; t293d05TreeMesh.computeBoundingSphere(); surfaceObjects.push(t293d05TreeMesh)
    }
    citySurface.add(...surfaceObjects)
    if (gratePositions.length) {
      const inletBranches = new THREE.InstancedMesh(pipeGeometry, pipeMaterial, gratePositions.length * 2), branchDummy = new THREE.Object3D(), t293d05BranchDelta = new THREE.Vector3()
      inletBranches.name = 'network-rain-inlet-branches'; inletBranches.renderOrder = 4; enableInstanceColors(inletBranches)
      gratePositions.forEach((point, index) => {
        const t293d05Pipe = stormPipes[index], t293d05BranchPoints = t293d05PipePoints.get(t293d05Pipe) || []
        const t293d05PipePoint = t293d05BranchPoints[Math.floor((t293d05BranchPoints.length - 1) / 2)]
        const t293d05BottomY = t293d05PipePoint?.y ?? -(t293d05Pipe.depth || pipeDepth('YS'))
        const t293d05BranchBend = new THREE.Vector3(point.x, t293d05BottomY + .12, point.z)
        const t293d05BranchTop = new THREE.Vector3(point.x, .12, point.z)
        const t293d05Target = t293d05PipePoint || new THREE.Vector3(point.x, t293d05BottomY, point.z)
        for (const [t293d05Part, t293d05A, t293d05B] of [[0, t293d05BranchTop, t293d05BranchBend], [1, t293d05BranchBend, t293d05Target]]) {
          t293d05BranchDelta.subVectors(t293d05B, t293d05A); const t293d05Length = t293d05BranchDelta.length()
          branchDummy.position.copy(t293d05A).lerp(t293d05B, .5); branchDummy.quaternion.setFromUnitVectors(pipeAxis, t293d05BranchDelta.normalize()); branchDummy.scale.set(.055, Math.max(.001, t293d05Length), .055); branchDummy.updateMatrix()
          inletBranches.setMatrixAt(index * 2 + t293d05Part, branchDummy.matrix); inletBranches.setColorAt(index * 2 + t293d05Part, new THREE.Color(0x38bdf8))
        }
      })
      inletBranches.instanceMatrix.needsUpdate = true; inletBranches.instanceColor.needsUpdate = true; inletBranches.computeBoundingSphere(); underground.add(inletBranches)
    }
  })
  const pipeEntries = [], pipeJointEntries = []; let segmentCount = 0
  for (const p of selectedPipes) {
    const color = pipeColor(p, colorMode), pts = t293d05PipePoints.get(p) || []
    const radius = radiusOf(p)
    for (let i = 1; i < pts.length && segmentCount < MAX_PIPE_INSTANCES; i++) if (pts[i - 1].distanceToSquared(pts[i]) >= .0001) { pipeEntries.push({ a: pts[i - 1], b: pts[i], pipe: p, radius, color: new THREE.Color(color) }); segmentCount++ }
    for (let i = 1; i < pts.length - 1; i++) pipeJointEntries.push({ position: pts[i], pipe: p, radius, color: new THREE.Color(color) })
  }
  const pipeMeshes = [], pipeGeometry = new THREE.CylinderGeometry(1, 1, 1, t293d05LowGpu ? 6 : 10, 1, false), pipeAxis = new THREE.Vector3(0, 1, 0)
  const pipeMaterial = new THREE.MeshBasicMaterial({ color: 0xffffff, toneMapped: false, transparent: false, opacity: 1, depthTest: true, depthWrite: true })
  const pipeWaterMaterial = pipeMaterial.clone(); pipeWaterMaterial.color.setHex(0x38bdf8); pipeWaterMaterial.depthTest = false; pipeWaterMaterial.depthWrite = false
  const pipeWaterMesh = pipeEntries.length ? new THREE.InstancedMesh(pipeGeometry, pipeWaterMaterial, pipeEntries.length) : null
  if (pipeWaterMesh) { pipeWaterMesh.name = 'network-pipe-water-flow'; pipeWaterMesh.renderOrder = 4.5; pipeWaterMesh.frustumCulled = false; enableInstanceColors(pipeWaterMesh) }
  const waterFlowEntries = pipeEntries
  const pipeMesh = pipeEntries.length ? new THREE.InstancedMesh(pipeGeometry, pipeMaterial, pipeEntries.length) : null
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
    pipeDummy.scale.set(radius, length + radius * 1.2, radius); pipeDummy.updateMatrix(); mesh.setMatrixAt(index, pipeDummy.matrix)
    entry.radius = radius
  }
  const jointGeometry = new THREE.SphereGeometry(1, t293d05LowGpu ? 5 : 8, t293d05LowGpu ? 4 : 6)
  const pipeJointMesh = pipeJointEntries.length ? new THREE.InstancedMesh(jointGeometry, pipeMaterial, pipeJointEntries.length) : null
  let pipeJointsReady = false, widthUpdateReady = false, widthUpdateRunning = false, widthUpdateRequested = false
  let widthUpdateTimer = null, lastWidthUpdateAt = -Infinity
  if (pipeJointMesh) {
    pipeJointMesh.name = 'network-pipe-joints'; pipeJointMesh.renderOrder = 4; pipeJointMesh.frustumCulled = false
    pipeJointMesh.instanceColor = new THREE.InstancedBufferAttribute(new Float32Array(pipeJointEntries.length * 3).fill(1), 3)
    pipeJointMesh.count = 0
  }
  const t293d05FirstPipeEntries = new Map()
  for (const t293d05Entry of pipeEntries) if (!t293d05FirstPipeEntries.has(t293d05Entry.pipe)) t293d05FirstPipeEntries.set(t293d05Entry.pipe, t293d05Entry)
  const t293d05SocketEntries = [...t293d05FirstPipeEntries.values()].slice(0, t293d05LowGpu ? 80 : 180)
  const t293d05PipeSocketMesh = t293d05SocketEntries.length ? new THREE.InstancedMesh(new THREE.CylinderGeometry(1, 1, 1, t293d05LowGpu ? 4 : 6, 1, true), pipeMaterial, t293d05SocketEntries.length) : null
  if (t293d05PipeSocketMesh) {
    t293d05PipeSocketMesh.name = 'network-pipe-socket-bands'; t293d05PipeSocketMesh.renderOrder = 4; enableInstanceColors(t293d05PipeSocketMesh)
    t293d05SocketEntries.forEach((t293d05Entry, t293d05Index) => {
      pipeDelta.subVectors(t293d05Entry.b, t293d05Entry.a)
      const t293d05Length = pipeDelta.length(), t293d05Axis = pipeDelta.normalize()
      pipeDummy.position.copy(t293d05Entry.a).addScaledVector(t293d05Axis, Math.min(t293d05Length * .16, t293d05Entry.radius * 2))
      pipeDummy.quaternion.setFromUnitVectors(pipeAxis, t293d05Axis); pipeDummy.scale.set(t293d05Entry.radius * 1.28, Math.max(.025, t293d05Entry.radius * .28), t293d05Entry.radius * 1.28); pipeDummy.updateMatrix()
      t293d05PipeSocketMesh.setMatrixAt(t293d05Index, pipeDummy.matrix); t293d05PipeSocketMesh.setColorAt(t293d05Index, t293d05Entry.color)
    })
    t293d05PipeSocketMesh.instanceMatrix.needsUpdate = true; t293d05PipeSocketMesh.instanceColor.needsUpdate = true; t293d05PipeSocketMesh.computeBoundingSphere()
  }
  const t293d05SeatEntries = pipeEntries.filter(t293d05Entry => diameterOf(t293d05Entry.pipe) >= 600).slice(0, t293d05LowGpu ? 16 : 40)
  const t293d05PipeSeatMesh = t293d05SeatEntries.length ? new THREE.InstancedMesh(new THREE.CylinderGeometry(1, 1, 1, t293d05LowGpu ? 4 : 6, 1, true, 0, Math.PI), pipeMaterial, t293d05SeatEntries.length) : null
  if (t293d05PipeSeatMesh) {
    t293d05PipeSeatMesh.name = 'network-large-pipe-saddles'; t293d05PipeSeatMesh.renderOrder = 3; enableInstanceColors(t293d05PipeSeatMesh)
    t293d05SeatEntries.forEach((t293d05Entry, t293d05Index) => {
      pipeDelta.subVectors(t293d05Entry.b, t293d05Entry.a)
      const t293d05Axis = pipeDelta.normalize()
      pipeDummy.position.copy(t293d05Entry.a).add(t293d05Entry.b).multiplyScalar(.5); pipeDummy.position.y -= t293d05Entry.radius * 1.22
      pipeDummy.quaternion.setFromUnitVectors(pipeAxis, t293d05Axis); pipeDummy.scale.set(t293d05Entry.radius * 1.55, Math.min(.45, t293d05Entry.radius * 2.2), t293d05Entry.radius * 1.55); pipeDummy.updateMatrix()
      t293d05PipeSeatMesh.setMatrixAt(t293d05Index, pipeDummy.matrix); t293d05PipeSeatMesh.setColorAt(t293d05Index, new THREE.Color(0x8b908d))
    })
    t293d05PipeSeatMesh.instanceMatrix.needsUpdate = true; t293d05PipeSeatMesh.instanceColor.needsUpdate = true; t293d05PipeSeatMesh.computeBoundingSphere()
  }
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
      if (end === pipeEntries.length) mesh.computeBoundingSphere()
      const elapsed = nowMs() - sliceStart
      diagnostics.pipeBuildSlices++
      diagnostics.maxPipeBuildSliceMs = Math.max(diagnostics.maxPipeBuildSliceMs, elapsed)
      engine.markActive?.(100)
      if (end < pipeEntries.length) await nextFrame()
    }
    diagnostics.totalPipeBuildMs = nowMs() - totalStartedAt
    if (!pipeJointMesh) { widthUpdateReady = true; if (widthUpdateRequested) scheduleScreenWidthUpdate() }
  }
  const buildJointDummy = new THREE.Object3D()
  const updatePipeJointInstances = async mesh => {
    let end = 0
    while (end < pipeJointEntries.length) {
      const sliceStart = nowMs()
      do {
        const entry = pipeJointEntries[end]
        buildJointDummy.position.copy(entry.position); buildJointDummy.scale.setScalar(entry.radius * 1.015); buildJointDummy.updateMatrix()
        mesh.setMatrixAt(end, buildJointDummy.matrix); mesh.setColorAt(end, entry.color); end++
      } while (end < pipeJointEntries.length && nowMs() - sliceStart < PIPE_BUILD_SLICE_MS)
      mesh.count = end; mesh.instanceMatrix.needsUpdate = true
      if (mesh.instanceColor) mesh.instanceColor.needsUpdate = true
      engine.markActive?.(100)
      if (end < pipeJointEntries.length) await nextFrame()
    }
    mesh.frustumCulled = false; mesh.computeBoundingSphere(); pipeJointsReady = true; widthUpdateReady = true
    if (widthUpdateRequested) scheduleScreenWidthUpdate()
  }
  pending[0].push(() => { if (pipeMesh) underground.add(pipeMesh); if (pipeJointMesh) underground.add(pipeJointMesh); if (t293d05PipeSocketMesh) underground.add(t293d05PipeSocketMesh); if (t293d05PipeSeatMesh) underground.add(t293d05PipeSeatMesh); return pipeMesh })
  if (pipeMesh) pending[1].push(() => updatePipeInstances(pipeMesh))
  if (pipeWaterMesh) pending[1].push(() => {
    const dummy = new THREE.Object3D(), delta = new THREE.Vector3()
    waterFlowEntries.forEach((entry, index) => {
      delta.subVectors(entry.b, entry.a); const length = delta.length()
      dummy.position.copy(entry.a).lerp(entry.b, .5); dummy.quaternion.setFromUnitVectors(pipeAxis, delta.normalize())
      dummy.scale.set(entry.radius * .58, length, entry.radius * .58); dummy.updateMatrix()
      pipeWaterMesh.setMatrixAt(index, dummy.matrix); pipeWaterMesh.setColorAt(index, new THREE.Color(0xffffff))
    })
    pipeWaterMesh.instanceMatrix.needsUpdate = true; pipeWaterMesh.instanceColor.needsUpdate = true; pipeWaterMesh.computeBoundingSphere(); underground.add(pipeWaterMesh); return pipeWaterMesh
  })
  if (pipeJointMesh) pending[1].push(() => updatePipeJointInstances(pipeJointMesh))

  const depthAt = position => {
    let nearestDistance = Infinity, depth = pipeDepth('WS')
    for (const entry of pipeEntries) {
      const dx = entry.b.x - entry.a.x, dz = entry.b.z - entry.a.z
      const lengthSq = dx * dx + dz * dz
      const t = lengthSq ? clamp(((position.x - entry.a.x) * dx + (position.z - entry.a.z) * dz) / lengthSq, 0, 1) : 0
      const x = entry.a.x + dx * t, z = entry.a.z + dz * t
      const distance = (position.x - x) ** 2 + (position.z - z) ** 2
      if (distance < nearestDistance) {
        nearestDistance = distance
        depth = clamp(-THREE.MathUtils.lerp(entry.a.y, entry.b.y, t), .6, 8)
      }
    }
    return depth
  }
  const manholeHits = [], holeObjects = selectedHoles.map((manhole, index) => {
    const position = projection.point(coord(manhole))
    return { manhole, index, position, depth: depthAt(position) }
  })
  const holeRadius = clamp(sceneSpan * .0022, .16, .32), holeDummy = new THREE.Object3D()
  const t293d05ManholeSegments = t293d05LowGpu ? 8 : 14
  const holeGeometry = new THREE.CylinderGeometry(1, 1, 1, t293d05ManholeSegments, 1, true)
  const coverGeometry = new THREE.CylinderGeometry(1, 1, 1, t293d05ManholeSegments)
  const manholeMaterial = new THREE.MeshBasicMaterial({ color: 0x98a5aa, toneMapped: false, transparent: true, opacity: .32, side: THREE.DoubleSide, forceSinglePass: true })
  const updateManholeEmphasis = () => {
    if (!engine.camera) return
    const target = engine.controls?.target || center
    const near = engine.camera.position.distanceTo(target) < sceneSpan * MANHOLE_NEAR_DISTANCE_RATIO
    const opacity = near ? .45 : .2
    if (near !== nearManholes || Math.abs(manholeMaterial.opacity - opacity) > .01) {
      nearManholes = near; refreshShaftVisibility(nearManholes, highlightedManholeIndex)
      manholeMaterial.opacity = opacity; engine.markActive?.(100)
    }
  }
  const shaftMesh = new THREE.InstancedMesh(holeGeometry, manholeMaterial, holeObjects.length)
  const coverMesh = new THREE.InstancedMesh(coverGeometry, manholeMaterial, holeObjects.length)
  shaftMesh.name = 'network-manhole-shafts'; coverMesh.name = 'network-manhole-covers'
  enableInstanceColors(shaftMesh); enableInstanceColors(coverMesh)
  for (const mesh of [shaftMesh, coverMesh]) mesh.renderOrder = 5
  const waterMaterial = new THREE.MeshBasicMaterial({ color: 0x2ebfe0, transparent: true, opacity: .88, toneMapped: false, depthWrite: false })
  const waterMesh = new THREE.InstancedMesh(coverGeometry, waterMaterial, holeObjects.length); waterMesh.renderOrder = 6
  const barMesh = new THREE.InstancedMesh(coverGeometry, waterMaterial, holeObjects.length); barMesh.renderOrder = 6
  waterMesh.name = 'network-manhole-water'; barMesh.name = 'network-manhole-levels'
  enableInstanceColors(waterMesh); enableInstanceColors(barMesh)
  const t293d05NearDetails = new THREE.Group(); t293d05NearDetails.name = 'network-manhole-near-details'; t293d05NearDetails.visible = false
  const t293d05RimGeometry = new THREE.TorusGeometry(1, .09, 3, t293d05LowGpu ? 4 : 6)
  const t293d05RimMesh = new THREE.InstancedMesh(t293d05RimGeometry, manholeMaterial, holeObjects.length)
  t293d05RimMesh.name = 'network-manhole-rims'; t293d05RimMesh.renderOrder = 5; enableInstanceColors(t293d05RimMesh)
  const t293d05NeckGeometry = new THREE.CylinderGeometry(.72, 1, 1, t293d05LowGpu ? 6 : 8, 1, true)
  const t293d05NeckMesh = new THREE.InstancedMesh(t293d05NeckGeometry, manholeMaterial, holeObjects.length)
  t293d05NeckMesh.name = 'network-manhole-necks'; t293d05NeckMesh.renderOrder = 5; enableInstanceColors(t293d05NeckMesh)
  const t293d05SafetyRingMesh = new THREE.InstancedMesh(t293d05RimGeometry, manholeMaterial, holeObjects.length)
  t293d05SafetyRingMesh.name = 'network-manhole-safety-rings'; t293d05SafetyRingMesh.renderOrder = 6; enableInstanceColors(t293d05SafetyRingMesh)
  const t293d05NetCount = t293d05LowGpu ? 2 : 4
  const t293d05NetMesh = new THREE.InstancedMesh(new THREE.BoxGeometry(1, 1, 1), manholeMaterial, holeObjects.length * t293d05NetCount)
  t293d05NetMesh.name = 'network-manhole-safety-net'; t293d05NetMesh.renderOrder = 6; enableInstanceColors(t293d05NetMesh)
  const t293d05ChannelGeometry = new THREE.CylinderGeometry(1, 1, 1, t293d05LowGpu ? 5 : 7, 1, true, 0, Math.PI)
  const t293d05ChannelMesh = new THREE.InstancedMesh(t293d05ChannelGeometry, manholeMaterial, holeObjects.length)
  t293d05ChannelMesh.name = 'network-manhole-invert-channels'; t293d05ChannelMesh.renderOrder = 6; enableInstanceColors(t293d05ChannelMesh)
  const setCylinder = (mesh, index, position, y, radius, height) => {
    holeDummy.position.set(position.x, y, position.z); holeDummy.quaternion.identity()
    holeDummy.scale.set(radius, height, radius); holeDummy.updateMatrix(); mesh.setMatrixAt(index, holeDummy.matrix)
  }
  const ladderRungCount = t293d05LowGpu ? 4 : 6, ladderGeometry = new THREE.BoxGeometry(holeRadius * .72, .035, .035)
  const ladderMesh = new THREE.InstancedMesh(ladderGeometry, manholeMaterial, holeObjects.length * ladderRungCount)
  ladderMesh.name = 'network-manhole-ladder-rungs'; ladderMesh.renderOrder = 6; ladderMesh.visible = false
  enableInstanceColors(ladderMesh)
  holeObjects.forEach((hole, holeIndex) => { for (let rung = 0; rung < ladderRungCount; rung++) {
    holeDummy.position.set(hole.position.x, -.3 - rung * Math.max(.02, hole.depth - .65) / Math.max(1, ladderRungCount - 1), hole.position.z + holeRadius * .7)
    holeDummy.scale.set(1, 1, 1); holeDummy.updateMatrix(); ladderMesh.setMatrixAt(holeIndex * ladderRungCount + rung, holeDummy.matrix)
  } })
  ladderMesh.instanceMatrix.needsUpdate = true; ladderMesh.computeBoundingSphere()
  const t293d05LadderRailGeometry = new THREE.BoxGeometry(.035, 1, .035)
  const t293d05LadderRailMesh = new THREE.InstancedMesh(t293d05LadderRailGeometry, manholeMaterial, holeObjects.length * 2)
  t293d05LadderRailMesh.name = 'network-manhole-ladder-rails'; t293d05LadderRailMesh.renderOrder = 6; enableInstanceColors(t293d05LadderRailMesh)
  holeObjects.forEach((hole, holeIndex) => {
    for (let rail = 0; rail < 2; rail++) {
      holeDummy.position.set(hole.position.x + (rail ? 1 : -1) * holeRadius * .28, -hole.depth / 2, hole.position.z + holeRadius * .7)
      holeDummy.scale.set(1, hole.depth, 1); holeDummy.updateMatrix()
      t293d05LadderRailMesh.setMatrixAt(holeIndex * 2 + rail, holeDummy.matrix)
    }
  })
  t293d05LadderRailMesh.instanceMatrix.needsUpdate = true; t293d05LadderRailMesh.computeBoundingSphere()
  let highlightedManholeIndex = -1, nearManholes = false, shaftVisibilitySignature = ''
  const refreshShaftVisibility = (near, selectedIndex) => {
    const signature = (near ? 'near' : 'far') + ':' + selectedIndex
    if (signature === shaftVisibilitySignature) return
    shaftVisibilitySignature = signature
    holeObjects.forEach((hole, index) => {
      const visible = near
      setCylinder(shaftMesh, index, hole.position, visible ? -hole.depth / 2 : 0, holeRadius * .72, visible ? hole.depth : .001)
    })
    shaftMesh.visible = near; coverMesh.visible = true
    waterMesh.visible = near; barMesh.visible = near; junctions.visible = near; ladderMesh.visible = near; t293d05NearDetails.visible = near
    shaftMesh.instanceMatrix.needsUpdate = true; shaftMesh.computeBoundingSphere()
  }
  const highlightManhole = index => {
    if (index === highlightedManholeIndex) return
    if (highlightedManholeIndex >= 0) {
      const previous = holeObjects[highlightedManholeIndex]
      if (previous) setCylinder(coverMesh, highlightedManholeIndex, previous.position, .12, holeRadius * 1.12, .13)
    }
    highlightedManholeIndex = index
    if (index >= 0 && holeObjects[index]) {
      const selected = holeObjects[index]
      setCylinder(coverMesh, index, selected.position, .14, holeRadius * 1.42, .18)
    }
    coverMesh.instanceMatrix.needsUpdate = true; coverMesh.computeBoundingSphere()
    refreshShaftVisibility(nearManholes, highlightedManholeIndex)
  }
  holeObjects.forEach((hole, index) => {
    setCylinder(shaftMesh, index, hole.position, -hole.depth / 2, holeRadius * .72, hole.depth)
    setCylinder(coverMesh, index, hole.position, .12, holeRadius * 1.12, .13)
    setCylinder(waterMesh, index, hole.position, -hole.depth * .78, holeRadius * .6, .12)
    setCylinder(barMesh, index, hole.position, -.3, holeRadius * .24, .6)
    holeDummy.position.set(hole.position.x, .19, hole.position.z); holeDummy.rotation.set(Math.PI / 2, 0, 0); holeDummy.scale.set(holeRadius * 1.12, holeRadius * 1.12, holeRadius * 1.12); holeDummy.updateMatrix(); t293d05RimMesh.setMatrixAt(index, holeDummy.matrix)
    setCylinder(t293d05NeckMesh, index, hole.position, -.08, holeRadius * .78, .34)
    holeDummy.position.set(hole.position.x, -.62, hole.position.z); holeDummy.rotation.set(Math.PI / 2, 0, 0); holeDummy.scale.set(holeRadius * .55, holeRadius * .55, holeRadius * .55); holeDummy.updateMatrix(); t293d05SafetyRingMesh.setMatrixAt(index, holeDummy.matrix)
    for (let t293d05Strand = 0; t293d05Strand < t293d05NetCount; t293d05Strand++) {
      const t293d05AcrossX = t293d05Strand % 2 === 0, t293d05Offset = t293d05NetCount === 2 ? 0 : (t293d05Strand < 2 ? -.17 : .17) * holeRadius
      holeDummy.position.set(hole.position.x + (t293d05AcrossX ? 0 : t293d05Offset), -.62, hole.position.z + (t293d05AcrossX ? t293d05Offset : 0))
      holeDummy.rotation.set(0, 0, 0); holeDummy.scale.set(t293d05AcrossX ? holeRadius : .012, .012, t293d05AcrossX ? .012 : holeRadius); holeDummy.updateMatrix(); t293d05NetMesh.setMatrixAt(index * t293d05NetCount + t293d05Strand, holeDummy.matrix)
    }
    const t293d05StormChannel = pipeKind(hole.manhole.kind) === 'storm'
    holeDummy.position.set(hole.position.x, -hole.depth + holeRadius * .35, hole.position.z); holeDummy.rotation.set(Math.PI / 2, 0, 0); holeDummy.scale.set(holeRadius * (t293d05StormChannel ? .58 : .38), holeRadius * 1.65, holeRadius * .42); holeDummy.updateMatrix(); t293d05ChannelMesh.setMatrixAt(index, holeDummy.matrix); holeDummy.rotation.set(0, 0, 0)
    manholeHits.push({ index, manhole: hole.manhole, position: hole.position })
  })
  for (const mesh of [shaftMesh, coverMesh, waterMesh, barMesh, t293d05RimMesh, t293d05NeckMesh, t293d05SafetyRingMesh, t293d05ChannelMesh, t293d05NetMesh]) { mesh.instanceMatrix.needsUpdate = true; mesh.computeBoundingSphere() }
  const junctionGeometry = new THREE.TorusGeometry(1, .12, t293d05LowGpu ? 3 : 4, t293d05LowGpu ? 6 : 8)
  const junctions = new THREE.InstancedMesh(junctionGeometry, manholeMaterial, holeObjects.length); junctions.renderOrder = 5
  junctions.name = 'network-manhole-junctions'; enableInstanceColors(junctions); junctions.visible = false
  const t293d05SleeveAxis = new THREE.Vector3(0, 0, 1), t293d05SleeveDelta = new THREE.Vector3(), t293d05SleevePoint = new THREE.Vector3(), t293d05SleeveEntries = []
  holeObjects.forEach((hole, index) => {
    let t293d05Nearest = null, t293d05NearestDistance = Infinity
    for (const t293d05Entry of pipeEntries) {
      const t293d05Dx = t293d05Entry.b.x - t293d05Entry.a.x, t293d05Dz = t293d05Entry.b.z - t293d05Entry.a.z
      const t293d05LengthSq = t293d05Dx * t293d05Dx + t293d05Dz * t293d05Dz
      const t293d05T = t293d05LengthSq ? clamp(((hole.position.x - t293d05Entry.a.x) * t293d05Dx + (hole.position.z - t293d05Entry.a.z) * t293d05Dz) / t293d05LengthSq, 0, 1) : 0
      t293d05SleevePoint.copy(t293d05Entry.a).lerp(t293d05Entry.b, t293d05T)
      const t293d05Distance = (t293d05SleevePoint.x - hole.position.x) ** 2 + (t293d05SleevePoint.z - hole.position.z) ** 2
      if (t293d05Distance < t293d05NearestDistance) { t293d05NearestDistance = t293d05Distance; t293d05Nearest = { entry: t293d05Entry, point: t293d05SleevePoint.clone() } }
    }
    const t293d05Entry = t293d05Nearest?.entry
    const t293d05Direction = t293d05Entry ? t293d05SleeveDelta.subVectors(t293d05Entry.b, t293d05Entry.a).normalize() : t293d05SleeveAxis
    const t293d05SleevePosition = new THREE.Vector3(hole.position.x + t293d05Direction.x * holeRadius * .72, t293d05Nearest?.point.y ?? -hole.depth, hole.position.z + t293d05Direction.z * holeRadius * .72)
    t293d05SleeveEntries.push({ entry: t293d05Entry, position: t293d05SleevePosition, direction: t293d05Direction.clone() })
    holeDummy.position.copy(t293d05SleevePosition); holeDummy.quaternion.setFromUnitVectors(t293d05SleeveAxis, t293d05Direction); holeDummy.scale.set(t293d05Entry?.radius || holeRadius * .34, t293d05Entry?.radius || holeRadius * .34, t293d05Entry?.radius || holeRadius * .34); holeDummy.updateMatrix(); junctions.setMatrixAt(index, holeDummy.matrix)
  })
  junctions.instanceMatrix.needsUpdate = true; junctions.computeBoundingSphere()
  const t293d05RefreshFittings = () => {
    if (t293d05PipeSocketMesh) {
      t293d05SocketEntries.forEach((entry, index) => {
        pipeDelta.subVectors(entry.b, entry.a); const t293d05Length = pipeDelta.length(); pipeDelta.normalize()
        pipeDummy.position.copy(entry.a).addScaledVector(pipeDelta, Math.min(t293d05Length * .16, entry.radius * 2)); pipeDummy.quaternion.setFromUnitVectors(pipeAxis, pipeDelta)
        pipeDummy.scale.set(entry.radius * 1.28, Math.max(.025, entry.radius * .28), entry.radius * 1.28); pipeDummy.updateMatrix(); t293d05PipeSocketMesh.setMatrixAt(index, pipeDummy.matrix)
      })
      t293d05PipeSocketMesh.instanceMatrix.needsUpdate = true; t293d05PipeSocketMesh.frustumCulled = false
    }
    if (t293d05PipeSeatMesh) {
      t293d05SeatEntries.forEach((entry, index) => {
        pipeDelta.subVectors(entry.b, entry.a).normalize(); pipeDummy.position.copy(entry.a).lerp(entry.b, .5); pipeDummy.position.y -= entry.radius * 1.22
        pipeDummy.quaternion.setFromUnitVectors(pipeAxis, pipeDelta); pipeDummy.scale.set(entry.radius * 1.55, Math.min(.45, entry.radius * 2.2), entry.radius * 1.55); pipeDummy.updateMatrix(); t293d05PipeSeatMesh.setMatrixAt(index, pipeDummy.matrix)
      })
      t293d05PipeSeatMesh.instanceMatrix.needsUpdate = true; t293d05PipeSeatMesh.frustumCulled = false
    }
    t293d05SleeveEntries.forEach((item, index) => {
      const t293d05Radius = item.entry?.radius || holeRadius * .34
      holeDummy.position.copy(item.position); holeDummy.quaternion.setFromUnitVectors(t293d05SleeveAxis, item.direction); holeDummy.scale.setScalar(t293d05Radius); holeDummy.updateMatrix(); junctions.setMatrixAt(index, holeDummy.matrix)
    })
    junctions.instanceMatrix.needsUpdate = true; junctions.frustumCulled = false
  }
  t293d05NearDetails.add(t293d05NeckMesh, t293d05SafetyRingMesh, t293d05ChannelMesh, t293d05LadderRailMesh, t293d05NetMesh)
  refreshShaftVisibility(false, -1)
  pending[1].push(() => { underground.add(shaftMesh, coverMesh, waterMesh, barMesh, junctions, ladderMesh, t293d05RimMesh, t293d05NearDetails); return shaftMesh })
  const traceRows = Array.isArray(trace) ? trace : trace?.coordinates ? [trace] : trace?.lines || [], traceObjects = []
  const traceMat = new THREE.LineBasicMaterial({ color: 0xffe66d, transparent: true, opacity: .98, depthWrite: false })
  for (const row of traceRows) { const raw = lineRow(row), coords = raw.coords.map(c => { const p = projection.point(coord(c)); p.y = -pipeDepth(raw.kind || 'WS') - .03; return p }); if (coords.length > 1) { const line = new THREE.Line(new THREE.BufferGeometry().setFromPoints(coords), traceMat); line.renderOrder = 7; traceObjects.push(line) } }
  const allEntries = pipeEntries
  const longestSegments = new Map()
  for (const entry of allEntries) {
    const length = entry.a.distanceTo(entry.b)
    if (length <= entry.radius * 2.5) continue
    const current = longestSegments.get(entry.pipe)
    if (!current || length > current.length) longestSegments.set(entry.pipe, { entry, length })
  }
  let arrowCandidates = [...longestSegments.values()].map(item => item.entry)
  if (!arrowCandidates.length && allEntries.length) {
    const longest = allEntries.reduce((best, entry) => !best || entry.a.distanceToSquared(entry.b) > best.a.distanceToSquared(best.b) ? entry : best, null)
    if (longest) arrowCandidates = [longest]
  }
  arrowCandidates = spatialOrder(arrowCandidates, entry => [(entry.a.x + entry.b.x) / 2, (entry.a.z + entry.b.z) / 2], entry => diameterOf(entry.pipe) + entry.a.distanceTo(entry.b) * .05, 10)
  const arrowEntries = arrowCandidates.slice(0, MAX_FLOW_ARROWS)
  const arrows = new THREE.InstancedMesh(new THREE.ConeGeometry(1, 1, 3), pipeMaterial, arrowEntries.length); arrows.renderOrder = 6
  arrows.name = 'static-flow-directions'; arrows.frustumCulled = false
  const arrowDummy = new THREE.Object3D(), arrowDelta = new THREE.Vector3(), arrowColor = new THREE.Color(0x8fefff)
  const updateArrows = () => {
    arrowEntries.forEach((entry, index) => {
      const length = arrowDelta.subVectors(entry.b, entry.a).length()
      arrowDummy.position.copy(entry.a).lerp(entry.b, .62); arrowDummy.position.y += entry.radius * 1.15
      arrowDummy.quaternion.setFromUnitVectors(pipeAxis, arrowDelta.normalize()); arrowDummy.scale.set(entry.radius * 1.65, Math.min(length * .28, Math.max(entry.radius * 6, .2)), entry.radius * 1.1)
      arrowDummy.updateMatrix(); arrows.setMatrixAt(index, arrowDummy.matrix); arrows.setColorAt(index, arrowColor)
    })
    arrows.instanceMatrix.needsUpdate = true
    if (arrowEntries.length) arrows.instanceColor.needsUpdate = true
  }
  updateArrows()
  if (arrowEntries.length) arrows.computeBoundingSphere()
  const alerts = [...(Array.isArray(crossConnects) ? crossConnects : crossConnects?.items || []), ...(Array.isArray(sensors) ? sensors : sensors?.items || [])]
  const alertPoints = alerts.slice(0, 80).map(item => {
    const coordinate = coord([item.lng ?? item.longitude, item.lat ?? item.latitude])
    return coordinate ? projection.point(coordinate).setY(-pipeDepth(item.kind || 'WS') + .7) : null
  }).filter(Boolean)
  const alertGeometry = new THREE.ConeGeometry(.5, 1.1, 7)
  const alertMaterial = new THREE.MeshBasicMaterial({ color: 0xff7a45, transparent: true, opacity: .95, depthWrite: false })
  const alertMesh = new THREE.InstancedMesh(alertGeometry, alertMaterial, alertPoints.length); alertMesh.renderOrder = 7
  alertMesh.name = 'network-alert-markers'
  enableInstanceColors(alertMesh)
  alertPoints.forEach((position, index) => { const dummy = new THREE.Object3D(); dummy.position.copy(position); dummy.updateMatrix(); alertMesh.setMatrixAt(index, dummy.matrix) })
  alertMesh.instanceMatrix.needsUpdate = true; alertMesh.computeBoundingSphere()
  pending[1].push(() => { underground.add(alertMesh); return alertMesh })
  const riskPoints = colorMode === 'kind' ? selectedPipes.filter(pipe => pipeRisk(pipe) >= .85 || pipeFullness(pipe) >= .8).slice(0, 80).map(pipe => {
    const point = pipe.coords[Math.floor((pipe.coords.length - 1) / 2)]
    return projection.point(point).setY(-pipeDepth(pipe.kind) + .7)
  }) : []
  const riskMaterial = alertMaterial.clone(); riskMaterial.color.setHex(0xff4d4f)
  const riskMarkers = new THREE.InstancedMesh(alertGeometry, riskMaterial, riskPoints.length); riskMarkers.name = 'network-risk-markers'; riskMarkers.renderOrder = 7
  enableInstanceColors(riskMarkers)
  riskPoints.forEach((position, index) => { const dummy = new THREE.Object3D(); dummy.position.copy(position); dummy.scale.setScalar(.72); dummy.updateMatrix(); riskMarkers.setMatrixAt(index, dummy.matrix) })
  riskMarkers.instanceMatrix.needsUpdate = true; riskMarkers.computeBoundingSphere()
  const surgeEntries = holeObjects.filter((_, index) => index % 8 === 0).slice(0, 8)
  const surgeMesh = new THREE.InstancedMesh(alertGeometry, alertMaterial, surgeEntries.length)
  surgeMesh.name = 'network-surge-markers'; surgeMesh.renderOrder = 7; surgeMesh.visible = false
  enableInstanceColors(surgeMesh)
  surgeEntries.forEach((hole, index) => { const dummy = new THREE.Object3D(); dummy.position.set(hole.position.x, .15, hole.position.z); dummy.scale.setScalar(.01); dummy.updateMatrix(); surgeMesh.setMatrixAt(index, dummy.matrix) })
  surgeMesh.instanceMatrix.needsUpdate = true; surgeMesh.computeBoundingSphere()
  pending[1].push(() => { underground.add(alertMesh, riskMarkers, surgeMesh); return alertMesh })
  pending[2].push(...traceObjects.map(item => () => underground.add(item)), () => underground.add(arrows))
  const escapeHtml = value => String(value ?? '').replace(/[&<>"']/g, char => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[char])
  const labelCandidates = spatialOrder(holeObjects, item => coord(item.manhole), () => 0, 10)
  const labelAnchors = new Map(labelCandidates.map(item => [item, item.position.clone().setY(.55)])), labelProjected = new THREE.Vector3()
  let labelsReady = false, labelUpdateTimer = null, lastLabelUpdateAt = 0, lastLabelSignature = null, labelVisibleCount = 0, labelVisiblePlacements = [], labelShortfallReason = null
  const updateLabels = () => {
    if (!labelsReady || !engine.camera) return labelVisibleCount
    engine.camera.updateMatrixWorld(true)
    const width = Math.max(1, engine.renderer?.domElement?.clientWidth || engine.host?.clientWidth || 1280)
    const height = Math.max(1, engine.renderer?.domElement?.clientHeight || engine.host?.clientHeight || 720)
    const placed = [], labels = []
    for (const item of labelCandidates) {
      if (labels.length >= MAX_MANHOLE_LABELS) break
      const code = String(item.manhole.code || item.manhole.id || '检查井')
      const anchor = labelAnchors.get(item), projected = labelProjected.copy(anchor).project(engine.camera)
      if (projected.z < -1 || projected.z > 1 || Math.abs(projected.x) > 1.05 || Math.abs(projected.y) > 1.05) continue
      const x = (projected.x + 1) * .5 * width, y = (1 - projected.y) * .5 * height
      const textWidth = Array.from(code).reduce((sum, char) => sum + (char.charCodeAt(0) > 255 ? 12 : 7), 0)
      const rectWidth = Math.max(62, textWidth + 18), rectHeight = 24, maxDx = Math.max(0, rectWidth / 2 - 10), out = x < width / 2 ? -1 : 1
      const dxs = [0, out * .5 * maxDx, -out * .5 * maxDx, out * maxDx, -out * maxDx]
      let bestRect = null
      for (let level = 0; level < 4 && !bestRect; level++) {
        const stem = 10 + level * (rectHeight + 4), top = y - stem - rectHeight
        if (top < 2) break
        for (const dx of dxs) {
          const rect = { x: x - rectWidth / 2 + dx, y: top, w: rectWidth, h: rectHeight }
          if (rect.x < 2 || rect.x + rect.w > width - 2) continue
          if (placed.some(other => rect.x < other.x + other.w + LABEL_COLLISION_GAP_PIXELS && rect.x + rect.w + LABEL_COLLISION_GAP_PIXELS > other.x && rect.y < other.y + other.h + LABEL_COLLISION_GAP_PIXELS && rect.y + rect.h + LABEL_COLLISION_GAP_PIXELS > other.y)) continue
          bestRect = rect; break
        }
      }
      if (!bestRect) continue
      placed.push(bestRect)
      labels.push({ id: 'net-manhole-' + item.index, html: '<b>' + escapeHtml(code) + '</b>', anchor, priority: 2 })
    }
    labelVisibleCount = labels.length
    labelVisiblePlacements = placed.map(rect => ({ ...rect }))
    labelShortfallReason = labelVisibleCount >= MAX_MANHOLE_LABELS ? null : holeObjects.length < MAX_MANHOLE_LABELS
      ? `only ${holeObjects.length} manholes are available inside the selected pipe footprint`
      : `${labelVisibleCount} of ${holeObjects.length} labels fit the current viewport without overlap`
    const signature = labels.map(label => label.id).join('|')
    if (signature !== lastLabelSignature) {
      lastLabelSignature = signature
      measurePhase('set-labels', () => engine.setLabels?.(labels))
    }
    return labelVisibleCount
  }
  const refreshLabels = () => { lastLabelUpdateAt = nowMs(); return updateLabels() }
  const scheduleLabelUpdate = () => {
    if (!labelsReady) return
    const remaining = LABEL_UPDATE_INTERVAL_MS - (nowMs() - lastLabelUpdateAt)
    if (remaining <= 0) { refreshLabels(); return }
    if (labelUpdateTimer == null) labelUpdateTimer = setTimeout(() => { labelUpdateTimer = null; refreshLabels() }, remaining)
  }
  const onCameraChange = () => { updateManholeEmphasis(); scheduleScreenWidthUpdate(); scheduleLabelUpdate() }
  engine.controls?.addEventListener?.('change', onCameraChange)
  const mountLabels = () => { labelsReady = true; updateManholeEmphasis(); return refreshLabels() }
  pending[2].push(() => mountLabels())
  const readStorm = () => stormRef?.current || storm
  const weather = measurePhase('weather-create', () => WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [groundWidth, groundDepth], count: t293d05LowGpu ? 96 : 320 }) || null)
  if (weather?.group) {
    weather.group.position.set(center.x, 0, center.z)
    weather.group.traverse(object => { object.userData.noClip = true })
    root.add(weather.group)
  }
  const puddle = new THREE.Mesh(new THREE.PlaneGeometry(groundWidth, groundDepth), new THREE.MeshBasicMaterial({ color: 0x7bb8cf, transparent: true, opacity: 0, depthWrite: false })); puddle.rotation.x = -Math.PI / 2; puddle.position.set(center.x, .045, center.z); puddle.userData.noClip = true; puddle.renderOrder = 2; shell.add(puddle)
  const surgeDummy = new THREE.Object3D()
  const updateSurgeIndicators = (time, active) => {
    surgeMesh.visible = active
    if (!active) return
    const pulse = .72 + .22 * (0.5 + 0.5 * Math.sin(time * 4))
    surgeEntries.forEach((hole, index) => {
      surgeDummy.position.set(hole.position.x, .15 + pulse * .42, hole.position.z); surgeDummy.scale.set(.72 + pulse * .24, .72 + pulse, .72 + pulse * .24)
      surgeDummy.updateMatrix(); surgeMesh.setMatrixAt(index, surgeDummy.matrix)
    })
    surgeMesh.instanceMatrix.needsUpdate = true
  }
  const screenRadiusAt = (pipe, a, b = a, cameraState) => {
    const cameraFrame = cameraState || { view: engine.camera.matrixWorldInverse, fov: engine.camera.fov, height: Math.max(1, engine.host.clientHeight) }
    const worldPerPixel = 2 * Math.tan(THREE.MathUtils.degToRad(cameraFrame.fov / 2)) / cameraFrame.height
    const depthA = -cameraPoint.copy(a).applyMatrix4(cameraFrame.view).z
    const depthB = -cameraPoint.copy(b).applyMatrix4(cameraFrame.view).z
    const t293d05ScreenRadius = Math.max(engine.camera.near, depthA, depthB) * worldPerPixel * PIPE_RADIUS_PIXELS[tierOf(pipe)]
    return Math.max(t293d05ScreenRadius, radiusOf(pipe))
  }
  const yieldWidthSlice = () => new Promise(resolve => setTimeout(resolve, 0))
  const widthUpdateDummy = new THREE.Object3D(), widthCameraView = new THREE.Matrix4()
  const updatePipeJoints = async cameraState => {
    if (!pipeJointsReady || !pipeJointMesh) return false
    let changed = false, index = 0
    while (index < pipeJointEntries.length) {
      if (sceneDisposed) return changed
      const sliceStart = nowMs(); let dirty = false
      do {
        const entry = pipeJointEntries[index], radius = screenRadiusAt(entry.pipe, entry.position, entry.position, cameraState)
        if (Math.abs(radius - entry.radius) >= Math.max(.001, entry.radius * .02)) {
          entry.radius = radius; widthUpdateDummy.position.copy(entry.position); widthUpdateDummy.scale.setScalar(radius * 1.015); widthUpdateDummy.updateMatrix()
          pipeJointMesh.setMatrixAt(index, widthUpdateDummy.matrix); dirty = true; changed = true
        }
        index++
      } while (index < pipeJointEntries.length && nowMs() - sliceStart < PIPE_BUILD_SLICE_MS)
      if (dirty) pipeJointMesh.instanceMatrix.needsUpdate = true
      if (index < pipeJointEntries.length) await yieldWidthSlice()
    }
    return changed
  }
  const updateScreenWidths = async () => {
    if (sceneDisposed) return
    if (widthUpdateRunning || !widthUpdateReady || !engine.camera || !engine.host) { widthUpdateRequested = true; return }
    widthUpdateRunning = true; widthUpdateRequested = false; lastWidthUpdateAt = nowMs()
    const cameraState = { view: widthCameraView.copy(engine.camera.matrixWorldInverse), fov: engine.camera.fov, height: Math.max(1, engine.host.clientHeight) }
    let changed = false
    try {
      engine.camera.updateMatrixWorld(true); cameraState.view.copy(engine.camera.matrixWorldInverse)
      for (const mesh of pipeMeshes) {
        let index = 0
        while (index < mesh.count) {
          if (sceneDisposed) return
          const sliceStart = nowMs(); let dirty = false
          do {
            const entry = mesh.userData.pipeEntries[index], radius = screenRadiusAt(entry.pipe, entry.a, entry.b, cameraState)
            if (Math.abs(radius - entry.radius) >= Math.max(.001, entry.radius * .02)) { writePipe(mesh, index, entry, radius); dirty = true; changed = true }
            index++
          } while (index < mesh.count && nowMs() - sliceStart < PIPE_BUILD_SLICE_MS)
          if (dirty) mesh.instanceMatrix.needsUpdate = true
          if (index < mesh.count) await yieldWidthSlice()
        }
      }
      if (await updatePipeJoints(cameraState)) changed = true
      if (changed) { t293d05RefreshFittings(); updateArrows(); engine.markActive?.(100) }
    } finally {
      widthUpdateRunning = false
      if (widthUpdateRequested) scheduleScreenWidthUpdate()
    }
  }
  const scheduleScreenWidthUpdate = () => {
    if (sceneDisposed) return
    widthUpdateRequested = true
    if (!widthUpdateReady || widthUpdateRunning || widthUpdateTimer != null) return
    const delay = Math.max(0, CAMERA_WIDTH_UPDATE_INTERVAL_MS - (nowMs() - lastWidthUpdateAt))
    widthUpdateTimer = setTimeout(() => { widthUpdateTimer = null; void updateScreenWidths() }, delay)
  }
  let lastHydraulicState = '', weatherSettlingUntil = 0, lastRain = 0
  const hydraulicFlowDummy = new THREE.Object3D(), hydraulicFlowDelta = new THREE.Vector3()
  engine?.setTick?.((t, dt) => {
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
      if (pipeWaterMesh) {
        pipeWaterMesh.material.color.setHex(color)
        waterFlowEntries.forEach((entry, index) => {
          hydraulicFlowDelta.subVectors(entry.b, entry.a); const length = hydraulicFlowDelta.length()
          hydraulicFlowDummy.position.copy(entry.a).lerp(entry.b, .5); hydraulicFlowDummy.quaternion.setFromUnitVectors(pipeAxis, hydraulicFlowDelta.normalize())
          const radius = entry.radius * (.2 + .72 * fill)
          hydraulicFlowDummy.scale.set(radius, length, radius); hydraulicFlowDummy.updateMatrix(); pipeWaterMesh.setMatrixAt(index, hydraulicFlowDummy.matrix)
        })
        pipeWaterMesh.instanceMatrix.needsUpdate = true
      }
    }
    puddle.material.opacity = rain * .24; puddle.visible = rain > .01
    if (rain !== lastRain) { lastRain = rain; weatherSettlingUntil = t + 1.8 }
    if (weather) weather.update?.(t, dt, rain)
    updateSurgeIndicators(t, surge > .65)
    return Boolean(currentStorm.state?.playing || currentStorm.playing || rain > .01 || surge > .82 || t < weatherSettlingUntil)
  }, { continuous: false })
  const themeState = { background: engine.scene?.background?.clone?.() || null, sunIntensity: engine.sun?.intensity ?? null, sunColor: engine.sun?.color?.clone?.() || null }
  const applyTheme = value => {
    const night = /night|dark/i.test(String(value || 'day'))
    if (engine.scene?.background?.isColor) engine.scene.background.setHex(night ? 0x091522 : 0xc5dce7)
    if (engine.sun) { engine.sun.intensity = night ? .48 : 1.55; engine.sun.color.setHex(night ? 0x91b9df : 0xfff2d8) }
    engine.markActive?.(100)
  }
  const readTheme = () => { try { return globalThis.localStorage?.getItem('sw:twin3d-theme') || 'day' } catch { return 'day' } }
  const onThemeChange = event => applyTheme(event?.newValue ?? event?.detail ?? readTheme())
  applyTheme(readTheme())
  globalThis.addEventListener?.('storage', onThemeChange)
  globalThis.addEventListener?.('sw:twin3d-theme', onThemeChange)
  const raycaster = new THREE.Raycaster(); raycaster.params.Line.threshold = .8
  const onClick = event => {
    const rect = engine.renderer?.domElement?.getBoundingClientRect?.() || event.currentTarget?.getBoundingClientRect?.(); if (!rect || !engine.camera) return
    raycaster.setFromCamera(new THREE.Vector2((event.clientX - rect.left) / rect.width * 2 - 1, -(event.clientY - rect.top) / rect.height * 2 + 1), engine.camera)
    const pipeHit = raycaster.intersectObjects([...new Set(hitTargets.map(x => x.mesh))], false)[0]
    if (pipeHit?.instanceId != null) { const hit = hitTargets.find(x => x.mesh === pipeHit.object && x.index === pipeHit.instanceId); highlightManhole(-1); if (hit) onPickPipe?.(hit.pipe); return }
    const holeHit = raycaster.intersectObjects([shaftMesh, coverMesh], false)[0]
    if (holeHit?.instanceId != null) { highlightManhole(holeHit.instanceId); onPickManhole?.(holeObjects[holeHit.instanceId]?.manhole) }
  }
  const canvas = engine.renderer?.domElement; canvas?.addEventListener('click', onClick)
  let currentClipY = DEFAULT_CLIP_Y
  const updateClip = y => measurePhase('update-clip', () => { currentClipY = y; engine.setClipY?.(y) })
  updateClip(currentClipY)
  let currentShellAlpha = shellAlpha
  const setShellAlpha = alpha => measurePhase('set-shell-alpha', () => {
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
  })
  setShellAlpha(shellAlpha)
  const tasks = pending.flatMap((batch, priority) => batch.map((build, index) => ({
    name: ['地表与管网', '管段与检查井', '追踪与水力效果'][priority] + ' ' + (index + 1),
    priority: priority + 1,
    build: async () => {
      const taskStartedAt = nowMs()
      const pendingResult = build()
      const syncMs = nowMs() - taskStartedAt
      const result = await pendingResult
      measurePhase('clip-loaded-batch', () => engine.setClipY?.(currentClipY))
      setShellAlpha(currentShellAlpha); engine.markActive?.(100)
      diagnostics.progressiveTasks.push({ name: ['地表与管网', '管段与检查井', '追踪与水力效果'][priority] + ' ' + (index + 1), syncMs, elapsedMs: nowMs() - taskStartedAt })
      return result ?? null
    },
  })))
  diagnostics.synchronousSetupMs = nowMs() - setupStartedAt
  let longTaskObserver = null
  if (debugEnabled && globalThis.PerformanceObserver && globalThis.PerformanceObserver.supportedEntryTypes?.includes('longtask')) {
    try {
      longTaskObserver = new globalThis.PerformanceObserver(list => {
        for (const entry of list.getEntries()) {
          diagnostics.longTasks.push({
            startTime: entry.startTime, durationMs: entry.duration, name: entry.name,
            attribution: Array.from(entry.attribution || []).map(item => ({ containerType: item.containerType, containerName: item.containerName, containerId: item.containerId, name: item.name })),
          })
          if (diagnostics.longTasks.length > 40) diagnostics.longTasks.shift()
        }
      })
      longTaskObserver.observe({ entryTypes: ['longtask'] })
    } catch { longTaskObserver = null }
  }
  let programAuditFrame = null
  let cancelProgramAuditFrame = null
  const loadOptions = {
    batchMs: 10,
    onProgress: info => { onLoadProgress?.(Math.min(99, Math.round((info?.pct ?? 0) * 100))); engine?.markActive?.(100) },
    onDone: async () => {
      const startedAt = nowMs(), renderer = engine.renderer, renderScene = engine.scene || scene, batches = [], variants = new Map()
      let warmupBaselinePrograms = [], warmed = 0
      const collectBatches = () => root.traverse(object => {
        if (!object.geometry || !object.material) return
        if (object.isInstancedMesh && object.count === 0) return
        const materials = Array.isArray(object.material) ? object.material : [object.material]
        for (const material of materials) {
          if (!material) continue
          let changed = false
          if (material.fog) { material.fog = false; changed = true }
          if (material.side !== THREE.DoubleSide) { material.side = THREE.DoubleSide; changed = true }
          if (material.transparent && !material.forceSinglePass) { material.forceSinglePass = true; changed = true }
          if (material.toneMapped) { material.toneMapped = false; changed = true }
          if (changed) material.needsUpdate = true
          const key = programVariantKey(object, material, renderScene, renderer)
          if (!variants.has(key)) {
            const variant = { object, material, key, objectName: object.name || object.type, materialType: material.type }
            variants.set(key, variant)
            batches.push(variant)
          }
        }
      })
      try {
        warmupBaselinePrograms = rendererProgramList(renderer)
        collectBatches()
        diagnostics.programVariants = [...variants.keys()]
        if (variants.size > MAX_PROGRAM_VARIANTS) diagnostics.programWarmupErrors.push('program variant budget exceeded: ' + variants.size + ' > ' + MAX_PROGRAM_VARIANTS)
        if (!renderer?.render) throw new Error('renderer.render is required to warm programs through the visible scene')
        for (let index = 0; index < Math.min(batches.length, MAX_PROGRAM_VARIANTS); index++) {
          if (sceneDisposed) break
          const { object, material, key, objectName } = batches[index]
          const warmupStartedAt = nowMs(), programBaseline = rendererProgramList(renderer), visibility = []
          let originalMaterial = object.material, originalFrustumCulled = object.frustumCulled, rendererState = null, renderDurationMs = 0
          try {
            if (!engine.camera || !engine.scene) throw new Error('engine.scene and engine.camera are required to render the visible scene program')
            if (typeof renderer.getRenderTarget !== 'function' || renderer.getRenderTarget() !== null) throw new Error('program warmup requires the default render target (null)')
            renderScene.traverse(item => visibility.push([item, item.visible]))
            const visiblePath = new Set()
            for (let item = object; item; item = item.parent) {
              visiblePath.add(item)
              if (item === renderScene) break
            }
            renderScene.traverse(item => {
              if (item.isMesh || item.isLine || item.isPoints || item.isSprite) item.visible = visiblePath.has(item)
            })
            for (const item of visiblePath) item.visible = true
            object.frustumCulled = false
            if (Array.isArray(originalMaterial)) object.material = material
            const scissor = new THREE.Vector4(), viewport = new THREE.Vector4()
            rendererState = {
              scissorTest: renderer.getScissorTest?.(),
              scissor: renderer.getScissor?.(scissor)?.clone?.() || scissor.clone(),
              viewport: renderer.getViewport?.(viewport)?.clone?.() || viewport.clone(),
              toneMapping: renderer.toneMapping, outputColorSpace: renderer.outputColorSpace,
            }
            renderer.setScissorTest?.(true)
            renderer.setScissor?.(0, 0, 1, 1)
            renderer.setViewport?.(0, 0, 1, 1)
            const renderStartedAt = nowMs()
            renderer.render(engine.scene, engine.camera)
            renderDurationMs = nowMs() - renderStartedAt
            if (renderer.toneMapping !== rendererState.toneMapping || renderer.outputColorSpace !== rendererState.outputColorSpace) throw new Error('program warmup changed tone mapping or output color space')
            const addedPrograms = programSetDifference(programBaseline, rendererProgramEntries(renderer)), linkedPrograms = []
            for (const entry of addedPrograms) {
              const linkStartedAt = nowMs()
              try {
                const linkCheck = forceProgramLink(entry)
                linkedPrograms.push({ cacheKey: entry.cacheKey, name: entry.name, linkCheck, linkDurationMs: nowMs() - linkStartedAt })
              } catch (error) {
                const message = String(error?.message || error)
                diagnostics.programWarmupErrors.push(message)
                linkedPrograms.push({ cacheKey: entry.cacheKey, name: entry.name, error: message, linkDurationMs: nowMs() - linkStartedAt })
              }
            }
            if (addedPrograms.length > 1) diagnostics.programWarmupErrors.push('one warmup render added ' + addedPrograms.length + ' programs for variant ' + key)
            diagnostics.programWarmupPerProgramMs.push({ batch: index + 1, objectName, variant: key, durationMs: nowMs() - warmupStartedAt, renderDurationMs, newProgramCount: addedPrograms.length, cacheHit: addedPrograms.length === 0, programs: linkedPrograms })
            diagnostics.programWarmupForcedLink = true
            warmed++
          } catch (error) {
            const message = String(error?.message || error)
            diagnostics.programWarmupErrors.push(message)
            diagnostics.programWarmupPerProgramMs.push({ batch: index + 1, objectName, variant: key, durationMs: nowMs() - warmupStartedAt, renderDurationMs, newProgramCount: programSetDifference(programBaseline, rendererProgramEntries(renderer)).length, cacheHit: false, programs: [], error: message })
          } finally {
            if (Array.isArray(originalMaterial)) object.material = originalMaterial
            object.frustumCulled = originalFrustumCulled
            for (const [item, visible] of visibility) item.visible = visible
            if (rendererState) {
              try {
                const { x: sx, y: sy, z: sw, w: sh } = rendererState.scissor
                const { x: vx, y: vy, z: vw, w: vh } = rendererState.viewport
                renderer.setScissor?.(sx, sy, sw, sh)
                renderer.setViewport?.(vx, vy, vw, vh)
                renderer.setScissorTest?.(rendererState.scissorTest)
              } catch (error) { diagnostics.programWarmupErrors.push(String(error?.message || error)) }
            }
          }
          if (index + 1 < Math.min(batches.length, MAX_PROGRAM_VARIANTS)) await new Promise(resolve => {
            if (typeof globalThis.requestAnimationFrame === 'function') globalThis.requestAnimationFrame(resolve)
            else setTimeout(resolve, 0)
          })
        }
      } catch (error) { diagnostics.programWarmupErrors.push(String(error?.message || error)) }
      finally {
        if (!sceneDisposed) {
          root.visible = true
          try { engine.resume?.(PREWARM_PAUSE_REASON) } catch (error) { diagnostics.programWarmupErrors.push(String(error?.message || error)) }
          try { engine.markActive?.(100) } catch (error) { diagnostics.programWarmupErrors.push(String(error?.message || error)) }
          try { onLoadProgress?.(100) } catch (error) { diagnostics.programWarmupErrors.push(String(error?.message || error)) }
        }
        diagnostics.programWarmupCount = warmed
        try { diagnostics.programWarmupNewProgramCount = programSetDifference(warmupBaselinePrograms, rendererProgramList(renderer)).length }
        catch (error) { diagnostics.programWarmupErrors.push(String(error?.message || error)) }
        diagnostics.programWarmupCacheHitCount = diagnostics.programWarmupPerProgramMs.filter(item => item.cacheHit).length
        diagnostics.programWarmupMs = nowMs() - startedAt
        diagnostics.phaseTimings.push({ name: 'prewarm-programs', startTime: startedAt, durationMs: diagnostics.programWarmupMs })
        if (!sceneDisposed) {
          try {
            const programsBeforeReveal = rendererProgramList(renderer)
            const baseline = renderer?.info?.programs?.length ?? null
            const baselineIds = new Set(programsBeforeReveal.map(program => program.id)), revealedPrograms = new Map()
            diagnostics.postRevealPrograms = { baseline, maxDelta: baseline == null ? null : 0, newPrograms: [], observedMs: 0, samples: [] }
            if (baseline != null) {
            try {
              const revealAt = nowMs()
              const requestFrame = globalThis.requestAnimationFrame?.bind(globalThis) || (callback => setTimeout(() => callback(nowMs()), 16))
              cancelProgramAuditFrame = globalThis.cancelAnimationFrame?.bind(globalThis) || clearTimeout
              const samplePrograms = () => {
                programAuditFrame = null
                if (sceneDisposed) return
                const programs = rendererProgramList(renderer), count = renderer?.info?.programs?.length ?? programs.length, elapsedMs = nowMs() - revealAt, delta = count - baseline
                for (const program of programs) if (!baselineIds.has(program.id)) revealedPrograms.set(program.id, program)
                diagnostics.postRevealPrograms.newPrograms = [...revealedPrograms.values()].map(program => ({ ...program }))
                diagnostics.postRevealPrograms.samples.push({ timeMs: elapsedMs, count, delta })
                diagnostics.postRevealPrograms.maxDelta = Math.max(diagnostics.postRevealPrograms.maxDelta, delta)
                diagnostics.postRevealPrograms.observedMs = elapsedMs
                if (elapsedMs >= 3000 && diagnostics.postRevealPrograms.samples.length >= MIN_PROGRAM_AUDIT_SAMPLES) {
                  const finalPrograms = rendererProgramList(renderer), finalCount = renderer?.info?.programs?.length ?? finalPrograms.length, finalTimeMs = nowMs() - revealAt, finalDelta = finalCount - baseline
                  for (const program of finalPrograms) if (!baselineIds.has(program.id)) revealedPrograms.set(program.id, program)
                  diagnostics.postRevealPrograms.newPrograms = [...revealedPrograms.values()].map(program => ({ ...program }))
                  diagnostics.postRevealPrograms.samples.push({ timeMs: finalTimeMs, count: finalCount, delta: finalDelta, terminal: true })
                  diagnostics.postRevealPrograms.maxDelta = Math.max(diagnostics.postRevealPrograms.maxDelta, finalDelta)
                  diagnostics.postRevealPrograms.observedMs = finalTimeMs
                  return
                }
                programAuditFrame = requestFrame(samplePrograms)
              }
              programAuditFrame = requestFrame(samplePrograms)
            } catch (error) { diagnostics.programWarmupErrors.push(String(error?.message || error)) }
            }
          } catch (error) { diagnostics.programWarmupErrors.push(String(error?.message || error)) }
        }
      }
    },
  }
  const loader = engine.mountProgressive ? engine.mountProgressive(tasks, loadOptions) : createProgressiveLoader(underground, tasks, loadOptions).start()
  onLoadProgress?.(0)
  let debugHook = null, previousDebugHook
  if (debugEnabled) {
    previousDebugHook = window.__net3dDebug
    debugHook = () => {
      const layers = [], meshes = [], materialTypes = new Set()
      root.traverse(object => {
        if (object.isGroup) layers.push({ name: object.name || '(unnamed)', type: object.type, count: object.children.length, visible: object.visible, layers: object.layers.mask, renderOrder: object.renderOrder })
        const objectMaterials = (Array.isArray(object.material) ? object.material : [object.material]).filter(Boolean)
        objectMaterials.forEach(material => materialTypes.add(material.type))
        if (!object.isMesh && !object.isInstancedMesh) return
        const materials = objectMaterials.map(material => ({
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
      const pipeTypes = { sewer: 0, storm: 0, other: 0 }, pipeInstancesByType = { sewer: 0, storm: 0, other: 0 }, colorHistogram = {}
      for (const pipe of selectedPipes) pipeTypes[pipeKind(pipe.kind)]++
      for (const entry of pipeEntries) {
        const kind = pipeKind(entry.pipe.kind), hex = '#' + entry.color.getHexString()
        pipeInstancesByType[kind]++; colorHistogram[hex] = (colorHistogram[hex] || 0) + 1
      }
      const pipeDiameters = selectedPipes.map(pipe => num(pipe.diameter, 300))
      const longTaskMaxMs = diagnostics.longTasks.reduce((max, task) => Math.max(max, task.durationMs), 0)
      return {
        clipY: currentClipY, shellAlpha: currentShellAlpha, synchronousSetupMs: diagnostics.synchronousSetupMs,
        pipeBuildSlices: diagnostics.pipeBuildSlices, maxPipeBuildSliceMs: diagnostics.maxPipeBuildSliceMs, totalPipeBuildMs: diagnostics.totalPipeBuildMs,
        pipeLimit: MAX_PIPES, pipeInstanceLimit: MAX_PIPE_INSTANCES, selectedPipeCount: selectedPipes.length,
        pipeDiameterRangeMm: pipeDiameters.length ? { min: Math.min(...pipeDiameters), max: Math.max(...pipeDiameters) } : null,
        pipeRadiusRange: selectedPipes.length ? { min: Math.min(...selectedPipes.map(radiusOf)), max: Math.max(...selectedPipes.map(radiusOf)) } : null,
        pipeWidthPixels: { min: PIPE_WIDTHS_PIXELS[0], max: PIPE_WIDTHS_PIXELS[PIPE_WIDTHS_PIXELS.length - 1] },
        pipeDiameterTiers: diameterTiers.tiers.map(tier => ({ ...tier })),
        pipeTypes, pipeInstancesByType, pipeSpatialCells: spatialCellCount(selectedPipes, pipe => {
          const first = pipe.coords[0], last = pipe.coords[pipe.coords.length - 1]
          return [(first[0] + last[0]) / 2, (first[1] + last[1]) / 2]
        }), colorHistogram,
        manholes: { sourceCount: sourceManholeCount, selectedCount: holeObjects.length, fallbackCount: fallbackManholeCount, limit: MAX_MANHOLES, labelCount: labelVisibleCount, labelLimit: MAX_MANHOLE_LABELS, labelShortfallReason },
        labelVisibleCount, labelLimit: MAX_MANHOLE_LABELS, labelCollisionGapPixels: LABEL_COLLISION_GAP_PIXELS, labelPlacements: labelVisiblePlacements.map(rect => ({ ...rect })),
        flowArrowCount: arrows.count, flowArrowLimit: MAX_FLOW_ARROWS, materialTypes: [...materialTypes].sort(),
        programVariantLimit: MAX_PROGRAM_VARIANTS,
        programWarmup: { count: diagnostics.programWarmupCount, newProgramCount: diagnostics.programWarmupNewProgramCount, cacheHitCount: diagnostics.programWarmupCacheHitCount, durationMs: diagnostics.programWarmupMs, perProgramMs: diagnostics.programWarmupPerProgramMs.map(item => ({ ...item })), forcedLink: diagnostics.programWarmupForcedLink, variants: [...diagnostics.programVariants], errors: [...diagnostics.programWarmupErrors], visibleAfterWarmup: root.visible },
        postRevealPrograms: { ...diagnostics.postRevealPrograms, newPrograms: diagnostics.postRevealPrograms.newPrograms.map(item => ({ ...item })), samples: diagnostics.postRevealPrograms.samples.map(item => ({ ...item })) },
        framing: framePipeEnvelope(engine.camera, pipeEntries, engine.renderer, engine.host, sceneSpan, engine.controls?.target || center),
        groundMargin: { x: pipeFootprint.x ? (groundWidth / pipeFootprint.x - 1) / 2 : 0, z: pipeFootprint.z ? (groundDepth / pipeFootprint.z - 1) / 2 : 0 },
        cameraWidthUpdate: { intervalMs: CAMERA_WIDTH_UPDATE_INTERVAL_MS, ready: widthUpdateReady, running: widthUpdateRunning },
        performanceId: perfId, phaseTimings: diagnostics.phaseTimings.map(item => ({ ...item })),
        longTaskSummary: { count: diagnostics.longTasks.length, maxDurationMs: longTaskMaxMs, over800ms: diagnostics.longTasks.filter(task => task.durationMs > 800).length, over1000ms: diagnostics.longTasks.filter(task => task.durationMs > 1000).length },
        longTasks: diagnostics.longTasks.map(item => ({ ...item })),
        progressiveTasks: diagnostics.progressiveTasks.map(task => ({ ...task })), layers, meshes,
      }
    }
    window.__net3dDebug = debugHook
  }
  const setSurfaceVisible = visible => { citySurface.visible = !!visible; engine?.markActive?.(100) }
  const dispose = () => { sceneDisposed = true; engine.resume?.(PREWARM_PAUSE_REASON); loader.cancel(); clearTimeout(labelUpdateTimer); clearTimeout(widthUpdateTimer); if (programAuditFrame != null) cancelProgramAuditFrame?.(programAuditFrame); engine.controls?.removeEventListener?.('change', onCameraChange); globalThis.removeEventListener?.('storage', onThemeChange); globalThis.removeEventListener?.('sw:twin3d-theme', onThemeChange); longTaskObserver?.disconnect(); if (debugHook && window.__net3dDebug === debugHook) { if (previousDebugHook === undefined) delete window.__net3dDebug; else window.__net3dDebug = previousDebugHook } canvas?.removeEventListener('click', onClick); engine?.setTick?.(null); engine?.setLabels?.([]); weather?.dispose?.(); if (themeState.background && engine.scene) engine.scene.background = themeState.background; if (Number.isFinite(themeState.sunIntensity) && engine.sun) engine.sun.intensity = themeState.sunIntensity; if (themeState.sunColor && engine.sun?.color) engine.sun.color.copy(themeState.sunColor); engine?.resume?.(PREWARM_PAUSE_REASON); scene.remove(root); root.traverse(o => { o.geometry?.dispose?.(); if (Array.isArray(o.material)) o.material.forEach(m => m.dispose?.()); else o.material?.dispose?.() }); terrainMaterials.forEach(material => material.map?.dispose?.()); root.clear() }
  return { root, hitTargets, manholeHits, pipeEntries, projection, bounds, farthest: projection.farthest, empty: !segmentCount && !holeObjects.length, setShellAlpha, setSurfaceVisible, updateClip, updateLabels, dispose }
}

export default createUndergroundNetScene
