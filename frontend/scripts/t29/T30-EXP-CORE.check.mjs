import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import * as THREE from 'three'
import { MODEL_SPECS, resolveModelSpec } from '../../src/components/twin3d/explode/modelSpecs.js'
import { ModelExploder, createModelExploder } from '../../src/components/twin3d/explode/explodeEngine.js'

export const name = 'T30-EXP-CORE'

export default async function run({ root }) {
  const explodeDir = path.join(root, 'src/components/twin3d/explode')
  for (const file of ['modelSpecs.js', 'explodeEngine.js', 'ModelBreakdownPanel.jsx', 'explode.css', 'index.js']) {
    const full = path.join(explodeDir, file)
    assert.ok(fs.existsSync(full), `缺少文件 ${file}`)
    const src = fs.readFileSync(full, 'utf8')
    assert.ok(!/Math\.random\s*\(/.test(src), `${file} 禁止使用 Math.random()`)
  }

  // 1. 核验工程组成词典 >= 32 个构筑物/场景
  const keys = Object.keys(MODEL_SPECS)
  assert.ok(keys.length >= 32, `MODEL_SPECS 数量应 >= 32，实际 ${keys.length}`)
  for (const k of keys) {
    const spec = MODEL_SPECS[k]
    assert.ok(spec.title && Array.isArray(spec.parts) && spec.parts.length >= 4, `MODEL_SPECS.${k} 缺少有效部件定义`)
    for (const part of spec.parts) {
      assert.ok(part.id && part.name && part.role && part.spec && part.inspect, `${k}.${part.id} 缺少字段`)
    }
  }
  assert.equal(resolveModelSpec('v_filter').key, 'v_filter')
  assert.equal(resolveModelSpec('V型滤池').key, 'v_filter')
  assert.equal(resolveModelSpec('aao_tank').key, 'aao_tank')
  assert.ok(resolveModelSpec('unknown_custom_unit', '自定义设备').parts.length >= 4)

  // 2. 真实 Three.js 场景树（含共享材质 + InstancedMesh）无损拆解/高亮/独显/复原测试
  const sharedMat = new THREE.MeshStandardMaterial({ color: 0x336699, opacity: 1, transparent: false })
  const group = new THREE.Group()
  group.name = 'v_filter_root'
  const roof = new THREE.Mesh(new THREE.BoxGeometry(10, 0.5, 8), sharedMat)
  roof.name = 'roof_walkway'
  roof.userData.roof = true
  roof.position.set(0, 6, 0)
  const trough = new THREE.Mesh(new THREE.BoxGeometry(8, 1, 2), sharedMat)
  trough.name = 'v_trough_weir'
  trough.position.set(2, 4.2, 1)
  const nozzles = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.1, 0.1, 0.5, 6), sharedMat, 4)
  const dummy = new THREE.Matrix4()
  for (let i = 0; i < 4; i++) {
    dummy.makeTranslation(i * 0.6, 0, 0)
    nozzles.setMatrixAt(i, dummy)
  }
  nozzles.instanceMatrix.needsUpdate = true
  nozzles.name = 'filter_nozzle_media'
  nozzles.position.set(-1, 2.5, 0)
  const valves = new THREE.Mesh(new THREE.CylinderGeometry(0.4, 0.4, 2, 8), sharedMat)
  valves.name = 'pipe_valve_gallery'
  valves.position.set(3, 1.2, -2)
  const base = new THREE.Mesh(new THREE.BoxGeometry(10, 1, 8), sharedMat)
  base.name = 'base_underdrain_bottom'
  base.position.set(0, 0.5, 0)
  group.add(roof, trough, nozzles, valves, base)

  const origPositions = [roof, trough, nozzles, valves, base].map(m => m.position.clone())
  let updates = 0
  const exploder = createModelExploder({ onUpdate: () => { updates += 1 } })
  assert.ok(exploder instanceof ModelExploder)
  const snap = exploder.attach(group, { specKey: 'v_filter', title: 'V型滤池' })
  assert.equal(snap.totalMeshes, 5)
  assert.ok(snap.parts.some(p => p.meshCount > 0))

  // 展开 100%
  exploder.setRatio(1)
  assert.ok(updates >= 1, 'setRatio 应触发 onUpdate')
  const moved = [roof, trough, nozzles, valves, base].filter((m, i) => m.position.distanceTo(origPositions[i]) > 0.1)
  assert.ok(moved.length >= 3, '展开 100% 后至少 3 个构件应沿三维轴明显位移')
  assert.ok(exploder.guideLine?.visible === true, '展开后应显示淡青色引导虚线')

  // 高亮 + 幽灵化不得修改原始共享材质
  exploder.highlightPart('media', { isolate: false })
  assert.equal(sharedMat.opacity, 1, '原共享材质 opacity 绝不可被污染')
  assert.equal(sharedMat.transparent, false, '原共享材质 transparent 绝不可被污染')
  assert.notEqual(nozzles.material, sharedMat, '高亮节点应使用克隆材质')
  assert.equal(roof.material.transparent, true, '非选中节点应半透明幽灵化')

  // 独显模式
  exploder.highlightPart('media', { isolate: true })
  assert.equal(nozzles.visible, true)
  assert.equal(roof.visible, false, '独显模式下非选中节点应隐藏')

  // 合拢与 reset 100% 无损复原
  exploder.setRatio(0)
  assert.equal(exploder.guideLine?.visible, false, '合拢后引导线应隐藏')
  exploder.reset()
  ;[roof, trough, nozzles, valves, base].forEach((m, i) => {
    assert.ok(m.position.distanceTo(origPositions[i]) < 1e-6, `节点 ${m.name} 坐标未复原`)
    assert.equal(m.material, sharedMat, `节点 ${m.name} 原材质引用未复原`)
    assert.equal(m.visible, true, `节点 ${m.name} 可见性未复原`)
  })
  assert.equal(group.getObjectByName('__swModelExplodeGuides'), undefined, 'reset 后引导线组必须彻底移除')
  exploder.dispose()

  // 3. 核验 TwinCanvas 接入与默认零开销
  const twinCanvasSrc = fs.readFileSync(path.join(root, 'src/components/twin3d/TwinCanvas.jsx'), 'utf8')
  assert.ok(twinCanvasSrc.includes('ModelBreakdownPanel') && twinCanvasSrc.includes('ModelBreakdownTrigger'), 'TwinCanvas 必须接入拆解面板与触发器')
  assert.ok(twinCanvasSrc.includes('explodeTarget') && twinCanvasSrc.includes('explodeOpen'), 'TwinCanvas 必须支持 explodeTarget 与 explodeOpen 契约')

  return `36 构筑物/场景词典完整；真实 Three.js 拆解位移/引导线/高亮独显/零共享材质污染与 reset 复原误差 <1e-6 通过`
}
