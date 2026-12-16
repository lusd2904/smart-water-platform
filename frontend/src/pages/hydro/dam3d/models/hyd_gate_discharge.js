import * as THREE from 'three'
import { P } from '../../../wwtp/twin3d/core/palette.js'
import { M } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../../wwtp/twin3d/core/builder.js'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'

export const meta = { type: 'hyd_gate_discharge', name: '弧形闸门与泄洪', size: { w: 20, d: 34, h: 22 }, refs: ['hyd_dam_spillway'] }
const BAY_Z = [-8, 0, 8]
const LOW_GPU_TRIANGLE_BUDGET = 20000
const clamp = (v, a, b) => Math.max(a, Math.min(b, v))
const yieldLowGpuSlice = () => new Promise(resolve => window.setTimeout(resolve, 0))

async function buildPartsSliced(builder, group, onBuildSlice) {
  for (const [material, parts] of builder.parts) {
    for (let start = 0; start < parts.length; start += 16) {
      const sliceStarted = performance.now()
      const chunk = parts.slice(start, start + 16), geometry = mergeGeometries(chunk, false)
      const mesh = new THREE.Mesh(geometry, material.clone())
      mesh.castShadow = !material.transparent; mesh.receiveShadow = !material.transparent; group.add(mesh)
      chunk.forEach(part => part.dispose())
      onBuildSlice?.(performance.now() - sliceStarted)
      await yieldLowGpuSlice()
    }
  }
  builder.parts.clear()
}

function curtainGeometry(z, width = 5.1, lowGpu = false) {
  const verts = [], uv = [], indices = [], rows = lowGpu ? 9 : 18, cols = lowGpu ? 2 : 4
  for (let j = 0; j <= rows; j++) {
    const t = j / rows
    for (let i = 0; i <= cols; i++) {
      const u = i / cols
      const x = -1.3 + t * 11.6
      const y = 14.5 - t * 6.1 - 1.05 * Math.sin(t * Math.PI * 0.82) + Math.sin(t * 26 + u * 8) * 0.075
      verts.push(x, y, z - width / 2 + width * u)
      uv.push(u * 2, t * 4)
    }
  }
  for (let j = 0; j < rows; j++) for (let i = 0; i < cols; i++) {
    const a = j * (cols + 1) + i, b = a + cols + 1
    indices.push(a, b, a + 1, b, b + 1, a + 1)
  }
  const geo = new THREE.BufferGeometry()
  geo.setAttribute('position', new THREE.Float32BufferAttribute(verts, 3))
  geo.setAttribute('uv', new THREE.Float32BufferAttribute(uv, 2))
  geo.setIndex(indices); geo.computeVertexNormals()
  return geo
}

function radialGateGeometry(radius = 3.25, width = 5.05, lowGpu = false) {
  const positions = [], indices = [], rows = lowGpu ? 12 : 20
  for (let layer = 0; layer < 2; layer++) {
    const r = radius - layer * 0.16
    for (let row = 0; row <= rows; row++) {
      const a = row / rows * 1.05
      const x = r * (1 - Math.cos(a)), y = -r * Math.sin(a)
      positions.push(x, y, -width / 2, x, y, width / 2)
    }
  }
  const rowVerts = (rows + 1) * 2
  for (let layer = 0; layer < 2; layer++) for (let row = 0; row < rows; row++) {
    const a = layer * rowVerts + row * 2, b = a + 2
    indices.push(a, b, a + 1, b, b + 1, a + 1)
  }
  const geo = new THREE.BufferGeometry()
  geo.setAttribute('position', new THREE.Float32BufferAttribute(positions, 3)); geo.setIndex(indices); geo.computeVertexNormals()
  return geo
}

function betweenCylinder(a, b, radius, material, radialSegments = 10) {
  const start = new THREE.Vector3(...a), end = new THREE.Vector3(...b), delta = end.clone().sub(start)
  const mesh = new THREE.Mesh(new THREE.CylinderGeometry(radius, radius, delta.length(), radialSegments), material)
  mesh.position.copy(start).add(end).multiplyScalar(0.5); mesh.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), delta.normalize())
  return mesh
}

function makeFlowMaterial(lowGpu = false) {
  if (lowGpu) {
    const material = new THREE.MeshLambertMaterial({ color: P.effluentHi, transparent: true, opacity: 0.25, side: THREE.DoubleSide, depthWrite: false, emissive: 0x08799d, emissiveIntensity: 0.3 })
    material.uniforms = { time: { value: 0 }, intensity: { value: 0 } }
    return material
  }
  return new THREE.ShaderMaterial({
    transparent: true, depthWrite: false, side: THREE.DoubleSide,
    uniforms: { time: { value: 0 }, intensity: { value: 0 }, tint: { value: new THREE.Color(P.effluentHi) } },
    vertexShader: 'varying vec2 vUv; void main(){ vUv=uv; gl_Position=projectionMatrix*modelViewMatrix*vec4(position,1.0); }',
    fragmentShader: 'uniform float time; uniform float intensity; uniform vec3 tint; varying vec2 vUv; void main(){ float bands=0.45+0.35*sin(vUv.y*72.0-time*8.0+sin(vUv.x*24.0)); float streak=smoothstep(0.55,0.96,sin(vUv.x*18.0+vUv.y*41.0-time*5.0)); float a=(0.12+bands*0.28+streak*0.34)*intensity; gl_FragColor=vec4(mix(tint,vec3(1.0),streak*0.75),a); }',
  })
}

export async function build(opts = {}) {
  const lowGpu = !!opts.lowGpu
  let sliceStarted = performance.now()
  const yieldBuildSlice = async () => { opts.onBuildSlice?.(performance.now() - sliceStarted); await yieldLowGpuSlice(); sliceStarted = performance.now() }
  const g = new THREE.Group()
  g.name = opts.id || meta.type
  g.userData.size = meta.size
  g.userData.labelAnchor = new THREE.Vector3(0, 20.5, 0)
  g.userData.equip = []
  const pb = new PartBuilder()

  // Four bridge piers set the three clear bays at the same Z stations as the dam spillway.
  for (const z of [-12, -4, 4, 12]) {
    pb.box(3.0, 16.2, 1.05, -2.5, 0, z, M.concrete)
    pb.box(4.2, 0.55, 1.3, -2.5, 15.7, z, M.concreteLight)
  }
  pb.box(2.2, 0.75, 28, -2.5, 16.0, 0, M.concreteDark)
  // Hoist gantry and motor house.
  for (const z of [-12.5, 12.5]) pb.box(0.65, 3.4, 0.65, -2.5, 16.65, z, M.steel)
  pb.boxC(0.55, 0.35, 26, -2.5, 20.05, 0, M.steel)
  pb.box(5.8, 2.5, 8.5, -5.1, 17.0, 0, M.wallPanel)
  for (let y = 16.1; y <= 17.8; y += 0.34) pb.box(0.08, 0.075, 7.9, -2.16, y, 0, M.steel)
  for (const z of [-3.9, 3.9]) pb.box(0.08, 1.7, 0.08, -2.16, 17.0, z, M.steel)
  pb.box(5.3, 0.12, 0.14, -5.1, 19.34, 0, M.steel)
  const roof = new THREE.Mesh(new THREE.BoxGeometry(6.05, 0.3, 8.75), M.roof.clone())
  roof.position.set(-5.1, 19.65, 0); roof.name = '启闭机房屋顶'; roof.userData.roof = true; roof.castShadow = true; g.add(roof)
  pb.boxC(5.82, 0.12, 8.52, -5.1, 17.1, 0, M.concreteDark)
  if (lowGpu) await yieldBuildSlice()

  const gates = [], drums = [], hoistRopes = [], flowMeshes = [], flowMaterial = makeFlowMaterial(lowGpu)
  const pivots = []
  for (const [i, z] of BAY_Z.entries()) {
    const pivot = new THREE.Group()
    pivot.name = ['左孔', '中孔', '右孔'][i] + '工作闸门'
    pivot.position.set(-1.45, 15.8, z)
    const leafMaterial = M.steel.clone(); leafMaterial.side = THREE.DoubleSide
    const leaf = new THREE.Mesh(radialGateGeometry(3.25, 5.05, lowGpu), leafMaterial)
    leaf.castShadow = true; leaf.name = pivot.name + '门叶'
    pivot.add(leaf); g.add(pivot)
    const hinge = new THREE.Mesh(new THREE.CylinderGeometry(0.2, 0.2, 5.35, 16), M.chrome)
    hinge.rotation.x = Math.PI / 2; hinge.position.set(-0.12, 0, 0); pivot.add(hinge)
    const seals = []
    for (const side of [-1, 1]) {
      const seal = new THREE.Mesh(new THREE.BoxGeometry(0.12, 3.35, 0.16), M.rubber)
      seal.position.set(0.25, -1.5, side * 2.52); seal.rotation.z = -0.36; pivot.add(seal); seals.push(seal)
    }
    // Deep welded box girders and transverse stiffeners on the dry side of the curved skin.
    for (const y of [-0.5, -1.45, -2.35]) {
      pivot.add(betweenCylinder([0.16, y, -2.52], [0.16, y, 2.52], 0.16, M.steel, 10))
      pivot.add(betweenCylinder([0.27, y + 0.19, -2.52], [0.27, y + 0.19, 2.52], 0.045, M.chrome, 8))
    }
    for (const z of [-1.68, 0, 1.68]) {
      pivot.add(betweenCylinder([0.13, -0.2, z], [0.13, -2.85, z], 0.12, M.steel, 8))
      pivot.add(betweenCylinder([0.14, -0.55, z - 0.5], [0.14, -1.55, z + 0.5], 0.07, M.chrome, 8))
      pivot.add(betweenCylinder([0.14, -1.55, z - 0.5], [0.14, -0.55, z + 0.5], 0.07, M.chrome, 8))
    }
    for (const side of [-1, 1]) {
      const zSide = side * 2.2
      // Hydraulic cylinder barrel, polished piston rod, and pinned ear clevises.
      pivot.add(betweenCylinder([-0.45, 2.8, zSide], [0.22, 0.82, zSide], 0.22, M.steelBlue, lowGpu ? 8 : 12))
      pivot.add(betweenCylinder([0.22, 0.82, zSide], [0.62, -0.38, zSide], 0.095, M.chrome, lowGpu ? 8 : 12))
      const clevis = new THREE.Mesh(new THREE.CylinderGeometry(0.16, 0.16, 0.34, lowGpu ? 8 : 12), M.stainless)
      clevis.rotation.x = Math.PI / 2; clevis.position.set(0.62, -0.38, zSide); pivot.add(clevis)
      const hose = new THREE.Mesh(new THREE.TubeGeometry(new THREE.CatmullRomCurve3([new THREE.Vector3(-0.42, 2.8, zSide), new THREE.Vector3(-0.82, 2.95, zSide), new THREE.Vector3(-0.95, 2.2, zSide)]), lowGpu ? 6 : 12, 0.045, lowGpu ? 5 : 7, false), M.rubber)
      pivot.add(hose)
      pivot.add(betweenCylinder([-0.08, -0.1, zSide], [1.15, -2.35, zSide], 0.12, M.steel, 10))
      pivot.add(betweenCylinder([-0.25, 0.1, side * 2.75], [0.35, -1.75, side * 2.75], 0.18, M.stainless, 12))
      pivot.add(betweenCylinder([0.18, -0.6, side * 2.75], [0.34, -1.7, side * 2.75], 0.085, M.chrome, 10))
      const trunnion = new THREE.Mesh(new THREE.CylinderGeometry(0.3, 0.3, 0.45, 16), M.chrome)
      trunnion.rotation.x = Math.PI / 2; trunnion.position.set(-0.12, 0, side * 2.7); pivot.add(trunnion)
      const bearing = new THREE.Mesh(new THREE.CylinderGeometry(0.48, 0.48, 0.52, 16), M.steel)
      bearing.rotation.x = Math.PI / 2; bearing.position.set(-0.12, 0, side * 3.0); pivot.add(bearing)
      const anchor = new THREE.Mesh(new THREE.BoxGeometry(0.95, 1.25, 0.62), M.concreteTop)
      anchor.position.set(-1.55, 0.08, side * 3.05); g.add(anchor)
    }
    gates.push({ pivot, leaf, seals }); pivots.push(pivot)
    g.userData.equip.push({ key: 'gate-' + (i + 1), category: '工作闸门', object: leaf, label: ['左孔工作闸门', '中孔工作闸门', '右孔工作闸门'][i] })

    const drum = new THREE.Mesh(new THREE.CylinderGeometry(0.42, 0.42, 1.65, 20), M.steel)
    drum.rotation.x = Math.PI / 2; drum.position.set(-5.1, 19.0, z); drum.name = '卷扬鼓轮 ' + (i + 1); g.add(drum); drums.push(drum)
    const ropeMat = M.chrome
    const bayRopes = []
    for (const dz of [-1.6, 1.6]) {
      const rope = new THREE.Mesh(new THREE.CylinderGeometry(0.035, 0.035, 5.5, 8), ropeMat)
      rope.position.set(-2.8, 17.2, z + dz); rope.name = '钢丝绳'; g.add(rope)
      bayRopes.push(rope)
    }
    hoistRopes.push(bayRopes)
    for (const dz of [-1.6, 1.6]) {
      const sheave = new THREE.Mesh(new THREE.CylinderGeometry(0.19, 0.19, 0.18, 14), M.steel)
      sheave.rotation.x = Math.PI / 2; sheave.position.set(-2.8, 19.05, z + dz); sheave.name = '启闭滑轮'; g.add(sheave)
    }
    const curtain = new THREE.Mesh(curtainGeometry(z, 5.1, lowGpu), flowMaterial)
    curtain.name = '泄洪水幕 ' + (i + 1); curtain.visible = false; curtain.userData.noPick = true; g.add(curtain); flowMeshes.push(curtain)
    if (lowGpu) await yieldBuildSlice()
  }

  const particleCount = lowGpu ? 48 : 144
  const particleGeo = lowGpu ? new THREE.BufferGeometry() : new THREE.SphereGeometry(0.14, 7, 5)
  if (lowGpu) particleGeo.setAttribute('position', new THREE.BufferAttribute(new Float32Array(particleCount * 3), 3))
  const particleMat = lowGpu
    ? new THREE.PointsMaterial({ color: P.foam, size: 0.14, transparent: true, opacity: 0.72, depthWrite: false })
    : new THREE.MeshBasicMaterial({ color: P.foam, transparent: true, opacity: 0.66, depthWrite: false })
  const spray = lowGpu ? new THREE.Points(particleGeo, particleMat) : new THREE.InstancedMesh(particleGeo, particleMat, particleCount)
  spray.name = '消力池水雾粒子'; spray.userData.noPick = true; spray.frustumCulled = false; spray.visible = false; g.add(spray)
  const seed = (i, salt) => ((i * 9301 + salt * 49297) % 233280) / 233280
  const particleData = Array.from({ length: particleCount }, (_, i) => ({
    x: 7.5 + seed(i, 2) * 12, z: (seed(i, 3) - 0.5) * 22,
    phase: seed(i, 5) * Math.PI * 2, speed: 0.65 + seed(i, 7) * 1.5,
    drift: (seed(i, 11) - 0.5) * 1.3,
  }))
  const matrix = new THREE.Matrix4(), pos = new THREE.Vector3(), quat = new THREE.Quaternion(), scale = new THREE.Vector3()
  let openings = [0, 0, 0]

  function updateState(state = {}) {
    const source = state.openings ?? state.openingPct
    if (Array.isArray(source)) openings = BAY_Z.map((_, i) => clamp(Number(source[i] || 0) > 1 ? Number(source[i]) / 100 : Number(source[i] || 0), 0, 1))
    else if (source !== undefined) openings = BAY_Z.map(() => clamp(Number(source) > 1 ? Number(source) / 100 : Number(source), 0, 1))
    openings.forEach((v, i) => {
      gates[i].pivot.rotation.z = -v * 0.64
      gates[i].pivot.position.y = 15.8 + v * 0.35
      drums[i].rotation.z = v * 5.5
      hoistRopes[i].forEach((rope, side) => {
        const length = 4.2 + v * 1.5
        rope.scale.y = length / 5.5
        rope.position.y = 18.6 - length / 2 + v * 0.6
        rope.position.z = BAY_Z[i] + (side ? 1.6 : -1.6)
      })
      flowMeshes[i].visible = v > 0.005
      flowMeshes[i].scale.y = 0.28 + v * 0.72
      flowMeshes[i].position.y = -4.8 * (1 - v)
    })
    const total = openings.reduce((a, b) => a + b, 0)
    const outflow = Math.max(0, Number(state.outflow ?? total * 420))
    const intensity = clamp(Math.max(total / 1.35, outflow / 1100), 0, 1)
    flowMaterial.uniforms.intensity.value = intensity
    if (lowGpu) flowMaterial.opacity = 0.16 + intensity * 0.58
    spray.visible = total > 0.005 || outflow > 2
    spray.userData.activeCount = Math.round(particleCount * clamp(Math.max(total / 2.4, outflow / 1800), 0, 1))
    spray.userData.flowFactor = clamp(Math.max(total / 2.2, outflow / 1500), 0, 1)
  }
  function animate(t = 0, dt = 0) {
    flowMaterial.uniforms.time.value = t
    const active = spray.userData.activeCount || 0, force = spray.userData.flowFactor || 0
    if (lowGpu) {
      const positions = spray.geometry.attributes.position
      for (let i = 0; i < particleCount; i++) {
        const p = particleData[i], phase = (t * p.speed + p.phase) % (Math.PI * 2)
        const rise = i < active ? Math.max(0, Math.sin(phase)) * (1.2 + force * 4.2) : 0
        positions.setXYZ(i, p.x + Math.sin(t * 2 + p.phase) * p.drift, 0.18 + rise, p.z + Math.cos(t * 1.4 + p.phase) * 0.35)
      }
      positions.needsUpdate = true
      spray.geometry.setDrawRange(0, active)
      return
    }
    for (let i = 0; i < particleCount; i++) {
      const p = particleData[i], enabled = i < active
      const phase = (t * p.speed + p.phase) % (Math.PI * 2)
      const rise = enabled ? Math.max(0, Math.sin(phase)) * (1.2 + force * 4.2) : 0
      pos.set(p.x + Math.sin(t * 2 + p.phase) * p.drift, 0.18 + rise, p.z + Math.cos(t * 1.4 + p.phase) * 0.35)
      const size = enabled ? 0.3 + force * 0.8 + Math.sin(phase) * 0.18 : 0
      scale.setScalar(Math.max(0, size)); matrix.compose(pos, quat, scale); spray.setMatrixAt(i, matrix)
    }
    spray.instanceMatrix.needsUpdate = true
  }
  if (lowGpu) await buildPartsSliced(pb, g, opts.onBuildSlice); else pb.build(g)
  g.userData.updateState = updateState
  g.userData.animate = animate
  updateState(opts.state || {})
  return g
}
