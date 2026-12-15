import * as THREE from 'three'
import { P } from '../../../wwtp/twin3d/core/palette.js'
import { M } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder, textTexture } from '../../../wwtp/twin3d/core/builder.js'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'

export const meta = { type: 'hyd_dam_spillway', name: '重力坝与溢洪道', size: { w: 26, d: 56, h: 18 }, refs: ['hyd_terrain_lake', 'hyd_gate_discharge'] }
const centers = [-8, 0, 8]
const yieldLowGpuSlice = () => new Promise(resolve => window.setTimeout(resolve, 0))

async function buildPartsSliced(builder, group, onBuildSlice) {
  for (const [material, parts] of builder.parts) {
    for (let start = 0; start < parts.length; start += 16) {
      const sliceStarted = performance.now()
      const chunk = parts.slice(start, start + 16), geometry = mergeGeometries(chunk, false)
      const safeMaterial = material || new THREE.MeshStandardMaterial({ color: 0x8ea4ba, roughness: 0.7 })
      const mesh = new THREE.Mesh(geometry, safeMaterial.clone())
      mesh.castShadow = !safeMaterial.transparent; mesh.receiveShadow = !safeMaterial.transparent; group.add(mesh)
      chunk.forEach(part => part.dispose())
      onBuildSlice?.(performance.now() - sliceStarted)
      await yieldLowGpuSlice()
    }
  }
  builder.parts.clear()
}

function chuteGeometry(centerZ, width = 5.2) {
  const verts = [], indices = [], nx = 24
  for (let j = 0; j <= 2; j++) {
    const z = centerZ - width / 2 + width * j / 2
    for (let i = 0; i <= nx; i++) {
      const u = i / nx, x = -3.4 + u * 13
      const y = 15.6 - 5.3 * u - 1.25 * Math.sin(u * Math.PI * 0.82) + (u > 0.88 ? (u - 0.88) * 7 : 0)
      verts.push(x, y, z)
    }
  }
  const row = nx + 1
  for (let j = 0; j < 2; j++) for (let i = 0; i < nx; i++) {
    const a = j * row + i, b = a + row
    indices.push(a, a + 1, b, a + 1, b + 1, b)
  }
  const geo = new THREE.BufferGeometry()
  geo.setAttribute('position', new THREE.Float32BufferAttribute(verts, 3))
  geo.setIndex(indices); geo.computeVertexNormals()
  return geo
}

function curvedPipe(points, radius, material) {
  const curve = new THREE.CatmullRomCurve3(points.map(p => new THREE.Vector3(...p)))
  return new THREE.Mesh(new THREE.TubeGeometry(curve, 28, radius, 7, false), material)
}

export async function build(opts = {}) {
  let sliceStarted = performance.now()
  const yieldBuildSlice = async () => { opts.onBuildSlice?.(performance.now() - sliceStarted); await yieldLowGpuSlice(); sliceStarted = performance.now() }
  const g = new THREE.Group()
  g.name = opts.id || meta.type
  g.userData.size = meta.size
  g.userData.labelAnchor = new THREE.Vector3(0, 17.4, -25)
  g.userData.equip = []
  const pb = new PartBuilder()

  // Solid gravity profile, extruded across the full Z axis. The face is the selectable X ray shell.
  const profile = new THREE.Shape()
  profile.moveTo(-10.5, 0); profile.lineTo(11.5, 0); profile.lineTo(7.1, 15.8)
  profile.lineTo(5.3, 15.8); profile.lineTo(2.6, 8.2); profile.lineTo(-0.6, 15.8)
  profile.lineTo(-2.4, 15.8); profile.lineTo(-5.2, 8.2); profile.lineTo(-8.4, 15.8)
  profile.lineTo(-10.5, 15.8); profile.closePath()
  const shellMeshes = []
  for (const [z0, span] of [[-28, 16], [-12, 8], [-4, 8], [4, 8], [12, 16]]) {
    const shellGeo = new THREE.ExtrudeGeometry(profile, { depth: span, bevelEnabled: false, curveSegments: 8 })
    shellGeo.translate(0, 0, z0)
    const shell = new THREE.Mesh(shellGeo, M.concrete.clone())
    shell.name = '重力坝混凝土壳体'; shell.userData.shell = true
    shell.castShadow = shell.receiveShadow = true
    g.add(shell); shellMeshes.push(shell)
    if (opts.lowGpu) await yieldBuildSlice()
  }

  // Three independently legible WES overflow surfaces and flip buckets.
  for (const [i, z] of centers.entries()) {
    const chute = new THREE.Mesh(chuteGeometry(z), M.concreteLight.clone())
    chute.name = 'WES 溢流面 ' + (i + 1); chute.receiveShadow = true; chute.renderOrder = 1; g.add(chute)
    pb.boxC(0.3, 0.45, 5.5, 9.45, 8.25, z, M.concreteTop, 0, 0, -0.26)
    pb.boxC(0.55, 0.5, 5.55, 10.2, 7.92, z, M.concreteDark, 0, 0, 0.22)
    if (opts.lowGpu) await yieldBuildSlice()
  }
  // Upstream heel and downstream stepped stilling basin with training walls.
  pb.box(2.2, 1.0, 56, -9.8, 0, 0, M.concreteDark)
  pb.box(15, 0.65, 26, 12.8, 0, 0, M.concreteDark)
  for (let s = -1; s <= 1; s += 2) {
    pb.box(13, 1.45, 0.55, 12.2, 0.65, s * 13.1, M.concrete)
    for (let i = 0; i < 5; i++) pb.box(1.15, 0.28, 25, 5 + i * 1.8, i % 2 ? 0.25 : 0.48, 0, M.concreteLight)
    if (opts.lowGpu) await yieldBuildSlice()
  }
  // Crest road, parapets, railings, light columns and bridge piers.
  pb.box(0.7, 0.7, 56, -4.8, 15.8, 0, M.asphalt)
  pb.box(0.22, 0.55, 56, -5.15, 16.05, -27.4, M.concreteLight)
  pb.box(0.22, 0.55, 56, -5.15, 16.05, 27.4, M.concreteLight)
  for (const z of [-27, -18, -9, 0, 9, 18, 27]) {
    pb.box(0.12, 0.72, 0.12, -4.8, 16.45, z, M.metal)
    pb.cyl(0.055, 0.09, -4.8, 17.0, z, M.yellow, 10)
    pb.box(0.8, 0.2, 0.55, 7.6, 15.8, z, M.concreteDark)
  }
  // Cutaway-compatible inspection gallery and four seepage/inverted-plumb instruments.
  const galleryMat = new THREE.MeshStandardMaterial({ color: P.darkGray, roughness: 0.82, side: THREE.DoubleSide })
  const gallery = new THREE.Mesh(new THREE.TorusGeometry(1, 0.17, 8, 56, Math.PI * 1.35), galleryMat)
  gallery.rotation.y = Math.PI / 2
  gallery.position.set(-2.2, 6.4, 0)
  gallery.scale.set(1, 1.55, 1)
  gallery.name = '坝内排水廊道'
  gallery.userData.noPick = true
  g.add(gallery)
  pb.boxC(2.5, 0.24, 0.65, -2.2, 7.2, 0, M.grating)
  const instruments = []
  for (let i = 0; i < 4; i++) {
    const z = -18 + i * 12
    const tube = new THREE.Mesh(new THREE.CylinderGeometry(0.07, 0.07, 8.2, 10), M.pipeYellow.clone())
    tube.position.set(-0.5, 7.6, z); tube.name = '渗压计测管 ' + (i + 1); tube.userData.noPick = true; g.add(tube)
    const head = new THREE.Mesh(new THREE.SphereGeometry(0.2, 10, 8), M.cyan)
    head.position.set(-0.5, 11.9, z); head.name = '倒垂线仪器 ' + (i + 1); g.add(head)
    instruments.push(head)
  }
  // Crest stone sign using the shared text texture helper.
  pb.box(2.8, 0.85, 0.28, -4.4, 16.05, -25.6, M.navy)
  if (opts.lowGpu) await buildPartsSliced(pb, g, opts.onBuildSlice); else pb.build(g)
  const signTex = textTexture('青岚水库大坝', { w: 512, h: 128, color: '#e0f2fe', bg: '#0d1f3a', font: 'bold 54px sans-serif' })
  const sign = new THREE.Mesh(new THREE.PlaneGeometry(2.55, 0.63), new THREE.MeshBasicMaterial({ map: signTex, transparent: true }))
  sign.position.set(-4.18, 16.48, -25.44); sign.name = '坝名石碑'; g.add(sign)

  const setXray = enabled => shellMeshes.forEach(shell => {
    shell.material.transparent = enabled; shell.material.opacity = enabled ? 0.2 : 1
    shell.material.depthWrite = !enabled
  })
  setXray(!!opts.xray)
  function updateState(state = {}) {
    const enabled = !!state.xray
    setXray(enabled)
    instruments.forEach(m => { m.visible = enabled || state.showInstruments !== false })
  }
  g.userData.updateState = updateState
  g.userData.animate = () => {}
  instruments.forEach((object, i) => g.userData.equip.push({ key: 'seepage-' + (i + 1), category: '坝体监测', object, label: ['左岸坝段渗压计', '左中坝段渗压计', '右中坝段渗压计', '右岸坝段渗压计'][i] }))
  updateState(opts.state || {})
  return g
}
