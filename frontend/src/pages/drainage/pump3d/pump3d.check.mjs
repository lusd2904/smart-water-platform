import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import vm from 'node:vm'
import * as THREE from 'three'
import { createProgressiveLoader } from '../../../components/twin3d/asyncLoader.js'
import { prepareLowGpuProgramVariants } from './lowGpuRuntime.js'

const worldPath = new URL('./PumpStationWorld.js', import.meta.url)
const enginePath = new URL('../../../components/twin3d/TwinEngine.js', import.meta.url)

export async function checkPump3d() {
  const [world, engine] = await Promise.all([readFile(worldPath, 'utf8'), readFile(enginePath, 'utf8')])
  const tick = world.slice(world.indexOf('  tick('), world.indexOf('  disposeObject('))
  assert.match(world, /this\.engine\.setTick\?\.\(\(time, dt\) => this\.tick\(time, dt\), \{ continuous: false \}\)/)
  assert.match(world, /this\.waterSurfaces\.forEach/)
  assert.doesNotMatch(tick, /root\.traverse/)
  assert.doesNotMatch(tick, /new THREE\.(Vector3|Mesh|Material|Geometry)/)
  assert.match(world, /lastLevelEmitAt >= 200/)
  assert.match(world, /this\.emit\('level'/)
  assert.match(world, /this\.canvas\?\.removeEventListener\('click', this\.onClick\)/)
  assert.match(world, /this\.flow = \[\]/)
  assert.match(world, /this\.weather\?\.update/)
  assert.match(world, /parking-line[\s\S]*new THREE\.InstancedMesh\(trunkGeo, trunk, 12\)[\s\S]*outdoor-electrical-room[\s\S]*station-name-monument/, '白昼园区道路、停车、实例树木、配电房和站名碑')
  assert.match(world, /setTheme\('day'\)[\s\S]*sw:twin3d-theme/, '白昼默认与日夜事件监听')
  assert.match(world, /window\.__tw3dActiveTourHost/, '真场景导览宿主注册')
  assert.match(world, /addEventListener\('sw:twin3d-tour'/, '导览事件监听')
  assert.match(world, /storageWaterSurface[\s\S]*storageFillRatio[\s\S]*flowSpeedMult/, '暴雨同步抬升湿井、调蓄池并加速水流')
  const page = await readFile(new URL('./PumpStation3D.jsx', import.meta.url), 'utf8')
  assert.match(page, /StormSimBar scope="pump"/, '泵站使用唯一联动暴雨条')
  assert.doesNotMatch(page, /ps3d-rain-steps/, '泵站不重复渲染降雨档位')
  assert.match(engine, /if \(this\._frame == null && !this\.disposed && !document\.hidden\) this\._frame = requestAnimationFrame\(this\._animate\)/)
  assert.match(engine, /Number\.isFinite\(Number\(ms\)\)/)
  assert.match(engine, /setTick\(fn, \{ continuous = true \} = \{\}\)/)

  let now = 0, nextFrame = 0, renders = 0, weatherCreated = 0, weatherDisposed = 0
  const frames = new Map(), listeners = new Set(), levelEvents = []
  const document = { hidden: false }
  const context = {
    THREE, document, performance: { now: () => now },
    requestAnimationFrame: callback => { const id = ++nextFrame; frames.set(id, callback); return id },
    cancelAnimationFrame: id => frames.delete(id),
    createProgressiveLoader: () => ({ start() { return this }, cancel() {} }),
    WaterEffects: {
      createFlowPipe: () => ({ mesh: new THREE.Group(), update() {}, dispose() {} }),
      createWeatherAtmosphere: () => { weatherCreated++; return { update() {}, dispose() { weatherDisposed++ } } },
    },
    P: new Proxy({}, { get: () => 0 }), C: new Proxy({}, { get: () => 0 }),
  }
  const stripImports = source => source.replace(/^import .*$/gm, '')
  const constructorStart = engine.indexOf('  constructor(')
  const constructorEnd = engine.indexOf('  _wake =')
  assert.ok(constructorStart > 0 && constructorEnd > constructorStart)
  const engineCode = stripImports(engine.slice(0, constructorStart) + '  constructor() {}\n' + engine.slice(constructorEnd)).replace('export class', 'class')
  const worldCode = stripImports(world).replace(/const MODEL_LOADERS = .*\n/, 'const MODEL_LOADERS = {}\n').replace(/export (?=(class|function)\b)/g, '').replace(/export \{ VIEWS, MODEL_NAMES \}/, '')
  const { TwinEngine, PumpStationWorld } = vm.runInNewContext(engineCode + '\n' + worldCode + '\n;({ TwinEngine, PumpStationWorld })', context)
  const canvas = {
    clientWidth: 1886, clientHeight: 888,
    getBoundingClientRect: () => ({ width: 1886, height: 888, left: 0, top: 0 }),
    addEventListener: (name, callback) => listeners.add(callback),
    removeEventListener: (name, callback) => listeners.delete(callback),
  }
  const engineInstance = new TwinEngine()
  Object.assign(engineInstance, {
    disposed: false, t: 0, activeUntil: 0, animations: [], _frame: null, _progressiveLoaders: new Set(),
    host: { querySelectorAll: () => [], querySelector: () => canvas },
    root: new THREE.Group(), scene: new THREE.Scene(), camera: new THREE.PerspectiveCamera(),
    renderer: { domElement: canvas, shadowMap: {}, render: () => { renders++ } },
    labels: { clear() {}, add() {}, update() {} },
    controls: { enabled: false, target: new THREE.Vector3(), update() {} },
    setClipY() {}, setLabels() {}, setViews() {}, goView() {}, refreshShadow() {},
    setRoofCut() {}, setShellOpacity() {},
  })
  const station = new PumpStationWorld(engineInstance.host, {
    engine: engineInstance, station: { level: 1, stopLevel: 5, pumpsOn: 0 },
    onEvent: (type, value) => { if (type === 'level') levelEvents.push({ time: now, value: value.level }) },
  })
  assert.equal(listeners.size, 1, 'one world click listener')
  assert.equal(station.root.visible, false, 'pump scene stays hidden until progressive preparation completes')
  assert.ok(station.progressive, 'pump scene uses the shared progressive loader')
  assert.equal(engineInstance.tickContinuous, false)
  station.setSimulation({ rainOn: true })
  const originalTraverse = engineInstance.root.traverse
  engineInstance.root.traverse = () => { throw new Error('tick must not traverse the scene') }
  const pumpTick = engineInstance.tick
  engineInstance.tick = (time, dt) => { engineInstance.markActive(0); return pumpTick(time, dt) }
  engineInstance.controls.update = () => engineInstance.markActive(0)
  for (let frame = 1; frame <= 180 * 60; frame++) {
    now = frame * 1000 / 60
    assert.equal(frames.size, 1, 'one queued rAF throughout three simulated minutes')
    const [id, callback] = frames.entries().next().value
    frames.delete(id); callback(now)
    assert.equal(listeners.size, 1, 'ticks never add listeners')
  }
  assert.equal(renders, 180 * 60)
  assert.equal(frames.size, 1)
  assert.equal(weatherCreated, 2, 'rain curtains are layered and created once per layer')
  assert.ok(station.localRainRise <= 4, 'rain accumulation bounded by stop level')
  assert.ok(levelEvents.length <= 901, 'at most five changed-level events per second')
  for (let i = 1; i < levelEvents.length; i++) {
    assert.ok(levelEvents[i].time - levelEvents[i - 1].time >= 200)
    assert.ok(Math.abs(levelEvents[i].value - levelEvents[i - 1].value) >= .03)
  }
  engineInstance.controls.update = () => {}
  engineInstance.tick = pumpTick
  station.setSimulation({ rainOn: false, flushOn: false })
  for (let i = 0; i < 120 && frames.size; i++) {
    now += 1000 / 60
    const [id, callback] = frames.entries().next().value
    frames.delete(id); callback(now)
  }
  assert.equal(frames.size, 0, 'no dynamic content stops rendering')
  assert.equal(weatherDisposed, 2)
  engineInstance.markActive({ id: 'faulty-device' })
  assert.ok(Number.isFinite(engineInstance.activeUntil))
  engineInstance.root.traverse = originalTraverse
  station.dispose(); station.dispose()
  assert.equal(listeners.size, 0, 'cleanup removes listener once')
  assert.equal(engineInstance.tick, null)
  engineInstance._cancelFrame()
  assert.equal(frames.size, 0, 'all frames remain cancellable')
  engineInstance.setTick(() => false)
  assert.equal(engineInstance.tickContinuous, true, 'existing setTick callers remain continuous')
  assert.ok(engineInstance.activeUntil >= now + 1e9)
  engineInstance._cancelFrame()
  let completed = 0
  const loader = createProgressiveLoader(new THREE.Group(), [{ build: () => new THREE.Group() }], { onDone: () => completed++ })
  loader.start(); loader.start()
  await new Promise(resolve => setImmediate(resolve))
  loader.start()
  assert.equal(completed, 1, 'progressive loader completes once')
  // A renderer may link a background and an object program in one draw.
  // This must warn, release uniforms, and restore every render state rather than abort assembly.
  const warmScene = new THREE.Scene(), warmRoot = new THREE.Group()
  warmScene.add(warmRoot); warmRoot.visible = false
  const warmObject = new THREE.InstancedMesh(new THREE.BoxGeometry(), new THREE.MeshLambertMaterial(), 3)
  warmRoot.add(warmObject)
  const events = [], uniforms = [], viewport = new THREE.Vector4(7, 9, 640, 480), scissor = new THREE.Vector4(2, 3, 600, 450)
  let scissorTest = false, backgroundReady = false, resetCount = 0
  const warmRenderer = {
    info: { programs: [], reset() { resetCount++ } },
    getRenderTarget: () => null,
    getViewport: target => target.copy(viewport), getScissor: target => target.copy(scissor), getScissorTest: () => scissorTest,
    setViewport: (...args) => viewport.set(...args), setScissor: (...args) => scissor.set(...args), setScissorTest: value => { scissorTest = value },
    render() {
      const add = key => this.info.programs.push({ getUniforms: () => uniforms.push(key) })
      if (!backgroundReady) { backgroundReady = true; assert.equal(warmRoot.visible, false); add('background') }
      else { assert.equal(warmObject.count, 1); assert.equal(warmObject.geometry.drawRange.count, 3); add('object'); add('renderer-extra') }
    },
  }
  await prepareLowGpuProgramVariants({ lowGpu: true, renderer: warmRenderer, scene: warmScene, camera: new THREE.PerspectiveCamera(), options: { clipping: false }, _programVariantKey: () => 'instanced', _recordTiming: (kind, data) => events.push({ kind, data }) }, warmRoot)
  assert.equal(resetCount, 1)
  assert.ok(events.some(event => event.kind === 'program-per-task-warn' && event.data.programs === 2))
  assert.equal(events.some(event => event.kind === 'program-prewarm-error'), false)
  assert.deepEqual(uniforms, ['background', 'object', 'renderer-extra'])
  assert.equal(warmRoot.visible, false)
  assert.equal(warmObject.count, 3)
  assert.equal(warmObject.geometry.drawRange.count, Infinity)
  assert.deepEqual(viewport.toArray(), [7, 9, 640, 480])
  assert.deepEqual(scissor.toArray(), [2, 3, 600, 450])
  assert.equal(scissorTest, false)
  warmObject.geometry.dispose(); warmObject.material.dispose()
  return '泵站3D：180秒模拟帧单队列、tick零遍历、水位节流、监听清理、按需停帧及双程序预热恢复通过'
}

if (process.argv[1] === new URL(import.meta.url).pathname) process.stdout.write(await checkPump3d() + '\n')
