const SAMPLE_STEPS = 48
const PULSE_COUNT = 3

function makeCurve(THREE, points, closed = false) {
  return new THREE.CatmullRomCurve3(points.map(point => point.clone()), closed, 'centripetal')
}

function t293d04EscapeLabel(value) {
  return String(value).replace(/[&<>"']/g, char => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[char]))
}

function t293d04AddNetworkNodes(THREE, group, routes, lowGpu) {
  const t293d04Nodes = [], t293d04Seen = new Set()
  for (const t293d04Route of routes.filter(route => route.id !== 'canal')) {
    const t293d04Points = t293d04Route.points
    for (let t293d04Index = 0; t293d04Index < t293d04Points.length; t293d04Index += lowGpu ? 2 : 1) {
      const t293d04Point = t293d04Points[t293d04Index]
      const t293d04Key = t293d04Point.toArray().map(value => value.toFixed(2)).join(',')
      if (t293d04Seen.has(t293d04Key)) continue
      t293d04Seen.add(t293d04Key)
      t293d04Nodes.push({ point: t293d04Point, radius: t293d04Route.radius, color: t293d04Route.color, pump: t293d04Route.width === 'supply' && t293d04Index % 3 === 0 })
    }
  }
  const t293d04Chosen = t293d04Nodes.slice(0, lowGpu ? 12 : 24)
  const t293d04Material = lowGpu ? new THREE.MeshLambertMaterial({ color: 0xc4d0c8 }) : new THREE.MeshStandardMaterial({ color: 0xc4d0c8, roughness: 0.72, metalness: 0.15 })
  const t293d04Rings = new THREE.InstancedMesh(new THREE.TorusGeometry(1, 0.14, lowGpu ? 3 : 4, lowGpu ? 6 : 8), t293d04Material, t293d04Chosen.length)
  const t293d04Shafts = new THREE.InstancedMesh(new THREE.CylinderGeometry(1, 1, 1, lowGpu ? 6 : 8), t293d04Material, t293d04Chosen.length)
  const t293d04Dummy = new THREE.Object3D()
  t293d04Chosen.forEach((t293d04Node, t293d04Index) => {
    const t293d04Radius = t293d04Node.radius * 1.5 + 0.08
    t293d04Dummy.position.copy(t293d04Node.point).add(new THREE.Vector3(0, 0.18, 0))
    t293d04Dummy.rotation.set(-Math.PI / 2, 0, 0); t293d04Dummy.scale.setScalar(t293d04Radius); t293d04Dummy.updateMatrix()
    t293d04Rings.setMatrixAt(t293d04Index, t293d04Dummy.matrix); t293d04Rings.setColorAt(t293d04Index, new THREE.Color(t293d04Node.color))
    t293d04Dummy.position.y = t293d04Node.point.y + 0.02; t293d04Dummy.rotation.set(0, 0, 0)
    t293d04Dummy.scale.set(t293d04Radius * 0.8, 0.22, t293d04Radius * 0.8); t293d04Dummy.updateMatrix(); t293d04Shafts.setMatrixAt(t293d04Index, t293d04Dummy.matrix)
  })
  t293d04Rings.name = 't293d04-network-valve-rings'; t293d04Shafts.name = 't293d04-network-valve-chambers'
  const t293d04Pumps = t293d04Chosen.filter(node => node.pump)
  const t293d04PumpBodies = new THREE.InstancedMesh(new THREE.BoxGeometry(0.8, 0.55, 0.6), t293d04Material, t293d04Pumps.length)
  t293d04Pumps.forEach((t293d04Node, t293d04Index) => {
    t293d04Dummy.position.copy(t293d04Node.point).add(new THREE.Vector3(0.9, 0.4, 0)); t293d04Dummy.rotation.set(0, 0, 0); t293d04Dummy.scale.setScalar(1); t293d04Dummy.updateMatrix()
    t293d04PumpBodies.setMatrixAt(t293d04Index, t293d04Dummy.matrix)
  })
  t293d04PumpBodies.name = 't293d04-network-booster-pumps'
  for (const t293d04Mesh of [t293d04Rings, t293d04Shafts, t293d04PumpBodies]) { t293d04Mesh.instanceMatrix.needsUpdate = true; group.add(t293d04Mesh) }
}

export function createWaterNetworkMesh({ THREE, canal, lowGpu, colors, plants = [] }) {
  if (!Array.isArray(canal) || canal.length < 2) return null
  const group = new THREE.Group()
  group.name = 'city-water-network-flow'
  const canals = canal.map(([x, z]) => new THREE.Vector3(x, 0.36, z))
  const supply = [
    [-48, -34], [-28, -47], [14, -47], [46, -30], [54, 2],
    [39, 34], [8, 45], [-28, 39], [-50, 14],
  ].map(([x, z]) => new THREE.Vector3(x, 0.28, z))
  const intercept = [
    [-18, -56], [-15, -37], [-14, -18], [-10, 2], [-12, 23], [-6, 43], [-2, 57],
  ].map(([x, z]) => new THREE.Vector3(x, 0.08, z))
  const rainwater = [
    [-62, -45], [-43, -29], [-25, -15], [-3, -6], [18, -1], [39, 12], [58, 32],
    [51, 47], [27, 51], [4, 40], [-24, 32], [-48, 17], [-62, -2], [-62, -45],
  ].map(([x, z]) => new THREE.Vector3(x, 0.12, z))
  const routes = [
    { id: 'canal', points: canals, color: colors.canal, radius: 0.25, closed: false, width: 'river' },
    { id: 'supply', points: supply, color: colors.supply, radius: 0.32, closed: true, width: 'supply' },
    { id: 'intercept', points: intercept, color: colors.intercept, radius: 0.4, closed: false, width: 'sewer' },
    { id: 'rainwater', points: rainwater, color: colors.rain || 0x42a9ed, radius: 0.23, closed: false, width: 'rain' },
  ]
  const labels = [
    { id: 'water-network-supply-ring', html: '供水主干环网', anchor: supply[2].clone().add(new THREE.Vector3(0, 1.4, 0)), priority: 12, cls: 'city3d-water-label' },
    { id: 'water-network-intercept-main', html: '污水截污主干', anchor: intercept[3].clone().add(new THREE.Vector3(0, 1.5, 0)), priority: 11, cls: 'city3d-water-label' },
    { id: 'water-network-rain-main', html: '雨水行泄通道', anchor: rainwater[7].clone().add(new THREE.Vector3(0, 1.5, 0)), priority: 10, cls: 'city3d-water-label' },
  ]
  const hubs = []
  // Schematic links retain the existing four-hub cap; no surveyed topology is implied.
  const t293d04PlantHubs = plants.slice(0, 4).filter(item => item.position?.isVector3)
  t293d04PlantHubs.forEach(({ plant, position }) => {
    const t293d04SupplyHub = /净水|自来水|供水厂|水厂|clean|waterworks/i.test([plant.kind, plant.type, plant.name].join(' '))
    const t293d04Trunk = t293d04SupplyHub ? supply : intercept
    const trunkPoint = t293d04Trunk.reduce((nearest, candidate) => candidate.distanceToSquared(position) < nearest.distanceToSquared(position) ? candidate : nearest)
    const branchEnd = position.clone().setY(Math.max(1.2, position.y + 0.7))
    routes.push({ id: 'hub-' + plant.id, points: [trunkPoint, trunkPoint.clone().lerp(branchEnd, 0.55).setY(1.8), branchEnd], color: t293d04SupplyHub ? colors.supply : colors.intercept, radius: 0.14, closed: false, width: 'link' })
    const anchor = position.clone().setY(position.y + 8.4)
    hubs.push({ plant, anchor })
    labels.push({ id: 'water-network-hub-' + plant.id, html: t293d04EscapeLabel(plant.shortName || plant.name || '厂站') + ' · 汇入枢纽', anchor, priority: 10, cls: 'city3d-plant-label' })
  })
  t293d04PlantHubs.slice(1).forEach(({ position }, index) => {
    const t293d04From = t293d04PlantHubs[index].position.clone().setY(0.48)
    const t293d04To = position.clone().setY(0.48)
    if (t293d04From.distanceToSquared(t293d04To) < 0.01) return
    routes.push({ id: 'plant-link-' + index, points: [t293d04From, t293d04From.clone().lerp(t293d04To, 0.5).setY(0.8), t293d04To], color: colors.supply, radius: 0.14, closed: false, width: 'link' })
  })
  const curves = routes.map(route => makeCurve(THREE, route.points, route.closed))

  const t293d04RouteMeshes = routes.map((route, index) => {
    const geometry = new THREE.TubeGeometry(curves[index], lowGpu ? 16 : SAMPLE_STEPS, route.radius, lowGpu ? 4 : 6, route.closed)
    const material = lowGpu
      ? new THREE.MeshLambertMaterial({ color: route.color, emissive: route.color, emissiveIntensity: 0.35 })
      : new THREE.MeshStandardMaterial({ color: route.color, emissive: route.color, emissiveIntensity: route.width === 'sewer' ? 0.75 : 0.55, roughness: 0.38, metalness: 0.06 })
    const t293d04Mesh = new THREE.Mesh(geometry, material)
    t293d04Mesh.name = 't293d04-route-' + route.id
    t293d04Mesh.userData.t293d04Radius = route.radius
    t293d04Mesh.userData.materialMutable = true
    group.add(t293d04Mesh)
    return t293d04Mesh
  })
  t293d04AddNetworkNodes(THREE, group, routes, lowGpu)

  let pulseGeometry = null
  if (!lowGpu) {
    const pulseRoutes = routes.slice(1)
    const offsets = pulseRoutes.map((route, index) => index * 0.34)
    const positions = new Float32Array(pulseRoutes.length * PULSE_COUNT * 3)
    const vertexColors = new Float32Array(positions.length)
    pulseRoutes.forEach((route, index) => {
      const color = new THREE.Color(route.color)
      for (let pulse = 0; pulse < PULSE_COUNT; pulse++) color.toArray(vertexColors, (index * PULSE_COUNT + pulse) * 3)
    })
    pulseGeometry = new THREE.BufferGeometry()
    pulseGeometry.setAttribute('position', new THREE.BufferAttribute(positions, 3))
    pulseGeometry.setAttribute('color', new THREE.BufferAttribute(vertexColors, 3))
    group.add(new THREE.Points(pulseGeometry, new THREE.PointsMaterial({ size: 1.55, sizeAttenuation: true, vertexColors: true, transparent: true, opacity: 0.96, depthWrite: false })))
    group.userData.update = (time, rain = 0) => {
      routes.forEach((route, index) => {
        const mesh = t293d04RouteMeshes[index]
        if (mesh?.material?.emissiveIntensity != null) mesh.material.emissiveIntensity = route.width === 'sewer' && rain > 0.62 ? 1.25 + Math.sin(time * 5) * 0.3 : route.width === 'rain' ? 0.45 + rain * 0.72 : route.width === 'supply' ? 0.58 : 0.42
      })
      const attribute = pulseGeometry.getAttribute('position')
      pulseRoutes.forEach((route, routeIndex) => {
        const curve = curves[routeIndex + 1], divisions = route.closed ? PULSE_COUNT : PULSE_COUNT - 1
        for (let pulse = 0; pulse < PULSE_COUNT; pulse++) {
          const t = route.closed
            ? ((time * 0.085 + offsets[routeIndex] + pulse / PULSE_COUNT) % 1 + 1) % 1
            : ((time * 0.085 + offsets[routeIndex] + pulse / divisions) % 1 + 1) % 1
          const point = curve.getPointAt(t)
          attribute.setXYZ(routeIndex * PULSE_COUNT + pulse, point.x, point.y + 0.2, point.z)
        }
      })
      attribute.needsUpdate = true
    }
  }

  let t293d04Disposed = false
  return {
    group, labels, hubs,
    update(time, rain = 0) { if (!t293d04Disposed) group.userData.update?.(time, rain) },
    dispose() {
      if (t293d04Disposed) return
      t293d04Disposed = true
      const t293d04Geometries = new Set(), t293d04Materials = new Set()
      group.traverse(object => {
        if (object.geometry) t293d04Geometries.add(object.geometry)
        for (const material of [object.material].flat().filter(Boolean)) t293d04Materials.add(material)
        if (object.isInstancedMesh) object.dispose()
      })
      t293d04Geometries.forEach(geometry => geometry.dispose())
      t293d04Materials.forEach(material => material.dispose())
      delete group.userData.update
      group.removeFromParent()
    },
  }
}
