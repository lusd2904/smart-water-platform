import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Tag, Btn, Tabs, Table, Modal, Field, Input, Area, Select, PlantSelect, FilterBar, toast } from './kit'

const names = { 汛前就绪: '汛前就绪', 蓄水中: '蓄水中', 超容警戒: '超容警戒', 待清淤: '待清淤', 待执行: '待执行', 已放空: '已放空', 待复核: '待复核', 已验收: '已验收' }
const tabs = [{ k: 'tanks', n: '调蓄池台账' }, { k: 'captures', n: '初雨截流' }, { k: 'drains', n: '放空调度' }, { k: 'flushes', n: '清淤验收' }]
const blank = () => ({ plantId: '', tankId: '', tankCode: '', name: '', capacityM3: '', inflowCODMgL: '', inflowSSMgL: '', eventNo: '', rainMM: '', inflowM3: '', orderNo: '', targetPlant: '', plantMarginM3: '', drainVolM3: '', flushNo: '', sludgeTon: '' })

export default function RainStorageTankOps() {
  const [tab, setTab] = useState('tanks')
  const [plantId, setPlantId] = useState('')
  const [open, setOpen] = useState(false)
  const [form, setForm] = useState(blank())
  const plants = usePlants()
  const [run, busy] = useAct()
  const st = useLoad(() => biz.get('/t73-rain-storage/' + tab, { plantId }), [tab, plantId])
  const rows = st.data?.list || []
  const patch = v => setForm(x => ({ ...x, ...v }))

  const openModal = () => {
    setForm({ ...blank(), plantId: String(plantId || plants[0]?.id || '') })
    setOpen(true)
  }

  const save = async () => {
    const ok = await run(async () => {
      const base = { ...form, plantId: Number(form.plantId || plantId), tankId: Number(form.tankId) }
      let body = base
      if (tab === 'tanks') body = { ...base, capacityM3: Number(form.capacityM3), inflowCODMgL: Number(form.inflowCODMgL), inflowSSMgL: Number(form.inflowSSMgL) }
      if (tab === 'captures') body = { ...base, rainMM: Number(form.rainMM), inflowM3: Number(form.inflowM3) }
      if (tab === 'drains') body = { ...base, plantMarginM3: Number(form.plantMarginM3), drainVolM3: Number(form.drainVolM3) }
      if (tab === 'flushes') body = { ...base, sludgeTon: Number(form.sludgeTon) }
      await biz.post('/t73-rain-storage/' + tab, body)
      return true
    })
    if (ok) {
      setOpen(false)
      setForm(blank())
      st.reload()
      toast.ok('记录已保存')
    }
  }

  const act = async (row, action) => {
    const endpoint = action === 'ready'
      ? '/t73-rain-storage/tanks/' + row.id + '/ready'
      : '/t73-rain-storage/' + (action === 'execute' ? 'drains' : 'flushes') + '/' + row.id + '/' + action
    const okMsg = action === 'ready' ? '已标记汛前就绪' : action === 'execute' ? '放空已完成' : '清淤验收已完成'
    const ok = await run(async () => {
      await biz.put(endpoint, {})
      return true
    })
    if (ok) {
      st.reload()
      toast.ok(okMsg)
    }
  }

  const col = tab === 'tanks' ? [
    { k: 'tankCode', t: '池编号' },
    { k: 'name', t: '池名称' },
    { k: 'capacityM3', t: '设计库容（m³）', num: true },
    { k: 'currentVolM3', t: '当前蓄水量（m³）', num: true },
    { k: 'levelPct', t: '液位（%）', num: true },
    { k: 'status', t: '状态', r: r => names[r.status] || '其他状态' },
    { k: 'op', t: '操作', r: r => r.status !== '汛前就绪' ? <Btn sm disabled={busy} onClick={() => act(r, 'ready')}>汛前就绪</Btn> : '—' },
  ] : tab === 'captures' ? [
    { k: 'eventNo', t: '事件编号' },
    { k: 'rainMM', t: '降雨量（mm）', num: true },
    { k: 'capturedM3', t: '实蓄水量（m³）', num: true },
    { k: 'overflowM3', t: '溢流量（m³）', num: true },
    { k: 'reducedCODKg', t: 'COD削减（kg）', num: true },
    { k: 'reducedSSKg', t: 'SS削减（kg）', num: true },
  ] : tab === 'drains' ? [
    { k: 'orderNo', t: '调度单号' },
    { k: 'targetPlant', t: '目标污水厂' },
    { k: 'drainVolM3', t: '放空量（m³）', num: true },
    { k: 'status', t: '状态', r: r => names[r.status] || '其他状态' },
    { k: 'op', t: '操作', r: r => r.status === '待执行' ? <Btn sm disabled={busy} onClick={() => act(r, 'execute')}>执行放空</Btn> : '—' },
  ] : [
    { k: 'flushNo', t: '清淤单号' },
    { k: 'sludgeTon', t: '清淤泥量（吨）', num: true },
    { k: 'status', t: '状态', r: r => names[r.status] || '其他状态' },
    { k: 'op', t: '操作', r: r => r.status === '待复核' ? <Btn sm disabled={busy} onClick={() => act(r, 'accept')}>复核验收</Btn> : '—' },
  ]

  const number = (label, key) => <Field label={label}><Input type="number" value={form[key]} onChange={v => patch({ [key]: v })} /></Field>

  return <div>
    <div className="biz-page-hd">
      <div><h2 className="biz-page-t">雨水调蓄池汛前腾空与初雨调度</h2><div className="biz-page-s">初雨截流、超容核算、汛后送污及清淤验收闭环</div></div>
      <Btn kind="pri" onClick={openModal}>新建记录</Btn>
    </div>
    <Tabs value={tab} onChange={setTab} items={tabs} />
    <FilterBar><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /></FilterBar>
    <Card><Table rows={rows} loading={st.loading} columns={col} /></Card>
    {open && <Modal title="新增业务记录" onClose={() => !busy && setOpen(false)} footer={<><Btn disabled={busy} onClick={() => setOpen(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}>
      <Field label="厂站" req><PlantSelect plants={plants} all={false} value={String(form.plantId || '')} onChange={v => patch({ plantId: v })} /></Field>
      {tab !== 'tanks' && <Field label="调蓄池编号" req><Input type="number" value={form.tankId} onChange={v => patch({ tankId: v })} /></Field>}
      {tab === 'tanks' && <><Field label="池编号" req><Input value={form.tankCode} onChange={v => patch({ tankCode: v })} /></Field><Field label="池名称"><Input value={form.name} onChange={v => patch({ name: v })} /></Field>{number('设计有效库容（m³）', 'capacityM3')}{number('进水COD基准浓度（mg/L）', 'inflowCODMgL')}{number('进水SS基准浓度（mg/L）', 'inflowSSMgL')}</>}
      {tab === 'captures' && <><Field label="事件编号" req><Input value={form.eventNo} onChange={v => patch({ eventNo: v })} /></Field>{number('降雨量（mm）', 'rainMM')}{number('来水量（m³）', 'inflowM3')}</>}
      {tab === 'drains' && <><Field label="调度单号" req><Input value={form.orderNo} onChange={v => patch({ orderNo: v })} /></Field><Field label="目标污水厂"><Input value={form.targetPlant} onChange={v => patch({ targetPlant: v })} /></Field>{number('污水厂接纳裕量（m³）', 'plantMarginM3')}{number('申请放空量（m³）', 'drainVolM3')}</>}
      {tab === 'flushes' && <><Field label="清淤单号" req><Input value={form.flushNo} onChange={v => patch({ flushNo: v })} /></Field>{number('清淤泥量（吨）', 'sludgeTon')}</>}
    </Modal>}
  </div>
}
