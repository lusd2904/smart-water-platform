import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { computeSafeFloatingPos, ensureLngLatInSafeZone, measureMapSafePadding } from '../../src/components/map3d/safePopup.js'

const scriptDir = dirname(fileURLToPath(import.meta.url))
const rootFromScript = resolve(scriptDir, '../..')
const area = (a, b) => Math.max(0, Math.min(a.right, b.right) - Math.max(a.left, b.left)) * Math.max(0, Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top))

async function runCheck({ root = rootFromScript, readFile: read = path => readFile(path, 'utf8'), join: joinPath = join } = {}) {
  const readSource = path => read(joinPath(root, path), 'utf8')
  const [safe, hook, layers, plant] = await Promise.all([
    readSource('src/components/map3d/safePopup.js'),
    readSource('src/components/map3d/useMap3D.js'),
    readSource('src/components/map3d/layers.js'),
    readSource('src/pages/cockpit/PlantMap.jsx'),
  ])
  for (const name of ['measureMapSafePadding', 'ensureLngLatInSafeZone', 'panPopupIntoSafeView', 'computeSafeFloatingPos']) {
    assert.ok(safe.includes('export function ' + name), '缺少 safePopup 导出：' + name)
  }
  const bounds = { left: 0, top: 0, right: 1920, bottom: 1080, width: 1920, height: 1080 }
  const blockers = [
    { left: 0, top: 0, right: 400, bottom: 1080 },
    { left: 1520, top: 0, right: 1920, bottom: 1080 },
    { left: 400, top: 0, right: 1520, bottom: 150 },
  ]
  for (const anchor of [[55, 65], [960, 500], [1860, 1000]]) {
    const pos = computeSafeFloatingPos(anchor, { width: 340, height: 220 }, bounds, blockers)
    const card = { left: pos.left, top: pos.top, right: pos.left + 340, bottom: pos.top + 220 }
    assert.ok(card.left >= bounds.left && card.top >= bounds.top && card.right <= bounds.right && card.bottom <= bounds.bottom, '浮卡必须完整位于视区内')
    for (const blocker of blockers) assert.equal(area(card, blocker), 0, '浮卡与 HUD 遮挡区重叠')
  }
  const narrowBounds = { left: 0, top: 0, right: 500, bottom: 300, width: 500, height: 300 }
  const narrowBlockers = [{ left: 0, top: 0, right: 150, bottom: 300 }, { left: 350, top: 0, right: 500, bottom: 300 }]
  const narrowed = computeSafeFloatingPos([250, 150], { width: 340, height: 160 }, narrowBounds, narrowBlockers)
  assert.equal(narrowed.width, 200, '中心空档不足时浮卡应缩到可用宽度')
  for (const blocker of narrowBlockers) assert.equal(area(narrowed, blocker), 0, '缩窄后的浮卡与 HUD 遮挡区重叠')

  const layout = { blockers: [] }
  const doc = {
    defaultView: { getComputedStyle: () => ({ display: 'block', visibility: 'visible', opacity: '1' }) },
    querySelectorAll: () => layout.blockers,
  }
  const element = (classes, rect) => ({
    nodeType: 1, parentElement: null, ownerDocument: doc, hidden: false,
    getBoundingClientRect: () => rect,
    matches: selector => selector.split(',').some(name => classes.includes(name.trim().replace(/^\./, ''))),
    querySelector: () => null,
  })
  const mapContainer = {
    clientWidth: 1920, clientHeight: 1080, ownerDocument: doc,
    getBoundingClientRect: () => ({ left: 100, top: 50, right: 1060, bottom: 590, width: 960, height: 540 }),
  }
  const leftCol = element(['hud-col.l'], { left: 100, top: 50, right: 305, bottom: 590, width: 205, height: 540 })
  const rightCol = element(['hud-col.r'], { left: 855, top: 50, right: 1060, bottom: 590, width: 205, height: 540 })
  const kpis = element(['hud-kpis'], { left: 300, top: 50, right: 860, bottom: 130, width: 560, height: 80 })
  layout.blockers = [leftCol, rightCol, kpis]
  const scaledPadding = measureMapSafePadding(mapContainer)
  assert.equal(scaledPadding.left, 424, 'screen-fit 缩放后应按可见矩形换算左栏')
  assert.equal(scaledPadding.right, 424, 'screen-fit 缩放后应按可见矩形换算右栏')
  assert.equal(scaledPadding.top, 174, '顶栏应限制地图聚焦安全区')
  layout.blockers = [rightCol, kpis]
  assert.equal(measureMapSafePadding(mapContainer).left, 14, '折叠侧栏后左安全 padding 应释放')
  const mapCalls = []
  const fakeMap = { project: () => ({ x: 90, y: 90 }), easeTo: options => mapCalls.push(options), getContainer: () => mapContainer }
  assert.equal(ensureLngLatInSafeZone(fakeMap, [120.5, 31.2], mapContainer, { width: 320, height: 220 }), true)
  assert.equal(mapCalls[0].duration, 420)
  assert.equal(mapCalls[0].retainPadding, false, '安全聚焦必须清除旧的 retained padding')
  assert.deepEqual(mapCalls[0].padding, measureMapSafePadding(mapContainer))

  assert.match(hook, /measureMapSafePadding\(ref\.current\)/, 'useMap3D 聚焦缺少安全 padding')
  assert.match(hook, /fitOpts\.padding/, 'flyTo/fitPoints 必须接受显式 padding')
  assert.match(hook, /observeMapSafeControls/)
  assert.match(layers, /safePopupPlacement/)
  assert.match(layers, /anchor: placement\.anchor/)
  assert.match(plant, /panPopupIntoSafeView/)
  assert.match(plant, /attachPopupToSafeLayer/)
  assert.match(plant, /safePopupPlacement/)
  return 'T40-02：HUD 安全区浮卡边界与地图弹窗接入检查通过'
}

export default runCheck

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  const result = await runCheck()
  process.stdout.write(result + '\n')
}
