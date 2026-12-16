import * as THREE from 'three'
import { M, lampMat } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../../wwtp/twin3d/core/builder.js'
import { signalTower, applyLamps } from '../../../wwtp/twin3d/core/common.js'
import { P } from '../../../wwtp/twin3d/core/palette.js'

export const meta = { type: 'v_filter', name: 'V型滤池', size: { w: 34, d: 18, h: 6.5 }, refs: ['V型滤池双排滤格、分层滤料与气水联合反冲洗系统。'] }
const media = color => new THREE.MeshStandardMaterial({ color, roughness: 0.88 })
function pipe(pb, a, b, radius, mat) {
  const start = new THREE.Vector3(...a), end = new THREE.Vector3(...b), d = end.clone().sub(start)
  const geo = new THREE.CylinderGeometry(radius, radius, d.length(), 12)
  geo.applyQuaternion(new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 1, 0), d.normalize()))
  const mid = start.add(end).multiplyScalar(.5); pb.add(geo, mat, mid.x, mid.y, mid.z)
}
export function build(opts = {}) {
  const root = new THREE.Group(); root.name = opts.id || meta.type
  const pb = new PartBuilder(), equip = [], cells = [], waters = [], foams = [], drains = []
  const filterHeads = []
  const quartz = media(P.sand), anthracite = media(P.black), gravel = media(P.midGray)
  const waterMat = M.water.clone(), dirtyMat = M.waterMixed.clone()
  const safetyYellow = M.yellow
  pb.box(33.5, .32, 17.5, 0, 0, 0, M.concreteDark)
  // Six open filter cells with exposed media strata and filter-floor detail.
  for (let row = 0; row < 2; row++) for (let col = 0; col < 3; col++) {
    const x = -10.6 + col * 10.6, z = row ? 4.85 : -4.85, id = row * 3 + col
    pb.box(10.2, .28, 7.0, x, .12, z, M.concrete)
    for (const sx of [-1, 1]) pb.box(.24, 4.6, 7.0, x + sx * 4.98, .28, z, M.concrete)
    for (const sz of [-1, 1]) pb.box(10.2, 4.6, .24, x, .28, z + sz * 3.38, M.concrete)
    pb.box(9.6, .12, 6.55, x, 1.08, z, M.grating)
    pb.box(9.55, .34, 6.5, x, 1.3, z, gravel)
    pb.box(9.55, .68, 6.5, x, 1.81, z, quartz)
    pb.box(9.55, .72, 6.5, x, 2.51, z, anthracite)
    // Visible graded quartz grains along each exposed cutaway edge.
    for (let k = 0; !opts.lowGpu && k < 54; k++) {
      const gx = x - 4.6 + (k * 37 % 89) / 89 * 9.2, gz = z - 3.0 + (k * 53 % 83) / 83 * 6.0
      pb.cyl(.075 + (k % 3) * .018, .09, gx, 2.05 + (k % 3) * .04, gz, k % 4 ? quartz : gravel, 7, 0, (k % 5) * .2, .25)
    }
    // Perforated underdrain laterals, represented by evenly spaced filter nozzles.
    for (let j = 0; j < 10; j++) { const xx = x - 4.25 + j * .94; pipe(pb, [xx, 1.02, z - 3.0], [xx, 1.02, z + 3.0], .045, M.stainless) }
    for (let ix = 0; ix < 7; ix++) for (let iz = 0; iz < 6; iz++) filterHeads.push([x - 3.9 + ix * 1.3, 1.04, z - 2.5 + iz])
    for (const zz of [-2.9, 2.9]) {
      // Open steel V inlet launders, with lips facing down into the filter cell.
      pb.boxC(9.3, .12, .18, x, 4.35, z + zz, M.chrome)
      pipe(pb, [x - 4.55, 4.3, z + zz], [x, 3.48, z + zz], .13, M.stainless)
      pipe(pb, [x + 4.55, 4.3, z + zz], [x, 3.48, z + zz], .13, M.stainless)
      pb.boxC(.12, .18, .18, x, 3.47, z + zz, M.chrome)
    }
    const surface = new THREE.Mesh(new THREE.PlaneGeometry(9.35, 6.45), waterMat.clone())
    surface.rotation.x = -Math.PI / 2; surface.position.set(x, 3.5, z); root.add(surface); waters.push(surface)
    const foam = new THREE.Mesh(new THREE.PlaneGeometry(9.2, 6.35), new THREE.MeshStandardMaterial({ color: P.foam, transparent: true, opacity: .82, roughness: .4, depthWrite: false, side: THREE.DoubleSide }))
    foam.rotation.x = -Math.PI / 2; foam.position.set(x, 3.56, z); foam.visible = false; root.add(foam); foams.push(foam)
    const drain = new THREE.Mesh(new THREE.CylinderGeometry(.13, .19, 1.7, 12), dirtyMat.clone()); drain.position.set(x + 4.15, 3.0, z + 3.0); drain.visible = false; root.add(drain); drains.push(drain)
    const n = 28, positions = new Float32Array(n * 3)
    for (let i = 0; i < n; i++) { positions[i * 3] = ((i * 37) % 89 / 89 - .5) * 9; positions[i * 3 + 1] = (i * 17 % 100) / 100 * 2.4; positions[i * 3 + 2] = ((i * 53) % 97 / 97 - .5) * 6 }
    const geo = new THREE.BufferGeometry(); geo.setAttribute('position', new THREE.BufferAttribute(positions, 3))
    const bubbles = new THREE.Points(geo, new THREE.PointsMaterial({ color: P.bubble, size: .09, transparent: true, opacity: .8, depthWrite: false }))
    bubbles.position.set(x, 1.1, z); bubbles.visible = false; root.add(bubbles); cells.push({ id, bubbles, positions })
    equip.push({ key: `filter-cell-${id + 1}`, category: '滤池', name: `${id + 1}号滤格`, object: surface })
  }
  if (!opts.lowGpu) {
    const headGeometry = new THREE.CylinderGeometry(.055, .035, .34, 8)
    const heads = new THREE.InstancedMesh(headGeometry, M.stainless, filterHeads.length)
    const head = new THREE.Object3D()
    filterHeads.forEach(([x, y, z], i) => { head.position.set(x, y, z); head.updateMatrix(); heads.setMatrixAt(i, head.matrix) })
    heads.instanceMatrix.needsUpdate = true; heads.name = 'long-stem-filter-head-array'; root.add(heads)
  }
  // Broad operator gallery with checker plate, twin wash mains and a clear center aisle.
  pb.box(33, .24, 2.55, 0, .28, 0, M.concreteDark)
  pb.box(32.5, .08, 2.45, 0, .44, 0, M.steelBlue)
  if (!opts.lowGpu) for (let x = -15.8; x <= 15.8; x += 1.05) for (const z of [-.78, .78]) pb.boxC(.76, .018, .62, x, .49, z, M.chrome)
  for (const z of [-1.28, 1.28]) pb.boxC(33, .12, .12, 0, 1.0, z, M.concreteTop)
  pipe(pb, [-16, 1.65, -.48], [16, 1.65, -.48], .24, M.pipeBlue)
  pipe(pb, [-16, 2.28, .48], [16, 2.28, .48], .19, M.pipeYellow)
  if (!opts.lowGpu) pipe(pb, [-16, 2.73, -.48], [16, 2.73, -.48], .095, M.stainless)
  for (let i = 0; i < 12; i++) {
    const x = -15 + i * 2.72
    for (const [z, y, r, mat] of [[-.48, 1.65, .19, M.pipeBlue], [.48, 2.28, .14, M.pipeYellow]]) {
      pipe(pb, [x, y, z], [x, y + .55, z], r * .75, mat)
      pb.cyl(r * 1.28, .22, x, y + .26, z, M.stainless, 22, Math.PI / 2)
      pb.cyl(.06, .42, x, y + .84, z, M.steel, 12)
      pb.boxC(.34, .24, .3, x, y + 1.08, z, M.motorBlue)
      equip.push({ key: `backwash-valve-${i + 1}-${z < 0 ? 'air' : 'water'}`, category: z < 0 ? '反冲洗气阀' : '反冲洗水阀', name: `${i + 1}号电动蝶阀`, object: root })
    }
    for (const row of [-1, 1]) {
      const zz = row * 4.85
      pipe(pb, [x, 1.15, zz], [x, 1.65, -.48], .075, M.pipeBlue)
      pb.cyl(.24, .16, x, 1.38, zz, M.stainless, 20, Math.PI / 2)
      pb.boxC(.12, .42, .12, x, 1.68, zz, safetyYellow)
    }
  }
  // Grated operator walkways and continuous handrails.
  pb.box(32.5, .13, 1.0, 0, 5.05, 0, M.grating)
  for (let x = -16; x <= 16; x += 2) {
    pb.cyl(.025, 1.0, x, 5.62, -1.22, M.railing, 8); pb.cyl(.025, 1.0, x, 5.62, 1.22, M.railing, 8)
  }
  for (const z of [-1.22, 1.22]) { pb.boxC(32.5, .045, .045, 0, 6.08, z, M.yellow); pb.boxC(32.5, .035, .035, 0, 5.62, z, M.railing) }
  for (const x of [-15, 0, 15]) pb.boxC(.12, 4.2, .12, x, 2.85, 0, M.steel)
  // Yellow access ladders, toe boards, and safety rails at both operator approaches.
  for (const x of [-15.2, 15.2]) {
    for (const z of [-1.0, 1.0]) pb.boxC(.09, 3.4, .09, x, 2.55, z, M.yellow)
    for (let y = 1.0; y < 4.1; y += .32) pb.boxC(.09, .07, 2.0, x, y, 0, M.yellow)
    pb.boxC(1.2, .08, .08, x, 4.3, -1.0, M.yellow); pb.boxC(1.2, .08, .08, x, 4.3, 1.0, M.yellow)
  }
  pb.build(root)
  const lamps = signalTower(root, 16.1, 5.2, 7.9, .25); applyLamps(lamps, opts.status || 'run')
  root.userData.size = meta.size; root.userData.labelAnchor = new THREE.Vector3(0, 7, 0); root.userData.equip = equip
  let status = opts.status || 'run', backwash = opts.backwash ?? false
  const target = () => backwash === true ? -1 : backwash === false || backwash == null ? -2 : Number(backwash) - 1
  const updateState = state => { if (!state) return; if (state.backwash !== undefined) backwash = state.backwash; if (state.status) { status = state.status; applyLamps(lamps, status) } }
  root.userData.updateState = updateState
  root.userData.animate = (t, dt = 1 / 60, state) => {
    if (state) updateState(state)
    const active = target()
    cells.forEach(({ id, bubbles, positions }) => {
      const washing = active === -1 || active === id
      bubbles.visible = washing
      bubbles.position.y = 1.1 + (t * .65) % 1.8
      const attr = bubbles.geometry.attributes.position
      for (let i = 0; i < attr.count; i++) attr.setY(i, (positions[i * 3 + 1] + t * (washing ? 1.8 : 0)) % 2.4)
      attr.needsUpdate = true
      const phase = (t + id * .37) % 6, dumping = washing && phase > 4.3
      waters[id].material.color.setHex(dumping ? P.influent : washing ? P.foamDirty : P.clarified)
      waters[id].material.opacity = washing ? .84 : .7
      waters[id].position.y = 3.5 + Math.sin(t * (washing ? 11 : 1.4) + id) * (washing ? .2 : .015)
      foams[id].visible = washing; foams[id].material.opacity = washing ? .5 + .38 * Math.sin(t * 10 + id) ** 2 : 0
      foams[id].position.y = 3.58 + (washing ? .1 * Math.sin(t * 12 + id) : 0)
      drains[id].visible = dumping; drains[id].material.color.setHex(P.influentDeep)
      drains[id].scale.y = dumping ? .55 + .2 * Math.sin(t * 15 + id) ** 2 : .01
    })
  }
  root.userData.animate(0, 0); return root
}
