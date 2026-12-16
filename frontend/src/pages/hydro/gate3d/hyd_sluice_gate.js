import * as THREE from 'three'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { M } from '../../wwtp/twin3d/core/materials.js'

export const meta = { type: 'hyd_sluice_gate', name: '三孔节制闸与海漫消能', size: { w: 42, d: 58, h: 21 }, refs: [] }
const BAYS = [-7, 0, 7]
const LOW_GPU_TRIANGLE_BUDGET = 20000
const clamp = (v, a, b) => Math.max(a, Math.min(b, v))
const ratio = v => clamp(Number(v) > 1 ? Number(v) / 100 : Number(v) || 0, 0, 1)

export function build(opts = {}) {
  const lowGpu = !!opts.lowGpu
  const group = new THREE.Group()
  group.name = opts.id || meta.type
  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 17, -23)
  group.userData.equip = []
  const material = (source, name) => { const value = source.clone(); value.name = name; return value }
  const addBox = (name, size, position, mat, parent = group) => {
    const mesh = new THREE.Mesh(new THREE.BoxGeometry(...size), mat)
    mesh.name = name; mesh.position.set(...position); mesh.castShadow = true; mesh.receiveShadow = true; parent.add(mesh); return mesh
  }
  const addRail = (name, a, b, radius, mat, parent = group) => {
    const start = new THREE.Vector3(...a), end = new THREE.Vector3(...b), delta = end.clone().sub(start)
    const mesh = new THREE.Mesh(new THREE.CylinderGeometry(radius, radius, delta.length(), 8), mat)
    mesh.name = name; mesh.position.copy(start).add(end).multiplyScalar(0.5); mesh.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), delta.normalize()); mesh.castShadow = true; parent.add(mesh); return mesh
  }
  const addTree = (x, z, scale = 1) => {
    const tree = new THREE.Group(); tree.position.set(x, 3.14, z); tree.scale.setScalar(scale); tree.name = '岸顶绿化树木'
    const trunk = new THREE.Mesh(new THREE.CylinderGeometry(0.16, 0.23, 2.1, 8), material(M.brick, '树干')); trunk.position.y = 1.05; trunk.castShadow = true; tree.add(trunk)
    for (let i = 0; i < 5; i++) { const crown = new THREE.Mesh(new THREE.IcosahedronGeometry(i === 0 ? 1.2 : 0.9, 1), material(M.grass, '树冠')); crown.position.set(Math.cos(i * 2.4) * (i ? 0.65 : 0), 2.3 + (i % 3) * 0.42, Math.sin(i * 2.4) * 0.6); crown.scale.set(1, 0.85, 0.92); crown.castShadow = true; tree.add(crown) }
    group.add(tree)
  }

  const bedrock = new THREE.MeshStandardMaterial({ color: 0x36454f, roughness: 0.98 })
  const weathered = new THREE.MeshStandardMaterial({ color: 0x637065, roughness: 1 })
  addBox('闸基三米深岩质地质底座', [68, 3, 54], [0, -2.55, 0], bedrock)
  addBox('闸基上部风化岩层', [68, 0.4, 54], [0, -0.85, 0], weathered)
  for (const sign of [-1, 1]) {
    addBox('两岸护坡实体岩基', [13, 1.6, 38], [sign * 22.4, 0.13, 0], weathered)
    addBox('岸顶绿化实体土层', [12, 1.7, 37], [sign * 22.5, 1.92, 0], M.grass)
  }

  // 河床铺盖、消力池和海漫防冲槽。
  addBox('河底钢筋混凝土铺盖', [29, 0.8, 52], [0, -0.62, 0], M.concreteDark)
  addBox('闸前混凝土铺盖', [29, 0.45, 13], [-12, -0.18, 0], M.concreteLight)
  addBox('下游消力池底板', [27, 0.65, 15], [13, -0.28, 0], M.concrete)
  addBox('消力池末端尾坎', [0.8, 0.85, 26], [25.6, 0.28, 0], M.concreteTop)
  for (let z = -10; z <= 10; z += 4) {
    addBox('消力池矩形消力墩', [0.72, 0.88, 0.72], [8.2, 0.48, z], M.concreteLight)
    addBox('消力池二排消力墩', [0.72, 0.68, 0.72], [11.2, 0.38, z + 2], M.concreteTop)
  }
  addBox('海漫抛石防冲槽', [25, 0.5, 10], [25, -0.36, 0], M.grass)
  for (let i = 0; i < (lowGpu ? 24 : 56); i++) {
    const seed = (i * 9301 + 49297) % 233280, seed2 = (i * 17389 + 87131) % 233280, seed3 = (i * 2311 + 117) % 233280
    const x = 16 + seed / 233280 * 18, z = -12 + seed2 / 233280 * 24, s = 0.24 + seed3 / 233280 * 0.62
    const stone = new THREE.Mesh(new THREE.DodecahedronGeometry(s, 0), material(i % 3 ? M.concreteDark : M.concreteLight, '海漫块石'))
    stone.position.set(x, -0.06 + ((seed + seed3) % 233280) / 233280 * 0.17, z); stone.rotation.set(seed / 20000, seed2 / 78000, seed3 / 20000); stone.castShadow = true; group.add(stone)
  }

  // 两岸翼墙及斜坡草地护岸。
  for (const sign of [-1, 1]) {
    const side = sign < 0 ? '左岸' : '右岸'
    const wing = addBox(`${side}浆砌石翼墙`, [1.35, 5.2, 24], [sign * 15.4, 2.1, -1], M.brick)
    wing.rotation.x = sign * -0.08
    const slope = new THREE.Mesh(new THREE.BoxGeometry(13, 0.34, 35), material(M.grass, `${side}草坡`))
    slope.name = `${side}斜坡草地护岸`; slope.position.set(sign * 22.4, 0.72, 0); slope.rotation.z = sign * -0.3; slope.receiveShadow = true; group.add(slope)
    addBox(`${side}岸顶巡查路`, [12, 0.36, 37], [sign * 22.5, 2.95, 0], M.asphalt)
    addRail(`${side}岸边安全栏杆`, [sign * 16.9, 3.3, -18], [sign * 16.9, 3.3, 18], 0.07, M.railing)
    for (let i = 0; i < 7; i++) addTree(sign * (19 + (i % 2) * 3), -16 + i * 5.2, 0.8 + (i % 3) * 0.12)
  }

  // 三孔闸墩、弧形导水鼻、检修门槽和工作桥。
  const pierZs = [-11, -3.5, 3.5, 11]
  for (let i = 0; i < pierZs.length; i++) {
    const z = pierZs[i], pier = new THREE.Group(); pier.name = `闸墩${i + 1}`; pier.position.z = z
    addBox(`闸墩${i + 1}墩身`, [29, 12.2, 1.55], [0, 5.7, 0], M.concreteLight, pier)
    const nose = new THREE.Mesh(new THREE.CylinderGeometry(0.75, 0.75, 29, 20, 1, false, 0, Math.PI), material(M.concrete, '圆弧导水鼻'))
    nose.rotation.z = Math.PI / 2; nose.position.set(0, 5.7, 0); nose.castShadow = true; pier.add(nose)
    for (const y of [1.2, 4.2, 7.2, 10.2]) {
      const joint = addBox(`闸墩${i + 1}分层施工缝`, [28.7, 0.045, 0.018], [0, y, -0.79], M.concreteDark, pier)
      joint.userData.noPick = true
    }
    for (const slotZ of [-0.48, 0.48]) addBox(`闸墩${i + 1}检修门槽`, [0.22, 6.3, 0.2], [0, 7.1, slotZ], M.steelBlue, pier)
    for (const slotZ of [-0.62, 0.62]) {
      addBox(`闸墩${i + 1}门槽不锈钢埋件`, [0.12, 6.5, 0.08], [0.02, 7.05, slotZ], M.stainless, pier)
      addBox(`闸墩${i + 1}检修叠梁槽`, [0.2, 6.3, 0.16], [0.15, 7.05, slotZ * 0.68], M.steel, pier)
    }
    group.add(pier)
  }
  addBox('交通工作桥桥面', [31.5, 0.7, 3.2], [0, 12.3, 0], M.concreteTop)
  for (let z of [-1.35, 1.35]) {
    addRail('工作桥黄色安全栏杆横杆', [-15.4, 13.3, z], [15.4, 13.3, z], 0.065, M.railing)
    for (let x = -15; x <= 15; x += 2.5) addRail('工作桥栏杆立柱', [x, 12.65, z], [x, 13.3, z], 0.055, M.railing)
  }
  for (const z of [-1.72, 1.72]) {
    addBox('检修交通桥预制缘石', [31.5, 0.24, 0.18], [0, 12.77, z], M.concreteLight)
    for (let x = -15; x <= 15; x += 1.25) addBox('检修桥预制栏杆立柱', [0.12, 0.78, 0.12], [x, 12.92, z], M.concreteTop)
    addRail('检修桥预制栏杆扶手', [-15.4, 13.34, z], [15.4, 13.34, z], 0.055, M.concreteTop)
  }
  for (const x of [-12, 0, 12]) {
    addRail('交通桥路灯灯杆', [x, 12.75, 0], [x, 15.1, 0], 0.075, M.steel)
    addRail('交通桥路灯悬臂', [x, 15.05, 0], [x + 0.52, 15.05, 0], 0.045, M.steel)
    addBox('交通桥LED灯具', [0.42, 0.12, 0.22], [x + 0.68, 14.99, 0], M.white)
  }

  // 钢结构启闭机房、百叶窗、排风和可剖切屋顶。
  const house = new THREE.Group(); house.name = '钢结构卷扬启闭机房'; house.position.set(0, 13.1, 0); group.add(house)
  addBox('机房后墙', [30, 4.7, 0.28], [0, 2.3, 1.45], M.wallPanel, house)
  for (const x of [-14.8, 14.8]) addBox('机房端墙', [0.28, 4.7, 3.2], [x, 2.3, 0], M.wallPanel, house)
  for (let x = -12.5; x <= 12.5; x += 2.5) {
    addBox('机房窗格深色玻璃', [1.95, 2.15, 0.1], [x, 2.55, -1.52], M.steelBlue, house)
    for (const dx of [-1.02, 0, 1.02]) addBox('机房竖向铝窗框', [0.07, 2.3, 0.14], [x + dx, 2.55, -1.63], M.concreteLight, house)
    for (const y of [1.4, 2.55, 3.7]) addBox('机房横向铝窗框', [2.1, 0.07, 0.14], [x, y, -1.63], M.concreteLight, house)
    for (let y = 0.65; y < 1.2; y += 0.16) addBox('机房通风百叶片', [1.9, 0.06, 0.24], [x, y, -1.6], M.chrome, house)
  }
  const roof = addBox('启闭机房屋顶', [31.5, 0.56, 4.5], [0, 4.8, 0], material(M.roof, '可剖切机房屋顶'), house); roof.userData.roof = true
  for (const z of [-2.3, 2.3]) {
    addBox('启闭机房女儿墙', [31.5, 0.42, 0.16], [0, 4.72, z], M.concreteTop, house)
    addBox('启闭机房檐口压顶', [31.7, 0.12, 0.28], [0, 4.96, z], M.roofLight, house)
  }
  addBox('机房内卷扬设备检修平台', [29.2, 0.16, 3.15], [0, 0.28, 0], M.concreteDark, house)
  for (const x of [-14.2, 14.2]) addBox('屋架端部钢柱', [0.22, 4.2, 0.22], [x, 2.2, 0.95], M.steel, house)
  for (let x = -13; x <= 13; x += 2.6) addBox('机房檐口雨棚', [2.4, 0.16, 1.35], [x, 4.08, -2.45], M.roofLight, house)
  const fan = new THREE.Mesh(new THREE.CylinderGeometry(0.55, 0.55, 0.62, 16), material(M.steel, '屋顶排风机')); fan.position.set(12, 5.35, 0.2); house.add(fan)
  const gates = [], drums = [], ropes = []
  for (let i = 0; i < BAYS.length; i++) {
    const z = BAYS[i], pivot = new THREE.Group(); pivot.name = `第${i + 1}孔平板钢闸门`; pivot.position.set(-0.15, 0, z); group.add(pivot)
    const leaf = addBox(`${i + 1}号钢闸门门叶`, [0.55, 4.4, 8.9], [0, 2.2, 0], material(M.steel, `闸门${i + 1}门叶`), pivot)
    leaf.userData.__equip = { key: `gate-${i + 1}`, category: '工作闸门', label: leaf.name }
    // 门叶加强肋与底缘止水橡皮。
    for (const y of [0.7, 1.55, 2.4, 3.25]) addBox('闸门水平工字钢加强肋', [0.18, 0.2, 8.82], [0, y, 0], M.chrome, pivot)
    for (const dz of [-2.8, 0, 2.8]) addBox('闸门竖向工字钢加强肋', [0.16, 4.28, 0.2], [0, 2.17, dz], M.steelBlue, pivot)
    addBox('闸门底缘止水橡皮', [0.15, 0.28, 8.95], [0.26, 0.08, 0], M.rubber, pivot)
    const drum = new THREE.Mesh(new THREE.CylinderGeometry(0.32, 0.32, 8.8, 20), material(M.chrome, `第${i + 1}孔卷扬滚筒`)); drum.rotation.x = Math.PI / 2; drum.position.set(0, 17.5, z); drum.castShadow = true; group.add(drum); drums.push(drum)
    // Visible machine train: twin bearing pedestals, gearbox, motor and local control cabinet.
    for (const dz of [-3.55, 3.55]) {
      addBox(`${i + 1}号卷扬机轴承座`, [1.05, 0.72, 0.62], [0, 4.15, z + dz], M.steelBlue, house)
      const flange = new THREE.Mesh(new THREE.CylinderGeometry(0.46, 0.46, 0.2, 16), material(M.chrome, '滚筒端法兰'))
      flange.rotation.x = Math.PI / 2; flange.position.set(0, 4.4, z + dz); house.add(flange)
    }
    addBox(`${i + 1}号启闭机减速箱`, [1.55, 1.05, 1.5], [-1.45, 4.05, z], M.steel, house)
    const motor = new THREE.Mesh(new THREE.CylinderGeometry(0.48, 0.48, 1.45, 16), material(M.steelBlue, '卷扬驱动电机')); motor.rotation.z = Math.PI / 2; motor.position.set(-2.65, 4.28, z); house.add(motor)
    for (let fin = 0; fin < 5; fin++) addBox('电机散热筋', [0.07, 0.72, 1.05], [-3.25 + fin * 0.24, 4.28, z], M.chrome, house)
    addBox(`${i + 1}号闸门配电控制柜`, [0.9, 1.65, 1.1], [2.8, 4.05, z], M.wallPanel, house)
    addBox('启闭控制柜状态屏', [0.05, 0.34, 0.43], [3.28, 4.38, z], M.cyan, house)
    for (let bolt = -1; bolt <= 1; bolt++) {
      const anchor = new THREE.Mesh(new THREE.CylinderGeometry(0.08, 0.08, 0.08, 8), material(M.copper, '启闭滚筒固定螺栓'))
      anchor.rotation.x = Math.PI / 2; anchor.position.set(0, 4.4, z + bolt * 3.4); house.add(anchor)
    }
    const rope = addRail('闸门左吊点启闭钢丝绳', [0, 17.1, z - 2.8], [0, 9.8, z - 2.8], 0.045, M.chrome); ropes.push(rope)
    const rope2 = addRail('闸门右吊点启闭钢丝绳', [0, 17.1, z + 2.8], [0, 9.8, z + 2.8], 0.045, M.chrome); ropes.push(rope2)
    for (const dz of [-2.8, 2.8]) {
      addRail('双吊点钢丝绳穿板导向套', [0, 15.35, z + dz], [0, 15.65, z + dz], 0.13, M.steelBlue, house)
      const pulley = new THREE.Mesh(new THREE.TorusGeometry(0.24, 0.07, lowGpu ? 5 : 8, lowGpu ? 10 : 16), material(M.chrome, '双吊点导向滑轮'))
      pulley.position.set(0, 16.15, z + dz); pulley.rotation.y = Math.PI / 2; group.add(pulley)
    }
    addRail('闸门启闭吊杆', [0.2, 9.5, z + 2.8], [0.2, 7.7, z + 2.8], 0.09, M.steelBlue)
    gates.push({ pivot, leaf, rope, rope2, target: 0 })
    group.userData.equip.push({ key: `hoist-${i + 1}`, category: '卷扬启闭机', label: `${i + 1}号卷扬机`, object: drum })
  }
  // 闸前、闸后电子水尺板及 0–4.40 m 开度机械标尺。
  const gauge = new THREE.Group(); gauge.name = '闸门开启高度标尺'; gauge.userData.noPick = true
  const gaugeMat = new THREE.MeshBasicMaterial({ color: 0xdff8ff }), pointerMat = new THREE.MeshBasicMaterial({ color: 0xffca59 })
  const pointers = BAYS.map((z, index) => {
    const x = 1.15 + index * 0.08
    for (const [labelX, label] of [[-16.2, '上游闸前电子水尺牌'], [16.2, '下游闸后电子水尺牌']]) {
      addBox(label, [0.18, 4.85, 2.5], [labelX, 2.05, z], M.steelBlue)
      for (let tick = 0; tick <= 8; tick++) {
        const mark = addBox('水位尺刻度线', [0.08, 0.045, tick % 2 ? 0.3 : 0.52], [labelX + (labelX < 0 ? 0.12 : -0.12), 0.2 + tick * 0.46, z - 0.8], tick % 2 ? M.concreteLight : M.white)
        mark.userData.noPick = true
      }
    }
    const rail = new THREE.Mesh(new THREE.BoxGeometry(0.08, 4.6, 0.08), gaugeMat); rail.position.set(x, 9, z + 4.45); gauge.add(rail)
    for (let tick = 0; tick <= 4; tick++) { const mark = new THREE.Mesh(new THREE.BoxGeometry(0.08, 0.035, tick % 2 ? 0.3 : 0.48), gaugeMat); mark.position.set(x, 6.8 + tick * 1.1, z + 4.45); gauge.add(mark) }
    const pointer = new THREE.Mesh(new THREE.BoxGeometry(0.12, 0.12, 0.58), pointerMat); pointer.name = `第${index + 1}孔开度指针`; pointer.position.set(x, 6.8, z + 4.45); gauge.add(pointer); return pointer
  }); group.add(gauge)
  const headBoards = []
  for (const x of [-16.31, 16.31]) {
    const board = addBox(x < 0 ? '上游闸前水位水头差电子牌' : '下游闸后水位水头差电子牌', [0.12, 0.82, 2.3], [x, 5.2, 0], M.screen)
    const bars = []; for (let i = 0; i < 5; i++) bars.push(addBox('电子水尺动态水位指示灯', [0.05, 0.08, 0.22], [x + (x < 0 ? 0.08 : -0.08), 4.93 + i * 0.13, -0.67 + i * 0.32], M.heatGlow))
    headBoards.push({ board, bars, upstream: x < 0 })
  }
  // 下游生态基流涵管与鱼道。
  const pipe = new THREE.Mesh(new THREE.CylinderGeometry(0.45, 0.45, 4.4, 24), material(M.pipeGreen, '生态基流小涵管')); pipe.rotation.z = Math.PI / 2; pipe.position.set(14.2, 1.05, -13); pipe.castShadow = true; group.add(pipe)
  for (const x of [12.1, 16.35]) { const collar = new THREE.Mesh(new THREE.CylinderGeometry(0.57, 0.57, 0.24, 24), material(M.concreteLight, '涵管端口')); collar.rotation.z = Math.PI / 2; collar.position.set(x, 1.05, -13); group.add(collar) }
  addBox('生态鱼道底板', [5.3, 0.45, 27], [20.1, 0.35, -13], M.concrete)
  for (const x of [17.45, 22.75]) addBox('生态鱼道侧墙', [0.42, 1.55, 27], [x, 0.75, -13], M.concreteLight)
  for (let i = 0; i < 5; i++) addBox('鱼道分级消能隔板', [4.8, 0.42, 0.34], [20.1, 0.55 + i * 0.08, -23 + i * 5], M.concreteLight)

  group.userData.gateOpeningHeight = 0
  function updateState(state = {}) {
    const src = state.openings ?? state.openingPct ?? state.opening
    const openings = Array.isArray(src) ? BAYS.map((_, i) => ratio(src[i])) : BAYS.map(() => ratio(src))
    gates.forEach((gate, i) => { gate.target = openings[i] * 4.4 })
    group.userData.gateOpeningHeight = openings.reduce((sum, value) => sum + value, 0) / openings.length * 4.4
    group.userData.gateState = state.status || (openings.some(v => v > 0.01) ? '泄流' : '待机')
    const upstream = Number(state.upstream ?? 12.4), downstream = Number(state.downstream ?? 6.8)
    group.userData.hydraulics = { upstream, downstream, head: Math.max(0, upstream - downstream) }
    headBoards.forEach(({ bars, upstream: isUpstream }) => { const level = isUpstream ? upstream : downstream; bars.forEach((bar, i) => { bar.visible = level >= 5.5 + i * 1.1 }) })
  }
  group.userData.updateState = updateState
  group.userData.animate = (t, dt) => {
    gates.forEach((gate, i) => {
      gate.pivot.position.y += (gate.target - gate.pivot.position.y) * (1 - Math.exp(-Math.max(0, dt) * 2.8))
      gate.rope.scale.y = clamp(1 - gate.target / 15, 0.45, 1)
      gate.rope2.scale.y = gate.rope.scale.y
      drums[i].rotation.z = t * (gate.target > 0.03 ? 1.1 : 0.06)
      gate.leaf.material.color.setHex(gate.target > 0.03 ? P.run : P.steel)
      pointers[i].position.y = 6.8 + gate.target
    })
  }
  updateState(opts.state || {})
  return group
}
