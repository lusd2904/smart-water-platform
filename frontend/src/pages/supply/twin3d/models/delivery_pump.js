import * as THREE from 'three'
import { M, lampMat } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../../../wwtp/twin3d/core/builder.js'
import { signalTower, applyLamps } from '../../../wwtp/twin3d/core/common.js'
import { P, C } from '../../../wwtp/twin3d/core/palette.js'

export const meta = { type: 'delivery_pump', name: '送水泵房', size: { w: 24, d: 14, h: 8 }, refs: ['清水送水泵房采用卧式双吸离心泵、变频电机、止回阀与电动蝶阀。'] }
function pipe(pb, a, b, r, mat) { const p = new THREE.Vector3(...a), q = new THREE.Vector3(...b), d = q.clone().sub(p), m = p.add(q).multiplyScalar(.5), geo = new THREE.CylinderGeometry(r, r, d.length(), 16); geo.applyQuaternion(new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 1, 0), d.normalize())); pb.add(geo, mat, m.x, m.y, m.z) }
export function build(opts = {}) {
  const root = new THREE.Group(); root.name = opts.id || meta.type
  const pb = new PartBuilder(), shellPB = new PartBuilder(), roofPB = new PartBuilder(), equip = [], rotors = [], lamps = []
  const xs = [-8.2, -3, 3, 8.2]
  pb.box(23.5, .38, 13.5, 0, 0, 0, M.concreteDark)
  // Half section steel frame with rear/side enclosure walls.
  for (const x of [-11.4, -7.6, -3.8, 0, 3.8, 7.6, 11.4]) for (const z of [-6.4, 6.4]) {
    shellPB.boxC(.28, 7.1, .28, x, 3.75, z, M.steelBlue); shellPB.boxC(.5, .14, .5, x, 7.32, z, M.steel)
  }
  shellPB.box(23, 2.2, .18, 0, .35, -6.45, M.wallPanel)
  shellPB.box(.18, 2.2, 13, -11.5, .35, 0, M.wallPanel)
  shellPB.box(.18, 2.2, 13, 11.5, .35, 0, M.wallPanel)
  // Industrial louver banks and personnel doors on the side elevations.
  for (const z of [-5.9, 5.9]) for (const x of [-9.3, -5.2, -.9, 3.5, 8.4]) {
    pb.boxC(2.5, 1.35, .08, x, 3.9, z, M.graphite)
    for (let y = 3.35; y <= 4.45; y += .14) pb.boxC(2.35, .035, .12, x, y, z, M.chrome, 0, 0, -.12)
    for (const dx of [-1.28, 1.28]) pb.boxC(.08, 1.48, .1, x + dx, 3.9, z, M.steel)
  }
  for (const x of [-10.8, 10.8]) { pb.boxC(1.25, 2.4, .12, x, 1.2, -6.15, M.steelBlue); pb.boxC(.88, 2.05, .05, x, 1.2, -6.06, M.wallPanel); pb.boxC(.07, .12, .12, x + .38, 1.2, -5.96, M.yellow) }
  const shellMeshes = shellPB.build(root); shellMeshes.forEach(m => { m.userData.enclosure = true; m.userData.shell = true })
  // Four horizontal double suction pumps with volute housings, guard and finned motors.
  for (let i = 0; i < xs.length; i++) {
    const x = xs[i], z = 0
    pb.box(3.5, .22, 3.2, x, .3, z, M.grating); pb.box(2.5, .32, 1.7, x, .52, z, M.darkGray)
    pb.add(new THREE.SphereGeometry(.86, 24, 16), M.pipeBlue, x, 1.35, z, 0, 0, 0, 1.08, .88, .88)
    pb.add(new THREE.TorusGeometry(.8, .045, 8, 28), M.stainless, x, 1.35, z, 0, Math.PI / 2, 0)
    pb.cyl(.54, .26, x, 1.35, -0.68, M.stainless, 24, Math.PI / 2); pb.cyl(.54, .26, x, 1.35, .68, M.stainless, 24, Math.PI / 2)
    for (const zz of [-.86, .86]) {
      pb.cyl(.43, .08, x, 1.35, zz, M.chrome, 24, Math.PI / 2)
      for (const a of [0, Math.PI / 2, Math.PI, Math.PI * 1.5]) pb.cyl(.035, .12, x + Math.cos(a) * .48, 1.35 + Math.sin(a) * .48, zz, M.darkGray, 8, Math.PI / 2)
    }
    pb.cyl(.28, .48, x, 1.95, 0, M.steel, 20); pb.cyl(.35, .24, x, 2.28, 0, M.stainless, 24)
    pb.cyl(.2, .56, x + .45, 1.35, 0, M.chrome, 20, 0, 0, Math.PI / 2)
    // Large finned motor and coupling guard.
    pb.cyl(.53, 2.25, x + 1.55, 1.42, 0, M.motorBlue, 28, 0, 0, Math.PI / 2)
    pb.cyl(.58, .14, x + 2.67, 1.42, 0, M.darkGray, 24, 0, 0, Math.PI / 2)
    if (!opts.lowGpu) for (let k = 0; k < 14; k++) { const a = k * Math.PI / 7; pb.boxC(.035, .88, .045, x + 1.55, 1.42 + Math.cos(a) * .51, Math.sin(a) * .51, M.blue) }
    pb.boxC(.52, .7, .8, x + .88, 1.42, 0, M.graphite)
    for (const z of [-.43, .43]) pb.boxC(.06, .5, .06, x + .88, 1.42, z, M.yellow)
    for (const dx of [-.9, .9]) for (const zz of [-1.25, 1.25]) pb.cyl(.07, .12, x + dx, .52, zz, M.chrome, 10)
    // Discharge train with check valve, motorized butterfly, and local pressure gauge.
    pipe(pb, [x, 2.2, 0], [x, 4.1, 0], .24, M.pipeBlue)
    pb.cyl(.31, .38, x, 2.85, 0, M.stainless, 22); pb.boxC(.38, .22, .32, x, 3.1, 0, M.darkGray)
    pb.cyl(.34, .42, x, 3.55, 0, M.stainless, 24); pb.cyl(.06, .44, x, 3.88, 0, M.steel, 12); pb.boxC(.4, .28, .3, x, 4.1, 0, M.motorBlue)
    pb.cyl(.21, .08, x + .36, 4.15, 0, M.white, 20, Math.PI / 2); pb.cyl(.018, .23, x + .36, 4.17, .05, M.red, 8)
    pipe(pb, [x, 4.1, 0], [x, 5.55, 0], .23, M.pipeBlue)
    const rotor = new THREE.Group(); rotor.position.set(x + 1.55, 1.42, 0); rotor.name = `delivery-rotor-${i + 1}`
    rotor.add(new THREE.Mesh(new THREE.TorusGeometry(.32, .05, 8, 20), M.chrome))
    for (let b = 0; b < 5; b++) { const blade = new THREE.Mesh(new THREE.BoxGeometry(.42, .045, .08), M.stainless); blade.position.x = .1; blade.rotation.x = b * Math.PI / 5; rotor.add(blade) }
    root.add(rotor); rotors.push(rotor)
    const lamp = new THREE.Mesh(new THREE.SphereGeometry(.075, 12, 8), lampMat(P.run)); lamp.position.set(x, 4.55, .28); root.add(lamp); lamps.push(lamp)
    const proxy = new THREE.Mesh(new THREE.BoxGeometry(4.2, 3.8, 3.8), new THREE.MeshBasicMaterial({ visible: false })); proxy.name = `${i + 1}号送水泵`; proxy.position.set(x, 2.2, 0); root.add(proxy)
    equip.push({ key: `delivery-pump-${i + 1}`, category: '送水泵', name: `${i + 1}号双吸离心泵`, object: proxy })
  }
  // Large municipal finished-water header, check valves, and anti-surge branch.
  pipe(pb, [-10.2, 5.55, -2.5], [10.8, 5.55, -2.5], .44, M.pipeBlue)
  for (const x of xs) {
    pipe(pb, [x, 5.55, -2.5], [x, 5.55, 0], .24, M.pipeBlue)
    pb.cyl(.4, .32, x, 5.55, -1.9, M.stainless, 24, Math.PI / 2)
    pb.cyl(.34, .48, x, 5.55, -1.28, M.darkGray, 24, Math.PI / 2)
    pb.boxC(.25, .35, .3, x, 5.92, -1.28, M.motorBlue)
  }
  pb.cyl(.52, .6, 9.6, 5.55, -2.5, M.stainless, 28, 0, 0, Math.PI / 2); pb.cyl(.12, .95, 9.6, 6.25, -2.5, M.steel, 14)
  // Pressure taps and a compact instrument stand on the discharge header.
  for (const x of [-9.4, -4.8, 0, 4.8]) {
    pipe(pb, [x, 5.55, -2.5], [x, 6.05, -2.5], .045, M.stainless)
    pb.cyl(.2, .08, x, 6.16, -2.5, M.white, 20, Math.PI / 2); pb.cyl(.018, .22, x, 6.17, -2.42, M.red, 8)
  }
  // Surge vessel and pressure relief line at the discharge manifold.
  pb.cyl(.7, 2.4, 8.9, 2.05, -4.3, M.stainless, 28); pb.cyl(.73, .14, 8.9, .85, -4.3, M.chrome, 24); pb.cyl(.73, .14, 8.9, 3.25, -4.3, M.chrome, 24)
  pipe(pb, [8.9, 3.25, -4.3], [8.9, 5.45, -4.3], .1, M.pipeBlue); pipe(pb, [8.9, 5.45, -4.3], [9.6, 5.55, -2.5], .1, M.pipeBlue)
  pb.cyl(.26, .38, 8.9, 4.15, -4.3, M.yellow, 20); pb.boxC(.2, .45, .2, 9.18, 4.1, -4.3, M.red)
  // Single beam traveling crane with runway, trolley, cable and hook.
  for (const z of [-5.65, 5.65]) { pb.box(22, .22, .32, 0, 6.25, z, M.steelBlue); pb.boxC(22, .055, .36, 0, 6.39, z, M.chrome) }
  pb.boxC(.42, .38, 11.2, -1, 6.55, 0, M.yellow); pb.boxC(.85, .32, 1.2, -1, 6.32, 0, M.darkGray)
  pb.boxC(.78, .5, .9, -1, 6.73, .2, M.steelBlue); pb.boxC(.46, .28, .05, -1, 6.76, .68, M.screen)
  pb.cyl(.16, .2, -.48, 6.34, 0, M.motorBlue, 16, Math.PI / 2)
  pipe(pb, [-1.12, 6.22, 0], [-1.12, 5.35, 0], .018, M.chrome); pipe(pb, [-.88, 6.22, 0], [-.88, 5.35, 0], .018, M.chrome); pb.cyl(.13, .035, -1, 5.32, 0, M.chrome, 16)
  // Six VFD cabinets on the rear service wall.
  for (let i = 0; i < 6; i++) { const x = -9.5 + i * 1.65; pb.add(roundedBoxGeo(1.35, 3.0, .68, .07), M.ivory, x, 1.65, -5.35); pb.boxC(.72, .42, .035, x, 2.25, -4.98, M.screen); pb.boxC(.62, .05, .035, x, 2.62, -4.98, M.blue); for (let j = 0; j < 5; j++) pb.boxC(.62, .025, .028, x, .5 + j * .1, -4.98, M.grating) }
  pb.build(root)
  // Hideable segmented roof over the open pump hall.
  roofPB.box(23.7, .25, 13.7, 0, 7.45, 0, M.roof)
  for (let x = -10.5; x <= 10.6; x += 3.5) roofPB.boxC(.08, .24, 13.4, x, 7.28, 0, M.steel)
  roofPB.build(root).forEach(m => { m.userData.roof = true; m.material.userData.roof = true })
  // Roof exhaust fans remain as distinct objects for roof cutaway controls.
  for (const [x, z] of [[-8, -3.8], [0, -3.8], [8, -3.8], [-4, 3.8], [4, 3.8]]) {
    const fan = new THREE.Group(); fan.position.set(x, 7.65, z); fan.name = `roof-exhaust-fan-${x}-${z}`
    const base = new THREE.Mesh(new THREE.CylinderGeometry(.62, .72, .18, 20), M.steelBlue); base.position.y = -.08; fan.add(base)
    const shroud = new THREE.Mesh(new THREE.CylinderGeometry(.38, .58, .62, 20), M.stainless); shroud.position.y = .28; fan.add(shroud)
    const rotor = new THREE.Group(); rotor.position.y = .04
    if (!opts.lowGpu) for (let i = 0; i < 6; i++) { const blade = new THREE.Mesh(new THREE.BoxGeometry(.62, .045, .12), M.yellow); blade.position.x = .18; blade.rotation.y = i * Math.PI / 3; rotor.add(blade) }
    fan.add(rotor); fan.userData.roof = true; fan.userData.rotor = rotor; root.add(fan)
    if (!root.userData.roofFans) root.userData.roofFans = []; root.userData.roofFans.push(rotor)
  }
  // Roof clerestory strip and rain hood add scale to the long span while following roof cutaway.
  const clerestory = new THREE.Mesh(new THREE.BoxGeometry(17.2, .58, .12), new THREE.MeshStandardMaterial({ color: P.glass, transparent: true, opacity: .38, metalness: .18, roughness: .2, depthWrite: false }))
  clerestory.position.set(0, 7.82, -6.5); clerestory.userData.roof = true; root.add(clerestory)
  const front = new THREE.Mesh(new THREE.BoxGeometry(23.2, 4.8, .04), new THREE.MeshStandardMaterial({ color: P.glass, transparent: true, opacity: .12, depthWrite: false, side: THREE.DoubleSide })); front.position.set(0, 2.8, 6.43); front.userData.enclosure = true; front.userData.shell = true; root.add(front)
  const tower = signalTower(root, 11, 6.9, -5.6, .25); applyLamps(tower, opts.status || 'missing')
  const signTex = textTexture('送水泵房 · 出厂水总管', { w: 768, h: 144, bg: C.labelBg, color: C.labelText, font: 'bold 48px sans-serif' }); const sign = new THREE.Mesh(new THREE.PlaneGeometry(4.8, .65), new THREE.MeshBasicMaterial({ map: signTex })); sign.position.set(0, 8.05, -6.85); root.add(sign)
  root.userData.size = meta.size; root.userData.labelAnchor = new THREE.Vector3(0, 8.5, 0); root.userData.equip = equip
  let status = opts.status || 'missing', running = opts.running == null || !Number.isFinite(Number(opts.running)) ? null : THREE.MathUtils.clamp(Number(opts.running), 0, 4)
  const updateState = state => {
    if (!state) return
    if (state.running !== undefined) running = state.running == null || !Number.isFinite(Number(state.running)) ? null : THREE.MathUtils.clamp(Number(state.running), 0, 4)
    if (state.status) status = state.status
    else if (state.ok != null) status = state.ok ? 'run' : 'fault'
    applyLamps(tower, status)
  }
  root.userData.updateState = updateState
  root.userData.animate = (t, dt = 1 / 60, state) => {
    if (state) updateState(state)
    for (let i = 0; i < 4; i++) {
      const active = status === 'run' && running != null && i < running
      if (active) rotors[i].rotation.x += dt * 14
      const color = status === 'fault' ? P.fault : status !== 'run' || running == null ? P.offline : active ? P.run : P.idle
      lamps[i].material.color.setHex(color); lamps[i].material.emissive.setHex(color)
    }
    if (status === 'run' && running != null) root.userData.roofFans?.forEach((rotor, i) => { rotor.rotation.y += dt * (1.5 + i % 2) })
  }
  return root
}
