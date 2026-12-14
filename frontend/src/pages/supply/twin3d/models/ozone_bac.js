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
  const pb = new PartBuilder(), equip = [], glowWindows = []
  const carbon = new THREE.MeshStandardMaterial({ color: P.black, roughness: .95 }), media2 = new THREE.MeshStandardMaterial({ color: P.media, roughness: .9 })
  const ozoneGlow = new THREE.MeshStandardMaterial({ color: P.lineWater, emissive: P.lineWater, emissiveIntensity: .75, roughness: .25 })
  pb.box(25.5, .32, 13.5, 0, 0, 0, M.concreteDark)
  // Oxygen storage and vaporization package, placed at the plant service end.
  pb.cyl(.9, 3.8, -10.6, 2.05, -3.7, M.stainless, 32)
  pb.cyl(.91, .2, -10.6, .2, -3.7, M.chrome, 24); pb.cyl(.91, .2, -10.6, 3.9, -3.7, M.chrome, 24)
  pb.cyl(.72, .16, -10.6, 4.0, -3.7, M.steel, 24)
  for (const x of [-11.15, -10.05]) pb.boxC(.11, 2.6, 1.25, x, 1.2, -3.7, M.steel)
  pb.box(1.1, 1.4, .65, -8.5, .3, -3.7, M.ivory); pb.cyl(.2, .5, -8.5, 2.0, -3.7, M.pipeBlue, 16)
  pipe(pb, [-10.6, 4.0, -3.7], [-8.5, 2.0, -3.7], .065, M.pipeBlue)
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
  for (let y = .7; y < 2.8; y += .35) pb.boxC(.7, .04, .7, -1.8, y, -4.7, M.yellow)
  pipe(pb, [-4.1, 2.6, -4.7], [-2.3, 2.6, -4.7], .09, M.pipeBlue)
  equip.push({ key: 'tail-gas-destroyer', category: '尾气破坏器', name: '催化臭氧尾气破坏装置', object: root })
  // Ozone contact basin and BAC filter cells share basin walls and media strata.
  for (const z of [-6.35, 6.35]) pb.box(18.4, 3.85, .28, 5.15, .35, z, M.concrete)
  for (const x of [-3.95, 14.25]) pb.box(.28, 3.85, 12.7, x, .35, 0, M.concrete)
  pb.box(7.2, .55, 11.8, 1.0, .35, 0, M.water)
  // Microporous diffuser discs in a repeatable matrix.
  for (let x = -2.0; x <= 4.0; x += 1.5) for (let z = -4.6; z <= 4.6; z += 1.5) {
    pb.cyl(.22, .08, x, .72, z, M.stainless, 16); pb.cyl(.09, .16, x, .84, z, ozoneGlow, 12)
  }
  pipe(pb, [-2.5, .6, -5.2], [-2.5, .6, 5.2], .13, M.pipeBlue); pipe(pb, [-2.5, .6, 0], [4.3, .6, 0], .13, M.pipeBlue)
  // BAC bed, filter floor, troughs and exposed water surface.
  pb.box(10.5, .16, 11.8, 9.0, .4, 0, M.grating)
  pb.box(10.4, .58, 11.7, 9.0, .58, 0, M.midGray)
  pb.box(10.4, 1.48, 11.7, 9.0, 1.58, 0, carbon)
  for (let z = -5; z <= 5; z += 2.5) { pb.boxC(.14, .24, .14, 9, 3.15, z, M.stainless); pb.boxC(10.2, .12, .14, 9, 3.25, z, M.stainless) }
  for (let x = 5; x <= 13; x += 2) pipe(pb, [x, 3.05, -5.3], [x, 3.05, 5.3], .055, M.chrome)
  const surface = new THREE.Mesh(new THREE.PlaneGeometry(10.2, 11.4), M.waterClear.clone()); surface.rotation.x = -Math.PI / 2; surface.position.set(9, 3.55, 0); root.add(surface)
  // Support frames and access grating.
  pb.box(9, .12, 1.1, -5.4, 3.0, 5.3, M.grating); pb.box(8, .12, 1.0, 8.8, 3.75, -5.5, M.grating)
  pb.build(root)
  const lamps = signalTower(root, 12.5, 3.5, -5.8, .25); applyLamps(lamps, opts.status || 'run')
  root.userData.size = meta.size; root.userData.labelAnchor = new THREE.Vector3(0, 6.7, 0); root.userData.equip = equip
  let status = opts.status || 'run'
  const updateState = state => { if (state?.status) { status = state.status; applyLamps(lamps, status) } }
  root.userData.updateState = updateState
  root.userData.animate = (t, dt = 1 / 60, state) => { if (state) updateState(state); const on = status === 'run'; glowWindows.forEach((w, i) => { w.material.emissiveIntensity = on ? .5 + .3 * Math.sin(t * 3 + i) : .08 }) }
  equip.forEach(item => { if (item.object) item.object.userData.__equip = item })
  return root
}
