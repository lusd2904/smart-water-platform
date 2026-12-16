// T29-FE-RUR: rural dashboard source, missing-value, and compliance-count contract.
export default async function ({ root, readFile, join }) {
  const read = path => readFile(join(root, path), 'utf8')
  const [page, video] = await Promise.all([
    read('src/pages/rural/Rural.jsx'),
    read('src/pages/rural/RuralVideoPopup.jsx'),
  ])
  const requireText = (text, snippet, label) => {
    if (!text.includes(snippet)) throw new Error('T29-FE-RUR：' + label)
  }
  const combined = page + '\n' + video
  if (/\|\|\s*0\b|\?\?\s*0\b|Number\s*\([^)]*\)\s*\|\|\s*0\b/.test(combined)) {
    throw new Error('T29-FE-RUR：缺测值不得兜底为 0')
  }
  if (/Math\.random|setInterval\s*\(|TextureLoader/.test(combined)) {
    throw new Error('T29-FE-RUR：禁止随机值、轮询与纹理加载器')
  }

  for (const field of ['compliantCount', 'testedCount', 'untestedCount', 'runRateMeta', 'iotLatest', 'asOf', 'isDemo']) {
    requireText(page, field, '页面未读取接口字段 ' + field)
  }
  for (const field of ['testedStations', 'untestedCount']) {
    requireText(page, field, '运维单位分母字段未读取：' + field)
  }
  for (const label of ["lab: '化验'", "seed: '演示'", "unknown: '来源不明'", "x.source === 'lab'", 'sampleSourceText(x.source)', 'metaTime(x.asOf ?? x.sampledAt)']) {
    requireText(page, label, '化验样本未区分人工化验、演示与未知来源：' + label)
  }
  for (const label of ['{numerator}/{denominator} 站', '未测 {untested} 站']) {
    requireText(page, label, '达标分子/分母或未测站展示缺失')
  }
  requireText(page, 'row.compliant == null', '运维单位达标分子未读取 compliant')
  for (const snippet of [
    'asOf ${timestamp}',
    "const missing = !meta || meta?.source == null || meta?.source === 'missing'",
    "const measuredFreshPoint = point => point?.measured === true",
    "const measuredCompliance = row => row?.compSource === 'measured'",
    "return measuredFreshPoint(energy) && energy.value === 0",
    "return measuredFreshPoint(heartbeat) && heartbeat.value < 1",
    "return x.compStatus === 'fail' && measuredCompliance(x)",
    "if (!p.heartbeatMeasured) return '#8b9db2'",
    "if (!p.energyMeasured || !Number.isFinite(p.dailyKwh)) return '#8b9db2'",
  ]) requireText(page, snippet, '缺测过滤、来源时间或测量值着色契约缺失：' + snippet)

  requireText(video, 'meta?.isDemo === true', '视频弹窗未标注演示来源')
  requireText(video, "'asOf ' + timestamp", '视频弹窗未展示 asOf')
  requireText(video, "e?.source === 'measured' && e?.isDemo !== true && e?.quality === 'good'", '视频识别告警未过滤演示或无效实测值')
  requireText(video, "eventMeasured(ev) ? (ev.status === 'pending' ? 'red' : 'green')", '视频事件未区分实测告警与演示记录')
  return 'T29-FE-RUR：达标分子/分母、未测站、运行率来源、站点元数据与缺测过滤检查通过'
}
