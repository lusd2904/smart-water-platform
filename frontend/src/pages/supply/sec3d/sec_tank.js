import * as THREE from 'three'
import { M as STANDARD_M } from '../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { sceneMaterials, sceneMaterial } from './lowGpu.js'

export const meta = { type: 'sec_tank', name: 'SUS304 拼装生活水箱', refs: ['二次供水生活水箱典型拼装结构：1m 模压不锈钢板、拉筋、爬梯、顶人孔及在线水质探头'], size: { w: 5, d: 4, h: 3.25 } }
const lamp = (color, lowGpu) => lowGpu ? new THREE.MeshLambertMaterial({ color, emissive: color, emissiveIntensity: 1.7 }) : new THREE.MeshStandardMaterial({ color, emissive: color, emissiveIntensity: 1.7 })

function embossedTexture(withBump = true) {
  const c = document.createElement('canvas'); c.width = c.height = 256
  const ctx = c.getContext('2d'), tile = 64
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
  const tileGeometry = new THREE.PlaneGeometry(1, 1, 12, 12)
  const tilePos = tileGeometry.attributes.position
  for (let i = 0; i < tilePos.count; i++) {
    const x = tilePos.getX(i), y = tilePos.getY(i), edge = Math.max(Math.abs(x), Math.abs(y))
    const rolledLip = Math.max(0, Math.min(1, (edge - .82) / .15))
    const dish = (1 - edge * edge) * .018
    tilePos.setZ(i, dish + rolledLip * .028)
  }
  tileGeometry.computeVertexNormals()
  const shell = new THREE.InstancedMesh(tileGeometry, shellMat, panelTransforms.length)
  const transform = new THREE.Object3D()
  panelTransforms.forEach((p, i) => { transform.position.set(p.x, p.y, p.z); transform.rotation.set(0, p.rz, 0); transform.scale.set(p.w, p.h, 1); transform.updateMatrix(); shell.setMatrixAt(i, transform.matrix) })
  shell.instanceMatrix.needsUpdate = true; shell.userData.shell = true; shell.castShadow = true; shell.receiveShadow = true; g.add(shell); sidePanels.push(shell)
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
  const waterMaterial = opts.lowGpu ? new THREE.MeshLambertMaterial(waterOptions) : new THREE.MeshPhysicalMaterial(waterOptions)
  const water = new THREE.Mesh(new THREE.BoxGeometry(tankW - .2, 1, tankD - .2), waterMaterial)
  water.position.set(0, bottom + .08, 0); water.userData.noPick = true; g.add(water)
  const surfaceGeometry = new THREE.PlaneGeometry(tankW - .2, tankD - .2, 24, 18)
  const surfaceBase = Float32Array.from(surfaceGeometry.attributes.position.array)
  const surface = new THREE.Mesh(surfaceGeometry, new THREE.MeshBasicMaterial({ color: 0x9af5ff, transparent: true, opacity: .48, side: THREE.DoubleSide, depthWrite: false }))
  surface.rotation.x = -Math.PI / 2; surface.position.y = bottom + .08; surface.userData.noPick = true; g.add(surface)
  // 爬梯、顶人孔与防虫网罩
  for (const x of [1.55, 2.05]) pb.boxC(.045, 2.6, .045, x, bottom + 1.35, tankD / 2 + .22, M.chrome)
  for (let y = bottom + .2; y < top - .1; y += .23) pb.boxC(.53, .035, .04, 1.8, y, tankD / 2 + .22, M.steel)
  // Interior maintenance ladder and the exterior magnetic level indicator.
  for (const x of [-1.95, -1.48]) pb.boxC(.045, 2.35, .045, x, bottom + 1.2, -.55, M.chrome)
  for (let y = bottom + .18; y < top - .12; y += .24) pb.boxC(.49, .035, .04, -1.72, y, -.55, M.steel)
  pb.cyl(.055, 2.2, tankW / 2 + .22, bottom + 1.2, .92, M.chrome, 12)
  pb.cyl(.13, 2.28, tankW / 2 + .22, bottom + 1.2, .92, M.glassTint, 16)
  for (let i = 0; i <= 10; i++) pb.boxC(.16, .025, .035, tankW / 2 + .31, bottom + .12 + i * .216, .92, M.red)
  // Top-mounted UV self-cleaning unit, guarded inspection hatch and locking latch.
  pb.cyl(.28, .32, .35, top + .16, -.8, M.white, 24); pb.cyl(.08, .55, .35, top + .52, -.8, M.stainless, 16)
  pb.cyl(.18, .12, .35, top + .82, -.8, M.blue, 20); pb.boxC(.12, .22, .08, -1.08, top + .15, -.85, M.yellow)
  pb.boxC(.48, .4, .2, .7, top - .2, tankD / 2 + .18, M.white); pb.boxC(.32, .09, .025, .7, top - .16, tankD / 2 + .29, M.screen)
  pb.cyl(.035, 1.1, .55, top - .58, tankD / 2 + .12, M.pipeBlue, 12); pb.cyl(.035, 1.1, .92, top - .58, tankD / 2 + .12, M.pipeBlue, 12)
  pb.cyl(.035, .38, .74, top - .76, tankD / 2 + .12, M.chrome, 12, Math.PI / 2)
  // Internal float valve and lever set against the inlet side.
  pb.cyl(.18, .12, -1.68, top - .3, -.35, M.stainless, 20, Math.PI / 2)
  pb.cyl(.08, .42, -1.68, top - .53, -.35, M.steel, 12)
  pb.cyl(.2, .32, -1.68, top - .78, -.35, M.white, 20)
  pb.boxC(.7, .035, .035, -1.33, top - .37, -.35, M.chrome)
  // Flanged inlet, outlet, overflow and drain stubs with service color bands.
  const port = (x, y, z, radius, length, color, horizontal = true) => {
    pb.cyl(radius, length, x, y, z, M.stainless, 24, horizontal ? Math.PI / 2 : 0)
    pb.cyl(radius * 1.52, .07, x, y, z, M.steel, 24, horizontal ? Math.PI / 2 : 0)
    pb.cyl(radius * 1.08, .045, x, y, z + (horizontal ? 0 : .11), color, 24, horizontal ? Math.PI / 2 : 0)
    for (let i = 0; i < 6; i++) { const a = i * Math.PI / 3; pb.cyl(.018, .055, x + Math.cos(a) * radius * 1.3, y + Math.sin(a) * radius * 1.3, z, M.chrome, 8, horizontal ? Math.PI / 2 : 0) }
  }
  port(-2.32, top - .4, tankD / 2 + .18, .12, .5, M.blue); port(2.25, bottom + .24, tankD / 2 + .18, .13, .52, M.green)
  port(2.18, top - .12, tankD / 2 + .18, .09, .42, M.red); port(-2.25, bottom + .12, tankD / 2 + .18, .08, .4, M.yellow)
  pb.cyl(.42, .1, -1.45, top + .06, -.85, M.chrome, 32)
  const hatch = new THREE.Mesh(new THREE.TorusGeometry(.35, .035, 8, 32), M.steel); hatch.position.set(-1.45, top + .13, -.85); g.add(hatch)
  pb.boxC(.72, .12, .72, -1.45, top + .18, -.85, M.grating)
  for (let k = 0; k < 5; k++) pb.boxC(.72, .018, .018, -1.45, top + .25, -.85 - .3 + k * .15, M.steel)
  // Lockable sealed manway, screened stainless vent and exterior safety cage.
  pb.cyl(.43, .1, -1.45, top + .12, -.85, M.steel, 32)
  pb.cyl(.34, .035, -1.45, top + .19, -.85, M.darkGray, 32)
  pb.boxC(.1, .12, .07, -1.12, top + .17, -.85, M.yellow); pb.cyl(.035, .08, -1.1, top + .19, -.85, M.chrome, 12)
  pb.cyl(.12, .36, 1.35, top + .21, .85, M.stainless, 20); pb.cyl(.19, .06, 1.35, top + .4, .85, M.steel, 24)
  pb.cyl(.16, .035, 1.35, top + .44, .85, M.grating, 24)
  for (let i = 0; i < 8; i++) { const a = i * Math.PI / 4; pb.cyl(.012, .16, 1.35 + Math.cos(a) * .12, top + .5, .85 + Math.sin(a) * .12, M.chrome, 6) }
  for (const x of [1.43, 2.17]) pb.boxC(.045, 2.8, .045, x, bottom + 1.4, tankD / 2 + .5, M.chrome)
  for (let y = bottom + .1; y < top + .35; y += .22) pb.boxC(.78, .035, .04, 1.8, y, tankD / 2 + .5, M.steel)
  for (const x of [1.32, 2.28]) pb.boxC(.045, 2.8, .045, x, bottom + 1.4, tankD / 2 + .72, M.steel)
  for (const y of [bottom + .25, bottom + 1.1, bottom + 2]) pb.boxC(.045, .045, .44, 1.8, y, tankD / 2 + .72, M.steel)
  // 余氯/浊度探头盒、取样管与报警灯
  pb.boxC(.5, .34, .22, 1.92, top - .26, tankD / 2 + .2, M.white); pb.boxC(.3, .08, .025, 1.92, top - .22, tankD / 2 + .32, M.screen)
  pb.cyl(.035, .8, 1.65, top - .55, tankD / 2 - .02, M.pipeBlue, 12)
  const alarm = new THREE.Mesh(new THREE.SphereGeometry(.09, 16, 12), lamp(P.run, opts.lowGpu)); alarm.userData.materialMutable = true; alarm.position.set(2.15, top + .1, tankD / 2 + .2); g.add(alarm)
  const plate = new THREE.Mesh(new THREE.PlaneGeometry(1.5, .42), sceneMaterial({ map: signTexture(), metalness: .18, roughness: .5, side: THREE.DoubleSide }, opts.lowGpu))
  plate.position.set(-.85, 1.02, tankD / 2 + .072); g.add(plate)
  const warning = new THREE.Mesh(new THREE.PlaneGeometry(.82, .38), new THREE.MeshBasicMaterial({ map: new THREE.CanvasTexture((() => { const c = document.createElement('canvas'); c.width = 384; c.height = 128; const ctx = c.getContext('2d'); ctx.fillStyle = '#fff1cf'; ctx.fillRect(0, 0, 384, 128); ctx.fillStyle = '#9a351e'; ctx.font = 'bold 30px sans-serif'; ctx.textAlign = 'center'; ctx.fillText('定期清洗消毒', 192, 52); ctx.font = '24px sans-serif'; ctx.fillText('严禁非授权开启', 192, 94); return c })()), side: THREE.DoubleSide }))
  warning.position.set(1.45, 1.12, tankD / 2 + .08); g.add(warning)
  const tankEquip = new THREE.Group(); tankEquip.name = '生活水箱'; tankEquip.add(...sidePanels, water, surface, alarm, plate); g.add(tankEquip)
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
    positions.needsUpdate = true; surface.geometry.computeVertexNormals()
    const alarmOn = current.cleanOverdue || current.qualityBad
    alarm.material.color.setHex(alarmOn ? P.fault : t29supfKnown ? P.run : P.offline); alarm.material.emissive.copy(alarm.material.color)
  }
  g.userData.animate(0, 0); return g
}
