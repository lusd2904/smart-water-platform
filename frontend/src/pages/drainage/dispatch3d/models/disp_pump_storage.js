import * as THREE from 'three'
import { P } from '../../../wwtp/twin3d/core/palette.js'
import { M as STANDARD_M } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../../wwtp/twin3d/core/builder.js'
import { sceneMaterials } from '../../pump3d/lowGpu.js'

export const meta = { type: 'disp_pump_storage', name: '提升泵站与地下调蓄池', size: { w: 22, d: 12, h: 8 } }
const clamp = THREE.MathUtils.clamp
const box = (group, w, h, d, x, y, z, material) => {
  const mesh = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), material)
  mesh.position.set(x, y, z); group.add(mesh); return mesh
}
const cyl = (group, radius, height, x, y, z, material, rx = 0, rz = 0, segments = 16) => {
  const mesh = new THREE.Mesh(new THREE.CylinderGeometry(radius, radius, height, segments), material)
  mesh.position.set(x, y, z); mesh.rotation.set(rx, 0, rz); group.add(mesh); return mesh
}

export function buildPumpStorage(opts = {}) {
  const M = sceneMaterials(STANDARD_M, opts.lowGpu)
  const group = new THREE.Group(), shell = new PartBuilder(), detail = new PartBuilder()
  group.name = meta.type; group.userData.size = { ...meta.size }

  // Cutaway basin: front wall is low so the wet well, pump set and storage bays read clearly.
  shell.box(21.5, .38, 11.5, 0, -3.82, 0, M.concreteDark)
  shell.box(.42, 4.9, 11.5, -10.55, -3.82, 0, M.concrete)
  shell.box(.42, 4.9, 11.5, 10.55, -3.82, 0, M.concrete)
  shell.box(21.5, 4.9, .42, 0, -3.82, -5.55, M.concrete)
  shell.box(21.5, .35, .9, 0, -3.05, 5.1, M.concrete)
  // Pump wet well and neighboring four bay storage gallery.
  shell.box(.34, 4.8, 5.1, -1.45, -3.82, 2.8, M.concreteDark)
  for (const x of [1.2, 4.65, 8.1]) shell.box(.25, 4.75, 10.8, x, -3.82, 0, M.concreteDark)
  shell.box(12.7, .3, .25, 4.15, -1.4, 0, M.concreteDark)
  // Reinforced concrete columns, deck beams and washdown channel in each storage bay.
  for (const x of [2.2, 4.0, 5.8, 7.6, 9.4]) for (const z of [-4.45, -1.7, 1.05, 3.8]) {
    shell.box(.2, 4.35, .2, x, -3.82, z, M.concreteLight)
  }
  for (const x of [2.4, 5.8, 9.2]) shell.box(2.7, .16, .28, x, .45, -2.8, M.steel)
  shell.box(11.9, .16, .48, 4.6, -3.35, .2, M.grating)
  shell.box(11.9, .24, .4, 4.6, -3.52, .2, M.concreteDark)
  // Above-grade pump hall, switch room and translucent roof for a readable crane.
  shell.box(9.6, .28, 5.35, -5.5, 1.18, -2.65, M.concreteTop)
  shell.box(.18, 3.25, 5.2, -10.15, 2.9, -2.65, M.wallPanel)
  shell.box(.18, 3.25, 5.2, -.85, 2.9, -2.65, M.wallPanel)
  shell.box(9.2, 3.25, .18, -5.5, 2.9, -5.18, M.wallPanel)
  shell.box(4.4, 3.25, .18, -3.45, 2.9, -.13, M.wallPanel)
  shell.box(2.35, 3.25, .18, -9.0, 2.9, -.13, M.wallPanel)
  shell.box(2.35, 3.25, .18, -2.0, 2.9, -.13, M.wallPanel)
  shell.box(4.2, .18, 5.2, -5.5, 4.58, -2.65, M.glassTint)
  // Electrical room beside the pump hall.
  shell.box(2.55, .25, 4.4, -8.0, 1.18, 2.35, M.concreteTop)
  shell.box(2.55, 2.75, .16, -8.0, 2.65, 4.45, M.wallPanel)
  shell.box(.16, 2.75, 4.25, -9.2, 2.65, 2.35, M.wallPanel)
  shell.box(.16, 2.75, 4.25, -6.8, 2.65, 2.35, M.wallPanel)
  // Roof ventilation, louver strips, safety door canopy and two beam crane.
  for (const y of [2.0, 2.2, 2.4, 2.6, 2.8, 3.0, 3.2]) shell.box(1.3, .055, .1, -5.5, y, -.025, M.steel)
  shell.box(1.15, 2.15, .08, -8.0, 2.25, 4.55, M.blue)
  shell.box(1.7, .12, 1.0, -8.0, 3.92, 4.4, M.yellow)
  shell.box(8.1, .14, .22, -5.5, 4.05, -4.35, M.steelBlue)
  shell.box(8.1, .14, .22, -5.5, 4.05, -.95, M.steelBlue)
  shell.box(.5, .3, 3.5, -5.5, 4.15, -2.65, M.blue)
  shell.box(.22, 1.25, .22, -5.5, 3.35, -2.65, M.chrome)
  shell.box(.65, .16, .65, -5.5, 2.68, -2.65, M.yellow)
  for (const x of [-7.9, -7.0, -6.1, -5.2, -4.3, -3.4]) {
    shell.cyl(.36, .14, x, 4.03, -3.8, M.steel, 0, 0, 20)
    shell.cyl(.25, .05, x, 4.13, -3.8, M.chrome, 0, 0, 16)
  }
  // Filter vessel, duct, and yellow stainless guard rails around the access deck.
  shell.cyl(.72, 1.65, -8.0, 1.75, 1.65, M.frp, 0, 0, 20)
  shell.cyl(.8, .16, -8.0, 2.6, 1.65, M.green, 0, 0, 20)
  shell.cyl(.12, 2.0, -8.75, 2.45, 1.65, M.pipeGreen, 0, 0, 12)
  for (const x of [-9.0, -7.0]) {
    shell.box(.07, .75, .07, x, 1.62, 4.0, M.railing)
    shell.box(.07, .75, .07, x, 1.62, 2.55, M.railing)
  }
  shell.box(2.0, .07, .07, -8.0, 1.96, 3.28, M.railing)
  shell.box(2.0, .07, .07, -8.0, 1.38, 3.28, M.railing)
  // Access hatches and planted strip at grade.
  for (const x of [1.9, 9.7]) {
    shell.box(1.05, .12, 1.05, x, 1.04, 4.35, M.steel)
    shell.box(.08, .22, .08, x - .52, 1.18, 3.72, M.railing)
    shell.box(.08, .22, .08, x + .52, 1.18, 3.72, M.railing)
    shell.box(1.12, .06, .06, x, 1.28, 3.72, M.railing)
  }
  shell.box(3.0, .12, .9, 5.2, .86, 5.2, M.grass)
  // Yard electrical cabinets and a weather canopy at the service entrance.
  shell.box(1.05, 1.25, .62, -1.9, .68, 4.45, M.steelBlue)
  shell.box(.82, 1.0, .035, -1.9, .68, 4.78, M.wallPanel)
  shell.box(1.3, .09, .88, -1.9, 1.34, 4.38, M.yellow)
  shell.box(.42, .72, .38, -3.0, .45, 4.72, M.blue)
  shell.box(.08, .36, .025, -3.0, .48, 4.93, M.white)
  // Grade vents and access manholes above the underground storage bays.
  for (const x of [3.0, 7.2]) {
    shell.cyl(.18, 1.48, x, 1.7, 4.0, M.pipeGray, 12)
    shell.cyl(.29, .12, x, 2.48, 4.0, M.steelBlue, 16)
    shell.cyl(.37, .1, x, 1.12, 4.35, M.concreteDark, 16)
    shell.cyl(.31, .055, x, 1.2, 4.35, M.graphite, 16)
    for (let i = 0; i < 6; i++) shell.box(.035, .045, .28, x - .12 + i * .048, 1.235, 4.35, M.chrome)
  }
  shell.build(group)

  // Keep transparent front cutaway panes separate from opaque concrete so the interior remains legible.
  const cutawayMat = M.glass.clone(); cutawayMat.opacity = .16; cutawayMat.depthWrite = false
  const wetwellWindow = box(group, 3.25, 4.55, .08, -5.2, -1.35, 5.03, cutawayMat)
  wetwellWindow.userData.shell = true
  const tankWindow = box(group, 12.2, 4.55, .08, 4.6, -1.35, 5.02, cutawayMat)
  tankWindow.userData.shell = true

  // Four vertical submersible pumps with volute bases, risers, check valves and motors.
  const pumps = [], pumpLamps = [], pumpAssembly = new PartBuilder()
  for (let i = 0; i < 4; i++) {
    const x = -6.3 + i * .78, pump = new THREE.Group(); pump.position.set(x, -.58, 1.45); group.add(pump)
    // Individual coupling feet, discharge bends and flange rings clarify the pump set.
    pumpAssembly.cyl(.42, .12, x, -3.48, 1.45, M.concreteLight, 12)
    pumpAssembly.cyl(.29, .65, x, -2.73, 1.45, M.motorBlue, 12)
    pumpAssembly.cyl(.36, .18, x, -3.08, 1.45, M.steel, 12)
    pumpAssembly.cyl(.21, .42, x, -3.12, 1.59, M.pipeBlue, 12, Math.PI / 2)
    pumpAssembly.cyl(.095, 2.2, x, -1.45, 1.31, M.pipeBlue, 10)
    for (const y of [-2.38, -.55]) {
      pumpAssembly.cyl(.145, .09, x, y, 1.31, M.chrome, 10)
      pumpAssembly.cyl(.16, .035, x, y, 1.31, M.steel, 10)
    }
    pumpAssembly.cyl(.15, .28, x, -.63, 1.31, M.steel, 10)
    pumpAssembly.cyl(.105, .52, x, -.2, 1.31, M.pipeBlue, 10)
    pumpAssembly.cyl(.16, .16, x, -.46, 1.31, M.orange, 10, 0, 0, Math.PI / 2)
    pumpAssembly.cyl(.24, .14, x, .08, 1.31, M.steel, 10)
    pumpAssembly.box(.13, .3, .13, x, .33, 1.31, M.steel)
    const lampMat = (opts.lowGpu ? new THREE.MeshLambertMaterial({ color: P.idle, emissive: P.idle, emissiveIntensity: 1 }) : new THREE.MeshStandardMaterial({ color: P.idle, emissive: P.idle, emissiveIntensity: 1, roughness: .35 })).clone()
    const lamp = cyl(pump, .075, .13, .24, .53, .12, lampMat, 0, 0, 10); lamp.userData.materialMutable = true
    pumps.push(pump); pumpLamps.push(lamp)
  }
  pumpAssembly.build(group, { shadow: !opts.lowGpu })
  // Slanted mechanical screen and level staff.
  const screen = new THREE.Group(); screen.position.set(-2.9, -1.65, 2.6); screen.rotation.z = -.38; group.add(screen)
  const screenBuilder = new PartBuilder()
  screenBuilder.box(.12, 3.4, .14, -.7, 0, 0, M.steel); screenBuilder.box(.12, 3.4, .14, .7, 0, 0, M.steel)
  for (let i = 0; i < 19; i++) screenBuilder.box(.045, 3.15, .035, -.62 + i * .069, 0, .06, M.chrome)
  screenBuilder.box(1.55, .14, .16, 0, 1.58, 0, M.orange); screenBuilder.build(screen)
  detail.box(.1, 3.7, .08, -1.85, -1.15, 3.0, M.steel)
  for (let i = 0; i < 13; i++) detail.box(.25, .035, .1, -1.73, -2.85 + i * .28, 3.0, i < 5 ? M.green : i < 9 ? M.yellow : M.red)
  // Three alarm lines across the wet well, plus a high-level amber line around storage.
  for (const [y, material] of [[-2.65, M.green], [-1.1, M.yellow], [.1, M.red]]) {
    const line = box(group, 3.0, .045, .045, -5.2, y, 2.7, material); line.userData.levelMark = true
  }
  const alarmLine = box(group, 12.1, .055, .055, 4.6, .22, 4.45, M.heatGlow); alarmLine.userData.highLevelLine = true
  detail.box(.12, .12, 11.0, 4.6, -3.18, .2, M.grating)
  // Three low-profile flushing gates and their operating arms along the sump floor.
  for (const x of [2.6, 5.8, 9.0]) {
    detail.box(1.1, .09, .58, x, -3.0, -4.05, M.steelBlue)
    detail.box(.08, .48, .08, x, -2.74, -3.82, M.chrome)
    detail.box(.72, .055, .055, x, -2.5, -3.82, M.yellow)
    detail.cyl(.09, .1, x, -3.04, -3.7, M.chrome, 10)
  }
  detail.build(group)

  // Dynamic clear water volumes use shallow boxes whose top follows the supplied levels.
  const waterWellMat = M.water.clone(); waterWellMat.color.setHex(P.effluent); waterWellMat.opacity = .74
  const waterTankMat = M.waterMixed.clone(); waterTankMat.color.setHex(P.effluent); waterTankMat.opacity = .67
  const wetwellWater = box(group, 2.92, 1, 4.0, -5.2, -2.55, 1.45, waterWellMat)
  const storageWater = box(group, 11.85, 1, 10.25, 4.6, -3.28, 0, waterTankMat)
  wetwellWater.userData.waterSurface = true; storageWater.userData.waterSurface = true
  const flowMat = new THREE.MeshBasicMaterial({ color: P.effluentHi, transparent: true, opacity: .75 })
  const flow = box(group, .07, 1.5, .07, -5.0, -.55, 1.31, flowMat)
  const state = { wetwellM: 1.2, wetwellRatio: .35, storagePct: 0, activePumps: 0, stormIntensity: 0 }
  const setWater = (mesh, bottom, depth, maxDepth) => {
    const height = Math.max(.025, maxDepth * clamp(depth, 0, 1))
    mesh.scale.y = height; mesh.position.y = bottom + height / 2
  }
  const applyState = patch => {
    if (!patch || typeof patch !== 'object') return
    const hasWetwellRatio = Object.hasOwn(patch, 'wetwellRatio')
    Object.assign(state, patch)
    const wetRatio = hasWetwellRatio ? clamp(Number(state.wetwellRatio) || 0, 0, 1) : clamp(Number(state.wetwellM) / 4.6, 0, 1)
    const storeRatio = clamp(Number(state.storagePct) / (Number(state.storagePct) > 1 ? 100 : 1), 0, 1)
    state.activePumps = clamp(Math.round(Number(state.activePumps) || 0), 0, pumps.length)
    state.stormIntensity = clamp(Number(state.stormIntensity) || 0, 0, 1)
    setWater(wetwellWater, -3.55, wetRatio, 4.35)
    setWater(storageWater, -3.65, storeRatio, 4.25)
    wetwellWater.userData.baseY = wetwellWater.position.y
    storageWater.userData.baseY = storageWater.position.y
    const alarm = storeRatio >= .8 || wetRatio >= .86
    const waterColor = alarm ? 0xd98643 : P.effluent
    waterWellMat.color.setHex(wetRatio >= .86 ? 0xd98643 : P.effluent)
    waterTankMat.color.setHex(alarm ? waterColor : P.effluent)
    pumps.forEach((pump, i) => {
      pump.userData.running = i < state.activePumps
      const color = i < state.activePumps ? P.run : P.idle
      pumpLamps[i].material.color.setHex(color); pumpLamps[i].material.emissive.setHex(color)
    })
  }
  applyState(state)
  let clock = 0
  group.userData.setState = applyState
  group.userData.animate = (t = 0, dt = .016, stormIntensity = 0) => {
    clock = t
    if (typeof stormIntensity === 'object') applyState(stormIntensity)
    else if (Number.isFinite(Number(stormIntensity))) state.stormIntensity = clamp(Number(stormIntensity), 0, 1)
    pumps.forEach((pump, i) => {
      const running = i < state.activePumps
      pump.rotation.x = running ? Math.sin(t * 13 + i) * .018 : 0
      pumpLamps[i].material.emissiveIntensity = running ? 1.1 + .25 * Math.sin(t * 7 + i) : .45
    })
    const ripple = Math.sin(t * (2 + state.stormIntensity * 5)) * (.018 + state.stormIntensity * .045)
    wetwellWater.position.y = wetwellWater.userData.baseY + ripple * Math.min(1, dt * 8)
    storageWater.position.y = storageWater.userData.baseY + ripple * .45 * Math.min(1, dt * 8)
    flow.visible = state.activePumps > 0
    flow.material.opacity = flow.visible ? .5 + .35 * Math.sin(t * 8) : 0
    flow.scale.y = .8 + state.stormIntensity * .6 + .15 * Math.sin(t * 5)
  }
  group.userData.animate(0, 0, 0)
  group.userData.updateState = patch => { applyState(patch); group.userData.animate(clock, .1, state.stormIntensity) }
  group.userData.tourAnchors = [
    { id: 'pump-hall', label: '地上提升泵房', position: new THREE.Vector3(-5.5, 3.3, 0) },
    { id: 'wetwell', label: '半剖湿井与潜污泵', position: new THREE.Vector3(-5.2, -1.1, 4.8) },
    { id: 'storage', label: '地下调蓄池', position: new THREE.Vector3(4.6, -1.0, 5.0) },
  ]
  group.userData.dispose = () => {
    const geometries = new Set(), materials = new Set()
    group.traverse(object => {
      if (object.geometry) geometries.add(object.geometry)
      for (const material of Array.isArray(object.material) ? object.material : [object.material]) if (material) materials.add(material)
    })
    geometries.forEach(geometry => geometry.dispose()); materials.forEach(material => material.dispose())
  }
  return group
}
