import * as THREE from 'three'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P, C } from '../../wwtp/twin3d/core/palette.js'
import { PartBuilder, textTexture } from '../../wwtp/twin3d/core/builder.js'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'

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
function markerAtlasTexture() {
  const canvas = document.createElement('canvas'); canvas.width = 1280; canvas.height = 128
  const context = canvas.getContext('2d'); context.fillStyle = C.white; context.fillRect(0, 0, canvas.width, canvas.height)
  context.font = 'bold 40px sans-serif'; context.fillStyle = C.ink; context.textAlign = 'center'; context.textBaseline = 'middle'
  for (let i = 0; i < 5; i++) context.fillText('K0+' + String(i * 16).padStart(3, '0'), i * 256 + 128, 64)
  const texture = new THREE.CanvasTexture(canvas); texture.colorSpace = THREE.SRGBColorSpace; texture.anisotropy = 4
  return texture
}

const yieldBuildSlice = async (opts, started) => {
  if (!opts.lowGpu) return performance.now()
  opts.onBuildSlice?.(performance.now() - started)
  await new Promise(resolve => window.setTimeout(resolve, 0))
  return performance.now()
}

async function buildPartsSliced(builder, group, opts, started, chunkSize = 24, shell = false, shells = []) {
  for (const [material, list] of builder.parts) {
    for (let offset = 0; offset < list.length; offset += chunkSize) {
      const chunk = list.slice(offset, offset + chunkSize), geometry = mergeGeometries(chunk, false)
      chunk.forEach(part => part.dispose())
      const mesh = new THREE.Mesh(geometry, (material || new THREE.MeshStandardMaterial({ color: P.gray })).clone())
      mesh.castShadow = !mesh.material.transparent; mesh.receiveShadow = !mesh.material.transparent; group.add(mesh)
      if (shell) { mesh.userData.shell = true; shells.push(mesh) }
      started = await yieldBuildSlice(opts, started)
    }
  }
  builder.parts.clear()
  return started
}

export async function build(opts = {}) {
  let sliceStarted = performance.now()
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const parts = new PartBuilder(), shellParts = new PartBuilder(), shells = []
  const addShell = (mesh, name) => { mesh.userData.shell = true; mesh.name = name; shells.push(mesh); group.add(mesh); return mesh }
  const soil = earthMaterial(P.sand), silt = earthMaterial(P.carton), gravel = earthMaterial(P.cartonDark), clay = earthMaterial(P.sludgeBody), rocks = earthMaterial(P.gray)
  // Fill cross-section is closed to the foundation. Its visible outer mass is transparent shell geometry.
  const body = addShell(prism([[-21, -0.08], ...PROFILE, [26, -0.08]], soil), '压实堤身填土')
  sliceStarted = await yieldBuildSlice(opts, sliceStarted)
  const markerAtlas = opts.lowGpu ? markerAtlasTexture() : null
  parts.boxC(64, 1.45, 76, 0, -1.15, 0, silt)
  parts.boxC(64, 2.15, 76, 0, -2.95, 0, gravel)
  const core = prism([[-1.35, -2.8], [1.35, -2.8], [0.55, 9.65], [-0.55, 9.65]], clay)
  core.name = '中央防渗心墙'; group.add(core)
  sliceStarted = await yieldBuildSlice(opts, sliceStarted)
  // Upstream concrete facing and downstream turf protection.
  addShell(strip([-21, 0.04], [-3.5, 10.04], M.concreteLight.clone()), '迎水混凝土护坡')
  for (let i = 2; i < PROFILE.length - 1; i++) {
    const a = PROFILE[i], b = PROFILE[i + 1]
    addShell(strip([a[0], a[1] + 0.04], [b[0], b[1] + 0.04], M.grass.clone()), a[1] === b[1] ? '背水侧马道草皮' : '背水草坡')
    sliceStarted = await yieldBuildSlice(opts, sliceStarted)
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
  // 六角块生态护坡合并为单次绘制。
  let rockCount = 0
  for (let x = -31; x < 32; x += 1.25) for (let row = 0; row < 8; row++) {
    const z = -20.3 + row * 2.35, y = 0.35 + (20.3 - Math.abs(z)) * 0.48
    const geo = new THREE.CylinderGeometry(0.64, 0.64, 0.16, 6)
    parts.add(geo, rocks, x + (row % 2) * 0.62, y, z, -Math.PI / 3, Math.PI / 6, 0); geo.dispose()
    if (++rockCount % 32 === 0) sliceStarted = await yieldBuildSlice(opts, sliceStarted)
  }
  parts.box(64, 0.34, 3.2, 0, 0.05, -22.1, M.concreteDark)
  parts.cyl(0.26, 64, 0, 0.28, 29.2, M.pipeGray, 12, 0, 0, Math.PI / 2)
  // Facing panel joints are visible as narrow dark grooves.
  for (let x = -32; x <= 32; x += 8) {
    const joint = new THREE.BoxGeometry(0.055, 0.035, 20.2)
    shellParts.add(joint, M.concreteDark, x, 5.1, -12.3, 0.52, 0, 0); joint.dispose()
  }
  for (let i = 0; i < 5; i++) {
    const x = -28 + i * 14
    shellParts.box(0.36, 0.82, 0.36, x, 10.2, 2.88, M.white)
    const texture = markerAtlas || textTexture('K0+' + String(i * 16).padStart(3, '0'), { w: 256, h: 96, font: 'bold 40px sans-serif', color: C.ink, bg: C.white })
    const marker = new THREE.Mesh(new THREE.PlaneGeometry(0.98, 0.34), new THREE.MeshBasicMaterial({ map: texture, side: THREE.DoubleSide }))
    if (markerAtlas) {
      const uv = marker.geometry.attributes.uv, u0 = i / 5, span = 1 / 5
      for (let vertex = 0; vertex < uv.count; vertex++) uv.setX(vertex, u0 + (vertex % 2) * span)
      uv.needsUpdate = true
    }
    marker.position.set(x, 10.86, 3.08); group.add(marker)
    sliceStarted = await yieldBuildSlice(opts, sliceStarted)
  }
  const equipment = new PartBuilder()
  for (let x = -28; x <= 28; x += 14) {
    equipment.cyl(0.045, 4.2, x, 12.2, 1.85, M.metal, 8)
    equipment.boxC(0.13, 0.09, 0.32, x, 14.23, 1.85, M.yellow)
    equipment.boxC(0.16, 0.06, 0.4, x, 14.18, 1.85, M.white)
  }
  for (const x of [-24, -12, 0, 12, 24]) {
    equipment.cyl(0.13, 0.45, x, 0.36, 13.8, M.concreteDark, 8)
    equipment.cyl(0.045, 5.8, x, 3.48, 13.8, M.pipeGray, 10)
    equipment.cyl(0.072, 0.16, x, 6.42, 13.8, M.yellow, 12)
  }
  const equipMeshes = equipment.build(group)
  const gnss = new PartBuilder()
  for (const x of [-29, 29]) {
    gnss.cyl(0.15, 0.42, x, 10.26, 0.9, M.concreteLight, 8)
    gnss.cyl(0.045, 2.5, x, 11.72, 0.9, M.metal, 10)
    gnss.cyl(0.16, 0.1, x, 13.02, 0.9, M.yellow, 12)
  }
  gnss.build(group)
  // Floodplain context: fields, village houses, tree rows and a service track.
  const scenery = new THREE.Group(); scenery.name = '堤防周边农田与村庄'
  const fieldMat = new THREE.MeshStandardMaterial({ color: 0x78994d, roughness: 1 })
  const field = new THREE.Mesh(new THREE.PlaneGeometry(120, 44), fieldMat); field.rotation.x = -Math.PI / 2; field.position.set(0, -0.16, 39); field.receiveShadow = true; scenery.add(field)
  const villageMat = new THREE.MeshStandardMaterial({ color: 0xd5c3a2, roughness: 0.9 })
  const roofMat = new THREE.MeshStandardMaterial({ color: 0x8f4935, roughness: 0.86 })
  const treeMat = new THREE.MeshStandardMaterial({ color: 0x477344, roughness: 1 })
  const trunkMat = new THREE.MeshStandardMaterial({ color: 0x72533b, roughness: 1 })
  for (let i = 0; i < 6; i++) {
    const x = -43 + i * 17, z = 48 + (i % 2) * 4
    const house = new THREE.Mesh(new THREE.BoxGeometry(5.2, 3.2, 4.2), villageMat); house.position.set(x, 1.45, z); house.castShadow = true; scenery.add(house)
    const roof = new THREE.Mesh(new THREE.ConeGeometry(3.9, 2.15, 4), roofMat); roof.rotation.y = Math.PI / 4; roof.position.set(x, 4.12, z); roof.castShadow = true; scenery.add(roof)
    for (const tx of [x - 5.2, x + 5.2]) {
      const trunk = new THREE.Mesh(new THREE.CylinderGeometry(0.18, 0.25, 2.1, 6), trunkMat); trunk.position.set(tx, 0.9, z + 2.6); scenery.add(trunk)
      const crown = new THREE.Mesh(new THREE.IcosahedronGeometry(1.25, 1), treeMat); crown.position.set(tx, 2.5, z + 2.6); scenery.add(crown)
    }
  }
  for (let i = 0; i < 16; i++) {
    const row = new THREE.Mesh(new THREE.BoxGeometry(0.12, 0.035, 30), new THREE.MeshStandardMaterial({ color: i % 2 ? 0x9ab56a : 0x6f8d48, roughness: 1 }))
    row.position.set(-46 + i * 6, -0.125, 25); scenery.add(row)
  }
  // Daylight starts bright; the theme event updates these existing light objects.
  const daylight = new THREE.Group(); daylight.name = '堤防日照灯光';
  const sun = new THREE.DirectionalLight(0xffedc2, 2.1); sun.position.set(-32, 52, -24); sun.castShadow = true; daylight.add(sun)
  const fill = new THREE.HemisphereLight(0xcce8ff, 0x71804c, 1.15); daylight.add(fill); scenery.add(daylight)
  scenery.userData.daylight = daylight
  group.add(scenery)
  if (opts.lowGpu) {
    sliceStarted = await buildPartsSliced(parts, group, opts, sliceStarted)
    sliceStarted = await buildPartsSliced(shellParts, group, opts, sliceStarted, 32, true, shells)
  } else {
    parts.build(group); shellParts.build(group).forEach(mesh => { mesh.userData.shell = true; shells.push(mesh) })
  }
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
    { key: 'levee-piezometers', category: '安全监测', name: '阵列测压管', object: equipMeshes[0] },
  ]
  group.userData.shells = shells
  group.userData.daylight = daylight
  group.userData.updateState = state => { if (Number.isFinite(state?.shellAlpha)) setAlpha(state.shellAlpha) }
  group.userData.animate = () => {}
  soil.dispose(); silt.dispose(); gravel.dispose(); clay.dispose(); rocks.dispose()
  return group
}
