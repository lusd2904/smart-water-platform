export default async function checkT29FeDtwin({ root, readFile, join }) {
  const read = path => readFile(join(root, path), 'utf8')
  const [page, panels, css] = await Promise.all([
    'src/pages/drainage/Twin.jsx',
    'src/pages/drainage/twin-t29/DrainageDataPanels.jsx',
    'src/pages/drainage/twin-t29/drainage-data-panels.css',
  ].map(read))
  const requireText = (text, value, label) => {
    if (!text.includes(value)) throw new Error('T29-FE-DTWIN 契约缺失：' + label)
  }

  requireText(page, "dapi.netAnalysis()", '读取入渗分析接口')
  requireText(page, "dapi.floodWaterlog()", '读取易涝点水深接口')
  requireText(panels, 'observations', '消费 observations 列表')
  requireText(panels, 'ruleStates', '消费逐户 ruleStates')
  for (const key of ['quality_spike', 'cond_spike', 'flow_anomaly']) requireText(panels, key, key + ' 规则状态')
  for (const label of ['已监测', '未监测', '缺测', '实测', '估算', '种子', '演示']) requireText(panels, label, label + ' 数据口径文案')
  requireText(panels, 'asOf', '显示来源时间')
  requireText(panels, "source === 'measured'", '只有实测规则状态参与命中展示')
  requireText(panels, "point?.source === 'stale'", '标记过期 MQTT 回退的种子值')
  requireText(panels, "infiltration?.totalInfilM3d", '显示后端估算入渗流量')
  requireText(panels, "observation?.depthCm", '显示后端易涝点观测深度')
  requireText(css, '.t29-dtwin-', '样式仅使用本页前缀')

  const illegalPanel = page.slice(page.indexOf("hhTab === 'illegal'"), page.indexOf("hhTab === 'over'"))
  if (/\|\|\s*0|\?\?\s*0/.test(illegalPanel + panels)) {
    throw new Error('T29-FE-DTWIN 契约失败：监测数据缺值不能兜底为零')
  }

  return 'T29-FE-DTWIN：逐规则监测状态、来源时间、入渗估算与易涝点种子标记检查通过'
}
