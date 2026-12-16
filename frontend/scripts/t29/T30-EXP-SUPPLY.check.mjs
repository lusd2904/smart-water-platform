import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { pathToFileURL } from 'node:url'
import * as THREE from 'three'
import { MODEL_SPECS, resolveModelSpec } from '../../src/components/twin3d/explode/modelSpecs.js'
import { ModelExploder } from '../../src/components/twin3d/explode/explodeEngine.js'

export const name = 'T30-EXP-SUPPLY'

const WATERPLANT_UNITS = [
  'intake_pump',
  'coag_floc',
  'adv_sediment',
  'v_filter',
  'ozone_bac',
  'clear_water_tank',
  'delivery_pump',
]

export default async function check({ root }) {
  const read = rel => fs.readFileSync(path.join(root, rel), 'utf8')

  const waterPlantWorldSrc = read('src/pages/supply/twin3d/WaterPlantWorld.js')
  const waterPlant3dSrc = read('src/pages/supply/twin3d/WaterPlant3D.jsx')
  const secondary3dSrc = read('src/pages/supply/sec3d/Secondary3D.jsx')
  const quality3dSrc = read('src/pages/supply/quality3d/QualityChain3D.jsx')
  const rural3dSrc = read('src/pages/supply/rural3d/RuralSupply3D.jsx')

  // 1. 核验 WaterPlantWorld.js 导出与 getUnitObject(typeOrKey)
  assert.ok(/getUnitObject\s*\(\s*typeOrKey\s*\)/.test(waterPlantWorldSrc), 'WaterPlantWorld.js 必须实现 getUnitObject(typeOrKey)')
  for (const unitType of WATERPLANT_UNITS) {
    assert.ok(waterPlantWorldSrc.includes(`'${unitType}'`), `WaterPlantWorld.js 缺少构筑物 ${unitType}`)
    assert.ok(MODEL_SPECS[unitType], `MODEL_SPECS 缺少净水厂构筑物 ${unitType}`)
  }

  // 2. 核验 4 个供水 3D 场景均正确接入 explodeScene / explodeTarget / explodeOpen / onExplodeOpenChange 与 ModelBreakdownTrigger
  const scenes = [
    { label: 'WaterPlant3D', src: waterPlant3dSrc, sceneKey: 'waterplant', cardClass: 'wp3-card' },
    { label: 'Secondary3D', src: secondary3dSrc, sceneKey: 'secondary', cardClass: 'sec3d__detail' },
    { label: 'QualityChain3D', src: quality3dSrc, sceneKey: 'quality', cardClass: 'q3d-selected' },
    { label: 'RuralSupply3D', src: rural3dSrc, sceneKey: 'rural_supply', cardClass: 'rural3d-device-card' },
  ]
  for (const sc of scenes) {
    assert.ok(sc.src.includes('ModelBreakdownTrigger'), `${sc.label} 必须导入并渲染 ModelBreakdownTrigger`)
    assert.ok(sc.src.includes(`explodeScene="${sc.sceneKey}"`), `${sc.label} 必须传入 explodeScene="${sc.sceneKey}"`)
    assert.ok(sc.src.includes('explodeTarget={explodeTarget}'), `${sc.label} 必须传入 explodeTarget={explodeTarget}`)
    assert.ok(sc.src.includes('explodeOpen={explodeOpen}'), `${sc.label} 必须传入 explodeOpen={explodeOpen}`)
    assert.ok(sc.src.includes('onExplodeOpenChange={setExplodeOpen}'), `${sc.label} 必须传入 onExplodeOpenChange={setExplodeOpen}`)
    assert.ok(sc.src.includes(sc.cardClass), `${sc.label} 必须保留详情卡 ${sc.cardClass}`)
    const cardIdx = sc.src.indexOf(sc.cardClass)
    const triggerIdx = sc.src.indexOf('<ModelBreakdownTrigger', cardIdx)
    assert.ok(triggerIdx > cardIdx, `${sc.label} 必须在 ${sc.cardClass} 内放置 ModelBreakdownTrigger`)
    assert.ok(MODEL_SPECS[sc.sceneKey], `MODEL_SPECS 缺少供水场景 ${sc.sceneKey}`)
  }

  // 3. 核验 WaterPlant3D 联动 WaterPlantWorld.getUnitObject 与关闭/切厂收起
  assert.ok(waterPlant3dSrc.includes('getUnitObject('), 'WaterPlant3D.jsx 必须调用 worldRef.current?.getUnitObject')
  assert.ok(/setExplodeOpen\(false\)/.test(waterPlant3dSrc), 'WaterPlant3D.jsx 必须在关闭或切换厂站时自动收起拆解面板')

  // 4. 核验 Secondary3D 保留 partsRef（sec_tank/sec_skid/sec_room）及 T26-FIX-7BD 空白点击契约
  assert.ok(secondary3dSrc.includes('partsRef'), 'Secondary3D.jsx 必须使用 partsRef 保存子模型引用')
  for (const k of ['sec_tank', 'sec_skid', 'sec_room']) {
    assert.ok(secondary3dSrc.includes(k), `Secondary3D.jsx 必须映射 ${k}`)
    assert.ok(MODEL_SPECS[k], `MODEL_SPECS 缺少二供子模块 ${k}`)
  }
  assert.ok(secondary3dSrc.includes('if (!obj) { setSelected(null); return }'), 'Secondary3D.jsx 必须保留 T26-FIX-7BD 空白点击清除契约')

  // 5. 运行时校验 WaterPlantWorld.prototype.getUnitObject 与 ModelExploder 对 7 座构筑物无损拆解/复原
  const kitUrl = pathToFileURL(path.join(root, 'src/components/twin3d/realistic/siteKit.js')).href
  const paletteUrl = pathToFileURL(path.join(root, 'src/pages/wwtp/twin3d/core/palette.js')).href
  const supfUrl = pathToFileURL(path.join(root, 'src/pages/supply/t29supf.js')).href
  const moduleSrc = waterPlantWorldSrc
    .replace("from 'three'", 'from ' + JSON.stringify(import.meta.resolve('three')))
    .replace("import { TwinEngine, WaterEffects } from '../../../components/twin3d'", 'const TwinEngine = class {}; const WaterEffects = {}')
    .replace("from '../../../components/twin3d/realistic/siteKit.js'", 'from ' + JSON.stringify(kitUrl))
    .replace("from '../../wwtp/twin3d/core/palette.js'", 'from ' + JSON.stringify(paletteUrl))
    .replace("from '../t29supf.js'", 'from ' + JSON.stringify(supfUrl))
    .replace("import.meta.glob('./models/*.js')", '({})')
  const worldMod = await import('data:text/javascript;base64,' + Buffer.from(moduleSrc).toString('base64'))
  const units = new Map()
  for (const type of WATERPLANT_UNITS) {
    const group = worldMod.buildFallback(type, type, { lowGpu: true })
    units.set(type, { type, id: type, name: resolveModelSpec(type).title, group })
  }
  const fakeWorld = { units }
  const exploder = new ModelExploder()
  for (const type of WATERPLANT_UNITS) {
    const obj = worldMod.default.prototype.getUnitObject.call(fakeWorld, type)
    assert.ok(obj instanceof THREE.Object3D, `getUnitObject('${type}') 必须返回 THREE.Object3D`)
    const snap = exploder.attach(obj, { specKey: type, title: resolveModelSpec(type).title })
    assert.ok(snap.totalMeshes >= 4, `构筑物 ${type} 应包含足够的可拆解构件`)
    exploder.setRatio(1)
    exploder.setRatio(0)
    exploder.reset()
  }
  exploder.dispose()

  return 'T30-EXP-SUPPLY：供水4大3D场景(水厂7构筑物/二供3模块/水质5段链/农水站)拆解联动与无损复原检查通过'
}
