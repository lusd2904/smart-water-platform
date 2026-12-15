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

export function buildCampusGroundAndRoads({ lowGpu = false, width = 180, depth = 140 } = {}) {
  const g = group('campus-ground-roads'); const ground = new THREE.Mesh(new THREE.BoxGeometry(width, 1.2, depth), standard(0x8d9289)); ground.position.y = -.6; ground.receiveShadow = true; g.add(ground)
  const asphalt = standard(0xffffff, .96, 0, { map: asphaltRoadTex({ lowGpu }) }); asphalt.map.repeat.set(8, 5)
  plane(g, width * .78, 13, 0, 0, asphalt, .012); plane(g, 12, depth * .72, -38, 0, asphalt, .013); plane(g, 10, depth * .72, 38, 0, asphalt, .013)
  const line = standard(0xf3edcc, .75); for (let i = 0; i < 8; i++) addBox(g, .14, .025, 7, -3.2 + i * .9, .025, -7, line)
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
  const g = group('instanced-campus-landscape'); const n = Math.max(1, Math.floor(count)), trees = new THREE.Group(); trees.name = 'tree-instances'; const trunk = new THREE.InstancedMesh(new THREE.CylinderGeometry(.16, .24, 2.2, lowGpu ? 5 : 8), standard(0x65513d), n * rows); const canopy = new THREE.InstancedMesh(new THREE.IcosahedronGeometry(1.35, lowGpu ? 0 : 1), standard(0x416b3e, .94), n * rows); const dummy = new THREE.Object3D(); let i = 0
  for (let r = 0; r < rows; r++) for (let j = 0; j < n; j++) { const x = origin[0] + j * spacing, z = origin[2] + r * 7; dummy.position.set(x, 1.1, z); dummy.updateMatrix(); trunk.setMatrixAt(i, dummy.matrix); dummy.position.set(x, 3.1, z); dummy.scale.setScalar(.8 + ((j * 7 + r * 3) % 5) * .09); dummy.updateMatrix(); canopy.setMatrixAt(i++, dummy.matrix) } trees.add(trunk, canopy); g.add(trees)
  const shrubs = new THREE.InstancedMesh(new THREE.IcosahedronGeometry(.55, lowGpu ? 0 : 1), standard(0x5c8044), lowGpu ? 24 : 56); for (let j = 0; j < shrubs.count; j++) { dummy.position.set(origin[0] + (j % 14) * 3.2, .48, origin[2] + 18 + Math.floor(j / 14) * 2); dummy.updateMatrix(); shrubs.setMatrixAt(j, dummy.matrix) } g.add(shrubs)
  const lawn = standard(0xffffff, .96, 0, { map: grassTex({ lowGpu }) }); lawn.map.repeat.set(5, 5); plane(g, 90, 76, origin[0] + 34, origin[2] + 25, lawn, .012); return g
}
export function buildBlueDosingTanks({ lowGpu = false, count = 4, radius = 2.2, height = 8, spacing = 6.2 } = {}) {
  const g = group('blue-dosing-tanks'), tankMat = standard(0x176aaf, .32, .22), steel = standard(0x788991, .35, .78), yellow = standard(0xf0bd24, .48, .35), tanks = new THREE.InstancedMesh(new THREE.CylinderGeometry(radius, radius, height, lowGpu ? 12 : 24), tankMat, count), dummy = new THREE.Object3D()
  const start = -(count - 1) * spacing / 2
  for (let i = 0; i < count; i++) { const x = start + i * spacing; dummy.position.set(x, height / 2 + .5, 0); dummy.updateMatrix(); tanks.setMatrixAt(i, dummy.matrix); const foot = new THREE.Mesh(new THREE.CylinderGeometry(radius * 1.05, radius * 1.05, .18, lowGpu ? 12 : 24), steel); foot.position.set(x, .59, 0); g.add(foot); const cone = new THREE.Mesh(new THREE.CylinderGeometry(.12, radius * .52, 1.25, lowGpu ? 10 : 18), tankMat); cone.position.set(x, .1, 0); g.add(cone); for (let k = 0; k < 4; k++) { const a = k * Math.PI / 2, leg = new THREE.Mesh(new THREE.BoxGeometry(.12, 1.2, .12), steel); leg.position.set(x + Math.cos(a) * radius * .35, .15, Math.sin(a) * radius * .35); leg.rotation.z = Math.cos(a) * -.18; leg.rotation.x = Math.sin(a) * .18; g.add(leg) } } g.add(tanks)
  const rails = new THREE.Group(); rails.name = 'yellow-maintenance-rails'; for (let i = 0; i < count; i++) { const x = start + i * spacing; const ring = new THREE.Mesh(new THREE.TorusGeometry(radius + .12, .055, 5, lowGpu ? 16 : 28), yellow); ring.rotation.x = Math.PI / 2; ring.position.set(x, height + .7, 0); rails.add(ring); for (let a = 0; a < (lowGpu ? 8 : 14); a++) { const angle = a * Math.PI * 2 / (lowGpu ? 8 : 14), post = new THREE.Mesh(new THREE.CylinderGeometry(.035, .035, 1, 5), yellow); post.position.set(x + Math.cos(angle) * (radius + .12), height + .2, Math.sin(angle) * (radius + .12)); rails.add(post) } } g.add(rails); return g
}
export function buildIndustrialHall({ lowGpu = false, width = 34, depth = 52, height = 11, roof = 'pitched', solar = true } = {}) {
  const g = group('industrial-hall'), shell = standard(0xffffff, .56, .28, { map: corrugatedSteelTex({ lowGpu }) }); shell.map.repeat.set(5, 2); const dark = standard(0x53616a, .46, .45), glass = standard(0x577c8a, .2, .18, { transparent: true, opacity: .56 })
  addBox(g, width, height, .5, 0, .4, -depth / 2, shell); addBox(g, width, height, .5, 0, .4, depth / 2, shell); addBox(g, .5, height, depth, -width / 2, .4, 0, shell); addBox(g, .5, height, depth, width / 2, .4, 0, shell)
  const louvers = new THREE.InstancedMesh(new THREE.BoxGeometry(7, .12, .16), dark, lowGpu ? 18 : 34), dummy = new THREE.Object3D(), n = louvers.count; for (let i = 0; i < n; i++) { dummy.position.set(0, 3.1 + (i % 17) * .32, depth / 2 + .29); dummy.updateMatrix(); louvers.setMatrixAt(i, dummy.matrix) } g.add(louvers)
  addBox(g, 9, .22, 4.2, 0, height + .35, depth / 2 + 2.2, shell); for (const x of [-4.2, 4.2]) addBox(g, .2, 3, .2, x, .4, depth / 2 + 3.7, dark)
  const roofGroup = new THREE.Group(); roofGroup.name = 'industrial-hall-roof'; roofGroup.userData.roof = true; roofGroup.position.y = height + .4
  if (roof === 'pitched') { const panel = addBox(roofGroup, width + .8, .32, depth / 2 + 1, 0, 0, -depth / 4, shell); panel.rotation.z = -.12; addBox(roofGroup, width + .8, .32, depth / 2 + 1, 0, 0, depth / 4, shell).rotation.z = .12 } else addBox(roofGroup, width + .8, .32, depth + .8, 0, 0, 0, shell)
  if (solar) { const solarMat = standard(0xffffff, .23, .4, { map: solarPanelTex({ lowGpu }) }); solarMat.map.repeat.set(2, 2); const panels = new THREE.InstancedMesh(new THREE.BoxGeometry(3.4, .08, 2.2), solarMat, lowGpu ? 8 : 24); for (let i = 0; i < panels.count; i++) { dummy.position.set(-width * .32 + (i % 6) * 4, .26, -depth * .32 + Math.floor(i / 6) * 4.4); dummy.rotation.z = roof === 'pitched' ? (dummy.position.z < 0 ? -.12 : .12) : 0; dummy.updateMatrix(); panels.setMatrixAt(i, dummy.matrix) } roofGroup.add(panels) }
  const fan = new THREE.InstancedMesh(new THREE.CylinderGeometry(.52, .68, .72, lowGpu ? 8 : 12), standard(0x899398, .45, .6), lowGpu ? 2 : 5); for (let i = 0; i < fan.count; i++) { dummy.position.set(-width * .32 + i * width * .16, .62, 0); dummy.updateMatrix(); fan.setMatrixAt(i, dummy.matrix) } roofGroup.add(fan); const cooling = new THREE.Mesh(new THREE.BoxGeometry(2.8, 1.5, 2.4), standard(0xd4d7d1)); cooling.position.set(width * .3, .75, 0); roofGroup.add(cooling); g.add(roofGroup); g.userData.roof = roofGroup; return g
}
