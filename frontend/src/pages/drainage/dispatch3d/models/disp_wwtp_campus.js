import * as THREE from 'three'
import { P } from '../../../wwtp/twin3d/core/palette.js'
import { M as STANDARD_M, lampMat } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../../wwtp/twin3d/core/builder.js'
import { sceneMaterials, sceneLamp } from '../../pump3d/lowGpu.js'

const box = (g, w, h, d, x, y, z, mat) => {
  const mesh = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), mat)
  mesh.position.set(x, y, z); g.add(mesh); return mesh
}
const cylinder = (g, r, h, x, y, z, mat, segments = 24) => {
  const mesh = new THREE.Mesh(new THREE.CylinderGeometry(r, r, h, segments), mat)
  mesh.position.set(x, y, z); g.add(mesh); return mesh
}
const statusFor = load => load == null ? 0x91a4b9 : load < 75 ? P.run : load < 90 ? P.idle : load < 100 ? P.orange : P.fault

export function buildWwtpCampus(opts = {}) {
  const M = sceneMaterials(STANDARD_M, opts.lowGpu)
  const group = new THREE.Group(), staticParts = new PartBuilder()
  group.name = 'disp_wwtp_campus'
  group.userData.size = { w: 26, d: 14, h: 7 }
  const dynamicMaterials = new Set()
  if (opts.lowGpu) Object.values(M).forEach(material => { if (material?.isMaterial) dynamicMaterials.add(material) })
  const own = material => { dynamicMaterials.add(material); return material }
  const mat = (source, changes = {}) => own(Object.assign(source.clone(), changes))

  staticParts.box(26, .22, 14, 0, -.11, 0, M.concreteLight)
  staticParts.box(22, .035, 1.25, 0, .018, 5.95, M.asphalt)
  staticParts.box(4.5, .035, 14, -10.4, .02, 0, M.asphalt)
  staticParts.box(1.3, .06, 14, 12.25, .03, 0, M.grass)
  staticParts.box(1.2, .06, 14, -12.4, .03, 0, M.grass)
  staticParts.box(22, .06, .65, 0, .03, -6.55, M.grass)
  // Perimeter wall, service road markings and a simple sliding entrance gate.
  for (const z of [-6.72, 6.72]) {
    staticParts.box(25.4, .62, .16, 0, .34, z, M.concrete)
    for (let x = -12.35; x <= 12.35; x += 1.35) staticParts.box(.055, .82, .055, x, .45, z, M.steel)
    staticParts.box(25.4, .055, .055, 0, .83, z, M.steel)
  }
  staticParts.box(.16, .62, 13.3, -12.72, .34, 0, M.concrete)
  staticParts.box(.16, .62, 13.3, 12.72, .34, 0, M.concrete)
  for (let x = -8.4; x <= 8.4; x += 3.2) staticParts.box(1.45, .025, .07, x, .045, 5.95, M.white)
  staticParts.box(3.1, .1, .13, -10.1, .1, -5.8, M.yellow)
  staticParts.box(4.4, .42, 3.4, -8.45, .21, -.25, M.concreteDark)
  staticParts.box(8.8, .42, 5.2, -.35, .21, -.45, M.concreteDark)
  for (const z of [-3, 2.1]) staticParts.box(8.8, .5, .22, -.35, .25, z, M.concrete)
  staticParts.box(.2, .75, 4.9, -1.85, .7, -.45, M.concreteLight)
  staticParts.box(.2, .75, 4.9, .8, .7, -.45, M.concreteLight)
  staticParts.box(2.9, .38, 3.25, -8.45, .3, 2.95, M.concrete)
  for (const x of [-9.15, -7.75]) staticParts.box(.12, 1.65, .12, x, 1.25, -2.0, M.steel)
  for (const z of [-2.8, -1.15]) staticParts.box(2.9, .12, .12, -8.45, 2.05, z, M.steel)
  staticParts.box(2.9, .1, .12, -8.45, 2.25, -1.98, M.steel)
  for (let i = 0; i < 10; i++) staticParts.boxC(.045, 1.45, .045, -9.2 + i * .16, .95, -1.95, M.chrome, 0, 0, -.43)
  for (const z of [2.25, 3.55]) {
    staticParts.box(2.0, .24, 1.15, -8.4, .52, z, M.concreteLight)
    staticParts.box(1.7, .04, .88, -8.4, .68, z, M.waterMixed)
    staticParts.box(.08, .42, .08, -9.35, .92, z, M.steel)
    staticParts.box(.08, .42, .08, -7.45, .92, z, M.steel)
  }
  const anaerobic = mat(M.sludge), anoxic = mat(M.waterMixed), aerobic = mat(M.waterClear)
  const bioSurface = []
  for (const [x, width, waterMat, zone] of [[-3.05, 2.45, anaerobic, 'anaerobic'], [-.35, 2.45, anoxic, 'anoxic'], [2.35, 2.55, aerobic, 'aerobic']]) {
    const surface = box(group, width, .11, 4.35, x, .72, -.45, waterMat)
    surface.userData.bioZone = zone; bioSurface.push(surface)
    staticParts.box(.09, 1.1, 4.85, x - width / 2, .67, -.45, M.concrete)
    staticParts.box(.09, 1.1, 4.85, x + width / 2, .67, -.45, M.concrete)
  }
  staticParts.box(8.2, .13, .52, -.35, 1.55, -3.42, M.grating)
  // Aeration laterals and diffuser heads sit just below the moving process surface.
  for (const z of [-1.65, -.75, .15, 1.05]) {
    staticParts.box(2.08, .055, .055, 2.35, .63, z, M.pipeBlue)
    for (let x = 1.55; x <= 3.15; x += .4) staticParts.cyl(.07, .055, x, .66, z, M.chrome, 8)
  }
  // Yellow access rails continue around the long sides of the biological basins.
  for (const x of [-4.45, -.35, 3.75]) for (const z of [-2.72, 1.82]) {
    staticParts.box(.055, .72, .055, x, 1.48, z, M.railing)
  }
  for (const z of [-2.72, 1.82]) {
    staticParts.box(8.2, .055, .055, -.35, 1.82, z, M.railing)
    staticParts.box(8.2, .055, .055, -.35, 1.48, z, M.railing)
  }
  for (const x of [-4.35, -.35, 3.65]) for (const z of [-3.68, -3.16]) {
    staticParts.box(.055, .7, .055, x, 1.88, z, M.railing)
    staticParts.box(4, .055, .055, -.35, 2.17, z, M.railing)
  }
  const bubbleBands = []
  for (const z of [-1.75, -.9, -.05, .8]) bubbleBands.push(box(group, 2.15, .035, .09, 2.38, .81, z, mat(M.foam)))

  const clarifiers = []
  for (const z of [-3.55, 3.15]) {
    const basinWall = new THREE.Mesh(new THREE.CylinderGeometry(2.08, 2.08, .82, opts.lowGpu ? 20 : 32, 1, true), M.concreteLight)
    basinWall.position.set(6.1, .96, z); group.add(basinWall)
    cylinder(group, 1.92, .045, 6.1, .94, z, mat(M.waterClear), 32)
    const rim = new THREE.Mesh(new THREE.TorusGeometry(1.85, .075, 6, opts.lowGpu ? 24 : 40), M.concreteLight)
    rim.rotation.x = Math.PI / 2; rim.position.set(6.1, 1.03, z); group.add(rim)
    for (let i = 0; i < 16; i++) {
      const a = i * Math.PI * 2 / 16
      staticParts.box(.16, .12, .12, 6.1 + Math.cos(a) * 1.78, 1.1, z + Math.sin(a) * 1.78, M.white)
    }
    staticParts.cyl(.35, .5, 6.1, 1.25, z, M.steel, 16)
    // Inner scum baffle and tooth-like overflow notches.
    const baffle = new THREE.Mesh(new THREE.TorusGeometry(1.53, .035, 5, opts.lowGpu ? 20 : 32), M.steel)
    baffle.rotation.x = Math.PI / 2; baffle.position.set(6.1, 1.06, z); group.add(baffle)
    for (let i = 0; i < 24; i++) {
      const a = i * Math.PI * 2 / 24
      staticParts.box(.08, .11, .12, 6.1 + Math.cos(a) * 1.73, 1.14, z + Math.sin(a) * 1.73, M.white)
    }
    const bridge = new THREE.Group(); bridge.position.set(6.1, 1.32, z); group.add(bridge)
    const bp = new PartBuilder()
    bp.box(3.72, .12, .13, 0, 0, 0, M.steel)
    bp.boxC(3.55, .07, .07, 0, .32, -.06, M.steel)
    bp.boxC(3.55, .07, .07, 0, .32, .06, M.steel)
    for (const x of [-1.45, -.72, 0, .72, 1.45]) {
      bp.boxC(.06, .5, .06, x, .22, -.06, M.steel, 0, 0, .42)
      bp.boxC(.06, .5, .06, x, .22, .06, M.steel, 0, 0, -.42)
    }
    bp.box(1.35, .07, .1, 0, .18, 0, M.chrome)
    bp.box(.22, .22, .22, -1.72, .02, 0, M.chrome); bp.box(.22, .22, .22, 1.72, .02, 0, M.chrome)
    for (const x of [-1.72, 1.72]) { bp.box(.06, .62, .06, x, .34, 0, M.railing); bp.box(.06, .62, .06, x, .34, .24, M.railing) }
    bp.box(3.35, .045, .045, 0, .61, 0, M.railing)
    bp.build(bridge, { shadow: !opts.lowGpu }).forEach(mesh => dynamicMaterials.add(mesh.material))
    clarifiers.push({ bridge })
  }
  for (const x of [9.55, 11.05]) {
    staticParts.box(.08, 1.8, .08, x - .58, .9, 3.25, M.steel)
    staticParts.box(.08, 1.8, .08, x + .58, .9, 3.25, M.steel)
    staticParts.box(1.3, .08, .08, x, .3, 3.25, M.steel)
    staticParts.cyl(.48, 1.52, x, 1.45, 3.25, M.blue, opts.lowGpu ? 12 : 20)
    staticParts.cyl(.49, .1, x, 2.26, 3.25, M.blueLight, 20)
    staticParts.cyl(.13, .22, x, 2.42, 3.25, M.steel, 12)
  }
  staticParts.box(3.25, 2.05, 2.15, 10.1, 1.04, -.05, M.wallPanel)
  staticParts.box(3.4, .16, 2.3, 10.1, 2.14, -.05, M.roof)
  // Blower-house acoustic louvers, exhaust cowls and a compact rooftop PV array.
  for (let i = 0; i < 8; i++) staticParts.box(2.45, .045, .045, 10.1, .52 + i * .17, -1.16, M.steel)
  for (const x of [9.45, 10.75]) {
    staticParts.cyl(.16, .24, x, 2.34, -.72, M.pipeGray, 12)
    staticParts.cyl(.25, .055, x, 2.48, -.72, M.chrome, 12)
  }
  for (let row = 0; row < 2; row++) for (let col = 0; col < 3; col++) {
    staticParts.box(.62, .045, .58, 9.3 + col * .72, 2.25, -1.02 + row * .7, M.navy)
    staticParts.box(.52, .018, .035, 9.3 + col * .72, 2.28, -1.02 + row * .7, M.cyan)
  }
  for (let i = 0; i < 7; i++) staticParts.box(.62, .055, .055, 9.15 + (i % 4) * .58, .7 + Math.floor(i / 4) * .2, -1.145, M.steel)
  for (const x of [9.3, 10.2, 11.1]) {
    staticParts.cyl(.25, .42, x, .48, -.05, M.motorBlue, 16)
    staticParts.cyl(.3, .12, x, .75, -.05, M.chrome, 16)
  }
  staticParts.box(.16, .55, .16, 11.45, 2.5, -.55, M.pipeGray)
  staticParts.box(3.25, 2.35, 2.25, 10.05, 1.18, -3.15, M.concreteLight)
  for (let x = 8.95; x <= 11.2; x += .56) {
    staticParts.box(.42, .82, .045, x, 1.52, -4.29, M.glassTint)
    staticParts.box(.045, .9, .06, x + .23, 1.52, -4.25, M.steel)
  }
  staticParts.box(3.4, .16, 2.45, 10.05, 2.43, -3.15, M.roof)
  for (let row = 0; row < 2; row++) for (let col = 0; col < 4; col++) {
    staticParts.box(.62, .045, .65, 9.1 + col * .68, 2.56, -3.68 + row * .72, M.navy)
    staticParts.box(.52, .018, .035, 9.1 + col * .68, 2.59, -3.68 + row * .72, M.cyan)
  }
  for (const x of [-11.7, -5.8, 4.1, 7.9]) {
    staticParts.cyl(.12, .7, x, .48, -5.8, M.copper, 6)
    staticParts.add(new THREE.IcosahedronGeometry(.55, 0), M.grass, x, 1.22, -5.8)
  }
  staticParts.build(group, { shadow: !opts.lowGpu }).forEach(mesh => dynamicMaterials.add(mesh.material))

  const inletFlow = box(group, 2.4, .045, .12, -6.7, .78, -.45, mat(M.waterClear))
  const lampMaterial = opts.lowGpu ? sceneLamp(statusFor(null), true) : lampMat(statusFor(null))
  dynamicMaterials.add(lampMaterial)
  const signalLamp = cylinder(group, .16, .22, 12.15, .34, -5.25, lampMaterial, 12)
  const bypass = box(group, .16, .24, .5, -5.9, .9, 1.9, M.orange); bypass.visible = false
  const warning = box(group, .8, .12, .08, -5.9, 1.2, 1.9, M.red); warning.visible = false

  let loadValue = null, stormValue = 0
  group.userData.setLoad = (loadPct, stormIntensity = 0) => {
    loadValue = loadPct == null || !Number.isFinite(Number(loadPct)) ? null : THREE.MathUtils.clamp(Number(loadPct), 0, 120)
    stormValue = THREE.MathUtils.clamp(Number(stormIntensity) || 0, 0, 1)
    const color = statusFor(loadValue)
    signalLamp.material.color.setHex(color); signalLamp.material.emissive?.setHex(color)
    const overloaded = loadValue != null && loadValue >= 100
    bypass.visible = overloaded || stormValue >= .8
    warning.visible = overloaded || stormValue >= .8
    bioSurface.forEach((surface, i) => { surface.userData.waveStrength = loadValue == null ? 0 : THREE.MathUtils.clamp(loadValue / 100 + stormValue * .55, .1, 1.6); surface.userData.phase = i * 1.7 })
    inletFlow.userData.flowSpeed = loadValue == null ? .08 : .18 + loadValue / 120 * .6 + stormValue * .5
  }
  group.userData.animate = (t = 0, dt = .016, stormIntensity = stormValue) => {
    const storm = THREE.MathUtils.clamp(Number(stormIntensity) || 0, 0, 1)
    clarifiers.forEach(({ bridge }, i) => { bridge.rotation.y = (t * .055 + i * Math.PI) % (Math.PI * 2) })
    const load = loadValue == null ? .18 : loadValue / 100
    bioSurface.forEach(surface => { const wave = Math.sin(t * (1.2 + storm) + surface.userData.phase) * (.015 + storm * .035 + load * .012); surface.position.y = .72 + wave })
    bubbleBands.forEach((band, i) => { band.material.opacity = .45 + .35 * (.5 + .5 * Math.sin(t * 3.4 + i * 1.4)) * Math.min(1, load + storm); band.position.y = .81 + .025 * Math.sin(t * 3.4 + i) })
    inletFlow.position.x = -6.7 + .34 * Math.sin(t * (.6 + storm * 2))
    inletFlow.material.opacity = .55 + .25 * Math.sin(t * 2.2)
  }
  group.userData.tourAnchors = {
    screen: new THREE.Vector3(-8.4, 1.8, -1.8), bio: new THREE.Vector3(-.35, 1.5, -.45),
    clarifier: new THREE.Vector3(6.1, 1.5, -.2), dosing: new THREE.Vector3(10.2, 2.5, 2.8),
  }
  group.userData.dispose = () => {
    for (const material of dynamicMaterials) material.dispose()
    dynamicMaterials.clear()
    group.traverse(object => { object.geometry?.dispose() })
  }
  group.userData.setLoad(null, 0)
  return group
}
