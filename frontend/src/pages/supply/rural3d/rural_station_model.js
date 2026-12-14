import * as THREE from 'three'
import { M, lampMat } from '../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { signalTower, applyLamps } from '../../wwtp/twin3d/core/common.js'
import { P } from '../../wwtp/twin3d/core/palette.js'

export const meta = {
  type: 'rural_station',
  name: '一体化农村供水水站',
  refs: ['农村饮用水一体化净水设备常见工艺：混凝絮凝、过滤、超滤、紫外消毒及变频供水。'],
  size: { w: 12, d: 8, h: 5.2 },
}

const std = (color, roughness = 0.5, metalness = 0.25, extra = {}) => new THREE.MeshStandardMaterial({ color, roughness, metalness, ...extra })
const vec = (v) => new THREE.Vector3(...v)
function pipeBetween(pb, a, b, radius, mat) {
  const d = vec(b).sub(vec(a)), len = d.length()
  const q = new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 1, 0), d.normalize())
  pb.add(new THREE.CylinderGeometry(radius, radius, len, 12), mat, (a[0] + b[0]) / 2, (a[1] + b[1]) / 2, (a[2] + b[2]) / 2, ...new THREE.Euler().setFromQuaternion(q).toArray().slice(0, 3))
}
function makeScreen(state, station) {
  const canvas = document.createElement('canvas'); canvas.width = 512; canvas.height = 256
  const c = canvas.getContext('2d')
  c.fillStyle = '#07182a'; c.fillRect(0, 0, 512, 256)
  c.strokeStyle = '#1b5274'; c.lineWidth = 5; c.strokeRect(8, 8, 496, 240)
  c.fillStyle = '#68d7f4'; c.font = 'bold 28px sans-serif'; c.fillText('一体化供水 PLC', 26, 42)
  c.font = '22px sans-serif'; c.fillStyle = '#e3f5ff'
  c.fillText(`压力 ${Number(state.pressMPa || 0).toFixed(3)} MPa`, 28, 94)
  c.fillText(`余氯 ${Number(state.cl || 0).toFixed(2)} mg/L`, 28, 142)
  c.fillText(`浊度 ${Number(state.turb || 0).toFixed(2)} NTU`, 28, 190)
  c.fillStyle = '#79e3bd'; c.fillText(`${station?.name || '农村水站'} · 在线监测`, 28, 226)
  const texture = new THREE.CanvasTexture(canvas); texture.colorSpace = THREE.SRGBColorSpace
  return new THREE.MeshBasicMaterial({ map: texture })
}

export function build(opts = {}) {
  const station = opts.station || opts
  const initial = opts.state || station
  const state = {
    status: initial.status || 'running', pressMPa: Number(initial.pressMPa ?? 0.28),
    cl: Number(initial.cl ?? 0.12), turb: Number(initial.turb ?? 0.45),
    flowM3h: Number(initial.flowM3h ?? 8), isMulti: initial.isMulti ?? station.kind === '联村水站',
  }
  const multi = opts.kind === '联村水站' || state.isMulti
  const group = new THREE.Group(); group.name = opts.id || station.id || meta.type
  const pb = new PartBuilder()
  const shellMat = std(P.blue, 0.3, 0.55, { transparent: true, opacity: opts.shellAlpha ?? 0.45, depthWrite: false })
  shellMat.userData.shell = true
  const outMat = std(state.cl < 0.05 || state.turb > 1 ? P.idle : P.lineWater, 0.3, 0.4, { emissive: state.cl < 0.05 || state.turb > 1 ? P.idle : P.lineWater, emissiveIntensity: 0.35 })
  outMat.userData.discharge = true
  const flowMat = std(P.effluent, 0.18, 0.15, { emissive: P.lineWater, emissiveIntensity: 0.3 })
  const tankCenters = multi ? [-1.85, 1.85] : [0]
  const animatedWater = [], pumpRotors = [], uvMats = [], pumpMats = []
  const tower = signalTower(group, 5.15, 1.1, -2.65, 0.36)

  // Raised concrete skid and perimeter curb.
  pb.box(10.8, 0.24, 6.8, 0, 0, 0, M.concrete)
  pb.box(9.5, 0.12, 5.6, 0, 0.24, 0, M.concreteLight)
  // Raw water buffer tank at the inlet end.
  pb.boxC(1.5, 1.3, 1.7, -4.05, 1.0, 0, M.waterClear)
  pb.boxC(1.58, 0.12, 1.78, -4.05, 1.72, 0, M.steel)
  pb.boxC(1.62, 0.12, 1.82, -4.05, 0.32, 0, M.steel)
  pb.boxC(1.68, 1.34, 0.08, -4.05, 1.02, 0.85, M.steel)
  pb.boxC(1.68, 1.34, 0.08, -4.05, 1.02, -0.85, M.steel)
  pb.boxC(0.08, 1.34, 1.62, -4.85, 1.02, 0, M.steel)
  pb.boxC(0.08, 1.34, 1.62, -3.25, 1.02, 0, M.steel)
  // Inlet pipe and water level.
  pipeBetween(pb, [-5.65, 1.1, 0], [-4.9, 1.1, 0], 0.11, M.pipeBlue)
  const rawLevel = new THREE.Mesh(new THREE.BoxGeometry(1.38, 0.035, 1.42), M.waterClear); rawLevel.position.set(-4.05, 1.22, 0); group.add(rawLevel); animatedWater.push(rawLevel)

  // Twin or single integrated flocculation, filtration and ultrafiltration vessel(s).
  for (const x of tankCenters) {
    const shell = new THREE.Group(); shell.name = `净水罐外壳 ${x}`
    const w = multi ? 2.5 : 3.5, d = 3.15, h = 3.25, y = 2.03
    const panels = [
      [w, h, 0.12, x, y, -d / 2], [w, h, 0.12, x, y, d / 2],
      [0.12, h, d, x - w / 2, y, 0], [0.12, h, d, x + w / 2, y, 0],
    ]
    for (const [pw, ph, pd, px, py, pz] of panels) {
      const mesh = new THREE.Mesh(new THREE.BoxGeometry(pw, ph, pd), shellMat.clone())
      mesh.position.set(px, py, pz); mesh.userData.shell = true; shell.add(mesh)
    }
    const lid = new THREE.Mesh(new THREE.BoxGeometry(w, 0.16, d), shellMat.clone()); lid.position.set(x, y + h / 2, 0); lid.userData.shell = true; shell.add(lid)
    group.add(shell)
    // Transparent inspection window leaves filter media and membrane racks readable.
    pb.boxC(w - 0.35, 0.06, d - 0.35, x, 0.5, 0, M.darkGray)
    for (let i = 0; i < 7; i++) {
      const z = -1.15 + i * 0.38
      pb.boxC(w - 0.38, 0.045, 0.055, x, 1.55 + (i % 2) * 0.12, z, M.lamella)
    }
    for (let i = 0; i < 9; i++) {
      const z = -1.08 + i * 0.27
      pb.cyl(0.018, 1.05, x + (multi ? -0.28 : 0.28), 2.0, z, M.membrane, 8)
    }
    const water = new THREE.Mesh(new THREE.BoxGeometry(w - 0.32, 0.08, d - 0.3), flowMat); water.position.set(x, 1.15, 0); group.add(water); animatedWater.push(water)
    // Structural hoops and access hatch.
    for (const yy of [0.48, 3.05, 3.64]) pb.boxC(w + 0.13, 0.055, d + 0.13, x, yy, 0, M.steel)
    pb.cyl(0.27, 0.1, x, 3.82, 0.45, M.steel, 20)
  }
  // Process pipes connect buffer, vessel train, UV and booster skid.
  pipeBetween(pb, [-3.25, 1.55, 0], [tankCenters[0] - (multi ? 1.2 : 1.75), 1.55, 0], 0.1, M.pipeBlue)
  if (multi) pipeBetween(pb, [0, 1.55, 0], [1.85, 1.55, 0], 0.08, M.pipeBlue)

  // UV stainless sleeve, glowing only while station is running.
  const uv = new THREE.Group(); uv.name = '紫外线消毒器'; uv.userData.category = '紫外模块'
  const sleeve = new THREE.Mesh(new THREE.CylinderGeometry(0.2, 0.2, 1.65, 24), M.chrome); sleeve.rotation.z = Math.PI / 2; sleeve.position.set(3.45, 1.2, 0); uv.add(sleeve)
  const uvMat = new THREE.MeshStandardMaterial({ color: P.uvLamp, emissive: P.uvEmissive, emissiveIntensity: 1.15, transparent: true, opacity: 0.9 })
  const lamp = new THREE.Mesh(new THREE.CylinderGeometry(0.065, 0.065, 1.4, 16), uvMat); lamp.rotation.z = Math.PI / 2; lamp.position.copy(sleeve.position); uv.add(lamp); uvMats.push(uvMat)
  group.add(uv)
  pipeBetween(pb, [multi ? 3.1 : 2.5, 1.2, 0], [4.2, 1.2, 0], 0.13, M.pipeGray)

  // Two variable frequency booster pumps, each with a rotating fan and isolation valves.
  const pumps = new THREE.Group(); pumps.name = '双变频供水加压泵组'; pumps.userData.category = '水泵'
  for (let i = 0; i < 2; i++) {
    const z = i === 0 ? -0.78 : 0.78, x = 1.4
    pb.boxC(0.9, 0.18, 0.72, x, 0.62, z, M.darkGray)
    pb.cyl(0.3, 0.65, x, 1.05, z, M.motorBlue, 24, 0, 0, Math.PI / 2)
    pb.cyl(0.21, 0.16, x + 0.42, 1.05, z, M.steel, 24, 0, 0, Math.PI / 2)
    const rotor = new THREE.Group(); rotor.position.set(x + 0.54, 1.05, z); rotor.userData.category = '水泵叶轮'
    const bladeMat = M.chrome.clone()
    for (let b = 0; b < 5; b++) { const a = b * Math.PI * 2 / 5; const blade = new THREE.Mesh(new THREE.BoxGeometry(0.22, 0.035, 0.055), bladeMat); blade.rotation.x = a; rotor.add(blade) }
    group.add(rotor); pumpRotors.push(rotor)
    pb.cyl(0.36, 0.22, x - 0.42, 1.05, z, M.pipeBlue, 24, 0, 0, Math.PI / 2)
    const statusMat = new THREE.MeshStandardMaterial({ color: P.run, emissive: P.run, emissiveIntensity: 0.6 }); pumpMats.push(statusMat)
    const led = new THREE.Mesh(new THREE.SphereGeometry(0.07, 12, 8), statusMat); led.position.set(x, 1.5, z); pumps.add(led)
  }
  group.add(pumps)

  // PLC cabinet and live CanvasTexture panel.
  const cabinet = new THREE.Group(); cabinet.name = 'PLC 加药测控箱'; cabinet.userData.category = '仪表'
  pb.boxC(1.0, 1.4, 0.72, -0.05, 1.06, 2.28, M.wallPanel)
  pb.boxC(0.8, 0.62, 0.025, -0.05, 1.35, 1.9, M.graphite)
  const screen = new THREE.Mesh(new THREE.PlaneGeometry(0.72, 0.36), makeScreen(state, station)); screen.position.set(-0.05, 1.39, 1.88); cabinet.add(screen)
  group.add(cabinet)

  // Photovoltaic canopy with visible cells, fence, CCTV mast and process labels.
  const roofMat = std(P.roof, 0.45, 0.3); roofMat.userData.roof = true
  for (const x of [-3.1, -0.2, 2.7]) pb.boxC(0.09, 2.6, 0.09, x, 3.55, -2.45, M.steel)
  pb.boxC(7.2, 0.1, 2.2, -0.2, 4.88, -2.45, roofMat)
  for (let i = 0; i < 8; i++) pb.boxC(0.83, 0.025, 1.9, -3.35 + i * 0.9, 4.95, -2.45, M.navy)
  for (const x of [-5, 5]) for (const z of [-3.15, 3.15]) pb.cyl(0.035, 1.4, x, 0.95, z, M.steel, 8)
  for (const z of [-3.15, 3.15]) { pb.boxC(10, 0.035, 0.035, 0, 0.65, z, M.steel); pb.boxC(10, 0.035, 0.035, 0, 1.25, z, M.steel) }
  for (const x of [-5, 5]) { pb.boxC(0.035, 0.035, 6.3, x, 0.65, 0, M.steel); pb.boxC(0.035, 0.035, 6.3, x, 1.25, 0, M.steel) }
  pb.cyl(0.045, 3.1, 5.15, 2.05, -2.65, M.steel, 10)
  pb.boxC(0.34, 0.22, 0.2, 5.15, 3.68, -2.65, M.darkGray)
  // Colored utility headers and discharge line.
  pipeBetween(pb, [3.95, 1.2, 0], [5.2, 1.2, 0], 0.09, outMat)
  pipeBetween(pb, [5.2, 1.2, 0], [5.55, 0.45, 0], 0.09, outMat)
  const meshes = pb.build(group)
  const dischargeMesh = meshes.find(mesh => mesh.material.userData.discharge)
  group.userData.size = { w: multi ? 13 : meta.size.w, d: meta.size.d, h: meta.size.h }
  group.userData.labelAnchor = new THREE.Vector3(0, 5.35, 0)
  group.userData.equip = [
    { key: 'filter', category: '膜组器', object: group.children.find(c => c.name.startsWith('净水罐')) || group },
    { key: 'uv', category: '紫外模块', object: uv },
    { key: 'booster', category: '水泵', object: pumps },
    { key: 'plc', category: '仪表', object: cabinet },
  ]
  group.userData.state = state
  group.userData.setShellAlpha = alpha => {
    for (const child of group.children) child.traverse?.(obj => { if (obj.userData.shell && obj.material) { obj.material.transparent = alpha < 1; obj.material.opacity = alpha; obj.material.depthWrite = alpha >= 1 } })
  }
  group.userData.setState = next => {
    Object.assign(state, next || {})
    const fault = state.status === 'fault' || state.status === 'offline' || state.status === '停机'
    const qualityAlert = Number(state.cl) < 0.05 || Number(state.turb) > 1
    applyLamps(tower, fault ? 'fault' : 'run')
    uvMat.emissiveIntensity = fault ? 0 : 1.15
    uvMat.color.setHex(fault ? P.uvOff : P.uvLamp)
    pumpMats.forEach(m => { m.color.setHex(fault ? P.fault : P.run); m.emissive.setHex(fault ? P.fault : P.run) })
    if (dischargeMesh) { dischargeMesh.material.color.setHex(qualityAlert ? P.idle : P.lineWater); dischargeMesh.material.emissive.setHex(qualityAlert ? P.idle : P.lineWater) }
    const c = screen.material.map.image.getContext('2d'); c.fillStyle = '#07182a'; c.fillRect(8, 8, 496, 240)
    c.fillStyle = '#68d7f4'; c.font = 'bold 28px sans-serif'; c.fillText('一体化供水 PLC', 26, 42)
    c.font = '22px sans-serif'; c.fillStyle = '#e3f5ff'; c.fillText(`压力 ${Number(state.pressMPa).toFixed(3)} MPa`, 28, 94); c.fillText(`余氯 ${Number(state.cl).toFixed(2)} mg/L`, 28, 142); c.fillText(`浊度 ${Number(state.turb).toFixed(2)} NTU`, 28, 190); c.fillText(`${station?.name || '农村水站'} · 在线监测`, 28, 226)
    screen.material.map.needsUpdate = true
  }
  group.userData.animate = (t, dt = 0) => {
    const fault = ['fault', 'offline', 'stopped', '停机'].includes(state.status)
    const running = !fault
    if (running) pumpRotors.forEach((r, i) => { r.rotation.x += dt * (i ? -9 : 9) })
    pumpMats.forEach(m => { m.emissiveIntensity = fault ? (Math.sin(t * 8) > 0 ? 1.2 : 0.12) : 0.6 })
    animatedWater.forEach((w, i) => { w.position.y = (i === 0 ? 1.22 : 1.15) + (running ? Math.sin(t * 2 + i) * 0.025 : 0) })
  }
  group.userData.setStatus = status => group.userData.setState({ status })
  group.userData.meshes = meshes
  return group
}
