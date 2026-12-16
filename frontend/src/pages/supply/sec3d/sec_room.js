import * as THREE from 'three'
import { M as STANDARD_M, lampMat } from '../../wwtp/twin3d/core/materials.js'
import { PartBuilder, textTexture } from '../../wwtp/twin3d/core/builder.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { sceneMaterials, sceneMaterial } from './lowGpu.js'

export const meta = { type: 'sec_room', name: '二次供水标准泵房', refs: ['标准二次供水泵房：14×10×4.8m 室内半剖、排水沟、智能门禁及水浸烟感视频安防'], size: { w: 14, d: 10, h: 4.8 } }

export function build(opts = {}) {
  const M = sceneMaterials(STANDARD_M, opts.lowGpu)
  const root = new THREE.Group(); root.name = opts.id || meta.type
  const pb = new PartBuilder(), walls = new PartBuilder(), roof = new PartBuilder(), equip = []
  const epoxy = sceneMaterial({ color: 0xb9c8cf, roughness: .82, metalness: .04 }, opts.lowGpu)
  let wallFinish
  if (opts.lowGpu) wallFinish = sceneMaterial({ color: 0xdce2e3, roughness: .92 }, true)
  else {
    const wallTextureCanvas = document.createElement('canvas'); wallTextureCanvas.width = wallTextureCanvas.height = 128
    const wallCtx = wallTextureCanvas.getContext('2d'); wallCtx.fillStyle = '#dce2e3'; wallCtx.fillRect(0, 0, 128, 128)
    for (let i = 0; i < 420; i++) { const x = (i * 47) % 128, y = (i * 83) % 128; wallCtx.fillStyle = i % 3 ? 'rgba(85,105,108,.035)' : 'rgba(255,255,255,.18)'; wallCtx.fillRect(x, y, 2, 2) }
    const wallMap = new THREE.CanvasTexture(wallTextureCanvas); wallMap.wrapS = wallMap.wrapT = THREE.RepeatWrapping; wallMap.repeat.set(5, 2)
    wallFinish = sceneMaterial({ color: 0xffffff, map: wallMap, roughness: .92 }, false)
  }
  // Four slabs leave an actual 1.05 m opening for the sump instead of covering it.
  for (const [x, z, w, d] of [[-.9875, 0, 12.025, 10], [6.5375, 0, .925, 10], [5.55, -1.0225, 1.05, 7.955], [5.55, 4.5025, 1.05, .995]]) {
    pb.box(w, .16, d, x, -.16, z, M.concreteDark); pb.boxC(w - .01, .025, d - .01, x, .006, z, epoxy)
  }
  // Fine aggregate strips keep the epoxy finish visibly slip-resistant.
  for (let x = -6.45; x <= 6.46; x += .3) pb.boxC(.012, .003, 9.6, x, .022, 0, M.white)
  // Epoxy traffic lanes: blue equipment clearances and a green walking route.
  const laneBlue = sceneMaterial({ color: 0x1676a8, roughness: .55 }, opts.lowGpu), laneGreen = sceneMaterial({ color: 0x28a879, roughness: .55 }, opts.lowGpu)
  for (const z of [-3.95, 2.6]) pb.boxC(12.3, .014, .055, 0, .03, z, laneBlue)
  for (const x of [-5.9, 5.9]) pb.boxC(.055, .014, 6.6, x, .03, -.7, laneBlue)
  for (const z of [-2.85, 1.85]) { pb.boxC(10.8, .014, .07, -.2, .032, z, laneGreen); for (let x = -5.15; x < 5.1; x += .42) pb.boxC(.22, .016, .13, x, .034, z, M.white) }
  // Raised concrete inertia pads beneath the pump and tank service zones.
  for (const [x, z, w, d] of [[-.4, -.7, 6.2, 2.8], [-3.6, -1.6, 5.05, 4.05]]) {
    pb.boxC(w, .2, d, x, .12, z, M.concreteDark); pb.boxC(w - .14, .025, d - .14, x, .232, z, M.concrete)
    for (const xx of [x - w / 2 + .12, x + w / 2 - .12]) for (const zz of [z - d / 2 + .12, z + d / 2 - .12]) pb.boxC(.12, .025, .12, xx, .25, zz, M.yellow)
  }
  for (const z of [-4.5, 3.5]) {
    pb.boxC(12.2, .025, .28, 0, .027, z, M.darkGray)
    for (let x = -6; x <= 6; x += .13) pb.boxC(.035, .032, .27, x, .05, z, M.steel)
    pb.boxC(12.2, .045, .02, 0, .06, z - .15, M.chrome); pb.boxC(12.2, .045, .02, 0, .06, z + .15, M.chrome)
  }
  // Side runs join the rear and front trenches into one perimeter drain.
  for (const x of [-6.1, 6.1]) {
    pb.boxC(.28, .026, 8, x, .028, -.5, M.darkGray)
    for (let k = 0; k < 56; k++) pb.boxC(.27, .032, .025, x, .055, -4.45 + k * .143, M.stainless)
    for (const dx of [-.15, .15]) pb.boxC(.02, .04, 8, x + dx, .06, -.5, M.chrome)
  }
  // Stainless trench covers and a second drainage run along the service wall.
  for (let x = -6.05; x <= 6.05; x += .3) { pb.boxC(.25, .022, .24, x, .052, 3.5, M.stainless); pb.boxC(.025, .024, .2, x, .065, 3.5, M.darkGray) }
  pb.boxC(1.05, .06, 1.05, 5.55, -.78, 3.48, M.concreteDark)
  for (const x of [5.04, 6.06]) pb.boxC(.06, .78, 1.05, x, -.38, 3.48, M.concreteDark)
  for (const z of [2.97, 3.99]) pb.boxC(1.05, .78, .06, 5.55, -.38, z, M.concreteDark)
  for (let n = 0; n < 7; n++) pb.boxC(.025, .04, .78, 5.22 + n * .11, .095, 3.48, M.chrome)
  const sumpWater = new THREE.Mesh(new THREE.CylinderGeometry(.34, .34, .7, 20), sceneMaterial({ color: 0x32b9cd, transparent: true, opacity: .55, roughness: .18 }, opts.lowGpu)); sumpWater.position.set(5.55, -.28, 3.48); sumpWater.userData.noPick = true; root.add(sumpWater)
  const drainPump = new THREE.Group(); drainPump.name = '集水坑潜污泵'
  const sp = new PartBuilder(); sp.cyl(.19, .32, 5.55, -.5, 3.48, M.stainless, 20); sp.cyl(.13, .16, 5.55, -.23, 3.48, M.steel, 16); sp.cyl(.04, 1.02, 5.8, -.02, 3.48, M.chrome, 12); sp.cyl(.04, .65, 5.8, .49, 3.16, M.chrome, 12, Math.PI / 2); sp.build(drainPump); root.add(drainPump); equip.push({ key: 'sump-pump', category: '排涝设备', name: '集水坑潜污排涝泵', object: drainPump })
  // UV chamber has flanged connections, supports, quartz sleeve and local controller.
  const uvUnit = new THREE.Group(); uvUnit.name = '紫外线过流消毒器'
  const uvb = new PartBuilder(), radialSegments = opts.lowGpu ? 10 : 24
  uvb.cyl(.17, 1.3, .8, 1.15, -3.35, M.stainless, radialSegments, 0, 0, Math.PI / 2)
  for (const x of [.12, 1.48]) {
    uvb.cyl(.21, .055, x, 1.15, -3.35, M.chrome, radialSegments, 0, 0, Math.PI / 2)
    uvb.cyl(.09, .4, x, 1.15, -3.35, M.stainless, radialSegments, 0, 0, Math.PI / 2)
    for (let k = 0; k < 6; k++) { const a = k * Math.PI / 3; uvb.cyl(.015, .08, x, 1.15 + Math.sin(a) * .17, -3.35 + Math.cos(a) * .17, M.steel, 6, 0, 0, Math.PI / 2) }
  }
  for (const x of [.4, 1.2]) { uvb.boxC(.09, .93, .14, x, .52, -3.35, M.steel); uvb.boxC(.26, .035, .35, x, .055, -3.35, M.steel) }
  uvb.cyl(.065, .4, .8, 1.15, -3.2, M.glassTint, radialSegments, 0, 0, Math.PI / 2)
  uvb.boxC(.34, .24, .18, .8, 1.48, -3.35, M.white); uvb.boxC(.22, .09, .018, .8, 1.5, -3.25, M.screen)
  uvb.build(uvUnit); root.add(uvUnit); equip.push({ key: 'uv', category: '消毒设备', name: '紫外线过流消毒器', object: uvUnit })
  // Online analyzer: five labeled channels show missing data until a source is bound.
  const waterQuality = new THREE.Group(); waterQuality.name = '在线五参数水质监测柜'
  const wqb = new PartBuilder()
  wqb.boxC(1.25, 1.68, .4, -2.35, 1.18, -4.38, M.white)
  wqb.boxC(1.08, .72, .035, -2.35, 1.5, -4.16, M.graphite)
  for (let k = 0; k < 5; k++) {
    const x = -2.72 + (k % 3) * .37, y = 1.67 - Math.floor(k / 3) * .31
    wqb.boxC(.31, .24, .018, x, y, -4.135, M.screen)
    const face = new THREE.Mesh(new THREE.PlaneGeometry(.3, .23), new THREE.MeshBasicMaterial({ map: textTexture(['余氯 缺测', '浊度 缺测', 'pH 缺测', '电导率 缺测', '温度 缺测'][k], { w: 192, h: 96, font: 'bold 23px sans-serif', color: '#9be3ed', bg: '#112d40' }) }))
    face.position.set(x, y, -4.122); waterQuality.add(face)
  }
  for (let k = 0; k < 6; k++) wqb.boxC(.82, .018, .02, -2.35, .65 + k * .055, -4.15, M.steel)
  for (const x of [-2.72, -2.35, -1.98]) { wqb.cyl(.04, .25, x, .27, -4.38, M.stainless, 10); wqb.cyl(.055, .025, x, .14, -4.38, M.chrome, 10) }
  wqb.boxC(.035, .24, .045, -1.81, 1.04, -4.14, M.chrome)
  wqb.build(waterQuality); root.add(waterQuality); equip.push({ key: 'water-quality', category: '水质监测', name: '在线五参数水质监测柜（余氯/浊度/pH/电导率/温度）', object: waterQuality })
  const simAlarm = new THREE.Mesh(new THREE.SphereGeometry(.1, 12, 8), opts.lowGpu ? new THREE.MeshLambertMaterial({ color: P.yellow, emissive: P.yellow }) : lampMat(P.yellow)); simAlarm.position.set(5.55, .48, 3.48); simAlarm.userData.materialMutable = true; root.add(simAlarm)
  // 后 / 左实墙，前 / 右玻璃透视框；墙皮独立标记支持透明度
  walls.box(14, 4.8, .13, 0, 0, -4.92, wallFinish); walls.box(.13, 4.8, 10, -6.92, 0, 0, wallFinish)
  const glass = sceneMaterial({ color: P.glass, transparent: true, opacity: .14, metalness: .1, roughness: .16, depthWrite: false, side: THREE.DoubleSide }, opts.lowGpu)
  walls.box(.04, 4.25, 10, 6.9, .15, 0, glass)
  // 前墙留智能门洞（x=4~5.4），玻璃分两块
  walls.box(10.9, 3.5, .045, -1.5, .15, 4.9, glass); walls.box(1.2, 3.5, .045, 6.25, .15, 4.9, glass)
  // Blue ceramic dado on the solid rear and left walls.
  const dado = sceneMaterial({ color: 0x9fc9d6, roughness: .38 }, opts.lowGpu)
  pb.boxC(13.72, 1.05, .045, 0, .53, -4.83, dado); pb.boxC(.045, 1.05, 9.72, -6.83, .53, 0, dado)
  for (let x = -6.6; x < 6.8; x += .6) pb.boxC(.012, 1.02, .008, x, .53, -4.803, M.white)
  for (const y of [.35, .7, 1.05]) pb.boxC(13.7, .012, .008, 0, y, -4.803, M.white)
  walls.build(root).forEach(mesh => { mesh.userData.shell = true; mesh.userData.enclosure = true; mesh.material.userData.shell = true })
  pb.boxC(13.85, .22, .09, 0, .12, -4.82, M.darkGray); pb.boxC(.09, .22, 9.75, -6.82, .12, 0, M.darkGray)
  pb.boxC(13.75, .12, .045, 0, .19, -4.76, M.chrome); pb.boxC(.045, .12, 9.65, -6.76, .19, 0, M.chrome)
  for (const x of [-6.8, 0, 6.8]) for (const z of [-4.8, 4.8]) pb.box(.1, 4.7, .1, x, 0, z, M.steel)
  for (const y of [.15, 3.7, 4.6]) {
    pb.boxC(13.7, .07, .09, 0, y, 4.82, M.steel); pb.boxC(.09, .07, 9.6, 6.82, y, 0, M.steel)
  }
  for (const z of [-2.4, 0, 2.4]) pb.box(.06, 3.5, .06, 6.82, .15, z, M.steel)
  // 顶部吊顶与照明灯带，统一去顶标记
  roof.boxC(14, .08, 10, 0, 4.76, 0, M.roof)
  const glow = sceneMaterial({ color: 0xffffff, emissive: 0xfff3d1, emissiveIntensity: 1.35 }, opts.lowGpu)
  for (const z of [-3, 0, 3]) { roof.boxC(10, .055, .08, 0, 4.58, z, glow); roof.boxC(10.1, .09, .2, 0, 4.65, z, M.darkGray); for (const x of [-4.6, 4.6]) roof.boxC(.14, .16, .22, x, 4.65, z, M.steel) }
  roof.build(root).forEach(mesh => { mesh.userData.roof = true; mesh.material.userData.roof = true })
  // Double-leaf fire/security door with visible frame, hinges and panic hardware.
  const door = new THREE.Group(); door.name = '智能门禁'; door.position.set(4, 0, 4.84)
  const db = new PartBuilder()
  for (const [cx, hingeX] of [[.36, .06], [1.08, 1.38]]) {
    db.boxC(.7, 2.48, .07, cx, 1.24, 0, M.blue); db.boxC(.56, 1.52, .035, cx, 1.58, -.045, M.darkGray)
    db.boxC(.5, 1.34, .025, cx, 1.58, -.067, M.steel); db.boxC(.08, .34, .06, cx + (cx < .7 ? .24 : -.24), 1.05, -.08, M.chrome)
    for (const y of [.32, 1.2, 2.12]) db.cyl(.035, .12, hingeX, y, .02, M.chrome, 12, Math.PI / 2)
  }
  db.boxC(1.52, .1, .16, .74, 2.57, 0, M.darkGray); db.build(door)
  root.add(door); equip.push({ key: 'door', category: '门禁', name: '智能门禁', object: door })
  pb.box(.08, 2.6, .12, 3.92, 0, 4.84, M.darkGray); pb.box(.08, 2.6, .12, 5.43, 0, 4.84, M.darkGray); pb.boxC(1.6, .08, .12, 4.67, 2.62, 4.84, M.darkGray)
  const reader = new THREE.Group(); reader.name = '门禁读卡器'
  const rb = new PartBuilder(); rb.boxC(.17, .28, .1, 5.65, 1.45, 4.76, M.graphite); rb.boxC(.1, .065, .015, 5.65, 1.5, 4.7, M.screen); rb.build(reader)
  root.add(reader); equip.push({ key: 'reader', category: '门禁', name: '门禁读卡器', object: reader })
  const doorSensors = new PartBuilder(); doorSensors.boxC(.09, .045, .045, 4.13, 2.43, 4.73, M.yellow); doorSensors.boxC(.09, .045, .045, 4.2, 2.43, 4.73, M.white)
  doorSensors.boxC(.75, .2, .035, 4.68, 2.86, 4.73, M.graphite)
  const plaque = new THREE.Mesh(new THREE.PlaneGeometry(.68, .13), new THREE.MeshBasicMaterial({ map: textTexture('泵房 01 · 受控区域', { font: 'bold 18px sans-serif', bg: '#172b39', color: '#e8f7fb' }), side: THREE.DoubleSide }))
  plaque.position.set(4.68, 2.86, 4.7); root.add(plaque); doorSensors.build(root)
  const hardware = new PartBuilder(); hardware.boxC(.52, .06, .12, 4.68, 2.48, 4.8, M.chrome)
  for (const y of [.38, 1.22, 2.08]) hardware.boxC(.055, .2, .1, 4.09, y, 4.8, M.chrome)
  hardware.boxC(.48, .045, .06, 4.68, 1.12, 4.77, M.stainless); hardware.build(root)
  // Wall-mounted industrial dehumidifier with intake grille and condensate drain.
  const dehumidifier = new THREE.Group(); dehumidifier.name = '工业除湿机'
  const dh = new PartBuilder(); dh.boxC(1.05, 1.45, .42, -5.72, 1.15, -4.38, M.white); dh.boxC(.78, .62, .035, -5.72, .82, -4.15, M.graphite)
  for (let i = 0; i < 7; i++) dh.boxC(.68, .035, .025, -5.72, .58 + i * .075, -4.12, M.chrome)
  dh.boxC(.3, .18, .035, -5.72, 1.72, -4.15, M.screen); dh.cyl(.025, .8, -5.25, .35, -4.1, M.pipeBlue, 10)
  dh.build(dehumidifier); root.add(dehumidifier); equip.push({ key: 'dehumidifier', category: '环境设备', name: '工业除湿机', object: dehumidifier })
  // 后墙变频配电柜矩阵
  const cabinets = new THREE.Group(), cb = new PartBuilder(); cabinets.name = '变频配电柜矩阵'
  for (let i = 0; i < 4; i++) {
    const x = 2.4 + i * .95
    cb.boxC(.82, 2.2, .58, x, 1.1, -4.35, M.white); cb.boxC(.72, .07, .025, x, 2, -4.04, M.blue)
    cb.boxC(.36, .24, .02, x, 1.65, -4.03, M.screen)
    cb.boxC(.025, .22, .03, x + .25, 1.25, -4.03, M.steel)
    for (let j = 0; j < 5; j++) cb.boxC(.56, .022, .025, x, .3 + j * .09, -4.03, M.grating)
  }
  cb.build(cabinets); root.add(cabinets); equip.push({ key: 'power', category: '配电柜', name: '变频配电柜矩阵', object: cabinets })
  // 水浸探头和地沟波纹，只有报警才显示
  const flood = new THREE.Group(); flood.name = '水浸探测线与传感器'
  const sensor = new THREE.Mesh(new THREE.CylinderGeometry(.12, .14, .07, 20), M.white); sensor.position.set(2.7, .1, 3.32); flood.add(sensor)
  const rings = []
  const sensingCable = new PartBuilder()
  for (const z of [3.22, 3.76]) sensingCable.cyl(.012, 12.2, 0, .09, z, M.yellow, 6, 0, 0, Math.PI / 2)
  for (const x of [-6.1, 6.1]) sensingCable.cyl(.012, .54, x, .09, 3.49, M.yellow, 6, Math.PI / 2)
  sensingCable.build(flood)
  for (let i = 0; i < 3; i++) {
    const ring = new THREE.Mesh(new THREE.RingGeometry(.2, .24, opts.lowGpu ? 16 : 32), new THREE.MeshBasicMaterial({ color: P.fault, transparent: true, opacity: .7, depthWrite: false, side: THREE.DoubleSide }))
    ring.rotation.x = -Math.PI / 2; ring.position.set(2.7, .08 + i * .002, 3.5); ring.userData.noPick = true; ring.userData.materialMutable = true; rings.push(ring); flood.add(ring)
  }
  root.add(flood); equip.push({ key: 'flood', category: '水浸', name: '地沟水浸传感器', object: flood })
  // 吸顶烟感位于顶层下方，去顶仍可定位安防测点
  const smoke = new THREE.Group(); smoke.name = '吸顶烟感'
  const smokeBody = new THREE.Mesh(new THREE.CylinderGeometry(.17, .2, .08, 24), M.white); smokeBody.position.set(.8, 4.38, 1.9); smoke.add(smokeBody)
  const smokeMaterial = opts.lowGpu ? new THREE.MeshLambertMaterial({ color: P.run, emissive: P.run }) : lampMat(P.run)
  const smokeLamp = new THREE.Mesh(new THREE.SphereGeometry(.045, 12, 8), smokeMaterial); smokeLamp.userData.materialMutable = true; smokeLamp.position.set(.8, 4.31, 1.9); smoke.add(smokeLamp)
  root.add(smoke); equip.push({ key: 'smoke', category: '烟感', name: '吸顶烟感探头', object: smoke })
  const camera = new THREE.Group(); camera.name = '高清半球摄像机'
  const arm = new THREE.Mesh(new THREE.BoxGeometry(.42, .07, .07), M.steel); arm.position.set(5.48, 3.75, -4.67); camera.add(arm)
  const mount = new THREE.Mesh(new THREE.CylinderGeometry(.18, .18, .09, 24), M.white); mount.position.set(5.7, 3.65, -4.65); camera.add(mount)
  const dome = new THREE.Mesh(new THREE.SphereGeometry(.16, opts.lowGpu ? 12 : 24, opts.lowGpu ? 8 : 16, 0, Math.PI * 2, 0, Math.PI / 2), M.glassTint); dome.rotation.x = Math.PI; dome.position.set(5.7, 3.61, -4.65); camera.add(dome)
  const lens = new THREE.Mesh(new THREE.SphereGeometry(.07, opts.lowGpu ? 8 : 16, opts.lowGpu ? 6 : 12), M.graphite); lens.position.set(5.7, 3.53, -4.57); camera.add(lens)
  root.add(camera); equip.push({ key: 'camera', category: '摄像机', name: '高清半球摄像机', object: camera })
  // Ceiling smoke detector, sealed LED battens and a ducted exhaust louver.
  const ceilingDetails = new PartBuilder(), ceilingMeshes = new THREE.Group(); ceilingMeshes.name = '顶棚灯具与风管'
  for (const [x, z] of [[-4.1, -1.8], [0, -1.8], [4.1, -1.8], [-4.1, 1.5], [0, 1.5], [4.1, 1.5]]) {
    ceilingDetails.boxC(2.7, .055, .18, x, 4.48, z, M.white); ceilingDetails.boxC(2.48, .025, .07, x, 4.44, z, glow)
    for (const dx of [-1.22, 1.22]) ceilingDetails.boxC(.07, .1, .22, x + dx, 4.48, z, M.steel)
  }
  ceilingDetails.boxC(.78, .52, .24, -5.95, 3.05, -4.64, M.darkGray); ceilingDetails.boxC(.62, .36, .04, -5.95, 3.05, -4.49, M.steel)
  for (let i = 0; i < 7; i++) ceilingDetails.boxC(.52, .025, .035, -5.95, 2.9 + i * .05, -4.45, M.chrome)
  ceilingDetails.build(ceilingMeshes).forEach(mesh => { mesh.userData.roof = true; mesh.material.userData.roof = true }); root.add(ceilingMeshes)
  // Removable anti-flood barrier at the entrance with yellow/black safety markings.
  const barrier = new THREE.Group(); barrier.name = '防淹挡板'; barrier.position.set(4.68, .23, 4.76)
  const bb = new PartBuilder(); bb.boxC(1.55, .42, .09, 0, .21, 0, M.yellow)
  for (let i = 0; i < 6; i++) bb.boxC(.12, .43, .095, -.65 + i * .26, .21, .012, M.graphite, 0, 0, -.55)
  bb.build(barrier); root.add(barrier); equip.push({ key: 'flood-barrier', category: '防淹设施', name: '入口防淹挡板', object: barrier })
  // Environmental status stack on the room control pillar.
  const envLight = new THREE.Group(); envLight.name = '环境状态指示灯'
  const ep = new PartBuilder(); ep.boxC(.22, 1.1, .22, -6.35, 2.05, 3.95, M.graphite); ep.cyl(.07, .16, -6.35, 2.62, 3.95, M.green, 16); ep.cyl(.07, .16, -6.35, 2.42, 3.95, M.yellow, 16); ep.cyl(.07, .16, -6.35, 2.22, 3.95, M.red, 16); ep.build(envLight); root.add(envLight)
  equip.push({ key: 'environment-status', category: '环境监测', name: '环境状态指示灯', object: envLight })
  const sign = new THREE.Mesh(new THREE.PlaneGeometry(2.7, .46), new THREE.MeshBasicMaterial({ map: textTexture('二次供水泵房 · 非请勿入', { font: 'bold 34px sans-serif', bg: '#10253b', color: '#e0f2fe' }), side: THREE.DoubleSide }))
  sign.position.set(-.6, 3.65, -4.85); root.add(sign)
  const rules = new THREE.Mesh(new THREE.PlaneGeometry(2.4, .42), new THREE.MeshBasicMaterial({ map: textTexture('卫生制度 · 巡检 · 清洗消毒 · 禁堆物', { font: 'bold 22px sans-serif', bg: '#f3f0dc', color: '#21403d' }), side: THREE.DoubleSide }))
  rules.position.set(-3.4, 2.55, -4.85); root.add(rules)
  equip.forEach(item => { if (item.object) item.object.userData.__equip = item; item.name = item.name || item.label || item.key })
  pb.build(root); root.userData.size = meta.size; root.userData.labelAnchor = new THREE.Vector3(0, meta.size.h + 1, 0); root.userData.equip = equip
  let state = { doorOpen: false, floodAlarm: false, smokeAlarm: false, ...opts.state }
  root.userData.updateState = next => { state = { ...state, ...next } }
  root.userData.animate = (t, dt = 1 / 60, next) => {
    if (next && typeof next === 'object') root.userData.updateState(next)
    door.rotation.y = THREE.MathUtils.damp(door.rotation.y, state.doorOpen ? Math.PI * .46 : 0, 4, dt)
    rings.forEach((ring, i) => {
      const phase = (t * .7 + i / 3) % 1; ring.visible = !!state.floodAlarm; ring.scale.setScalar(1 + phase * 5)
      ring.material.opacity = (1 - phase) * .7; ring.material.color.setHex(Math.sin(t * 7) > 0 ? P.fault : P.cyan)
    })
    smokeLamp.material.color.setHex(state.smokeAlarm ? P.fault : P.run); smokeLamp.material.emissive.copy(smokeLamp.material.color); smokeLamp.material.emissiveIntensity = state.smokeAlarm ? 1 + Math.sin(t * 6) * .8 : .35
    const rise = THREE.MathUtils.clamp(Number(state.simSumpLevel) || 0, 0, .72); sumpWater.scale.y = Math.max(.04, rise / .7); sumpWater.position.y = -.4 + rise / 2
    const simAlarmOn = rise >= .45; simAlarm.visible = simAlarmOn; simAlarm.material.color.setHex(simAlarmOn && Math.sin(t * 7) > 0 ? P.fault : P.yellow); simAlarm.material.emissive.copy(simAlarm.material.color)
  }
  root.userData.animate(0, 0); return root
}
