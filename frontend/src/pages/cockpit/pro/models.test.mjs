import test from 'node:test'
import assert from 'node:assert/strict'
import { number, costBreakdown, balanceFallback, normalizeBalance, scoreBenchmark } from './models.js'
import { loadBalance } from './loadBalance.js'

test('missing values remain missing while measured zero is retained', () => {
  for (const value of [null, undefined, '', true, false, Infinity, 'bad']) assert.equal(number(value), null)
  assert.equal(number(0), 0)
  assert.equal(number('0.12'), .12)
})

test('waterfall converts all amounts to yuan per m3 and closes exactly', () => {
  const m = costBreakdown({ inflow: 1000, drug: 80, power: 200, labor: 100, sludge: 60, repair: 40 }, .12)
  assert.equal(m.parts.length, 6)
  assert.ok(Math.abs(m.ton - .6) < 1e-12)
  assert.ok(Math.abs(m.amount - 600) < 1e-9)
  for (let i = 1; i < m.parts.length; i++) assert.ok(Math.abs(m.parts[i].base - m.parts[i - 1].base - m.parts[i - 1].value) < 1e-12)
  assert.equal(costBreakdown({ inflow: 0 }), null)
  assert.equal(costBreakdown({ inflow: 1000 }), null)
  assert.equal(costBreakdown({ inflow: 1000 }, -.1), null)
})

test('404 fallback matches the selected region and keeps daily units', () => {
  const region = { name: 'A区', inflowYesterday: 7, inflowMonth: 210 }
  const source = { kpi: { supplyY: 200, salesY: 190 }, byUnit: [{ name: 'A区', supply: 10, sales: 8 }, { name: 'B区', supply: 190, sales: 182 }] }
  const b = balanceFallback(region, [], source)
  assert.equal(b.supply, 10)
  assert.equal(b.legal, 8)
  assert.equal(b.gap, 2)
  assert.equal(b.treatment, 7)
  assert.equal(b.reuse, null)
  assert.equal(b.discharge, null)
  assert.equal(b.unit, '万m³/d')
  assert.equal(balanceFallback({ name: '未知区域' }, [], source).supply, null)
})

test('domain aliases retain declared units, actual zeros and missing branches', () => {
  const b = normalizeBalance({ unit: 'm³/d', summary: { supplyVolume: 100, authorizedUse: 90, productionSalesGap: 10, treatedVolume: 80, reuseVolume: 0 } })
  assert.equal(b.supply, b.legal + b.gap)
  assert.equal(b.reuse, 0)
  assert.equal(b.discharge, null)
  assert.equal(b.unit, 'm³/d')
})

test('lower cost and carbon improve scores; absent data never becomes a perfect score', () => {
  const rows = scoreBenchmark([
    { nrw: 10, costTon: 1, dailyCompRate: 98, carbonIntensity: .1, greenShare: 20 },
    { nrw: 20, costTon: 2, dailyCompRate: 96, carbonIntensity: .2, greenShare: 10 },
    {},
  ])
  for (let i = 0; i < 4; i++) assert.ok(rows[0].scores[i] > rows[1].scores[i])
  assert.deepEqual(rows[2].scores, [null, null, null, null])
})

test('404 survives wrapped http errors and alone activates supply fallback', async () => {
  const calls = []
  const result = await loadBalance(async (path, config) => {
    calls.push(path)
    if (calls.length === 1) { config.validateStatus(404); throw new Error('not found') }
    return { byUnit: [] }
  }, 12)
  assert.equal(result.state, 'fallback')
  assert.deepEqual(calls, ['/t27/domain/water-balance', '/supply/overview'])
  for (const status of [403, 500]) {
    let n = 0
    await assert.rejects(loadBalance(async (_, config) => { n++; config.validateStatus(status); throw new Error('failed') }, 12))
    assert.equal(n, 1)
  }
})

test('domain response and aborted reads never request aggregate fallback', async () => {
  const result = await loadBalance(async (_, config) => { assert.equal(config.params.regionId, 12); config.validateStatus(200); return { unit: 'm³/d', supplyVolume: 4 } }, 12)
  assert.equal(result.state, 'ready')
  assert.equal(result.balance.supply, 4)
  const controller = new AbortController()
  controller.abort()
  let n = 0
  await assert.rejects(loadBalance(async (_, config) => { n++; config.validateStatus(404); throw new Error('aborted') }, 12, controller.signal))
  assert.equal(n, 1)
})
