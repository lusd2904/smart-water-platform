import * as THREE from 'three'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import { QUALITY_TONES as T, valueOf } from './qualityModel.js'

export function chlorineColor(value, minimum = null, maximum = null) {
  value = valueOf(value)
  if (value == null) return new THREE.Color(T.missing)
  if ((minimum != null && value < minimum) || (maximum != null && value > maximum)) return new THREE.Color(T.low)
  // 全链统一浓度色阶，避免因工段下限不同而将沿程衰减显示成颜色变冷。
  if (value <= 0.3) return new THREE.Color(T.near).lerp(new THREE.Color(T.safe), THREE.MathUtils.clamp((value - 0.05) / 0.25, 0, 1))
  return new THREE.Color(T.safe).lerp(new THREE.Color(T.rich), THREE.MathUtils.clamp((value - 0.3) / 0.3, 0, 1))
}

const noPick = group => group.traverse(node => { node.userData.noPick = true })

// 两个普通顶点色网格承载一段流线，不使用贴图、粒子、灯光或自定义 shader。
export function createChlorineFlow(from, to, { fromValue, toValue, fromMin, toMin, fromMax, toMax, lowGpu = false } = {}) {
  const group = new THREE.Group(), hasReadings = valueOf(fromValue) != null && valueOf(toValue) != null
  group.name = 'QualityChlorineFlow'; group.userData.materialMutable = true
  const start = new THREE.Vector3(...from), end = new THREE.Vector3(...to)
  const bend = start.clone().lerp(end, 0.5); bend.y += 0.35
  const curve = new THREE.CatmullRomCurve3([start, bend, end])
  const fromColor = chlorineColor(fromValue, fromMin, fromMax), toColor = chlorineColor(toValue, toMin, toMax)
  const colorAt = (t, target) => hasReadings ? target.copy(fromColor).lerp(toColor, t) : target.set(T.missing)
  const material = new THREE.MeshBasicMaterial({ vertexColors: true })
  const tube = new THREE.TubeGeometry(curve, lowGpu ? 16 : 32, 0.12, lowGpu ? 5 : 8, false)
  const colors = new Float32Array(tube.attributes.position.count * 3), color = new THREE.Color()
  for (let i = 0; i < tube.attributes.position.count; i++) colorAt(tube.attributes.uv.getX(i), color).multiplyScalar(0.52).toArray(colors, i * 3)
  tube.setAttribute('color', new THREE.BufferAttribute(colors, 3))
  const base = new THREE.Mesh(tube, material); group.add(base)
  const count = hasReadings ? (lowGpu ? 2 : 4) : 0
  let pulses = null, shape = null, pulseGeometry = null
  const position = new THREE.Vector3(), tangent = new THREE.Vector3(), rotation = new THREE.Quaternion(), axis = new THREE.Vector3(1, 0, 0), vertex = new THREE.Vector3()
  if (count) {
    shape = new THREE.OctahedronGeometry(1, 0); shape.scale(0.48, 0.23, 0.23)
    pulseGeometry = new THREE.BufferGeometry()
    for (const key of ['position', 'normal', 'uv']) {
      const source = shape.attributes[key], values = new Float32Array(source.array.length * count)
      for (let i = 0; i < count; i++) values.set(source.array, i * source.array.length)
      pulseGeometry.setAttribute(key, new THREE.BufferAttribute(values, source.itemSize))
    }
    pulseGeometry.setAttribute('color', new THREE.BufferAttribute(new Float32Array(shape.attributes.position.count * count * 3), 3))
    pulseGeometry.attributes.position.setUsage(THREE.DynamicDrawUsage); pulseGeometry.attributes.color.setUsage(THREE.DynamicDrawUsage)
    pulses = new THREE.Mesh(pulseGeometry, material); pulses.frustumCulled = false; group.add(pulses)
  }
  function update(t = 0) {
    if (!pulses) return
    const positions = pulseGeometry.attributes.position, pulseColors = pulseGeometry.attributes.color
    for (let i = 0; i < count; i++) {
      const phase = ((t * 0.17 + i / count) % 1 + 1) % 1
      curve.getPointAt(phase, position); curve.getTangentAt(phase, tangent); rotation.setFromUnitVectors(axis, tangent); colorAt(phase, color)
      for (let j = 0; j < shape.attributes.position.count; j++) {
        vertex.fromBufferAttribute(shape.attributes.position, j).applyQuaternion(rotation).add(position)
        const offset = i * shape.attributes.position.count + j
        positions.setXYZ(offset, vertex.x, vertex.y, vertex.z); pulseColors.setXYZ(offset, color.r, color.g, color.b)
      }
    }
    positions.needsUpdate = true; pulseColors.needsUpdate = true
  }
  update(); noPick(group)
  return { group, hasReadings, pulseCount: count, update, dispose() { tube.dispose(); pulseGeometry?.dispose(); shape?.dispose(); const materials = new Set([material]); group.traverse(node => { if (node.material) materials.add(node.material) }); materials.forEach(item => item.dispose()) } }
}

// 浊度用三角浮标，余氯用菱形浮标；双超限同时显示，避免均值掩盖单点异常。
export function createQualityBuoy({ chlorineBad = false, turbidityBad = false, state = null, lowGpu = false } = {}) {
  const group = new THREE.Group(); group.name = 'QualityAlertBuoy'
  const parts = [], seg = lowGpu ? 8 : 16
  const add = (geometry, color, x, y, z) => {
    const source = geometry.index ? geometry.toNonIndexed() : geometry.clone(); geometry.dispose()
    source.translate(x, y, z)
    const colors = new Float32Array(source.attributes.position.count * 3), tone = new THREE.Color(color)
    for (let i = 0; i < source.attributes.position.count; i++) tone.toArray(colors, i * 3)
    source.setAttribute('color', new THREE.BufferAttribute(colors, 3)); parts.push(source)
  }
  const tone = chlorineBad ? T.low : turbidityBad ? T.turb : state === 'bad' ? T.low : T.near
  add(new THREE.CylinderGeometry(0.025, 0.025, 3.5, seg), tone, 0, 1.95, -0.32)
  add(new THREE.CylinderGeometry(0.45, 0.55, 0.16, seg), tone, 0, 0.22, 0)
  if (chlorineBad) add(new THREE.OctahedronGeometry(0.38, 0), tone, turbidityBad ? -0.25 : 0, 3.85, -0.32)
  if (turbidityBad) add(new THREE.ConeGeometry(0.38, 0.7, 3), T.turb, chlorineBad ? 0.34 : 0, 3.85, -0.32)
  if (!chlorineBad && !turbidityBad) add(new THREE.SphereGeometry(0.32, lowGpu ? 6 : 10, lowGpu ? 4 : 6), tone, 0, 3.85, -0.32)
  const geometry = mergeGeometries(parts, false); parts.forEach(part => part.dispose())
  const material = new THREE.MeshBasicMaterial({ vertexColors: true }), mesh = new THREE.Mesh(geometry, material); group.add(mesh)
  noPick(group)
  return { group, update(t = 0) { group.position.y = 0.04 * Math.sin(t * 2.2); const scale = 1 + 0.025 * Math.sin(t * 3.2); group.scale.set(scale, 1, scale) }, dispose() { geometry.dispose(); material.dispose(); if (mesh.material !== material) mesh.material.dispose() } }
}
