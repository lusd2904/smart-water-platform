import test from 'node:test'
import assert from 'node:assert/strict'
import { clearChainFocusSearch, parseChainFocus, safeChainReturnPath } from './useChainFocus.js'

test('parses supported chain ids and sector as trimmed values', () => {
  const focus = parseChainFocus('?householdId=12&manholeId=8&pipeId=3&segmentId=4&zoneId=5&plantId=6&stationId=7&reservoirId=9&entityId=10&entityType=管段&sector=drainage')
  assert.equal(focus.householdId, '12')
  assert.equal(focus.manholeId, '8')
  assert.equal(focus.pipeId, '3')
  assert.equal(focus.segmentId, '4')
  assert.equal(focus.zoneId, '5')
  assert.equal(focus.plantId, '6')
  assert.equal(focus.stationId, '7')
  assert.equal(focus.reservoirId, '9')
  assert.equal(focus.entityId, '10')
  assert.equal(focus.entityType, '管段')
  assert.equal(focus.sector, 'drainage')
})

test('rejects malformed ids and validates coordinate ranges', () => {
  const focus = parseChainFocus('?householdId=0&pipeId=3x&lng=181&lat=91')
  assert.equal(focus.householdId, '')
  assert.equal(focus.pipeId, '')
  assert.equal(focus.lng, null)
  assert.equal(focus.lat, null)
  assert.equal(focus.hasCoordinates, false)
  assert.equal(parseChainFocus('?lng=-122.4&lat=47.6').hasCoordinates, true)
})

test('allows only safe same-site return paths', () => {
  assert.equal(safeChainReturnPath('/biz/archive?tab=households'), '/biz/archive?tab=households')
  for (const value of ['https://evil.example', '//evil.example', '/\\evil.example', '/%2f%2fevil.example', ' /drainage/network']) assert.equal(safeChainReturnPath(value), '')
  assert.equal(parseChainFocus('?from=https%3A%2F%2Fevil.example').from, '')
})

test('clears chain focus while preserving unrelated query parameters', () => {
  assert.equal(clearChainFocusSearch('?tab=archive&householdId=12&from=%2Fbiz%2Farchive&kw=North'), '?tab=archive&kw=North')
  assert.equal(clearChainFocusSearch('?segmentId=3'), '')
})
