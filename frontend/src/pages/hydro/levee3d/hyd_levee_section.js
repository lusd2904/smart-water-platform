import * as THREE from 'three'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P, C } from '../../wwtp/twin3d/core/palette.js'
import { PartBuilder, textTexture } from '../../wwtp/twin3d/core/builder.js'

export const meta = { type: 'hyd_levee_section', name: '复式梯形防洪堤断面', refs: [], size: { w: 64, d: 52, h: 15 } }
export const PROFILE = Object.freeze([[-21, 0], [-3.5, 10], [3.5, 10], [9.25, 7.5], [12.25, 7.5], [18.45, 4.8], [21.45, 4.8], [26, 0]])

function prism(profile, material) {
  const shape = new THREE.Shape(profile.map(([z, y]) => new THREE.Vector2(z, y)))
  const geometry = new THREE.ExtrudeGeometry(shape, { depth: 64, bevelEnabled: false })
  geometry.rotateY(-Math.PI / 2); geometry.translate(32, 0, 0)
  const mesh = new THREE.Mesh(geometry, material); mesh.castShadow = mesh.receiveShadow = true
  return mesh
}
function strip(a, b, material) { return prism([[a[0], a[1]], [b[0], b[1]], [b[0], b[1] + 0.13], [a[0], a[1] + 0.13]], material) }
function earthMaterial(color) { return new THREE.MeshStandardMaterial({ color, roughness: 0.92, side: THREE.DoubleSide }) }

export function build(opts = {}) {
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const parts = new PartBuilder(), shellParts = new PartBuilder(), shells = []
  const addShell = (mesh, name) => { mesh.userData.shell = true; mesh.name = name; shells.push(mesh); group.add(mesh); return mesh }
  const soil = earthMaterial(P.sand), silt = earthMaterial(P.carton), gravel = earthMaterial(P.cartonDark), clay = earthMaterial(P.sludgeBody), rocks = earthMaterial(P.gray)
  // Fill cross-section is closed to the foundation. Its visible outer mass is transparent shell geometry.
  const body = addShell(prism([[-21, -0.08], ...PROFILE, [26, -0.08]], soil), '压实堤身填土')
  parts.boxC(64, 1.45, 76, 0, -1.15, 0, silt)
  parts.boxC(64, 2.15, 76, 0, -2.95, 0, gravel)
  const core = prism([[-1.35, -2.8], [1.35, -2.8], [0.55, 9.65], [-0.55, 9.65]], clay)
  core.name = '中央防渗心墙'; group.add(core)
  // Upstream concrete facing and downstream turf protection.
  addShell(strip([-21, 0.04], [-3.5, 10.04], M.concreteLight.clone()), '迎水混凝土护坡')
  for (let i = 2; i < PROFILE.length - 1; i++) {
    const a = PROFILE[i], b = PROFILE[i + 1]
    addShell(strip([a[0], a[1] + 0.04], [b[0], b[1] + 0.04], M.grass.clone()), a[1] === b[1] ? '背水侧马道草皮' : '背水草坡')
  }
  // Multi-level crest road, wave wall and drainage shoulders.
  shellParts.box(64, 0.16, 6.8, 0, 10.05, 0, M.asphalt)
  shellParts.box(64, 1.08, 0.42, 0, 10.0, -3.55, M.concreteLight)
  shellParts.box(64, 0.18, 0.72, 0, 11.08, -3.55, M.concreteLight)
  shellParts.box(64, 0.12, 0.32, 0, 10.06, 3.43, M.floorLine)
  for (let x = -30; x <= 30; x += 5) shellParts.box(2.4, 0.018, 0.1, x, 10.17, 0, M.concreteLight)
  for (const [z, y] of [[11.9, 7.5], [21.1, 4.8], [30.8, 0]]) {
    shellParts.box(64, 0.1, 0.5, 0, y + 0.05, z, M.concreteDark)
    shellParts.box(64, 0.08, 0.14, 0, y + 0.14, z + 0.3, M.concrete)
  }
  const filter = addShell(prism([[24.3, 0], [30, 0], [28.8, 1.15], [25.4, 1.15]], M.concreteDark.clone()), '块石反滤排水棱体')
  // Merge repeatable individual rock units into one draw call.
  for (let x = -31; x < 32; x += 1.8) for (let row = 0; row < 3; row++) {
    const geo = new THREE.DodecahedronGeometry(0.44, 0)
    parts.add(geo, rocks, x + (row % 2) * 0.45, 0.78 + (row % 2) * 0.12, 25.5 + row, 0.2, x * 0.2, row * 0.3, 1, 0.55, 0.8); geo.dispose()
  }
  parts.cyl(0.26, 64, 0, 0.28, 29.2, M.pipeGray, 12, 0, 0, Math.PI / 2)
  // Facing panel joints are visible as narrow dark grooves.
  for (let x = -32; x <= 32; x += 8) {
    const joint = new THREE.BoxGeometry(0.055, 0.035, 20.2)
    shellParts.add(joint, M.concreteDark, x, 5.1, -12.3, 0.52, 0, 0); joint.dispose()
  }
  for (let i = 0; i < 5; i++) {
    const x = -28 + i * 14
    shellParts.box(0.36, 0.82, 0.36, x, 10.2, 2.88, M.white)
    const texture = textTexture('K0+' + String(i * 16).padStart(3, '0'), { w: 256, h: 96, font: 'bold 40px sans-serif', color: C.ink, bg: C.white })
    const marker = new THREE.Mesh(new THREE.PlaneGeometry(0.98, 0.34), new THREE.MeshBasicMaterial({ map: texture, side: THREE.DoubleSide }))
    marker.position.set(x, 10.86, 3.08); group.add(marker)
  }
  parts.build(group); shellParts.build(group).forEach(mesh => { mesh.userData.shell = true; shells.push(mesh) })
  const setAlpha = alpha => shells.forEach(mesh => {
    mesh.material.opacity = THREE.MathUtils.clamp(alpha, 0.08, 1)
    mesh.material.transparent = alpha < 0.99; mesh.material.depthWrite = alpha >= 0.99; mesh.material.needsUpdate = true
  })
  setAlpha(opts.shellAlpha ?? 0.55)
  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 16, 0)
  group.userData.equip = [
    { key: 'levee-body', category: '堤防', name: '复式梯形堤身', object: body },
    { key: 'levee-core', category: '防渗结构', name: '中央防渗心墙', object: core },
    { key: 'levee-filter', category: '反滤排水', name: '堤脚反滤棱体', object: filter },
  ]
  group.userData.shells = shells
  group.userData.updateState = state => { if (Number.isFinite(state?.shellAlpha)) setAlpha(state.shellAlpha) }
  group.userData.animate = () => {}
  soil.dispose(); silt.dispose(); gravel.dispose(); clay.dispose(); rocks.dispose()
  return group
}
