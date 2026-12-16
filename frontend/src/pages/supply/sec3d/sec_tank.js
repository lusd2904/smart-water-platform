import * as THREE from 'three'
import { M as STANDARD_M } from '../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { sceneMaterials, sceneMaterial } from './lowGpu.js'

export const meta = { type: 'sec_tank', name: 'SUS304 拼装生活水箱', refs: ['二次供水生活水箱典型拼装结构：1m 模压不锈钢板、拉筋、爬梯、顶人孔及在线水质探头'], size: { w: 5, d: 4, h: 3.25 } }
const lamp = (color, lowGpu) => lowGpu ? new THREE.MeshLambertMaterial({ color, emissive: color, emissiveIntensity: 1.7 }) : new THREE.MeshStandardMaterial({ color, emissive: color, emissiveIntensity: 1.7 })

function embossedTexture(withBump = true) {
  const c = document.createElement('canvas'); c.width = c.height = 256
  const ctx = c.getContext('2d')
  ctx.fillStyle = '#9baab5'; ctx.fillRect(0, 0, 256, 256)
  const grad = ctx.createLinearGradient(12, 8, 238, 248)
  grad.addColorStop(0, '#f6fbff'); grad.addColorStop(.42, '#bbc8d1'); grad.addColorStop(1, '#71818d')
  ctx.fillStyle = grad; ctx.fillRect(5, 5, 246, 246)
  ctx.strokeStyle = 'rgba(255,255,255,.94)'; ctx.lineWidth = 5; ctx.strokeRect(10, 10, 236, 236)
  ctx.strokeStyle = 'rgba(38,53,67,.78)'; ctx.lineWidth = 3; ctx.strokeRect(3, 3, 250, 250)
  ctx.strokeStyle = 'rgba(255,255,255,.45)'; ctx.lineWidth = 2; ctx.beginPath(); ctx.moveTo(18, 18); ctx.lineTo(238, 18); ctx.stroke()
  const map = new THREE.CanvasTexture(c); map.colorSpace = THREE.SRGBColorSpace
  const bump = withBump ? new THREE.CanvasTexture(c) : null
  if (bump) { bump.wrapS = bump.wrapT = THREE.RepeatWrapping; bump.repeat.copy(map.repeat) }
  return { map, bump }
}
function signTexture() {
  const c = document.createElement('canvas'); c.width = 512; c.height = 144
  const x = c.getContext('2d'); x.fillStyle = '#10283a'; x.fillRect(0, 0, c.width, c.height)
  x.strokeStyle = '#8ac5d8'; x.lineWidth = 5; x.strokeRect(5, 5, 502, 134)
  x.fillStyle = '#e8f7fb'; x.textAlign = 'center'; x.font = 'bold 38px sans-serif'; x.fillText('SUS304 生活水箱', 256, 58)
  x.font = '24px sans-serif'; x.fillText('清洗周期 180 天', 256, 105)
  const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; return t
}

export function build(opts = {}) {
  const M = sceneMaterials(STANDARD_M, opts.lowGpu)
  const g = new THREE.Group(); g.name = opts.id || meta.type
  const pb = new PartBuilder(), equip = [], tankW = 4.8, tankD = 3.8, bottom = .48, wallH = 2.42, top = bottom + wallH
  const emboss = embossedTexture(!opts.lowGpu), shellMat = sceneMaterial({ color: 0xffffff, map: emboss.map, bumpMap: emboss.bump, bumpScale: .025, metalness: .82, roughness: .28, transparent: true, opacity: .9, side: THREE.DoubleSide, depthWrite: false, userData: { shell: true } }, opts.lowGpu)
  // 槽钢底座与地梁
  for (let z = -1.8; z <= 1.81; z += .6) pb.boxC(tankW + .16, .12, .1, 0, .22, z, M.darkGray)
  for (const x of [-2.25, 2.25]) pb.boxC(.12, .2, tankD, x, .27, 0, M.darkGray)
  // 1m 模压拼板，四面保留可见分缝与法兰
  const sidePanels = [], panelTransforms = []
  const addPanel = (w, h, x, y, z, rz = 0) => {
    panelTransforms.push({ w, h, x, y, z, rz })
  }
  for (let i = 0; i < 5; i++) for (let j = 0; j < 3; j++) {
    const x = -1.92 + i * .96, y = bottom + .4 + j * .8
    addPanel(.94, .78, x, y, tankD / 2); addPanel(.94, .78, x, y, -tankD / 2, Math.PI)
  }
  for (let i = 0; i < 4; i++) for (let j = 0; j < 3; j++) {
    const z = -1.42 + i * .95, y = bottom + .4 + j * .8
    addPanel(.93, .78, tankW / 2, y, z, Math.PI / 2); addPanel(.93, .78, -tankW / 2, y, z, -Math.PI / 2)
  }
  // Pressed SUS304 panel face: a shallow recessed dish and rolled perimeter are real geometry.
  const panelSegments = opts.lowGpu ? 6 : 16
  const tileGeometry = new THREE.PlaneGeometry(1, 1, panelSegments, panelSegments)
  const tilePos = tileGeometry.attributes.position
  for (let i = 0; i < tilePos.count; i++) {
    const x = tilePos.getX(i), y = tilePos.getY(i), edge = Math.max(Math.abs(x), Math.abs(y))
    const dome = Math.pow(Math.max(0, 1 - Math.pow(edge / .44, 4)), 2) * .052
    const rolledLip = Math.max(0, 1 - Math.abs(edge - .45) / .045) * .022
    tilePos.setZ(i, dome + rolledLip)
  }
  tileGeometry.computeVertexNormals()
  const shell = new THREE.InstancedMesh(tileGeometry, shellMat, panelTransforms.length)
  const transform = new THREE.Object3D()
  panelTransforms.forEach((p, i) => { transform.position.set(p.x, p.y, p.z); transform.rotation.set(0, p.rz, 0); transform.scale.set(p.w, p.h, 1); transform.updateMatrix(); shell.setMatrixAt(i, transform.matrix) })
  shell.instanceMatrix.needsUpdate = true; shell.userData.shell = true; shell.castShadow = true; shell.receiveShadow = true; g.add(shell); sidePanels.push(shell)
  const roofPanels = new THREE.InstancedMesh(tileGeometry, shellMat, 20)
  roofPanels.name = 'SUS304 密封拼装顶板'; roofPanels.userData.shell = true
  for (let i = 0; i < 5; i++) for (let j = 0; j < 4; j++) {
    transform.position.set(-1.92 + i * .96, top + .01, -1.425 + j * .95)
    transform.rotation.set(-Math.PI / 2, 0, 0); transform.scale.set(.955, .945, 1); transform.updateMatrix()
    roofPanels.setMatrixAt(i * 4 + j, transform.matrix)
  }
  roofPanels.instanceMatrix.needsUpdate = true; g.add(roofPanels); sidePanels.push(roofPanels)
  for (const y of [bottom + .02, bottom + .82, bottom + 1.62, top]) {
    pb.boxC(tankW + .12, .055, .07, 0, y, tankD / 2 + .03, M.steel); pb.boxC(tankW + .12, .055, .07, 0, y, -tankD / 2 - .03, M.steel)
    pb.boxC(.07, .055, tankD, tankW / 2 + .03, y, 0, M.steel); pb.boxC(.07, .055, tankD, -tankW / 2 - .03, y, 0, M.steel)
  }
  // Vertical exterior tie channels and diagonal bracing make the panel restraint visible.
  for (const x of [-2.28, -1.2, 0, 1.2, 2.28]) {
    pb.boxC(.075, wallH, .095, x, bottom + wallH / 2, tankD / 2 + .085, M.steel)
    pb.boxC(.095, wallH, .075, tankW / 2 + .085, bottom + wallH / 2, x * .78, M.steel)
  }
  for (const y of [bottom + .38, bottom + 1.18, bottom + 1.98]) {
    pb.cyl(.035, 4.65, 0, y, tankD / 2 + .15, M.chrome, 10, Math.PI / 2)
    pb.cyl(.035, 3.62, tankW / 2 + .15, y, 0, M.chrome, 10)
  }
  for (let i = 0; i < 4; i++) {
    const x = -1.8 + i * 1.2
    pb.cyl(.025, 2.18, x, bottom + wallH / 2, tankD / 2 + .2, M.chrome, 8, Math.PI / 2)
    pb.cyl(.025, 2.18, x + .55, bottom + wallH / 2, tankD / 2 + .2, M.chrome, 8, Math.PI / 2)
  }
  // 内部底板、拉筋与顶梁
  pb.boxC(tankW - .12, .09, tankD - .12, 0, bottom + .03, 0, M.chrome)
  for (const x of [-1.6, 0, 1.6]) { pb.boxC(.07, wallH - .1, .07, x, bottom + wallH / 2, 0, M.steel); pb.boxC(.07, .07, tankD - .16, x, bottom + wallH / 2, 0, M.steel) }
  for (const z of [-1.2, 0, 1.2]) pb.boxC(tankW - .14, .07, .07, 0, top - .03, z, M.steel)
  // 随实时液位平滑升降的清澈水体
  const waterOptions = { color: 0x36c7df, roughness: .12, metalness: .05, transparent: true, opacity: .56, transmission: .12, side: THREE.DoubleSide }
  const waterMaterial = opts.lowGpu ? new THREE.MeshLambertMaterial({ color: waterOptions.color, transparent: true, opacity: waterOptions.opacity, side: THREE.DoubleSide }) : new THREE.MeshPhysicalMaterial(waterOptions)
  const water = new THREE.Mesh(new THREE.BoxGeometry(tankW - .2, 1, tankD - .2), waterMaterial)
  water.position.set(0, bottom + .08, 0); water.userData.noPick = true; g.add(water)
  const surfaceGeometry = new THREE.PlaneGeometry(tankW - .2, tankD - .2, opts.lowGpu ? 10 : 24, opts.lowGpu ? 8 : 18)
  const surfaceBase = Float32Array.from(surfaceGeometry.attributes.position.array)
  const surface = new THREE.Mesh(surfaceGeometry, new THREE.MeshBasicMaterial({ color: 0x9af5ff, transparent: true, opacity: .48, side: THREE.DoubleSide, depthWrite: false }))
  surface.rotation.x = -Math.PI / 2; surface.position.y = bottom + .08; surface.userData.noPick = true; g.add(surface)
  // Interior maintenance ladder and the exterior magnetic level indicator.
  for (const x of [-1.95, -1.48]) pb.boxC(.045, 2.35, .045, x, bottom + 1.2, -.55, M.chrome)
  for (let y = bottom + .18; y < top - .12; y += .24) pb.boxC(.49, .035, .04, -1.72, y, -.55, M.steel)
  pb.cyl(.055, 2.2, tankW / 2 + .22, bottom + 1.2, .92, M.chrome, 12)
  pb.cyl(.13, 2.28, tankW / 2 + .22, bottom + 1.2, .92, M.glassTint, (opts.lowGpu ? 10 : 16))
  for (let i = 0; i <= 10; i++) pb.boxC(.16, .025, .035, tankW / 2 + .31, bottom + .12 + i * .216, .92, M.red)
  // Top-mounted UV self-cleaning unit, guarded inspection hatch and locking latch.
  pb.cyl(.28, .32, .35, top + .16, -.8, M.white, (opts.lowGpu ? 10 : 24)); pb.cyl(.08, .55, .35, top + .52, -.8, M.stainless, (opts.lowGpu ? 10 : 16))
  pb.cyl(.18, .12, .35, top + .82, -.8, M.blue, (opts.lowGpu ? 10 : 20)); pb.boxC(.12, .22, .08, -1.08, top + .15, -.85, M.yellow)
  pb.boxC(.48, .4, .2, .7, top - .2, tankD / 2 + .18, M.white); pb.boxC(.32, .09, .025, .7, top - .16, tankD / 2 + .29, M.screen)
  pb.cyl(.035, 1.1, .55, top - .58, tankD / 2 + .12, M.pipeBlue, 12); pb.cyl(.035, 1.1, .92, top - .58, tankD / 2 + .12, M.pipeBlue, 12)
  pb.cyl(.035, .38, .74, top - .76, tankD / 2 + .12, M.chrome, 12, Math.PI / 2)
  // Internal float valve and lever set against the inlet side.
  pb.cyl(.18, .12, -1.68, top - .3, -.35, M.stainless, (opts.lowGpu ? 10 : 20), Math.PI / 2)
  pb.cyl(.08, .42, -1.68, top - .53, -.35, M.steel, 12)
  pb.cyl(.2, .32, -1.68, top - .78, -.35, M.white, (opts.lowGpu ? 10 : 20))
  pb.boxC(.7, .035, .035, -1.33, top - .37, -.35, M.chrome)
  // Flanged inlet, outlet, overflow and drain stubs with service color bands.
  const port = (x, y, z, radius, length, color, horizontal = true) => {
    pb.cyl(radius, length, x, y, z, M.stainless, (opts.lowGpu ? 10 : 24), horizontal ? Math.PI / 2 : 0)
    pb.cyl(radius * 1.52, .07, x, y, z, M.steel, (opts.lowGpu ? 10 : 24), horizontal ? Math.PI / 2 : 0)
    pb.cyl(radius * 1.08, .045, x, y, z + (horizontal ? 0 : .11), color, (opts.lowGpu ? 10 : 24), horizontal ? Math.PI / 2 : 0)
    for (let i = 0; i < 6; i++) { const a = i * Math.PI / 3; pb.cyl(.018, .055, x + Math.cos(a) * radius * 1.3, y + Math.sin(a) * radius * 1.3, z, M.chrome, 8, horizontal ? Math.PI / 2 : 0) }
  }
  port(-2.32, top - .4, tankD / 2 + .18, .12, .5, M.blue); port(2.25, bottom + .24, tankD / 2 + .18, .13, .52, M.green)
  port(2.18, top - .12, tankD / 2 + .18, .09, .42, M.red); port(-2.25, bottom + .12, tankD / 2 + .18, .08, .4, M.yellow)
  // Sealed manway with a horizontal gasket, hinge and lock, not an open grate.
  pb.cyl(.43, .12, -1.45, top + .06, -.85, M.stainless, (opts.lowGpu ? 10 : 24))
  pb.cyl(.39, .025, -1.45, top + .13, -.85, M.rubber, (opts.lowGpu ? 10 : 24))
  pb.cyl(.42, .045, -1.45, top + .165, -.85, M.chrome, (opts.lowGpu ? 10 : 24))
  pb.boxC(.22, .045, .045, -1.45, top + .24, -.85, M.chrome)
  for (const x of [-1.55, -1.35]) pb.boxC(.035, .075, .045, x, top + .21, -.85, M.steel)
  pb.boxC(.15, .08, .09, -1.45, top + .15, -1.24, M.steel)
  pb.boxC(.09, .11, .06, -1.45, top + .15, -.43, M.yellow)
  pb.cyl(.025, .07, -1.45, top + .23, -.43, M.chrome, 8)
  // Goose-neck vent turns down: screened intake stays under the rain hood.
  const ventPath = new THREE.CatmullRomCurve3([
    new THREE.Vector3(1.2, top, -.85), new THREE.Vector3(1.2, top + .4, -.85),
    new THREE.Vector3(1.38, top + .52, -.85), new THREE.Vector3(1.58, top + .4, -.85),
    new THREE.Vector3(1.58, top + .25, -.85),
  ])
  const vent = new THREE.Mesh(new THREE.TubeGeometry(ventPath, opts.lowGpu ? 12 : 24, .065, opts.lowGpu ? 8 : 12, false), M.stainless)
  vent.name = '鹅颈防虫防尘呼吸帽'; g.add(vent)
  pb.cyl(.105, .04, 1.58, top + .25, -.85, M.steel, (opts.lowGpu ? 10 : 16))
  for (let k = -2; k <= 2; k++) {
    pb.boxC(.15, .008, .008, 1.58, top + .227, -.85 + k * .027, M.chrome)
    pb.boxC(.008, .008, .15, 1.58 + k * .027, top + .225, -.85, M.chrome)
  }
  // One exterior ladder with raised handholds and curved fall-protection hoops.
  const ladder = new THREE.Group(); ladder.name = '不锈钢爬梯与顶部防坠护笼'
  const lb = new PartBuilder(), ladderZ = tankD / 2 + .32
  for (const x of [1.52, 2.08]) lb.cyl(.025, 2.95, x, 1.78, ladderZ, M.chrome, 10)
  for (let k = 0; k < 12; k++) lb.cyl(.022, .56, 1.8, .46 + k * .23, ladderZ, M.stainless, 8, 0, 0, Math.PI / 2)
  for (const y of [.65, 1.65, 2.65]) for (const x of [1.52, 2.08]) lb.boxC(.055, .055, .3, x, y, ladderZ - .15, M.steel)
  for (const y of [1.85, 2.45, 3.1]) lb.add(new THREE.TorusGeometry(.43, .018, 6, opts.lowGpu ? 12 : 24, Math.PI), M.chrome, 1.8, y, ladderZ, Math.PI / 2)
  for (const a of [0, Math.PI / 4, Math.PI / 2, 3 * Math.PI / 4, Math.PI]) lb.cyl(.015, 1.25, 1.8 + Math.cos(a) * .43, 2.475, ladderZ + Math.sin(a) * .43, M.steel, 8)
  lb.build(ladder); g.add(ladder)
  // Galvanized channel webs/flanges and coated anchor fasteners on concrete feet.
  for (const x of [-2.25, 2.25]) {
    for (const y of [.18, .36]) pb.boxC(.24, .025, tankD, x, y, 0, M.steel)
    for (const z of [-1.5, 0, 1.5]) {
      pb.boxC(.42, .12, .42, x, .06, z, M.concrete)
      pb.boxC(.32, .025, .32, x, .135, z, M.darkGray)
      for (const dx of [-.12, .12]) { pb.cyl(.017, .14, x + dx, .18, z, M.steel, 8); pb.cyl(.032, .03, x + dx, .23, z, M.darkGray, 6) }
    }
  }
  // Hydraulic inlet valve: diaphragm bonnet, electric actuator and pilot tubing.
  const inlet = new THREE.Group(); inlet.name = '进水电动液压水位控制阀'
  const vb = new PartBuilder()
  vb.cyl(.17, .28, -2.32, top - .4, 2.28, M.stainless, (opts.lowGpu ? 10 : 20), Math.PI / 2)
  vb.cyl(.15, .12, -2.32, top - .22, 2.28, M.blue, (opts.lowGpu ? 10 : 16))
  vb.boxC(.21, .18, .17, -2.32, top - .07, 2.28, M.motorBlue)
  vb.cyl(.014, .32, -2.11, top - .33, 2.28, M.chrome, 8)
  vb.boxC(.2, .028, .028, -2.21, top - .18, 2.28, M.chrome)
  vb.build(inlet); g.add(inlet)
  // Downward overflow/drain outlets with visible crossed insect screens.
  for (const [x, y, radius] of [[2.18, top - .12, .09], [-2.25, bottom + .12, .08]]) {
    pb.cyl(radius, .22, x, y - .1, 2.29, M.stainless, (opts.lowGpu ? 10 : 16))
    pb.cyl(radius * 1.3, .025, x, y - .22, 2.29, M.steel, (opts.lowGpu ? 10 : 16))
    for (let k = -2; k <= 2; k++) {
      pb.boxC(radius * 1.7, .008, .008, x, y - .235, 2.29 + k * radius * .28, M.chrome)
      pb.boxC(.008, .008, radius * 1.7, x + k * radius * .28, y - .237, 2.29, M.chrome)
    }
  }
  // Magnet flap column has deterministic red/white cells driven by the real level.
  const levelCells = new THREE.InstancedMesh(new THREE.BoxGeometry(.065, .08, .035), M.white.clone(), 24)
  levelCells.name = '磁翻板远传液位计'; levelCells.userData.materialMutable = true
  const cellTransform = new THREE.Object3D(), cellColor = new THREE.Color()
  for (let i = 0; i < 24; i++) {
    cellTransform.position.set(tankW / 2 + .31, bottom + .17 + i * .086, 1.025); cellTransform.updateMatrix()
    levelCells.setMatrixAt(i, cellTransform.matrix); levelCells.setColorAt(i, cellColor.setHex(0xe8eef0))
  }
  g.add(levelCells)
  pb.boxC(.28, .2, .17, tankW / 2 + .22, top - .02, .92, M.graphite)
  pb.boxC(.19, .1, .025, tankW / 2 + .22, top - .02, 1.02, M.screen)
  const uvIndicator = new THREE.Mesh(new THREE.SphereGeometry(.045, 10, 8), lamp(P.offline, opts.lowGpu))
  uvIndicator.name = '紫外自洁消毒指示灯'; uvIndicator.userData.materialMutable = true
  uvIndicator.position.set(.81, top - .16, tankD / 2 + .31); g.add(uvIndicator)
  // 余氯/浊度探头盒、取样管与报警灯
  pb.boxC(.5, .34, .22, 1.92, top - .26, tankD / 2 + .2, M.white); pb.boxC(.3, .08, .025, 1.92, top - .22, tankD / 2 + .32, M.screen)
  pb.cyl(.035, .8, 1.65, top - .55, tankD / 2 - .02, M.pipeBlue, 12)
  const alarm = new THREE.Mesh(new THREE.SphereGeometry(.09, (opts.lowGpu ? 10 : 16), 12), lamp(P.run, opts.lowGpu)); alarm.userData.materialMutable = true; alarm.position.set(2.15, top + .1, tankD / 2 + .2); g.add(alarm)
  const plate = new THREE.Mesh(new THREE.PlaneGeometry(1.5, .42), sceneMaterial({ map: signTexture(), metalness: .18, roughness: .5, side: THREE.DoubleSide }, opts.lowGpu))
  plate.position.set(-.85, 1.02, tankD / 2 + .072); g.add(plate)
  const warning = new THREE.Mesh(new THREE.PlaneGeometry(.82, .38), new THREE.MeshBasicMaterial({ map: new THREE.CanvasTexture((() => { const c = document.createElement('canvas'); c.width = 384; c.height = 128; const ctx = c.getContext('2d'); ctx.fillStyle = '#fff1cf'; ctx.fillRect(0, 0, 384, 128); ctx.fillStyle = '#9a351e'; ctx.font = 'bold 30px sans-serif'; ctx.textAlign = 'center'; ctx.fillText('定期清洗消毒', 192, 52); ctx.font = '24px sans-serif'; ctx.fillText('严禁非授权开启', 192, 94); return c })()), side: THREE.DoubleSide }))
  warning.position.set(1.45, 1.12, tankD / 2 + .08); g.add(warning)
  const tankEquip = new THREE.Group(); tankEquip.name = '生活水箱'; tankEquip.add(...sidePanels, water, surface, alarm, plate, ladder, inlet, vent, levelCells, uvIndicator); g.add(tankEquip)
  equip.push({ key: 'tank', category: '水箱', name: 'SUS304 生活水箱', object: tankEquip, label: 'SUS304 生活水箱' })
  equip.push({ key: 'tank-cleaner', category: '水箱自洁消毒器', name: '水箱自洁消毒器', object: tankEquip })
  pb.build(g)
  equip.forEach(item => { if (item.object) item.object.userData.__equip = item })
  g.userData.size = meta.size; g.userData.labelAnchor = new THREE.Vector3(0, meta.size.h + 1, 0); g.userData.equip = equip; g.userData.shell = sidePanels
  g.userData.setOpacity = value => { for (const panel of sidePanels) panel.material.opacity = THREE.MathUtils.clamp(value, .08, .95) }
  let current = { tankPct: opts.state?.tankPct ?? null, cleanOverdue: !!opts.state?.cleanOverdue, qualityBad: !!opts.state?.qualityBad }
  g.userData.updateState = next => { current = { ...current, ...next } }
  g.userData.animate = (t, dt = 1 / 60) => {
    const t29supfKnown = current.tankPct != null && Number.isFinite(Number(current.tankPct))
    water.visible = t29supfKnown; surface.visible = t29supfKnown
    const target = t29supfKnown ? THREE.MathUtils.clamp(Number(current.tankPct), 0, 100) / 100 * (wallH - .24) : 0
    const h = THREE.MathUtils.damp(water.scale.y, Math.max(.02, target), 3.2, dt)
    water.scale.y = h; water.position.y = bottom + .06 + h / 2; surface.position.y = bottom + .06 + h
    const positions = surface.geometry.attributes.position
    for (let i = 0; t29supfKnown && i < positions.count; i++) { const x = surfaceBase[i * 3], y = surfaceBase[i * 3 + 1]; positions.setZ(i, .018 * Math.sin(x * 2.2 + t * 1.7) * Math.cos(y * 2.1 - t * 1.25)) }
    positions.needsUpdate = true
    for (let i = 0; i < 24; i++) levelCells.setColorAt(i, cellColor.setHex(!t29supfKnown ? P.offline : (i + .5) / 24 <= Number(current.tankPct) / 100 ? 0xc53932 : 0xe8eef0))
    levelCells.instanceColor.needsUpdate = true
    uvIndicator.material.color.setHex(current.cleanOverdue || current.qualityBad ? P.fault : t29supfKnown ? 0x907bff : P.offline)
    uvIndicator.material.emissive.copy(uvIndicator.material.color)
    const alarmOn = current.cleanOverdue || current.qualityBad
    alarm.material.color.setHex(alarmOn ? P.fault : t29supfKnown ? P.run : P.offline); alarm.material.emissive.copy(alarm.material.color)
  }
  g.userData.animate(0, 0); return g
}
