import * as THREE from 'three'
import { M, lampMat } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder, textTexture } from '../../../wwtp/twin3d/core/builder.js'
import { signalTower, applyLamps } from '../../../wwtp/twin3d/core/common.js'
import { P, C } from '../../../wwtp/twin3d/core/palette.js'

export const meta = { type: 'clear_water_tank', name: '清水池与消毒', size: { w: 34, d: 22, h: 5.5 }, refs: ['清水池采用蛇形折流延长消毒接触时间；次氯酸钠由计量泵定量投加。'] }
function pipe(pb, a, b, r, mat) { const p = new THREE.Vector3(...a), q = new THREE.Vector3(...b), d = q.clone().sub(p), m = p.add(q).multiplyScalar(.5), geo = new THREE.CylinderGeometry(r, r, d.length(), 14); geo.applyQuaternion(new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 1, 0), d.normalize())); pb.add(geo, mat, m.x, m.y, m.z) }
function label(root, text, x, y, z, w = 3) { const map = textTexture(text, { w: 512, h: 96, bg: C.labelBg, color: C.labelText }); const mesh = new THREE.Mesh(new THREE.PlaneGeometry(w, .52), new THREE.MeshBasicMaterial({ map, transparent: true })); mesh.position.set(x, y, z); root.add(mesh) }
export function build(opts = {}) {
  const root = new THREE.Group(); root.name = opts.id || meta.type
  const pb = new PartBuilder(), shellPB = new PartBuilder(), roofPB = new PartBuilder(), equip = []
  const waterMat = M.waterClear.clone(), annexX = 13.4
  // Buried reinforced basin: slab, perimeter walls and alternating baffles.
  pb.box(26.4, .4, 18, -3, 0, 0, M.concreteDark)
  for (const x of [-16, 10]) pb.box(.42, 4.15, 18, x, .2, 0, M.concrete)
  for (const z of [-8.8, 8.8]) pb.box(26, 4.15, .42, -3, .2, z, M.concrete)
  for (let i = 0; i < 6; i++) {
    const x = -13.6 + i * 3.8, endZ = i % 2 ? -5.1 : 5.1
    pb.box(.24, 3.65, 12.8, x, .4, -endZ / 2, M.concreteLight)
    pb.box(.48, .16, .52, x, 4.05, endZ / 2, M.concreteTop)
  }
  // Inlet and outlet plus visible serpentine route markers.
  pipe(pb, [-17, 2.25, -6.2], [-14.5, 2.25, -6.2], .34, M.pipeBlue); pipe(pb, [8.5, 2.25, 6.2], [11.2, 2.25, 6.2], .34, M.pipeBlue)
  for (let i = 0; i < 5; i++) { const x = -12 + i * 4.2, z = i % 2 ? -6.2 : 6.2; pipe(pb, [x - .65, 3.9, z], [x + .65, 3.9, z], .045, M.cyan) }
  const water = new THREE.Mesh(new THREE.BoxGeometry(25.3, 1, 17.2), waterMat); water.position.set(-3, 2, 0); water.userData.noPick = true; root.add(water)
  // Access hatches, a full stainless vent array, and the liquid-level radar.
  for (const x of [-13, -7, -1, 5, 10]) {
    roofPB.cyl(.62, .16, x, 5.28, -7.2, M.stainless, 24); roofPB.cyl(.42, .1, x, 5.4, -7.2, M.darkGray, 24)
    equip.push({ key: `tank-hatch-${x}`, category: '检修人孔', name: '清水池检修人孔', object: root })
  }
  for (const x of [-14.1, -10.6, -7.1, -3.6, -.1, 3.4, 6.9, 9.2]) {
    // Goose-neck vents rise above the buried roof and turn down under a screened cap.
    pipe(roofPB, [x, 4.62, 7.25], [x, 5.72, 7.25], .13, M.stainless)
    pipe(roofPB, [x, 5.72, 7.25], [x, 5.98, 7.25], .13, M.stainless)
    pipe(roofPB, [x, 5.98, 7.25], [x, 5.98, 7.02], .13, M.stainless)
    roofPB.cyl(.24, .1, x, 5.98, 7.02, M.chrome, 20)
    roofPB.cyl(.18, .035, x, 6.04, 7.02, M.stainless, 20)
    roofPB.cyl(.23, .035, x, 6.09, 7.02, M.chrome, 20)
  }
  roofPB.cyl(.045, 2.0, 7.8, 5.45, 6.5, M.steel, 12); roofPB.cyl(.16, .25, 7.8, 6.5, 6.5, M.yellow, 16)
  roofPB.boxC(.28, .42, .26, 7.8, 6.18, 6.5, M.screen)
  equip.push({ key: 'tank-level-radar', category: '液位雷达', name: '清水池液位雷达', object: root })
  const roofSlab = new THREE.Mesh(new THREE.BoxGeometry(26.8, .32, 18.8), M.concreteLight.clone()); roofSlab.position.set(-3, 4.45, 0); roofSlab.userData.shell = true; roofSlab.userData.roof = true; root.add(roofSlab)
  // Soil cover is hideable independently to switch between buried and cutaway views.
  const soil = new THREE.Mesh(new THREE.PlaneGeometry(27.2, 19.2), new THREE.MeshStandardMaterial({ color: P.grass, roughness: .96, side: THREE.DoubleSide })); soil.rotation.x = -Math.PI / 2; soil.position.set(-3, 5.24, 0); soil.userData.shell = true; soil.userData.roof = true; root.add(soil)
  for (let i = 0; !opts.lowGpu && i < 11; i++) {
    const patch = new THREE.Mesh(new THREE.BoxGeometry(1.6 + (i % 3) * .6, .035, .22 + (i % 2) * .1), new THREE.MeshStandardMaterial({ color: i % 2 ? 0x608265 : 0x41694f, roughness: 1 }))
    patch.position.set(-14 + (i * 17 % 27), 5.255, -8 + (i * 13 % 16)); patch.userData.roof = true; patch.userData.shell = true; root.add(patch)
  }
  for (const z of [-9.08, 9.08]) {
    if (z < 0) { shellPB.box(4.25, 4.0, .1, -14.25, 2.15, z, M.concrete); shellPB.box(4.25, 4.0, .1, 8.25, 2.15, z, M.concrete) }
    else shellPB.box(26.4, 4.0, .1, -3, 2.15, z, M.concrete)
  }
  for (const x of [-16.08, 10.08]) shellPB.box(.1, 4.0, 18.2, x, 2.15, 0, M.concrete)
  const wallMeshes = shellPB.build(root); wallMeshes.forEach(m => { m.userData.shell = true; m.material.userData.shell = true })
  roofPB.build(root).forEach(m => { m.userData.shell = true; m.userData.roof = true })
  const waterWindow = new THREE.Mesh(new THREE.BoxGeometry(17.5, 2.15, .16), new THREE.MeshStandardMaterial({ color: P.effluentHi, roughness: .12, metalness: .08, transparent: true, opacity: .32, depthWrite: false }))
  waterWindow.position.set(-3, 2.2, -9.0); waterWindow.userData.shell = true; root.add(waterWindow)
  for (const x of [-11.8, 5.8]) pb.boxC(.18, 2.35, .22, x, 2.2, -9.16, M.stainless)
  // Chlorine residual probes hang in the final baffled channels; access rails protect the roof hatches.
  for (const [x, z] of [[4.2, 4.8], [8.0, -4.8]]) {
    pb.cyl(.045, 1.25, x, 2.8, z, M.stainless, 12); pb.cyl(.12, .18, x, 2.16, z, M.yellow, 14)
    pipe(pb, [x, 3.44, z], [x + .55, 4.25, z], .035, M.stainless)
  }
  for (const x of [-13, -7, -1, 5, 10]) {
    for (const dx of [-.78, .78]) pb.cyl(.025, .72, x + dx, 5.79, -7.2, M.railing, 8)
    pipe(pb, [x - .78, 6.16, -7.2], [x + .78, 6.16, -7.2], .025, M.yellow)
  }
  // Sodium hypochlorite room and dosing skid, separated by a low containment curb.
  pb.box(6.2, .22, 8.3, annexX, .2, -4.25, M.epoxy)
  for (const z of [-8.25, -.25]) pb.box(6.2, 3.1, .22, annexX, .3, z, M.concrete)
  for (const x of [10.0, 16.8]) pb.box(.22, 3.1, 8.0, x, .3, -4.25, M.concrete)
  for (let i = 0; i < 2; i++) {
    const z = -6.15 + i * 3.65
    pb.cyl(.78, 2.5, 12.15, 1.55, z, M.frp, 28); pb.cyl(.8, .15, 12.15, 2.85, z, M.steel, 24); pb.cyl(.08, .9, 12.9, 2.95, z, M.steel, 10)
    equip.push({ key: `hypo-tank-${i + 1}`, category: '次氯酸钠储罐', name: `${i + 1}号成品罐`, object: root })
    pb.box(1.25, .18, .8, 14.6, .42, z, M.steel); pb.boxC(.52, .62, .52, 14.6, 1.0, z, M.ivory); pb.cyl(.14, .26, 14.6, 1.45, z, M.motorBlue, 16); pb.cyl(.035, .65, 14.6, 1.9, z, M.pipeYellow, 10)
    equip.push({ key: `dosing-pump-${i + 1}`, category: '计量泵', name: `${i + 1}号加药计量泵`, object: root })
  }
  pipe(pb, [13.3, 2.1, -6.15], [15.6, 2.1, -6.15], .045, M.pipeYellow); pipe(pb, [13.3, 2.1, -2.5], [15.6, 2.1, -2.5], .045, M.pipeYellow)
  pb.box(1.05, 1.6, .48, 15.7, .3, -4.2, M.ivory); pb.boxC(.7, .36, .035, 15.7, 1.35, -3.94, M.screen)
  equip.push({ key: 'chlorine-analyzer', category: '余氯分析仪', name: '在线余氯分析仪', object: root })
  pb.build(root)
  const annexRoof = new THREE.Mesh(new THREE.BoxGeometry(6.7, .18, 8.5), M.roof.clone()); annexRoof.position.set(annexX, 3.58, -4.25); annexRoof.userData.roof = true; root.add(annexRoof)
  const lamps = signalTower(root, 16.6, 3.65, -.5, .25); applyLamps(lamps, opts.status || 'missing')
  label(root, '清水池 / 蛇形折流廊道', -3, 5.85, -10.2, 5); label(root, '次氯酸钠消毒加氯间', annexX, 4.05, -8.65, 4.2)
  root.userData.size = meta.size; root.userData.labelAnchor = new THREE.Vector3(0, 6.4, 0); root.userData.equip = equip; root.userData.shell = true
  let status = opts.status || 'missing', pct = null
  const updateState = state => {
    if (!state) return
    pct = state.tankPct == null || !Number.isFinite(Number(state.tankPct)) ? null : THREE.MathUtils.clamp(Number(state.tankPct) / 100, 0, 1)
    if (state.status) { status = state.status; applyLamps(lamps, status) }
  }
  root.userData.updateState = updateState
  root.userData.setTankLevel = value => updateState({ tankPct: value })
  root.userData.animate = (t, dt, state) => {
    if (state) updateState(state)
    water.visible = pct != null; waterWindow.visible = pct != null
    if (pct == null) return
    water.scale.y = 4.0 * pct; water.position.y = .35 + water.scale.y / 2
    waterMat.color.setHex(status === 'fault' ? P.foamDirty : P.effluent)
  }
  root.userData.animate(0, 0); return root
}
