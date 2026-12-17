import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import * as THREE from 'three'
import { ModelExploder } from '../../src/components/twin3d/explode/explodeEngine.js'
import checkCore from './T30-EXP-CORE.check.mjs'
import checkWwtp from './T30-EXP-WWTP.check.mjs'

export const name = 'T40-EXPLODE-UX'

const CONTRACT_FILES = [
  'src/components/twin3d/explode/explodeEngine.js',
  'src/components/twin3d/explode/ModelBreakdownPanel.jsx',
  'src/components/twin3d/explode/explode.css',
  'src/components/twin3d/TwinCanvas.jsx',
  'src/pages/wwtp/twin3d/Twin3D.jsx',
  'src/pages/wwtp/twin3d/world.js',
  'src/pages/wwtp/twin3d/twin3d.css',
]

const read = (root, rel) => fs.readFileSync(path.join(root, rel), 'utf8')
const requireText = (condition, message) => assert.ok(condition, `T40-EXPLODE-UX 契约失败：${message}`)

function assertBoxClose(actual, expected, message) {
  assert.ok(actual?.isBox3 && expected?.isBox3, message)
  assert.ok(actual.min.distanceTo(expected.min) < 1e-5, `${message}（min 不一致）`)
  assert.ok(actual.max.distanceTo(expected.max) < 1e-5, `${message}（max 不一致）`)
}

function verifyLayeredExplode() {
  const root = new THREE.Group()
  root.name = 'aao_model_root'
  root.position.set(12, 3, -4)
  root.rotation.y = 0.31
  root.scale.set(1.4, 1.8, 0.8)

  const shared = new THREE.MeshStandardMaterial({ color: 0x4f8fc3 })
  const addMesh = (name, geometry, position, parent = root) => {
    const mesh = new THREE.Mesh(geometry, shared)
    mesh.name = name
    mesh.position.set(...position)
    parent.add(mesh)
    return mesh
  }

  const ground = new THREE.Group()
  ground.name = 'site_terrain'
  root.add(ground)
  const terrain = addMesh('terrain_surface', new THREE.BoxGeometry(900, 2, 900), [0, -4, 0], ground)
  const road = addMesh('access_road', new THREE.BoxGeometry(700, 0.3, 18), [0, -2, 240], ground)
  const water = addMesh('water_base', new THREE.BoxGeometry(500, 0.2, 160), [0, -1, -210], ground)

  const railA = addMesh('walkway_rail_a', new THREE.BoxGeometry(5, 0.25, 0.25), [-1, 5, 0])
  const railB = addMesh('walkway_rail_b', new THREE.BoxGeometry(5, 0.25, 0.25), [1, 4.7, 0])
  const mixer = addMesh('aao_mixer_equip', new THREE.CylinderGeometry(0.4, 0.4, 1.5, 8), [0, 2.4, 0])
  const wall = addMesh('tank_wall', new THREE.BoxGeometry(6, 1.4, 6), [0, 1.4, 0])
  const base = addMesh('base_bottom', new THREE.BoxGeometry(6, 0.8, 6), [0, 0.4, 0])
  root.updateWorldMatrix(true, true)

  const original = new Map([railA, railB, mixer, wall, base].map(mesh => {
    const position = mesh.getWorldPosition(new THREE.Vector3())
    return [mesh, position]
  }))
  const backdropPositions = new Map([terrain, road, water].map(mesh => [mesh, mesh.position.clone()]))
  const exploder = new ModelExploder()
  exploder.attach(root, { specKey: 'aao_tank', title: 'AAO 生物反应池' })

  assert.equal(exploder.getDiagnostics().candidateCount, 5, '地形、道路、水体基底必须排除在候选构件之外')
  assert.equal(exploder.getDiagnostics().ignoredStatic, 3, '应统计被隔离的静态背景')
  assert.ok(exploder.getDiagnostics().layerStep > 0, '应计算自适应垂直分层间距')
  assert.ok(exploder.getDiagnostics().radialScale <= 0.08, '横向外扩比例必须受限')
  assert.ok(exploder.getDiagnostics().maxRadialOffset < 2, '横向外扩距离必须随模型尺寸封顶')

  exploder.setRatio(1)
  const deltaA = railA.getWorldPosition(new THREE.Vector3()).sub(original.get(railA))
  const deltaB = railB.getWorldPosition(new THREE.Vector3()).sub(original.get(railB))
  assert.ok(Math.abs(deltaA.y - deltaB.y) < 1e-5, '同工艺层部件应保持相同垂直层位')
  assert.ok(Math.abs(deltaA.x - deltaB.x) < 0.3 && Math.abs(deltaA.z - deltaB.z) < 0.3, '同层部件不得被大跨度横向炸散')
  assert.ok(deltaA.y > 0, '上部构件应沿世界 +Y 方向分层抬升')

  const visibleBounds = exploder.getExplodedBounds()
  assert.ok(visibleBounds?.isBox3 && !visibleBounds.isEmpty(), '拆解后应返回有效的构件包围盒')
  for (const mesh of [terrain, road, water]) {
    assert.deepEqual(mesh.position.toArray(), backdropPositions.get(mesh).toArray(), '静态环境对象不得参与拆解位移')
  }

  exploder.highlightPart('walkway', { isolate: true })
  root.updateWorldMatrix(true, true)
  const isolatedExpected = new THREE.Box3().setFromObject(railA).union(new THREE.Box3().setFromObject(railB))
  const diagnostics = exploder.getDiagnostics()
  assert.equal(diagnostics.visibleCount, 2, '诊断计数应排除独显模式隐藏的构件')
  assertBoxClose(exploder.getExplodedBounds(), isolatedExpected, '隔离包围盒应只包含当前可见部件')
  assertBoxClose(diagnostics.bounds, isolatedExpected, '诊断包围盒应反映当前可见部件')

  exploder.dispose()
  for (const [mesh, position] of original) {
    assert.ok(mesh.getWorldPosition(new THREE.Vector3()).distanceTo(position) < 1e-5, `${mesh.name} dispose 后位置应还原`)
    assert.equal(mesh.material, shared, `${mesh.name} dispose 后材质引用应还原`)
  }
  shared.dispose()
  root.traverse(object => object.geometry?.dispose?.())
}

export default async function check({ root }) {
  const sources = Object.fromEntries(CONTRACT_FILES.map(file => [file, read(root, file)]))
  for (const [file, source] of Object.entries(sources)) {
    requireText(!/Math\.random\s*\(/.test(source), `${file} 不得使用随机拆解`)
    requireText(!/console\s*\.\s*log\s*\(/.test(source), `${file} 不得留下 console.log`)
  }

  const engine = sources['src/components/twin3d/explode/explodeEngine.js']
  const panel = sources['src/components/twin3d/explode/ModelBreakdownPanel.jsx']
  const explodeCss = sources['src/components/twin3d/explode/explode.css']
  const canvas = sources['src/components/twin3d/TwinCanvas.jsx']
  const twin3d = sources['src/pages/wwtp/twin3d/Twin3D.jsx']
  const world = sources['src/pages/wwtp/twin3d/world.js']
  const wwtpCss = sources['src/pages/wwtp/twin3d/twin3d.css']

  requireText(engine.includes('layerLift') && engine.includes('layerStep') && engine.includes('radialScale = 0.06'), '引擎应以自适应垂直分层为主、克制横向外扩')
  requireText(/radialScale\s*=\s*0\.0[0-8]/.test(engine) && /Math\.min\(radialScale, maxRadialOffset/.test(engine), '横向偏移应按模型尺寸归一化并封顶')
  requireText(engine.includes('isStaticBackdrop') && engine.includes('ignoredStatic') && engine.includes('site_base') && engine.includes('地形'), '引擎应过滤静态园区背景并记录诊断')
  requireText(/_box\.union\(_itemBox\)/.test(engine), '拆解尺度包围盒只能累积可参与位移的构件')
  requireText(engine.includes('getExplodedBounds()') && engine.includes('getDiagnostics()'), '引擎应暴露可见构件包围盒与诊断数据')

  requireText(panel.includes('targets = []') && panel.includes('activeTargetId') && panel.includes('onSelectTarget'), '面板应兼容并接收构筑物切换 props')
  requireText(panel.includes('sw-exp-targets') && panel.includes('targetList.map') && panel.includes('onSelectTarget?.(target.id)'), '面板应渲染目标快切胶囊')
  requireText(panel.includes("document.documentElement.dataset.swExplodeOpen = '1'") && panel.includes('delete document.documentElement.dataset.swExplodeOpen'), '面板应设置并在关闭/卸载时清理全局拆解标志')

  const blockers = explodeCss.match(/html\[data-sw-explode-open="1"\]\s*:is\(([^)]+)\)\s*\{([^}]+)\}/)
  requireText(!!blockers, '应通过 data-sw-explode-open 标记精确处理遮挡 HUD')
  for (const selector of ['.hud-cols', '.tw-cols-shell', '.hud-stage-fg > .hud-kpis', '.hud-stage-fg > .sup-a-top', '.hud-stage-fg > .drh-mid', '.hud-stage-fg > .rr-mid']) {
    requireText(blockers[1].includes(selector), `HUD 避让缺少阻挡兄弟栏 ${selector}`)
  }
  requireText(!blockers[1].includes('.hud-stage-bg') && !/\.sw-exp-panel(?:\s|,|\)|$)/.test(blockers[1]), 'HUD 避让不得隐藏背景舞台或拆解面板祖先')
  requireText(blockers[2].includes('opacity: 0') && blockers[2].includes('visibility: hidden') && blockers[2].includes('pointer-events: none'), 'HUD 避让应淡出并禁用遮挡层交互')
  requireText(/html\[data-sw-explode-open="1"\]\s+\.sw-exp-panel[\s\S]*?width:\s*min\(320px/.test(explodeCss), '拆解面板应紧凑贴左且不超过 320px')
  requireText(explodeCss.includes('visibility: visible') && explodeCss.includes('pointer-events: auto'), '拆解面板与触发器在避让态应保持可见可点')

  for (const prop of ['explodeTargets', 'activeExplodeTargetId', 'onSelectExplodeTarget']) {
    requireText(canvas.includes(prop), `TwinCanvas 应接收并透传 ${prop}`)
  }
  requireText(canvas.includes('getExplodedBounds') && canvas.includes('setLabelsVisible?.(false)') && canvas.includes('engine.flyTo?.(position, target'), 'TwinCanvas 应隐藏标签并按拆解包围盒偏心对焦')
  requireText(canvas.includes('explodeCameraRef') && canvas.includes('explodeLabelsRef') && canvas.includes('flyTo?.(saved.position, saved.target'), 'TwinCanvas 关闭拆解后应恢复原相机和标签设置')

  requireText(twin3d.includes('getBreakdownTargets') && twin3d.includes('targets[0]') && twin3d.includes('setBreakdownMode?.(true, selectedTargetId)'), '污水厂应默认选择真实核心构筑物且永不回退整场景')
  requireText(twin3d.includes('getUnitBreakdownTarget(selectedTargetId)') && twin3d.includes('<ModelBreakdownPanel') && twin3d.includes('activeTargetId={breakdownTargetId}'), '污水厂应将选中构筑物作为拆解目标并允许切换')
  requireText(/this\.byUnit\.get\(unitId\)/.test(world) && world.includes('getBreakdownTargets()') && world.includes('aao_tank'), '场景目标应来自已装配单元并优先 AAO')
  requireText(world.includes('this.worldRoot || this.scene') && world.includes('requestRender()') && world.includes('setBreakdownMode(active'), 'world.js 应提供单体目标、重绘与拆解模式契约')
  requireText(world.includes('applyBreakdownFade') && world.includes('clearBreakdownFade') && world.includes('depthWrite = false'), '周边淡化材质应在关闭时无损恢复')
  requireText(world.includes('this.labels.visible = false') && world.includes('this.labels.visible = this.labelsOn'), '场景浮标应在拆解时隐藏并恢复用户标签开关')
  requireText(world.includes('flyToBreakdownBounds') && world.includes('this.flyTo(pos, target, 1.4)'), '污水厂应为当前拆解包围盒安排平滑偏心镜头')
  requireText(wwtpCss.includes('.sw-exp-panel--left') && wwtpCss.includes('left:16px') && wwtpCss.includes('--hud-copilot-safe-h'), '污水厂拆解面板应贴左并保留底部安全区')

  verifyLayeredExplode()
  await checkCore({ root })
  await checkWwtp({ root })
  return '静态背景隔离、垂直分层、可见构件包围盒、HUD 避让、构筑物切换与 T30 兼容检查通过'
}

const invokedPath = process.argv[1] ? pathToFileURL(path.resolve(process.argv[1])).href : ''
if (invokedPath === import.meta.url) {
  const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..')
  check({ root }).then(result => {
    process.stdout.write(result + '\n')
  }).catch(error => {
    process.stderr.write((error?.stack || String(error)) + '\n')
    process.exitCode = 1
  })
}
