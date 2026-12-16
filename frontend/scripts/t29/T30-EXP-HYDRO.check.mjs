import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { join } from 'node:path'
import * as THREE from 'three'
import { resolveModelSpec } from '../../src/components/twin3d/explode/modelSpecs.js'

export const name = 'T30-EXP-HYDRO'

export default async function check({ root }) {
  const scenes = [
    {
      name: '水库大坝枢纽 3D',
      file: 'src/pages/hydro/dam3d/ReservoirDam3D.jsx',
      explodeScene: 'reservoir_dam',
      requireExplodeTarget: true,
      triggerLabel: '模型组成 / 拆解',
    },
    {
      name: '多孔节制水闸 3D',
      file: 'src/pages/hydro/gate3d/SluiceGate3D.jsx',
      explodeScene: 'sluice_gate',
      requireExplodeTarget: true,
      triggerLabel: '模型组成 / 拆解',
    },
    {
      name: '复式堤防 3D',
      file: 'src/pages/hydro/levee3d/Levee3D.jsx',
      explodeScene: 'levee',
      requireExplodeTarget: true,
      triggerLabel: '堤身断面拆解',
    },
    {
      name: '大坝安全监测断面 3D',
      file: 'src/pages/hydro/safety3d/DamSafety3D.jsx',
      explodeScene: 'dam_safety',
      requireExplodeTarget: false,
      triggerLabel: '模型组成 / 拆解',
    },
    {
      name: '河道洪水演进 3D',
      file: 'src/pages/hydro/flood3d/FloodRouting3D.jsx',
      explodeScene: 'flood_route',
      requireExplodeTarget: false,
      triggerLabel: '模型组成 / 拆解',
    },
  ]

  for (const item of scenes) {
    const src = await readFile(join(root, item.file), 'utf8')
    assert.ok(src.includes('ModelBreakdownTrigger'), `${item.name} 必须引入并使用 ModelBreakdownTrigger`)
    assert.ok(src.includes(`explodeScene="${item.explodeScene}"`), `${item.name} 必须传入 explodeScene="${item.explodeScene}"`)
    assert.ok(src.includes('explodeOpen={explodeOpen}'), `${item.name} 必须传入 explodeOpen`)
    assert.ok(src.includes('onExplodeOpenChange={setExplodeOpen}'), `${item.name} 必须传入 onExplodeOpenChange`)
    assert.ok(src.includes(item.triggerLabel), `${item.name} 必须提供「${item.triggerLabel}」触发入口`)
    if (item.requireExplodeTarget) {
      assert.ok(src.includes('explodeTarget={explodeTarget}'), `${item.name} 必须传入 explodeTarget`)
    }
    const spec = resolveModelSpec(item.explodeScene)
    assert.equal(spec.key, item.explodeScene, `MODEL_SPECS 缺少 ${item.explodeScene}`)
    assert.ok(Array.isArray(spec.parts) && spec.parts.length >= 4, `${item.explodeScene} 部件定义应 >= 4 层`)
  }

  const worldSrc = await readFile(join(root, 'src/pages/hydro/dam3d/ReservoirDamWorld.js'), 'utf8')
  assert.match(worldSrc, /getExplodeTarget\s*\(\s*selectedKey\s*\)/, 'ReservoirDamWorld.js 必须暴露 getExplodeTarget(selectedKey)')

  // 提取 getExplodeTarget 进行真实 THREE.Group 对象校验
  const methodStart = worldSrc.indexOf('getExplodeTarget(selectedKey)')
  const methodEnd = worldSrc.indexOf('goView(key)', methodStart)
  assert.ok(methodStart >= 0 && methodEnd > methodStart, '未能定位 getExplodeTarget 方法体')
  const methodBody = worldSrc.slice(methodStart, methodEnd)
  const makeTarget = new Function(`return ({ ${methodBody} })`)()
  const hubRoot = new THREE.Group()
  hubRoot.name = 'reservoir-dam-hub'
  const damGroup = new THREE.Group()
  damGroup.name = 'hyd_dam_spillway'
  const gateGroup = new THREE.Group()
  gateGroup.name = 'hyd_gate_discharge'
  hubRoot.add(damGroup, gateGroup)
  const mockWorld = {
    root: hubRoot,
    modelGroups: { hyd_dam_spillway: damGroup, hyd_gate_discharge: gateGroup },
  }

  const fullTarget = makeTarget.getExplodeTarget.call(mockWorld, 'all')
  assert.equal(fullTarget.object, hubRoot, '全枢纽应返回 root Group')
  assert.equal(fullTarget.key, 'reservoir_dam')
  assert.ok(fullTarget.title)

  const damTarget = makeTarget.getExplodeTarget.call(mockWorld, 'dam_body')
  assert.equal(damTarget.object, damGroup, '大坝主体应返回 hyd_dam_spillway')
  assert.equal(damTarget.key, 'reservoir_dam')
  assert.ok(damTarget.title)

  const gateTarget = makeTarget.getExplodeTarget.call(mockWorld, 'gate-1')
  assert.equal(gateTarget.object, gateGroup, '溢洪道闸门应返回 hyd_gate_discharge')
  assert.equal(gateTarget.key, 'reservoir_dam')
  assert.ok(gateTarget.title)

  const hoistTarget = makeTarget.getExplodeTarget.call(mockWorld, 'hoist_house')
  assert.ok(hoistTarget.object?.isObject3D, '启闭机房应返回有效 THREE.Object3D')
  assert.ok(hoistTarget.key && hoistTarget.title)

  return '5 个水利 3D 场景模型拆解联动与 ReservoirDamWorld.getExplodeTarget 校验通过'
}
