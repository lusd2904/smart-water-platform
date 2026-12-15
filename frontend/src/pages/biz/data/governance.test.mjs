import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { once } from 'node:events'
import test from 'node:test'
import { normalizeAudit, searchSemantics, fetchQualityAudit } from './governance.js'
import { http } from '../../../api.js'

test('semantic search matches standards, synonyms, units and combined terms', () => {
  assert.equal(searchSemantics('GB5749').length, 2)
  assert.equal(searchSemantics('gb 18918 COD')[0].code, 'cod_out')
  assert.equal(searchSemantics('NH₃-N')[0].code, 'nh3_out')
  assert.equal(searchSemantics('余氯')[0].code, 'factory_chlorine')
  assert.equal(searchSemantics('漏损', 'CJJ 92').length, 2)
  assert.equal(searchSemantics('NTU')[0].code, 'factory_turbidity')
  assert.equal(searchSemantics('missing').length, 0)
})

test('audit preserves missing and zero values and only calculates with a denominator', () => {
  assert.ok(normalizeAudit(null).metrics.every(item => item.value === null))
  assert.ok(normalizeAudit({ auditUnavailable: true }).shares.every(item => item.value === null))
  const audit = normalizeAudit({ source: 'demo', network: { connected: 7, total: 10 }, rates: { onlineRate: 0, arrivalRate: 120, validRate: 80 }, provenance: { total: 10, measured: 6, demo: 3 } })
  assert.equal(audit.metrics[0].value, 70)
  assert.equal(audit.metrics[0].source, '推算')
  assert.equal(audit.metrics[1].value, 0)
  assert.equal(audit.metrics[1].source, '演示')
  assert.equal(audit.metrics[2].value, 120)
  assert.equal(audit.shares[0].value, 60)
  assert.equal(audit.shares[3].value, 10)
  assert.equal(normalizeAudit({ rates: { validRate: 100, received: 0 } }).metrics[3].value, null)
  assert.equal(normalizeAudit({ rates: { validRate: 'NaN' } }).metrics[3].value, null)
  assert.equal(normalizeAudit({ metrics: { onlineRate: { value: 90, source: 'measured' } } }).metrics[1].source, '实测')
  assert.ok(normalizeAudit({ provenance: { measuredRate: 80, demoRate: 40 } }).shares.every(item => item.value === null))
  assert.ok(normalizeAudit({ provenance: { total: 5, measured: 8 } }).shares.every(item => item.value === null))
})

test('shared http keeps successful payloads, degrades only 404 and rejects other errors', async () => {
  let responseStatus = 200
  let responseBody = { code: 0, data: { rates: { validRate: 93 } } }
  const server = createServer((req, res) => {
    assert.equal(req.url, '/api/t27/data/quality-audit')
    res.writeHead(responseStatus, { 'Content-Type': 'application/json' })
    res.end(JSON.stringify(responseBody))
  })
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  const originalBase = http.defaults.baseURL
  const storageDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: { getItem: () => null } })
  http.defaults.baseURL = 'http://127.0.0.1:' + server.address().port + '/api'
  try {
    assert.equal((await fetchQualityAudit(http)).rates.validRate, 93)
    responseStatus = 404
    responseBody = 'page not found'
    assert.deepEqual(await fetchQualityAudit(http), { auditUnavailable: true })
    for (const status of [403, 500]) {
      responseStatus = status
      responseBody = { msg: 'request rejected' }
      await assert.rejects(fetchQualityAudit(http), /request rejected/)
    }
    const controller = new AbortController()
    controller.abort()
    await assert.rejects(fetchQualityAudit(http, controller.signal))
  } finally {
    http.defaults.baseURL = originalBase
    if (storageDescriptor) Object.defineProperty(globalThis, 'localStorage', storageDescriptor)
    else delete globalThis.localStorage
    await new Promise(resolve => server.close(resolve))
  }
})
