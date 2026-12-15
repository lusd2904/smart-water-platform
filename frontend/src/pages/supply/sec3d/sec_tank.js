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
  for (let y = 0; y < 4; y++) for (let x = 0; x < 4; x++) {
    const px = x * tile, py = y * tile, grad = ctx.createLinearGradient(px, py, px + tile, py + tile)
    grad.addColorStop(0, '#f6fbff'); grad.addColorStop(.42, '#bbc8d1'); grad.addColorStop(1, '#71818d')
    ctx.fillStyle = grad; ctx.fillRect(px + 2, py + 2, tile - 4, tile - 4)
    ctx.strokeStyle = 'rgba(255,255,255,.9)'; ctx.lineWidth = 3; ctx.strokeRect(px + 4, py + 4, tile - 8, tile - 8)
    ctx.strokeStyle = 'rgba(38,53,67,.72)'; ctx.lineWidth = 2; ctx.strokeRect(px + 1, py + 1, tile - 2, tile - 2)
  }
  const map = new THREE.CanvasTexture(c); map.colorSpace = THREE.SRGBColorSpace; map.wrapS = map.wrapT = THREE.RepeatWrapping; map.repeat.set(1.25, 1)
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
  const shell = new THREE.InstancedMesh(new THREE.BoxGeometry(1, 1, .055), shellMat, panelTransforms.length)
  const transform = new THREE.Object3D()
  panelTransforms.forEach((p, i) => { transform.position.set(p.x, p.y, p.z); transform.rotation.set(0, p.rz, 0); transform.scale.set(p.w, p.h, 1); transform.updateMatrix(); shell.setMatrixAt(i, transform.matrix) })
  shell.instanceMatrix.needsUpdate = true; shell.userData.shell = true; shell.castShadow = true; shell.receiveShadow = true; g.add(shell); sidePanels.push(shell)
  for (const y of [bottom + .02, bottom + .82, bottom + 1.62, top]) {
    pb.boxC(tankW + .12, .055, .07, 0, y, tankD / 2 + .03, M.steel); pb.boxC(tankW + .12, .055, .07, 0, y, -tankD / 2 - .03, M.steel)
    pb.boxC(.07, .055, tankD, tankW / 2 + .03, y, 0, M.steel); pb.boxC(.07, .055, tankD, -tankW / 2 - .03, y, 0, M.steel)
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
  // Internal float valve and lever set against the inlet side.
  pb.cyl(.18, .12, -1.68, top - .3, -.35, M.stainless, 20, Math.PI / 2)
  pb.cyl(.08, .42, -1.68, top - .53, -.35, M.steel, 12)
  pb.cyl(.2, .32, -1.68, top - .78, -.35, M.white, 20)
  pb.boxC(.7, .035, .035, -1.33, top - .37, -.35, M.chrome)
  pb.cyl(.42, .1, -1.45, top + .06, -.85, M.chrome, 32)
  const hatch = new THREE.Mesh(new THREE.TorusGeometry(.35, .035, 8, 32), M.steel); hatch.position.set(-1.45, top + .13, -.85); g.add(hatch)
  pb.boxC(.72, .12, .72, -1.45, top + .18, -.85, M.grating)
  for (let k = 0; k < 5; k++) pb.boxC(.72, .018, .018, -1.45, top + .25, -.85 - .3 + k * .15, M.steel)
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
  let current = { tankPct: opts.state?.tankPct ?? 72, cleanOverdue: !!opts.state?.cleanOverdue, qualityBad: !!opts.state?.qualityBad }
  g.userData.updateState = next => { current = { ...current, ...next } }
  g.userData.animate = (t, dt = 1 / 60) => {
    const target = THREE.MathUtils.clamp(Number(current.tankPct) || 0, 0, 100) / 100 * (wallH - .24)
    const h = THREE.MathUtils.damp(water.scale.y, Math.max(.02, target), 3.2, dt)
    water.scale.y = h; water.position.y = bottom + .06 + h / 2; surface.position.y = bottom + .06 + h
    const positions = surface.geometry.attributes.position
    for (let i = 0; i < positions.count; i++) { const x = surfaceBase[i * 3], y = surfaceBase[i * 3 + 1]; positions.setZ(i, .018 * Math.sin(x * 2.2 + t * 1.7) * Math.cos(y * 2.1 - t * 1.25)) }
    positions.needsUpdate = true; surface.geometry.computeVertexNormals()
    const alarmOn = current.cleanOverdue || current.qualityBad
    alarm.material.color.setHex(alarmOn && Math.sin(t * 6) > 0 ? P.fault : P.run); alarm.material.emissive.copy(alarm.material.color)
  }
  g.userData.animate(0, 0); return g
}
