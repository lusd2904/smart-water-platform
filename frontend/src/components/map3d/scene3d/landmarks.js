const COLORS = { concrete: 0x94a9bd, concreteDark: 0x526b84, blue: 0x278bc2, cyan: 0x4bd8f2, water: 0x147db4, green: 0x42a878, roof: 0x1c4f82, red: 0xff4d4f, orange: 0xffa62b }
const alertState = state => /fault|danger|over|alert|故障|超限|告警/i.test(String(state || ''))

function mat(THREE, color, opts = {}) { return new THREE.MeshStandardMaterial({ color, roughness: 0.48, metalness: 0.25, ...opts }) }
function box(THREE, group, name, size, pos, material) {
  const mesh = new THREE.Mesh(new THREE.BoxGeometry(...size), material)
  mesh.name = name; mesh.position.set(...pos); group.add(mesh); return mesh
}
function cylinder(THREE, group, name, radius, height, pos, material, segments = 24) {
  const mesh = new THREE.Mesh(new THREE.CylinderGeometry(radius, radius, height, segments), material)
  mesh.name = name; mesh.position.set(...pos); group.add(mesh); return mesh
}
function addBase(THREE, group) {
  box(THREE, group, 'landmark-plinth', [15, 0.7, 11], [0, 0.35, 0], mat(THREE, 0x102640, { metalness: 0.42, roughness: 0.35 }))
  const halo = new THREE.Mesh(new THREE.TorusGeometry(5.4, 0.12, 8, 48), mat(THREE, COLORS.cyan, { emissive: COLORS.cyan, emissiveIntensity: 0.65 }))
  halo.name = 'landmark-halo'; halo.rotation.x = Math.PI / 2; halo.position.y = 0.8; group.add(halo)
  group.userData.halo = halo
}

export function buildLandmarkMesh(THREE, item = {}) {
  const group = new THREE.Group()
  group.name = `landmark-${item.kind || 'unknown'}`
  const concrete = mat(THREE, COLORS.concrete), dark = mat(THREE, COLORS.concreteDark), roof = mat(THREE, COLORS.roof, { metalness: 0.4 }), water = mat(THREE, COLORS.water, { emissive: 0x06395f, emissiveIntensity: 0.55, transparent: true, opacity: 0.88 }), cyan = mat(THREE, COLORS.cyan, { emissive: COLORS.cyan, emissiveIntensity: 0.9 })
  addBase(THREE, group)
  switch (item.kind) {
    case 'wwtp':
      box(THREE, group, 'bio-tank', [7, 1.2, 4], [0, 1.2, 0], water)
      for (const z of [-2.5, 2.5]) { cylinder(THREE, group, 'secondary-clarifier', 1.7, 0.55, [-4.3, 1.05, z], concrete); cylinder(THREE, group, 'clarifier-water', 1.45, 0.08, [-4.3, 1.36, z], cyan) }
      break
    case 'waterplant':
      box(THREE, group, 'sedimentation-basin', [5.4, 0.75, 3.2], [-3.3, 0.95, 0], water)
      box(THREE, group, 'clearwell', [4.1, 0.85, 3.2], [2.3, 1, 0], water)
      box(THREE, group, 'dosing-room', [3, 2.5, 2.5], [0, 1.95, 3.4], concrete)
      box(THREE, group, 'dosing-roof', [3.3, 0.35, 2.8], [0, 3.35, 3.4], roof)
      break
    case 'dam':
      { const shape = new THREE.Shape(); shape.moveTo(-5, 0); shape.lineTo(5, 0); shape.lineTo(3.2, 3.4); shape.lineTo(-3.8, 3.4); shape.closePath(); const mesh = new THREE.Mesh(new THREE.ExtrudeGeometry(shape, { depth: 1.2, bevelEnabled: false }), concrete); mesh.name = 'gravity-dam'; mesh.position.set(0, 0.7, -0.6); mesh.rotation.x = -Math.PI / 2; group.add(mesh) }
      box(THREE, group, 'upstream-water', [12, 0.16, 3.2], [0, 0.84, -3.2], water)
      box(THREE, group, 'dam-bridge', [11, 0.35, 1.1], [0, 4.25, 0], dark)
      for (const x of [-4, 0, 4]) box(THREE, group, 'gate-pier', [0.65, 1.3, 1], [x, 3.55, 0], concrete)
      break
    case 'pump':
      box(THREE, group, 'pump-house', [6.2, 3.2, 4.5], [0, 2.3, 0], concrete)
      box(THREE, group, 'pump-roof', [6.6, 0.4, 4.9], [0, 4.1, 0], roof)
      cylinder(THREE, group, 'vertical-motor', 0.72, 2.2, [0, 5.45, 0], cyan, 20)
      { const ring = new THREE.Mesh(new THREE.TorusGeometry(1.3, 0.12, 8, 36), cyan); ring.name = 'motor-ring'; ring.rotation.x = Math.PI / 2; ring.position.y = 5.5; group.add(ring) }
      break
    case 'gate':
      box(THREE, group, 'gate-bed', [10, 0.55, 4.5], [0, 0.95, 0], water)
      for (const x of [-4, 0, 4]) box(THREE, group, 'gate-pier', [0.8, 4, 1], [x, 2.75, 0], concrete)
      box(THREE, group, 'gate-bridge', [11, 0.55, 1.3], [0, 4.9, 0], roof)
      for (const x of [-2, 2]) box(THREE, group, 'gate-leaf', [0.14, 2.3, 0.9], [x, 2, 0.1], dark)
      break
    case 'rural':
      box(THREE, group, 'eco-unit', [6, 2.7, 3.2], [0, 2.05, 0], mat(THREE, COLORS.green))
      box(THREE, group, 'eco-window', [3.8, 0.8, 0.08], [0, 2.25, 1.66], cyan)
      { const panel = new THREE.Mesh(new THREE.BoxGeometry(4.1, 0.18, 2.4), roof); panel.name = 'solar-panel'; panel.position.set(0.1, 4.1, -0.2); panel.rotation.z = -0.25; group.add(panel) }
      break
    case 'beacon':
      { const beam = new THREE.Mesh(new THREE.CylinderGeometry(0.22, 0.65, 8, 20, 1, true), mat(THREE, COLORS.red, { color: COLORS.red, emissive: COLORS.red, emissiveIntensity: 0.8, transparent: true, opacity: 0.42, side: THREE.DoubleSide })); beam.name = 'alert-beam'; beam.position.y = 4.8; group.add(beam)
        const pulse = new THREE.Mesh(new THREE.TorusGeometry(2.8, 0.18, 8, 40), mat(THREE, COLORS.orange, { emissive: COLORS.orange, emissiveIntensity: 1 })); pulse.name = 'alert-pulse'; pulse.rotation.x = Math.PI / 2; pulse.position.y = 1; group.add(pulse); group.userData.pulse = pulse }
      break
    default:
      box(THREE, group, 'landmark-body', [4, 3, 4], [0, 2, 0], concrete)
  }
  group.userData.materials = [concrete, dark, roof, water, cyan]
  group.userData.isAlert = alertState(item.state)
  group.userData.item = item
  return group
}

export function updateLandmarkMesh(THREE, mesh, item = {}, t = 0) {
  if (!mesh) return mesh
  const alert = alertState(item.state)
  const hue = alert ? (String(item.state).toLowerCase().includes('fault') || String(item.state).includes('故障') ? COLORS.red : COLORS.orange) : COLORS.cyan
  const halo = mesh.userData.halo
  if (halo) { halo.material.color.setHex(hue); halo.material.emissive.setHex(hue); halo.material.emissiveIntensity = alert ? 0.65 + 0.6 * (0.5 + 0.5 * Math.sin(t * 0.006)) : 0.5 }
  const pulse = mesh.userData.pulse
  if (pulse) { const s = 0.8 + 0.3 * (0.5 + 0.5 * Math.sin(t * 0.006)); pulse.scale.setScalar(s); pulse.material.opacity = 0.35 + 0.45 * (0.5 + 0.5 * Math.sin(t * 0.006)) }
  mesh.userData.isAlert = alert
  mesh.userData.item = item
  return mesh
}
