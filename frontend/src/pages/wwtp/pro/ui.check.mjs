// Run in the Docker frontend validation session after npm ci.
import assert from 'node:assert/strict'
import { mkdtemp, rm } from 'node:fs/promises'
import { resolve, join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { build } from 'esbuild'
import React from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import * as rrd from 'react-router-dom'

const MemoryRouter = rrd.MemoryRouter ?? rrd.default?.MemoryRouter
assert.equal(typeof MemoryRouter, 'function', 'MemoryRouter 加载失败')

const temporary = await mkdtemp(resolve('node_modules/.t27-wwtp-'))
try {
  const outfile = join(temporary, 'components.mjs')
  await build({
    stdin: { contents: [
      "export { default as ScadaPid, PlantNetworkLinks, pidRequestConfig } from './src/pages/wwtp/pro/ScadaPid.jsx'",
      "export { default as ProductionBalance } from './src/pages/wwtp/pro/ProductionBalance.jsx'",
      "export { default as SludgeBalance } from './src/pages/wwtp/pro/SludgeBalance.jsx'",
      "export { default as PhmAnalysis } from './src/pages/wwtp/pro/PhmAnalysis.jsx'",
      "export { http } from './src/api.js'",
    ].join('\n'), resolveDir: process.cwd(), loader: 'jsx' },
    bundle: true, platform: 'node', format: 'esm', external: ['react', 'react-dom', 'react-router-dom', 'axios'], loader: { '.css': 'empty' }, outfile, logLevel: 'error',
  })
  const components = await import(pathToFileURL(outfile))
  const render = (Component, props) => renderToStaticMarkup(React.createElement(Component, props))
  const emptyPid = render(components.ScadaPid, { pid: 1, units: [], stats: [] })
  for (const text of ['粗格栅', '沉砂池', '初沉池', 'AAO 生化池', '二沉池', '高效沉淀', '深床滤池', '消毒', '再生水 / 排口', '工况推算', 'ORP']) assert.ok(emptyPid.includes(text), text)
  const populatedPid = render(components.ScadaPid, { pid: 2, units: [{ id: 8, name: 'AAO 2号生化池' }], stats: [{ unitId: 8, total: 10, status: { running: 8 } }], latest: { do_avg: 2.1, mlss: 3500, orp: -120, inflow: 1000, cod_in: 300, cod_out: 30 } })
  assert.ok(populatedPid.includes('AAO 2号生化池'))
  assert.ok(populatedPid.includes('-120'))
  assert.ok(populatedPid.includes('8/10'))
  assert.ok(!populatedPid.includes('NaN'))
  const links = renderToStaticMarkup(React.createElement(MemoryRouter, {}, React.createElement(components.PlantNetworkLinks, { pid: 42 })))
  for (const path of ['/drainage/dispatch?plantId=42', '/drainage/outfall?plantId=42', '/hydro/levee?plantId=42']) assert.ok(links.includes(path))
  assert.ok(render(components.ProductionBalance, {}).includes('无法计算去除率'))
  assert.ok(render(components.SludgeBalance, { summary: {} }).includes('暂无污泥量记录'))
  assert.ok(render(components.SludgeBalance, { summary: { sludge: 100, power: 10000, pv_gen: 1000 } }).includes('电力自给率'))
  assert.ok(render(components.PhmAnalysis, { phm: { hasData: false } }).includes('标准阈值尚未核定'))
  assert.ok(render(components.PhmAnalysis, { telemetry: { series: { vibration: [['12-15 10:00', 2], ['12-15 11:00', 3]] } }, phm: { hasData: true, current: 3, slopePerDay: .1, tripThreshold: 7.1, projection: [['12-15', 3], ['12-16', 3.1]] } }).includes('ISO 10816'))

  // Exercise the actual authenticated client's response interceptor, including
  // the non-JSON 404 case, without a network request or persistent token.
  globalThis.localStorage = { getItem: () => null }
  const { http, pidRequestConfig } = components
  const reply = (status, data) => async config => ({ data, status, statusText: String(status), headers: {}, config })
  const absent = await http.get('/t27/domain/wwtp-pid', { ...pidRequestConfig(42), adapter: reply(404, '404 page not found') })
  assert.deepEqual(absent, { unavailable: true })
  const live = await http.get('/t27/domain/wwtp-pid', { ...pidRequestConfig(42), adapter: reply(200, JSON.stringify({ code: 0, data: { nodes: [{ key: 'bio' }] } })) })
  assert.equal(live.nodes[0].key, 'bio')
  assert.equal(pidRequestConfig(42).params.plantId, 42)
  assert.equal(pidRequestConfig(42).validateStatus(403), false)
  assert.equal(pidRequestConfig(42).validateStatus(500), false)
  await assert.rejects(http.get('/t27/domain/wwtp-pid', { ...pidRequestConfig(42), adapter: reply(200, JSON.stringify({ code: 1, msg: 'no permission' })) }), /no permission/)
  process.stdout.write('T27-7 UI checks passed: empty/live renders, plant links, HTTP 404 fallback and response envelopes\n')
} finally {
  await rm(temporary, { recursive: true, force: true })
}
