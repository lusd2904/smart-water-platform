export const T29B5_NOT_FOUND = '未找到该条目或无数据权限'

const t29b5ValidId = value => /^[1-9]\d*$/.test(String(value ?? ''))
const t29b5Rows = result => Array.isArray(result?.list) ? result.list : []

async function t29b5FindPaged(get, path, params, matches, isActive) {
  const size = 100
  let page = 1
  let offset = 0

  while (isActive()) {
    const result = await get(path, { ...params, page, size })
    if (!isActive()) return null
    const rows = t29b5Rows(result)
    const index = rows.findIndex(matches)
    if (index >= 0) return { item: rows[index], index: offset + index }
    if (rows.length === 0) return null

    offset += rows.length
    const total = Number(result?.total)
    if ((Number.isFinite(total) && offset >= total) || rows.length < size) return null
    page += 1
  }
  return null
}

export async function t29b5FindLeveeHazard(hazardId, get, isActive = () => true) {
  if (!t29b5ValidId(hazardId) || !isActive()) return null
  const hazard = await get('/safety/levee/hazards/' + encodeURIComponent(hazardId))
  if (!isActive() || String(hazard?.id) !== String(hazardId) || !t29b5ValidId(hazard?.leveeId)) return null

  const found = await t29b5FindPaged(get, '/safety/levee/hazards', { leveeId: hazard.leveeId },
    item => String(item.id) === String(hazardId), isActive)
  return found ? { hazard: found.item, index: found.index } : null
}

export async function t29b5FindPumpDevice(stationId, get, isActive = () => true) {
  if (!t29b5ValidId(stationId) || !isActive()) return null
  const found = await t29b5FindPaged(get, '/equip/assets/devices', {
    facilityType: 'drainage', stationType: 'pump',
  }, item => item.stationType === 'pump' && String(item.stationId) === String(stationId), isActive)
  return found ? { device: found.item, index: found.index } : null
}
