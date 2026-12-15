import { http } from '../../../api'

// 完整分页后再判断缺失关系，避免把未加载页的映射误判成无绑定。
export async function loadAll(path, size = 100) {
  const rows = []
  for (let page = 1; page <= 200; page++) {
    const data = await http.get(path, { params: { page, size } })
    if (!Array.isArray(data.list) || !Number.isFinite(Number(data.total))) throw new Error('诊断数据格式不完整，请刷新重试')
    rows.push(...data.list)
    if (rows.length >= Number(data.total)) return rows
    if (!data.list.length) throw new Error('诊断数据分页不完整，请刷新重试')
  }
  throw new Error('诊断数据超出加载范围，请缩小组织视角')
}

export function checkPlant(binding, points, devices) {
  if (!binding.plantId || !Number(binding.targetId)) return { label: '目标或归属待核验', color: 'orange' }
  if (binding.target === 'metric') return Number(binding.targetId) === Number(binding.plantId)
    ? { label: '同厂站已核验', color: 'green' } : { label: '跨厂站 · 请核查', color: 'red' }
  if (!['monitor', 'device'].includes(binding.target)) return { label: '目标类型待核验', color: 'orange' }
  const targets = binding.target === 'monitor' ? points : devices
  const target = targets.find(x => Number(x.id) === Number(binding.targetId))
  if (!target || !binding.plantId) return { label: '目标或归属待核验', color: 'orange' }
  if (Number(target.plantId) !== Number(binding.plantId)) return { label: '跨厂站 · 请核查', color: 'red' }
  // 设备读数的 targetCode 是属性码，只有监测点编码与目标实体编码相同。
  if (binding.target === 'monitor' && target.code !== binding.targetCode) return { label: '目标编码不一致', color: 'red' }
  return { label: '同厂站已核验', color: 'green' }
}

export function unboundAlarmPoints(points, bindings) {
  const keys = new Set(bindings.filter(b => b.target === 'monitor' && Number(b.plantId) > 0).map(b => JSON.stringify([Number(b.plantId), Number(b.targetId), b.targetCode])))
  return points.filter(point => Number(point.limit) > 0 && !keys.has(JSON.stringify([Number(point.plantId), Number(point.id), point.code])))
}
