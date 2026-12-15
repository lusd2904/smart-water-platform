export default async ({ root, readFile, join }) => {
  const safety = await readFile(join(root, 'src/pages/biz/Safety.jsx'), 'utf8')
  const equip = await readFile(join(root, 'src/pages/biz/Equip.jsx'), 'utf8')
  const deepLinks = await readFile(join(root, 'src/pages/biz/t29b5DeepLinks.js'), 'utf8')
  const styles = await readFile(join(root, 'src/pages/biz/t29b5-deep-link.css'), 'utf8')
  const requireText = (source, text, reason) => {
    if (!source.includes(text)) throw new Error(reason)
  }

  requireText(safety, 'hazardId', 'Safety 必须读取 hazardId')
  requireText(safety, 't29b5FindLeveeHazard', 'Safety 必须按权限查找堤防险情')
  requireText(safety, 'T29B5_NOT_FOUND', 'Safety 缺少未找到提示')
  requireText(safety, 't29b5-hazard-target', 'Safety 缺少目标行高亮')
  requireText(safety, 'scrollIntoView', 'Safety 必须滚动到目标险情')
  requireText(safety, 'userChanged.current', 'Safety 必须尊重手动切换')

  requireText(equip, 'stationId', 'Equip 必须读取 stationId')
  requireText(equip, 't29b5FindPumpDevice', 'Equip 必须查找泵站设备')
  requireText(equip, 'T29B5_NOT_FOUND', 'Equip 缺少未找到提示')
  requireText(equip, 'userChanged.current', 'Equip 必须尊重手动切换')
  requireText(equip, 't29b5Page', 'Equip 必须定位跨页设备')

  requireText(deepLinks, 'item.stationId', '泵站定位必须匹配设备 stationId')
  requireText(deepLinks, '未找到该条目或无数据权限', '深链缺少统一的无权限 / 不存在提示')
  requireText(deepLinks, 'hazard.leveeId', '险情定位必须按权限内堤段查找')
  requireText(deepLinks, 'isActive', '分页查找必须支持取消已过时的定位')
  if (/\|\|\s*0|\?\?\s*0/.test(deepLinks)) throw new Error('深链辅助逻辑不能把空值兜底为 0')

  // 只使用内存中的接口响应，验证后端分页契约与数据权限空结果。
  const { t29b5FindLeveeHazard, t29b5FindPumpDevice } = await import('data:text/javascript;base64,' + Buffer.from(deepLinks).toString('base64'))
  const assert = (condition, message) => { if (!condition) throw new Error(message) }
  const hazard = { id: 501, leveeId: 7, status: 'closed' }
  const hazardRows = Array.from({ length: 112 }, (_, i) => ({ id: 1000 + i, leveeId: 7 }))
  hazardRows.push(hazard)
  const calls = []
  const leveeResult = await t29b5FindLeveeHazard('501', async (path, params) => {
    calls.push({ path, params })
    if (!params) return hazard
    return { list: hazardRows.slice((params.page - 1) * params.size, params.page * params.size), total: hazardRows.length }
  })
  assert(leveeResult?.index === 112 && leveeResult.hazard.id === 501, '已销号险情必须跨页定位且不被 open 状态过滤')
  assert(calls[1].params.leveeId === 7 && !calls[1].params.status, '险情必须限定目标堤段并包含全部状态')

  const devices = Array.from({ length: 124 }, (_, i) => ({ id: i + 1, stationId: i + 1, stationType: 'pump' }))
  devices.push({ id: 888, stationId: 321, stationType: 'pump' })
  const pumpResult = await t29b5FindPumpDevice('321', async (_path, params) => ({
    list: devices.slice((params.page - 1) * params.size, params.page * params.size), total: devices.length,
  }))
  assert(pumpResult?.index === 124 && pumpResult.device.id === 888, '泵站必须按 stationId 跨页匹配，不能把它当设备 id')
  assert(Math.floor(pumpResult.index / 20) + 1 === 7, '设备定位页码应使用台账的 20 条分页')
  assert(await t29b5FindPumpDevice('321', async () => ({ list: [], total: 0 })) === null, '无权限结果必须安全返回未找到')
  let requested = false
  const invalid = await t29b5FindPumpDevice('bad/id', async () => { requested = true })
  assert(invalid === null && !requested, '无效参数不应发起详情请求')
  assert(await t29b5FindLeveeHazard('501', async () => null) === null, '空详情不能抛出渲染异常')
  let active = true, requests = 0
  const cancelled = await t29b5FindPumpDevice('321', async () => {
    requests += 1
    active = false
    return { list: devices.slice(0, 100), total: devices.length }
  }, () => active)
  assert(cancelled === null && requests === 1, '手动切换后必须停止后续分页定位')

  requireText(styles, '.t29b5-hazard-target', '缺少本页前缀险情高亮样式')
  return 'T29-FE-B5：hazardId / stationId 深链定位契约通过'
}
