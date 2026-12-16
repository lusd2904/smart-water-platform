import assert from 'node:assert/strict'
import { pathToFileURL } from 'node:url'
import * as THREE from 'three'

// 在既有 npm run check 自动发现机制中运行；无 WebGL/网络依赖。
export default async ({ root, readFile, join }) => {
  const directory = join(root, 'src/components/twin3d/assets')
  const assets = await import(pathToFileURL(join(directory, 'index.js')).href)
  const exportsByFile = {
    'pumpTruck.js': ['buildEmergencyPumpTruck'],
    'industrialAddon.js': ['buildSolarCarport', 'buildGuardhouseAndGate', 'buildDeodorTower', 'buildTankSkidBlue'],
    'landscapeFoliage.js': ['buildInstancedForest', 'buildWetlandReeds'],
  }
  for (const [file, names] of Object.entries(exportsByFile)) {
    const text = await readFile(join(directory, file), 'utf8')
    assert.deepEqual([...text.matchAll(/^export function (\w+)/gm)].map(match => match[1]).sort(), [...names].sort(), file + ' 导出契约')
    assert.doesNotMatch(text, /Math\s*\.\s*random\s*\(/, file + ' 必须确定性构造')
  }
  const owned = []
  const keep = value => { owned.push(value); return value }
  const dispose = assets.disposeAssetTree
  const finite = array => { for (const value of array) assert.ok(Number.isFinite(value), '几何/实例出现非有限值') }
  const draws = group => {
    let calls = 0
    group.traverse(object => {
      if (!object.isMesh && !object.isPoints) return
      const materials = Array.isArray(object.material) ? object.material : [object.material]
      for (const material of materials) {
        calls += material.transparent && material.side === THREE.DoubleSide && !material.forceSinglePass ? 2 : 1
      }
    })
    return calls // 水柱按工作态计入；不含场景灯光产生的额外阴影通道。
  }
  const bounds = group => {
    const box = new THREE.Box3()
    group.updateMatrixWorld(true)
    group.traverse(object => { if (object.isMesh) box.union(new THREE.Box3().setFromObject(object)) })
    return box
  }
  const nearArray = (actual, expected, label) => {
    assert.equal(actual.length, expected.length, label)
    actual.forEach((value, index) => assert.ok(Math.abs(value - expected[index]) < 0.00002, label + ' axis ' + index + ': ' + value))
  }
  const verifyGeometry = (group, lowGpu) => {
    group.traverse(object => {
      if (!object.geometry) return
      const geometry = object.geometry
      assert.equal(geometry.groups.length, 0, '合并资产不能隐含多材质批次')
      for (const attribute of Object.values(geometry.attributes)) finite(attribute.array)
      if (object.instanceMatrix) finite(object.instanceMatrix.array)
      if (object.instanceColor) finite(object.instanceColor.array)
      if (object.isPoints) return
      assert.equal(lowGpu ? object.material.isMeshLambertMaterial : object.material.isMeshStandardMaterial, true)
      geometry.computeBoundingSphere()
      assert.ok(Number.isFinite(geometry.boundingSphere.radius))
    })
  }
  // 原始静态包络，含原模型的后视镜/软管、车棚地坪、门岗雨棚。
  const cases = [
    ['pump', 'buildEmergencyPumpTruck', { w: 8.7, h: 3.55, d: 2.55 }, [-4.025, 0, -1.51], [5.395, 3.6417246, 2.1731601], 18, 12],
    ['solar', 'buildSolarCarport', { w: 16, h: 3.45, d: 6.6 }, [-8.7, 0, -4.4], [8.7, 3.5422597, 4.8], 15, 15],
    ['guard', 'buildGuardhouseAndGate', { w: 9.6, h: 3.7, d: 4.2 }, [-2.5, 0, -1.8], [7.63, 3.65, 2.725], 15, 15],
    ['deodor', 'buildDeodorTower', { w: 14, h: 16.6, d: 6 }, [-6.55, 0, -2.8], [7.8, 16.575, 2.8], 15, 15],
    ['skid', 'buildTankSkidBlue', { w: 8.2, h: 5.4, d: 4.2 }, [-3.72, 0, -1.675], [3.65, 4.9388, 1.975], 15, 15],
  ]
  const report = []
  const documentDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'document')
  // Canvas stub 只验证带贴图的构造/归属/释放路径，不声称验证像素效果。
  const context = new Proxy({}, { get: (target, key) => target[key] ?? (() => {}), set: (target, key, value) => { target[key] = value; return true } })
  try {
    for (const canvas of [false, true]) {
      Object.defineProperty(globalThis, 'document', { configurable: true, value: canvas ? { createElement: () => ({ getContext: () => context }) } : undefined })
      for (const lowGpu of [false, true]) {
        for (const [name, key, size, min, max, highBudget, lowBudget] of cases) {
          const group = keep(assets[key]({ lowGpu }))
          assert.equal(group.userData.lowGpu, lowGpu)
          assert.deepEqual(group.userData.size, size, key + ' 元数据包络')
          const box = bounds(group)
          nearArray(box.min.toArray(), min, key + ' 最小包络')
          nearArray(box.max.toArray(), max, key + ' 最大包络')
          verifyGeometry(group, lowGpu)
          assert.ok(draws(group) <= (lowGpu ? lowBudget : highBudget), key + ' 超出绘制预算')
          if (canvas) report.push(name + (lowGpu ? ':low=' : '=') + draws(group))
          const transformed = keep(assets[key]({ lowGpu, name: 'placed', position: [3, 2, -4], rotationY: 0.4, scale: 1.5 }))
          nearArray(transformed.position.toArray(), [3, 2, -4], key + ' 数组位置')
          assert.equal(transformed.rotation.y, 0.4)
          assert.equal(transformed.scale.x, 1.5)
          assert.equal(transformed.name, 'placed')
        }
      }
    }
    const guard = keep(assets.buildGuardhouseAndGate({ siteName: '城南污水厂', open: true }))
    assert.equal(guard.userData.siteName, '城南污水厂')
    assert.equal(guard.userData.open, true)
    const gateClosed = keep(assets.buildGuardhouseAndGate({ title: '北门' }))
    assert.equal(gateClosed.userData.siteName, '北门')
    assert.equal(gateClosed.userData.open, false)
    assert.notDeepEqual(guard.getObjectByName('barrier-red').geometry.attributes.position.array, gateClosed.getObjectByName('barrier-red').geometry.attributes.position.array)
    const customSolar = keep(assets.buildSolarCarport({ length: 12, depth: 5, stalls: 3 }))
    assert.deepEqual(customSolar.userData.size, { w: 12, h: 3.45, d: 5 })
    verifyGeometry(customSolar, false)
    for (const lowGpu of [false, true]) {
      const truck = keep(assets.buildEmergencyPumpTruck({ lowGpu }))
      const spray = truck.getObjectByName('discharge-jet')
      assert.equal(spray.visible, false)
      const active = truck.userData.setActive(true, 4)
      assert.deepEqual(active, { active: true, intensity: 1 })
      assert.equal(spray.visible, true)
      const initial = spray.geometry.attributes.position.array.slice()
      truck.userData.animate(0.4, 0.02)
      assert.notDeepEqual(initial, spray.geometry.attributes.position.array)
      const rotor = truck.getObjectByName('beacon-rotor')
      assert.equal(Boolean(rotor), !lowGpu)
      if (rotor) { const angle = rotor.rotation.y; truck.userData.animate(0.7, 0.02); assert.notEqual(rotor.rotation.y, angle) }
      assert.equal(truck.userData.setActive(true, -1).intensity, 0)
      assert.equal(spray.visible, false)
      assert.equal(truck.userData.setActive(false, NaN).intensity, 1)
      truck.userData.animate(NaN, Infinity)
      verifyGeometry(truck, lowGpu)
    }
    const spots = Array.from({ length: 101 }, (_, i) => ({ x: i * 3, y: i % 4 / 5, z: i % 7 * 4 }))
    const forest = keep(assets.buildInstancedForest(spots, { seed: 21 }))
    const forestAgain = keep(assets.buildInstancedForest(spots, { seed: 21 }))
    const forestLow = keep(assets.buildInstancedForest(spots, { seed: 21, lowGpu: true }))
    assert.equal(forestLow.userData.treeCount, 50)
    assert.equal(forest.userData.treeCount, 101)
    assert.equal(keep(assets.buildInstancedForest([[0, 0]], { lowGpu: true })).userData.treeCount, 1)
    const largeSpots = Array.from({ length: 10002 }, (_, i) => [i * 3, 0])
    for (const lowGpu of [false, true]) assert.equal(keep(assets.buildInstancedForest(largeSpots, { lowGpu })).userData.treeCount, 5000, '保留既有实例上限')
    const reedBox = { minX: -4, maxX: 9, minZ: -2, maxZ: 5, y: 0.25 }
    const reeds = keep(assets.buildWetlandReeds(reedBox, { seed: 21 }))
    const reedsAgain = keep(assets.buildWetlandReeds(reedBox, { seed: 21 }))
    const reedsLow = keep(assets.buildWetlandReeds(reedBox, { seed: 21, lowGpu: true }))
    assert.equal(reedsLow.userData.reedCount, 36)
    assert.equal(reedsLow.userData.shrubCount, 9)
    for (const [full, again, low] of [[forest, forestAgain, forestLow], [reeds, reedsAgain, reedsLow]]) {
      assert.equal(draws(full), 2)
      assert.equal(draws(low), 2)
      verifyGeometry(full, false)
      verifyGeometry(low, true)
      full.traverse(object => {
        if (!object.isMesh) return
        assert.equal(object.isInstancedMesh, true, '植被必须实例化')
        const duplicate = again.getObjectByName(object.name)
        const reduced = low.getObjectByName(object.name)
        assert.ok(reduced.geometry.attributes.position.count < object.geometry.attributes.position.count, '低配单株需要降低面数')
        assert.deepEqual(object.geometry.attributes.position.array, duplicate.geometry.attributes.position.array)
        assert.deepEqual(object.instanceMatrix.array, duplicate.instanceMatrix.array)
        if (object.instanceColor) assert.deepEqual(object.instanceColor.array, duplicate.instanceColor.array)
        for (let i = 0; i < reduced.count; i += 1) {
          const index = reduced.count === 1 ? 0 : Math.floor(i * (object.count - 1) / (reduced.count - 1))
          assert.deepEqual(reduced.instanceMatrix.array.slice(i * 16, i * 16 + 16), object.instanceMatrix.array.slice(index * 16, index * 16 + 16), '低配应保留原株尺度/位置')
          if (object.instanceColor) assert.deepEqual(reduced.instanceColor.array.slice(i * 3, i * 3 + 3), object.instanceColor.array.slice(index * 3, index * 3 + 3), '低配应保留原株颜色')
        }
      })
    }
    const canopy = forest.getObjectByName('canopy').geometry
    canopy.computeBoundingBox()
    nearArray(canopy.boundingBox.min.toArray(), [-1.15, 1.3, -1.15], '树冠最小包络')
    nearArray(canopy.boundingBox.max.toArray(), [1.15, 4.625, 1.15], '树冠最大包络')
    assert.ok(new Set(canopy.attributes.color.array).size > 10, '树冠需有层次色阶')
    for (const g of [reeds, reedsLow]) {
      const before = g.getObjectByName('reeds').instanceMatrix.array.slice()
      g.userData.animate(0.75, 0.016)
      assert.notDeepEqual(before, g.getObjectByName('reeds').instanceMatrix.array)
      verifyGeometry(g, g.userData.lowGpu)
    }
    const empty = keep(assets.buildInstancedForest([null, [NaN, 2], { x: Infinity, z: 1 }]))
    assert.equal(empty.userData.treeCount, 0)
    assert.equal(draws(empty), 0)
    const noReeds = keep(assets.buildWetlandReeds([0, 0, 10, 2], { count: 0, shrubs: 0, lowGpu: true }))
    assert.equal(draws(noReeds), 0)
    noReeds.userData.animate(1)
    for (const input of [[0, 0, 10, 2], [[0, 0], [10, 2]], { x: 0, z: 0, w: 10, d: 2 }, undefined]) {
      verifyGeometry(keep(assets.buildWetlandReeds(input, { count: 4, shrubs: 2, wind: 0 })), false)
    }
    for (const group of owned) {
      const resources = new Set()
      group.traverse(object => {
        for (const resource of [object.geometry, object.isInstancedMesh ? object : null, object.material, object.material?.map]) if (resource) resources.add(resource)
      })
      const hits = new Map([...resources].map(resource => [resource, 0]))
      for (const resource of resources) resource.addEventListener('dispose', () => hits.set(resource, hits.get(resource) + 1))
      dispose(group); dispose(group)
      assert.equal(group.children.length, 0)
      assert.equal(group.userData.disposed, true)
      for (const count of hits.values()) assert.equal(count, 1, '资源只能释放一次')
      group.userData.animate?.(2, 0.016)
      group.userData.setActive?.(true, 1)
    }
  } finally {
    for (const group of owned) dispose(group)
    if (documentDescriptor) Object.defineProperty(globalThis, 'document', documentDescriptor)
    else delete globalThis.document
  }
  return 'T29-M21：导出/包络/动画/确定性抽稀/释放检查通过；工作态单通道绘制 ' + report.join(' ') + ' forest=2 reeds=2'
}
