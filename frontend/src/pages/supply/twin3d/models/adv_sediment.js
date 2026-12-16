// 米制模型：底面 y=0，配水与澄清水沿 +X，检修操作面 +Z。
import * as THREE from 'three'
import { P } from '../../../wwtp/twin3d/core/palette.js'
import { M } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../../wwtp/twin3d/core/builder.js'
import { statusRing, setRingStatus } from '../../../wwtp/twin3d/core/common.js'

export const meta = {
  type: 'adv_sediment', name: '斜管沉淀池', size: { w: 36, d: 16, h: 6 },
  refs: ['本地建模参考：wwtp/twin3d/models/aao_tank.js、high_eff_sed.js', '构造示意：穿孔配水墙、60°蜂窝斜管、行车刮吸泥机、不锈钢锯齿集水堰'],
}
function pipe(pb, a, b, radius, mat) {
  const pathInput = Array.isArray(a[0]), points = pathInput ? a : [a, b]
  const tubeRadius = pathInput ? b : radius, tubeMaterial = pathInput ? radius : mat
  for (let i = 1; i < points.length; i++) {
    const va = new THREE.Vector3(...points[i - 1]), vb = new THREE.Vector3(...points[i]), v = vb.clone().sub(va), length = v.length()
    if (length < 0.001) continue
    const e = new THREE.Euler().setFromQuaternion(new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 1, 0), v.clone().normalize())), mid = va.add(vb).multiplyScalar(0.5)
    pb.add(new THREE.CylinderGeometry(tubeRadius, tubeRadius, length, 10), tubeMaterial, mid.x, mid.y, mid.z, e.x, e.y, e.z)
  }
}
function trellisTexture() {
  const c = document.createElement('canvas'); c.width = c.height = 256; const g = c.getContext('2d')
  g.fillStyle = '#b8c9d6'; g.fillRect(0, 0, 256, 256); g.strokeStyle = '#637d91'; g.lineWidth = 2
  const r = 13, dx = 22.5, dy = 19.5
  for (let row = -1; row < 15; row++) for (let col = -1; col < 13; col++) {
    const x = col * dx + (row % 2) * dx / 2, y = row * dy
    g.beginPath(); for (let k = 0; k < 6; k++) { const a = k * Math.PI / 3; g[k ? 'lineTo' : 'moveTo'](x + r * Math.cos(a), y + r * Math.sin(a)) }; g.closePath(); g.stroke()
  }
  const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; t.wrapS = t.wrapT = THREE.RepeatWrapping; t.repeat.set(4, 2); return t
}
function cutaway() {
  const g = new THREE.Group(); g.name = '局部剖视外壳'
  const p = new PartBuilder(), mat = M.glassTint.clone(); mat.opacity = 0.12
  const steelBlue = M.steel.clone(); steelBlue.color.setHex(P.steelBlue)
  p.box(8.8, 4.65, 0.08, -5.6, 2.65, -7.32, mat)
  p.box(0.08, 4.65, 15.4, -10.02, 2.65, 0, mat)
  for (const z of [-7.15, 7.15]) p.box(0.18, 4.75, 0.18, -1.2, 2.6, z, steelBlue)
  const meshes = p.build(g); meshes.forEach(m => { m.userData.shell = true; m.material.side = THREE.DoubleSide })
  return g
}
export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder(), equip = [], media = new THREE.Group(); media.name = '60°蜂窝斜管填料组'
  const lowGpu = Boolean(opts.lowGpu || opts.engine?.lowGpu || opts.lowEnd), detail = !lowGpu
  if (detail) group.userData.detailTier = 'industrial'
  const steelBlue = M.steel.clone(); steelBlue.color.setHex(P.steelBlue)
  const sludge = M.sludge.clone(); sludge.color.setHex(P.sludgeCake)
  const floor = 0.35, WL = 4.75
  pb.box(36, 0.38, 16, 0, 0, 0, M.concreteDark)
  for (const z of [-7.7, 7.7]) { pb.box(35.5, 5.25, 0.5, 0, floor, z, M.concreteLight); pb.boxC(35.8, 0.14, 0.56, 0, 5.58, z, M.concreteLight) }
  for (const x of [-17.7, 17.7]) pb.box(0.5, 5.25, 15, x, floor, 0, M.concrete)
  // 穿孔花墙与入水槽，过孔在水面下分层均匀布置。
  pb.box(0.62, 4.8, 14.7, -13.5, floor, 0, M.concrete)
  for (let z = -6.9; z <= 6.9; z += detail ? 0.58 : 1.15) for (const y of (detail ? [1.05, 1.8, 2.55, 3.3, 4.05] : [1.3, 2.8, 4.05])) {
    pb.cyl(0.105, 0.05, -13.15, y, z, M.darkGray, detail ? 12 : 6, 0, 0, Math.PI / 2)
    pb.cyl(0.16, 0.035, -13.15, y, z, M.chrome, detail ? 16 : 8, 0, 0, Math.PI / 2)
  }
  pb.box(3.2, 0.22, 14.5, -15.6, 5.12, 0, M.steel)
  for (let z = -6.9; z < 7; z += 0.5) pb.box(0.055, 0.1, 0.035, -15.6, 5.3, z, M.chrome)
  // Repeated inclined tube walls are instanced into six supported media banks.
  const mediaMat = new THREE.MeshStandardMaterial({ color: '#b8c9d6', roughness: 0.55, metalness: 0.22, side: THREE.DoubleSide })
  const wallGeo = new THREE.BoxGeometry(0.045, 1.15, 0.045), dummy = new THREE.Object3D()
  for (let bank = 0; bank < (detail ? 6 : 3); bank++) {
    const bankCount = detail ? 6 : 3, rowCount = detail ? 6 : 3, colCount = detail ? 14 : 8
    const x = -9.9 + bank * (detail ? 3.15 : 6.3)
    pb.boxC(2.95, 0.1, 13.8, x, 3.82, 0, M.steel)
    const walls = new THREE.InstancedMesh(wallGeo, mediaMat, 2 * rowCount * colCount)
    let instance = 0
    for (const sign of [-1, 1]) for (let row = 0; row < rowCount; row++) for (let col = 0; col < colCount; col++) {
      const z = -6.2 + col * (12.4 / (colCount - 1)) + (row % 2) * 0.12
      dummy.position.set(x + (row - (rowCount - 1) / 2) * 0.45, 4.2 + sign * (row - (rowCount - 1) / 2) * 0.13, z)
      dummy.rotation.set(0, 0, sign * Math.PI / 3)
      dummy.updateMatrix(); walls.setMatrixAt(instance++, dummy.matrix)
    }
    walls.instanceMatrix.needsUpdate = true; walls.computeBoundingSphere(); walls.name = '60度交错斜管壁组'; media.add(walls)
    for (const z of (detail ? [-6.8, -3.4, 0, 3.4, 6.8] : [-6.8, 0, 6.8])) pb.boxC(0.12, 0.55, 0.12, x, 4.18, z, M.steel)
  }
  // 池底泥斗、落泥孔和沿池长布置的吸泥总管。
  for (let z = -5.7; z <= 5.71; z += 2.85) {
    pb.add(new THREE.CylinderGeometry(0.22, 0.8, 0.95, 4, 1, true), M.concrete, -2.5, 0.78, z, Math.PI, 0, 0)
    pb.cyl(0.09, 0.9, -2.5, 0.6, z, M.pipeBrown, 10)
  }
  pipe(pb, [-2.5, 0.65, -6], [13.9, 0.65, -6], 0.13, M.pipeBrown)
  pipe(pb, [13.9, 0.65, -6], [13.9, 1.0, -6], 0.13, M.pipeBrown)
  // Settled blanket is deepest at the inlet and thins toward clarified water.
  for (const [x, w, depth] of [[-14.8, 4.6, 0.48], [-7.0, 9.2, 0.35], [3.5, 11.2, 0.22]]) {
    const blanket = new THREE.Mesh(new THREE.BoxGeometry(w, 0.08, 13.5), sludge.clone())
    blanket.material.transparent = true; blanket.material.opacity = 0.88
    blanket.position.set(x, floor + depth * 0.5, 0); group.add(blanket)
  }
  // +X 出水端集水槽，密排三角齿组成连续锯齿溢流堰。
  const weir = M.chrome.clone(); weir.emissive.setHex(P.effluent); weir.emissiveIntensity = 0.08
  const teeth = new PartBuilder()
  for (let z = -6.5; z <= 6.5; z += 2.15) {
    pb.boxC(5.3, 0.24, 0.48, 14.85, 5.02, z, M.chrome)
    pb.boxC(5.3, 0.33, 0.07, 14.85, 5.3, z - 0.2, M.chrome)
    for (let x = 12.3; x <= 17.4; x += detail ? 0.26 : 0.52) {
      const shape = new THREE.Shape(); shape.moveTo(-0.12, 0.11); shape.lineTo(0.12, 0.11); shape.lineTo(0, -0.12); shape.closePath()
      teeth.add(new THREE.ShapeGeometry(shape), weir, x, 5.51, z - 0.22, -Math.PI / 2, 0, 0)
    }
  }
  // Collection slots discharge to valved sludge lines in a recessed end chamber.
  for (const z of [-6.5, -4.35, -2.15, 0, 2.15, 4.35, 6.5]) {
    pipe(pb, [[17.1, 4.95, z], [17.72, 4.95, z]], 0.075, M.chrome)
    pb.cyl(0.15, 0.08, 17.36, 4.95, z, M.steel, 12, 0, 0, Math.PI / 2)
  }
  // 电动排泥阀井：阀体、执行器与可开启检修盖板。
  pb.boxC(0.9, 0.32, 1.35, 17.1, 0.65, -6.8, M.concreteDark)
  pb.boxC(0.72, 0.06, 1.15, 17.1, 0.84, -6.8, M.concreteLight)
  for (const z of [-7.18, -6.42]) {
    pb.cyl(0.17, 0.24, 17.1, 0.47, z, M.pipeBrown, 12)
    pb.cyl(0.11, 0.28, 17.1, 0.78, z, M.motorBlue, 12)
    pb.boxC(0.34, 0.1, 0.1, 17.1, 0.95, z, M.chrome)
  }
  // 导轨、端梁、箱形桁架、刮板、传动轮和吸泥虹吸管作为一组行车往复。
  for (const z of [-7.15, 7.15]) { pb.boxC(34.6, 0.2, 0.27, 0, 5.82, z, steelBlue); pb.boxC(34.5, 0.08, 0.4, 0, 5.96, z, M.chrome) }
  const bridge = new THREE.Group(); bridge.name = '桁车式刮吸泥机'
  const bp = new PartBuilder()
  const workLamps = []
  bp.boxC(3.1, 0.22, 14.4, 0, 5.72, 0, steelBlue)
  for (const z of [-6.9, 6.9]) {
    bp.boxC(3.1, 0.28, 0.22, 0, 5.9, z, M.yellow)
    bp.boxC(0.18, 0.45, 0.18, 0, 5.57, z, M.steel)
    for (const x of [-1.35, 1.35]) bp.cyl(0.24, 0.16, x, 5.82, z, M.rubber, 16, Math.PI / 2)
  }
  for (const x of [-1.1, 1.1]) {
    bp.boxC(0.16, 0.35, 13.5, x, 5.35, 0, M.steel)
    bp.boxC(0.08, 0.15, 13.1, x, 2.9, 0, sludge)
    for (let z = -6.4; z <= 6.4; z += detail ? 0.65 : 1.3) bp.boxC(0.055, 2.45, 0.055, x, 4.2, z, M.steel)
  }
  bp.cyl(0.34, 0.36, 0.3, 5.9, 0, M.motorBlue, 18)
  bp.add(new THREE.TorusGeometry(0.48, 0.065, 8, 24, Math.PI), M.pipeBrown, 0.65, 4.15, 0, 0, 0, Math.PI / 2)
  // Power cable drum, flanged sides and a visible lead to the traveling bridge.
  bp.cyl(0.3, 0.52, -0.72, 5.4, 6.25, M.darkGray, 18, Math.PI / 2)
  for (const x of [-1.02, -0.42]) bp.cyl(0.43, 0.08, x, 5.4, 6.25, M.chrome, 18, Math.PI / 2)
  for (let k = 0; k < 8; k++) { const a = k * Math.PI / 4; bp.boxC(0.045, 0.7, 0.045, -0.72, 5.4 + Math.sin(a) * 0.33, 6.25, M.steel, 0, 0, a) }
  pipe(bp, [[-0.72, 5.4, 6.25], [-0.1, 5.4, 6.25], [0.8, 5.4, 7.0]], 0.035, M.pipeBrown)
  // Paired work lights face the scraper blades and remain visible in the cutaway.
  for (const z of [-5.8, 5.8]) {
    const lamp = new THREE.Mesh(new THREE.SphereGeometry(0.12, 12, 8), new THREE.MeshStandardMaterial({ color: '#fff1b4', emissive: '#ffd45a', emissiveIntensity: 1.3 }))
    lamp.position.set(0.92, 5.35, z); bridge.add(lamp); workLamps.push(lamp)
    bp.boxC(0.5, 0.13, 0.32, 0.92, 5.35, z, M.darkGray)
  }
  pipe(bp, [[0.65, 4.15, 0], [0.65, 3.5, 0], [0.65, 3.5, 6.4], [0.65, 1.05, 6.4]], 0.075, M.pipeBrown)
  bp.build(bridge); bridge.position.x = -15.8; group.add(bridge)
  equip.push({ key: 'travelling-scraper', category: '刮吸泥机', name: bridge.name, object: bridge })
  equip.push({ key: 'lamella-media', category: '沉淀填料', name: '60°蜂窝斜管填料组', object: media })
  // 水面依次呈进水浊黄绿、澄清青绿和清澈出水；各自使用Canvas纹理。
  const tex = trellisTexture(), waterDefs = [[-15.55, 3.2, P.influent], [-3.1, 19.3, P.clarified], [14.95, 5.0, P.effluent]], waters = []
  for (const [x, w, color] of waterDefs) {
    const map = tex.clone(); map.repeat.set(Math.max(1, w / 4), 2)
    const mat = new THREE.MeshStandardMaterial({ color, map, roughness: 0.12, metalness: 0.08, transparent: true, opacity: 0.78, emissive: color, emissiveIntensity: 0.035, depthWrite: false })
    const water = new THREE.Mesh(new THREE.PlaneGeometry(w, 14.6, 16, 8), mat); water.rotation.x = -Math.PI / 2; water.position.set(x, WL, 0); water.renderOrder = 1; group.add(water); waters.push(water)
  }
  group.add(media); pb.build(group); teeth.build(group); group.add(cutaway())
  const ring = statusRing(35.5, 15.5); group.add(ring)
  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, meta.size.h + 1.0, 0)
  group.userData.equip = equip
  let current = 'run'
  const updateState = state => { const s = typeof state === 'string' ? state : state?.status; if (s) current = s; setRingStatus(ring, current) }
  group.userData.updateState = updateState
  group.userData.animate = (t, dt, status, stormIntensity = 0) => {
    updateState(typeof status === 'object' ? status : { status, stormIntensity })
    if (current !== 'fault') bridge.position.x = -15.8 + (0.5 + 0.5 * Math.sin(t * 0.17)) * 31.6
    workLamps.forEach((lamp, i) => { lamp.material.emissiveIntensity = current === 'run' ? 1.15 + 0.2 * Math.sin(t * 3 + i) : 0.18 })
    weir.emissiveIntensity = current === 'fault' ? 0.01 : 0.09 + 0.045 * (0.5 + 0.5 * Math.sin(t * 2.2))
    waters.forEach((water, i) => {
      const dirty = THREE.MathUtils.clamp((Number(status?.turbidity) || 0) / 1800 + stormIntensity * 0.28, 0, 0.55)
      water.material.color.setHex(waterDefs[i][2]).lerp(new THREE.Color(P.influent), dirty)
      water.position.y = WL + Math.sin(t * 0.75 + i) * 0.012
      if (current === 'run') water.material.map.offset.x = -(t * 0.012) % 1
    })
  }
  updateState(opts)
  return group
}
