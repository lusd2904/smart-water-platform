import * as THREE from 'three'
import { PartBuilder } from '../../../wwtp/twin3d/core/builder.js'
import { M as BASE_M } from '../../../wwtp/twin3d/core/materials.js'
import { P } from '../../../wwtp/twin3d/core/palette.js'

const clamp = THREE.MathUtils.clamp
const V = (x, y, z) => new THREE.Vector3(x, y, z)

/** 城市道路—雨污管网—拍门排口—受纳河道实景剖面。 */
export function buildPipeRiver(opts = {}) {
  const group = new THREE.Group()
  group.name = 'disp_pipe_river'
  group.userData.size = { w: 30, d: 17, h: 10 }
  const lowGpu = !!opts.lowGpu
  const mat = Object.fromEntries(Object.entries(BASE_M).map(([key, value]) => [key, value.clone()]))
  const make = (color, opacity = 1, extra = {}) => new THREE.MeshStandardMaterial({ color, roughness: .55, metalness: .1, transparent: opacity < 1, opacity, depthWrite: opacity >= 1, ...extra })
  const replaceMat = (key, value) => { mat[key]?.dispose?.(); mat[key] = value }
  replaceMat('soilUpper', make(0x9c825e, .48)); replaceMat('soilLower', make(0x68746c, .42))
  replaceMat('rainShell', make(0x35c6d8, .34, { metalness: .3, side: THREE.DoubleSide }))
  replaceMat('sewerShell', make(0xe69a54, .34, { metalness: .28, side: THREE.DoubleSide }))
  replaceMat('rainWater', make(0x24c6df, .82, { emissive: 0x075c70, emissiveIntensity: .25 }))
  replaceMat('sewerWater', make(0xb96a36, .9, { emissive: 0x49200b, emissiveIntensity: .15 }))
  replaceMat('river', make(0x268eaa, .86, { metalness: .18, roughness: .2, side: THREE.DoubleSide }))
  replaceMat('plumeA', make(0x8c7650, .36, { side: THREE.DoubleSide, depthWrite: false }))
  replaceMat('plumeB', make(0xb28452, .25, { side: THREE.DoubleSide, depthWrite: false }))
  replaceMat('plumeC', make(0x6e7960, .18, { side: THREE.DoubleSide, depthWrite: false }))
  replaceMat('alarm', make(P.fault, .5, { emissive: P.fault, emissiveIntensity: 1.15, side: THREE.DoubleSide, depthWrite: false }))
  const staticParts = new PartBuilder()
  const box = (w, h, d, x, y, z, material, ry = 0) => staticParts.box(w, h, d, x, y, z, material, ry)
  const cyl = (r, h, x, y, z, material, seg = lowGpu ? 10 : 16, rx = 0, ry = 0, rz = 0) => staticParts.cyl(r, h, x, y, z, material, seg, rx, ry, rz)
  const addMesh = (geometry, material, position, rotation) => {
    const mesh = new THREE.Mesh(geometry, material); mesh.position.copy(position)
    if (rotation) mesh.rotation.set(...rotation); group.add(mesh); return mesh
  }
  const cylX = (radius, length, material, x, y, z, segments = lowGpu ? 16 : 24) => addMesh(new THREE.CylinderGeometry(radius, radius, length, segments, 1, true), material, V(x, y, z), [0, 0, Math.PI / 2])

  // Street, sidewalks, curb, lane markings and storm inlets.
  box(9.8, .18, 13.8, -10.1, 2.48, 0, mat.asphalt)
  box(2.6, .28, 13.8, -10.1, 2.28, -8.15, mat.concreteLight)
  box(2.6, .28, 13.8, -10.1, 2.28, 8.15, mat.concreteLight)
  box(.22, .32, 13.8, -10.1, 2.3, -6.76, mat.concreteTop); box(.22, .32, 13.8, -10.1, 2.3, 6.76, mat.concreteTop)
  for (let z = -4.5; z <= 4.6; z += 3) box(.12, .025, 1.4, -10.1, 2.59, z, mat.white)
  for (let i = 0; i < 7; i++) box(.26, .035, 2.25, -10.1, 2.6, -5.7 + i * .43, mat.white)
  // curb drains with grate bars
  for (const z of [-5.8, -1.8, 2.2, 5.8]) {
    box(.9, .07, .52, -5.18, 2.52, z, mat.grating)
    for (let j = 0; j < 4; j++) box(.76, .035, .035, -5.18, 2.57, z - .19 + j * .12, mat.graphite)
  }
  // Small translucent street blocks behind the road.
  for (const [x, z, w, d, h] of [[-13.8, -4.3, 2.1, 3.5, 4.4], [-13.8, .2, 2.3, 3.4, 5.7], [-13.8, 4.7, 2.0, 3.2, 3.8]]) {
    box(w, h, d, x, 2.68, z, mat.glassTint); box(w + .12, .18, d + .12, x, 2.68 + h, z, mat.roof)
    for (let row = 0; row < 3; row++) box(.035, .3, d * .72, x + w * .19, 3.1 + row * .75, z, mat.white)
  }
  // Tree trunks and foliage are instanced to keep the draw count low.
  const treeTrunk = new THREE.InstancedMesh(new THREE.CylinderGeometry(.13, .2, 1.7, lowGpu ? 6 : 9), mat.cartonDark, 5)
  const treeCrown = new THREE.InstancedMesh(new THREE.IcosahedronGeometry(.78, lowGpu ? 0 : 1), mat.grass, 5)
  const dummy = new THREE.Object3D()
  for (let i = 0; i < 5; i++) { const z = -5 + i * 2.5; dummy.position.set(-7.45, 3.35, z); dummy.scale.set(1, 1, 1); dummy.updateMatrix(); treeTrunk.setMatrixAt(i, dummy.matrix); dummy.position.set(-7.45, 4.45, z); dummy.scale.set(1, .92, 1); dummy.updateMatrix(); treeCrown.setMatrixAt(i, dummy.matrix) }
  group.add(treeTrunk, treeCrown)
  // Street lamps
  for (const z of [-4.5, .5, 4.8]) { cyl(.055, 3.3, -6.8, 4.0, z, mat.steel, 8); box(.7, .1, .15, -7.12, 5.58, z, mat.yellow) }
  for (const z of [-4.5, .5, 4.8]) {
    box(.1, .24, .12, -7.48, 2.62, z, mat.steel)
    box(.06, .08, .65, -7.25, 5.58, z, mat.white)
  }

  // Cutaway soil strata and an exposed cross-section face.
  box(30, 2.7, 17, 0, .83, 0, mat.soilUpper)
  box(30, 3.1, 17, 0, -2.07, 0, mat.soilLower)
  box(30, .08, 17, 0, -.61, 0, mat.sand)
  // Cross-section front window: an unobtrusive translucent soil cutaway.
  const cutaway = addMesh(new THREE.BoxGeometry(29.8, 5.75, .12), make(0xc7a77d, .12, { side: THREE.DoubleSide, depthWrite: false }), V(0, -.47, 8.48))
  cutaway.userData.cutaway = true
  // Dual trunk mains run from the urban side toward the river.
  const pipeY = -2.0, rainZ = -1.25, sewerZ = 1.35, pipeR = .68
  cylX(pipeR, 24, mat.rainShell, -.3, pipeY, rainZ)
  cylX(pipeR, 24, mat.sewerShell, -.3, pipeY, sewerZ)
  // Compact flange collars and bolt heads mark service joints on both trunk mains.
  for (const x of [-8.8, -1.7, 5.4]) for (const z of [rainZ, sewerZ]) {
    cyl(.74, .09, x, pipeY, z, mat.stainless, 12, 0, 0, Math.PI / 2)
    for (let bolt = 0; bolt < 8; bolt++) {
      const a = bolt * Math.PI / 4
      box(.055, .055, .055, x, pipeY + Math.cos(a) * .61, z + Math.sin(a) * .61, mat.chrome)
    }
  }
  // Two lateral branches join the rain main from curb inlets and a building drain.
  cyl(.19, 2.45, -5.18, .12, rainZ, mat.rainShell, 10)
  cyl(.15, 2.1, -13.2, -1.05, sewerZ, mat.sewerShell, 10, 0, 0, Math.PI / 2)
  const rainFill = addMesh(new THREE.CylinderGeometry(pipeR * .77, pipeR * .77, 24, lowGpu ? 14 : 20), mat.rainWater, V(-.3, pipeY - pipeR * .36, rainZ), [0, 0, Math.PI / 2])
  const sewerFill = addMesh(new THREE.CylinderGeometry(pipeR * .7, pipeR * .7, 24, lowGpu ? 14 : 20), mat.sewerWater, V(-.3, pipeY - pipeR * .43, sewerZ), [0, 0, Math.PI / 2])
  rainFill.userData.fillMesh = true; sewerFill.userData.fillMesh = true
  // Five concrete inspection chambers, covers, ladders and short risers.
  const manholes = []
  for (const x of [-9.1, -4.2, .7, 5.0]) {
    // The front section stays open so the ladder, pipe branches and flow remain visible.
    box(.16, 2.0, .16, x - .48, .45, .05, mat.concreteLight)
    box(.16, 2.0, .16, x + .48, .45, .05, mat.concreteLight)
    box(.16, 2.0, .8, x, .45, -.27, mat.concreteLight)
    box(.16, 2.0, .8, x, .45, .37, mat.concreteLight)
    box(1.28, .2, 1.0, x, 2.45, .05, mat.concreteLight)
    cyl(.52, .12, x, 2.61, .05, mat.graphite, 16); cyl(.39, .08, x, 2.71, .05, mat.steel, 16)
    for (let rung = 0; rung < 5; rung++) box(.85, .045, .055, x + .43, -2.25 + rung * .52, -.2, mat.chrome)
    for (const z of [rainZ, sewerZ]) {
      cyl(.16, 1.45, x, -1.16, z, z === rainZ ? mat.rainShell : mat.sewerShell, 10)
    }
    const halo = addMesh(new THREE.TorusGeometry(.8, .045, 6, lowGpu ? 14 : 24), mat.alarm, V(x, 2.82, .05), [Math.PI / 2, 0, 0]); halo.visible = false; manholes.push(halo)
  }
  // Raised cover ribs remain visible above each inspection chamber.
  for (const x of [-9.1, -4.2, .7, 5.0]) {
    for (let rib = 0; rib < 5; rib++) box(.68, .025, .035, x, 2.76, -.2 + rib * .12, mat.chrome)
  }
  // River-side masonry wing walls, riprap toe, planted bank and yellow guardrail.
  box(2.5, 2.8, 13.6, 6.85, -.05, 0, mat.concreteDark)
  box(1.15, 1.5, 13.0, 7.45, -1.65, 0, mat.concreteLight, -.42)
  box(1.6, .25, 13.8, 6.85, 1.48, 0, mat.concreteTop)
  for (let i = 0; i < 18; i++) { const z = -6.2 + i * .73; box(.52, .27, .52, 7.55, -2.25 + (i % 2) * .1, z, i % 2 ? mat.concrete : mat.concreteDark, (i % 3 - 1) * .12) }
  // Broad stepped benches make the planted bank descend gradually to the river.
  for (let i = 0; i < 4; i++) {
    box(.48, .18, 12.8, 7.95 + i * .46, 1.08 - i * .38, 0, i % 2 ? mat.concrete : mat.concreteLight)
    box(.32, .035, 12.3, 8.02 + i * .46, 1.27 - i * .38, 0, mat.grass)
  }
  box(1.05, .3, 13.8, 7.15, 1.75, 0, mat.grass)
  box(.1, .12, 13.6, 6.95, 2.25, 0, mat.yellow)
  for (let z = -6.4; z <= 6.5; z += 1.15) box(.075, .95, .075, 6.95, 1.75, z, mat.yellow)
  // Headwall and concrete box culvert mouth with a hinged flap gate.
  box(1.05, 3.35, 4.0, 5.95, -1.2, -.0, mat.concrete)
  box(.62, 2.15, 2.65, 5.36, -1.9, 0, mat.graphite)
  box(1.4, .2, 4.5, 5.7, .61, 0, mat.concreteLight)
  for (const z of [-1.72, 1.72]) box(1.45, 2.55, .35, 5.56, -1.48, z, mat.concreteLight, z < 0 ? -.12 : .12)
  const hinge = new THREE.Group(); hinge.position.set(4.98, -.77, 0); group.add(hinge)
  const gate = new THREE.Mesh(new THREE.BoxGeometry(.15, 1.85, 2.32), mat.stainless); gate.position.set(.08, -.9, 0); hinge.add(gate)
  const gateRib = new THREE.Mesh(new THREE.BoxGeometry(.11, 1.55, .1), mat.steel); gateRib.position.set(.17, -.9, 0); gate.add(gateRib)
  for (const z of [-.82, 0, .82]) { const bar = new THREE.Mesh(new THREE.BoxGeometry(.12, 1.6, .065), mat.chrome); bar.position.set(.18, -.9, z); gate.add(bar) }
  const hingeBar = new THREE.Mesh(new THREE.CylinderGeometry(.1, .1, 2.55, 12), mat.chrome); hingeBar.rotation.x = Math.PI / 2; hinge.add(hingeBar)
  const counterArm = new THREE.Mesh(new THREE.BoxGeometry(.52, .09, .12), mat.steel); counterArm.position.set(-.34, .12, 0); hinge.add(counterArm)
  const counterweight = new THREE.Mesh(new THREE.BoxGeometry(.34, .3, .42), mat.yellow); counterweight.position.set(-.64, .16, 0); hinge.add(counterweight)
  // Receiving river surface and three nested, translucent CSO plume sheets.
  const waterGeo = new THREE.PlaneGeometry(12.6, 15.8, lowGpu ? 12 : 24, lowGpu ? 12 : 20)
  waterGeo.rotateX(-Math.PI / 2)
  const river = addMesh(waterGeo, mat.river, V(13.1, -1.17, 0)); river.userData.dynamicSurface = true
  const plumes = []
  for (let i = 0; i < 3; i++) {
    const geo = new THREE.CircleGeometry(1, lowGpu ? 16 : 28); geo.rotateX(-Math.PI / 2)
    const plume = addMesh(geo, mat[['plumeA', 'plumeB', 'plumeC'][i]], V(8.1 + i * .58, -1.1 + i * .012, 0))
    plume.scale.set(1.5 + i * .42, 1, 1.8 + i * .52); plumes.push(plume)
  }
  // A few wave crests are a single low-cost line mesh.
  const wavePoints = []
  for (let i = 0; i < 7; i++) { const x = 8.2 + i * .65; wavePoints.push(V(x, 0, -6.7), V(x, 0, -6.1)) }
  const waveGeo = new THREE.BufferGeometry().setFromPoints(wavePoints)
  const waves = new THREE.LineSegments(waveGeo, new THREE.LineBasicMaterial({ color: 0x9ce6ed, transparent: true, opacity: .48 })); group.add(waves)
  // Raised pedestrian crossing with twin handrails over the receiving channel.
  box(7.4, .2, 1.45, 13.1, 1.52, -5.55, mat.concreteLight)
  for (const z of [-6.18, -4.92]) {
    box(7.4, .065, .065, 13.1, 2.25, z, mat.yellow)
    for (let x = 9.7; x <= 16.5; x += 1.35) box(.065, .78, .065, x, 1.9, z, mat.yellow)
  }
  for (let x = 9.7; x <= 16.5; x += 1.35) box(.065, .78, .065, x, 1.9, -6.18, mat.yellow)
  // Graduated river staff on the near bank for visual water-level reference.
  cyl(.065, 1.8, 8.25, -.05, 4.25, mat.stainless, 10)
  for (let i = 0; i < 9; i++) box(.12, .06, .035, 8.25, -.78 + i * .18, 4.2, i % 2 ? mat.white : mat.orange)
  // Compact roadside tree/lamps and culvert labeling anchors.
  staticParts.build(group, { cloneMaterials: false, shadow: !lowGpu })
  group.userData.tourAnchors = [
    { id: 'street', label: '城市道路汇水', position: V(-10, 3, 7.4) },
    { id: 'network', label: '雨污双干管与检查井', position: V(-1.2, -1.1, 3.7) },
    { id: 'flap-gate', label: '箱涵排口拍门', position: V(5.1, 1.4, 0) },
    { id: 'river', label: '受纳河道与溢流羽流', position: V(12, 1.7, -4.5) },
  ]

  let state = { fillRatio: .22, riverLevelM: -1.17, backwater: 0, plume: 0, stormIntensity: 0 }
  const applyState = next => {
    state = { ...state, ...(next || {}) }
    state.fillRatio = clamp(Number(state.fillRatio) || 0, 0, 1)
    state.riverLevelM = clamp(Number.isFinite(Number(state.riverLevelM)) ? Number(state.riverLevelM) : -1.17, -2.0, .45)
    state.backwater = clamp(Number(state.backwater) || 0, 0, 1)
    state.plume = clamp(Number(state.plume) || 0, 0, 1)
    state.stormIntensity = clamp(Number(state.stormIntensity) || 0, 0, 1)
    const rain = state.fillRatio, level = state.riverLevelM
    rainFill.scale.y = .12 + rain * .88; rainFill.position.y = pipeY - pipeR * .8 + rainFill.scale.y * pipeR * .42
    sewerFill.scale.y = .16 + rain * .7; sewerFill.position.y = pipeY - pipeR * .82 + sewerFill.scale.y * pipeR * .34
    river.position.y = level
    const head = clamp(Math.max((level - pipeY) * .32, state.backwater * .72), 0, .72), overflow = Math.max(state.plume, state.stormIntensity * .78)
    // External head presses the flap shut; rising trunk flow can push it open.
    const opening = clamp(.05 + rain * .5 + overflow * .28 - head, 0, .72)
    hinge.rotation.z = opening
    plumes.forEach((p, i) => { p.visible = overflow > .015; p.material.opacity = [.38, .28, .2][i] * overflow; p.scale.x = (1.4 + i * .5) * (.5 + overflow); p.scale.z = (1.5 + i * .62) * (.5 + overflow) })
    manholes.forEach((halo, i) => { halo.visible = rain > .84 && (i === 1 || i === 2); halo.material.opacity = .3 + .45 * rain })
  }
  group.userData.setHydraulic = values => applyState(values)
  group.userData.animate = (t = 0, dt = .016, stormIntensity = 0) => {
    if (Number.isFinite(stormIntensity)) { state.stormIntensity = clamp(stormIntensity, 0, 1); if (stormIntensity > state.fillRatio) state.fillRatio = clamp(state.fillRatio + dt * .06, 0, stormIntensity) }
    river.position.y = state.riverLevelM + state.stormIntensity * .08 + Math.sin(t * 1.25) * .035
    const fill = state.fillRatio
    rainFill.scale.y = .12 + fill * .88; rainFill.position.y = pipeY - pipeR * .8 + rainFill.scale.y * pipeR * .42
    sewerFill.scale.y = .16 + fill * .7; sewerFill.position.y = pipeY - pipeR * .82 + sewerFill.scale.y * pipeR * .34
    rainFill.position.x = -.3 + Math.sin(t * 2.1) * .045
    sewerFill.position.x = -.3 - Math.sin(t * 1.55) * .035
    mat.rainWater.emissiveIntensity = .16 + .22 * (.5 + .5 * Math.sin(t * 4.2)) * fill
    const overflow = Math.max(state.plume, state.stormIntensity * .78)
    plumes.forEach((p, i) => { p.visible = overflow > .015; p.material.opacity = [.38, .28, .2][i] * overflow })
    const pos = waterGeo.attributes.position
    for (let i = 0; i < pos.count; i++) { const x = pos.getX(i), z = pos.getZ(i); pos.setY(i, Math.sin(t * 1.7 + x * .75 + z * .32) * .032 + Math.sin(t * .83 - z * .7) * .018) }
    pos.needsUpdate = true; waterGeo.computeVertexNormals()
    waves.position.y = river.position.y + .035; waves.material.opacity = .35 + .2 * Math.sin(t * 2.3)
    const head = clamp(Math.max((river.position.y - pipeY) * .32, state.backwater * .72), 0, .72)
    hinge.rotation.z = clamp(.05 + state.fillRatio * .5 + overflow * .28 - head, 0, .72) + Math.sin(t * 2.4) * .006 * (1 - state.backwater)
    plumes.forEach((p, i) => { p.position.y = river.position.y + .035 + i * .012; p.rotation.y = t * (.08 + i * .035); p.scale.x = (1.4 + i * .5) * (.5 + Math.max(state.plume, state.stormIntensity * .78)) * (1 + Math.sin(t * 1.4 + i) * .035) })
  }
  group.userData.dispose = () => {
    group.traverse(object => { object.geometry?.dispose?.(); if (object.material && !Array.isArray(object.material)) object.material.dispose?.(); else object.material?.forEach?.(item => item.dispose?.()) })
    for (const value of Object.values(mat)) value.dispose?.()
  }
  applyState(state)
  return group
}
