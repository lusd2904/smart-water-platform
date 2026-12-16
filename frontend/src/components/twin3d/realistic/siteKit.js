import * as THREE from 'three'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import { asphaltRoadTex, concreteWallTex, grassTex, crosswalkTex, parkingLotTex, corrugatedSteelTex, solarPanelTex } from './textures.js'

const mat = (color, extra = {}) => new THREE.MeshStandardMaterial({ color, roughness: .75, ...extra })
function group(name) { const g = new THREE.Group(); g.name = name; return g }
function addBox(g, w, h, d, x, y, z, material, rotY = 0) { const m = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), material); m.position.set(x, y + h / 2, z); m.rotation.y = rotY; m.castShadow = true; m.receiveShadow = true; g.add(m); return m }
function finishBatch(g, entries) {
  const byMat = new Map()
  for (const [geometry, material, pos, scale, rotation] of entries) { const clone = geometry.clone(); const q = new THREE.Quaternion().setFromEuler(rotation || new THREE.Euler()); const matrix = new THREE.Matrix4().compose(new THREE.Vector3(...pos), q, new THREE.Vector3(...(scale || [1, 1, 1]))); clone.applyMatrix4(matrix); if (!byMat.has(material)) byMat.set(material, []); byMat.get(material).push(clone) }
  for (const [material, geometries] of byMat) { const merged = mergeGeometries(geometries, false); geometries.forEach(x => x.dispose()); if (!merged) continue; const mesh = new THREE.Mesh(merged, material); mesh.castShadow = mesh.receiveShadow = true; g.add(mesh) }
  return g
}
function plane(g, w, d, x, z, material, y = .015) { const m = new THREE.Mesh(new THREE.PlaneGeometry(w, d), material); m.rotation.x = -Math.PI / 2; m.position.set(x, y, z); m.receiveShadow = true; g.add(m); return m }
function standard(color, roughness = .7, metalness = .05, extra = {}) { return new THREE.MeshStandardMaterial({ color, roughness, metalness, ...extra }) }
function t293d06InstanceBatch(parent, name, geometry, material, transforms) {
  if (!transforms.length) { geometry.dispose(); return null }
  const mesh = new THREE.InstancedMesh(geometry, material, transforms.length), dummy = new THREE.Object3D()
  mesh.name = name; mesh.castShadow = true; mesh.receiveShadow = true
  transforms.forEach((t, i) => {
    dummy.position.set(t[0], t[1], t[2]); dummy.rotation.set(t[6] || 0, t[7] || 0, t[8] || 0); dummy.scale.set(t[3] ?? 1, t[4] ?? 1, t[5] ?? 1); dummy.updateMatrix(); mesh.setMatrixAt(i, dummy.matrix)
  })
  mesh.instanceMatrix.needsUpdate = true; parent.add(mesh); return mesh
}
function t293d06BoxBatch(parent, name, material, transforms) { return t293d06InstanceBatch(parent, name, new THREE.BoxGeometry(1, 1, 1), material, transforms) }
function t293d06PushBox(list, x, y, z, w, h, d, rx = 0, ry = 0, rz = 0) { list.push([x, y, z, w, h, d, rx, ry, rz]) }

export function buildCampusGroundAndRoads({ lowGpu = false, width = 180, depth = 140 } = {}) {
  const g = group('campus-ground-roads'); const ground = new THREE.Mesh(new THREE.BoxGeometry(width, 1.2, depth), standard(0x162c42)); ground.position.y = -.6; ground.receiveShadow = true; g.add(ground)
  const asphalt = standard(0xffffff, .96, 0, { map: asphaltRoadTex({ lowGpu }) }); asphalt.map.repeat.set(8, 5)
  plane(g, width * .78, 13, 0, 0, asphalt, .012); plane(g, 12, depth * .72, -38, 0, asphalt, .013); plane(g, 10, depth * .72, 38, 0, asphalt, .013)
  const line = standard(0x7dd3fc, .75); for (let i = 0; i < 8; i++) addBox(g, .14, .025, 7, -3.2 + i * .9, .025, -7, line)
  const parking = standard(0xffffff, .75, 0, { map: parkingLotTex({ lowGpu }) }); parking.map.repeat.set(1, 1); plane(g, 22, 14, 54, -18, parking, .025)
  const cross = standard(0xffffff, .9, 0, { map: crosswalkTex({ lowGpu }) }); const cw = plane(g, 12, 3.2, 0, 11, cross, .03); cw.material.map.repeat.set(1, 1)
  const poleMat = standard(0x70787b, .34, .7), lampMat = new THREE.MeshStandardMaterial({ color: 0xffedc1, emissive: 0xffd889, emissiveIntensity: .18 })
  const count = lowGpu ? 8 : 16, poles = new THREE.InstancedMesh(new THREE.CylinderGeometry(.07, .1, 6.5, lowGpu ? 6 : 10), poleMat, count), dummy = new THREE.Object3D()
  for (let i = 0; i < count; i++) { const x = i < count / 2 ? -38 : 38, z = -48 + (i % (count / 2)) * 19; dummy.position.set(x, 3.25, z); dummy.updateMatrix(); poles.setMatrixAt(i, dummy.matrix) } g.add(poles)
  const heads = new THREE.InstancedMesh(new THREE.BoxGeometry(.65, .16, .3), lampMat, count); for (let i = 0; i < count; i++) { const x = i < count / 2 ? -38 : 38, z = -48 + (i % (count / 2)) * 19; dummy.position.set(x, 6.55, z); dummy.updateMatrix(); heads.setMatrixAt(i, dummy.matrix) } g.add(heads); return g
}
export function buildCampusGateAndFence({ lowGpu = false, width = 96 } = {}) {
  const g = group('campus-gate-fence'), concrete = standard(0xffffff, .93, 0, { map: concreteWallTex({ lowGpu }) }); concrete.map.repeat.set(5, 1)
  addBox(g, width, 2.1, .55, 0, 0, -28, concrete); addBox(g, 24, 1.8, .35, -31, 0, -28.35, standard(0x8d9899)); addBox(g, 24, 1.8, .35, 31, 0, -28.35, standard(0x8d9899))
  const gate = new THREE.Group(); gate.name = 'electric-sliding-gate'; const gateMat = standard(0x9aa8aa, .42, .56); addBox(gate, 16, 1.75, .12, 0, .12, 0, gateMat); const bars = new THREE.InstancedMesh(new THREE.BoxGeometry(.055, 1.62, .08), standard(0x526166, .4, .7), lowGpu ? 40 : 72), dummy = new THREE.Object3D(), n = lowGpu ? 40 : 72; for (let i = 0; i < n; i++) { dummy.position.set(-7.7 + i * 15.4 / (n - 1), 1.02, -.08); dummy.updateMatrix(); bars.setMatrixAt(i, dummy.matrix) } gate.add(bars); gate.position.set(0, 0, -27.7); g.add(gate); gate.userData.slidingGate = true
  const boothMat = standard(0xe2dfd1), glass = standard(0x9ab7c1, .18, .2, { transparent: true, opacity: .5 }); addBox(g, 4.4, 2.8, 3.6, 22, 0, -22, boothMat); addBox(g, 3.65, 1.25, .05, 22.35, 1.1, -20.16, glass); return g
}
export function buildInstancedTrees({ lowGpu = false, rows = 2, count = 18, spacing = 5, origin = [-58, 0, -48] } = {}) {
  const g = group('instanced-campus-landscape'), treeCount = Math.max(1, Math.floor(count * (lowGpu ? .58 : 1))), rowCount = Math.max(1, Math.floor(rows * (lowGpu ? .65 : 1))), total = treeCount * rowCount
  const trees = new THREE.Group(); trees.name = 'multi-layer-tree-instances'; const dummy = new THREE.Object3D(), trunkGeo = new THREE.CylinderGeometry(.16, .24, 2.4, lowGpu ? 5 : 9)
  const trunk = new THREE.InstancedMesh(trunkGeo, standard(0x364754), total), coneGeo = new THREE.ConeGeometry(1, 1, lowGpu ? 6 : 10), broadGeo = new THREE.IcosahedronGeometry(1, 0)
  const coniferIndices = [], broadleafIndices = []
  for (let r = 0; r < rowCount; r++) for (let j = 0; j < treeCount; j++) {
    const i = r * treeCount + j, x = origin[0] + j * spacing, z = origin[2] + r * 7, style = (j * 5 + r * 3) % 3
    dummy.position.set(x, 1.2, z); dummy.scale.setScalar(.88 + (i % 4) * .055); dummy.updateMatrix(); trunk.setMatrixAt(i, dummy.matrix)
    ;(style === 0 ? coniferIndices : broadleafIndices).push([x, z, .86 + (i % 5) * .055])
  }
  trunk.instanceMatrix.needsUpdate = true; trees.add(trunk)
  const conifer = new THREE.InstancedMesh(coneGeo, standard(0x184754, .92), coniferIndices.length * 3), broadleaf = new THREE.InstancedMesh(broadGeo, standard(0x205561, .92), broadleafIndices.length * 3)
  let ci = 0, bi = 0
  for (const [x, z, s] of coniferIndices) for (const [height, width, y] of [[1.8, 2.35, 2.55], [1.7, 1.85, 3.55], [1.55, 1.38, 4.48]]) { dummy.position.set(x, y, z); dummy.scale.set(width * s, height * s, width * s); dummy.updateMatrix(); conifer.setMatrixAt(ci++, dummy.matrix) }
  for (const [x, z, s] of broadleafIndices) for (const [dx, dy, dz, scale] of [[0, 3.4, 0, 1.14], [-.72, 3.12, .06, .78], [.7, 3.18, -.05, .82]]) { dummy.position.set(x + dx * s, dy * s, z + dz * s); dummy.scale.setScalar(scale * s); dummy.updateMatrix(); broadleaf.setMatrixAt(bi++, dummy.matrix) }
  conifer.instanceMatrix.needsUpdate = broadleaf.instanceMatrix.needsUpdate = true; trees.add(conifer, broadleaf); g.add(trees)
  const shrubs = new THREE.InstancedMesh(new THREE.IcosahedronGeometry(.48, lowGpu ? 0 : 1), standard(0x255f6b), lowGpu ? 14 : 32)
  for (let j = 0; j < shrubs.count; j++) { const x = origin[0] + (j % 14) * 3.2, z = origin[2] + 18 + Math.floor(j / 14) * 2.2; dummy.position.set(x, .43, z); dummy.scale.set(1, .8 + (j % 3) * .08, 1); dummy.updateMatrix(); shrubs.setMatrixAt(j, dummy.matrix) } shrubs.instanceMatrix.needsUpdate = true; g.add(shrubs)
  const lawn = standard(0xffffff, .96, 0, { map: grassTex({ lowGpu }) }); lawn.map.repeat.set(5, 5); plane(g, 90, 76, origin[0] + 34, origin[2] + 25, lawn, .012); return g
}
export function buildBlueDosingTanks({ lowGpu = false, count = 4, radius = 2.2, height = 8, spacing = 6.2 } = {}) {
  const n = Math.max(1, Math.floor(count)), g = group('blue-dosing-tanks'), tankMat = standard(0x176aaf, .32, .22), steel = standard(0x788991, .35, .78), yellow = standard(0xf0bd24, .48, .35), concrete = standard(0x777d7c, .92), gauge = standard(0x9be5ef, .24, .25, { transparent: true, opacity: .72 })
  const start = -(n - 1) * spacing / 2, seg = lowGpu ? 12 : 24, centers = Array.from({ length: n }, (_, i) => start + i * spacing), bundW = (n - 1) * spacing + radius * 2 + 2.8, bundD = radius * 2 + 2.6
  const floor = new THREE.Mesh(new THREE.BoxGeometry(bundW, .28, bundD), concrete); floor.position.set(0, .1, 0); floor.receiveShadow = true; g.add(floor)
  const bundWalls = []; t293d06PushBox(bundWalls, 0, .43, -bundD / 2, bundW, .62, .32); t293d06PushBox(bundWalls, 0, .43, bundD / 2, bundW, .62, .32); t293d06PushBox(bundWalls, -bundW / 2, .43, 0, .32, .62, bundD); t293d06PushBox(bundWalls, bundW / 2, .43, 0, .32, .62, bundD); t293d06BoxBatch(g, 'chemical-containment-curb', concrete, bundWalls)
  const tankPoses = centers.map(x => [x, .72 + height / 2, 0, 1, 1, 1]), basePoses = centers.map(x => [x, .7, 0, 1, 1, 1]), roofPoses = centers.map(x => [x, .72 + height, 0, 1, 1, 1])
  t293d06InstanceBatch(g, 'vertical-chemical-tank-shells', new THREE.CylinderGeometry(radius, radius, height, seg, 1), tankMat, tankPoses)
  t293d06InstanceBatch(g, 'tank-conical-bottoms', new THREE.CylinderGeometry(radius, radius * .5, .7, seg, 1), tankMat, centers.map(x => [x, .42, 0, 1, 1, 1]))
  t293d06InstanceBatch(g, 'tank-foundation-rings', new THREE.CylinderGeometry(radius * 1.08, radius * 1.08, .2, seg), steel, basePoses)
  t293d06InstanceBatch(g, 'domed-tank-roofs', new THREE.SphereGeometry(radius, lowGpu ? 12 : 18, lowGpu ? 6 : 8, 0, Math.PI * 2, 0, Math.PI / 2), tankMat, roofPoses.map(p => [p[0], p[1], p[2], 1, .22, 1]))
  const platform = new THREE.InstancedMesh(new THREE.TorusGeometry(radius + .35, .045, 4, lowGpu ? 16 : 26), yellow, n * 2); platform.name = 'tank-top-railing-rings'; platform.castShadow = true
  const posts = [], ladderSides = [], ladderRungs = [], levelGlass = [], levelFrames = [], valves = []
  for (let i = 0; i < n; i++) {
    const x = centers[i]; for (let ring = 0; ring < 2; ring++) { const y = .72 + height + (ring === 0 ? 1.1 : .55), index = i * 2 + ring, dummy = new THREE.Object3D(); dummy.position.set(x, y, 0); dummy.rotation.x = Math.PI / 2; dummy.updateMatrix(); platform.setMatrixAt(index, dummy.matrix) }
    const railSegments = lowGpu ? 8 : 14; for (let k = 0; k < railSegments; k++) { const a = k * Math.PI * 2 / railSegments; posts.push([x + Math.cos(a) * (radius + .35), .72 + height + .55, Math.sin(a) * (radius + .35), .07, 1.1, .07, 0, 0, 0]) }
    const ladderZ = radius + .15; for (const side of [-.24, .24]) ladderSides.push([x + side, (.72 + height) / 2, ladderZ, .07, height + .35, .07, 0, 0, 0])
    const rungCount = lowGpu ? 6 : 12; for (let r = 0; r < rungCount; r++) ladderRungs.push([x, .9 + (height - .45) * r / Math.max(1, rungCount - 1), ladderZ, .56, .045, .05, 0, 0, 0])
    levelGlass.push([x + radius + .14, .72 + height * .43, 0, 1, 1, 1]); levelFrames.push([x + radius + .14, .72 + height * .43, 0, 1, 1, 1]); valves.push([x + radius + .14, .88, 0, 1, 1, 1])
  }
  platform.instanceMatrix.needsUpdate = true; g.add(platform)
  t293d06InstanceBatch(g, 'tank-top-maintenance-platforms', new THREE.RingGeometry(radius + .05, radius + .5, lowGpu ? 16 : 26), steel, centers.map(x => [x, .72 + height, 0, 1, 1, 1, -Math.PI / 2, 0, 0]))
  t293d06BoxBatch(g, 'yellow-tank-guardrail-posts', yellow, posts); t293d06BoxBatch(g, 'tank-ladder-stringers', steel, ladderSides); t293d06BoxBatch(g, 'tank-ladder-rungs', steel, ladderRungs)
  t293d06InstanceBatch(g, 'tank-level-sight-glass', new THREE.CylinderGeometry(.055, .055, height * .73, lowGpu ? 6 : 10), gauge, levelGlass.map(p => [p[0], p[1], p[2], 1, 1, 1]))
  t293d06BoxBatch(g, 'level-gauge-protectors', steel, levelFrames.map(p => [p[0] + .09, p[1], p[2] + .07, .055, height * .78, .055]))
  t293d06InstanceBatch(g, 'level-gauge-valves', new THREE.SphereGeometry(.14, lowGpu ? 6 : 10, lowGpu ? 4 : 6), yellow, valves.map(p => [p[0], p[1], p[2], 1, .7, 1]))
  const pumps = group('packaged-dosing-pump-room'), roomMat = standard(0xd6d8d0, .78), roomDark = standard(0x4d626a, .56, .45), pumpMat = standard(0x5a8291, .36, .68)
  pumps.position.set(bundW / 2 + 4.4, 0, 0)
  addBox(pumps, 8.4, .25, 6.4, 0, 0, 0, concrete)
  addBox(pumps, 8.4, 3.3, .18, 0, .25, -3.1, roomMat); for (const x of [-4.1, 4.1]) addBox(pumps, .18, 3.3, 6.4, x, .25, 0, roomMat)
  const t293d06PumpRoof = addBox(pumps, 8.8, .22, 6.8, 0, 3.58, 0, steel); t293d06PumpRoof.userData.roof = true
  addBox(pumps, 1.8, 2.6, .12, -3, .25, 3.26, roomDark); for (const x of [-4.1, 4.1]) addBox(pumps, .18, 3.3, .18, x, .25, 3.1, steel)
  const louverBars = []; for (let y = 1.05; y <= 2.55; y += .24) t293d06PushBox(louverBars, -3, y, 3.35, 1.5, .055, .08); t293d06BoxBatch(pumps, 'pump-room-door-louvers', steel, louverBars)
  for (const x of [-2.1, 0, 2.1]) { addBox(pumps, 1.4, .2, 1, x, .32, -1.2, steel); const pump = new THREE.Mesh(new THREE.CylinderGeometry(.42, .48, .8, lowGpu ? 8 : 12), pumpMat); pump.rotation.z = Math.PI / 2; pump.position.set(x, 1.05, -1.2); pumps.add(pump); const motor = new THREE.Mesh(new THREE.CylinderGeometry(.27, .27, .9, lowGpu ? 8 : 12), steel); motor.rotation.z = Math.PI / 2; motor.position.set(x + .75, 1.05, -1.2); pumps.add(motor) }
  const header = new THREE.Mesh(new THREE.CylinderGeometry(.12, .12, 7, lowGpu ? 8 : 12), gauge); header.rotation.z = Math.PI / 2; header.position.set(0, 2.45, -2.4); pumps.add(header); g.add(pumps); return g
}
export function buildIndustrialHall({ lowGpu = false, width = 34, depth = 52, height = 11, roof = 'pitched', solar = true } = {}) {
  const g = group('industrial-hall'), shell = standard(0xffffff, .56, .28, { map: corrugatedSteelTex({ lowGpu }) }); shell.map.repeat.set(5, 2); const dark = standard(0x53616a, .46, .45), glass = standard(0x577c8a, .2, .18, { transparent: true, opacity: .56 }), frame = standard(0x536771, .4, .6), dummy = new THREE.Object3D()
  const walls = []; t293d06PushBox(walls, 0, height / 2 + .4, -depth / 2, width, height, .5); t293d06PushBox(walls, 0, height / 2 + .4, depth / 2, width, height, .5); t293d06PushBox(walls, -width / 2, height / 2 + .4, 0, .5, height, depth); t293d06PushBox(walls, width / 2, height / 2 + .4, 0, .5, height, depth); t293d06BoxBatch(g, 'industrial-hall-wall-shell', shell, walls)
  const louvers = new THREE.InstancedMesh(new THREE.BoxGeometry(Math.min(7, width * .22), .08, .16), dark, lowGpu ? 12 : 24); louvers.name = 'industrial-hall-intake-louvers'
  for (let i = 0; i < louvers.count; i++) { dummy.position.set(i < 12 ? -width * .3 : width * .3, 1 + (i % 12) * .18, depth / 2 + .29); dummy.updateMatrix(); louvers.setMatrixAt(i, dummy.matrix) } louvers.instanceMatrix.needsUpdate = true; g.add(louvers)
  const panes = [], frames = [], windowRows = lowGpu ? 1 : 2, bays = lowGpu ? 4 : 7
  for (const side of [-1, 1]) for (let i = 0; i < bays; i++) { const z = -depth * .34 + i * (depth * .68 / Math.max(1, bays - 1)); const x = side * (width / 2 + .28); for (let r = 0; r < windowRows; r++) { const y = height * .48 + r * height * .2; t293d06PushBox(panes, x, y, z, .07, 1.25, Math.min(4.6, depth / bays * .76)); for (const dy of [-.68, .68]) t293d06PushBox(frames, x + side * .06, y + dy, z, .11, .09, Math.min(4.8, depth / bays * .8)); for (const dz of [-Math.min(2.4, depth / bays * .4), Math.min(2.4, depth / bays * .4)]) t293d06PushBox(frames, x + side * .06, y, z + dz, .11, 1.45, .09) } }
  t293d06BoxBatch(g, 'industrial-hall-window-band', glass, panes); t293d06BoxBatch(g, 'industrial-hall-window-frames', frame, frames)
  const t293d06Parapet = []
  t293d06PushBox(t293d06Parapet, 0, height + 1, -depth / 2, width, .55, .25); t293d06PushBox(t293d06Parapet, 0, height + 1, depth / 2, width, .55, .25)
  for (const t293d06Side of [-1, 1]) t293d06PushBox(t293d06Parapet, t293d06Side * width / 2, height + 1, 0, .25, .55, depth)
  t293d06BoxBatch(g, 'hall-raised-parapet', shell, t293d06Parapet)
  const caps = []; t293d06PushBox(caps, 0, height + 1.28, -depth / 2, width + 1.2, .32, .32); t293d06PushBox(caps, 0, height + 1.28, depth / 2, width + 1.2, .32, .32); t293d06PushBox(caps, -width / 2, height + 1.28, 0, .32, .32, depth + .8); t293d06PushBox(caps, width / 2, height + 1.28, 0, .32, .32, depth + .8); t293d06BoxBatch(g, 'hall-parapet-cap', standard(0xc4c9c6, .58, .25), caps)
  addBox(g, 9, .22, 4.2, 0, 3.5, depth / 2 + 2.2, shell).name = 'hall-service-canopy'; for (const x of [-4.2, 4.2]) addBox(g, .2, 3.5, .2, x, 0, depth / 2 + 3.7, dark)
  const roofGroup = new THREE.Group(); roofGroup.name = 'industrial-hall-roof'; roofGroup.userData.roof = true; roofGroup.position.y = height + .4
  const t293d06Pitch = roof === 'pitched' ? .12 : 0, t293d06Rise = Math.tan(t293d06Pitch) * width / 4
  if (roof === 'pitched') {
    const left = addBox(roofGroup, width / 2 + .8, .32, depth + .8, -width / 4, t293d06Rise, 0, shell); left.rotation.z = .12
    const right = addBox(roofGroup, width / 2 + .8, .32, depth + .8, width / 4, t293d06Rise, 0, shell); right.rotation.z = -.12
  } else addBox(roofGroup, width + .8, .32, depth + .8, 0, 0, 0, shell)
  if (solar) {
    // Each array stays inside the roof for both compact laboratories and large halls.
    const solarMat = standard(0xffffff, .23, .4, { map: solarPanelTex({ lowGpu }) }); solarMat.map.repeat.set(2, 2)
    const t293d06Cols = Math.max(1, Math.min(lowGpu ? 2 : 3, Math.floor((width / 2 - 2) / 4))), t293d06Rows = Math.max(1, Math.min(lowGpu ? 2 : 4, Math.floor((depth - 1) / 3.2)))
    const panels = new THREE.InstancedMesh(new THREE.BoxGeometry(3.4, .08, 2.2), solarMat, t293d06Cols * t293d06Rows * 2), supports = []
    panels.name = 'roof-solar-array'
    for (let i = 0; i < panels.count; i++) {
      const side = i % 2 ? 1 : -1, col = Math.floor(i / 2) % t293d06Cols, row = Math.floor(i / (2 * t293d06Cols)), x = side * (2.5 + col * 4), z = -(t293d06Rows - 1) * 1.6 + row * 3.2
      const t293d06RoofY = Math.tan(t293d06Pitch) * (width / 2 - Math.abs(x)), t293d06Tilt = roof === 'pitched' ? 0 : -.18
      dummy.position.set(x, t293d06RoofY + .65, z); dummy.rotation.set(t293d06Tilt, 0, -side * t293d06Pitch); dummy.updateMatrix(); panels.setMatrixAt(i, dummy.matrix)
      for (const t293d06Dz of [-.9, .9]) {
        const t293d06SupportH = .65 - t293d06Dz * Math.sin(t293d06Tilt)
        t293d06PushBox(supports, x, t293d06RoofY + t293d06SupportH / 2, z + t293d06Dz, 2.8, t293d06SupportH, .065)
      }
    }
    panels.castShadow = true; panels.instanceMatrix.needsUpdate = true; roofGroup.add(panels); t293d06BoxBatch(roofGroup, 'solar-array-inclined-brackets', frame, supports)
  }
  const fanBases = [], fanNecks = [], fanCaps = [], fanCount = lowGpu ? 2 : 5
  for (let i = 0; i < fanCount; i++) { const x = -width * .32 + i * width * .16; const t293d06FanY = Math.tan(t293d06Pitch) * (width / 2 - Math.abs(x)); t293d06PushBox(fanBases, x, t293d06FanY + .4, depth * .4, 1.7, .22, 1.7); fanNecks.push([x, t293d06FanY + .8, depth * .4, 1, 1, 1]); fanCaps.push([x, t293d06FanY + 1.21, depth * .4, 1, 1, 1]) }
  t293d06BoxBatch(roofGroup, 'roof-vent-curbs', frame, fanBases); t293d06InstanceBatch(roofGroup, 'roof-ventilator-necks', new THREE.CylinderGeometry(.52, .68, .72, lowGpu ? 8 : 12), standard(0x899398, .45, .6), fanNecks); t293d06InstanceBatch(roofGroup, 'roof-ventilator-caps', new THREE.CylinderGeometry(.78, .78, .12, lowGpu ? 8 : 14), dark, fanCaps)
  const fanSlats = []; for (let i = 0; i < fanCount; i++) { const x = -width * .32 + i * width * .16; for (let k = 0; k < (lowGpu ? 3 : 5); k++) t293d06PushBox(fanSlats, x, Math.tan(t293d06Pitch) * (width / 2 - Math.abs(x)) + 1.1, depth * .4, 1.25, .055, .08, 0, k * Math.PI / (lowGpu ? 3 : 5), 0) } t293d06BoxBatch(roofGroup, 'roof-fan-guards', frame, fanSlats)
  const cooling = new THREE.Mesh(new THREE.BoxGeometry(2.8, 1.5, 2.4), standard(0xd4d7d1)); cooling.name = 'roof-hvac-unit'; cooling.position.set(0, Math.tan(t293d06Pitch) * width / 2 + 1.07, 0); roofGroup.add(cooling); for (const x of [-.7, .7]) { const grille = new THREE.Mesh(new THREE.CylinderGeometry(.48, .48, .035, lowGpu ? 8 : 14), dark); grille.position.set(x, Math.tan(t293d06Pitch) * width / 2 + 1.84, 0); roofGroup.add(grille) } g.add(roofGroup); g.userData.roof = roofGroup; return g
}
