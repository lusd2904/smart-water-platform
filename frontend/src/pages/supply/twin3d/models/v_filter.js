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
  const pb = new PartBuilder(), equip = [], cells = [], waters = []
  const quartz = media(P.sand), anthracite = media(P.black), gravel = media(P.midGray)
  const waterMat = M.water.clone(), dirtyMat = M.waterMixed.clone()
  pb.box(33.5, .32, 17.5, 0, 0, 0, M.concreteDark)
  // Six open filter cells with exposed media strata and filter-floor detail.
  for (let row = 0; row < 2; row++) for (let col = 0; col < 3; col++) {
    const x = -10.6 + col * 10.6, z = row ? 4.35 : -4.35, id = row * 3 + col
    pb.box(10.2, .28, 8.15, x, .12, z, M.concrete)
    for (const sx of [-1, 1]) pb.box(.24, 4.6, 8.15, x + sx * 4.98, .28, z, M.concrete)
    for (const sz of [-1, 1]) pb.box(10.2, 4.6, .24, x, .28, z + sz * 3.95, M.concrete)
    pb.box(9.6, .12, 7.55, x, 1.08, z, M.grating)
    pb.box(9.55, .34, 7.5, x, 1.3, z, gravel)
    pb.box(9.55, .68, 7.5, x, 1.81, z, quartz)
    pb.box(9.55, .72, 7.5, x, 2.51, z, anthracite)
    // Perforated underdrain laterals, represented by evenly spaced filter nozzles.
    for (let j = 0; j < 10; j++) { const xx = x - 4.25 + j * .94; pipe(pb, [xx, 1.02, z - 3.55], [xx, 1.02, z + 3.55], .045, M.stainless) }
    for (const zz of [-3.4, 3.4]) {
      // V-shaped wash trough, with its lower lip toward the filter bed.
      pipe(pb, [x - 4.7, 4.15, z + zz], [x, 3.45, z + zz], .11, M.stainless)
      pipe(pb, [x + 4.7, 4.15, z + zz], [x, 3.45, z + zz], .11, M.stainless)
      pb.boxC(9.2, .09, .12, x, 4.2, z + zz, M.chrome)
    }
    const surface = new THREE.Mesh(new THREE.PlaneGeometry(9.35, 7.35), waterMat.clone())
    surface.rotation.x = -Math.PI / 2; surface.position.set(x, 3.5, z); root.add(surface); waters.push(surface)
    const n = 28, positions = new Float32Array(n * 3)
    for (let i = 0; i < n; i++) { positions[i * 3] = ((i * 37) % 89 / 89 - .5) * 9; positions[i * 3 + 1] = (i * 17 % 100) / 100 * 2.4; positions[i * 3 + 2] = ((i * 53) % 97 / 97 - .5) * 7 }
    const geo = new THREE.BufferGeometry(); geo.setAttribute('position', new THREE.BufferAttribute(positions, 3))
    const bubbles = new THREE.Points(geo, new THREE.PointsMaterial({ color: P.bubble, size: .09, transparent: true, opacity: .8, depthWrite: false }))
    bubbles.position.set(x, 1.1, z); bubbles.visible = false; root.add(bubbles); cells.push({ id, bubbles, positions })
    equip.push({ key: `filter-cell-${id + 1}`, category: '滤池', name: `${id + 1}号滤格`, object: surface })
  }
  // Central wash-water gallery, air/water manifolds and four actuator groups.
  pb.box(33, .24, 1.45, 0, .28, 0, M.concreteDark)
  pipe(pb, [-16, 2.35, -.34], [16, 2.35, -.34], .2, M.pipeBlue)
  pipe(pb, [-16, 1.72, .36], [16, 1.72, .36], .14, M.cyan)
  for (let i = 0; i < 4; i++) {
    const x = -12 + i * 8
    pb.cyl(.28, .4, x, 2.35, -.34, M.stainless, 20, Math.PI / 2)
    pb.cyl(.08, .58, x, 2.77, -.34, M.steel, 12)
    pb.boxC(.48, .3, .38, x, 3.08, -.34, M.motorBlue)
    pb.cyl(.23, .34, x, 1.72, .36, M.stainless, 20, Math.PI / 2)
    pb.cyl(.07, .38, x, 2.05, .36, M.steel, 12)
    pb.boxC(.4, .25, .34, x, 2.3, .36, M.yellow)
    equip.push({ key: `backwash-valve-${i + 1}`, category: '反冲洗阀', name: `${i + 1}号气动蝶阀`, object: root })
  }
  // Grated operator walkways and continuous handrails.
  pb.box(32.5, .13, 1.0, 0, 5.05, 0, M.grating)
  for (let x = -16; x <= 16; x += 2) {
    pb.cyl(.025, 1.0, x, 5.62, -.47, M.railing, 8); pb.cyl(.025, 1.0, x, 5.62, .47, M.railing, 8)
  }
  for (const z of [-.47, .47]) { pb.boxC(32.5, .045, .045, 0, 6.08, z, M.railing); pb.boxC(32.5, .035, .035, 0, 5.62, z, M.railing) }
  for (const x of [-15, 0, 15]) pb.boxC(.12, 4.2, .12, x, 2.85, 0, M.steel)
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
      waters[id].material.color.setHex(washing ? P.foamDirty : P.clarified)
      waters[id].material.opacity = washing ? .55 : .7
      waters[id].position.y = 3.5 + Math.sin(t * (washing ? 7 : 1.4) + id) * (washing ? .07 : .015)
    })
  }
  root.userData.animate(0, 0); return root
}
