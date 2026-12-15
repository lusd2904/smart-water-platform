import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import * as THREE from 'three'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { createUndergroundNetScene, createUndergroundNetViews } from './UndergroundNetScene.js'

const root = new THREE.Group()
const canvas = { clientWidth: 1280, clientHeight: 720, addEventListener() {}, removeEventListener() {} }
const controlListeners = new Map()
const compileRecords = []
const linkRecords = []
const renderRecords = []
let compilingSceneRoot = null
const mockPrograms = new Map()
let lastRenderClipPlanes = 0
let mockScissor = [0, 0, 1280, 720], mockViewport = [0, 0, 1280, 720], mockScissorTest = false
const mockProgramKey = (object, material, clippingPlanes, side = material.side) => [material.type, !!object.isInstancedMesh, !!object.instanceColor, clippingPlanes, !!material.transparent, side].join(':')
const mockProgramSides = material => material.transparent && material.side === THREE.DoubleSide && !material.forceSinglePass ? [THREE.BackSide, THREE.FrontSide] : [material.side]
const addMockProgram = (renderer, key, material, visibleCount) => {
  if (mockPrograms.has(key)) return false
  const program = {
    cacheKey: key,
    name: material.name || material.type || 'unknown',
    program: { getUniforms() { linkRecords.push({ visible: compilingSceneRoot?.visible, visibleCount, cacheKey: key }) } },
  }
  mockPrograms.set(key, program); renderer.info.programs.push(program)
  return true
}
const engine = {
  root,
  scene: root,
  camera: new THREE.PerspectiveCamera(),
  host: { clientWidth: 1280, clientHeight: 720 },
  renderer: {
    domElement: canvas,
    info: { programs: [] },
    toneMapping: THREE.NoToneMapping,
    outputColorSpace: THREE.SRGBColorSpace,
    getRenderTarget() { return null },
    getScissorTest() { return mockScissorTest },
    getScissor(target) { return target.set(...mockScissor) },
    getViewport(target) { return target.set(...mockViewport) },
    setScissorTest(value) { mockScissorTest = value },
    setScissor(x, y, width, height) { mockScissor = [x, y, width, height] },
    setViewport(x, y, width, height) { mockViewport = [x, y, width, height] },
    compile(batch, camera, targetScene) {
      const materialObjects = []
      batch.traverse(object => {
        if (!object.geometry || !object.material || object.isInstancedMesh && object.count === 0) return
        const materials = Array.isArray(object.material) ? object.material : [object.material]
        for (const material of materials) if (material) materialObjects.push({ object, material })
      })
      for (const { object, material } of materialObjects) for (const side of mockProgramSides(material)) addMockProgram(this, mockProgramKey(object, material, lastRenderClipPlanes, side), material, materialObjects.length)
      compileRecords.push({ targetScene: batch === engine.scene, visibleObjects: materialObjects.length, visibleRoot: compilingSceneRoot?.visible, clippingPlanes: lastRenderClipPlanes, objectNames: materialObjects.map(({ object }) => object.name || object.type) })
    },
    render(batch, camera) {
      const visibleObjects = []
      batch.traverse(object => {
        if (!object.geometry || !object.material || object.isInstancedMesh && object.count === 0) return
        let visible = true
        for (let parent = object; parent; parent = parent.parent) if (!parent.visible) { visible = false; break }
        if (visible) visibleObjects.push(object)
      })
      const before = this.info.programs.length, visibleRootObjects = visibleObjects.filter(object => compilingSceneRoot?.getObjectById(object.id))
      let renderedClippingPlanes = 0
      for (const object of visibleObjects) {
        const materials = Array.isArray(object.material) ? object.material : [object.material]
        for (const material of materials) {
          if (!material) continue
          renderedClippingPlanes = material.clippingPlanes?.length || 0
          for (const side of mockProgramSides(material)) addMockProgram(this, mockProgramKey(object, material, renderedClippingPlanes, side), material, visibleObjects.length)
        }
      }
      lastRenderClipPlanes = renderedClippingPlanes
      renderRecords.push({ defaultTarget: this.getRenderTarget() === null, visibleNames: visibleRootObjects.map(object => object.name || object.type), visibleRoot: compilingSceneRoot?.visible, newProgramCount: this.info.programs.length - before, scissorTest: mockScissorTest, scissor: [...mockScissor], viewport: [...mockViewport], clippingPlanes: renderedClippingPlanes })
    },
  },
  controls: {
    target: new THREE.Vector3(),
    addEventListener(type, listener) { const listeners = controlListeners.get(type) || new Set(); listeners.add(listener); controlListeners.set(type, listeners) },
    removeEventListener(type, listener) { controlListeners.get(type)?.delete(listener) },
    dispatch(type) { for (const listener of controlListeners.get(type) || []) listener() },
  },
  markActive() {},
  pause(reason) { this.pausedFor = reason },
  resume(reason) { if (this.pausedFor === reason) this.pausedFor = null },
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
      if (!loader.cancelled) await options.onDone?.()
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
const firstSceneRenderStart = renderRecords.length
const scene = createUndergroundNetScene(engine, {
  lines,
  manholes: [['mh-1', 'MH-1', 'WS', 121.0005, 31.0005, 'normal', 4]],
  crossConnects: [{ lng: 121.0006, lat: 31.0006, kind: 'WS' }],
  shellAlpha: 0.15,
  colorMode: 'kind',
})
compilingSceneRoot = scene.root
await engine.loading
assert.equal(scene.root.visible, true, 'the network becomes visible after shader variants are warmed')
assert.equal(engine.pausedFor, null, 'the engine resumes after first-frame preparation')
const transparentDoubleSideMaterials = []
scene.root.traverse(object => { for (const material of (Array.isArray(object.material) ? object.material : [object.material])) if (material?.transparent && material.side === THREE.DoubleSide) transparentDoubleSideMaterials.push(material) })
assert.ok(transparentDoubleSideMaterials.length > 0 && transparentDoubleSideMaterials.every(material => material.forceSinglePass), 'transparent double-sided materials compile in one render pass')
const firstSceneWarmupRenders = renderRecords.slice(firstSceneRenderStart)
assert.ok(firstSceneWarmupRenders.length > 0 && firstSceneWarmupRenders.every(record => record.visibleRoot === true && record.visibleNames.length === 1), 'each warmup render reveals only its real network object')
assert.ok(firstSceneWarmupRenders.every(record => record.defaultTarget), 'warmup renders only into the default target')
assert.ok(firstSceneWarmupRenders.every(record => record.newProgramCount <= 1), 'each yielding warmup slice adds at most one program')
assert.ok(linkRecords.length > 0 && linkRecords.every(record => record.visible === true && record.visibleCount > 0), 'new programs synchronously check links while their real object is visible')
assert.equal(compileRecords.length, 0, 'warmup uses render because compile traverses hidden materials and cannot set clipping state')
assert.ok(firstSceneWarmupRenders.every(record => record.scissorTest && record.scissor.join(',') === '0,0,1,1' && record.viewport.join(',') === '0,0,1,1'), 'warmup renders use a one-pixel scissor and viewport')
assert.deepEqual(mockScissor, [0, 0, 1280, 720], 'warmup restores the prior scissor')
assert.deepEqual(mockViewport, [0, 0, 1280, 720], 'warmup restores the prior viewport')
assert.equal(mockScissorTest, false, 'warmup restores the prior scissor test')
assert.equal(engine.renderer.toneMapping, THREE.NoToneMapping, 'warmup preserves tone mapping')
assert.equal(engine.renderer.outputColorSpace, THREE.SRGBColorSpace, 'warmup preserves output color space')
const firstFrameProgramCount = engine.renderer.info.programs.length
assert.ok(firstFrameProgramCount <= 4, 'the visible network stays within the four-program target')
engine.renderer.render(engine.scene, engine.camera)
assert.equal(engine.renderer.info.programs.length, firstFrameProgramCount, 'the first visible frame adds no programs')
const compileProbeScene = new THREE.Scene(), compileProbeMaterial = new THREE.MeshBasicMaterial({ clippingPlanes: [new THREE.Plane(new THREE.Vector3(0, 1, 0), 1)] })
compileProbeMaterial.type = 'CompileProbeMaterial'
const compileProbe = new THREE.Mesh(new THREE.BoxGeometry(1, 1, 1), compileProbeMaterial)
compileProbe.name = 'hidden-compile-probe'; compileProbe.visible = false; compileProbeScene.add(compileProbe)
const compileProbeRenderer = { info: { programs: [] } }, originalRenderClipPlanes = lastRenderClipPlanes
lastRenderClipPlanes = 0
engine.renderer.compile.call(compileProbeRenderer, compileProbeScene, engine.camera)
assert.ok(compileRecords.at(-1).objectNames.includes('hidden-compile-probe') && compileRecords.at(-1).clippingPlanes === 0, 'mock compile traverses hidden materials and starts with clipping state at zero')
lastRenderClipPlanes = 1
engine.renderer.compile.call(compileProbeRenderer, compileProbeScene, engine.camera)
assert.equal(compileRecords.at(-1).clippingPlanes, 1, 'mock compile uses clipping state from the previous render')
assert.notEqual(compileProbeRenderer.info.programs[0].cacheKey, compileProbeRenderer.info.programs[1].cacheKey, 'mock compile keys programs with its stale clipping-plane count')
for (const program of compileProbeRenderer.info.programs) mockPrograms.delete(program.cacheKey)
lastRenderClipPlanes = originalRenderClipPlanes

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
assert.equal(pipes.frustumCulled, false, 'dynamic pipe widths bypass repeated bounding-sphere culling')
assert.ok(pipes.boundingSphere, 'pipe geometry retains its initial conservative bound')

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
  assert.equal(manholes.visible, name === 'network-manhole-covers', name + ' follows the distant shaft visibility rule')
  assert.equal(manholes.material.color.getHex(), 0x98a5aa, name + ' uses the subdued manhole gray')
  assert.equal(manholes.material.opacity, 0.2, name + ' stays subdued at the distant opening view')
  assert.equal(manholes.material.toneMapped, false, name + ' bypasses tone mapping')
}
const shaft = instances.find(object => object.name === 'network-manhole-shafts')
const shaftMatrix = new THREE.Matrix4(), shaftScale = new THREE.Vector3()
shaft.getMatrixAt(0, shaftMatrix); shaftScale.setFromMatrixScale(shaftMatrix)
assert.ok(Math.abs(shaftScale.y - .001) < 1e-5, 'distant manhole shafts collapse to small hidden instances')
for (const name of ['network-manhole-water', 'network-manhole-levels', 'network-manhole-junctions']) assert.equal(instances.find(object => object.name === name)?.visible, false, name + ' stays hidden in the distant view')
assert.equal(instances.find(object => object.name === 'network-manhole-covers')?.visible, true, 'only manhole covers remain visible in the distant manhole detail mode')
const defaultView = createUndergroundNetViews(engine.camera, scene.bounds).all
const defaultDistance = Math.hypot(...defaultView.position.map((value, index) => value - defaultView.target[index]))
const sceneSize = scene.bounds.getSize(new THREE.Vector3()), sceneSpan = Math.max(sceneSize.x, sceneSize.z, 12)
assert.ok(defaultDistance >= sceneSpan * .9, 'the default all view remains beyond the near manhole threshold without a 1.25 distance floor')
engine.camera.position.fromArray(defaultView.position); engine.controls.target.fromArray(defaultView.target); engine.controls.dispatch('change')
assert.equal(shaft.visible, false, 'the default all view keeps manhole shafts hidden')
engine.camera.position.copy(scene.bounds.getCenter(new THREE.Vector3()))
engine.controls.target.copy(scene.bounds.getCenter(new THREE.Vector3()))
engine.controls.dispatch('change')
assert.equal(shaft.visible, true, 'near camera views reveal the full manhole shafts')
for (const name of ['network-manhole-water', 'network-manhole-levels', 'network-manhole-junctions']) assert.equal(instances.find(object => object.name === name)?.visible, true, name + ' appears in a near camera view')
shaft.getMatrixAt(0, shaftMatrix); shaftScale.setFromMatrixScale(shaftMatrix)
assert.ok(Math.abs(shaftScale.y - 2.15) < 1e-5, 'the near shaft reaches the nearest storm pipe burial depth')
engine.camera.position.set(0, 160, 260); engine.controls.dispatch('change')
assert.equal(shaft.visible, false, 'returning to the distant view hides the shafts again')
for (const name of ['network-manhole-water', 'network-manhole-levels', 'network-manhole-junctions']) assert.equal(instances.find(object => object.name === name)?.visible, false, name + ' hides again in the distant view')
const arrowMesh = instances.find(object => object.name === 'static-flow-directions')
assert.ok(arrowMesh?.count > 0 && arrowMesh.count <= 72, 'static flow arrows are generated within their instance budget')
assert.equal(arrowMesh.material, pipes.material, 'flow arrows reuse the shared pipe material')
for (const mesh of instances.filter(object => object.count > 0)) {
  assert.ok((mesh.visible || ['network-manhole-shafts', 'network-manhole-water', 'network-manhole-levels', 'network-manhole-junctions', 'network-manhole-ladder-rungs', 'network-surge-markers'].includes(mesh.name)) && mesh.layers.mask === 1, mesh.name + ' follows its scene visibility and remains on the default camera layer')
  assert.ok(mesh.instanceMatrix.version > 0 && mesh.boundingSphere, mesh.name + ' has uploaded matrices and a final bound')
  mesh.geometry.computeBoundingSphere()
  if (['network-pipes', 'network-pipe-joints', 'static-flow-directions'].includes(mesh.name)) continue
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
const programAuditPulse = setInterval(() => engine.renderer.render(engine.scene, engine.camera), 100)
await new Promise(resolve => setTimeout(resolve, 3100))
clearInterval(programAuditPulse)
assert.equal(engine.renderer.info.programs.length, firstFrameProgramCount, 'visible frames add no programs during the three-second audit window')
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
assert.deepEqual(debug.pipeWidthPixels, { min: 3, max: 9 }, 'pipe width spans the 3 to 9 pixel tier range')
assert.equal(debug.pipeDiameterTiers.length, 4, 'diameters use four quantile tiers')
assert.ok(debug.pipeDiameterTiers.every(tier => tier.count === 1 && tier.widthPixels >= 3 && tier.widthPixels <= 9), 'each populated pipe diameter tier reports its count and width')
assert.ok(debug.programWarmup.count > 0 && debug.programWarmup.visibleAfterWarmup, 'all scene programs are warmed before the network becomes visible')
assert.ok(debug.programVariantLimit <= 4 && debug.programWarmup.variants.length <= debug.programVariantLimit, 'shader preparation stays within four real-object program variants')
assert.equal(debug.programWarmup.forcedLink, true, 'warmup synchronously checks program links after compilation')
assert.equal(debug.programWarmup.perProgramMs.length, debug.programWarmup.count, 'warmup reports duration for each forced program link')
assert.equal(debug.programWarmup.perProgramMs.reduce((count, item) => count + item.newProgramCount, 0), debug.programWarmup.newProgramCount, 'warmup diagnostics account for every newly linked program')
assert.ok(debug.programWarmup.perProgramMs.every(item => item.cacheHit || item.programs.every(program => program.cacheKey && Number.isFinite(program.linkDurationMs))), 'each newly linked program reports its cache key and link duration')
assert.ok(Number.isInteger(debug.programWarmup.newProgramCount) && debug.programWarmup.newProgramCount >= 0, 'warmup reports how many programs it added')
assert.ok(Number.isInteger(debug.programWarmup.cacheHitCount) && debug.programWarmup.cacheHitCount >= 0, 'warmup reports program cache hits')
assert.equal(debug.postRevealPrograms.maxDelta, 0, 'the renderer adds no programs after the scene is revealed')
assert.ok(debug.postRevealPrograms.observedMs >= 3000 && debug.postRevealPrograms.samples.length >= 10, 'requestAnimationFrame samples program counts for at least three seconds after reveal')
assert.ok(debug.postRevealPrograms.samples.at(-1).terminal && debug.postRevealPrograms.samples.every(sample => Number.isFinite(sample.count) && Number.isFinite(sample.delta)), 'the program audit ends with a terminal count and per-sample deltas')
assert.deepEqual(debug.postRevealPrograms.newPrograms, [], 'the post-reveal cache-key/name diff is empty when no new program is created')
assert.deepEqual(debug.programWarmup.errors, [], 'program warmup completes without compile errors')
process.stdout.write('默认场景预热变体：' + JSON.stringify(debug.programWarmup.variants) + '\n')
assert.ok(debug.programWarmup.variants.some(variant => variant.includes('instanceColor')), 'program preparation includes instanced pipe colors')
assert.ok(debug.meshes.some(mesh => mesh.materials.some(material => material.transparent)), 'transparent materials remain in the prepared scene')
assert.ok(debug.programWarmup.variants.some(variant => variant.includes(':1:')), 'program preparation includes the clipping variant')
assert.equal(debug.cameraWidthUpdate.intervalMs, 120, 'camera width recalculation is throttled')
assert.equal(debug.labelLimit, 14, 'the label cap remains within the presentation limit')
assert.ok(debug.labelVisibleCount <= 14 && engine.labels.length === debug.labelVisibleCount, 'screen-space selection and mounted labels stay within the cap')
assert.match(debug.manholes.labelShortfallReason || '', /only 1 manholes are available/, 'the label diagnostic explains why this one-manhole fixture cannot reach fourteen labels')
assert.ok(Number.isFinite(debug.framing.pipeScreenWidthRatio) && Number.isFinite(debug.framing.topBlankRatio) && Number.isFinite(debug.framing.bottomBlankRatio), 'camera projection reports the pipe framing ratios')
assert.ok(debug.groundMargin.x <= .080001 && debug.groundMargin.z <= .080001, 'the ground stays within an eight percent margin around the pipe footprint')
for (let i = 0; i < debug.labelPlacements.length; i++) for (let j = i + 1; j < debug.labelPlacements.length; j++) {
  const a = debug.labelPlacements[i], b = debug.labelPlacements[j], gap = debug.labelCollisionGapPixels
  assert.ok(a.x >= b.x + b.w + gap || b.x >= a.x + a.w + gap || a.y >= b.y + b.h + gap || b.y >= a.y + a.h + gap, 'visible manhole labels do not overlap in screen space')
}
assert.ok(debug.phaseTimings.some(item => item.name === 'choose-pipes'), 'debug timing includes pipe selection')
assert.ok(debug.phaseTimings.some(item => item.name === 'set-labels'), 'debug timing includes DOM label creation')
assert.ok(debug.phaseTimings.some(item => item.name === 'clip-loaded-batch'), 'debug timing includes clipping before shared material preparation')
assert.ok(debug.phaseTimings.some(item => item.name === 'prewarm-programs'), 'debug timing includes batched shader preparation')
scene.dispose()
const originalFrame = { width: canvas.clientWidth, height: canvas.clientHeight, hostWidth: engine.host.clientWidth, hostHeight: engine.host.clientHeight, aspect: engine.camera.aspect, fov: engine.camera.fov }
canvas.clientWidth = engine.host.clientWidth = 1886
canvas.clientHeight = engine.host.clientHeight = 888
engine.camera.aspect = 1886 / 888
engine.camera.fov = 32
engine.camera.updateProjectionMatrix()
const frameClusters = [[121, 31], [121.0028, 31.0002], [121.0002, 31.0026], [121.003, 31.0028]]
const framingLines = frameClusters.flatMap(([x, y], cluster) => Array.from({ length: 8 }, (_, index) => {
  const offset = (index - 3.5) * 0.000035
  return [`frame-${cluster}-${index}`, cluster % 2 ? 'YS' : 'WS', 250 + index * 100, index % 4 ? 15 : 92, [[x, y + offset], [x + 0.0011, y + offset], [x + 0.00115, y + offset + 0.00002]]]
}))
const framingScene = createUndergroundNetScene(engine, { lines: framingLines, colorMode: 'kind' })
compilingSceneRoot = framingScene.root
await engine.loading
const framingInsets = { top: .07, bottom: .17, left: .02, right: .02 }
const framingViews = createUndergroundNetViews(engine.camera, framingScene.bounds, framingInsets, framingScene.pipeEntries.flatMap(entry => [entry.a, entry.b]))
const framingDistance = Math.hypot(...framingViews.all.position.map((value, index) => value - framingViews.all.target[index]))
const framingSize = framingScene.bounds.getSize(new THREE.Vector3())
assert.ok(framingDistance >= Math.max(framingSize.x, framingSize.z, 12) * .9, 'the default wide view stays beyond the near manhole threshold')
engine.camera.position.fromArray(framingViews.all.position)
engine.camera.lookAt(new THREE.Vector3(...framingViews.all.target))
engine.camera.updateMatrixWorld(true)
engine.controls.target.fromArray(framingViews.all.target)
engine.controls.dispatch('change')
const framingDebug = globalThis.window.__net3dDebug?.()
assert.ok(framingDebug.framing.pipeScreenWidthRatio >= .75, `the 1886x888 multi-cluster view fills at least 75% width (got ${framingDebug.framing.pipeScreenWidthRatio})`)
assert.ok(framingDebug.framing.topBlankRatio <= .12, `the 1886x888 multi-cluster view leaves at most 12% top blank (got ${framingDebug.framing.topBlankRatio})`)
process.stdout.write('多簇取景实测：' + JSON.stringify({ pipeScreenWidthRatio: framingDebug.framing.pipeScreenWidthRatio, topBlankRatio: framingDebug.framing.topBlankRatio, distanceSceneSpanRatio: framingDebug.framing.distanceSceneSpanRatio, shortfallReason: framingDebug.framing.shortfallReason }) + '\n')
framingScene.dispose()
canvas.clientWidth = engine.host.clientWidth = originalFrame.width
canvas.clientHeight = engine.host.clientHeight = originalFrame.height
engine.camera.aspect = originalFrame.aspect
engine.camera.fov = originalFrame.fov
engine.camera.updateProjectionMatrix()

const manyLines = Array.from({ length: 420 }, (_, index) => {
  const kinds = ['WS', 'YS', 'HL'], kind = kinds[index % kinds.length]
  const x = 121 + index % 21 * 0.0001, y = 31 + Math.floor(index / 21) * 0.0001
  const coords = Array.from({ length: 10 }, (_, point) => [x + point * 0.00001, y + Math.sin(point * 0.8) * 0.000008])
  return ['pipe-' + index, kind, 300 + index % 4 * 100, index % 4 ? 95 : 5.56, coords]
})
const coverageScene = createUndergroundNetScene(engine, { lines: manyLines, colorMode: 'risk' })
compilingSceneRoot = coverageScene.root
await engine.loading
const coverageDebug = globalThis.window.__net3dDebug?.()
const coveragePipes = []
coverageScene.root.traverse(object => { if (object.name === 'network-pipes') coveragePipes.push(object) })
assert.equal(coverageDebug.selectedPipeCount, 380, 'pipeline selection caps pipe rows rather than input vertices')
assert.equal(coverageDebug.pipeTypes.sewer > 0 && coverageDebug.pipeTypes.storm > 0 && coverageDebug.pipeTypes.other > 0, true, 'the row budget includes each available pipe kind')
assert.ok(coverageDebug.pipeSpatialCells > 20, 'the row budget spreads selected pipes across the network area')
assert.equal(coveragePipes[0].count, 1520, 'long polylines are simplified to at most four instances per selected pipe')
assert.ok(coveragePipes[0].count <= coverageDebug.pipeInstanceLimit, 'pipe instances stay within the renderer budget')
assert.ok(coverageDebug.pipeDiameterTiers.every(tier => tier.count > 0), 'the real pipe distribution fills each quantile tier')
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
const connectedLines = Array.from({ length: 450 }, (_, index) => {
  const x = 121 + index * 0.0001
  return ['connected-' + index, 'WS', 900, 0, [[x, 31], [x + 0.0001, 31]]]
}).concat(Array.from({ length: 80 }, (_, index) => {
  const x = 123 + index * 0.0002, y = 32 + index * 0.0002
  return ['isolated-' + index, 'WS', 250, 0, [[x, y], [x + 0.00008, y]]]
}))
const connectedScene = createUndergroundNetScene(engine, { lines: connectedLines, colorMode: 'kind' })
compilingSceneRoot = connectedScene.root
await engine.loading
const connectedPipeMeshes = []
connectedScene.root.traverse(object => { if (object.name === 'network-pipes') connectedPipeMeshes.push(object) })
const connectedIds = [...new Set(connectedPipeMeshes[0].userData.pipeEntries.map(entry => entry.pipe.id))]
assert.equal(connectedIds.length, 380, 'the connected network still respects the pipe row budget')
assert.ok(connectedIds.every(id => String(id).startsWith('connected-')), 'selection follows the large connected main before isolated spatial noise')
connectedScene.dispose()

const fallbackScene = createUndergroundNetScene(engine, { lines, colorMode: 'kind' })
compilingSceneRoot = fallbackScene.root
await engine.loading
const fallbackDebug = globalThis.window.__net3dDebug?.()
const fallbackMeshes = []
fallbackScene.root.traverse(object => { if (object.isInstancedMesh) fallbackMeshes.push(object) })
assert.ok(fallbackDebug.manholes.fallbackCount > 0, 'pipe endpoints synthesize fallback manholes when no manhole data arrives')
assert.ok(fallbackMeshes.find(object => object.name === 'network-manhole-shafts')?.count > 0 && !fallbackMeshes.find(object => object.name === 'network-manhole-shafts')?.visible, 'fallback manhole shafts are instanced and hidden in the distant view')
assert.ok(fallbackMeshes.find(object => object.name === 'network-manhole-covers')?.count > 0, 'fallback manhole covers are instanced and visible')
assert.ok(fallbackDebug.manholes.selectedCount <= 120, 'manhole selection obeys MAX_MANHOLES')
fallbackScene.dispose()
const budgetProgress = []
const budgetScene = createUndergroundNetScene(engine, { lines, colorMode: 'kind', onLoadProgress: value => budgetProgress.push(value) })
compilingSceneRoot = budgetScene.root
for (let index = 0; index < 6; index++) {
  const material = new THREE.MeshBasicMaterial({ color: 0x334455 + index })
  material.type = 'BudgetMaterial' + index
  const object = new THREE.Mesh(new THREE.BoxGeometry(1, 1, 1), material)
  object.name = 'budget-variant-' + index
  budgetScene.root.add(object)
}
await engine.loading
const budgetDebug = globalThis.window.__net3dDebug?.()
assert.ok(budgetScene.root.visible && engine.pausedFor === null && budgetProgress.includes(100), 'program budget overflow still reveals the network, resumes the engine, and completes progress')
assert.ok(budgetDebug.programWarmup.variants.length > budgetDebug.programVariantLimit && budgetDebug.programWarmup.errors.some(error => error.includes('program variant budget exceeded')), 'budget overflow is reported while excess variants are skipped')
assert.ok(budgetDebug.programWarmup.count <= budgetDebug.programVariantLimit, 'budget overflow warms only variants within the limit')
budgetScene.dispose()

const networkSource = readFileSync(new URL('../Network.jsx', import.meta.url), 'utf8')
const twinSource = readFileSync(new URL('../Twin.jsx', import.meta.url), 'utf8')
const componentSource = readFileSync(new URL('./UndergroundNet3D.jsx', import.meta.url), 'utf8')
const sceneSource = readFileSync(new URL('./UndergroundNetScene.js', import.meta.url), 'utf8')
assert.match(networkSource, /stageMode === '3d' && viewport[\s\S]{0,180}loadMh\(\{ ...viewport, z: Math.max\(viewport.z \|\| 0, MANHOLE_MIN_Z\) \}\)/, 'opening network 3D requests manholes at the required zoom')
assert.match(twinSource, /stageMode === '3d' && viewport[\s\S]{0,180}loadMh\(\{ ...viewport, z: Math.max\(viewport.z \|\| 0, MANHOLE_MIN_Z\) \}\)/, 'opening Twin 3D requests manholes at the required zoom')
assert.match(twinSource, /UndergroundNet3D lines=\{geo\?.lines\} manholes=\{mhList\}/, 'Twin passes loaded manholes into the 3D scene')
assert.match(componentSource, /hasOtherPipes[\s\S]*\? \[\['#b37feb', '其他管线'\]\] : \[\]/, 'the kind legend omits the unused other-pipe category')
assert.match(sceneSource, /PIPE_WIDTHS_PIXELS = Object\.freeze\(\[3, 5, 7, 9\]\)/, 'relative pipe diameter tiers have distinct screen widths')
assert.match(sceneSource, /CAMERA_WIDTH_UPDATE_INTERVAL_MS = 120/, 'camera width updates use a fixed throttle interval')
assert.match(sceneSource, /const onCameraChange = \(\) => \{ updateManholeEmphasis\(\); scheduleScreenWidthUpdate\(\); scheduleLabelUpdate\(\) \}/, 'camera changes schedule throttled width and label work')
const widthUpdateSource = sceneSource.slice(sceneSource.indexOf('const updateScreenWidths ='), sceneSource.indexOf('const scheduleScreenWidthUpdate ='))
assert.match(widthUpdateSource, /PIPE_BUILD_SLICE_MS/, 'camera width work yields between bounded slices')
assert.doesNotMatch(widthUpdateSource, /computeBoundingSphere/, 'camera callbacks do not recalculate instance bounds')
const tickSource = sceneSource.slice(sceneSource.indexOf('engine?.setTick?.('), sceneSource.indexOf('const raycaster'))
assert.doesNotMatch(tickSource, /new THREE\.[A-Za-z]+Material|\.clone\(\)/, 'the runtime tick creates no materials after the first frame')
assert.doesNotMatch(sceneSource, /WaterEffects\.createSprayJet|WaterEffects\.createBeaconRing/, 'surge effects reuse the prepared mesh material')
const variantLimit = Number(sceneSource.match(/MAX_PROGRAM_VARIANTS = (\d+)/)?.[1])
assert.ok(Number.isInteger(variantLimit) && variantLimit <= 4, 'the source keeps shader variants within the four-program target')
assert.match(sceneSource, /material\.transparent && !material\.forceSinglePass[\s\S]*material\.forceSinglePass = true/, 'transparent double-sided variants avoid separate front and back programs')
assert.match(sceneSource, /renderer\.getRenderTarget\(\) !== null[\s\S]*renderer\.render\(engine\.scene, engine\.camera\)[\s\S]*forceProgramLink\(entry\)[\s\S]*setTimeout\(resolve, 0\)/, 'real scene variants render and synchronously check links between yielding batches')
assert.match(sceneSource, /renderScene\.traverse\(item => visibility\.push\(\[item, item\.visible\]\)\)[\s\S]*for \(let item = object; item; item = item\.parent\)[\s\S]*renderScene\.traverse\(item => \{[\s\S]*item\.visible = visiblePath\.has\(item\)[\s\S]*for \(const \[item, visible\] of visibility\) item\.visible = visible/, 'each render batch reveals one real object path and restores visibility')
assert.match(sceneSource, /renderer\.setScissorTest\?\.\(true\)[\s\S]*renderer\.setScissor\?\.\(0, 0, 1, 1\)[\s\S]*renderer\.setViewport\?\.\(0, 0, 1, 1\)[\s\S]*rendererState\.scissorTest/, 'program warmup limits draws and restores renderer viewport state')
assert.doesNotMatch(sceneSource, /WebGLRenderTarget|setRenderTarget/, 'shader preparation never creates or switches render targets')
assert.match(sceneSource, /requestFrame = globalThis\.requestAnimationFrame[\s\S]*MIN_PROGRAM_AUDIT_SAMPLES[\s\S]*terminal: true/, 'the three-second program audit uses animation frames and takes a terminal sample')
assert.match(sceneSource, /samples\.push\(\{ timeMs: elapsedMs, count, delta \}\)/, 'each program audit sample records the count and delta')
assert.match(sceneSource, /newPrograms: \[\][\s\S]*baselineIds[\s\S]*diagnostics\.postRevealPrograms\.newPrograms/, 'the reveal audit records the cache-key/name difference')
assert.match(sceneSource, /MANHOLE_NEAR_DISTANCE_RATIO[\s\S]*minimumDistance = label === '地下透视全景'/, 'the default camera remains outside the near-manhole threshold')
assert.match(sceneSource, /waterMesh\.visible = near; barMesh\.visible = near; junctions\.visible = near/, 'far manhole details hide water columns and rings together with shafts')
assert.match(sceneSource, /pipeScreenWidthRatio,[\s\S]*topBlankRatio,[\s\S]*bottomBlankRatio,[\s\S]*shortfallReason/, 'framing diagnostics report projected envelope and any framing shortfall')
assert.match(sceneSource, /shaftMesh\.visible = near; coverMesh\.visible = true/, 'only manhole covers stay visible in distant mode')
assert.match(sceneSource, /const incident = new Map\(\)[\s\S]*expandNetworks\(familySeeds\)/, 'pipe rows are selected through endpoint-connected breadth-first expansion')
if (previousWindow === undefined) delete globalThis.window
else globalThis.window = previousWindow
process.stdout.write('地下管网 3D 检查通过：管道条数覆盖、分类着色、风险分值解析、检查井加载与兜底、实例上限、长任务诊断、默认裁剪和按需渲染。\n')
