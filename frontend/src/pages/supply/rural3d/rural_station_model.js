import * as THREE from 'three'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'

export const meta = {
  type: 'rural_station', name: '一体化农村供水水站',
  refs: ['混凝缓冲、多介质过滤、超滤、紫外消毒及变频恒压供水。'],
  size: { w: 42, d: 32, h: 12 },
}
const material = (color, extra = {}) => new THREE.MeshStandardMaterial({ color, roughness: 0.43, metalness: 0.42, ...extra })
const batch = (group, draw, flags = {}) => { const p = new PartBuilder(); draw(p); p.build(group, { cloneMaterials: false }); group.traverse(node => Object.assign(node.userData, flags)); return group }
function instance(group, name, geometry, mat, positions) {
  const mesh = new THREE.InstancedMesh(geometry, mat, positions.length), dummy = new THREE.Object3D()
  positions.forEach(([x, y, z, height = 1], index) => { dummy.position.set(x, y, z); dummy.scale.set(1, height, 1); dummy.updateMatrix(); mesh.setMatrixAt(index, dummy.matrix) }); mesh.name = name; group.add(mesh); return mesh
}

export function build(opts = {}) {
  const station = opts.station || opts, initial = opts.state || station
  const state = {
    status: initial.status || 'missing', pressMPa: initial.pressMPa, pressQuality: initial.pressQuality || 'missing',
    cl: initial.cl, clQuality: initial.clQuality || 'missing', turb: initial.turb, turbQuality: initial.turbQuality || 'missing',
    flowM3h: initial.flowM3h, flowQuality: initial.flowQuality || 'missing', isMulti: initial.isMulti ?? station.kind === '联村水站',
  }
  const multi = opts.kind === '联村水站' || state.isMulti, root = new THREE.Group(); root.name = opts.id || station.id || meta.type
  root.userData.size = meta.size; root.userData.labelAnchor = new THREE.Vector3(0, 5.4, 0)
  const mats = {
    concrete: material(0x6e8594, { roughness: 0.95, metalness: 0 }), steel: material(0xadc5d0, { metalness: 0.82 }),
    dark: material(0x243c4e), blue: material(0x267da3), membrane: material(0xd9e5db, { roughness: 0.68, metalness: 0.1 }),
    gravel: material(0xa99a74, { roughness: 0.96, metalness: 0 }), carbon: material(0x405867, { roughness: 1, metalness: 0 }), sand: material(0xced2b7, { roughness: 1, metalness: 0 }),
    ivory: material(0xc3d4db), pv: material(0x163d70, { emissive: 0x0b1f39, metalness: 0.6 }),
    shell: material(0x73accc, { transparent: true, opacity: opts.shellAlpha ?? 0.45, side: THREE.DoubleSide, depthWrite: false }),
    water: material(0x5fcbd6, { transparent: true, opacity: 0.28, depthWrite: false }),
    rawWater: material(0x5fcbd6, { transparent: true, opacity: 0.42, depthWrite: false }),
    outlet: material(0x48cddc, { emissive: 0x208fbc, emissiveIntensity: 0.35 }),
    quartz: material(0xb1c7ff, { transparent: true, opacity: 0.19, side: THREE.DoubleSide, depthWrite: false, roughness: 0.08, metalness: 0 }),
    uv: material(0x9977ff, { emissive: 0x593dff, emissiveIntensity: 1.5 }),
    signal: material(0x42daab, { emissive: 0x42daab, emissiveIntensity: 0.7 }),
    hill: material(0x153a4f, { roughness: 1, metalness: 0 }), pine: material(0x164250, { roughness: 1, metalness: 0 }),
    soil: material(0x22374a, { roughness: 1, metalness: 0 }), foliage: material(0x1b4f5b, { roughness: 1, metalness: 0 }), stream: material(0x4eabc0, { roughness: 0.18, metalness: 0.05, transparent: true, opacity: 0.84 }),
    wall: material(0xe7e2d2, { roughness: 0.9, metalness: 0 }), roof: material(0x343b3b, { roughness: 0.84, metalness: 0 }),
    pipe: material(0x5c7278, { roughness: 0.62, metalness: 0.4 }),
  }
  const resources = new Set(Object.values(mats)), equip = [], animatedWater = [], rotors = [], gauges = [], lamps = {}
  let stormLevel = 0, rawWater, streamWater
  let disposed = false, shellAlpha = opts.shellAlpha ?? 0.45, roofCut = false, screen
  const stopped = () => state.status !== 'running' || state.pressQuality !== 'good' || state.flowQuality !== 'good'
  const stages = [
    { name: '江南山村、溪流取水与站区外围', build: () => {
      const group = new THREE.Group(); group.name = 'jiangnan-village-watershed-and-intake'
      const hills = new THREE.Group(); hills.name = 'sculpted-jiangnan-terrain'
      const terrainGeometry = new THREE.PlaneGeometry(58, 46, 36, 28); terrainGeometry.rotateX(-Math.PI / 2)
      const terrainPositions = terrainGeometry.attributes.position
      const terrainHeight = (x, z) => {
        const rear = THREE.MathUtils.clamp((-z - 3) / 22, 0, 1)
        const relief = Math.max(0, Math.sin((x + 27) * .19) * .45 + Math.cos(x * .11 - 1.2) * .42 + .32)
        const stationFlat = THREE.MathUtils.smoothstep(Math.max(Math.abs(x) / 8, Math.abs(z - 1) / 7), .72, 1)
        const creek = x < -8 ? THREE.MathUtils.smoothstep(Math.abs(z + 8), 1.2, 3.4) : 1
        return rear * relief * 8.2 * stationFlat * creek
      }
      for (let i = 0; i < terrainPositions.count; i++) {
        const x = terrainPositions.getX(i), z = terrainPositions.getZ(i)
        terrainPositions.setY(i, terrainHeight(x, z))
      }
      terrainGeometry.computeVertexNormals()
      const terrain = new THREE.Mesh(terrainGeometry, mats.hill); terrain.name = '平滑山坡与站区台地'; terrain.receiveShadow = true; terrain.castShadow = true; hills.add(terrain)
      const skirtVertices = [], skirtIndices = [], edge = []
      for (let i = 0; i <= 36; i++) edge.push([-29 + i * 58 / 36, -23])
      for (let i = 1; i <= 28; i++) edge.push([29, -23 + i * 46 / 28])
      for (let i = 1; i <= 36; i++) edge.push([29 - i * 58 / 36, 23])
      for (let i = 1; i <= 28; i++) edge.push([-29, 23 - i * 46 / 28])
      edge.forEach(([x, z], i) => {
        skirtVertices.push(x, terrainHeight(x, z), z, x, -2.4, z)
        if (i) { const n = i * 2; skirtIndices.push(n - 2, n, n - 1, n, n + 1, n - 1) }
      })
      const skirtGeometry = new THREE.BufferGeometry()
      skirtGeometry.setAttribute('position', new THREE.Float32BufferAttribute(skirtVertices, 3)); skirtGeometry.setIndex(skirtIndices); skirtGeometry.computeVertexNormals()
      const skirt = new THREE.Mesh(skirtGeometry, mats.soil); skirt.name = '沿山势闭合岩土裙边'; hills.add(skirt)
      batch(hills, p => p.boxC(58, .2, 46, 0, -2.5, 0, mats.soil))
      const treePositions = []
      for (let i = 0; i < (opts.lowGpu ? 48 : 110); i++) { const x = -23 + ((i * 37) % 470) / 10, z = -22 + ((i * 29) % 95) / 10, height = 0.7 + ((i * 13) % 9) / 10, ground = terrainHeight(x, z); if (Math.abs(x) < 7 && z > -9) continue; treePositions.push([x, ground + height * 1.4, z, height]) }
      instance(hills, '江南山坡实例化林木', new THREE.ConeGeometry(0.6, 2.8, 7), mats.pine, treePositions)
      for (const [dx, dy, dz] of [[-.3, .4, .12], [.3, .65, -.12]]) instance(hills, '错落常绿树冠簇', new THREE.IcosahedronGeometry(.48, 1), mats.foliage, treePositions.filter((_, i) => i % 3 === 0).map(([x, y, z, h]) => [x + dx, y + dy * h, z + dz, h]))
      instance(hills, '常绿阔叶树冠', new THREE.IcosahedronGeometry(0.62, 0), mats.foliage, treePositions.map(([x, y, z, h]) => [x, y + h * 1.32, z, h]))
      group.add(hills)
      const streamCurve = new THREE.CatmullRomCurve3([[-29, -8], [-24, -8.3], [-19, -7.8], [-17, -7.5], [-12, -8], [-9, -7.5]].map(([x, z]) => new THREE.Vector3(x, .08, z)))
      const streamVertices = [], streamIndices = [], streamPoints = streamCurve.getPoints(opts.lowGpu ? 20 : 44)
      streamPoints.forEach((point, i) => {
        const tangent = streamCurve.getTangent(i / (streamPoints.length - 1)), length = Math.hypot(tangent.x, tangent.z)
        const dx = -tangent.z / length * .65, dz = tangent.x / length * .65
        streamVertices.push(point.x + dx, .08, point.z + dz, point.x - dx, .08, point.z - dz)
        if (i) { const n = i * 2; streamIndices.push(n - 2, n, n - 1, n, n + 1, n - 1) }
      })
      const streamGeometry = new THREE.BufferGeometry(); streamGeometry.setAttribute('position', new THREE.Float32BufferAttribute(streamVertices, 3)); streamGeometry.setIndex(streamIndices); streamGeometry.computeVertexNormals()
      const stream = new THREE.Mesh(streamGeometry, mats.stream); stream.name = '沿山脚凹槽蜿蜒溪流'; streamWater = stream; group.add(stream)
      const weir = new THREE.Group(); weir.name = '山溪取水堰'; group.add(weir)
      batch(weir, p => { p.boxC(3.1, 0.55, 0.45, -17, 0.42, -7.5, mats.concrete); p.boxC(0.25, 0.85, 0.65, -17.9, 0.62, -7.5, mats.steel); p.boxC(0.25, 0.85, 0.65, -16.1, 0.62, -7.5, mats.steel); p.cyl(0.15, 1.8, -17, 0.6, -7.5, mats.pipe, 12, 0, 0, Math.PI / 2) })
      batch(group, p => { p.cyl(0.11, 13.8, -10.5, 0.72, -7.5, mats.pipe, 12, 0, 0, Math.PI / 2); p.cyl(0.1, 6.2, -4.2, 0.72, -7.5, mats.blue, 12) })
      const village = new THREE.Group(); village.name = '白墙黛瓦村落与输水支管'
      for (let i = 0; i < 7; i++) { const x = 12 + (i % 4) * 3.2, z = 7 + Math.floor(i / 4) * 3.7, w = 2.15 + (i % 3) * 0.35, h = 1.8 + (i % 2) * 0.35
        batch(village, p => { p.boxC(w, h, 1.55, x, h / 2, z, mats.wall); p.add(new THREE.ConeGeometry(w * 0.78, 0.82, 4), mats.roof, x, h + 0.36, z, 0, Math.PI / 4, 0); p.boxC(w + .24, .12, 1.85, x, h + .08, z, mats.dark); p.boxC(.42, .82, .07, x - 0.45, 0.42, z + .79, mats.dark); p.boxC(.5, .055, .08, x - .45, .84, z + .8, mats.steel); p.boxC(.045, .72, .08, x - .45, .42, z + .8, mats.steel); p.boxC(.35, .42, .07, x + .42, 0.95, z + .79, mats.blue); p.boxC(.42, .05, .09, x + .42, 1.2, z + .8, mats.steel) })
      }
      batch(village, p => { p.cyl(0.09, 21, 9.5, 0.42, 10.5, mats.blue, 10, 0, 0, Math.PI / 2); p.cyl(0.08, 11, 1.2, 0.42, 10.5, mats.blue, 10); for (let i = 0; i < 7; i++) p.boxC(2.6, .08, 1.2, 12.8 + (i % 4) * 3.2, .06, 10.9 + Math.floor(i / 4) * 3.7, mats.concrete) }); group.add(village)
      const tower = new THREE.Group(); tower.name = '立式高位清水塔与水位标尺'; group.add(tower)
      batch(tower, p => { p.boxC(2.1, .48, 2.1, 9.2, .24, 2.7, mats.concrete); for (const [x, z] of [[8.7, 2.2], [9.7, 2.2], [8.7, 3.2], [9.7, 3.2]]) { p.boxC(.48, .34, .48, x, .43, z, mats.concrete); p.boxC(.12, 4, .12, x, 2.6, z, mats.steel) }; p.cyl(0.58, 3.6, 9.2, 5.8, 2.7, mats.steel, 20); p.cyl(0.68, 0.16, 9.2, 7.6, 2.7, mats.blue, 20); p.cyl(0.64, 0.12, 9.2, 4, 2.7, mats.steel, 20); p.cyl(0.07, 3.9, 8.65, 5.8, 2.7, mats.ivory, 8); for (let y = 4.2; y < 7.5; y += 0.33) p.boxC(0.2, 0.035, 0.025, 8.52, y, 2.65, mats.dark); p.cyl(0.075, 5.1, 4.4, 0.45, 2.7, mats.pipe, 10) })
      return group
    } },
    { name: '站台与原水混合缓冲罐', build: () => {
      const group = new THREE.Group(); group.name = 'platform-and-raw-water-buffer'
      batch(group, p => { p.boxC(11.3, 0.26, 7.1, 0, 0, 0, mats.concrete); p.boxC(10.8, 0.12, 6.6, 0, 0.2, 0, mats.concrete); p.cyl(0.11, 1.3, -5.15, 1.1, 0, mats.blue, 12, 0, 0, Math.PI / 2); p.cyl(0.86, 0.12, -4.05, 0.42, 0, mats.steel, 24); p.cyl(0.78, 0.08, -4.05, 2.65, 0, mats.steel, 24) })
      const raw = new THREE.Group(); raw.name = 'raw-water-xray-enclosure'; group.add(raw)
      batch(raw, p => { p.add(new THREE.CylinderGeometry(0.83, 0.83, 2.15, 24, 1, true), mats.shell, -4.05, 1.52, 0) }, { shell: true, enclosure: true, roof: true })
      batch(group, p => { p.cyl(0.045, 1.45, -4.05, 1.6, 0, mats.steel, 10); p.boxC(0.38, 0.3, 0.38, -4.05, 2.8, 0, mats.blue); p.boxC(0.9, 0.04, 0.14, -4.05, 0.96, 0, mats.steel); p.boxC(0.14, 0.04, 0.9, -4.05, 0.96, 0, mats.steel) })
      rawWater = new THREE.Mesh(new THREE.CylinderGeometry(0.76, 0.76, 0.03, 24), mats.rawWater); rawWater.position.set(-4.05, 1.8, 0); rawWater.userData.baseY = 1.8; rawWater.visible = false; group.add(rawWater); animatedWater.push(rawWater)
      return group
    } },
    { name: '多介质与超滤一体化压力罐', build: () => {
      const group = new THREE.Group(); group.name = 'multimedia-and-ultrafiltration-vessels'
      const centers = multi ? [-1.75, 0.55] : [-1.4, 0.65], radius = multi ? 0.93 : 0.83, filters = []
      for (const [i, x] of centers.entries()) {
        const vessel = new THREE.Group(); vessel.name = i === 0 ? '多介质过滤压力罐' : '超滤膜丝压力罐'; group.add(vessel); filters.push(vessel)
        const shell = new THREE.Group(); shell.name = 'filter-xray-shell'; vessel.add(shell)
        batch(shell, p => { p.add(new THREE.CylinderGeometry(radius, radius, 2.8, 24, 1, true), mats.shell, x, 1.95, 0) }, { shell: true, enclosure: true, roof: true })
        const caps = new THREE.Group(); caps.name = 'removable-filter-caps-and-hoops'; vessel.add(caps)
        batch(caps, p => { for (const y of [0.56, 3.36]) p.cyl(radius, 0.12, x, y, 0, mats.steel, 24); for (const y of [0.82, 2.87]) p.add(new THREE.TorusGeometry(radius + 0.025, 0.035, 5, 24), mats.steel, x, y, 0, Math.PI / 2); p.cyl(0.19, 0.14, x, 3.5, 0, mats.steel, 12) }, { roof: true, enclosure: true })
        batch(vessel, p => {
          for (const z of [-0.55, 0.55]) for (const offset of [-0.5, 0.5]) p.boxC(0.075, 0.42, 0.075, x + offset, 0.42, z, mats.steel)
          // Blue sanitary foot and neck bands, bolted manway, and access gallery.
          for (const y of [0.72, 3.05]) { p.cyl(radius + 0.025, 0.13, x, y, 0, mats.blue, 24); p.add(new THREE.TorusGeometry(radius + 0.04, 0.022, 5, 24), mats.chrome || mats.steel, x, y + 0.09, 0, Math.PI / 2) }
          p.cyl(0.09, 1.25, x, 0.76, 0, mats.blue, 10, Math.PI / 2)
          p.boxC(2.35, 0.09, 1.45, x, 3.58, 0, mats.dark)
          for (const side of [-1, 1]) {
            p.boxC(0.08, 0.48, 0.08, x + side * 1.05, 3.82, -0.66, mats.steel)
            p.boxC(0.08, 0.48, 0.08, x + side * 1.05, 3.82, 0.66, mats.steel)
            p.boxC(1.08, 0.035, 0.035, x + side * 1.05, 4.05, 0, mats.steel)
          }
          for (let step = 0; step < 12; step++) p.boxC(0.045, 0.045, 0.48, x + 0.98, 0.3 + step * 0.27, 0, mats.chrome || mats.steel)
          p.boxC(0.045, 3.2, 0.045, x + 0.78, 1.7, 0, mats.steel); p.boxC(0.045, 3.2, 0.045, x + 1.18, 1.7, 0, mats.steel)
          // External siphon/backwash riser with a high vent and return drop.
          p.cyl(0.055, 2.55, x + radius + 0.23, 2, 0, mats.blue, 12)
          p.cyl(0.055, 0.78, x + radius + 0.59, 3.25, 0, mats.blue, 12, 0, 0, Math.PI / 2)
          p.cyl(0.055, 1.8, x + radius + 0.95, 2.32, 0, mats.blue, 12)
          p.cyl(0.12, 0.09, x, 3.65, 0, mats.chrome || mats.steel, 12)
        })
        // Gravity-filter internals, service gauge, and isolation valves remain inside the existing vessel envelope.
        if (i === 0) {
          const lamella = []
          for (let row = 0; row < 6; row++) for (let col = 0; col < 5; col++) lamella.push([x - 0.48 + col * 0.19, 2.25 + row * 0.12, -0.32 + col * 0.13])
          const lamellaMesh = instance(vessel, '斜管沉淀蜂窝组件', new THREE.CylinderGeometry(0.075, 0.075, 0.78, 6, 1, true), mats.ivory, lamella.map(([px, py, pz]) => [px, py, pz, 1, 1, 1]))
          lamellaMesh.rotation.z = Math.PI / 7
          batch(vessel, p => {
            p.cyl(0.13, 0.07, x + 0.69, 2.4, 0, mats.ivory, 12, 0, 0, Math.PI / 2)
            p.cyl(0.035, 0.2, x + 0.73, 2.4, 0, mats.dark, 6, 0, 0, Math.PI / 2)
            p.cyl(0.055, 0.38, x + 0.93, 2.4, 0, mats.blue, 8, 0, 0, Math.PI / 2)
            p.cyl(0.15, 0.075, x + 0.93, 2.61, 0, mats.steel, 12, 0, 0, Math.PI / 2)
            p.cyl(0.025, 0.12, x + 0.93, 2.61, 0, mats.dark, 6, Math.PI / 2)
          })
        }
        if (i === 0) {
          batch(vessel, p => { for (const [j, mat] of [mats.gravel, mats.sand, mats.carbon].entries()) p.cyl(radius - 0.11, 0.36, x, 1.08 + j * 0.43, 0, mat, 24) })
          const pores = []; for (let k = 0; k < 44; k++) { const a = k * 2.4, r = Math.sqrt((k + 0.5) / 44) * (radius - 0.16); pores.push([x + Math.cos(a) * r, 2.18, Math.sin(a) * r]) }
          instance(vessel, 'activated-carbon-granules', new THREE.IcosahedronGeometry(0.075, 0), mats.carbon, pores)
        } else {
          const fibers = []; for (let k = 0; k < 87; k++) { const a = k * 2.399, r = Math.sqrt((k + 0.5) / 87) * (radius - 0.17); fibers.push([x + Math.cos(a) * r, 1.96, Math.sin(a) * r]) }
          instance(vessel, 'hollow-fiber-ultrafiltration-bundle', new THREE.CylinderGeometry(0.017, 0.017, 1.9, 5), mats.membrane, fibers)
          batch(vessel, p => { for (const y of [0.97, 2.94]) p.cyl(radius - 0.12, 0.12, x, y, 0, mats.blue, 20); for (const z of [-0.6, 0.6]) p.boxC(1.3, 0.055, 0.07, x, 2.78, z, mats.steel) })
        }
        const water = new THREE.Mesh(new THREE.CylinderGeometry(radius - 0.08, radius - 0.08, 0.025, 24), mats.water); water.position.set(x, 2.42, 0); water.userData.baseY = 2.42; water.visible = false; vessel.add(water); animatedWater.push(water)
      }
      batch(group, p => { p.cyl(0.09, 1.8, -2.7, 2.95, 0, mats.blue, 10, 0, 0, Math.PI / 2); p.cyl(0.09, 2.1, -0.35, 2.95, 0, mats.blue, 10, 0, 0, Math.PI / 2); p.cyl(0.09, 2, 1.1, 2, 0, mats.blue, 10); p.cyl(0.11, 2.5, -2.6, 2.94, 0, mats.steel, 10, 0, 0, Math.PI / 2); for (const x of [-2.6, -1.5, -0.4, 0.7, 1.8]) p.cyl(0.035, 0.28, x, 2.95, 0, mats.steel, 8); for (const x of [-4.5, -3.8, 3.7, 4.4]) { p.cyl(0.38, 0.1, x, 0.12, 0, mats.concrete, 12); p.cyl(0.08, 1.05, x, 0.66, 0, mats.steel, 8) }; p.cyl(0.1, 0.72, 4.5, 0.62, 2.4, mats.blue, 8, 0, 0, Math.PI / 2); p.cyl(0.14, 0.08, 4.5, 1.02, 2.4, mats.steel, 10, 0, 0, Math.PI / 2) })
      equip.push({ key: 'filter', category: '膜组器', object: filters[0] }); return group
    } },
    { name: '透明石英紫外消毒器与双变频恒压泵', build: () => {
      const group = new THREE.Group(); group.name = 'uv-and-variable-frequency-pumps'
      const uv = new THREE.Group(); uv.name = '紫外消毒器'; group.add(uv)
      batch(uv, p => { p.add(new THREE.CylinderGeometry(0.19, 0.19, 1.75, 24, 1, true), mats.quartz, 2.25, 1.6, 0, 0, 0, Math.PI / 2); p.cyl(0.052, 1.6, 2.25, 1.6, 0, mats.uv, 14, 0, 0, Math.PI / 2); for (const x of [1.34, 3.16]) { p.cyl(0.23, 0.12, x, 1.6, 0, mats.steel, 20, 0, 0, Math.PI / 2); p.boxC(0.1, 0.52, 0.44, x, 1.23, 0, mats.steel) } })
      equip.push({ key: 'uv', category: '紫外模块', object: uv })
      const pumps = new THREE.Group(); pumps.name = '双变频恒压加压泵'; group.add(pumps)
      batch(pumps, p => { for (const z of [-1.35, 1.35]) { p.boxC(1.85, 0.14, 0.72, 3.35, 0.45, z, mats.dark); p.cyl(0.27, 0.7, 3.2, 0.95, z, mats.blue, 16, 0, 0, Math.PI / 2); p.cyl(0.32, 0.25, 3.76, 0.95, z, mats.steel, 16, 0, 0, Math.PI / 2); p.cyl(0.1, 1.9, 3.5, 0.86, z, mats.blue, 12, 0, 0, Math.PI / 2); p.cyl(0.12, 2.7, 4.45, 0.86, 0, mats.outlet, 12, Math.PI / 2); p.cyl(0.08, 0.55, 3.85, 1.22, z, mats.steel, 8); p.cyl(0.16, 0.05, 3.85, 1.57, z, mats.ivory, 20, Math.PI / 2); p.cyl(0.2, 0.07, 4.08, 0.86, z, mats.steel, 16, 0, 0, Math.PI / 2); p.boxC(0.22, 0.25, 0.24, 4.08, 1.1, z, mats.blue); p.boxC(0.17, 0.05, 0.17, 4.08, 1.25, z, mats.signal) } p.cyl(0.12, 1.2, 5, 0.86, 0, mats.outlet, 12, 0, 0, Math.PI / 2) })
      for (const z of [-1.35, 1.35]) {
        const rotor = new THREE.Group(); rotor.position.set(2.8, 0.95, z); pumps.add(rotor)
        batch(rotor, p => { for (let k = 0; k < 4; k++) p.boxC(0.04, 0.36, 0.07, 0, 0, 0, mats.steel, k * Math.PI / 4) }); rotors.push(rotor)
        const needle = new THREE.Mesh(new THREE.BoxGeometry(0.012, 0.11, 0.016), mats.dark); const pivot = new THREE.Group(); pivot.position.set(3.85, 1.57, z + 0.034); needle.position.y = 0.035; pivot.add(needle); pumps.add(pivot); gauges.push(pivot)
      }
      equip.push({ key: 'booster', category: '水泵', object: pumps }); return group
    } },
    { name: '顶置光伏遮棚、围框与PLC测控', build: () => {
      const group = new THREE.Group(); group.name = 'canopy-and-plc'
      const canopy = new THREE.Group(); canopy.name = 'photovoltaic-canopy-enclosure'; group.add(canopy)
      batch(canopy, p => { for (const x of [-4.8, 0, 4.8]) for (const z of [-2.65, 2.65]) p.boxC(0.085, 4.6, 0.085, x, 2.56, z, mats.steel); for (const z of [-2.65, 2.65]) p.boxC(9.8, 0.14, 0.12, 0, 4.88, z, mats.steel); for (let i = 0; i < 10; i++) p.boxC(0.9, 0.065, 5.5, -4.35 + i * 0.97, 5.01, 0, mats.pv, -0.04); for (const x of [-2.8, 2.8]) { p.cyl(0.5, 0.16, x, 5.11, -1.4, mats.dark, 16); p.cyl(0.32, 0.12, x, 5.22, -1.4, mats.steel, 12); p.boxC(0.06, 0.6, 0.1, x, 5.47, -1.4, mats.steel) } for (let x = -4.3; x <= 4.3; x += 0.42) p.boxC(0.025, 0.055, 5.35, x, 4.94, 0, mats.steel) }, { roof: true, enclosure: true })
      const fence = new THREE.Group(); fence.name = 'perimeter-enclosure'; group.add(fence)
      batch(fence, p => { for (const z of [-3.25, 3.25]) { p.boxC(10.9, 0.045, 0.045, 0, 1.1, z, mats.steel); p.boxC(10.9, 0.42, 0.16, 0, 0.23, z, mats.concrete); for (let x = -5.4; x < 5.5; x += 0.9) p.boxC(0.035, 0.9, 0.035, x, 0.65, z, mats.steel) } p.boxC(0.045, 1.15, 0.045, -5.45, 0.65, 0, mats.steel); p.boxC(0.045, 1.15, 0.045, 5.45, 0.65, 0, mats.steel); for (let x = -5; x <= 5; x += 0.32) p.boxC(0.035, 1.05, 0.035, x, 0.65, 3.25, mats.steel); p.boxC(10.9, 0.12, 0.2, 0, 1.2, 3.25, mats.steel) }, { roof: true, enclosure: true })
      const entrance = new THREE.Group(); entrance.name = 'stone-entry-gate-and-station-sign'; group.add(entrance)
      batch(entrance, p => { p.boxC(1.35, 1.75, 0.25, -5.05, 0.95, 3.25, mats.concrete); p.boxC(0.24, 2.25, 0.32, -5.65, 1.12, 3.25, mats.steel); p.boxC(0.24, 2.25, 0.32, -4.45, 1.12, 3.25, mats.steel); p.boxC(1.4, 0.1, 0.38, -5.05, 2.3, 3.25, mats.roof); p.boxC(0.96, 0.12, 0.035, -5.05, 1.48, 3.39, mats.blue); p.boxC(0.58, 0.66, 0.055, -5.05, 0.76, 3.42, mats.ivory); p.boxC(0.09, 1.5, 0.035, -3.82, 0.83, 3.28, mats.blue); p.boxC(0.09, 1.5, 0.035, -3.48, 0.83, 3.28, mats.blue); for (let i = 0; i < 8; i++) p.boxC(0.09, 1.5, 0.035, -3.78 + i * 0.29, 0.83, 3.28, mats.blue) })
      const signCanvas = document.createElement('canvas'); signCanvas.width = 512; signCanvas.height = 128
      const signContext = signCanvas.getContext('2d'); signContext.fillStyle = '#133d57'; signContext.fillRect(0, 0, 512, 128)
      signContext.strokeStyle = '#a6c6cc'; signContext.lineWidth = 5; signContext.strokeRect(6, 6, 500, 116)
      signContext.fillStyle = '#e7f1e8'; signContext.font = 'bold 42px sans-serif'; signContext.textAlign = 'center'; signContext.textBaseline = 'middle'; signContext.fillText('江南村镇集中供水站', 256, 64)
      const signTexture = new THREE.CanvasTexture(signCanvas); signTexture.colorSpace = THREE.SRGBColorSpace
      const signPlate = new THREE.Mesh(new THREE.PlaneGeometry(0.87, 0.22), new THREE.MeshBasicMaterial({ map: signTexture }))
      signPlate.position.set(-5.05, 1.48, 3.42); entrance.add(signPlate)
      const shed = new THREE.Group(); shed.name = 'press-brake-roof-booster-pumphouse'; group.add(shed)
      batch(shed, p => { p.boxC(2.55, 0.18, 2.1, 2.25, 0.09, -2.05, mats.concrete); p.boxC(2.28, 1.9, 0.13, 2.25, 1.03, -3.02, mats.ivory); p.boxC(0.13, 1.9, 1.92, 1.18, 1.03, -2.05, mats.ivory); p.boxC(0.13, 1.9, 1.92, 3.32, 1.03, -2.05, mats.ivory); p.boxC(2.55, 0.12, 2.12, 2.25, 2.02, -2.05, mats.steel); p.boxC(2.72, 0.11, 2.25, 2.25, 2.13, -2.05, mats.roof); p.boxC(2.35, 0.09, 0.13, 2.25, 1.78, -3.09, mats.blue); for (const x of [1.65, 2.85]) { p.cyl(0.28, 0.58, x, 0.55, -2.45, mats.blue, 16); p.cyl(0.34, 0.12, x, 0.9, -2.45, mats.steel, 16); p.cyl(0.08, 0.52, x, 1.14, -2.45, mats.pipe, 8); p.cyl(0.1, 0.62, x, 0.55, -2.45, mats.outlet, 8, Math.PI / 2) } p.cyl(0.21, 0.16, 2.25, 2.25, -2.05, mats.dark, 12); p.cyl(0.13, 0.1, 2.25, 2.37, -2.05, mats.steel, 10) }, { roof: true, enclosure: true })
      const dosing = new THREE.Group(); dosing.name = 'sodium-hypochlorite-dosing-skid'; group.add(dosing)
      const doseRoom = new THREE.Group(); doseRoom.name = '消毒加药百叶间'; group.add(doseRoom)
      batch(doseRoom, p => {
        p.boxC(2.25, 0.12, 1.42, -3.3, 0.05, -2.05, mats.concrete)
        p.boxC(2.12, 1.75, 0.08, -3.3, 0.92, -2.74, mats.ivory)
        p.boxC(0.08, 1.75, 1.35, -4.32, 0.92, -2.05, mats.ivory); p.boxC(0.08, 1.75, 1.35, -2.28, 0.92, -2.05, mats.ivory)
        p.boxC(2.3, 0.12, 1.52, -3.3, 1.85, -2.05, mats.roof)
        p.boxC(0.57, 1.28, 0.05, -3.83, 0.79, -2.68, mats.blue)
        for (let louver = 0; louver < 7; louver++) p.boxC(0.49, 0.045, 0.08, -3.83, 0.34 + louver * 0.14, -2.63, mats.steel, 0, 0, -0.12)
        p.boxC(0.35, 0.05, 0.08, -3.45, 0.79, -2.63, mats.dark)
      }, { enclosure: true, roof: true })
      batch(dosing, p => { p.boxC(1.55, 0.12, 0.78, -3.3, 0.08, -2.05, mats.dark); p.cyl(0.34, 0.78, -3.65, 0.56, -2.05, mats.blue, 18); p.cyl(0.37, 0.09, -3.65, 0.98, -2.05, mats.steel, 18); p.boxC(0.34, 0.48, 0.3, -2.9, 0.39, -2.05, mats.ivory); p.cyl(0.12, 0.32, -2.9, 0.8, -2.05, mats.pipe, 10); p.cyl(0.06, 0.65, -3.2, 0.92, -2.05, mats.pipe, 8, 0, 0, Math.PI / 2); p.boxC(0.2, 0.08, 0.78, -3.3, 0.2, -2.05, mats.steel); for (const x of [-3.9, -2.7]) p.boxC(0.075, 0.62, 0.075, x, 0.42, -2.05, mats.steel) })
      const clearTank = new THREE.Group(); clearTank.name = 'SUS304-modular-panel-clear-water-tank'; group.add(clearTank)
      // Place the bolted clean-water tank on the clear east pad beside the booster set.
      batch(clearTank, p => {
        // Recessed concrete cistern with sectional roof slab, hatch, vent, and a readable external level staff.
        p.boxC(2.15, 0.18, 1.86, 4.55, -0.14, -0.3, mats.concrete); p.boxC(1.92, 0.12, 1.62, 4.55, -0.02, -0.3, mats.water)
        for (const x of [3.57, 5.53]) p.boxC(0.12, 0.95, 1.82, x, -0.5, -0.3, mats.concrete)
        for (const z of [-1.16, 0.56]) p.boxC(1.96, 0.95, 0.12, 4.55, -0.5, z, mats.concrete)
        p.boxC(2.2, 0.16, 1.9, 4.55, 0.03, -0.3, mats.concrete); p.cyl(0.34, 0.09, 4.55, 0.16, -0.3, mats.steel, 16); p.cyl(0.2, 0.1, 4.55, 0.24, -0.3, mats.dark, 12)
        p.cyl(0.055, 0.52, 5.38, 0.35, -0.8, mats.steel, 8); p.cyl(0.09, 0.1, 5.38, 0.64, -0.8, mats.blue, 10)
        p.boxC(0.035, 0.9, 0.035, 5.62, 0.2, -0.3, mats.ivory); for (let mark = 0; mark < 6; mark++) p.boxC(0.16, 0.025, 0.04, 5.54, -0.18 + mark * 0.15, -0.3, mats.dark)
      })
      const plc = new THREE.Group(); plc.name = 'PLC测控与光伏逆变器'; group.add(plc)
      batch(plc, p => { p.boxC(1, 1.45, 0.5, -1.5, 1, 2.65, mats.ivory); p.boxC(0.78, 0.5, 0.04, -1.5, 1.32, 2.92, mats.dark); p.boxC(0.7, 0.9, 0.35, -3, 0.85, 2.65, mats.ivory); for (let i = 0; i < 6; i++) p.boxC(0.5, 0.035, 0.03, -3, 0.6 + i * 0.08, 2.84, mats.dark); for (const [x, color] of [[-4.25, mats.blue], [-5.05, mats.ivory]]) { p.cyl(0.32, 0.95, x, 0.62, 1.9, color, 18); p.cyl(0.34, 0.08, x, 1.12, 1.9, mats.steel, 18); p.cyl(0.055, 0.7, x + 0.35, 1.38, 1.9, mats.pipe, 8) }; for (const x of [-2.25, -1.85, -1.45]) { p.cyl(0.055, 0.55, x, 2.3, 2.38, mats.steel, 10); p.cyl(0.08, 0.06, x, 2.59, 2.38, mats.signal, 12) } })
      const canvas = document.createElement('canvas'); canvas.width = 512; canvas.height = 256; const texture = new THREE.CanvasTexture(canvas); texture.colorSpace = THREE.SRGBColorSpace
      const display = new THREE.Mesh(new THREE.PlaneGeometry(0.72, 0.38), new THREE.MeshBasicMaterial({ map: texture })); display.position.set(-1.5, 1.32, 2.95); plc.add(display); screen = { canvas, ctx: canvas.getContext('2d'), texture }; equip.push({ key: 'plc', category: '仪表', object: plc })
      for (const [i, key] of ['green', 'red'].entries()) { const lamp = new THREE.Mesh(new THREE.CylinderGeometry(0.06, 0.06, 0.13, 10), material(0x253949)); lamp.position.set(-1.5, 1.92 + i * 0.15, 2.65); lamp.userData.lampColor = key === 'red' ? 0xff4b55 : 0x42daab; lamps[key] = lamp; group.add(lamp) }
      return group
    } },
  ]
  root.userData.equip = equip; root.userData.state = state
  root.userData.setShellAlpha = value => { shellAlpha = THREE.MathUtils.clamp(Number(value), 0.15, 1); mats.shell.opacity = shellAlpha; mats.shell.transparent = shellAlpha < 1; mats.shell.depthWrite = shellAlpha >= 1 }
  root.userData.setShellOpacity = root.userData.setShellAlpha
  root.userData.setRoofCut = value => { roofCut = !!value; root.traverse(node => { if (node.userData.roof || node.userData.enclosure) node.visible = !roofCut }) }
  root.userData.setStormLevel = level => {
    stormLevel = THREE.MathUtils.clamp(Number(level) || 0, 0, 5)
    const amount = stormLevel / 5
    mats.rawWater.color.set(0x5fcbd6).lerp(new THREE.Color(0x89602f), amount * 0.9)
    mats.stream.color.set(0x4eabc0).lerp(new THREE.Color(0x9d6d38), amount * 0.92)
    if (streamWater) streamWater.material.opacity = 0.84 + amount * 0.12
  }
  root.userData.setState = next => {
    for (const [key, value] of Object.entries(next || {})) if (value !== undefined) state[key] = value
    const fault = ['fault', 'offline'].includes(state.status), t29supfRunning = !stopped()
    const qualityUnavailable = state.clQuality !== 'good' || state.turbQuality !== 'good'
    const qualityAlert = !qualityUnavailable && (Number(state.cl) < 0.05 || Number(state.turb) > 1)
    mats.uv.emissiveIntensity = t29supfRunning ? 1.5 : 0; mats.uv.color.setHex(fault ? 0x39414e : 0x9977ff); mats.signal.color.setHex(fault ? 0xff4b55 : 0x42daab); mats.signal.emissive.setHex(fault ? 0xff4b55 : 0x42daab)
    mats.outlet.color.setHex(qualityUnavailable ? 0x667a90 : qualityAlert ? 0xc89b53 : 0x48cddc); mats.outlet.emissive.setHex(qualityAlert ? 0x875b31 : 0x208fbc)
    const pressureFresh = state.pressQuality === 'good' && Number.isFinite(state.pressMPa)
    gauges.forEach(pivot => {
      pivot.visible = pressureFresh
      if (pressureFresh) pivot.rotation.z = Math.PI * 0.65 - THREE.MathUtils.clamp(state.pressMPa, 0, 0.6) / 0.6 * Math.PI * 1.3
    })
    for (const [key, lamp] of Object.entries(lamps)) { const active = fault ? key === 'red' : t29supfRunning && key === 'green'; lamp.material.color.setHex(active ? lamp.userData.lampColor : 0x253949); lamp.material.emissive.setHex(active ? lamp.userData.lampColor : 0); lamp.material.emissiveIntensity = active ? 1.5 : 0 }
    const signature = [state.pressMPa, state.pressQuality, state.cl, state.clQuality, state.turb, state.turbQuality, state.status].join('|')
    if (screen && screen.signature !== signature) {
      const { ctx, canvas, texture } = screen
      const reading = (value, quality, digits, unit) => {
        if (quality !== 'good' || value == null || !Number.isFinite(value)) return '缺测'
        return value.toFixed(digits) + unit
      }
      ctx.fillStyle = '#07182a'; ctx.fillRect(0, 0, canvas.width, canvas.height); ctx.fillStyle = '#68d7f4'; ctx.font = 'bold 28px sans-serif'; ctx.fillText('一体化供水 PLC', 22, 42); ctx.font = '22px sans-serif'; ctx.fillStyle = '#e3f5ff'; ctx.fillText('压力 ' + reading(state.pressMPa, state.pressQuality, 3, ' MPa'), 22, 96); ctx.fillText('余氯 ' + reading(state.cl, state.clQuality, 2, ' mg/L'), 22, 145); ctx.fillText('浊度 ' + reading(state.turb, state.turbQuality, 2, ' NTU'), 22, 194); ctx.fillStyle = fault || qualityAlert ? '#ffc276' : '#79e3bd'; ctx.fillText(fault ? '设备停机' : !t29supfRunning || qualityUnavailable ? '缺测 / 未接入' : qualityAlert ? '出水水质预警' : '恒压供水 · 在线', 22, 235); texture.needsUpdate = true; screen.signature = signature
    }
  }
  root.userData.updateState = root.userData.setState
  root.userData.animate = (t, dt = 0) => { const running = !stopped(); if (running) rotors.forEach((rotor, i) => { rotor.rotation.x += Math.min(dt, 0.05) * (i ? -8 : 8) }); animatedWater.forEach(water => { water.visible = false }); mats.signal.emissiveIntensity = running ? 0.7 : 0; if (lamps.red && !running) lamps.red.material.emissiveIntensity = 0 }
  root.userData.setStatus = status => root.userData.setState({ status })
  root.userData.stages = stages.map(stage => ({ ...stage, build: () => { if (disposed) return null; const group = stage.build(); root.add(group); root.userData.setState(state); root.userData.setShellAlpha(shellAlpha); root.userData.setRoofCut(roofCut); root.userData.setStormLevel(stormLevel); for (const entry of equip) entry.object.userData.__equip = entry; return group } }))
  root.userData.dispose = () => { if (disposed) return; disposed = true; const geometries = new Set(), materials = new Set(resources), textures = new Set(); root.traverse(node => { if (node.geometry) geometries.add(node.geometry); if (node.material) materials.add(node.material) }); for (const mat of materials) { for (const value of Object.values(mat)) if (value?.isTexture) textures.add(value); mat.dispose() } geometries.forEach(geometry => geometry.dispose()); textures.forEach(texture => texture.dispose()); root.removeFromParent(); root.clear() }
  if (!opts.progressive) root.userData.stages.forEach(stage => stage.build())
  root.userData.setState(state)
  return root
}
