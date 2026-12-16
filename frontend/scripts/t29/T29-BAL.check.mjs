import assert from 'node:assert/strict'
import { resolve } from 'node:path'
import { pathToFileURL } from 'node:url'
import { normalizeBalance } from '../../src/pages/cockpit/pro/models.js'
import { loadBalance } from '../../src/pages/cockpit/pro/loadBalance.js'

const fields = ['supply', 'legal', 'gap', 'collection', 'treatment', 'reuse', 'discharge', 'selfUse', 'residual']
const value = (value, unit = 'm³/d', source = 'estimated', basis = 'DMA/近24小时读数') => ({ value, unit, source, basis })
// Same JSON contract as backend/internal/handler/ext_t27_domain.go:t27WaterBalance.
const t27WaterBalance = {
  source: 'estimated',
  items: [
    { key: 'supply', name: '总供水量', ...value(480000) },
    { key: 'sales', name: '有效售水量', ...value(400000) },
    { key: 'nonRevenuePct', name: '产销差率', ...value(16.6667, '%') },
    { key: 'inflow', name: '污水进水量', ...value(360000) },
    { key: 'treated', name: '污水处理量', ...value(360000) },
    { key: 'reuse', name: '再生水回用量', ...value(10000) },
    { key: 'tailwater', name: '尾水排江量', ...value(350000) },
    { key: 'sewageSupplyRatioPct', name: '污供比', ...value(75, '%') },
  ],
  balance: { supply: value(480000), sales: value(400000), inflow: value(360000), treated: value(360000), reuse: value(10000), tailwater: value(350000), residual: value(0) },
  period: { from: '2026-12-15T08:00:00+08:00', to: '2026-12-16T08:00:00+08:00' },
  note: '指标读数未携带实测来源时标为 demo；设计能力及 DMA 参数推算标 estimated；容量不是实供水量。',
}

export default async function check() {
  let count = 0
  const finite = balance => {
    for (const field of fields) assert.ok(balance[field] === null || Number.isFinite(balance[field]), field + ' must be finite or null')
    count++
    return balance
  }
  const nested = finite(normalizeBalance(t27WaterBalance))
  assert.deepEqual(fields.map(field => nested[field]), [48, 40, 8, 36, 36, 1, 35, 0, 0])
  assert.equal(nested.unit, '万m³/d')
  assert.ok(Object.values(nested.units).every(unit => unit === '万m³/d'))
  assert.equal(nested.period, '近24小时口径')
  assert.deepEqual(nested.periodRange, t27WaterBalance.period)
  assert.equal(nested.source, 'estimated')
  assert.equal(nested.sources.supply, 'estimated')
  assert.equal(nested.basis.supply, t27WaterBalance.balance.supply.basis)
  assert.equal(nested.note, t27WaterBalance.note)

  const flat = finite(normalizeBalance({ unit: '万m³/d', periodLabel: '昨日', source: 'real', supplyVolume: 48, authorizedUse: 40, collectedVolume: 36, treatedVolume: 36, reuseVolume: 1, effluentVolume: 35, selfUse: 0 }))
  assert.deepEqual(fields.map(field => flat[field]), fields.map(field => nested[field]))
  assert.equal(flat.unit, '万m³/d')
  assert.equal(flat.period, '昨日')
  assert.equal(flat.source, 'real')
  // Legacy explicit top-level m³/d units and scalars retain their original scale.
  const legacy = finite(normalizeBalance({ unit: 'm³/d', summary: { totalSupply: 100, legalUse: 80, productionSalesGap: 7 } }))
  assert.equal(legacy.supply, 100)
  assert.equal(legacy.gap, 7)
  assert.equal(legacy.unit, 'm³/d')

  const missing = structuredClone(t27WaterBalance)
  for (const metric of Object.values(missing.balance)) metric.value = null
  for (const metric of missing.items) metric.value = null
  const empty = finite(normalizeBalance(missing))
  assert.ok(fields.every(field => empty[field] === null))
  assert.equal(empty.unit, '万m³/d')
  assert.ok(Object.values(empty.units).every(unit => unit === '万m³/d'))
  assert.equal(empty.source, 'estimated')
  const authoritativeNull = finite(normalizeBalance({ balance: { supply: value(null), supplyVolume: 480000, sales: value(400000), gap: value(null) }, items: t27WaterBalance.items }))
  assert.equal(authoritativeNull.supply, null)
  assert.equal(authoritativeNull.gap, null)

  const itemsOnly = finite(normalizeBalance({ items: t27WaterBalance.items, source: 'demo' }))
  assert.deepEqual([itemsOnly.supply, itemsOnly.legal, itemsOnly.gap, itemsOnly.reuse], [48, 40, 8, 1])
  assert.equal(itemsOnly.source, 'demo')
  // Unit metadata may be on items even when the balance itself contains scalars.
  const itemUnits = finite(normalizeBalance({ balance: { supply: 480000, sales: 400000 }, items: t27WaterBalance.items }))
  assert.equal(itemUnits.supply, 48)
  assert.equal(itemUnits.gap, 8)
  const alreadyScaled = finite(normalizeBalance({ balance: { supply: value(48, '万m³/d'), sales: value(40, '万m³/d') } }))
  assert.equal(alreadyScaled.supply, 48)
  assert.equal(alreadyScaled.gap, 8)
  const mixedDaily = finite(normalizeBalance({ balance: { supply: value(480000), sales: value(40, '万m³/d') } }))
  assert.equal(mixedDaily.gap, 8)
  const reverseScale = finite(normalizeBalance({ unit: 'm³/d', balance: { supply: value(48, '万m³/d'), sales: value(400000) } }))
  assert.equal(reverseScale.supply, 480000)
  assert.equal(reverseScale.gap, 80000)
  const differentDimensions = finite(normalizeBalance({ balance: { supply: value(480000), sales: value(40, '万m³') } }))
  assert.equal(differentDimensions.gap, null)
  assert.equal(differentDimensions.units.legal, '万m³')
  assert.equal(differentDimensions.unit, '分项单位')
  assert.equal(finite(normalizeBalance({ supply: 4, sales: 7 })).gap, 0)
  assert.equal(finite(normalizeBalance({ supply: 4 })).gap, null)
  assert.equal(finite(normalizeBalance({ supply: 4 })).unit, '接口单位待确认')
  const zero = finite(normalizeBalance({ balance: { supply: value(0), sales: value(0), reuse: value(0) } }))
  assert.equal(zero.supply, 0)
  assert.equal(zero.gap, 0)
  assert.equal(zero.reuse, 0)
  for (const invalid of [null, undefined, '', ' ', 'bad', false, true, [], {}, Infinity, NaN]) {
    assert.equal(finite(normalizeBalance({ balance: { supply: value(invalid) } })).supply, null)
  }
  const range = finite(normalizeBalance({ period: { from: '2026-12-14T08:00:00Z', to: '2026-12-16T08:00:00Z' } }))
  assert.ok(range.period.includes('2026-12-14') && range.period.includes('2026-12-16'))
  assert.equal(finite(normalizeBalance({ period: { from: 'bad', to: 'bad' } })).period, '接口统计期')
  assert.equal(finite(normalizeBalance({ period: '昨日' })).period, '昨日')
  assert.equal(finite(normalizeBalance(null)).supply, null)

  const calls = []
  const signal = new AbortController().signal
  const result = await loadBalance(async (path, config) => {
    calls.push(path)
    assert.equal(config.params.regionId, 12)
    assert.equal(config.signal, signal)
    config.validateStatus(200)
    return t27WaterBalance
  }, 12, signal)
  assert.equal(result.state, 'ready')
  assert.equal(result.balance.supply, 48)
  assert.deepEqual(calls, ['/t27/domain/water-balance'])
  for (const status of [403, 500]) {
    let reads = 0
    await assert.rejects(loadBalance(async (_, config) => { reads++; config.validateStatus(status); throw new Error('unavailable') }, 12))
    assert.equal(reads, 1)
  }
  let reads = 0
  assert.equal((await loadBalance(async (_, config) => {
    if (++reads === 1) { config.validateStatus(404); throw new Error('not found') }
    return { byUnit: [] }
  }, 12)).state, 'fallback')
  assert.equal(reads, 2)
  const aborted = new AbortController()
  aborted.abort()
  await assert.rejects(loadBalance(async (_, config) => { config.validateStatus(404); throw new Error('aborted') }, 12, aborted.signal))
  return 'T29-BAL：' + count + ' 组真实导入断言通过；嵌套样例 supply=' + nested.supply + ', legal=' + nested.legal + ', gap=' + nested.gap + ', treatment=' + nested.treatment + ', reuse=' + nested.reuse + ', discharge=' + nested.discharge + ' ' + nested.unit + '；' + nested.period + '；source=' + nested.source + '；缺测全部 null，无 NaN'
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  process.stdout.write(await check() + '\n')
}
