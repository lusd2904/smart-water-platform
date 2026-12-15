import assert from 'node:assert/strict'
import test from 'node:test'
import { PLAYBOOKS, defaultRecord, handoverText, normalizeRecord } from './dutyState.js'

const fields = { shift: '临时交接', from: '甲', to: '乙', actions: '', followUp: '' }
const brief = (play, record) => handoverText({ play, record, fields, organization: '测试组织', generatedAt: '2026-12-15 08:00' })

test('损坏或无效的本机记录不会恢复成已核实正常', () => {
  assert.deepEqual(normalizeRecord(null), defaultRecord())
  const record = normalizeRecord({ location: 123, evidence: {}, answers: { 0: 'verified', 1: 'bad', 2: 'unknown', 3: 'risk', 8: 'verified' } })
  assert.equal(record.location, '')
  assert.equal(record.evidence, '')
  assert.deepEqual(record.answers, { 0: 'verified', 2: 'unknown', 3: 'risk' })
})

for (const play of PLAYBOOKS) {
  test(play.name + '：未排查、异常和缺测均保留为接班待办', () => {
    const record = defaultRecord()
    record.answers = { 0: 'verified', 1: 'risk', 2: 'unknown' }
    const text = brief(play, record)
    const pending = text.split('\n').find(x => x.startsWith('接班待办：'))
    assert.ok(!pending.includes(play.steps[0][0]))
    assert.ok(pending.includes(play.steps[1][3]))
    assert.ok(pending.includes(play.steps[2][4]))
    assert.ok(pending.includes(play.steps[3][0] + '（未排查）'))
    assert.ok(text.includes('3/4 项有记录（不代表事件已解除）'))
    assert.ok(text.includes(play.boundary))
  })
  test(play.name + '：全部核实仍不自动解除事件或签收', () => {
    const text = brief(play, { ...defaultRecord(), answers: { 0: 'verified', 1: 'verified', 2: 'verified', 3: 'verified' } })
    assert.ok(text.includes('仍需核对未结告警和工单'))
    assert.ok(text.includes('本机草稿不构成交接签收'))
    assert.ok(text.includes('现场观测时间：未填写'))
    assert.ok(text.includes('接班人：乙'))
  })
}

test('每次新建返回独立记录，不继承此前措施', () => {
  const old = defaultRecord()
  old.answers[0] = 'risk'; old.actions = '旧事件措施'
  const fresh = defaultRecord()
  assert.deepEqual(fresh.answers, {})
  assert.equal(fresh.actions, '')
  assert.equal(fresh.followUp, '')
})
