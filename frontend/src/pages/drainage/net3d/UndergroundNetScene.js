import * as THREE from 'three'
import { P } from '../../wwtp/twin3d/core/palette.js'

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

function addBox(parent, w, h, d, x, y, z, material) {
  const mesh = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), material)
  mesh.position.set(x, y, z); parent.add(mesh); return mesh
}

function choosePipes(rows) {
  return rows.map(lineRow).filter(p => p.coords.length > 1).sort((a, b) => (b.diameter + b.risk * 2) - (a.diameter + a.risk * 2)).slice(0, MAX_PIPES)
}

export function createUndergroundNetScene(engine, { lines = [], manholes = [], sensors = [], crossConnects = [], trace = null, colorMode = 'kind', shellAlpha = 0.35, onPickPipe, onPickManhole } = {}) {
  const scene = engine?.scene || engine?.world || engine
  if (!scene?.add) return { dispose() {} }
  const root = new THREE.Group(); root.name = 'underground-net-scene'; scene.add(root)
  const hitTargets = []
  const projection = projectedData(lines, manholes)
  if (!projection || !lines.length) return { root, empty: true, dispose: () => { scene.remove(root); root.clear() } }

  const shell = new THREE.Group(); shell.name = 'surface-shell'; shell.userData.shell = true; shell.userData.baseOpacity = shellAlpha; root.add(shell)
  const underground = new THREE.Group(); underground.name = 'geology-and-network'; root.add(underground)
  const soil = [0x78654a, 0x756957, 0x625b4c]
  const boundaries = [0, -1.5, -4, -8]
  for (let i = 0; i < 3; i++) {
    const material = new THREE.MeshStandardMaterial({ color: soil[i], roughness: 1, transparent: true, opacity: 0.83, side: THREE.DoubleSide })
    const yTop = boundaries[i], yBottom = boundaries[i + 1], h = yTop - yBottom
    addBox(underground, 220, h, 1.2, 0, (yTop + yBottom) / 2, -110, material)
    addBox(underground, 1.2, h, 220, -110, (yTop + yBottom) / 2, 0, material)
    addBox(underground, 1.2, h, 220, 110, (yTop + yBottom) / 2, 0, material)
    const seam = new THREE.LineSegments(new THREE.EdgesGeometry(new THREE.BoxGeometry(220, h, 220)), new THREE.LineBasicMaterial({ color: 0xd6c49e, transparent: true, opacity: 0.16 }))
    seam.position.y = (yTop + yBottom) / 2; underground.add(seam)
  }
  const base = new THREE.Mesh(new THREE.PlaneGeometry(220, 220), new THREE.MeshStandardMaterial({ color: 0x242b31, roughness: 0.94 }))
  base.userData.shell = true; base.rotation.x = -Math.PI / 2; base.position.y = 0.02; shell.add(base)
  const roadMat = new THREE.LineBasicMaterial({ color: 0x65747a, transparent: true, opacity: 0.47 })
  const roadPositions = []
  for (let i = -90; i <= 90; i += 18) roadPositions.push(-110, 0.06, i, 110, 0.06, i, i, 0.06, -110, i, 0.06, 110)
  const roadGeo = new THREE.BufferGeometry(); roadGeo.setAttribute('position', new THREE.Float32BufferAttribute(roadPositions, 3))
  const roads = new THREE.LineSegments(roadGeo, roadMat); roads.userData.shell = true; shell.add(roads)
  const blockMat = new THREE.MeshStandardMaterial({ color: 0x7190a2, wireframe: true, transparent: true, opacity: shellAlpha, depthWrite: false })
  for (let x = -80; x <= 80; x += 40) for (let z = -80; z <= 80; z += 40) {
    if ((x + z) % 3 === 0) continue
    const height = 7 + ((x * z) % 13 + 13) % 13
    const b = new THREE.Mesh(new THREE.BoxGeometry(16, height, 13), blockMat)
    b.position.set(x + 8, height / 2, z + 8); b.userData.shell = true; shell.add(b)
  }

  const pipeGroups = new Map()
  let segmentCount = 0
  for (const p of choosePipes(lines)) {
    if (segmentCount >= MAX_PIPES) break
    const color = pipeColor(p, colorMode), depth = pipeDepth(p.kind)
    p.depth = depth
    const radius = clamp(num(p.diameter, 300) / 1000 * 0.12, 0.055, 0.34)
    const pts = p.coords.map(c => { const v = projection.point(coord(c)); v.y = -depth; return v })
    const key = String(color) + ':' + radius.toFixed(3)
    if (!pipeGroups.has(key)) pipeGroups.set(key, { color, radius, entries: [] })
    const batch = pipeGroups.get(key)
    for (let i = 1; i < pts.length && segmentCount < MAX_PIPES; i++) if (pts[i - 1].distanceToSquared(pts[i]) >= 0.0001) { batch.entries.push({ a: pts[i - 1], b: pts[i], pipe: p }); segmentCount++ }
  }
  for (const batch of pipeGroups.values()) {
    if (!batch.entries.length) continue
    const mesh = new THREE.InstancedMesh(new THREE.CylinderGeometry(batch.radius, batch.radius, 1, 8, 1, true), new THREE.MeshStandardMaterial({ color: batch.color, metalness: 0.32, roughness: 0.38, emissive: batch.color, emissiveIntensity: 0.13 }), batch.entries.length)
    const dummy = new THREE.Object3D()
    batch.entries.forEach((entry, index) => { const delta = new THREE.Vector3().subVectors(entry.b, entry.a); dummy.position.copy(entry.a).add(entry.b).multiplyScalar(0.5); dummy.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), delta.clone().normalize()); dummy.scale.set(1, delta.length(), 1); dummy.updateMatrix(); mesh.setMatrixAt(index, dummy.matrix); hitTargets.push({ mesh, index, pipe: entry.pipe }) })
    mesh.instanceMatrix.needsUpdate = true; mesh.userData.pipeEntries = batch.entries; underground.add(mesh)
  }

  const selectedHoles = manholes.map(manholeRow).slice(0, MAX_MANHOLES)
  const shaftMat = new THREE.MeshStandardMaterial({ color: 0xa9b5be, metalness: 0.35, roughness: 0.55 })
  const coverMat = new THREE.MeshStandardMaterial({ color: 0x46515b, metalness: 0.72, roughness: 0.4 })
  const waterMat = new THREE.MeshStandardMaterial({ color: 0x2ebfe0, transparent: true, opacity: 0.72, emissive: 0x087caa, emissiveIntensity: 0.25 })
  const ringMat = new THREE.MeshBasicMaterial({ color: 0xff4d4f, transparent: true, opacity: 0.8, side: THREE.DoubleSide })
  const shafts = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.42, 0.42, 1, 10), shaftMat, selectedHoles.length)
  const covers = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.5, 0.5, 0.14, 12), coverMat, selectedHoles.length)
  const waters = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.28, 0.28, 1, 8), waterMat, selectedHoles.length)
  const dummy = new THREE.Object3D(), manholeHits = []
  selectedHoles.forEach((h, i) => {
    const pos = projection.point([num(h.lng), num(h.lat)]), depth = clamp(num(h.depth, 4), 1.5, 8)
    dummy.position.set(pos.x, -depth / 2, pos.z); dummy.scale.set(1, depth, 1); dummy.updateMatrix(); shafts.setMatrixAt(i, dummy.matrix)
    dummy.position.set(pos.x, 0.12, pos.z); dummy.scale.set(1, 1, 1); dummy.updateMatrix(); covers.setMatrixAt(i, dummy.matrix)
    dummy.position.set(pos.x, -depth * 0.38, pos.z); dummy.scale.set(1, Math.max(0.2, depth * 0.2), 1); dummy.updateMatrix(); waters.setMatrixAt(i, dummy.matrix)
    if (['missing_cover', 'damaged', '缺盖', '破损'].includes(h.status)) { const ring = new THREE.Mesh(new THREE.TorusGeometry(0.67, 0.07, 6, 18), ringMat); ring.position.set(pos.x, 0.3, pos.z); ring.userData.pulse = true; underground.add(ring) }
    manholeHits.push({ index: i, manhole: h, position: pos })
  })
  underground.add(shafts, covers, waters)

  const alerts = [...(Array.isArray(crossConnects) ? crossConnects : crossConnects?.items || []), ...(Array.isArray(sensors) ? sensors : sensors?.items || [])]
  const alertMat = new THREE.MeshBasicMaterial({ color: 0xff7a45, transparent: true, opacity: 0.82 })
  alerts.slice(0, 80).forEach(item => {
    const lng = num(item.lng ?? item.longitude), lat = num(item.lat ?? item.latitude)
    if (!lng || !lat) return
    const pos = projection.point([lng, lat]), cone = new THREE.Mesh(new THREE.ConeGeometry(0.35, 1.1, 7), alertMat)
    cone.position.set(pos.x, -pipeDepth(item.kind || 'WS') + 0.7, pos.z); cone.userData.pulse = true; underground.add(cone)
  })
  const traceRows = Array.isArray(trace) ? trace : trace?.coordinates ? [trace] : trace?.lines || []
  const traceMat = new THREE.LineBasicMaterial({ color: 0xffe66d, linewidth: 2, transparent: true, opacity: 0.98 })
  for (const row of traceRows) {
    const raw = lineRow(row), coords = raw.coords.map(c => { const p = projection.point(coord(c)); p.y = -pipeDepth(raw.kind || 'WS') - 0.03; return p })
    if (coords.length > 1) { const line = new THREE.Line(new THREE.BufferGeometry().setFromPoints(coords), traceMat); line.userData.trace = true; underground.add(line) }
  }
  const raycaster = new THREE.Raycaster(); raycaster.params.Line.threshold = 0.8
  const onClick = event => {
    const rect = engine.renderer?.domElement?.getBoundingClientRect?.() || event.currentTarget?.getBoundingClientRect?.()
    if (!rect || !engine.camera) return
    raycaster.setFromCamera(new THREE.Vector2((event.clientX - rect.left) / rect.width * 2 - 1, -(event.clientY - rect.top) / rect.height * 2 + 1), engine.camera)
    const pipeHit = raycaster.intersectObjects([...new Set(hitTargets.map(x => x.mesh))], false)[0]
    if (pipeHit?.instanceId != null) { const hit = hitTargets.find(x => x.mesh === pipeHit.object && x.index === pipeHit.instanceId); if (hit) onPickPipe?.(hit.pipe); return }
    const holeHit = raycaster.intersectObjects([shafts, covers], false)[0]
    if (holeHit?.instanceId != null) onPickManhole?.(selectedHoles[holeHit.instanceId])
  }
  const canvas = engine.renderer?.domElement
  canvas?.addEventListener('click', onClick)
  engine.setClipY?.(-0.2)
  const setShellAlpha = alpha => shell.traverse(obj => {
    if (!obj.isMesh || obj.userData.shell !== true) return
    const materials = Array.isArray(obj.material) ? obj.material : [obj.material]
    materials.forEach(m => { m.transparent = true; m.opacity = alpha; m.depthWrite = alpha > 0.98 })
  })
  setShellAlpha(shellAlpha)
  return { root, hitTargets, manholeHits, projection, setShellAlpha, updateClip: y => engine.setClipY?.(y), dispose: () => { canvas?.removeEventListener('click', onClick); scene.remove(root); root.traverse(o => { o.geometry?.dispose?.(); if (Array.isArray(o.material)) o.material.forEach(m => m.dispose?.()); else o.material?.dispose?.() }); root.clear() } }
}

export default createUndergroundNetScene
