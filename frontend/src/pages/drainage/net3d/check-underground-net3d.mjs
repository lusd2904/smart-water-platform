import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import * as THREE from 'three'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { createUndergroundNetScene } from './UndergroundNetScene.js'

const root = new THREE.Group()
const canvas = { clientWidth: 1280, clientHeight: 720, addEventListener() {}, removeEventListener() {} }
const controlListeners = new Map()
const engine = {
  root,
  scene: root,
  camera: new THREE.PerspectiveCamera(),
  host: { clientWidth: 1280, clientHeight: 720 },
  renderer: { domElement: canvas },
  controls: {
    addEventListener(type, listener) { const listeners = controlListeners.get(type) || new Set(); listeners.add(listener); controlListeners.set(type, listeners) },
    removeEventListener(type, listener) { controlListeners.get(type)?.delete(listener) },
    dispatch(type) { for (const listener of controlListeners.get(type) || []) listener() },
  },
  markActive() {},
  setShellOpacity() {},
  setClipY(value) {
    this.clipY = value
    const plane = value == null ? null : new THREE.Plane(new THREE.Vector3(0, -1, 0), value)
    this.root.traverse(object => {
      if (!object.isMesh && !object.isInstancedMesh || object.userData?.noClip) return
      for (const material of (Array.isArray(object.material) ? object.material : [object.material])) {
        if (material) material.clippingPlanes = plane ? [plane] : null
      }
    })
  },
  setTick(callback, options) { this.tick = callback; this.tickOptions = options },
  setLabels(items) { this.labels = items },
  refreshShadow() {},
  mountProgressive(tasks, options) {
    const loader = { cancelled: false, cancel() { this.cancelled = true } }
    this.loading = (async () => {
      for (const task of tasks) {
        if (loader.cancelled) return
        await task.build()
      }
      if (!loader.cancelled) options.onDone?.()
    })()
    return loader
  },
}
engine.camera.position.set(0, 160, 260)
engine.camera.lookAt(0, -2, 0)
engine.camera.aspect = 1280 / 720
engine.camera.updateProjectionMatrix()
engine.camera.updateMatrixWorld(true)

const lines = [
  ['sewer', 'WS', 450, 5.56, [[121.0000, 31.0000], [121.0010, 31.0000]]],
  ['storm', 'YS', 600, 40, [[121.0000, 31.0005], [121.0010, 31.0005]]],
  ['other', 'HL', 300, 78, [[121.0000, 31.0010], [121.0010, 31.0010]]],
  ['alert', 'WS', 500, 95, [[121.0000, 31.0015], [121.0010, 31.0015]]],
]
const previousWindow = globalThis.window
globalThis.window = { location: { search: '?scene=network&debug3d=1' } }
const scene = createUndergroundNetScene(engine, {
  lines,
  manholes: [['mh-1', 'MH-1', 'WS', 121.0005, 31.0005, 'normal', 4]],
  crossConnects: [{ lng: 121.0006, lat: 31.0006, kind: 'WS' }],
  shellAlpha: 0.15,
  colorMode: 'kind',
})
await engine.loading

const instances = []
scene.root.traverse(object => { if (object.isInstancedMesh) instances.push(object) })
const pipes = instances.find(object => object.name === 'network-pipes')
assert.ok(pipes, 'network pipe instances are attached')
assert.equal(pipes.count, 4, 'all selected network segments are active')
assert.equal(pipes.material.vertexColors, false, 'pipe colors do not depend on a vertex color attribute')
assert.equal(pipes.material.color.getHex(), 0xffffff, 'the white base material preserves instance colors')
assert.equal(pipes.material.toneMapped, false, 'pipe legend colors bypass tone mapping')
assert.equal(pipes.material.transparent, false, 'opaque pipe material avoids transparent sorting and blending')
assert.equal(pipes.material.depthTest, true, 'pipes still depth-test against opaque scene geometry')
assert.equal(pipes.material.depthWrite, true, 'opaque pipes write depth for intersecting network segments')
assert.equal(pipes.renderOrder, 4, 'pipes retain a render order after the surface layer')
assert.ok(pipes.instanceColor && pipes.instanceColor.version > 0, 'pipe instance colors were uploaded')
assert.equal(pipes.instanceColor.count, pipes.count, 'every active pipe has a color attribute slot')
assert.ok(pipes.instanceMatrix.version > 0, 'pipe instance matrices were uploaded')
assert.ok(pipes.frustumCulled && pipes.boundingSphere, 'completed pipe bounds are ready for culling')

const expectedColors = { WS: P.lineSludge, YS: P.lineWater, HL: 0xb37feb }
const visibleColorCounts = new Map()
for (let index = 0; index < pipes.count; index++) {
  const entry = pipes.userData.pipeEntries[index]
  const actualColor = new THREE.Color()
  pipes.getColorAt(index, actualColor)
  const actual = actualColor.getHex()
  const expected = expectedColors[entry.pipe.kind]
  assert.equal(actual, expected, entry.pipe.kind + ' segment keeps its legend color regardless of risk score')
  assert.notEqual(actual, 0xff4d4f, 'kind mode never paints a whole pipe red from its risk score')
  assert.ok(actualColor.r > 0.02 || actualColor.g > 0.02 || actualColor.b > 0.02, entry.pipe.kind + ' instance color is not black')
  visibleColorCounts.set(expected, (visibleColorCounts.get(expected) || 0) + 1)
  const matrix = new THREE.Matrix4(), scale = new THREE.Vector3(), center = pipes.geometry.boundingSphere.center.clone()
  pipes.getMatrixAt(index, matrix)
  center.applyMatrix4(matrix)
  scale.setFromMatrixScale(matrix)
  const instanceRadius = pipes.geometry.boundingSphere.radius * Math.max(scale.x, scale.y, scale.z)
  assert.ok(center.distanceTo(pipes.boundingSphere.center) + instanceRadius <= pipes.boundingSphere.radius + 1e-4, entry.pipe.kind + ' instance geometry is enclosed by the final bounding sphere')
}
for (const color of [P.lineSludge, P.lineWater, 0xb37feb]) assert.ok(visibleColorCounts.get(color) > 0, 'each pipe kind color has an active instance')

const road = []
scene.root.traverse(object => { if (object.name === 'surface-road') road.push(object) })
assert.equal(road.length, 1, 'the surface ground is present')
assert.equal(road[0].material.transparent, true, 'the surface ground is translucent')
assert.equal(road[0].material.opacity, 0.15, 'the surface ground uses the default alpha')
assert.equal(road[0].material.depthWrite, false, 'the transparent ground does not occlude underground depth tests')
assert.equal(road[0].renderOrder, 1, 'the surface keeps its configured render order')
assert.equal(road[0].material.clippingPlanes, null, 'the road surface remains unclipped')
assert.equal(pipes.material.transparent, false, 'pipes use the opaque render queue beneath the transparent ground')

for (const name of ['network-manhole-shafts', 'network-manhole-covers']) {
  const manholes = instances.find(object => object.name === name)
  assert.ok(manholes, name + ' are attached')
  assert.equal(manholes.count, 1, name + ' has the selected manhole instance')
  assert.ok(manholes.instanceMatrix.version > 0 && manholes.boundingSphere, name + ' has active matrices and bounds')
  assert.equal(manholes.visible, true, name + ' remains visible')
  assert.equal(manholes.material.color.getHex(), 0x98a5aa, name + ' uses the subdued manhole gray')
  assert.equal(manholes.material.opacity, 0.32, name + ' stays translucent to reduce pipe occlusion')
  assert.equal(manholes.material.toneMapped, false, name + ' bypasses tone mapping')
}
const shaft = instances.find(object => object.name === 'network-manhole-shafts')
const shaftMatrix = new THREE.Matrix4(), shaftScale = new THREE.Vector3()
shaft.getMatrixAt(0, shaftMatrix); shaftScale.setFromMatrixScale(shaftMatrix)
assert.ok(Math.abs(shaftScale.y - 2.15) < 1e-5, 'the manhole shaft reaches the nearest storm pipe burial depth')
const arrowMesh = instances.find(object => object.name === 'static-flow-directions')
assert.ok(arrowMesh?.count > 0 && arrowMesh.count <= 72, 'static flow arrows are generated within their instance budget')
assert.equal(arrowMesh.material, pipes.material, 'flow arrows reuse the shared pipe material')
for (const mesh of instances.filter(object => object.count > 0)) {
  assert.ok(mesh.visible && mesh.layers.mask === 1, mesh.name + ' remains visible on the default camera layer')
  assert.ok(mesh.instanceMatrix.version > 0 && mesh.boundingSphere, mesh.name + ' has uploaded matrices and a final bound')
  mesh.geometry.computeBoundingSphere()
  for (let index = 0; index < mesh.count; index++) {
    const matrix = new THREE.Matrix4(), scale = new THREE.Vector3(), center = mesh.geometry.boundingSphere.center.clone()
    mesh.getMatrixAt(index, matrix); center.applyMatrix4(matrix); scale.setFromMatrixScale(matrix)
    const instanceRadius = mesh.geometry.boundingSphere.radius * Math.max(scale.x, scale.y, scale.z)
    assert.ok(center.distanceTo(mesh.boundingSphere.center) + instanceRadius <= mesh.boundingSphere.radius + 1e-4, mesh.name + ' bounding sphere contains instance ' + index)
  }
}

assert.equal(engine.clipY, 0.2, 'the default underground clip depth is retained')
const activeClip = pipes.material.clippingPlanes?.[0]
assert.ok(activeClip, 'the clip plane is installed on completed pipe meshes')
for (const entry of pipes.userData.pipeEntries) {
  assert.ok(activeClip.distanceToPoint(entry.a) >= 0 && activeClip.distanceToPoint(entry.b) >= 0, 'the default +0.2 clip plane keeps underground endpoints on the retained side')
}
const alertMesh = instances.find(object => object.name === 'network-alert-markers')
assert.ok(alertMesh?.count > 0, 'alert cones use a distinct instanced mesh path')
assert.equal(alertMesh.material.transparent, true, 'alert cones retain their independent translucent material')
assert.ok(alertMesh.material.clippingPlanes?.length, 'completed alert markers receive the same clip plane traversal')
const riskMarkers = instances.find(object => object.name === 'network-risk-markers')
assert.equal(riskMarkers?.count, 1, 'high risk pipes in kind mode get a sparse red alert marker')
assert.equal(riskMarkers.material.color.getHex(), 0xff4d4f, 'risk is expressed by a marker while kind pipe color stays categorical')
assert.equal(engine.tickOptions?.continuous, false, 'static network rendering remains on demand')
assert.equal(scene.empty, false, 'the synthetic network is not treated as empty')
const debug = globalThis.window.__net3dDebug?.()
assert.ok(debug, 'the read-only diagnostic hook is enabled by debug3d=1')
assert.equal(debug.clipY, 0.2, 'the diagnostic snapshot reports the default clip value')
assert.ok(debug.synchronousSetupMs >= 0 && debug.maxPipeBuildSliceMs <= 20, 'the diagnostic reports setup and bounded pipe slices')
assert.ok(debug.layers.some(layer => layer.name === 'geology-and-network' && layer.visible), 'the diagnostic reports network layers')
assert.ok(debug.meshes.some(mesh => mesh.name === 'network-pipes' && mesh.count === 4 && mesh.sampleInstanceColors.length > 0), 'the diagnostic reports pipe instance colors and counts')
assert.deepEqual(debug.pipeTypes, { sewer: 2, storm: 1, other: 1 }, 'the diagnostic reports selected pipe counts by type')
assert.deepEqual(debug.colorHistogram, { '#f59e0b': 2, '#38bdf8': 1, '#b37feb': 1 }, 'the diagnostic reports the kind color histogram')
assert.deepEqual(debug.pipeDiameterRangeMm, { min: 300, max: 600 }, 'the diagnostic reports the selected pipe diameter range')
assert.ok(debug.pipeRadiusRange.min < debug.pipeRadiusRange.max, 'larger pipe diameters produce larger world radii')
assert.equal(debug.pipeWidthPixels.min, 2.5, 'pipe width has a 2.5-pixel minimum diameter')
assert.equal(debug.pipeWidthPixels.max, 10, 'pipe width has a 10-pixel maximum diameter')
assert.equal(debug.labelLimit, 14, 'the label cap remains within the presentation limit')
assert.ok(debug.labelVisibleCount <= 14 && engine.labels.length === debug.labelVisibleCount, 'screen-space selection and mounted labels stay within the cap')
for (let i = 0; i < debug.labelPlacements.length; i++) for (let j = i + 1; j < debug.labelPlacements.length; j++) {
  const a = debug.labelPlacements[i], b = debug.labelPlacements[j], gap = debug.labelCollisionGapPixels
  assert.ok(a.x >= b.x + b.w + gap || b.x >= a.x + a.w + gap || a.y >= b.y + b.h + gap || b.y >= a.y + a.h + gap, 'visible manhole labels do not overlap in screen space')
}
assert.ok(debug.phaseTimings.some(item => item.name === 'choose-pipes'), 'debug timing includes pipe selection')
assert.ok(debug.phaseTimings.some(item => item.name === 'set-labels'), 'debug timing includes DOM label creation')
assert.ok(debug.phaseTimings.some(item => item.name === 'clip-loaded-batch'), 'debug timing includes clipping before shared material preparation')
assert.ok(debug.phaseTimings.some(item => item.name === 'on-done-progress'), 'debug timing includes progressive completion work')
scene.dispose()

const manyLines = Array.from({ length: 420 }, (_, index) => {
  const kinds = ['WS', 'YS', 'HL'], kind = kinds[index % kinds.length]
  const x = 121 + index % 21 * 0.0001, y = 31 + Math.floor(index / 21) * 0.0001
  const coords = Array.from({ length: 10 }, (_, point) => [x + point * 0.00001, y + Math.sin(point * 0.8) * 0.000008])
  return ['pipe-' + index, kind, 300 + index % 4 * 100, index % 4 ? 95 : 5.56, coords]
})
const coverageScene = createUndergroundNetScene(engine, { lines: manyLines, colorMode: 'risk' })
await engine.loading
const coverageDebug = globalThis.window.__net3dDebug?.()
const coveragePipes = []
coverageScene.root.traverse(object => { if (object.name === 'network-pipes') coveragePipes.push(object) })
assert.equal(coverageDebug.selectedPipeCount, 380, 'pipeline selection caps pipe rows rather than input vertices')
assert.equal(coverageDebug.pipeTypes.sewer > 0 && coverageDebug.pipeTypes.storm > 0 && coverageDebug.pipeTypes.other > 0, true, 'the row budget includes each available pipe kind')
assert.ok(coverageDebug.pipeSpatialCells > 20, 'the row budget spreads selected pipes across the network area')
assert.equal(coveragePipes[0].count, 1520, 'long polylines are simplified to at most four instances per selected pipe')
assert.ok(coveragePipes[0].count <= coverageDebug.pipeInstanceLimit, 'pipe instances stay within the renderer budget')
const coverageJoints = []
coverageScene.root.traverse(object => { if (object.name === 'network-pipe-joints') coverageJoints.push(object) })
assert.ok(coverageJoints[0]?.count > 0, 'bent pipe segments receive instanced elbow connectors')
assert.equal(coverageJoints[0].material, coveragePipes[0].material, 'elbow connectors reuse the shared pipe material')
assert.ok(coverageDebug.flowArrowCount > 0 && coverageDebug.flowArrowCount <= coverageDebug.flowArrowLimit, 'coverage network has bounded static flow arrows')
assert.ok(coverageDebug.labelVisibleCount <= 14, 'camera-space label filtering stays within the presentation cap')
for (let i = 0; i < coverageDebug.labelPlacements.length; i++) for (let j = i + 1; j < coverageDebug.labelPlacements.length; j++) {
  const a = coverageDebug.labelPlacements[i], b = coverageDebug.labelPlacements[j], gap = coverageDebug.labelCollisionGapPixels
  assert.ok(a.x >= b.x + b.w + gap || b.x >= a.x + a.w + gap || a.y >= b.y + b.h + gap || b.y >= a.y + a.h + gap, 'coverage labels remain screen-space separated')
}
assert.deepEqual(coverageDebug.materialTypes, ['LineBasicMaterial', 'MeshBasicMaterial'], 'the scene introduces no new material shader types')
assert.ok(coverageDebug.colorHistogram['#ff4d4f'] > 0 && coverageDebug.colorHistogram['#49dcb1'] > 0, '0–100 risk scores map to the risk palette')
assert.ok(coverageDebug.phaseTimings.every(item => item.durationMs >= 0), 'debug timing reports nonnegative phase durations')
coverageScene.dispose()

const fallbackScene = createUndergroundNetScene(engine, { lines, colorMode: 'kind' })
await engine.loading
const fallbackDebug = globalThis.window.__net3dDebug?.()
const fallbackMeshes = []
fallbackScene.root.traverse(object => { if (object.isInstancedMesh) fallbackMeshes.push(object) })
assert.ok(fallbackDebug.manholes.fallbackCount > 0, 'pipe endpoints synthesize fallback manholes when no manhole data arrives')
assert.ok(fallbackMeshes.find(object => object.name === 'network-manhole-shafts')?.count > 0, 'fallback manhole shafts are instanced and visible')
assert.ok(fallbackMeshes.find(object => object.name === 'network-manhole-covers')?.count > 0, 'fallback manhole covers are instanced and visible')
assert.ok(fallbackDebug.manholes.selectedCount <= 120, 'manhole selection obeys MAX_MANHOLES')
fallbackScene.dispose()

const networkSource = readFileSync(new URL('../Network.jsx', import.meta.url), 'utf8')
const twinSource = readFileSync(new URL('../Twin.jsx', import.meta.url), 'utf8')
const componentSource = readFileSync(new URL('./UndergroundNet3D.jsx', import.meta.url), 'utf8')
assert.match(networkSource, /stageMode === '3d' && viewport[\s\S]{0,180}loadMh\(\{ ...viewport, z: Math.max\(viewport.z \|\| 0, MANHOLE_MIN_Z\) \}\)/, 'opening network 3D requests manholes at the required zoom')
assert.match(twinSource, /stageMode === '3d' && viewport[\s\S]{0,180}loadMh\(\{ ...viewport, z: Math.max\(viewport.z \|\| 0, MANHOLE_MIN_Z\) \}\)/, 'opening Twin 3D requests manholes at the required zoom')
assert.match(twinSource, /UndergroundNet3D lines=\{geo\?.lines\} manholes=\{mhList\}/, 'Twin passes loaded manholes into the 3D scene')
assert.match(componentSource, /hasOtherPipes[\s\S]*\? \[\['#b37feb', '其他管线'\]\] : \[\]/, 'the kind legend omits the unused other-pipe category')
if (previousWindow === undefined) delete globalThis.window
else globalThis.window = previousWindow
process.stdout.write('地下管网 3D 检查通过：管道条数覆盖、分类着色、风险分值解析、检查井加载与兜底、实例上限、长任务诊断、默认裁剪和按需渲染。\n')
