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
  parts.boxC(64, 0.35, 76, 0, -0.25, 0, soil)
  const core = prism([[-1.35, -2.8], [1.35, -2.8], [0.55, 9.65], [-0.55, 9.65]], clay)
  core.name = '中央防渗心墙'; group.add(core)
  sliceStarted = await yieldBuildSlice(opts, sliceStarted)
  // Upstream concrete facing and downstream turf protection.
  addShell(strip([-21, 0.04], [-3.5, 10.04], M.concreteLight.clone()), '迎水混凝土护坡')
  // Bedding courses and the toe platform make the revetment read as a built slope.
  addShell(strip([-21.2, -0.2], [-3.65, 9.85], M.concreteDark.clone()), '护坡垫层与砂砾反滤层')
  shellParts.box(64, 0.32, 3.8, 0, 0.2, -22.1, M.concreteLight)
  shellParts.box(64, 0.12, 5.2, 0, 0.38, -24.8, M.concreteDark)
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
  shellParts.box(0.18, 0.08, 5.9, 0, 10.17, 0, M.white)
  for (let x = -30; x <= 30; x += 10) {
    shellParts.box(0.12, 0.025, 0.55, x, 10.17, 0, M.yellow)
    shellParts.box(0.12, 0.025, 0.55, x + 0.9, 10.17, 0, M.white)
  }
  for (let x = -30; x <= 30; x += 5) shellParts.box(2.4, 0.018, 0.1, x, 10.17, 0, M.concreteLight)
  for (const [z, y] of [[11.9, 7.5], [21.1, 4.8], [30.8, 0]]) {
    shellParts.box(64, 0.1, 0.5, 0, y + 0.05, z, M.concreteDark)
    shellParts.box(64, 0.08, 0.14, 0, y + 0.14, z + 0.3, M.concrete)
  }
  const filter = addShell(prism([[24.3, 0], [30, 0], [28.8, 1.15], [25.4, 1.15]], M.concreteDark.clone()), '块石反滤排水棱体')
  // 六角块生态护坡合并为单次绘制。
  let rockCount = 0
  const facingRows = opts.lowGpu ? 9 : 16, tileRadius = opts.lowGpu ? 1.03 : 0.65
  for (let x = -31; x < 31; x += tileRadius * 1.78) for (let row = 0; row < facingRows; row++) {
    const z = -20.35 + row * 16.15 / (facingRows - 1), y = (z + 21) * 10 / 17.5 + 0.23
    const geo = new THREE.CylinderGeometry(tileRadius, tileRadius, 0.13, 6)
    parts.add(geo, row % 3 ? M.concreteLight : rocks, x + (row % 2) * tileRadius * .85, y, z, -Math.atan(10 / 17.5), Math.PI / 6, 0); geo.dispose()
    if (++rockCount % 32 === 0) sliceStarted = await yieldBuildSlice(opts, sliceStarted)
  }
  parts.box(64, 0.34, 3.2, 0, 0.05, -22.1, M.concreteDark)
  parts.cyl(0.26, 64, 0, 0.28, 29.2, M.pipeGray, 12, 0, 0, Math.PI / 2)
  // Stepped grass protection has transverse collector chutes connecting both berms.
  for (let x = -28; x <= 28; x += 14) {
    for (let i = 2; i < PROFILE.length - 1; i++) {
      const a = PROFILE[i], b = PROFILE[i + 1], length = Math.hypot(b[0] - a[0], b[1] - a[1])
      const slope = -Math.atan2(b[1] - a[1], b[0] - a[0])
      shellParts.boxC(.38, .1, length, x, (a[1] + b[1]) / 2 + .13, (a[0] + b[0]) / 2, M.concreteDark, slope)
      for (const side of [-1, 1]) shellParts.boxC(.1, .15, length, x + side * .24, (a[1] + b[1]) / 2 + .17, (a[0] + b[0]) / 2, M.concreteLight, slope)
    }
    // Outlets are clear of the downstream toe and drain toward the collector.
    parts.cyl(.16, 1.5, x, .32, 27.1, M.pipeGray, 10, Math.PI / 2)
  }
  // A coarse stone toe and the sand/gravel transition remain distinct in section.
  const transition = prism([[22.7, -.18], [29.7, -.18], [28.1, .48], [24.2, .48]], gravel.clone())
  transition.name = '砂卵石反滤过渡层'; group.add(transition)
  for (let x = -31; x <= 31; x += opts.lowGpu ? 2.6 : 1.45) {
    for (let row = 0; row < 2; row++) {
      const geo = new THREE.IcosahedronGeometry(.42 + (row % 2) * .1, 0)
      shellParts.add(geo, rocks, x, .32 + row * .25, 27.2 + row * .75, 0, x * .3, .2, 1.3, .6, .9); geo.dispose()
    }
  }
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
  const rescueBoxes = new PartBuilder()
  for (const x of [-20, 20]) {
    rescueBoxes.boxC(1.35, 0.9, 0.9, x, 10.62, 2.0, M.concreteDark)
    rescueBoxes.boxC(1.42, 0.14, 0.96, x, 11.1, 2.0, M.yellow)
    rescueBoxes.boxC(0.7, 0.035, 0.03, x, 10.65, 2.47, M.white)
    rescueBoxes.boxC(.08, .35, .06, x, 10.66, 2.49, M.yellow)
    for (const side of [-1, 1]) rescueBoxes.boxC(.06, .8, .95, x + side * .58, 10.64, 2.0, M.metal)
  }
  for (const x of [-25, 25]) {
    rescueBoxes.cyl(.05, 1.5, x, 10.98, 2.82, M.metal, 8)
    rescueBoxes.boxC(1.3, .52, .08, x, 11.62, 2.82, M.pipeBlue)
    rescueBoxes.boxC(.8, .055, .09, x, 11.62, 2.87, M.white)
  }
  rescueBoxes.build(group)
  gnss.build(group)
  // Floodplain context: fields, village houses, tree rows and a service track.
  const scenery = new THREE.Group(); scenery.name = '堤防周边农田与村庄'
  const fieldMat = new THREE.MeshStandardMaterial({ color: 0x78994d, roughness: 1 })
  const field = new THREE.Mesh(new THREE.PlaneGeometry(120, 44), fieldMat); field.rotation.x = -Math.PI / 2; field.position.set(0, -0.16, 39); field.receiveShadow = true; scenery.add(field)
  // Open longitudinal drain at the downstream toe, with gravel bedding and collector pipe.
  const drainBed = new THREE.Mesh(new THREE.BoxGeometry(64, 0.18, 1.4), earthMaterial(0x68746a)); drainBed.position.set(0, 0.12, 31); scenery.add(drainBed)
  const drainWater = new THREE.Mesh(new THREE.BoxGeometry(64, 0.08, 0.62), new THREE.MeshStandardMaterial({ color: 0x438c9a, roughness: 0.25, transparent: true, opacity: 0.72 })); drainWater.position.set(0, 0.24, 31); scenery.add(drainWater)
  const drainPipe = new THREE.Mesh(new THREE.CylinderGeometry(0.16, 0.16, 64, 12), M.pipeGray.clone()); drainPipe.rotation.z = Math.PI / 2; drainPipe.position.set(0, 0.42, 30); scenery.add(drainPipe)
  const village = new PartBuilder()
  const wallMat = earthMaterial(0xe8e6dc), roofMat = earthMaterial(0x384b57), ridgeMat = earthMaterial(0x68797c)
  const windowMat = earthMaterial(0x284352), timberMat = earthMaterial(0x645345), stoneMat = earthMaterial(0x929a8c)
  const treeMats = [0x3d6c48, 0x507e4a, 0x679152].map(earthMaterial), trunkMat = earthMaterial(0x72533b)
  const fieldMats = [0x8eaa59, 0x6b8d43].map(earthMaterial), ditchMat = earthMaterial(0x426b70)
  const rockBase = earthMaterial(0x36434a), weatheredRock = earthMaterial(0x667064)
  // A continuous cutaway foundation supports both the levee and floodplain.
  parts.boxC(64, 1.2, 76, 0, -4.6, 0, rockBase)
  village.boxC(120, 0.8, 44, 0, -0.56, 39, weatheredRock)
  village.boxC(120, 1.6, 44, 0, -1.76, 39, gravel)
  village.boxC(120, 2.64, 44, 0, -3.88, 39, rockBase)
  for (let i = 0; i < 6; i++) {
    const x = -43 + i * 17, z = 48 + (i % 2) * 4
    village.boxC(8, 0.2, 7.5, x, -0.03, z - 0.9, stoneMat)
    village.box(5.2, 3, 4.2, x, 0.08, z, wallMat)
    const gable = new THREE.Shape([new THREE.Vector2(-2.1, 0), new THREE.Vector2(2.1, 0), new THREE.Vector2(0, 1.2)])
    const gableGeo = new THREE.ExtrudeGeometry(gable, { depth: 5.2, bevelEnabled: false })
    village.add(gableGeo, wallMat, x - 2.6, 3.08, z, 0, Math.PI / 2, 0); gableGeo.dispose()
    // Paired pitched eaves, ridge caps and individual blue-grey tile seams.
    for (const side of [-1, 1]) {
      village.boxC(6.25, 0.16, 3.03, x, 3.64, z + side * 1.34, roofMat, side * 0.405)
      village.boxC(6.35, 0.15, 0.16, x, 3.04, z + side * 2.77, ridgeMat)
      for (let tx = -2.9; tx <= 2.9; tx += 0.48) village.boxC(0.045, 0.055, 3.03, x + tx, 3.75, z + side * 1.34, ridgeMat, side * 0.405)
    }
    village.boxC(6.4, 0.18, 0.22, x, 4.29, z, ridgeMat)
    village.boxC(1.02, 2.02, 0.1, x, 1.09, z - 2.16, timberMat)
    village.boxC(1.3, 0.16, 0.65, x, 0.1, z - 2.43, stoneMat)
    village.boxC(1.65, 0.12, 0.8, x, -0.01, z - 2.85, stoneMat)
    for (const side of [-1, 1]) {
      const wx = x + side * 1.75
      village.boxC(1.08, 1.22, 0.11, wx, 1.82, z - 2.16, windowMat)
      for (const dx of [-0.56, 0, 0.56]) village.boxC(0.07, 1.32, 0.14, wx + dx, 1.82, z - 2.2, timberMat)
      for (const dy of [-0.65, 0, 0.65]) village.boxC(1.18, 0.065, 0.14, wx, 1.82 + dy, z - 2.2, timberMat)
      village.boxC(0.14, 0.35, 6.4, x + side * 3.75, 0.14, z - 0.5, stoneMat)
    }
    for (const tx of [x - 5.2, x + 5.2]) {
      village.cyl(0.17, 2.2, tx, 0.95, z + 2.6, trunkMat, 7)
      for (let crown = 0; crown < 5; crown++) {
        const angle = crown * 2.4 + i, radius = crown ? 0.72 : 0
        const geo = new THREE.IcosahedronGeometry(crown ? 0.95 : 1.15, 1)
        village.add(geo, treeMats[(i + crown) % 3], tx + Math.cos(angle) * radius, 2.65 + (crown % 3) * 0.4, z + 2.6 + Math.sin(angle) * radius, 0, angle, 0, 1, 0.9, 1); geo.dispose()
      }
    }
    sliceStarted = await yieldBuildSlice(opts, sliceStarted)
  }
  // Alternating planted beds, raised ridges and connected irrigation channels.
  for (let parcel = 0; parcel < 10; parcel++) {
    const x = -54 + parcel * 12
    village.boxC(10.8, 0.12, 19, x, -0.06, 28, fieldMats[parcel % 2])
    village.boxC(0.6, 0.06, 25, x + 5.6, -0.1, 29, ditchMat)
    for (let row = 0; row < 8; row++) village.boxC(9.9, 0.1, 0.18, x, 0.05, 20 + row * 2.3, fieldMats[(parcel + 1) % 2])
    sliceStarted = await yieldBuildSlice(opts, sliceStarted)
  }
  village.boxC(120, 0.07, 0.65, 0, -0.08, 39.8, ditchMat)
  village.boxC(120, 0.12, 2, 0, -0.06, 43, stoneMat)
  if (opts.lowGpu) sliceStarted = await buildPartsSliced(village, scenery, opts, sliceStarted, 32)
  else village.build(scenery)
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
  ;[wallMat, roofMat, ridgeMat, windowMat, timberMat, stoneMat, trunkMat, ditchMat, rockBase, weatheredRock, ...treeMats, ...fieldMats].forEach(mat => mat.dispose())
  soil.dispose(); silt.dispose(); gravel.dispose(); clay.dispose(); rocks.dispose()
  return group
}
