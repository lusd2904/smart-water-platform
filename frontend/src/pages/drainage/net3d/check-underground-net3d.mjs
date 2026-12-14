import assert from 'node:assert/strict'
import * as THREE from 'three'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { createUndergroundNetScene } from './UndergroundNetScene.js'

const root = new THREE.Group()
const canvas = { addEventListener() {}, removeEventListener() {} }
const engine = {
  root,
  scene: root,
  camera: new THREE.PerspectiveCamera(),
  renderer: { domElement: canvas },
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
  setLabels() {},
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

const lines = [
  ['sewer', 'WS', 450, 0.1, [[121.0000, 31.0000], [121.0010, 31.0000]]],
  ['storm', 'YS', 600, 0.1, [[121.0000, 31.0005], [121.0010, 31.0005]]],
  ['other', 'HL', 300, 0.1, [[121.0000, 31.0010], [121.0010, 31.0010]]],
  ['alert', 'WS', 500, 0.9, [[121.0000, 31.0015], [121.0010, 31.0015]]],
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
  const expected = entry.pipe.risk >= 0.6 ? 0xff4d4f : expectedColors[entry.pipe.kind]
  assert.equal(actual, expected, entry.pipe.kind + ' segment keeps its legend or alert color')
  assert.ok(actualColor.r > 0.02 || actualColor.g > 0.02 || actualColor.b > 0.02, entry.pipe.kind + ' instance color is not black')
  visibleColorCounts.set(expected, (visibleColorCounts.get(expected) || 0) + 1)
  const matrix = new THREE.Matrix4(), scale = new THREE.Vector3(), center = pipes.geometry.boundingSphere.center.clone()
  pipes.getMatrixAt(index, matrix)
  center.applyMatrix4(matrix)
  scale.setFromMatrixScale(matrix)
  const instanceRadius = pipes.geometry.boundingSphere.radius * Math.max(scale.x, scale.y, scale.z)
  assert.ok(center.distanceTo(pipes.boundingSphere.center) + instanceRadius <= pipes.boundingSphere.radius + 1e-4, entry.pipe.kind + ' instance geometry is enclosed by the final bounding sphere')
}
for (const color of [P.lineSludge, P.lineWater, 0xb37feb, 0xff4d4f]) assert.ok(visibleColorCounts.get(color) > 0, 'each pipe legend color has an active instance')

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
  assert.equal(manholes.material.color.getHex(), 0xd8e4ec, name + ' retains the bright legend gray')
  assert.equal(manholes.material.toneMapped, false, name + ' bypasses tone mapping')
}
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
assert.equal(engine.tickOptions?.continuous, false, 'static network rendering remains on demand')
assert.equal(scene.empty, false, 'the synthetic network is not treated as empty')
const debug = globalThis.window.__net3dDebug?.()
assert.ok(debug, 'the read-only diagnostic hook is enabled by debug3d=1')
assert.equal(debug.clipY, 0.2, 'the diagnostic snapshot reports the default clip value')
assert.ok(debug.synchronousSetupMs >= 0 && debug.maxPipeBuildSliceMs <= 20, 'the diagnostic reports setup and bounded pipe slices')
assert.ok(debug.layers.some(layer => layer.name === 'geology-and-network' && layer.visible), 'the diagnostic reports network layers')
assert.ok(debug.meshes.some(mesh => mesh.name === 'network-pipes' && mesh.count === 4 && mesh.sampleInstanceColors.length > 0), 'the diagnostic reports pipe instance colors and counts')
scene.dispose()
if (previousWindow === undefined) delete globalThis.window
else globalThis.window = previousWindow
process.stdout.write('地下管网 3D 检查通过：四类管线颜色、实例矩阵与包围球、默认裁剪、地面深度、检查井、诊断钩子和按需渲染。\n')
