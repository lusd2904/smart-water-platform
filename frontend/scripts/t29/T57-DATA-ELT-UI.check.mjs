// T57-DATA-ELT-UI：前端数据中台真实 ELT / SQL 迁移 / 运行态诊断与物联引擎状态静态检查
// 断言 Data.jsx 接入 /elt/status、/elt/run、/quality/execute、/schema/migrations、/runtime/health，
// 写操作受 data.quality.fix / canFix 守卫，且 iot/Overview.jsx 接入 /iot/platform/status。
export default async function ({ root, readFile, join }) {
  const dataPath = join(root, 'src', 'pages', 'biz', 'Data.jsx')
  const iotPath = join(root, 'src', 'pages', 'biz', 'iot', 'Overview.jsx')
  const dataText = await readFile(dataPath, 'utf8')
  const iotText = await readFile(iotPath, 'utf8')

  const requiredDataEndpoints = [
    '/elt/status',
    '/elt/run',
    '/quality/execute',
    '/schema/migrations',
    '/runtime/health',
  ]
  for (const ep of requiredDataEndpoints) {
    if (!dataText.includes(ep)) {
      throw new Error(`T57-DATA-ELT-UI：src/pages/biz/Data.jsx 缺少接口调用 ${ep}`)
    }
  }

  const qualityStart = dataText.indexOf('function Quality()')
  const opsStart = dataText.indexOf('function Ops()')
  if (qualityStart < 0 || opsStart < 0 || opsStart <= qualityStart) {
    throw new Error('T57-DATA-ELT-UI：未能在 Data.jsx 定位 Quality() 与 Ops() 函数边界')
  }
  const qualityBlock = dataText.slice(qualityStart, dataText.indexOf('\n// ====', qualityStart))
  const opsBlock = dataText.slice(opsStart)

  if (!qualityBlock.includes("can('data.quality.fix')") || !qualityBlock.includes('canFix')) {
    throw new Error("T57-DATA-ELT-UI：Quality() 未绑定 data.quality.fix / canFix 权限判断")
  }
  if (!qualityBlock.includes('/quality/execute') || !/if\s*\(\s*!canFix/.test(qualityBlock)) {
    throw new Error('T57-DATA-ELT-UI：Quality() 中触发 /quality/execute 必须受 canFix 守卫')
  }
  if (!/canFix\s*\?\s*\([\s\S]*?runQualityRules/.test(qualityBlock)) {
    throw new Error('T57-DATA-ELT-UI：Quality() 中执行 SQL 质量规则按钮必须受 canFix 条件渲染守卫')
  }

  if (!opsBlock.includes("can('data.quality.fix')") || !opsBlock.includes('canFix')) {
    throw new Error("T57-DATA-ELT-UI：Ops() 未绑定 data.quality.fix / canFix 权限判断")
  }
  if (!opsBlock.includes('/elt/run') || !/if\s*\(\s*!canFix/.test(opsBlock)) {
    throw new Error('T57-DATA-ELT-UI：Ops() 中触发 /elt/run 必须受 canFix 守卫')
  }
  if (!/canFix\s*\?\s*\([\s\S]*?triggerElt/.test(opsBlock)) {
    throw new Error('T57-DATA-ELT-UI：Ops() 中触发真实 ELT 按钮必须受 canFix 条件渲染守卫')
  }

  if (!iotText.includes('/iot/platform/status')) {
    throw new Error('T57-DATA-ELT-UI：src/pages/biz/iot/Overview.jsx 缺少 /iot/platform/status 调用')
  }

  return 'T57-DATA-ELT-UI 通过：Data.jsx 5 个真实接口与 canFix/data.quality.fix 守卫、iot/Overview.jsx /iot/platform/status 均已就绪'
}
