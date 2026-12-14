import * as THREE from 'three'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { createProgressiveLoader } from '../../../components/twin3d/asyncLoader'
import { WaterEffects } from '../../../components/twin3d'

const MAX_PIPES = 380
const MAX_MANHOLES = 120
const HL_COLOR = 0xb37feb
const clamp = (v, a, b) => Math.max(a, Math.min(b, v))
const num = (v, fallback = 0) => Number.isFinite(Number(v)) ? Number(v) : fallback
const coord = p => Array.isArray(p) ? [num(p[0]), num(p[1])] : [num(p?.lng), num(p?.lat)]
const lineRow = row => Array.isArray(row) ? { id: row[0], kind: row[1], diameter: num(row[2], 300), risk: num(row[3]), coords: row[4] || [] } : { ...row, coords: row?.coords || row?.coordinates || [] }
const manholeRow = row => Array.isArray(row) ? ({ id: row[0], code: row[1], kind: row[2], lng: num(row[3]), lat: num(row[4]), status: row[5], depth: num(row[6], 4) }) : row
const pipeColor = (pipe, mode) => mode === 'risk' ? (pipe.risk >= 80 ? 0xff4d4f : pipe.risk >= 60 ? 0xffa940 : pipe.risk >= 40 ? 0xffd666 : 0x49dcb1) : pipe.kind === 'WS' ? P.lineSludge : pipe.kind === 'YS' ? P.lineWater : HL_COLOR
const pipeDepth = kind => kind === 'WS' ? 4.25 : kind === 'YS' ? 2.15 : 3.3

function projectedData(lines, manholes) {
  const points = []
  for (const raw of lines) for (const p of lineRow(raw).coords) points.push(coord(p))
  for (const raw of manholes) { const h = manholeRow(raw); points.push([num(h.lng), num(h.lat)]) }
  if (!points.length) return null
  const lng0 = points.reduce((s, p) => s + p[0], 0) / points.length
  const lat0 = points.reduce((s, p) => s + p[1], 0) / points.length
  const cos = Math.cos(lat0 * Math.PI / 180)
  const xy = points.map(([lng, lat]) => [(lng - lng0) * 111320 * cos, (lat - lat0) * 110540])
  const max = Math.max(1, ...xy.map(p => Math.max(Math.abs(p[0]), Math.abs(p[1]))))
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
function choosePipes(rows) { return rows.map(lineRow).filter(p => p.coords.length > 1).sort((a, b) => (b.diameter + b.risk * 2) - (a.diameter + a.risk * 2)).slice(0, MAX_PIPES) }
function schedulePriorities(loader, batches, onProgress) {
  let done = 0, disposed = false, fallbackFrame = null
  const total = batches.reduce((sum, batch) => sum + batch.length, 0)
  const advance = () => { done++; onProgress?.(total ? Math.round(done / total * 100) : 100) }
  const enqueue = (priority, run) => {
    const task = () => { if (disposed) return; run(); advance() }
    if (typeof loader?.add === 'function') loader.add(priority, task)
    else if (typeof loader?.enqueue === 'function') loader.enqueue(task, priority)
    else if (typeof loader?.schedule === 'function') loader.schedule(priority, task)
    else fallback.push({ priority, task })
  }
  const fallback = []
  onProgress?.(total ? 0 : 100)
  batches[0]?.forEach(run => { if (!disposed) { run(); advance() } })
  batches.slice(1).forEach((batch, i) => batch.forEach(run => enqueue(i + 2, run)))
  if (fallback.length) {
    fallback.sort((a, b) => a.priority - b.priority)
    const step = () => { if (disposed) return; const task = fallback.shift(); task?.task(); if (fallback.length) fallbackFrame = requestAnimationFrame(step) }
    fallbackFrame = requestAnimationFrame(step)
  }
  if (typeof loader?.start === 'function') loader.start()
  else if (typeof loader?.load === 'function') loader.load()
  return () => { disposed = true; if (fallbackFrame != null) cancelAnimationFrame(fallbackFrame); loader?.dispose?.(); loader?.cancel?.() }
}

export function createUndergroundNetScene(engine, { lines = [], manholes = [], sensors = [], crossConnects = [], trace = null, colorMode = 'kind', shellAlpha = 0.35, storm = {}, stormRef, onLoadProgress, onPickPipe, onPickManhole } = {}) {
  const scene = engine?.root || engine?.scene || engine?.world || engine
  if (!scene?.add) return { dispose() {} }
  const root = new THREE.Group(); root.name = 'underground-net-scene'; scene.add(root)
  const hitTargets = [], projection = projectedData(lines, manholes), effects = []
  if (!projection || !lines.length) return { root, empty: true, dispose: () => { scene.remove(root); root.clear() } }
  const loader = createProgressiveLoader({ onProgress: onLoadProgress })
  const pending = [[], [], []]
  const shell = new THREE.Group(); shell.name = 'surface-shell'; shell.userData.shell = true; shell.userData.baseOpacity = shellAlpha; root.add(shell)
  const underground = new THREE.Group(); underground.name = 'geology-and-network'; root.add(underground)
  const terrainMaterials = [0, 1, 2, 3].map((i, n) => new THREE.MeshStandardMaterial({ color: 0xffffff, map: geologyTexture(i), roughness: n === 0 ? .82 : 1, transparent: n !== 0, opacity: n === 0 ? 1 : .92, side: THREE.DoubleSide }))
  const strata = [0, -0.45, -1.5, -4, -8]
  pending[0].push(() => {
    const road = new THREE.Mesh(new THREE.PlaneGeometry(220, 220), terrainMaterials[0]); road.userData.shell = true; road.rotation.x = -Math.PI / 2; road.position.y = 0.025; shell.add(road)
    for (let i = 1; i < strata.length - 1; i++) { const top = strata[i], bottom = strata[i + 1], h = top - bottom, material = terrainMaterials[i]
      addBox(underground, 220, h, 1.2, 0, (top + bottom) / 2, -110, material); addBox(underground, 1.2, h, 220, -110, (top + bottom) / 2, 0, material); addBox(underground, 1.2, h, 220, 110, (top + bottom) / 2, 0, material)
      const seam = new THREE.LineSegments(new THREE.EdgesGeometry(new THREE.BoxGeometry(220, h, 220)), new THREE.LineBasicMaterial({ color: 0xd6c49e, transparent: true, opacity: .16 })); seam.position.y = (top + bottom) / 2; underground.add(seam)
    }
    const markings = new THREE.Group(), markMat = new THREE.MeshBasicMaterial({ color: 0xd9c98f, transparent: true, opacity: .62 })
    for (let i = -90; i <= 90; i += 18) { const line = new THREE.Mesh(new THREE.PlaneGeometry(220, .16), markMat); line.rotation.x = -Math.PI / 2; line.position.set(0, .07, i); markings.add(line) }
    const center = new THREE.Mesh(new THREE.PlaneGeometry(220, .22), new THREE.MeshBasicMaterial({ color: 0xe8eee5, transparent: true, opacity: .5 })); center.rotation.x = -Math.PI / 2; center.position.set(0, .08, 0); markings.add(center); markings.userData.shell = true; shell.add(markings)
  })
  const blocks = new THREE.Group(); blocks.name = 'surface-blocks'; blocks.userData.shell = true; shell.add(blocks)
  const blockMat = new THREE.MeshStandardMaterial({ color: 0x7190a2, wireframe: true, transparent: true, opacity: shellAlpha, depthWrite: false })
  for (let x = -80; x <= 80; x += 40) for (let z = -80; z <= 80; z += 40) { if ((x + z) % 3 === 0) continue; const height = 7 + ((x * z) % 13 + 13) % 13, b = new THREE.Mesh(new THREE.BoxGeometry(16, height, 13), blockMat); b.position.set(x + 8, height / 2, z + 8); blocks.add(b) }
  const pipeGroups = new Map(); let segmentCount = 0
  for (const p of choosePipes(lines)) {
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

  const selectedHoles = manholes.map(manholeRow).slice(0, MAX_MANHOLES), manholeHits = [], holeObjects = []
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
  const flowEffects = choosePipes(lines).slice(0, 36).map(raw => {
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
  const weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { intensity: num(readStorm().rainfall ?? readStorm().rain ?? readStorm().rainMm, 0), bounds: 220 })
  if (weather?.group) root.add(weather.group)
  if (weather?.mesh) root.add(weather.mesh)
  const puddle = new THREE.Mesh(new THREE.PlaneGeometry(220, 220), new THREE.MeshPhysicalMaterial({ color: 0x7bb8cf, transparent: true, opacity: 0, roughness: .12, metalness: .35, clearcoat: .9, depthWrite: false })); puddle.rotation.x = -Math.PI / 2; puddle.position.y = .045; puddle.userData.shell = true; shell.add(puddle)
  const surges = [], spray = []
  holeObjects.forEach((hole, i) => { if (i % 3 !== 0) return; const jet = WaterEffects.createSprayJet?.({ origin: [hole.position.x, .15, hole.position.z], dir: [0, 1, 0], count: 48, speed: 3, width: 1.1 }), beacon = WaterEffects.createBeaconRing?.({ radius: .9, height: 8, color: 0xff4d4f }); if (jet?.points) { root.add(jet.points); spray.push(jet) } if (beacon?.group) { beacon.group.position.set(hole.position.x, 0, hole.position.z); root.add(beacon.group); surges.push(beacon) } })
  const readHydraulics = () => storm.hydraulics || storm.state?.hydraulics || storm.simulation?.hydraulics || storm
  engine?.setTick?.((t, dt) => {
    const currentStorm = readStorm(), hydraulics = currentStorm.hydraulics || currentStorm.state?.hydraulics || currentStorm.simulation?.hydraulics || currentStorm, pipe = hydraulics.pipe || hydraulics, flowMult = clamp(num(pipe.flowSpeedMult, 1), .5, 8), fill = clamp(num(pipe.fillRatio, num(currentStorm.fillRatio, .12)), .04, 1), pressure = num(pipe.pressureKpa, num(currentStorm.pressureKpa, 0)), surge = num(pipe.manholeSurge, num(currentStorm.manholeSurge, 0)), rainValue = num(currentStorm.rainfall ?? currentStorm.rain ?? currentStorm.rainMm, 0), rain = clamp(rainValue <= 1 ? rainValue : rainValue / 100, 0, 1)
    const color = fill > .94 || pressure > 70 ? 0xff3b30 : fill > .65 || pressure > 35 ? 0xff9f43 : 0x2ebfe0
    dynamicBars.forEach(item => { const ratio = clamp(fill + (surge > .65 ? .18 : 0), .04, 1), height = item.depth * ratio; item.bar.scale.y = height; item.bar.position.y = -height / 2; item.bar.material.color.setHex(color); item.water.scale.y = Math.max(.08, ratio * .7); item.water.position.y = -item.depth + item.depth * ratio * .5 })
    pipeMeshes.forEach(mesh => { mesh.material.emissive.setHex(color); mesh.material.emissiveIntensity = .1 + fill * .38; mesh.userData.flowSpeedMult = flowMult })
    puddle.material.opacity = rain * .24; puddle.visible = rain > .01
    weather?.update?.(dt, rain); weather?.setIntensity?.(rain); spray.forEach(item => item.update?.(dt, surge > .65 ? surge : 0)); surges.forEach(item => item.update?.(t, surge > .65)); effects.forEach(item => item.update?.(dt * flowMult))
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
  engine.setClipY?.(-.2)
  const setShellAlpha = alpha => shell.traverse(obj => {
    if (!obj.isMesh) return
    let parent = obj, isShell = false
    while (parent && parent !== root) { if (parent.userData.shell === true) { isShell = true; break } parent = parent.parent }
    if (!isShell) return
    const materials = Array.isArray(obj.material) ? obj.material : [obj.material]
    materials.filter(Boolean).forEach(m => { m.transparent = true; m.opacity = alpha; m.depthWrite = alpha > .98 })
  })
  setShellAlpha(shellAlpha)
  const stopLoading = schedulePriorities(loader, pending, onLoadProgress)
  return { root, hitTargets, manholeHits, projection, setShellAlpha, updateClip: y => engine.setClipY?.(y), dispose: () => { stopLoading(); canvas?.removeEventListener('click', onClick); engine?.setTick?.(null); engine?.setLabels?.([]); weather?.dispose?.(); spray.forEach(item => item.dispose?.()); surges.forEach(item => item.dispose?.()); effects.forEach(item => item.dispose?.()); scene.remove(root); root.traverse(o => { o.geometry?.dispose?.(); if (Array.isArray(o.material)) o.material.forEach(m => m.dispose?.()); else o.material?.dispose?.() }); terrainMaterials.forEach(material => material.map?.dispose?.()); root.clear() } }
}

export default createUndergroundNetScene
