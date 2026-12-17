import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import * as THREE from 'three'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { WaterEffects } from '../../../components/twin3d/waterFx.js'
import * as model from './qualityModel.js'
import { chlorineColor, createChlorineFlow, createQualityBuoy } from './qualityFx.js'

const limits = { clFactory: 0.3, clTap: 0.05, turb: 1, phMin: 6.5, phMax: 8.5 }
const measured = value => ({ value, source: 'measured', isDemo: false, state: 'measured', q: 0, asOf: '2026-12-16T03:04:05Z' })
const point = (kind, values, extra = {}) => ({ kind, source: 'measured', isDemo: false, q: 0, readings: Object.fromEntries(Object.entries(values).map(([key, value]) => [key, measured(value)])), ...extra })
for (const missing of [undefined, null, '', '  ', NaN, Infinity, 'invalid']) assert.equal(model.valueOf(missing), null)
assert.equal(model.valueOf(0), 0)
for (const [kind, stage] of [['raw', 'source'], ['intake', 'source'], ['secondary_supply', 'tank'], ['secondary', 'tank'], ['unknown', 'network']]) assert.equal(model.stageOf({ kind }), stage)
assert.equal(model.outOfRange(point('raw', { cl: 0 }), 'cl', limits), false)
assert.equal(model.outOfRange(point('factory', { cl: 0.2 }), 'cl', limits), true)
assert.equal(model.outOfRange(point('tap', { cl: 0.05 }), 'cl', limits), false)
assert.equal(model.outOfRange(point('tap', { cl: 0.1 }, { clMin: 0.2 }), 'cl', limits), true)
assert.equal(model.outOfRange(point('tap', { cl: 1 }, { clMax: 0.8 }), 'cl', limits), true)
assert.equal(model.outOfRange(point('network', { turb: 1 }), 'turb', limits), false)
assert.equal(model.outOfRange(point('network', { turb: 1.01 }), 'turb', limits), true)
assert.equal(model.outOfRange(point('network', { ph: 8.6 }), 'ph', limits), true)
assert.equal(model.alertOf({ cl: null, turb: '', ph: undefined }, limits), null)
assert.equal(model.alertOf(point('factory', { cl: 0.4 }, { issues: ['复核'] }), limits), 'issue')
const factoryMean = model.stageMean([point('factory', { cl: '0.4', turb: 0 }), point('factory', { cl: 0.1 }), point('factory', { cl: null })], model.STAGES[1])
assert.equal(factoryMean.cl, 0.25); assert.equal(factoryMean.turb, 0); assert.equal(factoryMean.ph, null)
assert.deepEqual(model.STAGES.map(stage => stage.name), ['水源原水', '净水厂制水', '清水池调蓄', '市政环网与二供', '居民末梢'])
assert.equal(model.outOfRange(factoryMean, 'cl', limits), true, '出厂均值保留工段限值')
assert.equal(chlorineColor(null).getHex(), model.QUALITY_TONES.missing)
assert.equal(chlorineColor(0.02, 0.05).getHex(), model.QUALITY_TONES.low)
assert.notEqual(chlorineColor(0, null).getHex(), model.QUALITY_TONES.low, '原水不产生余氯不足告警色')
assert.equal(chlorineColor(0.4, 0.3).getHex(), chlorineColor(0.4, 0.05).getHex(), '相同实测浓度使用全链统一色阶')
assert.notEqual(chlorineColor(0.6, 0.05).getHex(), chlorineColor(0.06, 0.05).getHex())

const meshVertices = group => { let count = 0; group.traverse(node => { count += node.geometry?.attributes.position.count || 0 }); return count }
for (const lowGpu of [false, true]) {
  const flow = createChlorineFlow([0, 1, 0], [11, 2, 1], { fromValue: 0.6, toValue: 0.02, fromMin: 0.3, toMin: 0.05, lowGpu })
  assert.equal(flow.pulseCount, lowGpu ? 2 : 4); assert.equal(flow.group.children.length, 2)
  const [base, pulses] = flow.group.children, original = Float32Array.from(pulses.geometry.attributes.position.array)
  assert.notDeepEqual(base.geometry.attributes.color.array.slice(0, 3), base.geometry.attributes.color.array.slice(-3))
  flow.update(1.75)
  assert.notDeepEqual(pulses.geometry.attributes.position.array, original)
  flow.group.traverse(node => {
    if (!node.geometry) return
    for (const attribute of Object.values(node.geometry.attributes)) assert.ok(attribute.array.every(Number.isFinite))
    assert.equal(node.material.type, 'MeshBasicMaterial'); assert.equal(node.material.map, null)
    assert.equal(node.userData.noPick, true)
  })
  const missing = createChlorineFlow([0, 1, 0], [11, 2, 1], { fromValue: 0.6, toValue: null, lowGpu })
  assert.equal(missing.hasReadings, false); assert.equal(missing.pulseCount, 0); assert.equal(missing.group.children.length, 1)
  const dual = createQualityBuoy({ chlorineBad: true, turbidityBad: true, state: 'bad', lowGpu })
  assert.equal(dual.group.children.length, 2)
  const colors = dual.group.children[0].geometry.attributes.color, tones = new Set()
  for (let i = 0; i < colors.count; i++) tones.add(new THREE.Color().fromBufferAttribute(colors, i).getHex())
  assert.ok(tones.has(model.QUALITY_TONES.low)); assert.ok(tones.has(model.QUALITY_TONES.turb))
  if (lowGpu) {
    const rich = createChlorineFlow([0, 1, 0], [11, 2, 1], { fromValue: 0.6, toValue: 0.02 })
    assert.ok(meshVertices(flow.group) < meshVertices(rich.group)); rich.dispose()
  }
  for (const effect of [flow, missing, dual]) effect.dispose()
}

// 无 WebGL 的实际场景构建测试：复用组件的非 JSX 构建部分及真实 Three 几何。
const component = await readFile(new URL('./QualityChain3D.jsx', import.meta.url), 'utf8')
for (const [label, pattern] of [
  ['取水塔与生态湖', /取水塔及格栅取水口/], ['净水厂沉淀与加药', /絮凝沉淀池、V 型滤格和带加药罐/],
  ['覆土清水池', /覆土池体，中央剖开呈现清水/], ['地下主干管与二供泵组', /切面道路下的环状主干管与小区地下不锈钢水箱/],
  ['居民楼和末梢监测亭', /居民楼群、社区直饮水亭和在线水质电子屏/], ['六档雨幕', /QualityRainCurtain/],
  ['日夜主题事件', /sw:twin3d-theme/], ['供水暴雨控制', /StormSimBar scope="supply" compact/],
]) assert.match(component, pattern, label + '场景要素缺失')
const sceneSource = component.slice(0, component.indexOf('export default function')).replace(/^import .*$/gm, '')
const fixtures = [
  { ...point('raw', { cl: 0, turb: 0.2, ph: 7 }), id: 'raw', name: '水源' },
  { ...point('factory', { cl: 0.45, turb: 0.2, ph: 7.2 }), id: 'factory', name: '出厂' },
  { ...point('network', { cl: 0.12, turb: 2, ph: 7.2 }), id: 'network', name: '管网' },
  { ...point('secondary', { cl: 0.02, turb: 3, ph: 7.2 }), id: 'tank', name: '<二供>' },
  { ...point('tap', { cl: null, turb: null, ph: null }), id: 'tap', name: '缺测' },
]
for (const lowGpu of [false, true]) for (const reducedMotion of [false, true]) {
  const timers = new Map(); let serial = 0, now = 1000, cancelled = false, tick, tickOptions, tasks, options, labels = []
  const window = { matchMedia: () => ({ matches: reducedMotion }), setTimeout: fn => { timers.set(++serial, fn); return serial }, clearTimeout: id => timers.delete(id) }
  const bindings = { THREE, PartBuilder, M, P, WaterEffects, ...model, t29supfScalar: (row, key) => model.valueOf(row?.readings?.[key]?.value), t29supfReadingText: reading => reading?.value == null ? '缺测（未接入）' : String(reading.value), createChlorineFlow, createQualityBuoy, window, performance: { now: () => now } }
  const build = new Function(...Object.keys(bindings), sceneSource + '\nreturn buildCorridor')(...Object.values(bindings))
  const engine = { root: new THREE.Group(), lowGpu, controls: {}, options: {}, disposed: false, refreshShadow() {}, markActive() {}, setLabels(items) { labels = items }, setTick(fn, opts) { tick = fn; tickOptions = opts }, mountProgressive(items, opts) { tasks = items; options = opts; return { cancel() { cancelled = true } } } }
  let picked = null
  const scene = build(engine, fixtures, 'turb', limits, point => { picked = point })
  assert.equal(options.onePerFrame, true); assert.equal(tickOptions.continuous, !lowGpu && !reducedMotion)
  for (const task of tasks) task.build()
  options.onDone()
  const root = engine.root.children[0], flows = root.children.filter(node => node.name === 'QualityChlorineFlow')
  assert.equal(flows.length, 4); assert.equal(flows.at(-1).children.length, 1, '缺测段保持灰色且不跨段插值')
  for (const stage of model.STAGES) assert.deepEqual(root.getObjectByName('QualityStage-' + stage.key).position.toArray(), [stage.x, stage.y, stage.z])
  const buoy = root.getObjectByName('QualitySample-tank').getObjectByName('QualityAlertBuoy')
  assert.equal(buoy.userData.__pickMeta.id, 'tank'); assert.equal(buoy.children[0].userData.noPick, false)
  scene.showSelection('tank')
  assert.ok(labels.find(item => item.id === 'selected-point').html.includes('&lt;二供&gt;'))
  assert.ok(labels.find(item => item.id === 'selected-point').html.includes('余氯超限 · 浊度超限'))
  engine.options.onSelect(fixtures[2]); assert.equal(picked, fixtures[2])
  const moving = flows[0].children[1].geometry.attributes.position, version = moving.version
  tick(1); assert.equal(moving.version > version, !reducedMotion)
  assert.equal(timers.size, lowGpu && !reducedMotion ? 1 : 0)
  if (lowGpu && !reducedMotion) { const before = moving.version; now += 20; tick(1.02); assert.equal(moving.version, before); now += 70; tick(1.09); assert.ok(moving.version > before); assert.equal(timers.size, 1) }
  const geometries = new Set(), released = new Set()
  root.traverse(node => { if (node.geometry) geometries.add(node.geometry) })
  for (const geometry of geometries) geometry.addEventListener('dispose', () => released.add(geometry))
  scene.dispose()
  assert.equal(engine.root.children.length, 0); assert.equal(cancelled, true); assert.equal(tick, null); assert.equal(labels.length, 0); assert.equal(timers.size, 0)
  assert.equal(released.size, geometries.size, '重建/卸载回收所有可见几何')
}
process.stdout.write('T28-18：供水五段沙盘、雨情分级、全链色温、告警浮标、12fps/减少动态与卸载回收检查通过\n')
