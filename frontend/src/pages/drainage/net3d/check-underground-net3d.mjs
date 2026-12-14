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
  setClipY(value) { this.clipY = value },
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
const scene = createUndergroundNetScene(engine, {
  lines,
  manholes: [['mh-1', 'MH-1', 'WS', 121.0005, 31.0005, 'normal', 4]],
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
assert.ok(pipes.instanceColor && pipes.instanceColor.version > 0, 'pipe instance colors were uploaded')
assert.ok(pipes.instanceMatrix.version > 0, 'pipe instance matrices were uploaded')
assert.ok(pipes.frustumCulled && pipes.boundingSphere, 'completed pipe bounds are ready for culling')

const expectedColors = { WS: P.lineSludge, YS: P.lineWater, HL: 0xb37feb }
for (let index = 0; index < pipes.count; index++) {
  const entry = pipes.userData.pipeEntries[index]
  const actualColor = new THREE.Color()
  pipes.getColorAt(index, actualColor)
  const actual = actualColor.getHex()
  const expected = entry.pipe.risk >= 0.6 ? 0xff4d4f : expectedColors[entry.pipe.kind]
  assert.equal(actual, expected, entry.pipe.kind + ' segment keeps its legend or alert color')
}

for (const name of ['network-manhole-shafts', 'network-manhole-covers']) {
  const manholes = instances.find(object => object.name === name)
  assert.ok(manholes, name + ' are attached')
  assert.equal(manholes.count, 1, name + ' has the selected manhole instance')
  assert.ok(manholes.instanceMatrix.version > 0 && manholes.boundingSphere, name + ' has active matrices and bounds')
  assert.equal(manholes.visible, true, name + ' remains visible')
}

assert.equal(engine.clipY, 0.2, 'the default underground clip depth is retained')
assert.equal(engine.tickOptions?.continuous, false, 'static network rendering remains on demand')
assert.equal(scene.empty, false, 'the synthetic network is not treated as empty')
scene.dispose()
process.stdout.write('地下管网 3D 检查通过：管线颜色、实例矩阵、包围球、检查井与按需渲染。\n')
