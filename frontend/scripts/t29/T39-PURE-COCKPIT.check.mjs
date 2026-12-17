// T39-PURE-COCKPIT：全站驾驶舱“纯态势展示 · 零业务操作 · 零跨系统贯通噪音”架构边界永久门禁。
import { readdir } from 'node:fs/promises'

const COCKPIT_DIRS = ['cockpit', 'crossdomain', 'wwtp', 'supply', 'drainage', 'hydro', 'rural', 'ai']

// 已卸载未挂载的历史孤立文件，不纳入活跃驾驶舱扫描（并在下方断言它们未被主页面引用）
const UNMOUNTED_LEGACY = new Set([
  'src/pages/cockpit/BriefingModal.jsx',
  'src/pages/crossdomain/BusinessLinePanel.jsx',
  'src/pages/ai/common.jsx',
])

const stripComments = src =>
  src
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/(^|[^:\\])\/\/[^\n]*/g, '$1')

async function walkJsx(absDir, relBase, join) {
  const out = []
  const entries = await readdir(absDir, { withFileTypes: true })
  for (const ent of entries) {
    const rel = relBase + '/' + ent.name
    const abs = join(absDir, ent.name)
    if (ent.isDirectory()) {
      out.push(...await walkJsx(abs, rel, join))
    } else if (ent.isFile() && ent.name.endsWith('.jsx')) {
      out.push(rel)
    }
  }
  return out
}

export default async function ({ root, readFile, join }) {
  const files = []
  for (const dir of COCKPIT_DIRS) {
    files.push(...await walkJsx(join(root, 'src/pages', dir), 'src/pages/' + dir, join))
  }
  const activeFiles = files.filter(f => !UNMOUNTED_LEGACY.has(f))
  const errors = []

  // 1. 确认孤立文件与全站贯通噪音条未被挂载
  const [layout, portal, overview, crossdomain, twin] = await Promise.all([
    readFile(join(root, 'src/components/Layout.jsx'), 'utf8'),
    readFile(join(root, 'src/pages/portal/Portal.jsx'), 'utf8'),
    readFile(join(root, 'src/pages/cockpit/Overview.jsx'), 'utf8'),
    readFile(join(root, 'src/pages/crossdomain/Crossdomain.jsx'), 'utf8'),
    readFile(join(root, 'src/pages/wwtp/twin/Twin.jsx'), 'utf8'),
  ])

  for (const [label, src, forbidden] of [
    ['Layout.jsx 禁止挂载 GlobalChainBreadcrumb', layout, 'GlobalChainBreadcrumb'],
    ['Layout.jsx 禁止挂载 CockpitCommandModal', layout, 'CockpitCommandModal'],
    ['Portal.jsx 禁止挂载 WaterChainBar', portal, 'WaterChainBar'],
    ['Portal.jsx 禁止挂载 CockpitCommandModal', portal, 'CockpitCommandModal'],
    ['Overview.jsx 禁止挂载 WaterChainBar', overview, 'WaterChainBar'],
    ['Overview.jsx 禁止挂载 BriefingModal', overview, 'BriefingModal'],
    ['Overview.jsx 禁止挂载 StormSimBar', overview, 'StormSimBar'],
    ['Crossdomain.jsx 禁止挂载 BusinessLinePanel', crossdomain, 'BusinessLinePanel'],
    ['Crossdomain.jsx 禁止挂载 StormSimBar', crossdomain, 'StormSimBar'],
    ['Twin.jsx 禁止挂载 PlantNetworkLinks', twin, 'PlantNetworkLinks'],
    ['Twin.jsx 禁止挂载 ChainBreadcrumb', twin, 'ChainBreadcrumb'],
  ]) {
    if (stripComments(src).includes(forbidden)) errors.push(label)
  }

  // 2. 扫描全量驾驶舱活跃组件：零 /biz/ 深链、零 CSV 导出、零业务写接口
  const forbiddenDeepLink = /<HudDeepLink\b|deepLink\s*\(\s*['"]\/biz\/|\bto\s*=\s*['"]\/biz\//g
  const forbiddenExport = /导出[^'"\n`<>]*CSV|downloadCsv\s*\(|downloadOutfallCsv\s*\(|downloadPumpLedgerCsv\s*\(|downloadRuralCsv\s*\(|exportDrainageCsv\s*\(|exportNetworkInventoryCsv\s*\(/g
  const forbiddenWriteApi = /\b(?:w2api\.adopt|supApi\.leakCreate|supApi\.dispCreate|dapi\.dispatchCreate|dapi\.dispatchUpdate|dapi\.repairPlan|hydApi\.floodLaunch|hydApi\.floodUpdate|hydApi\.jointFloodRehearsal|aiApi\.visionEventUpdate|aiApi\.agentSign|api\.workorderCreate|api\.workorderUpdate|eqApi\.inspectToWO)\s*\(/g

  for (const rel of activeFiles) {
    const raw = await readFile(join(root, rel), 'utf8')
    const clean = stripComments(raw)
    for (const [kind, rx] of [
      ['禁止业务系统深链/跳转', forbiddenDeepLink],
      ['禁止台账 CSV 导出', forbiddenExport],
      ['禁止业务写操作接口', forbiddenWriteApi],
    ]) {
      rx.lastIndex = 0
      const m = rx.exec(clean)
      if (m) errors.push(`${rel} ${kind}: ${m[0]}`)
    }
  }

  if (errors.length) {
    throw new Error('T39-PURE-COCKPIT 驾驶舱纯展示边界违规：\n' + errors.slice(0, 20).join('\n'))
  }
  return `T39-PURE-COCKPIT：已扫描 ${activeFiles.length} 个驾驶舱文件，确认零 /biz 深链、零 CSV 导出与零业务写操作`
}
