import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, Tabs, Stat, FilterBar, PlantSelect, Table, Modal, Field, Input, Select, Btn, toast } from './kit'

const tabs = [
  { k: 'tickets', n: '热线工单' },
  { k: 'dispatches', n: '派单督办' },
  { k: 'callbacks', n: '回访复核' },
  { k: 'sla-evals', n: '月度考核' },
]
const ticketStatus = { 待派单: '待派单', 处理中: '处理中', 已办结: '已办结', 已归档: '已归档' }
const dispatchStatus = { 处理中: '处理中', 已办结: '已办结' }
const callbackStatus = { 待复核: '待复核', 已归档: '已归档', 已打回: '已打回' }
const evalStatus = { 待复核: '待复核', 已定稿: '已定稿' }
const show = v => (v == null || v === '' ? '—' : String(v))

export default function HotlineSlaOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('tickets')
  const [plantId, setPlantId] = useState('')
  const [modal, setModal] = useState('')
  const [form, setForm] = useState({})
  const [run, busy] = useAct()
  const st = useLoad(() => biz.get('/t74-hotline-ops/' + tab, plantId ? { plantId } : {}), [tab, plantId])
  const rows = st.data?.list || []
  const reload = () => st.reload()

  const open = kind => {
    const p = String(plantId || plants[0]?.id || '')
    setForm({
      plantId: p,
      channel: '12345',
      issueType: '爆管漏水',
      satisfaction: '满意',
      periodMonth: new Date().toISOString().slice(0, 7),
      ticketId: '',
      teamName: '',
      dispatchNo: '',
      ticketNo: '',
      callerDesc: '',
      callbackNo: '',
      comment: '',
    })
    setModal(kind)
  }

  const save = async () => {
    const b = { ...form }
    if (b.plantId === '' || b.plantId == null) {
      toast.err('请选择归属厂站')
      return
    }
    b.plantId = Number(b.plantId)
    if (modal === 'dispatch' || modal === 'callback') {
      if (b.ticketId === '' || b.ticketId == null) {
        toast.err('请填写工单ID')
        return
      }
      b.ticketId = Number(b.ticketId)
    } else {
      delete b.ticketId
    }
    if (b.slaHours === '' || b.slaHours == null) delete b.slaHours
    else b.slaHours = Number(b.slaHours)

    let path = ''
    if (modal === 'ticket') path = '/t74-hotline-ops/tickets'
    if (modal === 'dispatch') path = '/t74-hotline-ops/dispatches'
    if (modal === 'callback') path = '/t74-hotline-ops/callbacks'
    if (modal === 'eval') path = '/t74-hotline-ops/sla-evals'
    const ok = await run(() => biz.post(path, b), '记录已保存')
    if (ok) {
      setModal('')
      reload()
    }
  }

  const finish = async row => {
    const ok = await run(() => biz.put('/t74-hotline-ops/dispatches/' + row.id + '/finish', { resultNote: '处理完成' }), '派单已结单')
    if (ok) reload()
  }

  const review = async row => {
    const path = '/t74-hotline-ops/' + (tab === 'callbacks' ? 'callbacks' : 'sla-evals') + '/' + row.id + '/' + (tab === 'callbacks' ? 'review' : 'finalize')
    const ok = await run(() => biz.put(path, {}), '复核已完成')
    if (ok) reload()
  }

  const columns =
    tab === 'tickets'
      ? [
          { k: 'ticketNo', t: '工单号' },
          { k: 'channel', t: '渠道' },
          { k: 'issueType', t: '问题类型' },
          { k: 'slaHours', t: 'SLA（小时）', num: true },
          { k: 'dueAt', t: '到期时间', r: r => show(r.dueAt).slice(0, 16) },
          { k: 'status', t: '状态', r: r => ticketStatus[r.status] || '其他状态' },
        ]
      : tab === 'dispatches'
        ? [
            { k: 'dispatchNo', t: '派单号' },
            { k: 'ticketId', t: '工单ID', num: true },
            { k: 'teamName', t: '处置组' },
            { k: 'escalated', t: '升级', r: r => (r.escalated ? '是' : '否') },
            { k: 'status', t: '状态', r: r => dispatchStatus[r.status] || '其他状态' },
            { k: 'op', t: '办理', r: r => (r.status === '处理中' ? <Btn sm onClick={() => finish(r)}>结单</Btn> : '—') },
          ]
        : tab === 'callbacks'
          ? [
              { k: 'callbackNo', t: '回访号' },
              { k: 'ticketId', t: '工单ID', num: true },
              { k: 'satisfaction', t: '满意度' },
              { k: 'status', t: '状态', r: r => callbackStatus[r.status] || '其他状态' },
              { k: 'op', t: '办理', r: r => (r.status === '待复核' ? <Btn sm onClick={() => review(r)}>复核归档</Btn> : '—') },
            ]
          : [
              { k: 'periodMonth', t: '月份' },
              { k: 'totalCount', t: '工单数', num: true },
              { k: 'onTimeRatePct', t: '按时率（%）', num: true },
              { k: 'satisfiedRatePct', t: '满意率（%）', num: true },
              { k: 'reworkRatePct', t: '返工率（%）', num: true },
              { k: 'status', t: '状态', r: r => evalStatus[r.status] || '其他状态' },
              { k: 'op', t: '办理', r: r => (r.status === '待复核' ? <Btn sm onClick={() => review(r)}>定稿</Btn> : '—') },
            ]

  const title = tabs.find(x => x.k === tab)?.n || '热线运营'

  return (
    <div>
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">96xxx/12345 热线 SLA 运营</h2>
          <div className="biz-page-s">受理时限、派单升级、满意度返工与客服考核闭环</div>
        </div>
      </div>
      <FilterBar>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
        <Btn kind="pri" onClick={() => open(tab === 'tickets' ? 'ticket' : tab === 'dispatches' ? 'dispatch' : tab === 'callbacks' ? 'callback' : 'eval')}>
          新增{title}
        </Btn>
      </FilterBar>
      <Tabs items={tabs} value={tab} onChange={setTab} />
      <div className="biz-grid2" style={{ margin: '12px 0' }}>
        <Stat k="当前记录" v={rows.length} />
        <Stat k="待处理" v={rows.filter(r => r.status === '待派单' || r.status === '处理中' || r.status === '待复核').length} tone="orange" />
      </div>
      {st.error && <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>加载失败：{st.error}</div>}
      {!st.error && <Table columns={columns} rows={rows} loading={st.loading} empty="暂无记录" />}
      {modal && (
        <Modal
          title={'新增' + title}
          onClose={() => setModal('')}
          footer={
            <>
              <Btn onClick={() => setModal('')}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={save}>
                保存
              </Btn>
            </>
          }
        >
          <Field label="归属厂站" req>
            <PlantSelect all={false} plants={plants} value={form.plantId} onChange={v => setForm({ ...form, plantId: String(v) })} />
          </Field>
          {modal === 'ticket' && (
            <>
              <Field label="工单号" req>
                <Input value={form.ticketNo} onChange={v => setForm({ ...form, ticketNo: v })} />
              </Field>
              <Field label="渠道" req>
                <Select value={form.channel} onChange={v => setForm({ ...form, channel: v })} options={[{ v: '96xxx', n: '96xxx' }, { v: '12345', n: '12345' }]} />
              </Field>
              <Field label="问题类型" req>
                <Select value={form.issueType} onChange={v => setForm({ ...form, issueType: v })} options={['爆管漏水', '水质异味', '水压异常', '账单咨询'].map(v => ({ v, n: v }))} />
              </Field>
              <Field label="来电描述">
                <Input value={form.callerDesc} onChange={v => setForm({ ...form, callerDesc: v })} />
              </Field>
            </>
          )}
          {modal === 'dispatch' && (
            <>
              <Field label="工单ID" req>
                <Input type="number" value={form.ticketId} onChange={v => setForm({ ...form, ticketId: v })} />
              </Field>
              <Field label="派单号" req>
                <Input value={form.dispatchNo} onChange={v => setForm({ ...form, dispatchNo: v })} />
              </Field>
              <Field label="处置组" req>
                <Input value={form.teamName} onChange={v => setForm({ ...form, teamName: v })} />
              </Field>
            </>
          )}
          {modal === 'callback' && (
            <>
              <Field label="工单ID" req>
                <Input type="number" value={form.ticketId} onChange={v => setForm({ ...form, ticketId: v })} />
              </Field>
              <Field label="回访号" req>
                <Input value={form.callbackNo} onChange={v => setForm({ ...form, callbackNo: v })} />
              </Field>
              <Field label="满意度" req>
                <Select value={form.satisfaction} onChange={v => setForm({ ...form, satisfaction: v })} options={['满意', '基本满意', '不满意'].map(v => ({ v, n: v }))} />
              </Field>
              <Field label="回访意见">
                <Input value={form.comment} onChange={v => setForm({ ...form, comment: v })} />
              </Field>
            </>
          )}
          {modal === 'eval' && (
            <Field label="考核月份" req>
              <Input value={form.periodMonth} onChange={v => setForm({ ...form, periodMonth: v })} />
            </Field>
          )}
        </Modal>
      )}
    </div>
  )
}
