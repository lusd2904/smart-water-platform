const SAMPLE_STEPS = 48
const PULSE_COUNT = 3

function makeCurve(THREE, points, closed = false) {
  return new THREE.CatmullRomCurve3(points.map(point => point.clone()), closed, 'centripetal')
}

function appendLine(THREE, positions, colors, points, color) {
  const hex = new THREE.Color(color)
  const rgb = [hex.r, hex.g, hex.b]
  for (let i = 0; i < points.length - 1; i++) {
    const a = points[i], b = points[i + 1]
    positions.push(a.x, a.y, a.z, b.x, b.y, b.z)
    colors.push(...rgb, ...rgb)
  }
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
    { id: 'supply', points: supply, color: colors.supply, radius: 0.2, closed: true, width: 'supply' },
    { id: 'intercept', points: intercept, color: colors.intercept, radius: 0.27, closed: false, width: 'sewer' },
    { id: 'rainwater', points: rainwater, color: colors.rain || 0x42a9ed, radius: 0.18, closed: false, width: 'rain' },
  ]
  const labels = [
    { id: 'water-network-supply-ring', html: '供水主干环网', anchor: supply[2].clone().add(new THREE.Vector3(0, 1.4, 0)), priority: 12, cls: 'city3d-water-label' },
    { id: 'water-network-intercept-main', html: '污水截污主干', anchor: intercept[3].clone().add(new THREE.Vector3(0, 1.5, 0)), priority: 11, cls: 'city3d-water-label' },
    { id: 'water-network-rain-main', html: '雨水行泄通道', anchor: rainwater[7].clone().add(new THREE.Vector3(0, 1.5, 0)), priority: 10, cls: 'city3d-water-label' },
  ]
  const hubs = []
  plants.slice(0, 4).forEach(({ plant, position }, index) => {
    const point = position?.clone?.()
    if (!point) return
    const trunkPoint = intercept[1 + Math.round(index / Math.max(1, Math.min(plants.length - 1, 3)) * (intercept.length - 3))]
    const branchEnd = point.clone().setY(Math.max(1.2, point.y + 0.7))
    routes.push({ id: 'hub-' + plant.id, points: [trunkPoint, trunkPoint.clone().lerp(branchEnd, 0.55).setY(1.8), branchEnd], color: colors.intercept, radius: 0.18, closed: false })
    const anchor = point.clone().setY(point.y + 8.4)
    hubs.push({ plant, anchor })
    labels.push({ id: 'water-network-hub-' + plant.id, html: (plant.shortName || plant.name || '厂站') + ' · 汇入枢纽', anchor, priority: 10, cls: 'city3d-plant-label' })
  })
  const curves = routes.map(route => makeCurve(THREE, route.points, route.closed))

  if (lowGpu) {
    const positions = [], vertexColors = []
    routes.forEach((route, index) => {
      const points = curves[index].getPoints(Math.max(10, Math.round(SAMPLE_STEPS * (index === 0 ? 0.5 : 0.35))))
      appendLine(THREE, positions, vertexColors, points, route.color)
    })
    const geometry = new THREE.BufferGeometry()
    geometry.setAttribute('position', new THREE.Float32BufferAttribute(positions, 3))
    geometry.setAttribute('color', new THREE.Float32BufferAttribute(vertexColors, 3))
    group.add(new THREE.LineSegments(geometry, new THREE.LineBasicMaterial({ vertexColors: true, transparent: true, opacity: 0.92, depthWrite: false })))
  } else {
    routes.forEach((route, index) => {
      const geometry = new THREE.TubeGeometry(curves[index], SAMPLE_STEPS, route.radius, 6, route.closed)
      const material = new THREE.MeshStandardMaterial({ color: route.color, emissive: route.color, emissiveIntensity: route.width === 'sewer' ? 0.75 : 0.55, roughness: 0.38, metalness: 0.06 })
      group.add(new THREE.Mesh(geometry, material))
    })
  }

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
        const mesh = group.children[index]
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

  return {
    group, labels, hubs,
    update(time, rain = 0) { group.userData.update?.(time, rain) },
    dispose() {
      group.traverse(object => {
        object.geometry?.dispose()
        for (const material of [object.material].flat().filter(Boolean)) material.dispose()
      })
      group.removeFromParent()
    },
  }
}
