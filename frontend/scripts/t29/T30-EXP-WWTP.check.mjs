import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import * as THREE from 'three'
import { MODEL_SPECS, resolveModelSpec } from '../../src/components/twin3d/explode/modelSpecs.js'
import { ModelExploder } from '../../src/components/twin3d/explode/explodeEngine.js'

export const name = 'T30-EXP-WWTP'

const WWTP_UNIT_KEYS = [
  'bar_screen',
  'fine_screen_grit',
  'aao_tank',
  'circular_clarifier',
  'mbr_tank',
  'membrane_screen',
  'ifas_tank',
  'ags_reactor',
  'high_eff_sed',
  'deep_bed_filter',
  'uv_channel',
  'hypo_disinfect',
  'buffer_tank',
  'blower_house',
  'dosing_house',
  'sludge_dewater',
  'deodor',
]

export default async function check({ root }) {
  const read = rel => fs.readFileSync(path.join(root, rel), 'utf8')

  const twin3dSrc = read('src/pages/wwtp/twin3d/Twin3D.jsx')
  const worldSrc = read('src/pages/wwtp/twin3d/world.js')
  const cssSrc = read('src/pages/wwtp/twin3d/twin3d.css')

  for (const [label, src] of [
    ['Twin3D.jsx', twin3dSrc],
    ['world.js', worldSrc],
    ['twin3d.css', cssSrc],
  ]) {
    assert.ok(!/Math\.random\s*\(/.test(src), `${label} 禁止使用 Math.random()`)
  }

  // 1. 校验 Twin3D.jsx 正确引入并使用 ModelExploder / ModelBreakdownPanel / ModelBreakdownTrigger
  assert.ok(
    /import\s*\{[^}]*ModelExploder[^}]*ModelBreakdownPanel[^}]*ModelBreakdownTrigger[^}]*\}\s*from\s*['"]\.\.\/\.\.\/\.\.\/components\/twin3d\/explode\/index\.js['"]/.test(twin3dSrc),
    'Twin3D.jsx 必须从 ../../../components/twin3d/explode/index.js 引入 ModelExploder、ModelBreakdownPanel、ModelBreakdownTrigger',
  )
  assert.ok(twin3dSrc.includes('getUnitBreakdownTarget'), 'Twin3D.jsx 必须调用 getUnitBreakdownTarget')
  assert.ok(twin3dSrc.includes('requestRender'), 'Twin3D.jsx 必须通过 requestRender 触发重绘')
  assert.ok(/new\s+ModelExploder\s*\(/.test(twin3dSrc), 'Twin3D.jsx 必须实例化 ModelExploder')
  assert.ok(/exploder\.attach\s*\(/.test(twin3dSrc) && /exploder\.setRatio\s*\(\s*(?:nextRatio|0\.85)/.test(twin3dSrc), 'Twin3D.jsx 必须调用 attach 与 setRatio(0.85)')
  assert.ok(/<ModelBreakdownPanel[\s\S]*placement="left"/.test(twin3dSrc), 'Twin3D.jsx 必须渲染左侧停靠的 ModelBreakdownPanel')

  const triggers = twin3dSrc.match(/<ModelBreakdownTrigger\b/g) || []
  assert.ok(triggers.length >= 2, `Twin3D.jsx 需至少包含工具条与单元详情卡 2 处 ModelBreakdownTrigger，实际 ${triggers.length}`)
  assert.ok(twin3dSrc.includes('拆解当前构筑物') && twin3dSrc.includes('模型拆解'), '顶部 .t3-bar 缺少模型拆解入口文案')
  assert.ok(twin3dSrc.includes('模型组成 / 拆解'), '右侧单元详情卡 .t3-side .hd 缺少模型组成/拆解按钮')
  assert.ok(twin3dSrc.includes('.sw-exp-panel'), 'data-blockers 须纳入 .sw-exp-panel 避免三维标签遮挡')
  assert.ok(/exploder\.dispose\s*\(\s*\)/.test(twin3dSrc) && /exploderRef\.current\?\.dispose\s*\(\s*\)/.test(twin3dSrc), 'Twin3D.jsx 必须在切换/关闭/卸载时 dispose 拆解引擎')

  // 2. 校验 world.js 新增方法及旧逻辑兼容
  assert.ok(/\bgetUnitBreakdownTarget\s*\(\s*unitId\s*\)/.test(worldSrc), 'world.js 缺少 getUnitBreakdownTarget(unitId)')
  assert.ok(/this\.byUnit\.get\(\s*unitId\s*\)/.test(worldSrc) && /this\.worldRoot\s*\|\|\s*this\.scene/.test(worldSrc), 'getUnitBreakdownTarget 须支持单单元及全厂主容器')
  assert.ok(/\brequestRender\s*\(\s*\)/.test(worldSrc), 'world.js 缺少 requestRender()')
  for (const compat of ['setExplode', 'selectUnit', 'flyToUnit', 'setCutAll', 'lowGpu']) {
    assert.ok(worldSrc.includes(compat), `world.js 必须保留既有 ${compat} 逻辑`)
  }

  // 3. 校验 twin3d.css 安全区与左右停靠布局
  assert.ok(cssSrc.includes('.sw-exp-panel--left') && cssSrc.includes('--hud-copilot-safe-h'), 'twin3d.css 必须配置 .sw-exp-panel--left 与 --hud-copilot-safe-h 安全区避让')

  // 4. 校验 17 座污水厂构筑物模型文件与 MODEL_SPECS 精确解析及无 Math.random()
  assert.equal(WWTP_UNIT_KEYS.length, 17, '污水厂构筑物清单应为 17 座')
  for (const key of WWTP_UNIT_KEYS) {
    const modelPath = path.join(root, 'src/pages/wwtp/twin3d/models', `${key}.js`)
    assert.ok(fs.existsSync(modelPath), `缺少污水厂 3D 模型文件 ${key}.js`)
    const modelSrc = fs.readFileSync(modelPath, 'utf8')
    assert.ok(!/Math\.random\s*\(/.test(modelSrc), `models/${key}.js 禁止使用 Math.random()`)

    assert.ok(MODEL_SPECS[key], `MODEL_SPECS 缺少构筑物词典 ${key}`)
    const resolved = resolveModelSpec(key, MODEL_SPECS[key].title)
    assert.equal(resolved.key, key, `resolveModelSpec(${key}) 应精确命中 ${key}`)
    assert.ok(Array.isArray(resolved.parts) && resolved.parts.length >= 4, `${key} 拆解组成层数应 >= 4`)
  }
  assert.equal(resolveModelSpec('wwtp', '污水处理厂 · 全厂工艺').key, 'wwtp', 'wwtp 全厂词典应精确解析')

  // 5. 最小 Three.js 场景验证单构筑物拆解与无损复原
  const mat = new THREE.MeshStandardMaterial({ color: 0x3b82f6 })
  const unitGroup = new THREE.Group()
  unitGroup.userData.modelKey = 'aao_tank'
  unitGroup.userData.unitType = 'aao_tank'
  const walkway = new THREE.Mesh(new THREE.BoxGeometry(12, 0.3, 2), mat)
  walkway.name = 'walkway_rail'
  walkway.position.set(0, 5, 0)
  const mixer = new THREE.Mesh(new THREE.CylinderGeometry(0.4, 0.4, 1.5, 8), mat)
  mixer.name = 'aao_mixer_equip'
  mixer.position.set(-2, 2.2, 0)
  const bottom = new THREE.Mesh(new THREE.BoxGeometry(12, 0.8, 8), mat)
  bottom.name = 'tank_base_bottom'
  bottom.position.set(0, 0.4, 0)
  unitGroup.add(walkway, mixer, bottom)

  const orig = [walkway, mixer, bottom].map(m => m.position.clone())
  let renders = 0
  const exploder = new ModelExploder({ onUpdate: () => { renders += 1 } })
  const snap = exploder.attach(unitGroup, { specKey: 'aao_tank', title: 'AAO生物池' })
  assert.equal(snap.totalMeshes, 3)
  exploder.setRatio(0.85)
  assert.ok(renders >= 1, 'setRatio(0.85) 应触发 requestRender 回调')
  assert.ok(walkway.position.distanceTo(orig[0]) > 0.1, '拆解展开后构件应产生三维位移')
  exploder.highlightPart(snap.parts[0].id, { isolate: false })
  assert.equal(mat.opacity, 1, '高亮/幽灵化不得污染原始材质')
  exploder.dispose()
  ;[walkway, mixer, bottom].forEach((m, i) => {
    assert.ok(m.position.distanceTo(orig[i]) < 1e-6, `dispose 后节点 ${m.name} 坐标须无损复原`)
    assert.equal(m.material, mat, `dispose 后节点 ${m.name} 原始材质引用须无损复原`)
  })

  return 'T30-EXP-WWTP：17 座污水厂构筑物 + 全厂拆解词典、Twin3D 双入口联动、左侧面板避让与无损复原检查通过'
}
