import assert from 'node:assert/strict'
import * as THREE from 'three'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import { P, C } from '../../src/pages/wwtp/twin3d/core/palette.js'

export default async ({ root, readFile, join }) => {
  const [flood, terrain] = await Promise.all([
    readFile(join(root, 'src/pages/hydro/flood3d/FloodRouting3D.jsx'), 'utf8'),
    readFile(join(root, 'src/pages/hydro/dam3d/models/hyd_terrain_lake.js'), 'utf8'),
  ])
  const requireMatch = (source, pattern, label) => assert.match(source, pattern, 'T29-M20：' + label)
  for (const source of [flood, terrain]) assert.doesNotMatch(source, /Math\s*\.\s*random\s*\(/, '确定性布局')
  const exports = [...terrain.matchAll(/^export\s+(?:async\s+)?(?:const|function)\s+(\w+)/gm)].map(match => match[1]).sort()
  assert.deepEqual(exports, ['build', 'demHeight', 'meta'], '水库导出签名')
  for (const field of ['profileData?.sections', 's.level', 's.flow', 'section.uncertainty', 'profileData?.modelName', 'profileData?.calculatedAt', 'profileData?.assessment']) assert.ok(flood.includes(field), field)
  requireMatch(flood, /mountProgressive\(tasks[\s\S]*onePerFrame: true/, '逐帧装配')
  requireMatch(flood, /sections\.length < 2[\s\S]*profileData\?\.reason/, '缺测原因')
  assert.doesNotMatch(flood, /forecast\.map|water\.update\(t,|rain\s*>\s*35/, '本地雨量不得覆盖模型水位和告警')
  requireMatch(flood, /getPointAt\([^\n]*riverSample\)/, '曲线采样复用向量')
  for (const [source, start, end] of [[flood, '  engine.setTick?.(t => {', '  return () => {'], [terrain, '  function animate(', '  g.userData.size']]) {
    const tick = source.slice(source.indexOf(start), source.indexOf(end, source.indexOf(start)))
    assert.doesNotMatch(tick, /new THREE\.(?:Vector3|Matrix4)\s*\(/, '逐帧零临时向量/矩阵')
  }

  let vectorAllocations = 0, matrixAllocations = 0
  const tracked = { ...THREE,
    Vector3: class extends THREE.Vector3 { constructor(...args) { super(...args); vectorAllocations++ } },
    Matrix4: class extends THREE.Matrix4 { constructor(...args) { super(...args); matrixAllocations++ } },
  }
  // Execute the real geometry builders without a DOM/WebGL dependency; canvas
  // text and external weather/ribbon effects are outside this task's ownership.
  const stripImports = source => source.replace(/^import .*\n/gm, '')
  const context = { fillRect() {}, fillText() {} }
  const document = { createElement: () => ({ getContext: () => context }) }
  const api = new Function('THREE', 'P', 'C', 'textTexture', 'mergeGeometries', 'document', 'window',
    stripImports(terrain).replace(/^export /gm, '') + '\nreturn { build, demHeight, shoreZ };')(
    tracked, P, C, () => new THREE.Texture(), mergeGeometries, document, { setTimeout: fn => { fn(); return 0 } })
  const geometrySummary = group => {
    let triangles = 0, draws = 0
    group.traverse(object => {
      const geometry = object.geometry
      if (!geometry) return
      draws++
      for (const value of geometry.attributes.position.array) assert.ok(Number.isFinite(value), object.name + ' finite geometry')
      if (geometry.index) for (const index of geometry.index.array) assert.ok(index < geometry.attributes.position.count, object.name + ' index range')
      if (object.isMesh) triangles += (geometry.index?.count ?? geometry.attributes.position.count) / 3 * (object.isInstancedMesh ? object.count : 1)
    })
    return { triangles, draws }
  }
  const dispose = group => {
    const geometries = new Set(), materials = new Set(), maps = new Set()
    group.traverse(object => {
      if (object.geometry) geometries.add(object.geometry)
      for (const material of [object.material].flat()) if (material) { materials.add(material); if (material.map) maps.add(material.map) }
    })
    geometries.forEach(value => value.dispose()); materials.forEach(value => value.dispose()); maps.forEach(value => value.dispose())
  }
  const models = []
  try {
    for (const lowGpu of [false, true]) {
      const model = await api.build({ lowGpu }); models.push(model)
      for (const name of ['封闭岩质地质切面底座', '四边 DEM 贴合地质裙边', '岩质底板 -4.5m', '贴合 DEM 库周盘山上坝公路', '上坝公路连续护栏与立柱', '沿岸碎石消落带与块石护岸', '支流汇口微缩生态孤岛植被', '进库水文浮标站']) assert.ok(model.getObjectByName(name), name)
      const trees = model.getObjectByName('两岸常绿针阔混交林')
      assert.ok(trees.isInstancedMesh && trees.instanceColor && trees.count === (lowGpu ? 220 : 980), '多色阶实例化林群与低显卡减量')
      const terrainGeometry = model.getObjectByName('程序化 DEM 峡谷').geometry, skirt = model.getObjectByName('四边 DEM 贴合地质裙边').geometry
      const perimeter = new Map()
      const pos = terrainGeometry.attributes.position
      for (let i = 0; i < pos.count; i++) if (Math.abs(pos.getX(i)) > 64.99 || Math.abs(pos.getZ(i)) > 44.99) perimeter.set(pos.getX(i) + ':' + pos.getZ(i), pos.getY(i))
      const wall = skirt.attributes.position
      for (let i = 0; i < wall.count; i += 4) assert.equal(wall.getY(i), perimeter.get(wall.getX(i) + ':' + wall.getZ(i)), 'DEM 与地质裙边无缝对接')
      const lake = model.getObjectByName('上游动态库面'), river = model.getObjectByName('下游河槽水面'), buoy = model.getObjectByName('进库水文浮标站')
      const lakeGeometry = lake.geometry
      for (const level of [.4, 5, 9, 12, 18]) {
        model.userData.updateState({ level, outflow: 800, showLevels: false })
        assert.equal(lake.position.y, level); assert.equal(buoy.position.y, level); assert.equal(lake.geometry, lakeGeometry)
        const positions = lake.geometry.attributes.position, beds = lake.geometry.attributes.bedHeight
        for (let i = 0; i < positions.count; i++) {
          const y = positions.getY(i)
          assert.ok(y + level >= -4.301, '水面不穿出地质底板')
          assert.ok(beds.getX(i) > level - .12 ? y < 0 : y === 0, '贴岸几何裁切与岛屿淹没')
        }
      }
      const before = [vectorAllocations, matrixAllocations]
      for (let frame = 0; frame < 24; frame++) model.userData.animate(frame / 12, 1 / 12)
      assert.deepEqual([vectorAllocations, matrixAllocations], before, '水库逐帧无向量和矩阵分配')
      assert.ok(river.position.y > .9, '保留出流更新契约')
      for (const side of [-1, 1]) for (const x of [-60, -47, -30, -12]) {
        const z = api.shoreZ(x, 9, side)
        if (z !== null) assert.ok(Math.abs(api.demHeight(x, z) - 9) < .001, '库岸等高线精确贴合')
      }
    }
    const normalTrees = models[0].getObjectByName('两岸常绿针阔混交林'), lowTrees = models[1].getObjectByName('两岸常绿针阔混交林')
    assert.deepEqual(normalTrees.instanceMatrix.array.slice(0, lowTrees.count * 16), lowTrees.instanceMatrix.array, '高低画质同种子树林布局')
    const normalSummary = geometrySummary(models[0]), lowSummary = geometrySummary(models[1])
    assert.ok(lowSummary.triangles < normalSummary.triangles * .6, '水库低显卡有效降面')

    const effects = {
      createBeaconRing: () => ({ group: new THREE.Group(), update() {}, dispose() {} }),
      createFlowRibbon: () => ({ mesh: new THREE.Group(), update() {}, dispose() {} }),
      createWeatherAtmosphere: () => ({ group: new THREE.Group(), update() {}, dispose() {} }),
    }
    const floodApi = new Function('THREE', 'mergeGeometries', 'P', 'WaterEffects', stripImports(flood.slice(0, flood.indexOf('export default function'))) + '\nreturn { makeScene };')(tracked, mergeGeometries, P, effects)
    const floodSummaries = []
    for (const lowGpu of [false, true]) {
      let tick
      const engine = { lowGpu, root: new THREE.Group(), scene: new THREE.Scene(), t: 0, setTick(fn) { tick = fn }, setViews() {}, setLabels() {}, goView() {} }
      const tasks = [], rain = { current: 0 }, sections = [{ id: 'a', chainage: 0, level: 10, warn: 11, crest: 14, flow: 400 }, { id: 'b', chainage: 100, level: 11.5, warn: 11, crest: 14, flow: 650 }]
      const cleanup = floodApi.makeScene(engine, sections, 'all', tasks, { rain })
      try {
        for (const task of tasks) task.build()
        const bridges = engine.root.getObjectsByProperty('name', '多跨预应力混凝土连续梁公路桥')
        assert.equal(bridges.length, 2)
        for (const bridge of bridges) assert.equal(bridge.children[0].userData.partCounts.pierPairs, 5, '五组双柱桥墩')
        assert.ok(engine.root.getObjectByName('标准化水文自动测报站'))
        assert.ok(engine.root.getObjectByName('左岸阶梯浆砌石护岸与防汛步道'))
        assert.ok(engine.root.getObjectByName('右岸阶梯浆砌石护岸与防汛步道'))
        const water = engine.root.getObjectByName('模型断面水面')
        assert.ok(water, '模型河面')
        const geometry = water.geometry
        tick(1); const dry = geometry.attributes.position.array.slice(), colors = geometry.attributes.color.array.slice(), emission = water.material.emissive.getHex()
        let wetTick
        const wetEngine = { ...engine, root: new THREE.Group(), scene: new THREE.Scene(), setTick(fn) { wetTick = fn } }, wetTasks = []
        const wetCleanup = floodApi.makeScene(wetEngine, sections, 'all', wetTasks, { rain: { current: 100 } })
        try {
          for (const task of wetTasks) task.build()
          wetTick(1)
          const wetWater = wetEngine.root.getObjectByName('模型断面水面')
          assert.deepEqual(wetWater.geometry.attributes.position.array, dry, '相同模型时刻暴雨氛围不抬升水位')
          assert.deepEqual(wetWater.geometry.attributes.color.array, colors, '暴雨氛围不覆盖洪峰渐变')
          assert.equal(wetWater.material.emissive.getHex(), emission, '暴雨不改变告警')
        } finally { wetCleanup() }
        const before = [vectorAllocations, matrixAllocations]
        for (let i = 0; i < 24; i++) tick(3 + i / 12)
        assert.deepEqual([vectorAllocations, matrixAllocations], before, '河道逐帧无临时向量/矩阵')
        const arrows = engine.root.getObjectsByProperty('name', '模型流速箭头')
        assert.equal(arrows.length, lowGpu ? 9 : 18)
        assert.ok(arrows.some(arrow => Math.abs(arrow.rotation.y) > .01), '箭头跟随曲流方向')
        floodSummaries.push(geometrySummary(engine.root))
      } finally { cleanup() }
    }
    assert.ok(floodSummaries[1].triangles < floodSummaries[0].triangles, '河道低显卡降面')
    return 'T29-M20：工程构件/DEM 无缝底座/动态贴岸与岛屿/确定性林群/模型水位隔离/零逐帧向量矩阵通过；库区三角面 ' + Math.round(normalSummary.triangles) + '→' + Math.round(lowSummary.triangles) + '，河道 ' + Math.round(floodSummaries[0].triangles) + '→' + Math.round(floodSummaries[1].triangles)
  } finally { models.forEach(dispose) }
}
