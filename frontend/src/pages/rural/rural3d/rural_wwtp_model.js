import * as THREE from 'three'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { signalTower } from '../../wwtp/twin3d/core/common.js'

export const meta = {
  type: 'rural_wwtp', name: '农村污水一体化五室处理站', refs: [],
  size: { w: 16, d: 10, h: 4.8 },
}

const shellMat = () => new THREE.MeshStandardMaterial({ color: 0x9eb2c5, metalness: 0.55, roughness: 0.42, transparent: true, opacity: 0.4, side: THREE.DoubleSide, depthWrite: false })
const liquidMat = (color, opacity = 0.82) => new THREE.MeshStandardMaterial({ color, roughness: 0.18, metalness: 0.05, transparent: true, opacity, depthWrite: false, side: THREE.DoubleSide })
const box = (w, h, d, material, x, y, z) => { const m = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), material); m.position.set(x, y, z); m.castShadow = true; m.receiveShadow = true; return m }
const cylinder = (r1, r2, h, material, x, y, z, segments = 12) => { const m = new THREE.Mesh(new THREE.CylinderGeometry(r1, r2, h, segments), material); m.position.set(x, y, z); m.castShadow = true; return m }

export function build(opts = {}) {
  const root = new THREE.Group(); root.name = opts.id || meta.type
  root.userData.size = meta.size
  root.userData.labelAnchor = new THREE.Vector3(0, 5.4, 0)
  const steel = M.steel.clone(), concrete = M.concrete.clone(), dark = M.graphite.clone()
  const shell = shellMat(), influent = liquidMat(0x999044), bio = liquidMat(0x627a54), clear = liquidMat(0x55c4d3, 0.74)
  const effluent = new THREE.Mesh(new THREE.BoxGeometry(2.42, 0.08, 3.08), clear); effluent.position.set(5.7, 1.58, 0); effluent.userData.outletWater = true; root.add(effluent)
  const base = new PartBuilder()
  base.box(16, 0.32, 10, 0, -0.16, 0, concrete)
  base.box(0.2, 0.18, 9.6, 0, 0.08, -4.86, M.grating)
  base.build(root)

  // Five baffled process cells, 2.75 m each, contained by a translucent anticorrosion steel shell.
  const tankX = -0.15, tankZ = 0, tankW = 13.7, tankD = 5.5, cellW = tankW / 5, floorY = 0.18, wallH = 2.75
  const structure = new PartBuilder()
  structure.box(tankW, 0.18, tankD, tankX, floorY, tankZ, M.concreteDark)
  for (let i = 0; i <= 5; i++) structure.boxC(0.13, wallH, tankD, tankX - tankW / 2 + i * cellW, floorY + wallH / 2, tankZ, concrete)
  structure.boxC(tankW, wallH, 0.14, tankX, floorY + wallH / 2, -tankD / 2, concrete)
  structure.boxC(tankW, wallH, 0.14, tankX, floorY + wallH / 2, tankD / 2, concrete)
  structure.build(root)
  const shellGroup = new THREE.Group(); shellGroup.name = 'carbon-steel-transparent-shell'; shellGroup.userData.shell = true
  shellGroup.add(box(tankW, wallH, 0.045, shell, tankX, floorY + wallH / 2, -tankD / 2 + 0.08))
  const cutFace = box(tankW, wallH, 0.045, shell, tankX, floorY + wallH / 2, tankD / 2 - 0.08)
  cutFace.material = shell.clone()
  shellGroup.add(cutFace)
  shellGroup.add(box(0.045, wallH, tankD - 0.2, shell, tankX - tankW / 2 + 0.08, floorY + wallH / 2, tankZ))
  shellGroup.add(box(0.045, wallH, tankD - 0.2, shell, tankX + tankW / 2 - 0.08, floorY + wallH / 2, tankZ))
  shellGroup.traverse(o => { if (o.isMesh) o.userData.shell = true })
  root.add(shellGroup)

  const chambers = []
  for (let i = 0; i < 5; i++) {
    const cx = tankX - tankW / 2 + cellW * (i + 0.5), insideW = cellW - 0.18
    const water = new THREE.Mesh(new THREE.BoxGeometry(insideW, 0.08, tankD - 0.36), i === 0 ? influent : i === 4 ? clear : bio)
    water.position.set(cx, 1.52, 0); water.userData.chamber = i + 1; water.userData.noPick = true; root.add(water)
    chambers.push({ water, bio: i === 2, outlet: i === 4 })
  }
  // Chamber 1: coarse screen rack, bar-screen and inlet channel.
  const screenGroup = new THREE.Group(); screenGroup.name = 'manual-bar-screen'; screenGroup.position.set(-5.43, 0.25, 0)
  for (let i = 0; i < 9; i++) { const bar = box(0.045, 1.55, 1.45, steel, i * 0.16 - 0.64, 1.2, 0); bar.rotation.z = -0.18; screenGroup.add(bar) }
  for (const y of [0.52, 1.95]) screenGroup.add(box(1.5, 0.08, 1.58, dark, 0, y, 0))
  root.add(screenGroup)
  const inlet = cylinder(0.16, 0.16, 1.7, M.pipeBrown, -6.8, 1.25, 0, 16); inlet.rotation.z = Math.PI / 2; root.add(inlet)
  // Chamber 2: slow submerged mixer and propeller.
  const mixer = new THREE.Group(); mixer.name = 'anoxic-mixer'; mixer.position.set(-2.7, 1.1, 0); root.add(mixer)
  mixer.add(cylinder(0.23, 0.23, 0.7, M.motorBlue, 0, 0.4, 0, 16))
  const shaft = cylinder(0.055, 0.055, 1.4, M.steel, 0, -0.12, 0, 12); mixer.add(shaft)
  const propeller = new THREE.Group(); propeller.name = 'mixer-impeller'; propeller.position.y = -0.65; mixer.add(propeller)
  for (let i = 0; i < 3; i++) { const blade = box(0.72, 0.08, 0.16, M.steel, 0.29, 0, 0); blade.rotation.y = i * Math.PI * 2 / 3; propeller.add(blade) }
  // Chamber 3: dense elastic media lattice, aeration laterals and rising bubble particles.
  const media = new THREE.Group(); media.name = 'biofilm-carrier-racks'; media.position.set(0, 0, 0); root.add(media)
  const carrier = new THREE.MeshStandardMaterial({ color: 0x83a98d, roughness: 0.4, metalness: 0.14 })
  for (let z = -1.72; z <= 1.72; z += 0.57) for (let x = -0.9; x <= 0.9; x += 0.45) {
    const frame = new THREE.Group(); frame.position.set(x, 1.1, z); media.add(frame)
    for (let a = 0; a < 8; a++) { const bead = new THREE.Mesh(new THREE.IcosahedronGeometry(0.095, 1), carrier); const t = a * Math.PI / 4; bead.position.set(Math.cos(t) * 0.16, Math.sin(t) * 0.16, 0); frame.add(bead) }
    const hub = new THREE.Mesh(new THREE.SphereGeometry(0.07, 8, 6), M.ivory); frame.add(hub)
  }
  const air = new PartBuilder()
  for (let z = -1.65; z <= 1.65; z += 0.82) { air.cyl(0.055, 3.4, -0.2, 0.48, z, M.pipeBlue, 10, 0, 0, Math.PI / 2); for (let x = -1.65; x < 1.5; x += 0.33) air.cyl(0.025, 0.04, x, 0.55, z, M.pipeBlue, 8) }
  air.build(root)
  const bubbles = new THREE.Group(); bubbles.name = 'aeration-bubbles'; root.add(bubbles)
  const bubbleMat = new THREE.MeshBasicMaterial({ color: 0xc5f4ff, transparent: true, opacity: 0.85 })
  const bubbleItems = []
  for (let i = 0; i < 72; i++) { const b = new THREE.Mesh(new THREE.SphereGeometry(0.035 + (i % 4) * 0.009, 8, 6), bubbleMat); b.userData.phase = i * 0.37; b.userData.speed = 0.65 + (i % 7) * 0.1; bubbles.add(b); bubbleItems.push(b) }
  // Chamber 4: shallow inclined lamella plates.
  const lamella = new THREE.Group(); lamella.name = 'inclined-tube-settler'; root.add(lamella)
  for (let i = 0; i < 12; i++) { const plate = box(1.1, 0.035, 0.29, M.frp, 2.35, 1.72 + (i % 2) * 0.11, -1.7 + i * 0.3); plate.rotation.z = -0.48; lamella.add(plate) }
  // Chamber 5: gravel bed, wetland reeds and a clear disinfection outlet.
  const gravel = new THREE.Mesh(new THREE.BoxGeometry(2.25, 0.18, 4.9), new THREE.MeshStandardMaterial({ color: 0x9a9277, roughness: 1 })); gravel.position.set(5.4, 2.08, 0); root.add(gravel)
  const reeds = new THREE.Group(); reeds.name = 'wetland-reeds'; reeds.position.set(5.4, 2.16, 0); root.add(reeds)
  const reedMats = [new THREE.MeshStandardMaterial({ color: 0x477b4d, side: THREE.DoubleSide }), new THREE.MeshStandardMaterial({ color: 0x73a45c, side: THREE.DoubleSide })]
  for (let i = 0; i < 26; i++) { const x = ((i * 17) % 21) / 10 - 1, z = ((i * 11) % 41) / 10 - 2; const stem = new THREE.Mesh(new THREE.CylinderGeometry(0.018, 0.032, 0.85 + (i % 5) * 0.11, 5), reedMats[i % 2]); stem.position.set(x, 0.48, z); stem.rotation.z = ((i % 5) - 2) * 0.06; reeds.add(stem); const tip = cylinder(0.035, 0.025, 0.26, M.cartonDark, 0, 0.58 + (i % 5) * 0.11, 0, 6); tip.position.x = x; tip.position.z = z; reeds.add(tip) }
  // Plant auxiliaries: blower enclosure, solar array, telemetry cabinet and CCTV mast.
  const blower = new THREE.Group(); blower.name = 'roots-blower'; blower.position.set(-0.4, 0.2, -4.0); root.add(blower)
  blower.add(box(2.5, 1.35, 1.45, M.wallPanel, 0, 0.76, 0))
  blower.add(box(2.3, 0.05, 1.5, M.roof, 0, 1.47, 0))
  for (let i = 0; i < 8; i++) blower.add(box(0.08, 0.68, 0.035, dark, -0.78 + i * 0.22, 0.66, 0.74))
  const fan = new THREE.Group(); fan.name = 'blower-fan'; fan.position.set(0.82, 0.67, 0.77); blower.add(fan)
  fan.add(cylinder(0.22, 0.22, 0.12, M.graphite, 0, 0, 0, 16))
  for (let i = 0; i < 5; i++) { const blade = box(0.35, 0.045, 0.08, M.cyan, 0.19, 0, 0); blade.rotation.z = i * Math.PI * 2 / 5; fan.add(blade) }
  const blowerMotor = new THREE.Group(); blowerMotor.position.set(-0.42, 0.54, -0.2); blower.add(blowerMotor)
  blowerMotor.add(cylinder(0.27, 0.31, 0.62, M.motorBlue, 0, 0, 0, 16)); blowerMotor.add(box(0.78, 0.08, 0.5, M.darkGray, 0, -0.32, 0))
  const solar = new THREE.Group(); solar.name = 'solar-array'; solar.position.set(4.2, 0.2, -3.8); root.add(solar)
  const solarFrame = new PartBuilder(); solarFrame.boxC(3.0, 0.08, 1.6, 0, 1.48, 0, M.steel, -0.22); solarFrame.boxC(0.08, 1.55, 0.08, -1.2, 0.82, -0.55, M.steel); solarFrame.boxC(0.08, 1.55, 0.08, 1.2, 0.82, -0.55, M.steel); solarFrame.build(solar)
  const pvMat = new THREE.MeshStandardMaterial({ color: 0x234e75, metalness: 0.45, roughness: 0.28, emissive: 0x0e2539 })
  const pv = box(2.9, 0.06, 1.5, pvMat, 0, 1.55, 0); pv.rotation.x = -0.22; solar.add(pv)
  for (let i = 1; i < 6; i++) { const line = box(0.018, 0.07, 1.48, M.silver || M.steel, -1.45 + i * 0.48, 1.56, 0); line.rotation.x = -0.22; solar.add(line) }
  const plc = new THREE.Group(); plc.name = 'plc-4g-cabinet'; plc.position.set(7.0, 0.18, -3.65); root.add(plc)
  plc.add(box(0.95, 1.7, 0.48, M.wallPanel, 0, 0.9, 0)); plc.add(box(0.72, 0.46, 0.035, M.graphite, 0, 1.42, 0.26))
  const screenCanvas = document.createElement('canvas'); screenCanvas.width = 512; screenCanvas.height = 256
  const ctx = screenCanvas.getContext('2d'); ctx.fillStyle = '#071b2c'; ctx.fillRect(0, 0, 512, 256); ctx.fillStyle = '#54d5e8'; ctx.font = 'bold 28px sans-serif'; ctx.fillText(opts.code || 'RURAL-STATION', 20, 52); ctx.fillStyle = '#d8f5ff'; ctx.font = '24px sans-serif'; ctx.fillText('日电  --.- kWh', 20, 112); ctx.fillText('负荷  --.- %', 20, 164); ctx.fillStyle = '#48d59c'; ctx.fillText('4G 在线', 20, 218)
  const screenTexture = new THREE.CanvasTexture(screenCanvas); screenTexture.colorSpace = THREE.SRGBColorSpace
  const display = new THREE.Mesh(new THREE.PlaneGeometry(0.67, 0.34), new THREE.MeshBasicMaterial({ map: screenTexture })); display.position.set(0, 1.42, 0.282); plc.add(display)
  const mast = new THREE.Group(); mast.name = 'cctv-mast'; mast.position.set(-7.15, 0.2, 3.7); root.add(mast)
  mast.add(cylinder(0.045, 0.07, 3.9, M.steel, 0, 1.95, 0)); mast.add(box(0.6, 0.08, 0.08, M.steel, 0.25, 3.78, 0)); mast.add(box(0.28, 0.16, 0.12, M.graphite, 0.5, 3.7, 0)); mast.add(cylinder(0.045, 0.045, 0.12, M.lens || M.glass, 0.65, 3.7, 0, 12))
  const lamps = signalTower(root, 7.1, 0.2, 3.7, 0.65)
  // Ecological fence, access gate and planted verge.
  const fence = new PartBuilder(); fence.box(15.1, 0.16, 0.12, 0, 0.08, 4.55, M.grass); fence.box(15.1, 0.16, 0.12, 0, 0.08, -4.55, M.grass); fence.box(0.12, 0.16, 8.9, -7.48, 0.08, 0, M.grass); fence.box(0.12, 0.16, 8.9, 7.48, 0.08, 0, M.grass)
  for (let x = -7.35; x < 7.4; x += 0.72) { fence.boxC(0.045, 1.05, 0.045, x, 0.68, -4.55, M.green); fence.boxC(0.045, 1.05, 0.045, x, 0.68, 4.55, M.green) }
  for (let z = -4.4; z < 4.5; z += 0.72) { fence.boxC(0.045, 1.05, 0.045, -7.48, 0.68, z, M.green); fence.boxC(0.045, 1.05, 0.045, 7.48, 0.68, z, M.green) }
  fence.boxC(15.1, 0.045, 0.045, 0, 1.0, -4.55, M.green); fence.boxC(15.1, 0.045, 0.045, 0, 1.0, 4.55, M.green); fence.build(root)
  const plants = new THREE.Group(); plants.name = 'ecological-landscape'; root.add(plants)
  for (let i = 0; i < 22; i++) { const x = -7 + (i % 11) * 1.35, z = i < 11 ? -4.25 : 4.25; plants.add(cylinder(0.25, 0.3, 0.28, M.grass, x, 0.14, z, 8)); for (let j = 0; j < 3; j++) { const leaf = box(0.09, 0.7 + j * 0.07, 0.16, reedMats[j % 2], x + (j - 1) * 0.13, 0.55, z); leaf.rotation.z = (j - 1) * 0.22; plants.add(leaf) } }
  root.userData.chambers = chambers; root.userData.bubbles = bubbleItems; root.userData.blower = blower; root.userData.fan = fan; root.userData.propeller = propeller; root.userData.lamps = lamps; root.userData.display = { ctx, canvas: screenCanvas, texture: screenTexture }
  let shellOpacity = 0.4, cutProgress = 0
  root.userData.setShellOpacity = value => { shellOpacity = THREE.MathUtils.clamp(Number(value), 0.08, 0.9); shell.opacity = shellOpacity; shell.needsUpdate = true; cutFace.material.opacity = THREE.MathUtils.lerp(shellOpacity, 0.04, cutProgress) }
  root.userData.setCutProgress = value => { cutProgress = THREE.MathUtils.clamp(Number(value), 0, 1); cutFace.material.opacity = THREE.MathUtils.lerp(shellOpacity, 0.04, cutProgress); cutFace.material.needsUpdate = true }
  root.userData.updateState = state => updateState(root, state)
  root.userData.animate = (t, dt) => animate(root, t, dt)
  updateState(root, opts)
  return root
}

export function updateState(root, state = {}) {
  const stopped = !!state.powerAnom || ['fault', 'offline'].includes(state.status)
  const running = state.status === 'running' && !state.powerAnom
  root.userData.running = running; root.userData.warning = stopped
  if (root.userData.bubbles) root.userData.bubbles.forEach(b => { b.visible = running })
  if (root.userData.lamps) {
    const on = stopped
    for (const [key, mesh] of Object.entries(root.userData.lamps)) { const active = on ? (key === (state.status === 'offline' ? 'yellow' : 'red')) : running && key === 'green'; mesh.material.dispose(); mesh.material = active ? new THREE.MeshStandardMaterial({ color: mesh.userData.lampColor, emissive: mesh.userData.lampColor, emissiveIntensity: 1.8 }) : M.lampOff.clone(); mesh.visible = !on || Math.floor((root.userData.elapsed || 0) * 3) % 2 === 0 }
  }
  const out = root.userData.chambers?.[4]?.water
  if (out) { const c = state.compliant === false ? 0xb76534 : 0x55c4d3; out.material.color.setHex(c); out.material.needsUpdate = true }
  const display = root.userData.display
  if (display) { const { ctx, canvas, texture } = display; ctx.fillStyle = '#071b2c'; ctx.fillRect(0, 0, canvas.width, canvas.height); ctx.fillStyle = '#54d5e8'; ctx.font = 'bold 27px sans-serif'; ctx.fillText(state.code || 'RURAL-STATION', 20, 48); ctx.fillStyle = '#d8f5ff'; ctx.font = '23px sans-serif'; ctx.fillText(`日电 ${(Number(state.dailyKwh) || 0).toFixed(1)} kWh`, 20, 106); ctx.fillText(`负荷 ${(Number(state.loadRate) || 0).toFixed(1)} %`, 20, 156); ctx.fillStyle = state.compliant === false ? '#ff9b64' : '#48d59c'; ctx.fillText(state.compliant === false ? '出水超标' : '4G 在线', 20, 210); texture.needsUpdate = true }
}

function animate(root, t, dt = 0) {
  root.userData.elapsed = t
  const running = root.userData.running
  if (root.userData.propeller && running) root.userData.propeller.rotation.y += Math.min(dt || 0.016, 0.05) * 0.75
  if (root.userData.fan && running) { root.userData.fan.rotation.z += Math.min(dt || 0.016, 0.05) * 5; root.userData.blower.position.y = 0.2 + Math.sin(t * 23) * 0.012 }
  else if (root.userData.blower) root.userData.blower.position.y = 0.2
  if (root.userData.bubbles && running) root.userData.bubbles.forEach((b, i) => { const p = (t * b.userData.speed + b.userData.phase) % 2.4; b.position.set(-0.9 + (i % 9) * 0.21 + Math.sin(t * 1.8 + i) * 0.08, 0.62 + p, -1.6 + (i % 8) * 0.44) })
}
