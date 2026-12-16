// 米制模型：底面 y=0，快速混合→三级絮凝沿 +X，操作面 +Z。
import * as THREE from 'three'
import { P, C } from '../../../wwtp/twin3d/core/palette.js'
import { M, lampMat, statusColor } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../../../wwtp/twin3d/core/builder.js'
import { signalTower, applyLamps, statusRing, setRingStatus, vents, handle } from '../../../wwtp/twin3d/core/common.js'

export const meta = {
  type: 'coag_floc', name: '混合絮凝池', size: { w: 28, d: 14, h: 6 },
  refs: ['本地建模参考：wwtp/twin3d/models/aao_tank.js、high_eff_sed.js', '构造示意：快速机械混合、三级渐减速折板絮凝、PAC计量支管、在线浊度监测'],
}

function pipe(pb, a, b, r, mat) {
  const va = new THREE.Vector3(...a), vb = new THREE.Vector3(...b), v = vb.clone().sub(va)
  const length = v.length(); if (length < 0.001) return
  const e = new THREE.Euler().setFromQuaternion(new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 1, 0), v.normalize())), mid = va.add(vb).multiplyScalar(0.5)
  pb.add(new THREE.CylinderGeometry(r, r, length, 10), mat, mid.x, mid.y, mid.z, e.x, e.y, e.z)
}
function rail(pb, x0, z0, x1, z1, y) {
  for (const dy of [0.5, 1]) pipe(pb, [x0, y + dy, z0], [x1, y + dy, z1], 0.025, M.yellow)
  const n = Math.ceil(Math.hypot(x1 - x0, z1 - z0) / 1.5)
  for (let i = 0; i <= n; i++) pb.box(0.045, 1, 0.045, x0 + (x1 - x0) * i / n, y, z0 + (z1 - z0) * i / n, M.yellow)
}
function bridge(pb, x) {
  for (const dx of [-0.42, 0.42]) { pb.box(0.09, 0.18, 12.1, x + dx, 4.55, 0, M.steel); rail(pb, x + dx, -5.55, x + dx, 5.55, 4.78) }
  for (let z = -5.9; z <= 5.9; z += 0.15) pb.box(0.9, 0.04, 0.035, x, 4.74, z, M.grating)
}
function waterTexture() {
  const c = document.createElement('canvas'); c.width = c.height = 256; const g = c.getContext('2d')
  g.fillStyle = C.white; g.fillRect(0, 0, 256, 256); g.globalAlpha = 0.18; g.strokeStyle = C.clarified
  for (let i = 0; i < 95; i++) { const x = i * 67 % 256, y = i * 29 % 256; g.beginPath(); g.moveTo(x, y); g.quadraticCurveTo(x + 8, y - 3, x + 17, y); g.stroke() }
  g.fillStyle = C.influentDeep; g.globalAlpha = 0.32
  for (let i = 0; i < 200; i++) { g.beginPath(); g.ellipse(i * 73 % 256, i * 97 % 256, 0.9 + i % 3 * 0.5, 0.8, i, 0, Math.PI * 2); g.fill() }
  const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; t.wrapS = t.wrapT = THREE.RepeatWrapping; return t
}

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder(), equip = [], mixers = [], waters = []
  const lowGpu = Boolean(opts.lowGpu || opts.engine?.lowGpu || opts.lowEnd), detail = !lowGpu
  if (detail) group.userData.detailTier = 'industrial'
  const H = 4.65, WL = 4.08, bounds = [-13.15, -7.4, -0.8, 5.8, 13.15]
  const plate = M.steel.clone(); plate.color.setHex(P.steelBlue)
  const chem = M.pipeGray.clone(); chem.color.setHex(P.lineChem)
  const pamChem = M.pipeBlue.clone(); pamChem.color.setHex(P.blue)
  pb.box(28, 0.35, 14, 0, 0, 0, M.concreteDark)
  pb.box(27.1, 0.2, 12.8, 0, 0.35, 0, M.concrete)
  for (const z of [-6.3, 6.3]) { pb.box(27.1, 4.1, 0.36, 0, 0.55, z, M.concrete); pb.box(27.3, 0.12, 0.5, 0, H, z, M.concreteLight) }
  for (const x of [-13.35, 13.35]) { pb.box(0.4, 4.1, 12.5, x, 0.55, 0, M.concrete); pb.box(0.5, 0.12, 12.6, x, H, 0, M.concreteLight) }
  // 隔墙端部交替留过水口，三级廊道串联而不形成封闭死格。
  for (let i = 1; i < 4; i++) {
    const z = i % 2 ? -0.9 : 0.9
    pb.box(0.28, 4.1, 10.5, bounds[i], 0.55, z, M.concrete)
    pb.box(0.4, 0.12, 12.4, bounds[i], H, 0, M.concreteLight)
    for (let k = 0; k < 14; k++) pb.box(0.06, 2.6, 0.05, bounds[i], 1.1, (i % 2 ? 4.45 : -6.0) + k * 0.11, M.steel)
  }
  // Full-length zig-zag plate packs sit in stainless compression frames.
  for (let cell = 1; cell < 4; cell++) {
    const xc = (bounds[cell] + bounds[cell + 1]) / 2
    for (const side of [-1, 1]) {
      const x = xc + side * 2.15
      const profile = new THREE.Shape(); profile.moveTo(-0.35, 1.28)
      for (let fold = 0; fold <= 8; fold++) profile.lineTo(fold % 2 ? 0.35 : -0.35, 1.28 + fold * 0.34)
      profile.lineTo(-0.35, 4.0); profile.closePath()
      const panelGeo = new THREE.ExtrudeGeometry(profile, { depth: 10.45, bevelEnabled: false, steps: 1 })
      panelGeo.translate(x, 0, -5.225)
      pb.add(panelGeo, plate, 0, 0, 0)
      // Top and bottom clamp channels with end posts.
      for (const y of [1.2, 4.08]) pb.boxC(0.16, 0.12, 10.7, x, y, 0, M.chrome)
      for (const z of [-5.35, 5.35]) pb.boxC(0.15, 3.05, 0.15, x, 2.65, z, M.chrome)
    }
  }
  // 明确可通行的 +Z 格栅走道、-Z 连廊以及四座搅拌桥。
  for (const z of [-6.2, 6.2]) {
    for (const dz of [-0.42, 0.42]) pb.box(26.5, 0.16, 0.08, 0, H, z + dz, M.steel)
    for (let x = -13.1; x < 13.2; x += detail ? 0.17 : 0.42) pb.box(0.035, 0.04, 0.9, x, H + 0.16, z, M.grating)
    rail(pb, -13.1, z + Math.sign(z) * 0.45, 13.1, z + Math.sign(z) * 0.45, H + 0.2)
  }
  const centers = bounds.slice(0, -1).map((x, i) => (x + bounds[i + 1]) / 2)
  centers.forEach(x => bridge(pb, x))
  // A steep galvanized access stair climbs from the plant apron to the service walk.
  for (let step = 0; step < 12; step++) {
    const x = -12.2 + step * 0.34, y = 0.42 + step * 0.34
    pb.boxC(0.38, 0.08, 1.15, x, y, 6.05, M.grating)
    pipe(pb, [x - 0.14, y + 0.08, 5.48], [x + 0.2, y + 0.42, 5.48], 0.035, M.steel)
    pipe(pb, [x - 0.14, y + 0.08, 6.62], [x + 0.2, y + 0.42, 6.62], 0.035, M.steel)
  }
  for (const z of [5.46, 6.64]) {
    pipe(pb, [-12.3, 1.48, z], [-8.55, 5.18, z], 0.035, M.yellow)
    for (let step = 0; step < 12; step += 3) {
      const x = -12.2 + step * 0.34, y = 0.42 + step * 0.34
      pipe(pb, [x, y + 0.08, z], [x, y + 1.0, z], 0.03, M.yellow)
    }
  }
  // 搅拌机机架、电机散热片为静态；传动轴与两层桨叶独立旋转。
  centers.forEach((x, i) => {
    const unit = new THREE.Group(); unit.position.x = x; unit.name = (i ? i + '#变频框式絮凝搅拌机' : '变频桨叶快速混合搅拌机') + '（摆线针轮减速机）'
    const mp = new PartBuilder()
    mp.box(1.05, 0.1, 0.9, 0, 4.78, 0, M.darkGray)
    mp.add(roundedBoxGeo(0.52, 0.28, 0.5, 0.05), M.darkGray, 0, 5.03, 0)
    mp.add(roundedBoxGeo(0.38, 0.34, 0.38, 0.04), M.steel, 0, 4.76, 0)
    mp.cyl(0.23, 0.47, 0, 5.38, 0, M.motorBlue, 20)
    mp.cyl(0.26, 0.08, 0, 5.68, 0, M.darkGray, 20)
    for (let k = 0; k < (detail ? 12 : 6); k++) { const a = k * Math.PI / (detail ? 6 : 3); mp.boxC(0.025, 0.36, 0.035, Math.cos(a) * 0.23, 5.38, Math.sin(a) * 0.23, M.motorBlue, 0, -a, 0) }
    mp.build(unit)
    const rotor = new THREE.Group(), rp = new PartBuilder()
    rp.cyl(i ? 0.065 : 0.05, 3.9, 0, 3.0, 0, M.steel, 12)
    rp.cyl(0.13, 0.13, 0, 4.95, 0, M.steel, 12)
    for (const y of [1.35, 2.8]) {
      rp.cyl(0.14, 0.2, 0, y, 0, M.steel, 12)
      for (let k = 0; k < 4; k++) {
        const a = k * Math.PI / 2
        if (i) {
          rp.boxC(1.55, 0.08, 0.08, Math.cos(a) * 0.77, y, Math.sin(a) * 0.77, M.steel, 0, -a)
          rp.boxC(0.65, 0.52, 0.055, Math.cos(a) * 1.15, y + 0.05, Math.sin(a) * 1.15, M.steel, 0, -a)
        } else rp.boxC(0.75, 0.045, 0.22, Math.cos(a) * 0.4, y, Math.sin(a) * 0.4, M.steel, 0.35, -a)
      }
    }
    rp.build(rotor); unit.add(rotor); group.add(unit)
    mixers.push({ rotor, speed: [7.5, 0.65, 0.4, 0.23][i], key: i ? 'floc-mixer-' + i : 'rapid-mixer', status: 'run' })
    equip.push({ key: mixers.at(-1).key, category: '搅拌器', name: unit.name, object: unit })
  })
  // PAC 计量撬及立管、仪表、支管通向快速混合井，避免穿过旋转轴。
  const dose = new THREE.Group(); dose.name = 'PAC加药计量支管'; const dp = new PartBuilder()
  dp.box(1.2, 0.12, 0.65, -11.8, 4.87, 5.3, M.steel)
  for (let i = 0; i < 2; i++) {
    const x = -12.1 + i * 0.6
    dp.add(roundedBoxGeo(0.35, 0.28, 0.25, 0.04), M.motorBlue, x, 5.2, 5.3)
    pipe(dp, [x, 5.3, 5.3], [x, 5.7, 5.3], 0.025, chem)
    dp.add(new THREE.TorusGeometry(0.07, 0.015, 6, 14), M.chrome, x, 5.53, 5.3, Math.PI / 2)
  }
  pipe(dp, [-12.1, 5.7, 5.3], [-9.0, 5.7, 5.3], 0.035, chem)
  // PAC/PAM 支路电磁流量计与带显示表头的测量短管。
  dp.cyl(0.105, 0.22, -10.05, 5.7, 5.3, M.chrome, detail ? 20 : 10, 0, 0, Math.PI / 2)
  dp.boxC(0.2, 0.12, 0.16, -10.05, 5.9, 5.3, M.motorBlue)
  dp.cyl(0.045, 0.035, -10.05, 5.98, 5.3, M.ivory, detail ? 16 : 8)
  pipe(dp, [-9, 5.7, 5.3], [-9, 5.7, 2], 0.035, chem)
  pipe(dp, [-9, 5.7, 2], [-9, 3.5, 2], 0.035, chem)
  // Separate blue PAM header and injection riser feed the final flocculation cells.
  pipe(dp, [-6.8, 5.72, 5.5], [10.8, 5.72, 5.5], 0.055, pamChem)
  for (const x of [-3.4, 3.1, 9.6]) {
    pb.cyl(0.13, 0.18, x, 5.78, 5.5, M.motorBlue, 16)
    pipe(dp, [x, 5.72, 5.5], [x, 4.25, 5.5], 0.032, pamChem)
    pipe(dp, [x, 4.25, 5.5], [x, 4.25, 2.2], 0.032, pamChem)
  }
  dp.cyl(0.075, 0.11, -9, 4.95, 2, M.chrome, 14)
  dp.build(dose); group.add(dose); equip.push({ key: 'pac-dosing', category: '加药装置', name: dose.name, object: dose })
  // 出水端在线浊度柜含显示器、取样探头和抽样管。
  const analyzer = new THREE.Group(); analyzer.name = '在线浊度监测仪'; analyzer.position.set(12.25, 0, 5.05)
  const ap = new PartBuilder()
  ap.box(0.5, 0.1, 0.5, 0, 4.83, 0, M.steel)
  ap.add(roundedBoxGeo(0.65, 0.7, 0.35, 0.04), M.ivory, 0, 5.35, 0)
  vents(ap, 0, 5.08, 0.185, 0.42, 0.16, 4); handle(ap, 0.24, 5.3, 0.2, 0.12)
  pipe(ap, [0, 4.95, -0.3], [0, 3.35, -0.3], 0.024, M.chrome)
  ap.cyl(0.07, 0.3, 0, 3.25, -0.3, M.chrome, 12); ap.build(analyzer)
  const displayTex = textTexture('浊度 缺测', { w: 512, h: 192, bg: C.labelBg, color: C.labelText, font: 'bold 44px sans-serif' })
  const display = new THREE.Mesh(new THREE.PlaneGeometry(0.5, 0.22), new THREE.MeshBasicMaterial({ map: displayTex })); display.position.set(0, 5.5, 0.19); analyzer.add(display)
  const indicator = new THREE.Mesh(new THREE.SphereGeometry(0.035, 10, 8), lampMat(P.run)); indicator.position.set(-0.2, 5.28, 0.19); analyzer.add(indicator); group.add(analyzer)
  const lamps = signalTower(group, 11.7, 5.6, 5.05, 0.12)
  equip.push({ key: 'turbidity-monitor', category: '在线仪表', name: analyzer.name, object: analyzer })
  // 连续色阶由微浊黄绿过渡至青绿；纹理独立滚动且不逐帧生成贴图。
  const baseColors = [P.influent, P.influentTint, P.teal, P.clarified], tex = waterTexture(), flocs = new THREE.Group(), flocBatches = [], flocDummy = new THREE.Object3D()
  for (let i = 0; i < 4; i++) {
    const map = tex.clone(); map.repeat.set(1.5, 2.5)
    const mat = new THREE.MeshStandardMaterial({ map, color: baseColors[i], roughness: 0.18, metalness: 0.05, transparent: true, opacity: i ? 0.72 : 0.85, depthWrite: false })
    const w = bounds[i + 1] - bounds[i] - 0.32
    const water = new THREE.Mesh(new THREE.PlaneGeometry(w, 11.9), mat); water.rotation.x = -Math.PI / 2; water.position.set(centers[i], WL, 0); water.renderOrder = 1; group.add(water); waters.push(water)
    // Suspended alum floc is dense at the inlet and progressively settles downstream.
    const count = detail ? 34 - i * 5 : Math.ceil((34 - i * 5) / 4)
    const particles = Array.from({ length: count }, (_, j) => ({
      phase: (j * 0.61803398875) % 1, z: -5.5 + (j * 1.73) % 11, drift: 0.35 + (j % 5) * 0.1, size: 0.045 + (j % 4) * 0.018, settle: 0, yPhase: (j * 0.37) % 2.8,
    }))
    const geometry = new THREE.IcosahedronGeometry(detail ? 0.06 : 0.055, detail ? 1 : 0)
    const material = new THREE.MeshStandardMaterial({ color: i < 2 ? '#d6c8a4' : '#b9c7b7', roughness: 0.9, transparent: true, opacity: 0.8 })
    const instances = new THREE.InstancedMesh(geometry, material, count); instances.name = '第' + (i + 1) + '格絮体颗粒实例'; flocs.add(instances)
    flocBatches.push({ instances, particles, cell: i, width: w })
  }
  group.add(flocs)
  pb.build(group)
  const ring = statusRing(27.3, 13.3); group.add(ring)
  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, meta.size.h + 1.0, 0)
  group.userData.equip = equip
  let current = opts.status || 'missing', turbidity = null, lampsStatus = '', warning = false
  const updateState = (state = {}) => {
    const s = typeof state === 'string' ? { status: state } : state || {}
    if (s.status) current = s.status
    if (s.stormIntensity != null) stormIntensity = THREE.MathUtils.clamp(Number(s.stormIntensity) || 0, 0, 1)
    if (s.mixers) mixers.forEach((m, i) => { const value = s.mixers[m.key] ?? s.mixers[i]; m.status = value === false ? 'idle' : typeof value === 'string' ? value : value?.status || 'run' })
    const value = s.turbidity == null || !Number.isFinite(Number(s.turbidity)) ? null : Math.max(0, Number(s.turbidity))
    if (value !== turbidity) {
      turbidity = value; warning = value > 15
      const amount = value == null ? 0 : THREE.MathUtils.clamp((value - 2) / 60, 0, 0.65), dirty = new THREE.Color(P.influent)
      waters.forEach((w, i) => w.material.color.setHex(baseColors[i]).lerp(dirty, amount))
      flocBatches.forEach(batch => {
        const stage = batch.cell, settle = value == null ? 0 : THREE.MathUtils.clamp(stage * 0.2 + value / 240, 0, 0.82)
        batch.instances.material.opacity = 0.78 - stage * 0.12
        batch.particles.forEach(particle => { particle.settle = settle })
      })
      const color = value == null ? P.offline : warning ? statusColor.idle : statusColor.run; indicator.material.color.setHex(color); indicator.material.emissive.setHex(color)
      const g = displayTex.image.getContext('2d'); g.fillStyle = C.labelBg; g.fillRect(0, 0, 512, 192); g.fillStyle = value == null ? C.idle : warning ? C.idle : C.labelText; g.textAlign = 'center'; g.textBaseline = 'middle'; g.font = 'bold 44px sans-serif'; g.fillText(value == null ? '浊度 缺测' : '浊度 ' + value.toFixed(1) + ' NTU', 256, 96); displayTex.needsUpdate = true
    }
    const st = current === 'run' && warning ? 'idle' : current
    if (st !== lampsStatus) { applyLamps(lamps, st); setRingStatus(ring, st); lampsStatus = st }
    indicator.material.emissiveIntensity = current === 'run' ? 0.9 : 0
    if (current === 'fault') { indicator.material.color.setHex(P.fault); indicator.material.emissive.setHex(P.fault); indicator.material.emissiveIntensity = 0.9 }
    else { const color = current === 'missing' || current === 'offline' ? P.offline : warning ? P.idle : P.run; indicator.material.color.setHex(color); indicator.material.emissive.setHex(color) }
  }
  group.userData.updateState = updateState
  let stormIntensity = 0
  group.userData.animate = (t, dt, status, stormIntensity = 0) => {
    updateState(typeof status === 'object' ? { ...status, stormIntensity: status.stormIntensity ?? stormIntensity } : { status, stormIntensity })
    if (current === 'run') mixers.forEach(m => { if (m.status === 'run') m.rotor.rotation.y += Math.max(0, dt || 0) * m.speed })
    waters.forEach((w, i) => {
      const dirty = THREE.MathUtils.clamp(stormIntensity * 0.45, 0, 0.45)
      w.material.color.setHex(baseColors[i]).lerp(new THREE.Color(P.influentDeep), dirty)
      w.position.y = WL + Math.sin(t * (2 - i * 0.35)) * (0.018 - i * 0.003)
      if (current === 'run') w.material.map.offset.x = -(t * (0.03 - i * 0.007)) % 1
    })
    flocBatches.forEach(batch => {
      batch.particles.forEach((f, i) => {
        const spread = 0.7 + batch.cell * 0.18
        const x = bounds[batch.cell] + batch.width * (0.08 + f.phase * 0.84)
        const y = 1.0 + ((2.9 - f.settle * 1.45 + Math.sin(t * f.drift + i) * 0.18 + ((t * f.drift * 0.12 + f.phase) % 1) * 0.65) % 3.25)
        flocDummy.position.set(x, y, f.z + Math.sin(t * 0.3 + i) * spread); flocDummy.scale.setScalar(f.size / 0.06); flocDummy.updateMatrix(); batch.instances.setMatrixAt(i, flocDummy.matrix)
      })
      batch.instances.instanceMatrix.needsUpdate = true; batch.instances.visible = current !== 'fault'
    })
  }
  updateState(opts)
  return group
}
