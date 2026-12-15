import * as THREE from 'three'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'

export const meta = { type: 'hyd_sluice_gate', name: '水闸枢纽与生态鱼道', size: { w: 34, d: 42, h: 18 }, refs: [] }
const ZS = [-10, -5, 0, 5, 10]
const clamp = (v, a, b) => Math.max(a, Math.min(b, v))
const ratio = v => clamp(Number(v) > 1 ? Number(v) / 100 : Number(v) || 0, 0, 1)

export function build(opts = {}) {
  const group = new THREE.Group(), pb = new PartBuilder()
  group.name = opts.id || meta.type
  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 16.5, -17)
  group.userData.equip = []
  // Floor slab, upstream apron, stilling basin, piers and energy-dissipation blocks.
  pb.box(25, 1.5, 37, 0, 0, 0, M.concreteDark)
  pb.box(27, 0.55, 13, -17, -0.48, 0, M.concrete)
  pb.box(18, 0.65, 13, 15, -0.42, 0, M.concreteDark)
  pb.box(0.7, 0.95, 37, -12.5, 0.45, 0, M.concreteLight)
  pb.box(0.7, 0.95, 37, 12.5, 0.45, 0, M.concreteLight)
  for (const z of ZS) {
    pb.box(1.15, 9.5, 1.0, 0, 0.7, z - 2.5, M.concrete)
    pb.box(1.15, 9.5, 1.0, 0, 0.7, z + 2.5, M.concrete)
    pb.box(2.5, 0.65, 4.85, 0, 10, z, M.concreteLight)
    pb.box(0.32, 0.18, 4.3, -0.15, 5.8, z, M.rubber)
  }
  pb.box(2.0, 0.8, 30, 0, 10.5, 0, M.concreteDark)
  // Hoist gallery and the five winches are batched into a small number of meshes.
  pb.box(8, 5.0, 28, -2.8, 11.2, 0, M.wallPanel)
  pb.box(8.4, 0.5, 28.4, -2.8, 16.9, 0, M.roof)
  pb.box(5.7, 3.1, 0.14, 1.22, 12.1, -8.8, M.glass)
  pb.box(5.7, 3.1, 0.14, 1.22, 12.1, 8.8, M.glass)
  const drums = [], gates = []
  for (let i = 0; i < 5; i++) {
    const z = ZS[i], pivot = new THREE.Group()
    pivot.name = `第${i + 1}孔闸门`; pivot.position.set(-0.55, 9.0, z)
    const leaf = new THREE.Mesh(new THREE.BoxGeometry(0.55, 3.4, 4.72), M.steel.clone())
    leaf.name = `${i + 1}号钢闸门`; leaf.castShadow = true; leaf.userData.__equip = { key: `gate-${i + 1}`, category: '工作闸门', label: leaf.name }; pivot.add(leaf); group.add(pivot); gates.push({ pivot, leaf, target: 0 })
    const drum = new THREE.Mesh(new THREE.CylinderGeometry(0.38, 0.38, 3.7, 18), M.chrome)
    drum.rotation.x = Math.PI / 2; drum.position.set(-2.8, 15.5, z); drum.name = `第${i + 1}孔卷扬滚筒`; group.add(drum); drums.push(drum)
    for (const dz of [-1.68, 1.68]) pb.cyl(0.025, 5.9, -1.65, 12.1, z + dz, M.chrome, 8)
    group.userData.equip.push({ key: `hoist-${i + 1}`, category: '卷扬启闭机', label: `${i + 1}号卷扬机`, object: drum })
  }
  // Fishway: five stepped pools with baffles and a dedicated ecological bypass outlet.
  pb.box(7.0, 0.55, 31, 16.1, 0, 0, M.concrete)
  pb.box(0.45, 2.1, 31, 12.65, 0.2, 0, M.concreteLight)
  pb.box(0.45, 2.1, 31, 19.55, 0.2, 0, M.concreteLight)
  for (let i = 0; i < 5; i++) {
    const z = -12 + i * 6
    pb.box(5.8, 0.35, 0.38, 16.1, 0.15 + i * 0.24, z, M.concreteLight)
    pb.box(0.4, 1.5, 0.28, i % 2 ? 14.5 : 17.7, 0.35 + i * 0.24, z + 1.6, M.concrete)
  }
  pb.cyl(0.34, 2.2, 12.9, 5.1, -14.2, M.pipeGreen, 20, 0, 0, Math.PI / 2)
  pb.build(group)
  const roof = group.children.find(o => o.isMesh && o.geometry?.type === 'BoxGeometry' && o.position.y > 16)
  if (roof) { roof.name = '启闭机房屋顶'; roof.userData.roof = true }
  let openings = Array(5).fill(0)
  // Each staff gauge follows its own gate's actual lift.
  const gauge = new THREE.Group(); gauge.name = '闸门开启高度标尺'; gauge.userData.noPick = true
  const gaugeMat = new THREE.MeshBasicMaterial({ color: 0x9bd8e8 })
  const pointers = ZS.map(z => {
    const rail = new THREE.Mesh(new THREE.BoxGeometry(0.08, 4.6, 0.08), gaugeMat); rail.position.set(1.6, 11.2, z + 2.2); gauge.add(rail)
    for (let i = 0; i <= 4; i++) {
      const tick = new THREE.Mesh(new THREE.BoxGeometry(0.08, 0.035, i % 2 ? 0.3 : 0.48), gaugeMat)
      tick.position.set(1.6, 9 + i * 1.1, z + 2.2); gauge.add(tick)
    }
    const pointer = new THREE.Mesh(new THREE.BoxGeometry(0.12, 0.12, 0.58), new THREE.MeshBasicMaterial({ color: 0xffd166 }))
    pointer.position.set(1.6, 9, z + 2.2); gauge.add(pointer); return pointer
  }); group.add(gauge)
  group.userData.gateOpeningHeight = 0
  function updateState(state = {}) {
    const src = state.openings ?? state.openingPct ?? state.opening
    if (Array.isArray(src)) openings = ZS.map((_, i) => ratio(src[i]))
    else if (src !== undefined) openings = ZS.map(() => ratio(src))
    gates.forEach((gate, i) => { gate.target = openings[i] * 4.4 })
    const meanOpening = openings.reduce((sum, value) => sum + value, 0) / openings.length
    group.userData.gateOpeningHeight = meanOpening * 4.4
    group.userData.gateState = state.status || (openings.some(v => v > 0.01) ? '泄流' : '待机')
  }
  group.userData.updateState = updateState
  group.userData.animate = (t, dt) => {
    gates.forEach((gate, i) => { gate.pivot.position.y += (9 + gate.target - gate.pivot.position.y) * (1 - Math.exp(-Math.max(0, dt) * 2.6)); drums[i].rotation.z = t * (openings[i] > 0.01 ? 1.2 : 0.08); gate.leaf.material.color.setHex(openings[i] > 0.01 ? P.run : P.steel) })
    pointers.forEach((pointer, index) => { pointer.position.y = gates[index].pivot.position.y })
  }
  updateState(opts.state || {})
  return group
}
