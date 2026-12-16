import { readdir } from 'node:fs/promises'

export default async function t29supfCheck({ root, readFile, join }) {
  const t29supfAssert = (condition, message) => { if (!condition) throw new Error('T29-SUPF：' + message) }
  const t29supfRead = path => readFile(join(root, path), 'utf8')
  const t29supfWalk = async directory => {
    const files = []
    for (const entry of await readdir(directory, { withFileTypes: true })) {
      const path = join(directory, entry.name)
      if (entry.isDirectory()) files.push(...await t29supfWalk(path))
      else if (/\.(?:jsx?|css)$/.test(entry.name)) files.push(path)
    }
    return files
  }

  const t29supfHelpers = await import(new URL('../../src/pages/supply/t29supf.js', import.meta.url).href)
  const t29supfMeasured = { value: 0, source: 'measured', isDemo: false, state: 'measured', q: 0, asOf: '2026-12-16T03:04:05Z' }
  t29supfAssert(t29supfHelpers.t29supfNumber(null) === null && t29supfHelpers.t29supfNumber(false) === null, 'null 或布尔值不得变成数值')
  t29supfAssert(t29supfHelpers.t29supfValue(t29supfMeasured) === 0, '可信实测的真实零值必须保留')
  for (const t29supfBad of [
    { ...t29supfMeasured, q: 1 },
    { ...t29supfMeasured, q: undefined },
    { ...t29supfMeasured, source: 'seed', isDemo: true },
    { ...t29supfMeasured, source: 'estimated' },
    { ...t29supfMeasured, source: 'missing', state: 'stale' },
    { ...t29supfMeasured, source: 'missing', state: 'quality_error' },
    { ...t29supfMeasured, source: 'missing', state: 'non_measured' },
    { ...t29supfMeasured, source: 'missing', state: 'ambiguous' },
    { ...t29supfMeasured, source: 'missing', state: 'missing' },
  ]) t29supfAssert(t29supfHelpers.t29supfValue(t29supfBad) === null, '坏质量、非实测、过期、缺测、重复绑定与种子不得作为数值')
  for (const [state, reason] of Object.entries({ quality_error: '坏质量', non_measured: '非实测', stale: '过期', missing: '未接入', ambiguous: '绑定重复' })) {
    const t29supfReading = { value: null, source: 'missing', isDemo: false, state, q: 0, asOf: null }
    t29supfAssert(t29supfHelpers.t29supfReadingText(t29supfReading).includes('缺测（' + reason + '）'), '缺测文本显示状态原因 ' + reason)
  }
  t29supfAssert(t29supfHelpers.t29supfScalar({ readings: { flow: t29supfMeasured } }, 'flowM3h') === 0, '字段别名保留可信零值')
  t29supfAssert(t29supfHelpers.t29supfScalar({ readings: { flow: { ...t29supfMeasured, q: 2 } } }, 'flowM3h') === null, '字段别名不绕过 q 校验')
  t29supfAssert(t29supfHelpers.t29supfSum([3, null]) === null && t29supfHelpers.t29supfMax([3, null]) === null, '不完整输入不形成合计或最大值')
  t29supfAssert(t29supfHelpers.t29supfHasChartData({ series: [{ type: 'line', data: [[1, null], [2, undefined]] }] }) === false, '空历史不能被识别成有值图表')
  t29supfAssert(t29supfHelpers.t29supfChartOption({ series: [{ type: 'line', data: [[1, null]] }] }).series[0].connectNulls === false, '折线显式断开缺测点')

  const t29supfHelperSource = await t29supfRead('src/pages/supply/t29supf.js')
  const t29supfUi = await t29supfRead('src/pages/supply/t29supf-ui.jsx')
  const t29supfCommon = await t29supfRead('src/pages/supply/common.jsx')
  t29supfAssert(t29supfHelperSource.includes("measured: '实测'") && t29supfHelperSource.includes("seed: '演示/台账种子'") && t29supfHelperSource.includes("estimated: '推算'") && t29supfHelperSource.includes("missing: '缺测'"), '页面来源中文标签保持一致')
  t29supfAssert(t29supfUi.includes('meta?.note') && t29supfUi.includes('t29supfTime(meta)'), '页面级元信息展示 dataMeta.note 与采集时间')
  t29supfAssert(t29supfUi.includes('暂无带来源的历史') && t29supfHelperSource.includes('connectNulls: false') && t29supfCommon.includes('connectNulls: false'), '图表无历史显示空态且折线不跨缺测')

  const t29supfSupplyRoot = join(root, 'src', 'pages', 'supply')
  const t29supfFiles = await t29supfWalk(t29supfSupplyRoot)
  const t29supfSources = await Promise.all(t29supfFiles.map(path => readFile(path, 'utf8')))
  const t29supfSourceText = t29supfSources.join('\n')
  t29supfAssert(!/ext_seed|固定演示分区，非城市 DMA|RZ-[A-Z0-9-]+/.test(t29supfSourceText), '供水界面移除废弃的 ext_seed 和固定演示分区文案')
  for (const t29supfPageName of ['Overview.jsx', 'Source.jsx', 'Leak.jsx', 'Secondary.jsx', 'Quality.jsx', 'Dispatch.jsx', 'RuralSupply.jsx']) {
    const t29supfPage = await t29supfRead('src/pages/supply/' + t29supfPageName)
    t29supfAssert(t29supfPage.includes('T29supfMeta'), t29supfPageName + ' 显示页面级来源元信息')
  }
  const t29supfRural = await t29supfRead('src/pages/supply/RuralSupply.jsx')
  t29supfAssert(t29supfRural.includes('农村站绑定进出水表差') && t29supfRural.includes('暂无带来源的历史'), '农村供水采用绑定表差口径并显示空历史')
  const t29supfOverview = await t29supfRead('src/pages/supply/Overview.jsx')
  t29supfAssert(t29supfOverview.includes('t29supfQualityKnown(q)') && t29supfOverview.includes('q.qualityOk === false') && t29supfOverview.includes('SUP_C.muted') && t29supfOverview.includes('t29supfState(q.readings?.[missingMetric])'), '总览地图水质缺测不按正常着色，并显示状态原因')
  const t29supfSource = await t29supfRead('src/pages/supply/Source.jsx')
  const t29supfLeak = await t29supfRead('src/pages/supply/Leak.jsx')
  const t29supfSecondary = await t29supfRead('src/pages/supply/Secondary.jsx')
  const t29supfQuality = await t29supfRead('src/pages/supply/Quality.jsx')
  t29supfAssert(t29supfSource.includes('t29supfReadingText(p.readings?.flowM3h') && t29supfSource.includes('演示/台账种子'), '原水地图使用接口测点键并区分许可台账种子')
  t29supfAssert(t29supfLeak.includes('t29supfReadingText(p.readings?.flowM3h') && t29supfLeak.includes('缺测（未接入同日计量）'), '漏损地图显示测点缺测原因与同日计量缺测')
  t29supfAssert(t29supfSecondary.includes('t29supfReadingText(p.readings?.tankPct') && t29supfSecondary.includes('t29supfReadingText(p.readings?.cl'), '二供地图缺测显示状态原因')
  t29supfAssert(t29supfQuality.includes('t29supfReadingText(p.readings?.cl') && t29supfQuality.includes('t29supfState(p.readings?.[missingMetric])'), '水质地图缺测不显示数值并注明原因')

  const t29supfRuralScene = await t29supfRead('src/pages/supply/rural3d/RuralSupply3D.jsx')
  const t29supfRuralModel = await t29supfRead('src/pages/supply/rural3d/rural_station_model.js')
  const t29supfPlantWorld = await t29supfRead('src/pages/supply/twin3d/WaterPlantWorld.js')
  const t29supfPlantModel = await t29supfRead('src/pages/supply/twin3d/models/clear_water_tank.js')
  const t29supfPumpModel = await t29supfRead('src/pages/supply/twin3d/models/delivery_pump.js')
  const t29supfCoagModel = await t29supfRead('src/pages/supply/twin3d/models/coag_floc.js')
  const t29supfDmaWorld = await t29supfRead('src/pages/supply/dma3d/DmaPipeWorld.js')
  const t29supfDmaPanel = await t29supfRead('src/pages/supply/dma3d/DmaLeak3D.jsx')
  const t29supfSecondaryScene = await t29supfRead('src/pages/supply/sec3d/Secondary3D.jsx')
  const t29supfSecondaryModel = await t29supfRead('src/pages/supply/sec3d/sec_tank.js')
  t29supfAssert(t29supfRuralScene.includes('numericReading = t29supfValue') && t29supfRuralScene.includes('readingQuality'), '农村 3D 仪表读取质量校验后的值')
  t29supfAssert(t29supfRuralModel.includes('pivot.visible = pressureFresh') && t29supfRuralModel.includes("const stopped = () => state.status !== 'running'"), '农村压力缺测隐藏仪表并停止运行动画')
  t29supfAssert(t29supfPlantWorld.includes("status: 'missing'") && t29supfPlantWorld.includes("missing ? '缺测（' + missingReason + '）'"), '水厂场景以缺测状态启动并标明原因')
  t29supfAssert(t29supfPlantModel.includes("let status = opts.status || 'missing', pct = null") && t29supfPlantModel.includes('water.visible = pct != null'), '清水池缺测不显示默认液位')
  t29supfAssert(t29supfPumpModel.includes("let status = opts.status || 'missing'") && t29supfPumpModel.includes('running = opts.running == null') && t29supfPumpModel.includes("status === 'run' && running != null"), '送水泵组缺测不预置运行台数或播放运行动画')
  t29supfAssert(t29supfCoagModel.includes('浊度 缺测') && !t29supfCoagModel.includes('浊度  2.0 NTU'), '混凝浊度缺测不回填默认仪表示值')
  t29supfAssert(t29supfDmaWorld.includes("t29supfScalar(pipe, 'flowM3h')") && !t29supfDmaWorld.includes('Number(pipe.flowM3h)'), 'DMA 水力图不把空流量转换成零')
  t29supfAssert(t29supfDmaPanel.includes('t29supfReadingText(dma?.readings?.press') && t29supfDmaPanel.includes('缺测（未接入同日计量）'), 'DMA 三维面板给出带状态的最新值与日计量缺测原因')
  t29supfAssert(t29supfSecondaryScene.includes("readingText('tankPct'") && t29supfSecondaryScene.includes('演示/台账种子 · '), '二供三维液位与清洗台账标注来源并保留缺测原因')
  t29supfAssert(t29supfSecondaryModel.includes('water.visible = t29supfKnown') && t29supfSecondaryModel.includes('current.tankPct != null'), '二供液位缺测时隐藏水位')
  return 'T29-SUPF：来源契约、缺测数值隔离、空历史、来源元信息与 3D 状态门控通过'
}
