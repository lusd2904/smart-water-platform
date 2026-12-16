import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { join } from 'node:path'
import vm from 'node:vm'
import * as THREE from 'three'
import { resolveModelSpec } from '../../src/components/twin3d/explode/modelSpecs.js'
import { ModelExploder } from '../../src/components/twin3d/explode/explodeEngine.js'

export const name = 'T30-EXP-DRAINAGE'

export default async function check({ root }) {
  const read = rel => readFile(join(root, rel), 'utf8')

  const [
    pumpJsx,
    pumpWorld,
    dispatchJsx,
    underpassJsx,
    outfallJsx,
    ruralJsx,
    netJsx,
  ] = await Promise.all([
    read('src/pages/drainage/pump3d/PumpStation3D.jsx'),
    read('src/pages/drainage/pump3d/PumpStationWorld.js'),
    read('src/pages/drainage/dispatch3d/DispatchSandtable3D.jsx'),
    read('src/pages/drainage/flood3d/UnderpassFlood3D.jsx'),
    read('src/pages/drainage/flood3d/OutfallRiver3D.jsx'),
    read('src/pages/rural/rural3d/RuralStation3D.jsx'),
    read('src/pages/drainage/net3d/UndergroundNet3D.jsx'),
  ])

  const sceneChecks = [
    ['PumpStation3D', pumpJsx, 'pump_station'],
    ['DispatchSandtable3D', dispatchJsx, 'dispatch'],
    ['UnderpassFlood3D', underpassJsx, 'underpass'],
    ['OutfallRiver3D', outfallJsx, 'outfall'],
    ['RuralStation3D', ruralJsx, 'rural_wwtp'],
  ]

  for (const [label, src, sceneKey] of sceneChecks) {
    assert.ok(!/Math\.random\s*\(/.test(src), `${label} 禁止使用 Math.random()`)
    assert.ok(src.includes(`explodeScene="${sceneKey}"`), `${label} 缺少 explodeScene="${sceneKey}"`)
    assert.ok(src.includes('explodeOpen={explodeOpen}'), `${label} 缺少 explodeOpen={explodeOpen}`)
    assert.ok(src.includes('onExplodeOpenChange={setExplodeOpen}'), `${label} 缺少 onExplodeOpenChange={setExplodeOpen}`)
    assert.ok(src.includes('ModelBreakdownTrigger'), `${label} 缺少 ModelBreakdownTrigger`)
  }

  // 第 6 个排水场景（地下管网）保持 TwinCanvas 默认拆解能力开启
  assert.ok(netJsx.includes('<TwinCanvas') && !netJsx.includes('disableExplode'), 'UndergroundNet3D 应保持 TwinCanvas 默认拆解能力开启')

  // 1. 泵站与调蓄池：getExplodeTarget + explodeTarget + 浮层/工具栏入口
  assert.ok(pumpWorld.includes('getExplodeTarget(selectedKey)'), 'PumpStationWorld 缺少 getExplodeTarget(selectedKey)')
  assert.ok(!/Math\.random\s*\(/.test(pumpWorld), 'PumpStationWorld 禁止使用 Math.random()')
  assert.ok(pumpJsx.includes('explodeTarget={explodeTarget}'), 'PumpStation3D 缺少 explodeTarget={explodeTarget}')
  assert.ok(pumpJsx.includes('getExplodeTarget'), 'PumpStation3D 未调用 getExplodeTarget')
  assert.match(pumpJsx, /ps3d-device-card[\s\S]*ModelBreakdownTrigger/, 'PumpStation3D 选中详情浮层缺少拆解按钮')
  assert.match(pumpJsx, /ps3d-toolbar[\s\S]*ModelBreakdownTrigger/, 'PumpStation3D 工具栏缺少拆解按钮')

  // 2. 厂站网河一体化调度沙盘：精准映射 + node.group + .drh3d-selected 内置按钮
  assert.ok(dispatchJsx.includes('explodeTarget={explodeTarget}'), 'DispatchSandtable3D 缺少 explodeTarget={explodeTarget}')
  assert.match(dispatchJsx, /plant:\s*'wwtp'/, 'DispatchSandtable3D 缺少 plant -> wwtp 映射')
  assert.match(dispatchJsx, /pump:\s*'pump_station'/, 'DispatchSandtable3D 缺少 pump -> pump_station 映射')
  assert.match(dispatchJsx, /storage:\s*'buffer_tank'/, 'DispatchSandtable3D 缺少 storage -> buffer_tank 映射')
  assert.match(dispatchJsx, /cso:\s*'outfall'/, 'DispatchSandtable3D 缺少 cso -> outfall 映射')
  assert.ok(dispatchJsx.includes('object: node.group'), 'DispatchSandtable3D explodeTarget 未绑定 node.group')
  assert.match(dispatchJsx, /drh3d-selected[\s\S]*ModelBreakdownTrigger/, 'DispatchSandtable3D .drh3d-selected 浮条缺少 ModelBreakdownTrigger')

  // 3. 下凹立交 & 入河排口：.f3d-viewbar 内追加紧凑按钮
  assert.match(underpassJsx, /f3d-viewbar[\s\S]*ModelBreakdownTrigger/, 'UnderpassFlood3D .f3d-viewbar 缺少拆解按钮')
  assert.match(outfallJsx, /f3d-viewbar[\s\S]*ModelBreakdownTrigger/, 'OutfallRiver3D .f3d-viewbar 缺少拆解按钮')

  // 4. 农村污水湿地站：explodeTarget + .r3d-views 工具栏按钮
  assert.ok(ruralJsx.includes('explodeTarget={explodeTarget}'), 'RuralStation3D 缺少 explodeTarget={explodeTarget}')
  assert.match(ruralJsx, /r3d-views[\s\S]*ModelBreakdownTrigger/, 'RuralStation3D .r3d-views 缺少拆解按钮')

  // 5. 运行时验证 PumpStationWorld.prototype.getExplodeTarget 与 ModelExploder 无损拆解/复原
  const worldCode = pumpWorld
    .replace(/^import .*$/gm, '')
    .replace(/const MODEL_LOADERS = .*\n/, 'const MODEL_LOADERS = {}\n')
    .replace(/export (?=(class|function)\b)/g, '')
    .replace(/export \{ VIEWS, MODEL_NAMES \}/, '')
  const { buildFallback, PumpStationWorld } = vm.runInNewContext(
    worldCode + '\n;({ buildFallback, PumpStationWorld })',
    {
      THREE,
      WaterEffects: {},
      P: new Proxy({}, { get: () => 0x38bdf8 }),
      C: new Proxy({}, { get: () => 0x38bdf8 }),
      applyLowGpuRenderBudget: () => {},
      mountLowGpuScene: () => ({}),
      startLowGpuAnimation: () => null,
      performance,
      console,
    },
  )

  const wetwell = buildFallback('ps_wetwell', { lowGpu: true })
  const pumps = buildFallback('ps_pumps_crane', { lowGpu: true })
  const storage = buildFallback('ps_storage_tank', { lowGpu: true })
  const prefab = buildFallback('ps_prefab', { lowGpu: true })
  const fakeRoot = new THREE.Group()
  fakeRoot.add(wetwell, pumps, storage, prefab)
  const fakeWorld = Object.create(PumpStationWorld.prototype)
  fakeWorld.disposed = false
  fakeWorld.root = fakeRoot
  fakeWorld.kind = 'sewage'
  fakeWorld.station = { name: '测试排水泵站' }
  fakeWorld.items = [
    { type: 'ps_wetwell', obj: wetwell },
    { type: 'ps_pumps_crane', obj: pumps },
    { type: 'ps_storage_tank', obj: storage },
    { type: 'ps_prefab', obj: prefab },
  ]

  const wetTarget = fakeWorld.getExplodeTarget('wetwell')
  assert.equal(wetTarget.object, wetwell)
  assert.equal(wetTarget.key, 'pump_station')
  assert.equal(fakeWorld.getExplodeTarget('storage').object, storage)
  assert.equal(fakeWorld.getExplodeTarget('storage').key, 'buffer_tank')
  assert.equal(fakeWorld.getExplodeTarget('prefab').object, prefab)
  assert.equal(fakeWorld.getExplodeTarget('pumps').object, pumps)
  const wetPumpChild = wetwell.getObjectByName('pump-1')
  assert.equal(fakeWorld.getExplodeTarget(wetPumpChild).object, wetwell, '子节点应回溯到所属设施构筑物组')

  const exploder = new ModelExploder()
  const snap = exploder.attach(wetTarget.object, { specKey: wetTarget.key, title: wetTarget.title })
  assert.ok(snap.totalMeshes > 0 && snap.parts.length >= 4, '湿井拆解快照应包含有效构件')
  exploder.setRatio(1)
  exploder.reset()
  exploder.dispose()

  // 6. 核验所有相关 specKey 均可正确解析
  for (const specKey of ['pump_station', 'buffer_tank', 'dispatch', 'underpass', 'outfall', 'rural_wwtp', 'wwtp']) {
    const spec = resolveModelSpec(specKey)
    assert.equal(spec.key, specKey, `resolveModelSpec(${specKey}) 应精确命中`)
    assert.ok(spec.parts.length >= 4, `${specKey} 组成部件数应 >= 4`)
  }

  return 'T30-EXP-DRAINAGE：排水与农污 3D 场景模型拆解联动、getExplodeTarget 与 TwinCanvas 接入校验通过'
}
