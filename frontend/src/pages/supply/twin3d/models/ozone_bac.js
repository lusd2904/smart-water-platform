import * as THREE from 'three'
import { M, lampMat } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../../wwtp/twin3d/core/builder.js'
import { signalTower, applyLamps } from '../../../wwtp/twin3d/core/common.js'
import { P } from '../../../wwtp/twin3d/core/palette.js'

export const meta = { type: 'ozone_bac', name: '臭氧活性炭池', size: { w: 26, d: 14, h: 6 }, refs: ['臭氧接触池微孔曝气与生物活性炭滤池。', '臭氧制备系统含液氧储罐、汽化器、发生器和尾气破坏器。'] }
function pipe(pb, a, b, radius, mat) {
  const p = new THREE.Vector3(...a), q = new THREE.Vector3(...b), d = q.clone().sub(p), mid = p.add(q).multiplyScalar(.5)
  const geo = new THREE.CylinderGeometry(radius, radius, d.length(), 14); geo.applyQuaternion(new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 1, 0), d.normalize())); pb.add(geo, mat, mid.x, mid.y, mid.z)
}
export function build(opts = {}) {
  const root = new THREE.Group(); root.name = opts.id || meta.type
  const pb = new PartBuilder(), equip = [], glowWindows = [], bubbleGroups = []
  const carbon = new THREE.MeshStandardMaterial({ color: P.black, roughness: .95 }), media2 = new THREE.MeshStandardMaterial({ color: P.media, roughness: .9 })
  const ozoneGlow = new THREE.MeshStandardMaterial({ color: P.lineWater, emissive: P.lineWater, emissiveIntensity: .75, roughness: .25 })
  pb.box(25.5, .32, 13.5, 0, 0, 0, M.concreteDark)
  // Oxygen storage and vaporization package, placed at the plant service end.
  for (const x of [-12.25, -10.6, -8.95]) {
    pb.cyl(.9, 3.8, x, 2.05, -3.7, M.pipeBlue, 32)
    pb.cyl(.92, .18, x, .18, -3.7, M.steel, 24); pb.cyl(.92, .18, x, 3.92, -3.7, M.chrome, 24)
    pb.cyl(.72, .12, x, 4.05, -3.7, M.steel, 24)
    pb.cyl(.12, .22, x, 4.2, -3.7, M.chrome, 12)
    for (const dx of [-.48, .48]) pb.boxC(.09, 2.8, .09, x + dx, 2.0, -2.78, M.chrome)
    for (let y = .65; y < 3.5; y += .45) pb.boxC(.98, .055, .06, x, y, -2.78, M.chrome)
  }
  pb.box(1.1, 1.4, .65, -7.2, .3, -3.7, M.ivory); pb.cyl(.2, .5, -7.2, 2.0, -3.7, M.pipeBlue, 16)
  pipe(pb, [-12.25, 4.0, -3.7], [-7.2, 2.0, -3.7], .065, M.pipeBlue)
  pb.box(8.6, .22, 10.6, -7.6, .22, -2.5, M.concreteDark)
  for (const x of [-11.8, -9.7, -7.6, -5.5, -3.4]) {
    pb.boxC(.14, 4.4, .14, x, 2.35, -7.7, M.steelBlue)
    pb.boxC(.14, 4.4, .14, x, 2.35, 2.7, M.steelBlue)
  }
  for (const z of [-6.8, -4.3, -1.8, .7, 2.6]) {
    pb.boxC(1.7, 2.65, .12, -5.5, 2.0, z, M.graphite)
    for (let y = .82; y < 3.3; y += .16) pb.boxC(1.65, .035, .16, -5.5, y, z, M.chrome)
  }
  equip.push({ key: 'liquid-oxygen-tank', category: '液氧储罐', name: '液氧立式储罐', object: root })
  // Three high output ozone generators with blue inspection windows and manifolds.
  for (let i = 0; i < 3; i++) {
    const z = -4 + i * 3.1
    pb.box(3.8, 2.4, 2.25, -5.4, .35, z, M.wallPanel)
    pb.boxC(2.75, 1.48, .045, -5.4, 1.95, z + 1.16, M.graphite)
    const window = new THREE.Mesh(new THREE.BoxGeometry(2.45, 1.15, .035), ozoneGlow); window.position.set(-5.4, 1.95, z + 1.2); root.add(window); glowWindows.push(window)
    for (let f = 0; f < 8; f++) pb.boxC(.075, 1.25, .06, -6.55 + f * .33, 1.95, z + 1.24, M.chrome)
    for (let y = .75; y <= 2.2; y += .45) pb.boxC(2.8, .035, .04, -5.4, y, z + 1.24, M.steel)
    pb.boxC(.42, .32, .05, -4.05, 2.75, z + 1.22, M.screen)
    equip.push({ key: `ozone-generator-${i + 1}`, category: '臭氧发生器', name: `${i + 1}号臭氧发生器`, object: window })
  }
  // Exhaust ozone catalytic destruction column and vent stack.
  pb.cyl(.52, 2.75, -1.8, 1.55, -4.7, M.stainless, 28); pb.cyl(.58, .18, -1.8, .25, -4.7, M.chrome, 24)
  pb.boxC(.55, .12, .55, -1.8, 3.0, -4.7, M.darkGray); pb.cyl(.16, 1.35, -1.8, 3.72, -4.7, M.steel, 16)
  pb.cyl(.21, .72, -1.8, 2.18, -4.7, M.yellow, 20); pb.cyl(.29, .08, -1.8, 2.58, -4.7, M.chrome, 20)
  for (let y = .7; y < 2.8; y += .35) pb.boxC(.7, .04, .7, -1.8, y, -4.7, M.yellow)
  // Lifting lugs, access hatch and breathing valve on the sealed contactor roof.
  for (const [x, z] of (opts.lowGpu ? [] : [[-2.2, -5.1], [.35, -5.1], [-2.2, -2.9], [.35, -2.9]])) {
    pb.cyl(.055, .28, x, 4.28, z, M.stainless, 12); pb.cyl(.18, .12, x, 4.46, z, M.chrome, 16)
  }
  pb.cyl(.5, .18, -.9, 4.12, -2.8, M.stainless, 24); pb.cyl(.38, .12, -.9, 4.28, -2.8, M.darkGray, 20)
  pb.cyl(.16, .32, 1.55, 4.24, -4.8, M.stainless, 16); pb.cyl(.34, .12, 1.55, 4.46, -4.8, M.chrome, 20)
  pipe(pb, [-4.1, 2.6, -4.7], [-2.3, 2.6, -4.7], .09, M.pipeBlue)
  equip.push({ key: 'tail-gas-destroyer', category: '尾气破坏器', name: '催化臭氧尾气破坏装置', object: root })
  // Ozone contact basin and BAC filter cells share basin walls and media strata.
  for (const z of [-6.35, 6.35]) pb.box(18.4, 3.85, .28, 5.15, .35, z, M.concrete)
  for (const x of [-3.95, 14.25]) pb.box(.28, 3.85, 12.7, x, .35, 0, M.concrete)
  for (const x of [2.2, 7.15]) pb.box(.22, 3.8, 12.4, x, .35, 0, M.concreteLight)
  for (const z of [-4.1, 0, 4.1]) pb.box(18, .14, .14, 5.15, 3.95, z, M.concreteTop)
  const contactWater = new THREE.Mesh(new THREE.BoxGeometry(5.8, .62, 11.8), M.water.clone()); contactWater.position.set(-.9, 1.45, 0); root.add(contactWater)
  // Microporous diffuser discs in a repeatable matrix.
  for (let x = -2.0; x <= 4.0; x += 1.5) for (let z = -4.6; z <= 4.6; z += 1.5) {
    pb.cyl(.22, .08, x, .72, z, M.stainless, 16); pb.cyl(.09, .16, x, .84, z, ozoneGlow, 12)
  }
  const bubbleGeo = new THREE.BufferGeometry(), bubbleCount = 88, bubblePositions = new Float32Array(bubbleCount * 3)
  for (let i = 0; i < bubbleCount; i++) { bubblePositions[i * 3] = -3.6 + (i * 47 % 71) / 71 * 5.4; bubblePositions[i * 3 + 1] = (i * 19 % 97) / 97 * 2.3; bubblePositions[i * 3 + 2] = -5.6 + (i * 31 % 89) / 89 * 11.2 }
  bubbleGeo.setAttribute('position', new THREE.BufferAttribute(bubblePositions, 3))
  const bubbles = new THREE.Points(bubbleGeo, new THREE.PointsMaterial({ color: P.bubble, size: .14, transparent: true, opacity: .85, depthWrite: false })); bubbles.userData.base = bubblePositions.slice(); root.add(bubbles); bubbleGroups.push(bubbles)
  pipe(pb, [-2.5, .6, -5.2], [-2.5, .6, 5.2], .13, M.pipeBlue); pipe(pb, [-2.5, .6, 0], [4.3, .6, 0], .13, M.pipeBlue)
  // BAC bed, filter floor, troughs and exposed water surface.
  pb.box(10.5, .16, 11.8, 9.0, .4, 0, M.grating)
  pb.box(10.4, .58, 11.7, 9.0, .58, 0, M.midGray)
  pb.box(10.4, 1.48, 11.7, 9.0, 1.58, 0, carbon)
  for (let z = -5; z <= 5; z += 2.5) { pb.boxC(.14, .24, .14, 9, 3.15, z, M.stainless); pb.boxC(10.2, .12, .14, 9, 3.25, z, M.stainless) }
  for (let x = 5; x <= 13; x += 2) pipe(pb, [x, 3.05, -5.3], [x, 3.05, 5.3], .055, M.chrome)
  const surface = new THREE.Mesh(new THREE.PlaneGeometry(10.2, 11.4), M.waterClear.clone()); surface.rotation.x = -Math.PI / 2; surface.position.set(9, 3.55, 0); root.add(surface)
  // Heavy segmented concrete covers seal the contact and BAC cells; roof flags keep cutaway access.
  const roofCells = [-1.0, 4.0, 8.5, 12.1].flatMap(x => [-3.05, 3.05].map(z => [x, z]))
  const roofDummy = new THREE.Object3D()
  const covers = new THREE.InstancedMesh(new THREE.BoxGeometry(4, .3, 5.85), M.concreteLight.clone(), roofCells.length)
  const hatches = new THREE.InstancedMesh(new THREE.CylinderGeometry(.43, .43, .12, 20), M.stainless.clone(), roofCells.length)
  roofCells.forEach(([x, z], i) => {
    roofDummy.position.set(x, 4.08, z); roofDummy.updateMatrix(); covers.setMatrixAt(i, roofDummy.matrix)
    roofDummy.position.set(x, 4.3, z); roofDummy.updateMatrix(); hatches.setMatrixAt(i, roofDummy.matrix)
  })
  covers.instanceMatrix.needsUpdate = hatches.instanceMatrix.needsUpdate = true
  covers.userData.roof = hatches.userData.roof = true; covers.userData.shell = true; root.add(covers, hatches)
  // Operator walkways with yellow toe boards and continuous safety rails.
  pb.box(9, .12, 1.1, -5.4, 3.0, 5.3, M.grating); pb.box(8, .12, 1.0, 8.8, 3.75, -5.5, M.grating)
  for (const [cx, cy, cz, length] of (opts.lowGpu ? [] : [[-5.4, 3.68, 5.3, 8.6], [8.8, 3.68, -5.5, 7.6]])) {
    for (const z of [cz - .48, cz + .48]) {
      for (let x = cx - length / 2; x <= cx + length / 2; x += 1.25) pb.cyl(.035, .88, x, cy + .43, z, M.yellow, 8)
      pb.boxC(length, .055, .055, cx, cy + .86, z, M.yellow)
    }
  }
  pb.build(root)
  const lamps = signalTower(root, 12.5, 3.5, -5.8, .25); applyLamps(lamps, opts.status || 'run')
  root.userData.size = meta.size; root.userData.labelAnchor = new THREE.Vector3(0, 6.7, 0); root.userData.equip = equip
  let status = opts.status || 'run'
  const updateState = state => { if (state?.status) { status = state.status; applyLamps(lamps, status) } }
  root.userData.updateState = updateState
  root.userData.animate = (t, dt = 1 / 60, state) => { if (state) updateState(state); const on = status === 'run'; glowWindows.forEach((w, i) => { w.material.emissiveIntensity = on ? .5 + .3 * Math.sin(t * 3 + i) : .08 }); bubbleGroups.forEach(points => { const a = points.geometry.attributes.position, base = points.userData.base; for (let i = 0; i < a.count; i++) { a.setY(i, .2 + ((base[i * 3 + 1] + t * 1.25 + i % 5 * .17) % 2.6)); a.setX(i, base[i * 3] + Math.sin(t * 2 + i) * .09) } a.needsUpdate = true }) }
  equip.forEach(item => { if (item.object) item.object.userData.__equip = item })
  return root
}
