// 资产库自检：语法、导出、构造、绘制批次与 dispose。不启动渲染器，也不访问网络。
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { readFile } from 'node:fs/promises'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import * as THREE from 'three'
import { buildDeodorTower, buildGuardhouseAndGate, buildSolarCarport, buildTankSkidBlue } from './industrialAddon.js'
import { buildInstancedForest, buildWetlandReeds } from './landscapeFoliage.js'
import { buildEmergencyPumpTruck } from './pumpTruck.js'
import { disposeAssetTree } from './index.js'

const dir = dirname(fileURLToPath(import.meta.url))
const files = ['index.js', 'pumpTruck.js', 'industrialAddon.js', 'landscapeFoliage.js', 'assets.check.mjs']
const exportsNeeded = {
  'pumpTruck.js': ['export function buildEmergencyPumpTruck'],
  'industrialAddon.js': ['export function buildSolarCarport', 'export function buildGuardhouseAndGate', 'export function buildDeodorTower', 'export function buildTankSkidBlue'],
  'landscapeFoliage.js': ['export function buildInstancedForest', 'export function buildWetlandReeds'],
  'index.js': ['export function disposeAssetTree', 'buildEmergencyPumpTruck', 'buildSolarCarport', 'buildWetlandReeds'],
}

for (const file of files) {
  const run = spawnSync(process.execPath, ['--check', join(dir, file)], { encoding: 'utf8' })
  assert.equal(run.status, 0, file + ' 语法检查失败 ' + run.stderr)
  const text = await readFile(join(dir, file), 'utf8')
  assert.doesNotMatch(text, /https?:\/\//, file + ' 不应依赖外链')
  assert.doesNotMatch(text, /\bconsole\s*\.\s*log\s*\(/, file + ' 不应包含 console.log')
  for (const token of exportsNeeded[file] || []) assert.match(text, new RegExp(token), file + ' 缺少 ' + token)
}

const barrel = await import('./index.js')
assert.equal(barrel.buildEmergencyPumpTruck, buildEmergencyPumpTruck)
assert.equal(barrel.buildSolarCarport, buildSolarCarport)
assert.equal(barrel.buildGuardhouseAndGate, buildGuardhouseAndGate)
assert.equal(barrel.buildDeodorTower, buildDeodorTower)
assert.equal(barrel.buildTankSkidBlue, buildTankSkidBlue)
assert.equal(barrel.buildInstancedForest, buildInstancedForest)
assert.equal(barrel.buildWetlandReeds, buildWetlandReeds)
assert.equal(typeof barrel.disposeAssetTree, 'function')

function drawCount(root) {
  let count = 0
  root.traverse(obj => {
    if (obj.isMesh || obj.isPoints || obj.isLine || obj.isSprite) count += 1
  })
  return count
}

function assertMaterials(root, lowGpu) {
  root.traverse(obj => {
    const list = Array.isArray(obj.material) ? obj.material : obj.material ? [obj.material] : []
    for (const mat of list) {
      if (mat.isPointsMaterial) continue
      if (lowGpu) assert.equal(mat.isMeshLambertMaterial, true, obj.name + ' lowGpu 应为 Lambert')
      else assert.equal(mat.isMeshStandardMaterial, true, obj.name + ' 默认应为 Standard')
    }
  })
}

function spyDispose(root) {
  const geos = new Set()
  const mats = new Set()
  root.traverse(obj => {
    if (obj.geometry) geos.add(obj.geometry)
    const list = Array.isArray(obj.material) ? obj.material : obj.material ? [obj.material] : []
    list.forEach(mat => mat && mats.add(mat))
  })
  let geoHits = 0
  let matHits = 0
  geos.forEach(geo => {
    const orig = geo.dispose.bind(geo)
    geo.dispose = () => { geoHits += 1; orig() }
  })
  mats.forEach(mat => {
    const orig = mat.dispose.bind(mat)
    mat.dispose = () => { matHits += 1; orig() }
  })
  return { geos, mats, geoHits: () => geoHits, matHits: () => matHits }
}

function assertBudget(name, root, lowGpu, minDraw) {
  const draws = drawCount(root)
  assert.ok(draws <= 15, name + ' 绘制批次 ' + draws + ' 超过 15')
  assert.ok(draws >= minDraw, name + ' 绘制批次 ' + draws + ' 过少')
  assertMaterials(root, lowGpu)
  let verts = 0
  root.traverse(obj => {
    if (obj.geometry?.attributes?.position) verts += obj.geometry.attributes.position.count
  })
  assert.ok(verts > 0, name + ' 没有几何')
  return draws
}

const builders = [
  ['pump', opts => buildEmergencyPumpTruck(opts), 8],
  ['solar', opts => buildSolarCarport(opts), 6],
  ['guard', opts => buildGuardhouseAndGate({ ...opts, siteName: '城南污水厂' }), 6],
  ['deodor', opts => buildDeodorTower(opts), 5],
  ['skid', opts => buildTankSkidBlue(opts), 5],
]

const drawReport = []
for (const [name, build, minDraw] of builders) {
  for (const lowGpu of [false, true]) {
    const root = build({ lowGpu, position: { x: 1, y: 0, z: 2 }, rotationY: 0.2 })
    assert.equal(root.position.x, 1)
    const draws = assertBudget(name + (lowGpu ? ':low' : ''), root, lowGpu, minDraw)
    drawReport.push(name + (lowGpu ? ':low' : '') + '=' + draws)
    const owned = []
    root.traverse(obj => { if (obj.geometry) owned.push(obj.geometry) })
    const other = build({ lowGpu })
    other.traverse(obj => {
      if (obj.geometry) assert.equal(owned.includes(obj.geometry), false, name + ' 几何被多实例共享')
    })
    const spy = spyDispose(root)
    disposeAssetTree(root)
    assert.equal(spy.geoHits(), spy.geos.size, name + ' 几何未全部释放')
    assert.equal(spy.matHits(), spy.mats.size, name + ' 材质未全部释放')
    assert.equal(root.children.length, 0)
    assert.equal(root.userData.disposed, true)
    disposeAssetTree(root)
    disposeAssetTree(other)
  }
}

const truck = buildEmergencyPumpTruck()
assert.equal(typeof truck.userData.setActive, 'function')
assert.equal(typeof truck.userData.animate, 'function')
const spray = truck.getObjectByName('discharge-jet')
assert.ok(spray?.isPoints)
assert.equal(spray.visible, false)
truck.userData.setActive(true, 2)
assert.equal(spray.visible, true)
const before = Float32Array.from(spray.geometry.attributes.position.array)
truck.userData.animate(0.2, 0.05)
truck.userData.animate(0.55, 0.05)
const after = spray.geometry.attributes.position.array
let moved = false
for (let i = 0; i < before.length; i += 1) if (before[i] !== after[i]) moved = true
assert.equal(moved, true, '水柱粒子应随时间移动')
const red = []
truck.traverse(obj => { if (obj.material?.name === 'strobe-red') red.push(obj.material.emissiveIntensity) })
assert.ok(red.length === 1 && red[0] > 0)
truck.userData.setActive(false, 1)
assert.equal(spray.visible, false)
truck.userData.animate(1.2, 0.016)
const lowTruck = buildEmergencyPumpTruck({ lowGpu: true })
const lowSpray = lowTruck.getObjectByName('discharge-jet')
assert.ok(lowSpray.geometry.attributes.position.count < spray.geometry.attributes.position.count)
disposeAssetTree(truck)
truck.userData.animate(2, 0.016)
truck.userData.setActive(true, 1)
disposeAssetTree(lowTruck)

const spots = []
for (let i = 0; i < 100; i += 1) spots.push({ x: (i % 10) * 6, y: (i % 3) * 0.2, z: Math.floor(i / 10) * 6 })
spots.push([2, 4])
const forest = buildInstancedForest(spots)
const meshes = []
forest.traverse(obj => { if (obj.isInstancedMesh) meshes.push(obj) })
assert.equal(meshes.length, 2, '林木应为两层 InstancedMesh')
assert.equal(drawCount(forest), 2)
assertMaterials(forest, false)
assert.equal(forest.userData.treeCount, 101)
for (const mesh of meshes) assert.equal(mesh.count, 101)
const canopy = forest.getObjectByName('canopy')
const colors = canopy.instanceColor.array
assert.ok(colors[0] !== colors[3] || colors[1] !== colors[4], '多树种颜色应有差异')
assert.ok(Math.abs(canopy.instanceMatrix.array[12] - spots[0].x) < 1e-3)
const lowForest = buildInstancedForest(spots, { lowGpu: true })
assert.equal(lowForest.userData.treeCount, 50)
assert.equal(drawCount(lowForest), 2)
assertMaterials(lowForest, true)
lowForest.traverse(obj => { if (obj.isInstancedMesh) assert.equal(obj.count, 50) })
const empty = buildInstancedForest([])
assert.equal(drawCount(empty), 0)
assert.equal(empty.userData.treeCount, 0)
disposeAssetTree(forest)
disposeAssetTree(lowForest)
disposeAssetTree(empty)

const reeds = buildWetlandReeds({ minX: 0, maxX: 12, minZ: -2, maxZ: 3 })
assert.equal(typeof reeds.userData.animate, 'function')
assert.equal(reeds.userData.reedCount, 72)
assert.ok(reeds.userData.shrubCount > 0)
assert.ok(drawCount(reeds) <= 15)
assert.ok(drawCount(reeds) >= 2)
const reedMesh = reeds.getObjectByName('reeds')
const first = Float32Array.from(reedMesh.instanceMatrix.array.slice(0, 16))
reeds.userData.animate(0.85, 0.016)
let swayed = false
for (let i = 0; i < 16; i += 1) if (first[i] !== reedMesh.instanceMatrix.array[i]) swayed = true
assert.equal(swayed, true, '芦苇应随微风摆动')
const lowReeds = buildWetlandReeds({ x: 0, z: 0, w: 10, d: 4 }, { lowGpu: true, count: 40, shrubs: 10 })
assert.equal(lowReeds.userData.reedCount, 20)
assert.equal(lowReeds.userData.shrubCount, 5)
assertMaterials(lowReeds, true)
const reedSpy = spyDispose(reeds)
disposeAssetTree(reeds)
assert.equal(reedSpy.geoHits(), reedSpy.geos.size)
assert.equal(reedSpy.matHits(), reedSpy.mats.size)
reeds.userData.animate(1, 0.016)
disposeAssetTree(lowReeds)
disposeAssetTree(null)

assert.ok(Number(THREE.REVISION) >= 160, '需要 three r160 或与 package.json 兼容的更高修订')
process.stdout.write('assets.check ok ' + drawReport.join(' ') + '\n')
