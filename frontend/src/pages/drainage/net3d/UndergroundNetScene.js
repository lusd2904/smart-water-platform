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
const pipeColor = (pipe, mode) => mode === 'risk' ? (pipe.risk >= 80 ? 0xff4d4f : pipe.risk >= 60 ? 0xffa940 : pipe.risk >= 40 ? 0xffd666 : 0x49dcb1) : pipe.kind === 'WS' ? P.lineSludge : pipe.kind === 'YS' ? P.lineWater : HL_COLOR
const pipeDepth = kind => kind === 'WS' ? 4.25 : kind === 'YS' ? 2.15 : 3.3

function projectedData(lines, manholes) {
  const points = []
  for (const raw of lines) for (const p of lineRow(raw).coords) points.push(coord(p))
  for (const raw of manholes) { const h = manholeRow(raw); points.push([num(h.lng), num(h.lat)]) }
  if (!points.length) return null
  const extent = points.reduce((box, [lng, lat]) => { box.minLng = Math.min(box.minLng, lng); box.maxLng = Math.max(box.maxLng, lng); box.minLat = Math.min(box.minLat, lat); box.maxLat = Math.max(box.maxLat, lat); return box }, { minLng: Infinity, maxLng: -Infinity, minLat: Infinity, maxLat: -Infinity })
  const lng0 = (extent.minLng + extent.maxLng) / 2
  const lat0 = (extent.minLat + extent.maxLat) / 2
  const cos = Math.cos(lat0 * Math.PI / 180)
  const xy = points.map(([lng, lat]) => [(lng - lng0) * 111320 * cos, (lat - lat0) * 110540])
  const max = xy.reduce((value, p) => Math.max(value, Math.abs(p[0]), Math.abs(p[1])), 1)
  const scale = 108 / max
  return { lng0, lat0, scale, point: ([lng, lat]) => new THREE.Vector3((lng - lng0) * 111320 * cos * scale, 0, -(lat - lat0) * 110540 * scale) }
}

function canvasTexture(draw) {
  const canvas = document.createElement('canvas'); canvas.width = 1024; canvas.height = 1024
  const ctx = canvas.getContext('2d'); draw(ctx, canvas.width, canvas.height)
  const texture = new THREE.CanvasTexture(canvas); texture.colorSpace = THREE.SRGBColorSpace
  texture.wrapS = texture.wrapT = THREE.RepeatWrapping; texture.anisotropy = 8
  return texture
}
function geologyTexture(index) {
  const palettes = [['#34383a', '#45494a', '#252b2e'], ['#8a765c', '#a28b68', '#715e49'], ['#777366', '#938d7a', '#625e54'], ['#6a6254', '#83765f', '#504b43']]
  return canvasTexture((ctx, w, h) => {
    const colors = palettes[index], grad = ctx.createLinearGradient(0, 0, w, h); grad.addColorStop(0, colors[0]); grad.addColorStop(.5, colors[1]); grad.addColorStop(1, colors[2]); ctx.fillStyle = grad; ctx.fillRect(0, 0, w, h)
    for (let i = 0; i < 18000; i++) {
      const x = Math.random() * w, y = Math.random() * h, r = index === 3 ? 1 + Math.random() * 5 : 1 + Math.random() * 2
      ctx.fillStyle = index === 3 ? `rgba(202,185,146,${Math.random() * .22})` : `rgba(25,20,14,${Math.random() * .12})`
      ctx.beginPath(); ctx.ellipse(x, y, r * (index === 3 ? 1.6 : 1), r, Math.random(), 0, Math.PI * 2); ctx.fill()
    }
    if (index === 0) { ctx.strokeStyle = 'rgba(225,230,218,.55)'; ctx.lineWidth = 11; for (let x = 100; x < w; x += 260) { ctx.beginPath(); ctx.moveTo(x, 0); ctx.lineTo(x, h); ctx.stroke() } }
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
export function createUndergroundNetScene(engine, { lines = [], manholes = [], sensors = [], crossConnects = [], trace = null, colorMode = 'kind', shellAlpha = 0.35, storm = {}, stormRef, onLoadProgress, onPickPipe, onPickManhole } = {}) {
  const scene = engine?.root || engine?.scene || engine?.world || engine
  if (!scene?.add) return { dispose() {} }
  const root = new THREE.Group(); root.name = 'underground-net-scene'; scene.add(root)
  const selectedPipes = choosePipes(Array.isArray(lines) ? lines : [])
  const selectedHoles = (Array.isArray(manholes) ? manholes : []).map(manholeRow).filter(h => coord(h)).slice(0, MAX_MANHOLES)
  const hitTargets = [], projection = projectedData(selectedPipes, selectedHoles), effects = []
  if (!projection) { onLoadProgress?.(100); return { root, empty: true, dispose: () => { scene.remove(root); root.clear() } } }
  const bounds = new THREE.Box3()
  const expandBounds = (point, radius) => { bounds.expandByPoint(point.clone().addScalar(radius)); bounds.expandByPoint(point.clone().addScalar(-radius)) }
  for (const pipe of selectedPipes) for (const point of pipe.coords) expandBounds(projection.point(point).setY(-pipeDepth(pipe.kind)), clamp(pipe.diameter / 1000 * .12, .055, .34))
  for (const hole of selectedHoles) { const point = projection.point(coord(hole)); expandBounds(point.clone().setY(.12), .5); expandBounds(point.setY(-clamp(num(hole.depth, 4), 1.5, 8)), .5) }
  const center = bounds.getCenter(new THREE.Vector3()), size = bounds.getSize(new THREE.Vector3())
  const groundWidth = Math.max(12, size.x * 1.13), groundDepth = Math.max(12, size.z * 1.13)
  const left = center.x - groundWidth / 2, right = center.x + groundWidth / 2, back = center.z - groundDepth / 2
  const pending = [[], [], []]
  const shell = new THREE.Group(); shell.name = 'surface-shell'; shell.userData.shell = true; shell.userData.baseOpacity = shellAlpha; root.add(shell)
  const underground = new THREE.Group(); underground.name = 'geology-and-network'; root.add(underground)
  const terrainMaterials = [0, 1, 2, 3].map((i, n) => new THREE.MeshStandardMaterial({ color: 0xffffff, map: geologyTexture(i), roughness: n === 0 ? .82 : 1, transparent: n !== 0, opacity: n === 0 ? 1 : .92, side: THREE.DoubleSide }))
  const strata = [0, -0.45, -1.5, -4, -8]
  pending[0].push(() => {
    const road = new THREE.Mesh(new THREE.PlaneGeometry(groundWidth, groundDepth), terrainMaterials[0]); road.userData.shell = true; road.rotation.x = -Math.PI / 2; road.position.set(center.x, 0.025, center.z); shell.add(road)
    for (let i = 1; i < strata.length - 1; i++) { const top = strata[i], bottom = strata[i + 1], h = top - bottom, material = terrainMaterials[i]
      addBox(underground, groundWidth, h, 1.2, center.x, (top + bottom) / 2, back, material); addBox(underground, 1.2, h, groundDepth, left, (top + bottom) / 2, center.z, material); addBox(underground, 1.2, h, groundDepth, right, (top + bottom) / 2, center.z, material)
      const seam = new THREE.LineSegments(new THREE.EdgesGeometry(new THREE.BoxGeometry(groundWidth, h, groundDepth)), new THREE.LineBasicMaterial({ color: 0xd6c49e, transparent: true, opacity: .16 })); seam.position.set(center.x, (top + bottom) / 2, center.z); underground.add(seam)
    }
    const markings = new THREE.Group(), markMat = new THREE.MeshBasicMaterial({ color: 0xd9c98f, transparent: true, opacity: .62 })
    for (let i = back + groundDepth / 10; i < back + groundDepth; i += groundDepth / 10) { const line = new THREE.Mesh(new THREE.PlaneGeometry(groundWidth, .16), markMat); line.rotation.x = -Math.PI / 2; line.position.set(center.x, .07, i); markings.add(line) }
    const marking = new THREE.Mesh(new THREE.PlaneGeometry(groundWidth, .22), new THREE.MeshBasicMaterial({ color: 0xe8eee5, transparent: true, opacity: .5 })); marking.rotation.x = -Math.PI / 2; marking.position.set(center.x, .08, center.z); markings.add(marking); markings.userData.shell = true; shell.add(markings)
  })
  const blocks = new THREE.Group(); blocks.name = 'surface-blocks'; blocks.userData.shell = true; shell.add(blocks)
  const blockMat = new THREE.MeshStandardMaterial({ color: 0x7190a2, wireframe: true, transparent: true, opacity: shellAlpha, depthWrite: false })
  for (let x = 0; x < 5; x++) for (let z = 0; z < 5; z++) { if ((x + z) % 3 === 0) continue; const height = 7 + x * z % 13, b = new THREE.Mesh(new THREE.BoxGeometry(groundWidth * .075, height, groundDepth * .06), blockMat); b.position.set(left + (x + .5) * groundWidth / 5, height / 2, back + (z + .5) * groundDepth / 5); blocks.add(b) }
  const pipeGroups = new Map(); let segmentCount = 0
  for (const p of selectedPipes) {
    if (segmentCount >= MAX_PIPES) break
    const color = pipeColor(p, colorMode), depth = pipeDepth(p.kind); p.depth = depth
    const radius = clamp(num(p.diameter, 300) / 1000 * .12, .055, .34), pts = p.coords.map(c => { const v = projection.point(coord(c)); v.y = -depth; return v }), key = `${color}:${radius.toFixed(3)}`
    if (!pipeGroups.has(key)) pipeGroups.set(key, { color, radius, entries: [] })
    const batch = pipeGroups.get(key); for (let i = 1; i < pts.length && segmentCount < MAX_PIPES; i++) if (pts[i - 1].distanceToSquared(pts[i]) >= .0001) { batch.entries.push({ a: pts[i - 1], b: pts[i], pipe: p }); segmentCount++ }
  }
  const pipeMeshes = []
  for (const batch of pipeGroups.values()) {
    if (!batch.entries.length) continue
    const mesh = new THREE.InstancedMesh(new THREE.CylinderGeometry(batch.radius, batch.radius, 1, 10, 1, true), new THREE.MeshStandardMaterial({ color: batch.color, metalness: .32, roughness: .38, emissive: batch.color, emissiveIntensity: .13 }), batch.entries.length), dummy = new THREE.Object3D()
    batch.entries.forEach((entry, index) => { const delta = new THREE.Vector3().subVectors(entry.b, entry.a); dummy.position.copy(entry.a).add(entry.b).multiplyScalar(.5); dummy.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), delta.clone().normalize()); dummy.scale.set(1, delta.length(), 1); dummy.updateMatrix(); mesh.setMatrixAt(index, dummy.matrix); hitTargets.push({ mesh, index, pipe: entry.pipe }) })
    mesh.instanceMatrix.needsUpdate = true; mesh.userData.pipeEntries = batch.entries; pipeMeshes.push(mesh)
  }
  pending[0].push(() => pipeMeshes.forEach(mesh => underground.add(mesh)))

  const manholeHits = [], holeObjects = []
  const shaftMat = new THREE.MeshStandardMaterial({ color: 0xa9b5be, metalness: .25, roughness: .65, side: THREE.DoubleSide }), coverMat = new THREE.MeshStandardMaterial({ color: 0x46515b, metalness: .72, roughness: .4 }), waterMat = new THREE.MeshStandardMaterial({ color: 0x2ebfe0, transparent: true, opacity: .72, emissive: 0x087caa, emissiveIntensity: .25 }), ladderMat = new THREE.MeshStandardMaterial({ color: 0xc1ccd1, metalness: .75, roughness: .3 })
  selectedHoles.forEach((h, index) => {
    const pos = projection.point([num(h.lng), num(h.lat)]), depth = clamp(num(h.depth, 4), 1.5, 8), group = new THREE.Group(); group.position.set(pos.x, 0, pos.z); group.userData.manhole = h
    const shellGeo = new THREE.CylinderGeometry(.44, .44, depth, 18, 1, true, Math.PI * .12, Math.PI * 1.58), shaft = new THREE.Mesh(shellGeo, shaftMat); shaft.position.y = -depth / 2; group.add(shaft)
    const bottom = new THREE.Mesh(new THREE.CylinderGeometry(.44, .44, .12, 18), new THREE.MeshStandardMaterial({ color: 0x585e5b, roughness: .95 })); bottom.position.y = -depth + .08; group.add(bottom)
    const channel = new THREE.Mesh(new THREE.CylinderGeometry(.22, .22, .13, 12), new THREE.MeshStandardMaterial({ color: 0x353e42, roughness: .45 })); channel.rotation.z = Math.PI / 2; channel.position.set(0, -depth + .2, 0); group.add(channel)
    const cover = new THREE.Mesh(new THREE.CylinderGeometry(.5, .5, .14, 16), coverMat); cover.position.y = .12; group.add(cover)
    for (let r = 0; r < 5; r++) { const rung = new THREE.Mesh(new THREE.CylinderGeometry(.025, .025, .6, 6), ladderMat); rung.rotation.z = Math.PI / 2; rung.position.set(-.24, -depth * .12 - r * Math.min(.72, depth * .16), 0); group.add(rung) }
    const sensor = new THREE.Mesh(new THREE.CylinderGeometry(.06, .06, .2, 10), new THREE.MeshStandardMaterial({ color: 0xeff8f9, emissive: 0x60ddff, emissiveIntensity: .5 })); sensor.position.set(.15, -.22, 0); group.add(sensor)
    const water = new THREE.Mesh(new THREE.CylinderGeometry(.27, .27, 1, 10), waterMat); water.position.y = -depth * .78; water.scale.y = .12; group.add(water); water.userData.dynamicWater = true
    group.traverse(o => { o.userData.noClip = false }); holeObjects.push({ group, water, depth, position: pos, manhole: h, index })
    manholeHits.push({ index, manhole: h, position: pos })
  })
  const junctions = []
  for (const h of selectedHoles) { const pos = projection.point([num(h.lng), num(h.lat)]), depth = pipeDepth(h.kind || 'WS'), tee = new THREE.Mesh(new THREE.TorusGeometry(.36, .075, 8, 16, Math.PI), new THREE.MeshStandardMaterial({ color: 0x748891, metalness: .48, roughness: .32 })); tee.position.set(pos.x, -depth, pos.z); tee.rotation.x = Math.PI / 2; junctions.push(tee) }
  const traceRows = Array.isArray(trace) ? trace : trace?.coordinates ? [trace] : trace?.lines || [], traceObjects = []
  const traceMat = new THREE.LineBasicMaterial({ color: 0xffe66d, linewidth: 2, transparent: true, opacity: .98 })
  for (const row of traceRows) { const raw = lineRow(row), coords = raw.coords.map(c => { const p = projection.point(coord(c)); p.y = -pipeDepth(raw.kind || 'WS') - .03; return p }); if (coords.length > 1) { const line = new THREE.Line(new THREE.BufferGeometry().setFromPoints(coords), traceMat); traceObjects.push(line) } }
  const flowEffects = selectedPipes.slice(0, 36).map(raw => {
    const pipe = lineRow(raw), points = pipe.coords.map(c => { const p = projection.point(coord(c)); p.y = -pipeDepth(pipe.kind) + .02; return [p.x, p.y, p.z] })
    return points.length > 1 ? WaterEffects.createFlowRibbon?.(points, { width: clamp(num(pipe.diameter, 300) / 1200, .1, .5), color: 0x54d9ef, arrowColor: 0xe2fbff, speed: .8 }) : null
  }).filter(Boolean)
  const alerts = [...(Array.isArray(crossConnects) ? crossConnects : crossConnects?.items || []), ...(Array.isArray(sensors) ? sensors : sensors?.items || [])], alertObjects = []
  alerts.slice(0, 80).forEach(item => { const lng = num(item.lng ?? item.longitude), lat = num(item.lat ?? item.latitude); if (!lng || !lat) return; const pos = projection.point([lng, lat]), cone = new THREE.Mesh(new THREE.ConeGeometry(.35, 1.1, 7), new THREE.MeshBasicMaterial({ color: 0xff7a45, transparent: true, opacity: .82 })); cone.position.set(pos.x, -pipeDepth(item.kind || 'WS') + .7, pos.z); cone.userData.pulse = true; alertObjects.push(cone) })
  pending[1].push(...holeObjects.map(item => () => underground.add(item.group)), ...junctions.map(item => () => underground.add(item)))
  pending[1].push(...alertObjects.map(item => () => underground.add(item)))
  pending[2].push(...traceObjects.map(item => () => underground.add(item)), ...flowEffects.map(item => () => underground.add(item.mesh)))
  effects.push(...flowEffects)
  const dynamicBars = holeObjects.map(item => { const bar = new THREE.Mesh(new THREE.CylinderGeometry(.11, .11, 1, 8), new THREE.MeshBasicMaterial({ color: 0x2ebfe0, transparent: true, opacity: .8 })); bar.position.set(item.position.x + .18, -.3, item.position.z); return { ...item, bar } })
  pending[2].push(...dynamicBars.map(item => () => underground.add(item.bar)))
  const escapeHtml = value => String(value ?? '').replace(/[&<>"']/g, char => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[char])
  pending[2].push(() => engine.setLabels?.(holeObjects.slice(0, 60).map((item, i) => ({ id: 'net-manhole-' + i, html: '<b>' + escapeHtml(item.manhole.code || item.manhole.id || '检查井') + '</b>', anchor: item.position.clone().setY(.55), priority: 2 }))))
  const readStorm = () => stormRef?.current || storm
  const weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [groundWidth, groundDepth] })
  if (weather?.group) weather.group.position.set(center.x, 0, center.z)
  if (weather?.group) root.add(weather.group)
  if (weather?.mesh) root.add(weather.mesh)
  const puddle = new THREE.Mesh(new THREE.PlaneGeometry(groundWidth, groundDepth), new THREE.MeshPhysicalMaterial({ color: 0x7bb8cf, transparent: true, opacity: 0, roughness: .12, metalness: .35, clearcoat: .9, depthWrite: false })); puddle.rotation.x = -Math.PI / 2; puddle.position.set(center.x, .045, center.z); puddle.userData.shell = true; shell.add(puddle)
  const surges = [], spray = []
  holeObjects.forEach((hole, i) => { if (i % 3 !== 0) return; const jet = WaterEffects.createSprayJet?.({ origin: [hole.position.x, .15, hole.position.z], dir: [0, 1, 0], count: 48, speed: 3, width: 1.1 }), beacon = WaterEffects.createBeaconRing?.({ radius: .9, height: 8, color: 0xff4d4f }); if (jet?.points) { root.add(jet.points); spray.push(jet) } if (beacon?.group) { beacon.group.position.set(hole.position.x, 0, hole.position.z); root.add(beacon.group); surges.push(beacon) } })
  const readHydraulics = () => storm.hydraulics || storm.state?.hydraulics || storm.simulation?.hydraulics || storm
  engine?.setTick?.((t, dt) => {
    const currentStorm = readStorm(), hydraulics = currentStorm.hydraulics || currentStorm.state?.hydraulics || currentStorm.simulation?.hydraulics || currentStorm, pipe = hydraulics.pipe || hydraulics, flowMult = clamp(num(pipe.flowSpeedMult, 1), .5, 8), fill = clamp(num(pipe.fillRatio, num(currentStorm.fillRatio, .12)), .04, 1), pressure = num(pipe.pressureKpa, num(currentStorm.pressureKpa, 0)), surge = num(pipe.manholeSurge, num(currentStorm.manholeSurge, 0)), rainValue = num(currentStorm.rainfall ?? currentStorm.rain ?? currentStorm.rainMm, 0), rain = clamp(rainValue <= 1 ? rainValue : rainValue / 100, 0, 1)
    const color = fill > .94 || pressure > 70 ? 0xff3b30 : fill > .65 || pressure > 35 ? 0xff9f43 : 0x2ebfe0
    dynamicBars.forEach(item => { const ratio = clamp(fill + (surge > .65 ? .18 : 0), .04, 1), height = item.depth * ratio; item.bar.scale.y = height; item.bar.position.y = -height / 2; item.bar.material.color.setHex(color); item.water.scale.y = Math.max(.08, ratio * .7); item.water.position.y = -item.depth + item.depth * ratio * .5 })
    pipeMeshes.forEach(mesh => { mesh.material.emissive.setHex(color); mesh.material.emissiveIntensity = .1 + fill * .38; mesh.userData.flowSpeedMult = flowMult })
    puddle.material.opacity = rain * .24; puddle.visible = rain > .01
    weather?.update?.(t, dt, rain); weather?.setIntensity?.(rain); spray.forEach(item => item.update?.(dt, surge > .65 ? surge : 0)); surges.forEach(item => item.update?.(t, surge > .65)); effects.forEach(item => item.update?.(dt * flowMult))
  })
  const raycaster = new THREE.Raycaster(); raycaster.params.Line.threshold = .8
  const onClick = event => {
    const rect = engine.renderer?.domElement?.getBoundingClientRect?.() || event.currentTarget?.getBoundingClientRect?.(); if (!rect || !engine.camera) return
    raycaster.setFromCamera(new THREE.Vector2((event.clientX - rect.left) / rect.width * 2 - 1, -(event.clientY - rect.top) / rect.height * 2 + 1), engine.camera)
    const pipeHit = raycaster.intersectObjects([...new Set(hitTargets.map(x => x.mesh))], false)[0]
    if (pipeHit?.instanceId != null) { const hit = hitTargets.find(x => x.mesh === pipeHit.object && x.index === pipeHit.instanceId); if (hit) onPickPipe?.(hit.pipe); return }
    const holeHit = raycaster.intersectObjects(holeObjects.map(item => item.group), true)[0]; if (holeHit) onPickManhole?.(holeHit.object.parent?.userData?.manhole || selectedHoles.find(h => h.id === holeHit.object.parent?.userData?.manhole?.id))
  }
  const canvas = engine.renderer?.domElement; canvas?.addEventListener('click', onClick)
  let currentClipY = -.2
  const updateClip = y => { currentClipY = y; engine.setClipY?.(y) }
  updateClip(currentClipY)
  const setShellAlpha = alpha => shell.traverse(obj => {
    if (!obj.isMesh) return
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
  return { root, hitTargets, manholeHits, projection, bounds, empty: !segmentCount && !holeObjects.length, setShellAlpha, updateClip, dispose: () => { loader.cancel(); canvas?.removeEventListener('click', onClick); engine?.setTick?.(null); engine?.setLabels?.([]); weather?.dispose?.(); spray.forEach(item => item.dispose?.()); surges.forEach(item => item.dispose?.()); effects.forEach(item => item.dispose?.()); scene.remove(root); root.traverse(o => { o.geometry?.dispose?.(); if (Array.isArray(o.material)) o.material.forEach(m => m.dispose?.()); else o.material?.dispose?.() }); terrainMaterials.forEach(material => material.map?.dispose?.()); root.clear() } }
}

export default createUndergroundNetScene
